package app

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The dispatch desk, second batch, second half (docs/DISPATCH_DESIGN.md §13,
// §20; rules PS5–PS7 in docs/PRICING_CHECK.md §2.2l): an order handed to an
// outside courier when the store's riders are not enough, the orders on the
// same way, and how busy the store is.

// CourierJob is an order sent with a courier app (Q13): booked in that app
// by the staff and written down here (§23): Service is the platform's name
// as typed (any, no list: the platforms differ by country), Rider who came
// for the bag (name, phone, plate, as typed), TrackURL the courier's link.
// Fee is what the courier charged the store, 0 when not typed, for reference
// only: no part of the order, the takings, the bills or the drawer (PS5).
type CourierJob struct {
	ID        int64      `json:"id"`
	OrderID   int64      `json:"order_id"`
	Service   string     `json:"service"`
	Rider     string     `json:"rider"`
	TrackURL  string     `json:"track_url"`
	Fee       int64      `json:"fee"`
	Currency  string     `json:"currency"`
	Status    string     `json:"status"`
	Note      string     `json:"note"`
	CreatedAt time.Time  `json:"created_at"`
	EndedAt   *time.Time `json:"ended_at"`
}

// CourierInput is what the staff typed when they booked the courier: the
// platform's name (required), who came for it and the tracking link (may be
// left out), the fee (may be left out: 0).
type CourierInput struct {
	Service  string `json:"service"`
	Rider    string `json:"rider"`
	TrackURL string `json:"track_url"`
	Fee      *int64 `json:"fee"`
	// CheckDigits: the last 3 digits of the order number on the bag's
	// ticket, typed as it is handed to the courier
	// (docs/HANDOFF_CHECK_DESIGN.md §6.1).
	CheckDigits string `json:"check_digits"`
}

const courierFeeMax = 10_000_000

func (in *CourierInput) check() error {
	in.Service, in.Rider, in.TrackURL = strings.TrimSpace(in.Service), strings.TrimSpace(in.Rider), strings.TrimSpace(in.TrackURL)
	switch {
	case in.Service == "" || utf8.RuneCountInString(in.Service) > 40:
		return ErrValidation("type the courier platform's name: 1 to 40 characters")
	case utf8.RuneCountInString(in.Rider) > 100:
		return ErrValidation("who came for it is at most 100 characters")
	case len(in.TrackURL) > 500:
		return ErrValidation("the tracking link is at most 500 characters")
	case in.TrackURL != "" && !strings.HasPrefix(in.TrackURL, "https://") && !strings.HasPrefix(in.TrackURL, "http://"):
		return ErrValidation("the tracking link starts with https://")
	case in.Fee != nil && (*in.Fee < 0 || *in.Fee > courierFeeMax):
		return ErrValidation("the courier's fee is 0 or more")
	}
	if in.Fee == nil {
		// not typed: nothing to put in the reconciliation's reference line
		zero := int64(0)
		in.Fee = &zero
	}
	return nil
}

const courierCols = `id, order_id, service, rider, track_url, fee, currency, status, note, created_at, ended_at`

func scanCourier(row pgx.Row) (*CourierJob, error) {
	var j CourierJob
	err := row.Scan(&j.ID, &j.OrderID, &j.Service, &j.Rider, &j.TrackURL, &j.Fee, &j.Currency, &j.Status, &j.Note,
		&j.CreatedAt, &j.EndedAt)
	return &j, err
}

// activeCourier is the order's courier on the way, nil when none.
func activeCourier(ctx context.Context, q Querier, orderID int64) (*CourierJob, error) {
	j, err := scanCourier(q.QueryRow(ctx, `SELECT `+courierCols+` FROM courier_jobs WHERE order_id=$1 AND status='active'`, orderID))
	if isNoRows(err) {
		return nil, nil
	}
	return j, err
}

// errNotPaid: a courier takes no money for the store (PS5); an order with
// money to collect at the door goes with one of the store's riders.
var errNotPaid = Err(http.StatusConflict, "NOT_PAID", "a courier collects nothing for the store: an order with money to collect at the door goes with a rider of the store")

// HandToCourier sends a packed order with an outside courier (PS5): only an
// order with nothing to collect at the door, none of the store's riders on
// it. It is on the road at once, in the courier's group.
func (a *App) HandToCourier(ctx context.Context, orderID int64, in CourierInput, actor Actor) (*Order, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	if err := a.staffCheck(ctx, []checkPick{{OrderID: orderID, Typed: in.CheckDigits}}, 0, true, actor); err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		// the same tap again: what it did the first time
		if j, err := activeCourier(ctx, tx, o.ID); err != nil {
			return err
		} else if j != nil {
			if j.Service == in.Service && j.Rider == in.Rider {
				return nil
			}
			return Err(http.StatusConflict, "COURIER_ALREADY", "a courier has this order already")
		}
		var orderType, pickup, currency string
		if err := tx.QueryRow(ctx, `SELECT order_type, COALESCE(platform_pickup, ''), currency FROM orders WHERE id=$1`, o.ID).
			Scan(&orderType, &pickup, &currency); err != nil {
			return err
		}
		if o.Acceptance != "accepted" || o.ServiceType != "delivery" || orderType == TypePlatform {
			return ErrInvalidState("only the store's own deliveries go with a courier")
		}
		if o.Fulfillment != "awaiting_handoff" {
			return Err(http.StatusConflict, "ITEMS_NOT_READY", "only a packed order waiting for a rider goes with a courier")
		}
		var rider bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_tasks WHERE order_id=$1
			AND status IN ('assigned','picked_up','arrived'))`, o.ID).Scan(&rider); err != nil {
			return err
		}
		if rider {
			return Err(http.StatusConflict, "HAS_RIDER", "a rider of the store has this order: take it back from them first")
		}
		due, err := doorDue(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if due != 0 {
			return errNotPaid
		}
		if err := a.endPendingAddons(ctx, tx, o.ID, "expired"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO courier_jobs (branch_id, order_id, service, rider, track_url, fee, currency, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, o.BranchID, o.ID, in.Service, in.Rider, in.TrackURL, *in.Fee, currency, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='out_for_delivery', handed_off_at=now(),
			version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.handed", map[string]any{
			"service": in.Service, "rider": in.Rider, "fee": *in.Fee}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, o.ID, "out_for_delivery"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// CourierDone records the order delivered by its courier (PS6): what a
// rider's delivery does (deliverTx), with no cash and no drop-off spot. Has
// it come to something to collect meanwhile (a new address typed with a
// fee, GZ9), the courier does not collect it: NOT_PAID, and the order is
// brought back (cancel) for a rider of the store.
func (a *App) CourierDone(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" {
			// a closed order is no courier's to deliver (review 4985cb9 C-5)
			return ErrInvalidState("the order is closed")
		}
		j, err := activeCourier(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if j == nil {
			if o.Fulfillment == "delivered" {
				return nil
			}
			return Err(http.StatusConflict, "NO_COURIER", "no courier has this order")
		}
		if o.Fulfillment != "out_for_delivery" && o.Fulfillment != "arrived" {
			return ErrInvalidState("the order is not on the road")
		}
		due, err := doorDue(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if due != 0 {
			return errNotPaid
		}
		if err := a.deliverTx(ctx, tx, o, 0, 0, 0, nil, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='done', ended_at=now(), ended_by=$2 WHERE id=$1`,
			j.ID, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, o.BranchID, o.ID, actor, "courier.done", map[string]any{"service": j.Service, "rider": j.Rider})
	})
}

