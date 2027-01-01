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

	// the store's switch, the 进阶功能 退款和找零存店铺余额 (docs/MERCHANT_FEATURES_DESIGN.md
	// F20): on as it comes, switched on its page alone
	opts := fmt.Sprintf("/merchant/branches/%d/pay-options", f.branchID)
	set := fmt.Sprintf("/merchant/branches/%d/pay-settings", f.branchID)
	feature := fmt.Sprintf("/merchant/branches/%d/features/store_credit", f.branchID)
	if o := owner.want(200, "", "GET", opts, nil); o["change_credit"] != true || o["change_on"] != true || o["change_cap"] != float64(99900) {
		t.Fatalf("pay options %v", o)
	}
	owner.want(200, "", "POST", feature, map[string]any{"on": false})
	if o := owner.want(200, "", "GET", opts, nil); o["change_credit"] != false {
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
	// the payments page no longer switches it
	if o := owner.want(200, "", "PUT", set, map[string]any{"cash": true, "card": true, "off": []int64{}, "change_credit": true}); o["change_credit"] != false {
		t.Fatalf("the payments page switched it: %v", o)
	}
	owner.want(200, "", "POST", feature, map[string]any{"on": true})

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

// changeOnPH turns the keeping of change on for the Philippines, where the
// fixture's store is put, and puts the country back when the test ends.
func changeOnPH(t *testing.T, f *fixture, admin *client) {
	t.Helper()
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		c := context.Background()
		if _, err := a.DB.Exec(c, `UPDATE cash_rules SET verified_at=NULL, verified_by=NULL, rounding='down', change_credit=true,
			change_max=0, change_notes=true WHERE country='PH'`); err != nil {
			t.Error(err)
		}
		if err := a.SaveStoredCountry(c, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH"}); err != nil {
			t.Error(err)
		}
	})
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	admin.want(200, "", "PUT", "/admin/cash-rules/PH", map[string]any{"notes": []int64{5000, 10000, 20000, 50000, 100000},
		"coins": []int64{100, 500, 1000, 2000}, "min_unit": 100, "rounding": "down", "big_notes": []int64{100000, 50000}, "habit": "",
		"verified": true, "change_credit": true, "change_max": 0, "change_notes": true})
}

