package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// TestTrainingBankImport: a sheet of questions is read first, row by row
// (what each becomes, or why not), then its good rows are taken; a question
// the chapter has already is left out (docs/TRAINING_EXAM_DESIGN.md §5.1 3).
func TestTrainingBankImport(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m := publishedManual(t, ts, "开店检查", app.TrainingInput{Steps: []app.TrainingStep{{Title: "洗手"}}})
	_, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: "开店前先洗手", Answer: []int{0}})
	noErr(t, err)

	head := []any{"章节 Chapter", "题型 Kind", "题目 Question", "选项A", "选项B", "选项C", "选项D", "选项E", "选项F", "答案 Answer", "解析", "只考不练"}
	content := sheet(t, [][]any{
		head,
		{"开店检查", "判断", "冷藏柜要 4 度以下", "", "", "", "", "", "", "对", "细菌长得慢", ""},
		{"开店检查", "单选", "冰箱几度？", "0–4 度", "5–8 度", "10 度", "", "", "", "a", "", "是"},
		{"", "多选", "哪些每天清洁？", "地面", "把手", "天花板", "", "", "", "A、B", "", ""},
		{"开店检查", "判断", "开店前先洗手", "", "", "", "", "", "", "对", "", ""},     // the chapter has it
		{"开店检查", "判断", "冷藏柜要 4 度以下", "", "", "", "", "", "", "错", "", ""}, // twice
		{"收档检查", "判断", "关火", "", "", "", "", "", "", "对", "", ""},         // no such manual
		{"开店检查", "填空", "写一个数", "", "", "", "", "", "", "4", "", ""},       // kind
		{"开店检查", "单选", "只一个选项", "甲", "", "", "", "", "", "A", "", ""},     // options
		{"开店检查", "单选", "选两个", "甲", "乙", "", "", "", "", "AB", "", ""},     // one answer only
		{"开店检查", "单选", "选项中间空了", "甲", "", "丙", "", "", "", "A", "", ""},   // a gap
		{"开店检查", "判断", "", "", "", "", "", "", "", "对", "", ""},           // no question
	})
	_, err = a.ImportBankSheet(ctx, ts.packer, bid, content, false)
	if err == nil {
		t.Fatal("a packer imports no questions")
	}
	r, err := a.ImportBankSheet(ctx, ts.owner, bid, content, false)
	noErr(t, err)
	want := []string{"new", "new", "new", "same", "error:twice", "error:chapter", "error:kind", "error:options", "error:answer", "error:options", "error:text"}
	if len(r.Rows) != len(want) {
		t.Fatalf("rows: %+v", r.Rows)
	}
	for i, w := range want {
		got := r.Rows[i].Result
		if r.Rows[i].Code != "" {
			got += ":" + r.Rows[i].Code
		}
		if got != w {
			t.Fatalf("row %d: %s, want %s (%+v)", r.Rows[i].Row, got, w, r.Rows[i])
		}
	}
	if r.Done || r.Counts["new"] != 3 || r.Rows[1].Answer[0] != 0 || !r.Rows[1].ExamOnly || len(r.Rows[2].Answer) != 2 || r.Rows[2].Manual != 0 {
		t.Fatalf("read, not taken: %+v", r)
	}
	bank, err := a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if len(bank.Questions) != 1 {
		t.Fatalf("nothing taken yet: %d", len(bank.Questions))
	}

	r, err = a.ImportBankSheet(ctx, ts.owner, bid, content, true)
	noErr(t, err)
	if !r.Done || r.Counts["new"] != 3 {
		t.Fatalf("taken: %+v", r.Counts)
	}
	bank, err = a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	excel := 0
	for _, q := range bank.Questions {
		if q.Source == "excel" {
			excel++
			if q.Text == "冰箱几度？" && (!q.ExamOnly || q.Options[2] != "10 度") {
				t.Fatalf("as written: %+v", q)
			}
			if q.Text == "冷藏柜要 4 度以下" && q.Explain != "细菌长得慢" {
				t.Fatalf("the explanation: %+v", q)
			}
		}
	}
	if excel != 3 {
		t.Fatalf("three from Excel: %d", excel)
	}
	// again: all there already
	r, err = a.ImportBankSheet(ctx, ts.owner, bid, content, false)
	noErr(t, err)
	if r.Counts["new"] != 0 || r.Counts["same"] != 5 {
		t.Fatalf("again: %+v", r.Counts)
	}
	// a sheet without the columns
	_, err = a.ImportBankSheet(ctx, ts.owner, bid, sheet(t, [][]any{{"名字", "价格"}, {"a", 1}}), false)
	wantCode(t, err, "NO_HEADER")
}

