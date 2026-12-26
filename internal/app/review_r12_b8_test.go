package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), batch 8: what is not
// about money (docs/reviews/R12-d70f746.md §7.8).

// M3-1: a store's own markup or rounding on a delivery platform is a change
// of its catalog there: the platform is told, once.
func TestReviewR12B8MarkupIsToldToThePlatform(t *testing.T) {
	f := newPushStore(t, "auto")
	p := f.listen(t, "auto")
	ctx, a := context.Background(), testApp
	told := func(step string) string {
		t.Helper()
		// what changed half a minute ago is told
		_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET catalog_changed_at = now() - interval '31 seconds'
			WHERE partner_id = $1 AND shop_ref = $2`, p.ID, f.shop)
		noErr(t, err)
		mark := lastCallback(callbacksOf(t, p.ID, 0))
		_, err = a.PartnerCatalogDue(ctx)
		noErr(t, err)
		got := cbTypes(callbacksOf(t, p.ID, mark))
		_, err = a.DB.Exec(ctx, `UPDATE partner_callbacks SET status = 'ok' WHERE partner_id = $1 AND status = 'pending'`, p.ID)
		noErr(t, err)
		return got
	}
	told("whatever changed before")
	if got := told("nothing since"); got != "" {
		t.Fatalf("nothing changed: %s", got)
	}
	for _, set := range []string{"markup_bp = 2500", "round_step = 500"} {
		_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET `+set+` WHERE partner_id = $1 AND shop_ref = $2`, p.ID, f.shop)
		noErr(t, err)
		if got := told(set); got != "catalog.changed" {
			t.Fatalf("%s: the platform was told %q", set, got)
		}
		if got := told("again"); got != "" {
			t.Fatalf("%s told twice: %s", set, got)
		}
	}
	// 00371's part stays: turned off, the platform hears of the store
	mark := lastCallback(callbacksOf(t, p.ID, 0))
	_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET enabled = NOT enabled WHERE partner_id = $1 AND shop_ref = $2`, p.ID, f.shop)
	noErr(t, err)
	if got := cbTypes(callbacksOf(t, p.ID, mark)); got != "store.status_changed" {
		t.Fatalf("turned off: %s", got)
	}
}

// M3-8: a store that takes its rider off a pushed order it delivers itself
// tells the platform, whose customer sees that rider's name; an order that
// came back has said so already.
func TestReviewR12B8RiderTakenOffIsTold(t *testing.T) {
	f := newPushStore(t, "auto")
	p := f.listen(t, "auto")
	ctx, a := context.Background(), testApp
	f.storeDelivers(t)
	no := uniq("KN-")
	r, err := a.PushOrder(ctx, p, f.kfs9(no), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "推单（商家配送）", id)
	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	_, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	seen := lastCallback(callbacksOf(t, p.ID, 0))
	_, err = a.UnassignRider(ctx, id, f.s.staff)
	noErr(t, err)
	told := callbacksOf(t, p.ID, seen)
	if cbTypes(told) != "delivery.unassigned" || told[0].data["platform_order_no"] != no || told[0].object != id {
		t.Fatalf("the rider taken off: %s %+v", cbTypes(told), told)
	}
	// the platform reads it as one of the types it is told of
	raw, err := a.PartnerCallbackMessage(ctx, p, takeOne(t, p.ID, "delivery.unassigned"))
	noErr(t, err)
	if !strings.Contains(string(raw), `"type":"delivery.unassigned"`) || strings.Contains(string(raw), "rider_name") {
		t.Fatalf("what is sent: %s", raw)
	}
	seen = lastCallback(told)
	_, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	if got := cbTypes(callbacksOf(t, p.ID, seen)); got != "delivery.assigned" {
		t.Fatalf("given out again: %s", got)
	}
	checked(t, "骑手撤下再派", id)
}

func takeOne(t *testing.T, partnerID int64, typ string) app.DueCallback {
	t.Helper()
	for _, c := range takeMine(t, partnerID) {
		if c.Type == typ {
			return c
		}
	}
	t.Fatalf("no %s waits to be sent", typ)
	return app.DueCallback{}
}

// B28a…B32-1: an application to open a store and a message from the website
// say how to reach whoever sent it.
func TestReviewR12B8ApplicationNeedsAPhone(t *testing.T) {
	ctx, a := context.Background(), testApp
	need(t)
	for _, ph := range []string{"", "  "} {
		_, err := a.SubmitLead(ctx, app.LeadInput{StoreName: "河马小馆", ContactName: "陈先生", CountryCode: "MY", Country: "Malaysia", Phone: ph,
			City: "Kuala Lumpur", StoreType: "full", StoreCount: "1", Agree: true})
		wantCode(t, err, "PHONE_EMPTY")
		cust, _ := customer(t)
		_, err = a.SubmitApplication(ctx, cust, app.ApplicationInput{StoreName: "河马小馆", ContactName: "陈先生", Phone: ph, City: "Makati"})
		wantCode(t, err, "PHONE_EMPTY")
	}
}

// B28a…B32-9 was "a post is pushed further by hand only while posts go
// further": the switch it guarded is gone (brian, 2026-12-26), posts always
// go further, so the platform's hand always takes one where it says, and
// the record says so.
func TestReviewR12B8PushedFurtherByHand(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	_, s, writer := heatCity(t)
	reachOn(t, nil)
	post, err := customerPost(t, writer, s, "排队三小时的烧鹅 "+word("r"))
	noErr(t, err)
	noErr(t, a.SetPostReach(ctx, adminActor(t), post.ID, app.ReachIn{Do: "manual", Km: 300, Days: 3}))
	if r := reachOf(t, post.ID); r.km != 300 {
		t.Fatalf("pushed 300 km by hand: %+v", r)
	}
	if l := heatLogs(t, post.ID); len(l) == 0 {
		t.Fatal("pushed by hand, nothing written down")
	}
	// keeping one where it is works as well
	noErr(t, a.SetPostReach(ctx, adminActor(t), post.ID, app.ReachIn{Do: "local", Note: "只在本城"}))
	if r := reachOf(t, post.ID); r.km != 0 {
		t.Fatalf("kept in its city: %+v", r)
	}
}

// B28a…B32-11: the search engines that take IndexNow hear of a meetup that
// is new, called off or changed, in the language it is written in; not of a
// sign-up, not of one for its link only or at a home, and not under its
// post's address, which is never listed.
func TestReviewR12B8MeetupsToldToSearchEngines(t *testing.T) {
	need(t)
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	c := newMeetupCity(t)
	host := meetupHost(t)
	open, err := c.start(t, host, nil)
	noErr(t, err)
	link, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) { in.Audience, in.ToFeed = "link", false })
	noErr(t, err)
	home, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) {
		in.Title, in.Category = "家里桌游夜 "+wordOf("h", 5), "hobby"
		in.PlaceKind, in.PlaceName, in.PlaceLine = "private", "我家", "Unit 12B, 5 Rizal St"
	})
	noErr(t, err)
	var told map[string]int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var v struct {
			URLs []string `json:"urlList"`
		}
		_ = json.Unmarshal(b, &v)
		for _, x := range v.URLs {
			told[x]++
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	was := app.IndexNowURL
	app.IndexNowURL = srv.URL + "/indexnow"
	t.Cleanup(func() { app.IndexNowURL = was })
	// what was marked as changed is two minutes old; what was not, an hour
	run := func() map[string]int {
		t.Helper()
		told = map[string]int{}
		for _, table := range []string{"meetups", "posts"} {
			_, err := a.DB.Exec(ctx, `UPDATE `+table+` SET seo_at = now() - CASE WHEN seo_at > now() - interval '1 minute' THEN interval '2 minutes'
				ELSE interval '1 hour' END WHERE id = ANY ($1)`, map[string][]int64{"meetups": {open.ID, link.ID, home.ID},
				"posts": postsOfMeetups(t, open.ID, link.ID, home.ID)}[table])
			noErr(t, err)
		}
		_, err := a.DB.Exec(ctx, `INSERT INTO seo_notify_state (kind, cursor_at) VALUES ('indexnow', now() - interval '3 minutes')
			ON CONFLICT (kind) DO UPDATE SET cursor_at = EXCLUDED.cursor_at, cursor_id = EXCLUDED.cursor_id`)
		noErr(t, err)
		_, err = a.SEONotify(ctx)
		noErr(t, err)
		return told
	}
	has := func(m map[string]int, word string) bool {
		for u := range m {
			if strings.Contains(u, word) {
				return true
			}
		}
		return false
	}
	got := run()
	if !has(got, "/events/"+open.Code) {
		t.Fatalf("a new meetup for everyone was not told: %v", got)
	}
	if has(got, link.Code) || has(got, home.Code) {
		t.Fatalf("told of a meetup by its link only, or of one at a home: %v", got)
	}
	for _, id := range postsOfMeetups(t, open.ID) {
		if has(got, fmt.Sprintf("/p/%d", id)) {
			t.Fatalf("told of the meetup's post, which is never listed: %v", got)
		}
	}
	// a sign-up changes nothing search engines read
	guest := old(t)
	_, err = a.JoinMeetup(ctx, guest, open.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if got = run(); has(got, open.Code) {
		t.Fatalf("a sign-up was told: %v", got)
	}
	noErr(t, a.CancelMeetup(ctx, host, open.ID, "下雨了，改天再约"))
	if got = run(); !has(got, "/events/"+open.Code) {
		t.Fatalf("called off, and not told: %v", got)
	}
}

func postsOfMeetups(t *testing.T, ids ...int64) []int64 {
	t.Helper()
	var out []int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT coalesce(array_agg(post_id), '{}') FROM meetups WHERE id = ANY ($1) AND post_id IS NOT NULL`, ids).Scan(&out))
	return out
}

