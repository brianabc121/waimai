package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/storage"
)

// batchRelay is a relay that takes batches: the batch it is sent ends at
// once and answers "said <id>" for each request.
func batchRelay(t *testing.T, batchID string) (*fakeRelay, *batchRelayLog) {
	t.Helper()
	lg := &batchRelayLog{}
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		lg.mu.Lock()
		defer lg.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		batch := func(status string) {
			fmt.Fprintf(w, `{"id":%q,"type":"message_batch","processing_status":%q,"request_counts":{"processing":0,"succeeded":%d,"errored":0,"canceled":0,"expired":0},`+
				`"created_at":"2026-12-01T00:00:00Z","expires_at":"2026-12-02T00:00:00Z","ended_at":null,"archived_at":null,"cancel_initiated_at":null,"results_url":null}`,
				batchID, status, len(lg.sent))
		}
		switch {
		case r.Path == "/v1/models":
			fmt.Fprint(w, `{"data":[],"has_more":false,"first_id":null,"last_id":null}`)
		case r.Path == "/v1/messages/batches" && r.Body == nil:
			fmt.Fprint(w, `{"data":[],"has_more":false,"first_id":null,"last_id":null}`)
		case r.Path == "/v1/messages/batches":
			for _, q := range r.Body["requests"].([]any) {
				lg.sent = append(lg.sent, q.(map[string]any)["custom_id"].(string))
			}
			batch("in_progress")
		case r.Path == "/v1/messages/batches/"+batchID+"/cancel":
			lg.cancelled++
			batch("canceling")
		case r.Path == "/v1/messages/batches/"+batchID:
			batch("ended")
		case r.Path == "/v1/messages/batches/"+batchID+"/results":
			w.Header().Set("Content-Type", "application/x-jsonl")
			for _, id := range lg.sent {
				fmt.Fprintf(w, `{"custom_id":%q,"result":{"type":"succeeded","message":{"id":"msg_%s","type":"message","role":"assistant","model":"claude-haiku-5-5",`+
					`"content":[{"type":"text","text":"said %s"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1000,"output_tokens":10}}}}`+"\n", id, id, id)
			}
		default:
			lg.oneByOne++
			anthropicStream(w, fmt.Sprintf("msg_%d", n), "claude-haiku-5-5", "said one", 1000, 10, "end_turn")
		}
	})
	return relay, lg
}

type batchRelayLog struct {
	mu        sync.Mutex
	sent      []string
	cancelled int
	oneByOne  int
}

// review 58fcf7d H6: reading a batch stopped halfway goes on where it
// stopped; what was read and billed is not read or billed again.
func TestReviewBatchReadOnce(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay, _ := batchRelay(t, "msgbatch_h6a")
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	var before int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM ai_calls`).Scan(&before))
	noErr(t, a.BatchEcho(ctx, "claude-haiku-5-5", true, "h6a1", "h6a2", "h6a3"))

	// the second answer cannot be saved the first time
	app.BatchEchoFailOnce("h6a2")
	if _, err := a.AIBatchPoll(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM ai_batches WHERE external_id='msgbatch_h6a'`).Scan(&status))
	if status != "sent" {
		t.Fatalf("a batch read halfway is still out: %s", status)
	}
	_, _ = testApp.DB.Exec(ctx, `UPDATE ai_batches SET checked_at = now() - interval '1 hour'`)
	n, err := a.AIBatchPoll(ctx)
	noErr(t, err)
	got, reads := app.BatchEchoGot(), app.BatchEchoReads()
	if n != 1 || got["h6a1"] != "said h6a1" || got["h6a2"] != "said h6a2" || got["h6a3"] != "said h6a3" {
		t.Fatalf("the answers: %d %v", n, got)
	}
	if reads["h6a1"] != 1 || reads["h6a2"] != 2 || reads["h6a3"] != 1 {
		t.Fatalf("each answer is read once (the failed one twice): %v", reads)
	}
	for _, id := range []string{"h6a1", "h6a2", "h6a3"} {
		var calls int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE detail=$1 AND id > $2`, "echo "+id, before).Scan(&calls))
		if calls != 1 {
			t.Fatalf("%s billed %d times", id, calls)
		}
	}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM ai_batches WHERE external_id='msgbatch_h6a'`).Scan(&status))
	if status != "done" {
		t.Fatalf("batch: %s", status)
	}
}

