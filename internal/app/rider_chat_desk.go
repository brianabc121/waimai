package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The conversations between customers and riders as the store and the
// platform see them (docs/RIDER_CHAT_DESIGN.md §7): lists and the
// conversation itself, read only. The store's page rings no bell and counts
// nothing unread; reading leaves no trace on either side's "read" marks.

// RiderChatRow is one order's conversation in a list.
type RiderChatRow struct {
	OrderID    int64     `json:"order_id"`
	PublicNo   string    `json:"public_no"`
	BranchID   int64     `json:"branch_id"`
	Branch     string    `json:"branch"`
	Store      string    `json:"store"` // the brand the order was placed with
	Customer   string    `json:"customer"`
	Rider      string    `json:"rider"`
	RiderID    int64     `json:"rider_id"`
	LastKind   string    `json:"last_kind"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"`
	LastAt     time.Time `json:"last_at"`
	Count      int       `json:"count"`
	// State: delivering, open (delivered, still open for a while) or closed.
	State    string     `json:"state"`
	ClosesAt *time.Time `json:"closes_at"`
	// Missed counts the calls nobody answered; Reports the complaints not dealt with yet.
	Missed  int `json:"missed"`
	Reports int `json:"reports"`
}

// RiderChatFilter narrows a list of conversations.
type RiderChatFilter struct {
	BranchID int64
	Brands   []int64 // nil: all of the store's brands
	Q        string
	State    string // "", "active" (delivering or still open), "closed"
	Missed   bool
	Reported bool
	RiderID  int64
	// Counts: also how many of the store's (of Brands) are in each state
	Counts bool
	Page
}

// RiderChatList is a page of conversations.
type RiderChatList struct {
	Chats []RiderChatRow `json:"chats"`
	Total int            `json:"total"`
	// Riders are the riders of the store's conversations, for the filter.
	Riders []RiderChatPeerRef `json:"riders,omitempty"`
	// Reported counts the conversations with a complaint not dealt with yet.
	Reported int `json:"reported"`
	// Counts are of all the store's conversations, whatever the filter
	// (RiderChatFilter.Counts).
	Counts *RiderChatCounts `json:"counts,omitempty"`
}

// RiderChatCounts is how many conversations are going on (or still open),
// are closed, and had a call nobody answered.
type RiderChatCounts struct {
	Active int `json:"active"`
	Closed int `json:"closed"`
	Missed int `json:"missed"`
}

// RiderChatPeerRef names a rider in a filter.
type RiderChatPeerRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// riderChatListed and riderChatOpen are, of a thread t of an order o at a
// store b, whether the desk lists it and whether it is going on or still
// open ($1: the window): an order given to a rider who has not taken it out
// has no conversation yet, and one taken back to the store is closed until
// it leaves again (docs/RIDER_VERIFY_DESIGN.md §4). The list, its two tabs
// and their numbers all go by these.
const (
	riderChatListed = `(t.msg_count > 0 OR NOT ` + threadAtCounter + `)`
	riderChatOpen   = `(NOT ` + threadAtCounter + ` AND (t.ended_at IS NULL OR t.ended_at > now() - make_interval(secs => $1::float8)))`
)

