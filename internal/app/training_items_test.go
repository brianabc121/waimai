package app_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Training manuals, the second batch (docs/TRAINING_DESIGN.md §7, §16.5):
// manuals on goods, the templates, the ingredient table, the right and wrong
// pictures, the recipe card staff open from a task.

// sizedTea puts a spec template (大杯 / 中杯) and a picture on the store's tea.
func sizedTea(t *testing.T, ts *trainingStore) {
	t.Helper()
	a, ctx := testApp, context.Background()
	cup, err := a.SaveOptionTemplate(ctx, ts.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "杯型", Title: "杯型",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "大杯", Price: 1000}, {Name: "中杯"}}})
	noErr(t, err)
	pic, err := a.AddImage(ctx, app.UploadActor{Type: "staff", ID: ts.owner.ID}, ts.branchID, jpegBytes(t, 80, 80))
	noErr(t, err)
	menu, err := a.AdminMenu(ctx, ts.branchID)
	noErr(t, err)
	for _, it := range menu.Categories[0].Items {
		if it.ID != ts.tea {
			continue
		}
		tpl := []int64{cup}
		_, err := a.SaveItem(ctx, ts.branchID, ts.tea, app.ItemInput{CategoryID: it.CategoryID, Name: it.Name, Price: it.Price, Published: true,
			DeliveryAvailable: true, PickupAvailable: true, NeedsPrep: true, ImageURL: pic, TemplateIDs: &tpl})
		noErr(t, err)
	}
}

