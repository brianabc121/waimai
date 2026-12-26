package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/levels"
	"github.com/jackc/pgx/v5"
)

// The platform's side of 用户等级 (docs/USER_LEVEL_DESIGN.md §11): the
// rules and their log, "试算", the customers one by one, and what the
// platform does to one of them. What each thing is worth and each line of
// a customer's record are shown here and nowhere else (DJ41): no customer
// or store route reads them.

// LevelRuleChange is one number of the rules that a save changed.
type LevelRuleChange struct {
	Path string `json:"path"` // "acts.review_long.pts", "levels.4.min"
	From any    `json:"from"`
	To   any    `json:"to"`
}

// LevelRuleLog is one save of the rules.
type LevelRuleLog struct {
	Version int               `json:"version"`
	At      time.Time         `json:"at"`
	By      string            `json:"by"`
	Changes []LevelRuleChange `json:"changes"`
}

// LevelRunRow is a run as the back office shows it.
type LevelRunRow struct {
	Kind       string     `json:"kind"`
	Day        string     `json:"day"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	People     int        `json:"people"`
	Ups        int        `json:"ups"`
	Downs      int        `json:"downs"`
	Warned     int        `json:"warned"`
	Coupons    int        `json:"coupons"`
}

// LevelRulesView is the rules in force and what goes with them on the
// platform's pages.
type LevelRulesView struct {
	Rules     levels.Rules `json:"rules"`
	Version   int          `json:"version"`
	UpdatedAt *time.Time   `json:"updated_at"`
	Defaults  levels.Rules `json:"defaults"`
	Acts      []string     `json:"acts"`
	Classes   []string     `json:"classes"`
	// People at each level now, Lv1 first; Total is every customer
	People []int `json:"people"`
	Total  int   `json:"total"`
	// waiting for the platform
	TopWait int `json:"top_wait"`
	Suspect int `json:"suspect"`
	Frozen  int `json:"frozen"`
	// Dirty: customers something changed for, waiting for the next run
	Dirty      int          `json:"dirty"`
	LastRun    *LevelRunRow `json:"last_run"`
	LastReview *LevelRunRow `json:"last_review"`
	// LastCoupons: the last month whose coupons were given (DJ35)
	LastCoupons *LevelRunRow   `json:"last_coupons"`
	NextRun     time.Time      `json:"next_run"`
	NextReview  time.Time      `json:"next_review"`
	Log         []LevelRuleLog `json:"log"`
	// Countries with stores, each with its money: where level coupons can
	// be set (DJ35)
	Countries []CouponCountry `json:"countries"`
}

// levelPeople counts the customers at each level: those never worked out
// are at the first.
func levelPeople(ctx context.Context, q Querier, n int) ([]int, int, error) {
	people := make([]int, n)
	var total int
	// the platform's accounts have no level (docs/OPS_API_DESIGN.md YY13, YY16)
	if err := q.QueryRow(ctx, `SELECT count(*) FROM customers WHERE closed_at IS NULL AND ops_at IS NULL`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT l.level, count(*) FROM customer_levels l JOIN customers c ON c.id = l.customer_id
		WHERE c.closed_at IS NULL AND c.ops_at IS NULL AND l.level > 1 GROUP BY l.level`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	above := 0
	for rows.Next() {
		var lv, c int
		if err := rows.Scan(&lv, &c); err != nil {
			return nil, 0, err
		}
		people[min(lv, n)-1] += c
		above += c
	}
	people[0] += max(total-above, 0)
	return people, total, rows.Err()
}

// LevelRulesOf answers the rules in force and the state of the levels.
func (a *App) LevelRulesOf(ctx context.Context) (*LevelRulesView, error) {
	r, ver, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	v := &LevelRulesView{Rules: r, Version: ver, Defaults: levels.Default(), Acts: levels.Acts, Classes: levels.Classes, Log: []LevelRuleLog{}}
	if err := a.DB.QueryRow(ctx, `SELECT updated_at FROM level_rules WHERE id = 1`).Scan(&v.UpdatedAt); err != nil && !isNoRows(err) {
		return nil, err
	}
	if v.People, v.Total, err = levelPeople(ctx, a.DB, len(r.Levels)); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE top_wait), count(*) FILTER (WHERE suspect_at IS NOT NULL),
			count(*) FILTER (WHERE frozen_until > now()), (SELECT count(*) FROM level_dirty)
		FROM customer_levels`).Scan(&v.TopWait, &v.Suspect, &v.Frozen, &v.Dirty); err != nil {
		return nil, err
	}
	last := func(kind string) (*LevelRunRow, error) {
		var x LevelRunRow
		err := a.DB.QueryRow(ctx, `SELECT kind, day::text, started_at, finished_at, people, ups, downs, warned, coupons FROM level_runs
			WHERE kind = ANY($1) ORDER BY started_at DESC, id DESC LIMIT 1`, strings.Split(kind, ",")).
			Scan(&x.Kind, &x.Day, &x.StartedAt, &x.FinishedAt, &x.People, &x.Ups, &x.Downs, &x.Warned, &x.Coupons)
		if isNoRows(err) {
			return nil, nil
		}
		return &x, err
	}
	if v.LastRun, err = last("daily,manual"); err != nil {
		return nil, err
	}
	if v.LastReview, err = last("review"); err != nil {
		return nil, err
	}
	if v.LastCoupons, err = last("coupons"); err != nil {
		return nil, err
	}
	if v.Countries, err = a.CouponCountries(ctx); err != nil {
		return nil, err
	}
	now := time.Now()
	v.NextRun, v.NextReview = r.LastRun(now).AddDate(0, 0, 1), r.NextReview(now)
	rows, err := a.DB.Query(ctx, `SELECT g.version, g.created_at, coalesce(u.display_name, ''), g.changes
		FROM level_rule_log g LEFT JOIN users u ON u.id = g.by_admin ORDER BY g.id DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	v.Log, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (LevelRuleLog, error) {
		var g LevelRuleLog
		var raw []byte
		if err := row.Scan(&g.Version, &g.At, &g.By, &raw); err != nil {
			return g, err
		}
		g.Changes = []LevelRuleChange{}
		return g, json.Unmarshal(raw, &g.Changes)
	})
	return v, err
}

