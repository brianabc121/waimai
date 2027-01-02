package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Group mates in private over HTTP (docs/USER_GROUP_DESIGN.md §21): the
// routes of a private chat, from a person's card to the inbox. The rules
// themselves are tested in internal/app/dm_test.go.
func TestMemberChatOverHTTP(t *testing.T) {
	ctx := context.Background()
	anon, ann, bob, cat := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	handle := func(c *client) string {
		var h string
		if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, id(c)).Scan(&h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	for _, c := range []*client{ann, bob, cat} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		// accounts of a month, so that the numbers of new accounts are not in the way
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	name := "qun " + strings.ReplaceAll(uniq("g"), "-", " ")
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	code := ann.want(200, "", "GET", fmt.Sprintf("/customer/own-groups/%d/link", gid), nil)["code"].(string)
	bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})

	// the card says who may be written to; nobody begins without signing in,
	// or with someone they share no group with
	card := ann.want(200, "", "GET", "/people/"+handle(bob)+"/card", nil)
	if dm, _ := card["dm"].(map[string]any); dm == nil || dm["can"] != true {
		t.Fatalf("a group mate's card: %v", card["dm"])
	}
	if card := cat.want(200, "", "GET", "/people/"+handle(bob)+"/card", nil); card["dm"] != nil {
		t.Fatalf("the card of someone in no group with the reader: %v", card["dm"])
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/dms", map[string]any{"handle": handle(bob)})
	cat.want(403, "DM_NO_GROUP", "POST", "/customer/dms", map[string]any{"handle": handle(bob)})
	ann.want(404, "PERSON_NOT_FOUND", "POST", "/customer/dms", map[string]any{"handle": "nosuchperson"})

	chat := int64(ann.want(200, "", "POST", "/customer/dms", map[string]any{"handle": handle(bob)})["id"].(float64))
	if again := int64(bob.want(200, "", "POST", "/customer/dms", map[string]any{"handle": handle(ann)})["id"].(float64)); again != chat {
		t.Fatalf("one chat for the two: %d and %d", chat, again)
	}
	at := fmt.Sprintf("/customer/dms/%d", chat)
	v := ann.want(200, "", "GET", at, nil)
	if v["kind"] != "member" || v["group"] != name || v["group_kind"] != "own" || v["left"].(float64) != 3 || v["first"].(float64) != 3 {
		t.Fatalf("the chat as it begins: %v", v)
	}
	if s := fmt.Sprint(v); strings.Contains(s, "customer_id") || strings.Contains(s, "phone") {
		t.Fatalf("the chat gives ids or a number: %s", s)
	}
	// it is nobody else's
	cat.want(404, "DEAL_NOT_FOUND", "GET", at, nil)
	cat.want(404, "DEAL_NOT_FOUND", "POST", at+"/messages", map[string]any{"body": "hi", "client_id": uniq("c")})
	cat.want(404, "DEAL_NOT_FOUND", "POST", at+"/read", map[string]any{})
	cat.want(404, "DEAL_NOT_FOUND", "POST", at+"/block", map[string]any{"on": true})

	// three before an answer, a number and a link among them
	var last int64
	for _, body := range []string{"你好", "加我微信 abc12345", "https://example.com/a"} {
		last = int64(ann.want(200, "", "POST", at+"/messages", map[string]any{"body": body, "client_id": uniq("c")})["id"].(float64))
	}
	ann.want(429, "DM_WAIT", "POST", at+"/messages", map[string]any{"body": "在吗", "client_id": uniq("c")})
	if v := ann.want(200, "", "GET", at, nil); v["wait"] != "wait" || v["left"].(float64) != 0 {
		t.Fatalf("waiting for the answer: %v %v", v["wait"], v["left"])
	}

	// the other's inbox has it, with what is unread; read, typing, a reaction
	row := func(c *client) map[string]any {
		for _, r := range c.want(200, "", "GET", "/customer/inbox", nil)["rows"].([]any) {
			if r := r.(map[string]any); r["kind"] == "dm" && int64(r["id"].(float64)) == chat {
				return r
			}
		}
		return nil
	}
	if r := row(bob); r == nil || r["unread"].(float64) != 3 || r["dm"].(map[string]any)["last_sender"] != "them" {
		t.Fatalf("the inbox row: %v", r)
	}
	bob.want(200, "", "POST", at+"/typing", map[string]any{})
	bob.want(200, "", "POST", at+"/read", map[string]any{})
	if r := row(bob); r == nil || r["unread"].(float64) != 0 {
		t.Fatalf("read: %v", r)
	}
	bob.want(200, "", "PUT", fmt.Sprintf("%s/messages/%d/reaction", at, last), map[string]any{"emoji": "👍"})
	if r := ann.want(200, "", "GET", fmt.Sprintf("%s/messages/%d/receipt", at, last), nil); r["read"] != true {
		t.Fatalf("the receipt: %v", r)
	}
	ann.want(200, "", "POST", at+"/reacts-seen", map[string]any{"ids": []int64{last}})
	bob.want(200, "", "POST", at+"/messages", map[string]any{"body": "你好呀", "client_id": uniq("c")})
	mine := int64(ann.want(200, "", "POST", at+"/messages", map[string]any{"body": "写错了", "client_id": uniq("c")})["id"].(float64))
	ann.want(200, "", "POST", fmt.Sprintf("%s/messages/%d/recall", at, mine), nil)
	if v := ann.want(200, "", "GET", at, nil); v["wait"] != nil || v["left"].(float64) != -1 {
		t.Fatalf("answered: %v %v", v["wait"], v["left"])
	}

	// pinned and muted like any conversation; found by its words
	ann.want(200, "", "PUT", fmt.Sprintf("/customer/inbox/dm/%d", chat), map[string]any{"pin": true})
	if r := row(ann); r == nil || r["pinned"] != true {
		t.Fatalf("pinned: %v", r)
	}
	cat.want(404, "NOT_FOUND", "PUT", fmt.Sprintf("/customer/inbox/dm/%d", chat), map[string]any{"pin": true})
	ann.want(200, "", "GET", fmt.Sprintf("/customer/inbox/dm/%d/media", chat), nil)

	// reported from the chat, by the one it was written to
	ann.want(404, "NOT_FOUND", "POST", at+"/report", map[string]any{"message_id": last, "reason": "harass"})
	bob.want(200, "", "POST", at+"/report", map[string]any{"message_id": last, "reason": "harass", "note": "一直发链接"})

	// blocked, and back
	bob.want(200, "", "POST", at+"/block", map[string]any{"on": true})
	ann.want(409, "DEAL_BLOCKED", "POST", at+"/messages", map[string]any{"body": "?", "client_id": uniq("c")})
	if v := ann.want(200, "", "GET", at, nil); v["blocked_me"] != true {
		t.Fatalf("the blocked one's page: %v", v["blocked_me"])
	}
	bob.want(200, "", "POST", at+"/block", map[string]any{"on": false})
	ann.want(200, "", "POST", at+"/messages", map[string]any{"body": "好的", "client_id": uniq("c")})

	// 谁能主动私聊我, nobody: nobody new begins
	cat.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	p := cat.want(200, "", "GET", "/customer/community/privacy", nil)
	if p["dm_who"] != "mates" || p["strangers_tell"] != true {
		t.Fatalf("group mates may, to begin with: %v", p)
	}
	p["dm_who"] = "none"
	if saved := cat.want(200, "", "PUT", "/customer/community/privacy", p); saved["dm_who"] != "none" {
		t.Fatalf("saved: %v", saved)
	}
	ann.want(403, "DM_OFF", "POST", "/customer/dms", map[string]any{"handle": handle(cat)})
	if card := ann.want(200, "", "GET", "/people/"+handle(cat)+"/card", nil); card["dm"].(map[string]any)["why"] != "off" {
		t.Fatalf("her card: %v", card["dm"])
	}
}
