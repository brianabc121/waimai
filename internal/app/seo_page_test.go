package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

var ldScript = regexp.MustCompile(`<script type="application/ld\+json" data-p>(.*?)</script>`)

// pageLD is the page's structured data.
func pageLD(t *testing.T, h *app.PageHead) map[string]any {
	t.Helper()
	m := ldScript.FindStringSubmatch(h.Tags())
	if m == nil {
		t.Fatalf("no structured data in %s", h.Tags())
	}
	var v map[string]any
	noErr(t, json.Unmarshal([]byte(m[1]), &v))
	return v
}

// seoApp is the app with a public address and a domain for the stores' own
// pages, as in production.
func seoApp(t *testing.T) *app.App {
	t.Helper()
	a := app.New(need(t).DB, "test-secret")
	a.PublicBaseURL, a.SiteDomain = "https://order.test", "shops.test"
	return a
}

// ldStore is the store in the page's @graph.
func ldStore(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	for _, x := range v["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] != "WebSite" {
			return m
		}
	}
	t.Fatalf("no store in %v", v)
	return nil
}

// The prices on a store's page for search engines are those the store page
// shows (docs/SEO_DESIGN.md §7.3): the brand's price of each product, read
// from StorefrontOf, never worked out; "from" where a choice costs more.
func TestSEOStorePrices(t *testing.T) {
	ctx := context.Background()
	b := newBrandStore(t)
	a := seoApp(t)
	var mainSlug, hcdSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, b.main).Scan(&mainSlug))
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, b.hcd).Scan(&hcdSlug))
	for _, x := range []struct {
		slug  string
		brand int64
		// hand-worked: the brand's price list (base 58.00; 好吃党 sells it at 52.00)
		want map[string]string
	}{
		{mainSlug, b.main, map[string]string{"小炒肉": "58.00", "米饭": "3.00", "tea": "69.00", "water": "30.00", "chicken": "169.00"}},
		{hcdSlug, b.hcd, map[string]string{"辣椒炒肉": "52.00", "米饭": "3.00"}},
	} {
		h, err := a.PageHead(ctx, "https://order.test", "order.test", "/mall/s/"+x.slug, "zh")
		noErr(t, err)
		// on the mall the store's page points at the brand's own page; read it there
		own, err := a.StoreHome(ctx, x.brand, "https://order.test")
		noErr(t, err)
		if h.Canonical != own {
			t.Fatalf("%s: canonical %s, want %s", x.slug, h.Canonical, own)
		}
		sf, err := a.StorefrontOf(ctx, x.slug, x.brand)
		noErr(t, err)
		shown := map[string]int64{}
		for _, c := range sf.Categories {
			for _, it := range c.Items {
				shown[it.Name] = it.Price
			}
		}
		ownHost := strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/")
		oh, err := a.PageHead(ctx, "https://"+ownHost, ownHost, "/", "zh")
		noErr(t, err)
		st := ldStore(t, pageLD(t, oh))
		got := map[string]string{}
		for _, s := range st["hasMenu"].(map[string]any)["hasMenuSection"].([]any) {
			for _, mi := range s.(map[string]any)["hasMenuItem"].([]any) {
				m := mi.(map[string]any)
				o := m["offers"].(map[string]any)
				name := m["name"].(string)
				p, _ := o["price"].(string)
				if o["@type"] == "AggregateOffer" {
					p = o["lowPrice"].(string)
				}
				got[name] = p
				if want := fmt.Sprintf("%d.%02d", shown[name]/100, shown[name]%100); p != want {
					t.Fatalf("%s %s: %s on the page for search engines, %s on the store page", x.slug, name, p, want)
				}
				if o["priceCurrency"] != sf.Branch.Currency {
					t.Fatalf("%s: currency %v", name, o["priceCurrency"])
				}
			}
		}
		for name, p := range x.want {
			if got[name] != p {
				t.Fatalf("%s %s: %q, want %q (all: %v)", x.slug, name, got[name], p, got)
			}
		}
		// a product whose required choice costs more is "from" its price
		if x.brand == b.main {
			if !strings.Contains(oh.Body, "₱169 起") {
				t.Fatalf("chicken is from its price: %s", oh.Body)
			}
		}
	}
}

