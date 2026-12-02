package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// AI 搜索第四批 (docs/GEO_DESIGN.md §8): the three ways a web search answer
// says what it read, the questions filled in, the week, which pages are
// ours, the stores an answer names and what an answer cost.

// webService answers as one of the three: anthropic (the web search tool,
// streamed), openai (a search model's annotations, streamed) or sonar
// (Perplexity's citations beside the choices, in one piece). body is the
// last request.
func webService(t *testing.T, kind string) (*httptest.Server, *map[string]any) {
	body := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = map[string]any{}
		_ = json.Unmarshal(raw, &body)
		ev := func(name string, v any) {
			b, _ := json.Marshal(v)
			if name != "" {
				fmt.Fprintf(w, "event: %s\n", name)
			}
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		switch kind {
		case "anthropic":
			w.Header().Set("Content-Type", "text/event-stream")
			ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant",
				"model": "claude-sonnet-5-5", "content": []any{}, "usage": map[string]any{"input_tokens": 1000, "output_tokens": 1}}})
			ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
				"content_block": map[string]any{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search", "input": map[string]any{}}})
			ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
			ev("content_block_start", map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "text", "text": "", "citations": []any{}}})
			for _, c := range []map[string]any{
				{"type": "web_search_result_location", "url": "https://order.test/mall/ph/makati", "title": "Makati 外卖", "cited_text": "x", "encrypted_index": "e1"},
				{"type": "web_search_result_location", "url": "https://foodpanda.ph/city/makati", "title": "foodpanda", "cited_text": "y", "encrypted_index": "e2"},
				{"type": "web_search_result_location", "url": "https://order.test/mall/ph/makati", "title": "", "cited_text": "z", "encrypted_index": "e3"},
			} {
				ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "citations_delta", "citation": c}})
			}
			ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": "好吃党在马卡蒂。"}})
			ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 1})
			ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"},
				"usage": map[string]any{"output_tokens": 200, "server_tool_use": map[string]any{"web_search_requests": 2, "web_fetch_requests": 0}}})
			ev("message_stop", map[string]any{"type": "message_stop"})
		case "openai":
			w.Header().Set("Content-Type", "text/event-stream")
			ev("", map[string]any{"id": "chatcmpl-1", "model": "gpt-search", "choices": []any{map[string]any{"delta": map[string]any{"content": "Try "}}}})
			ev("", map[string]any{"id": "chatcmpl-1", "model": "gpt-search", "choices": []any{map[string]any{"delta": map[string]any{"content": "Hippo Order.",
				"annotations": []any{map[string]any{"type": "url_citation", "url_citation": map[string]any{"url": "https://hippo.test/zh/facts/", "title": "河马点餐"}}}},
				"finish_reason": "stop"}}})
			ev("", map[string]any{"id": "chatcmpl-1", "choices": []any{}, "usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 20}})
			fmt.Fprint(w, "data: [DONE]\n\n")
		case "sonar":
			w.Header().Set("Content-Type", "application/json")
			b, _ := json.Marshal(map[string]any{"id": "pplx-1", "model": "sonar",
				"citations":      []string{"https://www.reddit.com/r/makati", "https://7.shops.test/", "not a url"},
				"search_results": []any{map[string]any{"title": "Reddit", "url": "https://www.reddit.com/r/makati"}},
				"choices":        []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "See [1]."}, "finish_reason": "stop"}},
				"usage":          map[string]any{"prompt_tokens": 30, "completion_tokens": 10}})
			_, _ = w.Write(b)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &body
}

