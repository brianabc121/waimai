package app_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// TestHQCoupons is LS-S2 of docs/PRICING_CHECK.md §4 with its chain coupon,
// on a real database (docs/CHAIN_DESIGN.md §10.2, rules LS3 and LS4): the
// head office's 满 300 减 40 for 马尼拉区, the head office paying, claimed at
// Makati and used at BGC with the head office's 满 500 减 60: 720.00 − 60.00 −
// 40.00 = 620.00, all 100.00 the head office's; not at Cebu ("only at
// 马尼拉区"), nor at a brand it is not for; the stores it was for kept when
// claimed; who pays kept on each coupon; the stores cannot change it.
func TestHQCoupons(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	bgc, cebu := c.branchID, c.b2
	makatiSlug := uniq("b")
	makati, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Makati", Slug: makatiSlug})
	noErr(t, err)
	sg, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Singapore", Slug: uniq("b"), Currency: "SGD"})
	noErr(t, err)
	var cebuSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, cebu).Scan(&cebuSlug))
	// no tax, service charge or packaging fee (LS-S2)
	for _, id := range []int64{bgc, cebu, makati} {
		_, err := a.SaveSettings(ctx, id, app.SettingsInput{Name: uniq("S"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	manilaName := uniq("马尼拉区")
	manila, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: manilaName, Branches: []int64{bgc, makati}})
	noErr(t, err)

	// the head office's goods: 小炒黄牛肉 400.00, 农家小炒肉 320.00, handed down to every store
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	good := func(code, name string, price int64) int64 {
		id, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Code: code, Name: name, Price: price,
			DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
		noErr(t, err)
		return id
	}
	beef, pork := good("A01", "小炒黄牛肉", 40000), good("A02", "农家小炒肉", 32000)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	cart := func(branchID int64) []app.QuoteLineInput {
		return []app.QuoteLineInput{{ItemID: hqCopy(t, branchID, beef).ID, Qty: 1}, {ItemID: hqCopy(t, branchID, pork).ID, Qty: 1}}
	}
	quote := func(slug, phone string, lines []app.QuoteLineInput, own bool) *app.Quote {
		t.Helper()
		q, err := a.CreateQuote(ctx, slug, app.QuoteInput{ServiceType: "pickup", Items: lines, OwnSite: own}, phone)
		noErr(t, err)
		return q
	}
	place := func(slug, phone string, q *app.Quote, own bool, step string) *app.Order {
		t.Helper()
		p, err := a.PlaceOrder(ctx, slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", OwnSite: own})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		if o.Totals.Total != q.Totals.Total {
			t.Fatalf("%s: placed %d, quoted %d", step, o.Totals.Total, q.Totals.Total)
		}
		checked(t, step, o.ID)
		return o
	}
	choice := func(q *app.Quote, id int64) *app.CouponChoice {
		for i := range q.CouponChoices {
			if q.CouponChoices[i].ID == id {
				return &q.CouponChoices[i]
			}
		}
		return nil
	}

	// the head office's 满 500 减 60 for every store, and BGC's own 满 500 减 50 (LS-S2)
	m60, err := a.HQSavePromotion(ctx, boss, c.boss, 0, app.HQPromotionInput{PromotionInput: app.PromotionInput{Name: "满500减60",
		Kind: "amount_off", Threshold: 50000, Value: 6000, AppliesDelivery: true, AppliesPickup: true},
		Stores: app.HQItemScope{All: true}, MainBrand: true, HQFunded: true})
	noErr(t, err)
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, m60, "active"))
	c.promo(t, app.PromotionInput{Name: "满500减50", Kind: "amount_off", Threshold: 50000, Value: 5000})

	// the chain coupon: 满 300 减 40 for 马尼拉区, the head office pays, 7 days, one each, 3 in all
	three := 3
	in := app.HQCouponInput{Name: "连锁满300减40", Kind: app.CouponStoreThreshold, Value: 4000, Threshold: 30000, ValidDays: 7,
		TotalQuota: &three, Stores: app.HQItemScope{Groups: []int64{manila}}, MainBrand: true, HQFunded: true}
	_, err = a.HQSaveCoupon(ctx, boss, c.boss, 0, app.HQCouponInput{Name: "x", Kind: app.CouponStoreThreshold, Value: 4000,
		Threshold: 30000, ValidDays: 7, Stores: app.HQItemScope{All: true}})
	wantCode(t, err, "VALIDATION") // no brand
	_, err = a.HQSaveCoupon(ctx, boss, c.boss, 0, app.HQCouponInput{Name: "x", Kind: app.CouponStoreThreshold, Value: 4000,
		Threshold: 30000, ValidDays: 7, Stores: app.HQItemScope{All: true}, MainBrand: true, OrderKinds: []string{app.KindParcel}})
	wantCode(t, err, "VALIDATION") // not for parcels
	batch, err := a.HQSaveCoupon(ctx, boss, c.boss, 0, in)
	noErr(t, err)

	// the stores see it and cannot change it; Cebu and Singapore do not have it
	if hq, err := a.StoreHQCoupons(ctx, bgc); err != nil || len(hq) != 1 || hq[0].ID != batch || !hq[0].HQFunded {
		t.Fatalf("BGC sees the head office's coupon: %+v %v", hq, err)
	}
	for _, id := range []int64{cebu, sg} {
		if hq, err := a.StoreHQCoupons(ctx, id); err != nil || len(hq) != 0 {
			t.Fatalf("store %d is not in 马尼拉区: %+v %v", id, hq, err)
		}
	}
	_, err = a.SaveStoreBatch(ctx, bgc, batch, app.CouponBatchInput{Name: "改", Kind: app.CouponStoreThreshold, Value: 9000,
		Threshold: 30000, ValidDays: 7}, c.staff)
	wantCode(t, err, "HQ_COUPON")
	wantCode(t, a.SetStoreBatchStatus(ctx, bgc, batch, "paused", c.staff), "HQ_COUPON")
	_, err = a.StoreBatchBrand(ctx, bgc, batch)
	wantCode(t, err, "HQ_COUPON")

	// on the store pages: Makati's offers it, with where it works; Cebu's does not
	cust, phone := customer(t)
	strip, err := a.StoreCoupons(ctx, makatiSlug, cust)
	noErr(t, err)
	var offered *app.ClaimableCoupon
	for i := range strip {
		if strip[i].ID == batch {
			offered = &strip[i]
		}
	}
	if offered == nil || offered.Chain == nil || offered.Chain.All || offered.Chain.Stores != 2 ||
		!slices.Equal(offered.Chain.Groups, []string{manilaName}) {
		t.Fatalf("Makati offers the chain coupon: %+v", offered)
	}
	if strip, err := a.StoreCoupons(ctx, cebuSlug, cust); err != nil || slices.ContainsFunc(strip, func(x app.ClaimableCoupon) bool { return x.ID == batch }) {
		t.Fatalf("Cebu does not offer it: %+v %v", strip, err)
	}
	_, err = a.ClaimCoupon(ctx, cebuSlug, batch, cust)
	wantCode(t, err, "NOT_FOUND")

	// claimed at Makati: given there, by Makati's clock, for BGC and Makati
	cp, err := a.ClaimCoupon(ctx, makatiSlug, batch, cust)
	noErr(t, err)
	if cp.Issuer != "hq" || cp.BranchID == nil || *cp.BranchID != makati || cp.Chain == nil || cp.Chain.Stores != 2 {
		t.Fatalf("the claimed coupon: %+v %+v", cp, cp.Chain)
	}
	_, err = a.ClaimCoupon(ctx, makatiSlug, batch, cust)
	wantCode(t, err, "COUPON_UNAVAILABLE") // one each, at any store

	// LS-S2 at BGC: 720.00; 60 > 50, the head office's promotion; the coupon
	// on 720.00 ≥ 300.00: 720.00 − 60.00 − 40.00 = 620.00
	q := quote(c.slug, phone, cart(bgc), false)
	if q.Totals.Subtotal != 72000 || q.Totals.PromotionDiscount != 6000 || q.Totals.Total != 62000 || len(q.Coupons) != 1 ||
		q.Coupons[0].ID != cp.ID || q.Coupons[0].Amount != 4000 || !q.Coupons[0].HQFunded {
		t.Fatalf("LS-S2 quote: %+v %+v", q.Totals, q.Coupons)
	}
	o := place(c.slug, phone, q, false, "LS-S2 placed, the chain coupon")
	// the store's discount 100.00 (D3), all of it the head office's (LS4);
	// shared over the lines (D9): 33.33 / 26.67 and 22.22 / 17.78
	if o.Totals.MerchantDiscount != 10000 {
		t.Fatalf("store's discount %d, hand-worked 10000", o.Totals.MerchantDiscount)
	}
	beefLine, porkLine := itemByName(o, "小炒黄牛肉").ID, itemByName(o, "农家小炒肉").ID
	key := func(id int64) string { return strconv.FormatInt(id, 10) }
	rows := discountRows(t, o.ID)
	if len(rows) != 2 || rows[0].Kind != "promotion" || rows[0].Amount != 6000 || !rows[0].HQFunded ||
		rows[0].PerLine[key(beefLine)] != 3333 || rows[0].PerLine[key(porkLine)] != 2667 ||
		rows[1].Kind != app.CouponStoreThreshold || rows[1].Amount != 4000 || !rows[1].HQFunded ||
		rows[1].PerLine[key(beefLine)] != 2222 || rows[1].PerLine[key(porkLine)] != 1778 {
		t.Fatalf("LS-S2 rows: %+v", rows)
	}
	o = pickupDone(t, o)
	checked(t, "LS-S2 picked up", o.ID)
	b, err := a.BranchByID(ctx, bgc)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format(time.DateOnly)
	r, err := a.Reconciliation(ctx, bgc, nil, today, today)
	noErr(t, err)
	if r.Discounts.Total != 10000 || r.Discounts.HQ != 10000 {
		t.Fatalf("LS4 reconciliation: %+v", r.Discounts)
	}
	fin, err := a.HQFinanceOf(ctx, boss, 0, []int64{bgc}, today, today)
	noErr(t, err)
	if len(fin.Stores) != 1 || fin.Stores[0].Recon.Discounts != 10000 || fin.Stores[0].Recon.HQDiscounts != 10000 {
		t.Fatalf("LS4 head office: %+v", fin.Stores)
	}

	// another customer's coupon at Cebu: shown, not usable, "only at 马尼拉区";
	// 720.00 − 60.00 = 660.00
	cust2, phone2 := customer(t)
	cp2, err := a.ClaimCoupon(ctx, makatiSlug, batch, cust2)
	noErr(t, err)
	q = quote(cebuSlug, phone2, cart(cebu), false)
	if ch := choice(q, cp2.ID); ch == nil || ch.Usable || ch.Reason != "not_here" || ch.Chain == nil ||
		!slices.Equal(ch.Chain.Groups, []string{manilaName}) || q.Totals.Total != 66000 || len(q.Coupons) != 0 {
		t.Fatalf("Cebu: %+v %+v", ch, q.Totals)
	}
	// nor at a brand it is not for: BGC's own second brand
	other, err := a.CreateBrand(ctx, bgc, c.staff, app.BrandInput{Name: "夜宵", Code: brandCode("YX"), Delivery: true, MallVisible: true})
	noErr(t, err)
	q = quote(other.Slug, phone2, cart(bgc), false)
	if ch := choice(q, cp2.ID); ch == nil || ch.Usable || ch.Reason != "not_here" {
		t.Fatalf("another brand: %+v", ch)
	}
	// on BGC's own page it works (the store's merchant's coupon, not the platform's)
	q = quote(c.slug, phone2, cart(bgc), true)
	if q.Totals.Total != 62000 || len(q.Coupons) != 1 || q.Coupons[0].ID != cp2.ID {
		t.Fatalf("BGC's own page: %+v %+v", q.Totals, q.Coupons)
	}

	// the stores it is for are kept when claimed: Cebu joins 马尼拉区, the
	// coupon claimed before still does not work there; one claimed now does
	_, err = a.SaveStoreGroup(ctx, boss, manila, app.StoreGroupInput{Name: manilaName, Branches: []int64{bgc, makati, cebu}})
	noErr(t, err)
	if ch := choice(quote(cebuSlug, phone2, cart(cebu), false), cp2.ID); ch == nil || ch.Reason != "not_here" {
		t.Fatalf("kept as claimed: %+v", ch)
	}
	// who pays is kept on each coupon: the head office lets the stores pay
	// from now; the coupons claimed before stay the head office's
	in.HQFunded = false
	_, err = a.HQSaveCoupon(ctx, boss, c.boss, batch, in)
	noErr(t, err)
	cust3, phone3 := customer(t)
	cp3, err := a.ClaimCoupon(ctx, cebuSlug, batch, cust3)
	noErr(t, err)
	if cp3.Chain == nil || cp3.Chain.Stores != 3 {
		t.Fatalf("claimed now, three stores: %+v", cp3.Chain)
	}
	oc := place(cebuSlug, phone3, quote(cebuSlug, phone3, cart(cebu), false), false, "Cebu, the store pays")
	if rows := discountRows(t, oc.ID); len(rows) != 2 || rows[1].Amount != 4000 || rows[1].HQFunded || !rows[0].HQFunded {
		t.Fatalf("the store pays for this one: %+v", rows)
	}
	od := place(makatiSlug, phone2, quote(makatiSlug, phone2, cart(makati), false), false, "Makati, the coupon claimed before")
	if rows := discountRows(t, od.ID); len(rows) != 2 || rows[1].Amount != 4000 || !rows[1].HQFunded {
		t.Fatalf("the head office still pays: %+v", rows)
	}
	// the quota over every store: 3 given, none left
	cust4, _ := customer(t)
	_, err = a.ClaimCoupon(ctx, c.slug, batch, cust4)
	wantCode(t, err, "COUPON_UNAVAILABLE")
	// a rejected order gives its coupon back
	_, err = a.Reject(ctx, od.ID, 0, "test", c.staff)
	noErr(t, err)
	checked(t, "Makati rejected", od.ID)
	if q := quote(makatiSlug, phone2, cart(makati), false); len(q.Coupons) != 1 || q.Coupons[0].ID != cp2.ID {
		t.Fatalf("given back: %+v", q.Coupons)
	}

	// the head office's page: by store, claimed and used
	view, err := a.HQCouponsOf(ctx, c.scope(t, c.login(t, c.ownerName)))
	noErr(t, err)
	if len(view.Coupons) != 1 || view.Coupons[0].Stats.Issued != 3 || view.Coupons[0].Stats.Used != 2 ||
		view.Coupons[0].Stats.Spent != 8000 || view.Coupons[0].Stores.All || !slices.Equal(view.Coupons[0].Stores.Groups, []int64{manila}) {
		t.Fatalf("the head office's coupons: %+v", view.Coupons)
	}
	by := map[int64]app.HQCouponStore{}
	for _, x := range view.Coupons[0].ByStore {
		by[x.BranchID] = x
	}
	if by[makati].Claimed != 2 || by[makati].Used != 0 || by[cebu].Claimed != 1 || by[cebu].Used != 1 || by[cebu].Spent != 4000 ||
		by[bgc].Claimed != 0 || by[bgc].Used != 1 || by[bgc].Spent != 4000 {
		t.Fatalf("store by store: %+v", view.Coupons[0].ByStore)
	}

	// paused: nothing to claim, the coupons held still work; ended: final
	more := 5
	in.TotalQuota = &more
	_, err = a.HQSaveCoupon(ctx, boss, c.boss, batch, in)
	noErr(t, err)
	noErr(t, a.HQSetCouponStatus(ctx, boss, c.boss, batch, "paused"))
	if strip, err := a.StoreCoupons(ctx, c.slug, cust4); err != nil || slices.ContainsFunc(strip, func(x app.ClaimableCoupon) bool { return x.ID == batch }) {
		t.Fatalf("paused, not offered: %+v %v", strip, err)
	}
	_, err = a.ClaimCoupon(ctx, c.slug, batch, cust4)
	wantCode(t, err, "COUPON_UNAVAILABLE")
	if q := quote(makatiSlug, phone2, cart(makati), false); len(q.Coupons) != 1 {
		t.Fatalf("held, still usable: %+v", q.Coupons)
	}
	noErr(t, a.HQSetCouponStatus(ctx, boss, c.boss, batch, "ended"))
	wantCode(t, a.HQSetCouponStatus(ctx, boss, c.boss, batch, "active"), "INVALID_STATE")
	_, err = a.HQSaveCoupon(ctx, boss, c.boss, batch, in)
	wantCode(t, err, "INVALID_STATE")
	if hq, err := a.StoreHQCoupons(ctx, bgc); err != nil || len(hq) != 0 {
		t.Fatalf("ended, off the store's page: %+v %v", hq, err)
	}

	// the area manager has no coupons (no hq.promos by default)
	_, err = a.HQSaveCoupon(ctx, &app.HQScope{MerchantID: c.mid, Role: app.HQArea, Branches: []int64{bgc}}, c.boss, 0, in)
	wantCode(t, err, "FORBIDDEN")
}
