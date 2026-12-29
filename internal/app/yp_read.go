package app

// Reading the directory (docs/YELLOW_PAGES_DESIGN.md §5, §6): its first
// page (HY3), a category's list and search (HY5–HY8), an entry's page
// (HY10–HY15), its numbers shown one at a time (HY12, HY55) and the
// customer's own (我的黄页).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

// YpCatRef is an entry's category as a list shows it.
type YpCatRef struct {
	Slug  string            `json:"slug"`
	Names map[string]string `json:"names"`
	Icon  string            `json:"icon,omitempty"`
	Top   string            `json:"top,omitempty"`
}

// YpOpen is whether an entry is open now (HY5, HY11): open, closed, rest
// (休息到 Until), ask (要预约), none (not said); H24 round the clock.
type YpOpen struct {
	State string `json:"state"`
	H24   bool   `json:"h24,omitempty"`
	Until string `json:"until,omitempty"`
}

// YpCard is an entry in a list (HY5): never its numbers, nor where one who
// goes to people lives.
type YpCard struct {
	Code     string    `json:"code"`
	Kind     string    `json:"kind"`
	Name     string    `json:"name"`
	Tagline  string    `json:"tagline,omitempty"`
	Category *YpCatRef `json:"category"`
	Area     string    `json:"area,omitempty"`
	// PlaceMode: shop (DistanceKm from the reader), visit (VisitKm round
	// where they start, 0 the whole city), online
	PlaceMode  string   `json:"place_mode"`
	DistanceKm *float64 `json:"distance_km,omitempty"`
	VisitKm    int      `json:"visit_km,omitempty"`
	Open       YpOpen   `json:"open"`
	Langs      []string `json:"langs"`
	Recs       int      `json:"recs"`
	Comments   int      `json:"comments"`
	// Marks (HY9): store (平台商家), phone (电话已验证), claimed, platform (平台核实)
	Marks []string `json:"marks"`
	// Stale: half a year and more not said to be still there (HY36)
	Stale  bool   `json:"stale,omitempty"`
	Photo  string `json:"photo,omitempty"`
	PostID int64  `json:"post_id"`
	// Phones: it has numbers to show (看电话), none when kept back
	Phones bool `json:"phones"`
	// Accounts: a WeChat, WhatsApp… to show with them, or alone
	Accounts bool `json:"accounts,omitempty"`
	// Unclaimed: recommended by someone, its owner has not claimed it (网友登记 · 未认领)
	Unclaimed bool `json:"unclaimed,omitempty"`
	// NumbersHeld: hidden while the platform looks at a complaint (号码核对中, HY34)
	NumbersHeld bool `json:"numbers_held,omitempty"`
	// Flag: the yellow bar (有人说这家可能已经关门了, HY33): dead_number, closed, moved
	Flag string `json:"flag,omitempty"`
	// Store: a store's brand page (在线点单, HY14); Hire: one that only
	// hires, whose page shows its jobs (看职位, HY48); Homes: one that only
	// lists homes (看房源)
	Store string `json:"store,omitempty"`
	Hire  bool   `json:"hire,omitempty"`
	Homes bool   `json:"homes,omitempty"`
	// Pin: where it is on the list's map (电脑版右边地图, 效果图 02): a shop
	// at its address; one who goes to people only the round they go, about
	// where they start (never their door, §15); none online or the whole city
	Pin *YpPin `json:"pin,omitempty"`
	// Ask: 咨询 on its line (HY5, HY13), its keeper takes messages here
	Ask bool `json:"ask,omitempty"`
	// Ad: the line is at a place for ads (docs/LISTING_ADS_DESIGN.md TG69)
	Ad *ListingAd `json:"ad,omitempty"`
	// Ops: put in by the platform, where it is from (平台整理 · 待商家确认
	// until the platform checks it, then 平台核实 with it), until its owner
	// claims it (YY63, YY66)
	Ops *OpsSrc `json:"ops,omitempty"`
}

// YpPin is a point on the map; AreaM, a round of so many metres about it.
type YpPin struct {
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
	AreaM int     `json:"area_m,omitempty"`
}

// ypAreaCell: the middle of a round one goes to people in is only so near
// where they start, to about two kilometres
const ypAreaCell = 0.02

// ypCellSQL is col to ypAreaCell, the point YpCard.Pin shows. Who one that
// goes to people reaches is asked of this point, never of where they start:
// asking the list from here and there told their door to 0.1 m (review
// bea0966 B52a-1).
func ypCellSQL(col string) string {
	return fmt.Sprintf(`(round((%s / %g)::numeric) * %g)::float8`, col, ypAreaCell, ypAreaCell)
}

// ypCity is where a list is read: a city's circle in its country, from a point.
type ypCity struct {
	plaza  *plazaInfo
	origin *LatLng
}

// ypCityOf is the city asked for, else the one of the reader's point; nil
// when neither is known.
func (a *App) ypCityOf(ctx context.Context, plazaID int64, at *LatLng) (*ypCity, error) {
	if at != nil && !validLatLng(*at) {
		at = nil
	}
	city, err := circleOf(ctx, a.DB, plazaID)
	if err != nil {
		return nil, err
	}
	if city == nil && at != nil {
		rules, err := a.communityRules(ctx)
		if err != nil {
			return nil, err
		}
		if city, _, err = a.plazaAt(ctx, a.DB, rules, *at); err != nil {
			return nil, err
		}
		if city != nil && city.Center == nil {
			city = nil
		}
	}
	if city == nil {
		return nil, nil
	}
	return &ypCity{plaza: city, origin: city.origin(at)}, nil
}

