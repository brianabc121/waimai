package app

import (
	"context"
	"encoding/json"
	"fmt"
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
// store). Every number is the platform's to set, and can be tried on the
// last 30 days before it is saved. No money, no balance.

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
}

func defaultHeatRules() HeatRules {
	return HeatRules{
		Mode:       "watch",
		Points:     map[string]float64{"like": 1, "comment": 3, "share": 2, "open": 0.2, heatReport: -10},
		WindowDays: 7, NewFactor: 0.5,
		Tiers:  []HeatTier{{Heat: 100, Km: 100, Gate: "auto"}, {Heat: 300, Km: 300, Gate: "auto"}, {Heat: 1000, Km: 1000, Gate: "review"}},
		Topics: []string{"show", "new", "deal", "store"},
	}
}

// check says whether the numbers can be saved; try: for "试算", where the
// switch does not matter.
func (r HeatRules) check(try bool) error {
	if !slices.Contains([]string{"off", "watch", "on"}, r.Mode) {
		return ErrValidation("unknown switch")
	}
	// reading posts further away comes with the second part
	if !try && r.Mode == "on" {
		return ErrValidation("the heat is off or only worked out: reading posts further away is not there yet")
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
	if len(r.Tiers) > heatTiersMax {
		return ErrValidation(fmt.Sprintf("at most %d tiers", heatTiersMax))
	}
	for i, t := range r.Tiers {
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
		last := r.Tiers[i-1]
		// each tier asks for more and reaches further than the one before
		if t.Heat <= last.Heat || last.All || (!t.All && t.Km <= last.Km) {
			return ErrValidation("each tier needs a higher heat and reaches further than the one before")
		}
	}
	seen := map[string]bool{}
	for _, t := range r.Topics {
		if !slices.Contains(heatTopics, t) || seen[t] {
			return ErrValidation("unknown topic")
		}
		seen[t] = true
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
	out := &HeatRulesPage{Rules: r, Defaults: defaultHeatRules(), Log: []HeatChange{}}
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM posts p WHERE p.heat_tier > 0 AND `+heatLiveSQL+`),
		(SELECT last_ok_at FROM worker_tasks WHERE task = 'post_heat')`).Scan(&out.Hot, &out.RanAt); err != nil {
		return nil, err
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
	if err := r.check(false); err != nil {
		return r, err
	}
	if r.Tiers == nil {
		r.Tiers = []HeatTier{}
	}
	if r.Topics == nil {
		r.Topics = []string{}
	}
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
			WHEN ev.who = ev.writer OR c.id IS NULL OR c.closed_at IS NOT NULL THEN 0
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

// RunPostHeat works out the heat of every post in the plaza again (§5.4):
// those out for 30 days at most by what people did in the rules' last days,
// and back to 0 those that are no longer there. Only what changed is
// written; a post that reaches a tier, or falls back from one, is noted.
// Answers how many posts changed. Run by the worker every five minutes.
func (a *App) RunPostHeat(ctx context.Context) (int, error) {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	if rules.Mode == "off" {
		// switched off: no post keeps a heat
		tag, err := a.DB.Exec(ctx, `UPDATE posts SET heat=0, heat_tier=0, heat_at=now() WHERE heat > 0 OR heat_tier > 0`)
		return int(tag.RowsAffected()), err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	type was struct {
		heat, tier int
		live       bool
	}
	old := map[int64]was{}
	var live []int64
	err = rowsEach(ctx, a.DB, `SELECT p.id, p.heat, p.heat_tier, (`+heatLiveSQL+`) FROM posts p
		WHERE (`+heatLiveSQL+`) OR p.heat > 0 OR p.heat_tier > 0 ORDER BY p.id`, nil, func(rows pgx.Rows) error {
		var id int64
		var w was
		if err := rows.Scan(&id, &w.heat, &w.tier, &w.live); err != nil {
			return err
		}
		old[id] = w
		if w.live {
			live = append(live, id)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	counts, err := heatCountsAt(ctx, a.DB, live, []time.Time{time.Now()}, rules, cr)
	if err != nil {
		return 0, err
	}
	changed := 0
	for id, w := range old {
		heat := 0
		if w.live {
			heat = rules.score(counts[heatKey{id, 0}])
		}
		tier := rules.tierOf(heat)
		if heat == w.heat && tier == w.tier {
			continue
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE posts SET heat=$2, heat_tier=$3, heat_at=now() WHERE id=$1 AND heat=$4 AND heat_tier=$5`,
				id, heat, tier, w.heat, w.tier)
			if err != nil || tag.RowsAffected() == 0 || tier == w.tier {
				return err
			}
			what := "up"
			if tier < w.tier {
				what = "down"
			}
			_, err = tx.Exec(ctx, `INSERT INTO post_heat_log (post_id, heat, tier, what) VALUES ($1, $2, $3, $4)`, id, heat, tier, what)
			return err
		})
		if err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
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
}

