package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The discount at checkout after the rider set off, and what the rider
// collects at the door (docs/CASH_CHANGE_DESIGN.md §4, batch 1; rules LQ1–LQ3
// and LQ11 of docs/PRICING_CHECK.md §2.2k).
//
// A delivery of the store's own riders takes a new discount on its way
// (out_for_delivery, arrived, or failed before it goes again) until it is
// delivered, unless the rider already took money at the door (COLLECTED). It
// is priced as before (loadMoney → withAdjust → saveMoney, the order's own
// promotion, coupons and fee). After the rider set off it needs a reason, it
// only goes down, and it is written down with the order's changes
// (order_changes, reason "discount") with what is left to take at the door
// before and after: the rider is pushed the new amount and has to say they
// saw it, the customer is told what they pay now. An order paid in advance
// takes a lower amount too, before or after it left: what the store balance
// paid beyond it goes back (P4), what was paid otherwise is owed back (P6).
// A platform's order never does (D10). The rider says what the page showed
// to collect when they say it was delivered (expect_due): another amount now
// is refused (AMOUNT_CHANGED) and nothing is recorded.

// FieldAmount is the change field of a discount after the rider set off:
// what is left to take at the door before and after, in cents.
const FieldAmount = "amount"

// riderOnWay are a delivery's states from the rider taking it until it is
// delivered: the discount can still change then (LQ1).
var riderOnWay = []string{"out_for_delivery", "arrived", "delivery_failed"}

// adjustFacts is what decides whether an order's discount can change now.
type adjustFacts struct {
	Kind, ServiceType, OrderType            string
	Acceptance, Fulfillment, Payment, PayBy string
	// Collected: the rider took money at the door for it
	Collected bool
}

// adjustWhy says why staff can no longer change the order's discount at
// checkout ("" when they can) and whether the rider has set off with it.
func adjustWhy(f adjustFacts) (departed bool, why string) {
	if f.OrderType == TypePlatform {
		return false, "platform"
	}
	lo := &lockedOrder{Kind: f.Kind, ServiceType: f.ServiceType, Acceptance: f.Acceptance, Fulfillment: f.Fulfillment}
	if open, w := addonOpen(lo); !open {
		if w != "handed_off" || f.Kind != KindGoods || f.ServiceType != "delivery" || f.Acceptance != "accepted" ||
			!slices.Contains(riderOnWay, f.Fulfillment) {
			return false, w
		}
		departed = true
		if f.Collected {
			return true, "collected"
		}
	}
	// paid already: only what was paid in advance can be given back (P4, P6)
	if f.Payment == "paid" && f.PayBy != "prepaid" {
		return departed, "paid"
	}
	return departed, ""
}

// adjustable says whether staff may still change the order's discount at
// checkout, and whether the rider has set off with it.
func adjustable(ctx context.Context, q Querier, o *lockedOrder) (bool, error) {
	f := adjustFacts{Kind: o.Kind, ServiceType: o.ServiceType, Acceptance: o.Acceptance, Fulfillment: o.Fulfillment,
		Payment: o.Payment}
	if err := q.QueryRow(ctx, `SELECT order_type, payment_method, EXISTS (SELECT 1 FROM cash_collections c WHERE c.order_id = o.id)
		FROM orders o WHERE o.id=$1`, o.ID).Scan(&f.OrderType, &f.PayBy, &f.Collected); err != nil {
		return false, err
	}
	departed, why := adjustWhy(f)
	switch why {
	case "":
		return departed, nil
	case "collected":
		return true, Err(http.StatusConflict, "COLLECTED", "the rider already took the money at the door")
	case "paid":
		return departed, ErrInvalidState("the order was already paid")
	}
	return departed, ErrD(http.StatusConflict, "INVALID_STATE", "the order can no longer be changed", map[string]any{"why": why})
}

// setAdjustOpen says on each order whether its discount can still change and
// whether the rider has set off with it (the order page's button).
func setAdjustOpen(o *Order) {
	departed, why := adjustWhy(adjustFacts{Kind: o.Kind, ServiceType: o.ServiceType, OrderType: o.OrderType,
		Acceptance: o.AcceptanceStatus, Fulfillment: o.FulfillmentStatus, Payment: o.PaymentStatus, PayBy: o.PaymentMethod,
		Collected: o.Cash != nil})
	o.AdjustOpen, o.AdjustDeparted = why == "", departed && why == ""
}

// AdjustPreview is the order priced with a discount at checkout and, where
// the discount can change now, what it does to what is left to take.
type AdjustPreview struct {
	Totals
	Door *AdjustDoor `json:"door,omitempty"`
}