// A store's page as the server writes it: the head in the page's language,
// the languages search engines are given, the first screen escaped, nothing
// private.
func TestSEOStorePage(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, true)
	a := seoApp(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`UPDATE branches SET country_code='TH', currency='THB', city='Bangkok', district='Sukhumvit', address='1 Sukhumvit Rd',
		phone='+66 2 123 4567', notice='<script>alert(1)</script> & more' WHERE id=$1`, s.branchID)
	exec(`UPDATE delivery_zones SET name='ZONE-NEVER-SHOWN' WHERE id=$1`, s.zoneID)
	var brandID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brandID))
	own, err := a.StoreHome(ctx, brandID, "https://order.test")
	noErr(t, err)
	host := strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/")
	page := func(uri, lang string) *app.PageHead {
		t.Helper()
		h, err := a.PageHead(ctx, "https://"+host, host, uri, lang)
		noErr(t, err)
		return h
	}

	h := page("/", "zh")
	if h.Status != 200 || h.Lang != "zh" || h.Canonical != own || h.Robots != "" {
		t.Fatalf("own page: %+v", h)
	}
	if !strings.HasPrefix(h.Title, "T（Sukhumvit） - 外卖、自取") {
		t.Fatalf("title: %q", h.Title)
	}
	// a Thai store is given in Chinese, Traditional Chinese, English and Thai
	var langs []string
	for _, x := range h.Alternates {
		langs = append(langs, x.Lang+"="+x.URL)
	}
	want := []string{"zh-Hans=" + own + "zh/", "zh-Hant=" + own + "zh-Hant/", "en=" + own + "en/", "th=" + own + "th/", "x-default=" + own}
	if strings.Join(langs, " ") != strings.Join(want, " ") {
		t.Fatalf("alternates %v, want %v", langs, want)
	}
	doc := h.InPage(`<!doctype html><html lang="zh-CN"><head><title>外卖点餐</title></head><body><div id="app"></div></body></html>`)
	for _, w := range []string{`<html lang="zh-CN" dir="ltr">`, `<h1>T</h1>`, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; more", `href="tel:&#43;6621234567"`,
		`<link rel="alternate" hreflang="th" href="` + own + `th/" data-p />`, `"@type":"Restaurant"`} {
		if !strings.Contains(doc, w) {
			t.Fatalf("want %q in %s", w, doc)
		}
	}
	for _, not := range []string{"<script>alert", "ZONE-NEVER-SHOWN", "外卖点餐"} {
		if strings.Contains(doc, not) {
			t.Fatalf("%q should not be in %s", not, doc)
		}
	}

	// in Thai: the page in Thai, its own address; Japanese is not given for
	// this store (shown, not listed)
	if h := page("/th/", "en"); h.Lang != "th" || h.Canonical != own+"th/" || h.Robots != "" || len(h.Alternates) != 5 {
		t.Fatalf("th: %+v", h)
	}
	if h := page("/ja/", "en"); h.Lang != "ja" || h.Robots != "noindex" || h.Alternates != nil {
		t.Fatalf("ja: %+v", h)
	}
	// a language the store does not translate its goods into is not given
	exec(`UPDATE branches SET menu_langs_off='{th}' WHERE id=$1`, s.branchID)
	if h := page("/th/", "en"); h.Robots != "noindex" {
		t.Fatalf("th off: %+v", h)
	}
	if h := page("/", "en"); len(h.Alternates) != 4 {
		t.Fatalf("alternates without th: %+v", h.Alternates)
	}
	// the visitor's language for an address without one
	if h := page("/", "ja"); h.Lang != "ja" || h.Canonical != own {
		t.Fatalf("visitor in Japanese: %+v", h)
	}
}

// A job's page for search engines (docs/SEO_DESIGN.md §7.6): JobPosting while
// it is open, until the day it ends; a job that ended is shown, not listed;
// reading it there does not count as a view.
func TestSEOJobPage(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, true)
	a := seoApp(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`UPDATE branches SET country_code='PH', currency='PHP', city='Makati', address='1 Ayala Ave' WHERE id=$1`, s.branchID)
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO hire_posts (branch_id, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency,
			perks, permit, body, lang, status, expires_at, published_at)
		VALUES ($1, 'waiter', '服务员', 'full', 2, 1800000, 2200000, 'month', 'PHP', '{meals,housing}', 'have', '负责点单<和>上菜', 'zh',
			'published', now() + interval '30 days', now()) RETURNING id`, s.branchID).Scan(&id))
	h, err := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/jobs/%d", id), "zh")
	noErr(t, err)
	if h.Status != 200 || h.Robots != "" || !strings.HasSuffix(h.Canonical, fmt.Sprintf("/jobs/%d", id)) {
		t.Fatalf("job: %+v", h)
	}
	jp := pageLD(t, h)
	var expires time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT date_trunc('second', expires_at) FROM hire_posts WHERE id=$1`, id).Scan(&expires))
	base := jp["baseSalary"].(map[string]any)["value"].(map[string]any)
	if jp["@type"] != "JobPosting" || jp["employmentType"] != "FULL_TIME" || base["minValue"] != 18000.0 || base["maxValue"] != 22000.0 ||
		base["unitText"] != "MONTH" || !strings.Contains(jp["description"].(string), "&lt;和&gt;") {
		t.Fatalf("JobPosting: %v", jp)
	}
	// in the store's time, the same moment
	if v, err := time.Parse(time.RFC3339, jp["validThrough"].(string)); err != nil || !v.Equal(expires) {
		t.Fatalf("validThrough %s, expires %s", jp["validThrough"], expires)
	}
	if !strings.Contains(h.Body, "₱18,000–22,000/月") || !strings.Contains(h.Body, "包吃") {
		t.Fatalf("job body: %s", h.Body)
	}
	var views int
	noErr(t, a.DB.QueryRow(ctx, `SELECT views FROM hire_posts WHERE id=$1`, id).Scan(&views))
	if views != 0 {
		t.Fatalf("the server's page counted %d views", views)
	}

	// filled: shown, not listed, no JobPosting
	exec(`UPDATE hire_posts SET phase='full' WHERE id=$1`, id)
	h, err = a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/jobs/%d", id), "zh")
	noErr(t, err)
	if h.Status != 200 || h.Robots != "noindex" || h.JSONLD != nil {
		t.Fatalf("filled job: %+v", h)
	}
	// deleted: gone; never was: not found
	exec(`UPDATE hire_posts SET status='deleted' WHERE id=$1`, id)
	if h, _ := a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/jobs/%d", id), "zh"); h.Status != 410 {
		t.Fatalf("deleted job: %+v", h)
	}
	if h, _ := a.PageHead(ctx, "https://order.test", "order.test", "/jobs/999999999", "zh"); h.Status != 404 {
		t.Fatalf("no such job: %+v", h)
	}
}