func TestWebSearchAnswers(t *testing.T) {
	ctx := context.Background()
	place := aiPlace{City: "Makati", Country: "ph", Timezone: "Asia/Manila"}

	srv, body := webService(t, "anthropic")
	g := testLines(t, lineSpec{KeyID: 1, Key: "k1", Protocol: "anthropic", BaseURL: srv.URL})
	res, err := g.Call(ctx, aiRequest{Model: "claude-sonnet-5-5", Parts: []aiPart{{Text: "q"}}, WebSearch: true, Place: place})
	if err != nil {
		t.Fatal(err)
	}
	// each page once, in the order first cited; the title the first one gave
	if len(res.Citations) != 2 || res.Citations[0] != (aiCitation{"https://order.test/mall/ph/makati", "Makati 外卖"}) ||
		res.Citations[1].URL != "https://foodpanda.ph/city/makati" || res.Searches != 2 || res.Text != "好吃党在马卡蒂。" {
		t.Fatalf("anthropic: %+v", res)
	}
	tools, _ := (*body)["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools %v", (*body)["tools"])
	}
	tool := tools[0].(map[string]any)
	loc, _ := tool["user_location"].(map[string]any)
	if tool["type"] != "web_search_20250305" || tool["max_uses"] != float64(5) || loc["city"] != "Makati" || loc["country"] != "PH" ||
		loc["timezone"] != "Asia/Manila" || loc["type"] != "approximate" {
		t.Fatalf("tool %v", tool)
	}
	// without WebSearch no tool
	if _, err := g.Call(ctx, aiRequest{Model: "claude-sonnet-5-5", Parts: []aiPart{{Text: "q"}}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*body)["tools"]; ok {
		t.Fatalf("a tool without web search: %v", *body)
	}

	srv, body = webService(t, "openai")
	g = testLines(t, lineSpec{KeyID: 2, Key: "k2", Protocol: "openai", BaseURL: srv.URL})
	res, err = g.Call(ctx, aiRequest{Model: "gpt-search", Parts: []aiPart{{Text: "q"}}, WebSearch: true, Place: place})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Try Hippo Order." || len(res.Citations) != 1 || res.Citations[0] != (aiCitation{"https://hippo.test/zh/facts/", "河马点餐"}) ||
		res.Searches != 0 || res.InputTokens != 50 {
		t.Fatalf("openai: %+v", res)
	}
	if opts, ok := (*body)["web_search_options"].(map[string]any); !ok || len(opts) != 0 {
		t.Fatalf("web_search_options: %v", *body)
	}

	srv, _ = webService(t, "sonar")
	g = testLines(t, lineSpec{KeyID: 3, Key: "k3", Protocol: "openai", BaseURL: srv.URL})
	res, err = g.Call(ctx, aiRequest{Model: "sonar", Parts: []aiPart{{Text: "q"}}, WebSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	// what is not an address is left out; the title from the search results
	if res.Text != "See [1]." || len(res.Citations) != 2 || res.Citations[0] != (aiCitation{"https://www.reddit.com/r/makati", "Reddit"}) ||
		res.Citations[1] != (aiCitation{URL: "https://7.shops.test/"}) {
		t.Fatalf("sonar: %+v", res)
	}
}

// A relay kept to web search takes no other call, and does not count as a
// model service being there; asked by its key it answers.
func TestWebOnlyLine(t *testing.T) {
	srv, _ := webService(t, "sonar")
	g := testLines(t, lineSpec{RelayID: 9, KeyID: 4, Key: "k4", Protocol: "openai", BaseURL: srv.URL, WebModel: "sonar", WebOnly: true})
	if g.on() || g.readsPDF() {
		t.Fatal("a web search relay is a model service")
	}
	if _, err := g.Call(context.Background(), aiRequest{Model: "sonar", Parts: []aiPart{{Text: "q"}}}); asAIError(err).Code != "off" {
		t.Fatalf("not off: %v", err)
	}
	if l := g.webLine(9); l == nil || l.keyID != 4 {
		t.Fatalf("web line %v", l)
	}
	if res, err := g.Call(context.Background(), aiRequest{Model: "sonar", Parts: []aiPart{{Text: "q"}}, WebSearch: true, Line: 4}); err != nil ||
		len(res.Citations) != 2 {
		t.Fatalf("by its key: %v %+v", err, res)
	}
	// with another relay in the pool, a call by model never goes to it
	other, _ := webService(t, "anthropic")
	g = testLines(t, lineSpec{RelayID: 9, KeyID: 4, Key: "k4", Protocol: "openai", BaseURL: srv.URL, WebModel: "sonar", WebOnly: true},
		lineSpec{RelayID: 10, KeyID: 5, Key: "k5", Protocol: "anthropic", BaseURL: other.URL})
	for range 5 {
		res, err := g.Call(context.Background(), aiRequest{Model: "sonar", Parts: []aiPart{{Text: "q"}}})
		if err != nil || res.KeyID != 5 {
			t.Fatalf("went to %v %v", res, err)
		}
	}
}

func TestGeoQuestionCheck(t *testing.T) {
	for _, c := range []struct {
		q    GeoQuestion
		code string
	}{
		{GeoQuestion{Kind: "store", Lang: "zh", Text: "{city}有什么好吃的{category}外卖？"}, ""},
		{GeoQuestion{Kind: "system", Lang: "en", Text: "Ordering system in {country}"}, ""},
		{GeoQuestion{Kind: "store", Lang: "zh", Text: "{城市}有什么好吃的"}, "GEO_PLACEHOLDER"},
		{GeoQuestion{Kind: "store", Lang: "zh", Text: "有什么好吃的{category}"}, "GEO_PLACEHOLDER"},
		{GeoQuestion{Kind: "other", Lang: "zh", Text: "有什么好吃的"}, "VALIDATION"},
		{GeoQuestion{Kind: "store", Lang: "de", Text: "Was gibt es?"}, "VALIDATION"},
		{GeoQuestion{Kind: "store", Lang: "zh", Text: " 好吃 "}, "VALIDATION"},
		{GeoQuestion{Kind: "store", Lang: "zh", Text: strings.Repeat("吃", 201)}, "VALIDATION"},
	} {
		err := c.q.check()
		got := ""
		if err != nil {
			got = asAppErr(err)
		}
		if got != c.code {
			t.Fatalf("%q: %v, want %s", c.q.Text, err, c.code)
		}
	}
}

func asAppErr(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return err.Error()
}

func TestGeoQuestions(t *testing.T) {
	names := map[string]map[string]string{"ph": {"zh": "马卡蒂", "en": "Makati"}, "th": {"zh": "曼谷", "en": "Bangkok", "th": "กรุงเทพ"},
		"ph2": {"zh": "宿务", "en": "Cebu"}}
	city := func(id int64, key, country, cat string, jobs bool) geoCity {
		return geoCity{ID: id, Country: country, Jobs: jobs, TZ: "Asia/Manila",
			Name: func(l string) string { return names[key][l] },
			Cat: func(l string) string {
				if cat == "" {
					return ""
				}
				return cat + "/" + l
			}}
	}
	cities := []geoCity{city(1, "ph", "PH", "中餐", true), city(2, "th", "TH", "泰餐", false), city(3, "ph2", "PH", "", false)}
	qs := []GeoQuestion{
		{ID: 1, Kind: "brand", Lang: "zh", Text: "河马点餐收费吗？", Enabled: true},
		{ID: 2, Kind: "system", Lang: "en", Text: "Ordering system in {country}", Enabled: true},
		{ID: 3, Kind: "store", Lang: "zh", Text: "{city}有什么{category}外卖？", Enabled: true},
		{ID: 4, Kind: "food", Lang: "en", Text: "Late food in {city}?", Enabled: true},
		{ID: 5, Kind: "jobs", Lang: "zh", Text: "{city}招厨师吗？", Enabled: true},
		{ID: 6, Kind: "store", Lang: "th", Text: "{category} ใน{city}", Enabled: true},
		{ID: 7, Kind: "store", Lang: "zh", Text: "关掉的 {city}", Enabled: false},
	}
	text := func(asks []geoAsk) []string {
		var out []string
		for _, a := range asks {
			out = append(out, a.Text)
		}
		return out
	}
	asks, all, next := geoQuestions(qs, cities, true, 0, 60)
	want := []string{
		// no place, then a country each (in the cities' order), then each city, the busiest first
		"河马点餐收费吗？", "Ordering system in Philippines", "Ordering system in Thailand",
		"马卡蒂有什么中餐/zh外卖？", "Late food in Makati?", "马卡蒂招厨师吗？",
		// Bangkok: no jobs page; its own language
		"曼谷有什么泰餐/zh外卖？", "Late food in Bangkok?", "泰餐/th ในกรุงเทพ",
		// Cebu: no kind of store, no jobs
		"Late food in Cebu?",
	}
	if !slices.Equal(text(asks), want) || all != len(want) || next != 0 {
		t.Fatalf("asks:\n%s\nall %d next %d", strings.Join(text(asks), "\n"), all, next)
	}
	if a := asks[3]; a.PlazaID != 1 || a.Country != "PH" || a.City != "Makati" || a.Kind != "store" || a.QuestionID != 3 || a.TZ != "Asia/Manila" {
		t.Fatalf("filled in: %+v", a)
	}
	if a := asks[1]; a.PlazaID != 0 || a.Country != "PH" || a.City != "" {
		t.Fatalf("a country's: %+v", a)
	}
	// without the countries' own languages
	asks, _, _ = geoQuestions(qs, cities, false, 0, 60)
	if slices.Contains(text(asks), "泰餐/th ในกรุงเทพ") || len(asks) != len(want)-1 {
		t.Fatalf("local off: %v", text(asks))
	}
	// at most 5: the one without a place and 4 of the 9 others, in turn
	asks, all, next = geoQuestions(qs, cities, true, 0, 5)
	if !slices.Equal(text(asks), want[:5]) || all != 10 || next != 4 {
		t.Fatalf("first window: %v %d %d", text(asks), all, next)
	}
	asks, _, next = geoQuestions(qs, cities, true, next, 5)
	if !slices.Equal(text(asks), append([]string{want[0]}, want[5:9]...)) || next != 8 {
		t.Fatalf("second window: %v %d", text(asks), next)
	}
	asks, _, next = geoQuestions(qs, cities, true, next, 5)
	if !slices.Equal(text(asks), []string{want[0], want[9], want[1], want[2], want[3]}) || next != 3 {
		t.Fatalf("third window wraps: %v %d", text(asks), next)
	}
	// no city: only the questions without one
	asks, _, _ = geoQuestions(qs, nil, true, 0, 60)
	if !slices.Equal(text(asks), []string{"河马点餐收费吗？"}) {
		t.Fatalf("no city: %v", text(asks))
	}
}

func TestGeoWeek(t *testing.T) {
	manila, _ := time.LoadLocation("Asia/Manila")
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, manila)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ now, week, next string }{
		// 2026-12-06 is a Sunday
		{"2026-12-06 02:59", "2026-11-29", "2026-12-06 03:00"},
		{"2026-12-06 03:00", "2026-12-06", "2026-12-13 03:00"},
		{"2026-12-09 12:00", "2026-12-06", "2026-12-13 03:00"},
		{"2026-12-12 23:59", "2026-12-06", "2026-12-13 03:00"},
	} {
		now := at(c.now)
		if w := geoWeek(now).Format(time.DateOnly); w != c.week {
			t.Fatalf("%s: week %s, want %s", c.now, w, c.week)
		}
		if n := geoNextAt(now); !n.Equal(at(c.next)) {
			t.Fatalf("%s: next %s, want %s", c.now, n, c.next)
		}
	}
	// the month the cap counts is Manila's: 2026-11-30 17:00 UTC is 1 December there
	if m := geoMonthStart(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)); !m.Equal(at("2026-12-01 00:00")) {
		t.Fatalf("month %s", m)
	}
}

