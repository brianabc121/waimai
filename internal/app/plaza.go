package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The plaza (docs/FEED_PLAZA_DESIGN.md §7, §10, §12.4, §12.5, §13.3): the
// posts of a city, the stores' and the customers', in two columns. A city of
// the plaza is made of the cities of the stores' addresses, which the
// platform merges, names and opens; a country may let customers write, show
// the stores' posts only, or have no plaza. "推荐" is a score anyone can
// read (§7.5): nothing here knows what a customer likes.

const (
	plazaPageSize = 20
	// plazaFetchMax: the most posts one page of the plaza looks at
	plazaFetchMax = 500
	// plazaNearKm: a position belongs to the city of the nearest store this close
	plazaNearKm = 50.0
	// plazaAreaKm: a point is said to be in the city of a store this close (Makati, §6.3)
	plazaAreaKm = 20.0
	// plazaFarDays: "更远的动态" are of these last days (§6.4)
	plazaFarDays = 30
	// plazaTagDays: a customer tags a store they had an order from within these days (Q13)
	plazaTagDays = 90
	// plazaTagItems: the products of the order they may show ("同款")
	plazaTagItems = 6
	// plazaStoreRun: of any six posts in a row at most three are stores' (Q6)
	plazaStoreRun, plazaStoreMax = 6, 3
	// plazaStoreWait: this many stores' posts waiting for customers' to
	// come in between are shown all the same: too few customers' (none in a
	// city of stores only) fill no more (review 5b80f72 B24-1)
	plazaStoreWait = 20
)

// customerTopics are what a customer's post is about (§7.2); the stores'
// posts are the topic "store", and "deal" too when they carry offers.
var customerTopics = []string{"show", "ask", "new", "deal"}

// "run" (拼单) is the posts of group orders that still take people
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC9).
var plazaTopics = []string{"", "video", "show", "ask", "new", "deal", "store", "run"}

// plazaStoreSQL is a store (b) shown in a city of the plaza and counted in it.
const plazaStoreSQL = `b.deleted_at IS NULL AND b.opened_at IS NOT NULL AND b.mall_listed AND NOT b.mall_hidden
	AND EXISTS (SELECT 1 FROM merchants m WHERE m.id = b.merchant_id AND m.deleted_at IS NULL AND m.status = 'active')
	AND ` + licensedSQL

// plazaCityMatch says a city of the plaza (pc) is a store's (b).
const plazaCityMatch = `pc.country_code = upper(b.country_code) AND pc.province = b.province AND pc.city = b.city`

// plazaCityOf joins a store (b) to its city of the plaza (pc).
const plazaCityOf = `plaza_cities pc ON ` + plazaCityMatch

var (
	errPlazaNotFound  = Err(http.StatusNotFound, "PLAZA_NOT_FOUND", "no such city")
	errPlazaUnknown   = Err(http.StatusUnprocessableEntity, "PLAZA_UNKNOWN", "choose your city first")
	errPlazaStores    = Err(http.StatusForbidden, "PLAZA_STORES_ONLY", "customers cannot write here yet: only the stores' posts are shown")
	errPlazaClosedOut = Err(http.StatusNotFound, "PLAZA_CLOSED", "the plaza is not open here")
)

func errPlazaReadonly(city string) *Error {
	e := Err(http.StatusForbidden, "PLAZA_READONLY", "this city's plaza is read-only for now")
	e.Details = map[string]any{"city": city}
	return e
}

func errPlazaPhone(prefix string) *Error {
	e := Err(http.StatusForbidden, "PLAZA_PHONE", "customers with a number of this country can write here")
	e.Details = map[string]any{"prefix": prefix}
	return e
}

func errPlazaSlow(city string, wait time.Duration) *Error {
	e := errTooSoon(wait)
	if d, ok := e.Details.(map[string]any); ok {
		d["slow"], d["city"] = true, city
	}
	return e
}

// ---- the cities ----

