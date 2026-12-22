package app

import (
	"context"
	"net/http"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// Cash taken to the smallest unit of the country's money, the moment it is
// taken (docs/CASH_CHANGE_DESIGN.md §5.2, batch 2 below; docs/PRICING_CHECK.md
// LQ4–LQ6, LQ12): only the cash part of what is due (what a balance, a card
// or a payment in advance paid is never rounded), to the unit of the
// country's cash table once the platform checked it, down unless the
// platform chose the local rule; nothing when the store turned it off or
// keeps another money than its country's.

// cashRule is the rounding that counts for an order's store now: the unit
// and the way (down, nearest), or a unit of 0 for none.
func cashRuleOf(ctx context.Context, q Querier, orderID int64) (int64, string, error) {
	var country, currency string
	var on bool
	var unit *int64
	var mode *string
	if err := q.QueryRow(ctx, `SELECT upper(b.country_code), o.currency, b.cash_rounding, r.min_unit, r.rounding
		FROM orders o JOIN branches b ON b.id = o.branch_id
			LEFT JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
		WHERE o.id = $1`, orderID).Scan(&country, &currency, &on, &unit, &mode); err != nil {
		return 0, "", err
	}
	if !on || unit == nil || CurrencyOf(country) != currency {
		return 0, "", nil
	}
	return *unit, *mode, nil
}

// branchCashRule is the rounding that counts at a store now, for an order
// not placed yet (it will be in the store's money): as cashRuleOf.
func branchCashRule(ctx context.Context, q Querier, branchID int64) (int64, string, error) {
	var country, currency string
	var on bool
	var unit *int64
	var mode *string
	if err := q.QueryRow(ctx, `SELECT upper(b.country_code), b.currency, b.cash_rounding, r.min_unit, r.rounding
		FROM branches b LEFT JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
		WHERE b.id = $1`, branchID).Scan(&country, &currency, &on, &unit, &mode); err != nil {
		return 0, "", err
	}
	if !on || unit == nil || CurrencyOf(country) != currency {
		return 0, "", nil
	}
	return *unit, *mode, nil
}

// cashRoundFor is what cash of due for the order would be rounded by now
// (LQ4): taken off, less than 0 when rounded up; 0 for none.
func cashRoundFor(ctx context.Context, q Querier, orderID, due int64) (int64, error) {
	unit, mode, err := cashRuleOf(ctx, q, orderID)
	if err != nil {
		return 0, err
	}
	return pricing.CashRound(due, unit, mode), nil
}

// cashDoorDue is what is left to take at the door in cash now, rounded as
// it will be when it is taken (LQ3, LQ4): what the rider's page shows, the
// push and the change rows say, and what the customer's word is held to.
func cashDoorDue(ctx context.Context, tx pgx.Tx, orderID int64) (int64, error) {
	due, err := doorDue(ctx, tx, orderID)
	if err != nil || due == 0 {
		return due, err
	}
	r, err := cashRoundFor(ctx, tx, orderID, due)
	return due - r, err
}

// takeCash rounds the order's cash, due, the moment it is taken (LQ5): the
// order is priced again from its own snapshot with the rounding as the last
// stage (after a round-off or a typed amount to pay), the money ledger gets a
// row cash_round; it returns what is due in cash now. Once only: an order
// rounded already stays as it is. Called once what is due is final (a
// discount at checkout given in the same step already saved).
func takeCash(ctx context.Context, tx pgx.Tx, orderID, due int64, actor Actor) (int64, error) {
	r, err := cashRoundFor(ctx, tx, orderID, due)
	if err != nil || r == 0 {
		return due, err
	}
	m, err := loadMoney(ctx, tx, orderID)
	if err != nil {
		return 0, err
	}
	if m.CashRound != 0 {
		return due, nil
	}
	if err := saveCash(ctx, tx, orderID, m, r, actor); err != nil {
		return 0, err
	}
	return due - r, nil
}

// undoCash takes back the rounding of an order whose cash it was rounded
// for, when the payment is recorded afterwards as made another way (a card,
// online: LQ5): the order is what it came to before, the ledger has a row
// cash_round adding it back, and what was received is at least what is
// paid now.
func undoCash(ctx context.Context, tx pgx.Tx, orderID int64, actor Actor) error {
	m, err := loadMoney(ctx, tx, orderID)
	if err != nil || m.CashRound == 0 {
		return err
	}
	// saveMoney prices only an order not rounded, or rounded the same
	if _, err := tx.Exec(ctx, `UPDATE orders SET cash_round = 0 WHERE id=$1`, orderID); err != nil {
		return err
	}
	if err := saveCash(ctx, tx, orderID, m, 0, actor); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE orders SET amount_received = total - credit_paid - pack_paid
		WHERE id=$1 AND amount_received IS NOT NULL AND amount_received < total - credit_paid - pack_paid`, orderID); err != nil {
		return err
	}
	// pricing it again found more to pay than was received and called it
	// unpaid (prepaidDue); what was received is all of it now
	return prepaidDue(ctx, tx, orderID)
}

// saveCash prices the order m again from its own snapshot with cash rounded
// by r (0 for none) and saves it, with its line in the ledger.
func saveCash(ctx context.Context, tx pgx.Tx, orderID int64, m *orderMoney, r int64, actor Actor) error {
	var promo *Promotion
	var off Discount
	if m.Promo != nil && m.PromoAmount > 0 {
		promo, off = m.Promo, promoOn(m.Promo.Kind, m.PromoAmount)
	}
	in := m.input(nil, m.Dish, promo, off)
	before := m.Total + m.CashRound // what was to pay before the cash
	switch m.AdjMode {
	case "round":
		in.Round = &Adjust{Mode: "round", Amount: m.RoundOff}
	case "set_total":
		in.Round = &Adjust{Mode: "set_total", Amount: before}
	}
	in.Cash = r
	p, err := priceMoney(in)
	if err != nil {
		return err
	}
	if p.Totals.Total != before-r {
		// the order does not price again to what it says (the money check
		// reports those, R2): nothing is taken rather than another amount,
		// and the staff is told so (review 4985cb9 B2-1, brian 2026-12-17)
		return errMoneyCheck(orderID, p.Totals.Total, before, r)
	}
	var branchID int64
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&branchID); err != nil {
		return err
	}
	b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return err
	}
	if err := moneyEvent(ctx, tx, "cash_round", 0, actor); err != nil {
		return err
	}
	return saveMoney(ctx, tx, b, orderID, p, false)
}

// errMoneyCheck refuses to take cash for an order whose stored amounts do
// not price again from its own snapshot (the money check's R2 reports it):
// an order written wrong before, not one this code writes. Nothing is
// taken; the staff asks the platform (LQ5).
func errMoneyCheck(orderID, priced, before, r int64) error {
	return ErrD(http.StatusConflict, "MONEY_CHECK", "this order's amounts do not check: no cash is taken for it, ask the platform",
		map[string]any{"order_id": orderID, "priced": priced, "stored": before, "cash_round": r})
}

// counterCash is what to round the cash of due by at a counter (a table's
// bill, a service, a pick-up handed over) paid in cash: 0 paid another way.
func counterCash(ctx context.Context, tx pgx.Tx, orderID, due int64, payType string) (int64, error) {
	if payType != "cash" || due <= 0 {
		return 0, nil
	}
	return cashRoundFor(ctx, tx, orderID, due)
}

// refundTotal is what the order comes to, priced for a refund at total (no
// round-off nor cash rounding in it), less the round-off given at checkout
// and what the cash was rounded by: those stay with the order whatever is
// given back (D7a), and a refund is the difference of two of these.
func (m *orderMoney) refundTotal(total int64) int64 {
	return max(0, total-m.RoundOff-m.CashRound)
}

// loadCashDue gives each unpaid order of a store that rounds cash (but a
// delivery platform's) what is left to take in cash once rounded
// (Order.CashDue, CashOff), when the rounding changes it: the rider's door
// page, the desk at a pick-up and the bills show it.
func loadCashDue(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT o.id, upper(b.country_code), r.min_unit, r.rounding
		FROM orders o JOIN branches b ON b.id = o.branch_id
			JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
		WHERE o.id = ANY($1) AND b.cash_rounding AND o.payment_status = 'unpaid' AND o.cash_round = 0
			AND o.order_type <> 'platform'`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, unit int64
		var country, mode string
		if err := rows.Scan(&id, &country, &unit, &mode); err != nil {
			return err
		}
		o := byID[id]
		if o == nil || o.Due <= 0 || CurrencyOf(country) != o.Currency {
			continue
		}
		if r := pricing.CashRound(o.Due, unit, mode); r != 0 {
			d := o.Due - r
			o.CashDue, o.CashOff = &d, r
		}
	}
	return rows.Err()
}
