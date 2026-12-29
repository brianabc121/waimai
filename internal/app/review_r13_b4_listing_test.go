package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The R13 review's fixes of 推广 in 房屋, 黄页 and 招聘 (batch 4, the B50c
// items of docs/reviews/R13-bea0966.md §7.4). TG-S32 of
// docs/PRICING_CHECK.md §4 is worked by hand here.

// second gives the agency's store a second brand and moves the home there,
// its license checked for that brand too.
func (g *tgAgency) second(t *testing.T, home int64) int64 {
	t.Helper()
	ctx := context.Background()
	br, err := testApp.CreateBrand(ctx, g.s.branchID, app.Actor{Type: "staff", ID: g.owner.ID},
		app.BrandInput{Name: "二号房产 " + wordOf("b", 4), Code: brandCode("HB"), Delivery: true})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_listings SET brand_id = $2 WHERE id = $1`, home, br.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO house_licenses (brand_id, number, checked_at) VALUES ($1, 'REB 9900', now())`, br.ID)
	noErr(t, err)
	return br.ID
}

// planOf is plan for another brand of the store.
func (g *tgAgency) planOf(t *testing.T, brand, rent, budget int64) {
	t.Helper()
	_, err := testApp.SaveTgChannelPlan(context.Background(), g.owner, g.s.branchID, "homes", brand,
		app.TgChannelPlanInput{Active: true, DailyBudget: budget, Bids: map[string]int64{"homes_rent": rent}})
	noErr(t, err)
}

// oneAd is the only ad of the homes for rent: its code and what a click on
// it would pay.
func oneAd(t *testing.T, h *homesCity) (string, int64) {
	t.Helper()
	page, err := testApp.Houses(context.Background(), app.HouseQuery{PlazaID: plazaOf(t, h.s), Ads: true})
	noErr(t, err)
	_, ads := houseCodes(page)
	if len(ads) > 1 {
		t.Fatalf("one promoter, one ad: %v", ads)
	}
	for code, ad := range ads {
		_, _, _, _, _, _, _, _, price, ok := testApp.TgCardOf(ad.Token)
		if !ok {
			t.Fatal("the ad's token does not read")
		}
		return code, price
	}
	return "", 0
}

