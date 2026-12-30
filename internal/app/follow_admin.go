package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 社区 → 关注 in the platform's back office (docs/FOLLOW_DESIGN.md §15): the
// rules and who changed them (GS80, GS85), accounts whose new followers look
// made up and what the platform decides about them (GS81, GS82), one who
// follows to pester kept from following for a while (GS72, GS83), accounts
// left out of "推荐关注" (GS59). The platform reads and decides; it never
// writes a number of followers and never follows for anyone (GS84).

// ---- the rules ----

// FollowDiff is one number of the rules that was changed.
type FollowDiff struct {
	K    string `json:"k"`
	From any    `json:"from"`
	To   any    `json:"to"`
}

// FollowChange is one saving of the rules.
type FollowChange struct {
	At      time.Time    `json:"at"`
	By      string       `json:"by"`
	Changes []FollowDiff `json:"changes"`
}

// FollowRulesPage is what the rules' tab shows.
type FollowRulesPage struct {
	Rules    FollowRules    `json:"rules"`
	Defaults FollowRules    `json:"defaults"`
	Log      []FollowChange `json:"log"`
	// SweptAt: when the notices and pushes last went out
	SweptAt *time.Time `json:"swept_at,omitempty"`
}

func (r FollowRules) check() error {
	in := func(name string, v, lo, hi int) error {
		if v < lo || v > hi {
			return ErrValidation(fmt.Sprintf("%s is between %d and %d", name, lo, hi))
		}
		return nil
	}
	for _, err := range []error{
		in("max", r.Max, 1, 10000), in("day", r.Day, 1, 1000), in("new_day", r.NewDay, 1, 1000), in("new_days", r.NewDays, 0, 90),
		in("hour", r.Hour, 1, 1000), in("again", r.Again, 1, 20), in("star", r.Star, 0, 200),
		// half of "推荐" at least is the city's own (GS40)
		in("mix", r.Mix, 0, 3), in("mix_hours", r.MixHours, 1, 720), in("feed_days", r.FeedDays, 1, 90), in("push_day", r.PushDay, 0, 20),
		in("suspect_day", r.SuspectDay, 5, followSuspectFans), in("suspect_share", r.SuspectShare, 50, 100), in("suspect_ring", r.SuspectRing, 3, followSuspectFans),
		in("fake_days", r.FakeDays, 0, 365),
	} {
		if err != nil {
			return err
		}
	}
	if r.NewDay > r.Day {
		return ErrValidation("a new account follows no more a day than the others")
	}
	return nil
}

func followDiff(old, r FollowRules) []FollowDiff {
	out := []FollowDiff{}
	add := func(k string, from, to any) {
		if from != to {
			out = append(out, FollowDiff{k, from, to})
		}
	}
	add("max", old.Max, r.Max)
	add("day", old.Day, r.Day)
	add("new_day", old.NewDay, r.NewDay)
	add("new_days", old.NewDays, r.NewDays)
	add("hour", old.Hour, r.Hour)
	add("again", old.Again, r.Again)
	add("star", old.Star, r.Star)
	add("mix", old.Mix, r.Mix)
	add("mix_hours", old.MixHours, r.MixHours)
	add("feed_days", old.FeedDays, r.FeedDays)
	add("push_day", old.PushDay, r.PushDay)
	add("suspect_day", old.SuspectDay, r.SuspectDay)
	add("suspect_share", old.SuspectShare, r.SuspectShare)
	add("suspect_ring", old.SuspectRing, r.SuspectRing)
	add("fake_days", old.FakeDays, r.FakeDays)
	add("paused", old.Paused, r.Paused)
	return out
}

