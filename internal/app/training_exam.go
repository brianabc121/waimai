package app

// Training exams, the second batch (docs/TRAINING_EXAM_DESIGN.md §7, §8,
// §11): an exam is written in the back office (the manuals its questions are
// drawn from and how many of each, the time, the pass mark, the tries) and
// sent to people as a must manual is (§7.1). Each person has a round of
// tries; a round all failed tells the managers and brings a new round the
// next day (§7.3). A pass is a certificate. The paper, the answers and the
// marking are in training_exam_try.go.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	examScopeMax = 30
	// the reminder goes the day before the due day and on it (§11)
	examRemindLeft = 1
)

var (
	errExamLive    = Err(http.StatusConflict, "EXAM_LIVE", "a published exam is ended, not deleted")
	errExamNudged  = Err(http.StatusConflict, "EXAM_NUDGED", "they were reminded of this exam today")
	errExamEmpty   = Err(http.StatusConflict, "EXAM_NO_QUESTIONS", "the manuals chosen have no questions")
	errExamNobody  = Err(http.StatusConflict, "EXAM_NOBODY", "say who takes the exam")
	errExamPassed  = Err(http.StatusConflict, "EXAM_PASSED", "they passed this exam")
	errExamNotLive = Err(http.StatusConflict, "EXAM_NOT_LIVE", "the exam is not running")
	errExamAllDone = Err(http.StatusConflict, "EXAM_ALL_DONE", "nobody here is waiting on this exam")
)

// ExamScope is a manual questions are drawn from, and how many (§7.1);
// manual 0 is the merchant's questions of no manual ("其他").
type ExamScope struct {
	Manual int64  `json:"manual"`
	N      int    `json:"n"`
	Title  string `json:"title,omitempty"` // for the page
}

// TrainingExam is an exam as the back office shows it.
type TrainingExam struct {
	ID          int64          `json:"id"`
	BranchID    int64          `json:"branch_id"` // where it was written: its language
	Title       string         `json:"title"`
	Scope       []ExamScope    `json:"scope"`
	AllBank     bool           `json:"all_bank"` // the whole bank, at random
	Questions   int            `json:"questions"`
	Minutes     int            `json:"minutes"` // 0: no time limit
	Pass        int            `json:"pass"`
	Tries       int            `json:"tries"`  // a round
	Review      string         `json:"review"` // all, score: what is shown after handing in
	AllBranches bool           `json:"all_branches"`
	Branches    []int64        `json:"branches"`
	Rules       []TrainingRule `json:"rules"`
	DueDays     *int           `json:"due_days"`
	DueDate     *string        `json:"due_date"`
	ValidMonths *int           `json:"valid_months"`
	LearnFirst  bool           `json:"learn_first"`
	Status      string         `json:"status"` // draft, live, ended
	PublishedAt *time.Time     `json:"published_at"`
	EndedAt     *time.Time     `json:"ended_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	Editable    bool           `json:"editable"`
	// how it goes in the stores the person manages (§8.1)
	Takers   int  `json:"takers"`
	Passed   int  `json:"passed"`
	Failed   int  `json:"failed"`  // a round's tries all used, not passed
	NotYet   int  `json:"not_yet"` // not tried yet
	Overdue  int  `json:"overdue"`
	Avg      *int `json:"avg"` // of the best scores
	Nudgable bool `json:"nudgable"`
}

// ExamManual is a manual an exam can draw from, with its questions.
type ExamManual struct {
	ID        int64  `json:"id"` // 0: "其他"
	Title     string `json:"title"`
	Questions int    `json:"questions"`
	ExamOnly  int    `json:"exam_only"` // of them, asked in exams only
}

// TrainingExams is the "考试" part of the exams tab (§8.1).
type TrainingExams struct {
	Exams   []TrainingExam `json:"exams"`
	Live    int            `json:"live"`
	Waiting int            `json:"waiting"`   // people still to pass a live exam
	Rate    *int           `json:"pass_rate"` // tries passed this month, of those handed in
	Stuck   int            `json:"stuck"`     // a round all failed, waiting for the next
	Manuals []ExamManual   `json:"manuals"`
}

// ExamInput is what the exam's editor saves.
type ExamInput struct {
	Title       string         `json:"title"`
	Scope       []ExamScope    `json:"scope"`
	AllBank     bool           `json:"all_bank"`
	Questions   int            `json:"questions"`
	Minutes     int            `json:"minutes"`
	Pass        int            `json:"pass"`
	Tries       int            `json:"tries"`
	Review      string         `json:"review"`
	AllBranches bool           `json:"all_branches"`
	Branches    []int64        `json:"branches"`
	Rules       []TrainingRule `json:"rules"`
	DueDays     *int           `json:"due_days"`
	DueDate     *string        `json:"due_date"`
	ValidMonths *int           `json:"valid_months"`
	LearnFirst  bool           `json:"learn_first"`
}

const examCols = `e.id, e.branch_id, e.title, e.scope, e.all_bank, e.questions, e.minutes, e.pass, e.tries, e.review, e.all_branches,
	coalesce((SELECT array_agg(branch_id ORDER BY branch_id) FROM training_exam_branches eb WHERE eb.exam_id = e.id), '{}'),
	e.due_days, to_char(e.due_date, 'YYYY-MM-DD'), e.valid_months, e.learn_first, e.status, e.published_at, e.ended_at, e.updated_at`

func scanExam(r pgx.Row, e *TrainingExam) error {
	var scope []byte
	if err := r.Scan(&e.ID, &e.BranchID, &e.Title, &scope, &e.AllBank, &e.Questions, &e.Minutes, &e.Pass, &e.Tries, &e.Review,
		&e.AllBranches, &e.Branches, &e.DueDays, &e.DueDate, &e.ValidMonths, &e.LearnFirst, &e.Status, &e.PublishedAt, &e.EndedAt,
		&e.UpdatedAt); err != nil {
		return err
	}
	e.Scope = []ExamScope{}
	_ = json.Unmarshal(scope, &e.Scope)
	return nil
}

// examFor reads one of the merchant's exams, with who takes it.
func examFor(ctx context.Context, q Querier, s *trainingScope, id int64, lock bool) (*TrainingExam, error) {
	sql := `SELECT ` + examCols + ` FROM training_exams e WHERE e.id=$1 AND e.merchant_id=$2 AND e.deleted_at IS NULL`
	if lock {
		sql += ` FOR UPDATE`
	}
	e := &TrainingExam{}
	if err := scanExam(q.QueryRow(ctx, sql, id, s.merchant), e); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	e.Editable = s.manages(e.Branches, e.AllBranches)
	var err error
	if e.Rules, err = examRules(ctx, q, id); err != nil {
		return nil, err
	}
	return e, nil
}

func examRules(ctx context.Context, q Querier, examID int64) ([]TrainingRule, error) {
	rows, err := q.Query(ctx, `SELECT r.target, r.ref, `+ruleName+`
		FROM training_exam_rules r JOIN training_exams m ON m.id = r.exam_id WHERE r.exam_id=$1 ORDER BY r.id`, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrainingRule{}
	for rows.Next() {
		var r TrainingRule
		if err := rows.Scan(&r.Target, &r.Ref, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// examManuals are the manuals an exam can draw from in the person's stores
// (published ones, as the bank lists them), with their questions, and "其他".
func examManuals(ctx context.Context, q Querier, s *trainingScope) ([]ExamManual, error) {
	rows, err := q.Query(ctx, `SELECT m.id, m.title,
			jsonb_array_length(coalesce(m.published->'quiz'->'questions', '[]'))
				+ (SELECT count(*) FROM training_bank_questions b WHERE b.manual_id = m.id AND b.status = 'live' AND b.deleted_at IS NULL),
			(SELECT count(*) FROM training_bank_questions b WHERE b.manual_id = m.id AND b.status = 'live' AND b.deleted_at IS NULL AND b.exam_only)
		FROM training_manuals m
		WHERE m.merchant_id = $1 AND m.status = 'published' AND m.deleted_at IS NULL
			AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = ANY($2)))
		ORDER BY m.id`, s.merchant, s.manage)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExamManual, error) {
		var m ExamManual
		return m, r.Scan(&m.ID, &m.Title, &m.Questions, &m.ExamOnly)
	})
	if err != nil {
		return nil, err
	}
	o := ExamManual{}
	if err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE exam_only) FROM training_bank_questions
		WHERE merchant_id = $1 AND manual_id IS NULL AND status = 'live' AND deleted_at IS NULL`, s.merchant).Scan(&o.Questions, &o.ExamOnly); err != nil {
		return nil, err
	}
	return append(out, o), nil
}