func testGeoSite() *geoSite {
	return &geoSite{Mall: "order.test", Site: "hippo.test", StoreDomain: "shops.test",
		BySlug: func(s string) int64 {
			if s == "haochi" {
				return 11
			}
			return 0
		},
		ByNo: func(n int) int64 {
			if n == 7 {
				return 12
			}
			return 0
		},
		ByDomain: func(h string) int64 {
			if h == "haochi.ph" {
				return 13
			}
			return 0
		}}
}

func TestGeoClassify(t *testing.T) {
	s := testGeoSite()
	for _, c := range []struct {
		url, kind string
		brand     int64
	}{
		{"https://order.test/mall/s/haochi", "store", 11},
		{"https://order.test/en/mall/s/haochi?utm_source=x", "store", 11},
		{"https://order.test/mall/s/gone", "mall", 0},
		{"https://order.test/mall/ph/makati/chinese", "city", 0},
		{"https://www.order.test/th/mall/ph/makati", "city", 0},
		{"https://order.test/jobs/ph/makati", "jobs", 0},
		{"https://order.test/news/12", "news", 0},
		{"https://order.test/plaza/ph/makati", "plaza", 0},
		{"https://order.test/market", "market", 0},
		{"https://order.test/", "mall", 0},
		{"https://ORDER.test:443/mall", "mall", 0},
		{"https://hippo.test/zh/facts/", "site", 0},
		{"https://www.hippo.test/", "site", 0},
		{"https://7.shops.test/", "store", 12},
		{"https://8.shops.test/", "", 0},
		{"https://haochi.ph/menu", "store", 13},
		{"https://www.haochi.ph/", "store", 13},
		{"https://foodpanda.ph/order.test", "", 0},
		{"https://order.test.evil.com/", "", 0},
	} {
		o, ok := s.classify(c.url)
		if ok != (c.kind != "") || o.Kind != c.kind || o.BrandID != c.brand {
			t.Fatalf("%s: %+v %v, want %s %d", c.url, o, ok, c.kind, c.brand)
		}
	}
}

