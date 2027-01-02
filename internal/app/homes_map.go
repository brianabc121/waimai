package app

// 房屋 on a map and by its buildings (docs/HOMES_DESIGN.md FY8, FY75–FY78,
// §23.8): the channel's map, a condominium's or an office tower's homes on
// one point ("在租 8 套 · ₱22k–45k"), a house's in a circle of 500 m; a
// building's page with what is let and sold in it and the asking prices of
// each kind; what the same kind costs in the same building on a home's page
// (asking prices only, never what was paid); the two places a customer
// often goes (公司、学校) and how far each home is from them, in a straight
// line (no route is asked of anyone).
//
// A building is made from the name a lister gives (house_buildings): the
// same name, as normText reads it, within houseBuildingReachM of one in
// the same country is that one. The platform renames buildings and merges
// two names of one (FY76); a merged one points at the other, and its names
// keep finding it.

import (
	"context"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// houseMapCap: the homes a map shows at most; more, and it asks to come closer
	houseMapCap = 500
	// houseBuildingReachM: the same name this close is the same building
	houseBuildingReachM = 2000
	// houseSameMin: what the same kind costs shows from this many on (FY77)
	houseSameMin = 3
	// houseBuildingHomes: a building's page lists these of each deal at a time
	houseBuildingHomes = 60
)

// houseDealKinds: to rent, for sale, and shops and offices.
var houseDealKinds = []string{"rent", "sale", "biz"}

var (
	errHouseBuildingNotFound = Err(http.StatusNotFound, "HOUSE_BUILDING_NOT_FOUND", "no such building")
	errHousePlaceNotFound    = Err(http.StatusNotFound, "HOUSE_PLACE_NOT_FOUND", "no such place")
)

// ---- a part of the map ----

// houseBoxOK: south below north, west of east, at most about 250 km a side.
func houseBoxOK(b [4]float64) bool {
	s, w, n, e := b[0], b[1], b[2], b[3]
	return validLatLng(LatLng{s, w}) && validLatLng(LatLng{n, e}) && s < n && w < e && n-s <= 2.5 && e-w <= 2.5
}

// houseBoxSQL is the test that a home's shown point is in the box.
func houseBoxSQL(b [4]float64, arg func(any) string) string {
	return boxSQL(`h.shown_lat`, `h.shown_lng`, b, arg)
}

// boxSQL is the test that a point is in the box (south, west, north, east).
func boxSQL(lat, lng string, b [4]float64, arg func(any) string) string {
	f := func(x float64) string { return arg(x) + `::float8` }
	return ` AND ` + lat + ` BETWEEN ` + f(b[0]) + ` AND ` + f(b[2]) + ` AND ` + lng + ` BETWEEN ` + f(b[1]) + ` AND ` + f(b[3])
}

// HouseMapPin is a point of the channel's map (FY8): a building's homes as
// asked, the least and the most of their prices; or one home alone, the
// circle it is somewhere in (a house's real door is never shown).
type HouseMapPin struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	// a building's: its page, its name, how many homes
	Building string `json:"building,omitempty"`
	Name     string `json:"name,omitempty"`
	N        int    `json:"n"`
	// the least and the most asked; both 0 where some are asked by the month
	// and some to buy (a tower's shops to let and for sale)
	Min int64 `json:"min"`
	Max int64 `json:"max"`
	// one home's: its page; AreaM the circle's radius when it is a house's
	Code  string `json:"code,omitempty"`
	Title string `json:"title,omitempty"`
	AreaM int    `json:"area_m,omitempty"`
}

// HouseMap is the channel's map.
type HouseMap struct {
	Pins []HouseMapPin `json:"pins"`
	// Homes: how many are on it; Cut: there were more, and it asks to come closer
	Homes    int    `json:"homes"`
	Cut      bool   `json:"cut,omitempty"`
	Mode     string `json:"mode"`
	Currency string `json:"currency,omitempty"`
}

