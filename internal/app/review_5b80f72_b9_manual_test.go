package app_test

import (
	"context"
	"os/exec"
	"slices"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, the ninth batch, training manuals (B17b): a PDF turned
// into pages keeps the rest of the draft and never cuts the steps written;
// a manual in the trash does not fill a good's three; a batch of recipe
// cards looks at every good first; a failed PDF is said; the reminder
// reaches whoever the table shows; the recipe's table has every size; a
// "new staff" rule is a must; the writing help's day is the store's; the
// library counts what it lists; deleted shelves stay deleted.

// B17b-1, B17b-2: the PDF's pages keep the quiz, the trainer's check and
// the table of the step; a draft at 300 steps keeps its last steps and
// takes only the pages that fit.
func TestReview5b80f72B9PDFKeepsTheRest(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("poppler is not installed")
	}
	ts := newTrainingStore(t)
	bid := ts.branchID
	by := app.UploadActor{Type: "staff", ID: ts.owner.ID}
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "员工守则", Start: "steps"})
	noErr(t, err)
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: "员工守则", AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: []app.TrainingStep{{ID: m.Steps[0].ID, Title: "第1步"}}})
	noErr(t, err)
	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "pdf", "守则.pdf", m.Steps[0].ID, app.Upload{Data: samplePDF(3), By: by})
	noErr(t, err)
	m, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(m.Steps) != 2 || m.Steps[1].Media == nil || m.Steps[1].Media.Kind != "pdf" {
		t.Fatalf("the PDF's step after the first: %+v", m.Steps)
	}
	// written while the PDF is being turned: a table on its step, 298 more
	// steps (300 in all), a quiz, the trainer's check
	steps := slices.Clone(m.Steps)
	steps[1].Title = "守则"
	steps[1].Table = &app.TrainingTable{Cols: []string{"份量"}, Rows: []app.TrainingRow{{Name: "洗手液", Qty: []string{"2 ml"}}}}
	for i := 3; i <= 300; i++ {
		steps = append(steps, app.TrainingStep{Title: "第" + strconv.Itoa(i) + "步"})
	}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: "员工守则", AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: steps, Signoff: true,
		Quiz: &app.TrainingQuiz{Questions: []app.TrainingQuestion{{Kind: "yesno", Text: "上班前要洗手", Answer: []int{0}}}}})
	noErr(t, err)
	if len(m.Steps) != 300 {
		t.Fatalf("saved %d steps", len(m.Steps))
	}
	noErr(t, a.RunJobs(ctx))

	got, err := a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	var state string
	noErr(t, a.DB.QueryRow(ctx, `SELECT state FROM training_files WHERE id=$1`, up.File.ID).Scan(&state))
	if state != "ready" {
		t.Fatalf("the PDF: %s", state)
	}
	if len(got.Steps) != 300 || got.Steps[299].Title != "第300步" || got.Steps[298].Title != "第299步" {
		t.Fatalf("the steps written were cut: %d, last %q", len(got.Steps), got.Steps[len(got.Steps)-1].Title)
	}
	first := got.Steps[1]
	if first.Media == nil || first.Media.Kind != "page" || first.ID != steps[1].ID || first.Title != "守则" ||
		first.Table == nil || len(first.Table.Rows) != 1 || first.Table.Rows[0].Name != "洗手液" {
		t.Fatalf("the first page keeps the step: %+v %+v", first, first.Table)
	}
	if got.Steps[2].Title != "第3步" {
		t.Fatalf("only the pages that fit (one): %+v", got.Steps[2])
	}
	if got.Quiz == nil || len(got.Quiz.Questions) != 1 || !got.Signoff {
		t.Fatalf("the quiz and the trainer's check: %+v %v", got.Quiz, got.Signoff)
	}
}

