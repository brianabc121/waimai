package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 7 (the platform's own accounts): their posts, the
// keys' inbox, follows and the keys themselves (docs/OPS_API_DESIGN.md).

func opsPostLater(t *testing.T, k *app.OpsKey, o *app.OpsAccount, body string, in time.Duration) int64 {
	t.Helper()
	at := time.Now().Add(in)
	p, err := testApp.OpsCreatePost(context.Background(), k, app.OpsPostIn{As: o.ID, Body: fresh(body), PublishAt: &at,
		Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	if p.Status != "scheduled" {
		t.Fatalf("put off: %+v", p)
	}
	return p.ID
}

func timeOf(t *testing.T, sql string, args ...any) time.Time {
	t.Helper()
	var at time.Time
	noErr(t, testApp.DB.QueryRow(context.Background(), sql, args...).Scan(&at))
	return at
}

// B54a-1: a post put off to a time keeps it when its words are changed,
// however long ago it was written.
func TestR13OpsEditPutOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	id := opsPostLater(t, k, o, "明天的天气提醒", 26*time.Hour)
	at := timeOf(t, `SELECT publish_at FROM posts WHERE id=$1`, id)
	_, err := a.DB.Exec(ctx, `UPDATE posts SET created_at = created_at - interval '1 hour' WHERE id=$1`, id)
	noErr(t, err)
	body := fresh("明天的天气提醒，带伞")
	ed, err := a.OpsEditPost(ctx, k, id, app.OpsPostPatch{Body: body})
	noErr(t, err)
	if ed.Status != "scheduled" || postStatus(t, "post", id) != "scheduled" {
		t.Fatalf("changed, and out: %+v, %s", ed, postStatus(t, "post", id))
	}
	if now := timeOf(t, `SELECT publish_at FROM posts WHERE id=$1 AND body=$2`, id, body); !now.Equal(at) {
		t.Fatalf("its time: %v, was %v", now, at)
	}
}

// B54a-10: a paused account's posts put off to a time wait while it is
// paused, and everyone's while the platform's switch is off; one that
// waited past its day goes out on a day that has room.
func TestR13OpsPausedPutOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	noChecks := func(r *app.OpsRules) { opsNoChecks(r); r.PostDay = 1 }
	opsRules(t, noChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	id := opsPostLater(t, k, o, "周末灯会", 25*time.Hour)
	due := func(day string) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `WITH d AS (UPDATE ops_posts SET day = `+day+` WHERE post_id=$1)
			UPDATE posts SET publish_at = now() - interval '1 minute' WHERE id=$1`, id)
		noErr(t, err)
	}
	const today = `(now() AT TIME ZONE 'Asia/Manila')::date`
	due(today)
	publish := func(want string) {
		t.Helper()
		_, err := a.PublishDuePosts(ctx)
		noErr(t, err)
		if st := postStatus(t, "post", id); st != want {
			t.Fatalf("want %s, is %s", want, st)
		}
	}
	_, err := a.OpsAccountState(ctx, nil, &admin, o.ID, "pause", "有人举报")
	noErr(t, err)
	publish("scheduled")
	_, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "resume", "")
	noErr(t, err)
	opsRules(t, func(r *app.OpsRules) { noChecks(r); r.Off = true })
	publish("scheduled")
	opsRules(t, noChecks)

	// it waited past its day; today the account wrote its one already:
	// tomorrow, at the same time
	due(today + ` - 1`)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("今天这条"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	was := timeOf(t, `SELECT publish_at FROM posts WHERE id=$1`, id)
	publish("scheduled")
	if n := countOf(t, `SELECT count(*) FROM ops_posts WHERE post_id=$1 AND day = `+today+` + 1`, id); n != 1 {
		t.Fatal("it counts on the next day")
	}
	if now := timeOf(t, `SELECT publish_at FROM posts WHERE id=$1`, id); !now.Equal(was.Add(48 * time.Hour)) {
		t.Fatalf("its time: %v, was %v", now, was)
	}
	// and with room today, today
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.PostDay = 5 })
	due(today + ` - 1`)
	publish("published")
	if n := countOf(t, `SELECT count(*) FROM ops_posts WHERE post_id=$1 AND day = `+today, id); n != 1 {
		t.Fatal("it counts on the day it went out")
	}
}

