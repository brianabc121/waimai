package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, the ninth batch, the daily checklists (B18): saved from a
// store it is not for; a reference photo of a store taken off; the clock
// changed in the day; tomorrow's time that starts tonight; an "each"
// checklist off; one's own time not hidden by yesterday's; not this time
// then sent back; a checklist all missed is not deleted; a retest taken
// back; on before off; a person switched off.

// ckAtDay is a time of another day of the fixture's store.
func (f *ckFixture) atDay(t *testing.T, day, hhmm string) time.Time {
	t.Helper()
	x, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hhmm, f.loc)
	noErr(t, err)
	return x
}

// ckSecond opens another store of the fixture's merchant; the owner is
// logged in again to have it.
func ckSecond(t *testing.T, f *ckFixture) int64 {
	t.Helper()
	a, ctx := testApp, context.Background()
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.s.branchID).Scan(&mid))
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "二店", Slug: uniq("b")})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', timezone='Asia/Manila' WHERE id=$1`, b2)
	noErr(t, err)
	f.owner = userByLogin(t, f.s.ownerName)
	return b2
}

func ckRuns(d *app.WorkChecklistDay, name string) []*app.CkRun {
	var out []*app.CkRun
	for _, r := range d.Runs {
		if r.Name == name {
			out = append(out, r)
		}
	}
	return out
}

// B18-1, B18-2: saved from the first store for the second only, it is
// saved and said so; a reference photo uploaded at the first store stays
// when the first store is taken off.
func TestReview5b80f72B9ChecklistSavedElsewhere(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	b2 := ckSecond(t, f)
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "二店开店", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 30, Branches: []int64{b2}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "开灯", Method: "tick"}}})
	noErr(t, err)
	if c.ID == 0 || len(c.Branches) != 1 || c.Branches[0] != b2 {
		t.Fatalf("saved for the second store: %+v", c)
	}
}

func TestReview5b80f72B9ChecklistRefKept(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	b2 := ckSecond(t, f)
	ref, err := a.AddChecklistRef(ctx, f.owner, f.s.branchID, app.Upload{Data: jpegOf(2000)})
	noErr(t, err)
	both, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "门口", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 30, Branches: []int64{f.s.branchID, b2}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "门口拍照", Method: "photo", MinPhotos: 1, MaxPhotos: 2, Refs: []int64{ref}}}})
	noErr(t, err)
	in := *both
	in.Branches = []int64{b2}
	in.Items[0].Refs = []int64{ref}
	got, err := a.SaveChecklist(ctx, f.owner, b2, in)
	noErr(t, err)
	if len(got.Items) != 1 || len(got.Items[0].Refs) != 1 || got.Items[0].Refs[0] != ref || len(got.Branches) != 1 {
		t.Fatalf("the reference photo kept: %+v", got.Items)
	}
}

// B18-3: the clock changed at 10:00 from 09:00 and 15:00 to 12:00 and
// 15:00: the 12:00 time is made; 08:00 added does not make 09:00 twice.
func TestReview5b80f72B9ChecklistClockMoved(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	base := app.Checklist{Name: "巡店", DaysKind: "daily", Anchor: "fixed", Times: []string{"09:00", "15:00"}, DueMin: 30, CloseMin: 180,
		Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "看一圈", Method: "tick"}}}
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, base)
	noErr(t, err)
	f.plan(t, "08:00")
	in := *c
	in.Times = []string{"12:00", "15:00"}
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, in)
	noErr(t, err)
	f.plan(t, "10:00")
	f.plan(t, "10:01")
	starts := map[string]int{}
	for _, r := range ckRuns(f.mine(t, f.waiter, "10:01"), "巡店") {
		if r.ID != 0 {
			starts[r.StartsAt.In(f.loc).Format("15:04")]++
		}
	}
	if starts["09:00"] != 1 || starts["12:00"] != 1 || starts["15:00"] != 1 || len(starts) != 3 {
		t.Fatalf("the times of the day: %v", starts)
	}
}

