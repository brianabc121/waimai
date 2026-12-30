package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The heat of a post in the plaza, 热度 2.0 (docs/PLAZA_RECO_DESIGN.md §7;
// the platform's hand, the cities and the guards are those of
// docs/PLAZA_HEAT_DESIGN.md §6–§10). Every few minutes each post's heat is
// worked out again:
//
//	heat = points × quality
//
// The points are what people did with it: each person once for each kind,
// by three factors (what the person counts as, how they stand to the writer,
// how long ago it was). The quality says how the post does against its
// kind: the points each person who met it brought, over the average of the
// posts of its country and form, between a half and two. A heat past a tier
// of the platform's table takes the post further (post_reach.go). Every
// number is the platform's to set, and can be tried on the last 30 days
// before it is saved. No money, no balance.

const (
	// heatInterval is how often the heat is worked out (§16.2): that of the
	// posts something happened to, and every heatAllInterval that of all of
	// them. A post nothing happened to loses 1.4% of its heat in an hour, all
	// of them alike (docs/PLAZA_PERF_DESIGN.md PF6)
	heatInterval    = 5 * time.Minute
	heatAllInterval = time.Hour
	// heatLiveDays: a post is worked out for this long whatever its heat,
	// and after that for as long as it still has one (§7.3: no more back to
	// nothing on the 30th day; what people did counts less by itself)
	heatLiveDays = 30
	// heatTryDays: "试算" looks at the posts of these last days (§12.3)
	heatTryDays = 30
	// heatTryMax: and at this many of them at most, the newest
	heatTryMax = 3000
	// heatBatch: posts counted in one query
	heatBatch = 200
	// heatTiersMax: tiers the platform may set (RC22)
	heatTiersMax = 6
	// heatSeenDays: the marks of who met, opened and shared a post are kept
	// this long: the longest window (30) and the days "试算" looks back (30)
	heatSeenDays = 61
	// heatRankDays: the posts of these days say where the tiers start and
	// what the average of a kind is (RC21, §7.1)
	heatRankDays = 30
	// heatCutStep: where a tier starts moves by this part a day at most (RC21)
	heatCutStep = 0.2
)

// heatKinds are the things people do that make a post's heat, in the order
// they are shown (§7.1): opening it, reading it with care, liking it,
// keeping it, a comment (one of fewer than five letters counts apart, and
// one its writer answered brings something more), passing it on, following
// its writer from it. "dislike" (不感兴趣, from the third batch on) and
// "report" take from it. A kind added here needs its people in heatCountSQL.
var heatKinds = []string{"open", "read", "like", "save", "comment", "comment_short", "replied", "share", "follow"}

const (
	heatDislike = "dislike"
	heatReport  = "report"
)

// heatActs are the kinds that say a person did more than look: the people a
// tier asks for (RC23).
var heatActs = []string{"like", "save", "comment", "comment_short", "share", "follow"}

// heatForms are the kinds of post that are held against each other (§7.1):
// a customer's words and pictures, a customer's video, a store's post.
var heatForms = []string{"note", "video", "store"}

// heatFormSQL is a post's (p) form.
const heatFormSQL = `CASE WHEN p.author = 'brand' THEN 'store' WHEN p.media @> '[{"t": "video"}]' THEN 'video' ELSE 'note' END`

// HeatTier is one line of the platform's table (§7.4): how far a post of
// this tier is read (Scope: km, Km further than a city's circle; country,
// 全国; world, 各地: abroad too), the heat it starts at (Auto: worked out
// every night, that of the post at the top Pct in a hundred of its
// country's posts of 30 days, never below Floor; else Heat), how many
// people must have done more than look (People), and whether it goes out by
// itself or once the platform let it (Gate).
type HeatTier struct {
	Scope  string `json:"scope"` // km, country, world
	Km     int    `json:"km,omitempty"`
	Auto   bool   `json:"auto,omitempty"`
	Pct    int    `json:"pct,omitempty"`
	Floor  int    `json:"floor,omitempty"`
	Heat   int    `json:"heat,omitempty"`
	People int    `json:"people"`
	Gate   string `json:"gate"` // auto, review
}

// HeatCountry is what a country sets apart from the rest: its own table of
// tiers (none: the platform's), and whether it stays out of what crosses
// borders (RC15: a post of the furthest tier is read abroad unless its
// country keeps its posts in, OutOff, or the other takes none, InOff).
type HeatCountry struct {
	Tiers  []HeatTier `json:"tiers,omitempty"`
	OutOff bool       `json:"out_off,omitempty"`
	InOff  bool       `json:"in_off,omitempty"`
}

// HeatRules are the platform's numbers of the heat (§12.2).
//
// There is no switch over them (brian, 2026-12-26: "不需要设置开关，外地热门
// 也需要推送给用户"): the heat is always worked out and a hot post is always
// read further away. What keeps one post at home is finer: its writer's own
// switch, what it is about (a post asking for a recommendation never leaves
// its city), a city that takes none from afar, the platform's hand.
type HeatRules struct {
	// Points: what one person is worth for each kind, what a person who
	// said 不感兴趣 takes off and what each point of the reports not yet
	// decided does (both below 0)
	Points map[string]float64 `json:"points"`
	// HalfHours: what a person did counts half after this long, a quarter
	// after twice that, and not at all once WindowDays are over
	HalfHours  int `json:"half_hours"`
	WindowDays int `json:"window_days"`
	// NewFactor: how much of a person a new customer counts as; FanFactor:
	// one who follows the writer or is in a group with them; FarFactor: a
	// reader from outside the writer's city
	NewFactor float64 `json:"new_factor"`
	FanFactor float64 `json:"fan_factor"`
	FarFactor float64 `json:"far_factor"`
	// the quality factor: between QMin and QMax, 1 while fewer than QViews
	// people met the post, worked out with QPad average people put in
	QMin   float64 `json:"q_min"`
	QMax   float64 `json:"q_max"`
	QPad   int     `json:"q_pad"`
	QViews int     `json:"q_views"`
	// BaseDefault: the points a person who meets a post brings on average,
	// while there are too few posts to say
	BaseDefault float64 `json:"base_default"`
	// NegCap: 不感兴趣 takes at most this many in a hundred of a post's points
	NegCap int        `json:"neg_cap"`
	Tiers  []HeatTier `json:"tiers"`
	// NearKm: a reader this far past the post's city at most is 周边
	NearKm int `json:"near_km"`
	// StepViews, StepMin: once this many readers of a tier's scope met a
	// post that got there, what they did with it is held against the
	// average; below StepMin of it the post goes back one tier (RC24)
	StepViews int     `json:"step_views"`
	StepMin   float64 `json:"step_min"`
	// StopDays: out for this long, a post rises no further (RC25)
	StopDays int `json:"stop_days"`
	// RankMin: a country with fewer posts than this in 30 days says nothing
	// of where its tiers start or what its average is: all the platform's
	// posts do, and when those are too few the tiers' floors and BaseDefault (RC21)
	RankMin int `json:"rank_min"`
	// FarMax: of any six posts in a row of a city's list, at most this many
	// are from past its circle
	FarMax int `json:"far_max"`
	// HotTab: the plaza has the tab "热门"; ShowHeat: a hot post's card says its number
	HotTab   bool `json:"hot_tab"`
	ShowHeat bool `json:"show_heat"`
	// HoldReports: a post with reports not decided goes no further
	HoldReports bool `json:"hold_reports"`
	// NewShare: when more than this many in a hundred of the people behind a
	// post are new customers, the platform looks before it goes further; 0: never
	NewShare int `json:"new_share"`
	// EditBack: changed while hot, a post goes back to its city, and what
	// the platform let through is asked again
	EditBack bool `json:"edit_back"`
	// GamedDays: once the platform found a post's heat made up, what its
	// writer posts stays in their city for this long
	GamedDays int `json:"gamed_days"`
	// Countries: what a country sets apart, by its code
	Countries map[string]HeatCountry `json:"countries"`
	// SurgePeople, SurgeCold: a post this many people liked or commented
	// within an hour, more than SurgeCold in a hundred of whom never
	// finished an order, looks made up: the platform looks before it goes
	// further; 0 people: never
	SurgePeople int `json:"surge_people"`
	SurgeCold   int `json:"surge_cold"`
	// MutualPeople, MutualShare: so does a post behind which this many
	// people stand whose own posts its writer liked or commented back, when
	// they are more than MutualShare in a hundred of those who liked or
	// commented; 0 people: never
	MutualPeople int `json:"mutual_people"`
	MutualShare  int `json:"mutual_share"`
}

// in is the rules as they are for a country's posts: with its own table
// of tiers where it has one.
func (r HeatRules) in(country string) HeatRules {
	if c, ok := r.Countries[country]; ok && len(c.Tiers) > 0 {
		r.Tiers = c.Tiers
	}
	return r
}

// crosses says whether a post of one country that is read abroad is read
// in the cities of another (RC15): unless the one keeps its posts in or the
// other takes none.
func (r HeatRules) crosses(from, to string) bool {
	return from == to || (from != "" && to != "" && !r.Countries[from].OutOff && !r.Countries[to].InOff)
}

// outOff lists the countries whose posts stay in; inOff says a country takes none.
func (r HeatRules) outOff() []string {
	out := []string{}
	for cc, c := range r.Countries {
		if c.OutOff {
			out = append(out, cc)
		}
	}
	slices.Sort(out)
	return out
}

func defaultHeatRules() HeatRules {
	return HeatRules{
		Points: map[string]float64{"open": 0.2, "read": 0.5, "like": 1, "save": 2, "comment": 3, "comment_short": 1, "replied": 1,
			"share": 2, "follow": 4, heatDislike: -2, heatReport: -10},
		HalfHours: 48, WindowDays: 14, NewFactor: 0.5, FanFactor: 0.7, FarFactor: 1.2,
		QMin: 0.5, QMax: 2, QPad: 50, QViews: 30, BaseDefault: 0.2, NegCap: 30,
		Tiers: []HeatTier{
			{Scope: "km", Km: 300, Auto: true, Pct: 15, Floor: 30, People: 10, Gate: "auto"},
			{Scope: "country", Auto: true, Pct: 5, Floor: 80, People: 30, Gate: "auto"},
			{Scope: "world", Auto: true, Pct: 1, Floor: 200, People: 100, Gate: "review"},
		},
		NearKm: 300, StepViews: 50, StepMin: 0.5, StopDays: 90, RankMin: 200,
		FarMax: 2, HotTab: true, ShowHeat: true,
		HoldReports: true, NewShare: 60, EditBack: true, GamedDays: 30,
		Countries:   map[string]HeatCountry{},
		SurgePeople: 20, SurgeCold: 70, MutualPeople: 5, MutualShare: 50,
	}
}

func badNum(v float64, lo, hi float64) bool { return math.IsNaN(v) || v < lo || v > hi }

// check says whether the numbers can be saved.
func (r HeatRules) check() error {
	if len(r.Points) != len(heatKinds)+2 {
		return ErrValidation("the points of the heat are those of its kinds, of 不感兴趣 and of reports")
	}
	for _, k := range heatKinds {
		if v, ok := r.Points[k]; !ok || badNum(v, 0, 20) {
			return ErrValidation("a person is worth 0 to 20 points")
		}
	}
	if v, ok := r.Points[heatDislike]; !ok || badNum(v, -20, 0) {
		return ErrValidation("不感兴趣 takes 0 to 20 points off")
	}
	if v, ok := r.Points[heatReport]; !ok || badNum(v, -50, 0) {
		return ErrValidation("a report takes 0 to 50 points off")
	}
	if r.HalfHours < 1 || r.HalfHours > 720 {
		return ErrValidation("what people did counts half after 1 to 720 hours")
	}
	if r.WindowDays < 1 || r.WindowDays > 30 {
		return ErrValidation("the heat counts the last 1 to 30 days")
	}
	if badNum(r.NewFactor, 0, 1) || badNum(r.FanFactor, 0, 1) {
		return ErrValidation("a new customer and a follower count as 0 to 1 person")
	}
	if badNum(r.FarFactor, 1, 3) {
		return ErrValidation("a reader from another city counts as 1 to 3 people")
	}
	if badNum(r.QMin, 0.1, 1) || badNum(r.QMax, 1, 5) {
		return ErrValidation("the quality factor goes from 0.1–1 up to 1–5")
	}
	if r.QPad < 0 || r.QPad > 1000 || r.QViews < 0 || r.QViews > 10000 {
		return ErrValidation("the quality factor puts 0 to 1000 average people in, and starts at 0 to 10000 readers")
	}
	if badNum(r.BaseDefault, 0.01, 10) {
		return ErrValidation("a reader brings 0.01 to 10 points on average")
	}
	if r.NegCap < 0 || r.NegCap > 100 {
		return ErrValidation("不感兴趣 takes 0 to 100 in a hundred of the points at most")
	}
	if r.NearKm < 1 || r.NearKm > 5000 {
		return ErrValidation("周边 is 1 to 5000 km")
	}
	if r.StepViews < 0 || r.StepViews > 100000 || badNum(r.StepMin, 0, 1) {
		return ErrValidation("a step further is asked of 0 to 100000 readers, who keep it from 0 to 1 of the average")
	}
	if r.StopDays < 1 || r.StopDays > 3650 {
		return ErrValidation("a post rises no further after 1 to 3650 days")
	}
	if r.RankMin < 1 || r.RankMin > 10000000 {
		return ErrValidation("a country's posts say where its tiers start from 1 to 10000000 of them")
	}
	if err := checkHeatTiers(r.Tiers); err != nil {
		return err
	}
	if r.FarMax < 0 || r.FarMax > 3 {
		return ErrValidation("of six posts in a row 0 to 3 are from further away")
	}
	if r.NewShare < 0 || r.NewShare > 100 {
		return ErrValidation("the part of new customers is 0 to 100 in a hundred")
	}
	if r.GamedDays < 1 || r.GamedDays > 365 {
		return ErrValidation("a writer whose heat was made up stays in their city 1 to 365 days")
	}
	if len(r.Countries) > 100 {
		return ErrValidation("too many countries")
	}
	for cc, c := range r.Countries {
		if !countryCodeRe.MatchString(cc) {
			return ErrValidation("unknown country")
		}
		if err := checkHeatTiers(c.Tiers); err != nil {
			return err
		}
	}
	if r.SurgePeople < 0 || r.SurgePeople > 100000 || r.MutualPeople < 0 || r.MutualPeople > 100000 {
		return ErrValidation("the people a post is looked at from are 0 to 100000")
	}
	if r.SurgeCold < 0 || r.SurgeCold > 100 || r.MutualShare < 0 || r.MutualShare > 100 {
		return ErrValidation("a part is 0 to 100 in a hundred")
	}
	return nil
}

// checkHeatTiers says whether a table of tiers can be saved (RC22).
func checkHeatTiers(tiers []HeatTier) error {
	if len(tiers) > heatTiersMax {
		return ErrValidation(fmt.Sprintf("at most %d tiers", heatTiersMax))
	}
	for i, t := range tiers {
		switch {
		case t.Auto && (t.Pct < 1 || t.Pct > 99 || t.Floor < 1 || t.Floor > 1000000 || t.Heat != 0):
			return ErrValidation("a tier worked out every night starts at the top 1 to 99 in a hundred, never below a heat of 1 to 1000000")
		case !t.Auto && (t.Heat < 1 || t.Heat > 1000000 || t.Pct != 0 || t.Floor != 0):
			return ErrValidation("a tier starts at a heat of 1 to 1000000")
		}
		if t.People < 0 || t.People > 100000 {
			return ErrValidation("a tier asks for 0 to 100000 people")
		}
		if t.Gate != "auto" && t.Gate != "review" {
			return ErrValidation("a tier goes out by itself or after the platform looked")
		}
		switch t.Scope {
		case "km":
			if t.Km < 1 || t.Km > 5000 {
				return ErrValidation("a tier reaches 1 to 5000 km, the whole country, or everywhere")
			}
		case "country", "world":
			if t.Km != 0 {
				return ErrValidation("a tier reaches 1 to 5000 km, the whole country, or everywhere")
			}
		default:
			return ErrValidation("a tier reaches 1 to 5000 km, the whole country, or everywhere")
		}
		if i == 0 {
			continue
		}
		last := tiers[i-1]
		// each tier asks for more and reaches further than the one before
		further := scopeRank(t.Scope) > scopeRank(last.Scope) || (t.Scope == "km" && last.Scope == "km" && t.Km > last.Km)
		more := t.People >= last.People
		switch {
		case t.Auto && last.Auto:
			more = more && t.Pct < last.Pct && t.Floor >= last.Floor
		case !t.Auto && !last.Auto:
			more = more && t.Heat > last.Heat
		case t.Auto:
			more = more && t.Floor >= last.Heat
		default:
			more = more && t.Heat >= last.Floor
		}
		if !further || !more {
			return ErrValidation("each tier needs a higher heat and reaches further than the one before")
		}
	}
	return nil
}

// scopeRank orders how far a post is read: a city's surroundings, its
// country, everywhere.
func scopeRank(scope string) int {
	switch scope {
	case "km", "near":
		return 1
	case "country":
		return 2
	case "world":
		return 3
	}
	return 0
}

// cutsOf is the heat each tier starts at, given a country's tops of the
// night (none: the floors): tops[k-1] is the heat of the post at the top k
// in a hundred. No tier starts below the one before.
func (r HeatRules) cutsOf(tops []int) []int {
	out := make([]int, len(r.Tiers))
	for i, t := range r.Tiers {
		v := t.Heat
		if t.Auto {
			if v = t.Floor; len(tops) >= t.Pct && t.Pct >= 1 {
				v = max(v, tops[t.Pct-1])
			}
		}
		if i > 0 {
			v = max(v, out[i-1])
		}
		out[i] = v
	}
	return out
}

// tierOf is the tier a heat reaches with so many people behind it, counted
// from 1; 0 for none. cuts: where the tiers start (cutsOf). A tier not
// reached stops the ones after it (§7.2: hot enough for the second tier
// with too few people, a post stays in the first).
func (r HeatRules) tierOf(heat, people int, cuts []int) int {
	n := 0
	for i, t := range r.Tiers {
		if i >= len(cuts) || heat < cuts[i] || people < t.People {
			break
		}
		n = i + 1
	}
	return n
}

// HeatCount is the people of one kind behind a post's heat: People counted
// whole, New those who are new customers.
type HeatCount struct {
	People int `json:"people"`
	New    int `json:"new"`
}

// heatCounts is what a post's heat is made of at one time. What is counted
// by how far the reader is has four places: 0 in the post's city (or not
// known), 1 near it (周边), 2 elsewhere in its country, 3 abroad.
type heatCounts struct {
	kinds map[string]HeatCount
	// w: the people of each kind as the heat counts them, by the three
	// factors (§7.1), by how far they are
	w map[string]*[4]float64
	// views: the signed-in people who met the post (有效曝光), by how far
	views [4]int
	// reports: the points of the reports not yet decided
	reports float64
	// people: those who did more than look (RC23); fresh: the new customers among them
	people, fresh int
}

// counted is the people of a kind as the heat counts them, from so far on.
func (c *heatCounts) counted(kind string, from int) float64 {
	v := 0.0
	if c == nil || c.w[kind] == nil {
		return v
	}
	for i := max(from, 0); i < 4; i++ {
		v += c.w[kind][i]
	}
	return v
}

// met is the people who met the post, from so far on.
func (c *heatCounts) met(from int) int {
	n := 0
	if c != nil {
		for i := max(from, 0); i < 4; i++ {
			n += c.views[i]
		}
	}
	return n
}

// points are the points of a post from the readers at least so far away (0:
// all of them): the people of each kind by its points, less what 不感兴趣
// takes, which is no more than the rules' part of the rest (§7.1). The
// reports are not in it.
func (r HeatRules) points(c *heatCounts, from int) float64 {
	pos := 0.0
	for _, k := range heatKinds {
		pos += c.counted(k, from) * r.Points[k]
	}
	neg := -c.counted(heatDislike, from) * r.Points[heatDislike]
	return pos - math.Max(0, math.Min(neg, pos*float64(r.NegCap)/100))
}

// quality holds the points a post got from the people who met it against
// the average of its kind (base: the points one person brings), with QPad
// average people put in so that few readers say little, between QMin and
// QMax; 1 while fewer than QViews people met it (§7.1).
func (r HeatRules) quality(points float64, views int, base float64) float64 {
	if views < r.QViews || base <= 0 {
		return 1
	}
	q := (math.Max(0, points) + base*float64(r.QPad)) / float64(views+r.QPad) / base
	return math.Min(r.QMax, math.Max(r.QMin, q))
}

// heatScore is a post's heat taken to its parts: Base10 the points times
// ten, Q100 the quality factor times a hundred, Heat their product rounded.
type heatScore struct {
	Heat, Base10, Q100 int
}

// score is the heat of those counts (§7.1) for a post whose kind brings
// base points a reader on average: the points less the reports', never
// below 0, times the quality.
func (r HeatRules) score(c *heatCounts, base float64) heatScore {
	if c == nil {
		return heatScore{Q100: 100}
	}
	b10 := int(math.Round(math.Max(0, r.points(c, 0)+c.reports*r.Points[heatReport]) * 10))
	q100 := int(math.Round(r.quality(float64(b10)/10, c.met(0), base) * 100))
	return heatScore{Heat: (b10*q100 + 500) / 1000, Base10: b10, Q100: q100}
}

// stepQ is what the readers at least so far away made of a post, against
// the average: their points over their number, over base. Nobody is put in
// here: with the quality's average people a post fifty met and none touched
// would stand at exactly a half and never go back (RC24). ok: enough of
// them met it to say.
func (r HeatRules) stepQ(c *heatCounts, from int, base float64) (q float64, ok bool) {
	views := c.met(from)
	if c == nil || views == 0 || views < r.StepViews || base <= 0 {
		return 0, false
	}
	return math.Max(0, r.points(c, from)) / float64(views) / base, true
}

func readHeatRules(ctx context.Context, q Querier) (HeatRules, error) {
	r := defaultHeatRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT heat_rules FROM community_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	// saved numbers over the defaults: a kind added later keeps its points.
	// The tiers are read on their own: decoded into the defaults' slice, a
	// saved tier that leaves out auto, pct or floor would keep the default
	// tier's in the same place
	var saved struct {
		Tiers []HeatTier `json:"tiers"`
	}
	_ = json.Unmarshal(raw, &r)
	if json.Unmarshal(raw, &saved) == nil && saved.Tiers != nil {
		r.Tiers = saved.Tiers
	}
	if r.Countries == nil {
		r.Countries = map[string]HeatCountry{}
	}
	return r, nil
}

// HeatDiff is one number of the rules changed: what it was and what it is.
type HeatDiff struct {
	K    string `json:"k"`
	From any    `json:"from"`
	To   any    `json:"to"`
}

func heatDiff(old, r HeatRules) []HeatDiff {
	out := []HeatDiff{}
	add := func(k string, from, to any) {
		a, _ := json.Marshal(from)
		b, _ := json.Marshal(to)
		if string(a) != string(b) {
			out = append(out, HeatDiff{k, from, to})
		}
	}
	for _, k := range append(slices.Clone(heatKinds), heatDislike, heatReport) {
		add("points."+k, old.Points[k], r.Points[k])
	}
	add("half_hours", old.HalfHours, r.HalfHours)
	add("window_days", old.WindowDays, r.WindowDays)
	add("new_factor", old.NewFactor, r.NewFactor)
	add("fan_factor", old.FanFactor, r.FanFactor)
	add("far_factor", old.FarFactor, r.FarFactor)
	add("q_min", old.QMin, r.QMin)
	add("q_max", old.QMax, r.QMax)
	add("q_pad", old.QPad, r.QPad)
	add("q_views", old.QViews, r.QViews)
	add("base_default", old.BaseDefault, r.BaseDefault)
	add("neg_cap", old.NegCap, r.NegCap)
	add("tiers", old.Tiers, r.Tiers)
	add("near_km", old.NearKm, r.NearKm)
	add("step_views", old.StepViews, r.StepViews)
	add("step_min", old.StepMin, r.StepMin)
	add("stop_days", old.StopDays, r.StopDays)
	add("rank_min", old.RankMin, r.RankMin)
	add("far_max", old.FarMax, r.FarMax)
	add("hot_tab", old.HotTab, r.HotTab)
	add("show_heat", old.ShowHeat, r.ShowHeat)
	add("hold_reports", old.HoldReports, r.HoldReports)
	add("new_share", old.NewShare, r.NewShare)
	add("edit_back", old.EditBack, r.EditBack)
	add("gamed_days", old.GamedDays, r.GamedDays)
	ccs := map[string]bool{}
	for cc := range old.Countries {
		ccs[cc] = true
	}
	for cc := range r.Countries {
		ccs[cc] = true
	}
	for _, cc := range slices.Sorted(maps.Keys(ccs)) {
		add("countries."+cc, old.Countries[cc], r.Countries[cc])
	}
	add("surge_people", old.SurgePeople, r.SurgePeople)
	add("surge_cold", old.SurgeCold, r.SurgeCold)
	add("mutual_people", old.MutualPeople, r.MutualPeople)
	add("mutual_share", old.MutualShare, r.MutualShare)
	return out
}

// HeatChange is one saving of the rules.
type HeatChange struct {
	At      time.Time  `json:"at"`
	By      string     `json:"by"`
	Changes []HeatDiff `json:"changes"`
}

// HeatToday is what the night worked out for a country (RC21, §7.1): where
// each tier of its table starts today, the points a reader of each kind of
// post brings on average, and from how many posts (Src: own, the country's;
// all, the platform's; none, too few anywhere: the rules' own numbers).
type HeatToday struct {
	Country string             `json:"country"`
	Cuts    []int              `json:"cuts"`
	Bases   map[string]float64 `json:"bases"`
	Posts   int                `json:"posts"`
	Src     string             `json:"src"`
}

// HeatRulesPage is what the rules' page shows (§12.2).
type HeatRulesPage struct {
	Rules    HeatRules    `json:"rules"`
	Defaults HeatRules    `json:"defaults"`
	Log      []HeatChange `json:"log"`
	// Hot: posts past the first tier now; RanAt: when the heat was last worked out
	Hot   int        `json:"hot"`
	RanAt *time.Time `json:"ran_at,omitempty"`
	// Countries: those with a city in the plaza, for what each sets apart
	Countries []string `json:"countries"`
	// Today: where the tiers start and the averages, country by country
	// ('' first: the platform's); NightAt: the day they are of
	Today   []HeatToday `json:"today"`
	NightAt *time.Time  `json:"night_at,omitempty"`
}

// heatInSQL is a post (p) that is out in the plaza for everyone.
const heatInSQL = `p.status = 'published' AND p.plaza = 'in' AND p.audience = 'public' AND p.publish_at <= now()`

// heatLiveSQL is a post (p) that has a heat: out in the plaza for everyone,
// for heatLiveDays whatever its heat and after that while it still has one.
const heatLiveSQL = heatInSQL + ` AND (p.publish_at > now() - interval '30 days' OR p.heat > 0)`

// HeatRulesOf answers the rules, the last changes and how things stand.
func (a *App) HeatRulesOf(ctx context.Context) (*HeatRulesPage, error) {
	r, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &HeatRulesPage{Rules: r, Defaults: defaultHeatRules(), Log: []HeatChange{}, Countries: []string{}, Today: []HeatToday{}}
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM posts p WHERE p.heat_tier > 0 AND `+heatLiveSQL+`),
		(SELECT last_ok_at FROM worker_tasks WHERE task = 'post_heat'),
		(SELECT coalesce(array_agg(DISTINCT z.country_code ORDER BY z.country_code), '{}') FROM plazas z)`).
		Scan(&out.Hot, &out.RanAt, &out.Countries); err != nil {
		return nil, err
	}
	// a country that sets something apart and has no city left is still listed
	for cc := range r.Countries {
		if !slices.Contains(out.Countries, cc) {
			out.Countries = append(out.Countries, cc)
		}
	}
	slices.Sort(out.Countries)
	env, err := readHeatEnv(ctx, a.DB, r)
	if err != nil {
		return nil, err
	}
	out.NightAt = env.day
	for _, cc := range append([]string{""}, out.Countries...) {
		t := HeatToday{Country: cc, Cuts: env.cuts(cc), Bases: map[string]float64{}, Posts: env.posts[cc], Src: env.src[cc]}
		if t.Src == "" {
			// a country the night had no post of goes by the platform's
			t.Src, t.Posts = "all", env.posts[""]
			if env.src[""] == "none" || env.src[""] == "" {
				t.Src = "none"
			}
		}
		for _, f := range heatForms {
			t.Bases[f] = env.base(cc, f)
		}
		out.Today = append(out.Today, t)
	}
	err = rowsEach(ctx, a.DB, `SELECT l.created_at, u.username, l.detail->'changes' FROM admin_audit_logs l JOIN users u ON u.id = l.admin_id
		WHERE l.action = 'community.heat_rules' ORDER BY l.id DESC LIMIT 10`, nil, func(rows pgx.Rows) error {
		var c HeatChange
		var raw []byte
		if err := rows.Scan(&c.At, &c.By, &raw); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &c.Changes)
		if len(c.Changes) > 0 {
			out.Log = append(out.Log, c)
		}
		return nil
	})
	return out, err
}

// SaveHeatRules changes the heat's numbers; the next run of the worker
// (five minutes at most) works every post out again by them.
func (a *App) SaveHeatRules(ctx context.Context, actor AdminActor, r HeatRules) (HeatRules, error) {
	defer a.PlazaChanged()
	if err := r.check(); err != nil {
		return r, err
	}
	if r.Tiers == nil {
		r.Tiers = []HeatTier{}
	}
	// a country that sets nothing apart is not kept
	kept := map[string]HeatCountry{}
	for cc, c := range r.Countries {
		if len(c.Tiers) > 0 || c.OutOff || c.InOff {
			kept[cc] = c
		}
	}
	r.Countries = kept
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockCommunity(ctx, tx); err != nil {
			return err
		}
		old, err := readHeatRules(ctx, tx)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, heat_rules) VALUES (true, $1)
			ON CONFLICT (id) DO UPDATE SET heat_rules=$1`, b); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.heat_rules", "community_settings", 0, map[string]any{"changes": heatDiff(old, r), "rules": r})
	})
	return r, err
}

