package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// moneyKey is a key's account with an api_keys row: 动钱 on, capCents a
// day in pesos. It returns the actor and the key's id.
func moneyKey(t *testing.T, branchID, capCents int64) (app.Actor, int64) {
	t.Helper()
	ctx := context.Background()
	key := keyActor(t)
	var keyID int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO api_keys (merchant_id, user_id, name, hash, last4, perms, money, money_caps,
		created_by)
		SELECT b.merchant_id, $2, 'ERP', decode(md5($3), 'hex'), 'abcd', '{}', true, jsonb_build_object('PHP', $4::bigint),
			(SELECT user_id FROM user_branch_roles WHERE branch_id = b.id AND role = 'owner' LIMIT 1)
		FROM branches b WHERE b.id=$1 RETURNING id`, branchID, key.ID, uniq("hash"), capCents).Scan(&keyID))
	return key, keyID
}

// movedToday is what the key moved, by kind, and in all.
func movedToday(t *testing.T, keyID int64) (map[string]int64, int64) {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind, sum(amount) FROM api_money_moves WHERE key_id=$1 GROUP BY 1`, keyID)
	noErr(t, err)
	defer rows.Close()
	out, all := map[string]int64{}, int64(0)
	for rows.Next() {
		var k string
		var v int64
		noErr(t, rows.Scan(&k, &v))
		out[k] = v
		all += v
	}
	noErr(t, rows.Err())
	return out, all
}

