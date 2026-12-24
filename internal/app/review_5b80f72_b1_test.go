package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Review of main 5b80f72 (2026-12-14), batch 1: order money.

// S64 (B01-1): a table's "spend 300, 30 off" stays on every round. The store
// includes tax, service 5%, no packaging at a table.
//
//	round 1: chicken 169.00 × 2 + tea 69.00 = 407.00 ≥ 300 → − 30.00 = 377.00,
//	  service 377.00 × 5% = 18.85: 395.85
//	round 2, the same again: 814.00 − 30.00 = 784.00, service 39.20: 823.20
//	  (before: the bill's own promotion was left out of the choice and
//	  nothing kept it: 814.00, service 40.70: 854.70, 31.50 too much)
//	round 3, a tea: 883.00 − 30.00 = 853.00, service 42.65: 895.65
//	the guest sends a tea back: 814.00 again: 823.20
func TestPricingSampleS64_TablePromotionEveryRound(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	promo := s.promo(t, app.PromotionInput{Scope: "dine_in", Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	tbl, _ := s.table(t, "S64")
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	round := func(step string, want int64, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(lines...), s.staff)
		noErr(t, err)
		o := bill.Order
		checked(t, step, o.ID)
		if o.Totals.Total != want || o.Totals.Discount != 3000 || o.Totals.PromotionID != promo {
			t.Fatalf("%s: %+v, hand-worked %d with 30.00 off", step, o.Totals, want)
		}
		return o
	}
	meal := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, {ItemID: s.tea, Qty: 1}}
	round("S64 round 1", 39585, meal...)
	round("S64 round 2", 82320, meal...)
	o := round("S64 round 3", 89565, app.QuoteLineInput{ItemID: s.tea, Qty: 1})
	var tea int64
	for _, it := range o.Items {
		if it.Name == "tea" {
			tea = it.ID // the last tea line
		}
	}
	r, err := a.VoidLine(ctx, tea, app.VoidInput{Qty: 1, Reason: "不要了", ReasonKind: "customer"}, s.staff, true)
	noErr(t, err)
	checked(t, "S64 a tea sent back", r.Order.ID)
	if tt := r.Order.Totals; tt.Total != 82320 || tt.Discount != 3000 || tt.PromotionID != promo {
		t.Fatalf("after the void %+v, hand-worked 823.20 with 30.00 off", tt)
	}
}

// S65 (B01-2, brian 2026-12-15): a goods promotion with a minimum spend is
// checked again when the customer's own change leaves less, as a whole-order
// promotion is; the store's fault keeps it. Tax 12% on top, service 5%,
// packaging 10.00. Chicken 20% off when the goods reach 350.00.
//
//	placed: chicken 169.00 × 2 + water 30.00 = 368.00 ≥ 350 → − 67.60 = 300.40,
//	  service 15.02, tax (300.40 + 10.00 + 15.02) × 12% = 39.0504 → 39.05:
//	  300.40 + 15.02 + 10.00 + 39.05 = 364.47
//	the customer drops the water: 338.00 < 350, no promotion: service 16.90,
//	  tax (338.00 + 10.00 + 16.90) × 12% = 43.788 → 43.79: 408.69
//	  (before: still − 67.60: 270.40 + 13.52 + 10.00 + 35.27 = 329.19)
//	the store is out of water instead: the promotion stays: 270.40, service
//	  13.52, tax (270.40 + 10.00 + 13.52) × 12% = 35.2704 → 35.27: 329.19
func TestPricingSampleS65_GoodsPromotionMinimumAfterVoid(t *testing.T) {
	ctx, a := context.Background(), testApp
	for _, c := range []struct {
		name, kind string
		want, off  int64
	}{{"顾客原因", "customer", 40869, 0}, {"店铺原因", "store", 32919, 6760}} {
		t.Run(c.name, func(t *testing.T) {
			s := newStore(t, false)
			s.promo(t, app.PromotionInput{Name: "鸡8折满350", Kind: "dish_percent", Value: 2000, Threshold: 35000,
				ItemIDs: []int64{s.chicken}, AppliesDelivery: true, AppliesPickup: true})
			o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, {ItemID: s.water, Qty: 1}})
			if o.Totals.Total != 36447 || o.Totals.Subtotal != 36800 {
				t.Fatalf("placed %+v, hand-worked 364.47", o.Totals)
			}
			o, err := a.Accept(ctx, o.ID, 0, s.staff)
			noErr(t, err)
			checked(t, "S65 placed", o.ID)
			r, err := a.VoidLine(ctx, itemByName(o, "water").ID, app.VoidInput{Qty: 1, Reason: "x", ReasonKind: c.kind}, s.staff, true)
			noErr(t, err)
			checked(t, "S65 water voided", r.Order.ID)
			if tt := r.Order.Totals; tt.Total != c.want || tt.Subtotal != 33800 || tt.Discount != c.off {
				t.Fatalf("after the void %+v, hand-worked %d with %d off", tt, c.want, c.off)
			}
		})
	}
}

