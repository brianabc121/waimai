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

// The heat of a post in the plaza (docs/PLAZA_HEAT_DESIGN.md §5, §6, §9):
// a number worked out every few minutes from the people who liked the post,
// commented on it, shared it and opened it in the last days, each person
// once for each kind. A heat past a tier the platform set is to show the
// post in cities further away (the second part; until then the heat and its
// tier are only worked out and shown to the platform, the writer and the
// store; the second part is post_reach.go). Every number is the platform's
// to set, and can be tried on the last 30 days before it is saved. No
// money, no balance.

const (
	// heatInterval is how often the heat is worked out (§5.4)
	heatInterval = 5 * time.Minute
	// heatMaxDays: a post has a heat for this long after it went out (§5.3)
	heatMaxDays = 30
	// heatTryDays: "试算" looks at the posts of these last days (§9.2)
	heatTryDays = 30
	// heatTryMax: and at this many of them at most, the newest
	heatTryMax = 3000
	// heatBatch: posts counted in one query
	heatBatch = 200
	// heatTiersMax: tiers the platform may set (§6.1)
	heatTiersMax = 6
	// heatSeenDays: the marks of who opened and shared a post are kept this
	// long: the longest window (30) and the days "试算" looks back (30)
	heatSeenDays = 61
)

// heatKinds are the things people do that make a post's heat, in the order
// they are shown (§5.1); "report" takes from it. A kind added here (the
// meetups' "signup" and "interested", §5.5) needs its people in heatCountSQL.
var heatKinds = []string{"like", "comment", "share", "open"}

const heatReport = "report"

// heatTopics are what a post in the plaza can be about, as the rules name
// them: a customer's topic, or "store" for a store's post.
var heatTopics = []string{"show", "ask", "new", "deal", "store"}

// HeatTier is one line of the platform's table (§6.1): a post whose heat
// reaches Heat is read Km further than a city's circle (All: in every city
// of its country), by itself or once the platform let it (Gate).
type HeatTier struct {
	Heat int    `json:"heat"`
	Km   int    `json:"km"`
	All  bool   `json:"all,omitempty"`
	Gate string `json:"gate"` // auto, review
}

// HeatCountry is what a country sets apart from the rest (§6.5): its own
// table of tiers (none: the platform's), whether its hot posts are read in
// other countries (Out) and whether its cities read those of others (In).
// A post crosses a border only where the one lets it out and the other in.
type HeatCountry struct {
	Tiers []HeatTier `json:"tiers,omitempty"`
	Out   bool       `json:"out,omitempty"`
	In    bool       `json:"in,omitempty"`
}

