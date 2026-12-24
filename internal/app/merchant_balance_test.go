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
// §13.6): the samples worked by hand are in balance_check_test.go (B-S82,
// B-S83); here a merchant of two stores (B-S84) and what the checks find.

// B-S84: the statements of a merchant's stores go into one balance, the
// merchant's (W70); each store reads its own statement and the same balance.
//
//	总店: a mall order of 390.00 with the platform's coupon of 50.00; 二店: one of 390.00 with a coupon of 30.00
//	  390.00 × 5% = 19.50 each, 39.00 owed
//	last month's statements: 总店 50.00, 二店 30.00; the balance is 50.00 + 30.00 = 80.00; 39.00 is still owed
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
	o2 := two.couponPickupOf(t, 39000, 3000, 1950)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	id1, amount1, booked1 := s.settlementOf(t)
	id2, amount2, booked2 := two.settlementOf(t)
	if amount1 != 5000 || amount2 != 3000 || !booked1 || !booked2 {
		t.Fatalf("B-S84 the statements: %d (booked %v), %d (booked %v)", amount1, booked1, amount2, booked2)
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
		{"mb_coupon", fmt.Sprintf("mb_coupon:%d", id1), 5000, "mb_coupon", -5000, 5000, "coupon statement " + lastMonthOf(t)},
		{"mb_coupon", fmt.Sprintf("mb_coupon:%d", id2), 3000, "mb_coupon", -3000, 8000, "coupon statement " + lastMonthOf(t)},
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
	// a statement that says another amount than went into the balance
	tamper(t, `UPDATE platform_settlements SET amount = 6000 WHERE id = $1`, sid)
	finds("a statement changed after it was booked", fmt.Sprintf("W70 coupon statement %d of 6000 (booked true): 1 mb_coupon of 5000", sid))
	tamper(t, `UPDATE platform_settlements SET amount = 5000 WHERE id = $1`, sid)
	// a statement said to be booked that is not, and one booked that says it is not
	tamper(t, `UPDATE platform_settlements SET booked_at = NULL WHERE id = $1`, sid)
	finds("a booked statement that says it is not", fmt.Sprintf("W70 coupon statement %d of 5000 (booked false): 1 mb_coupon of 5000", sid))
	tamper(t, `UPDATE platform_settlements SET booked_at = now() WHERE id = $1`, sid)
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
