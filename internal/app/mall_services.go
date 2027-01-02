package app

import (
	"context"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"
)

// "到店服务" in the marketplace (docs/BOOKING_DESIGN.md §13,
// docs/MALL_LISTS_DESIGN.md): stores that take bookings (hair, nails, skin,
// massage, pets…) and places one walks into (billiards, karaoke), nearest
// first. A card says what the store does, for how long and how much, and the
// next times free for it: a tap on one books it. The stores are not in the
// delivery list unless they deliver too; the licence rules of their country
// apply (§9 of SERVICE_DESIGN). Prices and times are read, never worked out
// here (LB1, LB3).

// MallServiceQuery is what the customer asks for.
type MallServiceQuery struct {
	At *LatLng
	// Listing by city instead of around a point.
	CountryCode, City string
	// Industry narrows to a kind (hair, nails, skin, massage, pet).
	Industry string
	// Q searches the stores' names and their services', in every language.
	Q string
	// Today: with a time free today (or a place open today); Home: comes to
	// homes; Licensed: with a checked licence.
	Today, Home, Licensed bool
	// Sort is "" (nearest; in a city the most reviewed) or "rating".
	Sort string
	Lang string
	// Limit is how many cards are wanted (0: all the list has): the few
	// under the marketplace's "全部" and in its search.
	Limit int
	// Ads: a browser asks, at a spot: the places for ads are held (TG1,
	// TG10)
	Ads bool

	anywhere bool // every city: the page a search engine reads (seo_services.go)
}

// MallServiceList is the list with what its filters need.
type MallServiceList struct {
	Stores []MallService `json:"stores"`
	// Industries are the kinds of store there are around, whatever is
	// picked, so that none of them opens on an empty list.
	Industries []MallIndustry `json:"industries"`
	// Later is how many stores the filter Today left out: they have no time
	// free today.
	Later int `json:"later"`
	// Total is how many stores the list has when nothing limits it.
	Total int `json:"total"`
}

// MallIndustry is a kind of service store with how many there are.
type MallIndustry struct {
	Key string `json:"key"`
	N   int    `json:"n"`
}

// MallService is one store card of the list.
type MallService struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	NameTr    string `json:"name_tr,omitempty"`
	LogoURL   string `json:"logo_url"`
	CoverURL  string `json:"cover_url"`
	Industry  string `json:"industry"`
	City      string `json:"city"`
	District  string `json:"district"`
	Currency  string `json:"currency"`
	DistanceM *int   `json:"distance_m"`
	New       bool   `json:"new"`
	// Rating is the store's score under the platform's rules (rating.go);
	// RatingDefault: the default one. Reviews is every review.
	Rating        *float64 `json:"rating"`
	RatingDefault bool     `json:"rating_default"`
	Reviews       int      `json:"reviews"`
	// Staff is how many people can be booked; StaffWord what the store calls
	// them, in Chinese (发型师), "" in other languages.
	Staff     int    `json:"staff"`
	StaffWord string `json:"staff_word,omitempty"`
	// Licensed names the store's checked licences.
	Licensed []string `json:"licensed"`
	// Home: the store comes to homes (上门, §5.9); Visit: it serves at the store.
	Home  bool `json:"home"`
	Visit bool `json:"visit"`
	// Lines are two of its services: the shortest one guests book
	// themselves, which the times are of, and the first other one on its
	// page; in a search the ones found.
	Lines []MallServiceLine `json:"lines"`
	// Looked says the times were looked up: the first stores of a list only.
	Looked bool `json:"looked"`
	// Paused: the store takes no bookings now.
	Paused bool `json:"paused,omitempty"`
	// Day is the day of Times or Classes, InDays how many days from today;
	// "" when there is none.
	Day    string `json:"day"`
	InDays int    `json:"in_days"`
	// Times are the first times free that day ("15:30"); Where they are:
	// visit or home.
	Times []string `json:"times"`
	Where string   `json:"where,omitempty"`
	// Classes are the next classes that day with seats left.
	Classes []MallClass `json:"classes"`
	// Venue: tables charged by the time used, nothing to book.
	Venue *MallVenue `json:"venue,omitempty"`
	// Ad: the card holds a place for an ad (竞价推广, TG9)
	Ad *MallAd `json:"ad,omitempty"`

	branch *Branch
	items  []*Item // what guests may book themselves here, in the page's order
	hits   map[int64]bool
	kinds  []*ResourceKind
	slot   *Item // the service Times are of
	lead   int64 // the one Times or Classes are of: the card's first line
}