// syncPlazas makes a city of the plaza for each city of the stores'
// addresses that has none (§10.1), named in English as the address is.
func (a *App) syncPlazas(ctx context.Context) error {
	var missing bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches b WHERE b.deleted_at IS NULL AND b.country_code ~ '^[A-Za-z]{2}$'
		AND b.city <> '' AND NOT EXISTS (SELECT 1 FROM plaza_cities pc WHERE `+plazaCityMatch+`))`).Scan(&missing); err != nil || !missing {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return syncPlazasTx(ctx, tx) })
}

func syncPlazasTx(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('plaza:sync'))`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT upper(b.country_code), b.province, b.city FROM branches b
		WHERE b.deleted_at IS NULL AND b.country_code ~ '^[A-Za-z]{2}$' AND b.city <> ''
		  AND NOT EXISTS (SELECT 1 FROM plaza_cities pc WHERE `+plazaCityMatch+`)`)
	if err != nil {
		return err
	}
	type place struct{ cc, province, city string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (place, error) {
		var p place
		return p, r.Scan(&p.cc, &p.province, &p.city)
	})
	if err != nil {
		return err
	}
	var countries []string
	for _, p := range list {
		if _, err := tx.Exec(ctx, `WITH n AS (INSERT INTO plazas (country_code, name) VALUES ($1, left($3, 60)) RETURNING id)
			INSERT INTO plaza_cities (country_code, province, city, plaza_id) SELECT $1, $2, $3, id FROM n`, p.cc, p.province, p.city); err != nil {
			return err
		}
		if !slices.Contains(countries, p.cc) {
			countries = append(countries, p.cc)
		}
	}
	// a new city close to one there is goes into it (docs/PLAZA_RADIUS_DESIGN.md §5.3)
	if len(countries) > 0 {
		if _, err := autoMergeTx(ctx, tx, countries); err != nil {
			return err
		}
	}
	return nil
}

// branchPlaza is the city of the plaza a store is in, 0 for none (no address yet).
func branchPlaza(ctx context.Context, tx pgx.Tx, branchID int64) (int64, error) {
	q := `SELECT pc.plaza_id FROM branches b JOIN ` + plazaCityOf + ` WHERE b.id=$1`
	var id int64
	err := tx.QueryRow(ctx, q, branchID).Scan(&id)
	if !isNoRows(err) {
		return id, err
	}
	if err := syncPlazasTx(ctx, tx); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, q, branchID).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, err
}

// plazaInfo is a city of the plaza with what its country says.
type plazaInfo struct {
	ID          int64
	Country     string
	Name        string
	Names       map[string]string
	Open        string // auto, on, off
	state       string
	StateUntil  *time.Time
	Mode        string // open, stores, closed
	AgeMin      int
	PhonePrefix string
	Stores      int
	Slug        string // its address, /plaza/<country>/<slug> (SEO_DESIGN §8.7)
	// Center is its middle: where the platform put it, else the middle of its
	// stores; nil while none of them is on the map (PLAZA_RADIUS_DESIGN §5.1)
	Center *LatLng
	// RadiusKm: what is this far from the middle is read in the city (§5.2)
	RadiusKm int
	// HeatIn: its plaza shows hot posts from past its circle (PLAZA_HEAT_DESIGN §6.5)
	HeatIn bool
	// whether its country takes customers' and stores' videos (PLAZA_VIDEO_DESIGN §11)
	CustomerVideo, StoreVideo bool
}

// plazaInfoCols are a city (p) with its country (c) and its stores (s), as
// plazaInfoFrom joins them. A city is read 100 km around its middle unless its
// country or the city says otherwise (docs/PLAZA_RADIUS_DESIGN.md §5.2).
const plazaInfoCols = `p.id, p.country_code, p.name, p.names, p.open, p.state, p.state_until,
	coalesce(c.mode, 'open'), coalesce(c.age_min, 0), coalesce(c.phone_prefix, ''), s.n, coalesce(p.slug, ''),
	coalesce(p.center_lat, s.lat), coalesce(p.center_lng, s.lng), coalesce(p.radius_km, c.radius_km, 100), p.heat_in,
	coalesce(c.customer_video, true), coalesce(c.store_video, true)`

const plazaInfoFrom = ` FROM plazas p LEFT JOIN plaza_countries c ON c.country_code = p.country_code
	LEFT JOIN LATERAL (SELECT count(*) n, avg(b.lat) lat, avg(b.lng) lng FROM branches b JOIN ` + plazaCityOf + `
		WHERE pc.plaza_id = p.id AND ` + plazaStoreSQL + `) s ON true`

func scanPlaza(r pgx.CollectableRow) (*plazaInfo, error) {
	p := &plazaInfo{}
	var names []byte
	var lat, lng *float64
	if err := r.Scan(&p.ID, &p.Country, &p.Name, &names, &p.Open, &p.state, &p.StateUntil, &p.Mode, &p.AgeMin, &p.PhonePrefix, &p.Stores, &p.Slug,
		&lat, &lng, &p.RadiusKm, &p.HeatIn, &p.CustomerVideo, &p.StoreVideo); err != nil {
		return nil, err
	}
	if lat != nil && lng != nil {
		p.Center = &LatLng{*lat, *lng}
	}
	_ = json.Unmarshal(names, &p.Names)
	if p.Names == nil {
		p.Names = map[string]string{}
	}
	return p, nil
}

func loadPlaza(ctx context.Context, q Querier, id int64) (*plazaInfo, error) {
	rows, err := q.Query(ctx, `SELECT `+plazaInfoCols+plazaInfoFrom+` WHERE p.id=$1`, id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanPlaza)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errPlazaNotFound
	}
	return list[0], nil
}

// State is the city's state now: one set until a time is normal again after it.
func (p *plazaInfo) State() string {
	if p.StateUntil != nil && !p.StateUntil.After(time.Now()) {
		return "normal"
	}
	return p.state
}

// shown says whether customers see the city (§10.2, §13.3).
func (p *plazaInfo) shown(r CommunityRules) bool {
	if p.Mode == "closed" {
		return false
	}
	switch p.Open {
	case "on":
		return true
	case "off":
		return false
	}
	return p.Stores >= r.PlazaOpenStores
}

// nameIn is the city's name in a language: its own, the English one, the Chinese.
func (p *plazaInfo) nameIn(lang string) string {
	if lang == "zh" || lang == "" {
		return p.Name
	}
	if n := p.Names[lang]; n != "" {
		return n
	}
	if lang == "zh-Hant" {
		return p.Name
	}
	if n := p.Names["en"]; n != "" {
		return n
	}
	return p.Name
}

// PlazaCity is a city as customers see it in the list (§10.3).
type PlazaCity struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Stores  int    `json:"stores"`
	// Open: shown; a city not open yet says "即将开放"
	Open bool `json:"open"`
	// Mode: open (customers write), stores (the stores' posts only)
	Mode  string `json:"mode"`
	State string `json:"state"`
	// AgeMin is the age a customer says they are before writing here
	AgeMin int `json:"age_min"`
	// Phone: only numbers starting with this write here (Q28)
	Phone string `json:"phone,omitempty"`
	// Slug: the city's address, /plaza/<country>/<slug>
	Slug string `json:"slug"`
	// RadiusKm: the city is read with what is this far from its middle (PLAZA_RADIUS_DESIGN §5.2)
	RadiusKm int `json:"radius_km"`
	// Places: the cities of the addresses merged into it, when more than one
	// ("含 Makati、Pasay 等 12 个市", found by any of them; §5.5)
	Places []string `json:"places,omitempty"`
	// Spots: the cities of the addresses its stores are in, the busiest first:
	// what the customers' picker lists under the province (§14.4)
	Spots []PlazaSpot `json:"spots,omitempty"`
	// Center: its middle, where the map of a new address goes when the city is
	// chosen there (docs/ADDRESS_PICK_DESIGN.md 5.5)
	Center *LatLng `json:"center,omitempty"`
}

// PlazaSpot is a city of the addresses in a city of the plaza (§14.4).
type PlazaSpot struct {
	// Province is as the addresses have it, "" where they have none (Singapore)
	Province string `json:"province"`
	// City is as the addresses have it: with Province, which one it is
	City string `json:"city"`
	// Name is what the customer reads: the plaza's own name in their language
	// where the two are the same place, else City
	Name   string `json:"name"`
	Stores int    `json:"stores"`
}

// spotName is what a city of the addresses in this one is called in a
// language: the plaza's own name when it is the only one or has the same
// name, so "马卡蒂" stays so; the others are as the addresses write them.
func (p *plazaInfo) spotName(city string, only bool, lang string) string {
	if only || strings.EqualFold(city, p.Name) || strings.EqualFold(city, p.Names["en"]) {
		return p.nameIn(lang)
	}
	return city
}

func (p *plazaInfo) city(r CommunityRules, lang string) PlazaCity {
	return PlazaCity{ID: p.ID, Name: p.nameIn(lang), Country: p.Country, Stores: p.Stores, Open: p.shown(r), Mode: p.Mode, State: p.State(),
		AgeMin: max(r.AgeMin, p.AgeMin), Phone: p.PhonePrefix, Slug: p.Slug, RadiusKm: p.RadiusKm, Center: p.Center}
}

// holds says a point is in the city's circle (§6.2): no further from its middle than its reach.
func (p *plazaInfo) holds(at LatLng) bool {
	return p.Center != nil && circleKm(*p.Center, at) <= float64(p.RadiusKm)
}

// origin is where "附近" is measured from in the city (§6.5): the reader
// when they are in its circle, else its middle; nil when neither is known.
func (p *plazaInfo) origin(at *LatLng) *LatLng {
	if at != nil && (p.Center == nil || p.holds(*at)) {
		return at
	}
	return p.Center
}

// plazaGrid puts a reader's point on a grid of about a kilometre
// (docs/PLAZA_RADIUS_DESIGN.md §9, review 2e50bcc M10): the order and the
// distances of the plaza come from there, so asking from many points close
// to each other tells no more than asking from one.
func plazaGrid(at LatLng) LatLng {
	lat := math.Round(at[0]*100) / 100
	step := 0.01 / math.Max(math.Cos(lat*math.Pi/180), 0.1)
	return LatLng{lat, math.Remainder(math.Round(at[1]/step)*step, 360)}
}

// postPlaceKm: a post more than so many km from the reader does not say
// where it is (brian 2026-12-27: "当超过100公里的时候 该条动态不再需要显示地址
// 信息"): no place, no city and no distance on its card, on its page opened
// from a list, or in a line about it. From the reader where they are known,
// else from the middle of the city they read.
const postPlaceKm = 100

// placeOff takes off a post where it is when that is too far from the
// reader: outside says it is from past the city's circle, for one whose
// distance is not known.
func (r *postRow) placeOff(outside bool) {
	if r.Km != nil && *r.Km > postPlaceKm || r.Km == nil && outside {
		r.Area, r.City, r.Km = "", "", nil
	}
}

// plazaKm is a distance as the plaza's cards say it (§6.3, §9): whole
// kilometres, and 0 for "within one".
func plazaKm(from, to LatLng) int {
	km := metresBetween(from, to) / 1000
	if km < 1 {
		return 0
	}
	return int(math.Round(km))
}

// PlazaCountry is a country's cities.
type PlazaCountry struct {
	Code   string      `json:"code"`
	Cities []PlazaCity `json:"cities"`
}

// PlazaCityList is the cities to choose from, and the one the customer is in.
type PlazaCityList struct {
	Countries []PlazaCountry `json:"countries"`
	Current   *PlazaCity     `json:"current"`
	// By: how the city was found: position, order, last, or "" (choose one)
	By string `json:"by"`
	// Here: the city of the addresses the customer is in, when their position says it
	Here   *PlazaSpot `json:"here,omitempty"`
	Paused bool       `json:"paused,omitempty"`
}

// PlazaCities lists the cities with stores, by country (§10.3), and finds
// the customer's: where their position is, else their last order's store,
// else the one they last looked at.
func (a *App) PlazaCities(ctx context.Context, customerID int64, at *LatLng, lang string) (*PlazaCityList, error) {
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+plazaInfoCols+plazaInfoFrom+` ORDER BY p.country_code, p.id`)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, scanPlaza)
	if err != nil {
		return nil, err
	}
	out := &PlazaCityList{Countries: []PlazaCountry{}, Paused: rules.Paused}
	places, err := plazaPlaces(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	spots, err := plazaSpots(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	for _, p := range all {
		for i := range spots[p.ID] {
			s := &spots[p.ID][i]
			s.Name = p.spotName(s.City, len(spots[p.ID]) == 1, lang)
		}
	}
	byID := map[int64]*plazaInfo{}
	for _, p := range all {
		byID[p.ID] = p
		if p.Mode == "closed" || p.Stores == 0 || p.Open == "off" {
			continue
		}
		if n := len(out.Countries); n == 0 || out.Countries[n-1].Code != p.Country {
			out.Countries = append(out.Countries, PlazaCountry{Code: p.Country, Cities: []PlazaCity{}})
		}
		c := &out.Countries[len(out.Countries)-1]
		x := p.city(rules, lang)
		x.Places, x.Spots = places[p.ID], spots[p.ID]
		c.Cities = append(c.Cities, x)
	}
	id, by, here, err := a.customerSpot(ctx, a.DB, customerID, at)
	if err != nil {
		return nil, err
	}
	if p := byID[id]; p != nil && p.Mode != "closed" {
		c := p.city(rules, lang)
		c.Spots = spots[id]
		out.Current, out.By = &c, by
		if i := slices.IndexFunc(c.Spots, func(s PlazaSpot) bool { return s.Province == here.Province && s.City == here.City }); by == "position" && i >= 0 {
			out.Here = &c.Spots[i]
		}
	}
	return out, nil
}

// plazaSpots are the cities of the addresses with stores customers see, by
// city of the plaza, the busiest first (§14.4): their stores add up to the
// plaza's. Name is the caller's to fill.
func plazaSpots(ctx context.Context, q Querier) (map[int64][]PlazaSpot, error) {
	rows, err := q.Query(ctx, `SELECT pc.plaza_id, pc.province, pc.city, count(*) FROM branches b JOIN `+plazaCityOf+`
		WHERE `+plazaStoreSQL+` GROUP BY 1, 2, 3 ORDER BY 1, 4 DESC, 3, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]PlazaSpot{}
	for rows.Next() {
		var id int64
		var s PlazaSpot
		if err := rows.Scan(&id, &s.Province, &s.City, &s.Stores); err != nil {
			return nil, err
		}
		out[id] = append(out[id], s)
	}
	return out, rows.Err()
}

