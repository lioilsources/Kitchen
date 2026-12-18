// Package report computes the pilot metrics from the append-only event log: how long ready food
// waits on the pass (READY → PICKED), how often the system had to escalate and how many orders
// came in per hour. One Day per service day; see docs/pilot-runbook.md.
package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"time"

	"github.com/lioilsources/Kitchen/internal/eta"
	"github.com/lioilsources/Kitchen/internal/model"
)

// Source streams events in log order (implemented by store.Store).
type Source interface {
	Events(since time.Time, fn func(*model.Event) error) error
}

// Options select the reported range. A service day runs from DayStart to DayStart on the next
// calendar day, so an evening that ends after midnight stays in one report.
type Options struct {
	From     time.Time      // first service day (any time of that day); zero = from the first event
	To       time.Time      // last service day, inclusive; zero = until the last event
	DayStart time.Duration  // offset from midnight, default 4h
	Location *time.Location // default time.Local
}

// Hour is one clock hour of a service day.
type Hour struct {
	Clock     int             // 0–23
	Orders    int             // order.created
	Items     int             // order lines
	Pickups   []time.Duration // READY → PICKED of items that became READY in this hour
	WaitClaim int             // escalations "čeká na kuchaře" (first announcement per order and station)
	PassAging int             // escalations "stárne na předávce" (first announcement per order and course)
	Repeats   int             // repeated pass-aging announcements
}

// Day is one service day.
type Day struct {
	Date     time.Time // local midnight of the calendar day the service day started on
	Hours    [24]Hour  // index 0 = the hour beginning at DayStart
	Unpicked int       // items that became READY and were never picked up or served in the log
}

func (d *Day) Orders() (n int) {
	for i := range d.Hours {
		n += d.Hours[i].Orders
	}
	return n
}

func (d *Day) Items() (n int) {
	for i := range d.Hours {
		n += d.Hours[i].Items
	}
	return n
}

// Pickups returns all READY → PICKED durations of the day.
func (d *Day) Pickups() []time.Duration {
	var out []time.Duration
	for i := range d.Hours {
		out = append(out, d.Hours[i].Pickups...)
	}
	return out
}

func (d *Day) PickupMedian() time.Duration { return eta.Quantile(d.Pickups(), 0.5) }
func (d *Day) PickupP90() time.Duration    { return eta.Quantile(d.Pickups(), 0.9) }

// Escalations returns first announcements: wait-to-claim, pass aging, and repeated pass-aging lines.
func (d *Day) Escalations() (waitClaim, passAging, repeats int) {
	for i := range d.Hours {
		waitClaim += d.Hours[i].WaitClaim
		passAging += d.Hours[i].PassAging
		repeats += d.Hours[i].Repeats
	}
	return
}

// PeakHour returns the busiest hour by orders (nil for a day without orders).
func (d *Day) PeakHour() *Hour {
	var best *Hour
	for i := range d.Hours {
		if h := &d.Hours[i]; h.Orders > 0 && (best == nil || h.Orders > best.Orders) {
			best = h
		}
	}
	return best
}

// ActiveHours counts hours with at least one order.
func (d *Day) ActiveHours() (n int) {
	for i := range d.Hours {
		if d.Hours[i].Orders > 0 {
			n++
		}
	}
	return n
}