// HousesOnMap is the map of a query (FY8): what is out now with its
// filters, in the city's circle or the part of the map shown.
func (a *App) HousesOnMap(ctx context.Context, q HouseQuery) (*HouseMap, error) {
	q.Far = false
	s, err := a.houseSearch(ctx, &q, true)
	if err != nil {
		return nil, err
	}
	out := &HouseMap{Pins: []HouseMapPin{}, Mode: s.mode, Currency: s.currency}
	list := s.list
	if len(list) > houseMapCap {
		list, out.Cut = list[:houseMapCap], true
	}
	out.Homes = len(list)
	var ids []int64
	for _, h := range list {
		if h.buildingID != 0 && !slices.Contains(ids, h.buildingID) {
			ids = append(ids, h.buildingID)
		}
	}
	type spot struct {
		code, name string
		at         LatLng
	}
	spots := map[int64]spot{}
	if len(ids) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT id, code, name, lat, lng FROM house_buildings WHERE id = ANY($1)`, ids)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var b spot
			if err := rows.Scan(&id, &b.code, &b.name, &b.at[0], &b.at[1]); err != nil {
				return nil, err
			}
			spots[id] = b
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	at := map[int64]int{}
	monthly, mixed := map[int64]bool{}, map[int64]bool{}
	for _, h := range list {
		b, ok := spots[h.buildingID]
		if !ok {
			pin := HouseMapPin{Lat: h.shown[0], Lng: h.shown[1], N: 1, Min: h.Price, Max: h.Price, Code: h.Code, Title: h.Title}
			if h.Building == "" {
				pin.AreaM = houseCircleM
			}
			out.Pins = append(out.Pins, pin)
			continue
		}
		i, seen := at[h.buildingID]
		if !seen {
			at[h.buildingID] = len(out.Pins)
			monthly[h.buildingID] = houseMonthly(h.Deal, h.BizDeal)
			out.Pins = append(out.Pins, HouseMapPin{Lat: b.at[0], Lng: b.at[1], Building: b.code, Name: b.name, N: 1, Min: h.Price, Max: h.Price})
			continue
		}
		p := &out.Pins[i]
		p.N++
		// a month's rent and a whole price are no range of one thing (review
		// bea0966 B51b-3)
		if mixed[h.buildingID] || monthly[h.buildingID] != houseMonthly(h.Deal, h.BizDeal) {
			mixed[h.buildingID], p.Min, p.Max = true, 0, 0
			continue
		}
		p.Min, p.Max = min(p.Min, h.Price), max(p.Max, h.Price)
	}
	return out, nil
}

// ---- buildings ----

// houseBuildingSet puts a home in the building its lister named (FY75): the
// one of that name near it, else a new one; none when it names none.
func houseBuildingSet(ctx context.Context, tx pgx.Tx, id int64) error {
	var name, area, country string
	var plaza *int64
	var lat, lng float64
	var cur *int64
	if err := tx.QueryRow(ctx, `SELECT building, area, country_code, plaza_id, lat, lng, building_id FROM house_listings WHERE id=$1`, id).
		Scan(&name, &area, &country, &plaza, &lat, &lng, &cur); err != nil {
		return err
	}
	key := normText(name)
	if key == "" {
		if cur != nil {
			_, err := tx.Exec(ctx, `UPDATE house_listings SET building_id=NULL WHERE id=$1`, id)
			return err
		}
		return nil
	}
	// one at a time per name, so two homes of a new building make one
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house_building:' || $1 || ':' || $2))`, country, key); err != nil {
		return err
	}
	b, err := houseBuildingFind(ctx, tx, country, key, LatLng{lat, lng})
	if err != nil {
		return err
	}
	if b == 0 {
		code, err := newHouseBuildingCode(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO house_buildings (code, country_code, plaza_id, name, keys, area, lat, lng)
			VALUES ($1, $2, $3, $4, ARRAY[$5::text], $6, $7, $8) RETURNING id`, code, country, plaza, name, key, area, lat, lng).Scan(&b); err != nil {
			return err
		}
	}
	if cur != nil && *cur == b {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE house_listings SET building_id=$2 WHERE id=$1`, id, b)
	return err
}

