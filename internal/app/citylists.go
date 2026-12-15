package app

// AI 搜索第三批 (docs/GEO_DESIGN.md §6.7): the lists of a city page — the
// stores most ordered from this month, the highest rated, the new ones, the
// ones open late and the ones to pick up from. They go on the city page and
// the city × kind pages that are there already, no new addresses (§3.6).
// Each night (from 03:00 in the city) they are worked out from what the
// mall's cards show anyway (月售, the rating, the hours) and kept, so a page
// says the same all day and can say how and when: "按近 30 天在河马点餐上的
// 订单数排序……2026-12-01 更新" is what an AI answer can quote. Only facts,
// never "best"; a store cannot leave them (Q7: its sales and its rating are
// on its card already).

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// cityListMax: a list's places
	cityListMax = 10
	// cityRatedReviews: a store is rated with this many reviews or more
	cityRatedReviews = 10
	// cityNewDays: a store is new this many days after it opened
	cityNewDays = 30
	// cityLateFrom: closing at this time or later is late (minutes after midnight)
	cityLateFrom = 23 * 60
	// cityListsHour: a city's lists are worked out again from this hour there
	cityListsHour = 3
)

// cityListKinds are the lists in the page's order, each with how many
// stores it needs to be shown (§6.7).
var cityListKinds = []struct {
	Key string
	Min int
}{{"top", 3}, {"rated", 3}, {"new", 1}, {"late", 3}, {"pickup", 3}}

// CityRank is one of a city page's lists, in the page's language.
type CityRank struct {
	Key   string `json:"key"` // top, rated, new, late, pickup
	Title string `json:"title"`
	// Note is how the list is ranked and the day it was worked out
	Note  string         `json:"note"`
	Items []CityRankItem `json:"items"`
}

// CityRankItem is a store in a list.
type CityRankItem struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Logo string `json:"logo,omitempty"`
	// Place is where it is and what it sells: Legaspi Village · 便当、面食
	Place string `json:"place"`
	// Metric is what the list is about: 月售 860, 132 条评价, 2026-11-25 开业, 营业到 01:00
	Metric string   `json:"metric"`
	Rating *float64 `json:"rating"`

	card MallStore
}

// CityReport is the latest monthly data of the city the news published (§7).
type CityReport struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Dek   string `json:"dek"`
	Path  string `json:"path"`
}

// ---- working them out ----

// storeOpened is when a card's store opened, or its brand, when later.
func storeOpened(s *MallStore) *time.Time {
	if s.branch == nil || s.branch.OpenedAt == nil {
		return nil
	}
	o := *s.branch.OpenedAt
	if s.brand != nil && !s.brand.IsMain && s.brand.CreatedAt.After(o) {
		o = s.brand.CreatedAt
	}
	return &o
}

// clockMinutes reads "21:30" as minutes after midnight; -1 when it is not a time.
func clockMinutes(s string) int {
	h, m, ok := strings.Cut(s, ":")
	x, err1 := strconv.Atoi(h)
	y, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || x < 0 || x > 24 || y < 0 || y > 59 {
		return -1
	}
	return x*60 + y
}

// closesAt is when a store closes, in minutes after the midnight it opens
// past (a close past midnight is the next day's); one open all day closes
// after any other. late: at 23:00 or later, past midnight, or never.
func closesAt(b *Branch) (at int, late bool) {
	if b == nil {
		return 0, false
	}
	o, c := clockMinutes(b.OpenTime), clockMinutes(b.CloseTime)
	if o < 0 || c < 0 {
		return 0, false
	}
	if o == c {
		return 48 * 60, true
	}
	if c < o {
		c += 24 * 60
	}
	return c, c >= cityLateFrom
}

func ratingOf(s *MallStore) float64 {
	if s.Rating == nil {
		return 0
	}
	return *s.Rating
}

