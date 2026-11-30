package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Customer groups and money (docs/CUSTOMER_GROUP_DESIGN.md §13,
// docs/PRICING_CHECK.md §3 row 26): a group coupon is a store coupon.
// Claimed in a group or on the store's page, the same coupon on the same
// cart comes to the same money, cent for cent; samples S29 and S30.

// groupCart is the samples' cart: chicken 169.00 × 2 and a water, 368.00.
func (s *store) groupCart() []app.QuoteLineInput {
	return []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, {ItemID: s.water, Qty: 1}}
}

// placeWith places the samples' cart for delivery with these coupons.
func (s *store) placeWith(t *testing.T, phone string, coupons ...int64) *app.Order {
	t.Helper()
	ctx := context.Background()
	q, err := testApp.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: s.groupCart(),
		CouponIDs: &coupons}, phone)
	noErr(t, err)
	p, err := testApp.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	o, err := testApp.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != q.Totals.Total {
		t.Fatalf("placed %d, quoted %d", o.Totals.Total, q.Totals.Total)
	}
	return o
}

// shares are each line's discount, service charge and tax: chicken, then water.
func shares(o *app.Order) (disc, svc, tax [2]int64) {
	for i, name := range []string{"chicken", "water"} {
		it := itemByName(o, name)
		disc[i], svc[i], tax[i] = it.DiscountShare, it.ServiceShare, it.TaxShare
	}
	return
}

func sameMoney(t *testing.T, a, b *app.Order) {
	t.Helper()
	if a.Totals != b.Totals {
		t.Fatalf("totals %+v / %+v", a.Totals, b.Totals)
	}
	da, sa, ta := shares(a)
	db, sb, tb := shares(b)
	if da != db || sa != sb || ta != tb {
		t.Fatalf("shares %v %v %v / %v %v %v", da, sa, ta, db, sb, tb)
	}
	if len(a.Discounts) != len(b.Discounts) {
		t.Fatalf("discounts %+v / %+v", a.Discounts, b.Discounts)
	}
	for i := range a.Discounts {
		x, y := a.Discounts[i], b.Discounts[i]
		if x.Kind != y.Kind || x.Amount != y.Amount || x.FundedBy != y.FundedBy || (x.CouponID == nil) != (y.CouponID == nil) {
			t.Fatalf("discount %d: %+v / %+v", i, x, y)
		}
	}
}

