package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's rider (docs/OPEN_API_DESIGN.md §7.2 ④, §7.7; in full since
// docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8, batch 1): who they are by the
// platform's own number, how to reach them, their plate and when they are
// due; the order taken off a rider (unassigned); another rider in their
// place, which the desk is told of once when the bag is packed and waiting
// (Q15); every step kept. No money moves.

// PushRiderInput is what the platform says of its rider.
type PushRiderInput struct {
	// Status: assigned, arrived, picked_up, delivered, failed, or
	// unassigned (the rider no longer comes, nobody yet in their place).
	Status string `json:"status"`
	// RiderRef is the platform's own number of the rider: another number is
	// another rider, another spelling of the name is not. Without it riders
	// are told apart by name.
	RiderRef   string `json:"rider_ref"`
	RiderName  string `json:"rider_name"`
	RiderPhone string `json:"rider_phone"`
	Plate      string `json:"plate"`
	// ETA is when the rider is due at the store.
	ETA        *time.Time `json:"eta"`
	OccurredAt *time.Time `json:"occurred_at"`
}

var pushRiderOrder = map[string]int{"unassigned": 0, "assigned": 1, "arrived": 2, "picked_up": 3, "delivered": 4, "failed": 4}

// pushClockSkew is how far ahead of ours a platform's clock may be.
const pushClockSkew = 2 * time.Minute

// pushRiderLogMax is how many steps of one order's rider are kept: past it
// the order still follows what the platform says, the steps are not added.
const pushRiderLogMax = 200

// riderBehind says a rider update at at is behind the one kept: older
// (but a status further on within pushClockSkew of it is two clocks a
// little apart: it stands, at the kept time); at the same time and not
// further on; or going back from taken away. It returns the time to keep.
func riderBehind(status string, at time.Time, kept string, keptAt time.Time) (bool, time.Time) {
	rank, keptRank := pushRiderOrder[status], pushRiderOrder[kept]
	switch {
	case (kept == "picked_up" || kept == "delivered") && rank < keptRank:
		return true, at
	case at.Before(keptAt) && rank > keptRank && keptAt.Sub(at) <= pushClockSkew:
		return false, keptAt
	case at.Before(keptAt):
		return true, at
	case at.Equal(keptAt) && rank < keptRank:
		return true, at
	}
	return false, at
}

// pushedRider is a rider as the platform named them.
type pushedRider struct {
	ref, name, phone, plate string
	eta                     *time.Time
}

func (r pushedRider) known() bool { return r.ref != "" || r.name != "" }

// sameRider says the rider named now is the one kept: by the platform's
// number when both have one, else by name (a call that gives no number).
// With nothing to tell them by they are the same.
func sameRider(kept, now pushedRider) bool {
	switch {
	case kept.ref != "" && now.ref != "":
		return kept.ref == now.ref
	case kept.name != "" && now.name != "":
		return strings.EqualFold(strings.Join(strings.Fields(kept.name), " "), strings.Join(strings.Fields(now.name), " "))
	}
	return true
}

