package app

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reading training manuals (docs/TRAINING_DESIGN.md §8): the workbench's
// "学习" tab and the back office's "我的学习". A person reads the published
// manuals of the stores they work in that are for them (§6.3), in their own
// language (§11), under a watermark with their name (§13).

// trainingManagesIn lists the stores where the person manages manuals: they
// read every manual of those stores.
func trainingManagesIn(u *User) []int64 {
	out := []int64{}
	for _, r := range u.Roles {
		if u.Can(r.BranchID, PermTrainingManage) {
			out = append(out, r.BranchID)
		}
	}
	return out
}

// readableManuals lists the published manuals the person may read, of those
// in only (all of them when only is empty).
func (a *App) readableManuals(ctx context.Context, u *User, only []int64) ([]int64, error) {
	rows, err := a.DB.Query(ctx, `WITH me AS (
			SELECT r.branch_id, r.role, b.merchant_id FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
			WHERE r.user_id = $1 AND b.deleted_at IS NULL),
		posts AS (
			SELECT branch_id, CASE WHEN kind = 'station' THEN 'station:' || station_id ELSE kind END AS ref FROM staff_posts WHERE user_id = $1
			UNION ALL SELECT branch_id, 'service' FROM service_staff WHERE user_id = $1 AND active)
		SELECT m.id FROM training_manuals m
		WHERE m.status = 'published' AND m.deleted_at IS NULL AND (coalesce(cardinality($3::bigint[]), 0) = 0 OR m.id = ANY($3))
			AND EXISTS (SELECT 1 FROM me WHERE me.merchant_id = m.merchant_id
				AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = me.branch_id))
				AND (m.see_all OR me.role = 'owner' OR me.branch_id = ANY($2)
					OR EXISTS (SELECT 1 FROM training_rules r WHERE r.manual_id = m.id AND (r.target = 'all'
						OR (r.target = 'user' AND r.ref = $1::text)
						OR (r.target = 'role' AND r.ref = me.role)
						OR (r.target = 'post' AND EXISTS (SELECT 1 FROM posts p WHERE p.branch_id = me.branch_id AND p.ref = r.ref))))
					-- a must is theirs to read (new staff, §6.3)
					OR EXISTS (SELECT 1 FROM training_assignments x WHERE x.manual_id = m.id AND x.user_id = $1)))
		ORDER BY m.id`, u.ID, trainingManagesIn(u), only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// TrainingProgress is what a person has read of a manual.
type TrainingProgress struct {
	Version   int                     `json:"version"`
	Seen      []int64                 `json:"seen"`
	AtStep    *int64                  `json:"at_step"`
	Watched   map[string][][2]float64 `json:"watched"`
	StartedAt time.Time               `json:"started_at"`
	DoneAt    *time.Time              `json:"done_at"`
	Done      bool                    `json:"done"`
	// the quiz (§6.6): the best score, the tries, passed
	QuizBest  *int `json:"quiz_best"`
	QuizTries int  `json:"quiz_tries"`
	QuizOK    bool `json:"quiz_ok"`
	// the trainer's check (§6.7): ok, not_yet (with why), or nil
	Signoff     *string    `json:"signoff"`
	SignoffNote string     `json:"signoff_note,omitempty"`
	SignoffAt   *time.Time `json:"signoff_at,omitempty"`
	SignoffBy   string     `json:"signoff_by,omitempty"`
	// an important update to read again (§6.8): the steps, what changed
	Again     []int64 `json:"again"`
	AgainNote string  `json:"again_note,omitempty"`
}

// TrainingShelfItem is a manual on the "学习" tab.
type TrainingShelfItem struct {
	ID          int64             `json:"id"`
	Title       string            `json:"title"`
	TitleTr     string            `json:"title_tr,omitempty"`
	CategoryID  *int64            `json:"category_id"`
	Steps       int               `json:"steps"`
	Kinds       []string          `json:"kinds"`
	Cover       *int64            `json:"cover"`
	Video       bool              `json:"video"` // the cover is a video's: read its still
	Version     int               `json:"version"`
	PublishedAt *time.Time        `json:"published_at"`
	Progress    *TrainingProgress `json:"progress"`
	Template    string            `json:"template"`
	Goods       []string          `json:"goods"`   // the goods it is on: staff look for a recipe by the good (§7.3)
	Must        *TrainingMust     `json:"must"`    // they have to learn it (§6.3)
	Signoff     bool              `json:"signoff"` // a trainer checks them after (§6.7)
	Quiz        bool              `json:"quiz"`
}

// TrainingMust is a manual a person has to learn, and by when.
type TrainingMust struct {
	Since   time.Time `json:"since"`
	DueOn   *string   `json:"due_on"`
	Overdue bool      `json:"overdue"`
}

// TrainingShelfCategory is a shelf, in the reader's language.
type TrainingShelfCategory struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameTr string `json:"name_tr,omitempty"`
}

// TrainingShelf is the "学习" tab.
type TrainingShelf struct {
	Manuals    []TrainingShelfItem     `json:"manuals"`
	Categories []TrainingShelfCategory `json:"categories"`
	// the musts not learned yet and the first due of them: the number on
	// the tab and the reminder on clocking in (§8.1)
	MustLeft int     `json:"must_left"`
	NextDue  *string `json:"next_due"`
	// a must not learned yet is due within three days of the store's today:
	// the line on clocking in (the phone's own day may not be the store's)
	DueSoon bool `json:"due_soon"`
	// the exams to take now, the first due day of them, and one due within
	// three days (docs/TRAINING_EXAM_DESIGN.md §9): the number on "学习" is
	// the musts and the exams
	ExamsLeft   int     `json:"exams_left"`
	ExamNextDue *string `json:"exam_next_due"`
	ExamDueSoon bool    `json:"exam_due_soon"`
}

// MyTraining lists the manuals the person may read, newest first, with what
// they have read of each.
func (a *App) MyTraining(ctx context.Context, u *User, lang string) (*TrainingShelf, error) {
	out := &TrainingShelf{Manuals: []TrainingShelfItem{}, Categories: []TrainingShelfCategory{}}
	if err := a.syncTrainingFor(ctx, u); err != nil {
		return nil, err
	}
	if err := a.syncExamsFor(ctx, u); err != nil {
		return nil, err
	}
	var err error
	if out.ExamsLeft, out.ExamNextDue, out.ExamDueSoon, err = examsLeft(ctx, a.DB, u.ID); err != nil {
		return nil, err
	}
	ids, err := a.readableManuals(ctx, u, nil)
	if err != nil || len(ids) == 0 {
		return out, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.branch_id, m.title, m.category_id, m.version, m.published_at, m.published,
			p.version, p.seen, p.at_step, p.watched, p.started_at, p.done_at, m.template,
			x.since, to_char(x.due_on, 'YYYY-MM-DD'), coalesce(x.due_on < (now() AT TIME ZONE xb.timezone)::date, false),
			coalesce(x.due_on <= (now() AT TIME ZONE xb.timezone)::date + 3, false),
			p.again, p.again_note, p.signoff, p.signoff_note, p.quiz_ok
		FROM training_manuals m LEFT JOIN training_progress p ON p.manual_id = m.id AND p.user_id = $2
		LEFT JOIN training_assignments x ON x.manual_id = m.id AND x.user_id = $2 LEFT JOIN branches xb ON xb.id = x.branch_id
		WHERE m.id = ANY($1) ORDER BY m.published_at DESC NULLS LAST, m.id DESC`, ids, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	branchOf := map[int64]int64{}
	cats := map[int64]bool{}
	for rows.Next() {
		var it TrainingShelfItem
		var branch int64
		var raw, watched []byte
		var pv *int
		var seen []int64
		var at *int64
		var started *time.Time
		var done *time.Time
		var since *time.Time
		var due *string
		var overdue, soon bool
		var again []int64
		var againNote, signNote *string
		var signoff *string
		var quizOK *bool
		if err := rows.Scan(&it.ID, &branch, &it.Title, &it.CategoryID, &it.Version, &it.PublishedAt, &raw, &pv, &seen, &at, &watched,
			&started, &done, &it.Template, &since, &due, &overdue, &soon, &again, &againNote, &signoff, &signNote, &quizOK); err != nil {
			return nil, err
		}
		if since != nil {
			it.Must = &TrainingMust{Since: *since, DueOn: due, Overdue: overdue && done == nil}
			if done == nil {
				out.MustLeft++
				out.DueSoon = out.DueSoon || soon
				if due != nil && (out.NextDue == nil || *due < *out.NextDue) {
					out.NextDue = due
				}
			}
		}
		var doc trainingDoc
		_ = json.Unmarshal(raw, &doc)
		it.Steps, it.Kinds = len(doc.Steps), trainingKinds(doc.Steps)
		it.Cover, it.Video = trainingCover(doc.Steps)
		it.Signoff = doc.Signoff
		it.Quiz = doc.Quiz != nil && len(doc.Quiz.Questions) > 0
		if pv != nil {
			it.Progress = &TrainingProgress{Version: *pv, Seen: seen, AtStep: at, StartedAt: *started, DoneAt: done, Done: done != nil,
				Again: again, AgainNote: *againNote, Signoff: signoff, SignoffNote: *signNote, QuizOK: *quizOK}
			if it.Progress.Again == nil {
				it.Progress.Again = []int64{}
			}
			_ = json.Unmarshal(watched, &it.Progress.Watched)
		}
		branchOf[it.ID] = branch
		if it.CategoryID != nil {
			cats[*it.CategoryID] = true
		}
		out.Manuals = append(out.Manuals, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the goods of the person's stores each is on
	goods, err := manualGoods(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	mine := map[int64]bool{}
	for _, r := range u.Roles {
		mine[r.BranchID] = true
	}
	for i, it := range out.Manuals {
		gs := []TrainingGood{}
		for _, g := range goods[it.ID] {
			if mine[g.BranchID] {
				gs = append(gs, g)
			}
		}
		out.Manuals[i].Goods = goodsNames(gs)
	}
	// the titles in the reader's language, store by store
	byBranch := map[int64][]int64{}
	for _, it := range out.Manuals {
		byBranch[branchOf[it.ID]] = append(byBranch[branchOf[it.ID]], it.ID)
	}
	titles := map[int64]string{}
	for b, ids := range byBranch {
		texts := map[trKey]string{}
		for _, it := range out.Manuals {
			if slices.Contains(ids, it.ID) {
				texts[trKey{"training", it.ID, "title"}] = it.Title
			}
		}
		tr, err := a.trainingTexts(ctx, b, lang, texts)
		if err != nil {
			return nil, err
		}
		for k, v := range tr {
			titles[k.id] = v
		}
	}
	for i := range out.Manuals {
		out.Manuals[i].TitleTr = titles[out.Manuals[i].ID]
	}
	if len(cats) == 0 {
		return out, nil
	}
	catIDs := []int64{}
	for id := range cats {
		catIDs = append(catIDs, id)
	}
	crow, err := a.DB.Query(ctx, `SELECT id, branch_id, name FROM training_categories WHERE id = ANY($1) ORDER BY sort, id`, catIDs)
	if err != nil {
		return nil, err
	}
	defer crow.Close()
	catBranch := map[int64]int64{}
	for crow.Next() {
		var c TrainingShelfCategory
		var b int64
		if err := crow.Scan(&c.ID, &b, &c.Name); err != nil {
			return nil, err
		}
		catBranch[c.ID] = b
		out.Categories = append(out.Categories, c)
	}
	if err := crow.Err(); err != nil {
		return nil, err
	}
	for i, c := range out.Categories {
		tr, err := a.trainingTexts(ctx, catBranch[c.ID], lang, map[trKey]string{{"training_category", c.ID, "name"}: c.Name})
		if err != nil {
			return nil, err
		}
		out.Categories[i].NameTr = tr[trKey{"training_category", c.ID, "name"}]
	}
	return out, nil
}

// trKey names one text that is translated: entity, id, field.
type trKey struct {
	entity string
	id     int64
	field  string
}

// trainingTexts gives texts written in a store in the reader's language
// (docs/I18N_SIMPLE_DESIGN.md): the translation when there is one of the
// text as it is now, English when the store turned the reader's language
// off or has no translation yet; nothing for a reader of the store's own
// language. texts are the originals.
func (a *App) trainingTexts(ctx context.Context, branchID int64, lang string, texts map[trKey]string) (map[trKey]string, error) {
	out := map[trKey]string{}
	if !IsLang(lang) || len(texts) == 0 {
		return out, nil
	}
	var from string
	var off []string
	if err := a.DB.QueryRow(ctx, `SELECT menu_lang, menu_langs_off FROM branches WHERE id=$1`, branchID).Scan(&from, &off); err != nil {
		if isNoRows(err) {
			return out, nil
		}
		return nil, err
	}
	if lang == from {
		return out, nil
	}
	want := lang
	if slices.Contains(off, lang) {
		want = "en"
	}
	ids := []int64{}
	for k := range texts {
		ids = append(ids, k.id)
	}
	rows, err := a.DB.Query(ctx, `SELECT entity, entity_id, field, lang, text, status, source_hash FROM content_translations
		WHERE branch_id=$1 AND entity IN ('training', 'training_step', 'training_point', 'training_row', 'training_col', 'training_category',
				'training_quiz', 'training_option', 'training_bank', 'training_bank_option', 'training_exam')
			AND entity_id = ANY($2) AND lang IN ($3, 'en')`, branchID, ids, want)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	have := map[trKey]map[string]Translation{}
	for rows.Next() {
		var t Translation
		var k trKey
		if err := rows.Scan(&k.entity, &k.id, &k.field, &t.Lang, &t.Text, &t.Status, &t.hash); err != nil {
			return nil, err
		}
		if have[k] == nil {
			have[k] = map[string]Translation{}
		}
		have[k][t.Lang] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for k, text := range texts {
		if t, ok := have[k][want]; ok && t.shown(from, text) {
			out[k] = t.Text
		} else if t, ok := have[k]["en"]; ok && from != "en" && t.shown(from, text) {
			out[k] = t.Text
		}
	}
	return out, nil
}

// TrainingRead is a manual as its reader gets it.
type TrainingRead struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Lang        string         `json:"lang"` // the language it was written in
	Version     int            `json:"version"`
	PublishedAt *time.Time     `json:"published_at"`
	Steps       []TrainingStep `json:"steps"`
	// Tr holds the texts in the reader's language: "title", "<step>.title",
	// "<step>.body", "<step>.p<n>" (a key point, from 0), "<step>.c<n>" and
	// "<step>.r<n>" (a column and an ingredient of its table)
	Tr        map[string]string          `json:"tr"`
	Files     map[int64]TrainingFileInfo `json:"files"`
	Progress  *TrainingProgress          `json:"progress"`
	Watermark string                     `json:"watermark"` // what the watermark says, "" when it is off
	Preview   bool                       `json:"preview,omitempty"`
	// the quiz without its answers (§6.6); "q<id>" and "q<id>.o<n>" in Tr
	Quiz *TrainingQuizRead `json:"quiz"`
	// a trainer checks the person after (§6.7); who to look for, while waiting
	Signoff  bool     `json:"signoff"`
	Trainers []string `json:"trainers,omitempty"`
	quiz     *TrainingQuiz
}

// ReadTraining is a published manual the person may read.
func (a *App) ReadTraining(ctx context.Context, u *User, id int64, lang string) (*TrainingRead, error) {
	ids, err := a.readableManuals(ctx, u, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	var r TrainingRead
	var raw []byte
	var branch, merchant int64
	var watermark bool
	if err := a.DB.QueryRow(ctx, `SELECT m.id, m.title, b.menu_lang, m.version, m.published_at, m.published, m.branch_id, m.merchant_id,
			mc.training_watermark
		FROM training_manuals m JOIN branches b ON b.id = m.branch_id JOIN merchants mc ON mc.id = m.merchant_id WHERE m.id=$1`, id).
		Scan(&r.ID, &r.Title, &r.Lang, &r.Version, &r.PublishedAt, &raw, &branch, &merchant, &watermark); err != nil {
		return nil, err
	}
	var doc trainingDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	r.Steps, r.quiz, r.Signoff = doc.Steps, doc.Quiz, doc.Signoff
	if err := a.readerExtras(ctx, &r, branch, merchant, lang); err != nil {
		return nil, err
	}
	if watermark {
		r.Watermark = trainingWatermark(u)
	}
	if r.Progress, err = trainingProgressOf(ctx, a.DB, u.ID, id); err != nil {
		return nil, err
	}
	if p := r.Progress; r.Signoff && p != nil && p.DoneAt != nil && p.Signoff == nil {
		r.Trainers, err = a.trainersOf(ctx, id, u.ID)
	}
	return &r, err
}

// PreviewTraining is a manual's draft as its readers will see it (§6.2
// "预览"), or one of its versions (§6.8).
func (a *App) PreviewTraining(ctx context.Context, u *User, branchID, id int64, lang string, version int) (*TrainingRead, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	m, err := a.manualFor(ctx, a.DB, s, id, false)
	if err != nil {
		return nil, err
	}
	r := &TrainingRead{ID: m.ID, Title: m.Title, Lang: m.Lang, Version: m.Version, PublishedAt: m.PublishedAt, Steps: m.Steps, Preview: true,
		quiz: m.Quiz, Signoff: m.Signoff}
	if version > 0 {
		doc, err := trainingVersionDoc(ctx, a.DB, id, version)
		if err != nil {
			return nil, err
		}
		r.Version, r.Steps, r.quiz, r.Signoff = version, doc.Steps, doc.Quiz, doc.Signoff
	}
	if err := a.readerExtras(ctx, r, m.BranchID, s.merchant, lang); err != nil {
		return nil, err
	}
	var watermark bool
	if err := a.DB.QueryRow(ctx, `SELECT training_watermark FROM merchants WHERE id=$1`, s.merchant).Scan(&watermark); err != nil {
		return nil, err
	}
	if watermark {
		r.Watermark = trainingWatermark(u)
	}
	return r, nil
}

// readerExtras adds the translations and the files.
func (a *App) readerExtras(ctx context.Context, r *TrainingRead, branch, merchant int64, lang string) error {
	if r.Steps == nil {
		r.Steps = []TrainingStep{}
	}
	texts := map[trKey]string{{"training", r.ID, "title"}: r.Title}
	for _, st := range r.Steps {
		texts[trKey{"training_step", st.ID, "title"}] = st.Title
		texts[trKey{"training_step", st.ID, "body"}] = st.Body
		for i, p := range st.Points {
			texts[trKey{"training_point", st.ID<<8 + int64(i), "text"}] = p
		}
		if st.Table != nil {
			for i, c := range st.Table.Cols {
				texts[trKey{"training_col", st.ID<<8 + int64(i), "text"}] = c
			}
			for i, r := range st.Table.Rows {
				texts[trKey{"training_row", st.ID<<8 + int64(i), "text"}] = r.Name
			}
		}
	}
	if r.quiz != nil {
		for _, x := range r.quiz.Questions {
			texts[trKey{"training_quiz", x.ID, "text"}] = x.Text
			for i, o := range x.Options {
				texts[trKey{"training_option", x.ID<<8 + int64(i), "text"}] = o
			}
		}
	}
	r.Quiz = quizForReader(r.quiz)
	tr, err := a.trainingTexts(ctx, branch, lang, texts)
	if err != nil {
		return err
	}
	r.Tr = map[string]string{}
	for k, v := range tr {
		switch k.entity {
		case "training":
			r.Tr["title"] = v
		case "training_step":
			r.Tr[strconv.FormatInt(k.id, 10)+"."+k.field] = v
		case "training_point":
			r.Tr[strconv.FormatInt(k.id>>8, 10)+".p"+strconv.FormatInt(k.id&0xff, 10)] = v
		case "training_col":
			r.Tr[strconv.FormatInt(k.id>>8, 10)+".c"+strconv.FormatInt(k.id&0xff, 10)] = v
		case "training_row":
			r.Tr[strconv.FormatInt(k.id>>8, 10)+".r"+strconv.FormatInt(k.id&0xff, 10)] = v
		case "training_quiz":
			r.Tr["q"+strconv.FormatInt(k.id, 10)] = v
		case "training_option":
			r.Tr["q"+strconv.FormatInt(k.id>>8, 10)+".o"+strconv.FormatInt(k.id&0xff, 10)] = v
		}
	}
	r.Files, err = a.trainingFileInfos(ctx, a.DB, merchant, docFiles(trainingDoc{Steps: r.Steps, Quiz: r.quiz}))
	return err
}

// trainingWatermark is what the watermark says: the reader's name and the
// last four digits of their phone (§13); the page adds the day.
func trainingWatermark(u *User) string {
	w := u.DisplayName
	digits := []rune{}
	for _, c := range u.Phone {
		if c >= '0' && c <= '9' {
			digits = append(digits, c)
		}
	}
	if len(digits) >= 4 {
		w += " · " + string(digits[len(digits)-4:])
	}
	return w
}

func trainingProgressOf(ctx context.Context, q Querier, userID, manualID int64) (*TrainingProgress, error) {
	p := &TrainingProgress{}
	var watched []byte
	err := q.QueryRow(ctx, `SELECT p.version, p.seen, p.at_step, p.watched, p.started_at, p.done_at, p.quiz_best, p.quiz_tries, p.quiz_ok,
			p.signoff, p.signoff_note, p.signoff_at, coalesce(nullif(s.display_name, ''), s.username, ''), p.again, p.again_note
		FROM training_progress p LEFT JOIN users s ON s.id = p.signoff_by WHERE p.user_id=$1 AND p.manual_id=$2`,
		userID, manualID).Scan(&p.Version, &p.Seen, &p.AtStep, &watched, &p.StartedAt, &p.DoneAt, &p.QuizBest, &p.QuizTries, &p.QuizOK,
		&p.Signoff, &p.SignoffNote, &p.SignoffAt, &p.SignoffBy, &p.Again, &p.AgainNote)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.Done = p.DoneAt != nil
	if err := json.Unmarshal(watched, &p.Watched); err != nil {
		return nil, err
	}
	if p.Seen == nil {
		p.Seen = []int64{}
	}
	if p.Again == nil {
		p.Again = []int64{}
	}
	return p, nil
}

// TrainingNote is what the reader reports as they read: the step they are on,
// the seconds they spent since the last report, the part of a video they
// watched.
type TrainingNote struct {
	Step    int64            `json:"step"`
	Seconds int              `json:"seconds"`
	Video   *TrainingWatched `json:"video"`
}

// TrainingWatched is a part of a video watched, in seconds.
type TrainingWatched struct {
	File int64   `json:"file"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

// trainingVideoShare is how much of each video counts as watched (§8.2, Q9).
const trainingVideoShare = 0.9

// NoteTraining records what the person read (§6.5, §8): the step seen, where
// they are, a part of a video, and the day's view.
func (a *App) NoteTraining(ctx context.Context, u *User, id int64, in TrainingNote) (*TrainingProgress, error) {
	ids, err := a.readableManuals(ctx, u, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	in.Seconds = min(max(in.Seconds, 0), 600)
	var out *TrainingProgress
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		var version int
		if err := tx.QueryRow(ctx, `SELECT published, version FROM training_manuals WHERE id=$1`, id).Scan(&raw, &version); err != nil {
			return err
		}
		var doc trainingDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return err
		}
		i := slices.IndexFunc(doc.Steps, func(st TrainingStep) bool { return st.ID == in.Step })
		if i < 0 {
			return ErrValidation("the manual has no such step")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO training_progress (user_id, manual_id, version) VALUES ($1,$2,$3)
			ON CONFLICT DO NOTHING`, u.ID, id, version); err != nil {
			return err
		}
		p, err := trainingProgressOfLocked(ctx, tx, u.ID, id)
		if err != nil {
			return err
		}
		if !slices.Contains(p.Seen, in.Step) {
			p.Seen = append(p.Seen, in.Step)
		}
		if p.Watched == nil {
			p.Watched = map[string][][2]float64{}
		}
		if v := in.Video; v != nil {
			st := doc.Steps[i]
			if st.Media == nil || st.Media.Kind != "video" || st.Media.File != v.File {
				return ErrValidation("the step shows no such video")
			}
			var secs int
			if err := tx.QueryRow(ctx, `SELECT coalesce(seconds, 0) FROM training_files WHERE id=$1`, v.File).Scan(&secs); err != nil {
				return err
			}
			from, to := math.Max(0, v.From), math.Min(float64(secs), v.To)
			if to > from && !math.IsNaN(from) && !math.IsNaN(to) {
				key := strconv.FormatInt(v.File, 10)
				p.Watched[key] = mergeRanges(append(p.Watched[key], [2]float64{from, to}))
			}
		}
		watched, _ := json.Marshal(p.Watched)
		if _, err := tx.Exec(ctx, `UPDATE training_progress SET seen=$3, at_step=$4, watched=$5, version=$6, updated_at=now()
			WHERE user_id=$1 AND manual_id=$2`, u.ID, id, p.Seen, in.Step, watched, version); err != nil {
			return err
		}
		// the day is the store's (where the manual was written)
		if _, err := tx.Exec(ctx, `INSERT INTO training_views (user_id, manual_id, day, seen, seconds)
				SELECT $1, $2, (now() AT TIME ZONE b.timezone)::date, ARRAY[$3::bigint], $4
				FROM training_manuals m JOIN branches b ON b.id = m.branch_id WHERE m.id = $2
			ON CONFLICT (user_id, manual_id, day) DO UPDATE SET seconds = training_views.seconds + excluded.seconds, last_at = now(),
				seen = CASE WHEN $3 = ANY(training_views.seen) THEN training_views.seen ELSE training_views.seen || $3::bigint END`,
			u.ID, id, in.Step, in.Seconds); err != nil {
			return err
		}
		out, err = trainingProgressOf(ctx, tx, u.ID, id)
		return err
	})
	return out, err
}

func trainingProgressOfLocked(ctx context.Context, tx pgx.Tx, userID, manualID int64) (*TrainingProgress, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM training_progress WHERE user_id=$1 AND manual_id=$2 FOR UPDATE`, userID, manualID); err != nil {
		return nil, err
	}
	return trainingProgressOf(ctx, tx, userID, manualID)
}

// mergeRanges joins parts of a video that touch or overlap.
func mergeRanges(in [][2]float64) [][2]float64 {
	sort.Slice(in, func(i, j int) bool { return in[i][0] < in[j][0] })
	out := [][2]float64{}
	for _, r := range in {
		if n := len(out); n > 0 && r[0] <= out[n-1][1]+1 {
			out[n-1][1] = math.Max(out[n-1][1], r[1])
			continue
		}
		out = append(out, r)
	}
	return out
}

// rangesWithin is how much of from to to the parts watched cover.
func rangesWithin(rs [][2]float64, from, to float64) float64 {
	t := 0.0
	for _, r := range rs {
		if a, b := math.Max(r[0], from), math.Min(r[1], to); b > a {
			t += b - a
		}
	}
	return t
}

// clipOf is the part of a video a step shows, in seconds: all of it, or
// From to To (§5.3).
func clipOf(m *TrainingMedia, secs int) (float64, float64) {
	from, to := float64(m.From)/1000, float64(secs)
	if m.To > 0 {
		to = math.Min(to, float64(m.To)/1000)
	}
	return math.Min(from, to), to
}

// TrainingDone is "我学会了" (§8.2, Q9): every step seen, 90% of every video
// watched, and the quiz passed when there is one (§6.6).
func (a *App) TrainingDone(ctx context.Context, u *User, id int64) (*TrainingProgress, error) {
	ids, err := a.readableManuals(ctx, u, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	var out *TrainingProgress
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		doc, version, err := publishedTraining(ctx, tx, id)
		if err != nil {
			return err
		}
		p, err := trainingProgressOfLocked(ctx, tx, u.ID, id)
		if err != nil {
			return err
		}
		if err := checkTrainingRead(ctx, tx, doc, p); err != nil {
			return err
		}
		if doc.Quiz != nil && len(doc.Quiz.Questions) > 0 && !p.QuizOK {
			return Err(http.StatusConflict, "TRAINING_QUIZ", "pass the quiz first")
		}
		if err := markTrainingDone(ctx, tx, u.ID, id, version); err != nil {
			return err
		}
		out, err = trainingProgressOf(ctx, tx, u.ID, id)
		return err
	})
	return out, err
}

// checkTrainingRead says whether every step was seen and every video watched.
func checkTrainingRead(ctx context.Context, tx pgx.Tx, doc trainingDoc, p *TrainingProgress) error {
	if p == nil {
		p = &TrainingProgress{Seen: []int64{}}
	}
	if missing := trainingMissing(doc, p); len(missing) > 0 {
		return ErrD(http.StatusConflict, "TRAINING_NOT_READ", "some steps have not been read yet", map[string]any{"steps": missing})
	}
	for i, st := range doc.Steps {
		if st.Media == nil || st.Media.Kind != "video" {
			continue
		}
		var secs int
		if err := tx.QueryRow(ctx, `SELECT coalesce(seconds, 0) FROM training_files WHERE id=$1`, st.Media.File).Scan(&secs); err != nil {
			return err
		}
		// a step that shows a part of a video asks for that part (§5.3)
		from, to := clipOf(st.Media, secs)
		got := rangesWithin(p.Watched[strconv.FormatInt(st.Media.File, 10)], from, to)
		if to > from && got < trainingVideoShare*(to-from)-1 {
			return ErrD(http.StatusConflict, "TRAINING_VIDEO", "watch the video of the step to the end first",
				map[string]any{"step": i + 1, "watched": math.Round(got), "seconds": math.Round(to - from)})
		}
	}
	return nil
}
