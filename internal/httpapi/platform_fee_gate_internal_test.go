package httpapi

import (
	"sort"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// feeMustHold are writes a merchant that can only look is refused, whatever
// is added to the list of open ones later (docs/PLATFORM_FEE_DESIGN.md
// §4.9): a new order, a new table, the menu, the settings, a promotion, a
// member's top-up, a new key, a new member of staff, clocking in.
var feeMustHold = []string{
	"POST /api/v1/merchant/branches/:bid/staff-orders",
	"POST /api/v1/merchant/tables/:id/open",
	"POST /api/v1/merchant/branches/:bid/items",
	"PUT /api/v1/merchant/branches/:bid/settings",
	"POST /api/v1/merchant/branches/:bid/promotions",
	"POST /api/v1/merchant/branches/:bid/coupons/batches",
	"POST /api/v1/merchant/branches/:bid/topups",
	"POST /api/v1/merchant/branches/:bid/topups/:id/confirm",
	"POST /api/v1/merchant/branches/:bid/open-keys",
	"POST /api/v1/merchant/branches/:bid/staff",
	"POST /api/v1/merchant/branches/:bid/group-runs",
	"PATCH /api/v1/merchant/branches/:bid/group-runs/:id",
	"POST /api/v1/merchant/branches/:bid/meetups",
	"POST /api/v1/work/shift",
	"POST /open/v1/stores/:store/manual-orders",
	"POST /open/v1/stores/:store/tables/:table/open",
	"POST /open/v1/stores/:store/topups",
}

// The gate's list against the routes there are (FW13): every write named as
// open is a route, behind the gate; every family named has a write; and
// what must never be open is not.
func TestFeeGateRoutes(t *testing.T) {
	s := NewServer(&app.App{}, config.Config{}, NewHub())
	writes := map[string]bool{}
	var held, open []string
	for _, r := range s.Router().Routes() {
		if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" {
			continue
		}
		mr := r.Method + " " + r.Path
		writes[mr] = true
		if !feeGatedRoute(r.Path) {
			continue
		}
		if feeOpenRoute(r.Method, r.Path) {
			open = append(open, mr)
		} else {
			held = append(held, mr)
		}
	}
	for mr := range feeOpen {
		_, route, _ := strings.Cut(mr, " ")
		switch {
		case !writes[mr]:
			t.Errorf("open in the gate, and no such write: %s", mr)
		case !feeGatedRoute(route):
			t.Errorf("open in the gate, and not behind it: %s", mr)
		}
		for _, p := range feeOpenUnder {
			if strings.HasPrefix(route, p) {
				t.Errorf("named twice, alone and under %s: %s", p, mr)
			}
		}
	}
	for _, p := range feeOpenUnder {
		if !feeGatedRoute(p) {
			t.Errorf("a family open in the gate, and not behind it: %s", p)
		}
		if !contains(open, func(mr string) bool { _, route, _ := strings.Cut(mr, " "); return strings.HasPrefix(route, p) }) {
			t.Errorf("a family open in the gate with no write in it: %s", p)
		}
	}
	for _, mr := range feeMustHold {
		method, route, _ := strings.Cut(mr, " ")
		switch {
		case !writes[mr]:
			t.Errorf("no such write: %s", mr)
		case !feeGatedRoute(route) || feeOpenRoute(method, route):
			t.Errorf("a stopped merchant may still: %s", mr)
		}
	}
	// nothing of a person's own account, of customers or of the platform is
	// behind the gate
	for _, route := range []string{"/api/v1/auth/login", "/api/v1/auth/password", "/api/v1/stores/:slug/orders", "/api/v1/admin/fees/limits",
		"/api/v1/me/addresses"} {
		if feeGatedRoute(route) {
			t.Errorf("behind the gate: %s", route)
		}
	}
	if len(held) < 500 || len(open) < 100 {
		t.Errorf("the gate holds %d writes and leaves %d open: the routes moved, look at the list again", len(held), len(open))
	}
	sort.Strings(open)
	t.Logf("a merchant that can only look: %d writes held, %d open:\n  %s", len(held), len(open), strings.Join(open, "\n  "))
}

func contains(l []string, f func(string) bool) bool {
	for _, x := range l {
		if f(x) {
			return true
		}
	}
	return false
}