// B33-5: the forms and the host's page of a meetup are no pages for search
// engines, in any language; the meetups are.
func TestReviewR12B8MeetupFormsAreNotListed(t *testing.T) {
	for _, path := range []string{"/events/new", "/th/events/new", "/events/7QH3KXVN/edit", "/zh-Hant/events/7QH3KXVN/manage"} {
		if !app.PrivatePage(path) {
			t.Errorf("%s may be listed", path)
		}
	}
	for _, path := range []string{"/events", "/events/7QH3KXVN", "/events/ph/makati", "/th/events/7QH3KXVN"} {
		if app.PrivatePage(path) {
			t.Errorf("%s may not be listed", path)
		}
	}
	need(t)
	txt, err := seoApp(t).Robots(context.Background(), "order.test", "https://order.test")
	noErr(t, err)
	for _, want := range []string{"Disallow: /events/new\n", "Disallow: /events/*/edit\n", "Disallow: /th/events/*/manage\n"} {
		if !strings.Contains(txt, want) {
			t.Errorf("robots.txt lacks %q", want)
		}
	}
}

// B33-10: a space around ADMIN_USERNAME: the account is the one the next
// steps and the sign-in look for.
func TestReviewR12B8AdminNameWithSpaces(t *testing.T) {
	ctx, a := context.Background(), testApp
	need(t)
	name := uniq("Boss")
	noErr(t, a.EnsurePlatformAdmin(ctx, " "+name+" ", "password1"))
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password2"))
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM users WHERE trim(username) = lower($1)`, name).Scan(&n))
	if n != 1 || platformSignIn(t, name, "password2") == nil {
		t.Fatalf("%d accounts for one name", n)
	}
}
