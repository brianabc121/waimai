package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
)

// A customer and the rider who carries their order write to each other
// (docs/RIDER_CHAT_DESIGN.md). One conversation per order, kept in this
// system's own tables: the pages send through this server and are told about
// new messages over the same stream that keeps the order pages up to date.
// The conversation itself follows the delivery task (the trigger in migration
// 00097); this file is what people do in it.

const (
	riderChatTextMax = 1000
	// riderChatRate is how many messages one side sends per minute.
	riderChatRate = 20
	// riderChatImagesPerHour caps the pictures one side sends on one order.
	riderChatImagesPerHour = 30
	riderChatPage          = 300
	riderMediaPath         = "/api/v1/rider-media/"
	// A message stays unread this long before a reminder goes out: shorter
	// while the rider is on the way, when a minute matters.
	riderChatNudgeBusy = 5 * time.Second
	riderChatNudgeIdle = 20 * time.Second
	riderChatSMSAfter  = 2 * time.Minute
)

var (
	errRiderChatClosed   = Err(http.StatusForbidden, "RIDER_CHAT_CLOSED", "this conversation is closed")
	errRiderChatReplaced = Err(http.StatusForbidden, "RIDER_CHAT_REPLACED", "another rider has this order now")
	errRiderChatBlocked  = Err(http.StatusForbidden, "RIDER_CHAT_BLOCKED", "the message could not be delivered")
	// the order is at the store: the two have no conversation before its
	// rider typed the digits of its ticket (docs/RIDER_VERIFY_DESIGN.md §4)
	errRiderChatWaiting = Err(http.StatusConflict, "RIDER_CHAT_WAITING", "the rider has not set off with this order yet")
)

// riderQuick are the ready-made sentences of each side. A message carries the
// code; every reader sees the sentence in their own language.
var riderQuick = map[string][]string{
	"rider":    {"arrived", "downstairs", "at_door", "come_down", "cant_find", "riding", "five_min"},
	"customer": {"yes_here", "front_desk", "leave_door", "coming", "call_me", "thanks"},
}

// riderChatWindow is how long after the delivery ended both sides still write.
func (a *App) riderChatWindow() time.Duration {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &a.base
	}
	return time.Duration(riderChatHours(cfg)) * time.Hour
}

func riderChatHours(cfg *config.Config) int {
	h, err := strconv.Atoi(strings.TrimSpace(cfg.RiderChatHours))
	if err != nil || h < 1 || h > 72 {
		return 3
	}
	return h
}

// RiderChatViewer is who looks at a conversation: the customer, a rider, or
// someone at the store's desk (BranchID) or the platform (Admin), who only read.
type RiderChatViewer struct {
	CustomerID int64
	RiderID    int64
	BranchID   int64
	Admin      bool
	// Brands narrows what someone at the store's desk sees to the orders of
	// these brands; nil is all of them.
	Brands []int64
	// Lang is the language the viewer reads in: what others typed is
	// translated into it, and what they type is taken to be in it.
	Lang string
}

func (v RiderChatViewer) side() string {
	switch {
	case v.CustomerID != 0:
		return "customer"
	case v.RiderID != 0:
		return "rider"
	}
	return "staff"
}

// formerUntil: for a rider who was replaced, until when the conversation
// was theirs (nil for everyone else: all of it is); false when no time of
// theirs is known.
func (t *riderThread) formerUntil() (*time.Time, bool) {
	if !t.former {
		return nil, true
	}
	return t.leftAt, t.leftAt != nil
}

type riderThread struct {
	OrderID, BranchID, CustomerID, RiderID int64
	EndedAt                                *time.Time
	LastAt                                 time.Time
	CustomerUnread, RiderUnread            int
	CustomerReadID, RiderReadID            int64
	CustomerBlocked, RiderBlocked          bool
	PublicNo, Store                        string
	CustomerName, CustomerPhone            string
	RiderName, RiderPhone                  string
	OrderNo                                string
	nonce                                  []byte
	// atCounter: the order is at a store that checks the ticket before it
	// leaves, still or again, whoever it is given to: the conversation is
	// locked, for both sides (docs/RIDER_VERIFY_DESIGN.md §4)
	atCounter bool
	// for a rider who was replaced: when, and that they only read
	leftAt *time.Time
	former bool
}

func (t *riderThread) open(window time.Duration) bool {
	return !t.atCounter && (t.EndedAt == nil || time.Now().Before(t.EndedAt.Add(window)))
}

// threadAtCounter is riderThread.atCounter, of an order o of a store b.
const threadAtCounter = `(feature_on(b.id, 'handoff_check') AND o.kind = 'goods' AND o.service_type = 'delivery' AND o.fulfillment_status IN ('none', 'awaiting_handoff'))`

const riderThreadCols = `t.order_id, t.branch_id, t.customer_id, t.rider_id, t.ended_at, t.last_at, t.customer_unread, t.rider_unread,
	t.customer_read_id, t.rider_read_id, t.customer_blocked_at IS NOT NULL, t.rider_blocked_at IS NOT NULL,
	o.public_no, COALESCE(NULLIF(o.brand_name, ''), b.name), o.customer_name, COALESCE(NULLIF(o.contact_phone, ''), o.customer_phone),
	COALESCE(NULLIF(u.display_name, ''), u.username), u.phone, o.token_nonce, o.order_no, ` + threadAtCounter

const riderThreadFrom = ` FROM rider_threads t JOIN orders o ON o.id = t.order_id JOIN branches b ON b.id = t.branch_id
	JOIN users u ON u.id = t.rider_id `

func (t *riderThread) dest() []any {
	return []any{&t.OrderID, &t.BranchID, &t.CustomerID, &t.RiderID, &t.EndedAt, &t.LastAt, &t.CustomerUnread, &t.RiderUnread,
		&t.CustomerReadID, &t.RiderReadID, &t.CustomerBlocked, &t.RiderBlocked,
		&t.PublicNo, &t.Store, &t.CustomerName, &t.CustomerPhone, &t.RiderName, &t.RiderPhone, &t.nonce, &t.OrderNo, &t.atCounter}
}

