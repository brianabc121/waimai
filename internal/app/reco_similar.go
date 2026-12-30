package app

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// "喜欢这条的人还喜欢" and what is like a post the reader just did
// something with (docs/PLAZA_RECO_DESIGN.md §8.4, §9.1; RC79–RC81).
//
// Which two posts are alike is counted once an hour from who liked both
// (post_similar, the task post_similar). A reader's last few posts
// (customer_recent_acts) are what the candidates of "推荐" are held against
// (the third layer of how well a post fits, §8.2), what a ninth place finds
// candidates by, and, for the half hour after, what brings posts like them
// into the next batches (相关追推).
//
// No money and no balance in any of it.

// ---- which two posts are alike (RC81) ----

// simBoth is one of the people who liked both of two posts.
type simBoth struct {
	// New: a new customer; Circle: one of a circle among those who liked
	// both (they follow each other, or are in one group of a store's)
	New, Circle bool
}

// alikeOf is how alike two posts are (RC81): the people who liked both ÷
// √(the people who liked the one × the people who liked the other). a and b
// are how many liked each, a new customer counted AlikeHalf of one. Of
// those who liked both, a new customer counts AlikeHalf and one of a
// circle AlikeHalf again: a few friends who like each other's posts do not
// make two posts alike. Nothing where they count for fewer than
// AlikeCommon people.
func (r RecoRules) alikeOf(a, b float64, both []simBoth) float64 {
	n := 0.0
	for _, x := range both {
		w := 1.0
		if x.New {
			w *= r.AlikeHalf
		}
		if x.Circle {
			w *= r.AlikeHalf
		}
		n += w
	}
	if n < r.AlikeCommon || a <= 0 || b <= 0 {
		return 0
	}
	return math.Min(n/math.Sqrt(a*b), 1)
}

// simCircles says who of some people is of a circle among them: follows
// another of them and is followed back (mutual: each one's such people),
// or is in a group one other of them is in (groups: each one's groups).
func simCircles(people []int64, mutual, groups map[int64][]int64) map[int64]bool {
	in := make(map[int64]bool, len(people))
	for _, u := range people {
		in[u] = true
	}
	n := map[int64]int{}
	for _, u := range people {
		for _, g := range groups[u] {
			n[g]++
		}
	}
	out := map[int64]bool{}
	for _, u := range people {
		for _, g := range groups[u] {
			if n[g] >= 2 {
				out[u] = true
			}
		}
		for _, w := range mutual[u] {
			if w != u && in[w] {
				out[u] = true
			}
		}
	}
	return out
}

// postSimilarInterval is how often which posts are alike is counted (RunPostSimilar)
const postSimilarInterval = time.Hour

// simPerPerson: of the posts one person liked, the newest so many are what
// pairs are looked for among: one who likes everything says little of any two
const simPerPerson = 200

// simLike is one person's liking of one post, as the counting reads it.
type simLike struct {
	Post, Who int64
	New       bool
	// Fresh: done since the last counting
	Fresh bool
}

// simPair is how alike a post is to another.
type simPair struct {
	Post, Other int64
	Sim         float64
	Common      int
}

