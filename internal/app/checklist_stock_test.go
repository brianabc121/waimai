package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A checklist item proven by stock (docs/INVENTORY_DESIGN.md §27.7): a count
// handed in ticks the items of its sheet's name and of any sheet; goods taken
// in tick the goods-in items; by hand such an item needs a document since the
// time started; without inventory it is a tick.
func TestChecklistStockItems(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	owner := userByLogin(t, s.ownerName)
	name := uniq("w")
	wid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "小林", Role: "staff"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts='{view,receive,waste,count,make,return}' WHERE user_id=$1 AND branch_id=$2`, wid, s.branchID)
	noErr(t, err)
	worker := userByLogin(t, name)
	wa, oa := app.Actor{Type: "staff", ID: wid}, app.Actor{Type: "staff", ID: owner.ID}

	c, err := a.SaveChecklist(ctx, owner, s.branchID, app.Checklist{Name: "收档清单", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00",
		DueMin: 60, CloseMin: 120, GraceMin: 10, Branches: []int64{s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "盘贵的", Method: "count", CountSheet: " 收档 "}, {Name: "随便盘", Method: "count"},
			{Name: "收货", Method: "receive", CountSheet: "x"}, {Name: "关灯", Method: "tick", CountSheet: "y"}}})
	noErr(t, err)
	if c.Items[0].CountSheet != "收档" || c.Items[1].CountSheet != "" || c.Items[2].CountSheet != "" || c.Items[3].CountSheet != "" {
		t.Fatalf("the sheets kept %+v", c.Items)
	}
	_, err = a.SaveChecklist(ctx, owner, s.branchID, app.Checklist{Name: "x", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00",
		DueMin: 60, Branches: []int64{s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "y", Method: "count", CountSheet: "一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一"}}})
	wantCode(t, err, "VALIDATION")

	// a day in the past, its time moved to now: the stock documents are made now
	loc, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	at := time.Date(2026, 11, 2, 20, 0, 0, 0, loc)
	_, err = a.PlanChecklistsAt(ctx, s.branchID, at)
	noErr(t, err)
	d, err := a.WorkChecklists(ctx, worker, s.branchID, "zh", at.Add(65*time.Minute))
	noErr(t, err)
	runID := runOf(t, d, "收档清单").ID
	_, err = a.DB.Exec(ctx, `UPDATE checklist_runs SET starts_at = now() - interval '10 minutes', due_at = now() + interval '1 hour',
		closes_at = now() + interval '2 hours', closes_planned = now() + interval '2 hours' WHERE id=$1`, runID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE checklist_marks SET due_at = now() + interval '1 hour' WHERE run_id=$1`, runID)
	noErr(t, err)
	marks := func() map[string]app.CkMark {
		t.Helper()
		r, err := a.WorkChecklistRun(ctx, worker, runID, "zh", time.Now())
		noErr(t, err)
		out := map[string]app.CkMark{}
		for _, m := range r.Marks {
			out[m.Name] = m
		}
		return out
	}

	yes := true
	close, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "收档", Blind: &yes, ItemIDs: []int64{s.ids["tea"]}}, sys)
	noErr(t, err)
	early, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "早班", Blind: &yes, ItemIDs: []int64{s.ids["lid"]}}, sys)
	noErr(t, err)
	m := marks()
	if st := m["盘贵的"].Stock; st == nil || !st.On || st.Sheet != "收档" || st.SheetID == nil || *st.SheetID != close.ID || st.DocID != nil {
		t.Fatalf("the count item %+v", st)
	}
	if st := m["随便盘"].Stock; st == nil || st.SheetID != nil || m["关灯"].Stock != nil || m["收货"].Stock == nil {
		t.Fatalf("the other items %+v", m)
	}
	// by hand, before anything was counted or taken in
	_, err = a.DoChecklistMark(ctx, worker, m["盘贵的"].ID, app.CkMarkInput{}, time.Now())
	wantCode(t, err, "STOCK_FIRST")
	_, err = a.DoChecklistMark(ctx, worker, m["收货"].ID, app.CkMarkInput{}, time.Now())
	wantCode(t, err, "STOCK_FIRST")

	count := func(sheet int64, item string, qty int64, by app.Actor) *app.StockCount {
		t.Helper()
		c, err := a.StartCount(ctx, nil, s.branchID, sheet, by)
		noErr(t, err)
		_, err = a.CountLine(ctx, nil, s.branchID, c.ID, s.ids[item], app.CountLineInput{Qty: ptr64(qty)}, by)
		noErr(t, err)
		c, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, by)
		noErr(t, err)
		return c
	}
	// the worker counts 早班: "any sheet" is ticked, 收档's is not
	c1 := count(early.ID, "lid", 0, wa)
	m = marks()
	if x := m["随便盘"]; x.Status != "done" || x.DoneBy == nil || *x.DoneBy != wid || x.Text != c1.No || x.Stock.DocNo != c1.No ||
		x.Stock.DocID == nil || *x.Stock.DocID != c1.ID {
		t.Fatalf("any sheet after %s: %+v %+v", c1.No, x, x.Stock)
	}
	if m["盘贵的"].Status != "todo" {
		t.Fatalf("收档 ticked by 早班: %+v", m["盘贵的"])
	}
	// goods taken in by the worker; by the system nobody is there to tick it
	s.receive(t, "tea", 100, 1000)
	if marks()["收货"].Status != "todo" {
		t.Fatal("a receipt of nobody ticked it")
	}
	rk, err := a.PostReceipt(ctx, worker, s.branchID, app.ReceiptInput{Lines: []app.ReceiptLineInput{{StockItemID: s.ids["milk"],
		UnitQty: 1000 * milli, Price: 95}}}, uniq("r"), wa)
	noErr(t, err)
	if x := marks()["收货"]; x.Status != "done" || x.Text != rk.No || x.Stock.DocNo != rk.No {
		t.Fatalf("goods in %s: %+v", rk.No, x)
	}
	// the owner counts 收档
	c2 := count(close.ID, "tea", 100*milli, oa)
	m = marks()
	if x := m["盘贵的"]; x.Status != "done" || *x.DoneBy != owner.ID || x.Text != c2.No {
		t.Fatalf("收档 after %s: %+v", c2.No, x)
	}
	if r, _ := a.WorkChecklistRun(ctx, worker, runID, "zh", time.Now()); r.Status != "open" || r.Done != 3 {
		t.Fatalf("the time %s %d/%d", r.Status, r.Done, r.Total)
	}
	_, err = a.DoChecklistMark(ctx, worker, m["关灯"].ID, app.CkMarkInput{}, time.Now())
	noErr(t, err)
	if r, _ := a.WorkChecklistRun(ctx, worker, runID, "zh", time.Now()); r.Status != "done" {
		t.Fatalf("the time is %s", r.Status)
	}

	// taken back and done by hand: the goods in since the time started
	_, err = a.UndoChecklistMark(ctx, worker, m["收货"].ID, time.Now())
	noErr(t, err)
	if x := marks()["收货"]; x.Status != "todo" || x.Stock.DocID != nil {
		t.Fatalf("taken back %+v", x)
	}
	_, err = a.DoChecklistMark(ctx, worker, m["收货"].ID, app.CkMarkInput{}, time.Now())
	noErr(t, err)
	if x := marks()["收货"]; x.Status != "done" || x.Text != rk.No || *x.Stock.DocID != rk.ID {
		t.Fatalf("by hand %+v", x)
	}
	// goods taken in before the time started do not count
	_, err = a.UndoChecklistMark(ctx, worker, m["收货"].ID, time.Now())
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - interval '1 day' WHERE branch_id=$1 AND kind='receive'`, s.branchID)
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, worker, m["收货"].ID, app.CkMarkInput{}, time.Now())
	wantCode(t, err, "STOCK_FIRST")
	// a store without inventory: a tick
	_, err = a.DB.Exec(ctx, `UPDATE inventory_settings SET enabled=false WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	if x := marks()["收货"]; x.Stock == nil || x.Stock.On {
		t.Fatalf("off %+v", x.Stock)
	}
	_, err = a.DoChecklistMark(ctx, worker, m["收货"].ID, app.CkMarkInput{}, time.Now())
	noErr(t, err)
	if x := marks()["收货"]; x.Status != "done" || x.Text != "" || x.Stock.DocID != nil {
		t.Fatalf("a tick without stock %+v", x)
	}
	_, err = a.DB.Exec(ctx, `UPDATE inventory_settings SET enabled=true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
}
