package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// hqDue makes a scheduled hand-down due now and runs the worker's task.
func hqDue(t *testing.T, id int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE hq_publishes SET run_at = now() - interval '1 second' WHERE id=$1`, id)
	noErr(t, err)
	_, err = testApp.RunHQSchedules(context.Background())
	noErr(t, err)
}

func hqRecord(t *testing.T, s *app.HQScope, id int64) app.HQPublishRecord {
	t.Helper()
	r, err := testApp.HQPublishes(context.Background(), s, id)
	noErr(t, err)
	return r[0]
}

// hqOrder places one of the store's copy of a head office good for pickup
// and checks its money (docs/PRICING_CHECK.md §2).
func hqOrder(t *testing.T, c *chain, itemID, want int64, step string) int64 {
	t.Helper()
	ctx := context.Background()
	q, err := testApp.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: itemID, Qty: 1}}},
		"+639170000002")
	noErr(t, err)
	if q.Totals.Subtotal != want || q.Totals.Total != want {
		t.Fatalf("%s: want %d, got %+v", step, want, q.Totals)
	}
	placed, err := testApp.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Bea"})
	noErr(t, err)
	checked(t, step, placed.OrderID)
	return placed.OrderID
}

// TestHQScheduleAndRollback is LS-S1a of docs/PRICING_CHECK.md §4 on a real
// database: a hand-down set for a time changes nothing until it is due and
// then hands down the good as it was when it was set, worked out against the
// stores as they are then (LS1); calling one off; going back to the version
// before (退回上一版), a stopped good included; orders keep their money (LS7).
func TestHQScheduleAndRollback(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	main, t3 := c.branchID, c.b2 // the first store has no plan; the second is at the airport
	_, err := a.SaveSettings(ctx, main, app.SettingsInput{Name: "总店", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{t3}})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	in := app.HQItemInput{CategoryID: cat, Code: "B01", Name: "小炒黄牛肉", Price: 38000, NeedsPrep: true, DineInAvailable: true,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}}
	beef, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
	noErr(t, err)
	first, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	// 总店 380.00; T3 380.00 × 1.15 = 437.00 → 440.00, its own 470.00 within 396.00–484.00
	m, x := hqCopy(t, main, beef), hqCopy(t, t3, beef)
	if m.Price != 38000 || x.Price != 44000 {
		t.Fatalf("handed down: %d %d", m.Price, x.Price)
	}
	p470 := int64(47000)
	_, err = a.SetLocalPrice(ctx, t3, x.ID, app.LocalPriceInput{Price: &p470}, c.staff)
	noErr(t, err)
	before := hqOrder(t, c, m.ID, 38000, "LS-S1a 定时前 1 × 380.00")

	// set for a time: not in the past, not more than 90 days ahead
	past := time.Now().Add(-time.Hour)
	in.Price = 40000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &past})
	wantCode(t, err, "VALIDATION")
	far := time.Now().AddDate(0, 0, 91)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &far})
	wantCode(t, err, "VALIDATION")
	at := time.Now().Add(time.Hour)
	sch, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &at})
	noErr(t, err)
	if sch.Status != "scheduled" || sch.Lines != 2 {
		t.Fatalf("scheduled: %+v", sch)
	}
	// nothing changes before it is due; the stores see what is coming
	if m, x = hqCopy(t, main, beef), hqCopy(t, t3, beef); m.Price != 38000 || x.Price != 47000 || x.HQ.PlanPrice != 44000 {
		t.Fatalf("before it is due: %d %d %d", m.Price, x.Price, x.HQ.PlanPrice)
	}
	hqClean(t)
	menu, err := a.AdminMenu(ctx, main)
	noErr(t, err)
	if len(menu.HQ.Upcoming) != 1 || menu.HQ.Upcoming[0].ItemID != m.ID || *menu.HQ.Upcoming[0].From != 38000 ||
		menu.HQ.Upcoming[0].To != 40000 || !menu.HQ.Upcoming[0].RunAt.Equal(*sch.RunAt) {
		t.Fatalf("总店 sees 380.00 → 400.00 coming: %+v", menu.HQ.Upcoming)
	}
	view, err := a.HQItems(ctx, boss)
	noErr(t, err)
	if len(view.Scheduled) != 1 || view.Scheduled[0].ID != sch.ID || len(view.Scheduled[0].ItemIDs) != 1 {
		t.Fatalf("the goods page shows it: %+v", view.Scheduled)
	}
	rec := hqRecord(t, boss, sch.ID)
	if rec.Status != "scheduled" || rec.Plan == nil || lineOf(rec.Plan, main).Price != 40000 || lineOf(rec.Plan, t3).LocalNext != "keep" {
		t.Fatalf("the record of a scheduled one: %+v", rec)
	}
	// the head office goes on writing: 420.00, a draft; the time set hands down 400.00
	in.Price = 42000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	if n, err := a.RunHQSchedules(ctx); err != nil || n != 0 {
		t.Fatalf("not due yet: %d %v", n, err)
	}
	hqDue(t, sch.ID)
	// 总店 400.00; T3 plan 400.00 × 1.15 = 460.00, range 414.00–506.00, its own 470.00 stays
	m, x = hqCopy(t, main, beef), hqCopy(t, t3, beef)
	if m.Price != 40000 || x.Price != 47000 || x.HQ.PlanPrice != 46000 {
		t.Fatalf("handed down at its time: %d %d %d", m.Price, x.Price, x.HQ.PlanPrice)
	}
	hqClean(t)
	if r := hqRecord(t, boss, sch.ID); r.Status != "done" || r.DoneAt == nil || r.Lines != 2 || len(r.Detail) != 2 || !r.CanGoBack {
		t.Fatalf("done: %+v", r)
	}
	if menu, err = a.AdminMenu(ctx, main); err != nil || len(menu.HQ.Upcoming) != 0 {
		t.Fatalf("nothing more coming: %+v %v", menu.HQ, err)
	}
	after := hqOrder(t, c, m.ID, 40000, "LS-S1a 定时以后 1 × 400.00")
	checked(t, "LS-S1a 定时前的单不变", before)
	// the page still has 420.00 to hand down
	if view, err = a.HQItems(ctx, boss); err != nil || view.Pending != 1 || len(view.Scheduled) != 0 {
		t.Fatalf("420.00 still to hand down: %+v %v", view, err)
	}

	// called off before its time
	at2 := time.Now().Add(2 * time.Hour)
	sch2, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &at2})
	noErr(t, err)
	noErr(t, a.HQCancelPublish(ctx, boss, c.boss, sch2.ID))
	wantCode(t, a.HQCancelPublish(ctx, boss, c.boss, sch2.ID), "NOT_SCHEDULED")
	hqDue(t, sch2.ID)
	if r := hqRecord(t, boss, sch2.ID); r.Status != "cancelled" || hqCopy(t, main, beef).Price != 40000 {
		t.Fatalf("called off: %+v", r)
	}

	// going back to the version before the scheduled one: 380.00, the 420.00 draft gone
	// too. The preview changes nothing.
	rp, err := a.HQRollbackPreview(ctx, boss, c.boss, sch.ID, nil)
	noErr(t, err)
	if len(rp.Back) != 1 || rp.Back[0].Price != 42000 || rp.Back[0].Back != 38000 || len(rp.Skipped) != 0 ||
		lineOf(&rp.HQPublishPlan, main).Price != 38000 || lineOf(&rp.HQPublishPlan, t3).PlanPrice != 44000 ||
		lineOf(&rp.HQPublishPlan, t3).Price != 47000 {
		t.Fatalf("going back, the preview: %+v", rp)
	}
	if view, err = a.HQItems(ctx, boss); err != nil || view.Items[0].Price != 42000 {
		t.Fatalf("the preview changes nothing: %v", err)
	}
	key := uniq("back")
	back, err := a.HQRollback(ctx, boss, c.boss, key, sch.ID, nil)
	noErr(t, err)
	again, err := a.HQRollback(ctx, boss, c.boss, key, sch.ID, nil)
	noErr(t, err)
	if back.ID != again.ID || back.Lines != 2 {
		t.Fatalf("gone back once: %+v %+v", back, again)
	}
	m, x = hqCopy(t, main, beef), hqCopy(t, t3, beef)
	if m.Price != 38000 || x.Price != 47000 || x.HQ.PlanPrice != 44000 {
		t.Fatalf("back to 380.00: %d %d %d", m.Price, x.Price, x.HQ.PlanPrice)
	}
	if view, err = a.HQItems(ctx, boss); err != nil || view.Items[0].Price != 38000 || view.Pending != 0 {
		t.Fatalf("the head office's good is the version before: %+v %v", view.Items, err)
	}
	if r := hqRecord(t, boss, back.ID); r.RollbackOf == nil || *r.RollbackOf != sch.ID {
		t.Fatalf("the record says what it went back on: %+v", r)
	}
	hqClean(t)
	hqOrder(t, c, m.ID, 38000, "LS-S1a 退回以后 1 × 380.00")
	checked(t, "LS-S1a 退回后旧单不变", after)

	// the first hand-down has no version before
	rp, err = a.HQRollbackPreview(ctx, boss, c.boss, first.ID, nil)
	noErr(t, err)
	if len(rp.Back) != 0 || len(rp.Skipped) != 1 || rp.Skipped[0].Why != "new" {
		t.Fatalf("nothing before the first: %+v", rp)
	}
	_, err = a.HQRollback(ctx, boss, c.boss, uniq("back"), first.ID, nil)
	wantCode(t, err, "NOTHING_TO_PUBLISH")
	if r := hqRecord(t, boss, first.ID); r.CanGoBack {
		t.Fatal("the first cannot be gone back on")
	}

	// stopped at a time: off sale then; going back puts it on sale again
	noErr(t, a.HQArchiveItem(ctx, boss, c.boss, beef))
	at3 := time.Now().Add(time.Hour)
	off, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &at3})
	noErr(t, err)
	if hqCopy(t, main, beef) == nil {
		t.Fatal("still on sale before its time")
	}
	hqDue(t, off.ID)
	if hqCopy(t, main, beef) != nil || hqCopy(t, t3, beef) != nil {
		t.Fatal("off sale at its time")
	}
	_, err = a.HQRollback(ctx, boss, c.boss, uniq("back"), off.ID, nil)
	noErr(t, err)
	m, x = hqCopy(t, main, beef), hqCopy(t, t3, beef)
	if m == nil || x == nil || m.Price != 38000 || x.Price != 47000 || !m.Published {
		t.Fatalf("back on sale, T3's own price kept: %+v %+v", m, x)
	}
	hqClean(t)
	hqOrder(t, c, m.ID, 38000, "LS-S1a 停用退回以后 1 × 380.00")
	_, err = a.HQRollback(ctx, boss, c.boss, uniq("back"), sch2.ID, nil)
	wantCode(t, err, "NOT_DONE")

	// one handed down after another was set stands: the one set leaves that good
	// out when it is due, and says so
	in.Price = 39000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	at4 := time.Now().Add(time.Hour)
	old, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &at4})
	noErr(t, err)
	in.Price, in.Name = 41000, "小炒黄牛肉（新）"
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	now, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	if r := hqRecord(t, boss, old.ID); len(r.Skipped) != 1 || r.Skipped[0].Why != "newer" || len(r.Plan.Lines) != 0 {
		t.Fatalf("the one set would leave it out now: %+v", r)
	}
	if menu, err = a.AdminMenu(ctx, main); err != nil || len(menu.HQ.Upcoming) != 0 {
		t.Fatalf("nothing coming at the store: %+v %v", menu.HQ, err)
	}
	hqDue(t, old.ID)
	// 总店 410.00; T3 plan 410.00 × 1.15 = 471.50 → 475.00, range 427.50–522.50, its own 470.00 stays
	m, x = hqCopy(t, main, beef), hqCopy(t, t3, beef)
	if m.Name != "小炒黄牛肉（新）" || m.Price != 41000 || x.Price != 47000 || x.HQ.PlanPrice != 47500 {
		t.Fatalf("the later one stands: %s %d %d %d", m.Name, m.Price, x.Price, x.HQ.PlanPrice)
	}
	if r := hqRecord(t, boss, old.ID); r.Status != "done" || r.Lines != 0 || len(r.Skipped) != 1 || len(r.Names) != 0 || r.CanGoBack {
		t.Fatalf("done, leaving it out: %+v", r)
	}
	hqClean(t)
	// going back on the one handed down now takes the version done before it in time: 380.00
	_, err = a.HQRollback(ctx, boss, c.boss, uniq("back"), now.ID, nil)
	noErr(t, err)
	if m = hqCopy(t, main, beef); m.Name != "小炒黄牛肉" || m.Price != 38000 {
		t.Fatalf("back to the version before in time: %s %d", m.Name, m.Price)
	}
	hqClean(t)

	// one that cannot go down is tried again 5 minutes later, three times; then it
	// is failed, the stores unchanged, and whoever set it is told
	in.Price = 42000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	at5 := time.Now().Add(time.Hour)
	bad, err := a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, At: &at5})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE hq_publishes SET overrides='"broken"' WHERE id=$1`, bad.ID)
	noErr(t, err)
	for try := 1; try <= 3; try++ {
		hqDue(t, bad.ID)
		r := hqRecord(t, boss, bad.ID)
		if want := map[bool]string{true: "failed", false: "scheduled"}[try == 3]; r.Status != want || r.Note == "" {
			t.Fatalf("try %d: %s %q", try, r.Status, r.Note)
		}
		if try < 3 && r.RunAt.Before(time.Now().Add(4*time.Minute)) {
			t.Fatalf("try %d: again at %v", try, r.RunAt)
		}
	}
	if pushes(t, c.boss.ID, "sys.push.ls.publish_failed") != 1 || hqCopy(t, main, beef).Price != 38000 {
		t.Fatal("told once, the stores unchanged")
	}
	hqClean(t)
}
