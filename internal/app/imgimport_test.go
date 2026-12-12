package app_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// fakeReader stands in for the model: every file name has its own answer.
type fakeReader struct {
	pages map[string]*app.MenuReadResult
	fail  map[string]int // file name -> how many more reads fail
	reads int
}

func (f *fakeReader) Name() string { return "fake" }

func (f *fakeReader) Read(_ context.Context, in app.MenuReadInput) (*app.MenuReadResult, error) {
	f.reads++
	if f.fail[in.Filename] > 0 {
		f.fail[in.Filename]--
		return nil, errors.New("the service is busy")
	}
	p, ok := f.pages[in.Filename]
	if !ok {
		return &app.MenuReadResult{Kind: "not_price_list"}, nil
	}
	out := *p
	out.Kind, out.Model, out.InputTokens, out.OutputTokens = "price_list", "fake", 5000, 900
	return &out, nil
}

func useReader(t *testing.T, f *fakeReader) {
	t.Helper()
	a := need(t)
	old, oldBackoff := a.MenuReader, a.ReadBackoff
	a.MenuReader, a.ReadBackoff = f, time.Millisecond
	t.Cleanup(func() {
		a.MenuReader, a.ReadBackoff = old, oldBackoff
		// The tests read the pictures themselves; a queued job left behind
		// would make a later test's job run look for newly saved keys.
		if _, err := a.DB.Exec(context.Background(), `DELETE FROM jobs WHERE kind='menu_image_read'`); err != nil {
			t.Error(err)
		}
	})
}

// picture makes a small JPEG; n makes each one different, so that no two
// count as the same picture.
func picture(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 60+n, 80))
	for x := 0; x < 60+n; x++ {
		img.Set(x, n%80, color.RGBA{uint8(n), 90, 200, 255})
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, nil))
	return b.Bytes()
}

var picSeq = 0

// runReads reads the import's waiting pictures, as the worker's job does.
// The job itself first looks for newly saved keys, which would put the
// test's reader away; the queued jobs find nothing left to do later.
func runReads(t *testing.T, importID int64) {
	t.Helper()
	ctx := context.Background()
	rows, err := testApp.DB.Query(ctx, `SELECT id FROM menu_import_images WHERE import_id=$1 AND status='queued' ORDER BY seq`, importID)
	noErr(t, err)
	var ids []int64
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		noErr(t, testApp.ReadImportImage(ctx, id))
	}
}

// readPictures starts an import, uploads the named pictures and lets the
// reader go through them.
func readPictures(t *testing.T, branchID int64, names ...string) *app.ImageImport {
	t.Helper()
	ctx, a := context.Background(), testApp
	id, err := a.CreateImageImport(ctx, app.StoreImports(branchID), app.Actor{Type: "staff"})
	noErr(t, err)
	for _, n := range names {
		picSeq++
		_, err := a.AddImportImage(ctx, app.StoreImports(branchID), id, n, picture(t, picSeq))
		noErr(t, err)
	}
	runReads(t, id)
	m, err := a.GetImageImport(ctx, app.StoreImports(branchID), id)
	noErr(t, err)
	return m
}

