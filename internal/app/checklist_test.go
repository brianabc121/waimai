package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A day of a store's checklists (docs/CHECKLIST_DESIGN.md §17.5), on a
// Monday in the past so that the real clock never meets it: made ahead,
// not done before the start, done with a photo and a line, taken back,
// one each for the people at work, closed and missed, reminded once.

type ckFixture struct {
	s                   *store
	owner, waiter, cook *app.User
	waiterID, cookID    int64
	loc                 *time.Location
	day                 string
}

func newCkFixture(t *testing.T) *ckFixture {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	f := &ckFixture{s: newStore(t, true), day: "2026-11-02"}
	f.owner = userByLogin(t, f.s.ownerName)
	posts, err := a.SavePostName(ctx, f.owner, f.s.branchID, 0, "服务员")
	noErr(t, err)
	if len(posts) != 1 || posts[0].Name != "服务员" {
		t.Fatalf("other posts: %+v", posts)
	}
	_, err = a.SavePostName(ctx, f.owner, f.s.branchID, 0, " 服务员 ")
	wantCode(t, err, "POST_NAME_TAKEN")
	waiterName, cookName := uniq("waiter"), uniq("cook")
	f.waiterID, err = a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: waiterName, Password: "password1", DisplayName: "小林",
		Role: "staff", Posts: []app.PostInput{{Kind: app.PostCustom, CustomPostID: &posts[0].ID}}})
	noErr(t, err)
	f.cookID, err = a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: cookName, Password: "password1", DisplayName: "老王",
		Role: "staff", Posts: []app.PostInput{{Kind: app.PostPacking}}})
	noErr(t, err)
	f.waiter, f.cook = userByLogin(t, waiterName), userByLogin(t, cookName)
	f.loc, err = time.LoadLocation("Asia/Manila")
	noErr(t, err)
	return f
}

func (f *ckFixture) at(t *testing.T, hhmm string) time.Time {
	t.Helper()
	x, err := time.ParseInLocation("2006-01-02 15:04", f.day+" "+hhmm, f.loc)
	noErr(t, err)
	return x
}

func (f *ckFixture) plan(t *testing.T, hhmm string) {
	t.Helper()
	_, err := testApp.PlanChecklistsAt(context.Background(), f.s.branchID, f.at(t, hhmm))
	noErr(t, err)
}

func (f *ckFixture) mine(t *testing.T, u *app.User, hhmm string) *app.WorkChecklistDay {
	t.Helper()
	d, err := testApp.WorkChecklists(context.Background(), u, f.s.branchID, "zh", f.at(t, hhmm))
	noErr(t, err)
	return d
}

