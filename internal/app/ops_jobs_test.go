package app_test

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's own API, second batch, second half (docs/OPS_API_DESIGN.md
// YY34, YY40–YY42): batches written by the worker item by item, each
// item's result, a full day put off to the next, the batch's first ones
// looked at, two at work a key, and what the key's address hears.

// runJobs lets the worker write what the batches have.
func runJobs(t *testing.T) {
	t.Helper()
	for range 10 {
		n, err := testApp.RunOpsJobs(context.Background())
		noErr(t, err)
		if n == 0 {
			return
		}
	}
}

func jobItems(t *testing.T, k *app.OpsKey, id int64, status string) []app.OpsJobItem {
	t.Helper()
	l, _, err := testApp.OpsJobItems(context.Background(), k, id, status, 0)
	noErr(t, err)
	return l
}

// opsCallbacksOf are what a key's address was to hear, oldest first.
func opsCallbacksOf(t *testing.T, keyID int64, typ string) []map[string]any {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT data FROM ops_callbacks WHERE key_id=$1 AND type=$2 ORDER BY id`, keyID, typ)
	noErr(t, err)
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var d map[string]any
		noErr(t, rows.Scan(&d))
		out = append(out, d)
	}
	return out
}

func TestOpsJobs(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	// two a day an account; the batch's first one looked at, none at random
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CheckFirst, r.CheckShare, r.CheckDay = 2, 1, 0, 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	one := opsAccount(t, k, plaza, app.OpsAccountIn{})
	two := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := app.OpsSourceRef{ID: ownSource(t)}
	admin := opsAdmin(t)

	// the key's address, with its secret shown once
	_, _, err := a.AdminSetOpsWebhook(ctx, admin, k.ID, "http://hooks.example.com/ops", false, "password1")
	wantCode(t, err, "VALIDATION")
	kk, secret, err := a.AdminSetOpsWebhook(ctx, admin, k.ID, "https://hooks.example.com/ops", false, "password1")
	noErr(t, err)
	if !strings.HasPrefix(secret, "whsec_") || kk.WebhookURL != "https://hooks.example.com/ops" || kk.WebhookHint != "whsec_…"+secret[len(secret)-4:] {
		t.Fatalf("the address: %+v %q", kk, secret)
	}
	if _, again, err := a.AdminSetOpsWebhook(ctx, admin, k.ID, "https://hooks.example.com/ops", false, "password1"); err != nil || again != "" {
		t.Fatalf("the same address keeps its secret: %q %v", again, err)
	}
	tg, err := a.OpsHookTargetOf(ctx, k.ID)
	noErr(t, err)
	if !tg.Working || len(tg.Secrets) != 1 || tg.Secrets[0] != secret {
		t.Fatalf("what signs it: %+v", tg)
	}

	same := fresh("周末菜市场打折")
	items := []app.OpsPostIn{
		{As: one.ID, Body: fresh("第一条先看一眼"), Source: own, Ref: "a-" + word("r")}, // the batch's first: looked at
		{As: one.ID, Body: same, Source: own},                                    // out
		{As: one.ID, Body: fresh("这个号今天满了"), Source: own},                        // the account's day is full: tomorrow
		{As: two.ID, Body: same, Source: own},                                    // the same words: not twice
		{As: two.ID, Body: fresh("没写来源")},                                        // refused
		{As: two.ID, Body: fresh("晒一晒"), Topic: "show", Source: own},             // not 晒单
	}
	_, err = a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: nil}, false)
	wantCode(t, err, "VALIDATION")
	_, err = a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: make([]app.OpsPostIn, 101)}, false)
	wantCode(t, err, "VALIDATION") // more in a file
	j, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: items, Note: "马尼拉第一批"}, false)
	noErr(t, err)
	if j.Status != "queued" || j.Total != 6 || j.Kind != "posts" {
		t.Fatalf("taken: %+v", j)
	}
	check, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: []app.OpsPostIn{{As: two.ID, Body: fresh("只检查"), Source: own},
		{As: two.ID, Body: fresh("联系微信 abc12345 有优惠"), Source: own}}, ValidateOnly: true}, false)
	noErr(t, err)
	// two at work a key
	_, err = a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: items[:1]}, false)
	wantCode(t, err, "JOBS_BUSY")
	// another key does not read it
	other, _ := opsKey(t, app.OpsKeyInput{})
	_, err = a.OpsJobOf(ctx, other, j.ID)
	wantCode(t, err, "JOB_NOT_FOUND")

	runJobs(t)
	j, err = a.OpsJobOf(ctx, k, j.ID)
	noErr(t, err)
	if j.Status != "done" || j.Done != 6 || j.FinishedAt == nil {
		t.Fatalf("done: %+v", j)
	}
	want := map[string]int{"checking": 1, "ok": 1, "rolled": 1, "duplicate": 1, "refused": 2}
	for s, n := range want {
		if j.Counts[s] != n {
			t.Fatalf("the results: %v, want %v", j.Counts, want)
		}
	}
	l := jobItems(t, k, j.ID, "")
	if l[0].Status != "checking" || l[0].PostID == nil || !contains(caseSources(t, *l[0].PostID), "ops_check") || l[0].Ref != items[0].Ref {
		t.Fatalf("the first is looked at: %+v", l[0])
	}
	if l[1].Status != "ok" || postStatus(t, "post", *l[1].PostID) != "published" {
		t.Fatalf("the second is out: %+v", l[1])
	}
	if it := l[2]; it.Status != "rolled" || it.PublishAt == nil || it.PublishAt.Sub(time.Now()) < 23*time.Hour ||
		postStatus(t, "post", *it.PostID) != "scheduled" {
		t.Fatalf("put off to the next day: %+v", it)
	}
	if it := l[3]; it.Status != "duplicate" || it.Error["code"] != "DUPLICATE" || it.PostID != nil {
		t.Fatalf("the same words: %+v", it)
	}
	if it := l[4]; it.Status != "refused" || it.Error["code"] != "VALIDATION" {
		t.Fatalf("refused, with why: %+v", it)
	}
	if r := jobItems(t, k, j.ID, "refused"); len(r) != 2 || r[0].Seq != 4 || r[1].Seq != 5 {
		t.Fatalf("only the refused: %+v", r)
	}
	_, _, err = a.OpsJobItems(ctx, k, j.ID, "nonsense", 0)
	wantCode(t, err, "VALIDATION")
	// the batch's posts are in the record with it
	var withJob int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ops_posts WHERE job_id=$1`, j.ID).Scan(&withJob))
	if withJob != 3 {
		t.Fatalf("the batch's posts: %d", withJob)
	}

	// only checked: nothing written, what would be refused said
	check, err = a.OpsJobOf(ctx, k, check.ID)
	noErr(t, err)
	cl := jobItems(t, k, check.ID, "")
	if check.Status != "done" || cl[0].Status != "valid" || cl[0].PostID != nil || cl[1].Status != "refused" || cl[1].Error["code"] != "CONTACT_FOUND" {
		t.Fatalf("only checked: %+v %+v", check, cl)
	}

	// the address hears each batch done
	fin := opsCallbacksOf(t, k.ID, "ops.job.finished")
	if len(fin) != 2 || int64(fin[0]["job_id"].(float64)) != j.ID || fin[0]["status"] != "done" || fin[1]["validate_only"] != true {
		t.Fatalf("told: %+v", fin)
	}
	// and what a person decided of the one looked at
	var cid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, *l[0].PostID).Scan(&cid))
	noErr(t, a.DecideCase(ctx, admin, cid, app.DecideIn{Decision: "remove", Rule: 2}))
	dec := opsCallbacksOf(t, k.ID, "ops.content.decided")
	if len(dec) != 1 || int64(dec[0]["post_id"].(float64)) != *l[0].PostID || dec[0]["outcome"] != "removed" || dec[0]["ref"] != items[0].Ref ||
		int64(dec[0]["job_id"].(float64)) != j.ID {
		t.Fatalf("the decision told: %+v", dec)
	}

	// sent: signed, tried again, given up after three days
	due, err := a.ClaimOpsCallbacks(ctx, 50, 50)
	noErr(t, err)
	mine := []app.DueOpsCallback{}
	for _, d := range due {
		if d.KeyID == k.ID {
			mine = append(mine, d)
		}
	}
	if len(mine) != 3 {
		t.Fatalf("due: %+v", mine)
	}
	slices.SortFunc(mine, func(x, y app.DueOpsCallback) int { return cmp.Compare(x.ID, y.ID) })
	b, err := app.OpsCallbackMessage(mine[0])
	noErr(t, err)
	if !strings.Contains(string(b), `"type":"ops.job.finished"`) || !strings.Contains(string(b), `"id":"opscb_`) {
		t.Fatalf("the message: %s", b)
	}
	noErr(t, a.OpsCallbackDone(ctx, mine[0], app.DeliveryResult{OK: true, Code: 200}))
	noErr(t, a.OpsCallbackDone(ctx, mine[1], app.DeliveryResult{Code: 500, Error: "HTTP 500"}))
	mine[2].CreatedAt = time.Now().Add(-73 * time.Hour)
	noErr(t, a.OpsCallbackDone(ctx, mine[2], app.DeliveryResult{Code: 500}))
	noErr(t, a.ReleaseOpsCallbacks(ctx, nil))
	rows, err := a.AdminOpsCallbacks(ctx, k.ID)
	noErr(t, err)
	got := map[int64]string{}
	for _, r := range rows {
		got[r.ID] = r.Status
	}
	if got[mine[0].ID] != "ok" || got[mine[1].ID] != "pending" || got[mine[2].ID] != "failed" {
		t.Fatalf("the tries: %v", got)
	}
	// no address: nothing more is told, what waits is given up
	_, _, err = a.AdminSetOpsWebhook(ctx, admin, k.ID, "", false, "password1")
	noErr(t, err)
	if tg, _ := a.OpsHookTargetOf(ctx, k.ID); tg.Working {
		t.Fatalf("no address: %+v", tg)
	}
	rows, _ = a.AdminOpsCallbacks(ctx, k.ID)
	for _, r := range rows {
		if r.Status == "pending" {
			t.Fatalf("given up: %+v", r)
		}
	}
}

