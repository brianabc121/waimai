package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The store chats and platform support go through this system's own API and
// event stream (docs/IM_UX_DESIGN.md §11.4; the OpenIM server they could go
// through before is gone, docs/SECURITY_DESIGN.md SEC-12): a message is
// checked (chatCheck) and kept (chatKeep), and the other side hears of it
// over its event stream.

// sendText sends a text for an account: this system's own messages (the
// assistant's answers, a sending of cards, the notes to a new store). ex
// travels with it.
func (a *App) sendText(ctx context.Context, from, to, text, ex string) error {
	c, _ := json.Marshal(map[string]string{"content": text})
	return a.sendOwn(ctx, ChatIn{SendID: from, RecvID: to, ContentType: imText, Content: string(c), Ex: ex}, "text", text)
}

// sendCustom sends one of this system's cards for an account: data is what
// the pages read, ex travels with it.
func (a *App) sendCustom(ctx context.Context, from, to, data, ex string) error {
	c, _ := json.Marshal(map[string]string{"data": data})
	return a.sendOwn(ctx, ChatIn{SendID: from, RecvID: to, ContentType: imCustom, Content: string(c), Ex: ex}, "custom", data)
}

func (a *App) sendOwn(ctx context.Context, h ChatIn, kind, text string) error {
	send := func() error {
		_, err := a.ChatDeliver(ctx, h)
		return err
	}
	if a.SendTap != nil {
		return a.SendTap(h.SendID, h.RecvID, kind, text, h.Ex, send)
	}
	return send()
}

// ChatDeliver checks a message, keeps it and tells both sides. A message
// sent again with the same client id is kept once: the copy keeps one
// message for each sender, conversation and id.
func (a *App) ChatDeliver(ctx context.Context, h ChatIn) (ChatIn, error) {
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
		a.tellChat(ctx, h.SendID, h.RecvID)
		return h, nil
	}
	if err := a.orderCardByNo(ctx, &h); err != nil {
		return h, err
	}
	if err := a.chatCheck(ctx, h); err != nil {
		return h, err
	}
	read, err := a.chatKeep(ctx, h)
	if err != nil {
		return h, err
	}
	a.tellChat(ctx, h.RecvID, h.SendID)
	a.tellChat(ctx, h.SendID, h.RecvID) // the sender's other pages
	if read != 0 {
		// by writing, the sender read what came before: the other side's
		// messages show "read" (docs/READ_RECEIPT_DESIGN.md §12.5)
		a.tellChatHint(ctx, h.RecvID, ChatHint{To: h.RecvID, Peer: h.SendID, Read: read})
	}
	return h, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ChatHint tells a page that a conversation has something new: messages, or
// that someone read. It carries no message (a hint can be lost; the page
// fetches what is new).
type ChatHint struct {
	To   string `json:"u"` // the account whose page this is for
	Peer string `json:"p"` // the other side of the conversation
	// Read: the other side read up to this message; with Self, this side
	// did, on another page or device, which takes the number off and closes
	// the conversation's reminder Tag (docs/READ_RECEIPT_DESIGN.md §9, §12.5)
	Read int64  `json:"r,omitempty"`
	Self bool   `json:"s,omitempty"`
	Tag  string `json:"g,omitempty"`
	// Edit: this message changed (recalled, reacted to); the page fetches it again
	Edit string `json:"e,omitempty"`
}

