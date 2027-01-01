package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"
)

// docs/PERFORMANCE_DESIGN.md P15: the numbers in the back office's menu come
// in one answer, each person getting only those of the pages they may open.
func TestStoreBadges(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d/badges", f.branchID)
	const all = "?parts=chat,groups,checklists,requests,mine,comments,meetups,hires,yp"

	b := owner.want(200, "", "GET", base+all, nil)
	for _, p := range []string{"chat", "groups", "checklists", "requests", "mine", "comments", "meetups", "hires", "yp"} {
		if _, ok := b[p]; !ok {
			t.Errorf("the owner's %s is missing: %v", p, b)
		}
	}
	if len(b) != 9 {
		t.Errorf("the owner's: %v", b)
	}
	// only what was asked for, and an unknown name is no error
	if b = owner.want(200, "", "GET", base+"?parts=hires,nothing", nil); len(b) != 1 || b["hires"] != 0.0 {
		t.Errorf("one part: %v", b)
	}
	if b = owner.want(200, "", "GET", base, nil); len(b) != 0 {
		t.Errorf("nothing asked: %v", b)
	}

	// a customer writes and someone applies: the numbers follow
	cust := verifiedCustomer(t)
	cust.want(200, "", "GET", "/customer/session", nil)
	var cid int64
	if err := a.DB.QueryRow(ctx, `SELECT max(id) FROM customers`).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_threads (branch_id, customer_id, store_unread, last_at) VALUES ($1, $2, 3, now())`, f.branchID, cid); err != nil {
		t.Fatal(err)
	}
	list := desk.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/chats?unread=1", f.branchID), nil)
	chat := desk.want(200, "", "GET", base+all, nil)["chat"].(map[string]any)
	if chat["unread"] != 3.0 || chat["unread"] != list["unread"] || chat["support_unread"] != list["support_unread"] {
		t.Errorf("chats: %v, the messages page says %v", chat, list["unread"])
	}

	// the kitchen may not read chats, posts or applications: they are left out,
	// and their own checklists and requests still come
	b = kitchen.want(200, "", "GET", base+all, nil)
	for _, p := range []string{"chat", "groups", "checklists", "comments", "meetups", "hires", "yp"} {
		if v, ok := b[p]; ok {
			t.Errorf("the kitchen got %s: %v", p, v)
		}
	}
	if b["requests"] != 0.0 || b["mine"] == nil {
		t.Errorf("the kitchen's: %v", b)
	}

	// a feature off: its numbers are not counted (docs/MERCHANT_FEATURES_DESIGN.md §13, GJ19)
	feat := fmt.Sprintf("/merchant/branches/%d/features/", f.branchID)
	for _, k := range []string{"checklists", "posts"} {
		owner.want(200, "", "POST", feat+k, map[string]any{"on": false})
	}
	b = owner.want(200, "", "GET", base+all, nil)
	for _, p := range []string{"checklists", "mine", "comments"} {
		if v, ok := b[p]; ok {
			t.Errorf("%s of a feature off: %v", p, v)
		}
	}
	if _, ok := b["meetups"]; !ok || len(b) != 6 {
		t.Errorf("with 每日清单 and 店铺动态 off: %v", b)
	}
	for _, k := range []string{"checklists", "posts"} {
		owner.want(200, "", "POST", feat+k, map[string]any{"on": true})
	}
	if b = owner.want(200, "", "GET", base+all, nil); len(b) != 9 {
		t.Errorf("on again: %v", b)
	}

	// another store's people, and nobody signed in
	login(t, other.owner).want(404, "NOT_FOUND", "GET", base+all, nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", base+all, nil)
}

// docs/MERCHANT_PERF_DESIGN.md SD13: the same request also brings what the
// bar over the pages says of the platform's fees, says that its person is
// here, and answers 304 while nothing changed.
func TestStoreBadgesOneRequest(t *testing.T) {
	f := newFixture(t)
	owner, kitchen, admin, cust := login(t, f.owner), login(t, f.kitchen), adminClient(t), verifiedCustomer(t)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)

	// the fees: how they stand for who sees the bills, as at their own
	// address; for the others only whether the merchant can only look
	state := owner.want(200, "", "GET", base+"/fees/state", nil)
	if b := owner.want(200, "", "GET", base+"/badges?parts=fees", nil); !reflect.DeepEqual(b["fees"], map[string]any{"state": state}) {
		t.Errorf("the owner's fees: %v, at their address %v", b, state)
	}
	if b := kitchen.want(200, "", "GET", base+"/badges?parts=fees", nil); !reflect.DeepEqual(b["fees"], map[string]any{"locked": false}) {
		t.Errorf("the kitchen's fees: %v", b)
	}

	// 在线: the owner's page is in view; the platform's look at the store and
	// a request that does not say so are not the store
	online := func() any {
		p, _ := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)["presence"].(map[string]any)
		return p["online"]
	}
	ownersTag := ""
	here := func(c *client, page string) (status int, etag string) {
		t.Helper()
		req, _ := http.NewRequest("GET", server.URL+"/api/v1"+base+"/badges?parts=requests,fees", nil)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		req.Header.Set("X-Forwarded-For", c.ip)
		if c == admin {
			req.Header.Set("X-Session", "admin")
		}
		if page != "" {
			req.Header.Set("X-Here", page)
		}
		if c == owner && ownersTag != "" {
			req.Header.Set("If-None-Match", ownersTag)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if cc := resp.Header.Get("Cache-Control"); cc != "private, no-cache" {
			t.Errorf("Cache-Control %q", cc)
		}
		return resp.StatusCode, resp.Header.Get("ETag")
	}
	st, tag := here(owner, "")
	if st != 200 || tag == "" || online() != nil {
		t.Fatalf("a request that says nothing: %d %q, online %v", st, tag, online())
	}
	if st, _ = here(admin, "p1"); st != 200 || online() != nil {
		t.Fatalf("the platform's look: %d, online %v", st, online())
	}
	ownersTag = tag
	if st, _ = here(owner, "p2"); st != 304 || online() != true {
		t.Fatalf("nothing changed: %d, online %v", st, online())
	}
	ownersTag = `W/"another"`
	if st, _ = here(owner, "p2"); st != 200 {
		t.Fatalf("another answer than the browser has: %d", st)
	}
}
