package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 竞价推广's third batch, its first part (docs/MALL_ADS_DESIGN.md §7.2,
// §7.3, §18.4): ads in the search and in 到店服务, the words a plan buys
// and C from 14 days. The amounts are TG4, TG18, TG19, TG22, TG23 of
// docs/PRICING_CHECK.md §2.2s (TG-S10, TG-S12, TG-S13 here; TG-S11's
// formula in internal/pricing).

// tgItem gives a shop a good of its own, delivered.
func (s *tgShop) item(t *testing.T, name string) int64 {
	t.Helper()
	ctx, a := context.Background(), testApp
	cat, err := a.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "饮品"})
	noErr(t, err)
	id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{Name: name, Price: 9000, CategoryID: cat, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)
	return id
}

// words opens the brand's plan with search words only, or changes it.
func (s *tgShop) words(t *testing.T, budget int64, words ...app.TgWordInput) []app.TgWord {
	t.Helper()
	ctx := context.Background()
	p, err := testApp.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: budget, Words: words})
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1`, s.brand).Scan(&s.plan))
	for _, b := range p.Brands {
		if b.BrandID == s.brand && b.Plan != nil {
			return b.Plan.Words
		}
	}
	t.Fatal("the plan is not on the page")
	return nil
}

func tgWordOf(ws []app.TgWord, term string) app.TgWord {
	for _, w := range ws {
		if w.Term == term {
			return w
		}
	}
	return app.TgWord{}
}

// The places in a search (TG4, TG-S10): the 1st and 2nd, the 10th, then
// every 10th; the k-th only with k ÷ 0.3 results or more and never past
// them:
//
//	3 results none (1 ÷ 0.3 = 3.33 → 4); 4 → 1st; 6 → 1st; 7 → 1st, 2nd
//	(2 ÷ 0.3 = 6.67 → 7); 9 → 1st, 2nd; 10 → and the 10th (3 ÷ 0.3 = 10);
//	19 → three (the 20th is past them); 20 → the 20th too (4 ÷ 0.3 =
//	13.3 → 14 ≤ 20); 30 → 1st, 2nd, 10th, 20th, 30th (5 ÷ 0.3 = 16.7 → 17)
func TestTgSearchPlaces(t *testing.T) {
	for _, c := range []struct {
		n    int
		want []int
	}{{3, nil}, {4, []int{1}}, {6, []int{1}}, {7, []int{1, 2}}, {9, []int{1, 2}}, {10, []int{1, 2, 10}}, {19, []int{1, 2, 10}},
		{20, []int{1, 2, 10, 20}}, {30, []int{1, 2, 10, 20, 30}}} {
		if got := app.TgSearchSlots(c.n); !slices.Equal(got, c.want) {
			t.Fatalf("the places in %d results: %v, want %v", c.n, got, c.want)
		}
	}
}

// The words a plan buys (TG18, TG19): one its own goods or categories
// hold may be bought at once; one holding another store's name never; any
// other waits for the platform, which says yes or no with why; a word the
// platform keeps off is refused at once in every plan, and looked at
// again once it is let go. A word bids at the search's floor (₱2.00) or
// more. The same word in the platform's translations (pearl milk tea for
// 珍珠奶茶) is matched as it.
func TestTgWords(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	spot := tgSpot()
	s := tgShopAt(t, spot, 100, nil)
	o := tgShopAt(t, spot, 200, nil)
	pearl := s.item(t, "珍珠奶茶")
	_, err := a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		VALUES ('item', $1, 'name', 'en', $2, 'Pearl Milk Tea', 'machine', 'x')`, pearl, s.branchID)
	noErr(t, err)
	other := fmt.Sprintf("龙门客栈%d", o.branchID)
	_, err = a.DB.Exec(ctx, `UPDATE brands SET name = $2 WHERE id = $1`, o.brand, other)
	noErr(t, err)

	// below the search's floor, the same word twice
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 5000,
		Words: []app.TgWordInput{{Term: "奶茶", Bid: 150}}})
	wantCode(t, err, "TG_BID_LOW")
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 5000,
		Words: []app.TgWordInput{{Term: "奶茶", Bid: 300}, {Term: " 奶茶 ", Bid: 400}}})
	wantCode(t, err, "TG_WORD_TWICE")
	_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 5000})
	wantCode(t, err, "VALIDATION")

	ws := s.words(t, 5000, app.TgWordInput{Term: "奶茶", Bid: 300}, app.TgWordInput{Term: "火锅", Bid: 300},
		app.TgWordInput{Term: other + " 外卖", Bid: 300}, app.TgWordInput{Term: "珍珠奶茶", Bid: 300}, app.TgWordInput{Term: "Tea", Bid: 300})
	for term, want := range map[string]string{"奶茶": "ok", "火锅": "review", other + " 外卖": "refused", "珍珠奶茶": "ok", "tea": "ok"} {
		if w := tgWordOf(ws, term); w.Status != want {
			t.Fatalf("%s: %+v, want %s", term, w, want)
		}
	}
	if w := tgWordOf(ws, other+" 外卖"); w.Why != "brand" {
		t.Fatalf("another store's name: %+v", w)
	}
	// the platform's translations: another store's 珍珠奶茶 may bring its own
	if w := tgWordOf(ws, "珍珠奶茶"); !slices.Contains(w.Alias, "pearl milk tea") {
		t.Fatalf("the word's translations: %+v", w)
	}
	ideas, err := a.TgWordIdeas(ctx, s.branchID)
	noErr(t, err)
	if !slices.Contains(ideas, "饮品") || !slices.Contains(ideas, "珍珠奶茶") || !slices.Contains(ideas, "tea") {
		t.Fatalf("ideas: %v", ideas)
	}

	// the platform looks: 火锅 waits; no without why is refused
	waiting := func() int64 {
		l, err := a.AdminTgWords(ctx, "review", "PH", "")
		noErr(t, err)
		for _, w := range l.Words {
			if w.PlanID == s.plan && w.Term == "火锅" {
				return w.ID
			}
		}
		return 0
	}
	hot := waiting()
	if hot == 0 {
		t.Fatal("火锅 is not waiting for the platform")
	}
	_, err = a.LookAtTgWord(ctx, admin, hot, false, " ", "")
	wantCode(t, err, "VALIDATION")
	_, err = a.LookAtTgWord(ctx, admin, tgWordOf(ws, other+" 外卖").ID, true, "", "")
	wantCode(t, err, "TG_WORD_KEPT_OFF")
	w, err := a.LookAtTgWord(ctx, admin, hot, true, "", "")
	noErr(t, err)
	if w.Status != "ok" || w.ReviewedBy == "" || waiting() != 0 {
		t.Fatalf("火锅 let through: %+v", w)
	}
	// saved again, the platform's word stands
	ws = s.words(t, 5000, app.TgWordInput{Term: "奶茶", Bid: 300}, app.TgWordInput{Term: "火锅", Bid: 350})
	if w := tgWordOf(ws, "火锅"); w.Status != "ok" || w.Bid != 350 || len(ws) != 2 {
		t.Fatalf("saved again: %+v", ws)
	}
	// kept off: refused at once; let go: looked at again when saved
	banned, err := a.BanTgWord(ctx, admin, "ph", "火锅", "平台暂不开放这个词")
	noErr(t, err)
	_, err = a.BanTgWord(ctx, admin, "PH", "火锅", "again")
	wantCode(t, err, "TG_WORD_BANNED")
	l, err := a.MerchantTgPlans(ctx, s.branchID)
	noErr(t, err)
	if w := tgWordOf(l.Brands[0].Plan.Words, "火锅"); w.Status != "refused" || w.Why != "banned" {
		t.Fatalf("火锅 kept off: %+v", w)
	}
	var id int64
	for _, b := range banned {
		if b.Word == "火锅" && b.Country == "PH" {
			id = b.ID
		}
	}
	_, err = a.UnbanTgWord(ctx, admin, id)
	noErr(t, err)
	ws = s.words(t, 5000, app.TgWordInput{Term: "奶茶", Bid: 300}, app.TgWordInput{Term: "火锅", Bid: 350})
	if w := tgWordOf(ws, "火锅"); w.Status != "review" {
		t.Fatalf("火锅 let go: %+v", w)
	}
	hot = waiting()
	_, err = a.LookAtTgWord(ctx, admin, hot, false, "店里没有火锅", "")
	noErr(t, err)
	ws = s.words(t, 5000, app.TgWordInput{Term: "奶茶", Bid: 300}, app.TgWordInput{Term: "火锅", Bid: 350})
	if w := tgWordOf(ws, "火锅"); w.Status != "refused" || w.Why != "platform" || w.Note != "店里没有火锅" {
		t.Fatalf("火锅 refused by the platform: %+v", w)
	}
	walletClean(t)
}