// houseBuildingFind is the building a name near a point is (0 none): the
// nearest of that name within reach, followed to the one it was merged into.
func houseBuildingFind(ctx context.Context, q Querier, country, key string, at LatLng) (int64, error) {
	reach := float64(houseBuildingReachM) / 111320
	cos := math.Max(0.1, math.Cos(at[0]*math.Pi/180))
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM house_buildings WHERE country_code=$1 AND $2 = ANY(keys)
			AND lat BETWEEN $3::float8 - $5::float8 AND $3::float8 + $5::float8 AND lng BETWEEN $4::float8 - $6::float8 AND $4::float8 + $6::float8
		ORDER BY (lat - $3::float8) ^ 2 + ((lng - $4::float8) * $7::float8) ^ 2, id LIMIT 1`,
		country, key, at[0], at[1], reach, reach/cos, cos).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// held until the home is in it, so that it is not merged into another
	// meanwhile; read again after, for it may just have been (review bea0966
	// B51b-26: the home stayed in the one merged away)
	for range 8 {
		var into *int64
		if err := q.QueryRow(ctx, `SELECT merged_into FROM house_buildings WHERE id=$1 FOR SHARE`, id).Scan(&into); err != nil {
			return 0, err
		}
		if into == nil {
			break
		}
		id = *into
	}
	return id, nil
}

// houseBuildingRoot follows a building merged into another to the one it is now.
func houseBuildingRoot(ctx context.Context, q Querier, id int64) (int64, error) {
	for range 8 {
		var into *int64
		if err := q.QueryRow(ctx, `SELECT merged_into FROM house_buildings WHERE id=$1`, id).Scan(&into); err != nil {
			return 0, err
		}
		if into == nil {
			return id, nil
		}
		id = *into
	}
	return id, nil
}

func newHouseBuildingCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		c := strings.ToUpper(newGoCode())
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_buildings WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

// houseBuildingSweep puts homes not in a building yet in theirs (those of
// before buildings were, or of a lister's name changed outside the form).
func houseBuildingSweep(ctx context.Context, tx pgx.Tx) (int, error) {
	// a name of nothing but signs is no building's: such homes are passed by,
	// not read again every round in the way of the others (review bea0966
	// B51b-25)
	n := 0
	for last := int64(0); n < 200; {
		rows, err := tx.Query(ctx, `SELECT id, building FROM house_listings WHERE building_id IS NULL AND building <> '' AND status NOT IN ('removed', 'deleted')
			AND id > $1 ORDER BY id LIMIT 200`, last)
		if err != nil {
			return n, err
		}
		type row struct {
			id   int64
			name string
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			err := r.Scan(&x.id, &x.name)
			return x, err
		})
		if err != nil {
			return n, err
		}
		for _, x := range list {
			last = x.id
			if normText(x.name) == "" {
				continue
			}
			if err := houseBuildingSet(ctx, tx, x.id); err != nil {
				return n, err
			}
			n++
		}
		if len(list) < 200 {
			break
		}
	}
	return n, nil
}

// HouseRange is what one kind costs in a building (FY75, FY77): the homes
// of a deal, a kind and so many bedrooms out now, their least, most and
// middle asking price; the middle from houseSameMin on.
type HouseRange struct {
	Deal    string `json:"deal"`
	BizDeal string `json:"biz_deal,omitempty"`
	Kind    string `json:"kind"`
	Beds    int    `json:"beds"`
	N       int    `json:"n"`
	Min     int64  `json:"min"`
	Max     int64  `json:"max"`
	Median  int64  `json:"median,omitempty"`
}

// HouseBuildingNear is a building near another with homes out (FY75).
type HouseBuildingNear struct {
	Code string  `json:"code"`
	Name string  `json:"name"`
	Km   float64 `json:"km"`
	N    int     `json:"n"`
}

// HouseBuildingPage is a building's page, /homes/b/<code> (FY75).
type HouseBuildingPage struct {
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Alias   string  `json:"alias,omitempty"`
	Area    string  `json:"area,omitempty"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Country string  `json:"country"`
	PlazaID int64   `json:"plaza_id,omitempty"`
	City    string  `json:"city,omitempty"`
	// homes out now to rent, to sell, shops and offices
	Rent   int          `json:"rent"`
	Sale   int          `json:"sale"`
	Biz    int          `json:"biz"`
	Ranges []HouseRange `json:"ranges"`
	// Homes: the first of each deal (houseBuildingHomes); More: the deals with more
	Homes []*HouseCard        `json:"homes"`
	More  []string            `json:"more"`
	Near  []HouseBuildingNear `json:"near"`
	// Moved: the building it was merged into, whose page this is now
	Moved    string `json:"moved,omitempty"`
	Currency string `json:"currency,omitempty"`
	Mode     string `json:"mode"`
}

