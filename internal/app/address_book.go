package app

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// The platform's address book (docs/ADDRESS_BOOK_DESIGN.md). Every address
// staff deliver to with a pin goes in, once per region (country, province,
// city of the store); the order desk offers these first while staff type an
// address. Two addresses are the same when addr_key (a SQL function, see
// migration 00051) says so: NFKC, lower case, no spaces or punctuation.
// Matching uses PostgreSQL's pg_trgm, not a separate search server.

// AddrRegion is where an address is, as the store's own region is written.
type AddrRegion struct {
	CountryCode string `json:"country_code"`
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
}

func branchRegion(b *Branch) AddrRegion {
	return AddrRegion{CountryCode: b.CountryCode, Country: b.Country, Province: b.Province, City: b.City}
}

type BookAddress struct {
	ID int64 `json:"id"`
	AddrRegion
	Line string `json:"line"`
	// PlaceName: the leading part of Line that names the place; PlaceID: Google's id of it.
	PlaceName  string    `json:"place_name"`
	PlaceID    string    `json:"place_id"`
	Lat        float64   `json:"lat"`
	Lng        float64   `json:"lng"`
	Source     string    `json:"source"`
	BranchID   *int64    `json:"branch_id"`
	BranchName string    `json:"branch_name"`
	Uses       int       `json:"uses"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	// Customers: how many different customers had an order delivered here.
	Customers int `json:"customers"`
	// GoogleAt: when somebody last chose it; Google's part is offered for 30 days after (Q15).
	GoogleAt *time.Time `json:"google_at"`
	// Held: reported by three customers, not offered until the platform checked it.
	Held bool `json:"held"`
	// Reports: customers' reports not checked yet.
	Reports int `json:"reports"`
	// Public: what customers are offered (see publicBook).
	Public bool `json:"public"`
	// Building: the building of a compound the entry is ("5棟"), '' for the compound
	// itself; PinFrom "compound": its pin is still the compound's (section 20).
	Building string `json:"building"`
	PinFrom  string `json:"pin_from"`
	key      string
}

const bookCols = `a.id, a.country_code, a.country, a.province, a.city, a.line, a.lat, a.lng, a.source, a.branch_id,
	COALESCE(b.name, ''), a.uses, a.created_at, a.updated_at, a.last_used_at, a.line_key, a.place_name, a.place_id,
	a.customers, a.google_at, a.held,
	(SELECT count(*) FROM address_book_reports r WHERE r.book_id = a.id AND r.status = 'open')::int, ` + publicBook + `,
	a.building, a.pin_from`

func scanBook(row interface{ Scan(...any) error }) (*BookAddress, error) {
	x := &BookAddress{}
	err := row.Scan(&x.ID, &x.CountryCode, &x.Country, &x.Province, &x.City, &x.Line, &x.Lat, &x.Lng, &x.Source,
		&x.BranchID, &x.BranchName, &x.Uses, &x.CreatedAt, &x.UpdatedAt, &x.LastUsedAt, &x.key, &x.PlaceName, &x.PlaceID,
		&x.Customers, &x.GoogleAt, &x.Held, &x.Reports, &x.Public, &x.Building, &x.PinFrom)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return x, err
}

// bookUse is one delivery to an address, to be counted in the book.
type bookUse struct {
	Line, PlaceName, PlaceID string
	// Unit: the order's unit; never kept, only taken off the line (dropUnit).
	// A building said in it ("5栋1525室") is the address's (section 20).
	Unit string
	// PinSource: who put the order's pin where it is (PinSources); "compound"
	// when it is the compound's, for a building of it.
	PinSource string
	Lat, Lng  *float64
	// Source: "staff" (a staff order, when it is placed) or "customer" (a
	// customer's own order, once it was delivered).
	Source string
	// CustomerID: the customer whose order it was (0 for staff orders).
	CustomerID int64
}

// rememberAddress puts an address staff delivered to into the book, or counts
// one more use of the one already there.
func rememberAddress(ctx context.Context, q Querier, b *Branch, line, unit, placeName, placeID, pin string, lat, lng *float64) error {
	return remember(ctx, q, b, bookUse{Line: line, Unit: unit, PlaceName: placeName, PlaceID: placeID, PinSource: pin, Lat: lat, Lng: lng,
		Source: "staff"})
}

// dropUnit takes the unit off either end of an address line before it goes
// into the book (docs/ADDRESS_UNIT_DESIGN.md section 7): "4001 Trump Tower"
// with the unit 4001 is the place "Trump Tower". Only words of the unit
// itself, with digits enough not to be a building's own number ("Avida
// Tower 2" with unit 2 stays): two at the start, three at the end, as the
// desk reads a unit. A Chinese unit, with its own mark ("地下室3楼", "3楼301",
// "A座1201"), goes from either end too, also written onto the address with no
// space ("福原街65号地下室3楼", section 14). The desk sends the line without its
// unit already; this is for a unit typed in both boxes, or sent by anything else.
func dropUnit(line, unit string) string {
	norm := func(w string) string { return strings.ToLower(strings.Trim(w, ".,;:()，；")) }
	of := map[string]bool{}
	for _, w := range strings.Fields(unit) {
		if n := norm(w); n != "" {
			of[n] = true
		}
	}
	if len(of) == 0 {
		return line
	}
	digits := func(w string) int {
		n := 0
		for _, r := range w {
			if unicode.IsDigit(r) {
				n++
			}
		}
		return n
	}
	sep := func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",;，；、", r) }
	words := strings.FieldsFunc(line, sep)
	out := strings.TrimFunc(line, sep)
	// a run of the unit's words at the start ("4001", "Unit 4001"), with the number in it
	n, num := 0, false
	for n < len(words) && of[norm(words[n])] {
		num = num || digits(words[n]) >= 2 || cnUnitMark(words[n])
		n++
	}
	if n > 0 && num && n < len(words) {
		for i := 0; i < n; i++ {
			out = strings.TrimLeftFunc(strings.TrimPrefix(out, words[i]), sep)
		}
		words = words[n:]
	}
	if k := len(words) - 1; k > 0 && of[norm(words[k])] && (digits(words[k]) >= 3 || cnUnitMark(words[k])) {
		out = strings.TrimRightFunc(strings.TrimSuffix(out, words[k]), sep)
	}
	// a Chinese unit written onto the address: "福原街65号地下室3楼", "国贸大厦B1"
	if u := strings.Join(strings.Fields(unit), ""); u != "" {
		if rest, ok := cutGlued(out, u, false); ok {
			out = strings.TrimRightFunc(rest, sep)
		} else if rest, ok := cutGlued(out, u, true); ok {
			out = strings.TrimLeftFunc(rest, sep)
		}
	}
	if !strings.ContainsFunc(out, unicode.IsLetter) {
		return line
	}
	return out
}

// sepRun: separators one after another, with nothing between them but spaces
var sepRun = regexp.MustCompile(`\s*([,;:|/·•…、，；：])(?:\s*[,;:|/·•…、，；：])+\s*`)

// sepEnds: separators at either end of a line
var sepEnds = regexp.MustCompile(`^[\s,;:|/·•…、，；：]+|[\s,;:|/·•…、，；：]+$`)

// cleanLine: an address line with separators left over where something was
// taken out of it ("杭州市拱墅区 : : 松雪街41号", a unit taken from between two
// of its parts; docs/ADDRESS_UNIT_DESIGN.md section 19) keeps one of them, and
// none at its ends. The desk sends the line clean already; this is for a line
// sent by anything else. "12/3", "5-1-302", "#12" stay as they are.
func cleanLine(s string) string {
	s = sepRun.ReplaceAllStringFunc(s, func(run string) string {
		sep := sepRun.FindStringSubmatch(run)[1]
		switch sep {
		case ",", ";", ":":
			return sep + " "
		case "、", "，", "；", "：":
			return sep
		}
		return " " + sep + " "
	})
	return sepEnds.ReplaceAllString(s, "")
}

// dashedUnit: building, unit and room written with dashes ("5-1-302", "1-302")
var dashedUnit = regexp.MustCompile(`^\d{1,3}(?:-\d{1,3})?-\d{2,5}$`)

// cnUnitMark: a unit word with a Chinese mark of a floor, a room or a unit of
// a building. A building ("5栋", "A座") is not one: it is the address's (section 20).
func cnUnitMark(w string) bool {
	return strings.ContainsAny(w, "楼层室房樓層元铺舖床") || strings.Contains(w, "地下")
}

// cutGlued takes the unit u (no spaces) off the end of s (its start, when
// front), the two written together with no space, spaces inside s skipped:
// "福原街65号地下室3楼" less "地下室3楼". Only a unit with a Chinese mark, or
// one with a letter or dashes glued to Chinese ("国贸大厦B1", "万科城5-1-302"):
// never "人民路12号" less "12号", a street's house number.
func cutGlued(s, u string, front bool) (string, bool) {
	rs, ur := []rune(s), []rune(strings.ToLower(u))
	at := func(i int) rune { return unicode.ToLower(rs[i]) }
	i, j, step := len(rs)-1, len(ur)-1, -1
	if front {
		i, j, step = 0, 0, 1
	}
	for j >= 0 && j < len(ur) {
		if i < 0 || i >= len(rs) {
			return s, false
		}
		if unicode.IsSpace(rs[i]) {
			i += step
			continue
		}
		if at(i) != ur[j] {
			return s, false
		}
		i += step
		j += step
	}
	// i is now the rune next to the unit, in what is left
	var next rune
	var rest string
	if front {
		if i >= len(rs) {
			return s, false
		}
		next, rest = rs[i], string(rs[i:])
	} else {
		if i < 0 {
			return s, false
		}
		next, rest = rs[i], string(rs[:i+1])
	}
	han := unicode.Is(unicode.Han, next)
	letter := strings.ContainsFunc(u, func(r rune) bool { return r < 128 && unicode.IsLetter(r) }) || dashedUnit.MatchString(u)
	if !cnUnitMark(u) && !(han && letter) {
		return s, false
	}
	// a word cut in two is not a unit: "Tower 2905" less "905"
	if !han && !unicode.IsSpace(next) && !strings.ContainsRune(",;，；、", next) {
		return s, false
	}
	return rest, true
}

// remember puts an address delivered to into the book, or counts one more
// use of the one already there. Without a pin there is nothing to keep. Only
// the place goes in: its name, its street, the pin, Google's id; never the
// unit, the contact, a note or a photo (docs/ADDRESS_PICK_DESIGN.md 10.2).
//
// A place Google knows (placeID) is one entry in its region however its line
// is written: "Trump Tower, Kalayaan Ave" and "Trump Tower at Century City,
// Kalayaan Ave cor. Salamanca St" chosen from two suggestions are one place.
// An entry already there keeps its name and its pin; one written before
// places were kept takes the name and id of the first order that brings them.
// Every use renews google_at: somebody chose the place again (Q15).
//
// A building of a compound (section 20, in the line or said in the unit:
// "5栋1525室") is an entry of its own, beside the compound's: its pin is where
// the building is. One whose pin is still the compound's (PinSource
// "compound": a place without the building was chosen for it) is kept so,
// and the first rider who hands an order over there puts it right (dropPin).
func remember(ctx context.Context, q Querier, b *Branch, u bookUse) error {
	unitBld, inUnit := findBuilding(u.Unit)
	// a building cut with the unit ("A座1201" typed in both boxes) comes back from the unit below
	u.Line = cleanLine(dropUnit(u.Line, u.Unit))
	if u.Lat == nil || u.Lng == nil || strings.TrimSpace(u.Line) == "" {
		return nil
	}
	bld, ok := findBuilding(u.Line)
	if !ok && inUnit {
		u.Line = joinBuilding(u.Line, unitBld.Text)
		bld, ok = findBuilding(u.Line)
	}
	bText, bKey := "", ""
	if ok {
		bText, bKey = bld.Text, buildingKey(bld.Text)
	}
	compound := ok && u.PinSource == "compound"
	r := branchRegion(b)
	var id int64
	if u.PlaceID != "" {
		err := q.QueryRow(ctx, `UPDATE address_book SET uses = uses + 1, last_used_at = now(), google_at = now()
			WHERE id = (SELECT id FROM address_book WHERE country_code=$1 AND province=$2 AND city=$3 AND place_id=$4
				AND building_key=$5 ORDER BY id LIMIT 1) RETURNING id`, r.CountryCode, r.Province, r.City, u.PlaceID, bKey).Scan(&id)
		if err != nil && !isNoRows(err) {
			return wrap("remember place", err)
		}
	}
	if id == 0 {
		err := q.QueryRow(ctx, `INSERT INTO address_book (country_code, country, province, city, line, lat, lng, source, branch_id,
				place_name, place_id, google_at, building, building_key, pin_from)
			SELECT $1, $2, $3, $4, left(addr_line($5), 300), $6, $7, $11, $8, $9, $10, now(),
				CASE WHEN $13 = '' THEN '' ELSE addr_line($12) END, $13, CASE WHEN $14 THEN 'compound' ELSE '' END
			WHERE addr_key($5) <> ''
			ON CONFLICT (country_code, province, city, base_key, building_key) DO UPDATE SET uses = address_book.uses + 1, last_used_at = now(),
				google_at = now(),
				place_name = CASE WHEN address_book.place_name = '' THEN EXCLUDED.place_name ELSE address_book.place_name END,
				place_id = CASE WHEN address_book.place_id = '' THEN EXCLUDED.place_id ELSE address_book.place_id END
			RETURNING id`,
			r.CountryCode, r.Country, r.Province, r.City, u.Line, *u.Lat, *u.Lng, b.ID, u.PlaceName, u.PlaceID, u.Source,
			bText, bKey, compound).Scan(&id)
		if isNoRows(err) {
			return nil // the line says nothing once spaces and punctuation are gone
		}
		if err != nil {
			return wrap("remember address", err)
		}
	}
	if u.CustomerID == 0 {
		return nil
	}
	tag, err := q.Exec(ctx, `INSERT INTO address_book_customers (book_id, customer_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		id, u.CustomerID)
	if err != nil {
		return wrap("remember customer", err)
	}
	if tag.RowsAffected() > 0 {
		_, err = q.Exec(ctx, `UPDATE address_book SET customers = customers + 1 WHERE id=$1`, id)
	}
	return wrap("count customer", err)
}

