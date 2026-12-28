package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 关注的通知 (docs/FOLLOW_DESIGN.md §12). Three things are said, and no more:
//
//   - new followers, in one notice for those of a while ("阿杰、Maria 等 3 人
//     关注了你", GS60): the sweep writes it, so ten who follow in ten minutes
//     are one line, and one not read yet takes the next ones in. Someone who
//     follows the same account again is not told of twice (GS10). Pushed only
//     where the customer switched that on, and then once a day;
//   - two who follow each other, each told once, whatever they do after (GS64);
//   - a new post of an account marked "特别关注", pushed (GS62): one an
//     account a day, so many a day together as the rules say, never between
//     ten at night and eight on the reader's clock; what was written at night
//     goes out in the morning.
//
// A new post of anyone else followed is the red dot on "关注" alone (GS61).

const (
	followSweepInterval = 10 * time.Minute
	// followPushFresh: a post older than this is no news to push; longer
	// than the night, so what was written after ten goes out at eight
	followPushFresh = 12 * time.Hour
	// the hours nothing is pushed in, on the reader's clock (GS62)
	followQuietFrom, followQuietTo = 22, 8
	// followSweepMax: the accounts told, and the pushes looked at, in one turn
	followSweepMax = 500
	// followFansLink is where the notice of new followers leads
	followFansLink = "/plaza/following/list?tab=fans"
)

// FollowSweep is the worker's task: the new followers told, the new posts of
// "特别关注" pushed, and accounts whose new followers look made up listed for
// the platform (follow_admin.go). It answers how many notices and pushes
// went out.
func (a *App) FollowSweep(ctx context.Context) (int, error) { return a.followSweepAt(ctx, time.Now()) }

func (a *App) followSweepAt(ctx context.Context, now time.Time) (int, error) {
	// three things apart: one that fails does not keep the others from
	// their turn (review bea0966 B56-16)
	return taskSteps(
		func(ctx context.Context) (int, error) { return a.tellNewFans(ctx, now) },
		func(ctx context.Context) (int, error) { return a.pushStarred(ctx, now) },
		// and who gained followers that look made up, for the platform to see (GS81)
		func(ctx context.Context) (int, error) {
			_, err := a.FollowScan(ctx)
			return 0, err
		})(ctx)
}

// fansNotice is the notice of new followers: the two newest by name, and
// how many they are.
func fansNotice(names []string, n int) Message {
	m := Message{Kind: "community", Link: followFansLink, Args: map[string]string{"a": names[0], "n": strconv.Itoa(n)}}
	switch {
	case n == 1 || len(names) == 1:
		m.Key, m.Title, m.TitleEn = "fo.fan1", names[0]+" 关注了你", names[0]+" followed you"
	case n == 2:
		m.Key, m.Args["b"] = "fo.fan2", names[1]
		m.Title, m.TitleEn = names[0]+"、"+names[1]+" 关注了你", names[0]+" and "+names[1]+" followed you"
	default:
		m.Key, m.Args["b"], m.Args["m"] = "fo.fans", names[1], strconv.Itoa(n-2)
		m.Title = fmt.Sprintf("%s、%s 等 %d 人关注了你", names[0], names[1], n)
		m.TitleEn = fmt.Sprintf("%s, %s and %d more followed you", names[0], names[1], n-2)
	}
	return m
}

// fansPush is the same on a device.
func fansPush(m Message) PushMessage {
	p := PushMessage{TitleKey: "sys.push.follow." + m.Key[len("fo."):], Tag: "follow-fans", URL: followFansLink}
	for _, k := range []string{"a", "b", "n", "m"} {
		if v, ok := m.Args[k]; ok {
			p.Args = append(p.Args, k, v)
		}
	}
	return p
}

// shownNameSQL is a customer's (c) name as a notice says it: PostFace's
// shownName in a query. An account of the platform that follows is told of as
// anyone (docs/OPS_API_DESIGN.md YY17), with its label in front where that
// shows everywhere (YY12).
var shownNameSQL = `(CASE WHEN c.ops_at IS NOT NULL AND c.ops_label = '` + OpsLabelEverywhere + `'
	THEN coalesce(nullif(c.ops_label_text, ''), '` + OpsLabelTexts[0] + `') || ' · ' ELSE '' END || coalesce(nullif(c.nickname, ''), '食客'))`