// MallServiceLine is a service on a card.
type MallServiceLine struct {
	ID      int64  `json:"id"` // 0 a kind of table
	Name    string `json:"name"`
	NameEn  string `json:"name_en"`
	NameTr  string `json:"name_tr,omitempty"`
	Minutes int    `json:"minutes"`
	Price   int64  `json:"price"`
	// From: the price is where it starts ("₱300 起").
	From bool `json:"from"`
	// Class: seats of a session; Table: the price of so many minutes.
	Class bool `json:"class,omitempty"`
	Table bool `json:"table,omitempty"`
}

// MallClass is a session with seats left.
type MallClass struct {
	ID   int64  `json:"id"`
	At   string `json:"at"` // "10:30", the store's time
	Left int    `json:"left"`
}

// MallVenue is a place's tables now.
type MallVenue struct {
	Tables int `json:"tables"`
	Free   int `json:"free"`
	// Open: taking guests now; else OpensAt, today unless Tomorrow.
	Open     bool   `json:"open"`
	OpensAt  string `json:"opens_at,omitempty"`
	Tomorrow bool   `json:"tomorrow,omitempty"`
}

const (
	mallServiceMax = 60
	// mallServiceFree is how many cards say when they are free (it takes a
	// look at each one's diary); all of them when only today's are asked for.
	mallServiceFree = 20
	// mallServiceTimes is how many times a card shows
	mallServiceTimes = 3
	mallClassTimes   = 2
	// mallServiceLines is how many services a card names
	mallServiceLines = 2
	// mallClassDays is how far ahead a class is looked for
	mallClassDays = 7
	// mallServiceAtOnce is how many diaries are looked at side by side
	mallServiceAtOnce = 4
	freeCacheTTL      = time.Minute
)

// freeCache keeps a store's first free times for a minute: the list is read
// often and a diary does not change that fast.
var freeCache sync.Map // "branch:item" → freeAt

type freeAt struct {
	day   string
	times []string
	until time.Time
}

// MallServices lists the stores that take bookings around a spot or in a city.
func (a *App) MallServices(ctx context.Context, q MallServiceQuery) (*MallServiceList, error) {
	if q.Limit < 0 {
		return nil, ErrValidation("invalid limit")
	}
	out := &MallServiceList{Stores: []MallService{}, Industries: []MallIndustry{}}
	list, err := a.mallServiceFind(ctx, q, out)
	if err != nil || len(list) == 0 {
		return out, err
	}
	if q.At == nil {
		// a city: the most reviewed first
		sort.SliceStable(list, func(i, j int) bool { return list[i].Reviews > list[j].Reviews })
	} else {
		sort.SliceStable(list, func(i, j int) bool { return *list[i].DistanceM < *list[j].DistanceM })
	}
	if q.Sort == "rating" {
		sort.SliceStable(list, func(i, j int) bool {
			if x, y := *list[i].Rating, *list[j].Rating; x != y {
				return x > y
			}
			// the same score: a default one last (rating.go)
			return !list[i].RatingDefault && list[j].RatingDefault
		})
	}
	if len(list) > mallServiceMax {
		list = list[:mallServiceMax]
	}
	if list, err = a.mallServiceItems(ctx, list); err != nil {
		return nil, err
	}
	out.Total = len(list)
	if q.Limit > 0 && !q.Today && len(list) > q.Limit {
		list = list[:q.Limit] // counted, not shown
	}
	n := min(len(list), mallServiceFree)
	if q.Today {
		n = len(list)
	}
	if err := a.mallServiceSoon(ctx, list[:n]); err != nil {
		return nil, err
	}
	if q.Today {
		all := len(list)
		list = slices.DeleteFunc(list, func(s *MallService) bool { return !s.today() })
		out.Later = all - len(list)
		if out.Total = len(list); q.Limit > 0 && len(list) > q.Limit {
			list = list[:q.Limit]
		}
	}
	if err := a.mallServiceNames(ctx, list, q.Lang); err != nil {
		return nil, err
	}
	for _, s := range list {
		out.Stores = append(out.Stores, *s)
	}
	// not among the few under "全部" (Limit), nor in a search
	if q.Ads && q.At != nil && q.Limit == 0 && q.Sort == "" && strings.TrimSpace(q.Q) == "" && len(out.Stores) > 0 {
		out.Stores, err = a.tgServiceAds(ctx, out.Stores[0].branch.CountryCode, out.Stores)
	}
	return out, err
}