func rowByName(t *testing.T, m *app.ImageImport, name string) app.ImageRow {
	t.Helper()
	for _, r := range m.Rows {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row %q in %+v", name, m.Rows)
	return app.ImageRow{}
}

func str(s string) *string { return &s }

// setPrice is the merchant changing an item's price on the goods page.
func setPrice(t *testing.T, itemID, price int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE menu_items SET price=$2, updated_at=now() WHERE id=$1`, itemID, price)
	noErr(t, err)
}

func ri(code, cat, name, price string) app.ReadItem {
	return app.ReadItem{Code: code, Category: cat, Name: name, PriceText: price}
}

var noodle = app.ReadItem{Code: "N1", Category: "面", Name: "牛肉面", VariantGroup: "份量",
	Variants: []app.ReadVariant{{Name: "小份", PriceText: "180"}, {Name: "大份", PriceText: "240P"}}}

// The whole way: read, compare, decide, write in one go, take back.
func TestImageImportFlow(t *testing.T) {
	s := newStore(t, false) // chicken 169.00, tea 69.00, water 30.00, all in category C
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{"p1.jpg": {
		Items: []app.ReadItem{
			ri("T1", "C", "tea", "₱74"),        // the store sells it at 69.00
			ri("", "C", "Water", "30"),         // same name, same price
			noodle,                             // new, two sizes
			ri("", "面", "chicken rice", "150"), // close to "chicken"
			ri("", "面", "时价鱼", "时价"),           // no price
		},
		Other:         []string{"起送 300"},
		CategoryNotes: []app.CategoryNote{{Category: "面", Text: "配例汤"}},
	}}})
	m := readPictures(t, s.branchID, "p1.jpg")
	if len(m.Images) != 1 || m.Images[0].Status != "done" || m.Images[0].ItemCount != 5 || m.Reading != 0 {
		t.Fatalf("picture: %+v", m.Images)
	}
	want := map[string][2]string{"tea": {"price", "skip"}, "Water": {"same", "skip"}, "牛肉面": {"new", "create"},
		"chicken rice": {"maybe", ""}, "时价鱼": {"fix", "skip"}}
	for name, w := range want {
		if r := rowByName(t, m, name); r.Status != w[0] || r.Decision != w[1] {
			t.Fatalf("%s: %s / %q, want %v (%+v)", name, r.Status, r.Decision, w, r)
		}
	}
	if len(m.Notes.Other) != 1 || m.Notes.Other[0].Text != "起送 300" || len(m.Notes.Category) != 1 {
		t.Fatalf("notes: %+v", m.Notes)
	}
	if r := rowByName(t, m, "牛肉面"); !r.NewCategory || len(r.Variants) != 2 || *r.Variants[1].Price != 24000 {
		t.Fatalf("sizes: %+v", r)
	}
	if m.Plan.Create != 1 || m.Plan.Blocked != 1 {
		t.Fatalf("plan: %+v", m.Plan)
	}
	// "chicken rice" has no decision yet: nothing is written.
	_, err := a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, false, s.staff)
	wantCode(t, err, "IMPORT_BLOCKED")
	if _, ok := itemsByName(t, s.branchID)["牛肉面"]; ok {
		t.Fatal("a blocked import wrote an item")
	}
	// The merchant: chicken rice is a new item, tea takes the printed price and code.
	yes := true
	m, err = a.SaveImportRows(ctx, app.StoreImports(s.branchID), m.ID, app.RowsPatch{Edit: []app.RowEdit{
		{ID: rowByName(t, m, "chicken rice").ID, Decision: str("create")},
		{ID: rowByName(t, m, "tea").ID, Decision: str("update"), SetCode: &yes},
	}})
	noErr(t, err)
	if m.Plan != (app.ImportPlan{Create: 2, UpdatePrice: 1, UpdateCode: 1, Skip: 2, NewCategories: 1}) {
		t.Fatalf("plan after the choices: %+v", m.Plan)
	}
	m, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, false, s.staff)
	noErr(t, err)
	if m.Status != "applied" || m.CreatedCount != 2 || !m.CanUndo {
		t.Fatalf("applied: %+v", m)
	}
	items := itemsByName(t, s.branchID)
	n := items["牛肉面"]
	if n.Price != 18000 || n.Published || n.Code != "N1" || len(n.Groups) != 1 || n.Groups[0].Name != "份量" ||
		n.Groups[0].MinSelect != 1 || n.Groups[0].MaxSelect != 1 || len(n.Groups[0].Options) != 2 ||
		n.Groups[0].Options[0].PriceDelta != 0 || n.Groups[0].Options[1].PriceDelta != 6000 {
		t.Fatalf("牛肉面: %+v", n)
	}
	if items["tea"].Price != 7400 || items["tea"].Code != "T1" || items["Water"].ID != 0 || items["water"].Price != 3000 ||
		items["chicken rice"].Price != 15000 || items["chicken"].Price != 16900 {
		t.Fatalf("after the import: tea %+v", items["tea"])
	}
	// A second click does not write twice.
	_, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, false, s.staff)
	wantCode(t, err, "INVALID_STATE")
	hist, err := a.ImportHistory(ctx, app.StoreImports(s.branchID))
	noErr(t, err)
	if len(hist) != 1 || hist[0].Kind != "image" || hist[0].CreatedCount != 2 || hist[0].PriceCount != 1 || !hist[0].CanUndo || hist[0].Images != 1 {
		t.Fatalf("history: %+v", hist)
	}

	// Taking it back: the two new items and the new category go, tea is 69.00 without a code again.
	pre, err := a.UndoImagePreview(ctx, app.StoreImports(s.branchID), m.ID)
	noErr(t, err)
	if pre.Removed != 2 || pre.PricesRestored != 1 || pre.CategoriesRemove != 1 || pre.KeptItems != 0 {
		t.Fatalf("undo preview: %+v", pre)
	}
	if itemsByName(t, s.branchID)["tea"].Price != 7400 {
		t.Fatal("the preview changed a price")
	}
	m, err = a.UndoImageImport(ctx, app.StoreImports(s.branchID), m.ID, s.staff)
	noErr(t, err)
	items = itemsByName(t, s.branchID)
	if _, ok := items["牛肉面"]; ok || items["tea"].Price != 6900 || items["tea"].Code != "" || m.Status != "undone" ||
		m.UndoResult == nil || m.UndoResult.Removed != 2 {
		t.Fatalf("after undo: %+v / %+v", items["tea"], m.UndoResult)
	}
	menu, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	if len(menu.Categories) != 1 {
		t.Fatalf("the new category should be gone: %d categories", len(menu.Categories))
	}
	_, err = a.UndoImageImport(ctx, app.StoreImports(s.branchID), m.ID, s.staff)
	wantCode(t, err, "INVALID_STATE")
}

// The store's goods change between the review and the confirmation: nothing
// is written and the merchant is shown the rows that moved.
func TestImageImportCatalogueChanged(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{"p.jpg": {
		Items: []app.ReadItem{ri("", "C", "water", "30"), ri("", "C", "juice", "55")}}}})
	m := readPictures(t, s.branchID, "p.jpg")
	if rowByName(t, m, "water").Status != "same" {
		t.Fatalf("rows: %+v", m.Rows)
	}
	setPrice(t, s.water, 3500)
	got, err := a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, false, s.staff)
	wantCode(t, err, "CATALOG_CHANGED")
	if _, ok := itemsByName(t, s.branchID)["juice"]; ok {
		t.Fatal("written although the goods changed")
	}
	var ae *app.Error
	if errors.As(err, &ae) {
		got, _ = ae.Details.(*app.ImageImport)
	}
	if got == nil {
		t.Fatal("the error should carry the import as it is now")
	}
	if r := rowByName(t, got, "water"); r.Status != "price" || !r.Changed {
		t.Fatalf("water should be marked: %+v", r)
	}
	// Seen now: the second confirmation goes through, water keeps the store's price.
	m, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, true, s.staff)
	noErr(t, err)
	items := itemsByName(t, s.branchID)
	if items["juice"].Price != 5500 || !items["juice"].Published || items["water"].Price != 3500 {
		t.Fatalf("after the import: %+v", items["juice"])
	}
	// Published by the import and untouched: taking it back removes it.
	res, err := a.UndoImagePreview(ctx, app.StoreImports(s.branchID), m.ID)
	noErr(t, err)
	if res.Removed != 1 {
		t.Fatalf("undo preview: %+v", res)
	}
}

// What was touched after the import stays when it is taken back.
func TestImageImportUndoKeepsTouched(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{"p.jpg": {
		Items: []app.ReadItem{ri("", "C", "tea", "74"), ri("", "C", "water", "32"), ri("", "新", "juice", "55"), ri("", "新", "soda", "40")}}}})
	m := readPictures(t, s.branchID, "p.jpg")
	m, err := a.SaveImportRows(ctx, app.StoreImports(s.branchID), m.ID, app.RowsPatch{Edit: []app.RowEdit{
		{ID: rowByName(t, m, "tea").ID, Decision: str("update")}, {ID: rowByName(t, m, "water").ID, Decision: str("update")}}})
	noErr(t, err)
	m, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, false, s.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_imports SET applied_at = applied_at - interval '1 hour' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET updated_at = updated_at - interval '1 hour' WHERE import_id=$1`, m.ID)
	noErr(t, err)
	// The merchant puts juice on sale and changes tea again.
	yes := true
	noErr(t, a.PatchItem(ctx, s.branchID, itemsByName(t, s.branchID)["juice"].ID, app.ItemPatch{Published: &yes}, app.Actor{Type: "system"}))
	setPrice(t, s.tea, 8000)
	m, err = a.UndoImageImport(ctx, app.StoreImports(s.branchID), m.ID, s.staff)
	noErr(t, err)
	r := m.UndoResult
	if r.Removed != 1 || r.KeptItems != 1 || r.PricesRestored != 1 || r.PricesKept != 1 || r.CategoriesRemove != 0 || len(r.Kept) != 2 {
		t.Fatalf("undo: %+v", r)
	}
	items := itemsByName(t, s.branchID)
	if _, ok := items["soda"]; ok || items["juice"].ID == 0 || items["tea"].Price != 8000 || items["water"].Price != 3000 {
		t.Fatalf("after undo: %+v", items)
	}
	// Past a week it cannot be taken back.
	m2 := readPictures(t, s.branchID, "p.jpg")
	m2, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m2.ID, false, s.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_imports SET applied_at = now() - interval '8 days' WHERE id=$1`, m2.ID)
	noErr(t, err)
	_, err = a.UndoImageImport(ctx, app.StoreImports(s.branchID), m2.ID, s.staff)
	wantCode(t, err, "UNDO_EXPIRED")
}

// Reading fails, is tried again, and the limits hold.
func TestImageImportFailuresAndLimits(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	f := &fakeReader{fail: map[string]int{"busy.jpg": 2, "down.jpg": 3}, pages: map[string]*app.MenuReadResult{
		"busy.jpg": {Items: []app.ReadItem{ri("", "C", "juice", "55")}},
		"down.jpg": {Items: []app.ReadItem{ri("", "C", "soda", "40")}},
		"two.jpg":  {Items: []app.ReadItem{ri("", "C", "juice", "55"), ri("", "C", "cola", "45")}},
		"none.jpg": {Items: []app.ReadItem{}},
	}}
	useReader(t, f)
	m := readPictures(t, s.branchID, "busy.jpg", "down.jpg", "cat.jpg", "none.jpg", "two.jpg")
	got := map[string]string{}
	for _, g := range m.Images {
		got[g.Filename] = g.Status + ":" + g.Error
	}
	wantImgs := map[string]string{"busy.jpg": "done:", "down.jpg": "failed:service", "cat.jpg": "failed:not_price_list",
		"none.jpg": "failed:no_items", "two.jpg": "done:"}
	for k, w := range wantImgs {
		if got[k] != w {
			t.Fatalf("%s: %s, want %s (%v)", k, got[k], w, got)
		}
	}
	// juice is on two pictures: one row, found on both.
	if len(m.Rows) != 2 || len(rowByName(t, m, "juice").Images) != 2 {
		t.Fatalf("rows: %+v", m.Rows)
	}
	// Trying the failed picture again works now.
	var down int64
	for _, g := range m.Images {
		if g.Filename == "down.jpg" {
			down = g.ID
		}
	}
	noErr(t, a.RetryImportImage(ctx, app.StoreImports(s.branchID), m.ID, down))
	runReads(t, m.ID)
	m, err := a.GetImageImport(ctx, app.StoreImports(s.branchID), m.ID)
	noErr(t, err)
	if len(m.Rows) != 3 {
		t.Fatalf("after the retry: %+v", m.Rows)
	}
	// Taking a picture out takes its rows out; juice stays, it is on another picture too.
	var two int64
	for _, g := range m.Images {
		if g.Filename == "two.jpg" {
			two = g.ID
		}
	}
	noErr(t, a.RemoveImportImage(ctx, app.StoreImports(s.branchID), m.ID, two))
	m, err = a.GetImageImport(ctx, app.StoreImports(s.branchID), m.ID)
	noErr(t, err)
	if len(m.Rows) != 2 || len(rowByName(t, m, "juice").Images) != 1 {
		t.Fatalf("after removing a picture: %+v", m.Rows)
	}
	// The same picture again within a day is not read again and does not count.
	before := f.reads
	id2, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), s.staff)
	noErr(t, err)
	var content []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT content FROM menu_import_images WHERE import_id=$1 AND filename='busy.jpg'`, m.ID).Scan(&content))
	img, err := a.AddImportImage(ctx, app.StoreImports(s.branchID), id2, "again.jpg", content)
	noErr(t, err)
	runReads(t, id2)
	if !img.Cached || f.reads != before {
		t.Fatalf("the same picture was read again: cached=%v reads %d -> %d", img.Cached, before, f.reads)
	}
	m2, err := a.GetImageImport(ctx, app.StoreImports(s.branchID), id2)
	noErr(t, err)
	if len(m2.Rows) != 1 || m2.Rows[0].Name != "juice" {
		t.Fatalf("rows of the cached picture: %+v", m2.Rows)
	}
	// Not a picture, too large, and a picture of another store's import.
	_, err = a.AddImportImage(ctx, app.StoreImports(s.branchID), id2, "x.jpg", []byte("hello"))
	wantCode(t, err, "VALIDATION")
	other := newStore(t, false)
	_, err = a.AddImportImage(ctx, app.StoreImports(other.branchID), id2, "x.jpg", picture(t, 77))
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GetImageImport(ctx, app.StoreImports(other.branchID), id2)
	wantCode(t, err, "NOT_FOUND")
	// 20 pictures an import.
	id3, err := a.CreateImageImport(ctx, app.StoreImports(other.branchID), other.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO menu_import_images (import_id, branch_id, seq, filename, media_type, sha256, cached)
		SELECT $1, $2, n, 'f', 'image/jpeg', 'x' || n, true FROM generate_series(1, 20) n`, id3, other.branchID)
	noErr(t, err)
	_, err = a.AddImportImage(ctx, app.StoreImports(other.branchID), id3, "x.jpg", picture(t, 78))
	wantCode(t, err, "TOO_MANY_IMAGES")
	// 60 pictures a store a day.
	id4, err := a.CreateImageImport(ctx, app.StoreImports(other.branchID), other.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO menu_import_images (import_id, branch_id, seq, filename, media_type, sha256)
		SELECT $1, $2, 100 + n, 'f', 'image/jpeg', 'y' || n FROM generate_series(1, 60) n`, id3, other.branchID)
	noErr(t, err)
	_, err = a.AddImportImage(ctx, app.StoreImports(other.branchID), id4, "x.jpg", picture(t, 79))
	wantCode(t, err, "VISION_LIMIT")
	st, err := a.ImageImportStatus(ctx, app.StoreImports(other.branchID))
	noErr(t, err)
	if !st.Enabled || st.Used != 60 || st.Limit != 60 {
		t.Fatalf("status: %+v", st)
	}
	// Given up: nothing more can be added and the pictures are gone.
	noErr(t, a.CancelImageImport(ctx, app.StoreImports(s.branchID), m.ID))
	_, err = a.AddImportImage(ctx, app.StoreImports(s.branchID), m.ID, "x.jpg", picture(t, 80))
	wantCode(t, err, "INVALID_STATE")
	_, _, err = a.ImportImageContent(ctx, app.StoreImports(s.branchID), m.ID, down)
	wantCode(t, err, "NOT_FOUND")
	// The spreadsheet import does not see picture imports.
	_, err = a.GetMenuImport(ctx, s.branchID, m.ID)
	wantCode(t, err, "NOT_FOUND")
}

