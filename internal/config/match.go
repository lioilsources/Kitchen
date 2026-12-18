package config

import "strings"

// Fold normalizes a dish name for matching: lower case, no diacritics, single spaces.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if f, ok := diacritics[r]; ok {
			r = f
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var diacritics = map[rune]rune{
	'á': 'a', 'č': 'c', 'ď': 'd', 'é': 'e', 'ě': 'e', 'í': 'i', 'ň': 'n', 'ó': 'o',
	'ř': 'r', 'š': 's', 'ť': 't', 'ú': 'u', 'ů': 'u', 'ý': 'y', 'ž': 'z', 'ä': 'a', 'ö': 'o', 'ü': 'u',
}

// Find resolves an order line to a dish: the exact SKU first, then the folded name from the bon
// (or the SKU) against dish names and SKUs, then against aliases. The menu is searched in the order
// of the config, so the same bon always lands on the same dish. Returns nil when nothing matches.
func (c *Config) Find(sku, name string) *MenuItem {
	if sku != "" {
		for i := range c.Menu {
			if c.Menu[i].SKU == sku {
				return &c.Menu[i]
			}
		}
	}
	n := Fold(name)
	if n == "" {
		n = Fold(sku)
	}
	if n == "" {
		return nil
	}
	for i := range c.Menu {
		if m := &c.Menu[i]; Fold(m.Name) == n || Fold(m.SKU) == n {
			return m
		}
	}
	for i := range c.Menu {
		for _, a := range c.Menu[i].Aliases {
			if Fold(a) == n {
				return &c.Menu[i]
			}
		}
	}
	return nil
}