func TestGeoAnalyze(t *testing.T) {
	brands := []geoBrand{{ID: 1, Name: "好吃党", NameEn: "Haochi Party"}, {ID: 2, Name: "茶", NameEn: "Tea"},
		{ID: 3, Name: "老成都", NameEn: "Old Chengdu"}, {ID: 4, Name: "Lola", NameEn: ""}, {ID: 11, Name: "一品湘", NameEn: ""}}
	text := "马卡蒂推荐几家：好吃党的牛肉面很有名。也可以试试 OLD CHENGDU, a Sichuan place. 茶 is everywhere. Lolas Kitchen is not Lola!\n" +
		"在河马点餐上都能下单。"
	cites := []aiCitation{{URL: "https://order.test/mall/s/haochi"}, {URL: "https://order.test/mall/ph/makati"},
		{URL: "https://www.foodpanda.ph/a"}, {URL: "https://foodpanda.ph/b"}, {URL: "https://reddit.com/r/x"}}
	an := geoAnalyze(text, cites, testGeoSite(), brands)
	if !an.Cited || !an.Named || len(an.Ours) != 2 || an.Ours[0].Kind != "store" || an.Ours[1].Kind != "city" {
		t.Fatalf("ours: %+v", an)
	}
	// 11 by its page; 好吃党 and Old Chengdu by name (any case); 茶 and Tea too short;
	// Lola only as a word of its own
	if !slices.Equal(an.Brands, []int64{11, 1, 3, 4}) {
		t.Fatalf("brands %v", an.Brands)
	}
	if an.Quotes["1"] != "马卡蒂推荐几家：好吃党的牛肉面很有名。" || an.Quotes["3"] != "也可以试试 OLD CHENGDU, a Sichuan place." ||
		an.Quotes["4"] != "Lolas Kitchen is not Lola!" || an.Quotes["11"] != "" {
		t.Fatalf("quotes %q", an.Quotes)
	}
	if !slices.Equal(an.Others, []string{"foodpanda.ph", "reddit.com"}) {
		t.Fatalf("others %v", an.Others)
	}
	// nothing of ours
	an = geoAnalyze("Order on foodpanda.", []aiCitation{{URL: "https://foodpanda.ph"}}, testGeoSite(), nil)
	if an.Cited || an.Named || len(an.Brands) != 0 || len(an.Ours) != 0 {
		t.Fatalf("none: %+v", an)
	}
	// the platform by its English name, in any case, as a word
	if !geoAnalyze("try HIPPO ORDER today", nil, testGeoSite(), nil).Named || geoAnalyze("hippo orders", nil, testGeoSite(), nil).Named {
		t.Fatal("Hippo Order")
	}
}

