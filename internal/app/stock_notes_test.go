package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Supplier notes read off their photos (docs/INVOICE_SCAN_DESIGN.md v0.2,
// the first batch): taken on a phone, read on the server, put to the
// store's stock items and units, what is to be looked at marked; taken in
// once (W54), a whole-note discount or tax shared into the lines (KC17).
// The numbers below were worked by hand.

// noteReader is the store's stand-in reader of notes, turned on.
func noteReader(t *testing.T) *app.App {
	t.Helper()
	stub := settingsApp(t, config.Config{MenuVisionModel: "stub"})
	setInvoiceReading(t, true, 30)
	t.Cleanup(func() { setInvoiceReading(t, true, 30) })
	return stub
}

// readNote takes the photos as a note and reads it there and then.
func readNote(t *testing.T, a *app.App, u *app.User, branchID int64, photos ...int64) *app.StockNote {
	t.Helper()
	ctx := context.Background()
	n, err := a.TakeStockNote(ctx, u, branchID, app.NoteInput{PhotoIDs: photos})
	noErr(t, err)
	noErr(t, a.ReadStockNote(ctx, n.ID))
	n, err = a.StockNoteOne(ctx, u, branchID, n.ID)
	noErr(t, err)
	return n
}

func looks(l app.NoteLine) string { return strings.Join(l.Look, ",") }

// TestStockNoteRead (§5, §6): a note's lines put to the stock items as the
// four steps say, the units as §6.4 says, what is to be looked at; the
// supplier of the name or phone printed; the same pages are the same note;
// so many a store a day; off without the platform's switch or a picture
// model; a note it cannot read; one not taken in put away.
func TestStockNoteRead(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	stub := noteReader(t)
	hf := b.supplier(t, app.SupplierInput{Name: "t-Hongfa", Terms: "month", TermsDays: 30, Phone: "0917 123 4567"})
	words := "SUP=t-Hongfa Trading;NO=DR-0088;DATE=2026-12-14;" +
		"LINE=t-milk|12|box|95|1140;" + // the same name, its 盒
		"LINE=Fresh Milk 1L|6|pc|95|570|t-milk;" + // the model's pick, a unit not its own
		"LINE=t-tea 1kg|2|kg|800|1600;" + // the same name without its size, kg into g
		"LINE=Mystery Powder|3||50;" + // nothing fits
		"LINE=t-straw|1|pack||;" + // a unit not its own, no price
		"LINE=t-sugar|1|kg|115|115.40;" + // 1 × 115.00 is not 115.40
		"LINE=t-rice|5|kg|60|300||x;" + // crossed out
		"LINE=t-lid|50|pc||||g;" + // given
		"FEE=50;DISC=20;TOTAL=200"
	photo := b.photo(t, b.owner, words)

	// off: no picture model, or the platform turned it off
	_, err := a.TakeStockNote(ctx, b.owner, b.branchID, app.NoteInput{PhotoIDs: []int64{photo}})
	wantCode(t, err, "NOTE_OFF")
	setInvoiceReading(t, false, 30)
	_, err = stub.TakeStockNote(ctx, b.owner, b.branchID, app.NoteInput{PhotoIDs: []int64{photo}})
	wantCode(t, err, "NOTE_OFF")
	setInvoiceReading(t, true, 30)
	_, err = stub.TakeStockNote(ctx, b.owner, b.branchID, app.NoteInput{PhotoIDs: []int64{photo, photo, photo, photo}})
	wantCode(t, err, "VALIDATION")

	n := readNote(t, stub, b.owner, b.branchID, photo)
	if n.Status != "ready" || n.SupplierID == nil || *n.SupplierID != hf || n.No != "DR-0088" || n.Fee != 5000 || n.Discount != 2000 ||
		n.Total == nil || *n.Total != 20000 || len(n.Lines) != 7 || n.Look != 4 || len(n.Pages) != 1 || n.Left != 29 {
		t.Fatalf("the note %+v", n)
	}
	milk, fresh, tea, powder, straw, sugar, lid := n.Lines[0], n.Lines[1], n.Lines[2], n.Lines[3], n.Lines[4], n.Lines[5], n.Lines[6]
	if milk.StockItemID != b.ids["milk"] || milk.Match != "name" || milk.UnitID == nil || *milk.UnitID != b.box || milk.UnitHow != "same" ||
		milk.UnitQty != 12*milli || *milk.Amount != 114000 || looks(milk) != "" {
		t.Fatalf("t-milk %+v", milk)
	}
	if fresh.StockItemID != b.ids["milk"] || fresh.Match != "model" || fresh.UnitID == nil || *fresh.UnitID != b.box || fresh.UnitHow != "ask" ||
		fresh.Ratio != milli || looks(fresh) != "pick,unit" || fresh.Page != 1 || fresh.Top <= milk.Top {
		t.Fatalf("Fresh Milk 1L %+v", fresh)
	}
	if tea.StockItemID != b.ids["tea"] || tea.Match != "name" || tea.UnitID != nil || tea.UnitHow != "standard" || tea.Ratio != 1000*milli ||
		tea.UnitQty != 2000*milli || looks(tea) != "" {
		t.Fatalf("t-tea 1kg %+v", tea)
	}
	if powder.StockItemID != 0 || looks(powder) != "choose" || *powder.Price != 5000 || powder.Amount != nil || powder.Qty != 3*milli {
		t.Fatalf("Mystery Powder %+v", powder)
	}
	if straw.StockItemID != b.ids["straw"] || looks(straw) != "unit,noprice" || straw.Price != nil {
		t.Fatalf("t-straw %+v", straw)
	}
	if sugar.UnitHow != "standard" || sugar.UnitQty != 1000*milli || looks(sugar) != "num" || sugar.Why != "sum" {
		t.Fatalf("t-sugar %+v", sugar)
	}
	if !lid.Gift || *lid.Amount != 0 || lid.UnitHow != "same" || looks(lid) != "" {
		t.Fatalf("t-lid %+v", lid)
	}
	var moves, calls int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE branch_id=$1 AND kind='receive'`, b.branchID).Scan(&moves))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature='stock_invoice' AND ref_kind='stock_note' AND ref_id=$1`, n.ID).Scan(&calls))
	if moves != 0 || calls != 1 {
		t.Fatalf("the reading took goods in (%d) or was not put down (%d)", moves, calls)
	}
	// the same page again: the same note, not read again, not counted
	again, err := stub.TakeStockNote(ctx, b.owner, b.branchID, app.NoteInput{PhotoIDs: []int64{photo}})
	noErr(t, err)
	if again.ID != n.ID || again.Left != 29 {
		t.Fatalf("the same page again %+v", again)
	}
	if list, err := stub.StockNotes(ctx, b.owner, b.branchID); err != nil || len(list) != 1 || list[0].ID != n.ID || list[0].Look != 4 {
		t.Fatalf("the notes read %+v %v", list, err)
	}

	// taken in as looked at: Fresh Milk 1L is t-milk, 1 pc = 1 盒; the
	// straws' pack is 100 pc; Mystery Powder not taken in. Remembered: read
	// again, nothing of them is to be looked at
	straws := []app.ReceiptLineInput{{StockItemID: b.ids["straw"], UnitQty: 100 * milli, Price: 30}}
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &hf, Skipped: []string{"Mystery Powder"}, Lines: straws}, uniq("r"), b.oa)
	wantCode(t, err, "VALIDATION")
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &hf, NoteID: &n.ID, NoteNo: n.No, Skipped: []string{" "}, Lines: straws}, uniq("r"), b.oa)
	wantCode(t, err, "VALIDATION")
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &hf, NoteID: &n.ID, NoteNo: n.No, Fee: 5000, Adjust: -2000,
		Skipped: []string{"Mystery Powder"},
		Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 12 * milli, Amount: i64p(114000), InvoiceName: "t-milk", NoteUnit: "box", Ratio: milli},
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 6 * milli, Amount: i64p(57000), InvoiceName: "Fresh Milk 1L", NoteUnit: "pc", Ratio: milli},
			{StockItemID: b.ids["straw"], UnitQty: 100 * milli, Price: 30, InvoiceName: "t-straw", NoteUnit: "pack", Ratio: 100 * milli}}},
		uniq("r"), b.oa)
	noErr(t, err)
	b.books(t, "taken in")
	// whoever manages stock is told what had no stock item (§6.3)
	if left := pushArgs(t, b.owner.ID, "sys.push.kc.note_left"); len(left) != 1 || left[0]["names"] != "Mystery Powder" || left[0]["n"] != "1" {
		t.Fatalf("told of the line left out: %v", left)
	}
	n2 := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, "SUP=t-Hongfa;LINE=Fresh Milk 1L|3|pc|95|285|t-milk;LINE=t-straw|2|pack|30|60"))
	fresh, straw = n2.Lines[0], n2.Lines[1]
	if fresh.Match != "remembered" || fresh.UnitHow != "remembered" || *fresh.UnitID != b.box || fresh.UnitQty != 3*milli || looks(fresh) != "" {
		t.Fatalf("Fresh Milk 1L remembered %+v", fresh)
	}
	if straw.UnitHow != "remembered" || straw.UnitID != nil || straw.Ratio != 100*milli || straw.UnitQty != 200*milli || looks(straw) != "" {
		t.Fatalf("t-straw remembered %+v", straw)
	}
	// the supplier by the phone printed; not a note; unreadable
	n3 := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, "SUP=Someone Else;TEL=+63 917-123-4567;LINE=t-milk|1|box|95|95"))
	if n3.SupplierID == nil || *n3.SupplierID != hf {
		t.Fatalf("by the phone %+v", n3)
	}
	if x := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, "NOT=1")); x.Status != "failed" || x.Failed != "not_invoice" {
		t.Fatalf("not a note %+v", x)
	}
	if x := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, "blurry")); x.Status != "failed" || x.Failed != "unreadable" {
		t.Fatalf("unreadable %+v", x)
	}
	// another's photo; so many a day
	amin, _ := b.worker(t, 0)
	_, err = stub.TakeStockNote(ctx, amin, b.branchID, app.NoteInput{PhotoIDs: []int64{b.photo(t, b.owner, "LINE=x|1||1")}})
	wantCode(t, err, "VALIDATION")
	setInvoiceReading(t, true, 5)
	_, err = stub.TakeStockNote(ctx, b.owner, b.branchID, app.NoteInput{PhotoIDs: []int64{b.photo(t, b.owner, "LINE=y|1||1")}})
	wantCode(t, err, "NOTE_LIMIT")
	setInvoiceReading(t, true, 30)

	// one's own on the workbench; put away; a reading the server lost
	if _, err := stub.StockNoteOne(ctx, amin, b.branchID, n2.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another's note on the workbench: %v", err)
	}
	noErr(t, stub.DropStockNote(ctx, b.owner, b.branchID, n2.ID))
	if list, _ := stub.StockNotes(ctx, b.owner, b.branchID); slices.ContainsFunc(list, func(x app.StockNote) bool { return x.ID == n2.ID }) {
		t.Fatal("a note put away is still listed")
	}
	lost, err := stub.TakeStockNote(ctx, b.owner, b.branchID, app.NoteInput{PhotoIDs: []int64{b.photo(t, b.owner, "LINE=z|1||1")}})
	noErr(t, err)
	// still waiting its turn (3 at once a store) after 10 minutes: not failed (review 5b80f72 B07-13)
	_, err = a.DB.Exec(ctx, `UPDATE stock_notes SET created_at = now() - interval '10 minutes' WHERE id=$1`, lost.ID)
	noErr(t, err)
	if x, err := stub.StockNoteOne(ctx, b.owner, b.branchID, lost.ID); err != nil || x.Status != "reading" {
		t.Fatalf("waiting its turn %+v %v", x, err)
	}
	// its reading began 10 minutes ago and never came back: the server lost it
	_, err = a.DB.Exec(ctx, `UPDATE stock_notes SET read_started_at = now() - interval '10 minutes' WHERE id=$1`, lost.ID)
	noErr(t, err)
	if x, err := stub.StockNoteOne(ctx, b.owner, b.branchID, lost.ID); err != nil || x.Status != "failed" || x.Failed != "service" {
		t.Fatalf("lost %+v %v", x, err)
	}
	// not taken in within 3 days: put away; its photos 30 days on
	_, err = a.DB.Exec(ctx, `UPDATE stock_notes SET created_at = now() - interval '31 days' WHERE id=$1`, n3.ID)
	noErr(t, err)
	_, err = a.NotesTidyAt(ctx, time.Now())
	noErr(t, err)
	var status string
	var pages int
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, (SELECT count(*) FROM stock_photos WHERE note_id=$1) FROM stock_notes WHERE id=$1`, n3.ID).
		Scan(&status, &pages))
	if status != "dropped" || pages != 0 {
		t.Fatalf("put away %s, %d pages", status, pages)
	}
	if _, err := a.NotesTidyAt(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_photos WHERE note_id=$1`, n.ID).Scan(&pages))
	if pages != 1 {
		t.Fatalf("the photos of a note taken in went: %d", pages)
	}
}

