package app_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// noonZone puts the store where it is noon now: the reminders' hours.
func noonZone(t *testing.T, branch int64) {
	t.Helper()
	off := 12 - time.Now().UTC().Hour()
	tz := "Etc/GMT"
	if off > 0 {
		tz = fmt.Sprintf("Etc/GMT-%d", off)
	} else if off < 0 {
		tz = fmt.Sprintf("Etc/GMT+%d", -off)
	}
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET timezone=$2 WHERE id=$1`, branch, tz)
	noErr(t, err)
}

// TestTrainingExamRenew: a pass about to run out is asked again 14 days
// before (docs/TRAINING_EXAM_DESIGN.md §7.3); the pass held so far still
// shows until the new one; leaving the page is counted and marked (§10); a
// second phone cannot take the exam while the first is busy.
func TestTrainingExamRenew(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	noonZone(t, bid)
	_, err := a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, ts.cook.ID, uniq("tok"))
	noErr(t, err)
	for _, text := range []string{"上班先洗手", "围裙每天洗", "刀用完放回刀架"} {
		_, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: text, Answer: []int{0}})
		noErr(t, err)
	}
	in := examInput("食品安全季度考试", app.ExamScope{Manual: 0, N: 3})
	in.Rules = []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10)}}
	three := 3
	in.ValidMonths = &three
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)

	// on the first phone: leaves the page 5 times; a second phone is turned away
	v, err := a.StartExamOn(ctx, ts.cook, e.ID, "zh", "phone-a")
	noErr(t, err)
	_, err = a.ExamTryOn(ctx, ts.cook, v.ID, "zh", "phone-b")
	wantCode(t, err, "EXAM_OTHER_PHONE")
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v)), Device: "phone-b"})
	wantCode(t, err, "EXAM_OTHER_PHONE")
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v)), Device: "phone-a", Leaves: 5})
	noErr(t, err)
	// the leaves only go up
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v)), Device: "phone-a", Leaves: 2})
	noErr(t, err)
	// the first phone quiet for a while: the second takes it over
	_, err = a.DB.Exec(ctx, `UPDATE training_exam_tries SET started_at = now() - interval '5 minutes', saved_at = now() - interval '3 minutes' WHERE id=$1`, v.ID)
	noErr(t, err)
	_, err = a.ExamTryOn(ctx, ts.cook, v.ID, "zh", "phone-b")
	noErr(t, err)
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v)), Device: "phone-a"})
	wantCode(t, err, "EXAM_OTHER_PHONE")
	done, err := a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
	noErr(t, err)
	if done.Passed == nil || !*done.Passed || done.Leaves != 5 {
		t.Fatalf("passed, left 5 times: %+v", done)
	}
	sc, err := a.ExamScoreTable(ctx, ts.owner, bid)
	noErr(t, err)
	cell := scoreCell(t, sc, ts.cook.ID, e.ID)
	if cell.State != "passed" || !cell.Flag {
		t.Fatalf("passed, marked for leaving the page: %+v", cell)
	}
	p, err := a.ExamPersonOf(ctx, ts.owner, bid, e.ID, ts.cook.ID)
	noErr(t, err)
	if len(p.Tries) != 1 || p.Tries[0].Leaves != 5 {
		t.Fatalf("the try says 5: %+v", p.Tries)
	}

	// not yet near the end: nothing happens
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	if pushesTo(t, ts.cook.ID, "sys.push.exm.renew") != 0 {
		t.Fatal("three months to go: not asked again")
	}
	// ten days to go: asked again, due the day it runs out
	var validTo string
	noErr(t, a.DB.QueryRow(ctx, `UPDATE training_exam_takers SET valid_to = (now() AT TIME ZONE $3)::date + 10 WHERE exam_id=$1 AND user_id=$2
		RETURNING to_char(valid_to, 'YYYY-MM-DD')`, e.ID, ts.cook.ID, branchZone(t, bid)).Scan(&validTo))
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	if pushesTo(t, ts.cook.ID, "sys.push.exm.renew") != 1 {
		t.Fatal("told to take it again")
	}
	mine, err := a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Pending) != 1 || !mine.Pending[0].Renew || mine.Pending[0].DueOn == nil || *mine.Pending[0].DueOn != validTo ||
		mine.Pending[0].Left != 2 || mine.Pending[0].Round != 2 {
		t.Fatalf("to take again by %s, 2 tries: %+v", validTo, mine.Pending)
	}
	if len(mine.Certs) != 1 || !mine.Certs[0].Renewing || mine.Certs[0].ValidTo == nil || *mine.Certs[0].ValidTo != validTo || mine.Certs[0].Score != 100 {
		t.Fatalf("the pass held still shows: %+v", mine.Certs)
	}
	sc, err = a.ExamScoreTable(ctx, ts.owner, bid)
	noErr(t, err)
	if c := scoreCell(t, sc, ts.cook.ID, e.ID); !c.Renew || !c.Soon || c.ValidTo == nil || *c.ValidTo != validTo {
		t.Fatalf("the table: running out, asked again: %+v", c)
	}
	// not asked twice
	_, err = a.TrainingDueSweep(ctx)
	noErr(t, err)
	if pushesTo(t, ts.cook.ID, "sys.push.exm.renew") != 1 {
		t.Fatal("asked again once")
	}
	// passed again: a new pass, three months on
	v, err = a.StartExam(ctx, ts.cook, e.ID, "zh")
	noErr(t, err)
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, allRight(v))})
	noErr(t, err)
	_, err = a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
	noErr(t, err)
	mine, err = a.MyExams(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(mine.Pending) != 0 || len(mine.Certs) != 1 || mine.Certs[0].Renewing || mine.Certs[0].ValidTo == nil || *mine.Certs[0].ValidTo <= validTo {
		t.Fatalf("a new pass: %+v", mine.Certs)
	}
}

func branchZone(t *testing.T, branch int64) string {
	t.Helper()
	var tz string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT timezone FROM branches WHERE id=$1`, branch).Scan(&tz))
	return tz
}

