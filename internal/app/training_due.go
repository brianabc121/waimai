package app

// 培训手册第三批：必学和进度 (docs/TRAINING_DESIGN.md §6.3, §6.4, §8.1):
// who has to learn which manual by when, the reminders, and the store's
// table of who learned what.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// a manual on goods is to be learned within a week by those who make
	// them (Q7)
	trainingGoodsDue = 7
	// reminders go out in the store's day only
	trainingRemindFrom, trainingRemindTo = 9, 21
)

// dueMatch is one must rule that names one person.
type dueMatch struct {
	manual, user, branch int64
	tz, target           string
	days                 *int
	date                 *time.Time
	joined               time.Time
}

type dueHave struct {
	since  time.Time
	due    *time.Time
	branch int64
	again  *time.Time // read an important update again by then (§6.8)
}

// syncTrainingDue works out again who has to learn which of the merchant's
// published manuals, and by when (§6.3), and reminds the people it is new
// to. Someone who keeps a rule keeps the day it was first sent; someone the
// rules no longer name drops it (what they read is kept). It runs when the
// rules or a manual change, when the store reads its table, when a person
// opens their list, and every few minutes for the staff who came or went.
func (a *App) syncTrainingDue(ctx context.Context, tx pgx.Tx, merchantID int64) (int, error) {
	// one at a time a merchant: two at once would both send the reminder
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(19311, $1::int)`, merchantID); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `WITH staff AS (
			SELECT r.user_id, r.branch_id, r.role, r.created_at AS joined, b.timezone FROM user_branch_roles r
			JOIN branches b ON b.id = r.branch_id JOIN users u ON u.id = r.user_id
			WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND r.role <> 'owner' AND u.active AND u.deleted_at IS NULL),
		posts AS (
			SELECT user_id, branch_id, CASE WHEN kind = 'station' THEN 'station:' || station_id ELSE kind END AS ref FROM staff_posts
			UNION ALL SELECT user_id, branch_id, 'service' FROM service_staff WHERE user_id IS NOT NULL AND active)
		SELECT m.id, s.user_id, s.branch_id, s.timezone, ru.target, ru.due_days, ru.due_date, s.joined
		FROM training_manuals m
		JOIN training_rules ru ON ru.manual_id = m.id AND ru.must
		JOIN staff s ON (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = s.branch_id))
		WHERE m.merchant_id = $1 AND m.status = 'published' AND m.deleted_at IS NULL
			AND (ru.target = 'all'
				OR (ru.target = 'user' AND ru.ref = s.user_id::text)
				OR (ru.target = 'role' AND ru.ref = s.role)
				OR (ru.target = 'post' AND EXISTS (SELECT 1 FROM posts p WHERE p.user_id = s.user_id AND p.branch_id = s.branch_id AND p.ref = ru.ref))
				OR (ru.target = 'new_hire' AND s.joined >= ru.created_at))
		ORDER BY m.id, s.user_id, s.branch_id`, merchantID)
	if err != nil {
		return 0, err
	}
	matches, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dueMatch, error) {
		var x dueMatch
		return x, r.Scan(&x.manual, &x.user, &x.branch, &x.tz, &x.target, &x.days, &x.date, &x.joined)
	})
	if err != nil {
		return 0, err
	}
	rows, err = tx.Query(ctx, `SELECT a.manual_id, a.user_id, a.since, a.due_on, a.branch_id, a.again_due FROM training_assignments a
		JOIN training_manuals m ON m.id = a.manual_id WHERE m.merchant_id = $1`, merchantID)
	if err != nil {
		return 0, err
	}
	have := map[[2]int64]dueHave{}
	for rows.Next() {
		var k [2]int64
		var h dueHave
		if err := rows.Scan(&k[0], &k[1], &h.since, &h.due, &h.branch, &h.again); err != nil {
			rows.Close()
			return 0, err
		}
		have[k] = h
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	now := time.Now()
	want := map[[2]int64]dueHave{}
	var order [][2]int64
	// the stores each (manual, person) matches in, in order: looked up once
	// rather than the whole list again for every pair (B17b-11)
	stores := map[[2]int64][]int64{}
	for _, x := range matches {
		k := [2]int64{x.manual, x.user}
		if l := stores[k]; len(l) == 0 || l[len(l)-1] != x.branch {
			stores[k] = append(l, x.branch)
		}
	}
	for _, x := range matches {
		k := [2]int64{x.manual, x.user}
		w, seen := want[k]
		if !seen {
			w = dueHave{since: now, branch: x.branch}
			if h, ok := have[k]; ok {
				w.since = h.since
				w.branch = h.branch
			}
			order = append(order, k)
		}
		// the store they were first given it in, while they still work there
		if h, ok := have[k]; ok && h.branch == x.branch {
			w.branch = x.branch
		}
		if d := ruleDue(x, w.since); d != nil && (w.due == nil || d.Before(*w.due)) {
			w.due = d
		}
		want[k] = w
	}
	// an important update read again gets its week, whatever the rule said
	for k, w := range want {
		if h, ok := have[k]; ok && h.again != nil && w.due != nil && w.due.Before(*h.again) {
			w.due = h.again
			want[k] = w
		}
	}
	// the branch kept must be one they still match in
	for k, w := range want {
		if l := stores[k]; !slices.Contains(l, w.branch) {
			w.branch = l[0]
			want[k] = w
		}
	}

	var fresh [][2]int64
	for _, k := range order {
		w := want[k]
		h, ok := have[k]
		switch {
		case !ok:
			tag, err := tx.Exec(ctx, `INSERT INTO training_assignments (manual_id, user_id, branch_id, since, due_on)
				VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, k[0], k[1], w.branch, w.since, w.due)
			if err != nil {
				return 0, err
			}
			if tag.RowsAffected() == 1 {
				fresh = append(fresh, k)
			}
		case h.branch != w.branch || !sameDay(h.due, w.due):
			if _, err := tx.Exec(ctx, `UPDATE training_assignments SET branch_id=$3, due_on=$4 WHERE manual_id=$1 AND user_id=$2`,
				k[0], k[1], w.branch, w.due); err != nil {
				return 0, err
			}
		}
	}
	for k := range have {
		if _, ok := want[k]; !ok {
			if _, err := tx.Exec(ctx, `DELETE FROM training_assignments WHERE manual_id=$1 AND user_id=$2`, k[0], k[1]); err != nil {
				return 0, err
			}
		}
	}
	return len(fresh), a.tellTrainingDue(ctx, tx, fresh)
}