// KC-S22 (docs/PRICING_CHECK.md, KC17) and B-S46 (docs/BALANCE_CHECK.md,
// W54): 鸿发干货's note HF-1203, paid by the month.
//
// KC-S22: 生珍珠 2 袋 ₱240.00, 黑糖 1 kg ₱115.00, 椰果 4 袋 ₱400.00 (Σ
// 755.00), delivery ₱50.00, ₱20.00 off the whole note, ₱785.00 to pay.
// The −20.00 shared by the lines' amounts: −2000 × 24000 ÷ 75500 =
// −635.76…, × 11500 ÷ 75500 = −304.63…, × 40000 ÷ 75500 = −1059.60…;
// toward zero −635, −304, −1059 (−1998); the 2 cents left to .76 and .63:
// −636, −305, −1059. In at 233.64, 111.95, 389.41 = 735.00; the books:
// 生珍珠 2,000 g 233.64, 黑糖 1,000 g 111.95, 椰果 4,000 g 389.41.
//
// B-S46: supplier_bill 735.00 + 50.00 = 785.00, owed 785.00 (the note's
// total), the store's purchases −785.00. The same note again (another key):
// NOTE_USED; another note numbered HF-1203 by 阿明 (staff): NOTE_DUPLICATE,
// and by the owner without saying so too; nothing booked. The owner says
// it is another note: 黑糖 1 kg ₱115.00, owed 900.00, its receipt says who
// said so. Note HF-1204 without the 黑糖 (left out, as refused): −2000 ×
// 24000 ÷ 64000 = −750, × 40000 ÷ 64000 = −1250: in at 232.50 + 387.50 =
// 620.00, + 50.00 = 670.00, owed 1,570.00. HF-1203 corrected (the same
// amounts): the old bill reversed, the new one 785.00, owed still 1,570.00,
// the note with the correction.
func TestBalanceSampleNoteOnce(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	stub := noteReader(t)
	hf := b.supplier(t, app.SupplierInput{Name: "鸿发干货", Terms: "month", TermsDays: 30})
	bag := func(key, name string) int64 {
		var id int64
		if key != "" {
			id = b.ids[key]
		}
		id2, err := a.SaveStockItem(ctx, b.branchID, id, app.StockItemInput{Class: "raw", Name: name, Unit: "g",
			Units: []app.StockUnit{{Name: "袋", Factor: 1000 * milli, BuyDefault: true}}}, b.oa)
		noErr(t, err)
		if id == 0 {
			b.ids["coco"] = id2
		}
		var u int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1`, b.ids[map[bool]string{true: key, false: "coco"}[key != ""]]).Scan(&u))
		return u
	}
	pearlBag, cocoBag := bag("rawPearl", "t-生珍珠"), bag("", "t-椰果")
	words := "SUP=鸿发干货;NO=HF-1203;LINE=生珍珠 1kg|2|bag|120|240;LINE=黑糖|1|kg|115|115;LINE=椰果|4|bag|100|400;FEE=50;DISC=20;TOTAL=785"
	type line struct {
		key    string
		unit   *int64
		qty    int64
		amount int64
	}
	pearl, sugar, coco := line{"rawPearl", &pearlBag, 2 * milli, 24000}, line{"sugar", nil, 1000 * milli, 11500}, line{"coco", &cocoBag, 4 * milli, 40000}
	in := func(note *app.StockNote, no string, adjust int64, ls ...line) app.ReceiptInput {
		r := app.ReceiptInput{SupplierID: &hf, NoteID: &note.ID, NoteNo: no, Fee: 5000, Adjust: adjust}
		if adjust == 0 {
			r.Fee = 0
		}
		for _, l := range ls {
			r.Lines = append(r.Lines, app.ReceiptLineInput{StockItemID: b.ids[l.key], UnitID: l.unit, UnitQty: l.qty, Amount: i64p(l.amount)})
		}
		return r
	}
	owed := func(step string, want int64) {
		t.Helper()
		b.books(t, step)
		if d := b.dues(t)[hf]; d != want || b.purchases(t) != -want {
			t.Fatalf("%s: owed %d, the purchases %d, want %d", step, d, b.purchases(t), want)
		}
	}

	// KC-S22
	n := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, words))
	if n.Discount != 2000 || n.Fee != 5000 || *n.Total != 78500 || n.Dup != nil {
		t.Fatalf("the note %+v", n)
	}
	key := uniq("r")
	rk, err := a.PostReceipt(ctx, b.owner, b.branchID, in(n, n.No, -2000, pearl, sugar, coco), key, b.oa)
	noErr(t, err)
	if *rk.Total != 73500 || *rk.Fee != 5000 || *rk.Adjust != -2000 || rk.NoteNo != "HF-1203" || len(rk.Photos) != 1 {
		t.Fatalf("KC-S22 the receipt %+v", rk)
	}
	for i, want := range [][2]int64{{23364, -636}, {11195, -305}, {38941, -1059}} {
		if l := rk.Lines[i]; *l.Amount != want[0] || l.Alloc == nil || *l.Alloc != want[1] {
			t.Fatalf("KC-S22 line %d %+v", i+1, l)
		}
	}
	for k, want := range map[string][2]int64{"rawPearl": {2000 * milli, 23364}, "sugar": {1000 * milli, 11195}, "coco": {4000 * milli, 38941}} {
		if q, amt := b.level(t, k); q != want[0] || amt != want[1] {
			t.Fatalf("KC-S22 %s %d / %d", k, q, amt)
		}
	}
	owed("B-S46 1 taken in", 78500)
	if again, err := a.PostReceipt(ctx, b.owner, b.branchID, in(n, n.No, -2000, pearl, sugar, coco), key, b.oa); err != nil || again.ID != rk.ID {
		t.Fatalf("B-S46 the same key %v", err)
	}
	if x, _ := stub.StockNoteOne(ctx, b.owner, b.branchID, n.ID); x.Status != "used" || x.DocNo != rk.No {
		t.Fatalf("B-S46 the note %+v", x)
	}

	// B-S46 taken in once
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, in(n, n.No, -2000, pearl, sugar, coco), uniq("r"), b.oa)
	wantCode(t, err, "NOTE_USED")
	amin, aa := b.worker(t, 0)
	n2 := readNote(t, stub, amin, b.branchID, b.photo(t, amin, "SUP=鸿发干货;NO=hf 1203;LINE=黑糖|1|kg|115|115"))
	if n2.Dup == nil || n2.Dup.No != rk.No || n2.Dup.May {
		t.Fatalf("B-S46 the same number, seen by 阿明 %+v", n2.Dup)
	}
	_, err = a.PostReceipt(ctx, amin, b.branchID, app.ReceiptInput{SupplierID: &hf, NoteID: &n2.ID, NoteNo: "hf 1203", DupOK: true,
		Lines: []app.ReceiptLineInput{{StockItemID: b.ids["sugar"], UnitQty: 1000 * milli, Amount: i64p(11500)}}}, uniq("r"), aa)
	wantCode(t, err, "NOTE_DUPLICATE")
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Details.(map[string]any)["no"] != rk.No || ae.Details.(map[string]any)["may"] != false {
		t.Fatalf("B-S46 what 阿明 is told %+v", err)
	}
	owner2 := in(n2, "hf 1203", 0, sugar)
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, owner2, uniq("r"), b.oa)
	wantCode(t, err, "NOTE_DUPLICATE")
	owed("B-S46 2 refused", 78500)
	owner2.DupOK = true
	dup, err := a.PostReceipt(ctx, b.owner, b.branchID, owner2, uniq("r"), b.oa)
	noErr(t, err)
	if dup.DupBy == "" || *dup.Total != 11500 {
		t.Fatalf("B-S46 another note %+v", dup)
	}
	owed("B-S46 3 another note", 90000)

	// HF-1204 without the 黑糖
	n3 := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, strings.Replace(words, "HF-1203", "HF-1204", 1)))
	rk2, err := a.PostReceipt(ctx, b.owner, b.branchID, in(n3, n3.No, -2000, pearl, coco), uniq("r"), b.oa)
	noErr(t, err)
	if *rk2.Total != 62000 || *rk2.Lines[0].Amount != 23250 || *rk2.Lines[0].Alloc != -750 || *rk2.Lines[1].Amount != 38750 ||
		*rk2.Lines[1].Alloc != -1250 {
		t.Fatalf("KC-S22 黑糖 left out %+v", rk2.Lines)
	}
	owed("B-S46 4 HF-1204", 157000)

	// more off than the lines; a discount without a note
	n4 := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, "SUP=鸿发干货;NO=HF-1205;LINE=黑糖|1|kg|115|115"))
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, in(n4, n4.No, -11500, sugar), uniq("r"), b.oa)
	wantCode(t, err, "NOTE_ADJUST")
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &hf, Adjust: -100,
		Lines: []app.ReceiptLineInput{{StockItemID: b.ids["sugar"], UnitQty: milli, Amount: i64p(1000)}}}, uniq("r"), b.oa)
	wantCode(t, err, "VALIDATION")
	owed("B-S46 5 refused", 157000)

	// corrected at the same amounts: the note goes with the correction
	var fix []app.ReceiptLineInput
	for _, l := range rk.Lines {
		fix = append(fix, app.ReceiptLineInput{StockItemID: l.StockItemID, UnitID: l.UnitID, UnitQty: l.UnitQty, Amount: l.Amount})
	}
	fixed, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk.ID, app.ReceiptInput{SupplierID: &hf, Fee: 5000, Lines: fix}, uniq("f"), b.oa)
	noErr(t, err)
	if *fixed.Total != 73500 || fixed.NoteNo != "HF-1203" || fixed.NoteID == nil || *fixed.NoteID != n.ID || fixed.Adjust != nil {
		t.Fatalf("B-S46 corrected %+v", fixed)
	}
	owed("B-S46 6 corrected", 157000)

	// written wrong by hand: caught (KC17, W54)
	bad := func(what, rule, change, undo string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, change, args...)
		noErr(t, err)
		msgs, err := a.CheckWallet(ctx)
		noErr(t, err)
		sb, err := a.CheckStock(ctx, b.branchID)
		noErr(t, err)
		if all := strings.Join(append(msgs, sb...), "\n"); !strings.Contains(all, rule) {
			t.Fatalf("%s: %s not caught\n%s", what, rule, all)
		}
		_, err = a.DB.Exec(ctx, undo, args...)
		noErr(t, err)
	}
	first := rk2.Lines[0].ID
	second := rk2.Lines[1].ID
	bad("shared otherwise", "KC17", `UPDATE stock_doc_lines SET alloc = alloc + CASE WHEN id=$1 THEN 1 ELSE -1 END WHERE id IN ($1, $2)`,
		`UPDATE stock_doc_lines SET alloc = alloc - CASE WHEN id=$1 THEN 1 ELSE -1 END WHERE id IN ($1, $2)`, first, second)
	bad("the note's discount changed", "KC17", `UPDATE stock_docs SET adjust = adjust - 1 WHERE id=$1`, `UPDATE stock_docs SET adjust = adjust + 1 WHERE id=$1`, rk2.ID)
	bad("nobody said it is another note", "W54", `UPDATE stock_docs SET dup_by = NULL WHERE id=$1 AND $2::bigint IS NOT NULL`,
		`UPDATE stock_docs SET dup_by = $2 WHERE id=$1`, dup.ID, b.owner.ID)
	bad("a note not marked taken in", "W54", `UPDATE stock_notes SET status = 'ready' WHERE id=$1`, `UPDATE stock_notes SET status = 'used' WHERE id=$1`, n3.ID)
	owed("B-S46 after", 157000)
}

// KC-S23 (docs/PRICING_CHECK.md, KC12, KC17; second batch, §8): a note
// taken in against an order. 鸿发干货's DH due 1-02: 鲜奶 36 盒 at ₱95.00,
// 白糖 2,000 g at ₱0.12, 糖浆 1,000 ml at ₱0.30; another DH due 2099 is not
// offered. Note HF-2001: 鲜奶 35 盒 ₱3,325.00, 白糖 2 kg at ₱125.00 =
// ₱250.00, 杯盖 50 个 ₱50.00 (not ordered), 运费 ₱40.00, 优惠 −₱15.00,
// 合计 ₱3,650.00. 阿明 counts 35 盒, 1 broken refused: 鲜奶 34 盒 at the
// note's 3,325.00 × 34 ÷ 35 = 3,230.00; 白糖 at the note's 250.00 (not
// the order's 240.00); 糖浆 not on the note: 0 came, 1,000 ml short; 杯盖
// taken. The discount over 3,230.00 + 250.00 + 50.00 = 3,530.00:
//
//	鲜奶 −1500 × 323000 ÷ 353000 = −1372.52 → −1372, −1 (.52) = −13.73 → 3,216.27
//	白糖 −1500 × 25000 ÷ 353000 = −106.23 → −1.06 → 248.94
//	杯盖 −1500 × 5000 ÷ 353000 = −21.25 → −0.21 → 49.79
//
// taken in 3,515.00 + 40.00 = owed 3,555.00 (the note's 3,650.00 less the
// refused 盒 95.00); 糖浆 still to come, the order partly come.
func TestStockNoteOrder(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	stub := noteReader(t)
	hf := b.supplier(t, app.SupplierInput{Name: "鸿发干货", Terms: "month", TermsDays: 30})
	other := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30})
	order := func(sup int64, on string, lines ...app.OrderLineInput) *app.StockDoc {
		d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: sup, DeliverOn: on, Lines: lines}, b.oa)
		noErr(t, err)
		d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
		noErr(t, err)
		return d
	}
	later := order(hf, "2099-12-31", app.OrderLineInput{StockItemID: b.ids["lid"], UnitQty: 100 * milli, Price: i64p(100)})
	order(other, "2026-01-01", app.OrderLineInput{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 10 * milli, Price: i64p(9500)})
	dh := order(hf, "2026-01-02", app.OrderLineInput{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 36 * milli, Price: i64p(9500)},
		app.OrderLineInput{StockItemID: b.ids["sugar"], UnitQty: 2000 * milli, Price: i64p(12)},
		app.OrderLineInput{StockItemID: b.ids["syrup"], UnitQty: 1000 * milli, Price: i64p(30)})
	amin, aa := b.worker(t, 0)
	n := readNote(t, stub, amin, b.branchID, b.photo(t, amin,
		"SUP=鸿发干货;NO=HF-2001;LINE=t-milk|35|box|95|3325;LINE=t-sugar|2|kg|125|250;LINE=t-lid|50|pc|1|50;FEE=40;DISC=15;TOTAL=3650"))
	if n.Order == nil || n.Order.ID != dh.ID || n.Order.No != dh.No || n.Order.DueOn != "2026-01-02" || n.Order.ID == later.ID {
		t.Fatalf("the order offered %+v", n.Order)
	}
	if l := n.Lines[1]; l.StockItemID != b.ids["sugar"] || l.UnitID != nil || l.UnitQty != 2000*milli || *l.Amount != 25000 {
		t.Fatalf("the sugar %+v", l)
	}
	// another supplier's note: no order of its offered
	if x := readNote(t, stub, amin, b.branchID, b.photo(t, amin, "SUP=马尼拉乳业;LINE=t-milk|1|box|95|95")); x.Order == nil || x.Order.ID == dh.ID {
		t.Fatalf("马尼拉乳业's order %+v", x.Order)
	}
	if x := readNote(t, stub, amin, b.branchID, b.photo(t, amin, "LINE=t-milk|1|box|95|95")); x.Order != nil {
		t.Fatalf("no supplier, an order %+v", x.Order)
	}

	mLine, sLine, yLine := dh.Lines[0].ID, dh.Lines[1].ID, dh.Lines[2].ID
	broken := b.photo(t, amin, "box")
	rk, err := a.PostReceipt(ctx, amin, b.branchID, app.ReceiptInput{OrderID: &dh.ID, NoteID: &n.ID, NoteNo: n.No, Fee: 4000, Adjust: -1500,
		Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 34 * milli, Rejected: milli, Short: milli, RejectReason: "broken",
				PhotoIDs: []int64{broken}, OrderLine: &mLine, Amount: i64p(323000), InvoiceName: "t-milk", NoteUnit: "box", Ratio: milli},
			{StockItemID: b.ids["sugar"], UnitQty: 2000 * milli, OrderLine: &sLine, Amount: i64p(25000), InvoiceName: "t-sugar", NoteUnit: "kg"},
			{StockItemID: b.ids["syrup"], Short: 1000 * milli, OrderLine: &yLine},
			{StockItemID: b.ids["lid"], UnitQty: 50 * milli, Amount: i64p(5000), InvoiceName: "t-lid", NoteUnit: "pc", Ratio: milli},
		}}, uniq("r"), aa)
	noErr(t, err)
	if rk.Total != nil {
		t.Fatalf("the workbench sees the amounts %+v", rk)
	}
	rk, err = a.StockDocOne(ctx, b.owner, b.branchID, rk.ID)
	noErr(t, err)
	if *rk.Total != 351500 || *rk.Fee != 4000 || *rk.Adjust != -1500 || rk.NoteNo != "HF-2001" || rk.OrderNo != dh.No || len(rk.Photos) != 1 {
		t.Fatalf("KC-S23 the receipt %+v", rk)
	}
	or0 := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	for i, want := range [][2]int64{{321627, -1373}, {24894, -106}, {0, 0}, {4979, -21}} {
		if l := rk.Lines[i]; or0(l.Amount) != want[0] || or0(l.Alloc) != want[1] {
			t.Fatalf("KC-S23 line %d %+v", i+1, l)
		}
	}
	if l := rk.Lines[0]; l.Short != 1000*milli || l.Rejected != 1000*milli || l.Qty != 34000*milli {
		t.Fatalf("KC-S23 the milk %+v", l)
	}
	for k, want := range map[string][2]int64{"milk": {34000 * milli, 321627}, "sugar": {2000 * milli, 24894}, "lid": {50 * milli, 4979}, "syrup": {0, 0}} {
		if q, amt := b.level(t, k); q != want[0] || amt != want[1] {
			t.Fatalf("KC-S23 %s %d / %d", k, q, amt)
		}
	}
	b.books(t, "KC-S23 taken in")
	if d := b.dues(t)[hf]; d != 355500 || b.purchases(t) != -355500 {
		t.Fatalf("KC-S23 owed %d", d)
	}
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id=$1`, dh.ID).Scan(&status))
	if status != "partial" {
		t.Fatalf("the order is %s", status)
	}
	if x, _ := stub.StockNoteOne(ctx, amin, b.branchID, n.ID); x.Status != "used" || x.DocNo != rk.No {
		t.Fatalf("the note %+v", x)
	}
}
