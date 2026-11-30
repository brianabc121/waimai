package httpapi_test

import (
	"fmt"
	"testing"
)

// The routes of sending cards to customers (docs/CARD_MESSAGE_DESIGN.md §7,
// §8): who may pick, who may send to conditions, the records, the customer's
// message settings and the platform's page.
func TestCardSendRoutes(t *testing.T) {
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	base := "/merchant/branches/" + bid
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if why := say(t, fmt.Sprintf("c_%d", custID), "b_"+bid, "有优惠吗", 0); why != "" {
		t.Fatal(why)
	}
	item := []map[string]any{{"k": "item", "id": f.itemID}}

	// the customer who just wrote gets a card as an answer
	var found bool
	for _, x := range list(cashier.want(200, "", "GET", base+"/card-recipients?promo=1", nil), "recipients") {
		if r := x.(map[string]any); int64(r["customer_id"].(float64)) == custID {
			found = r["would"] == "" && r["in_window"] == true
		}
	}
	if !found {
		t.Fatal("the customer who just wrote is listed, in the window")
	}
	kitchen.want(403, "FORBIDDEN", "GET", base+"/card-recipients", nil)

	// a cashier picks customers, but sending to conditions is the owner's and the managers'
	out := cashier.want(200, "", "POST", base+"/card-sends", map[string]any{"mode": "pick", "cards": item, "customers": []int64{custID}},
		"Idempotency-Key", uniq("k"))
	if out["send"] != float64(1) || len(im.sent) != 1 {
		t.Fatalf("pick: %v %v", out, im.sent)
	}
	target := map[string]any{"mode": "target", "cards": item, "dry_run": true}
	cashier.want(403, "FORBIDDEN", "POST", base+"/card-sends", target)
	plan := owner.want(200, "", "POST", base+"/card-sends", target)
	if r, ok := plan["rules"].(map[string]any); !ok || r["reach_days"] != float64(90) {
		t.Fatalf("a dry run says the rules: %v", plan)
	}

	// the records: anyone who answers customers sees them; stopping is the owner's
	sends := list(cashier.want(200, "", "GET", base+"/card-sends", nil), "sends")
	if len(sends) != 1 {
		t.Fatalf("records: %v", sends)
	}
	id := fmt.Sprint(int64(sends[0].(map[string]any)["id"].(float64)))
	if ts := list(cashier.want(200, "", "GET", base+"/card-sends/"+id, nil), "targets"); len(ts) != 1 {
		t.Fatalf("who: %v", ts)
	}
	cashier.want(403, "FORBIDDEN", "POST", base+"/card-sends/"+id+"/stop", nil)

	// the customer's message settings
	if ms := cust.want(200, "", "GET", "/customer/message-settings", nil); ms["promo_on"] != true {
		t.Fatalf("settings: %v", ms)
	}
	if ms := cust.want(200, "", "PUT", "/customer/message-settings", map[string]any{"promo_on": false}); ms["promo_on"] != false {
		t.Fatalf("turned off: %v", ms)
	}

	// the platform pauses the store, then lifts it
	if st := list(admin.want(200, "", "GET", "/admin/card-sends?branch="+bid, nil), "stores"); len(st) != 1 {
		t.Fatalf("platform: %v", st)
	}
	admin.want(200, "", "POST", "/admin/card-sends/branches/"+bid+"/pause", map[string]any{"days": 2, "note": "太多投诉"})
	owner.want(409, "CARD_SEND_PAUSED", "POST", base+"/card-sends", map[string]any{"mode": "target", "cards": item}, "Idempotency-Key", uniq("k"))
	admin.want(200, "", "POST", "/admin/card-sends/branches/"+bid+"/pause", map[string]any{"days": 0})
	admin.want(200, "", "PUT", "/admin/card-sends/branches/"+bid+"/day", map[string]any{"day": 20})
	if q := owner.want(200, "", "GET", base+"/card-sends", nil)["state"].(map[string]any)["quota"].(map[string]any); q["limit"] != float64(20) {
		t.Fatalf("the store's own number: %v", q)
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/card-sends", nil) // a store sign-in is not the platform's
}
