package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"

	"github.com/jackc/pgx/v5"
)

// A rider back at the store (docs/DISPATCH_DESIGN.md §8, Q11; rules PS1–PS4
// in docs/PRICING_CHECK.md §2.2l): the desk confirms for them, in one go,
// the orders they still carry, delivered with what was taken at the door or
// failed and brought back; and someone who keeps the cash takes in all the
// cash the rider holds with one tap, when what was counted is exactly that.

// boardDue is what is to be collected at the door of an order read for the
// desk, the same as cashDoorDue (cash_round.go) works it out in a
// transaction: the order's Due, in cash taken to the smallest unit of the
// country (CashDue, LQ4), nothing once paid. The desk adds these up under a
// column (PS1). A delivery platform's order is the platform's to collect.
func boardDue(o *Order) int64 {
	if o.PaymentStatus == "paid" || o.OrderType == TypePlatform {
		return 0
	}
	if o.CashDue != nil {
		return *o.CashDue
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
	// Given is what the customer handed over in cash, when the desk says
	// so instead of Collected (what is taken is then that, at most what is
	// due), and ChangeTo another way the change was given at the door
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.7; DoorCash).
	Given    *int64 `json:"given"`
	ChangeTo string `json:"change_to"`
	// Code is why it failed (FailCodes), Reason the words with it
	// (docs/DELIVERY_FAIL_DESIGN.md §4.1).
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// RiderBackInput is what the desk confirms for a rider back at the store.
type RiderBackInput struct {
	Orders []BackOrder `json:"orders"`
}

// RiderCash is the store's cash a rider holds: what they took at the door
// and have not handed back (cash collections still pending), in how many
// collections (PS1, PS3); the change of the orders they were given and
// still have (Float, LQ8, PS8), of it FloatBack to hand in now (of the
// orders they no longer carry, the rest they give change with still), and
// the cash in their hands (Held = Owed + Float, LQ10); Short is the gap of
// change that came back short, still in their name (not in their hands).
type RiderCash struct {
	Owed      int64 `json:"owed"`
	Pending   int   `json:"pending"`
	Float     int64 `json:"float"`
	FloatBack int64 `json:"float_back"`
	Held      int64 `json:"held"`
	Short     int64 `json:"short"`
}

// RiderBackResult is the orders as they are now, the ones passed over
// (their amounts do not check, MONEY_CHECK) and the cash the rider holds
// after them.
type RiderBackResult struct {
	Orders  []*Order      `json:"orders"`
	Skipped []BackSkipped `json:"skipped"`
	RiderCash
}

// BackSkipped is an order of a rider back at the store that was not
// recorded with the rest: no cash is taken for an order whose amounts do
// not check (LQ5, review 4985cb9 B2-1); it stays on the road for the
// platform to look at.
type BackSkipped struct {
	OrderID  int64  `json:"order_id"`
	PublicNo string `json:"public_no"`
	Code     string `json:"code"`
}

// RiderBack confirms, for the rider, the orders they carried (PS2): each
// as the rider's own tap at the door would, under the rider's name (the
// cash is in their hands) and on the day it is tapped (P3), without where
// it was handed over. One that cannot be is named and none is recorded,
// but for an order whose amounts do not check (MONEY_CHECK): that one is
// passed over and named, the rest recorded (brian 2026-12-17, review
// 4985cb9 B2-1); all of them so, it is refused as one would be.
// An order the rider already finished the same way is passed over.
func (a *App) RiderBack(ctx context.Context, branchID, riderID int64, idemKey string, in RiderBackInput, actor Actor) (*RiderBackResult, error) {
	if riderID == 0 {
		return nil, ErrValidation("pick a rider")
	}
	if len(in.Orders) == 0 || len(in.Orders) > dispatchBatchMax {
		return nil, ErrValidation(fmt.Sprintf("confirm 1 to %d orders", dispatchBatchMax))
	}
	picks, ids, err := backPicks(in.Orders)
	if err != nil {
		return nil, err
	}
	scope := fmt.Sprintf("rider-back:%d:%d", branchID, riderID)
	var skipped []BackSkipped
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		skipped = []BackSkipped{}
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &skipped); err != nil || replayed {
			return err
		}
		if skipped, err = a.backAllTx(ctx, tx, branchID, riderID, picks, actor); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, skipped)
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
	return &RiderBackResult{Orders: orders, Skipped: skipped, RiderCash: *cash}, nil
}

