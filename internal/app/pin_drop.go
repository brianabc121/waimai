package app

// Learning where an address is from the rider (docs/MANUAL_ADDRESS_DESIGN.md
// §10, §11). The customer is not asked in the system: staff find the place
// and send the customer a picture of the map or the street view in WeChat
// (§7). An order whose place staff were not sure of is "位置待确认": the
// rider calls first, and where the rider was when "delivered" was pressed
// (from the positions taken while on duty, no new permission) puts the pin
// right and is written back to the number's address and the address book.

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// dropRecent, dropAccuracy: the rider's position when "delivered" was pressed (§11.1)
	dropRecent   = 2 * time.Minute
	dropAccuracy = 50
	// dropMoves: an unsure pin moves to the drop when within this (§11.2)
	dropMoves = 3000
	// dropMatches: a sure pin and a drop this close agree (§11.2)
	dropMatches = 150
)

// teachPin writes where the rider found the place back (§11.3): the
// number's saved address (and the member's own, when it is that one) and the
// address book's entry of the line, which is marked as confirmed by a rider
// and moves to the point unless it is a place Google names, or the platform's own.
func teachPin(ctx context.Context, tx pgx.Tx, branchID int64, memberID *int64, line string, to LatLng) error {
	if memberID != nil {
		if _, err := tx.Exec(ctx, `UPDATE store_member_addresses SET lat=$3, lng=$4, pin_source='rider', pin_confirmed_at=now(),
			drop_lat=NULL, drop_lng=NULL, drop_at=NULL
			WHERE member_id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, to[0], to[1]); err != nil {
			return wrap("teach member address", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE store_members SET lat=$3, lng=$4, pin_source='rider'
			WHERE id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, to[0], to[1]); err != nil {
			return wrap("teach member", err)
		}
	}
	id, err := bookEntryOf(ctx, tx, branchID, line, "")
	if err != nil || id == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE address_book SET confirmed='rider', confirmed_at=now(),
		lat = CASE WHEN place_id = '' AND source IN ('staff', 'customer') THEN $2 ELSE lat END,
		lng = CASE WHEN place_id = '' AND source IN ('staff', 'customer') THEN $3 ELSE lng END,
		updated_at = now()
		WHERE id=$1`, id, to[0], to[1])
	return wrap("teach address book", err)
}

// bookEntryOf is the address book's entry of an address delivered to from
// this store: by Google's id of the place, else by the line; 0 when none.
func bookEntryOf(ctx context.Context, q Querier, branchID int64, line, placeID string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT a.id FROM address_book a JOIN branches b ON b.id = $1
		WHERE a.country_code = b.country_code AND a.province = b.province AND a.city = b.city
		AND (($3 <> '' AND a.place_id = $3) OR a.line_key = addr_key($2))
		ORDER BY ($3 <> '' AND a.place_id = $3) DESC, a.id LIMIT 1`, branchID, line, placeID).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, wrap("address book entry", err)
}

// dropPin keeps where the rider was when the order was delivered, and learns
// from it (§11.2): an unsure pin within 3 km moves there; a sure pin that
// agrees counts one more drop for its place; one that does not is reported
// for the platform to check, and staff see it beside the saved address.
// A rider whose phone gave no exact position recently leaves nothing.
func dropPin(ctx context.Context, tx pgx.Tx, orderID, riderID int64) error {
	var branchID int64
	var memberID *int64
	var dest LatLng
	var unsure bool
	var line, placeID string
	err := tx.QueryRow(ctx, `SELECT branch_id, member_id, dest_lat, dest_lng, pin_unsure, address_line, place_id FROM orders
		WHERE id=$1 AND service_type='delivery' AND dest_lat IS NOT NULL AND drop_lat IS NULL`, orderID).
		Scan(&branchID, &memberID, &dest[0], &dest[1], &unsure, &line, &placeID)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return wrap("drop pin", err)
	}
	var at LatLng
	var acc float64
	err = tx.QueryRow(ctx, `SELECT lat, lng, COALESCE(accuracy, 0) FROM rider_tracks WHERE user_id=$1
		AND at > now() - make_interval(secs => $2) AND accuracy IS NOT NULL AND accuracy <= $3 ORDER BY at DESC LIMIT 1`,
		riderID, dropRecent.Seconds(), dropAccuracy).Scan(&at[0], &at[1], &acc)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return wrap("rider's drop", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET drop_lat=$2, drop_lng=$3, drop_acc_m=$4 WHERE id=$1`,
		orderID, at[0], at[1], int(math.Round(acc))); err != nil {
		return wrap("keep drop", err)
	}
	d := metresBetween(dest, at)
	book, err := bookEntryOf(ctx, tx, branchID, line, placeID)
	if err != nil {
		return err
	}
	switch {
	case unsure && d <= dropMoves:
		// the rider found it: this is where it is
		if _, err := tx.Exec(ctx, `UPDATE orders SET dest_lat=$2, dest_lng=$3, pin_source='rider', pin_unsure=false,
			pin_moved_at=now() WHERE id=$1`, orderID, at[0], at[1]); err != nil {
			return wrap("drop pin", err)
		}
		if err := audit(ctx, tx, branchID, orderID, Actor{Type: "rider", ID: riderID}, "order.pin_moved",
			map[string]any{"source": "rider", "from": dest, "to": at, "metres": int(math.Round(d))}); err != nil {
			return err
		}
		return teachPin(ctx, tx, branchID, memberID, line, at)
	case !unsure && d <= dropMatches:
		if book == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE address_book SET drops = drops + 1 WHERE id=$1`, book)
		return wrap("count drop", err)
	}
	// far from the pin: nothing moves by itself
	if memberID != nil && !unsure {
		if _, err := tx.Exec(ctx, `UPDATE store_member_addresses SET drop_lat=$3, drop_lng=$4, drop_at=now()
			WHERE member_id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, at[0], at[1]); err != nil {
			return wrap("keep member drop", err)
		}
	}
	if book == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO address_book_reports (book_id, rider_id, order_id, reason, note, lat, lng)
		VALUES ($1, $2, $3, 'drop', '', $4, $5) ON CONFLICT (book_id, order_id) WHERE order_id IS NOT NULL DO NOTHING`,
		book, riderID, orderID, at[0], at[1]); err != nil {
		return wrap("report drop", err)
	}
	_, err = tx.Exec(ctx, `UPDATE address_book SET held = true WHERE id=$1 AND NOT held
		AND (SELECT count(*) FROM address_book_reports WHERE book_id=$1 AND status='open') >= $2`, book, placeReportsToHold)
	return wrap("hold place", err)
}