// ruleDue is the last day a rule gives: a date, or days from the day it was
// sent (from joining, for new staff), in the store's time.
func ruleDue(x dueMatch, since time.Time) *time.Time {
	if x.date != nil {
		d := *x.date
		return &d
	}
	if x.days == nil {
		return nil
	}
	from := since
	if x.target == "new_hire" {
		from = x.joined
	}
	loc, err := time.LoadLocation(x.tz)
	if err != nil {
		loc = time.UTC
	}
	l := from.In(loc)
	d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, *x.days)
	return &d
}

func sameDay(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Format(time.DateOnly) == b.Format(time.DateOnly)
}

// tellTrainingDue reminds the people a manual became a must for (those with
// a phone that takes reminders, who have not learned it already).
func (a *App) tellTrainingDue(ctx context.Context, tx pgx.Tx, list [][2]int64) error {
	for _, k := range list {
		var title string
		var due *time.Time
		var tell bool
		err := tx.QueryRow(ctx, `SELECT m.title, a.due_on,
				EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = a.user_id)
				AND NOT EXISTS (SELECT 1 FROM training_progress p WHERE p.user_id = a.user_id AND p.manual_id = a.manual_id AND p.done_at IS NOT NULL)
			FROM training_assignments a JOIN training_manuals m ON m.id = a.manual_id WHERE a.manual_id=$1 AND a.user_id=$2`, k[0], k[1]).
			Scan(&title, &due, &tell)
		if err != nil {
			return err
		}
		if !tell {
			continue
		}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: k[1], Message: trainingPush("sys.push.trn.must", k[0], title, due)}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE training_assignments SET told_at=now() WHERE manual_id=$1 AND user_id=$2`, k[0], k[1]); err != nil {
			return err
		}
	}
	return nil
}

func trainingPush(titleKey string, manual int64, title string, due *time.Time) PushMessage {
	m := PushMessage{TitleKey: titleKey, Body: title, Tag: fmt.Sprintf("trn-%d", manual), URL: "/work?tab=learn"}
	if due != nil {
		m.Body = ""
		m.BodyKey = "sys.push.trn.by"
		m.Args = []string{"title", title, "due", due.Format("01-02")}
	}
	return m
}

// syncTrainingMerchants syncs the merchants of the stores a person works in,
// when they open their list: someone who joined today sees "入职必读" at once.
func (a *App) syncTrainingFor(ctx context.Context, u *User) error {
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT b.merchant_id FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
		WHERE r.user_id = $1 AND r.role <> 'owner' AND b.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM training_manuals m JOIN training_rules ru ON ru.manual_id = m.id AND ru.must
				WHERE m.merchant_id = b.merchant_id AND m.status = 'published' AND m.deleted_at IS NULL)`, u.ID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { _, err := a.syncTrainingDue(ctx, tx, id); return err }); err != nil {
			return err
		}
	}
	return nil
}

