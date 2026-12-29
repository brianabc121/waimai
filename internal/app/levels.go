package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/levels"
	"github.com/jackc/pgx/v5"
)

// 用户等级（成长值）(docs/USER_LEVEL_DESIGN.md), the first part: what a
// customer did is read from the orders, reviews, posts and group orders
// into facts, and their 成长值 and level are worked out from the facts by
// the platform's rules (internal/levels).
//
// Nothing is worked out as things happen (DJ30, brian 2026-12-24): the
// tables only put the customer among "those to work out again"
// (level_dirty, by triggers), and once a day, at the rules' hour in
// Manila, LevelDaily reads what changed and does the sums. The load is one
// small row a change and one run a day, and nobody can do a thing and
// look at their points to find the platform's sums out.
//
// 成长值 is not money. An order's amount is read here (what was paid, less
// what was refunded) and never written; no price, order amount or balance
// is touched (§16).

// levelDoneSQL is "the order is completed" for the levels (DJ1): delivered,
// picked up, a parcel signed for, a service paid at its end, and eating in
// paid at the table (the bills' orderDoneSQL has no eat-in).
const levelDoneSQL = `(o.fulfillment_status IN ('delivered','picked_up','dined') OR o.service_status = 'done')`

// levelDoneAtSQL is when it was completed.
const levelDoneAtSQL = `coalesce(o.completed_at, o.updated_at)`

// levelPaidSQL is what the customer paid for an order in the end: its
// total less what the store let go uncollected (as receivedSQL), and less
// what was refunded since, in money and as uses back on their cards.
const levelPaidSQL = `(o.total - o.short_waived
	- coalesce((SELECT sum(rf.amount + rf.pack_part) FROM order_refunds rf WHERE rf.order_id = o.id), 0))`

// levelOwnSQL: the order is of the customer's own store (DJ22). c is the
// customer.
var levelOwnSQL = levelStaffSQL("o.merchant_id")

// levelStaffSQL: the number of the customer c is that of one of the
// merchant's owners or staff, in its stores or at its head office only
// (review d70f746 B46-17: its finance has no store of their own).
func levelStaffSQL(merchant string) string {
	return `EXISTS (SELECT 1 FROM users u WHERE u.phone = c.phone AND u.phone <> '' AND u.deleted_at IS NULL AND (
		EXISTS (SELECT 1 FROM user_branch_roles ur JOIN branches ub ON ub.id = ur.branch_id WHERE ur.user_id = u.id AND ub.merchant_id = ` + merchant + `)
		OR EXISTS (SELECT 1 FROM merchant_roles mr WHERE mr.user_id = u.id AND mr.merchant_id = ` + merchant + `)))`
}

// levelFactDays: how far back the facts are read from their tables again.
// More than the window, so that a fact about to leave it is still right.
const levelFactDays = 400

// levelNewDays: the likes of an account this new that never completed an
// order do not count (§12.3; the community's "new", FEED_PLAZA §12.1).
const levelNewDays = 7

// levelStoreMin: a new store's share of someone's points of spending is
// only looked at from this many points on (§12.6): one order at a store
// that just opened is nothing to look into.
const levelStoreMin = 300

// levelCrowdDays: the people behind the points others brought are looked
// at over this long (§12.6).
const levelCrowdDays = 30

// levelOKDays: after the platform's "没问题" a customer is not marked
// again by the system for this long; a top level turned down is not asked
// again for as long.
const levelOKDays = 30

// levelForever is "一直" for a frozen level.
var levelForever = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// levelRules are the rules in force and their version (0: never saved, the
// defaults). Saved numbers are read over the defaults, so that a number
// added later keeps its default; what a point costs is the list saved, for
// a currency taken off it to stay off (review d70f746 B46-3).
func levelRules(ctx context.Context, q Querier) (levels.Rules, int, error) {
	r := levels.Default()
	var raw []byte
	var ver int
	err := q.QueryRow(ctx, `SELECT rules, version FROM level_rules WHERE id = 1`).Scan(&raw, &ver)
	if isNoRows(err) {
		return r, 0, nil
	}
	if err != nil {
		return r, 0, err
	}
	var saved struct {
		Per map[string]int64 `json:"per"`
	}
	if err := json.Unmarshal(raw, &saved); err == nil && saved.Per != nil {
		r.Per = nil
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return levels.Default(), ver, nil
	}
	if r.Coupons == nil {
		r.Coupons = map[string]levels.Coupons{}
	}
	return r, ver, nil
}

// levelFact is a fact as its tables have it now.
type levelFact struct {
	kind, ref string
	at        time.Time
	amount    int64
	currency  string
	n         int
	branch    int64
	flag      bool
	title     string
	void      string // why it is worth nothing, or ""
}

// levelSourceKinds are the kinds syncLevelFacts reads from their tables: one
// of them that is no longer there is undone. The rest are written where
// they happen (a strike, the platform's adjustment) and stay.
var levelSourceKinds = []string{levels.KOrder, levels.KFirst, levels.KReview, levels.KPost, levels.KComment, levels.KLikes,
	levels.KGroupHost, levels.KGroupJoin, levels.KMeetupHost, levels.KMeetupJoin, levels.KMeetupNoShow, levels.KHot}

// levelMeetupWeekDays: a meetup of mostly the people of one its host held
// fewer than this many days before is the same meetup held again, and
// only the first counts (§12.3). Days of the calendar where the meetup
// is, so that one held every Saturday counts every week, whatever the
// hour it starts at.
const levelMeetupWeekDays = 7

