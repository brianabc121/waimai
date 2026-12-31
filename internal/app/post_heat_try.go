package app

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// The heat's "试算", a post's heat taken apart, and the writer's own list
// (docs/PLAZA_RECO_DESIGN.md §11, §12.3, §12.4). All of them count the
// people behind a heat with heatCountsAt, as the worker does: a number
// tried here is the number the worker would write.

// HeatLine is one kind of a post's heat: the people behind it, how many of
// them are new customers, what they count as by the three factors (§7.1),
// a person's points and what the kind brings.
type HeatLine struct {
	Kind    string  `json:"kind"`
	People  int     `json:"people"`
	New     int     `json:"new"`
	Counted float64 `json:"counted"`
	Points  float64 `json:"points"`
	Heat    float64 `json:"heat"`
}

// HeatDay is a post's heat at the end of a day.
type HeatDay struct {
	At   time.Time `json:"at"`
	Heat int       `json:"heat"`
}

// HeatLogLine is something that happened to a post's tier or reach: by its
// heat (up, down, out, in, expire, edit), by its readers further away
// (back, RC24) or by the platform's hand (pass, hold, manual, local, auto,
// gamed: By did it, with Note).
type HeatLogLine struct {
	At      time.Time `json:"at"`
	Heat    int       `json:"heat"`
	Tier    int       `json:"tier"`
	What    string    `json:"what"`
	ReachKm int       `json:"reach_km"`
	By      string    `json:"by,omitempty"`
	Note    string    `json:"note,omitempty"`
}

// HeatCity is a city a post is read in, with what was seen there: Home is
// its own; the others read it from afar, Km from their middle (Now: they do
// at this time).
type HeatCity struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Home   bool   `json:"home,omitempty"`
	Now    bool   `json:"now,omitempty"`
	Km     int    `json:"km,omitempty"`
	Views  int    `json:"views"`
	Opens  int    `json:"opens"`
	Enters int    `json:"enters"`
}

// HeatPostDetail is a post's heat taken apart (§9.3 "明细").
type HeatPostDetail struct {
	HeatPostRow
	Lines []HeatLine `json:"lines"`
	// ReportHeat: what the reports not decided take off
	ReportHeat float64       `json:"report_heat"`
	Curve      []HeatDay     `json:"curve"`
	Log        []HeatLogLine `json:"log"`
	Rules      HeatRules     `json:"rules"`
	// Live: it is in the plaza and has a heat (else why it has none shows from its state)
	Live bool `json:"live"`
	// CityList: its own city and those that read it from afar (§9.3);
	// FarPct: the part of those who opened it that did from another city
	CityList []HeatCity `json:"city_list"`
	FarPct   int        `json:"far_pct"`
	// OkKm: how far the platform let it through; SetKm: where the platform
	// holds it or pushed it; FarOK: its writer lets it be read further away
	OkKm  int  `json:"ok_km"`
	SetKm int  `json:"set_km"`
	FarOK bool `json:"far_ok"`
	// Avg: the points a reader of a post of its kind brings on average
	// (同类基准); Cuts: where the tiers of its country start today; Next,
	// NextPeople: what it is missing to the next tier
	Avg        float64 `json:"avg"`
	Cuts       []int   `json:"cuts"`
	Next       int     `json:"next"`
	NextPeople int     `json:"next_people"`
}

// citySeen is what was seen of a post in one city.
type citySeen struct {
	plazaID              int64
	views, opens, enters int
}

// citiesSeen reads that of all the posts at once (post_city_daily), the most
// seen city of each first: a page of a store's posts asks once, not post by
// post (docs/MERCHANT_PERF_DESIGN.md SD2).
func (a *App) citiesSeen(ctx context.Context, postIDs []int64) (map[int64][]citySeen, error) {
	out := map[int64][]citySeen{}
	err := rowsEach(ctx, a.DB, `SELECT post_id, plaza_id, sum(views)::int, sum(opens)::int, sum(enters)::int FROM post_city_daily
		WHERE post_id = ANY($1) GROUP BY post_id, plaza_id ORDER BY post_id, 3 DESC, plaza_id`, []any{postIDs}, func(rows pgx.Rows) error {
		var post int64
		var c citySeen
		if err := rows.Scan(&post, &c.plazaID, &c.views, &c.opens, &c.enters); err != nil {
			return err
		}
		out[post] = append(out[post], c)
		return nil
	})
	return out, err
}