// PushRider notes the platform's rider. An update older than the newest
// one kept is ignored (§7.7). A time ahead of ours by more than
// pushClockSkew is taken as now; a status further on stands at the same
// time or up to pushClockSkew before the kept one (one update with the
// platform's time, the next without, ours); and once the rider took the
// order away (picked_up, delivered) no earlier status goes back over it
// (review a8647ba E-6): another rider named then has the order handed on
// to them on the way, which is written down and changes no state. When the
// rider took a packed order away the order is handed over, as staff would
// tap it. Another rider than the one before while the bag is packed and
// waiting is put before the desk once (Q15).
func (a *App) PushRider(ctx context.Context, p *OpenPartner, no PushRef, in PushRiderInput) (*PushResult, error) {
	if _, ok := pushRiderOrder[in.Status]; !ok {
		return nil, OpenFieldError("status", "assigned, arrived, picked_up, delivered, failed or unassigned")
	}
	now := pushedRider{eta: in.ETA}
	var err error
	if now.name, err = pushText(in.RiderName, 60, "rider_name"); err != nil {
		return nil, err
	}
	if now.ref, err = pushText(in.RiderRef, 60, "rider_ref"); err != nil {
		return nil, err
	}
	if now.phone, err = pushText(in.RiderPhone, 40, "rider_phone"); err != nil {
		return nil, err
	}
	if now.plate, err = pushText(in.Plate, 20, "plate"); err != nil {
		return nil, err
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	at := time.Now()
	if in.OccurredAt != nil && !in.OccurredAt.After(at.Add(pushClockSkew)) {
		at = *in.OccurredAt
	}
	ignored := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		// the store delivers this one itself: there is no rider of the
		// platform's to speak of, the store's rider comes in delivery.*
		if o.ServiceType == "delivery" {
			return Err(http.StatusConflict, "NOT_PLATFORM_DELIVERY", "the store delivers this order itself: there is no rider of yours to report")
		}
		var last *time.Time
		var kept string
		var cur, was pushedRider
		if err := tx.QueryRow(ctx, `SELECT rider_at, rider_status, rider_ref, rider_name, rider_phone, rider_plate, rider_eta,
			rider_was_ref, rider_was_name, rider_was_plate FROM platform_pushes WHERE order_id=$1 FOR UPDATE`, id).
			Scan(&last, &kept, &cur.ref, &cur.name, &cur.phone, &cur.plate, &cur.eta, &was.ref, &was.name, &was.plate); err != nil {
			return err
		}
		status := in.Status
		taken := kept == "picked_up" || kept == "delivered"
		// who has the bag: the one who took it away, or whom it was handed
		// on to since, as the rider's steps say
		has := cur
		if taken {
			var x pushedRider
			err := tx.QueryRow(ctx, `SELECT rider_ref, rider_name, rider_phone, rider_plate FROM platform_rider_events
				WHERE order_id=$1 AND (rider_ref <> '' OR rider_name <> '') ORDER BY id DESC LIMIT 1`, id).
				Scan(&x.ref, &x.name, &x.phone, &x.plate)
			if err == nil {
				has = x
			} else if !isNoRows(err) {
				return err
			}
		}
		// handed on to another rider on the way: said after it was taken
		// away, of a rider who is not the one that has it
		onTheWay := taken && in.Status != "unassigned" && now.known() && has.known() && !sameRider(has, now)
		if last != nil {
			behind, keep := riderBehind(in.Status, at, kept, *last)
			switch {
			case behind && onTheWay && !at.Before(*last):
				status = kept // the order's state does not go back
			case behind:
				ignored = true
				return nil
			default:
				at = keep
			}
		}
		fill := func(r *pushedRider) {
			if now.ref != "" {
				r.ref = now.ref
			}
			if now.name != "" {
				r.name = now.name
			}
			if now.phone != "" {
				r.phone = now.phone
			}
			if now.plate != "" {
				r.plate = now.plate
			}
			if now.eta != nil {
				r.eta = now.eta
			}
		}
		swapped := false
		step, before := &cur, "" // whose step it is, and who had the bag
		switch {
		case taken:
			// the order goes on showing who took the bag from the store
			// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8): who it was handed
			// on to is one of the rider's steps
			swapped, step, before = onTheWay, &has, has.name
			if onTheWay {
				has = now
			} else {
				fill(&has)
			}
		case in.Status == "unassigned":
			// nobody has it now; who had it is the one before
			if cur.known() {
				was = pushedRider{ref: cur.ref, name: cur.name, plate: cur.plate}
			}
			cur = pushedRider{}
		case now.known() && cur.known() && !sameRider(cur, now):
			swapped = true
			was, cur = pushedRider{ref: cur.ref, name: cur.name, plate: cur.plate}, now
		case now.known() && !cur.known() && was.known():
			// after nobody had it: another rider than the one before, or
			// the same one again
			if swapped = !sameRider(was, now); !swapped {
				was = pushedRider{}
			}
			cur = now
		default:
			// the same rider, or the first: what came fills in, the rest stays
			fill(&cur)
		}
		// the bag is packed and waiting for the rider who is no longer
		// coming: the desk hears of it once (Q15). While it is being made
		// the order only shows who comes now.
		alert := swapped && !onTheWay && o.Acceptance == "accepted" && o.Packing == "packed" && o.Fulfillment == "awaiting_pickup"
		if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET rider_status=$2, rider_ref=$3, rider_name=$4, rider_phone=$5, rider_plate=$6,
				rider_eta=$7, rider_was_ref=$8, rider_was_name=$9, rider_was_plate=$10, rider_at=$11,
				rider_swapped_at = CASE WHEN $12 THEN now() ELSE rider_swapped_at END,
				rider_swap_seen_at = CASE WHEN $12 THEN NULL ELSE rider_swap_seen_at END,
				rider_swap_seen_by = CASE WHEN $12 THEN NULL ELSE rider_swap_seen_by END
			WHERE order_id=$1`, id, status, cur.ref, cur.name, cur.phone, cur.plate, cur.eta, was.ref, was.name, was.plate, at, alert); err != nil {
			return wrap("note the platform's rider", err)
		}
		// each step and each change of rider is kept; the same step of the
		// same rider said again (a new time of arrival) is not another one
		if status != kept || swapped || onTheWay {
			if _, err := tx.Exec(ctx, `INSERT INTO platform_rider_events (order_id, branch_id, status, rider_ref, rider_name, rider_phone,
					rider_plate, eta, swapped, on_the_way, occurred_at)
				SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
				WHERE (SELECT count(*) FROM platform_rider_events WHERE order_id=$1) < $12`,
				id, o.BranchID, in.Status, step.ref, step.name, step.phone, step.plate, step.eta, swapped, onTheWay, at, pushRiderLogMax); err != nil {
				return wrap("keep the rider's step", err)
			}
		}
		detail := map[string]any{"status": in.Status, "rider": step.name}
		if step.ref != "" {
			detail["rider_ref"] = step.ref
		}
		if swapped {
			detail["swapped"], detail["was"] = true, was.name
			if taken {
				detail["was"] = before
			}
		}
		if onTheWay {
			detail["on_the_way"] = true
		}
		if err := audit(ctx, tx, o.BranchID, id, partnerActor(p), "order.platform_rider", detail); err != nil {
			return err
		}
		if (status == "picked_up" || status == "delivered") && o.Acceptance == "accepted" && o.Fulfillment == "awaiting_pickup" {
			return a.handoff(ctx, tx, o, partnerActor(p))
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: id})
	})
	if err != nil {
		return nil, err
	}
	r, err := a.pushResult(ctx, a.DB, p, id)
	if err != nil {
		return nil, err
	}
	r.Ignored = ignored
	return r, nil
}

// PlatformRiderSeen is the desk saying it saw that the platform sent another
// rider for a packed order (Q15): the notice goes for everyone at the store.
// Said again, or of an order with nothing to see, it changes nothing.
func (a *App) PlatformRiderSeen(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE platform_pushes SET rider_swap_seen_at = now(), rider_swap_seen_by = $2
			WHERE order_id=$1 AND rider_swapped_at IS NOT NULL AND rider_swap_seen_at IS NULL`, orderID, actor.ID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, orderID, actor, "order.platform_rider_seen", nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.GetOrder(ctx, orderID)
}

// PushRiderEvent is one step of the platform's rider as it was said.
type PushRiderEvent struct {
	Status    string     `json:"status"`
	RiderRef  string     `json:"rider_ref,omitempty"`
	RiderName string     `json:"rider_name,omitempty"`
	ETA       *time.Time `json:"eta,omitempty"`
	Swapped   bool       `json:"swapped,omitempty"`
	OnTheWay  bool       `json:"on_the_way,omitempty"`
	At        time.Time  `json:"at"`
}

// PushRiderWas is the rider before the one the order has now.
type PushRiderWas struct {
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Plate string `json:"plate"`
}

// pushRiderLogShown is how many of an order's latest rider steps its page shows.
const pushRiderLogShown = 30

// loadPushRiderLogs hangs the latest steps of each order's rider on its push.
func loadPushRiderLogs(ctx context.Context, q Querier, ids []int64, out map[int64]*PlatformInfo) error {
	return rowsEach(ctx, q, `SELECT order_id, status, rider_ref, rider_name, eta, swapped, on_the_way, occurred_at
		FROM (SELECT e.*, row_number() OVER (PARTITION BY e.order_id ORDER BY e.id DESC) AS n
			FROM platform_rider_events e WHERE e.order_id = ANY($1)) x
		WHERE n <= $2 ORDER BY order_id, id`, []any{ids, pushRiderLogShown}, func(r pgx.Rows) error {
		var oid int64
		var e PushRiderEvent
		if err := r.Scan(&oid, &e.Status, &e.RiderRef, &e.RiderName, &e.ETA, &e.Swapped, &e.OnTheWay, &e.At); err != nil {
			return err
		}
		if info := out[oid]; info != nil && info.Push != nil {
			info.Push.RiderLog = append(info.Push.RiderLog, e)
		}
		return nil
	})
}

// maskPushRiders blanks the platform riders' numbers and plates 30 days
// after their orders ended, as the customers' are (§5.5): the name and the
// platform's number of the rider stay, to tell the steps apart.
func (a *App) maskPushRiders(ctx context.Context) error {
	const due = `FROM orders o WHERE o.id = x.order_id AND (%s)
		AND (o.fulfillment_status IN ('picked_up', 'delivered') OR o.acceptance_status IN ('cancelled', 'rejected'))
		AND COALESCE(o.closed_at, o.completed_at, o.updated_at) < now() - make_interval(days => $1)`
	// the plate of the rider before goes too, when the one who came after (or
	// nobody) has neither a number nor a plate (review d70f746 B34-9)
	if _, err := a.DB.Exec(ctx, `UPDATE platform_pushes x SET rider_phone = '', rider_plate = '', rider_was_plate = '' `+
		fmt.Sprintf(due, `x.rider_phone <> '' OR x.rider_plate <> '' OR x.rider_was_plate <> ''`), pushBodyDays); err != nil {
		return wrap("mask the platforms' riders", err)
	}
	_, err := a.DB.Exec(ctx, `UPDATE platform_rider_events x SET rider_phone = '', rider_plate = '' `+
		fmt.Sprintf(due, `x.rider_phone <> '' OR x.rider_plate <> ''`), pushBodyDays)
	return wrap("mask the platforms' riders' steps", err)
}
