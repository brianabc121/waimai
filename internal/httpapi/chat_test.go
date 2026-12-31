package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// sentLog is what this system sent by itself in a test (app.App.SendTap):
// from>to:ex, and what each said.
type sentLog struct {
	sent  []string
	texts []string
}

func watchSends(t *testing.T) *sentLog {
	t.Helper()
	l := &sentLog{}
	old := a.SendTap
	a.SendTap = func(from, to, _, text, ex string, send func() error) error {
		if err := send(); err != nil {
			return err
		}
		l.sent = append(l.sent, from+">"+to+":"+ex)
		l.texts = append(l.texts, text)
		return nil
	}
	t.Cleanup(func() { a.SendTap = old })
	return l
}

var msgSeq int

// deliver sends a message between two accounts as a page would, past the
// address and the sign-in: content is {"content": text} or {"data": card}.
// It returns the code it was refused with ("" when it went out).
func deliver(t *testing.T, from, to string, contentType int, content, ex, clientID string) string {
	t.Helper()
	if clientID == "" {
		msgSeq++
		clientID = fmt.Sprintf("m-%d-%d", time.Now().UnixNano(), msgSeq)
	}
	_, err := a.ChatDeliver(context.Background(), app.ChatIn{SendID: from, RecvID: to, ContentType: contentType, Content: content, Ex: ex, ClientMsgID: clientID})
	var ae *app.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &ae):
		return ae.Code
	}
	t.Fatalf("deliver %s>%s: %v", from, to, err)
	return ""
}

// say sends one text and returns the reason it was refused ("" when it went out).
func say(t *testing.T, from, to, text string, uid int64) string {
	t.Helper()
	ex := ""
	if uid != 0 {
		ex = fmt.Sprintf(`{"uid":%d}`, uid)
	}
	return sayEx(t, from, to, text, ex)
}

// sayEx is say with the message's extra as the browser sends it.
func sayEx(t *testing.T, from, to, text, ex string) string {
	t.Helper()
	time.Sleep(3 * time.Millisecond) // later than a "read" just before it, as real messages are
	content, _ := json.Marshal(map[string]string{"content": text})
	return deliver(t, from, to, 101, string(content), ex, "")
}

