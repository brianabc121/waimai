package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Search engines and what customers write (docs/SEO_DESIGN.md §8.5–§8.8,
// fourth batch).

func sitemapDoc(t *testing.T, a *app.App, path string) string {
	t.Helper()
	doc, ok, err := a.Sitemap(context.Background(), "order.test", "https://order.test", path)
	noErr(t, err)
	if !ok {
		t.Fatalf("no %s", path)
	}
	return doc
}

// searchOK turns a customer's "让搜索引擎显示我发的内容" on or off.
func searchOK(t *testing.T, customerID int64, on bool, visibility string) {
	t.Helper()
	p, err := testApp.SavePrivacy(context.Background(), customerID, app.Privacy{Visibility: visibility, ShowCity: true, Search: &on})
	noErr(t, err)
	if p.Search == nil || *p.Search != on {
		t.Fatalf("privacy: %+v", p)
	}
}

// seoRulesFor changes the search engines' rules for a test.
func seoRulesFor(t *testing.T, a *app.App, mod func(*app.SEORules)) {
	t.Helper()
	ctx := context.Background()
	st, err := a.SEOStatus(ctx, "https://order.test")
	noErr(t, err)
	old := st.Rules
	t.Cleanup(func() { _, _ = a.SaveSEORules(context.Background(), adminActor(t), old) })
	r := old
	mod(&r)
	_, err = a.SaveSEORules(ctx, adminActor(t), r)
	noErr(t, err)
}

// Second-hand (§8.6): a city's page is listed with five things for sale;
// a listing with its picture, from someone who allows it; sold, a notice
// for 30 days and then gone; taken down, gone; held, not listed.
func TestSEOMarket(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.ListingsDay = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
		r.ListingsLive = app.ChannelLevel{New: 20, Normal: 20, Limited: 1}
	})
	// the city's page is listed: three stores
	for range 3 {
		cityStore(t, m.p, "chinese")
	}
	cc := strings.ToLower(m.p.cc)
	_, slug := citySlug(t, m.s)
	base := "/market/" + cc + "/" + slug
	ann := m.seller(t)
	var ids []int64
	for _, title := range []string{"宜家三人沙发", "落地灯", "实木书架", "折叠餐桌"} {
		l := m.list(t, ann, title)
		if l.Status != "published" {
			t.Fatalf("%s: %s", title, l.Status)
		}
		ids = append(ids, l.ID)
	}

	// four: shown, not listed
	c, err := a.MarketCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 4 || c.Listed || len(c.Listings) != 4 || c.City == nil || c.City.Market != 4 {
		t.Fatalf("four: %+v", c)
	}
	if h := pageAt(t, a, base); h.Status != 200 || h.Robots != "noindex, follow" {
		t.Fatalf("four: %d %q", h.Status, h.Robots)
	}
	if strings.Contains(sitemapDoc(t, a, "/sitemap-market.xml"), base) {
		t.Fatal("a city not listed is in the sitemap")
	}

	ids = append(ids, m.list(t, ann, "九成新电饭煲").ID)
	c, err = a.MarketCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 5 || !c.Listed || c.Path != base || c.H1 != m.p.city+"二手闲置" {
		t.Fatalf("five: %d %v %q %q", c.Total, c.Listed, c.Path, c.H1)
	}
	if len(c.Cats) != 1 || c.Cats[0].Code != "furniture" || !c.Cats[0].Listed || c.Cats[0].Path != base+"/furniture" {
		t.Fatalf("kinds: %+v", c.Cats)
	}
	h := pageAt(t, a, base)
	if h.Status != 200 || h.Robots != "" || h.Canonical != "https://order.test"+base || !strings.Contains(h.Body, fmt.Sprintf(`/market/%d"`, ids[0])) {
		t.Fatalf("city page: %d %q %q", h.Status, h.Robots, h.Canonical)
	}
	if h := pageAt(t, a, base+"/phones"); h.Status != 200 || h.Robots != "noindex, follow" {
		t.Fatalf("a kind with nothing: %d %q", h.Status, h.Robots)
	}
	if h := pageAt(t, a, base+"/pilot"); h.Status != 404 {
		t.Fatalf("no such kind: %d", h.Status)
	}
	doc := sitemapDoc(t, a, "/sitemap-market.xml")
	for _, want := range []string{"<loc>https://order.test" + base + "</loc>", "<loc>https://order.test" + base + "/furniture</loc>",
		fmt.Sprintf("/market/%d</loc><lastmod>", ids[4])} {
		if !strings.Contains(doc, want) {
			t.Fatalf("market sitemap lacks %s: %s", want, doc)
		}
	}
	if !strings.Contains(sitemapDoc(t, a, "/sitemap.xml"), "/sitemap-market.xml") {
		t.Fatal("the index lacks the market sitemap")
	}
	// the channel links to the city
	if h := pageAt(t, a, "/market"); !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("channel: %s", h.Body)
	}

	// a listing: its words, area, price and picture; never the point
	lp := fmt.Sprintf("/market/%d", ids[0])
	h = pageAt(t, a, lp)
	if h.Status != 200 || h.Robots != "" || !strings.HasSuffix(h.Canonical, lp) || !strings.Contains(h.Title, "宜家三人沙发") {
		t.Fatalf("listing: %d %q %q %q", h.Status, h.Robots, h.Canonical, h.Title)
	}
	for _, want := range []string{"九成新，搬家带不走", "Legazpi Village", `href="` + base + `"`, `href="/u/` + handleOf(t, ann) + `"`} {
		if !strings.Contains(h.Body, want) {
			t.Fatalf("listing page lacks %s: %s", want, h.Body)
		}
	}
	if strings.Contains(h.Body+h.Tags(), fmt.Sprintf("%.3f", m.p.lat)) {
		t.Fatal("the listing's point is on its page")
	}
	ld := pageLD(t, h)
	product := ld["@graph"].([]any)[0].(map[string]any)
	offer := product["offers"].(map[string]any)
	if product["@type"] != "Product" || offer["itemCondition"] != "https://schema.org/UsedCondition" || offer["availability"] != "https://schema.org/InStock" ||
		offer["price"] == "" || len(product["image"].([]any)) != 1 {
		t.Fatalf("structured data: %v", product)
	}

	// the seller turns search engines off: their listings go, and so does the city
	var before time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT seo_at FROM market_listings WHERE id=$1`, ids[0]).Scan(&before))
	searchOK(t, ann, false, "all")
	var after time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT seo_at FROM market_listings WHERE id=$1`, ids[0]).Scan(&after))
	if !after.After(before) {
		t.Fatal("the listings were not marked changed")
	}
	if h := pageAt(t, a, lp); h.Status != 200 || h.Robots != "noindex" || h.JSONLD != nil {
		t.Fatalf("switched off: %d %q", h.Status, h.Robots)
	}
	if doc := sitemapDoc(t, a, "/sitemap-market.xml"); strings.Contains(doc, lp+"</loc>") || strings.Contains(doc, base+"</loc>") {
		t.Fatalf("switched off, still in the sitemap: %s", doc)
	}
	if c, err := a.MarketCityPage(ctx, cc, slug, "", 1, "zh"); err != nil || c.Total != 0 || c.Listed {
		t.Fatalf("switched off, the city: %+v %v", c, err)
	}
	searchOK(t, ann, true, "all")
	if h := pageAt(t, a, lp); h.Robots != "" {
		t.Fatalf("back on: %q", h.Robots)
	}

	// no picture: not listed
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET photos='[]' WHERE id=$1`, ids[1])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/market/%d", ids[1])); h.Robots != "noindex" {
		t.Fatalf("no picture: %q", h.Robots)
	}
	// held after reports: shown to no one, not listed
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET held=true WHERE id=$1`, ids[2])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/market/%d", ids[2])); h.Status != 200 || h.Robots != "noindex" || h.Body != "" {
		t.Fatalf("held: %d %q", h.Status, h.Robots)
	}
	// sold: a notice for 30 days, then gone
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET phase='sold', sold_at=now() WHERE id=$1`, ids[3])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/market/%d", ids[3])); h.Status != 200 || h.Robots != "noindex" || !strings.Contains(h.Body, "已经卖出") {
		t.Fatalf("sold: %d %q %s", h.Status, h.Robots, h.Body)
	}
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET sold_at=now() - interval '31 days' WHERE id=$1`, ids[3])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/market/%d", ids[3])); h.Status != 410 {
		t.Fatalf("sold long ago: %d", h.Status)
	}
	// taken down
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET status='removed' WHERE id=$1`, ids[4])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/market/%d", ids[4])); h.Status != 410 {
		t.Fatalf("removed: %d", h.Status)
	}
	if h := pageAt(t, a, "/market/999999999"); h.Status != 404 {
		t.Fatalf("no such listing: %d", h.Status)
	}

	// the platform keeps second-hand out
	seoRulesFor(t, a, func(r *app.SEORules) { r.IndexMarket = false })
	if h := pageAt(t, a, lp); h.Robots != "noindex" {
		t.Fatalf("second-hand kept out: %q", h.Robots)
	}
	if doc := sitemapDoc(t, a, "/sitemap-market.xml"); strings.Contains(doc, "<loc>") {
		t.Fatalf("second-hand kept out, the sitemap: %s", doc)
	}
}

// The plaza (§8.7) and people's pages (§8.8): a city's posts that say
// something, from people who allow it; a person's page with three of them
// and open to all; a post taken down is gone.
func TestSEOPlaza(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	s := cityStore(t, p, "chinese")
	cityStore(t, p, "chinese")
	cityStore(t, p, "drinks")
	p.mode(t, "open", "")
	_, slug := citySlug(t, s)
	base := "/plaza/" + cc + "/" + slug
	ann := eater(t, s)
	handle := handleOf(t, ann)

	// the app knows the city's address
	list, err := a.PlazaCities(ctx, 0, nil, "zh")
	noErr(t, err)
	found := false
	for _, c := range list.Countries {
		for _, x := range c.Cities {
			if x.Slug == slug && strings.EqualFold(x.Country, cc) {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("no city %s in %+v", slug, list.Countries)
	}

	var good []int64
	for _, body := range []string{"第一次来这家店，味道很不错", "第二次来，招牌菜还是那么好吃", "第三次来，带朋友一起吃饭"} {
		x, err := customerPost(t, ann, s, body+" "+word("#"))
		noErr(t, err)
		if x.Status != "published" {
			t.Fatalf("%s: %s", body, x.Status)
		}
		good = append(good, x.ID)
	}
	thin, err := customerPost(t, ann, s, "好吃")
	noErr(t, err)

	// the city: its posts that say something
	h := pageAt(t, a, base)
	if h.Status != 200 || h.Robots != "" || h.Canonical != "https://order.test"+base || !strings.Contains(h.Title, p.city) {
		t.Fatalf("plaza city: %d %q %q %q", h.Status, h.Robots, h.Canonical, h.Title)
	}
	if !strings.Contains(h.Body, fmt.Sprintf(`/p/%d"`, good[0])) || strings.Contains(h.Body, fmt.Sprintf(`/p/%d"`, thin.ID)) {
		t.Fatalf("plaza city posts: %s", h.Body)
	}
	if page := pageLD(t, h)["@graph"].([]any)[0].(map[string]any); page["@type"] != "CollectionPage" {
		t.Fatalf("plaza city data: %v", page)
	}
	if h := pageAt(t, a, "/plaza"); !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("plaza home lacks the city: %s", h.Body)
	}
	if h := pageAt(t, a, "/plaza/"+cc+"/no-such-city"); h.Status != 404 {
		t.Fatalf("no such city: %d", h.Status)
	}

	// a post: its writer's page and the store it is about
	pp := fmt.Sprintf("/p/%d", good[0])
	h = pageAt(t, a, pp)
	if h.Status != 200 || h.Robots != "" || !strings.HasSuffix(h.Canonical, pp) || !strings.Contains(h.Body, `href="/u/`+handle+`"`) {
		t.Fatalf("post: %d %q %q %s", h.Status, h.Robots, h.Canonical, h.Body)
	}
	post := pageLD(t, h)
	author := post["author"].(map[string]any)
	if post["@type"] != "DiscussionForumPosting" || author["url"] != "https://order.test/u/"+handle {
		t.Fatalf("post data: %v", post)
	}
	if h := pageAt(t, a, fmt.Sprintf("/p/%d", thin.ID)); h.Status != 200 || h.Robots != "noindex" {
		t.Fatalf("a thin post: %d %q", h.Status, h.Robots)
	}

	// the person's page: three posts, open to all
	h = pageAt(t, a, "/u/"+handle)
	if h.Status != 200 || h.Robots != "" || h.Canonical != "https://order.test/u/"+handle {
		t.Fatalf("person: %d %q %q", h.Status, h.Robots, h.Canonical)
	}
	if v := pageLD(t, h); v["@type"] != "ProfilePage" {
		t.Fatalf("person data: %v", v)
	}
	doc := sitemapDoc(t, a, "/sitemap-plaza.xml")
	for _, want := range []string{"<loc>https://order.test" + base + "</loc>", fmt.Sprintf("/p/%d</loc>", good[1]), "<loc>https://order.test/u/" + handle + "</loc>"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("plaza sitemap lacks %s: %s", want, doc)
		}
	}
	if strings.Contains(doc, fmt.Sprintf("/p/%d</loc>", thin.ID)) {
		t.Fatal("a thin post is in the sitemap")
	}
	// only to the last 30 days: the page is not listed
	searchOK(t, ann, true, "month")
	if h := pageAt(t, a, "/u/"+handle); h.Robots != "noindex" {
		t.Fatalf("a page for the last 30 days: %q", h.Robots)
	}
	if h := pageAt(t, a, pp); h.Robots != "" || pageLD(t, h)["author"].(map[string]any)["url"] != nil {
		t.Fatalf("the post stays, without the page: %q", h.Robots)
	}

	// search engines turned off: posts, page and sitemap
	searchOK(t, ann, false, "all")
	if h := pageAt(t, a, pp); h.Robots != "noindex" || h.JSONLD != nil {
		t.Fatalf("switched off, the post: %q", h.Robots)
	}
	if h := pageAt(t, a, "/u/"+handle); h.Robots != "noindex" {
		t.Fatalf("switched off, the page: %q", h.Robots)
	}
	if h := pageAt(t, a, base); strings.Contains(h.Body, fmt.Sprintf(`/p/%d"`, good[0])) {
		t.Fatal("switched off, still in the city")
	}
	if doc := sitemapDoc(t, a, "/sitemap-plaza.xml"); strings.Contains(doc, fmt.Sprintf("/p/%d</loc>", good[0])) || strings.Contains(doc, "/u/"+handle) {
		t.Fatalf("switched off, the sitemap: %s", doc)
	}
	searchOK(t, ann, true, "all")

	// held, then taken down
	_, err = a.DB.Exec(ctx, `UPDATE posts SET held=true WHERE id=$1`, good[1])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/p/%d", good[1])); h.Status != 200 || h.Robots != "noindex" || h.Body != "" {
		t.Fatalf("held: %d %q", h.Status, h.Robots)
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='removed' WHERE id=$1`, good[2])
	noErr(t, err)
	if h := pageAt(t, a, fmt.Sprintf("/p/%d", good[2])); h.Status != 410 {
		t.Fatalf("removed: %d", h.Status)
	}
	// one listed post left: the page is not listed
	if h := pageAt(t, a, "/u/"+handle); h.Robots != "noindex" {
		t.Fatalf("one post: %q", h.Robots)
	}

	// the platform keeps customers' posts out; a store's stay
	brandPost := storePost(t, s, "本店今天上新，欢迎来尝 "+word("#"))
	seoRulesFor(t, a, func(r *app.SEORules) { r.IndexPlaza = false })
	if h := pageAt(t, a, pp); h.Robots != "noindex" {
		t.Fatalf("plaza kept out, the post: %q", h.Robots)
	}
	if h := pageAt(t, a, base); h.Robots != "noindex, follow" {
		t.Fatalf("plaza kept out, the city: %q", h.Robots)
	}
	if h := pageAt(t, a, fmt.Sprintf("/p/%d", brandPost)); h.Robots != "" {
		t.Fatalf("plaza kept out, a store's post: %q", h.Robots)
	}
	doc = sitemapDoc(t, a, "/sitemap-plaza.xml")
	if strings.Contains(doc, pp+"</loc>") || !strings.Contains(doc, fmt.Sprintf("/p/%d</loc>", brandPost)) {
		t.Fatalf("plaza kept out, the sitemap: %s", doc)
	}
}

// What customers write is told to search engines too (§9.3): a listing,
// a post and a person's page that changed.
func TestSEONotifyCommunity(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	m := newMarket(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	for range 2 {
		m.p.in(t, newStore(t, false), 0.01)
	}
	m.p.mode(t, "open", "")
	ann := m.seller(t)
	l := m.list(t, ann, "二手婴儿车")
	post, err := customerPost(t, ann, m.s, "今天在这家店吃得很开心 "+word("#"))
	noErr(t, err)
	handle := handleOf(t, ann)

	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			URLs []string `json:"urlList"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &v)
		mu.Lock()
		got = append(got, v.URLs...)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	old := app.IndexNowURL
	app.IndexNowURL = srv.URL
	t.Cleanup(func() { app.IndexNowURL = old })

	_, err = a.SEONotify(ctx) // makes sure the cursor is there
	noErr(t, err)
	// changed two minutes ago, after the cursor
	_, err = a.DB.Exec(ctx, `UPDATE market_listings SET seo_at = now() - interval '2 minutes' WHERE id=$1`, l.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE posts SET seo_at = now() - interval '2 minutes', publish_at = now() - interval '2 minutes' WHERE id=$1`, post.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET seo_at = now() - interval '2 minutes' WHERE customer_id=$1`, ann)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE seo_notify_state SET cursor_at = now() - interval '3 minutes' WHERE kind='indexnow'`)
	noErr(t, err)
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	seen := map[string]bool{}
	for _, u := range got {
		seen[strings.Replace(u, "/zh/", "/", 1)] = true
	}
	for _, want := range []string{fmt.Sprintf("https://order.test/market/%d", l.ID), fmt.Sprintf("https://order.test/p/%d", post.ID),
		"https://order.test/u/" + handle} {
		if !seen[want] {
			t.Fatalf("told %v, want %s", got, want)
		}
	}
}