// HeatRules are the platform's numbers of the heat (§9.1).
type HeatRules struct {
	// Mode: off (nothing is worked out), watch (the heat is worked out and
	// shown, nothing is read further away), on (the second part)
	Mode string `json:"mode"`
	// Points: what one person is worth for each kind, and what each point of
	// the reports not yet decided takes off (a number below 0)
	Points map[string]float64 `json:"points"`
	// WindowDays: only what people did in these last days counts (§5.3)
	WindowDays int `json:"window_days"`
	// NewFactor: how much of a person a new customer counts as (§5.2)
	NewFactor float64    `json:"new_factor"`
	Tiers     []HeatTier `json:"tiers"`
	// Topics: the posts that may be read further away (§6.4)
	Topics []string `json:"topics"`
	// FarMax: of any six posts in a row of a city's list, at most this many
	// are from past its circle (§7.1)
	FarMax int `json:"far_max"`
	// HotTab: the plaza has the tab "热门" (§7.2); ShowHeat: a hot post's
	// card says its number
	HotTab   bool `json:"hot_tab"`
	ShowHeat bool `json:"show_heat"`
	// HoldReports: a post with reports not decided goes no further (§10)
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
	// Countries: what a country sets apart, by its code (§6.5)
	Countries map[string]HeatCountry `json:"countries"`
	// SurgePeople, SurgeCold: a post this many people liked or commented
	// within an hour, more than SurgeCold in a hundred of whom never
	// finished an order, looks made up: the platform looks before it goes
	// further (§10); 0 people: never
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

// crosses says whether a hot post of one country is read in the cities of
// another (§6.5): not unless the one lets its posts out and the other in.
func (r HeatRules) crosses(from, to string) bool {
	return from == to || (from != "" && to != "" && r.Countries[from].Out && r.Countries[to].In)
}

// sources are the countries whose hot posts a country's cities read: its
// own, and those the borders are open with.
func (r HeatRules) sources(to string) []string {
	out := []string{to}
	for cc := range r.Countries {
		if cc != to && r.crosses(cc, to) {
			out = append(out, cc)
		}
	}
	slices.Sort(out[1:])
	return out
}

func defaultHeatRules() HeatRules {
	return HeatRules{
		Mode:       "watch",
		Points:     map[string]float64{"like": 1, "comment": 3, "share": 2, "open": 0.2, heatReport: -10},
		WindowDays: 7, NewFactor: 0.5,
		Tiers:  []HeatTier{{Heat: 100, Km: 100, Gate: "auto"}, {Heat: 300, Km: 300, Gate: "auto"}, {Heat: 1000, Km: 1000, Gate: "review"}},
		Topics: []string{"show", "new", "deal", "store"},
		FarMax: 2, HotTab: true, ShowHeat: true,
		HoldReports: true, NewShare: 60, EditBack: true, GamedDays: 30,
		Countries:   map[string]HeatCountry{},
		SurgePeople: 20, SurgeCold: 70, MutualPeople: 5, MutualShare: 50,
	}
}

// check says whether the numbers can be saved.
func (r HeatRules) check() error {
	if !slices.Contains([]string{"off", "watch", "on"}, r.Mode) {
		return ErrValidation("unknown switch")
	}
	if len(r.Points) != len(heatKinds)+1 {
		return ErrValidation("the points of the heat are those of likes, comments, shares, opens and reports")
	}
	for _, k := range heatKinds {
		v, ok := r.Points[k]
		if !ok || math.IsNaN(v) || v < 0 || v > 20 {
			return ErrValidation("a person is worth 0 to 20 points")
		}
	}
	if v, ok := r.Points[heatReport]; !ok || math.IsNaN(v) || v > 0 || v < -50 {
		return ErrValidation("a report takes 0 to 50 points off")
	}
	if r.WindowDays < 1 || r.WindowDays > 30 {
		return ErrValidation("the heat counts the last 1 to 30 days")
	}
	if math.IsNaN(r.NewFactor) || r.NewFactor < 0 || r.NewFactor > 1 {
		return ErrValidation("a new customer counts as 0 to 1 person")
	}
	if err := checkHeatTiers(r.Tiers); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range r.Topics {
		if !slices.Contains(heatTopics, t) || seen[t] {
			return ErrValidation("unknown topic")
		}
		seen[t] = true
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

// checkHeatTiers says whether a table of tiers can be saved (§6.1).
func checkHeatTiers(tiers []HeatTier) error {
	if len(tiers) > heatTiersMax {
		return ErrValidation(fmt.Sprintf("at most %d tiers", heatTiersMax))
	}
	for i, t := range tiers {
		if t.Heat < 1 || t.Heat > 1000000 {
			return ErrValidation("a tier starts at a heat of 1 to 1000000")
		}
		if t.Gate != "auto" && t.Gate != "review" {
			return ErrValidation("a tier goes out by itself or after the platform looked")
		}
		if t.All != (t.Km == 0) || t.Km < 0 || t.Km > 5000 {
			return ErrValidation("a tier reaches 1 to 5000 km, or the whole country")
		}
		if i == 0 {
			continue
		}
		last := tiers[i-1]
		// each tier asks for more and reaches further than the one before
		if t.Heat <= last.Heat || last.All || (!t.All && t.Km <= last.Km) {
			return ErrValidation("each tier needs a higher heat and reaches further than the one before")
		}
	}
	return nil
}

// tierOf is the tier a heat reaches, counted from 1; 0 for none.
func (r HeatRules) tierOf(heat int) int {
	n := 0
	for i, t := range r.Tiers {
		if heat >= t.Heat {
			n = i + 1
		}
	}
	return n
}

// HeatCount is the people of one kind behind a post's heat: People counted
// whole, New by the rules' part of a person.
type HeatCount struct {
	People int `json:"people"`
	New    int `json:"new"`
}

// heatCounts is what a post's heat is made of at one time.
type heatCounts struct {
	kinds map[string]HeatCount
	// reports: the points of the reports not yet decided
	reports float64
}

// counted is the people of a kind as the heat counts them: a new customer for a part.
func (r HeatRules) counted(c HeatCount) float64 {
	return float64(c.People) + float64(c.New)*r.NewFactor
}

// score is the heat of those counts (§5.1): the people of each kind by its
// points, less the reports', never below 0.
func (r HeatRules) score(c *heatCounts) int {
	if c == nil {
		return 0
	}
	v := c.reports * r.Points[heatReport]
	for _, k := range heatKinds {
		v += r.counted(c.kinds[k]) * r.Points[k]
	}
	return int(math.Max(0, math.Round(v)))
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
	// saved numbers over the defaults: a kind added later keeps its points
	_ = json.Unmarshal(raw, &r)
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
	add("mode", old.Mode, r.Mode)
	for _, k := range append(slices.Clone(heatKinds), heatReport) {
		add("points."+k, old.Points[k], r.Points[k])
	}
	add("window_days", old.WindowDays, r.WindowDays)
	add("new_factor", old.NewFactor, r.NewFactor)
	add("tiers", old.Tiers, r.Tiers)
	add("topics", old.Topics, r.Topics)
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

// HeatRulesPage is what the rules' page shows (§9.1).
type HeatRulesPage struct {
	Rules    HeatRules    `json:"rules"`
	Defaults HeatRules    `json:"defaults"`
	Log      []HeatChange `json:"log"`
	// Hot: posts past the first tier now; RanAt: when the heat was last worked out
	Hot   int        `json:"hot"`
	RanAt *time.Time `json:"ran_at,omitempty"`
	// Countries: those with a city in the plaza, for what each sets apart (§6.5)
	Countries []string `json:"countries"`
}

// heatLiveSQL is a post (p) that has a heat: out in the plaza, for everyone,
// for heatMaxDays at most.
const heatLiveSQL = `p.status = 'published' AND p.plaza = 'in' AND p.audience = 'public' AND p.publish_at <= now()
	AND p.publish_at > now() - interval '30 days'`

// HeatRulesOf answers the rules, the last changes and how things stand.
func (a *App) HeatRulesOf(ctx context.Context) (*HeatRulesPage, error) {
	r, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &HeatRulesPage{Rules: r, Defaults: defaultHeatRules(), Log: []HeatChange{}, Countries: []string{}}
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
	if err := r.check(); err != nil {
		return r, err
	}
	if r.Tiers == nil {
		r.Tiers = []HeatTier{}
	}
	if r.Topics == nil {
		r.Topics = []string{}
	}
	// a country that sets nothing apart is not kept
	kept := map[string]HeatCountry{}
	for cc, c := range r.Countries {
		if len(c.Tiers) > 0 || c.Out || c.In {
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

// ---- counting ----

// heatCountSQL counts, for each post of $1 at each time of $2, the people
// behind its heat by kind: those who liked it, commented, shared it or
// opened it in the $3 days before that time, each once for a kind. Left out:
// the writer, people whose account is closed or switched off in the
// community, those who may not write and those the platform decided against
// in the last $5 days. Counted apart, as new: who signed up less than $4
// days before and had no finished order by then (§5.2). The last column is
// the points of the reports not decided, on a line of the kind "report".
const heatCountSQL = `WITH t AS (
		SELECT p.id, coalesce(p.customer_id, 0) AS writer, a.at, a.n
		FROM posts p CROSS JOIN unnest($2::timestamptz[]) WITH ORDINALITY AS a(at, n)
		WHERE p.id = ANY($1::bigint[]) AND p.publish_at <= a.at
	), ev AS (
		SELECT t.id, t.n, t.at, t.writer, 'like'::text AS kind, l.customer_id AS who
		FROM t JOIN post_likes l ON l.post_id = t.id AND l.created_at <= t.at AND l.created_at > t.at - make_interval(days => $3)
		UNION
		SELECT t.id, t.n, t.at, t.writer, 'comment', c.customer_id
		FROM t JOIN post_comments c ON c.post_id = t.id AND c.author = 'customer' AND c.status = 'published' AND c.store_folded_at IS NULL
			AND c.created_at <= t.at AND c.created_at > t.at - make_interval(days => $3)
		UNION
		SELECT t.id, t.n, t.at, t.writer, s.kind, substr(s.who, 3)::bigint
		FROM t JOIN post_seen s ON s.post_id = t.id AND s.kind IN ('open', 'share') AND s.who ~ '^c:[0-9]+$'
			AND s.day <= t.at::date AND s.day > t.at::date - $3::int
	), f AS (
		SELECT ev.id, ev.n, ev.kind, CASE
			WHEN ev.who = ev.writer OR c.id IS NULL OR c.closed_at IS NOT NULL OR c.ops_at IS NOT NULL THEN 0
			WHEN cp.off_at IS NOT NULL OR cp.muted_until > ev.at OR cp.struck_at > ev.at - make_interval(days => $5) THEN 0
			WHEN c.created_at > ev.at - make_interval(days => $4) AND NOT EXISTS (SELECT 1 FROM orders o
				WHERE o.customer_id = c.id AND o.completed_at <= ev.at) THEN 2
			ELSE 1 END AS cls
		FROM ev LEFT JOIN customers c ON c.id = ev.who LEFT JOIN community_profiles cp ON cp.customer_id = ev.who
	)
	SELECT f.id, f.n::int, f.kind, count(*) FILTER (WHERE f.cls = 1)::int, count(*) FILTER (WHERE f.cls = 2)::int, 0::float8
	FROM f GROUP BY 1, 2, 3
	UNION ALL
	SELECT t.id, t.n::int, 'report', 0, 0, sum(r.weight)::float8
	FROM t JOIN content_reports r ON r.target_kind = 'post' AND r.target_id = t.id AND r.outcome = '' AND r.created_at <= t.at
	GROUP BY 1, 2`

// heatKey is a post at one of the times asked for (its place in the list).
type heatKey struct {
	id int64
	at int
}

// heatCountsAt counts what the posts' heat is made of at each of the times:
// the one way the heat is counted, by the worker now and by "试算" day by
// day (§9.2). A post not out yet at a time has no counts for it.
func heatCountsAt(ctx context.Context, q Querier, ids []int64, ats []time.Time, r HeatRules, cr CommunityRules) (map[heatKey]*heatCounts, error) {
	out := map[heatKey]*heatCounts{}
	for i := 0; i < len(ids); i += heatBatch {
		part := ids[i:min(i+heatBatch, len(ids))]
		err := rowsEach(ctx, q, heatCountSQL, []any{part, ats, r.WindowDays, cr.NewDays, cr.LimitedDays}, func(rows pgx.Rows) error {
			var k heatKey
			var kind string
			var c HeatCount
			var pts float64
			if err := rows.Scan(&k.id, &k.at, &kind, &c.People, &c.New, &pts); err != nil {
				return err
			}
			k.at-- // WITH ORDINALITY counts from 1
			h := out[k]
			if h == nil {
				h = &heatCounts{kinds: map[string]HeatCount{}}
				out[k] = h
			}
			if kind == heatReport {
				h.reports = pts
			} else {
				h.kinds[kind] = c
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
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
	// Reports: the points of the reports not decided
	Reports float64 `json:"reports"`
	// Takes: its topic is one that may be read further away
	Takes bool `json:"takes"`
	// how far it is read now (§6): ReachKm past a city's circle (ReachAll:
	// in its whole country), the tier that is, and in how many cities from afar
	ReachKm   int  `json:"reach_km"`
	ReachAll  bool `json:"reach_all,omitempty"`
	ReachTier int  `json:"reach_tier"`
	Cities    int  `json:"cities"`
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
// the platform's hand).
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
}

const heatPostCols = `p.id, left(p.body, 120), coalesce(CASE WHEN p.media->0->>'t' = 'image' THEN p.media->0->>'url' ELSE p.media->0->>'poster' END, ''), p.author,
	coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), coalesce(z.name, ''), coalesce(z.country_code, ''),
	CASE WHEN p.author = 'brand' THEN 'store' ELSE p.topic END, p.publish_at, p.heat, p.heat_tier,
	p.reach_km, p.reach_mode, p.reach_until, p.reach_wait, p.heat_gamed_at IS NOT NULL, coalesce(p.plaza_id, 0), p.lat, p.lng,
	p.heat_flag, p.heat_flag_ok`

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
		&p.ReachKm, &p.Mode, &p.Until, &p.Wait, &p.Gamed, &p.plazaID, &lat, &lng, &p.Flag, &p.FlagOK)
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
	var book *cityBook
	nowOf := map[int64]*heatCounts{}
	for _, p := range ps {
		// how far it is read, by the tier that is, and in how many cities
		p.ReachAll, p.ReachTier = p.ReachKm >= heatAllKm, rules.in(p.Country).tierOfKm(p.ReachKm)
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
		p.Takes = slices.Contains(rules.Topics, p.Topic)
		c := counts[heatKey{p.ID, 0}]
		if c == nil {
			c = &heatCounts{kinds: map[string]HeatCount{}}
		}
		nowOf[p.ID] = c
		// one whose heat was found made up has none, today neither (review d70f746 B24-16)
		if !p.Gamed {
			p.Today = rules.score(c) - rules.score(counts[heatKey{p.ID, 1}])
		}
		p.Reports = c.reports
		p.NewPct = c.newPct()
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