// The auction in a search (TG4, TG6, TG7, TG18, TG23, TG26, TG-S12): seven
// stores 100 m to 700 m away sell 冰咖啡; H, 800 m away, does not, but buys
// the word 咖啡, which the search 冰咖啡 holds. Seven results: two places,
// the 1st and the 2nd. E 1.00, C 1.00; R 1.20 for a store whose goods
// hold the words typed, 1.00 for H.
//
//	A (1st) 冰咖啡 ₱6.00: 6.00 × 1.20 = 7.20, the best, but it is at the
//	  1st place already: passed over (TG6)
//	H 咖啡 ₱5.00: 5.00 × 1.00 = 5.00; D 冰咖啡 ₱3.00: 3.00 × 1.20 = 3.60;
//	  E 咖啡 ₱2.00: 2.00 × 1.20 = 2.40; F 奶茶 ₱9.00: not what was typed
//	H takes the 1st place, brought in: 3.60 ÷ 1.00 = 3.60 + 0.01 = ₱3.61
//	D the 2nd, its card leaving the 4th (TG7): 2.40 ÷ 1.20 = 2.00 + 0.01 = ₱2.01
//	the list: H (ad), D (ad), A, B, C, E, F, G
//	another order, no browser, or the list without words: no ads here
//	H's ad clicked: ₱3.61 out of its 推广金, booked at the hour (W74)
func TestTgSearchAds(t *testing.T) {
	tgAdsOn(t)
	ctx := context.Background()
	spot := tgSpot()
	var shops []*tgShop
	for i := range 8 {
		s := tgShopAt(t, spot, float64(100*(i+1)), nil)
		if i < 7 {
			s.item(t, "冰咖啡")
		}
		shops = append(shops, s)
	}
	sa, sd, se, sf, sh := shops[0], shops[3], shops[4], shops[5], shops[7]
	for _, s := range []*tgShop{sa, sd, se, sf, sh} {
		s.fund(t, 10000)
	}
	sa.words(t, 10000, app.TgWordInput{Term: "冰咖啡", Bid: 600})
	sd.words(t, 10000, app.TgWordInput{Term: "冰咖啡", Bid: 300})
	se.words(t, 10000, app.TgWordInput{Term: "咖啡", Bid: 200})
	sf.words(t, 10000, app.TgWordInput{Term: "奶茶", Bid: 900})
	// 咖啡 is nothing of H's: the platform lets it through
	hw := sh.words(t, 10000, app.TgWordInput{Term: "咖啡", Bid: 500})
	if hw[0].Status != "review" {
		t.Fatalf("H's word: %+v", hw)
	}
	_, err := testApp.LookAtTgWord(ctx, adminActor(t), hw[0].ID, true, "", "")
	noErr(t, err)

	search := func(q *app.MallQuery) { q.Q = "冰咖啡" }
	order, ads := tgOrder(t, tgMall(t, spot, search), shops)
	if !slices.Equal(order, []int{7, 3, 0, 1, 2, 4, 5, 6}) || len(ads) != 2 {
		t.Fatalf("the search with ads: %v, ads at %v", order, ads)
	}
	for place, want := range map[int]struct {
		term       string
		r, q       int
		bid, price int64
	}{1: {"咖啡", 100, 100, 500, 361}, 2: {"冰咖啡", 120, 120, 300, 201}} {
		kind, term, slot, bid, e, c, r, q, price, ok := testApp.TgCardOf(ads[place])
		if !ok || kind != "search" || term != want.term || slot != place || bid != want.bid || e != 100 || c != 100 || r != want.r || q != want.q ||
			price != want.price {
			t.Fatalf("the ad at %d: %s %q %d %d E%d C%d R%d q%d %d", place, kind, term, slot, bid, e, c, r, q, price)
		}
	}
	// no ads in another order, for search engines, or a search nobody bought
	for name, mod := range map[string]func(*app.MallQuery){
		"nearest first":      func(q *app.MallQuery) { q.Q, q.Sort = "冰咖啡", "distance" },
		"for search engines": func(q *app.MallQuery) { q.Q, q.Ads = "冰咖啡", false },
		"another search":     func(q *app.MallQuery) { q.Q = "热可可" },
		"附近的店":               nil,
	} {
		for _, c := range tgMall(t, spot, mod) {
			if c.Ad != nil {
				t.Fatalf("%s: an ad on %s", name, c.Slug)
			}
		}
	}
	if order, _ := tgOrder(t, tgMall(t, spot, func(q *app.MallQuery) { q.Q, q.Ads = "冰咖啡", false }), shops); !slices.Equal(order, []int{0, 1, 2, 3, 4, 5, 6}) {
		t.Fatalf("the search without ads: %v", order)
	}

	r := tgClick(t, ads[1], app.TgClickInput{})
	if !r.Counted || !r.Charged {
		t.Fatalf("H's ad clicked: %+v", r)
	}
	if cs := sh.clicks(t); len(cs) != 1 || cs[0].Kind != "search" || cs[0].Term != "咖啡" || cs[0].Price != 361 || cs[0].R != 100 {
		t.Fatalf("H's click: %+v", cs)
	}
	tgBookHour(t, sh.merchantID)
	if w := sh.wallet(t); w.Balance != 10000-361 || w.Pending != 0 {
		t.Fatalf("H's 推广金 after the hour: %+v", w)
	}
	walletClean(t)
}