// B50c-4, TG-S32: what a merchant may not bid with is put aside before the
// best of its listings is taken, not after. The homes floor ₱2.00.
//
//	one: the brand 一 bids ₱2.00 with a home of q 1.0 × 0.95 = 0.95: 1.90,
//	  below the floor; its brand 二 ₱3.00 with one of 1.0 × 0.90 = 0.90:
//	  2.70. 二's shows, alone: the floor, ₱2.00
//	two: the 推广金 is ₱5.00. 一 bids ₱6.00, which it could not pay; 二's
//	  ₱3.00 it can: 二's shows
//	a person: two 推一推 of the same q as one: the second shows
func TestR13TgBestOfThoseThatMay(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld, r.NewHeld = 0, 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	filler := h.tgAgency(t, 0.006, 0)
	for i := range 5 {
		filler.home(t, h, 1, 2000000, i, 100, 100)
	}
	g := h.tgAgency(t, 0.001, 500)
	first, _ := g.home(t, h, 1, 3000000, 10, 70, 95)
	code, home := g.home(t, h, 1, 3100000, 11, 70, 90)
	two := g.second(t, home)
	g.plan(t, 200, 30000)
	g.planOf(t, two, 300, 30000)
	if got, price := oneAd(t, h); got != code || price != 200 {
		t.Fatalf("TG-S32 one: %q at %d, hand-worked %s at 2.00", got, price, code)
	}
	g.plan(t, 600, 30000)
	if got, price := oneAd(t, h); got != code || price != 200 {
		t.Fatalf("TG-S32 two: %q at %d, hand-worked %s at 2.00", got, price, code)
	}
	// with 推广金 for a click at ₱6.00 the first brand's better one shows
	_, err := a.RecordTgReceipt(ctx, adminActor(t), g.merchant, app.TgReceiptInput{Currency: "PHP", Amount: 500, Method: "现金",
		Note: "业务员当面收"}, uniq("r"))
	noErr(t, err)
	if got, _ := oneAd(t, h); got != first {
		t.Fatalf("the best q first when it may: %q, not %s", got, first)
	}
	_, err = a.StopTgChannelPlan(ctx, g.owner, g.s.branchID, "homes", g.brand)
	noErr(t, err)
	_, err = a.StopTgChannelPlan(ctx, g.owner, g.s.branchID, "homes", two)
	noErr(t, err)

	// a person's two homes: no video, no papers, no one's "the same" (60), E
	// 1.0 as the store's
	dee := h.lister(t)
	tgcFunded(t, dee, 20000)
	var codes []string
	for i, x := range []struct {
		c   int
		bid int64
	}{{95, 200}, {90, 300}} {
		in := h.homeIn(t, dee)
		in.Price += int64(i) * 100000
		saved := h.listHome(t, dee, in)
		id, status, _ := houseRow(t, saved.Code)
		if status != "published" {
			t.Fatalf("the person's home is %s", status)
		}
		fees := `{"assoc": {"how": "in"}, "utilities": {"how": "meter"}, "internet": {"how": "has"}, "parking": {"how": "none"},
			"agent_fee": {"how": "none"}}`
		_, err := a.DB.Exec(ctx, `UPDATE house_listings SET currency = 'PHP', first_published_at = now() - make_interval(days => $3),
				created_at = now() - make_interval(days => $3), fees = $2::jsonb, min_months = 6, pets = 'no', cook = 'electric',
				photos = (SELECT jsonb_agg(x.photos->0) FROM house_listings x, generate_series(1, 8) WHERE x.id = $1)
			WHERE id = $1`, id, fees, 50+i)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `INSERT INTO tg_item_rates (target_kind, target_id, clicks, shows, city_clicks, city_shows, c, day)
			VALUES ('house', $1, 0, 0, 0, 0, $2, (now() AT TIME ZONE 'UTC')::date)`, id, x.c)
		noErr(t, err)
		_, err = a.StartTgBoost(ctx, dee, uniq("b"), app.TgBoostInput{TargetKind: "house", Ref: saved.Code, Daily: 2000, Days: 3, Bid: x.bid})
		noErr(t, err)
		codes = append(codes, saved.Code)
	}
	if got, price := oneAd(t, h); got != codes[1] || price != 200 {
		t.Fatalf("TG-S32 a person: %q at %d, hand-worked %s at 2.00 (the first %s)", got, price, codes[1], codes[0])
	}
}

