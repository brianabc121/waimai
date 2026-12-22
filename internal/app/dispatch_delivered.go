package app

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// 今天已送达 (docs/DISPATCH_DESIGN.md §5, §27; docs/RIDER_SWAP_DESIGN.md
// §4.8, Q12): the deliveries done on a day of the store, each with who
// delivered it, how long it took from accepted and how much later than
// promised it got there. An order that changed rider on the way (taken
// over, brought back, made again) is late or not as any other: the
// customer waited what they waited. Such orders are marked, and the list
// can show only them, or only the late ones, to see whether a change of
// rider made them late.

// DeliveredRow is one delivery done.
type DeliveredRow struct {
	OrderID  int64  `json:"order_id"`
	PublicNo string `json:"public_no"`
	DaySeq   *int   `json:"day_seq,omitempty"`
	// Rider: the store's rider who delivered it; Courier: an outside
	// courier service that did
	Rider      string     `json:"rider"`
	Courier    string     `json:"courier,omitempty"`
	AcceptedAt *time.Time `json:"accepted_at"`
	LeftAt     *time.Time `json:"left_at"`
	DoneAt     time.Time  `json:"done_at"`
	Promise    time.Time  `json:"promise"`
	// Minutes from accepted (made) to at the door; Late: minutes after
	// the promise, 0 on time
	Minutes int `json:"minutes"`
	Late    int `json:"late"`
	// Swaps: how it changed rider on the way, in order (meet, back,
	// remake); SwapFrom: the riders who broke down
	Swaps    []string `json:"swaps"`
	SwapFrom string   `json:"swap_from,omitempty"`
}

// DeliveredList is a day's deliveries, the newest first, with what they
// add up to: all of them, the late ones, those that changed rider and of
// those the late ones (whatever only shows).
type DeliveredList struct {
	Day         string         `json:"day"`
	Total       int            `json:"total"`
	Late        int            `json:"late"`
	Swapped     int            `json:"swapped"`
	SwappedLate int            `json:"swapped_late"`
	Orders      []DeliveredRow `json:"orders"`
	Timezone    string         `json:"timezone"`
}

// DeliveredOnly are what the list can be cut down to.
var DeliveredOnly = []string{"", "late", "swapped"}

// DispatchDelivered reads a day of the store's deliveries (day YYYY-MM-DD
// in the store's time; "" today); only: "", "late" or "swapped".
func (a *App) DispatchDelivered(ctx context.Context, branchID int64, day, only string) (*DeliveredList, error) {
	if only != "" && only != "late" && only != "swapped" {
		return nil, ErrValidation("only is late or swapped")
	}
	var tz string
	if err := a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, branchID).Scan(&tz); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	var from time.Time
	if day == "" {
		n := time.Now().In(loc)
		from = time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	} else if from, err = time.ParseInLocation("2006-01-02", day, loc); err != nil {
		return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "day is YYYY-MM-DD", map[string]any{"field": "day"})
	}
	to := from.AddDate(0, 0, 1)
	out := &DeliveredList{Day: from.Format("2006-01-02"), Orders: []DeliveredRow{}, Timezone: tz}
	err = rowsEach(ctx, a.DB, `SELECT o.id, o.public_no, o.day_seq, COALESCE(u.display_name, ''), COALESCE(cj.service, ''),
			o.accepted_at, o.handed_off_at, o.completed_at, `+promiseSQL+`,
			COALESCE((SELECT array_agg(s.mode ORDER BY s.id) FROM rider_swaps s WHERE s.order_id = o.id AND s.status = 'done'), '{}'),
			COALESCE((SELECT string_agg(DISTINCT fu.display_name, ' · ') FROM rider_swaps s JOIN users fu ON fu.id = s.from_rider_id
				WHERE s.order_id = o.id AND s.status = 'done'), '')
		FROM orders o JOIN branches br ON br.id = o.branch_id LEFT JOIN delivery_zones z ON z.id = o.zone_id
			LEFT JOIN delivery_tasks t ON t.order_id = o.id LEFT JOIN users u ON u.id = t.rider_id
			LEFT JOIN LATERAL (SELECT c.service FROM courier_jobs c WHERE c.order_id = o.id AND c.status = 'done'
				ORDER BY c.id DESC LIMIT 1) cj ON true
		WHERE o.branch_id = $1 AND o.service_type = 'delivery' AND o.fulfillment_status = 'delivered'
			AND o.completed_at >= $2 AND o.completed_at < $3
		ORDER BY o.completed_at DESC, o.id DESC`, []any{branchID, from, to}, func(r pgx.Rows) error {
		var d DeliveredRow
		if err := r.Scan(&d.OrderID, &d.PublicNo, &d.DaySeq, &d.Rider, &d.Courier, &d.AcceptedAt, &d.LeftAt, &d.DoneAt, &d.Promise,
			&d.Swaps, &d.SwapFrom); err != nil {
			return err
		}
		if d.Courier != "" {
			d.Rider = ""
		}
		if d.AcceptedAt != nil {
			d.Minutes = int(d.DoneAt.Sub(*d.AcceptedAt).Minutes())
		}
		d.Late = lateBy(d.DoneAt, d.Promise)
		out.Total++
		swapped := len(d.Swaps) > 0
		if d.Late > 0 {
			out.Late++
		}
		if swapped {
			out.Swapped++
			if d.Late > 0 {
				out.SwappedLate++
			}
		}
		if only == "" || only == "late" && d.Late > 0 || only == "swapped" && swapped {
			out.Orders = append(out.Orders, d)
		}
		return nil
	})
	return out, err
}
