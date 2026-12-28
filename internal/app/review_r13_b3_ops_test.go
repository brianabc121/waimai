package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy): the platform's API and
// the rates.

// B54a-5: a key's webhook address, and letting a paused key work again, ask
// the password again as the rest of a key does; pausing one does not.
func TestR13OpsKeyPasswordAgain(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	k, token := opsKey(t, app.OpsKeyInput{})
	for _, pw := range []string{"", "wrong-one"} {
		if _, _, err := a.AdminSetOpsWebhook(ctx, admin, k.ID, "https://their.example/h", false, pw); err == nil {
			t.Fatalf("the address with password %q", pw)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM ops_keys WHERE id=$1 AND webhook_url = ''`, k.ID); n != 1 {
		t.Fatal("the address was kept")
	}
	_, err := a.AdminOpsKeyAction(ctx, admin, k.ID, "pause", "核对一下", "")
	noErr(t, err)
	if _, err := a.AdminOpsKeyAction(ctx, admin, k.ID, "resume", "", ""); err == nil {
		t.Fatal("resumed with no password")
	}
	_, err = a.OpsKeyByToken(ctx, token)
	wantCode(t, err, "KEY_PAUSED")
	_, err = a.AdminOpsKeyAction(ctx, admin, k.ID, "resume", "", "password1")
	noErr(t, err)
}

// B54a-6: a key that ended does not come back by a change; one that works
// ends 90 days from when it was made or renewed at the latest; not said,
// its end is as it was.
func TestR13OpsKeyEnds(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	k, token := opsKey(t, app.OpsKeyInput{})
	in := app.OpsKeyInput{Name: k.Name, Perms: app.OpsPerms, AllowedIPs: []string{"192.0.2.1"}, Password: "password1"}
	in.Name = uniq("改名")
	got, err := a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
	noErr(t, err)
	if !got.ExpiresAt.Equal(k.ExpiresAt) || got.Name != in.Name {
		t.Fatalf("its end is as it was: %v, was %v", got.ExpiresAt, k.ExpiresAt)
	}
	// made 80 days ago: ten more at most
	_, err = a.DB.Exec(ctx, `UPDATE ops_keys SET created_at = now() - interval '80 days', expires_at = now() + interval '5 days' WHERE id=$1`, k.ID)
	noErr(t, err)
	far, near := time.Now().Add(60*24*time.Hour), time.Now().Add(9*24*time.Hour)
	in.ExpiresAt = &far
	_, err = a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
	wantCode(t, err, "KEY_TOO_LONG")
	in.ExpiresAt = &near
	_, err = a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
	noErr(t, err)
	// renewed: from today again
	_, token, err = a.AdminRenewOpsKey(ctx, admin, k.ID, "password1")
	noErr(t, err)
	in.ExpiresAt = &far
	_, err = a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
	noErr(t, err)
	// ended: changed no more, it does not sign in
	_, err = a.DB.Exec(ctx, `UPDATE ops_keys SET expires_at = now() - interval '1 second' WHERE id=$1`, k.ID)
	noErr(t, err)
	for _, end := range []*time.Time{nil, &near} {
		in.ExpiresAt = end
		_, err = a.AdminUpdateOpsKey(ctx, admin, k.ID, in)
		wantCode(t, err, "KEY_EXPIRED")
	}
	_, err = a.OpsKeyByToken(ctx, token)
	wantCode(t, err, "KEY_EXPIRED")
}

// B54a-29, F29-1: a range of the whole net is no address; "some accounts"
// or "some cities" with none ticked is not "all of them".
func TestR13OpsKeyReach(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	in := func() app.OpsKeyInput {
		return app.OpsKeyInput{Name: uniq("脚本"), Perms: []string{"post"}, AllowedIPs: []string{"192.0.2.1"}, Password: "password1"}
	}
	for _, ip := range []string{"0.0.0.0/0", "::/0", "10.0.0.0/8", "2001::/16", "::ffff:0.0.0.0/96"} {
		x := in()
		x.AllowedIPs = []string{ip}
		_, _, err := a.AdminCreateOpsKey(ctx, admin, x)
		if err == nil || ypCode(t, err) != "VALIDATION" {
			t.Fatalf("%s: %v", ip, err)
		}
	}
	opsKey(t, app.OpsKeyInput{AllowedIPs: []string{"203.0.0.0/16", "2001:db8::/32", "198.51.100.7"}})
	for _, scope := range []string{"some", "city"} {
		x := in()
		x.Scope = scope
		if _, _, err := a.AdminCreateOpsKey(ctx, admin, x); err == nil || ypCode(t, err) != "VALIDATION" {
			t.Fatalf("%s with none ticked: %v", scope, err)
		}
	}
	k, _ := opsKey(t, app.OpsKeyInput{Scope: "all"})
	x := in()
	x.Scope = "some"
	if _, err := a.AdminUpdateOpsKey(ctx, admin, k.ID, x); err == nil || ypCode(t, err) != "VALIDATION" {
		t.Fatalf("changed to some with none ticked: %v", err)
	}
}

// B54a-13: an account a person of the platform paused is not the key's to
// let write again; one the key paused is.
func TestR13OpsAccountPausedByAdmin(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	admin := opsAdmin(t)
	_, err := a.OpsAccountState(ctx, k, nil, o.ID, "pause", "先停一下")
	noErr(t, err)
	_, err = a.OpsAccountState(ctx, k, nil, o.ID, "resume", "")
	noErr(t, err)

	_, err = a.OpsAccountState(ctx, k, nil, o.ID, "pause", "先停一下")
	noErr(t, err)
	got, err := a.OpsAccountState(ctx, nil, &admin, o.ID, "pause", "内容要整改")
	noErr(t, err)
	if !got.ByAdmin || got.PauseWhy != "内容要整改" {
		t.Fatalf("paused by the platform, over the key's own: %+v", got)
	}
	_, err = a.OpsAccountState(ctx, k, nil, o.ID, "resume", "")
	wantCode(t, err, "ACCOUNT_STOPPED")
	// nor does pausing it again make it the key's
	got, err = a.OpsAccountState(ctx, k, nil, o.ID, "pause", "我停的")
	noErr(t, err)
	if got.PauseWhy != "内容要整改" {
		t.Fatalf("the reason first given: %+v", got)
	}
	_, err = a.OpsAccountState(ctx, k, nil, o.ID, "resume", "")
	wantCode(t, err, "ACCOUNT_STOPPED")
	got, err = a.OpsAccountState(ctx, nil, &admin, o.ID, "resume", "")
	noErr(t, err)
	if got.State != "active" || got.ByAdmin {
		t.Fatalf("the platform lets it: %+v", got)
	}
}

// B54a-16: a picture by a link that sends elsewhere is not taken: every hop
// is on the source's own sites (YY43).
func TestR13OpsPictureRedirect(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CheckDay = 20, 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	pic := opsPicture(t)
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/away"):
			http.Redirect(w, r, strings.Replace("http://"+r.Host, "127.0.0.1", "localhost", 1)+"/pic.png", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/near"):
			http.Redirect(w, r, "/pic.png", http.StatusFound)
		default:
			if strings.HasPrefix(r.Host, "localhost") {
				asked++
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pic)
		}
	}))
	t.Cleanup(srv.Close)
	a.ImageLinkLocal = true
	t.Cleanup(func() { a.ImageLinkLocal = false })
	gov, err := a.AdminSaveOpsSource(ctx, opsAdmin(t), 0, app.OpsSourceInput{Name: uniq("旅游局"), Kind: "gov", Uses: "pull", Domains: []string{"127.0.0.1"}})
	noErr(t, err)
	send := func(link string) error {
		_, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("灯会照片"), Source: app.OpsSourceRef{ID: gov.ID, URL: srv.URL},
			Media: []app.OpsMediaIn{{URL: link}}})
		return err
	}
	if err := send(srv.URL + "/away.png"); err == nil || asked != 0 {
		t.Fatalf("a picture of another site, asked %d times: %v", asked, err)
	}
	noErr(t, send(srv.URL+"/near.png"))
}

// B54b-8, B54b-19: with the platform's switch thrown, what is queued waits;
// thrown back, it is written, none refused.
func TestR13OpsSwitchHoldsJobs(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, nil)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	acc := opsAccount(t, k, plaza, app.OpsAccountIn{})
	yp, err := a.OpsCreateJob(ctx, o.k, app.OpsJobIn{Kind: "directory", Entries: []app.OpsYpIn{o.item(nil), o.item(nil)}}, false)
	noErr(t, err)
	posts, err := a.OpsCreateJob(ctx, k, app.OpsJobIn{Items: []app.OpsPostIn{{As: acc.ID, Body: fresh("排队的一条"), Source: app.OpsSourceRef{ID: ownSource(t)}}}}, false)
	noErr(t, err)
	opsRules(t, func(r *app.OpsRules) { r.Off = true })
	run := func() {
		t.Helper()
		for range 4 {
			_, err := a.RunOpsJobs(ctx)
			noErr(t, err)
		}
	}
	run()
	for id, key := range map[int64]*app.OpsKey{yp.ID: o.k, posts.ID: k} {
		j, err := a.OpsJobOf(ctx, key, id)
		noErr(t, err)
		if j.Status == "done" || j.Done != 0 {
			t.Fatalf("written with the switch thrown: %+v", j)
		}
	}
	opsRules(t, func(r *app.OpsRules) { opsNoChecks(r); r.Off = false })
	_, err = a.DB.Exec(ctx, `UPDATE ops_jobs SET locked_until = NULL WHERE id = ANY($1)`, []int64{yp.ID, posts.ID})
	noErr(t, err)
	run()
	for id, key := range map[int64]*app.OpsKey{yp.ID: o.k, posts.ID: k} {
		j, err := a.OpsJobOf(ctx, key, id)
		noErr(t, err)
		if j.Status != "done" || j.Counts["refused"] != 0 || j.Counts["ok"] != j.Total {
			t.Fatalf("written after: %+v", j)
		}
	}
}

// B54b-9: one who opened the account's page and wrote nothing is written to
// first as anyone is: with all that asks for, and counted.
func TestR13OpsFirstToAnEmptyChat(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.ChatDay = 1 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann, bob := eater(t, s), eater(t, s)
	no := false
	_, err := a.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, OpsOK: &no})
	noErr(t, err)
	chat, err := a.StartOpsChat(ctx, ann, o.Handle)
	noErr(t, err)
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handleOf(t, ann), Body: fresh("你好")})
	wantCode(t, err, "OPS_TURNED_OFF")
	_, err = opsSay(t, k, chat.ID, fresh("你好"), false)
	wantCode(t, err, "OPS_TURNED_OFF")

	// bob did not say no: written to, and it was the account that began
	chat, err = a.StartOpsChat(ctx, bob, o.Handle)
	noErr(t, err)
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handleOf(t, bob), Body: fresh("你好")})
	noErr(t, err)
	if countOf(t, `SELECT count(*) FROM ops_chats WHERE thread_id=$1 AND first_by='ops' AND key_id=$2`, chat.ID, k.ID) != 1 {
		t.Fatal("the account wrote first")
	}
	// the account's one of the day is used
	_, err = a.OpsStartChat(ctx, k, app.OpsChatIn{As: o.ID, Handle: handleOf(t, eater(t, s)), Body: fresh("你好")})
	wantCode(t, err, "OPS_LIMIT")
}

// F29-3: a change of the platform's numbers changes what it says and leaves
// the rest, the switch with it, as they are now.
func TestR13OpsRulesOnlyWhatIsSaid(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.ChatDay = 7, 9 })
	_, err := a.AdminChangeOpsRules(ctx, opsAdmin(t), json.RawMessage(`{"off": true}`))
	noErr(t, err)
	r, err := a.AdminChangeOpsRules(ctx, opsAdmin(t), json.RawMessage(`{"post_day": 5}`))
	noErr(t, err)
	if !r.Off || r.PostDay != 5 || r.ChatDay != 9 {
		t.Fatalf("kept: %+v", r)
	}
	if _, err := a.AdminChangeOpsRules(ctx, opsAdmin(t), json.RawMessage(`{"post_day": -1}`)); err == nil {
		t.Fatal("a number out of its range")
	}
}

// B53-5: a list of letters that are no money is no board of its own.
func TestR13FxBoardListKept(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	fxDue(t, a)
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	plain, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH"})
	noErr(t, err)
	for _, list := range []string{"qqq", "zzz,yyy", " , ", strings.Repeat("x", 500)} {
		b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", List: list})
		noErr(t, err)
		if b != plain {
			t.Fatalf("%.20q made a board of its own", list)
		}
	}
	one, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", List: "usd, cny"})
	noErr(t, err)
	two, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", List: "USD,qqq,CNY"})
	noErr(t, err)
	if one == plain || one != two {
		t.Fatal("the same list of money is one board")
	}
}

// B53-6: the alert's address, which carries its key, is not in the log.
func TestR13FxAlertAddressNotLogged(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	var out bytes.Buffer
	was := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(was) })
	gone := httptest.NewServer(http.NotFoundHandler())
	addr := gone.URL
	gone.Close()
	t.Setenv("FX_SOURCE", "url")
	t.Setenv("FX_SOURCE_URL", addr)
	t.Setenv("FX_ALERT_WEBHOOK", addr+"/send?key=hush-hush")
	fxDue(t, a)
	_, _ = a.FxFetchDue(ctx)
	_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET fail_since = now() - interval '7 hours'`)
	noErr(t, err)
	fxDue(t, a)
	_, _ = a.FxFetchDue(ctx)
	if s := out.String(); !strings.Contains(s, "fx alert:") || strings.Contains(s, "hush-hush") {
		t.Fatalf("the log: %q", s)
	}
}
