package app

// Training exams, the first batch (docs/TRAINING_EXAM_DESIGN.md §5, §8.3):
// the question bank. It is the quiz questions of the merchant's published
// manuals (written in the manual, read-only here) and the questions written
// in the bank itself, a manual's or of none ("其他"). Each shows how often it
// was answered over 90 days and the share right, from practice now and from
// exams later.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// the share right shows once a question was answered this often (§5.3)
	bankRateTries = 5
	bankRateDays  = 90
	// right answers in a row that take a question out of the wrong book (§6.3)
	wrongClearDefault = 2
)

// bankQuestion is a question of the bank, as practice and exams ask it.
type bankQuestion struct {
	Key      string // q<id>: a quiz question; b<id>: the bank's
	Merchant int64
	Branch   int64 // the store it was written in: its language
	Manual   int64 // its chapter; 0 for "其他"
	Source   string
	ExamOnly bool
	Draft    bool // an AI draft not taken into the bank yet (never asked)
	Q        TrainingQuestion
}

func quizKey(id int64) string { return "q" + strconv.FormatInt(id, 10) }
func bankKey(id int64) string { return "b" + strconv.FormatInt(id, 10) }

// bankChapterKey is the key of a question's chapter: m<manual>, or o<merchant>
// for the merchant's questions of no manual.
func (q bankQuestion) chapterKey() string {
	if q.Manual == 0 {
		return "o" + strconv.FormatInt(q.Merchant, 10)
	}
	return "m" + strconv.FormatInt(q.Manual, 10)
}

// poolManual is a manual whose questions are in a pool: a chapter.
type poolManual struct {
	ID, Merchant, Branch int64
	Title                string
	Steps                []TrainingStep // as published: a question points at one
}

