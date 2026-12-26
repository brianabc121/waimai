package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 关注礼 (docs/FOLLOW_DESIGN.md GS77, GS79, §23.7; docs/PRICING_CHECK.md §3
// row 175, sample S82): the store's coupon for whoever follows it for the
// first time is a store coupon like any other. Who gets one and when is
// here; the money is the same engine's, cent for cent.

// followGiftCount is how many gifts of the store's brands the customer holds.
func followGiftCount(t *testing.T, s *store, customerID int64) (n int) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_coupons c JOIN coupon_batches b ON b.id = c.batch_id
		WHERE c.customer_id=$1 AND b.branch_id=$2 AND b.source='follow'`, customerID, s.branchID).Scan(&n))
	return
}

// placeGroupCart places the samples' cart (chicken 169.00 × 2 and a water)
// for delivery with these coupons, and answers the order with its token.
func (s *store) placeGroupCart(t *testing.T, phone string, coupons ...int64) (*app.Order, string) {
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
	return o, p.AccessToken
}

// S82: the gift to a new follower, a 25.00 coupon with no minimum, alone on
// chicken 169.00 × 2 and a water: 483.57. Cancelled, the coupon is the
// customer's again and comes to the same money on the same cart; the same
// coupon claimed on the store's page by someone else comes to the same too.
func TestPricingSampleS82_FollowGift(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	noErr(t, a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2500, ValidDays: 7}, s.staff))
	ann, phone := customer(t)
	st, err := a.FollowStore(ctx, ann, s.slug, "store", true)
	noErr(t, err)
	if !st.Followed || st.Gift == nil || st.Gift.Kind != app.CouponStoreFree || st.Gift.Value != 2500 || st.Gift.Threshold != 0 || st.Gift.Status != "unused" {
		t.Fatalf("the follow and its gift: %+v %+v", st, st.Gift)
	}
	gift := st.Gift.CouponID

	// by hand (PRICING_CHECK.md §4, S82): 25.00 on 338.00 / 30.00 → 22.96 / 2.04; net 343.00;
	// service 17.15 (15.75 / 1.40); tax 370.15 × 12% = 44.42 (39.70 / 3.52 / 1.20 the packaging);
	// 368.00 + 10.00 + 69.00 + 17.15 − 25.00 + 44.42 = 483.57
	s82 := func(what string, o *app.Order, coupon int64) {
		t.Helper()
		tt := o.Totals
		if tt.Subtotal != 36800 || tt.Discount != 2500 || tt.ServiceCharge != 1715 || tt.TaxAmount != 4442 || tt.Total != 48357 {
			t.Fatalf("%s: totals %+v", what, tt)
		}
		if d, sv, tx := shares(o); d != [2]int64{2296, 204} || sv != [2]int64{1575, 140} || tx != [2]int64{3970, 352} {
			t.Fatalf("%s: shares %v %v %v", what, d, sv, tx)
		}
		if len(o.Discounts) != 1 || o.Discounts[0].Kind != app.CouponStoreFree || o.Discounts[0].Amount != 2500 || o.Discounts[0].FundedBy != "store" ||
			o.Discounts[0].CouponID == nil || *o.Discounts[0].CouponID != coupon {
			t.Fatalf("%s: discounts %+v", what, o.Discounts)
		}
	}
	o, token := s.placeGroupCart(t, phone, gift)
	s82("S82", o, gift)
	checked(t, "S82 关注礼无门槛券 25 下单", o.ID)
	if status, on := couponStatus(t, gift); status != "used" || on == nil || *on != o.ID {
		t.Fatalf("the gift after the order: %s %v", status, on)
	}

	// cancelled before the store took it: the gift is Ann's again
	_, err = a.CustomerCancel(ctx, token)
	noErr(t, err)
	checked(t, "S82 取消，关注礼退回", o.ID)
	if status, on := couponStatus(t, gift); status != "unused" || on != nil {
		t.Fatalf("the gift of a cancelled order: %s %v", status, on)
	}
	// letting the store go keeps the coupon, and following it again gives nothing more
	st, err = a.FollowStore(ctx, ann, s.slug, "", false)
	noErr(t, err)
	if st.Followed || st.Gift != nil {
		t.Fatalf("let go: %+v", st)
	}
	st, err = a.FollowStore(ctx, ann, s.slug, "store", true)
	noErr(t, err)
	if !st.Followed || st.Gift != nil || followGiftCount(t, s, ann) != 1 {
		t.Fatalf("followed again: %+v, %d gifts", st, followGiftCount(t, s, ann))
	}

	// the same coupon on the same cart again: the same money
	o2, _ := s.placeGroupCart(t, phone, gift)
	s82("S82 again", o2, gift)
	checked(t, "S82 退回的关注礼再下单", o2.ID)

	// the same coupon claimed on the store's page by someone else, the same cart: the same money
	page, err := a.SaveStoreBatch(ctx, s.branchID, 0, app.CouponBatchInput{Name: "减25", Kind: app.CouponStoreFree, Value: 2500, ValidDays: 7}, s.staff)
	noErr(t, err)
	bob, bobPhone := customer(t)
	fromPage, err := a.ClaimCoupon(ctx, s.slug, page, bob)
	noErr(t, err)
	o3, _ := s.placeGroupCart(t, bobPhone, fromPage.ID)
	s82("the page's coupon", o3, fromPage.ID)
	sameMoney(t, o2, o3)
	checked(t, "S82 店铺页领的同样的券", o3.ID)

	// delivered: the gift is used for good, and the store reads how its gift went
	o2 = deliver(t, s, o2)
	s82("S82 delivered", o2, gift)
	if status, on := couponStatus(t, gift); status != "used" || on == nil || *on != o2.ID {
		t.Fatalf("the gift of the order delivered: %s %v", status, on)
	}
	g, err := a.FollowGiftOf(ctx, s.branchID, 0)
	noErr(t, err)
	if !g.On || g.Given != 1 || g.Today != 1 || g.Used != 1 || g.Spent != 2500 {
		t.Fatalf("how the gift went: %+v", g)
	}
}

// Who gets the gift (GS77): a new follower, once a lifetime a brand, while
// it is on and there are some left today and in all. A follow is a follow
// with or without it.
func TestFollowGiftWhoGetsOne(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	followRules(t, `{"again": 20}`)
	followStore := func(c int64, on bool) *app.FollowState {
		t.Helper()
		st, err := a.FollowStore(ctx, c, s.slug, "store", on)
		noErr(t, err)
		if st.Followed != on {
			t.Fatalf("followed %v, asked %v", st.Followed, on)
		}
		return st
	}
	offer := func(c int64) *app.GiftOffer {
		t.Helper()
		g, err := a.FollowGiftOffer(ctx, s.slug, c)
		noErr(t, err)
		return g
	}

	// never set: the recommended one, off; nobody is promised or given anything
	g, err := a.FollowGiftOf(ctx, s.branchID, 0)
	noErr(t, err)
	if g.On || g.Kind != app.CouponStoreFree || g.Value != 1000 || g.ValidDays != 7 || g.Day == nil || *g.Day != 50 || g.Total != nil || !g.Sells || g.Currency != "PHP" {
		t.Fatalf("a gift never set: %+v", g)
	}
	early, _ := customer(t)
	if st := followStore(early, true); st.Gift != nil || offer(0) != nil {
		t.Fatalf("no gift is set: %+v", st.Gift)
	}

	// what may be set
	zero, big, two, three := 0, 10001, 2, 3
	for what, in := range map[string]app.FollowGiftIn{
		"nothing off":                  {On: true, Kind: app.CouponStoreFree, Value: 0, ValidDays: 7},
		"a minimum under the coupon":   {On: true, Kind: app.CouponStoreThreshold, Value: 3000, Threshold: 2000, ValidDays: 7},
		"a kind that is not a store's": {On: true, Kind: app.CouponPlatformFree, Value: 1000, ValidDays: 7},
		"no days":                      {On: true, Kind: app.CouponStoreFree, Value: 1000},
		"none a day":                   {On: true, Kind: app.CouponStoreFree, Value: 1000, ValidDays: 7, Day: &zero},
		"too many a day":               {On: true, Kind: app.CouponStoreFree, Value: 1000, ValidDays: 7, Day: &big},
		"none in all":                  {On: true, Kind: app.CouponStoreFree, Value: 1000, ValidDays: 7, Total: &zero},
	} {
		if err := a.SaveFollowGift(ctx, s.branchID, in, s.staff); err == nil {
			t.Fatalf("%s was saved", what)
		} else {
			wantCode(t, err, "VALIDATION")
		}
	}
	// off with nothing set: nothing is made
	noErr(t, a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{}, s.staff))
	var batches int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM coupon_batches WHERE branch_id=$1 AND source='follow'`, s.branchID).Scan(&batches))
	if batches != 0 {
		t.Fatalf("%d batches for a gift that is off", batches)
	}

	// 满 300 减 30, two a day, three in all
	noErr(t, a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{On: true, Kind: app.CouponStoreThreshold, Value: 3000, Threshold: 30000, ValidDays: 14,
		Day: &two, Total: &three}, s.staff))
	g, err = a.FollowGiftOf(ctx, s.branchID, 0)
	noErr(t, err)
	if !g.On || g.Kind != app.CouponStoreThreshold || g.Value != 3000 || g.Threshold != 30000 || g.ValidDays != 14 || *g.Day != 2 || *g.Total != 3 || g.Given != 0 {
		t.Fatalf("the gift as set: %+v", g)
	}
	// it is one of the store's coupons, listed with them
	list, err := a.ListStoreBatches(ctx, s.branchID)
	noErr(t, err)
	var batch int64
	for _, b := range list {
		if b.Source == "follow" {
			batch = b.ID
		}
	}
	if batch == 0 {
		t.Fatalf("the gift is not among the store's coupons: %s", toJSON(t, list))
	}
	// promised to whoever does not follow yet; who followed before it was set is not promised one
	if o := offer(0); o == nil || o.Kind != app.CouponStoreThreshold || o.Value != 3000 || o.Threshold != 30000 || o.ValidDays != 14 || o.Currency != "PHP" {
		t.Fatalf("the offer to anyone: %+v", o)
	}
	if offer(early) != nil {
		t.Fatal("a follower is promised the gift for following")
	}

	ann, _ := customer(t)
	bob, _ := customer(t)
	cat, _ := customer(t)
	dan, _ := customer(t)
	eve, _ := customer(t)
	if offer(ann) == nil {
		t.Fatal("ann is promised nothing")
	}
	st := followStore(ann, true)
	if st.Gift == nil || st.Gift.Value != 3000 || st.Gift.Threshold != 30000 || st.Gift.Currency != "PHP" || st.Followers != 2 {
		t.Fatalf("ann's gift: %+v %+v", st, st.Gift)
	}
	// the coupon lasts to the end of the store's 14th day from now and is the brand's
	var days float64
	var source string
	var ofBrand bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT extract(epoch FROM c.expires_at - now()) / 86400, c.source,
			b.brand_id = (SELECT id FROM brands WHERE branch_id=$2 AND is_main)
		FROM customer_coupons c JOIN coupon_batches b ON b.id = c.batch_id WHERE c.id=$1`, st.Gift.CouponID, s.branchID).Scan(&days, &source, &ofBrand))
	if days < 13 || days > 15 || source != "follow" || !ofBrand {
		t.Fatalf("the coupon: %.1f days, source %s, of the brand %v", days, source, ofBrand)
	}
	if offer(ann) != nil {
		t.Fatal("ann is promised a second gift")
	}
	// pressed again while following: nothing changes
	if st := followStore(ann, true); st.Gift != nil || followGiftCount(t, s, ann) != 1 {
		t.Fatalf("pressed twice: %+v", st.Gift)
	}
	// let go and followed again: once a lifetime
	followStore(ann, false)
	if offer(ann) != nil {
		t.Fatal("ann let go and is promised the gift again")
	}
	if st := followStore(ann, true); st.Gift != nil || followGiftCount(t, s, ann) != 1 {
		t.Fatalf("followed again: %+v", st.Gift)
	}

	// the second of today; the third follower follows without one
	if st := followStore(bob, true); st.Gift == nil {
		t.Fatal("bob got nothing")
	}
	if offer(cat) != nil || offer(0) != nil {
		t.Fatal("today's gifts are gone and one is promised")
	}
	if st := followStore(cat, true); st.Gift != nil || followGiftCount(t, s, cat) != 0 {
		t.Fatalf("a third gift today: %+v", st.Gift)
	}
	g, err = a.FollowGiftOf(ctx, s.branchID, 0)
	noErr(t, err)
	if g.Given != 2 || g.Today != 2 || g.Used != 0 || g.Spent != 0 {
		t.Fatalf("after two: %+v", g)
	}
	// a day later: the last one in all
	_, err = a.DB.Exec(ctx, `UPDATE follow_gift_claims SET at = at - interval '2 days' WHERE batch_id=$1`, batch)
	noErr(t, err)
	if offer(dan) == nil {
		t.Fatal("a new day and nothing is promised")
	}
	// cat follows already: no gift comes later for a follow of before
	if offer(cat) != nil {
		t.Fatal("cat follows and is promised the gift")
	}
	if st := followStore(dan, true); st.Gift == nil {
		t.Fatal("dan got nothing")
	}
	if offer(eve) != nil {
		t.Fatal("none are left and one is promised")
	}
	if st := followStore(eve, true); st.Gift != nil {
		t.Fatalf("a fourth gift of three: %+v", st.Gift)
	}
	// fewer in all than were given cannot be set
	err = a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{On: true, Kind: app.CouponStoreFree, Value: 1000, ValidDays: 7, Total: &two}, s.staff)
	wantCode(t, err, "VALIDATION")

	// off: nobody new gets one, and what was given stays usable
	noErr(t, a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{}, s.staff))
	fay, _ := customer(t)
	if st := followStore(fay, true); st.Gift != nil || offer(0) != nil {
		t.Fatalf("the gift is off: %+v", st.Gift)
	}
	if status, _ := couponStatus(t, st.Gift.CouponID); status != "unused" {
		t.Fatalf("ann's coupon after the gift was switched off: %s", status)
	}
	// on again with more to give: the same batch, with what it gave; who had one gets no other
	noErr(t, a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{On: true, Kind: app.CouponStoreFree, Value: 1500, ValidDays: 7}, s.staff))
	g, err = a.FollowGiftOf(ctx, s.branchID, 0)
	noErr(t, err)
	if !g.On || g.Given != 3 || g.Total != nil || g.Day != nil || g.Value != 1500 {
		t.Fatalf("on again: %+v", g)
	}
	gil, _ := customer(t)
	if st := followStore(gil, true); st.Gift == nil || st.Gift.Value != 1500 || st.Gift.Kind != app.CouponStoreFree {
		t.Fatalf("gil's gift: %+v", st.Gift)
	}
	// the coupons given before keep their own amounts
	var value, threshold int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT value, threshold FROM customer_coupons WHERE id=$1`, st.Gift.CouponID).Scan(&value, &threshold))
	if value != 3000 || threshold != 30000 {
		t.Fatalf("ann's coupon became %d over %d", value, threshold)
	}

	// ended among the store's coupons: the setting starts over, and a new gift is still once a lifetime
	noErr(t, a.SetStoreBatchStatus(ctx, s.branchID, batch, "ended", s.staff))
	g, err = a.FollowGiftOf(ctx, s.branchID, 0)
	noErr(t, err)
	if g.On || g.Given != 0 || g.Value != 1000 {
		t.Fatalf("after the gift was ended: %+v", g)
	}
	noErr(t, a.SaveFollowGift(ctx, s.branchID, app.FollowGiftIn{On: true, Kind: app.CouponStoreFree, Value: 2000, ValidDays: 7}, s.staff))
	followStore(bob, false)
	if st := followStore(bob, true); st.Gift != nil || followGiftCount(t, s, bob) != 1 {
		t.Fatalf("bob got the new gift too: %+v", st.Gift)
	}
	// fay followed while it was off and never had one: letting go and following again is a new follow
	followStore(fay, false)
	if st := followStore(fay, true); st.Gift == nil || st.Gift.Value != 2000 {
		t.Fatalf("fay's gift: %+v", st.Gift)
	}

	// a store that takes no orders has no use for a coupon
	hire := newStore(t, false)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = '{hire}' WHERE id=$1`, hire.branchID)
	noErr(t, err)
	g, err = a.FollowGiftOf(ctx, hire.branchID, 0)
	noErr(t, err)
	if g.Sells {
		t.Fatalf("a store that only hires: %+v", g)
	}
	wantCode(t, a.SaveFollowGift(ctx, hire.branchID, app.FollowGiftIn{On: true, Kind: app.CouponStoreFree, Value: 1000, ValidDays: 7}, hire.staff), "INVALID_STATE")
}

// An outlet of a head office brand is the same brand at every outlet: the
// gift of one outlet, then no gift at another (GS77, GS78).
func TestFollowGiftOfAChain(t *testing.T) {
	ctx, a := context.Background(), testApp
	followRules(t, `{"again": 20}`)
	c := newChain(t)
	tID, sID := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	_, err := a.SaveSettings(ctx, sID, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	var mainT int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, tID).Scan(&mainT))
	chainID, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("G"),
		FromBrandID: mainT})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, chainID, app.OutletInput{BranchID: sID, How: "main", Name: "一品湘", Delivery: true, DineIn: true})
	noErr(t, err)
	var tSlug, sSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, tID).Scan(&tSlug))
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, sID).Scan(&sSlug))
	for _, bid := range []int64{tID, sID} {
		noErr(t, a.SaveFollowGift(ctx, bid, app.FollowGiftIn{On: true, Kind: app.CouponStoreFree, Value: 1000, ValidDays: 7}, c.staff))
	}

	ann, _ := customer(t)
	st, err := a.FollowStore(ctx, ann, sSlug, "store", true)
	noErr(t, err)
	if st.Gift == nil {
		t.Fatal("no gift at the outlet followed")
	}
	// the brand is followed: the other outlet promises nothing and gives nothing
	if g, err := a.FollowGiftOffer(ctx, tSlug, ann); err != nil || g != nil {
		t.Fatalf("the other outlet promises %+v (%v)", g, err)
	}
	st, err = a.FollowStore(ctx, ann, tSlug, "store", true)
	noErr(t, err)
	if st.Gift != nil {
		t.Fatalf("a gift for a brand followed already: %+v", st.Gift)
	}
	// let go, then followed at the other outlet: the same brand, once a lifetime
	_, err = a.FollowStore(ctx, ann, tSlug, "", false)
	noErr(t, err)
	if g, err := a.FollowGiftOffer(ctx, tSlug, ann); err != nil || g != nil {
		t.Fatalf("the other outlet promises %+v after the brand's gift (%v)", g, err)
	}
	st, err = a.FollowStore(ctx, ann, tSlug, "store", true)
	noErr(t, err)
	var gifts int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM follow_gift_claims WHERE customer_id=$1`, ann).Scan(&gifts))
	if !st.Followed || st.Gift != nil || gifts != 1 {
		t.Fatalf("the brand's gift twice: %+v, %d", st.Gift, gifts)
	}
	// someone new at the other outlet gets that outlet's
	bob, _ := customer(t)
	if g, err := a.FollowGiftOffer(ctx, tSlug, bob); err != nil || g == nil {
		t.Fatalf("someone new is promised %+v (%v)", g, err)
	}
	st, err = a.FollowStore(ctx, bob, tSlug, "store", true)
	noErr(t, err)
	if st.Gift == nil {
		t.Fatal("no gift at the other outlet for someone new")
	}
}
