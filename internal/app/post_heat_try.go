package app

import (
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// The heat's "试算", a post's heat taken apart, and the writer's own list
// (docs/PLAZA_HEAT_DESIGN.md §8, §9.2, §9.3). All of them count the people
// behind a heat with heatCountsAt, as the worker does: a number tried here
// is the number the worker would write.

// HeatLine is one kind of a post's heat: the people behind it, how many of
// them are new customers, what they count as, a person's points and what
// the kind brings.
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
// heat (up, down, out, in, expire, edit) or by the platform's hand (pass,
// hold, manual, local, auto, gamed: By did it, with Note).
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
}

// postCities lists the cities a post is read in with what was seen in each
// (post_city_daily): its own first, then those that read it from afar now,
// the nearest first, then those that did before.
func (a *App) postCities(ctx context.Context, book *cityBook, postID, plazaID int64, at *LatLng, reachKm int, lang string) ([]HeatCity, error) {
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
	err := rowsEach(ctx, a.DB, `SELECT plaza_id, sum(views)::int, sum(opens)::int, sum(enters)::int FROM post_city_daily WHERE post_id=$1
		GROUP BY plaza_id ORDER BY 2 DESC, 1`, []any{postID}, func(rows pgx.Rows) error {
		var id int64
		var c HeatCity
		if err := rows.Scan(&id, &c.Views, &c.Opens, &c.Enters); err != nil {
			return err
		}
		i, ok := at2[id]
		if !ok {
			z := book.byID[id]
			if z == nil {
				return nil
			}
			add(z, HeatCity{})
			i = at2[id]
		}
		out[i].Views, out[i].Opens, out[i].Enters = c.Views, c.Opens, c.Enters
		return nil
	})
	return out, err
}