// TrainingExamList is the store's exams (§8.1), with how each goes among
// the people of the stores the person manages.
func (a *App) TrainingExamList(ctx context.Context, u *User, branchID int64) (*TrainingExams, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error { _, err := a.syncExamTakers(ctx, tx, s.merchant); return err }); err != nil {
		return nil, err
	}
	out := &TrainingExams{Exams: []TrainingExam{}}
	rows, err := a.DB.Query(ctx, `SELECT `+examCols+` FROM training_exams e
		WHERE e.merchant_id = $1 AND e.deleted_at IS NULL
			AND (e.all_branches OR EXISTS (SELECT 1 FROM training_exam_branches eb WHERE eb.exam_id = e.id AND eb.branch_id = ANY($2)))
		ORDER BY CASE e.status WHEN 'live' THEN 0 WHEN 'draft' THEN 1 ELSE 2 END, e.updated_at DESC, e.id DESC`, s.merchant, s.manage)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e TrainingExam
		if err := scanExam(rows, &e); err != nil {
			rows.Close()
			return nil, err
		}
		e.Editable = s.manages(e.Branches, e.AllBranches)
		out.Exams = append(out.Exams, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	at := map[int64]int{}
	ids := []int64{}
	for i, e := range out.Exams {
		at[e.ID] = i
		ids = append(ids, e.ID)
		if e.Status == "live" {
			out.Live++
		}
		if out.Exams[i].Rules, err = examRules(ctx, a.DB, e.ID); err != nil {
			return nil, err
		}
	}
	// the people asked, in the stores the person manages
	// out of tries is failed once the last try is handed in: one still
	// being taken is not (as the score table shows it; review 5b80f72 B17a-6)
	rows, err = a.DB.Query(ctx, `SELECT t.exam_id, t.best, t.passed_at IS NOT NULL,
			t.tries_left = 0 AND NOT EXISTS (SELECT 1 FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id
				AND x.submitted_at IS NULL),
			EXISTS (SELECT 1 FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id),
			coalesce(t.due_on < (now() AT TIME ZONE b.timezone)::date, false),
			t.nudged_on IS NOT DISTINCT FROM (now() AT TIME ZONE b.timezone)::date
		FROM training_exam_takers t JOIN branches b ON b.id = t.branch_id JOIN users u ON u.id = t.user_id
		WHERE t.exam_id = ANY($1) AND t.branch_id = ANY($2) AND t.active AND u.active AND u.deleted_at IS NULL`, ids, s.manage)
	if err != nil {
		return nil, err
	}
	sums := map[int64][2]int{}
	for rows.Next() {
		var id int64
		var best *int
		var passed, used, tried, overdue, nudged bool
		if err := rows.Scan(&id, &best, &passed, &used, &tried, &overdue, &nudged); err != nil {
			rows.Close()
			return nil, err
		}
		e := &out.Exams[at[id]]
		e.Takers++
		switch {
		case passed:
			e.Passed++
		case used:
			e.Failed++
		case !tried:
			e.NotYet++
		}
		if !passed && overdue {
			e.Overdue++
		}
		if !passed && !nudged && e.Status == "live" {
			e.Nudgable = true
		}
		if e.Status == "live" && !passed {
			out.Waiting++
			if used {
				out.Stuck++
			}
		}
		if best != nil {
			x := sums[id]
			sums[id] = [2]int{x[0] + *best, x[1] + 1}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for id, x := range sums {
		avg := (x[0]*2 + x[1]) / (2 * x[1])
		out.Exams[at[id]].Avg = &avg
	}
	var handed, passed int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE x.passed) FROM training_exam_tries x
		JOIN training_exam_takers t ON t.exam_id = x.exam_id AND t.user_id = x.user_id JOIN branches b ON b.id = t.branch_id
		WHERE x.exam_id = ANY($1) AND t.branch_id = ANY($2) AND x.submitted_at IS NOT NULL
			AND date_trunc('month', x.submitted_at AT TIME ZONE b.timezone) = date_trunc('month', now() AT TIME ZONE b.timezone)`,
		ids, s.manage).Scan(&handed, &passed); err != nil {
		return nil, err
	}
	if handed > 0 {
		r := (passed*200 + handed) / (2 * handed)
		out.Rate = &r
	}
	if out.Manuals, err = examManuals(ctx, a.DB, s); err != nil {
		return nil, err
	}
	return out, nil
}

// TrainingExamOf is one exam, for its editor.
func (a *App) TrainingExamOf(ctx context.Context, u *User, branchID, id int64) (*TrainingExam, []ExamManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, nil, err
	}
	if len(s.manage) == 0 {
		return nil, nil, errForbiddenTraining
	}
	e, err := examFor(ctx, a.DB, s, id, false)
	if err != nil {
		return nil, nil, err
	}
	manuals, err := examManuals(ctx, a.DB, s)
	if err != nil {
		return nil, nil, err
	}
	for i, sc := range e.Scope {
		if j := slices.IndexFunc(manuals, func(m ExamManual) bool { return m.ID == sc.Manual }); j >= 0 {
			e.Scope[i].Title = manuals[j].Title
		}
	}
	return e, manuals, nil
}

// cleanExam checks what the editor saves.
func cleanExam(ctx context.Context, q Querier, s *trainingScope, in ExamInput) (ExamInput, error) {
	title, err := cleanTrainingText(in.Title, trainingTitleMax, "the title")
	if err != nil {
		return in, err
	}
	if title == "" {
		return in, ErrValidation("the exam needs a name")
	}
	in.Title = title
	if in.AllBank {
		in.Scope = []ExamScope{}
		if in.Questions < 1 || in.Questions > 100 {
			return in, ErrValidation("an exam asks 1 to 100 questions")
		}
	} else {
		if len(in.Scope) > examScopeMax {
			return in, ErrValidation("an exam draws from at most " + strconv.Itoa(examScopeMax) + " manuals")
		}
		scope := []ExamScope{}
		total := 0
		for _, x := range in.Scope {
			if x.N < 1 || x.N > 100 {
				return in, ErrValidation("1 to 100 questions a manual")
			}
			if slices.ContainsFunc(scope, func(y ExamScope) bool { return y.Manual == x.Manual }) {
				continue
			}
			if x.Manual != 0 {
				var ok bool
				if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_manuals WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL)`,
					x.Manual, s.merchant).Scan(&ok); err != nil {
					return in, err
				}
				if !ok {
					return in, ErrValidation("unknown manual")
				}
			}
			scope = append(scope, ExamScope{Manual: x.Manual, N: x.N})
			total += x.N
		}
		if total > 100 {
			return in, ErrValidation("an exam asks 1 to 100 questions")
		}
		in.Scope = scope
		in.Questions = max(total, 1)
	}
	switch {
	case in.Minutes < 0 || in.Minutes > 120:
		return in, ErrValidation("an exam takes up to 120 minutes")
	case in.Pass < 60 || in.Pass > 100:
		return in, ErrValidation("the pass mark is 60 to 100")
	case in.Tries < 1 || in.Tries > 5:
		return in, ErrValidation("1 to 5 tries a round")
	case in.Review != "all" && in.Review != "score":
		return in, ErrValidation("unknown review")
	case in.ValidMonths != nil && *in.ValidMonths == 0:
		in.ValidMonths = nil
	}
	if in.ValidMonths != nil && !slices.Contains([]int{3, 6, 12, 24}, *in.ValidMonths) {
		return in, ErrValidation("a pass holds 3, 6, 12 or 24 months")
	}
	if in.DueDays != nil && (*in.DueDays < 1 || *in.DueDays > 365) {
		return in, ErrValidation("the due is 1 to 365 days")
	}
	if in.DueDate != nil && *in.DueDate == "" {
		in.DueDate = nil
	}
	if in.DueDate != nil {
		if _, err := time.Parse(time.DateOnly, *in.DueDate); err != nil {
			return in, ErrValidation("the due day is YYYY-MM-DD")
		}
		if in.DueDays != nil {
			return in, ErrValidation("a due is days or a day, not both")
		}
	}
	// the rules are the manuals' (§7.1), without their own due
	rules := make([]TrainingRule, 0, len(in.Rules))
	for _, r := range in.Rules {
		r.Must, r.Due, r.DueDate = false, nil, nil
		rules = append(rules, r)
	}
	if in.Rules, err = checkRules(rules); err != nil {
		return in, err
	}
	if in.Rules, err = checkRuleRefs(ctx, q, s.merchant, in.Rules); err != nil {
		return in, err
	}
	if !in.AllBranches {
		in.Branches = slices.Compact(slices.Sorted(slices.Values(in.Branches)))
		if len(in.Branches) == 0 {
			return in, ErrValidation("an exam applies to at least one store")
		}
		for _, b := range in.Branches {
			if !slices.Contains(s.all, b) {
				return in, ErrValidation("unknown store")
			}
		}
	} else {
		in.Branches = nil
	}
	if !s.manages(in.Branches, in.AllBranches) {
		return in, errForbiddenTraining
	}
	return in, nil
}

