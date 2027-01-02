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

// Handed over by an outside courier, then smaller (docs/PRICING_CHECK.md
// PS12; brian 2026-12-23): the courier hands the store what is to collect at
// the door as it leaves with the order (PS5). When the order comes to less
// afterwards (an address typed at a lower fee on the way, GZ9; a discount
// given after it left, LQ1), the courier handed over more than it takes at
// the door. The difference is the courier's, not the customer's: the order
// page, the dispatch desk and the cash page show it, and once the courier
// delivered the staff give it back in cash and say so. Until then it is cash
// in the drawer that is no takings. Of an order paid in advance, what the
// courier handed over goes back first; only what is beyond it is the
// customer's (P6).

// courierJobSQL picks, of the outside courier that is on the way with order
// o or delivered it having handed money over, one column of its job. A
// courier called off or back with the order had all it handed over back
// (courierPaysBack): its job is not among them.
func courierJobSQL(col string) string {
	return `(SELECT j.` + col + ` FROM courier_jobs j WHERE j.order_id = o.id AND j.paid_in AND j.status IN ('active', 'done')
		ORDER BY j.id DESC LIMIT 1)`
}

// courierOverSQL is what that courier handed the store beyond what the
// order needs of it now: what came in for the order and from a balance, less
// what it comes to, at most the courier's cash (courier_jobs.cash). Only a
// delivery of the store's own goes with a courier.
var courierOverSQL = `(CASE WHEN o.service_type = 'delivery' AND o.order_type <> 'platform' AND o.amount_received IS NOT NULL
	AND o.amount_received + o.credit_paid > ` + prepaidCostSQL + `
	THEN LEAST(o.amount_received + o.credit_paid - ` + prepaidCostSQL + `, COALESCE(` + courierJobSQL("cash") + `, 0)) ELSE 0 END)`

// courierBackSQL is what of it the staff gave back to the courier.
const courierBackSQL = `COALESCE((SELECT sum(x.amount) FROM order_overpaid_refunds x WHERE x.order_id = o.id AND x.payee = 'courier'), 0)`

// topupSQL is the cash part of order o paid another way in advance (P1):
// topup_cash, less what of it is the courier's to have back (PS12), which is
// no part of what the order's methods took.
var topupSQL = `(CASE WHEN o.topup_cash > 0 THEN GREATEST(0, o.topup_cash - ` + courierOverSQL + `) ELSE 0 END)`

// overpaidSQL is what order o took in from its customer beyond what it comes
// to: paid in advance and from a store balance, less what it comes to. A
// balance gets its part back by itself when the order gets smaller or is
// cancelled (settleTenders, closeOrder), so this is money paid in advance.
// What an outside courier handed over is not the customer's (PS12).
var overpaidSQL = `(CASE WHEN ` + prepaidSQL + ` THEN GREATEST(0, o.amount_received + o.credit_paid - ` + prepaidCostSQL + `)
	- ` + courierOverSQL + ` ELSE 0 END)`

// overpaidBackSQL is what of it the staff gave back to the customer.
const overpaidBackSQL = `COALESCE((SELECT sum(x.amount) FROM order_overpaid_refunds x WHERE x.order_id = o.id AND x.payee = 'customer'), 0)`

// owedBackSQL: order o took in more from its customer than went back. The
// second line says less, in words the index orders_overpaid (migration 00430)
// has: without it every order ever paid in advance was gone through each time
// (docs/PERFORMANCE_DESIGN.md P10).
var owedBackSQL = `(` + prepaidSQL + `
	AND o.amount_received + o.credit_paid > ` + prepaidCostSQL + `
	AND ` + overpaidSQL + ` > ` + overpaidBackSQL + `)`

// PayeeCustomer, PayeeCourier: whose money an order took in too much of, and
// who has it back (order_overpaid_refunds.payee).
const (
	PayeeCustomer = "customer"
	PayeeCourier  = "courier"
)

// OverpaidRefund is money paid in advance given back to the customer, or
// what an outside courier handed over too much given back to the courier.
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

// courierOverFinal says what the courier handed over too much cannot change
// any more: it delivered the order. On the way the address, and its fee, can
// still change (GZ9); a courier called off or back with the order has all it
// handed over back by itself (courierPaysBack).
func courierOverFinal(acceptance, fulfillment string) bool {
	return acceptance == "accepted" && fulfillment == "delivered"
}