func (a *App) riderChatList(ctx context.Context, f RiderChatFilter) (*RiderChatList, error) {
	window := a.riderChatWindow()
	args := []any{window.Seconds()}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := `$1::float8 > 0 AND ` + riderChatListed // the window is always an argument
	if f.BranchID != 0 {
		where += ` AND t.branch_id=` + arg(f.BranchID)
	}
	if f.Brands != nil {
		where += ` AND o.brand_id = ANY(` + arg(f.Brands) + `::bigint[])`
	}
	switch f.State {
	case "active":
		where += ` AND ` + riderChatOpen
	case "closed":
		where += ` AND NOT ` + riderChatOpen
	}
	if f.RiderID != 0 {
		p := arg(f.RiderID)
		where += ` AND (t.rider_id=` + p + ` OR EXISTS (SELECT 1 FROM rider_thread_riders r WHERE r.order_id=t.order_id AND r.rider_id=` + p + `))`
	}
	if f.Missed {
		where += ` AND EXISTS (SELECT 1 FROM rider_messages m WHERE m.order_id=t.order_id AND m.kind='call' AND m.body IN ('missed','busy','cancelled'))`
	}
	if f.Reported {
		where += ` AND EXISTS (SELECT 1 FROM rider_reports r WHERE r.order_id=t.order_id AND r.resolved_at IS NULL)`
	}
	if q := like(f.Q); q != "" {
		p, no := arg(q), arg(searchedOrderNo(f.Q))
		// people and orders (the store's number or the order number): the
		// words are kept sealed (chat_seal.go)
		where += ` AND (o.public_no ILIKE ` + p + ` OR o.order_no = ` + no + ` OR o.customer_name ILIKE ` + p + ` OR u.display_name ILIKE ` + p + ` OR u.username ILIKE ` + p + `)`
	}
	from := ` FROM rider_threads t JOIN orders o ON o.id=t.order_id JOIN branches b ON b.id=t.branch_id JOIN users u ON u.id=t.rider_id WHERE ` + where
	out := &RiderChatList{Chats: []RiderChatRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE EXISTS (SELECT 1 FROM rider_reports r
			WHERE r.order_id=t.order_id AND r.resolved_at IS NULL))`+from, args...).Scan(&out.Total, &out.Reported); err != nil {
		return nil, err
	}
	limit, offset := f.limitOffset()
	rows, err := a.DB.Query(ctx, `SELECT t.order_id, o.public_no, t.branch_id, b.name, COALESCE(NULLIF(o.brand_name, ''), b.name), o.customer_name,
			COALESCE(NULLIF(u.display_name, ''), u.username), t.rider_id, t.last_kind, t.last_text, t.last_sealed, t.last_sender, t.last_at, t.msg_count, t.ended_at,
			(SELECT count(*) FROM rider_messages m WHERE m.order_id=t.order_id AND m.kind='call' AND m.body IN ('missed','busy','cancelled')),
			(SELECT count(*) FROM rider_reports r WHERE r.order_id=t.order_id AND r.resolved_at IS NULL), `+threadAtCounter+from+`
		ORDER BY `+riderChatOpen+` DESC, t.last_at DESC
		LIMIT `+fmt.Sprint(limit)+` OFFSET `+fmt.Sprint(offset), args...)
	if err != nil {
		return nil, err
	}
	out.Chats, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RiderChatRow, error) {
		var c RiderChatRow
		var ended *time.Time
		var sealed []byte
		var atCounter bool
		err := r.Scan(&c.OrderID, &c.PublicNo, &c.BranchID, &c.Branch, &c.Store, &c.Customer, &c.Rider, &c.RiderID, &c.LastKind, &c.LastText,
			&sealed, &c.LastSender, &c.LastAt, &c.Count, &ended, &c.Missed, &c.Reports, &atCounter)
		c.LastText = a.lastWords(ctx, "rider_threads", c.OrderID, c.LastText, sealed)
		switch {
		case atCounter:
			c.State = "closed"
		case ended == nil:
			c.State = "delivering"
		case time.Now().Before(ended.Add(window)):
			at := ended.Add(window)
			c.State, c.ClosesAt = "open", &at
		default:
			c.State = "closed"
		}
		return c, err
	})
	return out, err
}

// StoreRiderChats is the list on the store's "rider conversations" page.
func (a *App) StoreRiderChats(ctx context.Context, f RiderChatFilter) (*RiderChatList, error) {
	if f.BranchID == 0 {
		return nil, ErrNotFound
	}
	out, err := a.riderChatList(ctx, f)
	if err != nil {
		return nil, err
	}
	if f.Counts {
		n := RiderChatCounts{}
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+riderChatOpen+`), count(*) FILTER (WHERE NOT `+riderChatOpen+`),
				count(*) FILTER (WHERE EXISTS (SELECT 1 FROM rider_messages m WHERE m.order_id=t.order_id AND m.kind='call' AND m.body IN ('missed','busy','cancelled')))
			FROM rider_threads t JOIN orders o ON o.id=t.order_id JOIN branches b ON b.id=t.branch_id
			WHERE `+riderChatListed+` AND t.branch_id=$2 AND ($3::bigint[] IS NULL OR o.brand_id = ANY($3))`, a.riderChatWindow().Seconds(), f.BranchID, f.Brands).
			Scan(&n.Active, &n.Closed, &n.Missed); err != nil {
			return nil, err
		}
		out.Counts = &n
	}
	// the riders to pick from are those of the orders listed: of a person's
	// own brands only (review 1184f67 B10-2)
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT u.id, COALESCE(NULLIF(u.display_name, ''), u.username)
		FROM (SELECT t.rider_id FROM rider_threads t JOIN orders o ON o.id=t.order_id WHERE t.branch_id=$1 AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2))
			UNION SELECT r.rider_id FROM rider_thread_riders r JOIN rider_threads t ON t.order_id=r.order_id JOIN orders o ON o.id=t.order_id
				WHERE t.branch_id=$1 AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2))) x
		JOIN users u ON u.id=x.rider_id ORDER BY 2`, f.BranchID, f.Brands)
	if err != nil {
		return nil, err
	}
	out.Riders, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RiderChatPeerRef, error) {
		var p RiderChatPeerRef
		return p, r.Scan(&p.ID, &p.Name)
	})
	return out, err
}

