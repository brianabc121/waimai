package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The times of the checklists (docs/CHECKLIST_DESIGN.md §6, §7): made for
// each store a day ahead of when they start, done item by item on the
// workbench, closed when their time is over.

const (
	// an item done by mistake can be taken back this long after (§7.2)
	ckUndoWindow = 2 * time.Minute
	// and its time stays open at least this long after, to do it again
	ckUndoRedo = 5 * time.Minute
	// "快到点": this long before an item or a time is due
	ckSoon = 10 * time.Minute
	// a store that has not used attendance this long reminds everyone, not
	// only the people at work (§5.3)
	ckAttendanceDays = 14
	ckTextMax        = 300
)

var (
	errCkNotYet = Err(http.StatusConflict, "NOT_YET", "this checklist has not started yet")
	errCkClosed = Err(http.StatusConflict, "CLOSED", "this checklist is closed")
	errCkNotYou = Err(http.StatusForbidden, "NOT_YOURS", "this checklist is not sent to you")
)

// ---- who does it ----

// ckPerson is one person of a store, as the targets see them.
type ckPerson struct {
	ID    int64
	Name  string
	Role  string
	Posts []Post
}

// ckPeople reads the active people of a store and their posts.
func ckPeople(ctx context.Context, q Querier, branchID int64) ([]ckPerson, error) {
	rows, err := q.Query(ctx, `SELECT u.id, u.display_name, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY u.id`, branchID)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ckPerson, error) {
		var p ckPerson
		return p, r.Scan(&p.ID, &p.Name, &p.Role)
	})
	if err != nil {
		return nil, err
	}
	posts, err := loadPosts(ctx, q, `p.branch_id=$1`, branchID)
	if err != nil {
		return nil, err
	}
	for i := range people {
		people[i].Posts = posts[postKey{people[i].ID, branchID}]
	}
	return people, nil
}

// matches says whether the target takes in the person.
func (t ChecklistTarget) matches(p ckPerson) bool {
	switch t.Kind {
	case "all":
		return p.Role != "owner"
	case "user":
		return t.UserID != nil && *t.UserID == p.ID
	case "manager", "cashier":
		return p.Role == t.Kind
	}
	for _, x := range p.Posts {
		switch {
		case t.Kind == "station" && x.Kind == PostStation && strings.EqualFold(strings.TrimSpace(x.StationName), t.Name),
			t.Kind == "custom" && x.Kind == PostCustom && strings.EqualFold(strings.TrimSpace(x.CustomName), t.Name),
			t.Kind == x.Kind && t.Kind != "station" && t.Kind != "custom":
			return true
		}
	}
	return false
}

// ckAssigned is who of the people the checklist is sent to.
func ckAssigned(targets []ChecklistTarget, people []ckPerson) []int64 {
	out := []int64{}
	for _, p := range people {
		for _, t := range targets {
			if t.matches(p) {
				out = append(out, p.ID)
				break
			}
		}
	}
	return out
}

// ckDuty is who is at work in a store now; all is set when the store does
// not use attendance, and everyone counts as at work.
type ckDuty struct {
	on  map[int64]bool
	all bool
	// off: on approved leave (docs/STAFF_REQUEST_DESIGN.md §6.5): no
	// checklists of their own, no reminders
	off map[int64]bool
}

func (d ckDuty) at(id int64) bool { return !d.off[id] && (d.all || d.on[id]) }

// ckOnDuty is who is at work in a store now; at (the worker's minute, a
// test's) says when "now" is for leave.
func ckOnDuty(ctx context.Context, q Querier, branchID int64, at ...time.Time) (ckDuty, error) {
	d := ckDuty{on: map[int64]bool{}}
	now := time.Now()
	if len(at) > 0 {
		now = at[0]
	}
	var err error
	if d.off, err = onLeaveAt(ctx, q, branchID, now); err != nil {
		return d, err
	}
	var used bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE branch_id=$1 AND NOT voided
		AND started_at > now() - make_interval(days => $2))`, branchID, ckAttendanceDays).Scan(&used); err != nil {
		return d, err
	}
	d.all = !used
	err = rowsEach(ctx, q, `SELECT user_id FROM staff_shifts WHERE branch_id=$1 AND ended_at IS NULL AND NOT voided
		UNION SELECT rs.user_id FROM rider_status rs WHERE rs.on_duty AND EXISTS (SELECT 1 FROM staff_posts p
			WHERE p.user_id = rs.user_id AND p.branch_id=$1 AND p.kind='rider')`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		d.on[id] = true
		return nil
	})
	return d, err
}

// ---- the store's clock ----

type ckBranch struct {
	ckStore
	id        int64
	name      string
	preparing bool
}

func loadCkBranch(ctx context.Context, q Querier, branchID int64) (*ckBranch, error) {
	b := &ckBranch{id: branchID}
	var tz string
	if err := q.QueryRow(ctx, `SELECT name, timezone, open_time, close_time, opened_at IS NULL FROM branches WHERE id=$1`, branchID).
		Scan(&b.name, &tz, &b.open, &b.shut, &b.preparing); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	b.loc = loc
	if b.plans, err = workShiftPlans(ctx, q, branchID); err != nil {
		return nil, err
	}
	return b, nil
}

// today is the store's date now, at midnight.
func (b *ckBranch) today(now time.Time) time.Time {
	l := now.In(b.loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, b.loc)
}

// ---- making the times ----

type ckRunKey struct {
	checklist int64
	day       string
	seq       int
	user      int64
}

type ckRunRow struct {
	id                  int64
	starts, due, closes time.Time
	status              string
}

// ckDayKey is a checklist's day, shared (user 0) or of one person.
type ckDayKey struct {
	checklist int64
	day       string
	user      int64
}

type ckHaveRun struct {
	seq int
	row ckRunRow
}

// ckDaySlots are a day's times of a checklist; of tomorrow, only those that
// start before it does (tonight: an hour before opening), the rest being
// made tomorrow (B18-4).
func ckDaySlots(rule ckRule, day, today time.Time, st ckStore) []ckSlot {
	slots := rule.slots(day, st)
	if day.After(today) {
		slots = slices.DeleteFunc(slots, func(sl ckSlot) bool { return !sl.Start.Before(day) })
	}
	return slots
}

// ckNumber numbers a day's slots of a checklist by the times already made
// for it (shared, or one person's): a slot is the time that starts when it
// does; a time begun or over keeps its number, so a slot changed or added
// in the day takes a new number rather than that one; changed again before
// it begins, a time keeps its number and is made again (B18-3).
func ckNumber(slots []ckSlot, runs []ckHaveRun, now time.Time) []ckSlot {
	out := slices.Clone(slots)
	claimed := map[int]bool{}
	fixed := map[int]bool{}
	top := 0
	for _, r := range runs {
		top = max(top, r.seq)
		if r.row.status != "open" || !r.row.starts.After(now) {
			fixed[r.seq] = true
		}
	}
	matched := make([]bool, len(out))
	for i, sl := range out {
		for _, r := range runs {
			if !claimed[r.seq] && r.row.starts.Equal(sl.Start) {
				out[i].Seq, matched[i], claimed[r.seq] = r.seq, true, true
				break
			}
		}
	}
	for i := range out {
		if matched[i] {
			continue
		}
		if claimed[out[i].Seq] || fixed[out[i].Seq] {
			top++
			out[i].Seq = top
		}
		claimed[out[i].Seq] = true
		top = max(top, out[i].Seq)
	}
	return out
}

// PlanChecklists makes the times of every store's checklists (the worker,
// every minute). It answers how many were made.
func (a *App) PlanChecklists(ctx context.Context) (int, error) {
	var branches []int64
	// only the stores with 每日清单 on (docs/MERCHANT_FEATURES_DESIGN.md GJ19)
	if err := a.DB.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT cb.branch_id FROM checklist_branches cb
		JOIN checklists c ON c.id = cb.checklist_id WHERE c.status='on' AND feature_on(cb.branch_id, 'checklists'))`).Scan(&branches); err != nil {
		return 0, err
	}
	n := 0
	now := time.Now()
	for _, b := range branches {
		if ctx.Err() != nil {
			break
		}
		m, err := a.planBranch(ctx, b, now)
		if err != nil {
			return n, fmt.Errorf("checklists of store %d: %w", b, err)
		}
		n += m
	}
	return n, nil
}

func (a *App) planChecklists(ctx context.Context, branchID int64, now time.Time) error {
	_, err := a.planBranch(ctx, branchID, now)
	return err
}