// rememberDelivered puts the place of a customer's own delivery order into
// the book once it was delivered (Q3): an address only saved, or an order
// cancelled or refused, never goes in, which keeps out places made up. Staff
// orders went in when they were placed.
func rememberDelivered(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var u bookUse
	var branchID int64
	err := tx.QueryRow(ctx, `SELECT branch_id, customer_id, address_line, address_unit, place_name, place_id, dest_lat, dest_lng FROM orders
		WHERE id=$1 AND channel='web' AND service_type='delivery' AND customer_id IS NOT NULL AND dest_lat IS NOT NULL`,
		orderID).Scan(&branchID, &u.CustomerID, &u.Line, &u.Unit, &u.PlaceName, &u.PlaceID, &u.Lat, &u.Lng)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return wrap("delivered place", err)
	}
	b, err := branchByIDTx(ctx, tx, branchID)
	if err != nil {
		return err
	}
	u.Source = "customer"
	return remember(ctx, tx, b, u)
}

// searchTerms splits what was typed into words; each must appear in the address.
func searchTerms(q string) []string {
	out := strings.FieldsFunc(q, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// bookMatch is the WHERE part that finds q ($n) in the book: every word of it
// somewhere in the address, or (for a typo) close enough by trigrams.
func bookMatch(n string) string { return bookMatchOn("a.line_key", n) }

// bookMatchOn is bookMatch on another key: a.base_key, the compound without
// its building (section 20).
func bookMatchOn(col, n string) string {
	return `(NOT EXISTS (SELECT 1 FROM unnest(` + n + `::text[]) t WHERE ` + col + ` NOT LIKE '%' || addr_key(t) || '%')
		OR (length(addr_key(array_to_string(` + n + `::text[], ''))) >= 4 AND addr_key(array_to_string(` + n + `::text[], '')) <% ` + col + `))`
}

// bookScope says which part of the book a search reads: one region (a
// store's), or the surroundings of a point when no store is known; and
// whether only what customers may see.
type bookScope struct {
	Region *AddrRegion
	Near   *LatLng
	Public bool
}

// publicBook is the part of the book customers are offered
// (docs/ADDRESS_PICK_DESIGN.md 10.3): entries the platform wrote or imported
// itself; places Google knows by name; and a spot with no Google id (most
// likely one family's house) only once two different customers had orders
// delivered there. A line staff typed by hand for one customer (it may say a
// house or a unit) stays with staff. What came from Google is offered for 30
// days after somebody last chose it, not longer (Q15); and nothing three
// customers reported until the platform checked it.
//
// A building whose pin is still the compound's is not offered to customers:
// it would show the building where it is not (section 20).
const publicBook = `(NOT a.held AND a.pin_from = '' AND (a.source IN ('admin', 'import')
	OR (a.google_at > now() - interval '30 days' AND (a.place_id <> '' OR a.customers >= 2))))`

// nearDeg is how far around a point (in degrees, about 55 km of latitude)
// the book is read when there is no store to give a region.
const nearDeg = 0.5

// searchBook lists the book's addresses in scope matching text, the closest match first.
// A building in text (section 20) is looked for by itself: the compound is matched
// without it, then the building's own entry comes first, the compound's after it,
// and other buildings of the compound not at all.
func searchBook(ctx context.Context, q Querier, sc bookScope, text string, limit int) ([]BookAddress, error) {
	terms, bKey := searchTerms(text), ""
	if b, ok := findBuilding(text); ok {
		if base := searchTerms(withoutBuilding(text)); len(base) > 0 {
			terms, bKey = base, buildingKey(b.Text)
		}
	}
	if len(terms) == 0 || (sc.Region == nil && sc.Near == nil) {
		return []BookAddress{}, nil
	}
	args := []any{terms, limit, bKey}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	where := bookMatchOn("a.base_key", "$1") + " AND ($3 = '' OR a.building_key IN ('', $3))"
	if sc.Region != nil {
		where += " AND a.country_code = " + arg(sc.Region.CountryCode) + " AND a.province = " + arg(sc.Region.Province) +
			" AND a.city = " + arg(sc.Region.City)
	} else {
		where += " AND a.lat BETWEEN " + arg(sc.Near[0]-nearDeg) + " AND " + arg(sc.Near[0]+nearDeg) +
			" AND a.lng BETWEEN " + arg(sc.Near[1]-nearDeg) + " AND " + arg(sc.Near[1]+nearDeg)
	}
	if sc.Public {
		where += " AND " + publicBook
	} else {
		// a place customers had delivered to reaches staff only as it reaches other customers
		where += " AND (a.source <> 'customer' OR " + publicBook + ")"
	}
	rows, err := q.Query(ctx, `SELECT `+bookCols+` FROM address_book a LEFT JOIN branches b ON b.id = a.branch_id
		WHERE `+where+`
		ORDER BY ($3 <> '' AND a.building_key = $3) DESC, (a.base_key LIKE addr_key(array_to_string($1::text[], '')) || '%') DESC,
			similarity(a.base_key, addr_key(array_to_string($1::text[], ''))) DESC, a.building_key = '' DESC, a.uses DESC, a.last_used_at DESC
		LIMIT $2`, args...)
	if err != nil {
		return nil, err
	}
	return collectBook(rows)
}

// The places around the pin (docs/ADDRESS_PICK_DESIGN.md 5.2): within this
// many metres, at most this many, nearest first. Fixed here so that nobody
// can ask for a bigger piece of the book.
const (
	nearbyM   = 1000
	nearbyMax = 12
	// popularUses: used this often, a place is marked as one people use
	popularUses = 3
)

// nearbyBook lists the book's public places within nearbyM of a point,
// nearest first, with how far each is.
func nearbyBook(ctx context.Context, q Querier, at LatLng) ([]BookAddress, []int, error) {
	dLat := float64(nearbyM) / 111320
	dLng := dLat / math.Max(math.Cos(at[0]*math.Pi/180), 0.01)
	// <-> is the distance in degrees: good enough to take the nearest few,
	// which are then measured properly.
	rows, err := q.Query(ctx, `SELECT `+bookCols+` FROM address_book a LEFT JOIN branches b ON b.id = a.branch_id
		WHERE a.pt <@ box(point($3::float8, $4::float8), point($5::float8, $6::float8)) AND `+publicBook+`
		ORDER BY a.pt <-> point($2::float8, $1::float8) LIMIT 40`, at[0], at[1], at[1]-dLng, at[0]-dLat, at[1]+dLng, at[0]+dLat)
	if err != nil {
		return nil, nil, err
	}
	all, err := collectBook(rows)
	if err != nil {
		return nil, nil, err
	}
	type near struct {
		x BookAddress
		m int
	}
	var list []near
	for _, x := range all {
		if m := int(math.Round(metresBetween(at, LatLng{x.Lat, x.Lng}))); m <= nearbyM {
			list = append(list, near{x, m})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].m < list[j].m })
	if len(list) > nearbyMax {
		list = list[:nearbyMax]
	}
	out, dist := make([]BookAddress, len(list)), make([]int, len(list))
	for i, n := range list {
		out[i], dist[i] = n.x, n.m
	}
	return out, dist, nil
}

func collectBook(rows pgx.Rows) ([]BookAddress, error) {
	defer rows.Close()
	out := []BookAddress{}
	for rows.Next() {
		x, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

// ---- the platform's address page ----

// BookRegion is a region with how many addresses the book has there. Regions
// of stores show even while they have none.
type BookRegion struct {
	AddrRegion
	Count int `json:"count"`
}

func (a *App) BookRegions(ctx context.Context) ([]BookRegion, error) {
	rows, err := a.DB.Query(ctx, `SELECT country_code, max(country), province, city, sum(n)::int FROM (
			SELECT country_code, country, province, city, 1 AS n FROM address_book
			UNION ALL
			SELECT country_code, country, province, city, 0 FROM branches WHERE deleted_at IS NULL
		) x GROUP BY country_code, province, city
		ORDER BY max(country) = '', max(country), province, city`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BookRegion{}
	for rows.Next() {
		var r BookRegion
		if err := rows.Scan(&r.CountryCode, &r.Country, &r.Province, &r.City, &r.Count); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// BookFilter narrows the address page. A region part that is nil is not
// filtered on; "" is the unknown region.
type BookFilter struct {
	CountryCode, Province, City *string
	Q                           string
	Source                      string
	// Check: only what customers reported, or what is held for that (section 10.4).
	Check bool
	// Sort: "recent" (last used, the default), "uses", "new" or "line".
	Sort string
	Page
}

type BookList struct {
	Items []BookAddress `json:"items"`
	Total int           `json:"total"`
}

func (a *App) ListBook(ctx context.Context, f BookFilter) (*BookList, error) {
	where, args := []string{"true"}, []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.CountryCode != nil {
		where = append(where, "a.country_code = "+arg(*f.CountryCode))
	}
	if f.Province != nil {
		where = append(where, "a.province = "+arg(*f.Province))
	}
	if f.City != nil {
		where = append(where, "a.city = "+arg(*f.City))
	}
	if f.Source != "" {
		where = append(where, "a.source = "+arg(f.Source))
	}
	if f.Check {
		where = append(where, `(a.held OR EXISTS (SELECT 1 FROM address_book_reports r WHERE r.book_id = a.id AND r.status = 'open'))`)
	}
	order := "a.last_used_at DESC, a.id DESC"
	switch f.Sort {
	case "uses":
		order = "a.uses DESC, a.last_used_at DESC"
	case "new":
		order = "a.id DESC"
	case "line":
		// a compound and its buildings together (section 20)
		order = "a.base_key, a.building_key, a.id"
	}
	if terms := searchTerms(f.Q); len(terms) > 0 {
		n := arg(terms)
		where = append(where, bookMatch(n))
		if f.Sort == "" {
			order = `similarity(a.line_key, addr_key(array_to_string(` + n + `::text[], ''))) DESC, ` + order
		}
	}
	w := strings.Join(where, " AND ")
	l := &BookList{}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM address_book a WHERE `+w, args...).Scan(&l.Total); err != nil {
		return nil, err
	}
	size, off := f.limitOffset()
	rows, err := a.DB.Query(ctx, `SELECT `+bookCols+` FROM address_book a LEFT JOIN branches b ON b.id = a.branch_id
		WHERE `+w+` ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa(off), args...)
	if err != nil {
		return nil, err
	}
	l.Items, err = collectBook(rows)
	return l, err
}

// BookInput is an address put in or corrected on the platform's page.
type BookInput struct {
	AddrRegion
	Line string `json:"line"`
	// PlaceName names the place the address is (a tower, a mall). The line
	// always starts with it: a name the line does not start with is put in front.
	PlaceName string  `json:"place_name"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
}

func (in *BookInput) clean() error {
	in.Line, in.PlaceName = strings.TrimSpace(in.Line), strings.TrimSpace(in.PlaceName)
	if len([]rune(in.PlaceName)) > 200 {
		return ErrValidation("text too long")
	}
	if in.PlaceName != "" && in.Line != "" && !leadsWith(in.Line, in.PlaceName) {
		in.Line = in.PlaceName + ", " + in.Line
	}
	in.CountryCode = strings.ToUpper(strings.TrimSpace(in.CountryCode))
	in.Country, in.Province, in.City = strings.TrimSpace(in.Country), strings.TrimSpace(in.Province), strings.TrimSpace(in.City)
	if in.Line == "" || len([]rune(in.Line)) > 300 {
		return Err(http.StatusUnprocessableEntity, "ADDRESS_REQUIRED", "an address of at most 300 characters is required")
	}
	if !validLatLng(LatLng{in.Lat, in.Lng}) || (in.Lat == 0 && in.Lng == 0) {
		return Err(http.StatusUnprocessableEntity, "PIN_REQUIRED", "the address needs a position")
	}
	if len(in.CountryCode) > 2 || len([]rune(in.Country)) > 80 || len([]rune(in.Province)) > 120 || len([]rune(in.City)) > 120 {
		return ErrValidation("invalid region")
	}
	return nil
}

var errDuplicateAddress = Err(http.StatusConflict, "DUPLICATE_ADDRESS", "this address is already in the book for this region")

// SaveBookAddress adds an address (id 0) or corrects one. An address that
// reads the same as another in the region is refused.
func (a *App) SaveBookAddress(ctx context.Context, actor AdminActor, id int64, in BookInput) (*BookAddress, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	action := "address.update"
	if id == 0 {
		action = "address.create"
	}
	// a building in the line is an entry of its own (section 20)
	bText, bKey := "", ""
	if b, ok := findBuilding(in.Line); ok {
		bText, bKey = b.Text, buildingKey(b.Text)
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO address_book (country_code, country, province, city, line, lat, lng, source, uses, place_name,
					building, building_key)
				VALUES ($1,$2,$3,$4,left(addr_line($5), 300),$6,$7,'admin',0,$8, CASE WHEN $10 = '' THEN '' ELSE addr_line($9) END, $10) RETURNING id`,
				in.CountryCode, in.Country, in.Province, in.City, in.Line, in.Lat, in.Lng, in.PlaceName, bText, bKey).Scan(&id)
		} else {
			var tag interface{ RowsAffected() int64 }
			tag, err = tx.Exec(ctx, `UPDATE address_book SET country_code=$2, country=$3, province=$4, city=$5,
				line=left(addr_line($6), 300), lat=$7, lng=$8, updated_at=now(), place_name=$9,
				building=CASE WHEN $11 = '' THEN '' ELSE addr_line($10) END, building_key=$11,
				-- the platform put the pin: the building's own (section 20); with
				-- the building taken out of the line, the compound's own entry
				-- (review 5b80f72 B27-10)
				pin_from=CASE WHEN lat <> $7 OR lng <> $8 OR $11 = '' THEN '' ELSE pin_from END,
				-- Google's id belongs to the place the entry was: gone with its name, or when the pin moved
				place_id=CASE WHEN $9 = '' OR lat <> $7 OR lng <> $8 THEN '' ELSE place_id END WHERE id=$1`,
				id, in.CountryCode, in.Country, in.Province, in.City, in.Line, in.Lat, in.Lng, in.PlaceName, bText, bKey)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if isUnique(err, "address_book_uniq") {
			return errDuplicateAddress
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, action, "address", id, map[string]any{"line": in.Line, "lat": in.Lat, "lng": in.Lng,
			"region": strings.Join([]string{in.CountryCode, in.Province, in.City}, " / ")})
	})
	if err != nil {
		return nil, err
	}
	return scanBook(a.DB.QueryRow(ctx, `SELECT `+bookCols+` FROM address_book a LEFT JOIN branches b ON b.id = a.branch_id WHERE a.id=$1`, id))
}

func (a *App) DeleteBookAddress(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var line string
		err := tx.QueryRow(ctx, `DELETE FROM address_book WHERE id=$1 RETURNING line`, id).Scan(&line)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "address.delete", "address", id, map[string]any{"line": line})
	})
}
