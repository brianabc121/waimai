package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 7 (the platform's own accounts): batches, sources,
// the directory's entries, the news and the private chats
// (docs/OPS_API_DESIGN.md).

// sameTime runs both at the same time and answers their errors.
func sameTime(f ...func() error) []error {
	errs := make([]error, len(f))
	var wg sync.WaitGroup
	for i := range f {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f[i]()
		}()
	}
	wg.Wait()
	return errs
}

// jobHeld starts the worker on what is queued, holds it at its first post
// of the city, does what mid says and lets it go on to its end.
func jobHeld(t *testing.T, plaza int64, mid func()) {
	t.Helper()
	ctx := context.Background()
	tx, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_city_posts'), $1::int)`, plaza)
	noErr(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := testApp.RunOpsJobs(ctx)
		done <- err
	}()
	for i := 0; ; i++ {
		if countOf(t, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted AND objid=$1::bigint::oid`, plaza) > 0 {
			break
		}
		if i > 500 {
			t.Fatal("the worker did not come to the first post")
		}
		time.Sleep(10 * time.Millisecond)
	}
	mid()
	noErr(t, tx.Rollback(ctx))
	select {
	case err := <-done:
		noErr(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("the worker did not end")
	}
}

func jobOfPosts(t *testing.T, k *app.OpsKey, o *app.OpsAccount, n int) *app.OpsJob {
	t.Helper()
	items := []app.OpsPostIn{}
	for range n {
		items = append(items, app.OpsPostIn{As: o.ID, Body: fresh("批量的一条"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	}
	j, err := testApp.OpsCreateJob(context.Background(), k, app.OpsJobIn{Items: items}, false)
	noErr(t, err)
	return j
}

// B54b-1: a batch stopped while it is written: the one under way is, the
// rest are not; it stays stopped and is told of once.
func TestR13OpsJobStoppedMidway(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.PostDay = 20 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	_, _, err := a.AdminSetOpsWebhook(ctx, opsAdmin(t), k.ID, "https://hooks.example.com/ops", false, "password1")
	noErr(t, err)
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	j := jobOfPosts(t, k, o, 6)
	jobHeld(t, plaza, func() {
		got, err := a.OpsCancelJob(ctx, k, j.ID)
		noErr(t, err)
		if got.Status != "cancelled" {
			t.Fatalf("stopped: %+v", got)
		}
	})
	got, err := a.OpsJobOf(ctx, k, j.ID)
	noErr(t, err)
	if got.Status != "cancelled" || got.Counts["ok"] != 1 || got.Counts["cancelled"] != 5 || got.Done != 6 {
		t.Fatalf("after: %+v", got)
	}
	if n := countOf(t, `SELECT count(*) FROM ops_posts WHERE job_id=$1`, j.ID); n != 1 {
		t.Fatalf("written: %d", n)
	}
	if cb := opsCallbacksOf(t, k.ID, "ops.job.finished"); len(cb) != 1 || cb[0]["status"] != "cancelled" {
		t.Fatalf("told: %+v", cb)
	}
}

// B54b-6: a turn whose batch another turn took writes no more of it.
func TestR13OpsJobTakenOver(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.PostDay = 20 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	j := jobOfPosts(t, k, o, 4)
	jobHeld(t, plaza, func() {
		if until := timeOf(t, `SELECT locked_until FROM ops_jobs WHERE id=$1`, j.ID); time.Until(until) < 4*time.Minute {
			t.Fatalf("held on for each item: until %v", until)
		}
		_, err := a.DB.Exec(ctx, `UPDATE ops_jobs SET turn = turn + 1, locked_until = now() + interval '1 hour' WHERE id=$1`, j.ID)
		noErr(t, err)
	})
	if n := countOf(t, `SELECT count(*) FROM ops_job_items WHERE job_id=$1 AND status='queued'`, j.ID); n != 3 {
		t.Fatalf("left to the other turn: %d", n)
	}
	if n := countOf(t, `SELECT count(*) FROM ops_jobs WHERE id=$1 AND status='running' AND locked_until > now() + interval '50 minutes'`, j.ID); n != 1 {
		t.Fatal("the other turn's hold is its own")
	}
	_, err := a.DB.Exec(ctx, `UPDATE ops_jobs SET locked_until = now() WHERE id=$1`, j.ID)
	noErr(t, err)
	runJobs(t)
	got, err := a.OpsJobOf(ctx, k, j.ID)
	noErr(t, err)
	if got.Status != "done" || got.Counts["ok"] != 4 || countOf(t, `SELECT count(*) FROM ops_posts WHERE job_id=$1`, j.ID) != 4 {
		t.Fatalf("each written once: %+v", got)
	}
}

// B54b-18: the same words at another address are the same by their words.
func TestR13OpsJobSameByWords(t *testing.T) {
	a := need(t)
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.PostDay = 20 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	lic := licensedSource(t, "")
	body := fresh("移民局周一放假一天，周二照常办公，请大家提前安排好时间")
	at := func(p string) app.OpsPostIn {
		return app.OpsPostIn{As: o.ID, Body: body, Source: app.OpsSourceRef{ID: lic.ID, URL: "https://shangbao.example/" + p}}
	}
	one, two := word("p"), word("p")
	third := at(one)
	third.Body = fresh("另一段话，同一个网址")
	j, err := a.OpsCreateJob(context.Background(), k, app.OpsJobIn{Items: []app.OpsPostIn{at(one), at(two), third}}, false)
	noErr(t, err)
	runJobs(t)
	l := jobItems(t, k, j.ID, "duplicate")
	if len(l) != 2 {
		t.Fatalf("two the same: %+v", jobItems(t, k, j.ID, ""))
	}
	for i, by := range []string{"text", "url"} {
		if d, _ := l[i].Error["details"].(map[string]any); d["by"] != by {
			t.Fatalf("item %d is the same by %s: %+v", i, by, l[i].Error)
		}
	}
}

// B54b-5: what came from a source whose licence ended is put away as the
// platform takes one down: out of the bin after its days, pinned no more,
// the look at it closed. B54b-12: a day gone by is not taken for its last.
func TestR13OpsSourceEnds(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.CheckDay = 1 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	lic := licensedSource(t, time.Now().AddDate(0, 0, 10).Format("2006-01-02"))
	from := app.OpsSourceRef{ID: lic.ID}
	looked, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("等人看的一条"), Source: from})
	noErr(t, err)
	out, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("发出去的一条"), Source: from})
	noErr(t, err)
	at := time.Now().Add(26 * time.Hour)
	later, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("以后发的一条"), Source: from, PublishAt: &at})
	noErr(t, err)
	if looked.Status != "pending" || out.Status != "published" || later.Status != "scheduled" {
		t.Fatalf("written: %+v %+v %+v", looked, out, later)
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET pinned_at = now() WHERE id=$1`, out.ID)
	noErr(t, err)

	in := app.OpsSourceInput{Name: lic.Name, URL: lic.URL, Kind: lic.Kind, Uses: lic.Uses, Credit: lic.Credit, LicenseNote: lic.LicenseNote,
		ExpiresOn: time.Now().AddDate(-1, 0, 10).Format("2006-01-02")}
	_, err = a.AdminSaveOpsSource(ctx, admin, lic.ID, in)
	wantCode(t, err, "SOURCE_DAY_PAST")
	_, err = a.AdminSaveOpsSource(ctx, admin, 0, app.OpsSourceInput{Name: uniq("旧报"), Kind: "gov", Uses: "summary", ExpiresOn: in.ExpiresOn})
	wantCode(t, err, "SOURCE_DAY_PAST")

	_, err = a.DB.Exec(ctx, `UPDATE ops_sources SET expires_on = current_date - 2 WHERE id=$1`, lic.ID)
	noErr(t, err)
	n, err := a.RollOpsSources(ctx)
	noErr(t, err)
	if n < 3 {
		t.Fatalf("put away: %d", n)
	}
	for _, id := range []int64{looked.ID, out.ID, later.ID} {
		if countOf(t, `SELECT count(*) FROM posts WHERE id=$1 AND status='removed' AND gone_at IS NOT NULL AND pinned_at IS NULL AND NOT held`, id) != 1 {
			t.Fatalf("post %d is not put away as any other", id)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, looked.ID); n != 0 {
		t.Fatal("the look at it waits still")
	}
	// its other lines may still be changed, its day being what it was
	ended, err := a.OpsSources(ctx, true)
	noErr(t, err)
	for _, s := range ended {
		if s.ID == lic.ID {
			in.ExpiresOn = *s.ExpiresOn
		}
	}
	in.Credit = "经 菲华商报 授权（已到期）"
	_, err = a.AdminSaveOpsSource(ctx, admin, lic.ID, in)
	noErr(t, err)
}

// heldOne has an entry wait in 黄页 › 导入, as it may be one there already.
func (o *opsYpCity) heldOne(t *testing.T, phone string, mod func(*app.OpsYpIn)) (app.OpsYpIn, int64) {
	t.Helper()
	in := o.item(func(in *app.OpsYpIn) { in.Phones = []string{phone} })
	if mod != nil {
		mod(&in)
	}
	_, err := testApp.OpsCreateYp(context.Background(), o.k, in)
	d := errDetailsOf(t, err, "DUPLICATE")
	if d["held_id"] == nil {
		t.Fatalf("waiting: %v", d)
	}
	return in, int64(d["held_id"].(float64))
}

// B54b-2: two pressing 不是同一家 at once make one entry. B54b-7: one sent
// again after it was decided is not asked about again. B54b-15: one let in
// is not of the day's numbers, nor of the kind's first in the city.
func TestR13OpsHeldEntries(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	o := newOpsYpCity(t, func(r *app.OpsRules) { r.YpTrial, r.YpTrialDays, r.YpTrialFlags = 2, 7, 30 })
	first, err := a.OpsCreateYp(ctx, o.k, o.item(nil))
	noErr(t, err)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone_keys[1] FROM yp_entries WHERE id=$1`, first.ID).Scan(&phone))

	create, id := o.heldOne(t, phone, nil)
	var made *app.OpsYpSaved
	var mu sync.Mutex
	press := func() error {
		m, err := a.AdminOpsYpCreate(ctx, admin, id, "分店")
		if err == nil {
			mu.Lock()
			made = m
			mu.Unlock()
		}
		return err
	}
	errs := sameTime(press, press, press)
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if ypCode(t, err) != "HELD_DECIDED" {
			t.Fatalf("pressed twice: %v", err)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM yp_entries WHERE name=$1`, create.Name); ok != 1 || n != 1 {
		t.Fatalf("%d of three made it, %d entries", ok, n)
	}
	if countOf(t, `SELECT count(*) FROM ops_yp_held WHERE id=$1 AND status='created' AND entry_id=$2`, id, made.ID) != 1 ||
		countOf(t, `SELECT count(*) FROM ops_yp WHERE entry_id=$1 AND by_admin`, made.ID) != 1 {
		t.Fatal("decided, and let in by a person")
	}
	again, err := a.OpsCreateYp(ctx, o.k, create)
	noErr(t, err)
	if !again.Existing || again.ID != made.ID {
		t.Fatalf("sent again: %+v", again)
	}

	merged, id := o.heldOne(t, phone, nil)
	_, err = a.AdminOpsYpMerge(ctx, admin, id, first.Code, "同一家")
	noErr(t, err)
	again, err = a.OpsCreateYp(ctx, o.k, merged)
	noErr(t, err)
	if !again.Existing || again.ID != first.ID {
		t.Fatalf("sent again, it is the one it went into: %+v", again)
	}

	for _, ref := range []bool{true, false} {
		dropped, id := o.heldOne(t, phone, func(in *app.OpsYpIn) {
			if !ref {
				in.Ref = ""
			}
		})
		// waiting still: the same one
		_, err = a.OpsCreateYp(ctx, o.k, dropped)
		if d := errDetailsOf(t, err, "DUPLICATE"); d["held_id"] != float64(id) {
			t.Fatalf("waits once: %v", d)
		}
		noErr(t, a.AdminOpsYpDrop(ctx, admin, id, "关门了"))
		_, err = a.OpsCreateYp(ctx, o.k, dropped)
		if d := errDetailsOf(t, err, "DUPLICATE"); d["by"] != "dropped" || d["held_id"] != float64(id) || d["note"] != "关门了" {
			t.Fatalf("left out before (ref %v): %v", ref, d)
		}
		if n := countOf(t, `SELECT count(*) FROM ops_yp_held WHERE key_id=$1 AND input->>'name'=$2`, o.k.ID, dropped.Name); n != 1 {
			t.Fatalf("asked about once (ref %v): %d", ref, n)
		}
	}

	// two of a kind first: the one let in is not one of them
	_, err = a.OpsCreateYp(ctx, o.k, o.item(nil))
	noErr(t, err)
	_, err = a.OpsCreateYp(ctx, o.k, o.item(nil))
	if d := errDetailsOf(t, err, "OPS_LIMIT"); d["limit"] != "directory_trial" {
		t.Fatalf("two first: %v", d)
	}
}

// B54b-13: the same ref sent twice at once is one, and the second is
// answered with it: an entry, a draft, a post.
func TestR13OpsSameRefAtOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, opsNoChecks)
	in := o.item(nil)
	for _, err := range sameTime(
		func() error { _, err := a.OpsCreateYp(ctx, o.k, in); return err },
		func() error { _, err := a.OpsCreateYp(ctx, o.k, in); return err }) {
		noErr(t, err)
	}
	if n := countOf(t, `SELECT count(*) FROM yp_entries WHERE name=$1`, in.Name); n != 1 {
		t.Fatalf("one entry: %d", n)
	}

	k := opsNewsKey(t)
	d, u := newsEditor(t, false)
	n := opsNewsDraft(t, k, d, u.Username, newsCountry(), "同时发来的一篇")
	for _, err := range sameTime(
		func() error { _, err := a.OpsCreateNews(ctx, k, n); return err },
		func() error { _, err := a.OpsCreateNews(ctx, k, n); return err }) {
		noErr(t, err)
	}
	if n := countOf(t, `SELECT count(*) FROM news_articles WHERE ops_key_id=$1`, k.ID); n != 1 {
		t.Fatalf("one draft: %d", n)
	}

	_, plaza := opsPlace(t)
	pk, _ := opsKey(t, app.OpsKeyInput{})
	acc := opsAccount(t, pk, plaza, app.OpsAccountIn{})
	p := app.OpsPostIn{As: acc.ID, Body: fresh("同时发来的一条"), Ref: uniq("p"), Source: app.OpsSourceRef{ID: ownSource(t)}}
	for i, err := range sameTime(
		func() error { _, err := a.OpsCreatePost(ctx, pk, p); return err },
		func() error { _, err := a.OpsCreatePost(ctx, pk, p); return err }) {
		if err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM ops_posts WHERE key_id=$1`, pk.ID); n != 1 {
		t.Fatalf("one post: %d", n)
	}
}

// B54b-11: the entries a key put in are read a page at a time, of one state
// too; F29-26: one the platform took down is not one the key took back.
func TestR13OpsEntriesPages(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, func(r *app.OpsRules) { opsNoChecks(r); r.YpTrial = 500 })
	var ids []int64
	for range 23 {
		s, err := a.OpsCreateYp(ctx, o.k, o.item(nil))
		noErr(t, err)
		ids = append(ids, s.ID)
	}
	l, more, err := a.OpsYps(ctx, o.k, "", 0, 0)
	noErr(t, err)
	if len(l) != 20 || !more || l[0].ID != ids[22] {
		t.Fatalf("the first page: %d %v", len(l), more)
	}
	rest, more, err := a.OpsYps(ctx, o.k, "", l[19].ID, 0)
	noErr(t, err)
	if len(rest) != 3 || more || rest[2].ID != ids[0] {
		t.Fatalf("the rest: %d %v", len(rest), more)
	}
	if rest, _, err = a.OpsYps(ctx, o.k, "", 0, 20); err != nil || len(rest) != 3 {
		t.Fatalf("by offset, as before: %d %v", len(rest), err)
	}
	live, more, err := a.OpsYps(ctx, o.k, "live", 0, 0)
	noErr(t, err)
	if len(live) != 20 || !more {
		t.Fatalf("the ones out: %d %v", len(live), more)
	}
	live, more, err = a.OpsYps(ctx, o.k, "live", live[19].ID, 0)
	noErr(t, err)
	if len(live) != 3 || more {
		t.Fatalf("the rest of the ones out: %d %v", len(live), more)
	}

	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='removed' WHERE yp_id=$1`, ids[0])
	noErr(t, err)
	code := rest[2].Code
	if rest[1].ID != ids[1] {
		t.Fatalf("the order: %+v", rest)
	}
	noErr(t, a.OpsDeleteYp(ctx, o.k, rest[1].Code))
	for state, id := range map[string]int64{"removed": ids[0], "deleted": ids[1]} {
		l, _, err := a.OpsYps(ctx, o.k, state, 0, 0)
		noErr(t, err)
		if len(l) != 1 || l[0].ID != id {
			t.Fatalf("%s: %+v", state, l)
		}
	}
	if e, err := a.OpsYpOf(ctx, o.k, code); err != nil || e.State != "removed" {
		t.Fatalf("one of it: %+v %v", e, err)
	}
}