// C from the last 14 days (TG22, TG-S13): two plans of one city, A shown
// 800 times and clicked 40 (5 more of its own people's, left out), B shown
// 1,700 and clicked 60; the city 100 of 2,500 = 4%. A: 1.19, B: 0.90
// (TG-S11). Worked once a UTC day. In a search of the four stores of the
// city that sell 冰咖啡 (one place, the 1st), A is 1st already: passed over;
// B takes it with q = 1.00 × 0.90 × 1.20 = 1.08, nobody next: the floor
// ₱2.00.
func TestTgRates(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	var shops []*tgShop
	city := uniq("城")
	for i := range 4 {
		s := tgShopAt(t, spot, float64(100*(i+1)), nil)
		_, err := a.DB.Exec(ctx, `UPDATE branches SET city = $2 WHERE id = $1`, s.branchID, city)
		noErr(t, err)
		s.item(t, "冰咖啡")
		shops = append(shops, s)
	}
	sa, sb := shops[0], shops[1]
	for _, s := range []*tgShop{sa, sb} {
		s.fund(t, 10000)
		s.words(t, 10000, app.TgWordInput{Term: "冰咖啡", Bid: 300})
	}
	add := func(s *tgShop, shows, clicks int, reason string) {
		_, err := a.DB.Exec(ctx, `INSERT INTO tg_shows (plan_id, kind, term, day, shows) VALUES ($1, 'search', '冰咖啡', current_date - 3, $2)
			ON CONFLICT (plan_id, kind, term, day) DO UPDATE SET shows = tg_shows.shows + EXCLUDED.shows`, s.plan, shows)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `INSERT INTO tg_clicks (plan_id, merchant_id, branch_id, brand_id, currency, kind, term, slot, bid, q_e, q_c, q_r,
				quality, floor, price, charged, reason, day, viewer, nonce, shown_at)
			SELECT $1, $2, $3, $4, 'PHP', 'search', '冰咖啡', 1, 300, 100, 100, 120, 120, 200, 200, false, $6, current_date - 3,
				'v' || g, $7 || g, now() - interval '3 days' FROM generate_series(1, $5) g`,
			s.plan, s.merchantID, s.branchID, s.brand, clicks, reason, uniq("n"))
		noErr(t, err)
	}
	add(sa, 800, 40, "again")
	add(sa, 0, 5, "staff")
	add(sb, 1700, 60, "again")
	_, err := a.DB.Exec(ctx, `UPDATE tg_setup SET rates_on = NULL`)
	noErr(t, err)
	noErr(t, a.TgRates(ctx))
	cOf := func(s *tgShop) (c int, clicks, shows, cityClicks, cityShows int64) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT c, clicks, shows, city_clicks, city_shows FROM tg_rates WHERE plan_id = $1 AND kind = 'search'`,
			s.plan).Scan(&c, &clicks, &shows, &cityClicks, &cityShows))
		return
	}
	if c, cl, sh, cc, cs := cOf(sa); c != 119 || cl != 40 || sh != 800 || cc != 100 || cs != 2500 {
		t.Fatalf("A's C: %d (%d of %d; the city %d of %d)", c, cl, sh, cc, cs)
	}
	if c, _, _, _, _ := cOf(sb); c != 90 {
		t.Fatalf("B's C: %d", c)
	}
	p, err := a.MerchantTgPlans(ctx, sa.branchID)
	noErr(t, err)
	if p.Brands[0].Plan.C["search"] != 119 {
		t.Fatalf("A's page: %+v", p.Brands[0].Plan.C)
	}
	// once a day: more clicks today change nothing until tomorrow
	add(sa, 0, 50, "again")
	noErr(t, a.TgRates(ctx))
	if c, _, _, _, _ := cOf(sa); c != 119 {
		t.Fatalf("worked twice in a day: %d", c)
	}
	order, ads := tgOrder(t, tgMall(t, spot, func(q *app.MallQuery) { q.Q = "冰咖啡" }), shops)
	if !slices.Equal(order, []int{1, 0, 2, 3}) || len(ads) != 1 {
		t.Fatalf("the search: %v, ads at %v", order, ads)
	}
	if _, _, _, _, e, c, r, q, price, ok := a.TgCardOf(ads[1]); !ok || e != 100 || c != 90 || r != 120 || q != 108 || price != 200 {
		t.Fatalf("B's card: E%d C%d R%d q%d %d", e, c, r, q, price)
	}
	walletClean(t)
}

// The auction in 到店服务 (TG1, §5.1, §18.4): five massage stores 100 m to
// 500 m from the customer, nearest first; one place, the 2nd. A store bids
// with its main brand's plan; R by how far (1.10 within 2 km).
//
//	C (3rd) ₱2.00: 2.00 × 1.10 = 2.20; E (5th) ₱1.50: 1.65
//	C takes the 2nd place: 1.65 ÷ 1.10 = 1.50 + 0.01 = ₱1.51
//	the list: A, C (ad), B, D, E; without a spot, or ads off: A to E
func TestTgServiceAds(t *testing.T) {
	tgAdsOn(t)
	ctx, a := context.Background(), testApp
	spot := tgSpot()
	type shop struct {
		*massageShop
		brand, plan int64
		owner       *app.User
	}
	var shops []*shop
	for i := range 5 {
		m := newMassageShop(t)
		_, err := a.DB.Exec(ctx, `UPDATE branches SET business_type = 'massage', country_code = 'PH', currency = 'PHP', lat = $2, lng = $3,
			mall_listed = true, mall_hidden = false, opened_at = now() WHERE id = $1`, m.branchID, spot[0]+float64(100*(i+1))/111320.0, spot[1])
		noErr(t, err)
		s := &shop{massageShop: m, owner: hireOwner(t, m.store)}
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id = $1 AND is_main`, m.branchID).Scan(&s.brand))
		shops = append(shops, s)
	}
	list := func(ads bool) (slugs []string, ad map[int]string) {
		l, err := a.MallServices(ctx, app.MallServiceQuery{At: &spot, Industry: "massage", Lang: "zh", Ads: ads})
		noErr(t, err)
		ad = map[int]string{}
		for i, c := range l.Stores {
			slugs = append(slugs, c.Slug)
			if c.Ad != nil {
				ad[i+1] = c.Ad.Token
			}
		}
		return
	}
	slugs, _ := list(true)
	if len(slugs) != 5 {
		t.Fatalf("the five stores in 到店服务: %v", slugs)
	}
	for k, bid := range map[int]int64{2: 200, 4: 150} {
		s := shops[k]
		var mid int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, s.branchID).Scan(&mid))
		_, err := a.RecordTgReceipt(ctx, adminActor(t), mid, app.TgReceiptInput{Currency: "PHP", Amount: 10000, Method: "现金", Note: "业务员当面收"}, uniq("r"))
		noErr(t, err)
		_, err = a.SaveTgPlan(ctx, s.owner, s.branchID, s.brand, app.TgPlanInput{Active: true, DailyBudget: 5000, ServicesBid: bid})
		noErr(t, err)
	}
	slugs, ad := list(true)
	want := []string{shops[0].slug, shops[2].slug, shops[1].slug, shops[3].slug, shops[4].slug}
	if !slices.Equal(slugs, want) || len(ad) != 1 {
		t.Fatalf("到店服务 with ads: %v, ads at %v", slugs, ad)
	}
	kind, _, slot, bid, _, _, r, q, price, ok := a.TgCardOf(ad[2])
	if !ok || kind != "services" || slot != 2 || bid != 200 || r != 110 || q != 110 || price != 151 {
		t.Fatalf("C's card: %s %d %d R%d q%d %d", kind, slot, bid, r, q, price)
	}
	if slugs, ad := list(false); len(ad) != 0 || slugs[1] != shops[1].slug {
		t.Fatalf("no browser: %v %v", slugs, ad)
	}
	walletClean(t)
}
