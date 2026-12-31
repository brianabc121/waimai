package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reading homes (docs/HOMES_DESIGN.md §5, §6): the channel's two tabs (to
// rent, to buy), its filters and orders, a home's page, the owner's own.
// A customer's home never says its real point nor a door: a building's
// point is a public place, a house's is moved 300–500 m (FY8, FY15).

const (
	housePageSize = 20
	// a house's shown point is within this of the real one: the page draws
	// a circle of it (FY8)
	houseCircleM = 500
)

// HouseLister is who listed a home, as its card says (FY4, FY64): always
// how (个人房东, 转租, 找室友 …).
type HouseLister struct {
	Kind string   `json:"kind"` // customer, store
	Role string   `json:"role"`
	Face PostFace `json:"face"`
	// Joined: when the account (the store) began; Listed: homes it put up before
	Joined *time.Time `json:"joined,omitempty"`
	Listed int        `json:"listed,omitempty"`
	// a store's (FY54, FY56): who handles the home, and the store's number;
	// the numbers on the home's page only
	Agent   *HouseAgent   `json:"agent,omitempty"`
	StoreNo *HouseLicense `json:"store_no,omitempty"`
	id      int64
	branch  int64
	brand   int64
	agent   int64
}

// HouseAgent is the member of staff who handles a store's home (FY54).
type HouseAgent struct {
	Name string        `json:"name"`
	No   *HouseLicense `json:"no,omitempty"`
}

// HouseLicense is a number as a home's page shows it (FY56, FY58): what
// the country calls it (PRC REB), the number, the day the platform found
// it in the official list (a year good, 第三批), where one looks it up.
type HouseLicense struct {
	Name    string     `json:"name"`
	Number  string     `json:"number"`
	Checked *time.Time `json:"checked_at,omitempty"`
	URL     string     `json:"url,omitempty"`
}

// HouseCard is a home in a list (FY4).
type HouseCard struct {
	Code     string `json:"code"`
	Deal     string `json:"deal"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Price    int64  `json:"price"`
	Currency string `json:"currency"`
	// a shop's or an office's (FY17): rent, sale or transfer, and what is paid for what is handed over
	BizDeal     string  `json:"biz_deal,omitempty"`
	TransferFee *int64  `json:"transfer_fee,omitempty"`
	WasPrice    *int64  `json:"was_price,omitempty"`
	PerSqm      int64   `json:"per_sqm,omitempty"`
	Upfront     *int64  `json:"upfront,omitempty"`
	Advance     *int    `json:"advance_months,omitempty"`
	Deposit     *int    `json:"deposit_months,omitempty"`
	Beds        int     `json:"beds"`
	Baths       int     `json:"baths"`
	SizeSqm     float64 `json:"size_sqm"`
	// AreaUnit: sqft where its country shows square feet (FY72), else none
	AreaUnit  string     `json:"area_unit,omitempty"`
	FloorBand string     `json:"floor_band,omitempty"`
	Building  string     `json:"building,omitempty"`
	Tower     string     `json:"tower,omitempty"`
	Area      string     `json:"area,omitempty"`
	Cover     *PostPhoto `json:"cover,omitempty"`
	Photos    int        `json:"photos"`
	Plans     bool       `json:"plans,omitempty"`
	// VideoSecs: how long its first video is, 0 none shown
	VideoSecs int `json:"video_secs,omitempty"`
	// Tags: at most four of furnished, pets, cooking, move in now, speaks Chinese
	Tags       []string    `json:"tags"`
	Lister     HouseLister `json:"lister"`
	Phase      string      `json:"phase"`
	MoveIn     *time.Time  `json:"move_in,omitempty"`
	FirstAt    time.Time   `json:"first_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
	DistanceKm *float64    `json:"distance_km,omitempty"`
	Fav        bool        `json:"fav,omitempty"`
	id         int64
	country    string
	shown      [2]float64
	videos     []HouseVideo
	langs      []string
	furnish    string
	pets, cook string
	fees       HouseFees
	// a shop's: on the street, may serve food
	frontage, foodOK *bool
	// 看过的人说 (FY40): visitors who said it is as listed, and who said worse
	seenSame, seenBad int
	// SaidGone: people said it is rented or sold (FY50), the yellow bar
	SaidGone bool `json:"said_gone,omitempty"`
	// Ad: the card is at a place for ads (docs/LISTING_ADS_DESIGN.md TG69)
	Ad *ListingAd `json:"ad,omitempty"`
	// BuildingCode: the page of its building, /homes/b/<code> (FY75)
	BuildingCode string `json:"building_code,omitempty"`
	buildingID   int64
	// Papers: the platform looked at its papers (产权已核验, FY59)
	Papers     *HousePapers `json:"papers,omitempty"`
	papersAt   *time.Time
	papersKind string
}

// The pictures of what a home not built yet will look like come after its
// real ones: it may have none of those (review bea0966 B51b-14).
const houseCardCols = `h.id, h.code, h.deal, h.kind, h.title, h.price, h.currency, h.was_price, h.advance_months, h.deposit_months, h.beds, h.baths,
	h.size_sqm, h.floor_band, h.building, h.tower, h.area, h.photos || h.renders, jsonb_array_length(h.plans) > 0, h.videos, h.phase, h.move_in,
	coalesce(h.first_published_at, h.created_at), h.updated_at, h.shown_lat, h.shown_lng, h.customer_id, h.role, h.langs, h.furnish, h.pets,
	h.cook, h.fees, coalesce(h.branch_id, 0), coalesce(h.brand_id, 0), coalesce(h.agent_user_id, 0), h.biz_deal, h.transfer_fee,
	h.frontage, h.food_ok, h.seen_same, h.seen_bad, h.said_gone_at IS NOT NULL, coalesce(h.building_id, 0),
	coalesce((SELECT hbd.code FROM house_buildings hbd WHERE hbd.id = h.building_id), ''), h.papers_ok_at, h.papers_kind, h.country_code`

func scanHouseCard(r pgx.CollectableRow) (*HouseCard, error) { return scanHouseCardWith(r) }

