package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Work shifts (docs/SHIFT_DESIGN.md §4, §5): the owner's settings, their
// versions, and which shift a moment falls in.

var threeShifts = []app.WorkShiftEntry{
	{Name: "早班", Start: "08:00", End: "17:00"},
	{Name: "中班", Start: "17:00", End: "00:00"},
	{Name: "晚班", Start: "00:00", End: "08:00"},
}

// shiftAt asks the database which shift a local time of the store is in.
func shiftAt(t *testing.T, branchID int64, local string) (day, name string) {
	t.Helper()
	var d, n *string
	err := testApp.DB.QueryRow(context.Background(), `SELECT to_char(s.shift_day, 'YYYY-MM-DD'),
		(SELECT name FROM work_shift_defs WHERE id = s.def_id)
		FROM branches b, work_shift_at(b.id, $2::timestamp AT TIME ZONE b.timezone) s WHERE b.id=$1`, branchID, local).Scan(&d, &n)
	noErr(t, err)
	if d != nil {
		day = *d
	}
	if n != nil {
		name = *n
	}
	return day, name
}

func wantShift(t *testing.T, branchID int64, local, day, name string) {
	t.Helper()
	if d, n := shiftAt(t, branchID, local); d != day || n != name {
		t.Fatalf("%s: got day %q shift %q, want %q %q", local, d, n, day, name)
	}
}

