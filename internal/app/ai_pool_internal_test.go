package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The relay pool's choices, without a database (docs/AI_RELAY_POOL_DESIGN.md
// §11.6): which line a request goes to, what an error does to the line,
// and the moves to the next line.

func testLines(t *testing.T, specs ...lineSpec) *modelGateway {
	t.Helper()
	for i := range specs {
		s := &specs[i]
		if s.Kind == "" {
			s.Kind = "relay"
		}
		if s.BaseURL == "" {
			s.BaseURL = "https://relay.example.com"
		}
		if s.Weight == 0 {
			s.Weight = 100
		}
		if s.Tier == 0 {
			s.Tier = 1
		}
		s.ModelsAll, s.RelayOn, s.KeyOn, s.Ratio = s.ModelsAll || len(s.Models) == 0, true, true, 1
	}
	g, err := newPool(specs, true, routeRules{Strategy: "smart", Sticky: true, MaxSwitch: 3, RateCool: 30, ErrorCool: 60,
		Reserve: 20, BusyAt: 80, MerchantShare: 30, CheckMinutes: 10, Mismatch: 20}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.rt.rnd = rand.New(rand.NewSource(7))
	return g
}

func TestAIErrorClasses(t *testing.T) {
	for _, c := range []struct {
		status int
		msg    string
		code   string
	}{
		{402, "payment required", "quota"},
		{429, "You exceeded your current quota, please check your plan and billing details", "quota"},
		{429, "Rate limit reached for requests", "rate"},
		{403, "该令牌额度已用尽", "quota"},
		{403, "forbidden", "auth"},
		{401, "invalid x-api-key", "auth"},
		{400, "Your credit balance is too low to access the Anthropic API", "quota"},
		{400, "model claude-x does not exist", "not_found"},
		{503, "No available channel for model claude-opus-5-5 under group default", "server"},
		{503, "模型不存在", "not_found"},
		{404, "not found", "not_found"},
		{529, "Overloaded", "overloaded"},
		{500, "overloaded_error", "overloaded"},
		{400, "output_config: Extra inputs are not permitted", "bad_request"},
	} {
		if got := aiErrorForStatus(c.status, c.msg, ""); got.Code != c.code {
			t.Errorf("%d %q = %s, want %s", c.status, c.msg, got.Code, c.code)
		}
	}
}

func TestStickyLines(t *testing.T) {
	// customers' chats only go to relays marked to take them
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, ChatOK: true}, lineSpec{RelayID: 1, KeyID: 12, ChatOK: true},
		lineSpec{RelayID: 2, KeyID: 21, Weight: 50, ChatOK: true}, lineSpec{RelayID: 3, KeyID: 31, ChatOK: true})
	use := func(branch int64) AIUse { return AIUse{Feature: "chat_assistant", BranchID: branch} }
	first := func(branch int64) int64 {
		l, route, err := g.pick(use(branch), aiRequest{Model: "claude-sonnet-5-5"}, "realtime", 100, false, map[int]bool{}, map[int64]bool{})
		if err != nil || route != "sticky" {
			t.Fatalf("branch %d: %v %s", branch, err, route)
		}
		return l.keyID
	}
	// a store keeps its line
	for i := 0; i < 100; i++ {
		if first(7) != first(7) {
			t.Fatal("a store moved lines")
		}
	}
	before := map[int64]int64{}
	count := map[int64]int{}
	for b := int64(1); b <= 600; b++ {
		before[b] = first(b)
		count[before[b]]++
	}
	// relay 1's two keys share its 100, relay 2 has 50, relay 3 100: a
	// fifth of the stores on each line of relays 1 and 2, two fifths on 3
	if count[21] < 90 || count[21] > 150 || count[11] < 90 || count[11] > 150 || count[31] < 200 || count[31] > 280 {
		t.Fatalf("the stores by line: %v", count)
	}
	// relay 3 is off: only its stores move, the others keep their cache
	g.lines[3].relayOn = false
	for b := int64(1); b <= 600; b++ {
		now := first(b)
		if before[b] != 31 && now != before[b] {
			t.Fatalf("store %d moved from %d to %d", b, before[b], now)
		}
		if now == 31 {
			t.Fatal("a line that is off was picked")
		}
	}
	// a store's line is nearly full: the next one in its order, sticky:2
	g.lines[3].relayOn = true
	b := int64(5)
	l := g.line(first(b))
	l.rpm = 10
	g.rt.mu.Lock()
	k := g.rt.key(l.keyID)
	for i := 0; i < 10; i++ {
		k.marks = append(k.marks, &useMark{at: time.Now()})
	}
	g.rt.mu.Unlock()
	next, route, _ := g.pick(use(b), aiRequest{Model: "claude-sonnet-5-5"}, "realtime", 100, false, map[int]bool{}, map[int64]bool{})
	if next == l || route != "sticky:2" {
		t.Fatalf("the full line: %v %s", next.keyID, route)
	}
}

