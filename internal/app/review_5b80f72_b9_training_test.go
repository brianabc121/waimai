package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, the ninth batch, training exams and practice (B17a): a
// copy of an exam whose manual was deleted; a live exam saved stays one
// that can be taken; a round's next round after one more try given by hand;
// a try being taken is not failed; the average of those still asked;
// reminding when nobody waits; questions left blank go in the wrong book;
// two answers at a phone time put right both count; an AI draft is not in
// the bank for an import.

// B17a-1, B17a-2: copied, a manual deleted since is left out; saved live,
// an exam keeps someone to take it and questions to draw.
func TestReview5b80f72B9ExamCopyAndLive(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	qs := func(text string) *app.TrainingQuiz {
		return &app.TrainingQuiz{Questions: []app.TrainingQuestion{{Kind: "yesno", Text: text, Answer: []int{0}}}}
	}
	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}}, Quiz: qs("茶要煮 8 分钟")})
	cash := publishedManual(t, ts, "收银", app.TrainingInput{Steps: []app.TrainingStep{{Title: "点钱"}}, Quiz: qs("收钱当面点清")})
	empty := publishedManual(t, ts, "没题", app.TrainingInput{Steps: []app.TrainingStep{{Title: "一步"}}})
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, examInput("上岗", app.ExamScope{Manual: tea.ID, N: 1}, app.ExamScope{Manual: cash.ID, N: 1}))
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE training_manuals SET status = 'off', deleted_at = now() WHERE id=$1`, cash.ID)
	noErr(t, err)
	c, err := a.CopyTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if len(c.Scope) != 1 || c.Scope[0].Manual != tea.ID || c.Questions != 1 {
		t.Fatalf("the copy draws from what is there: %+v", c.Scope)
	}

	in := examInput("上岗", app.ExamScope{Manual: tea.ID, N: 1})
	in.Rules = nil
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	wantCode(t, err, "EXAM_NOBODY")
	in = examInput("上岗", app.ExamScope{Manual: empty.ID, N: 1})
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	wantCode(t, err, "EXAM_NO_QUESTIONS")
	got, _, err := a.TrainingExamOf(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if len(got.Rules) != 1 || len(got.Scope) != 2 {
		t.Fatalf("the live exam as it was: %+v %+v", got.Rules, got.Scope)
	}
}

// B17a-5, B17a-6, B17a-15: a try being taken is not failed; a round used
// up, one more given and not used, the next day is a whole new round; the
// questions left blank are wrong in the wrong book too.
func TestReview5b80f72B9ExamRounds(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "yesno", Text: "茶要煮 8 分钟", Answer: []int{0}},
			{Kind: "yesno", Text: "珍珠可以过夜", Answer: []int{1}},
		}}})
	in := examInput("奶茶考试", app.ExamScope{Manual: tea.ID, N: 2})
	in.Rules = []app.TrainingRule{{Target: "user", Ref: itoa(ts.cook.ID)}}
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)

	// first try: nothing answered
	v, err := a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	_, err = a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
	noErr(t, err)
	p, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	for _, q := range v.Questions {
		if !p.Mine[q.Key].Book {
			t.Fatalf("left blank, not in the wrong book: %s %+v", q.Key, p.Mine[q.Key])
		}
	}
	// the last try begun: not failed while it is taken
	v, err = a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	list, err := a.TrainingExamList(ctx, ts.owner, bid)
	noErr(t, err)
	if list.Exams[0].Failed != 0 || list.Stuck != 0 {
		t.Fatalf("failed while taking it: %+v (stuck %d)", list.Exams[0], list.Stuck)
	}
	_, err = a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
	noErr(t, err)
	// one more given, not used; the next day
	noErr(t, a.ExamGiveAgain(ctx, ts.manager, bid, e.ID, ts.cook.ID))
	_, err = a.DB.Exec(ctx, `UPDATE training_exam_tries SET started_at = started_at - interval '1 day', submitted_at = submitted_at - interval '1 day'
		WHERE exam_id=$1 AND user_id=$2`, e.ID, ts.cook.ID)
	noErr(t, err)
	mine, err := a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Pending) != 1 || mine.Pending[0].Left != 2 {
		t.Fatalf("a whole round the next day: %+v", mine.Pending)
	}
}

// B17a-7, B17a-8: the score table's average is of those still asked;
// reminding an exam nobody waits on says so.
func TestReview5b80f72B9ExamAverageAndNudge(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{{Kind: "yesno", Text: "茶要煮 8 分钟", Answer: []int{0}}}}})
	in := examInput("奶茶考试", app.ExamScope{Manual: tea.ID, N: 1})
	in.Rules = []app.TrainingRule{{Target: "user", Ref: itoa(ts.cook.ID)}, {Target: "user", Ref: itoa(ts.packer.ID)}}
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	for _, u := range []*app.User{ts.cook, ts.packer} {
		v, err := a.StartExam(ctx, u, e.ID, "zh")
		noErr(t, err)
		_, err = a.SaveExamAnswers(ctx, u, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v))})
		noErr(t, err)
		_, err = a.SubmitExam(ctx, u, v.ID, "zh", "")
		noErr(t, err)
	}
	// the packer is no longer asked, with a 40 kept
	in.Rules = in.Rules[:1]
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE training_exam_takers SET best=40 WHERE exam_id=$1 AND user_id=$2`, e.ID, ts.packer.ID)
	noErr(t, err)
	sc, err := a.ExamScoreTable(ctx, ts.owner, bid)
	noErr(t, err)
	for _, x := range sc.Exams {
		if x.ID == e.ID && (x.Avg == nil || *x.Avg != 100) {
			avg := -1
			if x.Avg != nil {
				avg = *x.Avg
			}
			t.Fatalf("the average of those asked: %d", avg)
		}
	}
	_, err = a.NudgeTrainingExam(ctx, ts.owner, bid, e.ID)
	wantCode(t, err, "EXAM_ALL_DONE")
	_, err = a.NudgeTrainingExam(ctx, ts.owner, bid, 1<<40)
	wantCode(t, err, "NOT_FOUND")
	noErr(t, a.EndTrainingExam(ctx, ts.owner, bid, e.ID))
	_, err = a.NudgeTrainingExam(ctx, ts.owner, bid, e.ID)
	wantCode(t, err, "EXAM_NOT_LIVE")
}