func scoreCell(t *testing.T, sc *app.ExamScores, user, exam int64) app.ExamCell {
	t.Helper()
	for _, p := range sc.People {
		if p.UserID == user {
			if c, ok := p.Cells[strconv.FormatInt(exam, 10)]; ok {
				return c
			}
		}
	}
	t.Fatalf("no cell for %d, %d", user, exam)
	return app.ExamCell{}
}

// TestTrainingPracticeMore: the store's hardest questions (§6.1), the day's
// three (§6.4), mock exams (§6.5).
func TestTrainingPracticeMore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	keys := []string{}
	for _, text := range []string{"上班先洗手", "围裙每天洗", "刀用完放回刀架", "生熟分开", "冷藏 4 度以下"} {
		q, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: text, Answer: []int{0}})
		noErr(t, err)
		keys = append(keys, q.Key)
	}
	secret, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: "只考不练", Answer: []int{0}, ExamOnly: true})
	noErr(t, err)

	// the day's three: new ones, the same all day
	p, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if p.Daily == nil || len(p.Daily.Keys) != 3 || p.Daily.Closed {
		t.Fatalf("three a day: %+v", p.Daily)
	}
	for _, k := range p.Daily.Keys {
		if k == secret.Key {
			t.Fatal("never an exam-only question")
		}
	}
	again, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if fmt.Sprint(again.Daily.Keys) != fmt.Sprint(p.Daily.Keys) {
		t.Fatalf("the same all day: %v %v", again.Daily.Keys, p.Daily.Keys)
	}
	noErr(t, a.CloseDaily(ctx, ts.cook, p.Daily.Day))
	if again, _ = a.Practice(ctx, ts.cook, "zh"); !again.Daily.Closed {
		t.Fatal("closed: not again today")
	}
	// the owner turns it off
	noErr(t, a.SetPracticeDaily(ctx, ts.owner, bid, false))
	if again, _ = a.Practice(ctx, ts.cook, "zh"); again.Daily != nil {
		t.Fatal("off: none")
	}
	wantCode(t, a.SetPracticeDaily(ctx, ts.cook, bid, true), "FORBIDDEN")
	noErr(t, a.SetPracticeDaily(ctx, ts.owner, bid, true))

	// the order of the three: a wrong one due again first, then new ones
	now := time.Now()
	_, err = a.PracticeAnswers(ctx, ts.packer, []app.PracticeAnswer{{Key: keys[4], Picked: []int{1}, At: now.Add(-2 * time.Minute)},
		{Key: keys[0], Picked: []int{0}, At: now.Add(-time.Minute)}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE training_person_questions SET wrong_at = now() - interval '25 hours' WHERE user_id=$1 AND qkey=$2`, ts.packer.ID, keys[4])
	noErr(t, err)
	p, err = a.Practice(ctx, ts.packer, "zh")
	noErr(t, err)
	if p.Daily == nil || len(p.Daily.Keys) != 3 || p.Daily.Keys[0] != keys[4] {
		t.Fatalf("the wrong one a day on first: %+v", p.Daily)
	}
	for _, k := range p.Daily.Keys[1:] {
		if k == keys[0] {
			t.Fatalf("new ones before one done right: %v", p.Daily.Keys)
		}
	}

	// the hardest: answered by five, mostly wrong
	for i := 0; i < 5; i++ {
		_, err := a.DB.Exec(ctx, `INSERT INTO training_question_stats (merchant_id, qkey, day, tries, rights) VALUES ($1, $2, current_date - $3::int, 1, $4)`,
			branchMerchant(t, bid), keys[2], i, i/4)
		noErr(t, err)
	}
	if p, _ = a.Practice(ctx, ts.cook, "zh"); len(p.Hard) != 1 || p.Hard[0] != keys[2] {
		t.Fatalf("the hardest: %v", p.Hard)
	}

	// a mock exam: kept, the last ten; the store sees how many and the best
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, examInput("上岗考试", app.ExamScope{Manual: 0, N: 3}))
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	m, err := a.SaveMock(ctx, ts.cook, app.MockInput{Exam: &e.ID, Total: 3, Rights: 2, Seconds: 60})
	noErr(t, err)
	if m.Score != 67 || m.Pass != 75 {
		t.Fatalf("2 of 3: 67, the exam's pass mark: %+v", m)
	}
	_, err = a.SaveMock(ctx, ts.cook, app.MockInput{Total: 3, Rights: 4})
	wantCode(t, err, "VALIDATION")
	other := int64(999999999)
	_, err = a.SaveMock(ctx, ts.cook, app.MockInput{Exam: &other, Total: 3, Rights: 1})
	wantCode(t, err, "NOT_FOUND")
	for i := 0; i < 11; i++ {
		_, err = a.SaveMock(ctx, ts.cook, app.MockInput{Total: 5, Rights: 5})
		noErr(t, err)
	}
	p, err = a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(p.Mocks) != 10 || p.Mocks[0].Score != 100 || p.Mocks[0].Pass != 90 {
		t.Fatalf("the last ten: %d %+v", len(p.Mocks), p.Mocks[0])
	}
	sc, err := a.ExamScoreTable(ctx, ts.owner, bid)
	noErr(t, err)
	// the store counts all twelve of the 30 days, though the person's own
	// list keeps the last ten (review 5b80f72 B17a-13)
	for _, row := range sc.People {
		if row.UserID == ts.cook.ID && (row.Practice.Mocks != 12 || row.Practice.MockBest == nil || *row.Practice.MockBest != 100) {
			t.Fatalf("the store sees 12, best 100: %+v", row.Practice)
		}
	}
}