// ypLiveSQL: an entry (e) with its post (p) that is out, of a writer not
// switched off, not of one blocked either way by the reader ($1).
const ypLiveSQL = `e.status = 'live' AND p.status = 'published'
	AND (e.customer_id IS NULL OR NOT EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = e.customer_id AND cp.off_at IS NOT NULL))
	AND ($1::bigint = 0 OR e.customer_id IS NULL OR e.customer_id = $1 OR NOT EXISTS (SELECT 1 FROM customer_blocks k
		WHERE (k.customer_id = $1 AND k.blocked_id = e.customer_id) OR (k.customer_id = e.customer_id AND k.blocked_id = $1)))`

// ypReachSQL: an entry is seen in the city (HY2): a shop, and one who goes
// to the whole city, in its circle; one who goes so far, when the reader is
// that near the round shown on the map; one online in all the country; an
// institution in all the country when searched for.
func ypReachSQL(c *ypCity, search bool, arg func(any) string) string {
	p := c.plaza
	o := *c.origin
	cos := fmt.Sprintf("%s::float8", arg(ypCos(o[0])))
	sql := `e.country_code = ` + arg(p.Country) + ` AND (
		(e.place_mode <> 'online' AND e.visit_km IS NULL AND ` + circleSQL("e.lat", "e.lng", *p.Center, float64(p.RadiusKm), arg) + `)
		OR (e.visit_km IS NOT NULL AND ` + circleKmSQL(ypCellSQL("e.lat"), ypCellSQL("e.lng"), arg(o[0])+"::float8", arg(o[1])+"::float8", cos) + ` <= e.visit_km)
		OR e.place_mode = 'online'`
	if search {
		sql += ` OR e.kind = 'org'`
	}
	return sql + `)`
}

// ypRecSQL is how much an entry is recommended (HY6): those of the last
// 365 days, one who finished an order or has been with us 30 days counting
// one, anyone else half.
const ypRecSQL = `(SELECT coalesce(sum(CASE WHEN c.created_at < now() - interval '30 days' OR EXISTS (SELECT 1 FROM orders o
		WHERE o.customer_id = l.customer_id AND o.fulfillment_status IN ('delivered', 'picked_up')) THEN 1 ELSE 0.5 END), 0)
	FROM post_likes l JOIN customers c ON c.id = l.customer_id WHERE l.post_id = e.post_id AND l.created_at > now() - interval '365 days'
		AND (e.branch_id IS NULL OR NOT ` + ypStaffSQL + `))`

// ypStaffSQL: the customer c who recommends a store's entry (e) is one of
// its merchant's owners or staff, by their number: theirs does not count
// (HY28, as an order of one's own store does not for the levels, DJ22).
const ypStaffSQL = `EXISTS (SELECT 1 FROM users u JOIN user_branch_roles ur ON ur.user_id = u.id JOIN branches ub ON ub.id = ur.branch_id
		JOIN branches eb ON eb.id = e.branch_id
	WHERE u.phone = c.phone AND u.phone <> '' AND u.deleted_at IS NULL AND ub.merchant_id = eb.merchant_id)`

// ypLikesSQL is how many recommend an entry (e, its post p): of a store's,
// not its own staff (HY28).
const ypLikesSQL = `CASE WHEN e.branch_id IS NULL THEN coalesce(p.likes, 0) ELSE (SELECT count(*)::int FROM post_likes l
	JOIN customers c ON c.id = l.customer_id WHERE l.post_id = e.post_id AND NOT ` + ypStaffSQL + `) END`

// ypMarkedSQL: an entry with a mark (HY9).
const ypMarkedSQL = `(e.verified OR e.branch_id IS NOT NULL OR e.claimed_at IS NOT NULL
	OR EXISTS (SELECT 1 FROM jsonb_array_elements(e.phones) x WHERE x->>'ok' IS NOT NULL))`

// ypStaleSQL: an entry not said to be still there for so long (HY36, $n the days).
func ypStaleSQL(r YpRules, arg func(any) string) string {
	return `(e.branch_id IS NULL AND e.confirmed_at < now() - make_interval(days => ` + arg(r.ConfirmDays+r.StaleDays) + `))`
}

// ypZhLangs: what counts as speaking Chinese (HY7).
var ypZhLangs = []string{"zh", "yue", "nan", "hak"}

func (e *ypRow) marks() []string {
	out := []string{}
	if e.BranchID != 0 {
		out = append(out, "store")
	}
	if slices.ContainsFunc(e.Phones, func(p ypPhone) bool { return p.OK != nil }) {
		out = append(out, "phone")
	}
	if e.ClaimedAt != nil {
		out = append(out, "claimed")
	}
	if e.Verified {
		out = append(out, "platform")
	}
	return out
}

func (e *ypRow) stale(r YpRules) bool {
	return e.BranchID == 0 && time.Since(e.ConfirmedAt) > time.Duration(r.ConfirmDays+r.StaleDays)*24*time.Hour
}

// open says whether it is open now, in its own clock.
func (e *ypRow) open(now time.Time) YpOpen {
	loc, err := time.LoadLocation(e.TZ)
	if err != nil {
		loc = time.UTC
	}
	t := now.In(loc)
	if e.StorePaused {
		// the store paused its orders (暂停营业, HY37)
		return YpOpen{State: "paused"}
	}
	if e.RestUntil != nil && t.Format("2006-01-02") <= e.RestUntil.Format("2006-01-02") {
		return YpOpen{State: "rest", Until: e.RestUntil.Format("2006-01-02")}
	}
	switch e.Hours.Mode {
	case "24h":
		return YpOpen{State: "open", H24: true}
	case "ask":
		return YpOpen{State: "ask"}
	case "week":
		if on, known := e.Hours.openAt(t); known {
			if on {
				return YpOpen{State: "open"}
			}
			return YpOpen{State: "closed"}
		}
	}
	return YpOpen{State: "none"}
}

