package app_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, the ninth batch, the rota and leave (B16): a week filled
// again keeps what a leave did and leaves overtime out; a leave at one of
// the merchant's stores frees the shifts at the other; calling a leave off
// on its first day; signing a final warning tells whoever gave it; the
// warning's words translated before go when they change; a night shift's
// missed clocking off; an open shift told again; one cell saved twice at
// once; part of a shift off keeps the shift; days off without a template;
// the store's year; one anniversary grant a year; a kind's unit in use; a
// week sent after someone left; a shift given shows on their week; a swap
// the colleague asked no longer has; assign and delete; rules read in the
// words shown; clock times and labels; a month on from the 31st.

func (f *rqFixture) wd(mon time.Time, n int) string { return mon.AddDate(0, 0, n).Format("2006-01-02") }

func shiftsOn(w *app.RotaWeek, day string) []*app.RotaShift {
	var out []*app.RotaShift
	for _, s := range w.Shifts {
		if s.Day == day {
			out = append(out, s)
		}
	}
	return out
}

// B16-1, B16-34: filled again from the template or from last week, the
// person on leave is not put back on their shifts, who took one keeps it;
// overtime is that week's only.
func TestReview5b80f72B9RefillKeepsLeave(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	annual := f.typeID(t, "annual")
	_, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	mon := f.monday(3)
	m := f.wd(mon, 0)

	// 小林 off Monday to Wednesday: Monday let go, Tuesday to 阿成, Wednesday kept
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: m, To: f.wd(mon, 2)}}, now)
	noErr(t, err)
	look, err := a.RequestOf(ctx, f.owner, r.ID, "zh", now)
	noErr(t, err)
	sh := look.Leave.Look.Shifts
	_, err = a.DecideRequestWith(ctx, f.owner, f.s.branchID, r.ID, "approve", "", []app.ShiftChoice{
		{ID: sh[0].ID, How: "open"}, {ID: sh[1].ID, How: "assign", Who: cheng}, {ID: sh[2].ID, How: "keep"}}, now)
	noErr(t, err)
	// 阿成 works Saturday overtime, that week only
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, start_min, end_min, starts_at, ends_at, source)
		SELECT branch_id, monday, day + 5, $2, start_min, end_min, starts_at + interval '5 days', ends_at + interval '5 days', 'overtime'
		FROM rota_shifts WHERE id=$1`, sh[0].ID, f.chengID)
	noErr(t, err)

	week := func(w *app.RotaWeek) {
		t.Helper()
		on := func(day string) []*app.RotaShift { return shiftsOn(w, day) }
		if x := on(m); len(x) != 1 || !x[0].Open || x[0].FromWho != lin {
			t.Fatalf("Monday is let go, 小林 not back on it: %+v", x)
		}
		if x := on(f.wd(mon, 1)); len(x) != 1 || x[0].Who != cheng {
			t.Fatalf("Tuesday is 阿成's: %+v", x)
		}
		if x := on(f.wd(mon, 2)); len(x) != 1 || x[0].Who != lin || x[0].LeaveRequestID == nil || *x[0].LeaveRequestID != r.ID {
			t.Fatalf("Wednesday kept under the leave: %+v", x)
		}
		if x := on(f.wd(mon, 3)); len(x) != 1 || x[0].Who != lin {
			t.Fatalf("Thursday: %+v", x)
		}
	}
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	w := f.week(t, mon)
	week(w)
	if x := shiftsOn(w, f.wd(mon, 5)); len(x) != 1 || x[0].Who != cheng || x[0].Source != "overtime" {
		t.Fatalf("the overtime stays in its week: %+v", x)
	}

	// next week, 小林 off Thursday and Friday; copied from this week: those
	// two shifts are let go, the overtime not copied
	next := mon.AddDate(0, 0, 7)
	r2, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.wd(next, 3), To: f.wd(next, 4)}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r2.ID, "approve", "", now)
	noErr(t, err)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, f.wd(next, 0), "copy"))
	w = f.week(t, next)
	for _, d := range []int{3, 4} {
		if x := shiftsOn(w, f.wd(next, d)); len(x) != 1 || !x[0].Open || x[0].FromWho != lin {
			t.Fatalf("day %d of next week: %+v", d, x)
		}
	}
	if x := shiftsOn(w, f.wd(next, 0)); len(x) != 1 || x[0].Who != lin {
		t.Fatalf("Monday back to 小林: %+v", x)
	}
	if x := shiftsOn(w, f.wd(next, 5)); len(x) != 0 {
		t.Fatalf("overtime copied: %+v", x)
	}
	// saved as the template: no Saturday for 阿成
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "save_template"))
	tp, err := a.RotaTemplateOf(ctx, f.s.branchID)
	noErr(t, err)
	if len(tp.Week[cheng][6]) != 0 {
		t.Fatalf("overtime in the template: %+v", tp.Week[cheng])
	}
}

// B16-2: a leave approved at one of the merchant's stores lets go the
// person's shifts at the other, and shows on its week.
func TestReview5b80f72B9LeaveAtTheOtherStore(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.s.branchID).Scan(&mid))
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "二店", Slug: uniq("b")})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', timezone='Asia/Manila' WHERE id=$1`, b2)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'staff')`, f.linID, b2)
	noErr(t, err)
	owner := userByLogin(t, f.s.ownerName)
	// 小林 works Saturdays at the second store
	noErr(t, a.SetRotaTemplateCell(ctx, owner, b2, app.RotaTemplateCellInput{Weekday: 6, Who: lin,
		Shifts: []app.RotaSpan{{Start: 540, End: 1020}}}))
	mon := f.monday(3)
	sat := f.wd(mon, 5)
	noErr(t, a.RotaWeekAct(ctx, owner, b2, f.wd(mon, 0), "template"))

	// off that Saturday, asked at the first store
	personal := f.typeID(t, "personal")
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: personal, Unit: "day", From: sat, To: sat}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	w, err := a.RotaWeekOf(ctx, owner, b2, sat, "zh", now)
	noErr(t, err)
	if x := shiftsOn(w, sat); len(x) != 1 || !x[0].Open || x[0].FromWho != lin {
		t.Fatalf("the second store's Saturday: %+v", x)
	}
	if len(w.Leaves) != 1 || w.Leaves[0].Who != lin {
		t.Fatalf("the leave on the second store's week: %+v", w.Leaves)
	}
}

// B16-3: a leave started is called off from its first day.
func TestReview5b80f72B9RevokeOnTheFirstDay(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	personal := f.typeID(t, "personal")
	r, err := a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: personal, Unit: "day", From: f.day(0), To: f.day(0)}}, now)
	noErr(t, err)
	if r.Status != "approved" {
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
	}
	noErr(t, a.AskRevoke(ctx, f.lin, r.ID, f.day(0), "事情办完了", now))
	r, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "revoke", "", now)
	noErr(t, err)
	if r.Status != "revoked" {
		t.Fatalf("called off: %+v", r)
	}
}

// B16-4, B16-5: a final warning signed in its days goes to review and
// whoever gave it is told; a draft's words changed, their translations go.
func TestReview5b80f72B9WarningSignedAndRewritten(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	ids, err := a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{{Cat: "attendance", Body: "按排班准时到店", Level: "note"}})
	noErr(t, err)
	fw, err := a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "warning", Level: "final", UserID: f.linID, RuleID: &ids[0],
		Facts: "一个月迟到 5 次", Expect: "准时到店", Send: true}, now)
	noErr(t, err)
	if fw.State != "explaining" {
		t.Fatalf("final: %+v", fw)
	}
	v, err := a.AckStaffAction(ctx, f.lin, fw.ID, now)
	noErr(t, err)
	if v.State != "review" || pushes(t, f.mgr.ID, "sys.push.jg.acked") != 1 {
		t.Fatalf("signed: %s, told %d", v.State, pushes(t, f.mgr.ID, "sys.push.jg.acked"))
	}

	d, err := a.NewStaffAction(ctx, f.mgr, f.s.branchID, app.ActionInput{Kind: "warning", Level: "note", UserID: f.chengID, RuleID: &ids[0],
		Facts: "迟到 10 分钟", Expect: "准时"}, now)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE staff_actions SET tr = '{"facts:en": "10 minutes late", "expect:en": "On time", "rule:en": "On time as rota"}'
		WHERE id=$1`, d.ID)
	noErr(t, err)
	_, err = a.SaveStaffAction(ctx, f.mgr, f.s.branchID, d.ID, app.ActionInput{Kind: "warning", Level: "note", UserID: f.chengID, RuleID: &ids[0],
		Facts: "迟到 40 分钟，没打招呼", Expect: "迟到先说"}, now)
	noErr(t, err)
	var facts, expect, rule bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT tr ? 'facts:en', tr ? 'expect:en', tr ? 'rule:en' FROM staff_actions WHERE id=$1`, d.ID).
		Scan(&facts, &expect, &rule))
	if facts || expect || !rule {
		t.Fatalf("translations after the change: facts %v expect %v rule %v", facts, expect, rule)
	}
}

// B16-6: a night shift's clocking off missed: put right on the shift's day
// (off the next morning), or on the morning's day.
func TestReview5b80f72B9NightShiftOff(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	at := func(day, hm string) *time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, f.loc)
		noErr(t, err)
		return &x
	}
	night := func(day string) {
		s, err := a.AddShift(ctx, f.s.branchID, app.ShiftInput{UserID: f.linID, StartedAt: at(day, "22:00"), EndedAt: at(day, "23:00"),
			Reason: "test"}, f.owner)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE staff_shifts SET end_reason='auto' WHERE id=$1`, s.ID)
		noErr(t, err)
	}
	ended := func(day string) time.Time {
		att, err := a.Attendance(ctx, f.s.branchID, day, day)
		noErr(t, err)
		for _, s := range att.Shifts {
			if s.UserID == f.linID && s.EndedAt != nil {
				return *s.EndedAt
			}
		}
		t.Fatalf("no shift on %s: %+v", day, att.Shifts)
		return time.Time{}
	}
	// the shift's day
	night(f.day(-4))
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "punch",
		Punch: &app.PunchAsk{Day: f.day(-4), Which: "off", Off: "06:00"}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if e := ended(f.day(-4)); !e.Equal(*at(f.day(-3), "06:00")) {
		t.Fatalf("off the next morning: %v", e)
	}
	// the morning's day
	night(f.day(-7))
	r, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "punch",
		Punch: &app.PunchAsk{Day: f.day(-6), Which: "off", Off: "05:30"}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if e := ended(f.day(-7)); !e.Equal(*at(f.day(-6), "05:30")) {
		t.Fatalf("off that morning: %v", e)
	}
}