// movePlan pretends a version was saved to start on another day.
func movePlan(t *testing.T, planID int64, day string) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE work_shift_plans SET effective_day=$2::date WHERE id=$1`, planID, day)
	noErr(t, err)
}

func TestWorkShiftSettings(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp

	// off by default
	ws, err := a.WorkShifts(ctx, s.branchID)
	noErr(t, err)
	if ws.On || ws.Ever || ws.Current != nil || ws.Next != nil || ws.Now != nil {
		t.Fatalf("a new store has no shifts: %+v", ws)
	}
	before := s.place(t, "pickup", s.cart())
	if before.ShiftDay != "" || before.ShiftName != "" {
		t.Fatalf("an order without shifts: %q %q", before.ShiftDay, before.ShiftName)
	}

	// 班次 is switched on the 进阶功能 page (docs/MERCHANT_FEATURES_DESIGN.md
	// F14); the settings card saves the times while it is on
	owner := userByLogin(t, s.ownerName)
	onOff := func(on bool) *app.WorkShiftSettings {
		t.Helper()
		_, err := a.SetFeature(ctx, owner, s.branchID, "work_shifts", on)
		noErr(t, err)
		ws, err := a.WorkShifts(ctx, s.branchID)
		noErr(t, err)
		return ws
	}
	save := func(shifts ...app.WorkShiftEntry) (*app.WorkShiftSettings, error) {
		return a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: shifts}, s.staff)
	}
	// what cannot be saved
	_, err = save(app.WorkShiftEntry{Name: "全天", Start: "08:00", End: "08:00"})
	wantCode(t, err, "VALIDATION")
	_, err = save(app.WorkShiftEntry{Name: "早班", Start: "08:00", End: "17:00"}, app.WorkShiftEntry{Name: "中班", Start: "16:00", End: "23:00"})
	wantCode(t, err, "SHIFT_TIMES_OVERLAP")
	_, err = save(app.WorkShiftEntry{Name: "早班", Start: "08:00", End: "20:00"}, app.WorkShiftEntry{Name: "晚班", Start: "20:00", End: "09:00"})
	wantCode(t, err, "SHIFT_TIMES_LONG")
	_, err = save(app.WorkShiftEntry{Name: "早班", Start: "08:00", End: "12:00"}, app.WorkShiftEntry{Name: "早班", Start: "12:00", End: "20:00"})
	wantCode(t, err, "VALIDATION")
	_, err = save(app.WorkShiftEntry{Name: "早班", Start: "8:00", End: "12:00"}, app.WorkShiftEntry{Name: "晚班", Start: "12:00", End: "20:00"})
	wantCode(t, err, "VALIDATION")

	// times are saved while 班次 is on; turned on, a store that never had
	// shifts sets them first, and from then they run
	_, err = save(threeShifts...)
	wantCode(t, err, "FEATURE_OFF")
	ws = onOff(true)
	if !ws.On || ws.Ever || ws.Current != nil || ws.Now != nil {
		t.Fatalf("on, no times yet: %+v", ws)
	}
	// switching on starts with the shift day that is running
	ws, err = save(threeShifts...)
	noErr(t, err)
	if !ws.On || !ws.Ever || ws.Current == nil || ws.Next != nil || ws.Now == nil || ws.Now.Shift == nil ||
		ws.Current.EffectiveDay != ws.Now.ShiftDay || ws.Current.DayStart != "08:00" || len(ws.Current.Shifts) != 3 {
		t.Fatalf("switched on: %+v", ws)
	}
	// 08:00–17:00 is minutes 0–540 of the shift day, 17:00–00:00 is 540–960, 00:00–08:00 is 960–1440
	want := [][2]int{{0, 540}, {540, 960}, {960, 1440}}
	for i, sh := range ws.Current.Shifts {
		if sh.StartOff != want[i][0] || sh.EndOff != want[i][1] || sh.Start != threeShifts[i].Start || sh.End != threeShifts[i].End || sh.Color == "" {
			t.Fatalf("shift %d: %+v", i, sh)
		}
	}
	// a new order carries the running shift; the one placed before stays without
	o := s.place(t, "pickup", s.cart())
	if o.ShiftDay != ws.Now.ShiftDay || o.ShiftName != ws.Now.Shift.Name || o.ShiftID != ws.Now.Shift.ID || o.ShiftColor != ws.Now.Shift.Color {
		t.Fatalf("order shift: %q %q, now %+v", o.ShiftDay, o.ShiftName, ws.Now)
	}
	checked(t, "下单带班次", o.ID)
	old, err := a.GetOrder(ctx, before.ID)
	noErr(t, err)
	if old.ShiftDay != "" {
		t.Fatalf("an older order got a shift: %q", old.ShiftDay)
	}

	// the same times again change nothing
	ws, err = save(threeShifts...)
	noErr(t, err)
	if ws.Next != nil {
		t.Fatalf("same times made a version: %+v", ws.Next)
	}

	// new times wait for the next shift day; saving again replaces what waits
	first := ws.Current
	_, err = save(app.WorkShiftEntry{Name: "白班", Start: "10:00", End: "22:00"}, app.WorkShiftEntry{Name: "夜班", Start: "22:00", End: "10:00"})
	noErr(t, err)
	ws, err = save(app.WorkShiftEntry{Name: "早班", Start: "09:00", End: "21:00"}, app.WorkShiftEntry{Name: "晚班", Start: "21:00", End: "06:00"})
	noErr(t, err)
	if ws.Current == nil || ws.Current.ID != first.ID || ws.Next == nil || !ws.Next.Enabled || ws.Next.DayStart != "09:00" ||
		ws.Next.EffectiveDay <= ws.Current.EffectiveDay || len(ws.Next.Shifts) != 2 || ws.Now.Shift == nil {
		t.Fatalf("new times: current %+v next %+v", ws.Current, ws.Next)
	}
	// 09:00–21:00 is 0–720, 21:00–06:00 is 720–1260; 06:00–09:00 is outside
	if n := ws.Next.Shifts; n[0].EndOff != 720 || n[1].StartOff != 720 || n[1].EndOff != 1260 {
		t.Fatalf("offsets: %+v", n)
	}
	var plans int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM work_shift_plans WHERE branch_id=$1`, s.branchID).Scan(&plans))
	if plans != 2 {
		t.Fatalf("versions: %d", plans)
	}

	// Put the two versions on fixed days: three shifts from 2026-01-01, two
	// from 2026-06-01. The answers below are worked out by hand.
	second := ws.Next
	movePlan(t, first.ID, "2026-01-01")
	movePlan(t, second.ID, "2026-06-01")
	b := s.branchID
	wantShift(t, b, "2025-12-31 12:00", "", "") // before there were shifts
	wantShift(t, b, "2026-01-01 07:59", "", "") // the first shift day starts at 08:00
	wantShift(t, b, "2026-01-01 08:00", "2026-01-01", "早班")
	wantShift(t, b, "2026-03-10 07:59", "2026-03-09", "晚班") // the night shift belongs to the day before
	wantShift(t, b, "2026-03-10 08:00", "2026-03-10", "早班")
	wantShift(t, b, "2026-03-10 16:59", "2026-03-10", "早班")
	wantShift(t, b, "2026-03-10 17:00", "2026-03-10", "中班")
	wantShift(t, b, "2026-03-10 23:59", "2026-03-10", "中班")
	wantShift(t, b, "2026-03-11 00:00", "2026-03-10", "晚班")
	// the change-over: the old day ends at 08:00, the new one starts at 09:00
	wantShift(t, b, "2026-06-01 07:59", "2026-05-31", "晚班")
	wantShift(t, b, "2026-06-01 08:30", "2026-06-01", "") // the hour in between: outside
	wantShift(t, b, "2026-06-01 09:00", "2026-06-01", "早班")
	wantShift(t, b, "2026-06-01 21:00", "2026-06-01", "晚班")
	wantShift(t, b, "2026-06-02 05:59", "2026-06-01", "晚班")
	wantShift(t, b, "2026-06-02 06:30", "2026-06-01", "") // 06:00–09:00 has no shift

	// an order moved to a time is sorted by that time
	_, err = a.DB.Exec(ctx, `UPDATE orders SET created_at = '2026-03-11 00:30'::timestamp AT TIME ZONE 'Asia/Manila' WHERE id=$1`, o.ID)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.ShiftDay != "2026-03-10" || o.ShiftName != "晚班" {
		t.Fatalf("moved order: %q %q", o.ShiftDay, o.ShiftName)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET created_at = '2026-06-02 07:00'::timestamp AT TIME ZONE 'Asia/Manila' WHERE id=$1`, o.ID)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.ShiftDay != "2026-06-01" || o.ShiftName != "" || o.ShiftID != 0 {
		t.Fatalf("order outside the shifts: %q %q", o.ShiftDay, o.ShiftName)
	}
	checked(t, "改下单时间后", o.ID)

	// switching off also waits for the next shift day, and the past stays
	ws = onOff(false)
	if ws.On || !ws.Ever || ws.Current == nil || ws.Current.ID != second.ID || ws.Next == nil || ws.Next.Enabled || ws.Next.DayStart != "09:00" {
		t.Fatalf("switched off: %+v next %+v", ws, ws.Next)
	}
	movePlan(t, ws.Next.ID, "2026-09-01")
	wantShift(t, b, "2026-09-01 05:59", "2026-08-31", "晚班")
	wantShift(t, b, "2026-09-01 08:59", "2026-08-31", "") // still the last day, outside the shifts
	wantShift(t, b, "2026-09-01 09:00", "", "")
	wantShift(t, b, "2026-03-10 17:00", "2026-03-10", "中班") // the past is as it was

	// off and nothing running: switching off again adds nothing
	onOff(false)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM work_shift_plans WHERE branch_id=$1`, s.branchID).Scan(&plans))
	if plans != 3 {
		t.Fatalf("versions after off: %d", plans)
	}

	// switching on again, with the off in force, starts today with the
	// times it had last
	ws = onOff(true)
	if !ws.On || ws.Now == nil || ws.Current == nil || !ws.Current.Enabled || ws.Current.EffectiveDay != ws.Now.ShiftDay || ws.Next != nil ||
		ws.Current.DayStart != "09:00" || len(ws.Current.Shifts) != 2 || ws.Current.Shifts[1].End != "06:00" {
		t.Fatalf("on again: %+v current %+v", ws, ws.Current)
	}
	third := ws.Current
	// Off once more. Pretend the off began today and the shifts before it a
	// month ago: switching on drops that off, so the shifts are back at once.
	// "Today" is the shift day that is running: the times turned on again
	// start their day at 09:00, so from 08:00 to 09:00 it is still yesterday.
	ws = onOff(false)
	movePlan(t, third.ID, "2026-10-01")
	_, err = a.DB.Exec(ctx, `UPDATE work_shift_plans p SET effective_day = ((now() AT TIME ZONE b.timezone) - interval '9 hours')::date
		FROM branches b WHERE b.id = p.branch_id AND p.id=$1`, ws.Next.ID)
	noErr(t, err)
	ws, err = a.WorkShifts(ctx, s.branchID)
	noErr(t, err)
	if ws.Now != nil || ws.Current == nil || ws.Current.Enabled {
		t.Fatalf("off in force: %+v", ws)
	}
	ws = onOff(true)
	if ws.Now == nil || ws.Current == nil || !ws.Current.Enabled || ws.Current.EffectiveDay != ws.Now.ShiftDay || ws.Next != nil {
		t.Fatalf("on the same day as the off: %+v current %+v", ws, ws.Current)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM work_shift_plans WHERE branch_id=$1`, s.branchID).Scan(&plans))
	if plans != 5 {
		t.Fatalf("versions at the end: %d", plans)
	}
}

// A new version that starts its day earlier than the old one takes over from
// its own start; the old day is cut short.
func TestWorkShiftEarlierStart(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	setFeature(t, s.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "09:00", End: "21:00"}, {Name: "晚班", Start: "21:00", End: "09:00"}}}, s.staff)
	noErr(t, err)
	first := ws.Current
	ws, err = a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "A", Start: "07:00", End: "19:00"}, {Name: "B", Start: "19:00", End: "07:00"}}}, s.staff)
	noErr(t, err)
	movePlan(t, first.ID, "2026-01-01")
	movePlan(t, ws.Next.ID, "2026-02-01")
	b := s.branchID
	wantShift(t, b, "2026-02-01 06:59", "2026-01-31", "晚班")
	wantShift(t, b, "2026-02-01 07:00", "2026-02-01", "A")
	wantShift(t, b, "2026-02-01 08:30", "2026-02-01", "A") // the old night shift would have run to 09:00
	wantShift(t, b, "2026-02-02 06:59", "2026-02-01", "B")
}