// planBranch makes yesterday's and today's times of a store's checklists
// that are not over yet; a time not yet started that no longer fits the
// checklist (it changed, or the opening hours did) is made again. A shared
// time is made ahead for the day; an "each" one for every person sent it who
// is at work while it is open.
func (a *App) planBranch(ctx context.Context, branchID int64, now time.Time) (int, error) {
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		if isNoRows(err) {
			return 0, nil
		}
		return 0, err
	}
	if b.preparing {
		return 0, nil
	}
	lists, err := loadChecklists(ctx, a.DB, `c.status='on' AND EXISTS (SELECT 1 FROM checklist_branches cb
		WHERE cb.checklist_id = c.id AND cb.branch_id=$1)`, branchID)
	if err != nil {
		return 0, err
	}
	today := b.today(now)
	// tomorrow too, for its times that start tonight (an hour before the
	// store opens): made ahead like today's, reminded on time (B18-4)
	days := []time.Time{today.AddDate(0, 0, -1), today, today.AddDate(0, 0, 1)}
	// no times for the days before a checklist was written: one written at
	// 00:05 is not yesterday's, though yesterday's would be open till 02:00
	born := map[int64]string{}
	if len(lists) > 0 {
		ids := make([]int64, len(lists))
		for i, c := range lists {
			ids[i] = c.ID
		}
		if err := rowsEach(ctx, a.DB, `SELECT id, created_at FROM checklists WHERE id = ANY($1) AND created_at <= $2`, []any{ids, now},
			func(r pgx.Rows) error {
				var id int64
				var at time.Time
				if err := r.Scan(&id, &at); err != nil {
					return err
				}
				born[id] = b.today(at).Format("2006-01-02")
				return nil
			}); err != nil {
			return 0, err
		}
	}
	// a day the store is shut makes no times (§6.3)
	off, err := daysOff(ctx, a.DB, branchID, []string{days[0].Format("2006-01-02"), days[1].Format("2006-01-02"), days[2].Format("2006-01-02")})
	if err != nil {
		return 0, err
	}
	have := map[ckRunKey]ckRunRow{}
	byDay := map[ckDayKey][]ckHaveRun{}
	if err := rowsEach(ctx, a.DB, `SELECT id, checklist_id, to_char(day, 'YYYY-MM-DD'), seq, COALESCE(user_id, 0), starts_at, due_at,
			closes_at, status FROM checklist_runs WHERE branch_id=$1 AND day >= $2::date`, []any{branchID, days[0].Format("2006-01-02")},
		func(r pgx.Rows) error {
			var k ckRunKey
			var row ckRunRow
			if err := r.Scan(&row.id, &k.checklist, &k.day, &k.seq, &k.user, &row.starts, &row.due, &row.closes, &row.status); err != nil {
				return err
			}
			have[k] = row
			dk := ckDayKey{k.checklist, k.day, k.user}
			byDay[dk] = append(byDay[dk], ckHaveRun{k.seq, row})
			return nil
		}); err != nil {
		return 0, err
	}
	var people []ckPerson
	var duty ckDuty
	loaded := false
	load := func() error {
		if loaded {
			return nil
		}
		loaded = true
		var err error
		if people, err = ckPeople(ctx, a.DB, branchID); err != nil {
			return err
		}
		duty, err = ckOnDuty(ctx, a.DB, branchID, now)
		return err
	}
	made := 0
	want := map[ckRunKey]bool{}
	// a time not started yet is deleted, and made again when the checklist wants it
	drop := func(id int64) error {
		_, err := a.DB.Exec(ctx, `DELETE FROM checklist_runs WHERE id=$1 AND status='open' AND starts_at > $2`, id, now)
		return err
	}
	for _, c := range lists {
		rule := c.rule()
		for _, day := range days {
			d := day.Format("2006-01-02")
			if _, shut := off[d]; shut || d < born[c.ID] {
				continue
			}
			slots := ckDaySlots(rule, day, today, b.ckStore)
			if c.Split == "each" {
				// a person's own time: made once it starts, while they work
				open := slices.ContainsFunc(slots, func(sl ckSlot) bool { return sl.Close.After(now) && !sl.Start.After(now) })
				if !open {
					continue
				}
				if err := load(); err != nil {
					return made, err
				}
				for _, id := range ckAssigned(c.Targets, people) {
					for _, sl := range ckNumber(slots, byDay[ckDayKey{c.ID, d, id}], now) {
						if !sl.Close.After(now) || sl.Start.After(now) {
							continue
						}
						k := ckRunKey{c.ID, d, sl.Seq, id}
						want[k] = true
						if _, ok := have[k]; ok || !duty.at(id) {
							continue
						}
						uid := id
						ok, err := a.makeRun(ctx, c, branchID, d, sl, &uid, []int64{id})
						if err != nil {
							return made, err
						}
						if ok {
							made++
						}
					}
				}
				continue
			}
			for _, sl := range ckNumber(slots, byDay[ckDayKey{c.ID, d, 0}], now) {
				if !sl.Close.After(now) {
					continue
				}
				k := ckRunKey{c.ID, d, sl.Seq, 0}
				want[k] = true
				if row, ok := have[k]; ok {
					if row.status != "open" || !row.starts.After(now) ||
						(row.starts.Equal(sl.Start) && row.due.Equal(sl.Due) && row.closes.Equal(sl.Close)) {
						continue
					}
					// not started, and the checklist or the opening hours changed
					if err := drop(row.id); err != nil {
						return made, err
					}
				}
				if err := load(); err != nil {
					return made, err
				}
				ok, err := a.makeRun(ctx, c, branchID, d, sl, nil, ckAssigned(c.Targets, people))
				if err != nil {
					return made, err
				}
				if ok {
					made++
				}
			}
		}
	}
	// times not yet started that no checklist wants any more (it was taken
	// off this store, a day or a time was dropped)
	for k, row := range have {
		if !want[k] && row.status == "open" && row.starts.After(now) {
			if err := drop(row.id); err != nil {
				return made, err
			}
		}
	}
	if made > 0 {
		_ = notify(ctx, a.DB, Event{BranchID: branchID})
	}
	return made, nil
}

// makeRun writes one time of a checklist with its items. It answers false
// when another worker made it first.
func (a *App) makeRun(ctx context.Context, c *Checklist, branchID int64, day string, sl ckSlot, user *int64, assignees []int64) (bool, error) {
	made := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO checklist_runs (checklist_id, branch_id, day, seq, user_id, name, icon, starts_at, due_at,
				closes_at, assignees, closes_planned) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$10)
			ON CONFLICT (checklist_id, branch_id, day, seq, COALESCE(user_id, 0)) DO NOTHING RETURNING id`,
			c.ID, branchID, day, sl.Seq, user, c.Name, c.Icon, sl.Start, sl.Due, sl.Close, assignees).Scan(&id)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		made = true
		for i, it := range c.Items {
			at, due := itemTimes(sl, it.AtMin, c.GraceMin)
			if _, err := tx.Exec(ctx, `INSERT INTO checklist_marks (run_id, item_id, sort, name, method, min_photos, max_photos, album,
				selfie, at_time, due_at, unit, low, high, fixes, retest_min, tell_boss, skippable, skip_reasons)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`, id, it.ID, i, it.Name, it.Method,
				it.MinPhotos, it.MaxPhotos, it.Album, it.Selfie, at, due, it.Unit, it.Low, it.High, it.Fixes, it.RetestMin, it.TellBoss,
				it.Skippable, it.SkipReasons); err != nil {
				return err
			}
		}
		return nil
	})
	return made, err
}

// CloseChecklists ends the times whose closing came: what is not done is
// missed (§6.2). It answers how many were closed.
func (a *App) CloseChecklists(ctx context.Context) (int, error) {
	return a.closeChecklists(ctx, time.Now())
}

func (a *App) closeChecklists(ctx context.Context, now time.Time) (int, error) {
	var branches []int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks m SET status='missed' FROM checklist_runs r
			WHERE m.run_id = r.id AND r.status='open' AND r.closes_at <= $1 AND m.status IN ('todo', 'redo')`, now); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `WITH closed AS (UPDATE checklist_runs r SET
				status = CASE WHEN EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.status='missed') THEN 'missed'
					WHEN EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.late_min > 0) THEN 'late' ELSE 'done' END,
				done_at = COALESCE(r.done_at, (SELECT max(m.done_at) FROM checklist_marks m WHERE m.run_id = r.id))
			WHERE r.status='open' AND r.closes_at <= $1 RETURNING r.branch_id)
			SELECT ARRAY(SELECT DISTINCT branch_id FROM closed)`, now).Scan(&branches)
	})
	if err != nil {
		return 0, err
	}
	for _, b := range branches {
		_ = notify(ctx, a.DB, Event{BranchID: b})
	}
	return len(branches), nil
}