// B16-7, B16-18, B16-25: an open shift taken and let go again is told
// again; a shift given to someone shows on the week they were sent; open
// shifts not sent yet do not keep the sent ones from being told.
func TestReview5b80f72B9OpenShiftsTold(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	cheng := fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	mon := f.monday(3)
	m := f.wd(mon, 0)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	publish := func() {
		_, err := a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
		noErr(t, err)
	}
	publish()
	tue := shiftOn(t, f.week(t, mon), f.wd(mon, 1), 540)
	fri := shiftOn(t, f.week(t, mon), f.wd(mon, 4), 540)
	told := func(id int64) bool {
		var on bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT announced_at IS NOT NULL FROM rota_shifts WHERE id=$1`, id).Scan(&on))
		return on
	}

	// Tuesday let go and sent: told; given to 阿成: on his week as sent
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, tue.ID, "open", ""))
	publish()
	_, err := a.RotaOpenNoticeAt(ctx, now)
	noErr(t, err)
	if !told(tue.ID) {
		t.Fatal("the open Tuesday was not told")
	}
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, tue.ID, "assign", cheng))
	my, err := a.MyRotaOf(ctx, f.cheng, f.s.branchID, m, "zh", now)
	noErr(t, err)
	var has bool
	for _, s := range my.Mine {
		has = has || s.Day == f.wd(mon, 1)
	}
	if !has {
		t.Fatalf("the shift given is not on 阿成's week: %+v", my.Mine)
	}
	// let go again and sent: told again
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, tue.ID, "open", ""))
	publish()
	if told(tue.ID) {
		t.Fatal("still marked told")
	}
	_, err = a.RotaOpenNoticeAt(ctx, now)
	noErr(t, err)
	if !told(tue.ID) {
		t.Fatal("not told again")
	}

	// two hundred open shifts not sent before Friday's, which is sent
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, fri.ID, "open", ""))
	publish()
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, open, from_user_id, start_min, end_min, starts_at, ends_at, label)
		SELECT $1, $2::date, $2::date, true, $3, 600, 660, ($2::date + time '10:00') AT TIME ZONE 'Asia/Manila' + g * interval '1 second',
			($2::date + time '11:00') AT TIME ZONE 'Asia/Manila', 'x' || g FROM generate_series(1, 200) g`, f.s.branchID, m, f.linID)
	noErr(t, err)
	defer func() {
		_, err := a.DB.Exec(ctx, `DELETE FROM rota_shifts WHERE branch_id=$1 AND label LIKE 'x%'`, f.s.branchID)
		noErr(t, err)
	}()
	_, err = a.RotaOpenNoticeAt(ctx, now)
	noErr(t, err)
	if !told(fri.ID) {
		t.Fatal("Friday's open shift waits behind ones not sent")
	}
}

