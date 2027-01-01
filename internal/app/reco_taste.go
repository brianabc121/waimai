package app

import (
	"context"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// What each reader likes (docs/PLAZA_RECO_DESIGN.md §8.2): a line for each
// interest tag and each keyword of the posts they did something with
// (customer_interests), how close they are to who wrote them and which form
// they like (customer_affinity). It is written in the request the thing
// itself is done in (RC78), so that the next ten posts of "推荐" already go
// by it, and read once for every batch.
//
// Nothing is kept of a platform's account (RC46), of a reader who switched
// "按我的兴趣推荐" off (RC69), nor of what one does with their own posts.

// tasteActs: the things that say a reader took to a post, as against
// meeting it or turning it down
var tasteActs = []string{"open", "read", "like", "save", "comment", "share", "enter", "follow"}

// tasteClose: those of them that bring the reader closer to who wrote it
var tasteClose = []string{"like", "save", "comment", "share"}

// nowOf is what a thing done counts as in "now", the third ledger (RC43).
func (r RecoRules) nowOf(act string) float64 {
	switch act {
	case "open":
		return r.NowBy["open"]
	case "read", "enter":
		return r.NowBy["read"]
	case "like", "save", "comment", "share", "follow":
		return r.NowBy["act"]
	}
	return 0
}

// tasteWhoSQL: the customer $1 has interests kept (one line, or none).
const tasteWhoSQL = `SELECT c.id FROM customers c LEFT JOIN community_profiles cp ON cp.customer_id = c.id
	WHERE c.id = $1 AND c.ops_at IS NULL AND c.closed_at IS NULL AND coalesce(cp.reco_on, true)`

// fadeSQL is what is left now of a number that halves every so many days
// (the argument at), as it was at the line's updated_at.
func fadeSQL(col, days string) string { return fadeAtSQL(col, "ci.updated_at", days) }

// fadeAtSQL is what is left now of a number as it was at that time.
func fadeAtSQL(col, at, days string) string {
	return `(` + col + ` * power(0.5::float8, greatest(extract(epoch FROM now() - ` + at + `), 0)::float8 / (` + days + `::float8 * 86400)))`
}

// A ledger's number may be under nothing: "不感兴趣" takes its points off a
// kind the reader has nothing of as well. What is under nothing counts as
// nothing (tasteFrom), and takes a few posts read before it counts again.
// Nothing else takes a number there: a like, a keeping or a following taken
// back takes off what is left by now of what it added, down to what
// "不感兴趣" holds it at and no further (tasteTake).
//
// tasteLessSQL is such a number (was, an expression) with pts taken off as
// passing posts over does it: down to nothing and no further, and one
// under nothing is left where it is.
func tasteLessSQL(was, pts string) string {
	return `CASE WHEN ` + pts + ` >= 0 THEN ` + was + ` + ` + pts + ` ELSE least(` + was + `, greatest(0, ` + was + ` + ` + pts + `)) END`
}

// taste writes what a reader did with a post to what is kept of their
// liking: its points to each tag and keyword of the post, in both ledgers
// and in "now"; for the heavier things, to how close its writer is and to
// its form. act is a key of RecoRules.Acts; "dislike" takes away.
func (a *App) taste(ctx context.Context, tx pgx.Tx, customerID, postID int64, act string) error {
	if customerID <= 0 || postID <= 0 {
		return nil
	}
	rr, err := readRecoRules(ctx, tx)
	if err != nil {
		return err
	}
	return tasteWrite(ctx, tx, rr, customerID, postID, act, rr.Acts[act])
}

// tasteRefsSQL is who (the reader $1, one line or none), post (the post $2,
// not their own) and refs (its tags and keywords, each keyword under the
// post's heaviest tag).
const tasteRefsSQL = `WITH who AS (` + tasteWhoSQL + `), post AS (
		SELECT p.id, (SELECT pt.tag_id FROM post_tags pt JOIN reco_tags rt ON rt.id = pt.tag_id AND NOT rt.off
			WHERE pt.post_id = p.id ORDER BY pt.w DESC, pt.tag_id LIMIT 1) AS main
		FROM posts p, who WHERE p.id = $2 AND p.customer_id IS DISTINCT FROM $1
	), refs AS (
		SELECT 'tag' AS kind, pt.tag_id::bigint AS ref, NULL::int AS under
		FROM post_tags pt JOIN post ON post.id = pt.post_id JOIN reco_tags rt ON rt.id = pt.tag_id AND NOT rt.off
		UNION ALL
		SELECT 'kw', pk.kw_id, post.main
		FROM post_keywords pk JOIN post ON post.id = pk.post_id JOIN reco_keywords k ON k.id = pk.kw_id AND NOT k.off
	)`

// tasteCloseSQL is refs of who wrote the post $2 ($3 points) and of its
// form ($4 points).
const tasteCloseSQL = `WITH who AS (` + tasteWhoSQL + `), post AS (
		SELECT p.author, p.brand_id, p.customer_id, coalesce(p.media->0->>'t' = 'video', false) AS video
		FROM posts p, who WHERE p.id = $2 AND p.customer_id IS DISTINCT FROM $1
	), refs AS (
		SELECT CASE WHEN author = 'brand' THEN 'b' ELSE 'c' END AS kind, CASE WHEN author = 'brand' THEN brand_id ELSE customer_id END AS ref, $3::real AS w
		FROM post WHERE $3::real <> 0
		UNION ALL
		SELECT 'f', video::int, $4::real FROM post WHERE $4::real <> 0
	)`

func tasteWrite(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID, postID int64, act string, pts float64) error {
	if slices.Contains(tasteActs, act) {
		if err := tasteUnskip(ctx, tx, rr, customerID, postID); err != nil {
			return err
		}
	}
	if pts != 0 {
		if err := tastePoints(ctx, tx, rr, customerID, postID, act, pts); err != nil {
			return err
		}
		// one of the reader's last few posts, by which others are found (RC79, RC81)
		if err := tasteRecent(ctx, tx, rr, customerID, postID, act); err != nil {
			return err
		}
	}
	// who wrote it, and its form. Following from a post says nothing of its
	// form, and brings its writer closer whatever it says of its tags
	close, form := 0.0, 0.0
	switch {
	case slices.Contains(tasteClose, act):
		close, form = pts, pts
	case act == "follow":
		close = rr.AuthorBy
	case act == "read":
		form = pts
	}
	if close <= 0 && form <= 0 {
		return nil
	}
	_, err := tx.Exec(ctx, tasteCloseSQL+`
		INSERT INTO customer_affinity AS ci (customer_id, kind, ref_id, w)
		SELECT $1, kind, ref, w FROM refs WHERE ref IS NOT NULL
		ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET w = `+fadeSQL("ci.w", "$5")+` + EXCLUDED.w, updated_at = now()`,
		customerID, postID, close, form, rr.LongDays)
	return err
}

// tastePoints adds pts to the tags and the keywords of a post among a
// reader's interests, in both ledgers and in "now".
func tastePoints(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID, postID int64, act string, pts float64) error {
	took := false
	for _, k := range tasteActs {
		took = took || k == act
	}
	now := rr.nowOf(act)
	rows, err := tx.Query(ctx, tasteRefsSQL+`
		INSERT INTO customer_interests AS ci (customer_id, kind, ref_id, w_long, w_recent, now_w, now_at, under, grew_at)
		SELECT $1, kind, ref, CASE WHEN $9 THEN $3::real ELSE greatest($3::real, 0) END, CASE WHEN $9 THEN $3::real ELSE greatest($3::real, 0) END,
			$4::real, CASE WHEN $4::real > 0 THEN now() END, under, CASE WHEN $3::real > 0 THEN now() END FROM refs -- $9: "不感兴趣", which a line may begin with
		ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET
			w_long = `+fadeSQL("ci.w_long", "$5")+` + $3::real,
			w_recent = `+fadeSQL("ci.w_recent", "$6")+` + $3::real,
			now_w = CASE WHEN $4::real <= 0 THEN ci.now_w
				WHEN ci.now_at > now() - make_interval(mins => $7::int) THEN greatest(ci.now_w, $4::real) ELSE $4::real END,
			now_at = CASE WHEN $4::real > 0 THEN now() ELSE ci.now_at END,
			skips = CASE WHEN $8 THEN 0 ELSE ci.skips END, now_skips = CASE WHEN $8 THEN 0 ELSE ci.now_skips END,
			fresh_run = CASE WHEN $8 THEN 0 ELSE ci.fresh_run END,
			grew_at = `+tasteGrewSQL("$3::real")+`,
			under = coalesce(EXCLUDED.under, ci.under), updated_at = now()
		RETURNING kind = 'kw' AND xmax = 0`,
		customerID, postID, pts, now, rr.LongDays, rr.RecentDays, rr.NowMinutes, took, act == "dislike")
	if err != nil {
		return err
	}
	fresh, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	if err != nil {
		return err
	}
	// a reader's words are kept to so many: the faintest go as new ones come
	newWord := false
	for _, f := range fresh {
		newWord = newWord || f
	}
	if !newWord {
		return nil
	}
	_, err = tx.Exec(ctx, `DELETE FROM customer_interests ci WHERE ci.customer_id = $1 AND ci.kind = 'kw' AND ci.ref_id IN (
			SELECT ci.ref_id FROM customer_interests ci WHERE ci.customer_id = $1 AND ci.kind = 'kw'
			ORDER BY `+fadeSQL("ci.w_long", "$3")+` + `+fadeSQL("ci.w_recent", "$4")+` DESC, ci.updated_at DESC, ci.ref_id OFFSET $2)`,
		customerID, rr.KwMax, rr.LongDays, rr.RecentDays)
	return err
}

// tasteGrewSQL is when a line of a reader's interests began to count, with
// pts added to it: now, where there was nothing in it before.
func tasteGrewSQL(pts string) string {
	return `CASE WHEN ` + pts + ` > 0 AND ci.w_long <= 0 AND ci.w_recent <= 0 THEN now() ELSE ci.grew_at END`
}

// tasteBack takes back what a thing done at that time added (a like or a
// keeping undone), so that pressing it on and off adds nothing.
func (a *App) tasteBack(ctx context.Context, tx pgx.Tx, customerID, postID int64, act string, at time.Time) error {
	if customerID <= 0 || postID <= 0 {
		return nil
	}
	rr, err := readRecoRules(ctx, tx)
	if err != nil {
		return err
	}
	return tasteTake(ctx, tx, rr, customerID, postID, act, at)
}

// tasteHeldSQL is what is left now of the points "不感兴趣" took off a line
// of the reader $1 (dislike: its points, days: the ledger's), for as long as
// it stands: so far under nothing the line may be.
func tasteHeldSQL(dislike, days string) string {
	return `(SELECT coalesce(sum(` + fadeAtSQL("least("+dislike+"::real, 0)", "fb.created_at", days) + `), 0) FROM post_feedback fb
		WHERE fb.customer_id = $1 AND fb.kind = 'post' AND fb.created_at >= ci.created_at AND CASE WHEN ci.kind = 'tag'
			THEN EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = fb.post_id AND pt.tag_id = ci.ref_id)
			ELSE EXISTS (SELECT 1 FROM post_keywords pk WHERE pk.post_id = fb.post_id AND pk.kw_id = ci.ref_id) END)`
}

// tasteTake undoes a thing done with a post at that time: what is left by
// now of what it added is taken off (of what "不感兴趣" took off, given
// back). Posts passed over since may have taken some of it already: it goes
// no further under nothing than "不感兴趣" holds it. A line begun later than that had nothing of it (what was kept was
// thrown away since, or the reader's interests were off): it is left alone,
// and none is begun.
func tasteTake(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID, postID int64, act string, at time.Time) error {
	if pts := rr.Acts[act]; pts != 0 {
		less := func(col, days string) string {
			was, left := fadeSQL(col, days), fadeAtSQL("(-$3::real)", "$4::timestamptz", days)
			return `CASE WHEN $3::real < 0 THEN ` + was + ` + ` + left + ` ELSE greatest(` + was + ` + ` + left + `, least(` + was + `, ` + tasteHeldSQL("$7", days) + `)) END`
		}
		if _, err := tx.Exec(ctx, tasteRefsSQL+`
			UPDATE customer_interests ci SET
				w_long = `+less("ci.w_long", "$5")+`, w_recent = `+less("ci.w_recent", "$6")+`, updated_at = now()
			FROM refs WHERE ci.customer_id = $1 AND ci.kind = refs.kind AND ci.ref_id = refs.ref AND ci.created_at <= $4`,
			customerID, postID, pts, at, rr.LongDays, rr.RecentDays, rr.Acts["dislike"]); err != nil {
			return err
		}
		if err := tasteRecent(ctx, tx, rr, customerID, postID, "un"+act); err != nil {
			return err
		}
	}
	close, form := 0.0, 0.0
	switch {
	case slices.Contains(tasteClose, act):
		close, form = rr.Acts[act], rr.Acts[act]
	case act == "follow":
		close = rr.AuthorBy
	}
	if close <= 0 && form <= 0 {
		return nil
	}
	_, err := tx.Exec(ctx, tasteCloseSQL+`
		UPDATE customer_affinity ci SET w = greatest(0, `+fadeSQL("ci.w", "$5")+` - `+fadeAtSQL("refs.w", "$6::timestamptz", "$5")+`), updated_at = now()
		FROM refs WHERE ci.customer_id = $1 AND ci.kind = refs.kind AND ci.ref_id = refs.ref AND ci.created_at <= $6`,
		customerID, postID, close, form, rr.LongDays, at)
	return err
}

// tasteFollowed writes that a reader followed a person (kind c) or a store
// (b): the writer is closer to them, and where they followed from a post
// of the writer's, its tags and keywords gain as well (RC42).
func (a *App) tasteFollowed(ctx context.Context, tx pgx.Tx, customerID int64, kind string, id int64) error {
	rr, err := readRecoRules(ctx, tx)
	if err != nil {
		return err
	}
	var postID *int64
	if kind == "b" {
		err = tx.QueryRow(ctx, `SELECT src_post_id FROM customer_favorites WHERE customer_id = $1 AND brand_id = $2`, customerID, id).Scan(&postID)
	} else {
		err = tx.QueryRow(ctx, `SELECT src_post_id FROM customer_follows WHERE follower_id = $1 AND target_id = $2`, customerID, id).Scan(&postID)
	}
	if err != nil && !isNoRows(err) {
		return err
	}
	if postID != nil {
		return tasteWrite(ctx, tx, rr, customerID, *postID, "follow", rr.Acts["follow"])
	}
	_, err = tx.Exec(ctx, `WITH who AS (`+tasteWhoSQL+`)
		INSERT INTO customer_affinity AS ci (customer_id, kind, ref_id, w) SELECT $1, $2, $3, $4::real FROM who WHERE $4::real > 0
		ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET w = `+fadeSQL("ci.w", "$5")+` + EXCLUDED.w, updated_at = now()`,
		customerID, kind, id, rr.AuthorBy, rr.LongDays)
	return err
}

// tasteUnfollowed takes back what following a person or a store at that
// time added, from the post it was pressed on where there was one.
func tasteUnfollowed(ctx context.Context, tx pgx.Tx, customerID int64, kind string, id int64, postID *int64, at time.Time) error {
	rr, err := readRecoRules(ctx, tx)
	if err != nil {
		return err
	}
	if postID != nil {
		return tasteTake(ctx, tx, rr, customerID, *postID, "follow", at)
	}
	_, err = tx.Exec(ctx, `UPDATE customer_affinity ci SET w = greatest(0, `+fadeSQL("ci.w", "$5")+` - `+fadeAtSQL("$4::real", "$6::timestamptz", "$5")+`), updated_at = now()
		WHERE ci.customer_id = $1 AND ci.kind = $2 AND ci.ref_id = $3 AND ci.created_at <= $6`, customerID, kind, id, rr.AuthorBy, rr.LongDays, at)
	return err
}

// tasteSkips notes the posts a reader met in "推荐" and did not open: each
// of their tags is one further in its run of posts not opened. At SkipRun
// of them the tag loses a little in both ledgers (RC42) and the run starts
// again; the run of this sitting is what RC80 goes by.
func tasteSkips(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID int64, postIDs []int64) error {
	if customerID <= 0 || len(postIDs) == 0 || rr.SkipRun < 1 {
		return nil
	}
	const cut = `ci.skips + EXCLUDED.skips >= $3::int`
	long, recent := fadeSQL("ci.w_long", "$5"), fadeSQL("ci.w_recent", "$6")
	longLess, recentLess := tasteLessSQL(long, "$4::real"), tasteLessSQL(recent, "$4::real")
	_, err := tx.Exec(ctx, `WITH who AS (`+tasteWhoSQL+`), t AS (
			SELECT pt.tag_id::bigint AS ref, least(count(*), 100)::int AS n, array_agg(p.id) AS posts
			FROM post_tags pt JOIN reco_tags rt ON rt.id = pt.tag_id AND NOT rt.off
				JOIN posts p ON p.id = pt.post_id AND p.customer_id IS DISTINCT FROM $1, who
			WHERE pt.post_id = ANY($2::bigint[]) GROUP BY 1
		)
		INSERT INTO customer_interests AS ci (customer_id, kind, ref_id, skips, skip_posts, now_skips, skip_at)
		SELECT $1, 'tag', ref, n, posts, n, now() FROM t
		ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET
			w_long = CASE WHEN `+cut+` THEN `+longLess+` ELSE ci.w_long END,
			w_recent = CASE WHEN `+cut+` THEN `+recentLess+` ELSE ci.w_recent END,
			updated_at = CASE WHEN `+cut+` THEN now() ELSE ci.updated_at END,
			skips = CASE WHEN `+cut+` THEN 0 ELSE ci.skips + EXCLUDED.skips END,
			skip_posts = CASE WHEN ci.skips = 0 THEN EXCLUDED.skip_posts ELSE ci.skip_posts || EXCLUDED.skip_posts END,
			now_skips = CASE WHEN ci.skip_at > now() - make_interval(mins => $7::int) THEN least(ci.now_skips + EXCLUDED.now_skips, 100)
				ELSE EXCLUDED.now_skips END,
			skip_at = now(),
			skip_cut_long = CASE WHEN `+cut+` THEN `+long+` - (`+longLess+`) ELSE ci.skip_cut_long END,
			skip_cut_recent = CASE WHEN `+cut+` THEN `+recent+` - (`+recentLess+`) ELSE ci.skip_cut_recent END,
			skip_cut_at = CASE WHEN `+cut+` THEN now() ELSE ci.skip_cut_at END,
			skip_cut_posts = CASE WHEN NOT (`+cut+`) THEN ci.skip_cut_posts
				WHEN ci.skips = 0 THEN EXCLUDED.skip_posts ELSE ci.skip_posts || EXCLUDED.skip_posts END`,
		customerID, postIDs, rr.SkipRun, rr.Acts["skip"], rr.LongDays, rr.RecentDays, rr.NowMinutes)
	return err
}

// tasteUnskip gives back what a run of posts passed over took off their
// tags, when the reader takes to one of those very posts within the sitting:
// the page tells of a card met a moment before it tells of its opening, and
// a post opened after all broke the run (review bea0966 B24-5). The run
// itself starts again with what the reader did (tastePoints). Nothing is
// given back to one who keeps no interests now (review 1184f67 B55b-2).
func tasteUnskip(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID, postID int64) error {
	_, err := tx.Exec(ctx, `WITH who AS (`+tasteWhoSQL+`)
		UPDATE customer_interests ci SET
			w_long = `+fadeSQL("ci.w_long", "$3")+` + `+fadeAtSQL("ci.skip_cut_long", "ci.skip_cut_at", "$3")+`,
			w_recent = `+fadeSQL("ci.w_recent", "$4")+` + `+fadeAtSQL("ci.skip_cut_recent", "ci.skip_cut_at", "$4")+`,
			skip_cut_at = NULL, skip_cut_posts = '{}', skip_cut_long = 0, skip_cut_recent = 0, updated_at = now()
		FROM who WHERE ci.customer_id = who.id AND ci.kind = 'tag' AND ci.skip_cut_at > now() - make_interval(mins => $5::int) AND $2 = ANY(ci.skip_cut_posts)`,
		customerID, postID, rr.LongDays, rr.RecentDays, rr.NowMinutes)
	return err
}

// tasteRefs adds pts to tags (by id) and keywords of a reader's interests
// that no post stands for: the tags they picked themselves, what their
// search words say, the kind of a store they ordered from.
func tasteRefs(ctx context.Context, tx pgx.Tx, rr RecoRules, customerID int64, kind string, ids []int64, pts float64, picked bool) error {
	if customerID <= 0 || len(ids) == 0 || pts == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `WITH who AS (`+tasteWhoSQL+`)
		INSERT INTO customer_interests AS ci (customer_id, kind, ref_id, w_long, w_recent, picked, grew_at)
		SELECT $1, $2, x, greatest($4::real, 0), greatest($4::real, 0), $5, CASE WHEN $4::real > 0 THEN now() END FROM unnest($3::bigint[]) x, who
		ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET
			w_long = `+tasteLessSQL(fadeSQL("ci.w_long", "$6"), "$4::real")+`,
			w_recent = `+tasteLessSQL(fadeSQL("ci.w_recent", "$7"), "$4::real")+`,
			picked = ci.picked OR EXCLUDED.picked, muted_until = CASE WHEN EXCLUDED.picked THEN NULL ELSE ci.muted_until END,
			grew_at = `+tasteGrewSQL("$4::real")+`, updated_at = now()`,
		customerID, kind, ids, pts, picked, rr.LongDays, rr.RecentDays)
	return err
}