func TestWeightedLines(t *testing.T) {
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Weight: 60}, lineSpec{RelayID: 2, KeyID: 21, Weight: 40}, lineSpec{RelayID: 2, KeyID: 22, Weight: 40})
	n := map[int64]int{}
	for i := 0; i < 10000; i++ {
		l, route, err := g.pick(AIUse{Feature: "menu_image_read"}, aiRequest{Model: "m"}, "normal", 100, false, map[int]bool{}, map[int64]bool{})
		if err != nil || route != "weighted" {
			t.Fatal(err, route)
		}
		n[l.relayID]++
	}
	// sixty-forty by relay, whatever the number of keys
	if n[1] < 5500 || n[1] > 6500 {
		t.Fatalf("by relay: %v", n)
	}
	// a line half used gets half its share
	g.lines[0].rpm = 100
	g.rt.mu.Lock()
	for i := 0; i < 50; i++ {
		g.rt.key(11).marks = append(g.rt.key(11).marks, &useMark{at: time.Now()})
	}
	g.rt.mu.Unlock()
	n = map[int64]int{}
	for i := 0; i < 10000; i++ {
		l, _, _ := g.pick(AIUse{Feature: "menu_image_read"}, aiRequest{Model: "m"}, "realtime", 100, false, map[int]bool{}, map[int64]bool{})
		n[l.relayID]++
	}
	if n[1] < 3800 || n[1] > 4800 { // 30 against 40
		t.Fatalf("by what is left: %v", n)
	}
	// round robin goes round
	g.rules.Strategy = "round_robin"
	var seen []int64
	for i := 0; i < 6; i++ {
		l, route, _ := g.pick(AIUse{}, aiRequest{Model: "m"}, "realtime", 100, false, map[int]bool{}, map[int64]bool{})
		if route != "round_robin" {
			t.Fatal(route)
		}
		seen = append(seen, l.keyID)
	}
	if fmt.Sprint(seen) != "[11 21 22 11 21 22]" {
		t.Fatalf("round robin: %v", seen)
	}
}