// B16-8: the same cell of the template saved twice at once is one set of
// shifts.
func TestReview5b80f72B9TemplateCellAtOnce(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	lin := fmt.Sprintf("u%d", f.linID)
	for i := 0; i < 15; i++ {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j, sp := range [][]app.RotaSpan{{{Start: 540, End: 1020}}, {{Start: 600, End: 1080}}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[j] = a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 2, Who: lin, Shifts: sp})
			}()
		}
		wg.Wait()
		noErr(t, errs[0])
		noErr(t, errs[1])
		tp, err := a.RotaTemplateOf(ctx, f.s.branchID)
		noErr(t, err)
		if n := len(tp.Week[lin][2]); n != 1 {
			t.Fatalf("round %d: %d shifts in the cell: %+v", i, n, tp.Week[lin][2])
		}
	}
}

// B16-9: approved without choosing, a few hours off keep the shift; a
// whole day lets it go.
func TestReview5b80f72B9PartLeaveKeepsShift(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	for wd := 1; wd <= 5; wd++ {
		noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: wd, Who: lin, Shifts: packDay}))
	}
	mon := f.monday(3)
	personal := f.typeID(t, "personal")
	r, err := a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: personal, Unit: "hour", From: f.wd(mon, 1), Start: "10:00", End: "12:00"}}, now)
	noErr(t, err)
	if r.Status != "approved" {
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
	}
	r2, err := a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: personal, Unit: "day", From: f.wd(mon, 2), To: f.wd(mon, 2)}}, now)
	noErr(t, err)
	if r2.Status != "approved" {
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r2.ID, "approve", "", now)
		noErr(t, err)
	}
	w := f.week(t, mon)
	if s := shiftOn(t, w, f.wd(mon, 1), 540); s.Who != lin || s.LeaveRequestID == nil || *s.LeaveRequestID != r.ID {
		t.Fatalf("two hours off: %+v", s)
	}
	if s := shiftOn(t, w, f.wd(mon, 2), 540); !s.Open || s.FromWho != lin {
		t.Fatalf("a day off: %+v", s)
	}
}

