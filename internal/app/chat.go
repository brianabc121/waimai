package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Chat between a customer and a store (docs/archive/CHAT_DESIGN.md). The pages send
// and read through this system's API (chat_engine.go). This file is who may
// chat as whom, the rules a message is checked against before it goes out,
// and the copy of each message that the lists, the unread badges and the
// platform's "all conversations" page read.

var (
	errChatClosed  = Err(http.StatusForbidden, "CHAT_CLOSED", "this store's chat is closed")
	errChatMuted   = Err(http.StatusForbidden, "CHAT_MUTED", "you cannot send messages")
	errChatNoOrder = Err(http.StatusForbidden, "CHAT_NO_ORDER", "a store can only write to a customer who ordered in the last 7 days")
)

const (
	chatTextMax = 1000
	// chatRate is how many messages one side may send in a conversation per minute.
	chatRate = 20
	// rateLook: how many of a conversation's last messages are looked at to
	// count those one side wrote in the last minute, per message it may: the
	// other side is held to as many, and the system says a few. Not the whole
	// conversation, whose length would then be paid for with each message
	// (docs/IM_PERF_DESIGN.md LT2)
	rateLook = 5
	// chatNewStores is how many stores a customer may write to for the first time per day.
	chatNewStores = 20
	// chatReachDays is how long after an order the store may write first.
	chatReachDays = 7
	chatPreview   = 120
)

// The numbers the pages know a text by and a message whose content is one
// of this system's cards (a picture, an order, see chatCard): those the
// OpenIM server used, kept when it went.
const (
	imText   = 101
	imCustom = 110
)

func customerIM(id int64) string { return "c_" + strconv.FormatInt(id, 10) }
func branchIM(id int64) string   { return "b_" + strconv.FormatInt(id, 10) }

// deskIM is the store's account for its messages with the platform. It is
// not the store's chat account: only those who may write to the platform
// get it, not everyone who answers customers (CODEX_REVIEW_979ad91 H2).
func deskIM(id int64) string { return "s_" + strconv.FormatInt(id, 10) }

// imParty reads c_<id>, b_<id>, s_<id> or the platform's p_1. A store's
// account with the platform is kind "desk".
func imParty(userID string) (kind string, id int64) {
	if len(userID) < 3 || userID[1] != '_' {
		return "", 0
	}
	n, err := strconv.ParseInt(userID[2:], 10, 64)
	if err != nil || n <= 0 {
		return "", 0
	}
	switch userID[0] {
	case 'c':
		return "customer", n
	case 'b':
		return "store", n
	case 's':
		return "desk", n
	case 'p':
		return "platform", n
	}
	return "", 0
}

// ChatLogin is what a page needs to chat as an account.
type ChatLogin struct {
	UserID string `json:"user_id"`
	// what the pages may record (chat_media.go): voice messages; videos
	// too where there is an object store
	Voice bool `json:"voice,omitempty"`
	Video bool `json:"video,omitempty"`
	// Translate: the other side's words can be translated (chat_translate.go)
	Translate bool `json:"translate,omitempty"`
}

// chatLogin is what a page chatting as userID may do.
func (a *App) chatLogin(userID string) *ChatLogin {
	voice, video := a.ChatMediaOn()
	return &ChatLogin{UserID: userID, Voice: voice, Video: video, Translate: a.translator() != nil}
}

func (a *App) CustomerChatLogin(customerID int64) *ChatLogin {
	return a.chatLogin(customerIM(customerID))
}

// chatBrandOf is the brand of the store's conversation with a customer, the
// store's main brand when it has none of its own; 0 when they have not
// talked yet (or on an error: a hint then goes to those of every brand only).
func chatBrandOf(ctx context.Context, q Querier, branchID, customerID int64) int64 {
	var id *int64
	if err := q.QueryRow(ctx, `SELECT tb.id FROM chat_threads t `+threadBrand+` WHERE t.branch_id=$1 AND t.customer_id=$2`,
		branchID, customerID).Scan(&id); err != nil || id == nil {
		return 0
	}
	return *id
}

// ChatInBrands says whether the store's conversation with a customer is one
// that a person working on brands may open: the customer has had dealings
// with one of them (chatDealt), not only wrote to one of them last. The
// conversation is still one per customer and store, its history whole
// (docs/MULTI_BRAND_DESIGN.md §16.6); the orders in it are the person's
// brands' only (StoreChatWith). Codex review 08d6ec0 H02.
func (a *App) ChatInBrands(ctx context.Context, branchID, customerID int64, brands []int64) (bool, error) {
	var ok bool
	err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_threads t `+threadBrand+`
			WHERE t.branch_id=$1 AND t.customer_id=$2 AND `+chatDealt(3)+`)
		OR EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=$1 AND o.customer_id=$2 AND o.brand_id = ANY($3::bigint[]))`,
		branchID, customerID, brands).Scan(&ok)
	return ok, err
}

// chatDealt is the condition, on a conversation t joined with its brand tb,
// that the customer has had dealings with one of the brands in parameter n:
// the brand they wrote to last, a message to or from one of them, or an
// order of one.
func chatDealt(n int) string {
	p := fmt.Sprintf("$%d::bigint[]", n)
	return `(tb.id = ANY(` + p + `)
		OR EXISTS (SELECT 1 FROM chat_messages dm WHERE dm.thread_id=t.id AND dm.brand_id = ANY(` + p + `))
		OR EXISTS (SELECT 1 FROM orders dor WHERE dor.branch_id=t.branch_id AND dor.customer_id=t.customer_id AND dor.brand_id = ANY(` + p + `)))`
}

// StoreChatLogin is the store's desk. Every request of the page is checked
// against the person's brands (review 2e50bcc H02).
func (a *App) StoreChatLogin(branchID int64) *ChatLogin {
	return a.chatLogin(branchIM(branchID))
}

// ---- lists ----

// OrderTag is the order a conversation is about right now.
type OrderTag struct {
	// ID: a customer's lists leave it out (docs/ORDER_NO_DESIGN.md §5.2)
	ID       int64  `json:"id,omitempty"`
	PublicNo string `json:"public_no"`
	Status   string `json:"status"`
}

// ChatThread is one conversation in a list. Which fields are set depends on
// who is looking: a customer sees the store, a store the customer, the
// platform both.
type ChatThread struct {
	ID         int64  `json:"id"`
	BranchID   int64  `json:"branch_id"`
	Slug       string `json:"slug,omitempty"`
	StoreName  string `json:"store_name,omitempty"`
	CustomerID int64  `json:"customer_id,omitempty"`
	Customer   string `json:"customer,omitempty"`
	PhoneTail  string `json:"phone_tail,omitempty"`
	// Lv is the customer's level on the platform as the store sees it (0:
	// none to show, docs/USER_LEVEL_DESIGN.md §10); the customer's own side has none
	Lv         int       `json:"lv,omitempty"`
	Peer       string    `json:"peer"` // the other side's account (c_1, b_2)
	LastKind   string    `json:"last_kind"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"`
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Count      int       `json:"count"`
	// PeerReadID: the other side read up to this message (docs/READ_RECEIPT_DESIGN.md §12.1)
	PeerReadID int64 `json:"peer_read_id"`
	// LastID is the last message's number: the list's ✓ or ✓✓ (§5.1)
	LastID int64     `json:"last_id"`
	Order  *OrderTag `json:"order"`
	// BrandID is the brand the customer last wrote to (docs/MULTI_BRAND_DESIGN.md §9);
	// the store's desk shows it when the store has several brands.
	BrandID    int64  `json:"brand_id"`
	BrandName  string `json:"brand_name,omitempty"`
	BrandColor string `json:"brand_color,omitempty"`
	// Assist is the message assistant's latest inquiry here (assist_desk.go)
	Assist *ThreadAssist `json:"assist,omitempty"`
	// Promo: the last message is one of the store's offers (§8.4)
	Promo bool `json:"promo,omitempty"`
	// Presence: the customer, on the store's list and pane (presence.go)
	Presence *Presence `json:"presence,omitempty"`
	// Marked: someone at the store, or at the platform, marked it unread
	// (docs/READ_RECEIPT_DESIGN.md §6.3); the store's and the platform's lists only
	Marked *ReadMark `json:"marked,omitempty"`
	// Seen: who at the store saw the customer's last message, and whether
	// it waits for an answer (docs/READ_RECEIPT_DESIGN.md §6.1, §6.2); the
	// store's list and pane only
	Seen *DeskSeen `json:"seen,omitempty"`
	// Ops: the customer is an account of the platform, shown with its tag
	// always on the store's side (docs/OPS_API_DESIGN.md YY51)
	Ops bool `json:"ops,omitempty"`
	// Rank is what goes before the time in the order of the store's list: a
	// need the assistant gathered (urgent first), then an order under way
	Rank int `json:"rank,omitempty"`
}

