package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// subsidyWantSQL: order o is one whose platform coupons are in its
// merchant's balance by the order's own journal (W70): completed, not a
// delivery platform's, with something from the platform, and not of a month
// whose statement went in whole before (00401).
// (COALESCE: an order of goods has no service_status, and "not delivered OR
// NULL" is NULL.)
const subsidyWantSQL = `COALESCE(o.platform_subsidy > 0 AND o.order_type <> 'platform' AND ` + orderDoneSQL + ` AND o.subsidy_statement_id IS NULL, false)`

// subsidyJournalSQL: what the order's own mb_coupon journal put into its
// merchant's balance, and how many such journals there are.
const subsidyJournalSQL = `(SELECT count(DISTINCT j.id) AS n,
		COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'mb_balance' AND w.merchant_id = b.merchant_id AND w.currency = o.currency), 0) AS posted
	FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id JOIN wallet_accounts w ON w.id = g.account_id
	WHERE j.kind = 'mb_coupon' AND j.idem_key = 'mb_coupon:o' || o.id AND j.order_id = o.id)`

// checkOrderSubsidy checks one order against its merchant's balance (W70):
// what the platform's coupons took off a completed order is in the balance
// once, by the order's own journal, at that amount; nothing of an order not
// completed, of a delivery platform's, or of one whose month's statement
// went in whole before. And what its refunds by dish left of that (BT1) is
// what came back out, refund by refund (W72).
func checkOrderSubsidy(ctx context.Context, q Querier, orderID int64) ([]string, error) {
	p := orderProblems{}
	err := checkOrdersSubsidy(ctx, q, []int64{orderID}, p)
	return p[orderID], err
}

// checkOrdersSubsidy is checkOrderSubsidy for many orders at once.
func checkOrdersSubsidy(ctx context.Context, q Querier, ids []int64, bad orderProblems) error {
	var touched []int64
	err := rowsEach(ctx, q, `SELECT o.id, o.platform_subsidy, COALESCE(o.subsidy_booked, 0), `+subsidyWantSQL+`, x.n, x.posted,
			EXISTS (SELECT 1 FROM order_subsidy_returns r WHERE r.order_id = o.id)
				OR EXISTS (SELECT 1 FROM wallet_journals j WHERE j.kind = 'mb_coupon_back' AND j.order_id = o.id)
		FROM orders o JOIN branches b ON b.id = o.branch_id CROSS JOIN LATERAL `+subsidyJournalSQL+` x WHERE o.id = ANY($1)`,
		[]any{ids}, func(r pgx.Rows) error {
			var id, subsidy, is, n, posted int64
			var want, back bool
			if err := r.Scan(&id, &subsidy, &is, &want, &n, &posted, &back); err != nil {
				return err
			}
			var should int64
			if want {
				should = subsidy
			}
			if is != should || posted != should || n != min(should, 1) {
				bad.fail(id, "W70 the platform's coupons took %d off the order (in the merchant's balance as it is completed: %v): the order says %d is there, %d mb_coupon of %d",
					subsidy, want, is, n, posted)
			}
			if subsidy != 0 || back {
				touched = append(touched, id)
			}
			return nil
		})
	if err != nil || len(touched) == 0 {
		return err
	}
	// BT1, W72 what its refunds left of them, and what came back out
	return rowsEach(ctx, q, subsidyReturnsSQL+` WHERE o.id = ANY($1)`, []any{touched}, func(r pgx.Rows) error {
		f, err := scanSubsidyReturns(r)
		if err != nil {
			return err
		}
		for _, p := range f.problems() {
			bad.fail(f.order, "%s", p)
		}
		return nil
	})
}

// orderEmptiedSQL says of an order o that refunds gave back every dish
// bought on it (as refundEmptiesOrder says of the refund that does it).
const orderEmptiedSQL = `(EXISTS (SELECT 1 FROM order_refunds f WHERE f.order_id = o.id)
	AND NOT EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id AND i.prep_status <> 'cancelled' AND NOT i.is_gift
		AND i.qty > COALESCE((SELECT sum((l->>'qty')::int) FROM order_refunds f, jsonb_array_elements(f.lines) l
			WHERE f.order_id = o.id AND (l->>'item_id')::bigint = i.id), 0)))`

