package main

import "testing"

// The simulated service is over when nothing waits, cooks or lies on the pass; picked items do not count.
func TestOpenItems(t *testing.T) {
	s := snapshot{Items: []item{{Status: "HOLD"}, {Status: "NEW"}, {Status: "CLAIMED"}, {Status: "COOKING"}, {Status: "READY"},
		{Status: "PICKED"}, {Status: "SERVED"}, {Status: "VOID"}}}
	if got := openItems(s); got != 5 {
		t.Errorf("open = %d, want 5", got)
	}
	if got := openItems(snapshot{Items: []item{{Status: "PICKED"}}}); got != 0 {
		t.Errorf("open = %d after everything was picked up, want 0", got)
	}
}
