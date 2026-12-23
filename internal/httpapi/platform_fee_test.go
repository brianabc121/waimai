package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's fee over HTTP (docs/PLATFORM_FEE_DESIGN.md §4.4, §4.6,
// §4.12): a store reads its merchant's fee book with the bills permission
// and nobody else's; the platform reads every merchant's and sets the rates.
// A tea of 69.00 ordered in the mall, delivery 50.00: 69.00 × 5% = 3.45.
func TestPlatformFeeOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, admin := login(t, f.owner), login(t, f.cashier), adminClient(t)
	other := newFixture(t)
	stranger := login(t, other.owner)
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchant))
	base := fmt.Sprintf("/merchant/branches/%d/fees", f.branchID)
	feeURL := fmt.Sprintf("/merchant/orders/%d/fee", id)

	// before the door: what it will be, nothing owed
	est := owner.want(200, "", "GET", feeURL, nil)["fee"].(map[string]any)
	if est["state"] != "estimate" || est["fee"].(float64) != 345 || est["base"].(float64) != 6900 || est["source"] != "mall" ||
		est["rate_bp"].(float64) != 500 {
		t.Fatalf("estimate: %v", est)
	}
	sum := owner.want(200, "", "GET", base, nil)
	if b := sum["books"].([]any); len(b) != 1 || b[0].(map[string]any)["due"].(float64) != 0 || len(sum["rates"].([]any)) != 18 {
		t.Fatalf("before the door: %v", sum)
	}

	staff := app.Actor{Type: "staff", ID: 1}
	o, err := a.Accept(ctx, id, 0, staff)
	noErr(t, err)
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, id, 1, o.ManifestVersion, staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.riderID, staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, f.riderID)
	noErr(t, err)
	_, err = checkedHandoff(a, ctx, id, staff)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, f.riderID, o.Totals.Total)
	noErr(t, err)

	// the store's pages: those who see the bills, of their own store only
	for _, url := range []string{base, base + "/lines", base + "/period?from=2026-01-01&to=2026-01-02", feeURL} {
		desk.want(403, "FORBIDDEN", "GET", url, nil)
		stranger.want(404, "NOT_FOUND", "GET", url, nil) // another merchant's: there is no such store or order
		newClient(t).want(401, "UNAUTHENTICATED", "GET", url, nil)
	}
	sum = owner.want(200, "", "GET", base, nil)
	book := sum["books"].([]any)[0].(map[string]any)
	if book["currency"] != "PHP" || book["due"].(float64) != 345 || book["month_fee"].(float64) != 345 || sum["merchant_id"].(float64) != float64(merchant) {
		t.Fatalf("the store's summary: %v", sum)
	}
	lines := owner.want(200, "", "GET", base+"/lines", nil)["lines"].([]any)
	if len(lines) != 1 {
		t.Fatalf("lines: %v", lines)
	}
	l := lines[0].(map[string]any)
	if l["kind"] != "fee_charge" || l["amount"].(float64) != 345 || l["due_after"].(float64) != 345 || l["order_id"].(float64) != float64(id) ||
		l["source"] != "mall" || l["rate_bp"].(float64) != 500 || l["base"].(float64) != 6900 || l["merchant_name"] != nil {
		t.Fatalf("the line: %v", l)
	}
	owner.want(422, "VALIDATION", "GET", base+"/lines?kind=topup", nil)
	owner.want(422, "VALIDATION", "GET", base+"/period?from=x&to=y", nil)
	day := func(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }
	period := owner.want(200, "", "GET", base+"/period?from="+day(-1)+"&to="+day(1), nil)
	if period["orders"].(float64) != 1 || period["charged"].(float64) != 345 || period["net"].(float64) != 345 || period["due"].(float64) != 345 {
		t.Fatalf("the period: %v", period)
	}
	got := owner.want(200, "", "GET", feeURL, nil)["fee"].(map[string]any)
	if got["state"] != "charged" || got["fee"].(float64) != 345 || got["charged"].(float64) != 345 {
		t.Fatalf("the order's fee: %v", got)
	}
	// the bills carry it per order (FW11); the customer's order does not
	bills := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/bills?from=%s&to=%s", f.branchID, day(-1), day(1)), nil)
	if bo := bills["orders"].([]any); len(bo) != 1 || bo[0].(map[string]any)["platform_fee"].(float64) != 345 ||
		bills["sum"].(map[string]any)["platform_fee"].(float64) != 345 {
		t.Fatalf("the bills: %v", bills)
	}
	mine := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if raw, _ := json.Marshal(mine); bytes.Contains(raw, []byte("platform_fee")) || bytes.Contains(raw, []byte("fee_")) {
		t.Fatalf("the customer's order carries the platform's fee: %s", raw)
	}

	// the platform's pages
	for _, c := range []*client{newClient(t), owner} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/fees/merchants", nil)
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/fees/lines", nil)
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/fees/rates", nil)
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/fees/rates", map[string]any{}, "Idempotency-Key", uniq("k"))
	}
	one := admin.want(200, "", "GET", fmt.Sprintf("/admin/fees/merchants/%d", merchant), nil)
	if one["books"].([]any)[0].(map[string]any)["due"].(float64) != 345 {
		t.Fatalf("the merchant as the platform sees it: %v", one)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/fees/merchants/999999999", nil)
	if rows := admin.want(200, "", "GET", "/admin/fees/merchants", nil)["rows"].([]any); len(rows) < 1 {
		t.Fatalf("the platform's list: %v", rows)
	}
	al := admin.want(200, "", "GET", fmt.Sprintf("/admin/fees/lines?merchant_id=%d", merchant), nil)["lines"].([]any)
	if len(al) != 1 || al[0].(map[string]any)["merchant_name"] != "H" {
		t.Fatalf("the platform's lines: %v", al)
	}
	board := admin.want(200, "", "GET", "/admin/fees/rates", nil)
	if len(board["rates"].([]any)) < 6 || board["raise_days"].(float64) != 7 {
		t.Fatalf("the rates: %v", board)
	}
	rate := map[string]any{"scope": "merchant", "merchant_id": merchant, "kinds": []string{"goods"}, "source": "mall", "rate_bp": 300}
	admin.want(422, "VALIDATION", "POST", "/admin/fees/rates", rate) // no key
	key := uniq("k")
	saved := admin.want(200, "", "POST", "/admin/fees/rates", rate, "Idempotency-Key", key)["rates"].([]any)
	again := admin.want(200, "", "POST", "/admin/fees/rates", rate, "Idempotency-Key", key)["rates"].([]any)
	first := saved[0].(map[string]any)
	if len(saved) != 1 || first["state"] != "now" || first["rate_bp"].(float64) != 300 || again[0].(map[string]any)["id"] != first["id"] {
		t.Fatalf("saved: %v / %v", saved, again)
	}
	rate["rate_bp"] = 400
	admin.want(422, "FEE_RAISE_NOTICE", "POST", "/admin/fees/rates", rate, "Idempotency-Key", uniq("k"))
	rate["starts_at"] = time.Now().Add(8 * 24 * time.Hour).Format(time.RFC3339)
	next := admin.want(200, "", "POST", "/admin/fees/rates", rate, "Idempotency-Key", uniq("k"))["rates"].([]any)[0].(map[string]any)
	if next["state"] != "next" {
		t.Fatalf("a rate to come: %v", next)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/fees/rates/%.0f/cancel", next["id"].(float64)), nil)
	admin.want(409, "FEE_RATE_BEGUN", "POST", fmt.Sprintf("/admin/fees/rates/%.0f/cancel", first["id"].(float64)), nil)
	admin.want(404, "NOT_FOUND", "POST", "/admin/fees/rates/999999999/cancel", nil)
	// the store sees its own rate
	for _, r := range owner.want(200, "", "GET", base, nil)["rates"].([]any) {
		if m := r.(map[string]any); m["kind"] == "goods" && m["source"] == "mall" && (m["rate_bp"].(float64) != 300 || m["scope"] != "merchant") {
			t.Fatalf("the store's rate: %v", m)
		}
	}

	// the tea refunded: the 3.45 goes back, at the rate the order was placed under
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/refunds", id), map[string]any{
		"lines": []map[string]any{{"item_id": o.Items[0].ID, "qty": 1}}, "reason": "凉了", "method": "现金", "reason_kind": "customer"},
		"Idempotency-Key", uniq("k"))
	lines = owner.want(200, "", "GET", base+"/lines", nil)["lines"].([]any)
	if len(lines) != 2 || lines[0].(map[string]any)["kind"] != "fee_return" || lines[0].(map[string]any)["amount"].(float64) != -345 ||
		lines[0].(map[string]any)["due_after"].(float64) != 0 {
		t.Fatalf("after the refund: %v", lines)
	}
	if bad, err := a.CheckOrderMoney(ctx, id); err != nil || bad != nil {
		t.Fatalf("the order after it all: %v %v", bad, err)
	}
}
