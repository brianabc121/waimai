package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---- merchant order desk ----

// ListOrders returns a branch's orders. scope "active" is everything still in
// progress, and orders with an after-sales request the store has not answered;
// "history" is the most recent finished or closed orders; "deleted" those
// staff took off the lists (DeleteOrder), the last first.
func (a *App) ListOrders(ctx context.Context, branchID int64, scope string, ids ...int64) ([]*Order, error) {
	// The two kinds are looked up apart, each in its small index
	// (orders_live, order_aftersales_open_idx). Joined by OR in one
	// condition, neither could be used and all the orders the store ever had
	// were read at each opening (docs/PERFORMANCE_DESIGN.md P6).
	active := `o.id IN (SELECT l.id FROM orders l WHERE l.branch_id = $1 AND ` + liveOrder("l") + `
		UNION ALL SELECT s.order_id FROM order_aftersales s WHERE s.branch_id = $1 AND s.status = 'open')`
	// Dine-in bills live on the tables screen, not in the delivery/pickup
	// desk; service orders on their own page (docs/ORDER_KIND_DESIGN.md §8).
	// the orders of a 商家拼单 wait on its page until its deadline, in
	// neither list (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ23); so does one a
	// friend of the customer pays first (docs/PAY_FOR_ME_DESIGN.md DF3)
	const notDineIn = ` AND o.kind = 'goods' AND o.service_type <> 'dine_in' AND NOT ` + unseenSQL
	only, args := onlyOrders(ids, branchID)
	where := `o.branch_id=$1` + only + notDineIn + ` AND (` + active + `) ORDER BY o.created_at`
	if scope == "history" {
		where = `o.branch_id=$1` + only + notDineIn + ` AND NOT (` + active + `) AND o.deleted_at IS NULL ORDER BY o.created_at DESC LIMIT 100`
	}
	if scope == "deleted" {
		where = `o.branch_id=$1` + only + notDineIn + ` AND o.deleted_at IS NOT NULL ORDER BY o.deleted_at DESC LIMIT 100`
	}
	orders, err := queryOrders(ctx, a.DB, where, args...)
	if err != nil {
		return nil, err
	}
	// a customer whose deliveries failed through their fault before
	// (docs/DELIVERY_FAIL_DESIGN.md §4.6)
	if err := deskPayAsks(ctx, a.DB, orders...); err != nil {
		return nil, err
	}
	return orders, failRecords(ctx, a.DB, orders)
}

// onlyOrders narrows a store's list to some of its orders, those a page was
// told changed (docs/PERFORMANCE_DESIGN.md P14). The ones that come back
// belong on the list, the others no longer do. With no ids it is all of them.
func onlyOrders(ids []int64, branchID int64) (string, []any) {
	if len(ids) == 0 {
		return "", []any{branchID}
	}
	return ` AND o.id = ANY($2)`, []any{branchID, ids}
}

// AllKinds says which orders beside the goods ones ListAllOrders gives: service
// orders and parcel shipments are for who may see them on their own pages.
type AllKinds struct{ Service, Parcel bool }

// ListAllOrders is the 全部订单 page: the desk's orders as ListOrders gives
// them, and with them the dine-in bills, the service orders and the parcel
// shipments (docs/ORDER_TYPES_DESIGN.md §8.1, brian 2026-12-29). A dine-in bill
// is in progress while its table is open, a service order until it is done,
// cancelled or a no-show. History has the latest 100 of each kind, so that a
// busy dining room does not push the deliveries off it. Orders of a 商家拼单
// still wait on its page (SJ23); those a friend pays first are on it to look
// at, marked awaiting_payer: they do not ring and are not accepted
// (docs/PAY_FOR_ME_DESIGN.md §7).
func (a *App) ListAllOrders(ctx context.Context, branchID int64, scope string, kinds AllKinds, ids ...int64) ([]*Order, error) {
	groups := []string{`o.kind = 'goods' AND o.service_type <> 'dine_in' AND NOT ` + runWaitingSQL, `o.kind = 'goods' AND o.service_type = 'dine_in'`}
	// each kind by its own index, as in ListOrders
	active := `SELECT l.id FROM orders l WHERE l.branch_id = $1 AND l.kind = 'goods' AND l.service_type <> 'dine_in' AND ` + liveOrder("l") + `
		UNION ALL SELECT s.order_id FROM dining_sessions s WHERE s.branch_id = $1 AND s.status = 'open'
		UNION ALL SELECT s.order_id FROM order_aftersales s WHERE s.branch_id = $1 AND s.status = 'open'`
	if kinds.Service {
		groups = append(groups, `o.kind = 'service'`)
		active += ` UNION ALL SELECT l.id FROM orders l WHERE l.branch_id = $1 AND l.kind = 'service'
			AND l.service_status NOT IN ('done','cancelled','no_show')`
	}
	if kinds.Parcel {
		groups = append(groups, `o.kind = 'parcel'`)
		active += ` UNION ALL SELECT l.id FROM orders l WHERE l.branch_id = $1 AND l.kind = 'parcel' AND ` + liveOrder("l")
	}
	only, args := onlyOrders(ids, branchID)
	mine := `o.branch_id = $1` + only
	where := mine + ` AND ((` + strings.Join(groups, `) OR (`) + `)) AND o.id IN (` + active + `) ORDER BY o.created_at`
	if scope == "history" || scope == "deleted" {
		gone, by := `o.deleted_at IS NULL AND o.id NOT IN (`+active+`)`, `o.created_at`
		if scope == "deleted" {
			gone, by = `o.deleted_at IS NOT NULL`, `o.deleted_at`
		}
		latest := make([]string, len(groups))
		for i, g := range groups {
			latest[i] = `(SELECT o.id FROM orders o WHERE ` + mine + ` AND ` + g + ` AND ` + gone + ` ORDER BY ` + by + ` DESC LIMIT 100)`
		}
		where = `o.id IN (` + strings.Join(latest, ` UNION ALL `) + `) ORDER BY ` + by + ` DESC`
	}
	orders, err := queryOrders(ctx, a.DB, where, args...)
	if err != nil {
		return nil, err
	}
	if err := openTables(ctx, a.DB, branchID, orders); err != nil {
		return nil, err
	}
	if err := deskPayAsks(ctx, a.DB, orders...); err != nil {
		return nil, err
	}
	return orders, failRecords(ctx, a.DB, orders)
}

// openTables says at which table the dine-in bills still open are, for the
// page's button to it.
func openTables(ctx context.Context, q Querier, branchID int64, orders []*Order) error {
	rows, err := q.Query(ctx, `SELECT order_id, table_id FROM dining_sessions WHERE branch_id = $1 AND status = 'open'`, branchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	at := map[int64]int64{}
	for rows.Next() {
		var order, table int64
		if err := rows.Scan(&order, &table); err != nil {
			return err
		}
		at[order] = table
	}
	for _, o := range orders {
		o.TableID = at[o.ID]
	}
	return rows.Err()
}

// liveOrder is an order still being worked on: waiting to be accepted, or
// accepted and not yet with the customer. The index orders_live (migration 00426)
// holds just these, so it has the same words.
func liveOrder(o string) string {
	return `(` + o + `.acceptance_status = 'pending' OR (` + o + `.acceptance_status = 'accepted'
		AND ` + o + `.fulfillment_status NOT IN ('delivered','picked_up')))`
}

// FailRecords works out, for the store, each delivery's customer's failed
// deliveries of the last 30 days (docs/DELIVERY_FAIL_DESIGN.md §4.6).
func (a *App) FailRecords(ctx context.Context, orders ...*Order) error {
	return failRecords(ctx, a.DB, orders)
}

// OrderBranch returns the branch an order belongs to, for permission checks.
func (a *App) OrderBranch(ctx context.Context, orderID int64) (int64, error) {
	var b int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&b)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return b, err
}

func (a *App) GetOrder(ctx context.Context, orderID int64) (*Order, error) {
	return loadOrder(ctx, a.DB, orderID)
}

