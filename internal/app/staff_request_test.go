package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Staff requests, the first batch (docs/STAFF_REQUEST_DESIGN.md §17.5):
// leave asked, approved by a manager, taken off the balance and given back
// when called off; who may decide what; days without leave; a missed
// clocking put into the attendance; leave reaching the checklists, the
// attendance and the service bookings.

type rqFixture struct {
	s                      *store
	owner, mgr, lin, cheng *app.User
	linID, chengID         int64
	loc                    *time.Location
}

func newRqFixture(t *testing.T) *rqFixture {
	t.Helper()
	ctx, a := context.Background(), need(t)
	f := &rqFixture{s: newStore(t, true)}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', timezone='Asia/Manila' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	f.loc, _ = time.LoadLocation("Asia/Manila")
	f.owner = userByLogin(t, f.s.ownerName)
	mgrName, linName, chengName := uniq("mgr"), uniq("lin"), uniq("cheng")
	_, err = a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: mgrName, Password: "password1", DisplayName: "老王", Role: "manager"})
	noErr(t, err)
	f.linID, err = a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: linName, Password: "password1", DisplayName: "小林", Role: "staff",
		Posts: []app.PostInput{{Kind: app.PostPacking}}})
	noErr(t, err)
	f.chengID, err = a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: chengName, Password: "password1", DisplayName: "阿成", Role: "staff"})
	noErr(t, err)
	// 小林 has worked here two years; 阿成 started this month
	hired := time.Now().In(f.loc).AddDate(-2, 0, 0).Format("2006-01-02")
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.linID, app.StaffPatch{HiredOn: &hired}, f.owner))
	f.mgr, f.lin, f.cheng = userByLogin(t, mgrName), userByLogin(t, linName), userByLogin(t, chengName)
	return f
}

// day is the store's day n days from today.
func (f *rqFixture) day(n int) string {
	return time.Now().In(f.loc).AddDate(0, 0, n).Format("2006-01-02")
}

func (f *rqFixture) typeID(t *testing.T, code string) int64 {
	t.Helper()
	types, err := testApp.LeaveTypes(context.Background(), f.s.branchID, "zh")
	noErr(t, err)
	for _, x := range types {
		if x.Code == code {
			return x.ID
		}
	}
	t.Fatalf("no leave %s", code)
	return 0
}

func (f *rqFixture) left(t *testing.T, u *app.User, code string) *float64 {
	t.Helper()
	bal, err := testApp.MyLeaveBalance(context.Background(), u, f.s.branchID, "zh", time.Now())
	noErr(t, err)
	for _, b := range bal {
		if b.Type.Code == code {
			return b.Left
		}
	}
	t.Fatalf("no balance %s", code)
	return nil
}