// ---- the platform's pages ----

// HeatPostRow is a post of "热门动态" (§9.3).
type HeatPostRow struct {
	ID      int64     `json:"id"`
	Body    string    `json:"body"`
	Thumb   string    `json:"thumb,omitempty"`
	Author  string    `json:"author"`
	Store   bool      `json:"store"`
	City    string    `json:"city"`
	Country string    `json:"country"`
	Topic   string    `json:"topic"`
	At      time.Time `json:"at"`
	Heat    int       `json:"heat"`
	Tier    int       `json:"tier"`
	// Today: how much the heat grew since the day began
	Today int `json:"today"`
	// NewPct: the part of the people behind it who are new customers
	NewPct int `json:"new_pct"`
	// what the heat is made of (§7.1): Base the points, Q the quality
	// factor times a hundred, People those who did more than look, Views
	// those who met it; FarViews of them from outside its city, and FarQ
	// what those made of it against the average, times a hundred (RC24)
	Base     float64 `json:"base"`
	Q        int     `json:"q"`
	People   int     `json:"people"`
	Views    int     `json:"views"`
	FarViews int     `json:"far_views"`
	FarQ     int     `json:"far_q"`
	// Form: what kind of post it is held against (note, video, store)
	Form string `json:"form"`
	// Back: the tier the readers there sent it back from (0: none, RC24)
	Back int `json:"back,omitempty"`
	// Reports: the points of the reports not decided
	Reports float64 `json:"reports"`
	// Takes: what it is about may be read further away (not one asking
	// for a recommendation)
	Takes bool `json:"takes"`
	// how far it is read now (§6): ReachKm past a city's circle (ReachAll:
	// in its whole country), the tier that is, and in how many cities from afar
	ReachKm  int  `json:"reach_km"`
	ReachAll bool `json:"reach_all,omitempty"`
	// ReachWorld: abroad too (各地)
	ReachWorld bool `json:"reach_world,omitempty"`
	ReachTier  int  `json:"reach_tier"`
	Cities     int  `json:"cities"`
	// Mode: auto (by its heat), held (不放), manual (平台推荐), local (限本城);
	// Until: what the platform set lasts until then
	Mode  string     `json:"mode"`
	Until *time.Time `json:"until,omitempty"`
	// Wait: why it is not as far as its tier says: review and new wait for
	// the platform, reports for the reports to be decided
	Wait string `json:"wait,omitempty"`
	// Gamed: its heat was found made up
	Gamed bool `json:"gamed,omitempty"`
	// Flag: why it looks made up, as the worker found it: surge (many
	// people within an hour, most of whom never ordered), mutual (people
	// its writer liked back), bait (words that ask for likes); FlagOK: the
	// platform looked at it since
	Flag   string `json:"flag,omitempty"`
	FlagOK bool   `json:"flag_ok,omitempty"`
}