// command runs fn under the order lock and returns the fresh order view.
func (a *App) command(ctx context.Context, orderID int64, fn func(tx pgx.Tx, o *lockedOrder) error) (*Order, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return fn(tx, o)
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// notDineIn guards the delivery and pickup commands: a dine-in bill is only
// changed through its table session.
func notDineIn(o *lockedOrder) error {
	if o.ServiceType == "dine_in" {
		return ErrInvalidState("this is a dine-in bill; use the tables screen")
	}
	return nil
}

func checkVersion(o *lockedOrder, expected int) error {
	if expected != 0 && expected != o.Version {
		return ErrVersion
	}
	return nil
}

// recomputePacking moves packing between waiting_items and ready_to_pack
// according to whether every live item is ready.
func recomputePacking(ctx context.Context, tx pgx.Tx, orderID int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders o SET packing_status = CASE WHEN NOT EXISTS (
			SELECT 1 FROM order_items i WHERE i.order_id = o.id AND i.prep_status IN ('pending','preparing'))
		THEN 'ready_to_pack' ELSE 'waiting_items' END
		WHERE o.id=$1 AND o.packing_status IN ('waiting_items','ready_to_pack')`, orderID)
	return err
}

// Accept moves a pending order to accepted and, in the same transaction,
// creates the kitchen work (items become visible on the board) and
// initialises packing.
func (a *App) Accept(ctx context.Context, orderID int64, expectedVersion int, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Acceptance == "accepted" && expectedVersion == 0 {
			return nil
		}
		if o.Acceptance != "pending" {
			return ErrInvalidState("order is not pending")
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		// a 商家拼单's orders are accepted together, at its deadline (SJ23);
		// of one paid first, only once paid (SJ47)
		if run, open, err := runOfOrder(ctx, tx, o.ID); err != nil {
			return err
		} else if open {
			return errRunWaits
		} else if run != 0 {
			if err := runMayAccept(ctx, tx, o.ID); err != nil {
				return err
			}
		}
		// one a friend pays first, once they did (docs/PAY_FOR_ME_DESIGN.md DF3)
		if err := payAskMayAccept(ctx, tx, o.ID); err != nil {
			return err
		}
		return a.acceptTx(ctx, tx, o, actor)
	})
}

// acceptTx sends a pending order to the kitchen in the caller's transaction.
// It takes the store's number of the day first, for everything that hears of
// the acceptance to have it (docs/ORDER_SEQ_DESIGN.md §3.2).
func (a *App) acceptTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, actor Actor) error {
	if err := takeDaySeq(ctx, tx, o.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE order_items SET prep_status='ready' WHERE order_id=$1 AND NOT needs_prep
		AND prep_status <> 'cancelled'`, o.ID); err != nil {
		return err
	}
	// Dispatch: fix each item's station as configured right now. Items whose
	// station is missing or inactive stay unassigned and show a warning.
	if _, err := tx.Exec(ctx, `UPDATE order_items oi SET station_id = s.id, station_name = s.name
		FROM menu_items m JOIN kitchen_stations s ON s.id = m.station_id AND s.active
		WHERE oi.order_id=$1 AND oi.needs_prep AND m.id = oi.item_id`, o.ID); err != nil {
		return err
	}
	if err := a.notifyCustomer(ctx, tx, o.ID, "accepted"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', accepted_at=now(),
		packing_status='waiting_items', version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
		return err
	}
	if err := recomputePacking(ctx, tx, o.ID); err != nil {
		return err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.accepted", nil); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
}

func (a *App) Reject(ctx context.Context, orderID int64, expectedVersion int, reason string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, ErrValidation("reason is required")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Acceptance != "pending" {
			return ErrInvalidState("order is not pending")
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		return a.closeOrder(ctx, tx, o, "rejected", reason, actor)
	})
}

// StaffCancel cancels an accepted order before it left the store.
func (a *App) StaffCancel(ctx context.Context, orderID int64, expectedVersion int, reason string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, ErrValidation("reason is required")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Acceptance != "accepted" {
			return ErrInvalidState("only accepted orders can be cancelled; reject pending orders instead")
		}
		// a shipment's parcels go back on the shelf (CancelShipment)
		if o.Kind == KindParcel {
			return ErrInvalidState("cancel a parcel shipment from the shipments page")
		}
		switch o.Fulfillment {
		case "none", "awaiting_handoff", "awaiting_pickup":
		default:
			return ErrInvalidState("the order already left the store")
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		return a.closeOrder(ctx, tx, o, "cancelled", reason, actor)
	})
}

// AssignRider assigns or reassigns a delivery order. Reassignment bumps
// assignment_version and changes rider_id, which locks the previous rider out.
// Only a packed order gets a rider (docs/DISPATCH_DESIGN.md §7.3).
func (a *App) AssignRider(ctx context.Context, orderID, riderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		_, err := a.assignTx(ctx, tx, o, riderID, nil, nil, actor, true)
		return err
	})
}

// handoff records the physical handover. Store staff and the assigned rider
// both call it; the first valid confirmation wins and the other side gets the
// current state back.
func (a *App) handoff(ctx context.Context, tx pgx.Tx, o *lockedOrder, actor Actor) error {
	if o.Acceptance != "accepted" {
		return ErrInvalidState("order is not active")
	}
	if o.ServiceType == "pickup" {
		if o.Fulfillment == "picked_up" {
			return nil
		}
		if o.Fulfillment != "awaiting_pickup" {
			return Err(http.StatusConflict, "ITEMS_NOT_READY", "the order is not packed yet")
		}
		// a friend's transfer is looked at before anything is taken here
		if err := payAskLeaves(ctx, tx, o.ID); err != nil {
			return err
		}
		// Pay-at-pickup: handing over at the counter is also when cash is taken.
		if err := a.endPendingAddons(ctx, tx, o.ID, "expired"); err != nil {
			return err
		}
		if err := returnOverpaid(ctx, tx, o.ID); err != nil {
			return err
		}
		// What is left to pay taken in cash at the counter is rounded to the
		// smallest unit of the country (LQ4, LQ5); a way recorded before
		// (a parcel's at its point) counts.
		if o.Payment == "unpaid" {
			due, err := doorDue(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			var payType string
			if err := tx.QueryRow(ctx, `SELECT CASE WHEN pay_type = '' THEN 'cash' ELSE pay_type END FROM orders WHERE id=$1`,
				o.ID).Scan(&payType); err != nil {
				return err
			}
			if payType == "cash" && due > 0 {
				if _, err := takeCash(ctx, tx, o.ID, due, actor); err != nil {
					return err
				}
			}
		}
		// Paid at the counter in cash unless recorded otherwise (prepaid, or
		// corrected on the order page afterwards).
		// An order paid in advance that dishes were added to: the difference
		// is taken at the counter, in cash (docs/PRICING_CHECK.md P1).
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='picked_up', payment_status='paid',
			pay_type = CASE WHEN pay_type <> '' THEN pay_type WHEN credit_paid = total AND total > 0 THEN 'credit' ELSE 'cash' END,
			topup_cash = CASE WHEN payment_status = 'unpaid' AND amount_received IS NOT NULL
				THEN GREATEST(0, total - credit_paid - amount_received) ELSE topup_cash END,
			amount_received = CASE WHEN payment_status = 'unpaid' THEN total - credit_paid
				ELSE COALESCE(amount_received, total - credit_paid) END,
			handed_off_at=now(), completed_at=now(), version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.picked_up", nil); err != nil {
			return err
		}
		if err := a.giftRepurchase(ctx, tx, o.ID); err != nil {
			return err
		}
		// completed: the platform's coupon goes into the merchant's balance
		// (W70) and the platform's fee is booked (FW6), last
		if err := booksOnCompletion(ctx, tx, o.ID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	}
	switch o.Fulfillment {
	case "out_for_delivery", "arrived", "delivered":
		return nil
	case "awaiting_handoff":
	default:
		return Err(http.StatusConflict, "ITEMS_NOT_READY", "the order is not packed yet")
	}
	// a friend's transfer is looked at before the rider leaves to take cash
	if err := payAskLeaves(ctx, tx, o.ID); err != nil {
		return err
	}
	var riderID int64
	err := tx.QueryRow(ctx, `UPDATE delivery_tasks SET status='picked_up', picked_up_at=now()
		WHERE order_id=$1 AND status='assigned' RETURNING rider_id`, o.ID).Scan(&riderID)
	if isNoRows(err) {
		return ErrInvalidState("assign a rider before handing off")
	} else if err != nil {
		return err
	}
	if err := a.endPendingAddons(ctx, tx, o.ID, "expired"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='out_for_delivery', handed_off_at=now(),
		version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
		return err
	}
	o.Fulfillment = "out_for_delivery"
	if err := tripPickup(ctx, tx, riderID, o.BranchID, o.ID); err != nil {
		return err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.handed_off", map[string]any{"rider_id": riderID}); err != nil {
		return err
	}
	if err := a.notifyCustomer(ctx, tx, o.ID, "out_for_delivery"); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
}

// departUnchecked: at a store that does not check the ticket an order given
// to a rider has left with them, there is nothing to wait for
// (docs/RIDER_VERIFY_DESIGN.md §5). At one that checks, and for parcels,
// it waits at the counter.
func (a *App) departUnchecked(ctx context.Context, tx pgx.Tx, o *lockedOrder, actor Actor) error {
	if o.Kind != KindGoods || o.ServiceType != "delivery" {
		return nil
	}
	var check bool
	if err := tx.QueryRow(ctx, `SELECT feature_on($1, 'handoff_check')`, o.BranchID).Scan(&check); err != nil || check {
		return err
	}
	return a.handoff(ctx, tx, o, actor)
}

func (a *App) StaffHandoff(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	return a.StaffHandoffChecked(ctx, orderID, "", actor)
}

// StaffHandoffChecked hands the order over for its rider or its customer.
// A delivery of a store that checks the ticket takes the last 3 digits of
// the order number on the bag, typed by the staff (typed;
// docs/HANDOFF_CHECK_DESIGN.md §6.1), unless its rider checked them.
func (a *App) StaffHandoffChecked(ctx context.Context, orderID int64, typed string, actor Actor) (*Order, error) {
	if err := a.staffCheck(ctx, []checkPick{{OrderID: orderID, Typed: typed}}, 0, actor); err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		// a parcel at a pickup point goes to whoever shows its code (ParcelHandOver)
		if o.Kind == KindParcel && o.ServiceType == "pickup" {
			return ErrInvalidState("hand a parcel over with its pickup code")
		}
		return a.handoff(ctx, tx, o, actor)
	})
}