// The open API's money writes, batch 4 (docs/OPEN_API_DESIGN.md §6.6, rule
// KF6, sample KF-B2): a key with 动钱 refunds into the store balance, voids,
// gives a discount at checkout; each counts against its daily cap, a retry
// with the same key counts once, over the cap nothing of the write stays,
// a person at the back office is never counted. Every order is checked
// after every step (docs/PRICING_CHECK.md §5), the balances at the end
// (docs/BALANCE_CHECK.md §6).
func TestOpenMoneyMoves(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	ctx, a := context.Background(), testApp
	// KF-B2's goods: 120.00 and 180.00
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET price = CASE id WHEN $1 THEN 12000 ELSE 18000 END WHERE id IN ($1, $2)`, s.tea, s.water)
	noErr(t, err)
	key, keyID := moneyKey(t, s.branchID, 500000) // ₱5,000.00 a day
	cust, phone := customer(t)
	both := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}

	// KF-B2: A is 300.00 paid at the counter, nothing from the balance; the
	// key gives the 120.00 back into the customer's store balance, the
	// customer's fault, saying it expects 120.00
	o, err := s.placeAs(t, phone, "pickup", both, false, nil)
	noErr(t, err)
	if o.Totals.Total != 30000 {
		t.Fatalf("A total %d, hand-worked 30000", o.Totals.Total)
	}
	o = finishPickup(t, o, s.staff)
	checked(t, "KF-B2 A paid", o.ID)
	tea := itemByName(o, "tea").ID
	in := app.RefundInput{Lines: refundLines(tea, 1), Reason: "凉了", ReasonKind: "customer", ToCredit: true, Consent: "chat",
		Expect: i64(18000), IdemKey: "open:K:7f3a"}
	_, _, err = a.Refund(ctx, o.ID, in, key)
	wantCode(t, err, "QUOTE_CHANGED")
	in.Expect = i64(12000)
	q, _, err := a.Refund(ctx, o.ID, in, key)
	noErr(t, err)
	if q.RefundID == 0 || q.CreditPart != 0 || q.CashPart != 12000 {
		t.Fatalf("KF-B2 refund %+v, hand-worked 120.00 of cash into the balance", q)
	}
	checked(t, "KF-B2 refunded by the key", o.ID)
	wantBooks(t, "KF-B2", storeBooks(t, s.branchID), map[string]int64{"store_refund": -12000})
	if c := creditAt(t, cust, s.branchID); c != 12000 {
		t.Fatalf("balance %d, hand-worked 12000", c)
	}
	if by, all := movedToday(t, keyID); all != 12000 || by[app.MoveRefund] != 12000 {
		t.Fatalf("moved %v, hand-worked refund 12000", by)
	}
	var event int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT (previous->>'amount')::bigint FROM open_events WHERE type='order.refunded' AND object_id=$1`,
		o.ID).Scan(&event))
	if event != 12000 {
		t.Fatalf("order.refunded says %d", event)
	}
	// the same key again: the first refund, nothing more
	q2, _, err := a.Refund(ctx, o.ID, in, key)
	noErr(t, err)
	if q2.RefundID != q.RefundID {
		t.Fatalf("replayed refund %d, first %d", q2.RefundID, q.RefundID)
	}
	checked(t, "KF-B2 the same key again", o.ID)
	wantBooks(t, "KF-B2 again", storeBooks(t, s.branchID), map[string]int64{"store_refund": -12000})
	if c := creditAt(t, cust, s.branchID); c != 12000 {
		t.Fatalf("balance after the retry %d, hand-worked 12000", c)
	}
	if _, all := movedToday(t, keyID); all != 12000 {
		t.Fatalf("moved %d after the retry, hand-worked 12000", all)
	}

	// B: 300.00 taken at the counter later; the key voids the water
	// (180.00 less) and makes it 100.00 to pay (a round-off of 20.00)
	b, err := s.placeAs(t, phone, "pickup", both, false, nil)
	noErr(t, err)
	b, err = a.Accept(ctx, b.ID, 0, s.staff)
	noErr(t, err)
	checked(t, "B accepted", b.ID)
	v, err := a.VoidLine(ctx, itemByName(b, "water").ID, app.VoidInput{Reason: "没货", ReasonKind: "store", ExpectedVersion: b.Version}, key, false)
	noErr(t, err)
	if v.Quote.Less != 18000 || v.Order.Totals.Total != 12000 {
		t.Fatalf("void: less %d total %d, hand-worked 18000, 12000", v.Quote.Less, v.Order.Totals.Total)
	}
	checked(t, "B water voided by the key", b.ID)
	_, err = a.SetOrderAdjustExpect(ctx, b.ID, 0, app.Adjust{Mode: "set_total", Amount: 10000, Reason: "老客"}, i64(11000), key)
	wantCode(t, err, "QUOTE_CHANGED")
	b, err = a.SetOrderAdjustExpect(ctx, b.ID, 0, app.Adjust{Mode: "set_total", Amount: 10000, Reason: "老客"}, i64(10000), key)
	noErr(t, err)
	if b.Totals.Total != 10000 || b.Totals.RoundOff != 2000 {
		t.Fatalf("discount: total %d round-off %d, hand-worked 10000, 2000", b.Totals.Total, b.Totals.RoundOff)
	}
	checked(t, "B discount by the key", b.ID)
	// the same discount again moves nothing more
	b, err = a.SetOrderAdjustExpect(ctx, b.ID, 0, app.Adjust{Mode: "set_total", Amount: 10000, Reason: "老客"}, i64(10000), key)
	noErr(t, err)
	checked(t, "B the same discount again", b.ID)
	by, all := movedToday(t, keyID)
	if all != 32000 || by[app.MoveVoid] != 18000 || by[app.MoveDiscount] != 2000 {
		t.Fatalf("moved %v (%d), hand-worked refund 12000 + void 18000 + discount 2000 = 32000", by, all)
	}
	// KF6 catches a count that is not the void's own amount
	_, err = a.DB.Exec(ctx, `UPDATE api_money_moves SET amount = amount + 1 WHERE key_id=$1 AND kind='void'`, keyID)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, b.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE api_money_moves SET amount = amount - 1 WHERE key_id=$1 AND kind='void'`, keyID)
	noErr(t, err)
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "KF6 1 ") {
		t.Fatalf("a void counted 180.01 gave %v, want KF6", problems)
	}
	checked(t, "B counted right again", b.ID)

	// the owner lowers the cap to 400.00: 320.00 + B's last 100.00 = 420.00
	// is over it, and nothing of the refund stays; the staff's own refund
	// is not the key's
	b = finishPickup(t, b, s.staff)
	checked(t, "B paid", b.ID)
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money_caps='{"PHP": 40000}' WHERE id=$1`, keyID)
	noErr(t, err)
	bt := itemByName(b, "tea").ID
	_, _, err = a.Refund(ctx, b.ID, app.RefundInput{Lines: refundLines(bt, 1), Reason: "x", PayType: "cash", Method: "现金",
		Expect: i64(10000), IdemKey: "open:K:b1"}, key)
	wantCode(t, err, "API_MONEY_CAP")
	var refunds int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM order_refunds WHERE order_id=$1`, b.ID).Scan(&refunds))
	if refunds != 0 {
		t.Fatalf("over the cap left %d refunds", refunds)
	}
	checked(t, "B refused over the cap", b.ID)
	if _, all := movedToday(t, keyID); all != 32000 {
		t.Fatalf("moved %d after the refusal, hand-worked 32000", all)
	}
	_, _, err = a.Refund(ctx, b.ID, app.RefundInput{Lines: refundLines(bt, 1), Reason: "x", PayType: "cash", Method: "现金"}, s.staff)
	noErr(t, err)
	checked(t, "B refunded by the staff", b.ID)
	if _, all := movedToday(t, keyID); all != 32000 {
		t.Fatalf("the staff's refund counted: %d", all)
	}

	// 动钱 turned off: the key moves nothing
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money=false, money_caps='{}' WHERE id=$1`, keyID)
	noErr(t, err)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "water").ID, 1), Reason: "x", PayType: "cash",
		Method: "现金", IdemKey: "open:K:c1"}, key)
	wantCode(t, err, "KEY_NOT_ALLOWED")
	checked(t, "A refused without 动钱", o.ID)
	wantBooks(t, "end", storeBooks(t, s.branchID), map[string]int64{"store_refund": -12000})
	walletClean(t)
}

