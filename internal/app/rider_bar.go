package app

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// The rider bar on top of the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md):
// the store's riders in four lanes (on the road, waiting to collect, free,
// off duty), the store's orders on their hands, today's shift on the store's
// rota, a leave they are on, and the orders out with outside couriers. It
// only reads; no money is shown or worked out (§12).

// RiderBarOrder is one of the store's orders on a rider's hands, or out with
// an outside courier: enough to name it (the number of the day, the order
// number, the brand's colour) and to say where it is.
type RiderBarOrder struct {
	ID           int64  `json:"id"`
	PublicNo     string `json:"public_no"`
	DaySeq       *int   `json:"day_seq,omitempty"`
	SeqDay       string `json:"seq_day,omitempty"`
	SeqToday     bool   `json:"seq_today,omitempty"`
	BrandColor   string `json:"brand_color"`
	ZoneName     string `json:"zone_name"`
	ZoneColor    string `json:"zone_color"`
	AddressLine  string `json:"address_line"`
	CustomerName string `json:"customer_name"`
	// Status: assigned (given, not collected), picked_up, arrived (at the
	// door); courier: out with an outside courier (Courier names it);
	// courier_booked: an outside courier written down and not here yet
	// (docs/COURIER_PICKUP_DESIGN.md §5.1), in the "to collect" lane, called
	// at AssignedAt. CourierRider: the rider as typed, to tell them apart.
	Status       string `json:"status"`
	Courier      string `json:"courier,omitempty"`
	CourierRider string `json:"courier_rider,omitempty"`
	// Repacking: given to the rider, then back in the kitchen (an add-on,
	// a dish made again) until it is packed again (docs/DISPATCH_DESIGN.md Q19).
	Repacking bool `json:"repacking"`
	// Verify: theirs and waiting for them to type the ticket's last 3 digits
	// (docs/RIDER_VERIFY_DESIGN.md §6); false for a parcel, and where the
	// store does not check.
	Verify     bool       `json:"verify"`
	AssignedAt *time.Time `json:"assigned_at"`
	SeenAt     *time.Time `json:"seen_at"`
	PickedUpAt *time.Time `json:"picked_up_at"`
	ArrivedAt  *time.Time `json:"arrived_at"`
	// Promise: when it was promised to the customer (the dispatch desk's).
	Promise *time.Time `json:"promise"`
}

// RiderShift is a rider's shift today on the store's rota (§4): the one on
// now, else the next today, else the last that ended today.
type RiderShift struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Label    string    `json:"label"`
	// WentOffAt: when they last went off duty having been on in this shift;
	// nil when they have not been on in it. One who went off part way
	// through is not late for it (review R11 F17-15).
	WentOffAt *time.Time `json:"went_off_at,omitempty"`
}

// RiderLeave is an approved leave the rider is on now (§4): until EndsAt,
// LastDay its last day, Unit day, half or hour.
type RiderLeave struct {
	EndsAt  time.Time `json:"ends_at"`
	LastDay string    `json:"last_day"`
	Unit    string    `json:"unit"`
}

// RiderBar is what the bar needs besides the riders: the orders out with
// outside couriers (Q6), whether the store keeps a rota this week (when it
// does not, an off-duty rider shows the name alone), and whether it delivers
// at all (a store that does not shows no bar, §6).
type RiderBar struct {
	Couriers []RiderBarOrder `json:"couriers"`
	RotaKept bool            `json:"rota_kept"`
	Delivers bool            `json:"delivers"`
	// HandoffCheck: the store checks each ticket before an order leaves
	// (出发前核对订单号).
	HandoffCheck bool `json:"handoff_check"`
	// Timezone: the store's, for the times on the bar. The page used the
	// first order's, and with no order yet the viewer's own clock (review
	// R11 F02-15).
	Timezone string `json:"timezone"`
	// CourierNames: the courier platforms this store typed before, the last
	// first, for 叫跑腿 on the order page (docs/MERCHANT_FEATURES_DESIGN.md §22.3)
	CourierNames []string `json:"courier_names"`
}

// barOrder is an order as the bar shows it.
func barOrder(o *Order, promise map[int64]time.Time) RiderBarOrder {
	b := RiderBarOrder{ID: o.ID, PublicNo: o.PublicNo, DaySeq: o.DaySeq, SeqDay: o.SeqDay, SeqToday: o.SeqToday,
		BrandColor: o.BrandColor, ZoneName: o.ZoneName, ZoneColor: o.ZoneColor, AddressLine: o.AddressLine, CustomerName: o.CustomerName}
	if at, ok := promise[o.ID]; ok {
		b.Promise = &at
	}
	return b
}

