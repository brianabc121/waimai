package httpapi_test

import (
	"fmt"
	"testing"
)

// 关注礼 over HTTP (docs/FOLLOW_DESIGN.md §23.7, GS77): the store's card
// reads and sets it, the kitchen may do neither; the store's coupons offer it
// to whoever following would give one, the follow answers with the coupon,
// and a second follow, or one after the day's are given, with none.
func TestFollowGiftOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	at := fmt.Sprintf("/merchant/branches/%d/follow-gift", f.branchID)
	coupons, follow := "/stores/"+f.slug+"/coupons", "/customer/favorites/"+f.slug+"?source=store"

	kitchen.want(403, "FORBIDDEN", "GET", at, nil)
	kitchen.want(403, "FORBIDDEN", "PUT", at, map[string]any{"on": false})
	g := owner.want(200, "", "GET", at, nil)
	if g["on"] != false || g["sells"] != true || g["kind"] != "store_free" || g["given"].(float64) != 0 {
		t.Fatalf("never set: %v", g)
	}
	owner.want(422, "VALIDATION", "PUT", at, map[string]any{"on": true, "kind": "store_free", "value": 0, "valid_days": 7})
	owner.want(422, "VALIDATION", "PUT", at, map[string]any{"on": true, "kind": "store_free", "value": 2500, "valid_days": 7, "day": 0})
	anon := newClient(t)
	if out := anon.want(200, "", "GET", coupons, nil); out["follow_gift"] != nil {
		t.Fatalf("no gift is set, none is offered: %v", out)
	}
	g = owner.want(200, "", "PUT", at, map[string]any{"on": true, "kind": "store_free", "value": 2500, "valid_days": 7, "day": 1})
	if g["on"] != true || g["value"].(float64) != 2500 || g["day"].(float64) != 1 || g["total"] != nil || g["today"].(float64) != 0 {
		t.Fatalf("set: %v", g)
	}

	// offered to anyone who has not had it; the follow answers with the coupon
	ann, bob := verifiedCustomer(t), verifiedCustomer(t)
	for _, c := range []*client{anon, ann} {
		offer, _ := c.want(200, "", "GET", coupons, nil)["follow_gift"].(map[string]any)
		if offer == nil || offer["kind"] != "store_free" || offer["value"].(float64) != 2500 || offer["valid_days"].(float64) != 7 {
			t.Fatalf("offered: %v", offer)
		}
	}
	out := ann.want(200, "", "PUT", follow, map[string]any{})
	gift, _ := out["gift"].(map[string]any)
	if out["followed"] != true || gift == nil || gift["value"].(float64) != 2500 || gift["status"] != "unused" || gift["coupon_id"].(float64) == 0 {
		t.Fatalf("the follow gives the coupon: %v", out)
	}
	mine := list(ann.want(200, "", "GET", "/customer/coupons", nil), "coupons")
	if len(mine) != 1 || mine[0].(map[string]any)["source"] != "follow" || mine[0].(map[string]any)["value"].(float64) != 2500 {
		t.Fatalf("ann's coupons: %v", mine)
	}

	// once: not offered to her again, and following again gives none
	ann.want(200, "", "DELETE", "/customer/favorites/"+f.slug, nil)
	if out := ann.want(200, "", "GET", coupons, nil); out["follow_gift"] != nil {
		t.Fatalf("who had it is not offered it again: %v", out)
	}
	if out := ann.want(200, "", "PUT", follow, map[string]any{}); out["followed"] != true || out["gift"] != nil {
		t.Fatalf("a second follow gives none: %v", out)
	}
	// the day's one is given: offered to nobody, and bob's follow gives none
	if out := anon.want(200, "", "GET", coupons, nil); out["follow_gift"] != nil {
		t.Fatalf("the day's are given, none is offered: %v", out)
	}
	if out := bob.want(200, "", "PUT", follow, map[string]any{}); out["followed"] != true || out["gift"] != nil {
		t.Fatalf("the day's are given: %v", out)
	}

	// the card counts it; off, and what was set stays to be read
	g = owner.want(200, "", "GET", at, nil)
	if g["given"].(float64) != 1 || g["today"].(float64) != 1 || g["used"].(float64) != 0 || g["spent"].(float64) != 0 {
		t.Fatalf("counted: %v", g)
	}
	g = owner.want(200, "", "PUT", at, map[string]any{"on": false, "kind": "store_free", "value": 2500, "valid_days": 7, "day": 1})
	if g["on"] != false || g["value"].(float64) != 2500 || g["given"].(float64) != 1 {
		t.Fatalf("off: %v", g)
	}
}