// settleRun sets a time's status from its items: done when all are done,
// late when one was late, open while one is left; a missed time whose last
// missed item came in from offline is done (or late) after all.
func settleRun(ctx context.Context, tx pgx.Tx, runID int64) error {
	_, err := tx.Exec(ctx, `UPDATE checklist_runs r SET
			status = CASE WHEN EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.status IN ('todo', 'redo')) THEN 'open'
				WHEN EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.status='missed') THEN 'missed'
				WHEN EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.late_min > 0) THEN 'late' ELSE 'done' END,
			done_at = CASE WHEN EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.status IN ('todo', 'redo')) THEN NULL
				ELSE (SELECT max(m.done_at) FROM checklist_marks m WHERE m.run_id = r.id) END
		WHERE r.id=$1 AND r.status IN ('open', 'done', 'late', 'missed')`, runID)
	return err
}

// ---- what is shown ----

// CkMark is one item of a time, as the workbench and the back office show it.
type CkMark struct {
	ID         int64      `json:"id"`
	ItemID     *int64     `json:"item_id"`
	Name       string     `json:"name"`
	Note       string     `json:"note"`
	Method     string     `json:"method"`
	MinPhotos  int        `json:"min_photos"`
	MaxPhotos  int        `json:"max_photos"`
	Album      bool       `json:"album"`
	Selfie     bool       `json:"selfie"`
	AtTime     *time.Time `json:"at_time"`
	DueAt      time.Time  `json:"due_at"`
	Status     string     `json:"status"`
	State      string     `json:"state"`
	DoneBy     *int64     `json:"done_by"`
	DoneByName string     `json:"done_by_name"`
	DoneAt     *time.Time `json:"done_at"`
	LateMin    int        `json:"late_min"`
	Text       string     `json:"text"`
	Distance   *int       `json:"distance_m"`
	Via        string     `json:"via"`
	Photos     []int64    `json:"photos"`
	// Purged: the photos were kept their time and are gone
	Purged int     `json:"purged"`
	Refs   []int64 `json:"refs"`
	// CanUndo: the person did it within the last two minutes
	CanUndo bool `json:"can_undo"`

	// a number and its range, an ok / abnormal answer (§7.4)
	Unit        string   `json:"unit"`
	Low         *float64 `json:"low"`
	High        *float64 `json:"high"`
	Fixes       []string `json:"fixes"`
	RetestMin   int      `json:"retest_min"`
	Skippable   bool     `json:"skippable"`
	SkipReasons []string `json:"skip_reasons"`
	Value       *float64 `json:"value"`
	OK          *bool    `json:"ok"`
	// Abnormal: the number was out of range, or the answer was "abnormal";
	// Fix is what was done about it
	Abnormal bool   `json:"abnormal"`
	Fix      string `json:"fix"`
	// RetestOf: this item retests that one; RedoOf: it does that one again
	// after the manager sent it back
	RetestOf *int64 `json:"retest_of"`
	RedoOf   *int64 `json:"redo_of"`
	// the manager's look (§9.2): ok (fine) or redo (sent back), and a line
	Review     string     `json:"review"`
	ReviewBy   string     `json:"review_by"`
	ReviewAt   *time.Time `json:"review_at"`
	ReviewNote string     `json:"review_note"`
	// what looks wrong about it (§10): away, no_pos, fast, same_photo,
	// not_live, same_number, offline. Only managers see them; the person
	// sees Watched, "the manager will look at it", and Offline
	Flags   []string `json:"flags,omitempty"`
	Offline bool     `json:"offline"`
	Watched bool     `json:"watched,omitempty"`
	// How: the training manual hung on the item ("怎么做", §5.4), on the
	// workbench where the person may read it
	How *CkHow `json:"how,omitempty"`
	// Stock: a count or goods-in item's sheet and the document that ticked
	// it (docs/INVENTORY_DESIGN.md §27.7)
	Stock *CkStock `json:"stock,omitempty"`

	manualID, manualStep *int64
}

// CkRun is one time of a checklist.
type CkRun struct {
	ID          int64     `json:"id"` // 0: an "each" time not made yet
	ChecklistID int64     `json:"checklist_id"`
	Name        string    `json:"name"`
	Icon        string    `json:"icon"`
	Day         string    `json:"day"`
	Seq         int       `json:"seq"`
	Split       string    `json:"split"`
	UserID      *int64    `json:"user_id"`
	StartsAt    time.Time `json:"starts_at"`
	DueAt       time.Time `json:"due_at"`
	ClosesAt    time.Time `json:"closes_at"`
	Status      string    `json:"status"`
	// State is what it is now: upcoming, todo, soon, late, done, late_done,
	// missed, skipped (§6.2)
	State string `json:"state"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	// LateMin: how late it is (open) or was (done late)
	LateMin   int        `json:"late_min"`
	DoneAt    *time.Time `json:"done_at"`
	Assignees []int64    `json:"assignees"`
	Doers     []int64    `json:"doers"`
	Photos    int        `json:"photos"`
	// NextAt is the next own time of an item not done
	NextAt *time.Time `json:"next_at"`
	Marks  []CkMark   `json:"marks,omitempty"`
	// a time not done: this once (run) or the day the store was shut (day)
	SkipKind   string `json:"skip_kind"`
	SkipReason string `json:"skip_reason"`
	// Abnormal: items with an abnormal answer; Unseen: of them, not yet
	// looked at by a manager
	Abnormal int `json:"abnormal"`
	Unseen   int `json:"unseen"`
}

// runState is a time's state now.
func runState(now time.Time, status string, starts, due time.Time) string {
	switch status {
	case "done":
		return "done"
	case "late":
		return "late_done"
	case "missed":
		return "missed"
	case "skipped":
		return "skipped"
	}
	switch {
	case now.Before(starts):
		return "upcoming"
	case !now.Before(due):
		return "late"
	case !now.Before(due.Add(-ckSoon)):
		return "soon"
	}
	return "todo"
}

// markState is an item's state now: an abnormal answer and one the
// manager sent back show as such (§6.2).
func markState(now time.Time, m *CkMark, runStarts time.Time) string {
	switch m.Status {
	case "done":
		switch {
		case m.Review == "redo":
			return "returned"
		case m.Abnormal:
			return "abnormal"
		case m.LateMin > 0:
			return "late_done"
		}
		return "done"
	case "missed", "skipped":
		return m.Status
	}
	switch {
	case now.Before(runStarts):
		return "upcoming"
	case !now.Before(m.DueAt):
		return "late"
	case m.AtTime != nil && !now.Before(*m.AtTime), !now.Before(m.DueAt.Add(-ckSoon)):
		return "soon"
	}
	return "todo"
}

func lateMinutes(now, due time.Time) int {
	if !now.After(due) {
		return 0
	}
	return int(math.Ceil(now.Sub(due).Minutes()))
}

const ckRunCols = `r.id, r.checklist_id, r.name, r.icon, to_char(r.day, 'YYYY-MM-DD'), r.seq, c.split, r.user_id, r.starts_at,
	r.due_at, r.closes_at, r.status, r.done_at, r.assignees,
	(SELECT count(*) FROM checklist_marks m WHERE m.run_id = r.id AND m.status IN ('done', 'skipped')),
	(SELECT count(*) FROM checklist_marks m WHERE m.run_id = r.id),
	(SELECT COALESCE(max(m.late_min), 0) FROM checklist_marks m WHERE m.run_id = r.id),
	ARRAY(SELECT DISTINCT m.done_by FROM checklist_marks m WHERE m.run_id = r.id AND m.done_by IS NOT NULL),
	(SELECT count(*) FROM checklist_photos p JOIN checklist_marks m ON m.id = p.mark_id WHERE m.run_id = r.id),
	(SELECT min(m.at_time) FROM checklist_marks m WHERE m.run_id = r.id AND m.status IN ('todo', 'redo') AND m.at_time IS NOT NULL),
	r.skip_kind, r.skip_reason,
	(SELECT count(*) FROM checklist_marks m WHERE m.run_id = r.id AND m.abnormal),
	(SELECT count(*) FROM checklist_marks m WHERE m.run_id = r.id AND m.abnormal AND m.review = '')`

func scanRuns(ctx context.Context, q Querier, now time.Time, where string, args ...any) ([]*CkRun, error) {
	rows, err := q.Query(ctx, `SELECT `+ckRunCols+` FROM checklist_runs r JOIN checklists c ON c.id = r.checklist_id
		WHERE `+where+` ORDER BY r.starts_at, r.id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*CkRun, error) {
		r := &CkRun{}
		var maxLate int
		if err := row.Scan(&r.ID, &r.ChecklistID, &r.Name, &r.Icon, &r.Day, &r.Seq, &r.Split, &r.UserID, &r.StartsAt, &r.DueAt,
			&r.ClosesAt, &r.Status, &r.DoneAt, &r.Assignees, &r.Done, &r.Total, &maxLate, &r.Doers, &r.Photos, &r.NextAt,
			&r.SkipKind, &r.SkipReason, &r.Abnormal, &r.Unseen); err != nil {
			return nil, err
		}
		r.State = runState(now, r.Status, r.StartsAt, r.DueAt)
		switch r.State {
		case "late":
			r.LateMin = lateMinutes(now, r.DueAt)
		case "late_done":
			r.LateMin = maxLate
		}
		return r, nil
	})
}