// tellChat tells the pages of account to that its conversation with peer has new messages.
func (a *App) tellChat(ctx context.Context, to, peer string) {
	a.tellChatHint(ctx, to, ChatHint{To: to, Peer: peer})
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

// ChatWire is a message as the chat pages read it. Its shape is the one the
// pages first read from the OpenIM server (contentType 101 a text, 110 one
// of this system's cards), kept when that server went.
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
	// Heard: the voice message (video) was played by the side it went to
	// (docs/READ_RECEIPT_DESIGN.md §8)
	Heard bool `json:"heard,omitempty"`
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
	// New: the message's writer has not seen it yet (docs/READ_RECEIPT_DESIGN.md §9)
	New bool `json:"n,omitempty"`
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
// number Before, those after the number After, or the one message ID names
// (it changed: recalled, reacted to).
type ChatQuery struct {
	Before int64
	After  int64
	ID     string
	// Lang: show the translations into it of what the other side wrote, those
	// the reader asked for ("": none, §6.13)
	Lang string
}

// inThread keeps a query to one conversation when it takes the last (or
// first) few of its messages, together with ORDER BY col, id. Said as
// "col = thread" and ORDER BY id, the database may instead walk the messages
// of all conversations by id until it has enough of this one's, which for a
// short conversation is all of them; a range of one value and the order of
// (thread, id) leave it only the index that has them side by side
// (docs/IM_PERF_DESIGN.md LT1).
func inThread(col, thread string) string {
	return col + " >= " + thread + " AND " + col + " <= " + thread
}

// ChatMessages reads a page of the conversation between self and peer, oldest
// first. end: nothing older.
func (a *App) ChatMessages(ctx context.Context, self, peer string, q ChatQuery) ([]ChatWire, bool, error) {
	c, err := convOf(self, peer)
	if err != nil {
		return nil, false, err
	}
	// the conversation is looked up once, in a query of its own inside this
	// one: its messages are then read off (thread_id, id) from either end,
	// however many there are (inThread)
	msgs, kind, args := "chat_messages", "store", []any{c.customerID, c.branchID}
	thread := func(col string) string {
		return `(SELECT t.` + col + ` FROM chat_threads t WHERE t.customer_id=$1 AND t.branch_id=$2)`
	}
	if c.support {
		msgs, kind, args = "support_messages", "support", []any{c.party}
		thread = func(col string) string { return `(SELECT t.` + col + ` FROM support_threads t WHERE t.party=$1)` }
	}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	table, where := msgs+" m", inThread("m.thread_id", thread("id"))
	if k, _ := imParty(self); k == "customer" && !c.support {
		// what came before the customer removed the conversation is gone for them
		where += " AND m.sent_at > COALESCE(" + thread("customer_hidden_at") + ", '-infinity')"
	}
	cols := `m.id, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, m.kind, m.body, COALESCE(m.order_id, 0), m.sent_at, m.bot,
		COALESCE(m.ex::text, ''), m.recalled_at IS NOT NULL,
		COALESCE(NULLIF(r.client_msg_id, ''), r.im_msg_id, ''), COALESCE(r.sender, ''), COALESCE(r.kind, ''), COALESCE(r.body, ''),
		r.recalled_at IS NOT NULL, m.sealed, COALESCE(r.id, 0), r.sealed,
		COALESCE((SELECT json_agg(json_build_object('e', x.emoji, 'w', x.who, 'n', x.seen_at IS NULL) ORDER BY x.at) FROM msg_reactions x
			WHERE x.kind='` + kind + `' AND x.msg_id=m.id), '[]'),
		CASE WHEN m.kind IN ('voice','video') THEN COALESCE((SELECT f.sec FROM chat_media f WHERE f.token=m.body), -1) ELSE 0 END,
		COALESCE(m.ex->>'lang', ''), m.tr::text, COALESCE((SELECT o.order_no FROM orders o WHERE o.id = m.order_id), ''), m.heard_at IS NOT NULL,
		CASE WHEN m.kind = 'video' THEN COALESCE((SELECT json_build_object('size', f.size, 'w', f.width, 'h', f.height)::text
			FROM chat_media f WHERE f.token=m.body), '') ELSE '' END`
	table += " LEFT JOIN " + msgs + " r ON r.id = m.reply_to"
	limit := chatPage
	order := "DESC"
	switch {
	case q.ID != "":
		// the message with that server id, else the first with that
		// client id: either side makes its own, and a later copy of one
		// does not stand for it (review 5b80f72 B19-6). The second is only
		// looked for when the first finds none, and either once, not for
		// each message of the conversation
		id := arg(q.ID)
		where += ` AND m.id = COALESCE((SELECT x.id FROM ` + msgs + ` x WHERE x.im_msg_id = ` + id + ` AND x.thread_id = ` + thread("id") + `),
			(SELECT x.id FROM ` + msgs + ` x WHERE ` + inThread("x.thread_id", thread("id")) + ` AND x.client_msg_id = ` + id + ` ORDER BY x.thread_id, x.id LIMIT 1))`
		limit = 1
	case q.After > 0:
		where += " AND m.id > " + arg(q.After)
		order, limit = "ASC", 200
	case q.Before > 0:
		where += " AND m.id < " + arg(q.Before)
	}
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE %s ORDER BY m.thread_id %[4]s, m.id %[4]s LIMIT %[5]d`, cols, table, where, order, limit+1), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	platform := self == platformIM
	selfKind, _ := imParty(self)
	customerSide := selfKind == "customer"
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
			lang, tr, orderNo, film        string
			sealed, reSealed               []byte
			reRow                          int64
		)
		if err := rows.Scan(&w.Seq, &w.ClientMsgID, &sender, &kind, &body, &orderID, &at, &bot, &ex, &recalled,
			&reID, &reSender, &reKind, &reBody, &reGone, &sealed, &reRow, &reSealed, &reacts, &sec, &lang, &tr, &orderNo, &w.Heard, &film); err != nil {
			return nil, false, err
		}
		body = a.words(ctx, msgs, w.Seq, body, sealed)
		if reRow != 0 {
			reBody = a.words(ctx, msgs, reRow, reBody, reSealed)
		}
		if q.Lang != "" {
			r := trRow{at: len(out), id: w.Seq, lang: lang, body: body, other: c.account(sender) != c.self, text: kind == "text" && !recalled && !bot}
			var kept map[string]string
			_ = json.Unmarshal([]byte(tr), &kept)
			r.tr = map[string]string{q.Lang: a.openTr(ctx, msgs, w.Seq, q.Lang, kept[q.Lang])}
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
			kind, body, orderID, orderNo, w.Ex = "text", "", 0, "", ""
		}
		w.ContentType, w.TextElem, w.CustomElem = wireContent(kind, body, orderID, orderNo, customerSide, sec, film)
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
			if c.account(sender) != self {
				notNew(w.Reacts)
			}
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

// wireContent is a kept message as the pages read it: a text, or one of
// this system's cards. film is a video's size and picture, as JSON.
func wireContent(kind, body string, orderID int64, orderNo string, customer bool, sec int, film string) (int, *wireText, *wireCustom) {
	var card any
	switch kind {
	case "voice", "video":
		// sec -1: the file has expired (chat_media.go), the message stays
		if sec < 0 {
			card = map[string]any{"t": kind, "gone": true}
			break
		}
		c := map[string]any{"t": kind, "token": body, "sec": sec}
		// a video's bubble says how large it is (docs/CHAT_VIDEO_DESIGN.md §7)
		var f struct {
			Size int64 `json:"size"`
			W    int   `json:"w"`
			H    int   `json:"h"`
		}
		if film != "" && json.Unmarshal([]byte(film), &f) == nil {
			c["size"], c["w"], c["h"] = f.Size, f.W, f.H
		}
		card = c
	case "text", "system":
		return imText, &wireText{Content: body}, nil
	case "quick":
		card = map[string]string{"t": "quick", "code": body}
	case "image":
		card = map[string]string{"t": "image", "token": body}
	case "order":
		// the order's number for everyone; its internal id only for the
		// store and the platform, who open it in the back office
		// (docs/ORDER_NO_DESIGN.md §5.2)
		c := map[string]any{"t": "order", "no": orderNo}
		if !customer {
			c["order"] = orderID
		}
		card = c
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

// msgIDOK: an id a page knows a message by (its own, the server's, the assistant's).
var msgIDOK = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,160}$`)

// ChatSend sends a message from a page. What travels with it is this
// system's to say: which member of staff wrote comes from the sign-in, not
// from the page.
func (a *App) ChatSend(ctx context.Context, self, peer string, staff *ChatStaff, in ChatSendIn) (*ChatWire, error) {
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
	h := ChatIn{SendID: self, RecvID: peer, Ex: string(exb), ClientMsgID: in.ClientID}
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
	h, err := a.ChatDeliver(ctx, h)
	if err != nil {
		return nil, err
	}
	// the message as kept, for the sender's page: by the server's id, which
	// is this sender's own (review 5b80f72 B19-6)
	list, _, err := a.ChatMessages(ctx, self, peer, ChatQuery{ID: h.ServerMsgID})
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
