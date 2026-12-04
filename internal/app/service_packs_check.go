package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The session cards' rules (docs/BALANCE_CHECK.md W21–W25), checked with the
// rest of the books by make balance-check, cmd/pricecheck and every night.

// checkOrderPacks checks W22 on one order: what cards paid adds up from the
// uses, the books took it from the cards, and what refunds gave back to the
// cards is what the uses given back had paid.
func checkOrderPacks(ctx context.Context, q Querier, orderID int64) []string {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var paid, prin, disc, usesV, usesP, usesD, bookP, bookD, bookS int64
	var refundPart, backV, backP, backD, rbookP, rbookD, rbookS int64
	var strays int
	err := q.QueryRow(ctx, `SELECT o.pack_paid, o.pack_principal_paid, o.pack_discount_paid,
		COALESCE((SELECT sum(u.value) FROM pack_uses u WHERE u.order_id = o.id), 0),
		COALESCE((SELECT sum(u.principal) FROM pack_uses u WHERE u.order_id = o.id), 0),
		COALESCE((SELECT sum(u.discount) FROM pack_uses u WHERE u.order_id = o.id), 0),
		-COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id = o.id AND j.kind = 'pack_use' AND w.kind = 'pack_principal'), 0),
		-COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id = o.id AND j.kind = 'pack_use' AND w.kind = 'store_pack_discount'), 0),
		COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id = o.id AND j.kind = 'pack_use' AND w.kind = 'store_pack_sales'), 0),
		COALESCE((SELECT sum(r.pack_part) FROM order_refunds r WHERE r.order_id = o.id), 0),
		COALESCE((SELECT sum(u.value) FROM pack_uses u WHERE u.order_id = o.id AND u.returned_at IS NOT NULL), 0),
		COALESCE((SELECT sum(u.principal) FROM pack_uses u WHERE u.order_id = o.id AND u.returned_at IS NOT NULL), 0),
		COALESCE((SELECT sum(u.discount) FROM pack_uses u WHERE u.order_id = o.id AND u.returned_at IS NOT NULL), 0),
		COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id = o.id AND j.kind = 'pack_return' AND w.kind = 'pack_principal'), 0),
		COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id = o.id AND j.kind = 'pack_return' AND w.kind = 'store_pack_discount'), 0),
		-COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id = o.id AND j.kind = 'pack_return' AND w.kind = 'store_pack_sales'), 0),
		(SELECT count(*)::int FROM pack_uses u JOIN order_items i ON i.id = u.order_item_id
			WHERE u.order_id = o.id AND (i.order_id <> o.id OR i.line_kind <> 'service' OR i.qty <> 1))
		FROM orders o WHERE o.id = $1`, orderID).Scan(&paid, &prin, &disc, &usesV, &usesP, &usesD, &bookP, &bookD, &bookS,
		&refundPart, &backV, &backP, &backD, &rbookP, &rbookD, &rbookS, &strays)
	if err != nil {
		return []string{"W22 read: " + err.Error()}
	}
	if paid != usesV || prin != usesP || disc != usesD {
		fail("W22 cards paid %d (%d + %d), the uses add up to %d (%d + %d)", paid, prin, disc, usesV, usesP, usesD)
	}
	if bookP != prin || bookD != disc || bookS != paid {
		fail("W22 the books took %d + %d from cards for %d, the order says %d + %d", bookP, bookD, bookS, prin, disc)
	}
	if refundPart != backV {
		fail("W22 refunds gave %d back to cards, the uses given back paid %d", refundPart, backV)
	}
	if rbookP != backP || rbookD != backD || rbookS != backV {
		fail("W22 the books gave %d + %d back to cards for %d, the uses %d + %d", rbookP, rbookD, rbookS, backP, backD)
	}
	if strays > 0 {
		fail("W22 %d uses on a line of another order or not one service", strays)
	}
	return bad
}

