package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// AI 搜索第四批 (docs/GEO_DESIGN.md §8, §9.4, §10): the AI check against the
// database — two relays that search (Anthropic's web search tool, and a
// Perplexity key kept to it), the platform's questions asked on Sunday from
// 03:00, the answers read for our pages and stores, the cap, the 90 days,
// the brand answers checked by a person, the store's card.

// geoAnswer is what the fake models answer to a question: the words and
// the pages cited.
func geoAnswer(q string, names map[string]string) (string, []string) {
	switch {
	case strings.Contains(q, "收费"):
		return "河马点餐系统是给海外华人餐厅用的点餐系统，按月收取订阅费。", []string{"https://hippo.test/zh/facts/"}
	case strings.Contains(q, "好吃的"):
		return names["s1"] + "的牛肉面很有名。也可以试试 " + names["s2en"] + ", they deliver late.",
			[]string{names["s3url"], "https://order.test/mall/" + names["cc"] + "/" + names["city"], "https://www.foodpanda.ph/x"}
	}
	return "Try foodpanda or GrabFood.", []string{"https://foodpanda.ph/y", "https://reddit.com/r/z"}
}

func TestGEOCheck(t *testing.T) {
	ctx := context.Background()
	a, actor := poolStart(t, config.Config{})
	a.PublicBaseURL, a.SiteDomain, a.SiteURL = "https://order.test", "shops.test", "https://hippo.test"
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, q, args...).Scan(&n))
		return n
	}
	// a clean slate, put back as it was afterwards
	exec(`DELETE FROM geo_check_runs`)
	exec(`DELETE FROM jobs WHERE kind = 'geo_check'`)
	var was []int64
	rows, err := a.DB.Query(ctx, `SELECT id FROM geo_check_questions WHERE enabled`)
	noErr(t, err)
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		was = append(was, id)
	}
	rows.Close()
	exec(`UPDATE geo_check_questions SET enabled = false`)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM geo_check_runs`)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM geo_check_questions WHERE text LIKE '%#test'`)
		_, _ = testApp.DB.Exec(ctx, `UPDATE geo_check_questions SET enabled = (id = ANY($1))`, was)
		_, _ = testApp.DB.Exec(ctx, `UPDATE geo_check_settings SET enabled = false, enabled_at = NULL, cap_usd = 20, local_langs = true, rotation = 0`)
	})

	// a city of three stores
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	s1, s2, s3 := cityStore(t, p, "chinese"), cityStore(t, p, "chinese"), cityStore(t, p, "drinks")
	plaza, city := citySlug(t, s1)
	a.GeoCitiesOnly(plaza)
	brand := func(s *store) int64 {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&id))
		return id
	}
	b1, b2, b3 := brand(s1), brand(s2), brand(s3)
	n1, n2en := uniq("好吃党"), uniq("Old Chengdu ")
	exec(`UPDATE brands SET name=$2 WHERE id=$1`, b1, n1)
	exec(`UPDATE brands SET name_en=$2 WHERE id=$1`, b2, n2en)
	var slug3 string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, b3).Scan(&slug3))
	names := map[string]string{"s1": n1, "s2en": n2en, "s3url": "https://order.test/en/mall/s/" + slug3, "cc": cc, "city": city}

	// two relays that search: Claude with its web search tool, and Perplexity kept to it
	var asked []relayReq
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		asked = append(asked, r)
		var q string
		msgs, _ := r.Body["messages"].([]any)
		last, _ := msgs[len(msgs)-1].(map[string]any)
		switch c := last["content"].(type) {
		case string:
			q = c
		case []any:
			for _, part := range c {
				if m, ok := part.(map[string]any); ok {
					q += fmt.Sprint(m["text"])
				}
			}
		}
		text, cites := geoAnswer(q, names)
		if strings.HasSuffix(r.Path, "/chat/completions") {
			w.Header().Set("Content-Type", "application/json")
			b, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("pplx-%d", n), "model": "sonar", "citations": cites,
				"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}},
				"usage":   map[string]any{"prompt_tokens": 1000, "completion_tokens": 1000}})
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(name string, v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		}
		ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg_%d", n), "type": "message",
			"role": "assistant", "model": "claude-sonnet-5-5", "content": []any{}, "usage": map[string]any{"input_tokens": 10000, "output_tokens": 1}}})
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": "", "citations": []any{}}})
		for i, u := range cites {
			ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "citations_delta",
				"citation": map[string]any{"type": "web_search_result_location", "url": u, "title": fmt.Sprintf("page %d", i), "cited_text": "x", "encrypted_index": "e"}}})
		}
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": text}})
		ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"},
			"usage": map[string]any{"output_tokens": 500, "server_tool_use": map[string]any{"web_search_requests": 2, "web_fetch_requests": 0}}})
		ev("message_stop", map[string]any{"type": "message_stop"})
	})
	_, err = a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: "Claude 联网", Protocol: "anthropic", BaseURL: relay.srv.URL,
		WebModel: "claude-sonnet-5-5", Keys: []app.AIRelayKeyInput{{Key: "sk-claude-web-0001"}}})
	noErr(t, err)
	pool, err := a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: "Perplexity", Protocol: "openai", BaseURL: relay.srv.URL + "/pplx",
		ModelsMode: "list", Models: []string{"sonar"}, WebModel: "sonar", WebOnly: true, Keys: []app.AIRelayKeyInput{{Key: "pplx-web-0002"}}})
	noErr(t, err)
	var pplx app.AIRelayView
	for _, r := range pool.Relays {
		if r.Name == "Perplexity" {
			pplx = r
		}
	}
	if pplx.WebModel != "sonar" || !pplx.WebOnly {
		t.Fatalf("relay %+v", pplx)
	}
	if _, err := a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: "x", Protocol: "openai", BaseURL: relay.srv.URL, WebOnly: true,
		Keys: []app.AIRelayKeyInput{{Key: "k-0000000003"}}}); codeOf(err) != "VALIDATION" {
		t.Fatalf("kept to web search without a model: %v", err)
	}

	// the questions: one about the platform, one of each city, one in English
	add := func(kind, lang, text string) {
		t.Helper()
		_, err := a.SaveGeoQuestion(ctx, actor, 0, app.GeoQuestion{Kind: kind, Lang: lang, Text: text + " #test", Enabled: true})
		noErr(t, err)
	}
	add("brand", "zh", "河马点餐是什么？收费吗？")
	add("store", "zh", "{city}有什么好吃的{category}外卖？")
	add("food", "en", "Late night delivery in {city}?")
	if _, err := a.SaveGeoQuestion(ctx, actor, 0, app.GeoQuestion{Kind: "store", Lang: "zh", Text: "{town}外卖"}); codeOf(err) != "GEO_PLACEHOLDER" {
		t.Fatalf("placeholder: %v", err)
	}

	// off: nothing is asked, the store sees no card
	v, err := a.GeoCheckStatus(ctx)
	noErr(t, err)
	if v.Settings.Enabled || v.Settings.CapUSD != 20 || len(v.Lines) != 2 || !v.Lines[0].Ready || v.Planned != 3 || v.ByLang["zh"] != 2 || v.Run != nil {
		t.Fatalf("off: %+v", v)
	}
	if n, err := a.GeoCheckDueAt(ctx, time.Now().AddDate(0, 0, 8)); err != nil || n != 0 {
		t.Fatalf("off and due: %d %v", n, err)
	}
	m, err := a.MerchantSEOOf(ctx, s1.branchID, 0, "https://order.test")
	noErr(t, err)
	if m.Mentions != nil {
		t.Fatalf("a card while off: %+v", m.Mentions)
	}

	// on: not for the Sunday before; from next Sunday 03:00 (Manila)
	_, err = a.SaveGeoCheckSettings(ctx, actor, app.GeoCheckSettings{Enabled: true, CapUSD: 20, LocalLangs: true})
	noErr(t, err)
	if n, err := a.GeoCheckDueAt(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("this week: %d %v", n, err)
	}
	sunday := app.GeoNextAt(time.Now())
	if n, err := a.GeoCheckDueAt(ctx, sunday.Add(-time.Minute)); err != nil || n != 0 {
		t.Fatalf("02:59: %d %v", n, err)
	}
	if n, err := a.GeoCheckDueAt(ctx, sunday.Add(time.Minute)); err != nil || n != 1 {
		t.Fatalf("03:01: %d %v", n, err)
	}
	noErr(t, a.RunJobs(ctx))
	if n, err := a.GeoCheckDueAt(ctx, sunday.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("again the same week: %d %v", n, err)
	}

	v, err = a.GeoCheckStatus(ctx)
	noErr(t, err)
	r := v.Run
	if r == nil || r.Trigger != "schedule" || r.Status != "done" || r.Questions != 3 || r.Lines != 2 || len(r.Answers) != 6 || r.Pending != 0 ||
		r.Week != sunday.Format("2006-01-02") {
		t.Fatalf("run: %+v", r)
	}
	// each question of each line, one after the other
	byQ := map[string][]app.GeoCheckAnswer{}
	for i, x := range r.Answers {
		if x.Status != "ok" || x.RelayName != []string{"Claude 联网", "Perplexity"}[i%2] {
			t.Fatalf("answer %d: %+v", i, x)
		}
		byQ[x.Question] = append(byQ[x.Question], x)
	}
	brandQ := byQ["河马点餐是什么？收费吗？ #test"]
	storeQ := byQ[p.city+"有什么好吃的中餐外卖？ #test"]
	lateQ := byQ["Late night delivery in "+p.city+"? #test"]
	if len(brandQ) != 2 || len(storeQ) != 2 || len(lateQ) != 2 {
		t.Fatalf("questions: %v", byQ)
	}
	// the brand question: the company website cited, the name said
	if x := brandQ[0]; !x.Cited || !x.Named || x.Ours["site"] != 1 || x.Kind != "brand" || len(x.Stores) != 0 {
		t.Fatalf("brand: %+v", x)
	}
	// the city's: a store's page (in English) and the city page; 甲 and 乙 named, 丙 cited
	if x := storeQ[1]; !x.Cited || x.Named || x.Ours["store"] != 1 || x.Ours["city"] != 1 || !slices.Equal(x.Stores, []string{brandName(t, b3), n1, brandName(t, b2)}) {
		t.Fatalf("store: %+v", x)
	}
	if x := lateQ[0]; x.Cited || x.Named || len(x.Stores) != 0 {
		t.Fatalf("late: %+v", x)
	}
	// of 3 questions, 2 cited us: 67%; 3 stores; one brand answer to check... two lines, two answers
	if r.Asked != 3 || r.Cited != 2 || r.Rate != 67 || r.Stores != 3 || r.BrandOpen != 2 {
		t.Fatalf("numbers: %+v", r.GeoCheckWeek)
	}
	if len(v.Trend) != 1 || v.Trend[0].Rate != 67 {
		t.Fatalf("trend %+v", v.Trend)
	}
	// foodpanda.ph twice in each line's two answers (www. or not), reddit once each
	if len(v.Others) != 2 || v.Others[0] != (app.GeoHostCount{Host: "foodpanda.ph", N: 4}) || v.Others[1] != (app.GeoHostCount{Host: "reddit.com", N: 2}) {
		t.Fatalf("others %+v", v.Others)
	}

	// what was sent: the web search tool where the asker is, Perplexity's options
	var claudeAsk, pplxAsk *relayReq
	for i := range asked {
		if strings.Contains(asked[i].RawBody, "好吃的") {
			if strings.HasSuffix(asked[i].Path, "/chat/completions") {
				pplxAsk = &asked[i]
			} else {
				claudeAsk = &asked[i]
			}
		}
	}
	if claudeAsk == nil || pplxAsk == nil || !strings.Contains(claudeAsk.RawBody, `"type":"web_search_20250305"`) ||
		!strings.Contains(claudeAsk.RawBody, `"country":"`+p.cc+`"`) || !strings.Contains(claudeAsk.RawBody, `"city":"`+p.city+`"`) ||
		!strings.Contains(pplxAsk.RawBody, `"web_search_options":{}`) || strings.Contains(claudeAsk.RawBody, "河马") {
		t.Fatalf("sent:\n%+v\n%+v", claudeAsk, pplxAsk)
	}
	// every call put down as geo_check, against the run and the answer
	if n := count(`SELECT count(*) FROM ai_calls WHERE feature = 'geo_check' AND ref_kind = 'geo_check' AND ref_id = $1 AND status = 'ok'`, r.ID); n != 6 {
		t.Fatalf("ai_calls %d", n)
	}
	// the cost: Claude 10,000 and 500 tokens at $2 and $10 a million and two searches
	// at a cent = 0.045; Sonar 1,000 and 1,000 at $3 and $15 and a call's three cents = 0.048
	if x := storeQ[0]; x.CostUSD != 0.045 || storeQ[1].CostUSD != 0.048 {
		t.Fatalf("cost %v %v", x.CostUSD, storeQ[1].CostUSD)
	}
	if v.SpentUSD != 0.28 { // 3 × (0.045 + 0.048) = 0.279
		t.Fatalf("spent %v", v.SpentUSD)
	}

	// one answer to read, and the person's check of the brand answer
	d, err := a.GeoCheckAnswerOf(ctx, storeQ[0].ID)
	noErr(t, err)
	if !strings.HasPrefix(d.Answer, n1+"的牛肉面很有名。") || len(d.Citations) != 3 || d.Citations[0].Ours != "store" || d.Citations[1].Ours != "city" ||
		d.Citations[2].Ours != "" || d.Quotes[n1] != n1+"的牛肉面很有名。" || d.Searches != 2 {
		t.Fatalf("detail: %+v", d)
	}
	d, err = a.SetGeoVerdict(ctx, actor, brandQ[0].ID, "wrong", "基础功能免费，不是按月收费")
	noErr(t, err)
	if d.Verdict != "wrong" || d.VerdictNote != "基础功能免费，不是按月收费" {
		t.Fatalf("verdict %+v", d)
	}
	_, err = a.SetGeoVerdict(ctx, actor, brandQ[1].ID, "right", "")
	noErr(t, err)
	if _, err := a.SetGeoVerdict(ctx, actor, brandQ[1].ID, "maybe", ""); codeOf(err) != "VALIDATION" {
		t.Fatalf("verdict maybe: %v", err)
	}
	v, err = a.GeoCheckStatus(ctx)
	noErr(t, err)
	if v.Run.BrandOpen != 0 {
		t.Fatalf("brand answers open: %d", v.Run.BrandOpen)
	}

	// the store's card: its city's questions, how many weeks it was named
	m, err = a.MerchantSEOOf(ctx, s1.branchID, 0, "https://order.test")
	noErr(t, err)
	if m.Mentions == nil || m.Mentions.Weeks != 4 || len(m.Mentions.Rows) != 2 {
		t.Fatalf("card: %+v", m.Mentions)
	}
	if x := m.Mentions.Rows[0]; x.Question != storeQ[0].Question || x.Asked != 1 || x.Named != 1 || x.Quote != n1+"的牛肉面很有名。" {
		t.Fatalf("named: %+v", x)
	}
	if x := m.Mentions.Rows[1]; x.Question != lateQ[0].Question || x.Named != 0 || x.Quote != "" {
		t.Fatalf("not named: %+v", x)
	}

	// now ("现在跑一次"): the cap is kept to — the first answer is asked, then it stops
	exec(`UPDATE geo_check_answers SET cost_usd = cost_usd + 1 WHERE id = $1`, lateQ[1].ID)
	var spent float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT sum(cost_usd)::float8 FROM geo_check_answers`).Scan(&spent))
	exec(`UPDATE geo_check_settings SET cap_usd = $1`, spent+0.06)
	v, err = a.StartGeoCheck(ctx, actor)
	noErr(t, err)
	if v.Run.Trigger != "manual" || v.Run.Status != "running" {
		t.Fatalf("manual %+v", v.Run)
	}
	if _, err := a.StartGeoCheck(ctx, actor); codeOf(err) != "GEO_CHECK_RUNNING" {
		t.Fatalf("two at once: %v", err)
	}
	noErr(t, a.RunJobs(ctx))
	v, err = a.GeoCheckStatus(ctx)
	noErr(t, err)
	st := map[string]int{}
	for _, x := range v.Run.Answers {
		st[x.Status]++
	}
	if v.Run.Status != "capped" || st["ok"] != 1 || st["skipped"] != 5 {
		t.Fatalf("capped: %s %v", v.Run.Status, st)
	}
	if _, err := a.StartGeoCheck(ctx, actor); codeOf(err) != "GEO_CHECK_CAP" {
		t.Fatalf("over the cap: %v", err)
	}
	// a scheduled week at the cap is kept as capped, asking nothing. The cap
	// is the month's (Manila), and the week after can be in the next month:
	// then the answer that cost $1 is spent in that month, at the lowest cap
	later := sunday.AddDate(0, 0, 7).Add(time.Minute)
	manila, _ := time.LoadLocation("Asia/Manila")
	if later.In(manila).Month() != time.Now().In(manila).Month() {
		exec(`UPDATE geo_check_answers SET asked_at = $1 WHERE id = $2`, later.Add(-time.Minute), lateQ[1].ID)
		exec(`UPDATE geo_check_settings SET cap_usd = 1`)
	}
	if n, err := a.GeoCheckDueAt(ctx, later); err != nil || n != 1 {
		t.Fatalf("capped week: %d %v", n, err)
	}
	if n := count(`SELECT count(*) FROM geo_check_runs WHERE status = 'capped' AND trigger = 'schedule' AND questions = 0`); n != 1 {
		t.Fatalf("capped runs %d", n)
	}

	// turned off in the middle: it stops
	exec(`UPDATE geo_check_settings SET cap_usd = 100`)
	_, err = a.StartGeoCheck(ctx, actor)
	noErr(t, err)
	_, err = a.SaveGeoCheckSettings(ctx, actor, app.GeoCheckSettings{Enabled: false, CapUSD: 100, LocalLangs: true})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if n := count(`SELECT count(*) FROM geo_check_runs WHERE status = 'stopped'`); n != 1 {
		t.Fatalf("stopped %d", n)
	}
	m, err = a.MerchantSEOOf(ctx, s1.branchID, 0, "https://order.test")
	noErr(t, err)
	if m.Mentions != nil {
		t.Fatal("a card after it was turned off")
	}

	// 90 days on, the words go; the numbers stay
	exec(`UPDATE geo_check_answers SET asked_at = now() - interval '91 days' WHERE id = $1`, storeQ[0].ID)
	_, err = a.GeoCheckDueAt(ctx, time.Now())
	noErr(t, err)
	d, err = a.GeoCheckAnswerOf(ctx, storeQ[0].ID)
	noErr(t, err)
	if d.Answer != "" || len(d.Quotes) != 0 || !d.Cited || len(d.Citations) != 3 {
		t.Fatalf("after 90 days: %+v", d)
	}
}

func brandName(t *testing.T, id int64) string {
	t.Helper()
	var n string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT name FROM brands WHERE id=$1`, id).Scan(&n))
	return n
}
