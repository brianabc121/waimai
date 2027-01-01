package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// featureInUse wants the switch refused for what is in use (GJ6), with
// these kinds of it listed.
func featureInUse(t *testing.T, err error, kinds ...string) {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "FEATURE_IN_USE" {
		t.Fatalf("want FEATURE_IN_USE, got %v", err)
	}
	c, _ := ae.Details.(*app.FeatureCheck)
	if c == nil {
		t.Fatalf("details %#v", ae.Details)
	}
	got := map[string]bool{}
	for _, b := range c.Blocks {
		got[b.Kind] = b.Count > 0
	}
	for _, k := range kinds {
		if !got[k] {
			t.Fatalf("blocks %+v: no %s", c.Blocks, k)
		}
	}
}

// GJ-S1 (docs/PRICING_CHECK.md §4, docs/MERCHANT_FEATURES_DESIGN.md §16):
// 商品营销 is not turned off while one runs; ended and turned off, a new
// order is at the full price and the old one keeps what it was sold at.
func TestPricingSampleGJS1_ItemPromosOff(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	owner := &app.User{}
	half := s.promo(t, app.PromotionInput{Name: "第二件半价", Kind: "dish_second", Value: 5000, ItemIDs: []int64{s.tea}})
	four := []app.QuoteLineInput{{ItemID: s.tea, Qty: 4}}

	// four teas, two at half price: 276.00 − 69.00 = 207.00; 5% is 10.35;
	// 12% of 207.00 + 10.00 + 10.35 = 227.35 is 27.282 → 27.28; 254.63
	before := s.place(t, "pickup", four)
	if before.Totals.Discount != 6900 || before.Totals.ServiceCharge != 1035 || before.Totals.TaxAmount != 2728 || before.Totals.Total != 25463 {
		t.Fatalf("with the offer %+v", before.Totals)
	}
	checked(t, "GJ-S1 第二件半价时的单", before.ID)

	_, err := a.SetFeature(ctx, owner, s.branchID, "item_promos", false)
	featureInUse(t, err, "item_promos_active")

	noErr(t, a.SetPromotionStatus(ctx, s.branchID, half, "ended", s.staff))
	_, err = a.SetFeature(ctx, owner, s.branchID, "item_promos", false)
	noErr(t, err)

	// 276.00, 5% is 13.80; 12% of 299.80 is 35.976 → 35.98; 335.78
	after := s.place(t, "pickup", four)
	if after.Totals.Discount != 0 || after.Totals.ServiceCharge != 1380 || after.Totals.TaxAmount != 3598 || after.Totals.Total != 33578 {
		t.Fatalf("turned off %+v", after.Totals)
	}
	checked(t, "GJ-S1 关掉商品营销后的新单", after.ID)
	old, err := a.GetOrder(ctx, before.ID)
	noErr(t, err)
	if old.Totals.Total != 25463 {
		t.Fatalf("the order of before %+v", old.Totals)
	}
	checked(t, "GJ-S1 关掉后的老单", before.ID)

	// no new one, none started again; the offers on the whole order are
	// 优惠活动和券's, still on
	_, err = a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Name: "x", Kind: "dish_second", Value: 5000,
		ItemIDs: []int64{s.tea}, AppliesPickup: true}, s.staff)
	wantCode(t, err, "FEATURE_OFF")
	wantCode(t, a.SetPromotionStatus(ctx, s.branchID, half, "active", s.staff), "FEATURE_OFF")
	s.promo(t, app.PromotionInput{Name: "满 300 减 30", Kind: "amount_off", Threshold: 30000, Value: 3000})
}

// GJ-S2: 优惠活动和券 is not turned off while an offer runs or store coupons
// are given out; turned off, the coupon a customer holds still takes its
// money off, and the owner makes no new offer.
func TestPricingSampleGJS2_PromosOffCouponKept(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	owner := &app.User{}
	off := s.promo(t, app.PromotionInput{Name: "满 300 减 30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	cust, phone := customer(t)
	coupon := s.give(t, cust, app.CouponStoreThreshold, 2000, 10000, 7)
	// claimed on the store page (店铺领券), whose batch is still given out
	var batch int64
	noErr(t, a.DB.QueryRow(ctx, `UPDATE coupon_batches SET source='claim' WHERE id=(SELECT batch_id FROM customer_coupons WHERE id=$1)
		RETURNING id`, coupon).Scan(&batch))
	_, err := a.DB.Exec(ctx, `UPDATE customer_coupons SET source='claim' WHERE id=$1`, coupon)
	noErr(t, err)

	_, err = a.SetFeature(ctx, owner, s.branchID, "promos", false)
	featureInUse(t, err, "promos_active", "coupons_active")
	noErr(t, a.SetPromotionStatus(ctx, s.branchID, off, "ended", s.staff))
	noErr(t, a.SetStoreBatchStatus(ctx, s.branchID, batch, "ended", s.staff))
	_, err = a.SetFeature(ctx, owner, s.branchID, "promos", false)
	noErr(t, err)

	// one chicken 169.00 with the coupon of 20.00 over 100.00: 149.00; 5% is
	// 7.45; 12% of 149.00 + 10.00 + 7.45 = 166.45 is 19.974 → 19.97; 186.42
	lines := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}
	coupons := []int64{coupon}
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: lines, CouponIDs: &coupons}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Discount != 2000 || o.Totals.ServiceCharge != 745 || o.Totals.TaxAmount != 1997 || o.Totals.Total != 18642 {
		t.Fatalf("with the coupon kept %+v", o.Totals)
	}
	if st, at := couponStatus(t, coupon); st != "used" || at == nil || *at != o.ID {
		t.Fatalf("coupon %s %v", st, at)
	}
	checked(t, "GJ-S2 关掉优惠后用手上的店铺券", o.ID)

	_, err = a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Name: "x", Kind: "amount_off", Threshold: 30000, Value: 3000,
		AppliesPickup: true}, s.staff)
	wantCode(t, err, "FEATURE_OFF")
	wantCode(t, a.SetPromotionStatus(ctx, s.branchID, off, "active", s.staff), "FEATURE_OFF")
	// 商品营销 is a feature of its own, still on
	s.promo(t, app.PromotionInput{Name: "第二件半价", Kind: "dish_second", Value: 5000, ItemIDs: []int64{s.tea}})
}

// 拼单 (F24) is not turned off while one takes orders or a place starts them
// every week; its receipt code goes with it.
func TestFeatureGroupRunsOff(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	owner := &app.User{}
	_, err := a.DB.Exec(ctx, `INSERT INTO group_runs (branch_id, brand_id, code, mode, serve_at, closes_at, status)
		SELECT $1, id, $2, 'pickup', now() + interval '2 hours', now() + interval '1 hour', 'open' FROM brands WHERE branch_id=$1 AND is_main`,
		s.branchID, uniq("r")[:8])
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "group_runs", false)
	featureInUse(t, err, "group_runs_open")
	_, err = a.DB.Exec(ctx, `UPDATE group_runs SET status='cancelled' WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "group_runs", false)
	noErr(t, err)
}
