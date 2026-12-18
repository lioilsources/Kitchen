package queue

import (
	"reflect"
	"testing"
	"time"

	"github.com/lioilsources/Kitchen/internal/model"
	"github.com/lioilsources/Kitchen/internal/tts"
)

// waitClaims returns the wait-to-claim lines spoken so far.
func (v *fakeVoice) waitClaims() []tts.Announcement {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []tts.Announcement
	for _, a := range v.said {
		if a.Kind == tts.KindWaitClaim {
			out = append(out, a)
		}
	}
	return out
}

func (h *harness) order(table string, skus ...string) {
	h.t.Helper()
	in := NewOrder{Table: table, Source: "test"}
	for _, sku := range skus {
		in.Items = append(in.Items, OrderLine{SKU: sku, Qty: 1})
	}
	if _, err := h.e.AddOrder(in); err != nil {
		h.t.Fatal(err)
	}
}

func texts(as []tts.Announcement) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Text)
	}
	return out
}

// Acceptance: five tables waiting on one station give one line, not five.
func TestWaitClaimFiveTablesOneLine(t *testing.T) {
	h := newHarness(t)
	for _, table := range []string{"1", "2", "3", "4", "5"} {
		h.order(table, "rizek")
		h.advance(5 * time.Second)
	}
	h.advance(2 * time.Minute) // all five are over wait_to_claim now
	h.e.Tick()
	h.advance(time.Second)
	h.e.Tick()
	h.advance(time.Minute)
	h.e.Tick()

	got := h.v.waitClaims()
	if len(got) != 1 || got[0].Text != "Gril, čeká pět stolů." {
		t.Fatalf("wait-to-claim lines = %q, want one merged line", texts(got))
	}
	if got[0].Key != "claim:gril" || got[0].Table != "" {
		t.Errorf("merged line key=%q table=%q", got[0].Key, got[0].Table)
	}
}

// Tables that cross the threshold one after another: each crossing reports everything that waits
// at the station, under one key, so the announcer queue keeps only the latest line.
func TestWaitClaimStaggeredTables(t *testing.T) {
	h := newHarness(t)
	h.order("7", "rizek")
	h.advance(30 * time.Second)
	h.order("8", "rizek")
	h.advance(30 * time.Second)
	h.order("9", "rizek", "rizek") // two items of one order count once

	h.advance(time.Minute + time.Second) // table 7 waits 2 min
	h.e.Tick()
	h.advance(30 * time.Second) // table 8
	h.e.Tick()
	h.advance(30 * time.Second) // table 9
	h.e.Tick()
	h.advance(30 * time.Second) // nothing new
	h.e.Tick()

	got := h.v.waitClaims()
	want := []string{"Stůl sedm, gril, čeká na kuchaře.", "Gril, čekají dva stoly.", "Gril, čekají tři stoly."}
	if !reflect.DeepEqual(texts(got), want) {
		t.Fatalf("lines = %q, want %q", texts(got), want)
	}
	for _, a := range got {
		if a.Key != "claim:gril" {
			t.Errorf("%q has key %q, want one key per station", a.Text, a.Key)
		}
	}
	if got[0].Table != "7" {
		t.Errorf("single-table line lost its table: %+v", got[0])
	}
}

// Stations do not merge with each other, and a claimed table drops out of the count.
func TestWaitClaimPerStation(t *testing.T) {
	h := newHarness(t)
	h.order("1", "rizek")
	h.order("2", "rizek")
	h.order("3", "polevka")
	o, err := h.e.AddOrder(NewOrder{Table: "4", Source: "test", Items: []OrderLine{{SKU: "rizek", Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	h.do(o.Items[0].ID, ActClaim) // a cook took table 4: it does not wait

	h.advance(2*time.Minute + time.Second)
	h.e.Tick()
	got := texts(h.v.waitClaims())
	want := []string{"Gril, čekají dva stoly.", "Stůl tři, teplá, čeká na kuchaře."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}

	// A later table on the grill: the count covers the two that still wait plus the new one.
	h.order("5", "rizek")
	h.advance(2*time.Minute + time.Second)
	h.e.Tick()
	if got := texts(h.v.waitClaims()); len(got) != 3 || got[2] != "Gril, čekají tři stoly." {
		t.Fatalf("after another table: %q", got)
	}
}

// escalations returns the logged escalation events as "kind key repeat".
func (h *harness) escalations() []string {
	h.t.Helper()
	var out []string
	err := h.st.Events(time.Time{}, func(ev *model.Event) error {
		if ev.Type == model.EvEscalation {
			s := ev.Payload["kind"].(string) + " " + ev.Payload["table"].(string)
			if r, _ := ev.Payload["repeat"].(bool); r {
				s += " repeat"
			}
			out = append(out, s)
		}
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

// Escalations are part of the event log: a restart must not say them again, and tools/report counts them.
func TestEscalationsSurviveRestart(t *testing.T) {
	h := newHarness(t)
	h.order("1", "rizek")
	o, err := h.e.AddOrder(NewOrder{Table: "2", Source: "test", Items: []OrderLine{{SKU: "polevka", Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	h.do(o.Items[0].ID, ActClaim)
	h.do(o.Items[0].ID, ActReady)
	h.advance(3*time.Minute + time.Second) // table 1 waits for a cook, table 2 ages on the pass
	h.e.Tick()
	want := []string{"wait_claim 1", "pass_aging 2"}
	if got := h.escalations(); !reflect.DeepEqual(got, want) {
		t.Fatalf("logged escalations = %q, want %q", got, want)
	}

	h.st.Close()
	h.open() // restart: state and the "already said" memory come back from the log
	h.advance(time.Minute)
	h.e.Tick()
	if said := h.v.texts(); len(said) != 0 {
		t.Fatalf("after restart the engine repeated: %q", said)
	}
	h.advance(2*time.Minute + time.Second) // reannounce_aging (3 min) since the logged line
	h.e.Tick()
	if said := h.v.texts(); len(said) != 1 || said[0] != "Stůl dva hotovo, na předávce šest minut." {
		t.Fatalf("pass-aging repeat after restart: %q", said)
	}
	want = append(want, "pass_aging 2 repeat")
	if got := h.escalations(); !reflect.DeepEqual(got, want) {
		t.Fatalf("logged escalations = %q, want %q", got, want)
	}
}