// tellNewFans writes the notices of new followers. An account it fails for
// waits for the next turn; the others are told in this one.
func (a *App) tellNewFans(ctx context.Context, now time.Time) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT target_id FROM customer_follows WHERE told_at IS NULL ORDER BY target_id LIMIT $1`, followSweepMax)
	if err != nil {
		return 0, err
	}
	targets, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	told := 0
	var failed []error
	for _, id := range targets {
		var push *PushMessage
		// said: this account was told, once the transaction stands (it may
		// be run again; review bea0966 B56-15)
		var said bool
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			push, said = nil, false
			// the account's own row first: one sweep at a time for it, and
			// in step with a follow that makes two mutual (tellMutual)
			var notify, wantPush, gone bool
			var pushedAt *time.Time
			err := tx.QueryRow(ctx, `SELECT p.fans_notify, c.fans_push, p.fans_pushed_at, p.off_at IS NOT NULL OR c.closed_at IS NOT NULL
				FROM community_profiles p JOIN customers c ON c.id = p.customer_id WHERE p.customer_id=$1 FOR UPDATE OF p`, id).
				Scan(&notify, &wantPush, &pushedAt, &gone)
			if err != nil && !isNoRows(err) {
				return err
			}
			gone = gone || isNoRows(err)
			// told or not, they are not looked at again: one who switches
			// the notices on later is told of who follows from then
			rows, err := tx.Query(ctx, `WITH told AS (UPDATE customer_follows f SET told_at = $2 WHERE f.target_id=$1 AND f.told_at IS NULL
					RETURNING f.follower_id, f.created_at)
				SELECT `+shownNameSQL+` FROM told JOIN customers c ON c.id = told.follower_id
				WHERE c.closed_at IS NULL
					-- who followed this account before is not news (GS10)
					AND (SELECT count(*) FROM follow_log l WHERE l.customer_id = told.follower_id AND l.target_customer = $1 AND l.followed) < 2
				ORDER BY told.created_at DESC, told.follower_id DESC`, id, now)
			if err != nil {
				return err
			}
			names, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil || gone || !notify || len(names) == 0 {
				return err
			}
			n := len(names)
			// one not read yet takes these in, and is the newest again
			var old int64
			var args map[string]string
			err = tx.QueryRow(ctx, `SELECT id, msg_args FROM customer_messages WHERE customer_id=$1 AND kind = 'community'
				AND msg_key IN ('fo.fan1', 'fo.fan2', 'fo.fans') AND read_at IS NULL ORDER BY id DESC LIMIT 1 FOR UPDATE`, id).Scan(&old, &args)
			if err != nil && !isNoRows(err) {
				return err
			}
			if !isNoRows(err) {
				was, _ := strconv.Atoi(args["n"])
				n += max(was, 1)
				for _, k := range []string{"a", "b"} {
					if args[k] != "" {
						names = append(names, args[k])
					}
				}
				if _, err := tx.Exec(ctx, `DELETE FROM customer_messages WHERE id=$1`, old); err != nil {
					return err
				}
			}
			m := fansNotice(names, n)
			if err := tell(ctx, tx, id, m); err != nil {
				return err
			}
			said = true
			if !wantPush || (pushedAt != nil && now.Sub(*pushedAt) < 24*time.Hour) {
				return nil
			}
			p := fansPush(m)
			push = &p
			_, err = tx.Exec(ctx, `UPDATE community_profiles SET fans_pushed_at = $2 WHERE customer_id=$1`, id, now)
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return told, err
			}
			failed = append(failed, fmt.Errorf("new followers of customer %d: %w", id, err))
			continue
		}
		if said {
			told++
		}
		if push != nil {
			// a push that fails is not tried again: the notice is there
			_ = a.pushCustomer(ctx, id, *push)
		}
	}
	return told, errors.Join(failed...)
}

// tellMutual tells two who now follow each other, each once (GS64), in the
// transaction of the follow that made it so: me followed other, who follows
// me. That follow is then not told of again as a new follower.
func tellMutual(ctx context.Context, tx pgx.Tx, me, other int64) error {
	tag, err := tx.Exec(ctx, `INSERT INTO follow_mutuals (low_id, high_id) VALUES (least($1::bigint, $2::bigint), greatest($1::bigint, $2::bigint))
		ON CONFLICT DO NOTHING`, me, other)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_follows SET told_at = now() WHERE follower_id=$1 AND target_id=$2`, me, other); err != nil {
		return err
	}
	for _, pair := range [][2]int64{{me, other}, {other, me}} {
		var notify bool
		var name, handle string
		err := tx.QueryRow(ctx, `SELECT mine.fans_notify AND mine.off_at IS NULL, `+shownNameSQL+`, them.handle
			FROM community_profiles mine, community_profiles them JOIN customers c ON c.id = them.customer_id
			WHERE mine.customer_id=$1 AND them.customer_id=$2`, pair[0], pair[1]).Scan(&notify, &name, &handle)
		if isNoRows(err) || (err == nil && !notify) {
			continue
		}
		if err != nil {
			return err
		}
		if err := tell(ctx, tx, pair[0], Message{Kind: "community", Key: "fo.mutual", Args: map[string]string{"name": name},
			Title: "你和 " + name + " 互相关注了", TitleEn: "You and " + name + " follow each other", Link: "/u/" + handle}); err != nil {
			return err
		}
	}
	return nil
}

