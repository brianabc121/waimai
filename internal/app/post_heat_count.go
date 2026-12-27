package app

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// How a post's heat is counted, and what a night works out for it
// (docs/PLAZA_RECO_DESIGN.md §7.1, RC21): the people behind a heat, by one
// query for the worker and for "试算"; where the tiers start and what the
// average of each kind of post is, once a day. No money, no balance.

// ---- counting ----

// heatCountSQL counts, for each post of $1 at each time of $2, what its
// heat is made of. A line for each kind and each distance of the reader (0
// the post's city or not known, 1 near, 2 its country, 3 abroad): the
// people counted whole, those of them who are new customers, and what they
// count as by the three factors (§7.1). Each person once for a kind, by the
// last time they did it in the $3 days before that time.
//
//   - Who: those who opened it, read it with care or passed it on (the marks
//     of post_seen, by the day), who liked it, kept it, commented (a comment
//     of five letters or more, else a short one; "replied" for those whose
//     comment the writer answered), or followed the writer from it.
//   - What they count as: nothing for the writer, people whose account is
//     closed, an account of the platform's, people switched off in the
//     community, who may not write, or whom the platform decided against in
//     the last $5 days; $6 for who signed up less than $4 days before and
//     had no finished order by then.
//   - How they stand to the writer: $7 for who follows them (not from this
//     very post) or shares a group with them; else $8 for a reader from
//     outside the post's city, as the marks of post_seen say.
//   - How long ago: a half for every $9 hours.
//
// Three more kinds of line: "people", those who did more than look (RC23);
// "view", the signed-in people who met the post, by distance (有效曝光);
// "report", the points of the reports not decided in the last column.
const heatCountSQL = `WITH t AS (
		SELECT p.id, coalesce(p.customer_id, 0) AS writer, CASE WHEN p.author = 'brand' THEN coalesce(p.brand_id, 0) ELSE 0 END AS brand,
			CASE WHEN p.author = 'brand' THEN (SELECT b.chain_brand_id FROM brands b WHERE b.id = p.brand_id) END AS chain, a.at, a.n::int AS n
		FROM posts p CROSS JOIN unnest($2::timestamptz[]) WITH ORDINALITY AS a(at, n)
		WHERE p.id = ANY($1::bigint[]) AND p.publish_at <= a.at
	), seen AS (
		SELECT t.id, t.n, substr(s.who, 3)::bigint AS who, s.kind, max(s.day) AS day,
			max(CASE s.scope WHEN 'near' THEN 1 WHEN 'country' THEN 2 WHEN 'world' THEN 3 ELSE 0 END) AS far
		FROM t JOIN post_seen s ON s.post_id = t.id AND s.kind IN ('view', 'open', 'read', 'share') AND s.who ~ '^c:[0-9]+$'
			AND s.day <= t.at::date AND s.day > t.at::date - $3::int
		GROUP BY 1, 2, 3, 4
	), met AS (
		SELECT id, n, who, max(far) AS far FROM seen GROUP BY 1, 2, 3
	), ev AS (
		SELECT s.id, s.n, s.who, s.kind, least(t.at, (s.day + 1)::timestamptz) AS at
		FROM seen s JOIN t ON t.id = s.id AND t.n = s.n WHERE s.kind <> 'view'
		UNION ALL
		SELECT t.id, t.n, l.customer_id, 'like', l.created_at
		FROM t JOIN post_likes l ON l.post_id = t.id AND l.created_at <= t.at AND l.created_at > t.at - make_interval(days => $3)
		UNION ALL
		SELECT t.id, t.n, k.customer_id, 'save', k.created_at
		FROM t JOIN post_saves k ON k.post_id = t.id AND k.created_at <= t.at AND k.created_at > t.at - make_interval(days => $3)
		UNION ALL
		SELECT t.id, t.n, c.customer_id, CASE WHEN bool_or(c.chars >= 5) THEN 'comment' ELSE 'comment_short' END, max(c.created_at)
		FROM t JOIN post_comments c ON c.post_id = t.id AND c.author = 'customer' AND c.status = 'published' AND c.store_folded_at IS NULL
			AND c.created_at <= t.at AND c.created_at > t.at - make_interval(days => $3)
		GROUP BY 1, 2, 3
		UNION ALL
		SELECT t.id, t.n, c.customer_id, 'replied', max(c.created_at)
		FROM t JOIN post_comments c ON c.post_id = t.id AND c.author = 'customer' AND c.status = 'published' AND c.store_folded_at IS NULL
			AND c.created_at <= t.at AND c.created_at > t.at - make_interval(days => $3)
		JOIN post_comments r ON r.reply_to = c.id AND r.post_id = t.id AND r.status = 'published' AND r.created_at <= t.at
			AND ((t.brand = 0 AND r.author = 'customer' AND r.customer_id = t.writer) OR (t.brand <> 0 AND r.author = 'brand' AND r.brand_id = t.brand))
		GROUP BY 1, 2, 3
		UNION ALL
		SELECT t.id, t.n, f.follower_id, 'follow', f.created_at
		FROM t JOIN customer_follows f ON f.src_post_id = t.id AND NOT f.by_ops
			AND f.created_at <= t.at AND f.created_at > t.at - make_interval(days => $3)
		UNION ALL
		SELECT t.id, t.n, f.customer_id, 'follow', f.created_at
		FROM t JOIN customer_favorites f ON f.src_post_id = t.id AND NOT f.by_ops
			AND f.created_at <= t.at AND f.created_at > t.at - make_interval(days => $3)
		UNION ALL
		SELECT t.id, t.n, d.customer_id, 'dislike', d.created_at
		FROM t JOIN post_feedback d ON d.post_id = t.id AND d.kind = 'post'
			AND d.created_at <= t.at AND d.created_at > t.at - make_interval(days => $3)
	), who AS (
		SELECT e.id, e.n, e.who, bool_or(e.kind IN ('like', 'save', 'comment', 'comment_short', 'share', 'follow')) AS acts
		FROM ev e GROUP BY 1, 2, 3
	), p AS (
		SELECT w.id, w.n, w.who, w.acts, coalesce(m.far, 0) AS far, CASE
				WHEN w.who = t.writer OR c.id IS NULL OR c.closed_at IS NOT NULL OR c.ops_at IS NOT NULL THEN 0
				WHEN cp.off_at IS NOT NULL OR cp.muted_until > t.at OR cp.struck_at > t.at - make_interval(days => $5) THEN 0
				WHEN c.created_at > t.at - make_interval(days => $4) AND NOT EXISTS (SELECT 1 FROM orders o
					WHERE o.customer_id = c.id AND o.completed_at <= t.at) THEN 2
				ELSE 1 END AS cls,
			CASE WHEN t.brand <> 0 THEN
				EXISTS (SELECT 1 FROM customer_favorites f JOIN brands fb ON fb.id = f.brand_id
					WHERE f.customer_id = w.who AND (f.brand_id = t.brand OR fb.chain_brand_id = t.chain) AND f.created_at <= t.at
						AND f.src_post_id IS DISTINCT FROM t.id)
				OR EXISTS (SELECT 1 FROM chat_group_members g WHERE g.customer_id = w.who AND g.brand_id = t.brand AND g.left_at IS NULL)
			ELSE
				EXISTS (SELECT 1 FROM customer_follows f WHERE f.follower_id = w.who AND f.target_id = t.writer AND f.created_at <= t.at
					AND f.src_post_id IS DISTINCT FROM t.id)
				OR EXISTS (SELECT 1 FROM chat_group_members g JOIN chat_group_members h ON h.group_id = g.group_id
					AND h.customer_id = t.writer AND h.left_at IS NULL WHERE g.customer_id = w.who AND g.left_at IS NULL)
			END AS fan
		FROM who w JOIN t ON t.id = w.id AND t.n = w.n
			LEFT JOIN customers c ON c.id = w.who LEFT JOIN community_profiles cp ON cp.customer_id = w.who
			LEFT JOIN met m ON m.id = w.id AND m.n = w.n AND m.who = w.who
	)
	SELECT e.id, e.n, e.kind, p.far::int, count(*) FILTER (WHERE p.cls = 1)::int, count(*) FILTER (WHERE p.cls = 2)::int,
		sum(CASE p.cls WHEN 2 THEN $6::float8 ELSE 1 END * CASE WHEN p.fan THEN $7::float8 WHEN p.far > 0 THEN $8::float8 ELSE 1 END
			* power(0.5::float8, greatest(extract(epoch FROM t.at - e.at), 0)::float8 / ($9::float8 * 3600)))::float8
	FROM ev e JOIN p ON p.id = e.id AND p.n = e.n AND p.who = e.who AND p.cls > 0 JOIN t ON t.id = e.id AND t.n = e.n
	GROUP BY 1, 2, 3, 4
	UNION ALL
	SELECT p.id, p.n, 'people', 0, count(*) FILTER (WHERE p.cls = 1)::int, count(*) FILTER (WHERE p.cls = 2)::int, 0
	FROM p WHERE p.acts AND p.cls > 0 GROUP BY 1, 2
	UNION ALL
	SELECT m.id, m.n, 'view', m.far::int, count(*)::int, 0, 0
	FROM met m JOIN t ON t.id = m.id AND t.n = m.n JOIN customers c ON c.id = m.who AND c.ops_at IS NULL
	WHERE m.who <> t.writer GROUP BY 1, 2, 4
	UNION ALL
	SELECT t.id, t.n, 'report', 0, 0, 0, sum(r.weight)::float8
	FROM t JOIN content_reports r ON r.target_kind = 'post' AND r.target_id = t.id AND r.outcome = '' AND r.created_at <= t.at
	GROUP BY 1, 2`

