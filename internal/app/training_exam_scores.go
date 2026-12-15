package app

// Training exams, the second batch: the store's scores (docs/TRAINING_EXAM_
// DESIGN.md §8.2): people by exams, a person's tries at one, a try question
// by question. The owner and those who manage manuals see them (§12).

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// ExamCell is one person and one exam.
type ExamCell struct {
	// passed, failed (the round's tries all used), tried (tries left), new
	// (not tried), open (taking it now)
	State   string  `json:"state"`
	Active  bool    `json:"active"` // still asked (not moved off it)
	Best    *int    `json:"best"`
	Tries   int     `json:"tries"` // handed in, all rounds
	Left    int     `json:"left"`
	Round   int     `json:"round"`
	DueOn   *string `json:"due_on"`
	Overdue bool    `json:"overdue"`
	ValidTo *string `json:"valid_to"`
	Expired bool    `json:"expired"`
	// the day of the pass shown (the one held so far while asked again)
	PassedOn *string `json:"passed_on,omitempty"`
	Soon     bool    `json:"soon"` // a pass that runs out within 14 days
	Nudged   bool    `json:"nudged"`
	Renew    bool    `json:"renew"` // asked again: valid_to is the pass held so far
	Flag     bool    `json:"flag"`  // a try left the page more than 3 times (§10)
}

// ExamColumn is an exam of the table.
type ExamColumn struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Pass   int    `json:"pass"`
	Status string `json:"status"`
	Takers int    `json:"takers"`
	Passed int    `json:"passed"`
	Failed int    `json:"failed"`
	Avg    *int   `json:"avg"`
}

// ExamPractice is how a person practised over 30 days (§8.2 "练习情况"):
// the owner sees the sum only.
type ExamPractice struct {
	Days     int  `json:"days"`
	Answered int  `json:"answered"`
	Rate     *int `json:"rate"`
	Mocks    int  `json:"mocks"`     // mock exams done
	MockBest *int `json:"mock_best"` // their best score
}

// ExamScoreRow is a person of the table.
type ExamScoreRow struct {
	UserID   int64               `json:"user_id"`
	Name     string              `json:"name"`
	Role     string              `json:"role"`
	Posts    []string            `json:"posts"`
	Cells    map[string]ExamCell `json:"cells"`
	Practice ExamPractice        `json:"practice"`
}

// ExamScores is the "成绩" part of the exams tab.
type ExamScores struct {
	Today  string           `json:"today"`
	Exams  []ExamColumn     `json:"exams"`
	People []ExamScoreRow   `json:"people"`
	Posts  []TrainingTarget `json:"posts"`
	Stuck  int              `json:"stuck"` // a round all failed, the number on the tab
}

// examCertSoon: a certificate this close to running out shows gold (§8.2).
const examCertSoon = 14

