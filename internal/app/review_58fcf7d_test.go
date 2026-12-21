package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The money and balance findings of the code review of 58fcf7d
// (2026-12-01): J1–J25 and the rules brian settled, D1–D3. The numbers are
// worked by hand in the comments and in docs/PRICING_CHECK.md and
// docs/BALANCE_CHECK.md §4.

// B-S13 (J1): a delivery that failed and is closed gives back what a store
// balance paid, the coupon and the promotion, like any order closed before
// the customer got it. A store with no tax, service or packaging; delivery
// 69.00.
//
//	refund 1 chicken 169.00 into the balance:  store_refund −169.00
//	top-up 1,000.00 + 200.00 (and two 50.00 coupons)
//	deliver 2 chicken: 338.00 − coupon 50.00 + 69.00 = 357.00, all from
//	  balances: the refund balance 169.00 first, then 188.00 of stored
//	  value: bonus ⌊18,800 × 20,000 ÷ 120,000⌋ = ⌊3,133.33⌋ = 31.33,
//	  principal 156.67; left 843.33 and 168.67
//	the delivery fails and is closed: return 169.00, stored_return 156.67
//	  + 31.33; back to 169.00, 1,000.00 and 200.00, sales 0, the coupon
//	  unused again
func TestBalanceSampleFailedDeliveryGivesBack(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	owner := ownerOf(t, s.branchID)

	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x", Method: "现金",
		ToCredit: true, Consent: "in_person"}, owner)
	noErr(t, err)
	checked(t, "B-S13 refunded into the balance", o.ID)
	s.topupByCode(t, cust, s.big)
	wantBooks(t, "before", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_topup": -100000, "store_bonus": -20000})

	d, err := s.placeAs(t, phone, "delivery", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, true, nil)
	noErr(t, err)
	if d.Totals.Total != 35700 || d.CreditPaid != 35700 || d.StoredPrincipalPaid != 15667 || d.StoredBonusPaid != 3133 {
		t.Fatalf("paid: total %d from balances %d (principal %d, bonus %d); hand-worked 35700, 35700, 15667, 3133",
			d.Totals.Total, d.CreditPaid, d.StoredPrincipalPaid, d.StoredBonusPaid)
	}
	checked(t, "B-S13 paid from balances", d.ID)
	wantBooks(t, "paid", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_topup": -100000, "store_bonus": -20000,
		"store_sales": 16900, "store_stored_sales": 18800})
	if b := storedAt(t, cust, s.branchID); b.Credit != 0 || b.Principal != 84333 || b.Bonus != 16867 {
		t.Fatalf("left %+v, hand-worked 0, 84333, 16867", b)
	}
	var coupon int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM customer_coupons WHERE order_id=$1`, d.ID).Scan(&coupon))

	d, err = a.Accept(ctx, d.ID, 0, s.staff)
	noErr(t, err)
	for _, it := range d.Items {
		if it.PrepStatus != "ready" {
			d, err = a.SetItemStatus(ctx, d.ID, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	d, err = a.Pack(ctx, d.ID, 1, d.ManifestVersion, s.staff)
	noErr(t, err)
	d, err = a.AssignRider(ctx, d.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, d.Delivery.ID, s.rider1)
	noErr(t, err)
	d, err = a.RiderFail(ctx, d.Delivery.ID, s.rider1, app.FailInput{Code: "other", Reason: "no answer"})
	noErr(t, err)
	checked(t, "B-S13 delivery failed", d.ID)
	d, err = a.CloseFailed(ctx, d.ID, app.CloseFailInput{Code: "unreachable"}, s.staff)
	noErr(t, err)
	checked(t, "B-S13 closed", d.ID)
	if d.DisplayStatus != "cancelled" || d.CreditPaid != 0 || d.StoredPrincipalPaid != 0 || d.StoredBonusPaid != 0 {
		t.Fatalf("closed: %s, still paid from balances %d (%d, %d)", d.DisplayStatus, d.CreditPaid, d.StoredPrincipalPaid, d.StoredBonusPaid)
	}
	if b := storedAt(t, cust, s.branchID); b.Credit != 16900 || b.Principal != 100000 || b.Bonus != 20000 {
		t.Fatalf("given back %+v, hand-worked 16900, 100000, 20000", b)
	}
	wantBooks(t, "closed", storeBooks(t, s.branchID), map[string]int64{"store_refund": -16900, "store_topup": -100000, "store_bonus": -20000})
	if st, on := couponStatus(t, coupon); st != "unused" || on != nil {
		t.Fatalf("the coupon is %s on %v", st, on)
	}
	walletClean(t)
}

// B-S14 (D3): a refund into a balance later paid in cash still counts
// toward the person's limit for the day. Limit 30.00 a day: 20.00 in,
// changed to cash, then 20.00 in again makes 40.00 > 30.00, so the owner
// approves it. The alert for a refund soon after the order keeps showing the
// 20.00 that went in.
func TestBalanceSampleRevokedStillCounts(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	owner := ownerOf(t, s.branchID)
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 100000, DailyLimit: 3000}, owner))
	order := func() *app.Order {
		o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
		noErr(t, err)
		return finishPickup(t, o, s.staff)
	}
	refund := func(o *app.Order, by app.Actor) (*app.RefundQuote, error) {
		rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x",
			ToCredit: true, Consent: "in_person", Amount: i64(2000)}, by)
		return rq, err
	}
	first := order()
	rq, err := refund(first, s.staff)
	noErr(t, err)
	noErr(t, a.RevokeCreditRefund(ctx, rq.RefundID, "", s.staff))
	checked(t, "B-S14 refunded then paid in cash", first.ID)
	if c := creditAt(t, cust, s.branchID); c != 0 {
		t.Fatalf("balance %d after the change to cash", c)
	}

	second := order()
	_, err = refund(second, s.staff)
	wantCode(t, err, "CREDIT_DAILY_LIMIT")
	byOwner := s.staff
	byOwner.ApprovedBy = owner.ID
	_, err = refund(second, byOwner)
	noErr(t, err)
	checked(t, "B-S14 second refund, approved", second.ID)
	if c := creditAt(t, cust, s.branchID); c != 2000 {
		t.Fatalf("balance %d, hand-worked 2000", c)
	}

	bc, err := a.BranchCredit(ctx, s.branchID, today())
	noErr(t, err)
	quick := map[int64]int64{}
	for _, al := range bc.Alerts {
		if al.Kind == "quick_refund" {
			quick[al.OrderID] = al.Amount
		}
	}
	if quick[first.ID] != 2000 || quick[second.ID] != 2000 {
		t.Fatalf("quick refunds %v, hand-worked 2000 each", quick)
	}
	walletClean(t)
}

// B-S15 (J5): a store whose balances the platform froze sells no stored
// value, also to a customer who has no account there or holds nothing: a
// top-up waiting at the counter is not confirmed, a new one is not started.
// Freed again, the waiting one goes through: 1,000.00 + 200.00.
func TestBalanceSampleFrozenStoreTakesNoTopup(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	admin := app.AdminActor{ID: 1}
	waiting, _ := customer(t)
	fresh, _ := customer(t)
	emptied, _ := customer(t)
	s.topupByCode(t, emptied, s.first)
	_, err := a.StoredCashout(ctx, s.branchID, emptied, app.CashoutInput{Reason: "store", PayType: "cash", Consent: "in_person",
		IdemKey: uniq("bs15")}, s.owner)
	noErr(t, err)
	if b := storedAt(t, emptied, s.branchID); b.Principal != 0 || b.Bonus != 0 {
		t.Fatalf("emptied %+v", b)
	}
	tp, err := a.CreateTopup(ctx, s.slug, waiting, app.TopupInput{TierID: s.big})
	noErr(t, err)

	n, err := a.AdminFreezeBranchCredits(ctx, admin, s.branchID, true, "store closing")
	noErr(t, err)
	if n != 0 {
		t.Fatalf("%d balances holding money frozen, none hold any", n)
	}
	_, err = a.ConfirmTopup(ctx, s.branchID, tp.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	wantCode(t, err, "CREDIT_FROZEN")
	_, err = a.CreateTopup(ctx, s.slug, fresh, app.TopupInput{TierID: s.big})
	wantCode(t, err, "CREDIT_FROZEN")
	_, err = a.CreateTopup(ctx, s.slug, emptied, app.TopupInput{TierID: s.big})
	wantCode(t, err, "CREDIT_FROZEN")
	wantBooks(t, "frozen", storeBooks(t, s.branchID), map[string]int64{"store_topup": -30000, "store_bonus": -3000,
		"store_cashout": 30000, "store_bonus_void": 3000})

	_, err = a.AdminFreezeBranchCredits(ctx, admin, s.branchID, false, "")
	noErr(t, err)
	tp, err = a.ConfirmTopup(ctx, s.branchID, tp.ID, app.TopupConfirm{PayType: "cash"}, s.owner)
	noErr(t, err)
	if b := storedAt(t, waiting, s.branchID); tp.Status != "paid" || b.Principal != 100000 || b.Bonus != 20000 {
		t.Fatalf("after freeing: %s %+v", tp.Status, b)
	}
	walletClean(t)
}

// S31 (D1): an order's own promotion keeps the terms it was placed under,
// also when a void for the customer's reason works the promotion out again:
// the store changing that promotion since does not count; switching goes to
// another promotion only. Pickup, tax 12% on top, service 5%, packaging
// 10.00; "spend 100, 20 off".
//
//	tea + 2 waters 129.00 − 20.00 = 109.00, service 5.45, tax 124.45 × 12% = 14.93: 139.38
//	one water voided: 99.00 is under 100.00: no promotion; service 4.95,
//	  tax 113.95 × 12% = 13.67: 127.62
//	(the store made it "spend 50, 10 off": read now, 89.00 would pay 115.86)
//	with another promotion "spend 90, 5 off": 94.00, service 4.70,
//	  tax 108.70 × 12% = 13.04: 121.74
func TestPricingSampleS31_SamePromotionKeepsItsTerms(t *testing.T) {
	ctx, a := context.Background(), testApp
	was := app.PromotionInput{Name: "m100", Kind: "amount_off", Threshold: 10000, Value: 2000, AppliesDelivery: true, AppliesPickup: true}
	for _, c := range []struct {
		name  string
		other bool
		want  int64
	}{{"没有别的活动", false, 12762}, {"还有满 90 减 5", true, 12174}} {
		t.Run(c.name, func(t *testing.T) {
			s := newStore(t, false)
			id := s.promo(t, was)
			if c.other {
				s.promo(t, app.PromotionInput{Name: "m90", Kind: "amount_off", Threshold: 9000, Value: 500})
			}
			o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 2}})
			if o.Totals.Total != 13938 || o.Totals.Discount != 2000 || o.Totals.PromotionID != id {
				t.Fatalf("placed %+v, hand-worked 13938 with 20.00 off", o.Totals)
			}
			o, err := a.Accept(ctx, o.ID, 0, s.staff)
			noErr(t, err)
			checked(t, "S31 placed", o.ID)
			now := was
			now.Threshold, now.Value = 5000, 1000
			_, err = a.SavePromotion(ctx, s.branchID, id, now, s.staff)
			noErr(t, err)
			r, err := a.VoidLine(ctx, itemByName(o, "water").ID, app.VoidInput{Qty: 1, Reason: "不要了", ReasonKind: "customer"}, s.staff, true)
			noErr(t, err)
			o = r.Order
			checked(t, "S31 a water voided", o.ID)
			if o.Totals.Total != c.want || o.Totals.Subtotal != 9900 {
				t.Fatalf("after the void %+v, hand-worked %d", o.Totals, c.want)
			}
			// never the order's own promotion at its new terms: none, or the other one
			if o.Totals.PromotionID == id || (c.other && o.Totals.Discount != 500) || (!c.other && o.Totals.Discount != 0) {
				t.Fatalf("promotion %d, discount %d", o.Totals.PromotionID, o.Totals.Discount)
			}
		})
	}
}

// S32 (J3): a refund put into a balance on one day and changed to cash two
// days later stays "into a balance" in the refund day's reconciliation; its
// cash leaves the drawer on the day it was changed. 20.00 of a chicken.
func TestPricingSampleS32_RevokedRefundKeepsItsDay(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x",
		ToCredit: true, Consent: "in_person", Amount: i64(2000)}, ownerOf(t, s.branchID))
	noErr(t, err)
	tamper(t, `UPDATE order_refunds SET created_at = created_at - interval '2 days' WHERE id=$1`, rq.RefundID)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	then := time.Now().In(loc).AddDate(0, 0, -2).Format("2006-01-02")
	before, err := a.Reconciliation(ctx, s.branchID, nil, then, then)
	noErr(t, err)

	noErr(t, a.RevokeCreditRefund(ctx, rq.RefundID, "", s.staff))
	checked(t, "S32 paid in cash after all", o.ID)
	after, err := a.Reconciliation(ctx, s.branchID, nil, then, then)
	noErr(t, err)
	if after.Refunds != before.Refunds || after.Refunds.Total != 2000 || after.Refunds.ToCredit != 2000 || after.Refunds.Cash != 0 ||
		after.Cash.Refunded != 0 {
		t.Fatalf("the refund day changed: before %+v, after %+v, drawer %+v", before.Refunds, after.Refunds, after.Cash)
	}
	if rc := reconToday(t, s); rc.Cash.Refunded != 2000 || rc.Refunds.Total != 0 {
		t.Fatalf("today: drawer %+v refunds %+v", rc.Cash, rc.Refunds)
	}
	today := time.Now().In(loc).Format("2006-01-02")
	bs, err := a.BillSummary(ctx, s.branchID, nil, today, today)
	noErr(t, err)
	if bs.Refunded != 2000 || bs.RefundedToCredit != 2000 {
		t.Fatalf("bill: refunded %d, into balances %d; hand-worked 2000, 2000", bs.Refunded, bs.RefundedToCredit)
	}
	walletClean(t)
}

// S33 (J6, J19): "order again" leaves the gift out, so it is not charged;
// the new order earns it again. Buy a tea, get a water: one tea to pick up
// is 92.34 (S20) with or without the gift. Taking the gift off a bill with a
// promotion changes no amount and says no promotion went down.
func TestPricingSampleS33_ReorderLeavesGiftOut(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	s.gift(t, s.tea, s.water, 1, "")
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != 9234 || giftQty(o) != 1 {
		t.Fatalf("placed %+v, gifts %d", o.Totals, giftQty(o))
	}
	re, err := a.Reorder(ctx, p.AccessToken)
	noErr(t, err)
	if len(re.Lines) != 1 || re.Lines[0].ItemID != s.tea || re.Lines[0].Qty != 1 {
		t.Fatalf("order again: %+v", re.Lines)
	}
	again := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: re.Lines[0].ItemID, Qty: re.Lines[0].Qty}})
	if again.Totals.Total != 9234 || giftQty(again) != 1 {
		t.Fatalf("ordered again %+v, gifts %d; hand-worked 9234 and one free water", again.Totals, giftQty(again))
	}
	checked(t, "S33 ordered again", again.ID)

	// 2 teas 138.00 with "spend 100, 10 off": 128.00, service 6.40,
	// tax 144.40 × 12% = 17.33: 161.73; a free water off changes nothing
	s.promo(t, app.PromotionInput{Name: "m100-10", Kind: "amount_off", Threshold: 10000, Value: 1000})
	two := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	if two.Totals.Total != 16173 || giftQty(two) != 2 {
		t.Fatalf("two teas %+v, gifts %d", two.Totals, giftQty(two))
	}
	two, err = a.Accept(ctx, two.ID, 0, s.staff)
	noErr(t, err)
	vq, err := a.QuoteVoid(ctx, gifts(two)[0].ID, app.VoidInput{Qty: 1, ReasonKind: "customer"}, false)
	noErr(t, err)
	if vq.PromoDown || vq.Less != 0 || vq.After.Total != 16173 {
		t.Fatalf("a gift off: %+v", vq)
	}
}

// S34 (D2): a coupon's threshold is judged on the dishes after the dish
// promotions, as the order's promotion is. Pickup, tax 12% on top, service
// 5%, packaging 10.00; the second tea half price; a "spend 120, 20 off"
// coupon.
//
//	2 teas 138.00 − 34.50 = 103.50 < 120.00: the coupon waits (16.50 short);
//	  service 5.18, tax 118.68 × 12% = 14.24: 132.92
//	3 teas 207.00 − 34.50 = 172.50 ≥ 120.00: − 20.00 = 152.50, service 7.63,
//	  tax 170.13 × 12% = 20.42: 190.55
func TestPricingSampleS34_CouponAfterDishPromotions(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	s.promo(t, app.PromotionInput{Name: "half", Kind: "dish_second", Value: 5000, ItemIDs: []int64{s.tea}})
	cust, phone := customer(t)
	coupon := s.give(t, cust, app.CouponStoreThreshold, 2000, 12000, 7)
	quote := func(n int) *app.Quote {
		q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: n}}}, phone)
		noErr(t, err)
		return q
	}
	q := quote(2)
	if q.Totals.Total != 13292 || len(q.Coupons) != 0 {
		t.Fatalf("2 teas %+v coupons %+v", q.Totals, q.Coupons)
	}
	for _, c := range q.CouponChoices {
		if c.ID == coupon && (c.Usable || c.Reason != "below_threshold" || c.Short != 1650) {
			t.Fatalf("the coupon on 103.50: %+v", c)
		}
	}
	q = quote(3)
	if q.Totals.Total != 19055 || len(q.Coupons) != 1 {
		t.Fatalf("3 teas %+v coupons %+v", q.Totals, q.Coupons)
	}
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 3}}, false, nil)
	noErr(t, err)
	if o.Totals.Total != 19055 {
		t.Fatalf("placed %+v", o.Totals)
	}
	checked(t, "S34 coupon after the half-price tea", o.ID)
}

// J2: the discount at a table's checkout gets the same checks as anywhere:
// a typed amount needs a reason and is no discount on top of a percentage,
// and an unknown mode is no round-off.
func TestCloseTableChecksTheDiscount(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	tbl, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "J2", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 2}), s.staff)
	noErr(t, err)
	bill = finishKitchen(t, bill)
	o := bill.Order
	approver := s.staff
	approver.ApprovedBy = s.staff.ID
	for name, adj := range map[string]app.Adjust{
		"typed with no reason":        {Mode: "set_total", Amount: 10000},
		"typed on top of a percent":   {PercentBP: 9000, Mode: "set_total", Amount: 10000, Reason: "x"},
		"a mode that is not one":      {Mode: "half", Amount: 500},
		"a reason over 40 characters": {Mode: "round", Amount: 34, Reason: "一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一"},
	} {
		adj := adj
		_, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: o.ManifestVersion, PayType: "cash",
			AmountReceived: o.Totals.Total, Adjust: &adj}, approver)
		if err == nil {
			t.Fatalf("%s: the table was closed", name)
		}
		wantCode(t, err, "VALIDATION")
	}
	bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: o.ManifestVersion, PayType: "cash",
		AmountReceived: o.Totals.Total}, s.staff)
	noErr(t, err)
	checked(t, "J2 closed", bill.Order.ID)
}

// J4: a platform's charge and what it took back are recorded once for one
// Idempotency-Key. S9's Grab order: receivable 392.00, commission 117.60;
// a 5.00 charge and 36.00 taken back, each sent twice: payout
// 392.00 − 36.00 − 117.60 − 5.00 = 233.40.
func TestPlatformChargesOncePerKey(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	grab := grabFor(t, s)
	in := app.PlatformOrderInput{PlatformID: grab, PlatformNo: uniq("GF-"), CustomerName: "Ann",
		Items:         []app.StaffLine{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, {ItemID: s.water, Qty: 1}},
		MerchantPromo: 5000, PlatformPromo: 2000}
	o, err := a.PlacePlatformOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	if o.Platform.Receivable != 39200 || o.Platform.Commission != 11760 {
		t.Fatalf("placed %+v", o.Platform)
	}
	fee, back := uniq("fee"), uniq("back")
	for i := 0; i < 2; i++ {
		o, err = a.AddPlatformFee(ctx, o.ID, 500, "广告费", fee, s.staff)
		noErr(t, err)
		o, err = a.RecordPlatformDeduction(ctx, o.ID, 3600, "漏了一瓶水", back, s.staff)
		noErr(t, err)
	}
	checked(t, "J4 sent twice", o.ID)
	if o.Platform.OtherFees != 500 || o.Platform.Deducted != 3600 || o.Refunded != 3600 || o.Platform.Payout != 23340 {
		t.Fatalf("platform %+v refunded %d; hand-worked 500, 3600, 3600, 23340", o.Platform, o.Refunded)
	}
	_, err = a.AddPlatformFee(ctx, o.ID, 600, "广告费", fee, s.staff)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.RecordPlatformDeduction(ctx, o.ID, 100, "另一笔", back, s.staff)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
}

// J7: paying from a balance by code, and changing a refund into a balance
// to cash, sent again with the same Idempotency-Key after a lost answer find
// the first one instead of refusing the used code or the changed refund.
// B-S8's numbers: 338.00 from 1,000.00 + 200.00, the bonus ⌊33,800 ×
// 20,000 ÷ 120,000⌋ = 56.33, the principal 281.67.
func TestBalanceButtonsReplay(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{No: 1, Phone: phone, Source: "wechat"},
		ServiceType: "pickup", Accept: true, Items: []app.StaffLine{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}})
	noErr(t, err)
	o := out.Order
	sp, err := a.RequestCreditCode(ctx, o.ID, "", "spend", s.staff)
	noErr(t, err)
	key := uniq("spend")
	for i := 0; i < 2; i++ {
		o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, key, s.staff)
		noErr(t, err)
	}
	if o.CreditPaid != 33800 || o.StoredPrincipalPaid != 28167 || o.StoredBonusPaid != 5633 {
		t.Fatalf("paid %d = %d + %d", o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid)
	}
	if b := storedAt(t, cust, s.branchID); b.Principal != 71833 || b.Bonus != 14367 {
		t.Fatalf("left %+v, hand-worked 71833 + 14367", b)
	}
	checked(t, "J7 paid by code, sent twice", o.ID)
	_, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: "000000"}, key, s.staff)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")

	// a tea (69.00 less a 50.00 coupon from the top-up: 19.00); 10.00 of it
	// refunded into the balance, changed to cash twice with one key
	p, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	p = finishPickup(t, p, s.staff)
	if p.Totals.Total != 1900 {
		t.Fatalf("tea %+v, hand-worked 1900", p.Totals)
	}
	rq, _, err := a.Refund(ctx, p.ID, app.RefundInput{Lines: refundLines(itemByName(p, "tea").ID, 1), Reason: "x",
		ToCredit: true, Consent: "in_person", Amount: i64(1000)}, s.owner)
	noErr(t, err)
	revoke := uniq("revoke")
	noErr(t, a.RevokeCreditRefund(ctx, rq.RefundID, revoke, s.staff))
	noErr(t, a.RevokeCreditRefund(ctx, rq.RefundID, revoke, s.staff))
	wantCode(t, a.RevokeCreditRefund(ctx, rq.RefundID, "", s.staff), "INVALID_STATE")
	if b := storedAt(t, cust, s.branchID); b.Credit != 0 || b.Principal != 71833 || b.Bonus != 14367 {
		t.Fatalf("balances %+v after the change to cash", b)
	}
	checked(t, "J7 changed to cash, sent twice", p.ID)
	walletClean(t)
}
