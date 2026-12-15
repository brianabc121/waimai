package app

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// Item kinds (docs/BOOKING_DESIGN.md §5.1): goods are sold, services are
// booked; a fee is the store's own line (a room's fee, G5) and never shown.
const (
	ItemGoods   = "goods"
	ItemService = "service"
	ItemFee     = "fee"
)

// ServiceSpec is what a service has more than goods (§5.1, docs/SERVICE_DESIGN.md §5.1).
type ServiceSpec struct {
	// The length: do, wait (the guest stays, the person may take someone
	// else) and do again; Buffer is the person's tidying after.
	DurDo   int `json:"dur_do"`
	DurWait int `json:"dur_wait"`
	DurDo2  int `json:"dur_do2"`
	Buffer  int `json:"buffer_min"`
	// OnlineBookable: customers book it themselves (else only staff do).
	OnlineBookable bool `json:"online_bookable"`
	// PriceFrom: the price is where it starts ("₱1,200 起").
	PriceFrom bool `json:"price_from"`
	// StaffNeed: how many people it takes (0 a room only, 1, 2).
	StaffNeed int `json:"staff_need"`
	// ChosenFee is the service's own fee for asking for someone (G2); nil
	// is the store's.
	ChosenFee *int64 `json:"chosen_fee"`
	// LevelPrices are the prices by level (BK2); a level without one is the base price.
	LevelPrices []LevelPrice `json:"level_prices"`
	// StaffIDs are who can do it (none = everyone). A person stopped stays
	// named, after the others: a service only they did is done by nobody,
	// not by everyone (review 5b80f72 B14-4).
	StaffIDs []int64 `json:"staff_ids"`
	// RoomKinds are the kinds of room it can use, the first taken unless the
	// guest picks; none = it takes no room.
	RoomKinds []int64 `json:"room_kinds"`
	// BookShape is how it is booked: slot (a time with people), timed (a
	// stretch of a table charged by the time used, G6), class (a seat).
	BookShape string `json:"book_shape"`
	// Where it is done (docs/SERVICE_DESIGN.md §5.9): visit at the store,
	// home at the customer's, both.
	Where string `json:"where"`
}

// Where a service is done.
const (
	WhereVisit = "visit"
	WhereHome  = "home"
	WhereBoth  = "both"
)

// at says the service is done where (visit or home).
func (s *ServiceSpec) at(where string) bool {
	return s.Where == WhereBoth || s.Where == where || (s.Where == "" && where == WhereVisit)
}

type LevelPrice struct {
	LevelID int64 `json:"level_id"`
	Price   int64 `json:"price"`
}

// length is the minutes a guest is served, waiting included.
func (s *ServiceSpec) length() int { return s.DurDo + s.DurWait + s.DurDo2 }

// levelPrice is the price for a level, the base price when it has none.
func (it *Item) levelPrice(levelID *int64) int64 {
	if it.Service == nil || levelID == nil {
		return it.Price
	}
	for _, lp := range it.Service.LevelPrices {
		if lp.LevelID == *levelID {
			return lp.Price
		}
	}
	return it.Price
}

// canDo says whether staff can do the service (everyone, when no one is named).
func (it *Item) canDo(staffID int64) bool {
	return it.Service == nil || len(it.Service.StaffIDs) == 0 || slices.Contains(it.Service.StaffIDs, staffID)
}