// threadBrand joins a conversation's brand (the main brand when it has none).
const threadBrand = `LEFT JOIN brands tb ON tb.id = COALESCE(t.brand_id, (SELECT x.id FROM brands x WHERE x.branch_id=t.branch_id AND x.is_main))`

// openOrder is an order (o) a conversation shows as under way: not turned
// down or called off, and not with the customer yet. Only an order called off
// has closed_at; one handed over has completed_at (docs/IM_UX_DESIGN.md §6.2).
func openOrder(o string) string {
	return liveOrder(o) + ` AND ` + o + `.completed_at IS NULL AND ` + o + `.closed_at IS NULL`
}

// activeOrder is the lateral join that finds a conversation's open order.
var activeOrder = `LEFT JOIN LATERAL (SELECT o.id, o.public_no, o.acceptance_status, o.fulfillment_status FROM orders o
	WHERE o.branch_id=t.branch_id AND o.customer_id=t.customer_id AND o.channel <> 'dine_in' AND ` + openOrder("o") + `
	ORDER BY o.id DESC LIMIT 1) ao ON true`

// activeOrders is activeOrder for the list of the store in $1: its open
// orders are read once, a customer's latest each, not looked for a
// conversation at a time (docs/PERFORMANCE_DESIGN.md P18). and narrows the
// orders (o) further.
func activeOrders(and string) string {
	return `LEFT JOIN (SELECT DISTINCT ON (o.customer_id) o.customer_id, o.id, o.public_no, o.acceptance_status, o.fulfillment_status
		FROM orders o WHERE o.branch_id=$1 AND o.channel <> 'dine_in' AND ` + openOrder("o") + and + `
		ORDER BY o.customer_id, o.id DESC) ao ON ao.customer_id=t.customer_id`
}

// customerName is how a store and the platform call a customer: the nickname,
// else the name on the latest order in that store.
const customerName = `COALESCE(NULLIF(c.nickname,''), (SELECT o.customer_name FROM orders o
	WHERE o.branch_id=t.branch_id AND o.customer_id=t.customer_id ORDER BY o.id DESC LIMIT 1), '')`

func orderTag(id *int64, no, acceptance, fulfillment *string) *OrderTag {
	if id == nil {
		return nil
	}
	return &OrderTag{ID: *id, PublicNo: *no, Status: DisplayStatus(*acceptance, *fulfillment)}
}

// customerChatsWhere is which of customer $1's conversations with stores are
// on their list.
const customerChatsWhere = `t.customer_id=$1 AND b.deleted_at IS NULL AND (t.customer_hidden_at IS NULL OR t.last_at > t.customer_hidden_at)`

// onlyThese narrows a list of the inbox to some of its conversations: the
// ids in parameter n, or all of them when there are none (inbox.go).
func onlyThese(col string, n int) string {
	p := "$" + strconv.Itoa(n) + "::bigint[]"
	return ` AND (` + p + ` IS NULL OR ` + col + ` = ANY(` + p + `))`
}