func TestStaffRequestLeave(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	annual, sick := f.typeID(t, "annual"), f.typeID(t, "sick")
	// the Philippines' kinds: SIL 5 days after 12 months, maternity 105
	types, err := a.LeaveTypes(ctx, f.s.branchID, "zh")
	noErr(t, err)
	if len(types) != 7 || types[0].Code != "annual" || *types[0].Yearly != 5 || types[0].AfterMonths != 12 || types[4].Code != "maternity" {
		t.Fatalf("defaults: %+v", types[0])
	}

	// the yearly grant: 小林 is due, 阿成 is not yet; once only
	n, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	if n < 1 {
		t.Fatalf("granted %d", n)
	}
	again, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	if again != 0 {
		t.Fatalf("granted again: %d", again)
	}
	if l := f.left(t, f.lin, "annual"); l == nil || *l != 5 {
		t.Fatalf("小林 has %v", l)
	}
	if l := f.left(t, f.cheng, "annual"); l == nil || *l != 0 {
		t.Fatalf("阿成 has %v", l)
	}

	// 小林 asks two days, ten days ahead
	from, to := f.day(10), f.day(11)
	prev, err := a.LeavePreview(ctx, f.lin, f.s.branchID, app.LeaveAsk{TypeID: annual, Unit: "day", From: from, To: to}, "zh", now)
	noErr(t, err)
	if prev.Amount != 2 || *prev.Look.Left != 5 || *prev.Look.LeftAfter != 3 || prev.Look.NoticeShort || prev.Look.Ahead != 10 {
		t.Fatalf("preview: %+v %+v", prev, prev.Look)
	}
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave", Body: "表姐结婚",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: from, To: to, CoverID: &f.chengID}}, now)
	noErr(t, err)
	if r.Status != "pending" || r.No != "QJ-0001" || r.Leave.Amount != 2 || r.Leave.CoverName != "阿成" || !r.CanWithdraw || r.CanDecide {
		t.Fatalf("asked: %+v", r)
	}
	// the same days again overlap
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "half", From: to, Half: "am"}}, now)
	wantCode(t, err, "LEAVE_OVERLAP")

	// who sees and decides it: the manager and the owner, not 阿成, not 小林
	_, err = a.RequestBoxOf(ctx, f.cheng, f.s.branchID, app.RequestQuery{}, "zh", now)
	wantCode(t, err, "FORBIDDEN")
	box, err := a.RequestBoxOf(ctx, f.mgr, f.s.branchID, app.RequestQuery{}, "zh", now)
	noErr(t, err)
	if box.Todo != 1 || box.Counts["leave"] != 1 || len(box.Items) != 1 || !box.Items[0].CanDecide {
		t.Fatalf("the manager's box: %+v", box)
	}
	_, err = a.RequestOf(ctx, f.cheng, r.ID, "zh", now)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.DecideRequest(ctx, f.lin, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "OWN_REQUEST")
	look, err := a.RequestOf(ctx, f.mgr, r.ID, "zh", now)
	noErr(t, err)
	if look.Leave.Look.Recent != 0 || look.Leave.Look.Over != 0 || len(look.Steps) != 1 || look.Steps[0].Action != "submit" {
		t.Fatalf("the manager's look: %+v %+v", look.Leave.Look, look.Steps)
	}

	// approved: two days off the balance; the owner's box is empty again
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "玩得开心", now)
	noErr(t, err)
	if r.Status != "approved" || r.Leave.Status != "approved" || r.DecidedBy != "老王" {
		t.Fatalf("approved: %+v", r)
	}
	if l := f.left(t, f.lin, "annual"); *l != 3 {
		t.Fatalf("left after: %v", *l)
	}
	if n, err := a.RequestBadge(ctx, f.owner, f.s.branchID); err != nil || n != 0 {
		t.Fatalf("owner's badge %d %v", n, err)
	}
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "INVALID_STATE")

	// 小林 asks to call it off before it starts; the manager does: days back
	noErr(t, a.AskRevoke(ctx, f.lin, r.ID, "", "不去了", now))
	if n, _ := a.RequestBadge(ctx, f.mgr, f.s.branchID); n != 1 {
		t.Fatalf("revoke waits: %d", n)
	}
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "revoke", "", now)
	noErr(t, err)
	if r.Status != "revoked" || r.Leave.Status != "revoked" {
		t.Fatalf("revoked: %+v", r)
	}
	if l := f.left(t, f.lin, "annual"); *l != 5 {
		t.Fatalf("given back: %v", *l)
	}

	// more than is left may be asked: marked, not refused (Q6); returned
	// for more, sent again, withdrawn
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.day(1), To: f.day(6)}}, now)
	noErr(t, err)
	if r.No != "QJ-0002" || r.Leave.Look.Over != 1 || !r.Leave.Look.NoticeShort {
		t.Fatalf("six days: %+v %+v", r, r.Leave.Look)
	}
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "return", "", now)
	wantCode(t, err, "VALIDATION")
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "return", "少请一天", now)
	noErr(t, err)
	r, err = a.ResubmitRequest(ctx, f.lin, r.ID, app.RequestInput{Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.day(1), To: f.day(5)}}, now)
	noErr(t, err)
	if r.Status != "pending" || r.Leave.Amount != 5 || r.Leave.Look.Over != 0 {
		t.Fatalf("sent again: %+v", r)
	}
	noErr(t, a.WithdrawRequest(ctx, f.lin, r.ID, now))
	wantCode(t, a.WithdrawRequest(ctx, f.lin, r.ID, now), "INVALID_STATE")

	// days without leave mark a planned leave for whoever approves, and do
	// not stop it (Q7 A, review 5b80f72 B16-24); a sick one is not marked
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, app.RequestSettings{NoticeDays: 3, PunchFlag: 3, ProofDays: 90, DayHours: 8,
		Blackout: []app.Blackout{{From: f.day(20), To: f.day(22), Note: "店庆"}}})
	noErr(t, err)
	_, err = a.SaveRequestSettings(ctx, f.mgr, f.s.branchID, app.RequestSettings{NoticeDays: 3, PunchFlag: 3, ProofDays: 90, DayHours: 8})
	wantCode(t, err, "OWNER_ONLY")
	marked, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.day(21), To: f.day(21)}}, now)
	noErr(t, err)
	if len(marked.Leave.Look.Blackout) != 1 || marked.Leave.Look.Blackout[0].Note != "店庆" {
		t.Fatalf("not marked: %+v", marked.Leave.Look.Blackout)
	}
	noErr(t, a.WithdrawRequest(ctx, f.lin, marked.ID, now))
	sickR, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: f.day(21), To: f.day(22)}}, now)
	noErr(t, err)
	if !sickR.Leave.Look.ProofNeeded || sickR.Leave.Look.Left != nil {
		t.Fatalf("sick: %+v", sickR.Leave.Look)
	}
	_, err = a.AddRequestFile(ctx, f.lin, sickR.ID, app.Upload{Data: tinyJPEG})
	noErr(t, err)
	sickR, err = a.RequestOf(ctx, f.lin, sickR.ID, "zh", now)
	noErr(t, err)
	if sickR.Leave.Look.ProofNeeded || len(sickR.Files) != 1 {
		t.Fatalf("proof given: %+v", sickR.Files)
	}
	if _, err := a.RequestFileOf(ctx, f.cheng, sickR.Files[0].ID); err == nil {
		t.Fatal("a colleague saw the doctor's note")
	}
	_, err = a.RequestFileOf(ctx, f.mgr, sickR.Files[0].ID)
	noErr(t, err)

	// the owner asks nobody; a kind turned off is not taken
	_, err = a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, Kind: "other", Title: "x"}, now)
	wantCode(t, err, "OWNER_NO_REQUEST")
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, app.RequestSettings{NoticeDays: 3, PunchFlag: 3, ProofDays: 90, DayHours: 8,
		Kinds: map[string]app.RequestKindSetting{"other": {On: false, Approver: "any"}}})
	noErr(t, err)
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "other", Title: "领工服"}, now)
	wantCode(t, err, "KIND_OFF")

	// the manager's own request: only the owner decides it
	mine, err := a.NewRequest(ctx, f.mgr, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: f.typeID(t, "personal"), Unit: "hour", From: f.day(3), Start: "14:00", End: "16:00"}}, now)
	noErr(t, err)
	if mine.Approver != "owner" || mine.Leave.Amount != 0.25 {
		t.Fatalf("the manager's: %+v %v", mine, mine.Leave.Amount)
	}
	if n, _ := a.RequestBadge(ctx, f.owner, f.s.branchID); n != 2 {
		t.Fatalf("the owner's badge: %d", n)
	}
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, mine.ID, "approve", "", now)
	noErr(t, err)

	// written down for someone who phoned in sick: approved at once
	filed, err := a.NewRequest(ctx, f.mgr, app.RequestInput{BranchID: f.s.branchID, UserID: f.chengID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: sick, Unit: "day", From: f.day(0)}}, now)
	noErr(t, err)
	if filed.Status != "approved" || filed.FiledBy != "老王" || filed.UserID != f.chengID || filed.Steps[0].Action != "filed" {
		t.Fatalf("filed: %+v", filed)
	}
	// a leave already started: back early; the days not taken go back
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, sickR.ID, "approve", "", now)
	noErr(t, err)

	// the reminder after a day, once
	late, err := a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "other", Title: "调到晚班"}, now)
	wantCode(t, err, "KIND_OFF")
	_ = late
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, app.RequestSettings{NoticeDays: 3, PunchFlag: 3, ProofDays: 90, DayHours: 8})
	noErr(t, err)
	late, err = a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "other", Title: "调到晚班"}, now.Add(-25*time.Hour))
	noErr(t, err)
	if late.No != "SQ-0001" {
		t.Fatalf("other: %s", late.No)
	}
	n1, err := a.RemindRequestsAt(ctx, now)
	noErr(t, err)
	n2, err := a.RemindRequestsAt(ctx, now)
	noErr(t, err)
	if n1 < 1 || n2 != 0 {
		t.Fatalf("reminded %d then %d", n1, n2)
	}
	// the store's people see their own only
	my, err := a.MyRequestsOf(ctx, f.cheng, f.s.branchID, "zh", now)
	noErr(t, err)
	if len(my.Items) != 2 || my.Open != 1 || len(my.Approvers) != 2 || my.OnLeave == nil || my.OnLeave.TypeCode != "sick" {
		t.Fatalf("阿成's: %d items, open %d, approvers %v, leave %+v", len(my.Items), my.Open, my.Approvers, my.OnLeave)
	}
}

