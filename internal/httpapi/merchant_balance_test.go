package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A merchant's balance with the platform over HTTP
// (docs/PLATFORM_FEE_DESIGN.md §13.6): only the platform takes money out of
// it, each time once per key; the store reads it with its bills; a
// statement is not marked paid one by one any more.
//
//	owed 3.45 (69.00 × 5%); a coupon statement of 50.00: balance 50.00, still 3.45 owed
//	3.45 moved to the fees: balance 50.00 − 3.45 = 46.55, owed 0
//	46.56 cannot be transferred (46.55 at most); 46.55 transferred: balance 0
//	that transfer taken back: balance 46.55
func TestPlatformFeeBalanceOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, admin := login(t, f.owner), login(t, f.cashier), adminClient(t)
	stranger := login(t, newFixture(t).owner)
	_, merchant := feeDelivered(t, f)
	_, err := a.DB.Exec(ctx, `INSERT INTO platform_settlements (branch_id, month, currency, orders, amount)
		VALUES ($1, (date_trunc('month', now() AT TIME ZONE 'Asia/Manila') - interval '1 month')::date, 'PHP', 1, 5000)`, f.branchID)
	noErr(t, err)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)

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
	sum := balance("the statement", 5000)
	owed("the statement takes nothing off the fees", 345)
	if st := sum["settlements"].([]any); len(st) != 1 || st[0].(map[string]any)["amount"].(float64) != 5000 || st[0].(map[string]any)["booked_at"] == nil {
		t.Fatalf("the store reads its statement: %v", st)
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

	// the statements are listed with when they went into the balance; none is marked paid one by one
	var found bool
	for _, x := range admin.want(200, "", "GET", "/admin/settlements", nil)["settlements"].([]any) {
		s := x.(map[string]any)
		if s["branch_id"].(float64) == float64(f.branchID) {
			found = s["amount"].(float64) == 5000 && s["booked_at"] != nil && s["status"] == nil
		}
	}
	if !found {
		t.Fatal("the platform does not read the store's statement as booked")
	}
	admin.want(404, "NOT_FOUND", "POST", "/admin/settlements/1/paid", map[string]any{"paid_on": day, "transfer_ref": "BDO-1"}, "Idempotency-Key", uniq("k"))
}