// riderThreadFor loads an order's conversation for a viewer, or says that
// there is none for them.
func riderThreadFor(ctx context.Context, q Querier, v RiderChatViewer, orderID int64, lock bool) (*riderThread, error) {
	t := &riderThread{}
	sql := `SELECT ` + riderThreadCols + riderThreadFrom + `WHERE t.order_id=$1`
	if lock {
		sql += ` FOR UPDATE OF t`
	}
	err := q.QueryRow(ctx, sql, orderID).Scan(t.dest()...)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	switch v.side() {
	case "customer":
		if t.CustomerID != v.CustomerID {
			return nil, ErrNotFound
		}
	case "rider":
		if t.RiderID == v.RiderID && t.atCounter {
			return nil, errRiderChatWaiting
		}
		if t.RiderID != v.RiderID {
			// one it was given to who never took it out has nothing to read:
			// not the customer's name, not where it goes. Who goes to a home
			// (上门服务) makes no rider's trip, and is on the conversation only
			// from setting off on
			err := q.QueryRow(ctx, `SELECT r.left_at FROM rider_thread_riders r JOIN orders o ON o.id = r.order_id WHERE r.order_id=$1 AND r.rider_id=$2
				AND (o.service_type <> 'delivery' OR EXISTS (SELECT 1 FROM rider_trip_orders x JOIN rider_trips p ON p.id = x.trip_id
					WHERE x.order_id = r.order_id AND p.rider_id = r.rider_id))`, orderID, v.RiderID).Scan(&t.leftAt)
			if isNoRows(err) {
				return nil, ErrNotFound
			}
			if err != nil {
				return nil, err
			}
			t.former = true
		}
	default:
		if !v.Admin && t.BranchID != v.BranchID {
			return nil, ErrNotFound
		}
		if !v.Admin && v.Brands != nil {
			var in bool
			if err := q.QueryRow(ctx, `SELECT brand_id = ANY($2::bigint[]) FROM orders WHERE id=$1`, orderID, v.Brands).Scan(&in); err != nil || !in {
				if err != nil && !isNoRows(err) {
					return nil, err
				}
				return nil, ErrNotFound
			}
		}
	}
	return t, nil
}

// RiderMessage is one line of a conversation.
type RiderMessage struct {
	ID     int64  `json:"id"`
	Sender string `json:"sender"` // customer, rider or system
	// RiderName is set on what an earlier rider of the order wrote.
	RiderName string `json:"rider_name,omitempty"`
	Kind      string `json:"kind"`
	Body      string `json:"body"`
	URL       string `json:"url,omitempty"`
	PosterURL string `json:"poster_url,omitempty"`
	Sec       int    `json:"sec,omitempty"`
	// a video's size and picture (docs/CHAT_VIDEO_DESIGN.md §7)
	Size     int64     `json:"size,omitempty"`
	W        int       `json:"w,omitempty"`
	H        int       `json:"h,omitempty"`
	ClientID string    `json:"client_id,omitempty"`
	SentAt   time.Time `json:"sent_at"`
	// Tr is a typed text in the reader's language, when it was written in another.
	Tr string `json:"tr,omitempty"`
	// Loc is where a location message was sent from; nil once it was cleared
	// (docs/CARD_MESSAGE_DESIGN.md §9).
	Loc *ChatLocation `json:"loc,omitempty"`
	// Reply is the message it quotes (docs/IM_UX_DESIGN.md §6.7).
	Reply *MsgQuote `json:"reply,omitempty"`
	// Recalled: its sender took it back; only the platform still reads what
	// it said (§6.9).
	Recalled bool `json:"recalled,omitempty"`
	// Reacts: one reaction from each side, w being the side (§6.8).
	Reacts []Reaction `json:"reacts,omitempty"`
	// Read: when the other side read it, for the platform (docs/READ_RECEIPT_DESIGN.md §10)
	Read *LineRead `json:"read,omitempty"`
	// Heard: the voice message (video) was played by the side it went to (§8)
	Heard bool `json:"heard,omitempty"`

	lang string
	tr   map[string]string
}

// RiderChatPeer is the other side as the viewer sees them.
type RiderChatPeer struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	// ID: the customer, on the store's page, whose picture opens their card
	// (docs/PROFILE_MOMENTS_DESIGN.md §8.1)
	ID int64 `json:"id,omitempty"`
}

// RiderChatView is a conversation as one viewer gets it.
type RiderChatView struct {
	// OrderID: the rider's, the store's and the platform's pages; the
	// customer's knows the conversation by OrderNo (docs/ORDER_NO_DESIGN.md §5.2)
	OrderID  int64  `json:"order_id,omitempty"`
	OrderNo  string `json:"order_no"`
	PublicNo string `json:"public_no"`
	Store    string `json:"store"`
	// Token is the customer's address of the order page.
	Token string `json:"token,omitempty"`
	Side  string `json:"side"`
	Open  bool   `json:"open"`
	// Delivering is false once the delivery ended; the conversation then
	// closes at ClosesAt.
	Delivering bool       `json:"delivering"`
	ClosesAt   *time.Time `json:"closes_at"`
	CanSend    bool       `json:"can_send"`
	// Why says what stops the viewer from writing: closed, replaced,
	// blocked (they blocked the other side themselves), waiting (the order
	// is at the store, its rider has not typed the digits) or "".
	Why         string         `json:"why"`
	Peer        RiderChatPeer  `json:"peer"`
	Customer    *RiderChatPeer `json:"customer,omitempty"` // for the store's and the platform's read-only pages
	Rider       *RiderChatPeer `json:"rider,omitempty"`
	PeerReadID  int64          `json:"peer_read_id"`
	Unread      int            `json:"unread"`
	Quick       []string       `json:"quick"`
	WindowHours int            `json:"window_hours"`
	Messages    []RiderMessage `json:"messages"`
	// Translations are of messages the page already has (by message id):
	// they arrive a moment after the message.
	Translations map[int64]string `json:"translations,omitempty"`
	// Voice and Video say whether this server can take voice messages and videos.
	Voice bool `json:"voice"`
	Video bool `json:"video"`
	// Calls says whether this server can make voice calls.
	Calls bool `json:"calls"`
	// IBlocked: the viewer blocked the other side on this order.
	IBlocked bool `json:"i_blocked"`
	// Dest is the order's address, which both sides already know: the
	// location page shows it beside a location (§9.4).
	Dest *ChatLocation `json:"dest,omitempty"`
	// Stickers are the stickers of these messages, so that every reader
	// shows them without asking for them (docs/STICKER_DESIGN.md, Q9).
	Stickers map[int64]StickerView `json:"stickers,omitempty"`
	// Changed are messages the page has (asked with since) that were
	// recalled or reacted to since then; Now is when this was read, the
	// page's next since (docs/IM_UX_DESIGN.md §6.8, §6.9).
	Changed []RiderMessage `json:"changed,omitempty"`
	Now     int64          `json:"now"`
	// Presence: the other side, for the customer and the rider (presence.go)
	Presence *Presence `json:"presence,omitempty"`
}