// ---- kitchen ----

// KitchenBoard returns accepted orders that have not left the store, plus
// orders cancelled in the last 10 minutes after acceptance so that the kitchen
// sees a "cancelled" notice instead of a ticket silently disappearing.
func (a *App) KitchenBoard(ctx context.Context, branchID int64, ids ...int64) ([]*Order, error) {
	only, args := "", []any{branchID}
	if len(ids) > 0 {
		only, args = ` AND o.id = ANY($2)`, append(args, ids)
	}
	// only goods orders are made in the kitchen: goods sold on a service
	// order are handed over there and then (docs/ORDER_KIND_DESIGN.md K1)
	orders, err := queryOrders(ctx, a.DB, `o.branch_id=$1 AND o.kind = 'goods' AND (
		(o.acceptance_status='accepted' AND o.fulfillment_status IN ('none','awaiting_handoff','awaiting_pickup')
			AND (o.release_at IS NULL OR o.release_at <= now()))
		OR (o.acceptance_status='cancelled' AND o.accepted_at IS NOT NULL AND o.closed_at > now() - interval '10 minutes'
			AND (o.release_at IS NULL OR o.release_at <= o.closed_at)))`+only+`
		ORDER BY o.accepted_at`, args...)
	if err != nil {
		return nil, err
	}
	return orders, markSentBack(ctx, a.DB, orders)
}

// SentBack says an order in the kitchen was sent back there (退回备餐) or to
// be packed again (退回到待打包), when and by whom, and which of its dishes
// had been made once already: the screen marks them so that nobody makes
// them twice by mistake (docs/ORDER_ACTIONS_DESIGN.md §9).
type SentBack struct {
	To     string    `json:"to"` // kitchen, pack
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	Dishes []int64   `json:"dishes,omitempty"`
}

