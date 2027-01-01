package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// "推荐" of a city's plaza (docs/PLAZA_RECO_DESIGN.md §5, §9): what a reader
// is shown is found in several places (the city's own posts, those of the
// accounts they follow, what is hot from afar, what may travel by what it
// is, new posts that still look for their first readers), what they have
// seen is left out, each is given a score and the list is mixed by rules,
// ten at a time. What was found is kept for the reader half an hour (the
// pool), so the next ten do not move under them when new posts come in.
//
// Who the reader is changes the score (§8): what is kept of their liking
// (reco_taste.go) is read anew for every batch, so that what they did with
// the last ten already counts for the next (RC65, RC78).

// the most candidates a pool takes of the city's own, as the rules begin
// (RecoRules.Take): its newest, and the best of two weeks where there are
// more than those. Variables, for the tests of a city with more than these
var recoCityNew, recoCityGood = 200, 100

const (
	// the most a pool takes of each other place, as the rules begin
	recoHotMax    = 60
	recoTravelMax = 100
	recoTrialMax  = 20
	// where most of so many found turn out to be coupons none of which is
	// left, the next so many are read, this many times at most
	recoSpentSkips = 4
)

// recoPool is what was found for a reader (reco_pools.cands).
type recoPool struct {
	// Capped: one of the places had more than was taken: when the pool runs
	// dry there may be more to find
	Capped bool `json:"capped,omitempty"`
	// FollowMax, TrialSlots: as the mixing is told (recoMixOpt)
	FollowMax  int        `json:"fm,omitempty"`
	TrialSlots int        `json:"ts,omitempty"`
	C          []recoCand `json:"c"`
	// Seeds: the posts the reader did something with that what is like
	// them was looked for already, for this pool (RC79)
	Seeds []int64 `json:"sd,omitempty"`
	// for the reader's next opening of the page to go on with (reco_again.go):
	// when all of it was found, how many there were, in which languages, and
	// by what (recoRun.key)
	Found int64    `json:"f,omitempty"`
	Had   int      `json:"h,omitempty"`
	Langs []string `json:"l,omitempty"`
	Key   string   `json:"k,omitempty"`
}

// recoAmong is a few posts to be looked for among, for a pool: those of
// them the reader may be shown in this city join it, each as what it is
// there (the city's own, hot from afar, one that may travel).
type recoAmong struct {
	IDs []int64
	// By: what they are in the pool for ("like", "alike": recoCand.By);
	// Seed: the post they are like, 0 none
	By   string
	Seed int64
}

// recoTravelOutSQL: a post (p) that may be shown past its city by what it
// is: not one the platform holds or keeps in its city, nor one whose heat
// was made up, nor of a writer who keeps their posts at home (RC6).
const recoTravelOutSQL = `(p.reach_mode NOT IN ('local', 'held') AND p.heat_gamed_at IS NULL AND p.ops_src IS NULL
	AND (p.customer_id IS NULL OR p.customer_id NOT IN (SELECT cp.customer_id FROM community_profiles cp WHERE NOT cp.far_ok)))`

// recoSoonSQL: a post (p) of a group order that closes within a day, or of
// a meetup held today or tomorrow (§9.1).
const recoSoonSQL = `((p.run_id IS NOT NULL AND EXISTS (SELECT 1 FROM group_runs gr WHERE gr.id = p.run_id AND gr.status = 'open' AND gr.closes_at > now() AND gr.closes_at <= now() + interval '24 hours'))
	OR (p.gorder_id IS NOT NULL AND EXISTS (SELECT 1 FROM group_carts gc WHERE gc.id = p.gorder_id AND gc.status = 'open' AND gc.closes_at > now() AND gc.closes_at <= now() + interval '24 hours'))
	OR (p.meetup_id IS NOT NULL AND p.meetup_id IN (SELECT mu.id FROM meetups mu WHERE mu.status IN ('open', 'on') AND mu.ends_at > now() AND mu.starts_at <= now() + interval '48 hours')))`

// recoFeed is a batch of "推荐" (PlazaFeed with the tab rec): the first of a
// reading when the page has no cursor, the next of its pool otherwise. A
// pool grown old or run dry is made again, without what the reading showed.
// recoRun is a reading of "推荐" being worked on: who reads, in which city,
// by which rules, and what was found for them. What a reader is given
// (recoFeed) and what the platform is shown of it without anything being
// kept ("推荐试算", "查一查": recoDry) are worked out by the same steps.
type recoRun struct {
	a      *App
	v      PostViewer
	p      *plazaInfo
	stores []int64
	hr     HeatRules
	rr     RecoRules
	q      PlazaQuery
	now    time.Time
	// plain: under a topic or words looked for
	plain bool
	pool  *recoPool
	// shown: what the reading showed of this pool; before: of those before it
	shown, before []int64
	// localEnd: the place the city's own ran out at, -1 not yet
	localEnd int
	// seeds: the posts the reader just did something with (RC79), read once
	seeds     []recoSeed
	seedsRead bool
	// made: a reader the platform made up to try the rules on: their
	// liking is this, not what is kept of anyone
	made *taste

	// what pick answers besides the place the city's own ran out at:
	// the batch, the reader as they are now, and of the candidates which of
	// the reader's last few posts each is most alike to
	picks   []recoCand
	tst     *taste
	alikeTo map[int64]int64
	// rm: the rules as the reader's own choice has them (RC12), which the
	// batch was put in order by
	rm RecoRules
}

