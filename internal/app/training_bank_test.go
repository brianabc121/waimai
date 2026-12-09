package app_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Training exams, the first batch (docs/TRAINING_EXAM_DESIGN.md §5, §6, §13.5).

func bankHas(b *app.TrainingBank, key string) *app.BankQuestion {
	for i := range b.Questions {
		if b.Questions[i].Key == key {
			return &b.Questions[i]
		}
	}
	return nil
}

func practiceKeys(p *app.TrainingPractice) []string {
	out := []string{}
	for _, q := range p.Questions {
		out = append(out, q.Key)
	}
	return out
}

// TestTrainingBank: the published manuals' quiz questions are in the bank,
// read-only; questions written in the bank, of a manual or of none ("其他"),
// complete with an explanation and the step that tells them; only those who
// manage manuals write them.
func TestTrainingBank(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID

	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}, {Title: "加奶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "one", Text: "茶煮几分钟？", Options: []string{"3", "8", "15"}, Answer: []int{1}, Explain: "8 分钟出味"},
			{Kind: "yesno", Text: "珍珠可以放过夜", Answer: []int{1}},
		}}})
	draft, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "还没写完", Start: "steps"})
	noErr(t, err)

	b, err := a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if len(b.Chapters) != 3 || b.Chapters[2].ID != 0 || !b.Others || b.WrongClear != 2 {
		t.Fatalf("a chapter a manual, the draft too, and 其他 last: %+v", b.Chapters)
	}
	q0 := bankHas(b, "q"+strconv.FormatInt(tea.Quiz.Questions[0].ID, 10))
	if q0 == nil || q0.Source != "quiz" || q0.Editable || q0.Explain != "8 分钟出味" || q0.Rate != nil || len(b.Questions) != 2 {
		t.Fatalf("the quiz's questions, read-only, with the explanation: %+v", b.Questions)
	}

	// a question of the bank: complete to save, the step of its manual kept
	step := tea.Steps[1].ID
	_, err = a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: tea.ID, Kind: "many", Text: "哪些要冷藏？",
		Options: []string{"鲜奶", "糖浆", "珍珠"}})
	wantCode(t, err, "TRAINING_QUESTION_INCOMPLETE")
	milk, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: tea.ID, Kind: "many", Text: "哪些要冷藏？",
		Options: []string{"鲜奶", "糖浆", "珍珠"}, Answer: []int{2, 0}, Explain: "开了的奶和煮好的珍珠都冷藏", Step: step})
	noErr(t, err)
	if milk.Source != "hand" || !slices.Equal(milk.Answer, []int{0, 2}) || milk.Step != step || !milk.Editable || milk.Chapter != tea.ID {
		t.Fatalf("the question saved: %+v", milk)
	}
	// a step of another manual is not this one's
	other, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: "上班先洗手", Answer: []int{0},
		Step: step})
	noErr(t, err)
	if other.Chapter != 0 || other.Step != 0 {
		t.Fatalf("a question of 其他 points at no step: %+v", other)
	}
	pic, err := a.UploadBankPicture(ctx, ts.owner, bid, "手.jpg", app.Upload{Data: jpegBytes(t, 64, 48),
		By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	secret, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: tea.ID, Kind: "one", Text: "糖浆放几格？",
		Options: []string{"1", "2"}, Answer: []int{1}, Picture: pic.ID, ExamOnly: true})
	noErr(t, err)
	if _, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: draft.ID, Kind: "yesno", Text: "草稿也能加题",
		Answer: []int{0}}); err != nil {
		t.Fatalf("a manual still a draft takes questions: %v", err)
	}
	_, err = a.SaveBankQuestion(ctx, ts.cashier, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: "收银加题", Answer: []int{0}})
	wantCode(t, err, "FORBIDDEN")
	_, err = a.TrainingBankOf(ctx, ts.cashier, bid)
	wantCode(t, err, "FORBIDDEN")
	// the manager manages manuals by default
	edited, err := a.SaveBankQuestion(ctx, ts.manager, bid, other.ID, app.BankQuestionInput{Kind: "yesno", Text: "上班先洗手，再戴手套",
		Answer: []int{0}})
	noErr(t, err)
	if edited.Text != "上班先洗手，再戴手套" || edited.ID != other.ID {
		t.Fatalf("changed in place: %+v", edited)
	}
	// a quiz question is changed in its manual: the bank has no such question
	_, err = a.SaveBankQuestion(ctx, ts.owner, bid, 1<<40, app.BankQuestionInput{Kind: "yesno", Text: "x", Answer: []int{0}})
	wantCode(t, err, "NOT_FOUND")

	b, err = a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if b.Chapters[0].Quiz != 2 || b.Chapters[0].Bank != 2 || b.Chapters[2].Bank != 1 || len(b.Questions) != 6 {
		t.Fatalf("2 of the quiz and 2 of the bank in 奶茶, 1 in 其他: %+v", b.Chapters)
	}
	if _, ok := b.Files[pic.ID]; !ok {
		t.Fatal("the bank has its pictures")
	}

	// a quiz question points at a step too; a copy of the manual points at its own
	in := again(tea)
	in.Quiz.Questions[0].Step = tea.Steps[1].ID
	in.Quiz.Questions[1].Step = 12345 // not a step of it: dropped
	tea, err = a.SaveTrainingManual(ctx, ts.owner, bid, tea.ID, in)
	noErr(t, err)
	if tea.Quiz.Questions[0].Step != tea.Steps[1].ID || tea.Quiz.Questions[1].Step != 0 {
		t.Fatalf("the quiz's steps: %+v", tea.Quiz.Questions)
	}
	tea, err = a.PublishTrainingManual(ctx, ts.owner, bid, tea.ID)
	noErr(t, err)
	cp, err := a.CopyTrainingManual(ctx, ts.owner, bid, tea.ID)
	noErr(t, err)
	if cp.Quiz.Questions[0].Step != cp.Steps[1].ID || cp.Steps[1].ID == tea.Steps[1].ID {
		t.Fatalf("the copy's question points at the copy's step: %+v %+v", cp.Quiz.Questions[0], cp.Steps)
	}

	// a question taken out of the bank
	noErr(t, a.DeleteBankQuestion(ctx, ts.owner, bid, secret.ID))
	b, err = a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if bankHas(b, secret.Key) != nil {
		t.Fatal("deleted, it is out of the bank")
	}
	wantCode(t, a.SetWrongClear(ctx, ts.owner, bid, 4), "VALIDATION")
	noErr(t, a.SetWrongClear(ctx, ts.owner, bid, 3))
	l, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	if l.WrongClear != 3 {
		t.Fatalf("the library says 3: %d", l.WrongClear)
	}
}