// levelRuleDiff lists the numbers that differ between two sets of rules,
// by their place in the JSON.
func levelRuleDiff(from, to levels.Rules) []LevelRuleChange {
	flat := func(r levels.Rules) map[string]any {
		out := map[string]any{}
		raw, _ := json.Marshal(r)
		var v any
		_ = json.Unmarshal(raw, &v)
		var walk func(path string, v any)
		walk = func(path string, v any) {
			switch x := v.(type) {
			case map[string]any:
				for k, c := range x {
					walk(strings.TrimPrefix(path+"."+k, "."), c)
				}
			case []any:
				for i, c := range x {
					walk(path+"."+strconv.Itoa(i+1), c)
				}
			default:
				out[path] = v
			}
		}
		walk("", v)
		return out
	}
	a, b := flat(from), flat(to)
	out := []LevelRuleChange{}
	for k, v := range a {
		if w, ok := b[k]; !ok || !reflect.DeepEqual(v, w) {
			out = append(out, LevelRuleChange{Path: k, From: v, To: b[k]})
		}
	}
	for k, w := range b {
		if _, ok := a[k]; !ok {
			out = append(out, LevelRuleChange{Path: k, To: w})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// SaveLevelRules saves the platform's rules (§7.4, DJ32). Nobody's level
// moves here: everyone worked out before is put with those to work out,
// and the next day's run does it by the new rules (or "现在重算").
func (a *App) SaveLevelRules(ctx context.Context, actor AdminActor, in levels.Rules) (*LevelRulesView, error) {
	return a.saveLevelRules(ctx, actor, in, nil)
}

// errLevelRulesChanged: someone else saved the rules after the page was read.
var errLevelRulesChanged = Err(http.StatusConflict, "LEVEL_RULES_CHANGED", "the level rules were changed meanwhile: read them again")

// SaveLevelRulesFrom saves the rules as someone changed them on a page that
// had read version from: the page sends every rule, so what another admin
// saved since would be put back without a word (review d70f746 F23-3).
func (a *App) SaveLevelRulesFrom(ctx context.Context, actor AdminActor, in levels.Rules, from int) (*LevelRulesView, error) {
	return a.saveLevelRules(ctx, actor, in, &from)
}

func (a *App) saveLevelRules(ctx context.Context, actor AdminActor, in levels.Rules, from *int) (*LevelRulesView, error) {
	if err := in.Check(); err != nil {
		return nil, ErrValidation(err.Error())
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('level_rules'))`); err != nil {
			return err
		}
		old, ver, err := levelRules(ctx, tx)
		if err != nil {
			return err
		}
		changes := levelRuleDiff(old, in)
		if len(changes) == 0 && ver > 0 {
			return nil
		}
		if from != nil && *from != ver {
			return errLevelRulesChanged
		}
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		ch, err := json.Marshal(changes)
		if err != nil {
			return err
		}
		ver++
		if _, err := tx.Exec(ctx, `INSERT INTO level_rules (id, rules, version, updated_by) VALUES (1, $1, $2, $3)
			ON CONFLICT (id) DO UPDATE SET rules = $1, version = $2, updated_by = $3, updated_at = now()`, raw, ver, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO level_rule_log (version, rules, changes, by_admin) VALUES ($1, $2, $3, $4)`,
			ver, raw, ch, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO level_dirty (customer_id) SELECT customer_id FROM customer_levels ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		// the level coupons' batches follow the countries the rules name (DJ35)
		if err := syncLevelBatches(ctx, tx, in); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "level.rules", "level_rules", 0, map[string]any{"version": ver, "changes": changes})
	})
	if err != nil {
		return nil, err
	}
	return a.LevelRulesOf(ctx)
}

