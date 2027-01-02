package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The rules on the orders a balance touched (docs/BALANCE_CHECK.md §3, W3–W13
// of docs/REFUND_BALANCE_DESIGN.md §11, W22, W55–W58, W85, W86, FW3–FW7,
// W64, W70, W72), checked by make pricing-check, cmd/pricecheck and every night.
//
// Each check reads its figures for a batch of orders with a few statements
// and then judges every order on its own. One order is a batch of one: the
// check of the whole books and the check of an order are the same code and
// cannot come to differ (docs/RECOMPUTE_DESIGN.md CF7; until then the whole
// books were nine statements an order, minutes of them).

// orderProblems is what is wrong with each of the orders checked together.
type orderProblems map[int64][]string

func (p orderProblems) fail(orderID int64, f string, v ...any) {
	p[orderID] = append(p[orderID], fmt.Sprintf(f, v...))
}

// walletOrderBatch is how many orders are checked together.
const walletOrderBatch = 5000

// checkOrdersWallet checks every rule of the books on the orders, batch by
// batch, each on one snapshot: an order paid while its batch is read is seen
// whole or not at all, and no snapshot is kept for longer than a batch.
func (a *App) checkOrdersWallet(ctx context.Context, orders []int64) ([]string, error) {
	var bad []string
	for len(orders) > 0 {
		ids := orders[:min(len(orders), walletOrderBatch)]
		orders = orders[len(ids):]
		p := orderProblems{}
		if err := pgx.BeginTxFunc(ctx, a.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			return checkOrdersBooks(ctx, tx, ids, p)
		}); err != nil {
			return nil, err
		}
		for _, id := range ids {
			for _, m := range p[id] {
				bad = append(bad, fmt.Sprintf("order %d: %s", id, m))
			}
		}
	}
	return bad, nil
}

// checkOrdersBooks checks every rule of the books on a batch of orders.
func checkOrdersBooks(ctx context.Context, q Querier, ids []int64, bad orderProblems) error {
	if err := checkOrdersCredit(ctx, q, ids, bad); err != nil {
		return err
	}
	// the platform's fee of the order and its lines in the merchant's fee
	// book (FW3–FW7, W64)
	if err := checkOrdersFee(ctx, q, ids, bad); err != nil {
		return err
	}
	// the platform's coupons on the order in its merchant's balance (W70, W72)
	return checkOrdersSubsidy(ctx, q, ids, bad)
}

// checkOrderCredit checks W3–W13, W22, W55–W58, W85 and W86 on one order; an error
// reading is reported as a broken rule, so that nothing is skipped silently.
func checkOrderCredit(ctx context.Context, q Querier, orderID int64) []string {
	p := orderProblems{}
	if err := checkOrdersCredit(ctx, q, []int64{orderID}, p); err != nil {
		return append(p[orderID], "W read: "+err.Error())
	}
	return p[orderID]
}