// TestTrainingPractice: a person practises the questions of the manuals they
// may read, never one asked in exams only; a wrong answer puts a question in
// the wrong book, right ones in a row take it out (§6.3); answers sent again
// count once; the share right shows from 5 answers (§5.3).
func TestTrainingPractice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID

	tea := publishedManual(t, ts, "奶茶", app.TrainingInput{Steps: []app.TrainingStep{{Title: "煮茶"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "one", Text: "茶煮几分钟？", Options: []string{"3", "8", "15"}, Answer: []int{1}},
		}}})
	// the wok's manual is the cook's only
	wok, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "炒锅", Start: "steps"})
	noErr(t, err)
	wok, err = a.SaveTrainingManual(ctx, ts.owner, bid, wok.ID, app.TrainingInput{Title: "炒锅", AllBranches: true, Rev: wok.Rev,
		Steps: []app.TrainingStep{{ID: wok.Steps[0].ID, Title: "热锅"}},
		Rules: []app.TrainingRule{{Target: "post", Ref: "station:" + strconv.FormatInt(ts.station, 10)}},
		Quiz:  &app.TrainingQuiz{Questions: []app.TrainingQuestion{{Kind: "yesno", Text: "锅要烧到冒烟", Answer: []int{0}}}}})
	noErr(t, err)
	wok, err = a.PublishTrainingManual(ctx, ts.owner, bid, wok.ID)
	noErr(t, err)
	milk, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: tea.ID, Kind: "many", Text: "哪些要冷藏？",
		Options: []string{"鲜奶", "糖浆", "珍珠"}, Answer: []int{0, 2}, Explain: "开了的奶和煮好的珍珠都冷藏", Step: tea.Steps[0].ID})
	noErr(t, err)
	pic, err := a.UploadBankPicture(ctx, ts.owner, bid, "手.jpg", app.Upload{Data: jpegBytes(t, 64, 48),
		By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	hands, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: "上班先洗手", Answer: []int{0},
		Picture: pic.ID})
	noErr(t, err)
	pic2, err := a.UploadBankPicture(ctx, ts.owner, bid, "秘.jpg", app.Upload{Data: jpegBytes(t, 64, 48),
		By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	secret, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Chapter: tea.ID, Kind: "yesno", Text: "只在考试出现",
		Answer: []int{0}, Picture: pic2.ID, ExamOnly: true})
	noErr(t, err)
	teaQ := "q" + strconv.FormatInt(tea.Quiz.Questions[0].ID, 10)
	wokQ := "q" + strconv.FormatInt(wok.Quiz.Questions[0].ID, 10)

	// the packer reads 奶茶, not the wok's manual; the cook both
	p, err := a.Practice(ctx, ts.packer, "zh")
	noErr(t, err)
	if keys := practiceKeys(p); !slices.Equal(keys, []string{teaQ, milk.Key, hands.Key}) {
		t.Fatalf("the packer practises 奶茶 and 其他, in order: %v", keys)
	}
	if len(p.Chapters) != 2 || p.Chapters[0].Title != "奶茶" || p.Chapters[1].Key[0] != 'o' || p.Chapters[0].Clear != 2 {
		t.Fatalf("a chapter a manual, 其他 last: %+v", p.Chapters)
	}
	if q := p.Questions[1]; !slices.Equal(q.Answer, []int{0, 2}) || q.Explain == "" || q.Step != tea.Steps[0].ID || q.StepN != 1 || q.StepTitle != "煮茶" ||
		q.Chapter != p.Chapters[0].Key {
		t.Fatalf("practice has the answer, the explanation, the step: %+v", q)
	}
	if _, ok := p.Files[pic.ID]; !ok {
		t.Fatal("practice has the question's picture")
	}
	if _, err := a.TrainingFile(ctx, ts.packer, pic.ID, false); err != nil {
		t.Fatalf("the packer reads the picture of a question of 其他: %v", err)
	}
	if _, err := a.TrainingFile(ctx, ts.packer, pic2.ID, false); err == nil {
		t.Fatal("the picture of a question asked in exams only is not the packer's")
	}
	if slices.Contains(practiceKeys(p), secret.Key) {
		t.Fatal("a question asked in exams only is never practised")
	}
	pc, err := a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if keys := practiceKeys(pc); !slices.Contains(keys, wokQ) || len(keys) != 4 {
		t.Fatalf("the cook practises the wok's manual too: %v", keys)
	}

	// wrong, then right twice: in the book, then out
	at := time.Now().Add(-time.Hour)
	tick := func() time.Time { at = at.Add(time.Minute); return at }
	answer := func(u *app.User, key string, picked ...int) app.PracticeMine {
		t.Helper()
		mine, err := a.PracticeAnswers(ctx, u, []app.PracticeAnswer{{Key: key, Picked: picked, At: tick()}})
		noErr(t, err)
		return mine[key]
	}
	m := answer(ts.packer, milk.Key, 0) // one of two: wrong
	if !m.Book || m.Misses != 1 || m.Answered != 1 || m.Rights != 0 || m.WrongAt == nil || *m.LastRight {
		t.Fatalf("wrong: in the book: %+v", m)
	}
	m = answer(ts.packer, milk.Key, 2, 0)
	if !m.Book || m.Streak != 1 || m.Rights != 1 {
		t.Fatalf("right once: still in the book: %+v", m)
	}
	m = answer(ts.packer, milk.Key, 0, 2)
	if m.Book || m.Streak != 0 || m.Answered != 3 {
		t.Fatalf("right twice in a row: out of the book: %+v", m)
	}
	// sent again (the phone did not hear back): counted once
	again := app.PracticeAnswer{Key: milk.Key, Picked: []int{1}, At: tick()}
	_, err = a.PracticeAnswers(ctx, ts.packer, []app.PracticeAnswer{again})
	noErr(t, err)
	mine, err := a.PracticeAnswers(ctx, ts.packer, []app.PracticeAnswer{again, {Key: wokQ, Picked: []int{0}, At: tick()},
		{Key: secret.Key, Picked: []int{0}, At: tick()}})
	noErr(t, err)
	if m := mine[milk.Key]; m.Answered != 4 || m.Misses != 2 || !m.Book {
		t.Fatalf("the answer sent twice counts once: %+v", m)
	}
	if _, ok := mine[wokQ]; ok {
		t.Fatal("an answer to a question the packer does not practise is dropped")
	}
	if _, ok := mine[secret.Key]; ok {
		t.Fatal("an answer to a question asked in exams only is dropped")
	}
	// answers kept offline come in any order: taken in the order given
	mine, err = a.PracticeAnswers(ctx, ts.packer, []app.PracticeAnswer{
		{Key: hands.Key, Picked: []int{0}, At: at.Add(3 * time.Minute)},
		{Key: hands.Key, Picked: []int{1}, At: at.Add(2 * time.Minute)},
	})
	noErr(t, err)
	if m := mine[hands.Key]; !m.Book || m.Streak != 1 || m.Misses != 1 || !*m.LastRight || m.Answered != 2 {
		t.Fatalf("wrong, then right: in the book, one right since: %+v", m)
	}
	at = at.Add(3 * time.Minute)

	// the owner sets 1: right once takes it out
	noErr(t, a.SetWrongClear(ctx, ts.owner, bid, 1))
	m = answer(ts.packer, milk.Key, 0, 2)
	if m.Book {
		t.Fatalf("right once, and 1 is enough: %+v", m)
	}

	// star, and out of the book by hand
	yes := true
	mk, err := a.PracticeMark(ctx, ts.packer, teaQ, &yes, false)
	noErr(t, err)
	if !mk.Star || mk.Answered != 0 {
		t.Fatalf("starred, never answered: %+v", mk)
	}
	answer(ts.packer, teaQ, 0)
	mk, err = a.PracticeMark(ctx, ts.packer, teaQ, nil, true)
	noErr(t, err)
	if mk.Book || !mk.Star {
		t.Fatalf("out of the book by hand, still starred: %+v", mk)
	}
	_, err = a.PracticeMark(ctx, ts.packer, wokQ, &yes, false)
	wantCode(t, err, "NOT_FOUND")
	p, err = a.Practice(ctx, ts.packer, "zh")
	noErr(t, err)
	if m := p.Mine[teaQ]; !m.Star || m.Answered != 1 {
		t.Fatalf("practice has what the packer did: %+v", p.Mine)
	}
	if _, ok := p.Mine[wokQ]; ok {
		t.Fatal("only questions practised")
	}

	// the share right in the bank: from 5 answers, all the people's
	b, err := a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if q := bankHas(b, milk.Key); q.Tries != 5 || q.Rate == nil || *q.Rate != 60 {
		t.Fatalf("5 answers, 3 right: 60%%: %+v", q)
	}
	if q := bankHas(b, hands.Key); q.Tries != 2 || q.Rate != nil {
		t.Fatalf("2 answers: no share yet: %+v", q)
	}
	if c := b.Chapters[0]; c.Rate == nil || *c.Rate != 60 {
		t.Fatalf("the chapter's share, of its questions answered often enough: %+v", c)
	}
	var days, answered int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), coalesce(sum(answered), 0) FROM training_practice_days WHERE user_id=$1`, ts.packer.ID).
		Scan(&days, &answered))
	if days < 1 || answered != 8 {
		t.Fatalf("the packer's days of practice: %d days, %d answers", days, answered)
	}

	// deleted, it is not practised; an answer to it is dropped
	noErr(t, a.DeleteBankQuestion(ctx, ts.owner, bid, hands.ID))
	p, err = a.Practice(ctx, ts.packer, "zh")
	noErr(t, err)
	if slices.Contains(practiceKeys(p), hands.Key) {
		t.Fatal("deleted, it is out of practice")
	}
	if _, err := a.TrainingFile(ctx, ts.packer, pic.ID, false); err == nil {
		t.Fatal("the picture of a deleted question is no longer the packer's")
	}
}

// TestTrainingPracticeTranslated: practice reads in the person's language:
// the questions of the quiz and of the bank, their options and explanations,
// the manuals' titles (§12).
func TestTrainingPracticeTranslated(t *testing.T) {
	need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	a := app.New(testApp.DB, "test-secret")
	a.Translator = &markTranslator{}
	m, err := a.CreateTrainingManual(ctx, ts.owner, ts.branchID, app.NewTrainingInput{Title: "洗手", Start: "steps"})
	noErr(t, err)
	_, err = a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, app.TrainingInput{Title: "洗手", AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: []app.TrainingStep{{ID: m.Steps[0].ID, Title: "打湿"}},
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{
			{Kind: "one", Text: "洗多久？", Options: []string{"五秒", "二十秒"}, Answer: []int{1}, Explain: "唱完一首歌"}}}})
	noErr(t, err)
	m, err = a.PublishTrainingManual(ctx, ts.owner, ts.branchID, m.ID)
	noErr(t, err)
	b, err := a.SaveBankQuestion(ctx, ts.owner, ts.branchID, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "one", Text: "用什么洗？",
		Options: []string{"洗手液", "清水"}, Answer: []int{0}, Explain: "要起泡"})
	noErr(t, err)
	// a question pointing at a step: the step's title too
	_, err = a.SaveBankQuestion(ctx, ts.owner, ts.branchID, 0, app.BankQuestionInput{Chapter: m.ID, Kind: "yesno", Text: "先打湿",
		Answer: []int{0}, Step: m.Steps[0].ID})
	noErr(t, err)
	noErr(t, a.TranslateMenu(ctx, ts.branchID, false))
	p, err := a.Practice(ctx, ts.cook, "th")
	noErr(t, err)
	q := "q" + strconv.FormatInt(m.Quiz.Questions[0].ID, 10)
	want := map[string]string{"m" + strconv.FormatInt(m.ID, 10): "th:洗手", "s" + strconv.FormatInt(m.Steps[0].ID, 10): "th:打湿", q: "th:洗多久？", q + ".o1": "th:二十秒", q + ".x": "th:唱完一首歌",
		b.Key: "th:用什么洗？", b.Key + ".o0": "th:洗手液", b.Key + ".x": "th:要起泡"}
	for k, v := range want {
		if p.Tr[k] != v {
			t.Fatalf("%s in Thai: %q (%v)", k, p.Tr[k], p.Tr)
		}
	}
	p, err = a.Practice(ctx, ts.cook, "zh")
	noErr(t, err)
	if len(p.Tr) != 0 {
		t.Fatalf("in Chinese: %v", p.Tr)
	}
}
