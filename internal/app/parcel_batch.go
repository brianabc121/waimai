package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Batches and the way to the customer (docs/PARCEL_DESIGN.md §5.6, §4.8):
// boxes of paid shipments are scanned into a batch of a line; the batch
// leaves; its steps (flown, at port, cleared…) reach every shipment in it;
// at the store's end each box is scanned in, and once all of a shipment's
// boxes are there it waits at its pickup point with a code, or for a rider.

// ParcelBatch is a batch of a line.
type ParcelBatch struct {
	ID         int64      `json:"id"`
	LineID     int64      `json:"line_id"`
	LineName   string     `json:"line_name"`
	No         string     `json:"no"`
	DepartOn   string     `json:"depart_on"`
	Carrier    string     `json:"carrier"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	DepartedAt *time.Time `json:"departed_at"`
	ArrivedAt  *time.Time `json:"arrived_at"`
	// Shipments and boxes in it; Loaded boxes scanned in, Arrived boxes
	// scanned at the store's end.
	Shipments int `json:"shipments"`
	Boxes     int `json:"boxes"`
	Loaded    int `json:"loaded"`
	Arrived   int `json:"arrived"`
	// Orders are its shipments (one batch read alone).
	Orders []BatchOrder      `json:"orders,omitempty"`
	Events []ParcelEventView `json:"events,omitempty"`
}

// BatchOrder is a shipment in a batch, with its boxes.
type BatchOrder struct {
	OrderID  int64       `json:"order_id"`
	PublicNo string      `json:"public_no"`
	Mark     string      `json:"mark"`
	Name     string      `json:"name"`
	How      string      `json:"how"`
	Boxes    []ParcelBox `json:"boxes"`
}

const shipBatchCols = `bt.id, bt.line_id, l.name, bt.no, to_char(bt.depart_on, 'YYYY-MM-DD'), bt.carrier, bt.status, bt.created_at,
	bt.departed_at, bt.arrived_at,
	(SELECT count(*) FROM parcel_shipments s WHERE s.batch_id = bt.id),
	(SELECT count(*) FROM parcel_boxes x JOIN parcel_shipments s ON s.order_id = x.order_id WHERE s.batch_id = bt.id),
	(SELECT count(*) FROM parcel_boxes x JOIN parcel_shipments s ON s.order_id = x.order_id WHERE s.batch_id = bt.id AND x.loaded_at IS NOT NULL),
	(SELECT count(*) FROM parcel_boxes x JOIN parcel_shipments s ON s.order_id = x.order_id WHERE s.batch_id = bt.id AND x.arrived_at IS NOT NULL)`

func scanBatch(row interface{ Scan(...any) error }) (*ParcelBatch, error) {
	b := &ParcelBatch{}
	err := row.Scan(&b.ID, &b.LineID, &b.LineName, &b.No, &b.DepartOn, &b.Carrier, &b.Status, &b.CreatedAt, &b.DepartedAt,
		&b.ArrivedAt, &b.Shipments, &b.Boxes, &b.Loaded, &b.Arrived)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return b, err
}

// ParcelBatches lists the store's batches, the latest first.
func (a *App) ParcelBatches(ctx context.Context, branchID int64, status string) ([]*ParcelBatch, error) {
	where := `bt.branch_id=$1`
	args := []any{branchID}
	if status != "" {
		where += ` AND bt.status=$2`
		args = append(args, status)
	}
	rows, err := a.DB.Query(ctx, `SELECT `+shipBatchCols+` FROM parcel_batches bt JOIN parcel_lines l ON l.id = bt.line_id
		WHERE `+where+` ORDER BY bt.created_at DESC LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelBatch{}
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ParcelBatchOf reads one batch with its shipments, boxes and steps.
func (a *App) ParcelBatchOf(ctx context.Context, branchID, id int64) (*ParcelBatch, error) {
	return batchOf(ctx, a.DB, branchID, id)
}

func batchOf(ctx context.Context, q Querier, branchID, id int64) (*ParcelBatch, error) {
	b, err := scanBatch(q.QueryRow(ctx, `SELECT `+shipBatchCols+` FROM parcel_batches bt JOIN parcel_lines l ON l.id = bt.line_id
		WHERE bt.id=$1 AND bt.branch_id=$2`, id, branchID))
	if err != nil {
		return nil, err
	}
	b.Orders, b.Events = []BatchOrder{}, []ParcelEventView{}
	orders, err := queryOrders(ctx, q, `o.id IN (SELECT order_id FROM parcel_shipments WHERE batch_id=$1) ORDER BY o.id`, id)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		b.Orders = append(b.Orders, BatchOrder{OrderID: o.ID, PublicNo: o.PublicNo, Mark: o.Parcel.Mark, Name: o.CustomerName,
			How: o.ServiceType, Boxes: o.Parcel.Boxes})
	}
	rows, err := q.Query(ctx, `SELECT node, at, note FROM parcel_events WHERE batch_id=$1 ORDER BY at, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e ParcelEventView
		if err := rows.Scan(&e.Node, &e.At, &e.Note); err != nil {
			return nil, err
		}
		b.Events = append(b.Events, e)
	}
	return b, rows.Err()
}

// ShipBatchInput is a new batch: its line, the day it leaves, and the carrier's
// numbers (the master air waybill or bill of lading, flight or vessel; for
// the store only).
type ShipBatchInput struct {
	LineID   int64  `json:"line_id"`
	DepartOn string `json:"depart_on"`
	Carrier  string `json:"carrier"`
}

// CreateBatch starts a batch of a line.
func (a *App) CreateBatch(ctx context.Context, branchID int64, in ShipBatchInput, actor Actor) (*ParcelBatch, error) {
	in.Carrier = strings.TrimSpace(in.Carrier)
	if _, err := time.Parse("2006-01-02", in.DepartOn); err != nil {
		return nil, ErrValidation("choose the day the batch leaves")
	}
	if len([]rune(in.Carrier)) > 100 {
		return nil, ErrValidation("carrier too long")
	}
	var out *ParcelBatch
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := lineOf(ctx, tx, branchID, in.LineID); err != nil {
			if err == ErrNotFound {
				return ErrValidation("choose one of the store's lines")
			}
			return err
		}
		seq, err := counter(ctx, tx, branchID, "parcel_batch", "2000-01-01")
		if err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO parcel_batches (branch_id, line_id, no, depart_on, carrier, created_by)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, branchID, in.LineID, fmt.Sprintf("B-%d", seq), in.DepartOn, in.Carrier, by).Scan(&id); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "parcel.batch_created", map[string]any{"batch": id, "in": in}); err != nil {
			return err
		}
		out, err = batchOf(ctx, tx, branchID, id)
		return err
	})
	return out, err
}

var boxCodeRe = regexp.MustCompile(`^(P-[0-9]+)[-#/ ]([0-9]{1,3})$`)

// findBox reads the box a code names (P-1024-1), its shipment locked.
func findBox(ctx context.Context, tx pgx.Tx, branchID int64, code string) (*lockedOrder, *shipRow, int64, error) {
	m := boxCodeRe.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(code)))
	if m == nil {
		return nil, nil, 0, Err(http.StatusUnprocessableEntity, "BAD_BOX_CODE", "scan a box label (P-1024-1)")
	}
	no, _ := strconv.Atoi(m[2])
	var orderID, boxID int64
	err := tx.QueryRow(ctx, `SELECT o.id, x.id FROM orders o JOIN parcel_boxes x ON x.order_id = o.id
		WHERE o.branch_id=$1 AND o.public_no=$2 AND o.kind='parcel' AND x.no=$3`, branchID, m[1], no).Scan(&orderID, &boxID)
	if isNoRows(err) {
		return nil, nil, 0, Err(http.StatusNotFound, "BOX_UNKNOWN", "no such box at this store")
	}
	if err != nil {
		return nil, nil, 0, err
	}
	o, s, err := lockShipment(ctx, tx, orderID)
	if err != nil {
		return nil, nil, 0, err
	}
	return o, s, boxID, nil
}

// LoadBox scans a box into a batch (§5.6): only a paid (or promised) shipment
// of the batch's line, and all its boxes go in the same batch.
func (a *App) LoadBox(ctx context.Context, branchID, batchID int64, code string, actor Actor) (*ParcelBatch, error) {
	var out *ParcelBatch
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var line int64
		var status string
		if err := tx.QueryRow(ctx, `SELECT line_id, status FROM parcel_batches WHERE id=$1 AND branch_id=$2 FOR UPDATE`, batchID, branchID).Scan(&line, &status); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if status != "loading" {
			return ErrInvalidState("the batch left already")
		}
		o, s, boxID, err := findBox(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		switch {
		case o.Acceptance != "accepted":
			return ErrInvalidState("the shipment is cancelled")
		case s.Status != "ready":
			return Err(http.StatusConflict, "NOT_PAID", "the shipment is not paid yet")
		case s.LineID != line:
			return Err(http.StatusConflict, "OTHER_LINE", "the shipment goes on another line")
		case s.BatchID != nil && *s.BatchID != batchID:
			return Err(http.StatusConflict, "OTHER_BATCH", "the shipment is in another batch")
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_boxes SET loaded_at=COALESCE(loaded_at, now()) WHERE id=$1`, boxID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET batch_id=$2 WHERE order_id=$1`, s.OrderID, batchID); err != nil {
			return err
		}
		if err := bump(ctx, tx, s.OrderID); err != nil {
			return err
		}
		out, err = batchOf(ctx, tx, branchID, batchID)
		return err
	})
	return out, err
}

