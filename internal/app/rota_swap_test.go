package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The rota's second half (docs/STAFF_REQUEST_DESIGN.md §6.7–§6.9): a swap
// the colleague says yes to and a manager approves, a shift given to someone
// who says no, a shift given up and two people asking for it, a swap within
// the post going through by itself, one nobody answered lapsing; overtime
// as time off and paid; the attendance marked late, early and absent
// against the week sent, and the work summary's leave days.

func mineOn(t *testing.T, my *app.MyRota, day string) app.MyRotaShift {
	t.Helper()
	for _, s := range my.Mine {
		if s.Day == day {
			return s
		}
	}
	t.Fatalf("no shift of mine on %s: %+v", day, my.Mine)
	return app.MyRotaShift{}
}

func steps(r *app.StaffRequest) string {
	var out []string
	for _, s := range r.Steps {
		out = append(out, s.Action)
	}
	return strings.Join(out, ",")
}

func TestRotaSwap(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	mayName := uniq("may")
	mayID, err := a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: mayName, Password: "password1", DisplayName: "阿May", Role: "staff",
		Posts: []app.PostInput{{Kind: app.PostPacking}}})
	noErr(t, err)
	may := userByLogin(t, mayName)

	// 小林 packs Monday to Friday, 阿成 Saturdays; the week is sent
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 6, Who: cheng, Shifts: packDay}))
	mon := f.monday(3)
	day := func(n int) string { return mon.AddDate(0, 0, n).Format("2006-01-02") }
	m := day(0)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	_, err = a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)

	my, err := a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	noErr(t, err)
	monLin := mineOn(t, my, day(0))
	if !my.Swaps || monLin.ID == 0 || monLin.Ask != "" {
		t.Fatalf("小林's week: %+v", my)
	}
	myc, err := a.MyRotaOf(ctx, f.cheng, f.s.branchID, m, "zh", now)
	noErr(t, err)
	satCheng := mineOn(t, myc, day(5))

	// 小林 swaps her Monday for 阿成's Saturday: 阿成 is asked first
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "swap", ShiftID: monLin.ID, WithID: satCheng.ID}}, now)
	noErr(t, err)
	if r.Status != "peer" || !strings.HasPrefix(r.No, "HB-") || r.Swap == nil || r.Swap.PeerName != "阿成" || !r.Swap.SamePost ||
		pushes(t, f.chengID, "sys.push.rq.peer_ask") != 1 || !r.CanWithdraw {
		t.Fatalf("asked: %+v %+v", r, r.Swap)
	}
	// the same shift is not asked about twice
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: monLin.ID}}, now)
	wantCode(t, err, "SWAP_ASKED")
	// a manager does not swap for someone: the rota is theirs to change
	_, err = a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, Kind: "swap", UserID: f.linID,
		Swap: &app.SwapAsk{Mode: "give", ShiftID: monLin.ID}}, now)
	wantCode(t, err, "VALIDATION")
	// the week marks it asked
	my, _ = a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	if mineOn(t, my, day(0)).Ask != "peer" {
		t.Fatalf("marked: %+v", my.Mine)
	}
	// 阿成 has it to answer; nobody decides it before
	mr, err := a.MyRequestsOf(ctx, f.cheng, f.s.branchID, "zh", now)
	noErr(t, err)
	if len(mr.Asks) != 1 || mr.Asks[0].ID != r.ID || !mr.Asks[0].CanAnswer || mr.Todo != 1 {
		t.Fatalf("阿成's asks: %+v", mr)
	}
	look, err := a.RequestOf(ctx, f.cheng, r.ID, "zh", now)
	noErr(t, err)
	if !look.CanAnswer || look.CanDecide {
		t.Fatalf("阿成's look: %+v", look)
	}
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "INVALID_STATE")
	wantCode(t, a.AnswerSwap(ctx, f.mgr, r.ID, true, now), "NOT_FOUND")
	// 阿成 says yes: to the approvers
	noErr(t, a.AnswerSwap(ctx, f.cheng, r.ID, true, now))
	wantCode(t, a.AnswerSwap(ctx, f.cheng, r.ID, true, now), "INVALID_STATE")
	if pushes(t, f.mgr.ID, "sys.push.rq.new") != 1 {
		t.Fatalf("the manager was not told")
	}
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if r.Status != "approved" || steps(r) != "submit,peer_yes,approve" {
		t.Fatalf("approved: %+v %s", r, steps(r))
	}
	w := f.week(t, mon)
	if s := shiftOn(t, w, day(0), 540); s.Who != cheng || s.FromWho != lin || s.Source != "swap" {
		t.Fatalf("Monday: %+v", s)
	}
	if s := shiftOn(t, w, day(5), 540); s.Who != lin || s.FromWho != cheng {
		t.Fatalf("Saturday: %+v", s)
	}
	// the week as sent changed with it: nothing waits to be sent
	if w.Changes != 0 {
		t.Fatalf("unsent: %d %v", w.Changes, w.ChangedCells)
	}
	my, _ = a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	if len(my.Mine) != 5 || mineOn(t, my, day(5)).ID == 0 || pushes(t, f.chengID, "sys.push.ro.given") != 1 {
		t.Fatalf("小林's week after: %+v", my.Mine)
	}

	// 小林 gives her Wednesday to 阿成: he says no
	wedLin := mineOn(t, my, day(2))
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: wedLin.ID, To: f.chengID}}, now)
	noErr(t, err)
	if r.Status != "peer" || r.Swap.ToName != "阿成" {
		t.Fatalf("give: %+v", r.Swap)
	}
	noErr(t, a.AnswerSwap(ctx, f.cheng, r.ID, false, now))
	if r, _ = a.RequestOf(ctx, f.lin, r.ID, "zh", now); r.Status != "rejected" || pushes(t, f.linID, "sys.push.rq.peer_no") != 1 {
		t.Fatalf("said no: %+v", r)
	}
	// her old Monday is 阿成's now: not hers to give
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: monLin.ID}}, now)
	wantCode(t, err, "SHIFT_NOT_YOURS")

	// 小林 gives up Thursday to the post: a manager approves, it is open
	thuLin := mineOn(t, my, day(3))
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: thuLin.ID}}, now)
	noErr(t, err)
	if r.Status != "pending" {
		t.Fatalf("given up: %+v", r)
	}
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	myc, _ = a.MyRotaOf(ctx, f.cheng, f.s.branchID, m, "zh", now)
	if len(myc.Open) != 1 || myc.Open[0].Day != day(3) || myc.Open[0].ID == 0 {
		t.Fatalf("open: %+v", myc.Open)
	}
	// told to the post once: 阿成 and 阿May are free that day
	n, err := a.RotaOpenNoticeAt(ctx, now)
	noErr(t, err)
	if n < 1 || pushes(t, f.chengID, "sys.push.ro.open") != 1 || pushes(t, mayID, "sys.push.ro.open") != 1 || pushes(t, f.linID, "sys.push.ro.open") != 0 {
		t.Fatalf("told: %d", n)
	}
	_, _ = a.RotaOpenNoticeAt(ctx, now)
	if pushes(t, f.chengID, "sys.push.ro.open") != 1 {
		t.Fatalf("told twice")
	}

	// 阿成 and 阿May both ask for it; 阿May gets it, 阿成 is told
	open := myc.Open[0]
	pc, err := a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "swap", Swap: &app.SwapAsk{Mode: "pickup", ShiftID: open.ID}}, now)
	noErr(t, err)
	_, err = a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "swap", Swap: &app.SwapAsk{Mode: "pickup", ShiftID: open.ID}}, now)
	wantCode(t, err, "SWAP_ASKED")
	pm, err := a.NewRequest(ctx, may, app.RequestInput{BranchID: f.s.branchID, Kind: "swap", Swap: &app.SwapAsk{Mode: "pickup", ShiftID: open.ID}}, now)
	noErr(t, err)
	if pc.Status != "pending" || pm.Status != "pending" || !pm.Swap.SamePost {
		t.Fatalf("pickups: %+v %+v", pc, pm)
	}
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, pm.ID, "approve", "", now)
	noErr(t, err)
	pc, _ = a.RequestOf(ctx, f.cheng, pc.ID, "zh", now)
	if pc.Status != "rejected" || steps(pc) != "submit,taken" || pushes(t, f.chengID, "sys.push.rq.taken") != 1 {
		t.Fatalf("taken: %+v %s", pc, steps(pc))
	}
	w = f.week(t, mon)
	if s := shiftOn(t, w, day(3), 540); s.Who != fmt.Sprintf("u%d", mayID) || s.Open || s.Source != "pickup" || w.Changes != 0 {
		t.Fatalf("picked up: %+v (%d unsent)", s, w.Changes)
	}

	// the store lets swaps within a post go by themselves: 小林's Friday for
	// 阿成's Monday, done once he says yes
	st, err := a.RequestSettingsOf(ctx, f.s.branchID)
	noErr(t, err)
	st.Kinds["swap"] = app.RequestKindSetting{On: true, Approver: "none"}
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, *st)
	noErr(t, err)
	st.Kinds["leave"] = app.RequestKindSetting{On: true, Approver: "none"}
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, *st)
	wantCode(t, err, "VALIDATION")
	my, _ = a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	myc, _ = a.MyRotaOf(ctx, f.cheng, f.s.branchID, m, "zh", now)
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "swap", ShiftID: mineOn(t, my, day(4)).ID, WithID: mineOn(t, myc, day(0)).ID}}, now)
	noErr(t, err)
	noErr(t, a.AnswerSwap(ctx, f.cheng, r.ID, true, now))
	r, _ = a.RequestOf(ctx, f.lin, r.ID, "zh", now)
	if r.Status != "approved" || steps(r) != "submit,peer_yes,auto" {
		t.Fatalf("by itself: %+v %s", r, steps(r))
	}
	w = f.week(t, mon)
	if shiftOn(t, w, day(4), 540).Who != cheng || shiftOn(t, w, day(0), 540).Who != lin {
		t.Fatalf("swapped back: %+v", w.Shifts)
	}

	// a swap nobody answers lapses after a day
	my, _ = a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: mineOn(t, my, day(1)).ID, To: mayID}}, now)
	noErr(t, err)
	_, err = a.RotaOpenNoticeAt(ctx, now.Add(25*time.Hour))
	noErr(t, err)
	if r, _ = a.RequestOf(ctx, f.lin, r.ID, "zh", now); r.Status != "expired" || pushes(t, f.linID, "sys.push.rq.expired") != 1 {
		t.Fatalf("lapsed: %+v", r)
	}

	// the shift changed on the rota before the colleague answered
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: mineOn(t, my, day(1)).ID, To: mayID}}, now)
	noErr(t, err)
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: day(1), Who: lin,
		Shifts: []app.RotaSpan{{Start: 600, End: 1020, Post: "packing"}}}))
	if err := a.AnswerSwap(ctx, may, r.ID, true, now); err == nil {
		t.Fatalf("answered a changed shift")
	}
	noErr(t, a.WithdrawRequest(ctx, f.lin, r.ID, now))

	// not to someone on another shift then, nor on leave then
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: day(0), Who: fmt.Sprintf("u%d", mayID),
		Shifts: []app.RotaSpan{{Start: 600, End: 960, Post: "packing"}}}))
	my, _ = a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: mineOn(t, my, day(0)).ID, To: mayID}}, now)
	wantCode(t, err, "SWAP_BUSY")
	_, err = a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, Kind: "leave", UserID: mayID, Body: "回家",
		Leave: &app.LeaveAsk{TypeID: f.typeID(t, "personal"), Unit: "day", From: day(5), To: day(5)}}, now)
	noErr(t, err)
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "give", ShiftID: mineOn(t, my, day(5)).ID, To: mayID}}, now)
	wantCode(t, err, "SWAP_LEAVE")
}

