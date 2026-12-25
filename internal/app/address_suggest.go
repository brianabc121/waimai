package app

import (
	"context"
	"math"
	"strings"
)

// Address suggestions, one module for everyone who types an address
// (docs/ADDRESS_BOOK_DESIGN.md section 11): staff at the order desk and
// customers choosing where to deliver. Both are offered the platform's
// address book first; the page asks Google only when nothing here matches
// or the person asks for more.
//
// What differs is what each may see. Staff see the addresses of their own
// store's customers. A customer sees only the book's public places (see
// publicBook): never another customer's unit, note, phone, or an address
// somebody typed by hand, and nothing about delivery areas.

// AddressAsk is one request for suggestions. Staff says who asks.
type AddressAsk struct {
	Q string
	// the order desk: the store, the brand, and the phone the order is for
	Staff    bool
	BranchID int64
	BrandID  int64
	Phone    string
	// a customer: the store being ordered from, else the point the map is at
	Slug string
	Near *LatLng
}

// SuggestAddresses answers an AddressAsk.
func (a *App) SuggestAddresses(ctx context.Context, ask AddressAsk) ([]AddressHint, error) {
	q := strings.TrimSpace(ask.Q)
	if r := []rune(q); len(r) > 100 {
		q = string(r[:100])
	}
	if ask.Staff {
		return a.deskAddresses(ctx, ask.BranchID, ask.BrandID, q, strings.TrimSpace(ask.Phone))
	}
	return a.publicAddresses(ctx, q, ask.Slug, ask.Near)
}

// AddressHints is SuggestAddresses for the order desk.
func (a *App) AddressHints(ctx context.Context, branchID, brandID int64, q, phone string) ([]AddressHint, error) {
	return a.SuggestAddresses(ctx, AddressAsk{Q: q, Staff: true, BranchID: branchID, BrandID: brandID, Phone: phone})
}

// publicAddresses lists the book's public places matching q: in the store's
// region when a store is named, else around a point. At least two letters,
// so the book cannot be read out a letter at a time. With nothing typed and
// a point, the places around it (the list under the map,
// docs/ADDRESS_PICK_DESIGN.md 5.2).
func (a *App) publicAddresses(ctx context.Context, q, slug string, near *LatLng) ([]AddressHint, error) {
	out := []AddressHint{}
	if near != nil && !validLatLng(*near) {
		near = nil
	}
	if q == "" && near != nil {
		return a.nearbyAddresses(ctx, *near)
	}
	if len([]rune(q)) < 2 {
		return out, nil
	}
	sc := bookScope{Public: true}
	if slug != "" {
		b, err := branchBySlug(ctx, a.DB, slug)
		if err != nil {
			return nil, err
		}
		r := branchRegion(b)
		sc.Region = &r
	} else if near != nil {
		sc.Near = near
	} else {
		return out, nil
	}
	book, err := searchBook(ctx, a.DB, sc, q, 6)
	if err != nil {
		return nil, err
	}
	for _, x := range book {
		h := publicHint(x)
		if near != nil {
			m := int(math.Round(metresBetween(*near, LatLng{x.Lat, x.Lng})))
			h.DistanceM = &m
		}
		out = append(out, h)
	}
	return out, nil
}

// nearbyAddresses: the book's public places within a kilometre of the pin, nearest first.
func (a *App) nearbyAddresses(ctx context.Context, at LatLng) ([]AddressHint, error) {
	book, dist, err := nearbyBook(ctx, a.DB, at)
	if err != nil {
		return nil, err
	}
	out := make([]AddressHint, len(book))
	for i, x := range book {
		out[i] = publicHint(x)
		out[i].DistanceM = &dist[i]
	}
	return out, nil
}

// publicHint is what a customer is told about a place of the book: its name,
// its street, where it is, and whether people use it. Never who went there.
func publicHint(x BookAddress) AddressHint {
	lat, lng := x.Lat, x.Lng
	return AddressHint{Line: x.Line, Lat: &lat, Lng: &lng, Kind: "book", PlaceName: x.PlaceName, PlaceID: x.PlaceID,
		BookID: x.ID, Popular: x.Uses >= popularUses}
}

