package app

// Where the rider handed the order over (docs/MANUAL_ADDRESS_DESIGN.md §11).
// The customer is not asked in the system: staff find the place themselves
// and check it with the customer in WeChat (§7). When "delivered" is
// pressed, the rider's position then (from the positions taken while on
// duty, no new permission) is kept on the order: one at the pin counts for
// the place; one far from it is shown to staff beside the number's address
// ("改用送达点") and to the platform in the address book's checks. Nothing
// moves by itself.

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
	// dropMatches: a pin and a drop this close agree (§11.2)
	dropMatches = 150
)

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
// from it (§11.2): a drop at the pin counts one more for its place; one off
// it is kept on the number's address for staff and reported for the
// platform to check. A rider whose phone gave no exact position recently
// leaves nothing.
func dropPin(ctx context.Context, tx pgx.Tx, orderID, riderID int64) error {
	var branchID int64
	var memberID *int64
	var dest LatLng
	var line, placeID string
	err := tx.QueryRow(ctx, `SELECT branch_id, member_id, dest_lat, dest_lng, address_line, place_id FROM orders
		WHERE id=$1 AND service_type='delivery' AND dest_lat IS NOT NULL AND drop_lat IS NULL`, orderID).
		Scan(&branchID, &memberID, &dest[0], &dest[1], &line, &placeID)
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
	book, err := bookEntryOf(ctx, tx, branchID, line, placeID)
	if err != nil {
		return err
	}
	if metresBetween(dest, at) <= dropMatches {
		if book == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE address_book SET drops = drops + 1 WHERE id=$1`, book)
		return wrap("count drop", err)
	}
	// off the pin: nothing moves by itself
	if memberID != nil {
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