// plazaPlaces are the cities of the addresses with a store of each city
// made of more than one, the busiest first (docs/PLAZA_RADIUS_DESIGN.md §5.5).
func plazaPlaces(ctx context.Context, q Querier) (map[int64][]string, error) {
	rows, err := q.Query(ctx, `SELECT pc.plaza_id, array_agg(pc.city ORDER BY s.n DESC, pc.city) FROM plaza_cities pc
		JOIN LATERAL (SELECT count(*) n FROM branches b WHERE `+plazaCityMatch+` AND b.deleted_at IS NULL) s ON s.n > 0
		GROUP BY pc.plaza_id HAVING count(*) > 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var list []string
		if err := rows.Scan(&id, &list); err != nil {
			return nil, err
		}
		out[id] = slices.Compact(list)
	}
	return out, rows.Err()
}

// customerPlaza finds the city a customer is in (§10.3).
func (a *App) customerPlaza(ctx context.Context, q Querier, customerID int64, at *LatLng) (int64, string, error) {
	id, by, _, err := a.customerSpot(ctx, q, customerID, at)
	return id, by, err
}

// customerSpot is customerPlaza with the city of the addresses they are in:
// the nearest store's, told by their position alone.
func (a *App) customerSpot(ctx context.Context, q Querier, customerID int64, at *LatLng) (int64, string, PlazaSpot, error) {
	var here PlazaSpot
	if at != nil && validLatLng(*at) {
		reach := plazaNearKm / 111.32
		lngReach := reach / math.Max(0.2, math.Cos(at[0]*math.Pi/180))
		var id int64
		err := q.QueryRow(ctx, `SELECT pc.plaza_id, pc.province, pc.city FROM branches b JOIN `+plazaCityOf+`
			WHERE `+plazaStoreSQL+` AND b.lat BETWEEN $1 AND $2 AND b.lng BETWEEN $3 AND $4
			ORDER BY power(b.lat - $5, 2) + power((b.lng - $6) * $7, 2), b.id LIMIT 1`,
			at[0]-reach, at[0]+reach, at[1]-lngReach, at[1]+lngReach, at[0], at[1], math.Cos(at[0]*math.Pi/180)).Scan(&id, &here.Province, &here.City)
		if err == nil {
			return id, "position", here, nil
		}
		if !isNoRows(err) {
			return 0, "", here, err
		}
	}
	if customerID == 0 {
		return 0, "", here, nil
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT pc.plaza_id FROM orders o JOIN branches b ON b.id = o.branch_id JOIN `+plazaCityOf+`
		WHERE o.customer_id=$1 ORDER BY o.created_at DESC LIMIT 1`, customerID).Scan(&id)
	if err == nil {
		return id, "order", here, nil
	}
	if !isNoRows(err) {
		return 0, "", here, err
	}
	err = q.QueryRow(ctx, `SELECT plaza_id FROM community_profiles WHERE customer_id=$1 AND plaza_id IS NOT NULL`, customerID).Scan(&id)
	if isNoRows(err) {
		return 0, "", here, nil
	}
	return id, "last", here, err
}

