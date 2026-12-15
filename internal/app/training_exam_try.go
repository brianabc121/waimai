package app

// Training exams, the second batch: taking one (docs/TRAINING_EXAM_DESIGN.md
// §7.2, §7.4). The paper is drawn when the person starts: so many questions
// of each manual, those they may read, the ones asked in exams only first,
// the ones they were asked before last; the questions and their options
// shuffled. It is kept as it was asked, and the phone gets it without the
// answers. The time is kept on the server; the marking is the server's.

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// an answer saved this long after the time ran out still counts (§7.4)
	examGrace = 30 * time.Second
	// tries handed in for the person, when the time ran out, at once
	examLateMax = 200
)

var (
	errExamNoTries  = Err(http.StatusConflict, "EXAM_NO_TRIES", "no tries left this round")
	errExamHandedIn = Err(http.StatusConflict, "EXAM_HANDED_IN", "the exam was handed in")
	errExamTimeUp   = Err(http.StatusConflict, "EXAM_TIME_UP", "the time ran out: the exam was handed in")
	errExamPhone    = Err(http.StatusConflict, "EXAM_OTHER_PHONE", "the exam is being taken on another phone")
)

const (
	// a try that left the page more than this is marked (§10), never failed
	examLeavesFlag = 3
	// one phone at a time (§10): another may take the exam over once the
	// first has kept quiet this long (a phone that broke, ran flat)
	examPhoneQuiet = 2 * time.Minute
)

// examPaperQ is a question as an exam asked it: its options in the order
// shown, and the answer by that order.
type examPaperQ struct {
	Key      string   `json:"key"`
	Branch   int64    `json:"branch"` // the store that wrote it: its language
	Manual   int64    `json:"manual,omitempty"`
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Picture  int64    `json:"picture,omitempty"`
	Options  []string `json:"options"`
	Order    []int    `json:"order,omitempty"` // the option shown i is the question's order[i]
	Answer   []int    `json:"answer"`
	Explain  string   `json:"explain,omitempty"`
	Step     int64    `json:"step,omitempty"`
	ExamOnly bool     `json:"exam_only,omitempty"`
}

// examScore is a share of 100, rounded half up (§7.4: each question the same).
func examScore(rights, total int) int {
	if total <= 0 {
		return 0
	}
	return (rights*200 + total) / (2 * total)
}