func TestRotaOvertime(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	mon := f.monday(2)
	m := mon.Format("2006-01-02")
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	_, err := a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)

	ask := func(u *app.User, o app.OvertimeAsk) (*app.StaffRequest, error) {
		return a.NewRequest(ctx, u, app.RequestInput{BranchID: f.s.branchID, Kind: "overtime", Body: "盘点", Overtime: &o}, now)
	}
	for _, bad := range []app.OvertimeAsk{
		{Day: m, Start: "17:00", End: "17:10", Pay: "comp"},
		{Day: m, Start: "17:00", End: "19:00", Pay: "cash"},
		{Day: m, Start: "7pm", End: "19:00", Pay: "pay"},
		{Day: f.day(90), Start: "17:00", End: "19:00", Pay: "pay"},
	} {
		_, err := ask(f.lin, bad)
		wantCode(t, err, "VALIDATION")
	}
	// two hours after Monday's shift, as time off
	r, err := ask(f.lin, app.OvertimeAsk{Day: m, Start: "17:00", End: "19:00", Pay: "comp"})
	noErr(t, err)
	if r.Status != "pending" || !strings.HasPrefix(r.No, "JB-") || r.Overtime.Hours != 2 {
		t.Fatalf("asked: %+v %+v", r, r.Overtime)
	}
	before := *f.left(t, f.lin, "comp")
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if l := *f.left(t, f.lin, "comp"); l != before+2 || r.Overtime.ShiftID == nil {
		t.Fatalf("time off: %v → %v, %+v", before, l, r.Overtime)
	}
	w := f.week(t, mon)
	if s := shiftOn(t, w, m, 1020); s.Who != lin || s.End != 1140 || s.Source != "overtime" || w.Changes != 0 {
		t.Fatalf("on the rota: %+v (%d unsent)", s, w.Changes)
	}
	my, _ := a.MyRotaOf(ctx, f.lin, f.s.branchID, m, "zh", now)
	if len(my.Mine) != 6 || my.Hours != 42 {
		t.Fatalf("小林's week: %+v", my)
	}

	// a manager writes down 阿成's night: 22:00 to 02:00, paid (only listed)
	r, err = a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, Kind: "overtime", UserID: f.chengID,
		Overtime: &app.OvertimeAsk{Day: m, Start: "22:00", End: "02:00", Pay: "pay"}}, now)
	noErr(t, err)
	if r.Status != "approved" || r.Overtime.Hours != 4 {
		t.Fatalf("written down: %+v %+v", r, r.Overtime)
	}
	w = f.week(t, mon)
	if s := shiftOn(t, w, m, 1320); s.Who != fmt.Sprintf("u%d", f.chengID) || s.End != 1560 {
		t.Fatalf("the night: %+v", s)
	}

	// overtime within a shift of the rota: approved, nothing added
	tue := mon.AddDate(0, 0, 1).Format("2006-01-02")
	r, err = ask(f.lin, app.OvertimeAsk{Day: tue, Start: "16:00", End: "18:00", Pay: "pay"})
	noErr(t, err)
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if r.Status != "approved" || r.Overtime.ShiftID != nil {
		t.Fatalf("over a shift: %+v %+v", r, r.Overtime)
	}
	if n := len(f.week(t, mon).Shifts); n != len(w.Shifts) {
		t.Fatalf("a shift was added: %d → %d", len(w.Shifts), n)
	}
	// a store without time off in lieu: overtime is paid only
	noErr(t, f.typeOff(t, "comp"))
	_, err = ask(f.lin, app.OvertimeAsk{Day: m, Start: "19:00", End: "20:00", Pay: "comp"})
	wantCode(t, err, "NO_COMP_TYPE")
	_, err = ask(f.lin, app.OvertimeAsk{Day: m, Start: "19:00", End: "20:00", Pay: "pay"})
	noErr(t, err)
}

