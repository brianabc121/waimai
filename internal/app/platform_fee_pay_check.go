package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// checkFeePayBooks checks what moves a merchant's fee book besides its
// orders (docs/BALANCE_CHECK.md W65–W67): the payments, the coupon
// statements set against the fees, and the platform's own changes.
func checkFeePayBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W65 a confirmed payment is booked once, at what was confirmed, with a
	// line in the platform's log; a revoked one is besides taken back once,
	// in full, by a journal that names the first; any other is not booked
	err := rowsEach(ctx, q, `SELECT p.id, p.status, COALESCE(p.confirmed, 0), x.pays, x.paid, x.revokes, x.back, x.named, x.logged
		FROM fee_payments p CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'fee_pay' AND j.idem_key = 'fee_pay:' || p.id) AS pays,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'fee_pay' AND j.idem_key = 'fee_pay:' || p.id AND w.kind = 'fee_received'
					AND w.merchant_id = p.merchant_id AND w.currency = p.currency), 0) AS paid,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'fee_pay_revoke' AND j.idem_key = 'fee_pay_revoke:' || p.id) AS revokes,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'fee_pay_revoke' AND j.idem_key = 'fee_pay_revoke:' || p.id AND w.kind = 'fee_received'
					AND w.merchant_id = p.merchant_id AND w.currency = p.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals r JOIN wallet_journals j ON j.id = r.reverses
				WHERE r.idem_key = 'fee_pay_revoke:' || p.id AND j.idem_key = 'fee_pay:' || p.id) AS named,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'fee_payment' AND l.target_id = p.id
				AND l.action IN ('fee.pay_confirmed', 'fee.receipt')) AS logged) x
		WHERE x.pays <> CASE WHEN p.status IN ('confirmed', 'revoked') THEN 1 ELSE 0 END OR x.paid <> COALESCE(p.confirmed, 0)
			OR x.revokes <> CASE WHEN p.status = 'revoked' THEN 1 ELSE 0 END OR x.named <> x.revokes
			OR x.back <> CASE WHEN p.status = 'revoked' THEN -p.confirmed ELSE 0 END
			OR x.logged <> CASE WHEN p.status IN ('confirmed', 'revoked') THEN 1 ELSE 0 END
		ORDER BY p.id`, nil, func(r pgx.Rows) error {
		var id, confirmed, pays, paid, revokes, back, named, logged int64
		var status string
		if err := r.Scan(&id, &status, &confirmed, &pays, &paid, &revokes, &back, &named, &logged); err != nil {
			return err
		}
		fail("W65 fee payment %d (%s, confirmed %d): %d fee_pay of %d, %d fee_pay_revoke of %d (%d naming it), %d lines in the platform's log",
			id, status, confirmed, pays, paid, revokes, back, named, logged)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind IN ('fee_pay', 'fee_pay_revoke')
		AND NOT EXISTS (SELECT 1 FROM fee_payments p WHERE j.idem_key = j.kind || ':' || p.id) ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		fail("W65 %s journal %d (%s) is of no payment", kind, id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W66 a coupon statement is set against the fees at most once, by what
	// the statement says, never more than was owed then (fee_due stays ≥ 0
	// after it)
	err = rowsEach(ctx, q, `SELECT s.id, s.amount, s.fee_offset, s.fee_offset_at IS NOT NULL, x.n, x.posted, x.due_after
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id CROSS JOIN LATERAL (SELECT count(DISTINCT j.id) AS n,
				COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'fee_offset'), 0) AS posted,
				COALESCE(min(g.balance_after) FILTER (WHERE w.kind = 'fee_due'), 0) AS due_after
			FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id JOIN wallet_accounts w ON w.id = g.account_id
			WHERE j.kind = 'fee_offset' AND j.idem_key = 'fee_offset:' || s.id AND w.merchant_id = b.merchant_id AND w.currency = s.currency) x
		WHERE x.n <> CASE WHEN s.fee_offset > 0 THEN 1 ELSE 0 END OR x.posted <> s.fee_offset OR s.fee_offset > s.amount OR x.due_after < 0
		ORDER BY s.id`, nil, func(r pgx.Rows) error {
		var id, amount, off, n, posted, after int64
		var looked bool
		if err := r.Scan(&id, &amount, &off, &looked, &n, &posted, &after); err != nil {
			return err
		}
		fail("W66 coupon statement %d of %d says %d went against the fees: %d fee_offset of %d, owed %d after it", id, amount, off, n, posted, after)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT j.id, j.idem_key FROM wallet_journals j WHERE j.kind = 'fee_offset'
		AND NOT EXISTS (SELECT 1 FROM platform_settlements s WHERE j.idem_key = 'fee_offset:' || s.id) ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id int64
		var key string
		if err := r.Scan(&id, &key); err != nil {
			return err
		}
		fail("W66 fee_offset journal %d (%s) is of no coupon statement", id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W67 what the platform takes off, corrects or pays back carries its
	// reason and who did it, and has its line in the platform's log
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.note <> '', j.actor_type = 'admin' AND j.actor_id IS NOT NULL,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'wallet_journal' AND l.target_id = j.id
				AND l.action = replace(j.kind, 'fee_', 'fee.') AND l.admin_id = j.actor_id)
		FROM wallet_journals j WHERE j.kind IN ('fee_waive', 'fee_adjust', 'fee_refund') ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id, logged int64
		var kind string
		var why, who bool
		if err := r.Scan(&id, &kind, &why, &who, &logged); err != nil {
			return err
		}
		if !why || !who || logged != 1 {
			fail("W67 %s journal %d: reason written %v, by an administrator %v, %d lines in the platform's log", kind, id, why, who, logged)
		}
		return nil
	})
	return bad, err
}
