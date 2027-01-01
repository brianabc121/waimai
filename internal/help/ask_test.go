package help

import "testing"

// PageOf names the page a question was asked on (docs/HELPER_DESIGN.md
// ZS31): by its page, or by its route when the page has a number in it.
func TestPageOf(t *testing.T) {
	for _, c := range []struct{ side, path, lang, want string }{
		{"customer", "/o/abc123", "zh", "订单详情"},
		{"customer", "/o/abc123", "en", "An order's page"},
		{"customer", "/nowhere/at/all", "zh", ""},
		{"customer", "", "zh", ""},
		{"nobody", "/orders", "zh", ""},
	} {
		if got := PageOf(c.side, c.path, c.lang); got != c.want {
			t.Errorf("PageOf(%q, %q, %q) = %q, want %q", c.side, c.path, c.lang, got, c.want)
		}
	}
	// a page by its own path reads its menu item's name
	if got := PageOf("customer", "/orders", "zh"); got == "" || got == "me.orders" {
		t.Errorf("/orders = %q", got)
	}
	if got := PageOf("merchant", "/merchant/menu", "zh"); got == "" {
		t.Errorf("/merchant/menu = %q", got)
	}
}

// A page kept as the router has it: one that only fits is not the one meant,
// and a part that may be left out is there or not (review 1184f67 B57a-7,
// B57d-30); the words with a digit that are pages (B57a-11).
func TestR14PageOfRoute(t *testing.T) {
	s, err := Catalog("customer")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range s.Entries {
		if e.Kind != KPage || e.Route == "" || e.Title["zh"] == "" {
			continue
		}
		n++
		if got := PageOf("customer", Short(e.Route), "zh"); got != e.Title["zh"] {
			t.Errorf("%s: %q, want %q", e.Route, got, e.Title["zh"])
		}
	}
	if n == 0 {
		t.Error("no page with a route of its own to look at")
	}
	if !PageWord("i18n") || PageWord("k7x22") || PageWord("orders") {
		t.Error("the words with a digit that are pages")
	}
}
