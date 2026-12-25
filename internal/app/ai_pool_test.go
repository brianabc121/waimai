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

// The relay pool against the database (docs/AI_RELAY_POOL_DESIGN.md §12):
// the move of the old settings, the back office's relays and keys, a call
// that moves on to another line, keys turned off and back on, and what a
// second process learns.

// poolRelay is a relay in a test whose keys each answer as the test says:
// ok, rate (429), auth (401), quota (402), nomodel (404).
type poolRelay struct {
	*fakeRelay
	mu     sync.Mutex
	by     map[string]string
	models []string
}

func newPoolRelay(t *testing.T, models ...string) *poolRelay {
	p := &poolRelay{by: map[string]string{}, models: models}
	p.fakeRelay = newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		key := r.APIKey
		if key == "" {
			key = strings.TrimPrefix(r.Auth, "Bearer ")
		}
		switch {
		case r.Path == "/v1/models":
			var data []map[string]any
			for _, m := range p.models {
				data = append(data, map[string]any{"id": m, "type": "model", "display_name": m, "created_at": "2026-01-01T00:00:00Z"})
			}
			w.Header().Set("Content-Type", "application/json")
			b, _ := json.Marshal(map[string]any{"data": data, "has_more": false})
			_, _ = w.Write(b)
		case strings.HasPrefix(r.Path, "/v1/messages/batches"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[],"has_more":false}`))
		case r.Path == "/v1/messages":
			p.mu.Lock()
			how := p.by[key]
			p.mu.Unlock()
			switch how {
			case "rate":
				w.Header().Set("Retry-After", "60")
				relayError(w, http.StatusTooManyRequests, "rate limited, slow down")
			case "auth":
				relayError(w, http.StatusUnauthorized, "invalid x-api-key")
			case "quota":
				relayError(w, http.StatusPaymentRequired, "insufficient balance")
			case "nomodel":
				relayError(w, http.StatusNotFound, "model not found")
			default:
				w.Header().Set("Anthropic-Ratelimit-Requests-Limit", "50")
				model, _ := r.Body["model"].(string)
				anthropicStream(w, fmt.Sprintf("msg_%d", n), model, "OK", 20, 2, "end_turn")
			}
		default:
			relayError(w, http.StatusNotFound, "no such path")
		}
	})
	return p
}

func (p *poolRelay) set(key, how string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.by[key] = how
}

// asked counts the questions (not the model lists) the relay was sent.
func (p *poolRelay) asked() int {
	n := 0
	p.fakeRelay.mu.Lock()
	defer p.fakeRelay.mu.Unlock()
	for _, r := range p.reqs {
		if r.Path == "/v1/messages" {
			n++
		}
	}
	return n
}

// poolStart begins a test with no relay and no saved setting, and leaves
// none behind: the relays are taken out (their rows stay, as in use).
func poolStart(t *testing.T, cfg config.Config) (*app.App, app.AdminActor) {
	t.Helper()
	need(t)
	ctx := context.Background()
	clear := func() {
		_, _ = testApp.DB.Exec(ctx, `UPDATE ai_relay_keys SET deleted_at = now() WHERE deleted_at IS NULL`)
		_, _ = testApp.DB.Exec(ctx, `UPDATE ai_relays SET deleted_at = now() WHERE deleted_at IS NULL`)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM platform_settings`)
	}
	clear()
	t.Cleanup(clear)
	actor := adminActor(t)
	return relayApp(t, cfg), actor
}

type lineCall struct {
	ID                                         int64
	Feature, Relay, Hint, Route, Group, Status string
	ErrorCode, ActorKind                       string
	RelayID, KeyID                             *int64
	HTTP, Attempt                              int
	Switched                                   bool
	Ratio, Cost                                *float64
}

func lineCalls(t *testing.T, where string, args ...any) []lineCall {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT id, feature, relay_name, key_hint, route, call_group, status, error_code,
			actor_kind, relay_id, relay_key_id, http_status, attempt, switched, price_ratio::float8, cost_usd::float8
		FROM ai_calls WHERE `+where+` ORDER BY id`, args...)
	noErr(t, err)
	defer rows.Close()
	var out []lineCall
	for rows.Next() {
		var c lineCall
		noErr(t, rows.Scan(&c.ID, &c.Feature, &c.Relay, &c.Hint, &c.Route, &c.Group, &c.Status, &c.ErrorCode, &c.ActorKind, &c.RelayID,
			&c.KeyID, &c.HTTP, &c.Attempt, &c.Switched, &c.Ratio, &c.Cost))
		out = append(out, c)
	}
	noErr(t, rows.Err())
	return out
}

// lastCall is the requests of the latest call through the key's relay.
func lastCall(t *testing.T, keys ...int64) []lineCall {
	t.Helper()
	var group string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT call_group FROM ai_calls WHERE relay_key_id = ANY($1)
		ORDER BY id DESC LIMIT 1`, keys).Scan(&group))
	return lineCalls(t, `call_group = $1`, group)
}