// tasteSearch writes what a reader looked for to their interests (RC42):
// the tags whose name or words the text says, and the keyword it is.
func (a *App) tasteSearch(ctx context.Context, customerID int64, q, lang string) error {
	text := recoNorm(q)
	if customerID <= 0 || len([]rune(text)) < 2 {
		return nil
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	tags, err := recoTags(ctx, a.DB, true)
	if err != nil {
		return err
	}
	var ids []int64
	asked := newRecoText(q)
	for _, t := range tags {
		hit := recoNorm(t.name(lang)) == text || recoNorm(t.Names["zh"]) == text
		for _, w := range t.find {
			hit = hit || asked.has(w)
		}
		if hit {
			ids = append(ids, int64(t.ID))
		}
	}
	key, _ := recoKeyword(q)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tasteRefs(ctx, tx, rr, customerID, "tag", ids, rr.Acts["search"], false); err != nil {
			return err
		}
		if key == "" {
			return nil
		}
		var kw int64
		// one merged into another is that one (it is off itself)
		if err := tx.QueryRow(ctx, `SELECT coalesce(m.id, k.id) FROM reco_keywords k LEFT JOIN reco_keywords m ON m.id = k.merged_into
			WHERE k.word = $1 AND NOT coalesce(m.off, k.off)`, key).Scan(&kw); err != nil {
			if isNoRows(err) {
				return nil
			}
			return err
		}
		return tasteRefs(ctx, tx, rr, customerID, "kw", []int64{kw}, rr.Acts["search"], false)
	})
}