// LevelRunNow is the platform's "现在重算": everyone waiting is worked out
// now instead of at the day's hour. It stops after a while; Left says how
// many still wait.
func (a *App) LevelRunNow(ctx context.Context, actor AdminActor) (LevelRunResult, error) {
	r, ver, err := levelRules(ctx, a.DB)
	if err != nil {
		return LevelRunResult{}, err
	}
	if r.Mode == "off" {
		return LevelRunResult{}, ErrInvalidState("the levels are switched off")
	}
	now := time.Now()
	res, _, failed := a.runLevels(ctx, r, ver, now, now.Add(20*time.Second))
	// some could not be worked out: the others were, and got their coupons,
	// so the run and who asked for it are kept all the same (review d70f746
	// B46-24)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO level_runs (kind, day, started_at, finished_at, people, ups, coupons, by_admin)
			VALUES ('manual', $1, $2, now(), $3, $4, $6, $5)`, levels.Day(now), now, res.People, res.Ups, actor.ID, res.Coupons); err != nil {
			return err
		}
		detail := map[string]any{"people": res.People, "ups": res.Ups, "coupons": res.Coupons, "left": res.Left}
		if failed != nil {
			detail["error"] = failed.Error()
		}
		return adminAudit(ctx, tx, actor, "level.run", "level_rules", 0, detail)
	})
	return res, errors.Join(failed, err)
}

// LevelTryPerson is one customer before and after the rules tried.
type LevelTryPerson struct {
	CustomerID  int64  `json:"customer_id"`
	Nickname    string `json:"nickname"`
	Growth      int    `json:"growth"`
	Level       int    `json:"level"`
	GrowthAfter int    `json:"growth_after"`
	LevelAfter  int    `json:"level_after"`
}

// LevelTry is "试算" (§11.3): what rules not yet saved would do, worked
// out from the real facts of the window.
type LevelTry struct {
	// Customers with facts that were worked out; Sampled: one in Every of
	// them was, and the numbers are that many times what was found
	Customers int  `json:"customers"`
	Sampled   bool `json:"sampled"`
	Every     int  `json:"every"`
	Total     int  `json:"total"`
	// people at each level, Lv1 first: now, and after the next run by the
	// rules tried (those who go up are up; those who would go down wait
	// for their review)
	Now   []int `json:"now"`
	After []int `json:"after"`
	// Ups go up at the next run, TopWait reach the top and wait for the
	// platform, Downs reach less than they have
	Ups     int `json:"ups"`
	TopWait int `json:"top_wait"`
	Downs   int `json:"downs"`
	// the points of each class, all customers together
	ClassesNow   map[string]int   `json:"classes_now"`
	ClassesAfter map[string]int   `json:"classes_after"`
	People       []LevelTryPerson `json:"people"`
	// Coupons: what each country's level coupons would cost (DJ35)
	Coupons []LevelCouponCost `json:"coupons"`
	Ms      int               `json:"ms"`
}

// levelTryMax: more customers than this are tried by a sample.
const levelTryMax = 20000

// TryLevels works out what the rules given would do (§11.3). Nothing is
// written.
func (a *App) TryLevels(ctx context.Context, in levels.Rules) (*LevelTry, error) {
	if err := in.Check(); err != nil {
		return nil, ErrValidation(err.Error())
	}
	start := time.Now()
	cur, _, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	n := max(len(cur.Levels), len(in.Levels))
	out := &LevelTry{Every: 1, ClassesNow: map[string]int{}, ClassesAfter: map[string]int{}, People: []LevelTryPerson{}}
	if out.Now, out.Total, err = levelPeople(ctx, a.DB, n); err != nil {
		return nil, err
	}
	out.After = slices.Clone(out.Now)
	// fewer levels: whoever is above the new top is at it (review d70f746 B46-13)
	for i := len(in.Levels); i < len(out.After); i++ {
		out.After[len(in.Levels)-1] += out.After[i]
		out.After[i] = 0
	}
	since := start.AddDate(0, 0, -levelFactDays)
	if in.Window != "rolling" || cur.Window != "rolling" {
		since = time.Time{}
	}
	var with int
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT customer_id) FROM growth_facts WHERE at >= $1`, since).Scan(&with); err != nil {
		return nil, err
	}
	if with > levelTryMax {
		out.Sampled, out.Every = true, (with+levelTryMax-1)/levelTryMax
	}
	// the level coupons of each country the rules tried name: the month's
	// by the levels people would have, the upgrade ones of those who go up
	costs, err := levelCouponCosts(ctx, a.DB, in)
	if err != nil {
		return nil, err
	}
	costCodes := levelCostCodes(in)
	type state struct {
		level             int
		hold              time.Time
		topOK, frozen, sp bool
		// cc: the country whose level coupons they get, "" for none
		cc string
	}
	states := map[int64]state{}
	rows, err := a.DB.Query(ctx, `SELECT l.customer_id, l.level, l.hold_until, l.top_ok_at IS NOT NULL, l.frozen_until > now(), l.suspect_at IS NOT NULL,
			c.phone, c.closed_at IS NULL
		FROM customer_levels l JOIN customers c ON c.id = l.customer_id WHERE l.customer_id % $1 = 0`, out.Every)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var s state
		var frozen *bool
		var phone string
		var open bool
		if err := rows.Scan(&id, &s.level, &s.hold, &s.topOK, &frozen, &s.sp, &phone, &open); err != nil {
			rows.Close()
			return nil, err
		}
		s.frozen = frozen != nil && *frozen
		if open && !s.frozen && !s.sp {
			s.cc = levelCostCountry(costCodes, phone)
		}
		if c := costs[s.cc]; c != nil {
			c.MonthBy[min(max(s.level, 1), len(in.Levels))-1] += out.Every
		}
		states[id] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the upgrade coupons given before: a level's is given once (DJ35)
	hadUp := map[int64]map[int]bool{}
	if len(costs) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT customer_id, level FROM level_grants WHERE kind = 'up' AND customer_id % $1 = 0`, out.Every)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var lv int
			if err := rows.Scan(&id, &lv); err != nil {
				rows.Close()
				return nil, err
			}
			if hadUp[id] == nil {
				hadUp[id] = map[int]bool{}
			}
			hadUp[id][lv] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	type moved struct {
		LevelTryPerson
		by int
	}
	var movers []moved
	one := func(id int64, facts []levels.Fact) {
		st := states[id]
		if st.level == 0 {
			st.level = 1
		}
		st.level = min(st.level, len(in.Levels))
		before, after := cur.Score(facts, start), in.Score(facts, start)
		for _, c := range levels.Classes {
			out.ClassesNow[c] += before.Classes[c] * out.Every
			out.ClassesAfter[c] += after.Classes[c] * out.Every
		}
		reach := in.Reach(after)
		to, wait := in.Settle(levels.State{Level: st.level, HoldUntil: st.hold, TopOK: st.topOK, Frozen: st.frozen, Suspect: st.sp}, reach)
		if to > st.level {
			out.Ups += out.Every
			out.After[st.level-1] -= out.Every
			out.After[to-1] += out.Every
			if c := costs[st.cc]; c != nil {
				c.MonthBy[st.level-1] -= out.Every
				c.MonthBy[to-1] += out.Every
				for lv := st.level + 1; lv <= to; lv++ {
					if v := in.Coupons[st.cc].Up[lv-1].Value; v > 0 && !hadUp[id][lv] {
						c.Up += out.Every
						c.UpMax += v * int64(out.Every)
					}
				}
			}
		}
		if wait {
			out.TopWait += out.Every
		}
		if reach < st.level && in.Window == "rolling" && !st.frozen {
			out.Downs += out.Every
		}
		out.Customers += out.Every
		by := after.Growth - before.Growth
		if by < 0 {
			by = -by
		}
		// a level that moves comes before points that do; those nothing
		// moves for are not among "变化最大的"
		by += 1000000 * (to - st.level)
		if by == 0 {
			return
		}
		movers = append(movers, moved{LevelTryPerson{CustomerID: id, Growth: before.Growth, Level: st.level,
			GrowthAfter: after.Growth, LevelAfter: to}, by})
		if len(movers) > 400 {
			sort.Slice(movers, func(i, j int) bool { return movers[i].by > movers[j].by })
			movers = movers[:100]
		}
	}
	rows, err = a.DB.Query(ctx, `SELECT customer_id, id, kind, at, amount, currency, n, coalesce(branch_id, 0), flag,
			voided_at IS NOT NULL OR struck_at IS NOT NULL
		FROM growth_facts WHERE at >= $1 AND customer_id % $2 = 0 ORDER BY customer_id, at, id`, since, out.Every)
	if err != nil {
		return nil, err
	}
	var curID int64
	var facts []levels.Fact
	for rows.Next() {
		var id int64
		var f levels.Fact
		if err := rows.Scan(&id, &f.ID, &f.Kind, &f.At, &f.Amount, &f.Currency, &f.N, &f.Store, &f.Flag, &f.Gone); err != nil {
			rows.Close()
			return nil, err
		}
		if id != curID && curID != 0 {
			one(curID, facts)
			facts = facts[:0]
		}
		curID = id
		facts = append(facts, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if curID != 0 {
		one(curID, facts)
	}
	// the five whose points move most (the same five each time: by id when even)
	sort.Slice(movers, func(i, j int) bool {
		if movers[i].by != movers[j].by {
			return movers[i].by > movers[j].by
		}
		if movers[i].Growth != movers[j].Growth {
			return movers[i].Growth > movers[j].Growth
		}
		return movers[i].CustomerID < movers[j].CustomerID
	})
	for _, m := range movers[:min(len(movers), 5)] {
		p := m.LevelTryPerson
		if err := a.DB.QueryRow(ctx, `SELECT nickname FROM customers WHERE id = $1`, p.CustomerID).Scan(&p.Nickname); err != nil && !isNoRows(err) {
			return nil, err
		}
		out.People = append(out.People, p)
	}
	for i := range out.After {
		out.After[i] = max(out.After[i], 0)
	}
	for cc, c := range costs {
		for i, x := range in.Coupons[cc].Month {
			n := max(c.MonthBy[i], 0)
			if x.Value <= 0 {
				n = 0
			}
			c.MonthBy[i], c.MonthMaxBy[i] = n, x.Value*int64(n)
			c.Month, c.MonthMax = c.Month+n, c.MonthMax+x.Value*int64(n)
		}
	}
	out.Coupons = sortedCosts(costs)
	out.Ms = int(time.Since(start).Milliseconds())
	return out, nil
}

// LevelUserRow is a customer on the platform's list.
type LevelUserRow struct {
	CustomerID  int64      `json:"customer_id"`
	Nickname    string     `json:"nickname"`
	Phone       string     `json:"phone"`
	Handle      string     `json:"handle"`
	Level       int        `json:"level"`
	Growth      int        `json:"growth"`
	Suspect     bool       `json:"suspect"`
	TopWait     bool       `json:"top_wait"`
	FrozenUntil *time.Time `json:"frozen_until"`
	Forever     bool       `json:"forever"`
}

func levelFrozen(until *time.Time, now time.Time) (*time.Time, bool) {
	switch {
	case until == nil || !until.After(now):
		return nil, false
	case until.Year() >= 9000:
		return nil, true
	}
	return until, false
}

// LevelUsers lists customers for the platform (§11.4): by a nickname, page
// name or phone, or those waiting for it (suspect, top, frozen).
func (a *App) LevelUsers(ctx context.Context, q, filter string) ([]LevelUserRow, error) {
	q = strings.TrimSpace(q)
	where := `TRUE`
	switch filter {
	case "", "all":
	case "suspect":
		where = `l.suspect_at IS NOT NULL`
	case "top":
		where = `l.top_wait`
	case "frozen":
		where = `l.frozen_until > now()`
	default:
		return nil, ErrValidation("unknown filter")
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.nickname, c.phone, coalesce(p.handle, ''), coalesce(l.level, 1), coalesce(l.growth, 0),
			l.suspect_at IS NOT NULL, coalesce(l.top_wait, false), l.frozen_until
		FROM customers c LEFT JOIN customer_levels l ON l.customer_id = c.id LEFT JOIN community_profiles p ON p.customer_id = c.id
		WHERE `+where+` AND c.closed_at IS NULL
			AND ($1 = '' OR c.nickname ILIKE '%' || $1 || '%' OR p.handle = lower($1) OR `+phoneHas("c.phone", "$2")+`)
		ORDER BY l.suspect_at DESC NULLS LAST, coalesce(l.growth, 0) DESC, c.id DESC LIMIT 100`, q, phoneLook(q))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (LevelUserRow, error) {
		var u LevelUserRow
		var suspect *bool
		err := row.Scan(&u.CustomerID, &u.Nickname, &u.Phone, &u.Handle, &u.Level, &u.Growth, &suspect, &u.TopWait, &u.FrozenUntil)
		u.Suspect = suspect != nil && *suspect
		u.FrozenUntil, u.Forever = levelFrozen(u.FrozenUntil, now)
		return u, err
	})
}