// HeatPostList is a page of them.
type HeatPostList struct {
	Posts []HeatPostRow `json:"posts"`
	// Total: the posts picked; All: every post with a heat (of the country);
	// Tiered: those of them past the first tier
	Total     int        `json:"total"`
	All       int        `json:"all"`
	Tiered    int        `json:"tiered"`
	Rules     HeatRules  `json:"rules"`
	Countries []string   `json:"countries"`
	RanAt     *time.Time `json:"ran_at,omitempty"`
}

// HeatPostQuery picks the posts: of a country, past a tier.
type HeatPostQuery struct {
	Country string
	Tier    int
	Page
}

const heatPostCols = `p.id, left(p.body, 120), coalesce(CASE WHEN p.media->0->>'t' = 'image' THEN p.media->0->>'url' ELSE p.media->0->>'poster' END, ''), p.author,
	coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), coalesce(z.name, ''), coalesce(z.country_code, ''),
	CASE WHEN p.author = 'brand' THEN 'store' ELSE p.topic END, p.publish_at, p.heat, p.heat_tier`

type heatPostRow struct {
	HeatPostRow
	brandID, customerID int64
}

func scanHeatPost(r pgx.CollectableRow) (*heatPostRow, error) {
	p := &heatPostRow{}
	var author string
	err := r.Scan(&p.ID, &p.Body, &p.Thumb, &author, &p.brandID, &p.customerID, &p.City, &p.Country, &p.Topic, &p.At, &p.Heat, &p.Tier)
	p.Store = author == "brand"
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
	nowOf := map[int64]*heatCounts{}
	for _, p := range ps {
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
		p.Today = rules.score(c) - rules.score(counts[heatKey{p.ID, 1}])
		p.Reports = c.reports
		people, fresh := 0, 0
		for _, k := range heatKinds {
			people, fresh = people+c.kinds[k].People+c.kinds[k].New, fresh+c.kinds[k].New
		}
		if people > 0 {
			p.NewPct = int(math.Round(float64(fresh) * 100 / float64(people)))
		}
	}
	return nowOf, nil
}

// HeatPosts lists the posts with a heat, the hottest first (§9.3).
func (a *App) HeatPosts(ctx context.Context, q HeatPostQuery) (*HeatPostList, error) {
	if q.Tier < 0 || q.Tier > heatTiersMax || (q.Country != "" && !countryCodeRe.MatchString(q.Country)) {
		return nil, ErrValidation("unknown filter")
	}
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &HeatPostList{Posts: []HeatPostRow{}, Rules: rules, Countries: []string{}}
	const where = `p.heat > 0 AND ` + heatLiveSQL + ` AND ($1 = '' OR z.country_code = $1)`
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.heat_tier >= $2), count(*), count(*) FILTER (WHERE p.heat_tier >= 1),
			(SELECT last_ok_at FROM worker_tasks WHERE task = 'post_heat')
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id WHERE `+where, q.Country, q.Tier).Scan(&out.Total, &out.All, &out.Tiered, &out.RanAt); err != nil {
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
		WHERE `+where+` AND p.heat_tier >= $2 ORDER BY p.heat DESC, p.id DESC LIMIT $3 OFFSET $4`, q.Country, q.Tier, limit, offset)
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