func TestChatOverHTTP(t *testing.T) {
	f := newFixture(t)
	anon, cust, other, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	custID, otherID := id(cust), id(other)
	cIM, oIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("c_%d", otherID), "b_"+bid
	var ownerID int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM users WHERE username=$1`, f.owner).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}

	// what each page chats as
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/chats/login", nil)
	if l := cust.want(200, "", "POST", "/customer/chats/login", nil); l["user_id"] != cIM || l["token"] != nil {
		t.Fatalf("customer login: %v", l)
	}
	if l := cashier.want(200, "", "POST", "/merchant/branches/"+bid+"/chats/login", nil); l["user_id"] != bIM {
		t.Fatalf("store login: %v", l)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+bid+"/chats/login", nil)

	// who may write to whom
	if why := say(t, cIM, oIM, "hi", 0); why != "VALIDATION" {
		t.Fatalf("customer to customer: %q", why)
	}
	if why := say(t, bIM, cIM, "hello", ownerID); why != "CHAT_NO_ORDER" {
		t.Fatalf("a store writes first only after an order: %q", why)
	}
	if why := say(t, cIM, bIM, "  ", 0); why != "VALIDATION" {
		t.Fatalf("empty message: %q", why)
	}
	if why := say(t, cIM, bIM, "can I change my order?", 0); why != "" {
		t.Fatalf("customer writes: %q", why)
	}
	if why := say(t, bIM, cIM, "sure", 0); why != "FORBIDDEN" {
		t.Fatalf("the store's answer needs a member of the desk: %q", why)
	}
	if why := say(t, bIM, cIM, "sure", f.riderID); why != "FORBIDDEN" {
		t.Fatalf("a rider cannot answer: %q", why)
	}

	// the customer's list and badge
	chat := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)
	if chat["peer"] != bIM || chat["enabled"] != true || chat["muted"] != false || chat["thread_id"].(float64) == 0 {
		t.Fatalf("customer chat: %v", chat)
	}
	if u := cust.want(200, "", "GET", "/customer/unread", nil); u["chats"].(float64) != 0 {
		t.Fatalf("own message is not unread: %v", u)
	}
	if u := anon.want(200, "", "GET", "/customer/unread", nil); u["total"].(float64) != 0 {
		t.Fatalf("anonymous unread: %v", u)
	}

	// the store's list
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+bid+"/chats", nil)
	sl := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil)
	rows := list(sl, "chats")
	if len(rows) != 1 || sl["unread"].(float64) != 1 {
		t.Fatalf("store chats: %v", sl)
	}
	row := rows[0].(map[string]any)
	if row["peer"] != cIM || row["last_text"] != "can I change my order?" || row["unread"].(float64) != 1 || row["order"] != nil {
		t.Fatalf("store chat row: %v", row)
	}
	if len(list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats?active=1", nil), "chats")) != 0 {
		t.Fatal("no open order yet")
	}

	// an order shows beside the conversation, and lets the store reach the other customer
	f.order(t, cust)
	f.order(t, other)
	sc := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID), nil)
	if sc["customer"] != "Ann" || sc["order"] == nil || len(list(sc, "orders")) != 1 || sc["order_count"].(float64) != 1 {
		t.Fatalf("store chat: %v", sc)
	}
	if len(list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats?active=1&q=ann", nil), "chats")) != 1 {
		t.Fatal("search by name with an open order")
	}
	if r := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/read", bid, custID), nil); r["read_id"].(float64) == 0 || r["unread"].(float64) != 0 {
		t.Fatalf("read to the last: %v", r)
	}
	if sl := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats?unread=1", nil); len(list(sl, "chats")) != 0 || sl["unread"].(float64) != 0 {
		t.Fatalf("read: %v", sl)
	}
	if chat := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil); chat["peer_read_id"].(float64) == 0 {
		t.Fatalf("the customer sees it was read: %v", chat)
	}
	if why := say(t, bIM, cIM, "sure, done", ownerID); why != "" {
		t.Fatalf("store answers: %q", why)
	}
	if why := say(t, bIM, oIM, "your rider is late", ownerID); why != "" {
		t.Fatalf("store writes first after an order: %q", why)
	}
	if u := cust.want(200, "", "GET", "/customer/unread", nil); u["chats"].(float64) != 1 || u["total"].(float64) < 1 {
		t.Fatalf("customer unread: %v", u)
	}
	cl := list(cust.want(200, "", "GET", "/customer/chats", nil), "chats")
	if len(cl) != 1 || cl[0].(map[string]any)["slug"] != f.slug || cl[0].(map[string]any)["unread"].(float64) != 1 || cl[0].(map[string]any)["count"].(float64) != 2 {
		t.Fatalf("customer chats: %v", cl)
	}
	// the chat page puts "1 new message" over the store's answer, and keeps the open order over the messages
	cc := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)
	if cc["unread"].(float64) != 1 || cc["close_time"] == nil || cc["address"] == nil {
		t.Fatalf("customer chat page: %v", cc)
	}
	if os := list(cc, "orders"); len(os) != 1 || os[0].(map[string]any)["open"] != true || os[0].(map[string]any)["done_at"] != nil || os[0].(map[string]any)["token"] == "" {
		t.Fatalf("the open order over the messages: %v", os)
	}
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	if cc := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil); cc["unread"].(float64) != 0 {
		t.Fatalf("read: %v", cc["unread"])
	}
	if u := cust.want(200, "", "GET", "/customer/unread", nil); u["chats"].(float64) != 0 {
		t.Fatalf("after reading: %v", u)
	}
	// another store's staff cannot see it
	g := newFixture(t)
	login(t, g.owner).want(404, "NOT_FOUND", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID), nil)
	login(t, g.owner).want(404, "NOT_FOUND", "GET", fmt.Sprintf("/merchant/branches/%d/chats/%d", g.branchID, custID), nil)

	// the platform sees every conversation, and looking is written down
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/chats", nil)
	al := admin.want(200, "", "GET", "/admin/chats?branch_id="+bid, nil)
	if al["total"].(float64) != 2 || len(list(al, "chats")) != 2 {
		t.Fatalf("admin chats: %v", al)
	}
	// by people, phones and orders: the words are kept sealed (docs/SECURITY_DESIGN.md §6.2.3)
	if got := list(admin.want(200, "", "GET", "/admin/chats?q=rider+is+late&branch_id="+bid, nil), "chats"); len(got) != 0 {
		t.Fatalf("search in messages: %v", got)
	}
	var otherPhone string
	if err := a.DB.QueryRow(context.Background(), `SELECT right(phone, 8) FROM customers WHERE id=$1`, otherID).Scan(&otherPhone); err != nil {
		t.Fatal(err)
	}
	if got := list(admin.want(200, "", "GET", "/admin/chats?q="+otherPhone+"&branch_id="+bid, nil), "chats"); len(got) != 1 ||
		int64(got[0].(map[string]any)["customer_id"].(float64)) != otherID {
		t.Fatalf("search by phone: %v", got)
	}
	threadID := int64(chat["thread_id"].(float64))
	ac := admin.want(200, "", "GET", fmt.Sprintf("/admin/chats/%d?reason=report", threadID), nil)
	msgs := list(ac, "messages")
	if len(msgs) != 2 || msgs[0].(map[string]any)["sender"] != "customer" || msgs[1].(map[string]any)["staff"] != "O" || ac["store_name"] != "H" {
		t.Fatalf("admin chat: %v", ac)
	}
	var views int
	if err := a.DB.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit_logs WHERE action='chat.view' AND target_id=$1`, threadID).Scan(&views); err != nil || views != 1 {
		t.Fatalf("audit of viewing: %d %v", views, err)
	}
	// the platform said why, on its "查看记录" page; its read-only view of
	// the store asks the same (docs/SECURITY_DESIGN.md SEC-8)
	if l := list(admin.want(200, "", "GET", fmt.Sprintf("/admin/view-logs?kind=store_chat&target_id=%d", threadID), nil), "logs"); len(l) != 1 ||
		l[0].(map[string]any)["reason"] != "report" || l[0].(map[string]any)["store"] != "H" {
		t.Fatalf("the note of viewing: %v", l)
	}
	admin.want(400, "VIEW_REASON", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID), nil)
	admin.want(400, "VIEW_REASON", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d?reason=other", bid, custID), nil)
	admin.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d?reason=other&note=complaint", bid, custID), nil)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/view-logs", nil)

	// the platform can stop a customer and close a store's chat
	admin.want(200, "", "POST", fmt.Sprintf("/admin/chat-customers/%d/mute", custID), map[string]any{"muted": true})
	if why := say(t, cIM, bIM, "hello?", 0); why != "CHAT_MUTED" {
		t.Fatalf("muted: %q", why)
	}
	if chat := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil); chat["muted"] != true {
		t.Fatalf("muted flag: %v", chat)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/chat-customers/%d/mute", custID), map[string]any{"muted": false})
	admin.want(200, "", "POST", "/admin/chat-stores/"+bid, map[string]any{"enabled": false})
	if why := say(t, cIM, bIM, "hello?", 0); why != "CHAT_CLOSED" {
		t.Fatalf("closed: %q", why)
	}
	admin.want(200, "", "POST", "/admin/chat-stores/"+bid, map[string]any{"enabled": true})

	// too many messages in a minute
	for i := 0; i < 20; i++ {
		say(t, oIM, bIM, fmt.Sprintf("spam %d", i), 0)
	}
	if why := say(t, oIM, bIM, "one more", 0); why != "CHAT_TOO_FAST" {
		t.Fatalf("rate: %q", why)
	}
}