// B17b-4, B17b-8, B17b-15: a manual put in the trash is off its goods; a
// batch with a good gone makes no card; the same manual twice in a list is
// one.
func TestReview5b80f72B9ItemLinks(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	sizedTea(t, ts)
	mk := func(title string) *app.TrainingManual {
		m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: title, Start: "steps"})
		noErr(t, err)
		return m
	}
	n1, n2, n3, n4 := mk("一"), mk("二"), mk("三"), mk("四")
	_, err := a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.tea, []int64{n1.ID, n2.ID, n3.ID})
	noErr(t, err)
	_, err = a.SetTrainingManualState(ctx, ts.owner, bid, n3.ID, "delete")
	noErr(t, err)
	it, err := a.ItemTrainingManuals(ctx, ts.owner, bid, ts.tea, false)
	noErr(t, err)
	if len(it.Manuals) != 2 {
		t.Fatalf("the good shows %d manuals", len(it.Manuals))
	}
	card, err := a.CreateItemTrainingManual(ctx, ts.owner, bid, ts.tea, "")
	noErr(t, err) // 2 of 3: a third may be made
	if len(card.Goods) != 1 || card.Goods[0].ItemID != ts.tea {
		t.Fatalf("the card: %+v", card.Goods)
	}
	// [n1, n4, n1, card]: three manuals
	got, err := a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.tea, []int64{n1.ID, n4.ID, n1.ID, card.ID})
	noErr(t, err)
	if len(got.Manuals) != 3 || got.Manuals[0].ID != n1.ID || got.Manuals[1].ID != n4.ID || got.Manuals[2].ID != card.ID {
		t.Fatalf("each once, in order: %+v", got.Manuals)
	}

	// a batch with a good taken off meanwhile: no card made for any
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET archived = true WHERE id=$1`, ts.water)
	noErr(t, err)
	before, err := a.ItemTrainingManuals(ctx, ts.owner, bid, ts.chicken, false)
	noErr(t, err)
	if _, err := a.CreateItemTrainingManuals(ctx, ts.owner, bid, []int64{ts.chicken, ts.water}); err == nil {
		t.Fatal("a batch with a good gone was made")
	}
	after, err := a.ItemTrainingManuals(ctx, ts.owner, bid, ts.chicken, false)
	noErr(t, err)
	if len(after.Manuals) != len(before.Manuals) {
		t.Fatalf("a card was made before the good gone stopped the batch: %d → %d", len(before.Manuals), len(after.Manuals))
	}
}

// B17b-9: a PDF that could not be turned is said when publishing, not
// "still being turned" for ever.
func TestReview5b80f72B9PDFFailedSaid(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "坏文件", Start: "doc"})
	noErr(t, err)
	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "pdf", "坏.pdf", 0,
		app.Upload{Data: samplePDF(1), By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	// as the job leaves an encrypted PDF
	_, err = a.DB.Exec(ctx, `UPDATE training_files SET state='failed', error='encrypted' WHERE id=$1`, up.File.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM jobs WHERE kind = 'training_pdf' AND payload->>'file' = $1`, strconv.FormatInt(up.File.ID, 10))
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	wantCode(t, err, "TRAINING_FILE_FAILED")
}

// secondStore opens another store of the training store's merchant, with a
// manager of its own and the order taker working there too.
func secondStore(t *testing.T, ts *trainingStore) (int64, *app.User) {
	t.Helper()
	a, ctx := testApp, context.Background()
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, ts.branchID).Scan(&mid))
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "二店", Slug: uniq("b")})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', timezone='Asia/Manila' WHERE id=$1`, b2)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'cashier')`, ts.cashier.ID, b2)
	noErr(t, err)
	name := uniq("m2")
	_, err = a.CreateStaff(ctx, b2, app.NewUser{Username: name, Password: "password1", DisplayName: "二店经理", Phone: "+639170001234", Role: "manager"})
	noErr(t, err)
	// the owner, logged in again, has the new store too
	ts.owner = login(t, ts.ownerName)
	return b2, login(t, name)
}