// AdjustDoor is what a new discount does to what is left to take (§4.3): at
// the door (or the counter), back to the store balance, paid in advance too
// much; the rider carrying it and the cash they hold.
type AdjustDoor struct {
	// Departed: the rider set off with it (a reason is needed, the amount
	// only goes down, the rider is told); SetOffAt when.
	Departed bool       `json:"departed"`
	SetOffAt *time.Time `json:"set_off_at,omitempty"`
	Rider    string     `json:"rider,omitempty"`
	// TotalFrom is what the order comes to now.
	TotalFrom int64 `json:"total_from"`
	// CollectFrom, CollectTo: left to take at the door (or the counter) now
	// and with the discount.
	CollectFrom int64 `json:"collect_from"`
	CollectTo   int64 `json:"collect_to"`
	// CreditBack: what goes back to the customer's store balance (P4).
	CreditBack int64 `json:"credit_back"`
	// OverpaidFrom, OverpaidTo: paid in advance beyond the amount, to give
	// back once the customer has it (P6).
	OverpaidFrom int64 `json:"overpaid_from"`
	OverpaidTo   int64 `json:"overpaid_to"`
	// CourierOverFrom, CourierOverTo: what the outside courier handed over
	// as it left beyond what the order comes to, to give back to the courier
	// once it delivered (PS12).
	CourierOverFrom int64 `json:"courier_over_from"`
	CourierOverTo   int64 `json:"courier_over_to"`
	// RiderCash is the store's cash the rider holds (LQ10): taken at doors
	// and not handed in, and the change float out (RiderFloat, LQ8).
	RiderCash  int64 `json:"rider_cash"`
	RiderFloat int64 `json:"rider_float"`
}

// PreviewOrderAdjust prices an order with a discount at checkout, without
// saving it: the discount is given in a transaction that is rolled back.
func (a *App) PreviewOrderAdjust(ctx context.Context, orderID int64, j Adjust) (*AdjustPreview, error) {
	if err := j.validate(); err != nil {
		return nil, err
	}
	out := &AdjustPreview{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		m, err := loadMoney(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		p, err := m.withAdjust(j)
		if err != nil {
			return err
		}
		out.Totals = p.Totals
		departed, err := adjustable(ctx, tx, o)
		if err != nil {
			// priced all the same; nothing more to say
			return errQuoted
		}
		d := &AdjustDoor{Departed: departed, TotalFrom: o.Total}
		var credit0, credit1 int64
		if _, credit0, d.OverpaidFrom, err = paySide(ctx, tx, o.ID); err != nil {
			return err
		}
		if d.CourierOverFrom, err = courierOverOf(ctx, tx, o.ID); err != nil {
			return err
		}
		if d.CollectFrom, err = cashDoorDue(ctx, tx, o.ID); err != nil {
			return err
		}
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, o.BranchID))
		if err != nil {
			return err
		}
		if err := saveMoney(ctx, tx, b, o.ID, p, false); err != nil {
			return err
		}
		if _, credit1, d.OverpaidTo, err = paySide(ctx, tx, o.ID); err != nil {
			return err
		}
		if d.CourierOverTo, err = courierOverOf(ctx, tx, o.ID); err != nil {
			return err
		}
		if d.CollectTo, err = cashDoorDue(ctx, tx, o.ID); err != nil {
			return err
		}
		d.CreditBack = max(0, credit0-credit1)
		if departed {
			var taken int64
			if err := tx.QueryRow(ctx, `SELECT o.handed_off_at, COALESCE(u.display_name, ''),
					COALESCE((SELECT sum(c.amount_collected + c.change_in) FROM cash_collections c WHERE c.branch_id = o.branch_id
						AND c.rider_id = t.rider_id AND c.reconcile_status = 'pending'), 0)::bigint,
					COALESCE((SELECT sum(f.amount) FROM rider_floats f WHERE f.branch_id = o.branch_id
						AND f.rider_id = t.rider_id AND f.status = 'out'), 0)::bigint
				FROM orders o LEFT JOIN delivery_tasks t ON t.id = (SELECT max(x.id) FROM delivery_tasks x WHERE x.order_id = o.id
					AND x.status <> 'cancelled')
				LEFT JOIN users u ON u.id = t.rider_id WHERE o.id=$1`, o.ID).Scan(&d.SetOffAt, &d.Rider, &taken, &d.RiderFloat); err != nil {
				return err
			}
			d.RiderCash = taken + d.RiderFloat
		}
		out.Door = d
		return errQuoted
	})
	if err != nil && err != errQuoted {
		return nil, err
	}
	return out, nil
}

// errAmountUp: after the rider set off, or once paid, the amount only goes
// down (LQ1, LQ11).
func errAmountUp(from, to int64) error {
	return ErrD(http.StatusConflict, "AMOUNT_UP", "after the rider set off, or once paid, the amount to pay only goes down",
		map[string]any{"total": from, "new_total": to})
}

// ChangeAmount is what a discount after the rider set off moved (§4.3):
// left to take at the door and the amount to pay, before and after, and why.
type ChangeAmount struct {
	CollectFrom int64  `json:"collect_from"`
	CollectTo   int64  `json:"collect_to"`
	TotalFrom   int64  `json:"total_from"`
	TotalTo     int64  `json:"total_to"`
	Why         string `json:"why"`
}

