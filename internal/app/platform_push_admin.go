package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's 开放平台 → 调用监控 → 平台推单 (docs/OPEN_API_DESIGN.md
// §9.2): each partner's pushes since a time — taken, refused (by the error
// that refused them, from the request log), 金额不符, with lines not
// matched, cancelled by the platform — and how its callbacks went; one
// pushed order as it came (unsealed, the one who looked left in the
// platform's records) beside what we made of it.

// PushReason is how many pushes one error refused.
type PushReason struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// PartnerPushSummary is one partner's line.
type PartnerPushSummary struct {
	PartnerID     int64        `json:"partner_id"`
	Partner       string       `json:"partner"`
	Status        string       `json:"status"`
	Pushed        int          `json:"pushed"`
	Mismatch      int          `json:"mismatch"`
	Unmatched     int          `json:"unmatched"`
	Cancelled     int          `json:"cancelled"`
	Refused       int          `json:"refused"`
	Reasons       []PushReason `json:"reasons"`
	CallbacksOK   int          `json:"callbacks_ok"`
	CallbacksFail int          `json:"callbacks_failed"`
	CallbacksWait int          `json:"callbacks_pending"`
}

// AdminPushSummary is every partner's pushes and callbacks since a time.
func (a *App) AdminPushSummary(ctx context.Context, since time.Time) ([]PartnerPushSummary, error) {
	out := []PartnerPushSummary{}
	idx := map[int64]int{}
	if err := rowsEach(ctx, a.DB, `SELECT p.id, p.name, p.status,
			(SELECT count(*) FROM platform_pushes x WHERE x.partner_id = p.id AND x.created_at >= $1),
			(SELECT count(*) FROM platform_pushes x WHERE x.partner_id = p.id AND x.created_at >= $1 AND x.amount_check = 'mismatch'),
			(SELECT count(*) FROM platform_pushes x WHERE x.partner_id = p.id AND x.created_at >= $1 AND x.unmatched_lines > 0),
			(SELECT count(*) FROM platform_pushes x WHERE x.partner_id = p.id AND x.created_at >= $1 AND x.cancelled_at IS NOT NULL),
			(SELECT count(*) FILTER (WHERE c.status = 'ok') FROM partner_callbacks c WHERE c.partner_id = p.id AND c.created_at >= $1),
			(SELECT count(*) FILTER (WHERE c.status = 'failed') FROM partner_callbacks c WHERE c.partner_id = p.id AND c.created_at >= $1),
			(SELECT count(*) FILTER (WHERE c.status = 'pending') FROM partner_callbacks c WHERE c.partner_id = p.id AND c.created_at >= $1)
		FROM open_partners p ORDER BY p.status = 'disabled', p.id`, []any{since}, func(r pgx.Rows) error {
		var s PartnerPushSummary
		err := r.Scan(&s.PartnerID, &s.Partner, &s.Status, &s.Pushed, &s.Mismatch, &s.Unmatched, &s.Cancelled, &s.CallbacksOK,
			&s.CallbacksFail, &s.CallbacksWait)
		s.Reasons = []PushReason{}
		idx[s.PartnerID] = len(out)
		out = append(out, s)
		return err
	}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT partner_id, CASE WHEN code = '' THEN 'HTTP_' || status ELSE code END, count(*)
		FROM open_api_requests WHERE partner_id <> 0 AND at >= $1 AND method = 'POST' AND route = $2 AND status >= 400
		GROUP BY 1, 2 ORDER BY 1, 3 DESC, 2`, []any{since, PushRoute}, func(r pgx.Rows) error {
		var id int64
		var x PushReason
		if err := r.Scan(&id, &x.Code, &x.Count); err != nil {
			return err
		}
		if i, ok := idx[id]; ok {
			out[i].Reasons = append(out[i].Reasons, x)
			out[i].Refused += x.Count
		}
		return nil
	})
	return out, err
}

// AdminPushRow is a pushed order on the platform's list.
type AdminPushRow struct {
	PlatformPushRow
	PartnerID int64  `json:"partner_id"`
	Partner   string `json:"partner"`
	BranchID  int64  `json:"branch_id"`
	Store     string `json:"store"`
}

// AdminPushFilter narrows the platform's list.
type AdminPushFilter struct {
	PartnerID int64
	What      string // mismatch, unmatched, cancelled, "" all
	Since     time.Time
	Page      int
}

// AdminPushes lists pushed orders, the latest first, 50 a page.
func (a *App) AdminPushes(ctx context.Context, f AdminPushFilter) ([]AdminPushRow, bool, error) {
	switch f.What {
	case "", "mismatch", "unmatched", "cancelled":
	default:
		return nil, false, ErrValidation("show mismatch, unmatched, cancelled or all")
	}
	if f.Page < 1 {
		f.Page = 1
	}
	out := []AdminPushRow{}
	err := rowsEach(ctx, a.DB, `SELECT pp.order_id, o.public_no, d.name, COALESCE(br.name, ''), pp.platform_order_no, pp.shop_ref,
			pp.platform_paid, pp.our_total, pp.amount_check, pp.unmatched_lines,
			COALESCE((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = pp.order_id), 0),
			o.acceptance_status, o.fulfillment_status, o.packing_status, o.currency, pp.created_at, pp.partner_id, p.name,
			pp.branch_id, b.name,
			COALESCE((SELECT sum(c.amount) FROM platform_credits c WHERE c.order_id = pp.order_id), 0), pp.revision
		FROM platform_pushes pp JOIN orders o ON o.id = pp.order_id JOIN delivery_platforms d ON d.id = pp.platform_id
		JOIN open_partners p ON p.id = pp.partner_id JOIN branches b ON b.id = pp.branch_id LEFT JOIN brands br ON br.id = o.brand_id
		WHERE pp.created_at >= $1 AND ($2 = 0 OR pp.partner_id = $2)
			AND ($3 = '' OR ($3 = 'mismatch' AND pp.amount_check = 'mismatch') OR ($3 = 'unmatched' AND pp.unmatched_lines > 0)
				OR ($3 = 'cancelled' AND pp.cancelled_at IS NOT NULL))
		ORDER BY pp.created_at DESC, pp.order_id DESC LIMIT 51 OFFSET $4`, []any{f.Since, f.PartnerID, f.What, (f.Page - 1) * 50},
		func(r pgx.Rows) error {
			var p AdminPushRow
			var acc, ful, pack string
			err := r.Scan(&p.OrderID, &p.PublicNo, &p.Platform, &p.Brand, &p.PlatformOrderNo, &p.ShopRef, &p.PlatformPaid,
				&p.OurTotal, &p.AmountCheck, &p.UnmatchedLines, &p.Deducted, &acc, &ful, &pack, &p.Currency, &p.CreatedAt,
				&p.PartnerID, &p.Partner, &p.BranchID, &p.Store, &p.Credited, &p.Revision)
			p.Difference = p.OurTotal - p.PlatformPaid
			p.Status = pushStatus(acc, ful, pack)
			out = append(out, p)
			return err
		})
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	return out, more, err
}

// PushedLine is a line as pushed beside the line we made of it.
type PushedLine struct {
	Seq       int        `json:"seq"`
	Ref       string     `json:"ref"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Qty       int        `json:"qty"`
	UnitPrice int64      `json:"unit_price"`
	Matched   string     `json:"matched"`
	MatchedAt *time.Time `json:"matched_at,omitempty"`
	ItemID    int64      `json:"item_id"`
	Item      string     `json:"item"`
}

// AdminPushDetail is a pushed order: what came (Body, nil after 30 days),
// its lines, and the order as we made it. Reading it is written down: the
// body has the customer's name.
type AdminPushDetail struct {
	AdminPushRow
	CommissionGiven *int64          `json:"commission_given"`
	RiderStatus     string          `json:"rider_status"`
	CancelReason    string          `json:"cancel_reason"`
	AcceptMode      string          `json:"accept_mode"`
	Body            json.RawMessage `json:"body"`
	Lines           []PushedLine    `json:"lines"`
	// Changes are what the platform sent to change the order's delivery
	// since (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6), oldest first.
	Changes []PushedChange `json:"changes"`
	// Revisions are the platform's changes of the order itself (§7.1),
	// oldest first; Credits what it added to what it owes the store (§7.3).
	Revisions []PushedRevision `json:"revisions"`
	Credits   []PlatformCredit `json:"credits"`
}

// PushedRevision is one change of the order as its platform sent it: the
// whole order again. Body is what came, nil after 30 days.
type PushedRevision struct {
	ID           int64           `json:"id"`
	Revision     int             `json:"revision"`
	Reason       string          `json:"reason"`
	CreatedAt    time.Time       `json:"created_at"`
	TotalFrom    int64           `json:"total_from"`
	TotalTo      int64           `json:"total_to"`
	FeeFrom      int64           `json:"fee_from"`
	FeeTo        int64           `json:"fee_to"`
	PlatformPaid int64           `json:"platform_paid"`
	OurTotal     int64           `json:"our_total"`
	Body         json.RawMessage `json:"body"`
}

// PushedChange is one change of an order's delivery as its platform sent it:
// applied, the same as the order had (same), or older than one already
// applied (ignored). Body is what came, nil after 30 days.
type PushedChange struct {
	ID         int64           `json:"id"`
	Kind       string          `json:"kind"`
	OccurredAt time.Time       `json:"occurred_at"`
	CreatedAt  time.Time       `json:"created_at"`
	Outcome    string          `json:"outcome"`
	Reason     string          `json:"reason"`
	Fee        *int64          `json:"fee"`
	Paid       *int64          `json:"paid"`
	Body       json.RawMessage `json:"body"`
}

// AdminPushDetail reads one pushed order for the platform's page.
func (a *App) AdminPushDetail(ctx context.Context, actor AdminActor, orderID int64) (*AdminPushDetail, error) {
	var d AdminPushDetail
	var acc, ful, pack string
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT pp.order_id, o.public_no, dp.name, COALESCE(br.name, ''), pp.platform_order_no, pp.shop_ref,
			pp.platform_paid, pp.our_total, pp.amount_check, pp.unmatched_lines,
			COALESCE((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = pp.order_id), 0),
			o.acceptance_status, o.fulfillment_status, o.packing_status, o.currency, pp.created_at, pp.partner_id, p.name,
			pp.branch_id, b.name, pp.commission_given, pp.rider_status, pp.cancel_reason, pp.accept_mode, pp.body,
			COALESCE((SELECT sum(c.amount) FROM platform_credits c WHERE c.order_id = pp.order_id), 0), pp.revision
		FROM platform_pushes pp JOIN orders o ON o.id = pp.order_id JOIN delivery_platforms dp ON dp.id = pp.platform_id
		JOIN open_partners p ON p.id = pp.partner_id JOIN branches b ON b.id = pp.branch_id LEFT JOIN brands br ON br.id = o.brand_id
		WHERE pp.order_id=$1`, orderID).Scan(&d.OrderID, &d.PublicNo, &d.Platform, &d.Brand, &d.PlatformOrderNo, &d.ShopRef,
		&d.PlatformPaid, &d.OurTotal, &d.AmountCheck, &d.UnmatchedLines, &d.Deducted, &acc, &ful, &pack, &d.Currency, &d.CreatedAt,
		&d.PartnerID, &d.Partner, &d.BranchID, &d.Store, &d.CommissionGiven, &d.RiderStatus, &d.CancelReason, &d.AcceptMode, &sealed,
		&d.Credited, &d.Revision)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	d.Difference = d.OurTotal - d.PlatformPaid
	d.Status = pushStatus(acc, ful, pack)
	if len(sealed) > 0 {
		raw, err := a.open(ctx, pushBodyWhat(orderID), sealed)
		if err != nil && !sealUnreadable(err) {
			return nil, err
		}
		if err == nil && json.Valid(raw) {
			d.Body = raw
		}
	}
	d.Lines = []PushedLine{}
	if err := rowsEach(ctx, a.DB, `SELECT l.seq, l.ref, l.code, l.name, l.qty, l.unit_price, l.matched, l.matched_at, i.item_id, i.name
		FROM platform_push_lines l JOIN order_items i ON i.id = l.order_item_id WHERE l.order_id=$1 ORDER BY l.seq`, []any{orderID},
		func(r pgx.Rows) error {
			var l PushedLine
			err := r.Scan(&l.Seq, &l.Ref, &l.Code, &l.Name, &l.Qty, &l.UnitPrice, &l.Matched, &l.MatchedAt, &l.ItemID, &l.Item)
			d.Lines = append(d.Lines, l)
			return err
		}); err != nil {
		return nil, err
	}
	d.Changes = []PushedChange{}
	var sealedChanges [][]byte
	if err := rowsEach(ctx, a.DB, `SELECT id, kind, occurred_at, created_at, outcome, reason, fee, paid, body
		FROM platform_push_changes WHERE order_id=$1 ORDER BY id`, []any{orderID},
		func(r pgx.Rows) error {
			var c PushedChange
			var b []byte
			err := r.Scan(&c.ID, &c.Kind, &c.OccurredAt, &c.CreatedAt, &c.Outcome, &c.Reason, &c.Fee, &c.Paid, &b)
			d.Changes = append(d.Changes, c)
			sealedChanges = append(sealedChanges, b)
			return err
		}); err != nil {
		return nil, err
	}
	read := d.Body != nil
	for i, b := range sealedChanges {
		if len(b) == 0 {
			continue
		}
		raw, err := a.open(ctx, pushChangeWhat(d.Changes[i].ID), b)
		if err != nil && !sealUnreadable(err) {
			return nil, err
		}
		if err == nil && json.Valid(raw) {
			d.Changes[i].Body, read = raw, true
		}
	}
	d.Revisions = []PushedRevision{}
	var sealedRevisions [][]byte
	if err := rowsEach(ctx, a.DB, `SELECT id, revision, reason, created_at, total_from, total_to, fee_from, fee_to, platform_paid, our_total, body
		FROM platform_push_revisions WHERE order_id=$1 ORDER BY id`, []any{orderID},
		func(r pgx.Rows) error {
			var v PushedRevision
			var b []byte
			err := r.Scan(&v.ID, &v.Revision, &v.Reason, &v.CreatedAt, &v.TotalFrom, &v.TotalTo, &v.FeeFrom, &v.FeeTo, &v.PlatformPaid, &v.OurTotal, &b)
			d.Revisions = append(d.Revisions, v)
			sealedRevisions = append(sealedRevisions, b)
			return err
		}); err != nil {
		return nil, err
	}
	for i, b := range sealedRevisions {
		if len(b) == 0 {
			continue
		}
		raw, err := a.open(ctx, pushRevisionWhat(d.Revisions[i].ID), b)
		if err != nil && !sealUnreadable(err) {
			return nil, err
		}
		if err == nil && json.Valid(raw) {
			d.Revisions[i].Body, read = raw, true
		}
	}
	d.Credits = []PlatformCredit{}
	if err := rowsEach(ctx, a.DB, `SELECT ref, amount, reason, created_at FROM platform_credits WHERE order_id=$1 ORDER BY id`, []any{orderID},
		func(r pgx.Rows) error {
			var c PlatformCredit
			err := r.Scan(&c.Ref, &c.Amount, &c.Reason, &c.At)
			d.Credits = append(d.Credits, c)
			return err
		}); err != nil {
		return nil, err
	}
	if read {
		if err := adminAudit(ctx, a.DB, actor, "open_push.body_read", "order", orderID,
			map[string]any{"partner_id": d.PartnerID, "platform_order_no": d.PlatformOrderNo}); err != nil {
			return nil, err
		}
	}
	return &d, nil
}