// CustomerChats lists the stores a customer has talked with, or only these
// conversations of theirs.
func (a *App) CustomerChats(ctx context.Context, customerID int64, only ...int64) ([]ChatThread, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.branch_id, CASE WHEN tb.is_main IS NOT FALSE THEN b.slug ELSE tb.slug END,
			CASE WHEN tb.is_main IS NOT FALSE THEN b.name ELSE tb.name END, t.last_kind, t.last_text, t.last_sender, t.last_at,
			t.customer_unread, t.msg_count, t.store_read_id, COALESCE((SELECT max(lm.id) FROM chat_messages lm WHERE lm.thread_id = t.id), 0), ao.id, ao.public_no, ao.acceptance_status, ao.fulfillment_status, COALESCE(tb.id, 0),
			t.last_promo AND t.last_sender = 'store', t.last_sealed
		FROM chat_threads t JOIN branches b ON b.id=t.branch_id `+threadBrand+` `+activeOrder+`
		WHERE `+customerChatsWhere+onlyThese("t.id", 2)+`
		ORDER BY t.last_at DESC LIMIT 200`, customerID, only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatThread{}
	for rows.Next() {
		var t ChatThread
		var oid *int64
		var no, acc, ful *string
		var sealed []byte
		if err := rows.Scan(&t.ID, &t.BranchID, &t.Slug, &t.StoreName, &t.LastKind, &t.LastText, &t.LastSender, &t.LastAt,
			&t.Unread, &t.Count, &t.PeerReadID, &t.LastID, &oid, &no, &acc, &ful, &t.BrandID, &t.Promo, &sealed); err != nil {
			return nil, err
		}
		t.LastText = a.lastWords(ctx, "chat_threads", t.ID, t.LastText, sealed)
		t.Peer, t.Order = branchIM(t.BranchID), orderTag(oid, no, acc, ful)
		if t.Order != nil {
			t.Order.ID = 0 // a customer's list: no internal ids
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Unread is what the message button and the "消息" tab count. It comes from
// the inbox (inbox.go), the one place that decides what is red.
type Unread struct {
	Chats   int `json:"chats"`   // every conversation, the platform's answers included
	Support int `json:"support"` // the platform's answers alone
	Riders  int `json:"riders"`  // what riders wrote about orders
	// Groups: the customer groups where someone @-ed or answered them; the
	// rest of a group's messages are grey and count nowhere (docs/CUSTOMER_GROUP_DESIGN.md §8.5)
	Groups int `json:"groups"`
	// Deals: listings and job applications
	Deals int `json:"deals"`
	// DMs: group mates in private (dm.go), the platform's accounts, people on Telegram
	DMs     int `json:"dms"`
	Notices int `json:"notices"`
	Total   int `json:"total"`
}

// CustomerUnread is that number; with a scope, a store's own page's.
func (a *App) CustomerUnread(ctx context.Context, customerID int64, scope *InboxScope) (*Unread, error) {
	return a.inboxUnread(ctx, customerID, scope)
}

// ChatFilter narrows a store's or the platform's list.
type ChatFilter struct {
	Q        string
	Unread   bool
	Active   bool // has an open order
	Reported bool
	Today    bool
	BranchID int64
	// Brand narrows a store's list to the conversations last written to a
	// brand (the desk's brand filter, docs/MULTI_BRAND_DESIGN.md §9); 0 is
	// every brand. Brands are the brands the person works on: the customers
	// who had dealings with one of them (chatDealt), and their open orders of
	// those brands; nil is the whole store (codex review 08d6ec0 H02).
	Brand  int64
	Brands []int64
	// Need: a need the message assistant gathered waits; Bot: the assistant
	// is asking (docs/MESSAGE_ASSISTANT_DESIGN.md §7.1)
	Need, Bot bool
	// Waiting: seen and not answered (已读未回, docs/READ_RECEIPT_DESIGN.md §6.2)
	Waiting bool
	// Customers and OfOrders narrow a store's list to the conversations with
	// these customers, and with whose orders these are: a hint named them, or
	// they are on the screen (docs/IM_PERF_DESIGN.md LT8). The rest of the
	// filter holds all the same: one that does not come back is not on the list.
	Customers, OfOrders []int64
	Page
}

func (a *App) scanStoreThread(ctx context.Context, rows pgx.Rows) (ChatThread, error) {
	var t ChatThread
	var oid *int64
	var no, acc, ful *string
	var sealed []byte
	var mark markRow
	err := rows.Scan(&t.ID, &t.BranchID, &t.CustomerID, &t.Customer, &t.PhoneTail, &t.LastKind, &t.LastText, &t.LastSender, &t.LastAt,
		&t.Unread, &t.Count, &t.PeerReadID, &t.LastID, &oid, &no, &acc, &ful, &t.BrandID, &t.BrandName, &t.BrandColor, &sealed, &mark.at, &mark.by, &t.Lv, &t.Ops, &t.Rank)
	if t.Ops {
		t.PhoneTail = "" // ops:N, no number
	}
	t.Marked = mark.mark()
	t.LastText = a.lastWords(ctx, "chat_threads", t.ID, t.LastText, sealed)
	t.Peer, t.Order = customerIM(t.CustomerID), orderTag(oid, no, acc, ful)
	return t, err
}

const storeThreadCols = `t.id, t.branch_id, t.customer_id, ` + customerName + `, right(c.phone, 4), t.last_kind, t.last_text,
	t.last_sender, t.last_at, t.store_unread, t.msg_count, t.customer_read_id, COALESCE((SELECT max(lm.id) FROM chat_messages lm WHERE lm.thread_id = t.id), 0), ao.id, ao.public_no, ao.acceptance_status, ao.fulfillment_status,
	COALESCE(tb.id, 0), COALESCE(tb.name, ''), COALESCE(tb.color, ''), t.last_sealed,
	t.store_marked_at, (SELECT COALESCE(NULLIF(mu.display_name,''), mu.username, '') FROM users mu WHERE mu.id = t.store_marked_by),
	customer_lv(t.customer_id), c.ops_at IS NOT NULL, ao.rank`

// StoreChats lists a store's conversations: the ones with an open order
// first, then the latest.
func (a *App) StoreChats(ctx context.Context, branchID int64, f ChatFilter) ([]ChatThread, int, error) {
	where, args := `t.branch_id=$1`, []any{branchID}
	if f.Unread {
		// marked unread by someone at the store counts (docs/READ_RECEIPT_DESIGN.md §6.3)
		where += ` AND (t.store_unread > 0 OR t.store_marked_at IS NOT NULL)`
	}
	if f.Active {
		where += ` AND ao.id IS NOT NULL`
	}
	where += assistListFilter("store", f.Need, f.Bot)
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, 0, err
	}
	if f.Waiting {
		ids, err := a.deskWaiting(ctx, storeDesk, b)
		if err != nil {
			return nil, 0, err
		}
		args = append(args, ids)
		where += fmt.Sprintf(` AND t.id = ANY($%d)`, len(args))
	}
	if len(f.Customers)+len(f.OfOrders) > 0 {
		args = append(args, f.Customers, f.OfOrders)
		where += fmt.Sprintf(` AND (t.customer_id = ANY($%d::bigint[]) OR t.customer_id IN (SELECT o.customer_id FROM orders o WHERE o.id = ANY($%d::bigint[]) AND o.branch_id = $1))`,
			len(args)-1, len(args))
	}
	open := activeOrders("")
	if f.Brand != 0 {
		args = append(args, f.Brand)
		where += fmt.Sprintf(` AND tb.id = $%d`, len(args))
	}
	if f.Brands != nil {
		args = append(args, f.Brands)
		where += ` AND ` + chatDealt(len(args))
		open = activeOrders(fmt.Sprintf(` AND o.brand_id = ANY($%d::bigint[])`, len(args)))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		// a whole order number finds the conversation of that order's customer
		args = append(args, like(q), searchedOrderNo(q), phoneLook(q))
		n := len(args) - 2
		where += fmt.Sprintf(` AND (%s ILIKE $%d OR %s OR EXISTS (SELECT 1 FROM orders o
			WHERE o.branch_id=t.branch_id AND o.customer_id=t.customer_id AND (o.public_no ILIKE $%d OR o.order_no = $%d)))`,
			customerName, n, phoneHas("c.phone", fmt.Sprintf("$%d", n+2)), n, n+1)
	}
	// which conversations first, then what the list shows of each (P18)
	rows, err := a.DB.Query(ctx, `WITH ranked AS (SELECT t.id AS thread_id, t.last_at, ao.id, ao.public_no, ao.acceptance_status, ao.fulfillment_status,
				COALESCE(`+assistFirst("store")+`, 0) * 2 + (ao.id IS NOT NULL)::int AS rank
			FROM chat_threads t JOIN customers c ON c.id=t.customer_id `+threadBrand+` `+open+`
			WHERE `+where+`),
		shown AS MATERIALIZED (SELECT *, row_number() OVER (ORDER BY rank DESC, last_at DESC) AS n FROM ranked ORDER BY n LIMIT 300)
		SELECT `+storeThreadCols+` FROM shown ao JOIN chat_threads t ON t.id = ao.thread_id JOIN customers c ON c.id=t.customer_id `+threadBrand+`
		ORDER BY ao.n`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ChatThread{}
	for rows.Next() {
		t, err := a.scanStoreThread(ctx, rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	as, err := a.threadAssists(ctx, "store", ids)
	if err != nil {
		return nil, 0, err
	}
	seen, err := a.deskSeen(ctx, storeDesk, b, `t.id = ANY($1)`, ids)
	if err != nil {
		return nil, 0, err
	}
	cids := make([]int64, len(out))
	for i := range out {
		out[i].Assist, out[i].Seen = as[out[i].ID], seen[out[i].ID]
		cids[i] = out[i].CustomerID
	}
	online, err := a.customersPresence(ctx, cids, presenceViewer{})
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Presence = online[out[i].CustomerID]
	}
	unread, err := a.StoreUnread(ctx, branchID)
	return out, unread, err
}

// StoreUnread is the number on the store's "messages" entry: unread messages
// and the needs the message assistant gathered that nobody took yet (§7.1).
// What the assistant is still asking about does not count.
func (a *App) StoreUnread(ctx context.Context, branchID int64) (int, error) {
	var n int
	// a conversation someone marked unread counts one (docs/READ_RECEIPT_DESIGN.md §6.3)
	err := a.DB.QueryRow(ctx, `SELECT (SELECT COALESCE(sum(store_unread),0) + count(*) FILTER (WHERE store_marked_at IS NOT NULL AND store_unread = 0)
			FROM chat_threads WHERE branch_id=$1)
		+ (SELECT count(*) FROM assist_cases WHERE kind='store' AND branch_id=$1 AND status='pending')`, branchID).Scan(&n)
	return n, err
}

// ---- one conversation ----

// ChatOrder is an order shown beside a conversation.
type ChatOrder struct {
	// ID: the store and the platform only; a customer's page knows the
	// order by OrderNo (docs/ORDER_NO_DESIGN.md §5.2)
	ID        int64     `json:"id,omitempty"`
	OrderNo   string    `json:"order_no"`
	PublicNo  string    `json:"public_no"`
	Status    string    `json:"status"`
	Service   string    `json:"service_type"`
	Total     int64     `json:"total"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`
	Open      bool      `json:"open"`
	// DoneAt is when the order was handed over or called off: the customer's chat page keeps it
	// over the messages for 2 hours after (docs/IM_UX_DESIGN.md §6.2)
	DoneAt *time.Time `json:"done_at,omitempty"`
	// Token opens the order's page; only the customer's side gets it.
	Token string `json:"token,omitempty"`
	// StoreName is set in a support conversation, where orders come from any store.
	StoreName string `json:"store_name,omitempty"`
	// the order's brand, also set in a support conversation
	BrandID    int64  `json:"brand_id,omitempty"`
	BrandName  string `json:"brand_name,omitempty"`
	BrandColor string `json:"brand_color,omitempty"`
	nonce      []byte
}

// chatOrders are a customer's latest orders at a store; brands, when not
// nil, keeps those of these brands only (a person working on some brands).
func chatOrders(ctx context.Context, q Querier, branchID, customerID int64, limit int, brands []int64) ([]ChatOrder, error) {
	rows, err := q.Query(ctx, `SELECT id, order_no, public_no, acceptance_status, fulfillment_status, service_type, total, currency, created_at,
			`+openOrder("orders")+`, token_nonce, COALESCE(closed_at, completed_at)
		FROM orders WHERE branch_id=$1 AND customer_id=$2 AND channel <> 'dine_in' AND ($4::bigint[] IS NULL OR brand_id = ANY($4))
		ORDER BY id DESC LIMIT $3`, branchID, customerID, limit, brands)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatOrder{}
	for rows.Next() {
		var o ChatOrder
		var acc, ful string
		if err := rows.Scan(&o.ID, &o.OrderNo, &o.PublicNo, &acc, &ful, &o.Service, &o.Total, &o.Currency, &o.CreatedAt, &o.Open, &o.nonce, &o.DoneAt); err != nil {
			return nil, err
		}
		o.Status = DisplayStatus(acc, ful)
		out = append(out, o)
	}
	return out, rows.Err()
}

// CustomerChat is what the customer's chat page with one store starts from.
type CustomerChat struct {
	BranchID    int64  `json:"branch_id"`
	Slug        string `json:"slug"`
	StoreName   string `json:"store_name"`
	StoreNameEn string `json:"store_name_en"`
	Phone       string `json:"phone"`
	OpenNow     bool   `json:"open_now"`
	OpenTime    string `json:"open_time"`
	CloseTime   string `json:"close_time"`
	Address     string `json:"address"`
	Peer        string `json:"peer"`
	Enabled     bool   `json:"enabled"` // false: the platform closed this store's chat
	Muted       bool   `json:"muted"`   // the platform stopped this customer from writing
	ThreadID    int64  `json:"thread_id"`
	PeerReadID  int64  `json:"peer_read_id"`
	// LastID is the last message's number: the page asks for messages only
	// when it has not got as far (docs/IM_PERF_DESIGN.md LT7)
	LastID int64 `json:"last_id"`
	Quiet  bool  `json:"quiet"` // no reminders about this store's messages
	// ReplyIn: how soon the store usually answers, "" for nothing to say (chat_reply_time.go)
	ReplyIn string `json:"reply_in,omitempty"`
	// Unread is how many of the store's messages the customer has not read:
	// the page puts "N new messages" over them (docs/IM_UX_DESIGN.md §6.4)
	Unread int `json:"unread"`
	// BrandID is the brand whose page the chat was opened on; the customer's
	// messages carry it so the store's desk sees which brand they wrote to.
	BrandID int64 `json:"brand_id"`
	// the customer's orders here: what an order card shows, and what can be sent as one
	Orders []ChatOrder `json:"orders"`
	// Assist: whether the message assistant answers here, and its inquiry
	Assist *AssistState `json:"assist"`
	// Presence: whether someone at the store who answers its customers has
	// the back office in view, or when last (presence.go); none when the
	// store blocked the customer
	Presence *Presence `json:"presence,omitempty"`
}

func (a *App) CustomerChat(ctx context.Context, customerID int64, slug string) (*CustomerChat, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	// the chat is with the store; it shows the brand whose page it was opened on
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	b.forBrand(br)
	out := &CustomerChat{BranchID: b.ID, BrandID: br.ID, Slug: b.Slug, StoreName: b.Name, StoreNameEn: b.NameEn, Phone: b.Phone,
		OpenNow: b.takesOrders() && b.isOpen(time.Now()), OpenTime: b.OpenTime, CloseTime: b.CloseTime, Address: b.Address, Peer: branchIM(b.ID)}
	if err := a.DB.QueryRow(ctx, `SELECT chat_enabled FROM branches WHERE id=$1`, b.ID).Scan(&out.Enabled); err != nil {
		return nil, err
	}
	if out.ReplyIn, err = a.chatReplyIn(ctx, b); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT chat_muted_at IS NOT NULL FROM customers WHERE id=$1`, customerID).Scan(&out.Muted); err != nil {
		return nil, err
	}
	if out.Orders, err = chatOrders(ctx, a.DB, b.ID, customerID, chatOrdersShown, nil); err != nil {
		return nil, err
	}
	for i := range out.Orders {
		out.Orders[i].Token = a.orderToken(out.Orders[i].nonce)
		out.Orders[i].ID = 0
	}
	err = a.DB.QueryRow(ctx, `SELECT id, store_read_id, customer_quiet OR EXISTS (SELECT 1 FROM inbox_prefs p
			WHERE p.customer_id=t.customer_id AND p.kind='store' AND p.conv_id=t.id AND p.muted_until > now()), customer_unread,
			COALESCE((SELECT max(lm.id) FROM chat_messages lm WHERE lm.thread_id = t.id), 0)
		FROM chat_threads t WHERE customer_id=$1 AND branch_id=$2`, customerID, b.ID).
		Scan(&out.ThreadID, &out.PeerReadID, &out.Quiet, &out.Unread, &out.LastID)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if out.Assist, err = a.assistStateOf(ctx, "store", out.ThreadID, b.ID); err != nil {
		return nil, err
	}
	var blocked bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_blocks WHERE branch_id=$1 AND customer_id=$2)`, b.ID, customerID).Scan(&blocked); err != nil {
		return nil, err
	}
	if !blocked {
		if out.Presence, err = a.seatPresence(ctx, StoreSeat(b.ID, DeskChat)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// StoreChat is what the store's chat pane with one customer starts from.
type StoreChat struct {
	ChatThread
	Phone   string      `json:"phone_masked"`
	Orders  []ChatOrder `json:"orders"`
	Total   int         `json:"order_count"`
	Blocked bool        `json:"blocked"` // this store takes no messages from the customer
}

// StoreChatWith opens the conversation with a customer. There may be no
// messages yet: the store can write first to someone who ordered recently.
// brands, when not nil, are the brands the person works on: the orders, their
// count and the open order are those brands' only (codex review 08d6ec0 H02).
func (a *App) StoreChatWith(ctx context.Context, branchID, customerID int64, brands []int64) (*StoreChat, error) {
	out := &StoreChat{}
	var phone string
	err := a.DB.QueryRow(ctx, `SELECT c.phone, COALESCE(NULLIF(c.nickname,''), (SELECT o.customer_name FROM orders o
			WHERE o.branch_id=$1 AND o.customer_id=c.id ORDER BY o.id DESC LIMIT 1), ''),
			(SELECT count(*) FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND o.channel <> 'dine_in'
				AND ($3::bigint[] IS NULL OR o.brand_id = ANY($3))),
			EXISTS (SELECT 1 FROM chat_blocks k WHERE k.branch_id=$1 AND k.customer_id=c.id), customer_lv(c.id), c.ops_at IS NOT NULL
		FROM customers c WHERE c.id=$2`, branchID, customerID, brands).Scan(&phone, &out.Customer, &out.Total, &out.Blocked, &out.Lv, &out.Ops)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out.BranchID, out.CustomerID, out.Peer = branchID, customerID, customerIM(customerID)
	out.Phone, out.PhoneTail = "•••• "+last4(phone), last4(phone)
	if out.Ops {
		out.Phone, out.PhoneTail = "", "" // ops:N, no number
	}
	var lastSealed []byte
	var mark markRow
	err = a.DB.QueryRow(ctx, `SELECT t.id, t.last_kind, t.last_text, t.last_sender, t.last_at, t.store_unread, t.msg_count, t.customer_read_id,
			COALESCE((SELECT max(lm.id) FROM chat_messages lm WHERE lm.thread_id = t.id), 0), COALESCE(tb.id, 0), COALESCE(tb.name, ''), COALESCE(tb.color, ''), t.last_sealed,
			t.store_marked_at, (SELECT COALESCE(NULLIF(mu.display_name,''), mu.username, '') FROM users mu WHERE mu.id = t.store_marked_by)
		FROM chat_threads t `+threadBrand+` WHERE t.branch_id=$1 AND t.customer_id=$2`, branchID, customerID).
		Scan(&out.ID, &out.LastKind, &out.LastText, &out.LastSender, &out.LastAt, &out.Unread, &out.Count, &out.PeerReadID,
			&out.LastID, &out.BrandID, &out.BrandName, &out.BrandColor, &lastSealed, &mark.at, &mark.by)
	out.Marked = mark.mark()
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	out.LastText = a.lastWords(ctx, "chat_threads", out.ID, out.LastText, lastSealed)
	if out.ID == 0 && out.Total == 0 {
		return nil, ErrNotFound // neither talked nor ordered here: not this store's customer
	}
	if out.Orders, err = chatOrders(ctx, a.DB, branchID, customerID, chatOrdersShown, brands); err != nil {
		return nil, err
	}
	for _, o := range out.Orders {
		if o.Open {
			out.Order = &OrderTag{ID: o.ID, PublicNo: o.PublicNo, Status: o.Status}
			break
		}
	}
	if out.Presence, err = a.customerPresence(ctx, customerID, presenceViewer{}); err != nil {
		return nil, err
	}
	if out.ID != 0 {
		b, err := a.BranchByID(ctx, branchID)
		if err != nil {
			return nil, err
		}
		seen, err := a.deskSeen(ctx, storeDesk, b, `t.id = $1`, out.ID)
		if err != nil {
			return nil, err
		}
		out.Seen = seen[out.ID]
	}
	return out, nil
}

// ReadChat moves one side's reading of a conversation ("customer" or
// "store") forward to the message to (0: the last one, "mark read"); by is
// who read at the store (docs/READ_RECEIPT_DESIGN.md §4, §12). Someone at
// the store reading takes the store's "mark unread" away (§6.3). The other
// side's pages then show "read", and the reader's own other pages and
// devices take the number off (§9).
func (a *App) ReadChat(ctx context.Context, side string, branchID, customerID, to, by int64) (ReadResult, error) {
	s := storeCustomerSide
	if side == "store" {
		s = storeStoreSide
	}
	var out ReadResult
	var threadID int64
	var unmarked bool
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, branchID, customerID).Scan(&threadID)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if out, err = readTo(ctx, tx, storeConv, s, threadID, to, by); err != nil {
			return err
		}
		if side == "store" {
			tag, err := tx.Exec(ctx, `UPDATE chat_threads SET store_marked_at=NULL, store_marked_by=NULL WHERE id=$1 AND store_marked_at IS NOT NULL`, threadID)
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
		me, peer := customerIM(customerID), branchIM(branchID)
		if side == "store" {
			me, peer = peer, me
		}
		a.tellRead(ctx, me, peer, out.ReadID, fmt.Sprintf("chat-%d", threadID))
	}
	if out.moved || unmarked {
		return out, notify(ctx, a.DB, storeChatEvent(branchID, customerID))
	}
	return out, nil
}

// ReadMark is who marked a conversation unread, and when.
type ReadMark struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

// markRow scans a conversation's mark.
type markRow struct {
	at *time.Time
	by *string
}

func (r markRow) mark() *ReadMark {
	if r.at == nil {
		return nil
	}
	m := &ReadMark{At: *r.at}
	if r.by != nil {
		m.By = *r.by
	}
	return m
}

// MarkStoreChat is "mark unread" (or takes it away) on a conversation of
// the store's: the whole store sees it, the customer nothing (§6.3).
func (a *App) MarkStoreChat(ctx context.Context, branchID, customerID, by int64, unread bool) error {
	q := `UPDATE chat_threads SET store_marked_at=NULL, store_marked_by=NULL WHERE branch_id=$1 AND customer_id=$2 AND $3::bigint = $3`
	if unread {
		q = `UPDATE chat_threads SET store_marked_at=now(), store_marked_by=NULLIF($3::bigint, 0) WHERE branch_id=$1 AND customer_id=$2`
	}
	tag, err := a.DB.Exec(ctx, q, branchID, customerID, by)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return notify(ctx, a.DB, storeChatEvent(branchID, customerID))
}

// ReadAllStoreChats is "mark all read" on the store's list (§6.3): every
// conversation of the brands the person works on (nil: all) read to its
// last message, and the marks gone. It says how many were read.
func (a *App) ReadAllStoreChats(ctx context.Context, branchID, by int64, brands []int64) (int, error) {
	q, args := `SELECT t.customer_id FROM chat_threads t `+threadBrand+` WHERE t.branch_id=$1 AND (t.store_unread > 0 OR t.store_marked_at IS NOT NULL)`, []any{branchID}
	if brands != nil {
		args = append(args, brands)
		q += ` AND ` + chatDealt(len(args))
	}
	rows, err := a.DB.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return 0, err
	}
	for _, cid := range ids {
		if _, err := a.ReadChat(ctx, "store", branchID, cid, 0, by); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// tellRead tells the other side's pages how far me read, and me's own other
// pages and devices, which take the conversation's number off and close its
// reminder (tag; §9).
func (a *App) tellRead(ctx context.Context, me, peer string, readID int64, tag string) {
	a.tellChatHint(ctx, peer, ChatHint{To: peer, Peer: me, Read: readID})
	a.tellChatHint(ctx, me, ChatHint{To: me, Peer: peer, Read: readID, Self: true, Tag: tag})
}

// ---- checking and keeping a message ----

// ChatIn is a message on its way: from a page (ChatSend) or from this
// system itself (sendText).
type ChatIn struct {
	SendID      string `json:"sendID"`
	RecvID      string `json:"recvID"`
	ContentType int    `json:"contentType"`
	SessionType int    `json:"sessionType"`
	Content     string `json:"content"`
	Ex          string `json:"ex"`
	ServerMsgID string `json:"serverMsgID"`
	ClientMsgID string `json:"clientMsgID"`
	SendTime    int64  `json:"sendTime"`
}

// chatMsg is a message once it is understood.
type chatMsg struct {
	sender     string // customer or store
	customerID int64
	branchID   int64
	staffID    int64
	kind       string
	body       string // the text; a picture's token
	orderID    int64
	auto       bool  // the store's own answer while closed, sent by this system
	brandID    int64 // the brand a customer wrote to, from the brand's page; 0: not said
	// claimsBot: the ex says the message assistant wrote it (assist.go); bot
	// is set once the signature is checked, with the inquiry it belongs to
	claimsBot bool
	bot       bool
	botCase   int64
	// botLate: signed by the assistant, come back after the signature's time
	botLate bool
	// act is what a customer's button under an assistant's message meant:
	// confirm, amend or staff ("talk to staff")
	act string
	// claimsSend: the ex says this system sent it for a sending of cards
	// (card_sends.go); send is set once the signature is checked
	claimsSend bool
	send       *cardSendEx
	// promo: one of the store's offers (§8.1), worked out before it is kept
	promo bool
	// replyTo: the message this one quotes, by the id the pages know it by
	// (docs/IM_UX_DESIGN.md §6.7); kept when it is in this conversation
	replyTo string
}

// read works out who is writing to whom and what. Only a customer and a store
// can talk, one to one, in the kinds of message this system knows.
func (h *ChatIn) read() (*chatMsg, error) {
	fromKind, fromID := imParty(h.SendID)
	toKind, toID := imParty(h.RecvID)
	m := &chatMsg{sender: fromKind}
	switch {
	case h.SessionType != 1:
		return nil, ErrValidation("only one-to-one chat is supported")
	case fromKind == "customer" && toKind == "store":
		m.customerID, m.branchID = fromID, toID
	case fromKind == "store" && toKind == "customer":
		m.customerID, m.branchID = toID, fromID
	default:
		return nil, ErrValidation("a chat is between a customer and a store")
	}
	var err error
	if m.kind, m.body, m.orderID, err = h.content(); err != nil {
		return nil, err
	}
	var ex struct {
		UID   int64  `json:"uid"`
		Auto  bool   `json:"auto"`
		Brand int64  `json:"brand"`
		Bot   bool   `json:"bot"`
		Act   string `json:"ast"`
		Send  int64  `json:"send"`
		Re    string `json:"re"`
	}
	_ = json.Unmarshal([]byte(h.Ex), &ex)
	m.claimsBot = ex.Bot
	m.claimsSend = ex.Send != 0
	m.replyTo = ex.Re
	if m.sender == "store" {
		m.staffID, m.auto = ex.UID, ex.Auto && ex.UID == 0 && m.kind == "text"
	} else {
		if ex.Brand > 0 {
			m.brandID = ex.Brand
		}
		m.act = assistAct(ex.Act)
	}
	return m, nil
}

// readChat is read, with the assistant's signature checked.
func (a *App) readChat(h *ChatIn) (*chatMsg, error) {
	m, err := h.read()
	if err != nil {
		return nil, err
	}
	if m.claimsBot {
		m.bot, m.botCase = a.assistBotEx(h.Ex, h.SendID, h.RecvID, m.body)
		m.bot = m.bot && m.sender == "store" && m.kind == "text"
		m.botLate = !m.bot && m.sender == "store" && m.kind == "text" && a.assistBotLate(h.Ex, h.SendID, h.RecvID, m.body)
	}
	if m.claimsSend && m.sender == "store" && (m.kind == "cards" || m.kind == "text") {
		if e, _ := a.cardSendOfEx(h.Ex, h.SendID, h.RecvID, m.kind, m.body); e != nil {
			m.send, m.staffID, m.promo = e, e.UID, e.Promo
		}
	}
	return m, nil
}

// content reads what a message carries: a text, a picture's token or an order.
func (h *ChatIn) content() (kind, body string, orderID int64, err error) {
	switch h.ContentType {
	case imText:
		var c struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal([]byte(h.Content), &c); err != nil {
			return "", "", 0, ErrValidation("unreadable message")
		}
		body = strings.TrimSpace(c.Content)
		if body == "" {
			return "", "", 0, ErrValidation("the message is empty")
		}
		if utf8.RuneCountInString(body) > chatTextMax {
			return "", "", 0, ErrValidation(fmt.Sprintf("a message can have %d characters at most", chatTextMax))
		}
		return "text", body, 0, nil
	case imCustom:
		// {"data": "<chatCard as JSON>"}: a picture uploaded here before, or an order
		var c struct {
			Data string `json:"data"`
		}
		var card chatCard
		if json.Unmarshal([]byte(h.Content), &c) != nil || json.Unmarshal([]byte(c.Data), &card) != nil {
			return "", "", 0, ErrValidation("unreadable message")
		}
		switch {
		case card.T == "image" && card.Token != "":
			return "image", card.Token, 0, nil
		case card.T == "order" && card.Order > 0:
			return "order", "", card.Order, nil
		case card.T == "cards":
			refs, err := readCards(card.C)
			if err != nil {
				return "", "", 0, err
			}
			return "cards", cardsBody(refs), 0, nil
		case card.T == "sticker" && card.ID > 0:
			return "sticker", strconv.FormatInt(card.ID, 10), 0, nil
		case card.T == "quick" && chatQuick[card.Code] != "":
			return "quick", card.Code, 0, nil
		case (card.T == "voice" || card.T == "video") && card.Token != "":
			// recorded here before (chat_media.go)
			return card.T, card.Token, 0, nil
		}
	}
	return "", "", 0, ErrValidation("this kind of message is not supported")
}

// chatCheck answers "may this message go out?". An error is the reason it
// may not.
func (a *App) chatCheck(ctx context.Context, h ChatIn) error {
	if h.support() {
		return a.supportCheck(ctx, h)
	}
	m, err := a.readChat(&h)
	if err != nil {
		return err
	}
	if m.claimsBot && !m.bot {
		// only this system's assistant writes as the assistant
		return Err(http.StatusForbidden, "FORBIDDEN", "not the assistant")
	}
	if m.claimsSend && m.send == nil {
		// only this system sends for a sending of cards
		return Err(http.StatusForbidden, "FORBIDDEN", "not this system's sending")
	}
	var enabled, deleted, muted, exists, blocked bool
	err = a.DB.QueryRow(ctx, `SELECT b.chat_enabled, b.deleted_at IS NOT NULL, c.chat_muted_at IS NOT NULL,
			EXISTS (SELECT 1 FROM chat_threads t WHERE t.branch_id=b.id AND t.customer_id=c.id),
			EXISTS (SELECT 1 FROM chat_blocks k WHERE k.branch_id=b.id AND k.customer_id=c.id)
		FROM branches b, customers c WHERE b.id=$1 AND c.id=$2`, m.branchID, m.customerID).Scan(&enabled, &deleted, &muted, &exists, &blocked)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !enabled || deleted {
		return errChatClosed
	}
	if m.bot {
		return nil // the assistant answers in a conversation the customer started
	}
	if m.sender == "customer" {
		if muted {
			return errChatMuted
		}
		if m.brandID != 0 {
			var ok bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE id=$1 AND branch_id=$2)`, m.brandID, m.branchID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("no such brand in this store")
			}
		}
		if blocked {
			return errChatBlocked
		}
		if !exists {
			var n int
			if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_threads WHERE customer_id=$1 AND created_at > now() - interval '1 day'`,
				m.customerID).Scan(&n); err != nil {
				return err
			}
			if n >= chatNewStores {
				return Err(http.StatusTooManyRequests, "CHAT_TOO_MANY", "too many new conversations today")
			}
		}
	} else if !m.auto && m.send == nil {
		// the browser says which member of staff is writing; it must be one of this store's desk
		var ok bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id=r.user_id
			WHERE r.branch_id=$1 AND r.user_id=$2 AND u.active AND r.role IN ('owner','manager','cashier'))`, m.branchID, m.staffID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return Err(http.StatusForbidden, "FORBIDDEN", "only the store's desk can answer")
		}
		if !exists {
			// a store writes first only to someone who ordered from it lately
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE branch_id=$1 AND customer_id=$2
				AND created_at > now() - make_interval(days => $3))`, m.branchID, m.customerID, chatReachDays).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return errChatNoOrder
			}
		}
	}
	// a picture must be one this side uploaded for this conversation, an
	// order one this customer placed with this store
	var ok bool
	switch m.kind {
	case "voice", "video":
		if err := a.chatMediaSent(ctx, h, m.kind, m.body); err != nil {
			return err
		}
		ok = true
	case "image":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_images WHERE token=$1 AND branch_id=$2 AND customer_id=$3 AND sender=$4)`,
			m.body, m.branchID, m.customerID, m.sender).Scan(&ok)
	case "order":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id=$1 AND branch_id=$2 AND customer_id=$3)`,
			m.orderID, m.branchID, m.customerID).Scan(&ok)
	case "cards":
		// of this store, on sale or running, the customer's own (cards.go)
		refs := cardsOfBody(m.body)
		if err := a.checkCards(ctx, a.DB, cardScope{Sender: m.sender, BranchID: m.branchID, CustomerID: m.customerID}, refs); err != nil {
			return err
		}
		if m.sender == "store" && m.send == nil {
			// outside the window, an offer keeps to the limits (card_sends.go);
			// a sending checked them itself
			if _, err := a.promoAllowed(ctx, m.branchID, m.customerID, refs); err != nil {
				return err
			}
		}
		ok = true
	case "quick":
		// the customer's one-tap sentences (§6.5)
		if m.sender != "customer" {
			return ErrValidation("quick sentences are the customer's")
		}
		ok = true
	case "sticker":
		// one that can be sent now, by this side: a store sends GIFs with
		// the store membership (stickers.go)
		if err := a.checkStickerSend(ctx, m.sender, m.branchID, m.body); err != nil {
			return err
		}
		ok = true
	default:
		ok = true
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrValidation("the picture or the order does not belong to this conversation")
	}
	var recent int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT m.sender, m.sent_at FROM chat_messages m
			WHERE `+inThread("m.thread_id", `(SELECT t.id FROM chat_threads t WHERE t.branch_id=$1 AND t.customer_id=$2)`)+`
			ORDER BY m.thread_id DESC, m.id DESC LIMIT $4) m
		WHERE m.sender=$3 AND m.sent_at > now() - interval '1 minute'`,
		m.branchID, m.customerID, m.sender, chatRate*rateLook).Scan(&recent); err != nil {
		return err
	}
	if recent >= chatRate {
		return Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many messages, wait a moment")
	}
	return nil
}