// saveExamWho puts the stores and the rules in place, each rule keeping the
// day it was first set: new staff are those who join after it.
func saveExamWho(ctx context.Context, tx pgx.Tx, id int64, in ExamInput) error {
	if _, err := tx.Exec(ctx, `DELETE FROM training_exam_branches WHERE exam_id=$1`, id); err != nil {
		return err
	}
	if !in.AllBranches {
		if _, err := tx.Exec(ctx, `INSERT INTO training_exam_branches (exam_id, branch_id) SELECT $1, unnest($2::bigint[])`, id, in.Branches); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `DELETE FROM training_exam_rules WHERE exam_id=$1 RETURNING target, ref, created_at`, id)
	if err != nil {
		return err
	}
	set := map[string]time.Time{}
	for rows.Next() {
		var target, ref string
		var at time.Time
		if err := rows.Scan(&target, &ref, &at); err != nil {
			rows.Close()
			return err
		}
		set[target+"|"+ref] = at
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range in.Rules {
		var at *time.Time
		if t, ok := set[r.Target+"|"+r.Ref]; ok {
			at = &t
		}
		if _, err := tx.Exec(ctx, `INSERT INTO training_exam_rules (exam_id, target, ref, created_at) VALUES ($1,$2,$3, coalesce($4, now()))`,
			id, r.Target, r.Ref, at); err != nil {
			return err
		}
	}
	return nil
}

// SaveTrainingExam writes an exam: a new draft (id 0) or one already there.
// A live exam may change: the questions, the time and the pass mark count
// for the tries begun after (§7.1); who takes it is worked out again.
func (a *App) SaveTrainingExam(ctx context.Context, u *User, branchID, id int64, in ExamInput) (*TrainingExam, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	live := false
	// the exam's own store: its words are translated with that store's
	// (review 5b80f72 B17a-11)
	home := branchID
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			e, err := examFor(ctx, tx, s, id, true)
			if err != nil {
				return err
			}
			if !e.Editable || e.Status == "ended" {
				return errForbiddenTraining
			}
			live, home = e.Status == "live", e.BranchID
		}
		in, err := cleanExam(ctx, tx, s, in)
		if err != nil {
			return err
		}
		scope, _ := json.Marshal(in.Scope)
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO training_exams (merchant_id, branch_id, title, scope, all_bank, questions, minutes, pass, tries,
					review, all_branches, due_days, due_date, valid_months, learn_first, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::date,$14,$15,$16) RETURNING id`,
				s.merchant, branchID, in.Title, scope, in.AllBank, in.Questions, in.Minutes, in.Pass, in.Tries, in.Review, in.AllBranches,
				in.DueDays, in.DueDate, in.ValidMonths, in.LearnFirst, u.ID).Scan(&id); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE training_exams SET title=$2, scope=$3, all_bank=$4, questions=$5, minutes=$6, pass=$7, tries=$8,
				review=$9, all_branches=$10, due_days=$11, due_date=$12::date, valid_months=$13, learn_first=$14, updated_at=now() WHERE id=$1`,
			id, in.Title, scope, in.AllBank, in.Questions, in.Minutes, in.Pass, in.Tries, in.Review, in.AllBranches,
			in.DueDays, in.DueDate, in.ValidMonths, in.LearnFirst); err != nil {
			return err
		}
		if err := saveExamWho(ctx, tx, id, in); err != nil {
			return err
		}
		if live {
			// a live exam stays one that can be taken: someone to take it,
			// questions to draw, as when it was published (review 5b80f72 B17a-2)
			e, err := examFor(ctx, tx, s, id, false)
			if err != nil {
				return err
			}
			if err := examReady(ctx, tx, s.merchant, e); err != nil {
				return err
			}
			_, err = a.syncExamTakers(ctx, tx, s.merchant)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if live {
		_ = a.QueueTranslate(ctx, home, false)
	}
	e, _, err := a.TrainingExamOf(ctx, u, branchID, id)
	return e, err
}

