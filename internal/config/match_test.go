package config

import "testing"

func TestFindIsStableAndPrefersNames(t *testing.T) {
	c := &Config{Menu: []MenuItem{
		{SKU: "polevka-dne", Name: "Polévka dne", Aliases: []string{"Polévka", "Hovězí vývar"}},
		{SKU: "gulasovka", Name: "Polévka", Aliases: []string{"Gulášová polévka"}},
		{SKU: "rizek", Name: "Smažený řízek", Aliases: []string{"RIZEK  KUR."}},
		{SKU: "rizek-veprovy", Name: "Řízek vepřový", Aliases: []string{"Rizek kur."}},
	}}
	for _, tc := range []struct{ sku, name, want string }{
		{"rizek", "cokoliv", "rizek"},            // exact SKU wins over the name
		{"", "POLÉVKA DNE", "polevka-dne"},       // case and diacritics do not matter
		{"", "polevka", "gulasovka"},             // a dish name beats another dish's alias
		{"", "  hovezi   vyvar ", "polevka-dne"}, // alias, spaces folded
		{"", "rizek kur.", "rizek"},              // two dishes share an alias: the first in the menu
		{"GULASOVKA", "", "gulasovka"},           // unknown SKU spelling falls back to folded match
		{"", "Svíčková", ""},                     // not on the menu
		{"", "", ""},
	} {
		for range 20 { // the old map-based lookup answered differently between runs
			got := ""
			if m := c.Find(tc.sku, tc.name); m != nil {
				got = m.SKU
			}
			if got != tc.want {
				t.Fatalf("Find(%q, %q) = %q, want %q", tc.sku, tc.name, got, tc.want)
			}
		}
	}
}
