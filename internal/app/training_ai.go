package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Training manuals, the fifth batch (docs/TRAINING_DESIGN.md §14, Q17): the
// writing help. From words pasted (a recipe sent in a chat) or a PDF of the
// manual, the model drafts steps; from a manual's words, five questions with
// their answers. Nothing is kept: the editor puts the drafts in the manual's
// draft for the owner to change before publishing. Off until the platform
// turns it on; a merchant may ask a number of times a day; what it costs is
// counted to the merchant on the Token usage page (feature training_write).

// TrainingPlatform is the platform's switch for the writing help.
type TrainingPlatform struct {
	AIOn    bool   `json:"ai_on"`
	AIModel string `json:"ai_model"`
	AIDay   int    `json:"ai_day"`
	// Line: a model can be reached (a relay is set up, or the tests'
	// stand-in); PDF: one of them reads PDF files
	Line bool `json:"line"`
	PDF  bool `json:"pdf"`
}

// TrainingAIState is what the editor knows of the writing help.
type TrainingAIState struct {
	On   bool `json:"on"`
	Left int  `json:"left"` // asks left today
	// PDF: the model reads PDF files; PDFs are the manual's ones it may read
	PDF  bool            `json:"pdf"`
	PDFs []TrainingAIPDF `json:"pdfs"`
}

// TrainingAIPDF is a PDF of the manual the writing help may read.
type TrainingAIPDF struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Pages int    `json:"pages"`
	Size  int64  `json:"size"`
	// Big: too long for the writing help (trainingAIPDFMax, trainingAIPDFPages)
	Big bool `json:"big"`
}

// Limits of the writing help.
const (
	trainingAITextMin  = 20
	trainingAITextMax  = 8000
	trainingAIPDFMax   = 20 << 20
	trainingAIPDFPages = 50
	trainingAIStepsMax = 20
	trainingAIQuizN    = 5
	// a manual with fewer words than this has nothing to ask about
	trainingAIQuizMin = 30
)

var (
	errTrainingAIShort = Err(http.StatusUnprocessableEntity, "TRAINING_AI_SHORT", "there are too few words to work with")
	errTrainingAIPDF   = Err(http.StatusUnprocessableEntity, "TRAINING_AI_PDF_BIG", "this PDF is too long for the writing help: paste its words instead")
	errTrainingAINoPDF = Err(http.StatusConflict, "TRAINING_AI_NO_PDF", "the model set up does not read PDF files: paste the words instead")
)

func (a *App) trainingPlatform(ctx context.Context) (TrainingPlatform, error) {
	var p TrainingPlatform
	err := a.DB.QueryRow(ctx, `SELECT ai_on, ai_model, ai_day FROM training_platform`).Scan(&p.AIOn, &p.AIModel, &p.AIDay)
	if isNoRows(err) {
		return TrainingPlatform{AIModel: assistModelHaiku, AIDay: 20}, nil
	}
	stub := isStubModel(p.AIModel)
	p.Line = stub || a.aiGateway().on()
	p.PDF = stub || a.aiGateway().readsPDF()
	return p, err
}

// trainingAIModel is the model that writes, "" when the writing help is off.
func trainingAIModel(p TrainingPlatform) string {
	if !p.AIOn || p.AIDay <= 0 || p.AIModel == "" || !p.Line {
		return ""
	}
	return p.AIModel
}

// AdminTrainingPlatform is the switch, for the platform's page.
func (a *App) AdminTrainingPlatform(ctx context.Context) (*TrainingPlatform, error) {
	p, err := a.trainingPlatform(ctx)
	return &p, err
}

