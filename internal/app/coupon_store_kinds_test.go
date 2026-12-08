package app_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// platformCoupon gives the customer a platform coupon of 50.00 for the
// given kinds of order, in the store's country and currency.
func platformCoupon(t *testing.T, branchID, customerID int64, kinds string) int64 {
	t.Helper()
	ctx := context.Background()
	var batch, id int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, currency, value, threshold,
		valid_days, scope, country_code, order_kinds)
		SELECT 'platform', 'platform_free', 'manual', '平台券', currency, 5000, 0, 7, 'all', country_code, $2::text[]
		FROM branches WHERE id=$1 RETURNING id`, branchID, kinds).Scan(&batch))
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, currency, name, value,
		threshold, source, expires_at, country_code)
		SELECT id, $2, issuer, kind, currency, name, value, threshold, source, now() + interval '7 days', country_code
		FROM coupon_batches WHERE id=$1 RETURNING id`, batch, customerID).Scan(&id))
	return id
}

// Platform coupons are for marketplace orders only (rule D12,
// docs/ORDER_TYPES_DESIGN.md §9.4), service and parcel orders too
// (docs/PARCEL_DESIGN.md §21.2): a parcel order the customer asked for is an
// order on the store's own page, so a platform coupon for parcel orders is
// not offered on it and naming it takes nothing off.
func TestPlatformCouponOffOwnSiteParcel(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Di")
	p := s.stored(t, c, 2000, 50000, 34)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	// 300.00 + 8 × 120.00 = 1,260.00 and 4 days over × 5.00 = 20.00
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 4320, L: 40, W: 30, H: 25}}}, s.staff)
	noErr(t, err)
	wantTotal(t, "quoted", o, 128000)
	cp := platformCoupon(t, s.branchID, c.id, "{parcel}")
	pv, err := a.PreviewParcelPay(ctx, placed.AccessToken, c.phone, []int64{cp})
	noErr(t, err)
	for _, x := range pv.Coupons {
		if x.ID == cp {
			t.Fatalf("a platform coupon offered on a parcel order of the store's own page: %+v", x)
		}
	}
	if pv.Totals.Total != 128000 || len(pv.Applied) != 0 {
		t.Fatalf("the preview %+v %+v", pv.Totals, pv.Applied)
	}
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{CouponIDs: []int64{cp}, Way: "transfer",
		ChannelID: gcash(t), Ref: "D12"})
	noErr(t, err)
	wantTotal(t, "paid", o, 128000)
	if o.Totals.PlatformSubsidy != 0 || len(o.Discounts) != 0 {
		t.Fatalf("paid with a platform discount: %+v %+v", o.Totals, o.Discounts)
	}
	if st, _ := couponStatus(t, cp); st != "available" && st != "unused" {
		t.Fatalf("the platform coupon is %s", st)
	}
	checked(t, "D12 parcel order of the store's own page", o.ID)
}

// The same for a service order: one booked on the store's own page is not
// offered a platform coupon for service orders at checkout; one booked on
// the marketplace is (the batch says service orders, K3).
func TestPlatformCouponOffOwnSiteService(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	pay := func(own bool, day int) {
		t.Helper()
		cust, phone := customer(t)
		cp := platformCoupon(t, s.branchID, cust, "{service}")
		out, err := a.Book(ctx, s.slug, phone, uniq("bk"), app.BookingInput{Start: s.at(day, 10, 0), CustomerName: "顾客", OwnSite: own,
			Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]}}})
		noErr(t, err)
		o := s.order(t, out.OrderID)
		var otype string
		noErr(t, a.DB.QueryRow(ctx, `SELECT order_type FROM orders WHERE id=$1`, o.ID).Scan(&otype))
		if own != (otype == "web") {
			t.Fatalf("booked on the own page %v: order type %s", own, otype)
		}
		noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
		o = s.order(t, o.ID)
		pv, err := a.PreviewServiceCheckout(ctx, o.ID, []int64{cp}, nil)
		noErr(t, err)
		offered := false
		for _, x := range pv.Coupons {
			offered = offered || x.ID == cp
		}
		before := o.Totals.Total
		if own && (offered || len(pv.Applied) != 0 || pv.Totals.Total != before) {
			t.Fatalf("own page: a platform coupon offered %v, applied %+v, %d of %d", offered, pv.Applied, pv.Totals.Total, before)
		}
		if !own && (!offered || len(pv.Applied) != 1 || pv.Applied[0].FundedBy != "platform" || pv.Totals.Total != before-5000) {
			t.Fatalf("marketplace: offered %v, applied %+v, %d of %d", offered, pv.Applied, pv.Totals.Total, before)
		}
		total := pv.Totals.Total
		noErr(t, a.PayService(ctx, o.ID, app.ServicePayInput{CouponIDs: []int64{cp}, CloseInput: app.CloseInput{
			ExpectedManifest: o.ManifestVersion, AmountReceived: total, PayType: "cash", ExpectedTotal: &total}}, s.staff0()))
		o = s.order(t, o.ID)
		if o.Totals.Total != total {
			t.Fatalf("paid %d, previewed %d", o.Totals.Total, total)
		}
		checked(t, "D12 service order", o.ID)
	}
	pay(true, 2)
	pay(false, 3)
}

// A coupon the store gives on its own is for every kind of order it sells
// (docs/PARCEL_DESIGN.md §21.3): the fan group's joining gift of a store
// that only sells services is for service orders; when the store sells
// goods as well, saving the gift again makes it for both; one off the
// delivery fee is never for service orders.
func TestGroupGiftFollowsWhatTheStoreSells(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	kinds := func(step string, want ...string) {
		t.Helper()
		var got []string
		noErr(t, a.DB.QueryRow(ctx, `SELECT order_kinds FROM coupon_batches WHERE branch_id=$1 AND join_gift AND status <> 'ended'`,
			s.branchID).Scan(&got))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: the gift is for %v, want %v", step, got, want)
		}
	}
	_, err := a.SaveModes(ctx, s.branchID, []string{"visit"}, s.staff)
	noErr(t, err)
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2000, ValidDays: 7}))
	kinds("services only", app.KindService)
	_, err = a.SaveModes(ctx, s.branchID, []string{"delivery", "pickup", "visit"}, s.staff)
	noErr(t, err)
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2000, ValidDays: 7}))
	kinds("goods and services", app.KindGoods, app.KindService)
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: app.CouponStoreDelivery, Value: 0, ValidDays: 7}))
	kinds("off the delivery fee", app.KindGoods)
}