// TasteOrders writes the kind of store of the orders finished since the
// last run to their customers' interests (RC42): one point a finished
// order, OrderWeek at most for a kind in a week, for the customers who let
// their orders say so (RC69). The kind of the store alone: not what was
// bought, nor for how much. Run by the worker with AttributePostOrders.
func (a *App) TasteOrders(ctx context.Context) (int, error) { return a.tasteOrdersAt(ctx, time.Now()) }

func (a *App) tasteOrdersAt(ctx context.Context, now time.Time) (int, error) {
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	tags, err := recoTags(ctx, a.DB, true)
	if err != nil {
		return 0, err
	}
	// the kinds of store that say a tag, and the tag each says
	tagOf := map[string]int64{}
	kinds, kindTags := []string{}, []int64{}
	for kind, code := range storeTags {
		if t := recoTagOf(tags, code); t != nil {
			tagOf[kind] = int64(t.ID)
			kinds, kindTags = append(kinds, kind), append(kindTags, int64(t.ID))
		}
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var from time.Time
		if err := tx.QueryRow(ctx, `SELECT taste_until FROM post_attribution FOR UPDATE`).Scan(&from); err != nil {
			return err
		}
		// a minute behind, so that an order finishing as this runs is not missed
		to := now.Add(-time.Minute)
		if !to.After(from) {
			return nil
		}
		// each order with how many the customer finished earlier that week at
		// stores that say the same tag, whatever kind of store
		rows, err := tx.Query(ctx, `WITH kt AS (SELECT * FROM unnest($3::text[], $4::bigint[]) AS x(kind, tag))
			SELECT o.customer_id, b.business_type,
				(SELECT count(*) FROM orders e JOIN branches eb ON eb.id = e.branch_id JOIN kt et ON et.kind = eb.business_type
					WHERE e.customer_id = o.customer_id AND et.tag = kt.tag AND e.completed_at >= date_trunc('week', o.completed_at)
						AND (e.completed_at, e.id) < (o.completed_at, o.id))::int
			FROM orders o JOIN branches b ON b.id = o.branch_id JOIN kt ON kt.kind = b.business_type
				LEFT JOIN community_profiles cp ON cp.customer_id = o.customer_id
			WHERE o.completed_at > $1 AND o.completed_at <= $2 AND o.customer_id IS NOT NULL AND coalesce(cp.reco_orders, true)
			ORDER BY o.completed_at, o.id`, from, to, kinds, kindTags)
		if err != nil {
			return err
		}
		type line struct {
			customer int64
			kind     string
			before   int
		}
		lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
			var l line
			return l, row.Scan(&l.customer, &l.kind, &l.before)
		})
		if err != nil {
			return err
		}
		for _, l := range lines {
			tag := tagOf[l.kind]
			if tag == 0 || l.before >= rr.OrderWeek {
				continue
			}
			if err := tasteRefs(ctx, tx, rr, l.customer, "tag", []int64{tag}, rr.Acts["order"], false); err != nil {
				return err
			}
			n++
		}
		_, err = tx.Exec(ctx, `UPDATE post_attribution SET taste_until = $1`, to)
		return err
	})
	return n, err
}

