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
	"strings"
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
	// sent again (offline, or the answer was lost) and kept already: it went
	// out, and the checks before sending are not asked again. A cap reached
	// since, or a chat closed since, would call it failed (review 58fcf7d M21).
	var kept bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_messages WHERE im_msg_id=$1)
		OR EXISTS (SELECT 1 FROM support_messages WHERE im_msg_id=$1)`, h.ServerMsgID).Scan(&kept); err != nil {
		return h, err
	}
	if kept {
		a.tellChat(ctx, h.SendID, h.RecvID, false)
		return h, nil
	}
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
	// Edit: this message changed (recalled, reacted to); the page fetches it again
	Edit string `json:"e,omitempty"`
}

// tellChat sends a hint to the pages of account to, about its conversation with peer.
func (a *App) tellChat(ctx context.Context, to, peer string, read bool) {
	a.tellChatHint(ctx, to, ChatHint{To: to, Peer: peer, Read: read})
}

func (a *App) tellChatHint(ctx context.Context, to string, h ChatHint) {
	ev := Event{Chat: &h}
	switch kind, id := imParty(to); kind {
	case "customer":
		ev.CustomerID = id
	case "store":
		ev.BranchID = id
		if _, cid := imParty(h.Peer); cid != 0 {
			ev.Brand = chatBrandOf(ctx, a.DB, id, cid)
		}
	case "desk":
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
	// Recalled: its sender took it back (§6.9); only the platform still reads it
	Recalled bool       `json:"recalled,omitempty"`
	Reply    *WireReply `json:"reply,omitempty"`
	Reacts   []Reaction `json:"reacts,omitempty"`
	// Tr is the text in the reader's language, when they asked for it (chat_translate.go)
	Tr string `json:"tr,omitempty"`
}

// WireReply is the message a message quotes, as the quote shows it.
type WireReply struct {
	ID       string `json:"id"`
	SendID   string `json:"sendID"`
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Recalled bool   `json:"recalled,omitempty"`
}

// Reaction is one side's reaction to a message: the emoji, and whose (an account).
type Reaction struct {
	Emoji string `json:"e"`
	Who   string `json:"w"`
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

// ChatQuery is which messages a page asks for: the latest, those before the
// message Before names (an id the page knows it by), those after the number
// After, or the one message ID names (it changed: recalled, reacted to).
type ChatQuery struct {
	Before string
	After  int64
	ID     string
	// Lang: show the translations into it of what the other side wrote, those
	// the reader asked for ("": none, §6.13)
	Lang string
}

// ChatMessages reads a page of the conversation between self and peer, oldest
// first. end: nothing older.
func (a *App) ChatMessages(ctx context.Context, self, peer string, q ChatQuery) ([]ChatWire, bool, error) {
	c, err := convOf(self, peer)
	if err != nil {
		return nil, false, err
	}
	msgs, kind := "chat_messages", "store"
	table, where, args := "chat_messages m JOIN chat_threads t ON t.id=m.thread_id", "t.customer_id=$1 AND t.branch_id=$2", []any{c.customerID, c.branchID}
	if k, _ := imParty(self); k == "customer" && !c.support {
		// what came before the customer removed the conversation is gone for them
		where += " AND m.sent_at > COALESCE(t.customer_hidden_at, '-infinity')"
	}
	if c.support {
		msgs, kind = "support_messages", "support"
		table, where, args = "support_messages m JOIN support_threads t ON t.id=m.thread_id", "t.party=$1 AND $2::bigint = $2", []any{c.party, int64(0)}
	}
	cols := `m.id, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, m.kind, m.body, COALESCE(m.order_id, 0), m.sent_at, m.bot,
		COALESCE(m.ex::text, ''), m.recalled_at IS NOT NULL,
		COALESCE(NULLIF(r.client_msg_id, ''), r.im_msg_id, ''), COALESCE(r.sender, ''), COALESCE(r.kind, ''), COALESCE(r.body, ''),
		r.recalled_at IS NOT NULL,
		COALESCE((SELECT json_agg(json_build_object('e', x.emoji, 'w', x.who) ORDER BY x.at) FROM msg_reactions x
			WHERE x.kind='` + kind + `' AND x.msg_id=m.id), '[]'),
		CASE WHEN m.kind IN ('voice','video') THEN COALESCE((SELECT f.sec FROM chat_media f WHERE f.token=m.body), -1) ELSE 0 END,
		COALESCE(m.ex->>'lang', ''), m.tr::text`
	table += " LEFT JOIN " + msgs + " r ON r.id = m.reply_to"
	limit := chatPage
	order := "DESC"
	switch {
	case q.ID != "":
		where += " AND (m.client_msg_id = $3 OR m.im_msg_id = $3)"
		args = append(args, q.ID)
		limit = 1
	case q.After > 0:
		where += " AND m.id > $3"
		args = append(args, q.After)
		order, limit = "ASC", 200
	case q.Before != "":
		where += ` AND m.id < COALESCE((SELECT x.id FROM ` + msgs + ` x
			WHERE x.thread_id = m.thread_id AND (x.client_msg_id = $3 OR x.im_msg_id = $3) LIMIT 1), 0)`
		args = append(args, q.Before)
	}
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE %s ORDER BY m.id %s LIMIT %d`, cols, table, where, order, limit+1), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	platform := self == platformIM
	out := []ChatWire{}
	var trs []trRow
	for rows.Next() {
		var (
			w                              ChatWire
			sender, kind, body, ex         string
			orderID                        int64
			at                             time.Time
			bot, recalled                  bool
			reID, reSender, reKind, reBody string
			reGone                         bool
			reacts                         []byte
			sec                            int
			lang, tr                       string
		)
		if err := rows.Scan(&w.Seq, &w.ClientMsgID, &sender, &kind, &body, &orderID, &at, &bot, &ex, &recalled,
			&reID, &reSender, &reKind, &reBody, &reGone, &reacts, &sec, &lang, &tr); err != nil {
			return nil, false, err
		}
		if q.Lang != "" {
			r := trRow{at: len(out), id: w.Seq, lang: lang, body: body, other: c.account(sender) != c.self, text: kind == "text" && !recalled && !bot}
			_ = json.Unmarshal([]byte(tr), &r.tr)
			trs = append(trs, r)
		}
		w.SendID = c.account(sender)
		w.RecvID = c.self
		if w.SendID == c.self {
			w.RecvID = c.peer
		}
		w.SendTime, w.Status = at.UnixMilli(), 2
		w.Ex = wireEx(ex, bot, c.self, w.SendID == c.self)
		w.Recalled = recalled
		if recalled && !platform {
			// the words stay for the platform only (§6.9)
			kind, body, orderID, w.Ex = "text", "", 0, ""
		}
		w.ContentType, w.TextElem, w.CustomElem = wireContent(kind, body, orderID, sec)
		// a message taken back shows nothing of it: not what it quoted, not
		// the reactions it had (review 58fcf7d L4); the platform sees all
		hide := recalled && !platform
		if reID != "" && !hide {
			w.Reply = &WireReply{ID: reID, SendID: c.account(reSender), Kind: reKind, Recalled: reGone}
			if !reGone || platform {
				w.Reply.Text = replyLine(reKind, reBody)
			}
		}
		if !hide {
			_ = json.Unmarshal(reacts, &w.Reacts)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	a.chatTranslate(q.Lang, trs, out)
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	if order == "DESC" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, q.After == 0 && q.ID == "" && !more, nil
}

// wireContent is a kept message as the chat server would carry it: a text,
// or one of this system's cards.
func wireContent(kind, body string, orderID int64, sec int) (int, *wireText, *wireCustom) {
	var card any
	switch kind {
	case "voice", "video":
		// sec -1: the file has expired (chat_media.go), the message stays
		if sec < 0 {
			card = map[string]any{"t": kind, "gone": true}
			break
		}
		card = map[string]any{"t": kind, "token": body, "sec": sec}
	case "text", "system":
		return imText, &wireText{Content: body}, nil
	case "quick":
		card = map[string]string{"t": "quick", "code": body}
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
	return imCustom, nil, &wireCustom{Data: string(data)}
}

// replyLine is what a quote shows of the message it quotes: the start of a
// text; of anything else, its kind (the page names it).
func replyLine(kind, body string) string {
	if kind == "quick" {
		return body // its code: the page says it
	}
	if kind != "text" && kind != "system" {
		return ""
	}
	body = strings.Join(strings.Fields(body), " ")
	if r := []rune(body); len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return body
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
	// Reply: the message this one quotes (§6.7)
	Reply string `json:"reply"`
	// Lang is the language the writer's page is in, as the server tells it:
	// what the other side's translations start from (§6.13)
	Lang string `json:"-"`
}

// ChatStaff is who writes for a store or for the platform.
type ChatStaff struct {
	ID   int64
	Name string
}

var clientIDOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// msgIDOK: an id a page knows a message by (its own, the chat server's, the assistant's).
var msgIDOK = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,160}$`)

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
	if in.Text != "" && IsLang(in.Lang) {
		ex["lang"] = in.Lang
	}
	if in.Reply != "" {
		if !msgIDOK.MatchString(in.Reply) {
			return nil, ErrValidation("bad reply")
		}
		ex["re"] = in.Reply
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
	list, _, err := a.ChatMessages(ctx, self, peer, ChatQuery{ID: h.ClientMsgID})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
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