// UnloadShipment takes a shipment's boxes out of a batch that has not left.
func (a *App) UnloadShipment(ctx context.Context, branchID, batchID, orderID int64, actor Actor) (*ParcelBatch, error) {
	var out *ParcelBatch
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM parcel_batches WHERE id=$1 AND branch_id=$2 FOR UPDATE`, batchID, branchID).Scan(&status); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if status != "loading" {
			return ErrInvalidState("the batch left already")
		}
		if _, _, err := lockShipment(ctx, tx, orderID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE parcel_shipments SET batch_id=NULL WHERE order_id=$1 AND batch_id=$2`, orderID, batchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_boxes SET loaded_at=NULL WHERE order_id=$1`, orderID); err != nil {
			return err
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		out, err = batchOf(ctx, tx, branchID, batchID)
		return err
	})
	return out, err
}

// DepartBatch sends a batch off: every shipment in it must have all its
// boxes in; they all leave, and their customers are told.
func (a *App) DepartBatch(ctx context.Context, branchID, batchID int64, actor Actor) (*ParcelBatch, error) {
	var out *ParcelBatch
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM parcel_batches WHERE id=$1 AND branch_id=$2 FOR UPDATE`, batchID, branchID).Scan(&status); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if status != "loading" {
			return ErrInvalidState("the batch left already")
		}
		var missing []string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(DISTINCT o.public_no), '{}') FROM parcel_boxes x
			JOIN parcel_shipments s ON s.order_id = x.order_id JOIN orders o ON o.id = s.order_id
			WHERE s.batch_id=$1 AND x.loaded_at IS NULL`, batchID).Scan(&missing); err != nil {
			return err
		}
		if len(missing) > 0 {
			return ErrD(http.StatusConflict, "BOXES_MISSING", "scan every box of these shipments in, or take them out",
				map[string]any{"orders": missing})
		}
		ids := []int64{}
		rows, err := tx.Query(ctx, `SELECT order_id FROM parcel_shipments WHERE batch_id=$1 ORDER BY order_id`, batchID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) == 0 {
			return ErrInvalidState("the batch is empty")
		}
		for _, id := range ids {
			if _, _, err := lockShipment(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_batches SET status='departed', departed_at=now() WHERE id=$1`, batchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET status='departed', departed_at=now() WHERE batch_id=$1`, batchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE parcels SET status='shipped', updated_at=now() WHERE shipment_id = ANY($1)`, ids); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, branchID, "batch", batchID, "departed", "", actor); err != nil {
			return err
		}
		for _, id := range ids {
			if err := bump(ctx, tx, id); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, id, "parcel_departed"); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "parcel.batch_departed", map[string]any{"batch": batchID, "orders": ids}); err != nil {
			return err
		}
		out, err = batchOf(ctx, tx, branchID, batchID)
		if err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	return out, err
}