// levelMeetupDay is the day a meetup starts on by its own clock, as the
// midnight of that date in UTC: two of them are whole days apart.
func levelMeetupDay(at time.Time, tz string) time.Time {
	loc := levels.Manila
	if l, err := time.LoadLocation(tz); err == nil && tz != "" {
		loc = l
	}
	y, m, d := at.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// levelNewSQL: the account (xc) was new when the thing happened (at the
// time given) and never completed an order: its being at a meetup is not
// counted, as its like is not (§12.3). The argument arg is levelNewDays.
func levelNewSQL(at string, arg int) string {
	return `(xc.created_at > ` + at + ` - make_interval(days => $` + strconv.Itoa(arg) + `)
		AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = xc.id AND ` + levelDoneSQL + `))`
}

// levelMeetupRepeats says which of a host's meetups, oldest first, are one
// of the week before held again: at least half of its people were at an
// earlier one that counts, held fewer than levelMeetupWeekDays days before
// it. days are levelMeetupDay's; people are those who signed in and count
// (not the host, not new accounts); a meetup nobody counts at is neither a
// repeat nor a first.
func levelMeetupRepeats(days []time.Time, people [][]int64) []bool {
	out := make([]bool, len(days))
	for i := range days {
		if len(people[i]) == 0 {
			continue
		}
		for j := 0; j < i && !out[i]; j++ {
			if out[j] || len(people[j]) == 0 || days[i].Sub(days[j]) >= levelMeetupWeekDays*24*time.Hour {
				continue
			}
			same := 0
			for _, who := range people[i] {
				if slices.Contains(people[j], who) {
					same++
				}
			}
			out[i] = same*2 >= len(people[i])
		}
	}
	return out
}

// levelSince is how far back the facts are read from their tables: all of
// them where levels never go down (review d70f746 B46-16).
func levelSince(r levels.Rules, now time.Time) time.Time {
	if r.Window != "rolling" {
		return time.Unix(0, 0)
	}
	return now.AddDate(0, 0, -levelFactDays)
}

// syncLevelFacts reads what a customer did in the last levelFactDays from
// the orders, reviews, posts, comments, likes and group orders, and makes
// growth_facts say the same: new facts written, changed ones changed (an
// order refunded in part is its new amount), ones no longer there undone.
// It reads amounts and writes none.
//
// now is the run's time. What happened after it, before the run came to
// this customer, is read too but not counted by it: the customer is put
// with those to work out again, for the next run (review d70f746 B46-1).
func syncLevelFacts(ctx context.Context, tx pgx.Tx, r levels.Rules, id int64, now time.Time) error {
	since := levelSince(r, now)
	cr, err := readCommunityRules(ctx, tx)
	if err != nil {
		return err
	}
	var facts []levelFact
	collect := func(sql string, scan func(pgx.Rows) error, args ...any) error {
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}

	// completed orders (DJ1, DJ2, DJ22): what was paid less what was refunded
	err = collect(`SELECT o.id, `+levelDoneAtSQL+`, `+levelPaidSQL+`, o.currency, o.branch_id, o.order_type = 'staff', b.name, `+levelOwnSQL+`
		FROM orders o JOIN branches b ON b.id = o.branch_id JOIN customers c ON c.id = o.customer_id
		WHERE o.customer_id = $1 AND `+levelDoneSQL+` AND `+levelDoneAtSQL+` >= $2`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KOrder}
		var oid int64
		var own bool
		if err := r.Scan(&oid, &f.at, &f.amount, &f.currency, &f.branch, &f.flag, &f.title, &own); err != nil {
			return err
		}
		f.ref = "order:" + strconv.FormatInt(oid, 10)
		switch {
		case own:
			f.void = "own_store"
		case f.amount <= 0:
			f.amount, f.void = 0, "refunded"
		}
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// the first order ever completed (DJ6), whenever it was
	var first *time.Time
	if err := tx.QueryRow(ctx, `SELECT min(`+levelDoneAtSQL+`) FROM orders o JOIN customers c ON c.id = o.customer_id
		WHERE o.customer_id = $1 AND `+levelDoneSQL+` AND `+levelPaidSQL+` > 0 AND NOT `+levelOwnSQL, id).Scan(&first); err != nil {
		return err
	}
	if first != nil {
		facts = append(facts, levelFact{kind: levels.KFirst, ref: "first", at: *first})
	}
	// reviews (DJ3–DJ5): how many characters; one deleted is no longer
	// there, one of an order refunded in full is worth nothing
	err = collect(`SELECT r.id, r.created_at, char_length(btrim(r.comment)), r.branch_id, b.name, `+levelOwnSQL+`, `+levelPaidSQL+` <= 0
		FROM reviews r JOIN orders o ON o.id = r.order_id JOIN branches b ON b.id = r.branch_id JOIN customers c ON c.id = o.customer_id
		WHERE o.customer_id = $1 AND r.created_at >= $2`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KReview}
		var rid int64
		var own, back bool
		if err := r.Scan(&rid, &f.at, &f.n, &f.branch, &f.title, &own, &back); err != nil {
			return err
		}
		f.ref = "review:" + strconv.FormatInt(rid, 10)
		switch {
		case own:
			f.void = "own_store"
		case back:
			// the order was refunded in full: its review goes with it (§12.1)
			f.void = "refunded"
		}
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// posts shown in the plaza (DJ12, DJ13), deleted (DJ17), taken down by
	// the platform (DJ18: the post is undone, and "removed" takes more away)
	var removed []string
	gone := func(kind string, oid int64, status string, at time.Time, goneAt *time.Time, title string, shown bool, flag bool) {
		ref := kind + ":" + strconv.FormatInt(oid, 10)
		f := levelFact{kind: kind, ref: ref, at: at, title: title, flag: flag}
		switch status {
		case "published", "folded":
			if !shown {
				return // waiting to be looked at, or not in the plaza
			}
		case "deleted":
			if !shown {
				return
			}
			f.void = "deleted"
		case "removed":
			f.void = "removed"
			when := at
			if goneAt != nil {
				when = *goneAt
			}
			facts = append(facts, levelFact{kind: levels.KRemoved, ref: ref, at: when, title: title})
			removed = append(removed, ref)
		}
		facts = append(facts, f)
	}
	// with an order of theirs on it that counts itself: paid in the end, and
	// not at their own store (review d70f746 B46-18). One taken down while
	// its video was still on its way was seen by nobody and costs nothing
	// (B46-20)
	err = collect(`SELECT p.id, p.status, p.held, p.plaza, p.publish_at, p.gone_at, left(p.body, 40),
			p.tag_order_id IS NOT NULL AND EXISTS (SELECT 1 FROM orders o JOIN customers c ON c.id = o.customer_id
				WHERE o.id = p.tag_order_id AND o.customer_id = $1 AND `+levelDoneSQL+` AND `+levelPaidSQL+` > 0 AND NOT `+levelOwnSQL+`)
		FROM posts p WHERE p.author = 'customer' AND p.customer_id = $1 AND p.publish_at >= $2 AND p.meetup_id IS NULL AND p.yp_id IS NULL AND NOT p.never_out
			AND p.status IN ('published', 'folded', 'removed', 'deleted')`, func(r pgx.Rows) error {
		var pid int64
		var status, plaza, title string
		var held, own bool
		var at time.Time
		var goneAt *time.Time
		if err := r.Scan(&pid, &status, &held, &plaza, &at, &goneAt, &title, &own); err != nil {
			return err
		}
		gone(levels.KPost, pid, status, at, goneAt, title, plaza == "in" && !held, own)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// comments on other people's posts (DJ15)
	err = collect(`SELECT m.id, m.status, m.held, m.created_at, m.gone_at, left(m.body, 40)
		FROM post_comments m JOIN posts p ON p.id = m.post_id
		WHERE m.author = 'customer' AND m.customer_id = $1 AND m.created_at >= $2 AND p.customer_id IS DISTINCT FROM $1
			AND m.status IN ('published', 'folded', 'removed', 'deleted')`, func(r pgx.Rows) error {
		var mid int64
		var status, title string
		var held bool
		var at time.Time
		var goneAt *time.Time
		if err := r.Scan(&mid, &status, &held, &at, &goneAt, &title); err != nil {
			return err
		}
		gone(levels.KComment, mid, status, at, goneAt, title, !held, false)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// the people who liked their posts, by the Manila day (DJ14): each
	// once a day; not themselves, not accounts new and without an order,
	// not accounts the platform decided against of late (§12.3). A day
	// counts from its noon on, so that it is whole when it is first read.
	err = collect(`SELECT (l.created_at AT TIME ZONE 'Asia/Manila')::date::text, count(DISTINCT l.customer_id)
		FROM post_likes l JOIN posts p ON p.id = l.post_id JOIN customers lc ON lc.id = l.customer_id
			LEFT JOIN community_profiles lp ON lp.customer_id = l.customer_id
		WHERE p.author = 'customer' AND p.customer_id = $1 AND l.customer_id <> $1 AND l.created_at >= $2
			AND p.status IN ('published', 'folded')
			AND NOT (lc.created_at > l.created_at - make_interval(days => $3)
				AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = lc.id AND `+levelDoneSQL+`))
			AND NOT (lp.struck_at IS NOT NULL AND lp.struck_at > l.created_at - make_interval(days => $4))
		GROUP BY 1`, func(r pgx.Rows) error {
		var day string
		f := levelFact{kind: levels.KLikes}
		if err := r.Scan(&day, &f.n); err != nil {
			return err
		}
		d, err := time.ParseInLocation("2006-01-02", day, levels.Manila)
		if err != nil {
			return err
		}
		f.ref, f.at = "likes:"+day, d.Add(12*time.Hour)
		facts = append(facts, f)
		return nil
	}, id, since, levelNewDays, cr.LimitedDays)
	if err != nil {
		return err
	}
	// a group order they started that was completed (DJ10): how many
	// others put something in. Refunded in full it is worth nothing to any
	// of them (§12.1; review d70f746 B46-7)
	err = collect(`SELECT g.id, `+levelDoneAtSQL+`, g.branch_id, g.store_name,
			(SELECT count(*) FROM group_cart_payers gp WHERE gp.cart_id = g.id AND gp.customer_id <> g.customer_id), `+levelOwnSQL+`, `+levelPaidSQL+` <= 0
		FROM group_carts g JOIN orders o ON o.id = g.order_id JOIN customers c ON c.id = g.customer_id
		WHERE g.customer_id = $1 AND g.status = 'ordered' AND `+levelDoneSQL+` AND `+levelDoneAtSQL+` >= $2`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KGroupHost}
		var gid int64
		var own, back bool
		if err := r.Scan(&gid, &f.at, &f.branch, &f.title, &f.n, &own, &back); err != nil {
			return err
		}
		f.ref = "cart:" + strconv.FormatInt(gid, 10)
		switch {
		case own:
			f.void = "own_store"
		case back:
			f.void = "refunded"
		}
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// one somebody else started that they put something in (DJ11), unless
	// the store is their own (DJ22; review d70f746 B46-10)
	err = collect(`SELECT g.id, `+levelDoneAtSQL+`, g.branch_id, g.store_name, `+levelOwnSQL+`, `+levelPaidSQL+` <= 0
		FROM group_cart_payers gp JOIN group_carts g ON g.id = gp.cart_id JOIN orders o ON o.id = g.order_id JOIN customers c ON c.id = gp.customer_id
		WHERE gp.customer_id = $1 AND g.customer_id <> $1 AND g.status = 'ordered' AND `+levelDoneSQL+` AND `+levelDoneAtSQL+` >= $2`,
		func(r pgx.Rows) error {
			f := levelFact{kind: levels.KGroupJoin}
			var gid int64
			var own, back bool
			if err := r.Scan(&gid, &f.at, &f.branch, &f.title, &own, &back); err != nil {
				return err
			}
			f.ref = "cart:" + strconv.FormatInt(gid, 10)
			switch {
			case own:
				f.void = "own_store"
			case back:
				f.void = "refunded"
			}
			facts = append(facts, f)
			return nil
		}, id, since)
	if err != nil {
		return err
	}
	// and a store's group order (商家拼单) they ordered in: once for the run
	err = collect(`SELECT o.group_run_id, min(`+levelDoneAtSQL+`), min(o.branch_id), min(b.name)
		FROM orders o JOIN branches b ON b.id = o.branch_id JOIN customers c ON c.id = o.customer_id
		WHERE o.customer_id = $1 AND o.group_run_id IS NOT NULL AND `+levelDoneSQL+` AND `+levelDoneAtSQL+` >= $2
			AND `+levelPaidSQL+` > 0 AND NOT `+levelOwnSQL+`
		GROUP BY o.group_run_id`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KGroupJoin}
		var run int64
		if err := r.Scan(&run, &f.at, &f.branch, &f.title); err != nil {
			return err
		}
		f.ref = "run:" + strconv.FormatInt(run, 10)
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}

	// a meetup of theirs that was held (DJ7): how many others signed in.
	// New accounts are not counted, and the same people again within a
	// week only the first time (§12.3). Read some days further back, so
	// that the first of the window knows of the one before it.
	var hostDays []time.Time
	var hostPeople [][]int64
	var hosted []levelFact
	err = collect(`SELECT m.id, m.ends_at, m.title, m.starts_at, m.tz,
			ARRAY(SELECT x.customer_id FROM meetup_people x JOIN customers xc ON xc.id = x.customer_id
				WHERE x.meetup_id = m.id AND x.arrived_at IS NOT NULL AND x.customer_id <> m.customer_id
					AND NOT `+levelNewSQL("x.arrived_at", 3)+` ORDER BY x.customer_id)
		FROM meetups m WHERE m.host_kind = 'customer' AND m.customer_id = $1 AND m.status = 'done'
			AND m.ends_at >= $2::timestamptz - interval '10 days' AND m.ends_at <= greatest($4::timestamptz, now())
		ORDER BY m.starts_at, m.id`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KMeetupHost}
		var mid int64
		var starts time.Time
		var tz string
		var people []int64
		if err := r.Scan(&mid, &f.at, &f.title, &starts, &tz, &people); err != nil {
			return err
		}
		f.ref, f.n = "meetup:"+strconv.FormatInt(mid, 10), len(people)
		hosted, hostDays, hostPeople = append(hosted, f), append(hostDays, levelMeetupDay(starts, tz)), append(hostPeople, people)
		return nil
	}, id, since, levelNewDays, now)
	if err != nil {
		return err
	}
	for i, again := range levelMeetupRepeats(hostDays, hostPeople) {
		if hosted[i].at.Before(since) {
			continue // only read for the ones after it
		}
		if again {
			hosted[i].void = "repeat"
		}
		facts = append(facts, hosted[i])
	}
	// somebody else's meetup they signed in at (DJ8); a store's too, unless
	// the store is their own (DJ22)
	err = collect(`SELECT m.id, x.arrived_at, m.title, coalesce(m.branch_id, 0),
			m.host_kind = 'brand' AND `+levelStaffSQL("mb.merchant_id")+`
		FROM meetup_people x JOIN meetups m ON m.id = x.meetup_id JOIN customers c ON c.id = x.customer_id
			LEFT JOIN branches mb ON mb.id = m.branch_id
		WHERE x.customer_id = $1 AND x.arrived_at >= $2 AND m.customer_id IS DISTINCT FROM $1
			AND m.status NOT IN ('cancelled', 'removed')`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KMeetupJoin}
		var mid int64
		var own bool
		if err := r.Scan(&mid, &f.at, &f.title, &f.branch, &own); err != nil {
			return err
		}
		f.ref = "meetup:" + strconv.FormatInt(mid, 10)
		if own {
			f.void = "own_store"
		}
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// one they signed up for and were marked 没来 at by its host (DJ9): not
	// while the platform has their word on it to answer, nor one it lifted;
	// only where check-in was held (HZ74: else 没来 is the meetup's own matter)
	err = collect(`SELECT m.id, x.noshow_at, m.title
		FROM meetup_people x JOIN meetups m ON m.id = x.meetup_id
		WHERE x.customer_id = $1 AND x.noshow_at >= $2 AND x.noshow_state IN ('', 'kept')
			AND m.status NOT IN ('cancelled', 'removed') AND m.checkin`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KMeetupNoShow}
		var mid int64
		if err := r.Scan(&mid, &f.at, &f.title); err != nil {
			return err
		}
		f.ref = "meetup:" + strconv.FormatInt(mid, 10)
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}
	// a post of theirs whose heat reached the first tier (DJ16): once, when
	// it first did. Not one the platform found the heat of made up, nor
	// one it has yet to look at (§12.3); deleted or taken down, undone like
	// the post itself.
	err = collect(`SELECT p.id, h.at, left(p.body, 40), p.status, p.heat_gamed_at IS NOT NULL
		FROM posts p JOIN LATERAL (SELECT min(l.at) AS at FROM post_heat_log l WHERE l.post_id = p.id AND l.what = 'up' AND l.tier >= 1) h
			ON h.at IS NOT NULL
		WHERE p.author = 'customer' AND p.customer_id = $1 AND p.meetup_id IS NULL AND p.yp_id IS NULL AND h.at >= $2
			AND p.status IN ('published', 'folded', 'removed', 'deleted') AND (p.heat_flag = '' OR p.heat_flag_ok)`, func(r pgx.Rows) error {
		f := levelFact{kind: levels.KHot}
		var pid int64
		var status string
		var gamed bool
		if err := r.Scan(&pid, &f.at, &f.title, &status, &gamed); err != nil {
			return err
		}
		f.ref = "post:" + strconv.FormatInt(pid, 10)
		switch {
		case gamed:
			f.void = "gamed"
		case status == "deleted" || status == "removed":
			f.void = status
		}
		facts = append(facts, f)
		return nil
	}, id, since)
	if err != nil {
		return err
	}

	if slices.ContainsFunc(facts, func(f levelFact) bool { return f.at.After(now) }) {
		// after the run's time, for the next one to take
		if _, err := tx.Exec(ctx, `INSERT INTO level_dirty (customer_id, at) VALUES ($1, greatest(now(), $2::timestamptz + interval '1 second'))
			ON CONFLICT DO NOTHING`, id, now); err != nil {
			return err
		}
	}

	n := len(facts)
	kinds, refs, ats := make([]string, n), make([]string, n), make([]time.Time, n)
	amounts, currencies, ns := make([]int64, n), make([]string, n), make([]int32, n)
	branches, flags, titles, voids := make([]int64, n), make([]bool, n), make([]string, n), make([]string, n)
	keys := make([]string, n)
	for i, f := range facts {
		kinds[i], refs[i], ats[i], amounts[i], currencies[i], ns[i] = f.kind, f.ref, f.at, f.amount, f.currency, int32(f.n)
		branches[i], flags[i], titles[i], voids[i] = f.branch, f.flag, f.title, f.void
		keys[i] = f.kind + "|" + f.ref
	}
	if _, err := tx.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at, amount, currency, n, branch_id, flag, title, voided_at, void_reason)
		SELECT $1, k, r, a, am, cu, n, NULLIF(b, 0), f, t, CASE WHEN v = '' THEN NULL ELSE now() END, v
		FROM unnest($2::text[], $3::text[], $4::timestamptz[], $5::bigint[], $6::text[], $7::int[], $8::bigint[], $9::bool[], $10::text[], $11::text[])
			AS x(k, r, a, am, cu, n, b, f, t, v)
		ON CONFLICT (customer_id, kind, ref) DO UPDATE SET at = excluded.at, amount = excluded.amount, currency = excluded.currency,
			n = excluded.n, branch_id = excluded.branch_id, flag = excluded.flag, title = excluded.title, void_reason = excluded.void_reason,
			voided_at = CASE WHEN excluded.void_reason = '' THEN NULL ELSE coalesce(growth_facts.voided_at, now()) END
		WHERE (growth_facts.at, growth_facts.amount, growth_facts.currency, growth_facts.n, growth_facts.branch_id, growth_facts.flag,
				growth_facts.title, growth_facts.void_reason)
			IS DISTINCT FROM (excluded.at, excluded.amount, excluded.currency, excluded.n, excluded.branch_id, excluded.flag,
				excluded.title, excluded.void_reason)`,
		id, kinds, refs, ats, amounts, currencies, ns, branches, flags, titles, voids); err != nil {
		return err
	}
	// what is no longer in its table: a review deleted, a day without
	// likes left, a post gone for good. Not a comment: it goes from its
	// table with the post it was on, whose writer deleted that, and only
	// what is done to the comment itself undoes it (DJ17, DJ18; review
	// d70f746 B46-14)
	if _, err := tx.Exec(ctx, `UPDATE growth_facts f SET voided_at = now(), void_reason = 'gone'
		WHERE customer_id = $1 AND voided_at IS NULL AND kind = ANY($2) AND (at >= $3 OR kind = 'first')
			AND NOT (kind || '|' || ref = ANY($4))
			AND CASE WHEN kind = 'comment' THEN EXISTS (SELECT 1 FROM post_comments m WHERE m.id = split_part(f.ref, ':', 2)::bigint) ELSE true END`, id, levelSourceKinds, since, keys); err != nil {
		return err
	}
	// a post or comment put back on appeal: what was taken away for it is
	// undone. One gone for good from its table keeps what it cost, and so
	// does one still down that is only too old to be read above (review
	// d70f746 B46-6).
	if removed == nil {
		removed = []string{}
	}
	_, err = tx.Exec(ctx, `UPDATE growth_facts f SET voided_at = now(), void_reason = 'restored'
		WHERE f.customer_id = $1 AND f.kind = 'removed' AND f.voided_at IS NULL AND NOT (f.ref = ANY($2))
			AND ((f.ref LIKE 'post:%' AND EXISTS (SELECT 1 FROM posts p WHERE p.id = split_part(f.ref, ':', 2)::bigint AND p.status <> 'removed'))
				OR (f.ref LIKE 'comment:%' AND EXISTS (SELECT 1 FROM post_comments m WHERE m.id = split_part(f.ref, ':', 2)::bigint AND m.status <> 'removed')))`,
		id, removed)
	return err
}

// levelFactRow is a fact as it is kept, with what the back office shows.
type levelFactRow struct {
	levels.Fact
	Ref, Title, Void, Note, Shown string
	Struck                        bool
}

// loadLevelFacts are a customer's facts for the score at now: those of the
// window (all of them when levels never go down).
func loadLevelFacts(ctx context.Context, q Querier, r levels.Rules, id int64, now time.Time) ([]levelFactRow, error) {
	since := levelSince(r, now)
	rows, err := q.Query(ctx, `SELECT id, kind, ref, at, amount, currency, n, coalesce(branch_id, 0), flag, title,
			void_reason, voided_at IS NOT NULL, struck_at IS NOT NULL, note, shown
		FROM growth_facts WHERE customer_id = $1 AND at >= $2 ORDER BY at, id`, id, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (levelFactRow, error) {
		var f levelFactRow
		var voided bool
		err := row.Scan(&f.ID, &f.Kind, &f.Ref, &f.At, &f.Amount, &f.Currency, &f.N, &f.Store, &f.Flag, &f.Title,
			&f.Void, &voided, &f.Struck, &f.Note, &f.Shown)
		f.Gone = voided || f.Struck
		return f, err
	})
}

func levelFactsOf(rows []levelFactRow) []levels.Fact {
	out := make([]levels.Fact, len(rows))
	for i, r := range rows {
		out[i] = r.Fact
	}
	return out
}

// LevelSuspect is why the system marked a customer "可疑" (§12.6).
type LevelSuspect struct {
	// Gain: the points of the last 7 days and of an average week of the 90
	// days before
	Gain    bool    `json:"gain"`
	Week    int     `json:"week"`
	Average float64 `json:"average"`
	// Store: so much of the points of spending is from one store, open
	// for so many days
	Store     bool   `json:"store"`
	StoreID   int64  `json:"store_id,omitempty"`
	StoreName string `json:"store_name,omitempty"`
	StoreDays int    `json:"store_days,omitempty"`
	Share     int    `json:"share,omitempty"`
	// CrowdNew, CrowdSame: of the times somebody liked their posts, was in
	// a group order they started or signed in at their meetup in 30 days
	// (CrowdTimes, by CrowdPeople people, for CrowdPts points), so many
	// were by accounts new then (CrowdByNew), so many by the few who came
	// most (CrowdByTop)
	CrowdNew    bool `json:"crowd_new"`
	CrowdSame   bool `json:"crowd_same"`
	CrowdPts    int  `json:"crowd_pts,omitempty"`
	CrowdTimes  int  `json:"crowd_times,omitempty"`
	CrowdPeople int  `json:"crowd_people,omitempty"`
	CrowdByNew  int  `json:"crowd_by_new,omitempty"`
	CrowdByTop  int  `json:"crowd_by_top,omitempty"`
}

func (s LevelSuspect) reasons() []string {
	out := []string{}
	if s.Gain {
		out = append(out, "gain")
	}
	if s.Store {
		out = append(out, "store")
	}
	if s.CrowdNew {
		out = append(out, "crowd_new")
	}
	if s.CrowdSame {
		out = append(out, "crowd_same")
	}
	return out
}

// levelCrowd reads who was behind the points other people brought a
// customer since a time: how many times each of them liked a post of
// theirs, was in a group order they started that was completed, or signed
// in at a meetup they held; and how many of those times the account was
// new (levelNewSQL). Most times first.
func levelCrowd(ctx context.Context, q Querier, id int64, since, now time.Time) (times, byNew []int, err error) {
	rows, err := q.Query(ctx, `SELECT count(*), count(*) FILTER (WHERE `+levelNewSQL("w.at", 3)+`)
		FROM (
			SELECT l.customer_id AS id, l.created_at AS at FROM post_likes l JOIN posts p ON p.id = l.post_id
				WHERE p.author = 'customer' AND p.customer_id = $1 AND l.customer_id <> $1 AND l.created_at >= $2 AND l.created_at <= $4
			UNION ALL
			SELECT gp.customer_id, `+levelDoneAtSQL+` FROM group_carts g JOIN orders o ON o.id = g.order_id
					JOIN group_cart_payers gp ON gp.cart_id = g.id
				WHERE g.customer_id = $1 AND gp.customer_id <> $1 AND g.status = 'ordered' AND `+levelDoneSQL+`
					AND `+levelDoneAtSQL+` >= $2 AND `+levelDoneAtSQL+` <= $4
			UNION ALL
			SELECT x.customer_id, x.arrived_at FROM meetups m JOIN meetup_people x ON x.meetup_id = m.id
				WHERE m.host_kind = 'customer' AND m.customer_id = $1 AND m.status = 'done' AND x.customer_id <> $1
					AND x.arrived_at >= $2 AND x.arrived_at <= $4
		) w JOIN customers xc ON xc.id = w.id
		GROUP BY w.id ORDER BY 1 DESC, w.id`, id, since, levelNewDays, now)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n, fresh int
		if err := rows.Scan(&n, &fresh); err != nil {
			return nil, nil, err
		}
		times, byNew = append(times, n), append(byNew, fresh)
	}
	return times, byNew, rows.Err()
}

// levelSuspect looks at a score for what the platform wants looked into:
// points that came much faster than this customer's used to, spending
// that is mostly at one store that just opened, and points other people
// brought when those people are mostly new accounts or always the same
// few.
func levelSuspect(ctx context.Context, q Querier, r levels.Rules, id int64, facts []levelFactRow, s levels.Score, now time.Time) (LevelSuspect, error) {
	var out LevelSuspect
	week, before, crowd := now.AddDate(0, 0, -7), now.AddDate(0, 0, -97), now.AddDate(0, 0, -levelCrowdDays)
	prior := 0
	stores := map[int64]int{}
	spend := 0
	for i, f := range facts {
		pts := s.Lines[i].Pts
		// what the platform added by hand is not the customer's doing
		if pts <= 0 || f.At.After(now) || f.Kind == levels.KAdjust {
			continue
		}
		switch {
		case !f.At.Before(week):
			out.Week += pts
		case !f.At.Before(before):
			prior += pts
		}
		switch f.Kind {
		case levels.KOrder:
			stores[f.Store] += pts
			spend += pts
		case levels.KLikes, levels.KGroupHost, levels.KMeetupHost:
			if !f.At.Before(crowd) {
				out.CrowdPts += pts
			}
		}
	}
	out.Average = float64(prior) * 7 / 90
	if r.Suspect.Gain && out.Week >= r.Suspect.GainMin && float64(out.Week) >= float64(r.Suspect.GainTimes)*out.Average {
		out.Gain = true
	}
	if r.Suspect.Store && spend > 0 {
		var top int64
		for id, pts := range stores {
			if pts > stores[top] || pts == stores[top] && id < top {
				top = id
			}
		}
		if pts := stores[top]; top != 0 && pts >= levelStoreMin && pts*100 > r.Suspect.Share*spend {
			var opened time.Time
			var name string
			err := q.QueryRow(ctx, `SELECT coalesce(opened_at, created_at), name FROM branches WHERE id = $1`, top).Scan(&opened, &name)
			if err != nil && !isNoRows(err) {
				return out, err
			}
			if days := int(now.Sub(opened).Hours() / 24); err == nil && days < r.Suspect.StoreDays {
				out.Store, out.StoreID, out.StoreName, out.StoreDays, out.Share = true, top, name, max(days, 0), pts*100/spend
			}
		}
	}
	if r.Suspect.Crowd && out.CrowdPts >= r.Suspect.CrowdMin {
		times, byNew, err := levelCrowd(ctx, q, id, crowd, now)
		if err != nil {
			return out, err
		}
		out.CrowdPeople = len(times)
		for i, n := range times {
			out.CrowdTimes += n
			out.CrowdByNew += byNew[i]
			if i < r.Suspect.CrowdSame {
				out.CrowdByTop += n
			}
		}
		out.CrowdNew = out.CrowdByNew*100 > r.Suspect.CrowdShare*out.CrowdTimes
		out.CrowdSame = r.Suspect.CrowdSame > 0 && out.CrowdByTop*100 > r.Suspect.CrowdShare*out.CrowdTimes
	}
	return out, nil
}

// levelRow is customer_levels as the sums need it.
type levelRow struct {
	level              int
	levelAt, holdUntil time.Time
	warnAt             *time.Time
	topOK, topNo       *time.Time
	suspectAt          *time.Time
	suspectOK          *time.Time
	frozenUntil        *time.Time
	version            int
	computedAt         time.Time
}

func lockLevelRow(ctx context.Context, tx pgx.Tx, id int64, now time.Time) (levelRow, error) {
	var l levelRow
	if _, err := tx.Exec(ctx, `INSERT INTO customer_levels (customer_id, level_at, hold_until, computed_at) VALUES ($1, $2, $2, $2)
		ON CONFLICT DO NOTHING`, id, now); err != nil {
		return l, err
	}
	err := tx.QueryRow(ctx, `SELECT level, level_at, hold_until, warn_at, top_ok_at, top_no_at, suspect_at, suspect_ok_at, frozen_until, rules_version, computed_at
		FROM customer_levels WHERE customer_id = $1 FOR UPDATE`, id).
		Scan(&l.level, &l.levelAt, &l.holdUntil, &l.warnAt, &l.topOK, &l.topNo, &l.suspectAt, &l.suspectOK, &l.frozenUntil, &l.version, &l.computedAt)
	return l, err
}

// levelStep is what working a customer out is for.
type levelStep int

const (
	// the day's run: up when the score reaches more (DJ30)
	levelRun levelStep = iota
	// the month's review after it: down a level when it reaches less (DJ31)
	levelReview
	// 确认刷分: the level is what is left reaches, at once (DJ33)
	levelSpam
	// the platform said yes or no to the top level (DJ30)
	levelTop
)

// levelDone is what working a customer out did.
type levelDone struct {
	From, To int
	Growth   int
	Warned   bool
	// Coupons: upgrade coupons given with the levels gone up (DJ35)
	Coupons int
}

// recalcLevel works a customer's 成长值 and level out at now from their
// facts as they are kept, and writes them. now is the run's time, not the
// clock's: what happened after it waits for the next run.
func recalcLevel(ctx context.Context, tx pgx.Tx, r levels.Rules, ver int, id int64, now time.Time, step levelStep, by int64) (levelDone, error) {
	var done levelDone
	row, err := lockLevelRow(ctx, tx, id, now)
	if err != nil {
		return done, err
	}
	facts, err := loadLevelFacts(ctx, tx, r, id, now)
	if err != nil {
		return done, err
	}
	// worked out since the run's time already (the platform changed their
	// points while a review was going on), they keep what that counted: the
	// sums do not go back (review d70f746 B46-5)
	at := now
	if row.computedAt.After(at) {
		at = row.computedAt
	}
	score := r.Score(levelFactsOf(facts), at)
	reach := r.Reach(score)

	// a freeze that ended
	if row.frozenUntil != nil && !now.Before(*row.frozenUntil) {
		row.frozenUntil = nil
	}
	// marked by the system, unless the platform said "没问题" of late or
	// is deciding it now
	suspect := []string{}
	if row.suspectAt != nil {
		suspect = nil // kept as it is
	} else if step != levelSpam && (row.suspectOK == nil || !now.Before(row.suspectOK.AddDate(0, 0, levelOKDays))) {
		why, err := levelSuspect(ctx, tx, r, id, facts, score, now)
		if err != nil {
			return done, err
		}
		if suspect = why.reasons(); len(suspect) > 0 {
			row.suspectAt = &now
		}
	}

	st := levels.State{Level: min(row.level, len(r.Levels)), HoldUntil: row.holdUntil, WarnAt: row.warnAt,
		TopOK: row.topOK != nil, Frozen: row.frozenUntil != nil, Suspect: row.suspectAt != nil}
	done.From, done.Growth = row.level, score.Growth
	to, wait := r.Settle(st, reach)
	reason := "up"
	if to < row.level {
		// the rules have fewer levels now, and theirs is not one of them
		// (review d70f746 B46-15)
		reason = "rules"
	}
	switch step {
	case levelTop:
		reason = "top"
	case levelSpam:
		// what is left decides, with none of the care a review takes
		if reach < to {
			to, reason = reach, "spam"
			st.WarnAt = nil
		}
		// the top level is asked for again when they reach it again: the yes
		// was to points that turned out gamed (review d70f746 B46-21)
		if len(r.Levels) > 0 && to < len(r.Levels) {
			row.topOK = nil
		}
	case levelReview:
		st.Level = to
		var warn *time.Time
		if to, warn = r.Review(st, reach, now); to < st.Level {
			reason = "review"
		}
		done.Warned = warn != nil && (st.WarnAt == nil || !warn.Equal(*st.WarnAt))
		st.WarnAt = warn
	default:
		// rules changed and the score now reaches less: told at once, down
		// no sooner than a review 30 days on (DJ32)
		if row.version != ver && reach < to && st.WarnAt == nil && r.Notice && r.Window == "rolling" && !st.Frozen {
			st.WarnAt, done.Warned = &now, true
		}
	}
	// the top level turned down of late is not asked again yet
	if wait && row.topNo != nil && now.Before(row.topNo.AddDate(0, 0, levelOKDays)) {
		wait = false
	}
	done.To = to
	if to != row.level {
		row.levelAt = now
		if to > row.level {
			row.holdUntil = now.AddDate(0, 0, r.HoldDays)
			st.WarnAt = nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO level_changes (customer_id, from_level, to_level, growth, reason, by_admin, created_at)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6::bigint, 0), $7)`, id, row.level, to, score.Growth, reason, by, now); err != nil {
			return done, err
		}
	}
	scores, err := json.Marshal(score)
	if err != nil {
		return done, err
	}
	sql := `UPDATE customer_levels SET growth = $2, scores = $3, orders = $4, reviews = $5, reach = $6, level = $7, level_at = $8,
		hold_until = $9, warn_at = $10, top_wait = $11, top_ok_at = $15, frozen_until = $12, frozen_reason = CASE WHEN $12::timestamptz IS NULL THEN '' ELSE frozen_reason END,
		rules_version = $13, computed_at = $14`
	args := []any{id, score.Growth, scores, score.Orders, score.Reviews, reach, to, row.levelAt, row.holdUntil, st.WarnAt, wait,
		row.frozenUntil, ver, at, row.topOK}
	if suspect != nil {
		sql += fmt.Sprintf(`, suspect = $%d, suspect_at = $%d`, len(args)+1, len(args)+2)
		args = append(args, suspect, row.suspectAt)
	}
	if step == levelReview {
		sql += fmt.Sprintf(`, reviewed_on = $%d`, len(args)+1)
		args = append(args, levels.Day(now))
	}
	if _, err = tx.Exec(ctx, sql+` WHERE customer_id = $1`, args...); err != nil {
		return done, err
	}
	// what the customer is told (DJ36), where levels are shown to them
	st.Level, st.HoldUntil = to, row.holdUntil
	if err := tellLevelMoved(ctx, tx, r, id, done, reason, st, reach, now); err != nil {
		return done, err
	}
	// the upgrade coupons of the levels gone up through (DJ35), after the
	// message that says so
	if to > row.level {
		if done.Coupons, err = giveLevelUps(ctx, tx, r, id, row.level, to, now); err != nil {
			return done, err
		}
	}
	return done, tellLevelMinus(ctx, tx, r, id, now)
}