// TrainingDueSweep is the worker's turn (§16.3): who has to learn what again
// for every merchant with must manuals (or with people who had one), then
// the reminder the day before and on the due day, in the store's day.
func (a *App) TrainingDueSweep(ctx context.Context) (int, error) {
	// the merchants with 培训手册 on in one of their stores (docs/MERCHANT_FEATURES_DESIGN.md GJ19)
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT m.merchant_id FROM training_manuals m
		WHERE (EXISTS (SELECT 1 FROM training_rules r WHERE r.manual_id = m.id AND r.must)
			OR EXISTS (SELECT 1 FROM training_assignments x WHERE x.manual_id = m.id))
			AND EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = m.merchant_id AND b.deleted_at IS NULL AND feature_on(b.id, 'training'))
		ORDER BY 1`)
	if err != nil {
		return 0, err
	}
	merchants, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	// a merchant whose sync fails is said, and the others, the reminders
	// and the exams go on (review 5b80f72 B17b-10); a count is kept once
	// its transaction is done (B17a-10)
	n := 0
	var errs []error
	for _, id := range merchants {
		var k int
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			var err error
			k, err = a.syncTrainingDue(ctx, tx, id)
			return err
		}); err != nil {
			errs = append(errs, fmt.Errorf("training of merchant %d: %w", id, err))
			continue
		}
		n += k
	}
	reminded := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		reminded = 0
		rows, err := tx.Query(ctx, `SELECT a.manual_id, a.user_id, m.title, a.due_on, (now() AT TIME ZONE b.timezone)::date
			FROM training_assignments a JOIN training_manuals m ON m.id = a.manual_id JOIN branches b ON b.id = a.branch_id
			WHERE a.due_on IS NOT NULL AND m.status = 'published' AND m.deleted_at IS NULL AND feature_on(a.branch_id, 'training')
				AND a.due_on - (now() AT TIME ZONE b.timezone)::date BETWEEN 0 AND 1
				AND a.reminded_on IS DISTINCT FROM (now() AT TIME ZONE b.timezone)::date
				AND (a.told_at IS NULL OR a.told_at < now() - interval '12 hours')
				AND extract(hour FROM now() AT TIME ZONE b.timezone) >= $1 AND extract(hour FROM now() AT TIME ZONE b.timezone) < $2
				AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = a.user_id)
				AND NOT EXISTS (SELECT 1 FROM training_progress p WHERE p.user_id = a.user_id AND p.manual_id = a.manual_id AND p.done_at IS NOT NULL)
			ORDER BY a.due_on, a.manual_id, a.user_id LIMIT 500
			FOR UPDATE OF a SKIP LOCKED`, trainingRemindFrom, trainingRemindTo)
		if err != nil {
			return err
		}
		type one struct {
			manual, user int64
			title        string
			due, today   time.Time
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
			var x one
			return x, r.Scan(&x.manual, &x.user, &x.title, &x.due, &x.today)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			if err := enqueue(ctx, tx, "push", pushJob{UserID: x.user, Message: trainingPush("sys.push.trn.due_soon", x.manual, x.title, &x.due)}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE training_assignments SET reminded_on=$3 WHERE manual_id=$1 AND user_id=$2`, x.manual, x.user, x.today); err != nil {
				return err
			}
			reminded++
		}
		return nil
	})
	if err != nil {
		errs = append(errs, err)
	} else {
		n += reminded
	}
	// the exams (docs/TRAINING_EXAM_DESIGN.md §13.3: the same turn)
	k, err := a.examSweep(ctx)
	errs = append(errs, err)
	return n + k, errors.Join(errs...)
}

