package app

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// "到店服务" in the marketplace (docs/BOOKING_DESIGN.md §13): stores that
// take bookings (hair, nails, skin, massage, pets…), nearest first, each
// card saying when it has a free time ("今天 15:30 有空") and what its
// services start from ("₱300 起"). They are not in the delivery list unless
// they deliver too; the licence rules of their country apply (§9 of
// SERVICE_DESIGN). The first few are shown under "全部" too, and the
// marketplace's search finds them by their names and their services'.

// MallServiceQuery is what the customer asks for.
type MallServiceQuery struct {
	At *LatLng
	// Listing by city instead of around a point.
	CountryCode, City string
	// Industry narrows to a kind (hair, nails, skin, massage, pet).
	Industry string
	Lang     string
	// Q keeps the stores whose name, or a service guests book themselves,
	// has these words, in any language.
	Q string
	// Limit is how many cards are wanted (0: all the list has).
	Limit int
	// Ads: a browser asks, at a spot: the places for ads are held (TG1,
	// TG10)
	Ads bool
}

// MallServiceList is the cards asked for, and how many stores the list has
// when nothing limits it.
type MallServiceList struct {
	Stores []MallService `json:"stores"`
	Total  int           `json:"total"`
}

// MallService is one store card of the list.
type MallService struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	NameTr    string `json:"name_tr,omitempty"`
	LogoURL   string `json:"logo_url"`
	CoverURL  string `json:"cover_url"`
	Tagline   string `json:"tagline"`
	Industry  string `json:"industry"`
	City      string `json:"city"`
	District  string `json:"district"`
	Currency  string `json:"currency"`
	DistanceM *int   `json:"distance_m"`
	// Rating is the store's score under the platform's rules (rating.go);
	// RatingDefault: the default one. Reviews is every review.
	Rating        *float64 `json:"rating"`
	RatingDefault bool     `json:"rating_default"`
	Reviews       int      `json:"reviews"`
	// FromPrice is the lowest price of the services guests book themselves ("₱300 起").
	FromPrice int64 `json:"from_price"`
	Staff     int   `json:"staff"`
	// NextFree is the first time a guest can book its first service, today
	// or tomorrow ("15:30"), on NextDay; "" when neither has one.
	NextFree string `json:"next_free"`
	NextDay  string `json:"next_day"`
	Today    bool   `json:"today"`
	// Licensed names the store's checked licences.
	Licensed []string `json:"licensed"`
	// Home: the store comes to homes (上门, §5.9); Visit: it serves at the store.
	Home  bool `json:"home"`
	Visit bool `json:"visit"`
	// Ad: the card holds a place for an ad (竞价推广, TG9)
	Ad *MallAd `json:"ad,omitempty"`

	branch *Branch
	item   int64
}

// mallServiceMax is how many cards one list has; the first few say when
// they are free (it takes a look at each one's diary).
const (
	mallServiceMax  = 60
	mallServiceFree = 20
	freeCacheTTL    = time.Minute
)

// freeCache keeps a store's first free time for a minute: the list is read
// often and a diary does not change that fast.
var freeCache sync.Map // "branch:item" → freeAt

type freeAt struct {
	day, at string
	until   time.Time
}

