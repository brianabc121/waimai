package app_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's own API, first batch (docs/OPS_API_DESIGN.md): the ops
// keys, the platform's accounts (运营号), reading the plaza, comments and
// follows as one of them, and the places where they never count.

// opsAdmin is a platform administrator with two steps on, who may make ops keys.
func opsAdmin(t *testing.T) app.AdminActor {
	t.Helper()
	ctx := context.Background()
	noErr(t, testApp.EnsurePlatformAdmin(ctx, "admin-opstest", "password1"))
	var id int64
	noErr(t, testApp.DB.QueryRow(ctx, `UPDATE users SET totp_on_at = coalesce(totp_on_at, now()) WHERE username='admin-opstest' RETURNING id`).Scan(&id))
	return app.AdminActor{ID: id, IP: "203.0.113.9"}
}

// opsKey makes a key of every permission (or those named), working from
// 192.0.2.1 and 127.0.0.1; it is revoked when the test ends.
func opsKey(t *testing.T, in app.OpsKeyInput) (*app.OpsKey, string) {
	t.Helper()
	if in.Name == "" {
		in.Name = uniq("脚本")
	}
	if len(in.Perms) == 0 {
		in.Perms = app.OpsPerms
	}
	if len(in.AllowedIPs) == 0 {
		in.AllowedIPs = []string{"192.0.2.1", "127.0.0.1"}
	}
	in.Password = "password1"
	k, token, err := testApp.AdminCreateOpsKey(context.Background(), opsAdmin(t), in)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, k.ID)
	})
	return k, token
}

// opsRules sets the platform's numbers for a test and puts the defaults back.
func opsRules(t *testing.T, mod func(*app.OpsRules)) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE community_settings SET ops_rules = '{}'`)
	noErr(t, err)
	r, err := testApp.OpsRulesOf(ctx)
	noErr(t, err)
	// the tests write fast: no wait between comments unless one says
	r.CommentGap = 0
	if mod != nil {
		mod(&r)
	}
	_, err = testApp.AdminSaveOpsRules(ctx, opsAdmin(t), r)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE community_settings SET ops_rules = '{}'`)
	})
}

// opsAccount makes an account in a city; it is closed when the test ends,
// so the numbers of the platform are the next test's own.
func opsAccount(t *testing.T, k *app.OpsKey, plazaID int64, in app.OpsAccountIn) *app.OpsAccount {
	t.Helper()
	if in.Ref == "" {
		in.Ref = uniq("ref")
	}
	if in.Name == "" {
		in.Name = "栏目" + wordOf("", 6)
	}
	in.PlazaID = plazaID
	l, err := testApp.OpsCreateAccounts(context.Background(), k, []app.OpsAccountIn{in}, false)
	noErr(t, err)
	if !l[0].OK {
		t.Fatalf("account %q not made: %+v", in.Name, l[0].Error)
	}
	closeOpsAtEnd(t, l[0].Account.ID)
	return l[0].Account
}

