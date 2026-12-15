package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Review 5b80f72, batch 10: the model access (B23) without a database.

// B23-1: a batch goes only to an Anthropic-format line, though an OpenAI
// relay of a better tier answered that it has a batch endpoint.
func TestReviewB10BatchAnthropicOnly(t *testing.T) {
	yes := true
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Protocol: "openai", Tier: 1, CanBatch: &yes, ChatOK: true},
		lineSpec{RelayID: 2, KeyID: 21, Protocol: "anthropic", Tier: 2, CanBatch: &yes, ChatOK: true})
	if l := g.BatchLine("claude-haiku-5-5", true); l == nil || l.keyID != 21 {
		t.Fatalf("the batch line: %+v", l)
	}
}

// B23-3: the day's budget and the requests out at once are limits, also for
// the only line.
func TestReviewB10KeyLimitsHard(t *testing.T) {
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Protocol: "anthropic", DailyUSD: 5})
	pick := func() (*relayLine, string, error) {
		return g.pick(AIUse{Feature: "translate_menu"}, aiRequest{Model: "claude-haiku-5-5"}, "normal", 100, false, map[int]bool{}, map[int64]bool{})
	}
	if _, route, err := pick(); err != nil || route != "only" {
		t.Fatalf("under the budget: %s %v", route, err)
	}
	g.rt.mu.Lock()
	g.rt.key(11).todayUSD = 5.2
	g.rt.mu.Unlock()
	if l, route, err := pick(); err == nil || asAIError(err).Code != "no_line" || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("the day's budget spent: %v %s %v", l, route, err)
	}

	g = testLines(t, lineSpec{RelayID: 1, KeyID: 11, Protocol: "anthropic", MaxInflight: 2})
	g.rt.mu.Lock()
	g.rt.key(11).inflight = 2
	g.rt.mu.Unlock()
	if l, route, err := pick(); err == nil || asAIError(err).Code != "busy" {
		t.Fatalf("as many out as it takes: %v %s %v", l, route, err)
	}
	g.rt.mu.Lock()
	g.rt.key(11).inflight = 1
	g.rt.mu.Unlock()
	if _, _, err := pick(); err != nil {
		t.Fatalf("one place left: %v", err)
	}
}

// B23-5: no empty system block and no empty text part.
func TestReviewB10NoEmptyText(t *testing.T) {
	p := anthropicParams(aiRequest{Model: "claude-haiku-5-5", Parts: []aiPart{{Text: ""}, {Text: "hi"}}}, reqOpts{maxTokens: 10})
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		System   []any `json:"system"`
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.System) != 0 || len(sent.Messages) != 1 || len(sent.Messages[0].Content) != 1 || sent.Messages[0].Content[0]["text"] != "hi" {
		t.Fatalf("sent: %s", raw)
	}
	p = anthropicParams(aiRequest{Model: "claude-haiku-5-5", System: "be brief", Parts: []aiPart{{Text: "hi"}}}, reqOpts{maxTokens: 10})
	if len(p.System) != 1 || p.System[0].Text != "be brief" {
		t.Fatalf("the system prompt: %+v", p.System)
	}
}

// B23-6: a 429 about requests per minute rests the key; one about money
// turns it off.
func TestReviewB10RateNotQuota(t *testing.T) {
	for msg, want := range map[string]string{
		"Quota exceeded for requests per minute":                                      "rate",
		"Rate limit reached: quota of 60 RPM":                                         "rate",
		"请求过于频繁，超出每分钟额度":                                                              "rate",
		"You exceeded your current quota, please check your plan and billing details": "quota",
		"insufficient_quota":                                                          "quota",
		"该令牌额度已用尽":                                                                    "quota",
		"rate limited, slow down":                                                     "rate",
	} {
		if got := aiErrorForStatus(429, msg, "").Code; got != want {
			t.Errorf("429 %q = %s, want %s", msg, got, want)
		}
	}
}

