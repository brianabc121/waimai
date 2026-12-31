package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Platform support (docs/archive/CHAT_DESIGN.md section 17): a customer or a store
// writes to the platform, and the platform's administrators answer from one
// shared inbox, the account p_1. Like a store's inbox, the other side
// sees only "platform support"; which administrator answered travels in the
// message's ex and shows on the platform's page alone.

// platformIM is the platform's one account.
const platformIM = "p_1"

// supportOrdersShown is how many of the other side's orders a support
// conversation knows: what an order card shows and what can be sent.
const supportOrdersShown = 10

var errSupportParty = Err(http.StatusNotFound, "NOT_FOUND", "no such customer or store")

// support reports whether a callback is about a support conversation.
func (h *ChatIn) support() bool {
	from, _ := imParty(h.SendID)
	to, _ := imParty(h.RecvID)
	return from == "platform" || to == "platform"
}

// supportMsg is a support callback's message once it is understood.
type supportMsg struct {
	party   string // the customer's or the store's account
	kind    string // customer or store: who the party is
	id      int64  // the customer's or the branch's id
	sender  string // customer, store or platform
	staffID int64
	msgKind string
	body    string
	orderID int64
	brandID int64 // the brand the message is about, 0 for none
	auto    bool  // written by this system as the platform, not by an administrator
	// the message assistant's own message (assist.go), as in chatMsg
	claimsBot, bot bool
	botLate        bool // signed by the assistant, back after the signature's time
	botCase        int64
	act            string
	replyTo        string // the message this one quotes, as in chatMsg
}

func (h *ChatIn) readSupport() (*supportMsg, error) {
	if h.SessionType != 1 {
		return nil, ErrValidation("only one-to-one chat is supported")
	}
	fromKind, fromID := supportKind(imParty(h.SendID))
	toKind, toID := supportKind(imParty(h.RecvID))
	m := &supportMsg{sender: fromKind}
	switch {
	case h.SendID == platformIM && (toKind == "customer" || toKind == "store"):
		m.party, m.kind, m.id = h.RecvID, toKind, toID
	case h.RecvID == platformIM && (fromKind == "customer" || fromKind == "store"):
		m.party, m.kind, m.id = h.SendID, fromKind, fromID
	default:
		return nil, ErrValidation("support is between the platform and a customer or a store")
	}
	var err error
	if m.msgKind, m.body, m.orderID, err = h.content(); err != nil {
		return nil, err
	}
	var ex struct {
		UID   int64  `json:"uid"`
		Auto  bool   `json:"auto"`
		Brand int64  `json:"brand"`
		Bot   bool   `json:"bot"`
		Act   string `json:"ast"`
		Re    string `json:"re"`
	}
	_ = json.Unmarshal([]byte(h.Ex), &ex)
	m.claimsBot = ex.Bot
	m.replyTo = ex.Re
	if m.sender != "customer" {
		m.staffID = ex.UID
	}
	// a note this system writes as the platform, such as the opening guide's
	// reminders (only the platform's own account sends as the platform)
	m.auto = m.sender == "platform" && ex.Auto && ex.UID == 0 && m.msgKind == "text"
	if m.sender != "platform" {
		m.act = assistAct(ex.Act)
	}
	// a store with several brands says which brand it writes about
	if m.sender == "store" && ex.Brand > 0 {
		m.brandID = ex.Brand
	}
	return m, nil
}

// cardScope is where the cards of a support message go (cards.go): the
// platform, and a customer writing to it, may name any store's things; a
// store its own.
func (m *supportMsg) cardScope() cardScope {
	s := cardScope{Sender: m.sender, AnyStore: m.sender != "store", Support: true}
	if m.kind == "customer" {
		s.CustomerID = m.id
	} else {
		s.BranchID = m.id
	}
	return s
}

// stickerSide is whose "frequently used" a sticker sent here counts for.
func (m *supportMsg) stickerSide() StickerSide {
	switch m.sender {
	case "customer":
		return StickerSide{Kind: "customer", CustomerID: m.id}
	case "store":
		return StickerSide{Kind: "store", BranchID: m.id}
	}
	return StickerSide{Kind: "platform", AdminID: m.staffID}
}

// readSupportChat is readSupport, with the assistant's signature checked.
func (a *App) readSupportChat(h *ChatIn) (*supportMsg, error) {
	m, err := h.readSupport()
	if err != nil {
		return nil, err
	}
	if m.claimsBot {
		m.bot, m.botCase = a.assistBotEx(h.Ex, h.SendID, h.RecvID, m.body)
		m.bot = m.bot && m.sender == "platform" && m.msgKind == "text"
		m.botLate = !m.bot && m.sender == "platform" && m.msgKind == "text" && a.assistBotLate(h.Ex, h.SendID, h.RecvID, m.body)
	}
	return m, nil
}

// supportKind is who a support conversation is with: a store talks to the
// platform from its desk account (s_<id>), never from the account its staff
// answer customers with (b_<id>).
func supportKind(kind string, id int64) (string, int64) {
	switch kind {
	case "desk":
		return "store", id
	case "store":
		return "", 0
	}
	return kind, id
}

