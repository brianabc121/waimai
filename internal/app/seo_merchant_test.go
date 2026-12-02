package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The merchant's "搜索引擎" tab (docs/SEO_DESIGN.md §13.1, fifth batch): how
// complete the store is, what a search shows, the link for its Google
// Business Profile; its pages elsewhere, kept and written into its
// structured data; where its customers came from.
func TestSEOMerchantTab(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, true)
	a := seoApp(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`UPDATE branches SET country_code='TH', currency='THB', city='Bangkok', district='Sukhumvit', address='1 Sukhumvit Rd',
		phone='+66 2 123 4567', open_time='10:00', close_time='22:00' WHERE id=$1`, s.branchID)
	var brandID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brandID))
	own, err := a.StoreHome(ctx, brandID, "https://order.test")
	noErr(t, err)

	tab, err := a.MerchantSEOOf(ctx, s.branchID, 0, "https://order.test")
	noErr(t, err)
	if tab.BrandID != brandID || len(tab.Brands) != 1 || !tab.Brands[0].Main || tab.Home != own || !tab.Listed {
		t.Fatalf("tab: %+v", tab)
	}
	checks := map[string]app.SEOCheck{}
	for _, c := range tab.Checks {
		checks[c.Key] = c
	}
	// four products, none with a picture; no point on the map, no English name,
	// no introduction, no pictures, no other pages; hours and phone, open; and
	// for AI (docs/GEO_DESIGN.md §9.1): no staff languages, no features, cash
	// and card taken, no product says anything about itself
	for k, want := range map[string]bool{"pictures": false, "place": false, "hours_phone": true, "name_en": false, "items": false,
		"intro": false, "item_pics": false, "same_as": false, "open": true,
		"staff_langs": false, "features": false, "payment": true, "item_desc": false} {
		if c, ok := checks[k]; !ok || c.OK != want {
			t.Fatalf("check %s: %+v, want %v", k, c, want)
		}
	}
	if len(checks) != 13 || checks["items"].N != 4 || checks["item_pics"].N != 0 || checks["item_desc"].N != 0 {
		t.Fatalf("checks: %+v", tab.Checks)
	}
	// what a search shows, in the languages a Thai store is given
	langs := map[string]app.SEOPreview{}
	for _, p := range tab.Previews {
		langs[p.Lang] = p
		if !p.Listed || p.Title == "" || p.Description == "" || !strings.HasPrefix(p.URL, own) {
			t.Fatalf("preview: %+v", p)
		}
	}
	if len(langs) != 4 || langs["th"].URL != own+"th/" || langs["ja"].Title != "" {
		t.Fatalf("previews: %+v", tab.Previews)
	}
	if tab.GBP != own+"?utm_source=google&utm_medium=gbp" || tab.NAP != "T · 1 Sukhumvit Rd · +66 2 123 4567 · 10:00–22:00" {
		t.Fatalf("gbp %q, nap %q", tab.GBP, tab.NAP)
	}
	// a brand of another store is not this store's
	other := newStore(t, true)
	var otherBrand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, other.branchID).Scan(&otherBrand))
	if _, err := a.MerchantSEOOf(ctx, s.branchID, otherBrand, "https://order.test"); err != app.ErrNotFound {
		t.Fatalf("another store's brand: %v", err)
	}

	// pages elsewhere: only those sites, always https, an empty one taken off
	for _, bad := range []map[string]string{{"facebook": "https://evil.example/tshop"}, {"instagram": "javascript:alert(1)"},
		{"tiktok": "https://tiktok.com.evil.example/@t"}, {"google_maps": "ftp://maps.google.com/x"}} {
		_, err := a.SaveSameAs(ctx, s.branchID, brandID, bad)
		wantCode(t, err, "SAME_AS_BAD")
	}
	_, err = a.SaveSameAs(ctx, s.branchID, brandID, map[string]string{"myspace": "https://myspace.com/t"})
	wantCode(t, err, "VALIDATION")
	if _, err := a.SaveSameAs(ctx, s.branchID, otherBrand, map[string]string{"facebook": "facebook.com/t"}); err != app.ErrNotFound {
		t.Fatalf("another store's brand: %v", err)
	}
	kept, err := a.SaveSameAs(ctx, s.branchID, brandID, map[string]string{"facebook": " facebook.com/tshop ",
		"instagram": "http://www.instagram.com/tshop", "tiktok": "", "google_maps": "https://maps.app.goo.gl/abc"})
	noErr(t, err)
	if len(kept) != 3 || kept["facebook"] != "https://facebook.com/tshop" || kept["instagram"] != "https://www.instagram.com/tshop" {
		t.Fatalf("kept: %v", kept)
	}
	h, err := a.PageHead(ctx, strings.TrimSuffix(own, "/"), strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/"), "/", "en")
	noErr(t, err)
	same, _ := ldStore(t, pageLD(t, h))["sameAs"].([]any)
	if fmt.Sprint(same) != "[https://facebook.com/tshop https://www.instagram.com/tshop https://maps.app.goo.gl/abc]" {
		t.Fatalf("sameAs: %v", same)
	}
	tab, err = a.MerchantSEOOf(ctx, s.branchID, brandID, "https://order.test")
	noErr(t, err)
	if len(tab.SameAs) != 3 || !tab.Checks[7].OK || tab.Checks[7].Key != "same_as" {
		t.Fatalf("after saving: %+v %+v", tab.SameAs, tab.Checks[7])
	}

	// open all day
	exec(`UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	tab, err = a.MerchantSEOOf(ctx, s.branchID, brandID, "https://order.test")
	noErr(t, err)
	if !strings.HasSuffix(tab.NAP, " · 24h") {
		t.Fatalf("nap: %q", tab.NAP)
	}

	// where the customers came from: what the page said, when it is one of them
	for _, from := range []string{"gbp", "gbp", "search", "bogus", ""} {
		q := s.quote(t, "delivery", s.cart())
		p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
			AddressLine: "1 Main St", CameFrom: from})
		noErr(t, err)
		var got string
		noErr(t, a.DB.QueryRow(ctx, `SELECT came_from FROM orders WHERE id=$1`, p.OrderID).Scan(&got))
		if want := map[string]string{"bogus": ""}[from]; got != from && got != want {
			t.Fatalf("came_from %q kept as %q", from, got)
		}
	}
	// an order older than 30 days is not counted
	exec(`UPDATE orders SET created_at = now() - interval '31 days' WHERE id = (SELECT max(id) FROM orders WHERE branch_id=$1 AND came_from='search')`, s.branchID)
	tab, err = a.MerchantSEOOf(ctx, s.branchID, 0, "https://order.test")
	noErr(t, err)
	if fmt.Sprint(tab.From) != "map[gbp:2]" {
		t.Fatalf("from: %v", tab.From)
	}
	st, err := a.SEOStatus(ctx, "https://order.test")
	noErr(t, err)
	if st.From["gbp"] < 2 {
		t.Fatalf("platform from: %v", st.From)
	}
}

// The platform keeps a city's second-hand or its plaza out of search
// engines (§13.2, §15) and lets it in again: the pages stay for customers,
// search engines are told on the next run.
func TestSEOCityOff(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.ListingsDay = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
		r.ListingsLive = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
	})
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	var stores []*store
	for range 3 {
		stores = append(stores, cityStore(t, m.p, "chinese"))
	}
	m.p.mode(t, "open", "")
	cc := strings.ToLower(m.p.cc)
	plazaID, slug := citySlug(t, m.s)
	ann := m.seller(t)
	var listing int64
	for i, title := range []string{"宜家三人沙发", "落地灯", "实木书架", "折叠餐桌", "九成新电饭煲"} {
		l := m.list(t, ann, title)
		if i == 0 {
			listing = l.ID
		}
	}
	bob := eater(t, stores[0])
	post, err := customerPost(t, bob, stores[0], "第一次来这家店，味道很不错 "+word("#"))
	noErr(t, err)
	market, plaza := "/market/"+cc+"/"+slug, "/plaza/"+cc+"/"+slug
	lp, pp := fmt.Sprintf("/market/%d", listing), fmt.Sprintf("/p/%d", post.ID)
	robots := func(uri string) string {
		t.Helper()
		h := pageAt(t, a, uri)
		if h.Status != 200 {
			t.Fatalf("%s: %d", uri, h.Status)
		}
		return h.Robots
	}
	for _, uri := range []string{market, plaza, lp, pp} {
		if r := robots(uri); r != "" {
			t.Fatalf("before: %s %q", uri, r)
		}
	}
	city := func() app.SEOCityStatus {
		t.Helper()
		st, err := a.SEOStatus(ctx, "https://order.test")
		noErr(t, err)
		for _, c := range st.Cities {
			if c.ID == plazaID {
				return c
			}
		}
		t.Fatalf("no city %d", plazaID)
		return app.SEOCityStatus{}
	}
	if c := city(); !c.MarketListed || !c.PlazaListed || c.MarketOff || c.PlazaOff {
		t.Fatalf("city before: %+v", c)
	}
	seoAt := func(table string, id int64) time.Time {
		t.Helper()
		var at time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(seo_at, 'epoch') FROM `+table+` WHERE id=$1`, id).Scan(&at))
		return at
	}
	listingAt, postAt := seoAt("market_listings", listing), seoAt("posts", post.ID)

	// the second-hand kept out: its pages stay, not listed; the plaza as it was
	noErr(t, a.SaveSEOCity(ctx, adminActor(t), plazaID, app.SEOCityIn{MarketOff: true}))
	if robots(market) != "noindex, follow" || robots(lp) != "noindex" || robots(plaza) != "" || robots(pp) != "" {
		t.Fatalf("market off: %q %q %q %q", robots(market), robots(lp), robots(plaza), robots(pp))
	}
	if doc := sitemapDoc(t, a, "/sitemap-market.xml"); strings.Contains(doc, market+"<") || strings.Contains(doc, lp+"<") {
		t.Fatalf("the sitemap still has the city: %s", doc)
	}
	if c := city(); c.MarketListed || !c.MarketOff || !c.PlazaListed {
		t.Fatalf("city, market off: %+v", c)
	}
	if !seoAt("market_listings", listing).After(listingAt) || !seoAt("posts", post.ID).Equal(postAt) {
		t.Fatal("search engines are told of the listings, not the posts")
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='seo.city' AND target_id=$1`, plazaID).Scan(&n))
	if n != 1 {
		t.Fatalf("audit: %d", n)
	}

	// the plaza too; then both let in again
	noErr(t, a.SaveSEOCity(ctx, adminActor(t), plazaID, app.SEOCityIn{MarketOff: true, PlazaOff: true}))
	if robots(plaza) != "noindex, follow" || robots(pp) != "noindex" {
		t.Fatalf("plaza off: %q %q", robots(plaza), robots(pp))
	}
	if doc := sitemapDoc(t, a, "/sitemap-plaza.xml"); strings.Contains(doc, plaza+"<") || strings.Contains(doc, pp+"<") {
		t.Fatalf("the plaza sitemap still has the city: %s", doc)
	}
	if c := city(); c.PlazaListed || !c.PlazaOff || !seoAt("posts", post.ID).After(postAt) {
		t.Fatalf("city, plaza off: %+v", c)
	}
	noErr(t, a.SaveSEOCity(ctx, adminActor(t), plazaID, app.SEOCityIn{}))
	for _, uri := range []string{market, plaza, lp, pp} {
		if r := robots(uri); r != "" {
			t.Fatalf("let in again: %s %q", uri, r)
		}
	}
	if c := city(); !c.MarketListed || !c.PlazaListed {
		t.Fatalf("city, let in: %+v", c)
	}
	if err := a.SaveSEOCity(ctx, adminActor(t), 999999999, app.SEOCityIn{}); err != app.ErrNotFound {
		t.Fatalf("no such city: %v", err)
	}
}
