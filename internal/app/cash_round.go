package app

import (
	"context"
	"fmt"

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
// rounded already stays as it is.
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
	var promo *Promotion
	var off Discount
	if m.Promo != nil && m.PromoAmount > 0 {
		promo, off = m.Promo, promoOn(m.Promo.Kind, m.PromoAmount)
	}
	in := m.input(nil, m.Dish, promo, off)
	switch m.AdjMode {
	case "round":
		in.Round = &Adjust{Mode: "round", Amount: m.RoundOff}
	case "set_total":
		// the amount typed is what was to pay before the cash
		in.Round = &Adjust{Mode: "set_total", Amount: m.Total}
	}
	in.Cash = r
	p, err := priceMoney(in)
	if err != nil {
		return 0, err
	}
	if p.Totals.Total != m.Total-r {
		// the order does not price again to what it says (the money check
		// reports those): nothing is taken rather than another amount
		return 0, fmt.Errorf("cash round: order %d prices again at %d, not %d − %d", orderID, p.Totals.Total, m.Total, r)
	}
	var branchID int64
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&branchID); err != nil {
		return 0, err
	}
	b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return 0, err
	}
	if err := moneyEvent(ctx, tx, "cash_round", 0, actor); err != nil {
		return 0, err
	}
	if err := saveMoney(ctx, tx, b, orderID, p, false); err != nil {
		return 0, err
	}
	return due - r, nil
}

// refundTotal is what the order comes to, priced for a refund at total (no
// round-off nor cash rounding in it), less the round-off given at checkout
// and what the cash was rounded by: those stay with the order whatever is
// given back (D7a), and a refund is the difference of two of these.
func (m *orderMoney) refundTotal(total int64) int64 {
	return max(0, total-m.RoundOff-m.CashRound)
}

// loadCashDue gives each unpaid delivery of a store that rounds cash what is
// left to take in cash once rounded (Order.CashDue, CashOff), when the
// rounding changes it: the rider's door page and the desk show it. Cash
// taken at the counter (dine-in, pick-up, services, parcels) is rounded in
// batch 2 below ② (docs/CASH_CHANGE_DESIGN.md §14.3).
func loadCashDue(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT o.id, upper(b.country_code), r.min_unit, r.rounding
		FROM orders o JOIN branches b ON b.id = o.branch_id
			JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
		WHERE o.id = ANY($1) AND b.cash_rounding AND o.payment_status = 'unpaid' AND o.cash_round = 0
			AND o.service_type = 'delivery'`, ids)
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