// supportParty reads c_<id> or s_<id> and checks that it exists.
func (a *App) supportParty(ctx context.Context, party string) (kind string, id int64, err error) {
	kind, id = supportKind(imParty(party))
	var ok bool
	switch kind {
	case "customer":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id=$1)`, id).Scan(&ok)
	case "store":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL)`, id).Scan(&ok)
	}
	if err != nil {
		return "", 0, err
	}
	if !ok {
		return "", 0, errSupportParty
	}
	return kind, id, nil
}

// supportCheck answers "may this support message go out?".
func (a *App) supportCheck(ctx context.Context, h ChatIn) error {
	m, err := a.readSupportChat(&h)
	if err != nil {
		return err
	}
	if m.claimsBot && !m.bot {
		return Err(http.StatusForbidden, "FORBIDDEN", "not the assistant")
	}
	if _, _, err := a.supportParty(ctx, m.party); err != nil {
		return err
	}
	if m.bot {
		return nil
	}
	// a muted customer, or a store whose chat is closed, can still reach the
	// platform: that is where they ask why
	var ok bool
	switch m.sender {
	case "store":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id=r.user_id
			WHERE r.branch_id=$1 AND r.user_id=$2 AND u.active AND r.role IN ('owner','manager','cashier'))`, m.id, m.staffID).Scan(&ok)
	case "platform":
		ok = m.auto
		if !ok {
			err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id=$1 AND active AND is_platform_admin)`, m.staffID).Scan(&ok)
		}
	default:
		ok = true
	}
	if err != nil {
		return err
	}
	if !ok {
		return Err(http.StatusForbidden, "FORBIDDEN", "not allowed to write for this side")
	}
	switch m.msgKind {
	case "quick":
		return ErrValidation("quick sentences are for a store's conversation")
	case "voice", "video":
		if err := a.chatMediaSent(ctx, h, m.msgKind, m.body); err != nil {
			return err
		}
	case "image":
		side := "party"
		if m.sender == "platform" {
			side = "platform"
		}
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM support_images WHERE token=$1 AND party=$2 AND sender=$3)`,
			m.body, m.party, side).Scan(&ok)
	case "order":
		col := "customer_id"
		if m.kind == "store" {
			col = "branch_id"
		}
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id=$1 AND `+col+`=$2)`, m.orderID, m.id).Scan(&ok)
	case "cards":
		if err := a.checkCards(ctx, a.DB, m.cardScope(), cardsOfBody(m.body)); err != nil {
			return err
		}
	case "sticker":
		// a store sends GIFs here too only with the membership (Q8)
		if err := a.checkStickerSend(ctx, m.sender, m.id, m.body); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrValidation("the picture or the order does not belong to this conversation")
	}
	if m.brandID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE id=$1 AND branch_id=$2)`, m.brandID, m.id).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("the brand is not this store's")
		}
	}
	var recent int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT m.sender, m.sent_at FROM support_messages m
			WHERE `+inThread("m.thread_id", `(SELECT t.id FROM support_threads t WHERE t.party=$1)`)+` ORDER BY m.thread_id DESC, m.id DESC LIMIT $3) m
		WHERE m.sender=$2 AND m.sent_at > now() - interval '1 minute'`, m.party, m.sender, chatRate*rateLook).Scan(&recent); err != nil {
		return err
	}
	if recent >= chatRate {
		return Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many messages, wait a moment")
	}
	return nil
}

