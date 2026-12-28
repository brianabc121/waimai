package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The watch of the platform's accounts, its alerts and the requests to take
// down what they wrote (docs/OPS_API_DESIGN.md YY9, YY24, YY92).

func watchRow(t *testing.T, id int64) app.OpsWatchRow {
	t.Helper()
	l, err := testApp.AdminOpsWatch(context.Background())
	noErr(t, err)
	for _, r := range l {
		if r.AccountID == id {
			return r
		}
	}
	t.Fatalf("account %d not watched", id)
	return app.OpsWatchRow{}
}

func openAlertText(t *testing.T, kind string) string {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.OpenAlertsCheck(ctx)
	noErr(t, err)
	al, err := testApp.AdminOpenAlerts(ctx)
	noErr(t, err)
	for _, x := range al.Open {
		if x.Kind == kind {
			return x.Text()
		}
	}
	return ""
}

// opsNoChecks: what the accounts write is out at once, nobody looks first.
func opsNoChecks(r *app.OpsRules) { r.CheckFirst, r.CheckShare, r.CheckDay = 0, 0, 0 }

func TestOpsWatch(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	loud := opsAccount(t, k, plaza, app.OpsAccountIn{})
	calm := opsAccount(t, k, plaza, app.OpsAccountIn{})
	admin := opsAdmin(t)
	own := ownSource(t)
	post, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: loud.ID, Body: fresh("周末市集在哪"), Source: app.OpsSourceRef{ID: own}})
	noErr(t, err)

	// two people report it: not yet
	for range 2 {
		noErr(t, a.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "post", ID: post.ID, Reason: "spam"}))
	}
	_, err = a.RunOpsWatch(ctx)
	noErr(t, err)
	if r := watchRow(t, loud.ID); r.Reporters != 2 || r.Watched {
		t.Fatalf("two reporters: %+v", r)
	}
	// a third, of the account itself: paused, and the platform hears
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "person", Handle: loud.Handle, Reason: "spam"}))
	_, err = a.RunOpsWatch(ctx)
	noErr(t, err)
	o, err := a.OpsAccountOf(ctx, k, loud.ID)
	noErr(t, err)
	if o.State != "paused" || !o.Watched || !strings.Contains(o.PauseWhy, "3 个人举报") {
		t.Fatalf("paused by the watch: %+v", o)
	}
	if txt := openAlertText(t, app.AlertOpsAccountWatch); !strings.Contains(txt, loud.Name) {
		t.Fatalf("the alert: %q", txt)
	}
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: loud.ID, Body: fresh("还能发吗"), Source: app.OpsSourceRef{ID: own}})
	wantCode(t, err, "ACCOUNT_PAUSED")
	// the key may not let it write again; the back office may, and counts afresh
	_, err = a.OpsAccountState(ctx, k, nil, loud.ID, "resume", "")
	wantCode(t, err, "ACCOUNT_WATCHED")
	o, err = a.OpsAccountState(ctx, nil, &admin, loud.ID, "resume", "看过了，是误会")
	noErr(t, err)
	if o.State != "active" || o.Watched {
		t.Fatalf("resumed: %+v", o)
	}
	_, err = a.RunOpsWatch(ctx)
	noErr(t, err)
	if r := watchRow(t, loud.ID); r.Reporters != 0 || r.Watched {
		t.Fatalf("counted from the resume: %+v", r)
	}
	// the key pauses and resumes an account the watch never paused
	_, err = a.OpsAccountState(ctx, k, nil, loud.ID, "pause", "")
	noErr(t, err)
	_, err = a.OpsAccountState(ctx, k, nil, loud.ID, "resume", "")
	noErr(t, err)

	// blocked: 150 people saw what it wrote; 3 blocks are 2% of them, not more
	quiet, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: calm.ID, Body: fresh("今天的天气"), Source: app.OpsSourceRef{ID: own}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO post_seen (post_id, kind, who, day) SELECT $1, 'view', 'w' || g || $2, current_date
		FROM generate_series(1, 150) g`, quiet.ID, word("v"))
	noErr(t, err)
	block := func() {
		t.Helper()
		noErr(t, a.Block(ctx, eater(t, s), calm.Handle, true))
	}
	for range 3 {
		block()
	}
	_, err = a.RunOpsWatch(ctx)
	noErr(t, err)
	if r := watchRow(t, calm.ID); r.Blocks != 3 || r.Views != 150 || r.Watched || r.BlockRate != 20 {
		t.Fatalf("2%% is not more than 2%%: %+v", r)
	}
	block()
	_, err = a.RunOpsWatch(ctx)
	noErr(t, err)
	o, err = a.OpsAccountOf(ctx, k, calm.ID)
	noErr(t, err)
	if !o.Watched || !strings.Contains(o.PauseWhy, "4 个人拉黑") {
		t.Fatalf("paused by its blocks: %+v", o)
	}
}

func TestOpsAlerts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	k, _ := opsKey(t, app.OpsKeyInput{})
	// a batch with a fifth and more refused
	var mostly, some int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO ops_jobs (key_id, kind, status, total, done, counts, finished_at)
		VALUES ($1, 'posts', 'done', 20, 20, '{"ok": 14, "refused": 4, "duplicate": 2}', now()) RETURNING id`, k.ID).Scan(&mostly))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO ops_jobs (key_id, kind, status, total, done, counts, finished_at)
		VALUES ($1, 'posts', 'done', 20, 20, '{"ok": 16, "refused": 4}', now()) RETURNING id`, k.ID).Scan(&some))
	txt := openAlertText(t, app.AlertOpsJobRefused)
	if !strings.Contains(txt, fmt.Sprintf("#%d（", mostly)) || strings.Contains(txt, fmt.Sprintf("#%d（", some)) {
		t.Fatalf("6 of 20 refused is told, 4 of 20 is not: %q", txt)
	}

	// a city with more of the accounts' posts than it may have today
	_, plaza := opsPlace(t)
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := ownSource(t)
	for i := range 2 {
		_, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh(fmt.Sprintf("今日信息 %d", i)), Source: app.OpsSourceRef{ID: own}})
		noErr(t, err)
	}
	var name string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM plazas WHERE id=$1`, plaza).Scan(&name))
	if strings.Contains(openAlertText(t, app.AlertOpsCityOver), name+"（") {
		t.Fatal("within the cap: no alert")
	}
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.CityPostDay = 1 })
	if txt := openAlertText(t, app.AlertOpsCityOver); !strings.Contains(txt, name+"（2 条，上限 1）") {
		t.Fatalf("over the cap: %q", txt)
	}

	// a revoked key still tried; a good one used from an address not its own
	// (review bea0966 B54a-15)
	k2, _ := opsKey(t, app.OpsKeyInput{})
	_, err := a.AdminOpsKeyAction(ctx, opsAdmin(t), k2.ID, "revoke", "不用了", "password1")
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO open_api_requests (at, request_id, ops_key_id, method, route, status, code, ip, duration_ms)
		VALUES (now(), $1, $2, 'GET', '/ops/v1/me', 401, 'KEY_REVOKED', '198.51.100.20', 1)`, word("rq"), k2.ID)
	noErr(t, err)
	if txt := openAlertText(t, app.AlertOpsKeyTried); !strings.Contains(txt, "「"+k2.Name+"」作废以后还在用 1 次，最近一次来自 198.51.100.20") {
		t.Fatalf("a revoked key tried: %q", txt)
	}
	k3, _ := opsKey(t, app.OpsKeyInput{})
	_, err = a.DB.Exec(ctx, `INSERT INTO open_api_requests (at, request_id, ops_key_id, method, route, status, code, ip, duration_ms)
		VALUES (now(), $1, $2, 'GET', '/ops/v1/me', 403, 'IP_NOT_ALLOWED', '198.51.100.21', 1)`, word("rq"), k3.ID)
	noErr(t, err)
	if txt := openAlertText(t, app.AlertOpsKeyTried); !strings.Contains(txt, "「"+k3.Name+"」从没登记的地址用 1 次，最近一次来自 198.51.100.21") {
		t.Fatalf("a key used from elsewhere: %q", txt)
	}
}

func TestOpsTakedowns(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	post, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("这家店的照片"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	ip := fmt.Sprintf("2001:db8::%x", time.Now().UnixNano()%0xffff)
	email := word("me") + "@example.com"
	in := app.OpsTakedownIn{Kind: "post", ID: post.ID, Reason: "work", Body: "照片是我拍的，没有授权", Email: email}

	// a robot: told all is well, nothing kept
	bot := in
	bot.Website = "http://spam.example"
	id, err := a.AddOpsTakedown(ctx, 0, ip, bot)
	noErr(t, err)
	if id != 0 {
		t.Fatal("a robot's request kept")
	}
	bad := in
	bad.Email = "not an address"
	_, err = a.AddOpsTakedown(ctx, 0, ip, bad)
	wantCode(t, err, "VALIDATION")
	// only what an account of the platform wrote
	theirs := in
	theirs.ID = storePost(t, s, fresh("店里的新品"))
	_, err = a.AddOpsTakedown(ctx, 0, ip, theirs)
	wantCode(t, err, "NOT_FOUND")

	id, err = a.AddOpsTakedown(ctx, 0, ip, in)
	noErr(t, err)
	if !contains(caseSources(t, post.ID), "ops_takedown") {
		t.Fatalf("at the top of the queue: %v", caseSources(t, post.ID))
	}
	acct := app.OpsTakedownIn{Kind: "account", Handle: o.Handle, Reason: "mine", Body: "它的名字用了我的店名", Email: email}
	_, err = a.AddOpsTakedown(ctx, 0, ip, acct)
	noErr(t, err)
	l, err := a.AdminOpsTakedowns(ctx, "open")
	noErr(t, err)
	var mine *app.OpsTakedown
	for i := range l {
		if l[i].ID == id {
			mine = &l[i]
		}
	}
	if mine == nil || mine.CaseID == 0 || mine.AccountID != o.ID || mine.Overdue {
		t.Fatalf("the back office's list: %+v", mine)
	}
	// five an hour from one address
	for range 3 {
		_, err = a.AddOpsTakedown(ctx, 0, ip, in)
		noErr(t, err)
	}
	_, err = a.AddOpsTakedown(ctx, 0, ip, in)
	wantCode(t, err, "TOO_MANY")

	// the case decided: each who asked hears by email
	noErr(t, a.DecideCase(ctx, opsAdmin(t), mine.CaseID, app.DecideIn{Decision: "remove", Rule: 4}))
	l, err = a.AdminOpsTakedowns(ctx, "done")
	noErr(t, err)
	n := 0
	for _, x := range l {
		if x.CaseID == mine.CaseID {
			n++
			if x.Status != "removed" || x.HandledAt == nil {
				t.Fatalf("answered: %+v", x)
			}
		}
	}
	if n != 4 {
		t.Fatalf("the four of the post answered: %d", n)
	}
	var mails int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='email' AND payload->>'to'=$1 AND payload->>'body' LIKE '%已经删除%'`, email).Scan(&mails))
	if mails != 4 {
		t.Fatalf("told by email: %d", mails)
	}
	// the account's request waits in its own case
	l, err = a.AdminOpsTakedowns(ctx, "open")
	noErr(t, err)
	for _, x := range l {
		if x.Kind == "account" && x.AccountID == o.ID && x.CaseID == mine.CaseID {
			t.Fatalf("the account's request in the post's case: %+v", x)
		}
	}
}

