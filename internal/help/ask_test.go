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