// FollowRulesOf answers the rules and their last changes.
func (a *App) FollowRulesOf(ctx context.Context) (*FollowRulesPage, error) {
	r, err := readFollowRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &FollowRulesPage{Rules: r, Defaults: defaultFollowRules(), Log: []FollowChange{}}
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT last_ok_at FROM worker_tasks WHERE task = 'follow_sweep')`).Scan(&out.SweptAt); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT l.created_at, u.username, l.detail->'changes' FROM admin_audit_logs l JOIN users u ON u.id = l.admin_id
		WHERE l.action = 'community.follow_rules' ORDER BY l.id DESC LIMIT 10`, nil, func(rows pgx.Rows) error {
		var c FollowChange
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

// SaveFollowRules changes the limits, the mix and the switch "暂停新的关注"
// (GS80, GS85). They count from the next follow on; nothing followed is
// undone by a smaller number.
func (a *App) SaveFollowRules(ctx context.Context, actor AdminActor, r FollowRules) (FollowRules, error) {
	defer a.PlazaChanged()
	if err := r.check(); err != nil {
		return r, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockCommunity(ctx, tx); err != nil {
			return err
		}
		old, err := readFollowRules(ctx, tx)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, follow_rules) VALUES (true, $1)
			ON CONFLICT (id) DO UPDATE SET follow_rules=$1`, b); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.follow_rules", "community_settings", 0, map[string]any{"changes": followDiff(old, r), "rules": r})
	})
	return r, err
}

// ---- followers that look made up (GS81) ----

// hollowSQL says of a customer (c) that nothing of them is here but the
// account: no order received, nothing written.
const hollowSQL = `(NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND o.fulfillment_status IN ('delivered', 'picked_up'))
	AND NOT EXISTS (SELECT 1 FROM posts p WHERE p.customer_id = c.id)
	AND NOT EXISTS (SELECT 1 FROM post_comments m WHERE m.customer_id = c.id))`

// notFakeSQL: a row of customer_follows or customer_favorites (f) the
// platform did not find made up.
const (
	notFakePersonSQL = `NOT EXISTS (SELECT 1 FROM fake_fans x WHERE x.target_customer = f.target_id AND x.customer_id = f.follower_id)`
	notFakeBrandSQL  = `NOT EXISTS (SELECT 1 FROM fake_fans x WHERE x.target_brand = f.brand_id AND x.customer_id = f.customer_id)`
)

// followSuspectFans is how many followers one line keeps at most, and the
// most the rules ask for: past it no line ever came (review bea0966 B56-6).
const followSuspectFans = 5000

// suspectFan is a new follower as the scan reads it.
type suspectFan struct {
	id            int64
	young, hollow bool
}

// suspectSince is from when an account's new followers are looked at: the
// last day, or since the platform last decided about it.
func suspectSince(ctx context.Context, q Querier, person, brand int64) (time.Time, error) {
	var since time.Time
	err := q.QueryRow(ctx, `SELECT greatest(now() - interval '24 hours', coalesce((SELECT max(decided_at) FROM follow_suspects
		WHERE status <> 'open' AND (($1::bigint <> 0 AND customer_id = $1) OR ($2::bigint <> 0 AND brand_id = $2))), '-infinity'))`, person, brand).Scan(&since)
	return since, err
}

// newFans reads who followed an account since a moment and still does. An
// account of the platform that follows is not a follower counted, so not one
// looked at (docs/OPS_API_DESIGN.md YY16).
func newFans(ctx context.Context, q Querier, rules FollowRules, person, brand int64, since time.Time, only []int64) ([]suspectFan, error) {
	sql := `SELECT c.id, c.created_at > now() - make_interval(days => $3), ` + hollowSQL + `
		FROM customer_follows f JOIN customers c ON c.id = f.follower_id
		WHERE f.target_id = $1 AND f.created_at > $2 AND c.closed_at IS NULL AND NOT f.by_ops AND ` + notFakePersonSQL
	id := person
	if brand != 0 {
		id = brand
		sql = `SELECT c.id, c.created_at > now() - make_interval(days => $3), ` + hollowSQL + `
			FROM customer_favorites f JOIN customers c ON c.id = f.customer_id
			WHERE f.brand_id = $1 AND f.created_at > $2 AND c.closed_at IS NULL AND NOT f.by_ops AND ` + notFakeBrandSQL
	}
	args := []any{id, since, max(rules.NewDays, 1)}
	if only != nil {
		sql += ` AND c.id = ANY($4)`
		args = append(args, only)
	}
	sql += ` ORDER BY f.created_at DESC LIMIT ` + fmt.Sprint(followSuspectFans)
	var out []suspectFan
	err := rowsEach(ctx, q, sql, args, func(r pgx.Rows) error {
		var f suspectFan
		out = append(out, f)
		return r.Scan(&out[len(out)-1].id, &out[len(out)-1].young, &out[len(out)-1].hollow)
	})
	return out, err
}

// suspect writes an account down as looking made up, or adds to its open line.
func suspect(ctx context.Context, q Querier, person, brand int64, why string, fans []suspectFan, usual float64) (bool, error) {
	ids := make([]int64, 0, len(fans))
	hollow, young := 0, 0
	for _, f := range fans {
		if f.hollow {
			hollow++
			ids = append(ids, f.id)
		}
		if f.young {
			young++
		}
	}
	if why == "mutual" {
		// those who follow each other are all of it, whatever else they did
		ids = ids[:0]
		for _, f := range fans {
			ids = append(ids, f.id)
		}
	}
	conflict := `(customer_id) WHERE status = 'open' AND customer_id IS NOT NULL`
	if brand != 0 {
		conflict = `(brand_id) WHERE status = 'open' AND brand_id IS NOT NULL`
	}
	var fresh bool
	err := q.QueryRow(ctx, `INSERT INTO follow_suspects (customer_id, brand_id, why, fresh, hollow, young, usual, fans)
		VALUES (nullif($1::bigint, 0), nullif($2::bigint, 0), $3, $4, $5, $6, $7, $8)
		ON CONFLICT `+conflict+` DO UPDATE SET fresh = greatest(follow_suspects.fresh, EXCLUDED.fresh),
			hollow = greatest(follow_suspects.hollow, EXCLUDED.hollow), young = greatest(follow_suspects.young, EXCLUDED.young),
			fans = (SELECT coalesce(array_agg(DISTINCT x), '{}') FROM unnest(follow_suspects.fans || EXCLUDED.fans) x), updated_at = now()
		RETURNING xmax = 0`, person, brand, why, len(fans), hollow, young, usual, ids).Scan(&fresh)
	return fresh, err
}

// FollowScan looks for accounts whose new followers look made up (GS81): a
// day's followers past the rules' number, most of whom never ordered and
// never wrote; and accounts that many followed and were followed back by the
// same day. They are listed for the platform and not told; nothing changes
// until the platform decides. It answers how many were newly listed.
func (a *App) FollowScan(ctx context.Context) (int, error) {
	rules, err := readFollowRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	type target struct{ person, brand int64 }
	var ts []target
	err = rowsEach(ctx, a.DB, `SELECT coalesce(l.target_customer, 0), coalesce(l.target_brand, 0) FROM follow_log l
		WHERE l.followed AND l.at > now() - interval '24 hours' AND `+opsOut("l.customer_id")+`
		GROUP BY 1, 2 HAVING count(DISTINCT l.customer_id) >= $1`,
		[]any{rules.SuspectDay}, func(r pgx.Rows) error {
			var t target
			ts = append(ts, t)
			return r.Scan(&ts[len(ts)-1].person, &ts[len(ts)-1].brand)
		})
	if err != nil {
		return 0, err
	}
	found := 0
	for _, t := range ts {
		since, err := suspectSince(ctx, a.DB, t.person, t.brand)
		if err != nil {
			return found, err
		}
		fans, err := newFans(ctx, a.DB, rules, t.person, t.brand, since, nil)
		if err != nil {
			return found, err
		}
		hollow := 0
		for _, f := range fans {
			if f.hollow {
				hollow++
			}
		}
		if len(fans) < rules.SuspectDay || hollow*100 < len(fans)*rules.SuspectShare {
			continue
		}
		// what a day brought before: the fortnight before the last day
		var usual float64
		if err := a.DB.QueryRow(ctx, `SELECT round(count(DISTINCT l.customer_id) / 14.0, 1)::float8 FROM follow_log l
			WHERE l.followed AND l.at > now() - interval '15 days' AND l.at <= now() - interval '1 day' AND `+opsOut("l.customer_id")+`
				AND (($1::bigint <> 0 AND l.target_customer = $1) OR ($2::bigint <> 0 AND l.target_brand = $2))`, t.person, t.brand).Scan(&usual); err != nil {
			return found, err
		}
		fresh, err := suspect(ctx, a.DB, t.person, t.brand, "surge", fans, usual)
		if err != nil {
			return found, err
		}
		if fresh {
			found++
		}
	}
	// a ring: those who followed many and were followed back by them the same day
	type ring struct {
		id       int64
		partners []int64
	}
	var rings []ring
	err = rowsEach(ctx, a.DB, `SELECT f.target_id, array_agg(f.follower_id) FROM customer_follows f
			JOIN customer_follows b ON b.follower_id = f.target_id AND b.target_id = f.follower_id
		WHERE f.created_at > now() - interval '24 hours' AND b.created_at > now() - interval '24 hours' AND `+notFakePersonSQL+`
			-- an account of the platform follows many and is followed back: that is its work, not a ring
			AND NOT f.by_ops AND NOT b.by_ops
		GROUP BY f.target_id HAVING count(*) >= $1`, []any{rules.SuspectRing}, func(r pgx.Rows) error {
		var x ring
		rings = append(rings, x)
		return r.Scan(&rings[len(rings)-1].id, &rings[len(rings)-1].partners)
	})
	if err != nil {
		return found, err
	}
	for _, x := range rings {
		since, err := suspectSince(ctx, a.DB, x.id, 0)
		if err != nil {
			return found, err
		}
		fans, err := newFans(ctx, a.DB, rules, x.id, 0, since, x.partners)
		if err != nil {
			return found, err
		}
		if len(fans) < rules.SuspectRing {
			continue
		}
		fresh, err := suspect(ctx, a.DB, x.id, 0, "mutual", fans, 0)
		if err != nil {
			return found, err
		}
		if fresh {
			found++
		}
	}
	return found, nil
}

// FollowSuspect is an account whose new followers look made up, as the
// platform's list shows it.
type FollowSuspect struct {
	ID         int64    `json:"id"`
	Kind       string   `json:"kind"` // person, store
	CustomerID int64    `json:"customer_id,omitempty"`
	BrandID    int64    `json:"brand_id,omitempty"`
	BranchID   int64    `json:"branch_id,omitempty"`
	Face       PostFace `json:"face"`
	// Followers: the number its page shows now; Joined: when the account or
	// the store began
	Followers int       `json:"followers"`
	Joined    time.Time `json:"joined"`
	Why       string    `json:"why"`
	// Fresh followers in the day, Hollow of them never ordered and never
	// wrote, Young of them signed up within the rules' days; Usual: what a
	// day brought in the fortnight before; Fans: how many are not counted
	// if the platform finds them made up
	Fresh  int       `json:"fresh"`
	Hollow int       `json:"hollow"`
	Young  int       `json:"young"`
	Usual  float64   `json:"usual"`
	Fans   int       `json:"fans"`
	Status string    `json:"status"`
	Note   string    `json:"note,omitempty"`
	At     time.Time `json:"at"`
	// decided
	By        string     `json:"by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	ActionID  int64      `json:"action_id,omitempty"`
	Appeal    string     `json:"appeal,omitempty"`
	// Sample: some of the followers it is about (FollowSuspectOf)
	Sample []SuspectFan `json:"sample,omitempty"`
}

