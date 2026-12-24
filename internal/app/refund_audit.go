package app

import (
	"context"
	"encoding/json"
	"time"
)

// RefundAuditRow is an order whose refunds are worth a look
// (docs/CODE_REVIEW_FIX_PLAN.md H01, H07). The audit only reads.
type RefundAuditRow struct {
	OrderID  int64
	BranchID int64
	PublicNo string
	Currency string
	Total    int64
	// Why is "unpaid" (more refunded than the order took in) or "split"
	// (refunded in several goes while it had offers).
	Why      string
	Refunds  int
	Refunded int64
	// Should is what the rules of 2026-11-28 give: what was received
	// (unpaid), or one refund of the same dishes (split).
	Should int64
}

// RefundAudit lists the orders created since then that were refunded more
// than they took in, and those refunded dish by dish, in several goes and
// not in full, while a promotion or coupon was on them: until 2026-11-28
// each of those refunds was priced against the whole order. A split order
// whose staff gave back less than suggested shows as well; the list is for a
// person to read.
func (a *App) RefundAudit(ctx context.Context, since time.Time) ([]RefundAuditRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.branch_id, o.public_no, o.currency, o.total, o.discount, o.service_type,
			count(r.id), sum(r.amount), (array_agg(r.reason_kind ORDER BY r.id DESC))[1],
			`+receivedSQL+`
		FROM orders o JOIN order_refunds r ON r.order_id = o.id
		WHERE o.created_at >= $1 GROUP BY o.id ORDER BY o.id`, since)
	if err != nil {
		return nil, err
	}
	type cand struct {
		RefundAuditRow
		discount int64
		service  string
		kind     string
		received int64
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.OrderID, &c.BranchID, &c.PublicNo, &c.Currency, &c.Total, &c.discount, &c.service,
			&c.Refunds, &c.Refunded, &c.kind, &c.received); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []RefundAuditRow{}
	for _, c := range cands {
		if c.Refunded > c.received {
			r := c.RefundAuditRow
			r.Why, r.Should = "unpaid", c.received
			out = append(out, r)
			continue
		}
		if c.Refunds < 2 || c.discount == 0 {
			continue
		}
		// every dish refunded so far, as one refund
		gone := map[int64]int{}
		rr, err := a.DB.Query(ctx, `SELECT lines FROM order_refunds WHERE order_id=$1`, c.OrderID)
		if err != nil {
			return nil, err
		}
		for rr.Next() {
			var raw []byte
			if err := rr.Scan(&raw); err != nil {
				rr.Close()
				return nil, err
			}
			var ls []RefundLine
			_ = json.Unmarshal(raw, &ls)
			for _, l := range ls {
				gone[l.ItemID] += l.Qty
			}
		}
		rr.Close()
		m, err := loadMoney(ctx, a.DB, c.OrderID)
		if err != nil {
			return nil, err
		}
		less := map[int64]int64{}
		left := false
		for _, l := range m.Lines {
			less[l.ID] = l.Unit * int64(gone[l.ID])
			if less[l.ID] < l.Amount {
				left = true
			}
		}
		if !left {
			continue // refunded in full: the last refund gave what was left
		}
		b, err := readBranch(ctx, a.DB, c.BranchID)
		if err != nil {
			return nil, err
		}
		pol := refundPolicy(m, c.service, c.kind)
		p, _, err := m.reprice(ctx, a.DB, b, m.without(less), pol)
		if err != nil {
			return nil, err
		}
		should := max(0, min(c.Total-m.refundTotal(p.Totals.Total), c.received))
		if should != c.Refunded {
			r := c.RefundAuditRow
			r.Why, r.Should = "split", should
			out = append(out, r)
		}
	}
	return out, nil
}

// SettlementAuditRow is a monthly platform statement that took in what a
// delivery platform paid towards its own orders (CODEX_REVIEW_979ad91 H4):
// that money comes from the delivery platform, not from this platform.
type SettlementAuditRow struct {
	SettlementID int64
	BranchID     int64
	Month        string
	Currency     string
	Booked       bool  // it went into the merchant's balance whole (only statements from before 00401)
	Amount       int64 // what the statement says
	Orders       int   // the delivery platforms' orders of its month
	Right        int64 // what it should say: this platform's coupons only
}

// SettlementAudit lists the statements that say more than this platform's
// coupons of their month add up to, because they were written before
// delivery platform orders were left out. It only reads. A statement from
// before the coupons went into the merchant's balance order by order
// (00401) went in whole, as it was written, and is put right by hand; one
// since books nothing, and only says a wrong sum.
func (a *App) SettlementAudit(ctx context.Context) ([]SettlementAuditRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.branch_id, to_char(s.month, 'YYYY-MM'), s.currency, s.booked_at IS NOT NULL, s.amount,
			count(o.id) FILTER (WHERE o.order_type = 'platform'),
			COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type <> 'platform'), 0)
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
		LEFT JOIN orders o ON o.branch_id = s.branch_id AND o.currency = s.currency
			AND o.platform_subsidy > 0 AND `+orderDoneSQL+`
			AND (o.completed_at AT TIME ZONE b.timezone) >= s.month
			AND (o.completed_at AT TIME ZONE b.timezone) < s.month + interval '1 month'
		GROUP BY s.id
		HAVING count(o.id) FILTER (WHERE o.order_type = 'platform') > 0
			AND s.amount > COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type <> 'platform'), 0)
		ORDER BY s.month, s.branch_id, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SettlementAuditRow{}
	for rows.Next() {
		var r SettlementAuditRow
		if err := rows.Scan(&r.SettlementID, &r.BranchID, &r.Month, &r.Currency, &r.Booked, &r.Amount, &r.Orders, &r.Right); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