// attachServiceSpecs reads the services' level prices, people and rooms.
func attachServiceSpecs(ctx context.Context, q Querier, branchID int64, byID map[int64]*Item) error {
	has := false
	for _, it := range byID {
		if it.Service != nil {
			has = true
			break
		}
	}
	if !has {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT p.item_id, p.level_id, p.price FROM item_level_prices p
		JOIN staff_levels l ON l.id = p.level_id WHERE l.branch_id=$1 ORDER BY l.sort, l.id`, branchID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var lp LevelPrice
		if err := rows.Scan(&id, &lp.LevelID, &lp.Price); err != nil {
			rows.Close()
			return err
		}
		if it := byID[id]; it != nil && it.Service != nil {
			it.Service.LevelPrices = append(it.Service.LevelPrices, lp)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT x.item_id, x.staff_id FROM item_staff x JOIN service_staff s ON s.id = x.staff_id
		WHERE s.branch_id=$1 ORDER BY s.active DESC, s.sort, s.id`, branchID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, sid int64
		if err := rows.Scan(&id, &sid); err != nil {
			rows.Close()
			return err
		}
		if it := byID[id]; it != nil && it.Service != nil {
			it.Service.StaffIDs = append(it.Service.StaffIDs, sid)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT x.item_id, x.kind_id FROM menu_item_resource_kinds x JOIN resource_kinds k ON k.id = x.kind_id
		WHERE k.branch_id=$1 AND NOT k.archived ORDER BY x.sort, k.sort, k.id`, branchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kid int64
		if err := rows.Scan(&id, &kid); err != nil {
			return err
		}
		if it := byID[id]; it != nil && it.Service != nil {
			it.Service.RoomKinds = append(it.Service.RoomKinds, kid)
		}
	}
	return rows.Err()
}

// cleanServiceSpec checks what a service has more.
func cleanServiceSpec(s *ServiceSpec) error {
	switch {
	case s.DurDo < 1 || s.DurDo > 720 || s.DurWait < 0 || s.DurWait > 720 || s.DurDo2 < 0 || s.DurDo2 > 720:
		return ErrValidation("a service takes 1 to 720 minutes for each part")
	case s.DurWait > 0 && s.DurDo2 == 0:
		return ErrValidation("a wait is followed by more work")
	case s.Buffer < 0 || s.Buffer > 120:
		return ErrValidation("tidying takes 0 to 120 minutes")
	case s.StaffNeed < 0 || s.StaffNeed > 2:
		return ErrValidation("a service takes 0, 1 or 2 people")
	case s.ChosenFee != nil && (*s.ChosenFee < 0 || *s.ChosenFee > 100000000):
		return ErrValidation("the fee for asking for someone is out of range")
	case len(s.LevelPrices) > 10 || len(s.StaffIDs) > 200 || len(s.RoomKinds) > 10:
		return ErrValidation("too many levels, people or kinds of room")
	}
	// the same person, level or kind of room twice is once (review 5b80f72
	// B14-20); one level at two prices is not said clearly
	s.StaffIDs = uniqKeep(s.StaffIDs)
	s.RoomKinds = uniqKeep(s.RoomKinds)
	seenLevel := map[int64]int64{}
	levels := s.LevelPrices[:0:0]
	for _, lp := range s.LevelPrices {
		if p, ok := seenLevel[lp.LevelID]; ok {
			if p != lp.Price {
				return ErrValidation("a level is given two prices")
			}
			continue
		}
		seenLevel[lp.LevelID] = lp.Price
		levels = append(levels, lp)
	}
	if s.LevelPrices != nil {
		s.LevelPrices = levels
	}
	if s.BookShape == "" {
		s.BookShape = ShapeSlot
	}
	if s.Where == "" {
		s.Where = WhereVisit
	}
	switch s.Where {
	case WhereVisit:
	case WhereHome, WhereBoth:
		// someone goes to the home; a table or a room stays at the store
		if s.StaffNeed == 0 || s.BookShape != ShapeSlot {
			return ErrValidation("a service at the customer's home takes someone and a time")
		}
	default:
		return ErrValidation("a service is done at the store, at the customer's home or both")
	}
	switch s.BookShape {
	case ShapeSlot:
	case ShapeTimed:
		// a table: no one serves, the time is charged by the table's plan
		if s.StaffNeed != 0 || len(s.RoomKinds) == 0 || len(s.LevelPrices) > 0 || s.PriceFrom {
			return ErrValidation("a table takes a kind of table and no people")
		}
	case ShapeClass:
		// a class (§5.11): one teacher or none, one price, one stretch; the
		// seats are the session's
		if s.StaffNeed > 1 || len(s.LevelPrices) > 0 || s.PriceFrom || s.DurWait > 0 || s.DurDo2 > 0 {
			return ErrValidation("a class takes at most one teacher, one price and one stretch of time")
		}
	default:
		return ErrValidation("a service is booked by time, as a table or as a class")
	}
	for _, lp := range s.LevelPrices {
		if lp.Price < 0 || lp.Price > 100000000 {
			return ErrValidation("a level's price is out of range")
		}
	}
	return nil
}

// saveServiceSpec writes a service's own parts.
func saveServiceSpec(ctx context.Context, tx pgx.Tx, branchID, itemID int64, s *ServiceSpec) error {
	if _, err := tx.Exec(ctx, `UPDATE menu_items SET kind='service', dur_do=$2, dur_wait=$3, dur_do2=$4, buffer_min=$5,
		online_bookable=$6, price_from=$7, staff_need=$8, chosen_fee=$9, needs_prep=false,
		delivery_available=false, pickup_available=false, dine_in_available=false, book_shape=$10, svc_where=$11 WHERE id=$1`,
		itemID, s.DurDo, s.DurWait, s.DurDo2, s.Buffer, s.OnlineBookable, s.PriceFrom, s.StaffNeed, s.ChosenFee, s.BookShape,
		s.Where); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_level_prices WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	for _, lp := range s.LevelPrices {
		tag, err := tx.Exec(ctx, `INSERT INTO item_level_prices (item_id, level_id, price)
			SELECT $1, id, $3 FROM staff_levels WHERE id=$2 AND branch_id=$4 ON CONFLICT DO NOTHING`, itemID, lp.LevelID, lp.Price, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrValidation("level not found")
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_staff WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	for _, sid := range s.StaffIDs {
		tag, err := tx.Exec(ctx, `INSERT INTO item_staff (item_id, staff_id)
			SELECT $1, id FROM service_staff WHERE id=$2 AND branch_id=$3 ON CONFLICT DO NOTHING`, itemID, sid, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrValidation("staff not found")
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM menu_item_resource_kinds WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	for i, kid := range s.RoomKinds {
		tag, err := tx.Exec(ctx, `INSERT INTO menu_item_resource_kinds (item_id, kind_id, sort)
			SELECT $1, id, $3 FROM resource_kinds WHERE id=$2 AND branch_id=$4 AND NOT archived ON CONFLICT DO NOTHING`,
			itemID, kid, i, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrValidation("kind of room not found")
		}
	}
	return nil
}

// clearServiceSpec makes an item goods again.
func clearServiceSpec(ctx context.Context, tx pgx.Tx, itemID int64) error {
	var kind string
	if err := tx.QueryRow(ctx, `SELECT kind FROM menu_items WHERE id=$1`, itemID).Scan(&kind); err != nil {
		return err
	}
	if kind != ItemService {
		return nil
	}
	for _, q := range []string{
		`UPDATE menu_items SET kind='goods', dur_do=0, dur_wait=0, dur_do2=0, buffer_min=0, price_from=false, chosen_fee=NULL,
			book_shape='slot' WHERE id=$1`,
		`DELETE FROM item_level_prices WHERE item_id=$1`,
		`DELETE FROM item_staff WHERE item_id=$1`,
		`DELETE FROM menu_item_resource_kinds WHERE item_id=$1`,
	} {
		if _, err := tx.Exec(ctx, q, itemID); err != nil {
			return err
		}
	}
	return nil
}

// uniqKeep is ids without the ones given again, in the order given.
func uniqKeep(ids []int64) []int64 {
	if ids == nil {
		return nil
	}
	seen := map[int64]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