// plazaStores are the stores of a city, and the middle of them.
func plazaStores(ctx context.Context, q Querier, plazaID int64) ([]int64, *LatLng, error) {
	rows, err := q.Query(ctx, `SELECT b.id, b.lat, b.lng FROM branches b JOIN `+plazaCityOf+` WHERE pc.plaza_id=$1 AND `+plazaStoreSQL, plazaID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	ids := []int64{}
	var lat, lng float64
	n := 0
	for rows.Next() {
		var id int64
		var la, ln *float64
		if err := rows.Scan(&id, &la, &ln); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		if la != nil && ln != nil {
			lat, lng, n = lat+*la, lng+*ln, n+1
		}
	}
	if n == 0 {
		return ids, nil, rows.Err()
	}
	return ids, &LatLng{lat / float64(n), lng / float64(n)}, rows.Err()
}

// ---- reading the plaza ----

// PlazaQuery is what a page of the plaza asks for.
type PlazaQuery struct {
	// Tab: rec (推荐, the default: reco_feed.go), new (附近: the city's circle,
	// the newest first), hot (热门, PLAZA_HEAT_DESIGN §7.2)
	Tab    string
	Topic  string
	Q      string
	Offset int
	At     *LatLng
	Lang   string
	// Cursor: of 推荐, the pool the next ten come from (RC65); of 附近, where
	// the page before ended (nearCursor); none starts at the top
	Cursor string
	// Scope: of 热门, which of its three lists (RC33): city (the default),
	// country, world
	Scope string
	// Sort: of 附近, near: the nearest first, from the reader or the city's middle
	Sort string
	// Far: what is past the city's circle, in its country, of the last 30
	// days, nearest first ("更远的动态", PLAZA_RADIUS_DESIGN §6.4)
	Far bool
	// Sets: of 推荐, how many batches of RecoRules.Batch one page brings (0 is
	// one, recoSetsMax at most): each is mixed as a batch of its own, and the
	// page scrolls twice as far before it asks again (PLAZA_PERF_DESIGN PF11)
	Sets int
	// Full: the posts whole, with who liked them and what was said under
	// them, for a caller that reads them; the page is given what its cards
	// show (dressCards)
	Full bool
}

// recoSetsMax: a page of "推荐" brings two batches at most.
const recoSetsMax = 2

func (q PlazaQuery) sets() int { return max(1, min(q.Sets, recoSetsMax)) }

// PlazaPage is a page of the plaza.
type PlazaPage struct {
	Posts  []FeedPost `json:"posts"`
	More   bool       `json:"more"`
	City   PlazaCity  `json:"city"`
	Paused bool       `json:"paused,omitempty"`
	// HotTab: the plaza has the tab "热门" (PLAZA_HEAT_DESIGN §7.2);
	// HotScopes: the lists it has (RC33): city, country, and world where the
	// city takes posts from abroad
	HotTab    bool     `json:"hot_tab,omitempty"`
	HotScopes []string `json:"hot_scopes,omitempty"`
	// Cursor, to ask for the next page of 推荐 or 附近 with. LocalEnd, of 推荐
	// (reco_feed.go): before the post at this place the city's own ran out, and what follows
	// is from further away. The mixing goes by it; the page is not told, and
	// shows nothing between the two (brian 2026-12-27: the reader is not to
	// notice; the card RC11 had there is gone)
	Cursor   string `json:"cursor,omitempty"`
	LocalEnd *int   `json:"-"`
	// Pick: the reader is to be asked what they like, once (RC48, reco_mine.go)
	Pick bool `json:"pick,omitempty"`
}

// PlazaFeed is a page of a city's plaza (§7.2, §7.5, §18.5;
// docs/PLAZA_RECO_DESIGN.md §10). "推荐" is put together from several places
// and mixed, ten at a time (reco_feed.go). "附近" is what is in the circle
// around the city's middle, in its country (PLAZA_RADIUS_DESIGN §6), the
// newest or the nearest first; with Far what is past it. A city with no
// middle yet (none of its stores is on the map) has what is its own. "热门"
// is the hottest: of the city's list with what is hot enough to be read
// there, of the whole country, or of everywhere (RC33).
func (a *App) PlazaFeed(ctx context.Context, v PostViewer, plazaID int64, q PlazaQuery) (*PlazaPage, error) {
	if q.Offset < 0 || q.Offset > plazaFetchMax {
		return nil, ErrValidation("offset out of range")
	}
	if q.Tab == "" {
		q.Tab = "rec"
	}
	if !slices.Contains([]string{"rec", "new", "hot"}, q.Tab) {
		return nil, ErrValidation("unknown tab")
	}
	if !slices.Contains(plazaTopics, q.Topic) {
		return nil, ErrValidation("unknown topic")
	}
	if q.Scope == "" {
		q.Scope = "city"
	}
	if !slices.Contains([]string{"city", "country", "world"}, q.Scope) || (q.Scope != "city" && q.Tab != "hot") {
		return nil, ErrValidation("unknown scope")
	}
	if !slices.Contains([]string{"", "near"}, q.Sort) || (q.Sort != "" && q.Tab != "new") {
		return nil, ErrValidation("unknown sort")
	}
	// 推荐's is a number of 32 letters, 附近's names posts (nearCursor)
	if len(q.Cursor) > plazaCursorMax || q.Tab != "new" && len(q.Cursor) > 64 {
		return nil, ErrValidation("unknown cursor")
	}
	q.Q = strings.TrimSpace(q.Q)
	if len([]rune(q.Q)) > 40 {
		return nil, ErrValidation("search for at most 40 characters")
	}
	if q.At != nil && !validLatLng(*q.At) {
		q.At = nil
	}
	if q.At != nil {
		at := plazaGrid(*q.At)
		q.At = &at
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	p, stores, err := a.plazaCity(ctx, plazaID)
	if err != nil {
		return nil, err
	}
	// a city the platform closed or turned off is not read by its number
	// either (review 5b80f72 B24-17); one not open yet for want of stores
	// still is (the page lands there before the city opens)
	if (p.Mode == "closed" || p.Open == "off") && !v.Platform {
		return nil, errPlazaClosedOut
	}
	hr, err := a.heatRules(ctx)
	if err != nil {
		return nil, err
	}
	hot := q.Tab == "hot"
	out := &PlazaPage{Posts: []FeedPost{}, City: p.city(rules, q.Lang), Paused: rules.Paused, HotTab: hr.HotTab}
	// the tab the platform took away, or what is past its 50: nothing
	if hot && (!out.HotTab || q.Far || q.Offset >= heatHotMax) {
		return out, nil
	}
	far := q.Far
	circle := p.Center != nil
	if q.Far && !circle {
		return out, nil
	}
	if v.CustomerID != 0 && q.Offset == 0 && q.Cursor == "" && !far {
		// an account of the platform reading another city stays in its own (docs/OPS_API_DESIGN.md YY11)
		if _, err := a.DB.Exec(ctx, `UPDATE community_profiles SET plaza_id=$2 WHERE customer_id=$1 AND plaza_id IS DISTINCT FROM $2
			AND customer_id NOT IN (SELECT c.id FROM customers c WHERE c.id = $1 AND c.ops_at IS NOT NULL)`, v.CustomerID, plazaID); err != nil {
			return nil, err
		}
	}
	// the lists of 热门 (RC33): a city that takes nothing from afar has its own alone
	if hr.HotTab {
		out.HotScopes = []string{"city"}
		if circle && p.HeatIn {
			out.HotScopes = append(out.HotScopes, "country")
			if p.Country != "" && !hr.Countries[p.Country].InOff {
				out.HotScopes = append(out.HotScopes, "world")
			}
		}
	}
	if hot && !slices.Contains(out.HotScopes, q.Scope) {
		return out, nil
	}
	// 推荐 is put together by itself (reco_feed.go)
	if q.Tab == "rec" && !far {
		// what they look for says what they like (PLAZA_RECO_DESIGN RC42):
		// once for the words, not for every time the list is read again
		if q.Q != "" && q.Cursor == "" && v.CustomerID != 0 {
			var again bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM reco_pools WHERE made_at > now() - interval '30 minutes' AND customer_id = $1 AND q = $2)`,
				v.CustomerID, q.Q).Scan(&again); err != nil {
				return nil, err
			}
			if !again {
				if err := a.tasteSearch(ctx, v.CustomerID, q.Q, q.Lang); err != nil {
					return nil, err
				}
			}
		}
		return a.recoFeed(ctx, v, p, stores, rules, hr, q, out)
	}
	// 附近, the newest first, goes on from the last post shown (plaza_near.go);
	// by offset, as the platform's keys read it, it is the list below
	if q.Tab == "new" && !far && q.Sort == "" && q.Offset == 0 {
		return a.plazaNear(ctx, v, p, stores, hr, q, out)
	}
	args := []any{plazaID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q}
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
	// what is in the city's plaza: by its own stores and its own posts while
	// it has no middle. What the accounts a customer follows wrote is the
	// page "关注" (follow_feed.go), wherever they are.
	in := plazaOwnSQL
	// the distance of a post from the city's middle, in km (flat: fine within some hundred km)
	dist := ""
	if circle {
		cs, err := a.plazaClauses(ctx, p, hr, v, q.Lang, arg)
		if err != nil {
			return nil, err
		}
		if far {
			dist = circleDistSQL("p.lat", "p.lng", *p.Center, arg)
		}
		switch {
		case far:
			// what was in the city's own list as hot is not again here (§7.1)
			in = `(p.lat IS NOT NULL AND NOT ` + cs.inCircle() + ` AND NOT ` + cs.reached() + ` AND p.publish_at > now() - make_interval(days => ` + arg(plazaFarDays) + `) AND ` + cs.home() + ` AND ` + cs.who() + `)`
		case hot && q.Scope == "country":
			// 全国: what the whole country reads (RC33)
			in = `(p.reach_km >= ` + arg(heatAllKm) + ` AND p.ops_src IS NULL AND ` + cs.home() + ` AND ` + cs.who() + `)`
		case hot && q.Scope == "world":
			// 各地: what is read everywhere, by those who read its language
			in = `(` + cs.world() + ` AND ` + cs.who() + `)`
		case q.Tab == "new":
			// 附近: the city's circle and nothing from past it (RC66)
			in = `(` + cs.inCircle() + ` AND ` + cs.home() + ` AND ` + cs.who() + `)`
		default:
			in = `(((` + cs.inCircle() + ` AND ` + cs.home() + `) OR ` + cs.reached() + `) AND ` + cs.who() + `)`
		}
	} else if hot && q.Scope != "city" {
		// a city with no middle has its own list only
		return out, nil
	}
	if hot {
		// the platform's accounts' posts are not in 热门 (docs/OPS_API_DESIGN.md YY39);
		// nor what is over: a group order closed, a meetup held (RC26)
		in += ` AND p.heat >= ` + arg(heatHotMin) + ` AND p.ops_src IS NULL AND NOT ` + postOverSQL
	}
	// the customer's own posts waiting for their video, or to be checked, show
	// to them in their city
	mine := plazaMineSQL
	if far || hot {
		mine = ""
	}
	where := plazaWhere(in, mine)
	order := `p.publish_at DESC, p.id DESC`
	switch {
	case hot:
		order = `p.heat DESC, p.id DESC`
	case far:
		// nearest first, then the newest
		order = dist + `, p.publish_at DESC, p.id DESC`
	case q.Sort == "near":
		// the nearest first: from the reader, or from the city's middle
		from := p.Center
		if q.At != nil {
			from = q.At
		}
		if from != nil {
			order = `coalesce(` + circleDistSQL("p.lat", "p.lng", *from, arg) + `, 1e9), p.publish_at DESC, p.id DESC`
		}
	}
	limit := min(q.Offset+plazaPageSize*3, plazaFetchMax)
	if hot {
		limit = heatHotMax
	}
	query := `SELECT ` + postCols + ` FROM posts p WHERE ` + where + ` ORDER BY ` + order + ` LIMIT ` + arg(limit+1)
	var ps []*postRow
	var complete bool
	for {
		args[len(args)-1] = limit + 1
		rows, err := a.DB.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		if ps, err = pgx.CollectRows(rows, scanPost); err != nil {
			return nil, err
		}
		complete = len(ps) <= limit
		if !complete {
			ps = ps[:limit]
		}
		// the hottest 50 and no more
		complete = complete || hot
		// from past the city's circle, or its country: here because it is hot
		if circle && !far {
			if err := markFar(ctx, a.DB, p, ps); err != nil {
				return nil, err
			}
		}
		if hot {
			break
		}
		// what was looked at was mostly stores', which wait: the page is not
		// full while there is more. Look at more; at the most one looks at,
		// what waits goes on (review d70f746 B24-2: the list ended after a few)
		most := limit >= plazaFetchMax
		list := plazaAssemble(ps, complete || most)
		if complete || most || len(list) > q.Offset+plazaPageSize {
			ps = list
			break
		}
		limit = min(limit*2, plazaFetchMax)
	}
	if q.Offset >= len(ps) {
		return out, nil
	}
	ps = ps[q.Offset:]
	if len(ps) > plazaPageSize {
		ps, out.More = ps[:plazaPageSize], true
	} else {
		out.More = !complete
	}
	if err := a.plazaShow(ctx, v, p, hr, q, ps); err != nil {
		return nil, err
	}
	out.Posts = postsOf(ps)
	return out, nil
}

// plazaShow fills in what the posts of a page of 附近, 热门 or 更远的动态 show.
func (a *App) plazaShow(ctx context.Context, v PostViewer, p *plazaInfo, hr HeatRules, q PlazaQuery, ps []*postRow) error {
	hot, far := q.Tab == "hot", q.Far
	if err := a.dressAs(ctx, v, ps, postDress{Card: !q.Full}); err != nil {
		return err
	}
	// where each is, and how far: from the reader, or for what is past the
	// circle from the city's middle when the reader is not known (§6.3, §6.4)
	for _, r := range ps {
		r.Area = r.area
		from := q.At
		if from == nil && (far || r.far) {
			from = p.Center
		}
		if from != nil && r.lat != nil && r.lng != nil {
			km := plazaKm(*from, LatLng{*r.lat, *r.lng})
			r.Km = &km
		}
		r.placeOff(far || r.far)
		hr.mark(r, hot)
		// where the reader has it: the list "附近" or "热门" (under a topic
		// too); what a search found is neither's
		switch {
		case q.Q != "":
		case hot:
			r.Via = "hot"
		default:
			r.Via = "near"
		}
	}
	return nil
}

// plazaOwnSQL: what is a city's own while it has no middle: its stores'
// posts and its customers' ($1 the city, $2 its stores, $3 whether customers write there).
const plazaOwnSQL = `((p.author = 'brand' AND p.branch_id = ANY($2)) OR (p.author = 'customer' AND p.plaza_id = $1 AND $3))`

// plazaMineSQL: the reader's ($4) own posts in the city ($1) that wait for
// their video or to be checked: shown to them alone.
const plazaMineSQL = ` OR ($4::bigint <> 0 AND p.customer_id = $4 AND p.plaza_id = $1 AND p.status IN ('preparing', 'checking', 'pending', 'folded') AND p.plaza <> '')`

// plazaWhere is what a reader may be shown of the posts picked by in (and
// mine, their own that wait): out and in the plaza, not of a store kept out
// of it, of an account closed, of someone blocked either way or a store
// hidden, of the topic ($5) and with the words ($6) asked for.
//
// Whom the list leaves out is looked up once, as IN (SELECT …), not asked
// of each post by an EXISTS that names it: even where PostgreSQL then does
// look it up once, it prices it as once a post (docs/PERFORMANCE_DESIGN.md P18).
//
// num_nulls names each of $1–$6 with its type, whichever of them the tab
// uses: a parameter used nowhere has no type and the query is refused.
// A directory entry's post (docs/YELLOW_PAGES_DESIGN.md) only once sent to
// the plaza, while the entry is out.
func plazaWhere(in, mine string) string {
	return `num_nulls($1::bigint, $2::bigint[], $3::bool, $4::bigint, $5::text, $6::text) >= 0 AND ` + postPublicSQL + `
		AND (p.yp_id IS NULL OR p.plaza = 'in' AND ` + ypPostOutSQL + `) AND ` + houseOutSQL + `
		AND ((p.status = 'published' AND p.plaza = 'in' AND ` + in + `)` + mine + `)
		AND (p.author = 'customer' OR p.branch_id IS NULL OR p.branch_id NOT IN (SELECT ma.branch_id FROM moderation_actions ma WHERE ma.kind = 'plaza_pause'
			AND ma.branch_id IS NOT NULL AND ma.until > now() AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned'))
		AND (p.customer_id IS NULL OR p.customer_id NOT IN (SELECT cp.customer_id FROM community_profiles cp WHERE cp.off_at IS NOT NULL))
		AND ($4::bigint = 0 OR p.customer_id IS NULL OR p.customer_id = $4 OR p.customer_id NOT IN (SELECT k.blocked_id FROM customer_blocks k WHERE k.customer_id = $4
			UNION ALL SELECT k.customer_id FROM customer_blocks k WHERE k.blocked_id = $4))
		AND ($4::bigint = 0 OR p.brand_id IS NULL OR p.brand_id NOT IN (SELECT h.brand_id FROM customer_hidden_brands h WHERE h.customer_id = $4))
		AND (` + plazaTopicSQL + `)
		AND ($6 = '' OR strpos(lower(p.body), lower($6)) > 0 OR strpos(lower(p.tag_items::text), lower($6)) > 0
			OR p.brand_id IN (` + plazaNamedSQL + `) OR p.tag_brand_id IN (` + plazaNamedSQL + `))`
}

// plazaParts writes the pieces a city with a middle picks its posts by, as
// SQL over posts p. $1–$3 are the city, its stores and whether customers
// write there, as in plazaWhere; arg adds what else a piece needs, so each
// is written only where it is used (a parameter no part of a query names
// has no type, and the query is refused).
type plazaParts struct {
	p   *plazaInfo
	hr  HeatRules
	arg func(any) string
	// langs: the languages the reader reads (RC16); abroadOK: the city takes
	// posts from other countries at all (RC15, RC17)
	langs    []string
	abroadOK bool
	// asked: inCircle, home, who and abroad were worked out once for each
	// post already, and are columns of p (recoKnown.ask)
	asked bool
	// trial: the argument that has the numbers of the posts asked of for the
	// places of the new ones on trial, where they are known ("": they are not)
	trial string
}

// plazaClauses starts them for a city and a reader.
func (a *App) plazaClauses(ctx context.Context, p *plazaInfo, hr HeatRules, v PostViewer, lang string, arg func(any) string) (*plazaParts, error) {
	cs := &plazaParts{p: p, hr: hr, arg: arg}
	cs.abroadOK = p.HeatIn && p.Country != "" && !hr.Countries[p.Country].InOff
	if cs.abroadOK {
		langs, err := a.readLangs(ctx, v.CustomerID, lang)
		if err != nil {
			return nil, err
		}
		cs.langs = langs
	}
	return cs, nil
}

// with is the same pieces for another query: its own arguments.
func (cs *plazaParts) with(arg func(any) string) *plazaParts {
	c := *cs
	c.arg = arg
	return &c
}

// inCircle: in the city's circle. One rule for what is in a circle
// (circleKm, review 2e50bcc L04).
func (cs *plazaParts) inCircle() string {
	if cs.asked {
		return `p.in_circle`
	}
	return circleSQL("p.lat", "p.lng", *cs.p.Center, float64(cs.p.RadiusKm), cs.arg)
}

// home: in the city's country (§6.6).
func (cs *plazaParts) home() string {
	if cs.asked {
		return `p.at_home`
	}
	return `p.plaza_id IN (SELECT z.id FROM plazas z WHERE z.country_code = (SELECT x.country_code FROM plazas x WHERE x.id = $1))`
}

// who: a customer's where the country lets them write, a store's while it
// is in the mall (the city's own stores are).
func (cs *plazaParts) who() string {
	if cs.asked {
		return `p.who_ok`
	}
	return `((p.author = 'customer' AND $3) OR (p.author = 'brand' AND (p.branch_id = ANY($2)
		OR p.branch_id IN (SELECT b.id FROM branches b WHERE ` + plazaStoreSQL + `))))`
}

// abroad: of another country, one that lets its posts out, in a language
// the reader reads (RC15, RC16); false where the city takes none.
func (cs *plazaParts) abroad() string {
	if !cs.abroadOK {
		return `false`
	}
	if cs.asked {
		return `p.from_abroad`
	}
	return `(p.lang = ANY(` + cs.arg(cs.langs) + `) AND p.plaza_id IN (SELECT z.id FROM plazas z
		WHERE z.country_code <> ` + cs.arg(cs.p.Country) + ` AND NOT z.country_code = ANY(` + cs.arg(cs.hr.outOff()) + `)))`
}

// reached: hot enough to be read here from past the circle: as far past it
// as its reach (PLAZA_RECO_DESIGN §7.4), in a city that takes posts from
// afar; one read everywhere crosses borders too.
func (cs *plazaParts) reached() string {
	if !cs.p.HeatIn {
		return `false`
	}
	return `(p.reach_km > 0 AND p.ops_src IS NULL AND p.lat IS NOT NULL AND ` + circleDistSQL("p.lat", "p.lng", *cs.p.Center, cs.arg) + ` <= ` + cs.arg(float64(cs.p.RadiusKm)) + `::float8 + p.reach_km
		AND (p.plaza_id IN (SELECT z.id FROM plazas z WHERE z.country_code = ` + cs.arg(cs.p.Country) + `) OR (p.reach_km >= ` + cs.arg(heatWorldKm) + ` AND ` + cs.abroad() + `)))`
}

// world: read everywhere: the city's own country's, and other countries'
// in a language the reader reads.
func (cs *plazaParts) world() string {
	return `(p.reach_km >= ` + cs.arg(heatWorldKm) + ` AND p.ops_src IS NULL AND (` + cs.home() + ` OR ` + cs.abroad() + `))`
}

// postOverSQL: a post (p) of something that is over (RC26): a group order
// closed, a meetup held or called off, a coupon none of which is left.
// Its heat goes on; it is no longer among what is hot or recommended.
const postOverSQL = `(` + postClosedSQL + ` OR ` + postSpentSQL + `)`

// postClosedSQL: a post (p) of a group order closed, or of a meetup held or
// called off. Written as the lists of what is still open, which the database
// reads once, not as a look for every post (docs/PERFORMANCE_DESIGN.md P18).
const postClosedSQL = `((p.run_id IS NOT NULL AND p.run_id NOT IN (SELECT gr.id FROM group_runs gr WHERE gr.status = 'open' AND gr.closes_at > now()))
	OR (p.gorder_id IS NOT NULL AND p.gorder_id NOT IN (SELECT gc.id FROM group_carts gc WHERE gc.status = 'open' AND gc.closes_at > now()))
	OR (p.meetup_id IS NOT NULL AND p.meetup_id NOT IN (SELECT mu.id FROM meetups mu WHERE mu.status IN ('open', 'on') AND mu.ends_at > now())))`

// postSpentSQL: a post (p) with coupons and nothing else, none of which is
// left. It opens the post's cards, so a list of many posts asks it of the
// rows it has found (recoFind), not of every post it looks through: the
// database counts it for each of those, which a city of 10,000 posts is
// over the limit by (TestQueryCosts).
const postSpentSQL = `(p.cards @> '[{"k":"coupon"}]' AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(p.cards) c WHERE c->>'k' <> 'coupon')
	AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(p.cards) c JOIN coupon_batches cb ON cb.id = (c->>'id')::bigint
		WHERE c->>'k' = 'coupon' AND cb.status = 'active' AND (cb.total_quota IS NULL OR cb.issued_count < cb.total_quota)))`

// opsRecEvery: in 推荐 at most one post of the platform's accounts in any
// so many (docs/OPS_API_DESIGN.md YY39; the mixing keeps it, reco_mix.go)
const opsRecEvery = 5

// markFar says which posts of a city's list are from past its circle, or
// from another country's side of it: there because they are hot (cityBook.far
// goes by the same).
func markFar(ctx context.Context, q Querier, p *plazaInfo, ps []*postRow) error {
	var ids []int64
	for _, r := range ps {
		r.far = r.lat != nil && r.lng != nil && circleKm(*p.Center, LatLng{*r.lat, *r.lng}) > float64(p.RadiusKm)
		if !r.far && r.PlazaID != 0 && r.PlazaID != p.ID && r.reachKm > 0 {
			ids = append(ids, r.PlazaID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	abroad := map[int64]bool{}
	if err := rowsEach(ctx, q, `SELECT id FROM plazas WHERE id = ANY($1) AND country_code <> $2`, []any{ids, p.Country}, func(rows pgx.Rows) error {
		var id int64
		err := rows.Scan(&id)
		abroad[id] = true
		return err
	}); err != nil {
		return err
	}
	for _, r := range ps {
		r.far = r.far || abroad[r.PlazaID]
	}
	return nil
}

// mark says on a post read in a city what its reader is told of how it got
// there. In the tab "热门" every post is marked "热门", with its heat when
// the platform lets the number show, and an arrow when it is half as much
// again as some hours ago (PLAZA_RECO_DESIGN RC32). Nowhere else: in "推荐"
// and on a post's own page nothing says a post is there because it is hot
// elsewhere, or because the platform pushed it there by hand. The reader is
// not to notice how the list is made (brian 2026-12-27; the cards said
// "热门 23" and "平台推荐" before, PLAZA_HEAT_DESIGN §7.1). Far stays, for
// the page to count what is read from afar; one a reader follows is Mix.
func (hr HeatRules) mark(r *postRow, hotTab bool) {
	r.Far = r.far
	// there for whom the reader follows, not for its heat (FOLLOW_DESIGN GS39)
	if r.Mix = r.mix; r.mix {
		return
	}
	if !hotTab {
		return
	}
	r.Hot = "hot"
	if hr.ShowHeat {
		r.Heat = r.heatNow
		r.Rising = r.heatNow > 0 && r.heatNow*2 >= max(r.heatPrev, 1)*3
	}
}

// plazaNamedSQL is the brands whose name, or the store's for its main one,
// has the words looked for ($6).
const plazaNamedSQL = `SELECT br.id FROM brands br JOIN branches b ON b.id = br.branch_id
	WHERE strpos(lower(CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name || ' ' || b.name_en ELSE br.name || ' ' || br.name_en END), lower($6)) > 0`

// plazaTopicSQL picks a topic ($5): a store's post is "store", and "deal"
// with offers on it, and "new" from a store open less than 30 days; "run"
// a post, a store's or a customer's, of a group order one may still join.
const plazaTopicSQL = `$5 = ''
	OR ($5 = 'store' AND p.author = 'brand')
	OR ($5 = 'video' AND p.media->0->>'t' = 'video')
	OR (p.author = 'customer' AND p.topic = $5 AND $5 <> 'run')
	OR ($5 = 'run' AND ` + plazaRunLiveSQL + `)
	OR ($5 = 'deal' AND p.author = 'brand' AND (p.cards @> '[{"k":"coupon"}]' OR p.cards @> '[{"k":"promo"}]' OR p.template = 'special'))
	OR ($5 = 'new' AND p.author = 'brand' AND EXISTS (SELECT 1 FROM branches b WHERE b.id = p.branch_id AND b.opened_at > now() - interval '30 days'))`

// plazaAssemble puts the posts of "附近" and of "更远的动态" in the order
// shown: of any six in a row at most three are stores' (Q6). One too many
// waits for others to come first, and goes on as soon as it fits. When
// plazaStoreWait of them wait, there are too few customers' to fill in: the
// waiting go on (review 5b80f72 B24-1: a city of stores only showed three
// and stopped). Once all are shown (complete), those still waiting follow.
// Each step goes by what came before it only, so a longer window starts as
// a shorter one did: the pages, read by offset, fit.
//
// What is from past the circle and what the accounts a reader follows wrote
// are mixed into "推荐" alone, by its own rules (recoMix).
func plazaAssemble(ps []*postRow, complete bool) []*postRow {
	run := &plazaRun{}
	for _, p := range ps {
		run.step(p)
	}
	run.release()
	if complete {
		run.end()
	}
	return run.out
}

// plazaRun is that order as it is made, a post at a time.
type plazaRun struct {
	// before: of the last few posts of the page before, whether each was a store's
	before  []bool
	out     []*postRow
	waiting []*postRow
}

func (r *plazaRun) fits(p *postRow) bool {
	if p.brandID == 0 {
		return true
	}
	n := 0
	for _, store := range r.tail(len(r.out)) {
		if store {
			n++
		}
	}
	return n < plazaStoreMax
}

// tail is whether each of the last few posts before the i-th of out was a
// store's, those of the page before among them.
func (r *plazaRun) tail(i int) []bool {
	var t []bool
	for _, o := range r.out[max(0, i-(plazaStoreRun-1)):i] {
		t = append(t, o.brandID != 0)
	}
	if more := plazaStoreRun - 1 - len(t); more > 0 {
		t = append(slices.Clone(r.before[max(0, len(r.before)-more):]), t...)
	}
	return t
}

// release: those waiting go on as soon as they fit, the longest waiting first.
func (r *plazaRun) release() {
	for i := 0; i < len(r.waiting); {
		if !r.fits(r.waiting[i]) {
			i++
			continue
		}
		w := r.waiting[i]
		r.waiting = slices.Delete(r.waiting, i, i+1)
		r.out = append(r.out, w)
		i = 0
	}
}

func (r *plazaRun) step(p *postRow) {
	r.release()
	if r.fits(p) {
		r.out = append(r.out, p)
		return
	}
	if r.waiting = append(r.waiting, p); len(r.waiting) >= plazaStoreWait {
		r.end()
	}
}

// end: those waiting go on whether they fit or not.
func (r *plazaRun) end() {
	r.out, r.waiting = append(r.out, r.waiting...), nil
}

// dressPlaza fills in what a post in the plaza shows: its city, the store a
// customer tagged with the products they had, and until when they may change it.
//
// card: for a card of the columns, which names the store and not the products.
func (a *App) dressPlaza(ctx context.Context, v PostViewer, ps []*postRow, card bool) error {
	var refs []CardRef
	plazas := map[int64]string{}
	for _, p := range ps {
		if p.PlazaID != 0 {
			plazas[p.PlazaID] = ""
		}
		if p.tagBrandID != 0 {
			refs = append(refs, CardRef{K: "store", ID: p.tagBrandID})
		}
	}
	if len(refs) == 0 && len(plazas) == 0 {
		for _, p := range ps {
			if !v.Platform && !p.Mine {
				p.Plaza = ""
			}
		}
		return nil
	}
	// the products are cards of the brand: of its main one, B is 0
	mains := map[int64]bool{}
	if len(refs) > 0 && !card {
		var ids []int64
		for _, r := range refs {
			ids = append(ids, r.ID)
		}
		rows, err := a.DB.Query(ctx, `SELECT id FROM brands WHERE id = ANY($1) AND is_main`, ids)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range got {
			mains[id] = true
		}
	}
	for _, p := range ps {
		if p.tagBrandID == 0 || card {
			continue
		}
		b := p.tagBrandID
		if mains[b] {
			b = 0
		}
		for _, it := range p.tagItems {
			refs = append(refs, CardRef{K: "item", ID: it.ID, B: b})
		}
	}
	views, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer", CustomerID: v.CustomerID}, refs, v.Lang)
	if err != nil {
		return err
	}
	byRef := map[string]CardView{}
	for _, c := range views {
		byRef[fmt.Sprintf("%s:%d:%d", c.K, c.ID, c.B)] = c
	}
	if len(plazas) > 0 {
		ids := make([]int64, 0, len(plazas))
		for id := range plazas {
			ids = append(ids, id)
		}
		rows, err := a.DB.Query(ctx, `SELECT `+plazaInfoCols+plazaInfoFrom+` WHERE p.id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanPlaza)
		if err != nil {
			return err
		}
		for _, pl := range list {
			plazas[pl.ID] = pl.nameIn(v.Lang)
		}
	}
	for _, p := range ps {
		if !v.Platform && !p.Mine {
			p.Plaza = ""
		}
		p.City = plazas[p.PlazaID]
		if p.Author.Kind == "customer" && v.CustomerID != 0 && p.customerID == v.CustomerID {
			until := p.createdAt.Add(postEditWindow)
			if longVideo(p.Media) != 0 {
				// written before its video was made: as long, once it is out
				until = p.At.Add(postEditWindow)
			}
			if p.Status == "preparing" {
				until = time.Now().Add(24 * time.Hour)
			}
			if until.After(time.Now()) && p.Status != "removed" {
				p.EditUntil = &until
			}
			if err := a.videoWay(ctx, p); err != nil {
				return err
			}
		}
		if p.tagBrandID == 0 {
			continue
		}
		store, ok := byRef[fmt.Sprintf("store:%d:0", p.tagBrandID)]
		if !ok {
			continue
		}
		tag := &PostTag{Store: store, Items: []CardView{}}
		b := p.tagBrandID
		if mains[b] {
			b = 0
		}
		for _, it := range p.tagItems {
			if c, ok := byRef[fmt.Sprintf("item:%d:%d", it.ID, b)]; ok && c.State != "invalid" {
				tag.Items = append(tag.Items, c)
			}
		}
		p.Tag = tag
	}
	return nil
}

// ---- writing in a city ----

// placeCheck is what a city and its country say about a customer writing
// there now (§12.4, §13.1, §13.3): it may be held, or slowed, or refused.
type placeCheck struct {
	plaza *plazaInfo
	held  bool
}

// checkPlace checks a customer may write in a city now. customers says
// the writing is a customer's post or under one: that needs a country open
// to customers; the stores' posts take comments wherever the store page is.
func (a *App) checkPlace(ctx context.Context, tx pgx.Tx, rules CommunityRules, w *writerState, customerID int64, p *plazaInfo,
	kind string, customers bool) (*placeCheck, error) {
	out := &placeCheck{plaza: p}
	if p == nil {
		if customers {
			return nil, errPlazaUnknown
		}
		return out, nil
	}
	if customers && p.Mode != "open" {
		return nil, errPlazaStores
	}
	// the platform's accounts have no phone: the rule of the country's numbers is not theirs (docs/OPS_API_DESIGN.md YY13)
	if p.PhonePrefix != "" && !w.ops && !strings.HasPrefix(w.phone, p.PhonePrefix) {
		return nil, errPlazaPhone(p.PhonePrefix)
	}
	if need := max(rules.AgeMin, p.AgeMin); w.ageMin < need {
		e := errGate("age")
		e.Details = map[string]any{"need": []string{"age"}, "age_min": need}
		return nil, e
	}
	switch p.State() {
	case "readonly":
		return nil, errPlazaReadonly(p.Name)
	case "strict":
		out.held = true
	case "slow":
		// changing one's own post is neither a new post nor a comment: no
		// wait (review 5b80f72 B24-16)
		if kind == "edit" {
			break
		}
		var last *time.Time
		var gap time.Duration
		if kind == "post" {
			gap = time.Duration(rules.SlowPostMinutes) * time.Minute
			if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM posts WHERE customer_id=$1 AND created_at > now() - make_interval(secs => $2)`,
				customerID, gap.Seconds()).Scan(&last); err != nil {
				return nil, err
			}
		} else {
			gap = time.Duration(rules.SlowCommentSecs) * time.Second
			if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM post_comments WHERE customer_id=$1 AND created_at > now() - make_interval(secs => $2)`,
				customerID, gap.Seconds()).Scan(&last); err != nil {
				return nil, err
			}
		}
		if last != nil && time.Since(*last) < gap {
			return nil, errPlazaSlow(p.Name, gap-time.Since(*last))
		}
	}
	return out, nil
}