// The steps a batch goes through on its way (§4.8).
var batchNodes = []string{"flight", "sailed", "port", "customs", "cleared", "dest", "note"}

// StepInput is a step of a batch or a shipment: its node, when (nil: now)
// and a sentence.
type StepInput struct {
	Node string     `json:"node"`
	At   *time.Time `json:"at"`
	Note string     `json:"note"`
}

// BatchStep writes a step of a batch on its way: every shipment in it shows
// it, and each customer is told once.
func (a *App) BatchStep(ctx context.Context, branchID, batchID int64, in StepInput, actor Actor) (*ParcelBatch, error) {
	in.Note = strings.TrimSpace(in.Note)
	if !slices.Contains(batchNodes, in.Node) || len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("choose a step")
	}
	at := time.Now()
	if in.At != nil {
		if in.At.After(at.Add(time.Hour)) || in.At.Before(at.AddDate(0, -6, 0)) {
			return nil, ErrValidation("invalid time")
		}
		at = *in.At
	}
	var out *ParcelBatch
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM parcel_batches WHERE id=$1 AND branch_id=$2 FOR UPDATE`, batchID, branchID).Scan(&status); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if status == "loading" {
			return ErrInvalidState("send the batch off first")
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO parcel_events (branch_id, batch_id, node, at, note, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			branchID, batchID, in.Node, at, in.Note, by); err != nil {
			return err
		}
		if in.Node != "note" {
			// one word to each customer with shipments in the batch
			rows, err := tx.Query(ctx, `SELECT DISTINCT ON (o.customer_phone) o.id FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
				WHERE s.batch_id=$1 AND o.acceptance_status='accepted' ORDER BY o.customer_phone, o.id`, batchID)
			if err != nil {
				return err
			}
			var ids []int64
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			rows.Close()
			for _, id := range ids {
				if err := a.notifyCustomer(ctx, tx, id, "parcel_"+in.Node); err != nil {
					return err
				}
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "parcel.batch_step", map[string]any{"batch": batchID, "node": in.Node, "note": in.Note}); err != nil {
			return err
		}
		var err error
		out, err = batchOf(ctx, tx, branchID, batchID)
		return err
	})
	return out, err
}

// ShipmentStep writes a step of one shipment (a note, a delay).
func (a *App) ShipmentStep(ctx context.Context, branchID, orderID int64, in StepInput, actor Actor) (*Order, error) {
	in.Note = strings.TrimSpace(in.Note)
	if (in.Node != "note" && in.Node != "customs" && in.Node != "dest") || in.Note == "" || len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("write the step")
	}
	// at the time given, as a batch's step is (review 5b80f72 B15a-14)
	at := time.Now()
	if in.At != nil {
		if in.At.After(at.Add(time.Hour)) || in.At.Before(at.AddDate(0, -6, 0)) {
			return nil, ErrValidation("invalid time")
		}
		at = *in.At
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		_, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		if s.Kind == shipReturn && in.Node != "note" {
			return errReturnOnly
		}
		var by *int64
		if actor.Type == "staff" && actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO parcel_events (branch_id, order_id, node, at, note, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			branchID, orderID, in.Node, at, in.Note, by); err != nil {
			return err
		}
		return bump(ctx, tx, orderID)
	})
}

// ArriveInput is a box scanned at the store's end, and the shelf it goes on.
type ArriveInput struct {
	Code  string `json:"code"`
	Shelf string `json:"shelf"`
}

// ArriveBox scans a box in at the store's end (§5.6 到货). When all of a
// shipment's boxes are in, it waits at its pickup point with a code, or for
// a rider; the customer is told.
func (a *App) ArriveBox(ctx context.Context, branchID int64, in ArriveInput, actor Actor) (*Order, error) {
	in.Shelf = strings.TrimSpace(in.Shelf)
	if len([]rune(in.Shelf)) > 20 {
		return nil, ErrValidation("shelf too long")
	}
	var orderID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, s, boxID, err := findBox(ctx, tx, branchID, in.Code)
		if err != nil {
			return err
		}
		orderID = o.ID
		if o.Acceptance != "accepted" || (s.Status != "departed" && s.Status != "arrived") {
			return ErrInvalidState("the shipment has not left yet")
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_boxes SET arrived_at=COALESCE(arrived_at, now()),
			shelf=COALESCE(NULLIF($2, ''), shelf) WHERE id=$1`, boxID, in.Shelf); err != nil {
			return err
		}
		var left int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM parcel_boxes WHERE order_id=$1 AND arrived_at IS NULL`, o.ID).Scan(&left); err != nil {
			return err
		}
		if left == 0 && s.Status == "departed" {
			if err := shipArrived(ctx, tx, o, s, actor); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, o.ID, map[bool]string{true: "parcel_at_point", false: "parcel_arrived"}[o.ServiceType == "pickup"]); err != nil {
				return err
			}
		}
		if s.BatchID != nil {
			if _, err := tx.Exec(ctx, `UPDATE parcel_batches bt SET status='arrived', arrived_at=now() WHERE bt.id=$1 AND bt.status='departed'
				AND NOT EXISTS (SELECT 1 FROM parcel_boxes x JOIN parcel_shipments s ON s.order_id = x.order_id
					JOIN orders o ON o.id = s.order_id
					WHERE s.batch_id = bt.id AND x.arrived_at IS NULL AND o.acceptance_status = 'accepted')`, *s.BatchID); err != nil {
				return err
			}
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// shipArrived makes a shipment whose boxes are all in wait for its customer.
func shipArrived(ctx context.Context, tx pgx.Tx, o *lockedOrder, s *shipRow, actor Actor) error {
	code := ""
	fulfil := "awaiting_handoff"
	node := "dest"
	if o.ServiceType == "pickup" {
		fulfil, node = "awaiting_pickup", "at_point"
		// a code no other shipment waiting at the store has: the counter
		// finds one shipment by it (review 5b80f72 B15a-11)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, fmt.Sprintf("parcel-code:%d", s.BranchID)); err != nil {
			return err
		}
		for try := 0; ; try++ {
			n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
			if err != nil {
				return err
			}
			code = fmt.Sprintf("%06d", n.Int64())
			var used bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM parcel_shipments ps JOIN orders x ON x.id = ps.order_id
				WHERE ps.branch_id=$1 AND ps.pickup_code=$2 AND ps.order_id <> $3 AND x.fulfillment_status='awaiting_pickup')`,
				s.BranchID, code, s.OrderID).Scan(&used); err != nil {
				return err
			}
			if !used || try >= 20 {
				break
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET status='arrived', arrived_at=now(), pickup_code=$2 WHERE order_id=$1`,
		s.OrderID, code); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='packed', packed_at=COALESCE(packed_at, now()), fulfillment_status=$2,
		version=version+1, updated_at=now() WHERE id=$1`, s.OrderID, fulfil); err != nil {
		return err
	}
	return parcelEvent(ctx, tx, s.BranchID, "order", s.OrderID, node, "", actor)
}

