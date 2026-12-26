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
	// plazaDecayKm: "推荐" favours what is near the reader, by this much less each this many km (§6.2)
	plazaDecayKm = 20.0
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
	// plazaFarAll: of any six in a row, from past the city's circle at most,
	// what is hot and what the reader follows together (FOLLOW_DESIGN GS41):
	// half are the city's own
	plazaFarAll = 3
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
	// Center: its middle, where the map of a new address goes when the city is
	// chosen there (docs/ADDRESS_PICK_DESIGN.md 5.5)
	Center *LatLng `json:"center,omitempty"`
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
	By     string `json:"by"`
	Paused bool   `json:"paused,omitempty"`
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
		x.Places = places[p.ID]
		c.Cities = append(c.Cities, x)
	}
	id, by, err := a.customerPlaza(ctx, a.DB, customerID, at)
	if err != nil {
		return nil, err
	}
	if p := byID[id]; p != nil && p.Mode != "closed" {
		c := p.city(rules, lang)
		out.Current, out.By = &c, by
	}
	return out, nil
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
	if at != nil && validLatLng(*at) {
		reach := plazaNearKm / 111.32
		lngReach := reach / math.Max(0.2, math.Cos(at[0]*math.Pi/180))
		var id int64
		err := q.QueryRow(ctx, `SELECT pc.plaza_id FROM branches b JOIN `+plazaCityOf+`
			WHERE `+plazaStoreSQL+` AND b.lat BETWEEN $1 AND $2 AND b.lng BETWEEN $3 AND $4
			ORDER BY power(b.lat - $5, 2) + power((b.lng - $6) * $7, 2), b.id LIMIT 1`,
			at[0]-reach, at[0]+reach, at[1]-lngReach, at[1]+lngReach, at[0], at[1], math.Cos(at[0]*math.Pi/180)).Scan(&id)
		if err == nil {
			return id, "position", nil
		}
		if !isNoRows(err) {
			return 0, "", err
		}
	}
	if customerID == 0 {
		return 0, "", nil
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT pc.plaza_id FROM orders o JOIN branches b ON b.id = o.branch_id JOIN `+plazaCityOf+`
		WHERE o.customer_id=$1 ORDER BY o.created_at DESC LIMIT 1`, customerID).Scan(&id)
	if err == nil {
		return id, "order", nil
	}
	if !isNoRows(err) {
		return 0, "", err
	}
	err = q.QueryRow(ctx, `SELECT plaza_id FROM community_profiles WHERE customer_id=$1 AND plaza_id IS NOT NULL`, customerID).Scan(&id)
	if isNoRows(err) {
		return 0, "", nil
	}
	return id, "last", err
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
	Tab    string // rec (推荐, the default), new (最新), hot (热门, PLAZA_HEAT_DESIGN §7.2)
	Topic  string
	Q      string
	Offset int
	At     *LatLng
	Lang   string
	// Far: what is past the city's circle, in its country, of the last 30
	// days, nearest first ("更远的动态", PLAZA_RADIUS_DESIGN §6.4)
	Far bool
}

// PlazaPage is a page of the plaza.
type PlazaPage struct {
	Posts  []FeedPost `json:"posts"`
	More   bool       `json:"more"`
	City   PlazaCity  `json:"city"`
	Paused bool       `json:"paused,omitempty"`
	// HotTab: the plaza has the tab "热门" (PLAZA_HEAT_DESIGN §7.2)
	HotTab bool `json:"hot_tab,omitempty"`
}

// PlazaFeed is a page of a city's plaza (§7.2, §7.5, §18.5): what is in the
// circle around the city's middle, in its country (PLAZA_RADIUS_DESIGN §6),
// or with Far what is past it. A city with no middle yet (none of its
// stores is on the map) has what is its own. With the heat switched on
// (PLAZA_HEAT_DESIGN §6.2, §7) a hot post is in the list of every city whose
// circle it is no further past than its reach: marked, and at most the
// rules' few of any six in a row; the tab "热门" is the hottest of the
// city's list.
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
	p, err := loadPlaza(ctx, a.DB, plazaID)
	if err != nil {
		return nil, err
	}
	// a city the platform closed or turned off is not read by its number
	// either (review 5b80f72 B24-17); one not open yet for want of stores
	// still is (the page lands there before the city opens)
	if (p.Mode == "closed" || p.Open == "off") && !v.Platform {
		return nil, errPlazaClosedOut
	}
	hr, err := readHeatRules(ctx, a.DB)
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
	if v.CustomerID != 0 && q.Offset == 0 && !far {
		// an account of the platform reading another city stays in its own (docs/OPS_API_DESIGN.md YY11)
		if _, err := a.DB.Exec(ctx, `UPDATE community_profiles SET plaza_id=$2 WHERE customer_id=$1
			AND customer_id NOT IN (SELECT c.id FROM customers c WHERE c.id = $1 AND c.ops_at IS NOT NULL)`, v.CustomerID, plazaID); err != nil {
			return nil, err
		}
	}
	stores, _, err := plazaStores(ctx, a.DB, plazaID)
	if err != nil {
		return nil, err
	}
	args := []any{plazaID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q}
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
	// what is in the city's plaza: by its own stores and its own posts while
	// it has no middle. What the accounts a customer follows wrote is the
	// page "关注" (follow_feed.go), wherever they are.
	in := `((p.author = 'brand' AND p.branch_id = ANY($2)) OR (p.author = 'customer' AND p.plaza_id = $1 AND $3))`
	// the distance of a post from the city's middle, in km (flat: fine within some hundred km)
	dist := ""
	if circle {
		// one rule for what is in a circle (circleKm, review 2e50bcc L04)
		inCircle := circleSQL("p.lat", "p.lng", *p.Center, float64(p.RadiusKm), arg)
		if far {
			dist = circleDistSQL("p.lat", "p.lng", *p.Center, arg)
		}
		// the same country only (§6.6); a customer's where the country lets
		// them write, a store's while it is in the mall (the city's own stores are)
		home := `p.plaza_id IN (SELECT z.id FROM plazas z WHERE z.country_code = (SELECT x.country_code FROM plazas x WHERE x.id = $1))`
		who := `((p.author = 'customer' AND $3) OR (p.author = 'brand' AND (p.branch_id = ANY($2)
				OR p.branch_id IN (SELECT b.id FROM branches b WHERE ` + plazaStoreSQL + `))))`
		// a hot post is read as far past the circle as its reach
		// (PLAZA_RECO_DESIGN §7.4), in a city that takes posts from afar. One
		// read everywhere crosses borders too, unless its country keeps its
		// posts in or this one takes none (RC15), for those who read its
		// language (RC16)
		reached := `false`
		if p.HeatIn {
			abroad := `false`
			if p.Country != "" && !hr.Countries[p.Country].InOff {
				langs, err := a.readLangs(ctx, v.CustomerID, q.Lang)
				if err != nil {
					return nil, err
				}
				abroad = `(p.reach_km >= ` + arg(heatWorldKm) + ` AND p.lang = ANY(` + arg(langs) + `) AND p.plaza_id IN (SELECT z.id FROM plazas z
					WHERE z.country_code <> ` + arg(p.Country) + ` AND NOT z.country_code = ANY(` + arg(hr.outOff()) + `)))`
			}
			reached = `(p.reach_km > 0 AND p.ops_src IS NULL AND p.lat IS NOT NULL AND ` + circleDistSQL("p.lat", "p.lng", *p.Center, arg) + ` <= ` + arg(float64(p.RadiusKm)) + `::float8 + p.reach_km
				AND (p.plaza_id IN (SELECT z.id FROM plazas z WHERE z.country_code = ` + arg(p.Country) + `) OR ` + abroad + `))`
		}
		if far {
			// what was in the city's own list as hot is not again here (§7.1)
			in = `(p.lat IS NOT NULL AND NOT ` + inCircle + ` AND NOT ` + reached + ` AND p.publish_at > now() - make_interval(days => ` + arg(plazaFarDays) + `) AND ` + home + ` AND ` + who + `)`
		} else {
			in = `(((` + inCircle + ` AND ` + home + `) OR ` + reached + `) AND ` + who + `)`
		}
	}
	if hot {
		// the platform's accounts' posts are not in 热门 (docs/OPS_API_DESIGN.md YY39)
		in += ` AND p.heat >= ` + arg(heatHotMin) + ` AND p.ops_src IS NULL`
	}
	// the customer's own posts waiting for their video, or to be checked, show
	// to them in their city
	mine := ` OR ($4::bigint <> 0 AND p.customer_id = $4 AND p.plaza_id = $1 AND p.status IN ('preparing', 'checking', 'pending', 'folded') AND p.plaza <> '')`
	if far || hot {
		mine = ""
	}
	// Whom the list leaves out is looked up once, as IN (SELECT …), not asked
	// of each post by an EXISTS that names it: even where PostgreSQL then does
	// look it up once, it prices it as once a post (docs/PERFORMANCE_DESIGN.md P18).
	//
	// num_nulls names each of $1–$6 with its type, whichever of them the tab
	// uses: a parameter used nowhere has no type and the query is refused
	// a directory entry's post (docs/YELLOW_PAGES_DESIGN.md) only once sent to the plaza, while the entry is out
	where := `num_nulls($1::bigint, $2::bigint[], $3::bool, $4::bigint, $5::text, $6::text) >= 0 AND ` + postPublicSQL + `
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
	order := `p.publish_at DESC, p.id DESC`
	switch {
	case hot:
		order = `p.heat DESC, p.id DESC`
	case far:
		// nearest first, then the newest
		order = dist + `, p.publish_at DESC, p.id DESC`
	case q.Tab == "rec":
		score := plazaFreshSQL + ` + 15 * ln(1 + p.likes + 3 * p.comments)
			+ CASE WHEN jsonb_array_length(p.media) > 0 THEN 10 ELSE 0 END
			+ CASE WHEN p.tag_brand_id IS NOT NULL THEN 8 ELSE 0 END
			+ CASE WHEN p.author = 'brand' AND jsonb_array_length(p.cards) > 0 THEN 5 ELSE 0 END
			- CASE WHEN p.id IN (SELECT m.target_id FROM moderation_cases m WHERE m.target_kind = 'post' AND m.status = 'open'
				AND 'report' = ANY(m.sources)) THEN 30 ELSE 0 END`
		if q.At != nil {
			// near the reader: where the post is, or the middle of the city for one with no point
			centreKm := plazaNearKm
			if p.Center != nil {
				centreKm = metresBetween(*q.At, *p.Center) / 1000
			}
			score += ` + 20 * exp(-coalesce(` + circleDistSQL("p.lat", "p.lng", *q.At, arg) + `,
				` + arg(centreKm) + `::float8) / ` + arg(plazaDecayKm) + `)`
		}
		order = `(` + score + `) DESC, p.id DESC`
	}
	limit := min(q.Offset+plazaPageSize*3, plazaFetchMax)
	if hot {
		limit = heatHotMax
	}
	// what the accounts the reader follows wrote lately, wherever they are
	// (FOLLOW_DESIGN GS39): in the plain "推荐" only, not under a topic or a
	// search, nor in "最新" or "热门" (GS42)
	var mix []*postRow
	mixMax := 0
	if q.Tab == "rec" && !far && v.CustomerID != 0 && q.Topic == "" && q.Q == "" {
		if mix, mixMax, err = a.followMix(ctx, v.CustomerID, p, stores); err != nil {
			return nil, err
		}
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
		// what was looked at was mostly from afar, which waits: the page is
		// not full while there is more. Look at more; at the most one looks
		// at, what waits goes on (review d70f746 B24-2: the list ended after
		// a few, before any of the city's own)
		most := limit >= plazaFetchMax
		list := plazaAssemble(ps, complete || most, hr.FarMax, mix, mixMax)
		if complete || most || len(list) > q.Offset+plazaPageSize {
			ps = list
			break
		}
		limit = min(limit*2, plazaFetchMax)
	}
	if q.Tab == "rec" {
		ps = opsSpaced(ps, complete)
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
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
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
		hr.mark(r, hot)
	}
	out.Posts = postsOf(ps)
	return out, nil
}