// markSentBack sets SentBack on the orders not packed since they were sent
// back, by the audit log's latest word on it.
func markSentBack(ctx context.Context, q Querier, orders []*Order) error {
	byID, ids := map[int64]*Order{}, []int64{}
	for _, o := range orders {
		if o.AcceptanceStatus == "accepted" && (o.PackingStatus == "waiting_items" || o.PackingStatus == "ready_to_pack") {
			byID[o.ID] = o
			ids = append(ids, o.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT l.order_id, l.action, l.created_at, COALESCE(u.display_name, ''),
			ARRAY(SELECT i.id FROM order_items i WHERE i.order_id = l.order_id AND i.undo_count > 0 AND i.prep_status <> 'cancelled' ORDER BY i.id)
		FROM (SELECT DISTINCT ON (order_id) order_id, action, created_at, actor_id FROM audit_logs
			WHERE order_id = ANY($1) AND action IN ('order.back_to_kitchen', 'order.unpacked', 'order.packed')
			ORDER BY order_id, id DESC) l LEFT JOIN users u ON u.id = l.actor_id
		WHERE l.action <> 'order.packed'`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var action string
		b := &SentBack{To: "pack"}
		if err := rows.Scan(&id, &action, &b.At, &b.By, &b.Dishes); err != nil {
			return err
		}
		if action == "order.back_to_kitchen" {
			b.To = "kitchen"
		} else {
			b.Dishes = nil
		}
		byID[id].SentBack = b
	}
	return rows.Err()
}

// ItemOrder resolves an order item to its order and branch for permission checks.
func (a *App) ItemOrder(ctx context.Context, itemID int64) (orderID, branchID int64, err error) {
	err = a.DB.QueryRow(ctx, `SELECT order_id, branch_id FROM order_items WHERE id=$1`, itemID).Scan(&orderID, &branchID)
	if isNoRows(err) {
		err = ErrNotFound
	}
	return
}

// SetItemStatus applies a kitchen action to one order item: start, ready or undo.
func (a *App) SetItemStatus(ctx context.Context, orderID, itemID int64, action string, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" || o.Fulfillment == "dined" {
			return ErrInvalidState("order is not active")
		}
		var cur string
		var served *time.Time
		if err := tx.QueryRow(ctx, `SELECT prep_status, served_at FROM order_items WHERE id=$1 AND order_id=$2 FOR UPDATE`,
			itemID, o.ID).Scan(&cur, &served); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		var next string
		switch action {
		case "start":
			if cur == "preparing" {
				return nil
			}
			if cur != "pending" {
				return ErrInvalidState("item is not pending")
			}
			next = "preparing"
		case "ready":
			if cur == "ready" {
				return nil
			}
			if cur != "pending" && cur != "preparing" {
				return ErrInvalidState("item cannot be marked ready")
			}
			next = "ready"
		case "undo":
			if cur == "preparing" {
				return nil
			}
			if cur != "ready" {
				return ErrInvalidState("item is not ready")
			}
			if o.Packing == "packed" {
				return ErrInvalidState("the order is already packed")
			}
			if served != nil {
				return ErrInvalidState("the dish was already served")
			}
			next = "preparing"
		default:
			return ErrValidation("unknown action")
		}
		// Who did it and when, for the work summary. A dish taken back no
		// longer counts for anyone until it is marked ready again.
		var who *int64
		if actor.ID != 0 {
			who = &actor.ID
		}
		var set string
		switch action {
		case "start":
			set = `, prep_started_at=now(), prep_started_by=$3`
		case "ready":
			set = `, ready_at=now(), ready_by=$3, ready_via=$4`
		default:
			set = `, ready_at=NULL, ready_by=NULL, ready_via='', undo_count=undo_count+1`
		}
		args := []any{itemID, next}
		if action != "undo" {
			args = append(args, who)
		}
		if action == "ready" {
			args = append(args, actor.Via)
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET prep_status=$2`+set+` WHERE id=$1`, args...); err != nil {
			return err
		}
		if action != "undo" && actor.Type == "staff" && actor.Via == "work" {
			if err := autoClockOn(ctx, tx, actor.ID, o.BranchID); err != nil {
				return err
			}
		}
		// Undo invalidates any packing check made against the old list.
		manifestInc := 0
		if action == "undo" {
			manifestInc = 1
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, manifest_version=manifest_version+$2,
			updated_at=now() WHERE id=$1`, o.ID, manifestInc); err != nil {
			return err
		}
		if err := recomputePacking(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "item."+action, map[string]any{"item_id": itemID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// ReadyLines marks several dishes of one order ready at once: 做好 under a
// ticket on the kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md KS11). One
// transaction, one version, one refresh. The screen sends the lines it
// showed and the manifest version it read them under: an order changed
// since (a void, a dish taken back, an edit) is refused and the screen reads
// it again. Lines already ready stay as they were; a line of another order
// is not found, a cancelled one refused.
func (a *App) ReadyLines(ctx context.Context, orderID int64, itemIDs []int64, manifestVersion int, actor Actor) (*Order, error) {
	ids := make([]int64, 0, len(itemIDs))
	for _, id := range itemIDs {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > 200 {
		return nil, ErrValidation("give between 1 and 200 lines")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" || o.Fulfillment == "dined" {
			return ErrInvalidState("order is not active")
		}
		if manifestVersion != o.ManifestVersion {
			return Err(http.StatusConflict, "MANIFEST_CHANGED", "the order changed, check the list again")
		}
		rows, err := tx.Query(ctx, `SELECT id, prep_status FROM order_items WHERE order_id=$1 AND id = ANY($2) ORDER BY id FOR UPDATE`, o.ID, ids)
		if err != nil {
			return err
		}
		type line struct {
			id     int64
			status string
		}
		lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (line, error) {
			var l line
			return l, r.Scan(&l.id, &l.status)
		})
		if err != nil {
			return err
		}
		if len(lines) != len(ids) {
			return ErrNotFound
		}
		todo := []int64{}
		for _, l := range lines {
			switch l.status {
			case "ready":
			case "pending", "preparing":
				todo = append(todo, l.id)
			default:
				return ErrInvalidState("item cannot be marked ready")
			}
		}
		if len(todo) == 0 {
			return nil
		}
		var who *int64
		if actor.ID != 0 {
			who = &actor.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET prep_status='ready', ready_at=now(), ready_by=$2, ready_via=$3 WHERE id = ANY($1)`,
			todo, who, actor.Via); err != nil {
			return err
		}
		if actor.Type == "staff" && actor.Via == "work" {
			if err := autoClockOn(ctx, tx, actor.ID, o.BranchID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := recomputePacking(ctx, tx, o.ID); err != nil {
			return err
		}
		for _, id := range todo {
			if err := audit(ctx, tx, o.BranchID, o.ID, actor, "item.ready", map[string]any{"item_id": id}); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// Pack confirms the bag check for the whole order. It needs every live item
// ready and the manifest version the packer was looking at.
func (a *App) Pack(ctx context.Context, orderID int64, bags, manifestVersion int, actor Actor) (*Order, error) {
	if bags < 1 || bags > 50 {
		return nil, ErrValidation("bags must be between 1 and 50")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Acceptance != "accepted" {
			return ErrInvalidState("order is not active")
		}
		if o.Packing == "packed" {
			return nil
		}
		if manifestVersion != o.ManifestVersion {
			return Err(http.StatusConflict, "MANIFEST_CHANGED", "the order changed, check the list again")
		}
		if o.Packing != "ready_to_pack" {
			return Err(http.StatusConflict, "ITEMS_NOT_READY", "some items are not ready yet")
		}
		return a.packTx(ctx, tx, o, bags, actor)
	})
}

// SetBags corrects how many bags an order was packed in
// (docs/ORDER_ACTIONS_DESIGN.md §8), while it is packed and still at the
// store: once it left, the count is what the rider or the customer took. It
// moves no money. The rider given it sees the new count at once.
func (a *App) SetBags(ctx context.Context, orderID int64, expectedVersion, bags int, actor Actor) (*Order, error) {
	if bags < 1 || bags > 50 {
		return nil, ErrValidation("bags must be between 1 and 50")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Kind != KindGoods || o.Acceptance != "accepted" || o.Packing != "packed" ||
			o.Fulfillment != "awaiting_handoff" && o.Fulfillment != "awaiting_pickup" {
			return ErrInvalidState("the bags are changed once packed and before the order leaves the store")
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		var was int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(bags, 0) FROM orders WHERE id=$1`, o.ID).Scan(&was); err != nil {
			return err
		}
		if was == bags {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET bags=$2, version=version+1, updated_at=now() WHERE id=$1`, o.ID, bags); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.bags_changed", map[string]any{"from": was, "to": bags}); err != nil {
			return err
		}
		riders := []int64{}
		var rider int64
		err := tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'`, o.ID).Scan(&rider)
		if err == nil {
			riders = append(riders, rider)
		} else if !isNoRows(err) {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
	})
}

// Unpack opens a packed order still at the store again (退回到待打包,
// docs/ORDER_ACTIONS_DESIGN.md §9): its dishes stay ready, the packing
// counter ticks its list and counts its bags anew. A rider given it keeps it
// and is told to wait (as for an add-on, docs/DISPATCH_DESIGN.md Q19); its
// ticket is checked again before it leaves. No money moves. An order a
// delivery platform pushed was told to the platform as ready: not opened.
func (a *App) Unpack(ctx context.Context, orderID int64, expectedVersion int, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Kind != KindGoods || o.Acceptance != "accepted" || o.Packing != "packed" ||
			o.Fulfillment != "awaiting_handoff" && o.Fulfillment != "awaiting_pickup" {
			return ErrInvalidState("only a packed order still at the store is packed again")
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		var pushed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1)`, o.ID).Scan(&pushed); err != nil {
			return err
		}
		if pushed {
			return ErrInvalidState("the platform was told this order is ready")
		}
		riders, err := a.openAgain(ctx, tx, o)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.unpacked", nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
	})
}

// openAgain takes a locked order at the store out of its bags: nothing
// packed, what is ready now says whether it can be. A rider given it is told
// to wait and answered.
func (a *App) openAgain(ctx context.Context, tx pgx.Tx, o *lockedOrder) ([]int64, error) {
	if _, err := tx.Exec(ctx, `UPDATE order_items SET packed=false WHERE order_id=$1`, o.ID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='waiting_items', fulfillment_status='none', bags=NULL, packed_at=NULL,
			packed_by=NULL, packed_via='', manifest_version=manifest_version+1, version=version+1, updated_at=now() WHERE id=$1`,
		o.ID); err != nil {
		return nil, err
	}
	if err := recomputePacking(ctx, tx, o.ID); err != nil {
		return nil, err
	}
	riders := []int64{}
	var rider int64
	err := tx.QueryRow(ctx, `UPDATE delivery_tasks SET checked_at=NULL, checked_by=NULL WHERE order_id=$1 AND status='assigned'
		RETURNING rider_id`, o.ID).Scan(&rider)
	if isNoRows(err) {
		return riders, nil
	}
	if err != nil {
		return nil, err
	}
	return append(riders, rider), a.pushRider(ctx, tx, rider, o.ID, "handoff_undone")
}

// BackToKitchen puts an order at the store, packed or not, back to being
// made (退回备餐, docs/ORDER_ACTIONS_DESIGN.md §9): every dish the kitchen
// had marked ready is being made again, as its own undo does, and the bags
// are opened. A rider given it keeps it and is told to wait. No money and no
// stock moves. An order a delivery platform pushed is not, once packed: the
// platform was told it is ready.
func (a *App) BackToKitchen(ctx context.Context, orderID int64, expectedVersion int, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		packed := o.Packing == "packed" && (o.Fulfillment == "awaiting_handoff" || o.Fulfillment == "awaiting_pickup")
		if o.Kind != KindGoods || o.Acceptance != "accepted" || !packed && (o.Packing == "packed" || o.Fulfillment != "none") {
			return ErrInvalidState("only an order still at the store is made again")
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		if packed {
			var pushed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1)`, o.ID).Scan(&pushed); err != nil {
				return err
			}
			if pushed {
				return ErrInvalidState("the platform was told this order is ready")
			}
		}
		t, err := tx.Exec(ctx, `UPDATE order_items SET prep_status='preparing', ready_at=NULL, ready_by=NULL, ready_via='', undo_count=undo_count+1
			WHERE order_id=$1 AND needs_prep AND prep_status='ready'`, o.ID)
		if err != nil {
			return err
		}
		if t.RowsAffected() == 0 {
			return ErrInvalidState("nothing the kitchen made is ready")
		}
		riders, err := a.openAgain(ctx, tx, o)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.back_to_kitchen", map[string]any{"dishes": t.RowsAffected()}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
	})
}

// packTx closes the bags of an order whose live items are all ready, in the
// caller's transaction.
func (a *App) packTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, bags int, actor Actor) error {
	next := "awaiting_handoff"
	if o.ServiceType == "pickup" {
		next = "awaiting_pickup"
	}
	var who *int64
	if actor.ID != 0 {
		who = &actor.ID
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='packed', bags=$2, packed_at=now(), packed_by=$4,
			packed_via=$5, fulfillment_status=$3, version=version+1, updated_at=now() WHERE id=$1`,
		o.ID, bags, next, who, actor.Via); err != nil {
		return err
	}
	// what is in the bags stays packed if the order is opened again
	if _, err := tx.Exec(ctx, `UPDATE order_items SET packed=true WHERE order_id=$1 AND prep_status <> 'cancelled'`, o.ID); err != nil {
		return err
	}
	if actor.Type == "staff" && actor.Via == "work" {
		if err := autoClockOn(ctx, tx, actor.ID, o.BranchID); err != nil {
			return err
		}
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.packed", map[string]any{"bags": bags}); err != nil {
		return err
	}
	if o.ServiceType == "pickup" {
		if err := a.notifyCustomer(ctx, tx, o.ID, "ready_for_pickup"); err != nil {
			return err
		}
	}
	riders := []int64{}
	var riderID int64
	if err := tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'`,
		o.ID).Scan(&riderID); err == nil {
		riders = append(riders, riderID)
		if err := a.pushRider(ctx, tx, riderID, o.ID, "packed"); err != nil {
			return err
		}
	}
	if err := notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders}); err != nil {
		return err
	}
	// a pushed order the platform's rider took away or delivered before it
	// was packed here is handed over as it is packed, as it would have been
	// had it been packed first (PushRider; review a8647ba E-5)
	var gone bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1 AND rider_status IN ('picked_up', 'delivered'))`,
		o.ID).Scan(&gone); err != nil {
		return err
	}
	if gone && o.ServiceType == "pickup" {
		o.Packing, o.Fulfillment = "packed", next
		return a.handoff(ctx, tx, o, actor)
	}
	return nil
}

// ReadyAll is the open API's "the order is ready" (docs/OPEN_API_DESIGN.md
// §6.2): every live item still pending or being made is marked ready and the
// order is packed in bags, in one transaction, as if the kitchen had tapped
// each dish and the packing counter had confirmed the list. Already packed
// is not an error.
func (a *App) ReadyAll(ctx context.Context, orderID int64, bags int, actor Actor) (*Order, error) {
	if bags < 1 || bags > 50 {
		return nil, ErrValidation("bags must be between 1 and 50")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		return a.readyAllTx(ctx, tx, o, bags, actor)
	})
}

// errKitchenOn: 做好了 on the order page is for a store without the kitchen
// screen; with it the kitchen marks the dishes and packs (§22)
var errKitchenOn = Err(http.StatusConflict, "KITCHEN_ON", "the kitchen screen marks this order ready")

// MadeHere is 做好了 on the order page of a store with 厨房 off
// (docs/MERCHANT_FEATURES_DESIGN.md §22, GJ25): what the kitchen screen's 做好
// and the packing counter would have done, in one tap, as the open API's
// "the order is ready". Already packed is not an error.
func (a *App) MadeHere(ctx context.Context, orderID int64, bags int, actor Actor) (*Order, error) {
	if bags < 1 || bags > 50 {
		return nil, ErrValidation("bags must be between 1 and 50")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		var on bool
		if err := tx.QueryRow(ctx, `SELECT feature_on($1, 'kitchen')`, o.BranchID).Scan(&on); err != nil {
			return err
		}
		if on {
			return errKitchenOn
		}
		return a.readyAllTx(ctx, tx, o, bags, actor)
	})
}

func (a *App) readyAllTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, bags int, actor Actor) error {
	if err := notDineIn(o); err != nil {
		return err
	}
	if o.Kind != KindGoods {
		return ErrInvalidState("only goods orders are made and packed")
	}
	if o.Acceptance != "accepted" {
		return ErrInvalidState("order is not active")
	}
	if o.Packing == "packed" {
		return nil
	}
	if o.Packing != "waiting_items" && o.Packing != "ready_to_pack" {
		return ErrInvalidState("the order has nothing to pack")
	}
	var who *int64
	if actor.ID != 0 {
		who = &actor.ID
	}
	rows, err := tx.Query(ctx, `UPDATE order_items SET prep_status='ready', ready_at=now(), ready_by=$2, ready_via=$3
		WHERE order_id=$1 AND prep_status IN ('pending','preparing') RETURNING id`, o.ID, who, actor.Via)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "item.ready", map[string]any{"item_id": id}); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
	}
	if err := recomputePacking(ctx, tx, o.ID); err != nil {
		return err
	}
	return a.packTx(ctx, tx, o, bags, actor)
}

// ---- rider ----

// RiderTasks lists the rider's current assignments and what they finished in
// the last 12 hours.
func (a *App) RiderTasks(ctx context.Context, riderID int64) ([]*Order, error) {
	return queryOrders(ctx, a.DB, `o.id IN (SELECT order_id FROM delivery_tasks WHERE rider_id=$1 AND (
		status IN ('assigned','picked_up','arrived')
		OR (status IN ('delivered','failed') AND coalesce(delivered_at, assigned_at) > now() - interval '12 hours')))
		ORDER BY o.created_at`, riderID)
}

// riderCommand locks the order, then the task, and verifies the task still
// belongs to this rider. A reassigned rider gets NOT_ASSIGNED.
func (a *App) riderCommand(ctx context.Context, taskID, riderID int64, fn func(tx pgx.Tx, o *lockedOrder, status string) error) (*Order, error) {
	var orderID int64
	err := a.DB.QueryRow(ctx, `SELECT order_id FROM delivery_tasks WHERE id=$1 AND rider_id=$2`, taskID, riderID).Scan(&orderID)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
	} else if err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		var status string
		var owner int64
		if err := tx.QueryRow(ctx, `SELECT status, rider_id FROM delivery_tasks WHERE id=$1 FOR UPDATE`, taskID).
			Scan(&status, &owner); err != nil {
			return err
		}
		if owner != riderID || status == "cancelled" {
			return Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
		}
		if err := mayDeliver(ctx, tx, riderID, o.BranchID); err != nil {
			return err
		}
		return fn(tx, o, status)
	})
}

// mayDeliver: only someone who holds the rider post may deliver.
func mayDeliver(ctx context.Context, tx pgx.Tx, riderID, branchID int64) error {
	var rider bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts WHERE user_id=$1 AND branch_id=$2 AND kind='rider')`,
		riderID, branchID).Scan(&rider); err != nil {
		return err
	}
	if !rider {
		return Err(http.StatusForbidden, "NOT_RIDER", "only a rider can deliver")
	}
	return nil
}