type AddressHint struct {
	Line string   `json:"line"`
	Unit string   `json:"unit"`
	Note string   `json:"note"`
	Lat  *float64 `json:"lat"`
	Lng  *float64 `json:"lng"`
	// PlaceName: the leading part of Line that names the place; PlaceID: Google's id of it.
	PlaceName string `json:"place_name"`
	PlaceID   string `json:"place_id"`
	// Kind: "mine" (this phone number), "book" (the address book) or "store".
	Kind string `json:"kind"`
	// Mine: this phone number used it before (Kind "mine").
	Mine bool `json:"mine"`
	// The delivery area and fee at the pin, when it has one.
	ZoneName  string `json:"zone_name"`
	ZoneColor string `json:"zone_color"`
	Fee       *int64 `json:"fee"`
	// For a place of the book: its id (to report it), whether people use it
	// often, and how far it is from the point asked about.
	BookID    int64 `json:"book_id,omitempty"`
	Popular   bool  `json:"popular,omitempty"`
	DistanceM *int  `json:"distance_m,omitempty"`
	// Staff only (docs/MANUAL_ADDRESS_DESIGN.md §12): how far the pin is from
	// the store, how many orders went there (the store's own, or the
	// region's for a place of the book), and who put the pin where it is
	// (PinSources; '' when nobody said).
	StoreM *int   `json:"store_m,omitempty"`
	Uses   int    `json:"uses,omitempty"`
	Pin    string `json:"pin,omitempty"`
	// Drop: where a rider last handed this number's order over, when that
	// was off the pin; DropM how far (§11.2: staff decide, nothing moves).
	DropLat *float64 `json:"drop_lat,omitempty"`
	DropLng *float64 `json:"drop_lng,omitempty"`
	DropM   *int     `json:"drop_m,omitempty"`
	// A pasted message (docs/ADDRESS_PASTE_DESIGN.md): Best is the place it
	// most likely is (最可能); AddressID the customer's own saved address it
	// is (你存过, Q5).
	Best      bool  `json:"best,omitempty"`
	AddressID int64 `json:"address_id,omitempty"`
}