type houseBuildingRow struct {
	id                          int64
	code, name, alias, area, cc string
	plaza                       *int64
	at                          LatLng
	into                        *int64
}

func loadHouseBuilding(ctx context.Context, q Querier, where string, arg any) (*houseBuildingRow, error) {
	b := &houseBuildingRow{}
	err := q.QueryRow(ctx, `SELECT id, code, name, alias, area, country_code, plaza_id, lat, lng, merged_into FROM house_buildings WHERE `+where, arg).
		Scan(&b.id, &b.code, &b.name, &b.alias, &b.area, &b.cc, &b.plaza, &b.at[0], &b.at[1], &b.into)
	if isNoRows(err) {
		return nil, errHouseBuildingNotFound
	}
	return b, err
}

// HouseBuildingOf reads a building's page for a reader (0 none signed in):
// one merged says where it is now.
func (a *App) HouseBuildingOf(ctx context.Context, code string, viewer int64, lang string) (*HouseBuildingPage, error) {
	return a.houseBuildingOf(ctx, code, viewer, lang, "")
}

// houseBuildingOf counts and prices only the homes that meet more too: the
// page given to search engines leaves out those it may not list (homes_seo.go).
func (a *App) houseBuildingOf(ctx context.Context, code string, viewer int64, lang, more string) (*HouseBuildingPage, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !houseCodeOK(code) {
		return nil, errHouseBuildingNotFound
	}
	b, err := loadHouseBuilding(ctx, a.DB, `code=$1`, code)
	if err != nil {
		return nil, err
	}
	if b.into != nil {
		root, err := houseBuildingRoot(ctx, a.DB, b.id)
		if err != nil {
			return nil, err
		}
		var to string
		if err := a.DB.QueryRow(ctx, `SELECT code FROM house_buildings WHERE id=$1`, root).Scan(&to); err != nil {
			return nil, err
		}
		return &HouseBuildingPage{Code: code, Moved: to, Ranges: []HouseRange{}, Homes: []*HouseCard{}, More: []string{}, Near: []HouseBuildingNear{}}, nil
	}
	c, err := houseCountry(ctx, a.DB, b.cc)
	if err != nil {
		return nil, err
	}
	if c.Mode == "off" {
		return nil, errHouseBuildingNotFound
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &HouseBuildingPage{Code: b.code, Name: b.name, Alias: b.alias, Area: b.area, Lat: b.at[0], Lng: b.at[1], Country: b.cc,
		Currency: c.Currency, Mode: c.Mode, Ranges: []HouseRange{}, Near: []HouseBuildingNear{}}
	if b.plaza != nil {
		out.PlazaID = *b.plaza
		if p, err := loadPlaza(ctx, a.DB, *b.plaza); err == nil {
			out.City = coalesceStr(p.Names[lang], p.Name)
		}
	}
	out.Homes, out.More = []*HouseCard{}, []string{}
	for _, deal := range houseDealKinds {
		list, rest, err := buildingHomes(ctx, a.DB, r, b.id, viewer, deal, more, 0)
		if err != nil {
			return nil, err
		}
		out.Homes = append(out.Homes, list...)
		if rest {
			out.More = append(out.More, deal)
		}
	}
	if out.Ranges, err = houseRanges(ctx, a.DB, r, b.id, "", "", "", -1, more); err != nil {
		return nil, err
	}
	for _, g := range out.Ranges {
		switch g.Deal {
		case "rent":
			out.Rent += g.N
		case "sale":
			out.Sale += g.N
		default:
			out.Biz += g.N
		}
	}
	// the buildings around (5 km) with homes out, nearest first
	reach := 5.0 / 111.32
	cos := math.Max(0.1, math.Cos(b.at[0]*math.Pi/180))
	rows, err := a.DB.Query(ctx, `SELECT b.code, b.name, b.lat, b.lng, count(*) FROM house_buildings b JOIN house_listings h ON h.building_id = b.id
		WHERE `+houseLiveSQL+more+` AND h.phase IN ('open', 'talking') AND b.id <> $3 AND b.merged_into IS NULL AND b.country_code = $4
			AND b.lat BETWEEN $5::float8 - $7::float8 AND $5::float8 + $7::float8 AND b.lng BETWEEN $6::float8 - $8::float8 AND $6::float8 + $8::float8
		GROUP BY b.id ORDER BY (b.lat - $5::float8) ^ 2 + ((b.lng - $6::float8) * $9::float8) ^ 2 LIMIT 6`,
		viewer, r.DoneDays, b.id, b.cc, b.at[0], b.at[1], reach, reach/cos, cos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n HouseBuildingNear
		var at LatLng
		if err := rows.Scan(&n.Code, &n.Name, &at[0], &at[1], &n.N); err != nil {
			return nil, err
		}
		n.Km = shownKm(b.at, at[0], at[1])
		out.Near = append(out.Near, n)
	}
	return out, rows.Err()
}

// buildingHomes are a page of a building's homes of one deal, those still
// out first, and whether there are more.
func buildingHomes(ctx context.Context, q Querier, r HouseRules, building, viewer int64, deal, more string, offset int) ([]*HouseCard, bool, error) {
	rows, err := q.Query(ctx, `SELECT `+houseCardCols+` FROM house_listings h WHERE `+houseLiveSQL+more+` AND h.building_id = $3 AND h.deal = $4
		ORDER BY h.phase = 'done', coalesce(h.first_published_at, h.created_at) DESC, h.id DESC LIMIT $5 OFFSET $6`,
		viewer, r.DoneDays, building, deal, houseBuildingHomes+1, max(offset, 0))
	if err != nil {
		return nil, false, err
	}
	list, err := pgx.CollectRows(rows, scanHouseCard)
	if err != nil {
		return nil, false, err
	}
	rest := len(list) > houseBuildingHomes
	if rest {
		list = list[:houseBuildingHomes]
	}
	return list, rest, dressHouses(ctx, q, viewer, list)
}

// HouseBuildingHomes are more of a building's homes of a deal, after offset.
func (a *App) HouseBuildingHomes(ctx context.Context, code string, viewer int64, deal string, offset int) ([]*HouseCard, bool, error) {
	if !slices.Contains(houseDealKinds, deal) {
		return nil, false, ErrValidation("rent, sale or biz")
	}
	b, err := loadHouseBuilding(ctx, a.DB, `code=$1 AND merged_into IS NULL`, strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return nil, false, err
	}
	c, err := houseCountry(ctx, a.DB, b.cc)
	if err != nil {
		return nil, false, err
	}
	if c.Mode == "off" {
		return nil, false, errHouseBuildingNotFound
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, false, err
	}
	list, more, err := buildingHomes(ctx, a.DB, r, b.id, viewer, deal, "", offset)
	if list == nil {
		list = []*HouseCard{}
	}
	return list, more, err
}

// houseRanges is what each kind costs in a building (FY75): of the homes out
// now (not those rented lately); only one deal (a shop's to let, for sale or
// handed over apart, review bea0966 B51b-3), kind and bedrooms when
// given (FY77; beds -1 any); more narrows them (houseBuildingOf).
func houseRanges(ctx context.Context, q Querier, r HouseRules, building int64, deal, biz, kind string, beds int, more string) ([]HouseRange, error) {
	rows, err := q.Query(ctx, `SELECT h.deal, h.biz_deal, h.kind, h.beds, h.price FROM house_listings h WHERE `+houseLiveSQL+more+` AND h.phase IN ('open', 'talking')
			AND h.building_id = $3 AND ($4 = '' OR h.deal = $4 AND h.biz_deal = $7) AND ($5 = '' OR h.kind = $5) AND ($6::int < 0 OR h.beds = $6::int)
		ORDER BY h.deal, h.biz_deal, h.kind, h.beds, h.price`, int64(0), r.DoneDays, building, deal, kind, beds, biz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HouseRange{}
	var prices []int64
	done := func() {
		if len(out) == 0 {
			return
		}
		g := &out[len(out)-1]
		g.N, g.Min, g.Max = len(prices), prices[0], prices[len(prices)-1]
		if g.N >= houseSameMin {
			g.Median = medianOf(prices)
		}
	}
	for rows.Next() {
		var g HouseRange
		var price int64
		if err := rows.Scan(&g.Deal, &g.BizDeal, &g.Kind, &g.Beds, &price); err != nil {
			return nil, err
		}
		if l := len(out); l == 0 || out[l-1].Deal != g.Deal || out[l-1].BizDeal != g.BizDeal || out[l-1].Kind != g.Kind || out[l-1].Beds != g.Beds {
			done()
			out = append(out, g)
			prices = prices[:0]
		}
		prices = append(prices, price)
	}
	done()
	return out, rows.Err()
}

// medianOf is the middle of prices in order: of an even count, the mean of
// the two in the middle (rounded down).
func medianOf(sorted []int64) int64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// HouseSame is what the same kind costs in a home's building (FY77): out
// now, the same deal, kind and bedrooms, this one counted; asking prices,
// not what was paid. Shown from houseSameMin homes on.
type HouseSame struct {
	N      int   `json:"n"`
	Min    int64 `json:"min"`
	Max    int64 `json:"max"`
	Median int64 `json:"median"`
}

func houseSameOf(ctx context.Context, q Querier, r HouseRules, c *HouseCard) (*HouseSame, error) {
	if c.buildingID == 0 {
		return nil, nil
	}
	g, err := houseRanges(ctx, q, r, c.buildingID, c.Deal, c.BizDeal, c.Kind, c.Beds, "")
	if err != nil || len(g) == 0 || g[0].N < houseSameMin {
		return nil, err
	}
	return &HouseSame{N: g[0].N, Min: g[0].Min, Max: g[0].Max, Median: g[0].Median}, nil
}

// ---- the platform's buildings (FY76) ----

// AdminHouseBuilding is a building in the platform's list.
type AdminHouseBuilding struct {
	ID      int64     `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Alias   string    `json:"alias"`
	Area    string    `json:"area"`
	Country string    `json:"country"`
	Lat     float64   `json:"lat"`
	Lng     float64   `json:"lng"`
	Homes   int       `json:"homes"`
	Live    int       `json:"live"`
	Merged  string    `json:"merged_into,omitempty"`
	At      time.Time `json:"created_at"`
}

// AdminHouseBuildings lists the buildings, those with the most homes first;
// q finds a name, an alias or a code; merged ones only when asked for.
func (a *App) AdminHouseBuildings(ctx context.Context, q, country string, merged bool, offset int) ([]AdminHouseBuilding, bool, error) {
	if offset < 0 || offset > 5000 {
		return nil, false, ErrValidation("offset out of range")
	}
	like := "%" + strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(q), "%", ""), "_", "") + "%"
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.code, b.name, b.alias, b.area, b.country_code, b.lat, b.lng,
			(SELECT count(*) FROM house_listings h WHERE h.building_id = b.id AND h.status NOT IN ('removed', 'deleted')),
			(SELECT count(*) FROM house_listings h WHERE h.building_id = b.id AND h.status = 'published' AND h.phase IN ('open', 'talking')),
			coalesce((SELECT m.code FROM house_buildings m WHERE m.id = b.merged_into), ''), b.created_at
		FROM house_buildings b
		WHERE ($1 = '%%' OR b.name ILIKE $1 OR b.alias ILIKE $1 OR b.code = upper($2)) AND ($3 = '' OR b.country_code = $3) AND ($4 OR b.merged_into IS NULL)
		ORDER BY 10 DESC, 9 DESC, b.id DESC OFFSET $5 LIMIT 51`, like, strings.TrimSpace(q), strings.ToUpper(country), merged, offset)
	if err != nil {
		return nil, false, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminHouseBuilding, error) {
		var b AdminHouseBuilding
		err := r.Scan(&b.ID, &b.Code, &b.Name, &b.Alias, &b.Area, &b.Country, &b.Lat, &b.Lng, &b.Homes, &b.Live, &b.Merged, &b.At)
		return b, err
	})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	return out, more, nil
}