func (a *App) RiderPickup(ctx context.Context, taskID, riderID int64) (*Order, error) {
	return a.RiderPickupChecked(ctx, taskID, riderID, "")
}

// RiderPickupChecked is the rider taking the order out. In a store that
// checks the ticket (docs/HANDOFF_CHECK_DESIGN.md) the digits themselves are
// the departure (RiderCheckTask, docs/RIDER_VERIFY_DESIGN.md §2); here typed
// is what the rider typed on a phone without signal, which checked them
// there: they are checked again (Q9), and wrong ones take nothing out.
// Without digits it is an order of a store that does not check which came
// back to the counter.
func (a *App) RiderPickupChecked(ctx context.Context, taskID, riderID int64, typed string) (*Order, error) {
	if typed != "" {
		if _, err := a.riderCheckOffline(ctx, taskID, riderID, typed); err != nil {
			return nil, err
		}
	}
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		// an order not packed yet, or gone, says so first (handoff)
		if status == "assigned" && o.Fulfillment == "awaiting_handoff" {
			need, err := checkNeeded(ctx, tx, o, taskID)
			if err != nil {
				return err
			}
			if need {
				return errCheckRequired
			}
		}
		if err := a.handoff(ctx, tx, o, Actor{Type: "rider", ID: riderID}); err != nil {
			return err
		}
		// A rider who sets off without clocking on is at work all the same.
		if status == "assigned" {
			return autoClockOn(ctx, tx, riderID, o.BranchID)
		}
		return nil
	})
}

