package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Goods orders and service orders (docs/ORDER_KIND_DESIGN.md, 第零批): every
// order so far is a goods order; service offers and coupons for service
// orders never reach a goods order (K1–K3).

// kindStore is a store that sells goods and services: tax 12% included, no
// service charge or packaging, delivery 49.00; a shampoo 380.00 and a hair
// oil 260.00 (K-S1).
func kindStore(t *testing.T) (*store, int64, int64) {
	t.Helper()
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", TaxRateBP: 1200, TaxInclusive: true,
		AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 4900, Active: true})
	noErr(t, err)
	modes, err := a.SaveModes(ctx, s.branchID, []string{"visit", "pickup", "delivery"}, s.staff)
	noErr(t, err)
	if !slices.Equal(modes, []string{"delivery", "pickup", "visit"}) {
		t.Fatalf("modes %v", modes)
	}
	menu, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	mk := func(name string, price int64) int64 {
		id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: menu.Categories[0].ID, Name: name, Price: price,
			Published: true, DeliveryAvailable: true, PickupAvailable: true})
		noErr(t, err)
		return id
	}
	return s, mk("shampoo", 38000), mk("hair oil", 26000)
}

// S37 K-S1 (a): a goods order delivered takes the delivery promotion "500
// off 50", never the service promotion "1,500 off 150".
//
//	380.00 + 260.00 = 640.00 − 50.00 (29.69 / 20.31) = 590.00,
//	tax 590.00 × 12/112 = 63.21 (37.53 / 25.68), + delivery 49.00 = 639.00
func TestPricingSampleS37_KindsNeverMix(t *testing.T) {
	s, shampoo, oil := kindStore(t)
	deliveryPromo := s.promo(t, app.PromotionInput{Name: "满500减50", Kind: "amount_off", Threshold: 50000, Value: 5000})
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1500减150", Kind: "amount_off", Threshold: 150000, Value: 15000})
	_, phone := customer(t)
	o, err := s.placeAs(t, phone, "delivery", []app.QuoteLineInput{{ItemID: shampoo, Qty: 1}, {ItemID: oil, Qty: 1}}, false, nil)
	noErr(t, err)
	if o.Kind != app.KindGoods || o.Totals.Total != 63900 || o.Totals.TaxAmount != 6321 || o.Totals.Discount != 5000 ||
		o.Totals.PromotionID != deliveryPromo {
		t.Fatalf("K-S1 (a) kind %s totals %+v", o.Kind, o.Totals)
	}
	checked(t, "K-S1 (a) goods order delivered", o.ID)
}

// K2: a service offer that would beat the delivery ones never goes on a
// goods order; it shows only to a service order (here a trial), which takes
// no packaging fee and no service charge (K4).
func TestServiceOffersStayOffGoodsOrders(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	svc := s.promo(t, app.PromotionInput{Scope: "service", Name: "满100减30", Kind: "amount_off", Threshold: 10000, Value: 3000,
		PerPhoneLimit: intPtr(1)})
	_, phone := customer(t)
	for _, service := range []string{"pickup", "delivery"} {
		o, err := s.placeAs(t, phone, service, s.cart(), false, nil)
		noErr(t, err)
		if o.Totals.PromotionID != 0 || o.Totals.Discount != 0 || o.Kind != app.KindGoods {
			t.Fatalf("%s: a goods order took the service offer: %+v", service, o.Totals)
		}
		checked(t, "K2 "+service+" without the service offer", o.ID)
	}
	tr, err := a.TrialPromotions(ctx, s.branchID, app.TrialInput{ServiceType: "visit", Subtotal: 20000})
	noErr(t, err)
	// 200.00 − 30.00 = 170.00, tax 12% on top = 20.40, no packaging or service charge
	if len(tr.Rows) != 1 || tr.Rows[0].ID != svc || !tr.Rows[0].Wins || tr.Totals.Total != 19040 {
		t.Fatalf("service trial %+v totals %+v", tr.Rows, tr.Totals)
	}
	tr, err = a.TrialPromotions(ctx, s.branchID, app.TrialInput{ServiceType: "pickup", Subtotal: 20000})
	noErr(t, err)
	if len(tr.Rows) != 0 {
		t.Fatalf("pickup trial shows the service offer: %+v", tr.Rows)
	}
	// a service order's free delivery is the fee for coming to a home (免上门费, G7): nothing at
	// the store, the whole fee at a home
	free, err := a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Scope: "service", Name: "免上门费", Kind: "free_delivery"}, s.staff)
	noErr(t, err)
	noErr(t, a.SetPromotionStatus(ctx, s.branchID, free, "active", s.staff))
	tr, err = a.TrialPromotions(ctx, s.branchID, app.TrialInput{ServiceType: "visit", Subtotal: 20000, DeliveryFee: 5000})
	noErr(t, err)
	for _, r := range tr.Rows {
		if r.ID == free && (r.Wins || r.Reason != "service_type") {
			t.Fatalf("free home visit at the store: %+v", r)
		}
	}
	if tr.Totals.DeliveryFee != 0 || tr.Totals.Total != 19040 {
		t.Fatalf("visit trial with a fee: %+v", tr.Totals)
	}
	tr, err = a.TrialPromotions(ctx, s.branchID, app.TrialInput{ServiceType: "home", Subtotal: 20000, DeliveryFee: 5000})
	noErr(t, err)
	// one promotion, the one taking off more: the fee 50.00 whole beats 30.00; 200.00, tax 12% on
	// top 24.00, + 50.00 − 50.00 = 224.00
	if tr.Totals.DeliveryFee != 5000 || tr.Totals.Discount != 5000 || tr.Totals.TaxAmount != 2400 || tr.Totals.Total != 22400 {
		t.Fatalf("home trial %+v totals %+v", tr.Rows, tr.Totals)
	}
	_, err = a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Scope: "visit", Name: "x", Kind: "amount_off", Value: 100}, s.staff)
	wantCode(t, err, "VALIDATION")
}