// practicePool is what a person practises (§6.1): the quiz questions of the
// manuals they may read, the bank's questions of those manuals and those of
// no manual of the merchants they work for; none asked in exams only (Q4).
func (a *App) practicePool(ctx context.Context, u *User) ([]bankQuestion, []poolManual, error) {
	ids, err := a.readableManuals(ctx, u, nil)
	if err != nil {
		return nil, nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, merchant_id, branch_id, title, published->'quiz',
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', s->'id', 'title', s->'title')) FROM jsonb_array_elements(published->'steps') s), '[]')
		FROM training_manuals WHERE id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, nil, err
	}
	manuals := []poolManual{}
	out := []bankQuestion{}
	byManual := map[int64][]bankQuestion{}
	for rows.Next() {
		var m poolManual
		var quiz *TrainingQuiz
		if err := rows.Scan(&m.ID, &m.Merchant, &m.Branch, &m.Title, &quiz, &m.Steps); err != nil {
			rows.Close()
			return nil, nil, err
		}
		manuals = append(manuals, m)
		if quiz != nil {
			for _, x := range quiz.Questions {
				byManual[m.ID] = append(byManual[m.ID], bankQuestion{Key: quizKey(x.ID), Merchant: m.Merchant, Branch: m.Branch, Manual: m.ID,
					Source: "quiz", Q: x})
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	merchants, err := staffMerchants(ctx, a.DB, u.ID)
	if err != nil {
		return nil, nil, err
	}
	bank, err := bankQuestions(ctx, a.DB, `deleted_at IS NULL AND status = 'live' AND NOT exam_only
		AND (manual_id = ANY($1) OR (manual_id IS NULL AND merchant_id = ANY($2)))`, ids, merchants)
	if err != nil {
		return nil, nil, err
	}
	others := map[int64][]bankQuestion{}
	for _, q := range bank {
		if q.Manual == 0 {
			others[q.Merchant] = append(others[q.Merchant], q)
		} else {
			byManual[q.Manual] = append(byManual[q.Manual], q)
		}
	}
	// a chapter a manual, in the order of the manuals; "其他" last
	for _, m := range manuals {
		out = append(out, byManual[m.ID]...)
	}
	for _, id := range merchants {
		out = append(out, others[id]...)
	}
	return out, manuals, nil
}

// staffMerchants are the merchants a person works for.
func staffMerchants(ctx context.Context, q Querier, userID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT b.merchant_id FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
		WHERE r.user_id = $1 AND b.deleted_at IS NULL ORDER BY 1`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// bankQuestions reads the bank's own questions that where says ($1, $2 its arguments).
func bankQuestions(ctx context.Context, q Querier, where string, args ...any) ([]bankQuestion, error) {
	rows, err := q.Query(ctx, `SELECT id, merchant_id, branch_id, coalesce(manual_id, 0), kind, text, options, answer, coalesce(picture, 0),
			explain, coalesce(step_id, 0), exam_only, source, status = 'draft'
		FROM training_bank_questions WHERE `+where+` ORDER BY manual_id NULLS LAST, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bankQuestion{}
	for rows.Next() {
		var b bankQuestion
		var opts, answer []byte
		if err := rows.Scan(&b.Q.ID, &b.Merchant, &b.Branch, &b.Manual, &b.Q.Kind, &b.Q.Text, &opts, &answer, &b.Q.Picture,
			&b.Q.Explain, &b.Q.Step, &b.ExamOnly, &b.Source, &b.Draft); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(opts, &b.Q.Options)
		_ = json.Unmarshal(answer, &b.Q.Answer)
		if b.Q.Answer == nil {
			b.Q.Answer = []int{}
		}
		b.Key = bankKey(b.Q.ID)
		out = append(out, b)
	}
	return out, rows.Err()
}

// rightAnswer says whether the options picked are the question's answer: a
// question of several answers is right only with all of them (§5.2).
func rightAnswer(x TrainingQuestion, picked []int) bool {
	got := slices.Clone(picked)
	slices.Sort(got)
	return slices.Equal(slices.Compact(got), x.Answer)
}

// ---- the bank, in the back office ----

// BankStep is a step a question can point at.
type BankStep struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// BankChapter is a manual of the bank, or "其他" (ID 0).
type BankChapter struct {
	ID       int64      `json:"id"`
	Title    string     `json:"title"`
	Status   string     `json:"status"` // the manual's: draft, published, off
	Editable bool       `json:"editable"`
	Quiz     int        `json:"quiz"` // questions of its quiz
	Bank     int        `json:"bank"` // questions written in the bank
	Tries    int        `json:"tries"`
	Rate     *int       `json:"rate"` // the share right, once answered often enough
	Steps    []BankStep `json:"steps"`
}

// BankQuestion is a question as the bank lists it.
type BankQuestion struct {
	Key      string   `json:"key"`
	ID       int64    `json:"id"`
	Chapter  int64    `json:"chapter"`
	Source   string   `json:"source"` // quiz, hand, excel, ai
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Picture  int64    `json:"picture,omitempty"`
	Options  []string `json:"options"`
	Answer   []int    `json:"answer"`
	Explain  string   `json:"explain"`
	Step     int64    `json:"step,omitempty"`
	ExamOnly bool     `json:"exam_only"`
	Tries    int      `json:"tries"`
	Rate     *int     `json:"rate"`
	Editable bool     `json:"editable"`
	Draft    bool     `json:"draft"` // an AI draft: looked at, then taken into the bank (§5.1)
}

// TrainingBank is the "题库" tab (§5.3).
type TrainingBank struct {
	Chapters   []BankChapter              `json:"chapters"`
	Questions  []BankQuestion             `json:"questions"`
	Files      map[int64]TrainingFileInfo `json:"files"`
	WrongClear int                        `json:"wrong_clear"`
	// the person may write questions of no manual here
	Others bool `json:"others"`
	Drafts int  `json:"drafts"` // AI drafts waiting
	// the writing help (培训手册第五批): on, and the asks left today
	AI     bool `json:"ai"`
	AILeft int  `json:"ai_left"`
}

type bankStat struct{ tries, rights int }

func bankRate(s bankStat) *int {
	if s.tries < bankRateTries {
		return nil
	}
	r := s.rights * 100 / s.tries
	return &r
}

// questionStats are the merchant's questions answered over 90 days.
func questionStats(ctx context.Context, q Querier, merchant int64) (map[string]bankStat, error) {
	rows, err := q.Query(ctx, `SELECT qkey, sum(tries)::int, sum(rights)::int FROM training_question_stats
		WHERE merchant_id=$1 AND day >= current_date - $2::int GROUP BY qkey`, merchant, bankRateDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bankStat{}
	for rows.Next() {
		var k string
		var s bankStat
		if err := rows.Scan(&k, &s.tries, &s.rights); err != nil {
			return nil, err
		}
		out[k] = s
	}
	return out, rows.Err()
}

// TrainingBankOf is the store's question bank: the chapters of the manuals the
// person manages (as the library lists them) and "其他".
func (a *App) TrainingBankOf(ctx context.Context, u *User, branchID int64) (*TrainingBank, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if len(s.manage) == 0 {
		return nil, errForbiddenTraining
	}
	stats, err := questionStats(ctx, a.DB, s.merchant)
	if err != nil {
		return nil, err
	}
	out := &TrainingBank{Chapters: []BankChapter{}, Questions: []BankQuestion{}, Others: slices.Contains(s.manage, branchID)}
	if err := a.DB.QueryRow(ctx, `SELECT training_wrong_clear FROM merchants WHERE id=$1`, s.merchant).Scan(&out.WrongClear); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.title, m.status, m.all_branches,
			coalesce((SELECT array_agg(branch_id) FROM training_manual_branches mb WHERE mb.manual_id = m.id), '{}'),
			coalesce(m.published, m.draft)
		FROM training_manuals m
		WHERE m.merchant_id = $1 AND m.deleted_at IS NULL
			AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = ANY($2)))
		ORDER BY m.id`, s.merchant, s.manage)
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	pics := []int64{}
	for rows.Next() {
		var c BankChapter
		var all bool
		var branches []int64
		var raw []byte
		if err := rows.Scan(&c.ID, &c.Title, &c.Status, &all, &branches, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var doc trainingDoc
		_ = json.Unmarshal(raw, &doc)
		c.Editable = s.manages(branches, all)
		c.Steps = []BankStep{}
		for _, st := range doc.Steps {
			c.Steps = append(c.Steps, BankStep{ID: st.ID, Title: st.Title})
		}
		// the quiz staff are asked: the published one
		if c.Status != "draft" && doc.Quiz != nil {
			for _, x := range doc.Quiz.Questions {
				k := quizKey(x.ID)
				out.Questions = append(out.Questions, bankQuestionOut(k, c.ID, "quiz", x, false, stats[k], false))
				if x.Picture != 0 {
					pics = append(pics, x.Picture)
				}
				c.Quiz++
			}
		}
		at[c.ID] = len(out.Chapters)
		out.Chapters = append(out.Chapters, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	others := BankChapter{Status: "published", Editable: out.Others, Steps: []BankStep{}}
	ids := make([]int64, 0, len(at))
	for id := range at {
		ids = append(ids, id)
	}
	bank, err := bankQuestions(ctx, a.DB, `merchant_id = $1 AND deleted_at IS NULL
		AND (manual_id IS NULL OR manual_id = ANY($2))`, s.merchant, ids)
	if err != nil {
		return nil, err
	}
	for _, b := range bank {
		c := &others
		if b.Manual != 0 {
			c = &out.Chapters[at[b.Manual]]
		}
		if b.Draft {
			out.Drafts++
		} else {
			c.Bank++
		}
		x := bankQuestionOut(b.Key, b.Manual, b.Source, b.Q, b.ExamOnly, stats[b.Key], c.Editable)
		x.Draft = b.Draft
		out.Questions = append(out.Questions, x)
		if b.Q.Picture != 0 {
			pics = append(pics, b.Q.Picture)
		}
	}
	out.Chapters = append(out.Chapters, others)
	if p, err := a.trainingPlatform(ctx); err != nil {
		return nil, err
	} else if out.AI = trainingAIModel(p) != ""; out.AI {
		if err := a.DB.QueryRow(ctx, `SELECT $3 - coalesce((SELECT n FROM training_ai_uses WHERE merchant_id=$1 AND day=`+trainingAIDay+`), 0)`,
			s.merchant, branchID, p.AIDay).Scan(&out.AILeft); err != nil {
			return nil, err
		}
		out.AILeft = max(out.AILeft, 0)
	}
	// a chapter's share right, of its questions answered often enough
	for i := range out.Chapters {
		c := &out.Chapters[i]
		var sum bankStat
		for _, q := range out.Questions {
			if q.Chapter == c.ID && q.Rate != nil {
				st := stats[q.Key]
				sum.tries += st.tries
				sum.rights += st.rights
			}
		}
		c.Tries, c.Rate = sum.tries, bankRate(sum)
	}
	out.Files, err = a.trainingFileInfos(ctx, a.DB, s.merchant, pics)
	return out, err
}

func bankQuestionOut(key string, chapter int64, source string, x TrainingQuestion, examOnly bool, st bankStat, editable bool) BankQuestion {
	opts := x.Options
	if opts == nil {
		opts = []string{}
	}
	return BankQuestion{Key: key, ID: x.ID, Chapter: chapter, Source: source, Kind: x.Kind, Text: x.Text, Picture: x.Picture, Options: opts,
		Answer: x.Answer, Explain: x.Explain, Step: x.Step, ExamOnly: examOnly, Tries: st.tries, Rate: bankRate(st), Editable: editable}
}

// BankQuestionInput is a question written in the bank (§5.1, §5.2).
type BankQuestionInput struct {
	Chapter  int64    `json:"chapter"` // a manual, 0 for "其他"
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Picture  int64    `json:"picture"`
	Options  []string `json:"options"`
	Answer   []int    `json:"answer"`
	Explain  string   `json:"explain"`
	Step     int64    `json:"step"`
	ExamOnly bool     `json:"exam_only"`
}

// checkBankChapter is a chapter the person may write questions in: a manual
// they edit, or "其他" in a store where they manage manuals. It answers the
// manual's steps, which a question may point at.
func (a *App) checkBankChapter(ctx context.Context, q Querier, s *trainingScope, chapter int64) ([]TrainingStep, error) {
	if chapter == 0 {
		if !slices.Contains(s.manage, s.branch) {
			return nil, errForbiddenTraining
		}
		return nil, nil
	}
	m, err := a.manualFor(ctx, q, s, chapter, false)
	if err != nil {
		return nil, err
	}
	if !m.Editable {
		return nil, errForbiddenTraining
	}
	if m.DeletedAt != nil {
		return nil, ErrInvalidState("the manual is in the trash")
	}
	steps := m.Steps
	if m.Status != "draft" {
		doc, _, err := publishedTraining(ctx, q, chapter)
		if err != nil {
			return nil, err
		}
		steps = append(slices.Clone(doc.Steps), steps...)
	}
	return steps, nil
}

func (a *App) cleanBankInput(ctx context.Context, q Querier, s *trainingScope, in BankQuestionInput) (TrainingQuestion, error) {
	steps, err := a.checkBankChapter(ctx, q, s, in.Chapter)
	if err != nil {
		return TrainingQuestion{}, err
	}
	x, err := cleanQuestion(TrainingQuestion{Kind: in.Kind, Text: in.Text, Picture: in.Picture, Options: in.Options, Answer: in.Answer,
		Explain: in.Explain, Step: in.Step}, "the question")
	if err != nil {
		return x, err
	}
	if why := questionMissing(x); why != "" {
		return x, ErrD(http.StatusUnprocessableEntity, "TRAINING_QUESTION_INCOMPLETE", why, nil)
	}
	if !slices.ContainsFunc(steps, func(st TrainingStep) bool { return st.ID == x.Step }) {
		x.Step = 0
	}
	if err := checkQuizFiles(ctx, q, s.merchant, &TrainingQuiz{Questions: []TrainingQuestion{x}}); err != nil {
		return x, err
	}
	return x, nil
}

// SaveBankQuestion writes a question in the bank: a new one (id 0) or one of
// its own (a quiz question is changed in its manual). Its words are
// translated with the store's.
func (a *App) SaveBankQuestion(ctx context.Context, u *User, branchID, id int64, in BankQuestionInput) (*BankQuestion, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	var branch int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			var was int64
			if err := tx.QueryRow(ctx, `SELECT coalesce(manual_id, 0), branch_id FROM training_bank_questions
				WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL FOR UPDATE`, id, s.merchant).Scan(&was, &branch); err != nil {
				if isNoRows(err) {
					return ErrNotFound
				}
				return err
			}
			// moved from a chapter: the person writes in both
			if was != in.Chapter {
				if _, err := a.checkBankChapter(ctx, tx, s, was); err != nil {
					return err
				}
			}
		}
		x, err := a.cleanBankInput(ctx, tx, s, in)
		if err != nil {
			return err
		}
		opts, _ := json.Marshal(x.Options)
		answer, _ := json.Marshal(x.Answer)
		var manual, picture, step *int64
		if in.Chapter != 0 {
			manual = &in.Chapter
		}
		if x.Picture != 0 {
			picture = &x.Picture
		}
		if x.Step != 0 {
			step = &x.Step
		}
		if id == 0 {
			branch = branchID
			return tx.QueryRow(ctx, `INSERT INTO training_bank_questions (merchant_id, branch_id, manual_id, kind, text, options, answer, picture,
					explain, step_id, exam_only, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
				s.merchant, branchID, manual, x.Kind, x.Text, opts, answer, picture, x.Explain, step, in.ExamOnly, u.ID).Scan(&id)
		}
		_, err = tx.Exec(ctx, `UPDATE training_bank_questions SET manual_id=$2, kind=$3, text=$4, options=$5, answer=$6, picture=$7, explain=$8,
				step_id=$9, exam_only=$10, updated_at=now() WHERE id=$1`, id, manual, x.Kind, x.Text, opts, answer, picture, x.Explain, step, in.ExamOnly)
		return err
	})
	if err != nil {
		return nil, err
	}
	_ = a.QueueTranslate(ctx, branch, false)
	bank, err := a.TrainingBankOf(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	for _, q := range bank.Questions {
		if q.Key == bankKey(id) {
			return &q, nil
		}
	}
	return nil, ErrNotFound
}