// postPlaza is the city a post is in: a customer's where it was written, a
// store's where the store is now (§10.4).
func postPlaza(ctx context.Context, tx pgx.Tx, author string, plazaID, branchID int64) (*plazaInfo, error) {
	if author == "brand" {
		id, err := branchPlaza(ctx, tx, branchID)
		if err != nil || id == 0 {
			return nil, err
		}
		plazaID = id
	}
	if plazaID == 0 {
		return nil, nil
	}
	p, err := loadPlaza(ctx, tx, plazaID)
	if err == errPlazaNotFound {
		return nil, nil
	}
	return p, err
}

// sameKey is a text as compared for "the same again" (§12.3): too short a
// text is said the same way by many, so is not compared.
func sameKey(text string, least int) string {
	n := normText(text)
	if len([]rune(n)) < least {
		return ""
	}
	return n
}

// seenBefore counts the times a text was written in the last day, across the platform.
func seenBefore(ctx context.Context, q Querier, key string, exceptPost int64) (int, error) {
	if key == "" {
		return 0, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM posts WHERE same_key=$1 AND created_at > now() - interval '1 day' AND id <> $2)
		+ (SELECT count(*) FROM post_comments WHERE same_key=$1 AND created_at > now() - interval '1 day')
		+ (SELECT count(*) FROM news_comments WHERE same_key=$1 AND created_at > now() - interval '1 day')`, key, exceptPost).Scan(&n)
	return n, err
}

// ---- the stores' posts in the plaza ----

// plazaDaySQL is a store's day in the plaza: its own date, starting at the
// hour the rules say (§7.5: from 10:00).
const plazaDaySQL = `(now() AT TIME ZONE coalesce(nullif(b.timezone, ''), 'UTC') - make_interval(hours => $2))::date`

// storePlazaRule is what the plaza asks of a store's posts (Q7): paused, none
// goes there for now; held, a person looks first: a new store's, one's that
// was decided against in the last StoreHeldDays.
func storePlazaRule(ctx context.Context, q Querier, rules CommunityRules, branchID int64) (paused, held bool, err error) {
	if err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = $1 AND ma.until > now()
				AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned'),
			EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.branch_id = $1 AND ma.kind IN ('remove', 'severe', 'plaza_out', 'plaza_pause')
				AND ma.appeal <> 'overturned' AND ma.created_at > now() - make_interval(days => $2))`, branchID, rules.StoreHeldDays).Scan(&paused, &held); err != nil || held {
		return paused, held, err
	}
	ns, err := newStoreOf(ctx, q, branchID)
	return paused, ns != nil, err
}