// examReady says an exam can be taken: someone it is for, and questions to
// draw (publishing it, or saving it live).
func examReady(ctx context.Context, q Querier, merchant int64, e *TrainingExam) error {
	if len(e.Rules) == 0 {
		return errExamNobody
	}
	n, err := examQuestionCount(ctx, q, merchant, e)
	if err != nil {
		return err
	}
	if n == 0 || (!e.AllBank && len(e.Scope) == 0) {
		return errExamEmpty
	}
	return nil
}

// examQuestionCount is how many questions an exam can draw from (any
// person's reading aside).
func examQuestionCount(ctx context.Context, q Querier, merchant int64, e *TrainingExam) (int, error) {
	manuals := []int64{}
	others := e.AllBank
	for _, x := range e.Scope {
		if x.Manual == 0 {
			others = true
		} else {
			manuals = append(manuals, x.Manual)
		}
	}
	var n int
	err := q.QueryRow(ctx, `SELECT
			coalesce((SELECT sum(jsonb_array_length(coalesce(m.published->'quiz'->'questions', '[]'))) FROM training_manuals m
				WHERE m.merchant_id = $1 AND m.status = 'published' AND m.deleted_at IS NULL AND ($4 OR m.id = ANY($2))), 0)
			+ (SELECT count(*) FROM training_bank_questions b JOIN training_manuals m ON m.id = b.manual_id
				WHERE b.merchant_id = $1 AND b.status = 'live' AND b.deleted_at IS NULL AND m.status = 'published' AND m.deleted_at IS NULL
					AND ($4 OR b.manual_id = ANY($2)))
			+ CASE WHEN $3 THEN (SELECT count(*) FROM training_bank_questions b WHERE b.merchant_id = $1 AND b.manual_id IS NULL
				AND b.status = 'live' AND b.deleted_at IS NULL) ELSE 0 END`, merchant, manuals, others, e.AllBank).Scan(&n)
	return n, err
}

