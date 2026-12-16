package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// The cash tables (docs/CASH_CHANGE_DESIGN.md §5.1): the platform keeps them;
// what counts for a store is open to its pages.
func TestCashRuleRoutes(t *testing.T) {
	f := newFixture(t)
	admin, owner := adminClient(t), login(t, f.owner)
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `UPDATE cash_rules SET notes='{500,1000,2000,5000,10000}',
			coins='{10,20,50,100,200}', min_unit=10, rounding='down', big_notes='{5000,2000}', float_suggest=10000,
			habit='现金凑到 10 分', verified_by=NULL, verified_at=NULL WHERE country='NZ'`)
		if err != nil {
			t.Error(err)
		}
	})
	rule := map[string]any{"notes": []int64{500, 1000, 2000, 5000, 10000}, "coins": []int64{10, 20, 50, 100, 200}, "min_unit": 10,
		"rounding": "nearest", "big_notes": []int64{5000, 2000}, "float_suggest": 10000, "habit": "凑到 10 分", "verified": true}
	for _, c := range []*client{newClient(t), owner} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/cash-rules", nil)
		c.want(401, "UNAUTHENTICATED", "PUT", "/admin/cash-rules/NZ", rule)
	}
	out := admin.want(200, "", "GET", "/admin/cash-rules", nil)
	found := false
	for _, r := range out["rules"].([]any) {
		if m := r.(map[string]any); m["country"] == "NZ" && m["currency"] == "NZD" && m["verified"] == false {
			found = true
		}
	}
	if !found {
		t.Fatalf("NZ not listed as it came: %v", out)
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/cash-rules/ZZ", rule)
	r := admin.want(200, "", "PUT", "/admin/cash-rules/nz", rule)
	if r["country"] != "NZ" || r["verified"] != true || r["rounding"] != "nearest" || r["verified_by"] == "" {
		t.Fatalf("saved: %v", r)
	}

	// a store's own: no sign-in needed, the branch is asked
	c := newClient(t)
	c.want(422, "VALIDATION", "GET", "/cash-rules", nil)
	c.want(404, "NOT_FOUND", "GET", "/cash-rules?branch_id=999999999", nil)
	r = c.want(200, "", "GET", fmt.Sprintf("/cash-rules?branch_id=%d", f.branchID), nil)
	if r["currency"] != "PHP" || r["verified"] != false || r["verified_by"] != nil || r["stores"] != nil {
		t.Fatalf("a store's cash table: %v", r)
	}

	// the store's switch for rounding cash (§5.2, Q11): on unless turned off;
	// left out, it stays as it is
	path := fmt.Sprintf("/merchant/branches/%d/pay-settings", f.branchID)
	opts := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/pay-options", f.branchID), nil)
	if opts["cash_rounding"] != true || opts["cash_unit"] != float64(0) {
		t.Fatalf("pay options: %v", opts)
	}
	opts = owner.want(200, "", "PUT", path, map[string]any{"cash": true, "card": true, "off": []int64{}, "cash_rounding": false})
	if opts["cash_rounding"] != false {
		t.Fatalf("turned off: %v", opts)
	}
	opts = owner.want(200, "", "PUT", path, map[string]any{"cash": true, "card": true, "off": []int64{}})
	if opts["cash_rounding"] != false {
		t.Fatalf("left out: %v", opts)
	}
	owner.want(200, "", "PUT", path, map[string]any{"cash": true, "card": true, "off": []int64{}, "cash_rounding": true})
}