// amountChange reads a discount change's amounts back from its row.
func amountChange(raw []byte, totalFrom, totalTo *int64, why string) *ChangeAmount {
	var diff []FieldChange
	_ = json.Unmarshal(raw, &diff)
	c := &ChangeAmount{Why: why}
	if totalFrom != nil && totalTo != nil {
		c.TotalFrom, c.TotalTo = *totalFrom, *totalTo
	}
	for _, d := range diff {
		if d.Field == FieldAmount {
			c.CollectFrom, _ = strconv.ParseInt(d.From, 10, 64)
			c.CollectTo, _ = strconv.ParseInt(d.To, 10, 64)
		}
	}
	return c
}

// amountChanged writes down a discount given after the rider set off (LQ2):
// the change row (id reserved before the money moved, the ledger's line
// points at it), the order's "changed" time, the rider's push and the
// customer's message. collect0 is what was left to take at the door before.
func (a *App) amountChanged(ctx context.Context, tx pgx.Tx, o *lockedOrder, changeID, collect0, totalTo int64, why string,
	actor Actor) (int64, error) {
	collect1, err := cashDoorDue(ctx, tx, o.ID)
	if err != nil {
		return 0, err
	}
	var riderID int64
	var currency, no, brand string
	var customerID *int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT max(t.rider_id) FROM delivery_tasks t WHERE t.order_id = o.id
			AND t.status IN ('assigned', 'picked_up', 'arrived')), 0), o.currency, o.public_no,
			CASE WHEN (SELECT count(*) FROM brands x WHERE x.branch_id = o.branch_id) > 1 THEN o.brand_name ELSE '' END,
			o.customer_id
		FROM orders o WHERE o.id=$1`, o.ID).
		Scan(&riderID, &currency, &no, &brand, &customerID); err != nil {
		return 0, err
	}
	diff, _ := json.Marshal([]FieldChange{{Field: FieldAmount, From: strconv.FormatInt(collect0, 10),
		To: strconv.FormatInt(collect1, 10)}})
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	told := customerID != nil
	if _, err := tx.Exec(ctx, `INSERT INTO order_changes (id, order_id, branch_id, actor_type, actor_id, reason, reason_note, fields,
			rider_id, told_customer, total_from, total_to)
		VALUES ($1, $2, $3, CASE WHEN (SELECT kind FROM users WHERE id = $4) = 'api' THEN 'key' ELSE 'staff' END, $4, 'discount',
			$5, $6, NULLIF($7::bigint, 0), $8, $9, $10)`,
		changeID, o.ID, o.BranchID, by, why, diff, riderID, told, o.Total, totalTo); err != nil {
		return 0, wrap("write the amount change", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET details_changed_at=now() WHERE id=$1`, o.ID); err != nil {
		return 0, err
	}
	if told {
		// the message box only: no text of its own (§4.3)
		if err := a.notifyCustomerWith(ctx, tx, o.ID, "amount_changed",
			&orderNews{Amount: &orderNewsAmount{From: o.Total, To: totalTo, Currency: currency}}); err != nil {
			return 0, err
		}
	}
	if riderID != 0 {
		var has bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices WHERE user_id=$1)`, riderID).Scan(&has); err != nil {
			return 0, err
		}
		if has {
			// "MAK-0123 · 💵 ₱399 → ₱364 · 送晚了": what to take at the door now
			body := strings.Join([]string{strings.TrimSpace(brand + " " + no),
				"💵 " + fmtMoney(collect0, currency) + " → " + fmtMoney(collect1, currency), why}, " · ")
			if r := []rune(body); len(r) > 160 {
				body = string(r[:159]) + "…"
			}
			title := "sys.push.rider.amount_changed"
			if short, err := tenderShort(ctx, tx, o.ID, collect1); err != nil {
				return 0, err
			} else if short {
				title = "sys.push.rider.tender_short" // LQ7
			}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: riderID, Message: PushMessage{
				TitleKey: title, Body: body, Tag: fmt.Sprintf("order-%d", o.ID), URL: "/work"}}); err != nil {
				return 0, err
			}
		}
	}
	return riderID, nil
}

// doorDue is what is left to take at the door for the order now, worked out
// as the rider's page shows it (Order.Due while unpaid): nothing once paid.
func doorDue(ctx context.Context, tx pgx.Tx, orderID int64) (int64, error) {
	var due int64
	err := tx.QueryRow(ctx, `SELECT CASE WHEN payment_status = 'paid' THEN 0
		ELSE GREATEST(0, total - credit_paid - pack_paid - COALESCE(amount_received, 0)) END FROM orders WHERE id=$1`,
		orderID).Scan(&due)
	return due, err
}

// errAmountChanged: the rider's page showed another amount to collect than
// the order has now (LQ3): nothing is recorded, the page reads it again.
func errAmountChanged(expected, due int64) error {
	return ErrD(http.StatusConflict, "AMOUNT_CHANGED", "the amount to collect changed: collect the new amount",
		map[string]any{"expected": expected, "due": due})
}