// HeatPostList is a page of them.
type HeatPostList struct {
	Posts []HeatPostRow `json:"posts"`
	// Total: the posts picked; All: every post with a heat (of the country);
	// Tiered: those of them past the first tier
	Total  int `json:"total"`
	All    int `json:"all"`
	Tiered int `json:"tiered"`
	// Waiting: those waiting for the platform; Far: read past their city
	// now; Hand, Local, Held: pushed, kept in their city, held by the platform
	Waiting int `json:"waiting"`
	Far     int `json:"far"`
	Hand    int `json:"hand"`
	Local   int `json:"local"`
	Held    int `json:"held"`
	// Suspect: those that look made up and the platform has not looked at
	Suspect   int        `json:"suspect"`
	Rules     HeatRules  `json:"rules"`
	Countries []string   `json:"countries"`
	RanAt     *time.Time `json:"ran_at,omitempty"`
}

// HeatPostQuery picks the posts: of a country, past a tier, in a state
// (wait: waiting for the platform; suspect: looking made up, not looked at
// yet; far: read past their city by their heat; manual, local, held: by
// the platform's hand; back: sent back a tier by the readers further away).
type HeatPostQuery struct {
	Country string
	Tier    int
	State   string
	Page
}

// heatStates are the states "热门动态" can be asked for, as SQL over a post p.
var heatStates = map[string]string{
	"":        `true`,
	"wait":    `p.reach_wait IN ('review', 'new', 'suspect')`,
	"suspect": `p.heat_flag <> '' AND NOT p.heat_flag_ok AND p.heat_gamed_at IS NULL`,
	"far":     `p.reach_km > 0 AND p.reach_mode <> 'manual'`,
	"manual":  `p.reach_mode = 'manual'`,
	"local":   `p.reach_mode = 'local'`,
	"held":    `p.reach_mode = 'held'`,
	"back":    `p.reach_back > 0`,
}