// heatKey is a post at one of the times asked for (its place in the list).
type heatKey struct {
	id int64
	at int
}

// heatCountsAt counts what the posts' heat is made of at each of the times:
// the one way the heat is counted, by the worker now and by "试算" day by
// day (§16.2). A post not out yet at a time has no counts for it.
func heatCountsAt(ctx context.Context, q Querier, ids []int64, ats []time.Time, r HeatRules, cr CommunityRules) (map[heatKey]*heatCounts, error) {
	out := map[heatKey]*heatCounts{}
	for i := 0; i < len(ids); i += heatBatch {
		part := ids[i:min(i+heatBatch, len(ids))]
		args := []any{part, ats, r.WindowDays, cr.NewDays, cr.LimitedDays, r.NewFactor, r.FanFactor, r.FarFactor, r.HalfHours}
		err := rowsEach(ctx, q, heatCountSQL, args, func(rows pgx.Rows) error {
			var k heatKey
			var kind string
			var far int
			var c HeatCount
			var w float64
			if err := rows.Scan(&k.id, &k.at, &kind, &far, &c.People, &c.New, &w); err != nil {
				return err
			}
			k.at-- // WITH ORDINALITY counts from 1
			h := out[k]
			if h == nil {
				h = &heatCounts{kinds: map[string]HeatCount{}, w: map[string]*[4]float64{}}
				out[k] = h
			}
			far = min(max(far, 0), 3)
			switch kind {
			case heatReport:
				h.reports = w
			case "people":
				h.people, h.fresh = c.People+c.New, c.New
			case "view":
				h.views[far] += c.People
			default:
				n := h.kinds[kind]
				h.kinds[kind] = HeatCount{n.People + c.People, n.New + c.New}
				if h.w[kind] == nil {
					h.w[kind] = &[4]float64{}
				}
				h.w[kind][far] += w
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---- what a night works out (RC21, §7.1) ----

// heatNightInterval is how often the worker looks whether the day's
// numbers are there (RunHeatNight does nothing when they are).
const heatNightInterval = 10 * time.Minute

// heatEnv is what the last night worked out, for the worker and the pages:
// the tops of each country's posts (where the tiers start) and the average
// of each kind of post. A country the night had nothing of goes by the
// platform's (the country with no code), and that by the rules' own numbers.
type heatEnv struct {
	rules HeatRules
	day   *time.Time
	tops  map[string][]int
	bases map[[2]string]float64
	posts map[string]int
	src   map[string]string
}

// base is the points a reader of a post of this country and form brings on average.
func (e *heatEnv) base(country, form string) float64 {
	if v, ok := e.bases[[2]string{country, form}]; ok && v > 0 {
		return v
	}
	if v, ok := e.bases[[2]string{"", form}]; ok && v > 0 {
		return v
	}
	return e.rules.BaseDefault
}

// cuts is the heat each tier of a country's table starts at today.
func (e *heatEnv) cuts(country string) []int {
	tops, ok := e.tops[country]
	if !ok {
		tops = e.tops[""]
	}
	return e.rules.in(country).cutsOf(tops)
}

// readHeatEnv reads what the last night worked out.
func readHeatEnv(ctx context.Context, q Querier, rules HeatRules) (*heatEnv, error) {
	e := &heatEnv{rules: rules, tops: map[string][]int{}, bases: map[[2]string]float64{}, posts: map[string]int{}, src: map[string]string{}}
	err := rowsEach(ctx, q, `SELECT country, day, tops, posts, src FROM heat_cutoffs WHERE day = (SELECT max(day) FROM heat_cutoffs)`, nil,
		func(rows pgx.Rows) error {
			var cc, src string
			var day time.Time
			var tops []int32
			var posts int
			if err := rows.Scan(&cc, &day, &tops, &posts, &src); err != nil {
				return err
			}
			e.day, e.posts[cc], e.src[cc] = &day, posts, src
			e.tops[cc] = make([]int, len(tops))
			for i, v := range tops {
				e.tops[cc][i] = int(v)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT country, form, base FROM reco_baselines WHERE day = (SELECT max(day) FROM reco_baselines) AND src <> 'none'`, nil,
		func(rows pgx.Rows) error {
			var cc, form string
			var base float64
			if err := rows.Scan(&cc, &form, &base); err != nil {
				return err
			}
			e.bases[[2]string{cc, form}] = base
			return nil
		})
	return e, err
}

// heatSample is a post as a night looks at it: where and what it is, the
// highest heat it had, and the points and readers it has now.
type heatSample struct {
	country, form string
	top           int
	points        float64
	views         int
}

// topsOf is the tops of some posts by the highest heat each had: tops[k-1]
// is the heat of the one at the top k in a hundred.
func topsOf(heats []int) []int {
	s := slices.Clone(heats)
	slices.SortFunc(s, func(a, b int) int { return b - a })
	out := make([]int, 100)
	for k := 1; k <= 100; k++ {
		// the k-th hundredth from the top, the first post at least
		i := (len(s)*k + 99) / 100
		out[k-1] = s[max(i, 1)-1]
	}
	return out
}

// heatNight is what a night works out from the posts of the last days:
// for each country (the one with no code: all of them) the tops and how they
// came about, and
// the average of each form.
type heatNight struct {
	tops  map[string][]int
	posts map[string]int
	src   map[string]string
	bases map[[2]string]heatBase
}

type heatBase struct {
	base         float64
	posts, views int
	src          string
}

// heatNightOf works the samples out (RC21, §7.1). A country with fewer than
// rankMin posts goes by all of them, and when those are too few too
// nothing is said: the tiers start at their floors and the average is the
// rules' own. The average of a form is its posts' points over their
// readers, all together.
func heatNightOf(samples []heatSample, rankMin int) *heatNight {
	n := &heatNight{tops: map[string][]int{}, posts: map[string]int{}, src: map[string]string{}, bases: map[[2]string]heatBase{}}
	heats := map[string][]int{}
	type sum struct {
		points       float64
		posts, views int
	}
	sums := map[[2]string]*sum{}
	for _, s := range samples {
		for _, cc := range []string{"", s.country} {
			heats[cc] = append(heats[cc], s.top)
			k := [2]string{cc, s.form}
			if sums[k] == nil {
				sums[k] = &sum{}
			}
			sums[k].points, sums[k].posts, sums[k].views = sums[k].points+math.Max(0, s.points), sums[k].posts+1, sums[k].views+s.views
			if s.country == "" {
				break
			}
		}
	}
	if heats[""] == nil {
		heats[""] = []int{}
	}
	for cc, hs := range heats {
		n.posts[cc] = len(hs)
		switch {
		case len(hs) >= rankMin:
			n.tops[cc], n.src[cc] = topsOf(hs), "own"
		case len(heats[""]) >= rankMin:
			n.tops[cc], n.src[cc] = topsOf(heats[""]), "all"
		default:
			n.tops[cc], n.src[cc] = []int{}, "none"
		}
		for _, f := range heatForms {
			own, all := sums[[2]string{cc, f}], sums[[2]string{"", f}]
			b := heatBase{src: "none"}
			if own != nil {
				b.posts, b.views = own.posts, own.views
			}
			switch {
			case own != nil && own.posts >= rankMin && own.views > 0:
				b.base, b.src = own.points/float64(own.views), "own"
			case all != nil && all.posts >= rankMin && all.views > 0:
				b.base, b.src = all.points/float64(all.views), "all"
			}
			// an average of nothing would make every post the best of its kind
			if b.src != "none" && b.base < 0.01 {
				b.base = 0.01
			}
			n.bases[[2]string{cc, f}] = b
		}
	}
	return n
}

// env is what the night worked out, as the worker reads it back.
func (n *heatNight) env(rules HeatRules) *heatEnv {
	e := &heatEnv{rules: rules, tops: n.tops, bases: map[[2]string]float64{}, posts: n.posts, src: n.src}
	for k, b := range n.bases {
		if b.src != "none" {
			e.bases[k] = b.base
		}
	}
	return e
}

// heatSamples reads the posts a night looks at: in the plaza for everyone,
// out in the last heatRankDays, counted now by the rules given.
func (a *App) heatSamples(ctx context.Context, rules HeatRules, cr CommunityRules) ([]heatSample, error) {
	var ids []int64
	at := map[int64]int{}
	var out []heatSample
	err := rowsEach(ctx, a.DB, `SELECT p.id, coalesce(z.country_code, ''), `+heatFormSQL+`, p.heat_top
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id
		WHERE `+heatInSQL+` AND p.publish_at > now() - make_interval(days => $1) AND p.ops_src IS NULL ORDER BY p.id`, []any{heatRankDays},
		func(rows pgx.Rows) error {
			var id int64
			var s heatSample
			if err := rows.Scan(&id, &s.country, &s.form, &s.top); err != nil {
				return err
			}
			at[id] = len(out)
			ids, out = append(ids, id), append(out, s)
			return nil
		})
	if err != nil {
		return nil, err
	}
	counts, err := heatCountsAt(ctx, a.DB, ids, []time.Time{time.Now()}, rules, cr)
	if err != nil {
		return nil, err
	}
	for k, c := range counts {
		out[at[k.id]].points, out[at[k.id]].views = rules.points(c, 0), c.met(0)
	}
	return out, nil
}

// RunHeatNight works out, once a day, where the tiers start and what the
// average of each kind of post is, country by country (RC21, §7.1). A
// tier's start moves by a fifth a day at most. Answers the countries
// written (0 when the day's numbers are there already). Run by the worker.
func (a *App) RunHeatNight(ctx context.Context) (int, error) {
	var done bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM heat_cutoffs WHERE country = '' AND day = current_date)`).Scan(&done); err != nil || done {
		return 0, err
	}
	return a.heatNight(ctx)
}

// heatNight is RunHeatNight whatever the day has already.
func (a *App) heatNight(ctx context.Context) (int, error) {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	samples, err := a.heatSamples(ctx, rules, cr)
	if err != nil {
		return 0, err
	}
	n := heatNightOf(samples, rules.RankMin)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// the day before, to move no further than a fifth from
		before := map[string][]int32{}
		if err := rowsEach(ctx, tx, `SELECT country, tops FROM heat_cutoffs
			WHERE day = (SELECT max(day) FROM heat_cutoffs WHERE day < current_date)`, nil, func(rows pgx.Rows) error {
			var cc string
			var tops []int32
			if err := rows.Scan(&cc, &tops); err != nil {
				return err
			}
			before[cc] = tops
			return nil
		}); err != nil {
			return err
		}
		for cc, tops := range n.tops {
			was := before[cc]
			t32 := make([]int32, len(tops))
			for i, v := range tops {
				if i < len(was) && was[i] > 0 {
					lo, hi := math.Floor(float64(was[i])*(1-heatCutStep)), math.Ceil(float64(was[i])*(1+heatCutStep))
					v = int(math.Min(hi, math.Max(lo, float64(v))))
				}
				t32[i] = int32(v)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO heat_cutoffs (country, day, tops, posts, src) VALUES ($1, current_date, $2, $3, $4)
				ON CONFLICT (country, day) DO UPDATE SET tops = EXCLUDED.tops, posts = EXCLUDED.posts, src = EXCLUDED.src`,
				cc, t32, n.posts[cc], n.src[cc]); err != nil {
				return err
			}
		}
		for k, b := range n.bases {
			if _, err := tx.Exec(ctx, `INSERT INTO reco_baselines (country, form, day, base, posts, views, src) VALUES ($1, $2, current_date, $3, $4, $5, $6)
				ON CONFLICT (country, form, day) DO UPDATE SET base = EXCLUDED.base, posts = EXCLUDED.posts, views = EXCLUDED.views, src = EXCLUDED.src`,
				k[0], k[1], b.base, b.posts, b.views, b.src); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM heat_cutoffs WHERE day < current_date - 90`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM reco_baselines WHERE day < current_date - 90`)
		return err
	})
	return len(n.tops), err
}