// B17a-3: two answers to one question sent with a phone time put right both
// count, in the order sent.
func TestReview5b80f72B9PracticeTimesPutRight(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{{Kind: "yesno", Text: "茶要煮 8 分钟", Answer: []int{0}}}}})
	p, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(p.Questions) == 0 {
		t.Fatal("nothing to practise")
	}
	k := p.Questions[0].Key
	ahead := time.Now().Add(10 * time.Minute)
	mine, err := a.PracticeAnswers(ctx, ts.cook, []app.PracticeAnswer{{Key: k, Picked: []int{1}, At: ahead}, {Key: k, Picked: []int{0}, At: ahead}})
	noErr(t, err)
	if m := mine[k]; m.Answered != 2 || m.Rights != 1 || m.LastRight == nil || !*m.LastRight {
		t.Fatalf("both answers, wrong then right: %+v", m)
	}
}

// B17a-16: a sheet's question the same as an AI draft not taken in is a new
// one for the bank.
func TestReview5b80f72B9ImportBesideDraft(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m := publishedManual(t, ts, "开店检查", app.TrainingInput{Steps: []app.TrainingStep{{Title: "洗手"}}})
	q, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: "冷藏柜要 4 度以下", Answer: []int{0}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE training_bank_questions SET status='draft', source='ai' WHERE id=$1`, q.ID)
	noErr(t, err)
	content := sheet(t, [][]any{
		{"章节 Chapter", "题型 Kind", "题目 Question", "选项A", "选项B", "选项C", "选项D", "选项E", "选项F", "答案 Answer", "解析", "只考不练"},
		{"开店检查", "判断", "冷藏柜要 4 度以下", "", "", "", "", "", "", "对", "", ""},
	})
	r, err := a.ImportBankSheet(ctx, ts.owner, bid, content, true)
	noErr(t, err)
	if r.Rows[0].Result != "new" || !r.Done {
		t.Fatalf("beside a draft: %+v", r.Rows[0])
	}
	// sent again: the same now
	r, err = a.ImportBankSheet(ctx, ts.owner, bid, content, true)
	noErr(t, err)
	if r.Rows[0].Result != "same" {
		t.Fatalf("sent again: %+v", r.Rows[0])
	}
}