// LevelRecord is one line of a customer's 成长记录: the fact and what it
// is worth by the rules now. Only the platform sees it (DJ41).
type LevelRecord struct {
	ID       int64     `json:"id"`
	Kind     string    `json:"kind"`
	Class    string    `json:"class"`
	Ref      string    `json:"ref"`
	At       time.Time `json:"at"`
	Title    string    `json:"title"`
	Amount   int64     `json:"amount"`
	Currency string    `json:"currency"`
	N        int       `json:"n"`
	Flag     bool      `json:"flag"`
	// Raw by its act alone, Pts after the day's limits; Why says why less
	Raw    int    `json:"raw"`
	Pts    int    `json:"pts"`
	Why    string `json:"why"`
	Void   string `json:"void"`
	Struck bool   `json:"struck"`
	Note   string `json:"note"`
	Shown  string `json:"shown"`
}

// LevelChangeRow is one time a customer's level changed.
type LevelChangeRow struct {
	At     time.Time `json:"at"`
	From   int       `json:"from"`
	To     int       `json:"to"`
	Growth int       `json:"growth"`
	Reason string    `json:"reason"`
	By     string    `json:"by"`
}

// LevelUser is one customer as the platform sees them (§11.4).
type LevelUser struct {
	CustomerID int64     `json:"customer_id"`
	Nickname   string    `json:"nickname"`
	Phone      string    `json:"phone"`
	Handle     string    `json:"handle"`
	Country    string    `json:"country"`
	JoinedAt   time.Time `json:"joined_at"`
	// Level they have, Reach what the score reaches
	// Level, Growth and Reach as the last run left them; Score is their
	// record by the rules as they are now, line by line: the same numbers,
	// except between rules being saved and the next run (DJ32)
	Level     int          `json:"level"`
	Growth    int          `json:"growth"`
	Reach     int          `json:"reach"`
	Score     levels.Score `json:"score"`
	LevelAt   *time.Time   `json:"level_at"`
	HoldUntil *time.Time   `json:"hold_until"`
	WarnAt    *time.Time   `json:"warn_at"`
	// TopWait: reached the top level, the platform has not said yes
	TopWait bool       `json:"top_wait"`
	TopOKAt *time.Time `json:"top_ok_at"`
	// Suspect: why the system marked them, with the numbers
	Suspect     []string      `json:"suspect"`
	SuspectAt   *time.Time    `json:"suspect_at"`
	SuspectWhy  *LevelSuspect `json:"suspect_why"`
	SuspectOKAt *time.Time    `json:"suspect_ok_at"`
	FrozenUntil *time.Time    `json:"frozen_until"`
	Forever     bool          `json:"forever"`
	FrozenNote  string        `json:"frozen_reason"`
	// ComputedAt: the run these numbers are of; Waiting: something changed
	// since, the next run takes it in
	ComputedAt *time.Time       `json:"computed_at"`
	Waiting    bool             `json:"waiting"`
	Changes    []LevelChangeRow `json:"changes"`
	// Records: the latest lines (levelRecordsMax); More: there are older
	// ones (LevelRecordsOf)
	Records []LevelRecord `json:"records"`
	More    bool          `json:"more"`
	// Coupons: the level coupons they were given (DJ35), newest first
	Coupons []LevelGrantRow `json:"coupons"`
}