// supportKeep keeps this system's copy of a support message.
func (a *App) supportKeep(ctx context.Context, h ChatIn) (read int64, err error) {
	m, err := a.readSupportChat(&h)
	if err != nil || m.bot || m.botLate {
		return 0, nil // nothing this system keeps; the assistant stored its own already
	}
	if h.ServerMsgID == "" {
		return 0, ErrValidation("serverMsgID is required")
	}
	at := time.Now()
	if h.SendTime > 0 {
		at = time.UnixMilli(h.SendTime)
	}
	lastKind, lastText := m.msgKind, preview(m.msgKind, m.body)
	if m.msgKind == "cards" {
		m.body, lastKind, lastText = a.cardsStored(ctx, m.body)
	}
	if m.msgKind == "sticker" {
		lastKind, lastText = a.stickerStored(ctx, m.body)
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var customer, branch *int64
		if m.kind == "customer" {
			customer = &m.id
		} else {
			branch = &m.id
		}
		var threadID int64
		err := tx.QueryRow(ctx, `INSERT INTO support_threads (party, customer_id, branch_id, last_at) VALUES ($1,$2,$3,$4)
			ON CONFLICT (party) DO UPDATE SET party=EXCLUDED.party RETURNING id`, m.party, customer, branch, at).Scan(&threadID)
		if err != nil {
			return err
		}
		var staff, order, brand *int64
		if m.staffID != 0 {
			staff = &m.staffID
		}
		if m.orderID != 0 {
			order = &m.orderID
			// an order card is about its order's brand
			var ob *int64
			if err := tx.QueryRow(ctx, `SELECT brand_id FROM orders WHERE id=$1`, m.orderID).Scan(&ob); err != nil && !isNoRows(err) {
				return err
			}
			if ob != nil {
				m.brandID = *ob
			}
		}
		if m.brandID != 0 {
			brand = &m.brandID
		}
		msgID, err := nextID(ctx, tx, "support_messages")
		if err != nil {
			return err
		}
		body, sealed, err := a.keptWords(ctx, "support_messages", msgID, m.msgKind, m.body)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO support_messages (id, thread_id, sender, staff_user_id, kind, body, order_id, im_msg_id, sent_at, brand_id,
				client_msg_id, assist_act, ex, reply_to, sealed, has_link)
			VALUES ($14, $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,
				(SELECT x.id FROM support_messages x WHERE x.thread_id=$1 AND $13 <> '' AND (x.client_msg_id=$13 OR x.im_msg_id=$13)
					ORDER BY (x.im_msg_id = $13) DESC, x.id LIMIT 1), $15, $16)
			ON CONFLICT (im_msg_id) DO NOTHING RETURNING id`,
			threadID, m.sender, staff, m.msgKind, body, order, h.ServerMsgID, at, brand, h.ClientMsgID, m.act, keptEx(h.Ex), m.replyTo,
			msgID, sealed, sealsWords(m.msgKind) && hasLink(m.body)).Scan(&msgID)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if m.msgKind == "sticker" {
			if err := noteStickerSent(ctx, tx, m.stickerSide(), m.body, at); err != nil {
				return err
			}
		}
		// the conversation keeps the brand its latest message was about
		if brand != nil {
			if _, err := tx.Exec(ctx, `UPDATE support_threads SET brand_id=$2 WHERE id=$1`, threadID, brand); err != nil {
				return err
			}
		}
		// as in chat.go: the writer has read what came before, and this
		// message; someone at the platform who answers takes its "mark
		// unread" away (docs/READ_RECEIPT_DESIGN.md §6.3)
		gate, err := a.assistSupportMessage(ctx, tx, m, threadID, msgID)
		if err != nil {
			return err
		}
		// a program answering for the platform (ops_support.go)
		if err := supportAPIHeard(ctx, tx, m, threadID, msgID); err != nil {
			return err
		}
		unread := `platform_unread = platform_unread + 1,
			party_unread = 0, party_read_id = $7, resolved_at = NULL, resolved_by = NULL`
		if gate.Quiet {
			// the assistant is on it: the platform is told once the need is clear
			unread = `party_unread = 0, party_read_id = $7, resolved_at = NULL, resolved_by = NULL`
			// never unread for the platform (review 5b80f72 B19-7)
			if _, err := tx.Exec(ctx, `UPDATE support_messages SET quiet=true WHERE id=$1`, msgID); err != nil {
				return err
			}
		}
		side := supportPartySide
		if m.sender == "platform" {
			side = supportOwnSide
			unread = `party_unread = party_unread + 1,
				platform_unread = 0, platform_read_id = $7, platform_marked_at = NULL, platform_marked_by = NULL`
		}
		if read, err = readBySending(ctx, tx, supportConv, side, threadID, msgID, m.staffID); err != nil {
			return err
		}
		var partyUnread int
		keptText, lastSealed, err := a.keptLast(ctx, "support_threads", threadID, lastKind, lastText)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE support_threads SET last_kind=$2, last_text=$3, last_sender=$4, last_at=$5, last_sealed=$6,
			msg_count = msg_count + 1, `+unread+` WHERE id=$1 RETURNING party_unread`,
			threadID, lastKind, keptText, m.sender, at, lastSealed, msgID).Scan(&partyUnread); err != nil {
			return err
		}
		if m.sender == "platform" && partyUnread == 1 {
			if err := enqueueAfter(ctx, tx, "support_alert", supportAlertJob{ThreadID: threadID}, chatNudgeAfter); err != nil {
				return err
			}
		}
		if m.kind == "store" {
			return notify(ctx, tx, supportEvent(m.id))
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return read, nil
}

// supportAlertJob reminds a customer or a store of an answer from the
// platform that is still unread a little after it came.
type supportAlertJob struct {
	ThreadID int64 `json:"thread_id"`
}

func (a *App) runSupportAlert(ctx context.Context, j supportAlertJob) error {
	var customer, branch *int64
	var unread int
	err := a.DB.QueryRow(ctx, `SELECT customer_id, branch_id, party_unread FROM support_threads WHERE id=$1`, j.ThreadID).
		Scan(&customer, &branch, &unread)
	if isNoRows(err) || unread == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	tag := fmt.Sprintf("support-%d", j.ThreadID)
	if customer != nil {
		m := PushMessage{TitleKey: "sys.push.support.title", BodyKey: "sys.push.support.answered", Tag: tag, URL: "/me/support/chat"}
		if err := a.pushPreview(ctx, *customer, "support_messages", j.ThreadID, "'platform'", &m); err != nil {
			return err
		}
		return a.pushConv(ctx, *customer, InboxSupport, 0, m)
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT r.user_id FROM user_branch_roles r JOIN users u ON u.id=r.user_id
		WHERE r.branch_id=$1 AND u.active AND r.role IN ('owner','manager','cashier')
		  AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id=r.user_id)`, *branch)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	m := PushMessage{TitleKey: "sys.push.support.merchant_title", BodyKey: "sys.push.support.open", Tag: tag, URL: "/merchant/support"}
	for _, u := range users {
		if err := a.sendPush(ctx, pushJob{UserID: u, Message: m}); err != nil {
			log.Printf("support: reminder to user %d: %v", u, err)
		}
	}
	return nil
}

// ---- signing in ----

// StoreDeskLogin is a store's page for its messages with the platform: only
// for those with the support permission.
func (a *App) StoreDeskLogin(branchID int64) *ChatLogin {
	return a.chatLogin(deskIM(branchID))
}

// PlatformChatLogin is an administrator's page for the platform's inbox.
func (a *App) PlatformChatLogin() *ChatLogin {
	return a.chatLogin(platformIM)
}

// ---- the customer's and the store's side ----

// SupportChat is what the customer's or the store's support page starts from.
type SupportChat struct {
	Peer       string      `json:"peer"`
	ThreadID   int64       `json:"thread_id"`
	Unread     int         `json:"unread"`
	PeerReadID int64       `json:"peer_read_id"` // the platform read up to this message
	LastID     int64       `json:"last_id"`      // the last message's number (CustomerChat.LastID)
	Orders     []ChatOrder `json:"orders"`
	// Assist: whether the platform's assistant answers, and its inquiry
	Assist *AssistState `json:"assist"`
	// Presence: whether an administrator has the platform's back office in view (presence.go)
	Presence *Presence `json:"presence,omitempty"`
}

// SupportOf opens a customer's (c_<id>) or a store's (b_<id>) conversation
// with the platform. withTokens gives a customer the links to their orders.
func (a *App) SupportOf(ctx context.Context, party string, withTokens bool) (*SupportChat, error) {
	out := &SupportChat{Peer: platformIM, Orders: []ChatOrder{}}
	kind, id, err := a.supportParty(ctx, party)
	if err != nil {
		return nil, err
	}
	if out.Orders, err = supportOrders(ctx, a.DB, kind, id); err != nil {
		return nil, err
	}
	if withTokens {
		for i := range out.Orders {
			out.Orders[i].Token = a.orderToken(out.Orders[i].nonce)
			out.Orders[i].ID = 0 // a customer's page: no internal ids
		}
	}
	err = a.DB.QueryRow(ctx, `SELECT id, party_unread, platform_read_id,
			COALESCE((SELECT max(lm.id) FROM support_messages lm WHERE lm.thread_id = t.id), 0) FROM support_threads t WHERE party=$1`, party).
		Scan(&out.ThreadID, &out.Unread, &out.PeerReadID, &out.LastID)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if out.Assist, err = a.assistStateOf(ctx, "support", out.ThreadID, 0); err != nil {
		return nil, err
	}
	if out.Presence, err = a.seatPresence(ctx, PlatformSeat); err != nil {
		return nil, err
	}
	return out, nil
}

func supportOrders(ctx context.Context, q Querier, kind string, id int64) ([]ChatOrder, error) {
	col := "o.customer_id"
	if kind == "store" {
		col = "o.branch_id"
	}
	rows, err := q.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.acceptance_status, o.fulfillment_status, o.service_type, o.total, o.currency, o.created_at,
			`+openOrder("o")+`, o.token_nonce, b.name,
			COALESCE(br.id,0), COALESCE(br.name,''), COALESCE(br.color,'')
		FROM orders o JOIN branches b ON b.id=o.branch_id LEFT JOIN brands br ON br.id=o.brand_id WHERE `+col+`=$1 AND o.channel <> 'dine_in' ORDER BY o.id DESC LIMIT $2`, id, supportOrdersShown)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatOrder{}
	for rows.Next() {
		var o ChatOrder
		var acc, ful string
		if err := rows.Scan(&o.ID, &o.OrderNo, &o.PublicNo, &acc, &ful, &o.Service, &o.Total, &o.Currency, &o.CreatedAt, &o.Open, &o.nonce, &o.StoreName,
			&o.BrandID, &o.BrandName, &o.BrandColor); err != nil {
			return nil, err
		}
		o.Status = DisplayStatus(acc, ful)
		out = append(out, o)
	}
	return out, rows.Err()
}