// Editing rows by hand: a price typed in, a row added, sizes split, a row removed.
func TestImageImportEditRows(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{"p.jpg": {
		Items: []app.ReadItem{noodle, ri("", "面", "时价鱼", "时价"), ri("", "面", "汤", "20")}}}})
	m := readPictures(t, s.branchID, "p.jpg")
	m, err := a.SaveImportRows(ctx, app.StoreImports(s.branchID), m.ID, app.RowsPatch{
		Edit:   []app.RowEdit{{ID: rowByName(t, m, "时价鱼").ID, PriceText: str("1,280"), Name: str("清蒸鱼")}},
		Add:    []app.RowEdit{{Name: str("白饭"), Category: str("面"), PriceText: str("15"), Code: str("r1")}},
		Split:  []int{rowByName(t, m, "牛肉面").ID},
		Remove: []int{rowByName(t, m, "汤").ID},
	})
	noErr(t, err)
	if len(m.Rows) != 4 {
		t.Fatalf("rows: %+v", m.Rows)
	}
	if r := rowByName(t, m, "清蒸鱼"); r.Status != "new" || *r.Price != 128000 {
		t.Fatalf("typed price: %+v", r)
	}
	if r := rowByName(t, m, "白饭"); !r.Manual || r.Code != "R1" || *r.Price != 1500 || r.Decision != "create" {
		t.Fatalf("added row: %+v", r)
	}
	small, big := rowByName(t, m, "牛肉面（小份）"), rowByName(t, m, "牛肉面（大份）")
	if *small.Price != 18000 || *big.Price != 24000 || small.Code != "N1" || big.Code != "" || len(big.Variants) != 0 {
		t.Fatalf("split: %+v / %+v", small, big)
	}
	m, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, false, s.staff)
	noErr(t, err)
	items := itemsByName(t, s.branchID)
	if m.CreatedCount != 4 || items["牛肉面（大份）"].Price != 24000 || len(items["牛肉面（大份）"].Groups) != 0 || items["白饭"].Code != "R1" {
		t.Fatalf("applied: %+v", m)
	}
}

