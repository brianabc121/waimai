package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// The engine that carries the store chats and platform support
// (docs/IM_UX_DESIGN.md §11.4, Q1). Either OpenIM, as before: the browsers
// talk to it and it calls back (ChatBeforeSend, ChatAfterSend); or this
// system's own API and event stream: a message is checked and kept by the
// same two functions, called here in turn, and the other side hears of it
// over its event stream. The platform picks it in 密钥设置 (CHAT_ENGINE).
// The copy in chat_messages and support_messages is the same either way, so
// switching back and forth loses nothing.

const (
	chatOpenIM = "openim"
	chatOwn    = "own"
)

func chatEngineOf(v string) string {
	if v == chatOwn {
		return chatOwn
	}
	return chatOpenIM
}

// ChatOwn reports whether the store chats go through this system now.
func (a *App) ChatOwn() bool { return chatEngineOf(a.settingValue("CHAT_ENGINE")) == chatOwn }

// im is the engine in use; nil when chat is off (OpenIM chosen, none set up).
func (a *App) im() IM {
	if a.ChatOwn() {
		return ownIM{a}
	}
	return a.IM
}

// ownIM is the engine without a chat server: no accounts nor tokens, a
// message goes straight through the rules and into the copy.
type ownIM struct{ a *App }

func (ownIM) EnsureUser(context.Context, string, string) error  { return nil }
func (ownIM) UserToken(context.Context, string) (string, error) { return "", nil }
func (ownIM) Check(context.Context) error                       { return nil }
func (ownIM) Logout(context.Context, string) error              { return nil }

// MarkRead tells peer's pages that userID has read their messages: the ✓✓.
func (o ownIM) MarkRead(ctx context.Context, userID, peer string) error {
	o.a.tellChat(ctx, peer, userID, true)
	return nil
}

func (o ownIM) SendText(ctx context.Context, from, to, text, ex string) error {
	c, _ := json.Marshal(map[string]string{"content": text})
	_, err := o.a.ownSend(ctx, ChatHook{SendID: from, RecvID: to, ContentType: imText, Content: string(c), Ex: ex})
	return err
}

func (o ownIM) SendCustom(ctx context.Context, from, to, data, ex string) error {
	c, _ := json.Marshal(map[string]string{"data": data})
	_, err := o.a.ownSend(ctx, ChatHook{SendID: from, RecvID: to, ContentType: imCustom, Content: string(c), Ex: ex})
	return err
}

