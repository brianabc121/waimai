package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 广场分类信息的竞价推广, the first batch (docs/LISTING_ADS_DESIGN.md §5–§8,
// TG63–TG104): stores promote their homes and their entries of the
// directory with the mall's auction and the mall's 推广金. No order's money
// is touched (TG104): an ad only moves a card; its click is paid from the
// 推广金 in the hour's one tg_charge (W74, B-S100).

// tgChannelHere turns a channel's ads on in a test country, its floor and
// a store's least day as given (the Philippines' are the migration's).
func tgChannelHere(t *testing.T, cc, channel string, floor, least int64) {
	t.Helper()
	tgAdsOn(t)
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note)
		VALUES ($1, $2, 'PHP', $3, $4, now() - interval '1 minute', 'test')`, cc, channel, floor, least)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO tg_channels (country_code, channel, enabled) VALUES ($1, $2, true)
		ON CONFLICT (country_code, channel) DO UPDATE SET enabled = true`, cc, channel)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_channels WHERE country_code = $1`, cc)
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_floors WHERE country_code = $1`, cc)
	})
}

// tgAgency is a store of its own merchant in a city of homes: its owner,
// its main brand, 推广金 the platform got itself.
type tgAgency struct {
	s        *store
	owner    *app.User
	brand    int64
	merchant int64
}

func (h *homesCity) tgAgency(t *testing.T, dLat float64, fund int64) *tgAgency {
	t.Helper()
	ctx := context.Background()
	g := &tgAgency{s: newStore(t, false)}
	h.p.in(t, g.s, dLat)
	g.owner, g.brand = hireOwner(t, g.s), mainBrand(t, g.s.branchID)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, g.s.branchID).Scan(&g.merchant))
	if fund > 0 {
		_, err := testApp.RecordTgReceipt(ctx, adminActor(t), g.merchant, app.TgReceiptInput{Currency: "PHP", Amount: fund, Method: "现金",
			Note: "业务员当面收"}, uniq("r"))
		noErr(t, err)
	}
	return g
}

