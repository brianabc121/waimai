package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// wroteBy says whether a message's ex names the staff member who wrote it
// (it may carry more, such as the language it was written in).
func wroteBy(ex any, name string, uid int64) bool {
	var who struct {
		Name string `json:"name"`
		UID  int64  `json:"uid"`
	}
	s, _ := ex.(string)
	return json.Unmarshal([]byte(s), &who) == nil && who.Name == name && who.UID == uid
}

// names says whether a message's ex tells who of the staff wrote it; the
// other side sees at most the language it was written in.
func names(ex any) bool {
	var who map[string]any
	s, _ := ex.(string)
	_ = json.Unmarshal([]byte(s), &who)
	return who["name"] != nil || who["uid"] != nil
}

// heard waits for the next chat hint on the stream; nil when none comes.
func heard(ch chan sseEvent, d time.Duration) map[string]any {
	deadline := time.After(d)
	for {
		select {
		case ev := <-ch:
			if ev.name == "chat" {
				return ev.data
			}
		case <-deadline:
			return nil
		}
	}
}

// heardOf waits for a hint about the conversation with peer, passing over
// hints about others.
func heardOf(ch chan sseEvent, peer string) map[string]any {
	for {
		h := heard(ch, 3*time.Second)
		if h == nil || h["p"] == peer {
			return h
		}
	}
}

// wire is one message of a page as the API gives it.
func wire(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	var ms []map[string]any
	for _, m := range list(out, "list") {
		ms = append(ms, m.(map[string]any))
	}
	return ms
}