// storeToPlaza decides whether a store's post that went out goes to the
// plaza (§7.5, Q6, Q7): one a store a day, all its brands together; held
// for the platform first for a new store or one decided against lately;
// not while the store is kept out, nor while it is not on the map: the
// post is read where the store is (PLAZA_RADIUS_DESIGN §7, Q7).
func (a *App) storeToPlaza(ctx context.Context, tx pgx.Tx, rules CommunityRules, postID, branchID int64) error {
	// a group's own post never goes to the plaza (PROFILE_MOMENTS_DESIGN §11.2)
	var public, run bool
	if err := tx.QueryRow(ctx, `SELECT audience = 'public', run_id IS NOT NULL FROM posts WHERE id=$1`, postID).Scan(&public, &run); err != nil || !public {
		return err
	}
	// a store's one post of the day; its posts of runs have a room of their
	// own (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC2)
	room := 1
	if run {
		room = runPlazaDay
	}
	plazaID, err := branchPlaza(ctx, tx, branchID)
	if err != nil {
		return err
	}
	var day time.Time
	var taken bool
	var lat, lng *float64
	var city string
	if err := tx.QueryRow(ctx, `SELECT b.lat, b.lng, b.city, `+plazaDaySQL+`,
			(SELECT count(*) FROM posts x WHERE x.branch_id = b.id AND x.id <> $3 AND x.plaza IN ('in', 'held') AND x.status NOT IN ('deleted', 'removed')
				AND x.meetup_id IS NULL AND x.plaza_day = `+plazaDaySQL+` AND (x.run_id IS NOT NULL) = $4) >= $5
		FROM branches b WHERE b.id = $1`, branchID, rules.PlazaDayHour, postID, run, room).Scan(&lat, &lng, &city, &day, &taken); err != nil {
		return err
	}
	paused, held, err := storePlazaRule(ctx, tx, rules, branchID)
	if err != nil {
		return err
	}
	state := "in"
	switch {
	case plazaID == 0 || taken || paused || lat == nil || lng == nil:
		state = "out"
	case held:
		state = "held"
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET plaza=$2, plaza_day=$3, plaza_id=nullif($4, 0), lat=$5, lng=$6, area=left($7, 80) WHERE id=$1`,
		postID, state, day, plazaID, lat, lng, city); err != nil {
		return err
	}
	if state == "held" {
		_, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "plaza", Priority: 2})
		return err
	}
	return nil
}