func keyOf(t *testing.T, v *app.AIPoolView, id int64) app.AIRelayKeyView {
	t.Helper()
	for _, r := range v.Relays {
		for _, k := range r.Keys {
			if k.ID == id {
				return k
			}
		}
	}
	t.Fatalf("no key %d in %+v", id, v.Relays)
	return app.AIRelayKeyView{}
}

func relayNamed(t *testing.T, v *app.AIPoolView, name string) app.AIRelayView {
	t.Helper()
	for _, r := range v.Relays {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no relay %s in %+v", name, v.Relays)
	return app.AIRelayView{}
}

func eventKinds(t *testing.T, a *app.App, keyID int64) map[string]int {
	t.Helper()
	l, err := a.AIRelayEvents(context.Background(), app.AIRelayEventFilter{KeyID: keyID})
	noErr(t, err)
	out := map[string]int{}
	for _, e := range l.Items {
		out[e.Kind]++
	}
	return out
}

func TestAIRelayMigration(t *testing.T) {
	need(t)
	ctx := context.Background()
	var some bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_relays)`).Scan(&some))
	if some {
		t.Skip("this database had relays before: the move runs only on a platform that never had any")
	}
	clear := func() {
		_, _ = testApp.DB.Exec(ctx, `UPDATE ai_relay_keys SET deleted_at = now() WHERE deleted_at IS NULL`)
		_, _ = testApp.DB.Exec(ctx, `UPDATE ai_relays SET deleted_at = now() WHERE deleted_at IS NULL`)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM platform_settings`)
	}
	clear()
	t.Cleanup(clear)

	a := settingsApp(t, config.Config{})
	v, err := a.AIPool(ctx, "")
	noErr(t, err)
	if len(v.Relays) != 0 || v.Env != nil {
		t.Fatalf("nothing to move: %+v", v)
	}
	// what an older version saved on the keys page
	noErr(t, a.SaveRawSetting(ctx, "AI_RELAY_PROTOCOL", "openai"))
	noErr(t, a.SaveRawSetting(ctx, "AI_RELAY_BASE_URL", "https://relay.example.com/v1/chat/completions"))
	noErr(t, a.SaveRawSetting(ctx, "AI_RELAY_API_KEY", "sk-old-relay-1234"))
	noErr(t, a.SaveRawSetting(ctx, "ANTHROPIC_API_KEY", "sk-ant-old-5678"))

	// the relay of the environment took customers' chats: the moved one
	// does too (review 5b80f72 B23-7)
	b := settingsApp(t, config.Config{AIRelayChatOK: true})
	v, err = b.AIPool(ctx, "")
	noErr(t, err)
	if len(v.Relays) != 2 {
		t.Fatalf("moved: %+v", v.Relays)
	}
	r1, r3 := v.Relays[0], v.Relays[1]
	if r1.Name != "中转站 1" || r1.Kind != "relay" || r1.Tier != 1 || r1.Protocol != "openai" || r1.URL != "https://relay.example.com/v1/chat/completions" ||
		r1.ModelsMode != "all" || r1.PriceRatio != 1 || len(r1.Keys) != 1 || r1.Keys[0].Hint != "1234" || r1.Keys[0].Status != "ok" || !r1.ChatOK {
		t.Fatalf("the relay: %+v", r1)
	}
	if r3.Name != "Anthropic 官方" || r3.Kind != "anthropic" || r3.Tier != 3 || r3.URL != "https://api.anthropic.com/v1/messages" ||
		len(r3.Keys) != 1 || r3.Keys[0].Hint != "5678" {
		t.Fatalf("Anthropic: %+v", r3)
	}
	s, err := b.AdminSettings(ctx)
	noErr(t, err)
	if s.Active.AI.Source != "pool" || s.Active.AI.Relays != 2 || s.Active.AI.Lines != 2 {
		t.Fatalf("the service is the pool: %+v", s.Active.AI)
	}
	// once only: another start, or the same move again, adds nothing
	c := settingsApp(t, config.Config{})
	noErr(t, c.MigrateRelaySettings(ctx))
	v, err = c.AIPool(ctx, "")
	noErr(t, err)
	if len(v.Relays) != 2 {
		t.Fatalf("moved twice: %+v", v.Relays)
	}
	ev, err := c.AIRelayEvents(ctx, app.AIRelayEventFilter{Kind: "admin"})
	noErr(t, err)
	moved := 0
	for _, e := range ev.Items {
		if e.Detail == "moved from the keys page" {
			moved++
		}
	}
	if moved != 2 {
		t.Fatalf("the record says %d were moved", moved)
	}
	// taken out, they stay out: the move never runs again
	for _, r := range v.Relays {
		_, err = c.AdminDeleteRelay(ctx, adminActor(t), r.ID)
		noErr(t, err)
	}
	d := settingsApp(t, config.Config{})
	v, err = d.AIPool(ctx, "")
	noErr(t, err)
	if len(v.Relays) != 0 {
		t.Fatalf("moved again after being taken out: %+v", v.Relays)
	}
}