func TestTrainingItems(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	sizedTea(t, ts)
	by := app.UploadActor{Type: "staff", ID: ts.owner.ID}

	// a recipe card begun from the good (§7.1): its name, its picture as the
	// finished product, its sizes as the ingredients' columns, on the shelf
	// of the goods' manuals
	it, err := a.ItemTrainingManuals(ctx, ts.owner, bid, ts.tea, false)
	noErr(t, err)
	if len(it.Manuals) != 0 || it.Template != "recipe" || strings.Join(it.Sizes, ",") != "大杯,中杯" || it.Max != 3 {
		t.Fatalf("a good without manuals: %+v", it)
	}
	m, err := a.CreateItemTrainingManual(ctx, ts.owner, bid, ts.tea, "")
	noErr(t, err)
	if m.Title != "tea" || m.Template != "recipe" || len(m.Steps) != 5 || m.Steps[0].Title != "成品" || m.Steps[0].Media == nil ||
		m.Steps[1].Table == nil || strings.Join(m.Steps[1].Table.Cols, ",") != "大杯,中杯" || len(m.Steps[1].Table.Rows) != 3 ||
		len(m.Goods) != 1 || m.Goods[0].ItemID != ts.tea {
		t.Fatalf("a recipe card: %+v", m)
	}
	if f := m.Files[m.Steps[0].Media.File]; f.Kind != "image" || f.State != "ready" || f.Size == 0 {
		t.Fatalf("the good's picture: %+v", f)
	}
	lib, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	shelf := slices.IndexFunc(lib.Categories, func(c app.TrainingCategory) bool { return c.Items })
	if shelf < 0 || lib.Categories[shelf].Name != "商品手册" || m.CategoryID == nil || *m.CategoryID != lib.Categories[shelf].ID {
		t.Fatalf("the shelf of the goods' manuals: %+v, the card's %v", lib.Categories, m.CategoryID)
	}
	if lib.Manuals[0].ID != m.ID || strings.Join(lib.Manuals[0].Goods, ",") != "tea" {
		t.Fatalf("in the library: %+v", lib.Manuals[0])
	}

	// at most three manuals on a good; only those who manage manuals link them
	n1, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "打包方式", Start: "steps"})
	noErr(t, err)
	n2, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "饮品知识", Start: "steps", Template: "goods"})
	noErr(t, err)
	if n2.Template != "goods" || len(n2.Steps) != 5 || n2.Steps[1].Title != "卖点" {
		t.Fatalf("a manual from a template: %+v", n2)
	}
	n3, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "第四份", Start: "steps"})
	noErr(t, err)
	with, err := a.ItemTrainingManuals(ctx, ts.owner, bid, ts.tea, true)
	noErr(t, err)
	if len(with.Choices) != 3 || slices.ContainsFunc(with.Choices, func(x app.TrainingListItem) bool { return x.ID == m.ID }) {
		t.Fatalf("what may be linked: %+v", with.Choices)
	}
	if _, err := a.SetItemTrainingManuals(ctx, ts.cashier, bid, ts.tea, []int64{m.ID, n1.ID}); err == nil {
		t.Fatal("an order taker linked a manual")
	}
	_, err = a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.tea, []int64{m.ID, n1.ID, n2.ID, n3.ID})
	wantCode(t, err, "TRAINING_ITEM_FULL")
	got, err := a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.tea, []int64{n1.ID, m.ID, n2.ID})
	noErr(t, err)
	if len(got.Manuals) != 3 || got.Manuals[0].ID != n1.ID || got.Manuals[1].ID != m.ID {
		t.Fatalf("linked in order: %+v", got.Manuals)
	}
	_, err = a.CreateItemTrainingManual(ctx, ts.owner, bid, ts.tea, "")
	wantCode(t, err, "TRAINING_ITEM_FULL")
	// another merchant's manual is not linked
	other := newTrainingStore(t)
	om, err := a.CreateTrainingManual(ctx, other.owner, other.branchID, app.NewTrainingInput{Title: "别家", Start: "steps"})
	noErr(t, err)
	if _, err := a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.chicken, []int64{om.ID}); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another merchant's manual was linked: %v", err)
	}

	// the ingredients, a right and a wrong picture, checked
	wrong, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "image", "错.jpg", 0, app.Upload{Data: jpegBytes(t, 40, 40), By: by})
	noErr(t, err)
	right := m.Steps[0].Media.File
	steps := m.Steps
	steps[1].Table.Rows = []app.TrainingRow{{Name: "红茶", Qty: []string{"300 ml", "200 ml"}}, {Name: " 冰块 ", Qty: []string{"1 勺"}}}
	steps[3].Media = &app.TrainingMedia{File: right, Wrong: wrong.File.ID, Kind: "pair"}
	in := app.TrainingInput{Title: m.Title, CategoryID: m.CategoryID, AllBranches: true, SeeAll: true, Rev: m.Rev, Steps: steps}
	for name, bad := range map[string]func(st []app.TrainingStep){
		"a pair of one picture": func(st []app.TrainingStep) { st[3].Media = &app.TrainingMedia{File: right, Kind: "pair"} },
		"a wrong of no file": func(st []app.TrainingStep) {
			st[3].Media = &app.TrainingMedia{File: right, Wrong: right + 99999, Kind: "pair"}
		},
		"seven columns": func(st []app.TrainingStep) {
			st[1].Table = &app.TrainingTable{Cols: []string{"1", "2", "3", "4", "5", "6", "7"}}
		},
		"no columns": func(st []app.TrainingStep) { st[1].Table = &app.TrainingTable{} },
		"a part ending too early": func(st []app.TrainingStep) {
			st[2].Media = &app.TrainingMedia{File: right, Kind: "video", From: 3000, To: 1000}
		},
	} {
		cp := slices.Clone(steps)
		for i := range cp {
			st := cp[i]
			if st.Media != nil {
				md := *st.Media
				st.Media = &md
			}
			cp[i] = st
		}
		bad(cp)
		x := in
		x.Steps = cp
		if _, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, x); err == nil {
			t.Fatalf("%s was saved", name)
		}
	}
	m, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if r := m.Steps[1].Table.Rows; len(r) != 2 || r[1].Name != "冰块" || len(r[1].Qty) != 2 || r[1].Qty[1] != "" {
		t.Fatalf("the ingredients: %+v", r)
	}
	if m.Files[wrong.File.ID].Kind != "image" {
		t.Fatalf("the wrong picture is not among the files: %+v", m.Files)
	}

	// staff: nothing on the task card until it is published
	items, err := a.TrainingItemsOf(ctx, ts.cook, bid)
	noErr(t, err)
	if len(items) != 0 {
		t.Fatalf("a draft on the task card: %+v", items)
	}
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	items, err = a.TrainingItemsOf(ctx, ts.cook, bid)
	noErr(t, err)
	if len(items[ts.tea]) != 1 || items[ts.tea][0].ID != m.ID || items[ts.tea][0].Template != "recipe" {
		t.Fatalf("the goods with manuals: %+v", items)
	}
	card, err := a.TrainingCardOf(ctx, ts.cook, ts.tea, "zh")
	noErr(t, err)
	if card.Name != "tea" || strings.Join(card.Sizes, ",") != "大杯,中杯" || len(card.Manuals) != 1 || card.Manuals[0].ID != m.ID ||
		card.Manuals[0].Steps[3].Media.Wrong != wrong.File.ID || card.Manuals[0].Files[wrong.File.ID].Kind != "image" {
		t.Fatalf("the recipe card: %+v", card)
	}
	// the wrong picture is read with the manual
	if _, err := a.TrainingFile(ctx, ts.cook, wrong.File.ID, false); err != nil {
		t.Fatalf("the cook reads the wrong picture: %v", err)
	}
	// someone of another merchant sees none of it
	if items, err := a.TrainingItemsOf(ctx, other.cook, bid); err != nil || len(items) != 0 {
		t.Fatalf("another merchant's staff: %v %+v", err, items)
	}
	if _, err := a.TrainingCardOf(ctx, other.cook, ts.tea, "zh"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another merchant's staff opened the card: %v", err)
	}
	if _, err := a.TrainingFile(ctx, other.cook, wrong.File.ID, false); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another merchant's staff read the picture: %v", err)
	}
	// on the shelf, found by the good
	sh, err := a.MyTraining(ctx, ts.cook, "zh")
	noErr(t, err)
	if i := slices.IndexFunc(sh.Manuals, func(x app.TrainingShelfItem) bool { return x.ID == m.ID }); i < 0 ||
		strings.Join(sh.Manuals[i].Goods, ",") != "tea" || sh.Manuals[i].Template != "recipe" {
		t.Fatalf("on the shelf: %+v", sh.Manuals)
	}

	// a recipe card for many goods at once: a good with three is passed over
	res, err := a.CreateItemTrainingManuals(ctx, ts.manager, bid, []int64{ts.tea, ts.chicken, ts.water})
	noErr(t, err)
	if res.Made != 2 || len(res.Full) != 1 || res.Full[0] != ts.tea {
		t.Fatalf("many at once: %+v", res)
	}
	counts, err := a.TrainingItemManuals(ctx, ts.owner, bid)
	noErr(t, err)
	if counts[ts.tea] != 3 || counts[ts.chicken] != 1 || counts[ts.water] != 1 || counts[ts.limited] != 0 {
		t.Fatalf("counts: %+v", counts)
	}
	// a manual in the trash is not counted, and comes back with its goods
	_, err = a.SetTrainingManualState(ctx, ts.owner, bid, n3.ID, "delete")
	noErr(t, err)
	if _, err := a.SetItemTrainingManuals(ctx, ts.owner, bid, ts.chicken, []int64{n3.ID}); err == nil {
		t.Fatal("a manual in the trash was linked")
	}
}