// levelRecordsMax: the lines of a record shown at a time, the latest first.
const levelRecordsMax = 300

// levelRecords gives the lines before the one with the id (0: the latest),
// and whether there are still older ones.
func levelRecords(facts []levelFactRow, s levels.Score, before int64) ([]LevelRecord, bool) {
	out, i := []LevelRecord{}, len(facts)-1
	if before > 0 {
		for i >= 0 && facts[i].ID != before {
			i--
		}
		i--
	}
	for ; i >= 0 && len(out) < levelRecordsMax; i-- {
		f, l := facts[i], s.Lines[i]
		out = append(out, LevelRecord{ID: f.ID, Kind: f.Kind, Class: levels.ClassOf(f.Kind), Ref: f.Ref, At: f.At, Title: f.Title,
			Amount: f.Amount, Currency: f.Currency, N: f.N, Flag: f.Flag, Raw: l.Raw, Pts: l.Pts, Why: l.Why, Void: f.Void,
			Struck: f.Struck, Note: f.Note, Shown: f.Shown})
	}
	return out, i >= 0
}

// LevelRecordsOf answers a customer's older lines: those the page does not
// show at first, so that every line can be read and, gamed, taken out
// (review d70f746 F23-7).
func (a *App) LevelRecordsOf(ctx context.Context, id, before int64) ([]LevelRecord, bool, error) {
	r, _, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, false, err
	}
	at := time.Now()
	err = a.DB.QueryRow(ctx, `SELECT coalesce(computed_at, now()) FROM customer_levels WHERE customer_id = $1`, id).Scan(&at)
	if err != nil && !isNoRows(err) {
		return nil, false, err
	}
	facts, err := loadLevelFacts(ctx, a.DB, r, id, at)
	if err != nil {
		return nil, false, err
	}
	list, more := levelRecords(facts, r.Score(levelFactsOf(facts), at), before)
	return list, more, nil
}