// riderPeerPresence is what a side of the conversation sees of the other:
// not someone who blocked them, not by a rider who was replaced.
func (a *App) riderPeerPresence(ctx context.Context, t *riderThread, side string) (*Presence, error) {
	switch {
	case side == "customer" && t.RiderID != 0 && !t.RiderBlocked && !t.atCounter:
		return a.seatPresence(ctx, UserSeat(t.RiderID))
	case side == "rider" && !t.former && !t.CustomerBlocked:
		return a.customerPresence(ctx, t.CustomerID, presenceViewer{})
	}
	return nil, nil
}

func (a *App) riderChatView(t *riderThread, v RiderChatViewer) *RiderChatView {
	window := a.riderChatWindow()
	out := &RiderChatView{OrderID: t.OrderID, OrderNo: t.OrderNo, PublicNo: t.PublicNo, Store: t.Store, Side: v.side(),
		Open: t.open(window), Delivering: t.EndedAt == nil && !t.atCounter, WindowHours: int(window / time.Hour),
		Quick: riderQuick[v.side()], Messages: []RiderMessage{}}
	if out.Quick == nil {
		out.Quick = []string{}
	}
	if t.EndedAt != nil && !t.atCounter {
		at := t.EndedAt.Add(window)
		out.ClosesAt = &at
	}
	switch out.Side {
	case "customer":
		out.Token, out.OrderID = a.orderToken(t.nonce), 0
		out.Peer = RiderChatPeer{Name: t.RiderName}
		out.PeerReadID, out.Unread = t.RiderReadID, t.CustomerUnread
		// the rider's own number is a second way to reach them while the conversation is open
		if out.Open {
			out.Peer.Phone = t.RiderPhone
		}
		out.IBlocked = t.CustomerBlocked
		switch {
		case t.atCounter:
			out.Why = "waiting"
		case !out.Open:
			out.Why = "closed"
		case t.CustomerBlocked:
			out.Why = "blocked"
		}
	case "rider":
		out.Peer = RiderChatPeer{Name: t.CustomerName}
		out.PeerReadID, out.Unread = t.CustomerReadID, t.RiderUnread
		// as on the rider's task: the customer's number only while the order is on its way
		if out.Delivering && !t.former {
			out.Peer.Phone = t.CustomerPhone
		}
		switch {
		case t.former:
			out.Why, out.Unread, out.PeerReadID = "replaced", 0, 0
		case !out.Open:
			out.Why = "closed"
		case t.RiderBlocked:
			out.Why = "blocked"
		}
		out.IBlocked = t.RiderBlocked && !t.former
	default:
		// the store sees the customer's number only by its end, like on its other pages
		out.Customer = &RiderChatPeer{Name: t.CustomerName, Phone: maskPhone(t.CustomerPhone), ID: t.CustomerID}
		out.Rider = &RiderChatPeer{Name: t.RiderName, Phone: t.RiderPhone}
		if v.Admin {
			out.Customer.Phone = t.CustomerPhone
		}
		out.Why = "readonly"
		if !out.Open {
			out.Why = "closed"
		}
	}
	out.CanSend = out.Why == ""
	out.Voice, out.Video = a.recordingsOn(), a.recordingsOn()
	out.Calls = a.liveKit() != nil
	return out
}

var riderMessageCols = `m.id, m.sender, CASE WHEN m.sender='rider' AND m.rider_id IS DISTINCT FROM $2
		THEN (SELECT COALESCE(NULLIF(x.display_name, ''), x.username) FROM users x WHERE x.id = m.rider_id) ELSE '' END,
	m.kind, m.body, m.token, m.sec, m.client_id, m.sent_at, m.lang, m.tr, m.recalled_at IS NOT NULL,
	` + msgQuoteCol("rider_messages") + `, ` + msgReactsCol("rider") + `, m.sealed, m.heard_at IS NOT NULL,
	CASE WHEN m.kind = 'video' THEN (SELECT f.size::bigint FROM rider_media f WHERE f.token = m.token) END,
	CASE WHEN m.kind = 'video' THEN (SELECT f.width FROM rider_media f WHERE f.token = m.token) END,
	CASE WHEN m.kind = 'video' THEN (SELECT f.height FROM rider_media f WHERE f.token = m.token) END`

