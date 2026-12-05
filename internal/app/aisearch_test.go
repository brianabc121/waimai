package app_test

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Which AI assistant a visit came from (docs/GEO_DESIGN.md §5.1): by its
// utm_source, then its Referer; Gemini is no longer a search engine; a
// link of the store's Google Business Profile is never an AI's.
func TestAIFrom(t *testing.T) {
	for _, x := range []struct{ query, referer, want string }{
		{"utm_source=chatgpt.com", "", "chatgpt"},
		{"utm_source=ChatGPT.com&utm_medium=referral", "", "chatgpt"},
		{"", "https://chatgpt.com/", "chatgpt"},
		{"", "https://chat.openai.com/c/1", "chatgpt"},
		{"", "https://www.perplexity.ai/search?q=x", "perplexity"},
		{"utm_source=perplexity", "", "perplexity"},
		{"", "https://gemini.google.com/", "gemini"},
		{"", "https://copilot.microsoft.com/", "copilot"},
		{"", "https://claude.ai/", "claude"},
		{"", "https://chat.deepseek.com/", "deepseek"},
		{"", "https://www.doubao.com/chat/", "doubao"},
		{"", "https://yuanbao.tencent.com/", "yuanbao"},
		{"", "https://kimi.moonshot.cn/", "kimi"},
		{"", "https://www.kimi.com/", "kimi"},
		{"", "https://www.meta.ai/", "other_ai"},
		{"", "https://grok.com/", "other_ai"},
		{"", "https://chat.mistral.ai/chat", "other_ai"},
		// not an AI
		{"", "https://www.google.com/", ""},
		{"", "https://www.bing.com/search?q=x", ""},
		{"", "https://notchatgpt.com/", ""},
		{"", "https://www.facebook.com/", ""},
		{"utm_source=fb", "", ""},
		{"", "", ""},
		{"", "not an address \x7f", ""},
		// the store's Google Business Profile, even from an AI's page
		{"utm_source=chatgpt.com&utm_medium=gbp", "https://chatgpt.com/", ""},
	} {
		q, _ := url.ParseQuery(x.query)
		if got := app.AIFrom(q, x.referer); got != x.want {
			t.Errorf("AIFrom(%q, %q) = %q, want %q", x.query, x.referer, got, x.want)
		}
	}
}

// A crawler is known by the name in its User-Agent (§5.2), in its class.
func TestBotOf(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)": "Googlebot index",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm) Chrome/116.0 Safari/537.36":                                                        "Bingbot index",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot":                                                                                "OAI-SearchBot index",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot":                                                                                       "ChatGPT-User user",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)":                                                                                          "GPTBot training",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)":                                                                         "PerplexityBot index",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; Perplexity-User/1.0; +https://perplexity.ai/perplexity-user)":                                                                     "Perplexity-User user",
		"Mozilla/5.0 (compatible; Claude-SearchBot/1.0; +Claude-SearchBot@anthropic.com)":                                                                                                                 "Claude-SearchBot index",
		"Mozilla/5.0 (compatible; Claude-User/1.0; +Claude-User@anthropic.com)":                                                                                                                           "Claude-User user",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)":                                                                                         "ClaudeBot training",
		"DuckAssistBot/1.2; (+http://duckduckgo.com/duckassistbot.html)":                                                                                                                                  "DuckAssistBot user",
		"meta-externalagent/1.1 (+https://developers.facebook.com/docs/sharing/webmasters/crawler)":                                                                                                       "meta-externalagent training",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1":                                                         "",
		"": "",
	} {
		got := ""
		if b := app.BotOf(ua); b != nil {
			got = b.Name + " " + b.Class
		}
		if got != want {
			t.Errorf("BotOf(%q) = %q, want %q", ua, got, want)
		}
	}
}