func preview(kind, body string) string {
	if kind != "text" && kind != "system" {
		return ""
	}
	body = strings.Join(strings.Fields(body), " ")
	if r := []rune(body); len(r) > chatPreview {
		return string(r[:chatPreview]) + "…"
	}
	return body
}

// chatKeep keeps a message that passed chatCheck. One that comes twice is
// stored once. read is how far the sender read by writing it (0: they did
// not, or it was kept before): the other side's page shows it.
func (a *App) chatKeep(ctx context.Context, h ChatIn) (read int64, err error) {
	typingSent(h.SendID, h.RecvID)
	if h.support() {
		return a.supportKeep(ctx, h)
	}
	m, err := a.readChat(&h)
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
	lastKind, lastText := m.kind, preview(m.kind, m.body)
	if m.kind == "quick" {
		lastText = m.body // the lists say it in the reader's language
	}
	if m.kind == "cards" {
		// kept with the prices they had now; the lists show their names (cards.go)
		m.body, lastKind, lastText = a.cardsStored(ctx, m.body)
	}
	if m.kind == "sticker" {
		// the lists show "[表情] 谢谢" (stickers.go)
		lastKind, lastText = a.stickerStored(ctx, m.body)
	}
	// a card message a member of staff sent: one of the store's offers when
	// the customer has not written within the window (card_sends.go)
	window := 0
	if m.sender == "store" && m.send == nil && m.kind == "cards" && promoCards(cardsOfBody(m.body)) {
		set, err := readCardSendSettings(ctx, a.DB)
		if err != nil {
			return 0, err
		}
		window = set.WindowHours
	}
	var fresh bool // false: a callback that was repeated
	var gate assistGate
	// an account of the platform (ops_store_chat.go): none of the store's
	// assistant, memory, closed answer, reminders; the key hears instead
	var opsAcc bool
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT ops_at IS NOT NULL FROM customers WHERE id=$1`, m.customerID).Scan(&opsAcc); err != nil {
			return err
		}
		// the brand: what the customer's page said, or the brand of the order
		// sent as a card; else the conversation's own
		brand := m.brandID
		if brand == 0 && m.orderID != 0 && m.sender == "customer" {
			if err := tx.QueryRow(ctx, `SELECT COALESCE(brand_id, 0) FROM orders WHERE id=$1`, m.orderID).Scan(&brand); err != nil {
				return err
			}
		}
		var threadID int64
		err := tx.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id, last_at, brand_id)
			VALUES ($1,$2,$3, COALESCE(NULLIF($4::bigint, 0), (SELECT id FROM brands WHERE branch_id=$2 AND is_main)))
			ON CONFLICT (customer_id, branch_id) DO UPDATE SET customer_id=EXCLUDED.customer_id RETURNING id`,
			m.customerID, m.branchID, at, brand).Scan(&threadID)
		if err != nil {
			return err
		}
		if window > 0 {
			var in bool
			if err := tx.QueryRow(ctx, `SELECT COALESCE(customer_said_at > $2::timestamptz - make_interval(hours => $3), false)
				FROM chat_threads WHERE id=$1`, threadID, at, window).Scan(&in); err != nil {
				return err
			}
			m.promo = !in
		}
		var staff *int64
		if m.sender == "store" && m.staffID != 0 {
			staff = &m.staffID
		}
		var order *int64
		if m.orderID != 0 {
			order = &m.orderID
		}
		msgID, err := nextID(ctx, tx, "chat_messages")
		if err != nil {
			return err
		}
		body, sealed, err := a.keptWords(ctx, "chat_messages", msgID, m.kind, m.body)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO chat_messages (id, thread_id, sender, staff_user_id, kind, body, order_id, im_msg_id, sent_at, brand_id,
				client_msg_id, assist_act, promo, ex, reply_to, sealed, has_link)
			VALUES ($15, $1,$2,$3,$4,$5,$6,$7,$8, COALESCE(NULLIF($9::bigint, 0), (SELECT brand_id FROM chat_threads WHERE id=$1)), $10, $11, $12, $13,
				(SELECT x.id FROM chat_messages x WHERE x.thread_id=$1 AND $14 <> '' AND (x.client_msg_id=$14 OR x.im_msg_id=$14)
					ORDER BY (x.im_msg_id = $14) DESC, x.id LIMIT 1), $16, $17)
			ON CONFLICT (im_msg_id) DO NOTHING RETURNING id`, threadID, m.sender, staff, m.kind, body, order, h.ServerMsgID, at, brand,
			h.ClientMsgID, m.act, m.promo, keptEx(h.Ex), m.replyTo, msgID, sealed, sealsWords(m.kind) && hasLink(m.body)).Scan(&msgID)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if brand != 0 {
			// the conversation is now with the brand the customer last wrote to
			if _, err := tx.Exec(ctx, `UPDATE chat_threads SET brand_id=$2 WHERE id=$1`, threadID, brand); err != nil {
				return err
			}
		}
		fresh = true
		if m.kind == "sticker" {
			// the sender's "frequently used" and the day's count
			side := StickerSide{Kind: m.sender, CustomerID: m.customerID}
			if m.sender == "store" {
				side = StickerSide{Kind: "store", BranchID: m.branchID}
			}
			if err := noteStickerSent(ctx, tx, side, m.body, at); err != nil {
				return err
			}
		}
		switch {
		case m.send != nil && m.kind == "cards":
			// a sending's message: its customer's line and offer name it now
			if _, err := tx.Exec(ctx, `UPDATE card_send_targets SET client_msg_id=$3 WHERE send_id=$1 AND customer_id=$2 AND client_msg_id IS NULL`,
				m.send.Send, m.customerID, h.ClientMsgID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE card_promos SET im_msg_id=$3 WHERE id = (SELECT id FROM card_promos
				WHERE send_id=$1 AND customer_id=$2 AND im_msg_id IS NULL LIMIT 1)`, m.send.Send, m.customerID, h.ServerMsgID); err != nil {
				return err
			}
		case m.promo && m.send == nil:
			// an offer a member of staff sent: the limits count it
			if _, err := tx.Exec(ctx, `INSERT INTO card_promos (customer_id, branch_id, im_msg_id, at) VALUES ($1,$2,$3,$4)
				ON CONFLICT (im_msg_id) DO NOTHING`, m.customerID, m.branchID, h.ServerMsgID, at); err != nil {
				return err
			}
		}
		// the message assistant may take the customer's message (assist.go)
		if !opsAcc {
			if gate, err = a.assistStoreMessage(ctx, tx, m, threadID, msgID, at); err != nil {
				return err
			}
		} else if m.sender == "store" && !m.auto && m.send == nil {
			if err := opsStoreHeard(ctx, tx, threadID, m.customerID, msgID, m.kind); err != nil {
				return err
			}
		}
		// The sender has, by writing, read what came before, and this
		// message (docs/READ_RECEIPT_DESIGN.md §12.1): someone at the store
		// who answers also takes the store's "mark unread" away (§6.3). The
		// other side has one more to read.
		unread := `store_unread = store_unread + 1, customer_unread = 0, customer_read_id = $8`
		if gate.Quiet {
			// the assistant is on it: the desk is told once the need is clear (§7.2)
			unread = `customer_unread = 0, customer_read_id = $8`
			// never unread for the store: taken back, it takes nothing off (review 5b80f72 B19-7)
			if _, err := tx.Exec(ctx, `UPDATE chat_messages SET quiet=true WHERE id=$1`, msgID); err != nil {
				return err
			}
		}
		reads := true
		if m.sender == "store" {
			unread = `customer_unread = customer_unread + 1, store_unread = 0, store_read_id = $8,
				store_marked_at = NULL, store_marked_by = NULL`
			if m.auto || m.send != nil {
				// the store's answer while closed, or a card sent to many: nobody
				// at the store read the customer's words (review 5b80f72 B19-1)
				unread, reads = `customer_unread = customer_unread + 1`, false
			}
		}
		if reads {
			side, by := storeCustomerSide, int64(0)
			if m.sender == "store" {
				side, by = storeStoreSide, m.staffID
			}
			if read, err = readBySending(ctx, tx, storeConv, side, threadID, msgID, by); err != nil {
				return err
			}
		}
		if m.sender == "customer" {
			// the window of the store's answers starts again (§8.1)
			unread += `, customer_said_at = GREATEST(COALESCE(customer_said_at, $5), $5)`
		}
		var storeUnread, customerUnread int
		keptText, lastSealed, err := a.keptLast(ctx, "chat_threads", threadID, lastKind, lastText)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE chat_threads SET last_kind=$2, last_text=$3, last_sender=$4, last_at=$5, last_promo=$6,
			last_sealed=$7, msg_count = msg_count + 1, `+unread+` WHERE id=$1 AND $8::bigint > 0 RETURNING store_unread, customer_unread`,
			threadID, lastKind, keptText, m.sender, at, m.promo, lastSealed, msgID).Scan(&storeUnread, &customerUnread); err != nil {
			return err
		}
		// the other side's first unread message: remind them in a while if it
		// is still unread then (chat_alerts.go). The store's offers are never
		// pushed nor texted (§8.4): the first unread message that is not one is.
		first := (m.sender == "customer" && storeUnread == 1 && !gate.Quiet) || (m.sender == "store" && customerUnread == 1)
		if m.sender == "store" && customerUnread > 1 && !m.promo && !m.auto {
			// the store's answer while closed was not told: the first word of
			// someone at the store after it is (review 5b80f72 B19-2)
			if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM chat_messages WHERE thread_id=$1 AND sender='store' AND NOT promo
				AND NOT (kind = 'text' AND COALESCE(ex->>'auto', '') = 'true' AND COALESCE(ex->>'uid', '0') IN ('0', ''))
				AND id <> $2 AND id > (SELECT customer_read_id FROM chat_threads WHERE id=$1))`,
				threadID, msgID).Scan(&first); err != nil {
				return err
			}
		}
		if first && !m.auto && !m.promo && !(opsAcc && m.sender == "store") {
			if err := chatAlerts(ctx, tx, threadID, m.sender); err != nil {
				return err
			}
		}
		return notify(ctx, tx, storeChatEvent(m.branchID, m.customerID))
	})
	if err == nil && fresh && m.sender == "customer" && !gate.Took && !opsAcc {
		a.chatAutoReply(ctx, m.branchID, m.customerID)
	}
	return read, err
}