func ypCatRef(cats map[int64]*YpCategory, id int64) *YpCatRef {
	c := cats[id]
	if c == nil {
		return &YpCatRef{Names: map[string]string{}}
	}
	ref := &YpCatRef{Slug: c.Slug, Names: c.Names, Icon: c.Icon}
	if top := cats[c.ParentID]; top != nil {
		ref.Top = top.Slug
		if ref.Icon == "" {
			ref.Icon = top.Icon
		}
	}
	return ref
}

// card is the entry as a list shows it, from where the reader is.
func (e *ypRow) card(r YpRules, cats map[int64]*YpCategory, from *LatLng, now time.Time) *YpCard {
	c := &YpCard{Code: e.Code, Kind: e.Kind, Name: e.Name, Tagline: e.Tagline, Category: ypCatRef(cats, e.CategoryID), Area: e.Area,
		PlaceMode: e.PlaceMode, Open: e.open(now), Langs: e.Langs, Recs: e.Likes, Comments: e.Comments, Marks: e.marks(),
		Stale: e.stale(r), PostID: e.PostID, Phones: e.PhonesShown && len(e.Phones) > 0 && e.HeldAt == nil, Unclaimed: !e.own() && e.OpsSrc == nil,
		Accounts:    e.PhonesShown && len(e.Messengers) > 0 && e.HeldAt == nil,
		NumbersHeld: e.HeldAt != nil, Flag: e.flag(now)}
	if e.opsKept() {
		c.Ops = e.OpsSrc
	}
	if c.Langs == nil {
		c.Langs = []string{}
	}
	if e.VisitKm != nil {
		c.VisitKm = *e.VisitKm
	}
	if e.PlaceMode == "shop" && from != nil {
		d := shownKm(*from, e.Lat, e.Lng)
		c.DistanceKm = &d
	}
	for _, m := range e.Photos {
		if m.T == "image" {
			c.Photo = m.URL
			break
		}
	}
	if c.Photo == "" {
		c.Photo = cmp.Or(e.Cover, e.Logo)
	}
	if e.BranchID != 0 {
		c.Store, c.Hire, c.Homes = e.StoreSlug, e.StoreHire, e.StoreHomes
	}
	switch {
	case e.PlaceMode == "shop":
		c.Pin = &YpPin{Lat: e.Lat, Lng: e.Lng}
	case e.PlaceMode == "visit" && c.VisitKm > 0:
		cell := func(v float64) float64 { return math.Round(math.Round(v/ypAreaCell)*ypAreaCell*1e4) / 1e4 }
		c.Pin = &YpPin{Lat: cell(e.Lat), Lng: cell(e.Lng), AreaM: c.VisitKm * 1000}
	}
	return c
}

// ---- the directory's first page (HY3) ----

// YpHome is the directory's first page in a city.
type YpHome struct {
	// Mode in the city's country: open, view (read only), off (HY62)
	Mode    string `json:"mode"`
	Country string `json:"country,omitempty"`
	// Categories, each with its count in the city (HY3): the platform's own hidden
	Categories []*YpCategory `json:"categories"`
	Total      int           `json:"total"`
	// New: listed in the last NewDays days; Top: the most recommended
	New     []*YpCard `json:"new"`
	Top     []*YpCard `json:"top"`
	NewDays int       `json:"new_days"`
	// Hotlines: 常用电话 of the city's country and its own (HY60)
	Hotlines []*YpHotline `json:"hotlines"`
}

const ypHomeSize = 6