// What is counted (§5.1, §5.2): by the day, the crawler, the sort of page
// and the status; the store only for an AI reading for someone; a visit an
// AI sent, a person's GET answered 200; the same day added to its row.
func TestGeoTally(t *testing.T) {
	ctx := context.Background()
	a := need(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`DELETE FROM geo_bot_hits`)
	exec(`DELETE FROM geo_visits`)
	g := a.NewGeoTally(t.Logf)
	day := time.Date(2026, 11, 20, 23, 30, 0, 0, time.UTC)
	g.SetNow(func() time.Time { return day })
	const user = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot"
	const index = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot"
	const person = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1"
	// R34: a store counts reads only from the addresses the AI publishes
	noErr(t, g.Trust("ChatGPT-User", "203.0.113.0/24", "2001:db8::/32"))
	const openai, forged = "203.0.113.9", "198.51.100.7"
	g.NotePage("GET", "store", 41, 200, user, "", "/mall/s/x", openai)
	g.NotePage("GET", "store", 41, 200, user, "", "/mall/s/x?item=3", "2001:db8::5")
	g.NotePage("GET", "store", 41, 200, user, "", "/mall/s/x", forged) // the name, not the address: the platform's only
	g.NotePage("HEAD", "store", 41, 200, index, "", "/mall/s/x", openai)
	g.NotePage("GET", "store", 42, 200, index, "", "/mall/s/y", openai)
	g.NotePage("GET", "store", 41, 404, index, "", "/mall/s/gone", openai)
	g.NoteCrawl("robots", 200, index)
	g.NoteCrawl("robots", 200, person) // a person reading robots.txt is no crawler
	// visits the AIs sent: a store's once an address a day from each AI
	g.NotePage("GET", "store", 41, 200, person, "https://chatgpt.com/", "/mall/s/x", "192.0.2.1")
	g.NotePage("GET", "store", 41, 200, person, "", "/mall/s/x?utm_source=chatgpt.com", "192.0.2.2")
	g.NotePage("GET", "store", 41, 200, person, "", "/mall/s/x?utm_source=chatgpt.com", "192.0.2.2") // again: once
	g.NotePage("GET", "city", 0, 200, person, "https://gemini.google.com/", "/mall/ph/makati", "192.0.2.2")
	g.NotePage("GET", "store", 41, 200, person, "https://www.google.com/", "/mall/s/x", "192.0.2.3") // a search
	g.NotePage("HEAD", "store", 41, 200, person, "https://chatgpt.com/", "/mall/s/x", "192.0.2.4")   // not a visit
	g.NotePage("GET", "store", 41, 404, person, "https://chatgpt.com/", "/mall/s/gone", "192.0.2.5") // nothing there
	g.NotePage("GET", "", 0, 200, person, "https://claude.ai/", "/news", "192.0.2.1")
	noErr(t, g.Flush(ctx))
	// the next minute, the same day
	g.NotePage("GET", "store", 41, 200, user, "", "/mall/s/x", openai)
	g.NotePage("GET", "store", 41, 200, person, "https://chat.openai.com/", "/mall/s/x", "192.0.2.6")
	noErr(t, g.Flush(ctx))
	noErr(t, g.Flush(ctx)) // nothing more

	bots := map[string]int64{}
	rows, err := a.DB.Query(ctx, `SELECT day::text, bot, class, kind, brand_id, status, n FROM geo_bot_hits`)
	noErr(t, err)
	for rows.Next() {
		var d, bot, class, kind string
		var brand int64
		var status int
		var n int64
		noErr(t, rows.Scan(&d, &bot, &class, &kind, &brand, &status, &n))
		bots[fmt.Sprintf("%s %s %s %s %d %d", d, bot, class, kind, brand, status)] = n
	}
	noErr(t, rows.Err())
	want := map[string]int64{
		"2026-11-20 ChatGPT-User user store 41 200":   3,
		"2026-11-20 ChatGPT-User user store 0 200":    1,
		"2026-11-20 OAI-SearchBot index store 0 200":  2,
		"2026-11-20 OAI-SearchBot index store 0 404":  1,
		"2026-11-20 OAI-SearchBot index robots 0 200": 1,
	}
	if fmt.Sprint(bots) != fmt.Sprint(want) {
		t.Fatalf("bot hits:\n%v\nwant\n%v", bots, want)
	}
	visits := map[string]int64{}
	rows, err = a.DB.Query(ctx, `SELECT day::text, ai, kind, brand_id, n FROM geo_visits`)
	noErr(t, err)
	for rows.Next() {
		var d, ai, kind string
		var brand, n int64
		noErr(t, rows.Scan(&d, &ai, &kind, &brand, &n))
		visits[fmt.Sprintf("%s %s %s %d", d, ai, kind, brand)] = n
	}
	noErr(t, rows.Err())
	wantV := map[string]int64{
		"2026-11-20 chatgpt store 41": 3,
		"2026-11-20 gemini city 0":    1,
		"2026-11-20 claude other 0":   1,
	}
	if fmt.Sprint(visits) != fmt.Sprint(wantV) {
		t.Fatalf("visits:\n%v\nwant\n%v", visits, wantV)
	}
	// a nil tally counts nothing
	var none *app.GeoTally
	none.NotePage("GET", "store", 1, 200, user, "", "/", "203.0.113.9")
	none.NoteCrawl("robots", 200, user)
	noErr(t, none.Flush(ctx))
}

