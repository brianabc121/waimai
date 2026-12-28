package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// checkTgBooks checks the merchants' 推广金 (docs/BALANCE_CHECK.md W73,
// W76–W78): each book adds up and never went below 0; every top-up the
// platform confirmed is booked once, at what it confirmed, and a photo is of
// one transfer only, here or among the fees' payments; every move out of a
// merchant's balance into it is booked once on this side, at the same
// amount as on the balance's (W71), and nothing else joins it to the
// balance or to the fees; every payment back is booked once; and whatever
// the platform did to it says who, and why when it takes something back,
// with its line in the platform's log.
func checkTgBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W73 the five accounts add up to 0; what it holds and what went out
	// are never below 0, what came in never above
	err := rowsEach(ctx, q, `SELECT w.merchant_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_balance'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_paid'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_from_mb'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_spent'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_out'), 0)
		FROM wallet_accounts w WHERE starts_with(w.kind, 'tg_') GROUP BY 1, 2
		HAVING sum(w.balance) <> 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_balance'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_paid'), 0) > 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_from_mb'), 0) > 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_spent'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_out'), 0) < 0
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, bal, paid, from, spent, out int64
		var cur string
		if err := r.Scan(&m, &cur, &bal, &paid, &from, &spent, &out); err != nil {
			return err
		}
		fail("W73 merchant %d's 推广金 (%s): holds %d, transfers brought in %d, moved in out of its balance %d, spent %d, paid back %d",
			m, cur, bal, -paid, -from, spent, out)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... and was never below 0, not for a moment: paid first, spent after
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, w.merchant_id, w.currency, g.balance_after
		FROM wallet_accounts w JOIN wallet_postings g ON g.account_id = w.id JOIN wallet_journals j ON j.id = g.journal_id
		WHERE w.kind = 'tg_balance' AND g.balance_after < 0 ORDER BY g.id`, nil, func(r pgx.Rows) error {
		var id, m, after int64
		var kind, cur string
		if err := r.Scan(&id, &kind, &m, &cur, &after); err != nil {
			return err
		}
		fail("W73 %s journal %d left merchant %d's 推广金 (%s) at %d", kind, id, m, cur, after)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W76 a confirmed top-up is booked once, at what was confirmed, with a
	// line in the platform's log; a revoked one is besides taken back once,
	// in full, by a journal that names the first, with its own line; any
	// other is not booked
	err = rowsEach(ctx, q, `SELECT p.id, p.status, COALESCE(p.confirmed, 0), x.pays, x.paid, x.revokes, x.back, x.named, x.logged, x.unlogged
		FROM tg_topups p CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tg_pay' AND j.idem_key = 'tg_pay:' || p.id) AS pays,
			-COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tg_pay' AND j.idem_key = 'tg_pay:' || p.id AND w.kind = 'tg_paid'
					AND w.merchant_id = p.merchant_id AND w.currency = p.currency), 0) AS paid,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tg_pay_revoke' AND j.idem_key = 'tg_pay_revoke:' || p.id) AS revokes,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tg_pay_revoke' AND j.idem_key = 'tg_pay_revoke:' || p.id AND w.kind = 'tg_paid'
					AND w.merchant_id = p.merchant_id AND w.currency = p.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals r JOIN wallet_journals j ON j.id = r.reverses
				WHERE r.idem_key = 'tg_pay_revoke:' || p.id AND j.idem_key = 'tg_pay:' || p.id) AS named,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tg_topup' AND l.target_id = p.id
				AND l.action IN ('tg.topup_confirmed', 'tg.receipt')) AS logged,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tg_topup' AND l.target_id = p.id
				AND l.action = 'tg.topup_revoked') AS unlogged) x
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
		fail("W76 top-up %d (%s, confirmed %d): %d tg_pay of %d, %d tg_pay_revoke of %d (%d naming it), %d lines in the platform's log, %d of taking it back",
			id, status, confirmed, pays, paid, revokes, back, named, logged, unlogged)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a photo is the merchant's own, and of one transfer: no two
	// top-ups, no top-up and payment of the fees have it (those taken back
	// or turned down apart: shotCounts)
	err = rowsEach(ctx, q, `SELECT t.id, t.proof_file, 'fee payment ' || p.id FROM tg_topups t JOIN fee_payments p ON p.proof_file = t.proof_file
			WHERE t.`+shotCounts+` AND p.`+shotCounts+`
		UNION ALL SELECT t.id, t.proof_file, 'top-up ' || o.id FROM tg_topups t JOIN tg_topups o ON o.proof_file = t.proof_file AND o.id < t.id
			WHERE t.`+shotCounts+` AND o.`+shotCounts+`
		UNION ALL SELECT t.id, t.proof_file, 'merchant ' || COALESCE(f.merchant_id, 0) FROM tg_topups t JOIN fee_files f ON f.id = t.proof_file
			WHERE f.kind <> 'proof' OR f.merchant_id IS DISTINCT FROM t.merchant_id
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id, file int64
		var other string
		if err := r.Scan(&id, &file, &other); err != nil {
			return err
		}
		fail("W76 top-up %d's photo %d is %s's as well", id, file, other)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W77 a move out of a balance into the 推广金 is booked once on this
	// side, at its amount (the balance's side: W71), and taken back here
	// when it is taken back there
	err = rowsEach(ctx, q, `SELECT d.id, d.status, d.amount, x.ins, x.put, x.revokes, x.took, x.named
		FROM merchant_withdrawals d CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tg_from_mb' AND j.idem_key = 'tg_from_mb:' || d.id) AS ins,
			-COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tg_from_mb' AND j.idem_key = 'tg_from_mb:' || d.id AND w.kind = 'tg_from_mb'
					AND w.merchant_id = d.merchant_id AND w.currency = d.currency), 0) AS put,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tg_from_mb_revoke' AND j.idem_key = 'tg_from_mb_revoke:' || d.id) AS revokes,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tg_from_mb_revoke' AND j.idem_key = 'tg_from_mb_revoke:' || d.id AND w.kind = 'tg_from_mb'
					AND w.merchant_id = d.merchant_id AND w.currency = d.currency), 0) AS took,
			(SELECT count(*) FROM wallet_journals r JOIN wallet_journals j ON j.id = r.reverses
				WHERE r.idem_key = 'tg_from_mb_revoke:' || d.id AND j.idem_key = 'tg_from_mb:' || d.id) AS named) x
		WHERE d.kind = 'tg' AND (x.ins <> 1 OR x.put <> d.amount OR x.revokes <> CASE WHEN d.status = 'revoked' THEN 1 ELSE 0 END
			OR x.named <> x.revokes OR x.took <> CASE WHEN d.status = 'revoked' THEN d.amount ELSE 0 END)
		ORDER BY d.id`, nil, func(r pgx.Rows) error {
		var id, amount, ins, put, revokes, took, named int64
		var status string
		if err := r.Scan(&id, &status, &amount, &ins, &put, &revokes, &took, &named); err != nil {
			return err
		}
		fail("W77 move %d of %d out of a balance into the 推广金 (%s): %d tg_from_mb of %d, %d tg_from_mb_revoke of %d (%d naming it)",
			id, amount, status, ins, put, revokes, took, named)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... and the 推广金 takes nothing in out of a balance but these moves;
	// what each book says came in out of a balance, and each balance says
	// went to the 推广金, is what the moves that stand add up to
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind IN ('tg_from_mb', 'tg_from_mb_revoke')
			AND NOT EXISTS (SELECT 1 FROM merchant_withdrawals d WHERE d.kind = 'tg' AND j.idem_key = j.kind || ':' || d.id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		fail("W77 %s journal %d (%s) is of no move out of a merchant's balance", kind, id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, d.merchant_id), COALESCE(a.currency, d.currency), COALESCE(a.came, 0),
			COALESCE(a.went, 0), COALESCE(d.moved, 0)
		FROM (SELECT w.merchant_id, w.currency, -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_from_mb'), 0) AS came,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_tg'), 0) AS went
			FROM wallet_accounts w WHERE w.kind IN ('tg_from_mb', 'mb_tg') GROUP BY 1, 2) a
		FULL JOIN (SELECT merchant_id, currency, sum(amount) AS moved FROM merchant_withdrawals WHERE kind = 'tg' AND status = 'done'
			GROUP BY 1, 2) d ON d.merchant_id = a.merchant_id AND d.currency = a.currency
		WHERE COALESCE(a.came, 0) <> COALESCE(d.moved, 0) OR COALESCE(a.went, 0) <> COALESCE(d.moved, 0) ORDER BY 1, 2`, nil,
		func(r pgx.Rows) error {
			var m, came, went, moved int64
			var cur string
			if err := r.Scan(&m, &cur, &came, &went, &moved); err != nil {
				return err
			}
			fail("W77 merchant %d (%s): its 推广金 took in %d out of its balance, its balance gave %d, the moves that stand add up to %d",
				m, cur, came, went, moved)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// ... no journal joins the 推广金 to another book: not to the fees, not
	// to the balance (a move writes one journal in each)
	err = rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j
		WHERE j.id IN (SELECT g.journal_id FROM wallet_accounts w JOIN wallet_postings g ON g.account_id = w.id WHERE starts_with(w.kind, 'tg_'))
			AND EXISTS (SELECT 1 FROM wallet_postings g JOIN wallet_accounts w ON w.id = g.account_id WHERE g.journal_id = j.id
				AND NOT starts_with(w.kind, 'tg_'))
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W77 %s journal %d moves the 推广金 and another book at once", kind, id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W78 the rules let the 推广金's journals move its accounts only, and
	// a move into it only the balance's two
	err = rowsEach(ctx, q, `SELECT journal_kind, account_kind FROM wallet_journal_rules
		WHERE starts_with(journal_kind, 'tg_') <> starts_with(account_kind, 'tg_')
			OR (journal_kind IN ('mb_to_tg', 'mb_to_tg_revoke') AND account_kind NOT IN ('mb_balance', 'mb_tg'))
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var jk, ak string
		if err := r.Scan(&jk, &ak); err != nil {
			return err
		}
		fail("W78 the rules let a %s journal move a %s account", jk, ak)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... whatever the platform did to a 推广金 says who did it; what takes
	// something back says why and names what it takes back
	err = rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j
		WHERE j.kind IN ('tg_pay', 'tg_pay_revoke', 'tg_from_mb', 'tg_from_mb_revoke', 'tg_refund', 'tg_refund_revoke')
			AND (j.actor_type <> 'admin' OR j.actor_id IS NULL
				OR (j.kind IN ('tg_pay_revoke', 'tg_from_mb_revoke', 'tg_refund_revoke') AND (j.note = '' OR j.reverses IS NULL)))
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W78 %s journal %d does not say which administrator did it, or why it takes something back", kind, id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a payment back is booked once, at what was sent, with a line in
	// the platform's log; a revoked one is besides taken back once, in full,
	// by a journal that names the first, with its own line; any other is
	// not booked
	err = rowsEach(ctx, q, `SELECT r.id, r.status, COALESCE(r.paid, 0), x.outs, x.sent, x.revokes, x.back, x.named, x.logged, x.unlogged
		FROM tg_refunds r CROSS JOIN LATERAL (SELECT
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tg_refund' AND j.idem_key = 'tg_refund:' || r.id) AS outs,
			COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tg_refund' AND j.idem_key = 'tg_refund:' || r.id AND w.kind = 'tg_out'
					AND w.merchant_id = r.merchant_id AND w.currency = r.currency), 0) AS sent,
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'tg_refund_revoke' AND j.idem_key = 'tg_refund_revoke:' || r.id) AS revokes,
			-COALESCE((SELECT sum(g.amount) FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id
					JOIN wallet_accounts w ON w.id = g.account_id
				WHERE j.kind = 'tg_refund_revoke' AND j.idem_key = 'tg_refund_revoke:' || r.id AND w.kind = 'tg_out'
					AND w.merchant_id = r.merchant_id AND w.currency = r.currency), 0) AS back,
			(SELECT count(*) FROM wallet_journals v JOIN wallet_journals j ON j.id = v.reverses
				WHERE v.idem_key = 'tg_refund_revoke:' || r.id AND j.idem_key = 'tg_refund:' || r.id) AS named,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tg_refund' AND l.target_id = r.id
				AND l.action = 'tg.refund_paid') AS logged,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'tg_refund' AND l.target_id = r.id
				AND l.action = 'tg.refund_revoked') AS unlogged) x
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
		fail("W78 payment back %d (%s, paid %d): %d tg_refund of %d, %d tg_refund_revoke of %d (%d naming it), %d lines in the platform's log, %d of taking it back",
			id, status, paid, outs, sent, revokes, back, named, logged, unlogged)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... no top-up journal nor payment back without its row, and what each
	// book says came in by transfer and went back is what the rows that
	// stand add up to
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind IN ('tg_pay', 'tg_pay_revoke')
			AND NOT EXISTS (SELECT 1 FROM tg_topups p WHERE j.idem_key = j.kind || ':' || p.id)
		UNION ALL SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind IN ('tg_refund', 'tg_refund_revoke')
			AND NOT EXISTS (SELECT 1 FROM tg_refunds r WHERE j.idem_key = j.kind || ':' || r.id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		fail("W78 %s journal %d (%s) is of no top-up or payment back", kind, id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, t.merchant_id, r.merchant_id), COALESCE(a.currency, t.currency, r.currency),
			COALESCE(a.paid, 0), COALESCE(t.paid, 0), COALESCE(a.sent, 0), COALESCE(r.sent, 0)
		FROM (SELECT w.merchant_id, w.currency, -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_paid'), 0) AS paid,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_out'), 0) AS sent
			FROM wallet_accounts w WHERE w.kind IN ('tg_paid', 'tg_out') GROUP BY 1, 2) a
		FULL JOIN (SELECT merchant_id, currency, sum(confirmed) AS paid FROM tg_topups WHERE status = 'confirmed' GROUP BY 1, 2) t
			ON t.merchant_id = a.merchant_id AND t.currency = a.currency
		FULL JOIN (SELECT merchant_id, currency, sum(paid) AS sent FROM tg_refunds WHERE status = 'paid' GROUP BY 1, 2) r
			ON r.merchant_id = COALESCE(a.merchant_id, t.merchant_id) AND r.currency = COALESCE(a.currency, t.currency)
		WHERE COALESCE(a.paid, 0) <> COALESCE(t.paid, 0) OR COALESCE(a.sent, 0) <> COALESCE(r.sent, 0) ORDER BY 1, 2`, nil,
		func(r pgx.Rows) error {
			var m, paid, topups, sent, refunds int64
			var cur string
			if err := r.Scan(&m, &cur, &paid, &topups, &sent, &refunds); err != nil {
				return err
			}
			fail("W76 merchant %d's 推广金 (%s): transfers brought in %d, the top-ups that stand %d; paid back %d, the payments back that stand %d",
				m, cur, paid, topups, sent, refunds)
			return nil
		})
	if err != nil {
		return nil, err
	}
	more, err := checkTgClicks(ctx, q)
	return append(bad, more...), err
}

// checkTgClicks checks the clicks on ads against the 推广金 (W74, W75): each
// paid click is booked on one tg_charge of its merchant, currency and hour,
// or is of the last hour and not booked yet, or was given back before it
// was; each tg_charge is the sum of its clicks, each tg_click_back its
// click's price; what the clicks spent is what the books say; and no day
// of a plan took more than its budget, no click more than its bid or less
// than its floor.
func checkTgClicks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W74 a paid click not booked an hour after its hour ended
	err := rowsEach(ctx, q, `SELECT id, merchant_id, currency, price, created_at::text FROM tg_clicks
		WHERE charged AND journal_id IS NULL AND backed_at IS NULL AND created_at < date_trunc('hour', now()) - interval '1 hour'
		ORDER BY id LIMIT 100`, nil, func(r pgx.Rows) error {
		var id, m, price int64
		var cur, at string
		if err := r.Scan(&id, &m, &cur, &price, &at); err != nil {
			return err
		}
		fail("W74 click %d of merchant %d (%s, %d at %s) was paid for and is not booked", id, m, cur, price, at)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a tg_charge is of one merchant, currency and hour (its key; a
	// second of the hour, for clicks that came in late, ends in :2), the
	// sum of the clicks it books; every click on it is of them
	err = rowsEach(ctx, q, `SELECT j.id, j.idem_key, -COALESCE((SELECT sum(g.amount) FROM wallet_postings g JOIN wallet_accounts w ON w.id = g.account_id
				WHERE g.journal_id = j.id AND w.kind = 'tg_balance'), 0),
			COALESCE(x.n, 0), COALESCE(x.sum, 0), COALESCE(x.odd, 0)
		FROM wallet_journals j LEFT JOIN LATERAL (SELECT count(*) AS n, sum(c.price) AS sum,
				count(*) FILTER (WHERE NOT c.charged OR `+tgChargeBase+` <> 'tg_charge:' || c.merchant_id || ':' || c.currency || ':'
					|| to_char(date_trunc('hour', c.created_at) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24')) AS odd
			FROM tg_clicks c WHERE c.journal_id = j.id) x ON true
		WHERE j.kind = 'tg_charge' AND (COALESCE(x.n, 0) = 0 OR COALESCE(x.odd, 0) > 0 OR COALESCE(x.sum, 0) <> -COALESCE((SELECT sum(g.amount)
				FROM wallet_postings g JOIN wallet_accounts w ON w.id = g.account_id WHERE g.journal_id = j.id AND w.kind = 'tg_balance'), 0))
		ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id, booked, n, sum, odd int64
		var key string
		if err := r.Scan(&id, &key, &booked, &n, &sum, &odd); err != nil {
			return err
		}
		fail("W74 tg_charge journal %d (%s) takes %d; the clicks on it: %d of %d, %d not of its merchant, currency or hour", id, key, booked, n, sum, odd)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... a click given back after it was booked is paid back once, in
	// full, by a tg_click_back of the platform with why; one given back
	// before has none; no tg_click_back without its click
	err = rowsEach(ctx, q, `SELECT c.id, c.price, c.journal_id IS NOT NULL, c.back_journal_id, x.n, x.back
		FROM tg_clicks c CROSS JOIN LATERAL (SELECT count(DISTINCT j.id) AS n, COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'tg_balance'), 0) AS back
			FROM wallet_journals j LEFT JOIN wallet_postings g ON g.journal_id = j.id LEFT JOIN wallet_accounts w ON w.id = g.account_id
			WHERE j.kind = 'tg_click_back' AND j.idem_key = 'tg_click_back:' || c.id) x
		WHERE c.backed_at IS NOT NULL OR x.n > 0
		GROUP BY c.id, c.price, c.journal_id, c.back_journal_id, x.n, x.back
		HAVING (c.journal_id IS NOT NULL AND c.backed_at IS NOT NULL) <> (c.back_journal_id IS NOT NULL)
			OR (c.back_journal_id IS NOT NULL AND (x.back <> c.price OR c.back_journal_id <> (SELECT j.id FROM wallet_journals j
				WHERE j.idem_key = 'tg_click_back:' || c.id)))
			OR (c.back_journal_id IS NULL AND x.n > 0)
		ORDER BY c.id`, nil, func(r pgx.Rows) error {
		var id, price, n, back int64
		var booked bool
		var bj *int64
		if err := r.Scan(&id, &price, &booked, &bj, &n, &back); err != nil {
			return err
		}
		fail("W74 click %d of %d (booked %v) given back: its journal %v, %d tg_click_back of %d", id, price, booked, ptrOr(bj), n, back)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT j.id, j.idem_key FROM wallet_journals j WHERE j.kind = 'tg_click_back'
			AND (NOT EXISTS (SELECT 1 FROM tg_clicks c WHERE c.back_journal_id = j.id AND j.idem_key = 'tg_click_back:' || c.id)
				OR j.actor_type <> 'admin' OR j.actor_id IS NULL OR j.note = '')
		UNION ALL SELECT j.id, j.idem_key FROM wallet_journals j WHERE j.kind = 'tg_charge' AND j.actor_type <> 'system'
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var key string
		if err := r.Scan(&id, &key); err != nil {
			return err
		}
		fail("W78 journal %d (%s) is of no click given back by an administrator with why, or a tg_charge not of the system", id, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... what each book says the clicks spent is what was booked of them,
	// less what was given back; and what is not booked yet fits in it
	err = rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, c.merchant_id), COALESCE(a.currency, c.currency), COALESCE(a.spent, 0),
			COALESCE(c.booked, 0) - COALESCE(c.back, 0), COALESCE(a.bal, 0), COALESCE(c.pending, 0)
		FROM (SELECT w.merchant_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_spent'), 0) AS spent,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_balance'), 0) AS bal
			FROM wallet_accounts w WHERE w.kind IN ('tg_spent', 'tg_balance') GROUP BY 1, 2) a
		FULL JOIN (SELECT merchant_id, currency, sum(price) FILTER (WHERE journal_id IS NOT NULL) AS booked,
				sum(price) FILTER (WHERE back_journal_id IS NOT NULL) AS back,
				sum(price) FILTER (WHERE charged AND journal_id IS NULL AND backed_at IS NULL) AS pending
			FROM tg_clicks WHERE charged GROUP BY 1, 2) c ON c.merchant_id = a.merchant_id AND c.currency = a.currency
		WHERE COALESCE(a.spent, 0) <> COALESCE(c.booked, 0) - COALESCE(c.back, 0) OR COALESCE(a.bal, 0) < COALESCE(c.pending, 0)
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, spent, clicks, bal, pending int64
		var cur string
		if err := r.Scan(&m, &cur, &spent, &clicks, &bal, &pending); err != nil {
			return err
		}
		fail("W74 merchant %d's 推广金 (%s): spent %d, the booked clicks less those given back %d; holds %d, clicks not booked yet %d",
			m, cur, spent, clicks, bal, pending)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W75 a day of a plan took what its paid clicks add up to, and each of
	// them fitted in the day's budget, its bid and its floor
	err = rowsEach(ctx, q, `SELECT COALESCE(d.plan_id, c.plan_id), COALESCE(d.day, c.day)::text, COALESCE(d.spent, 0), COALESCE(c.sum, 0),
			COALESCE(d.clicks, 0), COALESCE(c.n, 0)
		FROM tg_day_spend d FULL JOIN (SELECT plan_id, day, sum(price) AS sum, count(*) AS n FROM tg_clicks WHERE charged GROUP BY 1, 2) c
			ON c.plan_id = d.plan_id AND c.day = d.day
		WHERE COALESCE(d.spent, 0) <> COALESCE(c.sum, 0) OR COALESCE(d.clicks, 0) <> COALESCE(c.n, 0) ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var plan, spent, sum, n, clicks int64
		var day string
		if err := r.Scan(&plan, &day, &spent, &sum, &clicks, &n); err != nil {
			return err
		}
		fail("W75 plan %d on %s: the day says it took %d in %d clicks, its paid clicks are %d in %d", plan, day, spent, clicks, sum, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT id, plan_id, day::text, price, bid, floor, budget, spent_before,
			spent_before <> COALESCE(sum(price) OVER (PARTITION BY plan_id, day ORDER BY id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0)
		FROM tg_clicks WHERE charged ORDER BY id`, nil, func(r pgx.Rows) error {
		var id, plan, price, bid, floor, budget, before int64
		var day string
		var odd bool
		if err := r.Scan(&id, &plan, &day, &price, &bid, &floor, &budget, &before, &odd); err != nil {
			return err
		}
		if odd || price > bid || price < floor || before+price > budget {
			fail("W75 click %d of plan %d on %s: %d with %d taken before (the clicks before it say otherwise: %v), budget %d, bid %d, floor %d",
				id, plan, day, price, before, odd, budget, bid, floor)
		}
		return nil
	})
	return bad, err
}