// tasteMerge gives what readers like of a tag or a word merged into
// another to that one. Who had a line of the one alone has it as it was; of
// who had both, the two ledgers are added as what is left of each now, and
// what they asked to see less of, in either, holds as long as the longer.
func tasteMerge(ctx context.Context, tx pgx.Tx, kind string, id, into int64) error {
	rr, err := readRecoRules(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_interests ci SET ref_id = $3 WHERE ci.kind = $1 AND ci.ref_id = $2
		AND NOT EXISTS (SELECT 1 FROM customer_interests o WHERE o.customer_id = ci.customer_id AND o.kind = $1 AND o.ref_id = $3)`, kind, id, into); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_interests ci SET
			w_long = `+fadeSQL("ci.w_long", "$4")+` + `+fadeAtSQL("o.w_long", "o.updated_at", "$4")+`,
			w_recent = `+fadeSQL("ci.w_recent", "$5")+` + `+fadeAtSQL("o.w_recent", "o.updated_at", "$5")+`,
			now_w = CASE WHEN o.now_at > coalesce(ci.now_at, '-infinity') THEN o.now_w ELSE ci.now_w END, now_at = greatest(ci.now_at, o.now_at),
			picked = ci.picked OR o.picked, muted_until = greatest(ci.muted_until, o.muted_until), fresh_until = greatest(ci.fresh_until, o.fresh_until),
			under = coalesce(ci.under, o.under), grew_at = least(ci.grew_at, o.grew_at), created_at = least(ci.created_at, o.created_at), updated_at = now()
		FROM customer_interests o WHERE ci.kind = $1 AND ci.ref_id = $3 AND o.customer_id = ci.customer_id AND o.kind = $1 AND o.ref_id = $2`,
		kind, id, into, rr.LongDays, rr.RecentDays); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM customer_interests WHERE kind = $1 AND ref_id = $2`, kind, id)
	return err
}

// ---- reading ----

// tasteLine is a line of a reader's interests as it is now: what is left
// in the two ledgers, and of this sitting.
type tasteLine struct {
	Kind         string
	Ref          int64
	Long, Recent float64
	// Now: the heaviest thing done with it in this sitting, 0–1
	Now float64
	// Muted: "少看这类内容" holds; Slow: posts of it were passed over in
	// this sitting (RC80); Rest: it rests from "换换口味" (RC83)
	Muted, Slow, Rest bool
}

// taste is what "推荐" goes by of one reader, for one batch.
type taste struct {
	// Has: there is something to go by. Without it liking is 1 for every
	// post (§8.3).
	Has bool
	// Mix: more of the city, even, or more from everywhere (RC12)
	Mix string
	// Ask: they were never asked what they like, and nothing is known (RC48)
	Ask bool
	// Tags, Kws: how strong each is, 0–1 (§8.2)
	Tags, Kws map[int64]float64
	// Top: the strongest tags, the strongest first (RC82)
	Top               []int64
	Muted, Slow, Rest map[int64]bool
	Follows, Known    map[string]bool
	// Ordered: the stores of them they ordered from; Quiet: whose posts
	// they do not want to be shown
	Ordered, Quiet     map[string]bool
	Video, Picture     bool
	longTop, recentTop float64
}

// capped is what a reader's strongest tag counts as when the others are
// measured against it (RC44): no more than TagCap of all their tags
// together, so that one tag they keep to does not make the rest nothing.
func capped(top, total, share float64) float64 {
	if share > 0 && share < 1 && top > share*total {
		return share * total
	}
	return top
}

// tasteFrom works out how strong each interest of a reader is (§8.2): what
// a tag has in the long ledger against their strongest tag's, the same in
// the recent one, and what was done with it in this sitting, by the shares
// of the three ledgers. Keywords are measured among themselves.
func (r RecoRules) tasteFrom(lines []tasteLine) *taste {
	t := &taste{Mix: "even", Tags: map[int64]float64{}, Kws: map[int64]float64{}, Muted: map[int64]bool{}, Slow: map[int64]bool{}, Rest: map[int64]bool{},
		Follows: map[string]bool{}, Known: map[string]bool{}, Ordered: map[string]bool{}, Quiet: map[string]bool{}}
	var top, sum [2][2]float64 // [tag, kw][long, recent]
	for _, l := range lines {
		k := 0
		if l.Kind == "kw" {
			k = 1
		}
		top[k][0], top[k][1] = max(top[k][0], l.Long), max(top[k][1], l.Recent)
		// a kind turned down is under nothing: it is no part of what they like
		sum[k][0] += max(l.Long, 0)
		sum[k][1] += max(l.Recent, 0)
	}
	top[0][0] = capped(top[0][0], sum[0][0], r.TagCap)
	top[0][1] = capped(top[0][1], sum[0][1], r.TagCap)
	t.longTop, t.recentTop = top[0][0], top[0][1]
	books := r.Books[0] + r.Books[1] + r.Books[2]
	if books <= 0 {
		return t
	}
	part := func(v, of float64) float64 {
		if of <= 0 || v <= 0 {
			return 0
		}
		return min(v/of, 1)
	}
	for _, l := range lines {
		k := 0
		if l.Kind == "kw" {
			k = 1
		}
		s := (r.Books[0]*part(l.Long, top[k][0]) + r.Books[1]*part(l.Recent, top[k][1]) + r.Books[2]*min(max(l.Now, 0), 1)) / books
		if k == 0 {
			if l.Muted {
				t.Muted[l.Ref] = true
			}
			if l.Slow {
				t.Slow[l.Ref] = true
			}
			if l.Rest {
				t.Rest[l.Ref] = true
			}
		}
		if s <= 0 {
			continue
		}
		t.Has = true
		if k == 0 {
			t.Tags[l.Ref] = s
		} else {
			t.Kws[l.Ref] = s
		}
	}
	for id := range t.Tags {
		if !t.Muted[id] {
			t.Top = append(t.Top, id)
		}
	}
	sort.Slice(t.Top, func(i, j int) bool {
		if t.Tags[t.Top[i]] != t.Tags[t.Top[j]] {
			return t.Tags[t.Top[i]] > t.Tags[t.Top[j]]
		}
		return t.Top[i] < t.Top[j]
	})
	return t
}

// recoTagW is a tag of a post with its share of it.
type recoTagW struct {
	ID int64
	W  float64
}

// fit is how well a post fits the reader, 0–1 (§8.2): by its tags (their
// strengths, by the tags' shares of the post), by its keywords (the one
// that fits best), and by the people alike (alike, -1 where it is not
// known). A layer the post has nothing for leaves its share to the others.
// Keywords the rules found (plus, §25.9) add to the fit and never take from
// it: they count where they say more for the post than the other layers
// do. The rules know a short list of words, so they find keywords in some
// posts and none in others, and a post about 毛肚 would else fall behind
// one that names nothing, for a reader fond of 火锅 who has not met the
// word yet. Keywords the model gave are counted as they always were.
// best is the tag that says most for it (0: none), with its strength.
func (t *taste) fit(r RecoRules, tags []recoTagW, kws []int64, plus bool, alike float64) (fit float64, best int64, strength float64) {
	var got, of float64
	if len(tags) > 0 {
		var s, w float64
		for _, x := range tags {
			w += x.W
			// a kind they asked to see less of is at its lowest (§8.3)
			if t.Muted[x.ID] {
				continue
			}
			s += t.Tags[x.ID] * x.W
			if t.Tags[x.ID] > strength {
				best, strength = x.ID, t.Tags[x.ID]
			}
		}
		if w > 0 {
			got += r.Layers[0] * s / w
			of += r.Layers[0]
		}
	}
	if alike >= 0 {
		got += r.Layers[2] * min(alike, 1)
		of += r.Layers[2]
	}
	if len(kws) > 0 {
		m := 0.0
		for _, k := range kws {
			m = max(m, t.Kws[k])
		}
		if !plus || of <= 0 || m > got/of {
			got += r.Layers[1] * m
			of += r.Layers[1]
		}
	}
	if of <= 0 {
		return 0, best, strength
	}
	return got / of, best, strength
}

// less: the post is of a kind the reader asked to see less of.
func (t *taste) less(c recoCand) bool {
	if t == nil {
		return false
	}
	for _, x := range c.Tags {
		if t.Muted[x.ID] {
			return true
		}
	}
	return false
}

// liking is the second factor of a post's score for a reader (§8.3):
// LikeBase + LikeBy × fit, more for a writer they follow (or else one they
// answered to, or a store they ordered from) and for the form they like,
// and much less for a kind they asked to see less of. 1 for a reader
// nothing is known of (but for what they asked to see less of).
func (t *taste) liking(r RecoRules, c recoCand) float64 {
	if t == nil {
		return 1
	}
	l := 1.0
	if t.Has {
		fit, _, _ := t.fit(r, c.Tags, c.Kws, c.KwPlus, c.alike())
		l = r.LikeBase + r.LikeBy*fit
		switch {
		case c.Src == "follow" || t.Follows[c.Who]:
			l += r.FollowAdd
		case t.Known[c.Who]:
			l += r.KnownAdd
		}
		if c.Video && t.Video || !c.Video && t.Picture {
			l += r.FormAdd
		}
	}
	// what they asked to see less of holds for a reader nothing else is
	// known of as well
	if t.less(c) {
		l *= r.MutedBy
	}
	// posts of its kind were passed over in this sitting (RC80)
	if len(c.Tags) > 0 && t.Slow[c.Tags[0].ID] {
		l *= r.SkipBy
	}
	return max(l, recoLikeLeast)
}

// recoLikeLeast: the least a post is liked, where the rules make it nothing
// (a MutedBy, a SkipBy or a LikeBase of 0): it stands behind all the
// others, and is not taken for one whose liking was not worked out, which
// counts as 1 (RecoRules.score)
const recoLikeLeast = 0.001

// fitOf is fit of a candidate; nothing of a reader nothing is known of.
func (t *taste) fitOf(r RecoRules, c recoCand) (fit float64, best int64, strength float64) {
	if t == nil || !t.Has {
		return 0, 0, 0
	}
	return t.fit(r, c.Tags, c.Kws, c.KwPlus, c.alike())
}

// forReader are the rules as a reader's own choice has them (RC12): the
// city's share of any six and the distance factor, for one who asked for
// more of the city or more from everywhere.
func (r RecoRules) forReader(t *taste) RecoRules {
	if t == nil {
		return r
	}
	switch t.Mix {
	case "local":
		r.LocalOf6, r.Dist = r.LocalOf6Local, r.DistLocal
	case "wide":
		r.LocalOf6, r.Dist = r.LocalOf6Wide, r.DistWide
	}
	return r
}

// tasteFreshShown notes that "换换口味" showed a post of the tag: FreshRun
// times in a row with none opened in between, and the tag rests from it
// for FreshDays (RC83). Another tag shown there ends the run.
func tasteFreshShown(ctx context.Context, q Querier, rr RecoRules, customerID, tagID int64) error {
	if customerID <= 0 || tagID <= 0 {
		return nil
	}
	if _, err := q.Exec(ctx, `INSERT INTO customer_interests AS ci (customer_id, kind, ref_id, fresh_run, fresh_until)
		VALUES ($1, 'tag', $2, CASE WHEN $3::int <= 1 THEN 0 ELSE 1 END, CASE WHEN $3::int <= 1 THEN now() + make_interval(days => $4::int) END)
		ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET
			fresh_run = CASE WHEN ci.fresh_run + 1 >= $3::int THEN 0 ELSE ci.fresh_run + 1 END,
			fresh_until = CASE WHEN ci.fresh_run + 1 >= $3::int THEN now() + make_interval(days => $4::int) ELSE ci.fresh_until END`,
		customerID, tagID, max(rr.FreshRun, 1), rr.FreshDays); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE customer_interests SET fresh_run = 0 WHERE customer_id = $1 AND kind = 'tag' AND ref_id <> $2 AND fresh_run > 0`, customerID, tagID)
	return err
}