// loadMarks reads the items of some times.
func loadMarks(ctx context.Context, q Querier, now time.Time, viewer int64, runs []*CkRun) error {
	if len(runs) == 0 {
		return nil
	}
	byID := map[int64]*CkRun{}
	ids := []int64{}
	for _, r := range runs {
		if r.ID != 0 {
			byID[r.ID] = r
			ids = append(ids, r.ID)
			r.Marks = []CkMark{}
		}
	}
	return rowsEach(ctx, q, `SELECT m.run_id, m.id, m.item_id, m.name, COALESCE(i.note, ''), m.method, m.min_photos, m.max_photos,
			m.album, m.selfie, m.at_time, m.due_at, m.status, m.done_by, COALESCE(u.display_name, ''), m.done_at, m.late_min,
			m.text, m.distance_m, m.via,
			ARRAY(SELECT p.id FROM checklist_photos p WHERE p.mark_id = m.id AND p.purged_at IS NULL ORDER BY p.id),
			(SELECT count(*) FROM checklist_photos p WHERE p.mark_id = m.id AND p.purged_at IS NOT NULL),
			ARRAY(SELECT f.id FROM checklist_refs f WHERE f.item_id = m.item_id ORDER BY f.sort, f.id),
			m.unit, m.low, m.high, m.fixes, m.retest_min, m.skippable, m.skip_reasons, m.value, m.ok, m.abnormal, m.fix,
			m.retest_of, m.redo_of, m.review, COALESCE(v.display_name, ''), m.review_at, m.review_note, m.flags, m.offline,
			i.manual_id, i.manual_step, COALESCE(i.count_sheet, ''),
			CASE WHEN m.method IN ('count', 'receive', 'template') THEN feature_on(r.branch_id, 'stock') ELSE false END,
			CASE WHEN m.method = 'count' AND COALESCE(i.count_sheet, '') <> '' THEN (SELECT cs.id FROM count_sheets cs
				WHERE cs.branch_id = r.branch_id AND cs.name = i.count_sheet AND NOT cs.archived ORDER BY cs.id LIMIT 1) END,
			m.stock_doc_id, COALESCE(d.kind, ''), COALESCE(d.seq, 0), COALESCE(i.tpl_kind, ''), COALESCE(i.tpl_name, ''),
			CASE WHEN m.method = 'template' THEN (SELECT t.id FROM stock_templates t WHERE `+tplAt("r.branch_id", true)+`
				AND t.kind = i.tpl_kind AND t.name = i.tpl_name AND NOT t.archived ORDER BY t.used_at DESC NULLS LAST, t.id LIMIT 1) END
		FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id LEFT JOIN checklist_items i ON i.id = m.item_id
			LEFT JOIN users u ON u.id = m.done_by LEFT JOIN users v ON v.id = m.review_by LEFT JOIN stock_docs d ON d.id = m.stock_doc_id
		WHERE m.run_id = ANY($1) ORDER BY m.run_id, m.sort, m.id`, []any{ids}, func(row pgx.Rows) error {
		var runID int64
		var m CkMark
		var st CkStock
		var docKind string
		var docSeq int
		if err := row.Scan(&runID, &m.ID, &m.ItemID, &m.Name, &m.Note, &m.Method, &m.MinPhotos, &m.MaxPhotos, &m.Album, &m.Selfie,
			&m.AtTime, &m.DueAt, &m.Status, &m.DoneBy, &m.DoneByName, &m.DoneAt, &m.LateMin, &m.Text, &m.Distance, &m.Via,
			&m.Photos, &m.Purged, &m.Refs, &m.Unit, &m.Low, &m.High, &m.Fixes, &m.RetestMin, &m.Skippable, &m.SkipReasons,
			&m.Value, &m.OK, &m.Abnormal, &m.Fix, &m.RetestOf, &m.RedoOf, &m.Review, &m.ReviewBy, &m.ReviewAt, &m.ReviewNote,
			&m.Flags, &m.Offline, &m.manualID, &m.manualStep, &st.Sheet, &st.On, &st.SheetID, &st.DocID, &docKind, &docSeq,
			&st.TplKind, &st.TplName, &st.TplID); err != nil {
			return err
		}
		if ckStockMethod(m.Method) {
			if st.DocID != nil {
				st.DocNo = docNo(docKind, docSeq)
			}
			m.Stock = &st
		}
		r := byID[runID]
		m.State = markState(now, &m, r.StartsAt)
		m.CanUndo = (m.Status == "done" || m.Status == "skipped") && m.DoneBy != nil && *m.DoneBy == viewer && m.DoneAt != nil &&
			now.Sub(*m.DoneAt) < ckUndoWindow && r.Status != "missed" && r.Status != "skipped" && now.Before(r.ClosesAt) && m.Review == ""
		r.Marks = append(r.Marks, m)
		return nil
	})
}

// ---- texts in the reader's language (§13) ----

// ckTranslate puts the names and notes of the checklists and their items in
// lang, where the store has them translated.
func (a *App) ckTranslate(ctx context.Context, lang string, runs []*CkRun) error {
	if !IsLang(lang) || len(runs) == 0 {
		return nil
	}
	var lists, items []int64
	for _, r := range runs {
		lists = append(lists, r.ChecklistID)
		for _, m := range r.Marks {
			if m.ItemID != nil {
				items = append(items, *m.ItemID)
			}
		}
	}
	type key struct {
		entity string
		id     int64
		field  string
	}
	tr := map[key]string{}
	err := rowsEach(ctx, a.DB, `SELECT t.entity, t.entity_id, t.field, t.text FROM content_translations t
			JOIN checklists c ON c.id = t.entity_id AND t.entity = 'checklist' JOIN branches b ON b.id = c.branch_id
			WHERE t.entity_id = ANY($1) AND t.field = 'name' AND t.lang = $3 AND b.menu_lang <> $3 AND `+transShownSQL("t", "c.name", "b.menu_lang")+`
		UNION ALL SELECT t.entity, t.entity_id, t.field, t.text FROM content_translations t
			JOIN checklist_items i ON i.id = t.entity_id AND t.entity = 'checklist_item' JOIN checklists c ON c.id = i.checklist_id
			JOIN branches b ON b.id = c.branch_id
			WHERE t.entity_id = ANY($2) AND t.lang = $3 AND b.menu_lang <> $3
				AND `+transShownSQL("t", `CASE t.field WHEN 'name' THEN i.name WHEN 'note' THEN i.note
					WHEN 'fixes' THEN array_to_string(i.fixes, E'\n') ELSE array_to_string(i.skip_reasons, E'\n') END`, "b.menu_lang"),
		[]any{lists, items, lang}, func(r pgx.Rows) error {
			var k key
			var text string
			if err := r.Scan(&k.entity, &k.id, &k.field, &text); err != nil {
				return err
			}
			tr[k] = text
			return nil
		})
	if err != nil {
		return err
	}
	// a time keeps the name it had when it was made; only that name is translated
	var cur map[int64]string
	if len(tr) > 0 {
		cur = map[int64]string{}
		if err := rowsEach(ctx, a.DB, `SELECT id, name FROM checklists WHERE id = ANY($1)`, []any{lists}, func(r pgx.Rows) error {
			var id int64
			var n string
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			cur[id] = n
			return nil
		}); err != nil {
			return err
		}
	}
	for _, r := range runs {
		if t, ok := tr[key{"checklist", r.ChecklistID, "name"}]; ok && cur[r.ChecklistID] == r.Name {
			r.Name = t
		}
		for i := range r.Marks {
			m := &r.Marks[i]
			if m.ItemID == nil {
				continue
			}
			if t, ok := tr[key{"checklist_item", *m.ItemID, "name"}]; ok {
				m.Name = t
			}
			if t, ok := tr[key{"checklist_item", *m.ItemID, "note"}]; ok && m.Note != "" {
				m.Note = t
			}
			// the choices are shown translated, and sent back by their place
			if t, ok := tr[key{"checklist_item", *m.ItemID, "fixes"}]; ok {
				if l := strings.Split(t, "\n"); len(l) == len(m.Fixes) {
					m.Fixes = l
				}
			}
			if t, ok := tr[key{"checklist_item", *m.ItemID, "skips"}]; ok {
				if l := strings.Split(t, "\n"); len(l) == len(m.SkipReasons) {
					m.SkipReasons = l
				}
			}
		}
	}
	return nil
}

