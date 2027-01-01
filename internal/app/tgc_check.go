package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// checkTgcBooks checks the persons' 推广金 (docs/BALANCE_CHECK.md W80, W83,
// W84): each book adds up and never went below 0; every top-up the
// platform confirmed is booked once, at what it confirmed, its photo the
// person's own and of no other transfer in any of the three books (by the
// upload and by the picture); every payment back is booked once and went to
// the account of the top-up confirmed last when it was asked; nothing joins
// the book to another; and whatever the platform did to it says who, and
// why when it takes something back, with its line in the platform's log.
func checkTgcBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W80 the four accounts add up to 0; what it holds, what was spent and
	// what went back are never below 0, what came in never above
	err := rowsEach(ctx, q, `SELECT w.customer_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_balance'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_paid'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_spent'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_out'), 0), count(*) FILTER (WHERE w.customer_id IS NULL OR w.branch_id IS NOT NULL
				OR w.merchant_id IS NOT NULL)
		FROM wallet_accounts w WHERE starts_with(w.kind, 'tgc_') GROUP BY 1, 2
		HAVING sum(w.balance) <> 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_balance'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_paid'), 0) > 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_spent'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_out'), 0) < 0
			OR count(*) FILTER (WHERE w.customer_id IS NULL OR w.branch_id IS NOT NULL OR w.merchant_id IS NOT NULL) > 0
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var c *int64
		var bal, paid, spent, out, odd int64
		var cur string
		if err := r.Scan(&c, &cur, &bal, &paid, &spent, &out, &odd); err != nil {
			return err
		}
		fail("W80 person %v's 推广金 (%s): holds %d, transfers brought in %d, spent %d, paid back %d; %d accounts of a store, a merchant or nobody",
			ptrOr(c), cur, bal, -paid, spent, out, odd)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... and was never below 0, not for a moment
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, w.customer_id, w.currency, g.balance_after
		FROM wallet_accounts w JOIN wallet_postings g ON g.account_id = w.id JOIN wallet_journals j ON j.id = g.journal_id
		WHERE w.kind = 'tgc_balance' AND g.balance_after < 0 ORDER BY g.id`, nil, func(r pgx.Rows) error {
		var id, c, after int64
		var kind, cur string
		if err := r.Scan(&id, &kind, &c, &cur, &after); err != nil {
			return err
		}
		fail("W80 %s journal %d left person %d's 推广金 (%s) at %d", kind, id, c, cur, after)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W83 a confirmed top-up is booked once, at what was confirmed, with a
	// line in the platform's log; a revoked one is besides taken back once,
	// in full, by a journal that names the first, with its own line; any
	// other is not booked
	err = rowsEach(ctx, q, `SELECT p.id, p.status, COALESCE(p.confirmed, 0), x.pays, x.paid, x.revokes, x.back, x.named, x.logged, x.unlogged
		FROM tgc_topups p CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tgc_pay' AND j.idem_key = 'tgc_pay:' || p.id) AS pays,
			-COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tgc_pay' AND j.idem_key = 'tgc_pay:' || p.id AND w.kind = 'tgc_paid'
					AND w.customer_id = p.customer_id AND w.currency = p.currency), 0) AS paid,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tgc_pay_revoke' AND j.idem_key = 'tgc_pay_revoke:' || p.id) AS revokes,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tgc_pay_revoke' AND j.idem_key = 'tgc_pay_revoke:' || p.id AND w.kind = 'tgc_paid'
					AND w.customer_id = p.customer_id AND w.currency = p.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals r JOIN wallet_journals j ON j.id = r.reverses
				WHERE r.idem_key = 'tgc_pay_revoke:' || p.id AND j.idem_key = 'tgc_pay:' || p.id) AS named,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tgc_topup' AND l.target_id = p.id
				AND l.action = 'tgc.topup_confirmed') AS logged,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tgc_topup' AND l.target_id = p.id
				AND l.action = 'tgc.topup_revoked') AS unlogged) x
		WHERE x.pays <> CASE WHEN p.status IN ('confirmed', 'revoked') THEN 1 ELSE 0 END OR x.paid <> COALESCE(p.confirmed, 0)
			OR x.revokes <> CASE WHEN p.status = 'revoked' THEN 1 ELSE 0 END OR x.named <> x.revokes
			OR x.back <> CASE WHEN p.status = 'revoked' THEN p.confirmed ELSE 0 END
			OR x.logged <> CASE WHEN p.status IN ('confirmed', 'revoked') THEN 1 ELSE 0 END
			OR x.unlogged <> CASE WHEN p.status = 'revoked' THEN 1 ELSE 0 END
		ORDER BY p.id`, nil, func(r pgx.Rows) error {
		var id, confirmed, pays, paid, revokes, back, named, logged, unlogged int64
		var status string
		if err := r.Scan(&id, &status, &confirmed, &pays, &paid, &revokes, &back, &named, &logged, &unlogged); err != nil {
			return err
		}
		fail("W83 top-up %d (%s, confirmed %d): %d tgc_pay of %d, %d tgc_pay_revoke of %d (%d naming it), %d lines in the platform's log, %d of taking it back",
			id, status, confirmed, pays, paid, revokes, back, named, logged, unlogged)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a photo is the person's own, and of one transfer in the three
	// books: no other top-up or payment of the fees has the upload or the
	// same picture (those taken back or turned down apart: shotCounts)
	err = rowsEach(ctx, q, `SELECT t.id, t.proof_file, 'person ' || COALESCE(f.customer_id, 0) FROM tgc_topups t JOIN fee_files f ON f.id = t.proof_file
			WHERE f.kind <> 'proof' OR f.customer_id IS DISTINCT FROM t.customer_id
		UNION ALL SELECT t.id, t.proof_file, 'fee payment ' || p.id FROM tgc_topups t JOIN fee_files f ON f.id = t.proof_file
			JOIN fee_files g ON g.id <> f.id AND g.sha256 = f.sha256 OR g.id = f.id JOIN fee_payments p ON p.proof_file = g.id
			WHERE t.`+shotCounts+` AND p.`+shotCounts+`
		UNION ALL SELECT t.id, t.proof_file, 'merchant top-up ' || o.id FROM tgc_topups t JOIN fee_files f ON f.id = t.proof_file
			JOIN fee_files g ON g.id <> f.id AND g.sha256 = f.sha256 OR g.id = f.id JOIN tg_topups o ON o.proof_file = g.id
			WHERE t.`+shotCounts+` AND o.`+shotCounts+`
		UNION ALL SELECT t.id, t.proof_file, 'top-up ' || o.id FROM tgc_topups t JOIN fee_files f ON f.id = t.proof_file
			JOIN fee_files g ON g.sha256 = f.sha256 JOIN tgc_topups o ON o.proof_file = g.id AND o.id < t.id
			WHERE t.`+shotCounts+` AND o.`+shotCounts+`
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id, file int64
		var other string
		if err := r.Scan(&id, &file, &other); err != nil {
			return err
		}
		fail("W83 top-up %d's photo %d is %s's as well", id, file, other)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a payment back is booked once, at what was sent, with a line in
	// the platform's log; a revoked one is besides taken back once, in full,
	// by a journal that names the first, with its own line; any other is not
	// booked
	err = rowsEach(ctx, q, `SELECT r.id, r.status, COALESCE(r.paid, 0), x.outs, x.sent, x.revokes, x.back, x.named, x.logged, x.unlogged
		FROM tgc_refunds r CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tgc_refund' AND j.idem_key = 'tgc_refund:' || r.id) AS outs,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tgc_refund' AND j.idem_key = 'tgc_refund:' || r.id AND w.kind = 'tgc_out'
					AND w.customer_id = r.customer_id AND w.currency = r.currency), 0) AS sent,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tgc_refund_revoke' AND j.idem_key = 'tgc_refund_revoke:' || r.id) AS revokes,
			-COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tgc_refund_revoke' AND j.idem_key = 'tgc_refund_revoke:' || r.id AND w.kind = 'tgc_out'
					AND w.customer_id = r.customer_id AND w.currency = r.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals v JOIN wallet_journals j ON j.id = v.reverses
				WHERE v.idem_key = 'tgc_refund_revoke:' || r.id AND j.idem_key = 'tgc_refund:' || r.id) AS named,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tgc_refund' AND l.target_id = r.id
				AND l.action = 'tgc.refund_paid') AS logged,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tgc_refund' AND l.target_id = r.id
				AND l.action = 'tgc.refund_revoked') AS unlogged) x
		WHERE x.outs <> CASE WHEN r.status IN ('paid', 'revoked') THEN 1 ELSE 0 END OR x.sent <> COALESCE(r.paid, 0)
			OR x.revokes <> CASE WHEN r.status = 'revoked' THEN 1 ELSE 0 END OR x.named <> x.revokes
			OR x.back <> CASE WHEN r.status = 'revoked' THEN r.paid ELSE 0 END
			OR x.logged <> CASE WHEN r.status IN ('paid', 'revoked') THEN 1 ELSE 0 END
			OR x.unlogged <> CASE WHEN r.status = 'revoked' THEN 1 ELSE 0 END
			OR r.paid > r.amount
		ORDER BY r.id`, nil, func(r pgx.Rows) error {
		var id, paid, outs, sent, revokes, back, named, logged, unlogged int64
		var status string
		if err := r.Scan(&id, &status, &paid, &outs, &sent, &revokes, &back, &named, &logged, &unlogged); err != nil {
			return err
		}
		fail("W83 payment back %d (%s, paid %d): %d tgc_refund of %d, %d tgc_refund_revoke of %d (%d naming it), %d lines in the platform's log, %d of taking it back",
			id, status, paid, outs, sent, revokes, back, named, logged, unlogged)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... and goes to the account of the person's top-up of the currency
	// confirmed last when it was asked (standing then), never elsewhere
	err = rowsEach(ctx, q, `SELECT r.id, r.topup_id, r.payer_tail, COALESCE(t.payer_tail, ''),
			(SELECT o.id FROM tgc_topups o WHERE o.customer_id = r.customer_id AND o.currency = r.currency
				AND o.status IN ('confirmed', 'revoked') AND o.decided_at <= r.created_at AND (o.revoked_at IS NULL OR o.revoked_at > r.created_at)
				ORDER BY o.decided_at DESC, o.id DESC LIMIT 1)
		FROM tgc_refunds r LEFT JOIN tgc_topups t ON t.id = r.topup_id AND t.customer_id = r.customer_id AND t.currency = r.currency
		WHERE t.id IS NULL OR r.payer_tail <> t.payer_tail OR r.topup_id IS DISTINCT FROM (SELECT o.id FROM tgc_topups o
				WHERE o.customer_id = r.customer_id AND o.currency = r.currency AND o.status IN ('confirmed', 'revoked')
					AND o.decided_at <= r.created_at AND (o.revoked_at IS NULL OR o.revoked_at > r.created_at)
				ORDER BY o.decided_at DESC, o.id DESC LIMIT 1)
		ORDER BY r.id`, nil, func(r pgx.Rows) error {
		var id, topup int64
		var tail, was string
		var last *int64
		if err := r.Scan(&id, &topup, &tail, &was, &last); err != nil {
			return err
		}
		fail("W83 payment back %d goes to top-up %d's account (…%s, the top-up's …%s); the top-up confirmed last when asked was %v",
			id, topup, tail, was, ptrOr(last))
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... whose transfer still stood when it was paid; none waits to go to
	// one taken back
	err = rowsEach(ctx, q, `SELECT r.id, r.status, t.id FROM tgc_refunds r JOIN tgc_topups t ON t.id = r.topup_id
		WHERE t.status = 'revoked' AND (r.status = 'asked' OR r.status IN ('paid', 'revoked') AND r.decided_at > t.revoked_at) ORDER BY r.id`, nil,
		func(r pgx.Rows) error {
			var id, topup int64
			var status string
			if err := r.Scan(&id, &status, &topup); err != nil {
				return err
			}
			fail("W83 payment back %d (%s) goes to top-up %d's account, which was taken back before", id, status, topup)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// ... a closed account holds nothing but what is asked back for it
	// (TG95): its person can ask for nothing any more
	err = rowsEach(ctx, q, `SELECT w.customer_id, w.currency, w.balance, x.asked FROM wallet_accounts w JOIN customers c ON c.id = w.customer_id
		CROSS JOIN LATERAL (SELECT COALESCE(sum(r.amount), 0)::bigint AS asked FROM tgc_refunds r
			WHERE r.customer_id = w.customer_id AND r.currency = w.currency AND r.status = 'asked') x
		WHERE w.kind = 'tgc_balance' AND c.closed_at IS NOT NULL AND w.balance <> x.asked ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var c, holds, asked int64
		var cur string
		if err := r.Scan(&c, &cur, &holds, &asked); err != nil {
			return err
		}
		fail("W83 the closed account %d's 推广金 (%s) holds %d, %d of it asked back", c, cur, holds, asked)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... no top-up journal nor payment back without its row, and what each
	// book says came in by transfer and went back is what the rows that
	// stand add up to
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind IN ('tgc_pay', 'tgc_pay_revoke')
			AND NOT EXISTS (SELECT 1 FROM tgc_topups p WHERE j.idem_key = j.kind || ':' || p.id)
		UNION ALL SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind IN ('tgc_refund', 'tgc_refund_revoke')
			AND NOT EXISTS (SELECT 1 FROM tgc_refunds r WHERE j.idem_key = j.kind || ':' || r.id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		fail("W83 %s journal %d (%s) is of no top-up or payment back", kind, id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT COALESCE(a.customer_id, t.customer_id, r.customer_id), COALESCE(a.currency, t.currency, r.currency),
			COALESCE(a.paid, 0), COALESCE(t.paid, 0), COALESCE(a.sent, 0), COALESCE(r.sent, 0)
		FROM (SELECT w.customer_id, w.currency, -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_paid'), 0) AS paid,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_out'), 0) AS sent
			FROM wallet_accounts w WHERE w.kind IN ('tgc_paid', 'tgc_out') GROUP BY 1, 2) a
		FULL JOIN (SELECT customer_id, currency, sum(confirmed) AS paid FROM tgc_topups WHERE status = 'confirmed' GROUP BY 1, 2) t
			ON t.customer_id = a.customer_id AND t.currency = a.currency
		FULL JOIN (SELECT customer_id, currency, sum(paid) AS sent FROM tgc_refunds WHERE status = 'paid' GROUP BY 1, 2) r
			ON r.customer_id = COALESCE(a.customer_id, t.customer_id) AND r.currency = COALESCE(a.currency, t.currency)
		WHERE COALESCE(a.paid, 0) <> COALESCE(t.paid, 0) OR COALESCE(a.sent, 0) <> COALESCE(r.sent, 0) ORDER BY 1, 2`, nil,
		func(r pgx.Rows) error {
			var c, paid, topups, sent, refunds int64
			var cur string
			if err := r.Scan(&c, &cur, &paid, &topups, &sent, &refunds); err != nil {
				return err
			}
			fail("W83 person %d's 推广金 (%s): transfers brought in %d, the top-ups that stand %d; paid back %d, the payments back that stand %d",
				c, cur, paid, topups, sent, refunds)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// W84 the rules let a person's 推广金's journals move its accounts only,
	// and no other journal moves them
	err = rowsEach(ctx, q, `SELECT journal_kind, account_kind FROM wallet_journal_rules
		WHERE starts_with(journal_kind, 'tgc_') <> starts_with(account_kind, 'tgc_') ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var jk, ak string
		if err := r.Scan(&jk, &ak); err != nil {
			return err
		}
		fail("W84 the rules let a %s journal move a %s account", jk, ak)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... no journal joins it to another book: not to a merchant's
	// 推广金, its balance, the fees, a store's balances or stored value,
	// another person's
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, count(DISTINCT w.customer_id) FILTER (WHERE starts_with(w.kind, 'tgc_')),
			count(*) FILTER (WHERE NOT starts_with(w.kind, 'tgc_')), j.branch_id IS NOT NULL OR j.merchant_id IS NOT NULL
		FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id JOIN wallet_accounts w ON w.id = g.account_id
		WHERE starts_with(j.kind, 'tgc_') OR j.id IN (SELECT g2.journal_id FROM wallet_postings g2 JOIN wallet_accounts w2 ON w2.id = g2.account_id
			WHERE starts_with(w2.kind, 'tgc_'))
		GROUP BY j.id, j.kind
		HAVING count(DISTINCT w.customer_id) FILTER (WHERE starts_with(w.kind, 'tgc_')) <> 1
			OR count(*) FILTER (WHERE NOT starts_with(w.kind, 'tgc_')) > 0 OR bool_or(j.branch_id IS NOT NULL OR j.merchant_id IS NOT NULL)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id, people, others int64
		var kind string
		var store bool
		if err := r.Scan(&id, &kind, &people, &others, &store); err != nil {
			return err
		}
		fail("W84 %s journal %d moves %d persons' 推广金 and %d other accounts (at a store or merchant: %v)", kind, id, people, others, store)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... whatever the platform did to it says who did it; what takes
	// something back says why and names what it takes back; a click given
	// back says why; the hour's charge is the system's
	err = rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j
		WHERE (j.kind IN ('tgc_pay', 'tgc_pay_revoke', 'tgc_refund', 'tgc_refund_revoke', 'tgc_click_back')
				AND (j.actor_type <> 'admin' OR j.actor_id IS NULL OR (j.kind = 'tgc_click_back' AND j.note = '')
					OR (j.kind IN ('tgc_pay_revoke', 'tgc_refund_revoke') AND (j.note = '' OR j.reverses IS NULL))))
			OR (j.kind = 'tgc_charge' AND j.actor_type <> 'system')
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W84 %s journal %d does not say which administrator did it, or why it takes something back (a charge: not the system's)", kind, id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	more, err := checkTgcClicks(ctx, q)
	return append(bad, more...), err
}