// simPairs counts how alike the posts are. likes: who liked what; of: the
// posts to count for (nil: all of them). What it answers has both ways of
// every pair found (a to b and b to a), the top AlikeTop of each post of
// "of"; of a post not asked for, only its pairs with those asked for.
func (r RecoRules) simPairs(likes []simLike, of map[int64]bool, mutual, groups map[int64][]int64) []simPair {
	// how many liked each post (a new customer a part of one), and who the
	// new customers are
	n := map[int64]float64{}
	isNew := map[int64]bool{}
	posts := map[int64][]int64{}
	for _, l := range likes {
		w := 1.0
		if l.New {
			w = r.AlikeHalf
			isNew[l.Who] = true
		}
		n[l.Post] += w
		posts[l.Who] = append(posts[l.Who], l.Post)
	}
	// each person's newest few, and from those who liked each post
	people := map[int64][]int64{}
	for who, ps := range posts {
		sort.Slice(ps, func(i, j int) bool { return ps[i] > ps[j] })
		ps = slices.Compact(ps)
		if len(ps) > simPerPerson {
			ps = ps[:simPerPerson]
		}
		posts[who] = ps
		for _, p := range ps {
			people[p] = append(people[p], who)
		}
	}
	var ids []int64
	for p := range people {
		if of == nil || of[p] {
			ids = append(ids, p)
		}
	}
	slices.Sort(ids)
	var out []simPair
	for _, a := range ids {
		both := map[int64][]int64{}
		for _, who := range people[a] {
			for _, b := range posts[who] {
				if b != a {
					both[b] = append(both[b], who)
				}
			}
		}
		var mine []simPair
		for b, us := range both {
			if float64(len(us)) < r.AlikeCommon {
				continue
			}
			circle := simCircles(us, mutual, groups)
			xs := make([]simBoth, len(us))
			for i, u := range us {
				xs[i] = simBoth{New: isNew[u], Circle: circle[u]}
			}
			if s := r.alikeOf(n[a], n[b], xs); s > 0 {
				mine = append(mine, simPair{Post: a, Other: b, Sim: s, Common: len(us)})
			}
		}
		sort.Slice(mine, func(i, j int) bool {
			if mine[i].Sim != mine[j].Sim {
				return mine[i].Sim > mine[j].Sim
			}
			return mine[i].Other > mine[j].Other
		})
		for i, x := range mine {
			if i < r.AlikeTop {
				out = append(out, x)
			}
			// the other way, of a post not counted for in this run: it may
			// be among that one's most alike now
			if of != nil && !of[x.Other] {
				out = append(out, simPair{Post: x.Other, Other: a, Sim: x.Sim, Common: x.Common})
			}
		}
	}
	return out
}

// simLikesSQL reads who liked what, of the posts of the plaza that went out
// in the $2 days before $1: who liked, kept, commented, passed on or read
// with care. Not the writer, not an account that is closed or the
// platform's, not one switched off in the community, who may not write, or
// whom the platform decided against in the last $4 days; nor any post whose
// heat was made up. new: signed up less than $3 days before and no order
// finished. fresh: done after $5 (a mark of post_seen: on that day or after).
const simLikesSQL = `WITH t AS (
		SELECT p.id, coalesce(p.customer_id, 0) AS writer FROM posts p
		WHERE p.publish_at > $1::timestamptz - make_interval(days => $2::int) AND p.publish_at <= $1
			AND p.status = 'published' AND p.plaza = 'in' AND p.heat_gamed_at IS NULL
	), ev AS (
		SELECT t.id, l.customer_id AS who, l.created_at AS at FROM t JOIN post_likes l ON l.post_id = t.id
		UNION ALL
		SELECT t.id, k.customer_id, k.created_at FROM t JOIN post_saves k ON k.post_id = t.id
		UNION ALL
		SELECT t.id, c.customer_id, c.created_at FROM t JOIN post_comments c ON c.post_id = t.id AND c.author = 'customer'
			AND c.customer_id IS NOT NULL AND c.status = 'published' AND c.store_folded_at IS NULL
		UNION ALL
		SELECT t.id, substr(s.who, 3)::bigint, (s.day + 1)::timestamptz FROM t JOIN post_seen s ON s.post_id = t.id
			AND s.kind IN ('read', 'share') AND s.who ~ '^c:[0-9]+$'
	), w AS (
		SELECT ev.id, ev.who, max(ev.at) AS at FROM ev GROUP BY 1, 2
	)
	SELECT w.id, w.who,
		c.created_at > $1::timestamptz - make_interval(days => $3::int)
			AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND o.completed_at <= $1),
		$5::timestamptz IS NULL OR w.at > $5
	FROM w JOIN t ON t.id = w.id JOIN customers c ON c.id = w.who LEFT JOIN community_profiles cp ON cp.customer_id = w.who
	WHERE w.who <> t.writer AND c.closed_at IS NULL AND c.ops_at IS NULL
		AND cp.off_at IS NULL AND (cp.muted_until IS NULL OR cp.muted_until <= $1)
		AND (cp.struck_at IS NULL OR cp.struck_at <= $1::timestamptz - make_interval(days => $4::int))`

// RunPostSimilar counts which posts are alike (the task post_similar, once
// an hour): for the posts someone did something with since the last run;
// for all of the last AlikeDays the first time and the first run of every
// day, which is when a like taken back, or a post grown old, stops counting.
func (a *App) RunPostSimilar(ctx context.Context) (int, error) {
	return a.postSimilarAt(ctx, time.Now(), 0)
}