// An administrator imports for a store; the usage page counts the pictures.
func TestAdminImageImport(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{"p.jpg": {Items: []app.ReadItem{ri("", "C", "juice", "55")}}}})
	admin := app.AdminActor{ID: 1}
	act, err := a.AdminImportActor(ctx, admin, s.branchID)
	noErr(t, err)
	_, err = a.AdminImportActor(ctx, admin, 1<<40)
	wantCode(t, err, "NOT_FOUND")
	id, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), act)
	noErr(t, err)
	_, err = a.AddImportImage(ctx, app.StoreImports(s.branchID), id, "p.jpg", picture(t, 90))
	noErr(t, err)
	runReads(t, id)
	before := auditCount(t, "menu.image_import")
	m, err := a.AdminApplyImageImport(ctx, admin, s.branchID, id, false)
	noErr(t, err)
	if m.CreatedCount != 1 || m.Uploader != "platform" || auditCount(t, "menu.image_import") != before+1 {
		t.Fatalf("applied by the platform: %+v", m)
	}
	u, err := a.GetVisionUsage(ctx)
	noErr(t, err)
	if !u.Enabled || u.Model != "fake" || u.Images == 0 || len(u.Days) == 0 || len(u.Stores) == 0 {
		t.Fatalf("usage: %+v", u)
	}
	res, err := a.TryVision(ctx, admin)
	noErr(t, err)
	if res.OK || res.Error != "not_price_list" && res.Error != "nothing" {
		t.Fatalf("the fake reader knows no sample: %+v", res)
	}
	_, err = a.AdminUndoImageImport(ctx, admin, s.branchID, id)
	noErr(t, err)
	if _, ok := itemsByName(t, s.branchID)["juice"]; ok {
		t.Fatal("juice should be gone")
	}
}