// PickupFind is a shipment at a pickup point as its code finds it.
type PickupFind struct {
	Order *Order `json:"order"`
}

// FindPickup finds the shipment waiting under a pickup code.
func (a *App) FindPickup(ctx context.Context, branchID int64, code string) (*Order, error) {
	return a.FindPickupAs(ctx, branchID, ParcelScope{}, code)
}

// FindPickupAs finds it at the person's own point only (and without the
// customer for a partner).
func (a *App) FindPickupAs(ctx context.Context, branchID int64, sc ParcelScope, code string) (*Order, error) {
	code = strings.TrimSpace(code)
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return nil, Err(http.StatusUnprocessableEntity, "BAD_CODE", "a pickup code is 6 digits")
	}
	var id int64
	args := []any{branchID, code}
	err := a.DB.QueryRow(ctx, `SELECT o.id FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
		WHERE s.branch_id=$1 AND s.pickup_code=$2 AND o.fulfillment_status='awaiting_pickup' AND o.acceptance_status='accepted'`+
		sc.shipmentsWhere(&args)+` ORDER BY o.id DESC LIMIT 1`, args...).Scan(&id)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "CODE_UNKNOWN", "no shipment is waiting under this code")
	}
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, id)
}

// HandOverInput is a shipment handed over at a pickup point: its code, and
// how what is still owed was paid (cash, card or online), with the
// discount at the counter (round-off) if any.
type HandOverInput struct {
	Code      string  `json:"code"`
	PayType   string  `json:"pay_type"`
	ChannelID int64   `json:"pay_channel_id"`
	Adjust    *Adjust `json:"adjust"`
	// ExpectedTotal is what the counter saw it come to.
	ExpectedTotal *int64 `json:"expected_total"`
}