// Coming back early from a leave that started: the leave ends the day
// before, and the days not taken go back.
func TestStaffRequestBackEarly(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	annual := f.typeID(t, "annual")
	_, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	r, err := a.NewRequest(ctx, f.mgr, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.day(-1), To: f.day(2)}}, now)
	noErr(t, err)
	if l := f.left(t, f.lin, "annual"); *l != 1 {
		t.Fatalf("four days off five: %v", *l)
	}
	wantCode(t, a.AskRevoke(ctx, f.lin, r.ID, f.day(-1), "", now), "VALIDATION")
	noErr(t, a.AskRevoke(ctx, f.lin, r.ID, f.day(1), "提前回来", now))
	r, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "revoke", "", now)
	noErr(t, err)
	if r.Status != "approved" || r.Leave.To != f.day(0) || r.Leave.BackOn != f.day(1) || r.Leave.Amount != 2 {
		t.Fatalf("back early: %+v", r.Leave)
	}
	if l := f.left(t, f.lin, "annual"); *l != 3 {
		t.Fatalf("two days back: %v", *l)
	}
	rec, err := a.LeaveRecord(ctx, f.owner, f.s.branchID, f.linID)
	noErr(t, err)
	if len(rec) != 3 || rec[0].Kind != "return" || rec[0].Amount != 2 || rec[1].Kind != "use" || rec[2].Kind != "grant" {
		t.Fatalf("record: %+v", rec)
	}
	// the owner adds a day by hand, with a reason
	wantCode(t, a.AdjustLeave(ctx, f.mgr, f.s.branchID, app.LeaveAdjust{UserID: f.linID, TypeID: annual, Amount: 1, Reason: "x"}), "OWNER_ONLY")
	noErr(t, a.AdjustLeave(ctx, f.owner, f.s.branchID, app.LeaveAdjust{UserID: f.linID, TypeID: annual, Amount: 1, Reason: "春节加班补"}))
	if l := f.left(t, f.lin, "annual"); *l != 4 {
		t.Fatalf("adjusted: %v", *l)
	}
}