// chaseInto: what is like the posts the reader just did something with
// joins the pool (相关追推, RC79): what shares their keywords, what those
// who liked them liked as well, the newest of who wrote them, and the good
// ones of their tag the pool has. Looked for once for a post and a pool.
// It says whether the pool grew.
func (r *recoRun) chaseInto(ctx context.Context) (bool, error) {
	a, rr, pool := r.a, r.rr, r.pool
	if r.v.CustomerID == 0 || r.plain {
		return false, nil
	}
	if !r.seedsRead {
		var err error
		if r.seeds, err = recoSeeds(ctx, a.DB, rr, r.v.CustomerID); err != nil {
			return false, err
		}
		r.seedsRead = true
	}
	var jobs []recoAmong
	for _, sd := range r.seeds {
		if slices.Contains(pool.Seeds, sd.Post) {
			continue
		}
		ids, err := recoLike(ctx, a.DB, sd.Post, rr.ChaseFind)
		if err != nil {
			return false, err
		}
		jobs = append(jobs, recoAmong{IDs: ids, By: "like", Seed: sd.Post})
		pool.Seeds = append(pool.Seeds, sd.Post)
	}
	if len(jobs) == 0 {
		return false, nil
	}
	not := append(append([]int64{}, r.before...), r.shown...)
	if _, err := a.recoFind(ctx, r.v, r.p, r.stores, r.hr, rr, r.q, not, r.now, pool, jobs); err != nil {
		return false, err
	}
	for _, job := range jobs {
		// the best of its tag, of those the pool has: up to what a post may find
		var tag int64
		if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT pt.tag_id FROM post_tags pt JOIN reco_tags rt ON rt.id = pt.tag_id AND NOT rt.off
			WHERE pt.post_id = $1 ORDER BY pt.w DESC, pt.tag_id LIMIT 1), 0)`, job.Seed).Scan(&tag); err != nil {
			return false, err
		}
		n := 0
		var same []int
		for i, c := range pool.C {
			switch {
			case c.Seed == job.Seed:
				n++
			case tag != 0 && c.Seed == 0 && c.Tag == tag && c.ID != job.Seed && c.Q >= recoChaseQ:
				same = append(same, i)
			}
		}
		sort.SliceStable(same, func(i, j int) bool { return pool.C[same[i]].Q > pool.C[same[j]].Q })
		for _, i := range same {
			if n >= rr.ChaseFind {
				break
			}
			pool.C[i].Seed = job.Seed
			n++
		}
	}
	return true, nil
}

// pick takes the next batch of the pool for the reader as they are now:
// what each post of the pool is to them is worked out anew (RC65). It
// answers the place in this batch the city's own ran out at, -1 not here.
func (r *recoRun) pick(ctx context.Context) (int, error) {
	a, rr, pool, v := r.a, r.rr, r.pool, r.v
	ids := make([]int64, len(pool.C))
	var authors []string
	for i, c := range pool.C {
		ids[i] = c.ID
		if !slices.Contains(authors, c.Who) {
			authors = append(authors, c.Who)
		}
	}
	tags, kws, kwPlus, err := postFacetsBy(ctx, a.DB, ids)
	if err != nil {
		return 0, err
	}
	if r.tst = r.made; r.made == nil {
		if r.tst, err = a.tasteOf(ctx, a.DB, rr, v.CustomerID, authors); err != nil {
			return 0, err
		}
	}
	tst := r.tst
	no, err := a.recoTurnedDown(ctx, v.CustomerID, ids)
	if err != nil {
		return 0, err
	}
	rm := rr.forReader(tst)
	r.rm = rm
	opt := recoMixOpt{FarMax: r.hr.FarMax, FollowMax: pool.FollowMax, TrialSlots: pool.TrialSlots, Plain: r.plain, LocalEnded: r.localEnd >= 0}
	// how alike each is to the reader's last few posts (§8.2, RC81)
	alike := map[int64]float64{}
	r.alikeTo = nil
	if tst != nil && tst.Has {
		opt.FreshSlots, opt.FreshQ = rr.FreshSlots, rr.FreshQ
		opt.TopTags = tst.Top[:min(len(tst.Top), max(rr.TopTags, 0))]
		recent, err := recoRecent(ctx, a.DB, rr, v.CustomerID)
		if err != nil {
			return 0, err
		}
		if alike, r.alikeTo, err = recoAlike(ctx, a.DB, recent, ids); err != nil {
			return 0, err
		}
	}
	if len(r.seeds) > 0 && !r.plain {
		opt.ChaseSlots, opt.Chase = rr.ChaseSlots, map[int64]int{}
		for _, sd := range r.seeds {
			opt.Chase[sd.Post] = sd.Left
		}
	}
	byID := make(map[int64]recoCand, len(pool.C))
	cands := make([]recoCand, 0, len(pool.C))
	for _, c := range pool.C {
		c.Tags, c.Kws, c.KwPlus = tags[c.ID], kws[c.ID], kwPlus[c.ID]
		c.Alike, c.Known = alike[c.ID]
		c.Like = tst.liking(rr, c)
		c.Out = tst.outside(c)
		c.Less = tst.less(c)
		byID[c.ID] = c
		// what they turned down since the pool was made, and whose posts
		// they do not want to be shown (RC54)
		if no[c.ID] || tst != nil && tst.Quiet[c.Who] {
			continue
		}
		cands = append(cands, c)
	}
	was := make([]recoCand, 0, len(r.shown))
	for _, id := range r.shown {
		if c, ok := byID[id]; ok {
			was = append(was, c)
		}
	}
	var end int
	r.picks, end = recoMix(rm, cands, was, rr.Batch*r.q.sets(), r.now, opt)
	// the place in this batch
	if end >= 0 {
		end -= len(was)
	}
	return end, nil
}

func (a *App) recoFeed(ctx context.Context, v PostViewer, p *plazaInfo, stores []int64, rules CommunityRules, hr HeatRules, q PlazaQuery, out *PlazaPage) (*PlazaPage, error) {
	rr, err := a.recoRules(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var pool *recoPool
	var shown, before []int64
	localEnd := -1
	token := ""
	if q.Cursor != "" {
		var raw []byte
		var customerID, plazaID int64
		var madeAt time.Time
		var topic, words string
		err := a.DB.QueryRow(ctx, `SELECT coalesce(customer_id, 0), plaza_id, made_at, topic, q, cands, shown, before, local_end FROM reco_pools WHERE token = $1`,
			q.Cursor).Scan(&customerID, &plazaID, &madeAt, &topic, &words, &raw, &shown, &before, &localEnd)
		switch {
		case isNoRows(err):
			// thrown away: the reading starts again
		case err != nil:
			return nil, err
		case customerID != v.CustomerID || plazaID != p.ID || topic != q.Topic || words != q.Q:
			// another reader's, or another list: not this one's to go on with
			shown, before, localEnd = nil, nil, -1
		case now.Sub(madeAt) > time.Duration(rr.PoolMinutes)*time.Minute:
			before, shown = append(before, shown...), nil
		default:
			pool = &recoPool{}
			if err := json.Unmarshal(raw, pool); err != nil {
				return nil, err
			}
			token = q.Cursor
		}
	}
	run := &recoRun{a: a, v: v, p: p, stores: stores, hr: hr, rr: rr, q: q, now: now, plain: q.Topic != "" || q.Q != "",
		pool: pool, shown: shown, before: before, localEnd: localEnd}
	plain := run.plain
	end := -1
	if run.pool != nil {
		grew, err := run.chaseInto(ctx)
		if err != nil {
			return nil, err
		}
		if grew {
			raw, err := json.Marshal(run.pool)
			if err != nil {
				return nil, err
			}
			if _, err := a.DB.Exec(ctx, `UPDATE reco_pools SET cands = $2 WHERE token = $1`, token, raw); err != nil {
				return nil, err
			}
		}
		if end, err = run.pick(ctx); err != nil {
			return nil, err
		}
		if len(run.picks) == 0 && run.pool.Capped {
			// dry, and there was more to find: found again without what was shown
			run.before, run.shown, run.pool = append(run.before, run.shown...), nil, nil
		}
	}
	if run.pool == nil {
		key := ""
		if q.Cursor == "" {
			// opened again: with what was found last time, where it will do
			key = run.key()
			if err := run.goOn(ctx, key); err != nil {
				return nil, err
			}
		}
		if run.pool == nil {
			if run.pool, err = a.recoFind(ctx, v, p, stores, hr, rr, q, run.before, now, nil, nil); err != nil {
				return nil, err
			}
		}
		run.shown = nil
		if _, err := run.chaseInto(ctx); err != nil {
			return nil, err
		}
		run.pool.Key = key
		raw, err := json.Marshal(run.pool)
		if err != nil {
			return nil, err
		}
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		token = hex.EncodeToString(b)
		if run.before == nil {
			run.before = []int64{}
		}
		// the pools of hours ago go as new ones come (one a reader may still
		// be reading on with does not)
		if _, err := a.DB.Exec(ctx, `WITH old AS (DELETE FROM reco_pools WHERE made_at < now() - make_interval(mins => greatest(360, $9::int)))
			INSERT INTO reco_pools (token, customer_id, plaza_id, topic, q, cands, before, local_end) VALUES ($1, NULLIF($2::bigint, 0), $3, $4, $5, $6, $7, $8)`,
			token, v.CustomerID, p.ID, q.Topic, q.Q, raw, run.before, run.localEnd, rr.PoolMinutes); err != nil {
			return nil, err
		}
		run.shown = nil
		if end, err = run.pick(ctx); err != nil {
			return nil, err
		}
	}
	ids := make([]int64, len(run.picks))
	for i, c := range run.picks {
		ids[i] = c.ID
	}
	if len(ids) > 0 {
		if _, err := a.DB.Exec(ctx, `UPDATE reco_pools SET shown = shown || $2::bigint[], local_end = CASE WHEN local_end < 0 THEN $3 ELSE local_end END WHERE token = $1`,
			token, ids, func() int {
				if end < 0 {
					return -1
				}
				return len(run.shown) + end
			}()); err != nil {
			return nil, err
		}
	}
	// what the posts the reader just did something with brought: each may
	// bring so many and no more (RC79), and what comes of these is counted
	// against it (RC80)
	for _, c := range run.picks {
		if !c.Chased {
			continue
		}
		if _, err := a.DB.Exec(ctx, `UPDATE customer_recent_acts SET brought = array_append(brought, $3::bigint)
			WHERE customer_id = $1 AND post_id = $2 AND NOT $3::bigint = ANY(brought)`, v.CustomerID, c.Seed, c.ID); err != nil {
			return nil, err
		}
	}
	// the posts themselves, as they are now: one taken down, kept out of
	// "推荐", or of someone blocked or a store hidden since the pool was made
	// is left out (review bea0966 B55a-1: it was shown for as long as the pool lasted)
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE `+plazaWhere(`p.id = ANY($7::bigint[]) AND p.reco_off_at IS NULL`, ``),
		p.ID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q, ids)
	if err != nil {
		return nil, err
	}
	got, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	rowOf := make(map[int64]*postRow, len(got))
	for _, r := range got {
		rowOf[r.ID] = r
	}
	var ps []*postRow
	// the reader's own that wait for their video or to be checked lead the
	// first batch of a reading: shown to them alone
	if q.Cursor == "" && v.CustomerID != 0 {
		args := []any{p.ID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q}
		rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE `+plazaWhere(`false`, plazaMineSQL)+` ORDER BY p.publish_at DESC, p.id DESC LIMIT 10`, args...)
		if err != nil {
			return nil, err
		}
		if ps, err = pgx.CollectRows(rows, scanPost); err != nil {
			return nil, err
		}
	}
	lead := len(ps)
	cand := map[int64]recoCand{}
	for i, c := range run.picks {
		r, ok := rowOf[c.ID]
		if !ok {
			continue
		}
		if i == end {
			at := len(ps)
			out.LocalEnd = &at
		}
		cand[c.ID] = c
		// from past the circle because it is hot, or because the reader
		// follows who wrote it: marked as before (hr.mark below)
		r.far = !c.local() && (c.Src == "hot" || c.Src == "follow")
		r.mix = c.Src == "follow"
		ps = append(ps, r)
	}
	// the city's own ran out before a post that is gone since: before the next
	if end >= 0 && out.LocalEnd == nil && len(ps) > lead {
		at := len(ps)
		for i, c := range run.picks {
			if i >= end {
				if j := indexOfPost(ps, c.ID); j >= 0 {
					at = j
					break
				}
			}
		}
		if at < len(ps) {
			out.LocalEnd = &at
		}
	}
	left := len(run.pool.C) - len(run.shown) - len(run.picks)
	out.More = len(run.picks) == rr.Batch*q.sets() && left > 0 || run.pool.Capped && len(run.picks) > 0
	out.Cursor = token
	out.Pick = q.Cursor == "" && !plain && run.tst != nil && run.tst.Ask
	if err := a.dressAs(ctx, v, ps, postDress{Card: !q.Full}); err != nil {
		return nil, err
	}
	var fresh []recoCand
	for _, r := range ps {
		r.Area = r.area
		c, picked := cand[r.ID]
		outside := picked && !c.local()
		from := q.At
		if from == nil && outside {
			from = p.Center
		}
		if from != nil && r.lat != nil && r.lng != nil {
			km := plazaKm(*from, LatLng{*r.lat, *r.lng})
			r.Km = &km
		}
		r.placeOff(outside)
		hr.mark(r, false)
		if !picked {
			continue
		}
		// how it came here, for the platform's board: in the place kept for
		// a new post or for "换换口味", else where it was found (a new post
		// that won its place by its score is its city's like any other)
		// like a post the reader just did something with; found by who
		// liked the reader's last few posts
		r.Via = "rec:" + c.via()
		// the one thing its card says of why (RC67)
		switch _, best, strength := run.tst.fitOf(rr, c); {
		case c.Chased:
			// "和你刚赞的相似": or kept, or read
			r.Reason, r.ReasonTag = "like", "read"
			for _, sd := range run.seeds {
				if sd.Post == c.Seed && (sd.Act == "like" || sd.Act == "save") {
					r.ReasonTag = sd.Act
				}
			}
		case c.Fresh:
			r.Reason = "fresh"
			fresh = append(fresh, c)
		case run.tst == nil || !run.tst.Has:
		case c.Store && run.tst.Ordered[c.Who]:
			r.Reason = "store"
		case best != 0 && strength >= recoReasonMin:
			r.Reason, r.ReasonTag = "tag", strconv.FormatInt(best, 10)
		case c.Known && c.Alike >= rr.AlikeSay && run.alikeTo[c.ID] != 0:
			// "喜欢「…」的人也在看": named below
			r.Reason, r.ReasonTag = "alike", strconv.FormatInt(run.alikeTo[c.ID], 10)
		}
		// what a search found is not what "推荐" chose to show
		if q.Q != "" {
			r.Via = ""
		}
		if outside {
			r.Ring = c.Ring
			if c.Src == "country" || c.Src == "world" || c.Src == "trial" {
				// there by what it is, not by its heat (§6.2)
				r.Why = "travel"
			}
		}
	}
	// the tags the cards name, in the reader's language; and what those
	// who liked a post of the reader's last are said to like: its most used
	// keyword, or else its tag
	if slices.ContainsFunc(ps, func(r *postRow) bool { return r.Reason == "tag" || r.Reason == "alike" }) {
		tags, err := a.recoTagsOn(ctx)
		if err != nil {
			return nil, err
		}
		tagName := func(id int) string {
			if i := slices.IndexFunc(tags, func(t *RecoTag) bool { return t.ID == id }); i >= 0 {
				return tags[i].name(q.Lang)
			}
			return ""
		}
		var liked []int64
		for _, r := range ps {
			if r.Reason == "alike" {
				id, _ := strconv.ParseInt(r.ReasonTag, 10, 64)
				liked = append(liked, id)
			}
		}
		words, err := recoSayOf(ctx, a.DB, liked)
		if err != nil {
			return nil, err
		}
		kinds, _, err := postFacets(ctx, a.DB, liked)
		if err != nil {
			return nil, err
		}
		for _, r := range ps {
			name := ""
			switch id, _ := strconv.ParseInt(r.ReasonTag, 10, 64); r.Reason {
			case "tag":
				name = tagName(int(id))
			case "alike":
				if name = words[id]; name == "" && len(kinds[id]) > 0 {
					name = tagName(int(kinds[id][0].ID))
				}
			default:
				continue
			}
			if r.ReasonTag = name; name == "" {
				r.Reason = ""
			}
		}
	}
	// what "换换口味" showed: a kind shown there time after time and never
	// opened rests a while (RC83)
	for _, c := range fresh {
		if err := tasteFreshShown(ctx, a.DB, rr, v.CustomerID, c.Tag); err != nil {
			return nil, err
		}
	}
	out.Posts = postsOf(ps)
	return out, nil
}

// recoReasonMin: a card says "你常看 …" of a tag this strong in the reader's
// interests at least
const recoReasonMin = 0.5

// recoChaseQ: of the tag of a post the reader just did something with, the
// posts of this quality at least are like it (RC79: "同一个标签里质量高的")
const recoChaseQ = 1.0

// recoTurnedDown: those of the posts the reader said "不感兴趣" of.
func (a *App) recoTurnedDown(ctx context.Context, customerID int64, ids []int64) (map[int64]bool, error) {
	no := map[int64]bool{}
	if customerID <= 0 || len(ids) == 0 {
		return no, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT post_id FROM post_feedback WHERE customer_id = $1 AND post_id = ANY($2::bigint[])`, customerID, ids)
	if err != nil {
		return nil, err
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for _, id := range got {
		no[id] = true
	}
	return no, nil
}