// postCities lists the cities a post is read in with what was seen in each
// (citiesSeen): its own first, then those that read it from afar now, the
// nearest first, then those that did before.
func postCities(book *cityBook, seen []citySeen, plazaID int64, at *LatLng, reachKm int, lang string) []HeatCity {
	out := []HeatCity{}
	at2 := map[int64]int{}
	add := func(z *plazaInfo, c HeatCity) {
		c.ID, c.Name = z.ID, z.nameIn(lang)
		at2[z.ID] = len(out)
		out = append(out, c)
	}
	if home := book.byID[plazaID]; home != nil {
		add(home, HeatCity{Home: true})
	}
	for _, c := range book.far(plazaID, at, reachKm) {
		add(c.plazaInfo, HeatCity{Now: true, Km: int(math.Round(c.km))})
	}
	for _, c := range seen {
		i, ok := at2[c.plazaID]
		if !ok {
			z := book.byID[c.plazaID]
			if z == nil {
				continue
			}
			add(z, HeatCity{})
			i = at2[c.plazaID]
		}
		out[i].Views, out[i].Opens, out[i].Enters = c.views, c.opens, c.enters
	}
	return out
}

// lines takes a heat apart by kind; the last one is 不感兴趣, with what it
// takes off (no more than the rules' part of the rest).
func (r HeatRules) lines(c *heatCounts) []HeatLine {
	out := make([]HeatLine, 0, len(heatKinds)+1)
	pos := 0.0
	for _, k := range append(slices.Clone(heatKinds), heatDislike) {
		var n HeatCount
		if c != nil {
			n = c.kinds[k]
		}
		counted := c.counted(k, 0)
		heat := counted * r.Points[k]
		if k == heatDislike {
			// (0 with nobody: never "-0" on a page)
			if heat = -math.Max(0, math.Min(-heat, pos*float64(r.NegCap)/100)); heat == 0 {
				heat = 0
			}
		} else {
			pos += heat
		}
		out = append(out, HeatLine{Kind: k, People: n.People + n.New, New: n.New, Counted: math.Round(counted*10) / 10, Points: r.Points[k],
			Heat: math.Round(heat*10) / 10})
	}
	return out
}

