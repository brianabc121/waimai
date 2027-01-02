package app

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The marketplace: the stores that deliver to where a customer is, on one
// page. A store's delivery areas stay with the merchant; a customer is told
// only what delivery to their spot costs and how long it takes.

const (
	// mallNearM is how far a store that does not deliver to the spot may be
	// and still be listed, after the ones that deliver, marked as such.
	mallNearM = 50000
	// mallReachDeg is a first cut around the customer, a little more than
	// mallNearM (which is more than maxZoneReachM).
	mallReachDeg  = 0.46
	mallMaxStores = 200
)

// MallCategory is a kind of store customers browse by.
type MallCategory struct {
	ID     int64  `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Icon   string `json:"icon"`
	Sort   int    `json:"sort"`
	Active bool   `json:"active"`
	// NameTr is the name in the customer's language, where it differs.
	NameTr string `json:"name_tr,omitempty" db:"-"`
}

// MallBanner is a banner at the top of the marketplace.
type MallBanner struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	TitleEn    string `json:"title_en"`
	Subtitle   string `json:"subtitle"`
	SubtitleEn string `json:"subtitle_en"`
	LinkSlug   string `json:"link_slug"`
	LinkURL    string `json:"link_url"`
	ImageURL   string `json:"image_url"`
	Sort       int    `json:"sort"`
	Active     bool   `json:"active"`
	TitleTr    string `json:"title_tr,omitempty"`
	SubtitleTr string `json:"subtitle_tr,omitempty"`
}

// MallDelivery is what delivery to the customer's spot costs at one store.
type MallDelivery struct {
	Fee        int64 `json:"fee"`
	MinOrder   int64 `json:"min_order"`
	EtaMinutes *int  `json:"eta_minutes"`
}

// MallPromo is a running offer, as the tag on a store card.
type MallPromo struct {
	Kind        string `json:"kind"`
	Threshold   int64  `json:"threshold"`
	Value       int64  `json:"value"`
	MaxDiscount *int64 `json:"max_discount"`
	Name        string `json:"name"`
	NameEn      string `json:"name_en"`
}

// MallDish is a dish that matched a search.
type MallDish struct {
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	NameTr   string `json:"name_tr,omitempty"`
	Price    int64  `json:"price"`
	ImageURL string `json:"image_url"`
}

// MallStore is one store card.
type MallStore struct {
	Slug       string   `json:"slug"`
	Name       string   `json:"name"`
	NameEn     string   `json:"name_en"`
	LogoURL    string   `json:"logo_url"`
	CoverURL   string   `json:"cover_url"`
	Tagline    string   `json:"tagline"`
	Categories []string `json:"categories"`
	Currency   string   `json:"currency"`
	City       string   `json:"city"`
	District   string   `json:"district"`
	// Rating is the store's score under the platform's rules (rating.go):
	// RatingDefault says it is the default one, too few recent reviews.
	Rating        *float64 `json:"rating"`
	RatingDefault bool     `json:"rating_default"`
	// Rated says somebody has reviewed it, lately or not: it is no new store
	// (review d70f746 F12-10)
	Rated        bool `json:"rated"`
	MonthlySales int  `json:"monthly_sales"`
	// Status is open, closed (outside opening hours) or paused.
	Status string `json:"status"`
	// OpensAt is when a closed store opens next ("10:00"), tomorrow or today.
	OpensAt       string `json:"opens_at"`
	OpensTomorrow bool   `json:"opens_tomorrow"`
	Scheduling    bool   `json:"scheduling"`
	// Delivery is nil when the store does not deliver to the spot, or when
	// stores are listed by city and no spot is known.
	Delivery *MallDelivery `json:"delivery"`
	// NoDelivery marks a store near the spot (within mallNearM) that does
	// not deliver there: listed after the others, to browse or pick up.
	NoDelivery bool `json:"no_delivery"`
	Pickup     bool `json:"pickup"`
	// MinOrderFrom is the store's lowest minimum order, shown when listing by city.
	MinOrderFrom int64       `json:"min_order_from"`
	DistanceM    *int        `json:"distance_m"`
	Promos       []MallPromo `json:"promos"`
	Dishes       []MallDish  `json:"dishes"`
	// NameTr is the store's name in the customer's language, when it differs.
	NameTr string `json:"name_tr,omitempty"`
	// New: the store signed up itself and is within its time as a new store.
	New bool `json:"new"`
	// Store is the store's own name, on an outlet of a head office brand
	// (一品湘（BGC 店） is BGC 店's).
	Store string `json:"store,omitempty"`
	// Chain is the head office brand the card is an outlet of: the mall shows
	// one card a brand, its nearest outlet (docs/CHAIN_DESIGN.md §8.3).
	Chain *ChainRef `json:"chain,omitempty"`
	// Ad: the card is at a place for ads, with the token its click and
	// showing come back with (docs/MALL_ADS_DESIGN.md §5.3).
	Ad *MallAd `json:"ad,omitempty"`

	id       int64 // the store's
	branch   *Branch
	brand    *Brand
	lastUsed *time.Time
	// reviews is how many recent reviews the card's rating is of, 0 for the
	// default score (the city lists, citylists.go; the sort by rating)
	reviews int
}

// MallRegionRef says where a point or a store is, in words.
type MallRegionRef struct {
	CountryCode string `json:"country_code"`
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
	District    string `json:"district"`
}

// MallQuery is what the customer asks for.
type MallQuery struct {
	At *LatLng
	// Listing by city instead of around a point.
	CountryCode, City, District string
	// PlazaID lists a city of the plaza: the stores of every city of the
	// addresses merged into it (the city pages, docs/SEO_DESIGN.md §8).
	PlazaID int64
	// All lists every store found, not the first mallMaxStores (a city
	// page pages them itself).
	All      bool
	Category string
	Q        string
	Sort     string // "", distance, rating, fee
	// Filters: open, promo, schedule, pickup.
	Filters []string
	// CustomerID, when someone is logged in, marks the stores they use.
	CustomerID int64
	// Lang names the dishes found in the customer's language.
	Lang string
	// Ads: a customer's browser asks, which holds the auction for the
	// places for ads (docs/MALL_ADS_DESIGN.md §5); the pages for search
	// engines and the city lists never have them (TG10).
	Ads bool
}

// MallList is the answer: the stores that deliver to the spot, then the
// stores within mallNearM that do not (NoDelivery), so a place with few
// stores still has something to show.
type MallList struct {
	// Region is where the spot is, going by the nearest store.
	Region *MallRegionRef `json:"region"`
	Stores []MallStore    `json:"stores"`
	// Frequent are the slugs, among Stores, the customer keeps or ordered from.
	Frequent []string `json:"frequent"`
	// Services is how many stores of 到店服务 a search finds.
	Services int `json:"services,omitempty"`
}

// A store that signed up itself is listed only with what a listing needs
// (docs/MERCHANT_SIGNUP_DESIGN.md §8.4); stores the platform opened, and the
// ones from before, are listed as they were. A new store's card says so.
const mallStoreSQL = `SELECT b.id,
	b.logo_url, b.cover_url, b.tagline,
	coalesce((SELECT array_agg(c.code ORDER BY c.sort, c.id) FROM branch_categories bc JOIN store_categories c ON c.id = bc.category_id
		WHERE bc.branch_id = b.id AND c.active), '{}'),
	` + newStoreSQL + `
	FROM branches b
	JOIN merchants m ON m.id = b.merchant_id
	WHERE ` + mallListedSQL + ` AND `

// mallListedSQL is a store (b, of the merchant m) the mall lists. A merchant
// that can only look for what it owes the platform is not in the mall, like
// a suspended one (docs/PLATFORM_FEE_DESIGN.md §4.10); nor is a store whose
// customers cannot order online (客户端下单 off, docs/MERCHANT_FEATURES_DESIGN.md §22.4).
const mallListedSQL = `b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND fee_locked(m.id) IS NULL
		AND b.mall_listed AND NOT b.mall_hidden AND b.opened_at IS NOT NULL AND (b.delivery_enabled OR b.pickup_enabled)
		AND (m.source <> 'self' OR ` + selfStoreReadySQL + `) AND ` + licensedSQL + ` AND ` + onlineOrdersSQL

// onlineOrdersSQL: customers can order from the store (b) online: 客户端下单
// is on, or it sells no goods and has no such switch (Branch.OnlineOff)
const onlineOrdersSQL = `(feature_on(b.id, 'online_orders') OR cardinality(b.service_modes) > 0
		AND NOT b.service_modes && '{delivery,pickup,dine_in}')`

// mallCardSQL: the store (b) has a card in the mall, a delivery brand it
// shows there (mallCandidates; review 5b80f72 B28b-6).
const mallCardSQL = `EXISTS (SELECT 1 FROM brands mbr WHERE mbr.branch_id = b.id AND mbr.status = 'active' AND mbr.delivery
		AND mbr.mall_visible)`

// mallCandidateCap is how many stores one listing looks at.
var mallCandidateCap = 1000

// mallCandidates loads the listed stores a condition selects, with what a card
// shows. Reviews and sales are counted per brand below, once, since a card is
// a brand's. order says which stores come first when there are more than
// 1000: by a position, the nearest (codex review 979ad91 M13); b.id after it
// makes the cut the same every time. A spatial index comes before a region
// gets near that many.
func (a *App) mallCandidates(ctx context.Context, where, order string, args ...any) ([]*MallStore, error) {
	rows, err := a.DB.Query(ctx, mallStoreSQL+where+` ORDER BY `+order+`b.id LIMIT `+strconv.Itoa(mallCandidateCap), args...)
	if err != nil {
		return nil, err
	}
	type extra struct {
		logo, cover, tagline string
		cats                 []string
		isNew                bool
	}
	byID := map[int64]extra{}
	ids := []int64{}
	for rows.Next() {
		var id int64
		var e extra
		if err := rows.Scan(&id, &e.logo, &e.cover, &e.tagline, &e.cats, &e.isNew); err != nil {
			rows.Close()
			return nil, err
		}
		byID[id] = e
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []*MallStore{}
	if len(ids) == 0 {
		return out, nil
	}
	// Each delivery brand the store shows in the mall is a card of its own
	// (docs/MULTI_BRAND_DESIGN.md §9): its name, logo, reviews and sales; the
	// distance, delivery areas and fees are the store's.
	type brandCard struct {
		brand          *Brand
		reviews, sales int
		rating         float64
	}
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	sales, err := a.monthSales(ctx)
	if err != nil {
		return nil, err
	}
	cards := map[int64][]brandCard{}
	// the reviews of the last months, as the rules count them
	crows, err := a.DB.Query(ctx, `SELECT `+brandCols+`, coalesce(rv.reviews, 0), coalesce(rv.stars, 0)::float8
		FROM brands LEFT JOIN (SELECT r.brand_id AS of_brand, count(*) AS reviews, round(avg(r.rating), 1) AS stars FROM reviews r
			WHERE r.created_at >= $2 AND r.brand_id IN (SELECT x.id FROM brands x WHERE x.branch_id = ANY($1)) GROUP BY r.brand_id) rv ON rv.of_brand = brands.id
		WHERE branch_id = ANY($1) AND status = 'active' AND delivery AND mall_visible
		ORDER BY branch_id, is_main DESC, sort, id`, ids, rules.since(time.Now()))
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var br Brand
		var c brandCard
		if err := crows.Scan(&br.ID, &br.BranchID, &br.Name, &br.NameEn, &br.Code, &br.StoreNo, &br.Slug, &br.DineIn, &br.Delivery,
			&br.IsMain, &br.Color, &br.OpenTime, &br.CloseTime, &br.Paused, &br.MallVisible, &br.Status, &br.Sort, &br.OwnMenu,
			&br.LogoURL, &br.CoverURL, &br.Intro, &br.CreatedAt, &br.ChainBrandID, &c.reviews, &c.rating); err != nil {
			crows.Close()
			return nil, err
		}
		c.brand, c.sales = &br, sales[br.ID]
		cards[br.BranchID] = append(cards[br.BranchID], c)
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, err
	}
	// those somebody has ever reviewed
	var ever []int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(x.id), '{}') FROM brands x
		WHERE x.branch_id = ANY($1) AND EXISTS (SELECT 1 FROM reviews r WHERE r.brand_id = x.id)`, ids).Scan(&ever); err != nil {
		return nil, err
	}
	rated := make(map[int64]bool, len(ever))
	for _, id := range ever {
		rated[id] = true
	}
	brows, err := a.DB.Query(ctx, `SELECT `+branchCols+` FROM branches WHERE id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer brows.Close()
	now := time.Now()
	for brows.Next() {
		store, err := scanBranch(brows)
		if err != nil {
			return nil, err
		}
		e := byID[store.ID]
		for _, c := range cards[store.ID] {
			bc := *store
			b := bc.forBrand(c.brand)
			logo, cover, tagline := e.logo, e.cover, e.tagline
			if c.brand.LogoURL != "" {
				logo = c.brand.LogoURL
			}
			if c.brand.CoverURL != "" {
				cover = c.brand.CoverURL
			}
			if !c.brand.IsMain {
				tagline = c.brand.Intro
			}
			s := &MallStore{id: b.ID, branch: b, brand: c.brand, Slug: b.Slug, Name: b.Name, NameEn: b.NameEn, LogoURL: logo, CoverURL: cover,
				Tagline: tagline, Categories: e.cats, Currency: b.Currency, City: b.City, District: b.District,
				MonthlySales: c.sales, Scheduling: b.SchedulingEnabled, Pickup: b.PickupEnabled, New: e.isNew,
				Promos: []MallPromo{}, Dishes: []MallDish{}, MinOrderFrom: b.MinOrderAmount}
			if s.Categories == nil {
				s.Categories = []string{}
			}
			if c.brand.ChainBrandID != nil {
				s.Store = store.Name
			}
			r, def := rules.score(c.rating, c.reviews)
			s.Rating, s.RatingDefault, s.Rated = &r, def, rated[c.brand.ID]
			if !def {
				s.reviews = c.reviews
			}
			switch {
			case !b.takesOrders():
				s.Status = "paused"
			case b.isOpen(now):
				s.Status = "open"
			default:
				s.Status = "closed"
				s.OpensAt = b.OpenTime
				s.OpensTomorrow = now.In(b.location()).Format("15:04") >= b.OpenTime
			}
			out = append(out, s)
		}
	}
	return out, brows.Err()
}

// mallZones loads the active delivery areas of the listed stores.
func (a *App) mallZones(ctx context.Context, ids []int64) (map[int64][]Zone, error) {
	out := map[int64][]Zone{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT branch_id, fee, min_order, polygon, eta_minutes FROM delivery_zones
		WHERE branch_id = ANY($1) AND active ORDER BY branch_id, sort, id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var bid int64
		var z Zone
		var poly []byte
		if err := rows.Scan(&bid, &z.Fee, &z.MinOrder, &poly, &z.EtaMinutes); err != nil {
			return nil, err
		}
		if poly != nil {
			if err := json.Unmarshal(poly, &z.Polygon); err != nil {
				return nil, wrap("zone polygon", err)
			}
		}
		out[bid] = append(out[bid], z)
	}
	return out, rows.Err()
}

// cardsByStore groups the cards by the store behind them.
func cardsByStore(list []*MallStore) map[int64][]*MallStore {
	out := map[int64][]*MallStore{}
	for _, s := range list {
		out[s.id] = append(out[s.id], s)
	}
	return out
}

func storeIDs(list []*MallStore) []int64 {
	ids := make([]int64, len(list))
	for i, s := range list {
		ids[i] = s.id
	}
	return ids
}

// MallStores answers the marketplace page.
func (a *App) MallStores(ctx context.Context, q MallQuery) (*MallList, error) {
	out := &MallList{Stores: []MallStore{}, Frequent: []string{}}
	var delivers, listed []*MallStore
	if q.At != nil {
		at := *q.At
		if !validLatLng(at) {
			return nil, ErrValidation("invalid coordinates")
		}
		lngReach := mallReachDeg / math.Max(0.2, math.Cos(at[0]*math.Pi/180))
		// nearest first: a degree of longitude is shorter away from the equator
		cands, err := a.mallCandidates(ctx, `b.lat BETWEEN $1 AND $2 AND b.lng BETWEEN $3 AND $4`,
			`power(b.lat - $5, 2) + power((b.lng - $6) * $7, 2), `,
			at[0]-mallReachDeg, at[0]+mallReachDeg, at[1]-lngReach, at[1]+lngReach, at[0], at[1], math.Cos(at[0]*math.Pi/180))
		if err != nil {
			return nil, err
		}
		zones, err := a.mallZones(ctx, storeIDs(cands))
		if err != nil {
			return nil, err
		}
		var nearest *MallStore
		best := math.Inf(1)
		for _, s := range cands {
			d := s.place(at, zones)
			if d < best {
				best, nearest = d, s
			}
			if s.Delivery != nil {
				delivers = append(delivers, s)
				listed = append(listed, s)
			} else if d <= mallNearM {
				s.NoDelivery = true
				listed = append(listed, s)
			}
		}
		if nearest != nil {
			b := nearest.branch
			out.Region = &MallRegionRef{CountryCode: b.CountryCode, Country: b.Country, Province: b.Province, City: b.City, District: b.District}
		}
	} else {
		if q.CountryCode == "" && q.City == "" && q.PlazaID == 0 {
			return nil, ErrValidation("a position or a city is required")
		}
		cands, err := a.mallCandidates(ctx, `b.lat IS NOT NULL AND ($1 = '' OR b.country_code = $1) AND ($2 = '' OR b.city = $2) AND ($3 = '' OR b.district = $3)
			AND ($4 = 0 OR EXISTS (SELECT 1 FROM plaza_cities pc WHERE `+plazaCityMatch+` AND pc.plaza_id = $4))`,
			``, strings.ToUpper(q.CountryCode), q.City, q.District, q.PlazaID)
		if err != nil {
			return nil, err
		}
		zones, err := a.mallZones(ctx, storeIDs(cands))
		if err != nil {
			return nil, err
		}
		for _, s := range cands {
			s.minOrderFrom(zones)
		}
		delivers, listed = cands, cands
		out.Region = &MallRegionRef{CountryCode: strings.ToUpper(q.CountryCode), City: q.City, District: q.District}
	}

	all := listed
	if err := a.mallPromos(ctx, all); err != nil {
		return nil, err
	}
	if err := a.mallNames(ctx, all, q.Lang); err != nil {
		return nil, err
	}
	if text := strings.TrimSpace(q.Q); text != "" {
		if err := a.mallSearch(ctx, all, text, q.Lang); err != nil {
			return nil, err
		}
	}
	// keepAny: the customer's category and filters, whatever was searched
	// (the stores a search word may bring as ads, TG2)
	var keepAny func(s *MallStore) bool
	keep := func(s *MallStore) bool {
		if !keepAny(s) {
			return false
		}
		return strings.TrimSpace(q.Q) == "" || len(s.Dishes) > 0 || s.matched(q.Q)
	}
	keepAny = func(s *MallStore) bool {
		if q.Category != "" && !slices.Contains(s.Categories, q.Category) {
			return false
		}
		for _, f := range q.Filters {
			switch f {
			case "open":
				if s.Status != "open" {
					return false
				}
			case "promo":
				if len(s.Promos) == 0 {
					return false
				}
			case "schedule":
				if !s.Scheduling {
					return false
				}
			case "pickup":
				if !s.Pickup {
					return false
				}
			}
		}
		return true
	}
	var frequent []*MallStore
	if q.CustomerID != 0 && len(delivers) > 0 {
		if err := a.mallMine(ctx, q.CustomerID, delivers); err != nil {
			return nil, err
		}
		mine := []*MallStore{}
		for _, s := range delivers {
			if s.lastUsed != nil {
				mine = append(mine, s)
			}
		}
		sort.SliceStable(mine, func(i, j int) bool { return mine[i].lastUsed.After(*mine[j].lastUsed) })
		frequent = mine
	}
	if err := a.mallChains(ctx, listed); err != nil {
		return nil, err
	}
	// one card a head office brand: its first outlet in the order asked for
	// (delivering, open, nearest), telling how many more are listed
	// (docs/CHAIN_DESIGN.md §8.3)
	cardOf := map[int64]int{}
	cards := []MallStore{}
	for _, s := range mallSorted(listed, q.Sort) {
		if !keep(s) {
			continue
		}
		if s.Chain != nil {
			if i, ok := cardOf[s.Chain.ID]; ok {
				cards[i].Chain.More++
				continue
			}
		}
		card := *s
		if s.Chain != nil {
			c := *s.Chain
			card.Chain = &c
			cardOf[c.ID] = len(cards)
		}
		cards = append(cards, card)
	}
	// the places for ads, in 附近的店 and its categories in the order 综合,
	// and in a search (TG1, TG2): the stores the customer asked for, at a
	// spot
	if q.Ads && q.At != nil && q.Sort == "" && out.Region != nil {
		page := mallMaxStores
		if q.All {
			page = 0
		}
		var err error
		if strings.TrimSpace(q.Q) == "" {
			cards, err = a.tgAds(ctx, out.Region.CountryCode, cards, page)
		} else {
			// the stores around that deliver and pass the filters but do
			// not have the words: a word of theirs may bring them in (TG18)
			pool := []MallStore{}
			for _, s := range delivers {
				if s.Chain == nil && keepAny(s) && !keep(s) {
					pool = append(pool, *s)
				}
			}
			cards, err = a.tgSearchAds(ctx, out.Region.CountryCode, q.Q, cards, pool, page)
		}
		if err != nil {
			return nil, err
		}
	}
	chainSlug := map[int64]string{}
	for _, c := range cards {
		if c.Chain != nil {
			chainSlug[c.Chain.ID] = c.Slug
		}
	}
	if !q.All && len(cards) > mallMaxStores {
		cards = cards[:mallMaxStores]
	}
	out.Stores = cards
	// the stores the customer knows: an outlet goes by its brand's card, the
	// brand once (收藏品牌, §8.3); only cards the list has, so that one the
	// kind asked for leaves out does not take a place (review 5b80f72 B28b-8)
	carded := map[string]bool{}
	for _, c := range out.Stores {
		carded[c.Slug] = true
	}
	for _, s := range frequent {
		slug := s.Slug
		if s.Chain != nil {
			cs, ok := chainSlug[s.Chain.ID]
			if !ok {
				continue
			}
			slug = cs
		}
		if !carded[slug] {
			continue
		}
		if len(out.Frequent) < 8 && !slices.Contains(out.Frequent, slug) {
			out.Frequent = append(out.Frequent, slug)
		}
	}
	return out, nil
}

// place puts the card at its distance from the spot, with the delivery its
// areas offer there (none when the store does not deliver to it), and says
// how far it is.
func (s *MallStore) place(at LatLng, zones map[int64][]Zone) float64 {
	b := s.branch
	d := metresBetween(at, *b.latLng())
	dm := int(math.Round(d))
	s.DistanceM = &dm
	var hit *ZoneMatch
	if b.DeliveryEnabled {
		hit, _ = matchZone(zones[b.ID], at, b.ZoneToleranceM)
	}
	if hit != nil {
		s.Delivery = &MallDelivery{Fee: hit.Zone.Fee, MinOrder: max(b.MinOrderAmount, hit.Zone.MinOrder), EtaMinutes: b.etaFor(hit.Zone.EtaMinutes)}
	}
	return d
}

// minOrderFrom is the lowest minimum among the store's areas, for listing by
// city with no spot: "from ₱100".
func (s *MallStore) minOrderFrom(zones map[int64][]Zone) {
	first := true
	for _, z := range zones[s.id] {
		if len(z.Polygon) < minPolygonPoints {
			continue
		}
		if m := max(s.branch.MinOrderAmount, z.MinOrder); first || m < s.MinOrderFrom {
			s.MinOrderFrom, first = m, false
		}
	}
}

// matched says whether the store's own name answers a search.
func (s *MallStore) matched(q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	return strings.Contains(strings.ToLower(s.Name), q) || strings.Contains(strings.ToLower(s.NameEn), q) ||
		strings.Contains(strings.ToLower(s.NameTr), q)
}

// mallNames names the stores in the customer's language.
func (a *App) mallNames(ctx context.Context, list []*MallStore, lang string) error {
	bs := make([]*Branch, 0, len(list))
	for _, s := range list {
		if s.branch != nil {
			bs = append(bs, s.branch)
		}
	}
	t, err := storeTexts(ctx, a.DB, lang, bs)
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.branch == nil {
			continue
		}
		x := t[s.branch.textsKey()]
		s.NameTr = x.Name
		if x.Tagline != "" {
			s.Tagline = x.Tagline
		}
	}
	return nil
}

// mallSorted puts the stores that deliver first, then the stores taking
// orders now; within that, by the order asked for: nearest first unless told
// otherwise.
func mallSorted(list []*MallStore, by string) []*MallStore {
	rank := func(s *MallStore) int {
		switch s.Status {
		case "open":
			return 0
		case "closed":
			return 1
		}
		return 2
	}
	dist := func(s *MallStore) int {
		if s.DistanceM == nil {
			return 0
		}
		return *s.DistanceM
	}
	out := append([]*MallStore{}, list...)
	sort.SliceStable(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.NoDelivery != y.NoDelivery {
			return !x.NoDelivery
		}
		if rank(x) != rank(y) {
			return rank(x) < rank(y)
		}
		switch by {
		case "rating":
			rx, ry := 0.0, 0.0
			if x.Rating != nil {
				rx = *x.Rating
			}
			if y.Rating != nil {
				ry = *y.Rating
			}
			if rx != ry {
				return rx > ry
			}
			// the same score: the one more customers gave first, a
			// default score last (rating.go)
			if x.reviews != y.reviews {
				return x.reviews > y.reviews
			}
		case "fee":
			if x.Delivery != nil && y.Delivery != nil && x.Delivery.Fee != y.Delivery.Fee {
				return x.Delivery.Fee < y.Delivery.Fee
			}
		}
		if dist(x) != dist(y) {
			return dist(x) < dist(y)
		}
		if x.MonthlySales != y.MonthlySales {
			return x.MonthlySales > y.MonthlySales
		}
		return x.id < y.id
	})
	return out
}

// mallPromos adds each store's running offers, at most two a card.
func (a *App) mallPromos(ctx context.Context, list []*MallStore) error {
	if len(list) == 0 {
		return nil
	}
	byID := cardsByStore(list)
	rows, err := a.DB.Query(ctx, `SELECT p.branch_id, `+promoCols+`, 0 FROM promotions p
		WHERE p.branch_id = ANY($1) AND p.status = 'active' AND p.scope = 'delivery' AND `+notLimitSQL+` ORDER BY p.branch_id, p.id`, storeIDs(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		var bid int64
		var p Promotion
		if err := rows.Scan(p.scanDest(&bid)...); err != nil {
			return err
		}
		for _, s := range byID[bid] {
			// a promotion works at the brands it lists only
			if s.brand != nil && !slices.Contains(p.BrandIDs, s.brand.ID) {
				continue
			}
			p.setLive(now, s.branch.location())
			if p.LiveNow && len(s.Promos) < 2 {
				s.Promos = append(s.Promos, MallPromo{Kind: p.Kind, Threshold: p.Threshold, Value: p.Value, MaxDiscount: p.MaxDiscount, Name: p.Name, NameEn: p.NameEn})
			}
		}
	}
	return rows.Err()
}

// mallSearch adds the dishes whose name answers a search, at most three a
// store. The search looks in every language the menu is translated into, so a
// Thai customer typing Thai finds a menu written in Chinese.
func (a *App) mallSearch(ctx context.Context, list []*MallStore, q, lang string) error {
	if len(list) == 0 {
		return nil
	}
	byID := cardsByStore(list)
	if !IsLang(lang) {
		lang = "en"
	}
	// First which dishes: every language's names are gone through once. Asked
	// of each dish in turn, with the name to show beside it, the estimate grew
	// with all the menus in reach, past where PostgreSQL compiles a query: a
	// second for an answer of 0.05 (docs/PERFORMANCE_DESIGN.md P18). Each of
	// the three looks at the stores in reach only: every translation and every
	// brand's menu of the platform was read for each search (review bea0966
	// B25…B32-8).
	rows, err := a.DB.Query(ctx, `SELECT i.branch_id, i.id, h.lib, i.name, i.name_en, i.price, i.image_url
		FROM (SELECT f.id, bool_or(f.lib) AS lib FROM (
				SELECT m.id, true AS lib FROM menu_items m WHERE m.branch_id = ANY($1) AND (m.name ILIKE $2 OR m.name_en ILIKE $2)
				UNION ALL SELECT x.entity_id, true FROM content_translations x WHERE x.entity='item' AND x.field='name' AND x.branch_id = ANY($1) AND x.text ILIKE $2
				-- a brand's own name for the dish
				UNION ALL SELECT bi.item_id, false FROM brands b JOIN brand_items bi ON bi.brand_id = b.id
					WHERE b.branch_id = ANY($1) AND (bi.name ILIKE $2 OR bi.name_en ILIKE $2)) f
			GROUP BY f.id) h JOIN menu_items i ON i.id = h.id
		WHERE i.branch_id = ANY($1) AND i.published AND NOT i.archived AND (i.delivery_available OR i.pickup_available)
		ORDER BY i.branch_id, i.sort, i.id`, storeIDs(list), like(q))
	if err != nil {
		return err
	}
	type found struct {
		bid, item int64
		lib       bool // the store's own names matched, not only a brand's
		d         MallDish
	}
	low := strings.ToLower(strings.TrimSpace(q))
	has := func(xs ...string) bool {
		for _, x := range xs {
			if x != "" && strings.Contains(strings.ToLower(x), low) {
				return true
			}
		}
		return false
	}
	hits := []found{}
	for rows.Next() {
		var f found
		if err := rows.Scan(&f.bid, &f.item, &f.lib, &f.d.Name, &f.d.NameEn, &f.d.Price, &f.d.ImageURL); err != nil {
			rows.Close()
			return err
		}
		hits = append(hits, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// A brand with its own menu shows the dishes it sells, as it sells them:
	// all those brands' menus in one read, not one each (codex review 979ad91 M13)
	var brandIDs []int64
	for _, s := range list {
		if s.brand != nil && s.brand.OwnMenu {
			brandIDs = append(brandIDs, s.brand.ID)
		}
	}
	own, err := mallBrandItems(ctx, a.DB, brandIDs)
	if err != nil {
		return err
	}
	// the dishes shown under the store's own name for them, by item
	named := map[int64][]mallShown{}
	for _, f := range hits {
		for _, s := range byID[f.bid] {
			d, ownName := f.d, false
			if s.brand != nil && s.brand.OwnMenu {
				bi, ok := own[s.brand.ID][f.item]
				if !ok {
					continue
				}
				if bi.Name != "" {
					if !has(bi.Name, bi.NameEn) {
						continue
					}
					d.Name, d.NameEn, ownName = bi.Name, bi.NameEn, true
				} else if !f.lib {
					continue
				}
				if bi.ImageURL != "" {
					d.ImageURL = bi.ImageURL
				}
				if bi.Price != nil {
					d.Price = *bi.Price
				}
			} else if !f.lib {
				continue
			}
			if len(s.Dishes) < mallDishes {
				if !ownName {
					named[f.item] = append(named[f.item], mallShown{s, len(s.Dishes)})
				}
				s.Dishes = append(s.Dishes, d)
			}
		}
	}
	return a.mallDishNames(ctx, named, lang)
}

// mallDishes is how many of the dishes found a store's card shows.
const mallDishes = 3

// mallShown is a dish on a store's card.
type mallShown struct {
	s  *MallStore
	at int
}

// mallDishNames adds the names in the reader's language, of the dishes shown
// only.
func (a *App) mallDishNames(ctx context.Context, named map[int64][]mallShown, lang string) error {
	return itemNamesIn(ctx, a.DB, slices.Collect(maps.Keys(named)), lang, func(id int64, name string) {
		for _, d := range named[id] {
			d.s.Dishes[d.at].NameTr = name
		}
	})
}

// itemNamesIn tells set the items' names in the reader's language, English
// when it has none; an item whose store writes in that language is not told.
func itemNamesIn(ctx context.Context, q Querier, ids []int64, lang string, set func(id int64, name string)) error {
	if len(ids) == 0 {
		return nil
	}
	return rowsEach(ctx, q, `SELECT i.id, COALESCE(t.text, en.text)
		FROM menu_items i JOIN branches b ON b.id = i.branch_id AND b.menu_lang <> $2
		LEFT JOIN content_translations t ON t.entity='item' AND t.entity_id=i.id AND t.field='name'
			AND t.lang = CASE WHEN $2 = ANY(b.menu_langs_off) THEN 'en' ELSE $2 END AND `+transShownSQL("t", "i.name", "b.menu_lang")+`
		LEFT JOIN content_translations en ON en.entity='item' AND en.entity_id=i.id AND en.field='name'
			AND en.lang = 'en' AND b.menu_lang <> 'en' AND `+transShownSQL("en", "i.name", "b.menu_lang")+`
		WHERE i.id = ANY($1) AND COALESCE(t.text, en.text) IS NOT NULL`, []any{ids, lang}, func(r pgx.Rows) error {
		var id int64
		var name string
		if err := r.Scan(&id, &name); err != nil {
			return err
		}
		set(id, name)
		return nil
	})
}

// mallBrandItems is what each brand with its own menu sells, by item.
func mallBrandItems(ctx context.Context, q Querier, brandIDs []int64) (map[int64]map[int64]BrandItem, error) {
	own := map[int64]map[int64]BrandItem{}
	if len(brandIDs) == 0 {
		return own, nil
	}
	rows, err := q.Query(ctx, `SELECT bi.brand_id, bi.item_id, bi.category_id, bi.name, bi.name_en, bi.image_url, bi.price, bi.published, bi.sort
		FROM brand_items bi JOIN menu_items i ON i.id = bi.item_id
		WHERE bi.brand_id = ANY($1) AND bi.published AND NOT i.archived`, brandIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var brandID int64
		var it BrandItem
		if err := rows.Scan(&brandID, &it.ItemID, &it.CategoryID, &it.Name, &it.NameEn, &it.ImageURL, &it.Price, &it.Published, &it.Sort); err != nil {
			return nil, err
		}
		if own[brandID] == nil {
			own[brandID] = map[int64]BrandItem{}
		}
		own[brandID][it.ItemID] = it
	}
	return own, rows.Err()
}

// mallMine marks the stores a customer keeps or has ordered from.
func (a *App) mallMine(ctx context.Context, customerID int64, list []*MallStore) error {
	byID := map[int64]*MallStore{}
	for _, s := range list {
		if s.brand != nil {
			byID[s.brand.ID] = s
		}
	}
	// a head office brand kept at one outlet is kept at all of them
	rows, err := a.DB.Query(ctx, `SELECT brand_id, max(at) FROM (
			SELECT brand_id, created_at AS at FROM customer_favorites WHERE customer_id = $1 AND branch_id = ANY($2)
			UNION ALL
			SELECT br.id, f.created_at FROM customer_favorites f JOIN brands fb ON fb.id = f.brand_id
				JOIN brands br ON br.chain_brand_id = fb.chain_brand_id
			WHERE f.customer_id = $1 AND br.branch_id = ANY($2)
			UNION ALL
			SELECT brand_id, created_at FROM orders WHERE customer_id = $1 AND branch_id = ANY($2)) u
		WHERE brand_id IS NOT NULL GROUP BY 1`,
		customerID, storeIDs(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var bid int64
		var at time.Time
		if err := rows.Scan(&bid, &at); err != nil {
			return err
		}
		if s := byID[bid]; s != nil {
			s.lastUsed = &at
		}
	}
	return rows.Err()
}

// ---- the places that have stores ----

type MallDistrict struct {
	District string `json:"district"`
	Stores   int    `json:"stores"`
}
type MallCity struct {
	Province  string         `json:"province"`
	City      string         `json:"city"`
	Stores    int            `json:"stores"`
	Districts []MallDistrict `json:"districts"`
}
type MallCountry struct {
	CountryCode string     `json:"country_code"`
	Country     string     `json:"country"`
	Stores      int        `json:"stores"`
	Cities      []MallCity `json:"cities"`
}

// MallRegions lists the countries, cities and districts that have a listed
// store: by the mall's own rule, so a city of self-opened stores not ready
// yet is not offered to an empty page (review 58fcf7d M18).
func (a *App) MallRegions(ctx context.Context) ([]MallCountry, error) {
	rows, err := a.DB.Query(ctx, `SELECT b.country_code, max(b.country), max(b.province), b.city, b.district, count(*)
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE `+mallListedSQL+` AND `+mallCardSQL+` AND b.lat IS NOT NULL AND b.country_code <> '' AND b.city <> ''
		GROUP BY b.country_code, b.city, b.district ORDER BY b.country_code, count(*) DESC, b.city, b.district`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MallCountry{}
	for rows.Next() {
		var code, country, province, city, district string
		var n int
		if err := rows.Scan(&code, &country, &province, &city, &district, &n); err != nil {
			return nil, err
		}
		var c *MallCountry
		for i := range out {
			if out[i].CountryCode == code {
				c = &out[i]
			}
		}
		if c == nil {
			out = append(out, MallCountry{CountryCode: code, Country: country, Cities: []MallCity{}})
			c = &out[len(out)-1]
		}
		c.Stores += n
		var ci *MallCity
		for i := range c.Cities {
			if c.Cities[i].City == city {
				ci = &c.Cities[i]
			}
		}
		if ci == nil {
			c.Cities = append(c.Cities, MallCity{Province: province, City: city, Districts: []MallDistrict{}})
			ci = &c.Cities[len(c.Cities)-1]
		}
		ci.Stores += n
		if district != "" {
			ci.Districts = append(ci.Districts, MallDistrict{District: district, Stores: n})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		sort.SliceStable(out[i].Cities, func(x, y int) bool { return out[i].Cities[x].Stores > out[i].Cities[y].Stores })
	}
	return out, nil
}

// ---- what the page starts with ----

type MallHome struct {
	Name       string         `json:"name"`
	Categories []MallCategory `json:"categories"`
	Banners    []MallBanner   `json:"banners"`
}

func mallCategories(ctx context.Context, q Querier, activeOnly bool) ([]MallCategory, error) {
	rows, err := q.Query(ctx, `SELECT id, code, name, name_en, icon, sort, active FROM store_categories
		WHERE active OR NOT $1 ORDER BY sort, id`, activeOnly)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[MallCategory])
	if out == nil {
		out = []MallCategory{}
	}
	return out, err
}

const mallBannerPath = "/api/v1/mall/banners/"

func mallBanners(ctx context.Context, q Querier, activeOnly bool) ([]MallBanner, error) {
	rows, err := q.Query(ctx, `SELECT id, title, title_en, subtitle, subtitle_en, link_slug, link_url, image_token, sort, active
		FROM mall_banners WHERE active OR NOT $1 ORDER BY sort, id`, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MallBanner{}
	for rows.Next() {
		var b MallBanner
		var token string
		if err := rows.Scan(&b.ID, &b.Title, &b.TitleEn, &b.Subtitle, &b.SubtitleEn, &b.LinkSlug, &b.LinkURL, &token, &b.Sort, &b.Active); err != nil {
			return nil, err
		}
		if token != "" {
			b.ImageURL = mallBannerPath + token
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// MallHome is what the marketplace shows before it knows where the customer is.
func (a *App) MallHome(ctx context.Context) (*MallHome, error) {
	info, err := a.PlatformInfo(ctx)
	if err != nil {
		return nil, err
	}
	cats, err := mallCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	banners, err := mallBanners(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	return &MallHome{Name: info["name"], Categories: cats, Banners: banners}, nil
}

// MallBannerImage returns a banner's picture by the token in its address.
func (a *App) MallBannerImage(ctx context.Context, token string) (File, error) {
	if token == "" {
		return File{}, ErrNotFound
	}
	return a.fileBy(ctx, ErrNotFound, `SELECT image, object FROM mall_banners
		WHERE image_token=$1 AND (image IS NOT NULL OR object IS NOT NULL)`, token)
}
