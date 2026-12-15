package app

// Training manuals, the fourth batch (docs/TRAINING_DESIGN.md §6.6–§6.8,
// §8.3): a quiz at the end, a trainer who watches the person do it, small
// changes and important updates, the versions, and asking the person in
// charge now and then whether a manual is still right.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	trainingQuestionsMax = 20
	trainingQuestionMax  = 200
	trainingOptionMax    = 80
	trainingOptionsMax   = 6
	trainingPassDefault  = 80
	// the versions kept a manual: older ones (and the files only they show) go
	trainingVersionsKept = 20
	// what changed, in an important update
	trainingNoteMax = 100
	// days to read an important update again, when the rule had a due
	trainingAgainDays = 7
	trainingSignNote  = 200
	// why an answer is right (docs/TRAINING_EXAM_DESIGN.md §5.2)
	trainingExplainMax = 300
)

// TrainingQuiz is the quiz at the end of a manual (§6.6, Q10): one choice,
// several, or right / wrong; passed at Pass percent.
type TrainingQuiz struct {
	Pass      int                `json:"pass"`
	Questions []TrainingQuestion `json:"questions"`
}

// TrainingQuestion is a question of the quiz. Answer holds the indexes of the
// right options; right / wrong has no options, 0 is right and 1 wrong.
type TrainingQuestion struct {
	ID      int64    `json:"id"`
	Kind    string   `json:"kind"` // one, many, yesno
	Text    string   `json:"text"`
	Picture int64    `json:"picture,omitempty"`
	Options []string `json:"options,omitempty"`
	Answer  []int    `json:"answer"`
	// why the answer is right, shown after it is answered in practice, and
	// the step of the manual that tells it (docs/TRAINING_EXAM_DESIGN.md §5.2)
	Explain string `json:"explain,omitempty"`
	Step    int64  `json:"step,omitempty"`
}

// checkQuiz cleans a quiz as it is being written: the sizes, the kinds, ids
// for new questions. Whether each question is complete is asked when the
// manual is published (quizReady).
func (a *App) checkQuiz(ctx context.Context, q Querier, quiz *TrainingQuiz, known map[int64]bool) (*TrainingQuiz, error) {
	if quiz == nil {
		return nil, nil
	}
	if len(quiz.Questions) > trainingQuestionsMax {
		return nil, ErrValidation("a quiz has at most " + strconv.Itoa(trainingQuestionsMax) + " questions")
	}
	out := &TrainingQuiz{Pass: quiz.Pass, Questions: []TrainingQuestion{}}
	if out.Pass == 0 {
		out.Pass = trainingPassDefault
	}
	if out.Pass < 50 || out.Pass > 100 {
		return nil, ErrValidation("the pass mark is 50 to 100")
	}
	seen := map[int64]bool{}
	for i, x := range quiz.Questions {
		x, err := cleanQuestion(x, "question "+strconv.Itoa(i+1))
		if err != nil {
			return nil, err
		}
		if x.ID != 0 && (!known[x.ID] || seen[x.ID]) {
			x.ID = 0
		}
		if x.ID == 0 {
			if err := q.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&x.ID); err != nil {
				return nil, err
			}
		}
		seen[x.ID] = true
		out.Questions = append(out.Questions, x)
	}
	return out, nil
}

// cleanQuestion cleans a question as it is written: its kind, the sizes,
// the answer among its options (a quiz's, or one of the question bank's).
func cleanQuestion(x TrainingQuestion, at string) (TrainingQuestion, error) {
	var err error
	if !slices.Contains([]string{"one", "many", "yesno"}, x.Kind) {
		return x, ErrValidation("the kind of " + at + " is one, many or yesno")
	}
	if x.Text, err = cleanTrainingText(x.Text, trainingQuestionMax, at); err != nil {
		return x, err
	}
	if x.Explain, err = cleanTrainingText(x.Explain, trainingExplainMax, "why the answer of "+at+" is right"); err != nil {
		return x, err
	}
	opts := []string{}
	if x.Kind != "yesno" {
		if len(x.Options) > trainingOptionsMax {
			return x, ErrValidation(at + " has at most " + strconv.Itoa(trainingOptionsMax) + " options")
		}
		for _, o := range x.Options {
			if o, err = cleanTrainingText(o, trainingOptionMax, "an option of "+at); err != nil {
				return x, err
			}
			opts = append(opts, o)
		}
	}
	x.Options = opts
	n := len(opts)
	if x.Kind == "yesno" {
		n = 2
	}
	answer := []int{}
	for _, k := range x.Answer {
		if k >= 0 && k < n && !slices.Contains(answer, k) {
			answer = append(answer, k)
		}
	}
	slices.Sort(answer)
	if x.Kind != "many" && len(answer) > 1 {
		answer = answer[:1]
	}
	x.Answer = answer
	return x, nil
}

