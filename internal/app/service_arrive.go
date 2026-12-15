package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A booked guest says they are here by scanning the door's code (扫码“我到了”,
// docs/BOOKING_DESIGN.md §9.4): the code is the store's "take a number"
// page; a signed-in guest with a booking today sees "我到了" there, which
// checks them in the way the desk does, and the person serving them hears
// about it on their phone. A guest without one takes a number.
//
// The people who serve hear on their phones (the work app) about a new
// booking with them, a booking moved, their guest here, and a number
// called to them (§10.2).

// ArriveBooking is a booking of the guest's today, to check in.
type ArriveBooking struct {
	OrderID  int64     `json:"order_id"`
	PublicNo string    `json:"public_no"`
	Status   string    `json:"status"`
	StartsAt time.Time `json:"starts_at"`
	Services []string  `json:"services"`
	Staff    []string  `json:"staff"`
	Token    string    `json:"token"`
}

// arriveWindow is how far a booking's start may be from now for "I'm here".
const arriveBefore, arriveAfter = 3 * time.Hour, 2 * time.Hour

// MyBookingsToday lists a customer's bookings at the store today that can
// be checked in (and the ones checked in already, to show).
func (a *App) MyBookingsToday(ctx context.Context, slug string, customerID int64) ([]ArriveBooking, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.public_no, o.service_status, o.starts_at, o.token_nonce,
		COALESCE((SELECT array_agg(i.name ORDER BY i.id) FROM order_items i WHERE i.order_id=o.id AND i.line_kind='service'
			AND i.prep_status <> 'cancelled'), '{}'),
		COALESCE((SELECT array_agg(DISTINCT s.name) FROM order_items i JOIN service_staff s ON s.id = i.staff_id
			WHERE i.order_id=o.id AND i.prep_status <> 'cancelled'), '{}')
		FROM orders o JOIN customers c ON c.phone = o.customer_phone
		WHERE c.id=$1 AND o.branch_id=$2 AND o.kind='service' AND o.service_status IN ('pending', 'booked', 'arrived')
			AND o.starts_at BETWEEN now() - $3::interval AND now() + $4::interval
		ORDER BY o.starts_at`, customerID, b.ID, fmt.Sprintf("%d seconds", int(arriveAfter.Seconds())),
		fmt.Sprintf("%d seconds", int(arriveBefore.Seconds())))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArriveBooking{}
	for rows.Next() {
		var x ArriveBooking
		var nonce []byte
		if err := rows.Scan(&x.OrderID, &x.PublicNo, &x.Status, &x.StartsAt, &nonce, &x.Services, &x.Staff); err != nil {
			return nil, err
		}
		x.Token = a.orderToken(nonce)
		out = append(out, x)
	}
	return out, rows.Err()
}

var errTableAtDesk = Err(http.StatusConflict, "TABLE_AT_DESK", "a booked table is opened by the staff: please tell them you are here")

// CustomerArrive checks a guest's booking in from the door's code.
func (a *App) CustomerArrive(ctx context.Context, slug string, customerID, orderID int64) error {
	list, err := a.MyBookingsToday(ctx, slug, customerID)
	if err != nil {
		return err
	}
	var mine *ArriveBooking
	for i := range list {
		if list[i].OrderID == orderID {
			mine = &list[i]
		}
	}
	if mine == nil {
		return ErrNotFound
	}
	if mine.Status == SvcPending {
		return Err(http.StatusConflict, "NOT_CONFIRMED", "the store has not confirmed this booking yet; please tell the staff")
	}
	if mine.Status == SvcArrived {
		return nil
	}
	// A booked table is opened at the desk: checking in starts its time and
	// its charge, and a tap on the store's public page is no proof the guest
	// is there (up to three hours early, across another guest's booking of the
	// same table before theirs: review 5b80f72 B14-12).
	var table bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM timed_sessions WHERE order_id=$1 AND state=$2)`,
		orderID, TimedPlanned).Scan(&table); err != nil {
		return err
	}
	if table {
		return errTableAtDesk
	}
	return a.ArriveService(ctx, orderID, Actor{Type: "customer", ID: customerID})
}

// ---- reminders to the people who serve ----

// svcPushEvents are what the people who serve hear about.
var svcPushEvents = map[string]bool{"booked": true, "moved": true, "arrived": true, "called": true}

// pushLineStaff reminds the people (with an account and a phone that takes
// reminders) on an order's service lines — the lines named, or all of
// them — of an event, once each.
func (a *App) pushLineStaff(ctx context.Context, tx pgx.Tx, orderID int64, event string, lineIDs []int64) error {
	if !svcPushEvents[event] {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (s.user_id) s.user_id, i.starts_at, b.timezone, o.customer_name, i.guest_name, i.name
		FROM order_items i JOIN orders o ON o.id = i.order_id JOIN branches b ON b.id = o.branch_id
		JOIN service_staff s ON s.id IN (i.staff_id, i.staff2_id)
		WHERE i.order_id=$1 AND i.line_kind='service' AND i.prep_status <> 'cancelled' AND s.user_id IS NOT NULL
			AND (cardinality($2::bigint[]) = 0 OR i.id = ANY($2))
			AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = s.user_id)
		ORDER BY s.user_id, i.starts_at`, orderID, lineIDs)
	if err != nil {
		return err
	}
	type one struct {
		user          int64
		at            time.Time
		tz, who, item string
	}
	var list []one
	for rows.Next() {
		var x one
		var guest string
		if err := rows.Scan(&x.user, &x.at, &x.tz, &x.who, &guest, &x.item); err != nil {
			rows.Close()
			return err
		}
		if guest != "" {
			x.who = guest
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range list {
		loc, err := time.LoadLocation(x.tz)
		if err != nil {
			loc = time.UTC
		}
		body := strings.TrimSpace(x.at.In(loc).Format("01-02 15:04") + " " + x.who + " · " + x.item)
		if err := enqueue(ctx, tx, "push", pushJob{UserID: x.user, Message: PushMessage{TitleKey: "sys.push.svc." + event,
			Body: body, Tag: fmt.Sprintf("svc-%d", orderID), URL: "/work"}}); err != nil {
			return err
		}
	}
	return nil
}

// pushCalled reminds the person a number was called to (轮到你了).
func (a *App) pushCalled(ctx context.Context, tx pgx.Tx, staffID int64, number, service string) error {
	var user *int64
	if err := tx.QueryRow(ctx, `SELECT s.user_id FROM service_staff s WHERE s.id=$1
		AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = s.user_id)`, staffID).Scan(&user); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	if user == nil {
		return nil
	}
	return enqueue(ctx, tx, "push", pushJob{UserID: *user, Message: PushMessage{TitleKey: "sys.push.svc.called",
		Body: strings.TrimSpace(number + " · " + service), Tag: "svc-call-" + number, URL: "/work"}})
}
