package app_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Training exams, the second batch (docs/TRAINING_EXAM_DESIGN.md §7, §8,
// §13.5): writing an exam, the paper, the marking, the rounds, the
// certificate, the scores.

func examInput(title string, scope ...app.ExamScope) app.ExamInput {
	return app.ExamInput{Title: title, Scope: scope, Minutes: 20, Pass: 75, Tries: 2, Review: "all", AllBranches: true,
		Rules: []app.TrainingRule{{Target: "all"}}}
}

// rightPicks answers a paper: right, or each question wrong.
func examPicks(t *testing.T, ts *trainingStore, v *app.ExamTryView, right map[string]bool) map[string][]int {
	t.Helper()
	var exam int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT exam_id FROM training_exam_tries WHERE id=$1`, v.ID).Scan(&exam))
	out := map[string][]int{}
	for _, q := range v.Questions {
		var raw []byte
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT q->'answer' FROM training_exam_tries x, jsonb_array_elements(x.paper) q
			WHERE x.id=$1 AND q->>'key'=$2`, v.ID, q.Key).Scan(&raw))
		var ans []int
		for _, c := range string(raw) {
			if c >= '0' && c <= '9' {
				ans = append(ans, int(c-'0'))
			}
		}
		if right[q.Key] {
			out[q.Key] = ans
			continue
		}
		// a wrong one: the first option not in the answer
		n := len(q.Options)
		if q.Kind == "yesno" {
			n = 2
		}
		for i := 0; i < n; i++ {
			if !slices.Contains(ans, i) {
				out[q.Key] = []int{i}
				break
			}
		}
	}
	return out
}

func allRight(v *app.ExamTryView) map[string]bool {
	out := map[string]bool{}
	for _, q := range v.Questions {
		out[q.Key] = true
	}
	return out
}

func TestTrainingExamEditor(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "one", Text: "茶煮几分钟？", Options: []string{"3", "8", "15"}, Answer: []int{1}},
			{Kind: "yesno", Text: "珍珠可以放过夜", Answer: []int{1}},
		}}})
	empty := publishedManual(t, ts, "没题的手册", app.TrainingInput{Steps: []app.TrainingStep{{Title: "一步"}}})

	_, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, examInput(""))
	wantCode(t, err, "VALIDATION")
	in := examInput("上岗考试", app.ExamScope{Manual: tea.ID, N: 2})
	in.Pass = 50
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveTrainingExam(ctx, ts.cashier, bid, 0, examInput("上岗考试", app.ExamScope{Manual: tea.ID, N: 2}))
	wantCode(t, err, "FORBIDDEN")
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, 0, examInput("上岗考试", app.ExamScope{Manual: 1 << 40, N: 2}))
	wantCode(t, err, "VALIDATION")

	// the questions are the manuals' numbers added up
	in = examInput("上岗考试", app.ExamScope{Manual: tea.ID, N: 2}, app.ExamScope{Manual: 0, N: 3}, app.ExamScope{Manual: tea.ID, N: 9})
	in.Rules = nil
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	if e.Status != "draft" || e.Questions != 5 || len(e.Scope) != 2 || e.Scope[0].Title != "奶茶" || !e.Editable {
		t.Fatalf("a draft of 5 questions from 奶茶 and 其他: %+v", e)
	}
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	wantCode(t, err, "EXAM_NOBODY")
	in.Rules = []app.TrainingRule{{Target: "role", Ref: "cashier"}}
	in.Scope = []app.ExamScope{{Manual: empty.ID, N: 3}}
	e, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	wantCode(t, err, "EXAM_NO_QUESTIONS")
	in.Scope = []app.ExamScope{{Manual: tea.ID, N: 2}}
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.cashier, bid, e.ID)
	wantCode(t, err, "FORBIDDEN")
	e, err = a.PublishTrainingExam(ctx, ts.manager, bid, e.ID)
	noErr(t, err)
	if e.Status != "live" || e.PublishedAt == nil {
		t.Fatalf("published: %+v", e)
	}
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	wantCode(t, err, "EXAM_LIVE")
	wantCode(t, a.DeleteTrainingExam(ctx, ts.owner, bid, e.ID), "EXAM_LIVE")

	list, err := a.TrainingExamList(ctx, ts.owner, bid)
	noErr(t, err)
	if list.Live != 1 || len(list.Exams) != 1 || list.Exams[0].Takers != 1 || list.Exams[0].NotYet != 1 || !list.Exams[0].Nudgable ||
		list.Waiting != 1 {
		t.Fatalf("the cashier takes it: %+v", list)
	}
	if len(list.Manuals) != 3 || list.Manuals[0].Questions != 2 || list.Manuals[2].ID != 0 {
		t.Fatalf("the manuals an exam draws from, and 其他: %+v", list.Manuals)
	}
	n, err := a.NudgeTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("one reminded: %d", n)
	}
	_, err = a.NudgeTrainingExam(ctx, ts.owner, bid, e.ID)
	wantCode(t, err, "EXAM_NUDGED")

	c, err := a.CopyTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if c.ID == e.ID || c.Status != "draft" || c.Title != "上岗考试" || len(c.Rules) != 1 || c.Rules[0].Ref != "cashier" {
		t.Fatalf("a copy is a draft of the same: %+v", c)
	}
	noErr(t, a.DeleteTrainingExam(ctx, ts.owner, bid, c.ID))
	_, _, err = a.TrainingExamOf(ctx, ts.owner, bid, c.ID)
	wantCode(t, err, "NOT_FOUND")

	noErr(t, a.EndTrainingExam(ctx, ts.owner, bid, e.ID))
	wantCode(t, a.EndTrainingExam(ctx, ts.owner, bid, e.ID), "EXAM_NOT_LIVE")
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	wantCode(t, err, "FORBIDDEN")
	mine, err := a.MyExams(ctx, ts.cashier, "zh")
	noErr(t, err)
	if len(mine.Pending) != 0 {
		t.Fatalf("an ended exam is not to take: %+v", mine.Pending)
	}
}

