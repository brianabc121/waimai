package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The second batch of the daily checklists (docs/CHECKLIST_DESIGN.md §7.4,
// §9.2, §6.3, §8.2): a number out of range needs what was done, is retested
// and told to the manager at once; an "abnormal" answer too; an item may be
// skipped for a reason; the manager sends a photo back and it is done again,
// both photos kept; a time not done this once, a day the store is shut; the
// kitchen screen's line; the owner's summary; the templates.

func pushes(t *testing.T, user int64, key string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind='push'
		AND (payload->>'user_id')::bigint=$1 AND (payload->'message'->>'title_key' = $2 OR payload->'message'->>'body_key' = $2)`,
		user, key).Scan(&n))
	return n
}

func markOf(t *testing.T, r *app.CkRun, name string, follow bool) app.CkMark {
	t.Helper()
	for _, m := range r.Marks {
		if m.Name == name && (m.RetestOf != nil || m.RedoOf != nil) == follow {
			return m
		}
	}
	t.Fatalf("no %s (follow-up %v) in %s", name, follow, r.Name)
	return app.CkMark{}
}

func TestChecklistChecks(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='09:00', close_time='22:00' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	bossName := uniq("boss")
	bossID, err := a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: bossName, Password: "password1", DisplayName: "店长", Role: "manager"})
	noErr(t, err)
	boss := userByLogin(t, bossName)
	_, err = a.SetShift(ctx, boss, f.s.branchID, true, "", nil)
	noErr(t, err)

	low, high := 0.0, 5.0
	// the item's own reminder is off: a retest is reminded all the same
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "早上检查", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 60, CloseMin: 120, GraceMin: 10, RemindAt: false, Branches: []int64{f.s.branchID},
		Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{
			{Name: "冷藏柜温度", Method: "number", Unit: "°C", Low: &low, High: &high, Fixes: []string{"调低温度", " ", "已报修", "调低温度"},
				RetestMin: 30, TellBoss: true},
			{Name: "燃气", Method: "okfail", Fixes: []string{"已关阀"}, TellBoss: true},
			{Name: "开烤箱", Method: "tick", Skippable: true, SkipReasons: []string{"今天没用到"}},
			{Name: "门口", Method: "photo", MinPhotos: 1, MaxPhotos: 3}}})
	noErr(t, err)
	if it := c.Items[0]; it.Unit != "°C" || len(it.Fixes) != 2 || it.RetestMin != 30 || !it.TellBoss || c.Items[2].Unit != "" || !c.Items[2].Skippable {
		t.Fatalf("saved: %+v", c.Items)
	}
	// a range upside down is refused
	bad := *c
	bad.ID, bad.Items = 0, []app.ChecklistItem{{Name: "x", Method: "number", Low: &high, High: &low}}
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, bad)
	wantCode(t, err, "VALIDATION")

	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:01"), "早上检查")
	temp, gas, oven, door := r.Marks[0], r.Marks[1], r.Marks[2], r.Marks[3]
	if temp.Unit != "°C" || temp.Low == nil || *temp.High != 5 || len(temp.Fixes) != 2 || !oven.Skippable {
		t.Fatalf("copied into the time: %+v %+v", temp, oven)
	}

	// 09:05 a number: needed; 8.5 °C is out of range and needs what was done
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{}, f.at(t, "09:05"))
	wantCode(t, err, "VALIDATION")
	v := 8.5
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Value: &v}, f.at(t, "09:05"))
	wantCode(t, err, "NEED_FIX")
	nine := 9
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Value: &v, Fix: &nine}, f.at(t, "09:05"))
	wantCode(t, err, "VALIDATION")
	zero := 0
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Value: &v, Fix: &zero}, f.at(t, "09:05"))
	noErr(t, err)
	r = runOf(t, f.mine(t, f.waiter, "09:06"), "早上检查")
	temp = markOf(t, r, "冷藏柜温度", false)
	retest := markOf(t, r, "冷藏柜温度", true)
	if !temp.Abnormal || temp.Fix != "调低温度" || temp.Value == nil || *temp.Value != 8.5 || temp.State != "abnormal" {
		t.Fatalf("abnormal: %+v", temp)
	}
	if retest.RetestOf == nil || *retest.RetestOf != temp.ID || !retest.AtTime.Equal(f.at(t, "09:35")) || !retest.DueAt.Equal(f.at(t, "09:45")) ||
		retest.RetestMin != 0 || r.Abnormal != 1 || r.Unseen != 1 {
		t.Fatalf("retest: %+v run %+v", retest, r)
	}
	// the manager at work hears at once, with the retest's time
	if pushes(t, bossID, "sys.push.ck.abnormal_retest") != 1 || len(alertUsers(t, r.ID, "abnormal")) != 1 {
		t.Fatalf("abnormal told: %d", pushes(t, bossID, "sys.push.ck.abnormal_retest"))
	}
	// 09:35 the retest is reminded although the checklist does not remind items
	_, err = a.RemindChecklistsAt(ctx, f.at(t, "09:35"))
	noErr(t, err)
	if alertsOf(t, r.ID, "at") != 1 {
		t.Fatalf("retest reminded: %d", alertsOf(t, r.ID, "at"))
	}
	// still out of range: told again, retested no more; a written line is what was done
	v2 := 6.0
	_, err = a.DoChecklistMark(ctx, f.waiter, retest.ID, app.CkMarkInput{Value: &v2, Text: "已报修"}, f.at(t, "09:36"))
	noErr(t, err)
	r = runOf(t, f.mine(t, f.waiter, "09:37"), "早上检查")
	if len(r.Marks) != 5 || pushes(t, bossID, "sys.push.ck.abnormal_again") != 1 || r.Abnormal != 2 {
		t.Fatalf("retest abnormal: %d items, %d told", len(r.Marks), pushes(t, bossID, "sys.push.ck.abnormal_again"))
	}

	// "abnormal" needs a line (or a photo); "normal" needs nothing
	no := false
	_, err = a.DoChecklistMark(ctx, f.waiter, gas.ID, app.CkMarkInput{OK: &no}, f.at(t, "09:38"))
	wantCode(t, err, "NEED_FIX")
	_, err = a.DoChecklistMark(ctx, f.waiter, gas.ID, app.CkMarkInput{OK: &no, Text: "有点味道"}, f.at(t, "09:38"))
	noErr(t, err)
	if pushes(t, bossID, "sys.push.ck.abnormal_ok") != 1 {
		t.Fatal("abnormal answer told")
	}

	// the oven was not used: skipped for its reason, taken back, skipped again
	_, err = a.SkipChecklistMark(ctx, f.waiter, door.ID, app.CkSkip{Text: "x"}, f.at(t, "09:39"))
	wantCode(t, err, "VALIDATION")
	_, err = a.SkipChecklistMark(ctx, f.waiter, oven.ID, app.CkSkip{}, f.at(t, "09:39"))
	wantCode(t, err, "VALIDATION")
	_, err = a.SkipChecklistMark(ctx, f.waiter, oven.ID, app.CkSkip{Reason: &zero}, f.at(t, "09:39"))
	noErr(t, err)
	_, err = a.UndoChecklistMark(ctx, f.waiter, oven.ID, f.at(t, "09:40"))
	noErr(t, err)
	_, err = a.SkipChecklistMark(ctx, f.waiter, oven.ID, app.CkSkip{Text: "坏了"}, f.at(t, "09:40"))
	noErr(t, err)

	// the door's photo; then the manager sends it back: it is to be done again in 15 minutes
	_, err = a.AddChecklistPhoto(ctx, f.waiter, door.ID, app.Upload{Data: jpegOf(2000)}, nil, false, f.at(t, "09:41"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.waiter, door.ID, app.CkMarkInput{}, f.at(t, "09:41"))
	noErr(t, err)
	r = runOf(t, f.mine(t, f.waiter, "09:42"), "早上检查")
	if r.Status != "done" {
		t.Fatalf("all done: %+v", r)
	}
	_, err = a.ReviewChecklistMark(ctx, boss, f.s.branchID, door.ID, app.CkReview{Redo: true}, f.at(t, "09:50"))
	wantCode(t, err, "VALIDATION")
	_, err = a.ReviewChecklistMark(ctx, boss, f.s.branchID, oven.ID, app.CkReview{OK: true}, f.at(t, "09:50"))
	wantCode(t, err, "NOT_DONE")
	_, err = a.ReviewChecklistMark(ctx, boss, f.s.branchID, door.ID, app.CkReview{Redo: true, Reason: "没拍全"}, f.at(t, "09:50"))
	noErr(t, err)
	// it cannot be taken back once looked at
	_, err = a.UndoChecklistMark(ctx, f.waiter, door.ID, f.at(t, "09:50"))
	wantCode(t, err, "TOO_LATE_TO_UNDO")
	r = runOf(t, f.mine(t, f.waiter, "09:51"), "早上检查")
	redo := markOf(t, r, "门口", true)
	if r.Status != "open" || markOf(t, r, "门口", false).State != "returned" || redo.Status != "redo" ||
		!redo.DueAt.Equal(f.at(t, "10:05")) || pushes(t, f.waiter.ID, "sys.push.ck.redo") != 1 {
		t.Fatalf("sent back: run %s, %+v", r.Status, redo)
	}
	_, err = a.AddChecklistPhoto(ctx, f.waiter, redo.ID, app.Upload{Data: jpegOf(2100)}, nil, false, f.at(t, "09:55"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.waiter, redo.ID, app.CkMarkInput{}, f.at(t, "09:56"))
	noErr(t, err)
	_, err = a.ReviewChecklistMark(ctx, boss, f.s.branchID, redo.ID, app.CkReview{OK: true}, f.at(t, "09:57"))
	noErr(t, err)
	_, err = a.ReviewChecklistMark(ctx, boss, f.s.branchID, temp.ID, app.CkReview{OK: true, Note: "已叫人修"}, f.at(t, "09:58"))
	noErr(t, err)
	r = runOf(t, f.mine(t, f.waiter, "09:58"), "早上检查")
	if r.Status != "done" || len(markOf(t, r, "门口", false).Photos) != 1 || len(markOf(t, r, "门口", true).Photos) != 1 || r.Unseen != 2 {
		t.Fatalf("done again: %+v unseen %d", r.Status, r.Unseen)
	}
	b, err := a.ChecklistBoard(ctx, f.s.branchID, f.day, f.at(t, "09:58"))
	noErr(t, err)
	if b.Counts.Abnormal != 3 || b.Counts.Unseen != 2 || b.Counts.Skipped != 1 || b.Counts.Total != 6 || b.Counts.Done != 5 {
		t.Fatalf("board: %+v", b.Counts)
	}
	badge, err := a.ChecklistBadge(ctx, f.s.branchID, f.at(t, "09:58"))
	noErr(t, err)
	if badge.Unseen != 2 || badge.Overdue != 0 {
		t.Fatalf("badge: %+v", badge)
	}

	// a time not done this once, and back
	lunch, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "午市前", DaysKind: "daily", Anchor: "fixed",
		StartAt: "11:00", DueMin: 30, CloseMin: 30, GraceMin: 10, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "packing"}},
		Items: []app.ChecklistItem{{Name: "备料", Method: "tick", AtMin: &zero}}})
	noErr(t, err)
	f.plan(t, "10:00")
	lr := runOf(t, f.mine(t, f.cook, "10:00"), "午市前")
	noErr(t, a.SkipChecklistRun(ctx, f.owner, f.s.branchID, lr.ID, "今天包场"))
	if lr = runOf(t, f.mine(t, f.cook, "10:01"), "午市前"); lr.Status != "skipped" || lr.SkipKind != "run" || lr.SkipReason != "今天包场" {
		t.Fatalf("skipped: %+v", lr)
	}
	noErr(t, a.UnskipChecklistRun(ctx, f.owner, f.s.branchID, lr.ID, f.at(t, "10:02")))
	if lr = runOf(t, f.mine(t, f.cook, "10:02"), "午市前"); lr.Status != "open" || lr.Marks[0].Status != "todo" {
		t.Fatalf("back: %+v", lr)
	}

	// the kitchen's line: the packing counter's item at 11:00, soon and then late
	items, err := a.KitchenChecklists(ctx, f.s.branchID, "zh", f.at(t, "11:02"))
	noErr(t, err)
	if len(items) != 1 || items[0].Name != "备料" || items[0].State != "soon" || items[0].Clock != "11:00" {
		t.Fatalf("kitchen at 11:02: %+v", items)
	}
	off := false
	_, err = a.SaveChecklistSettings(ctx, f.owner, f.s.branchID, app.ChecklistSettings{KitchenBar: &off})
	noErr(t, err)
	if items, err = a.KitchenChecklists(ctx, f.s.branchID, "zh", f.at(t, "11:15")); err != nil || len(items) != 0 {
		t.Fatalf("kitchen line off: %+v %v", items, err)
	}
	set, err := a.ChecklistSettings(ctx, f.s.branchID)
	noErr(t, err)
	if *set.KitchenBar || !*set.Summary || set.PhotoDays == 0 {
		t.Fatalf("settings: %+v", set)
	}

	// 13:00 the store is shut for the rest of the day: the 15:00 times are not done, none is made; and open again
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "下午巡查", DaysKind: "daily", Anchor: "fixed",
		StartAt: "15:00", DueMin: 30, CloseMin: 30, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "packing"}},
		Items: []app.ChecklistItem{{Name: "地面", Method: "tick"}}})
	noErr(t, err)
	f.plan(t, "12:59")
	noErr(t, a.SetChecklistDayOff(ctx, f.owner, f.s.branchID, "", "停电", f.at(t, "13:00")))
	f.plan(t, "13:01")
	if pm := runOf(t, f.mine(t, f.cook, "13:01"), "下午巡查"); pm.Status != "skipped" || pm.SkipKind != "day" {
		t.Fatalf("day off: %+v", pm)
	}
	if b, err = a.ChecklistBoard(ctx, f.s.branchID, f.day, f.at(t, "13:01")); err != nil || b.DayOff == nil || b.DayOff.Reason != "停电" {
		t.Fatalf("board's day off: %+v %v", b.DayOff, err)
	}
	noErr(t, a.DropChecklistDayOff(ctx, f.owner, f.s.branchID, f.day, f.at(t, "13:02")))
	if pm := runOf(t, f.mine(t, f.cook, "13:02"), "下午巡查"); pm.Status != "open" || pm.Marks[0].Status != "todo" {
		t.Fatalf("open again: %+v", pm)
	}
	_ = lunch

	// the owner's summary, half an hour after closing (22:00), once
	_, err = a.SummarizeChecklistsAt(ctx, f.at(t, "22:20"))
	noErr(t, err)
	if pushes(t, f.owner.ID, "sys.push.ck.summary") != 0 {
		t.Fatal("summary before its time")
	}
	_, err = a.SummarizeChecklistsAt(ctx, f.at(t, "22:31"))
	noErr(t, err)
	_, err = a.SummarizeChecklistsAt(ctx, f.at(t, "22:40"))
	noErr(t, err)
	if pushes(t, f.owner.ID, "sys.push.ck.summary") != 1 {
		t.Fatalf("summary: %d", pushes(t, f.owner.ID, "sys.push.ck.summary"))
	}
}

// Every template of the platform is a checklist a store can save as it is,
// in either language, open all day or not (§5.5).
func TestChecklistTemplates(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	for _, hours := range [][2]string{{"00:00", "00:00"}, {"10:00", "02:00"}} {
		s := newStore(t, true)
		owner := userByLogin(t, s.ownerName)
		lang := map[bool]string{true: "zh", false: "en"}[hours[0] == "00:00"]
		_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time=$2, close_time=$3, menu_lang=$4 WHERE id=$1`, s.branchID, hours[0], hours[1], lang)
		noErr(t, err)
		list, err := a.ChecklistTemplates(ctx, s.branchID)
		noErr(t, err)
		if len(list) < 15 || !list[0].Fits || list[0].Kind != "food" {
			t.Fatalf("templates: %d, first %+v", len(list), list[0])
		}
		if want := map[string]string{"zh": "开店清单", "en": "Opening checklist"}[lang]; list[0].List.Name != want {
			t.Fatalf("%s: %q", lang, list[0].List.Name)
		}
		for _, tp := range list {
			if _, err := a.SaveChecklist(ctx, owner, s.branchID, tp.List); err != nil {
				t.Fatalf("%s (%s): %v", tp.Key, hours, err)
			}
		}
	}
}
