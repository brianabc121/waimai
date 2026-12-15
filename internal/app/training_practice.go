package app

// Training exams, the first batch (docs/TRAINING_EXAM_DESIGN.md §6):
// practice, like a driving-test app. A person gets every question they may
// practise with its answer (practice shows it as soon as they pick, and works
// offline, §6.6), and what they did with each; the page picks the questions
// of a mode (in order, at random, a chapter, the wrong book, the starred,
// reciting) and sends the answers back, many at a time when it was offline.

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// answers sent at once (a phone back online sends what it kept)
	practiceAnswersMax = 500
	// an answer kept offline longer than this counts as given when it is sent
	practiceKeepDays = 30
)

// PracticeChapter is a chapter of practice: a manual, or a merchant's
// questions of no manual ("其他").
type PracticeChapter struct {
	Key    string `json:"key"` // m<manual>, o<merchant>
	Manual int64  `json:"manual,omitempty"`
	Title  string `json:"title"` // "" for "其他": the page names it
	// right answers in a row that take a question out of the wrong book
	Clear int `json:"clear"`
}

// PracticeQuestion is a question to practise, with its answer.
type PracticeQuestion struct {
	Key     string   `json:"key"`
	Chapter string   `json:"chapter"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Picture int64    `json:"picture,omitempty"`
	Options []string `json:"options"`
	Answer  []int    `json:"answer"`
	Explain string   `json:"explain,omitempty"`
	// the step of the chapter's manual that tells it: its number and title
	Step      int64  `json:"step,omitempty"`
	StepN     int    `json:"step_n,omitempty"`
	StepTitle string `json:"step_title,omitempty"`
}

// PracticeMine is what a person did with a question.
type PracticeMine struct {
	Answered  int        `json:"answered"`
	Rights    int        `json:"rights"`
	LastRight *bool      `json:"last_right,omitempty"`
	Book      bool       `json:"book"`   // in the wrong book
	Misses    int        `json:"misses"` // wrong how often
	Streak    int        `json:"streak"` // right in a row since it went in the book
	WrongAt   *time.Time `json:"wrong_at,omitempty"`
	Star      bool       `json:"star"`
	LastAt    *time.Time `json:"last_at,omitempty"`
}

// TrainingPractice is what a person practises.
type TrainingPractice struct {
	Chapters  []PracticeChapter  `json:"chapters"`
	Questions []PracticeQuestion `json:"questions"`
	// the texts in the person's language: "<key>", "<key>.o<n>" (an option,
	// from 0), "<key>.x" (the explanation), "<chapter>" (a manual's title),
	// "s<step>" (a step's title)
	Tr        map[string]string          `json:"tr"`
	Files     map[int64]TrainingFileInfo `json:"files"`
	Mine      map[string]PracticeMine    `json:"mine"`
	Watermark string                     `json:"watermark"`
	// the store's hardest (§6.1 "易错题"), the day's three (§6.4), the last
	// mock exams (§6.5)
	Hard  []string       `json:"hard"`
	Daily *PracticeDaily `json:"daily"`
	Mocks []MockScore    `json:"mocks"`
}

// Practice is everything the person may practise (§6.1).
func (a *App) Practice(ctx context.Context, u *User, lang string) (*TrainingPractice, error) {
	pool, manuals, err := a.practicePool(ctx, u)
	if err != nil {
		return nil, err
	}
	out := &TrainingPractice{Chapters: []PracticeChapter{}, Questions: []PracticeQuestion{}, Tr: map[string]string{},
		Files: map[int64]TrainingFileInfo{}, Mine: map[string]PracticeMine{}}
	merchants := map[int64]bool{}
	for _, q := range pool {
		merchants[q.Merchant] = true
	}
	clear, watermark, err := merchantPractice(ctx, a.DB, merchants)
	if err != nil {
		return nil, err
	}
	if watermark {
		out.Watermark = trainingWatermark(u)
	}
	// the chapters that have questions, in the pool's order
	titles := map[string]poolManual{}
	for _, m := range manuals {
		titles["m"+strconv.FormatInt(m.ID, 10)] = m
	}
	seen := map[string]bool{}
	texts := map[int64]map[trKey]string{} // by the store that wrote them
	text := func(branch int64, k trKey, v string) {
		if v == "" {
			return
		}
		if texts[branch] == nil {
			texts[branch] = map[trKey]string{}
		}
		texts[branch][k] = v
	}
	pics := map[int64][]int64{}
	for _, q := range pool {
		ck := q.chapterKey()
		if !seen[ck] {
			seen[ck] = true
			c := PracticeChapter{Key: ck, Manual: q.Manual, Clear: clear[q.Merchant]}
			if m, ok := titles[ck]; ok {
				c.Title = m.Title
				text(m.Branch, trKey{"training", m.ID, "title"}, m.Title)
			}
			out.Chapters = append(out.Chapters, c)
		}
		opts := q.Q.Options
		if opts == nil {
			opts = []string{}
		}
		pq := PracticeQuestion{Key: q.Key, Chapter: ck, Kind: q.Q.Kind, Text: q.Q.Text, Picture: q.Q.Picture,
			Options: opts, Answer: q.Q.Answer, Explain: q.Q.Explain}
		// a step not published yet is not there to read
		if m, ok := titles[ck]; ok && q.Q.Step != 0 {
			if i := slices.IndexFunc(m.Steps, func(st TrainingStep) bool { return st.ID == q.Q.Step }); i >= 0 {
				pq.Step, pq.StepN, pq.StepTitle = q.Q.Step, i+1, m.Steps[i].Title
				text(m.Branch, trKey{"training_step", q.Q.Step, "title"}, m.Steps[i].Title)
			}
		}
		out.Questions = append(out.Questions, pq)
		entity, option := "training_bank", "training_bank_option"
		if q.Source == "quiz" {
			entity, option = "training_quiz", "training_option"
		}
		text(q.Branch, trKey{entity, q.Q.ID, "text"}, q.Q.Text)
		text(q.Branch, trKey{entity, q.Q.ID, "explain"}, q.Q.Explain)
		for i, o := range q.Q.Options {
			text(q.Branch, trKey{option, q.Q.ID<<8 + int64(i), "text"}, o)
		}
		if q.Q.Picture != 0 {
			pics[q.Merchant] = append(pics[q.Merchant], q.Q.Picture)
		}
	}
	for branch, t := range texts {
		tr, err := a.trainingTexts(ctx, branch, lang, t)
		if err != nil {
			return nil, err
		}
		for k, v := range tr {
			id := strconv.FormatInt(k.id, 10)
			switch k.entity {
			case "training":
				out.Tr["m"+id] = v
			case "training_step":
				out.Tr["s"+id] = v
			case "training_quiz", "training_bank":
				key := "q" + id
				if k.entity == "training_bank" {
					key = "b" + id
				}
				if k.field == "explain" {
					key += ".x"
				}
				out.Tr[key] = v
			case "training_option", "training_bank_option":
				key := "q"
				if k.entity == "training_bank_option" {
					key = "b"
				}
				out.Tr[key+strconv.FormatInt(k.id>>8, 10)+".o"+strconv.FormatInt(k.id&0xff, 10)] = v
			}
		}
	}
	for merchant, ids := range pics {
		files, err := a.trainingFileInfos(ctx, a.DB, merchant, ids)
		if err != nil {
			return nil, err
		}
		for id, f := range files {
			out.Files[id] = f
		}
	}
	mine, err := practiceMine(ctx, a.DB, u.ID, nil)
	if err != nil {
		return nil, err
	}
	for _, q := range pool {
		if m, ok := mine[q.Key]; ok {
			out.Mine[q.Key] = m
		}
	}
	if err := a.practiceMore(ctx, u, out, pool); err != nil {
		return nil, err
	}
	return out, nil
}

// merchantPractice reads the merchants' practice settings: the right answers
// in a row that clear the wrong book, and whether any puts a watermark.
func merchantPractice(ctx context.Context, q Querier, merchants map[int64]bool) (map[int64]int, bool, error) {
	ids := make([]int64, 0, len(merchants))
	for id := range merchants {
		ids = append(ids, id)
	}
	rows, err := q.Query(ctx, `SELECT id, training_wrong_clear, training_watermark FROM merchants WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	clear := map[int64]int{}
	watermark := false
	for rows.Next() {
		var id int64
		var n int
		var w bool
		if err := rows.Scan(&id, &n, &w); err != nil {
			return nil, false, err
		}
		clear[id] = n
		watermark = watermark || w
	}
	return clear, watermark, rows.Err()
}

