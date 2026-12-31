package httpapi_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestPresenceOverHTTP: the pages say they are in view, and the other side
// of a conversation sees "在线" (docs/IM_UX_DESIGN.md §6.18). The store is
// online while someone who answers its customers has its back office in
// view: not its kitchen, not the platform looking at it.
func TestPresenceOverHTTP(t *testing.T) {
	f, f2 := newFixture(t), newFixture(t)
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if _, err := a.DB.Exec(context.Background(), `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2)`, custID, f.branchID); err != nil {
		t.Fatal(err)
	}
	chatPath := fmt.Sprintf("/merchant/branches/%d/chats/%d", f.branchID, custID)
	online := func(v map[string]any) any {
		p, _ := v["presence"].(map[string]any)
		if p == nil {
			return nil
		}
		return p["online"]
	}

	// nobody signed in is nobody
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/presence", map[string]any{})
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != nil {
		t.Fatalf("a customer never seen: %v", got)
	}
	cust.want(200, "", "POST", "/customer/presence", map[string]any{})
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != true {
		t.Fatalf("the customer's page in view: %v", got)
	}
	if got := online(cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)); got != nil {
		t.Fatalf("the store never seen: %v", got)
	}
	// the kitchen answers no messages; the platform looking at a store is
	// not the store, nor is another store's owner
	kitchen.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	admin.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	login(t, f2.owner).want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	if got := online(cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)); got != nil {
		t.Fatalf("the kitchen, the platform or another store made the store online: %v", got)
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	if got := online(cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)); got != true {
		t.Fatalf("the owner's back office in view: %v", got)
	}
	// the platform
	admin.want(200, "", "POST", "/admin/presence", map[string]any{})
	if got := online(cust.want(200, "", "GET", "/customer/support", nil)); got != true {
		t.Fatalf("the platform's back office in view: %v", got)
	}
	// the order popup asks for one order's customer (beside 联系顾客)
	oid, _ := f.order(t, cust)
	orderPath := fmt.Sprintf("/merchant/branches/%d/orders/%d/presence", f.branchID, oid)
	if got := owner.want(200, "", "GET", orderPath, nil); got["registered"] != true || online(got) != true {
		t.Fatalf("the order's customer here: %v", got)
	}
	if _, err := a.DB.Exec(context.Background(), `UPDATE orders SET customer_id=NULL WHERE id=$1`, oid); err != nil {
		t.Fatal(err)
	}
	if got := owner.want(200, "", "GET", orderPath, nil); got["registered"] != false || got["presence"] != nil {
		t.Fatalf("an order without an account: %v", got)
	}
	login(t, f2.owner).want(404, "NOT_FOUND", "GET", orderPath, nil)
	// the customer puts the page away; then hides theirs
	cust.want(200, "", "POST", "/customer/presence", map[string]any{"away": true})
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != false {
		t.Fatalf("the customer's page away: %v", got)
	}
	set := cust.want(200, "", "PUT", "/customer/message-settings", map[string]any{"show_online": false})
	if set["show_online"] != false {
		t.Fatalf("message settings: %v", set)
	}
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != nil {
		t.Fatalf("a customer who hides theirs: %v", got)
	}
	// the workbench
	login(t, f.rider).want(200, "", "POST", "/work/presence", map[string]any{})
}

// TestPresenceByRequests: a request a customer's page makes anyway says that
// it is in view, and a stream opened with the page's name says that the
// server will go on saying it (docs/IM_PERF_DESIGN.md LT11).
func TestPresenceByRequests(t *testing.T) {
	f := newFixture(t)
	cust, owner := verifiedCustomer(t), login(t, f.owner)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	seat := fmt.Sprintf("c%d", custID)
	pages := func() (n int, on bool) {
		t.Helper()
		if err := a.DB.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM presence_pages WHERE page = $1 || '/pg1' AND seat = $1),
			COALESCE((SELECT NOT away FROM presence WHERE seat = $1), false)`, seat).Scan(&n, &on); err != nil {
			t.Fatal(err)
		}
		return
	}
	cust.want(200, "", "GET", "/customer/unread", nil)
	if n, on := pages(); n != 0 || on {
		t.Fatalf("a request that says nothing: %d, %v", n, on)
	}
	cust.want(200, "", "GET", "/customer/unread", nil, "X-Here", "pg1")
	if n, on := pages(); n != 1 || !on {
		t.Fatalf("a request of a page in view: %d, %v", n, on)
	}
	cust.want(200, "", "POST", "/customer/presence", map[string]any{"away": true, "page": "pg1"})
	if n, on := pages(); n != 0 || on {
		t.Fatalf("the page went: %d, %v", n, on)
	}
	// nobody signed in says nothing, and gets their answer all the same
	newClient(t).want(200, "", "GET", "/customer/session", nil, "X-Here", "pg1")

	ready := func(c *client, path string) (page any) {
		t.Helper()
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1"+path, nil)
		req.Header.Set("X-Forwarded-For", c.ip)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		for lines := bufio.NewScanner(resp.Body); lines.Scan(); {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var first map[string]any
				if err := json.Unmarshal([]byte(data), &first); err != nil {
					t.Fatal(err)
				}
				return first["page"]
			}
		}
		t.Fatalf("%s: %d, and nothing said", path, resp.StatusCode)
		return nil
	}
	oid, token := f.order(t, cust)
	if _, err := a.DB.Exec(context.Background(), `UPDATE orders SET customer_id=$2 WHERE id=$1`, oid, custID); err != nil {
		t.Fatal(err)
	}
	store := fmt.Sprintf("/merchant/branches/%d/events", f.branchID)
	for _, c := range []struct {
		who  *client
		path string
		want any
	}{
		{cust, "/customer/events", nil}, {cust, "/customer/events?page=pg1", true}, {cust, "/customer/orders/" + token + "/events?page=pg1", true},
		{newClient(t), "/customer/orders/" + token + "/events?page=pg1", nil}, // whoever has the order's link
		{owner, store, nil}, {owner, store + "?page=pg1", true}, {login(t, f.rider), "/rider/events?page=pg1", true},
	} {
		if got := ready(c.who, c.path); got != c.want {
			t.Errorf("%s: the page is said by the stream: %v, want %v", c.path, got, c.want)
		}
	}
}
