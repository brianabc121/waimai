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
	"github.com/brianabc121/waimai/internal/config"
)

// A token relay in a test: it speaks one of the two protocols and answers
// what the test says. docs/AI_USAGE_DESIGN.md §7.

type relayReq struct {
	Path    string
	Auth    string
	APIKey  string
	Body    map[string]any
	RawBody string
}

type fakeRelay struct {
	mu   sync.Mutex
	reqs []relayReq
	// answer writes the reply to request n (from 1).
	answer func(n int, r relayReq, w http.ResponseWriter)
	srv    *httptest.Server
}

func newFakeRelay(t *testing.T, answer func(n int, r relayReq, w http.ResponseWriter)) *fakeRelay {
	f := &fakeRelay{answer: answer}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		raw, _ := io.ReadAll(hr.Body)
		r := relayReq{Path: hr.URL.Path, Auth: hr.Header.Get("Authorization"), APIKey: hr.Header.Get("X-Api-Key"), RawBody: string(raw)}
		_ = json.Unmarshal(raw, &r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, r)
		n := len(f.reqs)
		f.mu.Unlock()
		f.answer(n, r, w)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelay) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *fakeRelay) req(n int) relayReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[n-1]
}

// anthropicStream answers in the Messages API's event stream.
func anthropicStream(w http.ResponseWriter, id, model, text string, in, out int, stop string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Request-Id", "req_"+id)
	ev := func(name string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	}
	ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant",
		"model": model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": in, "output_tokens": 1}}})
	ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
	for len(text) > 0 { // in pieces, as a stream comes
		n := min(len(text), 40)
		for n < len(text) && !utf8Start(text[n]) {
			n++
		}
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": text[:n]}})
		text = text[n:]
	}
	ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": out}})
	ev("message_stop", map[string]any{"type": "message_stop"})
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

func relayError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": "invalid_request_error", "message": msg}})
	_, _ = w.Write(b)
}

const relayPriceList = `{"kind":"price_list","items":[` +
	`{"code":"K1","category":"饮品","name":"冰美式","name_alt":"","description":"","price_text":"95","variant_group":"","variants":[],"box":[10,10,300,40],"unsure":[]},` +
	`{"code":"K2","category":"饮品","name":"拿铁","name_alt":"","description":"","price_text":"120P","variant_group":"","variants":[],"box":[10,50,300,80],"unsure":[]}],` +
	`"category_notes":[],"other":[]}`

func relayApp(t *testing.T, cfg config.Config) *app.App {
	t.Helper()
	app.SetAIRetryWait(time.Millisecond)
	t.Cleanup(func() { app.SetAIRetryWait(0) })
	a := settingsApp(t, cfg)
	a.ReadBackoff = time.Millisecond
	return a
}

type callRow struct {
	Feature, ActorKind, ActorName, RefKind, Detail, Status, ErrorCode, Error, Source, Protocol, Model, Served, ResponseID, RequestID, Degraded string
	MerchantID, BranchID, ActorID, RefID, RefItemID                                                                                            *int64
	In, Out, CacheRead                                                                                                                         int64
	HTTP, Try, Attempt                                                                                                                         int
	UsageKnown                                                                                                                                 bool
	Cost                                                                                                                                       *float64
}

