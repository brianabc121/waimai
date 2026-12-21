package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Paid in advance, then smaller (codex review 979ad91, N3; docs/PRICING_CHECK.md
// P6): a staff order marked as paid, whose dishes were taken off before it
// reached the customer, took in more than it came to. The store gives the
// difference back the way the customer paid (brian, 2026-11-29): the order
// page and the cash page show it until the staff say it went back, and the
// money back is in the reconciliation. The order itself counts at what it
// came to, as before; the difference is no takings. A cancelled or rejected
// order paid in advance came to nothing: all it took in goes back, and it is
// no takings either (brian, 2026-11-29).

// prepaidSQL says order o is a staff order paid in advance: what came in that
// way is amount_received (not a platform's order, not one eaten in, whose
// amount_received is the cash handed over with the change).
const prepaidSQL = `(o.payment_method = 'prepaid' AND o.order_type <> 'platform' AND o.service_type <> 'dine_in'
	AND o.amount_received IS NOT NULL)`

// prepaidCostSQL is what order o comes to: its amount, nothing once it was
// cancelled or rejected, but what the store kept of a failed delivery it
// closed (docs/DELIVERY_FAIL_DESIGN.md SB3, SB4).
const prepaidCostSQL = `(CASE WHEN o.acceptance_status IN ('cancelled', 'rejected') THEN o.fail_kept ELSE o.total END)`

// cameToSQL is what order o brings as takings: its amount, or what the store
// kept of a failed delivery it closed (SB4; fail_kept is more than 0 on no
// other order).
const cameToSQL = `(CASE WHEN o.fail_kept > 0 THEN o.fail_kept ELSE o.total END)`

// overpaidSQL is what order o took in beyond what it comes to: paid in
// advance and from a store balance, less what it comes to. A balance gets
// its part back by itself when the order gets smaller or is cancelled
// (settleTenders, closeOrder), so this is money paid in advance.
const overpaidSQL = `(CASE WHEN ` + prepaidSQL + ` THEN GREATEST(0, o.amount_received + o.credit_paid - ` + prepaidCostSQL + `) ELSE 0 END)`

// overpaidBackSQL is what of it the staff gave back.
const overpaidBackSQL = `COALESCE((SELECT sum(x.amount) FROM order_overpaid_refunds x WHERE x.order_id = o.id), 0)`

// OverpaidRefund is money paid in advance given back.
type OverpaidRefund struct {
	ID      int64     `json:"id"`
	Amount  int64     `json:"amount"`
	PayType string    `json:"pay_type"`
	Method  string    `json:"method"`
	Note    string    `json:"note"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at"`
}

// overpaidFinal says the order's amount cannot change any more: the customer
// has it, or it was cancelled or rejected. Before that dishes can still be
// added, and the difference would have to be worked out again.
func overpaidFinal(acceptance, fulfillment string) bool {
	return acceptance == "cancelled" || acceptance == "rejected" || fulfillment == "picked_up" || fulfillment == "delivered"
}

// loadOverpaid fills in what each order took in too much and what of it went
// back.
func loadOverpaid(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT o.id, `+overpaidSQL+` FROM orders o WHERE o.id = ANY($1) AND `+prepaidSQL, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, over int64
		if err := rows.Scan(&id, &over); err != nil {
			rows.Close()
			return err
		}
		byID[id].Overpaid = over
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT x.id, x.order_id, x.amount, x.pay_type, x.method, x.note,
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = x.refunded_by), ''), x.created_at
		FROM order_overpaid_refunds x WHERE x.order_id = ANY($1) ORDER BY x.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r OverpaidRefund
		var orderID int64
		if err := rows.Scan(&r.ID, &orderID, &r.Amount, &r.PayType, &r.Method, &r.Note, &r.By, &r.At); err != nil {
			return err
		}
		o := byID[orderID]
		o.OverpaidRefunds = append(o.OverpaidRefunds, r)
		o.OverpaidBack += r.Amount
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		o := byID[id]
		if o.OverpaidRefunds == nil {
			o.OverpaidRefunds = []OverpaidRefund{}
		}
		o.OverpaidOwed = max(0, o.Overpaid-o.OverpaidBack)
		o.OverpaidOpen = o.OverpaidOwed > 0 && overpaidFinal(o.AcceptanceStatus, o.FulfillmentStatus)
	}
	return nil
}

// OverpaidInput is what the staff say they gave back.
type OverpaidInput struct {
	// Amount is what went back; nil gives back all that is owed.
	Amount  *int64 `json:"amount"`
	Note    string `json:"note"`
	IdemKey string `json:"-"`
}

type overpaidRecord struct {
	ID int64 `json:"id"`
}

// overpaidPayType is how the money goes back: the way it came in.
func overpaidPayType(payType string) string {
	switch payType {
	case "cash", "card", "online":
		return payType
	}
	return "other"
}

// RefundOverpaid records that the staff gave back, the way the customer paid,
// what an order paid in advance took in beyond what it came to. It can be
// recorded once the customer has the order, for at most what is owed.
func (a *App) RefundOverpaid(ctx context.Context, orderID int64, in OverpaidInput, actor Actor) (*Order, error) {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("note is too long")
	}
	// pressing the button again after a lost answer records nothing twice
	if in.IdemKey == "" || len(in.IdemKey) > 100 {
		return nil, ErrValidation("an Idempotency-Key is required")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("overpaid:%d", orderID)
		var rec overpaidRecord
		replayed, err := idemBegin(ctx, tx, scope, in.IdemKey, hashJSON(in), &rec)
		if err != nil || replayed {
			return err
		}
		var over, back int64
		var payType, method string
		err = tx.QueryRow(ctx, `SELECT `+overpaidSQL+`, `+overpaidBackSQL+`, o.pay_type, COALESCE(NULLIF(o.pay_method, ''), o.pay_type)
			FROM orders o WHERE o.id=$1 AND `+prepaidSQL, o.ID).Scan(&over, &back, &payType, &method)
		if isNoRows(err) {
			over = 0
		} else if err != nil {
			return err
		}
		owed := over - back
		if owed <= 0 {
			return Err(http.StatusConflict, "NOT_OVERPAID", "this order took in nothing more than it came to")
		}
		if !overpaidFinal(o.Acceptance, o.Fulfillment) {
			return Err(http.StatusConflict, "OVERPAID_NOT_YET",
				"give the difference back once the customer has the order: dishes can still be added before that")
		}
		amount := owed
		if in.Amount != nil {
			amount = *in.Amount
		}
		if amount <= 0 || amount > owed {
			return ErrValidation("the amount must be more than 0 and at most what is owed")
		}
		if method == "" {
			method = "other"
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO order_overpaid_refunds (order_id, branch_id, amount, pay_type, method, note, refunded_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, o.ID, o.BranchID, amount, overpaidPayType(payType),
			truncateRunes(method, 40), in.Note, by).Scan(&rec.ID); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, in.IdemKey, rec); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.overpaid_refunded", map[string]any{"amount": amount,
			"owed": owed, "method": method, "note": in.Note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// OverpaidOrder is an order that still owes its customer money paid in
// advance, on the cash page.
type OverpaidOrder struct {
	OrderID     int64     `json:"order_id"`
	PublicNo    string    `json:"public_no"`
	ServiceType string    `json:"service_type"`
	PayType     string    `json:"pay_type"`
	Method      string    `json:"method"`
	Received    int64     `json:"received"` // paid in advance and from a balance
	Total       int64     `json:"total"`    // what it comes to: 0 once cancelled
	Overpaid    int64     `json:"overpaid"`
	Back        int64     `json:"back"`
	Owed        int64     `json:"owed"`
	Open        bool      `json:"open"`      // it can be given back now
	Cancelled   bool      `json:"cancelled"` // cancelled or rejected: all of it goes back
	PaidAt      time.Time `json:"paid_at"`
}

// OverpaidOrders lists the store's orders that still owe their customer
// money paid in advance, oldest first.
func (a *App) OverpaidOrders(ctx context.Context, branchID int64) ([]OverpaidOrder, error) {
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.public_no, o.service_type, o.pay_type,
			COALESCE(NULLIF(o.pay_method, ''), o.pay_type), o.amount_received + o.credit_paid, `+prepaidCostSQL+`,
			`+overpaidSQL+`, `+overpaidBackSQL+`, o.acceptance_status, o.fulfillment_status, COALESCE(o.paid_at, o.created_at)
		FROM orders o WHERE o.branch_id = $1 AND `+prepaidSQL+` AND `+overpaidSQL+` > `+overpaidBackSQL+`
		ORDER BY COALESCE(o.paid_at, o.created_at), o.id LIMIT 500`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OverpaidOrder{}
	for rows.Next() {
		var x OverpaidOrder
		var acceptance, fulfillment string
		if err := rows.Scan(&x.OrderID, &x.PublicNo, &x.ServiceType, &x.PayType, &x.Method, &x.Received, &x.Total,
			&x.Overpaid, &x.Back, &acceptance, &fulfillment, &x.PaidAt); err != nil {
			return nil, err
		}
		x.Owed = x.Overpaid - x.Back
		x.Cancelled = acceptance == "cancelled" || acceptance == "rejected"
		x.Open = overpaidFinal(acceptance, fulfillment)
		out = append(out, x)
	}
	return out, rows.Err()
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