// YpHomeOf reads the first page of the directory for the city.
func (a *App) YpHomeOf(ctx context.Context, viewer, plazaID int64, at *LatLng) (*YpHome, error) {
	out := &YpHome{Mode: "open", Categories: []*YpCategory{}, New: []*YpCard{}, Top: []*YpCard{}, Hotlines: []*YpHotline{}}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	tops, cats, err := ypCategories(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	out.Categories, out.NewDays = tops, yr.NewDays
	city, err := a.ypCityOf(ctx, plazaID, at)
	if err != nil || city == nil {
		return out, err
	}
	out.Country = city.plaza.Country
	if out.Mode, err = ypMode(ctx, a.DB, city.plaza.Country); err != nil || out.Mode == "off" {
		return out, err
	}
	if out.Hotlines, err = ypHotlinesOf(ctx, a.DB, city.plaza.Country, city.plaza.ID); err != nil {
		return nil, err
	}
	args := []any{viewer}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := ypLiveSQL + ` AND ` + ypReachSQL(city, false, arg)
	rows, err := a.DB.Query(ctx, `SELECT e.category_id, e.extra_cats`+ypFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	type pair struct {
		cat   int64
		extra []int64
	}
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
		var p pair
		return p, r.Scan(&p.cat, &p.extra)
	})
	if err != nil {
		return nil, err
	}
	out.Total = len(pairs)
	for _, p := range pairs {
		topsOf := map[int64]bool{}
		for _, id := range append([]int64{p.cat}, p.extra...) {
			if c := cats[id]; c != nil {
				c.Count++
				topsOf[c.ParentID] = true
			}
		}
		for id := range topsOf {
			if t := cats[id]; t != nil {
				t.Count++
			}
		}
	}
	now := time.Now()
	base := len(args)
	read := func(extra, order string) ([]*YpCard, error) {
		rows, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE `+where+extra+` ORDER BY `+order+fmt.Sprintf(` LIMIT %d`, ypHomeSize), args...)
		// the next one's own numbers follow the city's
		args = args[:base]
		if err != nil {
			return nil, err
		}
		list, err := pgx.CollectRows(rows, scanYp)
		if err != nil {
			return nil, err
		}
		cards := make([]*YpCard, len(list))
		for i, e := range list {
			cards[i] = e.card(yr, cats, city.origin, now)
		}
		return cards, nil
	}
	if out.New, err = read(` AND e.created_at > now() - make_interval(days => `+arg(yr.NewDays)+`)`, `e.created_at DESC, e.id DESC`); err != nil {
		return nil, err
	}
	if out.Top, err = read(` AND p.likes > 0 AND NOT `+ypStaleSQL(yr, arg), ypRecSQL+` DESC, e.verified DESC, e.id DESC`); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- a category's list, and search (HY5–HY8) ----

// YpQuery is what a list asks for.
type YpQuery struct {
	Viewer  int64
	At      *LatLng
	PlazaID int64
	// Category: a category's slug, a first-level one for all of its own
	Category string
	// Sort: near (default), rec, new (HY6)
	Sort string
	// Filters (HY7): Zh speaks Chinese, Open open now, Visit goes to
	// people, Online, Marked has a mark, Kind business, person or org
	Zh, Open, Visit, Online, Marked bool
	Kind                            string
	Q                               string
	Offset                          int
	// Ads: the browser's list, with ads by 离我近 (TG63, TG72); Seen the
	// codes of the ads the pages before showed (TG67)
	Ads  bool
	Seen []string
}

// YpList is a page of a list.
type YpList struct {
	Entries []*YpCard `json:"entries"`
	More    bool      `json:"more"`
	// Next: where the next page starts (an ad from further down makes a page longer, TG66)
	Next int    `json:"next"`
	Mode string `json:"mode"`
	// Category: the one asked for
	Category *YpCatRef `json:"category,omitempty"`
}

const (
	ypPageSize = 20
	// ypOpenMax: so many are read to keep those open now
	ypOpenMax = 500
)

var ypDigitsRe = regexp.MustCompile(`^\+?[\d\s\-()]{6,20}$`)

// YpEntries lists the directory in the city: a category, a search.
func (a *App) YpEntries(ctx context.Context, q YpQuery) (*YpList, error) {
	if q.Offset < 0 || q.Offset > 2000 {
		return nil, ErrValidation("offset out of range")
	}
	out := &YpList{Entries: []*YpCard{}, Mode: "open"}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	var cat *YpCategory
	if q.Category != "" {
		for _, c := range cats {
			if c.Slug == q.Category {
				cat = c
			}
		}
		if cat == nil {
			return nil, errYpCategory
		}
		out.Category = ypCatRef(cats, cat.ID)
	}
	city, err := a.ypCityOf(ctx, q.PlazaID, q.At)
	if err != nil || city == nil {
		return out, err
	}
	if out.Mode, err = ypMode(ctx, a.DB, city.plaza.Country); err != nil || out.Mode == "off" {
		return out, err
	}
	s := strings.TrimSpace(q.Q)
	args := []any{q.Viewer}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := ypLiveSQL + ` AND ` + ypReachSQL(city, s != "", arg)
	if cat != nil {
		ids := []int64{cat.ID}
		for _, c := range cats {
			if c.ParentID == cat.ID {
				ids = append(ids, c.ID)
			}
		}
		p := arg(ids)
		where += ` AND (e.category_id = ANY(` + p + `) OR e.extra_cats && ` + p + `::bigint[])`
	}
	if q.Zh {
		where += ` AND e.langs && ` + arg(ypZhLangs) + `::text[]`
	}
	switch {
	case q.Visit && q.Online:
		where += ` AND e.place_mode IN ('visit', 'online')`
	case q.Visit:
		where += ` AND e.place_mode = 'visit'`
	case q.Online:
		where += ` AND e.place_mode = 'online'`
	}
	if q.Marked {
		where += ` AND ` + ypMarkedSQL
	}
	if slices.Contains(ypKinds, q.Kind) {
		where += ` AND e.kind = ` + arg(q.Kind)
	}
	if s != "" {
		// a number: the shop or institution it is of, never a person's (HY8)
		if ypDigitsRe.MatchString(s) {
			if n, err := phoneOf(s, city.plaza.Country, phone.Business); err == nil {
				where += ` AND e.kind <> 'person' AND e.held_at IS NULL AND e.phone_keys @> ARRAY[` + arg(n) + `]::text[]`
			} else {
				return out, nil
			}
		} else {
			like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
			p := arg(like)
			var ids []int64
			low := strings.ToLower(s)
			for _, c := range cats {
				for _, n := range c.Names {
					if n != "" && strings.Contains(strings.ToLower(n), low) {
						ids = append(ids, c.ID)
						break
					}
				}
			}
			if ids == nil {
				ids = []int64{}
			}
			ip := arg(ids)
			where += ` AND (e.name ILIKE ` + p + ` OR e.tagline ILIKE ` + p + ` OR e.intro ILIKE ` + p + ` OR e.address ILIKE ` + p +
				` OR e.price_note ILIKE ` + p + ` OR e.category_id = ANY(` + ip + `) OR e.extra_cats && ` + ip + `::bigint[])`
		}
	}
	// never paid to come first (HY6); not said to be there for long, last
	order := ypStaleSQL(yr, arg) + `, `
	switch q.Sort {
	case "rec":
		order += ypRecSQL + ` DESC, ` + ypMarkedSQL + ` DESC, e.id DESC`
	case "new":
		order += `e.created_at DESC, e.id DESC`
	default:
		// one who goes to people by the point its post shows (near it), online ones last
		o := *city.origin
		cos := ypCos(o[0])
		order += `e.place_mode = 'online', (CASE WHEN e.place_mode = 'shop' THEN e.lat ELSE p.lat END - ` + arg(o[0]) + `::float8) ^ 2
			+ ((CASE WHEN e.place_mode = 'shop' THEN e.lng ELSE p.lng END - ` + arg(o[1]) + `::float8) * ` + arg(cos) + `::float8) ^ 2, e.id DESC`
	}
	size, offset := ypPageSize, q.Offset
	limit := fmt.Sprintf(` LIMIT %d OFFSET %d`, size+1, offset)
	if q.Open {
		limit = fmt.Sprintf(` LIMIT %d`, ypOpenMax)
	}
	rows, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE `+where+` ORDER BY `+order+limit, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYp)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var pool []*ypRow
	if q.Open {
		kept := list[:0]
		for _, e := range list {
			if o := e.open(now); o.State == "open" {
				kept = append(kept, e)
			}
		}
		list = kept[min(offset, len(kept)):]
		pool = list
	}
	if len(list) > size {
		list, out.More = list[:size], true
	}
	card := func(e *ypRow) *YpCard {
		c := e.card(yr, cats, city.origin, now)
		c.Ask = ypAskable(e) && e.CustomerID != q.Viewer
		return c
	}
	for _, e := range list {
		out.Entries = append(out.Entries, card(e))
	}
	out.Next = offset + len(list)
	// ads by 离我近 (the default) and in a search by it (TG63, TG64), from
	// the entries the list has anyway (TG68)
	if q.Ads && (q.Sort == "" || q.Sort == "near") && len(list) > 0 {
		in := ypAdsIn{city: city, q: q, rows: list, cards: out.Entries, pool: pool, where: where, order: order, args: args, card: card}
		if q.Open {
			in.pool = slices.Clone(pool)
		}
		if out.Entries, err = a.ypAds(ctx, in); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---- an entry's page (HY10–HY15) ----

// YpPage is an entry's page. Its numbers are shown one entry at a time
// (RevealYp), but an institution's at once (HY12) and its keeper's own.
type YpPage struct {
	YpCard
	Extra    []*YpCatRef `json:"extra"`
	Intro    string      `json:"intro,omitempty"`
	Price    string      `json:"price_note,omitempty"`
	Photos   []PostMedia `json:"photos"`
	Address  string      `json:"address,omitempty"`
	Lat      *float64    `json:"lat,omitempty"`
	Lng      *float64    `json:"lng,omitempty"`
	Hours    YpHours     `json:"hours"`
	Rest     string      `json:"rest_until,omitempty"`
	TZ       string      `json:"tz"`
	Website  string      `json:"website,omitempty"`
	Country  string      `json:"country"`
	PlazaID  int64       `json:"plaza_id,omitempty"`
	Confirm  time.Time   `json:"confirmed_at"`
	Created  time.Time   `json:"created_at"`
	ByOthers bool        `json:"by_others,omitempty"`
	// ByPlatform: listed and kept by the platform (HY61)
	ByPlatform bool `json:"by_platform,omitempty"`
	// Messengers it has (their names; shown with the numbers)
	Messengers []string `json:"messengers"`
	// PhonesShown false: only 站内咨询 (a person's choice); Numbers: an
	// institution's, or the keeper's own
	PhonesShown bool           `json:"phones_shown"`
	Numbers     *YpNumbers     `json:"numbers,omitempty"`
	Recommended bool           `json:"recommended,omitempty"`
	Post        *FeedPost      `json:"post,omitempty"`
	Mine        *YpPageForMine `json:"mine,omitempty"`
	// Claim: one not claimed, to be claimed by its owner with a code to
	// one of its numbers (HY39); Appeal: claimed by someone else, who may
	// be told it is not theirs (HY43); Asked: the reader's claim waiting
	// on the platform (photos, appeal)
	Claim  bool   `json:"claim,omitempty"`
	Appeal bool   `json:"appeal,omitempty"`
	Asked  string `json:"asked,omitempty"`
	// Masked: its numbers but the last digits, and whether each takes a
	// text, to claim it or to say one is theirs (HY34, HY39)
	Masked []YpMaskedPhone `json:"masked,omitempty"`
	// Ask: its keeper takes messages here (站内咨询, HY13); AskID: the
	// reader's conversation of it, to open again
	Ask   bool  `json:"ask,omitempty"`
	AskID int64 `json:"ask_id,omitempty"`
	// State to the reader: live, folded (这一条暂时收起来了), paused, review, removed
	State string `json:"state"`
	// Logo: a store's (HY45)
	Logo string `json:"logo,omitempty"`
	// ID names it in a card sent in a chat (分享, HY16)
	ID int64 `json:"id"`
}

// YpMaskedPhone is one of an entry's numbers, hidden but the last digits.
type YpMaskedPhone struct {
	Masked string `json:"masked"`
	Texts  bool   `json:"texts"`
}

// YpPageForMine is what the keeper sees of their own (HY16, §15).
type YpPageForMine struct {
	FoldWhy string `json:"fold_why,omitempty"`
	// Flags: the yellow bar and what people said is wrong (HY33)
	Flags  *YpFlags  `json:"flags,omitempty"`
	Phones []ypPhone `json:"phones"`
	// Reveals: those shown its numbers in the last seven days
	Reveals int `json:"reveals"`
	Views   int `json:"views"`
	// Edit with these: its category and the others' slugs, its messengers
	Category   string            `json:"category"`
	Extra      []string          `json:"extra"`
	Messengers map[string]string `json:"messengers"`
	VisitKm    int               `json:"visit_km"`
	At         *LatLng           `json:"at,omitempty"`
}

// YpNumbers are an entry's numbers and accounts.
type YpNumbers struct {
	Phones     []string          `json:"phones"`
	Messengers map[string]string `json:"messengers"`
	// Left: how many more entries' numbers the reader sees today, of Day
	Left *int `json:"left,omitempty"`
	Day  int  `json:"day,omitempty"`
	// Held: the numbers are hidden while the platform looks at a complaint (HY34)
	Held bool `json:"held,omitempty"`
}

func (e *ypRow) numbers() *YpNumbers {
	n := &YpNumbers{Phones: phoneKeys(e.Phones), Messengers: e.Messengers}
	if !e.PhonesShown {
		n.Phones, n.Messengers = []string{}, map[string]string{}
	}
	if e.HeldAt != nil {
		// its accounts too: the private number may be its WhatsApp (review
		// bea0966 B52a-3, B52b-6)
		n.Phones, n.Messengers, n.Held = []string{}, map[string]string{}, true
	}
	return n
}

// flag is the yellow bar's reason while it hangs (HY33).
func (e *ypRow) flag(now time.Time) string {
	if e.FlagUntil == nil || e.FlagReason == "" || !e.FlagUntil.After(now) {
		return ""
	}
	return e.FlagReason
}

// state is the entry as its reader may know it. One whose post is gone was
// taken down: 90 days after, the post is no longer kept (communityCleanup)
// and the entry, live by itself, was out again (review bea0966 B52a-4); one
// its keeper deleted is deleted, taken down before or not (B52a-24).
func (e *ypRow) state() string {
	switch {
	case e.Status == "deleted":
		return "deleted"
	case e.PostStatus == "removed" || e.PostStatus == "deleted":
		return "removed"
	case e.PostStatus == "pending" || e.PostStatus == "checking":
		return "review"
	case e.Status == "paused":
		return "paused"
	case e.Status == "folded" || e.PostStatus == "folded":
		return "folded"
	}
	return "live"
}

// ypShut: nobody but its keeper opens the entry, sees its numbers, asks or
// recommends it: its keeper's community is switched off, or the directory
// is off in its country (HY62: the lists were empty, an old link still
// opened; review bea0966 B52a-8, B52a-13).
func ypShut(ctx context.Context, q Querier, e *ypRow) (bool, error) {
	var shut bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM community_profiles WHERE customer_id=$1 AND off_at IS NOT NULL)
		OR EXISTS (SELECT 1 FROM yp_countries WHERE country_code=$2 AND mode='off')`, e.CustomerID, e.Country).Scan(&shut)
	return shut, err
}

// YpByCode opens an entry's page: what is out for all; the keeper's own
// in any state but deleted; one folded says so and no more (HY36).
func (a *App) YpByCode(ctx context.Context, viewer int64, code, lang string, at *LatLng) (*YpPage, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	e, err := loadYp(ctx, a.DB, `e.code = $1`, code, false)
	if err != nil {
		return nil, err
	}
	if e.MergedInto != 0 {
		// made one with a store's (HY41): its link leads there
		var to string
		if err := a.DB.QueryRow(ctx, `SELECT code FROM yp_entries WHERE id=$1 AND status <> 'deleted'`, e.MergedInto).Scan(&to); err == nil {
			return nil, ErrD(http.StatusNotFound, "YP_MERGED", "this entry is one with another now", map[string]any{"code": to})
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	mine := e.keeps(viewer)
	st := e.state()
	if !mine {
		if shut, err := ypShut(ctx, a.DB, e); err != nil {
			return nil, err
		} else if shut {
			return nil, errYpNotFound
		}
	}
	switch {
	case st == "deleted":
		return nil, errYpNotFound
	case mine:
	case st == "folded", st == "paused":
		return &YpPage{YpCard: YpCard{Code: e.Code, Kind: e.Kind, Name: e.Name, Marks: []string{}, Langs: []string{}}, State: "folded",
			Photos: []PostMedia{}, Messengers: []string{}, Extra: []*YpCatRef{}}, nil
	case st != "live":
		return nil, errYpNotFound
	}
	if !mine && viewer != 0 && e.CustomerID != 0 {
		var blocked bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
			viewer, e.CustomerID).Scan(&blocked); err != nil {
			return nil, err
		}
		if blocked {
			return nil, errYpNotFound
		}
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	var from *LatLng
	if at != nil && validLatLng(*at) {
		from = at
	} else if c, err := circleOf(ctx, a.DB, e.PlazaID); err != nil {
		return nil, err
	} else if c != nil {
		from = c.Center
	}
	out := &YpPage{ID: e.ID, YpCard: *e.card(yr, cats, from, time.Now()), Extra: []*YpCatRef{}, Intro: e.Intro, Price: e.PriceNote, Photos: e.Photos,
		Hours: e.Hours, TZ: e.TZ, Website: e.Website, Country: e.Country, PlazaID: e.PlazaID, Confirm: e.ConfirmedAt, Created: e.CreatedAt,
		ByOthers: !e.own() && e.OpsSrc == nil, ByPlatform: e.ByAdmin != 0, PhonesShown: e.PhonesShown, Messengers: []string{}, State: st, Logo: e.Logo}
	if len(out.Photos) == 0 && e.Cover != "" {
		// a store's cover, as its page in the mall has it
		out.Photos = []PostMedia{{T: "image", URL: e.Cover}}
	}
	for _, id := range e.ExtraCats {
		out.Extra = append(out.Extra, ypCatRef(cats, id))
	}
	for _, k := range ypMessengers {
		if e.Messengers[k] != "" && (mine || e.HeldAt == nil) {
			out.Messengers = append(out.Messengers, k)
		}
	}
	if out.Open.State == "rest" || e.StorePaused && e.RestUntil != nil {
		// a day gone by is said no more, nor given back to change it with (it
		// was refused; review bea0966 F27-4, F27-5)
		out.Rest = e.RestUntil.Format("2006-01-02")
	}
	if e.PlaceMode == "shop" {
		// one who goes to people, or works online, is never on the map (§15)
		lat, lng := e.Lat, e.Lng
		out.Address, out.Lat, out.Lng = e.Address, &lat, &lng
	}
	if e.Kind == "org" || e.ByAdmin != 0 || mine {
		// an institution's, and what the platform lists, at once (HY12)
		out.Numbers = e.numbers()
	}
	if mine {
		m := &YpPageForMine{FoldWhy: e.FoldWhy, Phones: e.Phones, Views: e.Views, Messengers: e.Messengers, Extra: []string{}}
		if c := cats[e.CategoryID]; c != nil {
			m.Category = c.Slug
		}
		for _, id := range e.ExtraCats {
			if c := cats[id]; c != nil {
				m.Extra = append(m.Extra, c.Slug)
			}
		}
		if e.VisitKm != nil {
			m.VisitKm = *e.VisitKm
		}
		if e.PlaceMode != "shop" {
			// their own point, to change the entry with; never anyone else's to see
			m.At = &LatLng{e.Lat, e.Lng}
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM yp_reveals WHERE entry_id=$1 AND at > now() - interval '7 days'`, e.ID).Scan(&m.Reveals); err != nil {
			return nil, err
		}
		if m.Flags, err = ypFlagsOf(ctx, a.DB, e, yr); err != nil {
			return nil, err
		}
		out.Mine = m
	} else if _, err := a.DB.Exec(ctx, `UPDATE yp_entries SET views = views + 1 WHERE id=$1`, e.ID); err != nil {
		return nil, err
	}
	if !mine {
		out.Claim = ypClaimable(e)
		if out.Claim || e.PhonesShown && e.BranchID == 0 && e.ByAdmin == 0 {
			for _, p := range e.Phones {
				_, err := phoneOf(p.N, e.Country, phone.SMS)
				out.Masked = append(out.Masked, YpMaskedPhone{Masked: maskPhone(p.N), Texts: err == nil})
			}
		}
		out.Appeal = viewer != 0 && ypAppealable(e)
		out.Ask = ypAskable(e) && e.state() == "live"
		if viewer != 0 {
			if out.Asked, err = a.myYpClaim(ctx, a.DB, viewer, e.ID); err != nil {
				return nil, err
			}
			if out.AskID, err = ypAskOf(ctx, a.DB, e, viewer); err != nil {
				return nil, err
			}
		}
	}
	if e.PostID != 0 && (st == "live" || mine) {
		post, err := a.PostDetail(ctx, PostViewer{CustomerID: viewer, Lang: lang}, e.PostID)
		if err != nil && err != errPostNotFound {
			return nil, err
		}
		if post != nil {
			out.Post = post
			out.Recommended = post.Liked
		}
	}
	return out, nil
}