// SupportUnread counts the platform's answers a customer or a store has not read.
func (a *App) SupportUnread(ctx context.Context, party string) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(party_unread),0) FROM support_threads WHERE party=$1`, party).Scan(&n)
	return n, err
}

// ReadSupport moves the party's or the platform's reading of a support
// conversation forward to the message to (0: the last one); by is the member
// of staff (a store's) or the administrator who read. An administrator
// reading takes the platform's "mark unread" away (docs/READ_RECEIPT_DESIGN.md §6.3).
func (a *App) ReadSupport(ctx context.Context, party string, byPlatform bool, to, by int64) (ReadResult, error) {
	s := supportPartySide
	if byPlatform {
		s = supportOwnSide
	}
	var out ReadResult
	var threadID int64
	var branch *int64
	var unmarked bool
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, branch_id FROM support_threads WHERE party=$1`, party).Scan(&threadID, &branch)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if out, err = readTo(ctx, tx, supportConv, s, threadID, to, by); err != nil {
			return err
		}
		if byPlatform {
			tag, err := tx.Exec(ctx, `UPDATE support_threads SET platform_marked_at=NULL, platform_marked_by=NULL WHERE id=$1 AND platform_marked_at IS NOT NULL`, threadID)
			if err != nil {
				return err
			}
			unmarked = tag.RowsAffected() > 0
		}
		return nil
	})
	if err != nil || threadID == 0 {
		return out, err
	}
	if out.moved {
		me, peer := party, platformIM
		if byPlatform {
			me, peer = peer, me
		}
		a.tellRead(ctx, me, peer, out.ReadID, fmt.Sprintf("support-%d", threadID))
	}
	if unmarked {
		if err := notify(ctx, a.DB, Event{Platform: true}); err != nil {
			return out, err
		}
	}
	if out.moved && branch != nil {
		return out, notify(ctx, a.DB, supportEvent(*branch))
	}
	return out, nil
}