// tgHome is a flat the agency lets: beds and the rent as said, listed so
// many days ago (the newest first in the list), as complete as the score
// asked (100, 80, 70 or 45, TG84), its license checked and C as given.
func (g *tgAgency) home(t *testing.T, h *homesCity, beds int, rent int64, daysAgo int, complete, c int) (string, int64) {
	t.Helper()
	ctx := context.Background()
	in := h.storeHomeIn(t)
	photos := make([]app.PostPhoto, 3)
	for i := range photos {
		url, err := testApp.AddImage(ctx, app.UploadActor{Type: "staff"}, g.s.branchID, marketPic(t))
		noErr(t, err)
		photos[i] = app.PostPhoto{URL: url, W: 90, H: 80}
	}
	in.Photos, in.Beds, in.Price, in.Lat = photos, beds, rent, h.p.lat+0.001*float64(daysAgo%7)
	out, err := testApp.CreateStoreHouse(ctx, g.s.branchID, g.owner.ID, in, uniq("k"))
	noErr(t, err)
	id, status, _ := houseRow(t, out.Code)
	if status != "published" {
		t.Fatalf("the agency's home is %s", status)
	}
	// the table of TG84: 100 all; 80 no video, nobody said "the same"; 70
	// nor its floor; 45 nor all of 签之前要知道的, and 4 photos
	photosN, video, floor, said, seen := 8, true, "high", true, 1
	switch complete {
	case 80:
		video, seen = false, 0
	case 70:
		video, seen, floor = false, 0, ""
	case 45:
		video, seen, floor, said, photosN = false, 0, "", false, 4
	}
	fees := `{"assoc": {"how": "in"}, "utilities": {"how": "meter"}, "internet": {"how": "has"}, "parking": {"how": "none"},
		"agent_fee": {"how": "months", "tenths": 5}}`
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET photos = (SELECT jsonb_agg(x.photos->0) FROM house_listings x, generate_series(1, $2) WHERE x.id = $1),
			videos = CASE WHEN $3 THEN '[{"id": 1, "name": "tour"}]'::jsonb ELSE '[]'::jsonb END, floor_band = $4, floor = NULL, fees = $5::jsonb,
			min_months = CASE WHEN $6 THEN 6 END, pets = CASE WHEN $6 THEN 'no' ELSE '' END, cook = CASE WHEN $6 THEN 'electric' ELSE '' END,
			seen_same = $7, first_published_at = now() - make_interval(days => $8), created_at = now() - make_interval(days => $8)
		WHERE id = $1`, id, photosN, video, floor, fees, said, seen, daysAgo)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO house_licenses (brand_id, number, checked_at) VALUES ($1, 'REB 7788', now())
		ON CONFLICT (brand_id) WHERE brand_id IS NOT NULL DO UPDATE SET checked_at = now()`, g.brand)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO tg_item_rates (target_kind, target_id, clicks, shows, city_clicks, city_shows, c, day)
		VALUES ('house', $1, 0, 0, 0, 0, $2, (now() AT TIME ZONE 'UTC')::date)
		ON CONFLICT (target_kind, target_id) DO UPDATE SET c = EXCLUDED.c, day = EXCLUDED.day`, id, c)
	noErr(t, err)
	return out.Code, id
}

// plan opens the brand's homes plan: a bid to rent at, a day's budget.
func (g *tgAgency) plan(t *testing.T, rent, budget int64) *app.TgChannelPage {
	t.Helper()
	p, err := testApp.SaveTgChannelPlan(context.Background(), g.owner, g.s.branchID, "homes", g.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: budget, Bids: map[string]int64{"homes_rent": rent}})
	noErr(t, err)
	return p
}

// codes are the cards' codes, and which of them are ads (by code, the price
// its token pays).
func houseCodes(page *app.HousePage) (codes []string, ads map[string]*app.ListingAd) {
	ads = map[string]*app.ListingAd{}
	for _, h := range page.Homes {
		codes = append(codes, h.Code)
		if h.Ad != nil {
			ads[h.Code] = h.Ad
		}
	}
	return
}

// TG-S18, TG-S20, TG-S22 in a list of homes to rent (docs/LISTING_ADS_DESIGN.md
// §7.4, §13.1): 12 homes fit the filters (1–2 bedrooms, ₱15,000–45,000), so
// the 2nd and 6th places; the homes floor ₱2.00.
//
//	嘉华 (₱6.00): three homes of q 1.2 × 1.04 → 1.25, 1.1 × 1.00 = 1.10,
//	  1.0 × 0.95 = 0.95; it bids with the 1.25 one only (TG88): 7.50
//	王府 (₱4.50): 1.1 × 1.20 = 1.32 → 5.94
//	安居 (₱5.00): 1.0 × 0.90 = 0.90 → 4.50, no place left
//	阿杰 (₱3.00): 0.8 × 0.80 = 0.64 → 1.92, below the floor
//	宏达 (₱5.00): a 3-bedroom ₱52,000 one, 1.2 × 1.03 → 1.24 = 6.20: not
//	  in the list, never bids (TG68)
//
// 嘉华 takes the 2nd place and pays 5.94 ÷ 1.25 = 4.752 → 4.76 + 0.01 =
// ₱4.77 (not by its own 1.10 one: 5.29, TG-S20; nor by 宏达's: 4.97,
// TG-S22); 王府 the 6th, 4.50 ÷ 1.32 = 3.4091 → 3.41 + 0.01 = ₱3.42.
func TestTgHomesList(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	jia := h.tgAgency(t, 0.001, 100000)
	wang := h.tgAgency(t, 0.002, 100000)
	an := h.tgAgency(t, 0.003, 100000)
	jie := h.tgAgency(t, 0.004, 100000)
	hong := h.tgAgency(t, 0.005, 100000)
	filler := h.tgAgency(t, 0.006, 0)
	var natural []string
	for i := range 6 { // the newest six, of a store with no plan
		code, _ := filler.home(t, h, 1, 2000000+int64(i)*100000, i, 100, 100)
		natural = append(natural, code)
	}
	j1, j1id := jia.home(t, h, 1, 3800000, 10, 100, 104)
	j2, _ := jia.home(t, h, 2, 3900000, 11, 80, 100)
	j3, _ := jia.home(t, h, 2, 4000000, 12, 70, 95)
	w1, w1id := wang.home(t, h, 1, 3500000, 13, 80, 120)
	a1, _ := an.home(t, h, 2, 4200000, 14, 70, 90)
	k1, _ := jie.home(t, h, 1, 1800000, 15, 45, 80)
	hong.home(t, h, 3, 5200000, 9, 100, 103) // not in the filters
	natural = append(natural, j1, j2, j3, w1, a1, k1)

	q := app.HouseQuery{PlazaID: plazaOf(t, h.s), Beds: []int{1, 2}, MinPrice: 1500000, MaxPrice: 4500000, Ads: true}
	plain := q
	plain.Ads = false
	// no plan yet: no ads, the order as it always was
	page, err := a.Houses(ctx, q)
	noErr(t, err)
	if codes, ads := houseCodes(page); !slices.Equal(codes, natural) || len(ads) != 0 || page.Total != 12 {
		t.Fatalf("no plans: %v %v (total %d), want %v", codes, ads, page.Total, natural)
	}
	// a bid below the floor is refused, a budget below the least too
	_, err = a.SaveTgChannelPlan(ctx, jia.owner, jia.s.branchID, "homes", jia.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 30000, Bids: map[string]int64{"homes_rent": 150}})
	wantCode(t, err, "TG_BID_LOW")
	_, err = a.SaveTgChannelPlan(ctx, jia.owner, jia.s.branchID, "homes", jia.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 4000, Bids: map[string]int64{"homes_rent": 600}})
	wantCode(t, err, "TG_BUDGET_LOW")
	_, err = a.SaveTgChannelPlan(ctx, jia.owner, jia.s.branchID, "homes", jia.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 30000, Bids: map[string]int64{"yp": 600}})
	wantCode(t, err, "TG_KIND")
	jia.plan(t, 600, 30000)
	wang.plan(t, 450, 30000)
	an.plan(t, 500, 30000)
	jie.plan(t, 300, 30000)
	hong.plan(t, 500, 30000)

	page, err = a.Houses(ctx, q)
	noErr(t, err)
	codes, ads := houseCodes(page)
	if len(codes) != 12 || codes[1] != j1 || codes[5] != w1 || len(ads) != 2 || ads[j1] == nil || ads[w1] == nil {
		t.Fatalf("TG-S18 the places: %v, ads %v", codes, ads)
	}
	if ads[j1].Kind != "homes_rent" || ads[j1].By == "" {
		t.Fatalf("TG-S18 the ad: %+v", ads[j1])
	}
	// TG100: the ads taken out, the natural order is the same
	rest := slices.DeleteFunc(slices.Clone(codes), func(c string) bool { return ads[c] != nil })
	want := slices.DeleteFunc(slices.Clone(natural), func(c string) bool { return c == j1 || c == w1 })
	if !slices.Equal(rest, want) {
		t.Fatalf("TG100 the natural order %v, want %v", rest, want)
	}
	// the prices signed: 4.77 and 3.42 (a click charges them)
	r := tgClick(t, ads[j1].Token, app.TgClickInput{})
	r2 := tgClick(t, ads[w1].Token, app.TgClickInput{})
	if !r.Charged || !r2.Charged {
		t.Fatalf("TG-S18 the clicks %+v %+v", r, r2)
	}
	var price, price2 int64
	var target string
	var tid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT price, channel || ':' || target_kind, target_id FROM tg_clicks WHERE merchant_id = $1`, jia.merchant).
		Scan(&price, &target, &tid))
	noErr(t, a.DB.QueryRow(ctx, `SELECT price FROM tg_clicks WHERE merchant_id = $1`, wang.merchant).Scan(&price2))
	if price != 477 || price2 != 342 || target != "homes:house" || tid != j1id {
		t.Fatalf("TG-S18 嘉华 pays %d (%s %d), hand-worked 4.77; 王府 %d, hand-worked 3.42", price, target, tid, price2)
	}
	// the same person again on the same home within 24 hours: not charged (TG90)
	dev := uniq("dev")
	for i := range 2 {
		p, err := a.Houses(ctx, q)
		noErr(t, err)
		_, x := houseCodes(p)
		if r := tgClick(t, x[w1].Token, app.TgClickInput{Device: dev}); r.Charged != (i == 0) {
			t.Fatalf("TG90 the same home, click %d: %+v", i+1, r)
		}
	}
	var again int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_clicks WHERE target_kind = 'house' AND target_id = $1 AND reason = 'again'`, w1id).Scan(&again))
	if again != 1 {
		t.Fatalf("TG90 again: %d", again)
	}

	// the reader's own order (TG64), the far ones, the first HTML: no ads
	for _, x := range []app.HouseQuery{func() app.HouseQuery { y := q; y.Sort = "price_asc"; return y }(),
		func() app.HouseQuery { y := q; y.Sort = "near"; return y }(), plain} {
		p, err := a.Houses(ctx, x)
		noErr(t, err)
		if _, ads := houseCodes(p); len(ads) != 0 {
			t.Fatalf("TG64 sort %q ads %v: %v", x.Sort, x.Ads, ads)
		}
	}
	// the channel off in the country (TG73): no ads, and a card shown
	// before is not charged
	_, err = a.DB.Exec(ctx, `UPDATE tg_channels SET enabled = false WHERE country_code = $1`, h.p.cc)
	noErr(t, err)
	if p, err := a.Houses(ctx, q); err != nil || len(func() map[string]*app.ListingAd { _, x := houseCodes(p); return x }()) != 0 {
		t.Fatalf("TG73 the channel off: %v", err)
	}
	if r := tgClick(t, ads[j1].Token, app.TgClickInput{}); r.Charged {
		t.Fatalf("TG73 a card of before: %+v", r)
	}
	_, err = a.DB.Exec(ctx, `UPDATE tg_channels SET enabled = true WHERE country_code = $1`, h.p.cc)
	noErr(t, err)

	// an agent's license no longer checked (TG75): 嘉华 out, 王府 at the
	// 2nd, 安居 at the 6th; 王府 now pays by 安居: 4.50 ÷ 1.32 → 3.42
	_, err = a.DB.Exec(ctx, `UPDATE house_licenses SET checked_at = now() - interval '400 days' WHERE brand_id = $1`, jia.brand)
	noErr(t, err)
	page, err = a.Houses(ctx, q)
	noErr(t, err)
	codes, ads = houseCodes(page)
	if codes[1] != w1 || codes[5] != a1 || len(ads) != 2 {
		t.Fatalf("TG75 without the license: %v %v", codes, ads)
	}
	// the store's page reads why (license) and what each lacks
	ch, err := a.MerchantTgChannel(ctx, jia.s.branchID, "homes")
	noErr(t, err)
	if len(ch.Items) != 3 || ch.Items[0].Why != "license" || ch.Items[0].Can || ch.Floor == nil || ch.Floor.Floor != 200 || !ch.On ||
		ch.Suggest["homes_rent"] < 200 {
		t.Fatalf("the store's page: %+v", ch)
	}
	// TG84: its second home was 80 (no video, nobody said "the same"), the
	// license not checked any more takes 20 off: 60 → E 1.0
	for _, it := range ch.Items {
		if it.Code == j2 && (it.Complete.Score != 60 || len(it.Complete.Missing) != 3 || it.E != 100) {
			t.Fatalf("TG84 嘉华's second: %+v", it)
		}
	}
	// a plan of only those picked: 王府 picks none of its own → refused;
	// another's home → TG_ITEM
	_, err = a.SaveTgChannelPlan(ctx, wang.owner, wang.s.branchID, "homes", wang.brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: 30000, Bids: map[string]int64{"homes_rent": 450}, ItemsMode: "picked", Items: []string{j1}})
	wantCode(t, err, "TG_ITEM")
	_, err = a.StopTgChannelPlan(ctx, wang.owner, wang.s.branchID, "homes", wang.brand)
	noErr(t, err)
	page, err = a.Houses(ctx, q)
	noErr(t, err)
	if codes, ads = houseCodes(page); codes[1] != a1 || ads[w1] != nil {
		t.Fatalf("王府 stopped: %v %v", codes, ads)
	}
	// the mall's plans stay the mall's: 嘉华's homes plan is no plan of the mall
	mall, err := a.MerchantTgPlans(ctx, jia.s.branchID)
	noErr(t, err)
	for _, b := range mall.Brands {
		if b.Plan != nil {
			t.Fatalf("the mall reads a homes plan: %+v", b.Plan)
		}
	}
	tgBookHour(t, jia.merchant, wang.merchant)
	walletClean(t)
}

// Each page has its own auction (TG67): the second page's ads are of what
// is from it on, never one the first page showed as an ad.
func TestTgHomesPages(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	jia := h.tgAgency(t, 0.001, 100000)
	filler := h.tgAgency(t, 0.006, 0)
	for i := range 30 {
		filler.home(t, h, 1, 2000000, i, 100, 100)
	}
	j1, _ := jia.home(t, h, 1, 3800000, 40, 100, 100)
	j2, _ := jia.home(t, h, 1, 3800000, 41, 90, 100)
	jia.plan(t, 600, 30000)
	q := app.HouseQuery{PlazaID: plazaOf(t, h.s), Ads: true}
	page, err := a.Houses(ctx, q)
	noErr(t, err)
	codes, ads := houseCodes(page)
	// one promoter one ad a page (TG66): of 嘉华's two, the first (the same q, the earlier)
	if len(codes) != 21 || codes[1] != j1 || len(ads) != 1 {
		t.Fatalf("page 1: %d %v %v", len(codes), codes, ads)
	}
	// the ad came from further down: 21 cards, yet the next page starts at the 21st
	if !page.More || page.Next != 20 || page.Total != 32 {
		t.Fatalf("page 1 ends: more %v next %d total %d", page.More, page.Next, page.Total)
	}
	q.Offset, q.Seen = page.Next, []string{j1}
	page, err = a.Houses(ctx, q)
	noErr(t, err)
	codes, ads = houseCodes(page)
	if codes[1] != j2 || ads[j2] == nil || ads[j1] != nil {
		t.Fatalf("page 2: %v %v", codes, ads)
	}
	if page.More || page.Next != 32 {
		t.Fatalf("page 2 ends: more %v next %d", page.More, page.Next)
	}
}

// The directory (§5.1, §6.3): a category's list by 离我近 shows a store's
// entry at the 2nd place; one of a category that may not be promoted never;
// one looked at first only once the platform passed its license.
func TestTgYpList(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := ypCity(t)
	tgChannelHere(t, c.p.cc, "yp", 100, 5000)
	var entries []*app.StoreYp
	var owners []*app.User
	var merchants []int64
	for i := range 6 {
		s := newStore(t, false)
		c.p.in(t, s, 0.002*float64(i+1))
		_, err := a.DB.Exec(ctx, `UPDATE branches SET business_type='full', phone=$2, name=$3 WHERE id=$1`, s.branchID, ypNumber(),
			fmt.Sprintf("川菜馆 %d %s", i, wordOf("s", 4)))
		noErr(t, err)
		page, err := a.StoreYps(ctx, s.branchID)
		noErr(t, err)
		for _, e := range page.Entries {
			if e.Auto {
				entries = append(entries, e)
			}
		}
		owners = append(owners, hireOwner(t, s))
		var m int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, s.branchID).Scan(&m))
		merchants = append(merchants, m)
		if i == 0 {
			// the farthest from the reader: complete enough, a plan
			_, err := a.DB.Exec(ctx, `UPDATE yp_entries SET price_note = '人均 ₱350', intro = $2, langs = '{zh,en}' WHERE code = $1`, lastOf(entries).Code,
				"正宗川菜，水煮鱼、麻婆豆腐、回锅肉都是招牌，可以订包间，中午有套餐。")
			noErr(t, err)
			_, err = a.RecordTgReceipt(ctx, adminActor(t), m, app.TgReceiptInput{Currency: "PHP", Amount: 50000, Method: "现金", Note: "业务员当面收"}, uniq("r"))
			noErr(t, err)
			_, err = a.SaveTgChannelPlan(ctx, owners[i], s.branchID, "yp", mainBrand(t, s.branchID),
				app.TgChannelPlanInput{Active: true, DailyBudget: 10000, Bids: map[string]int64{"yp": 300}})
			noErr(t, err)
		}
	}
	ad := entries[0]
	q := app.YpQuery{PlazaID: c.plaza, At: &c.at, Category: ad.Category, Ads: true}
	list, err := a.YpEntries(ctx, q)
	noErr(t, err)
	at := -1
	for i, e := range list.Entries {
		if e.Ad != nil {
			if e.Code != ad.Code || at >= 0 {
				t.Fatalf("an ad of another: %+v", e)
			}
			at = i
		}
	}
	// the farthest of six, natural 6th: at the 2nd place
	if at != 1 || len(list.Entries) != 6 || list.Next != 6 {
		t.Fatalf("the ad at %d of %d, next %d", at, len(list.Entries), list.Next)
	}
	// 推荐多 and 最新登记: no ads (TG63)
	for _, s := range []string{"rec", "new"} {
		x := q
		x.Sort = s
		l, err := a.YpEntries(ctx, x)
		noErr(t, err)
		for _, e := range l.Entries {
			if e.Ad != nil {
				t.Fatalf("sort %s shows an ad", s)
			}
		}
	}
	// the category may not be promoted: none; looked at first: none until passed
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT category_id FROM yp_entries WHERE code = $1`, ad.Code).Scan(&cat))
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_cat_rules WHERE channel = 'yp' AND category_id = $1`, cat)
	})
	for _, rule := range []string{"no", "review"} {
		_, err = a.SetTgCatRule(ctx, adminActor(t), app.TgCatRule{Channel: "yp", CategoryID: cat, Rule: rule, Note: "test"})
		noErr(t, err)
		l, err := a.YpEntries(ctx, q)
		noErr(t, err)
		for _, e := range l.Entries {
			if e.Ad != nil {
				t.Fatalf("rule %s shows an ad", rule)
			}
		}
	}
	last := 0
	var bid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT branch_id FROM yp_entries WHERE code = $1`, ad.Code).Scan(&bid))
	ch, err := a.MerchantTgChannel(ctx, bid, "yp")
	noErr(t, err)
	if len(ch.Items) != 1 || ch.Items[0].Why != "review" {
		t.Fatalf("the store's page: %+v", ch.Items)
	}
	proof, err := a.AddFeeFile(ctx, "proof", bid, owners[last].ID, app.Upload{Data: jpegBytes(t, 40, 40)})
	noErr(t, err)
	_, err = a.AskTgReview(ctx, owners[last], bid, app.TgReviewAsk{Code: ad.Code, Files: []int64{proof}, Note: "营业执照"})
	noErr(t, err)
	_, err = a.AskTgReview(ctx, owners[last], bid, app.TgReviewAsk{Code: ad.Code, Files: []int64{proof}})
	wantCode(t, err, "TG_REVIEW_ASKED")
	asks, err := a.AdminTgReviews(ctx, "asked", 0)
	noErr(t, err)
	var rid int64
	for _, v := range asks.Reviews {
		if v.Code == ad.Code {
			rid = v.ID
		}
	}
	if rid == 0 {
		t.Fatal("the ask is not on the platform's list")
	}
	_, err = a.DecideTgReview(ctx, adminActor(t), rid, true, "")
	noErr(t, err)
	_, err = a.DecideTgReview(ctx, adminActor(t), rid, false, "再看一次")
	wantCode(t, err, "TG_DECIDED")
	l, err := a.YpEntries(ctx, q)
	noErr(t, err)
	if len(l.Entries) < 2 || l.Entries[1].Code != ad.Code || l.Entries[1].Ad == nil {
		t.Fatalf("passed, the ad is back: %+v", l.Entries)
	}
	if r := tgClick(t, l.Entries[1].Ad.Token, app.TgClickInput{}); !r.Charged {
		t.Fatalf("a click on the directory's ad: %+v", r)
	}
	tgBookHour(t, merchants[last])
	walletClean(t)
}

// lastOf is the last entry.
func lastOf(list []*app.StoreYp) *app.StoreYp { return list[len(list)-1] }

// The platform's page of the directory's rules (§6.3): every category, with
// its names for the page and its parent for the tree, remittance not promoted.
func TestTgCatRulesPage(t *testing.T) {
	need(t)
	rules, err := testApp.AdminTgCatRules(context.Background())
	noErr(t, err)
	seen := map[string]app.TgCatRule{}
	for _, r := range rules {
		seen[r.Slug] = r
	}
	rem, visa := seen["remittance"], seen["visa"]
	if rem.Rule != "no" || visa.Rule != "review" || len(rem.Names) < 2 || !strings.Contains(string(rem.Names), "zh") {
		t.Fatalf("remittance %+v, visa %+v", rem, visa)
	}
	if rem.ParentID == 0 {
		t.Fatalf("remittance has no parent: %+v", rem)
	}
}