// B54b-3: the key's 修改稿 an editor changed is the editor's; B54b-16: two
// saves of the key's at once are not taken for an editor's; B54b-20: a ref
// whose draft an editor deleted writes a new one; F29-6: the list says what
// each draft lacks.
func TestR13OpsNews(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	k := opsNewsKey(t)
	d, u := newsEditor(t, false)
	cc := newsCountry()
	in := opsNewsDraft(t, k, d, u.Username, cc, "移民局延长年度报到")
	n, err := a.OpsCreateNews(ctx, k, in)
	noErr(t, err)
	for i, err := range sameTime(
		func() error { _, err := a.OpsSaveNews(ctx, k, n.ID, in); return err },
		func() error { _, err := a.OpsSaveNews(ctx, k, n.ID, in); return err },
		func() error { _, err := a.OpsSaveNews(ctx, k, n.ID, in); return err }) {
		if err != nil {
			t.Fatalf("save %d of the key's: %v", i, err)
		}
	}
	l, _, err := a.AdminOpsNews(ctx, k.ID, "", 0)
	noErr(t, err)
	if len(l) != 1 || len(l[0].Missing) == 0 {
		t.Fatalf("what it lacks: %+v", l)
	}
	noErr(t, a.DeleteNewsDraft(ctx, d, n.ID))
	n2, err := a.OpsCreateNews(ctx, k, in)
	noErr(t, err)
	if n2.ID == n.ID || n2.Existing {
		t.Fatalf("written anew: %+v", n2)
	}
	if again, err := a.OpsCreateNews(ctx, k, in); err != nil || again.ID != n2.ID || !again.Existing {
		t.Fatalf("and once: %+v %v", again, err)
	}

	// out, then a 修改稿 of the key's
	got, err := a.OpsNewsOf(ctx, k, n2.ID)
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, n2.ID)
	noErr(t, err)
	mine := newsReport(t, d, "local", cc, in.Title)
	mine.Cover, mine.Rev = art.Cover, got.Rev
	_, err = a.SaveNews(ctx, d, n2.ID, mine)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, n2.ID)
	noErr(t, err)
	up := app.OpsNewsUpdateIn{OpsNewsWords: app.OpsNewsWords{Title: mine.Title, Dek: "截止日改到三月十五日", Body: mine.Body, Impact: mine.Impact,
		Cover: mine.Cover, Sources: mine.Sources}}
	_, err = a.OpsUpdateNews(ctx, k, n2.ID, up)
	noErr(t, err)
	up.Dek = "截止日改到三月十六日"
	_, err = a.OpsUpdateNews(ctx, k, n2.ID, up)
	noErr(t, err) // its own, waiting: replaced
	art, err = a.NewsDeskArticleOf(ctx, d, n2.ID)
	noErr(t, err)
	mine.Dek, mine.Rev = "截止日改到三月十五日，编辑核对过", art.Rev
	_, err = a.SaveNews(ctx, d, n2.ID, mine)
	noErr(t, err)
	up.Dek = "截止日改到三月十七日"
	_, err = a.OpsUpdateNews(ctx, k, n2.ID, up)
	ypCodeIs(t, err, "PENDING_EXISTS")
	art, err = a.NewsDeskArticleOf(ctx, d, n2.ID)
	noErr(t, err)
	if art.Pending == nil || art.Pending.Dek != mine.Dek {
		t.Fatalf("the editor's words: %+v", art.Pending)
	}
}