// questionMissing says what a question still lacks to be asked, "" when nothing.
func questionMissing(x TrainingQuestion) string {
	if x.Text == "" && x.Picture == 0 {
		return "a question asks nothing"
	}
	if x.Kind != "yesno" {
		if len(x.Options) < 2 {
			return "a question has two options at least"
		}
		if slices.Contains(x.Options, "") {
			return "an option says nothing"
		}
	}
	if len(x.Answer) == 0 {
		return "a question has no right answer"
	}
	return ""
}

// quizSteps drops the steps questions point at that the manual no longer has.
func quizSteps(quiz *TrainingQuiz, steps []TrainingStep) {
	if quiz == nil {
		return
	}
	has := map[int64]bool{}
	for _, st := range steps {
		has[st.ID] = true
	}
	for i := range quiz.Questions {
		if !has[quiz.Questions[i].Step] {
			quiz.Questions[i].Step = 0
		}
	}
}

// quizReady is a quiz that can be published: questions, each asking
// something with its options and its answer.
func quizReady(quiz *TrainingQuiz) error {
	if quiz == nil {
		return nil
	}
	bad := func(i int, why string) error {
		return ErrD(http.StatusUnprocessableEntity, "TRAINING_QUIZ_INCOMPLETE", why, map[string]int{"question": i + 1})
	}
	if len(quiz.Questions) == 0 {
		return ErrD(http.StatusUnprocessableEntity, "TRAINING_QUIZ_EMPTY", "the quiz has no questions: add one or remove the quiz", nil)
	}
	for i, x := range quiz.Questions {
		if why := questionMissing(x); why != "" {
			return bad(i, why)
		}
	}
	return nil
}

func quizFiles(quiz *TrainingQuiz) []int64 {
	out := []int64{}
	if quiz != nil {
		for _, x := range quiz.Questions {
			if x.Picture != 0 {
				out = append(out, x.Picture)
			}
		}
	}
	return out
}