// ---- the workbench (§7.1) ----

// WorkChecklistDay is a person's checklists of today in a store.
type WorkChecklistDay struct {
	Now      time.Time `json:"now"`
	Day      string    `json:"day"`
	Timezone string    `json:"timezone"`
	Store    string    `json:"store"`
	Runs     []*CkRun  `json:"runs"`
	// Left: items to do now (started, not done); Late: of them, past due
	Left int `json:"left"`
	Late int `json:"late"`
	// NextDue: the first due time of what is left
	NextDue *time.Time `json:"next_due"`
	// Any: some checklist of the store is sent to the person (the
	// workbench shows its tab even with nothing today)
	Any bool `json:"any"`
}

// myChecklists are the checklists of the store sent to the person now.
func myChecklists(ctx context.Context, q Querier, u *User, branchID int64) ([]*Checklist, error) {
	lists, err := loadChecklists(ctx, q, `EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.checklist_id = c.id AND cb.branch_id=$1)`, branchID)
	if err != nil {
		return nil, err
	}
	people, err := ckPeople(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	var me *ckPerson
	for i := range people {
		if people[i].ID == u.ID {
			me = &people[i]
		}
	}
	out := []*Checklist{}
	if me == nil {
		return out, nil
	}
	for _, c := range lists {
		for _, t := range c.Targets {
			if t.matches(*me) {
				out = append(out, c)
				break
			}
		}
	}
	return out, nil
}

// WorkChecklists is the workbench's "清单" tab.
func (a *App) WorkChecklists(ctx context.Context, u *User, branchID int64, lang string, now time.Time) (*WorkChecklistDay, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	mine, err := myChecklists(ctx, a.DB, u, branchID)
	if err != nil {
		return nil, err
	}
	today := b.today(now)
	out := &WorkChecklistDay{Now: now, Day: today.Format("2006-01-02"), Timezone: b.loc.String(), Store: b.name, Runs: []*CkRun{}, Any: len(mine) > 0}
	var shared, each []int64
	for _, c := range mine {
		if c.Split == "each" {
			each = append(each, c.ID)
		} else {
			shared = append(shared, c.ID)
		}
	}
	// today's, and yesterday's still open; the shared ones sent to the
	// person, their own, and any they did
	// and tomorrow's that start tonight (B18-4)
	tomorrow := today.AddDate(0, 0, 1)
	runs, err := scanRuns(ctx, a.DB, now, `r.branch_id=$1 AND (r.day = $2::date OR (r.day = $2::date - 1 AND r.closes_at > $3)
			OR (r.day = $2::date + 1 AND r.starts_at < $6))
		AND ((r.user_id IS NULL AND r.checklist_id = ANY($4)) OR r.user_id=$5
			OR EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.done_by=$5))`,
		branchID, out.Day, now, shared, u.ID, tomorrow)
	if err != nil {
		return nil, err
	}
	// "each" times not made yet: the person's, later today (none on a day
	// the store is shut)
	off, err := daysOff(ctx, a.DB, branchID, []string{out.Day, tomorrow.Format("2006-01-02")})
	if err != nil {
		return nil, err
	}
	if b.preparing {
		each = nil // a store not open yet makes no times
	}
	// nor in the person's approved leave (docs/STAFF_REQUEST_DESIGN.md §6.5)
	leaves, err := approvedLeaves(ctx, a.DB, branchID, today, today.AddDate(0, 0, 2), []int64{u.ID})
	if err != nil {
		return nil, err
	}
	onLeave := func(t time.Time) bool {
		for _, l := range leaves {
			if !t.Before(l.starts) && t.Before(l.ends) {
				return true
			}
		}
		return false
	}
	// a slot is made when the person has their own time of that day that
	// starts then: not someone else's they helped with, nor yesterday's
	// (B18-6)
	type madeKey struct {
		checklist int64
		day       string
		starts    int64
	}
	madeEach := map[madeKey]bool{}
	mineEach := map[ckDayKey][]ckHaveRun{}
	for _, r := range runs {
		if r.UserID != nil && *r.UserID == u.ID {
			madeEach[madeKey{r.ChecklistID, r.Day, r.StartsAt.Unix()}] = true
			k := ckDayKey{r.ChecklistID, r.Day, 0}
			mineEach[k] = append(mineEach[k], ckHaveRun{r.Seq, ckRunRow{id: r.ID, starts: r.StartsAt, status: r.Status}})
		}
	}
	for _, c := range mine {
		// a checklist switched off makes no more times: its time begun is
		// still listed, to finish (B18-5)
		if c.Split != "each" || each == nil || c.Status != "on" {
			continue
		}
		// none for the days before it was written, as the planner does
		born := ""
		var at time.Time
		if err := a.DB.QueryRow(ctx, `SELECT created_at FROM checklists WHERE id=$1 AND created_at <= $2`, c.ID, now).Scan(&at); err == nil {
			born = b.today(at).Format("2006-01-02")
		} else if !isNoRows(err) {
			return nil, err
		}
		for _, day := range []time.Time{today, tomorrow} {
			d := day.Format("2006-01-02")
			if _, shut := off[d]; shut || d < born {
				continue
			}
			for _, sl := range ckNumber(ckDaySlots(c.rule(), day, today, b.ckStore), mineEach[ckDayKey{c.ID, d, 0}], now) {
				if madeEach[madeKey{c.ID, d, sl.Start.Unix()}] || !sl.Close.After(now) || onLeave(sl.Start) {
					continue
				}
				uid := u.ID
				runs = append(runs, &CkRun{ChecklistID: c.ID, Name: c.Name, Icon: c.Icon, Day: d, Seq: sl.Seq, Split: "each",
					UserID: &uid, StartsAt: sl.Start, DueAt: sl.Due, ClosesAt: sl.Close, Status: "open",
					State: runState(now, "open", sl.Start, sl.Due), Total: len(c.Items), Assignees: []int64{u.ID}, Doers: []int64{}})
			}
		}
	}
	slices.SortStableFunc(runs, func(x, y *CkRun) int { return x.StartsAt.Compare(y.StartsAt) })
	if err := loadMarks(ctx, a.DB, now, u.ID, runs); err != nil {
		return nil, err
	}
	hideFlags(u, branchID, runs)
	if err := a.ckTranslate(ctx, lang, runs); err != nil {
		return nil, err
	}
	if err := a.ckHow(ctx, u, lang, runs); err != nil {
		return nil, err
	}
	for _, r := range runs {
		if r.ID == 0 || r.Status != "open" || now.Before(r.StartsAt) {
			continue
		}
		for _, m := range r.Marks {
			if m.Status != "todo" && m.Status != "redo" {
				continue
			}
			out.Left++
			if !now.Before(m.DueAt) {
				out.Late++
			}
			if out.NextDue == nil || m.DueAt.Before(*out.NextDue) {
				d := m.DueAt
				out.NextDue = &d
			}
		}
	}
	out.Runs = runs
	return out, nil
}

// mayDoRun says whether the person may do (and see) a time: it is theirs,
// or a shared one sent to them, or they manage the store's checklists.
func mayDoRun(ctx context.Context, q Querier, u *User, branchID int64, checklistID int64, user *int64) (bool, error) {
	if u.RoleIn(branchID) == "" {
		return false, nil
	}
	if mayManageChecklists(u, branchID) {
		return true, nil
	}
	if user != nil {
		return *user == u.ID, nil
	}
	mine, err := myChecklists(ctx, q, u, branchID)
	if err != nil {
		return false, err
	}
	for _, c := range mine {
		if c.ID == checklistID {
			return true, nil
		}
	}
	return false, nil
}

// WorkChecklistRun is one time with its items, for the person.
func (a *App) WorkChecklistRun(ctx context.Context, u *User, runID int64, lang string, now time.Time) (*CkRun, error) {
	var branchID, checklistID int64
	var user *int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id, checklist_id, user_id FROM checklist_runs WHERE id=$1`, runID).Scan(&branchID, &checklistID, &user)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ok, err := mayDoRun(ctx, a.DB, u, branchID, checklistID, user)
	if err != nil {
		return nil, err
	}
	if !ok {
		var did bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_marks WHERE run_id=$1 AND done_by=$2)`, runID, u.ID).Scan(&did); err != nil {
			return nil, err
		}
		if !did {
			return nil, ErrNotFound
		}
	}
	runs, err := scanRuns(ctx, a.DB, now, `r.id=$1`, runID)
	if err != nil {
		return nil, err
	}
	if err := loadMarks(ctx, a.DB, now, u.ID, runs); err != nil {
		return nil, err
	}
	hideFlags(u, branchID, runs)
	if err := a.ckTranslate(ctx, lang, runs); err != nil {
		return nil, err
	}
	if err := a.ckHow(ctx, u, lang, runs); err != nil {
		return nil, err
	}
	return runs[0], nil
}