// checkTgcClicks checks the clicks of the people's 推一推 (W81, W82): each
// paid one booked on its hour's tgc_charge an hour after the hour, each
// tgc_charge the sum of its clicks, a click given back after it was booked
// paid back once by a tgc_click_back, each book's tgc_spent what was booked
// less what was given back; a 推一推's day took what its paid clicks add up
// to, and each of them fitted in the day's most, the whole's, its bid and
// its floor.
func checkTgcClicks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W81 a paid click not booked an hour after its hour ended
	err := rowsEach(ctx, q, `SELECT id, customer_id, currency, price, created_at::text FROM tgc_clicks
		WHERE charged AND journal_id IS NULL AND backed_at IS NULL AND created_at < date_trunc('hour', now()) - interval '1 hour'
		ORDER BY id LIMIT 100`, nil, func(r pgx.Rows) error {
		var id, c, price int64
		var cur, at string
		if err := r.Scan(&id, &c, &cur, &price, &at); err != nil {
			return err
		}
		fail("W81 click %d of person %d's 推一推 (%s, %d at %s) was paid for and is not booked", id, c, cur, price, at)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a tgc_charge is of one person, currency and hour (its key), the
	// sum of the clicks it books, every click on it theirs
	err = rowsEach(ctx, q, `SELECT j.id, j.idem_key, -COALESCE((SELECT sum(g.amount) FROM wallet_postings g JOIN wallet_accounts w ON w.id = g.account_id
				WHERE g.journal_id = j.id AND w.kind = 'tgc_balance'), 0),
			COALESCE(x.n, 0), COALESCE(x.sum, 0), COALESCE(x.odd, 0)
		FROM wallet_journals j LEFT JOIN LATERAL (SELECT count(*) AS n, sum(c.price) AS sum,
				count(*) FILTER (WHERE NOT c.charged OR `+tgChargeBase+` <> 'tgc_charge:' || c.customer_id || ':' || c.currency || ':'
					|| to_char(date_trunc('hour', c.created_at) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24')) AS odd
			FROM tgc_clicks c WHERE c.journal_id = j.id) x ON true
		WHERE j.kind = 'tgc_charge' AND (COALESCE(x.n, 0) = 0 OR COALESCE(x.odd, 0) > 0 OR COALESCE(x.sum, 0) <> -COALESCE((SELECT sum(g.amount)
				FROM wallet_postings g JOIN wallet_accounts w ON w.id = g.account_id WHERE g.journal_id = j.id AND w.kind = 'tgc_balance'), 0))
		ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id, booked, n, sum, odd int64
		var key string
		if err := r.Scan(&id, &key, &booked, &n, &sum, &odd); err != nil {
			return err
		}
		fail("W81 tgc_charge journal %d (%s) takes %d; the clicks on it: %d of %d, %d not of its person, currency or hour", id, key, booked, n, sum, odd)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... given back once booked: one tgc_click_back of its price; before:
	// none; no tgc_click_back without its click
	err = rowsEach(ctx, q, `SELECT c.id, c.price, c.journal_id IS NOT NULL, c.back_journal_id, x.n, x.back
		FROM tgc_clicks c CROSS JOIN LATERAL (SELECT count(DISTINCT j.id) AS n, COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'tgc_balance'), 0) AS back
			FROM wallet_journals j LEFT JOIN wallet_postings g ON g.journal_id = j.id LEFT JOIN wallet_accounts w ON w.id = g.account_id
			WHERE j.kind = 'tgc_click_back' AND j.idem_key = 'tgc_click_back:' || c.id) x
		WHERE (c.backed_at IS NOT NULL OR x.n > 0)
			AND ((c.journal_id IS NOT NULL AND c.backed_at IS NOT NULL) <> (c.back_journal_id IS NOT NULL)
				OR (c.back_journal_id IS NOT NULL AND (x.n <> 1 OR x.back <> c.price OR c.back_journal_id <> (SELECT j.id FROM wallet_journals j
					WHERE j.idem_key = 'tgc_click_back:' || c.id)))
				OR (c.back_journal_id IS NULL AND x.n > 0))
		ORDER BY c.id`, nil, func(r pgx.Rows) error {
		var id, price, n, back int64
		var booked bool
		var bj *int64
		if err := r.Scan(&id, &price, &booked, &bj, &n, &back); err != nil {
			return err
		}
		fail("W81 click %d of %d (booked %v) given back: its journal %v, %d tgc_click_back of %d", id, price, booked, ptrOr(bj), n, back)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT j.id, j.idem_key FROM wallet_journals j WHERE j.kind = 'tgc_click_back'
			AND NOT EXISTS (SELECT 1 FROM tgc_clicks c WHERE c.back_journal_id = j.id AND j.idem_key = 'tgc_click_back:' || c.id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var key string
		if err := r.Scan(&id, &key); err != nil {
			return err
		}
		fail("W81 tgc_click_back journal %d (%s) is of no click given back", id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... each book's tgc_spent is what was booked less what was given
	// back; what is not booked yet fits in what it holds
	err = rowsEach(ctx, q, `SELECT COALESCE(a.customer_id, c.customer_id), COALESCE(a.currency, c.currency), COALESCE(a.spent, 0),
			COALESCE(c.booked, 0) - COALESCE(c.back, 0), COALESCE(a.bal, 0), COALESCE(c.pending, 0)
		FROM (SELECT w.customer_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_spent'), 0) AS spent,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_balance'), 0) AS bal
			FROM wallet_accounts w WHERE w.kind IN ('tgc_spent', 'tgc_balance') GROUP BY 1, 2) a
		FULL JOIN (SELECT customer_id, currency, sum(price) FILTER (WHERE journal_id IS NOT NULL) AS booked,
				sum(price) FILTER (WHERE back_journal_id IS NOT NULL) AS back,
				sum(price) FILTER (WHERE journal_id IS NULL AND backed_at IS NULL) AS pending
			FROM tgc_clicks WHERE charged GROUP BY 1, 2) c ON c.customer_id = a.customer_id AND c.currency = a.currency
		WHERE COALESCE(a.spent, 0) <> COALESCE(c.booked, 0) - COALESCE(c.back, 0) OR COALESCE(a.bal, 0) < COALESCE(c.pending, 0)
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var c, spent, clicks, bal, pending int64
		var cur string
		if err := r.Scan(&c, &cur, &spent, &clicks, &bal, &pending); err != nil {
			return err
		}
		fail("W81 person %d's 推广金 (%s): spent %d, the booked clicks less those given back %d; holds %d, clicks not booked yet %d",
			c, cur, spent, clicks, bal, pending)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W82 a 推一推's day took what its paid clicks add up to
	err = rowsEach(ctx, q, `SELECT COALESCE(d.boost_id, c.boost_id), COALESCE(d.day, c.day)::text, COALESCE(d.spent, 0), COALESCE(c.sum, 0),
			COALESCE(d.clicks, 0), COALESCE(c.n, 0)
		FROM tgc_day_spend d FULL JOIN (SELECT boost_id, day, sum(price) AS sum, count(*) AS n FROM tgc_clicks WHERE charged GROUP BY 1, 2) c
			ON c.boost_id = d.boost_id AND c.day = d.day
		WHERE COALESCE(d.spent, 0) <> COALESCE(c.sum, 0) OR COALESCE(d.clicks, 0) <> COALESCE(c.n, 0) ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var boost, spent, sum, n, clicks int64
		var day string
		if err := r.Scan(&boost, &day, &spent, &sum, &clicks, &n); err != nil {
			return err
		}
		fail("W82 推一推 %d on %s: the day says it took %d in %d clicks, its paid clicks are %d in %d", boost, day, spent, clicks, sum, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... each paid click: of its 推一推's person and listing, at most its
	// bid and at least its floor; what the day and the whole took before
	// it are the clicks before it; within the day's most and the whole's as
	// the 推一推 says them now (a change to the most a day keeps the clicks
	// before it: the most the click says is never above the whole)
	err = rowsEach(ctx, q, `SELECT c.id, c.boost_id, c.day::text, c.price, c.bid, c.floor, c.budget, c.spent_before, c.total, c.total_before,
			c.spent_before <> COALESCE(sum(c.price) OVER (PARTITION BY c.boost_id, c.day ORDER BY c.id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0),
			c.total_before <> COALESCE(sum(c.price) OVER (PARTITION BY c.boost_id ORDER BY c.id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0),
			c.customer_id <> b.customer_id OR c.target_kind <> b.target_kind OR c.target_id <> b.target_id OR c.currency <> b.currency
				OR c.total <> c.budget * b.days OR c.total < 0
		FROM tgc_clicks c JOIN tg_boosts b ON b.id = c.boost_id WHERE c.charged ORDER BY c.id`, nil, func(r pgx.Rows) error {
		var id, boost, price, bid, floor, budget, before, total, totalBefore int64
		var day string
		var oddDay, oddAll, oddOf bool
		if err := r.Scan(&id, &boost, &day, &price, &bid, &floor, &budget, &before, &total, &totalBefore, &oddDay, &oddAll, &oddOf); err != nil {
			return err
		}
		if price > bid || price < floor || before+price > budget || totalBefore+price > total || oddDay || oddAll || oddOf {
			fail("W82 click %d of 推一推 %d on %s: %d (bid %d, floor %d), the day %d + it of %d, the whole %d + it of %d; before it: the day's %v, the whole's %v; not its 推一推's %v",
				id, boost, day, price, bid, floor, before, budget, totalBefore, total, !oddDay, !oddAll, oddOf)
		}
		return nil
	})
	return bad, err
}
