package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The relay pool's page (docs/AI_RELAY_POOL_DESIGN.md §11.5):
// administrators only; relays and keys added, changed, tried and taken out.
func TestAIRelayPoolOverHTTP(t *testing.T) {
	f := newFixture(t)
	admin, owner := adminClient(t), login(t, f.owner)
	ctx := context.Background()
	clear := func() {
		_, _ = a.DB.Exec(ctx, `UPDATE ai_relay_keys SET deleted_at = now() WHERE deleted_at IS NULL`)
		_, _ = a.DB.Exec(ctx, `UPDATE ai_relays SET deleted_at = now() WHERE deleted_at IS NULL`)
		_, _ = a.DB.Exec(ctx, `DELETE FROM platform_settings WHERE key LIKE 'AI\_%'`)
		_ = a.ReloadSettings(ctx)
		// the shared test App was not built from a configuration: maps stay on
		// for the tests after this one (TestMapZonesOverHTTP)
		a.MapsOff, a.Router, a.Push = false, nil, nil
	}
	clear()
	t.Cleanup(clear)

	for _, r := range [][2]string{{"GET", "/admin/ai/relays"}, {"GET", "/admin/ai/relays/alerts"}, {"POST", "/admin/ai/relays"},
		{"PUT", "/admin/ai/relays/1"}, {"DELETE", "/admin/ai/relays/1"}, {"POST", "/admin/ai/relays/1/keys"},
		{"POST", "/admin/ai/relays/1/test"}, {"PUT", "/admin/ai/relay-keys/1"}, {"DELETE", "/admin/ai/relay-keys/1"},
		{"POST", "/admin/ai/relay-keys/1/enable"}, {"GET", "/admin/ai/relay-keys/1/minutes"}, {"GET", "/admin/ai/relay-events"},
		{"GET", "/admin/ai/route"}, {"PUT", "/admin/ai/route"}} {
		owner.want(401, "UNAUTHENTICATED", r[0], r[1], map[string]any{})
		newClient(t).want(401, "UNAUTHENTICATED", r[0], r[1], map[string]any{})
	}

	// a relay that speaks the Messages API
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-haiku-5-5","type":"model","display_name":"Haiku","created_at":"2026-01-01T00:00:00Z"}],"has_more":false}`))
		case "/v1/messages":
			var body struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "text/event-stream")
			ev := func(name string, v any) {
				b, _ := json.Marshal(v)
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
			}
			ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_http", "type": "message",
				"role": "assistant", "model": body.Model, "content": []any{}, "usage": map[string]any{"input_tokens": 12, "output_tokens": 1}}})
			ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
			ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "OK"}})
			ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
			ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"},
				"usage": map[string]any{"output_tokens": 2}})
			ev("message_stop", map[string]any{"type": "message_stop"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(relay.Close)

	admin.want(422, "VALIDATION", "POST", "/admin/ai/relays", map[string]any{"name": "缺密钥", "base_url": relay.URL})
	admin.want(422, "VALIDATION", "POST", "/admin/ai/relays", map[string]any{"name": "X", "base_url": "ftp://x", "keys": []any{map[string]any{"key": "k"}}})
	// it takes customers' chats: a model a private use asks for counts only
	// such lines (review 5b80f72 B23-8), and the problems below are the key's
	v := admin.want(200, "", "POST", "/admin/ai/relays", map[string]any{"name": "主力站", "base_url": relay.URL, "tier": 1, "chat_ok": true,
		"keys": []any{map[string]any{"key": "http-key-0001", "note": "一号"}}})
	relays := v["relays"].([]any)
	if len(relays) != 1 {
		t.Fatalf("added: %v", v)
	}
	r := relays[0].(map[string]any)
	id := int64(r["id"].(float64))
	k := r["keys"].([]any)[0].(map[string]any)
	if r["name"] != "主力站" || k["hint"] != "0001" || k["status"] != "ok" || strings.Contains(fmt.Sprint(v), "http-key-0001") {
		t.Fatalf("the relay, its key masked: %v", r)
	}
	admin.want(404, "NOT_FOUND", "PUT", "/admin/ai/relays/999999999", map[string]any{"name": "X", "base_url": relay.URL})
	v = admin.want(200, "", "PUT", fmt.Sprintf("/admin/ai/relays/%d", id), map[string]any{"name": "主力站", "base_url": relay.URL, "weight": 60, "chat_ok": true})
	if w := v["relays"].([]any)[0].(map[string]any)["weight"]; w != 60.0 {
		t.Fatalf("changed: %v", w)
	}
	v = admin.want(200, "", "POST", fmt.Sprintf("/admin/ai/relays/%d/keys", id), map[string]any{"keys": []any{map[string]any{"key": "http-key-0002"}}})
	keys := v["relays"].([]any)[0].(map[string]any)["keys"].([]any)
	if len(keys) != 2 {
		t.Fatalf("keys: %v", keys)
	}
	kid := int64(keys[1].(map[string]any)["id"].(float64))

	tr := admin.want(200, "", "POST", fmt.Sprintf("/admin/ai/relays/%d/test", id), map[string]any{"model": "claude-haiku-5-5"})
	if ks := tr["keys"].([]any); len(ks) != 2 || ks[0].(map[string]any)["ok"] != true || len(tr["models"].([]any)) != 1 || tr["pool"] == nil {
		t.Fatalf("the test: %v", tr)
	}
	v = admin.want(200, "", "PUT", fmt.Sprintf("/admin/ai/relay-keys/%d", kid), map[string]any{"rpm": 20, "note": "限速"})
	admin.want(422, "VALIDATION", "PUT", fmt.Sprintf("/admin/ai/relay-keys/%d", kid), map[string]any{"rpm": -5})
	admin.want(404, "NOT_FOUND", "PUT", "/admin/ai/relay-keys/999999999", map[string]any{})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/ai/relay-keys/%d/enable", kid), map[string]any{})
	m := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai/relay-keys/%d/minutes?tz=Asia/Manila", kid), nil)
	if len(m["minutes"].([]any)) != 60 || m["relay"] != "主力站" || m["key"].(map[string]any)["rpm"] != 20.0 {
		t.Fatalf("the key's hour: %v", m)
	}
	ev := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai/relay-events?relay_id=%d", id), nil)
	if ev["total"].(float64) < 4 {
		t.Fatalf("the record: %v", ev)
	}
	if p := admin.want(200, "", "GET", "/admin/ai/relays/alerts", nil); p["problems"] != 0.0 {
		t.Fatalf("problems: %v", p)
	}

	route := admin.want(200, "", "GET", "/admin/ai/route", nil)
	if route["rules"].(map[string]any)["strategy"] != "smart" || len(route["features"].([]any)) == 0 {
		t.Fatalf("the rules: %v", route)
	}
	rules := map[string]any{"strategy": "weighted", "sticky": true, "max_switch": 2, "rate_cool": 30, "error_cool": 60, "reserve": 20,
		"busy_at": 80, "merchant_share": 30, "check_minutes": 10, "mismatch": 20}
	route = admin.want(200, "", "PUT", "/admin/ai/route", rules)
	if route["rules"].(map[string]any)["strategy"] != "weighted" || route["rules"].(map[string]any)["max_switch"] != 2.0 {
		t.Fatalf("saved: %v", route)
	}
	rules["busy_at"] = 5
	admin.want(422, "VALIDATION", "PUT", "/admin/ai/route", rules)

	// the models of the pool, and the keys page's test through it
	models := admin.want(200, "", "GET", "/admin/ai/models", nil)
	if len(models["models"].([]any)) == 0 || len(models["open"].([]any)) != 1 || models["items"] == nil {
		t.Fatalf("models: %v", models)
	}
	if res := admin.want(200, "", "POST", "/admin/ai/test", map[string]any{"model": "claude-haiku-5-5"}); res["ok"] != true || res["relay_name"] != "主力站" {
		t.Fatalf("the test through the pool: %v", res)
	}
	list := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai-usage/calls?relay_id=%d", id), nil)
	if list["total"].(float64) < 3 {
		t.Fatalf("the relay's calls: %v", list)
	}

	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/ai/relay-keys/%d", kid), nil)
	v = admin.want(200, "", "DELETE", fmt.Sprintf("/admin/ai/relays/%d", id), nil)
	if len(v["relays"].([]any)) != 0 {
		t.Fatalf("taken out: %v", v)
	}
	admin.want(404, "NOT_FOUND", "DELETE", fmt.Sprintf("/admin/ai/relays/%d", id), nil)
	admin.want(503, "AI_OFF", "POST", "/admin/ai/test", map[string]any{"model": "claude-haiku-5-5"})
}