// ---- doing an item (§7.2, §7.3, §7.4) ----

// CkMarkInput is what the person sends when an item is done.
type CkMarkInput struct {
	Text string  `json:"text"`
	Pos  *LatLng `json:"pos"`
	// Via: work (the workbench) or desk (the back office's drawer)
	Via string `json:"via"`
	// Value: a number item's number; OK: an ok / abnormal item's answer
	Value *float64 `json:"value"`
	OK    *bool    `json:"ok"`
	// Fix: what was done about an abnormal one, by its place among the
	// item's choices (or written in Text)
	Fix *int `json:"fix"`
	// Offline: done on a phone without signal at At (the phone's clock),
	// sent when the signal came back (§7.7)
	Offline bool       `json:"offline"`
	At      *time.Time `json:"at"`
	// None: a template item done with nothing to write today (今天没有,
	// docs/INVENTORY_FORM_DESIGN.md §13.6)
	None bool `json:"none"`
	// scanned: the code where it is done was scanned (ScanChecklist)
	scanned bool
}

type ckMarkRow struct {
	runID, branchID, checklistID int64
	user                         *int64
	status, method               string
	runStatus                    string
	starts, closes, due          time.Time
	minPhotos, maxPhotos         int
	doneBy                       *int64
	doneAt                       *time.Time
	// what a number, an answer and a retest need
	itemID              *int64
	sort                int
	name, unit          string
	low, high           *float64
	fixes, skipReasons  []string
	retestMin, grace    int
	tellBoss, skippable bool
	album, selfie       bool
	retestOf, redoOf    *int64
	review              string
	planned             time.Time // the time's own closing, before any follow-up
	runName             string
	runDue              time.Time
	tz                  string
}

func lockMark(ctx context.Context, tx pgx.Tx, markID int64) (*ckMarkRow, error) {
	m := &ckMarkRow{}
	err := tx.QueryRow(ctx, `SELECT r.id, r.branch_id, r.checklist_id, r.user_id, m.status, m.method, r.status, r.starts_at,
			r.closes_at, m.due_at, m.min_photos, m.max_photos, m.done_by, m.done_at, m.item_id, m.sort, m.name, m.unit, m.low, m.high,
			m.fixes, m.skip_reasons, m.retest_min, c.grace_min, m.tell_boss, m.skippable, m.album, m.selfie, m.retest_of, m.redo_of,
			m.review, r.name, r.due_at, b.timezone, COALESCE(r.closes_planned, r.closes_at)
		FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id JOIN checklists c ON c.id = r.checklist_id
		JOIN branches b ON b.id = r.branch_id WHERE m.id=$1 FOR UPDATE OF m, r`, markID).
		Scan(&m.runID, &m.branchID, &m.checklistID, &m.user, &m.status, &m.method, &m.runStatus, &m.starts, &m.closes, &m.due,
			&m.minPhotos, &m.maxPhotos, &m.doneBy, &m.doneAt, &m.itemID, &m.sort, &m.name, &m.unit, &m.low, &m.high, &m.fixes,
			&m.skipReasons, &m.retestMin, &m.grace, &m.tellBoss, &m.skippable, &m.album, &m.selfie, &m.retestOf, &m.redoOf,
			&m.review, &m.runName, &m.runDue, &m.tz, &m.planned)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// open says whether the item can be done at that time (Q9, Q10). One done
// offline before the time closed is taken even when the closing came first
// and marked it missed: it is sent once the phone has signal (§7.7).
func (m *ckMarkRow) open(at time.Time, offline bool) error {
	if m.runStatus == "skipped" || m.status == "skipped" {
		return errCkClosed
	}
	if at.Before(m.starts) {
		return errCkNotYet
	}
	if !at.Before(m.closes) || (!offline && (m.runStatus == "missed" || m.status == "missed")) {
		return errCkClosed
	}
	return nil
}

// outOfRange says whether a number is outside the item's normal range.
func (m *ckMarkRow) outOfRange(v float64) bool {
	return (m.low != nil && v < *m.low) || (m.high != nil && v > *m.high)
}

var errCkNeedFix = Err(http.StatusUnprocessableEntity, "NEED_FIX", "say what was done about it: pick one or write a line")

// DoChecklistMark marks an item done. A number out of its range, or an
// "abnormal" answer, needs what was done about it; it is retested when the
// item says so, and the manager hears of it at once (§7.4).
func (a *App) DoChecklistMark(ctx context.Context, u *User, markID int64, in CkMarkInput, now time.Time) (int64, error) {
	if in.Pos != nil && !validLatLng(*in.Pos) {
		in.Pos = nil
	}
	in.Text = strings.TrimSpace(in.Text)
	if utf8.RuneCountInString(in.Text) > ckTextMax {
		return 0, ErrValidation("at most 300 characters")
	}
	if in.Via != "desk" {
		in.Via = "work"
	}
	// sent later from a phone without signal: done when the phone says,
	// if that is not too long ago (§7.7)
	when := now
	if in.Offline {
		if in.At == nil || in.Via != "work" || in.At.After(now.Add(ckClockSkew)) || now.Sub(*in.At) > ckOfflineMax {
			return 0, errCkOffline
		}
		if in.At.Before(now) {
			when = *in.At
		}
	}
	var runID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockMark(ctx, tx, markID)
		if err != nil {
			return err
		}
		runID = m.runID
		ok, err := mayDoRun(ctx, tx, u, m.branchID, m.checklistID, m.user)
		if err != nil {
			return err
		}
		if !ok {
			return errCkNotYou
		}
		if m.status == "done" {
			return nil // done twice (a second tap, a retry): the first stands
		}
		if err := m.open(when, in.Offline); err != nil {
			if in.Offline && errors.Is(err, errCkNotYet) {
				return errCkOffline // the phone's clock is off
			}
			return err
		}
		var photos int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM checklist_photos WHERE mark_id=$1 AND purged_at IS NULL`, markID).Scan(&photos); err != nil {
			return err
		}
		var value *float64
		var answer *bool
		var stockDoc *int64
		abnormal := false
		switch m.method {
		case "text":
			if in.Text == "" {
				return ErrValidation("write a line")
			}
		case "photo":
			if photos < m.minPhotos {
				return ErrD(http.StatusUnprocessableEntity, "NEED_PHOTOS", "take the photos first", map[string]any{"need": m.minPhotos, "have": photos})
			}
		case "number":
			if in.Value == nil || math.IsNaN(*in.Value) || math.IsInf(*in.Value, 0) || math.Abs(*in.Value) > 1e9 {
				return ErrValidation("write the number")
			}
			value, abnormal = in.Value, m.outOfRange(*in.Value)
		case "okfail":
			if in.OK == nil {
				return ErrValidation("normal or abnormal?")
			}
			answer, abnormal = in.OK, !*in.OK
		case "tick":
		case "scan":
			if !in.scanned {
				return ErrValidation("scan the code where it is done")
			}
		case "count", "receive", "template":
			// done by the count handed in, the goods taken in or a document
			// made from the template since the time started; a store without
			// inventory ticks it; 今天没有 a template's with none
			on, docID, no, err := ckStockDoc(ctx, tx, m)
			if errors.Is(err, errCkStockFirst) && m.method == "template" && in.None {
				on, err = false, nil
				in.Text = ""
			}
			if err != nil {
				return err
			}
			if on {
				stockDoc, in.Text = &docID, no
			}
		default:
			return ErrValidation("this item cannot be done here yet")
		}
		fix := ""
		if abnormal {
			if in.Fix != nil {
				if *in.Fix < 0 || *in.Fix >= len(m.fixes) {
					return ErrValidation("pick one of the choices")
				}
				fix = m.fixes[*in.Fix]
			}
			// what was done: a choice or a line; an "abnormal" answer may show it in a photo
			if fix == "" && in.Text == "" && !(m.method == "okfail" && photos > 0) {
				return errCkNeedFix
			}
		}
		var dist *int
		if in.Via == "work" {
			if dist, err = distanceToStore(ctx, tx, m.branchID, in.Pos); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status='done', done_by=$2, done_at=$3, late_min=$4, text=$5,
			distance_m=$6, via=$7, value=$8, ok=$9, abnormal=$10, fix=$11, offline=$12 WHERE id=$1`, markID, u.ID, when,
			lateMinutes(when, m.due), in.Text, dist, in.Via, value, answer, abnormal, fix, in.Offline); err != nil {
			return err
		}
		if stockDoc != nil {
			if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET stock_doc_id=$2 WHERE id=$1`, markID, *stockDoc); err != nil {
				return err
			}
		}
		if err := flagMark(ctx, tx, m, markID, u.ID, in, dist, value, when); err != nil {
			return err
		}
		var retestAt *time.Time
		if abnormal && m.retestMin > 0 && m.retestOf == nil {
			at := now.Add(time.Duration(m.retestMin) * time.Minute)
			if err := addFollowUp(ctx, tx, m, markID, "retest", at, at.Add(time.Duration(m.grace)*time.Minute)); err != nil {
				return err
			}
			retestAt = &at
		}
		if err := settleRun(ctx, tx, m.runID); err != nil {
			return err
		}
		if abnormal && m.tellBoss {
			if err := a.tellAbnormal(ctx, tx, u, m, markID, value, fix, in.Text, retestAt, now); err != nil {
				return err
			}
		}
		// doing a checklist on one's own phone is working (STAFF_REPORT_DESIGN §3.3)
		if in.Via == "work" {
			if err := autoClockOn(ctx, tx, u.ID, m.branchID); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{BranchID: m.branchID})
	})
	return runID, err
}

// addFollowUp adds to the time an item that follows one: a retest of a
// number out of range, or doing it again after the manager sent it back. It
// is the same item, due at its own time; the time stays open for it.
func addFollowUp(ctx context.Context, tx pgx.Tx, m *ckMarkRow, of int64, kind string, at, due time.Time) error {
	var retestOf, redoOf any
	status := "todo"
	if kind == "retest" {
		retestOf = of
	} else {
		redoOf, status = of, "redo"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO checklist_marks (run_id, item_id, sort, name, method, min_photos, max_photos, album, selfie,
			at_time, due_at, status, unit, low, high, fixes, retest_min, tell_boss, skippable, skip_reasons, retest_of, redo_of)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,0,$17,false,'{}',$18,$19)`, m.runID, m.itemID, m.sort, m.name,
		m.method, m.minPhotos, m.maxPhotos, m.album, m.selfie, at, due, status, m.unit, m.low, m.high, m.fixes, m.tellBoss,
		retestOf, redoOf); err != nil {
		return err
	}
	// it can be done late as long as the checklist lets an item be: the
	// time's own slack, not one a follow-up before stretched
	slack := max(m.planned.Sub(m.runDue), 0)
	_, err := tx.Exec(ctx, `UPDATE checklist_runs SET closes_at = GREATEST(closes_at, $2::timestamptz),
		status = CASE WHEN status IN ('done', 'late', 'missed') THEN 'open' ELSE status END, done_at = NULL WHERE id=$1`, m.runID, due.Add(slack))
	return err
}