// PublishTrainingExam sends a draft exam to the people it names (§7.1): who
// takes it is worked out at once, and they are told.
func (a *App) PublishTrainingExam(ctx context.Context, u *User, branchID, id int64) (*TrainingExam, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	home := branchID
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := examFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !e.Editable {
			return errForbiddenTraining
		}
		if e.Status != "draft" {
			return errExamLive
		}
		if err := examReady(ctx, tx, s.merchant, e); err != nil {
			return err
		}
		home = e.BranchID
		if _, err := tx.Exec(ctx, `UPDATE training_exams SET status='live', published_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		_, err = a.syncExamTakers(ctx, tx, s.merchant)
		return err
	})
	if err != nil {
		return nil, err
	}
	_ = a.QueueTranslate(ctx, home, false)
	e, _, err := a.TrainingExamOf(ctx, u, branchID, id)
	return e, err
}

// EndTrainingExam ends a live exam: nobody is asked any more; a try begun
// may still be handed in, and the scores and certificates stay.
func (a *App) EndTrainingExam(ctx context.Context, u *User, branchID, id int64) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := examFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !e.Editable {
			return errForbiddenTraining
		}
		if e.Status != "live" {
			return errExamNotLive
		}
		_, err = tx.Exec(ctx, `UPDATE training_exams SET status='ended', ended_at=now(), updated_at=now() WHERE id=$1`, id)
		return err
	})
}

// DeleteTrainingExam deletes a draft; a published exam is ended instead, so
// its scores stay.
func (a *App) DeleteTrainingExam(ctx context.Context, u *User, branchID, id int64) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := examFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !e.Editable {
			return errForbiddenTraining
		}
		if e.Status != "draft" {
			return errExamLive
		}
		_, err = tx.Exec(ctx, `UPDATE training_exams SET deleted_at=now() WHERE id=$1`, id)
		return err
	})
}

// CopyTrainingExam makes a draft of an exam's settings (§8.1 "复制").
func (a *App) CopyTrainingExam(ctx context.Context, u *User, branchID, id int64) (*TrainingExam, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	e, err := examFor(ctx, a.DB, s, id, false)
	if err != nil {
		return nil, err
	}
	in := ExamInput{Title: e.Title, Scope: e.Scope, AllBank: e.AllBank, Questions: e.Questions, Minutes: e.Minutes, Pass: e.Pass,
		Tries: e.Tries, Review: e.Review, AllBranches: e.AllBranches, Branches: e.Branches, Rules: e.Rules, DueDays: e.DueDays,
		DueDate: e.DueDate, ValidMonths: e.ValidMonths, LearnFirst: e.LearnFirst}
	// a manual deleted since is left out of the scope: the copy draws from
	// what is there (review 5b80f72 B17a-1)
	scope := []ExamScope{}
	for _, x := range in.Scope {
		if x.Manual != 0 {
			var ok bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_manuals WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL)`,
				x.Manual, s.merchant).Scan(&ok); err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		scope = append(scope, ExamScope{Manual: x.Manual, N: x.N})
	}
	in.Scope = scope
	// a store the person does not manage is left out; none left, this store
	if !s.manages(in.Branches, in.AllBranches) {
		in.AllBranches = false
		in.Branches = slices.DeleteFunc(slices.Clone(e.Branches), func(b int64) bool { return !slices.Contains(s.manage, b) })
		if len(in.Branches) == 0 {
			in.Branches = []int64{branchID}
		}
	}
	return a.SaveTrainingExam(ctx, u, branchID, 0, in)
}

// ---- who takes it (§7.1, §7.3) ----

type examHave struct {
	branch int64
	active bool
	since  time.Time
	due    *time.Time
	told   bool
	kept   *time.Time // a pass held while asked again
}

