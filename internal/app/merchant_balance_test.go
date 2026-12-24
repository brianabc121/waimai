package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The merchants' balances with the platform (docs/PLATFORM_FEE_DESIGN.md
// §13.6, §13.7): the samples worked by hand are in balance_check_test.go
// (B-S82, B-S83); here a merchant of two stores (B-S84), what was completed
// before the coupons went in order by order (B-S85), and what the checks find.

// B-S84: the coupons on the orders of a merchant's stores go into one
// balance, the merchant's (W70); each store reads its own statement and the
// same balance.
//
//	总店: a mall order of 390.00 with the platform's coupon of 50.00 is picked up: the balance is 50.00
//	二店: one of 390.00 with a coupon of 30.00 is picked up: the balance is 50.00 + 30.00 = 80.00
//	  390.00 × 5% = 19.50 each, 39.00 owed, nothing went against it
//	the month's statements: 总店 50.00, 二店 30.00; the balance is still 80.00
//	the platform transfers 80.00 at once (BDO-80): balance 80.00 − 80.00 = 0
//	the balance: holds 0, brought in −80.00, transferred +80.00, together 0
func TestBalanceSampleMerchantBalanceTwoStores(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	slug := uniq("two")
	second, err := a.CreateBranch(ctx, admin, s.merchantID, app.BranchInput{Name: uniq("二店"), Slug: slug})
	noErr(t, err)
	_, err = a.SaveSettings(ctx, second, app.SettingsInput{Name: "二店", AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	two := &feeStore{store: &store{slug: slug, branchID: second, staff: s.staff}, merchantID: s.merchantID}

	o1 := s.couponPickup(t)
	s.balance(t, "B-S84 总店's order picked up", mbAccts{Balance: 5000, Coupon: -5000})
	checked(t, "B-S84 总店's order picked up", o1.ID)
	o2 := two.couponPickupOf(t, 39000, 3000, 1950)
	s.balance(t, "B-S84 二店's order picked up", mbAccts{Balance: 8000, Coupon: -8000})
	checked(t, "B-S84 二店's order picked up", o1.ID)
	checked(t, "B-S84 二店's order picked up", o2.ID)
	s.book(t, "B-S84 the balance takes nothing off the fees", feeAccts{Due: 3900, Charged: -3900})
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	_, amount1, booked1 := s.settlementOf(t)
	_, amount2, booked2 := two.settlementOf(t)
	if amount1 != 5000 || amount2 != 3000 || booked1 || booked2 {
		t.Fatalf("B-S84 the statements: %d (booked whole %v), %d (booked whole %v)", amount1, booked1, amount2, booked2)
	}
	s.balance(t, "B-S84 both statements", mbAccts{Balance: 8000, Coupon: -8000})
	checked(t, "B-S84 both statements", o1.ID)
	checked(t, "B-S84 both statements", o2.ID)
	s.book(t, "B-S84 the statements take nothing off the fees", feeAccts{Due: 3900, Charged: -3900})

	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	w, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 8000,
		PaidOn: day, TransferRef: "BDO-80"}, uniq("m"))
	noErr(t, err)
	s.balance(t, "B-S84 80.00 transferred", mbAccts{Coupon: -8000, Paid: 8000})
	checked(t, "B-S84 80.00 transferred", o1.ID)
	checked(t, "B-S84 80.00 transferred", o2.ID)
	want := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", o1.ID), 5000, "mb_coupon", -5000, 5000, ""},
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", o2.ID), 3000, "mb_coupon", -3000, 8000, ""},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w.ID), -8000, "mb_paid", 8000, 0, ""},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S84 the balance's book:\n got %+v\nwant %+v", got, want)
	}
	// each store reads its own statement, and the merchant's one balance
	for what, x := range map[string]struct{ branch, amount int64 }{"总店": {s.branchID, 5000}, "二店": {second, 3000}} {
		sum, err := a.BillSummary(ctx, x.branch, nil, day, day)
		noErr(t, err)
		if len(sum.Settlements) != 1 || sum.Settlements[0].Amount != x.amount || len(sum.Balances) != 1 ||
			sum.Balances[0].CouponIn != 8000 || sum.Balances[0].PaidOut != 8000 || sum.Balances[0].Balance != 0 || len(sum.Withdrawals) != 1 {
			t.Fatalf("B-S84 %s reads: %+v, %+v, %d withdrawals", what, sum.Settlements, sum.Balances, len(sum.Withdrawals))
		}
	}
	checked(t, "B-S84 总店's order", o1.ID)
	checked(t, "B-S84 二店's order", o2.ID)
	walletClean(t)
}

