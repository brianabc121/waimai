package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The dispatch desk (docs/DISPATCH_DESIGN.md): three columns of delivery
// orders, still being made, packed and waiting for a rider, on the road;
// the riders in the order they get the next delivery.

// errNotPacked: a rider is assigned only to an order that is packed
// (brian 2026-12-16, §7.3).
var errNotPacked = Err(http.StatusConflict, "ITEMS_NOT_READY", "a rider can be assigned once the order is packed")

// TripMaxOrders bounds the store's "at most this many orders a trip" (§7.1,
// Q6): going over only warns.
const (
	TripMaxDefault = 3
	tripMaxLimit   = 20
	// dispatchBatchMax is the most orders one tap gives a rider.
	dispatchBatchMax = 20
)

// DispatchPick is an order picked on the desk and the rider it had on the
// screen (0 none): somebody else giving it away meanwhile is not overruled.
type DispatchPick struct {
	ID  int64 `json:"id"`
	Was int64 `json:"was"`
	// CheckDigits: handed over at once (Handoff), the last 3 digits of the
	// order number on its bag's ticket (docs/HANDOFF_CHECK_DESIGN.md §6.1).
	CheckDigits string `json:"check_digits,omitempty"`
	// Change: the change the desk gives the rider for it, typed over what
	// the desk worked out, with Due, what it showed was to take at the door
	// (docs/RIDER_FINISH_DESIGN.md §7, PS8); nil, worked out.
	Change *int64 `json:"change,omitempty"`
	Due    *int64 `json:"due,omitempty"`
}

// DispatchAssign gives the picked orders to one rider; Handoff also hands
// them over at once, the rider standing at the counter (§7.1).
type DispatchAssign struct {
	RiderID int64          `json:"rider_id"`
	Orders  []DispatchPick `json:"orders"`
	Handoff bool           `json:"handoff"`
}

// BatchAssign gives every picked order to the rider in one transaction: one
// that cannot be is named and none is given (§7.1). The rider hears once for
// the lot.
func (a *App) BatchAssign(ctx context.Context, branchID int64, idemKey string, in DispatchAssign, actor Actor) ([]*Order, error) {
	if in.RiderID == 0 {
		return nil, ErrValidation("pick a rider")
	}
	if len(in.Orders) == 0 || len(in.Orders) > dispatchBatchMax {
		return nil, ErrValidation(fmt.Sprintf("pick 1 to %d orders", dispatchBatchMax))
	}
	picks := slices.Clone(in.Orders)
	// one lock order for every desk: two batches never wait on each other
	sort.Slice(picks, func(i, j int) bool { return picks[i].ID < picks[j].ID })
	for i := range picks {
		if i > 0 && picks[i].ID == picks[i-1].ID {
			return nil, ErrValidation("an order is picked twice")
		}
		if c := picks[i].Change; c != nil && (*c < 0 || *c > floatMax) {
			return nil, ErrValidation("the change is 0 or more")
		}
	}
	// the orders answered with, also when the same key comes again and
	// nothing is done (review 4985cb9 C-1)
	ids := make([]int64, len(picks))
	for i, p := range picks {
		ids[i] = p.ID
	}
	// handed over at once: the staff check the ticket of every bag first (§6.1)
	if in.Handoff {
		// this store's orders only, before a digit is looked at: the check
		// told of another store's bags and wrote its tries there (review
		// 1184f67 B37-2)
		var mine int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE id = ANY($1) AND branch_id = $2`, ids, branchID).Scan(&mine); err != nil {
			return nil, err
		}
		if mine != len(ids) {
			return nil, ErrNotFound
		}
		checks := make([]checkPick, len(picks))
		for i, p := range picks {
			checks[i] = checkPick{OrderID: p.ID, Typed: p.CheckDigits}
		}
		if err := a.staffCheck(ctx, checks, in.RiderID, actor); err != nil {
			return nil, err
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("dispatch-assign:%d", branchID), idemKey, in, func() error {
			nos := []string{}
			for _, p := range picks {
				o, err := lockOrder(ctx, tx, p.ID)
				if err != nil {
					return err
				}
				if o.BranchID != branchID {
					return ErrNotFound
				}
				var no string
				var cur int64
				if err := tx.QueryRow(ctx, `SELECT o.public_no, COALESCE(t.rider_id, 0) FROM orders o
					LEFT JOIN delivery_tasks t ON t.order_id = o.id WHERE o.id=$1`, o.ID).Scan(&no, &cur); err != nil {
					return err
				}
				if cur != p.Was {
					var name string
					if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT display_name FROM users WHERE id=$1), '')`, cur).Scan(&name); err != nil {
						return err
					}
					return ErrD(http.StatusConflict, "TAKEN", "the order was given to another rider meanwhile",
						map[string]any{"order_id": o.ID, "public_no": no, "rider_id": cur, "rider_name": name})
				}
				changed, err := a.assignTx(ctx, tx, o, in.RiderID, p.Change, p.Due, actor, false)
				if err != nil {
					return aboutOrder(err, o.ID, no)
				}
				if in.Handoff {
					if err := a.handoff(ctx, tx, o, actor); err != nil {
						return aboutOrder(err, o.ID, no)
					}
				}
				if changed {
					nos = append(nos, no)
				}
			}
			return a.pushRiderMany(ctx, tx, in.RiderID, nos)
		})
	})
	if err != nil {
		return nil, err
	}
	return queryOrders(ctx, a.DB, `o.id = ANY($1) ORDER BY o.id`, ids)
}

// aboutOrder names the order an error of a batch is about.
func aboutOrder(err error, orderID int64, no string) error {
	e, ok := err.(*Error)
	if !ok {
		return err
	}
	out := *e
	out.Details = map[string]any{"order_id": orderID, "public_no": no, "detail": e.Details}
	return &out
}

