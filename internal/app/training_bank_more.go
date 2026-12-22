package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Training exams, the third batch's second half (docs/TRAINING_EXAM_DESIGN.md
// §5.1, §8.2): questions from an Excel sheet (read first, then taken), AI
// drafts that count only once looked at, an exam's analysis (the scores
// and the questions most got wrong), and what a sheet of the scores needs.

const (
	bankImportMax = 500
	bankAIManuals = 5 // manuals at one ask
	bankAIN       = 5 // questions of each
	examWorstN    = 5
)

// ---- Excel (§5.1 3) ----

// the columns of a sheet of questions, by the header words it may use
var bankImportCols = map[string][]string{
	"chapter":   {"章节", "章節", "手册", "手冊", "chapter", "manual"},
	"kind":      {"题型", "題型", "kind", "type"},
	"text":      {"题目", "題目", "question", "text"},
	"a":         {"选项A", "選項A", "option a", "a"},
	"b":         {"选项B", "選項B", "option b", "b"},
	"c":         {"选项C", "選項C", "option c", "c"},
	"d":         {"选项D", "選項D", "option d", "d"},
	"e":         {"选项E", "選項E", "option e", "e"},
	"f":         {"选项F", "選項F", "option f", "f"},
	"answer":    {"答案", "answer"},
	"explain":   {"解析", "explanation", "explain", "why"},
	"exam_only": {"只考不练", "只考不練", "exam only", "examonly"},
}

var bankKindWords = map[string]string{
	"判断": "yesno", "判断题": "yesno", "判斷": "yesno", "判斷題": "yesno", "对错": "yesno", "是非": "yesno", "yesno": "yesno",
	"yes/no": "yesno", "truefalse": "yesno", "true/false": "yesno", "tf": "yesno",
	"单选": "one", "单选题": "one", "單選": "one", "單選題": "one", "one": "one", "single": "one", "singlechoice": "one",
	"多选": "many", "多选题": "many", "多選": "many", "多選題": "many", "many": "many", "multiple": "many", "multiplechoice": "many",
}

var (
	bankYes = []string{"对", "對", "正确", "正確", "是", "√", "✓", "✔", "t", "true", "yes", "y", "a", "o", "○", "right"}
	bankNo  = []string{"错", "錯", "错误", "錯誤", "否", "×", "✗", "✘", "x", "f", "false", "no", "n", "b", "wrong"}
	// "只考不练": yes
	bankTrue = []string{"是", "对", "對", "√", "✓", "✔", "1", "true", "yes", "y"}
)

// bankRowErrors are why a row of questions cannot be taken.
var bankRowErrors = map[string]string{
	"chapter": "no manual of yours has this title (leave it empty, or 其他, for no manual)",
	"kind":    "kind: 判断, 单选 or 多选",
	"text":    "the question is empty or too long",
	"options": "单选 and 多选 have 2 to 6 options, each at most 80 characters, none empty between",
	"answer":  "answer: 对 or 错 for 判断; letters of the options (A, AC) for 单选 and 多选, one letter for 单选",
	"explain": "the explanation is longer than 300 characters",
	"twice":   "the same question as a row above",
}

// BankImportRow is one row of a sheet of questions: what it says, and what
// it becomes (new; same: the chapter has it already, left out) or why not.
type BankImportRow struct {
	Row      int      `json:"row"`
	Chapter  string   `json:"chapter"`
	Manual   int64    `json:"manual"` // 0: 其他
	Kind     string   `json:"kind,omitempty"`
	Text     string   `json:"text"`
	Options  []string `json:"options,omitempty"`
	Answer   []int    `json:"answer,omitempty"`
	Explain  string   `json:"explain,omitempty"`
	ExamOnly bool     `json:"exam_only,omitempty"`
	Result   string   `json:"result"`
	Code     string   `json:"code,omitempty"`
	Error    string   `json:"error,omitempty"`
}

func (r *BankImportRow) fail(code string, err error) {
	r.Result, r.Code = "error", code
	if err != nil {
		r.Error = errText(err)
	} else {
		r.Error = bankRowErrors[code]
	}
}

// BankImport is a sheet read (Done false) or taken (Done true).
type BankImport struct {
	Rows   []BankImportRow `json:"rows"`
	Counts map[string]int  `json:"counts"`
	Done   bool            `json:"done"`
}