// The overview: a city's real posts beside the accounts', what real people
// answered them, who follows them (YY98).
func TestOpsOverview(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := ownSource(t)
	var first int64
	for i := range 2 {
		p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh(fmt.Sprintf("本周信息 %d", i)), Source: app.OpsSourceRef{ID: own}})
		noErr(t, err)
		if first == 0 {
			first = p.ID
		}
	}
	ann := eater(t, s)
	_, err := a.AddComment(ctx, ann, first, app.CommentIn{Body: fresh("谢谢分享")})
	noErr(t, err)
	_, err = a.FollowPerson(ctx, ann, o.Handle, "page", true)
	noErr(t, err)

	ov, err := a.AdminOpsOverview(ctx, plaza)
	noErr(t, err)
	var c *app.OpsCityOverview
	for i := range ov.Cities {
		if ov.Cities[i].PlazaID == plaza {
			c = &ov.Cities[i]
		}
	}
	if c == nil {
		t.Fatalf("the city is there: %+v", ov.Cities)
	}
	if c.Accounts != 1 || c.Today != 2 || c.Ops7 != 2 || c.Replies7 != 1 || c.Followers != 1 || c.Cap != 20 {
		t.Fatalf("the city: %+v", c)
	}
	if c.Real7 != 0 || c.Share != 100 {
		t.Fatalf("no real posts yet: %+v", c)
	}
	if len(ov.Days) != 56 || ov.Days[55].Ops != 2 || ov.Days[55].Real != 0 {
		t.Fatalf("the days: %d, last %+v", len(ov.Days), ov.Days[len(ov.Days)-1])
	}
	// a customer's post in the city: real
	saved, err := a.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: fresh("今天天气真好"), Topic: "ask"}, uniq("k"))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE posts SET plaza_id = $2, plaza = 'in', status = 'published' WHERE id = $1`, saved.ID, plaza)
	noErr(t, err)
	ov, err = a.AdminOpsOverview(ctx, plaza)
	noErr(t, err)
	for _, x := range ov.Cities {
		if x.PlazaID == plaza && (x.Real7 != 1 || x.Share != 66.6) {
			t.Fatalf("one real post of three: %+v", x)
		}
	}
	if ov.Days[55].Real != 1 {
		t.Fatalf("the real one today: %+v", ov.Days[55])
	}
}