// K3: a coupon says which orders it is for; one for service orders only is
// not offered on a goods order, one for both is. The coupon keeps what its
// batch said when it was given.
func TestCouponsByOrderKind(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	giveKinds := func(value int64, kinds []string) int64 {
		var batch, id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, kind, source, name, currency, value,
			threshold, valid_days, order_kinds) VALUES ('store',$1,'store_free','manual','k',(SELECT currency FROM branches WHERE id=$1),
			$2,0,7,$3) RETURNING id`, s.branchID, value, kinds).Scan(&batch))
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, currency,
			name, value, threshold, source, expires_at)
			SELECT id, $2, issuer, kind, branch_id, currency, name, value, threshold, source, now() + interval '7 days'
			FROM coupon_batches WHERE id=$1 RETURNING id`, batch, cust).Scan(&id))
		return id
	}
	svcOnly := giveKinds(3000, []string{"service"})
	both := giveKinds(1000, []string{"goods", "service"})
	q := s.quoteAs(t, phone, "pickup", nil)
	for _, c := range q.CouponChoices {
		if c.ID == svcOnly {
			t.Fatalf("a coupon for service orders offered on a goods order: %+v", c)
		}
	}
	if len(q.Coupons) != 1 || q.Coupons[0].ID != both {
		t.Fatalf("applied %+v", q.Coupons)
	}
	var kinds []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_kinds FROM customer_coupons WHERE id=$1`, svcOnly).Scan(&kinds))
	if !slices.Equal(kinds, []string{"service"}) {
		t.Fatalf("the coupon did not keep its batch's kinds: %v", kinds)
	}
	o, err := s.placeAs(t, phone, "pickup", s.cart(), false, nil)
	noErr(t, err)
	if st, _ := couponStatus(t, both); st != "used" {
		t.Fatalf("the coupon for both is %s", st)
	}
	if st, _ := couponStatus(t, svcOnly); st != "unused" {
		t.Fatalf("the coupon for service orders is %s", st)
	}
	checked(t, "K3 goods order with the coupon for both", o.ID)

	// a store's claim batch: goods orders when none is said; a coupon off
	// the delivery fee is for goods orders only
	id, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "满100减15", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7, TotalQuota: intPtr(10), PerCustomer: intPtr(1)}, s.staff)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_kinds FROM coupon_batches WHERE id=$1`, id).Scan(&kinds))
	if !slices.Equal(kinds, []string{"goods"}) {
		t.Fatalf("default kinds %v", kinds)
	}
	_, err = a.SaveStoreBatch(ctx, s.branchID, id, app.CouponBatchInput{Name: "满100减15", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7, TotalQuota: intPtr(10), PerCustomer: intPtr(1), OrderKinds: []string{"service", "goods"}}, s.staff)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_kinds FROM coupon_batches WHERE id=$1`, id).Scan(&kinds))
	if !slices.Equal(kinds, []string{"goods", "service"}) {
		t.Fatalf("both kinds %v", kinds)
	}
	_, err = a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "免配送费", Kind: app.CouponStoreDelivery,
		Value: 500, ValidDays: 7, TotalQuota: intPtr(10), PerCustomer: intPtr(1), OrderKinds: []string{"service"}}, s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "x", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7, TotalQuota: intPtr(10), PerCustomer: intPtr(1), OrderKinds: []string{"hire"}}, s.staff)
	wantCode(t, err, "VALIDATION")
}

// K1: an order's kind never changes; the database refuses it.
func TestOrderKindNeverChanges(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	o := s.place(t, "pickup", s.cart())
	if o.Kind != app.KindGoods {
		t.Fatalf("kind %q", o.Kind)
	}
	_, err := testApp.DB.Exec(ctx, `UPDATE orders SET kind='service' WHERE id=$1`, o.ID)
	if err == nil {
		t.Fatal("an order's kind was changed")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET kind='goods', updated_at=now() WHERE id=$1`, o.ID)
	noErr(t, err)
}

// §9: a store sells goods, services at the store, or both; the back office
// shows the pages of what it sells.
func TestStoreModes(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	if !b.SellsGoods() || b.SellsServices() {
		t.Fatalf("a store made before the sign-up asked: %v", b.ServiceModes)
	}
	for _, bad := range [][]string{{}, {"hire"}, {"visit", "boat"}, {"home", "hire"}} {
		_, err = a.SaveModes(ctx, s.branchID, bad, s.staff)
		wantCode(t, err, "VALIDATION")
	}
	// coming to homes only (上门服务, §5.9 of SERVICE_DESIGN) is selling services
	_, err = a.SaveModes(ctx, s.branchID, []string{"home"}, s.staff)
	noErr(t, err)
	b, err = a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	if b.SellsGoods() || !b.SellsServices() || !b.SellsHome() || b.SellsVisit() {
		t.Fatalf("home visits only: %v", b.ServiceModes)
	}
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit"}, s.staff)
	noErr(t, err)
	b, err = a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	if b.SellsGoods() || !b.SellsServices() || !slices.Equal(b.ServiceModes, []string{"visit"}) {
		t.Fatalf("services only: %v", b.ServiceModes)
	}
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit", "dine_in", "visit"}, s.staff)
	noErr(t, err)
	b, err = a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	if !b.SellsGoods() || !b.SellsServices() || !slices.Equal(b.ServiceModes, []string{"dine_in", "visit"}) {
		t.Fatalf("both: %v", b.ServiceModes)
	}
}