// rankCity puts cards (a city's, or its stores of one kind) in the lists'
// orders: brand ids, a list left out when it has too few. Ties go to the
// brand made first, so a list is the same every time it is worked out.
func rankCity(cards []*MallStore, now time.Time) map[string][]int64 {
	out := map[string][]int64{}
	pick := func(key string, keep func(*MallStore) bool, order func(x, y *MallStore) int) {
		var l []*MallStore
		for _, s := range cards {
			if s.brand != nil && keep(s) {
				l = append(l, s)
			}
		}
		for _, k := range cityListKinds {
			if k.Key == key && len(l) < k.Min {
				return
			}
		}
		slices.SortStableFunc(l, func(x, y *MallStore) int {
			if c := order(x, y); c != 0 {
				return c
			}
			return cmp.Compare(x.brand.ID, y.brand.ID)
		})
		ids := []int64{}
		for _, s := range l[:min(len(l), cityListMax)] {
			ids = append(ids, s.brand.ID)
		}
		out[key] = ids
	}
	bySales := func(x, y *MallStore) int {
		if c := cmp.Compare(y.MonthlySales, x.MonthlySales); c != 0 {
			return c
		}
		return cmp.Compare(ratingOf(y), ratingOf(x))
	}
	pick("top", func(s *MallStore) bool { return s.MonthlySales > 0 }, bySales)
	pick("rated", func(s *MallStore) bool { return s.Rating != nil && s.reviews >= cityRatedReviews }, func(x, y *MallStore) int {
		if c := cmp.Compare(*y.Rating, *x.Rating); c != 0 {
			return c
		}
		return cmp.Compare(y.reviews, x.reviews)
	})
	pick("new", func(s *MallStore) bool {
		o := storeOpened(s)
		return o != nil && !o.After(now) && now.Sub(*o) <= cityNewDays*24*time.Hour
	}, func(x, y *MallStore) int { return storeOpened(y).Compare(*storeOpened(x)) })
	pick("late", func(s *MallStore) bool { _, late := closesAt(s.branch); return late }, func(x, y *MallStore) int {
		cx, _ := closesAt(x.branch)
		cy, _ := closesAt(y.branch)
		return cmp.Compare(cy, cx)
	})
	pick("pickup", func(s *MallStore) bool { return s.Pickup }, bySales)
	return out
}

// MakeCityLists is the worker's task: the lists of each city whose day has
// come (from 03:00 there) and that has none of that day yet; a city that
// never had any gets them at once.
func (a *App) MakeCityLists(ctx context.Context) (int, error) {
	return a.makeCityLists(ctx, time.Now(), false)
}

// makeCityLists works out the lists; all: of every city, now (the tests).
func (a *App) makeCityLists(ctx context.Context, now time.Time, all bool) (int, error) {
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return 0, err
	}
	kept := map[int64]time.Time{}
	rows, err := a.DB.Query(ctx, `SELECT plaza_id, day FROM geo_city_lists WHERE cat = ''`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var id int64
		var d time.Time
		if err := rows.Scan(&id, &d); err != nil {
			rows.Close()
			return 0, err
		}
		kept[id] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	zones, err := a.cityZones(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	live := []int64{}
	for _, c := range cities {
		if c.Stores == 0 {
			continue
		}
		live = append(live, c.ID)
		// a city whose last store closed between the two reads has no zone:
		// its day by UTC, not a panic (review 5b80f72 B27-6)
		loc := zones[c.ID]
		if loc == nil {
			loc = time.UTC
		}
		local := now.In(loc)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		if d, ok := kept[c.ID]; ok && !all && (!d.Before(day) || local.Hour() < cityListsHour) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		if err := a.makeCityList(ctx, c.ID, day, now); err != nil {
			return n, err
		}
		n++
	}
	// a city with no store left has no lists
	_, err = a.DB.Exec(ctx, `DELETE FROM geo_city_lists WHERE NOT (plaza_id = ANY($1))`, live)
	return n, err
}

// cityZones are the cities' time zones: their stores' (the first one's).
func (a *App) cityZones(ctx context.Context) (map[int64]*time.Location, error) {
	rows, err := a.DB.Query(ctx, `SELECT pc.plaza_id, min(b.timezone) FROM `+cityStoreFrom+` JOIN `+plazaCityOf+`
		WHERE `+cityStoreSQL+` GROUP BY pc.plaza_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*time.Location{}
	for rows.Next() {
		var id int64
		var tz string
		if err := rows.Scan(&id, &tz); err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		out[id] = loc
	}
	return out, rows.Err()
}

// makeCityList works out one city's lists, for the city and each kind of
// store in it, and keeps them as that day's.
func (a *App) makeCityList(ctx context.Context, plazaID int64, day, now time.Time) error {
	list, err := a.MallStores(ctx, MallQuery{PlazaID: plazaID, All: true, Lang: "zh"})
	if err != nil {
		return err
	}
	cards := make([]*MallStore, len(list.Stores))
	cats := []string{""}
	for i := range list.Stores {
		cards[i] = &list.Stores[i]
		for _, k := range cards[i].Categories {
			if !slices.Contains(cats, k) {
				cats = append(cats, k)
			}
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		for _, cat := range cats {
			of := cards
			if cat != "" {
				of = nil
				for _, s := range cards {
					if slices.Contains(s.Categories, cat) {
						of = append(of, s)
					}
				}
			}
			raw, _ := json.Marshal(rankCity(of, now))
			if _, err := tx.Exec(ctx, `INSERT INTO geo_city_lists (plaza_id, cat, day, lists) VALUES ($1,$2,$3,$4)
				ON CONFLICT (plaza_id, cat) DO UPDATE SET day=EXCLUDED.day, lists=EXCLUDED.lists, made_at=now()`,
				plazaID, cat, day, raw); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM geo_city_lists WHERE plaza_id=$1 AND NOT (cat = ANY($2))`, plazaID, cats)
		return err
	})
}