func (a *App) RiderArrive(ctx context.Context, taskID, riderID int64) (*Order, error) {
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		if status == "arrived" || status == "delivered" {
			return nil
		}
		if status != "picked_up" {
			return ErrInvalidState("confirm pickup first")
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET status='arrived', arrived_at=now() WHERE id=$1`, taskID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='arrived', version=version+1, updated_at=now()
			WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, Actor{Type: "rider", ID: riderID}, "delivery.arrived", nil); err != nil {
			return err
		}
		// at the door after a breakdown: nobody comes for it any more
		if err := a.swapLeftTx(ctx, tx, o.ID, riderID, Actor{Type: "rider", ID: riderID}); err != nil {
			return err
		}
		// at a 商家拼单's place: all its bags are, and everyone is told (SJ29)
		if err := a.runArriveTx(ctx, tx, o, riderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// RiderDeliver records delivery and the cash actually collected in one
// transaction. A repeat call returns the current state and records nothing.
func (a *App) RiderDeliver(ctx context.Context, taskID, riderID, collected int64) (*Order, error) {
	return a.RiderDeliverPaid(ctx, taskID, riderID, collected, nil)
}

// RiderDeliverPaid is RiderDeliver where the customer may have paid the rider
// online at the door (pay.Type "online"): then no cash is collected and the
// method is recorded (docs/CHECKOUT_DISCOUNT_DESIGN.md §6.2).
func (a *App) RiderDeliverPaid(ctx context.Context, taskID, riderID, collected int64, pay *PayInput) (*Order, error) {
	return a.riderDeliver(ctx, taskID, riderID, collected, pay, nil, nil)
}

// RiderDeliverChecked is RiderDeliverPaid with what the rider's page showed
// to collect at the door (LQ3, docs/CASH_CHANGE_DESIGN.md §4.4): another
// amount now (the store changed the discount or the fee on the way) answers
// 409 AMOUNT_CHANGED with the new one, and nothing is recorded.
func (a *App) RiderDeliverChecked(ctx context.Context, taskID, riderID, collected int64, pay *PayInput, expectDue int64) (*Order, error) {
	return a.riderDeliver(ctx, taskID, riderID, collected, pay, &expectDue, nil)
}

// RiderDeliverGiven is RiderDeliverChecked for cash, saying what the
// customer handed over (door.Given) instead of what the rider keeps: what
// is taken is that, at most what is due (P13), and the change is given the
// way the customer chose when they ordered, into their balance at the store
// when they chose so (docs/CHANGE_TO_BALANCE_DESIGN.md §4.5, LQ13, LQ14).
// door.ChangeTo gives it another way that stores no more.
func (a *App) RiderDeliverGiven(ctx context.Context, taskID, riderID int64, door DoorCash, expectDue int64) (*Order, error) {
	return a.riderDeliver(ctx, taskID, riderID, 0, nil, &expectDue, &door)
}

func (a *App) riderDeliver(ctx context.Context, taskID, riderID, collected int64, pay *PayInput, expectDue *int64, door *DoorCash) (*Order, error) {
	if err := deliverInput(collected, pay); err != nil {
		return nil, err
	}
	if err := door.check(); err != nil {
		return nil, err
	}
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		if status == "delivered" {
			return nil
		}
		if status != "picked_up" && status != "arrived" {
			return ErrInvalidState("confirm pickup first")
		}
		// cash is taken rounded to the country's smallest unit; paid online
		// at the door, as it is (LQ3, LQ4)
		inCash := pay == nil || pay.Type == "cash"
		if expectDue != nil {
			at := doorDue
			if inCash {
				at = cashDoorDue
			}
			due, err := at(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			if due != *expectDue {
				return errAmountChanged(*expectDue, due)
			}
		}
		return a.deliverTx(ctx, tx, o, taskID, riderID, collected, pay, door, Actor{Type: "rider", ID: riderID})
	})
}

// deliverInput checks what a delivery says was taken at the door.
func deliverInput(collected int64, pay *PayInput) error {
	if collected < 0 {
		return ErrValidation("collected_amount must not be negative")
	}
	if pay != nil && pay.Type != "online" && pay.Type != "cash" {
		return ErrValidation("payment type must be cash or online")
	}
	return nil
}

// deliverTx records the locked order delivered by its rider, and the cash
// they took at the door, under the rider's name whoever taps it: the rider
// at the door, or the desk for a rider back at the store (dispatch PS2).
// Only the rider at the door leaves where they handed it over. An outside
// courier (no task, no rider: PS6) handed the store what was due at the door
// when it left with the order (HandToCourier); nothing is taken now.
// door, when the cash is taken by a page that says what the customer handed
// over: collected is worked out from it and the change given as the
// customer chose (change_balance.go).
func (a *App) deliverTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, taskID, riderID, collected int64, pay *PayInput, door *DoorCash, actor Actor) error {
	if taskID != 0 {
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET status='delivered', delivered_at=now() WHERE id=$1`, taskID); err != nil {
			return err
		}
	}
	if err := returnOverpaid(ctx, tx, o.ID); err != nil {
		return err
	}
	paid := o.Payment
	change := &doorChange{}
	// what a store balance paid is not collected at the door
	// nor is what was paid in advance, when dishes were added after
	// (prepaid > 0 only then, see prepaidDue)
	var due, fromCredit, prepaid int64
	if err := tx.QueryRow(ctx, `SELECT total - credit_paid - CASE WHEN payment_status = 'unpaid' THEN COALESCE(amount_received, 0) ELSE 0 END,
		credit_paid, CASE WHEN payment_status = 'unpaid' THEN COALESCE(amount_received, 0) ELSE 0 END
		FROM orders WHERE id=$1`, o.ID).Scan(&due, &fromCredit, &prepaid); err != nil {
		return err
	}
	if o.Payment != "unpaid" {
		// Paid before it left: nothing is due at the door, and what the
		// rider typed is no cash taken (none is recorded below); the
		// audit says so too (review 5b80f72 B02-13).
		due, collected = 0, 0
	}
	if o.Payment == "unpaid" && due <= 0 && prepaid > 0 {
		// paid in advance, the added dishes from a balance (rule P4):
		// the order keeps the method it was paid with in advance and
		// what came in that way
		if _, err := tx.Exec(ctx, `UPDATE orders SET amount_received=GREATEST(0, total - credit_paid) WHERE id=$1`, o.ID); err != nil {
			return err
		}
		paid, collected = "paid", 0
	} else if o.Payment == "unpaid" && due == 0 && fromCredit > 0 {
		if _, err := tx.Exec(ctx, `UPDATE orders SET pay_type='credit', amount_received=0 WHERE id=$1`, o.ID); err != nil {
			return err
		}
		paid, collected = "paid", 0
	} else if o.Payment == "unpaid" && pay != nil && pay.Type == "online" {
		ch, name, err := resolvePay(ctx, tx, o.BranchID, *pay)
		if err != nil {
			return err
		}
		if prepaid > 0 {
			// the difference came the way the rest did: the order keeps
			// the method it was paid with in advance
			if _, err := tx.Exec(ctx, `UPDATE orders SET amount_received=total - credit_paid WHERE id=$1`, o.ID); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE orders SET pay_type='online', pay_channel_id=$2, pay_method=$3,
			amount_received=total - credit_paid WHERE id=$1`, o.ID, ch, name); err != nil {
			return err
		}
		paid, collected = "paid", 0
	} else if o.Payment == "unpaid" && riderID == 0 && due <= 0 {
		// an outside courier and nothing to collect at the door (an
		// order of nothing, the amount to pay set to 0): delivered paid,
		// nothing taken (PS6, review 4985cb9 C-3)
		paid, collected = "paid", 0
	} else if o.Payment == "unpaid" && riderID == 0 {
		// Something came to be collected after the courier left with it (a
		// new address typed with a fee, GZ9): the courier hands that over
		// too, as at the counter (PS6)
		var err error
		if collected, err = courierPays(ctx, tx, o.ID, due, prepaid, actor); err != nil {
			return err
		}
		due, paid = collected, "paid"
	} else if o.Payment == "unpaid" {
		if _, err := tx.Exec(ctx, `UPDATE orders SET pay_type='cash' WHERE id=$1 AND pay_type=''`, o.ID); err != nil {
			return err
		}
		// the cash to the smallest unit, now it is taken (LQ5)
		var err error
		if due, err = takeCash(ctx, tx, o.ID, due, actor); err != nil {
			return err
		}
		// what the customer handed over: taken at most what is due (P13),
		// the rest given back in cash or put into their balance (LQ13, LQ14)
		var given, cap *int64
		var way *string
		if door == nil {
			// the customer asked for change to be stored: a page that does
			// not say what they handed over cannot store it for them, and
			// must not drop it without a word
			if err := givenNeeded(ctx, tx, o.ID, due); err != nil {
				return err
			}
		}
		if door != nil {
			collected, given = min(door.Given, due), &door.Given
			if change, err = a.changeAtDoor(ctx, tx, o, door.Given-due, door.ChangeTo, door.Agreed); err != nil {
				return err
			}
			if door.Given > due {
				way, cap = &change.To, change.Cap
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO cash_collections (order_id, branch_id, rider_id, amount_due,
			amount_collected, amount_given, change_in, change_cash, change_to, change_cap, change_agreed)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (order_id) DO NOTHING`,
			o.ID, o.BranchID, riderID, due, collected, given, change.Store, change.Back, way, cap, change.Agreed)
		if err != nil {
			return err
		}
		if door != nil && tag.RowsAffected() == 1 {
			if err := a.storeChange(ctx, tx, o, change, door.Given, due, actor); err != nil {
				return err
			}
		} else {
			change = &doorChange{}
		}
		// more than was due is paid too; the difference shows when the
		// cash is counted
		if collected >= due {
			paid = "paid"
			// the difference of an order paid in advance came in cash
			if prepaid > 0 {
				if _, err := tx.Exec(ctx, `UPDATE orders SET topup_cash=$2, amount_received=total - credit_paid WHERE id=$1`,
					o.ID, due); err != nil {
					return err
				}
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='delivered', payment_status=$2,
		completed_at=now(), version=version+1, updated_at=now() WHERE id=$1`, o.ID, paid); err != nil {
		return err
	}
	if err := tripDrop(ctx, tx, o.ID, "delivered", ""); err != nil {
		return err
	}
	// the place a customer had this delivered to goes into the address book
	if err := rememberDelivered(ctx, tx, o.ID); err != nil {
		return err
	}
	// where the rider handed it over (docs/MANUAL_ADDRESS_DESIGN.md §11);
	// a rider back at the store is not at the customer's door
	if actor.Type == "rider" {
		if err := dropPin(ctx, tx, o.ID, riderID); err != nil {
			return err
		}
	}
	if err := a.giftRepurchase(ctx, tx, o.ID); err != nil {
		return err
	}
	if err := a.tellOrder(ctx, tx, o.ID, "order.delivered", "订单已送达，欢迎评价", "Your order was delivered. Tell us how it was."); err != nil {
		return err
	}
	detail := map[string]any{"amount_due": due, "amount_collected": collected}
	if change.Back > 0 || change.Store > 0 {
		detail["given"], detail["change_to"], detail["change_in"], detail["change_cash"] = collected+change.Back+change.Store, change.To,
			change.Store, change.Back
		if change.To != change.Chosen {
			detail["change_chosen"] = change.Chosen
		}
		if change.Agreed {
			detail["change_agreed"] = true
		}
	}
	if actor.Type != "rider" && riderID != 0 {
		detail["rider_id"] = riderID
	}
	if riderID == 0 {
		detail["courier"] = true
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.delivered", detail); err != nil {
		return err
	}
	// brought to the door by a rider who had broken down: nobody comes
	// for it any more
	if err := a.swapLeftTx(ctx, tx, o.ID, riderID, actor); err != nil {
		return err
	}
	var riders []int64
	if riderID != 0 {
		riders = []int64{riderID}
	}
	// completed: the platform's coupon goes into the merchant's balance
	// (W70) and the platform's fee is booked (FW6), last
	if err := booksOnCompletion(ctx, tx, o.ID); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
}

// RiderFail is the rider's report that the order they carry cannot be
// delivered (docs/DELIVERY_FAIL_DESIGN.md §4.1): "cannot reach" once the wait
// at the door is over, it and "refused" with a photo at the door.
func (a *App) RiderFail(ctx context.Context, taskID, riderID int64, in FailInput) (*Order, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		if status == "failed" {
			return nil
		}
		if status != "picked_up" && status != "arrived" {
			return ErrInvalidState("only an order you are carrying can be reported")
		}
		if err := riderFailCheck(ctx, tx, taskID, in); err != nil {
			return err
		}
		if err := a.failTx(ctx, tx, o, taskID, riderID, in, Actor{Type: "rider", ID: riderID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// ---- cash reconciliation ----

func queryCash(ctx context.Context, q Querier, where string, args ...any) ([]*CashCollection, error) {
	rows, err := q.Query(ctx, `SELECT c.id, c.order_id, o.public_no, c.rider_id, u.display_name, c.amount_due,
		c.amount_collected, c.reconcile_status, c.amount_returned, c.reconciled_at, c.note, c.created_at,
		CASE WHEN o.payment_status = 'unpaid' AND o.fulfillment_status = 'delivered'
			THEN GREATEST(0, c.amount_due - c.amount_collected) ELSE 0 END, o.late_cash, o.short_waived,
		c.amount_given, c.change_in, c.change_cash, COALESCE(c.change_to, ''), c.change_lost, c.change_agreed,
		c.change_disputed_at, c.change_dispute_done_at, c.change_dispute_note,
		(SELECT count(*) FROM cash_change_fixes f WHERE f.collection_id = c.id)::int, COALESCE(o.change_to, '')
		FROM cash_collections c JOIN users u ON u.id = c.rider_id JOIN orders o ON o.id = c.order_id
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CashCollection{}
	for rows.Next() {
		c := &CashCollection{}
		if err := rows.Scan(&c.ID, &c.OrderID, &c.PublicNo, &c.RiderID, &c.RiderName, &c.AmountDue,
			&c.AmountCollected, &c.ReconcileStatus, &c.AmountReturned, &c.ReconciledAt, &c.Note, &c.CreatedAt,
			&c.Short, &c.LateCash, &c.Waived, &c.AmountGiven, &c.ChangeIn, &c.ChangeCash, &c.ChangeTo, &c.ChangeLost, &c.ChangeAgreed,
			&c.ChangeDisputedAt, &c.ChangeDisputeDoneAt, &c.ChangeDisputeNote, &c.ChangeFixes, &c.ChangeChosen); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListCash is the newest 200: those still to check first. Each half takes its
// own newest from an index, so that a year of checked cash is not sorted for
// it (docs/MERCHANT_PERF_DESIGN.md SD2).
func (a *App) ListCash(ctx context.Context, branchID int64) ([]*CashCollection, error) {
	return queryCash(ctx, a.DB, `c.id IN (SELECT x.id FROM (
			(SELECT id, created_at, 0 AS checked FROM cash_collections WHERE branch_id=$1 AND reconcile_status = 'pending'
				ORDER BY created_at DESC, id DESC LIMIT 200)
			UNION ALL
			(SELECT id, created_at, 1 FROM cash_collections WHERE branch_id=$1 AND reconcile_status <> 'pending'
				ORDER BY created_at DESC, id DESC LIMIT 200)
			ORDER BY checked, created_at DESC, id DESC LIMIT 200) x)
		ORDER BY (c.reconcile_status='pending') DESC, c.created_at DESC, c.id DESC`, branchID)
}

func (a *App) CashBranch(ctx context.Context, id int64) (int64, error) {
	var b int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM cash_collections WHERE id=$1`, id).Scan(&b)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return b, err
}

// Reconcile records the cash the rider actually handed back to the store.
func (a *App) Reconcile(ctx context.Context, id, amountReturned int64, note string, actor Actor) (*CashCollection, error) {
	if amountReturned < 0 {
		return nil, ErrValidation("amount_returned must not be negative")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return reconcileTx(ctx, tx, id, amountReturned, note, actor, nil)
	})
	if err != nil {
		return nil, err
	}
	out, err := queryCash(ctx, a.DB, `c.id=$1`, id)
	if err != nil || len(out) == 0 {
		return nil, wrap("load cash", err)
	}
	return out[0], nil
}

// reconcileTx records what the rider handed back for one collection, by
// itself or in a hand-in of all a rider holds (dispatch PS3); more says so
// in the audit.
func reconcileTx(ctx context.Context, tx pgx.Tx, id, amountReturned int64, note string, actor Actor, more map[string]any) error {
	var status string
	var collected, stored, branchID, orderID int64
	if err := tx.QueryRow(ctx, `SELECT reconcile_status, amount_collected, change_in, branch_id, order_id
		FROM cash_collections WHERE id=$1 FOR UPDATE`, id).Scan(&status, &collected, &stored, &branchID, &orderID); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if status != "pending" {
		return ErrInvalidState("already reconciled")
	}
	// the rider holds, with the cash taken for the order, the change of it
	// that went into the customer's balance: handed back together (LQ16)
	next := "reconciled"
	if amountReturned != collected+stored {
		next = "discrepancy"
	}
	if _, err := tx.Exec(ctx, `UPDATE cash_collections SET reconcile_status=$2, amount_returned=$3,
		reconciled_by=$4, reconciled_at=now(), note=$5 WHERE id=$1`, id, next, amountReturned, actor.ID, note); err != nil {
		return err
	}
	detail := map[string]any{"amount_collected": collected, "amount_returned": amountReturned}
	if stored > 0 {
		detail["change_in"] = stored
	}
	for k, v := range more {
		detail[k] = v
	}
	if err := audit(ctx, tx, branchID, orderID, actor, "cash."+next, detail); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
}

// SettleShort closes an order the rider collected too little for
// (docs/PRICING_CHECK.md P2): "collected" says the store got the rest in
// cash afterwards, "waived" that it lets the rest go. Either way the order
// is paid from now on, and counts in the takings of today.
func (a *App) SettleShort(ctx context.Context, id int64, action, note string, actor Actor) (*CashCollection, error) {
	if action != "collected" && action != "waived" {
		return nil, ErrValidation("action is collected or waived")
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return nil, ErrValidation("note is too long")
	}
	if action == "waived" && note == "" {
		return nil, ErrValidation("say why the rest is not collected")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var orderID int64
		if err := tx.QueryRow(ctx, `SELECT order_id FROM cash_collections WHERE id=$1`, id).Scan(&orderID); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		var due, collected int64
		if err := tx.QueryRow(ctx, `SELECT amount_due, amount_collected FROM cash_collections WHERE id=$1 FOR UPDATE`,
			id).Scan(&due, &collected); err != nil {
			return err
		}
		short := due - collected
		if o.Payment != "unpaid" || o.Fulfillment != "delivered" || short <= 0 {
			return ErrInvalidState("this order is not short of money")
		}
		// late: cash taken at the store now; waived: never received. The
		// cash part of an order paid in advance is what the rider took plus
		// what the store takes now.
		late, waived, cash := short, int64(0), due
		if action == "waived" {
			late, waived, cash = 0, short, collected
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET late_cash=$2, short_waived=$3, payment_status='paid',
			topup_cash = CASE WHEN amount_received IS NOT NULL THEN $4 ELSE topup_cash END,
			amount_received = total - credit_paid - $3, version=version+1, updated_at=now() WHERE id=$1`,
			o.ID, late, waived, cash); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "cash.short_"+action,
			map[string]any{"amount_due": due, "amount_collected": collected, "short": short, "note": note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	out, err := queryCash(ctx, a.DB, `c.id=$1`, id)
	if err != nil || len(out) == 0 {
		return nil, wrap("load cash", err)
	}
	return out[0], nil
}

// ---- failed deliveries ----

// Redeliver sends a failed delivery out again: the food is back at the store,
// so the order returns to "awaiting handoff" with a (possibly different) rider.
func (a *App) Redeliver(ctx context.Context, orderID, riderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" || o.Fulfillment != "delivery_failed" {
			return ErrInvalidState("only a failed delivery can be sent out again")
		}
		// an outside courier is booked for it (docs/COURIER_PICKUP_DESIGN.md §4)
		if err := courierBookedTx(ctx, tx, o.ID); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts p JOIN users u ON u.id = p.user_id
			WHERE p.user_id=$1 AND p.branch_id=$2 AND p.kind='rider' AND u.active)`, riderID, o.BranchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("rider not found in this branch")
		}
		var prev int64
		err := tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 FOR UPDATE`, o.ID).Scan(&prev)
		switch {
		case isNoRows(err):
			// an outside courier brought it back (docs/DELIVERY_FAIL_DESIGN.md
			// §4.5): no rider had it, a new task starts
			if _, err := tx.Exec(ctx, `INSERT INTO delivery_tasks (order_id, branch_id, rider_id) VALUES ($1,$2,$3)`,
				o.ID, o.BranchID, riderID); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			// a check of the ticket is the rider's who typed it before it left (§5.6)
			if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET rider_id=$2, assignment_version=assignment_version+1,
			status='assigned', fail_reason='', assigned_at=now(), picked_up_at=NULL, arrived_at=NULL, seen_at=NULL,
			checked_at=NULL, checked_by=NULL, wait_started_at=NULL, wait_minutes=0, calls=0, texts=0, fail_code='',
			failed_at=NULL, failed_by=NULL, photo_later=false
			WHERE order_id=$1`,
				o.ID, riderID); err != nil {
				return err
			}
		}
		// what the customer said ("bring it again") is answered (§4.2); whose
		// fault it was stays with the order (§4.6)
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='awaiting_handoff', handed_off_at=NULL,
			redeliver_asked_at=NULL, version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		o.Fulfillment = "awaiting_handoff"
		// the change of this delivery (PS8): the one who failed hands theirs
		// in with what they hold; the same rider keeps it
		if _, err := giveChangeTx(ctx, tx, o, riderID, nil, nil, false, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.redeliver",
			map[string]any{"rider_id": riderID, "previous_rider_id": prev}); err != nil {
			return err
		}
		// the rider is told on the phone, as when assigned (review 5b80f72
		// B02-5); the one who failed, when it is someone else, too
		if err := a.pushRider(ctx, tx, riderID, o.ID, "assigned"); err != nil {
			return err
		}
		riders := []int64{riderID}
		if prev != 0 && prev != riderID {
			if err := a.pushRider(ctx, tx, prev, o.ID, "reassigned"); err != nil {
				return err
			}
			riders = append(riders, prev)
		}
		if err := a.departUnchecked(ctx, tx, o, actor); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
	})
}