func closeOpsAtEnd(t *testing.T, id int64) {
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE customers SET closed_at = coalesce(closed_at, now()), phone = 'closed:' || id
			WHERE id=$1`, id)
	})
}

// opsPlace is a city of the plaza with a store in it.
func opsPlace(t *testing.T) (*store, int64) {
	t.Helper()
	communityRules(t, nil)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	// a city opens with three stores
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	return s, plazaOf(t, s)
}

// Only a platform administrator with two steps on makes a key, typing the
// password again; the key is shown once and kept as an HMAC; it has its
// addresses and at most 90 days; a new one and the old side by side for a
// day; paused, revoked, at most ten.
func TestOpsKeys(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	in := app.OpsKeyInput{Name: "采集脚本", Perms: []string{"feed", "accounts"}, AllowedIPs: []string{"192.0.2.1"}, Password: "password1"}

	// one without two steps: not yet
	noErr(t, a.EnsurePlatformAdmin(ctx, "admin-opsplain", "password1"))
	var plain int64
	noErr(t, a.DB.QueryRow(ctx, `UPDATE users SET totp_on_at = NULL WHERE username='admin-opsplain' RETURNING id`).Scan(&plain))
	_, _, err := a.AdminCreateOpsKey(ctx, app.AdminActor{ID: plain}, in)
	wantCode(t, err, "TWO_STEP_REQUIRED")
	// the password again, and the right one
	bad := in
	bad.Password = ""
	_, _, err = a.AdminCreateOpsKey(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")
	bad.Password = "wrong-one"
	_, _, err = a.AdminCreateOpsKey(ctx, admin, bad)
	if err == nil {
		t.Fatal("a wrong password makes no key")
	}
	// the addresses are a must, 90 days at most, a permission it knows
	bad = in
	bad.AllowedIPs = nil
	_, _, err = a.AdminCreateOpsKey(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")
	bad = in
	far := time.Now().Add(91 * 24 * time.Hour)
	bad.ExpiresAt = &far
	_, _, err = a.AdminCreateOpsKey(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")
	bad = in
	bad.Perms = []string{"orders"}
	_, _, err = a.AdminCreateOpsKey(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")

	k, token := opsKey(t, in)
	if mode, ok := app.OpsKeyShape(token); !ok || mode != a.OpenKeyMode() || !strings.HasPrefix(token, app.OpsKeyPrefix(mode)) {
		t.Fatalf("the key's shape: %q", token)
	}
	if !strings.HasSuffix(k.Hint, token[len(token)-4:]) || k.State != "active" || !k.Can("feed") || k.Can("post") {
		t.Fatalf("the key as kept: %+v", k)
	}
	if d := time.Until(k.ExpiresAt); d < 89*24*time.Hour || d > 90*24*time.Hour+time.Minute {
		t.Fatalf("90 days unless said: %v", d)
	}
	var kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ops_keys WHERE id=$1 AND position($2::bytea in hash) = 0`, k.ID, []byte(token)).Scan(&kept))
	if kept != 1 {
		t.Fatal("the key itself is never kept")
	}
	got, err := a.OpsKeyByToken(ctx, token)
	noErr(t, err)
	if got.ID != k.ID || !got.AllowsIP("192.0.2.1") || got.AllowsIP("198.51.100.7") {
		t.Fatalf("signed in: %+v", got)
	}
	// none of ours: a guess, counted at the door; ours refused: not a guess
	_, err = a.OpsKeyByToken(ctx, app.OpsKeyPrefix(a.OpenKeyMode())+strings.Repeat("a", 40))
	if !app.OpsKeyGuess(err) {
		t.Fatalf("a made-up key: %v", err)
	}
	if n := auditCount(t, "ops_key.created"); n == 0 {
		t.Fatal("making a key is in the platform's record")
	}

	// a new one: both work for a day, then the old one no more
	k2, token2, err := a.AdminRenewOpsKey(ctx, admin, k.ID, "password1")
	noErr(t, err)
	if token2 == token || k2.OldUntil == nil || time.Until(*k2.OldUntil) > 24*time.Hour+time.Minute {
		t.Fatalf("renewed: %+v", k2)
	}
	for _, tok := range []string{token, token2} {
		_, err = a.OpsKeyByToken(ctx, tok)
		noErr(t, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE ops_keys SET old_until = now() - interval '1 second' WHERE id=$1`, k.ID)
	noErr(t, err)
	_, err = a.OpsKeyByToken(ctx, token)
	wantCode(t, err, "KEY_INVALID")

	// paused, then on again; revoked for good, and the old key with it
	_, err = a.AdminOpsKeyAction(ctx, admin, k.ID, "pause", "", "")
	wantCode(t, err, "VALIDATION")
	_, err = a.AdminOpsKeyAction(ctx, admin, k.ID, "pause", "核对一下", "")
	noErr(t, err)
	_, err = a.OpsKeyByToken(ctx, token2)
	wantCode(t, err, "KEY_PAUSED")
	if app.OpsKeyGuess(err) {
		t.Fatal("a paused key of ours is no guess")
	}
	var kr *app.OpsKeyRefusal
	if !errors.As(err, &kr) || kr.KeyID != k.ID {
		t.Fatalf("the refusal names the key: %v", err)
	}
	_, err = a.AdminOpsKeyAction(ctx, admin, k.ID, "resume", "", "password1")
	noErr(t, err)
	_, err = a.OpsKeyByToken(ctx, token2)
	noErr(t, err)
	_, err = a.AdminOpsKeyAction(ctx, admin, k.ID, "revoke", "不用了", "")
	wantCode(t, err, "VALIDATION")
	_, err = a.AdminOpsKeyAction(ctx, admin, k.ID, "revoke", "不用了", "password1")
	noErr(t, err)
	for _, tok := range []string{token, token2} {
		_, err = a.OpsKeyByToken(ctx, tok)
		wantCode(t, err, "KEY_REVOKED")
	}

	// expired
	k3, token3 := opsKey(t, app.OpsKeyInput{})
	_, err = a.DB.Exec(ctx, `UPDATE ops_keys SET expires_at = now() - interval '1 second' WHERE id=$1`, k3.ID)
	noErr(t, err)
	_, err = a.OpsKeyByToken(ctx, token3)
	wantCode(t, err, "KEY_EXPIRED")

	// at most ten at work
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ops_keys WHERE revoked_at IS NULL AND expires_at > now()`).Scan(&n))
	for ; n < app.OpsKeyMax; n++ {
		opsKey(t, app.OpsKeyInput{})
	}
	_, _, err = a.AdminCreateOpsKey(ctx, admin, in)
	wantCode(t, err, "KEY_LIMIT")
}