// HandOver hands a shipment over at its pickup point (§4.8): the code must
// match; what is owed is taken now (现有柜台收款).
func (a *App) HandOver(ctx context.Context, branchID, orderID int64, in HandOverInput, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		if o.ServiceType != "pickup" || o.Fulfillment != "awaiting_pickup" {
			return ErrInvalidState("the shipment is not waiting at a pickup point")
		}
		var code string
		if err := tx.QueryRow(ctx, `SELECT pickup_code FROM parcel_shipments WHERE order_id=$1`, orderID).Scan(&code); err != nil {
			return err
		}
		if strings.TrimSpace(in.Code) != code {
			return Err(http.StatusUnprocessableEntity, "CODE_MISMATCH", "the pickup code does not match")
		}
		if o.Payment != "paid" {
			b, err := readBranch(ctx, tx, branchID)
			if err != nil {
				return err
			}
			total := o.Total
			if !in.Adjust.empty() {
				if err := in.Adjust.validate(); err != nil {
					return err
				}
				m, err := loadMoney(ctx, tx, orderID)
				if err != nil {
					return err
				}
				adjusted, err := m.withAdjust(*in.Adjust)
				if err != nil {
					return err
				}
				if err := moneyEvent(ctx, tx, "close", 0, actor); err != nil {
					return err
				}
				if err := saveMoney(ctx, tx, b, orderID, adjusted, false); err != nil {
					return err
				}
				if err := writeAdjusted(ctx, tx, orderID, adjusted.Totals, in.Adjust.Reason, actor); err != nil {
					return err
				}
				if err := audit(ctx, tx, branchID, orderID, actor, "order.adjusted", map[string]any{"adjust": in.Adjust,
					"total_after": adjusted.Totals.Total, "round_off": adjusted.Totals.RoundOff}); err != nil {
					return err
				}
				total = adjusted.Totals.Total
			}
			if in.ExpectedTotal != nil && *in.ExpectedTotal != total {
				return ErrVersion
			}
			if in.PayType == "" {
				in.PayType = "cash"
			}
			ch, name, err := resolvePay(ctx, tx, branchID, PayInput{Type: in.PayType, ChannelID: in.ChannelID})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET pay_type=$2, pay_method=$3, pay_channel_id=$4 WHERE id=$1`,
				orderID, in.PayType, name, ch); err != nil {
				return err
			}
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "done", "", actor); err != nil {
			return err
		}
		return a.handoff(ctx, tx, o, actor)
	})
}

// LastMileInput is a shipment sent on by a courier of the store's country:
// its tracking number and where to follow it.
type LastMileInput struct {
	No  string `json:"no"`
	URL string `json:"url"`
}

// SendByCourier sends a shipment waiting for delivery on by a courier
// (instead of the store's riders): its tracking goes on the order.
func (a *App) SendByCourier(ctx context.Context, branchID, orderID int64, in LastMileInput, actor Actor) (*Order, error) {
	in.No, in.URL = strings.TrimSpace(in.No), strings.TrimSpace(in.URL)
	if in.No == "" || len(in.No) > 60 || len(in.URL) > 300 || (in.URL != "" && !strings.HasPrefix(in.URL, "https://")) {
		return nil, ErrValidation("enter the courier's tracking number (and an https link)")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		if o.ServiceType != "delivery" || o.Fulfillment != "awaiting_handoff" {
			return ErrInvalidState("only a shipment waiting to be delivered")
		}
		if o.Payment != "paid" {
			return Err(http.StatusConflict, "NOT_PAID", "a courier does not collect: have it paid first")
		}
		// an outside courier is booked for the boxes: it would come for a
		// shipment gone (review 1184f67 B34…-5)
		if err := courierBookedTx(ctx, tx, orderID); err != nil {
			return err
		}
		// a rider given it lets it go (and is told); one who took the boxes
		// already brings them (review 5b80f72 B15a-10)
		var riders []int64
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_tasks WHERE order_id=$1 AND status IN ('picked_up', 'arrived'))`,
			orderID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return Err(http.StatusConflict, "RIDER_HAS_IT", "a rider has taken the boxes")
		}
		var riderID int64
		err = tx.QueryRow(ctx, `UPDATE delivery_tasks SET status='cancelled' WHERE order_id=$1 AND status='assigned' RETURNING rider_id`,
			orderID).Scan(&riderID)
		if err == nil {
			riders = append(riders, riderID)
			if err := tripDrop(ctx, tx, orderID, "removed", ""); err != nil {
				return err
			}
			if err := a.pushRider(ctx, tx, riderID, orderID, "cancelled"); err != nil {
				return err
			}
		} else if !isNoRows(err) {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET last_mile=$2, last_mile_url=$3,
			track_at=NULL, track_checked_at=NULL, track_status='', track_events='[]' WHERE order_id=$1`, orderID, in.No, in.URL); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='out_for_delivery', handed_off_at=now(),
			version=version+1, updated_at=now() WHERE id=$1`, orderID); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "delivering", in.No, actor); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, "out_for_delivery"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID, RiderIDs: riders})
	})
}