// loadOverpaid fills in what each order took in too much, from its customer
// and from an outside courier, and what of each went back.
func loadOverpaid(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT o.id, `+overpaidSQL+`, `+courierOverSQL+`, COALESCE(`+courierJobSQL("cash")+`, 0),
			COALESCE(`+courierJobSQL("service")+`, '') FROM orders o
		WHERE o.id = ANY($1) AND o.amount_received IS NOT NULL AND o.order_type <> 'platform' AND o.service_type <> 'dine_in'`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, over, courier, cash int64
		var by string
		if err := rows.Scan(&id, &over, &courier, &cash, &by); err != nil {
			rows.Close()
			return err
		}
		byID[id].Overpaid, byID[id].CourierOver = over, courier
		if courier > 0 {
			byID[id].CourierOverCash, byID[id].CourierOverBy = cash, by
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT x.id, x.order_id, x.amount, x.pay_type, x.method, x.note,
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = x.refunded_by), ''), x.created_at, x.payee
		FROM order_overpaid_refunds x WHERE x.order_id = ANY($1) ORDER BY x.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r OverpaidRefund
		var orderID int64
		var payee string
		if err := rows.Scan(&r.ID, &orderID, &r.Amount, &r.PayType, &r.Method, &r.Note, &r.By, &r.At, &payee); err != nil {
			return err
		}
		o := byID[orderID]
		if payee == PayeeCourier {
			o.CourierOverRefunds = append(o.CourierOverRefunds, r)
			o.CourierOverBack += r.Amount
			continue
		}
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
		if o.CourierOverRefunds == nil {
			o.CourierOverRefunds = []OverpaidRefund{}
		}
		o.OverpaidOwed = max(0, o.Overpaid-o.OverpaidBack)
		o.OverpaidOpen = o.OverpaidOwed > 0 && overpaidFinal(o.AcceptanceStatus, o.FulfillmentStatus)
		o.CourierOverOwed = max(0, o.CourierOver-o.CourierOverBack)
		o.CourierOverOpen = o.CourierOverOwed > 0 && courierOverFinal(o.AcceptanceStatus, o.FulfillmentStatus)
	}
	return nil
}

// OverpaidInput is what the staff say they gave back.
type OverpaidInput struct {
	// Amount is what went back; nil gives back all that is owed.
	Amount *int64 `json:"amount"`
	Note   string `json:"note"`
	// To is who had it back: the customer who paid in advance ("" or
	// "customer", P6), or the outside courier that handed over too much
	// ("courier", PS12).
	To      string `json:"to"`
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
// recorded once the customer has the order, for at most what is owed. To an
// outside courier (in.To "courier", PS12) it records what the courier handed
// over too much going back to it, in cash as it came, once it delivered.
func (a *App) RefundOverpaid(ctx context.Context, orderID int64, in OverpaidInput, actor Actor) (*Order, error) {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("note is too long")
	}
	switch in.To {
	case "":
		in.To = PayeeCustomer
	case PayeeCustomer, PayeeCourier:
	default:
		return nil, ErrValidation("to is customer or courier")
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
		if in.To == PayeeCourier {
			if err := courierOverBack(ctx, tx, o, in, actor, &rec); err != nil {
				return err
			}
			return idemSave(ctx, tx, scope, in.IdemKey, rec)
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
		if err := a.payerTold(ctx, tx, o.ID, "pay_ask_given"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// courierOverBack records, in RefundOverpaid's transaction, what the outside
// courier of order o handed over too much going back to it (PS12): once it
// delivered, at most what is still owed, in cash from the drawer, as it came
// in.
func courierOverBack(ctx context.Context, tx pgx.Tx, o *lockedOrder, in OverpaidInput, actor Actor, rec *overpaidRecord) error {
	var over, back int64
	var service string
	if err := tx.QueryRow(ctx, `SELECT `+courierOverSQL+`, `+courierBackSQL+`, COALESCE(`+courierJobSQL("service")+`, '')
		FROM orders o WHERE o.id=$1`, o.ID).Scan(&over, &back, &service); err != nil {
		return err
	}
	owed := over - back
	if owed <= 0 {
		return Err(http.StatusConflict, "NOT_OVERPAID", "no courier handed over more than this order came to")
	}
	if !courierOverFinal(o.Acceptance, o.Fulfillment) {
		return Err(http.StatusConflict, "OVERPAID_NOT_YET",
			"give the difference back once the courier delivered the order: its address and fee can still change before that")
	}
	amount := owed
	if in.Amount != nil {
		amount = *in.Amount
	}
	if amount <= 0 || amount > owed {
		return ErrValidation("the amount must be more than 0 and at most what is owed")
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	if err := tx.QueryRow(ctx, `INSERT INTO order_overpaid_refunds (order_id, branch_id, amount, pay_type, method, note, refunded_by, payee)
		VALUES ($1,$2,$3,'cash','cash',$4,$5,$6) RETURNING id`, o.ID, o.BranchID, amount, in.Note, by, PayeeCourier).Scan(&rec.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
		return err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.over_refunded", map[string]any{"amount": amount, "owed": owed,
		"service": service, "note": in.Note}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
}

// OverpaidOrder is an order that still owes its customer money paid in
// advance, or its outside courier what it handed over too much (To
// "courier", Courier its platform as typed), on the cash page.
type OverpaidOrder struct {
	OrderID     int64     `json:"order_id"`
	PublicNo    string    `json:"public_no"`
	ServiceType string    `json:"service_type"`
	PayType     string    `json:"pay_type"`
	Method      string    `json:"method"`
	Received    int64     `json:"received"` // paid in advance and from a balance; a courier: the cash it handed over
	Total       int64     `json:"total"`    // what it comes to: 0 once cancelled; a courier: what of its cash the order needs
	Overpaid    int64     `json:"overpaid"`
	Back        int64     `json:"back"`
	Owed        int64     `json:"owed"`
	Open        bool      `json:"open"`      // it can be given back now
	Cancelled   bool      `json:"cancelled"` // cancelled or rejected: all of it goes back
	PaidAt      time.Time `json:"paid_at"`
	To          string    `json:"to"`                // customer, or courier (PS12)
	Courier     string    `json:"courier,omitempty"` // the courier's platform, as typed
	// Payer is the friend who paid it: the money is theirs to have back (DF12)
	Payer string `json:"payer,omitempty"`
}

// OverpaidOrders lists the store's orders that still owe their customer
// money paid in advance, oldest first, then those that owe an outside
// courier what it handed over too much (PS12).
func (a *App) OverpaidOrders(ctx context.Context, branchID int64) ([]OverpaidOrder, error) {
	out, err := a.overpaidOrders(ctx, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.public_no, o.service_type, COALESCE(`+courierJobSQL("cash")+`, 0),
			`+courierOverSQL+`, `+courierBackSQL+`, o.acceptance_status, o.fulfillment_status, COALESCE(o.paid_at, o.created_at),
			COALESCE(`+courierJobSQL("service")+`, '')
		FROM orders o WHERE o.branch_id = $1 AND o.id IN (SELECT j.order_id FROM courier_jobs j WHERE j.branch_id = $1 AND j.paid_in
				AND j.status IN ('active', 'done'))
			AND `+courierOverSQL+` > `+courierBackSQL+`
		ORDER BY COALESCE(o.paid_at, o.created_at), o.id LIMIT 500`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		x := OverpaidOrder{PayType: "cash", Method: "cash", To: PayeeCourier}
		var acceptance, fulfillment string
		if err := rows.Scan(&x.OrderID, &x.PublicNo, &x.ServiceType, &x.Received, &x.Overpaid, &x.Back, &acceptance,
			&fulfillment, &x.PaidAt, &x.Courier); err != nil {
			return nil, err
		}
		// what the courier handed over, and what of it the order needs
		x.Total = x.Received - x.Overpaid
		x.Owed = x.Overpaid - x.Back
		x.Open = courierOverFinal(acceptance, fulfillment)
		out = append(out, x)
	}
	return out, rows.Err()
}