// ---- Q7: a manual on goods is a must for those who make them ----

// goodsMustRules are the rules a manual on goods gets when first published:
// the people at the stations that make its goods, within a week, or all the
// store's staff for goods nobody makes (§6.3).
func goodsMustRules(ctx context.Context, tx pgx.Tx, manualID int64) ([]TrainingRule, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT CASE WHEN i.needs_prep AND i.station_id IS NOT NULL THEN 'station:' || i.station_id ELSE '' END
		FROM training_item_links l JOIN menu_items i ON i.id = l.item_id WHERE l.manual_id = $1 ORDER BY 1`, manualID)
	if err != nil {
		return nil, err
	}
	refs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	days := trainingGoodsDue
	out := []TrainingRule{}
	if len(refs) == 0 {
		return out, nil // not on goods
	}
	if slices.Contains(refs, "") {
		return []TrainingRule{{Target: "all", Must: true, Due: &days}}, nil
	}
	for _, r := range refs {
		out = append(out, TrainingRule{Target: "post", Ref: r, Must: true, Due: &days})
	}
	return out, nil
}

// ---- the store's table (§6.4) ----

// TrainingCell is one person and one manual on the table.
type TrainingCell struct {
	State   string     `json:"state"` // new, at, done
	Seen    int        `json:"seen"`
	Since   time.Time  `json:"since"`
	DueOn   *string    `json:"due_on"`
	Overdue bool       `json:"overdue"`
	DoneAt  *time.Time `json:"done_at"`
	Seconds int        `json:"seconds"` // time spent reading it, all days
	Nudged  bool       `json:"nudged"`  // reminded today
	// the trainer's check (§6.7): ok (✓✓), wait (learned, waiting: gold),
	// not_yet (sent back), "" when the manual asks for none
	Check    string `json:"check"`
	QuizBest *int   `json:"quiz_best"`
	Again    bool   `json:"again"` // reading an important update again
}

// TrainingPerson is a row of the table.
type TrainingPerson struct {
	UserID int64                   `json:"user_id"`
	Name   string                  `json:"name"`
	Role   string                  `json:"role"`
	Posts  []string                `json:"posts"` // the refs of their posts here, for the filter
	Cells  map[string]TrainingCell `json:"cells"`
}

// TrainingColumn is a manual of the table, with how it goes (§6.4 "按手册").
type TrainingColumn struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Steps    int    `json:"steps"`
	Signoff  bool   `json:"signoff"` // a trainer checks the person after
	Checked  int    `json:"checked"` // of those who learned it, checked ok
	Quiz     bool   `json:"quiz"`
	Must     int    `json:"must"`
	Done     int    `json:"done"`
	Overdue  int    `json:"overdue"`
	AvgSecs  int    `json:"avg_seconds"` // of those who learned it
	Nudgable bool   `json:"nudgable"`    // someone not done who was not reminded today
	// the question of its quiz most often answered wrong
	Missed *TrainingMissed `json:"missed,omitempty"`
}

// TrainingBoard is the store's "学习进度".
type TrainingBoard struct {
	Today   string           `json:"today"`
	Manuals []TrainingColumn `json:"manuals"`
	People  []TrainingPerson `json:"people"`
	Posts   []TrainingTarget `json:"posts"`
}

// trainingBoardRow is which must-learn rows (a, of the manual m) belong to
// the table of store b: the person works there (not the owner) and the
// manual is for that store. The table and the reminder go by it alike, so
// whoever the table shows as not done is who "提醒" reaches (B17b-5).
const trainingBoardRow = `EXISTS (SELECT 1 FROM user_branch_roles r JOIN users ru ON ru.id = r.user_id
		WHERE r.user_id = a.user_id AND r.branch_id = b.id AND r.role <> 'owner' AND ru.active AND ru.deleted_at IS NULL)
	AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = b.id))`

// TrainingProgressTable is who of the store's staff learned which of the
// manuals they have to (§6.4), worked out afresh first.
func (a *App) TrainingProgressTable(ctx context.Context, u *User, branchID int64) (*TrainingBoard, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error { _, err := a.syncTrainingDue(ctx, tx, s.merchant); return err }); err != nil {
		return nil, err
	}
	out := &TrainingBoard{Manuals: []TrainingColumn{}, People: []TrainingPerson{}}
	if err := a.DB.QueryRow(ctx, `SELECT to_char((now() AT TIME ZONE timezone)::date, 'YYYY-MM-DD') FROM branches WHERE id=$1`, branchID).Scan(&out.Today); err != nil {
		return nil, err
	}
	if out.Posts, err = a.trainingTargets(ctx, branchID); err != nil {
		return nil, err
	}
	out.Posts = slices.DeleteFunc(out.Posts, func(x TrainingTarget) bool { return x.Target != "post" })

	// the people of the store (not the owner), with their posts here
	rows, err := a.DB.Query(ctx, `SELECT r.user_id, coalesce(nullif(u.display_name, ''), u.username), r.role,
			coalesce((SELECT array_agg(DISTINCT CASE WHEN p.kind = 'station' THEN 'station:' || p.station_id ELSE p.kind END)
				FROM staff_posts p WHERE p.user_id = r.user_id AND p.branch_id = r.branch_id), '{}')
			|| CASE WHEN EXISTS (SELECT 1 FROM service_staff x WHERE x.user_id = r.user_id AND x.branch_id = r.branch_id AND x.active) THEN '{service}'::text[] ELSE '{}' END
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id = $1 AND r.role <> 'owner' AND u.active AND u.deleted_at IS NULL
		ORDER BY u.display_name, r.user_id`, branchID)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TrainingPerson, error) {
		p := TrainingPerson{Cells: map[string]TrainingCell{}}
		return p, r.Scan(&p.UserID, &p.Name, &p.Role, &p.Posts)
	})
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	ids := []int64{}
	for i, p := range people {
		at[p.UserID] = i
		ids = append(ids, p.UserID)
	}

	// the manuals they have to learn, and how far each got
	rows, err = a.DB.Query(ctx, `SELECT m.id, m.title, jsonb_array_length(coalesce(m.published->'steps', '[]')),
			coalesce((m.published->>'signoff')::boolean, false), jsonb_array_length(coalesce(m.published->'quiz'->'questions', '[]')) > 0,
			p.signoff, p.quiz_best, coalesce(cardinality(p.again), 0) > 0,
			a.user_id, a.since, to_char(a.due_on, 'YYYY-MM-DD'), coalesce(a.due_on < (now() AT TIME ZONE b.timezone)::date, false),
			a.nudged_on IS NOT DISTINCT FROM (now() AT TIME ZONE b.timezone)::date,
			coalesce(cardinality(p.seen), 0), p.done_at, p.manual_id IS NOT NULL,
			coalesce((SELECT sum(v.seconds) FROM training_views v WHERE v.user_id = a.user_id AND v.manual_id = a.manual_id), 0)
		FROM training_assignments a JOIN training_manuals m ON m.id = a.manual_id JOIN branches b ON b.id = $1
		LEFT JOIN training_progress p ON p.user_id = a.user_id AND p.manual_id = a.manual_id
		WHERE a.user_id = ANY($2) AND m.status = 'published' AND m.deleted_at IS NULL AND `+trainingBoardRow+`
		ORDER BY m.published_at, m.id`, branchID, ids)
	if err != nil {
		return nil, err
	}
	col := map[int64]int{}
	for rows.Next() {
		var c TrainingColumn
		var user int64
		var cell TrainingCell
		var started bool
		var signoff *string
		if err := rows.Scan(&c.ID, &c.Title, &c.Steps, &c.Signoff, &c.Quiz, &signoff, &cell.QuizBest, &cell.Again,
			&user, &cell.Since, &cell.DueOn, &cell.Overdue, &cell.Nudged,
			&cell.Seen, &cell.DoneAt, &started, &cell.Seconds); err != nil {
			rows.Close()
			return nil, err
		}
		i, ok := col[c.ID]
		if !ok {
			i = len(out.Manuals)
			col[c.ID] = i
			out.Manuals = append(out.Manuals, c)
		}
		mc := &out.Manuals[i]
		mc.Must++
		switch {
		case cell.DoneAt != nil:
			cell.State, cell.Overdue = "done", false
			mc.Done++
			mc.AvgSecs += cell.Seconds
			if signoff != nil && *signoff == "ok" {
				mc.Checked++
			}
		case started && cell.Seen > 0:
			cell.State = "at"
		default:
			cell.State = "new"
		}
		cell.Check = trainingCheckLabel(signoff, cell.DoneAt != nil, c.Signoff)
		if cell.Overdue {
			mc.Overdue++
		}
		if cell.DoneAt == nil && !cell.Nudged {
			mc.Nudgable = true
		}
		people[at[user]].Cells[strconv.FormatInt(c.ID, 10)] = cell
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	quizzed := []int64{}
	for i := range out.Manuals {
		if out.Manuals[i].Done > 0 {
			out.Manuals[i].AvgSecs /= out.Manuals[i].Done
		}
		if out.Manuals[i].Quiz {
			quizzed = append(quizzed, out.Manuals[i].ID)
		}
	}
	missed, err := mostMissed(ctx, a.DB, quizzed)
	if err != nil {
		return nil, err
	}
	for i := range out.Manuals {
		out.Manuals[i].Missed = missed[out.Manuals[i].ID]
	}
	out.People = people
	return out, nil
}

// TrainingDetail is one person's record of one manual (§6.4: the cell).
type TrainingDetail struct {
	Name      string         `json:"name"`
	Title     string         `json:"title"`
	Steps     int            `json:"steps"`
	Cell      *TrainingCell  `json:"cell"` // nil: not a must for them
	StartedAt *time.Time     `json:"started_at"`
	Watched   map[string]int `json:"watched"` // per video: the share watched, in percent
	Views     []TrainingView `json:"views"`
	// the quiz and the trainer's check (§6.6, §6.7)
	QuizBest    *int       `json:"quiz_best"`
	QuizTries   int        `json:"quiz_tries"`
	SignoffBy   string     `json:"signoff_by,omitempty"`
	SignoffAt   *time.Time `json:"signoff_at,omitempty"`
	SignoffNote string     `json:"signoff_note,omitempty"`
	Checks      []string   `json:"checks,omitempty"` // the key points the trainer saw done
}

// TrainingProgressDetail is what a person of the store did with a manual.
func (a *App) TrainingProgressDetail(ctx context.Context, u *User, branchID, manualID, userID int64) (*TrainingDetail, error) {
	t, err := a.TrainingProgressTable(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	out := &TrainingDetail{Watched: map[string]int{}, Views: []TrainingView{}}
	found := false
	for _, p := range t.People {
		if p.UserID == userID {
			found = true
			out.Name = p.Name
			if c, ok := p.Cells[strconv.FormatInt(manualID, 10)]; ok {
				out.Cell = &c
			}
		}
	}
	if !found {
		return nil, ErrNotFound
	}
	var doc []byte
	if err := a.DB.QueryRow(ctx, `SELECT m.title, coalesce(m.published, m.draft) FROM training_manuals m
		JOIN branches b ON b.id = $2 WHERE m.id = $1 AND m.merchant_id = b.merchant_id`, manualID, branchID).Scan(&out.Title, &doc); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var d trainingDoc
	_ = json.Unmarshal(doc, &d)
	out.Steps = len(d.Steps)
	var watched map[string][][2]float64
	var checks []string
	err = a.DB.QueryRow(ctx, `SELECT p.started_at, p.watched, p.quiz_best, p.quiz_tries, coalesce(nullif(s.display_name, ''), s.username, ''),
			p.signoff_at, p.signoff_note, p.signoff_checks
		FROM training_progress p LEFT JOIN users s ON s.id = p.signoff_by WHERE p.user_id=$1 AND p.manual_id=$2`, userID, manualID).
		Scan(&out.StartedAt, &watched, &out.QuizBest, &out.QuizTries, &out.SignoffBy, &out.SignoffAt, &out.SignoffNote, &checks)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	// the key points the trainer ticked, as the steps say them
	for _, c := range checks {
		for _, x := range trainingChecks(d.Steps, nil) {
			if x.Key == c {
				out.Checks = append(out.Checks, x.Text)
			}
		}
	}
	if len(watched) > 0 {
		lengths := map[int64]float64{}
		files := stepFiles(d.Steps)
		rows, err := a.DB.Query(ctx, `SELECT id, coalesce(seconds, 0) FROM training_files WHERE id = ANY($1) AND kind = 'video'`, files)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var secs float64
			if err := rows.Scan(&id, &secs); err != nil {
				rows.Close()
				return nil, err
			}
			lengths[id] = secs
		}
		rows.Close()
		for f, spans := range watched {
			id, _ := strconv.ParseInt(f, 10, 64)
			if l := lengths[id]; l > 0 {
				out.Watched[f] = min(100, int(rangesWithin(spans, 0, l)/l*100+0.5))
			}
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT v.user_id, '', to_char(v.day, 'YYYY-MM-DD'), cardinality(v.seen), v.seconds, v.first_at, v.last_at
		FROM training_views v WHERE v.user_id=$1 AND v.manual_id=$2 AND v.day > current_date - 366 ORDER BY v.day DESC LIMIT 400`, userID, manualID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v TrainingView
		if err := rows.Scan(&v.UserID, &v.Name, &v.Day, &v.Steps, &v.Seconds, &v.FirstAt, &v.LastAt); err != nil {
			return nil, err
		}
		out.Views = append(out.Views, v)
	}
	return out, rows.Err()
}

