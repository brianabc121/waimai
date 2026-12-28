package app

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What posts bring (docs/FEED_PLAZA_DESIGN.md §5.3, §15): who saw a post,
// opened it or went to the store from it, once a person a day; the finished
// orders that followed within 24 hours, each given to the last post the
// customer touched before ordering from that brand. Orders are only read.

// postEventsMax is how many marks one call may carry.
const postEventsMax = 50

// postTouchHours: an order placed this long after a customer touched a post
// is the post's (§5.3).
const postTouchHours = 24

// "share" is only who passed a post on, for its heat (docs/PLAZA_HEAT_DESIGN.md
// §5.1): no number of the store's counts it.
// "read" is a careful read (认真看, docs/PLAZA_RECO_DESIGN.md §4): ten
// seconds in the post's own page, or half of its video; for its heat and
// the reader's interests, no number of the store's either.
var postEventKinds = []string{"view", "open", "enter", "share", "read"}

// seenScope says where a reader of the city z is, seen from a post: in its
// city, near it (nearKm past the city's circle at most: the heat rules'
// 周边), elsewhere in its country, or abroad (§16.1); "": not told. The
// post's own city is its city wherever its point is.
func seenScope(z *plazaInfo, postPlaza int64, postCountry string, at *LatLng, nearKm int) string {
	switch {
	case z == nil || postPlaza == 0:
		return ""
	case z.ID == postPlaza:
		return "city"
	case z.Country != postCountry:
		return "world"
	}
	if at != nil && z.Center != nil {
		switch d := circleKm(*z.Center, *at); {
		case d <= float64(z.RadiusKm):
			return "city"
		case d <= float64(z.RadiusKm+nearKm):
			return "near"
		}
	}
	return "country"
}

// postEventSources: where it happened. The plaza and a person's page are
// the plaza; a post opened from a link is neither; group is a fans' group's home
// (docs/PROFILE_MOMENTS_DESIGN.md §7); follow is the page "关注"
// (docs/FOLLOW_DESIGN.md §7), which is no city's plaza; mix is the plaza's
// "推荐" showing a post because the reader follows its writer (GS39).
var postEventSources = []string{"", "store", "plaza", "person", "detail", "group", "follow", "mix"}

// postEventVias: where in the plaza it was seen, as the list said of the card
// (FeedPost.Via): in "推荐" by how it came there, in "附近", in "热门", under a
// post as "更多推荐". For the platform's board (reco_board.go) and for what
// a store reads source by source.
var postEventVias = []string{"", "rec:city", "rec:follow", "rec:hot", "rec:country", "rec:world", "rec:trial", "rec:fresh", "rec:like", "rec:alike",
	"near", "hot", "more"}

// postSrcOf is the source a store is told a mark came from: "推荐", "附近",
// the followed's (the page "关注", or mixed into "推荐"), "热门", the store's
// own page, or anything else (a person's page, a link, a group, "更多推荐", a
// search of the plaza).
func postSrcOf(src, via string) string {
	switch {
	case src == "store":
		return "store"
	case src == "follow", src == "mix", via == "rec:follow":
		return "follow"
	case via == "near":
		return "near"
	case via == "hot", via == "rec:hot":
		return "hot"
	case strings.HasPrefix(via, "rec:"):
		return "rec"
	}
	return "other"
}

var deviceRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// PostEvent is one thing a person did with a post: saw it on the screen for
// a second (view), opened it or its pictures (open), went to the store from
// it (enter), passed it on (share), read it with care (read).
type PostEvent struct {
	ID  int64  `json:"id"`
	K   string `json:"k"`
	Src string `json:"src"`
	// Via: where in the plaza (postEventVias); "" anywhere else
	Via string `json:"via"`
}

// PostEventsIn is a batch of them, from a customer or, signed out, a device.
type PostEventsIn struct {
	Device string      `json:"device"`
	Events []PostEvent `json:"events"`
	// City: the city whose plaza the person reads (0: none): a post's
	// numbers are kept city by city too (docs/PLAZA_HEAT_DESIGN.md §8)
	City int64 `json:"city"`
}

