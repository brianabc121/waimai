package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestChainBrandKeptAndFound is 3下② (docs/CHAIN_DESIGN.md §8.3, §24.14):
// 一品湘 has two outlets, 马卡蒂 (T) and BGC (S), in one city. Keeping it at
// BGC keeps the brand: 马卡蒂 shows kept, it is kept once (the "我的收藏"
// count and the mall's 常点的店 count it once), its outlets' posts are on
// 关注, and letting it go at 马卡蒂 lets it go at BGC. Search engines get the
// brand's page, /mall/b/<slug>: its outlets, each a link to its own page,
// the brand an Organization with them as its subOrganization; each outlet's
// page links back and names the brand its parentOrganization; the page is in
// the stores' sitemap. With one outlet listed it is not indexed.
func TestChainBrandKeptAndFound(t *testing.T) {
	need(t)
	a := seoApp(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	c := newChain(t)
	tID, sID := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	p := newPlace(t)
	_, err := a.SaveSettings(ctx, sID, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	for i, id := range []int64{tID, sID} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, district=$6, lat=$4, lng=$5,
			opened_at=coalesce(opened_at, now()), mall_listed=true, mall_hidden=false WHERE id=$1`,
			id, p.cc, p.city, p.lat+float64(i)/100, p.lng, []string{"马卡蒂", "BGC"}[i])
		noErr(t, err)
	}
	var mainT int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, tID).Scan(&mainT))
	chainID, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("K"),
		FromBrandID: mainT, Intro: "湘菜连锁"})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, chainID, app.OutletInput{BranchID: sID, How: "main", Name: "一品湘", Delivery: true, DineIn: true})
	noErr(t, err)
	var slug, tSlug, sSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM chain_brands WHERE id=$1`, chainID).Scan(&slug))
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, tID).Scan(&tSlug))
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, sID).Scan(&sSlug))
	other := newStore(t, false)
	p.in(t, other, 0.03)

	// ---- 收藏品牌 ----
	cust, _ := customer(t)
	kept := func(slug string) bool {
		t.Helper()
		on, err := a.IsFavorite(ctx, cust, slug)
		noErr(t, err)
		return on
	}
	if kept(tSlug) || kept(sSlug) {
		t.Fatal("nothing kept yet")
	}
	noErr(t, a.SetFavorite(ctx, cust, sSlug, true))
	if !kept(tSlug) || !kept(sSlug) {
		t.Fatal("kept at BGC: the brand, 马卡蒂 too")
	}
	// kept again at 马卡蒂: still once
	noErr(t, a.SetFavorite(ctx, cust, tSlug, true))
	noErr(t, a.SetFavorite(ctx, cust, other.slug, true))
	var rows int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_favorites WHERE customer_id=$1`, cust).Scan(&rows))
	prof, err := a.CustomerProfile(ctx, cust)
	noErr(t, err)
	if rows != 2 || prof.Favorites != 2 {
		t.Fatalf("the brand kept once and a store: %d rows, profile %d", rows, prof.Favorites)
	}
	mine, err := a.MyStores(ctx, cust, true)
	noErr(t, err)
	var chainRows, otherRows int
	for _, s := range mine {
		switch {
		case s.Chain != nil:
			chainRows++
			if s.Slug != sSlug || !s.Favorite || s.Chain.Slug != slug || s.Chain.ID != chainID || s.Chain.Outlets != 2 || s.Chain.Name != "一品湘" {
				t.Fatalf("the brand in 我的收藏: %+v %+v", s, s.Chain)
			}
		case s.Slug == other.slug:
			otherRows++
		}
	}
	if chainRows != 1 || otherRows != 1 {
		t.Fatalf("我的收藏: %+v", mine)
	}
	// the mall: 常点的店 has the brand once, by its card, and the other store
	list, err := a.MallStores(ctx, app.MallQuery{CountryCode: p.cc, City: p.city, CustomerID: cust})
	noErr(t, err)
	card := ""
	for _, s := range list.Stores {
		if s.Chain != nil && s.Chain.ID == chainID {
			card = s.Slug
		}
	}
	if card == "" || len(list.Frequent) != 2 || !slices.Contains(list.Frequent, card) || !slices.Contains(list.Frequent, other.slug) {
		t.Fatalf("常点的店: %v (card %q) in %+v", list.Frequent, card, list.Stores)
	}
	// 关注: both outlets' posts, the brand being kept
	plaza := plazaOf(t, c.store)
	tPost := storePost(t, c.store, "马卡蒂店上新")
	sp, err := a.CreatePosts(ctx, sID, 0, app.PostIn{Body: "BGC 店上新"}, uniq("k"))
	noErr(t, err)
	follow := feedIDs(t, app.PostViewer{CustomerID: cust}, plaza, app.PlazaQuery{Tab: "follow"})
	if !has(follow, tPost) || !has(follow, sp.IDs[0]) {
		t.Fatalf("关注: %v, want %d and %d", follow, tPost, sp.IDs[0])
	}
	// let go at 马卡蒂: let go at BGC
	noErr(t, a.SetFavorite(ctx, cust, tSlug, false))
	if kept(tSlug) || kept(sSlug) || !kept(other.slug) {
		t.Fatal("let go at 马卡蒂: the brand is let go, the other store stays")
	}
	if follow := feedIDs(t, app.PostViewer{CustomerID: cust}, plaza, app.PlazaQuery{Tab: "follow"}); has(follow, tPost) || has(follow, sp.IDs[0]) {
		t.Fatalf("关注 after letting go: %v", follow)
	}

	// ---- the brand's page for search engines ----
	if !app.IsPublicPage("/mall/b/"+slug) || !app.IsPublicPage("/th/mall/b/"+slug+"/") || app.IsPublicPage("/mall/b/") {
		t.Fatal("the brand page is a public page")
	}
	page := func(host, uri, lang string) *app.PageHead {
		t.Helper()
		h, err := a.PageHead(ctx, "https://"+host, host, uri, lang)
		noErr(t, err)
		return h
	}
	base := "https://order.test/mall/b/" + slug
	tHome, err := a.StoreHome(ctx, mainT, "https://order.test")
	noErr(t, err)
	var sBrand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND chain_brand_id=$2`, sID, chainID).Scan(&sBrand))
	sHome, err := a.StoreHome(ctx, sBrand, "https://order.test")
	noErr(t, err)
	h := page("order.test", "/mall/b/"+slug, "zh")
	if h.Status != 200 || h.Kind != "brand" || h.Canonical != base || h.Robots != "" || !strings.HasPrefix(h.Title, "一品湘 - 全部分店") ||
		!strings.Contains(h.Description, "一品湘的分店") || len(h.Alternates) != 4 {
		t.Fatalf("the brand page: %+v", h)
	}
	for _, w := range []string{"<h1>一品湘</h1>", "2 家分店", "湘菜连锁", `href="` + tHome + `"`, `href="` + sHome + `"`, "马卡蒂", "BGC"} {
		if !strings.Contains(h.Body, w) {
			t.Fatalf("want %q in %s", w, h.Body)
		}
	}
	ld := pageLD(t, h)
	var org map[string]any
	for _, x := range ld["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == "Organization" {
			org = m
		}
	}
	subs, _ := org["subOrganization"].([]any)
	if org == nil || org["@id"] != base+"#brand" || len(subs) != 2 {
		t.Fatalf("the brand's structured data: %v", ld)
	}
	ids := []string{subs[0].(map[string]any)["@id"].(string), subs[1].(map[string]any)["@id"].(string)}
	if !slices.Contains(ids, tHome+"#store") || !slices.Contains(ids, sHome+"#store") {
		t.Fatalf("the outlets: %v", ids)
	}
	// in English: its English name; in Thai: not given for this country
	if h := page("order.test", "/en/mall/b/"+slug, "zh"); h.Lang != "en" || !strings.HasPrefix(h.Title, "Yi Pin Xiang") || h.Canonical != "https://order.test/en/mall/b/"+slug {
		t.Fatalf("in English: %+v", h)
	}
	if h := page("order.test", "/th/mall/b/"+slug, "zh"); h.Robots != "noindex" || h.Alternates != nil {
		t.Fatalf("in Thai: %+v", h)
	}
	if h := page("order.test", "/mall/b/no-such-"+uniq(""), "zh"); h.Status != 404 {
		t.Fatalf("no such brand: %+v", h)
	}
	// a store's own site leads home
	own := strings.TrimSuffix(strings.TrimPrefix(tHome, "https://"), "/")
	if h := page(own, "/mall/b/"+slug, "zh"); h.Status != 301 || h.Location != "/" {
		t.Fatalf("on 马卡蒂's own site: %+v", h)
	}
	// 马卡蒂's page links to the brand's and names it its parent
	h = page(own, "/", "zh")
	if !strings.Contains(h.Body, "所属品牌") || !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("马卡蒂's page: %s", h.Body)
	}
	parent, _ := ldStore(t, pageLD(t, h))["parentOrganization"].(map[string]any)
	if parent == nil || parent["@id"] != base+"#brand" || parent["url"] != base {
		t.Fatalf("parentOrganization: %v", parent)
	}
	// the stores' sitemap has it
	doc, ok, err := a.Sitemap(ctx, "order.test", "https://order.test", "/sitemap-stores.xml")
	noErr(t, err)
	if !ok || !strings.Contains(doc, "<loc>"+base+"</loc>") {
		t.Fatalf("the sitemap: %v", ok)
	}

	// BGC out of the mall: one outlet listed, not indexed, not in the sitemap
	_, err = a.DB.Exec(ctx, `UPDATE branches SET mall_hidden=true WHERE id=$1`, sID)
	noErr(t, err)
	if h := page("order.test", "/mall/b/"+slug, "zh"); h.Robots != "noindex, follow" || strings.Contains(h.Body, sHome) {
		t.Fatalf("one outlet: %+v", h)
	}
	doc, _, err = a.Sitemap(ctx, "order.test", "https://order.test", "/sitemap-stores.xml")
	noErr(t, err)
	if strings.Contains(doc, base) {
		t.Fatal("one outlet: not in the sitemap")
	}
}