// deskAddresses lists, for what staff typed: the phone's own addresses, then
// the address book's in the store's region, then the brand's past deliveries
// not already among those — a place only, without anyone's door number or
// note (codex review 08d6ec0 M21).
func (a *App) deskAddresses(ctx context.Context, branchID, brandID int64, q, phone string) ([]AddressHint, error) {
	if q == "" && phone == "" {
		return []AddressHint{}, nil
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	// The phone's own addresses come from this brand's orders and members
	// only (brands do not share members); other deliveries of the brand are
	// offered as places, without saying whose they were.
	brandID, err = memberBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	// a head office brand's: the phone's orders at every outlet are its
	// own (§9.1, Q14); other deliveries only this store's, as places
	outlets, err := memberOutlets(ctx, a.DB, brandID)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT line, unit, note, lat, lng, mine, addr_key(line), pname, pid, pin FROM (
			SELECT DISTINCT ON (addr_key(line)) line, unit, note, lat, lng, mine, at, pname, pid, pin FROM (
				SELECT address_line AS line, address_unit AS unit, address_note AS note, dest_lat AS lat, dest_lng AS lng,
					($3 <> '' AND customer_phone = $3) AS mine, created_at AS at, place_name AS pname, place_id AS pid,
					pin_source AS pin
				FROM orders WHERE brand_id = ANY($6) AND (branch_id=$1 OR ($3 <> '' AND customer_phone = $3))
					AND service_type='delivery' AND address_line <> '' AND order_type <> 'platform'
					AND ($2 = '' OR address_line ILIKE $5 OR addr_key(address_line) LIKE '%' || addr_key($2) || '%')
				UNION ALL
				SELECT address_line, address_unit, address_note, lat, lng, ($3 <> '' AND phone = $3), updated_at, place_name, place_id,
					pin_source
				FROM store_members WHERE brand_id=$4 AND address_line <> '' AND `+liveMember+`
					AND ($2 = '' OR address_line ILIKE $5 OR addr_key(address_line) LIKE '%' || addr_key($2) || '%')
				UNION ALL
				SELECT a.address_line, a.address_unit, a.address_note, a.lat, a.lng, ($3 <> '' AND m.phone = $3), a.last_used_at,
					a.place_name, a.place_id, a.pin_source
				FROM store_member_addresses a JOIN store_members m ON m.id = a.member_id
				WHERE m.brand_id=$4 AND `+liveMember+` AND ($2 = '' OR a.address_line ILIKE $5
					OR addr_key(a.address_line) LIKE '%' || addr_key($2) || '%')
			) x WHERE addr_key(line) <> '' AND ($2 <> '' OR mine)
			ORDER BY addr_key(line), mine DESC, (lat IS NOT NULL) DESC, at DESC
		) y ORDER BY mine DESC, pin = 'rider' DESC, at DESC LIMIT 12`, branchID, q, phone, brandID, like(q), outlets)
	if err != nil {
		return nil, err
	}
	var mine, store []AddressHint
	seen := map[string]bool{}
	var keys, mineKeys []string
	for rows.Next() {
		var h AddressHint
		var key string
		if err := rows.Scan(&h.Line, &h.Unit, &h.Note, &h.Lat, &h.Lng, &h.Mine, &key, &h.PlaceName, &h.PlaceID, &h.Pin); err != nil {
			rows.Close()
			return nil, err
		}
		if h.Lat == nil {
			h.Pin = ""
		}
		if h.Mine {
			h.Kind = "mine"
			mine = append(mine, h)
			mineKeys = append(mineKeys, key)
		} else {
			// someone else's delivery: the place only, not their door or
			// their note (codex review 08d6ec0 M21)
			h.Kind, h.Unit, h.Note = "store", "", ""
			keys = append(keys, key)
			store = append(store, h)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(mine) > 4 {
		mine, mineKeys = mine[:4], mineKeys[:4]
	}
	// only the number's own places shown keep the others of the same place
	// out: one cut off still comes from the book or the store (review
	// 5b80f72 B27-12)
	for _, k := range mineKeys {
		seen[k] = true
	}
	if err := a.deskDrops(ctx, brandID, phone, mine, mineKeys); err != nil {
		return nil, err
	}
	out := mine
	outKeys := append([]string{}, mineKeys...)
	if q != "" {
		r := branchRegion(b)
		book, err := searchBook(ctx, a.DB, bookScope{Region: &r}, q, 6)
		if err != nil {
			return nil, err
		}
		for _, x := range book {
			if seen[x.key] {
				continue
			}
			seen[x.key] = true
			lat, lng := x.Lat, x.Lng
			// a building whose pin is still its compound's says so (section 20)
			pin := "book"
			if x.PinFrom == "compound" {
				pin = "compound"
			}
			out = append(out, AddressHint{Line: x.Line, Lat: &lat, Lng: &lng, Kind: "book", PlaceName: x.PlaceName, PlaceID: x.PlaceID,
				BookID: x.ID, Uses: x.Uses, Pin: pin})
			outKeys = append(outKeys, "")
		}
	}
	for i, h := range store {
		if len(out) >= 10 {
			break
		}
		if !seen[keys[i]] {
			seen[keys[i]] = true
			out = append(out, h)
			outKeys = append(outKeys, keys[i])
		}
	}
	if out == nil {
		out = []AddressHint{}
	}
	if err := a.deskUses(ctx, branchID, out, outKeys); err != nil {
		return nil, err
	}
	zones, err := loadZones(ctx, a.DB, branchID, true)
	if err != nil {
		return nil, err
	}
	for i := range out {
		h := &out[i]
		if h.Lat == nil || h.Lng == nil {
			continue
		}
		if hit, _ := matchZone(zones, LatLng{*h.Lat, *h.Lng}, b.ZoneToleranceM); hit != nil {
			fee := hit.Zone.Fee
			h.ZoneName, h.ZoneColor, h.Fee = hit.Zone.Name, hit.Zone.Color, &fee
		}
		if b.Lat != nil && b.Lng != nil {
			m := int(math.Round(metresBetween(LatLng{*b.Lat, *b.Lng}, LatLng{*h.Lat, *h.Lng})))
			h.StoreM = &m
		}
	}
	return out, nil
}

// deskDrops puts on the number's own addresses where a rider last handed
// the order over, when it was off the pin.
func (a *App) deskDrops(ctx context.Context, brandID int64, phone string, mine []AddressHint, keys []string) error {
	if phone == "" || len(mine) == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT addr_key(a.address_line), a.drop_lat, a.drop_lng FROM store_member_addresses a
		JOIN store_members m ON m.id = a.member_id
		WHERE m.brand_id=$1 AND m.phone=$2 AND a.drop_lat IS NOT NULL AND addr_key(a.address_line) = ANY($3)`, brandID, phone, keys)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var at LatLng
		if err := rows.Scan(&key, &at[0], &at[1]); err != nil {
			return err
		}
		for i := range mine {
			h := &mine[i]
			if keys[i] != key || h.Lat == nil || h.Lng == nil || h.DropLat != nil {
				continue
			}
			m := int(math.Round(metresBetween(LatLng{*h.Lat, *h.Lng}, at)))
			if m <= dropMatches {
				continue
			}
			lat, lng := at[0], at[1]
			h.DropLat, h.DropLng, h.DropM = &lat, &lng, &m
		}
	}
	return rows.Err()
}

// deskUses counts, for the store's own addresses offered (keys, "" for a
// place of the book, which has its own count), the orders the store took
// to each that were not turned down. A platform's order is not the store's,
// as deskAddresses leaves it out too (review d70f746 B01…-11).
func (a *App) deskUses(ctx context.Context, branchID int64, out []AddressHint, keys []string) error {
	ask := []string{}
	for _, k := range keys {
		if k != "" {
			ask = append(ask, k)
		}
	}
	if len(ask) == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT addr_key(address_line), count(*) FROM orders
		WHERE branch_id=$1 AND service_type='delivery' AND order_type <> 'platform' AND acceptance_status NOT IN ('rejected','cancelled')
			AND addr_key(address_line) = ANY($2) GROUP BY 1`, branchID, ask)
	if err != nil {
		return err
	}
	n := map[string]int{}
	for rows.Next() {
		var k string
		var c int
		if err := rows.Scan(&k, &c); err != nil {
			rows.Close()
			return err
		}
		n[k] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i, k := range keys {
		if k != "" {
			out[i].Uses = n[k]
		}
	}
	return nil
}