// syncExamTakers works out again who takes which of the merchant's live
// exams, and by when, as syncTrainingDue does for musts: someone new is
// told; someone the rules no longer name is no longer asked (their scores
// stay). A round all failed gets the next round on the store's next day.
func (a *App) syncExamTakers(ctx context.Context, tx pgx.Tx, merchantID int64) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(19312, $1::int)`, merchantID); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `WITH staff AS (
			SELECT r.user_id, r.branch_id, r.role, r.created_at AS joined, b.timezone FROM user_branch_roles r
			JOIN branches b ON b.id = r.branch_id JOIN users u ON u.id = r.user_id
			WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND r.role <> 'owner' AND u.active AND u.deleted_at IS NULL),
		posts AS (
			SELECT user_id, branch_id, CASE WHEN kind = 'station' THEN 'station:' || station_id ELSE kind END AS ref FROM staff_posts
			UNION ALL SELECT user_id, branch_id, 'service' FROM service_staff WHERE user_id IS NOT NULL AND active)
		SELECT e.id, s.user_id, s.branch_id, s.timezone, ru.target, e.due_days, e.due_date, s.joined
		FROM training_exams e
		JOIN training_exam_rules ru ON ru.exam_id = e.id
		JOIN staff s ON (e.all_branches OR EXISTS (SELECT 1 FROM training_exam_branches eb WHERE eb.exam_id = e.id AND eb.branch_id = s.branch_id))
		WHERE e.merchant_id = $1 AND e.status = 'live' AND e.deleted_at IS NULL
			AND (ru.target = 'all'
				OR (ru.target = 'user' AND ru.ref = s.user_id::text)
				OR (ru.target = 'role' AND ru.ref = s.role)
				OR (ru.target = 'post' AND EXISTS (SELECT 1 FROM posts p WHERE p.user_id = s.user_id AND p.branch_id = s.branch_id AND p.ref = ru.ref))
				OR (ru.target = 'new_hire' AND s.joined >= ru.created_at))
		ORDER BY e.id, s.user_id, s.branch_id`, merchantID)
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
	rows, err = tx.Query(ctx, `SELECT t.exam_id, t.user_id, t.branch_id, t.active, t.since, t.due_on, t.told_at IS NOT NULL, t.kept_to
		FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id
		WHERE e.merchant_id = $1 AND e.status = 'live' AND e.deleted_at IS NULL`, merchantID)
	if err != nil {
		return 0, err
	}
	have := map[[2]int64]examHave{}
	for rows.Next() {
		var k [2]int64
		var h examHave
		if err := rows.Scan(&k[0], &k[1], &h.branch, &h.active, &h.since, &h.due, &h.told, &h.kept); err != nil {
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
	want := map[[2]int64]examHave{}
	var order [][2]int64
	for _, x := range matches {
		k := [2]int64{x.manual, x.user}
		w, seen := want[k]
		if !seen {
			w = examHave{since: now, branch: x.branch}
			if h, ok := have[k]; ok {
				w.since = h.since
			}
			order = append(order, k)
		}
		// the store they were first asked in, while they still work there
		if h, ok := have[k]; ok && h.branch == x.branch {
			w.branch = x.branch
		}
		if d := ruleDue(x, w.since); d != nil && (w.due == nil || d.Before(*w.due)) {
			w.due = d
		}
		// asked again before a pass runs out (§7.3): due the day it does
		if h, ok := have[k]; ok && h.kept != nil {
			w.due = h.kept
		}
		want[k] = w
	}
	var fresh [][2]int64
	for _, k := range order {
		w := want[k]
		h, ok := have[k]
		switch {
		case !ok:
			tag, err := tx.Exec(ctx, `INSERT INTO training_exam_takers (exam_id, user_id, branch_id, since, due_on, tries_left)
				SELECT $1, $2, $3, $4, $5, tries FROM training_exams WHERE id = $1 ON CONFLICT DO NOTHING`, k[0], k[1], w.branch, w.since, w.due)
			if err != nil {
				return 0, err
			}
			if tag.RowsAffected() == 1 {
				fresh = append(fresh, k)
			}
		case !h.active || h.branch != w.branch || !sameDay(h.due, w.due):
			if _, err := tx.Exec(ctx, `UPDATE training_exam_takers SET active=true, branch_id=$3, due_on=$4 WHERE exam_id=$1 AND user_id=$2`,
				k[0], k[1], w.branch, w.due); err != nil {
				return 0, err
			}
			if !h.told {
				fresh = append(fresh, k)
			}
		}
	}
	for k, h := range have {
		if _, ok := want[k]; !ok && h.active {
			if _, err := tx.Exec(ctx, `UPDATE training_exam_takers SET active=false WHERE exam_id=$1 AND user_id=$2`, k[0], k[1]); err != nil {
				return 0, err
			}
		}
	}
	// a round all failed: the next round on the store's next day (§7.3).
	// The round's own tries used is enough: one more given by hand and not
	// used does not hold the next round back (review 5b80f72 B17a-5)
	if _, err := tx.Exec(ctx, `UPDATE training_exam_takers t SET round = t.round + 1, tries_left = e.tries
		FROM training_exams e, branches b
		WHERE e.id = t.exam_id AND b.id = t.branch_id AND e.merchant_id = $1 AND e.status = 'live' AND e.deleted_at IS NULL
			AND t.active AND t.passed_at IS NULL
			AND (t.tries_left = 0 OR (SELECT count(*) FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id
				AND x.round = t.round AND x.submitted_at IS NOT NULL) >= e.tries)
			AND NOT EXISTS (SELECT 1 FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.submitted_at IS NULL)
			AND (SELECT max(x.submitted_at) FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.round = t.round)
				AT TIME ZONE b.timezone < date_trunc('day', now() AT TIME ZONE b.timezone)`, merchantID); err != nil {
		return 0, err
	}
	return len(fresh), a.tellExamTakers(ctx, tx, fresh)
}

func examPush(titleKey string, exam int64, title string, due *time.Time) PushMessage {
	m := PushMessage{TitleKey: titleKey, Body: title, Tag: "exm-" + strconv.FormatInt(exam, 10), URL: "/work?tab=learn&seg=exam"}
	if due != nil {
		m.Body = ""
		m.BodyKey = "sys.push.exm.by"
		m.Args = []string{"title", title, "due", due.Format("01-02")}
	}
	return m
}

// tellExamTakers tells the people an exam was sent to (§11), those with a
// phone that takes reminders.
func (a *App) tellExamTakers(ctx context.Context, tx pgx.Tx, list [][2]int64) error {
	for _, k := range list {
		var title string
		var due *time.Time
		var tell bool
		if err := tx.QueryRow(ctx, `SELECT e.title, t.due_on, EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = t.user_id) AND t.passed_at IS NULL
			FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id WHERE t.exam_id=$1 AND t.user_id=$2`, k[0], k[1]).
			Scan(&title, &due, &tell); err != nil {
			return err
		}
		if !tell {
			continue
		}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: k[1], Message: examPush("sys.push.exm.new", k[0], title, due)}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE training_exam_takers SET told_at=now() WHERE exam_id=$1 AND user_id=$2`, k[0], k[1]); err != nil {
			return err
		}
	}
	return nil
}