// practiceMine reads what a person did with questions (keys; nil for all).
func practiceMine(ctx context.Context, q Querier, userID int64, keys []string) (map[string]PracticeMine, error) {
	rows, err := q.Query(ctx, `SELECT qkey, answered, rights, last_right, in_book, misses, streak, wrong_at, starred, last_at
		FROM training_person_questions WHERE user_id=$1 AND ($2::text[] IS NULL OR qkey = ANY($2))`, userID, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PracticeMine{}
	for rows.Next() {
		var k string
		var m PracticeMine
		if err := rows.Scan(&k, &m.Answered, &m.Rights, &m.LastRight, &m.Book, &m.Misses, &m.Streak, &m.WrongAt, &m.Star, &m.LastAt); err != nil {
			return nil, err
		}
		out[k] = m
	}
	return out, rows.Err()
}

// PracticeAnswer is a question answered in practice.
type PracticeAnswer struct {
	Key    string    `json:"key"`
	Picked []int     `json:"picked"`
	At     time.Time `json:"at"` // when, on the phone
}

// PracticeAnswers takes answers given in practice, as they come or kept
// offline (§6.6). A right answer counts towards taking a question out of the
// wrong book; a wrong one puts it in (§6.3). An answer sent again (the phone
// did not hear back) counts once: it is no later than the last one taken.
// Answers to questions the person may no longer practise are dropped.
func (a *App) PracticeAnswers(ctx context.Context, u *User, in []PracticeAnswer) (map[string]PracticeMine, error) {
	if len(in) > practiceAnswersMax {
		return nil, ErrValidation("at most " + strconv.Itoa(practiceAnswersMax) + " answers at once")
	}
	pool, _, err := a.practicePool(ctx, u)
	if err != nil {
		return nil, err
	}
	byKey := map[string]bankQuestion{}
	merchants := map[int64]bool{}
	branches := []int64{}
	for _, q := range pool {
		byKey[q.Key] = q
		merchants[q.Merchant] = true
		branches = append(branches, q.Branch)
	}
	clear, _, err := merchantPractice(ctx, a.DB, merchants)
	if err != nil {
		return nil, err
	}
	zones := map[int64]string{}
	rows, err := a.DB.Query(ctx, `SELECT id, timezone FROM branches WHERE id = ANY($1)`, branches)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var tz string
		if err := rows.Scan(&id, &tz); err != nil {
			rows.Close()
			return nil, err
		}
		zones[id] = tz
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	answers := []PracticeAnswer{}
	keys := []string{}
	// an answer whose time cannot be right (none, ahead, too old) is put at
	// now, each one a microsecond after the one before: two answers to one
	// question both count, in the order sent (review 5b80f72 B17a-3)
	fixed := 0
	for _, x := range in {
		if _, ok := byKey[x.Key]; !ok {
			continue
		}
		if x.At.IsZero() || x.At.After(now) || x.At.Before(now.AddDate(0, 0, -practiceKeepDays)) {
			x.At = now.Add(time.Duration(fixed) * time.Microsecond)
			fixed++
		}
		answers = append(answers, x)
		keys = append(keys, x.Key)
	}
	sort.SliceStable(answers, func(i, j int) bool { return answers[i].At.Before(answers[j].At) })
	slices.Sort(keys)
	keys = slices.Compact(keys)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		stats := map[statKey][2]int{}
		for _, x := range answers {
			q := byKey[x.Key]
			right := rightAnswer(q.Q, x.Picked)
			n := clear[q.Merchant]
			if n == 0 {
				n = wrongClearDefault
			}
			var took bool
			// right: one more in a row, out of the book at n; wrong: in the
			// book, from naught again
			if err := tx.QueryRow(ctx, `INSERT INTO training_person_questions AS p (user_id, merchant_id, qkey, answered, rights, last_right,
					last_at, in_book, misses, streak, wrong_at)
				VALUES ($1, $2, $3, 1, CASE WHEN $4 THEN 1 ELSE 0 END, $4, $5, NOT $4, CASE WHEN $4 THEN 0 ELSE 1 END, 0,
					CASE WHEN $4 THEN NULL ELSE $5::timestamptz END)
				ON CONFLICT (user_id, qkey) DO UPDATE SET merchant_id = EXCLUDED.merchant_id, answered = p.answered + 1,
					rights = p.rights + EXCLUDED.rights, last_right = $4, last_at = $5,
					in_book = CASE WHEN NOT $4 THEN true WHEN p.in_book AND p.streak + 1 >= $6 THEN false ELSE p.in_book END,
					streak = CASE WHEN NOT $4 OR NOT p.in_book OR p.streak + 1 >= $6 THEN 0 ELSE p.streak + 1 END,
					misses = p.misses + EXCLUDED.misses, wrong_at = coalesce(EXCLUDED.wrong_at, p.wrong_at)
				WHERE p.last_at IS NULL OR p.last_at < $5
				RETURNING true`, u.ID, q.Merchant, q.Key, right, x.At, n).Scan(&took); err != nil {
				if isNoRows(err) {
					continue // sent before
				}
				return err
			}
			rights := 0
			if right {
				rights = 1
			}
			day := practiceDay(x.At, zones[q.Branch])
			k := statKey{q.Merchant, q.Key, day}
			c := stats[k]
			c[0]++
			c[1] += rights
			stats[k] = c
			if _, err := tx.Exec(ctx, `INSERT INTO training_practice_days (user_id, merchant_id, day, answered, rights) VALUES ($1, $2, $3, 1, $4)
				ON CONFLICT (user_id, merchant_id, day) DO UPDATE SET answered = training_practice_days.answered + 1,
					rights = training_practice_days.rights + EXCLUDED.rights`, u.ID, q.Merchant, day, rights); err != nil {
				return err
			}
		}
		// the store's counts last, in the order of the keys, as an exam
		// handed in writes them (review 5b80f72 B17a-4)
		return writeQuestionStats(ctx, tx, stats)
	})
	if err != nil {
		return nil, err
	}
	return practiceMine(ctx, a.DB, u.ID, keys)
}