// Accounts are made a hundred at a time, each on its own; validate_only
// makes none; a ref made before answers what it made; names that pass for
// a person, the officials or a store are refused; at most so many in a city.
func TestOpsAccounts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.CityMax = 2 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})

	name1, name2 := "美食"+wordOf("", 5), "探店"+wordOf("", 5)
	batch := []app.OpsAccountIn{
		{Ref: "a-1", Name: name1, PlazaID: plaza, Intro: "每天找一家好店"},
		{Ref: "a-2", Name: "官方小助手", PlazaID: plaza},
		{Ref: "a-3", Name: "小王", PlazaID: plaza},
		{Ref: "a-4", Name: name2, PlazaID: plaza, Label: "profile", LabelText: "河马小编"},
		{Ref: "a-5", Name: "城市" + wordOf("", 5), PlazaID: plaza, LabelText: "官方"},
		{Ref: "a-6", Name: "城市" + wordOf("", 5), PlazaID: plaza},
	}
	l, err := a.OpsCreateAccounts(ctx, k, batch, true)
	noErr(t, err)
	want := []string{"", "NAME_RULE", "NAME_RULE", "", "LABEL_RULE", "ACCOUNT_LIMIT"}
	for i, r := range l {
		code := ""
		if r.Error != nil {
			code = r.Error.Code
		}
		if code != want[i] || r.OK != (code == "") {
			t.Fatalf("checked %s: %+v %+v, want %q", r.Ref, r, r.Error, want[i])
		}
	}
	var made int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customers WHERE ops_key_id=$1`, k.ID).Scan(&made))
	if made != 0 {
		t.Fatal("validate_only makes nothing")
	}
	// the same ref twice in a batch is the script's mistake
	_, err = a.OpsCreateAccounts(ctx, k, []app.OpsAccountIn{{Ref: "x"}, {Ref: "x"}}, false)
	wantCode(t, err, "VALIDATION")

	l, err = a.OpsCreateAccounts(ctx, k, batch, false)
	noErr(t, err)
	for _, r := range l {
		if r.OK {
			closeOpsAtEnd(t, r.Account.ID)
		}
	}
	if !l[0].OK || !l[3].OK || l[5].OK || l[5].Error.Code != "ACCOUNT_LIMIT" {
		t.Fatalf("made: %+v / %+v / %+v", l[0], l[3], l[5].Error)
	}
	one, two := l[0].Account, l[3].Account
	if one.Label != "everywhere" || one.LabelText != "平台运营" || two.Label != "profile" || two.LabelText != "河马小编" ||
		one.Handle == "" || one.State != "active" || one.PlazaID != plaza {
		t.Fatalf("the two accounts: %+v %+v", one, two)
	}
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, one.ID).Scan(&phone))
	if phone != "ops:"+strconv.FormatInt(one.ID, 10) {
		t.Fatalf("an account has no phone: %q", phone)
	}
	// again: what was made, not a second one
	l, err = a.OpsCreateAccounts(ctx, k, batch[:1], false)
	noErr(t, err)
	if !l[0].OK || !l[0].Existing || l[0].Account.ID != one.ID {
		t.Fatalf("the same ref: %+v", l[0])
	}
	// the same name under another ref; a name like a store's
	_, err = a.OpsCreateAccounts(ctx, k, []app.OpsAccountIn{{Ref: "b-1", Name: name1, PlazaID: plaza}}, true)
	noErr(t, err)
	l, _ = a.OpsCreateAccounts(ctx, k, []app.OpsAccountIn{{Ref: "b-1", Name: name1, PlazaID: plaza}}, true)
	if l[0].Error == nil || l[0].Error.Code != "NAME_TAKEN" {
		t.Fatalf("a name taken: %+v", l[0])
	}
	// the key's accounts and one; a key of other cities reaches none of them
	list, _, err := a.OpsAccounts(ctx, k, app.OpsAccountFilter{PlazaID: plaza})
	noErr(t, err)
	if len(list) != 2 {
		t.Fatalf("the city's accounts: %d", len(list))
	}
	_, plaza2 := opsPlace(t)
	other, _ := opsKey(t, app.OpsKeyInput{PlazaIDs: []int64{plaza2}})
	_, err = a.OpsAccountOf(ctx, other, one.ID)
	wantCode(t, err, "ACCOUNT_NOT_FOUND")
	// a key of some accounts makes none
	mine, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{one.ID}})
	l, err = a.OpsCreateAccounts(ctx, mine, []app.OpsAccountIn{{Ref: "c-1", Name: "城市" + wordOf("", 5), PlazaID: plaza}}, true)
	noErr(t, err)
	if l[0].Error == nil || l[0].Error.Code != "PLAZA_NOT_ALLOWED" {
		t.Fatalf("a key of one account: %+v", l[0])
	}

	// a new name once in 30 days; the old one shows a while
	newName := "吃货" + wordOf("", 5)
	o, err := a.OpsPatchAccount(ctx, mine, nil, one.ID, app.OpsAccountPatch{Name: &newName})
	noErr(t, err)
	if o.Name != newName || o.OldName != name1 {
		t.Fatalf("renamed: %+v", o)
	}
	again := "吃货" + wordOf("", 5)
	_, err = a.OpsPatchAccount(ctx, mine, nil, one.ID, app.OpsAccountPatch{Name: &again})
	wantCode(t, err, "NAME_TOO_SOON")
	// the back office changes the label
	only := "profile"
	o, err = a.OpsPatchAccount(ctx, nil, &app.AdminActor{ID: opsAdmin(t).ID}, one.ID, app.OpsAccountPatch{Label: &only})
	noErr(t, err)
	if o.Label != "profile" {
		t.Fatalf("label: %+v", o)
	}

	// paused: it writes nothing; again on; closed
	o, err = a.OpsAccountState(ctx, k, nil, two.ID, "pause", "看一下")
	noErr(t, err)
	if o.State != "paused" {
		t.Fatalf("paused: %+v", o)
	}
	_, err = a.OpsFollowStore(ctx, k, two.ID, s.slug, true)
	wantCode(t, err, "ACCOUNT_PAUSED")
	_, err = a.OpsAccountState(ctx, k, nil, two.ID, "resume", "")
	noErr(t, err)
	o, err = a.OpsAccountState(ctx, k, nil, two.ID, "close", "")
	noErr(t, err)
	if o.State != "closed" {
		t.Fatalf("closed: %+v", o)
	}
	_, err = a.OpsFollowStore(ctx, k, two.ID, s.slug, true)
	wantCode(t, err, "ACCOUNT_CLOSED")

	// what the key did is in its record
	acts, _, err := a.AdminOpsActions(ctx, app.OpsActionFilter{KeyID: k.ID})
	noErr(t, err)
	seen := map[string]bool{}
	for _, x := range acts {
		seen[x.Action] = true
	}
	for _, w := range []string{"account.create", "account.pause", "account.resume", "account.close"} {
		if !seen[w] {
			t.Fatalf("%s not in the record: %v", w, seen)
		}
	}
}

// An account signs in nowhere: a session of one, however made, is refused
// on every page of the customers (YY11, YY15).
func TestOpsAccountSignsInNowhere(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	token := uniq("sess")
	_, err := a.DB.Exec(ctx, `INSERT INTO customer_sessions (token_hash, phone, customer_id, expires_at) VALUES ($1, $2, $3, now() + interval '1 day')`,
		app.HashTokenOf(token), "+639170000000", o.ID)
	noErr(t, err)
	_, err = a.CustomerBySession(ctx, token)
	wantCode(t, err, "OPS_NOT_ALLOWED")
}

// Comments as an account (YY27–YY33): one of its own under a post and so
// many of all the accounts'; answers only to one who answered it; not under
// the post of one who said no; so many a day; the store takes one down; the
// key takes it back; the answers come to the inbox.
func TestOpsComment(t *testing.T) {
	defer func(d time.Duration) { app.OpsInboxHold = d }(app.OpsInboxHold)
	app.OpsInboxHold = 0
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.CommentPost = 2 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	one := opsAccount(t, k, plaza, app.OpsAccountIn{})
	two := opsAccount(t, k, plaza, app.OpsAccountIn{})
	three := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann, bob := eater(t, s), eater(t, s)
	post := storePost(t, s, fresh("新品上市"))

	c1, err := a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: one.ID, Body: fresh("看起来不错，周末去试试")})
	noErr(t, err)
	if c1.Status != "published" {
		t.Fatalf("an account's comment is not held: %+v", c1)
	}
	_, err = a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: one.ID, Body: fresh("再来一条")})
	wantCode(t, err, "OPS_ONE_HERE")
	_, err = a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: two.ID, Body: fresh("收藏了")})
	noErr(t, err)
	_, err = a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: three.ID, Body: fresh("我也来")})
	wantCode(t, err, "OPS_ENOUGH_HERE")

	// below the comments: only to one who answered it
	annC, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: fresh("我上周去过")})
	noErr(t, err)
	_, err = a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: one.ID, Body: fresh("好吃吗"), ReplyTo: annC.ID})
	wantCode(t, err, "OPS_REPLY_RULE")
	bobC, err := a.AddComment(ctx, bob, post, app.CommentIn{Body: fresh("真的吗"), ReplyTo: c1.ID})
	noErr(t, err)
	r1, err := a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: one.ID, Body: fresh("是的，下周还有活动"), ReplyTo: bobC.ID})
	noErr(t, err)

	// the answer is in the key's inbox; its own words are not
	items, _, _, err := a.OpsInbox(ctx, k, 0)
	noErr(t, err)
	var got []int64
	for _, x := range items {
		if x.AccountID == one.ID {
			got = append(got, x.ID)
		}
	}
	if len(got) != 1 || got[0] != bobC.ID {
		t.Fatalf("the inbox of the account: %v (bob %d)", got, bobC.ID)
	}

	// ann says no to the platform's accounts: not under her posts
	no := false
	_, err = a.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, OpsOK: &no})
	noErr(t, err)
	annPost, err := customerPost(t, ann, s, fresh("今天的午饭"))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='published' WHERE id=$1`, annPost.ID)
	noErr(t, err)
	_, err = a.OpsComment(ctx, k, annPost.ID, app.OpsCommentIn{AccountID: three.ID, Body: fresh("看着好香")})
	wantCode(t, err, "OPS_TURNED_OFF")

	// so many a day
	opsRules(t, func(r *app.OpsRules) { r.CommentDay = 2 })
	other := storePost(t, s, fresh("第二条"))
	_, err = a.OpsComment(ctx, k, other, app.OpsCommentIn{AccountID: one.ID, Body: fresh("这个也想吃")})
	wantCode(t, err, "OPS_LIMIT")
	// and not too soon after the last
	opsRules(t, func(r *app.OpsRules) { r.CommentGap = 600 })
	_, err = a.OpsComment(ctx, k, other, app.OpsCommentIn{AccountID: two.ID, Body: fresh("这个也想吃")})
	wantCode(t, err, "TOO_SOON")
	opsRules(t, nil)

	// the store takes one down under its post; the key takes back its own
	noErr(t, a.DeleteStoreComment(ctx, s.branchID, r1.ID))
	if st := postStatus(t, "comment", r1.ID); st == "published" {
		t.Fatalf("the store took it down: %s", st)
	}
	noErr(t, a.OpsDeleteComment(ctx, k, c1.ID))
	if st := postStatus(t, "comment", c1.ID); st == "published" {
		t.Fatalf("taken back: %s", st)
	}
	wantCode(t, a.OpsDeleteComment(ctx, k, annC.ID), "COMMENT_NOT_FOUND")

	// the key reads the post as a customer and sees who wrote what
	p, err := a.OpsPostOf(ctx, k, post, 0, "zh")
	noErr(t, err)
	if p.AuthorKind != "brand" || !p.OpsCommented {
		t.Fatalf("the post as the key reads it: %s %v", p.AuthorKind, p.OpsCommented)
	}
	feed, err := a.OpsFeed(ctx, k, plaza, one.ID, "latest", 0, "zh")
	noErr(t, err)
	_ = feed
	_, err = a.OpsFeed(ctx, k, plaza, 0, "sideways", 0, "zh")
	wantCode(t, err, "VALIDATION")
}