// B16-12, B16-28: someone on the rota without a template: days without a
// shift are days off, asked for or given back.
func TestReview5b80f72B9DaysOffWithoutTemplate(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin := fmt.Sprintf("u%d", f.linID)
	annual := f.typeID(t, "annual")
	_, err := a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	// the week three weeks on, made by hand: 小林 Monday to Friday
	mon := f.monday(3)
	for d := 0; d < 5; d++ {
		noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: f.wd(mon, d), Who: lin, Shifts: packDay}))
	}
	prev, err := a.LeavePreview(ctx, f.lin, f.s.branchID, app.LeaveAsk{TypeID: annual, Unit: "day", From: f.wd(mon, 5), To: f.wd(mon, 6)}, "zh", now)
	noErr(t, err)
	if prev.Amount != 0 {
		t.Fatalf("the weekend off takes %v days", prev.Amount)
	}

	// from today: shifts on the third and fourth days only; off five days,
	// back on the third day: both days given back
	for d := 3; d <= 4; d++ {
		noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: f.day(d), Who: lin,
			Shifts: []app.RotaSpan{{Start: 540, End: 1020, Post: "packing"}}}))
	}
	left := *f.left(t, f.lin, "annual")
	r, err := a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: annual, Unit: "day", From: f.day(0), To: f.day(4)}}, now)
	noErr(t, err)
	if r.Status != "approved" {
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
	}
	if r.Leave.Amount != 2 || *f.left(t, f.lin, "annual") != left-2 {
		t.Fatalf("taken: %v, left %v", r.Leave.Amount, *f.left(t, f.lin, "annual"))
	}
	noErr(t, a.AskRevoke(ctx, f.lin, r.ID, f.day(2), "", now))
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "revoke", "", now)
	noErr(t, err)
	if l := *f.left(t, f.lin, "annual"); l != left {
		t.Fatalf("back early: left %v, was %v", l, left)
	}
}