// AdminSaveTrainingPlatform turns the writing help on or off, picks its
// model and how many times a merchant may ask a day.
func (a *App) AdminSaveTrainingPlatform(ctx context.Context, actor AdminActor, in TrainingPlatform) (*TrainingPlatform, error) {
	in.AIModel = strings.TrimSpace(in.AIModel)
	switch {
	case in.AIModel == "" || utf8.RuneCountInString(in.AIModel) > 80 || (!isStubModel(in.AIModel) && !validModelName(in.AIModel)):
		return nil, ErrValidation("say which model")
	case in.AIDay < 0 || in.AIDay > 500:
		return nil, ErrValidation("a merchant may ask 0 to 500 times a day")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE training_platform SET ai_on=$1, ai_model=$2, ai_day=$3, updated_at=now(), updated_by=$4`,
			in.AIOn, in.AIModel, in.AIDay, nullID(actor.ID)); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "training.ai", "training_platform", 0,
			map[string]any{"ai_on": in.AIOn, "ai_model": in.AIModel, "ai_day": in.AIDay})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTrainingPlatform(ctx)
}

// trainingAIState is the writing help as the editor of a manual sees it.
func (a *App) trainingAIState(ctx context.Context, merchant, branchID, manualID int64) (*TrainingAIState, error) {
	p, err := a.trainingPlatform(ctx)
	if err != nil {
		return nil, err
	}
	out := &TrainingAIState{On: trainingAIModel(p) != "", PDF: p.PDF, PDFs: []TrainingAIPDF{}}
	if !out.On {
		return out, nil
	}
	var used int
	if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT n FROM training_ai_uses WHERE merchant_id=$1 AND day=`+trainingAIDay+`), 0)`,
		merchant, branchID).Scan(&used); err != nil {
		return nil, err
	}
	out.Left = max(p.AIDay-used, 0)
	rows, err := a.DB.Query(ctx, `SELECT f.id, f.name, coalesce(f.pages, 0), f.size FROM training_files f
		WHERE f.merchant_id=$1 AND f.kind='pdf' AND f.state='ready' AND `+trainingAIPDFUsed+` ORDER BY f.id`, merchant, manualID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x TrainingAIPDF
		if err := rows.Scan(&x.ID, &x.Name, &x.Pages, &x.Size); err != nil {
			return nil, err
		}
		x.Big = x.Size > trainingAIPDFMax || x.Pages > trainingAIPDFPages
		out.PDFs = append(out.PDFs, x)
	}
	return out, rows.Err()
}

// trainingAIPDFUsed: the PDF f is in the draft of manual $2, as itself
// (being turned into pages) or as its pages.
const trainingAIPDFUsed = `EXISTS (SELECT 1 FROM training_manuals m, jsonb_array_elements(m.draft->'steps') st
	WHERE m.id=$2 AND (st->'media'->>'file')::bigint IN (SELECT f.id UNION ALL SELECT p.id FROM training_files p WHERE p.parent_id = f.id))`

// TrainingAIIn is what the steps are drafted from: words pasted, or a PDF
// of the manual.
type TrainingAIIn struct {
	Text string `json:"text"`
	PDF  int64  `json:"pdf"`
}

// trainingAIBegin checks the person may change the manual and the writing
// help is on, and counts the ask against the merchant's day.
func (a *App) trainingAIBegin(ctx context.Context, u *User, branchID, id int64) (*TrainingManual, *trainingScope, TrainingPlatform, string, error) {
	var p TrainingPlatform
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, nil, p, "", err
	}
	m, err := a.manualFor(ctx, a.DB, s, id, false)
	if err != nil {
		return nil, nil, p, "", err
	}
	if !m.Editable {
		return nil, nil, p, "", errForbiddenTraining
	}
	if p, err = a.trainingPlatform(ctx); err != nil {
		return nil, nil, p, "", err
	}
	model := trainingAIModel(p)
	if model == "" {
		return nil, nil, p, "", errAIWriteOff
	}
	return m, s, p, model, nil
}

