package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of main d70f746, batch 2 (docs/reviews/R12-d70f746.md §7.2):
// the platform's fee book and the merchants' balances.

// feeOf is the order's fee as its store reads it.
func (s *feeStore) feeOf(t *testing.T, o *app.Order) *app.OrderFee {
	t.Helper()
	f, err := testApp.OrderFeeOf(context.Background(), s.branchID, o.ID)
	noErr(t, err)
	if f == nil {
		t.Fatalf("order %d has no fee", o.ID)
	}
	return f
}

// B-S89 and FW-S16 (FW15, W63; B44-3): a fee corrected down is of its
// order, and a refund of that order gives back only what is left of it.
//
//	A: two of 195.00 = 390.00 in the mall, 390.00 × 5% = 19.50; B: 390.00, 19.50: 39.00 owed, charged 39.00
//	A was promised half: 19.50 − 9.75 = 9.75; owed 39.00 − 9.75 = 29.25, charged 29.25
//	9.76 more cannot be (9.75 at most)
//	one of A's two given back: 195.00 left, 195.00 × 5% = 9.75, of which the correction left 9.75 / 19.50, a half:
//	    4.875, 4.88; 9.75 − 4.88 = 4.87 goes back; owed 29.25 − 4.87 = 24.38
//	    (written on the merchant alone, 9.75 went back, the rate's half of the whole fee: owed 19.50)
//	the other one: nothing is left, 4.88 goes back; owed 24.38 − 4.88 = 19.50, B's fee alone (it was 9.75)
//	A has no fee to correct any more
//	B was charged 5.50 too little: 19.50 + 5.50 = 25.00; given back whole: 25.00 goes back, owed 0
func TestBalanceSampleFeeCorrectedThenRefunded(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	half := s.goods(t, uniq("half"), 19500)
	_, phone := customer(t)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: half, Qty: 2}}}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	oa, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "B-S89 A placed", oa.ID)
	oa = finishPickup(t, oa, s.staff)
	ob := s.pickup(t, false, 39000)
	s.book(t, "B-S89 two orders", feeAccts{Due: 3900, Charged: -3900})
	step := func(what string, due int64, feeA, feeB int64) {
		t.Helper()
		s.book(t, "B-S89 "+what, feeAccts{Due: due, Charged: -due})
		if fa, fb := s.feeOf(t, oa).Fee, s.feeOf(t, ob).Fee; fa != feeA || fb != feeB {
			t.Fatalf("B-S89 %s: the fees of A and B are %d and %d; hand-worked %d and %d", what, fa, fb, feeA, feeB)
		}
		checked(t, "B-S89 "+what+": A", oa.ID)
		checked(t, "B-S89 "+what+": B", ob.ID)
	}
	correct := func(o *app.Order, amount int64, why string) error {
		_, err := a.AdjustFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: amount, Note: why, OrderNo: " " +
			strings.ToLower(o.PublicNo)}, uniq("a"))
		return err
	}

	// without the order nothing can be taken off: nothing was added without one
	_, err = a.AdjustFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: -975, Note: "说好减半"}, uniq("a"))
	wantCode(t, err, "FEE_ADJUST_ORDER")
	_, err = a.AdjustFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: -975, Note: "说好减半", OrderNo: "NO-SUCH"}, uniq("a"))
	wantCode(t, err, "FEE_ORDER_NONE")
	_, err = a.WaiveFee(ctx, admin, s.merchantID, app.FeeChangeInput{Currency: "PHP", Amount: 100, Note: "少收一点", OrderNo: oa.OrderNo}, uniq("w"))
	wantCode(t, err, "VALIDATION")
	step("nothing taken off", 3900, 1950, 1950)

	noErr(t, correct(oa, -975, "活动期间说好减半"))
	step("A corrected to a half", 2925, 975, 1950)
	if f := s.feeOf(t, oa); f.Charged != 1950 || f.Adjusted != -975 || f.Returned != 0 || f.State != "charged" {
		t.Fatalf("B-S89 the store reads %+v; hand-worked charged 19.50, corrected by −9.75", f)
	}
	if most := mostOf(t, correct(oa, -976, "再多一分"), "FEE_ADJUST_OVER"); most != 975 {
		t.Fatalf("B-S89 at most %d can be corrected away, want 975", most)
	}

	line := boughtLine(t, oa, half)
	s.giveBack(t, oa, false, [2]int64{line, 1})
	step("one of A's two given back", 2438, 488, 1950)
	s.giveBack(t, oa, false, [2]int64{line, 1})
	step("the other one too", 1950, 0, 1950)
	wantCode(t, correct(oa, 100, "退完了还想补"), "FEE_ORDER_EMPTY")

	noErr(t, correct(ob, 550, "少记了包装费的部分"))
	step("B corrected up", 2500, 0, 2500)
	s.giveBack(t, ob, false, [2]int64{ob.Items[0].ID, 1})
	step("B given back whole", 0, 0, 0)

	// the lines: each correction on its order, the store's page adds up
	l, err := a.FeeLines(ctx, s.branchID, app.FeeLineFilter{Kind: "fee_adjust"})
	noErr(t, err)
	if len(l.Lines) != 2 || l.Lines[0].OrderID != ob.ID || l.Lines[1].OrderID != oa.ID || l.Lines[1].Amount != -975 ||
		l.Lines[1].Note != "活动期间说好减半" {
		t.Fatalf("B-S89 the corrections in the lines: %+v", l.Lines)
	}
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	per, err := a.FeePeriod(ctx, s.branchID, day, day)
	noErr(t, err)
	if per.Charged != 3900 || per.Returned != 3475 || per.Adjusts != 2 || per.Adjusted != -425 || per.Net != 0 || per.Due != 0 {
		t.Fatalf("B-S89 the day: %+v; hand-worked 39.00 − (4.87 + 4.88 + 25.00) + (5.50 − 9.75) = 0", per)
	}
	walletClean(t)
}