// opsRecEvery: in 推荐 at most one post of the platform's accounts in any
// so many (docs/OPS_API_DESIGN.md YY39)
const opsRecEvery = 5

// opsSpaced moves a post of the platform's accounts that comes too soon
// after another down 推荐 to where it may be. What still waits when the
// list ends is at its end, or, when there is more of the list, waits for it.
func opsSpaced(ps []*postRow, complete bool) []*postRow {
	out := make([]*postRow, 0, len(ps))
	var wait []*postRow
	last := -opsRecEvery
	for _, p := range ps {
		if len(wait) > 0 && len(out)-last >= opsRecEvery {
			out, last, wait = append(out, wait[0]), len(out), wait[1:]
		}
		switch {
		case p.Src == nil:
			out = append(out, p)
		case len(wait) == 0 && len(out)-last >= opsRecEvery:
			out, last = append(out, p), len(out)
		default:
			wait = append(wait, p)
		}
	}
	if complete {
		out = append(out, wait...)
	}
	return out
}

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

// mark says on a post read in a city what its heat brought it (PLAZA_HEAT_DESIGN
// §7.1): one from past the city's circle is there as "热门", or as "平台推荐"
// when the platform pushed it by hand; in the tab "热门" every post is
// marked. The number shows when the platform lets it, on one past the first
// tier and on every post of the tab, with an arrow when it is half as much
// again as some hours ago (PLAZA_RECO_DESIGN RC32).
func (hr HeatRules) mark(r *postRow, hotTab bool) {
	r.Far = r.far
	// there for whom the reader follows, not for its heat (FOLLOW_DESIGN GS39)
	if r.Mix = r.mix; r.mix {
		return
	}
	switch {
	case r.far && r.reachMode == "manual":
		r.Hot = "pick"
	case r.far || hotTab:
		r.Hot = "hot"
	default:
		return
	}
	if hr.ShowHeat && r.Hot == "hot" && (hotTab || r.heatTier >= 1) {
		r.Heat = r.heatNow
		r.Rising = r.heatNow > 0 && r.heatNow*2 >= max(r.heatPrev, 1)*3
	}
}