// ---- the platform ----

// AdminChatRow is one conversation on the platform's "all conversations" page.
type AdminChatRow struct {
	ChatThread
	Phone       string `json:"phone"`
	Merchant    string `json:"merchant"`
	Muted       bool   `json:"muted"`
	ChatEnabled bool   `json:"chat_enabled"`
	Reports     int    `json:"reports"` // complaints the platform has not dealt with
	Blocked     bool   `json:"blocked"` // the store takes no messages from this customer
}

type AdminChatList struct {
	Chats    []AdminChatRow `json:"chats"`
	Total    int            `json:"total"`
	Today    int            `json:"today"`
	Reported int            `json:"reported"`
}

const adminChatCols = `t.id, t.branch_id, b.slug, b.name, m.name, t.customer_id, ` + customerName + `, c.phone, t.last_kind, t.last_text,
	t.last_sender, t.last_at, t.msg_count, ao.id, ao.public_no, ao.acceptance_status, ao.fulfillment_status,
	c.chat_muted_at IS NOT NULL, b.chat_enabled,
	(SELECT count(*) FROM chat_reports r WHERE r.thread_id=t.id AND r.resolved_at IS NULL),
	EXISTS (SELECT 1 FROM chat_blocks k WHERE k.branch_id=t.branch_id AND k.customer_id=t.customer_id),
	COALESCE(tb.id, 0), COALESCE(tb.name, ''), COALESCE(tb.color, ''), t.last_sealed`