// scanHouseCardWith reads houseCardCols and, after them, more columns into more.
func scanHouseCardWith(r pgx.CollectableRow, more ...any) (*HouseCard, error) {
	c := &HouseCard{Tags: []string{}}
	var photos, videos, fees []byte
	var customer *int64
	dest := []any{&c.id, &c.Code, &c.Deal, &c.Kind, &c.Title, &c.Price, &c.Currency, &c.WasPrice, &c.Advance, &c.Deposit, &c.Beds, &c.Baths,
		&c.SizeSqm, &c.FloorBand, &c.Building, &c.Tower, &c.Area, &photos, &c.Plans, &videos, &c.Phase, &c.MoveIn, &c.FirstAt, &c.UpdatedAt,
		&c.shown[0], &c.shown[1], &customer, &c.Lister.Role, &c.langs, &c.furnish, &c.pets, &c.cook, &fees,
		&c.Lister.branch, &c.Lister.brand, &c.Lister.agent, &c.BizDeal, &c.TransferFee, &c.frontage, &c.foodOK,
		&c.seenSame, &c.seenBad, &c.SaidGone, &c.buildingID, &c.BuildingCode, &c.papersAt, &c.papersKind, &c.country}
	if err := r.Scan(append(dest, more...)...); err != nil {
		return nil, err
	}
	var list []PostPhoto
	_ = json.Unmarshal(photos, &list)
	c.Photos = len(list)
	if len(list) > 0 {
		c.Cover = &list[0]
	}
	_ = json.Unmarshal(videos, &c.videos)
	_ = json.Unmarshal(fees, &c.fees)
	c.Papers = papersOf(c.papersAt, c.papersKind)
	if customer != nil {
		c.Lister.Kind, c.Lister.id = "customer", *customer
	} else if c.Lister.branch != 0 {
		c.Lister.Kind = "store"
	}
	if c.WasPrice != nil && *c.WasPrice <= c.Price {
		c.WasPrice = nil
	}
	if c.Deal == "sale" || c.BizDeal == "sale" {
		c.PerSqm = housePerSqm(c.Price, c.SizeSqm)
	} else {
		u := houseUpfront(c.Price, c.Advance, c.Deposit, c.fees.AgentFee).Total
		c.Upfront = &u
	}
	// a building's floor is said by how high; a house's not at all
	if c.Building == "" {
		c.FloorBand = ""
	}
	c.tag()
	return c, nil
}

// tag picks the card's four marks (FY4): first that visitors said it is as
// listed (FY40); a shop's are of a shop (FY17); a store's people, not a
// landlord, speak Chinese.
func (c *HouseCard) tag() {
	add := func(t string, on bool) {
		if on && len(c.Tags) < 4 {
			c.Tags = append(c.Tags, t)
		}
	}
	// three or more visitors said it is as listed, and none said worse (FY40)
	add("seen_same", c.seenSame >= 3 && c.seenBad == 0)
	if c.Deal == "biz" {
		add("frontage", c.frontage != nil && *c.frontage)
		add("food", c.foodOK != nil && *c.foodOK)
	} else {
		add("furnished", c.furnish == "full")
		add("pets", c.pets == "yes")
		add("cook", c.cook == "fire" || c.cook == "electric")
		add("move_now", c.Kind != "presale" && (c.MoveIn == nil || !c.MoveIn.After(time.Now())))
	}
	if c.Lister.Kind == "store" {
		add("zh_store", slices.Contains(c.langs, "zh"))
	} else {
		add("zh", slices.Contains(c.langs, "zh"))
	}
}

// dressHouses fills in who listed them, and their first videos that are out.
func dressHouses(ctx context.Context, q Querier, viewer int64, list []*HouseCard) error {
	if len(list) == 0 {
		return nil
	}
	var people, homes, vids, brands, agents []int64
	var countries []string
	for _, c := range list {
		if !slices.Contains(countries, c.country) {
			countries = append(countries, c.country)
		}
		if c.Lister.id != 0 {
			people = append(people, c.Lister.id)
		}
		if c.Lister.brand != 0 {
			brands = append(brands, c.Lister.brand)
		}
		if c.Lister.agent != 0 {
			agents = append(agents, c.Lister.agent)
		}
		homes = append(homes, c.id)
		if len(c.videos) > 0 {
			vids = append(vids, c.videos[0].ID)
		}
	}
	rows, err := q.Query(ctx, `SELECT country_code FROM house_countries WHERE area_unit = 'sqft' AND country_code = ANY($1)`, countries)
	if err != nil {
		return err
	}
	feet, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	faces, err := customerFaces(ctx, q, people)
	if err != nil {
		return err
	}
	stores, err := brandFaces(ctx, q, brands)
	if err != nil {
		return err
	}
	names, err := userNames(ctx, q, agents)
	if err != nil {
		return err
	}
	secs, err := houseVideoSecs(ctx, q, vids)
	if err != nil {
		return err
	}
	favs := map[int64]bool{}
	if viewer != 0 {
		rows, err := q.Query(ctx, `SELECT house_id FROM house_favs WHERE customer_id=$1 AND house_id = ANY($2)`, viewer, homes)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			favs[id] = true
		}
	}
	for _, c := range list {
		if slices.Contains(feet, c.country) {
			c.AreaUnit = "sqft"
		}
		c.Lister.Face = faces[c.Lister.id]
		if c.Lister.Kind == "store" {
			// a store's: always its brand and who handles it (FY64)
			c.Lister.Face = stores[c.Lister.brand]
			if n, ok := names[c.Lister.agent]; ok {
				c.Lister.Agent = &HouseAgent{Name: n}
			}
		}
		if len(c.videos) > 0 {
			c.VideoSecs = secs[c.videos[0].ID]
		}
		c.Fav = favs[c.id]
	}
	return nil
}

