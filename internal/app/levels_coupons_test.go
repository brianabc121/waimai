package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/levels"
)

// Level coupons (docs/USER_LEVEL_DESIGN.md §8.2, DJ35; docs/PRICING_CHECK.md
// samples DJ-S5 and DJ-S6): who gets one and when, and an order that uses
// one through a refund of a line, of all of it, a cancellation and returns
// that leave less than the coupon's minimum. The amounts are worked out by
// hand below; every step that writes an order's money is checked.

// levelCoupons are the rules a test of the coupons saves: levels shown,
// Lv4 and Lv5 by points alone, and the Philippines' coupons:
// going up to Lv3 ₱20 off ₱200, Lv4 ₱30 off ₱300, Lv5 ₱50 off ₱400;
// each month Lv3 ₱15 off ₱150, Lv5 ₱30 off ₱300.
func levelCoupons(mode string, on bool) func(*levels.Rules) {
	return func(r *levels.Rules) {
		r.Mode = mode
		r.Levels[3].Orders, r.Levels[4].Orders = 0, 0
		n := len(r.Levels)
		c := levels.Coupons{On: on, Days: 30, Up: make([]levels.Coupon, n), Month: make([]levels.Coupon, n)}
		c.Up[2], c.Up[3], c.Up[4] = levels.Coupon{Value: 2000, Min: 20000}, levels.Coupon{Value: 3000, Min: 30000}, levels.Coupon{Value: 5000, Min: 40000}
		c.Month[2], c.Month[4] = levels.Coupon{Value: 1500, Min: 15000}, levels.Coupon{Value: 3000, Min: 30000}
		r.Coupons = map[string]levels.Coupons{"PH": c}
	}
}

