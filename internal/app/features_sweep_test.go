package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家端普通版和进阶功能第三批② (docs/MERCHANT_FEATURES_DESIGN.md §13, GJ19,
// §21.10): the worker's reminders pass over a store with the feature off,
// and come again once it is on.
func TestFeatureOffNotSwept(t *testing.T) {
	a, ctx := need(t), context.Background()
	f := newRqFixture(t)
	now := time.Now()
	_, err := a.SaveRequestSettings(ctx, f.owner, f.s.branchID, app.RequestSettings{NoticeDays: 3, PunchFlag: 3, ProofDays: 90, DayHours: 8})
	noErr(t, err)
	late, err := a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "other", Title: "调到晚班"}, now.Add(-25*time.Hour))
	noErr(t, err)
	reminded := func() bool {
		t.Helper()
		var yes bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT reminded_at IS NOT NULL FROM staff_requests WHERE id = $1`, late.ID).Scan(&yes))
		return yes
	}
	// off (as the platform's switch or a test turns it; the owner's waits
	// for the request): not reminded
	setFeature(t, f.s.branchID, "requests", false)
	_, err = a.RemindRequestsAt(ctx, now)
	noErr(t, err)
	if reminded() {
		t.Fatal("reminded of a store with 申请审批 off")
	}
	setFeature(t, f.s.branchID, "requests", true)
	_, err = a.RemindRequestsAt(ctx, now)
	noErr(t, err)
	if !reminded() {
		t.Fatal("not reminded once on again")
	}

	// the menu's numbers: those of the features off are not counted
	f2 := newStore(t, true)
	if u := userByLogin(t, f2.ownerName); u.FeatureAway(f2.branchID, "checklists") {
		t.Fatal("a store made before has 每日清单 on")
	}
	setFeature(t, f2.branchID, "checklists", false)
	u := userByLogin(t, f2.ownerName)
	if !u.FeatureAway(f2.branchID, "checklists") || u.FeatureAway(f2.branchID, "promos") || u.FeatureAway(f2.branchID+1000000, "checklists") {
		t.Fatal("FeatureAway")
	}
}