// postSimilarAt is RunPostSimilar as it would run at that time; mode 1: for
// all the posts whatever the day, -1: for those with something new alone.
func (a *App) postSimilarAt(ctx context.Context, now time.Time, mode int) (int, error) {
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	done := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one worker at a time. Not by locking the line of post_attribution:
		// the counting takes minutes, and the orders' posts (AttributePostOrders)
		// and what orders say of interests (TasteOrders) keep their place there too
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('post_similar'))`); err != nil {
			return err
		}
		var since *time.Time
		if err := tx.QueryRow(ctx, `SELECT similar_until FROM post_attribution`).Scan(&since); err != nil {
			if isNoRows(err) {
				return nil
			}
			return err
		}
		all := mode > 0 || since == nil
		if mode == 0 && since != nil && (since.UTC().YearDay() != now.UTC().YearDay() || now.Sub(*since) > 24*time.Hour) {
			all = true
		}
		if all {
			since = nil
		}
		var likes []simLike
		var of map[int64]bool
		var who []int64
		seen := map[int64]bool{}
		if !all {
			of = map[int64]bool{}
		}
		if err := rowsEach(ctx, tx, simLikesSQL, []any{now, rr.AlikeDays, cr.NewDays, cr.LimitedDays, since}, func(rows pgx.Rows) error {
			var l simLike
			if err := rows.Scan(&l.Post, &l.Who, &l.New, &l.Fresh); err != nil {
				return err
			}
			likes = append(likes, l)
			if of != nil && l.Fresh {
				of[l.Post] = true
			}
			if !seen[l.Who] {
				seen[l.Who] = true
				who = append(who, l.Who)
			}
			return nil
		}); err != nil {
			return err
		}
		// who of them follow each other, and the groups they are in
		mutual, groups := map[int64][]int64{}, map[int64][]int64{}
		if err := rowsEach(ctx, tx, `SELECT f.follower_id, f.target_id FROM customer_follows f
			JOIN customer_follows g ON g.follower_id = f.target_id AND g.target_id = f.follower_id
			WHERE f.follower_id = ANY($1::bigint[]) AND f.target_id = ANY($1::bigint[])`, []any{who}, func(rows pgx.Rows) error {
			var x, y int64
			if err := rows.Scan(&x, &y); err != nil {
				return err
			}
			mutual[x] = append(mutual[x], y)
			return nil
		}); err != nil {
			return err
		}
		if err := rowsEach(ctx, tx, `SELECT m.customer_id, m.group_id FROM chat_group_members m
			WHERE m.customer_id = ANY($1::bigint[]) AND m.left_at IS NULL`, []any{who}, func(rows pgx.Rows) error {
			var x, g int64
			if err := rows.Scan(&x, &g); err != nil {
				return err
			}
			groups[x] = append(groups[x], g)
			return nil
		}); err != nil {
			return err
		}
		pairs := rr.simPairs(likes, of, mutual, groups)
		// what was counted before goes: all of it, or what the posts counted
		// for anew had (either way round)
		var redo []int64
		if all {
			// only what changed is written: from one day to the next that is
			// a small part of them (docs/PLAZA_PERF_DESIGN.md PF16)
			if pairs, err = simChanges(ctx, tx, pairs); err != nil {
				return err
			}
			counted := map[int64]bool{}
			for _, l := range likes {
				counted[l.Post] = true
			}
			done = len(counted)
		} else {
			for id := range of {
				redo = append(redo, id)
			}
			slices.Sort(redo)
			done = len(redo)
			if len(redo) > 0 {
				if _, err := tx.Exec(ctx, `DELETE FROM post_similar WHERE post_id = ANY($1::bigint[]) OR other_id = ANY($1::bigint[])`, redo); err != nil {
					return err
				}
			}
		}
		const step = 5000
		var touched []int64
		for i := 0; i < len(pairs); i += step {
			part := pairs[i:min(i+step, len(pairs))]
			ps, os := make([]int64, len(part)), make([]int64, len(part))
			ss, cs := make([]float32, len(part)), make([]int32, len(part))
			for j, x := range part {
				ps[j], os[j], ss[j], cs[j] = x.Post, x.Other, float32(x.Sim), int32(x.Common)
				if of != nil && !of[x.Post] {
					touched = append(touched, x.Post)
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO post_similar (post_id, other_id, sim, common)
				SELECT * FROM unnest($1::bigint[], $2::bigint[], $3::real[], $4::int[])
				ON CONFLICT (post_id, other_id) DO UPDATE SET sim = EXCLUDED.sim, common = EXCLUDED.common`, ps, os, ss, cs); err != nil {
				return err
			}
		}
		// a post not counted for anew that gained a pair keeps its most alike
		if len(touched) > 0 {
			slices.Sort(touched)
			touched = slices.Compact(touched)
			if _, err := tx.Exec(ctx, `DELETE FROM post_similar s USING (
					SELECT post_id, other_id, row_number() OVER (PARTITION BY post_id ORDER BY sim DESC, other_id DESC) AS place
					FROM post_similar WHERE post_id = ANY($1::bigint[])) x
				WHERE s.post_id = x.post_id AND s.other_id = x.other_id AND x.place > $2`, touched, rr.AlikeTop); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE post_attribution SET similar_until = $1`, now)
		return err
	})
	return done, err
}

// simChanges takes out of post_similar what is not in pairs, which are all
// there is to be, and answers with those of them that are not there yet, or
// not with the same numbers.
func simChanges(ctx context.Context, tx pgx.Tx, pairs []simPair) ([]simPair, error) {
	order := func(a, b simPair) int { return cmp.Or(cmp.Compare(a.Post, b.Post), cmp.Compare(a.Other, b.Other)) }
	slices.SortFunc(pairs, order)
	var change []simPair
	var posts, others []int64
	i := 0
	if err := rowsEach(ctx, tx, `SELECT post_id, other_id, sim, common FROM post_similar ORDER BY post_id, other_id`, nil, func(rows pgx.Rows) error {
		var had simPair
		var sim float32
		if err := rows.Scan(&had.Post, &had.Other, &sim, &had.Common); err != nil {
			return err
		}
		for ; i < len(pairs) && order(pairs[i], had) < 0; i++ {
			change = append(change, pairs[i])
		}
		if i == len(pairs) || order(pairs[i], had) != 0 {
			posts, others = append(posts, had.Post), append(others, had.Other)
			return nil
		}
		if float32(pairs[i].Sim) != sim || pairs[i].Common != had.Common {
			change = append(change, pairs[i])
		}
		i++
		return nil
	}); err != nil {
		return nil, err
	}
	const step = 5000
	for j := 0; j < len(posts); j += step {
		end := min(j+step, len(posts))
		if _, err := tx.Exec(ctx, `DELETE FROM post_similar s USING unnest($1::bigint[], $2::bigint[]) AS x(post_id, other_id)
			WHERE s.post_id = x.post_id AND s.other_id = x.other_id`, posts[j:end], others[j:end]); err != nil {
			return nil, err
		}
	}
	return append(change, pairs[i:]...), nil
}

// ---- a reader's last few posts ----

// recoSeedActs: the things done with a post that make it one of the
// reader's last (RC79): read with care, liked, kept, commented, passed on,
// its writer followed from it.
var recoSeedActs = []string{"read", "like", "save", "comment", "share", "follow"}

// tasteRecent notes a post the reader did something with as one of their
// last (the heavier of what they did with it stays), and keeps the newest
// AlikeRecent of them. Undone (a like or a keeping taken back, "不感兴趣"),
// it is one of them no more.
func tasteRecent(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID, postID int64, act string) error {
	switch {
	case act == "dislike":
		_, err := tx.Exec(ctx, `DELETE FROM customer_recent_acts WHERE customer_id = $1 AND post_id = $2`, customerID, postID)
		return err
	case len(act) > 2 && act[:2] == "un" && slices.Contains(recoSeedActs, act[2:]):
		_, err := tx.Exec(ctx, `DELETE FROM customer_recent_acts WHERE customer_id = $1 AND post_id = $2 AND act = $3`, customerID, postID, act[2:])
		return err
	case !slices.Contains(recoSeedActs, act):
		return nil
	}
	pts := make([]float32, len(recoSeedActs))
	for i, k := range recoSeedActs {
		pts[i] = float32(rr.Acts[k])
	}
	tag, err := tx.Exec(ctx, `WITH who AS (`+tasteWhoSQL+`)
		INSERT INTO customer_recent_acts AS ra (customer_id, post_id, act)
		SELECT $1, p.id, $3 FROM posts p, who WHERE p.id = $2 AND p.customer_id IS DISTINCT FROM $1
		ON CONFLICT (customer_id, post_id) DO UPDATE SET
			act = CASE WHEN (SELECT x.pts FROM unnest($4::text[], $5::real[]) AS x(act, pts) WHERE x.act = ra.act) > $6::real THEN ra.act ELSE EXCLUDED.act END,
			at = now(), passed = 0`,
		customerID, postID, act, recoSeedActs, pts, rr.Acts[act])
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM customer_recent_acts WHERE customer_id = $1 AND post_id IN (
		SELECT post_id FROM customer_recent_acts WHERE customer_id = $1 ORDER BY at DESC, post_id DESC OFFSET $2)`, customerID, rr.AlikeRecent)
	return err
}