func indexOfPost(ps []*postRow, id int64) int {
	for i, r := range ps {
		if r.ID == id {
			return i
		}
	}
	return -1
}

// recoTrialSQL says a post p is new and still short of its first readers
// (RC28, RC30): of a customer's, the first few of its day. The one place
// that says it, for "推荐" and for what its writer is told (RC73).
func recoTrialSQL(rr RecoRules, arg func(any) string) string {
	return recoTrialAmongSQL(rr, arg, "")
}

// recoTrialAmongSQL is that where p is one of the posts of ids (an argument;
// "" where they are not known): what else its writer wrote that day is then
// counted for the new ones among them alone, once, not said to be needed of
// every post there (docs/PERFORMANCE_DESIGN.md P18).
func recoTrialAmongSQL(rr RecoRules, arg func(any) string, ids string) string {
	hours, views, aDay := arg(rr.TrialHours)+`::int`, arg(rr.TrialViews)+`::int`, arg(rr.TrialADay)+`::int`
	fresh := func(p string) string {
		return p + `.publish_at > now() - make_interval(hours => ` + hours + `) AND ` + p + `.heat_views < ` + views
	}
	before := func(p string) string {
		return `(SELECT count(*) FROM posts o WHERE o.customer_id = ` + p + `.customer_id AND o.plaza <> '' AND o.id < ` + p + `.id
			AND o.created_at >= date_trunc('day', ` + p + `.created_at))`
	}
	first := before("p") + ` < ` + aDay
	if ids != "" {
		first = `p.id NOT IN (SELECT n.id FROM (SELECT * FROM posts m WHERE m.id = ANY(` + ids + `::bigint[]) AND m.customer_id IS NOT NULL
			AND ` + fresh("m") + ` OFFSET 0) n WHERE ` + before("n") + ` >= ` + aDay + `)`
	}
	return `(` + fresh("p") + ` AND p.ops_src IS NULL AND p.heat_gamed_at IS NULL AND p.reach_mode <> 'held' AND (p.customer_id IS NULL OR ` + first + `))`
}

