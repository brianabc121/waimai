package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review 5b80f72, batch 10: the model access (B23) against the database.

// b10Relay makes a pool of one relay with one key and gives the key's id.
func b10Relay(t *testing.T, a *app.App, actor app.AdminActor, name string, in app.AIRelayInput) (relayID, keyID int64) {
	t.Helper()
	in.Name = name
	if in.BaseURL == "" {
		in.BaseURL = newPoolRelay(t, "claude-haiku-5-5").srv.URL
	}
	if len(in.Keys) == 0 {
		in.Keys = []app.AIRelayKeyInput{{Key: "key-" + uniq("b10")}}
	}
	v, err := a.AdminCreateRelay(context.Background(), actor, in)
	noErr(t, err)
	r := relayNamed(t, v, name)
	return r.ID, r.Keys[0].ID
}

// B23-2, B23-18: a batch read back is no request of the last minute and
// takes no hours in the average; a failed batch answer counts as failed.
func TestReviewB10BatchRowsApart(t *testing.T) {
	a, actor := poolStart(t, config.Config{})
	ctx := context.Background()
	relayID, keyID := b10Relay(t, a, actor, "b10 批量站", app.AIRelayInput{})
	before, err := a.AIPool(ctx, "")
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO ai_calls (started_at, feature, source, model, status, relay_id, relay_key_id,
			input_tokens, output_tokens, millis, batch, attempt)
		VALUES (now() - interval '3 hours', 'chat_assistant', 'relay', 'claude-haiku-5-5', 'ok', $1, $2, 1000000, 1000, 10800000, true, 2),
			(now() - interval '3 hours', 'chat_assistant', 'relay', 'claude-haiku-5-5', 'failed', $1, $2, 0, 0, 10800000, true, 1),
			(now(), 'translate_menu', 'relay', 'claude-haiku-5-5', 'ok', $1, $2, 90, 10, 500, false, 1)`, relayID, keyID)
	noErr(t, err)
	noErr(t, a.SyncRelayPool(ctx))
	v, err := a.AIPool(ctx, "")
	noErr(t, err)
	k := keyOf(t, v, keyID)
	if k.MinuteReq != 1 || k.MinuteTok != 100 {
		t.Fatalf("the last minute: %d requests, %d tokens", k.MinuteReq, k.MinuteTok)
	}
	if k.Millis != 500 {
		t.Fatalf("the average time: %d ms", k.Millis)
	}
	if got := v.Summary.Failed - before.Summary.Failed; got != 1 {
		t.Fatalf("failed today: %d more", got)
	}
}

// B23-13: a sync that read a key's row before this process turned the key
// off does not turn it back on.
func TestReviewB10SyncKeepsNewerState(t *testing.T) {
	a, actor := poolStart(t, config.Config{})
	ctx := context.Background()
	_, keyID := b10Relay(t, a, actor, "b10 同步站", app.AIRelayInput{})
	a.KeyOffAfterSyncRead(keyID, "auth")
	noErr(t, a.SyncRelayPool(ctx))
	v, err := a.AIPool(ctx, "")
	noErr(t, err)
	if k := keyOf(t, v, keyID); k.Status != "auth" {
		t.Fatalf("the key turned off here: %s", k.Status)
	}
}

// B23-8: a model the message assistant asks for counts only the lines that
// may take customers' chats.
func TestReviewB10ChatModelLines(t *testing.T) {
	a, actor := poolStart(t, config.Config{})
	ctx := context.Background()
	model := "claude-b10-" + strings.ToLower(uniq("m"))
	_, err := testApp.DB.Exec(ctx, `INSERT INTO ai_calls (started_at, feature, source, model, status) VALUES (now(), 'chat_assistant', 'relay', $1, 'ok')`, model)
	noErr(t, err)
	t.Cleanup(func() { _, _ = testApp.DB.Exec(context.Background(), `DELETE FROM ai_calls WHERE model = $1`, model) })
	lines := func() int {
		u, err := a.AIModelUnion(ctx)
		noErr(t, err)
		for _, it := range u.Items {
			if it.Model == model {
				return it.Lines
			}
		}
		t.Fatalf("no %s in %+v", model, u.Items)
		return 0
	}
	b10Relay(t, a, actor, "b10 不接聊天", app.AIRelayInput{ModelsMode: "list", Models: []string{model}})
	if n := lines(); n != 0 {
		t.Fatalf("a relay that takes no chats: %d lines", n)
	}
	b10Relay(t, a, actor, "b10 接聊天", app.AIRelayInput{ModelsMode: "list", Models: []string{model}, ChatOK: true})
	if n := lines(); n != 1 {
		t.Fatalf("with one that takes chats: %d lines", n)
	}
}

// B23-17: testing a relay with no pool (the settings could not be read) is
// an error, not a crash.
func TestReviewB10TestRelayNoPool(t *testing.T) {
	a, actor := poolStart(t, config.Config{})
	ctx := context.Background()
	relayID, _ := b10Relay(t, a, actor, "b10 测试站", app.AIRelayInput{})
	a.DropGateway()
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("testing the relay: %v", r)
			}
		}()
		_, err := a.AdminTestRelay(ctx, actor, relayID, "")
		wantCode(t, err, "VALIDATION")
	}()
}

// b10BatchRelay is a relay that takes batches; its status answer takes
// wait, and its results leave out the ids in skip.
func b10BatchRelay(t *testing.T, batchID string, wait time.Duration, skip ...string) *fakeRelay {
	t.Helper()
	var mu sync.Mutex
	var sent []string
	return newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		count := len(sent)
		mu.Unlock()
		batch := func(status string) {
			fmt.Fprintf(w, `{"id":%q,"type":"message_batch","processing_status":%q,"request_counts":{"processing":0,"succeeded":%d,"errored":0,"canceled":0,"expired":0},`+
				`"created_at":"2026-12-01T00:00:00Z","expires_at":"2026-12-02T00:00:00Z","ended_at":null,"archived_at":null,"cancel_initiated_at":null,"results_url":null}`,
				batchID, status, count)
		}
		switch {
		case r.Path == "/v1/models", r.Path == "/v1/messages/batches" && r.Body == nil:
			fmt.Fprint(w, `{"data":[],"has_more":false,"first_id":null,"last_id":null}`)
		case r.Path == "/v1/messages/batches":
			mu.Lock()
			for _, q := range r.Body["requests"].([]any) {
				sent = append(sent, q.(map[string]any)["custom_id"].(string))
			}
			count = len(sent)
			mu.Unlock()
			batch("in_progress")
		case r.Path == "/v1/messages/batches/"+batchID:
			time.Sleep(wait)
			batch("ended")
		case r.Path == "/v1/messages/batches/"+batchID+"/results":
			w.Header().Set("Content-Type", "application/x-jsonl")
			mu.Lock()
			ids := append([]string(nil), sent...)
			mu.Unlock()
			for _, id := range ids {
				if slicesHas(skip, id) {
					continue
				}
				fmt.Fprintf(w, `{"custom_id":%q,"result":{"type":"succeeded","message":{"id":"msg_%s","type":"message","role":"assistant","model":"claude-haiku-5-5",`+
					`"content":[{"type":"text","text":"said %s"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1000,"output_tokens":10}}}}`+"\n", id, id, id)
			}
		default:
			anthropicStream(w, fmt.Sprintf("msg_%d", n), "claude-haiku-5-5", "said one", 1000, 10, "end_turn")
		}
	})
}

func slicesHas(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func batchStatus(t *testing.T, ext string) (status string, read []string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, read_ids FROM ai_batches WHERE external_id=$1`, ext).Scan(&status, &read))
	return
}