func TestRotaMarks(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	// last week, as sent
	mon := f.monday(-1)
	day := func(n int) string { return mon.AddDate(0, 0, n).Format("2006-01-02") }
	at := func(n, h, m int) time.Time {
		return mon.AddDate(0, 0, n).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, day(0), "template"))
	_, err := a.PublishRota(ctx, f.owner, f.s.branchID, day(0), now)
	noErr(t, err)

	plans := func() map[string]app.AttendancePlan {
		att, err := a.Attendance(ctx, f.s.branchID, day(0), day(6))
		noErr(t, err)
		out := map[string]app.AttendancePlan{}
		for _, p := range att.Plans {
			if p.UserID == f.linID {
				out[p.Day] = p
			}
		}
		return out
	}
	// nobody clocks in at this store: the shifts show, nothing is marked
	p := plans()
	if len(p) != 5 || p[day(2)].Absent || p[day(0)].Start != 540 {
		t.Fatalf("not clocking: %+v", p)
	}

	clock := func(on, off time.Time) {
		_, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: &on, EndedAt: &off, Reason: "test"}, f.owner)
		noErr(t, err)
	}
	clock(at(0, 9, 12), at(0, 17, 0)) // 12 minutes late
	clock(at(1, 9, 0), at(1, 16, 30)) // half an hour early
	// Wednesday: nothing (absent); Thursday: sick (written down by the owner)
	clock(at(4, 9, 3), at(4, 17, 0)) // within the 5 minutes
	sick := f.typeID(t, "sick")
	_, err = a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, Kind: "leave", UserID: f.linID, Body: "发烧",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: day(3), To: day(3)}}, now)
	noErr(t, err)

	p = plans()
	if p[day(0)].Late != 12 || p[day(0)].Early != 0 || p[day(1)].Early != 30 || p[day(1)].Late != 0 || !p[day(2)].Absent ||
		!p[day(3)].Leave || p[day(3)].Absent || p[day(4)].Late != 0 {
		t.Fatalf("marks: %+v", p)
	}
	rep, err := a.KitchenReport(ctx, f.s.branchID, day(0), day(6), "")
	noErr(t, err)
	var got *app.KitchenPerson
	for i := range rep.People {
		if rep.People[i].ID == f.linID {
			got = &rep.People[i]
		}
	}
	if got == nil || got.Late != 1 || got.Early != 1 || got.Absent != 1 || got.LeaveDays != 1 {
		t.Fatalf("summary: %+v", got)
	}

	// 15 minutes' grace: not late any more
	noErr(t, a.SaveRotaSettings(ctx, f.owner, f.s.branchID, 48, ptr(15)))
	if p = plans(); p[day(0)].Late != 0 || !p[day(2)].Absent {
		t.Fatalf("grace: %+v", p)
	}
}

// typeOff turns a kind of leave off, as the owner on the leave page.
func (f *rqFixture) typeOff(t *testing.T, code string) error {
	t.Helper()
	types, err := testApp.LeaveTypes(context.Background(), f.s.branchID, "zh")
	noErr(t, err)
	for _, x := range types {
		if x.Code == code {
			y := *x
			y.Active = false
			_, err := testApp.SaveLeaveType(context.Background(), f.owner, f.s.branchID, y)
			return err
		}
	}
	t.Fatalf("no leave %s", code)
	return nil
}