// CourierDelivered closes a shipment a courier delivered.
func (a *App) CourierDelivered(ctx context.Context, branchID, orderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		var lastMile string
		if err := tx.QueryRow(ctx, `SELECT last_mile FROM parcel_shipments WHERE order_id=$1`, orderID).Scan(&lastMile); err != nil {
			return err
		}
		if o.Fulfillment != "out_for_delivery" || lastMile == "" {
			return ErrInvalidState("only a shipment sent on by a courier")
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='delivered', completed_at=now(), version=version+1,
			updated_at=now() WHERE id=$1`, orderID); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "done", "", actor); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, "delivered"); err != nil {
			return err
		}
		// completed: the platform's coupon goes into the merchant's balance
		// (W70) and the platform's fee is booked (FW6), last
		if err := booksOnCompletion(ctx, tx, orderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// ---- the desk's lists ----

// ParcelOrders lists the store's shipments for the back office (§5.5) by
// view: requested (to pack), quoted (to pay), ready (to leave), transit,
// arrived (waiting for the customer or a rider), returns (parcels going
// back to their sellers, not sent yet), done, cancelled; q searches the
// number, mark or phone.
func (a *App) ParcelOrders(ctx context.Context, branchID int64, view, q string) ([]*Order, error) {
	return a.ParcelOrdersAs(ctx, branchID, ParcelScope{}, view, q)
}

// ParcelOrdersAs lists them for someone kept to a warehouse or a point,
// or from a partner (no customers' names, no search by phone).
func (a *App) ParcelOrdersAs(ctx context.Context, branchID int64, sc ParcelScope, view, q string) ([]*Order, error) {
	where := `o.branch_id=$1 AND o.kind='parcel'`
	args := []any{branchID}
	order := ` ORDER BY o.created_at DESC`
	switch view {
	case "requested", "quoted", "ready":
		args = append(args, view)
		where += ` AND o.acceptance_status='accepted' AND o.id IN (SELECT order_id FROM parcel_shipments WHERE status=$2 AND kind='ship')`
		order = ` ORDER BY o.created_at`
	case "returns":
		where += ` AND o.acceptance_status='accepted' AND o.id IN (SELECT order_id FROM parcel_shipments
			WHERE kind='return' AND status IN ('quoted', 'ready'))`
		order = ` ORDER BY o.created_at`
	case "transit":
		where += ` AND o.acceptance_status='accepted' AND o.id IN (SELECT order_id FROM parcel_shipments WHERE status='departed')`
	case "arrived":
		where += ` AND o.acceptance_status='accepted' AND o.fulfillment_status IN ('awaiting_pickup', 'awaiting_handoff', 'out_for_delivery', 'arrived')`
	case "done":
		where += ` AND o.fulfillment_status IN ('picked_up', 'delivered')`
	case "cancelled":
		where += ` AND o.acceptance_status='cancelled'`
	case "", "all":
	default:
		return nil, ErrValidation("invalid view")
	}
	if q = strings.TrimSpace(q); q != "" {
		if len(q) > 40 {
			return nil, ErrValidation("search too long")
		}
		args = append(args, strings.ToUpper(q))
		n := strconv.Itoa(len(args))
		// the number only with the words that use it (DeskParcels; review
		// 21f1e0c B12b…B16-2)
		phone := ""
		if !sc.Partner {
			args = append(args, phoneLook(q))
			phone = ` OR ` + phoneHas("o.customer_phone", "$"+strconv.Itoa(len(args)))
		}
		where += ` AND (upper(o.public_no) LIKE '%' || $` + n + ` || '%'` + phone + `
			OR EXISTS (SELECT 1 FROM store_members m JOIN brands br ON br.id = m.brand_id JOIN branches bb ON bb.id = m.branch_id
				WHERE m.id = o.member_id AND (CASE WHEN br.is_main THEN bb.store_code ELSE br.code END || lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0')) LIKE '%' || $` + n + ` || '%'))`
	}
	where += sc.shipmentsWhere(&args)
	out, err := queryOrders(ctx, a.DB, where+order+` LIMIT 200`, args...)
	sc.MaskOrders(out)
	return out, err
}

// ParcelOrderOf reads one shipment of the store.
func (a *App) ParcelOrderOf(ctx context.Context, branchID, orderID int64) (*Order, error) {
	orders, err := queryOrders(ctx, a.DB, `o.id=$1 AND o.branch_id=$2 AND o.kind='parcel'`, orderID, branchID)
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, ErrNotFound
	}
	return orders[0], nil
}