func sameQuiz(a, b *TrainingQuiz) bool {
	if a == nil || len(a.Questions) == 0 || b == nil || len(b.Questions) == 0 {
		return (a == nil || len(a.Questions) == 0) == (b == nil || len(b.Questions) == 0)
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// changedSteps are the steps of next that are new or say something else
// than in prev (§6.8: marked "新" for those who read it again).
func changedSteps(prev, next []TrainingStep) []int64 {
	was := map[int64]string{}
	for _, st := range prev {
		b, _ := json.Marshal(st)
		was[st.ID] = string(b)
	}
	out := []int64{}
	for _, st := range next {
		b, _ := json.Marshal(st)
		if old, ok := was[st.ID]; !ok || old != string(b) {
			out = append(out, st.ID)
		}
	}
	return out
}

// changedQuestions are the questions of prev gone from next or asked
// otherwise: their tally of wrong answers starts again.
func changedQuestions(prev, next *TrainingQuiz) []int64 {
	if prev == nil {
		return nil
	}
	now := map[int64]string{}
	if next != nil {
		for _, x := range next.Questions {
			b, _ := json.Marshal(x)
			now[x.ID] = string(b)
		}
	}
	out := []int64{}
	for _, x := range prev.Questions {
		b, _ := json.Marshal(x)
		if now[x.ID] != string(b) {
			out = append(out, x.ID)
		}
	}
	return out
}

// TrainingMissed is the question of a quiz most often answered wrong.
type TrainingMissed struct {
	Text   string `json:"text"`
	Misses int    `json:"misses"`
	Tries  int    `json:"tries"`
}

// mostMissed is, for each manual with a quiz, its question most often wrong
// (wrong at least twice), by the share of wrong answers.
func mostMissed(ctx context.Context, q Querier, ids []int64) (map[int64]*TrainingMissed, error) {
	out := map[int64]*TrainingMissed{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (x.manual_id) x.manual_id, x.question_id, x.misses, x.tries, m.published->'quiz'
		FROM training_quiz_misses x JOIN training_manuals m ON m.id = x.manual_id
		WHERE x.manual_id = ANY($1) AND x.misses >= 2
		ORDER BY x.manual_id, x.misses::float / greatest(x.tries, 1) DESC, x.misses DESC, x.question_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, qid int64
		var m TrainingMissed
		var quiz *TrainingQuiz
		if err := rows.Scan(&id, &qid, &m.Misses, &m.Tries, &quiz); err != nil {
			return nil, err
		}
		if quiz == nil {
			continue
		}
		for _, x := range quiz.Questions {
			if x.ID == qid {
				m.Text = x.Text
				out[id] = &m
			}
		}
	}
	return out, rows.Err()
}

// TrainingQuizRead is the quiz as its reader gets it: without the answers.
type TrainingQuizRead struct {
	Pass      int                    `json:"pass"`
	Questions []TrainingQuestionRead `json:"questions"`
}

// TrainingQuestionRead is a question without its answer.
type TrainingQuestionRead struct {
	ID      int64    `json:"id"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Picture int64    `json:"picture,omitempty"`
	Options []string `json:"options,omitempty"`
	Many    int      `json:"many,omitempty"` // how many to choose, for "many"
}

func quizForReader(quiz *TrainingQuiz) *TrainingQuizRead {
	if quiz == nil || len(quiz.Questions) == 0 {
		return nil
	}
	out := &TrainingQuizRead{Pass: quiz.Pass, Questions: []TrainingQuestionRead{}}
	for _, x := range quiz.Questions {
		r := TrainingQuestionRead{ID: x.ID, Kind: x.Kind, Text: x.Text, Picture: x.Picture, Options: x.Options}
		if x.Kind == "many" {
			r.Many = len(x.Answer)
		}
		out.Questions = append(out.Questions, r)
	}
	return out
}

// TrainingQuizResult is a quiz handed in (§8.3): the score, each question
// right or not and its answer, and what the person has of the manual now.
type TrainingQuizResult struct {
	Score    int               `json:"score"`
	Pass     int               `json:"pass"`
	Passed   bool              `json:"passed"`
	Right    map[string]bool   `json:"right"`
	Answers  map[string][]int  `json:"answers"`
	Progress *TrainingProgress `json:"progress"`
	Missing  []int             `json:"missing,omitempty"` // steps still to read, when passed before reading them all
}

// TrainingAnswers are the answers handed in: a question's id and the options chosen.
type TrainingAnswers struct {
	Answers map[string][]int `json:"answers"`
}

// SubmitTrainingQuiz marks the quiz (§6.6): passed, and every step read, the
// manual is learned; not passed, it can be taken again at once.
func (a *App) SubmitTrainingQuiz(ctx context.Context, u *User, id int64, in TrainingAnswers) (*TrainingQuizResult, error) {
	ids, err := a.readableManuals(ctx, u, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	var out *TrainingQuizResult
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		doc, version, err := publishedTraining(ctx, tx, id)
		if err != nil {
			return err
		}
		if doc.Quiz == nil || len(doc.Quiz.Questions) == 0 {
			return ErrInvalidState("the manual has no quiz")
		}
		r := &TrainingQuizResult{Pass: doc.Quiz.Pass, Right: map[string]bool{}, Answers: map[string][]int{}}
		right := 0
		for _, x := range doc.Quiz.Questions {
			k := strconv.FormatInt(x.ID, 10)
			got := slices.Clone(in.Answers[k])
			slices.Sort(got)
			got = slices.Compact(got)
			r.Right[k] = slices.Equal(got, x.Answer)
			r.Answers[k] = x.Answer
			if r.Right[k] {
				right++
			}
		}
		r.Score = right * 100 / len(doc.Quiz.Questions)
		for _, x := range doc.Quiz.Questions {
			miss := 0
			if !r.Right[strconv.FormatInt(x.ID, 10)] {
				miss = 1
			}
			if _, err := tx.Exec(ctx, `INSERT INTO training_quiz_misses (manual_id, question_id, tries, misses) VALUES ($1,$2,1,$3)
				ON CONFLICT (manual_id, question_id) DO UPDATE SET tries = training_quiz_misses.tries + 1,
					misses = training_quiz_misses.misses + EXCLUDED.misses`, id, x.ID, miss); err != nil {
				return err
			}
		}
		r.Passed = r.Score >= doc.Quiz.Pass
		if _, err := tx.Exec(ctx, `INSERT INTO training_progress (user_id, manual_id, version) VALUES ($1,$2,$3)
			ON CONFLICT DO NOTHING`, u.ID, id, version); err != nil {
			return err
		}
		p, err := trainingProgressOfLocked(ctx, tx, u.ID, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE training_progress SET quiz_tries = quiz_tries + 1, quiz_best = greatest(coalesce(quiz_best, 0), $3),
				quiz_ok = quiz_ok OR $4, updated_at = now() WHERE user_id=$1 AND manual_id=$2`, u.ID, id, r.Score, r.Passed); err != nil {
			return err
		}
		if r.Passed && p.DoneAt == nil {
			switch err := checkTrainingRead(ctx, tx, doc, p); {
			case err == nil:
				if err := markTrainingDone(ctx, tx, u.ID, id, version); err != nil {
					return err
				}
			case isTrainingNotRead(err):
				r.Missing = trainingMissing(doc, p)
			default:
				return err
			}
		}
		r.Progress, err = trainingProgressOf(ctx, tx, u.ID, id)
		out = r
		return err
	})
	return out, err
}