// ownSend checks a message, keeps it and tells both sides: what OpenIM and
// its two callbacks did. A message sent again with the same client id is
// kept once: the copy keeps one message for each sender, conversation and id.
func (a *App) ownSend(ctx context.Context, h ChatHook) (ChatHook, error) {
	if h.ClientMsgID == "" {
		h.ClientMsgID = "srv-" + randomHex(8)
	}
	h.SessionType = 1
	h.ServerMsgID = "own-" + h.SendID + "-" + h.RecvID + "-" + h.ClientMsgID
	h.SendTime = time.Now().UnixMilli()
	if err := a.ChatBeforeSend(ctx, h); err != nil {
		return h, err
	}
	if err := a.ChatAfterSend(ctx, h); err != nil {
		return h, err
	}
	a.tellChat(ctx, h.RecvID, h.SendID, false)
	a.tellChat(ctx, h.SendID, h.RecvID, false) // the sender's other pages
	return h, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ChatHint tells a page that a conversation has something new: messages, or
// that the other side read. It carries no message (a hint can be lost; the
// page fetches what is new).
type ChatHint struct {
	To   string `json:"u"` // the account whose page this is for
	Peer string `json:"p"` // the other side of the conversation
	Read bool   `json:"r,omitempty"`
}

// tellChat sends a hint to the pages of account to, about its conversation with peer.
func (a *App) tellChat(ctx context.Context, to, peer string, read bool) {
	ev := Event{Chat: &ChatHint{To: to, Peer: peer, Read: read}}
	switch kind, id := imParty(to); kind {
	case "customer":
		ev.CustomerID = id
	case "store", "desk":
		ev.BranchID = id
	case "platform":
		ev.Platform = true
	default:
		return
	}
	_ = notify(ctx, a.DB, ev)
}

// keptEx is what is kept of a message's ex: a JSON object of a fair size,
// else nothing.
func keptEx(ex string) *string {
	if len(ex) == 0 || len(ex) > 8<<10 {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(ex), &m) != nil || len(m) == 0 {
		return nil
	}
	return &ex
}

// ---- what the pages read and send ----

// ChatWire is a message as the chat pages read it: the shape OpenIM gives
// them, so that a page reads both engines' messages the same way.
type ChatWire struct {
	Seq         int64       `json:"seq"` // this system's number of it: what "after" counts from
	ClientMsgID string      `json:"clientMsgID"`
	SendID      string      `json:"sendID"`
	RecvID      string      `json:"recvID"`
	ContentType int         `json:"contentType"`
	TextElem    *wireText   `json:"textElem,omitempty"`
	CustomElem  *wireCustom `json:"customElem,omitempty"`
	Ex          string      `json:"ex"`
	SendTime    int64       `json:"sendTime"`
	Status      int         `json:"status"` // 2: sent
}
type wireText struct {
	Content string `json:"content"`
}
type wireCustom struct {
	Data string `json:"data"`
}

// chatConv is one conversation as an account sees it.
type chatConv struct {
	support    bool
	self, peer string
	// a store chat: its customer and store; support: the party (c_ or s_)
	customerID, branchID int64
	party                string
}

// convOf works out the conversation between self and peer: a customer and a
// store, or the platform and a customer or a store.
func convOf(self, peer string) (*chatConv, error) {
	sk, sid := imParty(self)
	pk, pid := imParty(peer)
	c := &chatConv{self: self, peer: peer}
	switch {
	case sk == "customer" && pk == "store":
		c.customerID, c.branchID = sid, pid
	case sk == "store" && pk == "customer":
		c.customerID, c.branchID = pid, sid
	case self == platformIM && (pk == "customer" || pk == "desk"):
		c.support, c.party = true, peer
	case peer == platformIM && (sk == "customer" || sk == "desk"):
		c.support, c.party = true, self
	default:
		return nil, ErrNotFound
	}
	return c, nil
}

// sideOf is who the sender column names, as an account.
func (c *chatConv) account(sender string) string {
	if c.support {
		if sender == "platform" {
			return platformIM
		}
		return c.party
	}
	if sender == "customer" {
		return customerIM(c.customerID)
	}
	return branchIM(c.branchID)
}

const chatPage = 30

// ChatMessages reads a page of the conversation between self and peer, oldest
// first: the latest, those before the message before names (an id the page
// knows it by), or those after the number after. end: nothing older.
func (a *App) ChatMessages(ctx context.Context, self, peer, before string, after int64) ([]ChatWire, bool, error) {
	c, err := convOf(self, peer)
	if err != nil {
		return nil, false, err
	}
	table, where, args := "chat_messages m JOIN chat_threads t ON t.id=m.thread_id", "t.customer_id=$1 AND t.branch_id=$2", []any{c.customerID, c.branchID}
	if k, _ := imParty(self); k == "customer" {
		// what came before the customer removed the conversation is gone for them
		where += " AND m.sent_at > COALESCE(t.customer_hidden_at, '-infinity')"
	}
	if c.support {
		table, where, args = "support_messages m JOIN support_threads t ON t.id=m.thread_id", "t.party=$1 AND $2::bigint = $2", []any{c.party, int64(0)}
	}
	cols := `m.id, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, m.kind, m.body, COALESCE(m.order_id, 0), m.sent_at, m.bot, COALESCE(m.ex::text, '')`
	limit := chatPage
	order := "DESC"
	switch {
	case after > 0:
		where += " AND m.id > $3"
		args = append(args, after)
		order, limit = "ASC", 200
	case before != "":
		where += ` AND m.id < COALESCE((SELECT x.id FROM ` + map[bool]string{false: "chat_messages", true: "support_messages"}[c.support] + ` x
			WHERE x.thread_id = m.thread_id AND (x.client_msg_id = $3 OR x.im_msg_id = $3) LIMIT 1), 0)`
		args = append(args, before)
	}
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE %s ORDER BY m.id %s LIMIT %d`, cols, table, where, order, limit+1), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []ChatWire{}
	for rows.Next() {
		var (
			w                      ChatWire
			sender, kind, body, ex string
			orderID                int64
			at                     time.Time
			bot                    bool
		)
		if err := rows.Scan(&w.Seq, &w.ClientMsgID, &sender, &kind, &body, &orderID, &at, &bot, &ex); err != nil {
			return nil, false, err
		}
		w.SendID = c.account(sender)
		w.RecvID = c.self
		if w.SendID == c.self {
			w.RecvID = c.peer
		}
		w.SendTime, w.Status = at.UnixMilli(), 2
		w.Ex = wireEx(ex, bot, c.self, w.SendID == c.self)
		switch kind {
		case "text", "system":
			w.ContentType, w.TextElem = imText, &wireText{Content: body}
		default:
			var card any
			switch kind {
			case "image":
				card = map[string]string{"t": "image", "token": body}
			case "order":
				card = map[string]any{"t": "order", "order": orderID}
			case "sticker":
				id, _ := strconv.ParseInt(body, 10, 64)
				card = map[string]any{"t": "sticker", "id": id}
			case "cards":
				card = map[string]any{"t": "cards", "c": cardsOfBody(body)}
			default:
				card = map[string]string{"t": kind}
			}
			data, _ := json.Marshal(card)
			w.ContentType, w.CustomElem = imCustom, &wireCustom{Data: string(data)}
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	if order == "DESC" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, after == 0 && !more, nil
}

// wireEx is the message's ex as the reader may see it: which member of staff
// wrote is for their own side (and the platform) only; the assistant's name
// is for everyone.
func wireEx(ex string, bot bool, reader string, own bool) string {
	m := map[string]any{}
	_ = json.Unmarshal([]byte(ex), &m)
	if bot {
		m["bot"] = true
	}
	if k, _ := imParty(reader); k == "customer" || k == "desk" && !own {
		delete(m, "uid")
		if !bot {
			delete(m, "name")
		}
	}
	if len(m) == 0 {
		return ""
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// ChatSendIn is a message a page sends: a text, or a card (a picture
// uploaded before, an order, a sticker, cards) as the pages make them.
type ChatSendIn struct {
	Text     string `json:"text"`
	Data     string `json:"data"`
	Brand    int64  `json:"brand"`
	Act      string `json:"ast"`
	ClientID string `json:"client_id"`
}

// ChatStaff is who writes for a store or for the platform.
type ChatStaff struct {
	ID   int64
	Name string
}

var clientIDOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var errChatOpenIM = Err(http.StatusConflict, "CHAT_OPENIM", "the chats go through the chat server")

// ChatSend sends a message from a page, with this system as the engine.
// What travels with it is this system's to say: which member of staff wrote
// comes from the sign-in, not from the page.
func (a *App) ChatSend(ctx context.Context, self, peer string, staff *ChatStaff, in ChatSendIn) (*ChatWire, error) {
	if !a.ChatOwn() {
		return nil, errChatOpenIM
	}
	if _, err := convOf(self, peer); err != nil {
		return nil, err
	}
	if in.ClientID != "" && !clientIDOK.MatchString(in.ClientID) {
		return nil, ErrValidation("bad client id")
	}
	ex := map[string]any{}
	if staff != nil {
		ex["uid"], ex["name"] = staff.ID, staff.Name
	}
	if in.Brand > 0 {
		ex["brand"] = in.Brand
	}
	if in.Act != "" {
		ex["ast"] = in.Act
	}
	exb, _ := json.Marshal(ex)
	h := ChatHook{SendID: self, RecvID: peer, Ex: string(exb), ClientMsgID: in.ClientID}
	switch {
	case in.Data != "" && in.Text == "":
		c, _ := json.Marshal(map[string]string{"data": in.Data})
		h.ContentType, h.Content = imCustom, string(c)
	case in.Text != "" && in.Data == "":
		c, _ := json.Marshal(map[string]string{"content": in.Text})
		h.ContentType, h.Content = imText, string(c)
	default:
		return nil, ErrValidation("a message is a text or a card")
	}
	h, err := a.ownSend(ctx, h)
	if err != nil {
		return nil, err
	}
	// the message as kept, for the sender's page
	list, _, err := a.ChatMessages(ctx, self, peer, "", 0)
	if err != nil {
		return nil, err
	}
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].ClientMsgID == h.ClientMsgID {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// ChatStaffOf is who writes, from the sign-in.
func ChatStaffOf(u *User) *ChatStaff {
	if u == nil {
		return nil
	}
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	return &ChatStaff{ID: u.ID, Name: name}
}

// StoreChatParty is the account a store answers its customers with.
func StoreChatParty(branchID int64) string { return branchIM(branchID) }

// PlatformParty is the platform's support inbox.
const PlatformParty = platformIM

// CustomerOfParty reads a customer's account: c_<id>.
func CustomerOfParty(p string) (int64, bool) {
	k, id := imParty(p)
	return id, k == "customer"
}
