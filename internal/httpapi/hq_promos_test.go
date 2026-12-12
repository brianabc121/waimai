package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// The head office's promotions over HTTP (docs/CHAIN_DESIGN.md §10.1,
// §24.15): the boss makes one, every store gets a copy it cannot change,
// the switch stops the stores' own, the area manager and the platform
// may not make one.
func TestHQPromotionRoutes(t *testing.T) {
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
	owner := login(t, f.owner)
	store := fmt.Sprintf("/merchant/branches/%d/promotions", f.branchID)

	// the store's own 满50减10, running
	own := owner.want(200, "", "POST", store, map[string]any{"name": "店里的", "kind": "amount_off", "threshold": 5000, "value": 1000,
		"applies_delivery": true, "applies_pickup": true})
	ownID := int64(own["id"].(float64))
	owner.want(200, "", "POST", fmt.Sprintf("%s/%d/status", store, ownID), map[string]any{"status": "active"})

	view := owner.want(200, "", "GET", base+"/promotions", nil)
	if len(view["promotions"].([]any)) != 0 || view["local_promos"] != true || len(view["stores"].([]any)) != 2 {
		t.Fatalf("the empty list: %v", view)
	}
	body := map[string]any{"scope": "delivery", "name": "总部满100减12", "kind": "amount_off", "threshold": 10000, "value": 1200,
		"applies_delivery": true, "applies_pickup": true, "stores": map[string]any{"all": true}, "main_brand": true, "hq_funded": true}
	owner.want(422, "VALIDATION", "POST", base+"/promotions", map[string]any{"scope": "delivery", "name": "x", "kind": "amount_off",
		"threshold": 10000, "value": 1200, "applies_delivery": true, "stores": map[string]any{"all": true}})
	p := owner.want(200, "", "POST", base+"/promotions", body)
	pid := int64(p["id"].(float64))
	owner.want(200, "", "POST", fmt.Sprintf("%s/promotions/%d/status", base, pid), map[string]any{"status": "active"})
	view = owner.want(200, "", "GET", base+"/promotions", nil)
	hp := view["promotions"].([]any)[0].(map[string]any)
	if hp["status"] != "active" || len(hp["copies"].([]any)) != 2 || hp["hq_funded"] != true {
		t.Fatalf("the head office's promotion: %v", hp)
	}
	if o := view["own"].([]any); len(o) != 1 || int64(o[0].(map[string]any)["branch_id"].(float64)) != f.branchID {
		t.Fatalf("the stores' own: %v", o)
	}

	// each store has its copy, marked and paid by the head office, and may not change it
	for _, bid := range []int64{f.branchID, b2} {
		list := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/promotions", bid), nil)
		var cp map[string]any
		for _, x := range list["promotions"].([]any) {
			if m := x.(map[string]any); m["hq_promotion_id"] != nil {
				cp = m
			}
		}
		if cp == nil || int64(cp["hq_promotion_id"].(float64)) != pid || cp["hq_funded"] != true || cp["status"] != "active" {
			t.Fatalf("store %d's copy: %v", bid, list)
		}
		cid := int64(cp["id"].(float64))
		path := fmt.Sprintf("/merchant/branches/%d/promotions/%d", bid, cid)
		owner.want(403, "HQ_PROMO", "PUT", path, map[string]any{"name": "改", "kind": "amount_off", "threshold": 5000, "value": 1000,
			"applies_delivery": true})
		owner.want(403, "HQ_PROMO", "POST", path+"/status", map[string]any{"status": "paused"})
	}
	if sf := newClient(t).want(200, "", "GET", "/stores/"+f.slug, nil); len(sf["promotions"].([]any)) != 2 {
		t.Fatalf("the customer sees the store's and the head office's: %v", sf["promotions"])
	}

	// the switch: the stores' own pause, no new ones, limits still theirs
	set := owner.want(200, "", "PUT", base+"/promotion-settings", map[string]any{"local_promos": false})
	if set["paused"].(float64) != 1 {
		t.Fatalf("paused: %v", set)
	}
	if list := owner.want(200, "", "GET", store, nil); list["local_promos"] != false {
		t.Fatalf("the store hears of it: %v", list)
	}
	owner.want(403, "HQ_PROMO_LOCAL_OFF", "POST", store, map[string]any{"name": "又一个", "kind": "amount_off", "threshold": 5000,
		"value": 500, "applies_delivery": true})
	owner.want(403, "HQ_PROMO_LOCAL_OFF", "POST", fmt.Sprintf("%s/%d/status", store, ownID), map[string]any{"status": "active"})
	owner.want(200, "", "PUT", base+"/promotion-settings", map[string]any{"local_promos": true})
	owner.want(200, "", "POST", fmt.Sprintf("%s/%d/status", store, ownID), map[string]any{"status": "active"})

	// the area manager has no promotions; the platform only looks
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	desk := login(t, f.cashier)
	desk.want(404, "NOT_FOUND", "GET", base+"/promotions", nil)
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	desk = login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "GET", base+"/promotions", nil)
	desk.want(403, "FORBIDDEN", "POST", base+"/promotions", body)
	admin.want(200, "", "GET", base+"/promotions", nil)
	admin.want(403, "READ_ONLY", "POST", base+"/promotions", body)
	admin.want(403, "READ_ONLY", "PUT", base+"/promotion-settings", map[string]any{"local_promos": false})

	// paused at the head office, paused in every store
	owner.want(200, "", "POST", fmt.Sprintf("%s/promotions/%d/status", base, pid), map[string]any{"status": "paused"})
	var active int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM promotions WHERE hq_promotion_id=$1 AND status='active'`, pid).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Fatalf("copies still running: %d", active)
	}
}
