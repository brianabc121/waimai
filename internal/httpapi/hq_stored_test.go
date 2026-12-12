package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's top-up offers over HTTP (docs/CHAIN_DESIGN.md §9.2,
// §24.18): set only for a currency whose stores share one wallet, after the
// boss agrees to the terms; the stores show them read only and cannot start
// their own; the customer's offers page sells them; the area manager may not
// look and the platform only looks.
func TestHQStoredRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/hq/%d", mid)
	b := admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})
	b2 := int64(b["id"].(float64))
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE merchant_id=$1`, mid); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}); err != nil {
		t.Fatal(err)
	}
	owner := login(t, f.owner)
	offer := map[string]any{"currency": "PHP", "name": "总部充1000送100", "tiers": []map[string]any{{"pay": 100000, "bonus": 10000}}}

	view := owner.want(200, "", "GET", base+"/stored", nil)
	if cur := view["currencies"].([]any)[0].(map[string]any); cur["mode"] != "store" || cur["stores"] != float64(2) {
		t.Fatalf("the offers page, each store its own wallet: %v", view)
	}
	owner.want(409, "HQ_STORED_MODE", "POST", base+"/stored-campaigns", offer)
	owner.want(200, "", "POST", base+"/wallet", map[string]any{"currency": "PHP", "mode": "chain"}, "Idempotency-Key", uniq("k"))
	owner.want(409, "STORED_TERMS", "POST", base+"/stored-campaigns", offer)
	owner.want(200, "", "POST", base+"/stored/terms", map[string]any{"currency": "PHP"})
	id := int64(owner.want(200, "", "POST", base+"/stored-campaigns", offer)["id"].(float64))
	offer["name"] = "总部充1000送120"
	offer["tiers"] = []map[string]any{{"pay": 100000, "bonus": 12000}}
	owner.want(200, "", "PUT", fmt.Sprintf("%s/stored-campaigns/%d", base, id), offer)
	view = owner.want(200, "", "GET", base+"/stored", nil)
	cur := view["currencies"].([]any)[0].(map[string]any)
	camps := cur["campaigns"].([]any)
	if cur["mode"] != "chain" || cur["terms_at"] == nil || len(camps) != 1 || camps[0].(map[string]any)["name"] != "总部充1000送120" {
		t.Fatalf("the offers page after: %v", view)
	}

	// the store shows it read only and cannot start its own
	mk := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/marketing", b2), nil)
	if mk["hq"] != true || len(mk["hq_campaigns"].([]any)) != 1 || mk["terms_at"] == nil {
		t.Fatalf("the second store's marketing page: %v", mk)
	}
	owner.want(403, "HQ_STORED", "POST", fmt.Sprintf("/merchant/branches/%d/stored-campaigns", b2),
		map[string]any{"name": "Two", "tiers": []map[string]any{{"pay": 10000}}})
	// the customer's offers page sells it
	of := newClient(t).want(200, "", "GET", "/stores/"+f.slug+"/stored", nil)
	if c, _ := of["campaign"].(map[string]any); c == nil || c["id"] != float64(id) {
		t.Fatalf("the customer's offers page: %v", of)
	}
	owner.want(200, "", "POST", fmt.Sprintf("%s/stored-campaigns/%d/status", base, id), map[string]any{"status": "paused"})
	if of := newClient(t).want(200, "", "GET", "/stores/"+f.slug+"/stored", nil); of["campaign"] != nil {
		t.Fatalf("paused, the customer's offers page: %v", of)
	}

	// the area manager may not look; the platform only looks
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	desk := login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "GET", base+"/stored", nil)
	admin.want(200, "", "GET", base+"/stored", nil)
	admin.want(403, "READ_ONLY", "POST", fmt.Sprintf("%s/stored-campaigns/%d/status", base, id), map[string]any{"status": "active"})
}