// outside says a post is of a kind the reader has shown no interest in:
// what "换换口味" is taken from (RC63).
func (t *taste) outside(c recoCand) bool {
	if t == nil || !t.Has || len(c.Tags) == 0 {
		return false
	}
	for _, x := range c.Tags {
		if t.Tags[x.ID] > 0 || t.Muted[x.ID] || t.Rest[x.ID] {
			return false
		}
	}
	for _, k := range c.Kws {
		if t.Kws[k] > 0 {
			return false
		}
	}
	return true
}

// tasteFormShare: the form a reader likes has this much of what they did
// with posts, and they did this much at least
const (
	tasteFormShare = 0.6
	tasteFormMin   = 6
)

// tasteOf reads what is kept of a reader's liking, as it is now. authors
// are the writers ("c12", "b7") the batch is about: whom of them the reader
// follows, knows or does not want to be shown is read with it. nil for a
// reader who is not signed in; of one who switched it off, what they asked
// to see less of, and no more.
func (a *App) tasteOf(ctx context.Context, q Querier, rr RecoRules, customerID int64, authors []string) (*taste, error) {
	if customerID <= 0 {
		return nil, nil
	}
	var on, asked bool
	var mix string
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT cp.reco_on FROM community_profiles cp WHERE cp.customer_id = $1), true),
			coalesce((SELECT cp.reco_mix FROM community_profiles cp WHERE cp.customer_id = $1), 'even'),
			coalesce((SELECT cp.reco_asked_at IS NOT NULL FROM community_profiles cp WHERE cp.customer_id = $1), false)`, customerID).Scan(&on, &mix, &asked); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT ci.kind, ci.ref_id, `+fadeSQL("ci.w_long", "$2")+`, `+fadeSQL("ci.w_recent", "$3")+`,
			CASE WHEN ci.now_at > now() - make_interval(mins => $4::int) THEN ci.now_w ELSE 0 END,
			coalesce(ci.muted_until > now(), false),
			coalesce(ci.skip_at > now() - make_interval(mins => $4::int), false) AND ci.now_skips >= $5::int,
			coalesce(ci.fresh_until > now(), false)
		FROM customer_interests ci WHERE ci.customer_id = $1
			AND (ci.kind = 'kw' OR ci.ref_id IN (SELECT rt.id FROM reco_tags rt WHERE NOT rt.off))
			AND ($6 OR ci.kind = 'tag' AND ci.muted_until > now())`,
		customerID, rr.LongDays, rr.RecentDays, rr.NowMinutes, max(rr.SkipRun, 1), on)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (tasteLine, error) {
		var l tasteLine
		err := row.Scan(&l.Kind, &l.Ref, &l.Long, &l.Recent, &l.Now, &l.Muted, &l.Slow, &l.Rest)
		if !on {
			l = tasteLine{Kind: l.Kind, Ref: l.Ref, Muted: l.Muted}
		}
		return l, err
	})
	if err != nil {
		return nil, err
	}
	t := rr.tasteFrom(lines)
	t.Mix = mix
	// to be asked what they like (RC48): once, while nothing is known of them
	t.Ask = on && !asked && !t.Has
	// whom they do not want to be shown holds with the switch off as well
	rows, err = q.Query(ctx, `SELECT 'q', kind || author_id::text FROM customer_quiet_authors WHERE customer_id = $1`, customerID)
	if err != nil {
		return nil, err
	}
	marks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var m [2]string
		return m, row.Scan(&m[0], &m[1])
	})
	if err != nil {
		return nil, err
	}
	for _, m := range marks {
		t.Quiet[m[1]] = true
	}
	if !t.Has {
		return t, nil
	}
	var people, brands []int64
	for _, w := range authors {
		if len(w) < 2 {
			continue
		}
		id, err := strconv.ParseInt(w[1:], 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		if w[0] == 'c' {
			people = append(people, id)
		} else {
			brands = append(brands, id)
		}
	}
	if people == nil {
		people = []int64{}
	}
	if brands == nil {
		brands = []int64{}
	}
	rows, err = q.Query(ctx, `SELECT 'f', 'c' || f.target_id::text FROM customer_follows f WHERE f.follower_id = $1 AND f.target_id = ANY($2::bigint[])
		UNION ALL SELECT 'f', 'b' || f.brand_id::text FROM customer_favorites f WHERE f.customer_id = $1 AND f.brand_id = ANY($3::bigint[])
		UNION ALL SELECT 'k', ci.kind || ci.ref_id::text FROM customer_affinity ci WHERE ci.customer_id = $1
			AND (ci.kind = 'c' AND ci.ref_id = ANY($2::bigint[]) OR ci.kind = 'b' AND ci.ref_id = ANY($3::bigint[])) AND `+fadeSQL("ci.w", "$4")+` >= 1
		UNION ALL SELECT 'o', 'b' || b.id::text FROM unnest($3::bigint[]) b(id)
			WHERE coalesce((SELECT cp.reco_orders FROM community_profiles cp WHERE cp.customer_id = $1), true)
				AND EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = $1 AND o.brand_id = b.id AND o.completed_at IS NOT NULL)
		UNION ALL SELECT 'v', ci.ref_id::text || ':' || `+fadeSQL("ci.w", "$4")+`::text FROM customer_affinity ci WHERE ci.customer_id = $1 AND ci.kind = 'f'`,
		customerID, people, brands, rr.LongDays)
	if err != nil {
		return nil, err
	}
	marks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var m [2]string
		return m, row.Scan(&m[0], &m[1])
	})
	if err != nil {
		return nil, err
	}
	var forms [2]float64
	for _, m := range marks {
		switch m[0] {
		case "f":
			t.Follows[m[1]] = true
		case "k":
			t.Known[m[1]] = true
		case "o":
			t.Known[m[1]], t.Ordered[m[1]] = true, true
		case "v":
			if len(m[1]) > 2 {
				w, _ := strconv.ParseFloat(m[1][2:], 64)
				if m[1][0] == '1' {
					forms[1] = w
				} else {
					forms[0] = w
				}
			}
		}
	}
	if all := forms[0] + forms[1]; all >= tasteFormMin {
		t.Picture = forms[0] >= tasteFormShare*all
		t.Video = forms[1] >= tasteFormShare*all
	}
	return t, nil
}