// TestTrainingBankAI: five questions of each manual chosen, with why and the
// step, wait as drafts: not practised, not asked, until taken into the bank
// (§5.1 4). Each manual is one of the writing help's asks of the day.
func TestTrainingBankAI(t *testing.T) {
	need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	a := settingsApp(t, config.Config{})
	bid := ts.branchID
	m := publishedManual(t, ts, "开店检查", app.TrainingInput{Steps: []app.TrainingStep{
		{Title: "洗手", Body: "开店前用肥皂洗手 20 秒。", Points: []string{"洗手 20 秒"}},
		{Title: "看冰箱", Body: "冷藏柜要在 4 度以下，冷冻柜零下 18 度。", Points: []string{"冷藏 4 度以下"}},
		{Title: "开灯", Body: "先开厨房灯，再开前厅灯。"},
	}})
	short := publishedManual(t, ts, "短", app.TrainingInput{Steps: []app.TrainingStep{{Title: "一步"}}})

	trainingAI(t, false, 1)
	_, err := a.TrainingBankAI(ctx, ts.owner, bid, app.BankAIIn{Manuals: []int64{m.ID}})
	wantCode(t, err, "AI_WRITE_OFF")
	trainingAI(t, true, 1)
	bank, err := a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if !bank.AI || bank.AILeft != 1 {
		t.Fatalf("on, one ask: %v %d", bank.AI, bank.AILeft)
	}
	_, err = a.TrainingBankAI(ctx, ts.packer, bid, app.BankAIIn{Manuals: []int64{m.ID}})
	if err == nil {
		t.Fatal("a packer drafted questions")
	}
	_, err = a.TrainingBankAI(ctx, ts.owner, bid, app.BankAIIn{})
	wantCode(t, err, "VALIDATION")

	r, err := a.TrainingBankAI(ctx, ts.owner, bid, app.BankAIIn{Manuals: []int64{m.ID, short.ID}})
	noErr(t, err)
	if r.Made != 3 || len(r.Manuals) != 2 || r.Manuals[0].Made != 3 || r.Manuals[1].Code != "TRAINING_AI_SHORT" {
		t.Fatalf("three of the manual, the short one too short: %+v", r)
	}
	bank, err = a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	drafts := []int64{}
	for _, q := range bank.Questions {
		if q.Draft {
			drafts = append(drafts, q.ID)
			if q.Source != "ai" || q.Chapter != m.ID || q.Explain == "" || q.Step == 0 {
				t.Fatalf("a draft with why and the step: %+v", q)
			}
		}
	}
	if bank.Drafts != 3 || len(drafts) != 3 || bank.Chapters[0].Bank != 0 || bank.AILeft != 0 {
		t.Fatalf("three drafts waiting, none in the chapter yet, the asks used: %d %v %+v %d", bank.Drafts, drafts, bank.Chapters[0], bank.AILeft)
	}
	p, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(p.Questions) != 0 {
		t.Fatalf("drafts are not practised: %d", len(p.Questions))
	}
	// the same again: the day's asks are used
	r, err = a.TrainingBankAI(ctx, ts.owner, bid, app.BankAIIn{Manuals: []int64{m.ID}})
	noErr(t, err)
	if r.Made != 0 || r.Manuals[0].Code != "AI_WRITE_LIMIT" {
		t.Fatalf("no asks left: %+v", r)
	}

	// one changed and taken, one deleted, one taken with it
	q := bank.Questions[0]
	_, err = a.SaveBankQuestion(ctx, ts.owner, bid, q.ID, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: "开店前洗手 20 秒", Answer: []int{0},
		Explain: q.Explain, Step: q.Step})
	noErr(t, err)
	noErr(t, a.DeleteBankQuestion(ctx, ts.owner, bid, drafts[1]))
	_, err = a.KeepBankDrafts(ctx, ts.packer, bid, []int64{drafts[0]})
	if err == nil {
		t.Fatal("a packer took drafts")
	}
	n, err := a.KeepBankDrafts(ctx, ts.owner, bid, []int64{drafts[0], drafts[1], drafts[2]})
	noErr(t, err)
	if n != 2 {
		t.Fatalf("two taken (one deleted): %d", n)
	}
	_, err = a.KeepBankDrafts(ctx, ts.owner, bid, []int64{drafts[0]})
	wantCode(t, err, "NOT_FOUND")
	bank, err = a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if bank.Drafts != 0 || bank.Chapters[0].Bank != 2 {
		t.Fatalf("taken into the chapter: %d %+v", bank.Drafts, bank.Chapters[0])
	}
	p, err = a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(p.Questions) != 2 {
		t.Fatalf("taken: practised: %d", len(p.Questions))
	}
}