// statKey is a row of the store's counts of a question: merchant, question,
// day.
type statKey struct {
	merchant int64
	key, day string
}

// writeQuestionStats adds tries and rights to the store's counts, in the
// order of merchant, question and day.
func writeQuestionStats(ctx context.Context, tx pgx.Tx, stats map[statKey][2]int) error {
	keys := slices.Collect(maps.Keys(stats))
	slices.SortFunc(keys, func(x, y statKey) int {
		return cmp.Or(cmp.Compare(x.merchant, y.merchant), strings.Compare(x.key, y.key), strings.Compare(x.day, y.day))
	})
	for _, k := range keys {
		c := stats[k]
		if _, err := tx.Exec(ctx, `INSERT INTO training_question_stats (merchant_id, qkey, day, tries, rights) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (merchant_id, qkey, day) DO UPDATE SET tries = training_question_stats.tries + EXCLUDED.tries,
				rights = training_question_stats.rights + EXCLUDED.rights`, k.merchant, k.key, k.day, c[0], c[1]); err != nil {
			return err
		}
	}
	return nil
}

// PracticeMark stars a question or takes it off, or takes it out of the wrong
// book by hand (§6.3).
func (a *App) PracticeMark(ctx context.Context, u *User, key string, star *bool, out bool) (*PracticeMine, error) {
	pool, _, err := a.practicePool(ctx, u)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(pool, func(q bankQuestion) bool { return q.Key == key })
	if i < 0 {
		return nil, ErrNotFound
	}
	starred := star != nil && *star
	if _, err := a.DB.Exec(ctx, `INSERT INTO training_person_questions AS p (user_id, merchant_id, qkey, starred) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, qkey) DO UPDATE SET starred = CASE WHEN $5 THEN $4 ELSE p.starred END,
			in_book = p.in_book AND NOT $6, streak = CASE WHEN $6 THEN 0 ELSE p.streak END`,
		u.ID, pool[i].Merchant, key, starred, star != nil, out); err != nil {
		return nil, err
	}
	mine, err := practiceMine(ctx, a.DB, u.ID, []string{key})
	if err != nil {
		return nil, err
	}
	m := mine[key]
	return &m, nil
}