// Of an order a correction is found by its long number when two stores of
// the merchant have the same short one.
func TestReviewR12B2FeeCorrectionOfWhichOrder(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	one, two := s.pickup(t, false, 39000), s.pickup(t, false, 39000)
	_, err := a.DB.Exec(ctx, `UPDATE orders SET public_no = $2 WHERE id = $1`, two.ID, one.PublicNo)
	if err != nil {
		t.Skipf("one number twice in a store: %v", err)
	}
	in := app.FeeChangeInput{Currency: "PHP", Amount: -100, Note: "多记了一块", OrderNo: one.PublicNo}
	_, err = a.AdjustFee(ctx, admin, s.merchantID, in, uniq("a"))
	wantCode(t, err, "FEE_ORDER_MANY")
	in.OrderNo = two.OrderNo
	_, err = a.AdjustFee(ctx, admin, s.merchantID, in, uniq("a"))
	noErr(t, err)
	if a, b := s.feeOf(t, one).Fee, s.feeOf(t, two).Fee; a != 1950 || b != 1850 {
		t.Fatalf("the fees are %d and %d, want 1950 and 1850", a, b)
	}
	checked(t, "corrected", two.ID)
	walletClean(t)
}

// B44-6, M3-2 (FW12): a payment confirmed by mistake and taken back leaves
// the fees as old as they are, and a merchant that is 61 days late is
// stopped, not given another 60 days. So does an offset taken back.
func TestReviewR12B2PaymentTakenBackKeepsTheAge(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	_, err := a.SaveFeeLimit(ctx, admin, "PHP", app.FeeLimitInput{Limit: 100000000, Warn1: 70, Warn2: 90, OverdueDays: 60, Small: 1000})
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.SaveFeeLimit(ctx, admin, "PHP", app.FeeLimitInput{Limit: 100000000, Warn1: 70, Warn2: 90})
		noErr(t, err)
	})
	// the fee is 61 days old for as long as fn takes (then as it was: the
	// books are sealed with their times)
	aged := func(s *feeStore, fn func()) {
		t.Helper()
		by := func(way string) {
			tamper(t, `UPDATE wallet_journals SET created_at = created_at `+way+` interval '61 days' WHERE merchant_id = $1 AND kind = 'fee_charge'`,
				s.merchantID)
		}
		by("-")
		defer by("+")
		fn()
	}
	// the book of the merchant; none when there is nothing to say of it
	state := func(s *feeStore) app.FeeStateBook {
		t.Helper()
		var k app.FeeStateBook
		for _, b := range s.feeState(t).Books {
			k = b
		}
		return k
	}
	s := plainFeeStore(t, nil)
	s.pickup(t, false, 39000)
	rc, err := a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 1950, Method: "GCash", Note: "转账截图"}, uniq("r"))
	noErr(t, err)
	if k := state(s); k.Locked || k.Due != 0 {
		t.Fatalf("paid: %+v", k)
	}
	aged(s, func() {
		_, err := a.RevokeFeePayment(ctx, admin, rc.ID, "是另一个商户转的", uniq("rv"))
		noErr(t, err)
	})
	if k := state(s); !k.Locked || k.LockWhy != "overdue" || k.Due != 1950 {
		t.Fatalf("taken back, 19.50 is 61 days old: %+v; it is stopped", k)
	}

	// the same through the merchant's balance
	s = plainFeeStore(t, nil)
	s.couponPickup(t)
	w, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 1950,
		Note: "充服务费", FeeNote: "从商家余额转入"}, uniq("m"))
	noErr(t, err)
	aged(s, func() {
		_, err := a.RevokeMerchantWithdrawal(ctx, admin, w.ID, "转错了商家", uniq("r"))
		noErr(t, err)
	})
	if k := state(s); !k.Locked || k.LockWhy != "overdue" || k.Due != 1950 {
		t.Fatalf("the offset taken back, 19.50 is 61 days old: %+v; it is stopped", k)
	}
	walletClean(t)
}

