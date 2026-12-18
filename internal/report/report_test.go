package report

import (
	"bytes"
	"context"
	"encoding/csv"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/lioilsources/Kitchen/internal/config"
	"github.com/lioilsources/Kitchen/internal/eta"
	"github.com/lioilsources/Kitchen/internal/model"
	"github.com/lioilsources/Kitchen/internal/queue"
	"github.com/lioilsources/Kitchen/internal/store"
	"github.com/lioilsources/Kitchen/internal/tts"
)

type silent struct{}

func (silent) Say(tts.Announcement)    {}
func (silent) Repeat()                 {}
func (silent) Tone(context.Context)    {}
func (silent) SetQuiet(bool)           {}
func (silent) SetMinGap(time.Duration) {}

// action is one scripted step of the simulated day.
type action struct {
	at time.Time
	do func()
}

// simulateDay writes a whole service day into a fresh event log through the real engine:
// three lunch hours with ten orders each and two orders after midnight, one of them a plate nobody
// picks up (ready 00:45:20 → one pass-aging line and three repeats before the script ends at 01:00).
//
// Per hour: eight tables are picked up after 60 s, one after 200 s (one pass-aging line) and one
// after 400 s (pass-aging line plus one repeat); the last order of the hour waits 150 s for a cook
// (one wait-to-claim line).
func simulateDay(t *testing.T) *store.Store {
	t.Helper()
	cfg := config.Default()
	cfg.Stations = []model.Station{{ID: "gril", Name: "Gril", Parallelism: 4}}
	cfg.Menu = []config.MenuItem{{SKU: "rizek", Name: "Řízek", Station: "gril", Prep: config.Duration(5 * time.Minute)}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "day.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	learner, err := eta.NewLearner(st, cfg.MenuBySKU())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)
	eng, err := queue.NewWithClock(cfg, st, learner, silent{}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}

	var script []action
	order := func(at time.Time, table string, claimAfter, pickAfter time.Duration) {
		var id string
		script = append(script, action{at, func() {
			o, err := eng.AddOrder(queue.NewOrder{Table: table, Source: "sim", Items: []queue.OrderLine{{SKU: "rizek", Qty: 1}}})
			if err != nil {
				t.Fatal(err)
			}
			id = o.Items[0].ID
		}})
		step := func(at time.Time, act string) {
			script = append(script, action{at, func() {
				if _, err := eng.Transition(id, act, "sim"); err != nil {
					t.Fatalf("%s at %s: %v", act, at.Format("15:04:05"), err)
				}
			}})
		}
		claimed := at.Add(claimAfter)
		ready := claimed.Add(5 * time.Minute)
		step(claimed, queue.ActClaim)
		step(ready, queue.ActReady)
		if pickAfter > 0 {
			step(ready.Add(pickAfter), queue.ActPick)
		}
	}
	for _, hour := range []int{11, 12, 13} {
		for i := 0; i < 10; i++ {
			at := time.Date(2026, 12, 18, hour, i*5, 0, 0, time.Local)
			claim, pick := 20*time.Second, 60*time.Second
			switch i {
			case 8:
				pick = 200 * time.Second
			case 9:
				claim, pick = 150*time.Second, 400*time.Second
			}
			order(at, "T"+string(rune('0'+i)), claim, pick)
		}
	}
	order(time.Date(2026, 12, 19, 0, 30, 0, 0, time.Local), "late", 20*time.Second, 60*time.Second) // same service day
	order(time.Date(2026, 12, 19, 0, 40, 0, 0, time.Local), "left", 20*time.Second, 0)              // never picked up

	sort.SliceStable(script, func(i, j int) bool { return script[i].at.Before(script[j].at) })
	end := time.Date(2026, 12, 19, 1, 0, 0, 0, time.Local)
	for next := 0; now.Before(end); {
		tick := now.Add(10 * time.Second)
		for next < len(script) && !script[next].at.After(tick) {
			now = script[next].at
			script[next].do()
			next++
		}
		now = tick
		eng.Tick()
	}
	return st
}

func TestSimulatedDay(t *testing.T) {
	st := simulateDay(t)
	days, err := Build(st, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 1 {
		t.Fatalf("days = %d, want 1 (the order after midnight belongs to the same service day)", len(days))
	}
	d := days[0]
	if got := d.Date.Format("2006-01-02"); got != "2026-12-18" {
		t.Errorf("date = %s", got)
	}
	if d.Orders() != 32 || d.Items() != 32 {
		t.Errorf("orders = %d, items = %d, want 32", d.Orders(), d.Items())
	}
	// 31 pickups: 25 × 60 s, 3 × 200 s, 3 × 400 s → nearest-rank median 60 s, p90 = 28th value = 200 s.
	if n := len(d.Pickups()); n != 31 {
		t.Errorf("pickups = %d, want 31", n)
	}
	if d.PickupMedian() != 60*time.Second || d.PickupP90() != 200*time.Second {
		t.Errorf("READY → PICKED median = %v, p90 = %v, want 1m0s and 3m20s", d.PickupMedian(), d.PickupP90())
	}
	if d.Unpicked != 1 {
		t.Errorf("unpicked = %d, want 1", d.Unpicked)
	}
	wc, pa, rep := d.Escalations()
	if wc != 3 || pa != 7 || rep != 6 {
		t.Errorf("escalations: wait_claim = %d (want 3), pass_aging = %d (want 7), repeats = %d (want 6)", wc, pa, rep)
	}
	if p := d.PeakHour(); p == nil || p.Orders != 10 || p.Clock != 11 {
		t.Errorf("peak hour = %+v, want 11:00 with 10 orders", p)
	}
	if d.ActiveHours() != 4 {
		t.Errorf("active hours = %d, want 4 (11, 12, 13 and 0)", d.ActiveHours())
	}
	for _, h := range d.Hours {
		if h.Clock == 12 {
			if h.Orders != 10 || len(h.Pickups) != 10 || h.WaitClaim != 1 || h.PassAging != 2 || h.Repeats != 1 ||
				eta.Quantile(h.Pickups, 0.9) != 200*time.Second {
				t.Errorf("hour 12 = %+v", h)
			}
		}
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, d); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte{0xEF, 0xBB, 0xBF}) {
		t.Error("CSV has no UTF-8 BOM")
	}
	r := csv.NewReader(bytes.NewReader(buf.Bytes()[3:]))
	r.Comma = ';'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 { // header, 11, 12, 13, 00, total
		t.Fatalf("CSV rows = %d, want 6:\n%s", len(rows), buf.String())
	}
	total := rows[len(rows)-1]
	want := []string{"total", "32", "32", "31", "60", "200", "3", "7", "6"}
	for i, w := range want {
		if total[i] != w {
			t.Errorf("total row = %v, want prefix %v", total, want)
			break
		}
	}
	if rows[4][0] != "00" || rows[4][1] != "2" {
		t.Errorf("last hour row = %v, want the hour after midnight with 2 orders", rows[4])
	}
}

func TestRangeSelectsServiceDays(t *testing.T) {
	st := simulateDay(t)
	next := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)
	days, err := Build(st, Options{From: next})
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 0 {
		t.Errorf("from 2026-12-19: %d days, want 0 (00:30 still belongs to the 18th)", len(days))
	}
	// Without the 4 h service-day shift the orders after midnight are their own day.
	days, err = Build(st, Options{DayStart: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 || days[1].Orders() != 2 {
		t.Errorf("midnight split: %d days", len(days))
	}
}