// review 58fcf7d H6: a batch the service took but that could not be saved
// here is called off, and its work is not asked again at the full price.
func TestReviewBatchTakenNotRedone(t *testing.T) {
	need(t)
	clearAssistModels(t)
	ctx := context.Background()
	relay, lg := batchRelay(t, "msgbatch_h6b")
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	_, err := a.AdminReadServiceInfo(ctx)
	noErr(t, err)
	app.SetBatchSave(2, time.Millisecond)
	t.Cleanup(func() { app.SetBatchSave(3, 200*time.Millisecond) })

	// the database refuses the batch
	_, err = testApp.DB.Exec(ctx, `CREATE OR REPLACE FUNCTION review_h6_refuse() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'review h6: refused'; END $$;
		CREATE TRIGGER review_h6_refuse BEFORE INSERT ON ai_batches FOR EACH ROW EXECUTE FUNCTION review_h6_refuse()`)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS review_h6_refuse ON ai_batches; DROP FUNCTION IF EXISTS review_h6_refuse()`)
	})

	err = a.BatchEcho(ctx, "claude-haiku-5-5", true, "h6b1", "h6b2")
	if err == nil || !strings.Contains(err.Error(), "called off") {
		t.Fatalf("the batch that was not saved: %v", err)
	}
	lg.mu.Lock()
	sent, cancelled, oneByOne := len(lg.sent), lg.cancelled, lg.oneByOne
	lg.mu.Unlock()
	if sent != 2 || cancelled != 1 || oneByOne != 0 {
		t.Fatalf("sent %d, called off %d, asked one by one %d", sent, cancelled, oneByOne)
	}
	if got := app.BatchEchoGot(); len(got) != 0 {
		t.Fatalf("not asked again: %v", got)
	}
}

// review 58fcf7d M36: without the object store, a customer's picture (kept
// in post_photos) is read for the model: the AI review sees it, and the
// second-hand "fill it in from the picture" has something to read.
func TestReviewPostPhotoForModel(t *testing.T) {
	need(t)
	ctx := context.Background()
	who, _ := customer(t)
	pic := marketPic(t)
	ph := upload(t, who, pic)
	got := testApp.PostImageBytes(ctx, ph.URL)
	if len(got) == 0 || string(got) != string(pic) {
		t.Fatalf("the customer's picture: %d bytes of %d", len(got), len(pic))
	}
	if b := testApp.PostImageBytes(ctx, "/api/v1/images/"+strings.Repeat("0", 32)); b != nil {
		t.Fatalf("no such picture: %d bytes", len(b))
	}
}

// review 58fcf7d M37: past 500 groups, an old group's page still opens, and
// the dissolved ones are found by their filter.
func TestReviewAdminGroupsPast500(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, false)
	var brand, old int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 ORDER BY is_main DESC, id LIMIT 1`, s.branchID).Scan(&brand))
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO chat_groups (branch_id, brand_id, name, status, dissolved_at, dissolved_note)
		VALUES ($1, $2, '老群', 'dissolved', now(), '店铺解散') RETURNING id`, s.branchID, brand).Scan(&old))
	_, err := testApp.DB.Exec(ctx, `INSERT INTO chat_groups (branch_id, brand_id, name)
		SELECT $1, $2, '新群' || n FROM generate_series(1, 500) n`, s.branchID, brand)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM chat_groups WHERE branch_id=$1`, s.branchID)
	})
	view, err := testApp.AdminGroupOf(ctx, old, 0)
	noErr(t, err)
	if view.ID != old || view.Status != "dissolved" || view.DissolvedNote != "店铺解散" {
		t.Fatalf("the old group: %+v", view.AdminGroup)
	}
	list, err := testApp.AdminGroups(ctx, app.AdminGroupFilter{Status: "dissolved"})
	noErr(t, err)
	found := false
	for _, g := range list {
		found = found || g.ID == old
		if g.Status != "dissolved" {
			t.Fatalf("not dissolved: %+v", g)
		}
	}
	if !found {
		t.Fatalf("the dissolved group is not in its list (%d groups)", len(list))
	}
	if list, err = testApp.AdminGroups(ctx, app.AdminGroupFilter{Status: "active"}); err != nil || len(list) != 500 {
		t.Fatalf("active: %d %v", len(list), err)
	}
}