// SuspectFan is one of the followers a line is about.
type SuspectFan struct {
	Face   PostFace  `json:"face"`
	Joined time.Time `json:"joined"`
	Hollow bool      `json:"hollow"`
	// At: when they followed; none: they follow no more
	At *time.Time `json:"at,omitempty"`
}

// FollowSuspectList is the list and how many wait.
type FollowSuspectList struct {
	Rows []FollowSuspect `json:"rows"`
	Open int             `json:"open"`
}

func (a *App) followSuspects(ctx context.Context, where string, args ...any) ([]FollowSuspect, error) {
	var out []FollowSuspect
	var people, brands []int64
	err := rowsEach(ctx, a.DB, `SELECT s.id, coalesce(s.customer_id, 0), coalesce(s.brand_id, 0), coalesce(br.branch_id, 0), s.why, s.fresh, s.hollow, s.young,
			s.usual::float8, cardinality(s.fans), s.status, s.note, s.created_at, coalesce(u.username, ''), s.decided_at, coalesce(s.action_id, 0),
			coalesce(m.appeal, ''), coalesce(cp.followers, `+storeFollowersSQL+`, 0), coalesce(c.created_at, b.created_at)
		FROM follow_suspects s LEFT JOIN customers c ON c.id = s.customer_id LEFT JOIN community_profiles cp ON cp.customer_id = s.customer_id
			LEFT JOIN brands br ON br.id = s.brand_id LEFT JOIN branches b ON b.id = br.branch_id
			LEFT JOIN users u ON u.id = s.decided_by LEFT JOIN moderation_actions m ON m.id = s.action_id
		WHERE `+where+` ORDER BY s.status = 'open' DESC, s.id DESC LIMIT 100`, args, func(r pgx.Rows) error {
		var s FollowSuspect
		if err := r.Scan(&s.ID, &s.CustomerID, &s.BrandID, &s.BranchID, &s.Why, &s.Fresh, &s.Hollow, &s.Young, &s.Usual, &s.Fans, &s.Status, &s.Note,
			&s.At, &s.By, &s.DecidedAt, &s.ActionID, &s.Appeal, &s.Followers, &s.Joined); err != nil {
			return err
		}
		if s.Kind = "person"; s.BrandID != 0 {
			s.Kind = "store"
			brands = append(brands, s.BrandID)
		} else {
			people = append(people, s.CustomerID)
		}
		out = append(out, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	pf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].BrandID != 0 {
			out[i].Face = bf[out[i].BrandID]
		} else {
			out[i].Face = pf[out[i].CustomerID]
		}
	}
	if out == nil {
		out = []FollowSuspect{}
	}
	return out, nil
}

// FollowSuspects lists the accounts that wait ("open") or were decided ("done").
func (a *App) FollowSuspects(ctx context.Context, status string) (*FollowSuspectList, error) {
	where := `s.status = 'open'`
	switch status {
	case "", "open":
	case "done":
		where = `s.status <> 'open'`
	default:
		return nil, ErrValidation("unknown status")
	}
	rows, err := a.followSuspects(ctx, where)
	if err != nil {
		return nil, err
	}
	out := &FollowSuspectList{Rows: rows}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM follow_suspects WHERE status = 'open'`).Scan(&out.Open)
	return out, err
}

// FollowSuspectOf answers one line with some of the followers it is about.
// Who follows whom is theirs (GS71): that the platform looked is written down.
func (a *App) FollowSuspectOf(ctx context.Context, actor AdminActor, id int64) (*FollowSuspect, error) {
	rows, err := a.followSuspects(ctx, `s.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	s := &rows[0]
	s.Sample = []SuspectFan{}
	var ids []int64
	rel := `SELECT f.created_at FROM customer_follows f WHERE f.follower_id = c.id AND f.target_id = $2`
	if s.BrandID != 0 {
		rel = `SELECT f.created_at FROM customer_favorites f WHERE f.customer_id = c.id AND f.brand_id = $2`
	}
	err = rowsEach(ctx, a.DB, `SELECT c.id, c.created_at, `+hollowSQL+`, (`+rel+`) FROM customers c
		WHERE c.id = ANY((SELECT fans FROM follow_suspects WHERE id = $1)::bigint[]) ORDER BY c.id DESC LIMIT 30`,
		[]any{id, s.CustomerID + s.BrandID}, func(r pgx.Rows) error {
			var f SuspectFan
			var cid int64
			if err := r.Scan(&cid, &f.Joined, &f.Hollow, &f.At); err != nil {
				return err
			}
			ids = append(ids, cid)
			s.Sample = append(s.Sample, f)
			return nil
		})
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i, cid := range ids {
		s.Sample[i].Face = faces[cid]
	}
	return s, adminAudit(ctx, a.DB, actor, "community.follow_suspect_view", "follow_suspect", id, nil)
}

// SuspectIn is what the platform decides about a line: "ok" (没问题) or
// "fake" (认定刷粉).
type SuspectIn struct {
	Verdict string `json:"verdict"`
	Note    string `json:"note"`
}

// suspectWhyText says in a line why followers were found made up, as the
// account is told and the platform's record keeps.
func suspectWhyText(why string, fresh, hollow int) string {
	if why == "mutual" {
		return fmt.Sprintf("同一天里和 %d 个账号互相关注", fresh)
	}
	return fmt.Sprintf("一天里新增的 %d 位粉丝里，%d 位没有下过单也没有发过言", fresh, hollow)
}

// DecideFollowSuspect is the platform's answer about followers that look
// made up (GS82). 没问题 lets them be. 认定刷粉: those followers are not in
// the account's number nor in its list any more, the account is out of
// "推荐关注" for the rules' days, and it is a decision the account is told
// of and may appeal. Nothing is unfollowed: the followers go on reading.
func (a *App) DecideFollowSuspect(ctx context.Context, actor AdminActor, id int64, in SuspectIn) error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	if in.Verdict != "ok" && in.Verdict != "fake" {
		return ErrValidation("ok or fake")
	}
	rules, err := readFollowRules(ctx, a.DB)
	if err != nil {
		return err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var person, brand, branch int64
		var why, status string
		var fresh, hollow int
		err := tx.QueryRow(ctx, `SELECT coalesce(s.customer_id, 0), coalesce(s.brand_id, 0), coalesce(br.branch_id, 0), s.why, s.status, s.fresh, s.hollow
			FROM follow_suspects s LEFT JOIN brands br ON br.id = s.brand_id WHERE s.id = $1 FOR UPDATE OF s`, id).
			Scan(&person, &brand, &branch, &why, &status, &fresh, &hollow)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return Err(http.StatusConflict, "SUSPECT_DECIDED", "someone decided this already")
		}
		if in.Verdict == "ok" {
			if _, err := tx.Exec(ctx, `UPDATE follow_suspects SET status = 'ok', note = $2, decided_by = $3, decided_at = now() WHERE id = $1`,
				id, in.Note, actor.ID); err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "community.follow_suspect", "follow_suspect", id, map[string]any{"verdict": "ok"})
		}
		// those of the line who still follow are not counted from now on
		rel := `SELECT f.follower_id, $2::bigint, NULL::bigint, $1::bigint FROM customer_follows f WHERE f.target_id = $2`
		rid := person
		if brand != 0 {
			rel = `SELECT f.customer_id, NULL::bigint, $2::bigint, $1::bigint FROM customer_favorites f WHERE f.brand_id = $2`
			rid = brand
		}
		who := `f.follower_id`
		if brand != 0 {
			who = `f.customer_id`
		}
		tag, err := tx.Exec(ctx, `INSERT INTO fake_fans (customer_id, target_customer, target_brand, suspect_id) `+rel+`
			AND `+who+` = ANY((SELECT fans FROM follow_suspects WHERE id = $1)::bigint[]) ON CONFLICT DO NOTHING`, id, rid)
		if err != nil {
			return err
		}
		n := int(tag.RowsAffected())
		text := suspectWhyText(why, fresh, hollow)
		var actionID int64
		if brand != 0 {
			if err := recountBrands(ctx, tx, brand); err != nil {
				return err
			}
			// at every outlet of a head office's: another outlet's was suggested
			// in its place (review bea0966 B56-11)
			if _, err := tx.Exec(ctx, `UPDATE brands SET no_suggest_until = greatest(coalesce(no_suggest_until, now()), now() + make_interval(days => $2))
				WHERE id IN (`+brandOutletsSQL+`)`, brand, rules.FakeDays); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO moderation_actions (kind, branch_id, brand_id, days, removed, note, by_admin)
				VALUES ('fans_fake', $1, $2, $3, $4, $5, $6) RETURNING id`, branch, brand, rules.FakeDays, n, text, actor.ID).Scan(&actionID); err != nil {
				return err
			}
			note := &storeNoteJob{BranchID: branch, Text: fmt.Sprintf("平台认定店铺的 %d 位粉丝不是真实关注：%s。这些粉丝不再计入粉丝数，%d 天内店铺不出现在“推荐关注”里；店铺的其他功能不受影响。觉得处理错了，可以在 %d 天内到“店铺动态 → 粉丝”里点“申诉”。",
				n, text, rules.FakeDays, cr.AppealDays)}
			if err := enqueue(ctx, tx, "community_store_note", note); err != nil {
				return err
			}
		} else {
			if _, err := communityProfile(ctx, tx, person); err != nil {
				return err
			}
			if err := recountPeople(ctx, tx, person); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE community_profiles SET no_suggest_until = greatest(coalesce(no_suggest_until, now()), now() + make_interval(days => $2))
				WHERE customer_id = $1`, person, rules.FakeDays); err != nil {
				return err
			}
			if actionID, err = a.recordAction(ctx, tx, actionIn{Kind: "fans_fake", CustomerID: person, Days: rules.FakeDays, Removed: n, Note: text, By: actor.ID}); err != nil {
				return err
			}
			m := Message{Kind: "community", Key: "community.fans_fake_" + why, Link: fmt.Sprintf("/me/community?action=%d", actionID),
				Args: map[string]string{"n": fmt.Sprint(n), "fresh": fmt.Sprint(fresh), "hollow": fmt.Sprint(hollow), "days": fmt.Sprint(rules.FakeDays),
					"appeal_days": fmt.Sprint(cr.AppealDays)},
				Title: fmt.Sprintf("你的 %d 位粉丝不再计入粉丝数", n), TitleEn: fmt.Sprintf("%d of your followers are no longer counted", n),
				Body: fmt.Sprintf("平台认定这些粉丝不是真实关注：%s。%d 天内你不出现在“推荐关注”里；发动态、点单都不受影响。可以在 %d 天内申诉。",
					text, rules.FakeDays, cr.AppealDays),
				BodyEn: fmt.Sprintf("The platform found these followers not to be real. For %d days you are not among the suggested accounts; posting and ordering go on as before. You can appeal within %d days.",
					rules.FakeDays, cr.AppealDays)}
			if err := tell(ctx, tx, person, m); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE follow_suspects SET status = 'fake', note = $2, decided_by = $3, decided_at = now(), action_id = $4 WHERE id = $1`,
			id, in.Note, actor.ID, actionID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.follow_suspect", "follow_suspect", id, map[string]any{"verdict": "fake", "fans": n})
	})
}

// brandOutletsSQL: a brand ($1) and the same head office's at its other outlets.
const brandOutletsSQL = `SELECT o.id FROM brands br JOIN brands o ON o.id = br.id OR (br.chain_brand_id IS NOT NULL AND o.chain_brand_id = br.chain_brand_id)
	WHERE br.id = $1`

// fansFakeUndo takes "认定刷粉" back: the followers count again, the account
// may be suggested again. For an appeal that won, and for the platform
// changing its mind.
func fansFakeUndo(ctx context.Context, tx pgx.Tx, actionID int64) error {
	var id, person, brand int64
	err := tx.QueryRow(ctx, `SELECT id, coalesce(customer_id, 0), coalesce(brand_id, 0) FROM follow_suspects WHERE action_id = $1 AND status = 'fake' FOR UPDATE`,
		actionID).Scan(&id, &person, &brand)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM fake_fans WHERE suspect_id = $1`, id); err != nil {
		return err
	}
	if brand != 0 {
		if err := recountBrands(ctx, tx, brand); err != nil {
			return err
		}
		// one the platform keeps out for good stays out, and one another
		// decision still keeps out for as long as that one says (review
		// bea0966 B56-10)
		if _, err := tx.Exec(ctx, `UPDATE brands o SET no_suggest_until = (SELECT max(m.created_at + make_interval(days => m.days)) FROM moderation_actions m
				WHERE m.kind = 'fans_fake' AND m.lifted_at IS NULL AND m.id <> $2 AND m.brand_id IN (`+brandOutletsSQL+`))
			WHERE o.id IN (`+brandOutletsSQL+`) AND o.no_suggest_until < '9000-01-01'`, brand, actionID); err != nil {
			return err
		}
	} else {
		if err := recountPeople(ctx, tx, person); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET no_suggest_until = (SELECT max(m.created_at + make_interval(days => m.days)) FROM moderation_actions m
				WHERE m.kind = 'fans_fake' AND m.lifted_at IS NULL AND m.id <> $2 AND m.customer_id = $1)
			WHERE customer_id = $1 AND no_suggest_until < '9000-01-01'`, person, actionID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at = now() WHERE id = $1 AND lifted_at IS NULL`, actionID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE follow_suspects SET status = 'undone', updated_at = now() WHERE id = $1`, id)
	return err
}

// UndoFollowSuspect is the platform taking "认定刷粉" back by itself.
func (a *App) UndoFollowSuspect(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var actionID, person, branch int64
		var status string
		err := tx.QueryRow(ctx, `SELECT coalesce(s.action_id, 0), s.status, coalesce(s.customer_id, 0), coalesce(br.branch_id, 0) FROM follow_suspects s
			LEFT JOIN brands br ON br.id = s.brand_id WHERE s.id = $1 FOR UPDATE OF s`, id).Scan(&actionID, &status, &person, &branch)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "fake" || actionID == 0 {
			return Err(http.StatusConflict, "NOT_FAKE", "these followers are counted")
		}
		if err := fansFakeUndo(ctx, tx, actionID); err != nil {
			return err
		}
		// an appeal that waited has nothing left to decide: it won
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET appeal = 'overturned', appeal_by = $2, appeal_done_at = now(), appeal_note = '平台已撤销这次处理'
			WHERE id = $1 AND appeal = 'open'`, actionID, actor.ID); err != nil {
			return err
		}
		if person != 0 {
			if err := tell(ctx, tx, person, Message{Kind: "community", Key: "community.fans_back", Link: "/me/community",
				Title: "你的粉丝数已恢复", TitleEn: "Your followers are counted again",
				Body: "平台撤销了之前“粉丝不计入粉丝数”的处理。", BodyEn: "The platform took back its decision not to count some of your followers."}); err != nil {
				return err
			}
		} else if err := enqueue(ctx, tx, "community_store_note", &storeNoteJob{BranchID: branch, Text: "平台撤销了之前“部分粉丝不计入粉丝数”的处理，店铺的粉丝数已恢复。"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.follow_suspect_undo", "follow_suspect", id, nil)
	})
}

