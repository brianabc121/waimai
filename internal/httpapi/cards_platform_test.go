package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// The platform's support sends cards (docs/CARD_MESSAGE_DESIGN.md §7.4): its
// drawer finds any store and that store's products, and gives a customer a
// platform coupon before the card says it is in their account.
func TestPlatformCardRoutes(t *testing.T) {
	f := newFixture(t)
	// the coupon below is for the Philippines, which needs a store there:
	// this one, not one another test happened to leave in the database
	if _, err := a.DB.Exec(context.Background(), `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	cust, admin, owner := verifiedCustomer(t), adminClient(t), login(t, f.owner)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	bid := fmt.Sprint(f.branchID)

	// a store by its address, then its products
	var brand int64
	for _, x := range list(admin.want(200, "", "GET", "/admin/card-picks?tab=store&q="+f.slug, nil), "picks") {
		p := x.(map[string]any)
		brand = int64(p["card"].(map[string]any)["id"].(float64))
	}
	if brand == 0 {
		t.Fatal("the store is found by its address")
	}
	var item bool
	for _, x := range list(admin.want(200, "", "GET", fmt.Sprintf("/admin/card-picks?tab=item&brand=%d", brand), nil), "picks") {
		item = item || int64(x.(map[string]any)["card"].(map[string]any)["id"].(float64)) == f.itemID
	}
	if !item {
		t.Fatal("the store's products are in the drawer")
	}
	admin.want(422, "VALIDATION", "GET", "/admin/card-picks?tab=nope", nil)

	// a manual batch, given from support once
	b := admin.want(200, "", "POST", "/admin/coupons", map[string]any{"name": "补偿券", "value": 300, "valid_days": 7,
		"source": "manual", "country_code": "PH"})
	batch := int64(b["id"].(float64))
	t.Cleanup(func() {
		admin.want(200, "", "POST", fmt.Sprintf("/admin/coupons/%d/status", batch), map[string]any{"status": "ended"})
	})
	var offered bool
	for _, x := range list(admin.want(200, "", "GET", "/admin/card-picks?tab=pcoupon", nil), "picks") {
		offered = offered || int64(x.(map[string]any)["card"].(map[string]any)["id"].(float64)) == batch
	}
	if !offered {
		t.Fatal("the manual batch is in the drawer")
	}
	party := fmt.Sprintf("/admin/support/c_%d/platform-coupons", custID)
	out := admin.want(200, "", "POST", party, map[string]any{"batch": batch})
	if c := out["card"].(map[string]any); c["k"] != "pcoupon" || int64(c["id"].(float64)) != batch {
		t.Fatalf("the card to send: %v", out)
	}
	if cp := out["coupon"].(map[string]any); cp["value"] != float64(300) || cp["issuer"] != "platform" {
		t.Fatalf("the coupon: %v", out)
	}
	admin.want(409, "COUPON_HAD", "POST", party, map[string]any{"batch": batch})
	admin.want(422, "VALIDATION", "POST", "/admin/support/s_"+bid+"/platform-coupons", map[string]any{"batch": batch})

	// the customer sees it in their account through the card
	look := list(cust.want(200, "", "POST", "/customer/chat-cards", map[string]any{"cards": []map[string]any{{"k": "pcoupon", "id": batch}}}), "cards")
	if v := look[0].(map[string]any); v["state"] != "ok" || v["mine_id"] == nil {
		t.Fatalf("the customer's card: %v", v)
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/card-picks?tab=store", nil)
}

// "my location" for a store's chat (docs/CARD_MESSAGE_DESIGN.md §9.1): kept
// first, then the card that names it is sent.
func TestChatLocationRoute(t *testing.T) {
	f := newFixture(t)
	cust := verifiedCustomer(t)
	out := cust.want(200, "", "POST", "/customer/chat-locations", map[string]any{"slug": f.slug, "lat": 14.556, "lng": 121.023, "acc": 20, "name": "Greenbelt 5"})
	c := out["card"].(map[string]any)
	if c["k"] != "loc" || c["id"] != out["id"] || out["id"].(float64) <= 0 {
		t.Fatalf("the card to send: %v", out)
	}
	look := list(cust.want(200, "", "POST", "/customer/chat-cards", map[string]any{"cards": []any{c}}), "cards")
	if v := look[0].(map[string]any); v["state"] != "ok" || v["loc"].(map[string]any)["name"] != "Greenbelt 5" {
		t.Fatalf("the customer's card: %v", v)
	}
	cust.want(422, "VALIDATION", "POST", "/customer/chat-locations", map[string]any{"slug": f.slug, "lat": 0, "lng": 0})
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/chat-locations", map[string]any{"slug": f.slug, "lat": 14.556, "lng": 121.023})
}