// B01-3: a table's gift is not held back by what only a takeaway uses up.
// Water's recipe is a cup counted for takeaway only, and none is in stock:
// a pickup order gets no water, the table gets its two.
func TestTableGiftIgnoresTakeawayOnlyStock(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	s.setStop(t, "cupM", "pack", "pc", true)
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "recipe",
		Lines: []app.RecipeRow{{StockItemID: s.ids["cupM"], Qty: 1 * milli, Only: "takeout"}}}, sys))
	s.gift(t, s.tea, s.water, 1, "dine_in")
	s.gift(t, s.tea, s.water, 1, "")
	if o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}); giftQty(o) != 0 {
		t.Fatalf("no cup, a takeaway gets no water: %+v", o.Items)
	}
	tbl, _ := s.table(t, "B013")
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 2}), s.staff)
	noErr(t, err)
	checked(t, "B01-3 two teas at a table", bill.Order.ID)
	if giftQty(bill.Order) != 2 {
		t.Fatalf("the table's two waters need no cup: %+v", bill.Order.Items)
	}
}

// B01-4, B21-1: a coupon used on an order that was cancelled, given back and
// used again is one coupon used once: 15.00 off, not 30.00.
func TestCouponStatsCountAReusedCouponOnce(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	batchID, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "满100减15", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7}, s.staff)
	noErr(t, err)
	cust, phone := customer(t)
	c, err := a.ClaimCoupon(ctx, s.slug, batchID, cust)
	noErr(t, err)
	use := func() (*app.Order, string) {
		t.Helper()
		q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: s.cart(), CouponIDs: &[]int64{c.ID}}, phone)
		noErr(t, err)
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		return o, p.AccessToken
	}
	stats := func() app.BatchStats {
		t.Helper()
		list, err := a.ListStoreBatches(ctx, s.branchID)
		noErr(t, err)
		for _, b := range list {
			if b.ID == batchID {
				return b.Stats
			}
		}
		t.Fatal("no batch")
		return app.BatchStats{}
	}
	_, tok := use()
	if st := stats(); st.Issued != 1 || st.Used != 1 || st.Spent != 1500 {
		t.Fatalf("used once: %+v", st)
	}
	_, err = a.CustomerCancel(ctx, tok)
	noErr(t, err)
	if st := stats(); st.Issued != 1 || st.Used != 0 || st.Spent != 0 {
		t.Fatalf("cancelled: %+v", st)
	}
	o, _ := use()
	checked(t, "B01-4 the coupon used again", o.ID)
	if st := stats(); st.Issued != 1 || st.Used != 1 || st.Spent != 1500 {
		t.Fatalf("one coupon, one live order, 15.00 off: %+v", st)
	}
}