// postFacets reads the tags (the heaviest first) and the keywords of some
// posts: what a reader's liking is measured on.
func postFacets(ctx context.Context, q Querier, ids []int64) (map[int64][]recoTagW, map[int64][]int64, error) {
	tags, kws, _, err := postFacetsBy(ctx, q, ids)
	return tags, kws, err
}

// postFacetsBy is postFacets, and which of the posts have their keywords
// from the rules and not from the model (plus, taste.fit).
func postFacetsBy(ctx context.Context, q Querier, ids []int64) (map[int64][]recoTagW, map[int64][]int64, map[int64]bool, error) {
	tags, kws, plus := map[int64][]recoTagW{}, map[int64][]int64{}, map[int64]bool{}
	if len(ids) == 0 {
		return tags, kws, plus, nil
	}
	rows, err := q.Query(ctx, `SELECT pt.post_id, pt.tag_id, pt.w FROM post_tags pt WHERE pt.post_id = ANY($1::bigint[])
		AND pt.tag_id IN (SELECT rt.id FROM reco_tags rt WHERE NOT rt.off) ORDER BY pt.post_id, pt.w DESC, pt.tag_id`, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var id int64
		var x recoTagW
		if err := rows.Scan(&id, &x.ID, &x.W); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		tags[id] = append(tags[id], x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	rows, err = q.Query(ctx, `SELECT pk.post_id, pk.kw_id, p.tagged_by <> 'ai' FROM post_keywords pk JOIN posts p ON p.id = pk.post_id
		WHERE pk.post_id = ANY($1::bigint[]) ORDER BY pk.post_id, pk.kw_id`, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var id, kw int64
		var byRule bool
		if err := rows.Scan(&id, &kw, &byRule); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		kws[id] = append(kws[id], kw)
		if byRule {
			plus[id] = true
		}
	}
	rows.Close()
	return tags, kws, plus, rows.Err()
}

// round3 is a number to three places, for what is shown.
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