// HouseBuildingIn is the platform's name of a building and its other name.
type HouseBuildingIn struct {
	Name  string `json:"name"`
	Alias string `json:"alias"`
}

// SaveHouseBuilding renames a building: its old names keep finding it.
func (a *App) SaveHouseBuilding(ctx context.Context, actor AdminActor, id int64, in HouseBuildingIn) error {
	in.Name, in.Alias = strings.TrimSpace(in.Name), strings.TrimSpace(in.Alias)
	switch {
	case in.Name == "" || runes(in.Name) > 80 || runes(in.Alias) > 80:
		return ErrValidation("a name of 1–80 characters, another of up to 80")
	case normText(in.Name) == "":
		return ErrValidation("the name needs letters or numbers")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		keys := []string{normText(in.Name)}
		if k := normText(in.Alias); k != "" {
			keys = append(keys, k)
		}
		tag, err := tx.Exec(ctx, `UPDATE house_buildings SET name=$2, alias=$3,
				keys = keys || ARRAY(SELECT k FROM unnest($4::text[]) k WHERE NOT k = ANY(keys))
			WHERE id=$1 AND merged_into IS NULL`, id, in.Name, in.Alias, keys)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errHouseBuildingNotFound
		}
		return adminAudit(ctx, tx, actor, "community.house_building", "house_building", id, map[string]any{"name": in.Name, "alias": in.Alias})
	})
}