func TestReview5b80f72B9ChecklistClockAdded(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	base := app.Checklist{Name: "试吃", DaysKind: "daily", Anchor: "fixed", Times: []string{"09:00"}, DueMin: 30, CloseMin: 180,
		Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "看一圈", Method: "tick"}}}
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, base)
	noErr(t, err)
	f.plan(t, "08:30")
	in := *c
	in.Times = []string{"08:00", "09:00"}
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, in)
	noErr(t, err)
	f.plan(t, "10:00")
	f.plan(t, "10:01")
	starts := map[string]int{}
	for _, r := range ckRuns(f.mine(t, f.waiter, "10:01"), "试吃") {
		if r.ID != 0 {
			starts[r.StartsAt.In(f.loc).Format("15:04")]++
		}
	}
	// 08:00's time closed when 09:00's began: not made
	if starts["09:00"] != 1 || len(starts) != 1 {
		t.Fatalf("09:00 once: %v", starts)
	}
}

// B18-4: open at 05:00, the checklist six hours before: the 2nd's time
// starts at 23:00 on the 1st, and is made and shown before then.
func TestReview5b80f72B9ChecklistTonight(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='05:00', close_time='22:00' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "备料", DaysKind: "daily", Anchor: "open", Offset: -360,
		DueMin: 60, CloseMin: 120, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "泡豆", Method: "tick"}}})
	noErr(t, err)
	_, err = a.PlanChecklistsAt(ctx, f.s.branchID, f.atDay(t, "2026-11-01", "22:30"))
	noErr(t, err)
	d, err := a.WorkChecklists(ctx, f.waiter, f.s.branchID, "zh", f.atDay(t, "2026-11-01", "23:05"))
	noErr(t, err)
	var tonight *app.CkRun
	for _, r := range ckRuns(d, "备料") {
		if r.Day == "2026-11-02" {
			tonight = r
		}
	}
	if tonight == nil || tonight.ID == 0 || !tonight.StartsAt.Equal(f.atDay(t, "2026-11-01", "23:00")) || d.Left != 1 {
		t.Fatalf("the 2nd's time that starts tonight: %+v (left %d)", tonight, d.Left)
	}
}

// B18-5, B18-6: an "each" checklist switched off shows no time to come;
// one's own time today shows while yesterday's is still open.
func TestReview5b80f72B9ChecklistEachOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	round, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "出发前", DaysKind: "daily", Split: "each",
		Anchor: "fixed", Times: []string{"15:00"}, DueMin: 30, CloseMin: 60, Branches: []int64{f.s.branchID},
		Targets: []app.ChecklistTarget{{Kind: "packing"}}, Items: []app.ChecklistItem{{Name: "看车", Method: "tick"}}})
	noErr(t, err)
	if n := len(ckRuns(f.mine(t, f.cook, "14:00"), "出发前")); n != 1 {
		t.Fatalf("on: %d to come", n)
	}
	_, err = a.SetChecklistStatus(ctx, f.owner, f.s.branchID, round.ID, false)
	noErr(t, err)
	if n := len(ckRuns(f.mine(t, f.cook, "14:00"), "出发前")); n != 0 {
		t.Fatalf("switched off: %d to come", n)
	}
}

func TestReview5b80f72B9ChecklistEachYesterday(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	// closing at 23:00 for two hours: yesterday's still open at 00:10
	_, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "收店", DaysKind: "daily", Split: "each",
		Anchor: "fixed", Times: []string{"23:00"}, DueMin: 30, CloseMin: 120, Branches: []int64{f.s.branchID},
		Targets: []app.ChecklistTarget{{Kind: "packing"}}, Items: []app.ChecklistItem{{Name: "关火", Method: "tick"}}})
	noErr(t, err)
	_, err = a.SetShift(ctx, f.cook, f.s.branchID, true, "", nil)
	noErr(t, err)
	_, err = a.PlanChecklistsAt(ctx, f.s.branchID, f.atDay(t, "2026-11-01", "23:05"))
	noErr(t, err)
	d := f.mine(t, f.cook, "00:10")
	var yesterday, today bool
	for _, r := range ckRuns(d, "收店") {
		yesterday = yesterday || (r.Day == "2026-11-01" && r.ID != 0)
		today = today || (r.Day == "2026-11-02" && r.StartsAt.Equal(f.at(t, "23:00")))
	}
	if !yesterday || !today {
		t.Fatalf("yesterday's open %v, today's to come %v", yesterday, today)
	}
}