// Build reads the log and returns the service days in range that have any activity, oldest first.
func Build(src Source, opt Options) ([]*Day, error) {
	loc := opt.Location
	if loc == nil {
		loc = time.Local
	}
	start := opt.DayStart
	if start == 0 {
		start = 4 * time.Hour
	}
	// dayOf maps an instant to its service day (local midnight) and the hour index within it.
	dayOf := func(t time.Time) (time.Time, int) {
		s := t.In(loc).Add(-start)
		day := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, loc)
		return day, s.Hour()
	}
	var from, to time.Time
	if !opt.From.IsZero() {
		f := opt.From.In(loc)
		from = time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, loc)
	}
	if !opt.To.IsZero() {
		t := opt.To.In(loc)
		to = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	}

	days := map[time.Time]*Day{}
	bucket := func(t time.Time) *Hour {
		day, idx := dayOf(t)
		if (!from.IsZero() && day.Before(from)) || (!to.IsZero() && day.After(to)) {
			return nil
		}
		d := days[day]
		if d == nil {
			d = &Day{Date: day}
			for i := range d.Hours {
				d.Hours[i].Clock = (i + int(start/time.Hour)) % 24
			}
			days[day] = d
		}
		return &d.Hours[idx]
	}

	readyAt := map[string]time.Time{} // item → when it became READY (still on the pass)
	var since time.Time
	if !from.IsZero() {
		since = from.Add(start)
	}
	err := src.Events(since, func(ev *model.Event) error {
		switch ev.Type {
		case model.EvOrderCreated:
			if h := bucket(ev.TS); h != nil {
				h.Orders++
				h.Items += orderLines(ev)
			}
		case model.EvItemStatus:
			switch model.Status(fmt.Sprint(ev.Payload["status"])) {
			case model.StatusReady:
				readyAt[ev.ItemID] = ev.TS
			case model.StatusPicked, model.StatusServed:
				if at, ok := readyAt[ev.ItemID]; ok {
					delete(readyAt, ev.ItemID)
					if h := bucket(at); h != nil {
						h.Pickups = append(h.Pickups, ev.TS.Sub(at))
					}
				}
			case model.StatusVoid:
				delete(readyAt, ev.ItemID)
			}
		case model.EvEscalation:
			h := bucket(ev.TS)
			if h == nil {
				break
			}
			repeat, _ := ev.Payload["repeat"].(bool)
			switch fmt.Sprint(ev.Payload["kind"]) {
			case "wait_claim":
				h.WaitClaim++
			case "pass_aging":
				if repeat {
					h.Repeats++
				} else {
					h.PassAging++
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, at := range readyAt {
		day, _ := dayOf(at)
		if d := days[day]; d != nil {
			d.Unpicked++
		}
	}
	out := make([]*Day, 0, len(days))
	for _, d := range days {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out, nil
}

func orderLines(ev *model.Event) int {
	raw, err := json.Marshal(ev.Payload["order"])
	if err != nil {
		return 0
	}
	var o struct {
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(raw, &o) != nil {
		return 0
	}
	return len(o.Items)
}

// CSVHeader are the columns of the per-day file; durations are whole seconds.
var CSVHeader = []string{"hour", "orders", "items", "pickups", "pickup_median_s", "pickup_p90_s", "wait_claim", "pass_aging", "pass_aging_repeats"}

// WriteCSV writes one service day: a row per hour with activity and a final "total" row.
// Semicolon-separated with a UTF-8 BOM, so Czech Excel opens it directly.
func WriteCSV(w io.Writer, d *Day) error {
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	if err := cw.Write(CSVHeader); err != nil {
		return err
	}
	row := func(label string, orders, items int, pickups []time.Duration, wc, pa, rep int) error {
		return cw.Write([]string{label, strconv.Itoa(orders), strconv.Itoa(items), strconv.Itoa(len(pickups)),
			secs(eta.Quantile(pickups, 0.5)), secs(eta.Quantile(pickups, 0.9)),
			strconv.Itoa(wc), strconv.Itoa(pa), strconv.Itoa(rep)})
	}
	for i := range d.Hours {
		h := &d.Hours[i]
		if h.Orders == 0 && len(h.Pickups) == 0 && h.WaitClaim+h.PassAging+h.Repeats == 0 {
			continue
		}
		if err := row(fmt.Sprintf("%02d", h.Clock), h.Orders, h.Items, h.Pickups, h.WaitClaim, h.PassAging, h.Repeats); err != nil {
			return err
		}
	}
	wc, pa, rep := d.Escalations()
	if err := row("total", d.Orders(), d.Items(), d.Pickups(), wc, pa, rep); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

func secs(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return strconv.Itoa(int(d.Round(time.Second) / time.Second))
}
