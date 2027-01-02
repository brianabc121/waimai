package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The routes of 联系人, 群聊 and 陌生消息 (docs/CONTACTS_DESIGN.md); the rules
// are tested in internal/app/contacts_test.go.
func TestContactsOverHTTP(t *testing.T) {
	ctx := context.Background()
	anon, ann, bob := newClient(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	handle := func(c *client) string {
		var h string
		if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, id(c)).Scan(&h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	for _, c := range []*client{ann, bob} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	name := "qun " + strings.ReplaceAll(uniq("g"), "-", " ")
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	code := ann.want(200, "", "GET", fmt.Sprintf("/customer/own-groups/%d/link", gid), nil)["code"].(string)
	bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})

	for _, p := range []string{"/customer/contacts", "/customer/group-list", "/customer/strangers"} {
		anon.want(403, "PHONE_NOT_VERIFIED", "GET", p, nil)
	}
	list := func(c *client, path, key string) []any {
		t.Helper()
		l, ok := c.want(200, "", "GET", path, nil)[key].([]any)
		if !ok {
			t.Fatalf("%s gives no list", path)
		}
		return l
	}
	if l := list(bob, "/customer/contacts", "contacts"); len(l) != 0 {
		t.Fatalf("contacts to begin with: %v", l)
	}
	if l := list(bob, "/customer/group-list", "groups"); len(l) != 1 || l[0].(map[string]any)["name"] != name {
		t.Fatalf("his groups: %v", l)
	}

	chat := int64(ann.want(200, "", "POST", "/customer/dms", map[string]any{"handle": handle(bob)})["id"].(float64))
	at := fmt.Sprintf("/customer/dms/%d", chat)
	ann.want(200, "", "POST", at+"/messages", map[string]any{"body": "你好", "client_id": uniq("c")})
	l := list(bob, "/customer/strangers", "strangers")
	if len(l) != 1 || l[0].(map[string]any)["group"] != name {
		t.Fatalf("who waits: %v", l)
	}
	for _, v := range []any{l, list(ann, "/customer/contacts", "contacts"), bob.want(200, "", "GET", at, nil)} {
		if s := fmt.Sprint(v); strings.Contains(s, "customer_id") || strings.Contains(s, "phone") {
			t.Fatalf("gives ids or a number: %s", s)
		}
	}
	if in := bob.want(200, "", "GET", "/customer/inbox", nil); in["strangers"].(map[string]any)["n"].(float64) != 1 {
		t.Fatalf("the inbox: %v", in["strangers"])
	}
	ann.want(404, "DEAL_NOT_FOUND", "POST", at+"/accept", nil)
	bob.want(200, "", "POST", at+"/ignore", nil)
	if l := list(bob, "/customer/strangers", "strangers"); len(l) != 0 {
		t.Fatalf("let be: %v", l)
	}
	bob.want(200, "", "POST", at+"/accept", nil)
	if n := bob.want(200, "", "POST", "/customer/strangers/ignore-all", nil)["n"]; n.(float64) != 0 {
		t.Fatalf("nobody waits: %v", n)
	}

	p := "/customer/contacts/" + handle(ann)
	if c := bob.want(200, "", "PUT", p, map[string]any{"on": true, "remark": "小安"})["contact"].(map[string]any); c["in"] != true || c["remark"] != "小安" {
		t.Fatalf("put on: %v", c)
	}
	if l := list(bob, "/customer/contacts", "contacts"); len(l) != 1 || l[0].(map[string]any)["remark"] != "小安" || l[0].(map[string]any)["can"] != true {
		t.Fatalf("his contacts: %v", l)
	}
	if c := bob.want(200, "", "DELETE", p, nil)["contact"].(map[string]any); c["in"] != false {
		t.Fatalf("taken off: %v", c)
	}
}