const heatPostCols = `p.id, left(p.body, 120), coalesce(CASE WHEN p.media->0->>'t' = 'image' THEN p.media->0->>'url' ELSE p.media->0->>'poster' END, ''), p.author,
	coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), coalesce(z.name, ''), coalesce(z.country_code, ''),
	CASE WHEN p.author = 'brand' THEN 'store' ELSE p.topic END, p.publish_at, p.heat, p.heat_tier,
	p.reach_km, p.reach_mode, p.reach_until, p.reach_wait, p.heat_gamed_at IS NOT NULL, coalesce(p.plaza_id, 0), p.lat, p.lng,
	p.heat_flag, p.heat_flag_ok, p.heat_q, p.heat_people, p.reach_back, p.travel <> 'local_only', ` + heatFormSQL

type heatPostRow struct {
	HeatPostRow
	brandID, customerID, plazaID int64
	at                           *LatLng
}

func scanHeatPost(r pgx.CollectableRow) (*heatPostRow, error) {
	p := &heatPostRow{}
	var author string
	var lat, lng *float64
	err := r.Scan(&p.ID, &p.Body, &p.Thumb, &author, &p.brandID, &p.customerID, &p.City, &p.Country, &p.Topic, &p.At, &p.Heat, &p.Tier,
		&p.ReachKm, &p.Mode, &p.Until, &p.Wait, &p.Gamed, &p.plazaID, &lat, &lng, &p.Flag, &p.FlagOK,
		&p.Q, &p.People, &p.Back, &p.Takes, &p.Form)
	p.Store = author == "brand"
	if lat != nil && lng != nil {
		p.at = &LatLng{*lat, *lng}
	}
	return p, err
}

