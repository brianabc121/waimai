package app

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// 取消整桌 and 删除 of a dine-in bill, from the order's own window
// (docs/ORDER_ACTIONS_DESIGN.md §12; rules ZT1–ZT4 of
// docs/PRICING_CHECK.md). A table called off is every dish voided at once:
// what was not started goes back into stock, what was made is the store's
// loss and the kitchen is told, the bill is priced once, down to nothing,
// and what a store balance paid of it goes back. The table is free then and
// nothing of it is a sale.

// tableCommand runs fn on a dine-in bill, its sitting locked before its
// order as the tables' own commands lock them.
func (a *App) tableCommand(ctx context.Context, orderID int64, fn func(tx pgx.Tx, s *lockedSession, o *lockedOrder) error) (*Order, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var sessionID *int64
		if err := tx.QueryRow(ctx, `SELECT session_id FROM orders WHERE id=$1`, orderID).Scan(&sessionID); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if sessionID == nil {
			return ErrInvalidState("this is not a dine-in bill")
		}
		s, err := lockSession(ctx, tx, *sessionID)
		if err != nil {
			return err
		}
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return fn(tx, s, o)
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// OrderDineIn is an order's branch and whether it is a table's bill, for the
// permission checks of what ends it.
func (a *App) OrderDineIn(ctx context.Context, orderID int64) (branchID int64, dine bool, err error) {
	err = a.DB.QueryRow(ctx, `SELECT branch_id, service_type = 'dine_in' FROM orders WHERE id=$1`, orderID).Scan(&branchID, &dine)
	if isNoRows(err) {
		err = ErrNotFound
	}
	return
}

// CancelTable calls off a table that is still open: its whole bill, whatever
// was ordered. canMade says the person may void a dish the kitchen already
// started (permission or approval, as VoidLine); without it a table with one
// is refused. Called off already, nothing changes.
func (a *App) CancelTable(ctx context.Context, orderID int64, expectedVersion int, reason string, actor Actor, canMade bool) (*Order, error) {
	reason, err := cancelReason(reason)
	if err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, ErrValidation("reason is required")
	}
	return a.tableCommand(ctx, orderID, func(tx pgx.Tx, s *lockedSession, o *lockedOrder) error {
		if o.Acceptance == "cancelled" {
			return nil
		}
		if s.Status != "open" {
			return ErrSessionClosed
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		return a.cancelTable(ctx, tx, s, o, reason, actor, canMade)
	})
}

// cancelReason is the reason as it is kept: 200 characters at most.
func cancelReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return "", ErrValidation("the reason is too long")
	}
	return reason, nil
}

// cancelTable is CancelTable for the open sitting s and its order o, both
// locked.
func (a *App) cancelTable(ctx context.Context, tx pgx.Tx, s *lockedSession, o *lockedOrder, reason string, actor Actor, canMade bool) error {
	var lastVoid int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM order_voids WHERE order_id=$1`, o.ID).Scan(&lastVoid); err != nil {
		return err
	}
	// what was bought first: the gifts it earned go with it
	ids, err := tableLines(ctx, tx, o.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := a.voidLine(ctx, tx, id, VoidInput{Reason: reason, noPrice: true, tableOnly: true, askGifts: true}, actor, canMade, false); err != nil {
			return err
		}
	}
	// the money, once, for all of them; the balance it was paid from has
	// back what the bill no longer needs (settleTenders)
	if len(ids) > 0 {
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "void", 0, actor); err != nil {
			return err
		}
		t, err := repriceTable(ctx, tx, b, o.ID, false, false)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE order_voids SET total_before=$3, total_after=$4 WHERE order_id=$1 AND id > $2`,
			o.ID, lastVoid, o.Total, t.Total); err != nil {
			return err
		}
	}
	if err := endSitting(ctx, tx, s, reason, actor); err != nil {
		return err
	}
	if err := audit(ctx, tx, s.BranchID, o.ID, actor, "order.cancelled", map[string]any{"reason": reason, "from": o.Acceptance,
		"table": s.TableName, "dishes": len(ids), "total_before": o.Total}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: o.ID})
}

// tableLines are the live lines of a bill, what was bought before the gifts.
func tableLines(ctx context.Context, tx pgx.Tx, orderID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM order_items WHERE order_id=$1 AND prep_status <> 'cancelled' ORDER BY is_gift, id`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// endSitting closes a sitting that comes to no sale, its bill cancelled for
// reason: a table released or called off.
func endSitting(ctx context.Context, tx pgx.Tx, s *lockedSession, reason string, actor Actor) error {
	if _, err := tx.Exec(ctx, `UPDATE orders SET acceptance_status='cancelled', close_reason=$2,
		closed_at=now(), version=version+1, updated_at=now() WHERE id=$1`, s.OrderID, reason); err != nil {
		return err
	}
	var closer *int64
	if actor.ID != 0 {
		closer = &actor.ID
	}
	_, err := tx.Exec(ctx, `UPDATE dining_sessions SET status='closed', closed_at=now(), closed_by=$2 WHERE id=$1`, s.ID, closer)
	return err
}

// DeleteTable is DeleteOrder for a dine-in bill: an open table is called off
// first (reason is then needed), in the same transaction; one released or
// called off already goes as it is; one checked out is the store's takings.
func (a *App) DeleteTable(ctx context.Context, orderID int64, expectedVersion int, reason string, actor Actor, canMade bool) (*Order, error) {
	reason, err := cancelReason(reason)
	if err != nil {
		return nil, err
	}
	return a.tableCommand(ctx, orderID, func(tx pgx.Tx, s *lockedSession, o *lockedOrder) error {
		was, err := loadOrder(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if was.DeletedAt != nil {
			return nil
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		if o.Acceptance != "cancelled" {
			if s.Status != "open" {
				return errDelete("done", "a finished order is the store's takings: refund it instead")
			}
			if reason == "" {
				return ErrValidation("reason is required")
			}
			if err := a.cancelTable(ctx, tx, s, o, reason, actor, canMade); err != nil {
				return err
			}
		}
		return markDeleted(ctx, tx, o, reason, actor)
	})
}