// B23-14: the marks of a call that names only its store carry the store's
// merchant, as the merchant's share counts them.
func TestReviewB10MarkHasMerchant(t *testing.T) {
	svc := newFakeService(t, nil)
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "key-m1", Protocol: "anthropic", BaseURL: svc.srv.URL})
	g.merchantOf = func(context.Context, int64) int64 { return 77 }
	ctx := withAIUse(context.Background(), AIUse{Feature: "menu_image_read", BranchID: 5})
	if _, err := g.Call(ctx, aiRequest{Model: "claude-haiku-5-5", MaxTokens: 50, Parts: []aiPart{{Text: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	marks := g.rt.key(11).marks
	if len(marks) != 1 || marks[0].merchant != 77 {
		t.Fatalf("the marks: %+v", marks)
	}
}

// hangingService accepts a request and never answers, until the test ends.
func hangingService(t *testing.T) *httptest.Server {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) }) // runs first: the handlers end
	return srv
}

// B23-15: an Anthropic-format request of a caller with no time limit ends,
// as an OpenAI-format one does.
func TestReviewB10AnthropicTimeLimit(t *testing.T) {
	aiCallTimeout = 300 * time.Millisecond
	t.Cleanup(func() { aiCallTimeout = 5 * time.Minute })
	srv := hangingService(t)
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "key-h1", Protocol: "anthropic", BaseURL: srv.URL})
	l := g.lines[0]
	req := aiRequest{Model: "claude-haiku-5-5", MaxTokens: 50, Parts: []aiPart{{Text: "hi"}}}
	done := make(chan error, 1)
	go func() {
		_, _, err := l.anthropicOnce(context.Background(), req, l.first(req))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || asAIError(err).Code != "timeout" {
			t.Fatalf("the request that got no answer: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting for a relay that never answers")
	}
}

// B23-16: a model that takes only max_completion_tokens is asked with it,
// and the service is remembered for that.
func TestReviewB10MaxCompletionTokens(t *testing.T) {
	var mu sync.Mutex
	var withMax, withCompletion int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		_, old := body["max_tokens"]
		_, nw := body["max_completion_tokens"]
		if old {
			withMax++
		}
		if nw {
			withCompletion++
		}
		mu.Unlock()
		if old {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead.","type":"invalid_request_error","param":"max_tokens","code":"unsupported_parameter"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(v map[string]any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		chunk(map[string]any{"id": "c1", "model": "o9", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "好"}}}})
		chunk(map[string]any{"id": "c1", "model": "o9", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "key-o1", Protocol: "openai", BaseURL: srv.URL})
	ctx := withAIUse(context.Background(), AIUse{Feature: "translate_menu"})
	for i := 0; i < 2; i++ {
		res, err := g.Call(ctx, aiRequest{Model: "o9", MaxTokens: 100, Parts: []aiPart{{Text: "hi"}}})
		if err != nil || res.Text != "好" {
			t.Fatalf("call %d: %v %+v", i, err, res)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if withMax != 1 || withCompletion != 2 {
		t.Fatalf("asked with max_tokens %d times, with max_completion_tokens %d", withMax, withCompletion)
	}
}

// B23-10: a list that could not be read at the start is read again a few
// minutes later, not the next day.
func TestReviewB10GeoListsRetried(t *testing.T) {
	var mu sync.Mutex
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked++
		n := asked
		mu.Unlock()
		if n <= 2 {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"prefixes":[{"ipv4Prefix":"10.77.0.0/16"}]}`)
	}))
	t.Cleanup(srv.Close)
	lists, retry := geoBotLists, geoListsRetry
	geoBotLists, geoListsRetry = map[string]string{"ChatGPT-User": srv.URL + "/list.json"}, 20*time.Millisecond
	t.Cleanup(func() { geoBotLists, geoListsRetry = lists, retry })
	g := (*App)(nil).NewGeoTally(func(string, ...any) {})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	g.readListsTillHad(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.trusted["ChatGPT-User"]) != 1 {
		t.Fatalf("the list after %d tries: %v", asked, g.trusted)
	}
}