// ---- kept from following (GS72, GS83) ----

// followStopDays are how long an account may be kept from following.
var followStopDays = []int{7, 30}

// followActionKinds are the platform's decisions about following: told,
// appealed like any other, and no strike against the account.
var followActionKinds = []string{"follow_stop", "fans_fake"}

// followStopRule is the community's rule it goes by: 骚扰.
const followStopRule = 2

func errFollowStopped(until time.Time) *Error {
	return ErrD(http.StatusForbidden, "FOLLOW_STOPPED", "this account may not follow anyone for now", map[string]any{"until": until.UTC().Format(time.RFC3339)})
}

// FollowStopIn is how long, and the platform's own note.
type FollowStopIn struct {
	Days int    `json:"days"`
	Note string `json:"note"`
}

func (in *FollowStopIn) clean() error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	if !slices.Contains(followStopDays, in.Days) {
		return ErrValidation("for 7 or 30 days")
	}
	return nil
}

// followStop keeps a customer from following anyone for days. Whom they
// follow already stays, and everything else goes on.
func (a *App) followStop(ctx context.Context, tx pgx.Tx, actor AdminActor, customerID int64, in FollowStopIn, caseID int64) error {
	if _, err := communityProfile(ctx, tx, customerID); err != nil {
		return err
	}
	var until time.Time
	if err := tx.QueryRow(ctx, `UPDATE community_profiles SET follow_stop_until = greatest(coalesce(follow_stop_until, now()), now() + make_interval(days => $2))
		WHERE customer_id = $1 RETURNING follow_stop_until`, customerID, in.Days).Scan(&until); err != nil {
		return err
	}
	id, err := a.recordAction(ctx, tx, actionIn{CaseID: caseID, Kind: "follow_stop", CustomerID: customerID, Rule: followStopRule, Until: &until,
		Days: in.Days, Note: in.Note, By: actor.ID})
	if err != nil {
		return err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return tell(ctx, tx, customerID, Message{Kind: "community", Key: "community.follow_stop", Link: fmt.Sprintf("/me/community?action=%d", id),
		Args: map[string]string{"days": fmt.Sprint(in.Days), "until": until.UTC().Format(time.RFC3339), "rule": fmt.Sprint(followStopRule),
			"appeal_days": fmt.Sprint(cr.AppealDays)},
		Title: fmt.Sprintf("你 %d 天内不能关注别人", in.Days), TitleEn: fmt.Sprintf("You cannot follow anyone for %d days", in.Days),
		Body: fmt.Sprintf("违反社区规范第 %d 条：反复关注打扰别人。已经关注的人和店不受影响，发动态、点单照常。可以在 %d 天内申诉。", followStopRule, cr.AppealDays),
		BodyEn: fmt.Sprintf("Rule %d of the community: following again and again to pester someone. Whom you follow already stays, and you can still post and order. You can appeal within %d days.",
			followStopRule, cr.AppealDays)})
}

// FollowStopCustomer keeps a customer from following, from their page in
// the platform's back office.
func (a *App) FollowStopCustomer(ctx context.Context, actor AdminActor, customerID int64, in FollowStopIn) error {
	if err := in.clean(); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		if err := a.followStop(ctx, tx, actor, customerID, in, 0); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.follow_stop", "customer", customerID, map[string]any{"days": in.Days})
	})
}