// backPicks checks the orders of a rider back at the store and puts them
// in one lock order for every desk (as BatchAssign).
func backPicks(in []BackOrder) ([]BackOrder, []int64, error) {
	picks := slices.Clone(in)
	sort.Slice(picks, func(i, j int) bool { return picks[i].OrderID < picks[j].OrderID })
	ids := make([]int64, len(picks))
	for i := range picks {
		p := &picks[i]
		ids[i] = p.OrderID
		if i > 0 && p.OrderID == picks[i-1].OrderID {
			return nil, nil, ErrValidation("an order is confirmed twice")
		}
		switch p.Outcome {
		case "delivered":
			if err := deliverInput(p.Collected, p.Pay); err != nil {
				return nil, nil, err
			}
			if p.Given != nil {
				if err := (&DoorCash{Given: *p.Given, ChangeTo: p.ChangeTo}).check(); err != nil {
					return nil, nil, err
				}
			}
		case "failed":
			f := FailInput{Code: p.Code, Reason: p.Reason}
			if err := f.clean(); err != nil {
				return nil, nil, err
			}
			p.Code, p.Reason = f.Code, f.Reason
		default:
			return nil, nil, ErrValidation("outcome is delivered or failed")
		}
	}
	return picks, ids, nil
}

// backAllTx confirms the orders of a rider back at the store in tx, each on
// its own savepoint: one whose amounts do not check is undone alone and
// named (MONEY_CHECK); all of them so, the first such error.
func (a *App) backAllTx(ctx context.Context, tx pgx.Tx, branchID, riderID int64, picks []BackOrder, actor Actor) ([]BackSkipped, error) {
	skipped := []BackSkipped{}
	var first error
	for _, p := range picks {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return nil, err
		}
		err = a.backOne(ctx, sp, branchID, riderID, p, actor)
		var ae *Error
		if errors.As(err, &ae) && ae.Code == "MONEY_CHECK" {
			if err := sp.Rollback(ctx); err != nil {
				return nil, err
			}
			d, _ := ae.Details.(map[string]any)
			no, _ := d["public_no"].(string)
			skipped = append(skipped, BackSkipped{OrderID: p.OrderID, PublicNo: no, Code: ae.Code})
			if first == nil {
				first = err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := sp.Commit(ctx); err != nil {
			return nil, err
		}
	}
	if len(picks) > 0 && len(skipped) == len(picks) {
		return nil, first
	}
	return skipped, nil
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
		if err := a.failTx(ctx, tx, o, taskID, riderID, FailInput{Code: p.Code, Reason: p.Reason}, actor); err != nil {
			return aboutOrder(err, o.ID, no)
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	}
	// cash is taken rounded to the country's smallest unit; paid online at
	// the door, as it is (LQ3, LQ4)
	at := doorDue
	if p.Pay == nil || p.Pay.Type == "cash" {
		at = cashDoorDue
	}
	due, err := at(ctx, tx, o.ID)
	if err != nil {
		return err
	}
	if due != p.Due {
		return aboutOrder(errAmountChanged(p.Due, due), o.ID, no)
	}
	var door *DoorCash
	if p.Given != nil && (p.Pay == nil || p.Pay.Type == "cash") {
		door = &DoorCash{Given: *p.Given, ChangeTo: p.ChangeTo}
	}
	if err := a.deliverTx(ctx, tx, o, taskID, riderID, p.Collected, p.Pay, door, actor); err != nil {
		return aboutOrder(err, o.ID, no)
	}
	return nil
}

// RiderCashHeld is the store's cash the rider holds at the branch: taken at
// the door, not handed back yet (PS1), whatever day it was taken, and the
// change out (LQ10), of it what is to hand in now.
func (a *App) RiderCashHeld(ctx context.Context, branchID, riderID int64) (*RiderCash, error) {
	c := &RiderCash{}
	err := a.DB.QueryRow(ctx, `SELECT
			(SELECT COALESCE(sum(amount_collected + change_in), 0) FROM cash_collections
				WHERE branch_id=$1 AND rider_id=$2 AND reconcile_status='pending')::bigint,
			(SELECT count(*) FROM cash_collections WHERE branch_id=$1 AND rider_id=$2 AND reconcile_status='pending')::int,
			(SELECT COALESCE(sum(amount), 0) FROM rider_floats WHERE branch_id=$1 AND rider_id=$2 AND status='out')::bigint,
			(SELECT COALESCE(sum(f.amount), 0) FROM rider_floats f WHERE f.branch_id=$1 AND f.rider_id=$2 AND `+floatsBackSQL+`)::bigint,
			(SELECT COALESCE(sum(amount - returned), 0) FROM rider_floats
				WHERE branch_id=$1 AND rider_id=$2 AND status='short' AND settle='')::bigint`,
		branchID, riderID).Scan(&c.Owed, &c.Pending, &c.Float, &c.FloatBack, &c.Short)
	c.Held = c.Owed + c.Float
	return c, err
}

// HandInInput is what was counted of what a rider hands in.
type HandInInput struct {
	Returned int64 `json:"returned"`
}

// HandInResult is a hand-in done: what the rider held, what was counted
// (the same), how many collections it closed and the change that came back
// with it.
type HandInResult struct {
	Owed     int64 `json:"owed"`
	Returned int64 `json:"returned"`
	Count    int   `json:"count"`
	Float    int64 `json:"float"`
}

// HandIn takes in all the cash the rider is to hand in with one tap (PS3,
// LQ9): the cash taken at the door and the change of the orders they no
// longer carry (floatsBackSQL; the change of those they still carry stays
// with them); only when what was counted is exactly that, each collection
// then handed back in full and the change written down as back, in the
// cash box from this moment (P3, LQ8). Counted otherwise, nothing changes:
// the difference is not spread over the orders or the change, they are
// handed in one by one on the cash page.
func (a *App) HandIn(ctx context.Context, branchID, riderID int64, idemKey string, in HandInInput, actor Actor) (*HandInResult, error) {
	if in.Returned < 0 {
		return nil, ErrValidation("returned must not be negative")
	}
	out := &HandInResult{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("hand-in:%d:%d", branchID, riderID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		h, err := handInTx(ctx, tx, branchID, riderID, in.Returned, actor)
		if err != nil {
			return err
		}
		*out = *h
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// handInTx is HandIn in tx: NOTHING_HELD when the rider holds nothing to
// hand in, HAND_IN_DIFF (nothing written) when returned is not what they
// are to hand in.
func handInTx(ctx context.Context, tx pgx.Tx, branchID, riderID, returned int64, actor Actor) (*HandInResult, error) {
	// the cash of each order: what was taken for it and the change of it
	// stored into the customer's balance, which the rider holds too (LQ16)
	rows, err := tx.Query(ctx, `SELECT id, amount_collected + change_in FROM cash_collections
		WHERE branch_id=$1 AND rider_id=$2 AND reconcile_status='pending' ORDER BY id FOR UPDATE`, branchID, riderID)
	if err != nil {
		return nil, err
	}
	type held struct{ id, amount int64 }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (held, error) {
		var h held
		return h, r.Scan(&h.id, &h.amount)
	})
	if err != nil {
		return nil, err
	}
	var float int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM (SELECT f.amount FROM rider_floats f
		WHERE f.branch_id=$1 AND f.rider_id=$2 AND `+floatsBackSQL+` FOR UPDATE OF f) f`, branchID, riderID).Scan(&float); err != nil {
		return nil, err
	}
	if len(list) == 0 && float == 0 {
		return nil, Err(http.StatusConflict, "NOTHING_HELD", "the rider holds no cash of the store")
	}
	var taken int64
	for _, h := range list {
		taken += h.amount
	}
	owed := taken + float
	if returned != owed {
		return nil, ErrD(http.StatusConflict, "HAND_IN_DIFF", "what was counted is not what the rider holds: hand it in order by order on the cash page",
			map[string]any{"owed": owed, "returned": returned, "diff": owed - returned, "taken": taken, "float": float})
	}
	for _, h := range list {
		if err := reconcileTx(ctx, tx, h.id, h.amount, "", actor, map[string]any{"hand_in": true}); err != nil {
			return nil, err
		}
	}
	if float > 0 {
		if _, err := returnFloatTx(ctx, tx, branchID, riderID, float, actor); err != nil {
			return nil, err
		}
	}
	if err := audit(ctx, tx, branchID, 0, actor, "cash.hand_in",
		map[string]any{"rider_id": riderID, "owed": owed, "count": len(list), "float": float}); err != nil {
		return nil, err
	}
	if err := notify(ctx, tx, Event{BranchID: branchID, RiderIDs: []int64{riderID}}); err != nil {
		return nil, err
	}
	return &HandInResult{Owed: owed, Returned: returned, Count: len(list), Float: float}, nil
}

// FinishInput is a rider back at the store done in one sheet (PS11,
// docs/RIDER_FINISH_DESIGN.md §4.3): the orders they carried, as for
// RiderBack, and what was counted of what they hand in. Counted nil: the
// desk may not take cash in (Q7), the orders alone are confirmed.
type FinishInput struct {
	Orders  []BackOrder `json:"orders"`
	Counted *int64      `json:"counted"`
}

// FinishResult is a finish done: the orders as RiderBack says, then the
// hand-in when what was counted was what the rider is to hand in, or Diff
// when it was not (the orders confirmed all the same, no cash taken, Q5).
type FinishResult struct {
	RiderBackResult
	HandIn *HandInResult  `json:"hand_in"`
	Diff   map[string]any `json:"diff"`
}

// Finish confirms, in one go, the orders a rider back at the store carried
// and takes in what they hand in (PS10, PS11): each order as RiderBack
// (PS2), then, with what was counted, HandIn (PS3, LQ9): what they are to
// hand in is the cash taken at the door not handed in yet, this trip's and
// before, and the change of the orders they no longer carry, this trip's
// (delivered or brought back) and before. Counted other than that, the
// orders stay confirmed and no cash is taken: Diff says by how much, the
// cash page takes it in order by order. All in one transaction, under one
// Idempotency-Key.
func (a *App) Finish(ctx context.Context, branchID, riderID int64, idemKey string, in FinishInput, actor Actor) (*FinishResult, error) {
	if riderID == 0 {
		return nil, ErrValidation("pick a rider")
	}
	if len(in.Orders) > dispatchBatchMax || len(in.Orders) == 0 && in.Counted == nil {
		return nil, ErrValidation(fmt.Sprintf("confirm 1 to %d orders", dispatchBatchMax))
	}
	if in.Counted != nil && *in.Counted < 0 {
		return nil, ErrValidation("counted must not be negative")
	}
	picks, ids, err := backPicks(in.Orders)
	if err != nil {
		return nil, err
	}
	type saved struct {
		Skipped []BackSkipped  `json:"skipped"`
		HandIn  *HandInResult  `json:"hand_in"`
		Diff    map[string]any `json:"diff"`
	}
	var sv saved
	scope := fmt.Sprintf("rider-finish:%d:%d", branchID, riderID)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		sv = saved{Skipped: []BackSkipped{}}
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &sv); err != nil || replayed {
			return err
		}
		if sv.Skipped, err = a.backAllTx(ctx, tx, branchID, riderID, picks, actor); err != nil {
			return err
		}
		if in.Counted != nil {
			h, err := handInTx(ctx, tx, branchID, riderID, *in.Counted, actor)
			var ae *Error
			switch {
			case err == nil:
				sv.HandIn = h
			case errors.As(err, &ae) && ae.Code == "NOTHING_HELD":
				// nothing to hand in: counted nothing is right, anything else is over
				if *in.Counted != 0 {
					sv.Diff = map[string]any{"owed": int64(0), "returned": *in.Counted, "diff": -*in.Counted, "taken": int64(0), "float": int64(0)}
				}
			case errors.As(err, &ae) && ae.Code == "HAND_IN_DIFF":
				sv.Diff, _ = ae.Details.(map[string]any)
			default:
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "dispatch.rider_finish", map[string]any{"rider_id": riderID,
			"orders": ids, "counted": in.Counted, "handed_in": sv.HandIn != nil, "diff": sv.Diff}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, sv)
	})
	if err != nil {
		return nil, err
	}
	orders := []*Order{}
	if len(ids) > 0 {
		if orders, err = queryOrders(ctx, a.DB, `o.id = ANY($1) ORDER BY o.id`, ids); err != nil {
			return nil, err
		}
	}
	cash, err := a.RiderCashHeld(ctx, branchID, riderID)
	if err != nil {
		return nil, err
	}
	return &FinishResult{RiderBackResult: RiderBackResult{Orders: orders, Skipped: sv.Skipped, RiderCash: *cash},
		HandIn: sv.HandIn, Diff: sv.Diff}, nil
}