// userNames are the names members of staff go by.
func userNames(ctx context.Context, q Querier, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, coalesce(nullif(display_name, ''), username) FROM users WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// houseVideoSecs are how long the videos are that can be shown: made, and
// not held by the model.
func houseVideoSecs(ctx context.Context, q Querier, ids []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, round(secs)::int FROM videos WHERE id = ANY($1) AND state='ready'
		AND (cleared_at IS NOT NULL OR ai_verdict IN ('pass', 'off'))`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var s int
		if err := rows.Scan(&id, &s); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

// houseLiveSQL ($1 the reader, $2 DoneDays): a home that is out (h), or one rented or sold in the last
// days (greyed, FY6), of an account not closed nor switched off.
const houseLiveSQL = `h.status = 'published' AND (h.phase IN ('open', 'talking') AND h.expires_at > now()
	OR h.phase = 'done' AND h.done_at > now() - make_interval(days => $2))
	AND ` + houseOpenSQL + `
	AND ($1::bigint = 0 OR h.customer_id IS NULL OR h.customer_id = $1 OR NOT EXISTS (SELECT 1 FROM customer_blocks b
		WHERE (b.customer_id = $1 AND b.blocked_id = h.customer_id) OR (b.customer_id = h.customer_id AND b.blocked_id = $1)))`

// houseOpenSQL: the home (h) may be read by others: its country has homes on,
// its owner's account and community stand, its store too. Its link follows it
// as the lists do (review bea0966 B51a-5: a country switched off left every
// link, and the numbers, open).
const houseOpenSQL = `NOT EXISTS (SELECT 1 FROM house_countries k WHERE k.country_code = h.country_code AND k.mode = 'off')
	AND ` + houseOwnersSQL

// houseOwnersSQL is houseOpenSQL's but for the country.
const houseOwnersSQL = `(h.customer_id IS NULL OR EXISTS (SELECT 1 FROM customers c JOIN community_profiles cp ON cp.customer_id = c.id
		WHERE c.id = h.customer_id AND c.closed_at IS NULL AND cp.off_at IS NULL))
	AND (h.branch_id IS NULL OR ` + houseStoreLiveSQL + `)`

// houseOwnersGoneSQL is houseOwnersSQL for a list: the few people and
// stores whose homes are not shown are asked for once, not each home's (who
// put one up has a community profile: houseWriter).
const houseOwnersGoneSQL = ` AND (h.customer_id IS NULL OR h.customer_id NOT IN (SELECT xc.id FROM customers xc WHERE xc.closed_at IS NOT NULL
		UNION ALL SELECT xp.customer_id FROM community_profiles xp WHERE xp.off_at IS NOT NULL))
	AND (h.branch_id IS NULL OR h.branch_id NOT IN (SELECT xb.id FROM branches xb JOIN merchants xm ON xm.id = xb.merchant_id
			WHERE xb.deleted_at IS NOT NULL OR xm.deleted_at IS NOT NULL OR xm.status <> 'active' OR xb.house_off_until > now())
		AND h.brand_id NOT IN (SELECT xr.id FROM brands xr WHERE xr.status <> 'active'))`

// houseStoreLiveSQL: the store of a home (h) stands, and its brand, and the
// platform did not stop it listing (FY68).
const houseStoreLiveSQL = `EXISTS (SELECT 1 FROM branches hb JOIN merchants hm ON hm.id = hb.merchant_id JOIN brands hbr ON hbr.id = h.brand_id
	WHERE hb.id = h.branch_id AND hb.deleted_at IS NULL AND hm.deleted_at IS NULL AND hm.status = 'active' AND hbr.status = 'active'
		AND (hb.house_off_until IS NULL OR hb.house_off_until <= now()))`

// HouseQuery is what the channel asks for (FY3, FY5, FY6).
type HouseQuery struct {
	Viewer int64
	At     *LatLng
	// PlazaID: the city whose circle is read (FY2); Far what is past it
	PlazaID int64
	Far     bool
	Tab     string // rent (default), sale, biz (商铺写字楼)
	// BizDeal: of shops and offices, those rented, sold or handed over (转让)
	BizDeal string
	Kinds   []string
	// the price (a month, or in all), minor units
	MinPrice int64
	MaxPrice int64
	// Beds: 0 a studio, 1, 2, 3 three or more; BedsMin: at least so many (a
	// want's, which may be more than three)
	Beds    []int
	BedsMin int
	Furnish string
	Pets    bool
	Cook    bool
	// Short: one can stay half a year or less (最短租期半年以内)
	Short bool
	// MoveBy: now, month (this month), next (by the end of next month)
	MoveBy string
	Video  bool
	// ForeignOK: a foreigner may buy (买房)
	ForeignOK bool
	// Checked: it carries a mark (已核验, FY5): its papers, its licence
	// checked, or visitors who said it is as listed
	Checked bool
	Q       string
	Sort    string // new (default), near, price_asc, price_desc
	Offset  int
	// Box: only what this part of the map shows (搜这一片, FY8): south,
	// west, north, east
	Box *[4]float64
	// From: the place the reader often goes (1, 2) distances are from (FY78)
	From int
	// Ads: the browser's list, with ads by its default order (never the
	// first HTML a search engine reads, TG72); Seen the codes of the ads
	// the pages before showed (TG67)
	Ads  bool
	Seen []string
	// since: only those out now that first went out after it (homes_alerts.go)
	since time.Time
}

// HousePage is a page of the channel.
type HousePage struct {
	Homes []*HouseCard `json:"homes"`
	More  bool         `json:"more"`
	// Next: where the next page starts; an ad from further down makes a
	// page one card longer, so it is not where the page ends (TG66)
	Next int `json:"next"`
	// Total: how many there are out now, those rented or sold lately not
	// counted; Over: more than houseTotalMost of a search. Of a search with
	// the first page only
	Total int  `json:"total"`
	Over  bool `json:"over,omitempty"`
	// Mode: open, view or off where the reader is
	Mode     string `json:"mode"`
	Currency string `json:"currency,omitempty"`
	// From: the place the distances are from (离公司, FY78)
	From *HousePlace `json:"from,omitempty"`
}

// Houses lists the channel: in the city's circle (and past it), filtered,
// newest first by the day each home first went out; homes rented or sold
// lately come after the rest (FY6). The order is never paid for: ads take
// their places on the page after it is worked out, from the homes it lists
// anyway (docs/LISTING_ADS_DESIGN.md TG68, TG100). A part of the map (Box)
// lists what it shows; distances are from the reader, or from a place they
// often go (From, FY78).
func (a *App) Houses(ctx context.Context, q HouseQuery) (*HousePage, error) {
	if q.Offset < 0 || q.Offset > 3000 {
		return nil, ErrValidation("offset out of range")
	}
	s, err := a.houseWhere(ctx, &q)
	if err != nil {
		return nil, err
	}
	out := &HousePage{Homes: []*HouseCard{}, Mode: s.mode, Currency: s.currency, From: s.place}
	if s.city == nil || s.mode == "off" {
		return out, nil
	}
	area := listArea{near: &nearRule{at: *s.city.Center, km: s.city.RadiusKm, far: q.Far, from: s.from}, box: q.Box}
	if q.Box != nil {
		area.near = nil
	}
	tests := func(arg func(any) string) string {
		return ` AND h.country_code = ` + arg(s.city.Country) + houseFilterSQL(&q, arg) + houseListTests(q.Viewer, arg)
	}
	order := listOrder{from: s.from, only: func(arg func(any) string) string {
		return `h.country_code = ` + arg(s.city.Country) + ` AND h.deal = ` + arg(houseDeal(q.Tab))
	}}
	switch {
	case q.Sort == "near" || q.Far && q.Sort != "price_asc" && q.Sort != "price_desc":
		order.byDist, order.key = true, func(p *listPick) float64 { return shownKm(s.from, p.lat, p.lng) }
	case q.Sort == "price_asc":
		order.index, order.key = `h.price`, func(p *listPick) float64 { return p.aux }
	case q.Sort == "price_desc":
		order.index, order.key = `h.price DESC`, func(p *listPick) float64 { return -p.aux }
	default:
		order.index, order.key = `coalesce(h.first_published_at, h.created_at) DESC`, newestKey
	}
	plain := q.plain()
	// how many of a search there are is said once, with the first page
	order.all = !plain && q.Offset == 0 && !q.Far
	picks, all, err := houseTable(s.doneDays).first(ctx, a.DB, area, order, tests, plain, q.Offset+housePageSize+1)
	if err != nil {
		return nil, err
	}
	// how many there are to rent or buy: of the whole circle as the tabs say
	// it (SP5), of a search up to houseTotalMost; past the circle nobody
	// says it
	switch {
	case q.Far:
	case plain && q.Box == nil:
		n, err := a.houseCountsKept(ctx, s.city)
		if err != nil {
			return nil, err
		}
		out.Total = map[string]int{"rent": n.rent, "sale": n.sale, "biz": n.biz}[houseDeal(q.Tab)]
	case q.Offset == 0:
		out.Total, out.Over = min(all, houseTotalMost), all > houseTotalMost
	}
	if q.Offset >= len(picks) {
		return out, nil
	}
	end := min(q.Offset+housePageSize, len(picks))
	out.More, out.Next = end < len(picks) && end < listDeepest, end
	page := picks[q.Offset:end]
	if out.Homes, err = a.houseCards(ctx, page, s.from); err != nil {
		return nil, err
	}
	// ads by the default order, in the circle only (TG63, TG64): not
	// past it, nor in a part of the map
	if q.Ads && (q.Sort == "" || q.Sort == "new") && !q.Far && q.Box == nil {
		on, err := tgChannelOn(ctx, a.DB, s.city.Country, tgChHomes)
		if err != nil {
			return nil, err
		}
		if on {
			// the promoted ones further down the list bid too (TG66)
			p, err := tgPromotedNow(ctx, a.DB, tgChHomes, s.city.Country)
			if err != nil {
				return nil, err
			}
			further, err := houseTable(s.doneDays).after(ctx, a.DB, area, order, func(arg func(any) string) string {
				return tests(arg) + ` AND (h.id = ANY(` + arg(p.ids) + `) OR h.brand_id = ANY(` + arg(p.brands) + `))`
			}, page[len(page)-1])
			if err != nil {
				return nil, err
			}
			more, err := a.houseCards(ctx, further, s.from)
			if err != nil {
				return nil, err
			}
			if out.Homes, err = a.houseAds(ctx, s.city.Country, houseDeal(q.Tab), q, slices.Concat(out.Homes, more), len(out.Homes)); err != nil {
				return nil, err
			}
		}
	}
	return out, dressHouses(ctx, a.DB, q.Viewer, out.Homes)
}

// houseTotalMost is how many homes of a search are counted: past it "1000+"
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md Q2).
const houseTotalMost = 1000

// houseTable is what the list is read from (SP10); one rented or sold is
// greyed so many days, after the rest.
func houseTable(doneDays int) *listTable {
	return &listTable{from: "house_listings h", alias: "h",
		phases: []string{`h.status = 'published' AND h.phase IN ('open', 'talking')`,
			`h.status = 'published' AND h.phase = 'done' AND h.done_at > now() - make_interval(days => ` + strconv.Itoa(doneDays) + `)`},
		lat: "h.shown_lat", lng: "h.shown_lng", at: `coalesce(h.first_published_at, h.created_at)`, aux: `h.price::float8`, slack: 0.06}
}

// houseListTests are houseLiveSQL's tests but the phases' own: the country
// is looked at before (houseWhere).
func houseListTests(viewer int64, arg func(any) string) string {
	where := ` AND (h.phase = 'done' OR h.expires_at > now())` + houseOwnersGoneSQL
	if viewer != 0 {
		where += ` AND (h.customer_id IS NULL` + strings.Replace(blockedPeopleSQL("h.customer_id", arg(viewer)+"::bigint"), ` AND (`, ` OR (`, 1) + `)`
	}
	return where
}

// plain says whether nothing but the tab, the place and the order is asked for.
func (q *HouseQuery) plain() bool {
	return !(houseDeal(q.Tab) == "biz" && q.BizDeal != "") && len(q.Kinds) == 0 && q.MinPrice <= 0 && q.MaxPrice <= 0 && len(q.Beds) == 0 && q.BedsMin <= 0 &&
		q.Furnish == "" && !q.Pets && !q.Cook && !q.Short && q.MoveBy == "" && !q.Video && !q.ForeignOK && !q.Checked && strings.TrimSpace(q.Q) == "" && q.since.IsZero()
}

// houseCards are the cards of what was picked, in its order, with how far
// they are from a point.
func (a *App) houseCards(ctx context.Context, picks []listPick, from LatLng) ([]*HouseCard, error) {
	if len(picks) == 0 {
		return []*HouseCard{}, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+` FROM house_listings h WHERE h.id = ANY($1)`, pickedIDs(picks))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanHouseCard)
	if err != nil {
		return nil, err
	}
	for _, h := range list {
		d := shownKm(from, h.shown[0], h.shown[1])
		h.DistanceKm = &d
	}
	return inPicked(picks, list, func(h *HouseCard) int64 { return h.id }), nil
}

// houseSpot is where a query of the channel looks: the mode there, its
// currency, the city whose circle it is (none, nothing is listed), the point
// distances are from, and the place that is (FY78).
type houseSpot struct {
	mode, currency string
	city           *plazaInfo
	from           LatLng
	place          *HousePlace
	doneDays       int
}

func (a *App) houseWhere(ctx context.Context, q *HouseQuery) (*houseSpot, error) {
	r, err := a.houseRulesKept(ctx)
	if err != nil {
		return nil, err
	}
	if q.At != nil && !validLatLng(*q.At) {
		q.At = nil
	}
	if q.Box != nil && !houseBoxOK(*q.Box) {
		return nil, ErrValidation("the part of the map is too big, or not one")
	}
	out := &houseSpot{mode: "open", doneDays: r.DoneDays}
	if out.city, err = a.circleKept(ctx, q.PlazaID); err != nil {
		return nil, err
	}
	if out.city == nil && q.At != nil {
		cr, err := a.communityRules(ctx)
		if err != nil {
			return nil, err
		}
		if out.city, _, err = a.plazaAt(ctx, a.DB, cr, *q.At); err != nil {
			return nil, err
		}
		if out.city != nil && out.city.Center == nil {
			out.city = nil
		}
	}
	if out.city == nil {
		return out, nil
	}
	c, err := a.houseCountryKept(ctx, out.city.Country)
	if err != nil {
		return nil, err
	}
	out.mode, out.currency = c.Mode, c.Currency
	if c.Mode == "off" {
		return out, nil
	}
	out.from = *out.city.origin(q.At)
	if q.From > 0 && q.Viewer > 0 {
		if out.place, err = housePlaceOf(ctx, a.DB, q.Viewer, q.From); err != nil {
			return nil, err
		}
		if out.place != nil {
			out.from = LatLng{out.place.Lat, out.place.Lng}
		}
	}
	return out, nil
}

// houseFound is what a search of the channel read whole: where it looked
// and the homes, each with its distance.
type houseFound struct {
	*houseSpot
	list []*HouseCard
}

// houseSearch reads all the homes a query asks for (FY5), the newest first:
// of the city's circle, or in a part of the map (Box). onMap only those out
// now (one rented lately is not a pin), at most houseMapCap; else those a
// kept search tells of (homes_alerts.go). The channel's list is read in
// steps (Houses).
func (a *App) houseSearch(ctx context.Context, q *HouseQuery, onMap bool) (*houseFound, error) {
	s, err := a.houseWhere(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &houseFound{houseSpot: s, list: []*HouseCard{}}
	if s.city == nil || s.mode == "off" {
		return out, nil
	}
	args := []any{q.Viewer, s.doneDays}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := houseFilterSQL(q, arg) + ` AND h.country_code = ` + arg(s.city.Country)
	limit := candidateCap
	if onMap {
		where += ` AND h.phase IN ('open', 'talking')`
		limit = houseMapCap + 1
	}
	if q.Box != nil {
		where += houseBoxSQL(*q.Box, arg)
	} else {
		where += (&nearRule{at: *s.city.Center, km: s.city.RadiusKm}).whereSQL("h.shown_lat", "h.shown_lng", arg)
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+` FROM house_listings h WHERE `+houseLiveSQL+where+
		` ORDER BY coalesce(h.first_published_at, h.created_at) DESC LIMIT `+arg(limit), args...)
	if err != nil {
		return nil, err
	}
	if out.list, err = pgx.CollectRows(rows, scanHouseCard); err != nil {
		return nil, err
	}
	for _, h := range out.list {
		d := shownKm(s.from, h.shown[0], h.shown[1])
		h.DistanceKm = &d
	}
	return out, nil
}

// houseDeal is the deal a tab lists: rent unless sale or biz.
func houseDeal(tab string) string {
	if tab == "sale" || tab == "biz" {
		return tab
	}
	return "rent"
}

// houseFilterSQL is the tab and the filters of a query (FY5), as tests of h.
func houseFilterSQL(q *HouseQuery, arg func(any) string) string {
	where := ""
	deal := houseDeal(q.Tab)
	where += ` AND h.deal = ` + arg(deal)
	if deal == "biz" && slices.Contains(houseBizDeals, q.BizDeal) {
		where += ` AND h.biz_deal = ` + arg(q.BizDeal)
	}
	if len(q.Kinds) > 0 {
		where += ` AND h.kind = ANY(` + arg(q.Kinds) + `)`
	}
	if q.MinPrice > 0 {
		where += ` AND h.price >= ` + arg(q.MinPrice)
	}
	if q.MaxPrice > 0 {
		where += ` AND h.price <= ` + arg(q.MaxPrice)
	}
	if len(q.Beds) > 0 {
		var beds []int
		three := false
		for _, b := range q.Beds {
			if b >= 3 {
				three = true
			} else if b >= 0 {
				beds = append(beds, b)
			}
		}
		where += ` AND (h.beds = ANY(` + arg(beds) + `::int[])` + map[bool]string{true: ` OR h.beds >= 3`, false: ``}[three] + `)`
	}
	if q.BedsMin > 0 {
		where += ` AND h.beds >= ` + arg(q.BedsMin)
	}
	if !q.since.IsZero() {
		where += ` AND h.phase IN ('open', 'talking') AND h.first_published_at > ` + arg(q.since)
	}
	if slices.Contains([]string{"full", "half", "none"}, q.Furnish) {
		where += ` AND h.furnish = ` + arg(q.Furnish)
	}
	if q.Pets {
		where += ` AND h.pets = 'yes'`
	}
	if q.Cook {
		where += ` AND h.cook IN ('fire', 'electric')`
	}
	if q.Short {
		where += ` AND coalesce(h.min_months, 1) <= 6`
	}
	switch q.MoveBy {
	case "now":
		where += ` AND (h.move_in IS NULL OR h.move_in <= current_date)`
	case "month":
		where += ` AND (h.move_in IS NULL OR h.move_in < date_trunc('month', now()) + interval '1 month')`
	case "next":
		where += ` AND (h.move_in IS NULL OR h.move_in < date_trunc('month', now()) + interval '2 months')`
	}
	if q.Video {
		where += ` AND jsonb_array_length(h.videos) > 0`
	}
	if q.ForeignOK {
		where += ` AND h.foreign_ok = 'yes'`
	}
	if q.Checked {
		where += ` AND ` + houseCheckedSQL
	}
	if s := strings.TrimSpace(q.Q); s != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		p := arg(like)
		where += ` AND (h.title ILIKE ` + p + ` OR h.intro ILIKE ` + p + ` OR h.building ILIKE ` + p + ` OR h.area ILIKE ` + p + ` OR h.street ILIKE ` + p + `)`
	}
	return where
}

// HousesHome is the channel's switch and counts where the reader is (FY1, FY3).
type HousesHome struct {
	Mode     string `json:"mode"`
	Country  string `json:"country,omitempty"`
	Currency string `json:"currency,omitempty"`
	Rent     int    `json:"rent"`
	Sale     int    `json:"sale"`
	Biz      int    `json:"biz"`
}

// HousesHomeOf answers the channel's head: off hides it from the plaza's bar.
func (a *App) HousesHomeOf(ctx context.Context, plazaID int64, at *LatLng) (*HousesHome, error) {
	if at != nil && !validLatLng(*at) {
		at = nil
	}
	city, err := a.circleKept(ctx, plazaID)
	if err != nil {
		return nil, err
	}
	if city == nil && at != nil {
		cr, err := a.communityRules(ctx)
		if err != nil {
			return nil, err
		}
		if city, _, err = a.plazaAt(ctx, a.DB, cr, *at); err != nil {
			return nil, err
		}
		if city != nil && city.Center == nil {
			city = nil
		}
	}
	out := &HousesHome{Mode: "open"}
	if city == nil {
		return out, nil
	}
	c, err := a.houseCountryKept(ctx, city.Country)
	if err != nil {
		return nil, err
	}
	out.Mode, out.Country, out.Currency = c.Mode, c.Code, c.Currency
	if c.Mode == "off" {
		return out, nil
	}
	n, err := a.houseCountsKept(ctx, city)
	out.Rent, out.Sale, out.Biz = n.rent, n.sale, n.biz
	return out, err
}

// houseCountsKept is how many homes are out in a city by deal, all readers'
// alike, for a minute (SP5).
func (a *App) houseCountsKept(ctx context.Context, city *plazaInfo) (houseCounts, error) {
	n, _, err := a.channels.houseHomes.Get(ctx, strconv.FormatInt(city.ID, 10), func(ctx context.Context) (houseCounts, error) { return a.houseCountsOf(ctx, city) })
	return n, err
}

func (a *App) houseCountsOf(ctx context.Context, city *plazaInfo) (n houseCounts, err error) {
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	in := circleSQL("h.shown_lat", "h.shown_lng", *city.Center, float64(city.RadiusKm), arg)
	err = a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE h.deal = 'rent'), count(*) FILTER (WHERE h.deal = 'sale'), count(*) FILTER (WHERE h.deal = 'biz')
		FROM house_listings h WHERE `+houseTable(0).phases[0]+` AND h.country_code = `+arg(city.Country)+` AND `+in+houseListTests(0, arg), args...).
		Scan(&n.rent, &n.sale, &n.biz)
	return n, err
}

// ---- a home's page (FY11–FY19) ----

// HousePoint is where a home is shown: a building's point, or the middle of
// a circle the home is in (Circle metres; 0 a building).
type HousePoint struct {
	Lat    float64 `json:"lat"`
	Lng    float64 `json:"lng"`
	Circle int     `json:"circle_m"`
}

// HousePrice is a line of a home's record of prices (FY49).
type HousePrice struct {
	Price int64     `json:"price"`
	At    time.Time `json:"at"`
}

// HouseMine is what the owner sees more on their own home's page.
type HouseMine struct {
	Status    string     `json:"status"`
	Flags     []string   `json:"flags"`
	ExpiresAt time.Time  `json:"expires_at"`
	Talking   *time.Time `json:"talking_until,omitempty"`
	Views     int        `json:"views"`
	Favs      int        `json:"favs"`
	Chats     int        `json:"chats"`
	Reveals   int        `json:"reveals"`
	// PostID: the post it went to the feed as (FY29), 0 none yet
	PostID int64 `json:"post_id,omitempty"`
}

// HouseDetail is a home's page.
type HouseDetail struct {
	*HouseCard
	// CardID: what its card in a chat goes by (FY18); its address is its code
	CardID    int64           `json:"card_id"`
	Role      string          `json:"role"`
	Intro     string          `json:"intro"`
	Lang      string          `json:"lang,omitempty"`
	Floor     *int            `json:"floor,omitempty"`
	Street    string          `json:"street,omitempty"`
	Furnish   string          `json:"furnish"`
	Items     []string        `json:"items"`
	Amenities []string        `json:"amenities"`
	Cook      string          `json:"cook"`
	Pets      string          `json:"pets"`
	Roommates *HouseRoommates `json:"roommates,omitempty"`
	Fees      HouseFees       `json:"fees"`
	// Upfront: 入住先付 line by line (FY14); PerSqm on the card
	UpfrontOf *HouseUpfront `json:"upfront_of,omitempty"`
	TitleType string        `json:"title_type,omitempty"`
	ForeignOK string        `json:"foreign_ok,omitempty"`
	Loan      string        `json:"loan,omitempty"`
	Finish    string        `json:"finish,omitempty"`
	BuiltYear *int          `json:"built_year,omitempty"`
	TaxNote   string        `json:"tax_note,omitempty"`
	SaleNote  string        `json:"sale_note,omitempty"`
	// a home not built yet's (FY16, FY58): handed over that month, its
	// license to sell (and where one looks it up), what it will look like
	Handover string        `json:"handover,omitempty"`
	Presale  *HouseLicense `json:"presale_no,omitempty"`
	Renders  []PostPhoto   `json:"renders"`
	// a shop's (FY17)
	Frontage  *bool    `json:"frontage,omitempty"`
	FoodOK    *bool    `json:"food_ok,omitempty"`
	MinMonths *int     `json:"min_months,omitempty"`
	ViewTimes string   `json:"view_times,omitempty"`
	Langs     []string `json:"langs"`
	// all the pictures; one ended keeps its first only (FY19)
	AllPhotos []PostPhoto  `json:"photos_list"`
	PlansList []PostPhoto  `json:"plans_list"`
	Videos    []PostMedia  `json:"videos"`
	Point     HousePoint   `json:"point"`
	Prices    []HousePrice `json:"prices"`
	// Phone: a number is there to look at, one signed in at a time (FY34)
	Phone     bool       `json:"phone"`
	Messenger []string   `json:"messengers"`
	Published *time.Time `json:"published_at,omitempty"`
	// Ended: done, expired, off, folded, removed: the page says so
	Ended    string     `json:"ended,omitempty"`
	MyThread int64      `json:"my_thread,omitempty"`
	Mine     *HouseMine `json:"mine,omitempty"`
	AreaUnit string     `json:"area_unit"`
	Mode     string     `json:"mode"`
	// 看过的人说 (FY40); ListerMissed: the lister did not come to two visits
	// of late (FY38); SaidGone: people said it is rented or sold (FY50)
	Seen         *HouseSeen `json:"seen"`
	ListerMissed bool       `json:"lister_missed,omitempty"`
	SaidGone     *time.Time `json:"said_gone_at,omitempty"`
	// MyGone: what the reader said of it (done, gone); MyViewing: the visit
	// they asked for, still to come
	MyGone    string        `json:"my_gone,omitempty"`
	MyViewing *HouseViewing `json:"my_viewing,omitempty"`
	// Same: what the same kind asks in its building, from 3 on (FY77);
	// Places: how far it is from the places the reader often goes (FY78)
	Same   *HouseSame     `json:"same,omitempty"`
	Places []HousePlaceKm `json:"places,omitempty"`
}

// HouseOf reads a home's page for a reader (0 none signed in). A home
// waiting for the platform is its owner's only; one taken down nobody's.
func (a *App) HouseOf(ctx context.Context, code string, viewer int64, at *LatLng, lang string) (*HouseDetail, error) {
	return a.houseOf(ctx, code, viewer, 0, at, lang)
}

// StoreHousePage is a store's home's page as its people see it: waiting,
// ended or taken down, with what its owner sees more.
func (a *App) StoreHousePage(ctx context.Context, branchID int64, code, lang string) (*HouseDetail, error) {
	return a.houseOf(ctx, code, 0, branchID, nil, lang)
}

// houseOf reads the page for a customer (viewer), or for the store that
// listed it (store).
func (a *App) houseOf(ctx context.Context, code string, viewer, store int64, at *LatLng, lang string) (*HouseDetail, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+` FROM house_listings h WHERE h.code=$1`, code)
	if err != nil {
		return nil, err
	}
	card, err := pgx.CollectExactlyOneRow(rows, scanHouseCard)
	if isNoRows(err) {
		return nil, errHouseNotFound
	}
	if err != nil {
		return nil, err
	}
	d := &HouseDetail{HouseCard: card, CardID: card.id, Role: card.Lister.Role, Furnish: card.furnish, Cook: card.cook, Pets: card.pets, Fees: card.fees, Langs: card.langs}
	var status, country, licenseNo string
	var licenseChecked *time.Time
	var items, amenities []string
	var mates, photos, plans, msgrs, renders []byte
	var phone string
	var showPhone, exact bool
	var expires time.Time
	var talking *time.Time
	var mine HouseMine
	err = a.DB.QueryRow(ctx, `SELECT status, flags, country_code, intro, lang, floor, street, items, amenities, roommates, title_type, foreign_ok, loan,
			finish, built_year, tax_note, min_months, view_times, photos, plans, phone, messengers, show_phone, exact, published_at, expires_at,
			talking_until, views, favs, chats, reveals, handover, license_no, renders, frontage, food_ok, said_gone_at, license_checked_at
		FROM house_listings WHERE id=$1`, card.id).
		Scan(&status, &mine.Flags, &country, &d.Intro, &d.Lang, &d.Floor, &d.Street, &items, &amenities, &mates, &d.TitleType, &d.ForeignOK, &d.Loan,
			&d.Finish, &d.BuiltYear, &d.TaxNote, &d.MinMonths, &d.ViewTimes, &photos, &plans, &phone, &msgrs, &showPhone, &exact, &d.Published,
			&expires, &talking, &mine.Views, &mine.Favs, &mine.Chats, &mine.Reveals, &d.Handover, &licenseNo, &renders, &d.Frontage, &d.FoodOK, &d.SaidGone, &licenseChecked)
	if err != nil {
		return nil, err
	}
	own := card.Lister.id != 0 && card.Lister.id == viewer || store != 0 && card.Lister.branch == store
	if store != 0 && !own {
		return nil, errHouseNotFound
	}
	switch {
	case status == "deleted" || status == "removed" && !own:
		return nil, errHouseNotFound
	case status == "pending" && !own:
		return nil, errHouseNotFound
	}
	if !own {
		// a store stopped, suspended or gone shows none of its homes, nor does
		// a country with homes off
		var live bool
		if err := a.DB.QueryRow(ctx, `SELECT `+houseOpenSQL+` FROM house_listings h WHERE h.id=$1`, card.id).Scan(&live); err != nil {
			return nil, err
		}
		if !live {
			return nil, errHouseNotFound
		}
	}
	if !own && card.Lister.id != 0 && viewer != 0 {
		var blocked bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
			viewer, card.Lister.id).Scan(&blocked); err != nil {
			return nil, err
		}
		if blocked {
			return nil, errHouseNotFound
		}
	}
	c, err := houseCountry(ctx, a.DB, country)
	if err != nil {
		return nil, err
	}
	d.AreaUnit, d.Mode = c.AreaUnit, c.Mode
	d.Items, d.Amenities = items, amenities
	if string(mates) != "{}" {
		d.Roommates = &HouseRoommates{}
		_ = json.Unmarshal(mates, d.Roommates)
	}
	_ = json.Unmarshal(photos, &d.AllPhotos)
	_ = json.Unmarshal(plans, &d.PlansList)
	if d.PlansList == nil {
		d.PlansList = []PostPhoto{}
	}
	_ = json.Unmarshal(renders, &d.Renders)
	if d.Renders == nil {
		d.Renders = []PostPhoto{}
	}
	if card.Kind == "presale" && licenseNo != "" {
		// the platform does not vouch for it: the page says so (FY58), and
		// says 平台查过 when it found it in the official list
		d.Presale = &HouseLicense{Name: c.PresaleNoName, Number: licenseNo, URL: c.PresaleCheckURL, Checked: licenseChecked}
	}
	if card.Deal == "rent" || card.Deal == "biz" && card.BizDeal != "sale" {
		u := houseUpfront(card.Price, card.Advance, card.Deposit, card.fees.AgentFee)
		d.UpfrontOf = &u
	} else {
		// the reader's language, else Chinese for Chinese readers, else English
		if lang == "zh-Hant" {
			d.SaleNote = coalesceStr(c.SaleNote[lang], c.SaleNote["zh"], c.SaleNote["en"])
		} else {
			d.SaleNote = coalesceStr(c.SaleNote[lang], c.SaleNote["en"], c.SaleNote["zh"])
		}
	}
	// where: a building's point; a house's circle, and its street only (FY15)
	d.Point = HousePoint{Lat: card.shown[0], Lng: card.shown[1]}
	if !exact {
		d.Point.Circle = houseCircleM
	}
	if showPhone && phone != "" {
		d.Phone = true
		var m map[string]string
		_ = json.Unmarshal(msgrs, &m)
		d.Messenger = []string{}
		for _, k := range houseMessengers {
			if m[k] != "" {
				d.Messenger = append(d.Messenger, k)
			}
		}
	}
	if d.Messenger == nil {
		d.Messenger = []string{}
	}
	// ended: the page says so, the first picture alone, no contact (FY19)
	switch {
	case status == "removed":
		d.Ended = "removed"
	case status == "folded":
		d.Ended = "folded"
	case card.Phase == "done" || card.Phase == "off" || card.Phase == "expired":
		d.Ended = card.Phase
	case !expires.After(time.Now()):
		d.Ended = "expired"
	}
	if d.Ended != "" && !own {
		if len(d.AllPhotos) > 1 {
			d.AllPhotos = d.AllPhotos[:1]
		}
		// a home not built yet may have nothing but what it will look like
		keep := []PostPhoto{}
		if len(d.AllPhotos) == 0 && len(d.Renders) > 0 {
			keep = d.Renders[:1]
		}
		d.PlansList, d.Renders, d.Phone, d.Messenger = []PostPhoto{}, keep, false, []string{}
	}
	if d.AllPhotos == nil {
		d.AllPhotos = []PostPhoto{}
	}
	d.Videos = []PostMedia{}
	if d.Ended == "" || own {
		if d.Videos, err = houseVideoMedia(ctx, a.DB, card.videos, own); err != nil {
			return nil, err
		}
	}
	prows, err := a.DB.Query(ctx, `SELECT price, at FROM house_prices WHERE house_id=$1 ORDER BY at`, card.id)
	if err != nil {
		return nil, err
	}
	if d.Prices, err = pgx.CollectRows(prows, pgx.RowToStructByPos[HousePrice]); err != nil {
		return nil, err
	}
	if at != nil && validLatLng(*at) {
		km := shownKm(*at, card.shown[0], card.shown[1])
		d.DistanceKm = &km
	}
	if err := dressHouses(ctx, a.DB, viewer, []*HouseCard{card}); err != nil {
		return nil, err
	}
	if card.Lister.id != 0 {
		var joined time.Time
		if err := a.DB.QueryRow(ctx, `SELECT c.created_at, (SELECT count(*) FROM house_listings WHERE customer_id = c.id AND published_at IS NOT NULL)
			FROM customers c WHERE c.id=$1`, card.Lister.id).Scan(&joined, &card.Lister.Listed); err != nil {
			return nil, err
		}
		card.Lister.Joined = &joined
	}
	if card.Lister.branch != 0 {
		if err := a.houseStoreNos(ctx, card, c); err != nil {
			return nil, err
		}
	}
	if d.Seen, err = houseSeenOf(ctx, a.DB, card.id); err != nil {
		return nil, err
	}
	col, who := "customer_id", card.Lister.id
	if card.Lister.branch != 0 {
		col, who = "branch_id", card.Lister.branch
	}
	if d.ListerMissed, err = houseListerMissed(ctx, a.DB, col, who); err != nil {
		return nil, err
	}
	// what the same kind asks in its building (FY77), how far it is from
	// where the reader often goes (FY78)
	if d.Ended == "" {
		hr, err := a.houseRulesKept(ctx)
		if err != nil {
			return nil, err
		}
		if d.Same, err = houseSameOf(ctx, a.DB, hr, card); err != nil {
			return nil, err
		}
	}
	if d.Places, err = housePlacesKm(ctx, a.DB, viewer, card); err != nil {
		return nil, err
	}
	if own {
		mine.Status, mine.ExpiresAt, mine.Talking = status, expires, talking
		if mine.Flags == nil {
			mine.Flags = []string{}
		}
		if mine.PostID, err = houseFedOf(ctx, a.DB, card.id); err != nil {
			return nil, err
		}
		d.Mine = &mine
	} else if viewer != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE house_id=$1 AND customer_id=$2), 0),
				coalesce((SELECT what FROM house_gone WHERE house_id=$1 AND customer_id=$2), '')`, card.id, viewer).
			Scan(&d.MyThread, &d.MyGone); err != nil {
			return nil, err
		}
		vrows, err := a.DB.Query(ctx, `SELECT `+houseViewingCols+` FROM house_viewings v JOIN house_listings h ON h.id = v.house_id
			LEFT JOIN users u ON u.id = h.agent_user_id LEFT JOIN house_feedback f ON f.viewing_id = v.id
			WHERE v.house_id=$1 AND v.customer_id=$2 AND (v.state IN ('asked', 'offered', 'confirmed') AND v.at > now()
				OR v.state = 'confirmed' AND f.viewing_id IS NULL AND v.at > now() - interval '7 days')
			ORDER BY v.at DESC LIMIT 1`, card.id, viewer)
		if err != nil {
			return nil, err
		}
		if vs, err := pgx.CollectRows(vrows, a.scanHouseViewing); err != nil {
			return nil, err
		} else if len(vs) > 0 {
			d.MyViewing = vs[0]
			if err := dressHouseViewings(ctx, a.DB, vs, func(*HouseViewing) bool { return true }); err != nil {
				return nil, err
			}
		}
		if d.Ended == "" {
			if _, err := a.DB.Exec(ctx, `WITH v AS (INSERT INTO house_views (house_id, customer_id) VALUES ($1, $2) ON CONFLICT DO NOTHING RETURNING 1)
				UPDATE house_listings SET views = views + (SELECT count(*) FROM v) WHERE id=$1`, card.id, viewer); err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

// houseStoreNos fills in a store's numbers on its home's page (FY56): the
// store's (its brand's) and that of who handles it, with where one looks
// them up; and since when the store lists, and how many.
func (a *App) houseStoreNos(ctx context.Context, card *HouseCard, c *HouseCountry) error {
	l := &card.Lister
	var joined time.Time
	if err := a.DB.QueryRow(ctx, `SELECT b.created_at, (SELECT count(*) FROM house_listings WHERE branch_id = b.id AND published_at IS NOT NULL)
		FROM branches b WHERE b.id=$1`, l.branch).Scan(&joined, &l.Listed); err != nil {
		return err
	}
	l.Joined = &joined
	rows, err := a.DB.Query(ctx, `SELECT coalesce(brand_id, 0), number, checked_at FROM house_licenses WHERE brand_id=$1 OR user_id=$2`, l.brand, l.agent)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var brand int64
		x := &HouseLicense{URL: c.AgentCheckURL}
		if err := rows.Scan(&brand, &x.Number, &x.Checked); err != nil {
			return err
		}
		// checked a year ago is no longer checked (FY56)
		if x.Checked != nil && time.Since(*x.Checked) > 365*24*time.Hour {
			x.Checked = nil
		}
		if brand != 0 {
			x.Name = c.AgentNoName
			l.StoreNo = x
		} else if l.Agent != nil {
			x.Name = c.StaffNoName
			l.Agent.No = x
		}
	}
	return rows.Err()
}

func coalesceStr(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// houseVideoMedia are a home's videos that can be watched: made and let
// out by the model (its owner sees those on their way too).
func houseVideoMedia(ctx context.Context, q Querier, list []HouseVideo, own bool) ([]PostMedia, error) {
	out := []PostMedia{}
	for _, hv := range list {
		v, err := scanVideo(q.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1`, hv.ID))
		if err == errVideoNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !own && (v.state != "ready" || v.held()) {
			continue
		}
		out = append(out, v.mediaOf(PostMedia{W: v.w, H: v.h}, ""))
	}
	return out, nil
}