func isTrainingNotRead(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Code == "TRAINING_NOT_READ" || e.Code == "TRAINING_VIDEO")
}

func trainingMissing(doc trainingDoc, p *TrainingProgress) []int {
	out := []int{}
	for i, st := range doc.Steps {
		if p == nil || !slices.Contains(p.Seen, st.ID) {
			out = append(out, i+1)
		}
	}
	return out
}

// publishedTraining is what readers read of a manual now, and its version.
func publishedTraining(ctx context.Context, q Querier, id int64) (trainingDoc, int, error) {
	var raw []byte
	var version int
	var doc trainingDoc
	if err := q.QueryRow(ctx, `SELECT published, version FROM training_manuals WHERE id=$1`, id).Scan(&raw, &version); err != nil {
		return doc, 0, err
	}
	err := json.Unmarshal(raw, &doc)
	return doc, version, err
}

// markTrainingDone records the manual learned: what was read again after an
// important update is done with, and a trainer who said "还不会" is asked
// again (§6.7).
func markTrainingDone(ctx context.Context, tx pgx.Tx, userID, id int64, version int) error {
	_, err := tx.Exec(ctx, `UPDATE training_progress SET done_at = coalesce(done_at, now()), done_version=$3, version=$3,
			again = '{}', again_note = '',
			signoff = CASE WHEN signoff = 'not_yet' THEN NULL ELSE signoff END,
			signoff_by = CASE WHEN signoff = 'not_yet' THEN NULL ELSE signoff_by END,
			signoff_at = CASE WHEN signoff = 'not_yet' THEN NULL ELSE signoff_at END,
			updated_at=now()
		WHERE user_id=$1 AND manual_id=$2`, userID, id, version)
	return err
}

// ---- versions (§6.8) ----

// recordTrainingVersion keeps what was published, and drops the versions
// past the last few.
func recordTrainingVersion(ctx context.Context, tx pgx.Tx, id int64, version int, by int64, major bool, note string, doc trainingDoc, changed []int64) error {
	raw, _ := json.Marshal(doc)
	if _, err := tx.Exec(ctx, `INSERT INTO training_versions (manual_id, version, published_by, major, note, doc, changed)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (manual_id, version) DO UPDATE SET published_by=excluded.published_by,
			published_at=now(), major=excluded.major, note=excluded.note, doc=excluded.doc, changed=excluded.changed`,
		id, version, by, major, note, raw, changed); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM training_versions WHERE manual_id=$1 AND version <= $2`, id, version-trainingVersionsKept)
	return err
}

// TrainingVersion is a version of a manual in its list.
type TrainingVersion struct {
	Version     int       `json:"version"`
	PublishedAt time.Time `json:"published_at"`
	By          string    `json:"by"`
	Major       bool      `json:"major"`
	Note        string    `json:"note"`
	Steps       int       `json:"steps"`
	Changed     []int     `json:"changed"` // the steps (from 1) new or changed in it
	Quiz        bool      `json:"quiz"`
	Current     bool      `json:"current"`
}

// TrainingVersions lists the versions of a manual, newest first.
func (a *App) TrainingVersions(ctx context.Context, u *User, branchID, id int64) ([]TrainingVersion, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	m, err := a.manualFor(ctx, a.DB, s, id, false)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT v.version, v.published_at, coalesce(nullif(u.display_name, ''), u.username, ''), v.major, v.note, v.doc, v.changed
		FROM training_versions v LEFT JOIN users u ON u.id = v.published_by WHERE v.manual_id=$1 ORDER BY v.version DESC`, id)
	if err != nil {
		return nil, err
	}
	out := []TrainingVersion{}
	for rows.Next() {
		var v TrainingVersion
		var raw []byte
		var changed []int64
		if err := rows.Scan(&v.Version, &v.PublishedAt, &v.By, &v.Major, &v.Note, &raw, &changed); err != nil {
			rows.Close()
			return nil, err
		}
		var doc trainingDoc
		_ = json.Unmarshal(raw, &doc)
		v.Steps = len(doc.Steps)
		v.Quiz = doc.Quiz != nil && len(doc.Quiz.Questions) > 0
		v.Changed = []int{}
		for i, st := range doc.Steps {
			if slices.Contains(changed, st.ID) {
				v.Changed = append(v.Changed, i+1)
			}
		}
		v.Current = v.Version == m.Version
		out = append(out, v)
	}
	rows.Close()
	return out, rows.Err()
}