// Following as an account (YY17): no one's count of followers grows; one
// who took it off is not followed again for 90 days; one who says no loses
// its follows; so many a day; a store's followers neither.
func TestOpsFollow(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.FollowDay = 2 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann, bob, cat := eater(t, s), eater(t, s), eater(t, s)

	st, err := a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, ann), true)
	noErr(t, err)
	if !st.Followed {
		t.Fatal("followed")
	}
	wantNumbers(t, "ann is not counted a follower more", ann, 0, 0)
	st, err = a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, ann), true)
	noErr(t, err)
	if !st.Followed {
		t.Fatal("twice is once")
	}
	follows, _, err := a.OpsFollows(ctx, k, o.ID, 0)
	noErr(t, err)
	if len(follows) != 1 {
		t.Fatalf("whom it follows: %+v", follows)
	}

	// bob takes it off: not again for 90 days
	_, err = a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, bob), true)
	noErr(t, err)
	noErr(t, a.RemoveFan(ctx, bob, o.Handle))
	_, err = a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, bob), true)
	wantCode(t, err, "OPS_REMOVED")

	// so many a day
	_, err = a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, cat), true)
	wantCode(t, err, "OPS_LIMIT")
	opsRules(t, nil)

	// cat says no: not followed; ann says no: her follow by the account goes
	no := false
	_, err = a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, OpsOK: &no})
	noErr(t, err)
	_, err = a.OpsFollowPerson(ctx, k, o.ID, handleOf(t, cat), true)
	wantCode(t, err, "OPS_TURNED_OFF")
	_, err = a.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, OpsOK: &no})
	noErr(t, err)
	follows, _, err = a.OpsFollows(ctx, k, o.ID, 0)
	noErr(t, err)
	if len(follows) != 0 {
		t.Fatalf("ann said no: %+v", follows)
	}
	pv, err := a.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true})
	noErr(t, err)
	if pv.OpsOK == nil || *pv.OpsOK {
		t.Fatalf("left out of a change, it stays: %+v", pv.OpsOK)
	}

	// a store: followed, and its followers the same
	var before int
	noErr(t, a.DB.QueryRow(ctx, `SELECT followers FROM brands WHERE branch_id=$1 ORDER BY id LIMIT 1`, s.branchID).Scan(&before))
	st, err = a.OpsFollowStore(ctx, k, o.ID, s.slug, true)
	noErr(t, err)
	var after int
	noErr(t, a.DB.QueryRow(ctx, `SELECT followers FROM brands WHERE branch_id=$1 ORDER BY id LIMIT 1`, s.branchID).Scan(&after))
	if !st.Followed || after != before {
		t.Fatalf("a store followed by an account: %v, %d → %d", st.Followed, before, after)
	}
	st, err = a.OpsFollowStore(ctx, k, o.ID, s.slug, false)
	noErr(t, err)
	if st.Followed {
		t.Fatal("let go")
	}
}

