package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A rider back at the store (docs/DISPATCH_DESIGN.md §8, Q11; rules PS1–PS4
// in docs/PRICING_CHECK.md §2.2k): the desk confirms for them, in one go,
// the orders they still carry, delivered with what was taken at the door or
// failed and brought back; and someone who keeps the cash takes in all the
// cash the rider holds with one tap, when what was counted is exactly that.

// doorDueSQL is what is to be collected at the door of an order, as the desk
// shows it (the order's Due; nothing once paid): the amount to pay, less
// what a store balance and session cards paid and what was paid in advance.
const doorDueSQL = `CASE WHEN payment_status <> 'unpaid' THEN 0
	ELSE GREATEST(0, total - credit_paid - pack_paid - COALESCE(amount_received, 0)) END`

// doorDue is the same of an order read: what the desk adds up under a
// column (PS1). A delivery platform's order is the platform's to collect.
func doorDue(o *Order) int64 {
	if o.PaymentStatus != "unpaid" || o.OrderType == TypePlatform {
		return 0
	}
	return o.Due
}

// BackOrder is one order a rider back at the store carried: delivered, with
// the cash taken at the door (or paid online at the door), or failed and
// brought back with the reason. Due is what the desk showed was to collect;
// it changed meanwhile, nothing is recorded (AMOUNT_CHANGED).
type BackOrder struct {
	OrderID   int64     `json:"order_id"`
	Outcome   string    `json:"outcome"`
	Due       int64     `json:"due"`
	Collected int64     `json:"collected"`
	Pay       *PayInput `json:"pay"`
	Reason    string    `json:"reason"`
}

// RiderBackInput is what the desk confirms for a rider back at the store.
type RiderBackInput struct {
	Orders []BackOrder `json:"orders"`
}

// RiderCash is the store's cash a rider holds: what they took at the door
// and have not handed back (cash collections still pending), in how many
// collections (PS1, PS3).
type RiderCash struct {
	Owed    int64 `json:"owed"`
	Pending int   `json:"pending"`
}

// RiderBackResult is the orders as they are now, and the cash the rider
// holds after them.
type RiderBackResult struct {
	Orders []*Order `json:"orders"`
	RiderCash
}

// RiderBack confirms, for the rider, the orders they carried (PS2): each
// as the rider's own tap at the door would, under the rider's name (the
// cash is in their hands) and on the day it is tapped (P3), without where
// it was handed over. One that cannot be is named and none is recorded.
// An order the rider already finished the same way is passed over.
func (a *App) RiderBack(ctx context.Context, branchID, riderID int64, idemKey string, in RiderBackInput, actor Actor) (*RiderBackResult, error) {
	if riderID == 0 {
		return nil, ErrValidation("pick a rider")
	}
	if len(in.Orders) == 0 || len(in.Orders) > dispatchBatchMax {
		return nil, ErrValidation(fmt.Sprintf("confirm 1 to %d orders", dispatchBatchMax))
	}
	picks := slices.Clone(in.Orders)
	// one lock order for every desk (as BatchAssign)
	sort.Slice(picks, func(i, j int) bool { return picks[i].OrderID < picks[j].OrderID })
	ids := make([]int64, len(picks))
	for i := range picks {
		p := &picks[i]
		ids[i] = p.OrderID
		if i > 0 && p.OrderID == picks[i-1].OrderID {
			return nil, ErrValidation("an order is confirmed twice")
		}
		switch p.Outcome {
		case "delivered":
			if err := deliverInput(p.Collected, p.Pay); err != nil {
				return nil, err
			}
		case "failed":
			p.Reason = strings.TrimSpace(p.Reason)
			if p.Reason == "" {
				return nil, ErrValidation("say why it was not delivered")
			}
			if len([]rune(p.Reason)) > 200 {
				return nil, ErrValidation("reason is too long")
			}
		default:
			return nil, ErrValidation("outcome is delivered or failed")
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("rider-back:%d:%d", branchID, riderID), idemKey, in, func() error {
			for _, p := range picks {
				if err := a.backOne(ctx, tx, branchID, riderID, p, actor); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	orders, err := queryOrders(ctx, a.DB, `o.id = ANY($1) ORDER BY o.id`, ids)
	if err != nil {
		return nil, err
	}
	cash, err := a.RiderCashHeld(ctx, branchID, riderID)
	if err != nil {
		return nil, err
	}
	return &RiderBackResult{Orders: orders, RiderCash: *cash}, nil
}

// backOne confirms one order of a rider back at the store.
func (a *App) backOne(ctx context.Context, tx pgx.Tx, branchID, riderID int64, p BackOrder, actor Actor) error {
	o, err := lockOrder(ctx, tx, p.OrderID)
	if err != nil {
		return err
	}
	if o.BranchID != branchID {
		return ErrNotFound
	}
	var no, status string
	var taskID, owner int64
	err = tx.QueryRow(ctx, `SELECT o.public_no, t.id, t.rider_id, t.status FROM orders o
		JOIN delivery_tasks t ON t.order_id = o.id WHERE o.id=$1 FOR UPDATE OF t`, o.ID).Scan(&no, &taskID, &owner, &status)
	if isNoRows(err) || err == nil && owner != riderID {
		return aboutOrder(Err(http.StatusConflict, "NOT_THEIRS", "this rider does not carry the order"), o.ID, no)
	} else if err != nil {
		return err
	}
	switch {
	case p.Outcome == "delivered" && status == "delivered", p.Outcome == "failed" && status == "failed":
		// the rider tapped it on the phone meanwhile
		return nil
	case status != "picked_up" && status != "arrived":
		return aboutOrder(ErrInvalidState("the rider does not carry this order now"), o.ID, no)
	}
	if p.Outcome == "failed" {
		if err := failTx(ctx, tx, o, taskID, riderID, p.Reason, actor); err != nil {
			return aboutOrder(err, o.ID, no)
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	}
	var due int64
	if err := tx.QueryRow(ctx, `SELECT `+doorDueSQL+` FROM orders WHERE id=$1`, o.ID).Scan(&due); err != nil {
		return err
	}
	if due != p.Due {
		return aboutOrder(ErrD(http.StatusConflict, "AMOUNT_CHANGED", "what is due at the door changed",
			map[string]any{"due": due}), o.ID, no)
	}
	if err := a.deliverTx(ctx, tx, o, taskID, riderID, p.Collected, p.Pay, actor); err != nil {
		return aboutOrder(err, o.ID, no)
	}
	return nil
}

// RiderCashHeld is the store's cash the rider holds at the branch: taken at
// the door, not handed back yet (PS1), whatever day it was taken.
func (a *App) RiderCashHeld(ctx context.Context, branchID, riderID int64) (*RiderCash, error) {
	c := &RiderCash{}
	err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount_collected), 0)::bigint, count(*)::int FROM cash_collections
		WHERE branch_id=$1 AND rider_id=$2 AND reconcile_status='pending'`, branchID, riderID).Scan(&c.Owed, &c.Pending)
	return c, err
}

// HandInResult is a hand-in done: what the rider held, what was counted
// (the same), and how many collections it closed.
type HandInResult struct {
	Owed     int64 `json:"owed"`
	Returned int64 `json:"returned"`
	Count    int   `json:"count"`
}

// HandIn takes in all the cash the rider holds with one tap (PS3): only
// when what was counted is exactly what they hold, each collection then
// handed back in full, in the cash box from this moment (P3). Counted
// otherwise, nothing changes: the difference is not spread over the
// orders, they are handed in one by one on the cash page.
func (a *App) HandIn(ctx context.Context, branchID, riderID int64, idemKey string, returned int64, actor Actor) (*HandInResult, error) {
	if returned < 0 {
		return nil, ErrValidation("returned must not be negative")
	}
	out := &HandInResult{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("hand-in:%d:%d", branchID, riderID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(returned), out); err != nil || replayed {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, amount_collected FROM cash_collections
			WHERE branch_id=$1 AND rider_id=$2 AND reconcile_status='pending' ORDER BY id FOR UPDATE`, branchID, riderID)
		if err != nil {
			return err
		}
		type held struct{ id, amount int64 }
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (held, error) {
			var h held
			return h, r.Scan(&h.id, &h.amount)
		})
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return Err(http.StatusConflict, "NOTHING_HELD", "the rider holds no cash of the store")
		}
		var owed int64
		for _, h := range list {
			owed += h.amount
		}
		if returned != owed {
			return ErrD(http.StatusConflict, "HAND_IN_DIFF", "what was counted is not what the rider holds: hand it in order by order on the cash page",
				map[string]any{"owed": owed, "returned": returned, "diff": owed - returned})
		}
		for _, h := range list {
			if err := reconcileTx(ctx, tx, h.id, h.amount, "", actor, map[string]any{"hand_in": true}); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "cash.hand_in",
			map[string]any{"rider_id": riderID, "owed": owed, "count": len(list)}); err != nil {
			return err
		}
		*out = HandInResult{Owed: owed, Returned: returned, Count: len(list)}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