// trainingVersionDoc is what a version of a manual said.
func trainingVersionDoc(ctx context.Context, q Querier, id int64, version int) (trainingDoc, error) {
	var raw []byte
	var doc trainingDoc
	err := q.QueryRow(ctx, `SELECT doc FROM training_versions WHERE manual_id=$1 AND version=$2`, id, version).Scan(&raw)
	if isNoRows(err) {
		return doc, ErrNotFound
	}
	if err != nil {
		return doc, err
	}
	return doc, json.Unmarshal(raw, &doc)
}

// RestoreTrainingVersion puts a version back in the draft (§6.8): published
// again, it is a new version.
func (a *App) RestoreTrainingVersion(ctx context.Context, u *User, branchID, id int64, version int) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.manualFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !m.Editable {
			return errForbiddenTraining
		}
		if m.DeletedAt != nil {
			return ErrInvalidState("the manual is in the trash")
		}
		doc, err := trainingVersionDoc(ctx, tx, id, version)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(doc)
		_, err = tx.Exec(ctx, `UPDATE training_manuals SET draft=$2, draft_changed = (version > 0 AND published IS DISTINCT FROM $2::jsonb),
			updated_at=clock_timestamp() WHERE id=$1`, id, raw)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, id)
}

// ---- an important update (§6.8, Q13) ----

// trainingMajor asks those who learned the manual to read the steps changed
// again and say "我学会了" once more; their musts get a week for it. Those
// reading it skip nothing changed. The quiz changed, it is taken again; the
// trainer checks again when the owner asks it.
func (a *App) trainingMajor(ctx context.Context, tx pgx.Tx, id int64, title, note string, changed []int64, resign, quizChanged bool) error {
	rows, err := tx.Query(ctx, `SELECT user_id FROM training_progress WHERE manual_id=$1 AND done_at IS NOT NULL ORDER BY user_id FOR UPDATE`, id)
	if err != nil {
		return err
	}
	learned, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE training_progress SET done_at = NULL, again = $3, again_note = $4, again_at = now(),
			signoff = CASE WHEN $5 THEN NULL ELSE signoff END, signoff_by = CASE WHEN $5 THEN NULL ELSE signoff_by END,
			signoff_at = CASE WHEN $5 THEN NULL ELSE signoff_at END, signoff_checks = CASE WHEN $5 THEN '{}' ELSE signoff_checks END,
			seen = ARRAY(SELECT x FROM unnest(seen) x WHERE x <> ALL($3)), updated_at = now()
		WHERE manual_id=$1 AND user_id = ANY($2)`, id, learned, changed, note, resign); err != nil {
		return err
	}
	// reading it again already: the new changes too
	if _, err := tx.Exec(ctx, `UPDATE training_progress SET
			again = CASE WHEN cardinality(again) > 0 THEN ARRAY(SELECT DISTINCT x FROM unnest(again || $3) x) ELSE again END,
			again_note = CASE WHEN cardinality(again) > 0 THEN $4 ELSE again_note END,
			seen = ARRAY(SELECT x FROM unnest(seen) x WHERE x <> ALL($3)), updated_at = now()
		WHERE manual_id=$1 AND user_id <> ALL($2)`, id, learned, changed, note); err != nil {
		return err
	}
	if quizChanged {
		if _, err := tx.Exec(ctx, `UPDATE training_progress SET quiz_ok = false WHERE manual_id=$1`, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE training_assignments a SET again_due = (now() AT TIME ZONE b.timezone)::date + $3::int
		FROM branches b WHERE b.id = a.branch_id AND a.manual_id=$1 AND a.user_id = ANY($2)`, id, learned, trainingAgainDays); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT DISTINCT d.user_id FROM rider_devices d WHERE d.user_id = ANY($1) ORDER BY 1`, learned)
	if err != nil {
		return err
	}
	tell, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, user := range tell {
		msg := PushMessage{TitleKey: "sys.push.trn.update", BodyKey: "sys.push.trn.changed", Args: []string{"title", title, "note", note},
			Tag: fmt.Sprintf("trn-%d", id), URL: fmt.Sprintf("/work/training/%d", id)}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: user, Message: msg}); err != nil {
			return err
		}
	}
	return nil
}

// ---- the trainer's check (§6.7, Q11) ----

// trainingSigner says whether the person checks others in a store, and which
// manuals: all (the owner, those with training.signoff), or those of the
// posts they train (a trainer of the store).
func (a *App) trainingSigner(ctx context.Context, u *User, branchID int64) (bool, []string, error) {
	if u.RoleIn(branchID) == "" {
		return false, nil, nil
	}
	if u.Can(branchID, PermTrainingSignoff) {
		return true, nil, nil
	}
	var posts []string
	err := a.DB.QueryRow(ctx, `SELECT posts FROM training_trainers WHERE branch_id=$1 AND user_id=$2`, branchID, u.ID).Scan(&posts)
	if isNoRows(err) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	return true, posts, nil // nil: every manual
}

// TrainingCheck is a key point the trainer watches for.
type TrainingCheck struct {
	Key   string `json:"key"` // "<step>:<n>"
	Step  int    `json:"step"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// TrainingSignoff is a person waiting for the trainer, with the manual.