// The platform's "AI 搜索" tab (§10): every search crawler, also one that
// never came; the alerts once a week was counted: a watched crawler not
// seen in 7 days, one whose reads were refused; the AIs reading for
// someone day by day; the AIs customers came from, with their orders.
func TestGeoStatus(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`DELETE FROM geo_bot_hits`)
	exec(`DELETE FROM geo_visits`)
	seoRulesFor(t, a, func(r *app.SEORules) { r.AISearch, r.AITraining = true, false })
	since := time.Now()
	noErr(t, a.DB.QueryRow(ctx, `SELECT since FROM geo_state`).Scan(&since))
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `UPDATE geo_state SET since=$1`, since) })
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.DateOnly) }
	hit := func(days int, bot, class, kind string, brand int64, status int, n int64) {
		t.Helper()
		exec(`INSERT INTO geo_bot_hits (day, bot, class, kind, brand_id, status, n, last_at)
			VALUES ($1::date, $2, $3, $4, $5, $6, $7, $1::date + time '12:00')`, ago(days), bot, class, kind, brand, status, n)
	}
	hit(1, "Bingbot", "index", "store", 0, 200, 50)
	hit(2, "Bingbot", "index", "city", 0, 200, 80)
	hit(10, "OAI-SearchBot", "index", "store", 0, 200, 9) // not in 7 days
	hit(3, "PerplexityBot", "index", "store", 0, 200, 40)
	hit(3, "PerplexityBot", "index", "store", 0, 403, 10) // 20% refused
	hit(1, "Googlebot", "index", "store", 0, 200, 100)
	hit(1, "Googlebot", "index", "store", 0, 404, 5) // a few gone pages are no block
	hit(0, "ChatGPT-User", "user", "store", 77, 200, 4)
	hit(2, "ChatGPT-User", "user", "news", 0, 200, 1)
	hit(20, "Claude-User", "user", "store", 77, 200, 2) // outside the 14 days
	hit(1, "GPTBot", "training", "store", 0, 200, 30)

	// a week not counted yet: no alerts
	exec(`UPDATE geo_state SET since = now() - interval '2 days'`)
	st, err := a.GeoStatus(ctx)
	noErr(t, err)
	if st.Watching || len(st.Alerts) != 1 || st.Alerts[0] != (app.GeoAlert{Kind: "blocked", Bot: "PerplexityBot", Share: 20}) {
		t.Fatalf("not watching yet: %v %+v", st.Watching, st.Alerts)
	}
	exec(`UPDATE geo_state SET since = now() - interval '8 days'`)
	st, err = a.GeoStatus(ctx)
	noErr(t, err)
	if !st.Watching || fmt.Sprint(st.Alerts) != "[{blocked PerplexityBot 20} {missing OAI-SearchBot 0} {missing Claude-SearchBot 0}]" {
		t.Fatalf("alerts: %+v", st.Alerts)
	}
	rows := map[string]app.GeoBotRow{}
	var order []string
	for _, r := range st.Bots {
		rows[r.Bot] = r
		order = append(order, r.Bot)
	}
	// every search and reading crawler in its place; of the training ones those that came
	if fmt.Sprint(order) != "[Googlebot Bingbot OAI-SearchBot PerplexityBot Claude-SearchBot Applebot DuckDuckBot ChatGPT-User Claude-User Perplexity-User DuckAssistBot MistralAI-User GPTBot]" {
		t.Fatalf("bots: %v", order)
	}
	if b := rows["Bingbot"]; b.Week != 130 || b.Month != 130 || fmt.Sprint(b.Kinds) != "[city store]" || b.Non200 != 0 || b.LastAt == nil {
		t.Fatalf("Bingbot: %+v", b)
	}
	if b := rows["OAI-SearchBot"]; b.Week != 0 || b.Month != 9 || b.LastAt == nil {
		t.Fatalf("OAI-SearchBot: %+v", b)
	}
	if b := rows["Googlebot"]; b.Non200 != 5 || b.Blocked != 0 {
		t.Fatalf("Googlebot: %+v", b)
	}
	if b := rows["Claude-SearchBot"]; b.Week != 0 || b.Month != 0 || b.LastAt != nil || b.Class != "index" {
		t.Fatalf("Claude-SearchBot: %+v", b)
	}
	if b := rows["GPTBot"]; b.Class != "training" || b.Week != 30 {
		t.Fatalf("GPTBot: %+v", b)
	}
	if len(st.UserDays) != 14 || st.UserDays[13].N != 4 || st.UserDays[11].N != 1 || st.UserDays[13].Day != ago(0) {
		t.Fatalf("user days: %+v", st.UserDays)
	}
	if st.Signal != "Content-Signal: search=yes, ai-input=yes, ai-train=no" {
		t.Fatalf("signal: %q", st.Signal)
	}
	// AI search kept off by the platform's own switch: only Bingbot is missed
	seoRulesFor(t, a, func(r *app.SEORules) { r.AISearch = false })
	exec(`DELETE FROM geo_bot_hits WHERE bot = 'Bingbot'`)
	st, err = a.GeoStatus(ctx)
	noErr(t, err)
	if fmt.Sprint(st.Alerts) != "[{blocked PerplexityBot 20} {missing Bingbot 0}]" || st.Signal != "Content-Signal: search=yes, ai-input=no, ai-train=no" {
		t.Fatalf("AI search off: %+v %q", st.Alerts, st.Signal)
	}
}