// card sends a picture or an order card, like say.
func card(t *testing.T, from, to string, c map[string]any, uid int64) string {
	t.Helper()
	data, _ := json.Marshal(c)
	content, _ := json.Marshal(map[string]string{"data": string(data)})
	ex := ""
	if uid != 0 {
		ex = fmt.Sprintf(`{"uid":%d}`, uid)
	}
	return deliver(t, from, to, 110, string(content), ex, "")
}

// raw posts a body as it is (an uploaded picture) and returns the status and the answer.
func raw(t *testing.T, c *client, path string, body []byte) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", server.URL+"/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("X-Requested-With", "test")
	req.Header.Set("X-Forwarded-For", c.ip)
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// Pictures, order cards, quick replies and the closed store's own answer.
func TestChatCards(t *testing.T) {
	f := newFixture(t)
	im := watchSends(t)
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	custID, otherID := id(cust), id(other)
	cIM, oIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("c_%d", otherID), "b_"+bid
	ownerID := int64(owner.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 400)...)

	// a picture is uploaded first, then sent by its token
	if st, _ := raw(t, cust, "/customer/chats/"+f.slug+"/images", []byte("GIF89a")); st != 422 {
		t.Fatalf("not a JPEG: %d", st)
	}
	st, up := raw(t, cust, "/customer/chats/"+f.slug+"/images", jpeg)
	if st != 200 || up["token"] == "" {
		t.Fatalf("upload: %d %v", st, up)
	}
	token := up["token"].(string)
	if why := card(t, oIM, bIM, map[string]any{"t": "image", "token": token}, 0); why != "VALIDATION" {
		t.Fatalf("somebody else's picture: %q", why)
	}
	if why := card(t, cIM, bIM, map[string]any{"t": "image", "token": "nope"}, 0); why != "VALIDATION" {
		t.Fatalf("a picture that was never uploaded: %q", why)
	}
	if why := card(t, cIM, bIM, map[string]any{"t": "poll"}, 0); why != "VALIDATION" {
		t.Fatalf("an unknown card: %q", why)
	}
	if why := card(t, cIM, bIM, map[string]any{"t": "image", "token": token}, 0); why != "" {
		t.Fatalf("the picture: %q", why)
	}
	// the two sides and the platform open the picture; its address alone
	// opens nothing, nor does it for another customer or the kitchen
	// (docs/SECURITY_DESIGN.md SEC-7)
	for _, who := range []*client{cust, owner, cashier, admin} {
		if st, h, _ := who.raw("/chat-images/" + token); st != 200 || h.Get("Content-Type") != "image/jpeg" {
			t.Fatalf("the picture is served to its sides: %d %v", st, h)
		}
		// kept by the browser of its two sides alone, never the platform's
		// (docs/IM_PERF_DESIGN.md LT12)
		if who == admin {
			keptBy(t, who, "/chat-images/"+token, "private, no-store")
			keptBy(t, who, "/chat-images/"+token+"?small=1", "private, no-store")
			continue
		}
		keptBy(t, who, "/chat-images/"+token, "private, max-age=300")
		keptBy(t, who, "/chat-images/"+token+"?small=1", "private, max-age=86400")
	}
	for _, who := range []*client{newClient(t), other, kitchen} {
		for _, q := range []string{"", "?small=1"} {
			if st, h, _ := who.raw("/chat-images/" + token + q); st != 404 || !strings.Contains(h.Get("Cache-Control"), "no-store") {
				t.Fatalf("the picture%s to someone else: %d %v", q, st, h)
			}
		}
	}
	row := list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil), "chats")[0].(map[string]any)
	if row["last_kind"] != "image" || row["last_text"] != "" {
		t.Fatalf("the list says a picture came: %v", row)
	}

	// the store's side uploads to the conversation with that customer
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+bid+"/chat-setup", nil)
	if st, _ := raw(t, kitchen, fmt.Sprintf("/merchant/branches/%s/chats/%d/images", bid, custID), jpeg); st != 403 {
		t.Fatalf("the kitchen cannot upload: %d", st)
	}
	st, up = raw(t, cashier, fmt.Sprintf("/merchant/branches/%s/chats/%d/images", bid, custID), jpeg)
	if st != 200 {
		t.Fatalf("store upload: %d %v", st, up)
	}
	if why := card(t, bIM, cIM, map[string]any{"t": "image", "token": up["token"]}, ownerID); why != "" {
		t.Fatalf("the store's picture: %q", why)
	}

	// an order card: only an order this customer placed with this store
	orderID, orderToken := f.order(t, cust)
	otherOrder, _ := f.order(t, other)
	if why := card(t, cIM, bIM, map[string]any{"t": "order", "order": otherOrder}, 0); why != "VALIDATION" {
		t.Fatalf("somebody else's order: %q", why)
	}
	if why := card(t, cIM, bIM, map[string]any{"t": "order", "order": orderID}, 0); why != "" {
		t.Fatalf("the order card: %q", why)
	}
	chat := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)
	orders := list(chat, "orders")
	if len(orders) != 1 || orders[0].(map[string]any)["token"] != orderToken {
		t.Fatalf("the customer's orders with the store, with their links: %v", orders)
	}
	sc := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID), nil)
	if o := list(sc, "orders"); len(o) != 1 || o[0].(map[string]any)["token"] != nil {
		t.Fatalf("the store sees the order without the customer's link: %v", o)
	}
	// the customer's page names orders by their numbers, never by our running
	// ids (docs/ORDER_NO_DESIGN.md §5.2); the store's keeps the id
	var orderNo, otherNo string
	if err := a.DB.QueryRow(context.Background(), `SELECT order_no FROM orders WHERE id=$1`, orderID).Scan(&orderNo); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.QueryRow(context.Background(), `SELECT order_no FROM orders WHERE id=$1`, otherOrder).Scan(&otherNo); err != nil {
		t.Fatal(err)
	}
	if o := orders[0].(map[string]any); o["order_no"] != orderNo || o["id"] != nil {
		t.Fatalf("the customer's order in the chat: %v", o)
	}
	if o := list(sc, "orders")[0].(map[string]any); o["order_no"] != orderNo || int64(o["id"].(float64)) != orderID {
		t.Fatalf("the store's order in the chat: %v", o)
	}
	for _, no := range []string{otherNo, "20261215123541482912", "123"} {
		if why := card(t, cIM, bIM, map[string]any{"t": "order", "no": no}, 0); why != "VALIDATION" {
			t.Fatalf("an order card naming %s: %q", no, why)
		}
	}
	if why := card(t, cIM, bIM, map[string]any{"t": "order", "no": orderNo[:8] + " " + orderNo[8:]}, 0); why != "" {
		t.Fatalf("the order card by its number: %q", why)
	}
	orderCards := func(self, peer string) []map[string]any {
		msgs, _, err := a.ChatMessages(context.Background(), self, peer, app.ChatQuery{})
		if err != nil {
			t.Fatal(err)
		}
		var out []map[string]any
		for _, m := range msgs {
			if m.CustomElem == nil {
				continue
			}
			var c map[string]any
			_ = json.Unmarshal([]byte(m.CustomElem.Data), &c)
			if c["t"] == "order" {
				out = append(out, c)
			}
		}
		return out
	}
	if cs := orderCards(cIM, bIM); len(cs) != 2 || cs[0]["no"] != orderNo || cs[1]["no"] != orderNo || cs[0]["order"] != nil || cs[1]["order"] != nil {
		t.Fatalf("the customer's order cards: %v", cs)
	}
	if cs := orderCards(bIM, cIM); len(cs) != 2 || cs[1]["no"] != orderNo || int64(cs[1]["order"].(float64)) != orderID {
		t.Fatalf("the store's order cards: %v", cs)
	}
	admin.want(400, "VIEW_REASON", "GET", fmt.Sprintf("/admin/chats/%d", int64(chat["thread_id"].(float64))), nil)
	ac := admin.want(200, "", "GET", fmt.Sprintf("/admin/chats/%d?reason=report", int64(chat["thread_id"].(float64))), nil)
	msgs := list(ac, "messages")
	// an order card: the order's number (the 订单查询 page opens it) and the store's own
	if len(msgs) != 4 || msgs[0].(map[string]any)["body"] != "/api/v1/chat-images/"+token || msgs[2].(map[string]any)["order_no"] != orderNo ||
		msgs[3].(map[string]any)["order_no"] != orderNo || msgs[3].(map[string]any)["public_no"] == "" {
		t.Fatalf("the platform sees the picture and the order: %v", msgs)
	}

	// "message the customer" on the order desk
	if got := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chat-order/%d", bid, orderID), nil); int64(got["customer_id"].(float64)) != custID {
		t.Fatalf("the order's customer: %v", got)
	}
	owner.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+bid+"/chat-order/999999", nil)

	// the conversations' search boxes find by the order number too, with its
	// spaces or not (docs/ORDER_NO_DESIGN.md §6.3); a wrong check digit finds nothing
	spaced := url.QueryEscape(orderNo[:8] + " " + orderNo[8:14] + " " + orderNo[14:])
	wrong := orderNo[:19] + string('0'+(orderNo[19]-'0'+1)%10)
	thread := chat["thread_id"].(float64)
	for _, q := range []string{orderNo, spaced} {
		if got := list(admin.want(200, "", "GET", "/admin/chats?q="+q, nil), "chats"); len(got) != 1 || got[0].(map[string]any)["id"] != thread {
			t.Fatalf("the platform finds the conversation by %s: %v", q, got)
		}
		if got := list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats?q="+q, nil), "chats"); len(got) != 1 {
			t.Fatalf("the store finds the conversation by %s: %v", q, got)
		}
	}
	if got := list(admin.want(200, "", "GET", "/admin/chats?q="+wrong, nil), "chats"); len(got) != 0 {
		t.Fatalf("a wrong number: %v", got)
	}

	// quick replies: the desk keeps them
	q := cashier.want(200, "", "POST", "/merchant/branches/"+bid+"/chat-quick-replies", map[string]any{"body": "  on its way  "})
	cashier.want(422, "VALIDATION", "POST", "/merchant/branches/"+bid+"/chat-quick-replies", map[string]any{"body": " "})
	su := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chat-setup", nil)
	if qs := list(su, "quick_replies"); len(qs) != 1 || qs[0].(map[string]any)["body"] != "on its way" || su["auto_reply_on"] != true {
		t.Fatalf("setup: %v", su)
	}
	cashier.want(200, "", "DELETE", fmt.Sprintf("/merchant/branches/%s/chat-quick-replies/%d", bid, int64(q["id"].(float64))), nil)

	// a closed store answers by itself, once in a while; an open one does not
	if len(im.sent) != 0 {
		t.Fatalf("an open store does not answer by itself: %v", im.sent)
	}
	cashier.want(403, "FORBIDDEN", "PUT", "/merchant/branches/"+bid+"/chat-auto-reply", map[string]any{"on": true, "text": "x"})
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/chat-auto-reply", map[string]any{"on": true, "text": "back at nine"})
	if _, err := a.DB.Exec(context.Background(), `UPDATE branches SET paused=true WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	say(t, cIM, bIM, "anyone there?", 0)
	say(t, cIM, bIM, "hello?", 0)
	// it went out without a member of staff, and is kept
	if len(im.sent) != 1 || im.sent[0] != bIM+">"+cIM+`:{"auto":true}` || im.texts[0] != "back at nine" {
		t.Fatalf("one automatic answer: %v", im.sent)
	}
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/chat-auto-reply", map[string]any{"on": false, "text": ""})
	say(t, oIM, bIM, "hi", 0)
	if len(im.sent) != 1 {
		t.Fatalf("switched off: %v", im.sent)
	}
}

type sentPush struct {
	token string
	m     app.PushMessage
}

// fakePush and fakeSMS remember what would have gone out.
type fakePush struct{ sent []sentPush }

func (f *fakePush) Send(_ context.Context, d app.Device, m app.PushMessage) error {
	f.sent = append(f.sent, sentPush{d.Token, m})
	return nil
}

type fakeSMS struct{ sent []string }

func (f *fakeSMS) Send(_ context.Context, phone, msg string) error {
	f.sent = append(f.sent, phone+" "+msg)
	return nil
}

// Reminders for messages nobody read, blocks, reports and what is thrown away.
func TestChatAlerts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	push, sms := &fakePush{}, &fakeSMS{}
	oldSMS, oldPush := a.SMS, a.Push
	a.SMS, a.Push = sms, map[string]app.PushSender{"web": push}
	t.Cleanup(func() { a.SMS, a.Push = oldSMS, oldPush })
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	ownerID := int64(owner.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	// due runs the reminders that are waiting as if their time had come
	due := func() {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='chat_alert' AND status='pending'`); err != nil {
			t.Fatal(err)
		}
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET notify_sms=true WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}

	// the desk: the owner's browser asked for reminders, the kitchen's does not count
	sub := func(name string) string {
		return `{"endpoint":"https://fcm.googleapis.com/fcm/send/` + name + `","keys":{}}`
	}
	owner.want(200, "", "POST", "/rider/devices", map[string]any{"platform": "web", "token": sub("owner"), "app_version": "web"})
	kitchen.want(200, "", "POST", "/rider/devices", map[string]any{"platform": "web", "token": sub("kitchen"), "app_version": "web"})
	if why := say(t, cIM, bIM, "hello", 0); why != "" {
		t.Fatal(why)
	}
	say(t, cIM, bIM, "anyone?", 0) // rides on the first reminder
	due()
	if len(push.sent) != 1 || push.sent[0].token != sub("owner") || !strings.Contains(push.sent[0].m.URL, fmt.Sprintf("/merchant/messages?c=%d", custID)) ||
		strings.Contains(push.sent[0].m.Body+push.sent[0].m.Title, "hello") {
		t.Fatalf("one reminder to the desk, without the text: %+v", push.sent)
	}
	// a message that was read in time brings no reminder
	push.sent = nil
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/read", bid, custID), nil)
	say(t, cIM, bIM, "third", 0)
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/read", bid, custID), nil)
	due()
	if len(push.sent) != 0 {
		t.Fatalf("read in time: %+v", push.sent)
	}

	// the customer: no browser and an order under way, so a text, once per order
	f.order(t, cust)
	sms.sent = nil
	say(t, bIM, cIM, "we are out of rice", ownerID)
	due()
	if len(sms.sent) != 1 || strings.Contains(sms.sent[0], "rice") {
		t.Fatalf("one text without the message: %v", sms.sent)
	}
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	say(t, bIM, cIM, "noodles instead?", ownerID)
	due()
	if len(sms.sent) != 1 {
		t.Fatalf("one text per order: %v", sms.sent)
	}
	// with a browser that asked for reminders: a push, and no text
	cust.want(422, "VALIDATION", "POST", "/customer/devices", map[string]any{"token": "nonsense"})
	dev := cust.want(200, "", "POST", "/customer/devices", map[string]any{"token": sub("cust")})
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	push.sent = nil
	say(t, bIM, cIM, "still there?", ownerID)
	due()
	if len(push.sent) != 1 || push.sent[0].token != sub("cust") || push.sent[0].m.URL != "/chat/"+f.slug || len(sms.sent) != 1 {
		t.Fatalf("a push to the customer: %+v %v", push.sent, sms.sent)
	}
	// "no reminders about this store"
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/quiet", map[string]any{"quiet": true})
	if cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)["quiet"] != true {
		t.Fatal("quiet is remembered")
	}
	push.sent = nil
	say(t, bIM, cIM, "hello?", ownerID)
	due()
	if len(push.sent) != 0 {
		t.Fatalf("quiet: %+v", push.sent)
	}
	cust.want(200, "", "DELETE", fmt.Sprintf("/customer/devices/%d", int64(dev["id"].(float64))), nil)

	// the customer takes the conversation off their list; the next message brings it back
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/hide", nil)
	if l := list(cust.want(200, "", "GET", "/customer/chats", nil), "chats"); len(l) != 0 {
		t.Fatalf("hidden: %v", l)
	}
	if l := list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil), "chats"); len(l) != 1 {
		t.Fatalf("the store still has it: %v", l)
	}
	say(t, bIM, cIM, "back", ownerID)
	if l := list(cust.want(200, "", "GET", "/customer/chats", nil), "chats"); len(l) != 1 {
		t.Fatalf("back on the list: %v", l)
	}

	// the store blocks the customer: they cannot write, the store still can
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/block", bid, custID), map[string]any{"blocked": true})
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/block", bid, custID), map[string]any{"blocked": true})
	if why := say(t, cIM, bIM, "hey", 0); why != "CHAT_BLOCKED" {
		t.Fatalf("blocked: %q", why)
	}
	if why := say(t, bIM, cIM, "sorry", ownerID); why != "" {
		t.Fatalf("the store writes: %q", why)
	}
	if owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID), nil)["blocked"] != true {
		t.Fatal("the pane says blocked")
	}
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/block", bid, custID), map[string]any{"blocked": false})
	if why := say(t, cIM, bIM, "hey", 0); why != "" {
		t.Fatalf("unblocked: %q", why)
	}

	// both sides report; the platform sees it marked and deals with it
	cust.want(422, "VALIDATION", "POST", "/customer/chats/"+f.slug+"/report", map[string]any{"reason": "nope"})
	cust.want(422, "VALIDATION", "POST", "/customer/chats/"+f.slug+"/report", map[string]any{"reason": "other"})
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/report", map[string]any{"reason": "abuse", "detail": "rude"})
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/report", map[string]any{"reason": "abuse", "detail": "again"}) // kept as one
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/report", bid, custID), map[string]any{"reason": "spam"})
	l := admin.want(200, "", "GET", "/admin/chats?reported=1&branch_id="+bid, nil)
	rows := list(l, "chats")
	if len(rows) != 1 || rows[0].(map[string]any)["reports"].(float64) != 2 || l["reported"].(float64) < 1 {
		t.Fatalf("reported conversations: %v", l)
	}
	tid := int64(rows[0].(map[string]any)["id"].(float64))
	if r := list(admin.want(200, "", "GET", fmt.Sprintf("/admin/chats/%d?reason=report", tid), nil), "report_list"); len(r) != 2 || r[0].(map[string]any)["reported_by"] != "store" {
		t.Fatalf("the reports: %v", r)
	}
	var storeReports int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM store_reports WHERE branch_id=$1`, f.branchID).Scan(&storeReports); err != nil || storeReports != 1 {
		t.Fatalf("the customer's report joins the store's reports: %d %v", storeReports, err)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/chats/%d/reports/resolve", tid), nil)
	admin.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/admin/chats/%d/reports/resolve", tid), nil)
	if rows := list(admin.want(200, "", "GET", "/admin/chats?reported=1&branch_id="+bid, nil), "chats"); len(rows) != 0 {
		t.Fatalf("dealt with: %v", rows)
	}

	// old messages go, except in a conversation whose report is recent
	if _, err := a.DB.Exec(ctx, `UPDATE chat_messages SET sent_at = now() - interval '200 days' WHERE thread_id=$1`, tid); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		t.Helper()
		if err := a.Cleanup(ctx); err != nil {
			t.Fatal(err)
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_messages WHERE thread_id=$1`, tid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() == 0 {
		t.Fatal("a conversation reported lately is kept")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE chat_reports SET resolved_at = now() - interval '100 days' WHERE thread_id=$1`, tid); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Fatalf("old messages are deleted: %d left", n)
	}
}

// TestChatBrands: a customer writes to a brand (docs/MULTI_BRAND_DESIGN.md §9).
// The conversation is the store's; the desk sees which brand's page the
// customer wrote from, and can list one brand's conversations.
func TestChatBrands(t *testing.T) {
	f := newFixture(t)
	cust, owner := verifiedCustomer(t), login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	code := fmt.Sprintf("CB%05d", time.Now().UnixNano()/1000%100000)
	br := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/brands",
		map[string]any{"name": "好吃党", "code": code, "delivery": true, "color": "#1d7a4f"})
	hcd := int64(br["id"].(float64))
	main := int64(0)
	for _, x := range owner.want(200, "", "GET", "/merchant/branches/"+bid+"/brands", nil)["brands"].([]any) {
		if m := x.(map[string]any); m["is_main"] == true {
			main = int64(m["id"].(float64))
		}
	}

	// The chat opened on 好吃党's page says so; the customer's messages carry it.
	chat := cust.want(200, "", "GET", "/customer/chats/"+br["slug"].(string), nil)
	if int64(chat["brand_id"].(float64)) != hcd || chat["store_name"] != "好吃党" || chat["peer"] != bIM {
		t.Fatalf("brand chat: %v", chat)
	}
	if why := sayEx(t, cIM, bIM, "辣椒炒肉还有吗", fmt.Sprintf(`{"brand":%d}`, hcd)); why != "" {
		t.Fatalf("customer writes to 好吃党: %q", why)
	}
	if why := sayEx(t, cIM, bIM, "x", `{"brand":999999999}`); why != "VALIDATION" {
		t.Fatalf("another store's brand: %q", why)
	}
	row := func(q string) []any {
		return list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats"+q, nil), "chats")
	}
	rows := row("")
	if len(rows) != 1 {
		t.Fatalf("store chats: %v", rows)
	}
	r := rows[0].(map[string]any)
	if int64(r["brand_id"].(float64)) != hcd || r["brand_name"] != "好吃党" || r["brand_color"] != "#1d7a4f" {
		t.Fatalf("the desk sees the brand: %v", r)
	}
	if len(row(fmt.Sprintf("?brand=%d", hcd))) != 1 || len(row(fmt.Sprintf("?brand=%d", main))) != 0 {
		t.Fatal("one brand's conversations")
	}
	sc := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID), nil)
	if sc["brand_name"] != "好吃党" {
		t.Fatalf("conversation header: %v", sc)
	}
	// the customer's own list names the brand and its page
	cl := list(cust.want(200, "", "GET", "/customer/chats", nil), "chats")
	if c := cl[0].(map[string]any); c["store_name"] != "好吃党" || c["slug"] != br["slug"] {
		t.Fatalf("customer's list: %v", c)
	}

	// The same customer writes from the main brand's page: the conversation follows.
	if why := sayEx(t, cIM, bIM, "还有一份堂食的问题", fmt.Sprintf(`{"brand":%d}`, main)); why != "" {
		t.Fatalf("customer writes to the main brand: %q", why)
	}
	if len(row(fmt.Sprintf("?brand=%d", main))) != 1 || len(row(fmt.Sprintf("?brand=%d", hcd))) != 0 {
		t.Fatal("the conversation is with the brand last written to")
	}
	// The store's answer keeps the conversation's brand, and every message records its own.
	var brands []int64
	rs, err := a.DB.Query(context.Background(), `SELECT m.brand_id FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.customer_id=$1 ORDER BY m.id`, custID)
	if err != nil {
		t.Fatal(err)
	}
	for rs.Next() {
		var b int64
		if err := rs.Scan(&b); err != nil {
			t.Fatal(err)
		}
		brands = append(brands, b)
	}
	rs.Close()
	if len(brands) != 2 || brands[0] != hcd || brands[1] != main {
		t.Fatalf("message brands: %v", brands)
	}
}

// docs/CODE_REVIEW_FIX_PLAN.md H06 (the small fix): someone who works on some
// brands cannot open or mark read another brand's conversation by its
// number; and what they may see changes with their brands at once.
func TestChatBrandScope(t *testing.T) {
	f := newFixture(t)
	cust, owner := verifiedCustomer(t), login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	code := fmt.Sprintf("CS%05d", time.Now().UnixNano()/1000%100000)
	br := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/brands",
		map[string]any{"name": "好吃党", "code": code, "delivery": true})
	other := int64(br["id"].(float64))
	main := int64(0)
	for _, x := range owner.want(200, "", "GET", "/merchant/branches/"+bid+"/brands", nil)["brands"].([]any) {
		if m := x.(map[string]any); m["is_main"] == true {
			main = int64(m["id"].(float64))
		}
	}
	// a cashier who works on the new brand only
	limited := uniq("lc")
	st := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/staff",
		map[string]any{"username": limited, "password": "password1", "display_name": "L", "role": "cashier"})
	sid := fmt.Sprintf("%.0f", st["id"].(float64))
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/staff/"+sid+"/brands", map[string]any{"brand_ids": []any{other}})
	desk := login(t, limited)

	// the customer talks to the main brand: not the limited cashier's business
	if why := sayEx(t, cIM, bIM, "在吗", fmt.Sprintf(`{"brand":%d}`, main)); why != "" {
		t.Fatalf("customer writes: %q", why)
	}
	url := fmt.Sprintf("/merchant/branches/%s/chats/%d", bid, custID)
	if n := len(list(desk.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil), "chats")); n != 0 {
		t.Fatalf("the list shows %d conversations of another brand", n)
	}
	desk.want(403, "FORBIDDEN", "GET", url, nil)
	desk.want(403, "FORBIDDEN", "POST", url+"/read", nil)
	// nor blocking, reporting or a picture for it (CODEX_REVIEW_979ad91 H2)
	desk.want(403, "FORBIDDEN", "POST", url+"/block", map[string]any{"blocked": true})
	desk.want(403, "FORBIDDEN", "POST", url+"/report", map[string]any{"reason": "spam"})
	desk.want(403, "FORBIDDEN", "POST", url+"/images", nil)
	var unread int
	if err := a.DB.QueryRow(context.Background(), `SELECT store_unread FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`,
		f.branchID, custID).Scan(&unread); err != nil || unread != 1 {
		t.Fatalf("the refused read changed the conversation: unread %d, %v", unread, err)
	}
	owner.want(200, "", "GET", url, nil)
	// the conversation moves to the cashier's brand: now it is theirs
	if why := sayEx(t, cIM, bIM, "换个牌子问", fmt.Sprintf(`{"brand":%d}`, other)); why != "" {
		t.Fatalf("customer writes to the other brand: %q", why)
	}
	desk.want(200, "", "GET", url, nil)
	desk.want(200, "", "POST", url+"/read", nil)

	// every request is judged by the person's brands as they are then:
	// limited to a brand the customer never dealt with, the conversation is
	// no longer theirs; one they dealt with before (the main brand they
	// first wrote to) still opens it (codex review 08d6ec0 H02)
	third := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/brands",
		map[string]any{"name": "第三家", "code": fmt.Sprintf("CT%05d", time.Now().UnixNano()/1000%100000), "delivery": true})
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/staff/"+sid+"/brands", map[string]any{"brand_ids": []any{third["id"]}})
	desk.want(403, "FORBIDDEN", "GET", url, nil)
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/staff/"+sid+"/brands", map[string]any{"brand_ids": []any{main}})
	desk.want(200, "", "GET", url, nil)
	owner.want(200, "", "PATCH", "/merchant/branches/"+bid+"/staff/"+sid, map[string]any{"active": false})
	desk.want(401, "UNAUTHENTICATED", "GET", "/merchant/branches/"+bid+"/chats", nil)
}