func callsFor(t *testing.T, where string, args ...any) []callRow {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT feature, actor_kind, actor_name, ref_kind, detail, status, error_code, error,
			source, protocol, model, served_model, response_id, request_id, degraded, merchant_id, branch_id, actor_id, ref_id, ref_item_id,
			input_tokens, output_tokens, cache_read_tokens, http_status, try, attempt, usage_known, cost_usd::float8
		FROM ai_calls WHERE `+where+` ORDER BY id`, args...)
	noErr(t, err)
	defer rows.Close()
	var out []callRow
	for rows.Next() {
		var c callRow
		noErr(t, rows.Scan(&c.Feature, &c.ActorKind, &c.ActorName, &c.RefKind, &c.Detail, &c.Status, &c.ErrorCode, &c.Error, &c.Source,
			&c.Protocol, &c.Model, &c.Served, &c.ResponseID, &c.RequestID, &c.Degraded, &c.MerchantID, &c.BranchID, &c.ActorID, &c.RefID,
			&c.RefItemID, &c.In, &c.Out, &c.CacheRead, &c.HTTP, &c.Try, &c.Attempt, &c.UsageKnown, &c.Cost))
		out = append(out, c)
	}
	noErr(t, rows.Err())
	return out
}

func branchMerchant(t *testing.T, branchID int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&id))
	return id
}

// Pictures are read through a relay that speaks the Anthropic protocol and
// does not take output_config: the first request is refused, the plainer
// one goes through and the relay is remembered as such. Every request is put
// down against the store, the import, the picture and who uploaded it.
func TestAIRelayAnthropicReadsPictures(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	owner := ownerOf(t, s.branchID)
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		if strings.Contains(r.RawBody, `"output_config"`) {
			relayError(w, 400, "output_config: Extra inputs are not permitted (key sk-relay-secret-123456)")
			return
		}
		anthropicStream(w, fmt.Sprintf("msg_relay_%d", n), "claude-opus-5-5-served", relayPriceList, 1200, 340, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-secret-123456",
		MenuVisionModel: "relay/claude-opus-5-5"})
	if r := a.MenuReader; r == nil || r.Name() != "relay/claude-opus-5-5" {
		t.Fatalf("reader: %v", r)
	}
	v, err := a.AdminSettings(ctx)
	noErr(t, err)
	if v.Active.AI.Source != "relay" || v.Active.AI.Protocol != "anthropic" || v.Active.AI.URL != relay.srv.URL+"/v1/messages" ||
		!v.Active.AI.Plain || !v.Active.VisionPDF || v.Active.Translate != "claude-haiku-5-5" {
		t.Fatalf("settings page: %+v", v.Active)
	}

	id, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), owner)
	noErr(t, err)
	picSeq++
	img, err := a.AddImportImage(ctx, app.StoreImports(s.branchID), id, "drinks.jpg", picture(t, picSeq))
	noErr(t, err)
	noErr(t, a.ReadImportImage(ctx, img.ID))
	m, err := a.GetImageImport(ctx, app.StoreImports(s.branchID), id)
	noErr(t, err)
	if len(m.Rows) != 2 || rowByName(t, m, "拿铁").Price == nil || *rowByName(t, m, "拿铁").Price != 12000 {
		t.Fatalf("rows read through the relay: %+v", m.Rows)
	}

	if relay.count() != 2 {
		t.Fatalf("requests: %d", relay.count())
	}
	first, second := relay.req(1), relay.req(2)
	if first.Path != "/v1/messages" || first.Auth != "Bearer sk-relay-secret-123456" || first.APIKey != "sk-relay-secret-123456" {
		t.Fatalf("first request: %s auth=%q key=%q", first.Path, first.Auth, first.APIKey)
	}
	if first.Body["model"] != "relay/claude-opus-5-5" || strings.Contains(first.RawBody, "fallbacks") || !strings.Contains(first.RawBody, `"type":"image"`) {
		t.Fatalf("first body: %.300s", first.RawBody)
	}
	if strings.Contains(second.RawBody, "output_config") || !strings.Contains(second.RawBody, "JSON Schema") {
		t.Fatalf("the second request asks for the JSON in words: %.300s", second.RawBody)
	}

	merchant := branchMerchant(t, s.branchID)
	calls := callsFor(t, `ref_kind='menu_import' AND ref_id=$1`, id)
	if len(calls) != 2 {
		t.Fatalf("calls: %+v", calls)
	}
	bad, ok := calls[0], calls[1]
	if bad.Status != "failed" || bad.ErrorCode != "bad_request" || bad.HTTP != 400 || bad.Attempt != 1 || bad.In != 0 ||
		strings.Contains(bad.Error, "sk-relay-secret") || !strings.Contains(bad.Error, "output_config") {
		t.Fatalf("refused request: %+v", bad)
	}
	if ok.Status != "ok" || ok.Attempt != 2 || ok.Try != 1 || ok.Degraded != "effort,schema:prompt" || ok.In != 1200 || ok.Out != 340 ||
		ok.Served != "claude-opus-5-5-served" || ok.ResponseID != "msg_relay_2" || ok.RequestID != "req_msg_relay_2" ||
		ok.Source != "relay" || ok.Protocol != "anthropic" || ok.Feature != "menu_image_read" || ok.Detail != "drinks.jpg" {
		t.Fatalf("the call that went through: %+v", ok)
	}
	if ok.MerchantID == nil || *ok.MerchantID != merchant || ok.BranchID == nil || *ok.BranchID != s.branchID ||
		ok.ActorKind != "staff" || ok.ActorID == nil || *ok.ActorID != owner.ID || ok.ActorName != "Owner" ||
		ok.RefItemID == nil || *ok.RefItemID != img.ID {
		t.Fatalf("whose call: %+v", ok)
	}
	// Opus 5.5 at $4 / $20 a million: 1200 × 4 / 1e6 + 340 × 20 / 1e6 = 0.0048 + 0.0068
	if ok.Cost == nil || fmt.Sprintf("%.4f", *ok.Cost) != "0.0116" || !ok.UsageKnown {
		t.Fatalf("cost: %v", ok.Cost)
	}

	// the relay is known now: the next picture takes one request
	picSeq++
	img2, err := a.AddImportImage(ctx, app.StoreImports(s.branchID), id, "drinks-2.jpg", picture(t, picSeq))
	noErr(t, err)
	noErr(t, a.ReadImportImage(ctx, img2.ID))
	if relay.count() != 3 || strings.Contains(relay.req(3).RawBody, "output_config") {
		t.Fatalf("learned: %d requests", relay.count())
	}

	// the usage page, for this merchant
	f := app.AIUsageFilter{Merchant: fmt.Sprint(merchant), TZ: "Asia/Manila"}
	u, err := a.AIUsage(ctx, f)
	noErr(t, err)
	if u.Totals.Calls != 3 || u.Totals.Failed != 1 || u.Totals.InputTokens != 2400 || u.Totals.OutputTokens != 680 || u.Totals.Tokens != 3080 ||
		len(u.Merchants) != 1 || u.Merchants[0].ID != merchant || len(u.Stores) != 1 || u.Stores[0].ID != s.branchID ||
		len(u.Features) != 1 || u.Features[0].Key != "menu_image_read" || len(u.Days) != 1 || u.Service.Source != "relay" {
		t.Fatalf("usage: %+v", u)
	}
	list, err := a.AICalls(ctx, f)
	noErr(t, err)
	if list.Total != 3 || list.Items[0].Detail != "drinks-2.jpg" || list.Items[0].BranchName == "" || list.Items[0].MerchantName == "" {
		t.Fatalf("calls: %+v", list)
	}
	d, err := a.AICallDetail(ctx, list.Items[2].ID, "zh")
	noErr(t, err)
	if d.Import == nil || d.Import.ID != id || len(d.Import.Images) != 2 || d.Import.Images[0].Filename != "drinks.jpg" ||
		len(d.Related) != 3 || d.RelatedTotals.Tokens != 3080 {
		t.Fatalf("traced back: %+v", d)
	}
	csv, err := a.AICallsCSV(ctx, f)
	noErr(t, err)
	if !strings.HasPrefix(string(csv), "\ufeff编号,时间,商户") || !strings.Contains(string(csv), "msg_relay_2") ||
		!strings.Contains(string(csv), "menu_import#") {
		t.Fatalf("csv: %s", csv)
	}
	_, err = a.AIUsage(ctx, app.AIUsageFilter{Merchant: "nope"})
	wantCode(t, err, "VALIDATION")

	// written once
	if _, err := testApp.DB.Exec(ctx, `UPDATE ai_calls SET input_tokens = 0 WHERE ref_id = $1`, id); err == nil {
		t.Fatal("a call was changed")
	}
}

// openaiStream answers in Chat Completions chunks, the usage in the last one.
func openaiStream(w http.ResponseWriter, id, model, text string, prompt, cached, completion int) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Oneapi-Request-Id", "one-"+id)
	for len(text) > 0 {
		n := min(len(text), 30)
		for n < len(text) && !utf8Start(text[n]) {
			n++
		}
		b, _ := json.Marshal(map[string]any{"id": id, "model": model, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": text[:n]}}}})
		fmt.Fprintf(w, "data: %s\n\n", b)
		text = text[n:]
	}
	b, _ := json.Marshal(map[string]any{"id": id, "model": model, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}})
	fmt.Fprintf(w, "data: %s\n\n", b)
	if prompt > 0 {
		b, _ = json.Marshal(map[string]any{"id": id, "model": model, "choices": []any{},
			"usage": map[string]any{"prompt_tokens": prompt, "completion_tokens": completion, "prompt_tokens_details": map[string]any{"cached_tokens": cached}}})
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// A relay that speaks the OpenAI format: the try-out on the settings page,
// reading the sample picture, translating, and the steps down when the relay
// takes no JSON schema.
func TestAIRelayOpenAI(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		if r.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-relay"},{"id":"claude-sonnet-5-5"}]}`))
			return
		}
		if r.Path != "/v1/chat/completions" {
			http.NotFound(w, nil)
			return
		}
		if rf, _ := r.Body["response_format"].(map[string]any); rf["type"] == "json_schema" {
			relayError(w, 400, "response_format type json_schema is not supported by this channel")
			return
		}
		msgs, _ := r.Body["messages"].([]any)
		user, _ := msgs[1].(map[string]any)
		parts, _ := user["content"].([]any)
		var text string
		for _, p := range parts {
			if pm, _ := p.(map[string]any); pm["type"] == "text" {
				text, _ = pm["text"].(string)
			}
		}
		switch {
		case strings.Contains(text, "Read this price list"):
			openaiStream(w, fmt.Sprintf("chatcmpl-%d", n), "gpt-relay-vision", "```json\n"+relayPriceList+"\n```", 900, 100, 200)
		case strings.Contains(text, "Translate into"):
			body := text[strings.Index(text, "{"):]
			var in struct {
				Texts []struct {
					ID   int    `json:"id"`
					Text string `json:"text"`
				} `json:"texts"`
			}
			_ = json.Unmarshal([]byte(body), &in)
			var out []map[string]any
			for _, x := range in.Texts {
				out = append(out, map[string]any{"id": x.ID, "text": "EN " + x.Text})
			}
			b, _ := json.Marshal(map[string]any{"translations": out})
			// this one answers in one piece, without a stream
			w.Header().Set("Content-Type", "application/json")
			reply, _ := json.Marshal(map[string]any{"id": "chatcmpl-tr", "model": "gpt-relay", "choices": []any{map[string]any{"index": 0,
				"message": map[string]any{"role": "assistant", "content": string(b)}, "finish_reason": "stop"}},
				"usage": map[string]any{"prompt_tokens": 80, "completion_tokens": 20}})
			_, _ = w.Write(reply)
		default:
			openaiStream(w, fmt.Sprintf("chatcmpl-%d", n), "gpt-relay", "OK", 30, 0, 2)
		}
	})
	a := relayApp(t, config.Config{AIRelayProtocol: "openai", AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "relay-key-abcdef",
		MenuVisionModel: "gpt-relay-vision", TranslateProvider: "gpt-relay"})
	v, err := a.AdminSettings(ctx)
	noErr(t, err)
	if v.Active.AI.URL != relay.srv.URL+"/v1/chat/completions" || v.Active.VisionPDF || v.Active.Translate != "gpt-relay" {
		t.Fatalf("settings page: %+v", v.Active)
	}

	models, err := a.RelayModels(ctx)
	noErr(t, err)
	if len(models) != 2 || models[0] != "gpt-relay" {
		t.Fatalf("models: %v", models)
	}

	res, err := a.TryModelService(ctx, admin, "gpt-relay")
	noErr(t, err)
	if !res.OK || res.Reply != "OK" || res.ServedModel != "gpt-relay" || res.RequestID == "" || res.InputTokens != 30 || res.CostUSD != nil {
		t.Fatalf("try: %+v", res)
	}
	// the try's request, then the list of models read for the models tab
	if r := relay.req(relay.count() - 1); r.Auth != "Bearer relay-key-abcdef" || r.Body["stream"] != true || r.Body["stream_options"] == nil {
		t.Fatalf("the try's request: %+v", r)
	}
	if r := relay.req(relay.count()); r.Path != "/v1/models" {
		t.Fatalf("after a try the models are read: %+v", r)
	}
	var offered []string
	var batch string
	noErr(t, a.DB.QueryRow(ctx, `SELECT models, batch FROM ai_service_info ORDER BY checked_at DESC LIMIT 1`).Scan(&offered, &batch))
	if len(offered) != 2 || batch != "no" {
		t.Fatalf("what the service offers: %v %q", offered, batch)
	}

	start := relay.count()
	vt, err := a.TryVision(ctx, admin)
	noErr(t, err)
	if !vt.OK || len(vt.Items) != 2 || vt.InputTokens != 900 || vt.OutputTokens != 200 {
		t.Fatalf("reading the sample: %+v", vt)
	}
	// json_schema refused, json_object taken
	if relay.count() != start+2 {
		t.Fatalf("requests for the sample: %d", relay.count()-start)
	}
	pic := relay.req(start + 2)
	if !strings.Contains(pic.RawBody, `"image_url"`) || !strings.Contains(pic.RawBody, "data:image/jpeg;base64,") ||
		!strings.Contains(pic.RawBody, `"json_object"`) {
		t.Fatalf("the picture's request: %.300s", pic.RawBody)
	}
	host := strings.TrimPrefix(relay.srv.URL, "http://")
	calls := callsFor(t, `feature='vision_test' AND actor_id=$1 AND endpoint=$2`, admin.ID, host)
	if len(calls) != 2 || calls[0].Status != "failed" || calls[1].Status != "ok" || calls[1].In != 800 || calls[1].CacheRead != 100 ||
		calls[1].Out != 200 || calls[1].RequestID != "one-chatcmpl-"+fmt.Sprint(start+2) || calls[1].Degraded != "schema:json_object" ||
		calls[1].MerchantID != nil || calls[1].ActorKind != "admin" || calls[1].ActorName == "" {
		t.Fatalf("the sample's calls: %+v", calls)
	}

	out, err := a.Translator.Translate(context.Background(), "zh", "en", []string{"牛肉面", "冰美式"})
	noErr(t, err)
	if out[0] != "EN 牛肉面" || out[1] != "EN 冰美式" {
		t.Fatalf("translated: %v", out)
	}
	if tr := callsFor(t, `response_id='chatcmpl-tr' AND endpoint=$1`, host); len(tr) != 1 || tr[0].Feature != "other" || tr[0].In != 80 {
		t.Fatalf("a call without a use is still put down: %+v", tr)
	}

	// no PDF through the OpenAI format
	s := newStore(t, false)
	st, err := a.ImageImportStatus(ctx, app.StoreImports(s.branchID))
	noErr(t, err)
	if st.PDF {
		t.Fatal("PDF offered through the OpenAI format")
	}
	id, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), ownerOf(t, s.branchID))
	noErr(t, err)
	_, err = a.AddImportImage(ctx, app.StoreImports(s.branchID), id, "menu.pdf", []byte("%PDF-1.4 a page"))
	wantCode(t, err, "VALIDATION")
}