// trainingAIDay is the merchant's day the help is asked in: the asks a day
// start again at midnight where the merchant's first store is, not the
// database's (B17b-13). One clock for the whole merchant, whichever store
// ($2) asks: by each store's own, stores a date apart each had a full day's
// asks (review 21f1e0c B17a…B22a-10).
const trainingAIDay = `(now() AT TIME ZONE (SELECT b.timezone FROM branches b
	WHERE b.merchant_id = (SELECT merchant_id FROM branches WHERE id=$2) ORDER BY b.id LIMIT 1))::date`

// trainingAICount counts an ask: a call that fails counts too.
func (a *App) trainingAICount(ctx context.Context, merchant, branchID int64, day int) error {
	var n int
	err := a.DB.QueryRow(ctx, `INSERT INTO training_ai_uses (merchant_id, day, n) VALUES ($1, `+trainingAIDay+`, 1)
		ON CONFLICT (merchant_id, day) DO UPDATE SET n = training_ai_uses.n + 1 WHERE training_ai_uses.n < $3 RETURNING n`,
		merchant, branchID, day).Scan(&n)
	if isNoRows(err) {
		return errAIWriteLimit
	}
	return err
}

const trainingStepsPrompt = `You turn a restaurant's or shop's own instructions into the steps of a staff training manual.
Write in the language you are told, in short plain sentences a new employee understands.
Keep to what the material says: do not add temperatures, amounts, times, prices, brands or rules it does not give. Leave out phone numbers, addresses, people's names and anything that is not about the work.
Each step is one thing to do or to know, in the order the work is done:
- title: at most 20 characters for Chinese or Japanese, 40 for other languages
- body: what to do, at most 300 characters
- points: 0 to 4 key points a trainer would check, each at most 30 characters
- timer_seconds: when the step says to wait, cook or rest for a time, that time in seconds; else 0
- ingredients: when the step lists ingredients with amounts, columns are the sizes (or one column named for the amount, in the language), rows the ingredients with one amount a column; else no columns and no rows
At most 20 steps. Answer as JSON only.`

var trainingStepsSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"steps": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title":         map[string]any{"type": "string"},
				"body":          map[string]any{"type": "string"},
				"points":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"timer_seconds": map[string]any{"type": "integer"},
				"ingredients": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"columns": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"rows": map[string]any{"type": "array", "items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":    map[string]any{"type": "string"},
								"amounts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							},
							"required":             []string{"name", "amounts"},
							"additionalProperties": false,
						}},
					},
					"required":             []string{"columns", "rows"},
					"additionalProperties": false,
				},
			},
			"required":             []string{"title", "body", "points", "timer_seconds", "ingredients"},
			"additionalProperties": false,
		}},
	},
	"required":             []string{"steps"},
	"additionalProperties": false,
}

type trainingAIStep struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Points []string `json:"points"`
	Timer  int      `json:"timer_seconds"`
	Table  struct {
		Cols []string `json:"columns"`
		Rows []struct {
			Name string   `json:"name"`
			Qty  []string `json:"amounts"`
		} `json:"rows"`
	} `json:"ingredients"`
}