// Where an account shows (YY12, YY14): its label on its words where the
// platform says, and on its page and card whatever it says.
func TestOpsLabelFloor(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	every := opsAccount(t, k, plaza, app.OpsAccountIn{Intro: "每周探一家店"})
	quiet := opsAccount(t, k, plaza, app.OpsAccountIn{Label: "profile", LabelText: "河马编辑部"})
	post := storePost(t, s, fresh("开业啦"))
	for _, o := range []*app.OpsAccount{every, quiet} {
		_, err := a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: o.ID, Body: fresh("恭喜开业")})
		noErr(t, err)
	}
	p, err := a.PostDetail(ctx, app.PostViewer{Lang: "zh"}, post)
	noErr(t, err)
	tags := map[string]*app.OpsTag{}
	for _, c := range p.Shown {
		tags[c.Author.Name] = c.Author.Ops
	}
	if g := tags[every.Name]; g == nil || g.Label != "everywhere" || g.Text != "平台运营" {
		t.Fatalf("the label where it writes: %+v", g)
	}
	if g := tags[quiet.Name]; g == nil || g.Label != "profile" || g.Text != "河马编辑部" {
		t.Fatalf("the quiet one is still known for one: %+v", g)
	}
	// its page and card always say it is the platform's
	for _, o := range []*app.OpsAccount{every, quiet} {
		page, err := a.PersonPageOf(ctx, app.PostViewer{}, o.Handle, 0)
		noErr(t, err)
		if page.Ops == nil || page.Ops.Team != app.OpsTeam {
			t.Fatalf("the page of %s: %+v", o.Name, page.Ops)
		}
		card, err := a.PersonCardOf(ctx, app.PostViewer{}, o.Handle, 0)
		noErr(t, err)
		if card.Ops == nil || card.Ops.Label != o.Label {
			t.Fatalf("the card of %s: %+v", o.Name, card.Ops)
		}
	}
}

// What an account does counts nowhere (YY16): not in the store's numbers
// of the week, not in the overview of the community.
func TestOpsNeverCounts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann := eater(t, s)
	post := storePost(t, s, fresh("限时折扣"))
	numbers := func() (week, month int) {
		t.Helper()
		l, err := a.StorePosts(ctx, s.branchID, 0, nil, "", 0)
		noErr(t, err)
		ov, err := a.CommunityOverview(ctx, "")
		noErr(t, err)
		return l.Week.Comments, ov.Counts.Comments
	}
	week0, month0 := numbers()
	_, err := a.OpsComment(ctx, k, post, app.OpsCommentIn{AccountID: o.ID, Body: fresh("已经收藏")})
	noErr(t, err)
	if week, month := numbers(); week != week0 || month != month0 {
		t.Fatalf("an account's comment counted: week %d → %d, month %d → %d", week0, week, month0, month)
	}
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: fresh("我也想去")})
	noErr(t, err)
	if week, month := numbers(); week != week0+1 || month != month0+1 {
		t.Fatalf("a customer's comment counts: week %d → %d, month %d → %d", week0, week, month0, month)
	}
}

// fresh is words no earlier run wrote: the same words again are held as a copy.
func fresh(s string) string { return s + " " + word("w") }
