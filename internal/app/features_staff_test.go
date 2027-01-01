package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The 进阶功能 of the staff (docs/MERCHANT_FEATURES_DESIGN.md F13, F14, F16).
// 申请审批和奖惩 is BALANCE_CHECK.md sample B-S115 (balance_check_test.go);
// 业绩提成 is PRICING_CHECK.md sample GJ-S3.

// 班次 (F14, GJ6): not turned off while a shift day whose counting was begun
// has shifts that ended without a count; turned off, the shifts end with the
// shift day running and times are not saved; turned on again, the last
// times are back from now.
func TestFeatureWorkShiftsOff(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	owner := userByLogin(t, s.ownerName)
	setFeature(t, s.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: threeShifts}, s.staff)
	noErr(t, err)
	day, err := time.Parse("2006-01-02", ws.Now.ShiftDay)
	noErr(t, err)
	movePlan(t, ws.Current.ID, day.AddDate(0, 0, -10).Format("2006-01-02"))
	prev := day.AddDate(0, 0, -1).Format("2006-01-02")
	sh := ws.Current.Shifts

	// nobody counted yesterday: no handover is half done (counting is never a must)
	c, err := a.FeatureOffCheck(ctx, s.branchID, "work_shifts")
	noErr(t, err)
	if c.Stops() {
		t.Fatalf("nothing counted, nothing half done: %+v", c.Blocks)
	}
	// yesterday's 早班 counted: its 中班 and 晚班 are left
	_, err = a.SaveShiftCount(ctx, s.branchID, prev, sh[0].ID, 10000, "", false, s.staff)
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "work_shifts", false)
	if got := blocksOf(t, err)["shift_counts_left"]; !slices.Equal(got, []string{prev + " 中班", prev + " 晚班"}) {
		t.Fatalf("the counts left: %v", got)
	}
	for _, x := range sh[1:] {
		_, err = a.SaveShiftCount(ctx, s.branchID, prev, x.ID, 5000, "", false, s.staff)
		noErr(t, err)
	}
	_, err = a.SetFeature(ctx, owner, s.branchID, "work_shifts", false)
	noErr(t, err)
	off, err := a.WorkShifts(ctx, s.branchID)
	noErr(t, err)
	if off.On || !off.Ever || off.Current == nil || off.Current.ID != ws.Current.ID || !off.Current.Enabled || off.Now == nil ||
		off.Next == nil || off.Next.Enabled || off.Next.EffectiveDay != day.AddDate(0, 0, 1).Format("2006-01-02") {
		t.Fatalf("off: today's shifts run on, none from the next shift day: %+v next %+v", off, off.Next)
	}
	_, err = a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{Shifts: threeShifts}, s.staff)
	wantCode(t, err, "FEATURE_OFF")

	// on again: the last times are back, the "off" waiting is dropped
	_, err = a.SetFeature(ctx, owner, s.branchID, "work_shifts", true)
	noErr(t, err)
	on, err := a.WorkShifts(ctx, s.branchID)
	noErr(t, err)
	if !on.On || on.Current == nil || on.Current.ID != ws.Current.ID || on.Next != nil || len(on.Current.Shifts) != 3 {
		t.Fatalf("on again: %+v next %+v", on, on.Next)
	}
}

// GJ-S3 (docs/PRICING_CHECK.md §4, docs/MERCHANT_FEATURES_DESIGN.md F16):
// 业绩提成 is a report; turned off, its numbers stay as they were, and the
// workbench leaves the store out of a person's own performance. A cut
// asked of Ken (director, 450.00), tax 12% included, paid in full; cuts
// earn 30% when asked for, 20% when anyone:
//
//	tax 450.00 × 12/112 = 48.2142… → 48.21; base 450.00 − 48.21 = 401.79
//	Ken 401.79 × 30% = 120.537 → 120.54
func TestPricingSampleGJS3_CommissionOff(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	owner, boss := ownerOf(t, s.branchID), userByLogin(t, s.ownerName)
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT category_id FROM menu_items WHERE id=$1`, s.cut).Scan(&cat))
	noErr(t, a.SaveCommissionSettings(ctx, s.branchID, app.CommissionSettings{Rules: []app.CommissionRule{
		{CategoryID: cat, ChosenBP: 3000, AnyBP: 2000, Set: true}}}, owner))
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
	o = s.pay(t, o)
	if o.Totals.Total != 45000 || o.Totals.TaxAmount != 4821 {
		t.Fatalf("GJ-S3 totals %+v, hand-worked 450.00 and tax 48.21", o.Totals)
	}
	checked(t, "GJ-S3 paid", o.ID)
	// Ken signs in to the workbench
	ken, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("ken"), Password: "password1", DisplayName: "Ken", Role: "staff"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE service_staff SET user_id=$2 WHERE id=$1`, s.staff["Ken"], ken)
	noErr(t, err)

	today := storeDay(s.svcShop)
	report := func(step string) {
		t.Helper()
		r, err := a.Commission(ctx, s.branchID, today, today, 0)
		noErr(t, err)
		var row *app.CommissionRow
		for _, x := range r.Rows {
			if x.Name == "Ken" {
				row = x
			}
		}
		if row == nil || row.Service != 40179 || row.Commission != 12054 || row.Chosen != 1 || r.Total.Commission != 12054 {
			t.Fatalf("GJ-S3 %s: Ken %+v total %+v, hand-worked base 401.79, commission 120.54", step, row, r.Total)
		}
		checked(t, "GJ-S3 "+step, o.ID)
	}
	mine := func(step string, want int) {
		t.Helper()
		m, err := a.MyCommissionOf(ctx, ken, today, today)
		noErr(t, err)
		if len(m) != want || (want == 1 && (m[0].BranchID != s.branchID || m[0].Report.Total.Commission != 12054)) {
			t.Fatalf("GJ-S3 %s: Ken's own %+v", step, m)
		}
	}
	report("on")
	mine("on", 1)

	_, err = a.SetFeature(ctx, boss, s.branchID, "commission", false)
	noErr(t, err)
	report("turned off")
	mine("turned off", 0)

	_, err = a.SetFeature(ctx, boss, s.branchID, "commission", true)
	noErr(t, err)
	report("on again")
	mine("on again", 1)
}