// TrainingAISteps drafts steps from words pasted or a PDF of the manual. The
// steps come without ids: the editor adds them to the draft, and saving gives
// them theirs.
func (a *App) TrainingAISteps(ctx context.Context, u *User, branchID, id int64, in TrainingAIIn) ([]TrainingStep, error) {
	m, s, p, model, err := a.trainingAIBegin(ctx, u, branchID, id)
	if err != nil {
		return nil, err
	}
	in.Text = strings.TrimSpace(strings.ToValidUTF8(in.Text, ""))
	var part aiPart
	detail := ""
	switch {
	case in.PDF != 0 && in.Text != "":
		return nil, ErrValidation("words or a PDF, not both")
	case in.PDF != 0:
		if !p.PDF {
			return nil, errTrainingAINoPDF
		}
		var name string
		var size int64
		var pages int
		var data []byte
		var object *string
		err := a.DB.QueryRow(ctx, `SELECT f.name, f.size, coalesce(f.pages, 0), f.data, f.object FROM training_files f
			WHERE f.id=$3 AND f.merchant_id=$1 AND f.kind='pdf' AND f.state='ready' AND `+trainingAIPDFUsed, s.merchant, id, in.PDF).
			Scan(&name, &size, &pages, &data, &object)
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if size > trainingAIPDFMax || pages > trainingAIPDFPages {
			return nil, errTrainingAIPDF
		}
		r, err := a.trainingSource(ctx, data, object)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(r, trainingAIPDFMax+1))
		r.Close()
		if err != nil {
			return nil, err
		}
		part = aiPart{Data: b, MediaType: "application/pdf", Filename: firstRunes(name, 60)}
		detail = fmt.Sprintf("PDF · %d", pages)
	default:
		n := utf8.RuneCountInString(in.Text)
		if n < trainingAITextMin {
			return nil, errTrainingAIShort
		}
		if n > trainingAITextMax {
			return nil, ErrValidation("paste at most " + strconv.Itoa(trainingAITextMax) + " characters")
		}
		part = aiPart{Text: in.Text}
		detail = fmt.Sprintf("%d", n)
	}
	if err := a.trainingAICount(ctx, s.merchant, branchID, p.AIDay); err != nil {
		return nil, err
	}
	ctx = withAIUse(ctx, AIUse{Feature: "training_write", Step: "steps", BranchID: branchID, ActorKind: "staff", ActorID: u.ID,
		ActorName: u.DisplayName, RefKind: "training_manual", RefID: id, Detail: detail})
	var raw struct {
		Steps []trainingAIStep `json:"steps"`
	}
	if isStubModel(model) {
		// the tests' stand-in: a step a line of the words, the same every time
		a.aiGateway().recordStub(ctx, model, int64(300+len(part.Data)/100+utf8.RuneCountInString(in.Text)), 300, false)
		raw.Steps = trainingStubSteps(in.Text, in.PDF != 0, part.Filename)
	} else {
		ask, _ := json.Marshal(map[string]string{"language": langNameOf(m.Lang), "manual": m.Title})
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: trainingStepsPrompt, Parts: []aiPart{{Text: string(ask)}, part},
			MaxTokens: 6000, Schema: trainingStepsSchema, SchemaName: "training_steps", Retries: 1, CacheSystem: true})
		if err != nil || res.Stop == "refusal" {
			return nil, errAIWriteFailed
		}
		if json.Unmarshal([]byte(replyJSON(res.Text)), &raw) != nil {
			return nil, errAIWriteFailed
		}
	}
	out := cleanAISteps(raw.Steps)
	if len(out) == 0 {
		return nil, errAIWriteFailed
	}
	return out, nil
}

func langNameOf(lang string) string {
	if n := langNames[lang]; n != "" {
		return n
	}
	return langNames["zh"]
}

// trainingStubSteps are the stand-in's steps: a line of the words a step, its
// title the words before the first comma; a PDF gives two steps of its name.
func trainingStubSteps(text string, isPDF bool, pdf string) []trainingAIStep {
	var out []trainingAIStep
	if isPDF {
		for i, t := range []string{"看文件里的做法", "照文件做一遍"} {
			st := trainingAIStep{Title: t, Body: pdf + "：第 " + strconv.Itoa(i+1) + " 部分"}
			out = append(out, st)
		}
		return out
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		title := line
		if i := strings.IndexAny(line, "，,。.：:"); i > 0 {
			title = line[:i]
		}
		st := trainingAIStep{Title: title, Body: line}
		if strings.Contains(line, "分钟") {
			st.Timer = 60
			st.Points = []string{"看好时间"}
		}
		out = append(out, st)
	}
	return out
}