// B16-13: a grant made at the store's midnight on 1 January is that year's.
func TestReview5b80f72B9StoreYear(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	yearly := 3.0
	lt, err := a.SaveLeaveType(ctx, f.owner, f.s.branchID, app.LeaveType{Name: "年终假", Color: "#123456", Unit: "day", Yearly: &yearly,
		GrantOn: "jan1", Active: true})
	noErr(t, err)
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.s.branchID).Scan(&mid))
	y := now.In(f.loc).Year()
	_, err = a.DB.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, grant_key, at)
		VALUES ($1,$2,$3,'grant',3,$4,$5)`, mid, f.linID, lt.ID, fmt.Sprintf("Y%d", y), time.Date(y, 1, 1, 0, 5, 0, 0, f.loc))
	noErr(t, err)
	bal, err := a.MyLeaveBalance(ctx, f.lin, f.s.branchID, "zh", now)
	noErr(t, err)
	for _, b := range bal {
		if b.Type.ID == lt.ID {
			if b.Granted != 3 {
				t.Fatalf("given this year: %v", b.Granted)
			}
			return
		}
	}
	t.Fatal("no balance of the kind")
}

// B16-14, B16-15: a hire date changed gives no second anniversary grant
// that year; a kind given or taken keeps its unit.
func TestReview5b80f72B9GrantsAndUnit(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	yearly := 3.0
	lt, err := a.SaveLeaveType(ctx, f.owner, f.s.branchID, app.LeaveType{Name: "周年假", Color: "#123456", Unit: "day", Yearly: &yearly,
		GrantOn: "hired", Active: true})
	noErr(t, err)
	granted := func() float64 {
		bal, err := a.MyLeaveBalance(ctx, f.lin, f.s.branchID, "zh", now)
		noErr(t, err)
		for _, b := range bal {
			if b.Type.ID == lt.ID {
				return *b.Left
			}
		}
		t.Fatal("no balance of the kind")
		return 0
	}
	_, err = a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	if g := granted(); g != 3 {
		t.Fatalf("first grant: %v", g)
	}
	hired := time.Now().In(f.loc).AddDate(-2, 0, -10).Format("2006-01-02")
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.linID, app.StaffPatch{HiredOn: &hired}, f.owner))
	_, err = a.GrantLeaveAt(ctx, now)
	noErr(t, err)
	if g := granted(); g != 3 {
		t.Fatalf("given twice in a year: %v", g)
	}

	lt.Unit, lt.HoursOK = "hour", true
	_, err = a.SaveLeaveType(ctx, f.owner, f.s.branchID, *lt)
	wantCode(t, err, "LEAVE_UNIT_IN_USE")
	// a kind nobody has: its unit may change
	fresh, err := a.SaveLeaveType(ctx, f.owner, f.s.branchID, app.LeaveType{Name: "新假", Color: "#123456", Unit: "day", GrantOn: "jan1",
		Active: true})
	noErr(t, err)
	fresh.Unit = "hour"
	_, err = a.SaveLeaveType(ctx, f.owner, f.s.branchID, *fresh)
	noErr(t, err)
}

// B16-16: a week sent again after someone left the store has nothing
// unsent.
func TestReview5b80f72B9SentAfterLeaving(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 1, Who: lin, Shifts: packDay}))
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 2, Who: cheng,
		Shifts: []app.RotaSpan{{Start: 540, End: 1020}}}))
	// last week: 阿成's shift there stays his when he leaves today
	mon := f.monday(-1)
	m := f.wd(mon, 0)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	_, err := a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)
	noErr(t, a.DeleteStaff(ctx, f.s.branchID, f.chengID, f.owner))
	_, err = a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)
	if w := f.week(t, mon); w.Changes != 0 || len(w.ChangedCells) != 0 {
		t.Fatalf("unsent after sending: %d %v", w.Changes, w.ChangedCells)
	}
}

// B16-27: the colleague asked says yes to a shift the manager has given
// to someone else meanwhile: not that one's yes.
func TestReview5b80f72B9SwapPeerChanged(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.UpdateStaff(ctx, f.s.branchID, f.chengID, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostPacking}}}, f.owner))
	mayName := uniq("may")
	mayID, err := a.CreateStaff(ctx, f.s.branchID, app.NewUser{Username: mayName, Password: "password1", DisplayName: "阿May", Role: "staff",
		Posts: []app.PostInput{{Kind: app.PostPacking}}})
	noErr(t, err)
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 1, Who: lin, Shifts: packDay}))
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 6, Who: cheng, Shifts: packDay}))
	mon := f.monday(3)
	m := f.wd(mon, 0)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	_, err = a.PublishRota(ctx, f.owner, f.s.branchID, m, now)
	noErr(t, err)
	w := f.week(t, mon)
	monLin, satCheng := shiftOn(t, w, m, 540), shiftOn(t, w, f.wd(mon, 5), 540)
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "swap",
		Swap: &app.SwapAsk{Mode: "swap", ShiftID: monLin.ID, WithID: satCheng.ID}}, now)
	noErr(t, err)
	// the manager gives 阿成's Saturday to 阿May; 阿成 then says yes
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, satCheng.ID, "assign", fmt.Sprintf("u%d", mayID)))
	wantCode(t, a.AnswerSwap(ctx, f.cheng, r.ID, true, now), "SHIFT_CHANGED")
	if s := shiftOn(t, f.week(t, mon), f.wd(mon, 5), 540); s.Who != fmt.Sprintf("u%d", mayID) {
		t.Fatalf("Saturday: %+v", s)
	}
}

// B16-29, B16-30, B16-35, B16-36: a shift is not given to someone at work
// or on leave then; only an open one is taken away; a shift starts on its
// day and its name has no "|".
func TestReview5b80f72B9ShiftRules(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	lin, cheng := fmt.Sprintf("u%d", f.linID), fmt.Sprintf("u%d", f.chengID)
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 2, Who: lin, Shifts: packDay}))
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 2, Who: cheng,
		Shifts: []app.RotaSpan{{Start: 600, End: 1080}}}))
	noErr(t, a.SetRotaTemplateCell(ctx, f.owner, f.s.branchID, app.RotaTemplateCellInput{Weekday: 3, Who: cheng,
		Shifts: []app.RotaSpan{{Start: 600, End: 1080}}}))
	mon := f.monday(3)
	m, tue, wed := f.wd(mon, 0), f.wd(mon, 1), f.wd(mon, 2)
	noErr(t, a.RotaWeekAct(ctx, f.owner, f.s.branchID, m, "template"))
	w := f.week(t, mon)
	chengTue, chengWed := shiftOn(t, w, tue, 600), shiftOn(t, w, wed, 600)

	wantCode(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, chengTue.ID, "delete", ""), "INVALID_STATE")
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, chengTue.ID, "open", ""))
	// 小林 works Tuesday 9–17 already
	wantCode(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, chengTue.ID, "assign", lin), "SWAP_BUSY")
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, chengTue.ID, "delete", ""))
	// 小林 off Wednesday
	personal := f.typeID(t, "personal")
	r, err := a.NewRequest(ctx, f.owner, app.RequestInput{BranchID: f.s.branchID, UserID: f.linID, Kind: "leave",
		Leave: &app.LeaveAsk{TypeID: personal, Unit: "day", From: wed, To: wed}}, now)
	noErr(t, err)
	if r.Status != "approved" {
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
	}
	noErr(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, chengWed.ID, "open", ""))
	wantCode(t, a.RotaShiftAct(ctx, f.owner, f.s.branchID, chengWed.ID, "assign", lin), "SWAP_LEAVE")

	wantCode(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: m, Who: lin,
		Shifts: []app.RotaSpan{{Start: 1500, End: 1800}}}), "VALIDATION")
	wantCode(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: m, Who: lin,
		Shifts: []app.RotaSpan{{Start: 540, End: 1020, Label: "早|班"}}}), "VALIDATION")
	// a night shift still starts on its day and runs into the next
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: m, Who: lin,
		Shifts: []app.RotaSpan{{Start: 1320, End: 1800}}}))
}

// B16-17, B16-22: clock times are four digits; a day kind taken by the
// hour takes no more than the days.
func TestReview5b80f72B9LeaveHours(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	personal := f.typeID(t, "personal")
	for _, c := range [][2]string{{"-1:30", "12:00"}, {"10:00", "12:-5"}, {" 9:00", "12:00"}} {
		_, err := a.LeavePreview(ctx, f.lin, f.s.branchID, app.LeaveAsk{TypeID: personal, Unit: "hour", From: f.day(7), Start: c[0], End: c[1]},
			"zh", now)
		wantCode(t, err, "VALIDATION")
	}
	prev, err := a.LeavePreview(ctx, f.lin, f.s.branchID, app.LeaveAsk{TypeID: personal, Unit: "hour", From: f.day(7), Start: "06:00",
		End: "23:00"}, "zh", now)
	noErr(t, err)
	if prev.Amount > 1 {
		t.Fatalf("17 hours of one day take %v days", prev.Amount)
	}
}

// B16-33: a rule is read in the words shown; saved again meanwhile, it is
// not marked.
func TestReview5b80f72B9RulesReadAsShown(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	ids, err := a.AddStoreRules(ctx, f.owner, f.s.branchID, []app.StoreRuleInput{{Cat: "attendance", Body: "按排班准时到店", Level: "note"}})
	noErr(t, err)
	_, err = a.SaveStoreRule(ctx, f.owner, f.s.branchID, ids[0], app.StoreRuleInput{Cat: "attendance", Body: "按排班准时到店，迟到 5 分钟算迟到",
		Level: "note"})
	noErr(t, err)
	_, err = a.ReadStoreRules(ctx, f.lin, f.s.branchID, []app.RuleSeen{{ID: ids[0], Version: 1}})
	wantCode(t, err, "RULES_CHANGED")
	mine, err := a.MyStoreRulesOf(ctx, f.lin, f.s.branchID, "zh")
	noErr(t, err)
	if mine.Unread != 1 {
		t.Fatalf("marked read in words not shown: %+v", mine)
	}
	n, err := a.ReadStoreRules(ctx, f.lin, f.s.branchID, []app.RuleSeen{{ID: ids[0], Version: 2}})
	noErr(t, err)
	if n != 1 {
		t.Fatalf("read %d", n)
	}
}

// B16-23: a month on from the 31st is the month's last day.
func TestReview5b80f72B9MonthsOn(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Manila")
	for _, c := range []struct {
		from   string
		months int
		want   string
	}{{"2026-08-31", 6, "2027-02-28"}, {"2027-01-31", 1, "2027-02-28"}, {"2028-01-30", 1, "2028-02-29"}, {"2026-05-31", 1, "2026-06-30"},
		{"2026-03-15", 12, "2027-03-15"}} {
		d, _ := time.ParseInLocation("2006-01-02", c.from, loc)
		if got := app.ExpiresOn(d.Add(10*time.Hour), loc, c.months); got != c.want {
			t.Errorf("%s + %d months: %s, want %s", c.from, c.months, got, c.want)
		}
	}
}