// sameText compares two questions' words as people see them.
func sameText(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// bankAnswer reads the answer column.
func bankAnswer(kind, s string, n int) ([]int, bool) {
	w := strings.ToLower(strings.TrimSpace(s))
	if kind == "yesno" {
		switch {
		case slices.Contains(bankYes, w):
			return []int{0}, true
		case slices.Contains(bankNo, w):
			return []int{1}, true
		}
		return nil, false
	}
	out := []int{}
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= 'A' && r <= 'F':
			k := int(r - 'A')
			if k >= n {
				return nil, false
			}
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		case strings.ContainsRune(" ,，、;；/+&和", r):
		default:
			return nil, false
		}
	}
	slices.Sort(out)
	if len(out) == 0 || (kind == "one" && len(out) != 1) {
		return nil, false
	}
	return out, true
}

// ImportBankSheet reads a sheet of questions (apply false) or takes its good
// rows into the bank (apply true): each a question written in the bank,
// from Excel. A row whose question its chapter has already is left out.
func (a *App) ImportBankSheet(ctx context.Context, u *User, branchID int64, content []byte, apply bool) (*BankImport, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if len(s.manage) == 0 {
		return nil, errForbiddenTraining
	}
	rows, lines, col, err := a.readSheet(ctx, content, bankImportCols, "kind", "text", "answer")
	if err != nil {
		return nil, err
	}
	if len(rows) > bankImportMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d rows at a time", bankImportMax))
	}
	bank, err := a.TrainingBankOf(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	// the chapters by title (the first one the person writes in), and what each has
	byTitle := map[string]BankChapter{}
	for _, c := range bank.Chapters {
		if c.ID == 0 {
			continue
		}
		k := sameText(c.Title)
		if was, ok := byTitle[k]; !ok || (!was.Editable && c.Editable) {
			byTitle[k] = c
		}
	}
	// what the bank has: an AI draft not taken in is not (review 5b80f72
	// B17a-16)
	have := map[string]bool{}
	for _, q := range bank.Questions {
		if !q.Draft {
			have[strconv.FormatInt(q.Chapter, 10)+"|"+sameText(q.Text)] = true
		}
	}
	out := &BankImport{Rows: []BankImportRow{}}
	seen := map[string]bool{}
	for i, cells := range rows {
		r := BankImportRow{Row: lines[i], Chapter: cellOf(cells, col, "chapter"), Text: oneLine(cellOf(cells, col, "text")),
			Explain: strings.TrimSpace(cellOf(cells, col, "explain"))}
		r.ExamOnly = slices.Contains(bankTrue, strings.ToLower(cellOf(cells, col, "exam_only")))
		ch := sameText(r.Chapter)
		switch {
		case ch == "" || ch == "其他" || ch == "others" || ch == "other":
			if !bank.Others {
				r.fail("chapter", errForbiddenTraining)
			}
		default:
			c, ok := byTitle[ch]
			if !ok {
				r.fail("chapter", nil)
			} else if !c.Editable {
				r.fail("chapter", errForbiddenTraining)
			} else {
				r.Manual = c.ID
			}
		}
		if r.Result == "" {
			r.Kind = bankKindWords[normHeader(cellOf(cells, col, "kind"))]
			if r.Kind == "" {
				r.fail("kind", nil)
			}
		}
		if r.Result == "" && (r.Text == "" || utf8.RuneCountInString(r.Text) > trainingQuestionMax) {
			r.fail("text", nil)
		}
		if r.Result == "" && r.Kind != "yesno" {
			gap := false
			for _, k := range []string{"a", "b", "c", "d", "e", "f"} {
				o := oneLine(cellOf(cells, col, k))
				if o == "" {
					gap = true
					continue
				}
				if gap || utf8.RuneCountInString(o) > trainingOptionMax {
					r.fail("options", nil)
					break
				}
				r.Options = append(r.Options, o)
			}
			if r.Result == "" && len(r.Options) < 2 {
				r.fail("options", nil)
			}
		}
		if r.Result == "" {
			var ok bool
			if r.Answer, ok = bankAnswer(r.Kind, cellOf(cells, col, "answer"), len(r.Options)); !ok {
				r.fail("answer", nil)
			}
		}
		if r.Result == "" && utf8.RuneCountInString(r.Explain) > trainingExplainMax {
			r.fail("explain", nil)
		}
		if r.Result == "" {
			k := strconv.FormatInt(r.Manual, 10) + "|" + sameText(r.Text)
			switch {
			case seen[k]:
				r.fail("twice", nil)
			case have[k]:
				r.Result = "same"
			default:
				seen[k], r.Result = true, "new"
			}
		}
		out.Rows = append(out.Rows, r)
	}
	if apply {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			// looked at again in the transaction: the same file sent twice
			// at once adds its questions once (review 5b80f72 B17a-16)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(19313, $1::int)`, s.merchant); err != nil {
				return err
			}
			now := map[string]bool{}
			if err := rowsEach(ctx, tx, `SELECT coalesce(manual_id, 0), text FROM training_bank_questions
				WHERE merchant_id = $1 AND status = 'live' AND deleted_at IS NULL`, []any{s.merchant}, func(row pgx.Rows) error {
				var m int64
				var text string
				if err := row.Scan(&m, &text); err != nil {
					return err
				}
				now[strconv.FormatInt(m, 10)+"|"+sameText(text)] = true
				return nil
			}); err != nil {
				return err
			}
			for i := range out.Rows {
				r := &out.Rows[i]
				k := strconv.FormatInt(r.Manual, 10) + "|" + sameText(r.Text)
				if r.Result == "same" && !now[k] {
					r.Result = "new" // gone meanwhile: back in
				}
				if r.Result == "new" && now[k] {
					r.Result = "same"
				}
				if r.Result != "new" {
					continue
				}
				// once: a second row with the same words stays "same"
				// (review 21f1e0c B17a…B22a-11: two rows both "same" whose
				// question went meanwhile both came in)
				now[k] = true
				x, err := a.cleanBankInput(ctx, tx, s, BankQuestionInput{Chapter: r.Manual, Kind: r.Kind, Text: r.Text, Options: r.Options,
					Answer: r.Answer, Explain: r.Explain})
				if err != nil {
					r.fail("other", err)
					continue
				}
				if err := insertBankQuestion(ctx, tx, s.merchant, branchID, r.Manual, x, r.ExamOnly, "excel", "live", u.ID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		out.Done = true
		_ = a.QueueTranslate(ctx, branchID, false)
	}
	out.Counts = map[string]int{}
	for _, r := range out.Rows {
		out.Counts[r.Result]++
	}
	return out, nil
}

// insertBankQuestion writes a question cleaned already.
func insertBankQuestion(ctx context.Context, tx pgx.Tx, merchant, branch, manual int64, x TrainingQuestion, examOnly bool, source, status string, by int64) error {
	opts, _ := json.Marshal(x.Options)
	answer, _ := json.Marshal(x.Answer)
	var m, picture, step *int64
	if manual != 0 {
		m = &manual
	}
	if x.Picture != 0 {
		picture = &x.Picture
	}
	if x.Step != 0 {
		step = &x.Step
	}
	_, err := tx.Exec(ctx, `INSERT INTO training_bank_questions (merchant_id, branch_id, manual_id, kind, text, options, answer, picture,
			explain, step_id, exam_only, source, status, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		merchant, branch, m, x.Kind, x.Text, opts, answer, picture, x.Explain, step, examOnly, source, status, by)
	return err
}

// ---- AI drafts (§5.1 4) ----

const trainingBankPrompt = `You write questions for the question bank of a restaurant's or shop's staff, from one of its training manuals.
Write in the language you are told. Write 5 questions on what matters most for doing the work right and safely (amounts, order, temperatures, times, what not to do), only from what the manual says, and none like the questions it has already ("asked").
Kinds: "one" (3 or 4 options, one right), "many" (4 options, 2 or more right), "yesno" (a statement that is right or wrong, no options).
- text: at most 80 characters for Chinese or Japanese, 160 for other languages
- options: for one and many, each at most 30 characters; for yesno, none
- answer: the indexes (from 0) of the right options; for yesno, [0] when the statement is right, [1] when it is wrong
- explain: one sentence on why, from the manual: at most 60 characters for Chinese or Japanese, 120 for other languages
- step: the number of the manual's step the question comes from, 0 if none
Mix the kinds and make the wrong options believable. Answer as JSON only.`

var trainingBankSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"questions": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind":    map[string]any{"type": "string", "enum": []string{"one", "many", "yesno"}},
				"text":    map[string]any{"type": "string"},
				"options": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"answer":  map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
				"explain": map[string]any{"type": "string"},
				"step":    map[string]any{"type": "integer"},
			},
			"required":             []string{"kind", "text", "options", "answer", "explain", "step"},
			"additionalProperties": false,
		}},
	},
	"required":             []string{"questions"},
	"additionalProperties": false,
}

type bankAIQuestion struct {
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Options []string `json:"options"`
	Answer  []int    `json:"answer"`
	Explain string   `json:"explain"`
	Step    int      `json:"step"`
}

// BankAIIn: the manuals to draft questions of.
type BankAIIn struct {
	Manuals []int64 `json:"manuals"`
}

// BankAIManual is what came of one manual: drafts made, or why not.
type BankAIManual struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Made  int    `json:"made"`
	Code  string `json:"code,omitempty"`
}

// BankAIResult is what an ask made.
type BankAIResult struct {
	Made    int            `json:"made"`
	Manuals []BankAIManual `json:"manuals"`
}

// TrainingBankAI drafts five questions of each manual (with their answers,
// why, and the step), from its words; they wait as drafts in the bank until
// looked at (§5.1 4). Each manual is an ask of the writing help's day.
func (a *App) TrainingBankAI(ctx context.Context, u *User, branchID int64, in BankAIIn) (*BankAIResult, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, id := range in.Manuals {
		if id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > bankAIManuals {
		return nil, ErrValidation(fmt.Sprintf("one to %d manuals", bankAIManuals))
	}
	p, err := a.trainingPlatform(ctx)
	if err != nil {
		return nil, err
	}
	model := trainingAIModel(p)
	if model == "" {
		return nil, errAIWriteOff
	}
	manuals := []*TrainingManual{}
	for _, id := range ids {
		if _, err := a.checkBankChapter(ctx, a.DB, s, id); err != nil {
			return nil, err
		}
		m, err := a.manualFor(ctx, a.DB, s, id, false)
		if err != nil {
			return nil, err
		}
		if m.Status != "draft" {
			// what staff read: the published words
			doc, _, err := publishedTraining(ctx, a.DB, id)
			if err != nil {
				return nil, err
			}
			m.Steps = doc.Steps
		}
		manuals = append(manuals, m)
	}
	bank, err := a.TrainingBankOf(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	out := &BankAIResult{Manuals: []BankAIManual{}}
	for _, m := range manuals {
		r := BankAIManual{ID: m.ID, Title: m.Title}
		asked := []string{}
		have := map[string]bool{}
		for _, q := range bank.Questions {
			if q.Chapter == m.ID {
				asked = append(asked, q.Text)
				have[sameText(q.Text)] = true
			}
		}
		qs, err := a.bankAIDraft(ctx, u, branchID, s.merchant, p, model, m, asked)
		if err != nil {
			// one manual's trouble (too few words, the day's asks used,
			// the model failed) does not stop the others
			if e, ok := err.(*Error); ok {
				r.Code = e.Code
				out.Manuals = append(out.Manuals, r)
				continue
			}
			return nil, err
		}
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			// tried again after a deadlock: counted from the start again
			// (review 5b80f72 B17a-10)
			seen := maps.Clone(have)
			r.Made = 0
			for _, x := range qs {
				if seen[sameText(x.Text)] {
					continue
				}
				seen[sameText(x.Text)] = true
				if err := insertBankQuestion(ctx, tx, s.merchant, branchID, m.ID, x, false, "ai", "draft", u.ID); err != nil {
					return err
				}
				r.Made++
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		out.Made += r.Made
		out.Manuals = append(out.Manuals, r)
	}
	return out, nil
}

// bankAIDraft asks for one manual's questions, cleaned to the bank's limits.
func (a *App) bankAIDraft(ctx context.Context, u *User, branchID, merchant int64, p TrainingPlatform, model string, m *TrainingManual,
	asked []string) ([]TrainingQuestion, error) {
	words := trainingWords(m)
	if utf8.RuneCountInString(words)-utf8.RuneCountInString(m.Title) < trainingAIQuizMin {
		return nil, errTrainingAIShort
	}
	if err := a.trainingAICount(ctx, merchant, branchID, p.AIDay); err != nil {
		return nil, err
	}
	ctx = withAIUse(ctx, AIUse{Feature: "training_write", Step: "bank", BranchID: branchID, ActorKind: "staff", ActorID: u.ID,
		ActorName: u.DisplayName, RefKind: "training_manual", RefID: m.ID, Detail: strconv.Itoa(len(m.Steps))})
	var raw struct {
		Questions []bankAIQuestion `json:"questions"`
	}
	if isStubModel(model) {
		a.aiGateway().recordStub(ctx, model, int64(300+utf8.RuneCountInString(words)), 300, false)
		raw.Questions = trainingStubBank(m.Steps)
	} else {
		if len(asked) > 60 {
			asked = asked[:60]
		}
		ask, _ := json.Marshal(map[string]any{"language": langNameOf(m.Lang), "manual": words, "asked": asked})
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: trainingBankPrompt, Parts: []aiPart{{Text: string(ask)}},
			MaxTokens: 2500, Schema: trainingBankSchema, SchemaName: "training_bank", Retries: 1, CacheSystem: true})
		if err != nil || res.Stop == "refusal" {
			return nil, errAIWriteFailed
		}
		if json.Unmarshal([]byte(replyJSON(res.Text)), &raw) != nil {
			return nil, errAIWriteFailed
		}
	}
	out := []TrainingQuestion{}
	for _, q := range raw.Questions {
		if len(out) == bankAIN {
			break
		}
		x := cleanAIQuiz([]TrainingQuestion{{Kind: q.Kind, Text: q.Text, Options: q.Options, Answer: q.Answer}})
		if len(x) == 0 {
			continue
		}
		x[0].Explain = firstRunes(oneLine(q.Explain), trainingExplainMax)
		if q.Step >= 1 && q.Step <= len(m.Steps) {
			x[0].Step = m.Steps[q.Step-1].ID
		}
		out = append(out, x[0])
	}
	if len(out) == 0 {
		return nil, errAIWriteFailed
	}
	return out, nil
}

// trainingStubBank is the stand-in's questions: a step's key point (or its
// title) is right, from that step.
func trainingStubBank(steps []TrainingStep) []bankAIQuestion {
	out := []bankAIQuestion{}
	for i, st := range steps {
		if len(out) == bankAIN {
			break
		}
		text := st.Title
		if len(st.Points) > 0 {
			text = st.Points[0]
		}
		if text != "" {
			out = append(out, bankAIQuestion{Kind: "yesno", Text: "AI：" + text, Answer: []int{0}, Explain: st.Title, Step: i + 1})
		}
	}
	return out
}

// KeepBankDrafts takes AI drafts into the bank (looked at, maybe changed):
// from then on they are practised and asked.
func (a *App) KeepBankDrafts(ctx context.Context, u *User, branchID int64, ids []int64) (int, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 || len(ids) > 200 {
		return 0, ErrValidation("one to 200 questions")
	}
	n := 0
	var homes []int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// tried again after a deadlock: counted from the start again
		// (review 5b80f72 B17a-10)
		n, homes = 0, []int64{}
		rows, err := tx.Query(ctx, `SELECT id, coalesce(manual_id, 0), branch_id FROM training_bank_questions
			WHERE id = ANY($1) AND merchant_id = $2 AND status = 'draft' AND deleted_at IS NULL FOR UPDATE`, ids, s.merchant)
		if err != nil {
			return err
		}
		type draft struct{ id, chapter, branch int64 }
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (draft, error) {
			var d draft
			return d, r.Scan(&d.id, &d.chapter, &d.branch)
		})
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return ErrNotFound
		}
		ok := map[int64]bool{}
		for _, d := range list {
			if _, done := ok[d.chapter]; !done {
				if _, err := a.checkBankChapter(ctx, tx, s, d.chapter); err != nil {
					return err
				}
				ok[d.chapter] = true
			}
			if _, err := tx.Exec(ctx, `UPDATE training_bank_questions SET status='live', updated_at=now() WHERE id=$1`, d.id); err != nil {
				return err
			}
			if !slices.Contains(homes, d.branch) {
				homes = append(homes, d.branch)
			}
			n++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	// translated with the store each question was written at, where its
	// words are read from (review 5b80f72 B17a-11)
	for _, b := range homes {
		_ = a.QueueTranslate(ctx, b, false)
	}
	return n, nil
}

// ---- an exam's analysis and the questions' rates (§8.2) ----

// ExamWorst is a question many got wrong: of the people asked it, how many
// got it wrong the last time; the manual's step that tells it.
type ExamWorst struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Text        string `json:"text"`
	Manual      int64  `json:"manual,omitempty"`
	ManualTitle string `json:"manual_title,omitempty"`
	Step        int64  `json:"step,omitempty"`
	StepN       int    `json:"step_n,omitempty"`
	StepTitle   string `json:"step_title,omitempty"`
	Asked       int    `json:"asked"`
	Wrong       int    `json:"wrong"`
}

// ExamAnalysis is one exam at the store: everyone's best score in five
// bands (below 60, 60s, 70s, 80s, 90 and up), and the questions most got
// wrong.
type ExamAnalysis struct {
	Exam    int64       `json:"exam"`
	Title   string      `json:"title"`
	Pass    int         `json:"pass"`
	Tries   int         `json:"tries"`
	People  int         `json:"people"`
	Passed  int         `json:"passed"`
	Average *int        `json:"average"`
	Bands   []int       `json:"bands"`
	Worst   []ExamWorst `json:"worst"`
}

// ExamQuestionRate is how a question of an exam was answered, over the tries
// handed in (for the sheet).
type ExamQuestionRate struct {
	Exam        string
	Kind        string
	Text        string
	ManualTitle string
	Asked       int
	Rights      int
}

type examTally struct {
	q      examPaperQ
	asked  int
	rights int
	last   map[int64]bool // by person: right the last time
}

// examTallies reads the tries handed in of the store's people, by exam and
// question, the newest paper's words kept.
// examBest is a person's best of an exam: the highest score, and whether a
// try passed by the pass mark it was handed in under (codex review 08d6ec0
// M15: the mark may have changed since).
type examBest struct {
	score  int
	passed bool
}

func (a *App) examTallies(ctx context.Context, merchant, branchID, examID int64) (map[int64]map[string]*examTally, map[int64]map[int64]examBest, int, error) {
	rows, err := a.DB.Query(ctx, `SELECT x.exam_id, x.user_id, x.paper, x.picked, x.score, COALESCE(x.passed, false) FROM training_exam_tries x
		JOIN training_exams e ON e.id = x.exam_id
		JOIN training_exam_takers t ON t.exam_id = x.exam_id AND t.user_id = x.user_id AND t.branch_id = $2
		WHERE e.merchant_id = $1 AND e.deleted_at IS NULL AND x.submitted_at IS NOT NULL AND ($3 = 0 OR x.exam_id = $3)
		ORDER BY x.submitted_at`, merchant, branchID, examID)
	if err != nil {
		return nil, nil, 0, err
	}
	defer rows.Close()
	tally := map[int64]map[string]*examTally{}
	best := map[int64]map[int64]examBest{}
	n := 0
	for rows.Next() {
		var exam, user int64
		var paperRaw, pickedRaw []byte
		var score *int
		var passed bool
		if err := rows.Scan(&exam, &user, &paperRaw, &pickedRaw, &score, &passed); err != nil {
			return nil, nil, 0, err
		}
		n++
		var paper []examPaperQ
		picked := map[string][]int{}
		_ = json.Unmarshal(paperRaw, &paper)
		_ = json.Unmarshal(pickedRaw, &picked)
		if tally[exam] == nil {
			tally[exam], best[exam] = map[string]*examTally{}, map[int64]examBest{}
		}
		if b, ok := best[exam][user]; score != nil {
			if !ok || *score > b.score {
				b.score = *score
			}
			b.passed = b.passed || passed
			best[exam][user] = b
		}
		for _, p := range paper {
			t := tally[exam][p.Key]
			if t == nil {
				t = &examTally{last: map[int64]bool{}}
				tally[exam][p.Key] = t
			}
			t.q = p
			right := rightAnswer(TrainingQuestion{Answer: p.Answer}, picked[p.Key])
			t.asked++
			if right {
				t.rights++
			}
			t.last[user] = right
		}
	}
	return tally, best, n, rows.Err()
}

// ExamAnalysisOf is the analysis of an exam at the store (§8.2).
func (a *App) ExamAnalysisOf(ctx context.Context, u *User, branchID, examID int64) (*ExamAnalysis, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	out := &ExamAnalysis{Exam: examID, Bands: make([]int, 5), Worst: []ExamWorst{}}
	if err := a.DB.QueryRow(ctx, `SELECT title, pass FROM training_exams WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL`,
		examID, s.merchant).Scan(&out.Title, &out.Pass); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	tally, best, n, err := a.examTallies(ctx, s.merchant, branchID, examID)
	if err != nil {
		return nil, err
	}
	out.Tries = n
	sum := 0
	for _, b := range best[examID] {
		out.People++
		sum += b.score
		if b.passed {
			out.Passed++
		}
		out.Bands[min(max((b.score-50)/10, 0), 4)]++
	}
	if out.People > 0 {
		avg := (sum*2 + out.People) / (out.People * 2)
		out.Average = &avg
	}
	for _, t := range tally[examID] {
		w := ExamWorst{Key: t.q.Key, Kind: t.q.Kind, Text: t.q.Text, Manual: t.q.Manual, Step: t.q.Step, Asked: len(t.last)}
		for _, right := range t.last {
			if !right {
				w.Wrong++
			}
		}
		if w.Wrong > 0 {
			out.Worst = append(out.Worst, w)
		}
	}
	slices.SortFunc(out.Worst, func(x, y ExamWorst) int {
		// the share wrong, then how many, then the words
		if d := y.Wrong*x.Asked - x.Wrong*y.Asked; d != 0 {
			return d
		}
		if d := y.Wrong - x.Wrong; d != 0 {
			return d
		}
		return strings.Compare(x.Text, y.Text)
	})
	if len(out.Worst) > examWorstN {
		out.Worst = out.Worst[:examWorstN]
	}
	// the manuals' titles and the steps' places, as published now
	type pubManual struct {
		title string
		steps []TrainingStep
	}
	docs := map[int64]*pubManual{}
	for i := range out.Worst {
		w := &out.Worst[i]
		if w.Manual == 0 {
			continue
		}
		if _, ok := docs[w.Manual]; !ok {
			docs[w.Manual] = nil
			var title string
			if err := a.DB.QueryRow(ctx, `SELECT title FROM training_manuals WHERE id=$1 AND deleted_at IS NULL`, w.Manual).Scan(&title); err == nil {
				if doc, _, err := publishedTraining(ctx, a.DB, w.Manual); err == nil {
					docs[w.Manual] = &pubManual{title: title, steps: doc.Steps}
				}
			} else if !isNoRows(err) {
				return nil, err
			}
		}
		doc := docs[w.Manual]
		if doc == nil {
			w.Manual, w.Step = 0, 0
			continue
		}
		w.ManualTitle = doc.title
		for k, st := range doc.steps {
			if st.ID == w.Step {
				w.StepN, w.StepTitle = k+1, st.Title
			}
		}
		if w.StepN == 0 {
			w.Step = 0
		}
	}
	return out, nil
}

// ExamScoresExport is what the sheet of scores holds (§8.2 导出): the table,
// and each question of each exam with how often it was answered right.
func (a *App) ExamScoresExport(ctx context.Context, u *User, branchID int64) (*ExamScores, []ExamQuestionRate, error) {
	table, err := a.ExamScoreTable(ctx, u, branchID)
	if err != nil {
		return nil, nil, err
	}
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, nil, err
	}
	tally, _, _, err := a.examTallies(ctx, s.merchant, branchID, 0)
	if err != nil {
		return nil, nil, err
	}
	titles := map[int64]string{}
	rows, err := a.DB.Query(ctx, `SELECT id, title FROM training_manuals WHERE merchant_id=$1`, s.merchant)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var t string
		if err := rows.Scan(&id, &t); err != nil {
			rows.Close()
			return nil, nil, err
		}
		titles[id] = t
	}
	rows.Close()
	// cut off half way: an error, not a sheet with titles missing (review
	// 5b80f72 B17a-17)
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	out := []ExamQuestionRate{}
	for _, e := range table.Exams {
		list := []*examTally{}
		for _, t := range tally[e.ID] {
			list = append(list, t)
		}
		// the lowest share right first
		slices.SortFunc(list, func(x, y *examTally) int {
			if d := x.rights*y.asked - y.rights*x.asked; d != 0 {
				return d
			}
			return strings.Compare(x.q.Text, y.q.Text)
		})
		for _, t := range list {
			out = append(out, ExamQuestionRate{Exam: e.Title, Kind: t.q.Kind, Text: t.q.Text, ManualTitle: titles[t.q.Manual], Asked: t.asked, Rights: t.rights})
		}
	}
	return table, out, nil
}