// tasteChased notes what came of the posts a post of the reader's last
// brought to "推荐" (RC80): those met and passed over count against it, and
// one opened starts the count again.
func tasteChased(ctx context.Context, tx pgx.Tx, customerID int64, passed, opened []int64) error {
	if customerID <= 0 {
		return nil
	}
	if len(passed) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE customer_recent_acts ra SET passed = least(ra.passed + (SELECT count(*) FROM unnest(ra.brought) b WHERE b = ANY($2::bigint[]))::int, 100)
			WHERE ra.customer_id = $1 AND ra.brought && $2::bigint[]`, customerID, passed); err != nil {
			return err
		}
	}
	if len(opened) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE customer_recent_acts ra SET passed = 0
			WHERE ra.customer_id = $1 AND ra.passed > 0 AND ra.brought && $2::bigint[]`, customerID, opened); err != nil {
			return err
		}
	}
	return nil
}

// recoSeed is a post the reader did something with in this sitting, which
// brings posts like it to "推荐" (RC79).
type recoSeed struct {
	Post int64
	Act  string
	// Left: how many more it may bring
	Left int
}

// recoSeeds are the posts of the reader's last that still bring others:
// done within NowMinutes, fewer than ChaseMax brought, and not ChasePass of
// them in a row passed over. The newest first.
func recoSeeds(ctx context.Context, q Querier, rr RecoRules, customerID int64) ([]recoSeed, error) {
	if customerID <= 0 || rr.ChaseSlots < 1 || rr.ChaseMax < 1 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `WITH who AS (`+tasteWhoSQL+`)
		SELECT ra.post_id, ra.act, $2::int - cardinality(ra.brought) FROM customer_recent_acts ra, who
		WHERE ra.customer_id = $1 AND ra.at > now() - make_interval(mins => $3::int)
			AND cardinality(ra.brought) < $2::int AND ra.passed < $4::int
		ORDER BY ra.at DESC, ra.post_id DESC LIMIT 5`, customerID, rr.ChaseMax, rr.NowMinutes, max(rr.ChasePass, 1))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (recoSeed, error) {
		var s recoSeed
		err := row.Scan(&s.Post, &s.Act, &s.Left)
		return s, err
	})
}

