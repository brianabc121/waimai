package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// review 58fcf7d M33: a request still out when the pool syncs is in no
// ai_calls row yet, so it stays counted; one the sync read is not counted
// twice.
func TestReviewSyncKeepsRequestsOut(t *testing.T) {
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, RPM: 10})
	now := time.Now()
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	k := g.rt.key(11)
	out := &useMark{at: now.Add(-20 * time.Second), tok: 300}
	read := &useMark{at: now.Add(-30 * time.Second), tok: 200, doneAt: now.Add(-25 * time.Second)}
	later := &useMark{at: now.Add(-15 * time.Second), tok: 100}
	k.marks = []*useMark{out, read, later}

	// the sync, 10 seconds ago, read the request that had ended: one row
	synced := now.Add(-10 * time.Second)
	k.marks = syncMarks(k.marks, synced)
	g.rt.syncedAt, k.dbReq, k.dbTok = synced, 1, 200
	if len(k.marks) != 3 {
		t.Fatalf("the marks of the last minute stay: %d", len(k.marks))
	}
	// one request ended after the sync, one is still out
	later.doneAt = now.Add(-5 * time.Second)
	if req, tok := g.rt.used(k, now); req != 3 || tok != 600 {
		t.Fatalf("used: %d requests, %d tokens (want 3, 600)", req, tok)
	}
	// a sync two minutes on keeps only the request still out
	k.marks = syncMarks(k.marks, now.Add(2*time.Minute))
	if len(k.marks) != 1 || k.marks[0] != out {
		t.Fatalf("kept: %v", k.marks)
	}
}

// review 58fcf7d M34: an OpenAI-format stream cut off before it said why it
// stopped is an error that is tried again, not half an answer.
func TestReviewOpenAIStreamCutOff(t *testing.T) {
	aiRetryWait = time.Millisecond
	t.Cleanup(func() { aiRetryWait = 0 })
	svc := newFakeService(t, func(key string, n int, w http.ResponseWriter) bool {
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(v map[string]any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		chunk(map[string]any{"id": "c1", "model": "gpt-relay", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "半截"}}}})
		if n == 1 {
			return true // the connection ends here
		}
		chunk(map[string]any{"id": "c1", "model": "gpt-relay", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "的译文"}}}})
		chunk(map[string]any{"id": "c1", "model": "gpt-relay", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
		return true
	})
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "key-o1", Protocol: "openai", BaseURL: svc.srv.URL})
	ctx := withAIUse(context.Background(), AIUse{Feature: "translate_menu"})
	res, err := g.Call(ctx, aiRequest{Model: "gpt-relay", MaxTokens: 100, Retries: 2, Parts: []aiPart{{Text: "hi"}}})
	if err != nil || res.Text != "半截的译文" {
		t.Fatalf("the whole answer, on the second try: %v %+v", err, res)
	}
	if n := svc.hit("key-o1"); n != 2 {
		t.Fatalf("asked %d times", n)
	}
	// the cut-off answer on its own is an error
	l := g.lines[0]
	req := aiRequest{Model: "gpt-relay", MaxTokens: 100, Parts: []aiPart{{Text: "hi"}}}
	svc.mu.Lock()
	svc.hits["key-o1"] = 0
	svc.mu.Unlock()
	if _, _, err := l.openaiOnce(ctx, req, l.first(req)); err == nil || !strings.Contains(err.Error(), "stopped before") {
		t.Fatalf("cut off: %v", err)
	}
}

// review 58fcf7d M35: a smaller model of the same name is another model.
func TestReviewSameModel(t *testing.T) {
	for _, c := range []struct {
		asked, served string
		same          bool
	}{
		{"claude-opus-5-5", "claude-opus-5", false},
		{"claude-opus-5", "claude-opus-5-5", false},
		{"gpt-4o", "gpt-4o-mini", false},
		{"claude-sonnet-5-5", "claude-haiku-5-5", false},
		{"claude-sonnet-5-5", "claude-sonnet-5-5-20261001", true},
		{"gpt-4o", "openai/gpt-4o-2024-08-06", true},
		{"claude-sonnet-4.5", "claude-sonnet-4-5", true},
		{"claude-3-5-sonnet-latest", "claude-3-5-sonnet-20241022", true},
		{"claude-sonnet-4", "anthropic.claude-sonnet-4-20250514-v1:0", true},
		{"Claude-Haiku-5-5", " claude-haiku-5-5 ", true},
	} {
		if got := sameModel(c.asked, c.served); got != c.same {
			t.Errorf("sameModel(%q, %q) = %v", c.asked, c.served, got)
		}
	}
}

// review 58fcf7d M39, M40: text is cut between characters and stays valid
// UTF-8.
func TestReviewCutsBetweenCharacters(t *testing.T) {
	if got := truncate("一二三", 4); got != "一" {
		t.Fatalf("truncate: %q", got)
	}
	if got := truncate("ab\xffcd", 10); got != "ab�cd" {
		t.Fatalf("a bad byte: %q", got)
	}
	long := "  " + strings.Repeat("中", 70) + "  "
	if got := SearchText(long, 60); got != strings.Repeat("中", 60) {
		t.Fatalf("search: %d characters", len([]rune(got)))
	}
	if got := SearchText("面\xff条", 60); got != "面条" {
		t.Fatalf("search with a bad byte: %q", got)
	}
}