func TestAIRelayPoolAdmin(t *testing.T) {
	env := newPoolRelay(t)
	a, actor := poolStart(t, config.Config{AIRelayBaseURL: env.srv.URL, AIRelayAPIKey: "env-key-0007"})
	ctx := context.Background()

	// no relay yet: the environment's relay answers
	v, err := a.AIPool(ctx, "")
	noErr(t, err)
	if v.Env == nil || v.Env.Source != "relay" || len(v.Relays) != 0 {
		t.Fatalf("the environment's line: %+v", v)
	}
	res, err := a.TryModelService(ctx, actor, "claude-sonnet-5-5")
	noErr(t, err)
	if !res.OK || env.asked() != 1 || res.Source != "relay" {
		t.Fatalf("asked the environment's relay: %+v", res)
	}

	bad := []app.AIRelayInput{
		{Name: "", BaseURL: "https://x.example.com", Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", Kind: "other", BaseURL: "https://x.example.com", Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", Protocol: "grpc", BaseURL: "https://x.example.com", Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "ftp://x.example.com", Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "https://x.example.com", Tier: 4, Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "https://x.example.com", Weight: 101, Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "https://x.example.com", ModelsMode: "list", Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "https://x.example.com", Models: []string{"bad model"}, ModelsMode: "list", Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "https://x.example.com", PriceRatio: 200, Keys: []app.AIRelayKeyInput{{Key: "k1"}}},
		{Name: "X", BaseURL: "https://x.example.com"},
		{Name: "X", BaseURL: "https://x.example.com", Keys: []app.AIRelayKeyInput{{Key: "two words"}}},
		{Name: "X", BaseURL: "https://x.example.com", Keys: []app.AIRelayKeyInput{{Key: "k1", RPM: ptr(-1)}}},
	}
	for i, in := range bad {
		_, err = a.AdminCreateRelay(ctx, actor, in)
		if err == nil {
			t.Fatalf("bad relay %d was taken", i)
		}
		wantCode(t, err, "VALIDATION")
	}

	ra, rb := newPoolRelay(t), newPoolRelay(t)
	before := auditCount(t, "ai.relay.")
	v, err = a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: " 主力站 ", BaseURL: ra.srv.URL + "/v1/messages", Weight: 80,
		Keys: []app.AIRelayKeyInput{{Key: "key-main-0001", Note: "一号"}, {Key: "key-main-0002", RPM: ptr(30)}}})
	noErr(t, err)
	v, err = a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: "备用站", BaseURL: rb.srv.URL, Tier: 2, ModelsMode: "list",
		Models: []string{"claude-haiku-5-5", " claude-haiku-5-5 "}, ModelMap: map[string]string{"claude-haiku-5-5": "haiku-relay"},
		PriceRatio: 0.85, ChatOK: true, Keys: []app.AIRelayKeyInput{{Key: "key-back-0003"}}})
	noErr(t, err)
	if len(v.Relays) != 2 || v.Env != nil || v.Summary.Lines != 3 || v.Summary.OK != 3 {
		t.Fatalf("two relays, three lines: %+v", v)
	}
	main, back := relayNamed(t, v, "主力站"), relayNamed(t, v, "备用站")
	if main.Tier != 1 || main.Weight != 80 || main.Protocol != "anthropic" || main.URL != ra.srv.URL+"/v1/messages" || !main.Plain ||
		len(main.Keys) != 2 || main.Keys[0].Hint != "0001" || main.Keys[0].Note != "一号" || main.Keys[1].RPM == nil || *main.Keys[1].RPM != 30 {
		t.Fatalf("the main relay: %+v", main)
	}
	if back.Tier != 2 || back.ModelsMode != "list" || len(back.Models) != 1 || back.ModelMap["claude-haiku-5-5"] != "haiku-relay" ||
		back.PriceRatio != 0.85 || back.UpdatedBy == "" || !back.ChatOK || main.ChatOK {
		t.Fatalf("the standby: %+v", back)
	}
	if n := auditCount(t, "ai.relay."); n != before+2 {
		t.Fatalf("audit: %d", n-before)
	}
	var sealed []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT secret FROM ai_relay_keys WHERE id = $1`, main.Keys[0].ID).Scan(&sealed))
	if strings.Contains(string(sealed), "key-main-0001") {
		t.Fatal("a relay's key is stored in the clear")
	}
	s, err := a.AdminSettings(ctx)
	noErr(t, err)
	if s.Active.AI.Source != "pool" || s.Active.AI.Relays != 2 || s.Active.AI.Lines != 3 {
		t.Fatalf("the service is the pool now: %+v", s.Active.AI)
	}

	// with relays, the environment's relay is no longer asked
	res, err = a.TryModelService(ctx, actor, "claude-sonnet-5-5")
	noErr(t, err)
	if !res.OK || res.RelayName != "主力站" || env.asked() != 1 || ra.asked() != 1 || rb.asked() != 0 {
		t.Fatalf("asked the pool: %+v env=%d main=%d", res, env.asked(), ra.asked())
	}
	// the standby lists only haiku, under its own name
	res, err = a.TryModelService(ctx, actor, "claude-haiku-5-5")
	noErr(t, err)
	if !res.OK || rb.asked() != 0 {
		t.Fatalf("haiku goes to the main relay first (tier 1): %+v", res)
	}
	ra.set("key-main-0001", "rate")
	ra.set("key-main-0002", "rate")
	res, err = a.TryModelService(ctx, actor, "claude-haiku-5-5")
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" || rb.asked() != 1 || rb.req(rb.count()).Body["model"] != "haiku-relay" {
		t.Fatalf("the standby, under its name for the model: %+v %v", res, rb.req(rb.count()).Body["model"])
	}
	// sonnet has no line now: both main keys rest, the standby lacks it
	_, err = a.TryModelService(ctx, actor, "claude-sonnet-5-5")
	noErr(t, err)

	// changes
	_, err = a.AdminUpdateRelay(ctx, actor, 999999999, app.AIRelayInput{Name: "X", BaseURL: "https://x.example.com"})
	wantCode(t, err, "NOT_FOUND")
	v, err = a.AdminUpdateRelay(ctx, actor, back.ID, app.AIRelayInput{Name: "备用站二", BaseURL: rb.srv.URL, Tier: 2, Weight: 40,
		ModelsMode: "all", PriceRatio: 0.9})
	noErr(t, err)
	if b := relayNamed(t, v, "备用站二"); b.Weight != 40 || b.ModelsMode != "all" || b.PriceRatio != 0.9 || len(b.Keys) != 1 {
		t.Fatalf("changed: %+v", b)
	}
	_, err = a.AdminAddRelayKeys(ctx, actor, back.ID, nil)
	wantCode(t, err, "VALIDATION")
	v, err = a.AdminAddRelayKeys(ctx, actor, back.ID, []app.AIRelayKeyInput{{Key: "key-back-0004"}, {Key: "key-back-0005"}})
	noErr(t, err)
	b := relayNamed(t, v, "备用站二")
	if len(b.Keys) != 3 || b.Keys[2].Hint != "0005" {
		t.Fatalf("keys added: %+v", b.Keys)
	}
	v, err = a.AdminUpdateRelayKey(ctx, actor, b.Keys[1].ID, app.AIRelayKeyInput{Note: "限速", TPM: ptr(90000), Enabled: ptr(false)})
	noErr(t, err)
	if k := keyOf(t, v, b.Keys[1].ID); k.Status != "off" || k.Enabled || k.TPM == nil || *k.TPM != 90000 || k.Note != "限速" || k.Hint != "0004" {
		t.Fatalf("a key turned off: %+v", k)
	}
	v, err = a.AdminUpdateRelayKey(ctx, actor, b.Keys[1].ID, app.AIRelayKeyInput{Key: "key-back-0006"})
	noErr(t, err)
	if k := keyOf(t, v, b.Keys[1].ID); k.Status != "ok" || k.Hint != "0006" || k.TPM != nil {
		t.Fatalf("a new key in its place: %+v", k)
	}
	_, err = a.AdminUpdateRelayKey(ctx, actor, 999999999, app.AIRelayKeyInput{})
	wantCode(t, err, "NOT_FOUND")
	v, err = a.AdminDeleteRelayKey(ctx, actor, b.Keys[2].ID)
	noErr(t, err)
	if b := relayNamed(t, v, "备用站二"); len(b.Keys) != 2 {
		t.Fatalf("a key taken out: %+v", b.Keys)
	}
	v, err = a.AdminUpdateRelay(ctx, actor, back.ID, app.AIRelayInput{Name: "备用站二", BaseURL: rb.srv.URL, Tier: 2, Enabled: ptr(false)})
	noErr(t, err)
	if b := relayNamed(t, v, "备用站二"); b.Enabled || b.Keys[0].Status != "relay_off" {
		t.Fatalf("a relay turned off: %+v", b)
	}

	// the record of the changes, with who made them
	ev, err := a.AIRelayEvents(ctx, app.AIRelayEventFilter{RelayID: back.ID})
	noErr(t, err)
	if ev.Total < 6 || ev.Items[0].Kind != "admin" || ev.Items[0].ActorName == "" || ev.Items[0].RelayName != "备用站二" {
		t.Fatalf("the record: %+v", ev)
	}
	if _, err := testApp.DB.Exec(ctx, `UPDATE ai_relay_events SET detail = 'x' WHERE id = $1`, ev.Items[0].ID); err == nil {
		t.Fatal("the record can be changed")
	}

	// taking every relay out brings the environment's relay back
	for _, r := range v.Relays {
		v, err = a.AdminDeleteRelay(ctx, actor, r.ID)
		noErr(t, err)
	}
	_, err = a.AdminDeleteRelay(ctx, actor, main.ID)
	wantCode(t, err, "NOT_FOUND")
	if len(v.Relays) != 0 || v.Env == nil {
		t.Fatalf("all taken out: %+v", v)
	}
	res, err = a.TryModelService(ctx, actor, "claude-sonnet-5-5")
	noErr(t, err)
	if !res.OK || env.asked() != 2 {
		t.Fatalf("the environment's relay again: %+v", res)
	}
	// the calls keep the relay's name
	calls := lineCalls(t, `relay_id = $1`, main.ID)
	if len(calls) == 0 || calls[0].Relay != "主力站" || calls[0].Hint == "" {
		t.Fatalf("the calls of a relay taken out: %+v", calls)
	}
}

func TestAIRelayPoolFailover(t *testing.T) {
	a, actor := poolStart(t, config.Config{})
	ctx := context.Background()
	const model = "claude-sonnet-5-5"
	ra, rb := newPoolRelay(t, model, "claude-haiku-5-5"), newPoolRelay(t, model)
	hook := newHook(t)
	// both take customers' chats: a model a private use asks for counts only
	// those lines (review 5b80f72 B23-8), and the problems below are the keys'
	_, err := a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: "主力站", BaseURL: ra.srv.URL, Tier: 1, ChatOK: true,
		Keys: []app.AIRelayKeyInput{{Key: "key-main-0001"}}})
	noErr(t, err)
	v, err := a.AdminCreateRelay(ctx, actor, app.AIRelayInput{Name: "备用站", BaseURL: rb.srv.URL, Tier: 2, PriceRatio: 0.5, ChatOK: true,
		Keys: []app.AIRelayKeyInput{{Key: "key-back-0002"}}})
	noErr(t, err)
	mainRelay, backRelay := relayNamed(t, v, "主力站"), relayNamed(t, v, "备用站")
	mainKey, backKey := mainRelay.Keys[0].ID, backRelay.Keys[0].ID
	_, err = a.AdminSaveRoute(ctx, actor, app.AIRouteInput{Strategy: "fast"})
	wantCode(t, err, "VALIDATION")
	route, err := a.AdminSaveRoute(ctx, actor, app.AIRouteInput{Strategy: "smart", Sticky: true, MaxSwitch: 3, RateCool: 30,
		ErrorCool: 60, Reserve: 20, BusyAt: 80, MerchantShare: 30, CheckMinutes: 10, Mismatch: 20, Webhook: hook.srv.URL + "/hook-abcd"})
	noErr(t, err)
	if !route.WebhookSet || route.Webhook == hook.srv.URL+"/hook-abcd" || len(route.Features) == 0 {
		t.Fatalf("the rules page: %+v", route)
	}
	places := map[string]string{}
	for _, f := range route.Features {
		places[f.Feature] = f.Priority
	}
	if places["chat_assistant"] != "realtime" || places["chat_assistant:summary"] != "normal" || places["menu_image_read"] != "normal" ||
		places["translate_menu"] != "background" || places["assistant_debug"] != "background" {
		t.Fatalf("each use's place: %v", places)
	}
	// a second process on the same pool, started now
	b := relayApp(t, config.Config{})

	// the relay's test: each key, its models, PDF files and batches
	tr, err := a.AdminTestRelay(ctx, actor, mainRelay.ID, "")
	noErr(t, err)
	if len(tr.Keys) != 1 || !tr.Keys[0].OK || tr.Keys[0].KeyHint != "0001" || len(tr.Models) != 2 || tr.Models[0] != "claude-haiku-5-5" ||
		tr.CanPDF == nil || !*tr.CanPDF || tr.CanBatch == nil || !*tr.CanBatch {
		t.Fatalf("the test: %+v", tr)
	}
	if r := relayNamed(t, tr.Pool, "主力站"); r.TestedAt == nil || r.TestOK == nil || !*r.TestOK || len(r.FetchedModels) != 2 ||
		r.CanPDF == nil || !*r.CanPDF {
		t.Fatalf("what the test found is kept: %+v", r)
	}
	// the limits the relay told are learned
	var learned *int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT learned_rpm FROM ai_relay_keys WHERE id = $1`, mainKey).Scan(&learned))
	if learned == nil || *learned != 50 {
		t.Fatalf("learned %v", learned)
	}
	ok := lastCall(t, mainKey)
	if len(ok) != 1 || ok[0].Feature != "relay_test" || ok[0].Route != "pinned" || ok[0].Relay != "主力站" || ok[0].Ratio == nil || *ok[0].Ratio != 1 {
		t.Fatalf("a pinned call: %+v", ok)
	}

	// rate limited: the call moves on to the standby at once
	res, err := a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "主力站" {
		t.Fatalf("the main line: %+v", res)
	}
	fullCost := *lastCall(t, mainKey)[0].Cost
	ra.set("key-main-0001", "rate")
	res, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" || res.KeyHint != "0002" {
		t.Fatalf("moved on: %+v", res)
	}
	call := lastCall(t, mainKey, backKey)
	if len(call) != 2 || call[0].Relay != "主力站" || call[0].Status != "failed" || call[0].ErrorCode != "rate" || call[0].HTTP != 429 ||
		!call[0].Switched || call[0].Attempt != 1 || call[0].Route != "weighted" ||
		call[1].Relay != "备用站" || call[1].Status != "ok" || call[1].Switched || call[1].Attempt != 2 || call[1].Group != call[0].Group {
		t.Fatalf("one call, two lines: %+v", call)
	}
	if call[1].Ratio == nil || *call[1].Ratio != 0.5 || call[1].Cost == nil || fmt.Sprintf("%.9f", *call[1].Cost) != fmt.Sprintf("%.9f", fullCost/2) {
		t.Fatalf("the standby costs half the list price: %v of %v", call[1].Cost, fullCost)
	}
	v, err = a.AIPool(ctx, "")
	noErr(t, err)
	if k := keyOf(t, v, mainKey); k.Status != "cooling" || k.CoolLeft < 50 || k.CoolLeft > 60 || k.CoolUntil == nil {
		t.Fatalf("the main line rests for the relay's Retry-After: %+v", k)
	}
	if v.Summary.Cooling != 1 || v.Summary.OK != 1 || v.Summary.Switched < 1 {
		t.Fatalf("summary: %+v", v.Summary)
	}
	if k := eventKinds(t, a, mainKey); k["cool"] != 1 || k["limit_learned"] != 1 {
		t.Fatalf("the record: %v", k)
	}
	// while it rests the main line is not asked
	asked := ra.asked()
	res, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" || ra.asked() != asked || len(lastCall(t, mainKey, backKey)) != 1 {
		t.Fatalf("straight to the standby: %+v", res)
	}

	// the second process learns it at its next sync
	vb, err := b.AIPool(ctx, "")
	noErr(t, err)
	if k := keyOf(t, vb, mainKey); k.Status != "ok" {
		t.Fatalf("before the sync: %+v", k)
	}
	noErr(t, b.SyncRelayPool(ctx))
	vb, err = b.AIPool(ctx, "")
	noErr(t, err)
	if k := keyOf(t, vb, mainKey); k.Status != "cooling" || k.MinuteReq < 2 {
		t.Fatalf("after the sync: %+v", k)
	}
	res, err = b.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" || ra.asked() != asked {
		t.Fatalf("the other process goes to the standby: %+v", res)
	}

	// the usage page: by line, the call's trail, the CSV
	u, err := a.AIUsage(ctx, app.AIUsageFilter{KeyID: mainKey})
	noErr(t, err)
	if len(u.Lines) != 1 || u.Lines[0].RelayName != "主力站" || u.Lines[0].KeyHint != "0001" || u.Lines[0].Rate != 1 || u.Lines[0].Switched != 1 ||
		u.Lines[0].Calls != 4 || u.Service.Source != "pool" {
		t.Fatalf("the main line's usage: %+v", u.Lines)
	}
	u, err = a.AIUsage(ctx, app.AIUsageFilter{RelayID: backRelay.ID})
	noErr(t, err)
	if len(u.Lines) != 1 || u.Lines[0].RelayName != "备用站" || u.Lines[0].Calls != 3 {
		t.Fatalf("the standby's usage: %+v", u.Lines)
	}
	d, err := a.AICallDetail(ctx, call[1].ID, "zh")
	noErr(t, err)
	if len(d.Trail) != 2 || d.Trail[0].RelayName != "主力站" || !d.Trail[0].Switched || d.Trail[1].ID != call[1].ID || d.Call.Switches != 1 ||
		d.Call.Route != "weighted" || d.Call.KeyHint != "0002" {
		t.Fatalf("the trail: %+v", d)
	}
	list, err := a.AICalls(ctx, app.AIUsageFilter{Group: call[0].Group})
	noErr(t, err)
	if list.Total != 2 {
		t.Fatalf("by call: %+v", list)
	}
	csv, err := a.AICallsCSV(ctx, app.AIUsageFilter{Group: call[0].Group})
	noErr(t, err)
	if !strings.Contains(string(csv), "中转站,密钥后四位,挑选原因,调用编号,倍率") ||
		!strings.Contains(string(csv), "备用站,0002,weighted,"+call[0].Group+",0.5") {
		t.Fatalf("the CSV:\n%s", csv)
	}

	// a wrong key is turned off, the call goes on, the webhook is told once
	noErr(t, func() error { _, err := a.AdminEnableRelayKey(ctx, actor, mainKey); return err }())
	ra.set("key-main-0001", "auth")
	res, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" {
		t.Fatalf("past a wrong key: %+v", res)
	}
	v, err = a.AIPool(ctx, "")
	noErr(t, err)
	if k := keyOf(t, v, mainKey); k.Status != "auth" || k.State != "auth" || !k.Enabled || !strings.Contains(k.StateReason, "401") {
		t.Fatalf("turned off: %+v", k)
	}
	found := false
	for _, al := range v.Alerts {
		if al.Kind == "disabled" && al.KeyID == mainKey && al.Hint == "0001" && al.State == "auth" {
			found = true
		}
	}
	if !found {
		t.Fatalf("alerts: %+v", v.Alerts)
	}
	if n, err := a.AIPoolProblems(ctx); err != nil || n != 1 {
		t.Fatalf("problems: %d %v", n, err)
	}
	body := hook.wait(t, 1)
	if !strings.Contains(body, "主力站") || !strings.Contains(body, "0001") || strings.Contains(body, "key-main") ||
		!strings.Contains(body, `"kind":"key_off"`) {
		t.Fatalf("the webhook: %s", body)
	}
	// turned off again within 6 hours: no second alert
	noErr(t, func() error { _, err := a.AdminEnableRelayKey(ctx, actor, mainKey); return err }())
	_, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	time.Sleep(300 * time.Millisecond)
	if n := hook.count(); n != 1 {
		t.Fatalf("alerted %d times", n)
	}
	// the second process does not send the wrong key either, after its sync
	noErr(t, b.SyncRelayPool(ctx))
	asked = ra.asked()
	if _, err := b.TryModelService(ctx, actor, model); err != nil || ra.asked() != asked {
		t.Fatalf("the other process asked a key turned off: %v", err)
	}
	ra.set("key-main-0001", "ok")
	v, err = a.AdminEnableRelayKey(ctx, actor, mainKey)
	noErr(t, err)
	if k := keyOf(t, v, mainKey); k.Status != "ok" || k.State != "ok" {
		t.Fatalf("back on: %+v", k)
	}
	if n, err := a.AIPoolProblems(ctx); err != nil || n != 0 {
		t.Fatalf("problems after: %d %v", n, err)
	}
	if k := eventKinds(t, a, mainKey); k["disabled"] != 2 || k["recovered"] < 2 {
		t.Fatalf("the record: %v", k)
	}

	// out of quota: turned off, tried again by the worker when its time comes
	ra.set("key-main-0001", "quota")
	res, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" {
		t.Fatalf("past a key out of quota: %+v", res)
	}
	var next *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT next_check_at FROM ai_relay_keys WHERE id = $1 AND state = 'quota'`, mainKey).Scan(&next))
	if next == nil || time.Until(*next) < 9*time.Minute {
		t.Fatalf("the next try: %v", next)
	}
	n, err := a.RelayCheck(ctx)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("tried %d before its time", n)
	}
	ra.set("key-main-0001", "ok")
	_, err = testApp.DB.Exec(ctx, `UPDATE ai_relay_keys SET next_check_at = now() - interval '1 minute' WHERE id = $1`, mainKey)
	noErr(t, err)
	n, err = a.RelayCheck(ctx)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("tried %d", n)
	}
	var state string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT state FROM ai_relay_keys WHERE id = $1`, mainKey).Scan(&state))
	if state != "ok" {
		t.Fatalf("the worker's try brought it back: %s", state)
	}
	if c := lastCall(t, mainKey); len(c) != 1 || c[0].Feature != "relay_check" || c[0].ActorKind != "system" || c[0].Route != "pinned" {
		t.Fatalf("the worker's try: %+v", c)
	}
	res, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "主力站" {
		t.Fatalf("the main line again: %+v", res)
	}

	// a model the relay does not have: left out there for an hour
	ra.set("key-main-0001", "nomodel")
	res, err = a.TryModelService(ctx, actor, model)
	noErr(t, err)
	if !res.OK || res.RelayName != "备用站" {
		t.Fatalf("past a missing model: %+v", res)
	}
	m, err := a.AIModelUnion(ctx)
	noErr(t, err)
	for _, it := range m.Items {
		if it.Model == model && (it.Lines != 1 || len(it.Relays) != 1 || it.Relays[0] != backRelay.ID) {
			t.Fatalf("the model's lines: %+v", it)
		}
	}
	asked = ra.asked()
	res, err = a.TryModelService(ctx, actor, "claude-haiku-5-5")
	noErr(t, err)
	if !res.OK || ra.asked() != asked+1 {
		t.Fatalf("its other models still go there: %+v", res)
	}

	// one key's last hour
	kd, err := a.AIKeyDetail(ctx, mainKey, "Asia/Manila")
	noErr(t, err)
	total := int64(0)
	for _, mm := range kd.Minutes {
		total += mm.Requests
	}
	if len(kd.Minutes) != 60 || total < 8 || kd.Relay != "主力站" || len(kd.Events) == 0 {
		t.Fatalf("the key's hour: %d minutes, %d requests, %+v", len(kd.Minutes), total, kd.Events)
	}
	_, err = a.AIKeyDetail(ctx, 999999999, "")
	wantCode(t, err, "NOT_FOUND")
}

// hook is an alert webhook in a test.
type hookServer struct {
	mu     sync.Mutex
	bodies []string
	srv    *httptest.Server
}

func newHook(t *testing.T) *hookServer {
	h := &hookServer{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.bodies = append(h.bodies, string(b))
		h.mu.Unlock()
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hookServer) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.bodies)
}

func (h *hookServer) wait(t *testing.T, n int) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h.mu.Lock()
		if len(h.bodies) >= n {
			b := h.bodies[n-1]
			h.mu.Unlock()
			return b
		}
		h.mu.Unlock()
	}
	t.Fatalf("the webhook was called %d times", h.count())
	return ""
}