// B18-11, B18-8, B18-9: a retest taken back leaves the closing as it was;
// an item of a time marked "not this time" is not sent back; a checklist
// all missed keeps its records.
func TestReview5b80f72B9ChecklistRetestTakenBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	high := 8.0
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "冷柜", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 30, CloseMin: 120, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "开灯", Method: "tick"}, {Name: "温度", Method: "number", Unit: "°C", High: &high,
			Fixes: []string{"调低"}, RetestMin: 240}}})
	noErr(t, err)
	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:05"), "冷柜")
	if !r.ClosesAt.Equal(f.at(t, "11:30")) {
		t.Fatalf("closes %v", r.ClosesAt)
	}
	v, fix := 12.0, 0
	_, err = a.DoChecklistMark(ctx, f.waiter, r.Marks[1].ID, app.CkMarkInput{Value: &v, Fix: &fix}, f.at(t, "09:06"))
	noErr(t, err)
	if r, _ = a.WorkChecklistRun(ctx, f.waiter, r.ID, "zh", f.at(t, "09:06")); !r.ClosesAt.After(f.at(t, "11:30")) {
		t.Fatalf("the retest puts the closing off: %v", r.ClosesAt)
	}
	_, err = a.UndoChecklistMark(ctx, f.waiter, r.Marks[1].ID, f.at(t, "09:07"))
	noErr(t, err)
	if r, _ = a.WorkChecklistRun(ctx, f.waiter, r.ID, "zh", f.at(t, "09:07")); !r.ClosesAt.Equal(f.at(t, "11:30")) {
		t.Fatalf("taken back, the closing back: %v", r.ClosesAt)
	}
	_ = c
}

func TestReview5b80f72B9ChecklistSkippedNotSentBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	_, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "冷柜", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 30, CloseMin: 120, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "开灯", Method: "tick"}, {Name: "擦台", Method: "tick"}}})
	noErr(t, err)
	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:05"), "冷柜")

	// done one, the time marked not this time: nothing sent back
	_, err = a.DoChecklistMark(ctx, f.waiter, r.Marks[0].ID, app.CkMarkInput{}, f.at(t, "09:08"))
	noErr(t, err)
	noErr(t, a.SkipChecklistRun(ctx, f.owner, f.s.branchID, r.ID, "停电"))
	_, err = a.ReviewChecklistMark(ctx, f.owner, f.s.branchID, r.Marks[0].ID, app.CkReview{Redo: true, Reason: "没开全"}, f.at(t, "09:20"))
	wantCode(t, err, "RUN_SKIPPED")
}

func TestReview5b80f72B9ChecklistAllMissedKept(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	// a checklist nobody ever did: missed, and kept
	missed, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "倒垃圾", DaysKind: "daily", Anchor: "fixed",
		StartAt: "10:00", DueMin: 30, CloseMin: 60, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "倒", Method: "tick"}}})
	noErr(t, err)
	f.plan(t, "09:30")
	_, err = a.CloseChecklistsAt(ctx, f.at(t, "11:31"))
	noErr(t, err)
	wantCode(t, a.DeleteChecklist(ctx, f.owner, f.s.branchID, missed.ID), "HAS_RECORDS")
}

// B18-16, B18-17: the checklists in use come first; a person switched off
// is not one to send a checklist to.
func TestReview5b80f72B9ChecklistOnFirst(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	mk := func(name string) *app.Checklist {
		c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: name, DaysKind: "daily", Anchor: "fixed",
			StartAt: "09:00", DueMin: 30, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
			Items: []app.ChecklistItem{{Name: "做", Method: "tick"}}})
		noErr(t, err)
		return c
	}
	old, inUse := mk("旧的"), mk("在用")
	_, err := a.SetChecklistStatus(ctx, f.owner, f.s.branchID, old.ID, false)
	noErr(t, err)
	page, err := a.ChecklistPage(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	if len(page.Lists) != 2 || page.Lists[0].ID != inUse.ID || page.Lists[1].ID != old.ID {
		t.Fatalf("on before off: %d first of %d", page.Lists[0].ID, len(page.Lists))
	}
}

func TestReview5b80f72B9ChecklistPersonOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	_, err := a.DB.Exec(ctx, `UPDATE users SET active=false WHERE id=$1`, f.cookID)
	noErr(t, err)
	cook := f.cookID
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "给老王", DaysKind: "daily", Anchor: "fixed",
		StartAt: "09:00", DueMin: 30, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "user", UserID: &cook}},
		Items: []app.ChecklistItem{{Name: "做", Method: "tick"}}})
	wantCode(t, err, "VALIDATION")
}