// TestChatOwnEngine: with this system as the chat engine (docs/IM_UX_DESIGN.md
// §11.4) the pages send and read through the API, under the rules the chat
// server's callbacks kept; the other side hears a hint and fetches.
func TestChatOwnEngine(t *testing.T) {
	f := newFixture(t)
	a.IM = nil
	anon, cust, other, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	custID, otherID := id(cust), id(other)
	cIM, oIM, bIM, sIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("c_%d", otherID), "b_"+bid, "s_"+bid
	var ownerID int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM users WHERE username=$1`, f.owner).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	set := func(v string) {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": v}})
	}
	keepIntegrations(t)

	// without a chat server, chat is off until the platform picks this system
	if cfg := anon.want(200, "", "GET", "/config", nil); cfg["chat"] != false {
		t.Fatalf("config: %v", cfg)
	}
	cust.want(409, "CHAT_OPENIM", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "hi"})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": "slack"}})
	set("own")
	t.Cleanup(func() { set("") })
	if cfg := anon.want(200, "", "GET", "/config", nil); cfg["chat"] != true {
		t.Fatalf("config: %v", cfg)
	}
	if l := cust.want(200, "", "POST", "/customer/chats/login", nil); l["user_id"] != cIM || l["engine"] != "own" || l["token"] != "" {
		t.Fatalf("customer login: %v", l)
	}

	desk := stream(t, owner, "/merchant/branches/"+bid+"/events")
	me := stream(t, cust, "/customer/events")
	otherMe := stream(t, other, "/customer/events")
	platform := stream(t, admin, "/admin/support/events")
	time.Sleep(300 * time.Millisecond)

	// the customer writes: kept, the store hears of it, and so do the customer's other pages
	m := cust.want(200, "", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": " can I change my order? ", "client_id": "w1"})
	if m["sendID"] != cIM || m["recvID"] != bIM || m["clientMsgID"] != "w1" || m["contentType"].(float64) != 101 ||
		m["textElem"].(map[string]any)["content"] != "can I change my order?" || m["seq"].(float64) == 0 {
		t.Fatalf("sent: %v", m)
	}
	if h := heard(desk, 3*time.Second); h == nil || h["u"] != bIM || h["p"] != cIM || h["r"] != nil {
		t.Fatalf("desk heard %v", h)
	}
	if h := heard(me, 3*time.Second); h == nil || h["u"] != cIM || h["p"] != bIM {
		t.Fatalf("customer's other pages heard %v", h)
	}
	if h := heard(otherMe, 500*time.Millisecond); h != nil {
		t.Fatalf("another customer heard %v", h)
	}
	// sent again with the same id (a retry after a lost answer): kept once
	cust.want(200, "", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "can I change my order?", "client_id": "w1"})
	cust.want(422, "VALIDATION", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "x", "client_id": "no spaces"})
	cust.want(422, "VALIDATION", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "x", "data": "{}"})
	cust.want(422, "VALIDATION", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "   "})
	// a customer writes to a store or to the platform, nobody else
	cust.want(404, "NOT_FOUND", "POST", "/customer/im/"+oIM+"/messages", map[string]any{"text": "hi"})
	cust.want(404, "NOT_FOUND", "GET", "/customer/im/"+oIM+"/messages", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/im/"+bIM+"/messages", nil)

	// the store reads it; the kitchen may not
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+bid+"/im/"+cIM+"/messages", nil)
	owner.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+bid+"/im/"+bIM+"/messages", nil)
	page := wire(t, owner.want(200, "", "GET", "/merchant/branches/"+bid+"/im/"+cIM+"/messages", nil))
	if len(page) != 1 || page[0]["sendID"] != cIM || page[0]["recvID"] != bIM {
		t.Fatalf("store reads: %v", page)
	}
	first := page[0]["seq"].(float64)

	// the store answers: who wrote is the sign-in's, kept for the store and not shown to the customer
	ans := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/im/"+cIM+"/messages", map[string]any{"text": "sure", "client_id": "s1"})
	if !wroteBy(ans["ex"], "O", ownerID) {
		t.Fatalf("the store's own page sees who wrote: %v", ans)
	}
	if h := heard(me, 3*time.Second); h == nil || h["u"] != cIM || h["p"] != bIM {
		t.Fatalf("customer heard %v", h)
	}
	page = wire(t, cust.want(200, "", "GET", fmt.Sprintf("/customer/im/%s/messages?after=%d", bIM, int64(first)), nil))
	if len(page) != 1 || page[0]["clientMsgID"] != "s1" || page[0]["sendID"] != bIM || names(page[0]["ex"]) {
		t.Fatalf("customer fetches what is new, without the staff's name: %v", page)
	}
	var kept string
	if err := a.DB.QueryRow(context.Background(), `SELECT m.ex->>'uid' FROM chat_messages m WHERE m.client_msg_id='s1'
		AND m.thread_id = (SELECT id FROM chat_threads WHERE customer_id=$1 AND branch_id=$2)`, custID, f.branchID).Scan(&kept); err != nil || kept != fmt.Sprint(ownerID) {
		t.Fatalf("the copy keeps who wrote: %q %v", kept, err)
	}
	// earlier messages, before the one the page knows
	page = wire(t, cust.want(200, "", "GET", "/customer/im/"+bIM+"/messages?before=s1", nil))
	if len(page) != 1 || page[0]["clientMsgID"] != "w1" {
		t.Fatalf("before: %v", page)
	}

	// read: the other side hears it
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	h := heard(desk, 3*time.Second)
	for h != nil && h["r"] == nil {
		h = heard(desk, 3*time.Second) // the store's own answer, heard by its other pages
	}
	if h == nil || h["u"] != bIM || h["p"] != cIM || h["r"] != true {
		t.Fatalf("desk heard %v", h)
	}

	// the store writes first only to someone who ordered lately
	owner.want(403, "CHAT_NO_ORDER", "POST", "/merchant/branches/"+bid+"/im/"+oIM+"/messages", map[string]any{"text": "hello"})
	// a customer the platform muted cannot write
	admin.want(200, "", "POST", fmt.Sprintf("/admin/chat-customers/%d/mute", custID), map[string]any{"muted": true})
	cust.want(403, "CHAT_MUTED", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "again"})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/chat-customers/%d/mute", custID), map[string]any{"muted": false})

	// support: the customer writes to the platform, an administrator answers
	cust.want(200, "", "POST", "/customer/im/p_1/messages", map[string]any{"text": "where is my refund?", "client_id": "p1"})
	if h := heard(platform, 3*time.Second); h == nil || h["u"] != "p_1" || h["p"] != cIM {
		t.Fatalf("platform heard %v", h)
	}
	if h := heard(desk, 500*time.Millisecond); h != nil {
		t.Fatalf("the store heard the customer write to the platform: %v", h)
	}
	page = wire(t, admin.want(200, "", "GET", "/admin/support/"+cIM+"/messages", nil))
	if len(page) != 1 || page[0]["sendID"] != cIM || page[0]["recvID"] != "p_1" {
		t.Fatalf("platform reads: %v", page)
	}
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages", map[string]any{"text": "on its way", "client_id": "p2"})
	page = wire(t, cust.want(200, "", "GET", "/customer/im/p_1/messages", nil))
	if len(page) != 2 || page[1]["sendID"] != "p_1" || names(page[1]["ex"]) {
		t.Fatalf("customer reads support: %v", page)
	}
	if st, _ := owner.do("GET", "/admin/support/"+cIM+"/messages", nil); st == 200 {
		t.Fatal("a store read the platform's conversation")
	}
	// a store writes to the platform from its desk
	owner.want(200, "", "POST", "/merchant/branches/"+bid+"/support/messages", map[string]any{"text": "payout question"})
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+bid+"/support/messages", map[string]any{"text": "me too"})
	if h := heardOf(platform, sIM); h == nil || h["u"] != "p_1" {
		t.Fatalf("platform heard %v", h)
	}
	page = wire(t, admin.want(200, "", "GET", "/admin/support/"+sIM+"/messages", nil))
	if len(page) != 1 || page[0]["sendID"] != sIM || !wroteBy(page[0]["ex"], "O", ownerID) {
		t.Fatalf("platform reads the store: %v", page)
	}
	admin.want(200, "", "POST", "/admin/support/"+sIM+"/messages", map[string]any{"text": "answered"})
	page = wire(t, owner.want(200, "", "GET", "/merchant/branches/"+bid+"/support/messages", nil))
	if len(page) != 2 || page[1]["sendID"] != "p_1" || names(page[1]["ex"]) || page[0]["ex"] == "" {
		t.Fatalf("the store reads support, the platform's staff unnamed: %v", page)
	}

	// back to the chat server: the pages are told to use it
	set("")
	cust.want(409, "CHAT_OPENIM", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "hi"})
}

// keepIntegrations puts back, after the test, what saving the settings
// builds again from the environment: the text and push senders, the router,
// whether maps are off, the translator. Without it the next tests of the
// package would run without maps (no Google key here), and the ones that
// count on map zones fail. Called before the test saves any setting, so
// that it runs after the test's own clean-up saved them back.
func keepIntegrations(t *testing.T) {
	t.Helper()
	sms, push, router, mapsOff, tr := a.SMS, a.Push, a.Router, a.MapsOff, a.Translator
	t.Cleanup(func() { a.SMS, a.Push, a.Router, a.MapsOff, a.Translator = sms, push, router, mapsOff, tr })
}
