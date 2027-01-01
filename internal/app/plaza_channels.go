package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/keep"
)

// What the plaza's other channels (二手, 招聘, 房屋, 黄页, 新闻, 活动) ask
// for on every reading and hardly ever changes is answered from memory, as
// the feed's is (plaza_kept.go; docs/PLAZA_CHANNELS_PERF_DESIGN.md SP1,
// SP3–SP5, SP7): their rules, switches and categories, and what everybody in
// a city sees alike. PlazaChanged forgets it all, so a change by the platform
// shows at once. What is given out is everybody's: nobody changes it.
// Whatever writes reads the database itself, never from here.
const (
	ypHomeKeep    = 5 * time.Minute
	houseHomeKeep = time.Minute
	jobIndsKeep   = time.Minute
	newsHomeKeep  = 30 * time.Second
)

type channelsKept struct {
	lands      *keep.Store[landChannels] // by country
	houseRules *keep.Store[HouseRules]
	houseLands *keep.Store[*HouseCountry] // by country
	ypRules    *keep.Store[YpRules]
	ypCats     *keep.Store[ypTree] // "all": the platform's own hidden ones too
	newsSecs   *keep.Store[[]NewsSection]
	// what a city's readers see alike
	ypHomes    *keep.Store[*ypHomeKept]
	houseHomes *keep.Store[houseCounts]
	jobInds    *keep.Store[[]IndustryCount]
	newsHomes  *keep.Store[*NewsHomePage]
	voices     *keep.Store[*cityVoices]
	// since when readers over the limit are refused (browse_limit.go)
	blockFrom *keep.Store[time.Time]
}

type ypTree struct {
	top  []*YpCategory
	byID map[int64]*YpCategory
}

func keepChannels(on bool) *channelsKept {
	d := func(t time.Duration) time.Duration {
		if !on {
			return 0
		}
		return t
	}
	return &channelsKept{lands: keep.New[landChannels](d(plazaKeep), 300), houseRules: keep.New[HouseRules](d(plazaKeep), 1),
		houseLands: keep.New[*HouseCountry](d(plazaKeep), 300), ypRules: keep.New[YpRules](d(plazaKeep), 1), ypCats: keep.New[ypTree](d(plazaKeep), 2),
		newsSecs: keep.New[[]NewsSection](d(plazaKeep), 1), ypHomes: keep.New[*ypHomeKept](d(ypHomeKeep), 500),
		houseHomes: keep.New[houseCounts](d(houseHomeKeep), 500), jobInds: keep.New[[]IndustryCount](d(jobIndsKeep), 500), newsHomes: keep.New[*NewsHomePage](d(newsHomeKeep), 1000),
		voices: keep.New[*cityVoices](d(cityVoicesKeep), 300), blockFrom: keep.New[time.Time](d(plazaKeep), 1)}
}

// forget forgets it all but voices: whether they may be suggested is asked
// each time they are.
func (k *channelsKept) forget() {
	k.lands.Forget(nil)
	k.houseRules.Forget(nil)
	k.houseLands.Forget(nil)
	k.ypRules.Forget(nil)
	k.ypCats.Forget(nil)
	k.newsSecs.Forget(nil)
	k.ypHomes.Forget(nil)
	k.houseHomes.Forget(nil)
	k.jobInds.Forget(nil)
	k.newsHomes.Forget(nil)
	k.blockFrom.Forget(nil)
}

// PlazaChannels says which of the plaza's channels a country has (SP1):
// 动态 always.
type PlazaChannels struct {
	News   bool `json:"news"`
	Market bool `json:"market"`
	Jobs   bool `json:"jobs"`
	Events bool `json:"events"`
	Yp     bool `json:"yp"`
	Homes  bool `json:"homes"`
}

// landChannels are the modes of a country's switches.
type landChannels struct{ yp, events, homes string }

// PlazaChannelsOf answers the plaza's bar; no country known, as in one
// nothing is set for.
func (a *App) PlazaChannelsOf(ctx context.Context, country string) (PlazaChannels, error) {
	c := defaultCountry("")
	if country = strings.TrimSpace(country); country != "" {
		// (channelCountry takes no country as the first market: a visitor
		// from nowhere known is not in it, review 1184f67 B59-9)
		var err error
		if c, err = a.channelCountry(ctx, country); err != nil {
			return PlazaChannels{}, err
		}
	}
	m, err := a.landChannels(ctx, country)
	return PlazaChannels{News: c.NewsOn, Market: c.Market != "off", Jobs: c.JobsOn,
		Events: m.events != "off", Yp: m.yp != "off", Homes: m.homes != "off"}, err
}

