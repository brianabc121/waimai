package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// The message assistant's models (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §4,
// §5, §10.7) through a relay in the test: one call sorts the message, the
// code looks things up, one call answers with the tier's model; cache
// points; versions of the set; the batch interface and its fallback.

const routeAnswer = `{"intent":"other","language":"zh","products":[],"orders":[],"need_orders":false,"faq":[],"difficulty":"%s","upset":false,"asks":1,"repeat":false,"handoff":""}`

func replyAnswer(text string, promises bool) string {
	b, _ := json.Marshal(map[string]any{"reply": text, "choices": []string{}, "order_picker": false, "intent": "other", "urgency": "normal",
		"language": "zh", "fields": []any{}, "stage": "ask", "handoff_reason": "",
		"self_check": map[string]any{"mentions_money": false, "promises": promises, "unsupported_facts": false}})
	return string(b)
}

func tryIn(t *testing.T, texts ...string) app.AssistTryIn {
	t.Helper()
	var msgs []map[string]string
	for _, s := range texts {
		msgs = append(msgs, map[string]string{"from": "customer", "text": s})
	}
	var in app.AssistTryIn
	b, _ := json.Marshal(map[string]any{"messages": msgs, "lang": "zh"})
	noErr(t, json.Unmarshal(b, &in))
	return in
}