// pushRiderMany tells the rider about several new deliveries at once.
func (a *App) pushRiderMany(ctx context.Context, tx pgx.Tx, riderID int64, nos []string) error {
	if riderID == 0 || len(nos) == 0 {
		return nil
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices WHERE user_id=$1)`, riderID).Scan(&has); err != nil || !has {
		return err
	}
	body := strings.Join(nos, " · ")
	if r := []rune(body); len(r) > 160 {
		body = string(r[:159]) + "…"
	}
	return enqueue(ctx, tx, "push", pushJob{UserID: riderID, Message: PushMessage{
		TitleKey: "sys.push.rider.assigned", Body: body, Tag: "assigned", URL: "/work"}})
}

// assignTx gives the locked order to the rider and says whether anything
// changed. The rider is given the order's change from the drawer (change
// typed by the desk with the due it showed, or worked out, PS8); a rider it
// is taken from hands theirs back (PS9). push: the rider hears about this
// one order on the phone (a batch tells them once for all). At a store that
// does not check the ticket the order leaves with it (departUnchecked).
func (a *App) assignTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, riderID int64, change, due *int64, actor Actor, push bool) (bool, error) {
	if err := notDineIn(o); err != nil {
		return false, err
	}
	if o.ServiceType != "delivery" {
		return false, ErrInvalidState("pickup orders have no rider")
	}
	// a parcel goes out once its boxes are at the store (docs/PARCEL_DESIGN.md §5.6)
	if o.Kind == KindParcel && o.Fulfillment != "awaiting_handoff" {
		return false, ErrInvalidState("the boxes are not at the store yet")
	}
	if o.Acceptance != "accepted" || (o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff") {
		return false, ErrInvalidState("a rider can only be assigned before handoff")
	}
	// brian 2026-12-16: no rider before the order is made, that is packed
	// (docs/DISPATCH_DESIGN.md §7.3). An order sent back to the kitchen by
	// an add-on keeps the rider it had, who cannot be changed till it is
	// packed again (Q19).
	if o.Fulfillment != "awaiting_handoff" {
		return false, errNotPacked
	}
	// a 商家拼单 to one place leaves together (SJ27)
	if err := runReadyTx(ctx, tx, o.ID); err != nil {
		return false, err
	}
	// an outside courier is booked for it (docs/COURIER_PICKUP_DESIGN.md §4)
	if err := courierBookedTx(ctx, tx, o.ID); err != nil {
		return false, err
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts p JOIN users u ON u.id = p.user_id
		WHERE p.user_id=$1 AND p.branch_id=$2 AND p.kind='rider' AND u.active)`, riderID, o.BranchID).Scan(&ok); err != nil {
		return false, err
	}
	if !ok {
		return false, ErrValidation("rider not found in this branch")
	}
	riders := []int64{riderID}
	var prev int64
	var shown bool
	err := tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 FOR UPDATE`, o.ID).Scan(&prev)
	switch {
	case isNoRows(err):
		if _, err := tx.Exec(ctx, `INSERT INTO delivery_tasks (order_id, branch_id, rider_id) VALUES ($1,$2,$3)`,
			o.ID, o.BranchID, riderID); err != nil {
			return false, err
		}
	case err != nil:
		return false, err
	case prev == riderID:
		// theirs already: nothing but the change they were not given for
		// it yet (typed 0 the first time, or nothing was to take at the
		// door then and an add-on made it so). The desk shows that change
		// as not given and asks for it out of the drawer, so it is written
		// down (PS8, LQ8; review 21f1e0c B34+B35-1): only what the desk
		// typed, a tap again without it gives none. The rider is not told
		// again.
		if change == nil || *change <= 0 {
			return false, nil
		}
		given, err := giveChangeTx(ctx, tx, o, riderID, change, due, false, actor)
		if err != nil || !given {
			return false, err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return false, err
		}
		return false, notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
	default:
		riders = append(riders, prev)
		// the first rider holds its change: the desk shows that amount as
		// given and sends it back as it is, nobody typed it (giveChangeTx)
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_floats WHERE order_id=$1 AND rider_id=$2 AND status='out')`,
			o.ID, prev).Scan(&shown); err != nil {
			return false, err
		}
		// the new rider checks the ticket again (docs/HANDOFF_CHECK_DESIGN.md §5.6)
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET rider_id=$2, assignment_version=assignment_version+1,
			status='assigned', assigned_at=now(), seen_at=NULL, checked_at=NULL, checked_by=NULL WHERE order_id=$1`, o.ID, riderID); err != nil {
			return false, err
		}
		// still at the store with it: the change comes back as it was (PS9)
		if err := changeBackTx(ctx, tx, o.ID, prev, "reassigned", actor); err != nil {
			return false, err
		}
	}
	if _, err := giveChangeTx(ctx, tx, o, riderID, change, due, shown, actor); err != nil {
		return false, err
	}
	if err := bump(ctx, tx, o.ID); err != nil {
		return false, err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.assigned",
		map[string]any{"rider_id": riderID, "previous_rider_id": prev}); err != nil {
		return false, err
	}
	if push {
		if err := a.pushRider(ctx, tx, riderID, o.ID, "assigned"); err != nil {
			return false, err
		}
	}
	if err := a.pushRider(ctx, tx, prev, o.ID, "reassigned"); err != nil {
		return false, err
	}
	if err := a.departUnchecked(ctx, tx, o, actor); err != nil {
		return false, err
	}
	return true, notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
}

// UnassignRider takes the rider off an order they have not collected (§8,
// Q9): the order waits for a rider again and the rider is told.
func (a *App) UnassignRider(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Acceptance != "accepted" {
			return ErrInvalidState("order is not active")
		}
		var riderID int64
		var status string
		err := tx.QueryRow(ctx, `SELECT rider_id, status FROM delivery_tasks WHERE order_id=$1 FOR UPDATE`, o.ID).Scan(&riderID, &status)
		if isNoRows(err) {
			return Err(http.StatusConflict, "NO_RIDER", "no rider has this order")
		} else if err != nil {
			return err
		}
		if status != "assigned" {
			return Err(http.StatusConflict, "RIDER_HAS_IT", "the rider collected it already")
		}
		// The task goes: assigning again starts a new one, and the rider's
		// phone finds theirs gone (NOT_ASSIGNED). The conversation with the
		// customer pauses till the next rider has it.
		if _, err := tx.Exec(ctx, `DELETE FROM delivery_tasks WHERE order_id=$1`, o.ID); err != nil {
			return err
		}
		// the rider is at the store with it: the change comes back as it was (PS9)
		if err := changeBackTx(ctx, tx, o.ID, riderID, "unassigned", actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `WITH t AS (UPDATE rider_threads SET ended_at=now() WHERE order_id=$1 AND ended_at IS NULL RETURNING order_id)
			INSERT INTO rider_messages (order_id, sender, kind, body) SELECT order_id, 'system', 'event', 'ended' FROM t`, o.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.unassigned", map[string]any{"rider_id": riderID}); err != nil {
			return err
		}
		if err := a.pushRider(ctx, tx, riderID, o.ID, "unassigned"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// UndoHandoff takes back an order handed over by mistake while the rider is
// still at the store (§8, Q10): it waits at the counter again for the same
// rider, and leaves their trip. Once they left, it can only be reported
// failed and brought back.
func (a *App) UndoHandoff(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	return a.undoHandoff(ctx, orderID, 0, false, actor)
}

// BackToCounter puts an order on its way back to waiting for its rider
// (退回到待交骑手, docs/ORDER_ACTIONS_DESIGN.md §9). While the rider is at the
// store it is UndoHandoff; once they left, only when the person says the bag
// is back at the store (returned): else RIDER_LEFT, and the page asks. It is
// no failed delivery: nobody was at the door for nothing. No money moves
// (PS4): the change given for it stays with the rider, who has the order
// still, and an order whose cash was taken cannot go back.
func (a *App) BackToCounter(ctx context.Context, orderID int64, expectedVersion int, returned bool, actor Actor) (*Order, error) {
	return a.undoHandoff(ctx, orderID, expectedVersion, returned, actor)
}

func (a *App) undoHandoff(ctx context.Context, orderID int64, expectedVersion int, returned bool, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if err := checkVersion(o, expectedVersion); err != nil {
			return err
		}
		if o.Acceptance != "accepted" || o.Fulfillment != "out_for_delivery" && !(returned && o.Fulfillment == "arrived") {
			return ErrInvalidState("only an order that just went out can be taken back")
		}
		var riderID int64
		var status string
		err := tx.QueryRow(ctx, `SELECT rider_id, status FROM delivery_tasks WHERE order_id=$1 FOR UPDATE`, o.ID).Scan(&riderID, &status)
		if isNoRows(err) {
			// sent with a courier: nothing of ours to take back
			return ErrInvalidState("only an order a rider of the store took can be taken back")
		} else if err != nil {
			return err
		}
		if status != "picked_up" && !(returned && status == "arrived") {
			return ErrInvalidState("only an order that just went out can be taken back")
		}
		// money taken at the door stays with the rider who took it (PS4)
		var collected bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cash_collections WHERE order_id=$1)`, o.ID).Scan(&collected); err != nil {
			return err
		}
		if collected {
			return Err(http.StatusConflict, "COLLECTED", "cash was taken at the door for this order")
		}
		var trip string
		err = tx.QueryRow(ctx, `SELECT t.status FROM rider_trip_orders x JOIN rider_trips t ON t.id = x.trip_id
			WHERE x.order_id=$1 AND x.outcome='' ORDER BY x.id DESC LIMIT 1`, o.ID).Scan(&trip)
		if err != nil && !isNoRows(err) {
			return err
		}
		if trip != "loading" && !returned {
			return Err(http.StatusConflict, "RIDER_LEFT", "the rider has left the store: report it failed to bring it back")
		}
		// back at the counter: the ticket is checked again (docs/HANDOFF_CHECK_DESIGN.md §5.6)
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET status='assigned', picked_up_at=NULL, arrived_at=NULL,
			checked_at=NULL, checked_by=NULL, wait_started_at=NULL, wait_minutes=0, calls=0, texts=0 WHERE order_id=$1`, o.ID); err != nil {
			return err
		}
		if err := tripDrop(ctx, tx, o.ID, "removed", ""); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='awaiting_handoff', handed_off_at=NULL,
			version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.handoff_undone",
			map[string]any{"rider_id": riderID, "returned": returned && trip != "loading"}); err != nil {
			return err
		}
		// a bike that broke down before it left: nobody comes for the bag, and
		// a breakdown with nothing left on it is done (docs/RIDER_SWAP_DESIGN.md
		// §4.1; review d70f746 B37-4: it stayed open for days)
		if err := a.swapLeftTx(ctx, tx, o.ID, riderID, actor); err != nil {
			return err
		}
		if err := a.pushRider(ctx, tx, riderID, o.ID, "handoff_undone"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// StaffFail reports, for the rider, that an order they carry cannot be
// delivered (§8): their phone died, they called the store. It is what the
// rider's own report does, by the person at the desk, who does not wait at
// the door nor take a photo (docs/DELIVERY_FAIL_DESIGN.md §4.1).
func (a *App) StaffFail(ctx context.Context, orderID int64, in FailInput, actor Actor) (*Order, error) {
	in.PhotoLater = false
	if err := in.clean(); err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		var taskID, riderID int64
		var status string
		err := tx.QueryRow(ctx, `SELECT id, rider_id, status FROM delivery_tasks WHERE order_id=$1 FOR UPDATE`, o.ID).
			Scan(&taskID, &riderID, &status)
		if isNoRows(err) {
			return Err(http.StatusConflict, "NO_RIDER", "no rider has this order")
		} else if err != nil {
			return err
		}
		if status == "failed" {
			return nil
		}
		if status != "picked_up" && status != "arrived" {
			return ErrInvalidState("only an order a rider is carrying can be reported")
		}
		if err := a.failTx(ctx, tx, o, taskID, riderID, in, actor); err != nil {
			return err
		}
		if err := a.pushRider(ctx, tx, riderID, o.ID, "failed_by_store"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// ---- the riders in turn (§7.2, Q5) ----

// QueuedRider is a rider as the dispatch desk lines them up.
type QueuedRider struct {
	RiderInfo
	// State: in (at the store, free), away (no trip but far from the
	// store), out (on a trip), elsewhere (on a trip for another store they
	// ride for, Elsewhere names it; docs/ORDERS_RIDER_BAR_DESIGN.md Q9), lost
	// (no position for a while), trouble (broke down, not back in the queue
	// yet, docs/RIDER_SWAP_DESIGN.md Q8), off (off duty).
	State     string `json:"state"`
	Elsewhere string `json:"elsewhere,omitempty"`
	// Since: at the store since (back from the last trip, or on duty).
	Since *time.Time `json:"since"`
	// LeftAt and BackAt: on a trip, when they left and when they should be back.
	LeftAt *time.Time `json:"left_at"`
	BackAt *time.Time `json:"back_at"`
	// Carrying: orders on the rider's trip not dropped yet; Waiting:
	// orders given to them they have not collected.
	Carrying int `json:"carrying"`
	Waiting  int `json:"waiting"`
	// Next marks the first in turn.
	Next            bool                  `json:"next"`
	QueueAdjustment *RiderQueueAdjustment `json:"queue_adjustment,omitempty"`
	// Trouble: the rider broke down and is not back in the queue yet
	// (State trouble, docs/RIDER_SWAP_DESIGN.md §4.5, Q8).
	Trouble    *TroubleBrief `json:"trouble,omitempty"`
	queueSince time.Time
	// CashHeld: the store's cash the rider holds (LQ10): taken at the door
	// and not handed back yet (CashTaken, PS1, the same as the cash page's)
	// and the change of the orders out (Float, LQ8, PS8), of it FloatBack
	// that of the orders they no longer carry, to hand in now. FloatShort is
	// the gap of change that came back short, still in their name.
	CashHeld   int64 `json:"cash_held"`
	CashTaken  int64 `json:"cash_taken"`
	Float      int64 `json:"float"`
	FloatBack  int64 `json:"float_back"`
	FloatShort int64 `json:"float_short"`
	// The rider bar on the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md §3);
	// only RiderBar fills these: the lane (out, wait, free, off), the store's
	// orders on their hands, where their trip is (loading, out, returning),
	// today's shift on the store's rota and a leave they are on now.
	Lane   string          `json:"lane,omitempty"`
	Orders []RiderBarOrder `json:"orders,omitempty"`
	Trip   string          `json:"trip,omitempty"`
	Shift  *RiderShift     `json:"shift,omitempty"`
	Leave  *RiderLeave     `json:"leave,omitempty"`
}

// awayMeters: a rider without a trip this far from the store is not at it.
const awayMeters = 300

// RiderQueue returns the same queue for the dispatch and order desks.
func (a *App) RiderQueue(ctx context.Context, branchID int64) ([]QueuedRider, *LatLng, error) {
	return readRiderQueue(ctx, a.DB, branchID)
}

func readRiderQueue(ctx context.Context, db Querier, branchID int64) ([]QueuedRider, *LatLng, error) {
	board, store, err := riderBoard(ctx, db, branchID)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, len(board))
	for i, r := range board {
		ids[i] = r.ID
	}
	type tripInfo struct {
		status          string
		started, left   *time.Time
		durationS, dist *int
		pending         int
		lastEnd, duty   *time.Time
		waiting         int
		cash            int64
		float, short    int64
		floatBack       int64
		trouble         *TroubleBrief
		// troubleAt: the other store the rider's breakdown is with
		troubleAt string
		cleared   *time.Time
	}
	info := map[int64]*tripInfo{}
	rows, err := db.Query(ctx, `SELECT u.id,
			t.status, t.started_at, t.left_store_at, t.planned_duration_s, t.planned_distance_m,
			COALESCE((SELECT count(*) FROM rider_trip_orders x WHERE x.trip_id = t.id AND x.outcome = ''), 0)::int,
			(SELECT max(COALESCE(d.returned_at, d.ended_at)) FROM rider_trips d WHERE d.rider_id = u.id AND d.branch_id = $1
				AND d.status = 'done' AND d.ended_at > now() - interval '24 hours'
				AND NOT (d.end_reason = 'empty' AND d.left_store_at IS NULL)),
			COALESCE((SELECT r.duty_since FROM rider_status r WHERE r.user_id = u.id AND r.on_duty),
				(SELECT max(sh.started_at) FROM staff_shifts sh WHERE sh.user_id = u.id
					AND sh.branch_id = $1 AND sh.ended_at IS NULL AND NOT sh.voided)),
			(SELECT count(*) FROM delivery_tasks k WHERE k.rider_id = u.id AND k.branch_id = $1 AND k.status = 'assigned')::int,
			(SELECT COALESCE(sum(c.amount_collected + c.change_in), 0) FROM cash_collections c WHERE c.rider_id = u.id AND c.branch_id = $1
				AND c.reconcile_status = 'pending')::bigint,
			(SELECT COALESCE(sum(f.amount), 0) FROM rider_floats f WHERE f.rider_id = u.id AND f.branch_id = $1
				AND f.status = 'out')::bigint,
			(SELECT COALESCE(sum(f.amount - f.returned), 0) FROM rider_floats f WHERE f.rider_id = u.id AND f.branch_id = $1
				AND f.status = 'short' AND f.settle = '')::bigint,
			(SELECT COALESCE(sum(f.amount), 0) FROM rider_floats f WHERE f.rider_id = u.id AND f.branch_id = $1
				AND `+floatsBackSQL+`)::bigint,
			tr.id, tr.kind, tr.status, tr.branch_id, tr.store,
			(SELECT max(x.cleared_at) FROM rider_troubles x WHERE x.rider_id = u.id AND x.cleared_at > now() - interval '24 hours')
		FROM unnest($2::bigint[]) AS u(id)
		LEFT JOIN LATERAL (SELECT x.id, x.kind, x.status, x.branch_id, (SELECT b.name FROM branches b WHERE b.id = x.branch_id) AS store
			FROM rider_troubles x WHERE x.rider_id = u.id AND x.cleared_at IS NULL
			ORDER BY (x.branch_id = $1) DESC, x.id DESC LIMIT 1) tr ON true
		LEFT JOIN rider_trips t ON t.rider_id = u.id AND t.status <> 'done' AND t.branch_id = $1`, branchID, ids)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var status *string
		var trID, trBranch *int64
		var trKind, trStatus, trStore *string
		ti := &tripInfo{}
		if err := rows.Scan(&id, &status, &ti.started, &ti.left, &ti.durationS, &ti.dist, &ti.pending, &ti.lastEnd, &ti.duty, &ti.waiting, &ti.cash,
			&ti.float, &ti.short, &ti.floatBack, &trID, &trKind, &trStatus, &trBranch, &trStore, &ti.cleared); err != nil {
			rows.Close()
			return nil, nil, err
		}
		// A breakdown is the rider's wherever it was told (§4.5: no new
		// orders, last in the queue once fixed), so the other stores they
		// ride for keep them out of the queue too. But the record is the
		// store's it was told to: here only that there is one, and where
		// (review 21f1e0c B34+B35-10: the other store was given the record's
		// number and kind, and had no card to clear it by).
		switch {
		case trID == nil:
		case *trBranch == branchID:
			ti.trouble = &TroubleBrief{ID: *trID, Kind: *trKind, Status: *trStatus}
		default:
			ti.troubleAt = "?"
			if trStore != nil && *trStore != "" {
				ti.troubleAt = *trStore
			}
		}
		if status != nil {
			ti.status = *status
		}
		info[id] = ti
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// on a trip for another store they ride for: not free here (Q9)
	elsewhere := map[int64]string{}
	if err := rowsEach(ctx, db, `SELECT DISTINCT ON (t.rider_id) t.rider_id, b.name FROM rider_trips t
		JOIN branches b ON b.id = t.branch_id
		WHERE t.rider_id = ANY($2) AND t.status <> 'done' AND t.branch_id <> $1
		ORDER BY t.rider_id, t.started_at DESC`, []any{branchID, ids}, func(r pgx.Rows) error {
		var id int64
		var name string
		if err := r.Scan(&id, &name); err != nil {
			return err
		}
		elsewhere[id] = name
		return nil
	}); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	out := make([]QueuedRider, 0, len(board))
	for _, r := range board {
		q := QueuedRider{RiderInfo: r}
		ti := info[r.ID]
		if ti == nil {
			ti = &tripInfo{}
		}
		q.Carrying, q.Waiting = ti.pending, ti.waiting
		q.CashTaken, q.Float, q.FloatBack, q.FloatShort, q.CashHeld = ti.cash, ti.float, ti.floatBack, ti.short, ti.cash+ti.float
		q.Trouble = ti.trouble
		switch {
		case !r.OnDuty:
			q.State = "off"
		case ti.trouble != nil:
			// broken down: not given new orders until fixed or back (Q8)
			q.State = "trouble"
		case ti.troubleAt != "":
			// broken down, told to another store: that store sees to it
			q.State, q.Elsewhere = "trouble", ti.troubleAt
		case ti.status == "" && elsewhere[r.ID] != "":
			q.State, q.Elsewhere = "elsewhere", elsewhere[r.ID]
		case r.Contact == "lost":
			q.State = "lost"
		case ti.status == "out":
			q.State = "out"
		case ti.status == "" && r.DistanceM != nil && *r.DistanceM > awayMeters:
			q.State = "away"
		default:
			q.State = "in"
		}
		// A rider can go off duty before their trip is closed.
		if ti.status == "out" {
			q.LeftAt = ti.left
			if q.LeftAt == nil {
				q.LeftAt = ti.started
			}
			q.BackAt = expectBack(q.LeftAt, ti.durationS, ti.dist, ti.pending)
		}
		if r.OnDuty && ti.status != "out" && q.State != "elsewhere" && q.State != "trouble" {
			// in the queue (brian 2026-12-17: by this alone): on duty
			// since or back from the last trip, whichever is later;
			// collecting now counts from when that began. The desk can move
			// riders within this wait (dispatch_rider_queue, §21).
			since := ti.duty
			if ti.lastEnd != nil && (since == nil || ti.lastEnd.After(*since)) {
				since = ti.lastEnd
			}
			// back in the queue after a breakdown: last (§4.5)
			if ti.cleared != nil && (since == nil || ti.cleared.After(*since)) {
				since = ti.cleared
			}
			if since != nil {
				q.queueSince = *since
			}
			// Loading can affect automatic order without starting a new wait.
			if ti.status == "loading" && ti.started != nil && (since == nil || ti.started.Before(*since)) {
				since = ti.started
			}
			if since == nil {
				since = &now
			}
			q.Since = since
		}
		out = append(out, q)
	}
	// the queue is who has waited longest at the store, nothing else: where
	// a rider is, the phone's signal and when one on a trip should be back
	// do not count (brian 2026-12-17). Riders out on a trip come after, in
	// the order they left, and join the queue when back; off duty last.
	group := func(q QueuedRider) int {
		switch {
		case q.State == "off":
			return 2
		case q.Since == nil:
			return 1
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if group(x) != group(y) {
			return group(x) < group(y)
		}
		switch group(x) {
		case 0:
			if !x.Since.Equal(*y.Since) {
				return x.Since.Before(*y.Since)
			}
			return x.ID < y.ID
		case 1:
			if (x.LeftAt != nil) != (y.LeftAt != nil) {
				return x.LeftAt != nil
			}
			if x.LeftAt != nil && !x.LeftAt.Equal(*y.LeftAt) {
				return x.LeftAt.Before(*y.LeftAt)
			}
		}
		return false
	})
	var saved []riderQueueEntry
	if err := db.QueryRow(ctx, `SELECT dispatch_rider_queue FROM branches WHERE id=$1`, branchID).Scan(&saved); err != nil {
		return nil, nil, err
	}
	applyRiderQueue(out, saved)
	if len(out) > 0 && group(out[0]) == 0 {
		out[0].Next = true
	}
	return out, store, nil
}

// expectBack is when a rider on a trip should be back: the planned round
// trip from when they left, or riding the planned distance at 20 km/h with
// two minutes a stop; nil when nothing is known.
func expectBack(left *time.Time, durationS, distM *int, stops int) *time.Time {
	if left == nil {
		return nil
	}
	var d time.Duration
	switch {
	case durationS != nil && *durationS > 0:
		d = time.Duration(*durationS) * time.Second
	case distM != nil && *distM > 0:
		d = time.Duration(float64(*distM)/(20000.0/3600.0)) * time.Second
	default:
		return nil
	}
	d += time.Duration(stops) * 2 * time.Minute
	t := left.Add(d)
	return &t
}

// ---- the board ----

// DispatchBoard is what the dispatch desk shows (§6, §14): the delivery
// orders in the three columns (the page sorts them by their state), when
// each was promised, the riders in turn and the counts on top.
type DispatchBoard struct {
	Orders []*Order `json:"orders"`
	// OrderIDs: every order of the board, when only some were asked for
	// (Only).
	OrderIDs []int64 `json:"order_ids,omitempty"`
	// Promise is when each order was promised to the customer: the time
	// asked for, or accepted + preparing + the delivery area's minutes.
	Promise map[int64]time.Time `json:"promise"`
	Riders  []QueuedRider       `json:"riders"`
	Store   *LatLng             `json:"store"`
	// AtStore: orders handed over whose rider has not left the store yet;
	// their handover can be taken back (§8, Q10).
	AtStore []int64 `json:"at_store"`
	// TripMax: at most this many orders a trip before the desk warns.
	TripMax int `json:"trip_max"`
	// FailWait: how long riders wait at the door of a customer they cannot
	// reach; FailRemind: how long a failed delivery waits before the desk
	// is reminded (docs/DELIVERY_FAIL_DESIGN.md §6, Q2, Q6).
	FailWait   int `json:"fail_wait"`
	FailRemind int `json:"fail_remind"`
	// Troubles: the breakdowns of the store's riders not dealt with (the
	// rider not back in the queue), each with its orders' changes of rider;
	// SwapRemind: how often the desk is reminded of one nobody was sent to
	// (docs/RIDER_SWAP_DESIGN.md §4.2, Q9).
	Troubles   []*RiderTrouble `json:"troubles"`
	SwapRemind int             `json:"swap_remind"`
	// HandoffCheck: the ticket is checked before a delivery leaves
	// (docs/HANDOFF_CHECK_DESIGN.md Q2). CheckStuck: orders at the counter
	// whose rider typed wrong digits 5 times in a row and not the right ones
	// since (§6.2, Q6); Stopped: today's tries that named the bag of another
	// order, newest first (at most 20), StoppedToday how many (Q10).
	HandoffCheck bool         `json:"handoff_check"`
	CheckStuck   []int64      `json:"check_stuck"`
	Stopped      []StoppedTry `json:"stopped"`
	StoppedToday int          `json:"stopped_today"`
	// DueMid and DueRight: what is to be collected at the door of the
	// orders nobody has yet and of those given to a rider, waiting for them
	// to type the digits or on the road (docs/RIDER_VERIFY_DESIGN.md §6),
	// added up here (PS1): the page adds up no money.
	DueMid   int64 `json:"due_mid"`
	DueRight int64 `json:"due_right"`
	// Couriers: the outside couriers on the way, by order (PS5); Near: the
	// packed orders nobody has yet that are on the same way as another (Q7);
	// Busy: how busy the store says it is (Q14).
	Couriers map[int64]*CourierJob `json:"couriers"`
	Near     map[int64]NearOrder   `json:"near"`
	Busy     DispatchBusy          `json:"busy"`
	// CourierNames: the courier platforms this store typed before, the last
	// used first (§23): one tap in the courier's form instead of typing.
	CourierNames []string `json:"courier_names"`
	// Change: by order, the change of each order paid in cash at the door
	// and what the rider brings back of it (PS8, PS10): given, what the
	// rider was given; not yet, what they will be (worked out from the
	// customer's word or a note they usually hold, Guess). The page adds
	// up no money (PS1).
	Change map[int64]BoardChange `json:"change"`
	// Finish: by rider carrying orders on the road, what they hand in when
	// every one of them is delivered and paid in cash as due (PS10): each
	// order's due and change, and Before, what they held to hand in before
	// (cash taken not handed in yet, the change of orders they no longer
	// carry). The finish sheet starts from these (§4.2, §4.3).
	Finish map[int64]RiderFinish `json:"finish"`
	// Pending: orders not accepted yet; DeliveredToday: delivered since
	// midnight on the store's clock.
	Pending        int       `json:"pending"`
	DeliveredToday int       `json:"delivered_today"`
	Now            time.Time `json:"now"`
	// Timezone is the store's, for the riders' times when no order is on
	// the board to carry it.
	Timezone string `json:"timezone"`
}

// dispatchWhere picks the orders on the desk: the store's own deliveries from
// acceptance until they are delivered or closed, parcels once their boxes
// are at the store, and platform orders a platform rider comes for until
// they are collected.
const dispatchWhere = `o.branch_id=$1 AND o.acceptance_status = 'accepted' AND (
	(o.kind = 'goods' AND o.service_type = 'delivery'
		AND o.fulfillment_status IN ('none','awaiting_handoff','out_for_delivery','arrived','delivery_failed'))
	OR (o.kind = 'parcel' AND o.service_type = 'delivery'
		AND (o.fulfillment_status IN ('awaiting_handoff','delivery_failed')
			OR (o.fulfillment_status IN ('out_for_delivery','arrived')
				AND (EXISTS (SELECT 1 FROM delivery_tasks k WHERE k.order_id = o.id AND k.status IN ('picked_up','arrived'))
					OR EXISTS (SELECT 1 FROM courier_jobs c WHERE c.order_id = o.id AND c.status = 'active')))))
	OR (o.kind = 'goods' AND o.order_type = 'platform' AND o.platform_pickup = 'rider'
		AND o.fulfillment_status IN ('none','awaiting_pickup')))`

// deliveredWhere is the orders the desk counts as delivered: the number on
// the board (DeliveredToday) and the list it opens (DispatchDelivered) read
// the same ones (review 21f1e0c B34+B35-11: the number counted every order
// marked delivered, the list only the deliveries).
const deliveredWhere = `o.service_type = 'delivery' AND o.fulfillment_status = 'delivered'`

// promiseSQL is when an order was promised to the customer (§6.1): the time
// asked for, or accepted + preparing + the delivery area's minutes and what
// how busy the store was then adds (Q14). It reads orders o, branches br and
// delivery_zones z.
const promiseSQL = `COALESCE(o.scheduled_for,
	COALESCE(o.accepted_at, o.created_at) + make_interval(mins => br.prep_minutes
		+ CASE WHEN o.service_type = 'delivery' THEN COALESCE(z.eta_minutes, 30) + ` + busyAtSQL + ` ELSE 0 END))`

// RiderFinish is what a rider on the road hands in when they are back (PS10):
// Back = Before + each order's due at the door and change; Count orders.
type RiderFinish struct {
	Back   int64 `json:"back"`
	Before int64 `json:"before"`
	Count  int   `json:"count"`
}

// boardFinish works out RiderFinish for each rider carrying orders on the
// road (out_for_delivery, arrived), from the board's dues and change.
func (a *App) boardFinish(ctx context.Context, branchID int64, orders []*Order, change map[int64]BoardChange) (map[int64]RiderFinish, error) {
	out := map[int64]RiderFinish{}
	for _, o := range orders {
		d := o.Delivery
		if d == nil || d.RiderID == 0 || o.FulfillmentStatus != "out_for_delivery" && o.FulfillmentStatus != "arrived" {
			continue
		}
		f := out[d.RiderID]
		f.Count++
		if c, ok := change[o.ID]; ok {
			f.Back += c.Back
		} else {
			f.Back += boardDue(o)
		}
		out[d.RiderID] = f
	}
	for id, f := range out {
		c, err := a.RiderCashHeld(ctx, branchID, id)
		if err != nil {
			return nil, err
		}
		f.Before = c.Owed + c.FloatBack
		f.Back += f.Before
		out[id] = f
	}
	return out, nil
}

// Dispatch reads the board of a branch.
func (a *App) Dispatch(ctx context.Context, branchID int64) (*DispatchBoard, error) {
	orders, err := queryOrders(ctx, a.DB, dispatchWhere+` ORDER BY o.created_at`, branchID)
	if err != nil {
		return nil, err
	}
	b := &DispatchBoard{Orders: orders, Promise: map[int64]time.Time{}, Now: time.Now()}
	for _, o := range orders {
		switch o.FulfillmentStatus {
		case "awaiting_handoff", "delivery_failed", "awaiting_pickup":
			// given to a rider it stands under them, typed or not
			if o.FulfillmentStatus == "awaiting_handoff" && o.Delivery != nil && o.Delivery.Status == "assigned" {
				b.DueRight += boardDue(o)
				continue
			}
			b.DueMid += boardDue(o)
		case "out_for_delivery", "arrived":
			b.DueRight += boardDue(o)
		}
	}
	// how busy the store was when it was accepted moves the promise (Q14);
	// an order asked for a time is promised that time
	rows, err := a.DB.Query(ctx, `SELECT o.id, `+promiseSQL+`
		FROM orders o JOIN branches br ON br.id = o.branch_id LEFT JOIN delivery_zones z ON z.id = o.zone_id
		WHERE `+dispatchWhere, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			rows.Close()
			return nil, err
		}
		b.Promise[id] = at
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT x.order_id FROM rider_trip_orders x JOIN rider_trips t ON t.id = x.trip_id
		WHERE t.branch_id=$1 AND t.status = 'loading' AND x.outcome = ''`, branchID)
	if err != nil {
		return nil, err
	}
	if b.AtStore, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
		return nil, err
	}
	if b.Riders, b.Store, err = a.RiderQueue(ctx, branchID); err != nil {
		return nil, err
	}
	if b.Change, err = boardChange(ctx, a.DB, branchID, orders); err != nil {
		return nil, err
	}
	if b.Finish, err = a.boardFinish(ctx, branchID, orders, b.Change); err != nil {
		return nil, err
	}
	// the couriers booked or on the way: every one is on an order of the
	// board (courierOrderTx), read with it (loadCouriers)
	b.Couriers = map[int64]*CourierJob{}
	for _, o := range orders {
		if o.Courier != nil {
			b.Couriers[o.ID] = o.Courier
		}
	}
	if b.CourierNames, err = courierNames(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if b.Near, err = nearOrders(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if b.Busy, err = readBusy(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if b.CheckStuck, b.Stopped, b.StoppedToday, err = boardChecks(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	// the customer's failed deliveries before (docs/DELIVERY_FAIL_DESIGN.md §4.6)
	if err := failRecords(ctx, a.DB, orders); err != nil {
		return nil, err
	}
	if b.Troubles, err = branchTroubles(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT br.trip_max_orders, feature_on(br.id, 'handoff_check'), br.fail_wait_minutes, br.fail_remind_minutes, br.swap_remind_minutes,
			(SELECT count(*) FROM orders o WHERE o.branch_id = br.id AND o.acceptance_status = 'pending'
				AND o.kind = 'goods' AND o.service_type <> 'dine_in' AND NOT `+runWaitingSQL+`)::int,
			(SELECT count(*) FROM orders o WHERE o.branch_id = br.id AND `+deliveredWhere+`
				AND o.completed_at >= (date_trunc('day', now() AT TIME ZONE br.timezone) AT TIME ZONE br.timezone))::int,
			br.timezone
		FROM branches br WHERE br.id=$1`, branchID).Scan(&b.TripMax, &b.HandoffCheck, &b.FailWait, &b.FailRemind, &b.SwapRemind,
		&b.Pending, &b.DeliveredToday, &b.Timezone)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return b, err
}

// Only leaves of the orders in the answer those a page was told changed
// (docs/PERFORMANCE_DESIGN.md P14), and the numbers of all of them. The sums
// and everything else on the board were worked out from every order before.
func (b *DispatchBoard) Only(ids []int64) {
	b.OrderIDs = make([]int64, len(b.Orders))
	some := []*Order{}
	for i, o := range b.Orders {
		b.OrderIDs[i] = o.ID
		if slices.Contains(ids, o.ID) {
			some = append(some, o)
		}
	}
	b.Orders = some
}

// SetTripMax sets how many orders a trip may have before the desk warns.
func (a *App) SetTripMax(ctx context.Context, branchID int64, n int, actor Actor) error {
	if err := checkTripMax(n); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return setTripMaxTx(ctx, tx, branchID, n, actor) })
}

func checkTripMax(n int) error {
	if n < 1 || n > tripMaxLimit {
		return ErrValidation(fmt.Sprintf("a trip holds 1 to %d orders", tripMaxLimit))
	}
	return nil
}

func setTripMaxTx(ctx context.Context, tx pgx.Tx, branchID int64, n int, actor Actor) error {
	tag, err := tx.Exec(ctx, `UPDATE branches SET trip_max_orders=$2 WHERE id=$1`, branchID, n)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit(ctx, tx, branchID, 0, actor, "dispatch.trip_max", map[string]any{"orders": n})
}

// DispatchSettingsInput is the owner's settings of the dispatch desk, any
// of them: the most orders a trip holds before the desk warns (Q6), what
// each level of busy adds (Q14), whether the ticket is checked.
type DispatchSettingsInput struct {
	TripMax     *int  `json:"trip_max"`
	BusyMinutes []int `json:"busy_minutes"`
	// HandoffCheck: the ticket is checked before a delivery leaves
	// (docs/HANDOFF_CHECK_DESIGN.md Q2).
	HandoffCheck *bool `json:"handoff_check"`
	// FailWait and FailRemind: the wait at the door, 3–30 minutes, and the
	// reminder of a failed delivery, 5–60 (docs/DELIVERY_FAIL_DESIGN.md §6).
	FailWait   *int `json:"fail_wait"`
	FailRemind *int `json:"fail_remind"`
	// SwapRemind: how often a breakdown nobody was sent to is reminded of,
	// 3–30 minutes (docs/RIDER_SWAP_DESIGN.md Q9).
	SwapRemind *int `json:"swap_remind"`
}

// SetDispatchSettings sets what was said of them all at once: each is
// checked before any is written, so a refusal leaves every one as it was
// (review 4985cb9 C-2).
func (a *App) SetDispatchSettings(ctx context.Context, branchID int64, in DispatchSettingsInput, actor Actor) error {
	if in.TripMax == nil && in.BusyMinutes == nil && in.HandoffCheck == nil && in.FailWait == nil && in.FailRemind == nil && in.SwapRemind == nil {
		return ErrValidation("say trip_max, busy_minutes, handoff_check, fail_wait, fail_remind or swap_remind")
	}
	if n := in.SwapRemind; n != nil && (*n < SwapRemindMin || *n > SwapRemindMax) {
		return ErrValidation(fmt.Sprintf("remind every %d to %d minutes", SwapRemindMin, SwapRemindMax))
	}
	if err := checkFailMinutes(in.FailWait, in.FailRemind); err != nil {
		return err
	}
	if in.TripMax != nil {
		if err := checkTripMax(*in.TripMax); err != nil {
			return err
		}
	}
	if in.BusyMinutes != nil {
		if err := checkBusyMinutes(in.BusyMinutes); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if in.TripMax != nil {
			if err := setTripMaxTx(ctx, tx, branchID, *in.TripMax, actor); err != nil {
				return err
			}
		}
		if in.HandoffCheck != nil {
			if err := a.setHandoffCheckTx(ctx, tx, branchID, *in.HandoffCheck, actor); err != nil {
				return err
			}
		}
		if in.FailWait != nil || in.FailRemind != nil {
			if err := setFailMinutesTx(ctx, tx, branchID, in.FailWait, in.FailRemind, actor); err != nil {
				return err
			}
		}
		if in.SwapRemind != nil {
			if err := setSwapRemindTx(ctx, tx, branchID, *in.SwapRemind, actor); err != nil {
				return err
			}
		}
		if in.BusyMinutes != nil {
			return setBusyMinutesTx(ctx, tx, branchID, in.BusyMinutes, actor)
		}
		return nil
	})
}