// overpaidOrders are the orders that still owe their customer money paid in
// advance (P6).
func (a *App) overpaidOrders(ctx context.Context, branchID int64) ([]OverpaidOrder, error) {
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.public_no, o.service_type, o.pay_type,
			COALESCE(NULLIF(o.pay_method, ''), o.pay_type), o.amount_received + o.credit_paid, `+prepaidCostSQL+`,
			`+overpaidSQL+`, `+overpaidBackSQL+`, o.acceptance_status, o.fulfillment_status, COALESCE(o.paid_at, o.created_at),
			COALESCE(w.nickname, ''), COALESCE(w.phone, '')
		FROM orders o LEFT JOIN customers w ON w.id = o.payer_customer_id WHERE o.branch_id = $1 AND `+owedBackSQL+`
		ORDER BY COALESCE(o.paid_at, o.created_at), o.id LIMIT 500`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OverpaidOrder{}
	for rows.Next() {
		var x OverpaidOrder
		var acceptance, fulfillment, name, phone string
		if err := rows.Scan(&x.OrderID, &x.PublicNo, &x.ServiceType, &x.PayType, &x.Method, &x.Received, &x.Total,
			&x.Overpaid, &x.Back, &acceptance, &fulfillment, &x.PaidAt, &name, &phone); err != nil {
			return nil, err
		}
		x.Owed = x.Overpaid - x.Back
		x.Cancelled = acceptance == "cancelled" || acceptance == "rejected"
		x.Open = overpaidFinal(acceptance, fulfillment)
		x.To, x.Payer = PayeeCustomer, payerName(name, phone)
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