// subsidyKeptSQL is what the platform's coupons still pay the merchant for
// an order o after its refunds (orderSubsidyNow).
const subsidyKeptSQL = `COALESCE((SELECT r.subsidy_after FROM order_subsidy_returns r WHERE r.order_id = o.id
	ORDER BY r.refund_id DESC LIMIT 1), o.platform_subsidy)`

// subsidyReturnsSQL reads, for an order o, what its refunds by dish left of
// the platform's coupons on it (order_subsidy_returns) beside what the
// order and the books say (BT1, W72).
const subsidyReturnsSQL = `SELECT o.id, o.platform_subsidy, o.order_type = 'platform',
		o.subsidy_booked IS NOT NULL OR o.subsidy_statement_id IS NOT NULL,
		x.n, x.chained, x.own, x.kept, x.booked, x.back, e.emptied, j.n, j.posted, j.stray
	FROM orders o JOIN branches b ON b.id = o.branch_id
	CROSS JOIN LATERAL (SELECT count(*) AS n, COALESCE(bool_and(r.subsidy_before = r.was), true) AS chained,
			COALESCE(bool_and(r.own), true) AS own,
			COALESCE((array_agg(r.subsidy_after ORDER BY r.refund_id DESC))[1], o.platform_subsidy) AS kept,
			count(*) FILTER (WHERE r.booked_at IS NOT NULL) AS booked,
			COALESCE(sum(r.subsidy_before - r.subsidy_after) FILTER (WHERE r.booked_at IS NOT NULL), 0) AS back
		FROM (SELECT r.refund_id, r.subsidy_before, r.subsidy_after, r.booked_at,
				COALESCE(lag(r.subsidy_after) OVER (ORDER BY r.refund_id), o.platform_subsidy) AS was,
				EXISTS (SELECT 1 FROM order_refunds f WHERE f.id = r.refund_id AND f.order_id = o.id) AS own
			FROM order_subsidy_returns r WHERE r.order_id = o.id) r) x
	CROSS JOIN LATERAL (SELECT ` + orderEmptiedSQL + ` AS emptied) e
	CROSS JOIN LATERAL (SELECT count(*) AS n, COALESCE(sum(p.took), 0) AS posted,
			count(*) FILTER (WHERE p.took <> p.back OR NOT EXISTS (SELECT 1 FROM order_subsidy_returns r
				WHERE r.order_id = o.id AND r.refund_id = p.refund_id AND r.booked_at IS NOT NULL
					AND p.idem_key = 'mb_coupon_back:' || r.refund_id AND p.took = r.subsidy_before - r.subsidy_after)) AS stray
		FROM (SELECT j.id, j.refund_id, j.idem_key,
				-COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'mb_balance' AND w.merchant_id = b.merchant_id AND w.currency = o.currency), 0) AS took,
				COALESCE(sum(g.amount) FILTER (WHERE w.kind = 'mb_back' AND w.merchant_id = b.merchant_id AND w.currency = o.currency), 0) AS back
			FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id JOIN wallet_accounts w ON w.id = g.account_id
			WHERE j.kind = 'mb_coupon_back' AND j.order_id = o.id GROUP BY j.id) p) j`

// subsidyReturns is one order's row of subsidyReturnsSQL.
type subsidyReturns struct {
	order, subsidy  int64
	platform, in    bool // a delivery platform's order; its coupons are in the merchant's balance
	rows            int64
	chained, own    bool // each row begins where the one before ended, the first at the order's amount; each is of a refund of the order
	kept            int64
	booked, back    int64 // the rows that left the balance, and what they took
	emptied         bool  // every dish of the order was given back
	journals        int64
	posted, strayed int64
}