// B23-9: two workers polling at once read and bill each answer once.
func TestReviewB10BatchPolledOnce(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay := b10BatchRelay(t, "msgbatch_b10a", 300*time.Millisecond)
	a, _ := poolStart(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	var before int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM ai_calls`).Scan(&before))
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "b10a1", "b10a2"))
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.AIBatchPoll(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	reads := app.BatchEchoReads()
	if reads["b10a1"] != 1 || reads["b10a2"] != 1 {
		t.Fatalf("each answer read once: %v", reads)
	}
	for _, id := range []string{"b10a1", "b10a2"} {
		var calls int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE detail=$1 AND id > $2`, "echo "+id, before).Scan(&calls))
		if calls != 1 {
			t.Fatalf("%s billed %d times", id, calls)
		}
	}
	if st, _ := batchStatus(t, "msgbatch_b10a"); st != "done" {
		t.Fatalf("the batch: %s", st)
	}
}

// B23-11: an answer missing from the batch whose reader failed is asked
// again, not marked read.
func TestReviewB10BatchMissingRetried(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay := b10BatchRelay(t, "msgbatch_b10b", 0, "b10b2")
	a, _ := poolStart(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "b10b1", "b10b2"))
	app.BatchEchoFailOnce("b10b2")
	_, _ = a.AIBatchPoll(ctx)
	if st, read := batchStatus(t, "msgbatch_b10b"); st != "sent" || slicesHas(read, "b10b2") {
		t.Fatalf("after the reader failed: %s %v", st, read)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE ai_batches SET checked_at = now() - interval '1 hour' WHERE external_id='msgbatch_b10b'`)
	noErr(t, err)
	_, err = a.AIBatchPoll(ctx)
	noErr(t, err)
	got, reads := app.BatchEchoGot(), app.BatchEchoReads()
	if reads["b10b2"] != 2 || !strings.HasPrefix(got["b10b2"], "error:") || got["b10b1"] != "said b10b1" {
		t.Fatalf("asked again: %v %v", reads, got)
	}
	if st, _ := batchStatus(t, "msgbatch_b10b"); st != "done" {
		t.Fatalf("the batch: %s", st)
	}
}

// B23-4: a batch whose line left the pool is given up, and what waits for
// its answers is told.
func TestReviewB10BatchLineGone(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay := b10BatchRelay(t, "msgbatch_b10c", 0)
	a, actor := poolStart(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "b10c1", "b10c2"))
	// the first relay of the pool: the environment's line is no longer used
	b10Relay(t, a, actor, "b10 新站", app.AIRelayInput{})
	_, err = a.AIBatchPoll(ctx)
	noErr(t, err)
	got := app.BatchEchoGot()
	for _, id := range []string{"b10c1", "b10c2"} {
		if !strings.HasPrefix(got[id], "error:") {
			t.Fatalf("%s was not told: %v", id, got)
		}
	}
	if st, _ := batchStatus(t, "msgbatch_b10c"); st != "failed" {
		t.Fatalf("the batch: %s", st)
	}
}
