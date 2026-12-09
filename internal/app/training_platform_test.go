package app_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Training manuals, the fifth batch (docs/TRAINING_DESIGN.md §14, §15): the
// writing help, the platform's templates, the space.

// trainingAI turns the writing help on with the tests' stand-in, at most day
// asks a merchant a day, until the test ends.
func trainingAI(t *testing.T, on bool, day int) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.AdminSaveTrainingPlatform(ctx, app.AdminActor{ID: 1}, app.TrainingPlatform{AIOn: on, AIModel: "stub", AIDay: day})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(ctx, `UPDATE training_platform SET ai_on=false, ai_model='claude-haiku-5-5', ai_day=20`)
	})
}

// Steps from words pasted, five questions from the steps; counted to the
// merchant, at most so many a day; off until the platform turns it on.
func TestTrainingAI(t *testing.T) {
	need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	// an app with the model gateway, which puts the calls down
	a := settingsApp(t, config.Config{})
	bid := ts.branchID
	recipe := "打两个鸡蛋，加盐搅匀。\n锅里放油，小火煎 2 分钟。\n翻面再煎一会儿，出锅装盘。"

	trainingAI(t, false, 3)
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "煎蛋", Start: "steps"})
	noErr(t, err)
	if m.AI == nil || m.AI.On {
		t.Fatalf("off until the platform turns it on: %+v", m.AI)
	}
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{Text: recipe})
	wantCode(t, err, "AI_WRITE_OFF")

	trainingAI(t, true, 3)
	m, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if !m.AI.On || m.AI.Left != 3 || !m.AI.PDF || len(m.AI.PDFs) != 0 {
		t.Fatalf("the writing help: %+v", m.AI)
	}
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{Text: "鸡蛋"})
	wantCode(t, err, "TRAINING_AI_SHORT")
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{Text: strings.Repeat("煎", 8001)})
	wantCode(t, err, "VALIDATION")
	// one who does not manage manuals asks nothing
	if _, err := a.TrainingAISteps(ctx, ts.packer, bid, m.ID, app.TrainingAIIn{Text: recipe}); err == nil {
		t.Fatal("a packer drafted steps")
	}

	steps, err := a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{Text: recipe})
	noErr(t, err)
	if len(steps) != 3 || steps[0].Title != "打两个鸡蛋" || steps[1].Timer != 60 || steps[1].Points[0] != "看好时间" || steps[0].ID != 0 {
		t.Fatalf("the steps drafted: %+v", steps)
	}
	// the draft is the editor's to keep: saved, the steps get their ids
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: m.Title, AllBranches: true, SeeAll: true, Rev: m.Rev, Steps: steps})
	noErr(t, err)
	if len(m.Steps) != 3 || m.Steps[2].ID == 0 {
		t.Fatalf("saved: %+v", m.Steps)
	}

	qs, err := a.TrainingAIQuiz(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(qs) != 4 || qs[0].Kind != "one" || qs[0].Options[0] != "打两个鸡蛋" || len(qs[0].Answer) != 1 || qs[1].Kind != "yesno" || qs[2].Text != "看好时间" {
		t.Fatalf("the quiz drafted: %+v", qs)
	}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: m.Title, AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: m.Steps, Quiz: &app.TrainingQuiz{Questions: qs}})
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)

	// three a day: the third is the last
	_, err = a.TrainingAIQuiz(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	_, err = a.TrainingAIQuiz(ctx, ts.owner, bid, m.ID)
	wantCode(t, err, "AI_WRITE_LIMIT")
	m, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if m.AI.Left != 0 {
		t.Fatalf("asks left: %d", m.AI.Left)
	}
	// a manual with no words has nothing to ask about
	empty, err := a.CreateTrainingManual(ctx, ts.manager, bid, app.NewTrainingInput{Title: "空的", Start: "steps"})
	noErr(t, err)
	_, err = a.TrainingAIQuiz(ctx, ts.manager, bid, empty.ID)
	wantCode(t, err, "TRAINING_AI_SHORT")

	// what it cost is the merchant's, on the Token usage page
	var calls int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature='training_write' AND ref_kind='training_manual' AND ref_id=$1
		AND branch_id=$2`, m.ID, bid).Scan(&calls))
	if calls != 3 {
		t.Fatalf("calls recorded: %d", calls)
	}
}

// Steps from a PDF of the manual: only a PDF the manual shows, not too long.
func TestTrainingAIFromPDF(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	trainingAI(t, true, 10)
	by := app.UploadActor{Type: "staff", ID: ts.owner.ID}
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "员工守则", Start: "doc"})
	noErr(t, err)
	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "pdf", "守则.pdf", 0, app.Upload{Data: samplePDF(2), By: by})
	noErr(t, err)
	// being turned into pages it is not ready
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{PDF: up.File.ID})
	wantCode(t, err, "NOT_FOUND")
	// pretend the pages were made (poppler is not needed for this)
	_, err = a.DB.Exec(ctx, `UPDATE training_files SET state='ready', data=src_data, size=src_size, src_data=NULL, src_size=0, pages=2 WHERE id=$1`, up.File.ID)
	noErr(t, err)
	m, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(m.AI.PDFs) != 1 || m.AI.PDFs[0].ID != up.File.ID || m.AI.PDFs[0].Pages != 2 || m.AI.PDFs[0].Big {
		t.Fatalf("the manual's PDFs: %+v", m.AI.PDFs)
	}
	steps, err := a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{PDF: up.File.ID})
	noErr(t, err)
	if len(steps) != 2 || !strings.HasPrefix(steps[0].Body, "守则.pdf") {
		t.Fatalf("steps of the PDF: %+v", steps)
	}
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{PDF: up.File.ID, Text: "两样都给了，两样都给了，两样都给了"})
	wantCode(t, err, "VALIDATION")
	// another manual's PDF is not this one's
	other, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "别的", Start: "steps"})
	noErr(t, err)
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, other.ID, app.TrainingAIIn{PDF: up.File.ID})
	wantCode(t, err, "NOT_FOUND")
	// too long for the model
	_, err = a.DB.Exec(ctx, `UPDATE training_files SET pages=80 WHERE id=$1`, up.File.ID)
	noErr(t, err)
	_, err = a.TrainingAISteps(ctx, ts.owner, bid, m.ID, app.TrainingAIIn{PDF: up.File.ID})
	wantCode(t, err, "TRAINING_AI_PDF_BIG")
}

// The platform's templates: by country, in the store's language, copied
// into the library as a draft of the merchant's own.
func TestTrainingTemplates(t *testing.T) {
	need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	a := app.New(testApp.DB, "test-secret")
	a.Translator = &markTranslator{}
	actor := app.AdminActor{ID: 1}

	// the first eight are there
	all, err := a.AdminTrainingTemplates(ctx)
	noErr(t, err)
	seeded := map[string]bool{}
	for _, x := range all {
		seeded[x.Title] = x.Status == "published" && len(x.Steps) > 0
	}
	for _, title := range []string{"洗手和个人卫生", "食品安全和保存温度", "过敏原", "开店和收店检查", "收银和交班点钞", "骑手送餐规范", "消防和用电", "顾客投诉怎么处理"} {
		if !seeded[title] {
			t.Fatalf("the template %s is not there", title)
		}
	}

	_, err = a.AdminSaveTrainingTemplate(ctx, actor, 0, app.TrainingTemplateIn{Title: "空模板", Status: "published"})
	wantCode(t, err, "TRAINING_TPL_EMPTY")
	_, err = a.AdminSaveTrainingTemplate(ctx, actor, 0, app.TrainingTemplateIn{Title: "x", Status: "draft", Countries: []string{"Philippines"}})
	wantCode(t, err, "VALIDATION")
	th, err := a.AdminSaveTrainingTemplate(ctx, actor, 0, app.TrainingTemplateIn{Title: "泰国开店检查 " + uniq("t"), Icon: "🔑", Status: "published",
		Countries: []string{"th", "TH"}, Steps: []app.TrainingStep{{Title: "看温度", Body: "冷藏 5°C 以下", Points: []string{"记下来"}, Timer: 30}}})
	noErr(t, err)
	if len(th.Countries) != 1 || th.Countries[0] != "TH" || th.PublishedAt == nil {
		t.Fatalf("saved: %+v", th)
	}
	draft, err := a.AdminSaveTrainingTemplate(ctx, actor, 0, app.TrainingTemplateIn{Title: "还没写完 " + uniq("t"), Status: "draft"})
	noErr(t, err)

	ids := func(list []app.TrainingTemplateBrief) map[int64]app.TrainingTemplateBrief {
		out := map[int64]app.TrainingTemplateBrief{}
		for _, x := range list {
			out[x.ID] = x
		}
		return out
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', menu_lang='zh' WHERE id=$1`, bid)
	noErr(t, err)
	list, err := a.TrainingTemplates(ctx, ts.owner, bid)
	noErr(t, err)
	got := ids(list)
	if _, ok := got[th.ID]; ok {
		t.Fatal("a template for Thailand shown in the Philippines")
	}
	if _, ok := got[draft.ID]; ok {
		t.Fatal("a draft shown to merchants")
	}
	if len(list) < 8 {
		t.Fatalf("templates: %d", len(list))
	}
	if _, err := a.TrainingTemplates(ctx, ts.packer, bid); err == nil {
		t.Fatal("a packer sees the templates")
	}

	// in Thailand, in Thai: the platform's translation
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='TH', menu_lang='th' WHERE id=$1`, bid)
	noErr(t, err)
	noErr(t, a.TranslatePlatform(ctx, false))
	list, err = a.TrainingTemplates(ctx, ts.owner, bid)
	noErr(t, err)
	b, ok := ids(list)[th.ID]
	if !ok || b.Title != "th:"+th.Title || len(b.Steps) != 1 || b.Steps[0] != "th:看温度" || b.Icon != "🔑" {
		t.Fatalf("in Thailand: %+v", b)
	}
	cats, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	cat := cats.Categories[0].ID
	m, err := a.UseTrainingTemplate(ctx, ts.owner, bid, th.ID, app.UseTrainingTemplateIn{CategoryID: &cat})
	noErr(t, err)
	if m.Status != "draft" || m.Title != "th:"+th.Title || m.Start != "steps" || *m.CategoryID != cat || len(m.Steps) != 1 {
		t.Fatalf("the copy: %+v", m)
	}
	st := m.Steps[0]
	if st.ID == 0 || st.Title != "th:看温度" || st.Body != "th:冷藏 5°C 以下" || st.Points[0] != "th:记下来" || st.Timer != 30 {
		t.Fatalf("the copy's step: %+v", st)
	}
	_, err = a.UseTrainingTemplate(ctx, ts.owner, bid, draft.ID, app.UseTrainingTemplateIn{})
	wantCode(t, err, "NOT_FOUND")

	// the copy is the merchant's: the template changing leaves it as it is
	_, err = a.AdminSaveTrainingTemplate(ctx, actor, th.ID, app.TrainingTemplateIn{Title: th.Title, Status: "published", Countries: th.Countries,
		Steps: []app.TrainingStep{{Title: "看温度和日期"}}})
	noErr(t, err)
	m, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if m.Steps[0].Title != "th:看温度" {
		t.Fatalf("the copy changed: %+v", m.Steps[0])
	}
	th, err = a.AdminTrainingTemplate(ctx, th.ID)
	noErr(t, err)
	if th.Copies != 1 {
		t.Fatalf("copies: %d", th.Copies)
	}
	// taken away, the copy stays
	noErr(t, a.AdminDeleteTrainingTemplate(ctx, actor, th.ID))
	noErr(t, a.AdminDeleteTrainingTemplate(ctx, actor, draft.ID))
	_, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	wantCode(t, a.AdminDeleteTrainingTemplate(ctx, actor, th.ID), "NOT_FOUND")
}

// The platform's space page and a merchant's line: what each takes, more
// space given (a number, not a sale), the musts learned.
func TestTrainingSpace(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	actor := app.AdminActor{ID: 1}
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, bid).Scan(&merchant))

	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "洗手", Start: "steps"})
	noErr(t, err)
	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "image", "手.jpg", 0,
		app.Upload{Data: jpegBytes(t, 400, 300), By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	steps := []app.TrainingStep{{ID: m.Steps[0].ID, Title: "洗手", Media: &app.TrainingMedia{File: up.File.ID, Kind: "image"}}}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: "洗手", AllBranches: true, SeeAll: false, Rev: m.Rev, Steps: steps,
		Rules: []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10), Must: true}, {Target: "user", Ref: strconv.FormatInt(ts.packer.ID, 10), Must: true}}})
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	_, err = a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "草稿", Start: "steps"})
	noErr(t, err)
	learnAll(t, ts.cook, m.ID)

	line, err := a.AdminMerchantTraining(ctx, merchant)
	noErr(t, err)
	if line.Manuals != 2 || line.Published != 1 || line.Must != 2 || line.MustDone != 1 || line.Usage.Used == 0 || line.Custom {
		t.Fatalf("the merchant's line: %+v", line)
	}
	_, err = a.AdminMerchantTraining(ctx, 1<<40)
	wantCode(t, err, "NOT_FOUND")

	gb := 25.0
	noErr(t, a.AdminSetTrainingQuota(ctx, actor, merchant, app.TrainingQuotaIn{GB: &gb}))
	sp, err := a.AdminTrainingSpace(ctx)
	noErr(t, err)
	found := false
	for _, r := range sp.Rows {
		if r.MerchantID == merchant {
			found = r.Custom && r.Quota == 25<<30 && r.Used == line.Usage.Used
		}
	}
	if !found || sp.Used < line.Usage.Used || sp.Merchants == 0 {
		t.Fatalf("the space page: %+v", sp)
	}
	lib, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	if lib.Usage.Quota != 25<<30 {
		t.Fatalf("the merchant's space: %+v", lib.Usage)
	}
	bad := -1.0
	wantCode(t, a.AdminSetTrainingQuota(ctx, actor, merchant, app.TrainingQuotaIn{GB: &bad}), "VALIDATION")
	noErr(t, a.AdminSetTrainingQuota(ctx, actor, merchant, app.TrainingQuotaIn{}))
	line, err = a.AdminMerchantTraining(ctx, merchant)
	noErr(t, err)
	if line.Custom || line.Usage.Quota == 25<<30 {
		t.Fatalf("back to the default: %+v", line)
	}

	_, err = a.AdminSaveTrainingPlatform(ctx, actor, app.TrainingPlatform{AIOn: true, AIModel: "not a model!", AIDay: 5})
	wantCode(t, err, "VALIDATION")
}
