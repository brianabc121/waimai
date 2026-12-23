package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Polls in a group customers made (docs/USER_GROUP_DESIGN.md §11.1;
// internal/app/owngroups_poll.go) over the routes: a member starts one as a
// message, the members vote and change their votes, the page asks again for
// what it shows, its starter ends it; nobody outside reads or touches it.
func TestOwnGroupPollsOverHTTP(t *testing.T) {
	ctx := context.Background()
	anon, ann, bob, cat := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{ann, bob, cat} {
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	}
	name := "toupiao " + strings.ReplaceAll(uniq("g"), "-", " ")
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	g, msgs := fmt.Sprintf("/customer/own-groups/%d", gid), fmt.Sprintf("/customer/groups/%d", gid)
	code := ann.want(200, "", "GET", g+"/link", nil)["code"].(string)
	bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})

	// started as a message; the same message again is the same poll
	poll := map[string]any{"question": "中午吃哪家", "named": true, "hours": 3,
		"options": []any{map[string]any{"text": "面"}, map[string]any{"text": "饭"}, map[string]any{"text": "随便"}}}
	bob.want(422, "VALIDATION", "POST", msgs+"/messages", map[string]any{"kind": "poll"})
	bob.want(422, "VALIDATION", "POST", msgs+"/messages", map[string]any{"kind": "poll", "poll": map[string]any{"question": "吃啥", "options": []any{map[string]any{"text": "面"}}}})
	cat.want(403, "NOT_MEMBER", "POST", msgs+"/messages", map[string]any{"kind": "poll", "poll": poll})
	sent := bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "poll", "poll": poll, "client_id": "p1"})
	p, _ := sent["poll"].(map[string]any)
	if sent["kind"] != "poll" || sent["body"] != nil || p["question"] != "中午吃哪家" || p["state"] != "open" || p["named"] != true || p["can_end"] != true ||
		len(list(p, "options")) != 3 || p["voters"] != 0.0 || p["counts"] != nil {
		t.Fatalf("started: %v", sent)
	}
	if again := bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "poll", "poll": poll, "client_id": "p1"}); again["seq"] != sent["seq"] {
		t.Fatalf("started again: %v", again)
	}
	var polls int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM own_polls WHERE group_id=$1`, gid).Scan(&polls); err != nil || polls != 1 {
		t.Fatalf("one poll: %d %v", polls, err)
	}
	pid := int64(p["id"].(float64))
	vote, end := fmt.Sprintf("/customer/own-polls/%d/vote", pid), fmt.Sprintf("/customer/own-polls/%d/end", pid)
	ask := fmt.Sprintf("%s/polls?ids=%d,x,0", g, pid)

	// on the others' page and list
	page := list(ann.want(200, "", "GET", msgs, nil), "messages")
	last := page[len(page)-1].(map[string]any)
	if lp, _ := last["poll"].(map[string]any); last["kind"] != "poll" || lp["question"] != "中午吃哪家" || lp["can_end"] != true || lp["counts"] != nil {
		t.Fatalf("the owner's page: %v", last)
	}
	mine := list(ann.want(200, "", "GET", "/customer/groups", nil), "groups")
	if row := mine[0].(map[string]any); row["last_kind"] != "poll" || row["last_text"] != "中午吃哪家" {
		t.Fatalf("the owner's list: %v", mine[0])
	}

	// voting and changing
	ann.want(422, "VALIDATION", "POST", vote, map[string]any{"choices": []int{0, 1}})
	ann.want(422, "VALIDATION", "POST", vote, map[string]any{})
	v := ann.want(200, "", "POST", vote, map[string]any{"choices": []int{1}})
	if o := list(v, "options"); v["counts"] != true || v["voters"] != 1.0 || o[1].(map[string]any)["count"] != 1.0 || len(list(o[1].(map[string]any), "who")) != 1 {
		t.Fatalf("voted: %v", v)
	}
	v = ann.want(200, "", "POST", vote, map[string]any{"choices": []int{2}})
	if o := list(v, "options"); v["voters"] != 1.0 || o[1].(map[string]any)["count"] != 0.0 || o[2].(map[string]any)["count"] != 1.0 || fmt.Sprint(v["voted"]) != "[2]" {
		t.Fatalf("changed: %v", v)
	}
	// asked again by the page; its starter has not voted and sees no counts yet
	if got := list(bob.want(200, "", "GET", ask, nil), "polls"); len(got) != 1 || got[0].(map[string]any)["voters"] != 1.0 || got[0].(map[string]any)["counts"] != nil {
		t.Fatalf("asked again: %v", got)
	}
	if got := list(bob.want(200, "", "GET", g+"/polls", nil), "polls"); len(got) != 0 {
		t.Fatalf("asked for none: %v", got)
	}

	// nobody outside it
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", vote, map[string]any{"choices": []int{0}})
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", ask, nil)
	cat.want(404, "NOT_FOUND", "POST", vote, map[string]any{"choices": []int{0}})
	cat.want(404, "NOT_FOUND", "POST", end, nil)
	cat.want(403, "NOT_MEMBER", "GET", ask, nil)

	// ended by its starter: counts for everyone, no more votes
	done := bob.want(200, "", "POST", end, nil)
	if done["state"] != "ended" || done["ended_by"] != "starter" || done["counts"] != true || done["can_end"] != nil {
		t.Fatalf("ended: %v", done)
	}
	bob.want(409, "POLL_ENDED", "POST", vote, map[string]any{"choices": []int{0}})
	if again := ann.want(200, "", "POST", end, nil); again["state"] != "ended" || again["ended_by"] != "starter" {
		t.Fatalf("ended again: %v", again)
	}
}