// completedBefore picks an order up as one was before the coupons went into
// the balance order by order (00401): everything of its completion is
// written but its coupons' journal. For the moment of the pickup the order
// is marked as of a statement (one of the year 2000, standing in), which
// keeps its coupons out of the balance (bookOrderSubsidy). With keep the
// mark stays, for the caller to book the order's real statement whole and
// drop the stand-in (dropStandIn); else both are taken off again here.
func (s *feeStore) completedBefore(t *testing.T, o *app.Order, keep bool) *app.Order {
	t.Helper()
	var standIn int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO platform_settlements (branch_id, month, currency, orders, amount)
		VALUES ($1, '2000-01-01', 'PHP', 1, 1) ON CONFLICT (branch_id, month, currency) DO UPDATE SET orders = 1 RETURNING id`,
		s.branchID).Scan(&standIn))
	tamper(t, `UPDATE orders SET subsidy_statement_id = $2 WHERE id = $1`, o.ID, standIn)
	o = finishPickup(t, o, s.staff)
	if !keep {
		tamper(t, `UPDATE orders SET subsidy_statement_id = NULL WHERE id = $1`, o.ID)
		s.dropStandIn(t)
	}
	return o
}

func (s *feeStore) dropStandIn(t *testing.T) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `DELETE FROM platform_settlements WHERE branch_id = $1 AND month = '2000-01-01'`, s.branchID)
	noErr(t, err)
}

// B-S85: what was completed before the coupons went into the balance order
// by order is booked once, and what went in whole with its month's
// statement before is never booked a second time (W70, 00401).
//
//	a mall order of 390.00 with the platform's coupon of 40.00 was completed before: nothing of it is in the balance
//	  the worker's round books it: the balance is 40.00; the next round books nothing more
//	a mall order of 390.00 with a coupon of 60.00, of last month, whose statement of 60.00 went in whole before:
//	  the balance is 40.00 + 60.00 = 100.00
//	  the worker's rounds leave that order alone: the balance stays 100.00, not 160.00
//	  390.00 × 5% = 19.50 each, 39.00 owed, nothing went against it
//	the platform transfers 100.00 (BDO-100): balance 100.00 − 100.00 = 0
//	the balance: holds 0, brought in −100.00 (40.00 by the order, 60.00 by the statement), transferred +100.00, together 0
func TestBalanceSampleMerchantBalanceFromBefore(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	// completed before: nothing in the balance, and the check of the order says so
	o1 := s.completedBefore(t, s.couponOrderOf(t, 39000, 4000), false)
	s.balance(t, "B-S85 completed before", mbAccts{})
	bad, err := a.CheckOrderMoney(ctx, o1.ID)
	noErr(t, err)
	if len(bad) != 1 || !strings.Contains(bad[0], "W70 the platform's coupons took 4000 off the order") {
		t.Fatalf("B-S85 an order completed and not in the balance: %v", bad)
	}
	// the worker's round books it, once
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	s.balance(t, "B-S85 the round books the order", mbAccts{Balance: 4000, Coupon: -4000})
	checked(t, "B-S85 the round books the order", o1.ID)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	s.balance(t, "B-S85 the next round", mbAccts{Balance: 4000, Coupon: -4000})
	checked(t, "B-S85 the next round", o1.ID)

	// last month's order, whose statement went into the balance whole before
	o2 := s.completedBefore(t, s.couponOrderOf(t, 39000, 6000), true)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = `+lastMonthSQL+`, created_at = LEAST(created_at, `+lastMonthSQL+`) WHERE id = $1`, o2.ID)
	noErr(t, err)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	var sid, amount int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id, amount FROM platform_settlements WHERE branch_id = $1 AND to_char(month, 'YYYY-MM') = $2`,
		s.branchID, lastMonthOf(t)).Scan(&sid, &amount))
	if amount != 6000 {
		t.Fatalf("B-S85 last month's statement: %d", amount)
	}
	s.balance(t, "B-S85 the statement written, not booked", mbAccts{Balance: 4000, Coupon: -4000})
	noErr(t, a.BookStatementWhole(ctx, sid))
	s.dropStandIn(t)
	s.balance(t, "B-S85 the statement booked whole, as before", mbAccts{Balance: 10000, Coupon: -10000})
	checked(t, "B-S85 the statement booked whole, as before", o1.ID)
	checked(t, "B-S85 the statement booked whole, as before", o2.ID)
	// the rounds never book its order a second time
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	s.balance(t, "B-S85 the rounds after", mbAccts{Balance: 10000, Coupon: -10000})
	checked(t, "B-S85 the rounds after", o2.ID)
	s.book(t, "B-S85 nothing went against the fees", feeAccts{Due: 3900, Charged: -3900})

	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	w, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 10000,
		PaidOn: day, TransferRef: "BDO-100"}, uniq("m"))
	noErr(t, err)
	s.balance(t, "B-S85 100.00 transferred", mbAccts{Coupon: -10000, Paid: 10000})
	checked(t, "B-S85 100.00 transferred", o1.ID)
	checked(t, "B-S85 100.00 transferred", o2.ID)
	want := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", o1.ID), 4000, "mb_coupon", -4000, 4000, ""},
		{"mb_coupon", fmt.Sprintf("mb_coupon:%d", sid), 6000, "mb_coupon", -6000, 10000, "coupon statement " + lastMonthOf(t)},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w.ID), -10000, "mb_paid", 10000, 0, ""},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S85 the balance's book:\n got %+v\nwant %+v", got, want)
	}
	// the store reads which statement went in whole
	sum, err := a.BillSummary(ctx, s.branchID, nil, day, day)
	noErr(t, err)
	var whole int
	for _, st := range sum.Settlements {
		if st.BookedAt != nil {
			whole++
			if st.ID != sid {
				t.Fatalf("B-S85 statement %d went in whole", st.ID)
			}
		}
	}
	if whole != 1 || len(sum.Balances) != 1 || sum.Balances[0].CouponIn != 10000 || sum.Balances[0].Balance != 0 {
		t.Fatalf("B-S85 the store reads: %d statements booked whole, %+v", whole, sum.Balances)
	}
	walletClean(t)
}

// What is not right in a merchant's balance is found (W66, W70, W71).
func TestMerchantBalanceChecks(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	o := s.couponPickup(t)
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	sid, _, _ := s.settlementOf(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	move, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 1000,
		Note: "用于充值商家服务费", FeeNote: "商家余额充值"}, uniq("m"))
	noErr(t, err)
	pay, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1500,
		PaidOn: day, TransferRef: "BDO-15"}, uniq("m"))
	noErr(t, err)
	s.balance(t, "50.00 − 10.00 − 15.00", mbAccts{Balance: 2500, Coupon: -5000, Paid: 1500, Fee: 1000})
	s.book(t, "19.50 − 10.00", feeAccts{Due: 950, Charged: -1950, Offset: 1000})
	walletClean(t)
	finds := func(step string, rules ...string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		for _, rule := range rules {
			if !slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, rule) }) {
				t.Fatalf("%s: no %s in %v", step, rule, bad)
			}
		}
	}
	// the balance does not add up
	tamper(t, `UPDATE wallet_accounts SET balance = balance + 1 WHERE kind = 'mb_balance' AND merchant_id = $1`, s.merchantID)
	finds("a balance of one more", fmt.Sprintf("W70 merchant %d's balance (PHP): holds 2501", s.merchantID))
	tamper(t, `UPDATE wallet_accounts SET balance = balance - 1 WHERE kind = 'mb_balance' AND merchant_id = $1`, s.merchantID)
	// an order that says another amount is in the balance than its journal put there
	tamper(t, `UPDATE orders SET subsidy_booked = 6000 WHERE id = $1`, o.ID)
	finds("an order that says more is in the balance",
		fmt.Sprintf("order %d: W70 the platform's coupons took 5000 off the order (in the merchant's balance as it is completed: true): the order says 6000 is there, 1 mb_coupon of 5000", o.ID),
		fmt.Sprintf("W70 merchant %d's balance (PHP): the platform's coupons brought in 5000; its orders say 6000, the statements booked whole before 0", s.merchantID))
	// one whose coupon is in the balance and says it is not
	tamper(t, `UPDATE orders SET subsidy_booked = NULL WHERE id = $1`, o.ID)
	finds("an order in the balance that says it is not",
		fmt.Sprintf("order %d: W70 the platform's coupons took 5000 off the order (in the merchant's balance as it is completed: true): the order says 0 is there, 1 mb_coupon of 5000", o.ID),
		fmt.Sprintf("W70 merchant %d's balance (PHP): the platform's coupons brought in 5000; its orders say 0", s.merchantID))
	// one marked as of a statement that never went in whole
	tamper(t, `UPDATE orders SET subsidy_statement_id = $2 WHERE id = $1`, o.ID, sid)
	finds("an order marked as of a statement not booked whole",
		fmt.Sprintf("W70 order %d is marked as of coupon statement %d, which did not go into the balance whole", o.ID, sid),
		fmt.Sprintf("order %d: W70 the platform's coupons took 5000 off the order (in the merchant's balance as it is completed: false): the order says 0 is there, 1 mb_coupon of 5000", o.ID))
	tamper(t, `UPDATE orders SET subsidy_statement_id = NULL, subsidy_booked = 5000 WHERE id = $1`, o.ID)
	// the coupon took another amount off the order than is in the balance
	tamper(t, `UPDATE orders SET platform_subsidy = 4000 WHERE id = $1`, o.ID)
	finds("an order whose coupon is another amount now",
		fmt.Sprintf("order %d: W70 the platform's coupons took 4000 off the order (in the merchant's balance as it is completed: true): the order says 5000 is there, 1 mb_coupon of 5000", o.ID))
	tamper(t, `UPDATE orders SET platform_subsidy = 5000 WHERE id = $1`, o.ID)
	// a statement said to have gone in whole that did not
	tamper(t, `UPDATE platform_settlements SET booked_at = now() WHERE id = $1`, sid)
	finds("a statement said to be booked whole", fmt.Sprintf("W70 coupon statement %d of 5000 (booked true): 0 mb_coupon of 0", sid),
		fmt.Sprintf("W70 merchant %d's balance (PHP): the platform's coupons brought in 5000; its orders say 5000, the statements booked whole before 5000", s.merchantID))
	tamper(t, `UPDATE platform_settlements SET booked_at = NULL WHERE id = $1`, sid)
	// a withdrawal that says another amount than was booked: its own book, and the fees'
	tamper(t, `UPDATE merchant_withdrawals SET amount = 1100 WHERE id = $1`, move.ID)
	finds("a move of another amount", fmt.Sprintf("W71 withdrawal %d (fee, done, 1100, booked true): booked by 1 journals of 1000", move.ID),
		fmt.Sprintf("W66 move %d of 1100 out of a balance to the fees", move.ID),
		fmt.Sprintf("W66 merchant %d (PHP): its fee book holds 1000 paid in out of its balance, the moves that stand add up to 1100", s.merchantID))
	tamper(t, `UPDATE merchant_withdrawals SET amount = 1000 WHERE id = $1`, move.ID)
	// said to be taken back, and nothing was
	tamper(t, `UPDATE merchant_withdrawals SET status = 'revoked', revoked_at = now() WHERE id = $1`, pay.ID)
	finds("a transfer said to be taken back", fmt.Sprintf("W71 withdrawal %d (payout, revoked, 1500, booked true)", pay.ID))
	tamper(t, `UPDATE merchant_withdrawals SET status = 'done', revoked_at = NULL WHERE id = $1`, pay.ID)
	// a move without what the fee book's line says, a transfer without its reference
	tamper(t, `UPDATE merchant_withdrawals SET fee_note = '' WHERE id = $1`, move.ID)
	finds("a move that does not say why in the fee book", fmt.Sprintf("W71 withdrawal %d (fee, done, 1000, booked true)", move.ID))
	tamper(t, `UPDATE merchant_withdrawals SET fee_note = '商家余额充值' WHERE id = $1`, move.ID)
	tamper(t, `UPDATE merchant_withdrawals SET transfer_ref = '' WHERE id = $1`, pay.ID)
	finds("a transfer without its reference", fmt.Sprintf("W71 withdrawal %d (payout, done, 1500, booked true)", pay.ID))
	tamper(t, `UPDATE merchant_withdrawals SET transfer_ref = 'BDO-15' WHERE id = $1`, pay.ID)
	// a move whose fee journal is another's
	tamper(t, `UPDATE merchant_withdrawals SET fee_key = 'fee_offset:w0' WHERE id = $1`, move.ID)
	finds("a move that names no fee journal", fmt.Sprintf("W66 move %d of 1000 out of a balance to the fees (done, fee journal fee_offset:w0): 0 fee_offset of 0", move.ID),
		fmt.Sprintf("(fee_offset:w%d) is of no move out of a merchant's balance", move.ID))
	tamper(t, `UPDATE merchant_withdrawals SET fee_key = $2 WHERE id = $1`, move.ID, fmt.Sprintf("fee_offset:w%d", move.ID))
	// nothing in the platform's log
	tamper(t, `UPDATE admin_audit_logs SET action = 'mb.gone' WHERE target_type = 'merchant_withdrawal' AND target_id = $1`, pay.ID)
	finds("a transfer that is not in the platform's log", fmt.Sprintf("W71 withdrawal %d (payout, done, 1500, booked true)", pay.ID))
	tamper(t, `UPDATE admin_audit_logs SET action = 'mb.withdrawn' WHERE target_type = 'merchant_withdrawal' AND target_id = $1`, pay.ID)
	checked(t, "put back", o.ID)
	walletClean(t)
	// a completed order whose coupons are not in the balance, until the
	// worker's round books it
	late := s.completedBefore(t, s.couponOrderOf(t, 39000, 2000), false)
	finds("a completed order not in the balance",
		fmt.Sprintf("order %d: W70 the platform's coupons took 2000 off the order (in the merchant's balance as it is completed: true): the order says 0 is there, 0 mb_coupon of 0", late.ID))
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	s.balance(t, "the round booked it", mbAccts{Balance: 4500, Coupon: -7000, Paid: 1500, Fee: 1000})
	checked(t, "the round booked it", late.ID)
	walletClean(t)
}

// A balance is taken out of in the currency it is kept in, by a merchant
// that is there, for a reason that fits.
func TestMerchantBalanceRefusals(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s.couponPickup(t)
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	in := app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1000, PaidOn: day, TransferRef: "BDO-1"}
	bad := func(code string, mod func(*app.MBWithdrawInput)) {
		t.Helper()
		x := in
		mod(&x)
		_, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, x, uniq("m"))
		wantCode(t, err, code)
	}
	bad("VALIDATION", func(x *app.MBWithdrawInput) { x.Kind = "cash" })
	bad("VALIDATION", func(x *app.MBWithdrawInput) { x.Amount = 0 })
	bad("VALIDATION", func(x *app.MBWithdrawInput) { x.Amount = -100 })
	bad("VALIDATION", func(x *app.MBWithdrawInput) { x.PaidOn = "05/12/2026" })
	bad("VALIDATION", func(x *app.MBWithdrawInput) { x.TransferRef = strings.Repeat("9", 101) })
	bad("VALIDATION", func(x *app.MBWithdrawInput) { x.Note = strings.Repeat("字", 201) })
	// nothing is kept in dollars: nothing can be taken out
	bad("MB_SHORT", func(x *app.MBWithdrawInput) { x.Currency = "SGD" })
	_, err = a.WithdrawMerchantBalance(ctx, admin, 1<<40, in, uniq("m"))
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, 1<<40, "写错了", uniq("r"))
	wantCode(t, err, "NOT_FOUND")
	s.balance(t, "nothing was taken out", mbAccts{Balance: 5000, Coupon: -5000})
	walletClean(t)
}
