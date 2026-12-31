package httpapi_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The customer's inbox (docs/IM_UX_DESIGN.md §5): every conversation in one
// list, the red number counted in one place, and what the customer sets for
// each conversation.
func TestCustomerInbox(t *testing.T) {
	f, g := newFixture(t), newFixture(t)
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, fIM, gIM, pIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID), fmt.Sprintf("b_%d", g.branchID), "p_1"
	ownerID := int64(login(t, f.owner).want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	adminID := int64(admin.want(200, "", "GET", "/auth/me", nil)["id"].(float64))

	inbox := func(c *client, q string) (map[string]any, []map[string]any) {
		t.Helper()
		in := c.want(200, "", "GET", "/customer/inbox"+q, nil)
		var rows []map[string]any
		byName := q + "?conv=notices&conv=dm:987654321"
		if q != "" {
			byName = q + "&conv=notices&conv=dm:987654321"
		}
		for _, r := range list(in, "rows") {
			m := r.(map[string]any)
			rows = append(rows, m)
			key, _ := m["key"].(string)
			if key == "" {
				key = fmt.Sprintf("%.0f", m["id"])
			}
			byName += fmt.Sprintf("&conv=%s:%s", m["kind"], key)
		}
		// the rows by name and the number alone (docs/IM_PERF_DESIGN.md LT9)
		if some := c.want(200, "", "GET", "/customer/inbox"+byName, nil); !reflect.DeepEqual(some, in) {
			t.Fatalf("%s:\n%v\nthe whole list:\n%v", byName, some, in)
		}
		if u := c.want(200, "", "GET", "/customer/unread"+q, nil); u["total"] != in["unread"] {
			t.Fatalf("the number alone%s: %v, the list's %v", q, u, in["unread"])
		}
		return in, rows
	}
	find := func(rows []map[string]any, kind, slug string) map[string]any {
		t.Helper()
		for _, r := range rows {
			if r["kind"] != kind {
				continue
			}
			if slug == "" || r["store"].(map[string]any)["slug"] == slug {
				return r
			}
		}
		return nil
	}
	num := func(m map[string]any, k string) int { return int(m[k].(float64)) }
	// the red number is the same wherever it shows
	same := func(want int) {
		t.Helper()
		in, _ := inbox(cust, "")
		u := cust.want(200, "", "GET", "/customer/unread", nil)
		p := cust.want(200, "", "GET", "/customer/me", nil)
		if num(in, "unread") != want || num(u, "total") != want || num(p, "inbox_unread") != want {
			t.Fatalf("red number: inbox %v, unread %v, profile %v; want %d", in["unread"], u, p["inbox_unread"], want)
		}
	}
	set := func(c *client, status int, code, kind string, id any, body map[string]any) map[string]any {
		t.Helper()
		return c.want(status, code, "PUT", fmt.Sprintf("/customer/inbox/%s/%v", kind, id), body)
	}

	if in, rows := inbox(cust, ""); len(rows) != 0 || num(in, "unread") != 0 {
		t.Fatalf("an empty inbox: %v", in)
	}

	// two stores and the platform, in one list, the latest first
	for _, m := range [][3]string{{cIM, fIM, "hi f"}, {cIM, gIM, "hi g"}, {cIM, pIM, "help"}} {
		if why := say(t, m[0], m[1], m[2], 0); why != "" {
			t.Fatalf("%s: %q", m[2], why)
		}
	}
	if why := say(t, fIM, cIM, "hello from f", ownerID); why != "" {
		t.Fatalf("store answers: %q", why)
	}
	if why := say(t, pIM, cIM, "how can we help?", adminID); why != "" {
		t.Fatalf("platform answers: %q", why)
	}
	_, rows := inbox(cust, "")
	if len(rows) != 3 || rows[0]["kind"] != "support" || rows[1]["store"].(map[string]any)["slug"] != f.slug ||
		rows[2]["store"].(map[string]any)["slug"] != g.slug {
		t.Fatalf("order of the list: %v", rows)
	}
	sup, fr, gr := rows[0], rows[1], rows[2]
	if sup["official"] != true || fr["official"] != nil || num(sup, "unread") != 1 || sup["red"] != true || num(fr, "unread") != 1 ||
		gr["red"] != false || fr["face"].(map[string]any)["name"] == "" {
		t.Fatalf("rows: %v", rows)
	}
	same(2)
	fID, gID := fr["id"], gr["id"]

	// muting greys the number and takes it out of the red one; the store chat page sees it
	set(cust, 200, "", "store", fID, map[string]any{"mute": "8h"})
	if _, rows := inbox(cust, ""); find(rows, "store", f.slug)["muted"] != true || find(rows, "store", f.slug)["red"] != false {
		t.Fatalf("muted: %v", rows)
	}
	same(1)
	if c := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil); c["quiet"] != true {
		t.Fatalf("the chat page says no reminders: %v", c)
	}
	set(cust, 200, "", "store", fID, map[string]any{"mute": "off"})
	same(2)
	// the chat page's own switch is "mute: always"
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/quiet", map[string]any{"quiet": true})
	if _, rows := inbox(cust, ""); find(rows, "store", f.slug)["muted"] != true {
		t.Fatalf("quiet is muted: %v", rows)
	}
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/quiet", map[string]any{"quiet": false})
	set(cust, 422, "VALIDATION", "store", fID, map[string]any{"mute": "forever"})

	// the notices are one row of the list
	if _, err := a.DB.Exec(context.Background(), `INSERT INTO customer_messages (customer_id, kind, title) VALUES ($1, 'service', 'hello')`, custID); err != nil {
		t.Fatal(err)
	}
	in, rows := inbox(cust, "")
	if n := find(rows, "notices", ""); n == nil || n["notice"].(map[string]any)["title"] != "hello" || n["red"] != true {
		t.Fatalf("notices row: %v", rows)
	}
	notices := num(cust.want(200, "", "GET", "/customer/unread", nil), "notices")
	same(2 + notices)

	// at most three pinned, first pinned first
	set(cust, 200, "", "store", gID, map[string]any{"pin": true})
	set(cust, 200, "", "store", fID, map[string]any{"pin": true})
	set(cust, 200, "", "support", 0, map[string]any{"pin": true})
	set(cust, 409, "INBOX_PIN_LIMIT", "notices", 0, map[string]any{"pin": true})
	in, rows = inbox(cust, "")
	if num(in, "pins") != 3 || rows[0]["id"] != gID || rows[1]["id"] != fID || rows[2]["kind"] != "support" || rows[3]["pinned"] != false {
		t.Fatalf("pinned: %v", rows)
	}

	// archived: out of the list and the red number, onto the archive row
	set(cust, 200, "", "store", fID, map[string]any{"archive": true})
	in, rows = inbox(cust, "")
	if r := find(rows, "store", f.slug); r["archived"] != true || r["pinned"] != false || num(in, "archived_unread") != 1 || num(in, "pins") != 2 {
		t.Fatalf("archived: %v %v", in["archived_unread"], r)
	}
	same(1 + notices)
	// ...until the store writes about an order under way
	f.order(t, cust)
	if why := say(t, fIM, cIM, "your order is being cooked", ownerID); why != "" {
		t.Fatalf("store writes: %q", why)
	}
	if _, rows := inbox(cust, ""); find(rows, "store", f.slug)["archived"] != false || find(rows, "store", f.slug)["active"] != true {
		t.Fatalf("an order's message takes it out of the archive: %v", find(rows, "store", f.slug))
	}

	// marked unread for oneself: one red
	cust.want(200, "", "POST", "/customer/support/read", nil)
	set(cust, 200, "", "support", 0, map[string]any{"unread": true})
	if _, rows := inbox(cust, ""); find(rows, "support", "")["marked"] != true || find(rows, "support", "")["red"] != true {
		t.Fatalf("marked: %v", rows)
	}
	u := cust.want(200, "", "GET", "/customer/unread", nil)
	if num(u, "support") != 1 {
		t.Fatalf("a marked conversation counts one: %v", u)
	}
	set(cust, 200, "", "support", 0, map[string]any{"unread": false})

	// deleting a store's takes it off; the platform's and the notices stay
	set(cust, 200, "", "store", gID, map[string]any{"delete": true})
	if _, rows := inbox(cust, ""); find(rows, "store", g.slug) != nil {
		t.Fatalf("deleted: %v", rows)
	}
	set(cust, 422, "INBOX_KEEP", "support", 0, map[string]any{"delete": true})
	set(cust, 422, "INBOX_KEEP", "notices", 0, map[string]any{"archive": true})

	// only one's own conversations
	set(other, 404, "NOT_FOUND", "store", fID, map[string]any{"pin": true})
	set(other, 404, "NOT_FOUND", "support", 0, map[string]any{"pin": true})
	set(cust, 422, "VALIDATION", "chat", 1, map[string]any{"pin": true})
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/inbox", nil)

	// a store's own page: that store and the platform, nothing else
	if _, rows := inbox(cust, "?site="+f.slug); len(rows) != 2 || find(rows, "store", f.slug) == nil || find(rows, "support", "") == nil {
		t.Fatalf("own page: %v", rows)
	}
	cust.want(404, "NOT_FOUND", "GET", "/customer/inbox?site=no-such-store-"+uniq("x"), nil)
	cust.want(404, "NOT_FOUND", "GET", "/customer/unread?site=no-such-store-"+uniq("x"), nil)

	// rows by name: someone else's are not there, a rider's of an order that is not theirs neither
	if in := other.want(200, "", "GET", fmt.Sprintf("/customer/inbox?conv=store:%v&conv=rider:HM0000000000", fID), nil); len(list(in, "rows")) != 0 {
		t.Fatalf("someone else's row: %v", in)
	}
	cust.want(422, "VALIDATION", "GET", "/customer/inbox?conv=store:abc", nil)
	cust.want(422, "VALIDATION", "GET", "/customer/inbox?"+strings.Repeat("conv=dm:1&", 41), nil)
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/inbox?conv=support", nil)
}
