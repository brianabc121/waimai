package httpapi_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/httpapi"
)

const seoIndex = `<!doctype html><html><head><meta charset="utf-8"><title>外卖点餐</title></head><body><div id="app"></div></body></html>`

// seoSite is a site with a public address and a domain for the stores' own
// pages, as in production.
func seoSite(t *testing.T, cfg config.Config) (*app.App, string) {
	t.Helper()
	sa := app.New(a.DB, "test-secret")
	sa.PublicBaseURL = "https://order.test"
	sa.SiteDomain = "shops.test"
	srv := httptest.NewServer(httpapi.NewServer(sa, cfg, httpapi.NewHub()).Router())
	t.Cleanup(srv.Close)
	return sa, srv.URL
}

type seoPage struct {
	status int
	h      http.Header
	body   string
}

func (p seoPage) has(t *testing.T, what string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(p.body, w) {
			t.Fatalf("%s: want %q in:\n%s", what, w, p.body)
		}
	}
}

func (p seoPage) lacks(t *testing.T, what string, not ...string) {
	t.Helper()
	for _, w := range not {
		if strings.Contains(p.body, w) {
			t.Fatalf("%s: %q should not be in:\n%s", what, w, p.body)
		}
	}
}

func seoGet(t *testing.T, base, host, uri string, headers ...string) seoPage {
	t.Helper()
	req, _ := http.NewRequest("GET", base+uri, nil)
	req.Host = host
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return seoPage{resp.StatusCode, resp.Header, string(b)}
}