func scanSubsidyReturns(r pgx.Rows) (*subsidyReturns, error) {
	var f subsidyReturns
	err := r.Scan(&f.order, &f.subsidy, &f.platform, &f.in, &f.rows, &f.chained, &f.own, &f.kept, &f.booked, &f.back, &f.emptied,
		&f.journals, &f.posted, &f.strayed)
	return &f, err
}

// problems is what is wrong with what the order's refunds left of the
// platform's coupons (BT1) and with what came back out of the merchant's
// balance for it (W72); nothing on a sound order.
func (f *subsidyReturns) problems() []string {
	var bad []string
	fail := func(s string, v ...any) { bad = append(bad, fmt.Sprintf(s, v...)) }
	if (f.platform || f.subsidy == 0) && f.rows+f.journals > 0 {
		fail("BT1 %d refunds took back platform coupons (%d mb_coupon_back) on an order they took nothing off, or a delivery platform's",
			f.rows, f.journals)
		return bad
	}
	// BT1 the coupons' part only goes down, refund by refund, from what
	// they took off the order; nothing is left of it on an order given
	// back whole
	if !f.chained || !f.own || f.kept > f.subsidy {
		fail("BT1 the platform's coupons took %d off the order; its %d refunds' rows do not go down from there one after the other to %d (each a refund of the order: %v)",
			f.subsidy, f.rows, f.kept, f.own)
	}
	if f.emptied && f.kept > 0 {
		fail("BT1 every dish was given back, and the platform's coupons still pay the merchant %d of %d for the order", f.kept, f.subsidy)
	}
	// W72 what the rows say left the balance is what the books hold, each
	// row by its refund's own journal: all of them once the order's coupons
	// are in the balance, none before
	want := int64(0)
	if f.in {
		want = f.rows
	}
	if f.booked != want {
		fail("W72 %d of the order's %d refunds that took back platform coupons are booked (its coupons are in the merchant's balance: %v)",
			f.booked, f.rows, f.in)
	}
	if f.journals != f.booked || f.posted != f.back || f.strayed > 0 {
		fail("W72 refunds took back %d of the platform's coupons in %d rows; the books hold %d mb_coupon_back of %d (%d not their refund's)",
			f.back, f.booked, f.journals, f.posted, f.strayed)
	}
	return bad
}