// examPool is what a person may be asked in the merchant's exams: the quiz
// questions of the manuals they may read, the bank's questions of those
// manuals and of no manual, those asked in exams only too.
func (a *App) examPool(ctx context.Context, u *User, merchant int64) ([]bankQuestion, error) {
	ids, err := a.readableManuals(ctx, u, nil)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, branch_id, published->'quiz' FROM training_manuals WHERE id = ANY($1) AND merchant_id = $2 ORDER BY id`,
		ids, merchant)
	if err != nil {
		return nil, err
	}
	out := []bankQuestion{}
	mine := []int64{}
	for rows.Next() {
		var id, branch int64
		var quiz *TrainingQuiz
		if err := rows.Scan(&id, &branch, &quiz); err != nil {
			rows.Close()
			return nil, err
		}
		mine = append(mine, id)
		if quiz != nil {
			for _, x := range quiz.Questions {
				out = append(out, bankQuestion{Key: quizKey(x.ID), Merchant: merchant, Branch: branch, Manual: id, Source: "quiz", Q: x})
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	bank, err := bankQuestions(ctx, a.DB, `deleted_at IS NULL AND status = 'live' AND merchant_id = $2
		AND (manual_id = ANY($1) OR manual_id IS NULL)`, mine, merchant)
	if err != nil {
		return nil, err
	}
	return append(out, bank...), nil
}

// drawPaper draws a person's paper (§7.4).
func drawPaper(pool []bankQuestion, scope []ExamScope, all bool, want int, asked map[string]bool, r *rand.Rand) []examPaperQ {
	rank := func(q bankQuestion) int {
		n := 0
		if asked[q.Key] {
			n += 2
		}
		if !q.ExamOnly {
			n++
		}
		return n
	}
	// a group's questions at random, those to ask first first
	order := func(qs []bankQuestion) []bankQuestion {
		qs = slices.Clone(qs)
		r.Shuffle(len(qs), func(i, j int) { qs[i], qs[j] = qs[j], qs[i] })
		slices.SortStableFunc(qs, func(x, y bankQuestion) int { return rank(x) - rank(y) })
		return qs
	}
	taken := map[string]bool{}
	var got []bankQuestion
	take := func(qs []bankQuestion, n int) {
		for _, q := range qs {
			if n == 0 {
				return
			}
			if !taken[q.Key] {
				taken[q.Key] = true
				got = append(got, q)
				n--
			}
		}
	}
	var rest []bankQuestion
	if all {
		take(order(pool), want)
	} else {
		for _, sc := range scope {
			var qs []bankQuestion
			for _, q := range pool {
				if q.Manual == sc.Manual {
					qs = append(qs, q)
				}
			}
			take(order(qs), sc.N)
			rest = append(rest, qs...)
		}
		// a manual short of questions: the others make up the number
		if len(got) < want {
			take(order(rest), want-len(got))
		}
	}
	r.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
	out := make([]examPaperQ, 0, len(got))
	for _, q := range got {
		p := examPaperQ{Key: q.Key, Branch: q.Branch, Manual: q.Manual, Kind: q.Q.Kind, Text: q.Q.Text, Picture: q.Q.Picture,
			Options: slices.Clone(q.Q.Options), Answer: slices.Clone(q.Q.Answer), Explain: q.Q.Explain, Step: q.Q.Step, ExamOnly: q.ExamOnly}
		if p.Options == nil {
			p.Options = []string{}
		}
		// the options shuffled; yes or no stays as it is
		if q.Q.Kind != "yesno" && len(p.Options) > 1 {
			perm := r.Perm(len(p.Options))
			p.Order = perm
			for i, k := range perm {
				p.Options[i] = q.Q.Options[k]
			}
			p.Answer = []int{}
			for i, k := range perm {
				if slices.Contains(q.Q.Answer, k) {
					p.Answer = append(p.Answer, i)
				}
			}
		}
		slices.Sort(p.Answer)
		out = append(out, p)
	}
	return out
}

// StartExam begins a try (§7.2): it uses one of the round's tries. A try
// begun and not handed in is gone on with instead.
func (a *App) StartExam(ctx context.Context, u *User, examID int64, lang string) (*ExamTryView, error) {
	return a.StartExamOn(ctx, u, examID, lang, "")
}

// StartExamOn starts (or goes back to) a try on a phone (§10: one at a time).
func (a *App) StartExamOn(ctx context.Context, u *User, examID int64, lang, device string) (*ExamTryView, error) {
	device = phoneID(device)
	if err := a.finishLateTries(ctx, u.ID); err != nil {
		return nil, err
	}
	var e struct {
		merchant                       int64
		scope                          []ExamScope
		all                            bool
		questions, minutes, pass, left int
		round                          int
		status                         string
		active, passed                 bool
	}
	var tryID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var scope []byte
		if err := tx.QueryRow(ctx, `SELECT e.merchant_id, e.scope, e.all_bank, e.questions, e.minutes, e.pass, e.status,
				t.active, t.passed_at IS NOT NULL, t.tries_left, t.round
			FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id
			WHERE t.exam_id = $1 AND t.user_id = $2 AND e.deleted_at IS NULL FOR UPDATE OF t`, examID, u.ID).
			Scan(&e.merchant, &scope, &e.all, &e.questions, &e.minutes, &e.pass, &e.status, &e.active, &e.passed, &e.left, &e.round); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		_ = json.Unmarshal(scope, &e.scope)
		if err := tx.QueryRow(ctx, `SELECT id FROM training_exam_tries WHERE exam_id=$1 AND user_id=$2 AND submitted_at IS NULL ORDER BY id LIMIT 1`,
			examID, u.ID).Scan(&tryID); err == nil {
			return nil
		} else if !isNoRows(err) {
			return err
		}
		switch {
		case e.passed:
			return errExamPassed
		case e.status != "live" || !e.active:
			return errExamNotLive
		case e.left <= 0:
			return errExamNoTries
		}
		pool, err := a.examPool(ctx, u, e.merchant)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT q->>'key' FROM training_exam_tries x, jsonb_array_elements(x.paper) q WHERE x.exam_id=$1 AND x.user_id=$2`,
			examID, u.ID)
		if err != nil {
			return err
		}
		keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		asked := map[string]bool{}
		for _, k := range keys {
			asked[k] = true
		}
		paper := drawPaper(pool, e.scope, e.all, e.questions, asked, rand.New(rand.NewPCG(rand.Uint64(), uint64(time.Now().UnixNano()))))
		if len(paper) == 0 {
			return errExamEmpty
		}
		raw, _ := json.Marshal(paper)
		if err := tx.QueryRow(ctx, `INSERT INTO training_exam_tries (exam_id, user_id, round, deadline, paper, pass, total, device)
			VALUES ($1, $2, $3, CASE WHEN $4::int > 0 THEN now() + make_interval(mins => $4::int) END, $5, $6, $7, $8) RETURNING id`,
			examID, u.ID, e.round, e.minutes, raw, e.pass, len(paper), device).Scan(&tryID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE training_exam_takers SET tries_left = tries_left - 1 WHERE exam_id=$1 AND user_id=$2`, examID, u.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.ExamTryOn(ctx, u, tryID, lang, device)
}

// ---- a try, as the phone shows it ----

// ExamTryQ is a question of a try. Before it is handed in the phone gets no
// answer; after, the answer, why and the step to read, as the exam says.
type ExamTryQ struct {
	Key       string   `json:"key"`
	Kind      string   `json:"kind"`
	Text      string   `json:"text"`
	Picture   int64    `json:"picture,omitempty"`
	Options   []string `json:"options"`
	Manual    int64    `json:"manual,omitempty"`
	Answer    []int    `json:"answer,omitempty"`
	Right     *bool    `json:"right,omitempty"`
	Explain   string   `json:"explain,omitempty"`
	Step      int64    `json:"step,omitempty"`
	StepN     int      `json:"step_n,omitempty"`
	StepTitle string   `json:"step_title,omitempty"`
}

// ExamTryView is a try: the paper, what was picked, the time; after it is
// handed in, the score and (as the exam says) what was wrong.
type ExamTryView struct {
	ID          int64                      `json:"id"`
	Exam        int64                      `json:"exam"`
	Title       string                     `json:"title"`
	Round       int                        `json:"round"`
	Questions   []ExamTryQ                 `json:"questions"`
	Picked      map[string][]int           `json:"picked"`
	Marked      []string                   `json:"marked"`
	StartedAt   time.Time                  `json:"started_at"`
	Deadline    *time.Time                 `json:"deadline"`
	Now         time.Time                  `json:"now"` // the server's clock: the phone's may be off
	Pass        int                        `json:"pass"`
	Total       int                        `json:"total"`
	Hopeless    bool                       `json:"hopeless"`
	Done        bool                       `json:"done"`
	SubmittedAt *time.Time                 `json:"submitted_at"`
	Seconds     int                        `json:"seconds"`
	Score       *int                       `json:"score"`
	Rights      *int                       `json:"rights"`
	Passed      *bool                      `json:"passed"`
	Review      string                     `json:"review"`
	Left        int                        `json:"left"`    // tries left this round
	Waiting     bool                       `json:"waiting"` // none: the next round tomorrow
	Leaves      int                        `json:"leaves"`  // left the page (§10)
	ValidTo     *string                    `json:"valid_to"`
	PassedAt    *time.Time                 `json:"passed_at"`
	Name        string                     `json:"name"`
	Store       string                     `json:"store"`
	Tr          map[string]string          `json:"tr"`
	Files       map[int64]TrainingFileInfo `json:"files"`
	Watermark   string                     `json:"watermark"`
}

type examTryRow struct {
	ExamTryView
	user, merchant, branch, examBranch int64
	paper                              []examPaperQ
	examOnly                           map[string]bool
	device                             string
	savedAt                            *time.Time
}

// phoneID is the id a phone made up for itself, kept short.
func phoneID(s string) string {
	if r := []rune(s); len(r) > 64 {
		return string(r[:64])
	}
	return s
}

// otherPhone: the try is being taken on another phone that was busy lately.
func (r *examTryRow) otherPhone(device string) bool {
	if device == "" || r.device == "" || device == r.device || r.SubmittedAt != nil {
		return false
	}
	last := r.StartedAt
	if r.savedAt != nil && r.savedAt.After(last) {
		last = *r.savedAt
	}
	return time.Since(last) < examPhoneQuiet
}

func (a *App) loadTry(ctx context.Context, q Querier, id int64, lock bool) (*examTryRow, error) {
	sql := `SELECT x.id, x.exam_id, x.user_id, x.round, x.started_at, x.deadline, x.submitted_at, x.paper, x.picked, x.marked,
			x.hopeless_at IS NOT NULL, x.pass, x.total, x.rights, x.score, x.passed,
			e.title, e.branch_id, e.review, e.merchant_id, t.tries_left, t.passed_at, to_char(t.valid_to, 'YYYY-MM-DD'), t.branch_id, b.name,
			coalesce(nullif(u.display_name, ''), u.username),
			t.tries_left = 0 AND t.passed_at IS NULL AND e.status = 'live', x.leaves, x.device, x.saved_at
		FROM training_exam_tries x JOIN training_exams e ON e.id = x.exam_id
		JOIN training_exam_takers t ON t.exam_id = x.exam_id AND t.user_id = x.user_id
		JOIN branches b ON b.id = t.branch_id JOIN users u ON u.id = x.user_id
		WHERE x.id = $1`
	if lock {
		sql += ` FOR UPDATE OF x`
	}
	r := &examTryRow{}
	v := &r.ExamTryView
	var paper, picked, marked []byte
	if err := q.QueryRow(ctx, sql, id).Scan(&v.ID, &v.Exam, &r.user, &v.Round, &v.StartedAt, &v.Deadline, &v.SubmittedAt, &paper, &picked, &marked,
		&v.Hopeless, &v.Pass, &v.Total, &v.Rights, &v.Score, &v.Passed,
		&v.Title, &r.examBranch, &v.Review, &r.merchant, &v.Left, &v.PassedAt, &v.ValidTo, &r.branch, &v.Store, &v.Name, &v.Waiting, &v.Leaves, &r.device, &r.savedAt); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	_ = json.Unmarshal(paper, &r.paper)
	v.Picked = map[string][]int{}
	_ = json.Unmarshal(picked, &v.Picked)
	v.Marked = []string{}
	_ = json.Unmarshal(marked, &v.Marked)
	v.Done = v.SubmittedAt != nil
	if v.Done {
		v.Seconds = int(v.SubmittedAt.Sub(v.StartedAt).Seconds())
	}
	return r, nil
}

// late says the try's time ran out (and the grace after it).
func (r *examTryRow) late(now time.Time) bool {
	return r.SubmittedAt == nil && r.Deadline != nil && now.After(r.Deadline.Add(examGrace))
}

// ExamTry is the person's own try. One whose time ran out is handed in first.
func (a *App) ExamTry(ctx context.Context, u *User, id int64, lang string) (*ExamTryView, error) {
	return a.ExamTryOn(ctx, u, id, lang, "")
}

// ExamTryOn is the try as a phone opens it: one phone at a time (§10); a
// phone that opens it after the other kept quiet takes it over.
func (a *App) ExamTryOn(ctx context.Context, u *User, id int64, lang, device string) (*ExamTryView, error) {
	device = phoneID(device)
	r, err := a.loadTry(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if r.user != u.ID {
		return nil, ErrNotFound
	}
	if r.otherPhone(device) {
		return nil, errExamPhone
	}
	if device != "" && device != r.device && r.SubmittedAt == nil {
		// Taken over only from the phone it was on when read: a third phone
		// that got in between keeps it (and this one is told so).
		tag, err := a.DB.Exec(ctx, `UPDATE training_exam_tries SET device=$2, saved_at=now()
			WHERE id=$1 AND submitted_at IS NULL AND coalesce(device, '') = $3`, id, device, r.device)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			if r, err = a.loadTry(ctx, a.DB, id, false); err != nil {
				return nil, err
			}
			if r.otherPhone(device) {
				return nil, errExamPhone
			}
		}
	}
	if r.late(time.Now()) {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { return a.finishTry(ctx, tx, id) }); err != nil {
			return nil, err
		}
		if r, err = a.loadTry(ctx, a.DB, id, false); err != nil {
			return nil, err
		}
	}
	return a.tryView(ctx, r, lang, trainingWatermark(u), false)
}

// tryView fills what the phone shows: the texts in the reader's language,
// the pictures; the answers once handed in (always for the store, reveal).
func (a *App) tryView(ctx context.Context, r *examTryRow, lang, watermark string, reveal bool) (*ExamTryView, error) {
	v := r.ExamTryView
	v.Now = time.Now()
	v.Watermark = watermark
	v.Tr = map[string]string{}
	v.Questions = make([]ExamTryQ, 0, len(r.paper))
	show := v.Done && (reveal || v.Review == "all")
	// the steps of the manuals asked about, as published now
	manuals := []int64{}
	for _, p := range r.paper {
		if p.Manual != 0 && !slices.Contains(manuals, p.Manual) {
			manuals = append(manuals, p.Manual)
		}
	}
	type mInfo struct {
		branch int64
		title  string
		steps  []BankStep
	}
	info := map[int64]mInfo{}
	rows, err := a.DB.Query(ctx, `SELECT id, branch_id, title,
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', s->'id', 'title', s->'title')) FROM jsonb_array_elements(published->'steps') s), '[]')
		FROM training_manuals WHERE id = ANY($1) AND deleted_at IS NULL`, manuals)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var m mInfo
		var steps []byte
		if err := rows.Scan(&id, &m.branch, &m.title, &steps); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(steps, &m.steps)
		info[id] = m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	texts := map[int64]map[trKey]string{}
	text := func(branch int64, k trKey, s string) {
		if s == "" {
			return
		}
		if texts[branch] == nil {
			texts[branch] = map[trKey]string{}
		}
		texts[branch][k] = s
	}
	text(r.examBranch, trKey{"training_exam", v.Exam, "title"}, v.Title)
	// option i of the paper is the question's order[i]: its translation's key
	optKey := map[trKey]string{}
	pics := []int64{}
	for _, p := range r.paper {
		q := ExamTryQ{Key: p.Key, Kind: p.Kind, Text: p.Text, Picture: p.Picture, Options: p.Options, Manual: p.Manual}
		id, _ := strconv.ParseInt(p.Key[1:], 10, 64)
		entity, option := "training_bank", "training_bank_option"
		if p.Key[0] == 'q' {
			entity, option = "training_quiz", "training_option"
		}
		text(p.Branch, trKey{entity, id, "text"}, p.Text)
		for i, o := range p.Options {
			k := i
			if p.Order != nil {
				k = p.Order[i]
			}
			tk := trKey{option, id<<8 + int64(k), "text"}
			text(p.Branch, tk, o)
			optKey[tk] = p.Key + ".o" + strconv.Itoa(i)
		}
		if m, ok := info[p.Manual]; ok {
			text(m.branch, trKey{"training", p.Manual, "title"}, m.title)
		}
		if show {
			right := rightAnswer(TrainingQuestion{Answer: p.Answer}, v.Picked[p.Key])
			q.Answer, q.Right, q.Explain = p.Answer, &right, p.Explain
			text(p.Branch, trKey{entity, id, "explain"}, p.Explain)
			if m, ok := info[p.Manual]; ok && p.Step != 0 {
				if i := slices.IndexFunc(m.steps, func(st BankStep) bool { return st.ID == p.Step }); i >= 0 {
					q.Step, q.StepN, q.StepTitle = p.Step, i+1, m.steps[i].Title
					text(m.branch, trKey{"training_step", p.Step, "title"}, m.steps[i].Title)
				}
			}
		}
		if p.Picture != 0 {
			pics = append(pics, p.Picture)
		}
		v.Questions = append(v.Questions, q)
	}
	for branch, t := range texts {
		tr, err := a.trainingTexts(ctx, branch, lang, t)
		if err != nil {
			return nil, err
		}
		for k, s := range tr {
			id := strconv.FormatInt(k.id, 10)
			switch k.entity {
			case "training_exam":
				v.Tr["title"] = s
			case "training":
				v.Tr["m"+id] = s
			case "training_step":
				v.Tr["s"+id] = s
			case "training_quiz", "training_bank":
				key := "q" + id
				if k.entity == "training_bank" {
					key = "b" + id
				}
				if k.field == "explain" {
					key += ".x"
				}
				v.Tr[key] = s
			case "training_option", "training_bank_option":
				if key, ok := optKey[k]; ok {
					v.Tr[key] = s
				}
			}
		}
	}
	if v.Files, err = a.trainingFileInfos(ctx, a.DB, r.merchant, pics); err != nil {
		return nil, err
	}
	if !v.Done {
		v.Score, v.Rights, v.Passed = nil, nil, nil
	}
	return &v, nil
}

// ---- answering ----

// ExamAnswers is what the phone saves as the person goes: every answer so
// far and the questions marked to look at again.
type ExamAnswers struct {
	Picked map[string][]int `json:"picked"`
	Marked []string         `json:"marked"`
	Device string           `json:"device" binding:"max=64"` // the phone (§10)
	Leaves int              `json:"leaves"`                  // left the page so far (§10)
}

// ExamSaved says the answers were saved, and whether the person can still
// pass (§7.1 "不可能及格时").
type ExamSaved struct {
	SavedAt  time.Time        `json:"saved_at"`
	Hopeless bool             `json:"hopeless"`
	Picked   map[string][]int `json:"picked"` // as kept: once hopeless, the answers given stay
}

// SaveExamAnswers keeps the answers of a try not handed in. Once too many are
// wrong to pass, the person is told once and the answers given so far stay
// as they are: changing them after would tell which one was wrong.
func (a *App) SaveExamAnswers(ctx context.Context, u *User, id int64, in ExamAnswers) (*ExamSaved, error) {
	out := &ExamSaved{}
	timeUp := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := a.loadTry(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if r.user != u.ID {
			return ErrNotFound
		}
		if r.SubmittedAt != nil {
			return errExamHandedIn
		}
		if r.late(time.Now()) {
			timeUp = true
			return a.finishTry(ctx, tx, id)
		}
		if r.otherPhone(in.Device) {
			return errExamPhone
		}
		picked := map[string][]int{}
		for _, p := range r.paper {
			got, ok := in.Picked[p.Key]
			if !ok || len(got) == 0 {
				continue
			}
			n := len(p.Options)
			if p.Kind == "yesno" {
				n = 2
			}
			got = slices.Compact(slices.Sorted(slices.Values(got)))
			if got[0] < 0 || got[len(got)-1] >= n {
				return ErrValidation("no such option")
			}
			if p.Kind != "many" && len(got) > 1 {
				return ErrValidation("one answer")
			}
			picked[p.Key] = got
		}
		if r.Hopeless {
			for k, was := range r.Picked {
				picked[k] = was
			}
		}
		wrong := 0
		for _, p := range r.paper {
			if got, ok := picked[p.Key]; ok && !rightAnswer(TrainingQuestion{Answer: p.Answer}, got) {
				wrong++
			}
		}
		hopeless := r.Hopeless || examScore(r.Total-wrong, r.Total) < r.Pass
		marked := []string{}
		for _, k := range in.Marked {
			if slices.ContainsFunc(r.paper, func(p examPaperQ) bool { return p.Key == k }) && !slices.Contains(marked, k) {
				marked = append(marked, k)
			}
		}
		pj, _ := json.Marshal(picked)
		mj, _ := json.Marshal(marked)
		leaves := min(max(in.Leaves, 0), 1000)
		if err := tx.QueryRow(ctx, `UPDATE training_exam_tries SET picked=$2, marked=$3, saved_at=now(),
				hopeless_at = CASE WHEN $4 THEN coalesce(hopeless_at, now()) END,
				device = coalesce(nullif($5, ''), device), leaves = GREATEST(leaves, $6) WHERE id=$1 RETURNING saved_at`,
			id, pj, mj, hopeless, in.Device, leaves).Scan(&out.SavedAt); err != nil {
			return err
		}
		out.Hopeless, out.Picked = hopeless, picked
		return nil
	})
	if err != nil {
		return nil, err
	}
	if timeUp {
		return nil, errExamTimeUp
	}
	return out, nil
}

// SubmitExam hands a try in (§7.2): marked at once, the score shown. A try
// handed in already is shown as it is.
// It is handed in from the phone the try is on: a phone it was taken over
// from is told so (checked with the try locked, so a takeover can't slip in).
func (a *App) SubmitExam(ctx context.Context, u *User, id int64, lang, device string) (*ExamTryView, error) {
	device = phoneID(device)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := a.loadTry(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if r.user != u.ID {
			return ErrNotFound
		}
		if r.SubmittedAt != nil {
			return nil
		}
		if !r.late(time.Now()) && r.otherPhone(device) {
			return errExamPhone
		}
		return a.finishTry(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return a.ExamTry(ctx, u, id, lang)
}

// finishTry marks a try (§7.4): each question the same share, a question of
// several answers right only with all of them, one not answered wrong. Handed
// in after the time ran out, it is handed in at the deadline. A pass is the
// person's certificate (valid so many months); a wrong answer goes in their
// wrong book (not a question asked in exams only); a round all failed tells
// the managers.
func (a *App) finishTry(ctx context.Context, tx pgx.Tx, id int64) error {
	r, err := a.loadTry(ctx, tx, id, true)
	if err != nil || r.SubmittedAt != nil {
		return err
	}
	now := time.Now()
	at := now
	if r.Deadline != nil && now.After(r.Deadline.Add(examGrace)) {
		at = *r.Deadline
	}
	rights := 0
	for _, p := range r.paper {
		if got, ok := r.Picked[p.Key]; ok && rightAnswer(TrainingQuestion{Answer: p.Answer}, got) {
			rights++
		}
	}
	score := examScore(rights, r.Total)
	passed := score >= r.Pass
	if _, err := tx.Exec(ctx, `UPDATE training_exam_tries SET submitted_at=$2, rights=$3, score=$4, passed=$5 WHERE id=$1`,
		id, at, rights, score, passed); err != nil {
		return err
	}
	var tz string
	var clear int
	if err := tx.QueryRow(ctx, `UPDATE training_exam_takers t SET best = GREATEST(t.best, $3),
			passed_at = CASE WHEN $4 THEN coalesce(t.passed_at, $5) ELSE t.passed_at END,
			valid_to = CASE WHEN NOT $4 OR t.passed_at IS NOT NULL THEN t.valid_to WHEN e.valid_months IS NULL THEN NULL
				ELSE (($5::timestamptz AT TIME ZONE b.timezone)::date + make_interval(months => e.valid_months))::date END,
			kept_at = CASE WHEN $4 THEN NULL ELSE t.kept_at END, kept_to = CASE WHEN $4 THEN NULL ELSE t.kept_to END,
			kept_best = CASE WHEN $4 THEN NULL ELSE t.kept_best END
		FROM training_exams e, branches b, merchants m
		WHERE t.exam_id = $1 AND t.user_id = $2 AND e.id = t.exam_id AND b.id = t.branch_id AND m.id = e.merchant_id
		RETURNING b.timezone, m.training_wrong_clear`, r.Exam, r.user, score, passed, at).Scan(&tz, &clear); err != nil {
		return err
	}
	if clear == 0 {
		clear = wrongClearDefault
	}
	day := practiceDay(at, tz)
	// the store's counts in the order of the questions' keys: people
	// handing in at once take the rows in one order, not each their paper's
	// (review 5b80f72 B17a-4)
	paper := slices.Clone(r.paper)
	slices.SortFunc(paper, func(x, y examPaperQ) int { return strings.Compare(x.Key, y.Key) })
	for _, p := range paper {
		got, answered := r.Picked[p.Key]
		right := answered && rightAnswer(TrainingQuestion{Answer: p.Answer}, got)
		n := 0
		if right {
			n = 1
		}
		if _, err := tx.Exec(ctx, `INSERT INTO training_question_stats (merchant_id, qkey, day, tries, rights) VALUES ($1, $2, $3, 1, $4)
			ON CONFLICT (merchant_id, qkey, day) DO UPDATE SET tries = training_question_stats.tries + 1,
				rights = training_question_stats.rights + EXCLUDED.rights`, r.merchant, p.Key, day, n); err != nil {
			return err
		}
		// one left blank is wrong in the score, and in the wrong book too
		// (§6.3; review 5b80f72 B17a-15)
		if !p.ExamOnly {
			if err := bookAnswer(ctx, tx, r.user, r.merchant, p.Key, right, at, clear); err != nil {
				return err
			}
		}
	}
	if !passed && r.Left == 0 {
		return a.tellExamFailed(ctx, tx, r.Exam, r.user)
	}
	return nil
}

// bookAnswer counts an answer in the person's record of a question: right,
// one more in a row (out of the wrong book at clear); wrong, in the book
// (§6.3). It says false when a later answer was taken already.
func bookAnswer(ctx context.Context, tx pgx.Tx, userID, merchant int64, key string, right bool, at time.Time, clear int) error {
	_, err := tx.Exec(ctx, `INSERT INTO training_person_questions AS p (user_id, merchant_id, qkey, answered, rights, last_right,
			last_at, in_book, misses, streak, wrong_at)
		VALUES ($1, $2, $3, 1, CASE WHEN $4 THEN 1 ELSE 0 END, $4, $5, NOT $4, CASE WHEN $4 THEN 0 ELSE 1 END, 0,
			CASE WHEN $4 THEN NULL ELSE $5::timestamptz END)
		ON CONFLICT (user_id, qkey) DO UPDATE SET merchant_id = EXCLUDED.merchant_id, answered = p.answered + 1,
			rights = p.rights + EXCLUDED.rights, last_right = $4, last_at = $5,
			in_book = CASE WHEN NOT $4 THEN true WHEN p.in_book AND p.streak + 1 >= $6 THEN false ELSE p.in_book END,
			streak = CASE WHEN NOT $4 OR NOT p.in_book OR p.streak + 1 >= $6 THEN 0 ELSE p.streak + 1 END,
			misses = p.misses + EXCLUDED.misses, wrong_at = coalesce(EXCLUDED.wrong_at, p.wrong_at)
		WHERE p.last_at IS NULL OR p.last_at < $5`, userID, merchant, key, right, at, clear)
	return err
}

// finishLateTries hands in the tries whose time ran out: a person's (user)
// or everyone's (0).
func (a *App) finishLateTries(ctx context.Context, user int64) error {
	rows, err := a.DB.Query(ctx, `SELECT id FROM training_exam_tries WHERE submitted_at IS NULL AND deadline < now() - $1::interval
		AND ($2 = 0 OR user_id = $2) ORDER BY deadline LIMIT $3`, examGrace.String(), user, examLateMax)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := a.inTx(ctx, func(tx pgx.Tx) error { return a.finishTry(ctx, tx, id) }); err != nil {
			return err
		}
	}
	return nil
}

// ---- the person's exams (§7.2, §9) ----

// ExamLearn is a manual an exam asks about that the person still has to learn.
type ExamLearn struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// ExamTryRow is a try in a list.
type ExamTryRow struct {
	ID          int64      `json:"id"`
	Round       int        `json:"round"`
	StartedAt   time.Time  `json:"started_at"`
	SubmittedAt *time.Time `json:"submitted_at"`
	Seconds     int        `json:"seconds"`
	Total       int        `json:"total"`
	Rights      *int       `json:"rights"`
	Score       *int       `json:"score"`
	Passed      *bool      `json:"passed"`
	Leaves      int        `json:"leaves"` // left the exam page (§10)
}

// MyExam is an exam the person takes or took.
type MyExam struct {
	ID        int64        `json:"id"`
	Title     string       `json:"title"`
	TitleTr   string       `json:"title_tr,omitempty"`
	Store     string       `json:"store"`
	Questions int          `json:"questions"`
	Minutes   int          `json:"minutes"`
	Pass      int          `json:"pass"`
	Tries     int          `json:"tries"` // a round
	Review    string       `json:"review"`
	Status    string       `json:"status"`
	Active    bool         `json:"active"`
	Round     int          `json:"round"`
	Left      int          `json:"left"`
	DueOn     *string      `json:"due_on"`
	Overdue   bool         `json:"overdue"`
	DueSoon   bool         `json:"due_soon"` // within three days of the store's today
	Best      *int         `json:"best"`
	PassedAt  *time.Time   `json:"passed_at"`
	ValidTo   *string      `json:"valid_to"`
	Expired   bool         `json:"expired"`
	Open      *int64       `json:"open"`    // a try begun, not handed in
	Waiting   bool         `json:"waiting"` // the round's tries all used: the next round tomorrow
	Learn     []ExamLearn  `json:"learn"`   // learn these first (§7.1), a nudge
	Renew     bool         `json:"renew"`   // asked again: the pass runs out soon (§7.3)
	Scope     []ExamScope  `json:"scope"`   // for a mock exam (§6.5)
	AllBank   bool         `json:"all_bank"`
	History   []ExamTryRow `json:"history"`
}

// ExamCert is a certificate (§7.2 ⑥).
type ExamCert struct {
	Exam     int64     `json:"exam"`
	Title    string    `json:"title"`
	TitleTr  string    `json:"title_tr,omitempty"`
	Name     string    `json:"name"`
	Store    string    `json:"store"`
	Score    int       `json:"score"`
	PassedAt time.Time `json:"passed_at"`
	ValidTo  *string   `json:"valid_to"`
	Expired  bool      `json:"expired"`
	Renewing bool      `json:"renewing"` // asked again before it runs out
}

// MyExamList is the "考试" part of the person's learning.
type MyExamList struct {
	Pending []MyExam   `json:"pending"`
	Done    []MyExam   `json:"done"`
	Certs   []ExamCert `json:"certs"`
}

// MyExams lists the person's exams: those to take, those taken, the
// certificates.
func (a *App) MyExams(ctx context.Context, u *User, lang string) (*MyExamList, error) {
	if err := a.syncExamsFor(ctx, u); err != nil {
		return nil, err
	}
	out := &MyExamList{Pending: []MyExam{}, Done: []MyExam{}, Certs: []ExamCert{}}
	rows, err := a.DB.Query(ctx, `SELECT e.id, e.branch_id, e.title, b.name, e.questions, e.minutes, e.pass, e.tries, e.review, e.status, t.active,
			t.round, t.tries_left, to_char(t.due_on, 'YYYY-MM-DD'), coalesce(t.due_on < (now() AT TIME ZONE b.timezone)::date, false),
			coalesce(t.due_on <= (now() AT TIME ZONE b.timezone)::date + 3, false), t.best, t.passed_at, to_char(t.valid_to, 'YYYY-MM-DD'),
			coalesce(t.valid_to < (now() AT TIME ZONE b.timezone)::date, false),
			(SELECT x.id FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id AND x.submitted_at IS NULL ORDER BY x.id LIMIT 1),
			e.learn_first, e.scope, e.all_bank, coalesce(nullif(u.display_name, ''), u.username),
			t.kept_at, t.kept_best, to_char(t.kept_to, 'YYYY-MM-DD'), coalesce(t.kept_to < (now() AT TIME ZONE b.timezone)::date, false)
		FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id JOIN branches b ON b.id = t.branch_id JOIN users u ON u.id = t.user_id
		WHERE t.user_id = $1 AND e.deleted_at IS NULL AND e.status <> 'draft'
		ORDER BY t.due_on NULLS LAST, e.published_at DESC, e.id DESC`, u.ID)
	if err != nil {
		return nil, err
	}
	type row struct {
		MyExam
		branch   int64
		learn    bool
		name     string
		pending  bool
		keptAt   *time.Time
		keptBest *int
		keptTo   *string
		keptGone bool
	}
	var list []row
	for rows.Next() {
		var x row
		var scope []byte
		if err := rows.Scan(&x.ID, &x.branch, &x.Title, &x.Store, &x.Questions, &x.Minutes, &x.Pass, &x.Tries, &x.Review, &x.Status, &x.Active,
			&x.Round, &x.Left, &x.DueOn, &x.Overdue, &x.DueSoon, &x.Best, &x.PassedAt, &x.ValidTo, &x.Expired, &x.Open,
			&x.learn, &scope, &x.AllBank, &x.name, &x.keptAt, &x.keptBest, &x.keptTo, &x.keptGone); err != nil {
			rows.Close()
			return nil, err
		}
		x.Scope = []ExamScope{}
		_ = json.Unmarshal(scope, &x.Scope)
		x.Renew = x.keptAt != nil
		x.Learn, x.History = []ExamLearn{}, []ExamTryRow{}
		x.pending = x.Active && x.Status == "live" && x.PassedAt == nil
		x.Waiting = x.pending && x.Left == 0 && x.Open == nil
		if !x.pending || x.PassedAt != nil {
			x.Overdue, x.DueSoon = false, false
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i, x := range list {
		ids[i] = x.ID
	}
	// the tries handed in
	rows, err = a.DB.Query(ctx, `SELECT exam_id, id, round, started_at, submitted_at, total, rights, score, passed, leaves FROM training_exam_tries
		WHERE user_id = $1 AND exam_id = ANY($2) AND submitted_at IS NOT NULL ORDER BY started_at DESC`, u.ID, ids)
	if err != nil {
		return nil, err
	}
	history := map[int64][]ExamTryRow{}
	for rows.Next() {
		var exam int64
		var t ExamTryRow
		if err := rows.Scan(&exam, &t.ID, &t.Round, &t.StartedAt, &t.SubmittedAt, &t.Total, &t.Rights, &t.Score, &t.Passed, &t.Leaves); err != nil {
			rows.Close()
			return nil, err
		}
		t.Seconds = int(t.SubmittedAt.Sub(t.StartedAt).Seconds())
		history[exam] = append(history[exam], t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the musts not learned yet among the manuals an exam asks about
	rows, err = a.DB.Query(ctx, `SELECT x.manual_id, m.title FROM training_assignments x JOIN training_manuals m ON m.id = x.manual_id
		WHERE x.user_id = $1 AND m.status = 'published' AND m.deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM training_progress p WHERE p.user_id = x.user_id AND p.manual_id = x.manual_id AND p.done_at IS NOT NULL)
		ORDER BY x.due_on NULLS LAST, m.id`, u.ID)
	if err != nil {
		return nil, err
	}
	musts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExamLearn, error) {
		var l ExamLearn
		return l, r.Scan(&l.ID, &l.Title)
	})
	if err != nil {
		return nil, err
	}
	// the titles in the person's language
	texts := map[int64]map[trKey]string{}
	for _, x := range list {
		if texts[x.branch] == nil {
			texts[x.branch] = map[trKey]string{}
		}
		texts[x.branch][trKey{"training_exam", x.ID, "title"}] = x.Title
	}
	trs := map[int64]string{}
	for branch, t := range texts {
		tr, err := a.trainingTexts(ctx, branch, lang, t)
		if err != nil {
			return nil, err
		}
		for k, s := range tr {
			trs[k.id] = s
		}
	}
	for _, x := range list {
		x.TitleTr = trs[x.ID]
		if h := history[x.ID]; h != nil {
			x.History = h
		}
		if x.learn && x.pending {
			for _, m := range musts {
				if x.AllBank || slices.ContainsFunc(x.Scope, func(s ExamScope) bool { return s.Manual == m.ID }) {
					x.Learn = append(x.Learn, m)
				}
			}
		}
		if x.PassedAt != nil {
			out.Certs = append(out.Certs, ExamCert{Exam: x.ID, Title: x.Title, TitleTr: x.TitleTr, Name: x.name, Store: x.Store,
				Score: *x.Best, PassedAt: *x.PassedAt, ValidTo: x.ValidTo, Expired: x.Expired})
		} else if x.keptAt != nil && x.keptBest != nil {
			// asked again before the pass runs out: the pass held so far
			out.Certs = append(out.Certs, ExamCert{Exam: x.ID, Title: x.Title, TitleTr: x.TitleTr, Name: x.name, Store: x.Store,
				Score: *x.keptBest, PassedAt: *x.keptAt, ValidTo: x.keptTo, Expired: x.keptGone, Renewing: true})
		}
		switch {
		case x.pending:
			out.Pending = append(out.Pending, x.MyExam)
		case len(x.History) > 0 || x.PassedAt != nil:
			out.Done = append(out.Done, x.MyExam)
		}
	}
	return out, nil
}

// examsLeft are the person's exams to take now (not waiting for the next
// round), the first due day of them, and whether one is due within three
// days of the store's today: the number on "学习" and the line on clocking in.
func examsLeft(ctx context.Context, q Querier, userID int64) (int, *string, bool, error) {
	var n int
	var due *string
	var soon bool
	err := q.QueryRow(ctx, `SELECT count(*), to_char(min(t.due_on), 'YYYY-MM-DD'),
			coalesce(bool_or(t.due_on <= (now() AT TIME ZONE b.timezone)::date + 3), false)
		FROM training_exam_takers t JOIN training_exams e ON e.id = t.exam_id JOIN branches b ON b.id = t.branch_id
		WHERE t.user_id = $1 AND t.active AND t.passed_at IS NULL AND e.status = 'live' AND e.deleted_at IS NULL
			AND (t.tries_left > 0 OR EXISTS (SELECT 1 FROM training_exam_tries x WHERE x.exam_id = t.exam_id AND x.user_id = t.user_id
				AND x.submitted_at IS NULL))`, userID).Scan(&n, &due, &soon)
	return n, due, soon, err
}