// Orders from an AI (§5.1): came_from ai with the AI the page said, one not
// known kept as an AI order of no name; counted for the store's brand and
// the platform; the store's "AI 助手来过": the AIs reading its page for
// someone, the visits and orders by AI.
func TestGeoOrders(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, true)
	a := seoApp(t)
	var brandID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brandID))
	for _, x := range []struct{ from, ai, wantFrom, wantAI string }{
		{"ai", "chatgpt", "ai", "chatgpt"},
		{"ai", "chatgpt", "ai", "chatgpt"},
		{"ai", "perplexity", "ai", "perplexity"},
		{"ai", "skynet", "ai", ""},
		{"search", "chatgpt", "search", ""}, // the AI only with ai
		{"bogus", "chatgpt", "", ""},
	} {
		q := s.quote(t, "delivery", s.cart())
		p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
			AddressLine: "1 Main St", CameFrom: x.from, CameAI: x.ai})
		noErr(t, err)
		var from, ai string
		noErr(t, a.DB.QueryRow(ctx, `SELECT came_from, came_ai FROM orders WHERE id=$1`, p.OrderID).Scan(&from, &ai))
		if from != x.wantFrom || ai != x.wantAI {
			t.Fatalf("%s/%s kept as %q/%q", x.from, x.ai, from, ai)
		}
	}
	// the database keeps an AI only on an AI order
	if _, err := a.DB.Exec(ctx, `UPDATE orders SET came_ai='chatgpt' WHERE branch_id=$1 AND came_from='search'`, s.branchID); err == nil {
		t.Fatal("came_ai on a search order")
	}
	day := time.Now().UTC().Format(time.DateOnly)
	_, err := a.DB.Exec(ctx, `INSERT INTO geo_bot_hits (day, bot, class, kind, brand_id, status, n) VALUES
		($1::date, 'ChatGPT-User', 'user', 'store', $2, 200, 5), ($1::date, 'Claude-User', 'user', 'store', $2, 200, 2),
		($1::date - 40, 'ChatGPT-User', 'user', 'store', $2, 200, 9)`, day, brandID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO geo_visits (day, ai, kind, brand_id, n) VALUES
		($1::date, 'chatgpt', 'store', $2, 12), ($1::date - 1, 'gemini', 'store', $2, 3), ($1::date - 40, 'claude', 'store', $2, 7)`, day, brandID)
	noErr(t, err)
	tab, err := a.MerchantSEOOf(ctx, s.branchID, 0, "https://order.test")
	noErr(t, err)
	if tab.From["ai"] != 4 || tab.From["search"] != 1 {
		t.Fatalf("from: %v", tab.From)
	}
	g := tab.AI
	if g.Reads != 7 || g.ReadsBy["ChatGPT-User"] != 5 || g.Visits != 15 || g.Orders != 4 {
		t.Fatalf("AI: %+v", g)
	}
	if fmt.Sprint(g.Sources) != "[{chatgpt 12 2 } {gemini 3 0 } {perplexity 0 1 } {other_ai 0 1 }]" {
		t.Fatalf("sources: %v", g.Sources)
	}
	st, err := a.GeoStatus(ctx)
	noErr(t, err)
	found := map[string]app.GeoSource{}
	for _, x := range st.Sources {
		found[x.AI] = x
	}
	if found["chatgpt"].Orders < 2 || found["chatgpt"].Visits < 12 || found["chatgpt"].Kind != "store" {
		t.Fatalf("platform sources: %+v", st.Sources)
	}
	sst, err := a.SEOStatus(ctx, "https://order.test")
	noErr(t, err)
	if sst.From["ai"] < 4 {
		t.Fatalf("platform from: %v", sst.From)
	}
}