func (a *App) scanRiderMessage(ctx context.Context, row pgx.Row) (RiderMessage, error) {
	var m RiderMessage
	var token string
	var quote, reacts, sealed []byte
	var size *int64
	var w, h *int
	if err := row.Scan(&m.ID, &m.Sender, &m.RiderName, &m.Kind, &m.Body, &token, &m.Sec, &m.ClientID, &m.SentAt, &m.lang, &m.tr,
		&m.Recalled, &quote, &reacts, &sealed, &m.Heard, &size, &w, &h); err != nil {
		return m, err
	}
	if size != nil && w != nil && h != nil {
		m.Size, m.W, m.H = *size, *w, *h
	}
	m.Body = a.words(ctx, "rider_messages", m.ID, m.Body, sealed)
	m.Reply, m.Reacts = a.readQuote(ctx, "rider_messages", quote), readReacts(reacts)
	if m.Kind == "location" {
		m.Loc, m.Body = riderLocation(m.Body), ""
	}
	if token != "" {
		m.URL = riderMediaPath + token
		if m.Kind == "video" {
			m.PosterURL = m.URL + "/poster"
		}
	}
	return m, nil
}

// RiderChat is the conversation of an order with the messages after `after`
// (0: the latest ones).
func (a *App) RiderChat(ctx context.Context, v RiderChatViewer, orderID, after int64) (*RiderChatView, error) {
	return a.RiderChatSince(ctx, v, orderID, after, time.Time{})
}

// RiderChatSince is RiderChat with the messages up to `after` that changed
// since `since` (recalled, reacted to).
func (a *App) RiderChatSince(ctx context.Context, v RiderChatViewer, orderID, after int64, since time.Time) (*RiderChatView, error) {
	t, err := riderThreadFor(ctx, a.DB, v, orderID, false)
	if err != nil {
		return nil, err
	}
	out := a.riderChatView(t, v)
	if out.Now, err = a.ChangesSince(ctx); err != nil {
		return nil, err
	}
	if out.Presence, err = a.riderPeerPresence(ctx, t, out.Side); err != nil {
		return nil, err
	}
	var dlat, dlng *float64
	var line string
	if err := a.DB.QueryRow(ctx, `SELECT dest_lat, dest_lng, address_line FROM orders WHERE id=$1`, orderID).Scan(&dlat, &dlng, &line); err != nil {
		return nil, err
	}
	if dlat != nil && dlng != nil {
		out.Dest = &ChatLocation{Lat: *dlat, Lng: *dlng, Addr: line}
	}
	// a rider who was replaced reads what was written while the order was theirs
	until := time.Now().Add(time.Hour)
	if t.former && t.leftAt != nil {
		until = *t.leftAt
	}
	rows, err := a.DB.Query(ctx, `SELECT `+riderMessageCols+` FROM rider_messages m
		WHERE m.order_id=$1 AND m.id > $3 AND m.sent_at <= $4 ORDER BY m.id DESC LIMIT $5`, orderID, t.RiderID, after, until, riderChatPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := a.scanRiderMessage(ctx, rows)
		if err != nil {
			return nil, err
		}
		out.Messages = append(out.Messages, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out.Messages)-1; i < j; i, j = i+1, j-1 {
		out.Messages[i], out.Messages[j] = out.Messages[j], out.Messages[i]
	}
	if after > 0 && !since.IsZero() {
		rows, err := a.DB.Query(ctx, `SELECT `+riderMessageCols+` FROM rider_messages m
			WHERE m.order_id=$1 AND m.id <= $3 AND m.sent_at <= $4 AND m.changed_at > $5 ORDER BY m.id LIMIT 100`, orderID, t.RiderID, after, until, since)
		if err != nil {
			return nil, err
		}
		changed, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RiderMessage, error) { return a.scanRiderMessage(ctx, r) })
		if err != nil {
			return nil, err
		}
		out.Changed = changed
	}
	for _, ms := range [][]RiderMessage{out.Messages, out.Changed} {
		for i := range ms {
			ms[i].seenBy(v.Admin)
			if ms[i].Sender != v.side() {
				notNew(ms[i].Reacts)
			}
		}
	}
	if err := a.riderChatTranslate(ctx, t, v, out, after, until); err != nil {
		return nil, err
	}
	if err := a.riderChatStickers(ctx, v, out); err != nil {
		return nil, err
	}
	return out, nil
}

// RiderChatInput is a message someone sends.
type RiderChatInput struct {
	Kind string `json:"kind"` // text, quick, image, voice, video, location or sticker
	Text string `json:"text"`
	// Sticker is the number of a sticker (docs/STICKER_DESIGN.md, Q9).
	Sticker int64 `json:"sticker"`
	// Code names a ready-made sentence, Token an uploaded file, Loc a location.
	Code     string        `json:"code"`
	Token    string        `json:"token"`
	Loc      *ChatLocation `json:"loc"`
	ClientID string        `json:"client_id"`
	// Reply is the id of the message it quotes (docs/IM_UX_DESIGN.md §6.7).
	Reply int64 `json:"reply"`
}

// writable loads the conversation for someone who is about to write in it,
// and refuses when they cannot.
func (a *App) riderChatWritable(ctx context.Context, tx pgx.Tx, v RiderChatViewer, orderID int64) (*riderThread, error) {
	side := v.side()
	if side == "staff" {
		return nil, Err(http.StatusForbidden, "RIDER_CHAT_READONLY", "the store only reads these conversations")
	}
	t, err := riderThreadFor(ctx, tx, v, orderID, true)
	if err != nil {
		return nil, err
	}
	switch {
	case t.former:
		return nil, errRiderChatReplaced
	case t.atCounter:
		return nil, errRiderChatWaiting
	case !t.open(a.riderChatWindow()):
		return nil, errRiderChatClosed
	case t.CustomerBlocked || t.RiderBlocked:
		// whoever blocked gets the same answer: they lift the block first
		return nil, errRiderChatBlocked
	}
	if side == "rider" {
		off, err := riderChatOff(ctx, tx, v.RiderID)
		if err != nil {
			return nil, err
		}
		if off {
			return nil, Err(http.StatusForbidden, "CHAT_MUTED", "the platform stopped you from writing to customers")
		}
	}
	if side == "customer" {
		var muted bool
		if err := tx.QueryRow(ctx, `SELECT chat_muted_at IS NOT NULL FROM customers WHERE id=$1`, v.CustomerID).Scan(&muted); err != nil {
			return nil, err
		}
		if muted {
			return nil, Err(http.StatusForbidden, "CHAT_MUTED", "you cannot send messages right now")
		}
	}
	return t, nil
}