// checkPacks checks the cards against the books: every customer's card
// principal at a store is what is left of their cards there (W21); every
// card adds up: its price is what is left, what its uses and the uses late
// cancels and missed classes took, and what giving it back took, and its
// uses likewise; it was booked when sold (W23); a card given back paid by
// its reason (W24); every use a late cancel or a miss took was booked, and
// the store's forfeits are what those uses took (W25).
func checkPacks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W21
	if err := rowsEach(ctx, q, `SELECT COALESCE(w.branch_id, c.branch_id), COALESCE(w.customer_id, c.customer_id),
			COALESCE(w.balance, 0), COALESCE(c.left_, 0)
		FROM (SELECT branch_id, customer_id, currency, balance FROM wallet_accounts WHERE kind = 'pack_principal') w
		FULL JOIN (SELECT branch_id, customer_id, currency, sum(principal_left) AS left_ FROM customer_packs
			WHERE status IN ('active', 'used_up') GROUP BY 1, 2, 3) c
			ON c.branch_id = w.branch_id AND c.customer_id = w.customer_id AND c.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(c.left_, 0)`, nil, func(r pgx.Rows) error {
		var branch, cust, bal, left int64
		if err := r.Scan(&branch, &cust, &bal, &left); err != nil {
			return err
		}
		fail("W21 store %d customer %d: card principal %d, the cards hold %d", branch, cust, bal, left)
		return nil
	}); err != nil {
		return nil, err
	}
	// W23
	if err := rowsEach(ctx, q, `SELECT c.id, c.status, c.price, c.principal_left, c.uses, c.uses_left,
			c.refund_paid + c.refund_kept,
			COALESCE(u.p, 0), COALESCE(u.n, 0), COALESCE(f.p, 0), COALESCE(f.n, 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = c.buy_journal_id AND w.kind = 'pack_principal'), 0),
			c.buy_journal_id IS NOT NULL
		FROM customer_packs c
		LEFT JOIN (SELECT pack_id, sum(principal) AS p, count(*)::int AS n FROM pack_uses WHERE returned_at IS NULL
			GROUP BY pack_id) u ON u.pack_id = c.id
		LEFT JOIN (SELECT pack_id, sum(principal) AS p, count(*)::int AS n FROM pack_forfeits WHERE returned_at IS NULL
			GROUP BY pack_id) f ON f.pack_id = c.id
		WHERE c.paid_at IS NOT NULL`, nil, func(r pgx.Rows) error {
		var id, price, left, out, used, lost, booked int64
		var uses, usesLeft, n, nLost int
		var status string
		var hasBuy bool
		if err := r.Scan(&id, &status, &price, &left, &uses, &usesLeft, &out, &used, &n, &lost, &nLost, &booked, &hasBuy); err != nil {
			return err
		}
		if left+used+lost+out != price {
			fail("W23 card %d: price %d, left %d, uses took %d, late cancels and misses %d, given back %d", id, price, left, used, lost, out)
		}
		if status != "refunded" && usesLeft+n+nLost != uses {
			fail("W23 card %d: %d uses, %d left, %d used and %d lost", id, uses, usesLeft, n, nLost)
		}
		if (status == "used_up") != (usesLeft == 0 && status != "refunded") || (status == "used_up" && left != 0) {
			fail("W23 card %d is %s with %d uses and %d left", id, status, usesLeft, left)
		}
		if !hasBuy || booked != price {
			fail("W23 card %d: sold for %d, the books took in %d", id, price, booked)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// W24
	if err := rowsEach(ctx, q, `SELECT c.id, c.refund_reason, c.price, c.refund_paid, c.refund_kept,
			COALESCE((SELECT sum(u.value) FROM pack_uses u WHERE u.pack_id = c.id AND u.returned_at IS NULL), 0)
			+ COALESCE((SELECT sum(f.principal) FROM pack_forfeits f WHERE f.pack_id = c.id AND f.returned_at IS NULL), 0),
			-COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = c.refund_journal_id AND w.kind = 'pack_principal'), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = c.refund_journal_id AND w.kind = 'store_pack_cashout'), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = c.refund_journal_id AND w.kind = 'store_pack_clawback'), 0)
		FROM customer_packs c WHERE c.status = 'refunded'`, nil, func(r pgx.Rows) error {
		var id, price, paid, kept, used, out, cash, claw int64
		var reason string
		if err := r.Scan(&id, &reason, &price, &paid, &kept, &used, &out, &cash, &claw); err != nil {
			return err
		}
		want := paid + kept
		if reason == "customer" {
			want = min(want, max(0, price-used))
			if paid != want {
				fail("W24 card %d given back for the customer's reasons paid %d, the price less what was used and lost is %d", id, paid, want)
			}
		} else if kept != 0 {
			fail("W24 card %d given back (%s) kept %d", id, reason, kept)
		}
		if out != paid+kept || cash != paid || claw != kept {
			fail("W24 card %d: gave back %d (%d paid, %d kept), the books %d (%d, %d)", id, paid+kept, paid, kept, out, cash, claw)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// W25: each use a late cancel or a miss took has its journal, and the
	// one giving it back its own; the seat was given up late or missed; the
	// store's forfeits are what the uses still taken took
	if err := rowsEach(ctx, q, `SELECT f.id, f.principal, f.returned_at IS NOT NULL, COALESCE(x.status, ''), f.reason,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				JOIN wallet_journals j ON j.id = p.journal_id
				WHERE p.journal_id = f.journal_id AND j.kind = 'pack_forfeit' AND w.kind = 'pack_principal'
					AND w.branch_id = c.branch_id AND w.customer_id = c.customer_id), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = f.journal_id AND w.kind = 'store_pack_forfeit'), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				JOIN wallet_journals j ON j.id = p.journal_id
				WHERE p.journal_id = f.return_journal_id AND j.kind = 'pack_unforfeit' AND w.kind = 'pack_principal'
					AND w.branch_id = c.branch_id AND w.customer_id = c.customer_id), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = f.return_journal_id AND w.kind = 'store_pack_forfeit'), 0)
		FROM pack_forfeits f JOIN customer_packs c ON c.id = f.pack_id LEFT JOIN class_seats x ON x.id = f.seat_id`, nil,
		func(r pgx.Rows) error {
			var id, p, took, fund, back, unfund int64
			var returned bool
			var seat, reason string
			if err := r.Scan(&id, &p, &returned, &seat, &reason, &took, &fund, &back, &unfund); err != nil {
				return err
			}
			if took != -p || fund != p {
				fail("W25 forfeit %d of %d: the books took %d from the card for %d", id, p, -took, fund)
			}
			if returned && (back != p || unfund != -p) {
				fail("W25 forfeit %d of %d given back: the books gave %d back for %d", id, p, back, -unfund)
			}
			if !returned && seat != reason {
				fail("W25 forfeit %d (%s) on a seat that is %q", id, reason, seat)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT COALESCE(w.branch_id, f.branch_id), COALESCE(w.balance, 0), COALESCE(f.p, 0)
		FROM (SELECT branch_id, currency, balance FROM wallet_accounts WHERE kind = 'store_pack_forfeit') w
		FULL JOIN (SELECT f.branch_id, c.currency, sum(f.principal) AS p FROM pack_forfeits f JOIN customer_packs c ON c.id = f.pack_id
			WHERE f.returned_at IS NULL GROUP BY 1, 2) f ON f.branch_id = w.branch_id AND f.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(f.p, 0)`, nil, func(r pgx.Rows) error {
		var branch, bal, p int64
		if err := r.Scan(&branch, &bal, &p); err != nil {
			return err
		}
		fail("W25 store %d: card forfeits %d, the uses taken %d", branch, bal, p)
		return nil
	}); err != nil {
		return nil, err
	}
	return bad, nil
}
