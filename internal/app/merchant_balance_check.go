package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// checkMerchantBalances checks the merchants' balances with the platform
// (docs/BALANCE_CHECK.md W66, W70, W71): each book adds up and is what its
// coupon statements brought in less what was taken out; every statement is
// booked once, whole; every withdrawal is booked once, as it says, and a
// revoked one taken back once; and nothing moved between a balance and the
// fees but what an administrator moved, the same amount in both books.
func checkMerchantBalances(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W70 the four accounts add up to 0; the balance and what went out are
	// never below 0, what came in never above
	err := rowsEach(ctx, q, `SELECT w.merchant_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_balance'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_coupon'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_paid'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_fee'), 0)
		FROM wallet_accounts w WHERE w.kind IN ('mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee') GROUP BY 1, 2
		HAVING sum(w.balance) <> 0 OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_balance'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_coupon'), 0) > 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_paid'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_fee'), 0) < 0
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, bal, in, paid, fee int64
		var cur string
		if err := r.Scan(&m, &cur, &bal, &in, &paid, &fee); err != nil {
			return err
		}
		fail("W70 merchant %d's balance (%s): holds %d, coupon statements brought in %d, transferred %d, moved to the fees %d", m, cur, bal,
			-in, paid, fee)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W70 a booked statement is in its merchant's balance once, whole; one
	// not booked yet not at all
	err = rowsEach(ctx, q, `SELECT s.id, s.amount, s.booked_at IS NOT NULL, x.n, x.posted
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id CROSS JOIN LATERAL (SELECT count(DISTINCT j.id) AS n,
				COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'mb_balance' AND w.merchant_id = b.merchant_id AND w.currency = s.currency), 0)
					AS posted
			FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id JOIN wallet_accounts w ON w.id = g.account_id
			WHERE j.kind = 'mb_coupon' AND j.idem_key = 'mb_coupon:' || s.id) x
		WHERE x.n <> CASE WHEN s.booked_at IS NOT NULL AND s.amount > 0 THEN 1 ELSE 0 END
			OR x.posted <> CASE WHEN s.booked_at IS NOT NULL THEN s.amount ELSE 0 END
		ORDER BY s.id`, nil, func(r pgx.Rows) error {
		var id, amount, n, posted int64
		var booked bool
		if err := r.Scan(&id, &amount, &booked, &n, &posted); err != nil {
			return err
		}
		fail("W70 coupon statement %d of %d (booked %v): %d mb_coupon of %d", id, amount, booked, n, posted)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W71 a withdrawal is booked once at what it says, on the account of
	// its kind; a revoked one is besides taken back once, in full, by a
	// journal that names the first. One written by an administrator says
	// why (a move to the fees: in both books) or how it was paid, and has
	// its line in the platform's log.
	err = rowsEach(ctx, q, `SELECT d.id, d.kind, d.status, d.amount, d.booked_at IS NOT NULL, x.posts, x.posted, x.revokes, x.back, x.named,
			d.carried OR (x.by_admin AND x.logged = 1 AND CASE WHEN d.kind = 'fee' THEN d.note <> '' AND d.fee_note <> ''
				ELSE d.transfer_ref <> '' END),
			d.status <> 'revoked' OR x.unlogged = 1
		FROM merchant_withdrawals d CROSS JOIN LATERAL (SELECT k.post, k.revoke, k.acct
			FROM (VALUES ('payout', 'mb_payout', 'mb_payout_revoke', 'mb_paid'), ('fee', 'mb_to_fee', 'mb_to_fee_revoke', 'mb_fee'))
				k(kind, post, revoke, acct) WHERE k.kind = d.kind) k
		CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = k.post AND j.idem_key = k.post || ':' || d.id) AS posts,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = k.post AND j.idem_key = k.post || ':' || d.id AND w.kind = k.acct AND w.merchant_id = d.merchant_id
					AND w.currency = d.currency), 0) AS posted,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = k.revoke AND j.idem_key = k.revoke || ':' || d.id) AS revokes,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = k.revoke AND j.idem_key = k.revoke || ':' || d.id AND w.kind = k.acct AND w.merchant_id = d.merchant_id
					AND w.currency = d.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals r JOIN wallet_journals j ON j.id = r.reverses
				WHERE r.idem_key = k.revoke || ':' || d.id AND j.idem_key = k.post || ':' || d.id) AS named,
			COALESCE((SELECT bool_and(j.actor_type = 'admin' AND j.actor_id IS NOT NULL) FROM wallet_journals j
				WHERE j.idem_key = k.post || ':' || d.id), false) AS by_admin,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'merchant_withdrawal' AND l.target_id = d.id
				AND l.action = 'mb.withdrawn') AS logged,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'merchant_withdrawal' AND l.target_id = d.id
				AND l.action = 'mb.revoked') AS unlogged) x
		WHERE x.posts <> CASE WHEN d.booked_at IS NOT NULL THEN 1 ELSE 0 END
			OR x.posted <> CASE WHEN d.booked_at IS NOT NULL THEN d.amount ELSE 0 END
			OR x.revokes <> CASE WHEN d.status = 'revoked' THEN 1 ELSE 0 END OR x.named <> x.revokes
			OR x.back <> CASE WHEN d.status = 'revoked' THEN -d.amount ELSE 0 END
			OR NOT (d.carried OR (x.by_admin AND x.logged = 1 AND CASE WHEN d.kind = 'fee' THEN d.note <> '' AND d.fee_note <> ''
				ELSE d.transfer_ref <> '' END))
			OR NOT (d.status <> 'revoked' OR x.unlogged = 1)
		ORDER BY d.id`, nil, func(r pgx.Rows) error {
		var id, amount, posts, posted, revokes, back, named int64
		var kind, status string
		var booked, said, unsaid bool
		if err := r.Scan(&id, &kind, &status, &amount, &booked, &posts, &posted, &revokes, &back, &named, &said, &unsaid); err != nil {
			return err
		}
		fail("W71 withdrawal %d (%s, %s, %d, booked %v): booked by %d journals of %d, taken back by %d of %d (%d naming it); written as it should be %v, its taking back logged %v",
			id, kind, status, amount, booked, posts, posted, revokes, back, named, said, unsaid)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j
		WHERE j.kind IN ('mb_payout', 'mb_payout_revoke', 'mb_to_fee', 'mb_to_fee_revoke') AND NOT EXISTS (
			SELECT 1 FROM merchant_withdrawals d WHERE j.idem_key = j.kind || ':' || d.id
				AND d.kind = CASE WHEN j.kind IN ('mb_payout', 'mb_payout_revoke') THEN 'payout' ELSE 'fee' END)
		UNION ALL SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind = 'mb_coupon'
			AND NOT EXISTS (SELECT 1 FROM platform_settlements s WHERE j.idem_key = 'mb_coupon:' || s.id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		if kind == "mb_coupon" {
			fail("W70 mb_coupon journal %d (%s) is of no coupon statement", id, key)
		} else {
			fail("W71 %s journal %d (%s) is of no withdrawal of its kind", kind, id, key)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W66 a move to the fees is in the fee book once, at the same amount
	// (the journal the withdrawal names), and taken back there when it is
	// taken back in the balance
	err = rowsEach(ctx, q, `SELECT d.id, d.status, d.amount, COALESCE(d.fee_key, ''), x.pays, x.paid, x.revokes, x.back, x.named
		FROM merchant_withdrawals d CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'fee_offset' AND j.idem_key = d.fee_key) AS pays,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'fee_offset' AND j.idem_key = d.fee_key AND w.kind = 'fee_offset' AND w.merchant_id = d.merchant_id
					AND w.currency = d.currency), 0) AS paid,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'fee_offset_revoke' AND j.idem_key = 'fee_offset_revoke:' || d.id) AS revokes,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'fee_offset_revoke' AND j.idem_key = 'fee_offset_revoke:' || d.id AND w.kind = 'fee_offset'
					AND w.merchant_id = d.merchant_id AND w.currency = d.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals r JOIN wallet_journals j ON j.id = r.reverses
				WHERE r.idem_key = 'fee_offset_revoke:' || d.id AND j.idem_key = d.fee_key) AS named) x
		WHERE d.kind = 'fee' AND (x.pays <> 1 OR x.paid <> d.amount OR x.revokes <> CASE WHEN d.status = 'revoked' THEN 1 ELSE 0 END
			OR x.named <> x.revokes OR x.back <> CASE WHEN d.status = 'revoked' THEN -d.amount ELSE 0 END)
		ORDER BY d.id`, nil, func(r pgx.Rows) error {
		var id, amount, pays, paid, revokes, back, named int64
		var status, key string
		if err := r.Scan(&id, &status, &amount, &key, &pays, &paid, &revokes, &back, &named); err != nil {
			return err
		}
		fail("W66 move %d of %d out of a balance to the fees (%s, fee journal %s): %d fee_offset of %d, %d fee_offset_revoke of %d (%d naming it)",
			id, amount, status, key, pays, paid, revokes, back, named)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... and the fee book holds nothing paid in out of a balance but
	// these moves: no fee_offset without its withdrawal, and each book's
	// fee_offset is what its moves that stand add up to
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind = 'fee_offset'
			AND NOT EXISTS (SELECT 1 FROM merchant_withdrawals d WHERE d.kind = 'fee' AND d.fee_key = j.idem_key)
		UNION ALL SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind = 'fee_offset_revoke'
			AND NOT EXISTS (SELECT 1 FROM merchant_withdrawals d WHERE d.kind = 'fee' AND j.idem_key = 'fee_offset_revoke:' || d.id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		fail("W66 %s journal %d (%s) is of no move out of a merchant's balance", kind, id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, d.merchant_id), COALESCE(a.currency, d.currency), COALESCE(a.off, 0), COALESCE(d.moved, 0)
		FROM (SELECT w.merchant_id, w.currency, sum(w.balance) AS off FROM wallet_accounts w WHERE w.kind = 'fee_offset' GROUP BY 1, 2) a
		FULL JOIN (SELECT merchant_id, currency, sum(amount) AS moved FROM merchant_withdrawals WHERE kind = 'fee' AND status = 'done'
			GROUP BY 1, 2) d ON d.merchant_id = a.merchant_id AND d.currency = a.currency
		WHERE COALESCE(a.off, 0) <> COALESCE(d.moved, 0) ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, off, moved int64
		var cur string
		if err := r.Scan(&m, &cur, &off, &moved); err != nil {
			return err
		}
		fail("W66 merchant %d (%s): its fee book holds %d paid in out of its balance, the moves that stand add up to %d", m, cur, off, moved)
		return nil
	})
	return bad, err
}