// Failures are put down too: a wrong key turns reading off for the merchant,
// a busy relay is tried again.
func TestAIRelayFailures(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	busy := 2
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		switch {
		case strings.Contains(r.RawBody, "wrong.jpg"), r.Auth == "Bearer wrong":
			relayError(w, 401, "invalid token")
		case busy > 0:
			busy--
			relayError(w, 503, "no channel available for this model")
		default:
			anthropicStream(w, fmt.Sprintf("msg_%d", n), "m", `{"translations":[{"id":1,"text":"Beef noodles"}]}`, 50, 10, "end_turn")
		}
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "wrong"})
	id, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), ownerOf(t, s.branchID))
	noErr(t, err)
	picSeq++
	img, err := a.AddImportImage(ctx, app.StoreImports(s.branchID), id, "p.jpg", picture(t, picSeq))
	noErr(t, err)
	noErr(t, a.ReadImportImage(ctx, img.ID))
	m, err := a.GetImageImport(ctx, app.StoreImports(s.branchID), id)
	noErr(t, err)
	if len(m.Images) != 1 || m.Images[0].Status != "failed" || m.Images[0].Error != "off" {
		t.Fatalf("a refused key: %+v", m.Images)
	}
	calls := callsFor(t, `ref_kind='menu_import' AND ref_id=$1`, id)
	if len(calls) != 1 || calls[0].ErrorCode != "auth" || calls[0].HTTP != 401 || calls[0].UsageKnown {
		t.Fatalf("refused call: %+v", calls)
	}

	b := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "right-key-0001", TranslateProvider: "claude-haiku-5-5"})
	before := relay.count()
	out, err := b.Translator.Translate(ctx, "zh", "en", []string{"牛肉面"})
	noErr(t, err)
	if out[0] != "Beef noodles" || relay.count() != before+3 {
		t.Fatalf("translated after %d requests: %v", relay.count()-before, out)
	}
	tr := callsFor(t, `endpoint=$1 AND feature='other'`, strings.TrimPrefix(relay.srv.URL, "http://"))
	if len(tr) != 3 || tr[0].Status != "failed" || tr[0].ErrorCode != "server" || tr[0].HTTP != 503 || tr[1].Attempt != 2 ||
		tr[2].Status != "ok" || tr[2].Attempt != 3 || tr[2].In != 50 {
		t.Fatalf("a busy relay, tried again: %+v", tr)
	}
}

