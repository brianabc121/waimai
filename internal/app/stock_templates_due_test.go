package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A checklist item "按模板做一张单" (docs/INVENTORY_FORM_DESIGN.md §13.6): it
// is the store's template of that kind and name; a document made from it
// ticks it (another template of another name does not); by hand it needs
// such a document since the time started, or 今天没有 with none; a store
// without that template shows none to open.
func TestChecklistTemplateItems(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	worker, wa := b.worker(t, 0)

	_, err := a.SaveChecklist(ctx, b.owner, b.branchID, app.Checklist{Name: "x", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00",
		DueMin: 60, Branches: []int64{b.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "y", Method: "template", TplKind: "order", TplName: "z"}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveChecklist(ctx, b.owner, b.branchID, app.Checklist{Name: "x", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00",
		DueMin: 60, Branches: []int64{b.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "y", Method: "template", TplKind: "waste"}}})
	wantCode(t, err, "VALIDATION")
	c, err := a.SaveChecklist(ctx, b.owner, b.branchID, app.Checklist{Name: "收档清单", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00",
		DueMin: 60, CloseMin: 120, GraceMin: 10, Branches: []int64{b.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "收档报损", Method: "template", TplKind: "waste", TplName: " 收档 · 吧台 "},
			{Name: "菜市场", Method: "template", TplKind: "receive", TplName: "菜市场早上"},
			{Name: "关灯", Method: "tick", TplKind: "waste", TplName: "y"}}})
	noErr(t, err)
	if it := c.Items[0]; it.TplKind != "waste" || it.TplName != "收档 · 吧台" || c.Items[2].TplKind != "" || c.Items[2].TplName != "" {
		t.Fatalf("1. the items kept %+v", c.Items)
	}

	loc, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	at := time.Date(2026, 11, 2, 20, 0, 0, 0, loc)
	_, err = a.PlanChecklistsAt(ctx, b.branchID, at)
	noErr(t, err)
	d, err := a.WorkChecklists(ctx, worker, b.branchID, "zh", at.Add(65*time.Minute))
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

	// no such template in the store yet
	m := marks()
	if st := m["收档报损"].Stock; st == nil || !st.On || st.TplKind != "waste" || st.TplName != "收档 · 吧台" || st.TplID != nil {
		t.Fatalf("2. without the template %+v", st)
	}
	bar, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "waste", Name: "收档 · 吧台", ReasonID: &b.reason,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "blank", 0), tplLine(b.ids["milk"], nil, "blank", 0)}}, b.oa)
	noErr(t, err)
	kitchen, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "waste", Name: "收档 · 厨房", ReasonID: &b.reason,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "blank", 0)}}, b.oa)
	noErr(t, err)
	m = marks()
	if st := m["收档报损"].Stock; st.TplID == nil || *st.TplID != bar.ID {
		t.Fatalf("3. the template to open %+v", st)
	}
	// by hand before anything is written off
	_, err = a.DoChecklistMark(ctx, worker, m["收档报损"].ID, app.CkMarkInput{}, time.Now())
	wantCode(t, err, "STOCK_FIRST")

	// written off from the kitchen's: not this item
	b.receive(t, "rice", 1000, 5000)
	_, err = a.CreateWaste(ctx, worker, b.branchID, app.WasteInput{ReasonID: b.reason, TemplateID: &kitchen.ID,
		Lines: []app.WasteLineInput{{StockItemID: b.ids["rice"], UnitQty: 100 * milli}}}, uniq("w"), wa)
	noErr(t, err)
	if marks()["收档报损"].Status != "todo" {
		t.Fatal("4. ticked by another template")
	}
	// from the bar's: ticked, with the document
	w, err := a.CreateWaste(ctx, worker, b.branchID, app.WasteInput{ReasonID: b.reason, TemplateID: &bar.ID,
		Lines: []app.WasteLineInput{{StockItemID: b.ids["rice"], UnitQty: 200 * milli}}}, uniq("w"), wa)
	noErr(t, err)
	if x := marks()["收档报损"]; x.Status != "done" || x.Text != w.No || x.Stock.DocID == nil || *x.Stock.DocID != w.ID || x.DoneBy == nil ||
		*x.DoneBy != worker.ID {
		t.Fatalf("5. written off %s: %+v %+v", w.No, x, x.Stock)
	}
	b.books(t, "5. written off")
	// taken back and done by hand: the write-off since the time started
	_, err = a.UndoChecklistMark(ctx, worker, marks()["收档报损"].ID, time.Now())
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, worker, marks()["收档报损"].ID, app.CkMarkInput{}, time.Now())
	noErr(t, err)
	if x := marks()["收档报损"]; x.Status != "done" || x.Text != w.No {
		t.Fatalf("6. by hand %+v", x)
	}

	// 菜市场: nothing bought today; 今天没有 ticks it with none
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "receive", Name: "菜市场早上", SupplierName: "菜市场",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "fixed", 1000*milli)}}, b.oa)
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, worker, marks()["菜市场"].ID, app.CkMarkInput{}, time.Now())
	wantCode(t, err, "STOCK_FIRST")
	_, err = a.DoChecklistMark(ctx, worker, marks()["菜市场"].ID, app.CkMarkInput{None: true, Text: "x"}, time.Now())
	noErr(t, err)
	if x := marks()["菜市场"]; x.Status != "done" || x.Text != "" || x.Stock.DocID != nil {
		t.Fatalf("7. 今天没有 %+v", x)
	}
	// 今天没有 is only a template's
	_, err = a.DoChecklistMark(ctx, worker, marks()["关灯"].ID, app.CkMarkInput{None: true}, time.Now())
	noErr(t, err)
	if r, _ := a.WorkChecklistRun(ctx, worker, runID, "zh", time.Now()); r.Status != "done" {
		t.Fatalf("8. the time is %s", r.Status)
	}
}