func (a *App) landChannels(ctx context.Context, cc string) (landChannels, error) {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if cc == "" {
		return landChannels{yp: "open", events: "open", homes: "open"}, nil
	}
	m, _, err := a.channels.lands.Get(ctx, cc, func(ctx context.Context) (landChannels, error) {
		var m landChannels
		err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT mode FROM yp_countries WHERE country_code = $1), 'open'),
			coalesce((SELECT meetup_mode FROM plaza_countries WHERE country_code = $1), 'open'),
			coalesce((SELECT mode FROM house_countries WHERE country_code = $1), 'open')`, cc).Scan(&m.yp, &m.events, &m.homes)
		return m, err
	})
	return m, err
}

// The rules and lists the channels' pages read by. Each has one that reads
// the database (houseRules, houseCountry, ypRules, ypCategories), for writes.
func (a *App) houseRulesKept(ctx context.Context) (HouseRules, error) {
	r, _, err := a.channels.houseRules.Get(ctx, "", func(ctx context.Context) (HouseRules, error) { return houseRules(ctx, a.DB) })
	return r, err
}

func (a *App) houseCountryKept(ctx context.Context, cc string) (*HouseCountry, error) {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	c, _, err := a.channels.houseLands.Get(ctx, cc, func(ctx context.Context) (*HouseCountry, error) { return houseCountry(ctx, a.DB, cc) })
	return c, err
}

func (a *App) ypRulesKept(ctx context.Context) (YpRules, error) {
	r, _, err := a.channels.ypRules.Get(ctx, "", func(ctx context.Context) (YpRules, error) { return a.ypRules(ctx, a.DB) })
	return r, err
}

func (a *App) ypCategoriesKept(ctx context.Context, all bool) ([]*YpCategory, map[int64]*YpCategory, error) {
	t, _, err := a.channels.ypCats.Get(ctx, strconv.FormatBool(all), func(ctx context.Context) (ypTree, error) {
		top, byID, err := ypCategories(ctx, a.DB, all)
		return ypTree{top: top, byID: byID}, err
	})
	return t.top, t.byID, err
}

// newsSectionsOn are the sections shown, without how many news each has:
// counting them took most of the channel's first page, and only the desk
// shows it (SP4).
func (a *App) newsSectionsOn(ctx context.Context) ([]NewsSection, error) {
	l, _, err := a.channels.newsSecs.Get(ctx, "", func(ctx context.Context) ([]NewsSection, error) { return a.readNewsSections(ctx, false, false) })
	return slices.Clone(l), err
}

// circleKept is circleOf from memory, for reading.
func (a *App) circleKept(ctx context.Context, plazaID int64) (*plazaInfo, error) {
	if plazaID == 0 {
		return nil, nil
	}
	p, _, err := a.plazaCity(ctx, plazaID)
	if err == errPlazaNotFound || err == nil && p.Center == nil {
		return nil, nil
	}
	return p, err
}

// ---- the directory's first page (SP3) ----

// ypHomeKept is what the readers of a city see alike on the directory's
// first page: how many entries each category has, and the newest and the
// most recommended ones, more than are shown, as some may be gone since or
// blocked by the reader.
type ypHomeKept struct {
	total    int
	counts   map[int64]int // the first-level categories' too
	newest   []int64
	top      []int64
	hotlines []*YpHotline
}

const ypHomeSpare = 24

// ypHomeOf works it out from the middle of the city: whether one who goes to
// people comes as far as each reader is a little different, and the reader's
// own cards are asked again (YpHomeOf).
func (a *App) ypHomeOf(ctx context.Context, city *plazaInfo) (*ypHomeKept, error) {
	k, _, err := a.channels.ypHomes.Get(ctx, strconv.FormatInt(city.ID, 10), func(ctx context.Context) (*ypHomeKept, error) { return a.readYpHome(ctx, city) })
	return k, err
}

func (a *App) readYpHome(ctx context.Context, city *plazaInfo) (*ypHomeKept, error) {
	yr, err := a.ypRulesKept(ctx)
	if err != nil {
		return nil, err
	}
	_, cats, err := a.ypCategoriesKept(ctx, false)
	if err != nil {
		return nil, err
	}
	out := &ypHomeKept{counts: map[int64]int{}}
	if out.hotlines, err = ypHotlinesOf(ctx, a.DB, city.Country, city.ID); err != nil {
		return nil, err
	}
	var base []any
	where := ` FROM yp_entries e WHERE ` + ypOutSQL + ` AND ` + ypReachSQL(&ypCity{plaza: city, origin: city.Center}, false, func(v any) string {
		base = append(base, v)
		return "$" + strconv.Itoa(len(base))
	})
	err = rowsEach(ctx, a.DB, `SELECT e.category_id, e.extra_cats, count(*)`+where+` GROUP BY 1, 2`, base, func(r pgx.Rows) error {
		var cat int64
		var extra []int64
		var n int
		if err := r.Scan(&cat, &extra, &n); err != nil {
			return err
		}
		out.total += n
		// once in each of its categories, and once in each one above them
		of := map[int64]bool{}
		for _, id := range append([]int64{cat}, extra...) {
			if c := cats[id]; c != nil {
				out.counts[id] += n
				of[c.ParentID] = true
			}
		}
		for id := range of {
			if cats[id] != nil {
				out.counts[id] += n
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	read := func(more, order string, args []any) (ids []int64, err error) {
		err = rowsEach(ctx, a.DB, `SELECT e.id`+where+more+` ORDER BY `+order+` LIMIT `+strconv.Itoa(ypHomeSpare), args, func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			ids = append(ids, id)
			return err
		})
		return ids, err
	}
	args := slices.Clone(base)
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	if out.newest, err = read(` AND e.created_at > now() - make_interval(days => `+arg(yr.NewDays)+`)`, `e.created_at DESC, e.id DESC`, args); err != nil {
		return nil, err
	}
	args = slices.Clone(base)
	out.top, err = read(` AND e.rec_at IS NOT NULL AND NOT `+ypStaleSQL(yr, arg), `e.rec DESC, e.verified DESC, e.id DESC`, args)
	return out, err
}

// ypCounted are the categories with a city's counts, copies of the kept ones.
func ypCounted(top []*YpCategory, counts map[int64]int) []*YpCategory {
	out := make([]*YpCategory, len(top))
	for i, c := range top {
		n := *c
		n.Count = counts[c.ID]
		n.Subs = ypCounted(c.Subs, counts)
		if c.Subs == nil {
			n.Subs = nil
		}
		out[i] = &n
	}
	return out
}

// houseCounts are the homes out in a city, by deal (SP5).
type houseCounts struct{ rent, sale, biz int }

// newsChanged drops what readers were given of the news: one went out, was
// changed or taken down.
func (a *App) newsChanged() { a.channels.newsHomes.Forget(nil) }
