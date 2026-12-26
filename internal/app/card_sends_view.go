package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the pages of sending cards show (docs/CARD_MESSAGE_DESIGN.md §7.1,
// §7.2, §8.5): whom a member of staff can tick, the store's sendings and
// how they did, and the platform's watch over all stores.

// CardRecipient is a customer in the "send to…" list.
type CardRecipient struct {
	CustomerID int64      `json:"customer_id"`
	Name       string     `json:"name"`
	PhoneTail  string     `json:"phone_tail"`
	LastAt     *time.Time `json:"last_at,omitempty"` // the conversation's last message
	SaidAt     *time.Time `json:"said_at,omitempty"` // the customer's last message
	InWindow   bool       `json:"in_window"`
	// Would is what ticking them does with these cards: "" an answer,
	// "promo" one of the store's offers, else why they would be left out.
	Would string `json:"would"`
}

// cardRecipientMax is how many customers the list shows.
const cardRecipientMax = 50

// CardRecipients is the list of the "send to…" picker: the latest
// conversations, or the customers q finds by name, the end of the phone
// number, the member number or an order number.
func (a *App) CardRecipients(ctx context.Context, branchID int64, q string, promoKind bool) ([]CardRecipient, error) {
	q = strings.TrimSpace(q)
	var rows pgx.Rows
	var err error
	if q == "" {
		rows, err = a.DB.Query(ctx, `SELECT customer_id FROM chat_threads WHERE branch_id=$1 ORDER BY last_at DESC LIMIT $2`, branchID, cardRecipientMax)
	} else {
		digits := strings.Trim(q, "0123456789") == ""
		no := 0
		if digits && len(q) <= 9 {
			no, _ = strconv.Atoi(q)
		}
		rows, err = a.DB.Query(ctx, `SELECT id FROM (
				SELECT c.id, max(t.last_at) AS at FROM customers c LEFT JOIN chat_threads t ON t.customer_id=c.id AND t.branch_id=$1
				WHERE (t.id IS NOT NULL OR EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id))
				  AND (($6 <> '' AND (c.phone LIKE '%' || split_part($6, '|', 1) OR split_part($6, '|', 2) <> '' AND c.phone LIKE '%' || split_part($6, '|', 2)))
				    OR (NOT $3 AND (c.nickname ILIKE '%' || $2 || '%'
				      OR EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND o.customer_name ILIKE '%' || $2 || '%')))
				    OR EXISTS (SELECT 1 FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND upper(o.public_no) = upper($2))
				    OR ($4 > 0 AND EXISTS (SELECT 1 FROM store_members sm WHERE sm.brand_id IN `+storeMemberBrands("$1")+`
				      AND sm.member_no=$4 AND sm.phone <> '' AND sm.phone = c.phone)))
				GROUP BY c.id) x
			ORDER BY at DESC NULLS LAST, id DESC LIMIT $5`, branchID, q, digits, no, cardRecipientMax, phoneLook(q))
	}
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	set, err := readCardSendSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rs, err := reachOf(ctx, a.DB, set, branchID, 0, ids)
	if err != nil {
		return nil, err
	}
	last := map[int64]time.Time{}
	lr, err := a.DB.Query(ctx, `SELECT customer_id, last_at FROM chat_threads WHERE branch_id=$1 AND customer_id = ANY($2)`, branchID, ids)
	if err != nil {
		return nil, err
	}
	for lr.Next() {
		var id int64
		var at time.Time
		if err := lr.Scan(&id, &at); err != nil {
			lr.Close()
			return nil, err
		}
		last[id] = at
	}
	lr.Close()
	out := []CardRecipient{}
	for _, id := range ids {
		r := rs[id]
		if r == nil {
			continue
		}
		c := CardRecipient{CustomerID: id, Name: r.Name, PhoneTail: r.PhoneTail, SaidAt: r.SaidAt, InWindow: r.InWindow}
		if at, ok := last[id]; ok {
			c.LastAt = &at
		}
		promo, skip := r.decide(set, "pick", promoKind)
		switch {
		case skip != "":
			c.Would = skip
		case promo:
			c.Would = "promo"
		}
		out = append(out, c)
	}
	return out, lr.Err()
}

// ---- the store's sendings ----

// CardSendRow is one sending on the "sent" page, with how it did (§7.2 ⑧, §12).
type CardSendRow struct {
	ID         int64          `json:"id"`
	BranchID   int64          `json:"branch_id,omitempty"`
	Store      string         `json:"store,omitempty"`
	Mode       string         `json:"mode"`
	Cards      []CardRef      `json:"cards"`
	Preview    string         `json:"preview"`
	Note       string         `json:"note"`
	By         string         `json:"by"`
	Brand      string         `json:"brand,omitempty"`
	Filters    CardFilters    `json:"filters"`
	Status     string         `json:"status"`
	PausedBy   string         `json:"paused_by,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
	Matched    int            `json:"matched"`
	Sent       int            `json:"sent"`
	Pending    int            `json:"pending"`
	Skipped    map[string]int `json:"skipped"`
	Opened     int            `json:"opened"`
	Claimed    int            `json:"claimed"`
	// Orders: customers who ordered at the store within 24 hours of opening
	// the card (their first order), and those orders' totals as they stand
	Orders     int    `json:"orders"`
	OrderTotal int64  `json:"order_total"`
	Currency   string `json:"currency"`
	OptedOut   int    `json:"opted_out"`
	Reported   int    `json:"reported"`
}

// CardSendState is the store's sending on the page's top: paused, today's number.
type CardSendState struct {
	Pause *CardPause `json:"pause,omitempty"`
	Quota *CardQuota `json:"quota"`
	Rules *CardRules `json:"rules"`
}

type CardSendList struct {
	Sends []CardSendRow `json:"sends"`
	State CardSendState `json:"state"`
}

const cardSendCols = `s.id, s.branch_id, b.name, s.mode, s.cards::text, s.note, COALESCE(NULLIF(u.display_name, ''), u.username, ''),
	COALESCE(br.name, ''), s.filters::text, s.status, s.paused_by, s.created_at, s.finished_at, s.matched, s.skipped::text, b.currency`

const cardSendFrom = ` FROM card_sends s JOIN branches b ON b.id = s.branch_id LEFT JOIN users u ON u.id = s.by_user_id
	LEFT JOIN brands br ON br.id = s.brand_id`

func (a *App) scanCardSends(ctx context.Context, where string, args ...any) ([]CardSendRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+cardSendCols+cardSendFrom+` WHERE `+where+` ORDER BY s.id DESC LIMIT 50`, args...)
	if err != nil {
		return nil, err
	}
	out := []CardSendRow{}
	idx := map[int64]int{}
	for rows.Next() {
		var r CardSendRow
		var cards, filters, skipped string
		if err := rows.Scan(&r.ID, &r.BranchID, &r.Store, &r.Mode, &cards, &r.Note, &r.By, &r.Brand, &filters, &r.Status, &r.PausedBy,
			&r.CreatedAt, &r.FinishedAt, &r.Matched, &skipped, &r.Currency); err != nil {
			rows.Close()
			return nil, err
		}
		r.Cards = cardsOfBody(cards)
		_ = json.Unmarshal([]byte(filters), &r.Filters)
		var at map[string]int
		_ = json.Unmarshal([]byte(skipped), &at)
		r.Skipped = map[string]int{}
		if at[skipNoAccount] > 0 {
			r.Skipped[skipNoAccount] = at[skipNoAccount]
		}
		idx[r.ID] = len(out)
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]int64, 0, len(out))
	for _, r := range out {
		ids = append(ids, r.ID)
	}
	// how each did: who got it, opened it, claimed from it, ordered after,
	// said no more or reported the store within 7 days
	st, err := a.DB.Query(ctx, `SELECT t.send_id,
			count(*) FILTER (WHERE t.status = 'sent'), count(*) FILTER (WHERE t.status = 'pending'),
			count(ev.open_at), count(*) FILTER (WHERE ev.claimed), count(od.id), COALESCE(sum(od.total), 0),
			count(*) FILTER (WHERE t.status = 'sent' AND EXISTS (SELECT 1 FROM card_optouts x WHERE x.customer_id = t.customer_id
				AND x.branch_id = s.branch_id AND x.at >= s.created_at AND x.at < s.created_at + interval '7 days')),
			count(*) FILTER (WHERE t.status = 'sent' AND EXISTS (SELECT 1 FROM chat_reports r JOIN chat_threads ct ON ct.id = r.thread_id
				WHERE ct.branch_id = s.branch_id AND ct.customer_id = t.customer_id AND r.reported_by = 'customer'
				  AND r.created_at >= s.created_at AND r.created_at < s.created_at + interval '7 days'))
		FROM card_send_targets t JOIN card_sends s ON s.id = t.send_id
		LEFT JOIN LATERAL (SELECT min(e.at) FILTER (WHERE e.event = 'open') AS open_at, bool_or(e.event = 'claim') AS claimed
			FROM card_events e WHERE e.chat = 'chat' AND e.client_msg_id = t.client_msg_id AND e.customer_id = t.customer_id) ev ON t.client_msg_id IS NOT NULL
		LEFT JOIN LATERAL (SELECT o.id, o.total FROM orders o WHERE o.branch_id = s.branch_id AND o.customer_id = t.customer_id
			AND o.created_at >= ev.open_at AND o.created_at < ev.open_at + interval '24 hours'
			AND o.acceptance_status NOT IN ('rejected','cancelled') ORDER BY o.created_at LIMIT 1) od ON ev.open_at IS NOT NULL
		WHERE t.send_id = ANY($1) GROUP BY t.send_id`, ids)
	if err != nil {
		return nil, err
	}
	for st.Next() {
		var id int64
		var r CardSendRow
		if err := st.Scan(&id, &r.Sent, &r.Pending, &r.Opened, &r.Claimed, &r.Orders, &r.OrderTotal, &r.OptedOut, &r.Reported); err != nil {
			st.Close()
			return nil, err
		}
		o := &out[idx[id]]
		o.Sent, o.Pending, o.Opened, o.Claimed, o.Orders, o.OrderTotal, o.OptedOut, o.Reported =
			r.Sent, r.Pending, r.Opened, r.Claimed, r.Orders, r.OrderTotal, r.OptedOut, r.Reported
	}
	st.Close()
	if err := st.Err(); err != nil {
		return nil, err
	}
	sk, err := a.DB.Query(ctx, `SELECT send_id, reason, count(*) FROM card_send_targets WHERE send_id = ANY($1) AND status IN ('skipped','failed')
		GROUP BY send_id, reason`, ids)
	if err != nil {
		return nil, err
	}
	defer sk.Close()
	for sk.Next() {
		var id int64
		var why string
		var n int
		if err := sk.Scan(&id, &why, &n); err != nil {
			return nil, err
		}
		out[idx[id]].Skipped[why] += n
	}
	if err := sk.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Preview = a.sendPreview(ctx, out[i].Cards)
	}
	return out, nil
}

// sendPreview names what was sent the way the store wrote it: an offer by its
// own name rather than its rule.
func (a *App) sendPreview(ctx context.Context, refs []CardRef) string {
	vs, err := a.CardViews(ctx, CardViewer{Kind: "platform"}, refs, "zh")
	if err != nil {
		return ""
	}
	for i := range vs {
		if vs[i].K == "promo" && vs[i].Name != "" {
			vs[i].Text = ""
		}
	}
	return cardsPreviewOf(vs)
}

// CardSends is the store's "sent" page.
func (a *App) CardSends(ctx context.Context, branchID int64) (*CardSendList, error) {
	sends, err := a.scanCardSends(ctx, `s.branch_id = $1`, branchID)
	if err != nil {
		return nil, err
	}
	out := &CardSendList{Sends: sends}
	set, err := readCardSendSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if out.State.Pause, err = cardPauseOf(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.State.Quota, err = cardQuota(ctx, a.DB, set, branchID); err != nil {
		return nil, err
	}
	out.State.Rules = set.rules()
	return out, nil
}

// CardSendTarget is one customer of a sending.
type CardSendTarget struct {
	CustomerID int64      `json:"customer_id"`
	Name       string     `json:"name"`
	PhoneTail  string     `json:"phone_tail"`
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	Promo      bool       `json:"promo,omitempty"`
	SentAt     *time.Time `json:"sent_at,omitempty"`
	Opened     bool       `json:"opened"`
	Claimed    bool       `json:"claimed"`
}

type CardSendDetail struct {
	Send    CardSendRow      `json:"send"`
	Targets []CardSendTarget `json:"targets"`
}

// CardSendOf is one sending with its customers; branchID 0 is the platform's look.
func (a *App) CardSendOf(ctx context.Context, branchID, id int64) (*CardSendDetail, error) {
	sends, err := a.scanCardSends(ctx, `s.id = $1 AND ($2::bigint = 0 OR s.branch_id = $2)`, id, branchID)
	if err != nil {
		return nil, err
	}
	if len(sends) == 0 {
		return nil, ErrNotFound
	}
	out := &CardSendDetail{Send: sends[0], Targets: []CardSendTarget{}}
	rows, err := a.DB.Query(ctx, `SELECT t.customer_id, `+cardCustomerName+`, right(c.phone, 4), t.status, t.reason, t.promo, t.sent_at,
			EXISTS (SELECT 1 FROM card_events e WHERE e.chat='chat' AND e.client_msg_id = t.client_msg_id AND e.customer_id = t.customer_id AND e.event='open'),
			EXISTS (SELECT 1 FROM card_events e WHERE e.chat='chat' AND e.client_msg_id = t.client_msg_id AND e.customer_id = t.customer_id AND e.event='claim')
		FROM card_send_targets t JOIN customers c ON c.id = t.customer_id
		WHERE t.send_id = $2 ORDER BY t.status DESC, t.sent_at DESC NULLS LAST, t.customer_id LIMIT 1000`, sends[0].BranchID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t CardSendTarget
		if err := rows.Scan(&t.CustomerID, &t.Name, &t.PhoneTail, &t.Status, &t.Reason, &t.Promo, &t.SentAt, &t.Opened, &t.Claimed); err != nil {
			return nil, err
		}
		out.Targets = append(out.Targets, t)
	}
	return out, rows.Err()
}

// ---- the platform (§8.5) ----

// AdminCardStore is a store on the platform's "marketing sends" page: what
// it sent in 7 days, how many said no or reported it, whether it is paused.
type AdminCardStore struct {
	BranchID    int64      `json:"branch_id"`
	Store       string     `json:"store"`
	Merchant    string     `json:"merchant"`
	Sends       int        `json:"sends"`
	Reached     int        `json:"reached"`
	OptedOut    int        `json:"opted_out"`
	Reported    int        `json:"reported"`
	PausedUntil *time.Time `json:"paused_until,omitempty"`
	PauseBy     string     `json:"pause_by,omitempty"`
	PauseNote   string     `json:"pause_note,omitempty"`
	Day         *int       `json:"day,omitempty"` // the store's own number a day, when the platform set one
}

type AdminCardSends struct {
	Settings *CardSendSettings `json:"settings"`
	Stores   []AdminCardStore  `json:"stores"`
	Sends    []CardSendRow     `json:"sends"`
}

func (a *App) AdminCardSends(ctx context.Context, branchID int64) (*AdminCardSends, error) {
	set, err := readCardSendSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &AdminCardSends{Settings: set, Stores: []AdminCardStore{}}
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, m.name,
			(SELECT count(*) FROM card_sends s WHERE s.branch_id = b.id AND s.created_at > now() - interval '7 days'),
			(SELECT count(DISTINCT p.customer_id) FROM card_promos p WHERE p.branch_id = b.id AND p.at > now() - interval '7 days'),
			(SELECT count(*) FROM card_optouts x WHERE x.branch_id = b.id AND x.at > now() - interval '7 days'
				AND EXISTS (SELECT 1 FROM card_promos p WHERE p.branch_id = b.id AND p.customer_id = x.customer_id AND p.at > now() - interval '7 days')),
			(SELECT count(DISTINCT t.customer_id) FROM chat_reports r JOIN chat_threads t ON t.id = r.thread_id
				WHERE t.branch_id = b.id AND r.reported_by = 'customer' AND r.created_at > now() - interval '7 days'
				  AND EXISTS (SELECT 1 FROM card_promos p WHERE p.branch_id = b.id AND p.customer_id = t.customer_id AND p.at > now() - interval '7 days')),
			CASE WHEN b.card_send_paused_until > now() THEN b.card_send_paused_until END, b.card_send_pause_by, b.card_send_pause_note,
			b.card_send_day
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.deleted_at IS NULL AND ($1::bigint = 0 OR b.id = $1)
		  AND ($1::bigint <> 0 OR b.card_send_paused_until > now() OR b.card_send_day IS NOT NULL
		    OR EXISTS (SELECT 1 FROM card_promos p WHERE p.branch_id = b.id AND p.at > now() - interval '30 days')
		    OR EXISTS (SELECT 1 FROM card_sends s WHERE s.branch_id = b.id AND s.created_at > now() - interval '30 days'))
		ORDER BY 5 DESC, b.id LIMIT 500`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s AdminCardStore
		if err := rows.Scan(&s.BranchID, &s.Store, &s.Merchant, &s.Sends, &s.Reached, &s.OptedOut, &s.Reported, &s.PausedUntil,
			&s.PauseBy, &s.PauseNote, &s.Day); err != nil {
			rows.Close()
			return nil, err
		}
		if s.PausedUntil == nil {
			s.PauseBy, s.PauseNote = "", ""
		}
		out.Stores = append(out.Stores, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Sends, err = a.scanCardSends(ctx, `($1::bigint = 0 OR s.branch_id = $1)`, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

// AdminPauseCardSend pauses a store's sending to conditions for days, or,
// with days 0, lifts a pause (the brake's too).
func (a *App) AdminPauseCardSend(ctx context.Context, actor AdminActor, branchID int64, days int, note string) error {
	note = strings.TrimSpace(note)
	if days < 0 || days > 365 || len([]rune(note)) > 200 {
		return ErrValidation("days 0 to 365, a short note")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var tag interface{ RowsAffected() int64 }
		var err error
		if days == 0 {
			tag, err = tx.Exec(ctx, `UPDATE branches SET card_send_paused_until=NULL, card_send_pause_by='', card_send_pause_note='' WHERE id=$1`, branchID)
		} else {
			tag, err = tx.Exec(ctx, `UPDATE branches SET card_send_paused_until = now() + make_interval(days => $2), card_send_pause_by='platform',
				card_send_pause_note=$3 WHERE id=$1`, branchID, days, note)
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE card_sends SET status='paused', paused_by='platform' WHERE branch_id=$1 AND status='sending'`, branchID)
			}
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "card_send.pause", "branch", branchID, map[string]any{"days": days, "note": note})
	})
}

// AdminSetCardSendDay sets a store's own number of customers a day; nil
// goes back to the platform's.
func (a *App) AdminSetCardSendDay(ctx context.Context, actor AdminActor, branchID int64, day *int) error {
	if day != nil && (*day < 0 || *day > 100000) {
		return ErrValidation("0 to 100000")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET card_send_day=$2 WHERE id=$1`, branchID, day)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "card_send.day", "branch", branchID, map[string]any{"day": day})
	})
}