// 到订货日提醒 (§13.6): the day before a delivery day, an hour before the
// supplier's "order before", a draft is written from the order template as
// the books are then and who buys is told; once a delivery day; past
// "order before" and not sent, the owners are told once; a draft sent is
// not; not on a day before no delivery; with everything enough, no draft.
func TestStockTemplateOrderDay(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy Co", Terms: "cash", OrderBefore: "16:00",
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, Main: true}, {StockItemID: b.ids["syrup"]}}})
	b.receive(t, "milk", 3500, 33250)
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{ID: b.box, Name: "盒", Factor: 1000 * milli, BuyDefault: true}}, ParQty: i64p(20000 * milli)}, b.oa)
	noErr(t, err)
	yes := true
	tpl, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "Dairy · 每天", SupplierID: &dairy,
		Remind: &yes, Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0), tplLine(b.ids["syrup"], nil, "fixed", 1000*milli)}},
		b.oa)
	noErr(t, err)
	if !tpl.Remind {
		t.Fatal("1. the order template is told")
	}
	// changed without saying: still told; only an order's is
	tpl, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, tpl.ID, app.StockTemplateInput{Name: "Dairy · 每天", SupplierID: &dairy,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0), tplLine(b.ids["syrup"], nil, "fixed", 1000*milli)}}, b.oa)
	noErr(t, err)
	wt, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "waste", Name: "x", Remind: &yes,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "blank", 0)}}, b.oa)
	noErr(t, err)
	if !tpl.Remind || wt.Remind {
		t.Fatalf("1. told: the order %v, the write-off %v", tpl.Remind, wt.Remind)
	}

	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, b.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	// Sunday 2026-12-20, for Monday
	at := func(day, hour, min int) time.Time { return time.Date(2026, 12, day, hour, min, 0, 0, loc) }
	drafts := func() []struct {
		on  string
		doc *int64
	} {
		t.Helper()
		var out []struct {
			on  string
			doc *int64
		}
		rows, err := a.DB.Query(ctx, `SELECT deliver_on::text, doc_id FROM stock_template_drafts WHERE template_id=$1 ORDER BY deliver_on`, tpl.ID)
		noErr(t, err)
		defer rows.Close()
		for rows.Next() {
			var x struct {
				on  string
				doc *int64
			}
			noErr(t, rows.Scan(&x.on, &x.doc))
			out = append(out, x)
		}
		noErr(t, rows.Err())
		return out
	}
	_, err = a.OrderDueAt(ctx, at(20, 14, 50))
	noErr(t, err)
	if len(drafts()) != 0 {
		t.Fatal("2. before 15:00")
	}
	_, err = a.OrderDueAt(ctx, at(20, 15, 10))
	noErr(t, err)
	got := drafts()
	if len(got) != 1 || got[0].on != "2026-12-21" || got[0].doc == nil {
		t.Fatalf("3. the draft for Monday %+v", got)
	}
	dh, err := a.StockDocOne(ctx, b.owner, b.branchID, *got[0].doc)
	noErr(t, err)
	// 20,000 − 3,500 = 16,500 ml: 17 boxes; syrup 1,000 ml
	if dh.Status != "draft" || dh.TemplateID == nil || *dh.TemplateID != tpl.ID || len(dh.Lines) != 2 || dh.Lines[0].UnitQty != 17*milli ||
		dh.Lines[1].UnitQty != 1000*milli || dh.DeliverOn == nil || *dh.DeliverOn != "2026-12-21" {
		t.Fatalf("3. the draft %+v", dh)
	}
	if pushes(t, b.owner.ID, "sys.push.kc.order_due") != 1 || usesOf(t, tpl.ID) != 1 {
		t.Fatalf("3. told %d, used %d", pushes(t, b.owner.ID, "sys.push.kc.order_due"), usesOf(t, tpl.ID))
	}
	_, err = a.OrderDueAt(ctx, at(20, 15, 40))
	noErr(t, err)
	if len(drafts()) != 1 || pushes(t, b.owner.ID, "sys.push.kc.order_due") != 1 {
		t.Fatal("4. once a delivery day")
	}
	dues, err := a.OrderDues(ctx, b.branchID, at(20, 15, 40))
	noErr(t, err)
	if len(dues) != 1 || dues[0].DocID != dh.ID || dues[0].Before != "16:00" || dues[0].DeliverOn != "2026-12-21" || dues[0].Supplier != "Dairy Co" {
		t.Fatalf("4. the drafts on 进货 %+v", dues)
	}
	// past 16:00, not sent: the owner told once
	for _, x := range []time.Time{at(20, 16, 5), at(20, 16, 15)} {
		_, err = a.OrderDueAt(ctx, x)
		noErr(t, err)
	}
	if pushes(t, b.owner.ID, "sys.push.kc.order_late") != 1 {
		t.Fatalf("5. told late %d times", pushes(t, b.owner.ID, "sys.push.kc.order_late"))
	}

	// Monday for Tuesday: sent in time, not told late
	_, err = a.OrderDueAt(ctx, at(21, 15, 5))
	noErr(t, err)
	got = drafts()
	if len(got) != 2 || got[1].on != "2026-12-22" || got[1].doc == nil {
		t.Fatalf("6. Tuesday's %+v", got)
	}
	_, err = a.OrderAct(ctx, b.owner, b.branchID, *got[1].doc, "send")
	noErr(t, err)
	_, err = a.OrderDueAt(ctx, at(21, 16, 30))
	noErr(t, err)
	if pushes(t, b.owner.ID, "sys.push.kc.order_late") != 1 {
		t.Fatal("6. a draft sent is not told late")
	}
	if dues, _ := a.OrderDues(ctx, b.branchID, at(21, 16, 30)); len(dues) != 0 {
		t.Fatalf("6. nothing left to send %+v", dues)
	}

	// it delivers on Mondays only: Tuesday is no order day (for Wednesday)
	_, err = a.DB.Exec(ctx, `UPDATE suppliers SET deliver_days=2 WHERE id=$1`, dairy)
	noErr(t, err)
	_, err = a.OrderDueAt(ctx, at(22, 15, 30))
	noErr(t, err)
	if len(drafts()) != 2 {
		t.Fatal("7. no delivery on Wednesday")
	}
	// Sunday for Monday again, everything enough: the day taken, no draft
	// (milk 3,500 + 20,000 in, over 20,000; syrup left blank)
	_, err = a.DB.Exec(ctx, `UPDATE stock_template_lines SET how='blank', unit_qty=NULL WHERE template_id=$1 AND stock_item_id=$2`,
		tpl.ID, b.ids["syrup"])
	noErr(t, err)
	b.receive(t, "milk", 20000, 190000)
	_, err = a.OrderDueAt(ctx, at(27, 15, 30))
	noErr(t, err)
	got = drafts()
	if len(got) != 3 || got[2].on != "2026-12-28" || got[2].doc != nil || pushes(t, b.owner.ID, "sys.push.kc.order_due") != 2 {
		t.Fatalf("8. enough: %+v, told %d", got, pushes(t, b.owner.ID, "sys.push.kc.order_due"))
	}
}