// ---- the owner's own (我的房源) ----

// MyHouse is a home in its owner's list.
type MyHouse struct {
	*HouseCard
	Status    string    `json:"status"`
	Flags     []string  `json:"flags"`
	ExpiresAt time.Time `json:"expires_at"`
	Views     int       `json:"views"`
	Favs      int       `json:"favs"`
	Chats     int       `json:"chats"`
	Reveals   int       `json:"reveals"`
	Unread    int       `json:"unread"`
	// Check: where its papers are (homes_verify.go): draft, pending, ok, refused
	Check string `json:"check,omitempty"`
}

// MyHouses are a customer's homes: up (live), waiting, ended, or all.
func (a *App) MyHouses(ctx context.Context, customerID int64, tab string) ([]*MyHouse, error) {
	where := map[string]string{
		"live":    `h.status IN ('published', 'folded') AND h.phase IN ('open', 'talking')`,
		"pending": `h.status = 'pending'`,
		"ended":   `(h.phase IN ('done', 'off', 'expired') OR h.status = 'removed')`,
	}[tab]
	if where == "" {
		where = "true"
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+`, h.status, h.flags, h.expires_at, h.views, h.favs, h.chats, h.reveals,
			(SELECT coalesce(sum(t.other_unread), 0) FROM deal_threads t WHERE t.house_id = h.id), coalesce((SELECT c.status FROM house_checks c WHERE c.house_id = h.id ORDER BY c.id DESC LIMIT 1), '')
		FROM house_listings h WHERE h.customer_id=$1 AND h.status <> 'deleted' AND `+where+` ORDER BY h.id DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	var cards []*HouseCard
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*MyHouse, error) {
		m := &MyHouse{}
		c, err := scanHouseCardWith(r, &m.Status, &m.Flags, &m.ExpiresAt, &m.Views, &m.Favs, &m.Chats, &m.Reveals, &m.Unread, &m.Check)
		if err != nil {
			return nil, err
		}
		m.HouseCard = c
		if c.Phase != "done" && c.Phase != "off" && !m.ExpiresAt.After(time.Now()) {
			c.Phase = "expired"
		}
		cards = append(cards, c)
		return m, nil
	})
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []*MyHouse{}
	}
	return list, dressHouses(ctx, a.DB, customerID, cards)
}