// What search engines get (docs/SEO_DESIGN.md §5, §9): the address a store is
// known by, noindex where it must not be listed, 404, 410 and 301, robots.txt
// and the sitemaps per host, the private pages kept out.
func TestSEOPages(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(seoIndex), 0o644); err != nil {
		t.Fatal(err)
	}
	sa, base := seoSite(t, config.Config{StaticDir: dir})
	const mall = "order.test"
	get := func(host, uri string) seoPage { t.Helper(); return seoGet(t, base, host, uri) }
	noOf := func(f *fixture) int {
		t.Helper()
		var no int
		if err := a.DB.QueryRow(ctx, `SELECT store_no FROM branches WHERE id=$1`, f.branchID).Scan(&no); err != nil {
			t.Fatal(err)
		}
		return no
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}

	// an open city of the plaza in Thailand: the plaza's page and its Thai
	// one are public once a city is listed, also on a new database
	_, thPlaza := newFixture(t).plazaCity(t, "TH")
	var wasOpen string
	if err := a.DB.QueryRow(ctx, `SELECT open FROM plazas WHERE id=$1`, thPlaza).Scan(&wasOpen); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE plazas SET open='on' WHERE id=$1`, thPlaza)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE plazas SET open=$2 WHERE id=$1`, thPlaza, wasOpen)
	})

	f := newFixture(t)
	no := noOf(f)
	own := fmt.Sprintf("%d.shops.test", no)
	home := "https://" + own + "/"
	canon := func(u string) string { return `<link rel="canonical" href="` + u + `" data-p />` }

	// the store in the mall points at the store's own page, also for a
	// product; people and every crawler get the same page
	p := get(mall, "/mall/s/"+f.slug)
	if p.status != 200 || p.h.Get("Link") != "<"+home+">; rel=\"canonical\"" || p.h.Get("X-Robots-Tag") != "" {
		t.Fatalf("store in the mall: %d %v", p.status, p.h)
	}
	p.has(t, "store in the mall", canon(home), `<meta property="og:title" content="H" data-p />`, `<h1>H</h1>`, `"@type":"BreadcrumbList"`)
	p.lacks(t, "store in the mall", "外卖点餐", `name="robots"`)
	p = get(mall, fmt.Sprintf("/mall/s/%s?item=%d&utm_source=fb", f.slug, f.itemID))
	p.has(t, "a product", canon(home), "<title>tea</title>")
	// the offers page is followed, not listed
	p = get(mall, "/mall/s/"+f.slug+"/offers")
	p.has(t, "offers", `<meta name="robots" content="noindex, follow" data-p />`)
	p.lacks(t, "offers", "canonical")

	// the store's own page is the address; its offers page and the owner's
	// link to try ordering are not listed
	get(own, "/").has(t, "own page", canon(home), `content="H"`)
	get(own, "/offers").has(t, "own offers", `content="noindex, follow"`)
	get(own, "/?try=x").has(t, "try link", canon(home), `<meta name="robots" content="noindex" data-p />`)

	// the old link: the store's own page, keeping the product; adding to an
	// order stays in the mall; on the own page, its home
	p = get(mall, fmt.Sprintf("/s/%s?item=%d", f.slug, f.itemID))
	if want := fmt.Sprintf("https://%s/?item=%d", own, f.itemID); p.status != 301 || p.h.Get("Location") != want {
		t.Fatalf("old link: %d %s", p.status, p.h.Get("Location"))
	}
	if p = get(mall, "/s/"+f.slug+"/offers"); p.status != 301 || p.h.Get("Location") != "https://"+own+"/offers" {
		t.Fatalf("old offers link: %d %s", p.status, p.h.Get("Location"))
	}
	if p = get(mall, "/s/"+f.slug+"?append=abc"); p.status != 301 || p.h.Get("Location") != "/mall/s/"+f.slug+"?append=abc" {
		t.Fatalf("old link to add to an order: %d %s", p.status, p.h.Get("Location"))
	}
	if p = get(own, "/s/"+f.slug+"?item=1"); p.status != 301 || p.h.Get("Location") != "/?item=1" {
		t.Fatalf("old link on the own page: %d %s", p.status, p.h.Get("Location"))
	}
	if p = get(own, "/mall/s/"+f.slug); p.status != 301 || p.h.Get("Location") != "/" {
		t.Fatalf("the mall's address on the own page: %d %s", p.status, p.h.Get("Location"))
	}

	// the storefront tells the page the same address
	sf := seoGet(t, base, mall, "/api/v1/stores/"+f.slug)
	if !strings.Contains(sf.body, `"canonical":"`+home+`"`) {
		t.Fatalf("storefront canonical: %s", sf.body[:200])
	}

	// robots.txt and the sitemaps, per host
	r := get(mall, "/robots.txt")
	r.has(t, "robots", "Disallow: /merchant\n", "Disallow: /o/\n", "Disallow: /me$\n", "Allow: /\n", "Sitemap: https://order.test/sitemap.xml\n")
	r.lacks(t, "robots", "Disallow: /\n")
	get(own, "/robots.txt").has(t, "own robots", "Sitemap: https://"+own+"/sitemap.xml\n")
	get(mall, "/sitemap.xml").has(t, "sitemap index", "<sitemapindex", "<loc>https://order.test/sitemap-stores.xml</loc>", "<loc>https://order.test/sitemap-mall.xml</loc>")
	get(mall, "/sitemap-mall.xml").has(t, "mall sitemap", "<loc>https://order.test/</loc>")
	get(mall, "/sitemap-stores.xml").has(t, "stores sitemap", "<loc>"+home+"</loc>")
	get(own, "/sitemap.xml").has(t, "own sitemap", "<urlset", "<loc>"+home+"</loc>")
	if p = get(own, "/sitemap-stores.xml"); p.status != 404 {
		t.Fatalf("own page has no stores sitemap: %d", p.status)
	}
	if p = get(mall, "/"); p.status != 200 {
		t.Fatalf("mall home %d", p.status)
	}
	p.has(t, "mall home", canon("https://order.test/"), "<title>Hippo Order - Delivery &amp; Pickup from Restaurants Near You</title>",
		`<a href="/jobs">Jobs</a>`, `"@type":"Organization"`)

	// a domain of the merchant's own is the address (§5.2); the number page
	// stays, pointing at it, and lists nothing
	domain := strings.ToLower(f.slug) + ".eat.test"
	exec(`INSERT INTO branch_domains (branch_id, kind, domain, status, verified_at) VALUES ($1, 'own', $2, 'active', now())`, f.branchID, domain)
	dhome := "https://" + domain + "/"
	get(mall, "/mall/s/"+f.slug).has(t, "store with a domain", canon(dhome))
	get(own, "/").has(t, "number page with a domain", canon(dhome))
	get(domain, "/").has(t, "own domain", canon(dhome))
	get(own, "/sitemap.xml").lacks(t, "number page sitemap", "<loc>")
	get(domain, "/sitemap.xml").has(t, "own domain sitemap", "<loc>"+dhome+"</loc>")
	get(domain, "/robots.txt").has(t, "own domain robots", "Sitemap: https://"+domain+"/sitemap.xml")
	get(mall, "/sitemap-stores.xml").lacks(t, "stores sitemap", own, domain)

	// the platform changes the slug: the old address leads to the new one
	newSlug := f.slug + "-new"
	exec(`UPDATE branches SET slug=$2 WHERE id=$1`, f.branchID, newSlug)
	if p = get(mall, "/mall/s/"+f.slug+"/offers?x=1"); p.status != 301 || p.h.Get("Location") != "/mall/s/"+newSlug+"/offers?x=1" {
		t.Fatalf("old slug: %d %s", p.status, p.h.Get("Location"))
	}
	if p = get(mall, "/mall/s/"+newSlug); p.status != 200 {
		t.Fatalf("new slug: %d", p.status)
	}
	// and back: the slug is the store's own again
	exec(`UPDATE branches SET slug=$2 WHERE id=$1`, f.branchID, f.slug)
	if p = get(mall, "/mall/s/"+f.slug); p.status != 200 {
		t.Fatalf("slug taken back: %d", p.status)
	}
	if p = get(mall, "/mall/s/"+newSlug); p.status != 301 || p.h.Get("Location") != "/mall/s/"+f.slug {
		t.Fatalf("the second old slug: %d %s", p.status, p.h.Get("Location"))
	}

	// a store getting ready, a merchant the platform stopped: shown, not listed
	g := newFixture(t)
	exec(`UPDATE branches SET opened_at=NULL WHERE id=$1`, g.branchID)
	gown := fmt.Sprintf("%d.shops.test", noOf(g))
	get(mall, "/mall/s/"+g.slug).has(t, "getting ready", `<meta name="robots" content="noindex" data-p />`)
	get(mall, "/sitemap-stores.xml").lacks(t, "stores sitemap", gown)
	get(gown, "/sitemap.xml").lacks(t, "getting ready sitemap", "<loc>")
	s := newFixture(t)
	exec(`UPDATE merchants SET status='suspended' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	if p = get(mall, "/mall/s/"+s.slug); p.status != 200 || p.h.Get("X-Robots-Tag") != "noindex" {
		t.Fatalf("stopped merchant: %d %v", p.status, p.h)
	}

	// never was: 404; gone: 410; both still the page, which says so
	if p = get(mall, "/mall/s/no-such-"+f.slug); p.status != 404 {
		t.Fatalf("no such store: %d", p.status)
	}
	p.has(t, "404", `<div id="app"></div>`, `<meta name="robots" content="noindex" data-p />`)
	d := newFixture(t)
	dno := noOf(d)
	exec(`UPDATE branches SET deleted_at=now() WHERE id=$1`, d.branchID)
	if p = get(mall, "/mall/s/"+d.slug); p.status != 410 {
		t.Fatalf("deleted store: %d", p.status)
	}
	if p = get(mall, "/s/"+d.slug); p.status != 410 {
		t.Fatalf("deleted store's old link: %d", p.status)
	}
	if p = get(fmt.Sprintf("%d.shops.test", dno), "/"); p.status != 410 {
		t.Fatalf("deleted store's own page: %d", p.status)
	}
	if p = get("999999999.shops.test", "/"); p.status != 404 {
		t.Fatalf("a number that never was: %d", p.status)
	}
	exec(`UPDATE brands SET status='disabled' WHERE branch_id=$1 AND is_main`, s.branchID)
	if p = get(mall, "/mall/s/"+s.slug); p.status != 410 {
		t.Fatalf("stopped brand: %d", p.status)
	}

	// private pages: kept out, their address not given away
	for _, u := range []string{"/o/secret", "/me", "/me/wallet/balance", "/checkout", "/mall/s/" + f.slug + "/checkout", "/merchant/orders", "/market/new", "/market/12/edit", "/t/abc", "/q/t/abc"} {
		p := get(mall, u)
		if p.status != 200 || p.h.Get("X-Robots-Tag") != "noindex, nofollow" || p.h.Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
			t.Fatalf("%s: %d %v", u, p.status, p.h)
		}
	}
	for _, u := range []string{"/plaza", "/menu-x", "/media", "/th/plaza"} {
		if p := get(mall, u); p.h.Get("X-Robots-Tag") != "" {
			t.Fatalf("%s is public: %v", u, p.h)
		}
	}
	// a listing that never was (docs/SEO_DESIGN.md §8.6)
	if p := get(mall, "/market/999999999"); p.status != 404 {
		t.Fatalf("no such listing: %d", p.status)
	}

	// in a language: the page in it, its address in it, the others listed;
	// the private pages under a language are kept out too (§5.3)
	p = get(domain, "/zh/")
	if p.status != 200 || p.h.Get("Content-Language") != "zh-CN" || p.h.Get("Vary") != "" {
		t.Fatalf("own page in Chinese: %d %v", p.status, p.h)
	}
	p.has(t, "own page in Chinese", canon(dhome+"zh/"), `<html lang="zh-CN" dir="ltr">`, `<link rel="alternate" hreflang="x-default" href="`+dhome+`" data-p />`,
		`<link rel="alternate" hreflang="zh-Hant" href="`+dhome+`zh-Hant/" data-p />`)
	get(domain, "/ar/").has(t, "own page in Arabic", `<html lang="ar" dir="rtl">`, `<meta name="robots" content="noindex" data-p />`)
	get(mall, "/th/mall/s/"+f.slug).has(t, "store in the mall in Thai", canon(dhome+"th/"), `<a href="/th/">`)
	if p = get(mall, "/zh/s/"+f.slug+"?item=1"); p.status != 301 || p.h.Get("Location") != "https://"+domain+"/zh/?item=1" {
		t.Fatalf("old link in Chinese: %d %s", p.status, p.h.Get("Location"))
	}
	for _, u := range []string{"/th/checkout", "/zh-Hant/me", "/en/mall/s/" + f.slug + "/checkout", "/ja/o/secret"} {
		if p := get(mall, u); p.status != 200 || p.h.Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Fatalf("%s: %d %v", u, p.status, p.h)
		}
	}
	get(mall, "/robots.txt").has(t, "robots in languages", "Disallow: /th/checkout\n", "Disallow: /zh-Hant/me$\n", "Disallow: /km/o/\n")
	// without a language in the address: the visitor's (the cookie they chose,
	// else their browser's), and caches are told so
	p = seoGet(t, base, domain, "/", "Cookie", "lang=zh", "Accept-Language", "ja")
	if p.h.Get("Content-Language") != "zh-CN" || p.h.Get("Vary") != "Accept-Language, Cookie" {
		t.Fatalf("visitor's language: %v", p.h)
	}
	p.has(t, "visitor's language", "<title>H - 外卖、自取，在线点餐</title>", canon(dhome))
	seoGet(t, base, domain, "/", "Accept-Language", "ja-JP,ja;q=0.9").has(t, "browser's language", `<html lang="ja" dir="ltr">`, canon(dhome))

	// a store's post: its page, the mall's address; a customer's waits for
	// their privacy switch (the plain page); one taken down is gone
	var brandID, postID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, f.branchID).Scan(&brandID); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.QueryRow(ctx, `INSERT INTO posts (author, branch_id, brand_id, body, lang, status) VALUES ('brand', $1, $2, '新品<上市>', 'zh', 'published')
		RETURNING id`, f.branchID, brandID).Scan(&postID); err != nil {
		t.Fatal(err)
	}
	p = get(mall, fmt.Sprintf("/p/%d", postID))
	if p.status != 200 {
		t.Fatalf("post: %d", p.status)
	}
	p.has(t, "post", canon(fmt.Sprintf("https://order.test/zh/p/%d", postID)), "新品&lt;上市&gt;", `<a href="`+dhome+`">`)
	get(own, "/").has(t, "store page lists its posts", fmt.Sprintf(`<a href="/p/%d">`, postID))
	exec(`UPDATE posts SET status='removed' WHERE id=$1`, postID)
	if p = get(mall, fmt.Sprintf("/p/%d", postID)); p.status != 410 {
		t.Fatalf("removed post: %d", p.status)
	}
	if p = get(mall, "/p/999999999"); p.status != 404 {
		t.Fatalf("no such post: %d", p.status)
	}

	// a test site keeps out of search engines altogether
	sa.SEONoIndex = "true"
	get(mall, "/robots.txt").has(t, "test robots", "Disallow: /\n")
	get(mall, "/mall/s/"+f.slug).has(t, "test site", `<meta name="robots" content="noindex" data-p />`)
	get(mall, "/sitemap-stores.xml").lacks(t, "test sitemap", "<loc>")
	if p := get(mall, "/plaza"); p.h.Get("X-Robots-Tag") != "noindex" {
		t.Fatalf("test site page: %v", p.h)
	}
	sa.SEONoIndex = ""
	// the tests' own server has no public address: a test site
	if site := newClient(t).want(200, "", "GET", "/site", nil); site["noindex"] != true {
		t.Fatalf("site without a public address: %v", site)
	}
}

// In production the pages start from the index.html Nginx serves, read
// through the Docker network and kept a few seconds; when it cannot be read
// Nginx serves the plain page (docs/SEO_DESIGN.md §6.2).
func TestSEOPageTemplate(t *testing.T) {
	var hits, fail atomic.Int32
	tpl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() == 1 {
			w.WriteHeader(500)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(seoIndex))
	}))
	defer tpl.Close()
	_, base := seoSite(t, config.Config{PageTemplateURL: tpl.URL + "/index.html"})
	f := newFixture(t)
	for i := 0; i < 3; i++ {
		p := seoGet(t, base, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug+"?item=1")
		if p.status != 200 || !strings.Contains(p.body, `<meta property="og:title" content="H" data-p />`) || !strings.Contains(p.body, `rel="canonical"`) {
			t.Fatalf("page: %d %s", p.status, p.body)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("index.html read %d times", hits.Load())
	}
	// the site comes with the page, so the app need not ask for it (§6.2)
	seoGet(t, base, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug).has(t, "boot", `<script type="application/json" id="boot">{"site":{"mode":"mall"`)
	req, _ := http.NewRequest("HEAD", base+"/__page", nil)
	req.Host = "order.test"
	req.Header.Set("X-Original-URI", "/mall/s/"+f.slug)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("HEAD: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	if p := seoGet(t, base, "order.test", "/__page", "X-Original-URI", "/mall/s/no-such-"+f.slug); p.status != 404 {
		t.Fatalf("no such store: %d", p.status)
	}

	// what was read for a page is kept a minute; the page is put together
	// anew each time
	_, base3 := seoSite(t, config.Config{PageTemplateURL: tpl.URL + "/index.html", PageCacheSeconds: "60"})
	seoGet(t, base3, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug).has(t, "cached", "<h1>H</h1>")
	if _, err := a.DB.Exec(context.Background(), `UPDATE branches SET name='H2' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	seoGet(t, base3, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug).has(t, "cached", "<h1>H</h1>")
	seoGet(t, base3, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug+"?x=1").has(t, "another address", "<h1>H2</h1>")
	seoGet(t, base, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug).has(t, "not kept", "<h1>H2</h1>")

	// the web server cannot be reached and there is no copy: Nginx's turn
	fail.Store(1)
	_, base2 := seoSite(t, config.Config{PageTemplateURL: tpl.URL + "/index.html"})
	if p := seoGet(t, base2, "order.test", "/__page", "X-Original-URI", "/mall/s/"+f.slug); p.status != 502 {
		t.Fatalf("no index.html: %d", p.status)
	}
	// a redirect needs no page
	if p := seoGet(t, base2, "order.test", "/__page", "X-Original-URI", "/s/"+f.slug); p.status != 301 {
		t.Fatalf("old link without index.html: %d", p.status)
	}
}
