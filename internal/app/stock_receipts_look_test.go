package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The back office's 收货入库 (docs/INVENTORY_FORM_DESIGN.md §7): how each
// receipt was paid and when it falls due, looked at once, the photos sent to
// the supplier by a link, how each supplier delivered in the month, what was
// off on the supplier's statement. Hand-worked numbers.
func TestStockReceiptsLookedAt(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30})
	cash := b.supplier(t, app.SupplierInput{Name: "鸿发干货", Terms: "cash"})
	order := func(boxes int64) *app.StockDoc {
		d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: boxes * milli, Price: i64p(9500)}}}, b.oa)
		noErr(t, err)
		d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
		noErr(t, err)
		return d
	}
	post := func(in app.ReceiptInput) *app.StockDoc {
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, in, uniq("r"), b.oa)
		noErr(t, err)
		return d
	}
	// 1. 36 boxes ordered at 95.00: 34 came, 1 short, 1 refused (expired),
	// with a photo of it and of the note
	dh1 := order(36)
	box, note := b.photo(t, b.owner, "box"), b.photo(t, b.owner, "note")
	rk1 := post(app.ReceiptInput{OrderID: &dh1.ID, PhotoIDs: []int64{note}, Lines: []app.ReceiptLineInput{{StockItemID: b.ids["milk"],
		UnitID: &b.box, UnitQty: 34 * milli, Short: milli, Rejected: milli, RejectReason: "expired", PhotoIDs: []int64{box},
		OrderLine: &dh1.Lines[0].ID}}})
	// 2. 2 boxes ordered, 2 came: just as ordered
	dh2 := order(2)
	rk2 := post(app.ReceiptInput{OrderID: &dh2.ID, Lines: []app.ReceiptLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box,
		UnitQty: 2 * milli, OrderLine: &dh2.Lines[0].ID}}})
	// 3–4. syrup without an order at 10.00 a ml, then at 12.00 (20% up)
	syrup := func(price int64) *app.StockDoc {
		return post(app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{{StockItemID: b.ids["syrup"], UnitQty: milli,
			Price: price}}})
	}
	syrup(1000)
	rk4 := syrup(1200)
	if rk4.Lines[0].PriceUp == nil || *rk4.Lines[0].PriceUp != 20 {
		t.Fatalf("4. 12.00 after 10.00 is 20%% up: %v", rk4.Lines[0].PriceUp)
	}
	// 5. the cash supplier paid by bank on the spot: 3 × 15.00 = 45.00
	rk5 := post(app.ReceiptInput{SupplierID: &cash, Pay: &app.ReceiptPay{Way: "bank", Amount: 4500, Ref: "GC-1"},
		Lines: []app.ReceiptLineInput{{StockItemID: b.ids["syrup"], UnitQty: 3 * milli, Price: 1500}}})
	// 6. a workbench person pays the cash supplier from the drawer, with a photo
	amin, aa := b.worker(t, 200000)
	slip := b.photo(t, amin, "slip")
	rk6, err := a.PostReceipt(ctx, amin, b.branchID, app.ReceiptInput{SupplierID: &cash,
		Pay:   &app.ReceiptPay{Way: "cash", Amount: 1500, PhotoIDs: []int64{slip}},
		Lines: []app.ReceiptLineInput{{StockItemID: b.ids["syrup"], UnitQty: milli, Price: 1500}}}, uniq("r"), aa)
	noErr(t, err)

	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, b.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	docs, err := a.StockDocs(ctx, b.owner, b.branchID, "receive")
	noErr(t, err)
	byID := map[int64]app.StockDoc{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	d1, d5, d6 := byID[rk1.ID], byID[rk5.ID], byID[rk6.ID]
	if want := d1.CreatedAt.In(loc).AddDate(0, 0, 30).Format(time.DateOnly); d1.DueOn != want || d1.PayWay != "" {
		t.Fatalf("a month's supplier falls due on %q, want %q (paid %q)", d1.DueOn, want, d1.PayWay)
	}
	if !d1.OrderOpen || d1.SeenAt != nil {
		t.Fatalf("1. the order still waits for the rest, not looked at: %v %v", d1.OrderOpen, d1.SeenAt)
	}
	if d5.DueOn != "" || d5.PayWay != "bank" || d5.PayBy != b.owner.DisplayName || len(d5.PayPhotos) != 0 {
		t.Fatalf("5. paid by bank by the owner: %q %q %q %v", d5.DueOn, d5.PayWay, d5.PayBy, d5.PayPhotos)
	}
	if d6.PayWay != "cash" || d6.PayBy != amin.DisplayName || len(d6.PayPhotos) != 1 || d6.PayPhotos[0] != slip {
		t.Fatalf("6. paid from the drawer by the workbench person: %q %q %v", d6.PayWay, d6.PayBy, d6.PayPhotos)
	}

	// looked at once; another store's receipt is not found
	noErr(t, a.SeeReceipt(ctx, b.owner, b.branchID, rk1.ID))
	v, err := a.StockDocOne(ctx, b.owner, b.branchID, rk1.ID)
	noErr(t, err)
	if v.SeenAt == nil || v.SeenBy != b.owner.DisplayName {
		t.Fatalf("looked at: %v %q", v.SeenAt, v.SeenBy)
	}
	first := *v.SeenAt
	_, mgr := b.manager(t)
	noErr(t, a.SeeReceipt(ctx, mgr, b.branchID, rk1.ID))
	if v, _ = a.StockDocOne(ctx, b.owner, b.branchID, rk1.ID); !v.SeenAt.Equal(first) || v.SeenBy != b.owner.DisplayName {
		t.Fatal("looked at twice")
	}
	if err := a.SeeReceipt(ctx, b.owner, b.branchID, dh1.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("an order is no receipt: %v", err)
	}
	other := buying(t)
	if err := a.SeeReceipt(ctx, other.owner, other.branchID, rk1.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another store's receipt: %v", err)
	}

	// the photos by a link anyone may open; a link changed or past its day does not
	links, err := a.ReceiptPhotoLinks(ctx, b.branchID, rk1.ID)
	noErr(t, err)
	if len(links) != 2 || links[box] == "" || links[note] == "" {
		t.Fatalf("links %v", links)
	}
	part := strings.Split(links[box], "/") // /api/v1/stock-photos/:id/:until/:sig
	if len(part) != 7 {
		t.Fatalf("link %s", links[box])
	}
	f, err := a.SharedStockPhoto(ctx, box, part[5], part[6])
	noErr(t, err)
	if len(f.Data) == 0 && f.URL == "" {
		t.Fatal("the shared photo is empty")
	}
	if _, err := a.SharedStockPhoto(ctx, note, part[5], part[6]); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another photo by the same signature: %v", err)
	}
	if _, err := a.SharedStockPhoto(ctx, box, "1700000000", part[6]); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("a link past its day: %v", err)
	}
	if _, err := a.ReceiptPhotoLinks(ctx, other.branchID, rk1.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("links of another store's receipt: %v", err)
	}

	// how each supplier delivered this month (hand-worked): the dairy came 4
	// times, 2 against an order, 1 just as ordered; 1 line short, 1 refused,
	// 1 dearer; short + refused 2 boxes × 95.00 = 190.00. The cash supplier
	// came twice, nothing off, its first 15.00 25% above the 12.00 before.
	month := rk1.CreatedAt.In(loc).Format("2006-01")
	if rk6.CreatedAt.In(loc).Format("2006-01") != month {
		t.Skip("the month turned while the test ran")
	}
	ds, got, err := a.SupplierDeliveries(ctx, b.owner, b.branchID, month)
	noErr(t, err)
	if got != month || len(ds) != 2 {
		t.Fatalf("deliveries %s %+v", got, ds)
	}
	d := ds[0]
	if d.SupplierID != dairy || d.Receipts != 4 || d.Ordered != 2 || d.Exact != 1 || d.Short != 1 || d.Rejected != 1 || d.Sub != 0 ||
		d.Up != 1 || d.Off == nil || *d.Off != 19000 {
		t.Fatalf("the dairy delivered %+v (off %v)", d, d.Off)
	}
	c := ds[1]
	if c.SupplierID != cash || c.Receipts != 2 || c.Ordered != 0 || c.Exact != 0 || c.Short+c.Rejected != 0 || c.Up != 1 || *c.Off != 0 {
		t.Fatalf("the cash supplier delivered %+v", c)
	}
	if ds, _, err = a.SupplierDeliveries(ctx, amin, b.branchID, month); err != nil || ds[0].Off != nil {
		t.Fatalf("without costs no amounts: %v", err)
	}
	_, _, err = a.SupplierDeliveries(ctx, b.owner, b.branchID, "12-2026")
	wantCode(t, err, "VALIDATION")

	// the statement: what was off under the receipt
	st, err := a.SupplierStatementOf(ctx, b.branchID, dairy, "", "")
	noErr(t, err)
	var offs []app.EntryOff
	for _, e := range st.Entries {
		if e.DocID != nil && *e.DocID == rk1.ID {
			offs = e.Off
		}
		if e.DocID != nil && *e.DocID == rk2.ID && len(e.Off) > 0 {
			t.Fatalf("2. nothing off: %+v", e.Off)
		}
	}
	if len(offs) != 1 || offs[0].Short != 1000*milli || offs[0].Rejected != 1000*milli || offs[0].Reason != "expired" {
		t.Fatalf("1. on the statement %+v", offs)
	}
}