// RecordPostEvents counts what people did with posts: each person once a
// day for each post and kind. A signed-in customer's marks also note the
// brand, for the orders that may follow. Marks of the writer on their own
// post, of posts not out, and of unknown kinds are left out without a word.
func (a *App) RecordPostEvents(ctx context.Context, customerID int64, in PostEventsIn) error {
	if len(in.Events) > postEventsMax {
		return ErrValidation("too many events")
	}
	who := ""
	switch {
	case customerID > 0:
		who = "c:" + strconv.FormatInt(customerID, 10)
	case deviceRe.MatchString(in.Device):
		who = "d:" + in.Device
	default:
		return nil
	}
	type key struct {
		id   int64
		kind string
	}
	seen := map[key]bool{}
	var ids []int64
	var evs []PostEvent
	for _, e := range in.Events {
		if e.ID <= 0 || !slices.Contains(postEventKinds, e.K) || !slices.Contains(postEventSources, e.Src) || seen[key{e.ID, e.K}] {
			continue
		}
		seen[key{e.ID, e.K}] = true
		// a place of the plaza is said of what was seen in the plaza
		if (e.Src != "plaza" && e.Src != "mix") || !slices.Contains(postEventVias, e.Via) {
			e.Via = ""
		}
		evs = append(evs, e)
		if !slices.Contains(ids, e.ID) {
			ids = append(ids, e.ID)
		}
	}
	if len(evs) == 0 {
		return nil
	}
	type postOf struct {
		brand, plaza int64
		country      string
		at           *LatLng
	}
	posts := map[int64]postOf{}
	rows, err := a.DB.Query(ctx, `SELECT p.id, coalesce(CASE WHEN p.author = 'brand' THEN p.brand_id ELSE p.tag_brand_id END, 0),
			coalesce(p.plaza_id, 0), coalesce(z.country_code, ''), p.lat, p.lng
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id
		WHERE p.id = ANY($1) AND p.status IN ('published', 'folded') AND ($2::bigint = 0 OR p.customer_id IS DISTINCT FROM $2)`, ids, customerID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var p postOf
		var lat, lng *float64
		if err := rows.Scan(&id, &p.brand, &p.plaza, &p.country, &lat, &lng); err != nil {
			rows.Close()
			return err
		}
		if lat != nil && lng != nil {
			p.at = &LatLng{*lat, *lng}
		}
		posts[id] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// the reader's city: a post's numbers city by city, and how far from the
	// post each reader was
	nearKm := defaultHeatRules().NearKm
	if in.City > 0 {
		hr, err := readHeatRules(ctx, a.DB)
		if err != nil {
			return err
		}
		nearKm = hr.NearKm
	}
	city := in.City
	var reader *plazaInfo
	if city > 0 {
		z, err := loadPlaza(ctx, a.DB, city)
		switch {
		case err == errPlazaNotFound:
			city = 0
		case err != nil:
			return err
		default:
			reader = z
		}
	}
	// what a signed-in reader did says what they like, in this very request
	// (PLAZA_RECO_DESIGN RC78): each thing once a day for a post, as it is counted
	var rr RecoRules
	if customerID > 0 {
		if rr, err = readRecoRules(ctx, a.DB); err != nil {
			return err
		}
	}
	// took: the posts of this batch the reader did more with than meet them
	took := map[int64]bool{}
	for _, e := range evs {
		if e.K != "view" {
			took[e.ID] = true
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// passed: met in "推荐" and not opened; of them chased, those there
		// for being like a post the reader just did something with; opened:
		// what they did more with than meet it
		var passed, chased, opened []int64
		for id := range took {
			opened = append(opened, id)
		}
		for _, e := range evs {
			p, ok := posts[e.ID]
			if !ok {
				continue
			}
			// mix: in the plaza's "推荐" because the reader follows who wrote it
			// (GS39): the plaza's own, and counted for the platform besides (GS84)
			plaza := e.Src == "plaza" || e.Src == "person" || e.Src == "mix"
			tag, err := tx.Exec(ctx, `INSERT INTO post_seen (post_id, kind, who, day, scope, via, city) VALUES ($1, $2, $3, current_date, $4, $5, $6) ON CONFLICT DO NOTHING`,
				e.ID, e.K, who, seenScope(reader, p.plaza, p.country, p.at, nearKm), e.Via, city)
			if err != nil {
				return err
			}
			fresh := tag.RowsAffected() == 1
			if customerID > 0 && !fresh && e.K == "open" {
				// opened again that day: once is all that counts, but for a
				// reader who had what "推荐" remembers of them cleared in
				// between, to whom it is the first time (RecoClear)
				again, err := tx.Exec(ctx, `UPDATE post_seen SET n = n + 1 WHERE post_id = $1 AND kind = 'open' AND who = $2 AND day = current_date AND forgot >= n`, e.ID, who)
				if err != nil {
					return err
				}
				fresh = again.RowsAffected() == 1
			}
			if customerID > 0 && fresh {
				switch {
				case e.K != "view":
					if err := tasteWrite(ctx, tx, rr, customerID, e.ID, e.K, rr.Acts[e.K]); err != nil {
						return err
					}
				case strings.HasPrefix(e.Via, "rec:") && !took[e.ID]:
					// met in "推荐" and passed over (RC42, RC80)
					passed = append(passed, e.ID)
					if e.Via == "rec:like" {
						chased = append(chased, e.ID)
					}
				}
			}
			if e.K == "view" && tag.RowsAffected() == 0 {
				// seen again that day, on another page: one seen twice is not
				// recommended again for a while (PLAZA_RECO_DESIGN RC52)
				if _, err := tx.Exec(ctx, `UPDATE post_seen SET n = n + 1 WHERE post_id = $1 AND kind = 'view' AND who = $2 AND day = current_date AND n < 1000`, e.ID, who); err != nil {
					return err
				}
			}
			if e.K == "share" || e.K == "read" {
				continue
			}
			if tag.RowsAffected() == 1 {
				one := func(k string, pz bool) int {
					if e.K == k && (!pz || plaza) {
						return 1
					}
					return 0
				}
				// seen on the page "关注": told apart from the plaza's (GS76)
				fo := 0
				if e.K == "view" && e.Src == "follow" {
					fo = 1
				}
				if _, err := tx.Exec(ctx, `INSERT INTO post_stats_daily (post_id, day, views, opens, enters, pz_views, pz_opens, pz_enters, fo_views)
					VALUES ($1, current_date, $2, $3, $4, $5, $6, $7, $8)
					ON CONFLICT (post_id, day) DO UPDATE SET views = post_stats_daily.views + EXCLUDED.views,
						opens = post_stats_daily.opens + EXCLUDED.opens, enters = post_stats_daily.enters + EXCLUDED.enters,
						pz_views = post_stats_daily.pz_views + EXCLUDED.pz_views, pz_opens = post_stats_daily.pz_opens + EXCLUDED.pz_opens,
						pz_enters = post_stats_daily.pz_enters + EXCLUDED.pz_enters, fo_views = post_stats_daily.fo_views + EXCLUDED.fo_views`,
					e.ID, one("view", false), one("open", false), one("enter", false), one("view", true), one("open", true), one("enter", true), fo); err != nil {
					return err
				}
				// and source by source, for the store (PLAZA_RECO_DESIGN §11)
				if _, err := tx.Exec(ctx, `INSERT INTO post_src_daily (post_id, day, src, views, opens, enters) VALUES ($1, current_date, $2, $3, $4, $5)
					ON CONFLICT (post_id, day, src) DO UPDATE SET views = post_src_daily.views + EXCLUDED.views,
						opens = post_src_daily.opens + EXCLUDED.opens, enters = post_src_daily.enters + EXCLUDED.enters`,
					e.ID, postSrcOf(e.Src, e.Via), one("view", false), one("open", false), one("enter", false)); err != nil {
					return err
				}
				if e.Src == "mix" && (e.K == "view" || e.K == "open") {
					if err := followMixSeen(ctx, tx, e.K); err != nil {
						return err
					}
				}
				// read on "关注", it is read wherever its writer is followed
				// from: no city's numbers
				if city > 0 && e.Src != "follow" {
					if _, err := tx.Exec(ctx, `INSERT INTO post_city_daily (post_id, plaza_id, day, views, opens, enters) VALUES ($1, $2, current_date, $3, $4, $5)
						ON CONFLICT (post_id, plaza_id, day) DO UPDATE SET views = post_city_daily.views + EXCLUDED.views,
							opens = post_city_daily.opens + EXCLUDED.opens, enters = post_city_daily.enters + EXCLUDED.enters`,
						e.ID, city, one("view", false), one("open", false), one("enter", false)); err != nil {
						return err
					}
				}
			}
			if customerID > 0 && p.brand > 0 {
				// the first touch of the day; a later one through the plaza says so
				// where from: as the first touch of the day was
				if _, err := tx.Exec(ctx, `INSERT INTO post_touches (customer_id, post_id, day, brand_id, plaza, src) VALUES ($1, $2, current_date, $3, $4, $5)
					ON CONFLICT (customer_id, post_id, day) DO UPDATE SET plaza = post_touches.plaza OR EXCLUDED.plaza`,
					customerID, e.ID, p.brand, plaza, postSrcOf(e.Src, e.Via)); err != nil {
					return err
				}
			}
		}
		if err := tasteChased(ctx, tx, customerID, chased, opened); err != nil {
			return err
		}
		return tasteSkips(ctx, tx, rr, customerID, passed)
	})
}

// AttributePostOrders gives the orders finished since the last run to the
// posts that brought them: the customer touched the post within the 24
// hours before placing the order, with the post's brand; the last such
// touch wins (§5.3). Run by the worker every few minutes.
func (a *App) AttributePostOrders(ctx context.Context) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var from time.Time
		if err := tx.QueryRow(ctx, `SELECT done_until FROM post_attribution FOR UPDATE`).Scan(&from); err != nil {
			return err
		}
		// a minute behind, so that an order finishing as this runs is not missed
		to := time.Now().Add(-time.Minute)
		if !to.After(from) {
			return nil
		}
		// the customers of every touch still kept (a week, communityCleanup):
		// an order booked days ahead finishes long after its touch (review
		// 5b80f72 B24-24)
		tag, err := tx.Exec(ctx, `INSERT INTO post_orders (order_id, post_id, plaza, completed_at, src)
			SELECT o.id, t.post_id, t.plaza, o.completed_at, t.src
			FROM (SELECT DISTINCT customer_id FROM post_touches WHERE at > $1::timestamptz - interval '8 days') c
			JOIN orders o ON o.customer_id = c.customer_id
			CROSS JOIN LATERAL (SELECT x.post_id, x.plaza, x.src FROM post_touches x
				WHERE x.customer_id = o.customer_id AND x.brand_id = o.brand_id
				  AND x.at <= o.created_at AND x.at > o.created_at - make_interval(hours => $3)
				ORDER BY x.at DESC, x.post_id DESC LIMIT 1) t
			WHERE o.completed_at > $1 AND o.completed_at <= $2
			ON CONFLICT (order_id) DO NOTHING`, from, to, postTouchHours)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		_, err = tx.Exec(ctx, `UPDATE post_attribution SET done_until=$1`, to)
		return err
	})
	return n, err
}