func TestPoolTiersAndLimits(t *testing.T) {
	m := []string{"m"}
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, RPM: 10, Models: m}, lineSpec{RelayID: 2, KeyID: 21, Tier: 2, Models: m},
		lineSpec{RelayID: 3, KeyID: 31, Tier: 3, Kind: "anthropic", Models: m}, lineSpec{RelayID: 4, KeyID: 41, Models: []string{"only-here"}})
	pick := func(prio string, model string) (*relayLine, string) {
		l, route, err := g.pick(AIUse{Feature: "menu_image_read"}, aiRequest{Model: model}, prio, 100, false, map[int]bool{}, map[int64]bool{})
		if err != nil {
			t.Fatal(err)
		}
		return l, route
	}
	if l, _ := pick("normal", "m"); l.keyID != 11 {
		t.Fatalf("the main tier first: %d", l.keyID)
	}
	if l, route := pick("normal", "only-here"); l.keyID != 41 || route != "only" {
		t.Fatalf("the one relay with the model: %d %s", l.keyID, route)
	}
	// 8 of 10 used: a normal call keeps 20 % for customers' messages and
	// goes to the standby tier, a customer's message still fits
	g.rt.mu.Lock()
	for i := 0; i < 8; i++ {
		g.rt.key(11).marks = append(g.rt.key(11).marks, &useMark{at: time.Now()})
	}
	g.rt.mu.Unlock()
	if l, _ := pick("normal", "m"); l.keyID != 21 {
		t.Fatalf("over the share of a normal call: %d", l.keyID)
	}
	if l, _ := pick("realtime", "m"); l.keyID != 11 {
		t.Fatalf("a customer's message: %d", l.keyID)
	}
	// the main and standby lines rest: the last resort
	g.rt.mu.Lock()
	g.rt.key(11).coolUntil, g.rt.key(11).coolStep = time.Now().Add(time.Minute), 1
	g.rt.key(21).coolUntil, g.rt.key(21).coolStep = time.Now().Add(30*time.Second), 1
	g.rt.mu.Unlock()
	if l, _ := pick("realtime", "m"); l.keyID != 31 {
		t.Fatalf("last resort: %d", l.keyID)
	}
	// everything rests: the line whose rest ends first
	g.rt.mu.Lock()
	g.rt.key(31).coolUntil, g.rt.key(31).coolStep = time.Now().Add(2*time.Minute), 1
	g.rt.key(41).state = "auth"
	g.rt.mu.Unlock()
	if l, route := pick("realtime", "m"); l.keyID != 21 || route != "soonest" {
		t.Fatalf("soonest: %d %s", l.keyID, route)
	}
	// the rest is over: one request finds out, the others wait for it
	g.rt.mu.Lock()
	g.rt.key(21).coolUntil = time.Now().Add(-time.Second)
	g.rt.mu.Unlock()
	if l, route := pick("realtime", "m"); l.keyID != 21 || route != "probe" {
		t.Fatalf("probe: %d %s", l.keyID, route)
	}
	if l, route := pick("realtime", "m"); l.keyID == 21 && route == "probe" {
		t.Fatal("two probes at once")
	}
	// PDF only through the Anthropic format
	if _, _, err := g.pick(AIUse{}, aiRequest{Model: "only-here"}, "normal", 1, true, map[int]bool{}, map[int64]bool{}); asAIError(err).Code != "no_line" {
		t.Fatalf("PDF: %v", err)
	}
}

func TestPoolBusy(t *testing.T) {
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, TPM: 1000}, lineSpec{RelayID: 2, KeyID: 21, TPM: 1000})
	aiBusyWait = 50 * time.Millisecond
	t.Cleanup(func() { aiBusyWait = 30 * time.Second })
	g.rt.mu.Lock()
	g.rt.key(11).marks = append(g.rt.key(11).marks, &useMark{at: time.Now(), tok: 900, merchant: 5})
	g.rt.key(21).marks = append(g.rt.key(21).marks, &useMark{at: time.Now(), tok: 800, merchant: 6})
	g.rt.mu.Unlock()
	ctx := context.Background()
	// 85 % used: background work waits for the job queue
	if err := g.gate(ctx, AIUse{Feature: "translate_menu"}, "background"); asAIError(err).Code != "busy" {
		t.Fatalf("background: %v", err)
	}
	if err := g.gate(ctx, AIUse{Feature: "chat_assistant"}, "realtime"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := g.gate(ctx, AIUse{Feature: "menu_image_read", MerchantID: 6}, "normal"); err != nil || time.Since(start) < 40*time.Millisecond {
		t.Fatalf("a normal call waits a while and goes: %v %v", err, time.Since(start))
	}
	// merchant 5 took 45 % of the pool: it waits twice as long
	start = time.Now()
	_ = g.gate(ctx, AIUse{Feature: "menu_image_read", MerchantID: 5}, "normal")
	if time.Since(start) < 90*time.Millisecond {
		t.Fatalf("the merchant over its share: %v", time.Since(start))
	}
	if aiPriority(AIUse{Feature: "chat_assistant", Step: "summary"}) != "normal" || aiPriority(AIUse{Feature: "translate_ui"}) != "background" ||
		aiPriority(AIUse{Feature: "support_assistant", Step: "reply"}) != "realtime" {
		t.Fatal("priorities")
	}
}

// fakeService answers each request by the key it came with.
type fakeService struct {
	mu   sync.Mutex
	srv  *httptest.Server
	hits map[string]int
	// answer for a key: status and body; 0 is a good answer
	answer func(key string, n int, w http.ResponseWriter) bool
}

func newFakeService(t *testing.T, answer func(key string, n int, w http.ResponseWriter) bool) *fakeService {
	f := &fakeService{hits: map[string]int{}, answer: answer}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Api-Key")
		if key == "" { // the OpenAI format
			key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		f.mu.Lock()
		f.hits[key]++
		n := f.hits[key]
		f.mu.Unlock()
		if f.answer != nil && f.answer(key, n, w) {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("anthropic-ratelimit-requests-limit", "4000")
		ev := func(name string, v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		}
		ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_" + key, "type": "message",
			"role": "assistant", "model": "claude-sonnet-5-5", "content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "OK " + key}})
		ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]any{"output_tokens": 2}})
		ev("message_stop", map[string]any{"type": "message_stop"})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeService) hit(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[key]
}