// ---- its numbers, one entry at a time (HY12, HY55) ----

// RevealYp shows an entry's numbers to one logged in: RevealsDay entries a
// day (the same one again that day is free); RevealsHour in an hour and
// they see none for RevealStopHours. Who saw which is kept 30 days only to
// stop numbers being copied (§15).
func (a *App) RevealYp(ctx context.Context, customerID int64, code string) (*YpNumbers, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var out *YpNumbers
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := loadYp(ctx, tx, `e.code = $1`, code, false)
		if err != nil {
			return err
		}
		if e.keeps(customerID) && e.Status != "deleted" {
			out = e.numbers()
			return nil
		}
		if e.state() != "live" {
			return errYpNotFound
		}
		if shut, err := ypShut(ctx, tx, e); err != nil {
			return err
		} else if shut {
			return errYpNotFound
		}
		if e.CustomerID != 0 {
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				customerID, e.CustomerID).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errYpNotFound
			}
		}
		out = e.numbers()
		out.Day = yr.RevealsDay
		if e.Kind == "org" || !e.PhonesShown || e.HeldAt != nil {
			// an institution's are on its page; a person's kept back, or ones a
			// complaint holds (HY34), are not shown at all
			return nil
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('yp_reveal:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		// the counts and the stop are read and kept with their profile: one
		// who never opened the community had none, and no limit (review
		// bea0966 B52a-2)
		if _, err := communityProfile(ctx, tx, customerID); err != nil {
			return err
		}
		var stop *time.Time
		var seen bool
		var today, hour int
		if err := tx.QueryRow(ctx, `SELECT p.yp_reveal_stop,
				EXISTS (SELECT 1 FROM yp_reveals WHERE customer_id=$1 AND entry_id=$2 AND day = current_date),
				(SELECT count(*) FROM yp_reveals WHERE customer_id=$1 AND day = current_date),
				(SELECT count(*) FROM yp_reveals WHERE customer_id=$1 AND at > now() - interval '1 hour')
			FROM community_profiles p WHERE p.customer_id=$1`, customerID, e.ID).Scan(&stop, &seen, &today, &hour); err != nil {
			return err
		}
		if seen {
			left := max(0, yr.RevealsDay-today)
			out.Left = &left
			return nil
		}
		if stop != nil && stop.After(time.Now()) {
			return ErrD(http.StatusTooManyRequests, "YP_REVEAL_STOP", "too many numbers looked at; try again later", map[string]any{"until": stop})
		}
		if hour >= yr.RevealsHour {
			// kept, though the answer is no: it says why to the next ask too
			return &ypStopErr{until: time.Now().Add(time.Duration(yr.RevealStopHours) * time.Hour)}
		}
		if today >= yr.RevealsDay {
			return ErrD(http.StatusTooManyRequests, "YP_REVEAL_LIMIT", fmt.Sprintf("%d numbers a day; more tomorrow", yr.RevealsDay),
				map[string]any{"max": yr.RevealsDay})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO yp_reveals (customer_id, entry_id, day) VALUES ($1, $2, current_date) ON CONFLICT DO NOTHING`,
			customerID, e.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET reveals = reveals + 1 WHERE id=$1`, e.ID); err != nil {
			return err
		}
		left := max(0, yr.RevealsDay-today-1)
		out.Left = &left
		return nil
	})
	if err != nil {
		var stopped *ypStopErr
		if errors.As(err, &stopped) {
			// the stop is kept: done outside the refused transaction, their
			// profile with it
			if _, xerr := communityProfile(ctx, a.DB, customerID); xerr != nil {
				return nil, xerr
			}
			if _, xerr := a.DB.Exec(ctx, `UPDATE community_profiles SET yp_reveal_stop=$2 WHERE customer_id=$1`, customerID, stopped.until); xerr != nil {
				return nil, xerr
			}
			return nil, ErrD(http.StatusTooManyRequests, "YP_REVEAL_STOP", "too many numbers looked at; try again later",
				map[string]any{"until": stopped.until})
		}
		return nil, err
	}
	return out, nil
}