// CourierCancel: the courier did not take it, or brought it back (PS6). The
// order waits at the counter again with no rider; the courier's fee is what
// was typed now (0 when they charge nothing), or stays as it was.
func (a *App) CourierCancel(ctx context.Context, orderID int64, fee *int64, note string, actor Actor) (*Order, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if fee != nil && (*fee < 0 || *fee > courierFeeMax) {
		return nil, ErrValidation("the courier's fee is 0 or more")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" {
			// a closed order never waits at the counter again (C-5)
			return ErrInvalidState("the order is closed")
		}
		j, err := activeCourier(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if j == nil {
			if o.Fulfillment == "awaiting_handoff" {
				return nil
			}
			return Err(http.StatusConflict, "NO_COURIER", "no courier has this order")
		}
		if o.Fulfillment != "out_for_delivery" && o.Fulfillment != "arrived" {
			return ErrInvalidState("the order is not on the road")
		}
		newFee := j.Fee
		if fee != nil {
			newFee = *fee
		}
		if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='cancelled', fee=$2, note=$3, ended_at=now(), ended_by=$4
			WHERE id=$1`, j.ID, newFee, note, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='awaiting_handoff', handed_off_at=NULL,
			version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.cancelled", map[string]any{
			"service": j.Service, "rider": j.Rider, "fee": newFee, "fee_was": j.Fee, "note": note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// couriersOn are the couriers on the way with a store's orders, by order.
func couriersOn(ctx context.Context, q Querier, branchID int64) (map[int64]*CourierJob, error) {
	rows, err := q.Query(ctx, `SELECT `+courierCols+` FROM courier_jobs WHERE branch_id=$1 AND status='active' ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*CourierJob{}
	for rows.Next() {
		j, err := scanCourier(rows)
		if err != nil {
			return nil, err
		}
		out[j.OrderID] = j
	}
	return out, rows.Err()
}

// courierNames are the courier platforms a store typed before, the last
// used first, at most 6 (§23).
func courierNames(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT service FROM courier_jobs WHERE branch_id=$1
		GROUP BY service ORDER BY max(id) DESC LIMIT 6`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---- the orders on the same way (Q7) ----

// nearMetres: two orders waiting for a rider are on the same way when they
// go to the same delivery area or their pins are this close.
const nearMetres = 1500

// NearOrder is another order waiting for a rider on the same way: the same
// area (Zone), or Metres apart as the crow flies (0 when either has no pin).
type NearOrder struct {
	With   int64  `json:"with"`
	No     string `json:"no"`
	Zone   bool   `json:"zone"`
	Metres int    `json:"m"`
}

// nearOrders marks, for each packed order nobody was given yet, the nearest
// other such order on the same way (Q7). The desk adds it to a trip itself:
// nothing is picked for it.
func nearOrders(ctx context.Context, q Querier, branchID int64) (map[int64]NearOrder, error) {
	rows, err := q.Query(ctx, `SELECT o.id, o.public_no, COALESCE(o.zone_id, 0), o.dest_lat, o.dest_lng FROM orders o
		WHERE o.branch_id=$1 AND o.acceptance_status = 'accepted' AND o.service_type = 'delivery'
			AND o.fulfillment_status = 'awaiting_handoff' AND o.order_type <> 'platform'
			AND NOT EXISTS (SELECT 1 FROM delivery_tasks k WHERE k.order_id = o.id AND k.status IN ('assigned','picked_up','arrived'))
		ORDER BY o.id`, branchID)
	if err != nil {
		return nil, err
	}
	type spot struct {
		id   int64
		no   string
		zone int64
		at   *LatLng
	}
	var list []spot
	for rows.Next() {
		var s spot
		var lat, lng *float64
		if err := rows.Scan(&s.id, &s.no, &s.zone, &lat, &lng); err != nil {
			rows.Close()
			return nil, err
		}
		if lat != nil && lng != nil {
			s.at = &LatLng{*lat, *lng}
		}
		list = append(list, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[int64]NearOrder{}
	for _, s := range list {
		best, bestD := NearOrder{}, -1.0
		for _, o := range list {
			if o.id == s.id {
				continue
			}
			d := -1.0
			if s.at != nil && o.at != nil {
				d = metresBetween(*s.at, *o.at)
			}
			same := s.zone != 0 && s.zone == o.zone
			if !same && (d < 0 || d > nearMetres) {
				continue
			}
			// the closest one; an order with no pin only by its area, after those with one
			rank := d
			if rank < 0 {
				rank = 1e12
			}
			if bestD >= 0 && rank >= bestD {
				continue
			}
			bestD = rank
			best = NearOrder{With: o.id, No: o.no, Zone: same}
			if d >= 0 {
				best.Metres = int(d + 0.5)
			}
		}
		if bestD >= 0 {
			out[s.id] = best
		}
	}
	return out, nil
}

// ---- how busy the store is (Q14, PS7) ----

// BusyLevels: quiet, normal, busy, very busy.
var BusyLevels = []string{"quiet", "normal", "busy", "very_busy"}

// DispatchBusy is how busy the store says it is now and the minutes each
// level adds to the time a delivery is promised and customers are told.
type DispatchBusy struct {
	Level   int        `json:"level"`
	Minutes []int      `json:"minutes"`
	Since   *time.Time `json:"since"`
}

func readBusy(ctx context.Context, q Querier, branchID int64) (DispatchBusy, error) {
	var b DispatchBusy
	var mins []int32
	err := q.QueryRow(ctx, `SELECT br.busy_level, br.busy_minutes,
			(SELECT l.at FROM branch_busy_log l WHERE l.branch_id = br.id ORDER BY l.at DESC, l.id DESC LIMIT 1)
		FROM branches br WHERE br.id=$1`, branchID).Scan(&b.Level, &mins, &b.Since)
	if isNoRows(err) {
		return b, ErrNotFound
	}
	for _, m := range mins {
		b.Minutes = append(b.Minutes, int(m))
	}
	return b, err
}

// logBusy writes down the minutes from now on, for the orders accepted from now.
func logBusy(ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	_, err := tx.Exec(ctx, `INSERT INTO branch_busy_log (branch_id, level, minutes, by_user)
		SELECT id, busy_level, busy_minutes[busy_level + 1], $2 FROM branches WHERE id=$1`, branchID, actor.ID)
	return err
}

// SetBusy says how busy the store is now (Q14): the desk's colours and the
// time customers are told change from now on; no money does (PS7).
func (a *App) SetBusy(ctx context.Context, branchID int64, level int, actor Actor) (*DispatchBusy, error) {
	if level < 0 || level >= len(BusyLevels) {
		return nil, ErrValidation("level is 0 (quiet) to 3 (very busy)")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var was int
		if err := tx.QueryRow(ctx, `SELECT busy_level FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&was); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if was == level {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET busy_level=$2 WHERE id=$1`, branchID, level); err != nil {
			return err
		}
		if err := logBusy(ctx, tx, branchID, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "dispatch.busy", map[string]any{"level": BusyLevels[level], "was": BusyLevels[was]}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	if err != nil {
		return nil, err
	}
	b, err := readBusy(ctx, a.DB, branchID)
	return &b, err
}

// SetBusyMinutes sets what each level adds (the owner's, Q14): −60 to 120
// minutes, each level no fewer than the one before.
func (a *App) SetBusyMinutes(ctx context.Context, branchID int64, minutes []int, actor Actor) error {
	if err := checkBusyMinutes(minutes); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return setBusyMinutesTx(ctx, tx, branchID, minutes, actor) })
}

func checkBusyMinutes(minutes []int) error {
	if len(minutes) != len(BusyLevels) {
		return ErrValidation("four levels: quiet, normal, busy, very busy")
	}
	for i, m := range minutes {
		if m < -60 || m > 120 {
			return ErrValidation("a level adds −60 to 120 minutes")
		}
		if i > 0 && m < minutes[i-1] {
			return ErrValidation("a busier level adds no fewer minutes")
		}
	}
	return nil
}

func setBusyMinutesTx(ctx context.Context, tx pgx.Tx, branchID int64, minutes []int, actor Actor) error {
	var was []int32
	if err := tx.QueryRow(ctx, `SELECT busy_minutes FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&was); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	same := len(was) == len(minutes)
	for i := range was {
		same = same && int(was[i]) == minutes[i]
	}
	if same {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE branches SET busy_minutes=$2 WHERE id=$1`, branchID, minutes); err != nil {
		return err
	}
	if err := logBusy(ctx, tx, branchID, actor); err != nil {
		return err
	}
	if err := audit(ctx, tx, branchID, 0, actor, "dispatch.busy_minutes", map[string]any{"minutes": minutes}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID})
}

// busyAtSQL is the minutes how busy the store was when the order was
// accepted adds to its promise (the log; 0 before any).
const busyAtSQL = `COALESCE((SELECT l.minutes FROM branch_busy_log l WHERE l.branch_id = o.branch_id
	AND l.at <= COALESCE(o.accepted_at, o.created_at) ORDER BY l.at DESC, l.id DESC LIMIT 1), 0)`