// ---- on the page ----

// cityLists are a city page's lists in its language, in the kept order,
// with the page's cards: a store that left the mall since is left out, and
// a list left too short is not shown.
func (a *App) cityLists(ctx context.Context, plazaID int64, cat string, cards []MallStore, kinds map[string]string, lang string) ([]CityRank, error) {
	out := []CityRank{}
	var day time.Time
	var raw []byte
	err := a.DB.QueryRow(ctx, `SELECT day, lists FROM geo_city_lists WHERE plaza_id=$1 AND cat=$2`, plazaID, cat).Scan(&day, &raw)
	if isNoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	kept := map[string][]int64{}
	_ = json.Unmarshal(raw, &kept)
	byBrand := map[int64]*MallStore{}
	for i := range cards {
		if cards[i].brand != nil {
			byBrand[cards[i].brand.ID] = &cards[i]
		}
	}
	t := func(k string, args ...string) string { return a.sysText(ctx, lang, k, args...) }
	sep := t("sys.seo.sep")
	brand := t("sys.seo.brand")
	for _, k := range cityListKinds {
		items := []CityRankItem{}
		for _, id := range kept[k.Key] {
			if s := byBrand[id]; s != nil {
				items = append(items, cityListItem(k.Key, s, kinds, sep, t))
			}
		}
		if len(items) < k.Min {
			continue
		}
		out = append(out, CityRank{Key: k.Key, Title: t("sys.geo.rk." + k.Key),
			Note: t("sys.geo.rk."+k.Key+"_n", "brand", brand, "date", day.Format("2006-01-02")), Items: items})
	}
	return out, nil
}

// cityListItem is a store as a list shows it.
func cityListItem(key string, s *MallStore, kinds map[string]string, sep string, t func(string, ...string) string) CityRankItem {
	var ks []string
	for _, c := range s.Categories {
		if kinds[c] != "" {
			ks = append(ks, kinds[c])
		}
	}
	it := CityRankItem{Slug: s.Slug, Name: firstOf(s.NameTr, s.Name), Logo: firstOf(s.LogoURL, s.CoverURL),
		Place: strings.Join(nonEmpty(s.District, strings.Join(ks, sep)), " · "), Rating: s.Rating, card: *s}
	switch key {
	case "top", "pickup":
		if s.MonthlySales > 0 {
			it.Metric = t("sys.geo.rk.sold", "n", strconv.Itoa(s.MonthlySales))
		}
	case "rated":
		it.Metric = t("sys.geo.rk.reviews", "n", strconv.Itoa(s.reviews))
	case "new":
		if o := storeOpened(s); o != nil {
			it.Metric = t("sys.geo.rk.opened", "date", o.In(s.branch.location()).Format("2006-01-02"))
		}
	case "late":
		switch at, _ := closesAt(s.branch); {
		case at == 48*60:
			it.Metric = t("sys.geo.rk.allday")
		case at == 24*60:
			it.Metric = t("sys.geo.rk.until", "time", "24:00")
		case at > 24*60:
			it.Metric = t("sys.geo.rk.until_next", "time", s.branch.CloseTime)
		default:
			it.Metric = t("sys.geo.rk.until", "time", s.branch.CloseTime)
		}
	}
	return it
}

// cityReport is the latest monthly data of a city the news published, of
// the last three months (§7: the city page links to it).
func (a *App) cityReport(ctx context.Context, plazaID int64) (*CityReport, error) {
	r := &CityReport{}
	err := a.DB.QueryRow(ctx, `SELECT n.id, n.title, n.dek FROM geo_city_reports g JOIN news_articles n ON n.id = g.article_id
		WHERE g.plaza_id = $1 AND n.status = 'published' AND g.month >= (now() - interval '3 months')::date
		ORDER BY g.month DESC LIMIT 1`, plazaID).Scan(&r.ID, &r.Title, &r.Dek)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.Path = "/news/" + strconv.FormatInt(r.ID, 10)
	return r, nil
}