// followStopUndo takes one decision back, for an appeal that won: the
// others still running stand (review bea0966 B56-4), as remute does.
func followStopUndo(ctx context.Context, tx pgx.Tx, customerID, actionID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at = now() WHERE id = $1 AND lifted_at IS NULL`, actionID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE community_profiles SET follow_stop_until = (SELECT max(created_at + make_interval(days => days)) FROM moderation_actions
			WHERE customer_id = $1 AND kind = 'follow_stop' AND lifted_at IS NULL AND appeal <> 'overturned' AND id <> $2
				AND created_at + make_interval(days => days) > now())
		WHERE customer_id = $1`, customerID, actionID)
	return err
}

// followStopLift ends it: the platform lifting it early. It says whether
// the customer was kept from following.
func followStopLift(ctx context.Context, tx pgx.Tx, customerID int64) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE community_profiles SET follow_stop_until = NULL WHERE customer_id = $1 AND follow_stop_until > now()`, customerID)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at = now() WHERE customer_id = $1 AND kind = 'follow_stop'
		AND lifted_at IS NULL AND (until IS NULL OR until > now())`, customerID)
	return tag.RowsAffected() > 0, err
}

// FollowGoCustomer lets a customer follow again early.
func (a *App) FollowGoCustomer(ctx context.Context, actor AdminActor, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		stopped, err := followStopLift(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if !stopped {
			return Err(http.StatusConflict, "NOT_STOPPED", "this customer may follow")
		}
		if err := tell(ctx, tx, customerID, Message{Kind: "community", Key: "community.follow_go", Link: "/plaza/following",
			Title: "你可以关注别人了", TitleEn: "You can follow people again"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.follow_go", "customer", customerID, nil)
	})
}

// FollowReport is a customer others reported for "反复关注骚扰我", as the
// platform's list shows them.
type FollowReport struct {
	CaseID     int64    `json:"case_id"`
	CustomerID int64    `json:"customer_id"`
	Face       PostFace `json:"face"`
	// Reports: how many said so and have no answer yet; Others: reports of
	// the same page for another reason, which the queue decides
	Reports int       `json:"reports"`
	Others  int       `json:"others"`
	At      time.Time `json:"at"`
	Notes   []string  `json:"notes"`
	// Again: the most they followed one same person in the last 7 days;
	// Follows: all they followed in those days
	Again   int `json:"again"`
	Follows int `json:"follows"`
	// StoppedUntil: kept from following already
	StoppedUntil *time.Time `json:"stopped_until,omitempty"`
}

// FollowReports lists who was reported for following to pester and waits
// for the platform, the oldest first.
func (a *App) FollowReports(ctx context.Context) ([]FollowReport, error) {
	out := []FollowReport{}
	var ids []int64
	err := rowsEach(ctx, a.DB, `SELECT k.id, k.target_id, count(*) FILTER (WHERE r.reason = 'follow_spam'), count(*) FILTER (WHERE r.reason <> 'follow_spam'),
			min(r.created_at) FILTER (WHERE r.reason = 'follow_spam'),
			coalesce(array_agg(r.note ORDER BY r.id) FILTER (WHERE r.reason = 'follow_spam' AND r.note <> ''), '{}'),
			(SELECT coalesce(max(n), 0) FROM (SELECT count(*) AS n FROM follow_log l WHERE l.customer_id = k.target_id AND l.followed
				AND l.target_customer IS NOT NULL AND l.at > now() - interval '7 days' GROUP BY l.target_customer) x),
			(SELECT count(*) FROM follow_log l WHERE l.customer_id = k.target_id AND l.followed AND l.at > now() - interval '7 days'),
			(SELECT follow_stop_until FROM community_profiles p WHERE p.customer_id = k.target_id AND p.follow_stop_until > now())
		FROM moderation_cases k JOIN content_reports r ON r.target_kind = 'person' AND r.target_id = k.target_id AND r.outcome = ''
		WHERE k.status = 'open' AND k.target_kind = 'person'
		GROUP BY k.id HAVING count(*) FILTER (WHERE r.reason = 'follow_spam') > 0 ORDER BY 5 LIMIT 100`, nil, func(r pgx.Rows) error {
		var f FollowReport
		if err := r.Scan(&f.CaseID, &f.CustomerID, &f.Reports, &f.Others, &f.At, &f.Notes, &f.Again, &f.Follows, &f.StoppedUntil); err != nil {
			return err
		}
		ids = append(ids, f.CustomerID)
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Face = faces[out[i].CustomerID]
	}
	return out, nil
}

// DecideFollowReport answers the reports of "反复关注骚扰我" about one
// customer: with 0 days nothing is done to them (不处理), with 7 or 30 they
// may not follow for that long. Those who reported are told which, not what
// was done. Reports of the same page for other reasons stay with the queue.
func (a *App) DecideFollowReport(ctx context.Context, actor AdminActor, caseID int64, in FollowStopIn) error {
	if in.Days != 0 {
		if err := in.clean(); err != nil {
			return err
		}
	} else if in.Note = strings.TrimSpace(in.Note); utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, status string
		var target int64
		err := tx.QueryRow(ctx, `SELECT target_kind, target_id, status FROM moderation_cases WHERE id = $1 FOR UPDATE`, caseID).Scan(&kind, &target, &status)
		if isNoRows(err) || err == nil && kind != "person" {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return Err(http.StatusConflict, "CASE_CLOSED", "someone decided this case already")
		}
		outcome, decision, rule := "kept", "keep", 0
		if in.Days != 0 {
			outcome, decision, rule = "removed", "follow_stop", followStopRule
			if err := a.followStop(ctx, tx, actor, target, in, caseID); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `UPDATE content_reports SET outcome = $2 WHERE target_kind = 'person' AND target_id = $1 AND reason = 'follow_spam'
			AND outcome = '' RETURNING coalesce(customer_id, 0)`, target, outcome)
		if err != nil {
			return err
		}
		who, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if len(who) == 0 {
			return Err(http.StatusConflict, "CASE_CLOSED", "someone decided this case already")
		}
		for _, c := range who {
			if c == 0 {
				continue
			}
			m := Message{Kind: "community", Key: "community.report_kept", Link: "/messages/notices",
				Title: "你举报的内容没有发现违规", TitleEn: "What you reported does not break the rules"}
			if in.Days != 0 {
				m.Key, m.Title, m.TitleEn = "community.report_acted", "你举报的账号已被处理", "The account you reported was dealt with"
			}
			if err := tell(ctx, tx, c, m); err != nil {
				return err
			}
		}
		// nothing else said of the page: the case is done
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status = 'closed', closed_at = now(), closed_by = $2, decision = $3, rule = $4, note = $5
			WHERE id = $1 AND sources = ARRAY['report'] AND NOT EXISTS (SELECT 1 FROM content_reports r WHERE r.target_kind = 'person'
				AND r.target_id = $6 AND r.outcome = '')`, caseID, actor.ID, decision, rule, in.Note, target); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.follow_report", "moderation_case", caseID, map[string]any{"days": in.Days, "customer": target})
	})
}

// ---- left out of "推荐关注" (GS59) ----

// noSuggestForever marks one the platform keeps out until it says otherwise.
const noSuggestForever = `'9999-12-31 00:00:00+00'::timestamptz`

// suggestActedDays: an account the platform decided against is not
// suggested for so many days after.
const suggestActedDays = 30

// suggestablePersonSQL and suggestableBrandSQL: a customer's profile (tp) or
// a brand (br) the platform lets "推荐关注" show: not kept out, and nothing
// decided against it in the last days that still stands. "认定刷粉" the
// platform took back by itself stands no more, appealed or not (review
// bea0966 B56-5); a stop on following ended early still says what was done.
const (
	suggestablePersonSQL = `(tp.no_suggest_until IS NULL OR tp.no_suggest_until <= now())
		AND NOT EXISTS (SELECT 1 FROM moderation_actions sa WHERE sa.customer_id = tp.customer_id AND sa.appeal <> 'overturned'
			AND NOT (sa.kind = 'fans_fake' AND sa.lifted_at IS NOT NULL)
			AND sa.created_at > now() - interval '30 days')`
	suggestableBrandSQL = `(br.no_suggest_until IS NULL OR br.no_suggest_until <= now())
		AND NOT EXISTS (SELECT 1 FROM moderation_actions sa WHERE sa.branch_id = br.branch_id AND sa.customer_id IS NULL AND sa.appeal <> 'overturned'
			AND NOT (sa.kind = 'fans_fake' AND sa.lifted_at IS NOT NULL)
			AND sa.created_at > now() - interval '30 days')`
)

// Unsuggested is an account the platform keeps out of "推荐关注".
type Unsuggested struct {
	Kind       string   `json:"kind"` // person, store
	CustomerID int64    `json:"customer_id,omitempty"`
	BrandID    int64    `json:"brand_id,omitempty"`
	Face       PostFace `json:"face"`
	// Until: nil when it is until the platform says otherwise
	Until *time.Time `json:"until,omitempty"`
}

// UnsuggestedList lists who the platform keeps out of "推荐关注" now.
func (a *App) UnsuggestedList(ctx context.Context) ([]Unsuggested, error) {
	out := []Unsuggested{}
	var people, brands []int64
	err := rowsEach(ctx, a.DB, `SELECT customer_id, 0::bigint, no_suggest_until FROM community_profiles WHERE no_suggest_until > now()
		UNION ALL SELECT 0, id, no_suggest_until FROM brands WHERE no_suggest_until > now() ORDER BY 3 DESC, 1, 2 LIMIT 200`, nil, func(r pgx.Rows) error {
		var u Unsuggested
		var until time.Time
		if err := r.Scan(&u.CustomerID, &u.BrandID, &until); err != nil {
			return err
		}
		if until.Year() < 9000 {
			u.Until = &until
		}
		if u.Kind = "person"; u.BrandID != 0 {
			u.Kind = "store"
			brands = append(brands, u.BrandID)
		} else {
			people = append(people, u.CustomerID)
		}
		out = append(out, u)
		return nil
	})
	if err != nil {
		return nil, err
	}
	pf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].BrandID != 0 {
			out[i].Face = bf[out[i].BrandID]
		} else {
			out[i].Face = pf[out[i].CustomerID]
		}
	}
	return out, nil
}

// UnsuggestIn names an account by its page's number (a person) or its
// store's address (a store), and whether it is kept out.
// ID names it by its own number instead (a line of the list): a brand
// without an address of its own is not found by one.
type UnsuggestIn struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
	ID   int64  `json:"id"`
	Off  bool   `json:"off"`
}

// SetUnsuggested keeps an account out of "推荐关注" until the platform says
// otherwise, or lets it in again. It can still be found and followed.
func (a *App) SetUnsuggested(ctx context.Context, actor AdminActor, in UnsuggestIn) error {
	in.Key = strings.TrimSpace(in.Key)
	until := "NULL"
	if in.Off {
		until = noSuggestForever
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		switch in.Kind {
		case "person":
			err := tx.QueryRow(ctx, `UPDATE community_profiles SET no_suggest_until = `+until+` WHERE CASE WHEN $2::bigint > 0 THEN customer_id = $2 ELSE handle = $1 AND handle <> '' END RETURNING customer_id`,
				strings.TrimPrefix(in.Key, "@"), in.ID).Scan(&id)
			if isNoRows(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		case "store":
			// a head office brand is kept out at every outlet
			rows, err := tx.Query(ctx, `UPDATE brands SET no_suggest_until = `+until+` WHERE id IN (
					SELECT o.id FROM brands br JOIN branches b ON b.id = br.branch_id
						JOIN brands o ON o.id = br.id OR (br.chain_brand_id IS NOT NULL AND o.chain_brand_id = br.chain_brand_id)
					WHERE CASE WHEN $2::bigint > 0 THEN br.id = $2 ELSE (br.is_main AND b.slug = $1) OR (NOT br.is_main AND br.slug = $1 AND $1 <> '') END) RETURNING id`,
				in.Key, in.ID)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return ErrNotFound
			}
			id = ids[0]
		default:
			return ErrValidation("a person or a store")
		}
		return adminAudit(ctx, tx, actor, "community.follow_unsuggest", in.Kind, id, map[string]any{"off": in.Off, "key": in.Key})
	})
}

// ---- the numbers (GS84) ----

// FollowDay is a day of following on the whole platform.
type FollowDay struct {
	Day string `json:"day"`
	// New and Gone: follows and unfollows, of people and stores together
	New  int `json:"new"`
	Gone int `json:"gone"`
	// Opens: people who opened the page "关注"; MixViews and MixOpens: posts
	// that "推荐" showed because the reader follows the writer, seen and opened
	Opens    int `json:"opens"`
	MixViews int `json:"mix_views"`
	MixOpens int `json:"mix_opens"`
}

// FollowData is the data tab: how much is followed and what it brings.
type FollowData struct {
	// People and Stores: follows of a person and of a store that stand;
	// Followers: customers who follow anyone
	People    int64       `json:"people"`
	Stores    int64       `json:"stores"`
	Followers int64       `json:"followers"`
	Days      []FollowDay `json:"days"`
	// the last 30 days: the posts "推荐" showed for a follow, seen and
	// opened; and the rest of what the plaza showed, to set beside it
	MixViews   int64 `json:"mix_views"`
	MixOpens   int64 `json:"mix_opens"`
	OtherViews int64 `json:"other_views"`
	OtherOpens int64 `json:"other_opens"`
	// StoreFollows: follows of a store in the 30 days before the last 7;
	// Ordered: of them, the customer ordered at that store within 7 days
	StoreFollows int64 `json:"store_follows"`
	Ordered      int64 `json:"ordered"`
	// Fake: followers the platform does not count; Stopped: accounts that
	// may not follow now
	Fake    int64 `json:"fake"`
	Stopped int64 `json:"stopped"`
}

const followDataDays = 30

// FollowDataOf answers the numbers of following. They are read, never
// written: the platform has no way to change anyone's followers (GS84).
// What the platform's own accounts follow is in none of them
// (docs/OPS_API_DESIGN.md YY16, YY101).
func (a *App) FollowDataOf(ctx context.Context) (*FollowData, error) {
	out := &FollowData{Days: []FollowDay{}}
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM customer_follows WHERE NOT by_ops), (SELECT count(*) FROM customer_favorites WHERE NOT by_ops),
			(SELECT count(*) FROM (SELECT follower_id FROM customer_follows WHERE NOT by_ops
				UNION SELECT customer_id FROM customer_favorites WHERE NOT by_ops) x),
			(SELECT count(*) FROM fake_fans), (SELECT count(*) FROM community_profiles WHERE follow_stop_until > now())`).
		Scan(&out.People, &out.Stores, &out.Followers, &out.Fake, &out.Stopped); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT to_char(d.day, 'YYYY-MM-DD'), coalesce(l.new, 0), coalesce(l.gone, 0), coalesce(f.opens, 0),
			coalesce(f.mix_views, 0), coalesce(f.mix_opens, 0)
		FROM (SELECT generate_series(current_date - ($1::int - 1), current_date, interval '1 day')::date AS day) d
			LEFT JOIN (SELECT fl.at::date AS day, count(*) FILTER (WHERE fl.followed) AS new, count(*) FILTER (WHERE NOT fl.followed) AS gone
				FROM follow_log fl WHERE fl.at >= current_date - ($1::int - 1) AND `+opsOut("fl.customer_id")+` GROUP BY 1) l ON l.day = d.day
			LEFT JOIN follow_days f ON f.day = d.day
		ORDER BY d.day`, []any{followDataDays}, func(r pgx.Rows) error {
		var d FollowDay
		if err := r.Scan(&d.Day, &d.New, &d.Gone, &d.Opens, &d.MixViews, &d.MixOpens); err != nil {
			return err
		}
		out.MixViews += int64(d.MixViews)
		out.MixOpens += int64(d.MixOpens)
		out.Days = append(out.Days, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var views, opens int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(pz_views), 0), coalesce(sum(pz_opens), 0) FROM post_stats_daily WHERE day >= current_date - ($1::int - 1)`,
		followDataDays).Scan(&views, &opens); err != nil {
		return nil, err
	}
	out.OtherViews, out.OtherOpens = max(views-out.MixViews, 0), max(opens-out.MixOpens, 0)
	// who followed a store and ordered there within a week: of the follows
	// old enough to have had their week
	err = a.DB.QueryRow(ctx, `WITH f AS (SELECT DISTINCT ON (l.customer_id, l.target_brand) l.customer_id, l.target_brand, l.at FROM follow_log l
			WHERE l.followed AND l.target_brand IS NOT NULL AND l.at > now() - make_interval(days => $1 + 7) AND l.at <= now() - interval '7 days'
				AND `+opsOut("l.customer_id")+`
			ORDER BY l.customer_id, l.target_brand, l.at)
		SELECT count(*), count(*) FILTER (WHERE EXISTS (SELECT 1 FROM orders o JOIN brands ob ON ob.id = o.brand_id JOIN brands fb ON fb.id = f.target_brand
			WHERE o.customer_id = f.customer_id AND (ob.id = fb.id OR (fb.chain_brand_id IS NOT NULL AND ob.chain_brand_id = fb.chain_brand_id))
				AND o.created_at > f.at AND o.created_at <= f.at + interval '7 days' AND o.acceptance_status NOT IN ('rejected', 'cancelled'))) FROM f`, followDataDays).
		Scan(&out.StoreFollows, &out.Ordered)
	return out, err
}