// A missed clocking approved goes into the attendance as a manager's
// correction, the old time kept; a whole shift missed is added.
func TestStaffRequestPunch(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	y := f.day(-1)
	at := func(day, hm string) *time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, f.loc)
		noErr(t, err)
		return &x
	}
	// 小林 clocked on late yesterday: 10:30 instead of 09:58
	_, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: at(y, "10:30"), EndedAt: at(y, "18:00"),
		Reason: "test"}, f.owner)
	noErr(t, err)
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "punch", Body: "忘了打卡",
		Punch: &app.PunchAsk{Day: y, Which: "on", On: "09:58"}}, now)
	noErr(t, err)
	look, err := a.RequestOf(ctx, f.mgr, r.ID, "zh", now)
	noErr(t, err)
	if look.No != "BK-0001" || look.PunchLook == nil || look.PunchLook.Change != "edit" || look.PunchLook.Month != 1 {
		t.Fatalf("punch look: %+v", look.PunchLook)
	}
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	att, err := a.Attendance(ctx, f.s.branchID, y, y)
	noErr(t, err)
	var got *app.Shift
	for i := range att.Shifts {
		if att.Shifts[i].UserID == f.linID {
			got = &att.Shifts[i]
		}
	}
	if got == nil || !got.StartedAt.Equal(*at(y, "09:58")) || got.EditReason != "补卡 BK-0001" || got.OrigStartedAt == nil ||
		!got.OrigStartedAt.Equal(*at(y, "10:30")) {
		t.Fatalf("attendance: %+v", got)
	}
	// a whole shift missed two days ago is added
	d2 := f.day(-2)
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "punch",
		Punch: &app.PunchAsk{Day: d2, Which: "both", On: "10:00", Off: "16:00"}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	att, err = a.Attendance(ctx, f.s.branchID, d2, d2)
	noErr(t, err)
	if len(att.Shifts) != 1 || att.Shifts[0].Minutes != 360 || att.Shifts[0].EditReason != "补卡 BK-0002" {
		t.Fatalf("added: %+v", att.Shifts)
	}
	// clocking on missed on a day with no shift cannot be put right this way
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "punch",
		Punch: &app.PunchAsk{Day: f.day(-3), Which: "on", On: "10:00"}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "PUNCH_NO_SHIFT")
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "reject", "那天你休息", now)
	noErr(t, err)
}