// S29: the store's 100 off and the joining gift, a 20.00 coupon with no
// minimum: 371.85. Then the gift with the promotion and another store
// coupon of the store's, in the coupons' order.
func TestPricingSampleS29_GroupJoinGift(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	s.promo(t, app.PromotionInput{Name: "满300减100", Kind: "amount_off", Threshold: 30000, Value: 10000})
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2000, ValidDays: 7}))
	_, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	cust, phone := customer(t)
	joined, err := a.JoinGroup(ctx, cust, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	if joined.Gift == nil || joined.Gift.Value != 2000 {
		t.Fatalf("the gift: %+v", joined.Gift)
	}

	o := s.placeWith(t, phone, joined.Gift.CouponID)
	tt := o.Totals
	if tt.Subtotal != 36800 || tt.Discount != 12000 || tt.ServiceCharge != 1240 || tt.TaxAmount != 3245 || tt.Total != 37185 {
		t.Fatalf("S29 totals %+v", tt)
	}
	if d, sv, tx := shares(o); d != [2]int64{11022, 978} || sv != [2]int64{1139, 101} || tx != [2]int64{2870, 255} {
		t.Fatalf("S29 shares %v %v %v", d, sv, tx)
	}
	if len(o.Discounts) != 2 || o.Discounts[0].Kind != "promotion" || o.Discounts[0].Amount != 10000 ||
		o.Discounts[1].Kind != app.CouponStoreFree || o.Discounts[1].Amount != 2000 || o.Discounts[1].FundedBy != "store" {
		t.Fatalf("S29 discounts %+v", o.Discounts)
	}
	checked(t, "S29 满减 100 + 进群礼 20", o.ID)
	if st, at := couponStatus(t, joined.Gift.CouponID); st != "used" || at == nil || *at != o.ID {
		t.Fatalf("the gift after the order: %s %v", st, at)
	}
	g, err := a.GroupGiftOf(ctx, s.branchID, owner, 0)
	noErr(t, err)
	if g.Given != 1 || g.Used != 1 || g.Spent != 2000 {
		t.Fatalf("how the gift went: %+v", g)
	}

	// the gift, the promotion and a store "250 off 30" together: one coupon of each kind, the threshold first
	other, otherPhone := customer(t)
	j2, err := a.JoinGroup(ctx, other, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	threshold := s.give(t, other, app.CouponStoreThreshold, 3000, 25000, 10)
	o2 := s.placeWith(t, otherPhone, j2.Gift.CouponID, threshold)
	if len(o2.Discounts) != 3 || o2.Discounts[1].Kind != app.CouponStoreThreshold || o2.Discounts[2].Kind != app.CouponStoreFree ||
		o2.Totals.Discount != 15000 {
		t.Fatalf("three together: %+v %+v", o2.Discounts, o2.Totals)
	}
	checked(t, "进群礼 + 满减活动 + 店铺满减券", o2.ID)
}

// S30: a rush's "300 off 40" and the joining gift, no promotion: 442.41.
// Used after leaving the group (Q7: what was claimed stays usable). The
// same customer then uses the same coupon claimed on the store's page, on
// the same cart: the same money, cent for cent.
func TestPricingSampleS30_GroupRushAndGift(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2000, ValidDays: 7}))
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	cust, phone := customer(t)
	joined, err := a.JoinGroup(ctx, cust, app.GroupJoinIn{Code: brand})
	noErr(t, err)
	thirty := 30
	rush := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "rush", GroupIDs: []int64{id}, StartsIn: 1,
		Coupon: &app.PerkCoupon{Name: "满300减40", Kind: app.CouponStoreThreshold, Value: 4000, Threshold: 30000, ValidDays: 7, Total: &thirty}})
	_, err = a.DB.Exec(ctx, `UPDATE coupon_batches SET starts_at = now() WHERE id=$1`, *batchOfPerk(t, rush.PerkID))
	noErr(t, err)
	got, err := a.ClaimGroupPerk(ctx, cust, rush.PerkID)
	noErr(t, err)
	noErr(t, a.LeaveGroup(ctx, cust, id))

	o := s.placeWith(t, phone, got.ID, joined.Gift.CouponID)
	tt := o.Totals
	if tt.Subtotal != 36800 || tt.Discount != 6000 || tt.ServiceCharge != 1540 || tt.TaxAmount != 4001 || tt.Total != 44241 {
		t.Fatalf("S30 totals %+v", tt)
	}
	if d, sv, tx := shares(o); d != [2]int64{5511, 489} || sv != [2]int64{1414, 126} || tx != [2]int64{3565, 316} {
		t.Fatalf("S30 shares %v %v %v", d, sv, tx)
	}
	if len(o.Discounts) != 2 || o.Discounts[0].Kind != app.CouponStoreThreshold || o.Discounts[0].Amount != 4000 ||
		o.Discounts[1].Kind != app.CouponStoreFree || o.Discounts[1].Amount != 2000 {
		t.Fatalf("S30 discounts %+v", o.Discounts)
	}
	checked(t, "S30 抢到的满300减40 + 进群礼 20，退群后下单", o.ID)

	// the same coupon from the store's page, the same customer, the same cart
	page, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "满300减40", Kind: app.CouponStoreThreshold,
		Value: 4000, Threshold: 30000, ValidDays: 7}, s.staff)
	noErr(t, err)
	fromPage, err := a.ClaimCoupon(ctx, s.slug, page, cust)
	noErr(t, err)
	joinGroup(t, cust, brand)
	_, err = a.ClaimGroupPerk(ctx, cust, rush.PerkID)
	wantCode(t, err, "COUPON_UNAVAILABLE") // one each
	second := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id},
		Coupon: &app.PerkCoupon{Name: "满300减40", Kind: app.CouponStoreThreshold, Value: 4000, Threshold: 30000, ValidDays: 7}})
	fromGroup, err := a.ClaimGroupPerk(ctx, cust, second.PerkID)
	noErr(t, err)
	if fromGroup.Value != fromPage.Value || fromGroup.Threshold != fromPage.Threshold || fromGroup.Kind != fromPage.Kind {
		t.Fatalf("group %+v, page %+v", fromGroup, fromPage)
	}
	og := s.placeWith(t, phone, fromGroup.ID)
	checked(t, "群专享满300减40", og.ID)
	op := s.placeWith(t, phone, fromPage.ID)
	checked(t, "店铺页领的满300减40", op.ID)
	sameMoney(t, og, op)
	if og.Totals.Discount != 4000 {
		t.Fatalf("the coupon took %d", og.Totals.Discount)
	}
}