func runOf(t *testing.T, d *app.WorkChecklistDay, name string) *app.CkRun {
	t.Helper()
	for _, r := range d.Runs {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no %s among %d times", name, len(d.Runs))
	return nil
}

func TestChecklistDay(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	ten := 10
	open, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "开店清单", Icon: "🌅", DaysKind: "daily",
		Anchor: "fixed", StartAt: "09:00", DueMin: 30, CloseMin: 120, GraceMin: 10, RemindAt: true, RemindBefore: 10, RemindLate: true,
		EscalateMin: 15, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "开灯", Method: "tick"}, {Name: "门口拍照", Method: "photo", MinPhotos: 1, MaxPhotos: 2},
			{Name: "冷藏柜温度", Method: "text", AtMin: &ten}}})
	noErr(t, err)
	if open.Split != "shared" || len(open.Items) != 3 || !open.Editable {
		t.Fatalf("saved: %+v", open)
	}
	// a store open all day has no opening to count from
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "x", DaysKind: "daily", Anchor: "open", DueMin: 30,
		Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}}, Items: []app.ChecklistItem{{Name: "y", Method: "tick"}}})
	wantCode(t, err, "CHECKLIST_ALL_DAY")
	// the cook cannot write checklists; nor another store's owner put one here
	other := newStore(t, true)
	_, err = a.SaveChecklist(ctx, userByLogin(t, other.ownerName), other.branchID, app.Checklist{Name: "x", DaysKind: "daily",
		Anchor: "fixed", StartAt: "09:00", DueMin: 30, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "y", Method: "tick"}}})
	wantCode(t, err, "CHECKLIST_STORES")

	// 08:00: the shared time is made ahead, and cannot be done yet
	f.plan(t, "08:00")
	d := f.mine(t, f.waiter, "08:00")
	r := runOf(t, d, "开店清单")
	if r.ID == 0 || r.State != "upcoming" || r.Total != 3 || d.Left != 0 {
		t.Fatalf("08:00: %+v left %d", r, d.Left)
	}
	if !r.StartsAt.Equal(f.at(t, "09:00")) || !r.DueAt.Equal(f.at(t, "09:30")) || !r.ClosesAt.Equal(f.at(t, "11:30")) {
		t.Fatalf("times: %v %v %v", r.StartsAt, r.DueAt, r.ClosesAt)
	}
	tick, photo, temp := r.Marks[0], r.Marks[1], r.Marks[2]
	if temp.AtTime == nil || !temp.AtTime.Equal(f.at(t, "09:10")) || !temp.DueAt.Equal(f.at(t, "09:20")) {
		t.Fatalf("the temperature's own time: %+v", temp)
	}
	_, err = a.DoChecklistMark(ctx, f.waiter, tick.ID, app.CkMarkInput{}, f.at(t, "08:59"))
	wantCode(t, err, "NOT_YET")
	// the cook (packing) is not sent it, and does not see it
	if d := f.mine(t, f.cook, "09:01"); len(d.Runs) != 0 || d.Any {
		t.Fatalf("the cook's day: %+v", d)
	}
	_, err = a.DoChecklistMark(ctx, f.cook, tick.ID, app.CkMarkInput{}, f.at(t, "09:01"))
	wantCode(t, err, "NOT_YOURS")

	// 09:05: ticked; the photo item needs its photo first; the line needs a line
	_, err = a.DoChecklistMark(ctx, f.waiter, tick.ID, app.CkMarkInput{}, f.at(t, "09:05"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.waiter, photo.ID, app.CkMarkInput{}, f.at(t, "09:05"))
	wantCode(t, err, "NEED_PHOTOS")
	taken := f.at(t, "09:06")
	_, err = a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: jpegOf(2000)}, &taken, true, f.at(t, "09:06"))
	wantCode(t, err, "VALIDATION") // from the album: not this item
	_, err = a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: []byte("not a jpeg")}, nil, false, f.at(t, "09:06"))
	wantCode(t, err, "VALIDATION")
	p1, err := a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: jpegOf(2000)}, &taken, false, f.at(t, "09:06"))
	noErr(t, err)
	p2, err := a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: jpegOf(2100)}, &taken, false, f.at(t, "09:06"))
	noErr(t, err)
	_, err = a.AddChecklistPhoto(ctx, f.waiter, photo.ID, app.Upload{Data: jpegOf(2200)}, &taken, false, f.at(t, "09:06"))
	wantCode(t, err, "TOO_MANY_PHOTOS")
	noErr(t, a.DeleteChecklistPhoto(ctx, f.waiter, p2))
	runID, err := a.DoChecklistMark(ctx, f.waiter, photo.ID, app.CkMarkInput{}, f.at(t, "09:07"))
	noErr(t, err)
	if runID != r.ID {
		t.Fatalf("run %d, want %d", runID, r.ID)
	}
	// a photo of an item done stays
	wantCode(t, a.DeleteChecklistPhoto(ctx, f.waiter, p1), "NOT_FOUND")
	// the photos: the waiter's and the store's, not the cook's
	if ph, err := a.WorkChecklistPhoto(ctx, f.waiter, p1, false); err != nil || len(ph.Data) != 2000 {
		t.Fatalf("waiter's photo: %d %v", len(ph.Data), err)
	}
	_, err = a.WorkChecklistPhoto(ctx, f.cook, p1, false)
	wantCode(t, err, "NOT_FOUND")
	if ph, err := a.StoreChecklistPhoto(ctx, f.s.branchID, p1, false); err != nil || len(ph.Data) != 2000 {
		t.Fatalf("store's photo: %d %v", len(ph.Data), err)
	}
	_, err = a.StoreChecklistPhoto(ctx, other.branchID, p1, false)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Text: "  "}, f.at(t, "09:12"))
	wantCode(t, err, "VALIDATION")

	// 09:10 the temperature's own time is reminded, once; 09:20 its lateness
	n, err := a.RemindChecklistsAt(ctx, f.at(t, "09:10"))
	noErr(t, err)
	if n < 1 || alertsOf(t, r.ID, "at") != 1 {
		t.Fatalf("09:10 reminders: %d people, %d alerts", n, alertsOf(t, r.ID, "at"))
	}
	_, err = a.RemindChecklistsAt(ctx, f.at(t, "09:11"))
	noErr(t, err)
	if alertsOf(t, r.ID, "at") != 1 {
		t.Fatal("a reminder goes once")
	}
	_, err = a.RemindChecklistsAt(ctx, f.at(t, "09:21"))
	noErr(t, err)
	if alertsOf(t, r.ID, "late") != 1 || alertsOf(t, r.ID, "before") != 1 {
		t.Fatalf("09:21: late %d before %d", alertsOf(t, r.ID, "late"), alertsOf(t, r.ID, "before"))
	}
	// 09:35, fifteen minutes after its due: the owner hears (no manager at work)
	_, err = a.RemindChecklistsAt(ctx, f.at(t, "09:35"))
	noErr(t, err)
	if got := alertUsers(t, r.ID, "escalate"); len(got) != 1 || got[0] != f.owner.ID {
		t.Fatalf("escalated to %v, want the owner %d", got, f.owner.ID)
	}

	// 09:40, late by 20 minutes: done, the time is late; taken back within
	// two minutes, done again
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Text: "3°C"}, f.at(t, "09:40"))
	noErr(t, err)
	d = f.mine(t, f.waiter, "09:40")
	r = runOf(t, d, "开店清单")
	if r.Status != "late" || r.State != "late_done" || r.Done != 3 || r.LateMin != 20 || !r.Marks[2].CanUndo || r.Marks[2].Text != "3°C" {
		t.Fatalf("09:40: %+v %+v", r, r.Marks[2])
	}
	_, err = a.UndoChecklistMark(ctx, f.waiter, temp.ID, f.at(t, "09:43"))
	wantCode(t, err, "TOO_LATE_TO_UNDO")
	_, err = a.UndoChecklistMark(ctx, f.waiter, temp.ID, f.at(t, "09:41"))
	noErr(t, err)
	d = f.mine(t, f.waiter, "09:41")
	if r = runOf(t, d, "开店清单"); r.Status != "open" || r.Done != 2 || d.Left != 1 || d.Late != 1 {
		t.Fatalf("taken back: %+v left %d late %d", r, d.Left, d.Late)
	}
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Text: "4°C"}, f.at(t, "09:42"))
	noErr(t, err)
	// done twice (a second tap) changes nothing
	_, err = a.DoChecklistMark(ctx, f.waiter, temp.ID, app.CkMarkInput{Text: "9°C"}, f.at(t, "09:42"))
	noErr(t, err)

	// "each": the restroom round at 11:00 and 15:00 for the packing counter;
	// the waiter's tick clocked them on, so only people at work get one
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "洗手间巡查", DaysKind: "daily", Split: "each",
		Anchor: "fixed", Times: []string{"15:00", "11:00"}, DueMin: 30, CloseMin: 60, Branches: []int64{f.s.branchID},
		Targets: []app.ChecklistTarget{{Kind: "packing"}}, Items: []app.ChecklistItem{{Name: "地面干燥", Method: "tick"}}})
	noErr(t, err)
	f.plan(t, "11:02")
	d = f.mine(t, f.cook, "11:02")
	if r = runOf(t, d, "洗手间巡查"); r.ID != 0 || len(d.Runs) != 2 {
		t.Fatalf("not at work: %+v (%d times)", r, len(d.Runs))
	}
	_, err = a.SetShift(ctx, f.cook, f.s.branchID, true, "", nil)
	noErr(t, err)
	f.plan(t, "11:03")
	d = f.mine(t, f.cook, "11:03")
	if r = runOf(t, d, "洗手间巡查"); r.ID == 0 || r.UserID == nil || *r.UserID != f.cookID || r.Seq != 1 {
		t.Fatalf("at work: %+v", r)
	}
	// the waiter does not see the cook's own time
	_, err = a.WorkChecklistRun(ctx, f.waiter, r.ID, "zh", f.at(t, "11:04"))
	wantCode(t, err, "NOT_FOUND")
	// 12:31 the 11:00 time closed undone: missed, and can no longer be done
	_, err = a.CloseChecklistsAt(ctx, f.at(t, "12:31"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.cook, r.Marks[0].ID, app.CkMarkInput{}, f.at(t, "12:32"))
	wantCode(t, err, "CLOSED")
	d = f.mine(t, f.cook, "12:32")
	if r = runOf(t, d, "洗手间巡查"); r.Status != "missed" {
		t.Fatalf("12:32: %+v", r)
	}

	// the back office's today
	b, err := a.ChecklistBoard(ctx, f.s.branchID, f.day, f.at(t, "12:32"))
	noErr(t, err)
	if b.Counts.Total != 4 || b.Counts.Done != 3 || b.Counts.Late != 1 || b.Counts.OnTime != 2 || b.Counts.Missed != 1 ||
		b.Counts.Photos != 1 || len(b.Photos) != 1 || b.Photos[0].ID != p1 || len(b.Lists) != 2 {
		t.Fatalf("board: %+v photos %+v", b.Counts, b.Photos)
	}

	// a checklist with records is turned off, not deleted
	wantCode(t, a.DeleteChecklist(ctx, f.owner, f.s.branchID, open.ID), "HAS_RECORDS")
	off, err := a.SetChecklistStatus(ctx, f.owner, f.s.branchID, open.ID, false)
	noErr(t, err)
	if off.Status != "off" || off.OffAt == nil {
		t.Fatalf("off: %+v", off)
	}
}