func TestGeoSentence(t *testing.T) {
	long := strings.Repeat("很长的介绍", 60) + "好吃党" + strings.Repeat("还有很多", 60) + "。"
	q := geoSentence(long, strings.Index(long, "好吃党"), len("好吃党"))
	if !strings.HasPrefix(q, "…") || !strings.HasSuffix(q, "…") || !strings.Contains(q, "好吃党") || len([]rune(q)) != 202 {
		t.Fatalf("long: %q", q)
	}
	md := "Options:\n- **Haochi** has noodles (4.6 stars) and more.\n- Other"
	if q := geoSentence(md, strings.Index(md, "Haochi"), 6); q != "Haochi has noodles (4.6 stars) and more." {
		t.Fatalf("markdown: %q", q)
	}
	cited := "外卖平台很多。**好吃党** 可以在线点单 [1][2]，营业到很晚 [3]。别的"
	if q := geoSentence(cited, strings.Index(cited, "好吃党"), len("好吃党")); q != "好吃党 可以在线点单，营业到很晚。" {
		t.Fatalf("cited: %q", q)
	}
}

func TestGeoCost(t *testing.T) {
	// Sonnet 5.5: $2 and $10 a million; two searches at a cent
	if c := geoCost("claude-sonnet-5-5", "anthropic", &aiResult{InputTokens: 10000, OutputTokens: 500, Searches: 2}); c != 0.045 {
		t.Fatalf("anthropic %v", c)
	}
	// a model without a price: $3 and $15, and three cents a call
	if c := geoCost("sonar", "openai", &aiResult{InputTokens: 1000, OutputTokens: 1000}); c != 0.048 {
		t.Fatalf("sonar %v", c)
	}
}