// MergeHouseBuilding makes one building of two names of it (FY76): the homes
// of id go to into, id points at it and its page leads there.
func (a *App) MergeHouseBuilding(ctx context.Context, actor AdminActor, id, into int64) error {
	if id == into {
		return ErrValidation("a building is not merged into itself")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var from, to *houseBuildingRow
		var err error
		// in the order of their ids, so two merges at once wait for each other
		for _, x := range []int64{min(id, into), max(id, into)} {
			b, err := loadHouseBuilding(ctx, tx, `id=$1 FOR UPDATE`, x)
			if err != nil {
				return err
			}
			if x == id {
				from = b
			} else {
				to = b
			}
		}
		switch {
		case from.into != nil || to.into != nil:
			return ErrD(http.StatusConflict, "HOUSE_BUILDING_MERGED", "one of them is merged already", nil)
		case from.cc != to.cc:
			return ErrValidation("buildings of two countries are not one")
		case metresBetween(from.at, to.at) > 5000:
			return ErrValidation("buildings more than 5 km apart are not one")
		}
		if _, err = tx.Exec(ctx, `UPDATE house_listings SET building_id=$2 WHERE building_id=$1`, id, into); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE house_buildings SET merged_into=$2, merged_at=now() WHERE id=$1`, id, into); err != nil {
			return err
		}
		// those merged into it before follow it (one step, not a chain)
		if _, err = tx.Exec(ctx, `UPDATE house_buildings SET merged_into=$2 WHERE merged_into=$1`, id, into); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.house_building_merge", "house_building", id, map[string]any{"into": into, "from": from.code, "to": to.code})
	})
}

// ---- the places one often goes (FY78) ----

// HousePlace is a place a customer often goes: 公司, 学校, or one they name.
type HousePlace struct {
	Slot  int     `json:"slot"`
	Label string  `json:"label"`
	Name  string  `json:"name,omitempty"`
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
}

// HousePlaceKm is how far a home is from a place one often goes, in a
// straight line (FY78).
type HousePlaceKm struct {
	Slot  int     `json:"slot"`
	Label string  `json:"label"`
	Name  string  `json:"name,omitempty"`
	Km    float64 `json:"km"`
}

// HousePlaceIn is a place to keep.
type HousePlaceIn struct {
	Label string  `json:"label"`
	Name  string  `json:"name"`
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
}

func housePlaceOf(ctx context.Context, q Querier, customerID int64, slot int) (*HousePlace, error) {
	p := &HousePlace{Slot: slot}
	err := q.QueryRow(ctx, `SELECT label, name, lat, lng FROM house_places WHERE customer_id=$1 AND slot=$2`, customerID, slot).
		Scan(&p.Label, &p.Name, &p.Lat, &p.Lng)
	if isNoRows(err) {
		return nil, nil
	}
	return p, err
}

// HousePlaces are the places a customer keeps.
func (a *App) HousePlaces(ctx context.Context, customerID int64) ([]HousePlace, error) {
	rows, err := a.DB.Query(ctx, `SELECT slot, label, name, lat, lng FROM house_places WHERE customer_id=$1 ORDER BY slot`, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (HousePlace, error) {
		var p HousePlace
		err := r.Scan(&p.Slot, &p.Label, &p.Name, &p.Lat, &p.Lng)
		return p, err
	})
}

// SaveHousePlace keeps one of the two places (slot 1 or 2).
func (a *App) SaveHousePlace(ctx context.Context, customerID int64, slot int, in HousePlaceIn) (*HousePlace, error) {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case slot != 1 && slot != 2:
		return nil, errHousePlaceNotFound
	case !slices.Contains([]string{"work", "school", "other"}, in.Label):
		return nil, ErrValidation("say what the place is: work, school or other")
	case runes(in.Name) > 20:
		return nil, ErrValidation("a name of up to 20 characters")
	case in.Label == "other" && in.Name == "":
		return nil, ErrValidation("name the place")
	case !validLatLng(LatLng{in.Lat, in.Lng}) || in.Lat == 0 && in.Lng == 0:
		return nil, ErrValidation("pick the place on the map")
	}
	if in.Label != "other" {
		in.Name = ""
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO house_places (customer_id, slot, label, name, lat, lng) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (customer_id, slot) DO UPDATE SET label=excluded.label, name=excluded.name, lat=excluded.lat, lng=excluded.lng, updated_at=now()`,
		customerID, slot, in.Label, in.Name, in.Lat, in.Lng)
	if err != nil {
		return nil, err
	}
	return &HousePlace{Slot: slot, Label: in.Label, Name: in.Name, Lat: in.Lat, Lng: in.Lng}, nil
}

// DropHousePlace forgets one.
func (a *App) DropHousePlace(ctx context.Context, customerID int64, slot int) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM house_places WHERE customer_id=$1 AND slot=$2`, customerID, slot)
	if err == nil && tag.RowsAffected() == 0 {
		return errHousePlaceNotFound
	}
	return err
}

// housePlacesKm are how far a home's shown point is from each place a
// reader keeps (none for one not signed in).
func housePlacesKm(ctx context.Context, q Querier, viewer int64, c *HouseCard) ([]HousePlaceKm, error) {
	if viewer == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `SELECT slot, label, name, lat, lng FROM house_places WHERE customer_id=$1 ORDER BY slot`, viewer)
	if err != nil {
		return nil, err
	}
	places, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HousePlace, error) {
		var p HousePlace
		err := r.Scan(&p.Slot, &p.Label, &p.Name, &p.Lat, &p.Lng)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	var out []HousePlaceKm
	for _, p := range places {
		out = append(out, HousePlaceKm{Slot: p.Slot, Label: p.Label, Name: p.Name, Km: shownKm(LatLng{p.Lat, p.Lng}, c.shown[0], c.shown[1])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slot < out[j].Slot })
	return out, nil
}