// adminChatWho is what the platform's list is searched in; adminChatFrom
// adds the open order.
const adminChatWho = ` FROM chat_threads t JOIN customers c ON c.id=t.customer_id JOIN branches b ON b.id=t.branch_id
	JOIN merchants m ON m.id=b.merchant_id ` + threadBrand

var adminChatFrom = adminChatWho + ` ` + activeOrder

func (a *App) scanAdminChat(ctx context.Context, row interface{ Scan(...any) error }) (AdminChatRow, error) {
	var r AdminChatRow
	var oid *int64
	var no, acc, ful *string
	var sealed []byte
	err := row.Scan(&r.ID, &r.BranchID, &r.Slug, &r.StoreName, &r.Merchant, &r.CustomerID, &r.Customer, &r.Phone, &r.LastKind, &r.LastText,
		&r.LastSender, &r.LastAt, &r.Count, &oid, &no, &acc, &ful, &r.Muted, &r.ChatEnabled, &r.Reports, &r.Blocked,
		&r.BrandID, &r.BrandName, &r.BrandColor, &sealed)
	r.LastText = a.lastWords(ctx, "chat_threads", r.ID, r.LastText, sealed)
	r.PhoneTail, r.Order = last4(r.Phone), orderTag(oid, no, acc, ful)
	return r, err
}