// errTrainingNudged: the people were reminded of this manual today.
var errTrainingNudged = Err(409, "TRAINING_NUDGED", "they were reminded of this manual today")

// errTrainingAllDone: nobody of the store still has to learn the manual.
var errTrainingAllDone = Err(409, "TRAINING_ALL_DONE", "nobody of the store still has to learn this manual")

// NudgeTraining reminds the store's people who have not learned a manual
// yet (§6.4 "提醒没学完的人"): once a day. It says how many were reminded.
func (a *App) NudgeTraining(ctx context.Context, u *User, branchID, manualID int64) (int, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return 0, err
	}
	if !slices.Contains(s.manage, branchID) {
		return 0, errForbiddenTraining
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE training_assignments a SET nudged_on = (now() AT TIME ZONE b.timezone)::date
			FROM training_manuals m, branches b
			WHERE a.manual_id = $1 AND m.id = a.manual_id AND m.merchant_id = $3 AND m.status = 'published' AND m.deleted_at IS NULL
				AND b.id = $2 AND `+trainingBoardRow+`
				AND a.nudged_on IS DISTINCT FROM (now() AT TIME ZONE b.timezone)::date
				AND NOT EXISTS (SELECT 1 FROM training_progress p WHERE p.user_id = a.user_id AND p.manual_id = a.manual_id AND p.done_at IS NOT NULL)
			RETURNING a.user_id, m.title, a.due_on, EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = a.user_id)`, manualID, branchID, s.merchant)
		if err != nil {
			return err
		}
		type one struct {
			user  int64
			title string
			due   *time.Time
			phone bool
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
			var x one
			return x, r.Scan(&x.user, &x.title, &x.due, &x.phone)
		})
		if err != nil {
			return err
		}
		if len(list) == 0 {
			// the same rows as the table: was everyone reminded today, or
			// has nobody left to learn it (B17b-5)
			var left bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_assignments a JOIN training_manuals m ON m.id = a.manual_id
					JOIN branches b ON b.id = $2
				WHERE a.manual_id = $1 AND m.merchant_id = $3 AND m.status = 'published' AND m.deleted_at IS NULL AND `+trainingBoardRow+`
					AND NOT EXISTS (SELECT 1 FROM training_progress p WHERE p.user_id = a.user_id AND p.manual_id = a.manual_id AND p.done_at IS NOT NULL))`,
				manualID, branchID, s.merchant).Scan(&left); err != nil {
				return err
			}
			if !left {
				return errTrainingAllDone
			}
			return errTrainingNudged
		}
		for _, x := range list {
			n++
			if !x.phone {
				continue // they see it on their list
			}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: x.user, Message: trainingPush("sys.push.trn.nudge", manualID, x.title, x.due)}); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}