// B54a-8: a paused account's post is taken down by its key all the same.
func TestR13OpsPausedTakenDown(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	opsRules(t, opsNoChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("写错了的一条"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	_, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "pause", "先停一下")
	noErr(t, err)
	_, err = a.OpsEditPost(ctx, k, p.ID, app.OpsPostPatch{Body: fresh("改一改")})
	wantCode(t, err, "ACCOUNT_PAUSED")
	noErr(t, a.OpsDeletePost(ctx, k, p.ID))
	if st := postStatus(t, "post", p.ID); st != "deleted" {
		t.Fatalf("taken down: %s", st)
	}
}

// B54a-2: a post with a video keeps it when its words are changed.
func TestR13OpsEditVideo(t *testing.T) {
	useMem(t)
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.VideoDay = 5 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	clip := vidClip(t, 3)
	v, err := a.OpsBeginVideo(ctx, k, app.OpsVideoIn{As: o.ID, VideoIn: vidIn("copy", int64(len(clip)), 3, 1)})
	noErr(t, err)
	by, err := a.OpsVideoActor(ctx, k, v.ID)
	noErr(t, err)
	sendPieces(t, by, v.ID, clip)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("灯会视频"), Source: app.OpsSourceRef{ID: ownSource(t)},
		Media: []app.OpsMediaIn{{VideoID: v.ID}}})
	noErr(t, err)
	_, err = a.OpsEditPost(ctx, k, p.ID, app.OpsPostPatch{Body: fresh("灯会视频，今晚八点")})
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM posts WHERE id=$1 AND (media->0->>'video')::bigint = $2 AND body LIKE '%八点%'`, p.ID, v.ID); n != 1 {
		t.Fatal("the video is gone")
	}
}

// B54a-3: a comment held for a person comes out after later ones, and the
// keys' inbox still has it.
func TestR13OpsInboxOrder(t *testing.T) {
	a := need(t)
	defer func(d time.Duration) { app.OpsInboxHold = d }(app.OpsInboxHold)
	app.OpsInboxHold = 0
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	mine, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{o.ID}})
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("周末去哪儿"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	say := func(status string) int64 {
		t.Helper()
		c, err := a.AddComment(ctx, eater(t, s), p.ID, app.CommentIn{Body: fresh("去海边")})
		noErr(t, err)
		if status != c.Status {
			_, err = a.DB.Exec(ctx, `UPDATE post_comments SET status=$2, out_no=NULL, out_at=NULL WHERE id=$1`, c.ID, status)
			noErr(t, err)
		}
		return c.ID
	}
	held, later := say("pending"), say("published")
	read := func(since int64) ([]int64, int64) {
		t.Helper()
		l, next, more, err := a.OpsInbox(ctx, mine, since)
		noErr(t, err)
		if more {
			t.Fatal("no more than a page")
		}
		ids := []int64{}
		for _, x := range l {
			ids = append(ids, x.ID)
		}
		return ids, next
	}
	ids, next := read(0)
	if !slices.Equal(ids, []int64{later}) || next <= 0 {
		t.Fatalf("the first read: %v, next %d", ids, next)
	}
	if ids, n := read(next); len(ids) != 0 || n != next {
		t.Fatalf("nothing new: %v, next %d (was %d)", ids, n, next)
	}
	_, err = a.DB.Exec(ctx, `UPDATE post_comments SET status='published' WHERE id=$1`, held)
	noErr(t, err)
	if ids, _ := read(next); !slices.Equal(ids, []int64{held}) {
		t.Fatalf("let out by a person: %v, want %d", ids, held)
	}
	// taken away and let out again: not new a second time
	_, err = a.DB.Exec(ctx, `UPDATE post_comments SET status='folded' WHERE id=$1`, later)
	noErr(t, err)
	_, next = read(next)
	_, err = a.DB.Exec(ctx, `UPDATE post_comments SET status='published' WHERE id=$1`, later)
	noErr(t, err)
	if ids, _ := read(next); len(ids) != 0 {
		t.Fatalf("read before: %v", ids)
	}
	// one just out waits a moment, so that none finished after it is passed over
	app.OpsInboxHold = time.Hour
	if ids, n := read(0); len(ids) != 0 || n != 0 {
		t.Fatalf("just out: %v, next %d", ids, n)
	}
}

// B54a-17: an account answers a comment under its own post, as its inbox
// lists it; not one under another's.
func TestR13OpsAnswersUnderItsOwn(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	two := opsAccount(t, k, plaza, app.OpsAccountIn{})
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("周末去哪儿"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	c, err := a.AddComment(ctx, eater(t, s), p.ID, app.CommentIn{Body: fresh("几点开始")})
	noErr(t, err)
	_, err = a.OpsComment(ctx, k, p.ID, app.OpsCommentIn{AccountID: two.ID, Body: fresh("我也想知道"), ReplyTo: c.ID})
	wantCode(t, err, "OPS_REPLY_RULE")
	_, err = a.OpsComment(ctx, k, p.ID, app.OpsCommentIn{AccountID: o.ID, Body: fresh("晚上七点"), ReplyTo: c.ID})
	noErr(t, err)
}

// B54a-4: a day to come keeps no number of the city's: it is worked out
// when the day comes.
func TestR13OpsCapOfADayToCome(t *testing.T) {
	need(t)
	opsRules(t, opsNoChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	opsPostLater(t, k, o, "下周的活动", 7*24*time.Hour)
	if n := countOf(t, `SELECT count(*) FROM ops_caps WHERE plaza_id=$1 AND day > (now() AT TIME ZONE 'Asia/Manila')::date`, plaza); n != 0 {
		t.Fatalf("days to come kept: %d", n)
	}
}

// B54a-12: who asked for something to come down is answered when it came
// down another way: the key took it down, or the account was closed.
func TestR13OpsTakedownGone(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	opsRules(t, opsNoChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := app.OpsSourceRef{ID: ownSource(t)}
	one, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("这家店的照片"), Source: own})
	noErr(t, err)
	two, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("另一家店"), Source: own})
	noErr(t, err)
	ask := func(in app.OpsTakedownIn) (int64, string) {
		t.Helper()
		in.Reason, in.Body, in.Email = "work", "照片是我拍的，没有授权", word("me")+"@example.com"
		id, err := a.AddOpsTakedown(ctx, 0, "2001:db8::"+wordOf("", 4), in)
		noErr(t, err)
		return id, in.Email
	}
	ofOne, mailOne := ask(app.OpsTakedownIn{Kind: "post", ID: one.ID})
	ofTwo, _ := ask(app.OpsTakedownIn{Kind: "post", ID: two.ID})
	ofIt, _ := ask(app.OpsTakedownIn{Kind: "account", Handle: o.Handle})
	state := func(id int64) string {
		t.Helper()
		var st string
		noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM ops_takedowns WHERE id=$1`, id).Scan(&st))
		return st
	}
	noErr(t, a.OpsDeletePost(ctx, k, one.ID))
	if state(ofOne) != "removed" || state(ofTwo) != "open" || state(ofIt) != "open" {
		t.Fatalf("the key took one down: %s %s %s", state(ofOne), state(ofTwo), state(ofIt))
	}
	if n := countOf(t, `SELECT count(*) FROM jobs WHERE kind='email' AND payload->>'to'=$1`, mailOne); n != 1 {
		t.Fatalf("told by email: %d", n)
	}
	_, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "close", "不做了")
	noErr(t, err)
	if state(ofTwo) != "removed" || state(ofIt) != "removed" {
		t.Fatalf("the account closed: %s %s", state(ofTwo), state(ofIt))
	}
}

