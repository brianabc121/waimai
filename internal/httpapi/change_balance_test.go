package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Change kept as a balance over HTTP (docs/CHANGE_TO_BALANCE_DESIGN.md, batch
// 1; LQ13–LQ16, W59, W60, W62): the platform turns it on for a country, the
// store has its switch, the customer chooses the way on the quote's rule and
// may choose another until a rider has the order, the rider says what was
// handed over, and the customer reads what went into their balance.
//
// The numbers are worked out by hand: tea 69.00 + delivery 50.00 = 119.00;
// paid with ₱500 the change is 381.00, of which the notes (₱50 and up) make
// 350.00 (200 + 100 + 50) and 31.00 is left over; one order stores at most
// 1,000 − 1 = 999.00.
func TestChangeBalanceOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin, owner, rider := adminClient(t), login(t, f.owner), login(t, f.rider)
	// the store is in the Philippines
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		// the country as it came: its table not checked, no stored value, no change kept
		c := context.Background()
		if _, err := a.DB.Exec(c, `UPDATE cash_rules SET verified_at=NULL, verified_by=NULL, rounding='down', change_credit=true,
			change_max=0, change_notes=true WHERE country='PH'`); err != nil {
			t.Error(err)
		}
		if err := a.SaveStoredCountry(c, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH"}); err != nil {
			t.Error(err)
		}
	})
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH"}))
	rule := map[string]any{"notes": []int64{5000, 10000, 20000, 50000, 100000}, "coins": []int64{100, 500, 1000, 2000}, "min_unit": 100,
		"rounding": "down", "big_notes": []int64{100000, 50000}, "habit": "", "verified": true, "change_credit": true, "change_max": 0,
		"change_notes": true}

	// the platform: change is kept as stored value, so that comes first; one order stores no more than one may hold
	admin.want(409, "CHANGE_NEEDS_STORED", "PUT", "/admin/cash-rules/PH", rule)
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	over := map[string]any{}
	for k, v := range rule {
		over[k] = v
	}
	over["change_max"] = 5000100
	admin.want(422, "CHANGE_MAX_OVER", "PUT", "/admin/cash-rules/PH", over)
	r := admin.want(200, "", "PUT", "/admin/cash-rules/PH", rule)
	if r["change_on"] != true || r["change_credit"] != true || r["change_cap"] != float64(99900) || r["stored"] != true ||
		r["stored_cap"] != float64(5000000) || r["change_notes"] != true {
		t.Fatalf("the country's rule %v; hand-worked on, 999.00 an order", r)
	}

	// the store's switch: on as it comes, left out it stays
	opts := fmt.Sprintf("/merchant/branches/%d/pay-options", f.branchID)
	set := fmt.Sprintf("/merchant/branches/%d/pay-settings", f.branchID)
	if o := owner.want(200, "", "GET", opts, nil); o["change_credit"] != true || o["change_on"] != true || o["change_cap"] != float64(99900) {
		t.Fatalf("pay options %v", o)
	}
	if o := owner.want(200, "", "PUT", set, map[string]any{"cash": true, "card": true, "off": []int64{}, "change_credit": false}); o["change_credit"] != false {
		t.Fatalf("turned off: %v", o)
	}
	cust := verifiedCustomer(t)
	items := []map[string]any{{"item_id": f.itemID, "qty": 1}}
	quote := func(c *client) map[string]any {
		t.Helper()
		return c.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery", "zone_id": f.zoneID, "items": items})
	}
	if c := quote(cust)["change"].(map[string]any); c["allowed"] != false || c["why"] != "store" {
		t.Fatalf("the switch off, the quote says %v", c)
	}
	if o := owner.want(200, "", "PUT", set, map[string]any{"cash": true, "card": true, "off": []int64{}}); o["change_credit"] != false {
		t.Fatalf("left out: %v", o)
	}
	owner.want(200, "", "PUT", set, map[string]any{"cash": true, "card": true, "off": []int64{}, "change_credit": true})

	// the customer's quote says the rule; nobody signed in has nobody to store it for
	q := quote(cust)
	if c := q["change"].(map[string]any); c["allowed"] != true || c["max"] != float64(99900) || len(c["notes"].([]any)) != 5 ||
		c["room"] != float64(5000000) || c["cash_unit"] != float64(100) || c["cash_mode"] != "down" || c["last"] != nil {
		t.Fatalf("the quote's rule %v; hand-worked allowed, 999.00 an order, room 50,000.00", c)
	}
	if c := quote(newClient(t))["change"].(map[string]any); c["allowed"] != false || c["why"] != "customer" {
		t.Fatalf("nobody signed in, the quote says %v", c)
	}
	place := func(tender int64, to string, status int, code string) map[string]any {
		t.Helper()
		q := quote(cust)
		return cust.want(status, code, "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann",
			"address_line": "1 Main", "cash_tender": tender, "change_to": to}, "Idempotency-Key", uniq("key"))
	}
	place(50000, "gold", 422, "VALIDATION")
	out := place(50000, "credit", 200, "")
	id, token := placedID(t, out), out["access_token"].(string)
	page := "/customer/orders/" + token
	o := cust.want(200, "", "GET", page, nil)
	tc := o["tender_change"].(map[string]any)
	if o["totals"].(map[string]any)["total"] != float64(11900) || o["change_to"] != "credit" || tc["store"] != float64(38100) ||
		tc["back"] != float64(0) || tc["done"] != false || o["change_open"] == nil {
		t.Fatalf("placed: %v %v %v; hand-worked 119.00, 381.00 to store", o["totals"], o["change_to"], tc)
	}
	// another way until a rider has it: the notes back, 350.00 and 31.00; then all of it again
	cust.want(422, "VALIDATION", "POST", page+"/change-to", map[string]any{"change_to": "gold"})
	o = cust.want(200, "", "POST", page+"/change-to", map[string]any{"change_to": "notes"})
	if tc = o["tender_change"].(map[string]any); o["change_to"] != "notes" || tc["back"] != float64(35000) || tc["store"] != float64(3100) {
		t.Fatalf("the notes back: %v; hand-worked 350.00 back, 31.00 stored", tc)
	}
	o = cust.want(200, "", "POST", page+"/change-to", map[string]any{"change_to": "credit"})
	if tc = o["tender_change"].(map[string]any); tc["store"] != float64(38100) {
		t.Fatalf("all of it again: %v", tc)
	}
	// the next choice starts from this one
	if c := quote(cust)["change"].(map[string]any); c["last"] != "credit" {
		t.Fatalf("the last way %v", c["last"])
	}

	// to the rider: nothing to carry for it, 500.00 comes back; the rider's page has the rule without what the customer holds
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	packed(t, id)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	owner.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": []map[string]any{{"id": id, "was": 0}}},
		"Idempotency-Key", uniq("k"))
	ch := owner.want(200, "", "GET", board, nil)["change"].(map[string]any)[fmt.Sprint(id)].(map[string]any)
	if ch["change"] != float64(0) || ch["store"] != float64(38100) || ch["back"] != float64(50000) {
		t.Fatalf("the board's change %v; hand-worked none carried, 381.00 stored, 500.00 back", ch)
	}
	cust.want(409, "CHANGE_WAY_CLOSED", "POST", page+"/change-to", map[string]any{"change_to": "cash"})
	if o = cust.want(200, "", "GET", page, nil); o["change_open"] != nil {
		t.Fatalf("with the rider, yet a way is open: %v", o["change_open"])
	}
	full, err := a.GetOrder(ctx, id)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, full.Delivery.ID, f.riderID)
	noErr(t, err)
	task := rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any)[0].(map[string]any)
	rtc := task["tender_change"].(map[string]any)
	rr := rtc["rule"].(map[string]any)
	if task["change_to"] != "credit" || rtc["store"] != float64(38100) || rr["max"] != float64(99900) || rr["room"] != nil || rr["last"] != nil {
		t.Fatalf("the rider's page: %v %v; hand-worked 381.00 to store, nothing of what the customer holds", task["change_to"], rtc)
	}
	deliver := fmt.Sprintf("/rider/tasks/%d/deliver", full.Delivery.ID)
	rider.want(200, "", "POST", fmt.Sprintf("/rider/tasks/%d/arrive", full.Delivery.ID), nil)
	// a page that says nothing of the note, a way the customer did not ask for
	rider.want(422, "GIVEN_NEEDED", "POST", deliver, map[string]any{"collected_amount": 11900, "expect_due": 11900})
	rider.want(422, "VALIDATION", "POST", deliver, map[string]any{"collected_amount": 11900, "expect_due": 11900, "given": 50000, "change_to": "gold"})
	d := rider.want(200, "", "POST", deliver, map[string]any{"collected_amount": 11900, "expect_due": 11900, "given": 50000})
	dc := d["tender_change"].(map[string]any)
	if d["payment_status"] != "paid" || dc["done"] != true || dc["given"] != float64(50000) || dc["store"] != float64(38100) || dc["back"] != float64(0) {
		t.Fatalf("delivered: %v %v; hand-worked 500.00 handed over, 381.00 stored", d["payment_status"], dc)
	}
	// the rider holds the order's 119.00 and the 381.00 that went into the balance
	if m := rider.want(200, "", "GET", "/rider/tasks", nil)["cash"].([]any)[0].(map[string]any); m["held"] != float64(50000) {
		t.Fatalf("the rider's cash %v; hand-worked 119.00 + 381.00 = 500.00", m)
	}

	// the customer: the order says it, the balance has it, a message tells them; the cash record stays the store's
	o = cust.want(200, "", "GET", page, nil)
	if tc = o["tender_change"].(map[string]any); o["cash"] != nil || tc["done"] != true || tc["store"] != float64(38100) || tc["given"] != float64(50000) {
		t.Fatalf("the customer's page: cash %v change %v", o["cash"], tc)
	}
	es := list(cust.want(200, "", "GET", fmt.Sprintf("/customer/store-credits/%d/stored", f.branchID), nil), "items")
	if e := es[0].(map[string]any); len(es) != 1 || e["kind"] != "change_in" || e["principal"] != float64(38100) || e["bonus"] != float64(0) ||
		e["public_no"] != o["public_no"] {
		t.Fatalf("the balance's entries %v; hand-worked one of 381.00 principal", es)
	}
	found := false
	for _, m := range list(cust.want(200, "", "GET", "/customer/messages", nil), "messages") {
		if m := m.(map[string]any); m["key"] == "store_change_in" {
			found = m["kind"] == "wallet" && m["link"] == fmt.Sprintf("/me/store-credit/%d", f.branchID)
			if g := m["args"].(map[string]any); g["amount"] != "₱381" || g["given"] != "₱500" || g["due"] != "₱119" || g["back"] != "₱0" || g["balance"] != "₱381" {
				t.Fatalf("the message says %v; hand-worked 500 handed over for 119, 0 back, 381 stored", g)
			}
		}
	}
	if !found {
		t.Fatal("no message of the change kept")
	}

	// the reconciliation: 381.00 kept as stored value, no takings; handed in, 119.00 of orders and 381.00 of change
	day := func(d int) string { return time.Now().UTC().AddDate(0, 0, d).Format("2006-01-02") }
	recon := fmt.Sprintf("/merchant/branches/%d/reconcile?from=%s&to=%s", f.branchID, day(-1), day(1))
	sum := owner.want(200, "", "GET", recon, nil)
	if c, s := sum["cash"].(map[string]any), sum["stored"].(map[string]any); c["change_taken"] != float64(38100) || c["change_pending"] != float64(38100) ||
		c["change_in"] != float64(0) || c["rider_collected"] != float64(11900) || s["change_in"] != float64(38100) || s["change_count"] != float64(1) ||
		sum["total"] != float64(11900) {
		t.Fatalf("before the hand-in: cash %v stored %v total %v; hand-worked 381.00 kept and pending, takings 119.00", c, s, sum["total"])
	}
	handIn := fmt.Sprintf("/merchant/branches/%d/riders/%d/hand-in", f.branchID, f.riderID)
	// the order's cash alone is not all the rider holds
	owner.want(409, "HAND_IN_DIFF", "POST", handIn, map[string]any{"returned": 11900}, "Idempotency-Key", uniq("k"))
	h := owner.want(200, "", "POST", handIn, map[string]any{"returned": 50000}, "Idempotency-Key", uniq("k"))
	if h["owed"] != float64(50000) || h["returned"] != float64(50000) || h["count"] != float64(1) {
		t.Fatalf("handed in %v; hand-worked 119.00 + 381.00 = 500.00", h)
	}
	sum = owner.want(200, "", "GET", recon, nil)
	if c := sum["cash"].(map[string]any); c["rider_returned"] != float64(11900) || c["change_in"] != float64(38100) || c["change_pending"] != float64(0) ||
		c["expected"] != float64(50000) || sum["total"] != float64(11900) {
		t.Fatalf("after the hand-in: cash %v total %v; hand-worked 119.00 of orders and 381.00 of change in the drawer, takings 119.00", c, sum["total"])
	}

	// the sheet of a rider back at the store says what was handed over: said 1,000.00 (881.00 of change), gave 500.00
	out = place(100000, "credit", 200, "")
	id2 := placedID(t, out)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id2), map[string]any{})
	packed(t, id2)
	owner.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": []map[string]any{{"id": id2, "was": 0}}},
		"Idempotency-Key", uniq("k"))
	ch = owner.want(200, "", "GET", board, nil)["change"].(map[string]any)[fmt.Sprint(id2)].(map[string]any)
	if ch["change"] != float64(0) || ch["store"] != float64(88100) || ch["back"] != float64(100000) {
		t.Fatalf("the board's change %v; hand-worked 881.00 to store, 1,000.00 back", ch)
	}
	full, err = a.GetOrder(ctx, id2)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, full.Delivery.ID, f.riderID)
	noErr(t, err)
	finish := fmt.Sprintf("/merchant/branches/%d/riders/%d/finish", f.branchID, f.riderID)
	row := func(extra map[string]any) map[string]any {
		m := map[string]any{"order_id": id2, "outcome": "delivered", "due": 11900, "collected": 11900}
		for k, v := range extra {
			m[k] = v
		}
		return map[string]any{"orders": []map[string]any{m}, "counted": 50000}
	}
	owner.want(422, "GIVEN_NEEDED", "POST", finish, row(nil), "Idempotency-Key", uniq("k"))
	fr := owner.want(200, "", "POST", finish, row(map[string]any{"given": 50000}), "Idempotency-Key", uniq("k"))
	if hi, _ := fr["hand_in"].(map[string]any); hi == nil || hi["returned"] != float64(50000) || fr["diff"] != nil {
		t.Fatalf("finished %v; hand-worked 119.00 + 381.00 handed in", fr)
	}
	es = list(cust.want(200, "", "GET", fmt.Sprintf("/customer/store-credits/%d/stored", f.branchID), nil), "items")
	if len(es) != 2 || es[0].(map[string]any)["principal"] != float64(38100) {
		t.Fatalf("the balance's entries %v; hand-worked two of 381.00", es)
	}
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("wallet check: %v", bad)
	}
}