// Approved leave reaches the daily checklists ("each" not made for the
// person), the attendance, and the service bookings (not bookable; the
// bookings already made are listed to give to someone else).
func TestLeaveLinks(t *testing.T) {
	f := newCkFixture(t)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='Asia/Manila' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	_, err = a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "洗手间巡查", DaysKind: "daily", Split: "each",
		Anchor: "fixed", Times: []string{"11:00"}, DueMin: 30, CloseMin: 60, Branches: []int64{f.s.branchID},
		Targets: []app.ChecklistTarget{{Kind: "packing"}}, Items: []app.ChecklistItem{{Name: "地面干燥", Method: "tick"}}})
	noErr(t, err)
	types, err := a.LeaveTypes(ctx, f.s.branchID, "zh")
	noErr(t, err)
	_, err = a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.cookID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: types[1].ID, Unit: "day", From: f.day}}, f.at(t, "08:00"))
	noErr(t, err)
	d := f.mine(t, f.cook, "10:00")
	for _, r := range d.Runs {
		if r.Name == "洗手间巡查" {
			t.Fatalf("a time shown on leave: %+v", r)
		}
	}
	f.plan(t, "11:02")
	d = f.mine(t, f.cook, "11:02")
	for _, r := range d.Runs {
		if r.Name == "洗手间巡查" {
			t.Fatalf("a time made on leave: %+v", r)
		}
	}
	att, err := a.Attendance(ctx, f.s.branchID, f.day, f.day)
	noErr(t, err)
	if len(att.Leaves) != 1 || att.Leaves[0].UserID != f.cookID || att.Leaves[0].TypeCode != "sick" {
		t.Fatalf("attendance: %+v", att.Leaves)
	}
}

func TestLeaveBlocksBookings(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	owner := userByLogin(t, s.ownerName)
	name := uniq("mia")
	uid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "Mia", Role: "staff"})
	noErr(t, err)
	_, err = a.SaveServiceStaff(ctx, s.branchID, s.staff["Mia"], app.ServiceStaffInput{UserID: &uid, Name: "Mia", Gender: "f", Online: true,
		LevelID: ptr(s.levels["首席"])}, s.staff0())
	noErr(t, err)
	_, phone := customer(t)
	o := s.book(t, phone, s.at(3, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Mia"]})
	day := s.day(3).Format("2006-01-02")
	b, err := a.LeaveTypes(ctx, s.branchID, "zh")
	noErr(t, err)
	r, err := a.NewRequest(ctx, owner, app.RequestInput{BranchID: s.branchID, UserID: uid, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: b[0].ID, Unit: "day", From: day}}, time.Now())
	noErr(t, err)
	if len(r.Leave.Look.Bookings) != 1 || r.Leave.Look.Bookings[0].OrderID != o.ID {
		t.Fatalf("bookings to give away: %+v", r.Leave.Look.Bookings)
	}
	slots, err := a.BookingSlots(ctx, s.slug, app.SlotsInput{From: day, Days: 1,
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut, StaffID: s.staff["Mia"]}}})
	noErr(t, err)
	if len(slots.Days[0].Times) != 0 {
		t.Fatalf("Mia offered on leave: %v", slots.Days[0].Times)
	}
	board, err := a.ServiceBoardOf(ctx, s.branchID, day, "zh")
	noErr(t, err)
	leave := 0
	for _, x := range board.Busy {
		if x.Kind == "leave" && *x.StaffID == s.staff["Mia"] && x.LeaveCode == "annual" {
			leave++
		}
	}
	if leave != 1 {
		t.Fatalf("board: %+v", board.Busy)
	}
}