// PostStats is what one post brought (§5.3): people who saw it, opened it,
// went to the store from it; finished orders within 24 hours and their
// total, in the store's money.
type PostStats struct {
	Views  int `json:"views"`
	Opens  int `json:"opens"`
	Enters int `json:"enters"`
	// FollowViews of Views: who saw it on the page "关注" (docs/FOLLOW_DESIGN.md GS76)
	FollowViews int   `json:"follow_views"`
	Orders      int   `json:"orders"`
	Amount      int64 `json:"amount"`
	// BySrc: the same people and orders, by where they met the post
	// (PLAZA_RECO_DESIGN §11); none for what was counted before sources were
	BySrc []PostSrcStats `json:"by_src,omitempty"`
}

// PostSrcStats is what one source brought a post: rec ("推荐"), near ("附近"),
// follow, hot ("热门"), store (the store's page), other.
type PostSrcStats struct {
	Src    string `json:"src"`
	Views  int    `json:"views"`
	Opens  int    `json:"opens"`
	Enters int    `json:"enters"`
	Orders int    `json:"orders"`
}

// postSrcOrder: the order the sources are listed in
var postSrcOrder = []string{"rec", "near", "follow", "hot", "store", "other"}

// postStatsOf reads the numbers of some posts of a store. Order totals in
// another currency than the store's now (a store that moved country) are
// counted but not added up.
func (a *App) postStatsOf(ctx context.Context, branchID int64, ids []int64) (map[int64]*PostStats, error) {
	out := map[int64]*PostStats{}
	if len(ids) == 0 {
		return out, nil
	}
	for _, id := range ids {
		out[id] = &PostStats{}
	}
	rows, err := a.DB.Query(ctx, `SELECT post_id, sum(views)::int, sum(opens)::int, sum(enters)::int, sum(fo_views)::int FROM post_stats_daily
		WHERE post_id = ANY($1) GROUP BY post_id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var s PostStats
		if err := rows.Scan(&id, &s.Views, &s.Opens, &s.Enters, &s.FollowViews); err != nil {
			rows.Close()
			return nil, err
		}
		*out[id] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT po.post_id, count(*)::int, coalesce(sum(o.total) FILTER (WHERE o.currency = b.currency), 0)::bigint
		FROM post_orders po JOIN orders o ON o.id = po.order_id JOIN branches b ON b.id = $2
		WHERE po.post_id = ANY($1) GROUP BY po.post_id`, ids, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		var amt int64
		if err := rows.Scan(&id, &n, &amt); err != nil {
			return nil, err
		}
		out[id].Orders, out[id].Amount = n, amt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// source by source: who met it where, and the orders that followed
	by := map[int64]map[string]*PostSrcStats{}
	of := func(id int64, src string) *PostSrcStats {
		if by[id] == nil {
			by[id] = map[string]*PostSrcStats{}
		}
		if by[id][src] == nil {
			by[id][src] = &PostSrcStats{Src: src}
		}
		return by[id][src]
	}
	if err := rowsEach(ctx, a.DB, `SELECT post_id, src, sum(views)::int, sum(opens)::int, sum(enters)::int FROM post_src_daily
		WHERE post_id = ANY($1) GROUP BY post_id, src`, []any{ids}, func(rows pgx.Rows) error {
		var id int64
		var src string
		var v, o, e int
		if err := rows.Scan(&id, &src, &v, &o, &e); err != nil {
			return err
		}
		s := of(id, src)
		s.Views, s.Opens, s.Enters = v, o, e
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT post_id, src, count(*)::int FROM post_orders WHERE post_id = ANY($1) AND src <> '' GROUP BY post_id, src`,
		[]any{ids}, func(rows pgx.Rows) error {
			var id int64
			var src string
			var n int
			if err := rows.Scan(&id, &src, &n); err != nil {
				return err
			}
			of(id, src).Orders = n
			return nil
		}); err != nil {
		return nil, err
	}
	for id, m := range by {
		if out[id] == nil {
			continue
		}
		for _, src := range postSrcOrder {
			if s := m[src]; s != nil {
				out[id].BySrc = append(out[id].BySrc, *s)
			}
		}
	}
	return out, nil
}

// storePostWeek fills in a week of a store's posts: the posts written, their
// likes and comments, the people who saw them and the orders they brought
// in those days. from and to are days back from now.
func (a *App) storePostWeek(ctx context.Context, branchID, brandID int64, from, to int, w *StorePostWeek) error {
	return a.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM posts WHERE branch_id=$1 AND author='brand' AND status IN ('published', 'pending', 'folded') AND yp_id IS NULL
			AND ($2::bigint = 0 OR brand_id = $2) AND publish_at > now() - make_interval(days => $3) AND publish_at <= now() - make_interval(days => $4)),
		(SELECT coalesce(sum(likes), 0) FROM posts WHERE branch_id=$1 AND author='brand' AND status IN ('published', 'pending', 'folded') AND yp_id IS NULL
			AND ($2::bigint = 0 OR brand_id = $2) AND publish_at > now() - make_interval(days => $3) AND publish_at <= now() - make_interval(days => $4)),
		(SELECT count(*) FROM post_comments c JOIN posts p ON p.id = c.post_id WHERE p.branch_id=$1 AND p.author='brand'
			AND p.status IN ('published', 'pending', 'folded') AND p.yp_id IS NULL AND ($2::bigint = 0 OR p.brand_id = $2)
			AND p.publish_at > now() - make_interval(days => $3) AND p.publish_at <= now() - make_interval(days => $4)
			AND c.status = 'published' AND `+opsOut("c.customer_id")+`),
		(SELECT coalesce(sum(s.views), 0) FROM post_stats_daily s JOIN posts p ON p.id = s.post_id
			WHERE p.branch_id=$1 AND p.author='brand' AND p.yp_id IS NULL AND ($2::bigint = 0 OR p.brand_id = $2)
			  AND s.day > current_date - $3::int AND s.day <= current_date - $4::int),
		(SELECT count(*) FROM post_orders po JOIN posts p ON p.id = po.post_id
			WHERE p.branch_id=$1 AND p.author='brand' AND p.yp_id IS NULL AND ($2::bigint = 0 OR p.brand_id = $2)
			  AND po.completed_at > now() - make_interval(days => $3) AND po.completed_at <= now() - make_interval(days => $4)),
		(SELECT coalesce(sum(o.total), 0) FROM post_orders po JOIN posts p ON p.id = po.post_id JOIN orders o ON o.id = po.order_id
			JOIN branches b ON b.id = $1
			WHERE p.branch_id=$1 AND p.author='brand' AND p.yp_id IS NULL AND ($2::bigint = 0 OR p.brand_id = $2) AND o.currency = b.currency
			  AND po.completed_at > now() - make_interval(days => $3) AND po.completed_at <= now() - make_interval(days => $4)),
		(SELECT count(DISTINCT l.customer_id) FILTER (WHERE l.followed) FROM follow_log l JOIN brands br ON br.id = l.target_brand
			WHERE br.branch_id=$1 AND ($2::bigint = 0 OR br.id = $2) AND l.at > now() - make_interval(days => $3) AND l.at <= now() - make_interval(days => $4)),
		(SELECT count(DISTINCT l.customer_id) FILTER (WHERE NOT l.followed) FROM follow_log l JOIN brands br ON br.id = l.target_brand
			WHERE br.branch_id=$1 AND ($2::bigint = 0 OR br.id = $2) AND l.at > now() - make_interval(days => $3) AND l.at <= now() - make_interval(days => $4))`,
		branchID, brandID, from, to).Scan(&w.Posts, &w.Likes, &w.Comments, &w.Views, &w.Orders, &w.Amount, &w.Fans, &w.FansGone)
}

// PostNudge is the line on the store's first page about its posts (§15):
// "first" for a store that never posted (new: still in its first week, its
// post goes to the plaza's "新店"), "quiet" when the last one is Days old.
type PostNudge struct {
	Kind string `json:"kind"`
	Days int    `json:"days,omitempty"`
	New  bool   `json:"new,omitempty"`
}

// postNudgeDays: this many days without a post and the store is reminded.
const postNudgeDays = 3

// StorePostNudge works out that line; Kind "" when there is nothing to say.
// A store getting ready to open is not reminded: it has the opening guide.
func (a *App) StorePostNudge(ctx context.Context, branchID int64) (*PostNudge, error) {
	var last *time.Time
	var preparing, fresh bool
	err := a.DB.QueryRow(ctx, `SELECT (SELECT max(publish_at) FROM posts WHERE branch_id = b.id AND author = 'brand' AND yp_id IS NULL
			AND status IN ('published', 'pending', 'folded', 'removed', 'deleted') AND publish_at <= now()),
		b.opened_at IS NULL, coalesce(b.opened_at > now() - interval '7 days', false)
		FROM branches b WHERE b.id = $1`, branchID).Scan(&last, &preparing, &fresh)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil || preparing {
		return &PostNudge{}, err
	}
	if last == nil {
		return &PostNudge{Kind: "first", New: fresh}, nil
	}
	if days := int(time.Since(*last).Hours() / 24); days >= postNudgeDays {
		return &PostNudge{Kind: "quiet", Days: days}, nil
	}
	return &PostNudge{}, nil
}