// levelCouponsOf are a customer's coupons that are level coupons, oldest first.
func levelCouponsOf(t *testing.T, id int64) []app.CustomerCoupon {
	t.Helper()
	all, err := testApp.MyCoupons(context.Background(), id)
	noErr(t, err)
	out := []app.CustomerCoupon{}
	for _, c := range all {
		if c.Source == "level_up" || c.Source == "level_month" {
			out = append(out, c)
		}
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].ID < out[i].ID {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func TestLevelCoupons(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	// prices before tax: 12% on top, 5% service charge, packaging 10.00; in the Philippines
	s := newStore(t, false)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code = 'PH', country = 'Philippines', currency = 'PHP' WHERE id = $1`, s.branchID)
	noErr(t, err)
	ann, annPhone := customer(t)
	bob, bobPhone := customer(t)
	cat, _ := customer(t)

	// ---- what the platform may save ----
	bad := func(step string, mod func(*levels.Coupons)) {
		t.Helper()
		r := levels.Default()
		levelCoupons("on", true)(&r)
		c := r.Coupons["PH"]
		c.Up, c.Month = append([]levels.Coupon{}, c.Up...), append([]levels.Coupon{}, c.Month...)
		mod(&c)
		r.Coupons["PH"] = c
		if _, err := a.SaveLevelRules(ctx, admin, r); err == nil {
			t.Fatalf("%s: saved", step)
		} else {
			wantCode(t, err, "VALIDATION")
		}
	}
	bad("Lv1 has none", func(c *levels.Coupons) { c.Up[0] = levels.Coupon{Value: 1000} })
	bad("the minimum is at least the amount off", func(c *levels.Coupons) { c.Up[2] = levels.Coupon{Value: 2000, Min: 1500} })
	bad("a minimum with nothing off", func(c *levels.Coupons) { c.Month[3] = levels.Coupon{Min: 1500} })
	bad("every level is named", func(c *levels.Coupons) { c.Month = c.Month[:3] })
	bad("the days", func(c *levels.Coupons) { c.Days = 0 })
	{
		r := levels.Default()
		levelCoupons("on", true)(&r)
		r.Coupons["ph"] = r.Coupons["PH"]
		_, err := a.SaveLevelRules(ctx, admin, r)
		wantCode(t, err, "VALIDATION") // by the country's code as it is written: PH
		delete(r.Coupons, "ph")
		r.Coupons["AQ"] = r.Coupons["PH"]
		_, err = a.SaveLevelRules(ctx, admin, r)
		wantCode(t, err, "VALIDATION") // no store there: nothing to switch on
	}

	// ---- 只算不显示: nobody is given a coupon ----
	levelRules(t, levelCoupons("watch", true))
	levelPlus(t, cat, 200)
	leveled(t, "Cat, levels not shown", cat, 3, 200)
	if got := levelCouponsOf(t, cat); len(got) != 0 {
		t.Fatalf("a coupon while levels are not shown: %s", toJSON(t, got))
	}

	// ---- 打开: going up to a level gives its coupon, once ----
	view := levelRules(t, levelCoupons("on", true))
	var ph bool
	for _, c := range view.Countries {
		ph = ph || (c.CountryCode == "PH" && c.Currency == "PHP")
	}
	if !ph {
		t.Fatalf("the countries to set coupons for: %s", toJSON(t, view.Countries))
	}
	// Ann Lv1 → Lv3 in one go: Lv2 has no coupon, Lv3's is ₱20 off ₱200
	levelPlus(t, ann, 200)
	leveled(t, "Ann at Lv3", ann, 3, 200)
	mine := levelCouponsOf(t, ann)
	if len(mine) != 1 || mine[0].Kind != app.CouponPlatformFree || mine[0].Value != 2000 || mine[0].Threshold != 20000 ||
		mine[0].Currency != "PHP" || mine[0].CountryCode != "PH" || mine[0].Source != "level_up" || mine[0].Status != "available" {
		t.Fatalf("Ann's Lv3 coupon: %s", toJSON(t, mine))
	}
	// 30 days from when it was given
	if d := time.Until(mine[0].ExpiresAt); d < 30*24*time.Hour-time.Minute || d > 30*24*time.Hour+time.Minute {
		t.Fatalf("the upgrade coupon lasts %v, 30 days by the rules", d)
	}
	lv3 := mine[0].ID
	if msgs(t, ann, "level.up") != 1 || msgs(t, ann, "level.coupon_up") != 1 {
		t.Fatalf("Ann was told %d times of the level and %d of the coupon", msgs(t, ann, "level.up"), msgs(t, ann, "level.coupon_up"))
	}
	me, err := a.MyLevelOf(ctx, ann, true)
	noErr(t, err)
	if me.Cheer != 3 || me.Gift == nil || me.Gift.Value != 2000 || me.Gift.Min != 20000 || me.Currency != "PHP" {
		t.Fatalf("the card that cheers Lv3 with its coupon: %s", toJSON(t, me))
	}
	ladder, err := a.LevelLadderOf(ctx, ann)
	noErr(t, err)
	st := ladder.Steps
	if ladder.Currency != "PHP" || ladder.CouponDays != 30 || st[0].Up != nil || st[1].Up != nil || st[2].Up == nil || st[2].Up.Value != 2000 ||
		st[2].Up.Min != 20000 || st[2].Month == nil || st[2].Month.Value != 1500 || st[3].Month != nil || st[4].Month == nil ||
		st[4].Month.Value != 3000 || st[4].Up.Value != 5000 || st[5].Up != nil {
		t.Fatalf("the ladder with the coupons of Ann's country: %s", toJSON(t, ladder))
	}
	// a number of another country reads no coupons: Thailand has none
	var thai int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1) RETURNING id`, "+66"+annPhone[4:]).Scan(&thai))
	levelPlus(t, thai, 200)
	if l, err := a.LevelLadderOf(ctx, thai); err != nil || l.Currency != "" || l.Steps[2].Up != nil || l.Steps[2].Month != nil {
		t.Fatalf("the ladder for a number of a country without coupons: %v %s", err, toJSON(t, l))
	}
	if got := levelCouponsOf(t, thai); len(got) != 0 {
		t.Fatalf("a coupon for a number of a country without coupons: %s", toJSON(t, got))
	}
	// Cat went up to Lv3 while levels were not shown: no coupon for it
	// later; Lv4's when she goes up to it
	levelPlus(t, cat, 400)
	leveled(t, "Cat at Lv4", cat, 4, 600)
	if got := levelCouponsOf(t, cat); len(got) != 1 || got[0].Value != 3000 || got[0].Threshold != 30000 {
		t.Fatalf("Cat's coupons, Lv4's alone: %s", toJSON(t, got))
	}
	// the platform's page of the customer lists what they were given
	if u, err := a.LevelUserOf(ctx, ann); err != nil || len(u.Coupons) != 1 || u.Coupons[0].Kind != "up" || u.Coupons[0].Level != 3 ||
		u.Coupons[0].Value != 2000 || u.Coupons[0].Status != "available" {
		t.Fatalf("Ann's coupons on the platform's page: %v %s", err, toJSON(t, u.Coupons))
	}
	// the two batches of the country are with the platform's coupons, to
	// read: they are not edited, paused or handed out there
	batches, err := a.ListPlatformBatches(ctx)
	noErr(t, err)
	var upBatch, monthBatch *app.BatchRow
	for i, b := range batches {
		if b.CountryCode == "PH" && b.Source == "level_up" {
			upBatch = &batches[i]
		}
		if b.CountryCode == "PH" && b.Source == "level_month" {
			monthBatch = &batches[i]
		}
	}
	if upBatch == nil || monthBatch == nil || upBatch.Status != "active" || monthBatch.Status != "active" || upBatch.Currency != "PHP" ||
		upBatch.Stats.Issued < 2 {
		t.Fatalf("the level coupons' batches: %s %s", toJSON(t, upBatch), toJSON(t, monthBatch))
	}
	_, err = a.SavePlatformBatch(ctx, admin, upBatch.ID, app.CouponBatchInput{Name: "x", Value: 99900, ValidDays: 7, Source: "manual", CountryCode: "PH"})
	wantCode(t, err, "INVALID_STATE")
	wantCode(t, a.SetPlatformBatchStatus(ctx, admin, monthBatch.ID, "ended"), "INVALID_STATE")
	_, err = a.IssuePlatform(ctx, admin, upBatch.ID, app.IssueInput{Phones: []string{bobPhone}})
	wantCode(t, err, "VALIDATION")

	// ---- DJ-S5: an order with the Lv3 coupon, a line refunded, then all of it ----
	quote := func(phone string, coupons *[]int64, lines ...app.QuoteLineInput) *app.Quote {
		t.Helper()
		q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: lines, CouponIDs: coupons}, phone)
		noErr(t, err)
		return q
	}
	place := func(step, phone string, q *app.Quote) (*app.Order, string) {
		t.Helper()
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		checked(t, step, o.ID)
		return o, p.AccessToken
	}
	chicken := app.QuoteLineInput{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}
	tea, water := app.QuoteLineInput{ItemID: s.tea, Qty: 1}, app.QuoteLineInput{ItemID: s.water, Qty: 1}
	// two teas, 138.00: 62.00 short of the coupon's 200.00.
	// service 138.00 × 5% = 6.90; tax (138.00 + 10.00 + 6.90) × 12% = 18.588 → 18.59;
	// to pay 138.00 + 10.00 + 6.90 + 18.59 = 173.49, nothing from the platform
	q := quote(annPhone, nil, app.QuoteLineInput{ItemID: s.tea, Qty: 2})
	if len(q.Coupons) != 0 || q.Totals.PlatformSubsidy != 0 || q.Totals.Total != 17349 || len(q.CouponChoices) != 1 ||
		q.CouponChoices[0].Usable || q.CouponChoices[0].Reason != "below_threshold" || q.CouponChoices[0].Short != 6200 {
		t.Fatalf("DJ-S5, under the minimum: %s %s", toJSON(t, q.Totals), toJSON(t, q.CouponChoices))
	}
	// chicken 169.00 + tea 69.00 = 238.00, the coupon takes 20.00 after tax:
	// service 238.00 × 5% = 11.90; tax (238.00 + 10.00 + 11.90) × 12% = 31.188 → 31.19;
	// 238.00 + 10.00 + 11.90 + 31.19 = 291.09; − 20.00 = 271.09
	q = quote(annPhone, nil, chicken, tea)
	if len(q.Coupons) != 1 || q.Coupons[0].ID != lv3 || q.Coupons[0].Amount != 2000 || q.Coupons[0].FundedBy != "platform" ||
		q.Totals.Subtotal != 23800 || q.Totals.ServiceCharge != 1190 || q.Totals.TaxAmount != 3119 || q.Totals.PlatformSubsidy != 2000 ||
		q.Totals.MerchantDiscount != 0 || q.Totals.Total != 27109 {
		t.Fatalf("DJ-S5, the quote: %s %s", toJSON(t, q.Totals), toJSON(t, q.Coupons))
	}
	o, _ := place("DJ-S5 placed", annPhone, q)
	if o.Totals.Total != 27109 || o.Totals.PlatformSubsidy != 2000 {
		t.Fatalf("DJ-S5, the order: %s", toJSON(t, o.Totals))
	}
	if status, on := couponStatus(t, lv3); status != "used" || on == nil || *on != o.ID {
		t.Fatalf("the coupon is %s on %v", status, on)
	}
	o = finishPickup(t, o, s.staff)
	checked(t, "DJ-S5 picked up", o.ID)
	// the tea goes back. Without it: chicken 169.00, service 8.45, tax
	// (169.00 + 10.00 + 8.45) × 12% = 22.494 → 22.49; 209.94 − 20.00 = 189.94:
	// the coupon stays whole though 169.00 is under its 200.00 (a coupon used
	// is not judged again). The refund is 271.09 − 189.94 = 81.15
	levelRefund(t, s, o, itemByName(o, "tea").ID, 1, 8115)
	// the chicken, the last line, takes all that is left: 189.94
	levelRefund(t, s, o, itemByName(o, "chicken").ID, 1, 18994)
	var refunded int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT sum(amount) FROM order_refunds WHERE order_id = $1`, o.ID).Scan(&refunded))
	if refunded != 27109 {
		t.Fatalf("DJ-S5: %d refunded of 27109", refunded)
	}
	// refunded after it was picked up: the coupon was used, it does not come back
	if status, _ := couponStatus(t, lv3); status != "used" {
		t.Fatalf("the coupon of an order refunded line by line is %s", status)
	}

	// ---- DJ-S6: the best coupon is chosen, comes back with a cancelled order, and is capped ----
	// Ann Lv3 → Lv5 in one go: the coupons of Lv4 and Lv5, not Lv3's again
	levelPlus(t, ann, 1300)
	leveled(t, "Ann at Lv5", ann, 5, 1500)
	mine = levelCouponsOf(t, ann)
	if len(mine) != 3 || mine[1].Value != 3000 || mine[1].Threshold != 30000 || mine[2].Value != 5000 || mine[2].Threshold != 40000 ||
		msgs(t, ann, "level.coupon_up") != 3 {
		t.Fatalf("Ann's coupons after Lv5: %s", toJSON(t, mine))
	}
	lv4, lv5 := mine[1].ID, mine[2].ID
	// 2 chicken 338.00 + tea 69.00 + water 30.00 = 437.00: both fit, the 50.00 one saves more.
	// service 437.00 × 5% = 21.85; tax (437.00 + 10.00 + 21.85) × 12% = 56.262 → 56.26;
	// 437.00 + 10.00 + 21.85 + 56.26 = 525.11; − 50.00 = 475.11
	two := app.QuoteLineInput{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}
	q = quote(annPhone, nil, two, tea, water)
	if len(q.Coupons) != 1 || q.Coupons[0].ID != lv5 || q.Totals.TaxAmount != 5626 || q.Totals.PlatformSubsidy != 5000 || q.Totals.Total != 47511 {
		t.Fatalf("DJ-S6, the quote: %s %s", toJSON(t, q.Totals), toJSON(t, q.Coupons))
	}
	// the 30.00 one by choice: 525.11 − 30.00 = 495.11; never both
	if q := quote(annPhone, &[]int64{lv4}, two, tea, water); len(q.Coupons) != 1 || q.Coupons[0].ID != lv4 || q.Totals.Total != 49511 {
		t.Fatalf("DJ-S6, the Lv4 coupon by choice: %s %s", toJSON(t, q.Totals), toJSON(t, q.Coupons))
	}
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{two, tea, water},
		CouponIDs: &[]int64{lv4, lv5}}, annPhone)
	wantCode(t, err, "VALIDATION")
	// cancelled before the store took it: the coupon is Ann's again
	o, token := place("DJ-S6 placed", annPhone, q)
	if status, _ := couponStatus(t, lv5); status != "used" || o.Totals.Total != 47511 {
		t.Fatalf("DJ-S6 placed: the coupon is %s, to pay %d", status, o.Totals.Total)
	}
	_, err = a.CustomerCancel(ctx, token)
	noErr(t, err)
	checked(t, "DJ-S6 cancelled", o.ID)
	if status, on := couponStatus(t, lv5); status != "unused" || on != nil {
		t.Fatalf("the coupon of a cancelled order is %s on %v", status, on)
	}
	// the same again, taken by the store
	o, _ = place("DJ-S6 placed again", annPhone, quote(annPhone, nil, two, tea, water))
	if o.Totals.Total != 47511 || o.Totals.PlatformSubsidy != 5000 {
		t.Fatalf("DJ-S6, the second order: %s", toJSON(t, o.Totals))
	}
	o, err = a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	// Ann no longer wants the chicken: tea 69.00 + water 30.00 = 99.00 is left.
	// service 4.95; tax (99.00 + 10.00 + 4.95) × 12% = 13.674 → 13.67; 127.62;
	// the coupon stays at 50.00 though 99.00 is under its 400.00: to pay 77.62
	r, err := a.VoidLine(ctx, itemByName(o, "chicken").ID, app.VoidInput{Reason: "顾客不要了", ReasonKind: "customer", ExpectedVersion: o.Version}, s.staff, false)
	noErr(t, err)
	o = r.Order
	checked(t, "DJ-S6 the chicken returned", o.ID)
	if o.Totals.Subtotal != 9900 || o.Totals.ServiceCharge != 495 || o.Totals.TaxAmount != 1367 || o.Totals.PlatformSubsidy != 5000 || o.Totals.Total != 7762 {
		t.Fatalf("DJ-S6, without the chicken: %s", toJSON(t, o.Totals))
	}
	// nor the tea: water 30.00 is left. service 1.50; tax (30.00 + 10.00 + 1.50) × 12% = 4.98;
	// 46.48, less than the coupon: it takes 46.48 and no more, nothing to pay
	r, err = a.VoidLine(ctx, itemByName(o, "tea").ID, app.VoidInput{Reason: "顾客不要了", ReasonKind: "customer", ExpectedVersion: o.Version}, s.staff, false)
	noErr(t, err)
	o = r.Order
	checked(t, "DJ-S6 the tea returned", o.ID)
	if o.Totals.Subtotal != 3000 || o.Totals.ServiceCharge != 150 || o.Totals.TaxAmount != 498 || o.Totals.PlatformSubsidy != 4648 || o.Totals.Total != 0 {
		t.Fatalf("DJ-S6, the water alone: %s", toJSON(t, o.Totals))
	}
	o = finishPickup(t, o, s.staff)
	checked(t, "DJ-S6 picked up", o.ID)
	if status, _ := couponStatus(t, lv5); status != "used" {
		t.Fatalf("the coupon of the order picked up is %s", status)
	}

	// ---- what the coupons would cost, by the rules tried ----
	levelPlus(t, bob, 200)
	leveled(t, "Bob at Lv3", bob, 3, 200)
	bobs := levelCouponsOf(t, bob)
	if len(bobs) != 1 || bobs[0].Value != 2000 {
		t.Fatalf("Bob's Lv3 coupon: %s", toJSON(t, bobs))
	}
	bobLv3 := bobs[0].ID
	rules := levels.Default()
	levelCoupons("on", true)(&rules)
	try, err := a.TryLevels(ctx, rules)
	noErr(t, err)
	if len(try.Coupons) != 1 {
		t.Fatalf("the cost of the coupons: %s", toJSON(t, try.Coupons))
	}
	c := try.Coupons[0]
	// Bob and others at Lv3 a 15.00 coupon each a month, Ann and others at Lv5 a 30.00 one; nothing for Lv4
	if c.CountryCode != "PH" || c.Currency != "PHP" || !c.On || c.MonthBy[2] < 1 || c.MonthBy[4] < 1 || c.MonthBy[3] != 0 ||
		c.MonthMaxBy[2] != 1500*int64(c.MonthBy[2]) || c.MonthMaxBy[4] != 3000*int64(c.MonthBy[4]) ||
		c.Month != c.MonthBy[2]+c.MonthBy[4] || c.MonthMax != c.MonthMaxBy[2]+c.MonthMaxBy[4] {
		t.Fatalf("the month's coupons by the rules tried: %s", toJSON(t, c))
	}
	// with Lv4 from 150 points, Bob (200) would go up at the next run and get its 30.00 coupon
	lower := levels.Default()
	levelCoupons("on", true)(&lower)
	lower.Levels[2].Min, lower.Levels[3].Min = 120, 150
	try2, err := a.TryLevels(ctx, lower)
	noErr(t, err)
	if c2 := try2.Coupons[0]; c2.Up < c.Up+1 || c2.UpMax < c.UpMax+3000 || c2.MonthBy[2] > c.MonthBy[2]-1 {
		t.Fatalf("the upgrade coupons with a lower Lv4: %s, before %s", toJSON(t, c2), toJSON(t, c))
	}

	// ---- the month's coupons ----
	month := levelMonth(0, 0)
	res := levelRunAt(t, month, ann, bob)
	if res.Coupons < 2 {
		t.Fatalf("the run of the 1st gave %d coupons", res.Coupons)
	}
	end := time.Date(month.In(levels.Manila).Year(), month.In(levels.Manila).Month()+1, 1, 0, 0, 0, 0, levels.Manila)
	mine, bobs = levelCouponsOf(t, ann), levelCouponsOf(t, bob)
	if len(mine) != 4 || mine[3].Source != "level_month" || mine[3].Value != 3000 || mine[3].Threshold != 30000 || !mine[3].ExpiresAt.Equal(end) ||
		len(bobs) != 2 || bobs[1].Value != 1500 || bobs[1].Threshold != 15000 || !bobs[1].ExpiresAt.Equal(end) ||
		msgs(t, ann, "level.coupon_month") != 1 || msgs(t, bob, "level.coupon_month") != 1 {
		t.Fatalf("the month's coupons, valid to %s: Ann %s Bob %s", end, toJSON(t, mine), toJSON(t, bobs))
	}
	bobMonth := bobs[1].ID
	// Cat at Lv4 has none: Lv4 has no monthly coupon
	if got := levelCouponsOf(t, cat); len(got) != 1 {
		t.Fatalf("Cat's coupons after the 1st: %s", toJSON(t, got))
	}
	// once a month: the worker's later turns that day, and the run again, give nothing more
	if res, err := a.LevelDailyAt(ctx, month.Add(time.Hour)); err != nil || res.Coupons != 0 {
		t.Fatalf("a later turn of the same day: %v %+v", err, res)
	}
	if res := levelRunAt(t, month, ann, bob); res.Coupons != 0 || len(levelCouponsOf(t, ann)) != 4 || len(levelCouponsOf(t, bob)) != 2 {
		t.Fatalf("the month's coupons a second time: %+v", res)
	}

	// ---- 冻结: the coupons not used go, one that comes back goes too ----
	// Bob orders with his Lv3 coupon (20.00 saves more than the month's 15.00): 271.09 as DJ-S5
	q = quote(bobPhone, nil, chicken, tea)
	if len(q.Coupons) != 1 || q.Coupons[0].ID != bobLv3 || q.Totals.Total != 27109 {
		t.Fatalf("Bob's quote: %s %s", toJSON(t, q.Totals), toJSON(t, q.Coupons))
	}
	// the month's by choice: 238.00 is over its 150.00; 291.09 − 15.00 = 276.09
	if q := quote(bobPhone, &[]int64{bobMonth}, chicken, tea); len(q.Coupons) != 1 || q.Totals.PlatformSubsidy != 1500 || q.Totals.Total != 27609 {
		t.Fatalf("Bob's quote with the month's coupon: %s %s", toJSON(t, q.Totals), toJSON(t, q.Coupons))
	}
	o, token = place("Bob placed", bobPhone, q)
	if _, err := a.FreezeLevel(ctx, admin, bob, app.LevelFreezeIn{Days: -1, Reason: "刷单"}); err != nil {
		t.Fatal(err)
	}
	if status, _ := couponStatus(t, bobMonth); status != "void" {
		t.Fatalf("frozen: the month's coupon not used is %s", status)
	}
	if status, _ := couponStatus(t, bobLv3); status != "used" {
		t.Fatalf("frozen: the coupon on an order is %s", status)
	}
	checked(t, "Bob frozen", o.ID)
	_, err = a.CustomerCancel(ctx, token)
	noErr(t, err)
	checked(t, "Bob cancelled", o.ID)
	if status, on := couponStatus(t, bobLv3); status != "void" || on != nil {
		t.Fatalf("frozen: the coupon that came back with a cancelled order is %s on %v", status, on)
	}
	if q := quote(bobPhone, nil, chicken, tea); len(q.Coupons) != 0 || q.Totals.Total != 29109 {
		t.Fatalf("Bob's quote with his coupons gone: %s %s", toJSON(t, q.Totals), toJSON(t, q.Coupons))
	}
	if u, err := a.LevelUserOf(ctx, bob); err != nil || len(u.Coupons) != 2 || u.Coupons[0].Status != "void" || u.Coupons[1].Status != "void" {
		t.Fatalf("Bob's coupons on the platform's page: %v %s", err, toJSON(t, u.Coupons))
	}
	// the next month: Ann's coupon of that month, valid to its end; nothing for Bob
	next := levelMonth(0, 1)
	levelRunAt(t, next, ann, bob)
	end = time.Date(next.In(levels.Manila).Year(), next.In(levels.Manila).Month()+1, 1, 0, 0, 0, 0, levels.Manila)
	mine = levelCouponsOf(t, ann)
	if len(mine) != 5 || mine[4].Value != 3000 || !mine[4].ExpiresAt.Equal(end) || len(levelCouponsOf(t, bob)) != 2 {
		t.Fatalf("the next month's coupons: Ann %s Bob %s", toJSON(t, mine), toJSON(t, levelCouponsOf(t, bob)))
	}

	// ---- the country switched off: no more coupons, those given stay ----
	levelRules(t, levelCoupons("on", false))
	dan, _ := customer(t)
	levelPlus(t, dan, 200)
	leveled(t, "Dan at Lv3", dan, 3, 200)
	if got := levelCouponsOf(t, dan); len(got) != 0 {
		t.Fatalf("a coupon with the country's coupons switched off: %s", toJSON(t, got))
	}
	if l, err := a.LevelLadderOf(ctx, ann); err != nil || l.Currency != "" || l.Steps[2].Up != nil {
		t.Fatalf("the ladder with the coupons switched off: %v %s", err, toJSON(t, l))
	}
	batches, err = a.ListPlatformBatches(ctx)
	noErr(t, err)
	for _, b := range batches {
		if b.CountryCode == "PH" && (b.Source == "level_up" || b.Source == "level_month") && b.Status != "paused" {
			t.Fatalf("the batch of coupons switched off is %s", b.Status)
		}
	}
	if got := levelCouponsOf(t, ann); len(got) != 5 || got[1].Status != "available" {
		t.Fatalf("Ann's coupons after the switch: %s", toJSON(t, got))
	}
}