// MarkSupport is the platform's "mark unread" on a support conversation, or
// takes it away (§6.3).
func (a *App) MarkSupport(ctx context.Context, party string, by int64, unread bool) error {
	q := `UPDATE support_threads SET platform_marked_at=NULL, platform_marked_by=NULL WHERE party=$1 AND $2::bigint = $2`
	if unread {
		q = `UPDATE support_threads SET platform_marked_at=now(), platform_marked_by=NULLIF($2::bigint, 0) WHERE party=$1`
	}
	tag, err := a.DB.Exec(ctx, q, party, by)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return notify(ctx, a.DB, Event{Platform: true})
}

// ReadAllSupport is the platform's "mark all read" (§6.3): every support
// conversation read to its last message, the marks gone. It says how many.
func (a *App) ReadAllSupport(ctx context.Context, by int64) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT party FROM support_threads WHERE platform_unread > 0 OR platform_marked_at IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	parties, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for _, p := range parties {
		if _, err := a.ReadSupport(ctx, p, true, 0, by); err != nil {
			return 0, err
		}
	}
	return len(parties), nil
}

// AddSupportImage keeps a picture about to be sent in a support conversation.
// byPlatform: the platform is sending it to party.
func (a *App) AddSupportImage(ctx context.Context, party string, byPlatform bool, up Upload) (string, error) {
	if up.Token != "" {
		return "", errChatFileHere
	}
	if !isJPEG(up.Data, ImageMaxBytes) {
		return "", ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	if _, _, err := a.supportParty(ctx, party); err != nil {
		return "", err
	}
	side := "party"
	if byPlatform {
		side = "platform"
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM support_images WHERE party=$1 AND sender=$2 AND created_at > now() - interval '1 hour'`,
		party, side).Scan(&n); err != nil {
		return "", err
	}
	if n >= chatImagesPerHour {
		return "", Err(429, "CHAT_TOO_FAST", "too many pictures, wait a while")
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tok)
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return "", err
	}
	f, err := a.keepChatPicture(ctx, k, "support", up, 0, "support_images", token)
	if err != nil {
		return "", err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO support_images (token, party, sender, content, object, sealed_key, small, small_object) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		token, party, side, f.File.Data, f.File.Object, k.id, f.Small.Data, f.Small.Object)
	return token, err
}

// ---- the platform's inbox ----

// SupportRow is one conversation in the platform's support inbox.
type SupportRow struct {
	ID         int64  `json:"id"`
	Party      string `json:"party"`
	Kind       string `json:"kind"` // customer or store
	CustomerID int64  `json:"customer_id,omitempty"`
	BranchID   int64  `json:"branch_id,omitempty"`
	Name       string `json:"name"`
	Phone      string `json:"phone"`
	PhoneTail  string `json:"phone_tail"`
	Merchant   string `json:"merchant,omitempty"`
	// the brand the latest message that named one was about
	BrandID    int64  `json:"brand_id,omitempty"`
	BrandName  string `json:"brand_name,omitempty"`
	BrandColor string `json:"brand_color,omitempty"`
	// StoreName is the brand's store, for a customer's conversation
	StoreName  string     `json:"store_name,omitempty"`
	LastKind   string     `json:"last_kind"`
	LastText   string     `json:"last_text"`
	LastSender string     `json:"last_sender"`
	LastAt     time.Time  `json:"last_at"`
	Unread     int        `json:"unread"`
	Count      int        `json:"count"`
	PeerReadID int64      `json:"peer_read_id"` // the customer or the store read up to this message
	LastID     int64      `json:"last_id"`      // the last message's number: the list's ✓ or ✓✓
	ResolvedAt *time.Time `json:"resolved_at"`
	Resolver   string     `json:"resolved_by,omitempty"`
	// Assist is the platform assistant's latest inquiry here
	Assist *ThreadAssist `json:"assist,omitempty"`
	// Presence: the customer or the store (its "平台消息" desk), presence.go
	Presence *Presence `json:"presence,omitempty"`
	// Marked: an administrator marked it unread (docs/READ_RECEIPT_DESIGN.md §6.3)
	Marked *ReadMark `json:"marked,omitempty"`
	// Lv is a customer's level (the real one, whatever they show others; 0
	// while the levels are not on), First that it is answered first
	// (docs/USER_LEVEL_DESIGN.md §8.1 "平台客服优先")
	Lv    int  `json:"lv,omitempty"`
	First bool `json:"first,omitempty"`
	// Seen: which administrator saw the customer's or the store's last
	// message, and whether it waits for an answer (§6.1, §6.2)
	Seen *DeskSeen `json:"seen,omitempty"`
	// APIHuman: a program answers the platform's support (ops_support.go)
	// and a person of the platform has this one now: asked (转人工),
	// script (the program handed it over), admin (someone answered here)
	APIHuman string `json:"api_human,omitempty"`
}

// supportPresence fills in the rows' customers and stores, as the platform sees them.
func (a *App) supportPresence(ctx context.Context, rows []*SupportRow) error {
	var cids []int64
	var seats []string
	for _, r := range rows {
		if r.Kind == "store" {
			seats = append(seats, StoreSeat(r.BranchID, DeskSupport))
		} else {
			cids = append(cids, r.CustomerID)
		}
	}
	cs, err := a.customersPresence(ctx, cids, presenceViewer{platform: true})
	if err != nil {
		return err
	}
	ss, err := a.presenceOf(ctx, seats)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Kind == "store" {
			r.Presence = ss[StoreSeat(r.BranchID, DeskSupport)]
		} else {
			r.Presence = cs[r.CustomerID]
		}
	}
	return nil
}

type SupportList struct {
	Chats  []SupportRow `json:"chats"`
	Total  int          `json:"total"`
	Unread int          `json:"unread"` // conversations with something unread
	Open   int          `json:"open"`   // conversations not marked dealt with
	Needs  int          `json:"needs"`  // needs the assistant gathered, waiting
	// Waiting: conversations seen and not answered (已读未回, §6.2)
	Waiting int `json:"waiting"`
	// API: a working ops key may answer support conversations (YY49):
	// the rows say which a person of the platform has now
	API bool `json:"api"`
}

// SupportFilter narrows the platform's inbox.
type SupportFilter struct {
	Q      string
	Who    string // customer or store
	Unread bool
	Open   bool
	// Need, Bot, Waiting: as in ChatFilter
	Need, Bot, Waiting bool
	Page
}

const supportName = `CASE WHEN t.customer_id IS NOT NULL THEN COALESCE(NULLIF(c.nickname,''), (SELECT o.customer_name FROM orders o
	WHERE o.customer_id=t.customer_id ORDER BY o.id DESC LIMIT 1), '') ELSE b.name END`

const supportCols = `t.id, t.party, COALESCE(t.customer_id,0), COALESCE(t.branch_id,0), ` + supportName + `,
	COALESCE(c.phone, b.phone, ''), COALESCE(m.name, ''), t.last_kind, t.last_text, t.last_sender, t.last_at,
	t.platform_unread, t.msg_count, t.party_read_id, COALESCE((SELECT max(lm.id) FROM support_messages lm WHERE lm.thread_id = t.id), 0), t.resolved_at, COALESCE(NULLIF(ru.display_name,''), ru.username, ''),
	COALESCE(tb.id,0), COALESCE(tb.name,''), COALESCE(tb.color,''), COALESCE(tbb.name,''), t.last_sealed,
	t.platform_marked_at, (SELECT COALESCE(NULLIF(mu.display_name,''), mu.username, '') FROM users mu WHERE mu.id = t.platform_marked_by),
	CASE WHEN t.customer_id IS NULL THEN 0 ELSE customer_level(t.customer_id) END, t.api_human_why`

const supportFrom = ` FROM support_threads t LEFT JOIN customers c ON c.id=t.customer_id LEFT JOIN branches b ON b.id=t.branch_id
	LEFT JOIN merchants m ON m.id=b.merchant_id LEFT JOIN users ru ON ru.id=t.resolved_by
	LEFT JOIN brands tb ON tb.id=t.brand_id LEFT JOIN branches tbb ON tbb.id=tb.branch_id`

func (a *App) scanSupport(ctx context.Context, row interface{ Scan(...any) error }) (SupportRow, error) {
	var r SupportRow
	var sealed []byte
	var mark markRow
	err := row.Scan(&r.ID, &r.Party, &r.CustomerID, &r.BranchID, &r.Name, &r.Phone, &r.Merchant, &r.LastKind, &r.LastText,
		&r.LastSender, &r.LastAt, &r.Unread, &r.Count, &r.PeerReadID, &r.LastID, &r.ResolvedAt, &r.Resolver,
		&r.BrandID, &r.BrandName, &r.BrandColor, &r.StoreName, &sealed, &mark.at, &mark.by, &r.Lv, &r.APIHuman)
	r.Marked = mark.mark()
	r.LastText = a.lastWords(ctx, "support_threads", r.ID, r.LastText, sealed)
	r.Kind = "customer"
	if r.BranchID != 0 {
		r.Kind = "store"
	}
	if r.Phone != "" {
		r.PhoneTail = last4(r.Phone)
	}
	return r, err
}

// AdminSupport lists the platform's support conversations: the unread ones
// first, then the latest. q looks in names, phones and the messages.
func (a *App) AdminSupport(ctx context.Context, f SupportFilter) (*SupportList, error) {
	where, args := `true`, []any{}
	switch f.Who {
	case "customer":
		where += ` AND t.customer_id IS NOT NULL`
	case "store":
		where += ` AND t.branch_id IS NOT NULL`
	}
	if f.Unread {
		where += ` AND (t.platform_unread > 0 OR t.platform_marked_at IS NOT NULL)`
	}
	if f.Open {
		where += ` AND t.resolved_at IS NULL`
	}
	where += assistListFilter("support", f.Need, f.Bot)
	waiting, err := a.deskWaiting(ctx, supportDesk, nil)
	if err != nil {
		return nil, err
	}
	if f.Waiting {
		args = append(args, waiting)
		where += fmt.Sprintf(` AND t.id = ANY($%d)`, len(args))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		args = append(args, like(q), searchedOrderNo(q), phoneLook(q))
		n, ph := len(args)-2, fmt.Sprintf("$%d", len(args))
		// people, phones, a store's address, orders (the store's number or
		// the order number): the words are kept sealed (chat_seal.go)
		where += fmt.Sprintf(` AND (%s ILIKE $%d OR %s OR %s OR m.name ILIKE $%d OR b.slug ILIKE $%d
			OR tb.name ILIKE $%d OR EXISTS (SELECT 1 FROM brands xb WHERE xb.branch_id=t.branch_id AND xb.name ILIKE $%d)
			OR EXISTS (SELECT 1 FROM orders o WHERE (o.public_no ILIKE $%d OR o.order_no = $%d)
				AND (o.customer_id=t.customer_id OR o.branch_id=t.branch_id)))`,
			supportName, n, phoneHas("c.phone", ph), phoneHas("b.phone", ph), n, n, n, n, n, n+1)
	}
	out := &SupportList{Chats: []SupportRow{}, Waiting: len(waiting)}
	if err := a.DB.QueryRow(ctx, `SELECT count(*)`+supportFrom+` WHERE `+where, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE platform_unread > 0 OR platform_marked_at IS NOT NULL), count(*) FILTER (WHERE resolved_at IS NULL),
			(SELECT count(*) FROM assist_cases WHERE kind='support' AND status='pending'), `+opsSupportOn+`
		FROM support_threads`).Scan(&out.Unread, &out.Open, &out.Needs, &out.API); err != nil {
		return nil, err
	}
	// among the unread, the customers whose level is answered first come
	// first (docs/USER_LEVEL_DESIGN.md §8.1); the rest as before
	first, err := supportFirstLevels(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	args = append(args, first)
	levelFirst := fmt.Sprintf(`CASE WHEN t.customer_id IS NOT NULL AND (t.platform_unread > 0 OR t.platform_marked_at IS NOT NULL)
		THEN customer_level(t.customer_id) = ANY($%d::int[]) ELSE false END DESC`, len(args))
	limit, offset := f.limitOffset()
	args = append(args, limit, offset)
	rows, err := a.DB.Query(ctx, `SELECT `+supportCols+supportFrom+` WHERE `+where+
		fmt.Sprintf(` ORDER BY `+assistFirstOrder("support")+`, (t.platform_unread > 0 OR t.platform_marked_at IS NOT NULL) DESC, `+levelFirst+`, t.last_at DESC, t.id DESC LIMIT $%d OFFSET $%d`,
			len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := a.scanSupport(ctx, rows)
		if err != nil {
			return nil, err
		}
		r.First = slices.Contains(first, int32(r.Lv))
		out.Chats = append(out.Chats, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]int64, len(out.Chats))
	for i := range out.Chats {
		ids[i] = out.Chats[i].ID
	}
	as, err := a.threadAssists(ctx, "support", ids)
	if err != nil {
		return nil, err
	}
	seen, err := a.deskSeen(ctx, supportDesk, nil, `t.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	rs := make([]*SupportRow, len(out.Chats))
	for i := range out.Chats {
		out.Chats[i].Assist, out.Chats[i].Seen = as[out.Chats[i].ID], seen[out.Chats[i].ID]
		if !out.API {
			out.Chats[i].APIHuman = "" // no program answers: nothing to hand back
		}
		rs[i] = &out.Chats[i]
	}
	return out, a.supportPresence(ctx, rs)
}

// AdminSupportUnread is the number on the platform's "support" entry.
func (a *App) AdminSupportUnread(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT (SELECT COALESCE(sum(platform_unread),0) FROM support_threads)
		+ (SELECT count(*) FROM assist_cases WHERE kind='support' AND status='pending')`).Scan(&n)
	return n, err
}

// SupportDetail is what the platform sees beside one support conversation.
// There may be no conversation yet: the platform can write first.
type SupportDetail struct {
	SupportRow
	Started  *time.Time  `json:"started_at"`
	Orders   []ChatOrder `json:"orders"`
	Slug     string      `json:"slug,omitempty"`
	Merchant int64       `json:"merchant_id,omitempty"`
	Muted    bool        `json:"muted"`
	Since    time.Time   `json:"since"` // the customer's account, or the store, was made
	Enabled  bool        `json:"chat_enabled"`
	// Brands are the store's brands, or those the customer's messages and
	// orders were about: what the page names a message's brand by
	Brands []BrandRef `json:"brands"`
	// the platform assistant's inquiries here
	Cases []AssistCaseView `json:"cases"`
}

func (a *App) AdminSupportChat(ctx context.Context, party string) (*SupportDetail, error) {
	kind, id, err := a.supportParty(ctx, party)
	if err != nil {
		return nil, err
	}
	out := &SupportDetail{}
	row, err := a.scanSupport(ctx, a.DB.QueryRow(ctx, `SELECT `+supportCols+supportFrom+` WHERE t.party=$1`, party))
	if err == nil && row.APIHuman != "" {
		var on bool
		if err := a.DB.QueryRow(ctx, `SELECT `+opsSupportOn).Scan(&on); err != nil {
			return nil, err
		}
		if !on {
			row.APIHuman = "" // no program answers: nothing to hand back
		}
	}
	switch {
	case err == nil:
		out.SupportRow = row
		seen, err := a.deskSeen(ctx, supportDesk, nil, `t.id = $1`, row.ID)
		if err != nil {
			return nil, err
		}
		out.Seen = seen[row.ID]
		var started time.Time
		if err := a.DB.QueryRow(ctx, `SELECT created_at FROM support_threads WHERE id=$1`, row.ID).Scan(&started); err != nil {
			return nil, err
		}
		out.Started = &started
	case isNoRows(err):
		out.Party, out.Kind = party, kind
	default:
		return nil, err
	}
	if kind == "customer" {
		out.CustomerID = id
		err = a.DB.QueryRow(ctx, `SELECT COALESCE(NULLIF(c.nickname,''), (SELECT o.customer_name FROM orders o WHERE o.customer_id=c.id ORDER BY o.id DESC LIMIT 1), ''),
			c.phone, c.chat_muted_at IS NOT NULL, c.created_at FROM customers c WHERE c.id=$1`, id).Scan(&out.Name, &out.Phone, &out.Muted, &out.Since)
	} else {
		out.BranchID = id
		err = a.DB.QueryRow(ctx, `SELECT b.name, b.phone, b.slug, m.name, m.id, b.chat_enabled, b.created_at
			FROM branches b JOIN merchants m ON m.id=b.merchant_id WHERE b.id=$1`, id).
			Scan(&out.Name, &out.Phone, &out.Slug, &out.SupportRow.Merchant, &out.Merchant, &out.Enabled, &out.Since)
	}
	if err != nil {
		return nil, err
	}
	if out.Phone != "" {
		out.PhoneTail = last4(out.Phone)
	}
	if out.Orders, err = supportOrders(ctx, a.DB, kind, id); err != nil {
		return nil, err
	}
	if out.Brands, err = a.supportBrands(ctx, kind, id, party); err != nil {
		return nil, err
	}
	if out.Cases, err = a.SupportCases(ctx, party); err != nil {
		return nil, err
	}
	return out, a.supportPresence(ctx, []*SupportRow{&out.SupportRow})
}

// AdminResolveSupport marks a support conversation dealt with, or open again.
func (a *App) AdminResolveSupport(ctx context.Context, actor AdminActor, party string, resolved bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `UPDATE support_threads SET resolved_at = CASE WHEN $2 THEN now() END,
			resolved_by = CASE WHEN $2 THEN $3::bigint END`+supportResolvedBack+` WHERE party=$1 RETURNING id`, party, resolved, actor.ID).Scan(&id)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, map[bool]string{true: "support.resolve", false: "support.reopen"}[resolved], "support", id, map[string]any{"party": party})
	})
}