// starNews is a new post of an account a customer marked "特别关注".
type starNews struct {
	reader int64
	// the follow it is of: a person, or the brand the store was followed at
	person, brand int64
	post          int64
	name          string
	at            time.Time
}

// pushStarred pushes the new posts of the accounts marked "特别关注" (GS62):
// so many customers looked at a time, until all were, or until enough went
// out for one turn. Those who had their day's, and those asleep, do not
// stand in the way of the others (review bea0966 B56-12).
func (a *App) pushStarred(ctx context.Context, now time.Time) (int, error) {
	if a.pushSender("web") == nil {
		return 0, nil
	}
	rules, err := readFollowRules(ctx, a.DB)
	if err != nil || rules.PushDay <= 0 {
		return 0, err
	}
	// how many pushes of "特别关注" a customer (r) had since $2: a head office
	// brand kept at several outlets is one, and was pushed once. They are
	// counted by whom they were of, not by when: those of one turn are
	// written down at one time (review bea0966 B56-1)
	const had = `((SELECT count(*) FROM customer_follows f WHERE f.follower_id = r.id AND f.pushed_at > $2)
		+ (SELECT count(DISTINCT coalesce(-b.chain_brand_id, b.id)) FROM customer_favorites f JOIN brands b ON b.id = f.brand_id
			WHERE f.customer_id = r.id AND f.pushed_at > $2))`
	pushed := 0
	var failed []error
	zones := map[int64]*time.Location{}
	for after := int64(0); pushed < followSweepMax; {
		// who may be pushed to at all, and how many they had
		var ids []int64
		today := map[int64]int{}
		last := after
		if err := rowsEach(ctx, a.DB, `SELECT r.id, `+had+` FROM customers r
			WHERE r.id > $1 AND r.star_push AND r.closed_at IS NULL AND EXISTS (SELECT 1 FROM customer_devices d WHERE d.customer_id = r.id)
				AND (r.id IN (SELECT f.follower_id FROM customer_follows f WHERE f.starred)
					OR r.id IN (SELECT f.customer_id FROM customer_favorites f WHERE f.starred))
			ORDER BY r.id LIMIT $3`, []any{after, now.Add(-24 * time.Hour), followSweepMax}, func(r pgx.Rows) error {
			var n int
			if err := r.Scan(&last, &n); err != nil {
				return err
			}
			if n < rules.PushDay {
				ids, today[last] = append(ids, last), n
			}
			return nil
		}); err != nil {
			return pushed, errors.Join(append(failed, err)...)
		}
		if last == after {
			break
		}
		after = last
		by, err := a.starNewsOf(ctx, ids, now)
		if err != nil {
			return pushed, errors.Join(append(failed, err)...)
		}
		for _, id := range ids {
			if len(by[id]) == 0 {
				continue
			}
			n, err := a.pushStarredTo(ctx, id, by[id], rules.PushDay-today[id], now, zones)
			pushed += n
			if err != nil {
				if ctx.Err() != nil {
					return pushed, err
				}
				failed = append(failed, fmt.Errorf("starred posts of customer %d: %w", id, err))
			}
		}
	}
	return pushed, errors.Join(failed...)
}