// LevelRecalc reads one customer's facts again and works them out at now:
// what the day's run does for each customer, and what the platform's own
// changes to one customer do at once (DJ30).
func (a *App) LevelRecalc(ctx context.Context, customerID int64, now time.Time) error {
	r, ver, err := levelRules(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM level_dirty WHERE customer_id = $1`, customerID); err != nil {
			return err
		}
		if err := syncLevelFacts(ctx, tx, r, customerID, now); err != nil {
			return err
		}
		_, err := recalcLevel(ctx, tx, r, ver, customerID, now, levelRun, 0)
		return err
	})
}

// LevelRunResult is what a run did.
type LevelRunResult struct {
	// People worked out, of whom Ups went up; at a review Downs went down
	// and Warned were told the next one takes a level
	People int `json:"people"`
	Ups    int `json:"ups"`
	Downs  int `json:"downs"`
	Warned int `json:"warned"`
	// Coupons: level coupons given, those of going up and the month's (DJ35)
	Coupons int `json:"coupons"`
	// Left: still to work out (a run stops after a while and goes on at
	// the worker's next turn)
	Left int `json:"left"`
}

// levelRunFor is how long one turn of a run works before it lets the
// worker's other tasks have theirs.
const levelRunFor = 30 * time.Second

// LevelDaily is the worker's task (level_daily): once a day, at the
// rules' hour in Manila, everyone something changed for is worked out
// (DJ30); after the month's first run, the review (DJ31) and the month's
// coupons (DJ35). A turn that could not
// finish goes on at the next.
func (a *App) LevelDaily(ctx context.Context) (int, error) {
	res, err := a.LevelDailyAt(ctx, time.Now())
	return res.People, err
}

// LevelDailyAt is LevelDaily at a time.
func (a *App) LevelDailyAt(ctx context.Context, clock time.Time) (LevelRunResult, error) {
	var res LevelRunResult
	r, ver, err := levelRules(ctx, a.DB)
	if err != nil || r.Mode == "off" {
		return res, err
	}
	run := r.LastRun(clock)
	day := levels.Day(run)
	var runID int64
	var finished *time.Time
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, finished_at FROM level_runs WHERE kind = 'daily' AND day = $1`, day).Scan(&runID, &finished)
		if !isNoRows(err) {
			return err
		}
		// the run begins: once, those nothing touched but whose numbers
		// move with time are put with those to work out
		err = tx.QueryRow(ctx, `INSERT INTO level_runs (kind, day) VALUES ('daily', $1)
			ON CONFLICT (kind, day) WHERE kind <> 'manual' DO NOTHING RETURNING id`, day).Scan(&runID)
		if isNoRows(err) {
			return tx.QueryRow(ctx, `SELECT id, finished_at FROM level_runs WHERE kind = 'daily' AND day = $1`, day).Scan(&runID, &finished)
		}
		if err != nil {
			return err
		}
		return markLevelsDue(ctx, tx, r, run)
	})
	if err != nil {
		return res, err
	}
	// those who cannot be worked out are tried again at the next turn, and
	// hold up neither the others nor what follows (review d70f746 B46-12)
	var failed error
	if finished == nil {
		var stuck int
		res, stuck, err = a.runLevels(ctx, r, ver, run, time.Now().Add(levelRunFor))
		if _, e := a.DB.Exec(ctx, `UPDATE level_runs SET people = people + $2, ups = ups + $3, coupons = coupons + $5,
			finished_at = CASE WHEN $4 THEN now() ELSE NULL END WHERE id = $1 AND finished_at IS NULL`,
			runID, res.People, res.Ups, err == nil && res.Left == 0, res.Coupons); e != nil {
			return res, errors.Join(err, e)
		}
		if res.Left > stuck {
			return res, err
		}
		failed = err
	}
	// the review follows the run of the 1st, or the first one there is that
	// month (review d70f746 B46-11: the worker down on the 1st, or a run
	// that took the day, left the month without one). Levels switched on
	// for the first time wait for the 1st, and so do rules that only this
	// month began to count the last 12 months only (review bea0966 B46…B48-7:
	// changed on the 15th, people went down that night)
	if r.Window == "rolling" {
		month := levelMonth(run)
		due := run.In(levels.Manila).Day() == 1
		if !due {
			first, err := time.ParseInLocation("2006-01-02", month, levels.Manila)
			if err != nil {
				return res, errors.Join(failed, err)
			}
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM level_runs WHERE kind = 'daily' AND day < $1::date)
				AND coalesce((SELECT l.rules->>'window' FROM level_rule_log l WHERE l.created_at < $2 ORDER BY l.id DESC LIMIT 1), $3) = 'rolling'`,
				month, first.Add(time.Duration(r.Hour)*time.Hour), levels.Default().Window).Scan(&due); err != nil {
				return res, errors.Join(failed, err)
			}
		}
		if due {
			rev, stuck, err := a.reviewLevels(ctx, r, ver, month, run, time.Now().Add(levelRunFor))
			res.People, res.Downs, res.Warned, res.Left = res.People+rev.People, rev.Downs, rev.Warned, res.Left+rev.Left
			failed = errors.Join(failed, err)
			if rev.Left > stuck {
				return res, failed
			}
		}
	}
	// the month's coupons follow, for the levels as the review left them
	given, left, err := a.monthLevelCoupons(ctx, r, run, time.Now().Add(levelRunFor))
	res.Coupons, res.Left = res.Coupons+given, res.Left+left
	return res, errors.Join(failed, err)
}

// markLevelsDue puts with those to work out the customers nothing touched
// but whose numbers move with time: a fact left the window, a freeze
// ended; and on Mondays everyone, so that a change no table told of is
// found within the week (§14.2).
func markLevelsDue(ctx context.Context, tx pgx.Tx, r levels.Rules, run time.Time) error {
	if _, err := tx.Exec(ctx, `INSERT INTO level_dirty (customer_id, at)
		SELECT DISTINCT customer_id, $1::timestamptz FROM growth_facts
			WHERE at >= $1::timestamptz - make_interval(days => $2 + 2) AND at < $1::timestamptz - make_interval(days => $2)
		UNION SELECT customer_id, $1 FROM customer_levels WHERE frozen_until <= $1
		ON CONFLICT DO NOTHING`, run, levels.WindowDays); err != nil {
		return err
	}
	if run.In(levels.Manila).Weekday() != time.Monday {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO level_dirty (customer_id, at)
		SELECT customer_id, $1::timestamptz FROM customer_levels
		UNION SELECT DISTINCT o.customer_id, $1 FROM orders o WHERE o.customer_id IS NOT NULL AND `+levelDoneSQL+`
			AND `+levelDoneAtSQL+` >= $2
		ON CONFLICT DO NOTHING`, run, levelSince(r, run))
	return err
}

