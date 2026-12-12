package app_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// hqPromoCopy is a store's copy of a head office promotion, as the store's
// promotions page lists it.
func hqPromoCopy(t *testing.T, branchID, hqID int64) *app.Promotion {
	t.Helper()
	ps, err := testApp.ListPromotions(context.Background(), branchID)
	noErr(t, err)
	for i := range ps {
		if ps[i].HQPromotionID != nil && *ps[i].HQPromotionID == hqID {
			return &ps[i]
		}
	}
	return nil
}

// discountRow is one of an order's discount rows, as stored.
type discountRow struct {
	Kind     string
	Amount   int64
	HQFunded bool
	PromoID  *int64
	PerLine  map[string]int64
}

func discountRows(t *testing.T, orderID int64) []discountRow {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind, amount, hq_funded, promotion_id, per_line
		FROM order_discounts WHERE order_id=$1 ORDER BY id`, orderID)
	noErr(t, err)
	defer rows.Close()
	var out []discountRow
	for rows.Next() {
		var d discountRow
		var raw []byte
		noErr(t, rows.Scan(&d.Kind, &d.Amount, &d.HQFunded, &d.PromoID, &raw))
		noErr(t, json.Unmarshal(raw, &d.PerLine))
		out = append(out, d)
	}
	noErr(t, rows.Err())
	return out
}

// TestHQPromotions is LS-S2 of docs/PRICING_CHECK.md §4 on a real database
// (docs/CHAIN_DESIGN.md §10.1, rules LS2 and LS4): the head office's
// 满 500 减 60 (the head office pays) and BGC's own 满 500 减 50 are chosen
// from together, and the head office's wins; a 满 300 减 40 coupon comes off
// after it: 720.00 − 60.00 − 40.00 = 620.00, of which the head office pays
// 60.00. Then the copies following the head office (its stores, its
// status, who pays), the quota and the limit per customer over all the
// stores, an item promotion on head office goods, the stores kept to the
// head office's promotions, and every order checked.
func TestHQPromotions(t *testing.T) {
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
	manila, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("马尼拉区"), Branches: []int64{bgc, makati}})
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
	at := func(branchID, hqItem int64) int64 {
		t.Helper()
		x := hqCopy(t, branchID, hqItem)
		if x == nil {
			t.Fatalf("store %d has no copy of %d", branchID, hqItem)
		}
		return x.ID
	}
	cart := func(branchID int64, porks int) []app.QuoteLineInput {
		lines := []app.QuoteLineInput{{ItemID: at(branchID, beef), Qty: 1}}
		if porks > 0 {
			lines = append(lines, app.QuoteLineInput{ItemID: at(branchID, pork), Qty: porks})
		}
		return lines
	}
	quote := func(slug, phone string, lines []app.QuoteLineInput, coupons *[]int64) *app.Quote {
		t.Helper()
		q, err := a.CreateQuote(ctx, slug, app.QuoteInput{ServiceType: "pickup", Items: lines, CouponIDs: coupons}, phone)
		noErr(t, err)
		return q
	}
	place := func(slug, phone string, q *app.Quote, step string) *app.Order {
		t.Helper()
		p, err := a.PlaceOrder(ctx, slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		if o.Totals.Total != q.Totals.Total {
			t.Fatalf("%s: placed %d, quoted %d", step, o.Totals.Total, q.Totals.Total)
		}
		checked(t, step, o.ID)
		return o
	}

	// the head office's 满 500 减 60, every store, the head office pays
	m60in := app.HQPromotionInput{PromotionInput: app.PromotionInput{Name: "满500减60", Kind: "amount_off", Threshold: 50000,
		Value: 6000, AppliesDelivery: true, AppliesPickup: true}, Stores: app.HQItemScope{All: true}, MainBrand: true, HQFunded: true}
	m60, err := a.HQSavePromotion(ctx, boss, c.boss, 0, m60in)
	noErr(t, err)
	if hqPromoCopy(t, bgc, m60) != nil {
		t.Fatal("a draft reaches no store")
	}
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, m60, "active"))
	for _, id := range []int64{bgc, cebu, makati} {
		if p := hqPromoCopy(t, id, m60); p == nil || p.Status != "active" || !p.HQFunded || p.Threshold != 50000 || p.Value != 6000 {
			t.Fatalf("store %d's copy: %+v", id, p)
		}
	}
	if hqPromoCopy(t, sg, m60) != nil {
		t.Fatal("not into another currency")
	}
	bgcM60 := hqPromoCopy(t, bgc, m60)
	// the store cannot change it
	_, err = a.SavePromotion(ctx, bgc, bgcM60.ID, app.PromotionInput{Name: "x", Kind: "amount_off", Threshold: 50000, Value: 9000,
		AppliesPickup: true}, c.staff)
	wantCode(t, err, "HQ_PROMO")
	wantCode(t, a.SetPromotionStatus(ctx, bgc, bgcM60.ID, "paused", c.staff), "HQ_PROMO")

	// BGC's own 满 500 减 50; a customer's 满 300 减 40 coupon
	own50 := c.promo(t, app.PromotionInput{Name: "满500减50", Kind: "amount_off", Threshold: 50000, Value: 5000})
	cust, phone := customer(t)
	coupon := c.give(t, cust, app.CouponStoreThreshold, 4000, 30000, 7)

	// LS-S2: 400.00 + 320.00 = 720.00; 60 > 50, the head office's; the
	// coupon on 720.00 ≥ 300.00: 720.00 − 60.00 − 40.00 = 620.00
	q := quote(c.slug, phone, cart(bgc, 1), &[]int64{coupon})
	if q.Totals.Subtotal != 72000 || q.Totals.PromotionID != bgcM60.ID || q.Totals.PromotionDiscount != 6000 || q.Totals.Total != 62000 ||
		len(q.Coupons) != 1 || q.Coupons[0].Amount != 4000 {
		t.Fatalf("LS-S2 quote: %+v %+v", q.Totals, q.Coupons)
	}
	o := place(c.slug, phone, q, "LS-S2 placed")
	// the store's discount 100.00 (D3), of which the head office pays 60.00
	// (LS4); shared over the lines (D9): 33.33 / 26.67 and 22.22 / 17.78
	if o.Totals.MerchantDiscount != 10000 {
		t.Fatalf("store's discount %d, hand-worked 10000", o.Totals.MerchantDiscount)
	}
	beefLine, porkLine := itemByName(o, "小炒黄牛肉").ID, itemByName(o, "农家小炒肉").ID
	key := func(id int64) string { return strconv.FormatInt(id, 10) }
	rows := discountRows(t, o.ID)
	if len(rows) != 2 || rows[0].Kind != "promotion" || rows[0].Amount != 6000 || !rows[0].HQFunded || *rows[0].PromoID != bgcM60.ID ||
		rows[0].PerLine[key(beefLine)] != 3333 || rows[0].PerLine[key(porkLine)] != 2667 ||
		rows[1].Kind != app.CouponStoreThreshold || rows[1].Amount != 4000 || rows[1].HQFunded ||
		rows[1].PerLine[key(beefLine)] != 2222 || rows[1].PerLine[key(porkLine)] != 1778 {
		t.Fatalf("LS-S2 rows: %+v", rows)
	}
	o = pickupDone(t, o)
	checked(t, "LS-S2 picked up", o.ID)
	// the reconciliation: 100.00 given, 60.00 of it by the head office
	b, err := a.BranchByID(ctx, bgc)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format(time.DateOnly)
	r, err := a.Reconciliation(ctx, bgc, nil, today, today)
	noErr(t, err)
	if r.Discounts.Total != 10000 || r.Discounts.HQ != 6000 {
		t.Fatalf("LS4 reconciliation: %+v", r.Discounts)
	}
	fin, err := a.HQFinanceOf(ctx, boss, 0, []int64{bgc}, today, today)
	noErr(t, err)
	if len(fin.Stores) != 1 || fin.Stores[0].Recon.Discounts != 10000 || fin.Stores[0].Recon.HQDiscounts != 6000 {
		t.Fatalf("LS4 head office: %+v", fin.Stores)
	}

	// the stores it is for: 马尼拉区 only; Cebu's copy ends, and 720.00 there
	// is 720.00 (Cebu has no offer of its own)
	m60in.Stores = app.HQItemScope{Groups: []int64{manila}}
	_, err = a.HQSavePromotion(ctx, boss, c.boss, m60, m60in)
	noErr(t, err)
	if p := hqPromoCopy(t, cebu, m60); p == nil || p.Status != "ended" {
		t.Fatalf("Cebu's copy ends: %+v", p)
	}
	if q := quote(cebuSlug, phone, cart(cebu, 1), nil); q.Totals.Total != 72000 || q.Totals.PromotionID != 0 {
		t.Fatalf("Cebu: %+v", q.Totals)
	}

	// the quota over every store: 2. Makati takes the second (720.00 − 60.00)
	two := 2
	m60in.TotalQuota = &two
	_, err = a.HQSavePromotion(ctx, boss, c.boss, m60, m60in)
	noErr(t, err)
	_, phone2 := customer(t)
	q = quote(makatiSlug, phone2, cart(makati, 1), nil)
	if q.Totals.Total != 66000 {
		t.Fatalf("Makati: %+v", q.Totals)
	}
	ob := place(makatiSlug, phone2, q, "Makati, the second use")
	view, err := a.HQPromotions(ctx, c.scope(t, c.login(t, c.ownerName)))
	noErr(t, err)
	var seen *app.HQPromotion
	for i := range view.Promotions {
		if view.Promotions[i].ID == m60 {
			seen = &view.Promotions[i]
		}
	}
	if seen == nil || seen.UsedCount != 2 || len(seen.Copies) != 3 {
		t.Fatalf("the head office's count: %+v", seen)
	}
	// used up: at BGC its own 满 500 减 50 is chosen instead (720.00 − 50.00)
	_, phone3 := customer(t)
	if q := quote(c.slug, phone3, cart(bgc, 1), nil); q.Totals.Total != 67000 || q.Totals.PromotionID != own50 {
		t.Fatalf("used up, BGC's own: %+v", q.Totals)
	}
	// Makati's order rejected: the use comes back, at BGC too
	_, err = a.Reject(ctx, ob.ID, 0, "test", c.staff)
	noErr(t, err)
	checked(t, "Makati rejected", ob.ID)
	if q := quote(c.slug, phone3, cart(bgc, 1), nil); q.Totals.Total != 66000 || q.Totals.PromotionID != bgcM60.ID {
		t.Fatalf("the use given back: %+v", q.Totals)
	}

	// once per customer, at any store: the LS-S2 customer has used it at BGC
	one := 1
	m60in.TotalQuota, m60in.PerPhoneLimit = nil, &one
	_, err = a.HQSavePromotion(ctx, boss, c.boss, m60, m60in)
	noErr(t, err)
	if q := quote(makatiSlug, phone, cart(makati, 1), nil); q.Totals.Total != 72000 {
		t.Fatalf("used at BGC, not again at Makati: %+v", q.Totals)
	}
	if q := quote(makatiSlug, phone2, cart(makati, 1), nil); q.Totals.Total != 66000 {
		t.Fatalf("another customer at Makati: %+v", q.Totals)
	}

	// who pays is kept on the order: an order taken while the head office
	// pays keeps it after the head office lets the stores pay; a void by
	// the store's fault keeps the promotion's share of what is left,
	// 60.00 × 400 / 720 = 33.33 (D7c, LS4)
	m60in.PerPhoneLimit = nil
	_, err = a.HQSavePromotion(ctx, boss, c.boss, m60, m60in)
	noErr(t, err)
	oc := place(c.slug, phone3, quote(c.slug, phone3, cart(bgc, 1), nil), "BGC, the head office pays")
	m60in.HQFunded = false
	_, err = a.HQSavePromotion(ctx, boss, c.boss, m60, m60in)
	noErr(t, err)
	if p := hqPromoCopy(t, bgc, m60); p == nil || p.HQFunded {
		t.Fatalf("the copy follows who pays: %+v", p)
	}
	oc, err = a.Accept(ctx, oc.ID, 0, c.staff)
	noErr(t, err)
	vr, err := a.VoidLine(ctx, itemByName(oc, "农家小炒肉").ID, app.VoidInput{Qty: 1, Reason: "沽清", ReasonKind: "store"}, c.staff, true)
	noErr(t, err)
	checked(t, "void, store's fault", vr.Order.ID)
	if rows := discountRows(t, oc.ID); len(rows) != 1 || rows[0].Amount != 3333 || !rows[0].HQFunded || vr.Order.Totals.Total != 36667 {
		t.Fatalf("kept who paid: %+v, total %d", rows, vr.Order.Totals.Total)
	}
	// a new order now: the store pays
	_, phone4 := customer(t)
	od := place(c.slug, phone4, quote(c.slug, phone4, cart(bgc, 1), nil), "BGC, the store pays")
	if rows := discountRows(t, od.ID); len(rows) != 1 || rows[0].HQFunded {
		t.Fatalf("the store pays now: %+v", rows)
	}

	// an item promotion on head office goods: the second 农家小炒肉 half
	// price, the stores pay. 400.00 + 2 × 320.00 = 1,040.00, the second
	// 农家小炒肉 160.00 off: 880.00, which reaches 满 500 减 60: 820.00
	half, err := a.HQSavePromotion(ctx, boss, c.boss, 0, app.HQPromotionInput{PromotionInput: app.PromotionInput{Name: "第二份半价",
		Kind: "dish_second", Value: 5000, ItemIDs: []int64{pork}, AppliesDelivery: true, AppliesPickup: true}, Stores: app.HQItemScope{All: true}, MainBrand: true})
	noErr(t, err)
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, half, "active"))
	if p := hqPromoCopy(t, makati, half); p == nil || len(p.ItemIDs) != 1 || p.ItemIDs[0] != at(makati, pork) || p.HQFunded {
		t.Fatalf("Makati's copy, on its own 农家小炒肉: %+v", p)
	}
	_, phone5 := customer(t)
	q = quote(makatiSlug, phone5, cart(makati, 2), nil)
	if q.Totals.Subtotal != 104000 || q.Totals.Total != 82000 || q.Totals.PromotionDiscount != 6000 {
		t.Fatalf("second half price and 满 500 减 60: %+v", q.Totals)
	}
	oe := place(makatiSlug, phone5, q, "item promotion")
	if rows := discountRows(t, oe.ID); len(rows) != 2 || rows[0].Kind != "promotion" || rows[0].HQFunded ||
		rows[1].Kind != "dish_promotion" || rows[1].Amount != 16000 || rows[1].HQFunded {
		t.Fatalf("item promotion rows: %+v", rows)
	}

	// the stores kept to the head office's promotions: BGC's own is paused,
	// and it cannot start one; a purchase limit is still its own to set
	paused, err := a.HQSavePromoSettings(ctx, boss, c.boss, app.HQPromoSettings{LocalPromos: false})
	noErr(t, err)
	if paused != 1 {
		t.Fatalf("paused %d, want BGC's 满 500 减 50", paused)
	}
	_, err = a.SavePromotion(ctx, bgc, 0, app.PromotionInput{Name: "x", Kind: "amount_off", Threshold: 10000, Value: 1000,
		AppliesPickup: true}, c.staff)
	wantCode(t, err, "HQ_PROMO_LOCAL_OFF")
	wantCode(t, a.SetPromotionStatus(ctx, bgc, own50, "active", c.staff), "HQ_PROMO_LOCAL_OFF")
	_, err = a.SavePromotion(ctx, bgc, 0, app.PromotionInput{Name: "限购", Kind: app.KindLimitOrder, Value: 2,
		ItemIDs: []int64{at(bgc, beef)}}, c.staff)
	noErr(t, err)
	view, err = a.HQPromotions(ctx, c.scope(t, c.login(t, c.ownerName)))
	noErr(t, err)
	if view.LocalPromos || len(view.Own) < 2 {
		t.Fatalf("the head office sees the stores' own: %+v", view.Own)
	}
	_, err = a.HQSavePromoSettings(ctx, boss, c.boss, app.HQPromoSettings{LocalPromos: true})
	noErr(t, err)
	noErr(t, a.SetPromotionStatus(ctx, bgc, own50, "active", c.staff))

	// paused and ended at the head office: so are the copies
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, m60, "paused"))
	if p := hqPromoCopy(t, makati, m60); p == nil || p.Status != "paused" {
		t.Fatalf("paused: %+v", p)
	}
	noErr(t, a.HQSetPromotionStatus(ctx, boss, c.boss, m60, "ended"))
	if p := hqPromoCopy(t, bgc, m60); p == nil || p.Status != "ended" {
		t.Fatalf("ended: %+v", p)
	}
	_, err = a.HQSavePromotion(ctx, boss, c.boss, m60, m60in)
	wantCode(t, err, "INVALID_STATE")

	// a store opened later gets the head office's running promotions
	late, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Late", Slug: uniq("b")})
	noErr(t, err)
	if p := hqPromoCopy(t, late, half); p == nil || p.Status != "active" {
		t.Fatalf("a new store: %+v", p)
	}

	// an area manager has no say in promotions
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, cebu, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{manila}})
	noErr(t, err)
	_, err = a.HQPromotions(ctx, c.scope(t, c.login(t, areaName)))
	wantCode(t, err, "FORBIDDEN")
}