// DeleteBankQuestion takes a question out of the bank. What was answered of
// it stays in the scores (exams keep what they asked).
func (a *App) DeleteBankQuestion(ctx context.Context, u *User, branchID, id int64) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var chapter int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(manual_id, 0) FROM training_bank_questions WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL
			FOR UPDATE`, id, s.merchant).Scan(&chapter); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if _, err := a.checkBankChapter(ctx, tx, s, chapter); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE training_bank_questions SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
		return err
	})
}

// UploadBankPicture takes a picture for a question of the bank.
func (a *App) UploadBankPicture(ctx context.Context, u *User, branchID int64, name string, up Upload) (*TrainingFileInfo, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	id, err := a.saveTrainingUpload(ctx, u, s, branchID, 0, "image", name, 0, up)
	if err != nil {
		return nil, err
	}
	files, err := a.trainingFileInfos(ctx, a.DB, s.merchant, []int64{id})
	if err != nil {
		return nil, err
	}
	f := files[id]
	return &f, nil
}

// SetWrongClear sets how many right answers in a row take a question out of
// the wrong book (§8.3: 1 to 3).
func (a *App) SetWrongClear(ctx context.Context, u *User, branchID int64, n int) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	if !slices.Contains(s.manage, branchID) {
		return errForbiddenTraining
	}
	if n < 1 || n > 3 {
		return ErrValidation("a question leaves the wrong book after 1 to 3 right answers in a row")
	}
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET training_wrong_clear=$2 WHERE id=$1`, s.merchant, n)
	return err
}

// practiceDay is the store's day of an answer given at at.
func practiceDay(at time.Time, tz string) string {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return at.In(loc).Format("2006-01-02")
}