// ExamScoreTable is the store's people and its exams (§8.2).
func (a *App) ExamScoreTable(ctx context.Context, u *User, branchID int64) (*ExamScores, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	if err := a.finishLateTries(ctx, 0); err != nil {
		return nil, err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error { _, err := a.syncExamTakers(ctx, tx, s.merchant); return err }); err != nil {
		return nil, err
	}
	out := &ExamScores{Exams: []ExamColumn{}, People: []ExamScoreRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT to_char((now() AT TIME ZONE timezone)::date, 'YYYY-MM-DD') FROM branches WHERE id=$1`, branchID).Scan(&out.Today); err != nil {
		return nil, err
	}
	if out.Posts, err = a.trainingTargets(ctx, branchID); err != nil {
		return nil, err
	}
	out.Posts = slices.DeleteFunc(out.Posts, func(x TrainingTarget) bool { return x.Target != "post" })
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
	people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExamScoreRow, error) {
		p := ExamScoreRow{Cells: map[string]ExamCell{}}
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
	// the exams the store's people take or took here
	rows, err = a.DB.Query(ctx, `SELECT e.id, e.title, e.pass, e.status, t.user_id, t.active, t.best, t.round, t.tries_left,
			(SELECT count(*) FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.submitted_at IS NOT NULL),
			EXISTS (SELECT 1 FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.submitted_at IS NULL),
			t.passed_at IS NOT NULL, to_char(t.due_on, 'YYYY-MM-DD'), coalesce(t.due_on < (now() AT TIME ZONE b.timezone)::date, false),
			to_char(t.valid_to, 'YYYY-MM-DD'), coalesce(t.valid_to < (now() AT TIME ZONE b.timezone)::date, false),
			coalesce(t.valid_to <= (now() AT TIME ZONE b.timezone)::date + $3::int, false),
			t.nudged_on IS NOT DISTINCT FROM (now() AT TIME ZONE b.timezone)::date,
			to_char(t.kept_to, 'YYYY-MM-DD'), coalesce(t.kept_to < (now() AT TIME ZONE b.timezone)::date, false),
			EXISTS (SELECT 1 FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.leaves > $4::int),
			to_char(t.passed_at AT TIME ZONE b.timezone, 'YYYY-MM-DD'), to_char(t.kept_at AT TIME ZONE b.timezone, 'YYYY-MM-DD')
		FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id JOIN branches b ON b.id = t.branch_id
		WHERE t.branch_id = $1 AND t.user_id = ANY($2) AND e.deleted_at IS NULL AND e.status <> 'draft'
			AND (t.active OR t.best IS NOT NULL)
		ORDER BY e.status = 'ended', e.published_at, e.id`, branchID, ids, examCertSoon, examLeavesFlag)
	if err != nil {
		return nil, err
	}
	col := map[int64]int{}
	sums := map[int64][2]int{}
	for rows.Next() {
		var c ExamColumn
		var user int64
		var cell ExamCell
		var open, passed, keptGone bool
		var keptTo, keptOn *string
		if err := rows.Scan(&c.ID, &c.Title, &c.Pass, &c.Status, &user, &cell.Active, &cell.Best, &cell.Round, &cell.Left, &cell.Tries, &open, &passed,
			&cell.DueOn, &cell.Overdue, &cell.ValidTo, &cell.Expired, &cell.Soon, &cell.Nudged, &keptTo, &keptGone, &cell.Flag,
			&cell.PassedOn, &keptOn); err != nil {
			rows.Close()
			return nil, err
		}
		i, ok := col[c.ID]
		if !ok {
			i = len(out.Exams)
			col[c.ID] = i
			out.Exams = append(out.Exams, c)
		}
		e := &out.Exams[i]
		switch {
		case passed:
			cell.State, cell.Overdue = "passed", false
		case open:
			cell.State = "open"
		case cell.Left == 0 && cell.Tries > 0:
			cell.State = "failed"
		case cell.Tries > 0:
			cell.State = "tried"
		default:
			cell.State = "new"
		}
		if !passed {
			cell.Soon, cell.Expired = false, false
		}
		// asked again before the pass runs out (§7.3): the pass held so far
		if keptTo != nil && (cell.State == "new" || cell.State == "tried") {
			cell.Renew, cell.ValidTo, cell.Soon, cell.Expired, cell.PassedOn = true, keptTo, !keptGone, keptGone, keptOn
		}
		if cell.Active {
			e.Takers++
			switch cell.State {
			case "passed":
				e.Passed++
			case "failed":
				e.Failed++
				if e.Status == "live" {
					out.Stuck++
				}
			}
		}
		// the average of those still asked, as the exam list's (review
		// 5b80f72 B17a-7)
		if cell.Best != nil && cell.Active {
			x := sums[c.ID]
			sums[c.ID] = [2]int{x[0] + *cell.Best, x[1] + 1}
		}
		people[at[user]].Cells[strconv.FormatInt(c.ID, 10)] = cell
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for id, x := range sums {
		avg := (x[0]*2 + x[1]) / (2 * x[1])
		out.Exams[col[id]].Avg = &avg
	}
	// practice over 30 days, at this merchant
	rows, err = a.DB.Query(ctx, `SELECT user_id, count(*), sum(answered)::int, sum(rights)::int FROM training_practice_days
		WHERE merchant_id = $1 AND user_id = ANY($2) AND day > current_date - 30 GROUP BY user_id`, s.merchant, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var user int64
		var p ExamPractice
		var rights int
		if err := rows.Scan(&user, &p.Days, &p.Answered, &rights); err != nil {
			rows.Close()
			return nil, err
		}
		p.Rate = bankRate(bankStat{p.Answered, rights})
		people[at[user]].Practice = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// mock exams over 30 days: how many, the best (§6.5)
	mocks, err := mockSums(ctx, a.DB, s.merchant, ids)
	if err != nil {
		return nil, err
	}
	for user, m := range mocks {
		people[at[user]].Practice.Mocks = m[0]
		best := m[1]
		people[at[user]].Practice.MockBest = &best
	}
	out.People = people
	return out, nil
}

// ExamPerson is a person's tries at an exam (§8.2: the cell).
type ExamPerson struct {
	Name  string       `json:"name"`
	Title string       `json:"title"`
	Pass  int          `json:"pass"`
	Cell  ExamCell     `json:"cell"`
	Tries []ExamTryRow `json:"tries"`
}

// ExamPersonOf is a person's tries at one of the store's exams.
func (a *App) ExamPersonOf(ctx context.Context, u *User, branchID, examID, userID int64) (*ExamPerson, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	out := &ExamPerson{Tries: []ExamTryRow{}}
	var passed bool
	c := &out.Cell
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(nullif(u.display_name, ''), u.username), e.title, e.pass, t.active, t.best, t.round, t.tries_left,
			t.passed_at IS NOT NULL, to_char(t.due_on, 'YYYY-MM-DD'), coalesce(t.due_on < (now() AT TIME ZONE b.timezone)::date, false),
			to_char(t.valid_to, 'YYYY-MM-DD'), coalesce(t.valid_to < (now() AT TIME ZONE b.timezone)::date, false)
		FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id JOIN branches b ON b.id = t.branch_id JOIN users u ON u.id = t.user_id
		WHERE t.exam_id = $1 AND t.user_id = $2 AND t.branch_id = $3 AND e.merchant_id = $4 AND e.deleted_at IS NULL`,
		examID, userID, branchID, s.merchant).Scan(&out.Name, &out.Title, &out.Pass, &c.Active, &c.Best, &c.Round, &c.Left, &passed,
		&c.DueOn, &c.Overdue, &c.ValidTo, &c.Expired); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, round, started_at, submitted_at, total, rights, score, passed, leaves FROM training_exam_tries
		WHERE exam_id = $1 AND user_id = $2 ORDER BY started_at DESC`, examID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t ExamTryRow
		if err := rows.Scan(&t.ID, &t.Round, &t.StartedAt, &t.SubmittedAt, &t.Total, &t.Rights, &t.Score, &t.Passed, &t.Leaves); err != nil {
			return nil, err
		}
		if t.SubmittedAt != nil {
			t.Seconds = int(t.SubmittedAt.Sub(t.StartedAt).Seconds())
			c.Tries++
		}
		out.Tries = append(out.Tries, t)
	}
	switch {
	case passed:
		c.State, c.Overdue = "passed", false
	case c.Tries < len(out.Tries):
		c.State = "open"
	case c.Left == 0 && c.Tries > 0:
		c.State = "failed"
	case c.Tries > 0:
		c.State = "tried"
	default:
		c.State = "new"
	}
	return out, rows.Err()
}

// ExamTryOf is one try, question by question, for the store: the question as
// it was asked, what was picked, the answer (§8.2). A try not handed in shows
// nothing but that it is going on.
func (a *App) ExamTryOf(ctx context.Context, u *User, branchID, tryID int64, lang string) (*ExamTryView, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	r, err := a.loadTry(ctx, a.DB, tryID, false)
	if err != nil {
		return nil, err
	}
	if r.merchant != s.merchant || r.branch != branchID {
		return nil, ErrNotFound
	}
	if r.late(time.Now()) {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { return a.finishTry(ctx, tx, tryID) }); err != nil {
			return nil, err
		}
		if r, err = a.loadTry(ctx, a.DB, tryID, false); err != nil {
			return nil, err
		}
	}
	v, err := a.tryView(ctx, r, lang, "", true)
	if err != nil {
		return nil, err
	}
	if !v.Done {
		v.Picked, v.Marked = map[string][]int{}, []string{}
	}
	return v, nil
}