// cleanAISteps keeps what the model wrote to the manual's limits.
func cleanAISteps(in []trainingAIStep) []TrainingStep {
	out := []TrainingStep{}
	for _, s := range in {
		if len(out) == trainingAIStepsMax {
			break
		}
		st := TrainingStep{Title: firstRunes(oneLine(s.Title), trainingStepTitleMax), Body: firstRunes(strings.TrimSpace(s.Body), trainingBodyMax),
			Points: []string{}}
		if st.Title == "" {
			continue
		}
		for _, p := range s.Points {
			if p = firstRunes(oneLine(p), trainingPointMax); p != "" && len(st.Points) < trainingPointsMax {
				st.Points = append(st.Points, p)
			}
		}
		st.Timer = min(max(s.Timer, 0), trainingTimerMax)
		if len(s.Table.Cols) > 0 && len(s.Table.Rows) > 0 {
			t := &TrainingTable{Rows: []TrainingRow{}}
			for _, c := range s.Table.Cols[:min(len(s.Table.Cols), trainingTableCols)] {
				t.Cols = append(t.Cols, firstRunes(oneLine(c), trainingColMax))
			}
			for _, r := range s.Table.Rows {
				if len(t.Rows) == trainingTableRows {
					break
				}
				row := TrainingRow{Name: firstRunes(oneLine(r.Name), trainingRowMax), Qty: make([]string, len(t.Cols))}
				for i := range row.Qty {
					if i < len(r.Qty) {
						row.Qty[i] = firstRunes(oneLine(r.Qty[i]), trainingQtyMax)
					}
				}
				if row.Name != "" {
					t.Rows = append(t.Rows, row)
				}
			}
			if len(t.Rows) > 0 {
				st.Table = t
			}
		}
		out = append(out, st)
	}
	return out
}

const trainingQuizPrompt = `You write a short quiz for a staff training manual of a restaurant or shop, from the manual's own words.
Write in the language you are told. Write 5 questions on what matters most for doing the work right and safely (amounts, order, temperatures, times, what not to do), only from what the manual says.
Kinds: "one" (3 or 4 options, one right), "many" (4 options, 2 or more right), "yesno" (a statement that is right or wrong, no options).
- text: at most 80 characters for Chinese or Japanese, 160 for other languages
- options: for one and many, each at most 30 characters; for yesno, none
- answer: the indexes (from 0) of the right options; for yesno, [0] when the statement is right, [1] when it is wrong
Mix the kinds and make the wrong options believable. Answer as JSON only.`

var trainingQuizSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"questions": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind":    map[string]any{"type": "string", "enum": []string{"one", "many", "yesno"}},
				"text":    map[string]any{"type": "string"},
				"options": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"answer":  map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
			},
			"required":             []string{"kind", "text", "options", "answer"},
			"additionalProperties": false,
		}},
	},
	"required":             []string{"questions"},
	"additionalProperties": false,
}

// trainingWords are a manual's words, for the model: its title, then each
// step's title, text, key points and ingredients.
func trainingWords(m *TrainingManual) string {
	var b strings.Builder
	b.WriteString(m.Title + "\n")
	for i, st := range m.Steps {
		fmt.Fprintf(&b, "\n%d. %s\n", i+1, st.Title)
		if st.Body != "" {
			b.WriteString(st.Body + "\n")
		}
		for _, p := range st.Points {
			b.WriteString("- " + p + "\n")
		}
		if st.Table != nil {
			for _, r := range st.Table.Rows {
				var qty []string
				for j, q := range r.Qty {
					if q != "" && j < len(st.Table.Cols) {
						qty = append(qty, st.Table.Cols[j]+" "+q)
					}
				}
				b.WriteString("* " + r.Name + ": " + strings.Join(qty, ", ") + "\n")
			}
		}
	}
	return b.String()
}