// A key brings no approval (X-Approval is refused at the door): refunding
// into a balance above the store's approval line, and past its daily limit
// for one person, it is held by its own daily cap the owner set instead
// (docs/OPEN_API_DESIGN.md §6.6). A person is still held as before.
func TestOpenKeyRefundIntoBalanceByItsCap(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	owner := ownerOf(t, s.branchID)
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 1000, DailyLimit: 3000}, owner))
	key, keyID := moneyKey(t, s.branchID, 10000) // ₱100.00 a day
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 4, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	checked(t, "paid", o.ID)
	chicken := itemByName(o, "chicken").ID
	give := func(amount int64, actor app.Actor) error {
		_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(chicken, 1), Reason: "x", ToCredit: true,
			Consent: "in_person", Amount: &amount}, actor)
		return err
	}
	wantCode(t, give(2000, s.staff), "CREDIT_NEEDS_APPROVAL")
	noErr(t, give(2000, key)) // over the 10.00 line
	checked(t, "20.00 by the key", o.ID)
	noErr(t, give(1500, key)) // 35.00 today, over the 30.00 a day
	checked(t, "15.00 more by the key", o.ID)
	wantCode(t, give(7000, key), "API_MONEY_CAP") // 35.00 + 70.00 > 100.00
	checked(t, "70.00 over the cap", o.ID)
	if c := creditAt(t, cust, s.branchID); c != 3500 {
		t.Fatalf("balance %d, hand-worked 20.00 + 15.00 = 3500", c)
	}
	if _, all := movedToday(t, keyID); all != 3500 {
		t.Fatalf("moved %d, hand-worked 3500", all)
	}
	wantBooks(t, "end", storeBooks(t, s.branchID), map[string]int64{"store_refund": -3500})
	walletClean(t)
}