type TrainingSignoff struct {
	ManualID int64           `json:"manual_id"`
	Title    string          `json:"title"`
	UserID   int64           `json:"user_id"`
	Name     string          `json:"name"`
	DoneAt   time.Time       `json:"done_at"`
	Checks   []TrainingCheck `json:"checks"`
}

// TrainingSignoffs lists those in the store who learned a manual that asks
// for a check and wait for it, for someone who checks (§6.7). Someone who
// does not check gets nothing, not an error: the workbench asks everyone.
func (a *App) TrainingSignoffs(ctx context.Context, u *User, branchID int64, lang string) ([]TrainingSignoff, bool, error) {
	ok, posts, err := a.trainingSigner(ctx, u, branchID)
	if err != nil || !ok {
		return []TrainingSignoff{}, false, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.title, m.published, m.branch_id, m.merchant_id, p.user_id,
			coalesce(nullif(us.display_name, ''), us.username), p.done_at
		FROM training_progress p JOIN training_manuals m ON m.id = p.manual_id
		JOIN branches b ON b.id = $1 AND b.merchant_id = m.merchant_id
		JOIN users us ON us.id = p.user_id
		WHERE m.status = 'published' AND m.deleted_at IS NULL AND (m.published->>'signoff')::boolean IS TRUE
			AND p.done_at IS NOT NULL AND p.signoff IS NULL AND p.user_id <> $2
			AND EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.user_id = p.user_id AND r.branch_id = $1 AND r.role <> 'owner')
			AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = $1))
			AND ($3::text[] IS NULL OR EXISTS (SELECT 1 FROM training_rules ru WHERE ru.manual_id = m.id AND ru.target = 'post' AND ru.ref = ANY($3)))
		ORDER BY p.done_at, m.id, p.user_id`, branchID, u.ID, posts)
	if err != nil {
		return nil, true, err
	}
	type row struct {
		s                TrainingSignoff
		raw              []byte
		branch, merchant int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.s.ManualID, &x.s.Title, &x.raw, &x.branch, &x.merchant, &x.s.UserID, &x.s.Name, &x.s.DoneAt)
	})
	if err != nil {
		return nil, true, err
	}
	out := []TrainingSignoff{}
	for _, x := range list {
		var doc trainingDoc
		if err := json.Unmarshal(x.raw, &doc); err != nil {
			return nil, true, err
		}
		r := &TrainingRead{ID: x.s.ManualID, Title: x.s.Title, Steps: doc.Steps}
		if err := a.readerExtras(ctx, r, x.branch, x.merchant, lang); err != nil {
			return nil, true, err
		}
		if t := r.Tr["title"]; t != "" {
			x.s.Title = t
		}
		x.s.Checks = trainingChecks(doc.Steps, r.Tr)
		out = append(out, x.s)
	}
	return out, true, nil
}

// trainingChecks are the key points of all the steps: what the trainer
// watches the person do (§6.7).
func trainingChecks(steps []TrainingStep, tr map[string]string) []TrainingCheck {
	out := []TrainingCheck{}
	for i, st := range steps {
		k := strconv.FormatInt(st.ID, 10)
		title := st.Title
		if t := tr[k+".title"]; t != "" {
			title = t
		}
		for j, p := range st.Points {
			if t := tr[k+".p"+strconv.Itoa(j)]; t != "" {
				p = t
			}
			out = append(out, TrainingCheck{Key: k + ":" + strconv.Itoa(j), Step: i + 1, Title: title, Text: p})
		}
	}
	return out
}

// TrainingSignInput is the trainer's word: "会了", or "还不会" and why, with
// the key points they saw done.
type TrainingSignInput struct {
	OK     bool     `json:"ok"`
	Note   string   `json:"note"`
	Checks []string `json:"checks"`
}

var errTrainingSigned = Err(http.StatusConflict, "TRAINING_SIGNED", "someone checked this already, or the person is not waiting for it")

// SignoffTraining is the trainer's word on a person and a manual (§6.7):
// "会了" ends it; "还不会" sends the person back to learn, with why.
func (a *App) SignoffTraining(ctx context.Context, u *User, branchID, manualID, userID int64, in TrainingSignInput) error {
	ok, posts, err := a.trainingSigner(ctx, u, branchID)
	if err != nil {
		return err
	}
	if !ok {
		return Err(http.StatusForbidden, "FORBIDDEN", "only the owner, a manager or a trainer of the store checks this")
	}
	if userID == u.ID {
		return ErrValidation("someone else checks what you learned")
	}
	note, err := cleanTrainingText(in.Note, trainingSignNote, "the note")
	if err != nil {
		return err
	}
	if !in.OK && note == "" {
		return ErrValidation("say what is not right yet")
	}
	checks := []string{}
	for _, c := range in.Checks {
		if len(c) <= 30 && !slices.Contains(checks, c) && len(checks) < 300 {
			checks = append(checks, c)
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var title string
		var waiting bool
		err := tx.QueryRow(ctx, `SELECT m.title, p.done_at IS NOT NULL AND p.signoff IS NULL AND (m.published->>'signoff')::boolean IS TRUE
				AND m.status = 'published' AND m.deleted_at IS NULL
				AND EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.user_id = p.user_id AND r.branch_id = $3 AND r.role <> 'owner')
				AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = $3))
				AND m.merchant_id = (SELECT merchant_id FROM branches WHERE id = $3)
				AND ($4::text[] IS NULL OR EXISTS (SELECT 1 FROM training_rules ru WHERE ru.manual_id = m.id AND ru.target = 'post' AND ru.ref = ANY($4)))
			FROM training_progress p JOIN training_manuals m ON m.id = p.manual_id
			WHERE p.manual_id=$1 AND p.user_id=$2 FOR UPDATE OF p`, manualID, userID, branchID, posts).Scan(&title, &waiting)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !waiting {
			return errTrainingSigned
		}
		result := "ok"
		if !in.OK {
			result = "not_yet"
		}
		if _, err := tx.Exec(ctx, `UPDATE training_progress SET signoff=$3, signoff_by=$4, signoff_at=now(), signoff_note=$5, signoff_checks=$6,
				done_at = CASE WHEN $3 = 'not_yet' THEN NULL ELSE done_at END, updated_at=now()
			WHERE manual_id=$1 AND user_id=$2`, manualID, userID, result, u.ID, note, checks); err != nil {
			return err
		}
		var device bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices WHERE user_id=$1)`, userID).Scan(&device); err != nil || !device {
			return err
		}
		msg := PushMessage{TitleKey: "sys.push.trn.signed", Body: title, Tag: fmt.Sprintf("trn-%d", manualID), URL: fmt.Sprintf("/work/training/%d", manualID)}
		if !in.OK {
			msg = PushMessage{TitleKey: "sys.push.trn.not_yet", BodyKey: "sys.push.trn.changed", Args: []string{"title", title, "note", note},
				Tag: msg.Tag, URL: msg.URL}
		}
		return enqueue(ctx, tx, "push", pushJob{UserID: userID, Message: msg})
	})
}