// B44-15 (W65): one photo of a transfer is of one payment, also when two
// are sent at once.
func TestReviewR12B2OneProofOnePayment(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	owner := hireOwner(t, s.store)
	s.pickup(t, false, 39000)
	acc := feePayAccount(t)
	proof := s.feeProof(t, owner)
	at := time.Now().Add(-time.Hour)
	// the photo is held until both have come to it, so that neither saw the other's payment
	hold, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer hold.Rollback(ctx) //nolint:errcheck
	_, err = hold.Exec(ctx, `SELECT 1 FROM fee_files WHERE id = $1 FOR UPDATE`, proof)
	noErr(t, err)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = a.SubmitFeePayment(ctx, owner, s.branchID, uniq("pay"), app.FeePayInput{Amount: 1950, AccountID: acc.ID, PaidAt: &at,
				RefTail: "A1B2", ProofID: proof})
		}()
	}
	for waiting, tries := 0, 0; waiting < 2; tries++ {
		if tries == 200 {
			t.Fatalf("%d of the two payments wait for the photo", waiting)
		}
		time.Sleep(10 * time.Millisecond)
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting))
	}
	noErr(t, hold.Commit(ctx))
	wg.Wait()
	var in int
	for _, err := range errs {
		if err == nil {
			in++
			continue
		}
		wantCode(t, err, "VALIDATION")
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM fee_payments WHERE proof_file = $1`, proof).Scan(&n))
	if in != 1 || n != 1 {
		t.Fatalf("one photo sent twice at once: %d taken, %d payments; want one", in, n)
	}
}

// B45-7: one bank transfer is written down once, whoever does it; taken
// back, its reference may be used again.
// B45-3: a merchant whose balance with the platform is not 0 is not deleted.
func TestReviewR12B2MerchantBalanceOnceAndSettled(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	o := s.couponPickup(t) // 50.00 of the platform's coupon
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	pay := func(amount int64, ref string) (*app.MerchantWithdrawal, error) {
		return a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: amount,
			PaidOn: day, TransferRef: ref}, uniq("m"))
	}
	w, err := pay(2500, "BDO-25")
	noErr(t, err)
	_, err = pay(2500, " bdo-25 ")
	wantCode(t, err, "MB_REF_USED")
	s.balance(t, "one transfer, written once", mbAccts{Balance: 2500, Coupon: -5000, Paid: 2500})
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w.ID, "金额写错了", uniq("r"))
	noErr(t, err)
	_, err = pay(2000, "BDO-25")
	noErr(t, err)
	s.balance(t, "taken back and written down right", mbAccts{Balance: 3000, Coupon: -5000, Paid: 2000})
	checked(t, "after the transfers", o.ID)

	// paid the fee, closed: 30.00 is still the merchant's
	_, err = a.RecordFeeReceipt(ctx, admin, s.merchantID, app.FeeReceiptInput{Currency: "PHP", Amount: 1950, Method: "GCash", Note: "付清"}, uniq("r"))
	noErr(t, err)
	noErr(t, a.SuspendMerchant(ctx, admin, s.merchantID, "不做了"))
	var name string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM merchants WHERE id=$1`, s.merchantID).Scan(&name))
	wantCode(t, a.DeleteMerchant(ctx, admin, s.merchantID, name), "MB_OPEN")
	_, err = pay(3000, "BDO-30")
	noErr(t, err)
	noErr(t, a.DeleteMerchant(ctx, admin, s.merchantID, name))
	walletClean(t)
}

// B45-11 (W71): a withdrawal taken back with no reason, or by nobody of the
// platform, is found.
func TestReviewR12B2RevokedWithoutAReasonIsFound(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s.couponPickup(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	w, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 5000,
		PaidOn: day, TransferRef: "BDO-50"}, uniq("m"))
	noErr(t, err)
	_, err = a.RevokeMerchantWithdrawal(ctx, admin, w.ID, "写错了商家", uniq("r"))
	noErr(t, err)
	walletClean(t)
	found := func(step string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), "W71") {
			t.Fatalf("%s: the check says %v, nothing of W71", step, bad)
		}
	}
	tamper(t, `UPDATE merchant_withdrawals SET revoke_note = '' WHERE id = $1`, w.ID)
	found("no reason")
	tamper(t, `UPDATE merchant_withdrawals SET revoke_note = '写错了商家' WHERE id = $1`, w.ID)
	walletClean(t)
}
