package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// clickAt clicks a card signed as the auction would have: kind, word,
// place, bid, quality (E and C 1.00), the next one's score and the price;
// each click a new browser, so that every one is paid.
func (s *tgShop) clickAt(t *testing.T, kind, term string, slot int, bid int64, q int, next, price int64, n int) {
	t.Helper()
	floor := int64(100)
	if kind == "search" {
		floor = 200
	}
	for range n {
		tok := testApp.TgTokenForTest(app.TgCardForTest{Plan: s.plan, Merchant: s.merchantID, Branch: s.branchID, Brand: s.brand,
			Currency: "PHP", Slot: slot, Bid: bid, Floor: floor, Price: price, Next: next, Q: q, Kind: kind, Term: term})
		if r := tgClick(t, tok, app.TgClickInput{Device: uniq("dev")}); !r.Charged {
			t.Fatalf("a click of %d at %d: %+v", s.brand, price, r)
		}
	}
}

// What a plan would have got the last 7 days (TG30, TG-S15), and the
// quality in points (TG24, TG-S14). Three stores of one city, floor ₱1.00
// near the customer, ₱2.00 in a search. Paid clicks near the customer:
//
//	B 6 at the 2nd place, bid ₱3.00, q 1.10 (score 330), nobody next: ₱1.00
//	C 8 at the 6th, bid ₱2.00, q 1.00 (score 200), next 150: ₱1.51
//	A 7 at the 2nd, bid ₱2.00, q 1.10, next 200 (C): 200 ÷ 1.10 → ₱1.83
//	A once more the same browser: not paid (again), left out
//
// and in a search for 咖啡 B once at the 1st, bid ₱3.00, q 1.20 (score
// 360), nobody next: ₱2.00.
//
// A (a new store: E 1.00, C 1.00; R 1.00 near the customer) bids ₱2.50 near
// the customer, budget ₱50.00: q 1.00, 6 points, score 250 —
//
//	B's 6 (330): not passed
//	C's 8 (200): taken, each 200 ÷ 1.00 → 200 + 0.01 = ₱2.01
//	its own 7 (next 200): kept, ₱2.01 each
//	15 clicks, ₱30.15 in 7 days: a day 15 × 0.85 ÷ 7 = 1.82 → 1 to
//	15 × 1.15 ÷ 7 = 2.46 → 3; at ₱30.15 ÷ 15 = ₱2.01 each: ₱2.01 to ₱6.03
//	the middle price at the 2nd place: B's 6 at ₱1.00 and A's 7 at ₱1.83,
//	the 7th of 13: ₱1.83; its own 7 clicks at ₱1.83 on average
//
// With 咖啡 at ₱3.00 too (its goods hold the word: R 1.20; C 1.10 from
// tg_rates: q 1.00 × 1.10 × 1.20 = 1.32, 8 points, score 396): B's (360)
// taken at 360 ÷ 1.32 = 272.7 → 273 + 1 = ₱2.74; 外卖 at ₱2.50 (not in
// its goods: R 1.00, q 1.10, 7 points), nobody's clicks; 到店服务 at
// ₱1.50: q 1.00, 6 points. All together 16 clicks, ₱32.89: a day
// 16 × 0.85 ÷ 7 = 1.94 → 1 to 16 × 1.15 ÷ 7 = 2.63 → 3, at ₱32.89 ÷ 16 =
// ₱2.0556: ₱2.06 to ₱6.17.
//
// At ₱4.00 with a budget of ₱8.00 (q 1.00, score 400): B's 6 too, at
// 330 + 0.01 = ₱3.31; 21 clicks, ₱50.01: 21 × 0.85 ÷ 7 = 2.55 → 2 to
// 21 × 1.15 ÷ 7 = 3.45 → 4, but ₱8.00 pays 8.00 × 21 ÷ 50.01 = 3.36 → 3
// at the average: 2 to 3, ₱4.76 (50.01 × 2 ÷ 21 = 4.763) to ₱7.14
// (7.144). At ₱0.90 the score (90) does not reach the floor: nothing.
func TestTgEstimate(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	city := uniq("城")
	var shops []*tgShop
	for i := range 3 {
		s := tgShopAt(t, spot, float64(100*(i+1)), nil)
		_, err := a.DB.Exec(ctx, `UPDATE branches SET city = $2 WHERE id = $1`, s.branchID, city)
		noErr(t, err)
		s.fund(t, 10000)
		s.bid(t, 300, 10000)
		shops = append(shops, s)
	}
	sa, sb, sc := shops[0], shops[1], shops[2]
	sa.item(t, "椰子咖啡")
	sb.clickAt(t, "nearby", "", 2, 300, 110, 0, 100, 6)
	sc.clickAt(t, "nearby", "", 6, 200, 100, 15000, 151, 8)
	sa.clickAt(t, "nearby", "", 2, 200, 110, 20000, 183, 6)
	again := testApp.TgTokenForTest(app.TgCardForTest{Plan: sa.plan, Merchant: sa.merchantID, Branch: sa.branchID, Brand: sa.brand,
		Currency: "PHP", Slot: 2, Bid: 200, Floor: 100, Price: 183, Next: 20000, Q: 110})
	dev := uniq("dev")
	if r := tgClick(t, again, app.TgClickInput{Device: dev}); !r.Charged { // the 7th
		t.Fatalf("A's 7th: %+v", r)
	}
	again = testApp.TgTokenForTest(app.TgCardForTest{Plan: sa.plan, Merchant: sa.merchantID, Branch: sa.branchID, Brand: sa.brand,
		Currency: "PHP", Slot: 2, Bid: 200, Floor: 100, Price: 183, Next: 20000, Q: 110})
	if r := tgClick(t, again, app.TgClickInput{Device: dev}); r.Charged {
		t.Fatalf("the same browser again: %+v", r)
	}
	sb.clickAt(t, "search", "咖啡", 1, 300, 120, 0, 200, 1)
	_, err := a.DB.Exec(ctx, `INSERT INTO tg_rates (plan_id, kind, clicks, shows, city_clicks, city_shows, c, day)
		VALUES ($1, 'search', 30, 600, 100, 2500, 110, (now() AT TIME ZONE 'UTC')::date)`, sa.plan)
	noErr(t, err)

	guess := func(in app.TgPlanInput) *app.TgEstimate {
		t.Helper()
		e, err := a.TgEstimate(ctx, sa.branchID, sa.brand, in)
		noErr(t, err)
		return e
	}
	place := func(e *app.TgEstimate, kind, term string) app.TgGuess {
		t.Helper()
		i := slices.IndexFunc(e.Places, func(g app.TgGuess) bool { return g.Kind == kind && g.Term == term })
		if i < 0 {
			t.Fatalf("no %s %q in %+v", kind, term, e.Places)
		}
		return e.Places[i]
	}
	e := guess(app.TgPlanInput{DailyBudget: 5000, NearbyBid: 250})
	n := place(e, "nearby", "")
	if n.E != 100 || n.C != 100 || n.R != 100 || n.Q != 100 || n.Points != 6 || n.Short || n.Floor == nil || *n.Floor != 100 {
		t.Fatalf("near the customer: %+v", n)
	}
	if n.Median == nil || *n.Median != 183 || n.WeekClicks != 7 || n.WeekAvg == nil || *n.WeekAvg != 183 {
		t.Fatalf("the 7 days near the customer: %+v", n)
	}
	if n.Low != 1 || n.High != 3 || n.SpendLow != 201 || n.SpendHigh != 603 {
		t.Fatalf("a day at ₱2.50: %d–%d clicks, %d–%d; hand-worked 1–3, ₱2.01–₱6.03", n.Low, n.High, n.SpendLow, n.SpendHigh)
	}
	if e.Days != 7 || e.Low != 1 || e.High != 3 || e.SpendLow != 201 || e.SpendHigh != 603 {
		t.Fatalf("all together: %+v", e)
	}

	e = guess(app.TgPlanInput{DailyBudget: 5000, NearbyBid: 250, ServicesBid: 150,
		Words: []app.TgWordInput{{Term: "咖啡", Bid: 300}, {Term: " 外卖 ", Bid: 250}}})
	w := place(e, "search", "咖啡")
	if w.C != 110 || w.R != 120 || w.Q != 132 || w.Points != 8 || w.Rate == nil || w.Rate.Clicks != 30 || w.Rate.CityShows != 2500 {
		t.Fatalf("咖啡: %+v", w)
	}
	if w.Median == nil || *w.Median != 200 || w.WeekClicks != 0 || w.WeekAvg != nil || w.Low != 0 || w.High != 1 || w.SpendHigh != 274 {
		t.Fatalf("咖啡's 7 days: %+v (hand-worked 0–1, ₱2.74)", w)
	}
	if o := place(e, "search", "外卖"); o.R != 100 || o.Q != 110 || o.Points != 7 || o.Median != nil || o.High != 0 {
		t.Fatalf("外卖: %+v", o)
	}
	if s := place(e, "services", ""); s.Q != 100 || s.Points != 6 || s.Floor == nil || *s.Floor != 100 || s.High != 0 {
		t.Fatalf("到店服务: %+v", s)
	}
	if e.Low != 1 || e.High != 3 || e.SpendLow != 206 || e.SpendHigh != 617 {
		t.Fatalf("all together: %d–%d, %d–%d; hand-worked 1–3, ₱2.06–₱6.17", e.Low, e.High, e.SpendLow, e.SpendHigh)
	}

	n = place(guess(app.TgPlanInput{DailyBudget: 800, NearbyBid: 400}), "nearby", "")
	if n.Low != 2 || n.High != 3 || n.SpendLow != 476 || n.SpendHigh != 714 {
		t.Fatalf("₱4.00 within ₱8.00: %d–%d, %d–%d; hand-worked 2–3, ₱4.76–₱7.14", n.Low, n.High, n.SpendLow, n.SpendHigh)
	}
	n = place(guess(app.TgPlanInput{DailyBudget: 5000, NearbyBid: 90}), "nearby", "")
	if !n.Short || n.High != 0 || n.WeekClicks != 7 {
		t.Fatalf("below the floor: %+v", n)
	}
	// a brand not of the store
	_, err = a.TgEstimate(ctx, sa.branchID, sb.brand, app.TgPlanInput{DailyBudget: 5000, NearbyBid: 250})
	wantCode(t, err, "NOT_FOUND")
	walletClean(t)
}