// RiderChatSend adds a message of the customer or the rider.
func (a *App) RiderChatSend(ctx context.Context, v RiderChatViewer, orderID int64, in RiderChatInput) (*RiderMessage, error) {
	side := v.side()
	typingDone(side + idStr(orderID))
	in.Text, in.ClientID = strings.TrimSpace(in.Text), strings.TrimSpace(in.ClientID)
	if len(in.ClientID) > 64 {
		return nil, ErrValidation("client_id too long")
	}
	var out RiderMessage
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// a message kept already is answered as kept, though the conversation
		// has closed or been blocked since: the page's retry of a lost answer
		// (review 5b80f72 B19-12, as the store's chat)
		if in.ClientID != "" && side != "staff" {
			t0, err := riderThreadFor(ctx, tx, v, orderID, true)
			if err != nil {
				return err
			}
			m, err := a.scanRiderMessage(ctx, tx.QueryRow(ctx, `SELECT `+riderMessageCols+` FROM rider_messages m
				WHERE m.order_id=$1 AND m.sender=$3 AND m.client_id=$4 AND (m.sender <> 'rider' OR m.rider_id = $5)`,
				orderID, t0.RiderID, side, in.ClientID, v.RiderID))
			if err == nil {
				out = m
				return nil
			}
			if !isNoRows(err) {
				return err
			}
		}
		t, err := a.riderChatWritable(ctx, tx, v, orderID)
		if err != nil {
			return err
		}
		var recent int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT m.sender, m.sent_at FROM rider_messages m
				WHERE `+inThread("m.order_id", "$1")+` ORDER BY m.order_id DESC, m.id DESC LIMIT $3) m
			WHERE m.sender=$2 AND m.sent_at > now() - interval '1 minute'`, orderID, side, riderChatRate*rateLook).Scan(&recent); err != nil {
			return err
		}
		if recent >= riderChatRate {
			return Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many messages, wait a moment")
		}
		body, token, sec := "", "", 0
		switch in.Kind {
		case "text":
			if in.Text == "" || utf8.RuneCountInString(in.Text) > riderChatTextMax {
				return ErrValidation("a message has 1 to 1000 characters")
			}
			body = in.Text
		case "quick":
			ok := false
			for _, c := range riderQuick[side] {
				ok = ok || c == in.Code
			}
			if !ok {
				return ErrValidation("unknown sentence")
			}
			body = in.Code
		case "image", "voice", "video":
			err := tx.QueryRow(ctx, `SELECT sec FROM rider_media WHERE token=$1 AND order_id=$2 AND sender=$3 AND kind=$4`,
				in.Token, orderID, side, in.Kind).Scan(&sec)
			if isNoRows(err) {
				return ErrValidation("unknown file")
			}
			if err != nil {
				return err
			}
			token = in.Token
		case "location":
			// both sides send where they are (§9.1)
			if body, err = riderLocationBody(ctx, tx, orderID, in.Loc); err != nil {
				return err
			}
		case "sticker":
			if err := a.riderStickerOK(ctx, tx, side, in.Sticker); err != nil {
				return err
			}
			body = strconv.FormatInt(in.Sticker, 10)
		default:
			return ErrValidation("unknown kind of message")
		}
		var riderID *int64
		if side == "rider" {
			riderID = &v.RiderID
		}
		var id int64
		lang := ""
		if in.Kind == "text" && IsLang(v.Lang) {
			lang = v.Lang
		}
		// the message it quotes: one of this order's that the sender can see
		var replyTo *int64
		if in.Reply > 0 {
			var r int64
			err := tx.QueryRow(ctx, `SELECT id FROM rider_messages WHERE id=$1 AND order_id=$2 AND sender <> 'system'`, in.Reply, orderID).Scan(&r)
			if err != nil && !isNoRows(err) {
				return err
			}
			if err == nil {
				replyTo = &r
			}
		}
		// a text's words are kept sealed to their row (chat_seal.go)
		if id, err = nextID(ctx, tx, "rider_messages"); err != nil {
			return err
		}
		kept, sealed, err := a.keptWords(ctx, "rider_messages", id, in.Kind, body)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rider_messages (id, order_id, sender, rider_id, kind, body, token, sec, client_id, lang, reply_to, sealed, has_link)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, id, orderID, side, riderID, in.Kind, kept, token, sec, in.ClientID, lang, replyTo,
			sealed, in.Kind == "text" && hasLink(body)); err != nil {
			return err
		}
		m, err := a.scanRiderMessage(ctx, tx.QueryRow(ctx, `SELECT `+riderMessageCols+` FROM rider_messages m WHERE m.order_id=$1 AND m.id=$3`,
			orderID, t.RiderID, id))
		if err != nil {
			return err
		}
		out = m
		// the lists show a text's beginning, or which ready-made sentence it was
		last, lastKind := body, in.Kind
		switch in.Kind {
		case "text":
			last = preview("text", body)
		case "location":
			last = in.Loc.line()
		case "sticker":
			// "[表情] 谢谢", as in the other conversations
			lastKind, last = a.stickerStored(ctx, body)
			sv := StickerSide{Kind: side, CustomerID: v.CustomerID, RiderID: v.RiderID}
			if err := noteStickerSent(ctx, tx, sv, body, time.Now()); err != nil {
				return err
			}
		}
		last, lastSealed, err := a.keptLast(ctx, "rider_threads", orderID, lastKind, last)
		if err != nil {
			return err
		}
		// writing also means having read what came before (§12.1)
		rs, by := riderCustomerSide, int64(0)
		if side == "rider" {
			rs, by = riderRiderSide, v.RiderID
		}
		if _, err := readBySending(ctx, tx, riderConv, rs, orderID, id, by); err != nil {
			return err
		}
		first := false
		if side == "customer" {
			err = tx.QueryRow(ctx, `UPDATE rider_threads SET msg_count=msg_count+1, last_kind=$2, last_text=$3, last_sender=$4, last_at=now(),
				rider_unread=rider_unread+1, customer_unread=0, customer_read_id=$5, last_sealed=$6 WHERE order_id=$1 RETURNING rider_unread=1`,
				orderID, lastKind, last, side, id, lastSealed).Scan(&first)
		} else {
			err = tx.QueryRow(ctx, `UPDATE rider_threads SET msg_count=msg_count+1, last_kind=$2, last_text=$3, last_sender=$4, last_at=now(),
				customer_unread=customer_unread+1, rider_unread=0, rider_read_id=$5, last_sealed=$6 WHERE order_id=$1 RETURNING customer_unread=1`,
				orderID, lastKind, last, side, id, lastSealed).Scan(&first)
		}
		if err != nil {
			return err
		}
		if first {
			if err := riderChatAlerts(ctx, tx, t, side, id); err != nil {
				return err
			}
		}
		return riderChatNotify(ctx, tx, t)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// inboxConv names the conversation as the customer's inbox does: by the
// order's number, never by an internal id.
func (t *riderThread) inboxConv() string {
	if t.OrderNo == "" {
		return ""
	}
	return InboxRider + ":" + t.OrderNo
}

// riderChatNotify tells the pages of both sides (and the order page) to read
// again, and the store's page of these conversations.
func riderChatNotify(ctx context.Context, q Querier, t *riderThread) error {
	return notify(ctx, q, Event{OrderID: t.OrderID, CustomerID: t.CustomerID, Conv: t.inboxConv(), RiderIDs: []int64{t.RiderID}, RiderTalk: t.BranchID})
}

// RiderChatRead moves the viewer's "read up to" forward to message to (0:
// the last one; docs/READ_RECEIPT_DESIGN.md §4). Both sides' pages hear of
// it when it reached something new: the other's ticks, the viewer's other
// devices.
func (a *App) RiderChatRead(ctx context.Context, v RiderChatViewer, orderID, to int64) (ReadResult, error) {
	var out ReadResult
	side := v.side()
	if side == "staff" {
		return out, nil // the store's page leaves no trace
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := riderThreadFor(ctx, tx, v, orderID, true)
		if err != nil || t.former {
			return err
		}
		s, by := riderCustomerSide, int64(0)
		if side == "rider" {
			s, by = riderRiderSide, v.RiderID
		}
		if out, err = readTo(ctx, tx, riderConv, s, orderID, to, by); err != nil || !out.moved {
			return err
		}
		return riderChatNotify(ctx, tx, t)
	})
	if err == nil && out.moved && side == "customer" {
		// the customer's other devices put its reminders away (§9)
		me := customerIM(v.CustomerID)
		a.tellChatHint(ctx, me, ChatHint{To: me, Peer: fmt.Sprintf("rider:%d", orderID), Read: out.ReadID, Self: true,
			Tag: fmt.Sprintf("rider-chat-%d", orderID)})
	}
	return out, err
}

// AddRiderChatImage keeps a picture one side is about to send and returns its
// token. The browser shrinks it to a JPEG first.
func (a *App) AddRiderChatImage(ctx context.Context, v RiderChatViewer, orderID int64, image []byte) (string, error) {
	if !isJPEG(image, ImageMaxBytes) {
		return "", ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	return a.addRiderMedia(ctx, v, orderID, "image", "image/jpeg", image, nil, 0, riderChatImagesPerHour)
}

func (a *App) addRiderMedia(ctx context.Context, v RiderChatViewer, orderID int64, kind, mime string, content, poster []byte, sec, perHour int) (string, error) {
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tok)
	// sealed (file_seal.go)
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return "", err
	}
	// refused before the file goes anywhere; checked again when it is kept
	if err := a.riderChatCanAdd(ctx, v, orderID, kind, perHour); err != nil {
		return "", err
	}
	// in the private bucket when there is one, else in the database
	var branchID int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&branchID); err != nil {
		return "", err
	}
	who := UploadActor{Type: v.side(), ID: v.CustomerID}
	if v.RiderID != 0 {
		who.ID = v.RiderID
	}
	kept := &keptPicture{}
	if up := (Upload{Data: content, By: who}); kind == "image" {
		if kept, err = a.keepChatPicture(ctx, k, "rider_media", up, branchID, "rider_media", token); err != nil {
			return "", err
		}
	} else if file, err := a.keepChatFile(ctx, k, "rider_media", up, branchID, fileWhat("rider_media", "file", token)); err != nil {
		return "", err
	} else {
		kept.File = *file
	}
	still := &placed{}
	if poster != nil {
		if still, err = a.keepChatFile(ctx, k, "rider_media", Upload{Data: poster, By: who}, branchID, fileWhat("rider_media", "poster", token)); err != nil {
			return "", err
		}
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := a.riderChatMayAdd(ctx, tx, v, orderID, kind, perHour); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rider_media (token, order_id, sender, kind, mime, size, sec, content, object, poster, poster_object, sealed_key, small, small_object)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, token, orderID, v.side(), kind, mime, len(content), sec,
			kept.File.Data, kept.File.Object, still.Data, still.Object, k.id, kept.Small.Data, kept.Small.Object)
		return err
	})
	return token, err
}

// riderChatMayAdd says whether the viewer may add another file of this kind now.
func (a *App) riderChatMayAdd(ctx context.Context, tx pgx.Tx, v RiderChatViewer, orderID int64, kind string, perHour int) error {
	if _, err := a.riderChatWritable(ctx, tx, v, orderID); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM rider_media WHERE order_id=$1 AND sender=$2 AND kind=$3
		AND created_at > now() - interval '1 hour'`, orderID, v.side(), kind).Scan(&n); err != nil {
		return err
	}
	if n >= perHour {
		return Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many files, wait a while")
	}
	return nil
}