// TrainingAIQuiz drafts five questions, with their answers, from the words
// of the manual's draft.
func (a *App) TrainingAIQuiz(ctx context.Context, u *User, branchID, id int64) ([]TrainingQuestion, error) {
	m, s, p, model, err := a.trainingAIBegin(ctx, u, branchID, id)
	if err != nil {
		return nil, err
	}
	words := trainingWords(m)
	if utf8.RuneCountInString(words)-utf8.RuneCountInString(m.Title) < trainingAIQuizMin {
		return nil, errTrainingAIShort
	}
	if err := a.trainingAICount(ctx, s.merchant, branchID, p.AIDay); err != nil {
		return nil, err
	}
	ctx = withAIUse(ctx, AIUse{Feature: "training_write", Step: "quiz", BranchID: branchID, ActorKind: "staff", ActorID: u.ID,
		ActorName: u.DisplayName, RefKind: "training_manual", RefID: id, Detail: strconv.Itoa(len(m.Steps))})
	var raw struct {
		Questions []TrainingQuestion `json:"questions"`
	}
	if isStubModel(model) {
		a.aiGateway().recordStub(ctx, model, int64(300+utf8.RuneCountInString(words)), 200, false)
		raw.Questions = trainingStubQuiz(m.Steps)
	} else {
		ask, _ := json.Marshal(map[string]string{"language": langNameOf(m.Lang), "manual": words})
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: trainingQuizPrompt, Parts: []aiPart{{Text: string(ask)}},
			MaxTokens: 2000, Schema: trainingQuizSchema, SchemaName: "training_quiz", Retries: 1, CacheSystem: true})
		if err != nil || res.Stop == "refusal" {
			return nil, errAIWriteFailed
		}
		if json.Unmarshal([]byte(replyJSON(res.Text)), &raw) != nil {
			return nil, errAIWriteFailed
		}
	}
	out := cleanAIQuiz(raw.Questions)
	if len(out) == 0 {
		return nil, errAIWriteFailed
	}
	return out, nil
}

// trainingStubQuiz is the stand-in's quiz: which step comes first, then a
// "right or wrong" a key point (or a step's title).
func trainingStubQuiz(steps []TrainingStep) []TrainingQuestion {
	out := []TrainingQuestion{}
	if len(steps) > 1 {
		out = append(out, TrainingQuestion{Kind: "one", Text: "第一步是什么？", Options: []string{steps[0].Title, steps[1].Title}, Answer: []int{0}})
	}
	for _, st := range steps {
		if len(out) == trainingAIQuizN {
			break
		}
		text := st.Title
		if len(st.Points) > 0 {
			text = st.Points[0]
		}
		if text != "" {
			out = append(out, TrainingQuestion{Kind: "yesno", Text: text, Answer: []int{0}})
		}
	}
	return out
}

// cleanAIQuiz keeps the questions that are whole, to the quiz's limits.
func cleanAIQuiz(in []TrainingQuestion) []TrainingQuestion {
	out := []TrainingQuestion{}
	for _, q := range in {
		if len(out) == trainingAIQuizN {
			break
		}
		x := TrainingQuestion{Kind: q.Kind, Text: firstRunes(oneLine(q.Text), trainingQuestionMax), Options: []string{}, Answer: []int{}}
		if x.Text == "" {
			continue
		}
		n := 2
		switch q.Kind {
		case "one", "many":
			for _, o := range q.Options {
				if o = firstRunes(oneLine(o), trainingOptionMax); o != "" && len(x.Options) < trainingOptionsMax {
					x.Options = append(x.Options, o)
				}
			}
			if len(x.Options) < 2 || len(x.Options) != len(q.Options) {
				continue // an empty option would move the answers
			}
			n = len(x.Options)
		case "yesno":
		default:
			continue
		}
		for _, k := range q.Answer {
			if k >= 0 && k < n && !slices.Contains(x.Answer, k) {
				x.Answer = append(x.Answer, k)
			}
		}
		if len(x.Answer) == 0 || (q.Kind != "many" && len(x.Answer) > 1) {
			continue
		}
		slices.Sort(x.Answer)
		out = append(out, x)
	}
	return out
}
