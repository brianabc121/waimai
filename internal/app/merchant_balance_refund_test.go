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

// The platform's coupons after a refund by dish (docs/PLATFORM_FEE_DESIGN.md
// §13.8; docs/PRICING_CHECK.md BT1, docs/BALANCE_CHECK.md W72): what they
// still take off the order priced without the dishes given back stays the
// merchant's, the rest comes back out of the merchant's balance with the
// refund.

// couponBasket is a mall pickup order of some pieces with the platform's
// coupon of so much, picked up.
func (s *feeStore) couponBasket(t *testing.T, coupon int64, lines ...app.QuoteLineInput) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	coupons := []int64{s.give(t, cust, app.CouponPlatformFree, coupon, 0, 7)}
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: lines, CouponIDs: &coupons}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	checked(t, "placed with the platform's coupon", o.ID)
	o = finishPickup(t, o, s.staff)
	checked(t, "picked up with the platform's coupon", o.ID)
	return o
}

// boughtLine is the order's line of a dish.
func boughtLine(t *testing.T, o *app.Order, itemID int64) int64 {
	t.Helper()
	for _, it := range o.Items {
		if it.ItemID == itemID {
			return it.ID
		}
	}
	t.Fatalf("order %d has no line of dish %d", o.ID, itemID)
	return 0
}

// giveBack refunds lines of an order in cash, for the store's reasons.
func (s *feeStore) giveBack(t *testing.T, o *app.Order, dry bool, lines ...[2]int64) *app.RefundQuote {
	t.Helper()
	in := app.RefundInput{ReasonKind: "store", Method: "现金", Reason: "少了", Dry: dry}
	for _, l := range lines {
		in.Lines = append(in.Lines, refundLines(l[0], int(l[1]))...)
	}
	q, _, err := testApp.Refund(context.Background(), o.ID, in, s.staff)
	noErr(t, err)
	return q
}

// subsidyRow is what a refund left of an order's platform coupons.
type subsidyRow struct {
	Before, After int64
	Booked        bool
}

func subsidyRows(t *testing.T, orderID int64) []subsidyRow {
	t.Helper()
	var out []subsidyRow
	rows, err := testApp.DB.Query(context.Background(), `SELECT subsidy_before, subsidy_after, booked_at IS NOT NULL
		FROM order_subsidy_returns WHERE order_id = $1 ORDER BY refund_id`, orderID)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var r subsidyRow
		noErr(t, rows.Scan(&r.Before, &r.After, &r.Booked))
		out = append(out, r)
	}
	noErr(t, rows.Err())
	return out
}