// Change kept as a balance over HTTP, batch 2 (docs/CHANGE_TO_BALANCE_DESIGN.md
// §4.4, §4.9, §4.10; LQ14, W61): the desk orders for a customer and taps how
// the change is given, and may change it until a rider has the order; at the
// door the rider stores more than was chosen only on the customer's yes; the
// customer says "不是我同意的"; the store corrects it before the cash is
// counted; the platform reads it by rider; a key reads it on the order.
//
// The numbers are worked out by hand: tea 69.00 + delivery 50.00 = 119.00.
// Paid with ₱500 the change is 381.00: the notes (₱50 and up) make 350.00 of
// it and 31.00 is left over. Paid with ₱1,000 it is 881.00; with ₱2,000 it
// is 1,881.00, more than the 999.00 one order stores. Order A stores 31.00,
// so its rider owes 119.00 + 31.00 = 150.00; order B stores 381.00 on a yes
// at the door (119.00 + 381.00 = 500.00), corrected to cash it stores
// nothing and its rider owes 119.00: 269.00 for the two. The rider left
// with the change to give for both as they were said then (350.00 for A's
// notes, 381.00 for B in cash: 731.00), which comes back with the takings:
// 650.00 + 731.00 = 1,381.00 held before the correction, 269.00 + 731.00 =
// 1,000.00 to hand in after it (the 381.00 between is the customer's, back
// in cash).
func TestChangeBalanceOverHTTPDesk(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := fmt.Sprint(f.branchID)
	admin, owner, cashier, kitchen, rider := adminClient(t), login(t, f.owner), login(t, f.cashier), login(t, f.kitchen), login(t, f.rider)
	changeOnPH(t, f, admin)
	phone := newPhone()
	items := []map[string]any{{"item_id": f.itemID, "qty": 1}}
	body := func(tender int64, to string) map[string]any {
		m := map[string]any{"member": map[string]any{"phone": phone, "source": "wechat", "address_line": "1 Main"}, "service_type": "delivery",
			"zone_id": f.zoneID, "items": items, "accept": true, "cash_tender": tender}
		if to != "" {
			m["change_to"] = to
		}
		return m
	}

	// the desk's quote has the rule for the number, as a rider gets it; a number that is no whole one has nobody to store it for
	q := cashier.want(200, "", "POST", "/merchant/branches/"+b+"/staff-quotes", body(50000, ""))
	if c := q["change"].(map[string]any); q["totals"].(map[string]any)["total"] != float64(11900) || c["allowed"] != true ||
		c["max"] != float64(99900) || len(c["notes"].([]any)) != 5 || c["room"] != nil || c["last"] != nil {
		t.Fatalf("the desk's quote: %v %v; hand-worked 119.00, allowed, 999.00 an order", q["totals"], c)
	}
	none := body(50000, "")
	none["member"] = map[string]any{"name": "Walk-in", "source": "wechat", "address_line": "1 Main"}
	if c := cashier.want(200, "", "POST", "/merchant/branches/"+b+"/staff-quotes", none)["change"].(map[string]any); c["allowed"] != false || c["why"] != "customer" {
		t.Fatalf("no number, the quote says %v", c)
	}

	// order A: ₱500, the notes back: 350.00 back, 31.00 stored; the customer is told, no code asked
	cashier.want(422, "VALIDATION", "POST", "/merchant/branches/"+b+"/staff-orders", body(50000, "gold"), "Idempotency-Key", uniq("k"))
	out := cashier.want(200, "", "POST", "/merchant/branches/"+b+"/staff-orders", body(50000, "notes"), "Idempotency-Key", uniq("k"))
	oa := out["order"].(map[string]any)
	ida := int64(oa["id"].(float64))
	if tc := oa["tender_change"].(map[string]any); oa["totals"].(map[string]any)["total"] != float64(11900) || oa["change_to"] != "notes" ||
		tc["back"] != float64(35000) || tc["store"] != float64(3100) {
		t.Fatalf("order A: %v %v; hand-worked 119.00, 350.00 back, 31.00 stored", oa["totals"], tc)
	}
	cust := newClient(t)
	sent := cust.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})
	cust.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": sent["dev_code"].(string)})
	said := func(key string) map[string]any {
		t.Helper()
		for _, m := range list(cust.want(200, "", "GET", "/customer/messages", nil), "messages") {
			if m := m.(map[string]any); m["key"] == key {
				return m
			}
		}
		t.Fatalf("no message %s", key)
		return nil
	}
	if g := said("store_change_asked")["args"].(map[string]any); g["tender"] != "₱500" || g["due"] != "₱119" || g["back"] != "₱350" || g["amount"] != "₱31" {
		t.Fatalf("the customer is told %v; hand-worked 500 for 119, 350 back, 31 stored", g)
	}

	// 改给法: read, changed, held to what one order stores; not the kitchen's
	way := fmt.Sprintf("/merchant/orders/%d/change-to", ida)
	kitchen.want(403, "FORBIDDEN", "GET", way, nil)
	kitchen.want(403, "FORBIDDEN", "POST", way, map[string]any{"change_to": "cash"})
	v := cashier.want(200, "", "GET", way, nil)
	if r := v["rule"].(map[string]any); v["open"] != true || v["due"] != float64(11900) || v["cash_tender"] != float64(50000) || v["change_to"] != "notes" ||
		r["allowed"] != true || r["max"] != float64(99900) || r["room"] != nil {
		t.Fatalf("the sheet: %v; hand-worked open, 119.00 due, ₱500, notes", v)
	}
	cashier.want(422, "VALIDATION", "POST", way, map[string]any{"change_to": "gold"})
	oa = cashier.want(200, "", "POST", way, map[string]any{"cash_tender": 100000, "change_to": "credit"})
	if tc := oa["tender_change"].(map[string]any); oa["change_to"] != "credit" || tc["store"] != float64(88100) || tc["back"] != float64(0) {
		t.Fatalf("₱1,000, all of it: %v; hand-worked 881.00 stored", tc)
	}
	cashier.want(422, "CHANGE_TOO_BIG", "POST", way, map[string]any{"cash_tender": 200000, "change_to": "credit"})
	oa = cashier.want(200, "", "POST", way, map[string]any{"cash_tender": 50000, "change_to": "notes"})
	if tc := oa["tender_change"].(map[string]any); tc["back"] != float64(35000) || tc["store"] != float64(3100) {
		t.Fatalf("back to ₱500 and the notes: %v", tc)
	}

	// order B: ₱500 and nothing said of the change
	out = cashier.want(200, "", "POST", "/merchant/branches/"+b+"/staff-orders", body(50000, ""), "Idempotency-Key", uniq("k"))
	ob := out["order"].(map[string]any)
	idb, tokenB := int64(ob["id"].(float64)), out["access_token"].(string)
	if ob["tender_change"] != nil || ob["change_to"] != nil {
		t.Fatalf("order B chose nothing, yet %v %v", ob["change_to"], ob["tender_change"])
	}

	// given to the rider: the way is closed at the desk (the change to carry went with the order)
	board := "/merchant/branches/" + b + "/dispatch"
	for _, id := range []int64{ida, idb} {
		packed(t, id)
		owner.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": []map[string]any{{"id": id, "was": 0}}},
			"Idempotency-Key", uniq("k"))
	}
	cashier.want(409, "CHANGE_WAY_CLOSED", "POST", way, map[string]any{"cash_tender": 50000, "change_to": "cash"})
	if v = cashier.want(200, "", "GET", way, nil); v["open"] != false {
		t.Fatalf("with the rider, yet open: %v", v)
	}

	// the rider's page: A as chosen (nothing stores more than... the notes do: all of it may, on a yes), B with the rule for a yes at the door
	task := func(id int64) (int64, map[string]any) {
		t.Helper()
		full, err := a.GetOrder(ctx, id)
		noErr(t, err)
		for _, x := range rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any) {
			if x := x.(map[string]any); int64(x["id"].(float64)) == id {
				return full.Delivery.ID, x
			}
		}
		t.Fatalf("order %d is not with the rider", id)
		return 0, nil
	}
	ta, pa := task(ida)
	tb, pb := task(idb)
	if r, _ := pb["door_rule"].(map[string]any); pb["tender_change"] != nil || r == nil || r["allowed"] != true || r["max"] != float64(99900) ||
		r["room"] != nil || r["last"] != nil {
		t.Fatalf("B on the rider's page: %v %v; hand-worked the rule for a yes at the door, 999.00 an order", pb["tender_change"], pb["door_rule"])
	}
	if r, _ := pa["door_rule"].(map[string]any); pa["change_to"] != "notes" || r == nil || r["allowed"] != true {
		t.Fatalf("A on the rider's page: %v %v", pa["change_to"], pa["door_rule"])
	}
	for _, id := range []int64{ta, tb} {
		_, err := checkedPickup(a, ctx, id, f.riderID)
		noErr(t, err)
		rider.want(200, "", "POST", fmt.Sprintf("/rider/tasks/%d/arrive", id), nil)
	}
	// A as chosen: ₱500 handed over, 350.00 back, 31.00 stored
	d := rider.want(200, "", "POST", fmt.Sprintf("/rider/tasks/%d/deliver", ta), map[string]any{"collected_amount": 11900, "expect_due": 11900, "given": 50000})
	if dc := d["tender_change"].(map[string]any); dc["store"] != float64(3100) || dc["back"] != float64(35000) || dc["agreed"] != nil {
		t.Fatalf("A delivered: %v; hand-worked 350.00 back, 31.00 stored", dc)
	}
	// B: all of it stored is more than the customer chose: only on their yes
	deliverB := fmt.Sprintf("/rider/tasks/%d/deliver", tb)
	rider.want(409, "CHANGE_NOT_ASKED", "POST", deliverB, map[string]any{"collected_amount": 11900, "expect_due": 11900, "given": 50000, "change_to": "credit"})
	d = rider.want(200, "", "POST", deliverB, map[string]any{"collected_amount": 11900, "expect_due": 11900, "given": 50000, "change_to": "credit", "agreed": true})
	if dc := d["tender_change"].(map[string]any); dc["store"] != float64(38100) || dc["back"] != float64(0) || dc["agreed"] != true || dc["dispute_open"] != nil {
		t.Fatalf("B delivered: %v; hand-worked 381.00 stored on a yes, and nothing of what the customer said for the rider", dc)
	}
	if m := rider.want(200, "", "GET", "/rider/tasks", nil)["cash"].([]any)[0].(map[string]any); m["taken"] != float64(65000) || m["float"] != float64(73100) ||
		m["held"] != float64(138100) {
		t.Fatalf("the rider's cash %v; hand-worked 150.00 + 500.00 = 650.00 taken, 350.00 + 381.00 = 731.00 of change carried, 1,381.00 held", m)
	}
	m := said("store_change_in")
	if g := m["args"].(map[string]any); g["_body"] != "msg.store_change_in.body_door" || g["rider"] == "" || g["amount"] != "₱381" || g["balance"] != "₱412" ||
		m["link"] != "/o/"+tokenB {
		t.Fatalf("the customer is told %v (link %v); hand-worked 381 stored at the door, balance 31 + 381 = 412, the order's own link", g, m["link"])
	}

	// the customer: "不是我同意的", once
	page := "/customer/orders/" + tokenB
	o := cust.want(200, "", "GET", page, nil)
	if tc := o["tender_change"].(map[string]any); tc["agreed"] != true || tc["dispute_open"] != true || tc["store"] != float64(38100) {
		t.Fatalf("the customer's page: %v", tc)
	}
	o = cust.want(200, "", "POST", page+"/change-dispute", map[string]any{})
	if tc := o["tender_change"].(map[string]any); tc["disputed_at"] == nil || tc["dispute_open"] != nil || tc["dispute_done"] != nil {
		t.Fatalf("said so: %v", tc)
	}
	// said again (a second tap, a lost answer): once is what is kept
	at := o["tender_change"].(map[string]any)["disputed_at"]
	if tc := cust.want(200, "", "POST", page+"/change-dispute", map[string]any{})["tender_change"].(map[string]any); tc["disputed_at"] != at {
		t.Fatalf("said twice: %v, first %v", tc["disputed_at"], at)
	}
	// a link that is no order's
	cust.want(404, "NOT_FOUND", "POST", "/customer/orders/"+tokenB+"x/change-dispute", map[string]any{})

	// where the cash is counted: the record says it, and what a correction comes to is shown before it is written
	var cashB map[string]any
	for _, x := range owner.want(200, "", "GET", "/merchant/branches/"+b+"/cash-collections", nil)["collections"].([]any) {
		if x := x.(map[string]any); int64(x["order_id"].(float64)) == idb {
			cashB = x
		}
	}
	if cashB == nil || cashB["change_in"] != float64(38100) || cashB["change_agreed"] != true || cashB["change_disputed_at"] == nil ||
		cashB["change_dispute_done_at"] != nil || cashB["change_fixes"] != nil {
		t.Fatalf("B's cash record %v", cashB)
	}
	fix := fmt.Sprintf("/merchant/cash-collections/%d/change-fix", int64(cashB["id"].(float64)))
	in := map[string]any{"given": 50000, "change_to": "cash", "reason": "not_agreed"}
	kitchen.want(403, "FORBIDDEN", "POST", fix+"/preview", in)
	p := owner.want(200, "", "POST", fix+"/preview", in)
	if pc := p["cash"].(map[string]any); p["moved"] != float64(-38100) || p["lost"] != float64(0) || p["store"] != float64(0) || p["back"] != float64(38100) ||
		pc["change_in"] != float64(0) || pc["change_cash"] != float64(38100) || pc["amount_collected"] != float64(11900) {
		t.Fatalf("the preview %v; hand-worked 381.00 taken back, 381.00 back in cash, the rider owes 119.00", p)
	}
	if fs := list(owner.want(200, "", "GET", fix+"es", nil), "items"); len(fs) != 0 {
		t.Fatalf("a preview wrote %v", fs)
	}
	owner.want(422, "VALIDATION", "POST", fix, in)
	owner.want(422, "VALIDATION", "POST", fix, map[string]any{"given": 50000, "change_to": "cash", "reason": "other"}, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", fix, map[string]any{"given": 10000, "change_to": "cash", "reason": "rider_typo"}, "Idempotency-Key", uniq("k"))
	key := uniq("k")
	r := owner.want(200, "", "POST", fix, in, "Idempotency-Key", key)
	if rc := r["cash"].(map[string]any); r["moved"] != float64(-38100) || rc["change_in"] != float64(0) || rc["change_cash"] != float64(38100) ||
		rc["change_fixes"] != float64(1) || rc["change_dispute_done_at"] == nil || rc["change_agreed"] != true {
		t.Fatalf("corrected %v; hand-worked 381.00 taken back, the customer's word closed by it", r)
	}
	// the same request again is the same answer; the same correction under a new key has nothing to correct
	if again := owner.want(200, "", "POST", fix, in, "Idempotency-Key", key); again["moved"] != float64(-38100) {
		t.Fatalf("asked again: %v", again)
	}
	owner.want(409, "CHANGE_FIX_SAME", "POST", fix, in, "Idempotency-Key", uniq("k"))
	fs := list(owner.want(200, "", "GET", fix+"es", nil), "items")
	if x := fs[0].(map[string]any); len(fs) != 1 || x["seq"] != float64(1) || x["reason"] != "not_agreed" || x["in_from"] != float64(38100) ||
		x["in_to"] != float64(0) || x["cash_from"] != float64(0) || x["cash_to"] != float64(38100) || x["way_from"] != "credit" || x["way_to"] != "cash" {
		t.Fatalf("the corrections %v; hand-worked one, 381.00 stored to none", fs)
	}
	owner.want(409, "INVALID_STATE", "POST", fmt.Sprintf("/merchant/cash-collections/%d/change-dispute/done", int64(cashB["id"].(float64))),
		map[string]any{"note": "asked the rider"})
	if g := said("store_change_fixed")["args"].(map[string]any); g["amount"] != "₱0" || g["was"] != "₱381" || g["back"] != "₱381" || g["balance"] != "₱31" {
		t.Fatalf("the customer is told %v; hand-worked 0 stored where 381 was, 381 back, balance 31", g)
	}
	o = cust.want(200, "", "GET", page, nil)
	if tc := o["tender_change"].(map[string]any); tc["store"] != float64(0) || tc["back"] != float64(38100) || tc["fixed"] != true || tc["dispute_done"] != true ||
		tc["dispute_note"] != nil {
		t.Fatalf("the customer's page after it: %v", tc)
	}
	es := list(cust.want(200, "", "GET", fmt.Sprintf("/customer/store-credits/%d/stored", f.branchID), nil), "items")
	if len(es) != 3 || es[0].(map[string]any)["kind"] != "change_revoke" || es[0].(map[string]any)["principal"] != float64(-38100) {
		t.Fatalf("the balance's entries %v; hand-worked 31.00 in, 381.00 in, 381.00 taken back", es)
	}

	// handed in: 150.00 of A, 119.00 of B and the 731.00 of change carried; counted, B is closed to corrections
	handIn := fmt.Sprintf("/merchant/branches/%d/riders/%d/hand-in", f.branchID, f.riderID)
	owner.want(409, "HAND_IN_DIFF", "POST", handIn, map[string]any{"returned": 138100}, "Idempotency-Key", uniq("k"))
	if h := owner.want(200, "", "POST", handIn, map[string]any{"returned": 100000}, "Idempotency-Key", uniq("k")); h["owed"] != float64(100000) ||
		h["count"] != float64(2) || h["float"] != float64(73100) {
		t.Fatalf("handed in %v; hand-worked 150.00 + 119.00 + 731.00 = 1,000.00", h)
	}
	owner.want(409, "CHANGE_FIX_CLOSED", "POST", fix, map[string]any{"given": 50000, "change_to": "credit", "reason": "way"}, "Idempotency-Key", uniq("k"))
	owner.want(409, "CHANGE_FIX_CLOSED", "POST", fix+"/preview", map[string]any{"given": 50000, "change_to": "credit", "reason": "way"})

	// the platform, by rider: one order with change stored (A, 31.00), one stored on a yes at the door, questioned and corrected (B)
	// the platform's own: a store's owner is nobody there
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/cash-rules/PH/change-riders", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/cash-rules/PH/change-riders?days=0", nil)
	var row map[string]any
	for _, x := range list(admin.want(200, "", "GET", "/admin/cash-rules/PH/change-riders?days=7", nil), "items") {
		if x := x.(map[string]any); int64(x["rider_id"].(float64)) == f.riderID {
			row = x
		}
	}
	if row == nil || row["orders"] != float64(1) || row["stored"] != float64(3100) || row["agreed"] != float64(1) || row["disputed"] != float64(1) ||
		row["fixed"] != float64(1) || row["branch_id"] != float64(f.branchID) {
		t.Fatalf("by rider %v; hand-worked 1 order storing 31.00, 1 on a yes, 1 questioned, 1 corrected", row)
	}

	// a key reads on the order what was said and what was done at the door
	keys := twoStepOwner(t, f)
	_, token := newOpenKey(t, keys, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	_, got := newOpenCall(t, token).want(200, "", "GET", "/orders/"+orderNo(t, ida))
	od := got["data"].(map[string]any)
	if c, _ := od["change"].(map[string]any); od["cash_tender"] != float64(50000) || od["change_to"] != "notes" || c == nil || c["to"] != "notes" ||
		c["given"] != float64(50000) || c["stored"] != float64(3100) || c["cash_back"] != float64(35000) {
		t.Fatalf("the key reads %v %v %v; hand-worked ₱500, 31.00 stored, 350.00 back", od["cash_tender"], od["change_to"], od["change"])
	}

	// a key that takes orders says the note and the way as the desk does: no
	// code, and no money moved by it (a key without 动钱 places it). Hand-worked:
	// ₱1,000 for 119.00, all of the 881.00 to be stored, nothing done at the door yet.
	_, desk := newOpenKey(t, keys, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderManual}})
	_, placed, _ := newOpenCall(t, desk).write(201, "", "POST", "/stores/"+b+"/manual-orders", body(100000, "credit"), "Idempotency-Key", uniq("idem"))
	pd := placed["data"].(map[string]any)
	if pd["cash_tender"] != float64(100000) || pd["change_to"] != "credit" || pd["change"] != nil {
		t.Fatalf("the key placed %v %v %v; hand-worked ₱1,000, all of the change stored, nothing done yet", pd["cash_tender"], pd["change_to"], pd["change"])
	}
	if o, err := a.GetOrder(ctx, openOrderID(t, pd["id"])); err != nil || o.TenderChange == nil || o.TenderChange.Store != 88100 || o.TenderChange.Back != 0 {
		t.Fatalf("the desk sees %+v, %v; hand-worked 881.00 to store", o.TenderChange, err)
	}
	newOpenCall(t, desk).write(422, "VALIDATION", "POST", "/stores/"+b+"/manual-orders", body(100000, "gold"), "Idempotency-Key", uniq("idem"))

	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("wallet check: %v", bad)
	}
}