// HeatPostOf answers a post's heat as it stands now, taken apart, with the
// last seven days and the tiers it went through.
func (a *App) HeatPostOf(ctx context.Context, id int64) (*HeatPostDetail, error) {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+heatPostCols+` FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id
		WHERE p.id=$1 AND p.status <> 'deleted'`, id)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanHeatPost)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	now, err := a.dressHeatPosts(ctx, rules, ps)
	if err != nil {
		return nil, err
	}
	env, err := readHeatEnv(ctx, a.DB, rules)
	if err != nil {
		return nil, err
	}
	// the table of tiers as it is for the post's country
	out := &HeatPostDetail{HeatPostRow: ps[0].HeatPostRow, Rules: rules.in(ps[0].Country), Curve: []HeatDay{}, Log: []HeatLogLine{}}
	out.Avg, out.Cuts = env.base(out.Country, out.Form), env.cuts(out.Country)
	out.Next, out.NextPeople = env.nextTier(out.Country, out.Tier, out.Heat, out.People, out.Back)
	c := now[id]
	out.Lines = rules.lines(c)
	out.ReportHeat = math.Round(c.reports*rules.Points[heatReport]*10) / 10
	// found made up: who was behind it is still said, but none of it counts,
	// and its line is at nothing from then on, as its heat is (review
	// d70f746 B24-16)
	var gamedAt *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT heat_gamed_at FROM posts WHERE id=$1`, id).Scan(&gamedAt); err != nil {
		return nil, err
	}
	if gamedAt != nil {
		out.ReportHeat = 0
		for i := range out.Lines {
			out.Lines[i].Counted, out.Lines[i].Heat = 0, 0
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts p WHERE p.id=$1 AND `+heatLiveSQL+`)`, id).Scan(&out.Live); err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	at := time.Now()
	ats := make([]time.Time, 7)
	for i := range ats {
		ats[i] = at.AddDate(0, 0, i-6)
	}
	days, err := heatCountsAt(ctx, a.DB, []int64{id}, ats, rules, cr)
	if err != nil {
		return nil, err
	}
	for i, t := range ats {
		if !t.Before(out.At) {
			heat := rules.score(days[heatKey{id, i}], out.Avg).Heat
			if gamedAt != nil && !t.Before(*gamedAt) {
				heat = 0
			}
			out.Curve = append(out.Curve, HeatDay{t, heat})
		}
	}
	err = rowsEach(ctx, a.DB, `SELECT l.at, l.heat, l.tier, l.what, l.reach_km, coalesce(u.username, ''), l.note
		FROM post_heat_log l LEFT JOIN users u ON u.id = l.admin_id WHERE l.post_id=$1 ORDER BY l.id DESC LIMIT 30`, []any{id}, func(rows pgx.Rows) error {
		var l HeatLogLine
		if err := rows.Scan(&l.At, &l.Heat, &l.Tier, &l.What, &l.ReachKm, &l.By, &l.Note); err != nil {
			return err
		}
		out.Log = append(out.Log, l)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT p.reach_ok_km, p.reach_set_km, coalesce(cp.far_ok, true) AND NOT `+postNearOnlySQL+`
		FROM posts p LEFT JOIN community_profiles cp ON cp.customer_id = p.customer_id WHERE p.id=$1`, id).Scan(&out.OkKm, &out.SetKm, &out.FarOK); err != nil {
		return nil, err
	}
	book, err := a.cityBook(ctx, cr, rules)
	if err != nil {
		return nil, err
	}
	seen, err := a.citiesSeen(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	out.CityList = postCities(book, seen[id], ps[0].plazaID, ps[0].at, out.ReachKm, "zh")
	opens, far := 0, 0
	for _, c := range out.CityList {
		if opens += c.Opens; !c.Home {
			far += c.Opens
		}
	}
	if opens > 0 {
		out.FarPct = (far*200 + opens) / (2 * opens)
	}
	return out, nil
}

// ---- 试算 ----

// HeatTryBand is a part of the posts by the highest heat they reached:
// From up to To (0: and above); Tier is the tier that starts there, 0 below
// the first.
type HeatTryBand struct {
	From  int `json:"from"`
	To    int `json:"to"`
	Tier  int `json:"tier"`
	Posts int `json:"posts"`
}

// HeatTryFrom is a city whose posts another city would read.
type HeatTryFrom struct {
	Name  string `json:"name"`
	Posts int    `json:"posts"`
}

// HeatTryCity is what a city would read: the posts of its own circle, and
// those from further away it gets by the tiers.
type HeatTryCity struct {
	ID      int64         `json:"id"`
	Name    string        `json:"name"`
	Country string        `json:"country"`
	Own     int           `json:"own"`
	Gain    int           `json:"gain"`
	From    []HeatTryFrom `json:"from"`
}

// HeatTryAlt is the first tier at another heat: the posts that would be
// read further away, and how many new ones a day that is.
type HeatTryAlt struct {
	Heat   int     `json:"heat"`
	Posts  int     `json:"posts"`
	PerDay float64 `json:"per_day"`
}

// HeatTryPost is a post that would reach a tier.
type HeatTryPost struct {
	ID     int64     `json:"id"`
	Body   string    `json:"body"`
	Author string    `json:"author"`
	Store  bool      `json:"store"`
	City   string    `json:"city"`
	Topic  string    `json:"topic"`
	At     time.Time `json:"at"`
	// Peak: the highest heat it reached, on PeakAt, with People behind it
	// who did more than look
	Peak   int       `json:"peak"`
	PeakAt time.Time `json:"peak_at"`
	People int       `json:"people"`
	Tier   int       `json:"tier"`
	Takes  bool      `json:"takes"`
	// by the rules as they are saved: the tier and the highest heat
	// (§12.3 "和现在的算法并排比")
	WasTier int `json:"was_tier"`
	WasPeak int `json:"was_peak"`
}

// HeatTry is the last 30 days counted again by rules not saved (§12.3).
type HeatTry struct {
	Days  int `json:"days"`
	Posts int `json:"posts"`
	// Capped: only the newest posts were counted
	Capped bool          `json:"capped"`
	Bands  []HeatTryBand `json:"bands"`
	// Cuts: where the tiers of the platform's table would start, worked out
	// from these posts as a night does (RC21)
	Cuts []int `json:"cuts"`
	// Tiers: of the posts that would be read further away, how many reach
	// each tier of the platform's table, by its heat and its people both; a
	// post of a country with a table of its own is in none of them
	Tiers []int `json:"tiers"`
	// Far: posts that would be read further away (a tier, and nothing that
	// keeps them in their city); Review: of them, those the platform would
	// look at first
	Far    int           `json:"far"`
	Review int           `json:"review"`
	Cities []HeatTryCity `json:"cities"`
	Alts   []HeatTryAlt  `json:"alts"`
	Top    []HeatTryPost `json:"top"`
	// against the rules as they are saved: Up, Down: the posts that would
	// reach a higher and a lower tier; Moves: the first of them, those that
	// move the most first
	Up    int           `json:"up"`
	Down  int           `json:"down"`
	Moves []HeatTryPost `json:"moves"`
}

type heatTryPost struct {
	HeatTryPost
	brandID, customerID int64
	country, form       string
	at                  *LatLng
}

// heatTried is what a set of rules makes of some posts over the last days:
// the highest heat of each with the day and the people then, the furthest
// tier it reached, and what a night would work out from them.
type heatTried struct {
	peak, people, tier map[int64]int
	peakAt             map[int64]time.Time
	env                *heatEnv
}

// tryHeat counts the posts at each of the times by the rules given (ats:
// now first). As a night does, the average of each kind of post is that of
// these posts as they stand now, and the tiers start where their highest
// heats say (without the day's limit of a fifth: there is no day before).
func (a *App) tryHeat(ctx context.Context, r HeatRules, cr CommunityRules, ps []*heatTryPost, ats []time.Time) (*heatTried, error) {
	ids := make([]int64, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	counts, err := heatCountsAt(ctx, a.DB, ids, ats, r, cr)
	if err != nil {
		return nil, err
	}
	samples := make([]heatSample, len(ps))
	for i, p := range ps {
		c := counts[heatKey{p.ID, 0}]
		samples[i] = heatSample{country: p.country, form: p.form, points: r.points(c, 0), views: c.met(0)}
	}
	out := &heatTried{peak: map[int64]int{}, people: map[int64]int{}, tier: map[int64]int{}, peakAt: map[int64]time.Time{}}
	env := heatNightOf(samples, r.RankMin).env(r)
	for i, p := range ps {
		base := env.base(p.country, p.form)
		out.peakAt[p.ID] = p.At
		for j, t := range ats {
			if h := r.score(counts[heatKey{p.ID, j}], base).Heat; h > out.peak[p.ID] {
				out.peak[p.ID], out.peakAt[p.ID], out.people[p.ID] = h, t, counts[heatKey{p.ID, j}].people
			}
		}
		samples[i].top = out.peak[p.ID]
	}
	out.env = heatNightOf(samples, r.RankMin).env(r)
	for _, p := range ps {
		rc, cuts, base := r.in(p.country), out.env.cuts(p.country), out.env.base(p.country, p.form)
		for j := range ats {
			if c := counts[heatKey{p.ID, j}]; c != nil {
				out.tier[p.ID] = max(out.tier[p.ID], rc.tierOf(r.score(c, base).Heat, c.people, cuts))
			}
		}
	}
	return out, nil
}

// TryHeatRules counts the posts of the last 30 days again by the rules
// given, day by day, and answers what they would do: how many posts reach
// each tier, what each city would read from further away, the same with the
// first tier at half and at twice its heat, and which posts would stand
// higher or lower than by the rules as they are saved. Nothing is written.
func (a *App) TryHeatRules(ctx context.Context, r HeatRules) (*HeatTry, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	saved, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &HeatTry{Days: heatTryDays, Bands: []HeatTryBand{}, Cities: []HeatTryCity{}, Alts: []HeatTryAlt{}, Top: []HeatTryPost{}, Moves: []HeatTryPost{}}
	var ps []*heatTryPost
	err = rowsEach(ctx, a.DB, `SELECT p.id, left(p.body, 120), p.author = 'brand', coalesce(p.brand_id, 0), coalesce(p.customer_id, 0),
			coalesce(z.name, ''), coalesce(z.country_code, ''), CASE WHEN p.author = 'brand' THEN 'store' ELSE p.topic END, p.publish_at, p.lat, p.lng,
			p.travel <> 'local_only', `+heatFormSQL+`
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id
		WHERE `+heatInSQL+` AND p.publish_at > now() - make_interval(days => $2) ORDER BY p.publish_at DESC, p.id DESC LIMIT $1`,
		[]any{heatTryMax + 1, heatTryDays}, func(rows pgx.Rows) error {
			p := &heatTryPost{}
			var lat, lng *float64
			if err := rows.Scan(&p.ID, &p.Body, &p.Store, &p.brandID, &p.customerID, &p.City, &p.country, &p.Topic, &p.At, &lat, &lng,
				&p.Takes, &p.form); err != nil {
				return err
			}
			if lat != nil && lng != nil {
				p.at = &LatLng{*lat, *lng}
			}
			ps = append(ps, p)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if len(ps) > heatTryMax {
		ps, out.Capped = ps[:heatTryMax], true
	}
	out.Posts = len(ps)
	// the heat at this time of each of the last days, today's first
	now := time.Now()
	ats := make([]time.Time, heatTryDays)
	for i := range ats {
		ats[i] = now.AddDate(0, 0, -i)
	}
	tried, err := a.tryHeat(ctx, r, cr, ps, ats)
	if err != nil {
		return nil, err
	}
	was, err := a.tryHeat(ctx, saved, cr, ps, ats)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		p.Peak, p.PeakAt, p.People, p.Tier = tried.peak[p.ID], tried.peakAt[p.ID], tried.people[p.ID], tried.tier[p.ID]
		p.WasPeak, p.WasTier = was.peak[p.ID], was.tier[p.ID]
	}
	out.Cuts = tried.env.cuts("")
	out.Tiers = make([]int, len(r.Tiers))

	// the bands: three below the first tier, then each tier (by the
	// platform's table; a country's own is counted in the tiers below)
	t1 := 100
	if len(out.Cuts) > 0 {
		t1 = out.Cuts[0]
	}
	edges := []int{0}
	for _, e := range []int{t1 / 10, t1 / 2} {
		if e > edges[len(edges)-1] {
			edges = append(edges, e)
		}
	}
	for i, e := range edges {
		b := HeatTryBand{From: e, To: t1}
		if i+1 < len(edges) {
			b.To = edges[i+1]
		}
		if len(r.Tiers) == 0 && i+1 == len(edges) {
			b.To = 0
		}
		out.Bands = append(out.Bands, b)
	}
	for i, cut := range out.Cuts {
		b := HeatTryBand{From: cut, Tier: i + 1}
		if i+1 < len(out.Cuts) {
			b.To = out.Cuts[i+1]
		}
		out.Bands = append(out.Bands, b)
	}
	for _, p := range ps {
		for i := len(out.Bands) - 1; i >= 0; i-- {
			if p.Peak >= out.Bands[i].From {
				out.Bands[i].Posts++
				break
			}
		}
		if p.Tier > 0 && p.Takes {
			out.Far++
			if len(r.Countries[p.country].Tiers) == 0 && p.Tier <= len(out.Tiers) {
				out.Tiers[p.Tier-1]++
			}
			if r.in(p.country).Tiers[p.Tier-1].Gate == "review" {
				out.Review++
			}
		}
		switch {
		case p.Tier > p.WasTier:
			out.Up++
		case p.Tier < p.WasTier:
			out.Down++
		}
	}

	// the first tier at half, at its own and at twice its heat
	if len(r.Tiers) > 0 {
		for _, h := range []int{max(1, t1/2), t1, t1 * 2} {
			alt := HeatTryAlt{Heat: h}
			for _, p := range ps {
				if p.Takes && p.Peak >= h && p.People >= r.in(p.country).Tiers[0].People {
					alt.Posts++
				}
			}
			alt.PerDay = math.Round(float64(alt.Posts)*10/heatTryDays) / 10
			out.Alts = append(out.Alts, alt)
		}
	}

	// what each city customers see would read
	all, err := allPlazas(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	for _, z := range all {
		if z.Center == nil || !z.shown(cr) {
			continue
		}
		city := HeatTryCity{ID: z.ID, Name: z.Name, Country: z.Country, From: []HeatTryFrom{}}
		from := map[string]int{}
		for _, p := range ps {
			if p.at == nil {
				continue
			}
			same := p.country == z.Country
			km := circleKm(*z.Center, *p.at)
			if same && km <= float64(z.RadiusKm) {
				city.Own++
				continue
			}
			// a city that takes none from afar gains none
			if !z.HeatIn || p.Tier == 0 || !p.Takes {
				continue
			}
			// its own country's, and from abroad what is read everywhere (RC15)
			reach := r.in(p.country).kmOf(p.Tier)
			if (same || (reach >= heatWorldKm && r.crosses(p.country, z.Country))) && km <= float64(z.RadiusKm+reach) {
				city.Gain++
				from[p.City]++
			}
		}
		for name, n := range from {
			city.From = append(city.From, HeatTryFrom{name, n})
		}
		sort.Slice(city.From, func(i, j int) bool {
			if city.From[i].Posts != city.From[j].Posts {
				return city.From[i].Posts > city.From[j].Posts
			}
			return city.From[i].Name < city.From[j].Name
		})
		if len(city.From) > 3 {
			city.From = city.From[:3]
		}
		out.Cities = append(out.Cities, city)
	}
	sort.SliceStable(out.Cities, func(i, j int) bool {
		if out.Cities[i].Gain != out.Cities[j].Gain {
			return out.Cities[i].Gain > out.Cities[j].Gain
		}
		return out.Cities[i].Own > out.Cities[j].Own
	})

	// the posts that would reach a tier, the hottest first; and those that
	// would stand elsewhere than by the saved rules, the furthest moved first
	var top, moves []*heatTryPost
	for _, p := range ps {
		if p.Tier > 0 {
			top = append(top, p)
		}
		if p.Tier != p.WasTier {
			moves = append(moves, p)
		}
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].Peak > top[j].Peak })
	if len(top) > 30 {
		top = top[:30]
	}
	abs := func(n int) int { return max(n, -n) }
	sort.SliceStable(moves, func(i, j int) bool {
		if a, b := abs(moves[i].Tier-moves[i].WasTier), abs(moves[j].Tier-moves[j].WasTier); a != b {
			return a > b
		}
		return max(moves[i].Peak, moves[i].WasPeak) > max(moves[j].Peak, moves[j].WasPeak)
	})
	if len(moves) > 30 {
		moves = moves[:30]
	}
	var brands, customers []int64
	for _, p := range append(slices.Clone(top), moves...) {
		if p.brandID != 0 {
			brands = append(brands, p.brandID)
		} else {
			customers = append(customers, p.customerID)
		}
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	cf, err := customerFaces(ctx, a.DB, customers)
	if err != nil {
		return nil, err
	}
	name := func(p *heatTryPost) {
		if p.brandID != 0 {
			p.Author = bf[p.brandID].Name
		} else {
			p.Author = cf[p.customerID].Name
		}
	}
	for _, p := range top {
		name(p)
		out.Top = append(out.Top, p.HeatTryPost)
	}
	for _, p := range moves {
		name(p)
		out.Moves = append(out.Moves, p.HeatTryPost)
	}
	return out, nil
}

// ---- the writer's own ----

// MyHeatPost is a post of the customer's with its heat (§11, RC73).
type MyHeatPost struct {
	ID       int64     `json:"id"`
	Body     string    `json:"body"`
	Thumb    string    `json:"thumb,omitempty"`
	At       time.Time `json:"at"`
	Heat     int       `json:"heat"`
	Likes    int       `json:"likes"`
	Comments int       `json:"comments"`
	// the tier its heat reached; Next, NextPeople: the heat and the people
	// still missing to the next one (0 at the last); Home: its own city;
	// Cities: the first of those that read it from afar, CityN of them (All:
	// its whole country; World: abroad too); Pick: by the platform's hand
	Tier       int      `json:"tier,omitempty"`
	Next       int      `json:"next,omitempty"`
	NextPeople int      `json:"next_people,omitempty"`
	Home       string   `json:"home,omitempty"`
	Cities     []string `json:"cities,omitempty"`
	CityN      int      `json:"city_n,omitempty"`
	All        bool     `json:"all,omitempty"`
	World      bool     `json:"world,omitempty"`
	Pick       bool     `json:"pick,omitempty"`
	// Stay: why it stays in its city whatever its heat: off (the writer's
	// own switch), near (the writer keeps this one to those near, RC6),
	// topic (what it is about does not go further), wait (the
	// platform looks first), reports (reports not decided), held, local,
	// gamed (the platform decided; see the record below)
	Stay string `json:"stay,omitempty"`
	// Back: the readers further away did little with it: it went back a
	// tier (RC24: said as it is, no penalty)
	Back bool `json:"back,omitempty"`
	// Vs: how it does against posts of its kind, in three words only
	// (more, same, less; RC73: no number, which would be one more thing to
	// game); "" while too few people met it to say
	Vs string `json:"vs,omitempty"`
	// Lines: what the heat is made of, kind by kind (those with nobody left out)
	Lines []HeatLine `json:"lines,omitempty"`
	// People: those who did more than look
	People int `json:"people,omitempty"`
	// Seen: the signed-in people who met it (as the heat counts them: not
	// its writer, not the platform's own accounts), SeenFar of them outside
	// its city; SeenCities: the first of the cities other than its own it
	// was met in, SeenCityN of them (RC73)
	Seen       int      `json:"seen,omitempty"`
	SeenFar    int      `json:"seen_far,omitempty"`
	SeenCities []string `json:"seen_cities,omitempty"`
	SeenCityN  int      `json:"seen_city_n,omitempty"`
	// Trial: it is new and shown to its first readers (RC28, RC31): Seen of
	// the list's TrialViews, within TrialHours of its going out
	Trial bool `json:"trial,omitempty"`
}

// MyHeat is the heat of the customer's posts in the plaza.
type MyHeat struct {
	Posts []MyHeatPost `json:"posts"`
	// Points: what a person is worth for each kind, to say how the heat is
	// made; Days: what people did counts for this long, half after HalfHours
	Points    map[string]float64 `json:"points"`
	Days      int                `json:"days"`
	HalfHours int                `json:"half_hours"`
	// FarOK: the customer lets cities further away read their hot posts
	FarOK bool `json:"far_ok"`
	// a new post is shown to TrialViews people within TrialHours (RC28)
	TrialViews int `json:"trial_views"`
	TrialHours int `json:"trial_hours"`
}

// heatVs says how a quality factor reads to a writer (RC73).
func heatVs(q100, views, least int) string {
	switch {
	case views < least:
		return ""
	case q100 >= 120:
		return "more"
	case q100 < 80:
		return "less"
	}
	return "same"
}

// MyHeatOf lists the customer's posts in the plaza of the last 30 days (and
// older ones that still have a heat) with their heat, the newest first: for
// "社区记录".
func (a *App) MyHeatOf(ctx context.Context, customerID int64) (*MyHeat, error) {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &MyHeat{Posts: []MyHeatPost{}, Points: rules.Points, Days: rules.WindowDays, HalfHours: rules.HalfHours, FarOK: true,
		TrialViews: rr.TrialViews, TrialHours: rr.TrialHours}
	if err := a.DB.QueryRow(ctx, `SELECT far_ok FROM community_profiles WHERE customer_id=$1`, customerID).Scan(&out.FarOK); err != nil && !isNoRows(err) {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	var lang string
	if err := a.DB.QueryRow(ctx, `SELECT lang FROM customers WHERE id=$1`, customerID).Scan(&lang); err != nil && !isNoRows(err) {
		return nil, err
	}
	book, err := a.cityBook(ctx, cr, rules)
	if err != nil {
		return nil, err
	}
	env, err := readHeatEnv(ctx, a.DB, rules)
	if err != nil {
		return nil, err
	}
	var ids []int64
	// where each is: to tell the cities it was met in from its own
	type place struct {
		plaza   int64
		country string
		at      *LatLng
	}
	places := map[int64]place{}
	args := []any{customerID, rules.GamedDays}
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
	err = rowsEach(ctx, a.DB, `SELECT p.id, left(p.body, 80), coalesce(CASE WHEN p.media->0->>'t' = 'image' THEN p.media->0->>'url' ELSE p.media->0->>'poster' END, ''), p.publish_at, p.heat, p.likes, p.comments,
			p.heat_tier, p.reach_km, p.reach_mode, p.reach_wait, p.travel = 'local_only', `+postNearOnlySQL+`,
			p.heat_gamed_at IS NOT NULL OR EXISTS (SELECT 1 FROM posts g WHERE g.customer_id = p.customer_id AND g.heat_gamed_at > now() - make_interval(days => $2)),
			coalesce(p.plaza_id, 0), p.lat, p.lng, p.heat_q, p.heat_people, p.heat_views, p.reach_back, `+recoTrialSQL(rr, arg)+`
		FROM posts p WHERE p.customer_id=$1 AND p.author = 'customer' AND `+heatLiveSQL+` ORDER BY p.publish_at DESC, p.id DESC LIMIT 30`,
		args, func(rows pgx.Rows) error {
			var p MyHeatPost
			var tier, km, q100, views, back int
			var mode, wait string
			var gamed, stays, near bool
			var plazaID int64
			var lat, lng *float64
			if err := rows.Scan(&p.ID, &p.Body, &p.Thumb, &p.At, &p.Heat, &p.Likes, &p.Comments, &tier, &km, &mode, &wait, &stays, &near, &gamed, &plazaID, &lat, &lng,
				&q100, &p.People, &views, &back, &p.Trial); err != nil {
				return err
			}
			// as the worker last counted them; counted again below
			p.Tier, p.Back, p.Seen = tier, back > 0, views
			country := ""
			if z := book.byID[plazaID]; z != nil {
				p.Home, country = z.nameIn(lang), z.Country
			}
			pl := place{plaza: plazaID, country: country}
			if lat != nil && lng != nil {
				pl.at = &LatLng{*lat, *lng}
			}
			places[p.ID] = pl
			// by the table of its country where it has one
			p.Next, p.NextPeople = env.nextTier(country, tier, p.Heat, p.People, back)
			if !gamed {
				p.Vs = heatVs(q100, views, rules.QViews)
			}
			if km > 0 && lat != nil && lng != nil {
				far := book.far(plazaID, &LatLng{*lat, *lng}, km)
				p.Cities, p.CityN, p.All, p.World, p.Pick = cityNames(far, lang, 3), len(far), km >= heatAllKm, km >= heatWorldKm, mode == "manual"
			}
			switch {
			case gamed:
				p.Stay = "gamed"
			case mode == "local" || mode == "held":
				p.Stay = mode
			case !out.FarOK:
				p.Stay = "off"
			case near:
				p.Stay = "near"
			case mode != "manual" && stays:
				p.Stay = "topic"
			case wait == "review" || wait == "new" || wait == "suspect":
				p.Stay = "wait"
			case wait == "reports":
				p.Stay = "reports"
			}
			if !gamed {
				ids = append(ids, p.ID)
			}
			out.Posts = append(out.Posts, p)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// what each heat is made of now, kind by kind
	counts, err := heatCountsAt(ctx, a.DB, ids, []time.Time{time.Now()}, rules, cr)
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	var all []int64
	for i := range out.Posts {
		p := &out.Posts[i]
		at[p.ID], all = i, append(all, p.ID)
		if c := counts[heatKey{p.ID, 0}]; c != nil {
			// the people who met it, as they are now (RC73)
			p.Seen, p.SeenFar = c.met(0), c.met(1)
			for _, l := range rules.lines(c) {
				if l.People > 0 {
					p.Lines = append(p.Lines, l)
				}
			}
		}
		// its first readers are all there: said no more (RC31)
		p.Trial = p.Trial && p.Seen < rr.TrialViews
	}
	// the cities other than its own it was met in, the one that saw most first
	if err := rowsEach(ctx, a.DB, `SELECT post_id, plaza_id FROM post_city_daily WHERE post_id = ANY($1) GROUP BY 1, 2 HAVING sum(views) > 0
		ORDER BY 1, sum(views) DESC, 2`, []any{all}, func(rows pgx.Rows) error {
		var id, city int64
		if err := rows.Scan(&id, &city); err != nil {
			return err
		}
		p, pl, z := &out.Posts[at[id]], places[id], book.byID[city]
		if z == nil || seenScope(z, pl.plaza, pl.country, pl.at, rules.NearKm) == "city" {
			return nil
		}
		if p.SeenCityN++; len(p.SeenCities) < 3 {
			p.SeenCities = append(p.SeenCities, z.nameIn(lang))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for i := range out.Posts {
		// a city's numbers count the readers not signed in too: no city
		// named where none of the people counted is from
		if out.Posts[i].SeenFar == 0 {
			out.Posts[i].SeenCities, out.Posts[i].SeenCityN = nil, 0
		}
	}
	// what is read further away comes first, the furthest on top
	sort.SliceStable(out.Posts, func(i, j int) bool { return out.Posts[i].CityN > out.Posts[j].CityN })
	return out, nil
}

// postHeats reads the heat of posts: 0 for those with none.
func (a *App) postHeats(ctx context.Context, ids []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, a.DB, `SELECT id, heat FROM posts WHERE id = ANY($1) AND heat > 0`, []any{ids}, func(rows pgx.Rows) error {
		var id int64
		var heat int
		if err := rows.Scan(&id, &heat); err != nil {
			return err
		}
		out[id] = heat
		return nil
	})
	return out, err
}