// AdminChats lists every conversation on the platform, latest first. q looks
// in store and brand names, customers' names and phones, and order numbers:
// the messages are sealed, so not in them (docs/SECURITY_DESIGN.md Q6).
func (a *App) AdminChats(ctx context.Context, f ChatFilter) (*AdminChatList, error) {
	where, args := `true`, []any{}
	if f.BranchID != 0 {
		args = append(args, f.BranchID)
		where += fmt.Sprintf(` AND t.branch_id=$%d`, len(args))
	}
	if f.Today {
		where += ` AND t.last_at > now() - interval '1 day'`
	}
	if f.Reported {
		where += ` AND EXISTS (SELECT 1 FROM chat_reports r WHERE r.thread_id=t.id AND r.resolved_at IS NULL)`
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		args = append(args, like(q), searchedOrderNo(q), phoneLook(q))
		n := len(args) - 2
		where += fmt.Sprintf(` AND (b.name ILIKE $%d OR tb.name ILIKE $%d OR %s OR %s ILIKE $%d
			OR EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=t.branch_id AND o.customer_id=t.customer_id
				AND (o.public_no ILIKE $%d OR o.order_no = $%d)))`,
			n, n, phoneHas("c.phone", fmt.Sprintf("$%d", n+2)), customerName, n, n, n+1)
	}
	out := &AdminChatList{Chats: []AdminChatRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*)`+adminChatWho+` WHERE `+where, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_threads WHERE last_at > now() - interval '1 day'),
		(SELECT count(DISTINCT thread_id) FROM chat_reports WHERE resolved_at IS NULL)`).Scan(&out.Today, &out.Reported); err != nil {
		return nil, err
	}
	limit, offset := f.limitOffset()
	args = append(args, limit, offset)
	rows, err := a.DB.Query(ctx, `SELECT `+adminChatCols+adminChatFrom+` WHERE `+where+
		fmt.Sprintf(` ORDER BY t.last_at DESC, t.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := a.scanAdminChat(ctx, rows)
		if err != nil {
			return nil, err
		}
		out.Chats = append(out.Chats, r)
	}
	return out, rows.Err()
}

// ChatLine is one message of this system's copy.
type ChatLine struct {
	ID     int64  `json:"id"`
	Sender string `json:"sender"`
	Staff  string `json:"staff,omitempty"`
	Kind   string `json:"kind"`
	Body   string `json:"body"` // the text; the address of a picture
	// OrderNo, PublicNo: an order card's order, by its number (订单编号,
	// the 订单查询 page opens it) and the store's own (Hippo-5)
	OrderNo  string    `json:"order_no"`
	PublicNo string    `json:"public_no"`
	SentAt   time.Time `json:"sent_at"`
	// Brand is the brand a customer's message was written to.
	Brand string `json:"brand,omitempty"`
	// Bot: the message assistant wrote it; Case is the inquiry it belongs to
	Bot  bool  `json:"bot,omitempty"`
	Case int64 `json:"case,omitempty"`
	// Cards are a card message's (cards.go); Msg is its client id, by which
	// the page looks up what they are and what the customer did.
	Cards []CardRef `json:"cards,omitempty"`
	Msg   string    `json:"msg,omitempty"`
	// Recalled: its sender took it back; the platform still reads it (docs/IM_UX_DESIGN.md §6.9)
	Recalled bool `json:"recalled,omitempty"`
	// Read: when the other side read it, and at a store who
	// (docs/READ_RECEIPT_DESIGN.md §10); none while unread
	Read *LineRead `json:"read,omitempty"`
}

// LineRead is when a message was read, and by whom at a store or the platform.
type LineRead struct {
	At time.Time `json:"at"`
	By string    `json:"by,omitempty"`
}

// lineReads fills in when each message was read, from the reading of the
// side that is not its sender's (side names that side for a sender).
func lineReads(ctx context.Context, q Querier, kind string, id int64, lines []ChatLine, side func(sender string) string) error {
	reads := map[string][]imRead{}
	for i := range lines {
		s := side(lines[i].Sender)
		if s == "" {
			continue
		}
		rs, ok := reads[s]
		if !ok {
			var err error
			if rs, err = readsOf(ctx, q, kind, id, s); err != nil {
				return err
			}
			reads[s] = rs
		}
		if r := readOf(rs, lines[i].ID); r != nil {
			lines[i].Read = &LineRead{At: r.at, By: r.by}
		}
	}
	return nil
}

// cardLine fills a card message's cards from what is kept of it.
func (l *ChatLine) cardLine() {
	if l.Kind == "cards" {
		l.Cards, l.Body = cardsOfBody(l.Body), ""
	} else {
		l.Msg = ""
	}
}

type AdminChat struct {
	AdminChatRow
	StartedAt time.Time    `json:"started_at"`
	Messages  []ChatLine   `json:"messages"`
	Orders    []ChatOrder  `json:"orders"`
	Reports   []ChatReport `json:"report_list"`
	// the message assistant's inquiries here, with what was handed on
	Cases []AssistCaseView `json:"cases"`
}

// adminChatPage is how many messages the platform's page loads at a time.
const adminChatPage = 200

// AdminChat opens one conversation for the platform, read-only, and writes
// down who looked. before pages back through older messages.
func (a *App) AdminChat(ctx context.Context, actor AdminActor, id, before int64) (*AdminChat, error) {
	row, err := a.scanAdminChat(ctx, a.DB.QueryRow(ctx, `SELECT `+adminChatCols+adminChatFrom+` WHERE t.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &AdminChat{AdminChatRow: row, Messages: []ChatLine{}}
	if err := a.DB.QueryRow(ctx, `SELECT created_at FROM chat_threads WHERE id=$1`, id).Scan(&out.StartedAt); err != nil {
		return nil, err
	}
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.sender, COALESCE(NULLIF(u.display_name,''), u.username, ''), m.kind, m.body,
			COALESCE(o.order_no, ''), COALESCE(o.public_no, ''), m.sent_at, CASE WHEN m.sender = 'customer' THEN COALESCE(mb.name, '') ELSE '' END,
			m.bot, COALESCE(m.assist_case_id, 0), COALESCE(m.client_msg_id, ''), m.recalled_at IS NOT NULL, m.sealed
		FROM chat_messages m LEFT JOIN users u ON u.id=m.staff_user_id LEFT JOIN orders o ON o.id=m.order_id
			LEFT JOIN brands mb ON mb.id=m.brand_id
		WHERE m.thread_id=$1 AND m.id < $2 ORDER BY m.id DESC LIMIT $3`, id, before, adminChatPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l ChatLine
		var sealed []byte
		if err := rows.Scan(&l.ID, &l.Sender, &l.Staff, &l.Kind, &l.Body, &l.OrderNo, &l.PublicNo, &l.SentAt, &l.Brand, &l.Bot, &l.Case, &l.Msg, &l.Recalled, &sealed); err != nil {
			return nil, err
		}
		l.Body = a.words(ctx, "chat_messages", l.ID, l.Body, sealed)
		switch l.Kind {
		case "image":
			l.Body = chatImagePath + l.Body
		case "voice", "video":
			l.Body = chatMediaPath + l.Body
		}
		l.cardLine()
		out.Messages = append(out.Messages, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out.Messages)-1; i < j; i, j = i+1, j-1 { // oldest first
		out.Messages[i], out.Messages[j] = out.Messages[j], out.Messages[i]
	}
	// whether each side read the other's, when, and who at the store; the
	// customer's privacy does not hide it from the platform (§10, §11)
	if err := lineReads(ctx, a.DB, "store", id, out.Messages, func(sender string) string {
		switch sender {
		case "customer":
			return "store"
		case "store":
			return "customer"
		}
		return ""
	}); err != nil {
		return nil, err
	}
	if out.Orders, err = chatOrders(ctx, a.DB, row.BranchID, row.CustomerID, 5, nil); err != nil {
		return nil, err
	}
	if out.Reports, err = chatReports(ctx, a.DB, id); err != nil {
		return nil, err
	}
	if out.Cases, err = a.assistViews(ctx, `c.kind='store' AND c.thread_id=$1 ORDER BY c.id DESC LIMIT 20`, id); err != nil {
		return nil, err
	}
	if before == 1<<62 { // opening it, not paging further back
		if err := adminAudit(ctx, a.DB, actor, "chat.view", "chat", id, map[string]any{"branch_id": row.BranchID, "customer_id": row.CustomerID}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AdminMuteCustomer stops a customer from writing in any chat, or lets them again.
func (a *App) AdminMuteCustomer(ctx context.Context, actor AdminActor, customerID int64, muted bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customers SET chat_muted_at = CASE WHEN $2 THEN COALESCE(chat_muted_at, now()) END WHERE id=$1`, customerID, muted)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// their open chat puts the box away, or back, at once (docs/IM_PERF_DESIGN.md LT6)
		if err := notify(ctx, tx, Event{CustomerID: customerID, Conv: "notices"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, map[bool]string{true: "chat.mute", false: "chat.unmute"}[muted], "customer", customerID, nil)
	})
}

// AdminSetStoreChat closes or reopens a store's chat.
func (a *App) AdminSetStoreChat(ctx context.Context, actor AdminActor, branchID int64, enabled bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET chat_enabled=$2 WHERE id=$1`, branchID, enabled)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, map[bool]string{true: "chat.store_on", false: "chat.store_off"}[enabled], "branch", branchID, nil)
	})
}