// Spread over a time, the items go out evenly; a batch stopped writes no
// more; a JSONL file names its bad line.
func TestOpsJobSpreadAndCancel(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CheckFirst, r.CheckShare, r.CheckDay = 10, 0, 0, 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := app.OpsSourceRef{ID: ownSource(t)}

	from := time.Now().Add(2 * time.Hour).Truncate(time.Minute)
	to := from.Add(4 * time.Hour)
	_, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: []app.OpsPostIn{{As: o.ID, Body: "x", Source: own}},
		Spread: &app.OpsSpread{From: to, To: from}}, false)
	wantCode(t, err, "VALIDATION")
	items := []app.OpsPostIn{}
	for i := range 3 {
		items = append(items, app.OpsPostIn{As: o.ID, Body: fresh("排开发" + string(rune('A'+i))), Source: own})
	}
	j, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: items, Spread: &app.OpsSpread{From: from, To: to}}, false)
	noErr(t, err)
	runJobs(t)
	l := jobItems(t, k, j.ID, "")
	for i, it := range l {
		want := from.Add(time.Duration(i) * 2 * time.Hour)
		if it.Status != "scheduled" || it.PublishAt == nil || it.PublishAt.Sub(want).Abs() > time.Second {
			t.Fatalf("item %d: %+v, want %s", i, it, want)
		}
	}

	// stopped before the worker came: nothing written
	stop, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: []app.OpsPostIn{{As: o.ID, Body: fresh("不发了"), Source: own}}}, false)
	noErr(t, err)
	stop, err = a.OpsCancelJob(ctx, k, stop.ID)
	noErr(t, err)
	if stop.Status != "cancelled" || stop.Counts["cancelled"] != 1 {
		t.Fatalf("stopped: %+v", stop)
	}
	_, err = a.OpsCancelJob(ctx, k, stop.ID)
	wantCode(t, err, "JOB_DONE")

	// a file: one item a line
	f, err := app.ParseOpsJobFile(strings.NewReader("{\"as\": 1, \"body\": \"a\"}\n\n{\"as\": 2, \"body\": \"b\"}\n"))
	noErr(t, err)
	if len(f) != 2 || f[1].Body != "b" {
		t.Fatalf("the file: %+v", f)
	}
	_, err = app.ParseOpsJobFile(strings.NewReader("{\"as\": 1}\nnot json\n"))
	if d := errDetails(t, err, "VALIDATION"); d["line"] != 2 {
		t.Fatalf("the bad line: %v", d)
	}
	// the batches go after 30 days
	_, err = a.DB.Exec(ctx, `UPDATE ops_jobs SET created_at = now() - interval '31 days' WHERE id=$1`, stop.ID)
	noErr(t, err)
	_, err = a.RollOpsActions(ctx)
	noErr(t, err)
	_, err = a.OpsJobOf(ctx, k, stop.ID)
	wantCode(t, err, "JOB_NOT_FOUND")
}
