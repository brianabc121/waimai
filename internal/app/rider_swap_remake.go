package app

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// 店里重做 (docs/RIDER_SWAP_DESIGN.md §4.9, rule JJ6): the food of an order
// the rider who broke down carries was spoiled on the way, so the store
// makes it again. The order goes back to the kitchen as it was before it
// was packed and is sent out again as any order is (a new rider sets off
// from the store, given the order's change there, PS8); the rider who broke
// down has nothing of it any more, and the change they hold for it is
// theirs to hand in (PS9). The portion they carry is wasted, on a waste
// (报损单) of the built-in reason 换骑手重做 (swap_remake), a store's
// reason: what the order holds of the stock goes out once more, at the
// average cost of now (KC4), so the book holds what the kitchen uses to
// make it again; the order's own take (卖出) stays as it was. The order's
// money does not change (JJ1): nothing more is asked of the customer.

// remakeOlds is what the rider does with the portion they carry: bring it
// back to the store, or throw it away there; wasted either way.
var remakeOlds = []string{"bring", "toss"}

var errNoRemake = Err(http.StatusConflict, "NOT_REMADE", "only goods the store makes can be made again")

// remakeTx makes an order the rider carries again at the store, in the
// desk's transaction; it answers the change of rider it wrote.
func (a *App) remakeTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, riderID int64, in *SwapArrange, p *SwapPlan, kind string,
	loc *time.Location, actor Actor) (int64, error) {
	if o.Kind != "goods" {
		return 0, errNoRemake
	}
	// off the rider: the task goes, the next rider starts a new one (as
	// UnassignRider); their trip loses it; the conversation with the
	// customer ends till the next rider has it
	if _, err := tx.Exec(ctx, `DELETE FROM delivery_tasks WHERE order_id=$1`, o.ID); err != nil {
		return 0, err
	}
	if err := tripDrop(ctx, tx, o.ID, "removed", ""); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `WITH t AS (UPDATE rider_threads SET ended_at=now() WHERE order_id=$1 AND ended_at IS NULL RETURNING order_id)
		INSERT INTO rider_messages (order_id, sender, kind, body) SELECT order_id, 'system', 'event', 'ended' FROM t`, o.ID); err != nil {
		return 0, err
	}
	// back to the kitchen: what is made there is made again, and packed
	// and checked again with a new ticket (docs/HANDOFF_CHECK_DESIGN.md)
	if _, err := tx.Exec(ctx, `UPDATE order_items SET packed=false WHERE order_id=$1`, o.ID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE order_items SET prep_status='pending', prep_started_at=NULL, prep_started_by=NULL,
			ready_at=NULL, ready_by=NULL, ready_via='' WHERE order_id=$1 AND needs_prep AND prep_status <> 'cancelled'`, o.ID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='waiting_items', fulfillment_status='none', packed_at=NULL,
			packed_by=NULL, packed_via='', handed_off_at=NULL, ticket_printed_at=NULL, manifest_version=manifest_version+1,
			version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
		return 0, err
	}
	if err := recomputePacking(ctx, tx, o.ID); err != nil {
		return 0, err
	}
	var sid int64
	if err := tx.QueryRow(ctx, `INSERT INTO rider_swaps (trouble_id, branch_id, order_id, from_rider_id, mode, status, meet_lat, meet_lng,
			meet_note, told_customer, arranged_by, ended_at, remake_old)
		VALUES ($1,$2,$3,$4,'remake','done',$5,$6,$7,$8,NULLIF($9, 0),now(),$10) RETURNING id`,
		in.TroubleID, o.BranchID, o.ID, riderID, in.MeetLat, in.MeetLng, in.MeetNote, in.Tell, actor.ID, p.Old).Scan(&sid); err != nil {
		return 0, err
	}
	wasteNo, err := remakeWaste(ctx, tx, o.BranchID, o.ID, sid, actor)
	if err != nil {
		return 0, err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.swap_arranged", map[string]any{"rider_id": riderID, "swap_id": sid,
		"mode": "remake", "old": p.Old, "waste": wasteNo, "told": in.Tell}); err != nil {
		return 0, err
	}
	if in.Tell {
		// when it should be at the door now: made, then the way there
		var at time.Time
		if err := tx.QueryRow(ctx, `SELECT now() + make_interval(mins => br.prep_minutes + COALESCE(z.eta_minutes, 30))
			FROM orders o JOIN branches br ON br.id = o.branch_id LEFT JOIN delivery_zones z ON z.id = o.zone_id WHERE o.id=$1`, o.ID).
			Scan(&at); err != nil {
			return 0, err
		}
		if err := a.notifyCustomerWith(ctx, tx, o.ID, "rider_swap_remake", &orderNews{Args: []string{"trouble", kind,
			"time", at.In(loc).Format("15:04")}}); err != nil {
			return 0, err
		}
	}
	return sid, notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
}

// remakeWaste writes the waste of the portion an order made again had
// (JJ6): each stock item the order holds (its lines' and its own, a bag)
// goes out again on a waste of 换骑手重做, at once. None when the order
// holds nothing (the store keeps no stock). It answers the waste's number.
func remakeWaste(ctx context.Context, tx pgx.Tx, branchID, orderID, swapID int64, actor Actor) (string, error) {
	type held struct {
		item int64
		unit string
		qty  int64
	}
	var hs []held
	if err := rowsEach(ctx, tx, `SELECT m.stock_item_id, s.unit, -sum(m.qty) FROM stock_moves m JOIN stock_items s ON s.id = m.stock_item_id
		WHERE m.order_id=$1 AND m.kind IN ('sale', 'sale_back') GROUP BY m.stock_item_id, s.unit HAVING sum(m.qty) < 0
		ORDER BY m.stock_item_id`, []any{orderID}, func(r pgx.Rows) error {
		var h held
		err := r.Scan(&h.item, &h.unit, &h.qty)
		hs = append(hs, h)
		return err
	}); err != nil || len(hs) == 0 {
		return "", err
	}
	goods := []FailGood{}
	if err := rowsEach(ctx, tx, `SELECT name, qty FROM order_items WHERE order_id=$1 AND line_kind='goods' AND prep_status <> 'cancelled'
		ORDER BY id`, []any{orderID}, func(r pgx.Rows) error {
		var g FailGood
		err := r.Scan(&g.Name, &g.Qty)
		goods = append(goods, g)
		return err
	}); err != nil {
		return "", err
	}
	gs, err := json.Marshal(goods)
	if err != nil {
		return "", err
	}
	mid, err := merchantOfBranch(ctx, tx, branchID)
	if err != nil {
		return "", err
	}
	if err := seedWasteReasons(ctx, tx, mid); err != nil {
		return "", err
	}
	var reason int64
	if err := tx.QueryRow(ctx, `SELECT id FROM waste_reasons WHERE merchant_id=$1 AND code='swap_remake'`, mid).Scan(&reason); err != nil {
		return "", err
	}
	n, err := nextDocSeq(ctx, tx, branchID, "waste")
	if err != nil {
		return "", err
	}
	var doc int64
	if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, total, created_by, reason_id, swap_id, goods)
		VALUES ($1, 'waste', $2, 'waiting', 0, $3, $4, $5, $6) RETURNING id`,
		branchID, n, moveUser(actor), reason, swapID, gs).Scan(&doc); err != nil {
		return "", err
	}
	for i, h := range hs {
		if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_name, unit_qty, qty, amount, sort)
			VALUES ($1,$2,$3,$4,$4,0,$5)`, doc, h.item, h.unit, h.qty, i); err != nil {
			return "", err
		}
	}
	no := docNo("waste", n)
	return no, postWaste(ctx, tx, branchID, doc, no, actor)
}
