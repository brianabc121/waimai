package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// The trip of a 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ23, SJ27–SJ29):
// a run to one place goes out once every order still on is packed, to one
// rider or split between two by number; the rider at the place says so once
// for every bag they carry of it, each customer is told to come with their
// number, and the groups the run was sent to read a grey line when it
// closed, did not come together, was called off, and when it arrived.

// errRunNotReady: a run to one place leaves together (SJ27, "全部做好才能派").
func errRunNotReady(ready, total int) error {
	return ErrD(http.StatusConflict, "RUN_NOT_READY", "a group order to one place goes once all its orders are packed",
		map[string]any{"ready": ready, "total": total})
}

// runReadyTx refuses a rider for an order of a run to one place while an
// order still on of the run is being made. Orders of other runs, and of
// runs to each one's own address, go as they are made.
func runReadyTx(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var drop bool
	var ready, total int
	err := tx.QueryRow(ctx, `SELECT r.mode = 'drop',
			count(*) FILTER (WHERE x.acceptance_status = 'accepted')::int,
			count(*) FILTER (WHERE x.acceptance_status = 'accepted' AND x.fulfillment_status <> 'none')::int
		FROM orders o JOIN group_runs r ON r.id = o.group_run_id JOIN orders x ON x.group_run_id = r.id
		WHERE o.id=$1 GROUP BY r.mode`, orderID).Scan(&drop, &total, &ready)
	if err == pgx.ErrNoRows || err == nil && (!drop || ready >= total) {
		return nil
	}
	if err != nil {
		return err
	}
	return errRunNotReady(ready, total)
}

// runArriveTx: the rider says they are at a run's place (SJ29). Every other
// bag of the run they carry is there too; each of those customers and this
// one is told to come with their number, and the first arrival at the place
// is said in the run's groups. o is the order the rider tapped, its task
// already marked arrived.
func (a *App) runArriveTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, riderID int64) error {
	var runID int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(group_run_id, 0) FROM orders WHERE id=$1`, o.ID).Scan(&runID); err != nil || runID == 0 {
		return err
	}
	r, err := loadRun(ctx, tx, runID, false)
	if err != nil || r.mode != "drop" {
		return err
	}
	// the other bags of the run on this rider's bike, and whether anyone got
	// there before
	rows, err := tx.Query(ctx, `SELECT t.id, t.order_id FROM delivery_tasks t JOIN orders x ON x.id = t.order_id
		WHERE x.group_run_id=$1 AND t.rider_id=$2 AND t.status='picked_up' AND t.order_id <> $3 ORDER BY x.run_no`, runID, riderID, o.ID)
	if err != nil {
		return err
	}
	type bag struct{ task, order int64 }
	var more []bag
	for rows.Next() {
		var b bag
		if err := rows.Scan(&b.task, &b.order); err != nil {
			rows.Close()
			return err
		}
		more = append(more, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var before bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_tasks t JOIN orders x ON x.id = t.order_id
		WHERE x.group_run_id=$1 AND t.order_id <> $2 AND t.arrived_at IS NOT NULL)`, runID, o.ID).Scan(&before); err != nil {
		return err
	}
	actor := Actor{Type: "rider", ID: riderID}
	told := []int64{o.ID}
	for _, b := range more {
		x, err := lockOrder(ctx, tx, b.order)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE delivery_tasks SET status='arrived', arrived_at=now() WHERE id=$1 AND status='picked_up'`, b.task)
		if err != nil {
			return err
		}
		// handed over or closed while this waited for its order: it stays as
		// it is, and nobody is told to come for it (review d70f746 B43-6)
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='arrived', version=version+1, updated_at=now() WHERE id=$1`, x.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, x.BranchID, x.ID, actor, "delivery.arrived", map[string]any{"run": runID, "with": o.ID}); err != nil {
			return err
		}
		// there after a breakdown: nobody comes for this bag either (review
		// d70f746 B43-15, B01…-5, B37-1)
		if err := a.swapLeftTx(ctx, tx, x.ID, riderID, actor); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{BranchID: x.BranchID, OrderID: x.ID, RiderIDs: []int64{riderID}}); err != nil {
			return err
		}
		told = append(told, x.ID)
	}
	place := r.placeName
	if r.shelf != "" {
		place += " " + r.shelf
	}
	for _, id := range told {
		var no int
		if err := tx.QueryRow(ctx, `SELECT coalesce(run_no, 0) FROM orders WHERE id=$1`, id).Scan(&no); err != nil {
			return err
		}
		if err := a.notifyCustomerWith(ctx, tx, id, "run_arrived", &orderNews{Args: []string{"place", place, "num", fmt.Sprintf("%02d", no)}}); err != nil {
			return err
		}
	}
	if before {
		return nil
	}
	return a.runGroupLine(ctx, tx, r, "run_arrived", r.placeName)
}

// RunTrip is what the rider carrying a bag of a run to one place reads on
// it: the place, the shelf a paid bag nobody came for is left at (empty:
// every such bag comes back), and how many minutes they wait first.
type RunTrip struct {
	Place string `json:"place"`
	Shelf string `json:"shelf,omitempty"`
	Wait  int    `json:"wait"`
}