// mallServiceFind finds the stores that pass the query, but for their free
// times; the kinds of store around go to out.
func (a *App) mallServiceFind(ctx context.Context, q MallServiceQuery, out *MallServiceList) ([]*MallService, error) {
	if q.Industry != "" && industryByKey(q.Industry) == nil {
		return nil, ErrValidation("not a kind of service store")
	}
	if q.Sort != "" && q.Sort != "rating" {
		return nil, ErrValidation("sort is rating or empty")
	}
	where, order := "", "b.id"
	args := []any{}
	if q.At != nil {
		at := *q.At
		if !validLatLng(at) {
			return nil, ErrValidation("invalid coordinates")
		}
		lngReach := mallReachDeg / math.Max(0.2, math.Cos(at[0]*math.Pi/180))
		where = `b.lat BETWEEN $2 AND $3 AND b.lng BETWEEN $4 AND $5`
		order = `power(b.lat - $6, 2) + power((b.lng - $7) * $8, 2), b.id`
		args = append(args, at[0]-mallReachDeg, at[0]+mallReachDeg, at[1]-lngReach, at[1]+lngReach, at[0], at[1], math.Cos(at[0]*math.Pi/180))
	} else if q.anywhere {
		where, order = "true", "rv.n DESC, b.id"
	} else {
		if q.CountryCode == "" && q.City == "" {
			return nil, ErrValidation("a position or a city is required")
		}
		// a city alone, as the mall's list takes it (review 5b80f72 B28b-2)
		where = `($2 = '' OR upper(b.country_code) = upper($2)) AND ($3 = '' OR b.city = $3)`
		args = append(args, q.CountryCode, q.City)
		// the most reviewed first, as the list shows them (B28b-3)
		order = `rv.n DESC, b.id`
	}
	// the store's score, under the platform's rules (rating.go)
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	type found struct {
		logo, cover     string
		isNew           bool
		staff           int
		reviews, recent int
		rating          float64
	}
	byID := map[int64]found{}
	ids := []int64{}
	err = rowsEach(ctx, a.DB, `SELECT b.id, b.logo_url, b.cover_url, `+newStoreSQL+`,
			(SELECT count(*) FROM service_staff s WHERE s.branch_id = b.id AND s.active AND s.online), rv.n, rv.recent, rv.stars
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		CROSS JOIN LATERAL (SELECT count(*) AS n, count(*) FILTER (WHERE r.created_at >= $1) AS recent,
			coalesce(round(avg(r.rating) FILTER (WHERE r.created_at >= $1), 1), 0)::float8 AS stars
			FROM reviews r WHERE r.branch_id = b.id) rv
		WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND fee_locked(m.id) IS NULL
			AND b.mall_listed AND NOT b.mall_hidden
			AND b.opened_at IS NOT NULL AND b.service_modes && ARRAY['visit', 'home'] AND `+licensedSQL+` AND `+where+`
			-- something to book and someone to do it, or tables to walk in
			-- to, before the cut is made (review 5b80f72 B28b-3)
			AND (EXISTS (SELECT 1 FROM menu_items i WHERE i.branch_id = b.id AND `+mallBookableSQL+`
					AND (i.staff_need = 0 OR EXISTS (SELECT 1 FROM service_staff s WHERE s.branch_id = b.id AND s.active AND s.online)))
				OR EXISTS (SELECT 1 FROM resource_kinds k JOIN resources r ON r.kind_id = k.id AND r.active
					WHERE k.branch_id = b.id AND NOT k.archived AND k.timed IS NOT NULL))
		ORDER BY `+order+` LIMIT `+strconv.Itoa(mallCandidateCap), append([]any{rules.since(time.Now())}, args...), func(r pgx.Rows) error {
		var id int64
		var f found
		if err := r.Scan(&id, &f.logo, &f.cover, &f.isNew, &f.staff, &f.reviews, &f.recent, &f.rating); err != nil {
			return err
		}
		byID[id] = f
		ids = append(ids, id)
		return nil
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	// the countries the platform turned home visits off in
	homeOff := map[string]bool{}
	if err := rowsEach(ctx, a.DB, `SELECT country_code FROM home_countries WHERE NOT enabled`, nil, func(r pgx.Rows) error {
		var c string
		err := r.Scan(&c)
		homeOff[c] = true
		return err
	}); err != nil {
		return nil, err
	}
	list, count := []*MallService{}, map[string]int{}
	err = rowsEach(ctx, a.DB, `SELECT `+branchCols+` FROM branches WHERE id = ANY($1) ORDER BY id`, []any{ids}, func(r pgx.Rows) error {
		b, err := scanBranch(r)
		if err != nil {
			return err
		}
		f := byID[b.ID]
		s := &MallService{Slug: b.Slug, Name: b.Name, NameEn: b.NameEn, LogoURL: f.logo, CoverURL: f.cover, Industry: b.BusinessType,
			City: b.City, District: b.District, Currency: b.Currency, New: f.isNew, Reviews: f.reviews, Staff: f.staff,
			Licensed: []string{}, Lines: []MallServiceLine{}, Times: []string{}, Classes: []MallClass{}, branch: b}
		if industryByKey(s.Industry) == nil {
			s.Industry = "service" // sells services beside something else
		}
		s.Visit = b.SellsVisit()
		s.Home = b.SellsHome() && !homeOff[strings.ToUpper(b.CountryCode)] && homeReviewed(b)
		if !s.Visit && !s.Home {
			return nil // comes only to homes, and may not now
		}
		score, def := rules.score(f.rating, f.recent)
		s.Rating, s.RatingDefault = &score, def
		if q.At != nil {
			d := int(math.Round(metresBetween(*q.At, *b.latLng())))
			if d > mallNearM {
				return nil
			}
			s.DistanceM = &d
		}
		count[s.Industry]++
		if (q.Industry == "" || s.Industry == q.Industry) && (!q.Home || s.Home) {
			list = append(list, s)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, ind := range serviceIndustries {
		if n := count[ind.Key]; n > 0 {
			out.Industries = append(out.Industries, MallIndustry{ind.Key, n})
		}
	}
	if err := mallServiceLicences(ctx, a.DB, list, q.Lang); err != nil {
		return nil, err
	}
	if q.Licensed {
		list = slices.DeleteFunc(list, func(s *MallService) bool { return len(s.Licensed) == 0 })
	}
	if text := strings.TrimSpace(q.Q); text != "" {
		return mallServiceSearch(ctx, a.DB, list, text)
	}
	return list, nil
}

// mallBookableSQL is a service (i) guests may book themselves (bookable).
const mallBookableSQL = `i.kind = 'service' AND i.published AND NOT i.archived AND NOT i.sold_out AND i.online_bookable`

func mallServiceIDs(list []*MallService) []int64 {
	ids := make([]int64, len(list))
	for i, s := range list {
		ids[i] = s.branch.ID
	}
	return ids
}

// mallServiceLicences names the stores' checked licences.
func mallServiceLicences(ctx context.Context, q Querier, list []*MallService, lang string) error {
	if len(list) == 0 {
		return nil
	}
	names := map[int64][]string{}
	err := rowsEach(ctx, q, `SELECT bl.branch_id, CASE WHEN $2 OR lr.name_en = '' THEN lr.name ELSE lr.name_en END
		FROM branch_licences bl JOIN licence_rules lr ON lr.id = bl.rule_id
		WHERE bl.branch_id = ANY($1) AND bl.status = 'verified' AND lr.active ORDER BY lr.id`,
		[]any{mallServiceIDs(list), lang == "zh" || lang == "zh-Hant"}, func(r pgx.Rows) error {
			var id int64
			var n string
			err := r.Scan(&id, &n)
			names[id] = append(names[id], n)
			return err
		})
	for _, s := range list {
		if l := names[s.branch.ID]; l != nil {
			s.Licensed = l
		}
	}
	return err
}

// mallServiceSearch keeps the stores whose name, or a service of theirs,
// has the words, in any of the languages it is written in; hits are the
// services found.
func mallServiceSearch(ctx context.Context, q Querier, list []*MallService, text string) ([]*MallService, error) {
	if len(list) == 0 {
		return list, nil
	}
	named, hits := map[int64]bool{}, map[int64]map[int64]bool{}
	err := rowsEach(ctx, q, `SELECT b.id, 0::bigint FROM branches b WHERE b.id = ANY($1) AND (b.name ILIKE $2 OR b.name_en ILIKE $2)
		UNION ALL SELECT x.entity_id, 0 FROM content_translations x
			WHERE x.entity = 'branch' AND x.field = 'name' AND x.entity_id = ANY($1) AND x.text ILIKE $2
		UNION ALL SELECT i.branch_id, i.id FROM menu_items i WHERE i.branch_id = ANY($1) AND `+mallBookableSQL+`
			AND (i.name ILIKE $2 OR i.name_en ILIKE $2)
		UNION ALL SELECT i.branch_id, i.id FROM content_translations x JOIN menu_items i ON i.id = x.entity_id AND `+mallBookableSQL+`
			WHERE x.entity = 'item' AND x.field = 'name' AND x.branch_id = ANY($1) AND x.text ILIKE $2
		UNION ALL SELECT k.branch_id, 0 FROM resource_kinds k WHERE k.branch_id = ANY($1) AND NOT k.archived AND k.timed IS NOT NULL
			AND (k.name ILIKE $2 OR k.name_en ILIKE $2)`, []any{mallServiceIDs(list), like(text)}, func(r pgx.Rows) error {
		var store, item int64
		if err := r.Scan(&store, &item); err != nil {
			return err
		}
		if named[store] = true; item != 0 {
			if hits[store] == nil {
				hits[store] = map[int64]bool{}
			}
			hits[store][item] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := []*MallService{}
	for _, s := range list {
		if named[s.branch.ID] {
			s.hits = hits[s.branch.ID]
			out = append(out, s)
		}
	}
	return out, nil
}

// mallServiceItems reads what the stores' guests book themselves, and the
// tables of the places; a store left with neither is dropped.
func (a *App) mallServiceItems(ctx context.Context, list []*MallService) ([]*MallService, error) {
	byStore, byItem := map[int64]*MallService{}, map[int64]*Item{}
	for _, s := range list {
		byStore[s.branch.ID] = s
	}
	err := rowsEach(ctx, a.DB, `SELECT i.branch_id, i.id, i.name, i.name_en, i.price, i.dur_do, i.dur_wait, i.dur_do2, i.price_from, i.staff_need,
			i.book_shape, i.svc_where, COALESCE((SELECT json_agg(json_build_object('level_id', p.level_id, 'price', p.price))
				FROM item_level_prices p WHERE p.item_id = i.id), '[]')
		FROM menu_items i LEFT JOIN menu_categories c ON c.id = i.category_id
		WHERE i.branch_id = ANY($1) AND `+mallBookableSQL+` ORDER BY c.sort, c.id, i.sort, i.id`, []any{mallServiceIDs(list)}, func(r pgx.Rows) error {
		var store int64
		it := &Item{Kind: ItemService, Published: true, Service: &ServiceSpec{OnlineBookable: true}}
		sp := it.Service
		if err := r.Scan(&store, &it.ID, &it.Name, &it.NameEn, &it.Price, &sp.DurDo, &sp.DurWait, &sp.DurDo2, &sp.PriceFrom, &sp.StaffNeed,
			&sp.BookShape, &sp.Where, &sp.LevelPrices); err != nil {
			return err
		}
		s := byStore[store]
		if (sp.StaffNeed == 0 || s.Staff > 0) && (s.Visit && sp.at(WhereVisit) || s.Home && sp.at(WhereHome)) {
			s.items = append(s.items, it)
			byItem[it.ID] = it
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(byItem))
	for id := range byItem {
		ids = append(ids, id)
	}
	err = rowsEach(ctx, a.DB, `SELECT g.item_id, g.id, g.min_select, g.max_select, o.id, o.price_delta, o.extra_min, o.preset
		FROM option_groups g JOIN options o ON o.group_id = g.id
		WHERE g.item_id = ANY($1) AND NOT o.sold_out ORDER BY g.sort, g.id, o.sort, o.id`, []any{ids}, func(r pgx.Rows) error {
		var item int64
		var g OptionGroup
		var o Option
		if err := r.Scan(&item, &g.ID, &g.MinSelect, &g.MaxSelect, &o.ID, &o.PriceDelta, &o.ExtraMin, &o.Preset); err != nil {
			return err
		}
		it := byItem[item]
		if n := len(it.Groups); n == 0 || it.Groups[n-1].ID != g.ID {
			it.Groups = append(it.Groups, g)
		}
		last := &it.Groups[len(it.Groups)-1]
		last.Options = append(last.Options, o)
		return nil
	})
	if err != nil {
		return nil, err
	}
	venues := map[int64]bool{}
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT branch_id FROM resource_kinds WHERE branch_id = ANY($1) AND NOT archived AND timed IS NOT NULL`,
		[]any{mallServiceIDs(list)}, func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			venues[id] = true
			return err
		}); err != nil {
		return nil, err
	}
	out := list[:0]
	for _, s := range list {
		if venues[s.branch.ID] && s.Visit {
			kinds, err := loadResourceKinds(ctx, a.DB, s.branch.ID)
			if err != nil {
				return nil, err
			}
			for _, k := range kinds {
				if k.Timed != nil && slices.ContainsFunc(k.Resources, func(r Resource) bool { return r.Active }) {
					s.kinds = append(s.kinds, k)
				}
			}
		}
		if len(s.items) > 0 || len(s.kinds) > 0 {
			out = append(out, s)
		}
	}
	return out, nil
}

// bookPreset are the choices a service starts with on its booking page
// (presetOptions in web/src/service.ts): the ones marked to start with, else
// the first of each group that needs one.
func bookPreset(it *Item) []int64 {
	out := []int64{}
	for _, g := range it.Groups {
		pre, first := []int64{}, int64(0)
		for _, o := range g.Options {
			if o.SoldOut {
				continue
			}
			if first == 0 {
				first = o.ID
			}
			if o.Preset && (g.MaxSelect == 0 || len(pre) < g.MaxSelect) {
				pre = append(pre, o.ID)
			}
		}
		if len(pre) == 0 && g.MinSelect > 0 && first != 0 {
			pre = append(pre, first)
		}
		out = append(out, pre...)
	}
	return out
}

// presetMinutes is how long a service takes with the choices it starts with,
// as the store's page says it.
func presetMinutes(it *Item) int { return svcMinutes(it) + extraMin(it, bookPreset(it)) }

// shortest is the shortest of a store's services guests book themselves, of
// two alike the cheaper, then the first on its page: the one the soonest
// times are of (LB3). nil when there is none.
func shortest(items []*Item) *Item {
	var best *Item
	for _, it := range items {
		if best == nil || shorter(it, best) {
			best = it
		}
	}
	return best
}

// shorter says x takes less time than y, or the same for less money: the
// store's page (bookingSoon) goes by it too.
func shorter(x, y *Item) bool {
	if a, b := presetMinutes(x), presetMinutes(y); a != b {
		return a < b
	}
	return x.Price < y.Price
}

// atTime says the service is booked by the time, with people or a table.
func atTime(it *Item) bool { return it.Service != nil && it.Service.BookShape != ShapeClass }

// today says a guest may come today: a time or a session free, or a place
// open now or later today.
func (s *MallService) today() bool {
	if s.Day != "" {
		return s.InDays == 0
	}
	return s.Venue != nil && !s.Paused && (s.Venue.Open || !s.Venue.Tomorrow)
}

// mallServiceSoon looks up the next times of each store, the classes' next
// sessions and the tables free now.
func (a *App) mallServiceSoon(ctx context.Context, list []*MallService) error {
	now := time.Now()
	// what a card is of: in a search the services found, else all of them
	pool := func(s *MallService) []*Item {
		if len(s.hits) == 0 {
			return s.items
		}
		found := slices.DeleteFunc(slices.Clone(s.items), func(it *Item) bool { return !s.hits[it.ID] })
		if len(found) == 0 {
			return s.items
		}
		return found
	}
	var taught []*MallService
	for _, s := range list {
		s.Looked = true
		s.Paused = !s.branch.takesOrders()
		if lead := shortest(pool(s)); lead != nil && !atTime(lead) && !s.Paused {
			taught = append(taught, s)
		}
	}
	if err := a.mallServiceClasses(ctx, taught, pool, now); err != nil {
		return err
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(mallServiceAtOnce)
	for _, s := range list {
		if s.Paused {
			continue
		}
		g.Go(func() error {
			if len(s.kinds) > 0 {
				if err := a.venueNow(gctx, s, now); err != nil {
					return err
				}
			}
			if len(s.Classes) > 0 {
				return nil
			}
			s.slot = shortest(slices.DeleteFunc(slices.Clone(pool(s)), func(it *Item) bool { return !atTime(it) }))
			if s.slot == nil {
				return nil
			}
			s.lead = s.slot.ID
			f, err := a.soonest(gctx, s.branch, s.slot, s.slotWhere())
			if err != nil || f.day == "" {
				return err
			}
			s.Day, s.Times, s.Where = f.day, f.times, s.slotWhere()
			s.InDays = daysFrom(now.In(s.branch.location()), f.day)
			return nil
		})
	}
	return g.Wait()
}

// slotWhere is where the service the times are of is done: at the store when
// it can be.
func (s *MallService) slotWhere() string {
	if s.Visit && s.slot.Service.at(WhereVisit) {
		return WhereVisit
	}
	return WhereHome
}

// daysFrom is how many days day ("2006-01-02") is after t's.
func daysFrom(t time.Time, day string) int {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0
	}
	return int(d.Sub(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
}

// soonest are a store's first times free for a service with the choices it
// starts with, today or tomorrow, as its booking page offers them: what the
// marketplace's list and the store's page say (LB3). None when a guest cannot
// book it alone.
func (a *App) soonest(ctx context.Context, b *Branch, it *Item, where string) (freeAt, error) {
	key := strconv.FormatInt(b.ID, 10) + ":" + strconv.FormatInt(it.ID, 10) + where
	if v, ok := freeCache.Load(key); ok {
		if f := v.(freeAt); time.Now().Before(f.until) {
			return f, nil
		}
	}
	days, err := a.slots(ctx, a.DB, b, SlotsInput{From: time.Now().In(b.location()).Format("2006-01-02"), Days: 2, Where: where,
		first: mallServiceTimes, Lines: []ServiceLineInput{{Guest: 1, ItemID: it.ID, OptionIDs: bookPreset(it)}}}, true)
	f := freeAt{until: time.Now().Add(freeCacheTTL)}
	if err != nil {
		if _, ok := err.(*Error); !ok {
			return f, err
		}
	}
	for _, d := range days {
		if len(d.Times) > 0 {
			f.day, f.times = d.Day, d.Times
			break
		}
	}
	freeCache.Store(key, f)
	return f, nil
}

// mallServiceClasses finds the next classes with a seat free, of the first
// day that has one within a week; the card's first line is the first one's.
func (a *App) mallServiceClasses(ctx context.Context, list []*MallService, pool func(*MallService) []*Item, now time.Time) error {
	if len(list) == 0 {
		return nil
	}
	byStore, in := map[int64]*MallService{}, map[int64]bool{}
	for _, s := range list {
		byStore[s.branch.ID] = s
		for _, it := range pool(s) {
			in[it.ID] = true
		}
	}
	return rowsEach(ctx, a.DB, `SELECT `+classCols+` FROM `+classFrom+` WHERE s.branch_id = ANY($1) AND s.starts_at > $2 AND s.starts_at < $3
			AND s.cancelled_at IS NULL AND s.online_seats > 0 ORDER BY s.starts_at, s.id`,
		[]any{mallServiceIDs(list), now, now.AddDate(0, 0, mallClassDays+1)}, func(r pgx.Rows) error {
			c, err := scanClass(r)
			if err != nil {
				return err
			}
			s := byStore[c.BranchID]
			left := min(c.Seats-c.Booked, c.OnlineSeats-c.Online)
			at := c.StartsAt.In(s.branch.location())
			day := at.Format("2006-01-02")
			switch ahead := daysFrom(now.In(s.branch.location()), day); {
			case !in[c.ItemID] || left <= 0 || ahead >= mallClassDays || ahead > s.branch.booking().AheadDays:
				return nil
			case len(s.Classes) == 0:
				s.Day, s.InDays, s.lead = day, ahead, c.ItemID
			case len(s.Classes) == mallClassTimes || day != s.Day:
				return nil
			}
			s.Classes = append(s.Classes, MallClass{ID: c.ID, At: at.Format("15:04"), Left: left})
			return nil
		})
}

// venueNow counts a place's tables and the ones nobody is on now.
func (a *App) venueNow(ctx context.Context, s *MallService, now time.Time) error {
	b := s.branch
	v := &MallVenue{Open: b.isOpen(now)}
	if !v.Open {
		v.OpensAt, v.Tomorrow = b.OpenTime, now.In(b.location()).Format("15:04") >= b.OpenTime
	}
	free, err := a.freeTables(ctx, b.ID, s.kinds, now)
	if err != nil {
		return err
	}
	for _, k := range s.kinds {
		v.Tables += k.activeCount()
		v.Free += free[k.ID]
	}
	s.Venue = v
	return nil
}

// freeTables counts, by kind, a place's tables nobody is on now and none is
// booked for now: the marketplace's card and the store's page say the same.
func (a *App) freeTables(ctx context.Context, branchID int64, kinds []*ResourceKind, now time.Time) (map[int64]int, error) {
	taken := map[int64]bool{}
	use, err := tablesInUse(ctx, a.DB, branchID, 0)
	if err != nil {
		return nil, err
	}
	for _, u := range use {
		taken[u.res] = true
	}
	// booked for now, its guest not here yet
	if err := rowsEach(ctx, a.DB, `SELECT resource_id FROM service_busy WHERE branch_id = $1 AND resource_id IS NOT NULL AND during @> $2::timestamptz`,
		[]any{branchID, now}, func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			taken[id] = true
			return err
		}); err != nil {
		return nil, err
	}
	out := map[int64]int{}
	for _, k := range kinds {
		for _, r := range k.Resources {
			if r.Active && !taken[r.ID] {
				out[k.ID]++
			}
		}
	}
	return out, nil
}

// activeCount is how many tables of a kind are in use by the store at all.
func (k *ResourceKind) activeCount() int {
	n := 0
	for _, r := range k.Resources {
		if r.Active {
			n++
		}
	}
	return n
}

// mallServiceNames writes the cards' two lines and everything else in the
// customer's language.
func (a *App) mallServiceNames(ctx context.Context, list []*MallService, lang string) error {
	zh := lang == "zh" || lang == "zh-Hant"
	bs := make([]*Branch, len(list))
	lines := map[int64]*MallServiceLine{}
	for i, s := range list {
		bs[i] = s.branch
		if zh && s.Staff > 0 {
			s.StaffWord = staffWord(s.branch, lang)
		}
		for _, it := range s.onCard() {
			s.Lines = append(s.Lines, MallServiceLine{ID: it.ID, Name: it.Name, NameEn: it.NameEn, Minutes: presetMinutes(it), Price: it.Price,
				From: svcFrom(it), Class: !atTime(it)})
		}
		for _, k := range s.kinds {
			if len(s.Lines) == mallServiceLines {
				break
			}
			p := k.Timed
			l := MallServiceLine{Name: k.Name, NameEn: k.NameEn, Minutes: p.BlockMin, Price: p.Price, Table: true}
			if len(p.Peaks) > 0 && p.PeakPrice != p.Price {
				l.Price, l.From = min(p.Price, p.PeakPrice), true
			}
			s.Lines = append(s.Lines, l)
		}
		for j := range s.Lines {
			if l := &s.Lines[j]; l.ID != 0 {
				lines[l.ID] = l
			}
		}
	}
	texts, err := storeTexts(ctx, a.DB, lang, bs)
	if err != nil {
		return err
	}
	for _, s := range list {
		s.NameTr = texts[s.branch.textsKey()].Name
	}
	return itemNamesIn(ctx, a.DB, slices.Collect(maps.Keys(lines)), lang, func(id int64, name string) { lines[id].NameTr = name })
}

// onCard are the services a card names: the one its times are of (the
// shortest when it has none), then another one found, else the first on the
// store's page. Tables booked by the time are named with their price (G6),
// not here.
func (s *MallService) onCard() []*Item {
	var out []*Item
	add := func(it *Item) {
		if it != nil && len(out) < mallServiceLines && !slices.Contains(out, it) && it.Service.BookShape != ShapeTimed {
			out = append(out, it)
		}
	}
	found := slices.DeleteFunc(slices.Clone(s.items), func(it *Item) bool { return !s.hits[it.ID] })
	for _, it := range s.items {
		if it.ID == s.lead {
			add(it)
		}
	}
	if s.lead == 0 {
		if add(shortest(found)); len(out) == 0 {
			add(shortest(s.items))
		}
	}
	for _, it := range append(found, s.items...) {
		add(it)
	}
	return out
}