// MallServices lists the stores that take bookings around a spot or in a city.
func (a *App) MallServices(ctx context.Context, q MallServiceQuery) (*MallServiceList, error) {
	if q.Industry != "" && industryByKey(q.Industry) == nil {
		return nil, ErrValidation("not a kind of service store")
	}
	if q.Limit < 0 {
		return nil, ErrValidation("invalid limit")
	}
	where := ""
	args := []any{q.Industry}
	order := "b.id"
	if q.At != nil {
		at := *q.At
		if !validLatLng(at) {
			return nil, ErrValidation("invalid coordinates")
		}
		lngReach := mallReachDeg / math.Max(0.2, math.Cos(at[0]*math.Pi/180))
		where = `b.lat BETWEEN $2 AND $3 AND b.lng BETWEEN $4 AND $5`
		order = `power(b.lat - $6, 2) + power((b.lng - $7) * $8, 2), b.id`
		args = append(args, at[0]-mallReachDeg, at[0]+mallReachDeg, at[1]-lngReach, at[1]+lngReach, at[0], at[1], math.Cos(at[0]*math.Pi/180))
	} else {
		if q.CountryCode == "" && q.City == "" {
			return nil, ErrValidation("a position or a city is required")
		}
		// a city alone, as the mall's list takes it (review 5b80f72 B28b-2)
		where = `($2 = '' OR upper(b.country_code) = upper($2)) AND ($3 = '' OR b.city = $3)`
		args = append(args, q.CountryCode, q.City)
		// the most reviewed first, as the list shows them (B28b-3)
		order = `(SELECT count(*) FROM reviews r WHERE r.branch_id = b.id) DESC, b.id`
	}
	if strings.TrimSpace(q.Q) != "" {
		ids, err := a.mallServiceSearch(ctx, where, order, args, q.Q)
		if err != nil {
			return nil, err
		}
		args = append(args, ids)
		where += ` AND b.id = ANY($` + strconv.Itoa(len(args)) + `)`
	}
	// the store's score, under the platform's rules (rating.go)
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	args = append(args, rules.since(time.Now()))
	sinceP := "$" + strconv.Itoa(len(args))
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.logo_url, b.cover_url, b.tagline,
		(SELECT min(i.price) FROM menu_items i WHERE i.branch_id = b.id AND i.kind = 'service' AND i.published AND NOT i.archived
			AND i.online_bookable),
		(SELECT i.id FROM menu_items i WHERE i.branch_id = b.id AND i.kind = 'service' AND i.published AND NOT i.archived
			AND i.online_bookable ORDER BY i.price, i.id LIMIT 1),
		(SELECT count(*) FROM service_staff s WHERE s.branch_id = b.id AND s.active AND s.online),
		(SELECT count(*) FROM reviews r WHERE r.branch_id = b.id),
		(SELECT count(*) FROM reviews r WHERE r.branch_id = b.id AND r.created_at >= `+sinceP+`),
		coalesce((SELECT round(avg(r.rating), 1) FROM reviews r WHERE r.branch_id = b.id
			AND r.created_at >= `+sinceP+`), 0)::float8
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND fee_locked(m.id) IS NULL
			AND b.mall_listed AND NOT b.mall_hidden
			AND b.opened_at IS NOT NULL AND b.service_modes && ARRAY['visit', 'home'] AND `+licensedSQL+`
			AND ($1 = '' OR b.business_type = $1) AND `+where+`
			-- something to book and someone to do it, before the 200 are
			-- taken (review 5b80f72 B28b-3)
			AND EXISTS (SELECT 1 FROM menu_items i WHERE i.branch_id = b.id AND i.kind = 'service' AND i.published AND NOT i.archived
				AND i.online_bookable)
			AND EXISTS (SELECT 1 FROM service_staff s WHERE s.branch_id = b.id AND s.active AND s.online)
		ORDER BY `+order+` LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	type found struct {
		logo, cover, tag string
		from, item       *int64
		staff, reviews   int
		recent           int
		rating           float64
	}
	byID := map[int64]found{}
	ids := []int64{}
	for rows.Next() {
		var id int64
		var f found
		if err := rows.Scan(&id, &f.logo, &f.cover, &f.tag, &f.from, &f.item, &f.staff, &f.reviews, &f.recent, &f.rating); err != nil {
			rows.Close()
			return nil, err
		}
		if f.item == nil || f.staff == 0 {
			continue // nothing to book yet
		}
		byID[id] = f
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	list := []*MallService{}
	if len(ids) == 0 {
		return &MallServiceList{Stores: []MallService{}}, nil
	}
	brows, err := a.DB.Query(ctx, `SELECT `+branchCols+` FROM branches WHERE id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	for brows.Next() {
		b, err := scanBranch(brows)
		if err != nil {
			brows.Close()
			return nil, err
		}
		f := byID[b.ID]
		s := &MallService{Slug: b.Slug, Name: b.Name, NameEn: b.NameEn, LogoURL: f.logo, CoverURL: f.cover, Tagline: f.tag,
			Industry: b.BusinessType, City: b.City, District: b.District, Currency: b.Currency, Reviews: f.reviews, Staff: f.staff,
			Licensed: []string{}, branch: b, item: *f.item}
		if f.from != nil {
			s.FromPrice = *f.from
		}
		r, def := rules.score(f.rating, f.recent)
		s.Rating, s.RatingDefault = &r, def
		if q.At != nil && b.latLng() != nil {
			d := int(math.Round(metresBetween(*q.At, *b.latLng())))
			if d > mallNearM {
				continue
			}
			s.DistanceM = &d
		}
		list = append(list, s)
	}
	brows.Close()
	if err := brows.Err(); err != nil {
		return nil, err
	}
	if q.At != nil {
		sort.SliceStable(list, func(i, j int) bool { return *list[i].DistanceM < *list[j].DistanceM })
	} else {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Reviews > list[j].Reviews })
	}
	if len(list) > mallServiceMax {
		list = list[:mallServiceMax]
	}
	bs := make([]*Branch, len(list))
	for i, s := range list {
		bs[i] = s.branch
	}
	texts, err := storeTexts(ctx, a.DB, q.Lang, bs)
	if err != nil {
		return nil, err
	}
	out, total := make([]MallService, 0, len(list)), 0
	for _, s := range list {
		s.Visit = s.branch.SellsVisit()
		if s.branch.SellsHome() {
			if err := whereOpen(ctx, a.DB, s.branch, true); err == nil {
				s.Home = true
			} else if _, ok := err.(*Error); !ok {
				return nil, err
			}
		}
		if !s.Visit && !s.Home {
			continue // comes only to homes, and may not now
		}
		if total++; q.Limit > 0 && total > q.Limit {
			continue // counted, not shown
		}
		i := len(out)
		x := texts[s.branch.textsKey()]
		s.NameTr = x.Name
		if x.Tagline != "" {
			s.Tagline = x.Tagline
		}
		if s.Licensed, err = verifiedLicences(ctx, a.DB, s.branch.ID, q.Lang); err != nil {
			return nil, err
		}
		if i < mallServiceFree {
			f, err := a.firstFree(ctx, s.branch, s.item)
			if err != nil {
				return nil, err
			}
			s.NextFree, s.NextDay = f.at, f.day
			s.Today = f.day != "" && f.day == time.Now().In(s.branch.location()).Format("2006-01-02")
		}
		out = append(out, *s)
	}
	if q.Ads && q.At != nil && len(out) > 0 {
		if out, err = a.tgServiceAds(ctx, out[0].branch.CountryCode, out); err != nil {
			return nil, err
		}
	}
	return &MallServiceList{Stores: out, Total: total}, nil
}

// mallServiceSearch is which of the stores a list may have (where and order,
// with their args) answer a search: by the store's name, or by a service
// guests book themselves, as written or in any language it is translated
// into. The stores are found first: each look is at theirs only, not at
// every menu of the platform (as mallSearch).
func (a *App) mallServiceSearch(ctx context.Context, where, order string, args []any, q string) ([]int64, error) {
	var ids []int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(s.id), '{}') FROM (SELECT b.id FROM branches b
		WHERE b.deleted_at IS NULL AND b.mall_listed AND b.service_modes && ARRAY['visit', 'home']
			AND ($1 = '' OR b.business_type = $1) AND `+where+`
		ORDER BY `+order+` LIMIT `+strconv.Itoa(mallCandidateCap)+`) s`, args...).Scan(&ids); err != nil || len(ids) == 0 {
		return []int64{}, err
	}
	hits := []int64{}
	err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT h.id), '{}') FROM (
			SELECT b.id FROM branches b WHERE b.id = ANY($1) AND (b.name ILIKE $2 OR b.name_en ILIKE $2)
			UNION ALL SELECT x.entity_id FROM content_translations x
				WHERE x.entity='branch' AND x.field='name' AND x.entity_id = ANY($1) AND x.text ILIKE $2
			UNION ALL SELECT i.branch_id FROM menu_items i WHERE i.branch_id = ANY($1) AND i.kind = 'service' AND i.published AND NOT i.archived
				AND i.online_bookable AND (i.name ILIKE $2 OR i.name_en ILIKE $2)
			UNION ALL SELECT i.branch_id FROM content_translations x JOIN menu_items i ON i.id = x.entity_id
				WHERE x.entity='item' AND x.field='name' AND x.branch_id = ANY($1) AND x.text ILIKE $2
					AND i.kind = 'service' AND i.published AND NOT i.archived AND i.online_bookable) h`, ids, like(q)).Scan(&hits)
	return hits, err
}

// firstFree is a store's first free time for a service, today or tomorrow.
func (a *App) firstFree(ctx context.Context, b *Branch, item int64) (freeAt, error) {
	key := strconv.FormatInt(b.ID, 10) + ":" + strconv.FormatInt(item, 10)
	if v, ok := freeCache.Load(key); ok {
		if f := v.(freeAt); time.Now().Before(f.until) {
			return f, nil
		}
	}
	today := time.Now().In(b.location()).Format("2006-01-02")
	in := SlotsInput{From: today, Days: 2, Lines: []ServiceLineInput{{Guest: 1, ItemID: item}}}
	if !b.SellsVisit() {
		in.Where = "home" // a store that only comes to homes
	}
	days, err := a.slots(ctx, a.DB, b, in, true)
	f := freeAt{until: time.Now().Add(freeCacheTTL)}
	if err != nil {
		// a service the guest cannot book alone (it needs a choice): no time to say
		if _, ok := err.(*Error); ok {
			freeCache.Store(key, f)
			return f, nil
		}
		return f, err
	}
	for _, d := range days {
		if len(d.Times) > 0 {
			f.day, f.at = d.Day, d.Times[0]
			break
		}
	}
	freeCache.Store(key, f)
	return f, nil
}