func alertsOf(t *testing.T, runID int64, kind string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM checklist_alerts WHERE run_id=$1 AND kind=$2`, runID, kind).Scan(&n))
	return n
}

func alertUsers(t *testing.T, runID int64, kind string) []int64 {
	t.Helper()
	var ids []int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT ARRAY(SELECT DISTINCT user_id FROM checklist_alerts
		WHERE run_id=$1 AND kind=$2 ORDER BY 1)`, runID, kind).Scan(&ids))
	return ids
}

// A shared time not started yet follows the checklist when it changes; one
// started keeps its times (§5.6).
func TestChecklistChangeFollows(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	in := app.Checklist{Name: "收店清单", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00", DueMin: 60, CloseMin: 60,
		Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "user", UserID: &f.cookID}},
		Items: []app.ChecklistItem{{Name: "关燃气", Method: "tick"}}}
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, in)
	noErr(t, err)
	f.plan(t, "20:00")
	before := runOf(t, f.mine(t, f.cook, "20:00"), "收店清单")
	if !before.StartsAt.Equal(f.at(t, "21:00")) || len(before.Assignees) != 1 || before.Assignees[0] != f.cookID {
		t.Fatalf("before: %+v", before)
	}
	in.ID, in.StartAt, in.Items = c.ID, "21:30", append(c.Items, app.ChecklistItem{Name: "锁门", Method: "tick"})
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, in)
	noErr(t, err)
	f.plan(t, "20:01")
	after := runOf(t, f.mine(t, f.cook, "20:01"), "收店清单")
	if after.ID == before.ID || !after.StartsAt.Equal(f.at(t, "21:30")) || after.Total != 2 {
		t.Fatalf("after: %+v", after)
	}
	// started: a change leaves it as it is
	in.StartAt = "21:45"
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, in)
	noErr(t, err)
	f.plan(t, "21:35")
	if kept := runOf(t, f.mine(t, f.cook, "21:35"), "收店清单"); kept.ID != after.ID || !kept.StartsAt.Equal(f.at(t, "21:30")) {
		t.Fatalf("kept: %+v", kept)
	}
	// nobody did anything of a new checklist: it can be deleted
	c2, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "试一下", DaysKind: "once", OnceDay: f.day,
		Anchor: "fixed", StartAt: "22:00", DueMin: 30, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "x", Method: "tick"}}})
	noErr(t, err)
	noErr(t, a.DeleteChecklist(ctx, f.owner, f.s.branchID, c2.ID))
	// the other post is renamed on the checklist too; deleting it takes it off the people
	page, err := a.ChecklistPage(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	if len(page.Lists) != 1 || len(page.CustomPosts) != 1 || !page.Manage {
		t.Fatalf("page: %d lists %+v", len(page.Lists), page.CustomPosts)
	}
	posts, err := a.SavePostName(ctx, f.owner, f.s.branchID, page.CustomPosts[0].ID, "前厅")
	noErr(t, err)
	if posts[0].Name != "前厅" || posts[0].People != 1 {
		t.Fatalf("renamed: %+v", posts)
	}
	posts, err = a.DeletePostName(ctx, f.owner, f.s.branchID, posts[0].ID)
	noErr(t, err)
	if len(posts) != 0 {
		t.Fatalf("deleted: %+v", posts)
	}
}

// A checklist written just after midnight is today's: yesterday's time of it,
// though it would still be open till 02:00, is not made.
func TestChecklistNotBeforeWritten(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "全天巡查", DaysKind: "daily", Anchor: "fixed",
		StartAt: "00:00", DueMin: 1439, CloseMin: 120, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "巡一圈", Method: "tick"}}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE checklists SET created_at=$2 WHERE id=$1`, c.ID, f.at(t, "00:05"))
	noErr(t, err)
	f.plan(t, "00:10")
	var days []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(array_agg(to_char(day, 'YYYY-MM-DD') ORDER BY day), '{}') FROM checklist_runs
		WHERE checklist_id=$1`, c.ID).Scan(&days))
	if len(days) != 1 || days[0] != f.day {
		t.Fatalf("times made: %v, want only %s", days, f.day)
	}
	if d := f.mine(t, f.cook, "00:10"); len(d.Runs) != 1 {
		t.Fatalf("the workbench shows %d times", len(d.Runs))
	}
}
