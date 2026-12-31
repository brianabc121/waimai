package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// totalOf is what an order's JSON says it comes to.
func totalOf(o map[string]any) any {
	t, _ := o["totals"].(map[string]any)
	return t["total"]
}

// What an outside courier handed over too much goes back to it, over HTTP
// (docs/PRICING_CHECK.md PS12): the edit's quote says so before it is saved,
// the cash page lists it, the people who refund by dish record it with a key
// once the courier delivered, the reconciliation counts it apart from the
// takings and the customer never sees any of it.
// Numbers worked by hand: tea 69.00, no tax, area Z 50.00: 119.00 cash on
// delivery, the courier hands over 119.00 as it leaves. Moved to Near on
// the way at 20.00 typed: 69.00 + 20.00 = 89.00, 119.00 − 89.00 = 30.00 is
// the courier's. The day: takings 89.00, drawer 89.00 + 30.00 = 119.00, and
// 89.00 once the 30.00 went back.
func TestCourierHandedOverTooMuchOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=0 WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	near, err := a.SaveZone(ctx, f.branchID, 0, app.ZoneInput{Name: "Near", Fee: 2000, Active: true})
	noErr(t, err)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	id, token := f.order(t, verifiedCustomer(t))
	base := fmt.Sprintf("/merchant/orders/%d", id)
	desk.want(200, "", "POST", base+"/accept", map[string]any{})
	packed(t, id)
	o := desk.want(200, "", "POST", base+"/courier", map[string]any{"service": "Lalamove", "rider": "Rico", "fee": 0, "hand": true,
		"check_digits": ticketTail(a, ctx, id), "due": 11900})
	if o["payment_status"] != "paid" || totalOf(o) != float64(11900) || o["courier_over"] != float64(0) {
		t.Fatalf("with the courier: %v %v, too much %v; hand-worked paid 119.00, nothing too much", o["payment_status"], totalOf(o),
			o["courier_over"])
	}
	moneyOK(t, "with the courier", id)

	// on the way the fee of the new address is typed (GZ9)
	move := map[string]any{"address_line": "2 Near Rd", "zone_id": near, "delivery_fee": 2000, "reason": "call"}
	q := owner.want(200, "", "POST", base+"/details/quote", move)
	if m, _ := q["money"].(map[string]any); m == nil || m["total_to"] != float64(8900) || m["courier_over_from"] != float64(0) ||
		m["courier_over_to"] != float64(3000) || m["overpaid_to"] != float64(0) {
		t.Fatalf("the quote: %v; hand-worked 89.00, the courier's too much 0 → 30.00, nothing the customer's", q["money"])
	}
	o = owner.want(200, "", "POST", base+"/details", move, "Idempotency-Key", uniq("k"))
	if totalOf(o) != float64(8900) || o["payment_status"] != "paid" || o["courier_over"] != float64(3000) ||
		o["courier_over_owed"] != float64(3000) || o["courier_over_open"] != false || o["overpaid"] != float64(0) ||
		o["courier_over_cash"] != float64(11900) || o["courier_over_by"] != "Lalamove" {
		t.Fatalf("moved on the way: %v %v, the courier's too much %v owed %v open %v, the customer's %v; hand-worked 89.00 paid, 30.00, "+
			"not yet, nothing", totalOf(o), o["payment_status"], o["courier_over"], o["courier_over_owed"], o["courier_over_open"],
			o["overpaid"])
	}
	moneyOK(t, "moved on the way", id)

	cashPage := fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID)
	line := func() map[string]any {
		t.Helper()
		list, _ := owner.want(200, "", "GET", cashPage, nil)["overpaid"].([]any)
		for _, x := range list {
			if m := x.(map[string]any); m["order_id"] == float64(id) {
				return m
			}
		}
		return nil
	}
	if l := line(); l == nil || l["to"] != "courier" || l["owed"] != float64(3000) || l["open"] != false || l["courier"] != "Lalamove" ||
		l["received"] != float64(11900) || l["total"] != float64(8900) || l["pay_type"] != "cash" {
		t.Fatalf("the cash page: %v; hand-worked the courier Lalamove handed 119.00, 89.00 needed, 30.00 owed, not yet", l)
	}
	url := base + "/overpaid-refunds"
	in := map[string]any{"to": "courier", "note": "现金退给跑腿"}
	owner.want(409, "OVERPAID_NOT_YET", "POST", url, in, "Idempotency-Key", uniq("k"))
	o = desk.want(200, "", "POST", base+"/courier/done", nil)
	if o["fulfillment_status"] != "delivered" || o["courier_over_open"] != true || o["courier_over_owed"] != float64(3000) {
		t.Fatalf("delivered: %v, open %v owed %v; hand-worked 30.00 to give back now", o["fulfillment_status"], o["courier_over_open"],
			o["courier_over_owed"])
	}
	if l := line(); l == nil || l["open"] != true {
		t.Fatalf("the cash page once delivered: %v; to give back now", l)
	}
	kitchen.want(403, "FORBIDDEN", "POST", url, in, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", url, in)
	owner.want(422, "VALIDATION", "POST", url, map[string]any{"to": "rider"}, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", url, map[string]any{"to": "courier", "amount": 3001}, "Idempotency-Key", uniq("k"))
	// the customer paid nothing too much
	owner.want(409, "NOT_OVERPAID", "POST", url, map[string]any{}, "Idempotency-Key", uniq("k"))

	day := func(d int) string { return time.Now().UTC().AddDate(0, 0, d).Format("2006-01-02") }
	recon := fmt.Sprintf("/merchant/branches/%d/reconcile?from=%s&to=%s", f.branchID, day(-1), day(1))
	sum := owner.want(200, "", "GET", recon, nil)
	if c, p := sum["cash"].(map[string]any), sum["overpaid"].(map[string]any); sum["total"] != float64(8900) ||
		c["counter"] != float64(8900) || c["courier_over"] != float64(3000) || c["expected"] != float64(11900) ||
		p["courier_in"] != float64(3000) || p["courier_out"] != float64(0) || p["courier_owed"] != float64(3000) ||
		p["courier_owed_orders"] != float64(1) || p["in"] != float64(0) || p["owed"] != float64(0) {
		t.Fatalf("the day before it went back: total %v cash %v overpaid %v; hand-worked takings 89.00, counter 89.00, the courier's 30.00, "+
			"drawer 119.00, 30.00 owed to one courier, nothing the customers'", sum["total"], c, p)
	}

	key := uniq("k")
	o = owner.want(200, "", "POST", url, in, "Idempotency-Key", key)
	rows, _ := o["courier_over_refunds"].([]any)
	if o["courier_over_back"] != float64(3000) || o["courier_over_owed"] != float64(0) || o["courier_over_open"] != false || len(rows) != 1 ||
		rows[0].(map[string]any)["amount"] != float64(3000) || rows[0].(map[string]any)["pay_type"] != "cash" ||
		len(o["overpaid_refunds"].([]any)) != 0 {
		t.Fatalf("given back: %v owed %v rows %v, the customer's %v; hand-worked 30.00 in cash, nothing owed, none the customer's",
			o["courier_over_back"], o["courier_over_owed"], rows, o["overpaid_refunds"])
	}
	// the answer lost, sent again with its key: the same, nothing twice
	o = owner.want(200, "", "POST", url, in, "Idempotency-Key", key)
	if rows, _ := o["courier_over_refunds"].([]any); len(rows) != 1 {
		t.Fatalf("sent again: %v; one row", rows)
	}
	owner.want(409, "NOT_OVERPAID", "POST", url, in, "Idempotency-Key", uniq("k"))
	if l := line(); l != nil {
		t.Fatalf("still on the cash page: %v", l)
	}
	moneyOK(t, "30.00 back to the courier", id)
	sum = owner.want(200, "", "GET", recon, nil)
	if c, p := sum["cash"].(map[string]any), sum["overpaid"].(map[string]any); sum["total"] != float64(8900) ||
		c["courier_over"] != float64(0) || c["expected"] != float64(8900) || p["courier_in"] != float64(3000) ||
		p["courier_out"] != float64(3000) || p["courier_owed"] != float64(0) || p["out"] != float64(0) {
		t.Fatalf("the day after: total %v cash %v overpaid %v; hand-worked takings 89.00, drawer 119.00 − 30.00 = 89.00, 30.00 in and "+
			"out, nothing owed, nothing back to customers", sum["total"], c, p)
	}

	// the customer's page: the amount, nothing of the courier's money
	page := newClient(t).want(200, "", "GET", "/customer/orders/"+token, nil)
	if totalOf(page) != float64(8900) || page["courier_over"] != float64(0) || page["courier_over_back"] != float64(0) ||
		page["courier_over_owed"] != float64(0) || page["courier_over_open"] != false || page["courier_over_refunds"] != nil ||
		page["courier_over_cash"] != nil || page["courier_over_by"] != nil {
		t.Fatalf("the customer's page: total %v, the courier's %v %v %v %v %v; hand-worked 89.00 and nothing of the courier's",
			totalOf(page), page["courier_over"], page["courier_over_back"], page["courier_over_owed"], page["courier_over_open"],
			page["courier_over_refunds"])
	}
}