var errCkUndo = Err(http.StatusConflict, "TOO_LATE_TO_UNDO", "it can only be taken back within two minutes")

// UndoChecklistMark takes back an item done (or skipped) by mistake (§7.2):
// by whoever did it, within two minutes, while the time is open and no
// manager has looked at it. Its retest not yet done goes with it. The minutes
// to do it again are given once, for what was done in time: done and taken
// back again and again, a time never closed (review d70f746 B09…B23-12).
func (a *App) UndoChecklistMark(ctx context.Context, u *User, markID int64, now time.Time) (int64, error) {
	var runID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockMark(ctx, tx, markID)
		if err != nil {
			return err
		}
		runID = m.runID
		if (m.status != "done" && m.status != "skipped") || m.doneBy == nil || *m.doneBy != u.ID || m.runStatus == "skipped" {
			return ErrNotFound
		}
		if m.doneAt == nil || now.Sub(*m.doneAt) >= ckUndoWindow || !now.Before(m.closes) || m.review != "" {
			return errCkUndo
		}
		var retestDone bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_marks WHERE retest_of=$1 AND status <> 'todo')`, markID).
			Scan(&retestDone); err != nil {
			return err
		}
		if retestDone {
			return errCkUndo
		}
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_marks WHERE retest_of=$1`, markID); err != nil {
			return err
		}
		// the closing the retest put off comes back: the time's own, or
		// what the follow-ups still there need (B18-11). Never before the
		// item can be done again: taken back just past the time's own
		// closing it would be swept as missed within the minute (review
		// 21f1e0c B17a…B22a-5)
		var own time.Time
		if err := tx.QueryRow(ctx, `SELECT GREATEST(COALESCE(r.closes_planned, r.closes_at), r.due_at,
				(SELECT max(f.due_at) FROM checklist_marks f WHERE f.run_id = r.id AND (f.retest_of IS NOT NULL OR f.redo_of IS NOT NULL))
				+ (COALESCE(r.closes_planned, r.closes_at) - r.due_at)) FROM checklist_runs r WHERE r.id=$1`, m.runID).Scan(&own); err != nil {
			return err
		}
		closes := now.Add(ckUndoRedo)
		if !m.doneAt.Before(own) {
			// done in the minutes a taking back gave: no more of them
			if closes = own.Add(ckUndoWindow + ckUndoRedo); m.closes.Before(closes) {
				closes = m.closes
			}
			if !now.Before(closes) {
				return errCkUndo
			}
		}
		if closes.Before(own) {
			closes = own
		}
		if _, err := tx.Exec(ctx, `UPDATE checklist_runs SET closes_at=$2 WHERE id=$1`, m.runID, closes); err != nil {
			return err
		}
		status := "todo"
		if m.redoOf != nil {
			status = "redo"
		}
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status=$2, done_by=NULL, done_at=NULL, late_min=0, text='',
			distance_m=NULL, via='', value=NULL, ok=NULL, abnormal=false, fix='', flags='{}', offline=false, stock_doc_id=NULL
			WHERE id=$1`, markID, status); err != nil {
			return err
		}
		if err := settleRun(ctx, tx, m.runID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: m.branchID})
	})
	return runID, err
}

// AddChecklistPhoto keeps a photo of an item not yet done (§7.3). takenAt is
// the phone's clock when it was taken.
func (a *App) AddChecklistPhoto(ctx context.Context, u *User, markID int64, up Upload, takenAt *time.Time, album bool, now time.Time) (int64, error) {
	return a.AddChecklistPhotoMeta(ctx, u, markID, up, CkPhotoMeta{TakenAt: takenAt, Album: album}, now)
}

// CkPhotoMeta is what the phone says about a photo: when it was taken (the
// phone's clock when the button was pressed), whether it came from the
// album, when the picture itself was shot (the file's time), and its
// perceptual hash (§10).
type CkPhotoMeta struct {
	TakenAt *time.Time
	ShotAt  *time.Time
	Album   bool
	PHash   *int64
}

// AddChecklistPhotoMeta keeps a photo with what the phone says about it.
func (a *App) AddChecklistPhotoMeta(ctx context.Context, u *User, markID int64, up Upload, meta CkPhotoMeta, now time.Time) (int64, error) {
	takenAt, album := meta.TakenAt, meta.Album
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	var m ckMarkRow
	var albumOK bool
	err := a.DB.QueryRow(ctx, `SELECT r.id, r.branch_id, r.checklist_id, r.user_id, m.status, m.method, r.status, r.starts_at,
			r.closes_at, m.due_at, m.min_photos, m.max_photos, m.album
		FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id WHERE m.id=$1`, markID).
		Scan(&m.runID, &m.branchID, &m.checklistID, &m.user, &m.status, &m.method, &m.runStatus, &m.starts, &m.closes, &m.due,
			&m.minPhotos, &m.maxPhotos, &albumOK)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	branchID := m.branchID
	ok, err := mayDoRun(ctx, a.DB, u, m.branchID, m.checklistID, m.user)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errCkNotYou
	}
	err = m.open(now, false)
	if errors.Is(err, errCkClosed) && takenAt != nil && takenAt.Before(now) && now.Sub(*takenAt) <= ckOfflineMax {
		err = m.open(*takenAt, true) // taken before the time closed, sent once the phone had signal (§7.7)
	}
	if err != nil {
		return 0, err
	}
	// a photo item; an ok / abnormal one may show what is wrong
	if m.method != "photo" && m.method != "okfail" {
		return 0, ErrValidation("this item takes no photo")
	}
	if m.status == "done" {
		return 0, ErrInvalidState("this item is done")
	}
	if album && !albumOK {
		return 0, ErrValidation("this item takes photos taken now, not from the album")
	}
	// enough photos already: refused before the file is stored. Two phones
	// at once may still both get here; the file of the one refused below is
	// used by nothing, and the clean-up of the object store takes it away
	// (CleanUploads, a week on) (B18-15)
	var have int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM checklist_photos WHERE mark_id=$1 AND purged_at IS NULL`, markID).Scan(&have); err != nil {
		return 0, err
	}
	if have >= m.maxPhotos {
		return 0, errCkTooManyPhotos(m.maxPhotos)
	}
	f, err := a.placePhoto(ctx, "checklist_photo", branchID, up)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		lm, err := lockMark(ctx, tx, markID)
		if err != nil {
			return err
		}
		if lm.status == "done" {
			return ErrInvalidState("this item is done")
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM checklist_photos WHERE mark_id=$1 AND purged_at IS NULL`, markID).Scan(&n); err != nil {
			return err
		}
		if n >= lm.maxPhotos {
			return errCkTooManyPhotos(lm.maxPhotos)
		}
		if takenAt != nil && (takenAt.After(now.Add(5*time.Minute)) || takenAt.Before(now.Add(-24*time.Hour))) {
			takenAt = nil // a phone's clock far off says nothing
		}
		flags, err := photoFlags(ctx, tx, lm, markID, meta, albumOK, now)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO checklist_photos (mark_id, branch_id, user_id, image, object, taken_at, album, shot_at, phash, flags, small, small_object)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`, markID, branchID, u.ID, f.Data, f.Object, takenAt, album,
			meta.ShotAt, meta.PHash, flags, f.Small, f.SmallObject).Scan(&id)
	})
	return id, err
}