// B17b-5: the order taker learns at both stores, given the manual at the
// first; the second store's table shows them and its reminder reaches them;
// once learned, the reminder says nobody is left.
func TestReview5b80f72B9NudgeAtTheOtherStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	b2, mgr2 := secondStore(t, ts)
	m := publishedManual(t, ts, "收银规范", app.TrainingInput{Steps: []app.TrainingStep{{Title: "点钱"}}})
	in := again(m)
	in.Rules = []app.TrainingRule{{Target: "role", Ref: "cashier", Must: true}}
	m, err := a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, in)
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, ts.branchID, m.ID)
	noErr(t, err)
	var at int64
	b, err := a.TrainingProgressTable(ctx, mgr2, b2)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT branch_id FROM training_assignments WHERE manual_id=$1 AND user_id=$2`, m.ID, ts.cashier.ID).Scan(&at))
	if at != ts.branchID {
		t.Fatalf("given at the first store, not %d", at)
	}
	if c, ok := cellOf(t, b, ts.cashier.ID, m.ID); !ok || c.State != "new" || !b.Manuals[0].Nudgable {
		t.Fatalf("the second store's table: %+v %+v", c, b.Manuals)
	}
	n, err := a.NudgeTraining(ctx, mgr2, b2, m.ID)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("reminded %d", n)
	}
	_, err = a.NudgeTraining(ctx, mgr2, b2, m.ID)
	wantCode(t, err, "TRAINING_NUDGED")
	learnAll(t, ts.cashier, m.ID)
	_, err = a.NudgeTraining(ctx, ts.owner, ts.branchID, m.ID)
	wantCode(t, err, "TRAINING_ALL_DONE")
}

// B17b-12: a "new staff" rule is one of who must learn it.
func TestReview5b80f72B9NewStaffIsAMust(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	m := publishedManual(t, ts, "入职须知", app.TrainingInput{Steps: []app.TrainingStep{{Title: "打卡"}}})
	in := again(m)
	in.SeeAll = false
	in.Rules = []app.TrainingRule{{Target: "new_hire"}}
	_, err := a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, in)
	wantCode(t, err, "VALIDATION")
	week := 7
	in.Rules = []app.TrainingRule{{Target: "new_hire", Must: true, Due: &week}}
	_, err = a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, in)
	noErr(t, err)
}

// B17b-13: the writing help's asks a day start again at the store's
// midnight: the database's day before or after the store's is not counted.
func TestReview5b80f72B9WritingHelpDay(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	trainingAI(t, true, 3)
	// a zone whose day is not the database's now (one of the two always is)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT z FROM unnest(ARRAY['Pacific/Kiritimati','Pacific/Pago_Pago']) z
		WHERE (now() AT TIME ZONE z)::date <> current_date LIMIT 1`).Scan(&tz))
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2 WHERE id=$1`, bid, tz)
	noErr(t, err)
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, bid).Scan(&mid))
	_, err = a.DB.Exec(ctx, `INSERT INTO training_ai_uses (merchant_id, day, n) VALUES ($1, current_date, 3)`, mid)
	noErr(t, err)
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "煎蛋", Start: "steps"})
	noErr(t, err)
	if m.AI == nil || m.AI.Left != 3 {
		t.Fatalf("the asks of another day counted: %+v", m.AI)
	}
	bank, err := a.TrainingBankOf(ctx, ts.owner, bid)
	noErr(t, err)
	if bank.AILeft != 3 {
		t.Fatalf("the bank's asks left: %d", bank.AILeft)
	}
}

// B17b-14, B17b-16: a manager of the second store counts only the manuals
// of their stores on the shelves and in the trash; the shelves deleted are
// not made again.
func TestReview5b80f72B9LibraryCounts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	b2, mgr2 := secondStore(t, ts)
	lib, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	if len(lib.Categories) != 7 {
		t.Fatalf("the default shelves: %+v", lib.Categories)
	}
	shelf := lib.Categories[2].ID
	// two manuals of the first store only: one on the shelf, one in the trash
	for i, title := range []string{"食品留样", "旧规定"} {
		m, err := a.CreateTrainingManual(ctx, ts.manager, bid, app.NewTrainingInput{Title: title, Start: "steps"})
		noErr(t, err)
		_, err = a.SaveTrainingManual(ctx, ts.manager, bid, m.ID, app.TrainingInput{Title: title, CategoryID: &shelf, Branches: []int64{bid},
			SeeAll: true, Rev: m.Rev, Steps: m.Steps})
		noErr(t, err)
		if i == 1 {
			_, err = a.SetTrainingManualState(ctx, ts.manager, bid, m.ID, "delete")
			noErr(t, err)
		}
	}
	mine, err := a.TrainingLibrary(ctx, ts.manager, bid, false)
	noErr(t, err)
	if mine.Categories[2].Count != 1 || mine.Trash != 1 {
		t.Fatalf("the first store's manager: %d on the shelf, %d in the trash", mine.Categories[2].Count, mine.Trash)
	}
	other, err := a.TrainingLibrary(ctx, mgr2, b2, false)
	noErr(t, err)
	if len(other.Manuals) != 0 || other.Categories[2].Count != 0 || other.Trash != 0 {
		t.Fatalf("the second store's manager counts what they cannot see: %d listed, %d on the shelf, %d in the trash",
			len(other.Manuals), other.Categories[2].Count, other.Trash)
	}

	for _, c := range lib.Categories {
		noErr(t, a.DeleteTrainingCategory(ctx, ts.owner, bid, c.ID))
	}
	lib, err = a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	if len(lib.Categories) != 0 {
		t.Fatalf("the shelves deleted came back: %+v", lib.Categories)
	}
}

// B17b-6: a recipe with a row for every size and one for the large: every
// size a column, the medium taking the row for every size; a takeout-only
// row of the large is takeout's, not always.
func TestReview5b80f72B9RecipeTableSizes(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	m := s.milkTea(t, false)
	noErr(t, a.SaveItemStock(ctx, s.branchID, m.id, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: s.ids["milk"], Qty: 200 * milli},
		{StockItemID: s.ids["milk"], SpecID: &m.specL, Qty: 300 * milli},
		{StockItemID: s.ids["tea"], Qty: 8 * milli},
		{StockItemID: s.ids["tea"], SpecID: &m.specL, Qty: 10 * milli, Only: "takeout"},
		{StockItemID: s.ids["bag"], SpecID: &m.specL, Qty: milli, Only: "takeout"}}}, app.Actor{Type: "system"}))
	tb, err := a.ItemRecipeTable(ctx, s.branchID, m.id)
	noErr(t, err)
	if len(tb.Cols) != 2 || tb.Cols[0] != "中杯" || tb.Cols[1] != "大杯" {
		t.Fatalf("every size a column: %v", tb.Cols)
	}
	q := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p / milli
	}
	want := []struct {
		name, only string
		m, l       any
	}{{"t-milk", "", int64(200), int64(300)}, {"t-tea", "dine_in", int64(8), int64(8)}, {"t-tea", "takeout", int64(8), int64(10)},
		{"t-bag", "takeout", nil, int64(1)}}
	if len(tb.Rows) < len(want) {
		t.Fatalf("the rows: %+v", tb.Rows)
	}
	for i, w := range want {
		r := tb.Rows[i]
		if r.Name != w.name || r.Only != w.only || q(r.Qty[0]) != w.m || q(r.Qty[1]) != w.l {
			t.Fatalf("row %d: %+v (%v %v), want %+v", i, r, q(r.Qty[0]), q(r.Qty[1]), w)
		}
	}
}