// lines takes a heat apart by kind.
func (r HeatRules) lines(c *heatCounts) []HeatLine {
	out := make([]HeatLine, 0, len(heatKinds))
	for _, k := range heatKinds {
		var n HeatCount
		if c != nil {
			n = c.kinds[k]
		}
		counted := r.counted(n)
		out = append(out, HeatLine{Kind: k, People: n.People + n.New, New: n.New, Counted: counted, Points: r.Points[k],
			Heat: math.Round(counted*r.Points[k]*10) / 10})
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
	// the table of tiers as it is for the post's country
	out := &HeatPostDetail{HeatPostRow: ps[0].HeatPostRow, Rules: rules.in(ps[0].Country), Curve: []HeatDay{}, Log: []HeatLogLine{}}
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
			heat := rules.score(days[heatKey{id, i}])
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
	if err := a.DB.QueryRow(ctx, `SELECT p.reach_ok_km, p.reach_set_km, coalesce(cp.far_ok, true)
		FROM posts p LEFT JOIN community_profiles cp ON cp.customer_id = p.customer_id WHERE p.id=$1`, id).Scan(&out.OkKm, &out.SetKm, &out.FarOK); err != nil {
		return nil, err
	}
	book, err := a.cityBook(ctx, cr, rules)
	if err != nil {
		return nil, err
	}
	if out.CityList, err = a.postCities(ctx, book, id, ps[0].plazaID, ps[0].at, out.ReachKm, "zh"); err != nil {
		return nil, err
	}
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
// From up to To (0: and above); Tier is the tier that is, 0 below the first.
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
	// Peak: the highest heat it reached, on PeakAt
	Peak   int       `json:"peak"`
	PeakAt time.Time `json:"peak_at"`
	Tier   int       `json:"tier"`
	Takes  bool      `json:"takes"`
}

// HeatTry is the last 30 days counted again by rules not saved (§9.2).
type HeatTry struct {
	Days  int `json:"days"`
	Posts int `json:"posts"`
	// Capped: only the newest posts were counted
	Capped bool          `json:"capped"`
	Bands  []HeatTryBand `json:"bands"`
	// Far: posts that would be read further away (a tier, and a topic that
	// takes part); Review: of them, those the platform would look at first
	Far    int           `json:"far"`
	Review int           `json:"review"`
	Cities []HeatTryCity `json:"cities"`
	Alts   []HeatTryAlt  `json:"alts"`
	Top    []HeatTryPost `json:"top"`
}

type heatTryPost struct {
	HeatTryPost
	brandID, customerID int64
	country             string
	at                  *LatLng
}

// TryHeatRules counts the posts of the last 30 days again by the rules
// given, day by day, and answers what they would do: how many posts reach
// each tier, what each city would read from further away, and the same with
// the first tier at half and at twice its heat. Nothing is written.
func (a *App) TryHeatRules(ctx context.Context, r HeatRules) (*HeatTry, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &HeatTry{Days: heatTryDays, Bands: []HeatTryBand{}, Cities: []HeatTryCity{}, Alts: []HeatTryAlt{}, Top: []HeatTryPost{}}
	var ps []*heatTryPost
	err = rowsEach(ctx, a.DB, `SELECT p.id, left(p.body, 120), p.author = 'brand', coalesce(p.brand_id, 0), coalesce(p.customer_id, 0),
			coalesce(z.name, ''), coalesce(z.country_code, ''), CASE WHEN p.author = 'brand' THEN 'store' ELSE p.topic END, p.publish_at, p.lat, p.lng
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id WHERE `+heatLiveSQL+` ORDER BY p.publish_at DESC, p.id DESC LIMIT $1`,
		[]any{heatTryMax + 1}, func(rows pgx.Rows) error {
			p := &heatTryPost{}
			var lat, lng *float64
			if err := rows.Scan(&p.ID, &p.Body, &p.Store, &p.brandID, &p.customerID, &p.City, &p.country, &p.Topic, &p.At, &lat, &lng); err != nil {
				return err
			}
			if lat != nil && lng != nil {
				p.at = &LatLng{*lat, *lng}
			}
			p.Takes = slices.Contains(r.Topics, p.Topic)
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
	ids := make([]int64, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	counts, err := heatCountsAt(ctx, a.DB, ids, ats, r, cr)
	if err != nil {
		return nil, err
	}
	// a post's highest heat of those days
	for _, p := range ps {
		p.PeakAt = p.At
		for i, t := range ats {
			if h := r.score(counts[heatKey{p.ID, i}]); h > p.Peak {
				p.Peak, p.PeakAt = h, t
			}
		}
		// by the table of its country where it has one (§6.5)
		p.Tier = r.in(p.country).tierOf(p.Peak)
	}

	// the bands: three below the first tier, then each tier (by the
	// platform's table; a country's own is counted in the tiers below)
	t1 := 100
	if len(r.Tiers) > 0 {
		t1 = r.Tiers[0].Heat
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
	for i, t := range r.Tiers {
		b := HeatTryBand{From: t.Heat, Tier: i + 1}
		if i+1 < len(r.Tiers) {
			b.To = r.Tiers[i+1].Heat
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
			if r.in(p.country).Tiers[p.Tier-1].Gate == "review" {
				out.Review++
			}
		}
	}

	// the first tier at half, at its own and at twice its heat
	if len(r.Tiers) > 0 {
		for _, h := range []int{max(1, t1/2), t1, t1 * 2} {
			alt := HeatTryAlt{Heat: h}
			for _, p := range ps {
				if p.Takes && p.Peak >= h {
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
			// its own country's, and those of a country the border is open with (§6.5)
			if p.at == nil || !r.crosses(p.country, z.Country) {
				continue
			}
			km := circleKm(*z.Center, *p.at)
			if km <= float64(z.RadiusKm) && p.country == z.Country {
				city.Own++
				continue
			}
			// a city that takes none from afar gains none
			if !z.HeatIn || p.Tier == 0 || !p.Takes {
				continue
			}
			if t := r.in(p.country).Tiers[p.Tier-1]; t.All || km <= float64(z.RadiusKm+t.Km) {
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

	// the posts that would reach a tier, the hottest first
	var top []*heatTryPost
	for _, p := range ps {
		if p.Tier > 0 {
			top = append(top, p)
		}
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].Peak > top[j].Peak })
	if len(top) > 30 {
		top = top[:30]
	}
	var brands, customers []int64
	for _, p := range top {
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
	for _, p := range top {
		if p.brandID != 0 {
			p.Author = bf[p.brandID].Name
		} else {
			p.Author = cf[p.customerID].Name
		}
		out.Top = append(out.Top, p.HeatTryPost)
	}
	return out, nil
}

// ---- the writer's own ----

// MyHeatPost is a post of the customer's with its heat (§8).
type MyHeatPost struct {
	ID       int64     `json:"id"`
	Body     string    `json:"body"`
	Thumb    string    `json:"thumb,omitempty"`
	At       time.Time `json:"at"`
	Heat     int       `json:"heat"`
	Likes    int       `json:"likes"`
	Comments int       `json:"comments"`
	// with posts read further away (MyHeat.Far): the tier its heat reached;
	// Next: the heat still missing to the next one (0 at the last); Home: its
	// own city; Cities: the first of those that read it from afar, CityN of
	// them (All: its whole country); Pick: by the platform's hand
	Tier   int      `json:"tier,omitempty"`
	Next   int      `json:"next,omitempty"`
	Home   string   `json:"home,omitempty"`
	Cities []string `json:"cities,omitempty"`
	CityN  int      `json:"city_n,omitempty"`
	All    bool     `json:"all,omitempty"`
	Pick   bool     `json:"pick,omitempty"`
	// Stay: why it stays in its city whatever its heat: off (the writer's
	// own switch), topic (its topic does not go further), wait (the
	// platform looks first), reports (reports not decided), held, local,
	// gamed (the platform decided; see the record below)
	Stay string `json:"stay,omitempty"`
}

// MyHeat is the heat of the customer's posts in the plaza.
type MyHeat struct {
	// On: the platform works the heat out
	On    bool         `json:"on"`
	Posts []MyHeatPost `json:"posts"`
	// Points: what a person is worth for each kind, to say how the heat is made
	Points map[string]float64 `json:"points"`
	Days   int                `json:"days"`
	// Far: hot posts are read in cities further away (§6); FarOK: and the
	// customer lets theirs be
	Far   bool `json:"far"`
	FarOK bool `json:"far_ok"`
}

// MyHeatOf lists the customer's posts in the plaza of the last 30 days with
// their heat, the newest first: for "社区记录".
func (a *App) MyHeatOf(ctx context.Context, customerID int64) (*MyHeat, error) {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &MyHeat{On: rules.Mode != "off", Posts: []MyHeatPost{}, Points: rules.Points, Days: rules.WindowDays, Far: rules.Mode == "on", FarOK: true}
	if !out.On {
		return out, nil
	}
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
	var book *cityBook
	if out.Far {
		if book, err = a.cityBook(ctx, cr, rules); err != nil {
			return nil, err
		}
	}
	err = rowsEach(ctx, a.DB, `SELECT p.id, left(p.body, 80), coalesce(CASE WHEN p.media->0->>'t' = 'image' THEN p.media->0->>'url' ELSE p.media->0->>'poster' END, ''), p.publish_at, p.heat, p.likes, p.comments,
			p.heat_tier, p.reach_km, p.reach_mode, p.reach_wait, p.topic,
			p.heat_gamed_at IS NOT NULL OR EXISTS (SELECT 1 FROM posts g WHERE g.customer_id = p.customer_id AND g.heat_gamed_at > now() - make_interval(days => $2)),
			coalesce(p.plaza_id, 0), p.lat, p.lng
		FROM posts p WHERE p.customer_id=$1 AND p.author = 'customer' AND `+heatLiveSQL+` ORDER BY p.publish_at DESC, p.id DESC LIMIT 30`,
		[]any{customerID, rules.GamedDays}, func(rows pgx.Rows) error {
			var p MyHeatPost
			var tier, km int
			var mode, wait, topic string
			var gamed bool
			var plazaID int64
			var lat, lng *float64
			if err := rows.Scan(&p.ID, &p.Body, &p.Thumb, &p.At, &p.Heat, &p.Likes, &p.Comments, &tier, &km, &mode, &wait, &topic, &gamed, &plazaID, &lat, &lng); err != nil {
				return err
			}
			if out.Far {
				p.Tier = tier
				tiers := rules.Tiers
				if z := book.byID[plazaID]; z != nil {
					p.Home = z.nameIn(lang)
					// by the table of its country where it has one
					tiers = rules.in(z.Country).Tiers
				}
				if tier < len(tiers) {
					p.Next = tiers[tier].Heat - p.Heat
				}
				if km > 0 && lat != nil && lng != nil {
					far := book.far(plazaID, &LatLng{*lat, *lng}, km)
					p.Cities, p.CityN, p.All, p.Pick = cityNames(far, lang, 3), len(far), km >= heatAllKm, mode == "manual"
				}
				switch {
				case gamed:
					p.Stay = "gamed"
				case mode == "local" || mode == "held":
					p.Stay = mode
				case !out.FarOK:
					p.Stay = "off"
				case mode != "manual" && !slices.Contains(rules.Topics, topic):
					p.Stay = "topic"
				case wait == "review" || wait == "new" || wait == "suspect":
					p.Stay = "wait"
				case wait == "reports":
					p.Stay = "reports"
				}
			}
			out.Posts = append(out.Posts, p)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// what is read further away comes first, the furthest on top (§8)
	sort.SliceStable(out.Posts, func(i, j int) bool { return out.Posts[i].CityN > out.Posts[j].CityN })
	return out, nil
}

// postHeats reads the heat of posts: 0 for those with none, and for all
// while the platform does not work it out.
func (a *App) postHeats(ctx context.Context, ids []int64) (map[int64]int, bool, error) {
	out := map[int64]int{}
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil || rules.Mode == "off" || len(ids) == 0 {
		return out, err == nil && rules.Mode != "off", err
	}
	err = rowsEach(ctx, a.DB, `SELECT id, heat FROM posts WHERE id = ANY($1) AND heat > 0`, []any{ids}, func(rows pgx.Rows) error {
		var id int64
		var heat int
		if err := rows.Scan(&id, &heat); err != nil {
			return err
		}
		out[id] = heat
		return nil
	})
	return out, true, err
}