// docs/PRICING_CHECK.md sample S21: an item with sizes written by a picture
// import is ordered; a later import changes its price; that import is taken
// back. Orders keep the price they were placed at. Every number is worked out
// by hand in the document.
func TestPricingSampleS21_ImageImport(t *testing.T) {
	s := newStore(t, false) // tax 12% on top, service 5%, packaging 10.00
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{
		"first.jpg":  {Items: []app.ReadItem{noodle}},                      // 小份 180 / 大份 240
		"second.jpg": {Items: []app.ReadItem{ri("N1", "面", "牛肉面", "190")}}, // the price went up
	}})
	m := readPictures(t, s.branchID, "first.jpg")
	m, err := a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m.ID, true, s.staff)
	noErr(t, err)
	it := itemsByName(t, s.branchID)["牛肉面"]
	if it.Price != 18000 || !it.Published || it.Groups[0].Options[1].Name != "大份" || it.Groups[0].Options[1].PriceDelta != 6000 {
		t.Fatalf("imported: %+v", it)
	}
	big := it.Groups[0].Options[1].ID
	order := func(qty int) *app.Order {
		t.Helper()
		_, phone := customer(t)
		q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup",
			Items: []app.QuoteLineInput{{ItemID: it.ID, Qty: qty, OptionIDs: []int64{big}}}}, phone)
		noErr(t, err)
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		return o
	}
	total := func(o *app.Order) [4]int64 {
		return [4]int64{o.Totals.Subtotal, o.Totals.ServiceCharge, o.Totals.TaxAmount, o.Totals.Total}
	}
	o1 := order(2)
	checked(t, "two 大份 at the imported price", o1.ID)
	if total(o1) != [4]int64{48000, 2400, 6168, 57568} {
		t.Fatalf("first order: %+v", o1.Totals)
	}

	// The second picture prints 190: the merchant takes the new price.
	m2 := readPictures(t, s.branchID, "second.jpg")
	r := rowByName(t, m2, "牛肉面")
	if r.Status != "price" || r.Match.Price != 18000 || *r.Price != 19000 || r.Decision != "skip" {
		t.Fatalf("second import: %+v", r)
	}
	m2, err = a.SaveImportRows(ctx, app.StoreImports(s.branchID), m2.ID, app.RowsPatch{Edit: []app.RowEdit{{ID: r.ID, Decision: str("update")}}})
	noErr(t, err)
	m2, err = a.ApplyImageImport(ctx, app.StoreImports(s.branchID), m2.ID, false, s.staff)
	noErr(t, err)
	o2 := order(1)
	checked(t, "one 大份 after the price change", o2.ID)
	if total(o2) != [4]int64{25000, 1250, 3270, 30520} {
		t.Fatalf("second order: %+v", o2.Totals)
	}
	again, err := a.GetOrder(ctx, o1.ID)
	noErr(t, err)
	checked(t, "the first order after the price change", o1.ID)
	if total(again) != total(o1) {
		t.Fatalf("the first order moved: %+v", again.Totals)
	}

	// The price change is taken back: 180.00 again; both orders stay as placed.
	_, err = a.UndoImageImport(ctx, app.StoreImports(s.branchID), m2.ID, s.staff)
	noErr(t, err)
	o3 := order(1)
	checked(t, "one 大份 after the undo", o3.ID)
	if total(o3) != [4]int64{24000, 1200, 3144, 29344} {
		t.Fatalf("third order: %+v", o3.Totals)
	}
	checked(t, "the first order after the undo", o1.ID)
	checked(t, "the second order after the undo", o2.ID)
	again, err = a.GetOrder(ctx, o2.ID)
	noErr(t, err)
	if total(again) != total(o2) {
		t.Fatalf("the second order moved: %+v", again.Totals)
	}
	// The first import cannot take the item away any more: it was sold.
	res, err := a.UndoImagePreview(ctx, app.StoreImports(s.branchID), m.ID)
	noErr(t, err)
	if res.Removed != 0 || res.KeptItems != 1 {
		t.Fatalf("a sold item must stay: %+v", res)
	}
}