// B50c-5, B50c-10, F25b-20: a plan turned to 全部能推的 keeps none of the
// listings it had picked; it picks 50 at most; one picked that left the
// table for now (rented) stays the plan's and the page names it.
func TestR13TgPicked(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	g := h.tgAgency(t, 0.001, 50000)
	j1, id1 := g.home(t, h, 1, 3000000, 1, 100, 100)
	j2, _ := g.home(t, h, 1, 3100000, 2, 100, 100)
	save := func(mode string, codes ...string) (*app.TgPlan, error) {
		p, err := a.SaveTgChannelPlan(ctx, g.owner, g.s.branchID, "homes", g.brand,
			app.TgChannelPlanInput{Active: true, DailyBudget: 30000, Bids: map[string]int64{"homes_rent": 300}, ItemsMode: mode, Items: codes})
		if err != nil {
			return nil, err
		}
		return p.Brands[0].Plan, nil
	}
	plan, err := save("picked", j1, j2)
	noErr(t, err)
	want := []string{j1, j2}
	slices.Sort(want)
	if !slices.Equal(plan.Picked, want) || len(plan.Away) != 0 {
		t.Fatalf("two picked: %v away %v", plan.Picked, plan.Away)
	}
	// rented for now: out of the table, still picked
	_, err = a.DB.Exec(ctx, `UPDATE house_listings SET phase = 'done' WHERE id = $1`, id1)
	noErr(t, err)
	page, err := a.MerchantTgChannel(ctx, g.s.branchID, "homes")
	noErr(t, err)
	plan = page.Brands[0].Plan
	if !slices.Equal(plan.Picked, want) || len(plan.Away) != 1 || plan.Away[0].Code != j1 || plan.Away[0].Title == "" {
		t.Fatalf("one rented: picked %v, away %+v", plan.Picked, plan.Away)
	}
	if plan, err = save("picked", j1, j2); err != nil || !slices.Equal(plan.Picked, want) {
		t.Fatalf("saved again with it: %+v %v", plan, err)
	}
	// deleted: not the plan's any more
	_, err = a.DB.Exec(ctx, `UPDATE house_listings SET status = 'deleted' WHERE id = $1`, id1)
	noErr(t, err)
	page, err = a.MerchantTgChannel(ctx, g.s.branchID, "homes")
	noErr(t, err)
	if plan = page.Brands[0].Plan; !slices.Equal(plan.Picked, []string{j2}) || len(plan.Away) != 0 {
		t.Fatalf("one deleted: picked %v, away %+v", plan.Picked, plan.Away)
	}
	// 全部能推的, though the codes are sent along: none kept
	plan, err = save("all", j2)
	noErr(t, err)
	var kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_plan_items i JOIN tg_plans p ON p.id = i.plan_id WHERE p.branch_id = $1`, g.s.branchID).Scan(&kept))
	if kept != 0 || len(plan.Picked) != 0 {
		t.Fatalf("all: %d picked kept, %v", kept, plan.Picked)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("X%07d", i)
	}
	_, err = save("picked", many...)
	wantCode(t, err, "VALIDATION")
}

// B50c-12: a store the platform stopped from posting homes reads that and
// until when, not that its homes were rented.
func TestR13TgStoreStopped(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	tgChannelHere(t, h.p.cc, "homes", 200, 5000)
	g := h.tgAgency(t, 0.001, 0)
	g.home(t, h, 1, 3000000, 1, 100, 100)
	until := time.Now().Add(7 * 24 * time.Hour).Truncate(time.Second)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET house_off_until = $2 WHERE id = $1`, g.s.branchID, until)
	noErr(t, err)
	page, err := a.MerchantTgChannel(ctx, g.s.branchID, "homes")
	noErr(t, err)
	if len(page.Items) != 1 || page.Items[0].Why != "store_off" || page.Items[0].Until == nil || !page.Items[0].Until.Equal(until) {
		t.Fatalf("stopped: %+v", page.Items)
	}
	// the points stay to read while it may not be promoted (B50c-7)
	if page.Items[0].Can || page.Items[0].E != 120 || page.Items[0].Points == 0 {
		t.Fatalf("its points: %+v", page.Items[0])
	}
}

// B50c-6: the asks waiting are read to the last, 50 a page, the oldest first.
func TestR13TgReviewsPages(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	owner := hireOwner(t, s)
	_, err := a.DB.Exec(ctx, `INSERT INTO tg_item_reviews (target_kind, target_id, merchant_id, branch_id, note, status, asked_by)
		SELECT 'yp', -b.id * 1000 - n, b.merchant_id, b.id, 'waits', 'asked', $2 FROM branches b, generate_series(1, 60) n WHERE b.id = $1`, s.branchID, owner.ID)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM tg_item_reviews WHERE branch_id = $1`, s.branchID)
	})
	var all int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_item_reviews WHERE status = 'asked'`).Scan(&all))
	seen := map[int64]bool{}
	var last int64
	for range all/50 + 1 {
		page, err := a.AdminTgReviews(ctx, "asked", last)
		noErr(t, err)
		for _, v := range page.Reviews {
			if seen[v.ID] || v.ID <= last {
				t.Fatalf("the ask %d again, or out of order", v.ID)
			}
			seen[v.ID], last = true, v.ID
		}
		if page.More != (len(seen) < all) {
			t.Fatalf("%d of %d read, more %v", len(seen), all, page.More)
		}
	}
	if len(seen) != all {
		t.Fatalf("%d of %d asks read", len(seen), all)
	}
}

