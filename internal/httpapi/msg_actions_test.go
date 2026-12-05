package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestChatQuoteReactRecall: in a store's chat and in support, with this
// system as the chat engine, a message quotes another of the conversation,
// each side reacts once, and a sender takes a message back within 15 minutes;
// the platform still reads it (docs/IM_UX_DESIGN.md §6.7–§6.9).
func TestChatQuoteReactRecall(t *testing.T) {
	f := newFixture(t)
	a.IM = nil
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	set := func(v string) {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": v}})
	}
	keepIntegrations(t)
	set("own")
	t.Cleanup(func() { set("") })
	mine := "/customer/im/" + bIM + "/messages"
	desk := "/merchant/branches/" + bid + "/im/" + cIM + "/messages"
	me := stream(t, cust, "/customer/events")
	time.Sleep(300 * time.Millisecond)

	cust.want(200, "", "POST", mine, map[string]any{"text": "two bowls of noodles please", "client_id": "q1"})
	// the store quotes it
	ans := owner.want(200, "", "POST", desk, map[string]any{"text": "with chili?", "client_id": "q2", "reply": "q1"})
	if r, _ := ans["reply"].(map[string]any); r == nil || r["id"] != "q1" || r["sendID"] != cIM || r["text"] != "two bowls of noodles please" {
		t.Fatalf("quote: %v", ans)
	}
	owner.want(422, "VALIDATION", "POST", desk, map[string]any{"text": "x", "reply": "no spaces here"})
	// quoting what is not in the conversation: sent, without a quote
	if m := owner.want(200, "", "POST", desk, map[string]any{"text": "and a drink?", "reply": "nope"}); m["reply"] != nil {
		t.Fatalf("a quote from elsewhere: %v", m)
	}

	// one reaction from each side; again replaces, "" takes it back
	cust.want(200, "", "PUT", mine+"/q2/reaction", map[string]any{"emoji": "👍"})
	h := heardOf(me, bIM)
	for h != nil && h["e"] == nil {
		h = heardOf(me, bIM) // the messages before
	}
	if h == nil || h["e"] != "q2" {
		t.Fatalf("the customer's pages hear the change: %v", h)
	}
	cust.want(200, "", "PUT", mine+"/q2/reaction", map[string]any{"emoji": "❤️"})
	owner.want(200, "", "PUT", desk+"/q2/reaction", map[string]any{"emoji": "🙏"})
	cust.want(422, "VALIDATION", "PUT", mine+"/q2/reaction", map[string]any{"emoji": "ok"})
	cust.want(404, "NOT_FOUND", "PUT", mine+"/nope/reaction", map[string]any{"emoji": "👍"})
	kitchen.want(403, "FORBIDDEN", "PUT", desk+"/q2/reaction", map[string]any{"emoji": "👍"})
	page := wire(t, cust.want(200, "", "GET", mine+"?id=q2", nil))
	if len(page) != 1 {
		t.Fatalf("one message by its id: %v", page)
	}
	reacts := list(page[0], "reacts")
	if len(reacts) != 2 || reacts[0].(map[string]any)["e"] != "❤️" || reacts[0].(map[string]any)["w"] != cIM ||
		reacts[1].(map[string]any)["w"] != bIM {
		t.Fatalf("reactions: %v", reacts)
	}
	owner.want(200, "", "PUT", desk+"/q2/reaction", map[string]any{"emoji": ""})
	if got := list(wire(t, cust.want(200, "", "GET", mine+"?id=q2", nil))[0], "reacts"); len(got) != 1 {
		t.Fatalf("taken back: %v", got)
	}

	// recall: only one's own, within 15 minutes
	owner.want(403, "FORBIDDEN", "POST", desk+"/q1/recall", nil)
	other.want(404, "NOT_FOUND", "POST", mine+"/q1/recall", nil)
	cust.want(200, "", "POST", mine+"/q1/recall", nil)
	cust.want(200, "", "POST", mine+"/q1/recall", nil) // again: nothing more
	for _, c := range []*client{cust, owner} {
		path := mine
		if c == owner {
			path = desk
		}
		got := wire(t, c.want(200, "", "GET", path, nil))
		if got[0]["recalled"] != true || got[0]["textElem"].(map[string]any)["content"] != "" {
			t.Fatalf("the sides see it recalled, not what it said: %v", got[0])
		}
		if r := got[1]["reply"].(map[string]any); r["recalled"] != true || r["text"] != nil {
			t.Fatalf("the quote of a recalled message says so: %v", r)
		}
	}
	cust.want(404, "NOT_FOUND", "PUT", mine+"/q1/reaction", map[string]any{"emoji": "👍"})
	var thread int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM chat_threads WHERE customer_id=$1 AND branch_id=$2`, custID, f.branchID).Scan(&thread); err != nil {
		t.Fatal(err)
	}
	// the platform reads the words, marked recalled
	found := false
	for _, m := range list(admin.want(200, "", "GET", fmt.Sprintf("/admin/chats/%d?reason=dispute", thread), nil), "messages") {
		if l := m.(map[string]any); l["body"] == "two bowls of noodles please" {
			found = l["recalled"] == true
		}
	}
	if !found {
		t.Fatal("the platform should still read a recalled message, marked so")
	}
	// too late
	if _, err := a.DB.Exec(context.Background(), `UPDATE chat_messages SET sent_at = now() - interval '16 minutes' WHERE client_msg_id='q2' AND thread_id=$1`, thread); err != nil {
		t.Fatal(err)
	}
	owner.want(409, "RECALL_LATE", "POST", desk+"/q2/recall", nil)
	// the last message recalled: the lists say so
	owner.want(200, "", "POST", desk, map[string]any{"text": "sorry, typo", "client_id": "q3"})
	owner.want(200, "", "POST", desk+"/q3/recall", nil)
	var last string
	if err := a.DB.QueryRow(context.Background(), `SELECT last_kind FROM chat_threads WHERE id=$1`, thread).Scan(&last); err != nil || last != "recalled" {
		t.Fatalf("last line: %q %v", last, err)
	}
	// not read yet: recalled, it no longer counts as unread
	unread := func() (n int) {
		if err := a.DB.QueryRow(context.Background(), `SELECT store_unread FROM chat_threads WHERE id=$1`, thread).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	cust.want(200, "", "POST", mine, map[string]any{"text": "never mind", "client_id": "q4"})
	if n := unread(); n != 1 {
		t.Fatalf("unread before: %d", n)
	}
	cust.want(200, "", "POST", mine+"/q4/recall", nil)
	if n := unread(); n != 0 {
		t.Fatalf("a recalled message is not unread: %d", n)
	}

	// support: the same, the platform being one side
	cust.want(200, "", "POST", "/customer/im/p_1/messages", map[string]any{"text": "refund?", "client_id": "s1"})
	admin.want(200, "", "PUT", "/admin/support/"+cIM+"/messages/s1/reaction", map[string]any{"emoji": "👍"})
	sp := admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages", map[string]any{"text": "on its way", "client_id": "s2", "reply": "s1"})
	if r, _ := sp["reply"].(map[string]any); r == nil || r["id"] != "s1" {
		t.Fatalf("support quote: %v", sp)
	}
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages/s2/recall", nil)
	got := wire(t, cust.want(200, "", "GET", "/customer/im/p_1/messages", nil))
	if len(got) != 2 || got[1]["recalled"] != true || len(list(got[0], "reacts")) != 1 {
		t.Fatalf("customer reads support: %v", got)
	}
	cust.want(403, "FORBIDDEN", "POST", "/customer/im/p_1/messages/s2/recall", nil)

	// with the chat server, these are not there
	set("")
	cust.want(409, "CHAT_OPENIM", "POST", mine+"/q3/recall", nil)
}