// TestTrainingExamTake: the paper (the questions of each manual the person
// may read, exams-only first, none asked twice while others are left, no
// answers on the phone), the marking, two tries, the managers told, the next
// round the next day, "再给一次", the certificate, the scores.
func TestTrainingExamTake(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	for _, u := range []*app.User{ts.cook, ts.manager} {
		_, err := a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, u.ID, uniq("tok"))
		noErr(t, err)
	}
	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}, {Title: "加奶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "one", Text: "茶煮几分钟？", Options: []string{"3", "8", "15"}, Answer: []int{1}, Explain: "8 分钟出味"},
			{Kind: "yesno", Text: "珍珠可以放过夜", Answer: []int{1}},
			{Kind: "many", Text: "哪些要冷藏？", Options: []string{"鲜奶", "糖浆", "珍珠", "杯子"}, Answer: []int{0, 2}},
		}}})
	in := again(tea)
	in.Quiz.Questions[0].Step = tea.Steps[1].ID
	tea, err := a.SaveTrainingManual(ctx, ts.owner, bid, tea.ID, in)
	noErr(t, err)
	tea, err = a.PublishTrainingManual(ctx, ts.owner, bid, tea.ID)
	noErr(t, err)
	secret, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: tea.ID, Kind: "one", Text: "糖浆放几格？",
		Options: []string{"1", "2"}, Answer: []int{1}, ExamOnly: true})
	noErr(t, err)
	hands, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: "上班先洗手", Answer: []int{0}})
	noErr(t, err)
	// a manual the cook may not read: its questions are not theirs to be asked
	hidden := publishedManual(t, ts, "收银", app.TrainingInput{Steps: []app.TrainingStep{{Title: "开机"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{{Kind: "yesno", Text: "收银台不放零食", Answer: []int{0}}}}})
	_, err = a.DB.Exec(ctx, `UPDATE training_manuals SET see_all=false WHERE id=$1`, hidden.ID)
	noErr(t, err)

	// 4 of 奶茶 (one is exams-only), 1 of 其他, 1 of 收银: 5 questions
	// the cook may be asked; pass 75, 2 tries, 12 months
	ein := examInput("后厨上岗考试", app.ExamScope{Manual: tea.ID, N: 4}, app.ExamScope{Manual: 0, N: 1}, app.ExamScope{Manual: hidden.ID, N: 1})
	ein.Rules = []app.TrainingRule{{Target: "post", Ref: "station:" + strconv.FormatInt(ts.station, 10)}}
	twelve := 12
	ein.ValidMonths = &twelve
	days := 7
	ein.DueDays = &days
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, ein)
	noErr(t, err)
	e, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if pushesTo(t, ts.cook.ID, "sys.push.exm.new") != 1 || pushesTo(t, ts.packer.ID, "sys.push.exm.new") != 0 {
		t.Fatal("the cook is told, the packer is not asked")
	}
	sh, err := a.MyTraining(ctx, ts.cook, "zh")
	noErr(t, err)
	if sh.ExamsLeft != 1 || sh.ExamNextDue == nil || sh.ExamDueSoon {
		t.Fatalf("one exam to take, due in a week: %+v", sh)
	}
	mine, err := a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Pending) != 1 || mine.Pending[0].Left != 2 || mine.Pending[0].Questions != 6 || mine.Pending[0].DueOn == nil {
		t.Fatalf("the exam to take: %+v", mine)
	}
	_, err = a.StartExam(ctx, ts.packer, e.ID, "zh")
	wantCode(t, err, "NOT_FOUND")

	v, err := a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	keys := []string{}
	for _, q := range v.Questions {
		keys = append(keys, q.Key)
		if q.Answer != nil || q.Explain != "" || q.Right != nil {
			t.Fatalf("no answer before handing in: %+v", q)
		}
	}
	slices.Sort(keys)
	hiddenKey := "q" + strconv.FormatInt(hidden.Quiz.Questions[0].ID, 10)
	if v.Total != 5 || len(v.Questions) != 5 || slices.Contains(keys, hiddenKey) || !slices.Contains(keys, "b"+strconv.FormatInt(secret.ID, 10)) ||
		!slices.Contains(keys, "b"+strconv.FormatInt(hands.ID, 10)) || v.Deadline == nil || v.Done || v.Watermark == "" {
		t.Fatalf("the paper: 奶茶's four and 其他's one, 收银 not read: %v %+v", keys, v)
	}
	// started again: the same try; a try uses one of the round's
	again, err := a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	if again.ID != v.ID || again.Left != 1 {
		t.Fatalf("the try begun is gone on with: %d %d left %d", again.ID, v.ID, again.Left)
	}
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: map[string][]int{v.Questions[0].Key: {7}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveExamAnswers(ctx, ts.packer, v.ID, app.ExamAnswers{})
	wantCode(t, err, "NOT_FOUND")

	// one wrong may still pass (4 of 5 is 80); two cannot: told once, and
	// the answers given stay
	right := allRight(v)
	right[v.Questions[0].Key] = false
	s, err := a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, right), Marked: []string{v.Questions[4].Key, "x"}})
	noErr(t, err)
	if s.Hopeless {
		t.Fatal("one wrong of five may pass")
	}
	right[v.Questions[1].Key] = false
	wrong2 := examPicks(t, ts, v, right)
	s, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: wrong2})
	noErr(t, err)
	if !s.Hopeless {
		t.Fatal("two wrong of five cannot pass")
	}
	s, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v))})
	noErr(t, err)
	if !s.Hopeless || !slices.Equal(s.Picked[v.Questions[1].Key], wrong2[v.Questions[1].Key]) {
		t.Fatalf("the answers given stay once it cannot pass: %+v", s.Picked)
	}
	done, err := a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
	noErr(t, err)
	if !done.Done || *done.Score != 60 || *done.Rights != 3 || *done.Passed || done.Left != 1 {
		t.Fatalf("3 of 5 is 60, not passed: %+v", done)
	}
	wrongs := 0
	for _, q := range done.Questions {
		if q.Answer == nil || q.Right == nil {
			t.Fatalf("the answers after handing in: %+v", q)
		}
		if !*q.Right {
			wrongs++
		}
		if q.Key == "q"+strconv.FormatInt(tea.Quiz.Questions[0].ID, 10) && (q.Explain != "8 分钟出味" || q.StepN != 2 || q.StepTitle != "加奶") {
			t.Fatalf("why, and the step to read: %+v", q)
		}
	}
	if wrongs != 2 {
		t.Fatalf("two wrong: %d", wrongs)
	}
	// handed in again: as it is
	if d2, err := a.SubmitExam(ctx, ts.cook, v.ID, "zh", ""); err != nil || *d2.Score != 60 {
		t.Fatalf("handed in once: %v", err)
	}
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{})
	wantCode(t, err, "EXAM_HANDED_IN")
	// the wrong ones in the wrong book, an exams-only one never
	p, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	book := 0
	for k, m := range p.Mine {
		if m.Book {
			book++
			if k == "b"+strconv.FormatInt(secret.ID, 10) {
				t.Fatal("an exams-only question is not practised")
			}
		}
	}
	if book != 2 && !(book == 1 && !right["b"+strconv.FormatInt(secret.ID, 10)]) {
		t.Fatalf("the wrong ones in the book: %d", book)
	}
	if pushesTo(t, ts.manager.ID, "sys.push.exm.failed") != 0 {
		t.Fatal("a try left: the managers are not told yet")
	}

	// the second try asks the questions again (there are no others); its
	// time runs out: handed in at the deadline with what was saved
	v2, err := a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	if v2.ID == v.ID || v2.Left != 0 {
		t.Fatalf("the second try: %+v", v2)
	}
	r2 := allRight(v2)
	r2[v2.Questions[2].Key] = false
	r2[v2.Questions[3].Key] = false
	_, err = a.SaveExamAnswers(ctx, ts.cook, v2.ID, app.ExamAnswers{Picked: examPicks(t, ts, v2, r2)})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE training_exam_tries SET deadline = now() - interval '1 minute' WHERE id=$1`, v2.ID)
	noErr(t, err)
	_, err = a.SaveExamAnswers(ctx, ts.cook, v2.ID, app.ExamAnswers{Picked: examPicks(t, ts, v2, allRight(v2))})
	wantCode(t, err, "EXAM_TIME_UP")
	d2, err := a.ExamTry(ctx, ts.cook, v2.ID, "zh")
	noErr(t, err)
	if !d2.Done || *d2.Score != 60 || !d2.Waiting {
		t.Fatalf("handed in with what was saved, the next round tomorrow: %+v", d2)
	}
	if pushesTo(t, ts.manager.ID, "sys.push.exm.failed") != 1 || pushesTo(t, ts.cook.ID, "sys.push.exm.failed") != 0 {
		t.Fatal("both tries failed: the manager is told")
	}
	_, err = a.StartExam(ctx, ts.cook, e.ID, "zh")
	wantCode(t, err, "EXAM_NO_TRIES")
	sh, err = a.MyTraining(ctx, ts.cook, "zh")
	noErr(t, err)
	if sh.ExamsLeft != 0 {
		t.Fatalf("waiting for the next round is not one to take now: %d", sh.ExamsLeft)
	}

	// the scores: failed, and the tries
	sc, err := a.ExamScoreTable(ctx, ts.manager, bid)
	noErr(t, err)
	var cell app.ExamCell
	for _, pr := range sc.People {
		if pr.UserID == ts.cook.ID {
			cell = pr.Cells[strconv.FormatInt(e.ID, 10)]
		}
	}
	if cell.State != "failed" || *cell.Best != 60 || cell.Tries != 2 || sc.Stuck != 1 || len(sc.Exams) != 1 || sc.Exams[0].Failed != 1 {
		t.Fatalf("the cook's cell: %+v %+v", cell, sc.Exams)
	}
	_, err = a.ExamScoreTable(ctx, ts.cashier, bid)
	wantCode(t, err, "FORBIDDEN")
	per, err := a.ExamPersonOf(ctx, ts.manager, bid, e.ID, ts.cook.ID)
	noErr(t, err)
	if len(per.Tries) != 2 || per.Cell.State != "failed" {
		t.Fatalf("the cook's tries: %+v", per)
	}
	tv, err := a.ExamTryOf(ctx, ts.owner, bid, v.ID, "zh")
	noErr(t, err)
	if len(tv.Picked) != 5 || tv.Questions[0].Answer == nil {
		t.Fatalf("the store sees a try question by question: %+v", tv)
	}

	// the next day: a new round of two
	_, err = a.DB.Exec(ctx, `UPDATE training_exam_tries SET started_at = started_at - interval '1 day', submitted_at = submitted_at - interval '1 day',
		deadline = deadline - interval '1 day' WHERE exam_id=$1`, e.ID)
	noErr(t, err)
	mine, err = a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Pending) != 1 || mine.Pending[0].Round != 2 || mine.Pending[0].Left != 2 || mine.Pending[0].Waiting || len(mine.Pending[0].History) != 2 {
		t.Fatalf("round two: %+v", mine.Pending)
	}
	// "再给一次" (the cashier may not)
	wantCode(t, a.ExamGiveAgain(ctx, ts.cashier, bid, e.ID, ts.cook.ID), "FORBIDDEN")
	noErr(t, a.ExamGiveAgain(ctx, ts.manager, bid, e.ID, ts.cook.ID))
	if pushesTo(t, ts.cook.ID, "sys.push.exm.again") != 1 {
		t.Fatal("told of the try given")
	}
	v3, err := a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	if v3.Left != 2 || v3.Round != 2 {
		t.Fatalf("three tries this round, one used: %+v", v3)
	}
	_, err = a.SaveExamAnswers(ctx, ts.cook, v3.ID, app.ExamAnswers{Picked: examPicks(t, ts, v3, allRight(v3))})
	noErr(t, err)
	d3, err := a.SubmitExam(ctx, ts.cook, v3.ID, "zh", "")
	noErr(t, err)
	if *d3.Score != 100 || !*d3.Passed || d3.PassedAt == nil || d3.ValidTo == nil {
		t.Fatalf("passed, a certificate for 12 months: %+v", d3)
	}
	_, err = a.StartExam(ctx, ts.cook, e.ID, "zh")
	wantCode(t, err, "EXAM_PASSED")
	mine, err = a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Pending) != 0 || len(mine.Done) != 1 || len(mine.Certs) != 1 || mine.Certs[0].Score != 100 || mine.Certs[0].ValidTo == nil {
		t.Fatalf("the certificate: %+v", mine)
	}
	list, err := a.TrainingExamList(ctx, ts.owner, bid)
	noErr(t, err)
	if list.Exams[0].Passed != 1 || *list.Exams[0].Avg != 100 || list.Rate == nil {
		t.Fatalf("the list: %+v", list.Exams[0])
	}

	// moved off the station: not asked any more, the scores stay
	_, err = a.DB.Exec(ctx, `DELETE FROM staff_posts WHERE user_id=$1`, ts.cook.ID)
	noErr(t, err)
	list, err = a.TrainingExamList(ctx, ts.owner, bid)
	noErr(t, err)
	if list.Exams[0].Takers != 0 {
		t.Fatalf("the cook is no longer asked: %+v", list.Exams[0])
	}
	mine, err = a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Certs) != 1 {
		t.Fatal("the certificate stays")
	}
}

// TestTrainingExamPaper: exams-only questions first, then those not asked
// before, the rest only when none are left.
func TestTrainingExamPaper(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m := publishedManual(t, ts, "收店", app.TrainingInput{Steps: []app.TrainingStep{{Title: "关火"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "yesno", Text: "走前关燃气", Answer: []int{0}},
			{Kind: "yesno", Text: "冰箱可以断电", Answer: []int{1}},
		}}})
	secret, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: "钥匙交店长", Answer: []int{0},
		ExamOnly: true})
	noErr(t, err)
	in := examInput("收店抽查", app.ExamScope{Manual: m.ID, N: 1})
	in.Tries, in.Minutes = 4, 0
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	seen := []string{}
	for i := 0; i < 4; i++ {
		v, err := a.StartExam(ctx, ts.cook, e.ID, "zh")
		noErr(t, err)
		if len(v.Questions) != 1 || v.Deadline != nil {
			t.Fatalf("one question, no time limit: %+v", v)
		}
		seen = append(seen, v.Questions[0].Key)
		_, err = a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
		noErr(t, err)
	}
	if seen[0] != "b"+strconv.FormatInt(secret.ID, 10) || seen[1] == seen[2] || seen[1][0] != 'q' || seen[2][0] != 'q' {
		t.Fatalf("exams-only first, then the two not asked: %v", seen)
	}
}