// A long video cut into steps (§5.3): each step asks for its own part.
func TestTrainingVideoParts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ts := newTrainingStore(t)
	bid := ts.branchID
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "拉花", Start: "video"})
	noErr(t, err)
	src := filepath.Join(t.TempDir(), "in.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=320x180:rate=15", "-t", "6",
		"-c:v", "libx264", "-preset", "ultrafast", src).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make the sample: %v %s", err, b)
	}
	video, err := os.ReadFile(src)
	noErr(t, err)
	vup, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "video", "拉花.mp4", 0,
		app.Upload{Data: video, By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	v := vup.File.ID
	// the first two seconds, then two to four; the end is left out
	_, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: "拉花", AllBranches: true, SeeAll: true, Steps: []app.TrainingStep{
		{Title: "打奶", Media: &app.TrainingMedia{File: v, Kind: "video", To: 2000}},
		{Title: "倒入", Media: &app.TrainingMedia{File: v, Kind: "video", From: 2000, To: 4000}},
	}})
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	r, err := a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if r.Steps[1].Media.From != 2000 || r.Steps[1].Media.To != 4000 {
		t.Fatalf("the part read: %+v", r.Steps[1].Media)
	}
	note := func(step int, from, to float64) {
		_, err := a.NoteTraining(ctx, ts.cook, m.ID, app.TrainingNote{Step: r.Steps[step].ID, Video: &app.TrainingWatched{File: v, From: from, To: to}})
		noErr(t, err)
	}
	note(0, 0, 2)
	note(1, 2, 2.5)
	_, err = a.TrainingDone(ctx, ts.cook, m.ID)
	if err == nil || !strings.Contains(err.Error(), "TRAINING_VIDEO") {
		t.Fatalf("learned with half the second part: %v", err)
	}
	note(1, 2.5, 4)
	// the end of the video, shown by no step, is not asked for
	p, err := a.TrainingDone(ctx, ts.cook, m.ID)
	noErr(t, err)
	if !p.Done {
		t.Fatalf("not learned: %+v", p)
	}
}
