package main

import (
	"strings"
	"testing"
)

func TestVoiceSummary(t *testing.T) {
	got := voiceSummary([]int64{310, 240, 620}, []int64{0, 21500, 1200}, 0)
	want := "Hlas: hlášek 3 · syntéza medián 310 ms, max 620 ms · čekání ve frontě medián 1.2 s, max 21.5 s"
	if got != want {
		t.Errorf("summary\n got %q\nwant %q", got, want)
	}
	if got := voiceSummary([]int64{100}, []int64{0}, 2); !strings.Contains(got, "hlášek 3") || !strings.Contains(got, "bez vzorku 2") {
		t.Errorf("missed samples not reported: %q", got)
	}
	if got := voiceSummary(nil, nil, 0); !strings.Contains(got, "žádná hláška") {
		t.Errorf("empty run: %q", got)
	}
}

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