// starNewsOf reads the newest post of each account some customers marked
// "特别关注" that is fresh, not pushed yet, of one that pushed nothing to
// them for a day, and theirs to read: each customer's, the newest first.
func (a *App) starNewsOf(ctx context.Context, ids []int64, now time.Time) (map[int64][]starNews, error) {
	by := map[int64][]starNews{}
	if len(ids) == 0 {
		return by, nil
	}
	fresh, day := now.Add(-followPushFresh), now.Add(-24*time.Hour)
	// what a reader may open of each: as their page "关注" has it (followedOf)
	if err := rowsEach(ctx, a.DB, `SELECT f.follower_id, f.target_id, p.id, p.publish_at, coalesce(nullif(tc.nickname, ''), '食客')
		FROM customer_follows f
			JOIN community_profiles tp ON tp.customer_id = f.target_id AND tp.off_at IS NULL AND tp.visibility <> 'self'
			JOIN customers tc ON tc.id = f.target_id AND tc.closed_at IS NULL
			JOIN LATERAL (SELECT p.id, p.publish_at FROM posts p WHERE p.customer_id = f.target_id AND `+followPersonPostSQL+`
				AND p.publish_at > $1 AND p.publish_at <= $3 AND p.publish_at > coalesce(f.starred_at, f.created_at)
				AND (f.pushed_at IS NULL OR p.publish_at > f.pushed_at)
				ORDER BY p.publish_at DESC, p.id DESC LIMIT 1) p ON true
		WHERE f.follower_id = ANY($4) AND f.starred AND (f.pushed_at IS NULL OR f.pushed_at <= $2)
			AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = f.follower_id AND k.blocked_id = f.target_id)
				OR (k.customer_id = f.target_id AND k.blocked_id = f.follower_id))`, []any{fresh, day, now, ids}, func(r pgx.Rows) error {
		var n starNews
		err := r.Scan(&n.reader, &n.person, &n.post, &n.at, &n.name)
		by[n.reader] = append(by[n.reader], n)
		return err
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT f.customer_id, f.brand_id, p.id, p.publish_at, p.name
		FROM customer_favorites f
			JOIN brands fb ON fb.id = f.brand_id
			JOIN LATERAL (SELECT p.id, p.publish_at, CASE WHEN ob.is_main AND ob.chain_brand_id IS NULL THEN b.name ELSE ob.name END AS name
				FROM posts p JOIN brands ob ON ob.id = p.brand_id JOIN branches b ON b.id = ob.branch_id
				WHERE (ob.id = fb.id OR (fb.chain_brand_id IS NOT NULL AND ob.chain_brand_id = fb.chain_brand_id))
					AND ob.status = 'active' AND b.deleted_at IS NULL AND `+followBrandPostSQL+`
					AND p.publish_at > $1 AND p.publish_at <= $3 AND p.publish_at > coalesce(f.starred_at, f.created_at)
					AND (f.pushed_at IS NULL OR p.publish_at > f.pushed_at)
					AND NOT EXISTS (SELECT 1 FROM customer_hidden_brands h WHERE h.customer_id = f.customer_id AND h.brand_id = ob.id)
					AND NOT EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = ob.branch_id
						AND ma.until > now() AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned')
				ORDER BY p.publish_at DESC, p.id DESC LIMIT 1) p ON true
		WHERE f.customer_id = ANY($4) AND f.starred AND (f.pushed_at IS NULL OR f.pushed_at <= $2)`, []any{fresh, day, now, ids}, func(r pgx.Rows) error {
		var n starNews
		err := r.Scan(&n.reader, &n.brand, &n.post, &n.at, &n.name)
		by[n.reader] = append(by[n.reader], n)
		return err
	}); err != nil {
		return nil, err
	}
	for _, list := range by {
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].at.After(list[j].at) || list[i].at.Equal(list[j].at) && list[i].post > list[j].post
		})
	}
	return by, nil
}

// pushStarredTo pushes a customer what is new, so many (left) at most, unless
// it is night where they are.
func (a *App) pushStarredTo(ctx context.Context, reader int64, list []starNews, left int, now time.Time, zones map[int64]*time.Location) (int, error) {
	loc, err := a.customerZone(ctx, reader, zones)
	if err != nil || quietLeft(now, loc, followQuietFrom, followQuietTo) > 0 {
		return 0, err
	}
	day := now.Add(-24 * time.Hour)
	pushed := 0
	posts := map[int64]bool{}
	for _, n := range list {
		if pushed >= left {
			break
		}
		if posts[n.post] {
			continue
		}
		// the follow takes the push: nothing else does for a day
		var tag pgconn.CommandTag
		if n.person != 0 {
			tag, err = a.DB.Exec(ctx, `UPDATE customer_follows SET pushed_at = $3 WHERE follower_id=$1 AND target_id=$2 AND starred
				AND (pushed_at IS NULL OR pushed_at <= $4)`, reader, n.person, now, day)
		} else {
			// a head office brand kept at more than one outlet is one account
			tag, err = a.DB.Exec(ctx, `UPDATE customer_favorites f SET pushed_at = $3 WHERE f.customer_id=$1 AND f.starred
				AND (f.pushed_at IS NULL OR f.pushed_at <= $4)
				AND f.brand_id IN (SELECT ob.id FROM brands ob, brands me WHERE me.id = $2
					AND (ob.id = me.id OR (me.chain_brand_id IS NOT NULL AND ob.chain_brand_id = me.chain_brand_id)))`, reader, n.brand, now, day)
		}
		if err != nil {
			return pushed, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		posts[n.post] = true
		pushed++
		_ = a.pushCustomer(ctx, reader, PushMessage{TitleKey: "sys.push.follow.star", Args: []string{"name", n.name},
			Tag: "follow-post-" + strconv.FormatInt(n.post, 10), URL: "/p/" + strconv.FormatInt(n.post, 10)})
	}
	return pushed, nil
}

// customerZone is the clock a customer lives by, as near as is known: their
// city's in the plaza, else their phone number's country's.
func (a *App) customerZone(ctx context.Context, customerID int64, plazas map[int64]*time.Location) (*time.Location, error) {
	var plaza int64
	var phone string
	err := a.DB.QueryRow(ctx, `SELECT coalesce(p.plaza_id, 0), c.phone FROM customers c
		LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID).Scan(&plaza, &phone)
	if err != nil {
		return time.UTC, err
	}
	zone := func(cc string, lat, lng float64) *time.Location {
		if cc != "" {
			if l, err := time.LoadLocation(TimezoneOf(cc, lat, lng)); err == nil {
				return l
			}
		}
		return time.UTC
	}
	if plaza == 0 {
		return zone(phoneCountry(phone), 0, 0), nil
	}
	if l, ok := plazas[plaza]; ok {
		return l, nil
	}
	p, err := loadPlaza(ctx, a.DB, plaza)
	if err == errPlazaNotFound {
		return zone(phoneCountry(phone), 0, 0), nil
	}
	if err != nil {
		return time.UTC, err
	}
	l := zone(p.Country, 0, 0)
	if p.Center != nil {
		l = zone(p.Country, p.Center[0], p.Center[1])
	}
	plazas[plaza] = l
	return l, nil
}

// SetFollowPush switches one of the two pushes of following (GS65): "fans"
// for new followers, "star" for the new posts of "特别关注".
func (a *App) SetFollowPush(ctx context.Context, customerID int64, which string, on bool) error {
	col := map[string]string{"fans": "fans_push", "star": "star_push"}[which]
	if col == "" {
		return ErrValidation("no such switch")
	}
	_, err := a.DB.Exec(ctx, `UPDATE customers SET `+col+`=$2 WHERE id=$1`, customerID, on)
	return err
}