// checkMerchantBalances checks the merchants' balances with the platform
// (docs/BALANCE_CHECK.md W66, W70–W72): each book adds up and is what the
// platform's coupons on its completed orders brought in less what refunds
// took back and what was taken out; every such order is booked once, at its
// amount (and a statement from before, which went in whole, once); what a
// refund by dish left the coupons no more to take off came back out once,
// by the refund's own journal; every withdrawal is booked once, as it says,
// out of a balance that held it, and a revoked one taken back once; and
// nothing moved between a balance and the fees but what an administrator
// moved, the same amount in both books (the 推广金's side of a move to it
// is checked with the 推广金, checkTgBooks, W77).
func checkMerchantBalances(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W70 the six accounts add up to 0; what went out and what refunds
	// took back are never below 0, what came in never above. W72 the
	// balance itself is below 0 only by what refunds took back, so never by
	// more than all of it
	err := rowsEach(ctx, q, `SELECT w.merchant_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_balance'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_coupon'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_paid'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_fee'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_back'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_tg'), 0)
		FROM wallet_accounts w WHERE w.kind IN ('mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee', 'mb_back', 'mb_tg') GROUP BY 1, 2
		HAVING sum(w.balance) <> 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_balance'), 0) < -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_back'), 0)
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_coupon'), 0) > 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_paid'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_fee'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_back'), 0) < 0
			OR COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_tg'), 0) < 0
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, bal, in, paid, fee, back, tg int64
		var cur string
		if err := r.Scan(&m, &cur, &bal, &in, &paid, &fee, &back, &tg); err != nil {
			return err
		}
		fail("W70 merchant %d's balance (%s): holds %d, the platform's coupons brought in %d, refunds took back %d, transferred %d, moved to the fees %d, moved to the 推广金 %d",
			m, cur, bal, -in, back, paid, fee, tg)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W72 what refunds took back out of a balance is what their rows say
	err = rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, o.merchant_id), COALESCE(a.currency, o.currency), COALESCE(a.back, 0), COALESCE(o.back, 0)
		FROM (SELECT w.merchant_id, w.currency, sum(w.balance) AS back FROM wallet_accounts w WHERE w.kind = 'mb_back' GROUP BY 1, 2) a
		FULL JOIN (SELECT b.merchant_id, o.currency, sum(r.subsidy_before - r.subsidy_after) AS back
			FROM order_subsidy_returns r JOIN orders o ON o.id = r.order_id JOIN branches b ON b.id = o.branch_id
			WHERE r.booked_at IS NOT NULL GROUP BY 1, 2) o ON o.merchant_id = a.merchant_id AND o.currency = a.currency
		WHERE COALESCE(a.back, 0) <> COALESCE(o.back, 0) ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, back, rows int64
		var cur string
		if err := r.Scan(&m, &cur, &back, &rows); err != nil {
			return err
		}
		fail("W72 merchant %d's balance (%s): refunds took back %d of the platform's coupons; the refunds' rows say %d", m, cur, back, rows)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// BT1, W72 order by order, for the orders the check of the books does
	// not walk (it walks every order a journal is of, checkOrderSubsidy):
	// one a refund took platform coupons back on, or should have, before
	// anything of it was booked
	err = rowsEach(ctx, q, subsidyReturnsSQL+` WHERE o.id IN (SELECT r.order_id FROM order_subsidy_returns r
			UNION SELECT f.order_id FROM order_refunds f JOIN orders c ON c.id = f.order_id
				WHERE c.platform_subsidy > 0 AND c.order_type <> 'platform')
			AND NOT EXISTS (SELECT 1 FROM wallet_journals j WHERE j.order_id = o.id)
		ORDER BY o.id`, nil, func(r pgx.Rows) error {
		f, err := scanSubsidyReturns(r)
		if err != nil {
			return err
		}
		for _, p := range f.problems() {
			fail("order %d: %s", f.order, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W70 what the coupons brought into a balance is what its orders say is
	// there, and the statements that went in whole before (00401)
	err = rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, o.merchant_id), COALESCE(a.currency, o.currency), COALESCE(a.brought, 0),
			COALESCE(o.orders, 0), COALESCE(o.statements, 0)
		FROM (SELECT w.merchant_id, w.currency, -sum(w.balance) AS brought FROM wallet_accounts w WHERE w.kind = 'mb_coupon' GROUP BY 1, 2) a
		FULL JOIN (SELECT u.merchant_id, u.currency, sum(u.orders) AS orders, sum(u.statements) AS statements
			FROM (SELECT b.merchant_id, o.currency, sum(o.subsidy_booked) AS orders, 0::bigint AS statements
					FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.subsidy_booked IS NOT NULL GROUP BY 1, 2
				UNION ALL SELECT b.merchant_id, s.currency, 0, sum(s.amount)
					FROM platform_settlements s JOIN branches b ON b.id = s.branch_id WHERE s.booked_at IS NOT NULL GROUP BY 1, 2) u
			GROUP BY 1, 2) o ON o.merchant_id = a.merchant_id AND o.currency = a.currency
		WHERE COALESCE(a.brought, 0) <> COALESCE(o.orders, 0) + COALESCE(o.statements, 0) ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, brought, orders, statements int64
		var cur string
		if err := r.Scan(&m, &cur, &brought, &orders, &statements); err != nil {
			return err
		}
		fail("W70 merchant %d's balance (%s): the platform's coupons brought in %d; its orders say %d, the statements booked whole before %d",
			m, cur, brought, orders, statements)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W70 every completed order's coupons are in the balance once, at
	// their amount, and no other order's (the ones that are not are looked
	// at one by one). The orders from before the coupons went in order by
	// order are booked by the worker's round just before this check
	// (bookMerchantBalances).
	var orders []int64
	if err := pgxCollectInt64(ctx, q, &orders, `SELECT o.id FROM orders o JOIN branches b ON b.id = o.branch_id
		CROSS JOIN LATERAL `+subsidyJournalSQL+` x
		WHERE (o.platform_subsidy > 0 OR o.subsidy_booked IS NOT NULL)
			AND (COALESCE(o.subsidy_booked, 0) <> CASE WHEN `+subsidyWantSQL+` THEN o.platform_subsidy ELSE 0 END
				OR x.posted <> COALESCE(o.subsidy_booked, 0) OR x.n <> CASE WHEN o.subsidy_booked IS NULL THEN 0 ELSE 1 END)
		ORDER BY 1`); err != nil {
		return nil, err
	}
	odd := orderProblems{}
	if err := checkOrdersSubsidy(ctx, q, orders, odd); err != nil {
		return nil, err
	}
	for _, id := range orders {
		for _, p := range odd[id] {
			fail("order %d: %s", id, p)
		}
	}
	// ... an order marked as of a statement booked whole is of one that was
	err = rowsEach(ctx, q, `SELECT o.id, o.subsidy_statement_id FROM orders o JOIN platform_settlements s ON s.id = o.subsidy_statement_id
		WHERE s.booked_at IS NULL OR s.branch_id <> o.branch_id OR s.currency <> o.currency ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id, st int64
		if err := r.Scan(&id, &st); err != nil {
			return err
		}
		fail("W70 order %d is marked as of coupon statement %d, which did not go into the balance whole or is not its store's", id, st)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W70 a statement that went in whole before is in its merchant's
	// balance once, at its amount; every other statement not at all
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
				WHEN d.kind = 'tg' THEN d.note <> '' AND d.tg_note <> '' ELSE d.transfer_ref <> '' END),
			d.status <> 'revoked' OR (x.unlogged = 1 AND d.revoke_note <> '' AND x.back_by_admin)
		FROM merchant_withdrawals d CROSS JOIN LATERAL (SELECT k.post, k.revoke, k.acct
			FROM (VALUES ('payout', 'mb_payout', 'mb_payout_revoke', 'mb_paid'), ('fee', 'mb_to_fee', 'mb_to_fee_revoke', 'mb_fee'),
					('tg', 'mb_to_tg', 'mb_to_tg_revoke', 'mb_tg'))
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
			COALESCE((SELECT bool_and(j.actor_type = 'admin' AND j.actor_id IS NOT NULL AND j.note <> '') FROM wallet_journals j
				WHERE j.idem_key = k.revoke || ':' || d.id), false) AS back_by_admin,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'merchant_withdrawal' AND l.target_id = d.id
				AND l.action = 'mb.withdrawn') AS logged,
			(SELECT count(*) FROM admin_audit_logs l WHERE l.target_type = 'merchant_withdrawal' AND l.target_id = d.id
				AND l.action = 'mb.revoked') AS unlogged) x
		WHERE x.posts <> CASE WHEN d.booked_at IS NOT NULL THEN 1 ELSE 0 END
			OR x.posted <> CASE WHEN d.booked_at IS NOT NULL THEN d.amount ELSE 0 END
			OR x.revokes <> CASE WHEN d.status = 'revoked' THEN 1 ELSE 0 END OR x.named <> x.revokes
			OR x.back <> CASE WHEN d.status = 'revoked' THEN -d.amount ELSE 0 END
			OR NOT (d.carried OR (x.by_admin AND x.logged = 1 AND CASE WHEN d.kind = 'fee' THEN d.note <> '' AND d.fee_note <> ''
				WHEN d.kind = 'tg' THEN d.note <> '' AND d.tg_note <> '' ELSE d.transfer_ref <> '' END))
			OR NOT (d.status <> 'revoked' OR (x.unlogged = 1 AND d.revoke_note <> '' AND x.back_by_admin))
		ORDER BY d.id`, nil, func(r pgx.Rows) error {
		var id, amount, posts, posted, revokes, back, named int64
		var kind, status string
		var booked, said, unsaid bool
		if err := r.Scan(&id, &kind, &status, &amount, &booked, &posts, &posted, &revokes, &back, &named, &said, &unsaid); err != nil {
			return err
		}
		fail("W71 withdrawal %d (%s, %s, %d, booked %v): booked by %d journals of %d, taken back by %d of %d (%d naming it); said how and by an administrator, and logged once: %v; its taking back said why, by an administrator, and logged once: %v",
			id, kind, status, amount, booked, posts, posted, revokes, back, named, said, unsaid)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... one transfer to a merchant is one payout that stands (MB_REF_USED)
	err = rowsEach(ctx, q, `SELECT d.merchant_id, d.currency, upper(btrim(d.transfer_ref)), array_agg(d.id ORDER BY d.id)::text
		FROM merchant_withdrawals d WHERE d.kind = 'payout' AND d.status = 'done' AND NOT d.carried AND d.transfer_ref <> ''
		GROUP BY 1, 2, 3 HAVING count(*) > 1 ORDER BY 1, 2, 3`, nil, func(r pgx.Rows) error {
		var m int64
		var cur, ref, ids string
		if err := r.Scan(&m, &cur, &ref, &ids); err != nil {
			return err
		}
		fail("W71 merchant %d's payouts %s (%s) are of one transfer, %s", m, ids, cur, ref)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key FROM wallet_journals j
		WHERE j.kind IN ('mb_payout', 'mb_payout_revoke', 'mb_to_fee', 'mb_to_fee_revoke', 'mb_to_tg', 'mb_to_tg_revoke') AND NOT EXISTS (
			SELECT 1 FROM merchant_withdrawals d WHERE j.idem_key = j.kind || ':' || d.id
				AND d.kind = CASE WHEN j.kind IN ('mb_payout', 'mb_payout_revoke') THEN 'payout'
					WHEN j.kind IN ('mb_to_tg', 'mb_to_tg_revoke') THEN 'tg' ELSE 'fee' END)
		UNION ALL SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind = 'mb_coupon'
			AND NOT EXISTS (SELECT 1 FROM platform_settlements s WHERE j.idem_key = 'mb_coupon:' || s.id)
			AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.id = j.order_id AND j.idem_key = 'mb_coupon:o' || o.id)
		UNION ALL SELECT j.id, j.kind, j.idem_key FROM wallet_journals j WHERE j.kind = 'mb_coupon_back'
			AND NOT EXISTS (SELECT 1 FROM order_subsidy_returns r WHERE r.refund_id = j.refund_id AND r.order_id = j.order_id
				AND j.idem_key = 'mb_coupon_back:' || r.refund_id)
		ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key); err != nil {
			return err
		}
		switch kind {
		case "mb_coupon":
			fail("W70 mb_coupon journal %d (%s) is of no order and of no coupon statement", id, key)
		case "mb_coupon_back":
			fail("W72 mb_coupon_back journal %d (%s) is of no refund that took platform coupons back", id, key)
		default:
			fail("W71 %s journal %d (%s) is of no withdrawal of its kind", kind, id, key)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// W71 nothing was ever taken out of a balance that did not hold it: a
	// balance is below 0 only by what refunds took back (W72)
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, j.idem_key, g.amount, g.balance_after
		FROM wallet_journals j JOIN wallet_postings g ON g.journal_id = j.id JOIN wallet_accounts w ON w.id = g.account_id
		WHERE j.kind IN ('mb_payout', 'mb_to_fee', 'mb_to_tg') AND w.kind = 'mb_balance' AND g.balance_after < 0 ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id, amount, after int64
		var kind, key string
		if err := r.Scan(&id, &kind, &key, &amount, &after); err != nil {
			return err
		}
		fail("W71 %s journal %d (%s) took %d out of a balance that did not hold it: %d after it", kind, id, key, -amount, after)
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