// B50c-8: of the ads shown on the pages before, the last 60 are kept, not
// the first (TG67).
func TestR13TgSeenLast(t *testing.T) {
	var codes []string
	for i := range 64 {
		codes = append(codes, fmt.Sprintf("C%d", i))
	}
	kept := app.TgSeenForTest(codes)
	if len(kept) != 60 || kept["C3"] || !kept["C4"] || !kept["C63"] {
		t.Fatalf("kept %d: C3 %v, C4 %v, C63 %v", len(kept), kept["C3"], kept["C4"], kept["C63"])
	}
}

// B50c-11: the directory looks for promoted entries 200 places past the
// page and no further (§17.1).
func TestR13TgYpHowFar(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	c := ypCity(t)
	tgChannelHere(t, c.p.cc, "yp", 100, 5000)
	s := newStore(t, false)
	c.p.in(t, s, 0.05)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET business_type='full', phone=$2, name=$3 WHERE id=$1`, s.branchID, ypNumber(), "川菜馆 "+wordOf("s", 4))
	noErr(t, err)
	page, err := a.StoreYps(ctx, s.branchID)
	noErr(t, err)
	ad := lastOf(page.Entries)
	_, err = a.DB.Exec(ctx, `UPDATE yp_entries SET price_note = '人均 ₱350', intro = $2, langs = '{zh,en}' WHERE code = $1`, ad.Code,
		"正宗川菜，水煮鱼、麻婆豆腐、回锅肉都是招牌，可以订包间，中午有套餐。")
	noErr(t, err)
	var m int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, s.branchID).Scan(&m))
	_, err = a.RecordTgReceipt(ctx, adminActor(t), m, app.TgReceiptInput{Currency: "PHP", Amount: 50000, Method: "现金", Note: "业务员当面收"}, uniq("r"))
	noErr(t, err)
	_, err = a.SaveTgChannelPlan(ctx, hireOwner(t, s), s.branchID, "yp", mainBrand(t, s.branchID),
		app.TgChannelPlanInput{Active: true, DailyBudget: 10000, Bids: map[string]int64{"yp": 300}})
	noErr(t, err)
	// 230 others of the category nearer the reader, nobody's (the same post's:
	// a list asks only that it is out)
	_, err = a.DB.Exec(ctx, `INSERT INTO yp_entries SELECT (jsonb_populate_record(e, jsonb_build_object('id', nextval('yp_entries_id_seq'),
			'code', upper(substr(md5(e.code || n), 1, 8)), 'auto', false, 'branch_id', NULL, 'brand_id', NULL, 'store_slug', '',
			'phones', '[]'::jsonb, 'phone_keys', '[]'::jsonb, 'name', '小店 ' || n, 'lat', $2::float8 + 0.0001 * n))).*
		FROM yp_entries e, generate_series(1, 230) n WHERE e.code = $1`, ad.Code, c.at[0])
	noErr(t, err)
	q := app.YpQuery{PlazaID: c.plaza, At: &c.at, Category: ad.Category, Ads: true}
	shown := func() (at, n int) {
		list, err := a.YpEntries(ctx, q)
		noErr(t, err)
		at = -1
		for i, e := range list.Entries {
			if e.Ad != nil {
				at = i
			}
		}
		return at, list.Next
	}
	at, n := shown()
	if at != -1 {
		t.Fatalf("231st, a page of %d: shown at %d", n, at)
	}
	// so many fewer that it is the last place looked at: the page and 200
	_, err = a.DB.Exec(ctx, `UPDATE yp_entries SET status = 'folded' WHERE id IN (SELECT id FROM yp_entries WHERE plaza_id = $1 AND branch_id IS NULL
		AND status = 'live' ORDER BY id LIMIT $2)`, c.plaza, 230-(n+199))
	noErr(t, err)
	if at, _ := shown(); at != 1 {
		t.Fatalf("the %dth, the last looked at: shown at %d", n+200, at)
	}
	// one more nearer: past it
	_, err = a.DB.Exec(ctx, `UPDATE yp_entries SET status = 'live' WHERE id = (SELECT max(id) FROM yp_entries WHERE plaza_id = $1 AND status = 'folded')`, c.plaza)
	noErr(t, err)
	if at, _ := shown(); at != -1 {
		t.Fatalf("the %dth: shown at %d", n+201, at)
	}
}