// B01-5: a coupon with no minimum spend is saved with none, whatever the
// client sent.
func TestNoMinimumCouponSavesNoMinimum(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	id, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "无门槛15", Kind: app.CouponStoreFree,
		Value: 1500, Threshold: 99900, ValidDays: 7}, s.staff)
	noErr(t, err)
	var th int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT threshold FROM coupon_batches WHERE id=$1`, id).Scan(&th))
	if th != 0 {
		t.Fatalf("threshold %d saved on a coupon with no minimum", th)
	}
}

// B01-6: a share of two large amounts does not overflow on the way.
func TestMulDivRoundWide(t *testing.T) {
	// 10,000,000₫ held of a promotion, 100,000,000₫ of 300,000,000₫ of goods
	// left (amounts in hundredths): 1e9 × 1e10 / 3e10 = 333,333,333.33… → 333,333,333
	if got := pricing.MulDivRound(1_000_000_000, 10_000_000_000, 30_000_000_000); got != 333_333_333 {
		t.Fatalf("got %d", got)
	}
}

// B01-11: a promotion limited to once per customer is the walk-in's who left
// no phone number, each time: their bill showed it, and paying must not
// refuse it because another walk-in used it. Massage 600.00 (tax included),
// spend 500 get 50 off: 550.00.
func TestWalkInsDoNotShareAPerCustomerLimit(t *testing.T) {
	s := newMassageShop(t)
	s.inDaytime(t)
	ctx := context.Background()
	promo := s.promo(t, app.PromotionInput{Scope: "service", Name: "满500减50", Kind: "amount_off", Threshold: 50000, Value: 5000,
		PerPhoneLimit: intPtr(1)})
	s.serviceQueue(t, app.RotFreeLongest)
	for i := range 2 {
		tk, err := testApp.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 1, Source: "staff", ItemID: s.body}, s.staff0())
		noErr(t, err)
		id, err := testApp.DeskStart(ctx, s.branchID, app.DeskStartInput{TicketID: tk.ID, StaffID: s.staff["Lily"],
			ResourceID: s.rooms["大厅1"]}, s.staff0())
		noErr(t, err)
		o := s.order(t, id)
		if o.Totals.Total != 55000 || o.Totals.PromotionID != promo {
			t.Fatalf("walk-in %d: %+v, hand-worked 550.00", i+1, o.Totals)
		}
		o = s.pay(t, o)
		checked(t, "B01-11 walk-in paid", o.ID)
		if o.Totals.Total != 55000 || o.Totals.PromotionID != promo {
			t.Fatalf("walk-in %d paid: %+v", i+1, o.Totals)
		}
	}
}

// Review 5b80f72 B03-6: a platform order the platform took 30.00 back on
// before it left the store, then cancelled. The order is in no takings any
// more, so its deduction is in no refunds either: the platform's row, the
// refunds of the day and the brand's refunds are all 0 for it. Hand numbers:
// it is the store's only order, so before the cancel the day shows 30.00
// taken back and after it nothing at all.
func TestCancelledPlatformOrderDeductionLeavesTheReconciliation(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	grab := grabFor(t, s)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")

	o, err := a.PlacePlatformOrder(ctx, s.branchID, s.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab, PlatformNo: uniq("GF-"),
		Items: []app.StaffLine{{ItemID: s.water, Qty: 4}}})
	noErr(t, err)
	checked(t, "平台单", o.ID)
	o, err = a.RecordPlatformDeduction(ctx, o.ID, 3000, "顾客投诉", uniq("k"), s.staff)
	noErr(t, err)
	checked(t, "平台扣款", o.ID)
	// a key is required: without one a second press would be a second deduction (B03-9)
	_, err = a.RecordPlatformDeduction(ctx, o.ID, 100, "没有键", "", s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.AddPlatformFee(ctx, o.ID, 100, "没有键", "", s.staff)
	wantCode(t, err, "VALIDATION")

	r, err := a.Reconciliation(ctx, s.branchID, nil, today, today)
	noErr(t, err)
	if len(r.Platforms) != 1 || r.Platforms[0].Deducted != 3000 || r.Refunds.Total != 3000 {
		t.Fatalf("before the cancel: platforms %+v refunds %+v", r.Platforms, r.Refunds)
	}

	_, err = a.StaffCancel(ctx, o.ID, 0, "平台已取消", s.staff)
	noErr(t, err)
	checked(t, "平台已取消", o.ID)
	r, err = a.Reconciliation(ctx, s.branchID, nil, today, today)
	noErr(t, err)
	if r.Count != 0 || r.Total != 0 || r.Refunds.Total != 0 || r.Refunds.Count != 0 || r.Net != 0 {
		t.Fatalf("after the cancel: count %d total %d refunds %+v net %d", r.Count, r.Total, r.Refunds, r.Net)
	}
	for _, p := range r.Platforms {
		if p.Deducted != 0 || p.Payout != 0 || p.Receivable != 0 {
			t.Fatalf("after the cancel the platform row is %+v, want nothing", p)
		}
	}
	for _, x := range r.Brands {
		if x.Refunds != 0 {
			t.Fatalf("brand refunds %+v, want 0", x)
		}
	}
}

// Review 5b80f72 B04-10: staff type a phone number with spaces. The quote
// looks the customer up by the same digits as the order, so a promotion the
// customer has used up is not promised again. Hand numbers: 2 tea 138.00,
// 满100减20 once per customer: the first order has 20.00 off, the quote for
// the second none, typed with spaces or without.
func TestStaffQuoteKnowsAPhoneTypedWithSpaces(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	promo := s.promo(t, app.PromotionInput{Name: "满100减20", Kind: "amount_off", Threshold: 10000, Value: 2000, PerPhoneLimit: intPtr(1)})
	_, phone := customer(t)
	in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "phone"}, ServiceType: "pickup",
		Items: []app.StaffLine{{ItemID: s.tea, Qty: 2}}}
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	checked(t, "B04-10 first order", out.Order.ID)
	if out.Order.Totals.Discount != 2000 || out.Order.Totals.PromotionID != promo {
		t.Fatalf("first order: %+v, want 20.00 off", out.Order.Totals)
	}
	plain, err := a.StaffQuote(ctx, s.branchID, in)
	noErr(t, err)
	in.Member.Phone = phone[:4] + " " + phone[4:7] + "-" + phone[7:]
	spaced, err := a.StaffQuote(ctx, s.branchID, in)
	noErr(t, err)
	if plain.Totals.Discount != 0 || spaced.Totals.Discount != 0 || spaced.Totals.Total != plain.Totals.Total {
		t.Fatalf("second quote: plain %+v, spaced %+v, want no discount in either", plain.Totals, spaced.Totals)
	}
}

// Review 5b80f72 B05-2: the list of online payments shows what the channel
// took, the same sum as its row on the reconciliation page. Hand numbers
// (tax included, service 5%, packaging 10.00): 3 water 90.00 + 4.50 + 10.00
// = 104.50; 30.00 of it from the customer's balance, so GCash took 74.50.
func TestOnlinePaymentListShowsWhatTheChannelTook(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	gcash := payPH(t, s)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")
	cust, phone := customer(t)

	first, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	first = finishPickup(t, first, s.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "chicken").ID, 1), Reason: "凉了",
		ToCredit: true, Consent: "in_person", Amount: i64(3000), IdemKey: uniq("idem")}, s.staff)
	noErr(t, err)
	checked(t, "B05-2 refund into the balance", first.ID)
	if got := creditAt(t, cust, s.branchID); got != 3000 {
		t.Fatalf("balance %d, want 30.00", got)
	}

	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 3}}, true, nil)
	noErr(t, err)
	if o.Totals.Total != 10450 || o.CreditPaid != 3000 || o.Due != 7450 {
		t.Fatalf("placed: total %d from the balance %d due %d, hand-worked 104.50 / 30.00 / 74.50", o.Totals.Total, o.CreditPaid, o.Due)
	}
	o = finishPickup(t, o, s.staff)
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "online", ChannelID: gcash}, s.staff)
	noErr(t, err)
	checked(t, "B05-2 paid by GCash", o.ID)

	r, err := a.Reconciliation(ctx, s.branchID, nil, today, today)
	noErr(t, err)
	var row int64 = -1
	for _, x := range r.Rows {
		if x.PayType == "online" && x.ChannelID == gcash {
			row = x.Amount
		}
	}
	l, err := a.OnlinePayments(ctx, s.branchID, nil, today, today, gcash, "")
	noErr(t, err)
	if row != 7450 || len(l) != 1 || l[0].OrderID != o.ID || l[0].Amount != 7450 {
		t.Fatalf("GCash row %d, list %+v, hand-worked 74.50 in both", row, l)
	}
	walletClean(t)
}

// Review 5b80f72 B05-3 (brian: a delivery platform's own discount has its own
// column and is not in what the platform owes). One Grab order Grab gave
// 10.00 on, one pickup order with a 5.00 platform coupon, both completed.
// Hand numbers: the platform owes 5.00; delivery platforms gave 10.00; the
// takings are what the two customers paid + 15.00.
func TestBillKeepsADeliveryPlatformsDiscountApart(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	grab := grabFor(t, s)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")
	cust, phone := customer(t)
	pf := s.give(t, cust, app.CouponPlatformFree, 500, 0, 30)
	q := s.quoteAs(t, phone, "pickup", &[]int64{pf})
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	g, err := a.PlacePlatformOrder(ctx, s.branchID, s.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab,
		PlatformNo: uniq("GF-"), CustomerName: "Ann", Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}, PlatformPromo: 1000})
	noErr(t, err)
	// the pickup goes through the counter (its coupon goes into the
	// merchant's balance as it is picked up, W70); Grab's is delivered by hand
	mine, err := a.GetOrder(ctx, p.OrderID)
	noErr(t, err)
	mine = finishPickup(t, mine, s.staff)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', fulfillment_status='delivered', completed_at=now() WHERE id=$1`, g.ID)
	noErr(t, err)
	g, err = a.GetOrder(ctx, g.ID)
	noErr(t, err)
	paid := mine.Totals.Total + g.Totals.Total

	sum, err := a.BillSummary(ctx, s.branchID, nil, today, today)
	noErr(t, err)
	if sum.Orders != 2 || sum.PlatformDiscount != 500 || sum.DeliveryPlatform != 1000 || sum.Paid != paid || sum.Takings != paid+1500 {
		t.Fatalf("summary: %d orders, the platform owes %d, delivery platforms gave %d, paid %d, takings %d; hand-worked 2 / 5.00 / 10.00 / %d / %d",
			sum.Orders, sum.PlatformDiscount, sum.DeliveryPlatform, sum.Paid, sum.Takings, paid, paid+1500)
	}
	for _, k := range sum.Kinds {
		if k.Kind == app.CouponPlatformFree && (k.Orders != 1 || k.Amount != sum.PlatformDiscount) {
			t.Fatalf("platform coupons by kind %+v, the platform owes %d", k, sum.PlatformDiscount)
		}
	}
	l, err := a.Bills(ctx, s.branchID, nil, today, today, "")
	noErr(t, err)
	for _, o := range l.Orders {
		switch o.ID {
		case g.ID:
			if o.DeliveryPlatform != 1000 || o.PlatformFree != 0 || o.Takings != o.Paid+1000 {
				t.Fatalf("Grab's row: %+v", o)
			}
		case mine.ID:
			if o.DeliveryPlatform != 0 || o.PlatformFree != 500 || o.Takings != o.Paid+500 {
				t.Fatalf("the pickup row: %+v", o)
			}
		}
	}
	if l.Sum.DeliveryPlatform != 1000 || l.Sum.PlatformFree != 500 || l.Sum.Takings != l.Sum.Paid+1500 {
		t.Fatalf("sum row: %+v", l.Sum)
	}
	stores, err := a.StoreBills(ctx, today, today)
	noErr(t, err)
	found := false
	for _, x := range stores {
		if x.BranchID == s.branchID {
			found = true
			if x.PlatformDiscount != 500 {
				t.Fatalf("the platform's page: owes the store %d, want 5.00", x.PlatformDiscount)
			}
		}
	}
	if !found {
		t.Fatalf("the store is not on the platform's bill page")
	}
}