// TrainingTrainer is a trainer of a store and the posts they train.
type TrainingTrainer struct {
	UserID int64    `json:"user_id"`
	Name   string   `json:"name,omitempty"`
	Posts  []string `json:"posts"` // empty: every manual
}

// TrainingTrainers lists the store's trainers (§6.7), for the settings tab.
func (a *App) TrainingTrainers(ctx context.Context, u *User, branchID int64) ([]TrainingTrainer, error) {
	if _, err := a.trainingScopeFor(ctx, u, branchID); err != nil {
		return nil, err
	}
	return storeTrainers(ctx, a.DB, branchID)
}

func storeTrainers(ctx context.Context, q Querier, branchID int64) ([]TrainingTrainer, error) {
	rows, err := q.Query(ctx, `SELECT t.user_id, coalesce(nullif(u.display_name, ''), u.username), coalesce(t.posts, '{}')
		FROM training_trainers t JOIN users u ON u.id = t.user_id
		WHERE t.branch_id=$1 AND u.active AND u.deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.user_id = t.user_id AND r.branch_id = t.branch_id)
		ORDER BY t.created_at, t.user_id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TrainingTrainer, error) {
		var t TrainingTrainer
		return t, r.Scan(&t.UserID, &t.Name, &t.Posts)
	})
}

// SaveTrainingTrainers sets the store's trainers: people of the store, each
// with the posts whose manuals they check, or all.
func (a *App) SaveTrainingTrainers(ctx context.Context, u *User, branchID int64, list []TrainingTrainer) ([]TrainingTrainer, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	if len(list) > 50 {
		return nil, ErrValidation("a store has at most 50 trainers")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM training_trainers WHERE branch_id=$1`, branchID); err != nil {
			return err
		}
		for _, t := range list {
			var works bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE user_id=$1 AND branch_id=$2 AND role <> 'owner')`,
				t.UserID, branchID).Scan(&works); err != nil {
				return err
			}
			if !works {
				return ErrValidation("a trainer works in the store")
			}
			var posts []string
			if len(t.Posts) > 0 {
				posts = []string{}
				for _, p := range t.Posts {
					if !trainingPostRef(p) {
						return ErrValidation("unknown post")
					}
					if !slices.Contains(posts, p) {
						posts = append(posts, p)
					}
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO training_trainers (branch_id, user_id, posts) VALUES ($1,$2,$3)
				ON CONFLICT (branch_id, user_id) DO UPDATE SET posts = excluded.posts`, branchID, t.UserID, posts); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return storeTrainers(ctx, a.DB, branchID)
}

