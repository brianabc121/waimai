package app_test

import (
	"context"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The facts on a store's page (docs/GEO_DESIGN.md §6): the glance, the
// lines of "本店资料" and the latest reviews with words, the same in the
// first screen, the structured data, the app's "商家" tab and the merchant's
// "搜索和 AI" tab. The price range is the lowest and highest price the page
// lists, read from StorefrontOf, never worked out (§14).
func TestGEOStoreFacts(t *testing.T) {
	ctx := context.Background()
	b := newBrandStore(t)
	a := seoApp(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`UPDATE branches SET country_code='PH', city='Makati', district='Legaspi Village' WHERE id=$1`, b.branchID)
	ownPage := func(brand int64, lang string) *app.PageHead {
		t.Helper()
		own, err := a.StoreHome(ctx, brand, "https://order.test")
		noErr(t, err)
		host := strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/")
		h, err := a.PageHead(ctx, "https://"+host, host, "/", lang)
		noErr(t, err)
		if h == nil || h.Status != 200 || h.Facts == nil {
			t.Fatalf("own page of %d: %+v", brand, h)
		}
		return h
	}
	var mainSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, b.main).Scan(&mainSlug))

	// ---- the price range, hand-worked ----
	// the main brand lists six products: chicken ₱169 (from: a choice costs
	// more), limited ₱100, tea ₱69, 小炒肉 ₱58, water ₱30, 米饭 ₱3 → ₱3–₱169
	h := ownPage(b.main, "zh")
	st := ldStore(t, pageLD(t, h))
	if st["priceRange"] != "₱3–₱169" || h.Facts.PriceRange != "₱3–₱169" {
		t.Fatalf("price range %v / %q, want ₱3–₱169", st["priceRange"], h.Facts.PriceRange)
	}
	// its ends are the lowest and the highest price of the page's Menu
	lo, hi := 1e9, 0.0
	for _, s := range st["hasMenu"].(map[string]any)["hasMenuSection"].([]any) {
		for _, mi := range s.(map[string]any)["hasMenuItem"].([]any) {
			o := mi.(map[string]any)["offers"].(map[string]any)
			p, _ := o["price"].(string)
			if o["@type"] == "AggregateOffer" {
				p = o["lowPrice"].(string)
			}
			v, err := strconv.ParseFloat(p, 64)
			noErr(t, err)
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	if lo != 3 || hi != 169 {
		t.Fatalf("the menu goes from %v to %v, want 3 to 169", lo, hi)
	}
	for _, w := range []string{"一品湘位于Makati Legaspi Village", "可以外卖、自取，营业时间全天。", "共 6 个商品，价格 ₱3–₱169。", "招牌有",
		"付款方式：现金、刷卡", "₱169 起"} {
		if !strings.Contains(h.Body, w) {
			t.Fatalf("want %q in the first screen %s", w, h.Body)
		}
	}
	// 好吃党 lists two (辣椒炒肉 ₱52, 米饭 ₱3): too few for a range
	hh := ownPage(b.hcd, "zh")
	if _, ok := ldStore(t, pageLD(t, hh))["priceRange"]; ok || hh.Facts.PriceRange != "" || !strings.Contains(hh.Body, "共 2 个商品。") {
		t.Fatalf("好吃党: %q %s", hh.Facts.PriceRange, hh.Body)
	}

	// ---- the staff's languages and the store's features ----
	err := a.SaveBranchFacts(ctx, b.branchID, app.BranchFactsInput{StaffLangs: []string{"en", "zh"},
		Features: []string{"wifi", "halal", "parking", "groups"}}, b.staff)
	noErr(t, err)
	wantCode(t, a.SaveBranchFacts(ctx, b.branchID, app.BranchFactsInput{StaffLangs: []string{"klingon"}}, b.staff), "VALIDATION")
	wantCode(t, a.SaveBranchFacts(ctx, b.branchID, app.BranchFactsInput{Features: []string{"none", "halal"}}, b.staff), "VALIDATION")
	bf, err := a.BranchFactsOf(ctx, b.branchID, "zh")
	noErr(t, err)
	// kept in the lists' order
	if strings.Join(bf.StaffLangs, ",") != "zh,en" || strings.Join(bf.Features, ",") != "halal,parking,groups,wifi" {
		t.Fatalf("kept %v %v", bf.StaffLangs, bf.Features)
	}
	// a Philippine store sees Tagalog right after the six every store sees
	if len(bf.Langs) != len(app.StaffLangs) || bf.Langs[6].Code != "tl" || bf.Langs[6].More || !bf.Langs[7].More || bf.Langs[0].Label != "普通话" {
		t.Fatalf("language choices %+v", bf.Langs)
	}

	// ---- reviews: the latest five with words, whatever their stars ----
	stamps := []struct {
		rating  int
		comment string
	}{{5, "最早的一条"}, {1, "等了很久"}, {4, "还不错"}, {5, "牛肉面好吃"}, {3, "一般"}, {5, ""}, {2, "有点咸"}}
	for i, x := range stamps {
		o := b.place(t, "delivery", b.cart())
		exec(`INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, comment, display_name, created_at)
			VALUES ($1, $2, $3, $3, $3, $4, $5, now() - make_interval(mins => $6))`, b.branchID, o.ID, x.rating, x.comment, "顾客"+strconv.Itoa(i), 100-i)
	}

	h = ownPage(b.main, "zh")
	st = ldStore(t, pageLD(t, h))
	// hand-worked: seven reviews, 5+1+4+5+3+5+2 = 25, 25/7 = 3.57 → 3.6
	for _, w := range []string{"店员会说普通话、英语。", "特色：清真、可停车、适合聚餐。", "顾客评分 3.6（7 条评价）。",
		"<b>特色</b> 清真、可停车、适合聚餐、有 Wi-Fi", "<b>店员会说</b> 普通话、英语",
		"有点咸", "一般", "牛肉面好吃", "还不错", "等了很久", "★☆☆☆☆"} {
		if !strings.Contains(h.Body, w) {
			t.Fatalf("want %q in the first screen %s", w, h.Body)
		}
	}
	if strings.Contains(h.Body, "最早的一条") {
		t.Fatalf("only the latest five reviews with words: %s", h.Body)
	}
	if strings.Contains(h.Body, "有 Wi-Fi。") {
		t.Fatalf("the glance has three features at most: %s", h.Facts.Glance)
	}
	if !strings.Contains(h.Body, template.HTMLEscapeString(h.Facts.Glance)) {
		t.Fatalf("the glance %q is not the first screen's %s", h.Facts.Glance, h.Body)
	}
	if got := st["knowsLanguage"]; !sameList(got, "zh", "en") {
		t.Fatalf("knowsLanguage %v", got)
	}
	var amen []string
	for _, x := range st["amenityFeature"].([]any) {
		amen = append(amen, x.(map[string]any)["name"].(string))
	}
	if strings.Join(amen, "|") != "Halal|Parking|Good for groups|Wi-Fi" {
		t.Fatalf("amenityFeature %v", amen)
	}
	if pay, _ := st["paymentAccepted"].(string); !strings.HasPrefix(pay, "Cash, Credit Card") {
		t.Fatalf("paymentAccepted %q", pay)
	}
	// the page itself: about the store, changed when seo_page_changes says
	var changed time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT changed_at FROM seo_page_changes WHERE branch_id=$1`, b.branchID).Scan(&changed))
	var wp map[string]any
	for _, x := range pageLD(t, h)["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == "WebPage" {
			wp = m
		}
	}
	if wp == nil || wp["dateModified"] != changed.UTC().Format(time.RFC3339) || wp["mainEntity"].(map[string]any)["@id"] != st["@id"] {
		t.Fatalf("WebPage %v (changed %s, store %v)", wp, changed, st["@id"])
	}
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, b.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	if !strings.Contains(h.Facts.Glance, "资料更新于 "+changed.In(loc).Format("2006-01-02")+"。") {
		t.Fatalf("updated: %q", h.Facts.Glance)
	}

	// ---- the app's "商家" tab says the same, in each language ----
	tab, err := a.StoreFactsOf(ctx, mainSlug, "zh")
	noErr(t, err)
	if tab.Glance != h.Facts.Glance || len(tab.Facts) != len(h.Facts.Facts) {
		t.Fatalf("the tab %q, the page %q", tab.Glance, h.Facts.Glance)
	}
	en, err := a.StoreFactsOf(ctx, mainSlug, "en")
	noErr(t, err)
	for _, w := range []string{"一品湘 is in Legaspi Village, Makati.", "Delivery & Pickup. Hours: All day.", "6 products, priced ₱3–₱169.",
		"Staff speak Mandarin, English.", "Features: Halal, Parking, Good for groups.", "Rated 3.6 from 7 reviews."} {
		if !strings.Contains(en.Glance, w) {
			t.Fatalf("want %q in %q", w, en.Glance)
		}
	}

	// ---- "none" alone: no features said, the check is done ----
	noErr(t, a.SaveBranchFacts(ctx, b.branchID, app.BranchFactsInput{StaffLangs: []string{"zh"}, Features: []string{"none"}}, b.staff))
	h = ownPage(b.main, "zh")
	if _, ok := ldStore(t, pageLD(t, h))["amenityFeature"]; ok || strings.Contains(h.Facts.Glance, "特色") {
		t.Fatalf("none: %q", h.Facts.Glance)
	}

	// ---- the merchant's "搜索和 AI": thirteen checks, what AI reads ----
	m, err := a.MerchantSEOOf(ctx, b.branchID, 0, "https://order.test")
	noErr(t, err)
	checks := map[string]bool{}
	for _, c := range m.Checks {
		checks[c.Key] = c.OK
	}
	if len(m.Checks) != 13 || !checks["staff_langs"] || !checks["features"] || !checks["payment"] || checks["item_desc"] {
		t.Fatalf("checks %+v", m.Checks)
	}
	if len(m.Previews) == 0 || m.Previews[0].Glance == "" {
		t.Fatalf("previews %+v", m.Previews)
	}
	for _, pv := range m.Previews {
		f, err := a.StoreFactsOf(ctx, mainSlug, pv.Lang)
		noErr(t, err)
		if pv.Glance != f.Glance {
			t.Fatalf("%s: the tab reads %q, the page %q", pv.Lang, pv.Glance, f.Glance)
		}
	}
}

// sameList says the JSON list v holds exactly want, in order.
func sameList(v any, want ...string) bool {
	l, _ := v.([]any)
	got := []string{}
	for _, x := range l {
		s, _ := x.(string)
		got = append(got, s)
	}
	return slices.Equal(got, want)
}