// Review 5b80f72 B05-6: the month's sheet proposes to take a loan off the
// wages only while that loan is still owed. Hand numbers: 小林 borrows
// 3,000.00 to come off his pay at 1,000.00 a month: the sheet says 1,000.00.
// He hands back 2,600.00: 400.00 is left of it, the sheet says 400.00. He
// hands back the last 400.00, then borrows 500.00 to give back in cash:
// nothing was agreed to come off his pay, the sheet says 0 (the old sum:
// min(1,000.00, 500.00) = 500.00).
func TestPayrollSheetLeavesOutALoanPaidBack(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	month := now.In(f.loc).Format("2006-01")
	deduct := func(step string, want, due int64) {
		t.Helper()
		sh, err := a.PayrollSheetOf(ctx, f.owner, f.s.branchID, month, now)
		noErr(t, err)
		for _, x := range sh.Lines {
			if x.UserID == f.linID {
				if x.Deduct != want || x.Due != due {
					t.Fatalf("%s: the sheet says %d off the pay, owing %d; hand-worked %d and %d", step, x.Deduct, -x.Due, want, -due)
				}
				return
			}
		}
		if want != 0 || due != 0 {
			t.Fatalf("%s: 小林 is not on the sheet", step)
		}
	}
	borrow := func(ask app.AdvanceAsk, key string) {
		t.Helper()
		r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "advance", Advance: &ask}, now)
		noErr(t, err)
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
		f.pay(t, f.owner, app.StaffMoveInput{RequestID: r.ID, Amount: ask.Amount, Way: "cash"}, uniq(key), now)
	}
	back := func(amount int64, key string) {
		t.Helper()
		_, err := a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: amount, Way: "cash"}, uniq(key), now)
		noErr(t, err)
	}
	borrow(app.AdvanceAsk{Amount: 300000, Repay: "payroll", PerMonth: 100000}, "b056-1")
	deduct("borrowed", 100000, -300000)
	back(260000, "b056-2")
	deduct("400.00 left of the loan", 40000, -40000)
	back(40000, "b056-3")
	deduct("paid back", 0, 0)
	borrow(app.AdvanceAsk{Amount: 50000, Repay: "cash"}, "b056-4")
	deduct("a loan to give back in cash", 0, -50000)
	staffChecked(t, "B05-6")
}

