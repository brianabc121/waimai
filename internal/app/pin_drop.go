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
	// compoundReach: a building is this close to its compound's pin at most
	// (docs/ADDRESS_UNIT_DESIGN.md section 20, Q5); a drop further off is not taken for it
	compoundReach = 1000
)

// bookEntry is the address book's entry an order went to: its id (0 when
// none), where its pin is, and whether that is still the compound's (section 20).
type bookEntry struct {
	ID       int64
	Pin      LatLng
	Compound bool
}

// bookEntryOf is the address book's entry of an address delivered to from
// this store: by Google's id of the place, else by the line; the building's
// own entry for a building of a compound (in the line, or said in the unit:
// docs/ADDRESS_UNIT_DESIGN.md section 20).
func bookEntryOf(ctx context.Context, q Querier, branchID int64, line, unit, placeID string) (bookEntry, error) {
	// the line as remember keeps it: without the unit written in it too
	// ("4001 Trump Tower", unit 4001; review 5b80f72 B27-11)
	line = cleanLine(dropUnit(line, unit))
	bKey := ""
	if b, ok := findBuilding(line); ok {
		bKey, line = buildingKey(b.Text), withoutBuilding(line)
	} else if b, ok := findBuilding(unit); ok {
		bKey = buildingKey(b.Text)
	}
	var e bookEntry
	var from string
	err := q.QueryRow(ctx, `SELECT a.id, a.lat, a.lng, a.pin_from FROM address_book a JOIN branches b ON b.id = $1
		WHERE a.country_code = b.country_code AND a.province = b.province AND a.city = b.city AND a.building_key = $4
		AND (($3 <> '' AND a.place_id = $3) OR a.base_key = addr_key($2))
		ORDER BY ($3 <> '' AND a.place_id = $3) DESC, a.id LIMIT 1`, branchID, line, placeID, bKey).Scan(&e.ID, &e.Pin[0], &e.Pin[1], &from)
	if isNoRows(err) {
		return bookEntry{}, nil
	}
	e.Compound = from == "compound"
	return e, wrap("address book entry", err)
}

// dropPin keeps where the rider was when the order was delivered, and learns
// from it (§11.2): a drop at the pin counts one more for its place; one off
// it is kept on the number's address for staff and reported for the
// platform to check. A rider whose phone gave no exact position recently
// leaves nothing. The one thing that moves by itself: a building of a
// compound whose pin was still the compound's goes where the rider handed
// the order over (docs/ADDRESS_UNIT_DESIGN.md section 20, Q5).
func dropPin(ctx context.Context, tx pgx.Tx, orderID, riderID int64) error {
	var branchID int64
	var memberID *int64
	var dest LatLng
	var line, unit, placeID, orderType string
	err := tx.QueryRow(ctx, `SELECT branch_id, member_id, dest_lat, dest_lng, address_line, address_unit, place_id, order_type FROM orders
		WHERE id=$1 AND service_type='delivery' AND dest_lat IS NOT NULL AND drop_lat IS NULL`, orderID).
		Scan(&branchID, &memberID, &dest[0], &dest[1], &line, &unit, &placeID, &orderType)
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
	// a delivery platform's order the store delivers itself: where it was
	// handed over is kept on the order; its address is the platform's and
	// teaches the address book nothing (docs/PLATFORM_ORDER_CHANGES_DESIGN.md
	// §5.5, Q5)
	if orderType == TypePlatform {
		return nil
	}
	entry, err := bookEntryOf(ctx, tx, branchID, line, unit, placeID)
	if err != nil {
		return err
	}
	book := entry.ID
	if book != 0 && entry.Compound && metresBetween(entry.Pin, at) <= compoundReach {
		// the building is where the rider was: nothing more to count or report for it
		if _, err := tx.Exec(ctx, `UPDATE address_book SET lat=$2, lng=$3, pin_from='', drops = drops + 1, updated_at=now()
			WHERE id=$1 AND pin_from='compound'`, book, at[0], at[1]); err != nil {
			return wrap("place building", err)
		}
		book = 0
	}
	// off the order's pin: kept on the number's address for staff; nothing
	// moves by itself
	if memberID != nil && metresBetween(dest, at) > dropMatches {
		if _, err := tx.Exec(ctx, `UPDATE store_member_addresses SET drop_lat=$3, drop_lng=$4, drop_at=now()
			WHERE member_id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, at[0], at[1]); err != nil {
			return wrap("keep member drop", err)
		}
	}
	if book == 0 {
		return nil
	}
	// the address book's place is counted or reported by its own pin, not
	// the order's: an order pinned off a right place is not the place's
	// fault (review 5b80f72 B27-3)
	if metresBetween(entry.Pin, at) <= dropMatches {
		_, err := tx.Exec(ctx, `UPDATE address_book SET drops = drops + 1 WHERE id=$1`, book)
		return wrap("count drop", err)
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