// TestTrainingExamAnalysis: an exam's scores in bands and the questions most
// got wrong, with the step of the manual that tells them; the questions'
// share right for the sheet (§8.2).
func TestTrainingExamAnalysis(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m := publishedManual(t, ts, "开店检查", app.TrainingInput{Steps: []app.TrainingStep{{Title: "洗手"}, {Title: "看冰箱"}}})
	m, err := a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	fridge := m.Steps[1].ID
	keys := map[string]string{}
	for _, x := range []struct {
		text string
		step int64
	}{{"冷藏 4 度以下", fridge}, {"冷冻零下 18 度", fridge}, {"洗手 20 秒", 0}, {"先开厨房灯", 0}} {
		q, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: x.text, Answer: []int{0}, Step: x.step})
		noErr(t, err)
		keys[x.text] = q.Key
	}
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, examInput("开店考试", app.ExamScope{Manual: m.ID, N: 4}))
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)

	// the cook: 冷藏 wrong (75, passes 75); the packer: 冷藏 and 冷冻 wrong
	// (50), then all right (100); the cashier does not take it
	take := func(u *app.User, wrong ...string) {
		t.Helper()
		v, err := a.StartExam(ctx, u, e.ID, "zh")
		noErr(t, err)
		right := allRight(v)
		for _, w := range wrong {
			right[keys[w]] = false
		}
		_, err = a.SaveExamAnswers(ctx, u, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, right)})
		noErr(t, err)
		_, err = a.SubmitExam(ctx, u, v.ID, "zh", "")
		noErr(t, err)
	}
	take(ts.cook, "冷藏 4 度以下")
	take(ts.packer, "冷藏 4 度以下", "冷冻零下 18 度")
	take(ts.packer)

	_, err = a.ExamAnalysisOf(ctx, ts.packer, bid, e.ID)
	if err == nil {
		t.Fatal("staff read no analysis")
	}
	an, err := a.ExamAnalysisOf(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	// the best of each: 75 (70s), 100 (90 and up); the average 88 (87.5 up)
	if an.Tries != 3 || an.People != 2 || an.Passed != 2 || an.Average == nil || *an.Average != 88 ||
		an.Bands[0] != 0 || an.Bands[2] != 1 || an.Bands[4] != 1 {
		t.Fatalf("the scores: %+v", an)
	}
	// by the last time each was asked: 冷藏 the cook got wrong (1 of 2);
	// the packer got 冷冻 right in the end
	if len(an.Worst) != 1 || an.Worst[0].Key != keys["冷藏 4 度以下"] || an.Worst[0].Asked != 2 || an.Worst[0].Wrong != 1 ||
		an.Worst[0].ManualTitle != "开店检查" || an.Worst[0].StepN != 2 || an.Worst[0].StepTitle != "看冰箱" {
		t.Fatalf("the worst: %+v", an.Worst)
	}
	_, err = a.ExamAnalysisOf(ctx, ts.owner, bid, 999999999)
	wantCode(t, err, "NOT_FOUND")

	table, rates, err := a.ExamScoresExport(ctx, ts.owner, bid)
	noErr(t, err)
	if len(table.Exams) != 1 || len(rates) != 4 {
		t.Fatalf("four questions: %+v", rates)
	}
	// the lowest first: 冷藏 1 of 3 right, 冷冻 2 of 3
	if rates[0].Text != "冷藏 4 度以下" || rates[0].Asked != 3 || rates[0].Rights != 1 || rates[1].Rights != 2 || rates[0].ManualTitle != "开店检查" {
		t.Fatalf("the rates: %+v", rates)
	}
}