// laneOf puts a rider in a lane (§3.3), the first that fits: the store's
// orders collected and not delivered, or a trip of the store not back yet,
// or on a trip for another store: on the road; orders given and not
// collected: waiting to collect; on duty: free; off duty.
func laneOf(r *QueuedRider) string {
	for _, o := range r.Orders {
		if o.Status == "picked_up" || o.Status == "arrived" {
			return "out"
		}
	}
	switch {
	case r.Trip != "" || r.State == "elsewhere":
		return "out"
	case len(r.Orders) > 0:
		return "wait"
	case r.OnDuty:
		return "free"
	}
	return "off"
}

// RiderBar fills the bar's part of the riders in turn (RiderQueue's) and
// reads the orders out with outside couriers.
func (a *App) RiderBar(ctx context.Context, branchID int64, riders []QueuedRider) (*RiderBar, error) {
	bar := &RiderBar{Couriers: []RiderBarOrder{}}
	var err error
	if bar.CourierNames, err = courierNames(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	ids := make([]int64, len(riders))
	at := map[int64]int{}
	for i, r := range riders {
		ids[i], at[r.ID] = r.ID, i
	}
	// the store's orders on riders' hands and with outside couriers
	orders, err := a.ordersOut(ctx, branchID)
	if err != nil {
		return nil, err
	}
	promise := map[int64]time.Time{}
	if len(orders) > 0 {
		oids := make([]int64, len(orders))
		for i, o := range orders {
			oids[i] = o.ID
		}
		if err := rowsEach(ctx, a.DB, `SELECT o.id, `+promiseSQL+`
			FROM orders o JOIN branches br ON br.id = o.branch_id LEFT JOIN delivery_zones z ON z.id = o.zone_id
			WHERE o.id = ANY($1)`, []any{oids}, func(r pgx.Rows) error {
			var id int64
			var t time.Time
			if err := r.Scan(&id, &t); err != nil {
				return err
			}
			promise[id] = t
			return nil
		}); err != nil {
			return nil, err
		}
	}
	for _, o := range orders {
		// the order's courier came with it (loadCouriers)
		if j := o.Courier; j != nil {
			b := barOrder(o, promise)
			b.Status, b.Courier, b.CourierRider = "courier", j.Service, j.Rider
			if j.Status == "booked" {
				called := j.CreatedAt
				b.Status, b.AssignedAt = "courier_booked", &called
			} else {
				left := j.CreatedAt
				if j.HandedAt != nil {
					left = *j.HandedAt
				}
				b.PickedUpAt = &left
			}
			bar.Couriers = append(bar.Couriers, b)
			continue
		}
		d := o.Delivery
		if d == nil {
			continue
		}
		i, ok := at[d.RiderID]
		if !ok {
			continue
		}
		switch d.Status {
		case "assigned", "picked_up", "arrived":
		default:
			continue
		}
		b := barOrder(o, promise)
		assigned := d.AssignedAt
		b.Status, b.AssignedAt, b.SeenAt, b.PickedUpAt, b.ArrivedAt = d.Status, &assigned, d.SeenAt, d.PickedUpAt, d.ArrivedAt
		b.Repacking = d.Status == "assigned" && o.FulfillmentStatus == "none"
		b.Verify = d.Status == "assigned" && !b.Repacking && o.Kind == "goods"
		riders[i].Orders = append(riders[i].Orders, b)
	}
	// the store's trips not back yet: still at the counter, on the road, or
	// everything delivered and on the way back (a trip the worker has not
	// seen leave the store yet, all delivered, is on the way back too)
	if err := rowsEach(ctx, a.DB, `SELECT t.rider_id, t.status,
			(SELECT count(*) FROM rider_trip_orders x WHERE x.trip_id = t.id AND x.outcome = '')::int
		FROM rider_trips t WHERE t.branch_id = $1 AND t.status <> 'done' AND t.rider_id = ANY($2)`,
		[]any{branchID, ids}, func(r pgx.Rows) error {
			var id int64
			var status string
			var open int
			if err := r.Scan(&id, &status, &open); err != nil {
				return err
			}
			trip := status
			if open == 0 {
				trip = "returning"
			}
			riders[at[id]].Trip = trip
			return nil
		}); err != nil {
		return nil, err
	}
	// today's shift on the store's rota (§4): on now, else the next today,
	// else the last that ended today; "today" on the store's clock. They
	// went off it when they were at work in it: at this store, and not only
	// clocked off a little late from the shift before (review d70f746 B37-3:
	// one who never came read "went off at 10:05", and nobody saw them late)
	if err := rowsEach(ctx, a.DB, `WITH d AS (SELECT br.id, (date_trunc('day', now() AT TIME ZONE br.timezone) AT TIME ZONE br.timezone) AS day0
			FROM branches br WHERE br.id = $1)
		SELECT DISTINCT ON (s.user_id) s.user_id, s.starts_at, s.ends_at, s.label,
			(SELECT max(w.ended_at) FROM staff_shifts w WHERE w.user_id = s.user_id AND w.branch_id = s.branch_id AND NOT w.voided
				AND w.ended_at > s.starts_at AND w.started_at < s.ends_at
				AND (w.started_at > s.starts_at - interval '1 hour' OR w.ended_at > s.starts_at + interval '30 minutes'))
		FROM rota_shifts s JOIN d ON d.id = s.branch_id
		WHERE s.user_id = ANY($2) AND s.ends_at > d.day0 AND s.starts_at < d.day0 + interval '1 day'
		ORDER BY s.user_id,
			CASE WHEN s.starts_at <= now() AND s.ends_at > now() THEN 0 WHEN s.starts_at > now() THEN 1 ELSE 2 END,
			CASE WHEN s.starts_at > now() THEN s.starts_at END, s.ends_at DESC`,
		[]any{branchID, ids}, func(r pgx.Rows) error {
			var id int64
			var sh RiderShift
			if err := r.Scan(&id, &sh.StartsAt, &sh.EndsAt, &sh.Label, &sh.WentOffAt); err != nil {
				return err
			}
			riders[at[id]].Shift = &sh
			return nil
		}); err != nil {
		return nil, err
	}
	// a leave they are on now, at whichever store it was asked
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT ON (user_id) user_id, ends_at, last_day::text, unit FROM staff_leaves
		WHERE status = 'approved' AND user_id = ANY($1) AND starts_at <= now() AND ends_at > now()
		ORDER BY user_id, ends_at DESC`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var l RiderLeave
		if err := r.Scan(&id, &l.EndsAt, &l.LastDay, &l.Unit); err != nil {
			return err
		}
		riders[at[id]].Leave = &l
		return nil
	}); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_weeks w JOIN branches br ON br.id = w.branch_id
			WHERE w.branch_id = $1 AND w.monday = date_trunc('week', now() AT TIME ZONE br.timezone)::date),
		(SELECT delivery_enabled FROM branches WHERE id = $1),
		(SELECT timezone FROM branches WHERE id = $1),
		feature_on($1, 'handoff_check')`, branchID).Scan(&bar.RotaKept, &bar.Delivers, &bar.Timezone, &bar.HandoffCheck); err != nil {
		return nil, err
	}
	// a rider's orders: at the door first, then on the way by when they were
	// collected, then those still to collect by when they were given
	rank := func(o RiderBarOrder) int {
		switch o.Status {
		case "arrived":
			return 0
		case "picked_up":
			return 1
		}
		return 2
	}
	when := func(o RiderBarOrder) time.Time {
		for _, t := range []*time.Time{o.ArrivedAt, o.PickedUpAt, o.AssignedAt} {
			if t != nil {
				return *t
			}
		}
		return time.Time{}
	}
	for i := range riders {
		os := riders[i].Orders
		for k := range os {
			os[k].Verify = os[k].Verify && bar.HandoffCheck
		}
		sort.SliceStable(os, func(x, y int) bool {
			if rank(os[x]) != rank(os[y]) {
				return rank(os[x]) < rank(os[y])
			}
			return when(os[x]).Before(when(os[y]))
		})
		riders[i].Lane = laneOf(&riders[i])
	}
	return bar, nil
}

// ordersOut are the store's orders on its riders' hands and with outside
// couriers, those written down and not here yet too. The two are looked up
// apart: joined by OR, all the orders the store ever had were read
// (docs/PERFORMANCE_DESIGN.md P6).
func (a *App) ordersOut(ctx context.Context, branchID int64) ([]*Order, error) {
	return queryOrders(ctx, a.DB, `o.branch_id=$1 AND o.id IN (
		SELECT k.order_id FROM delivery_tasks k WHERE k.branch_id = $1 AND k.status IN ('assigned','picked_up','arrived')
		UNION ALL SELECT c.order_id FROM courier_jobs c WHERE c.branch_id = $1 AND c.status IN ('booked','active')) ORDER BY o.id`, branchID)
}