// recoLike finds what is like a post (RC79), the likest first and limit at
// most: what those who liked it liked as well, what shares its keywords
// (the more of them the better), and the newest of who wrote it. Their
// numbers only: whether the reader may be shown them is for who asks.
func recoLike(ctx context.Context, q Querier, postID int64, limit int) ([]int64, error) {
	var out []int64
	var err error
	have := map[int64]bool{postID: true}
	add := func(sql string, args ...any) error {
		rows, err := q.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !have[id] && len(out) < limit {
				have[id] = true
				out = append(out, id)
			}
		}
		return nil
	}
	if err = add(`SELECT s.other_id FROM post_similar s WHERE s.post_id = $1 ORDER BY s.sim DESC, s.other_id DESC LIMIT $2`, postID, limit); err != nil {
		return nil, err
	}
	if err = add(recoWordsSQL, postID, limit); err != nil {
		return nil, err
	}
	// the newest of who wrote it: the store, or the person
	var brand, writer *int64
	if err := q.QueryRow(ctx, `SELECT CASE WHEN author = 'brand' THEN brand_id END, CASE WHEN author = 'customer' THEN customer_id END
		FROM posts WHERE id = $1`, postID).Scan(&brand, &writer); err != nil {
		if isNoRows(err) {
			return out, nil
		}
		return nil, err
	}
	switch {
	case brand != nil:
		err = add(`SELECT o.id FROM posts o WHERE o.author = 'brand' AND o.brand_id = $1 AND o.status = 'published' AND o.plaza = 'in'
			ORDER BY o.publish_at DESC, o.id DESC LIMIT $2`, *brand, postMoreSame+1)
	case writer != nil:
		err = add(`SELECT o.id FROM posts o WHERE o.author = 'customer' AND o.customer_id = $1 AND o.status = 'published' AND o.plaza = 'in'
			ORDER BY o.publish_at DESC, o.id DESC LIMIT $2`, *writer, postMoreSame+1)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// recoWordsSQL: the posts that share keywords with the post $1, those that
// share the most first, $2 at most. Of each keyword its newest $2 posts
// are looked at and no more: a word half the city writes is no reason to
// read half the city.
const recoWordsSQL = `SELECT x.post_id FROM post_keywords pk JOIN reco_keywords k ON k.id = pk.kw_id AND NOT k.off,
		LATERAL (SELECT o.post_id FROM post_keywords o WHERE o.kw_id = pk.kw_id AND o.post_id <> pk.post_id ORDER BY o.post_id DESC LIMIT $2) x
	WHERE pk.post_id = $1 GROUP BY x.post_id ORDER BY count(*) DESC, x.post_id DESC LIMIT $2`

// recoRecent are the reader's last few posts, the newest first.
func recoRecent(ctx context.Context, q Querier, rr RecoRules, customerID int64) ([]int64, error) {
	if customerID <= 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `WITH who AS (`+tasteWhoSQL+`)
		SELECT ra.post_id FROM customer_recent_acts ra, who WHERE ra.customer_id = $1 ORDER BY ra.at DESC, ra.post_id DESC LIMIT $2`,
		customerID, rr.AlikeRecent)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// recoAlike says of some posts how alike each is to the reader's last few
// (recent): the most alike of them counts (§8.2). A post is in what it
// answers when anything is known of who likes it (it is alike to some post
// or other); of: which of the reader's last it is most alike to.
func recoAlike(ctx context.Context, q Querier, recent, ids []int64) (sim map[int64]float64, of map[int64]int64, err error) {
	sim, of = map[int64]float64{}, map[int64]int64{}
	if len(recent) == 0 || len(ids) == 0 {
		return sim, of, nil
	}
	// either way round: a post's own list is its top few, and one of the
	// reader's last may have it in its list where it has not that one in its own
	err = rowsEach(ctx, q, `SELECT s.post_id, s.other_id, s.sim, s.other_id = ANY($2::bigint[]) FROM post_similar s WHERE s.post_id = ANY($1::bigint[])
		UNION ALL
		SELECT s.other_id, s.post_id, s.sim, true FROM post_similar s WHERE s.post_id = ANY($2::bigint[]) AND s.other_id = ANY($1::bigint[])`,
		[]any{ids, recent}, func(rows pgx.Rows) error {
			var id, other int64
			var s float64
			var mine bool
			if err := rows.Scan(&id, &other, &s, &mine); err != nil {
				return err
			}
			if _, ok := sim[id]; !ok {
				sim[id] = 0
			}
			if mine && (s > sim[id] || s == sim[id] && other > of[id]) {
				sim[id], of[id] = s, other
			}
			return nil
		})
	return sim, of, err
}

// recoAlikeFind are the posts most alike to any of the reader's last few,
// limit at most: the ninth place candidates come from (§9.1).
func recoAlikeFind(ctx context.Context, q Querier, recent []int64, limit int) ([]int64, error) {
	if len(recent) == 0 || limit < 1 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `SELECT s.other_id FROM post_similar s WHERE s.post_id = ANY($1::bigint[]) AND s.other_id <> ALL($1::bigint[])
		GROUP BY s.other_id ORDER BY max(s.sim) DESC, s.other_id DESC LIMIT $2`, recent, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// recoSayOf: what a card may name the posts by ("喜欢「重庆火锅」的人也在看"):
// each one's most used keyword, as it is written; nothing for a post that
// has none (its tag is named instead).
func recoSayOf(ctx context.Context, q Querier, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT DISTINCT ON (pk.post_id) pk.post_id, k.shown FROM post_keywords pk
		JOIN reco_keywords k ON k.id = pk.kw_id AND NOT k.off WHERE pk.post_id = ANY($1::bigint[])
		ORDER BY pk.post_id, k.posts DESC, k.id`, []any{ids}, func(rows pgx.Rows) error {
		var id int64
		var s string
		if err := rows.Scan(&id, &s); err != nil {
			return err
		}
		out[id] = s
		return nil
	})
	return out, err
}
