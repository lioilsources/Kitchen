package queue

import (
	"errors"
	"testing"
	"time"
)

// A print job the relay delivers twice (the server died before it could say "taken") must not double the order,
// and the memory of what was taken has to survive the restart that caused the redelivery.
func TestIngestKeyMakesOrderOnce(t *testing.T) {
	h := newHarness(t)
	bon := NewOrder{Table: "7", Source: "escpos", IngestKey: "job-1#0", Items: []OrderLine{{SKU: "polevka", Qty: 1}}}
	if _, err := h.e.AddOrder(bon); err != nil {
		t.Fatal(err)
	}
	if _, err := h.e.AddOrder(bon); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second delivery: err = %v, want ErrDuplicate", err)
	}
	second := bon
	second.IngestKey, second.Table = "job-1#1", "8" // another bon of the same job is its own order
	if _, err := h.e.AddOrder(second); err != nil {
		t.Fatal(err)
	}

	h.open() // restart: the keys come back from the event log
	if _, err := h.e.AddOrder(bon); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("delivery after restart: err = %v, want ErrDuplicate", err)
	}
	if got := len(h.e.Snapshot().Tables); got != 2 {
		t.Errorf("tables = %d, want 2 (7 and 8, each once)", got)
	}

	// Orders without a key (tablet, API, bons read off the wire) are never duplicates of each other.
	plain := NewOrder{Table: "9", Source: "tablet", Items: []OrderLine{{SKU: "polevka", Qty: 1}}}
	for range 2 {
		if _, err := h.e.AddOrder(plain); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(h.e.Snapshot().Items); got != 4 {
		t.Errorf("items = %d, want 4", got)
	}
}

// A bon that waited in the relay's spool while the server was down is old news: the kitchen has had the paper.
// It still belongs on the displays, but the voice stays quiet about it.
func TestOldBonIsShownButNotAnnounced(t *testing.T) {
	h := newHarness(t)
	old := NewOrder{Table: "7", Source: "escpos", IngestKey: "job-1#0", PrintedAt: h.now.Add(-5 * time.Minute),
		Items: []OrderLine{{SKU: "polevka", Qty: 1}}}
	if _, err := h.e.AddOrder(old); err != nil {
		t.Fatal(err)
	}
	if said := h.v.texts(); len(said) != 0 {
		t.Errorf("old bon announced: %q", said)
	}
	if got := len(h.e.Snapshot().Tables); got != 1 {
		t.Fatalf("old bon is not on the displays: tables = %d", got)
	}
	fresh := NewOrder{Table: "8", Source: "escpos", IngestKey: "job-2#0", PrintedAt: h.now.Add(-20 * time.Second),
		Items: []OrderLine{{SKU: "polevka", Qty: 1}}}
	if _, err := h.e.AddOrder(fresh); err != nil {
		t.Fatal(err)
	}
	if said := h.v.texts(); len(said) != 1 {
		t.Errorf("fresh bon: said %q, want one new-order line", said)
	}
}
