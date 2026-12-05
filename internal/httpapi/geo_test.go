package httpapi_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/httpapi"
	"net/http/httptest"
)

// What the public pages count (docs/GEO_DESIGN.md §5): an AI reading a
// store's page for someone, kept for the store; a visit sent from ChatGPT
// or Perplexity, also through Nginx's /__page; a crawler reading robots.txt,
// which says what the pages may be used for; a page that is gone, by its
// status. The platform's "AI 搜索" tab opens.
func TestGeoCounting(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(seoIndex), 0o644); err != nil {
		t.Fatal(err)
	}
	sa := app.New(a.DB, "test-secret")
	sa.PublicBaseURL, sa.SiteDomain = "https://order.test", "shops.test"
	s := httpapi.NewServer(sa, config.Config{StaticDir: dir}, httpapi.NewHub())
	g := sa.NewGeoTally(t.Logf)
	s.Geo = g
	// the test's requests come from this machine: as if ChatGPT read from it (R34)
	if err := g.Trust("ChatGPT-User", "127.0.0.0/8", "::1/128"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Router())
	t.Cleanup(srv.Close)
	const mall = "order.test"
	const (
		reader = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot"
		search = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot"
		google = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
		phone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	)
	f := newFixture(t)
	var brandID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, f.branchID).Scan(&brandID); err != nil {
		t.Fatal(err)
	}
	store := "/mall/s/" + f.slug
	if p := seoGet(t, srv.URL, mall, store, "User-Agent", reader); p.status != 200 {
		t.Fatalf("store for ChatGPT-User: %d", p.status)
	}
	seoGet(t, srv.URL, mall, store+"?utm_source=chatgpt.com", "User-Agent", phone)
	seoGet(t, srv.URL, mall, store, "User-Agent", phone, "Referer", "https://www.perplexity.ai/")
	seoGet(t, srv.URL, mall, store, "User-Agent", phone, "Referer", "https://www.google.com/")
	// through Nginx
	if p := seoGet(t, srv.URL, mall, "/__page", "X-Original-URI", store+"?utm_source=claude", "User-Agent", phone); p.status != 200 {
		t.Fatalf("/__page: %d", p.status)
	}
	r := seoGet(t, srv.URL, mall, "/robots.txt", "User-Agent", search)
	r.has(t, "robots", "User-agent: *\nContent-Signal: search=yes, ai-input=")
	seoGet(t, srv.URL, mall, "/sitemap.xml", "User-Agent", search)
	if p := seoGet(t, srv.URL, mall, "/mall/s/no-such-store-"+f.slug, "User-Agent", google); p.status != 404 {
		t.Fatalf("gone store: %d", p.status)
	}
	if err := g.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	count := func(q string, args ...any) int64 {
		t.Helper()
		var n int64
		if err := a.DB.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT coalesce(sum(n), 0) FROM geo_bot_hits WHERE brand_id=$1 AND bot='ChatGPT-User' AND class='user' AND kind='store' AND status=200`, brandID); n != 1 {
		t.Fatalf("ChatGPT-User reads of the store: %d", n)
	}
	if n := count(`SELECT coalesce(sum(n), 0) FROM geo_visits WHERE brand_id=$1 AND ai='chatgpt' AND kind='store'`, brandID); n != 1 {
		t.Fatalf("visits from ChatGPT: %d", n)
	}
	if n := count(`SELECT coalesce(sum(n), 0) FROM geo_visits WHERE brand_id=$1 AND ai='claude' AND kind='store'`, brandID); n != 1 {
		t.Fatalf("visits from Claude, by the page's own address: %d", n)
	}
	if n := count(`SELECT coalesce(sum(n), 0) FROM geo_visits WHERE brand_id=$1`, brandID); n != 3 {
		t.Fatalf("visits from AIs: %d", n)
	}
	if n := count(`SELECT coalesce(sum(n), 0) FROM geo_bot_hits WHERE bot='OAI-SearchBot' AND kind IN ('robots', 'sitemap') AND status=200
		AND day = (now() AT TIME ZONE 'UTC')::date`); n < 2 {
		t.Fatalf("OAI-SearchBot reading robots.txt and the sitemap: %d", n)
	}
	if n := count(`SELECT coalesce(sum(n), 0) FROM geo_bot_hits WHERE bot='Googlebot' AND kind='store' AND status=404
		AND day = (now() AT TIME ZONE 'UTC')::date`); n < 1 {
		t.Fatalf("Googlebot's 404: %d", n)
	}

	// the platform's tab; not for a store
	out := adminClient(t).want(200, "", "GET", "/admin/seo/ai", nil)
	if bots, _ := out["bots"].([]any); len(bots) < 12 || out["signal"] == "" {
		t.Fatalf("AI tab: %v", out)
	}
	login(t, f.owner).want(401, "UNAUTHENTICATED", "GET", "/admin/seo/ai", nil)
}

// The "AI 抽查" routes (docs/GEO_DESIGN.md §8): the platform's alone; what
// a question may hold and the cap are checked here too.
func TestGeoCheckRoutes(t *testing.T) {
	f := newFixture(t)
	admin := adminClient(t)
	out := admin.want(200, "", "GET", "/admin/seo/check", nil)
	set, _ := out["settings"].(map[string]any)
	if set == nil || set["cap_usd"] == nil {
		t.Fatalf("AI check: %v", out)
	}
	if qs, _ := out["questions"].([]any); len(qs) == 0 {
		t.Fatalf("no questions: %v", out)
	}
	login(t, f.owner).want(401, "UNAUTHENTICATED", "GET", "/admin/seo/check", nil)
	login(t, f.owner).want(401, "UNAUTHENTICATED", "POST", "/admin/seo/check/run", map[string]any{})
	admin.want(422, "VALIDATION", "PUT", "/admin/seo/check", map[string]any{"enabled": false, "cap_usd": 0, "local_langs": true})
	admin.want(422, "GEO_PLACEHOLDER", "POST", "/admin/seo/check/questions", map[string]any{"kind": "store", "lang": "zh", "text": "{城市}有什么好吃的？", "enabled": true})
	admin.want(422, "GEO_PLACEHOLDER", "POST", "/admin/seo/check/questions", map[string]any{"kind": "store", "lang": "en", "text": "{category} delivery near me", "enabled": true})
	admin.want(404, "NOT_FOUND", "GET", "/admin/seo/check/answers/999999999", nil)
}