// runLevels works out everyone put with those to work out up to the run's
// time, one customer a transaction, until none is left or until stop. Two
// workers take different customers. It says how many could not be worked out.
func (a *App) runLevels(ctx context.Context, r levels.Rules, ver int, run, stop time.Time) (LevelRunResult, int, error) {
	var res LevelRunResult
	failed := []int64{}
	var firstErr error
	for ctx.Err() == nil && time.Now().Before(stop) {
		var id int64
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			// saved meanwhile, the rules put everyone with those to work out
			// again: not one more of them by the old ones (review d70f746 B46-1)
			if err := levelRulesStill(ctx, tx, ver); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `DELETE FROM level_dirty WHERE customer_id = (SELECT customer_id FROM level_dirty
					WHERE at <= $1 AND NOT (customer_id = ANY($2)) ORDER BY at, customer_id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING customer_id`, run, failed).Scan(&id)
			if err != nil {
				return err
			}
			if err := syncLevelFacts(ctx, tx, r, id, run); err != nil {
				return err
			}
			done, err := recalcLevel(ctx, tx, r, ver, id, run, levelRun, 0)
			if err == nil && done.To > done.From {
				res.Ups++
				res.Coupons += done.Coupons
			}
			return err
		})
		if isNoRows(err) || errors.Is(err, errLevelRulesMoved) {
			break
		}
		if err != nil {
			// this one waits for the next turn; the others go on
			if firstErr == nil {
				firstErr = fmt.Errorf("customer %d: %w", id, err)
			}
			if id == 0 || len(failed) >= 100 {
				break
			}
			failed = append(failed, id)
			continue
		}
		res.People++
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM level_dirty WHERE at <= $1`, run).Scan(&res.Left); err != nil {
		return res, 0, errors.Join(firstErr, err)
	}
	return res, len(failed), firstErr
}

// errLevelRulesMoved: the rules were saved while a run was going on.
var errLevelRulesMoved = errors.New("the levels' rules were saved meanwhile")

// levelRulesStill holds the rules a run goes by, for one customer of it:
// saving others waits for the end of it, or the run stops here and its next
// turn reads them.
func levelRulesStill(ctx context.Context, tx pgx.Tx, ver int) error {
	var now int
	if err := tx.QueryRow(ctx, `SELECT version FROM level_rules WHERE id = 1 FOR SHARE`).Scan(&now); err != nil && !isNoRows(err) {
		return err
	}
	if now != ver {
		return errLevelRulesMoved
	}
	return nil
}

// reviewLevels is the month's review (DJ31): everyone above the first
// level, once a month, after the month's first run. day is the 1st. It says
// how many could not be reviewed.
func (a *App) reviewLevels(ctx context.Context, r levels.Rules, ver int, day string, run, stop time.Time) (LevelRunResult, int, error) {
	var res LevelRunResult
	var runID int64
	var finished *time.Time
	if err := a.DB.QueryRow(ctx, `INSERT INTO level_runs (kind, day) VALUES ('review', $1)
		ON CONFLICT (kind, day) WHERE kind <> 'manual' DO UPDATE SET day = excluded.day RETURNING id, finished_at`, day).Scan(&runID, &finished); err != nil {
		return res, 0, err
	}
	if finished != nil {
		return res, 0, nil
	}
	failed := []int64{}
	var firstErr error
	for ctx.Err() == nil && time.Now().Before(stop) {
		var id int64
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			if err := levelRulesStill(ctx, tx, ver); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `SELECT customer_id FROM customer_levels WHERE level > 1 AND (reviewed_on IS NULL OR reviewed_on < $1)
				AND NOT (customer_id = ANY($2)) ORDER BY customer_id LIMIT 1 FOR UPDATE SKIP LOCKED`, day, failed).Scan(&id)
			if err != nil {
				return err
			}
			done, err := recalcLevel(ctx, tx, r, ver, id, run, levelReview, 0)
			if err != nil {
				return err
			}
			if done.To < done.From {
				res.Downs++
			}
			if done.Warned {
				res.Warned++
			}
			return nil
		})
		if isNoRows(err) || errors.Is(err, errLevelRulesMoved) {
			break
		}
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("customer %d: %w", id, err)
			}
			if id == 0 || len(failed) >= 100 {
				break
			}
			failed = append(failed, id)
			continue
		}
		res.People++
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_levels WHERE level > 1 AND (reviewed_on IS NULL OR reviewed_on < $1)`,
		day).Scan(&res.Left); err != nil {
		return res, 0, errors.Join(firstErr, err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE level_runs SET people = people + $2, downs = downs + $3, warned = warned + $4,
		finished_at = CASE WHEN $5 THEN now() ELSE NULL END WHERE id = $1 AND finished_at IS NULL`,
		runID, res.People, res.Downs, res.Warned, firstErr == nil && res.Left == 0); err != nil {
		return res, 0, errors.Join(firstErr, err)
	}
	return res, len(failed), firstErr
}