func fail(w http.ResponseWriter, status int, msg string, header ...string) bool {
	for i := 0; i+1 < len(header); i += 2 {
		w.Header().Set(header[i], header[i+1])
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": "error", "message": msg}})
	_, _ = w.Write(b)
	return true
}

func TestPoolMovesOn(t *testing.T) {
	aiRetryWait = time.Millisecond
	t.Cleanup(func() { aiRetryWait = 0 })
	svcA := newFakeService(t, func(key string, n int, w http.ResponseWriter) bool {
		switch key {
		case "key-a1":
			return fail(w, 429, "rate limited", "retry-after", "20")
		case "key-a2":
			return fail(w, 401, "invalid key")
		}
		return false
	})
	svcB := newFakeService(t, func(key string, n int, w http.ResponseWriter) bool {
		if key == "key-b1" && n <= 3 {
			return fail(w, 500, "upstream error")
		}
		return false
	})
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "key-a1", BaseURL: svcA.srv.URL, RelayName: "A", Hint: "a1"},
		lineSpec{RelayID: 1, KeyID: 12, Key: "key-a2", BaseURL: svcA.srv.URL, RelayName: "A", Hint: "a2"},
		lineSpec{RelayID: 2, KeyID: 21, Key: "key-b1", BaseURL: svcB.srv.URL, RelayName: "B", Tier: 2, Hint: "b1"})
	var recs []*aiCallRecord
	var events []lineEvent
	var mu sync.Mutex
	g.rec = func(_ context.Context, r *aiCallRecord) int64 {
		mu.Lock()
		defer mu.Unlock()
		recs = append(recs, r)
		return int64(len(recs))
	}
	g.event = func(_ context.Context, e lineEvent) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, e)
	}
	ctx := withAIUse(context.Background(), AIUse{Feature: "menu_image_read"})
	call := func() (*aiResult, error) {
		return g.Call(ctx, aiRequest{Model: "claude-sonnet-5-5", MaxTokens: 100, Parts: []aiPart{{Text: "hi"}}})
	}
	// A's first key is rate limited, the second refused: both left at
	// once, B's server fails, the next try on B goes through
	_, err := call()
	if err == nil {
		t.Fatal("every line failed once: B's 500 is the last error")
	}
	if len(recs) != 3 || !recs[0].Switched || !recs[1].Switched || recs[2].Switched || recs[0].Group != recs[2].Group || recs[0].Group == "" {
		t.Fatalf("records: %+v", recs)
	}
	ks := map[int64]*keyRun{}
	for _, id := range []int64{11, 12, 21} {
		ks[id] = g.rt.key(id)
	}
	if ph := ks[11].phase(time.Now()); ph != "cooling" || ks[11].coolUntil.Sub(time.Now()) < 15*time.Second {
		t.Fatalf("A1 rests as long as the relay said: %s %v", ph, ks[11].coolUntil)
	}
	if ks[12].state != "auth" {
		t.Fatalf("A2 is turned off: %+v", ks[12])
	}
	kinds := map[int64]string{}
	for _, e := range events {
		if e.CallID < 1 || e.CallID > 2 || recs[e.CallID-1].KeyID != e.KeyID {
			t.Fatalf("an event without its request: %+v", e)
		}
		kinds[e.KeyID] = e.Kind
	}
	if len(events) != 2 || kinds[11] != "cool" || kinds[12] != "disabled" {
		t.Fatalf("events: %+v", events)
	}
	// A's first key runs out of quota too: only B is left, and it is
	// tried the old way, sent again after a wait
	g.rt.key(11).state = "quota"
	res, err := g.Call(ctx, aiRequest{Model: "claude-sonnet-5-5", Retries: 2, Parts: []aiPart{{Text: "hi"}}})
	if err != nil || res.KeyID != 21 || res.RelayName != "B" || !strings.Contains(res.Text, "key-b1") {
		t.Fatalf("B: %v %+v", err, res)
	}
	if svcB.hit("key-b1") != 4 || recs[len(recs)-1].Route != "only" || g.rt.key(21).phase(time.Now()) != "ok" {
		t.Fatalf("B's requests: %d, route %s", svcB.hit("key-b1"), recs[len(recs)-1].Route)
	}
	// the relay said its limit
	if ks[21].learnedRPM != 4000 {
		t.Fatalf("learned: %d", ks[21].learnedRPM)
	}
	// a pinned request goes to its key, even one turned off; an answer
	// turns it back on
	before := svcA.hit("key-a2")
	_, err = g.Call(ctx, aiRequest{Model: "claude-sonnet-5-5", Line: 12, Parts: []aiPart{{Text: "hi"}}})
	if asAIError(err).Code != "auth" || svcA.hit("key-a2") != before+1 {
		t.Fatalf("pinned: %v", err)
	}
}