func TestAIRelaySettings(t *testing.T) {
	need(t)
	ctx := context.Background()
	actor := adminActor(t)
	clear := func() { _, _ = testApp.DB.Exec(ctx, `DELETE FROM platform_settings`) }
	clear()
	t.Cleanup(clear)
	// without a relay in the pool, the environment's key is the service
	a := settingsApp(t, config.Config{AnthropicAPIKey: "sk-ant-env-key-0001"})
	v, err := a.AdminSettings(ctx)
	noErr(t, err)
	if v.Active.AI.Source != "anthropic" || v.Active.AI.URL != "https://api.anthropic.com/v1/messages" || v.Active.Vision != "claude-opus-5-5" ||
		v.Active.AI.Lines != 1 {
		t.Fatalf("Anthropic itself: %+v", v.Active)
	}
	// the relays moved to their own page: the keys page no longer takes them
	for _, k := range []string{"AI_RELAY_PROTOCOL", "AI_RELAY_BASE_URL", "AI_RELAY_API_KEY", "ANTHROPIC_API_KEY"} {
		_, err = a.AdminSaveSettings(ctx, actor, map[string]string{k: "x"})
		wantCode(t, err, "VALIDATION")
	}
	// the pool's rules are checked
	for k, bad := range map[string]string{"AI_ROUTE_STRATEGY": "fast", "AI_ROUTE_STICKY": "yes", "AI_ROUTE_MAX_SWITCH": "11",
		"AI_ROUTE_BUSY_AT": "5", "AI_ROUTE_RESERVE_REALTIME": "95", "AI_RELAY_CHECK_MINUTES": "0", "AI_ALERT_WEBHOOK": "ftp://hook"} {
		_, err = a.AdminSaveSettings(ctx, actor, map[string]string{k: bad})
		wantCode(t, err, "VALIDATION")
	}
	_, err = a.AdminSaveSettings(ctx, actor, map[string]string{"MENU_VISION_MODEL": "bad model name"})
	wantCode(t, err, "VALIDATION")
	v, err = a.AdminSaveSettings(ctx, actor, map[string]string{"MENU_VISION_MODEL": "anthropic/claude-sonnet-5.5",
		"AI_ROUTE_STRATEGY": "round_robin", "AI_ALERT_WEBHOOK": "https://hooks.example.com/ai-alert-abcd"})
	noErr(t, err)
	if v.Active.Vision != "anthropic/claude-sonnet-5.5" {
		t.Fatalf("the model: %+v", v.Active)
	}
	if s := settingOf(t, v, "AI_ALERT_WEBHOOK"); s.Value != "••••••••abcd" || s.Group != "ai_route" {
		t.Fatalf("the webhook is masked: %+v", s)
	}
	if r := a.MenuReader; r == nil || r.Name() != "anthropic/claude-sonnet-5.5" {
		t.Fatalf("in use at once: %v", r)
	}
	route, err := a.AIRoute(ctx)
	noErr(t, err)
	if route.Rules.Strategy != "round_robin" || !route.Rules.Sticky || route.Rules.MaxSwitch != 3 || !route.WebhookSet ||
		route.Webhook != "••••••••abcd" {
		t.Fatalf("the rules: %+v", route)
	}
	_, err = a.TryModelService(ctx, actor, "no spaces please")
	wantCode(t, err, "VALIDATION")
}