// review 58fcf7d M39: a long Chinese error message no longer fails the
// metrics write (and with it the heartbeat).
func TestReviewMetricsLongChineseError(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := testApp.NewMetrics(t.Logf)
	t.Cleanup(m.Stop)
	id := uniq("req")
	m.Error(app.APIError{At: time.Now(), RequestID: id, Method: "POST", Route: "/api/v1/x", Status: 500, Code: "INTERNAL",
		Message: strings.Repeat("数据库错误", 60)})
	noErr(t, m.Flush(ctx))
	var msg string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT message FROM api_errors WHERE request_id=$1`, id).Scan(&msg))
	if len(msg) > 500 || !strings.HasPrefix(msg, "数据库错误") || !utf8.ValidString(msg) {
		t.Fatalf("message: %d bytes", len(msg))
	}
	var seen bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT last_seen_at > now() - interval '1 minute' FROM api_instances WHERE instance=$1`, m.Instance()).Scan(&seen))
	if !seen {
		t.Fatal("the heartbeat was not written")
	}
}

// review 58fcf7d M40: a long Chinese search finds nothing instead of failing.
func TestReviewLongChineseSearch(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, false)
	q := strings.Repeat("中", 40) // 120 bytes: cut at 100 split a character
	_, err := testApp.ListMembers(ctx, app.MemberFilter{BranchID: s.branchID, Q: q})
	noErr(t, err)
	_, err = testApp.CustomerAddresses(ctx, app.CustomerAddressFilter{DeliveryScope: app.DeliveryScope{BranchID: s.branchID}, Q: q})
	noErr(t, err)
}

// review 58fcf7d H4: past the cap of files without a row, the comparison
// still lists the whole bucket: a file listed after them is not "missing".
func TestReviewReconcileListsWholeBucket(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	m := useMem(t)
	app.SetReconcileOrphansMax(2)
	t.Cleanup(func() { app.SetReconcileOrphansMax(5000) })
	pic := realJPEG(t, 40, 30)
	// three old files no row knows, listed before the store's picture ("a/" < "p/")
	m.Now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	for _, k := range []string{"a/stray1.jpg", "a/stray2.jpg", "a/stray3.jpg"} {
		noErr(t, m.Put(ctx, storage.Public, k, "image/jpeg", "", pic))
	}
	m.Now = time.Now
	url, err := testApp.AddImage(ctx, app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, pic)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE uploads SET created_at = created_at - interval '1 day' WHERE token=$1`, token(url))
	noErr(t, err)
	// the file lives in this test's store only: other tests' comparisons must not find it
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = testApp.DB.Exec(bg, `UPDATE uploads SET state='deleted' WHERE token=$1`, token(url))
		_, _ = testApp.DB.Exec(bg, `DELETE FROM upload_strays WHERE key LIKE 'a/stray%' OR key LIKE '%' || $1 || '%'`, token(url))
	})
	found, err := testApp.ReconcileUploads(ctx)
	noErr(t, err)
	if found.Orphans != 2 {
		t.Fatalf("orphans noted: %d", found.Orphans)
	}
	var missing bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM upload_strays WHERE problem='missing' AND key LIKE '%' || $1 || '%')`,
		token(url)).Scan(&missing))
	if missing || uploadState(t, token(url)) != "ready" {
		t.Fatal("the store's picture, listed after the cap, was reported missing")
	}
}