// AdminRiderChats is the platform's list, over all stores.
func (a *App) AdminRiderChats(ctx context.Context, f RiderChatFilter) (*RiderChatList, error) {
	f.Brands = nil
	return a.riderChatList(ctx, f)
}

// RiderChatReportRow is a complaint about a conversation.
type RiderChatReportRow struct {
	ID         int64      `json:"id"`
	ReportedBy string     `json:"reported_by"` // customer or rider
	Reason     string     `json:"reason"`
	Detail     string     `json:"detail"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

// AdminRiderChatView is a conversation on the platform's page, with what
// was reported about it.
type AdminRiderChatView struct {
	*RiderChatView
	BranchID int64                `json:"branch_id"`
	Reports  []RiderChatReportRow `json:"reports"`
	// ChatOff: the rider may not use the chat at all any more.
	ChatOff bool `json:"chat_off"`
}

// AdminRiderChat opens a conversation for the platform. Each opening is
// written to the audit log; asking again for newer messages is not. Since
// brings what was recalled or reacted to since the page last read, as for
// the store's page (review 58fcf7d L40).
func (a *App) AdminRiderChat(ctx context.Context, actor AdminActor, orderID, after int64, since time.Time) (*AdminRiderChatView, error) {
	t, err := riderThreadFor(ctx, a.DB, RiderChatViewer{Admin: true}, orderID, false)
	if err != nil {
		return nil, err
	}
	if after == 0 {
		if err := adminAudit(ctx, a.DB, actor, "rider_chat.view", "order", orderID, map[string]any{"public_no": t.PublicNo}); err != nil {
			return nil, err
		}
	}
	v, err := a.RiderChatSince(ctx, RiderChatViewer{Admin: true}, orderID, after, since)
	if err != nil {
		return nil, err
	}
	out := &AdminRiderChatView{RiderChatView: v, BranchID: t.BranchID, Reports: []RiderChatReportRow{}}
	// under each message when the other side read it (docs/READ_RECEIPT_DESIGN.md §10)
	reads := map[string][]imRead{}
	for _, side := range []string{"customer", "rider"} {
		if reads[side], err = readsOf(ctx, a.DB, "rider", orderID, side); err != nil {
			return nil, err
		}
	}
	for i := range out.Messages {
		m := &out.Messages[i]
		reader := map[string]string{"customer": "rider", "rider": "customer"}[m.Sender]
		if r := readOf(reads[reader], m.ID); reader != "" && r != nil {
			m.Read = &LineRead{At: r.at}
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT rider_chat_off_at IS NOT NULL FROM users WHERE id=$1`, t.RiderID).Scan(&out.ChatOff); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, reported_by, reason, detail, created_at, resolved_at FROM rider_reports WHERE order_id=$1 ORDER BY id DESC`, orderID)
	if err != nil {
		return nil, err
	}
	out.Reports, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RiderChatReportRow, error) {
		var x RiderChatReportRow
		return x, r.Scan(&x.ID, &x.ReportedBy, &x.Reason, &x.Detail, &x.CreatedAt, &x.ResolvedAt)
	})
	return out, err
}

// AdminResolveRiderReports marks what was reported about a conversation as dealt with.
func (a *App) AdminResolveRiderReports(ctx context.Context, actor AdminActor, orderID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE rider_reports SET resolved_at=now() WHERE order_id=$1 AND resolved_at IS NULL`, orderID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return adminAudit(ctx, tx, actor, "rider_chat.resolve", "order", orderID, map[string]any{"reports": tag.RowsAffected()})
	})
}

// AdminRiderChatOff stops a rider from writing to and calling customers on
// any order, or lets them again (docs/RIDER_CHAT_DESIGN.md §7.2). Their
// conversations stay readable.
func (a *App) AdminRiderChatOff(ctx context.Context, actor AdminActor, orderID int64, off bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var rider int64
		if err := tx.QueryRow(ctx, `SELECT rider_id FROM rider_threads WHERE order_id=$1`, orderID).Scan(&rider); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET rider_chat_off_at = CASE WHEN $2 THEN COALESCE(rider_chat_off_at, now()) END WHERE id=$1`, rider, off); err != nil {
			return err
		}
		action := "rider_chat.on"
		if off {
			action = "rider_chat.off"
		}
		return adminAudit(ctx, tx, actor, action, "user", rider, map[string]any{"order_id": orderID})
	})
}

// riderChatOff says whether the platform stopped this rider from using the chat.
func riderChatOff(ctx context.Context, q Querier, riderID int64) (bool, error) {
	var off bool
	err := q.QueryRow(ctx, `SELECT rider_chat_off_at IS NOT NULL FROM users WHERE id=$1`, riderID).Scan(&off)
	return off, err
}
