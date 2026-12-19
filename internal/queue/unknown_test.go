package queue

import (
	"slices"
	"testing"
)

// A bon line that matches no dish still becomes an item on the first station (unchanged behaviour),
// but it must not go unnoticed: it is counted and its name is kept for the settings page and the log.
func TestUnknownLinesAreCounted(t *testing.T) {
	h := newHarness(t)
	if u := h.e.Unknown(); u.Count != 0 || len(u.Names) != 0 {
		t.Fatalf("fresh engine: %+v", u)
	}
	o, err := h.e.AddOrder(NewOrder{Table: "7", Source: "escpos", Items: []OrderLine{
		{Name: "Polévka", Qty: 1}, {Name: "Kulajda", Qty: 2}, {Name: "Guláš", Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.e.AddOrder(NewOrder{Table: "8", Source: "escpos", Items: []OrderLine{{Name: "Kulajda", Qty: 1}}}); err != nil {
		t.Fatal(err)
	}
	u := h.e.Unknown()
	if u.Count != 3 || !slices.Equal(u.Names, []string{"Guláš", "Kulajda"}) || u.LastAt == nil {
		t.Errorf("unknown = %+v, want 3 lines and the names Guláš, Kulajda (latest last, each once)", u)
	}
	first := h.cfg.Stations[0].ID
	for _, it := range o.Items {
		if it.Name == "Kulajda" && (it.Station != first || it.SKU != "") {
			t.Errorf("unknown line went to %q with sku %q, want the first station %q", it.Station, it.SKU, first)
		}
	}
}
