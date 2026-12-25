package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/fx"
)

// 汇率 for search engines (docs/EXCHANGE_RATE_DESIGN.md §14): the first
// screen of /rates, a pair and /rates/about in plain HTML, which pairs are
// given to search engines (HL46), and the sitemap.
func TestFxPagesForSearchEngines(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	_, err = a.FxBackfillDue(ctx) // a year back: enough for 30 trading days
	noErr(t, err)
	// a store in the Philippines: the peso's pairs are listed
	m, err := a.CreateMerchant(ctx, app.NewMerchant{MerchantName: "XR", BranchName: "XR", Slug: uniq("xr"),
		Owner: app.NewUser{Username: uniq("xr"), Password: "password1", DisplayName: "XR"}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, m.BranchID)
	noErr(t, err)
	app.FxForgetForTest()
	s := seoApp(t)
	head := func(uri, lang string) *app.PageHead {
		t.Helper()
		h, err := s.PageHead(ctx, "https://order.test", "order.test", uri, lang)
		noErr(t, err)
		if h == nil {
			t.Fatalf("%s: no page", uri)
		}
		return h
	}
	for _, p := range []string{"/rates", "/rates/", "/rates/about", "/rates/cny-php", "/th/rates/php-cny", "/en/rates/about"} {
		if !app.IsPublicPage(p) {
			t.Errorf("%s is not a public page", p)
		}
	}
	for _, p := range []string{"/rates/cny", "/rates/cny-php-usd", "/rates/edit"} {
		if app.IsPublicPage(p) {
			t.Errorf("%s is a public page", p)
		}
	}

	// 1 yuan = 9.6… pesos: five figures, as on the page (HL16)
	day := fxLastWeekday(0)
	want := fx.StubPrice(day, "PHP") / fx.StubPrice(day, "CNY")
	v := strconv.FormatFloat(want, 'f', 4, 64)
	h := head("/rates/cny-php", "zh")
	if h.Status != http.StatusOK || h.Robots != "" || h.Kind != "rates" || h.Canonical != "https://order.test/rates/cny-php" {
		t.Fatalf("pair head: %+v", h)
	}
	if !strings.HasPrefix(h.Title, "人民币兑菲律宾比索汇率（CNY/PHP）今日 "+v+" - ") {
		t.Fatalf("title %q, want the number %s", h.Title, v)
	}
	if !strings.HasPrefix(h.Description, "今天 1 人民币 = "+v+" 菲律宾比索。最近 1 个月最高 ") {
		t.Fatalf("description %q", h.Description)
	}
	for _, x := range []string{"<h1>人民币兑菲律宾比索汇率</h1>", "1 人民币 = " + v + " 菲律宾比索", "数据日期 " + day,
		"30 个交易日", "<td>" + day + "</td><td>" + v + "</td>", "常用金额", `href="/rates/php-cny"`, `href="/rates/usd-php"`,
		`href="/rates/about"`, "frankfurter.dev"} {
		if !strings.Contains(h.Body, x) {
			t.Errorf("pair page has no %q", x)
		}
	}
	if got := strings.Count(h.Body, "<tr><td>"); got < 30 {
		t.Errorf("%d rows in the tables", got)
	}
	langs := map[string]string{}
	for _, alt := range h.Alternates {
		langs[alt.Lang] = alt.URL
	}
	if langs["zh-Hans"] == "" && langs["zh"] == "" || langs["zh-Hant"] != "https://order.test/zh-Hant/rates/cny-php" ||
		langs["en"] != "https://order.test/en/rates/cny-php" || langs["x-default"] != "https://order.test/rates/cny-php" || langs["fr"] != "" {
		t.Fatalf("languages %v", langs)
	}
	raw, _ := json.Marshal(h.JSONLD)
	for _, x := range []string{`"@type":"ExchangeRateSpecification"`, `"currency":"CNY"`, `"priceCurrency":"PHP"`, `"validFrom":"` + day + `"`, `"BreadcrumbList"`} {
		if !strings.Contains(string(raw), x) {
			t.Errorf("structured data has no %s: %s", x, raw)
		}
	}

	// the other way: 100 pesos, in French with its marks, not given in French
	h = head("/fr/rates/php-cny", "zh")
	if h.Lang != "fr" || h.Robots != "noindex" || len(h.Alternates) != 0 {
		t.Fatalf("French page: lang %s robots %q", h.Lang, h.Robots)
	}
	back := strings.Replace(strconv.FormatFloat(100/want, 'f', 3, 64), ".", ",", 1)
	if !strings.Contains(h.Body, "100 peso philippin = "+back+" yuan renminbi chinois") {
		t.Fatalf("French line, want %s: %s", back, h.Body[:min(400, len(h.Body))])
	}
	// a pair of two other moneys opens, not listed; capitals go to the page
	if h = head("/rates/myr-inr", "en"); h.Status != http.StatusOK || h.Robots != "noindex, follow" || h.JSONLD != nil {
		t.Fatalf("unlisted pair: %+v", h)
	}
	if h = head("/rates/CNY-php", "en"); h.Status != http.StatusMovedPermanently || h.Location != "/rates/cny-php" {
		t.Fatalf("capitals: %+v", h)
	}
	if h = head("/en/rates/CNY-PHP", "en"); h.Location != "/en/rates/cny-php" {
		t.Fatalf("capitals in English: %+v", h)
	}
	for _, p := range []string{"/rates/cny-cny", "/rates/qqq-php"} {
		if h = head(p, "en"); h.Status != http.StatusNotFound || h.Robots == "" {
			t.Fatalf("%s: %+v", p, h)
		}
	}

	// /rates: the platform's country, and each mall country's pairs
	h = head("/rates", "zh")
	if h.Robots != "" || !strings.HasPrefix(h.Title, "今日汇率：") || !strings.Contains(h.Body, `href="/rates/cny-php"`) ||
		!strings.Contains(h.Body, "菲律宾 · 菲律宾比索") || !strings.Contains(h.Body, "1 人民币 = "+v+" 菲律宾比索") {
		t.Fatalf("rates home: %+v", h)
	}
	if raw, _ := json.Marshal(h.JSONLD); !strings.Contains(string(raw), `"WebPage"`) {
		t.Fatalf("home's structured data %s", raw)
	}
	// /rates/about: the six questions, as FAQPage
	h = head("/en/rates/about", "zh")
	if h.Robots != "" || h.Lang != "en" || !strings.Contains(h.Body, "<h2>What these numbers are</h2>") || h.Canonical != "https://order.test/en/rates/about" {
		t.Fatalf("about: %+v", h)
	}
	raw, _ = json.Marshal(h.JSONLD)
	if !strings.Contains(string(raw), `"FAQPage"`) || strings.Count(string(raw), `"@type":"Question"`) != 6 {
		t.Fatalf("about's structured data %s", raw)
	}

	// the sitemap: the pages and the listed pairs, both ways, as of the last day
	doc := sitemapDoc(t, s, "/sitemap-rates.xml")
	for _, x := range []string{"https://order.test/rates</loc>", "https://order.test/rates/about</loc>", "https://order.test/rates/cny-php</loc>",
		"https://order.test/rates/php-cny</loc>", "https://order.test/rates/php-aud</loc>", day} {
		if !strings.Contains(doc, x) {
			t.Errorf("sitemap has no %s", x)
		}
	}
	if strings.Contains(doc, "myr-inr") {
		t.Error("an unlisted pair is in the sitemap")
	}
	if idx := sitemapDoc(t, s, "/sitemap.xml"); !strings.Contains(idx, "https://order.test/sitemap-rates.xml") {
		t.Error("the index has no rates sitemap")
	}
}