// supportCleanup is run daily with the chat's clean-ups.
var supportCleanup = []string{
	fmt.Sprintf(`DELETE FROM support_messages WHERE sent_at < now() - interval '%d days'`, chatKeepDays),
	fmt.Sprintf(`DELETE FROM support_images WHERE created_at < now() - interval '%d days'`, chatImageKeepDays),
	fmt.Sprintf(`DELETE FROM support_threads t WHERE t.last_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM support_messages s WHERE s.thread_id=t.id)`, chatKeepDays),
}

// SupportThreadOf is the party's conversation with the platform as a row of
// the customer's message list, or nil when there is none yet.
func (a *App) SupportThreadOf(ctx context.Context, party string) (*ChatThread, error) {
	t := &ChatThread{Peer: platformIM}
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT id, last_kind, last_text, CASE WHEN last_sender='platform' THEN 'store' ELSE 'customer' END,
			last_at, party_unread, msg_count, platform_read_id, COALESCE((SELECT max(lm.id) FROM support_messages lm WHERE lm.thread_id = t.id), 0), last_sealed FROM support_threads t WHERE party=$1`, party).
		Scan(&t.ID, &t.LastKind, &t.LastText, &t.LastSender, &t.LastAt, &t.Unread, &t.Count, &t.PeerReadID, &t.LastID, &sealed)
	if isNoRows(err) {
		return nil, nil
	}
	t.LastText = a.lastWords(ctx, "support_threads", t.ID, t.LastText, sealed)
	return t, err
}

// CustomerParty and StoreParty are the accounts a support conversation is with.
func CustomerParty(id int64) string { return customerIM(id) }
func StoreParty(id int64) string    { return deskIM(id) }

// supportBrands are the brands a support conversation can be about: a
// store's own, main first; for a customer those of their messages and orders.
func (a *App) supportBrands(ctx context.Context, kind string, id int64, party string) ([]BrandRef, error) {
	where, args := `br.branch_id=$1`, []any{id}
	if kind == "customer" {
		where, args = `br.id IN (SELECT s.brand_id FROM support_messages s JOIN support_threads t ON t.id=s.thread_id WHERE t.party=$1
			UNION SELECT o.brand_id FROM orders o WHERE o.customer_id=$2 AND o.channel <> 'dine_in')`, []any{party, id}
	}
	rows, err := a.DB.Query(ctx, `SELECT br.id, br.name, br.code, br.color, br.is_main, br.status = 'active' FROM brands br WHERE `+where+` ORDER BY br.is_main DESC, br.sort, br.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BrandRef{}
	for rows.Next() {
		var b BrandRef
		if err := rows.Scan(&b.ID, &b.Name, &b.Code, &b.Color, &b.IsMain, &b.Active); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
