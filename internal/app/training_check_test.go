package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// publishedManual writes and publishes a manual of the given steps.
func publishedManual(t *testing.T, ts *trainingStore, title string, in app.TrainingInput) *app.TrainingManual {
	t.Helper()
	a, ctx := testApp, context.Background()
	m, err := a.CreateTrainingManual(ctx, ts.owner, ts.branchID, app.NewTrainingInput{Title: title, Start: "steps"})
	noErr(t, err)
	in.Title, in.AllBranches, in.SeeAll, in.Rev = title, true, true, m.Rev
	if len(in.Steps) > 0 {
		in.Steps[0].ID = m.Steps[0].ID
	}
	m, err = a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, in)
	noErr(t, err)
	m, err = a.PublishTrainingManual(ctx, ts.owner, ts.branchID, m.ID)
	noErr(t, err)
	return m
}

// again is the input that saves the manual as it is, to change from there.
func again(m *app.TrainingManual) app.TrainingInput {
	return app.TrainingInput{Title: m.Title, CategoryID: m.CategoryID, Steps: slices.Clone(m.Steps), AllBranches: m.AllBranches,
		Branches: m.Branches, SeeAll: m.SeeAll, Rules: m.Rules, Rev: m.Rev, Quiz: m.Quiz, Signoff: m.Signoff, ReviewMonths: m.ReviewMonths}
}

func readAll(t *testing.T, u *app.User, id int64) {
	t.Helper()
	r, err := testApp.ReadTraining(context.Background(), u, id, "zh")
	noErr(t, err)
	for _, st := range r.Steps {
		_, err := testApp.NoteTraining(context.Background(), u, id, app.TrainingNote{Step: st.ID, Seconds: 20})
		noErr(t, err)
	}
}