// B54b-4: two accounts writing first to one person, or to one store, at the
// same time: one does.
func TestR13OpsFirstAtOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	var os []*app.OpsAccount
	for range 4 {
		os = append(os, opsAccount(t, k, plaza, app.OpsAccountIn{}))
	}
	ann := eater(t, s)
	handle := handleOf(t, ann)
	var person, store []func() error
	for _, o := range os {
		person = append(person, func() error {
			_, err := a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handle, Body: fresh("你好")})
			return err
		})
		store = append(store, func() error {
			_, err := a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o.ID, Store: s.slug, Body: fresh("老板好")})
			return err
		})
	}
	for name, fs := range map[string][]func() error{"a person": person, "a store": store} {
		ok := 0
		for _, err := range sameTime(fs...) {
			if err == nil {
				ok++
			} else if c := ypCode(t, err); c != "OPS_CHAT_UNANSWERED" && c != "OPS_CHAT_RECENT" {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if ok != 1 {
			t.Fatalf("%s written to first by %d accounts", name, ok)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM ops_store_chats WHERE branch_id=$1`, s.branchID); n != 1 {
		t.Fatalf("the store's: %d", n)
	}
}

// B54b-10: a message sent again under its client id is answered as it was,
// past the two before an answer and after a person took the chat over;
// B54b-17: a person's sent again is told of once. B54b-14: a store's chat
// nothing was ever written in is none.
func TestR13OpsChatsSentAgain(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	_, _, err := a.AdminSetOpsWebhook(ctx, opsAdmin(t), k.ID, "https://hooks.example.com/ops", false, "password1")
	noErr(t, err)
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	o2 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann := eater(t, s)
	start := app.OpsChatIn{As: o.ID, Handle: handleOf(t, ann), Body: fresh("你好，我是小编"), ClientID: uniq("c")}
	one, err := a.OpsStartChat(ctx, k, start)
	noErr(t, err)
	msg := app.OpsChatMsgIn{Body: fresh("想问问你"), ClientID: uniq("c")}
	two, err := a.OpsSendChat(ctx, k, one.ChatID, msg)
	noErr(t, err)
	if again, err := a.OpsStartChat(ctx, k, start); err != nil || again.MessageID != one.MessageID {
		t.Fatalf("the first again: %+v %v", again, err)
	}
	if again, err := a.OpsSendChat(ctx, k, one.ChatID, msg); err != nil || again.MessageID != two.MessageID {
		t.Fatalf("the second again: %+v %v", again, err)
	}
	said := app.DealIn{Body: fresh("你好呀"), ClientID: uniq("p")}
	for range 3 {
		_, err := a.SendOpsChat(ctx, ann, one.ChatID, said)
		noErr(t, err)
	}
	if cb := opsCallbacksOf(t, k.ID, "ops.chat.message"); len(cb) != 1 {
		t.Fatalf("told of once: %+v", cb)
	}
	noErr(t, a.OpsChatHandoff(ctx, k, one.ChatID))
	if again, err := a.OpsSendChat(ctx, k, one.ChatID, msg); err != nil || again.MessageID != two.MessageID {
		t.Fatalf("again after it was handed over: %+v %v", again, err)
	}
	_, err = opsSay(t, k, one.ChatID, fresh("还在吗"), false)
	wantCode(t, err, "OPS_CHAT_HUMAN")

	// a store
	st := app.OpsStoreChatIn{As: o.ID, Store: s.slug, Body: fresh("老板好"), ClientID: uniq("c")}
	s1, err := a.OpsStartStoreChat(ctx, k, st)
	noErr(t, err)
	msg = app.OpsChatMsgIn{Body: fresh("想问问新品"), ClientID: uniq("c")}
	s2, err := a.OpsSendStoreChat(ctx, k, s1.ChatID, msg)
	noErr(t, err)
	if again, err := a.OpsStartStoreChat(ctx, k, st); err != nil || again.MessageID != s1.MessageID {
		t.Fatalf("the store's first again: %+v %v", again, err)
	}
	if again, err := a.OpsSendStoreChat(ctx, k, s1.ChatID, msg); err != nil || again.MessageID != s2.MessageID {
		t.Fatalf("the store's second again: %+v %v", again, err)
	}

	// the server stopped between the chat and its first message
	other := newStore(t, false)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id, last_at, brand_id)
		VALUES ($1, $2, now(), (SELECT id FROM brands WHERE branch_id=$2 AND is_main)) RETURNING id`, o.ID, other.branchID).Scan(&thread))
	_, err = a.DB.Exec(ctx, `INSERT INTO ops_store_chats (thread_id, account_id, branch_id, key_id, created_at) VALUES ($1, $2, $3, $4, now() - interval '10 minutes')`,
		thread, o.ID, other.branchID, k.ID)
	noErr(t, err)
	got, err := a.OpsStartStoreChat(ctx, k, app.OpsStoreChatIn{As: o2.ID, Store: other.slug, Body: fresh("老板好")})
	noErr(t, err)
	if got.MessageID == 0 {
		t.Fatalf("written to: %+v", got)
	}
}

// F29-9: the chats' next page goes on from the last one read, whatever was
// read meanwhile. F29-18: the platform's accounts, however the list is
// narrowed. F29-27: what is being checked leads to its look, and is read
// whole in the list.
func TestR13OpsBackOfficeLists(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.CheckDay = 1 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	was, err := a.OpsAccountTotal(ctx)
	noErr(t, err)
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	gone := opsAccount(t, k, plaza, app.OpsAccountIn{})
	admin := opsAdmin(t)
	_, err = a.OpsAccountState(ctx, nil, &admin, gone.ID, "close", "不用了")
	noErr(t, err)
	if n, err := a.OpsAccountTotal(ctx); err != nil || n != was+1 {
		t.Fatalf("one more: %d after %d, %v", n, was, err)
	}

	long := fresh("要看全文的一条") + strings.Repeat("长", 300)
	looked, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: long, Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	out, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("发出去的一条"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	l, _, err := a.AdminOpsPosts(ctx, app.OpsPostFilter{AccountID: o.ID})
	noErr(t, err)
	var open int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, looked.ID).Scan(&open))
	if len(l) != 2 || l[0].ID != out.ID || l[0].CaseID != 0 || l[1].CaseID != open || l[1].Body != long {
		t.Fatalf("the posts: %+v", l)
	}

	var chats []int64
	for range 3 {
		ann := eater(t, s)
		c, err := a.StartOpsChat(ctx, ann, o.Handle)
		noErr(t, err)
		personSays(t, ann, c.ID, fresh("你好"))
		chats = append(chats, c.ID)
	}
	f := app.OpsChatFilter{AccountID: o.ID, Unread: true}
	all, _, err := a.AdminOpsChats(ctx, f)
	noErr(t, err)
	if len(all) != 3 || all[0].ID != chats[2] {
		t.Fatalf("three chats: %+v", all)
	}
	// the first of them is read; the page after the second is the third all the same
	_, err = a.ReadDeal(ctx, app.DealParty{CustomerID: o.ID}, all[0].ID, 0)
	noErr(t, err)
	f.Before, f.BeforeID = all[1].LastAt, all[1].ID
	next, more, err := a.AdminOpsChats(ctx, f)
	noErr(t, err)
	if len(next) != 1 || more || next[0].ID != all[2].ID {
		t.Fatalf("the next page: %+v", next)
	}
}