// KF-B1 (docs/OPEN_API_DESIGN.md §13.3, BALANCE_CHECK.md §4): a key with
// 动钱 (₱5,000.00 a day) tops customers up at the store's offer "pay 1,000
// get 100": the customer reads out the texted code; the same key again
// books once; the cap counts what was taken in, then what an undone top-up
// and a payback gave back out. A top-up above the store's approval line
// needs stored.cashout on the key; a payback above the owner's line is held
// by the cap. The books are checked after every step.
func TestOpenStoredMoves(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, s.branchID)
	noErr(t, err)
	noErr(t, a.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 5000000}))
	owner := ownerOf(t, s.branchID)
	noErr(t, a.AcceptStoredTerms(ctx, s.branchID, owner))
	_, err = a.SaveStoredCampaign(ctx, s.branchID, 0, app.StoredCampaignInput{Name: "充 1000 送 100", CustomOK: true, CustomMin: 10000,
		ApproveOver: i64(200000), Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 10000}}}, owner)
	noErr(t, err)
	ov, err := a.StoredOverview(ctx, s.branchID)
	noErr(t, err)
	tier := ov.Campaigns[0].Tiers[0].ID
	key, keyID := moneyKey(t, s.branchID, 500000)
	start := func(phone string, in app.TopupInput, by app.Actor) (*app.TopupStarted, *app.CreditVerify) {
		t.Helper()
		in.Phone = phone
		st, err := a.StartStaffTopup(ctx, s.branchID, in, by)
		noErr(t, err)
		return st, &app.CreditVerify{ID: st.Verify.ID, Code: st.Verify.DevCode}
	}
	books := func(step string, topup, bonus, cashout int64) {
		t.Helper()
		wantBooks(t, step, storeBooks(t, s.branchID), map[string]int64{"store_topup": topup, "store_bonus": bonus, "store_cashout": cashout})
		walletClean(t)
	}
	moved := func(step string, want int64) {
		t.Helper()
		if _, all := movedToday(t, keyID); all != want {
			t.Fatalf("%s: the key moved %d today, hand-worked %d", step, all, want)
		}
	}

	// 甲 pays 1,000.00 in cash: principal +1,000.00, bonus +100.00
	custA, phoneA := customer(t)
	st, v := start(phoneA, app.TopupInput{TierID: tier}, key)
	in := app.TopupConfirm{PayType: "cash", Verify: v, IdemKey: "open:K:7f3a"}
	tp, err := a.ConfirmTopup(ctx, s.branchID, st.Topup.ID, in, key)
	noErr(t, err)
	if b := storedAt(t, custA, s.branchID); tp.Status != "paid" || b.Principal != 100000 || b.Bonus != 10000 {
		t.Fatalf("KF-B1 甲 %+v holds %+v, hand-worked 1,000.00 + 100.00", tp, b)
	}
	books("KF-B1 甲", -100000, -10000, 0)
	moved("KF-B1 甲", 100000)
	var prev map[string]any
	noErr(t, a.DB.QueryRow(ctx, `SELECT previous FROM open_events WHERE type='wallet.changed' AND object_kind='wallet' AND object_id=$1
		AND branch_id=$2`, custA, s.branchID).Scan(&prev))
	if prev["kind"] != "topup" || prev["stored_principal"] != float64(100000) || prev["stored_bonus"] != float64(10000) || prev["balance"] != float64(0) {
		t.Fatalf("wallet.changed says %v", prev)
	}
	// the network dropped: the same key again books nothing more
	tp2, err := a.ConfirmTopup(ctx, s.branchID, st.Topup.ID, in, key)
	noErr(t, err)
	if tp2.ID != tp.ID || storedAt(t, custA, s.branchID).Principal != 100000 {
		t.Fatalf("the retry %+v", tp2)
	}
	books("KF-B1 the same key again", -100000, -10000, 0)
	moved("KF-B1 the same key again", 100000)
	in.PayType = "card"
	_, err = a.ConfirmTopup(ctx, s.branchID, st.Topup.ID, in, key)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")

	// 乙 3,500.00 of her own: above the store's 2,000.00 line the key needs
	// stored.cashout, as a cashier needs a manager
	custB, phoneB := customer(t)
	stB, vB := start(phoneB, app.TopupInput{Amount: 350000}, key)
	_, err = a.ConfirmTopup(ctx, s.branchID, stB.Topup.ID, app.TopupConfirm{PayType: "cash", Verify: vB, IdemKey: "open:K:b1"}, key)
	wantCode(t, err, "STORED_NEEDS_APPROVAL")
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET perms='{stored.cashout}' WHERE id=$1`, keyID)
	noErr(t, err)
	_, err = a.ConfirmTopup(ctx, s.branchID, stB.Topup.ID, app.TopupConfirm{PayType: "cash", Verify: vB, IdemKey: "open:K:b1"}, key)
	noErr(t, err)
	books("乙 3,500.00", -450000, -10000, 0)
	moved("乙 3,500.00", 450000)

	// 丙 1,000.00: 4,500.00 + 1,000.00 = 5,500.00 > 5,000.00, nothing booked;
	// the owner at the back office may
	custC, phoneC := customer(t)
	stC, vC := start(phoneC, app.TopupInput{TierID: tier}, key)
	_, err = a.ConfirmTopup(ctx, s.branchID, stC.Topup.ID, app.TopupConfirm{PayType: "cash", Verify: vC, IdemKey: "open:K:c1"}, key)
	wantCode(t, err, "API_MONEY_CAP")
	if b := storedAt(t, custC, s.branchID); b.Principal != 0 {
		t.Fatalf("over the cap 丙 holds %+v", b)
	}
	books("KF-B1 over the cap", -450000, -10000, 0)
	moved("KF-B1 over the cap", 450000)
	_, err = a.ConfirmTopup(ctx, s.branchID, stC.Topup.ID, app.TopupConfirm{PayType: "cash", Verify: vC}, owner)
	noErr(t, err)
	books("丙 by the owner", -550000, -20000, 0)
	moved("丙 by the owner", 450000)

	// the owner raises the cap to 20,000.00; the key undoes 乙's top-up
	// (3,500.00 goes back out: 8,000.00 today) ...
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money_caps='{"PHP": 2000000}' WHERE id=$1`, keyID)
	noErr(t, err)
	noErr(t, a.RevokeTopupKeyed(ctx, s.branchID, stB.Topup.ID, "输错了", "open:K:r1", key))
	noErr(t, a.RevokeTopupKeyed(ctx, s.branchID, stB.Topup.ID, "输错了", "open:K:r1", key))
	books("乙 undone", -200000, -20000, 0)
	moved("乙 undone", 800000)
	// ... and pays back 3,000.00 乙 topped up again with the owner: above
	// the owner's 2,000.00 line, held by the cap (11,000.00 today)
	stB2, vB2 := start(phoneB, app.TopupInput{Amount: 300000}, owner)
	_, err = a.ConfirmTopup(ctx, s.branchID, stB2.Topup.ID, app.TopupConfirm{PayType: "cash", Verify: vB2}, owner)
	noErr(t, err)
	books("乙 3,000.00 by the owner", -500000, -20000, 0)
	out := app.CashoutInput{Reason: "customer", PayType: "cash", Consent: "in_person", Expect: i64(300000), IdemKey: "open:K:p1"}
	q, err := a.StoredCashout(ctx, s.branchID, custB, out, key)
	noErr(t, err)
	if q.PaidOut != 300000 || q.Clawback != 0 || q.CashoutID == 0 {
		t.Fatalf("payback %+v, hand-worked 3,000.00", q)
	}
	q2, err := a.StoredCashout(ctx, s.branchID, custB, out, key)
	noErr(t, err)
	if q2.CashoutID != q.CashoutID {
		t.Fatalf("the retry paid back again: %d, first %d", q2.CashoutID, q.CashoutID)
	}
	books("乙 paid back", -500000, -20000, 300000)
	moved("乙 paid back", 1100000)

	// KF6 catches a count that is not the top-up's
	_, err = a.DB.Exec(ctx, `UPDATE api_money_moves SET amount = amount + 1 WHERE key_id=$1 AND kind='topup' AND ref_id=$2`, keyID, tp.ID)
	noErr(t, err)
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE api_money_moves SET amount = amount - 1 WHERE key_id=$1 AND kind='topup' AND ref_id=$2`, keyID, tp.ID)
	noErr(t, err)
	if len(bad) != 1 || !strings.HasPrefix(bad[0], "KF6 ") {
		t.Fatalf("a top-up counted 1,000.01 gave %v, want KF6", bad)
	}

	// 动钱 turned off: the key undoes nothing
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET money=false WHERE id=$1`, keyID)
	noErr(t, err)
	err = a.RevokeTopupKeyed(ctx, s.branchID, stC.Topup.ID, "x", "open:K:r2", key)
	wantCode(t, err, "KEY_NOT_ALLOWED")
	// 甲 1,100.00 + 丙 1,100.00 is what customers hold
	books("end", -500000, -20000, 300000)
}