// checkOrdersCredit checks W3–W7 and W10–W13 on the orders, then who paid
// them (checkOrdersPayer) and their session cards (checkOrdersPacks).
func checkOrdersCredit(ctx context.Context, q Querier, ids []int64, bad orderProblems) error {
	found := make(map[int64]bool, len(ids))
	err := rowsEach(ctx, q, `SELECT o.id, o.total, o.credit_paid, o.stored_principal_paid, o.stored_bonus_paid, o.pack_paid, o.acceptance_status,
			o.fail_kept - LEAST(o.fail_kept, CASE WHEN `+prepaidSQL+` THEN GREATEST(0, o.amount_received - o.topup_cash) ELSE 0 END),
			COALESCE(b.spent, 0), COALESCE(b.spent_principal, 0), COALESCE(b.spent_bonus, 0),
			COALESCE(b.back, 0), COALESCE(b.back_principal, 0), COALESCE(b.back_bonus, 0), COALESCE(b.others, 0),
			COALESCE(r.refunded, 0), COALESCE(r.cash, 0), COALESCE(r.cash_out, 0), COALESCE(r.credit, 0),
			COALESCE(r.principal, 0), COALESCE(r.bonus, 0)
		FROM orders o
		LEFT JOIN (SELECT j.order_id,
				-sum(p.amount) FILTER (WHERE j.kind IN ('spend', 'return') AND w.kind = 'store_credit') AS spent,
				-sum(p.amount) FILTER (WHERE j.kind IN ('stored_spend', 'stored_return') AND w.kind = 'stored_principal') AS spent_principal,
				-sum(p.amount) FILTER (WHERE j.kind IN ('stored_spend', 'stored_return') AND w.kind = 'stored_bonus') AS spent_bonus,
				sum(p.amount) FILTER (WHERE j.kind IN ('refund', 'revoke') AND w.kind = 'store_credit') AS back,
				sum(p.amount) FILTER (WHERE j.kind = 'stored_refund' AND w.kind = 'stored_principal') AS back_principal,
				sum(p.amount) FILTER (WHERE j.kind = 'stored_refund' AND w.kind = 'stored_bonus') AS back_bonus,
				count(*) FILTER (WHERE j.branch_id <> x.branch_id OR w.currency <> x.currency
					OR w.scope_id NOT IN (x.branch_id, -xb.merchant_id)) AS others
			FROM wallet_journals j JOIN orders x ON x.id = j.order_id JOIN branches xb ON xb.id = x.branch_id
				JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
			WHERE j.order_id = ANY($1) GROUP BY j.order_id) b ON b.order_id = o.id
		LEFT JOIN (SELECT r.order_id, sum(r.amount) AS refunded, sum(r.cash_part) AS cash, sum(r.amount - r.to_credit) AS cash_out,
				sum(r.to_credit) AS credit, sum(r.principal_part) AS principal, sum(r.bonus_part) AS bonus
			FROM order_refunds r WHERE r.order_id = ANY($1) GROUP BY r.order_id) r ON r.order_id = o.id
		WHERE o.id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id, total, paid, sp, sb, packPaid, keptCredit int64
		var status string
		var spent, spentP, spentB, posted, postedP, postedB int64
		var others int
		var refunded, cashPart, cashOut, toCredit, partP, partB int64
		if err := r.Scan(&id, &total, &paid, &sp, &sb, &packPaid, &status, &keptCredit,
			&spent, &spentP, &spentB, &posted, &postedP, &postedB, &others,
			&refunded, &cashPart, &cashOut, &toCredit, &partP, &partB); err != nil {
			return err
		}
		found[id] = true
		fail := func(f string, v ...any) { bad.fail(id, f, v...) }
		// W3 a balance is only used and filled at its own store, in its currency:
		// the store's own or its merchant's shared wallet (W47)
		if others > 0 {
			fail("W3 %d postings on a balance of another store or currency", others)
		}
		// W4 the balance never pays more than the order (with what session cards
		// paid, BK6); a closed order paid nothing from it
		if paid < 0 || paid+packPaid > total {
			fail("W4 paid %d from the balance and %d with cards, total %d", paid, packPaid, total)
		}
		// ... but what the store kept of it, closing a failed delivery for the
		// customer's fault: kept out of what was paid in advance first, the
		// rest out of the balance (docs/DELIVERY_FAIL_DESIGN.md SB3, §8.3)
		if (status == "rejected" || status == "cancelled") && paid != keptCredit {
			fail("W4 closed order still paid %d from the balance, %d of it kept", paid, keptCredit)
		}
		if spent != paid-sp-sb {
			fail("W4 the books took %d from the refund balance, the order says %d", spent, paid-sp-sb)
		}
		// W10/W11 stored value is part of what balances paid, and the books agree
		if sp < 0 || sb < 0 || sp+sb > paid {
			fail("W10 stored value paid %d + %d, balances %d", sp, sb, paid)
		}
		if spentP != sp || spentB != sb {
			fail("W11 the books took %d + %d from stored value, the order says %d + %d", spentP, spentB, sp, sb)
		}
		// W12/W13 refunds give stored value back to where it came from, never more
		if partP > sp || partB > sb {
			fail("W12 refunds gave back %d + %d of stored value, it paid %d + %d", partP, partB, sp, sb)
		}
		if refunded == total-packPaid && total-packPaid > 0 && (partP != sp || partB != sb) {
			fail("W12 refunded in full but stored value got back %d + %d of %d + %d", partP, partB, sp, sb)
		}
		if postedP != partP || postedB != partB {
			fail("W13 refunds say %d + %d went back to stored value, the books %d + %d", partP, partB, postedP, postedB)
		}
		// W5 refunds of every kind never exceed what was paid in money (D7
		// counts them too); what cards paid goes back as uses (W22)
		if refunded > total-packPaid {
			fail("W5 refunded %d, total %d of which cards paid %d", refunded, total, packPaid)
		}
		// W6 the cash part follows the cash paid, and no more cash goes back than came in
		if cashPart > total-paid-packPaid {
			fail("W6 cash part of refunds %d, cash paid %d", cashPart, total-paid-packPaid)
		}
		if cashOut > total-paid-packPaid {
			fail("W6 %d given back in cash, %d paid in cash", cashOut, total-paid-packPaid)
		}
		if refunded-cashPart > toCredit {
			fail("W6 %d of refunds came from the balance but only %d went back to it", refunded-cashPart, toCredit)
		}
		// W7 every refund into the balance is in the books, to the cent
		if posted+postedP+postedB != toCredit {
			fail("W7 refunds say %d went into balances, the books %d", toCredit, posted+postedP+postedB)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(found) < len(ids) {
		var there []int64
		for _, id := range ids {
			if found[id] {
				there = append(there, id)
			} else {
				bad.fail(id, "W read: there is no such order")
			}
		}
		ids = there
	}
	if err := checkOrdersPayer(ctx, q, ids, bad); err != nil {
		return err
	}
	return checkOrdersPacks(ctx, q, ids, bad)
}

// checkOrdersPayer checks who paid the orders from a balance
// (docs/BALANCE_FIRST_DESIGN.md §8.1): one customer's balance pays an
// order, the one the order names (W58), and what a customer paid on their
// own took only their own balance, at a table only while it was open and
// they were its guest (W57); what the staff paid from it, the customer gave
// their code, their pay code or their standing yes for (W55), and what the
// staff took under a standing yes stayed under its cap and was told (W56).
// Of an order a friend paid, W85 and W86.
func checkOrdersPayer(ctx context.Context, q Querier, ids []int64, bad orderProblems) error {
	payers := make(map[int64]int64, len(ids)) // 0: the order names nobody
	named := func(orderID int64) string {
		if p := payers[orderID]; p != 0 {
			return fmt.Sprintf("customer %d", p)
		}
		return "nobody"
	}
	// W58 the order names its payer while a balance pays any of it, and
	// what each customer's balance still pays of it is nothing but the payer's
	if err := rowsEach(ctx, q, `SELECT id, credit_paid, COALESCE(credit_customer_id, 0) FROM orders WHERE id = ANY($1)`, []any{ids},
		func(r pgx.Rows) error {
			var id, paid, payer int64
			if err := r.Scan(&id, &paid, &payer); err != nil {
				return err
			}
			payers[id] = payer
			if (paid > 0) != (payer != 0) {
				bad.fail(id, "W58 the balance paid %d, the order names %s as its payer", paid, named(id))
			}
			return nil
		}); err != nil {
		return err
	}
	if err := rowsEach(ctx, q, `SELECT j.order_id, w.customer_id, -sum(p.amount) FROM wallet_journals j
		JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = ANY($1) AND j.kind IN ('spend', 'stored_spend', 'return', 'stored_return')
			AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus')
		GROUP BY j.order_id, w.customer_id HAVING sum(p.amount) <> 0 ORDER BY 1, 2`, []any{ids}, func(r pgx.Rows) error {
		var id, cust, amount int64
		if err := r.Scan(&id, &cust, &amount); err != nil {
			return err
		}
		if cust != payers[id] {
			bad.fail(id, "W58 customer %d's balance pays %d of the order, its payer is %s", cust, amount, named(id))
		}
		return nil
	}); err != nil {
		return err
	}
	// what is left is counted order by order: only the orders something is
	// wrong with come back
	counted := func(sql, message string) error {
		return rowsEach(ctx, q, sql, []any{ids}, func(r pgx.Rows) error {
			var id int64
			var n int
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			bad.fail(id, message, n)
			return nil
		})
	}
	// W57 a customer's own payment takes their own balance; at a table, while
	// it is open and they are its guest
	if err := counted(`SELECT j.order_id, count(*) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = ANY($1) AND j.kind IN ('spend', 'stored_spend') AND j.actor_type = 'customer'
			AND w.customer_id IS NOT NULL AND w.customer_id IS DISTINCT FROM j.actor_id
		GROUP BY j.order_id`, "W57 %d postings of a customer's own payment took another customer's balance"); err != nil {
		return err
	}
	if err := counted(`SELECT j.order_id, count(*) FROM wallet_journals j JOIN dining_sessions s ON s.order_id = j.order_id
		WHERE j.order_id = ANY($1) AND j.kind IN ('spend', 'stored_spend') AND j.actor_type = 'customer'
			AND (j.created_at < s.opened_at OR j.created_at > COALESCE(s.closed_at, 'infinity')
				OR NOT EXISTS (SELECT 1 FROM table_guests g WHERE g.session_id = s.id AND g.customer_id = j.actor_id
					AND g.first_at <= j.created_at))
		GROUP BY j.order_id`, "W57 %d payments from a phone at a table that was not open, or by someone not at it"); err != nil {
		return err
	}
	// W85 of a delivery or a pickup, a customer who pays from their balance is
	// the one who placed it, or a friend asked to pay it, who paid what the
	// asking says to the cent (docs/PAY_FOR_ME_DESIGN.md DF6, DF7)
	if err := rowsEach(ctx, q, `SELECT j.order_id, j.actor_id, -sum(p.amount), COALESCE((SELECT sum(k.paid_amount) FROM pay_asks k
				WHERE k.order_id = j.order_id AND k.paid_by = j.actor_id AND k.paid_how = 'credit'), 0)
		FROM wallet_journals j JOIN orders o ON o.id = j.order_id AND o.service_type IN ('delivery', 'pickup')
			JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id AND w.customer_id IS NOT NULL
		WHERE j.order_id = ANY($1) AND j.kind IN ('spend', 'stored_spend') AND j.actor_type = 'customer'
			AND j.actor_id IS DISTINCT FROM o.customer_id
		GROUP BY j.order_id, j.actor_id ORDER BY 1, 2`, []any{ids}, func(r pgx.Rows) error {
		var id, cust, spent, asked int64
		if err := r.Scan(&id, &cust, &spent, &asked); err != nil {
			return err
		}
		if spent != asked {
			bad.fail(id, "W85 customer %d, who did not place it, paid %d from their balance; the asking they paid says %d", cust, spent, asked)
		}
		return nil
	}); err != nil {
		return err
	}
	// W86 an order a friend paid moves the friend's balance alone: whatever
	// anybody else's paid of it before went back to them (DF9), and nothing
	// it gives back is theirs (DF12)
	if err := rowsEach(ctx, q, `SELECT j.order_id, w.customer_id, sum(p.amount) FROM wallet_journals j
			JOIN orders o ON o.id = j.order_id AND o.payer_customer_id IS NOT NULL
			JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = ANY($1) AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND w.customer_id <> o.payer_customer_id
		GROUP BY j.order_id, w.customer_id HAVING sum(p.amount) <> 0 ORDER BY 1, 2`, []any{ids}, func(r pgx.Rows) error {
		var id, cust, amount int64
		if err := r.Scan(&id, &cust, &amount); err != nil {
			return err
		}
		bad.fail(id, "W86 an order a friend paid moved customer %d's balance by %d", cust, amount)
		return nil
	}); err != nil {
		return err
	}
	// W55 a balance paid on the staff's say has the customer's word for it:
	// a code texted to the number of the customer whose balance it took,
	// for this order (or the store, sent before it existed), the customer's
	// own pay code given for this order, or their standing yes used on it,
	// in the five minutes before (docs/BALANCE_FIRST_DESIGN.md §8.1). The
	// code names the customer it was used for, and went to the number that
	// customer has; found by the number alone, a customer who closed their
	// account since (their number is gone from the account) had every such
	// payment reported (review 21f1e0c B02+B03+B04-3).
	if err := counted(`SELECT j.order_id, count(DISTINCT j.id) FROM wallet_journals j
		JOIN wallet_postings p ON p.journal_id = j.id AND p.amount < 0
		JOIN wallet_accounts w ON w.id = p.account_id AND w.customer_id IS NOT NULL
		JOIN customers c ON c.id = w.customer_id
		WHERE j.order_id = ANY($1) AND j.kind IN ('spend', 'stored_spend') AND j.actor_type IS DISTINCT FROM 'customer'
			AND NOT EXISTS (SELECT 1 FROM wallet_verifications v WHERE v.order_id = j.order_id
				AND v.purpose IN ('spend', 'desk_spend') AND v.customer_id = c.id AND (v.phone = c.phone OR c.closed_at IS NOT NULL)
				AND v.consumed_at BETWEEN j.created_at - interval '5 minutes' AND j.created_at)
			AND NOT EXISTS (SELECT 1 FROM wallet_pay_codes k WHERE k.order_id = j.order_id AND k.customer_id = c.id
				AND k.consumed_at BETWEEN j.created_at - interval '5 minutes' AND j.created_at)
			AND NOT EXISTS (SELECT 1 FROM wallet_auto_uses u WHERE u.order_id = j.order_id AND u.customer_id = c.id
				AND u.created_at BETWEEN j.created_at - interval '5 minutes' AND j.created_at)
		GROUP BY j.order_id`, "W55 %d payments from a customer's balance on the staff's say without the customer's code"); err != nil {
		return err
	}
	// W56 what the staff took under a customer's standing yes: no more an
	// order than the cap it was under, only while it was open and the
	// customer's own, told to the customer, and in the books to the cent
	// (journals of the same moment, of that customer)
	return rowsEach(ctx, q, `SELECT x.order_id,
			count(*) FILTER (WHERE x.run > x.cap),
			count(*) FILTER (WHERE x.created_at < a.opened_at OR a.closed_at IS NOT NULL AND x.created_at >= a.closed_at
				OR a.customer_id <> x.customer_id),
			count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM customer_messages m WHERE m.id = x.message_id
				AND m.customer_id = x.customer_id AND m.msg_key = 'store_credit_spent')),
			count(*) FILTER (WHERE x.amount IS DISTINCT FROM (SELECT -sum(p.amount) FROM wallet_journals j
				JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.order_id = x.order_id AND j.kind IN ('spend', 'stored_spend') AND j.created_at = x.created_at
					AND j.actor_type IS DISTINCT FROM 'customer' AND w.customer_id = x.customer_id))
		FROM (SELECT u.*, sum(u.amount) OVER (PARTITION BY u.order_id ORDER BY u.id) AS run
			FROM wallet_auto_uses u WHERE u.order_id = ANY($1)) x
		JOIN wallet_auto_spend a ON a.id = x.auto_id GROUP BY x.order_id`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var over, closedOrNot, untold, unbooked int
		if err := r.Scan(&id, &over, &closedOrNot, &untold, &unbooked); err != nil {
			return err
		}
		if over > 0 {
			bad.fail(id, "W56 %d uses of a standing yes over the cap the order was under", over)
		}
		if closedOrNot > 0 {
			bad.fail(id, "W56 %d uses of a standing yes not open then or not the customer's", closedOrNot)
		}
		if untold > 0 {
			bad.fail(id, "W56 %d uses of a standing yes the customer was not told of", untold)
		}
		if unbooked > 0 {
			bad.fail(id, "W56 %d uses of a standing yes not the same as the books", unbooked)
		}
		return nil
	})
}
