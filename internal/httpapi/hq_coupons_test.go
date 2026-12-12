package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// The head office's coupons over HTTP (docs/CHAIN_DESIGN.md §10.2,
// §24.16): the boss makes one for every store, each store lists it read
// only and cannot change it, a customer claims it on one store's page and
// it shows where it works; the area manager and the platform may not make one.
func TestHQCouponRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/hq/%d", mid)
	twoSlug := uniq("two")
	b := admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": twoSlug})
	b2 := int64(b["id"].(float64))
	owner := login(t, f.owner)

	view := owner.want(200, "", "GET", base+"/coupons", nil)
	if len(view["coupons"].([]any)) != 0 || len(view["stores"].([]any)) != 2 {
		t.Fatalf("the empty list: %v", view)
	}
	body := map[string]any{"name": "连锁满100减12", "kind": "store_threshold", "threshold": 10000, "value": 1200, "valid_days": 7,
		"total_quota": 10, "stores": map[string]any{"all": true}, "main_brand": true, "hq_funded": true}
	owner.want(422, "VALIDATION", "POST", base+"/coupons", map[string]any{"name": "x", "kind": "store_threshold", "threshold": 10000,
		"value": 1200, "valid_days": 7, "stores": map[string]any{"all": true}})
	cp := owner.want(200, "", "POST", base+"/coupons", body)
	id := int64(cp["id"].(float64))
	view = owner.want(200, "", "GET", base+"/coupons", nil)
	hc := view["coupons"].([]any)[0].(map[string]any)
	if hc["status"] != "active" || hc["hq_funded"] != true || hc["issuer"] != "hq" || hc["stores"].(map[string]any)["all"] != true {
		t.Fatalf("the head office's coupon: %v", hc)
	}

	// each store lists it read only, and may not change it
	for _, bid := range []int64{f.branchID, b2} {
		list := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/coupons/batches", bid), nil)
		hq := list["hq"].([]any)
		if len(hq) != 1 || int64(hq[0].(map[string]any)["id"].(float64)) != id {
			t.Fatalf("store %d's list: %v", bid, list)
		}
		path := fmt.Sprintf("/merchant/branches/%d/coupons/batches/%d", bid, id)
		owner.want(403, "HQ_COUPON", "PUT", path, map[string]any{"name": "改", "kind": "store_threshold", "threshold": 10000,
			"value": 2000, "valid_days": 7})
		owner.want(403, "HQ_COUPON", "POST", path+"/status", map[string]any{"status": "paused"})
	}

	// a customer claims it on the second store's page; it works at both
	strip := newClient(t).want(200, "", "GET", "/stores/"+twoSlug+"/coupons", nil)
	var offered map[string]any
	for _, x := range strip["coupons"].([]any) {
		if m := x.(map[string]any); int64(m["id"].(float64)) == id {
			offered = m
		}
	}
	if offered == nil || offered["chain"] == nil || offered["chain"].(map[string]any)["all"] != true {
		t.Fatalf("the second store offers it: %v", strip)
	}
	cust := verifiedCustomer(t)
	got := cust.want(200, "", "POST", fmt.Sprintf("/stores/%s/coupons/%d/claim", twoSlug, id), nil)
	if got["issuer"] != "hq" || int64(got["branch_id"].(float64)) != b2 || got["chain"].(map[string]any)["all"] != true {
		t.Fatalf("the claimed coupon: %v", got)
	}
	cust.want(409, "COUPON_UNAVAILABLE", "POST", fmt.Sprintf("/stores/%s/coupons/%d/claim", f.slug, id), nil)
	mine := cust.want(200, "", "GET", "/customer/coupons", nil)["coupons"].([]any)
	if len(mine) != 1 || mine[0].(map[string]any)["chain"] == nil {
		t.Fatalf("my coupons: %v", mine)
	}

	// the area manager has no coupons; the platform only looks
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	desk := login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "GET", base+"/coupons", nil)
	desk.want(403, "FORBIDDEN", "POST", base+"/coupons", body)
	admin.want(200, "", "GET", base+"/coupons", nil)
	admin.want(403, "READ_ONLY", "POST", base+"/coupons", body)
	admin.want(403, "READ_ONLY", "POST", fmt.Sprintf("%s/coupons/%d/status", base, id), map[string]any{"status": "paused"})

	// paused at the head office: no longer offered
	owner.want(200, "", "POST", fmt.Sprintf("%s/coupons/%d/status", base, id), map[string]any{"status": "paused"})
	strip = newClient(t).want(200, "", "GET", "/stores/"+f.slug+"/coupons", nil)
	for _, x := range strip["coupons"].([]any) {
		if int64(x.(map[string]any)["id"].(float64)) == id {
			t.Fatalf("paused, still offered: %v", strip)
		}
	}
}