func (a *App) runTrips(ctx context.Context, orders []*Order) error {
	var ids []int64
	for _, o := range orders {
		if o != nil && o.RunMode == "drop" {
			ids = append(ids, o.GroupRunID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT id, place_name, place_shelf, wait_minutes FROM group_runs WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	trips := map[int64]*RunTrip{}
	for rows.Next() {
		var id int64
		var t RunTrip
		if err := rows.Scan(&id, &t.Place, &t.Shelf, &t.Wait); err != nil {
			rows.Close()
			return err
		}
		trips[id] = &t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range orders {
		if o != nil && o.RunMode == "drop" {
			o.RunTrip = trips[o.GroupRunID]
		}
	}
	return nil
}

// RunLeave: nobody came for this bag of a run to one place (SJ30). Once
// the run's wait is over after the rider got there, a bag paid in full is
// left at the run's shelf, its photo taken first, and counts as delivered;
// its customer is told where it is. A bag with money to take at the door,
// or of a run that names no shelf, comes back the way a failed delivery
// does (RiderFail).
func (a *App) RunLeave(ctx context.Context, taskID, riderID int64) (*Order, error) {
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		if status == "delivered" {
			return nil
		}
		if status != "arrived" {
			return ErrInvalidState("say you are there first")
		}
		var shelf string
		var wait, no int
		var arrived time.Time
		var photo bool
		err := tx.QueryRow(ctx, `SELECT r.place_shelf, r.wait_minutes, t.arrived_at, coalesce(x.run_no, 0),
				EXISTS (SELECT 1 FROM delivery_proofs p WHERE p.task_id = t.id)
			FROM delivery_tasks t JOIN orders x ON x.id = t.order_id JOIN group_runs r ON r.id = x.group_run_id
			WHERE t.id=$1 AND r.mode='drop'`, taskID).Scan(&shelf, &wait, &arrived, &no, &photo)
		if isNoRows(err) {
			return ErrInvalidState("only a bag of a group order to one place is left there")
		}
		if err != nil {
			return err
		}
		if shelf == "" {
			return ErrD(http.StatusConflict, "RUN_NO_SHELF", "this group order names no place to leave a bag: bring it back", nil)
		}
		due, err := doorDue(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if due > 0 {
			return ErrD(http.StatusConflict, "RUN_NOT_PAID", "a bag with money to take comes back", map[string]any{"due": due})
		}
		if from := arrived.Add(time.Duration(wait) * time.Minute); time.Now().Before(from) {
			return ErrD(http.StatusConflict, "RUN_WAIT", "wait for the customer a little longer", map[string]any{"from": from, "minutes": wait})
		}
		if !photo {
			return ErrD(http.StatusConflict, "RUN_PHOTO", "take a photo of the bag where you leave it first", nil)
		}
		actor := Actor{Type: "rider", ID: riderID}
		if err := a.deliverTx(ctx, tx, o, taskID, riderID, 0, nil, nil, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "run.left", map[string]any{"shelf": shelf}); err != nil {
			return err
		}
		return a.notifyCustomerWith(ctx, tx, o.ID, "run_left", &orderNews{Args: []string{"shelf", shelf, "num", fmt.Sprintf("%02d", no)}})
	})
}

// runGroupLine writes a grey line about a run into every group it was sent
// to (SJ23, SJ29): run_closed (text: how many orders), run_failed,
// run_cancelled, run_arrived (text: the place). It is the store's, nobody's
// message: not the group's last one, unread to no one.
func (a *App) runGroupLine(ctx context.Context, tx pgx.Tx, r *runRow, kind, text string) error {
	var groups []int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT g ORDER BY g), '{}') FROM group_perks p
		CROSS JOIN LATERAL unnest(p.group_ids) g JOIN chat_groups cg ON cg.id = g AND cg.status = 'active'
		WHERE p.run_id=$1 AND p.kind='run'`, r.id).Scan(&groups); err != nil {
		return err
	}
	b, _ := json.Marshal(ownSysLine{Type: kind, Text: text})
	for _, g := range groups {
		in := GroupSendIn{Kind: "sys", Body: string(b)}
		if _, _, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: g, Author: "staff", In: &in, Status: "published", Quiet: true}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{GroupID: g, GroupBranch: r.branchID}); err != nil {
			return err
		}
	}
	return nil
}

// runEndLine is the grey line a run's end leaves in its groups.
func (a *App) runEndLine(ctx context.Context, tx pgx.Tx, r *runRow, orders int) error {
	switch r.status {
	case "closed":
		return a.runGroupLine(ctx, tx, r, "run_closed", strconv.Itoa(orders))
	case "failed":
		return a.runGroupLine(ctx, tx, r, "run_failed", r.endReason)
	case "cancelled":
		return a.runGroupLine(ctx, tx, r, "run_cancelled", "")
	}
	return nil
}