// LevelUserOf answers one customer: their level, the five classes, and
// their record line by line, as the last run left them.
func (a *App) LevelUserOf(ctx context.Context, id int64) (*LevelUser, error) {
	r, _, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	u := &LevelUser{CustomerID: id, Level: 1, Reach: 1, Suspect: []string{}, Changes: []LevelChangeRow{}, Records: []LevelRecord{},
		Coupons: []LevelGrantRow{}}
	err = a.DB.QueryRow(ctx, `SELECT c.nickname, c.phone, coalesce(p.handle, ''), c.created_at,
			EXISTS (SELECT 1 FROM level_dirty d WHERE d.customer_id = c.id)
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id = $1`, id).
		Scan(&u.Nickname, &u.Phone, &u.Handle, &u.JoinedAt, &u.Waiting)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Country = phoneCountry(u.Phone)
	now := time.Now()
	err = a.DB.QueryRow(ctx, `SELECT level, growth, reach, level_at, hold_until, warn_at, top_wait, top_ok_at, suspect, suspect_at, suspect_ok_at,
			frozen_until, frozen_reason, computed_at FROM customer_levels WHERE customer_id = $1`, id).
		Scan(&u.Level, &u.Growth, &u.Reach, &u.LevelAt, &u.HoldUntil, &u.WarnAt, &u.TopWait, &u.TopOKAt, &u.Suspect, &u.SuspectAt, &u.SuspectOKAt,
			&u.FrozenUntil, &u.FrozenNote, &u.ComputedAt)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	u.FrozenUntil, u.Forever = levelFrozen(u.FrozenUntil, now)
	if u.FrozenUntil == nil && !u.Forever {
		u.FrozenNote = ""
	}
	at := now
	if u.ComputedAt != nil {
		at = *u.ComputedAt
	}
	facts, err := loadLevelFacts(ctx, a.DB, r, id, at)
	if err != nil {
		return nil, err
	}
	u.Score = r.Score(levelFactsOf(facts), at)
	if u.ComputedAt == nil {
		u.Reach = r.Reach(u.Score)
	}
	if u.SuspectAt != nil {
		why, err := levelSuspect(ctx, a.DB, r, id, facts, u.Score, at)
		if err != nil {
			return nil, err
		}
		u.SuspectWhy = &why
	}
	u.Records, u.More = levelRecords(facts, u.Score, 0)
	rows, err := a.DB.Query(ctx, `SELECT g.created_at, g.from_level, g.to_level, g.growth, g.reason, coalesce(x.display_name, '')
		FROM level_changes g LEFT JOIN users x ON x.id = g.by_admin WHERE g.customer_id = $1 ORDER BY g.id DESC LIMIT 30`, id)
	if err != nil {
		return nil, err
	}
	u.Changes, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (LevelChangeRow, error) {
		var g LevelChangeRow
		return g, row.Scan(&g.At, &g.From, &g.To, &g.Growth, &g.Reason, &g.By)
	})
	if err != nil {
		return nil, err
	}
	u.Coupons, err = levelGrants(ctx, a.DB, id)
	return u, err
}