func (a *App) riderChatCanAdd(ctx context.Context, v RiderChatViewer, orderID int64, kind string, perHour int) error {
	return a.inTx(ctx, func(tx pgx.Tx) error { return a.riderChatMayAdd(ctx, tx, v, orderID, kind, perHour) })
}

// OpenRiderMedia finds a file of a conversation by the token in its address.
func (a *App) OpenRiderMedia(ctx context.Context, token string) (*MediaFile, error) {
	f := &MediaFile{ctx: ctx, q: a.DB, token: token, table: "rider_media"}
	var object *string
	var key *int32
	var here bool
	err := a.DB.QueryRow(ctx, `SELECT mime, size, created_at, object, sealed_key, content IS NOT NULL FROM rider_media WHERE token=$1`, token).
		Scan(&f.Mime, &f.Size, &f.Created, &object, &key, &here)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if key == nil {
		return nil, errNotSealed
	}
	// read through here, opened a piece at a time, from wherever it is kept
	if here && (object == nil || a.readMovedFromDB(ctx)) {
		object = nil
	}
	f.sealed, err = a.chatFileReader(ctx, "rider_media", token, object)
	if errors.Is(err, ErrSealedGone) {
		return nil, ErrNotFound
	}
	return f, err
}

// RiderMediaPoster is the still picture of a video message.
func (a *App) RiderMediaPoster(ctx context.Context, token string) ([]byte, error) {
	f, err := a.chatFileBy(ctx, `SELECT 'rider_media', 'poster', token, poster, poster_object FROM rider_media
		WHERE token=$1 AND (poster IS NOT NULL OR poster_object IS NOT NULL)`, token)
	return f.Data, err
}