func clearAssistModels(t *testing.T) {
	ctx := context.Background()
	clear := func() {
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM assist_model_configs`)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM ai_service_info`)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM ai_batches`)
	}
	clear()
	t.Cleanup(clear)
}

func TestAssistantModelSteps(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	admin := adminActor(t)
	var mu sync.Mutex
	difficulty, promiseFirst := "normal", false
	replies := 0
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		mu.Lock()
		defer mu.Unlock()
		model, _ := r.Body["model"].(string)
		switch {
		case r.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-haiku-5-5","display_name":"Haiku","created_at":"2026-01-01T00:00:00Z"},`+
				`{"type":"model","id":"relay-sonnet","display_name":"Relay","created_at":"2026-01-01T00:00:00Z"}],"has_more":false,"first_id":null,"last_id":null}`)
		case strings.HasPrefix(r.Path, "/v1/messages/batches"):
			relayError(w, 404, "not found")
		case strings.Contains(r.RawBody, "You sort a customer"):
			anthropicStream(w, fmt.Sprintf("msg_%d", n), model, fmt.Sprintf(routeAnswer, difficulty), 900, 60, "end_turn")
		default:
			replies++
			anthropicStream(w, fmt.Sprintf("msg_%d", n), model, replyAnswer("请问您想问哪一家分店？", promiseFirst && replies == 1), 4200, 300, "end_turn")
		}
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})

	// before anything is saved: the default set, version 0
	v, err := a.AdminAssistModels(ctx)
	noErr(t, err)
	if v.Version != 0 || v.Config.Tiers != 1 || v.Config.Reply["m"].Model != "claude-sonnet-5-5" || len(v.Builtin) < 3 {
		t.Fatalf("the default: %+v", v)
	}
	// the relay's list and whether it takes batches
	v, err = a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	if len(v.Relay) != 2 || v.Relay[1] != "relay-sonnet" || v.Service.Batch != "no" || !v.Service.On {
		t.Fatalf("what the relay offers: %+v %+v", v.Relay, v.Service)
	}

	// three tiers, the normal one a model only the relay knows
	set := v.Config
	set.Tiers = 3
	set.Reply["m"] = app.AssistStep{Model: "relay-sonnet", Effort: "low", MaxOut: 800}
	v, err = a.AdminSaveAssistModels(ctx, admin, set, "三档")
	noErr(t, err)
	if v.Version == 0 || v.Config.Reply["m"].Model != "relay-sonnet" || v.SavedBy == "" {
		t.Fatalf("saved: %+v", v)
	}
	first := v.Version

	// one message: sorted by Haiku, answered by the normal tier; nothing else
	start := relay.count()
	out, err := a.AssistTry(ctx, 0, admin.ID, "admin", "平台", tryIn(t, "你好，我想问一下开店的事"))
	noErr(t, err)
	if out.Tier != "m" || out.Handed != "" || !strings.Contains(out.Reply, "分店") {
		t.Fatalf("the try: %+v", out)
	}
	if relay.count()-start != 2 {
		t.Fatalf("one call sorts, one answers: %d calls", relay.count()-start)
	}
	route, answer := relay.req(start+1), relay.req(start+2)
	if route.Body["model"] != "claude-haiku-5-5" || answer.Body["model"] != "relay-sonnet" {
		t.Fatalf("models: %v %v", route.Body["model"], answer.Body["model"])
	}
	// cache points: the fixed rules and the facts (§4.3)
	if !strings.Contains(answer.RawBody, `"cache_control"`) || strings.Count(answer.RawBody, `"cache_control"`) < 2 {
		t.Fatalf("the answer's cache points: %.600s", answer.RawBody)
	}
	var tiers []string
	rows, err := testApp.DB.Query(ctx, `SELECT tier FROM ai_calls WHERE feature='support_assistant' AND step='try' ORDER BY id DESC LIMIT 2`)
	noErr(t, err)
	for rows.Next() {
		var s string
		noErr(t, rows.Scan(&s))
		tiers = append(tiers, s)
	}
	rows.Close()
	if len(tiers) != 2 || tiers[0] != "m" || tiers[1] != "" {
		t.Fatalf("the calls' tiers (reply, route): %v", tiers)
	}

	// hard: the top tier's model
	mu.Lock()
	difficulty = "hard"
	mu.Unlock()
	start = relay.count()
	out, err = a.AssistTry(ctx, 0, admin.ID, "admin", "平台", tryIn(t, "为什么我的账号被封了"))
	noErr(t, err)
	if out.Tier != "l" || relay.req(start + 2).Body["model"] != "claude-opus-5-5" {
		t.Fatalf("hard: %+v %v", out, relay.req(start + 2).Body["model"])
	}

	// held back: written again one tier up, once
	mu.Lock()
	difficulty, promiseFirst, replies = "normal", true, 0
	mu.Unlock()
	start = relay.count()
	out, err = a.AssistTry(ctx, 0, admin.ID, "admin", "平台", tryIn(t, "能退款吗"))
	noErr(t, err)
	if !out.Rewritten || out.Tier != "l" || out.Held != "" || relay.count()-start != 3 || relay.req(start + 3).Body["model"] != "claude-opus-5-5" ||
		!strings.Contains(relay.req(start+3).RawBody, "held back") {
		t.Fatalf("rewritten one tier up: %+v (%d calls)", out, relay.count()-start)
	}

	// "thanks" calls no model
	start = relay.count()
	out, err = a.AssistTry(ctx, 0, admin.ID, "admin", "平台", tryIn(t, "谢谢！"))
	noErr(t, err)
	if out.Gate != "pleasantry" || relay.count() != start {
		t.Fatalf("the gate: %+v", out)
	}

	// versions: back to the default, saved again as the newest
	hist, err := a.AdminAssistModelHistory(ctx)
	noErr(t, err)
	if len(hist) != 1 || hist[0].Version != first {
		t.Fatalf("history: %+v", hist)
	}
	set.Tiers = 1
	_, err = a.AdminSaveAssistModels(ctx, admin, set, "一档")
	noErr(t, err)
	v, err = a.AdminRevertAssistModels(ctx, admin, first)
	noErr(t, err)
	if v.Version <= first || v.Config.Tiers != 3 || v.Config.Reply["m"].Model != "relay-sonnet" {
		t.Fatalf("reverted: %+v", v)
	}
	hist, err = a.AdminAssistModelHistory(ctx)
	noErr(t, err)
	if len(hist) != 3 || hist[0].RevertedFrom == nil || *hist[0].RevertedFrom != first {
		t.Fatalf("history after going back: %+v", hist)
	}
	if _, err := a.AdminRevertAssistModels(ctx, admin, 999999); err == nil {
		t.Fatalf("no such version")
	}

	// a model without a price: the page says so; typing one prices it
	v, err = a.AdminAssistModels(ctx)
	noErr(t, err)
	if _, ok := v.Prices["relay-sonnet"]; ok {
		t.Fatalf("relay-sonnet has no price yet")
	}
	prices, err := a.AdminSaveModelPrices(ctx, admin, map[string]app.AIModelPrice{"relay-sonnet": {In: 2, Out: 8}})
	noErr(t, err)
	t.Cleanup(func() { _, _ = a.AdminSaveModelPrices(context.Background(), admin, map[string]app.AIModelPrice{}) })
	if prices["relay-sonnet"].Out != 8 {
		t.Fatalf("prices: %v", prices)
	}
	mu.Lock()
	promiseFirst = false
	mu.Unlock()
	_, err = a.AssistTry(ctx, 0, admin.ID, "admin", "平台", tryIn(t, "怎么开发票"))
	noErr(t, err)
	var cost *float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT cost_usd::float8 FROM ai_calls WHERE model='relay-sonnet' ORDER BY id DESC LIMIT 1`).Scan(&cost))
	// 4200 in, 300 out at 2 and 8 a million
	if cost == nil || *cost < 0.0107 || *cost > 0.0109 {
		t.Fatalf("priced by the typed price: %v", cost)
	}
}

func TestAIBatch(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	var mu sync.Mutex
	ended := false
	var sent []string
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		batch := func(status string) {
			fmt.Fprintf(w, `{"id":"msgbatch_t1","type":"message_batch","processing_status":%q,"request_counts":{"processing":0,"succeeded":2,"errored":1,"canceled":0,"expired":0},`+
				`"created_at":"2026-11-29T00:00:00Z","expires_at":"2026-11-30T00:00:00Z","ended_at":null,"archived_at":null,"cancel_initiated_at":null,"results_url":null}`, status)
		}
		switch {
		case r.Path == "/v1/models":
			fmt.Fprint(w, `{"data":[],"has_more":false,"first_id":null,"last_id":null}`)
		case r.Path == "/v1/messages/batches" && r.Body == nil:
			fmt.Fprint(w, `{"data":[],"has_more":false,"first_id":null,"last_id":null}`)
		case r.Path == "/v1/messages/batches":
			for _, q := range r.Body["requests"].([]any) {
				sent = append(sent, q.(map[string]any)["custom_id"].(string))
			}
			batch("in_progress")
		case r.Path == "/v1/messages/batches/msgbatch_t1":
			if ended {
				batch("ended")
			} else {
				batch("in_progress")
			}
		case r.Path == "/v1/messages/batches/msgbatch_t1/results":
			w.Header().Set("Content-Type", "application/x-jsonl")
			for _, id := range []string{"a", "b"} {
				fmt.Fprintf(w, `{"custom_id":%q,"result":{"type":"succeeded","message":{"id":"msg_%s","type":"message","role":"assistant","model":"claude-haiku-5-5",`+
					`"content":[{"type":"text","text":"said %s"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1000000,"output_tokens":0}}}}`+"\n", id, id, id)
			}
			fmt.Fprint(w, `{"custom_id":"c","result":{"type":"errored","error":{"type":"error","error":{"type":"overloaded_error","message":"busy"}}}}`+"\n")
		default:
			anthropicStream(w, fmt.Sprintf("msg_%d", n), "claude-haiku-5-5", "said one", 1000, 10, "end_turn")
		}
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})

	// the relay was never asked: one call at a time, at the full price
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "x"))
	if got := app.BatchEchoGot(); got["x"] != "said one" {
		t.Fatalf("one by one: %v", got)
	}
	var batched bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT batch FROM ai_calls WHERE detail='echo x' ORDER BY id DESC LIMIT 1`).Scan(&batched))
	if batched {
		t.Fatalf("not a batch call")
	}

	// the relay takes batches: sent as one, read when it ended
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "a", "b", "c"))
	if len(sent) != 3 || len(app.BatchEchoGot()) != 0 {
		t.Fatalf("sent as one batch: %v %v", sent, app.BatchEchoGot())
	}
	n, err := a.AIBatchPoll(ctx)
	noErr(t, err)
	if n != 0 || len(app.BatchEchoGot()) != 0 {
		t.Fatalf("still at work: %d", n)
	}
	mu.Lock()
	ended = true
	mu.Unlock()
	_, _ = testApp.DB.Exec(ctx, `UPDATE ai_batches SET checked_at = now() - interval '1 hour'`)
	n, err = a.AIBatchPoll(ctx)
	noErr(t, err)
	got := app.BatchEchoGot()
	if n != 1 || got["a"] != "said a" || got["b"] != "said b" || !strings.Contains(got["c"], "busy") {
		t.Fatalf("the answers: %d %v", n, got)
	}
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM ai_batches WHERE external_id='msgbatch_t1'`).Scan(&status))
	if status != "done" {
		t.Fatalf("batch: %s", status)
	}
	// half the price: a million tokens in at Haiku's price
	var cost float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT cost_usd::float8, batch FROM ai_calls WHERE detail='echo a'`).Scan(&cost, &batched))
	full, _ := app.AICostOf("claude-haiku-5-5", 1_000_000, 0)
	if !batched || cost < full/2-0.0001 || cost > full/2+0.0001 {
		t.Fatalf("a batch call costs half: %v of %v (%v)", cost, full, batched)
	}

	// work the platform keeps out of batches is asked now
	sent = nil
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", false, "y"))
	if len(sent) != 0 || app.BatchEchoGot()["y"] != "said one" {
		t.Fatalf("not batched: %v %v", sent, app.BatchEchoGot())
	}
}
