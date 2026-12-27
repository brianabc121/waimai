package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
// Who the reader is does not change the score yet: liking is 1 for
// everyone until the third batch (§8).

// the most candidates a pool takes of each kind
const (
	recoCityNew, recoCityGood = 200, 100
	recoHotMax                = 60
	recoTravelMax             = 100
	recoTrialMax              = 20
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
	OR (p.meetup_id IS NOT NULL AND EXISTS (SELECT 1 FROM meetups mu WHERE mu.id = p.meetup_id AND mu.status IN ('open', 'on') AND mu.ends_at > now() AND mu.starts_at <= now() + interval '48 hours')))`

// recoFeed is a batch of "推荐" (PlazaFeed with the tab rec): the first of a
// reading when the page has no cursor, the next of its pool otherwise. A
// pool grown old or run dry is made again, without what the reading showed.
func (a *App) recoFeed(ctx context.Context, v PostViewer, p *plazaInfo, stores []int64, rules CommunityRules, hr HeatRules, q PlazaQuery, out *PlazaPage) (*PlazaPage, error) {
	rr, err := readRecoRules(ctx, a.DB)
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
	plain := q.Topic != "" || q.Q != ""
	var picks []recoCand
	pick := func() int {
		byID := make(map[int64]recoCand, len(pool.C))
		for _, c := range pool.C {
			byID[c.ID] = c
		}
		was := make([]recoCand, 0, len(shown))
		for _, id := range shown {
			if c, ok := byID[id]; ok {
				was = append(was, c)
			}
		}
		var end int
		picks, end = recoMix(rr, pool.C, was, rr.Batch, now, recoMixOpt{FarMax: hr.FarMax, FollowMax: pool.FollowMax,
			TrialSlots: pool.TrialSlots, Plain: plain, LocalEnded: localEnd >= 0})
		// the place in this batch
		if end >= 0 {
			end -= len(was)
		}
		return end
	}
	end := -1
	if pool != nil {
		end = pick()
		if len(picks) == 0 && pool.Capped {
			// dry, and there was more to find: found again without what was shown
			before, shown, pool = append(before, shown...), nil, nil
		}
	}
	if pool == nil {
		if pool, err = a.recoFind(ctx, v, p, stores, hr, rr, q, before, now); err != nil {
			return nil, err
		}
		raw, err := json.Marshal(pool)
		if err != nil {
			return nil, err
		}
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		token = hex.EncodeToString(b)
		if before == nil {
			before = []int64{}
		}
		// the pools of hours ago go as new ones come
		if _, err := a.DB.Exec(ctx, `WITH old AS (DELETE FROM reco_pools WHERE made_at < now() - interval '6 hours')
			INSERT INTO reco_pools (token, customer_id, plaza_id, topic, q, cands, before, local_end) VALUES ($1, NULLIF($2::bigint, 0), $3, $4, $5, $6, $7, $8)`,
			token, v.CustomerID, p.ID, q.Topic, q.Q, raw, before, localEnd); err != nil {
			return nil, err
		}
		shown = nil
		end = pick()
	}
	ids := make([]int64, len(picks))
	for i, c := range picks {
		ids[i] = c.ID
	}
	if len(ids) > 0 {
		if _, err := a.DB.Exec(ctx, `UPDATE reco_pools SET shown = shown || $2::bigint[], local_end = CASE WHEN local_end < 0 THEN $3 ELSE local_end END WHERE token = $1`,
			token, ids, func() int {
				if end < 0 {
					return -1
				}
				return len(shown) + end
			}()); err != nil {
			return nil, err
		}
	}
	// the posts themselves, as they are now: one taken down since is left out
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.id = ANY($1) AND p.status = 'published' AND p.plaza = 'in' AND `+postPublicSQL, ids)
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
	for i, c := range picks {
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
		for i, c := range picks {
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
	left := len(pool.C) - len(shown) - len(picks)
	out.More = len(picks) == rr.Batch && left > 0 || pool.Capped && len(picks) > 0
	out.Cursor = token
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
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
		// a new post, else where it was found (a new post that won its place
		// by its score is its city's like any other)
		if r.Via = "rec:" + c.Src; c.Kept || c.Src == "trial" {
			r.Via = "rec:trial"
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
	out.Posts = postsOf(ps)
	return out, nil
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
	return `(p.publish_at > now() - make_interval(hours => ` + arg(rr.TrialHours) + `::int) AND p.heat_views < ` + arg(rr.TrialViews) + `::int
		AND p.ops_src IS NULL AND p.heat_gamed_at IS NULL AND p.reach_mode <> 'held'
		AND (p.customer_id IS NULL OR (SELECT count(*) FROM posts o WHERE o.customer_id = p.customer_id AND o.plaza <> '' AND o.id < p.id
			AND o.created_at >= date_trunc('day', p.created_at)) < ` + arg(rr.TrialADay) + `::int))`
}

// recoFind finds the candidates of a reader's "推荐" of a city (§9.1), leaves
// out what they have seen (RC52), what is over (RC26) and what the reading
// showed before, and says how the mixing is to treat them.
func (a *App) recoFind(ctx context.Context, v PostViewer, p *plazaInfo, stores []int64, hr HeatRules, rr RecoRules, q PlazaQuery, before []int64, now time.Time) (*recoPool, error) {
	pool := &recoPool{C: []recoCand{}, TrialSlots: 1}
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
	if v.CustomerID != 0 {
		who = "c:" + strconv.FormatInt(v.CustomerID, 10)
	}
	// what every place leaves out: what is too old to be recommended at all,
	// what is over, what the reader saw (twice, or opened) and what this
	// reading showed. Of what is over, the coupons none of which is left
	// are told of the rows found (postSpentSQL) and left out in scan.
	common := func(arg func(any) string) string {
		s := `p.publish_at > now() - interval '90 days' AND NOT ` + postClosedSQL + ` AND NOT p.id = ANY(` + arg(before) + `::bigint[])`
		if who != "" {
			s += ` AND p.id NOT IN (SELECT s.post_id FROM post_seen s WHERE s.who = ` + arg(who) + ` AND s.day > current_date - ` + arg(rr.SeenDays) + `::int
				AND s.kind IN ('view', 'open') GROUP BY s.post_id HAVING bool_or(s.kind = 'open') OR sum(s.n) >= ` + arg(rr.SeenViews) + `)`
		}
		return s
	}
	trial := func(arg func(any) string) string { return recoTrialSQL(rr, arg) }
	cols := func(arg func(any) string) string {
		return `p.id, coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), p.ops_src IS NOT NULL, coalesce(p.media->0->>'t' = 'video', false),
			coalesce((SELECT pt.tag_id FROM post_tags pt WHERE pt.post_id = p.id ORDER BY pt.w DESC, pt.tag_id LIMIT 1), 0),
			p.heat_views, p.heat_q, p.content_score, p.heat_tier, p.publish_at, p.life, p.lat, p.lng, coalesce(p.plaza_id, 0),
			coalesce((SELECT z.country_code FROM plazas z WHERE z.id = p.plaza_id), ''), ` + trial(arg) + `, ` + recoSoonSQL + `, ` + postSpentSQL
	}
	// have: where in the pool a post is, from 1; farOf: of the followed's,
	// those from past the city (followMix)
	have := map[int64]int{}
	farOf := map[int64]bool{}
	// scan takes the rows of one place, limit of them at most: full when
	// there were more, kept how many of them are left to be recommended
	scan := func(src string, rows pgx.Rows, limit int) (full bool, kept int, err error) {
		defer rows.Close()
		n := 0
		for rows.Next() {
			var c recoCand
			var spent bool
			var brandID, customerID, plazaID int64
			var views, q100, content, tier int
			var at time.Time
			var lat, lng *float64
			var country string
			if err := rows.Scan(&c.ID, &brandID, &customerID, &c.Ops, &c.Video, &c.Tag, &views, &q100, &content, &tier, &at, &c.Life, &lat, &lng,
				&plazaID, &country, &c.Trial, &c.Soon, &spent); err != nil {
				return false, 0, err
			}
			if n++; n > limit {
				full = true
				break
			}
			if spent {
				continue
			}
			kept++
			if at := have[c.ID]; at > 0 {
				// one of the city's own that the reader follows the writer
				// of: shown once, and marked as the followed's (GS41)
				if src == "follow" {
					pool.C[at-1].Src = src
				}
				continue
			}
			have[c.ID] = len(pool.C) + 1
			c.Src, c.Views, c.At = src, views, at.Unix()
			c.Who = "c" + strconv.FormatInt(customerID, 10)
			if c.Store = brandID != 0; c.Store {
				c.Who = "b" + strconv.FormatInt(brandID, 10)
			}
			c.Q = rr.quality(views, q100, content, tier, rr.PassViews)
			var pt *LatLng
			if lat != nil && lng != nil {
				pt = &LatLng{*lat, *lng}
			}
			c.Km = -1
			if pt != nil && q.At != nil {
				c.Km = float64(plazaKm(*q.At, *pt))
			}
			switch {
			case src == "city", src == "follow" && !farOf[c.ID]:
				c.Ring = "city"
			case circle:
				if c.Ring = seenScope(p, plazaID, country, pt, hr.NearKm); c.Ring == "" || c.Ring == "city" {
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
		return full, kept, rows.Err()
	}
	find := func(src string, limit int, in func(cs *plazaParts, arg func(any) string) string, order string) error {
		args := []any{p.ID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q}
		arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
		var c *plazaParts
		if cs != nil {
			c = cs.with(arg)
		}
		sel := cols(arg)
		where := plazaWhere(`(`+in(c, arg)+` AND `+common(arg)+`)`, "")
		query := `SELECT ` + sel + ` FROM posts p WHERE ` + where + ` ORDER BY ` + order + ` LIMIT ` + arg(limit+1) + ` OFFSET ` + arg(0)
		// where most of what was found is coupons none of which is left, the
		// next ones are read too: a city whose stores post a coupon a day
		// has its older posts recommended all the same
		for skip, kept := 0, 0; ; skip += limit {
			args[len(args)-1] = skip
			rows, err := a.DB.Query(ctx, query, args...)
			if err != nil {
				return err
			}
			full, n, err := scan(src, rows, limit)
			if err != nil {
				return err
			}
			if kept += n; !full {
				return nil
			}
			if kept*2 >= limit || skip >= recoSpentSkips*limit {
				pool.Capped = true
				return nil
			}
		}
	}
	// the city's own: the newest, and where there are more than those the best of two weeks
	own := func(c *plazaParts, arg func(any) string) string {
		if c == nil {
			return plazaOwnSQL
		}
		return `(` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
	}
	if err := find("city", recoCityNew, own, `p.publish_at DESC, p.id DESC`); err != nil {
		return nil, err
	}
	if pool.Capped {
		if err := find("city", recoCityGood, func(c *plazaParts, arg func(any) string) string {
			return `(` + own(c, arg) + ` AND p.publish_at > now() - interval '14 days')`
		}, `(CASE WHEN p.heat_views >= `+strconv.Itoa(rr.PassViews)+` THEN p.heat_q ELSE 100 END) DESC, p.heat DESC, p.id DESC`); err != nil {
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
	// what the accounts the reader follows wrote lately, wherever they are
	// (FOLLOW_DESIGN GS39): not under a topic or words looked for
	if v.CustomerID != 0 && !plain {
		mix, mixMax, err := a.followMix(ctx, v.CustomerID, p, stores)
		if err != nil {
			return nil, err
		}
		if len(mix) > 0 && mixMax > 0 {
			pool.FollowMax = mixMax
			ids := make([]int64, len(mix))
			for i, m := range mix {
				ids[i] = m.ID
				farOf[m.ID] = m.far
			}
			args := []any{ids}
			arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
			sel := cols(arg)
			rows, err := a.DB.Query(ctx, `SELECT `+sel+` FROM posts p WHERE p.id = ANY($1) AND `+common(arg)+` ORDER BY array_position($1::bigint[], p.id)`, args...)
			if err != nil {
				return nil, err
			}
			if _, _, err := scan("follow", rows, len(ids)); err != nil {
				return nil, err
			}
		}
	}
	// from past the circle: only in a city with a middle that takes what is
	// from afar (RC17)
	if circle && p.HeatIn {
		// hot enough to be read here (§7.4)
		if err := find("hot", recoHotMax, func(c *plazaParts, arg func(any) string) string {
			return `(` + c.reached() + ` AND NOT (` + c.inCircle() + ` AND ` + c.home() + `) AND ` + c.who() + `)`
		}, `p.heat DESC, p.id DESC`); err != nil {
			return nil, err
		}
		passed := func(arg func(any) string) string {
			return `(p.heat_views >= ` + arg(rr.PassViews) + `::int AND p.heat_q >= ` + arg(int(rr.PassQ*100)) + `::int)`
		}
		// of the country, of use anywhere in it, and no worse than its kind
		// where it was tried (RC4, RC8)
		if err := find("country", recoTravelMax, func(c *plazaParts, arg func(any) string) string {
			return `(p.travel IN ('country', 'any') AND ` + passed(arg) + ` AND ` + recoTravelOutSQL + ` AND p.lat IS NOT NULL AND NOT ` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
		}, `p.heat_q DESC, p.heat DESC, p.id DESC`); err != nil {
			return nil, err
		}
		// of other countries, of use anywhere, in a language the reader reads
		if cs.abroadOK {
			if err := find("world", recoTravelMax, func(c *plazaParts, arg func(any) string) string {
				return `(p.travel = 'any' AND ` + passed(arg) + ` AND ` + recoTravelOutSQL + ` AND ` + c.abroad() + ` AND ` + c.who() + `)`
			}, `p.heat_q DESC, p.heat DESC, p.id DESC`); err != nil {
				return nil, err
			}
		}
		// new posts that may travel and found too few readers at home in
		// their first hours: tried in the whole country, in the places kept
		// for new posts (RC29)
		if !plain {
			if err := find("trial", recoTrialMax, func(c *plazaParts, arg func(any) string) string {
				return `(p.travel IN ('country', 'any') AND ` + trial(arg) + ` AND p.publish_at < now() - make_interval(hours => ` + arg(rr.TrialWiden) + `::int)
					AND ` + recoTravelOutSQL + ` AND p.lat IS NOT NULL AND NOT ` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
			}, `p.heat_views, p.id DESC`); err != nil {
				return nil, err
			}
		}
	}
	return pool, nil
}