// B-S86 (BT-S1): after a refund by dish the platform's coupons pay the
// merchant what they still take off the order without the dishes given back
// (BT1); what that is less than before comes back out of the merchant's
// balance in the refund's transaction (W72). The order's own amounts, what
// the customer gets back and the month's statement are as they were.
//
//	A: rice 120.00 + noodles 130.00 × 2 = 380.00 with the platform's coupon of 50.00: the customer pays
//	   330.00; picked up: the balance is 50.00; fee 380.00 × 5% = 19.00
//	B: tea 30.00 + cake 200.00 = 230.00 with a coupon of 50.00: pays 180.00; picked up: the balance is
//	   100.00; fee 230.00 × 5% = 11.50; owed 30.50
//	A, the rice goes back: the order without it is 260.00 − 50.00 = 210.00, the customer gets
//	   330.00 − 210.00 = 120.00; the coupon still takes its 50.00: nothing comes back, the balance is 100.00
//	   fee 260.00 × 5% = 13.00, 6.00 back; owed 24.50
//	A, the noodles go back, the last dishes: the customer gets the 210.00 left; nothing is left for the
//	   coupon: 50.00 comes back out, the balance is 50.00; fee 0, 13.00 back; owed 11.50
//	B, asked first: giving the cake back would take 20.00 back; nothing is written
//	B, the cake goes back: the tea's 30.00 is all the coupon can take off: the customer gets
//	   180.00 − 0 = 180.00; 50.00 − 30.00 = 20.00 comes back out, the balance is 30.00
//	   fee 30.00 × 5% = 1.50, 10.00 back; owed 1.50
//	the balance: holds 30.00, brought in −100.00, refunds took back +70.00, together 0
//	last month's statement: 2 orders, 100.00, as the orders were completed; the balance stays 30.00
func TestBalanceSampleMerchantBalanceRefund(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	tea, cake := s.goods(t, uniq("tea"), 3000), s.goods(t, uniq("cake"), 20000)
	lastMonth := func(o *app.Order) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE orders SET completed_at = `+lastMonthSQL+`, created_at = LEAST(created_at, `+lastMonthSQL+`) WHERE id = $1`, o.ID)
		noErr(t, err)
	}

	oa := s.couponBasket(t, 5000, app.QuoteLineInput{ItemID: s.rice, Qty: 1}, app.QuoteLineInput{ItemID: s.noodle, Qty: 2})
	if oa.Totals.Subtotal != 38000 || oa.Totals.Total != 33000 || oa.Totals.PlatformSubsidy != 5000 {
		t.Fatalf("B-S86 A: %+v", oa.Totals)
	}
	lastMonth(oa)
	s.balance(t, "B-S86 A picked up", mbAccts{Balance: 5000, Coupon: -5000})
	ob := s.couponBasket(t, 5000, app.QuoteLineInput{ItemID: tea, Qty: 1}, app.QuoteLineInput{ItemID: cake, Qty: 1})
	if ob.Totals.Subtotal != 23000 || ob.Totals.Total != 18000 || ob.Totals.PlatformSubsidy != 5000 {
		t.Fatalf("B-S86 B: %+v", ob.Totals)
	}
	lastMonth(ob)
	s.balance(t, "B-S86 B picked up", mbAccts{Balance: 10000, Coupon: -10000})
	s.owes(t, "B-S86 both picked up", 1900+1150)

	// A, the rice: the coupon still fits what is left
	q := s.giveBack(t, oa, false, [2]int64{boughtLine(t, oa, s.rice), 1})
	if q.Suggested != 12000 || q.SubsidyBack != 0 {
		t.Fatalf("B-S86 A's rice back: %+v", q)
	}
	checked(t, "B-S86 A's rice back", oa.ID)
	s.balance(t, "B-S86 A's rice back", mbAccts{Balance: 10000, Coupon: -10000})
	if rows := subsidyRows(t, oa.ID); len(rows) != 0 {
		t.Fatalf("B-S86 A's rice back: %+v", rows)
	}
	s.owes(t, "B-S86 A's rice back", 1300+1150)
	// A, the noodles: the last dishes take the coupon with them
	q = s.giveBack(t, oa, false, [2]int64{boughtLine(t, oa, s.noodle), 2})
	refundA := q.RefundID
	if q.Suggested != 21000 || q.SubsidyBack != 5000 {
		t.Fatalf("B-S86 A's noodles back: %+v", q)
	}
	checked(t, "B-S86 A's noodles back", oa.ID)
	s.balance(t, "B-S86 A's noodles back", mbAccts{Balance: 5000, Coupon: -10000, Back: 5000})
	if rows := subsidyRows(t, oa.ID); !slices.Equal(rows, []subsidyRow{{5000, 0, true}}) {
		t.Fatalf("B-S86 A's noodles back: %+v", rows)
	}
	s.owes(t, "B-S86 A's noodles back", 1150)

	// B, the cake: asked first, nothing is written
	q = s.giveBack(t, ob, true, [2]int64{boughtLine(t, ob, cake), 1})
	if q.Suggested != 18000 || q.SubsidyBack != 2000 || q.RefundID != 0 {
		t.Fatalf("B-S86 B's cake, asked: %+v", q)
	}
	s.balance(t, "B-S86 B's cake, asked", mbAccts{Balance: 5000, Coupon: -10000, Back: 5000})
	if rows := subsidyRows(t, ob.ID); len(rows) != 0 {
		t.Fatalf("B-S86 B's cake, asked: %+v", rows)
	}
	q = s.giveBack(t, ob, false, [2]int64{boughtLine(t, ob, cake), 1})
	refundB := q.RefundID
	if q.Suggested != 18000 || q.SubsidyBack != 2000 {
		t.Fatalf("B-S86 B's cake back: %+v", q)
	}
	checked(t, "B-S86 B's cake back", ob.ID)
	s.balance(t, "B-S86 B's cake back", mbAccts{Balance: 3000, Coupon: -10000, Back: 7000})
	if rows := subsidyRows(t, ob.ID); !slices.Equal(rows, []subsidyRow{{5000, 3000, true}}) {
		t.Fatalf("B-S86 B's cake back: %+v", rows)
	}
	s.owes(t, "B-S86 B's cake back", 150)
	if f := feeOf(t, ob.ID); f.Fee != 150 || f.Returned != 1000 || f.RefundBase == nil || *f.RefundBase != 3000 {
		t.Fatalf("B-S86 B's fee: %+v", f)
	}

	// the orders' own money is what it was
	for _, o := range []*app.Order{oa, ob} {
		got, err := a.GetOrder(ctx, o.ID)
		noErr(t, err)
		if got.Totals != o.Totals {
			t.Fatalf("B-S86 order %d's totals moved: %+v", o.ID, got.Totals)
		}
	}
	want := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", oa.ID), 5000, "mb_coupon", -5000, 5000, ""},
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", ob.ID), 5000, "mb_coupon", -5000, 10000, ""},
		{"mb_coupon_back", fmt.Sprintf("mb_coupon_back:%d", refundA), -5000, "mb_back", 5000, 5000, ""},
		{"mb_coupon_back", fmt.Sprintf("mb_coupon_back:%d", refundB), -2000, "mb_back", 2000, 3000, ""},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S86 the balance's book:\n got %+v\nwant %+v", got, want)
	}

	// the month's statement is of the orders as they were completed; it
	// books nothing, and the rounds take nothing back twice
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	if _, amount, booked := s.settlementOf(t); amount != 10000 || booked {
		t.Fatalf("B-S86 the statement: %d (booked whole %v)", amount, booked)
	}
	s.balance(t, "B-S86 the statement", mbAccts{Balance: 3000, Coupon: -10000, Back: 7000})
	checked(t, "B-S86 the statement", oa.ID)
	checked(t, "B-S86 the statement", ob.ID)
	// what the store and the platform read
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	sum, err := a.BillSummary(ctx, s.branchID, nil, day, day)
	noErr(t, err)
	if len(sum.Balances) != 1 || sum.Balances[0].Balance != 3000 || sum.Balances[0].CouponIn != 10000 || sum.Balances[0].TakenBack != 7000 ||
		sum.Balances[0].PaidOut != 0 || sum.Balances[0].ToFee != 0 {
		t.Fatalf("B-S86 the store's page: %+v", sum.Balances)
	}
	board, err := a.AdminMerchantBalances(ctx, "", s.merchantID, 0)
	noErr(t, err)
	if len(board.Balances) != 1 || board.Balances[0].Balance != 3000 || board.Balances[0].TakenBack != 7000 {
		t.Fatalf("B-S86 the platform's page: %+v", board.Balances)
	}
	walletClean(t)
}

// B-S87: a refund takes platform coupons back whose money has left the
// balance already: the balance goes below 0, the merchant owes that much
// (W72). What its next orders bring in fills it first, and nothing is
// taken out of a balance that is not above 0 (W71). The fees are another
// book: nothing of this touches them.
//
//	C: 390.00 with the platform's coupon of 50.00 is picked up: the balance is 50.00; fee 19.50
//	the platform transfers the 50.00 (BDO-50): the balance is 0
//	C goes back whole: the customer gets 340.00; the coupon's 50.00 comes back out: the balance is −50.00
//	  fee 0, 19.50 back
//	1.00 transferred, 1.00 moved to the fees: refused, the balance holds nothing
//	D: 390.00 with a coupon of 30.00 is picked up: −50.00 + 30.00 = −20.00; fee 19.50; still nothing to take out
//	E: 390.00 with a coupon of 50.00 is picked up: −20.00 + 50.00 = 30.00; fee 19.50; owed 39.00
//	30.01 transferred: refused; 30.00 (BDO-30): the balance is 0
//	the balance: holds 0, brought in −130.00, refunds took back +50.00, transferred +80.00, together 0
//	the fees: 39.00 owed, nothing went against it
func TestBalanceSampleMerchantBalanceRefundShort(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	payout := func(amount int64, ref string) (*app.MerchantWithdrawal, error) {
		return a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: amount,
			PaidOn: day, TransferRef: ref}, uniq("m"))
	}

	oc := finishPickup(t, s.couponOrderOf(t, 39000, 5000), s.staff)
	checked(t, "B-S87 C picked up", oc.ID)
	s.balance(t, "B-S87 C picked up", mbAccts{Balance: 5000, Coupon: -5000})
	w1, err := payout(5000, "BDO-50")
	noErr(t, err)
	s.balance(t, "B-S87 50.00 transferred", mbAccts{Coupon: -5000, Paid: 5000})

	q := s.giveBack(t, oc, false, [2]int64{oc.Items[0].ID, 1})
	if q.Suggested != 34000 || q.SubsidyBack != 5000 {
		t.Fatalf("B-S87 C back whole: %+v", q)
	}
	checked(t, "B-S87 C back whole", oc.ID)
	s.balance(t, "B-S87 C back whole", mbAccts{Balance: -5000, Coupon: -5000, Paid: 5000, Back: 5000})
	s.owes(t, "B-S87 C back whole", 0)
	// a balance below 0 by what a refund took back is as the books should be
	walletClean(t)
	_, err = payout(100, "BDO-1")
	wantCode(t, err, "MB_SHORT")
	_, err = a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBToFee, Amount: 100,
		Note: "用于充值商家服务费", FeeNote: "商家余额充值"}, uniq("m"))
	wantCode(t, err, "MB_SHORT")

	od := finishPickup(t, s.couponOrderOf(t, 39000, 3000), s.staff)
	checked(t, "B-S87 D picked up", od.ID)
	s.balance(t, "B-S87 D picked up", mbAccts{Balance: -2000, Coupon: -8000, Paid: 5000, Back: 5000})
	_, err = payout(100, "BDO-1")
	wantCode(t, err, "MB_SHORT")
	oe := finishPickup(t, s.couponOrderOf(t, 39000, 5000), s.staff)
	checked(t, "B-S87 E picked up", oe.ID)
	s.balance(t, "B-S87 E picked up", mbAccts{Balance: 3000, Coupon: -13000, Paid: 5000, Back: 5000})
	_, err = payout(3001, "BDO-30")
	wantCode(t, err, "MB_SHORT")
	w2, err := payout(3000, "BDO-30")
	noErr(t, err)
	s.balance(t, "B-S87 30.00 transferred", mbAccts{Coupon: -13000, Paid: 8000, Back: 5000})
	s.book(t, "B-S87 the fees are another book", feeAccts{Due: 3900, Charged: -3900})
	for _, o := range []*app.Order{oc, od, oe} {
		checked(t, "B-S87 at the end", o.ID)
	}
	want := []mbBookLine{
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", oc.ID), 5000, "mb_coupon", -5000, 5000, ""},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w1.ID), -5000, "mb_paid", 5000, 0, ""},
		{"mb_coupon_back", fmt.Sprintf("mb_coupon_back:%d", q.RefundID), -5000, "mb_back", 5000, -5000, ""},
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", od.ID), 3000, "mb_coupon", -3000, -2000, ""},
		{"mb_coupon", fmt.Sprintf("mb_coupon:o%d", oe.ID), 5000, "mb_coupon", -5000, 3000, ""},
		{"mb_payout", fmt.Sprintf("mb_payout:%d", w2.ID), -3000, "mb_paid", 3000, 0, ""},
	}
	if got := mbJournals(t, s.merchantID); !slices.Equal(got, want) {
		t.Fatalf("B-S87 the balance's book:\n got %+v\nwant %+v", got, want)
	}
	walletClean(t)
}

// The coupons of orders from before they went in order by order come back
// out all the same: one the worker has not booked yet goes in first, one
// whose month's statement went in whole is taken back from there. And a
// refund on an order not completed yet waits for its coupons to go in.
func TestMerchantBalanceRefundFromBefore(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	// completed before, the worker has not reached it: its 40.00 goes in
	// with the refund, and comes back out
	o1 := s.completedBefore(t, s.couponOrderOf(t, 39000, 4000), false)
	s.balance(t, "completed before", mbAccts{})
	q := s.giveBack(t, o1, false, [2]int64{o1.Items[0].ID, 1})
	if q.SubsidyBack != 4000 {
		t.Fatalf("an order from before back whole: %+v", q)
	}
	s.balance(t, "an order from before back whole", mbAccts{Coupon: -4000, Back: 4000})
	checked(t, "an order from before back whole", o1.ID)
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	s.balance(t, "the round after books nothing more", mbAccts{Coupon: -4000, Back: 4000})

	// last month's order, whose statement of 60.00 went in whole before
	o2 := s.completedBefore(t, s.couponOrderOf(t, 39000, 6000), true)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = `+lastMonthSQL+`, created_at = LEAST(created_at, `+lastMonthSQL+`) WHERE id = $1`, o2.ID)
	noErr(t, err)
	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	var sid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM platform_settlements WHERE branch_id = $1 AND to_char(month, 'YYYY-MM') = $2`,
		s.branchID, lastMonthOf(t)).Scan(&sid))
	noErr(t, a.BookStatementWhole(ctx, sid))
	s.dropStandIn(t)
	s.balance(t, "the statement booked whole, as before", mbAccts{Balance: 6000, Coupon: -10000, Back: 4000})
	q = s.giveBack(t, o2, false, [2]int64{o2.Items[0].ID, 1})
	if q.SubsidyBack != 6000 {
		t.Fatalf("an order of a statement booked whole back: %+v", q)
	}
	s.balance(t, "an order of a statement booked whole back", mbAccts{Coupon: -10000, Back: 10000})
	checked(t, "an order of a statement booked whole back", o2.ID)
	if rows := subsidyRows(t, o2.ID); !slices.Equal(rows, []subsidyRow{{6000, 0, true}}) {
		t.Fatalf("an order of a statement booked whole back: %+v", rows)
	}
	walletClean(t)

	// given back whole before refunds took the coupons back with them (the
	// refund made as it was then: it did not see the order's 20.00): the
	// check finds it, and the worker's round takes the 20.00 back, under
	// the order's last refund, once
	o4 := finishPickup(t, s.couponOrderOf(t, 39000, 2000), s.staff)
	s.balance(t, "another picked up", mbAccts{Balance: 2000, Coupon: -12000, Back: 10000})
	tamper(t, `UPDATE orders SET platform_subsidy = 0 WHERE id = $1`, o4.ID)
	q = s.giveBack(t, o4, false, [2]int64{o4.Items[0].ID, 1})
	tamper(t, `UPDATE orders SET platform_subsidy = 2000 WHERE id = $1`, o4.ID)
	if q.SubsidyBack != 0 || len(subsidyRows(t, o4.ID)) != 0 {
		t.Fatalf("a refund as it was before: %+v", q)
	}
	s.balance(t, "given back whole as before", mbAccts{Balance: 2000, Coupon: -12000, Back: 10000})
	bad, err := a.CheckOrderMoney(ctx, o4.ID)
	noErr(t, err)
	if rule := "BT1 every dish was given back, and the platform's coupons still pay the merchant 2000 of 2000 for the order"; !slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, rule) }) {
		t.Fatalf("given back whole as before: no %s in %v", rule, bad)
	}
	a.LookForEmptiedOrders() // a worker just started: it looks for them once
	for range 2 {
		_, err = a.MakeSettlements(ctx)
		noErr(t, err)
		s.balance(t, "the round takes it back", mbAccts{Coupon: -12000, Back: 12000})
	}
	if rows := subsidyRows(t, o4.ID); !slices.Equal(rows, []subsidyRow{{2000, 0, true}}) {
		t.Fatalf("the round takes it back: %+v", rows)
	}
	if book := mbJournals(t, s.merchantID); book[len(book)-1] != (mbBookLine{"mb_coupon_back", fmt.Sprintf("mb_coupon_back:%d", q.RefundID), -2000, "mb_back", 2000, 0, ""}) {
		t.Fatalf("the round takes it back: %+v", book[len(book)-1])
	}
	checked(t, "the round takes it back", o4.ID)
	walletClean(t)

	// not completed yet: the refund's row waits, and leaves the balance
	// the moment the order's 50.00 goes in (tried and rolled back)
	o3 := s.couponOrderOf(t, 39000, 5000)
	w, err := a.SubsidyReturnBeforeCompletion(ctx, o3.ID, 3000)
	noErr(t, err)
	if !w.Waited || w.BalanceThen != 0 || w.Balance != 3000 || w.Brought != 17000 || w.Back != 14000 || !w.Booked || len(w.Problems) != 0 {
		t.Fatalf("a refund before the order is completed: %+v", w)
	}
	s.balance(t, "nothing of the try is left", mbAccts{Coupon: -12000, Back: 12000})
	o3 = finishPickup(t, o3, s.staff)
	checked(t, "picked up after all", o3.ID)
	s.balance(t, "picked up after all", mbAccts{Balance: 5000, Coupon: -17000, Back: 12000})
	walletClean(t)
}

// What the checks find of a refund's platform coupons that is not as it
// should be (BT1, W71, W72).
func TestMerchantBalanceRefundChecks(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	tea, cake := s.goods(t, uniq("tea"), 3000), s.goods(t, uniq("cake"), 20000)
	o := s.couponBasket(t, 5000, app.QuoteLineInput{ItemID: tea, Qty: 1}, app.QuoteLineInput{ItemID: cake, Qty: 1})
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	pay, err := a.WithdrawMerchantBalance(ctx, admin, s.merchantID, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1000,
		PaidOn: day, TransferRef: "BDO-10"}, uniq("m"))
	noErr(t, err)
	q := s.giveBack(t, o, false, [2]int64{boughtLine(t, o, cake), 1})
	s.balance(t, "50.00 − 10.00 − 20.00", mbAccts{Balance: 2000, Coupon: -5000, Paid: 1000, Back: 2000})
	checked(t, "the cake back", o.ID)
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
		one, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		if len(one) == 0 {
			t.Fatalf("%s: the order's own check finds nothing", step)
		}
	}
	// a row that says more was taken back than the books hold
	tamper(t, `UPDATE order_subsidy_returns SET subsidy_after = 2500 WHERE refund_id = $1`, q.RefundID)
	finds("a row of another amount",
		fmt.Sprintf("order %d: W72 refunds took back 2500 of the platform's coupons in 1 rows; the books hold 1 mb_coupon_back of 2000 (1 not their refund's)", o.ID),
		fmt.Sprintf("W72 merchant %d's balance (PHP): refunds took back 2000 of the platform's coupons; the refunds' rows say 2500", s.merchantID))
	tamper(t, `UPDATE order_subsidy_returns SET subsidy_after = 3000 WHERE refund_id = $1`, q.RefundID)
	// a row that does not begin at what the coupons took off the order
	tamper(t, `UPDATE order_subsidy_returns SET subsidy_before = 6000, subsidy_after = 4000 WHERE refund_id = $1`, q.RefundID)
	finds("a row that begins elsewhere",
		fmt.Sprintf("order %d: BT1 the platform's coupons took 5000 off the order; its 1 refunds' rows do not go down from there one after the other to 4000", o.ID))
	tamper(t, `UPDATE order_subsidy_returns SET subsidy_before = 5000, subsidy_after = 3000 WHERE refund_id = $1`, q.RefundID)
	// a row said to be waiting, while the coupons are in the balance
	tamper(t, `UPDATE order_subsidy_returns SET booked_at = NULL WHERE refund_id = $1`, q.RefundID)
	finds("a row said not to be booked",
		fmt.Sprintf("order %d: W72 0 of the order's 1 refunds that took back platform coupons are booked (its coupons are in the merchant's balance: true)", o.ID))
	tamper(t, `UPDATE order_subsidy_returns SET booked_at = now() WHERE refund_id = $1`, q.RefundID)
	// a journal without its row
	tamper(t, `DELETE FROM order_subsidy_returns WHERE refund_id = $1`, q.RefundID)
	finds("a journal without its row",
		fmt.Sprintf("(mb_coupon_back:%d) is of no refund that took platform coupons back", q.RefundID),
		fmt.Sprintf("order %d: W72 refunds took back 0 of the platform's coupons in 0 rows; the books hold 1 mb_coupon_back of 2000 (1 not their refund's)", o.ID))
	tamper(t, `INSERT INTO order_subsidy_returns (refund_id, order_id, subsidy_before, subsidy_after, booked_at) VALUES ($1, $2, 5000, 3000, now())`,
		q.RefundID, o.ID)
	// a balance further below 0 than refunds ever took back
	tamper(t, `UPDATE wallet_accounts SET balance = balance + CASE kind WHEN 'mb_balance' THEN -5000 ELSE 5000 END
		WHERE kind IN ('mb_balance', 'mb_paid') AND merchant_id = $1`, s.merchantID)
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	if rule := fmt.Sprintf("W70 merchant %d's balance (PHP): holds -3000, the platform's coupons brought in 5000, refunds took back 2000, transferred 6000", s.merchantID); !slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, rule) }) {
		t.Fatalf("a balance below what refunds took back: no %s in %v", rule, bad)
	}
	tamper(t, `UPDATE wallet_accounts SET balance = balance + CASE kind WHEN 'mb_balance' THEN 5000 ELSE -5000 END
		WHERE kind IN ('mb_balance', 'mb_paid') AND merchant_id = $1`, s.merchantID)
	// a transfer out of a balance that did not hold it
	tamper(t, `UPDATE wallet_postings p SET balance_after = -1 FROM wallet_journals j, wallet_accounts w
		WHERE j.id = p.journal_id AND w.id = p.account_id AND j.idem_key = $1 AND w.kind = 'mb_balance'`, fmt.Sprintf("mb_payout:%d", pay.ID))
	bad, err = a.CheckWallet(ctx)
	noErr(t, err)
	if rule := fmt.Sprintf("(mb_payout:%d) took 1000 out of a balance that did not hold it: -1 after it", pay.ID); !slices.ContainsFunc(bad, func(p string) bool { return strings.Contains(p, rule) }) {
		t.Fatalf("a transfer out of an empty balance: no %s in %v", rule, bad)
	}
	tamper(t, `UPDATE wallet_postings p SET balance_after = 4000 FROM wallet_journals j, wallet_accounts w
		WHERE j.id = p.journal_id AND w.id = p.account_id AND j.idem_key = $1 AND w.kind = 'mb_balance'`, fmt.Sprintf("mb_payout:%d", pay.ID))
	checked(t, "put back", o.ID)
	walletClean(t)

	// every dish given back, and the coupons said to pay on
	o2 := finishPickup(t, s.couponOrderOf(t, 39000, 5000), s.staff)
	q2 := s.giveBack(t, o2, false, [2]int64{o2.Items[0].ID, 1})
	if q2.SubsidyBack != 5000 {
		t.Fatalf("another back whole: %+v", q2)
	}
	s.balance(t, "another back whole", mbAccts{Balance: 2000, Coupon: -10000, Paid: 1000, Back: 7000})
	checked(t, "another back whole", o2.ID)
	walletClean(t)
	o = o2
	tamper(t, `UPDATE order_subsidy_returns SET subsidy_after = 1000 WHERE refund_id = $1`, q2.RefundID)
	finds("an order given back whole whose coupons pay on",
		fmt.Sprintf("order %d: BT1 every dish was given back, and the platform's coupons still pay the merchant 1000 of 5000 for the order", o.ID))
	tamper(t, `UPDATE order_subsidy_returns SET subsidy_after = 0 WHERE refund_id = $1`, q2.RefundID)
	checked(t, "put back again", o.ID)
	walletClean(t)
}
