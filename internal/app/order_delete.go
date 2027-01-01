package app

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Deleting an order (docs/ORDER_ACTIONS_DESIGN.md §5): it leaves the store's
// lists and nothing else. The order, its money events, the books and the
// stock keep every row (they can only be added to), so no amount, report or
// balance changes, and it can be put back. Only an order that came to
// nothing is deleted: cancelled or rejected, with nothing kept and nothing
// still to give back.

// errDelete says why an order cannot be deleted; why is for the page's words.
func errDelete(why, msg string) error {
	return ErrD(http.StatusConflict, "ORDER_DELETE", msg, map[string]any{"why": why})
}

// DeleteOrder takes an order off the store's lists. One accepted and still
// at the store is cancelled first, as StaffCancel does (reason is then
// needed: the customer reads it), in the same transaction: when it cannot be
// deleted it is not cancelled either. Deleted already, nothing changes. A
// dine-in bill is deleted by DeleteTable.
func (a *App) DeleteOrder(ctx context.Context, orderID int64, expectedVersion int, reason string, actor Actor) (*Order, error) {
	reason, err := cancelReason(reason)
	if err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Kind != KindGoods {
			return ErrInvalidState("bookings and parcel shipments are cancelled on their own pages")
		}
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
		switch o.Acceptance {
		case "cancelled", "rejected":
		case "pending":
			return errDelete("pending", "accept or reject the order first")
		default:
			switch o.Fulfillment {
			case "none", "awaiting_handoff", "awaiting_pickup":
			case "delivered", "picked_up":
				return errDelete("done", "a finished order is the store's takings: refund it instead")
			case "delivery_failed":
				return errDelete("failed", "close the failed delivery first")
			default:
				return errDelete("left", "the order is on its way: finish it or bring it back first")
			}
			if reason == "" {
				return ErrValidation("reason is required")
			}
			if err := a.closeOrder(ctx, tx, o, "cancelled", reason, actor); err != nil {
				return err
			}
		}
		return markDeleted(ctx, tx, o, reason, actor)
	})
}

// markDeleted takes the closed order o off the store's lists, unless money
// of it was kept or is still to be given back, or a request about it waits.
func markDeleted(ctx context.Context, tx pgx.Tx, o *lockedOrder, reason string, actor Actor) error {
	// as it is now closed
	x, err := loadOrder(ctx, tx, o.ID)
	if err != nil {
		return err
	}
	switch {
	case x.FailKept > 0:
		return errDelete("kept", "the store kept money of this order: it is takings")
	case x.OverpaidOwed > 0 || x.CourierOverOwed > 0:
		return errDelete("owed", "money of this order is still to be given back")
	case x.Aftersale != nil && x.Aftersale.Status == "open":
		return errDelete("aftersale", "an after-sales request of this order is not answered")
	}
	// a member of a group order paid by transfer and the store has not said
	// whether it arrived: once it says so, all of it is owed back, by an
	// order nobody sees in the list (review 1184f67 B58…-2)
	var waits bool
	if err := tx.QueryRow(ctx, `SELECT `+runPayWaitsSQL+` FROM orders o WHERE o.id=$1`, o.ID).Scan(&waits); err != nil {
		return err
	}
	if waits {
		return errDelete("transfer", "the customer's transfer for this order is not checked yet")
	}
	var by *int64
	if actor.Type == "staff" && actor.ID != 0 {
		by = &actor.ID
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET deleted_at=now(), deleted_by=$2, version=version+1, updated_at=now()
		WHERE id=$1`, o.ID, by); err != nil {
		return err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.deleted", map[string]any{"reason": reason, "from": o.Acceptance}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
}

// RestoreOrder puts a deleted order back on the store's history; it stays
// cancelled or rejected.
func (a *App) RestoreOrder(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		tag, err := tx.Exec(ctx, `UPDATE orders SET deleted_at=NULL, deleted_by=NULL, version=version+1, updated_at=now()
			WHERE id=$1 AND deleted_at IS NOT NULL`, o.ID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.restored", nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}