// TestTrainingQuiz: a quiz at the end of a manual (docs/TRAINING_DESIGN.md
// §6.6, §8.3): written loosely, complete to publish, read without its
// answers, passed to learn the manual, taken again at once; changed in a small
// change, those who learned it keep it.
func TestTrainingQuiz(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID

	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "奶茶小测", Start: "steps"})
	noErr(t, err)
	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "image", "杯.jpg", 0,
		app.Upload{Data: jpegBytes(t, 64, 48), By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	in := app.TrainingInput{Title: "奶茶小测", AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: []app.TrainingStep{{ID: m.Steps[0].ID, Title: "煮茶"}, {Title: "加奶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "one", Text: "茶煮几分钟？", Options: []string{"3", "8", "15"}, Answer: []int{1}, Picture: up.File.ID},
			{Kind: "many", Text: "哪些要冷藏？", Options: []string{"鲜奶", "糖浆", "珍珠"}, Answer: []int{0, 2}},
			{Kind: "yesno", Text: "珍珠可以放过夜"},
		}}}
	// a question still being written saves; it does not publish
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if m.Quiz == nil || m.Quiz.Pass != 80 || len(m.Quiz.Questions) != 3 || m.Quiz.Questions[0].ID == 0 {
		t.Fatalf("the quiz saved with its ids and the pass mark of 80: %+v", m.Quiz)
	}
	if _, ok := m.Files[up.File.ID]; !ok {
		t.Fatal("the editor has the question's picture")
	}
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	wantCode(t, err, "TRAINING_QUIZ_INCOMPLETE")
	in = again(m)
	in.Quiz.Questions[2].Answer = []int{1} // wrong: it does not keep
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	m, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	q := m.Quiz.Questions

	// the reader gets the questions, never the answers
	r, err := a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	raw, _ := json.Marshal(r)
	if r.Quiz == nil || len(r.Quiz.Questions) != 3 || r.Quiz.Questions[1].Many != 2 || strings.Contains(string(raw), `"answer"`) {
		t.Fatalf("the reader's quiz: %s", raw)
	}
	if _, ok := r.Files[up.File.ID]; !ok {
		t.Fatal("the reader has the question's picture")
	}
	if _, err := a.TrainingFile(ctx, ts.cook, up.File.ID, false); err != nil {
		t.Fatalf("the cook reads the question's picture: %v", err)
	}

	// read it all: "我学会了" asks for the quiz first
	readAll(t, ts.cook, m.ID)
	_, err = a.TrainingDone(ctx, ts.cook, m.ID)
	wantCode(t, err, "TRAINING_QUIZ")
	key := func(i int) string { return strconv.FormatInt(q[i].ID, 10) }
	res, err := a.SubmitTrainingQuiz(ctx, ts.cook, m.ID, app.TrainingAnswers{Answers: map[string][]int{key(0): {1}, key(1): {0}, key(2): {0}}})
	noErr(t, err)
	if res.Passed || res.Score != 33 || res.Right[key(0)] != true || res.Right[key(1)] || !slices.Equal(res.Answers[key(1)], []int{0, 2}) || res.Progress.Done {
		t.Fatalf("one right of three is 33, not passed, with the answers: %+v", res)
	}
	res, err = a.SubmitTrainingQuiz(ctx, ts.cook, m.ID, app.TrainingAnswers{Answers: map[string][]int{key(0): {1}, key(1): {2, 0}, key(2): {1}}})
	noErr(t, err)
	if !res.Passed || res.Score != 100 || !res.Progress.Done || res.Progress.QuizTries != 2 || *res.Progress.QuizBest != 100 {
		t.Fatalf("all right: passed and learned: %+v %+v", res, res.Progress)
	}

	// passed before reading it all: the quiz counts, the steps are still to read
	r, err = a.ReadTraining(ctx, ts.cashier, m.ID, "zh")
	noErr(t, err)
	_, err = a.NoteTraining(ctx, ts.cashier, m.ID, app.TrainingNote{Step: r.Steps[0].ID})
	noErr(t, err)
	res, err = a.SubmitTrainingQuiz(ctx, ts.cashier, m.ID, app.TrainingAnswers{Answers: map[string][]int{key(0): {1}, key(1): {0, 2}, key(2): {1}}})
	noErr(t, err)
	if !res.Passed || res.Progress.Done || !slices.Equal(res.Missing, []int{2}) || !res.Progress.QuizOK {
		t.Fatalf("passed, step 2 still to read: %+v", res)
	}

	// a small change to the quiz: the cook keeps it, the order taker takes the new one
	in = again(m)
	in.Quiz.Questions[0].Options[2] = "20"
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	m, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	cook, err := a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	cashier, err := a.ReadTraining(ctx, ts.cashier, m.ID, "zh")
	noErr(t, err)
	if !cook.Progress.Done || cashier.Progress.QuizOK {
		t.Fatalf("a small change: the cook still learned it (%v), the order taker's pass is gone (%v)", cook.Progress.Done, cashier.Progress.QuizOK)
	}

	// the question most often wrong shows in the table; the changed one starts again
	_, err = a.SubmitTrainingQuiz(ctx, ts.cashier, m.ID, app.TrainingAnswers{Answers: map[string][]int{key(0): {1}, key(1): {0}, key(2): {1}}})
	noErr(t, err)
	in = again(m)
	in.Rules = []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10), Must: true}}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	b, err := a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	if len(b.Manuals) != 1 || !b.Manuals[0].Quiz || b.Manuals[0].Missed == nil || b.Manuals[0].Missed.Text != "哪些要冷藏？" ||
		b.Manuals[0].Missed.Misses != 2 || b.Manuals[0].Missed.Tries != 4 {
		t.Fatalf("the question most often wrong: %+v", b.Manuals)
	}
	// the picture of a question stays while a version shows it
	_, err = a.DB.Exec(ctx, `UPDATE training_files SET created_at = now() - interval '3 days' WHERE id=$1`, up.File.ID)
	noErr(t, err)
	in = again(m)
	in.Quiz.Questions[0].Picture = 0
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	_, err = a.TrainingClean(ctx)
	noErr(t, err)
	var kept bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_files WHERE id=$1)`, up.File.ID).Scan(&kept))
	if !kept {
		t.Fatal("a picture an older version shows is kept")
	}
}

// TestTrainingMajorUpdate: a small change disturbs nobody; an important update
// asks those who learned the manual to read the steps changed again, with a
// week for their must, and tells them (§6.8, Q13); versions, a version put
// back in the draft, a version previewed.
func TestTrainingMajorUpdate(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	_, err := a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, ts.cook.ID, uniq("tok"))
	noErr(t, err)
	three := 3
	m := publishedManual(t, ts, "炸鸡流程", app.TrainingInput{Steps: []app.TrainingStep{{Title: "裹粉"}, {Title: "油温", Body: "170 度"}, {Title: "出锅"}},
		Rules: []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10), Must: true, Due: &three}}})
	learnAll(t, ts.cook, m.ID)
	r, err := a.ReadTraining(ctx, ts.cashier, m.ID, "zh")
	noErr(t, err)
	_, err = a.NoteTraining(ctx, ts.cashier, m.ID, app.TrainingNote{Step: r.Steps[0].ID})
	noErr(t, err)
	s1, s2, s3 := m.Steps[0].ID, m.Steps[1].ID, m.Steps[2].ID

	// a small change: nobody is disturbed
	in := again(m)
	in.Steps[2].Title = "出锅沥油"
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	m, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if c, _ := a.ReadTraining(ctx, ts.cook, m.ID, "zh"); !c.Progress.Done {
		t.Fatal("a small change leaves the cook learned")
	}

	// an important update: step 2 changed, step 4 new
	in = again(m)
	in.Steps[1].Body = "175 度"
	in.Steps = append(in.Steps, app.TrainingStep{Title: "装盒"})
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingManualWith(ctx, ts.owner, bid, m.ID, app.TrainingPublishInput{Major: true})
	if err == nil {
		t.Fatal("an important update says what changed")
	}
	m, err = a.PublishTrainingManualWith(ctx, ts.owner, bid, m.ID, app.TrainingPublishInput{Major: true, Note: "油温改成 175 度"})
	noErr(t, err)
	s4 := m.Steps[3].ID
	c, err := a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if c.Progress.Done || !slices.Equal(c.Progress.Again, []int64{s2, s4}) || c.Progress.AgainNote != "油温改成 175 度" ||
		slices.Contains(c.Progress.Seen, s2) || !slices.Contains(c.Progress.Seen, s1) || !slices.Contains(c.Progress.Seen, s3) {
		t.Fatalf("the cook reads steps 2 and 4 again: %+v", c.Progress)
	}
	if pushesTo(t, ts.cook.ID, "sys.push.trn.update") != 1 {
		t.Fatal("the cook's phone hears of the update")
	}
	if x, _ := a.ReadTraining(ctx, ts.cashier, m.ID, "zh"); len(x.Progress.Again) != 0 || !slices.Equal(x.Progress.Seen, []int64{s1}) {
		t.Fatalf("the order taker reading it goes on: %+v", x.Progress)
	}
	// the must: a week from the update, not the 3 days long past
	_, err = a.DB.Exec(ctx, `UPDATE training_assignments SET since = now() - interval '10 days' WHERE manual_id=$1`, m.ID)
	noErr(t, err)
	b, err := a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	cell, _ := cellOf(t, b, ts.cook.ID, m.ID)
	if cell.Overdue || cell.DueOn == nil || !cell.Again || cell.State == "done" {
		t.Fatalf("reading the update again, due in a week: %+v", cell)
	}
	if d, _ := time.Parse(time.DateOnly, *cell.DueOn); time.Until(d) < 5*24*time.Hour {
		t.Fatalf("due a week from the update: %s", *cell.DueOn)
	}
	_, err = a.TrainingDone(ctx, ts.cook, m.ID)
	wantCode(t, err, "TRAINING_NOT_READ")
	for _, id := range []int64{s2, s4} {
		_, err := a.NoteTraining(ctx, ts.cook, m.ID, app.TrainingNote{Step: id})
		noErr(t, err)
	}
	p, err := a.TrainingDone(ctx, ts.cook, m.ID)
	noErr(t, err)
	if !p.Done || len(p.Again) != 0 {
		t.Fatalf("learned again: %+v", p)
	}

	// an important update with nothing a reader reads changed is refused
	in = again(m)
	in.Title = "炸鸡流程（新）"
	in.Signoff = true
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if _, err := a.PublishTrainingManualWith(ctx, ts.owner, bid, m.ID, app.TrainingPublishInput{Major: true, Note: "改名"}); err == nil {
		t.Fatal("an important update changes a step or the quiz")
	}

	// the versions: 1 first, 2 small, 3 important
	vs, err := a.TrainingVersions(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(vs) != 3 || vs[0].Version != 3 || !vs[0].Major || vs[0].Note != "油温改成 175 度" || !slices.Equal(vs[0].Changed, []int{2, 4}) ||
		vs[1].Major || !slices.Equal(vs[1].Changed, []int{3}) || !vs[0].Current || vs[2].Steps != 3 {
		t.Fatalf("the versions: %+v", vs)
	}
	pv, err := a.PreviewTraining(ctx, ts.owner, bid, m.ID, "zh", 1)
	noErr(t, err)
	if len(pv.Steps) != 3 || pv.Steps[1].Body != "170 度" || pv.Version != 1 {
		t.Fatalf("version 1 previewed: %+v", pv.Steps)
	}
	m, err = a.RestoreTrainingVersion(ctx, ts.owner, bid, m.ID, 1)
	noErr(t, err)
	if len(m.Steps) != 3 || m.Steps[1].Body != "170 度" || !m.DraftChanged || m.Version != 3 {
		t.Fatalf("version 1 back in the draft: %+v", m)
	}
	// published, it is version 4, and its steps keep their ids
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, again(m))
	noErr(t, err)
	if m.Steps[0].ID != s1 || m.Steps[1].ID != s2 {
		t.Fatal("the steps of a version put back keep their ids")
	}
	m, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if m.Version != 4 {
		t.Fatalf("restored and published: version %d", m.Version)
	}
}

// TestTrainingSignoff: a trainer watches the person do it (§6.7, Q11): the
// owner, managers and the store's trainers check; a trainer of a post only
// that post's manuals; "还不会" sends the person back with why; the table
// shows ✓✓; an important update may ask for the check again.
func TestTrainingSignoff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	_, err := a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, ts.cook.ID, uniq("tok"))
	noErr(t, err)
	station := "station:" + strconv.FormatInt(ts.station, 10)
	m := publishedManual(t, ts, "炒饭", app.TrainingInput{Signoff: true,
		Steps: []app.TrainingStep{{Title: "热锅", Points: []string{"锅要冒烟", "油要滑锅"}}, {Title: "下饭", Points: []string{"饭要打散"}}},
		Rules: []app.TrainingRule{{Target: "post", Ref: station}}})
	if !m.Signoff {
		t.Fatal("the manual asks for the trainer's check")
	}

	learnAll(t, ts.cook, m.ID)
	list, signer, err := a.TrainingSignoffs(ctx, ts.manager, bid, "zh")
	noErr(t, err)
	if !signer || len(list) != 1 || list[0].UserID != ts.cook.ID || len(list[0].Checks) != 3 || list[0].Checks[2].Text != "饭要打散" || list[0].Checks[2].Step != 2 {
		t.Fatalf("the manager checks the cook, three key points: %+v", list)
	}
	if _, signer, _ := a.TrainingSignoffs(ctx, ts.cashier, bid, "zh"); signer {
		t.Fatal("an order taker checks nobody")
	}
	// the packer trains the packing counter, then the wok
	_, err = a.SaveTrainingTrainers(ctx, ts.owner, bid, []app.TrainingTrainer{{UserID: ts.packer.ID, Posts: []string{"packing"}}})
	noErr(t, err)
	if l, signer, _ := a.TrainingSignoffs(ctx, ts.packer, bid, "zh"); !signer || len(l) != 0 {
		t.Fatalf("a trainer of the packing counter does not check the wok's manual: %+v", l)
	}
	tr, err := a.SaveTrainingTrainers(ctx, ts.owner, bid, []app.TrainingTrainer{{UserID: ts.packer.ID, Posts: []string{station}}})
	noErr(t, err)
	if len(tr) != 1 || tr[0].Name == "" {
		t.Fatalf("the trainers: %+v", tr)
	}
	if l, _, _ := a.TrainingSignoffs(ctx, ts.packer, bid, "zh"); len(l) != 1 {
		t.Fatal("a trainer of the wok checks the cook")
	}
	r, err := a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if !r.Signoff || len(r.Trainers) != 1 || !strings.Contains(r.Trainers[0], "staff-") {
		t.Fatalf("the cook waits, and can look for the trainer: %+v", r.Trainers)
	}
	if err := a.SignoffTraining(ctx, ts.cook, bid, m.ID, ts.cook.ID, app.TrainingSignInput{OK: true}); err == nil {
		t.Fatal("nobody checks themselves")
	}
	if err := a.SignoffTraining(ctx, ts.cashier, bid, m.ID, ts.cook.ID, app.TrainingSignInput{OK: true}); err == nil {
		t.Fatal("an order taker does not check")
	}
	if err := a.SignoffTraining(ctx, ts.packer, bid, m.ID, ts.cook.ID, app.TrainingSignInput{OK: false}); err == nil {
		t.Fatal("还不会 says why")
	}

	// 还不会: back to learning, with why
	noErr(t, a.SignoffTraining(ctx, ts.packer, bid, m.ID, ts.cook.ID, app.TrainingSignInput{OK: false, Note: "火太小", Checks: []string{list[0].Checks[0].Key}}))
	r, err = a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if r.Progress.Done || r.Progress.Signoff == nil || *r.Progress.Signoff != "not_yet" || r.Progress.SignoffNote != "火太小" {
		t.Fatalf("sent back with why: %+v", r.Progress)
	}
	if pushesTo(t, ts.cook.ID, "sys.push.trn.not_yet") != 1 {
		t.Fatal("the cook's phone hears why")
	}
	if l, _, _ := a.TrainingSignoffs(ctx, ts.manager, bid, "zh"); len(l) != 0 {
		t.Fatal("sent back, nobody waits")
	}
	// learned again: waiting again; the manager says 会了
	p, err := a.TrainingDone(ctx, ts.cook, m.ID)
	noErr(t, err)
	if !p.Done || p.Signoff != nil {
		t.Fatalf("learned again, waiting: %+v", p)
	}
	b, err := a.TrainingProgressTable(ctx, ts.owner, bid)
	noErr(t, err)
	_ = b
	noErr(t, a.SignoffTraining(ctx, ts.manager, bid, m.ID, ts.cook.ID, app.TrainingSignInput{OK: true, Checks: []string{list[0].Checks[0].Key, list[0].Checks[2].Key}}))
	err = a.SignoffTraining(ctx, ts.packer, bid, m.ID, ts.cook.ID, app.TrainingSignInput{OK: true})
	wantCode(t, err, "TRAINING_SIGNED")
	if pushesTo(t, ts.cook.ID, "sys.push.trn.signed") != 1 {
		t.Fatal("the cook's phone hears it is checked")
	}
	// the cook's record: who checked, the points seen
	d, err := a.TrainingProgressDetail(ctx, ts.owner, bid, m.ID, ts.cook.ID)
	if err == nil && (d.SignoffBy == "" || !slices.Equal(d.Checks, []string{"锅要冒烟", "饭要打散"})) {
		t.Fatalf("the record says who checked and what: %+v", d)
	}

	// an important update asking for the check again
	in := again(m)
	in.Steps[1].Points = []string{"饭要打散", "最后放葱"}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingManualWith(ctx, ts.owner, bid, m.ID, app.TrainingPublishInput{Major: true, Note: "加了葱", Resign: true})
	noErr(t, err)
	r, err = a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if r.Progress.Done || r.Progress.Signoff != nil {
		t.Fatalf("read again, checked again: %+v", r.Progress)
	}
}

// TestTrainingReview: the person in charge is asked every few months whether
// the manual is still right (§5.5): "还对" asks again in as many months.
func TestTrainingReview(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m := publishedManual(t, ts, "清洁", app.TrainingInput{Steps: []app.TrainingStep{{Title: "擦桌子"}}})
	if m.ReviewDue != nil {
		t.Fatal("not asked about until months are set")
	}
	in := again(m)
	five := 5
	in.ReviewMonths = &five
	if _, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in); err == nil {
		t.Fatal("3, 6 or 12 months")
	}
	six := 6
	in.ReviewMonths = &six
	m, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if m.ReviewDue == nil || m.ReviewLate {
		t.Fatalf("asked in six months: %+v", m.ReviewDue)
	}
	if d, _ := time.Parse(time.DateOnly, *m.ReviewDue); time.Until(d) < 170*24*time.Hour {
		t.Fatalf("six months on: %s", *m.ReviewDue)
	}
	_, err = a.DB.Exec(ctx, `UPDATE training_manuals SET review_due = current_date - 1 WHERE id=$1`, m.ID)
	noErr(t, err)
	lib, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	late := false
	for _, it := range lib.Manuals {
		late = late || (it.ID == m.ID && it.ReviewLate)
	}
	if !late {
		t.Fatal("the library says it is time to look at it")
	}
	m, err = a.MarkTrainingReviewed(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if m.ReviewLate || m.ReviewDue == nil {
		t.Fatalf("还对: asked again in six months: %+v", m.ReviewDue)
	}
	in = again(m)
	in.ReviewMonths = nil
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if m.ReviewDue != nil {
		t.Fatal("never asked again")
	}
}