// levelAct is what the platform does to one customer: change, then their
// facts read again and worked out now, at once (DJ30), in one transaction.
func (a *App) levelAct(ctx context.Context, actor AdminActor, id int64, action string, detail map[string]any, step levelStep,
	change func(tx pgx.Tx, row levelRow, now time.Time) error) (*LevelUser, error) {
	r, ver, err := levelRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var open bool
		if err := tx.QueryRow(ctx, `SELECT closed_at IS NULL FROM customers WHERE id = $1`, id).Scan(&open); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if !open {
			// nobody is behind it any more (review d70f746 B46-22)
			return ErrInvalidState("this account is closed")
		}
		row, err := lockLevelRow(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if err := change(tx, row, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM level_dirty WHERE customer_id = $1`, id); err != nil {
			return err
		}
		if err := syncLevelFacts(ctx, tx, r, id, now); err != nil {
			return err
		}
		done, err := recalcLevel(ctx, tx, r, ver, id, now, step, actor.ID)
		if err != nil {
			return err
		}
		if detail == nil {
			detail = map[string]any{}
		}
		detail["level_from"], detail["level_to"], detail["growth"] = done.From, done.To, done.Growth
		if err := tellLevelAct(ctx, tx, r, id, action, detail, done, now); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, action, "customer", id, detail)
	})
	if err != nil {
		return nil, err
	}
	return a.LevelUserOf(ctx, id)
}

// LevelAdjustIn is the platform's plus or minus (§11.4).
type LevelAdjustIn struct {
	Points int `json:"points"`
	// Note: why, for the platform's own record; Shown: a sentence the
	// customer is told
	Note  string `json:"note"`
	Shown string `json:"shown"`
	// Key: the request's Idempotency-Key. Sent again after an answer that
	// was lost, it is found and not counted twice (review d70f746 F23-6)
	Key string `json:"-"`
}

// errLevelAgain: the adjustment is there already, nothing is done again.
var errLevelAgain = errors.New("level: adjusted already")

// AdjustLevel adds to or takes from a customer's 成长值 by hand. It counts
// as a fact of now, in no class, with no limit of a day.
func (a *App) AdjustLevel(ctx context.Context, actor AdminActor, id int64, in LevelAdjustIn) (*LevelUser, error) {
	in.Note, in.Shown = strings.TrimSpace(in.Note), strings.TrimSpace(in.Shown)
	if in.Points == 0 || in.Points < -100000 || in.Points > 100000 {
		return nil, ErrValidation("the points are between -100000 and 100000, not 0")
	}
	if in.Note == "" || len([]rune(in.Note)) > 500 || len([]rune(in.Shown)) > 200 {
		return nil, ErrValidation("say why (500 characters at most); the words for the customer are 200 at most")
	}
	if len(in.Key) > 100 {
		return nil, ErrValidation("the Idempotency-Key is 100 characters at most")
	}
	u, err := a.levelAct(ctx, actor, id, "level.adjust", map[string]any{"points": in.Points, "note": in.Note, "shown": in.Shown}, levelRun,
		func(tx pgx.Tx, _ levelRow, now time.Time) error {
			tag, err := tx.Exec(ctx, `INSERT INTO growth_facts (customer_id, kind, ref, at, n, note, shown, by_admin)
				VALUES ($1, 'adjust', 'adjust:' || coalesce(nullif($7, ''), nextval('growth_facts_id_seq')::text), $2, $3, $4, $5, $6)
				ON CONFLICT (customer_id, kind, ref) DO NOTHING`, id, now, in.Points, in.Note, in.Shown, actor.ID, in.Key)
			if err != nil || tag.RowsAffected() == 1 {
				return err
			}
			var same bool
			if err := tx.QueryRow(ctx, `SELECT n = $3 AND note = $4 AND shown = $5 FROM growth_facts
				WHERE customer_id = $1 AND kind = 'adjust' AND ref = 'adjust:' || $2`, id, in.Key, in.Points, in.Note, in.Shown).Scan(&same); err != nil {
				return err
			}
			if !same {
				return Err(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "this Idempotency-Key was used for another adjustment")
			}
			return errLevelAgain
		})
	if errors.Is(err, errLevelAgain) {
		return a.LevelUserOf(ctx, id)
	}
	return u, err
}

// LevelFreezeIn freezes a customer's level (DJ33) or lets it go.
type LevelFreezeIn struct {
	// Days: 0 lets it go, -1 is for good
	Days   int    `json:"days"`
	Reason string `json:"reason"`
}

func levelFreezeUntil(days int, now time.Time) (*time.Time, error) {
	switch {
	case days == 0:
		return nil, nil
	case days == -1:
		return &levelForever, nil
	case days < 0 || days > 3650:
		return nil, ErrValidation("freeze for 1 to 3650 days, or -1 for good")
	}
	t := now.AddDate(0, 0, days)
	return &t, nil
}

// FreezeLevel freezes a customer's level: their 成长值 is still worked out,
// but they do not go up (DJ33); or lets a frozen one go.
func (a *App) FreezeLevel(ctx context.Context, actor AdminActor, id int64, in LevelFreezeIn) (*LevelUser, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	until, err := levelFreezeUntil(in.Days, time.Now())
	if err != nil {
		return nil, err
	}
	if until != nil && (in.Reason == "" || len([]rune(in.Reason)) > 500) {
		return nil, ErrValidation("say why (500 characters at most)")
	}
	action := "level.freeze"
	if until == nil {
		action, in.Reason = "level.unfreeze", ""
	}
	detail := map[string]any{"days": in.Days, "reason": in.Reason}
	return a.levelAct(ctx, actor, id, action, detail, levelRun,
		func(tx pgx.Tx, _ levelRow, _ time.Time) error {
			if _, err := tx.Exec(ctx, `UPDATE customer_levels SET frozen_until = $2, frozen_reason = $3 WHERE customer_id = $1`, id, until, in.Reason); err != nil {
				return err
			}
			if until == nil {
				return nil
			}
			// frozen: the level coupons not used yet are taken back (DJ33)
			n, err := voidLevelCoupons(ctx, tx, id)
			if n > 0 {
				detail["coupons_void"] = n
			}
			return err
		})
}

// ClearLevelSuspect is the platform's "没问题" for a customer the system
// marked (§12.6): they go up again, and are not marked again for a while.
func (a *App) ClearLevelSuspect(ctx context.Context, actor AdminActor, id int64) (*LevelUser, error) {
	return a.levelAct(ctx, actor, id, "level.suspect_ok", nil, levelRun, func(tx pgx.Tx, row levelRow, now time.Time) error {
		if row.suspectAt == nil {
			return ErrInvalidState("this customer is not marked")
		}
		_, err := tx.Exec(ctx, `UPDATE customer_levels SET suspect = '{}', suspect_at = NULL, suspect_ok_at = $2 WHERE customer_id = $1`, id, now)
		return err
	})
}

// LevelSpamIn is the platform's "确认刷分" (§12.7).
type LevelSpamIn struct {
	// Facts: the lines of the record that were gamed
	Facts  []int64 `json:"facts"`
	Reason string  `json:"reason"`
	Shown  string  `json:"shown"`
	// Freeze: 0 not, days, or -1 for good
	Freeze int `json:"freeze"`
}

// ConfirmLevelSpam takes the lines the platform found gamed out of a
// customer's record for good, and sets their level by what is left at
// once: no waiting for the month's review, not one level at a time, no 60
// days' hold (those are for honest customers, DJ33).
func (a *App) ConfirmLevelSpam(ctx context.Context, actor AdminActor, id int64, in LevelSpamIn) (*LevelUser, error) {
	in.Reason, in.Shown = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Shown)
	slices.Sort(in.Facts)
	in.Facts = slices.Compact(in.Facts)
	if len(in.Facts) == 0 || len(in.Facts) > 1000 {
		return nil, ErrValidation("pick the lines that were gamed")
	}
	if in.Reason == "" || len([]rune(in.Reason)) > 500 || len([]rune(in.Shown)) > 200 {
		return nil, ErrValidation("say why (500 characters at most); the words for the customer are 200 at most")
	}
	until, err := levelFreezeUntil(in.Freeze, time.Now())
	if err != nil {
		return nil, err
	}
	detail := map[string]any{"facts": in.Facts, "reason": in.Reason, "shown": in.Shown, "freeze": in.Freeze}
	return a.levelAct(ctx, actor, id, "level.spam", detail, levelSpam, func(tx pgx.Tx, _ levelRow, now time.Time) error {
		tag, err := tx.Exec(ctx, `UPDATE growth_facts SET struck_at = $3, struck_by = $4, note = $5, shown = $6
			WHERE customer_id = $1 AND id = ANY($2) AND struck_at IS NULL AND kind NOT IN ('adjust', 'strike', 'removed', 'meetup_noshow')`,
			id, in.Facts, now, actor.ID, in.Reason, in.Shown)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(in.Facts) {
			return ErrValidation(fmt.Sprintf("%d of the lines are not this customer's, were taken out already, or cannot be", len(in.Facts)-int(tag.RowsAffected())))
		}
		// decided: no longer among the marked, and not marked again at once.
		// The platform's yes to the top level goes too (recalcLevel)
		sql := `UPDATE customer_levels SET suspect = '{}', suspect_at = NULL, suspect_ok_at = $2`
		args := []any{id, now}
		if until != nil {
			sql += `, frozen_until = $3, frozen_reason = $4`
			args = append(args, until, in.Reason)
		}
		if _, err := tx.Exec(ctx, sql+` WHERE customer_id = $1`, args...); err != nil || until == nil {
			return err
		}
		// frozen with it: the level coupons not used yet are taken back, as FreezeLevel does (DJ33)
		n, err := voidLevelCoupons(ctx, tx, id)
		if n > 0 {
			detail["coupons_void"] = n
		}
		return err
	})
}

// ConfirmLevelTop is the platform's yes or no to a customer who reached
// the top level (DJ30): yes, and it shows; no, and they stay a level below
// and are not asked about again for a while.
func (a *App) ConfirmLevelTop(ctx context.Context, actor AdminActor, id int64, yes bool) (*LevelUser, error) {
	action := map[bool]string{true: "level.top_ok", false: "level.top_no"}[yes]
	return a.levelAct(ctx, actor, id, action, nil, levelTop, func(tx pgx.Tx, _ levelRow, now time.Time) error {
		var wait bool
		if err := tx.QueryRow(ctx, `SELECT top_wait FROM customer_levels WHERE customer_id = $1`, id).Scan(&wait); err != nil {
			return err
		}
		if !wait {
			return ErrInvalidState("this customer is not waiting for the top level")
		}
		if yes {
			_, err := tx.Exec(ctx, `UPDATE customer_levels SET top_ok_at = $2, top_no_at = NULL WHERE customer_id = $1`, id, now)
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE customer_levels SET top_ok_at = NULL, top_no_at = $2, top_wait = false WHERE customer_id = $1`, id, now)
		return err
	})
}
