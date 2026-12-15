package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 4: what the workbench shows of the stock to whom.

// worker makes a person of the workbench with these ticks of the stock and
// signs them in there.
func stockWorker(t *testing.T, branchID int64, acts string) *app.User {
	t.Helper()
	ctx, a := context.Background(), testApp
	name := uniq("w")
	id, err := a.CreateStaff(ctx, branchID, app.NewUser{Username: name, Password: "password1", DisplayName: name, Role: "rider"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts=$3 WHERE user_id=$1 AND branch_id=$2`, id, branchID, acts)
	noErr(t, err)
	_, u, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	return u
}

// B06-12, B07-10: how much is left of a batch is how much there is. On the
// workbench the batches of a stock item are for those ticked 查库存; the
// batches near and past their date also for those who write off (they clear
// them with one tap), and for nobody else, the count of them included.
func TestWorkbenchBatchesNeedATick(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	on := true
	milk := s.ids["milk"]
	_, err := a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Expiry: &on}, sys)
	noErr(t, err)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	amt := int64(12000)
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: milk, UnitQty: 12000 * milli, Amount: &amt, ExpiresOn: time.Now().In(loc).AddDate(0, 0, 1).Format(time.DateOnly)}}}, uniq("r"), sys)
	noErr(t, err)

	_, owner, err := a.LoginTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	for _, c := range []struct {
		who               string
		u                 *app.User
		seeQty            bool
		expiring, batches bool
	}{
		{"the owner in the back office", owner, true, true, true},
		{"ticked 查库存", stockWorker(t, s.branchID, "{view}"), true, true, true},
		{"ticked 报损 only", stockWorker(t, s.branchID, "{waste}"), false, true, false},
		{"ticked 收货 only", stockWorker(t, s.branchID, "{receive}"), false, false, false},
		{"ticked 盘点 and 做了一批", stockWorker(t, s.branchID, "{count,make}"), false, false, false},
	} {
		ov, err := a.StockOverview(ctx, c.u, s.branchID)
		noErr(t, err)
		if ov.SeeQty != c.seeQty {
			t.Errorf("%s: see_qty %v, want %v", c.who, ov.SeeQty, c.seeQty)
		}
		var left int64
		for _, b := range ov.Expiring {
			if b.StockItemID == milk {
				left += b.Left
			}
		}
		if (left == 12000*milli) != c.expiring || (!c.expiring && len(ov.Expiring) != 0) {
			t.Errorf("%s: the overview's batches near their date say %d of the milk is left (%d batches), shown should be %v",
				c.who, left/milli, len(ov.Expiring), c.expiring)
		}
		if near := ov.Counts["near"] + ov.Counts["expired"]; (near > 0) != c.expiring {
			t.Errorf("%s: %d batches counted as near or past their date, shown should be %v", c.who, near, c.expiring)
		}
		bs, err := a.StockItemBatches(ctx, c.u, s.branchID, milk)
		noErr(t, err)
		if (len(bs) > 0) != c.batches {
			t.Errorf("%s: the milk's batches: %+v, shown should be %v", c.who, bs, c.batches)
		}
	}
	// the milk near its date told now: TestStockExpiryBatches counts what
	// every store is told
	_, err = a.ExpiryAlertsAt(ctx, time.Now())
	noErr(t, err)
}

// B08-11: how many lines of a blind count are off the books is for whoever
// checks it, not for the one who counted: the list of counts does not tell
// them. Of an open count the counter sees the books anyway.
func TestBlindCountListKeepsOver(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.receive(t, "tea", 1000, 12000, "milk", 1000, 9500)
	worker := stockWorker(t, s.branchID, "{count}")
	wa := app.Actor{Type: "staff", ID: worker.ID}
	_, owner, err := a.LoginTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	yes, no := true, false
	blind, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "盲盘茶叶", Blind: &yes, ItemIDs: []int64{s.ids["tea"]}}, sys)
	noErr(t, err)
	open, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "明盘牛奶", Blind: &no, ItemIDs: []int64{s.ids["milk"]}}, sys)
	noErr(t, err)
	// half of each is found: far over any line
	hand := func(sheet, item int64) int64 {
		t.Helper()
		c, err := a.StartCount(ctx, worker, s.branchID, sheet, wa)
		noErr(t, err)
		_, err = a.CountLine(ctx, worker, s.branchID, c.ID, item, app.CountLineInput{Qty: ptr64(500 * milli)}, wa)
		noErr(t, err)
		_, err = a.SubmitCount(ctx, worker, s.branchID, c.ID, wa)
		noErr(t, err)
		return c.ID
	}
	b, o := hand(blind.ID, s.ids["tea"]), hand(open.ID, s.ids["milk"])
	over := func(u *app.User) (blindOver, openOver int) {
		t.Helper()
		list, err := a.StockCounts(ctx, u, s.branchID)
		noErr(t, err)
		for _, c := range list {
			switch c.ID {
			case b:
				blindOver = c.Over
			case o:
				openOver = c.Over
			}
		}
		return
	}
	if bo, oo := over(owner); bo != 1 || oo != 1 {
		t.Fatalf("the owner's list: %d and %d lines over, want 1 and 1 (the counts are not over their lines: the test proves nothing)", bo, oo)
	}
	if bo, oo := over(worker); bo != 0 || oo != 1 {
		t.Fatalf("the counter's list: the blind count says %d lines over (want 0), the open one %d (want 1)", bo, oo)
	}
}