// plazaFreshSQL: a post loses half its freshness each 12 hours, so after two days little is left (§7.5).
const plazaFreshSQL = `100 * power(0.5::float8, greatest(extract(epoch FROM now() - p.publish_at), 0)::float8 / 43200)`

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

// plazaAssemble puts the posts in the order shown: of any six in a row at
// most three are stores' (Q6), and at most farMax are from past the city's
// circle (PLAZA_HEAT_DESIGN §7.1). One too many waits for others to come
// first, and goes on as soon as it fits. When plazaStoreWait of the city's
// own stores' wait, there are too few customers' to fill in: the waiting go
// on (review 5b80f72 B24-1: a city of stores only showed three and
// stopped). Once all are shown (complete), the city's stores' still waiting
// follow, and then what is from afar, the first of them marked: "外地热门"
// is a line over them. Each step goes by what came before it only, so a
// longer window starts as a shorter one did: the pages, read by offset, fit.
//
// mix is what the accounts the reader follows wrote lately (FOLLOW_DESIGN
// GS39–GS41), in the order to show them: mixMax of any six in a row are
// theirs, at places a fixed step apart and never the first; of one account
// one a page; and with what is hot from afar no more than plazaFarAll of six
// are from past the circle, so that half are the city's own. One of them the
// city's list has anyway shows once: mixed in ahead of its place there
// (GS41), or where the list has it when that comes first. With all shown,
// those left follow the city's own: the newest of each account that has none
// on that page.
func plazaAssemble(ps []*postRow, complete bool, farMax int, mix []*postRow, mixMax int) []*postRow {
	out := make([]*postRow, 0, len(ps)+len(mix))
	var waiting []*postRow
	last := func(is func(*postRow) bool) int {
		n := 0
		for _, p := range out[max(0, len(out)-(plazaStoreRun-1)):] {
			if is(p) {
				n++
			}
		}
		return n
	}
	store := func(p *postRow) bool { return p.brandID != 0 }
	hotFar := func(p *postRow) bool { return p.far && !p.mix }
	anyFar := func(p *postRow) bool { return p.far }
	fits := func(p *postRow) bool {
		return (!store(p) || last(store) < plazaStoreMax) && (!p.far || last(hotFar) < farMax && last(anyFar) < plazaFarAll)
	}
	// the followed: one is due at every step-th place, the second of the list first
	step := 0
	if mixMax > 0 && len(mix) > 0 {
		step = plazaStoreRun / min(mixMax, plazaStoreRun/2)
	}
	account := func(p *postRow) [2]int64 { return [2]int64{p.customerID, p.brandID} }
	gone := map[int64]bool{}    // shown, or in the city's list and to be shown there
	paged := map[[2]int64]int{} // the page an account's last was mixed in on, from 1
	var push func(p *postRow)
	push = func(p *postRow) {
		out = append(out, p)
		if step == 0 || len(out)%step != 1 {
			return
		}
		page := len(out)/plazaPageSize + 1
		for _, m := range mix {
			if gone[m.ID] || paged[account(m)] == page || m.far && last(anyFar) >= plazaFarAll {
				continue
			}
			gone[m.ID], paged[account(m)] = true, page
			push(m)
			return
		}
	}
	// those waiting go on as soon as they fit, the longest waiting first
	release := func() {
		for i := 0; i < len(waiting); {
			if !fits(waiting[i]) {
				i++
				continue
			}
			w := waiting[i]
			waiting = slices.Delete(waiting, i, i+1)
			push(w)
			i = 0
		}
	}
	inMix := map[int64]bool{}
	for _, m := range mix {
		inMix[m.ID] = true
	}
	for _, p := range ps {
		if gone[p.ID] {
			continue
		}
		// the city's list has it: there it stays, and is not mixed in again
		if inMix[p.ID] {
			gone[p.ID] = true
		}
		release()
		if fits(p) {
			push(p)
			continue
		}
		waiting = append(waiting, p)
		own := 0
		for _, w := range waiting {
			if !w.far {
				own++
			}
		}
		if own >= plazaStoreWait {
			kept := waiting[:0:0]
			var theirs []*postRow
			for _, w := range waiting {
				if w.far {
					kept = append(kept, w)
				} else {
					theirs = append(theirs, w)
				}
			}
			waiting = kept
			for _, w := range theirs {
				push(w)
			}
		}
	}
	release()
	if !complete {
		return out
	}
	for _, w := range waiting {
		if !w.far {
			push(w)
		}
	}
	// the followed not shown yet: the newest of each account that has none
	// on this page
	if mixMax > 0 {
		page := len(out)/plazaPageSize + 1
		for _, m := range mix {
			if !gone[m.ID] && paged[account(m)] != page {
				gone[m.ID], paged[account(m)] = true, page
				out = append(out, m)
			}
		}
	}
	head := true
	for _, w := range waiting {
		if w.far {
			w.FarHead, head = head, false
			out = append(out, w)
		}
	}
	return out
}