// followVisit counts a customer opening the page "关注": once a day each.
func followVisit(ctx context.Context, q Querier, customerID int64) error {
	_, err := q.Exec(ctx, `WITH v AS (INSERT INTO follow_visits (day, customer_id) VALUES (current_date, $1) ON CONFLICT DO NOTHING RETURNING 1)
		INSERT INTO follow_days (day, opens) SELECT current_date, 1 FROM v
		ON CONFLICT (day) DO UPDATE SET opens = follow_days.opens + 1`, customerID)
	return err
}

// followMixSeen counts the posts that "推荐" showed for a follow being seen
// (views) and opened (opens), once a reader a day (the caller saw to that).
func followMixSeen(ctx context.Context, q Querier, views, opens int) error {
	if views == 0 && opens == 0 {
		return nil
	}
	_, err := q.Exec(ctx, `INSERT INTO follow_days (day, mix_views, mix_opens) VALUES (current_date, $1, $2)
		ON CONFLICT (day) DO UPDATE SET mix_views = follow_days.mix_views + EXCLUDED.mix_views, mix_opens = follow_days.mix_opens + EXCLUDED.mix_opens`, views, opens)
	return err
}

// FollowWaiting is how many lines of the page wait for the platform: the
// number on its entry in the menu.
func (a *App) FollowWaiting(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM follow_suspects WHERE status = 'open')
		+ (SELECT count(DISTINCT r.target_id) FROM content_reports r JOIN moderation_cases k ON k.target_kind = 'person' AND k.target_id = r.target_id
			AND k.status = 'open' WHERE r.target_kind = 'person' AND r.reason = 'follow_spam' AND r.outcome = '')`).Scan(&n)
	return n, err
}