// B54a-18: a check says what the writing would refuse of a card.
func TestR13OpsCheckCards(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, opsNoChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	j, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{ValidateOnly: true, Items: []app.OpsPostIn{{As: o.ID, Body: fresh("今天的汇率"),
		Source: app.OpsSourceRef{ID: ownSource(t)}, Cards: []app.OpsCard{{Kind: "fx", Pair: "XTS-PHP"}}}}}, false)
	noErr(t, err)
	runJobs(t)
	l := jobItems(t, k, j.ID, "")
	if len(l) != 1 || l[0].Status == "ok" || l[0].Error == nil {
		t.Fatalf("a currency the page does not show: %+v", l)
	}
}

// B54a-28: following stopped for everyone is stopped for the accounts;
// B54a-22: a chain's stores are one to an account, as to a customer.
func TestR13OpsFollows(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann := eater(t, s)
	followRules(t, `{"paused": true}`)
	_, err := a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, ann), true)
	wantCode(t, err, "FOLLOW_PAUSED")
	_, err = a.OpsFollowStore(ctx, k, o.ID, s.slug, true)
	wantCode(t, err, "FOLLOW_PAUSED")
	followRules(t, `{}`)

	c := newChain(t)
	var b1, b2 int64
	var slug2 string
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, c.branchID).Scan(&b1))
	noErr(t, a.DB.QueryRow(ctx, `SELECT br.id, b.slug FROM brands br JOIN branches b ON b.id = br.branch_id WHERE b.id=$1 AND br.is_main`, c.b2).
		Scan(&b2, &slug2))
	var chain int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chain_brands (merchant_id, name, code, slug) VALUES ($1, $2, $3, $4) RETURNING id`,
		c.mid, word("总部"), brandCode("Z"), uniq("cb")).Scan(&chain))
	tamper(t, `UPDATE brands SET chain_brand_id=$1 WHERE id = ANY($2)`, chain, []int64{b1, b2})
	st, err := a.OpsFollowStore(ctx, k, o.ID, c.slug, true)
	noErr(t, err)
	if !st.Followed {
		t.Fatal("followed")
	}
	_, err = a.OpsFollowStore(ctx, k, o.ID, slug2, true)
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM customer_favorites WHERE customer_id=$1`, o.ID); n != 1 {
		t.Fatalf("the chain is followed once: %d", n)
	}
	st, err = a.OpsFollowStore(ctx, k, o.ID, slug2, false)
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM customer_favorites WHERE customer_id=$1`, o.ID); st.Followed || n != 0 {
		t.Fatalf("let go at another of its stores: %+v, %d", st, n)
	}
}

// B54a-23: a check of a batch says a name twice in it; B54a-14: a pause
// says why once; B54a-26: what a closed account wrote may be written again.
func TestR13OpsAccounts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	opsRules(t, opsNoChecks)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	name := "栏目" + wordOf("", 6)
	l, err := a.OpsCreateAccounts(ctx, k, []app.OpsAccountIn{{Ref: uniq("r"), Name: name, PlazaID: plaza}, {Ref: uniq("r"), Name: name, PlazaID: plaza}}, true)
	noErr(t, err)
	if !l[0].OK || l[1].OK || l[1].Error == nil || l[1].Error.Code != "NAME_TAKEN" {
		t.Fatalf("a name twice: %+v", l)
	}

	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	_, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "pause", "自动暂停：7 天内 3 个人举报")
	noErr(t, err)
	got, err := a.OpsAccountState(ctx, k, nil, o.ID, "pause", "")
	noErr(t, err)
	if got.State != "paused" || got.PauseWhy != "自动暂停：7 天内 3 个人举报" {
		t.Fatalf("why it is paused: %+v", got)
	}
	_, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "resume", "")
	noErr(t, err)

	lic := licensedSource(t, "")
	in := app.OpsPostIn{As: o.ID, Body: fresh("中秋灯会"), Source: app.OpsSourceRef{ID: lic.ID, URL: "https://shangbao.example/" + word("p")}}
	_, err = a.OpsCreatePost(ctx, k, in)
	noErr(t, err)
	o2 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	in.As, in.Body = o2.ID, fresh("中秋灯会")
	_, err = a.OpsCreatePost(ctx, k, in)
	wantCode(t, err, "DUPLICATE")
	_, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "close", "换个名字重做")
	noErr(t, err)
	_, err = a.OpsCreatePost(ctx, k, in)
	noErr(t, err)
}

// B54a-27: the fingerprints go after the year they are looked up for, the
// cities' numbers of old days too.
func TestR13OpsOldRowsGo(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	_, plaza := opsPlace(t)
	was, now := "old-"+word("p"), "new-"+word("p")
	_, err := a.DB.Exec(ctx, `INSERT INTO ops_prints (kind, print, object_kind, object_id, at) VALUES ('url', $1, 'post', 1, now() - interval '370 days'),
		('url', $2, 'post', 1, now() - interval '300 days')`, was, now)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO ops_caps (plaza_id, day, real_avg) VALUES ($1, current_date - 500, 3), ($1, current_date - 1, 4)`, plaza)
	noErr(t, err)
	_, err = a.RollOpsActions(ctx)
	noErr(t, err)
	if countOf(t, `SELECT count(*) FROM ops_prints WHERE print=$1`, was) != 0 || countOf(t, `SELECT count(*) FROM ops_prints WHERE print=$1`, now) != 1 {
		t.Fatal("the prints of a year ago")
	}
	if n := countOf(t, `SELECT count(*) FROM ops_caps WHERE plaza_id=$1`, plaza); n != 1 {
		t.Fatalf("the numbers of old days: %d", n)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM ops_prints WHERE print=$1`, now)
	noErr(t, err)
}

// B54a-20: a key renewed twice in a day: the first still works out its 24
// hours, the one in between stops; one that ended says it ended.
func TestR13OpsRenewTwice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	k, first := opsKey(t, app.OpsKeyInput{})
	_, second, err := a.AdminRenewOpsKey(ctx, admin, k.ID, "password1")
	noErr(t, err)
	until := timeOf(t, `SELECT old_until FROM ops_keys WHERE id=$1`, k.ID)
	_, third, err := a.AdminRenewOpsKey(ctx, admin, k.ID, "password1")
	noErr(t, err)
	for _, token := range []string{first, third} {
		_, err := a.OpsKeyByToken(ctx, token)
		noErr(t, err)
	}
	if _, err := a.OpsKeyByToken(ctx, second); err == nil {
		t.Fatal("the one in between works on")
	}
	if now := timeOf(t, `SELECT old_until FROM ops_keys WHERE id=$1`, k.ID); !now.Equal(until) {
		t.Fatalf("the first's hours: %v, was %v", now, until)
	}
	_, err = a.DB.Exec(ctx, `UPDATE ops_keys SET expires_at = now() - interval '1 minute' WHERE id=$1`, k.ID)
	noErr(t, err)
	_, _, err = a.AdminRenewOpsKey(ctx, admin, k.ID, "password1")
	wantCode(t, err, "KEY_EXPIRED")
}

// F29-4: a key whose account was closed has the rest of it changed.
func TestR13OpsKeyOfAClosedAccount(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	opsRules(t, nil)
	_, plaza := opsPlace(t)
	all, _ := opsKey(t, app.OpsKeyInput{})
	one, two := opsAccount(t, all, plaza, app.OpsAccountIn{}), opsAccount(t, all, plaza, app.OpsAccountIn{})
	gone := opsAccount(t, all, plaza, app.OpsAccountIn{})
	k, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{one.ID, two.ID}})
	for _, id := range []int64{two.ID, gone.ID} {
		_, err := a.OpsAccountState(ctx, nil, &admin, id, "close", "")
		noErr(t, err)
	}
	in := app.OpsKeyInput{Name: uniq("改名"), Perms: k.Perms, AllowedIPs: k.AllowedIPs, AccountIDs: []int64{one.ID, two.ID}, Password: "password1"}
	_, err := a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
	noErr(t, err)
	in.AccountIDs = []int64{one.ID, gone.ID}
	_, err = a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
	wantCode(t, err, "VALIDATION")
}

// B54a-21: a callback given up while a try of it was under way stays so.
func TestR13OpsCallbackGivenUp(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	k, _ := opsKey(t, app.OpsKeyInput{})
	for _, r := range []app.DeliveryResult{{OK: true, Code: 200}, {Code: 500}} {
		var d app.DueOpsCallback
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO ops_callbacks (key_id, type, data) VALUES ($1, 'ops.job.finished', '{}')
			RETURNING id, key_id, type, attempts, created_at`, k.ID).Scan(&d.ID, &d.KeyID, &d.Type, &d.Attempts, &d.CreatedAt))
		noErr(t, a.DropOpsCallback(ctx, d.ID, "地址拿掉了"))
		noErr(t, a.OpsCallbackDone(ctx, d, r))
		if n := countOf(t, `SELECT count(*) FROM ops_callbacks WHERE id=$1 AND status='failed' AND last_error='地址拿掉了'`, d.ID); n != 1 {
			t.Fatalf("given up, and back after %+v", r)
		}
	}
}