// Review 5b80f72 B11-9: a sheet cannot give a timed table's service a price
// (it would be charged on top of the time, at every table opened); the same
// row with 0 goes through as before.
func TestImportDoesNotPriceATimedTable(t *testing.T) {
	s := newVenueShop(t, time.Now().Add(-6*time.Hour))
	ctx := context.Background()
	var cat, name string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT c.name, i.name FROM menu_items i JOIN menu_categories c ON c.id = i.category_id
		WHERE i.branch_id=$1 AND i.book_shape='timed' AND NOT i.archived ORDER BY i.id LIMIT 1`, s.branchID).Scan(&cat, &name))
	head := []any{"分类 *", "菜名 *", "价格（PHP） *"}
	m := runImport(t, s.branchID, sheet(t, [][]any{head, {cat, name, 100}}))
	if len(m.Rows) != 1 || len(m.Rows[0].Errors) != 1 || m.Rows[0].Errors[0] != "timed_price" || m.ValidRows != 0 {
		t.Fatalf("a price for a timed table: %+v", m.Rows)
	}
	m = runImport(t, s.branchID, sheet(t, [][]any{head, {cat, name, 0}}))
	if len(m.Rows) != 1 || len(m.Rows[0].Errors) != 0 || m.Rows[0].Action != "update" {
		t.Fatalf("the same row with 0: %+v", m.Rows)
	}
}

// Review 5b80f72 B02-1: the answer a refund writes on the customer's
// after-sales request says the amount in the currency's units. Hand numbers:
// staff give back 120.50 for one chicken: "chicken ×1 PHP 120.50 (cash)"
// (the old text: "PHP 12050").
func TestAftersaleReplySaysTheAmountInUnits(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
		Items: []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, err = a.RequestAftersale(ctx, p.AccessToken, app.AftersaleInput{Reason: "quality", Detail: "凉了"})
	noErr(t, err)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "凉了",
		Method: "cash", Amount: i64(12050), IdemKey: uniq("idem")}, s.staff)
	noErr(t, err)
	checked(t, "B02-1 refund", o.ID)
	o, err = a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Aftersale == nil || o.Aftersale.Status != "resolved" || o.Aftersale.Reply != "chicken ×1 PHP 120.50 (cash)" {
		t.Fatalf("the answer: %+v, want \"chicken ×1 PHP 120.50 (cash)\"", o.Aftersale)
	}
}

// Review 5b80f72 B02-13: an order paid in advance is delivered. Whatever the
// rider typed, no cash was taken and nothing was due at the door: the order
// has no cash to hand in and the audit line says 0 and 0.
func TestPrepaidDeliveryRecordsNoCashAtTheDoor(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	gcash := payPH(t, s)
	_, phone := customer(t)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: phone, Source: "phone", AddressLine: "1 Ayala Ave"},
		ServiceType: "delivery", ZoneID: &s.zoneID, Accept: true, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}},
		Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	noErr(t, err)
	o := out.Order
	if o.PaymentStatus != "paid" {
		t.Fatalf("placed: %s, want paid in advance", o.PaymentStatus)
	}
	for _, it := range o.Items {
		if it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", s.staff)
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.RiderDeliverPaid(ctx, o.Delivery.ID, s.rider1, 20000, nil)
	noErr(t, err)
	checked(t, "B02-13 delivered", o.ID)
	if o.Cash != nil || o.PaymentStatus != "paid" || o.PayType != "online" {
		t.Fatalf("delivered: cash %+v, %s by %s", o.Cash, o.PaymentStatus, o.PayType)
	}
	var due, collected int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT (detail->>'amount_due')::bigint, (detail->>'amount_collected')::bigint FROM audit_logs
		WHERE order_id=$1 AND action='delivery.delivered' ORDER BY id DESC LIMIT 1`, o.ID).Scan(&due, &collected))
	if due != 0 || collected != 0 {
		t.Fatalf("the audit line says %d due and %d collected at the door, want 0 and 0", due, collected)
	}
}