// The rules and their changes (TG28): the floors in force and coming, the
// places for ads, every change; a floor set higher tells the stores with a
// plan there by a message before it begins; the store does not see who.
func TestTgRules(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	// a country of its own for the test: Singapore, from nothing each run
	_, err := a.DB.Exec(ctx, `DELETE FROM tg_floors WHERE country_code = 'SG'`)
	noErr(t, err)
	_, err = a.SetTgFloor(ctx, admin, app.TgFloorInput{CountryCode: "SG", Kind: "nearby", Floor: 20, MinDaily: 1000, Note: "开始"})
	noErr(t, err)
	s := tgShopAt(t, tgSpot(), 0, nil)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code = 'SG', currency = 'SGD', timezone = 'Asia/Singapore' WHERE id = $1`, s.branchID)
	noErr(t, err)
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 2000, NearbyBid: 30})
	noErr(t, err)
	r, err := a.MerchantTgRules(ctx, s.branchID)
	noErr(t, err)
	if r.Country != "SG" || r.Currency != "SGD" || r.Floors["nearby"] == nil || r.Floors["nearby"].Floor != 20 || r.Floors["search"] != nil {
		t.Fatalf("Singapore's floors: %+v", r)
	}
	if !slices.Equal(r.Slots["nearby"], []int{2, 6, 11, 17, 27, 37, 47, 57}) || !slices.Equal(r.Slots["search"], []int{1, 2, 10, 20, 30, 40, 50, 60}) {
		t.Fatalf("the places of 60: %v", r.Slots)
	}
	if r.Notice != 7 || r.Limits["words"] != 30 || r.Limits["viewer_day"] != 10 {
		t.Fatalf("the limits: %d %v", r.Notice, r.Limits)
	}
	// up: begins in 7 days, the store hears now (its own day and time)
	at := time.Now().Add(8 * 24 * time.Hour).Truncate(time.Minute)
	_, err = a.SetTgFloor(ctx, admin, app.TgFloorInput{CountryCode: "SG", Kind: "nearby", Floor: 25, MinDaily: 1000, StartsAt: &at, Note: "涨价"})
	noErr(t, err)
	r, err = a.MerchantTgRules(ctx, s.branchID)
	noErr(t, err)
	if r.Floors["nearby"].Floor != 20 || len(r.Coming["nearby"]) != 1 || r.Coming["nearby"][0].Floor != 25 || len(r.Log) < 2 ||
		r.Log[0].Floor != 25 || r.Log[0].Note != "涨价" || r.Log[0].By != "" {
		t.Fatalf("a floor to come: %+v", r)
	}
	var notes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'community_store_note' AND (payload->>'branch_id')::bigint = $1
		AND payload->>'text' LIKE $2`, s.branchID, "%“附近的店”的规则，"+at.In(time.FixedZone("SGT", 8*3600)).Format("2006-01-02 15:04")+
		" 起生效：底价 S$0.20 → S$0.25%").Scan(&notes))
	if notes != 1 {
		t.Fatalf("the store's messages of the floor up: %d", notes)
	}
	// down: at once, nobody told
	_, err = a.SetTgFloor(ctx, admin, app.TgFloorInput{CountryCode: "SG", Kind: "nearby", Floor: 15, MinDaily: 1000, Note: "降价"})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'community_store_note' AND (payload->>'branch_id')::bigint = $1
		AND payload->>'text' LIKE '%底价%'`, s.branchID).Scan(&notes))
	if notes != 1 {
		t.Fatalf("a floor down told: %d", notes)
	}
	p, err := a.AdminTgRules(ctx, "SG")
	noErr(t, err)
	if p.Floors["nearby"].Floor != 15 || p.Log[0].Note != "降价" || p.Log[0].By == "" {
		t.Fatalf("the platform's rules: %+v", p.Log[0])
	}
	_, err = a.AdminTgRules(ctx, "sg")
	wantCode(t, err, "VALIDATION")
}