// dressPlaza fills in what a post in the plaza shows: its city, the store a
// customer tagged with the products they had, and until when they may change it.
func (a *App) dressPlaza(ctx context.Context, v PostViewer, ps []*postRow) error {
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
	if len(refs) > 0 {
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
		if p.tagBrandID == 0 {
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
	var taken, paused, decided bool
	var lat, lng *float64
	var city string
	if err := tx.QueryRow(ctx, `SELECT b.lat, b.lng, b.city, `+plazaDaySQL+`,
			(SELECT count(*) FROM posts x WHERE x.branch_id = b.id AND x.id <> $3 AND x.plaza IN ('in', 'held') AND x.status NOT IN ('deleted', 'removed')
				AND x.meetup_id IS NULL AND x.plaza_day = `+plazaDaySQL+` AND (x.run_id IS NOT NULL) = $5) >= $6,
			EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = b.id AND ma.until > now()
				AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned'),
			EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.branch_id = b.id AND ma.kind IN ('remove', 'severe', 'plaza_out', 'plaza_pause')
				AND ma.appeal <> 'overturned' AND ma.created_at > now() - make_interval(days => $4))
		FROM branches b WHERE b.id = $1`, branchID, rules.PlazaDayHour, postID, rules.StoreHeldDays, run, room).Scan(&lat, &lng, &city, &day, &taken, &paused, &decided); err != nil {
		return err
	}
	state := "in"
	switch {
	case plazaID == 0 || taken || paused || lat == nil || lng == nil:
		state = "out"
	default:
		ns, err := newStoreOf(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if ns != nil || decided {
			state = "held"
		}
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