// ypStopErr: one looked at too many numbers in an hour, stopped until then.
type ypStopErr struct{ until time.Time }

func (e *ypStopErr) Error() string { return "yp: numbers looked at too fast" }

func ypCos(lat float64) float64 { return max(0.1, math.Cos(lat*math.Pi/180)) }

// ---- 我的黄页 ----

// YpMineCard is one of the customer's entries in 我的黄页.
type YpMineCard struct {
	YpCard
	// State: review, live, paused, folded, removed; FoldWhy why folded
	State   string `json:"state"`
	FoldWhy string `json:"fold_why,omitempty"`
	// Own: theirs (登我自己的), else one they recommended (推荐一家)
	Own     bool      `json:"own"`
	Reveals int       `json:"reveals"`
	Views   int       `json:"views"`
	Created time.Time `json:"created_at"`
	// Ask: time to say it is still there (HY35); Flags: what people said is
	// wrong and its keeper has not looked at (HY33)
	Ask       bool       `json:"ask,omitempty"`
	Confirmed time.Time  `json:"confirmed_at"`
	Flags     int        `json:"flags,omitempty"`
	FlagUntil *time.Time `json:"flag_until,omitempty"`
	// Feed: its post in the plaza's feed ('' never sent, in, held, out);
	// Feedable: they may send it there now, once (同时发到动态, HY26)
	Feed     string `json:"feed"`
	Feedable bool   `json:"feedable,omitempty"`
}