// trainersOf are the names a learner waiting for the check can look for
// (§8.3 "可以找陈师傅"): the store's trainers of the manual, else its managers.
func (a *App) trainersOf(ctx context.Context, manualID, userID int64) ([]string, error) {
	// a trainer still of that store, where the manual is read: one who
	// could sign (review 5b80f72 B17a-12)
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT coalesce(nullif(us.display_name, ''), us.username)
		FROM user_branch_roles me JOIN training_trainers t ON t.branch_id = me.branch_id
		JOIN users us ON us.id = t.user_id AND us.active AND us.deleted_at IS NULL
		JOIN training_manuals m ON m.id = $1
		WHERE me.user_id = $2 AND t.user_id <> $2
			AND EXISTS (SELECT 1 FROM user_branch_roles tr WHERE tr.user_id = t.user_id AND tr.branch_id = t.branch_id)
			AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = t.branch_id))
			AND (t.posts IS NULL OR EXISTS (SELECT 1 FROM training_rules ru WHERE ru.manual_id = $1 AND ru.target = 'post' AND ru.ref = ANY(t.posts)))
		ORDER BY 1 LIMIT 5`, manualID, userID)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(names) > 0 {
		return names, err
	}
	rows, err = a.DB.Query(ctx, `SELECT DISTINCT coalesce(nullif(us.display_name, ''), us.username)
		FROM user_branch_roles me JOIN user_branch_roles r ON r.branch_id = me.branch_id AND r.role = 'manager'
		JOIN users us ON us.id = r.user_id AND us.active AND us.deleted_at IS NULL
		JOIN training_manuals m ON m.id = $2
		WHERE me.user_id = $1 AND r.user_id <> $1
			AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = r.branch_id))
		ORDER BY 1 LIMIT 3`, userID, manualID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ---- asking the person in charge whether it is still right (§5.5) ----

// MarkTrainingReviewed is "还对": the manual is asked about again in its months.
func (a *App) MarkTrainingReviewed(ctx context.Context, u *User, branchID, id int64) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.manualFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !m.Editable {
			return errForbiddenTraining
		}
		if m.ReviewMonths == nil {
			return ErrInvalidState("the manual is not asked about")
		}
		_, err = tx.Exec(ctx, `UPDATE training_manuals m SET review_due = (now() AT TIME ZONE b.timezone)::date + make_interval(months => m.review_months)
			FROM branches b WHERE b.id = m.branch_id AND m.id=$1`, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, id)
}

// trainingCheckLabel says how a cell of the table stands with the trainer.
func trainingCheckLabel(signoff *string, done bool, asks bool) string {
	switch {
	case !asks:
		return ""
	case signoff != nil && *signoff == "ok":
		return "ok"
	case signoff != nil && *signoff == "not_yet":
		return "not_yet"
	case done:
		return "wait"
	}
	return ""
}

// checkQuizFiles makes sure the quiz's pictures are pictures of the merchant.
func checkQuizFiles(ctx context.Context, q Querier, merchant int64, quiz *TrainingQuiz) error {
	ids := quizFiles(quiz)
	if len(ids) == 0 {
		return nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT id) FROM training_files WHERE merchant_id=$1 AND id = ANY($2) AND kind IN ('image', 'gif')`,
		merchant, ids).Scan(&n); err != nil {
		return err
	}
	if n != len(slices.Compact(slices.Sorted(slices.Values(ids)))) {
		return ErrValidation("a question shows a picture that is not this manual's")
	}
	return nil
}