func TestPoolModelOffAndOverload(t *testing.T) {
	svc := newFakeService(t, func(key string, n int, w http.ResponseWriter) bool {
		switch key {
		case "a1":
			return fail(w, 404, "model not found")
		case "b1":
			return fail(w, 529, "Overloaded")
		}
		return false
	})
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "a1", BaseURL: svc.srv.URL}, lineSpec{RelayID: 2, KeyID: 21, Key: "b1", BaseURL: svc.srv.URL},
		lineSpec{RelayID: 2, KeyID: 22, Key: "b2", BaseURL: svc.srv.URL}, lineSpec{RelayID: 3, KeyID: 31, Key: "c1", BaseURL: svc.srv.URL})
	g.rules.Strategy = "fastest"
	for i, id := range []int64{11, 21, 22, 31} {
		g.rt.key(id).latency = float64(i + 1)
	}
	ctx := context.Background()
	res, err := g.Call(ctx, aiRequest{Model: "m", Parts: []aiPart{{Text: "hi"}}})
	// a1: 404, the model is off on relay 1; b1: 529, relay 2 is passed over
	// (b2 too); c1 answers
	if err != nil || res.KeyID != 31 || svc.hit("b2") != 0 {
		t.Fatalf("%v %+v b2=%d", err, res, svc.hit("b2"))
	}
	if until, ok := g.rt.off[offKey(1, "m")]; !ok || until.Before(time.Now().Add(50*time.Minute)) {
		t.Fatal("the model is off on relay 1 for an hour")
	}
	if g.rt.key(21).phase(time.Now()) != "ok" {
		t.Fatal("an overloaded answer does not rest the key")
	}
	// another model still goes to relay 1
	if l, _, _ := g.pick(AIUse{}, aiRequest{Model: "other"}, "normal", 1, false, map[int]bool{}, map[int64]bool{}); l.relayID != 1 {
		t.Fatalf("other model: relay %d", l.relayID)
	}
}

func TestPoolFailingLineRests(t *testing.T) {
	svc := newFakeService(t, func(key string, n int, w http.ResponseWriter) bool {
		if key == "bad" {
			return fail(w, 502, "bad gateway")
		}
		return false
	})
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "bad", BaseURL: svc.srv.URL, Weight: 100},
		lineSpec{RelayID: 2, KeyID: 21, Key: "good", BaseURL: svc.srv.URL, Weight: 1})
	g.rules.Strategy = "weighted"
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		if _, err := g.Call(ctx, aiRequest{Model: "m", Parts: []aiPart{{Text: "hi"}}}); err != nil {
			t.Fatal(err)
		}
	}
	// three failures in a row rest the line: after them every call goes
	// to the good line at once
	if svc.hit("bad") != 3 || g.rt.key(11).phase(time.Now()) != "cooling" {
		t.Fatalf("bad line: %d requests, %s", svc.hit("bad"), g.rt.key(11).phase(time.Now()))
	}
	// its rest is over: one request finds out, fails, and it rests twice as long
	g.rt.key(11).coolUntil = time.Now().Add(-time.Second)
	for i := 0; i < 5; i++ {
		_, _ = g.Call(ctx, aiRequest{Model: "m", Parts: []aiPart{{Text: "hi"}}})
	}
	if svc.hit("bad") != 4 || g.rt.key(11).coolUntil.Sub(time.Now()) < 100*time.Second {
		t.Fatalf("probe: %d requests, rests until %v", svc.hit("bad"), g.rt.key(11).coolUntil)
	}
}