// YpMine is 我的黄页.
type YpMine struct {
	Entries []*YpMineCard `json:"entries"`
	Quota   *YpQuota      `json:"quota"`
}

// MyYp lists the customer's entries, and what they may list.
func (a *App) MyYp(ctx context.Context, customerID int64, country string) (*YpMine, error) {
	quota, err := a.YpQuotaOf(ctx, customerID, country)
	if err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE (e.customer_id = $1 OR e.customer_id IS NULL AND e.branch_id IS NULL AND e.added_by = $1)
		AND e.status <> 'deleted' ORDER BY e.created_at DESC, e.id DESC LIMIT 100`, customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYp)
	if err != nil {
		return nil, err
	}
	out := &YpMine{Entries: []*YpMineCard{}, Quota: quota}
	ids := make([]int64, len(list))
	for i, e := range list {
		ids[i] = e.ID
	}
	week := map[int64]int{}
	rows, err = a.DB.Query(ctx, `SELECT entry_id, count(*) FROM yp_reveals WHERE entry_id = ANY($1) AND at > now() - interval '7 days' GROUP BY entry_id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		week[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flags := map[int64]int{}
	rows, err = a.DB.Query(ctx, `SELECT entry_id, count(*) FROM yp_flags WHERE entry_id = ANY($1) AND status = 'open' GROUP BY entry_id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		flags[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	for _, e := range list {
		c := &YpMineCard{YpCard: *e.card(yr, cats, nil, now), State: e.state(), FoldWhy: e.FoldWhy, Own: e.own(),
			Reveals: week[e.ID], Views: e.Views, Created: e.CreatedAt, Confirmed: e.ConfirmedAt, Flags: flags[e.ID], Feed: e.PostPlaza}
		c.Feedable = e.PostBy == customerID && e.PostPlaza == "" && c.State == "live"
		c.Ask = e.BranchID == 0 && now.Sub(e.ConfirmedAt) > time.Duration(yr.ConfirmDays)*24*time.Hour
		if c.Flag != "" {
			c.FlagUntil = e.FlagUntil
		}
		out.Entries = append(out.Entries, c)
	}
	return out, nil
}

// ---- its card (cards.go) ----

// viewYps reads entries' cards: an entry out, or the reader's own.
func (a *App) viewYps(ctx context.Context, v CardViewer, cs []*CardView, _ string) error {
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, c := range cs {
		e, err := loadYp(ctx, a.DB, `e.id = $1`, c.ID, false)
		if err == errYpNotFound {
			continue
		}
		if err != nil {
			return err
		}
		st := e.state()
		mine := v.Kind == "customer" && e.keeps(v.CustomerID)
		if st == "deleted" || st != "live" && !mine && v.Kind != "platform" {
			if st == "folded" || st == "paused" {
				c.State, c.Name = "off", e.Name
			}
			continue
		}
		c.Yp, c.Name, c.Code = e.card(yr, cats, nil, now), e.Name, e.Code
		c.Pic = c.Yp.Photo
		c.State = "ok"
		if st != "live" {
			c.State = "off"
		}
	}
	return nil
}