// syncExamsFor syncs the merchants of the stores a person works in that
// have live exams, when they open their exams.
func (a *App) syncExamsFor(ctx context.Context, u *User) error {
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT b.merchant_id FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
		WHERE r.user_id = $1 AND b.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM training_exams e WHERE e.merchant_id = b.merchant_id AND e.status = 'live' AND e.deleted_at IS NULL)`, u.ID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if err := a.finishLateTries(ctx, u.ID); err != nil {
		return err
	}
	for _, id := range ids {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { _, err := a.syncExamTakers(ctx, tx, id); return err }); err != nil {
			return err
		}
	}
	return nil
}

// examSweep is the exams' part of the worker's training turn (§13.3): tries
// whose time ran out are handed in, who takes what is worked out again (and
// the next rounds begun), then the reminder the day before the due day and
// on it, in the store's day.
func (a *App) examSweep(ctx context.Context) (int, error) {
	n := 0
	if err := a.finishLateTries(ctx, 0); err != nil {
		return n, err
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT merchant_id FROM training_exams WHERE status = 'live' AND deleted_at IS NULL ORDER BY 1`)
	if err != nil {
		return n, err
	}
	merchants, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return n, err
	}
	// counts kept outside a transaction only once it is done: one tried
	// again is not counted twice (review 5b80f72 B17a-10)
	for _, id := range merchants {
		var k int
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			var err error
			k, err = a.syncExamTakers(ctx, tx, id)
			return err
		}); err != nil {
			return n, err
		}
		n += k
	}
	k, err := a.renewExams(ctx)
	n += k
	if err != nil {
		return n, err
	}
	reminded := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		reminded = 0
		rows, err := tx.Query(ctx, `SELECT t.exam_id, t.user_id, e.title, t.due_on, (now() AT TIME ZONE b.timezone)::date, t.tries_left
			FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id JOIN branches b ON b.id = t.branch_id
			WHERE t.active AND t.passed_at IS NULL AND t.due_on IS NOT NULL AND e.status = 'live' AND e.deleted_at IS NULL
				AND t.due_on - (now() AT TIME ZONE b.timezone)::date BETWEEN 0 AND $3
				AND t.reminded_on IS DISTINCT FROM (now() AT TIME ZONE b.timezone)::date
				AND (t.told_at IS NULL OR t.told_at < now() - interval '12 hours')
				AND extract(hour FROM now() AT TIME ZONE b.timezone) >= $1 AND extract(hour FROM now() AT TIME ZONE b.timezone) < $2
				AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = t.user_id)
			ORDER BY t.due_on, t.exam_id, t.user_id LIMIT 500
			FOR UPDATE OF t SKIP LOCKED`, trainingRemindFrom, trainingRemindTo, examRemindLeft)
		if err != nil {
			return err
		}
		type one struct {
			exam, user int64
			title      string
			due, today time.Time
			left       int
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
			var x one
			return x, r.Scan(&x.exam, &x.user, &x.title, &x.due, &x.today, &x.left)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			m := examPush("sys.push.exm.due_soon", x.exam, x.title, &x.due)
			if x.left > 0 {
				m.BodyKey = "sys.push.exm.due_left"
				m.Args = append(m.Args, "left", strconv.Itoa(x.left))
			}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: x.user, Message: m}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE training_exam_takers SET reminded_on=$3 WHERE exam_id=$1 AND user_id=$2`, x.exam, x.user, x.today); err != nil {
				return err
			}
			reminded++
		}
		return nil
	})
	if err == nil {
		n += reminded
	}
	return n, err
}

// examRenewDays: a pass this close to running out is asked again (§7.3).
const examRenewDays = 14

// renewExams asks again a pass about to run out (§7.3 "到期前 14 天自动再发"):
// a new round, due the day the pass runs out; the pass held so far is kept
// (and still counts) until the new one. In the store's day hours, as the
// other reminders.
func (a *App) renewExams(ctx context.Context) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n = 0
		rows, err := tx.Query(ctx, `UPDATE training_exam_takers t SET kept_at = t.passed_at, kept_to = t.valid_to, kept_best = t.best,
				passed_at = NULL, valid_to = NULL, best = NULL, round = t.round + 1, tries_left = e.tries, due_on = t.valid_to,
				told_at = CASE WHEN EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = t.user_id) THEN now() END, reminded_on = NULL
			FROM training_exams e, branches b
			WHERE e.id = t.exam_id AND b.id = t.branch_id AND t.active AND e.status = 'live' AND e.deleted_at IS NULL
				AND t.passed_at IS NOT NULL AND t.valid_to IS NOT NULL
				AND t.valid_to - (now() AT TIME ZONE b.timezone)::date <= $3
				AND extract(hour FROM now() AT TIME ZONE b.timezone) >= $1 AND extract(hour FROM now() AT TIME ZONE b.timezone) < $2
			RETURNING t.exam_id, t.user_id, e.title, t.due_on, t.told_at IS NOT NULL`, trainingRemindFrom, trainingRemindTo, examRenewDays)
		if err != nil {
			return err
		}
		type one struct {
			exam, user int64
			title      string
			due        time.Time
			phone      bool
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
			var x one
			return x, r.Scan(&x.exam, &x.user, &x.title, &x.due, &x.phone)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			// only a phone that takes reminders is told, and marked told,
			// as the exam's other pushes (review 5b80f72 B17a-9)
			if !x.phone {
				n++
				continue
			}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: x.user, Message: examPush("sys.push.exm.renew", x.exam, x.title, &x.due)}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// NudgeTrainingExam reminds the store's people who have not passed a live
// exam yet (§8.1 "提醒没考的人"): once a day. It says how many.
func (a *App) NudgeTrainingExam(ctx context.Context, u *User, branchID, id int64) (int, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return 0, err
	}
	if !slices.Contains(s.manage, branchID) {
		return 0, errForbiddenTraining
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		n = 0
		rows, err := tx.Query(ctx, `UPDATE training_exam_takers t SET nudged_on = (now() AT TIME ZONE b.timezone)::date
			FROM training_exams e, branches b
			WHERE t.exam_id = $1 AND e.id = t.exam_id AND e.merchant_id = $3 AND e.status = 'live' AND e.deleted_at IS NULL
				AND b.id = $2 AND t.branch_id = $2 AND t.active AND t.passed_at IS NULL
				AND t.nudged_on IS DISTINCT FROM (now() AT TIME ZONE b.timezone)::date
			RETURNING t.user_id, e.title, t.due_on, EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = t.user_id)`, id, branchID, s.merchant)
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
			// why nobody was reminded: no such exam, not running, nobody
			// waiting, or reminded today (review 5b80f72 B17a-8)
			var status string
			var waiting, today bool
			err := tx.QueryRow(ctx, `SELECT e.status,
					EXISTS (SELECT 1 FROM training_exam_takers t WHERE t.exam_id = e.id AND t.branch_id = $2 AND t.active AND t.passed_at IS NULL),
					EXISTS (SELECT 1 FROM training_exam_takers t JOIN branches b ON b.id = t.branch_id WHERE t.exam_id = e.id AND t.branch_id = $2
						AND t.active AND t.passed_at IS NULL AND t.nudged_on = (now() AT TIME ZONE b.timezone)::date)
				FROM training_exams e WHERE e.id = $1 AND e.merchant_id = $3 AND e.deleted_at IS NULL`, id, branchID, s.merchant).
				Scan(&status, &waiting, &today)
			switch {
			case isNoRows(err):
				return ErrNotFound
			case err != nil:
				return err
			case status != "live":
				return errExamNotLive
			case today:
				return errExamNudged
			}
			return errExamAllDone
		}
		for _, x := range list {
			n++
			if !x.phone {
				continue
			}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: x.user, Message: examPush("sys.push.exm.nudge", id, x.title, x.due)}); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// ExamGiveAgain gives a person one more try at once (§7.3 "再给一次"),
// whatever their round: the owner or a manager of the store they take it in.
func (a *App) ExamGiveAgain(ctx context.Context, u *User, branchID, examID, userID int64) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	if !slices.Contains(s.manage, branchID) {
		return errForbiddenTraining
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var title string
		var passed, phone bool
		if err := tx.QueryRow(ctx, `UPDATE training_exam_takers t SET tries_left = t.tries_left + 1
			FROM training_exams e WHERE t.exam_id = $1 AND t.user_id = $2 AND e.id = t.exam_id AND e.merchant_id = $3
				AND e.status = 'live' AND e.deleted_at IS NULL AND t.branch_id = $4 AND t.active AND t.tries_left < 10
			RETURNING e.title, t.passed_at IS NOT NULL, EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = t.user_id)`,
			examID, userID, s.merchant, branchID).Scan(&title, &passed, &phone); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if passed {
			return errExamPassed
		}
		if !phone {
			return nil
		}
		return enqueue(ctx, tx, "push", pushJob{UserID: userID, Message: examPush("sys.push.exm.again", examID, title, nil)})
	})
}

// permUsers are the store's people with a permission and a phone to remind.
func permUsers(ctx context.Context, q Querier, branchID int64, perm string) ([]int64, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT r.user_id, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = r.user_id)
		ORDER BY r.user_id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		if slices.Contains(permsFor(conf, branchID, role), perm) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// tellExamFailed tells the owner and the managers of the store that a
// person's round was all failed (§7.3), once a round.
func (a *App) tellExamFailed(ctx context.Context, tx pgx.Tx, examID, userID int64) error {
	var title, name string
	var branch int64
	var round int
	var scores []int
	err := tx.QueryRow(ctx, `UPDATE training_exam_takers t SET failed_told = t.round
		FROM training_exams e, users u
		WHERE t.exam_id = $1 AND t.user_id = $2 AND e.id = t.exam_id AND u.id = t.user_id
			AND t.passed_at IS NULL AND t.tries_left = 0 AND t.failed_told < t.round
		RETURNING e.title, coalesce(nullif(u.display_name, ''), u.username), t.branch_id, t.round,
			coalesce((SELECT array_agg(x.score ORDER BY x.started_at) FROM training_exam_tries x
				WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.round = t.round AND x.score IS NOT NULL), '{}')`,
		examID, userID).Scan(&title, &name, &branch, &round, &scores)
	if err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	people, err := permUsers(ctx, tx, branch, PermTrainingManage)
	if err != nil {
		return err
	}
	list := make([]string, len(scores))
	for i, s := range scores {
		list[i] = strconv.Itoa(s)
	}
	for _, p := range people {
		if p == userID {
			continue
		}
		m := PushMessage{TitleKey: "sys.push.exm.failed", BodyKey: "sys.push.exm.scores", Tag: "exm-f-" + strconv.FormatInt(examID, 10),
			URL:  "/merchant/training?tab=exam&part=scores",
			Args: []string{"name", name, "title", title, "scores", strings.Join(list, " / ")}}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: p, Message: m}); err != nil {
			return err
		}
	}
	return nil
}