func errCkTooManyPhotos(max int) error {
	return Err(http.StatusConflict, "TOO_MANY_PHOTOS", fmt.Sprintf("this item takes at most %d photos", max))
}

// DeleteChecklistPhoto drops a photo of an item not yet done, by the person
// who took it (its file, used by nothing then, goes with the clean-up of
// the object store).
func (a *App) DeleteChecklistPhoto(ctx context.Context, u *User, photoID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM checklist_photos p USING checklist_marks m
			WHERE p.id=$1 AND m.id = p.mark_id AND p.user_id=$2 AND m.status <> 'done'`, photoID, u.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ckSelfie: a photo of the person themself, which their colleagues may not
// see, is not kept by a browser the next one signs in on.
const ckSelfie = `(SELECT m.selfie FROM checklist_marks m WHERE m.id = p.mark_id)`

var errCkNoPhoto = Err(http.StatusNotFound, "NOT_FOUND", "the photo is not there (it may have been kept its time and deleted)")

// WorkChecklistPhoto answers a photo to someone who may do its time; a
// photo of the person themself only to who took it (§15).
func (a *App) WorkChecklistPhoto(ctx context.Context, u *User, photoID int64, small bool) (File, error) {
	var branchID, checklistID int64
	var user, by *int64
	var selfie bool
	err := a.DB.QueryRow(ctx, `SELECT r.branch_id, r.checklist_id, r.user_id, p.user_id, m.selfie FROM checklist_photos p
		JOIN checklist_marks m ON m.id = p.mark_id JOIN checklist_runs r ON r.id = m.run_id WHERE p.id=$1 AND p.purged_at IS NULL`, photoID).
		Scan(&branchID, &checklistID, &user, &by, &selfie)
	if isNoRows(err) {
		return File{}, errCkNoPhoto
	}
	if err != nil {
		return File{}, err
	}
	mine := by != nil && *by == u.ID
	if !mine {
		if selfie && !mayManageChecklists(u, branchID) && !u.Can(branchID, PermChecklistView) {
			return File{}, errCkNoPhoto
		}
		ok, err := mayDoRun(ctx, a.DB, u, branchID, checklistID, user)
		if err != nil {
			return File{}, err
		}
		if !ok && !u.Can(branchID, PermChecklistView) {
			return File{}, errCkNoPhoto
		}
	}
	return a.photoBy(ctx, errCkNoPhoto, small, ckSelfie, `SELECT %s FROM checklist_photos p WHERE p.id=$1 AND p.purged_at IS NULL`, photoID)
}

// StoreChecklistPhoto answers a photo to the store's back office (the route
// checked "see the checklists"; the platform does not get here).
func (a *App) StoreChecklistPhoto(ctx context.Context, branchID, photoID int64, small bool) (File, error) {
	return a.photoBy(ctx, errCkNoPhoto, small, ckSelfie, `SELECT %s FROM checklist_photos p WHERE p.id=$1 AND p.branch_id=$2 AND p.purged_at IS NULL`,
		photoID, branchID)
}

// ---- reference photos ----

// AddChecklistRef keeps a reference photo, not yet on an item: saving the
// checklist puts it on one.
func (a *App) AddChecklistRef(ctx context.Context, u *User, branchID int64, up Upload) (int64, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	f, err := a.placePhoto(ctx, "checklist_ref", branchID, up)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.DB.QueryRow(ctx, `INSERT INTO checklist_refs (branch_id, image, object, created_by, small, small_object) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		branchID, f.Data, f.Object, u.ID, f.Small, f.SmallObject).Scan(&id)
	return id, err
}

// ChecklistRefFile answers a reference photo to anyone who works in a store
// its checklist is for, or who uploaded it.
func (a *App) ChecklistRefFile(ctx context.Context, u *User, refID int64, small bool) (File, error) {
	var branches []int64
	var by *int64
	err := a.DB.QueryRow(ctx, `SELECT f.created_by, ARRAY(SELECT cb.branch_id FROM checklist_items i
			JOIN checklist_branches cb ON cb.checklist_id = i.checklist_id WHERE i.id = f.item_id)
		FROM checklist_refs f WHERE f.id=$1`, refID).Scan(&by, &branches)
	if isNoRows(err) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	ok := by != nil && *by == u.ID
	for _, b := range branches {
		if u.RoleIn(b) != "" || u.PlatformView() {
			ok = true
		}
	}
	if !ok {
		return File{}, ErrNotFound
	}
	return a.photoBy(ctx, ErrNotFound, small, "", `SELECT %s FROM checklist_refs p WHERE p.id=$1`, refID)
}

// PurgeChecklistPhotos deletes the photos kept longer than their store keeps
// them (§14); the record of the item stays. Nightly, with the clean-up.
func (a *App) PurgeChecklistPhotos(ctx context.Context) (int, error) {
	def := 90
	if a.uploadStore() == nil {
		def = 30
	}
	tag, err := a.DB.Exec(ctx, `UPDATE checklist_photos p SET image=NULL, object=NULL, small=NULL, small_object=NULL, purged_at=now()
		WHERE p.purged_at IS NULL AND p.created_at < now() - make_interval(days =>
			COALESCE((SELECT s.photo_days FROM checklist_settings s WHERE s.branch_id = p.branch_id), $1))`, def)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