// dressHeatPosts fills in who wrote the posts, what today brought and what
// their heat is made of now.
func (a *App) dressHeatPosts(ctx context.Context, rules HeatRules, ps []*heatPostRow) (map[int64]*heatCounts, error) {
	var ids, brands, customers []int64
	for _, p := range ps {
		ids = append(ids, p.ID)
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
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var dayStart time.Time
	if err := a.DB.QueryRow(ctx, `SELECT current_date::timestamptz`).Scan(&dayStart); err != nil {
		return nil, err
	}
	counts, err := heatCountsAt(ctx, a.DB, ids, []time.Time{now, dayStart}, rules, cr)
	if err != nil {
		return nil, err
	}
	env, err := readHeatEnv(ctx, a.DB, rules)
	if err != nil {
		return nil, err
	}
	var book *cityBook
	nowOf := map[int64]*heatCounts{}
	for _, p := range ps {
		// how far it is read, by the tier that is, and in how many cities
		p.ReachAll, p.ReachWorld, p.ReachTier = p.ReachKm >= heatAllKm, p.ReachKm >= heatWorldKm, rules.in(p.Country).tierOfKm(p.ReachKm)
		if p.ReachKm > 0 {
			if book == nil {
				if book, err = a.cityBook(ctx, cr, rules); err != nil {
					return nil, err
				}
			}
			p.Cities = len(book.far(p.plazaID, p.at, p.ReachKm))
		}
		if p.brandID != 0 {
			p.Author = bf[p.brandID].Name
		} else {
			p.Author = cf[p.customerID].Name
		}
		c := counts[heatKey{p.ID, 0}]
		if c == nil {
			c = &heatCounts{kinds: map[string]HeatCount{}, w: map[string]*[4]float64{}}
		}
		nowOf[p.ID] = c
		base := env.base(p.Country, p.Form)
		// one whose heat was found made up has none, today neither (review d70f746 B24-16)
		if !p.Gamed {
			sc := rules.score(c, base)
			p.Today = sc.Heat - rules.score(counts[heatKey{p.ID, 1}], base).Heat
			p.Base = float64(sc.Base10) / 10
		}
		p.Reports = c.reports
		p.NewPct = c.newPct()
		p.Views, p.FarViews = c.met(0), c.met(1)
		if p.FarViews > 0 && base > 0 {
			p.FarQ = int(math.Round(math.Max(0, rules.points(c, 1)) / float64(p.FarViews) / base * 100))
		}
	}
	return nowOf, nil
}

// HeatPosts lists the posts with a heat, the hottest first (§9.3).
func (a *App) HeatPosts(ctx context.Context, q HeatPostQuery) (*HeatPostList, error) {
	state, ok := heatStates[q.State]
	if q.Tier < 0 || q.Tier > heatTiersMax || !ok || (q.Country != "" && !countryCodeRe.MatchString(q.Country)) {
		return nil, ErrValidation("unknown filter")
	}
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &HeatPostList{Posts: []HeatPostRow{}, Rules: rules, Countries: []string{}}
	// with a heat, or in the platform's hand whatever its heat
	const where = `(p.heat > 0 OR p.reach_mode <> 'auto' OR p.heat_gamed_at IS NOT NULL) AND ` + heatLiveSQL + ` AND ($1 = '' OR z.country_code = $1)`
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.heat_tier >= $2 AND `+state+`), count(*), count(*) FILTER (WHERE p.heat_tier >= 1),
			count(*) FILTER (WHERE `+heatStates["wait"]+`), count(*) FILTER (WHERE `+heatStates["far"]+`), count(*) FILTER (WHERE `+heatStates["manual"]+`),
			count(*) FILTER (WHERE `+heatStates["local"]+`), count(*) FILTER (WHERE `+heatStates["held"]+`),
			count(*) FILTER (WHERE `+heatStates["suspect"]+`),
			(SELECT last_ok_at FROM worker_tasks WHERE task = 'post_heat')
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id WHERE `+where, q.Country, q.Tier).
		Scan(&out.Total, &out.All, &out.Tiered, &out.Waiting, &out.Far, &out.Hand, &out.Local, &out.Held, &out.Suspect, &out.RanAt); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT z.country_code FROM posts p JOIN plazas z ON z.id = p.plaza_id
		WHERE p.heat > 0 AND `+heatLiveSQL+` ORDER BY 1`, nil, func(rows pgx.Rows) error {
		var cc string
		if err := rows.Scan(&cc); err != nil {
			return err
		}
		out.Countries = append(out.Countries, cc)
		return nil
	}); err != nil {
		return nil, err
	}
	limit, offset := q.limitOffset()
	rows, err := a.DB.Query(ctx, `SELECT `+heatPostCols+` FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id
		WHERE `+where+` AND p.heat_tier >= $2 AND `+state+`
		ORDER BY (`+heatStates["wait"]+`) DESC, (`+heatStates["suspect"]+`) DESC, p.heat DESC, p.id DESC LIMIT $3 OFFSET $4`, q.Country, q.Tier, limit, offset)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanHeatPost)
	if err != nil {
		return nil, err
	}
	if _, err := a.dressHeatPosts(ctx, rules, ps); err != nil {
		return nil, err
	}
	for _, p := range ps {
		out.Posts = append(out.Posts, p.HeatPostRow)
	}
	return out, nil
}