// recoFind finds the candidates of a reader's "推荐" of a city (§9.1), leaves
// out what they have seen (RC52), what is over (RC26) and what the reading
// showed before, and says how the mixing is to treat them.
//
// With into, nothing is found anew: the posts of jobs are looked for among,
// and those the reader may be shown join that pool (what is like a post the
// reader just did something with, RC79). Those of them it has already are
// marked as like that post.
func (a *App) recoFind(ctx context.Context, v PostViewer, p *plazaInfo, stores []int64, hr HeatRules, rr RecoRules, q PlazaQuery, before []int64, now time.Time,
	into *recoPool, jobs []recoAmong) (*recoPool, error) {
	pool := &recoPool{C: []recoCand{}, TrialSlots: 1}
	// have: where in the pool a post is, from 1; farOf: of the followed's,
	// those from past the city (followMix)
	have := map[int64]int{}
	farOf := map[int64]bool{}
	if into != nil {
		pool = into
		for i, c := range pool.C {
			have[c.ID] = i + 1
		}
	}
	capped := pool.Capped
	// renew: the pool of the reader's last reading is gone on with (reco_again.go)
	renew := into != nil && len(jobs) == 0
	// among: the posts being looked for among (nil: all there are)
	var among *recoAmong
	circle := p.Center != nil
	plain := q.Topic != "" || q.Q != ""
	var cs *plazaParts
	if circle {
		var err error
		if cs, err = a.plazaClauses(ctx, p, hr, v, q.Lang, nil); err != nil {
			return nil, err
		}
	}
	if before == nil {
		before = []int64{}
	}
	who := ""
	// seenFrom: what they saw before that time is forgotten (of that day,
	// what post_seen says was counted by then)
	seenFrom := time.Unix(0, 0)
	if v.CustomerID != 0 {
		who = "c:" + strconv.FormatInt(v.CustomerID, 10)
		var reset *time.Time
		if err := a.DB.QueryRow(ctx, `SELECT (SELECT cp.reco_reset_at FROM community_profiles cp WHERE cp.customer_id = $1)`, v.CustomerID).Scan(&reset); err != nil {
			return nil, err
		}
		if reset != nil {
			seenFrom = *reset
		}
	}
	// what every place leaves out: what is too old to be recommended at all,
	// what is over, what the reader saw (twice, or opened) and what this
	// reading showed. Of what is over, the coupons none of which is left
	// are told of the rows found (postSpentSQL) and left out in scan.
	common := func(arg func(any) string) string {
		// nor what the platform keeps out of "推荐" (§12.5)
		s := `p.publish_at > now() - interval '90 days' AND p.reco_off_at IS NULL AND NOT ` + postClosedSQL + ` AND NOT p.id = ANY(` + arg(before) + `::bigint[])`
		if who != "" {
			// what they saw since they last cleared what "推荐" remembers of them (RC69)
			s += ` AND p.id NOT IN (SELECT s.post_id FROM post_seen s WHERE s.who = ` + arg(who) + ` AND s.day > current_date - ` + arg(rr.SeenDays) + `::int
				AND s.day >= ` + arg(seenFrom) + `::timestamptz::date AND s.n > s.forgot
				AND s.kind IN ('view', 'open') GROUP BY s.post_id HAVING bool_or(s.kind = 'open') OR sum(s.n - s.forgot) >= ` + arg(rr.SeenViews) + `)
				AND p.id NOT IN (SELECT fb.post_id FROM post_feedback fb WHERE fb.customer_id = ` + arg(v.CustomerID) + `)`
		}
		if among != nil {
			s += ` AND p.id = ANY(` + arg(among.IDs) + `::bigint[])`
		}
		return s
	}
	// (ids: the argument with the numbers of all the posts read, if known)
	cols := func(arg func(any) string, ids string) string {
		return `p.id, coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), p.ops_src IS NOT NULL, coalesce(p.media->0->>'t' = 'video', false),
			coalesce((SELECT pt.tag_id FROM post_tags pt WHERE pt.post_id = p.id ORDER BY pt.w DESC, pt.tag_id LIMIT 1), 0),
			p.heat_views, p.heat_q, p.content_score, p.heat_tier, p.publish_at, p.life, p.lat, p.lng, coalesce(p.plaza_id, 0),
			coalesce((SELECT z.country_code FROM plazas z WHERE z.id = p.plaza_id), ''), ` + recoTrialAmongSQL(rr, arg, ids) + `, ` + recoSoonSQL + `, ` + postSpentSQL
	}
	// found is a post one of the places has, before it is told whether it is
	// left to be recommended
	type found struct {
		recoCand
		spent                      bool
		brandID, customerID, plaza int64
		views, q100, content, tier int
		at                         time.Time
		lat, lng                   *float64
		country                    string
	}
	read := func(row pgx.CollectableRow) (f found, err error) {
		err = row.Scan(&f.ID, &f.brandID, &f.customerID, &f.Ops, &f.Video, &f.Tag, &f.views, &f.q100, &f.content, &f.tier, &f.at, &f.Life, &f.lat, &f.lng,
			&f.plaza, &f.country, &f.Trial, &f.Soon, &f.spent)
		return f, err
	}
	// scan takes what one place has, limit of them at most: full when there
	// were more, kept how many of them are left to be recommended
	scan := func(src string, list []found, limit int) (full bool, kept int) {
		if len(list) > limit {
			full, list = true, list[:limit]
		}
		for _, f := range list {
			c := f.recoCand
			if f.spent {
				continue
			}
			kept++
			if at := have[c.ID]; at > 0 {
				// one of the city's own that the reader follows the writer
				// of: shown once, and marked as the followed's (GS41)
				if src == "follow" {
					pool.C[at-1].Src = src
				}
				// like a post the reader just did something with: said of
				// one that is in the pool as it is
				if among != nil && among.Seed != 0 && pool.C[at-1].Seed == 0 {
					pool.C[at-1].Seed = among.Seed
				}
				continue
			}
			have[c.ID] = len(pool.C) + 1
			if among != nil {
				c.By, c.Seed = among.By, among.Seed
			}
			c.Src, c.Views, c.At = src, f.views, f.at.Unix()
			c.Who = "c" + strconv.FormatInt(f.customerID, 10)
			if c.Store = f.brandID != 0; c.Store {
				c.Who = "b" + strconv.FormatInt(f.brandID, 10)
			}
			c.Q = rr.quality(f.views, f.q100, f.content, f.tier, rr.PassViews)
			var pt *LatLng
			if f.lat != nil && f.lng != nil {
				pt = &LatLng{*f.lat, *f.lng}
			}
			c.Km = -1
			if pt != nil && q.At != nil {
				c.Km = float64(plazaKm(*q.At, *pt))
			}
			switch {
			case src == "city", src == "follow" && !farOf[c.ID]:
				c.Ring = "city"
			case circle:
				if c.Ring = seenScope(p, f.plaza, f.country, pt, hr.NearKm); c.Ring == "" || c.Ring == "city" {
					c.Ring = "country"
				}
			default:
				c.Ring = "country"
			}
			// a meetup of another city about to be held is no reason to hurry here
			c.Soon = c.Soon && c.local()
			// a new post's place is for those of the city, and for those
			// tried past theirs (RC28, RC29): not for one that is here by
			// its heat or by who wrote it
			c.Trial = c.Trial && !plain && (c.local() || src == "trial")
			pool.C = append(pool.C, c)
		}
		return full, kept
	}
	first := func() sqlArgs { return sqlArgs{p.ID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q} }
	// known: what was asked already, of the heads of all the places at once
	// (PF13); nil in a city with no middle
	var known *recoKnown[found]
	if cs != nil && recoTogether {
		known = newRecoKnown(func(ids []int64) (map[int64]found, error) {
			args := sqlArgs{}
			at := args.add(ids)
			rows, err := a.DB.Query(ctx, `SELECT `+cols(args.add, at)+` FROM `+plazaAmongSQL(at), args...)
			if err != nil {
				return nil, err
			}
			list, err := pgx.CollectRows(rows, read)
			out := make(map[int64]found, len(list))
			for _, f := range list {
				out[f.ID] = f
			}
			return out, err
		})
	}
	// look asks what a place has of all the posts there are, or (ids) of
	// these alone: n of them from skip on, in the place's order
	look := func(pl *recoPlace, ids []int64, skip, n int) ([]found, error) {
		if ids == nil && among != nil {
			ids = among.IDs
		}
		if known != nil && ids != nil && known.all(ids) {
			has := known.of(pl, ids)
			has = has[min(skip, len(has)):]
			return known.take(has[:min(n, len(has))])
		}
		args := first()
		var c *plazaParts
		if cs != nil {
			c = cs.with(args.add)
		}
		sel := cols(args.add, "")
		where := plazaWhere(`(`+pl.in(c, args.add)+` AND `+common(args.add)+`)`, "")
		from := `posts p`
		if ids != nil {
			from = plazaAmongSQL(args.add(ids))
		}
		rows, err := a.DB.Query(ctx, `SELECT `+sel+` FROM `+from+` WHERE `+where+` ORDER BY `+pl.order+` LIMIT `+args.add(n)+` OFFSET `+args.add(skip), args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, read)
	}
	// take takes the first limit of a place, page(skip, n) being n of what it
	// has from skip on
	take := func(src string, limit int, page func(skip, n int) ([]found, error)) error {
		// where most of what was found is coupons none of which is left, the
		// next ones are read too: a city whose stores post a coupon a day
		// has its older posts recommended all the same
		for skip, kept := 0, 0; ; skip += limit {
			list, err := page(skip, limit+1)
			if err != nil {
				return err
			}
			full, n := scan(src, list, limit)
			if kept += n; !full {
				return nil
			}
			if kept*2 >= limit || skip >= recoSpentSkips*limit {
				pool.Capped = true
				return nil
			}
		}
	}
	// leads: the heads of the places past the circle, where they are known
	leads := &recoLeads{}
	find := func(src string, limit int, pl *recoPlace) error {
		// a place the platform takes nothing from (RC76)
		if limit <= 0 {
			return nil
		}
		ids, whole := leads.ids[pl.flag], leads.whole[pl.flag]
		return take(src, limit, func(skip, n int) ([]found, error) {
			if among == nil && ids != nil {
				list, err := look(pl, ids, skip, n)
				if err != nil || whole || len(list) == n {
					return list, err
				}
				// few of them are for this reader: of all there are
				ids = nil
			}
			return look(pl, nil, skip, n)
		})
	}
	// the city's own: the newest, and where there are more than those the best of two weeks
	own := func(c *plazaParts, arg func(any) string) string {
		if c == nil {
			return plazaOwnSQL
		}
		return `(` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
	}
	newestOwn := &recoPlace{flag: recoAtCity, in: own, order: `p.publish_at DESC, p.id DESC`, cmp: newestFact}
	goodOwn := &recoPlace{flag: recoAtGood, in: func(c *plazaParts, arg func(any) string) string {
		return `(` + own(c, arg) + ` AND p.publish_at > now() - interval '` + plazaGoodDays + ` days')`
	}, order: plazaGoodOrder(strconv.Itoa(rr.PassViews)), cmp: goodFact}
	// outside: what is from past the circle, only in a city with a middle
	// that takes what is from afar (RC17)
	passed := func(arg func(any) string) string {
		return `(p.heat_views >= ` + arg(rr.PassViews) + `::int AND p.heat_q >= ` + arg(int(rr.PassQ*100)) + `::int)`
	}
	const best = `p.heat_q DESC, p.heat DESC, p.id DESC`
	// hot enough to be read here (§7.4)
	hotFar := &recoPlace{flag: recoAtHot, in: func(c *plazaParts, arg func(any) string) string {
		return `(` + c.reached() + ` AND NOT (` + c.inCircle() + ` AND ` + c.home() + `) AND ` + c.who() + `)`
	}, order: `p.heat DESC, p.id DESC`, cmp: hotFact}
	// of the country, of use anywhere in it, and no worse than its kind
	// where it was tried (RC4, RC8)
	ofCountry := &recoPlace{flag: recoAtCountry, in: func(c *plazaParts, arg func(any) string) string {
		return `(p.travel IN ('country', 'any') AND ` + passed(arg) + ` AND ` + recoTravelOutSQL + ` AND p.lat IS NOT NULL AND NOT ` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
	}, order: best, cmp: bestFact}
	// of other countries, of use anywhere, in a language the reader reads
	ofWorld := &recoPlace{flag: recoAtWorld, in: func(c *plazaParts, arg func(any) string) string {
		return `(p.travel = 'any' AND ` + passed(arg) + ` AND ` + recoTravelOutSQL + ` AND ` + c.abroad() + ` AND ` + c.who() + `)`
	}, order: best, cmp: bestFact}
	// new posts that may travel and found too few readers at home in their
	// first hours: tried in the whole country, in the places kept for new
	// posts (RC29)
	onTrial := &recoPlace{flag: recoAtTrial, in: func(c *plazaParts, arg func(any) string) string {
		these := ""
		if c.trial != "" {
			these = `p.id = ANY(` + c.trial + `::bigint[]) AND `
		}
		return `(p.travel IN ('country', 'any') AND ` + these + recoTrialAmongSQL(rr, arg, c.trial) + ` AND p.publish_at < now() - make_interval(hours => ` + arg(rr.TrialWiden) + `::int)
			AND ` + recoTravelOutSQL + ` AND p.lat IS NOT NULL AND NOT ` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
	}, order: `p.heat_views, p.id DESC`, cmp: freshFact}
	outside := func(limitOf func(int) int) error {
		if !circle || !p.HeatIn {
			return nil
		}
		if err := find("hot", limitOf(rr.Take["hot"]), hotFar); err != nil {
			return err
		}
		if err := find("country", limitOf(rr.Take["country"]), ofCountry); err != nil {
			return err
		}
		if cs.abroadOK {
			return find("world", limitOf(rr.Take["world"]), ofWorld)
		}
		return nil
	}
	// ask asks of posts of any place at once, and reads those the places
	// will want: so many at the head of each
	// (alike: of posts like some the reader liked; follows: the followed's)
	// more: asked of alone, whether they may still be shown
	ask := func(heads map[*recoPlace][]int64, alike, follows []int64, more ...int64) error {
		if known == nil {
			return nil
		}
		ids := append(append(slices.Clone(alike), follows...), more...)
		for _, l := range heads {
			ids = append(ids, l...)
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		if len(ids) == 0 {
			return nil
		}
		if err := known.ask(ctx, a.DB, cs, first(), common, [recoPlaces]*recoPlace{newestOwn, goodOwn, hotFar, ofCountry, ofWorld, onTrial}, rr.PassViews, ids, heads[onTrial]); err != nil {
			return err
		}
		wanted := slices.DeleteFunc(slices.Clone(alike), func(id int64) bool {
			f := known.facts[id]
			return f == nil || !slices.Contains(f.in[:], true)
		})
		wanted = append(wanted, slices.DeleteFunc(slices.Clone(follows), func(id int64) bool { return known.facts[id] == nil })...)
		n := map[*recoPlace]int{newestOwn: rr.Take["city"], goodOwn: rr.Take["good"], hotFar: rr.Take["hot"], ofCountry: rr.Take["country"], ofWorld: rr.Take["world"], onTrial: rr.Take["trial"]}
		for pl, l := range heads {
			if n[pl] > 0 {
				has := known.of(pl, l)
				wanted = append(wanted, has[:min(len(has), n[pl]+1)]...)
			}
		}
		slices.Sort(wanted)
		_, err := known.take(slices.Compact(wanted))
		return err
	}
	// the posts of a job: those of them that are the city's own, hot from
	// afar or may travel here, each as what it is
	lookAmong := func(job recoAmong) error {
		if len(job.IDs) == 0 {
			return nil
		}
		among = &job
		defer func() { among = nil }()
		// all of them, of a place anything is taken from
		all := func(n int) int {
			if n <= 0 {
				return 0
			}
			return len(job.IDs)
		}
		if err := find("city", all(rr.Take["city"]), newestOwn); err != nil {
			return err
		}
		return outside(all)
	}
	if into != nil && !renew {
		var ids []int64
		for _, job := range jobs {
			ids = append(ids, job.IDs...)
		}
		if err := ask(nil, ids, nil); err != nil {
			return nil, err
		}
		for _, job := range jobs {
			if err := lookAmong(job); err != nil {
				return nil, err
			}
		}
		// a few posts looked for among say nothing of whether there is more to find
		pool.Capped = capped
		return pool, nil
	}
	// what the accounts the reader follows wrote lately, wherever they are
	// (FOLLOW_DESIGN GS39), and what those who liked the reader's last few
	// posts liked as well (the ninth place, RC81): not under a topic or words
	// looked for
	var follows, alike []int64
	if v.CustomerID != 0 && !plain {
		mix, mixMax, err := a.followMix(ctx, v.CustomerID, p, stores)
		if err != nil {
			return nil, err
		}
		if len(mix) > 0 && mixMax > 0 {
			pool.FollowMax = mixMax
			for _, m := range mix {
				follows = append(follows, m.ID)
				farOf[m.ID] = m.far
			}
		}
	}
	// followed finds of them what is in the plaza: what a store wrote for its
	// own page alone, or that waits to be let in, is read on "关注". It would
	// take a place here and not be shown (review bea0966 B55a-3)
	followed := func() error {
		if len(follows) == 0 {
			return nil
		}
		var list []found
		var err error
		if known != nil && known.all(follows) {
			list, err = known.take(slices.DeleteFunc(slices.Clone(follows), func(id int64) bool { return known.facts[id] == nil }))
		} else {
			args := append(first(), follows)
			var rows pgx.Rows
			if rows, err = a.DB.Query(ctx, `SELECT `+cols(args.add, "$7")+` FROM posts p WHERE `+plazaWhere(`p.id = ANY($7::bigint[]) AND `+common(args.add), ``)+`
				ORDER BY array_position($7::bigint[], p.id)`, args...); err == nil {
				list, err = pgx.CollectRows(rows, read)
			}
		}
		if err != nil {
			return err
		}
		scan("follow", list, len(follows))
		return nil
	}
	if renew {
		if known == nil || !slices.Equal(pool.Langs, cs.langs) {
			return nil, nil
		}
		// what went out in the city since (a minute before: the clocks of the
		// two machines, and what was being written then)
		newest := &plazaNewest{q: a.DB, p: p, since: time.Unix(pool.Found, 0).Add(-time.Minute)}
		if err := newest.read(ctx); err != nil || !newest.ended {
			return nil, err
		}
		var was []int64
		if v.CustomerID != 0 {
			if len(follows) == 0 {
				pool.FollowMax = 0
			}
			for _, c := range pool.C {
				was = append(was, c.ID)
			}
		}
		if err := ask(map[*recoPlace][]int64{newestOwn: newest.first}, nil, follows, was...); err != nil {
			return nil, err
		}
		if v.CustomerID != 0 {
			// the last of its coupons taken since (review 1184f67 B59-4):
			// asked of those with nothing but coupons
			spent := map[int64]bool{}
			if err := rowsEach(ctx, a.DB, `SELECT p.id FROM posts p WHERE p.id = ANY($1) AND `+postSpentSQL, []any{was}, func(r pgx.Rows) error {
				var id int64
				err := r.Scan(&id)
				spent[id] = true
				return err
			}); err != nil {
				return nil, err
			}
			pool.C = slices.DeleteFunc(pool.C, func(c recoCand) bool {
				// seen since, or gone; or of someone past the city who is no longer followed
				return known.facts[c.ID] == nil || spent[c.ID] || c.Src == "follow" && !c.local() && !slices.Contains(follows, c.ID)
			})
			// little of it is left
			if len(pool.C)*2 < pool.Had || len(pool.C) < 2*rr.Batch {
				return nil, nil
			}
			clear(have)
			for i, c := range pool.C {
				have[c.ID] = i + 1
				if c.Src == "follow" {
					pool.C[i].Src = "city"
				}
			}
		}
		list, err := known.take(known.of(newestOwn, newest.first))
		if err != nil {
			return nil, err
		}
		scan("city", list, len(list))
		return pool, followed()
	}
	if v.CustomerID != 0 && !plain {
		recent, err := recoRecent(ctx, a.DB, rr, v.CustomerID)
		if err != nil {
			return nil, err
		}
		if alike, err = recoAlikeFind(ctx, a.DB, recent, rr.AlikeFind); err != nil {
			return nil, err
		}
	}
	// the newest of the city, by windows of the newest there are whoever
	// reads (PLAZA_PERF_DESIGN PF3), and the list of its good ones (PF4)
	newest := &plazaNewest{q: a.DB, p: p}
	var goods []int64
	goodsAll := false
	if circle && plazaWindows > 0 {
		if err := newest.read(ctx); err != nil {
			return nil, err
		}
		// with no more new ones than are taken, the good ones are not looked for
		if rr.Take["good"] > 0 && len(newest.first) > rr.Take["city"] {
			var err error
			if goods, goodsAll, err = plazaPicked(ctx, a.DB, "good", p); err != nil {
				return nil, err
			}
			// and what went out since the list was made; none was made yet: of all there are
			if len(goods) > 0 {
				goods = append(goods, newest.first...)
			}
		}
		if known != nil && p.HeatIn {
			var err error
			if leads, err = readRecoLeads(ctx, a.DB, cs, rr); err != nil {
				return nil, err
			}
			if plain {
				leads.ids[recoAtTrial] = nil
			}
		}
		if err := ask(map[*recoPlace][]int64{newestOwn: newest.first, goodOwn: goods, hotFar: leads.ids[recoAtHot], ofCountry: leads.ids[recoAtCountry],
			ofWorld: leads.ids[recoAtWorld], onTrial: leads.ids[recoAtTrial]}, alike, follows); err != nil {
			return nil, err
		}
	}
	if n := rr.Take["city"]; n > 0 {
		var got []found
		direct := !circle
		if err := take("city", n, func(skip, n int) ([]found, error) {
			if !direct {
				err := newest.take(ctx, skip+n-len(got), func(ids []int64, n int) ([]int64, error) {
					list, err := look(newestOwn, ids, 0, n)
					got = append(got, list...)
					out := make([]int64, len(list))
					for i, f := range list {
						out[i] = f.ID
					}
					return out, err
				})
				if err != nil && err != errPlazaWindows {
					return nil, err
				}
				direct = err != nil
			}
			if direct {
				return look(newestOwn, nil, skip, n)
			}
			return got[min(skip, len(got)):], nil
		}); err != nil {
			return nil, err
		}
	}
	if n := rr.Take["good"]; n > 0 && pool.Capped {
		if err := take("city", n, func(skip, n int) ([]found, error) {
			if len(goods) > 0 {
				list, err := look(goodOwn, goods, skip, n)
				if err != nil || goodsAll || len(list) == n {
					return list, err
				}
				// the reader has seen most of the list: of all there are
				goods = nil
			}
			return look(goodOwn, nil, skip, n)
		}); err != nil {
			return nil, err
		}
	}
	// a city with few posts of its own gives new ones two places of a batch (RC62)
	week := 0
	for _, c := range pool.C {
		if now.Unix()-c.At < 7*86400 {
			week++
		}
	}
	if !pool.Capped && week < rr.SmallCity {
		pool.TrialSlots = 2
	}
	if err := followed(); err != nil {
		return nil, err
	}
	// from past the circle: only in a city with a middle that takes what is
	// from afar (RC17)
	if err := outside(func(n int) int { return n }); err != nil {
		return nil, err
	}
	if circle && p.HeatIn && !plain {
		if err := find("trial", rr.Take["trial"], onTrial); err != nil {
			return nil, err
		}
	}
	if len(alike) > 0 {
		capped := pool.Capped
		if err := lookAmong(recoAmong{IDs: alike, By: "alike"}); err != nil {
			return nil, err
		}
		pool.Capped = capped
	}
	if pool.Found, pool.Had = now.Unix(), len(pool.C); cs != nil {
		pool.Langs = cs.langs
	}
	return pool, nil
}