// ---- lists ----

// RiderChatCard is a conversation on someone's list.
type RiderChatCard struct {
	// OrderID: the rider's list; the customer's knows it by OrderNo
	OrderID    int64     `json:"order_id,omitempty"`
	OrderNo    string    `json:"order_no"`
	Token      string    `json:"token,omitempty"`
	PublicNo   string    `json:"public_no"`
	Store      string    `json:"store"`
	Peer       string    `json:"peer"`
	LastKind   string    `json:"last_kind"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"`
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Open       bool      `json:"open"`
	// ClosedAt: when the conversation closed (or will close), once the order ended
	ClosedAt *time.Time `json:"closed_at,omitempty"`
	BranchID int64      `json:"-"`
	conv     int64      // the order, for the customer's inbox, which does not show it
	// the rider, unless they blocked the customer: whose "在线" the inbox shows
	riderSeat string
}

// riderChatsWhere is which of someone's conversations about orders are on
// their list; $2 is how long one stays open after its order, in seconds.
const riderChatsWhere = `(t.msg_count > 0 OR t.ended_at IS NULL OR t.ended_at > now() - make_interval(secs => $2))`

// RiderChats lists the viewer's conversations: the ones that are open or
// have something written in them, newest first; or only these orders'. One of
// an order at the store is not on its rider's list, nor on the customer's
// before anything was written.
func (a *App) RiderChats(ctx context.Context, v RiderChatViewer, only ...int64) ([]RiderChatCard, error) {
	window := a.riderChatWindow()
	where, arg := `t.customer_id=$1 AND (t.msg_count > 0 OR NOT `+threadAtCounter+`)`, v.CustomerID
	if v.side() == "rider" {
		where, arg = `t.rider_id=$1 AND NOT `+threadAtCounter, v.RiderID
	}
	rows, err := a.DB.Query(ctx, `SELECT `+riderThreadCols+`, t.last_kind, t.last_text, t.last_sender, t.msg_count, t.last_sealed`+riderThreadFrom+`
		WHERE `+where+` AND `+riderChatsWhere+onlyThese("t.order_id", 3)+`
		ORDER BY t.last_at DESC LIMIT 50`, arg, window.Seconds(), only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RiderChatCard{}
	for rows.Next() {
		t := &riderThread{}
		c := RiderChatCard{}
		var n int
		var sealed []byte
		if err := rows.Scan(append(t.dest(), &c.LastKind, &c.LastText, &c.LastSender, &n, &sealed)...); err != nil {
			return nil, err
		}
		c.LastText = a.lastWords(ctx, "rider_threads", t.OrderID, c.LastText, sealed)
		c.OrderID, c.OrderNo, c.PublicNo, c.Store, c.LastAt, c.Open, c.BranchID = t.OrderID, t.OrderNo, t.PublicNo, t.Store, t.LastAt, t.open(window), t.BranchID
		if t.EndedAt != nil && !t.atCounter {
			closed := t.EndedAt.Add(window)
			c.ClosedAt = &closed
		}
		if v.side() == "customer" {
			c.Token, c.Peer, c.Unread = a.orderToken(t.nonce), t.RiderName, t.CustomerUnread
			c.conv, c.OrderID = t.OrderID, 0
			if t.RiderID != 0 && !t.RiderBlocked {
				c.riderSeat = UserSeat(t.RiderID)
			}
		} else {
			c.Peer, c.Unread = t.CustomerName, t.RiderUnread
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RiderChatBrief is what an order's page shows about its conversation.
type RiderChatBrief struct {
	Open   bool `json:"open"`
	Unread int  `json:"unread"`
}

// riderChatBriefs finds the conversations of orders for one side: none of
// an order at the store.
func (a *App) riderChatBriefs(ctx context.Context, side string, orderIDs []int64) (map[int64]*RiderChatBrief, error) {
	out := map[int64]*RiderChatBrief{}
	if len(orderIDs) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT t.order_id, t.ended_at, t.customer_unread, t.rider_unread
		FROM rider_threads t JOIN orders o ON o.id = t.order_id JOIN branches b ON b.id = t.branch_id
		WHERE t.order_id = ANY($1) AND NOT `+threadAtCounter, orderIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	window := a.riderChatWindow()
	for rows.Next() {
		var id int64
		var ended *time.Time
		var cu, ru int
		if err := rows.Scan(&id, &ended, &cu, &ru); err != nil {
			return nil, err
		}
		b := &RiderChatBrief{Open: ended == nil || time.Now().Before(ended.Add(window)), Unread: cu}
		if side == "rider" {
			b.Unread = ru
		}
		out[id] = b
	}
	return out, rows.Err()
}

// RiderChatBriefs puts each order's conversation on it, for the customer's
// order page or the rider's tasks.
func (a *App) RiderChatBriefs(ctx context.Context, side string, orders ...*Order) error {
	ids := make([]int64, len(orders))
	for i, o := range orders {
		ids[i] = o.ID
	}
	briefs, err := a.riderChatBriefs(ctx, side, ids)
	if err != nil {
		return err
	}
	for _, o := range orders {
		o.RiderChat = briefs[o.ID]
		// once the conversation is closed the rider's own number goes too
		if side == "customer" && o.Delivery != nil && o.RiderChat != nil && !o.RiderChat.Open {
			o.Delivery.RiderPhone = ""
		}
	}
	return nil
}

// ---- reminders ----

type riderChatAlertJob struct {
	OrderID int64  `json:"order_id"`
	To      string `json:"to"` // rider, customer (push) or sms (the customer's phone)
	MsgID   int64  `json:"msg_id"`
}

// riderChatAlerts queues the reminders for a message that became the other
// side's first unread one.
func riderChatAlerts(ctx context.Context, tx pgx.Tx, t *riderThread, sender string, msgID int64) error {
	after := riderChatNudgeIdle
	if t.EndedAt == nil {
		after = riderChatNudgeBusy
	}
	if sender == "customer" {
		return enqueueAfter(ctx, tx, "rider_chat_alert", riderChatAlertJob{OrderID: t.OrderID, To: "rider", MsgID: msgID}, after)
	}
	if err := enqueueAfter(ctx, tx, "rider_chat_alert", riderChatAlertJob{OrderID: t.OrderID, To: "customer", MsgID: msgID}, after); err != nil {
		return err
	}
	return enqueueAfter(ctx, tx, "rider_chat_alert", riderChatAlertJob{OrderID: t.OrderID, To: "sms", MsgID: msgID}, riderChatSMSAfter)
}

// runRiderChatAlert sends a reminder when the message is still unread.
// Neither a push nor a text carries what was written.
func (a *App) runRiderChatAlert(ctx context.Context, j riderChatAlertJob) error {
	t, err := riderThreadFor(ctx, a.DB, RiderChatViewer{Admin: true}, j.OrderID, false)
	if err == ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	if t.atCounter {
		return nil // taken back to the store since: it is read once the order leaves again
	}
	tag := fmt.Sprintf("rider-chat-%d", t.OrderID)
	url := "/chat/rider/" + a.orderToken(t.nonce)
	switch j.To {
	case "rider":
		if t.RiderUnread == 0 || t.RiderReadID >= j.MsgID {
			return nil
		}
		return a.sendPush(ctx, pushJob{UserID: t.RiderID, Message: PushMessage{TitleKey: "sys.push.rider_chat.customer",
			Body: strings.TrimSpace(t.PublicNo + " " + t.CustomerName), Tag: tag, URL: fmt.Sprintf("/work/chat/%d", t.OrderID)}})
	case "customer":
		if t.CustomerUnread == 0 || t.CustomerReadID >= j.MsgID {
			return nil
		}
		return a.pushConv(ctx, t.CustomerID, InboxRider, t.OrderID, PushMessage{TitleKey: "sys.push.rider_chat.rider",
			Body: strings.TrimSpace(t.Store + " " + t.PublicNo), Tag: tag, URL: url})
	case "sms":
		if t.CustomerUnread == 0 || t.CustomerReadID >= j.MsgID {
			return nil
		}
		return a.riderChatSMS(ctx, t, url)
	}
	return nil
}

// riderChatSMS texts a customer who has no browser to push to, once per order.
func (a *App) riderChatSMS(ctx context.Context, t *riderThread, url string) error {
	var phone, lang string
	var on, hasDevice bool
	var branchID int64
	if err := a.DB.QueryRow(ctx, `SELECT o.customer_phone, o.customer_lang, b.notify_sms,
			EXISTS (SELECT 1 FROM customer_devices d WHERE d.customer_id=o.customer_id), b.id
		FROM orders o JOIN branches b ON b.id=o.branch_id WHERE o.id=$1`, t.OrderID).Scan(&phone, &lang, &on, &hasDevice, &branchID); err != nil {
		return err
	}
	if !on || hasDevice || phone == "" {
		return nil
	}
	// the UPDATE both decides and remembers: one text per order
	tag, err := a.DB.Exec(ctx, `UPDATE rider_threads SET sms_sent=true WHERE order_id=$1 AND NOT sms_sent`, t.OrderID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	// a new store's texts stop at its daily cap: not sent, not marked
	// (review 5b80f72 B19-10)
	if ok, err := storeTextOK(ctx, a.DB, branchID); err != nil || !ok {
		if _, e := a.DB.Exec(ctx, `UPDATE rider_threads SET sms_sent=false WHERE order_id=$1`, t.OrderID); e != nil {
			return e
		}
		return err
	}
	msg := a.sysText(ctx, lang, "sys.sms.rider_chat", "no", t.PublicNo)
	if a.PublicBaseURL != "" {
		msg += " " + strings.TrimRight(a.PublicBaseURL, "/") + url
	}
	sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := a.smsSender().Send(sendCtx, phone, msg); err != nil {
		if _, e := a.DB.Exec(ctx, `UPDATE rider_threads SET sms_sent=false WHERE order_id=$1`, t.OrderID); e != nil {
			return e
		}
		return err
	}
	return nil
}

// RiderChatOrder finds the order a customer's chat address names.
func (a *App) RiderChatOrder(ctx context.Context, token string) (int64, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}
