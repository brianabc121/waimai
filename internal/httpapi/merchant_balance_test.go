package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A merchant's balance with the platform over HTTP
// (docs/PLATFORM_FEE_DESIGN.md §13.6, §13.7): the platform's coupons on an
// order are in it the moment the order is completed; only the platform
// takes money out of it, each time once per key; the store reads it with
// its bills; a statement is the month's summary, not marked paid one by
// one and not what books the balance.
//
//	a tea of 69.00 with a coupon of the platform's of 50.00, delivered:
//	owed 3.45 (69.00 × 5%, the coupon is the platform's own money); balance 50.00
//	3.45 moved to the fees: balance 50.00 − 3.45 = 46.55, owed 0
//	46.56 cannot be transferred (46.55 at most); 46.55 transferred: balance 0
//	that transfer taken back: balance 46.55
//	the round of the worker afterwards books nothing more: balance 46.55
//	the tea goes back: the coupon's 50.00 comes back out, 46.55 − 50.00 = −3.45;
//	its fee of 3.45 comes back in the fee book: −3.45 owed (paid ahead)
func TestPlatformFeeBalanceOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, admin := login(t, f.owner), login(t, f.cashier), adminClient(t)
	stranger := login(t, newFixture(t).owner)
	// the customer holds a coupon of the platform's; the quote takes it by itself
	cust, phone := newClient(t), newPhone()
	code := cust.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})["dev_code"].(string)
	cust.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": code})
	var batch int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, currency, value, threshold, valid_days)
		VALUES ('platform', 'platform_free', 'manual', 'platform_free', 'PHP', 5000, 0, 30) RETURNING id`).Scan(&batch))
	_, err := a.DB.Exec(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, currency, name, value,
			threshold, source, expires_at)
		SELECT b.id, c.id, b.issuer, b.kind, b.branch_id, b.currency, b.name, b.value, b.threshold, b.source, now() + interval '30 days'
		FROM coupon_batches b, customers c WHERE b.id = $1 AND c.phone = $2`, batch, phone)
	noErr(t, err)
	order, merchant := feeDeliveredTo(t, f, cust)
	var subsidy, booked int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT platform_subsidy, COALESCE(subsidy_booked, 0) FROM orders WHERE id = $1`, order).Scan(&subsidy, &booked))
	if subsidy != 5000 || booked != 5000 {
		t.Fatalf("the order's coupon of the platform's: %d, in the balance %d; want 50.00 both", subsidy, booked)
	}

	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	bills := fmt.Sprintf("/merchant/branches/%d/bills/summary?from=%s&to=%s", f.branchID, day, day)
	take := fmt.Sprintf("/admin/merchant-balances/%d/withdraw", merchant)
	list := fmt.Sprintf("/admin/merchant-balances?merchant=%d", merchant)
	balance := func(step string, want float64) map[string]any {
		t.Helper()
		sum := owner.want(200, "", "GET", bills, nil)
		bals := sum["balances"].([]any)
		if len(bals) != 1 || bals[0].(map[string]any)["balance"].(float64) != want {
			t.Fatalf("%s: the store reads the balance %v, want %v", step, bals, want)
		}
		return sum
	}
	owed := func(step string, want float64) {
		t.Helper()
		books := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/fees", f.branchID), nil)["books"].([]any)
		if got := books[0].(map[string]any)["due"].(float64); got != want {
			t.Fatalf("%s: the store reads %v owed, want %v", step, got, want)
		}
	}
	sum := balance("the order is delivered", 5000)
	owed("the coupon takes nothing off the fees", 345)
	if st := sum["settlements"].([]any); len(st) != 0 {
		t.Fatalf("the store reads a statement before the month is over: %v", st)
	}
	if b := sum["balances"].([]any)[0].(map[string]any); b["fee_due"] != nil || b["merchant_name"] != nil {
		t.Fatalf("the store is told what only the platform reads: %v", b)
	}
	// who does not see the bills does not see the balance; another merchant's nobody
	desk.want(403, "FORBIDDEN", "GET", bills, nil)
	stranger.want(404, "NOT_FOUND", "GET", bills, nil)

	// only the platform takes money out, and each time with a key
	move := map[string]any{"currency": "PHP", "kind": "fee", "amount": 345, "note": "用于充值商家服务费", "fee_note": "商家余额充值"}
	for _, c := range []*client{newClient(t), owner} {
		c.want(401, "UNAUTHENTICATED", "GET", "/admin/merchant-balances", nil)
		c.want(401, "UNAUTHENTICATED", "POST", take, move, "Idempotency-Key", uniq("k"))
		c.want(401, "UNAUTHENTICATED", "POST", "/admin/merchant-withdrawals/1/revoke", map[string]any{"note": "写错了"}, "Idempotency-Key", uniq("k"))
	}
	admin.want(422, "VALIDATION", "POST", take, move)
	admin.want(422, "VALIDATION", "POST", take, map[string]any{"currency": "PHP", "kind": "fee", "amount": 345, "note": "用于充值商家服务费"},
		"Idempotency-Key", uniq("k"))
	key := uniq("k")
	w := admin.want(200, "", "POST", take, move, "Idempotency-Key", key)["withdrawal"].(map[string]any)
	if w["kind"] != "fee" || w["amount"].(float64) != 345 || w["note"] != "用于充值商家服务费" || w["fee_note"] != "商家余额充值" {
		t.Fatalf("the move: %v", w)
	}
	// the same key again: the same move
	if again := admin.want(200, "", "POST", take, move, "Idempotency-Key", key)["withdrawal"].(map[string]any); again["id"] != w["id"] {
		t.Fatalf("the same key wrote another move: %v, %v", w["id"], again["id"])
	}
	sum = balance("3.45 moved to the fees", 4655)
	owed("3.45 moved to the fees", 0)
	if ws := sum["withdrawals"].([]any); len(ws) != 1 || ws[0].(map[string]any)["fee_note"] != "商家余额充值" || ws[0].(map[string]any)["by"] != nil {
		t.Fatalf("the store reads what was taken out: %v", ws)
	}
	// the fee book's own line says where the money came from
	lines := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/fees/lines?kind=fee_offset", f.branchID), nil)["lines"].([]any)
	if len(lines) != 1 || lines[0].(map[string]any)["amount"].(float64) != -345 || lines[0].(map[string]any)["note"] != "商家余额充值" {
		t.Fatalf("the fee book's line: %v", lines)
	}

	pay := func(amount int) map[string]any {
		return map[string]any{"currency": "PHP", "kind": "payout", "amount": amount, "paid_on": day, "transfer_ref": "BDO-4655"}
	}
	short := admin.want(409, "MB_SHORT", "POST", take, pay(4656), "Idempotency-Key", uniq("k"))
	if most := short["error"].(map[string]any)["details"].(map[string]any)["most"].(float64); most != 4655 {
		t.Fatalf("at most %v can be transferred, hand-worked 46.55", most)
	}
	admin.want(422, "VALIDATION", "POST", take, map[string]any{"currency": "PHP", "kind": "payout", "amount": 4655, "paid_on": day},
		"Idempotency-Key", uniq("k"))
	p := admin.want(200, "", "POST", take, pay(4655), "Idempotency-Key", uniq("k"))["withdrawal"].(map[string]any)
	balance("46.55 transferred", 0)

	// the platform reads the balance beside what is owed
	board := admin.want(200, "", "GET", list, nil)
	if b := board["balances"].([]any); len(b) != 1 || b[0].(map[string]any)["balance"].(float64) != 0 ||
		b[0].(map[string]any)["coupon_in"].(float64) != 5000 || b[0].(map[string]any)["paid_out"].(float64) != 4655 ||
		b[0].(map[string]any)["to_fee"].(float64) != 345 || b[0].(map[string]any)["fee_due"].(float64) != 0 {
		t.Fatalf("the platform reads the balance: %v", b)
	}
	if ws := board["withdrawals"].([]any); len(ws) != 2 {
		t.Fatalf("the platform reads what was taken out: %v", ws)
	}

	// taken back with its reason, once per key
	back := fmt.Sprintf("/admin/merchant-withdrawals/%.0f/revoke", p["id"].(float64))
	admin.want(422, "VALIDATION", "POST", back, map[string]any{"note": ""}, "Idempotency-Key", uniq("k"))
	admin.want(422, "VALIDATION", "POST", back, map[string]any{"note": "流水号记错了"})
	r := admin.want(200, "", "POST", back, map[string]any{"note": "流水号记错了"}, "Idempotency-Key", uniq("k"))["withdrawal"].(map[string]any)
	if r["status"] != "revoked" || r["revoke_note"] != "流水号记错了" {
		t.Fatalf("the transfer taken back: %v", r)
	}
	admin.want(409, "INVALID_STATE", "POST", back, map[string]any{"note": "流水号记错了"}, "Idempotency-Key", uniq("k"))
	balance("the transfer taken back", 4655)
	owed("the fees are another book", 0)

	// the month's statement, written when the month is over, is its summary:
	// it books nothing (the order is in the balance already) and none is
	// marked paid one by one
	// (the middle of the month before by the store's clock: a month before
	// 0:30 on the 31st there is, for the database's clock, still this month)
	_, err = a.DB.Exec(ctx, `UPDATE orders o SET completed_at = m.at, created_at = m.at FROM (
		SELECT (date_trunc('month', now() AT TIME ZONE 'Asia/Manila') - interval '15 days') AT TIME ZONE 'Asia/Manila' AS at) m WHERE o.id = $1`, order)
	noErr(t, err)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	sum = balance("the round of the worker afterwards", 4655)
	if st := sum["settlements"].([]any); len(st) != 1 || st[0].(map[string]any)["amount"].(float64) != 5000 || st[0].(map[string]any)["booked_at"] != nil {
		t.Fatalf("the store reads its statement: %v", st)
	}
	var found bool
	for _, x := range admin.want(200, "", "GET", "/admin/settlements", nil)["settlements"].([]any) {
		s := x.(map[string]any)
		if s["branch_id"].(float64) == float64(f.branchID) {
			found = s["amount"].(float64) == 5000 && s["orders"].(float64) == 1 && s["booked_at"] == nil && s["status"] == nil
		}
	}
	if !found {
		t.Fatal("the platform does not read the store's statement as the month's summary")
	}
	admin.want(404, "NOT_FOUND", "POST", "/admin/settlements/1/paid", map[string]any{"paid_on": day, "transfer_ref": "BDO-1"}, "Idempotency-Key", uniq("k"))

	// the tea goes back afterwards (§13.8): asked first, the answer says the
	// coupon's 50.00 comes back out of the balance, and nothing is written;
	// the refund takes it out of the 46.55 there: 3.45 short, which the
	// store and the platform read, and nothing leaves the balance. The fee
	// of 3.45 comes back in its own book: paid ahead
	var line int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM order_items WHERE order_id = $1`, order).Scan(&line))
	refunds := fmt.Sprintf("/merchant/orders/%d/refunds", order)
	tea := []map[string]any{{"item_id": line, "qty": 1}}
	q := owner.want(200, "", "POST", refunds, map[string]any{"lines": tea, "reason_kind": "store", "dry": true})["quote"].(map[string]any)
	if q["subsidy_back"].(float64) != 5000 {
		t.Fatalf("asked what giving the tea back takes back: %v, want 50.00", q["subsidy_back"])
	}
	balance("asked only", 4655)
	done := owner.want(200, "", "POST", refunds, map[string]any{"lines": tea, "reason_kind": "store", "reason": "洒了", "method": "现金",
		"amount": q["suggested"]}, "Idempotency-Key", uniq("k"))["quote"].(map[string]any)
	if done["subsidy_back"].(float64) != 5000 {
		t.Fatalf("the tea given back takes back %v, want 50.00", done["subsidy_back"])
	}
	sum = balance("the tea given back", -345)
	if b := sum["balances"].([]any)[0].(map[string]any); b["taken_back"].(float64) != 5000 || b["coupon_in"].(float64) != 5000 {
		t.Fatalf("the store reads what the refund took back: %v", b)
	}
	owed("the fee comes back in its own book", -345)
	board = admin.want(200, "", "GET", list, nil)
	if b := board["balances"].([]any); len(b) != 1 || b[0].(map[string]any)["balance"].(float64) != -345 || b[0].(map[string]any)["taken_back"].(float64) != 5000 {
		t.Fatalf("the platform reads what the refund took back: %v", b)
	}
	short = admin.want(409, "MB_SHORT", "POST", take, map[string]any{"currency": "PHP", "kind": "payout", "amount": 1, "paid_on": day, "transfer_ref": "BDO-1"},
		"Idempotency-Key", uniq("k"))
	if most := short["error"].(map[string]any)["details"].(map[string]any)["most"].(float64); most != 0 {
		t.Fatalf("at most %v can be transferred out of a balance below 0, want 0", most)
	}
}
