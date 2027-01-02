package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// what needs 员工 (GJ23), 配送's own first
var needStaff = []string{"dispatch", "handoff_check", "rider_chat", "riders", "own_riders", "training", "checklists", "rota", "requests", "attendance", "roles"}

// 员工 off (docs/MERCHANT_FEATURES_DESIGN.md §22.5, GJ31): it waits for what
// needs it and for the people who still sign in; then nobody is added or let
// in again, by the store or its head office, while the owner keeps their own
// account and runs the store alone. The money of an order is as before:
// checked after every step (docs/PRICING_CHECK.md §3 row 203).
func TestStaffOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	off, yes := false, true

	c, err := a.FeatureOffCheck(ctx, s.branchID, "staff")
	noErr(t, err)
	for _, k := range []string{"own_riders", "training", "checklists", "rota", "requests", "attendance", "roles"} {
		if !slices.Contains(c.NeededBy, k) {
			t.Fatalf("%s does not need 员工: %v", k, c.NeededBy)
		}
	}
	for _, k := range needStaff {
		switchModule(t, s.branchID, k, false)
	}
	_, err = a.SetFeature(ctx, owner, s.branchID, "staff", false)
	wantCode(t, err, "FEATURE_IN_USE")
	c, err = a.FeatureOffCheck(ctx, s.branchID, "staff")
	noErr(t, err)
	if len(c.Blocks) != 1 || c.Blocks[0].Kind != "staff_active" || c.Blocks[0].Count != 2 || !slices.Equal(c.Blocks[0].Items, []string{"R1", "R2"}) {
		t.Fatalf("still signing in: %+v", c.Blocks)
	}
	noErr(t, a.UpdateStaff(ctx, s.branchID, s.rider1, app.StaffPatch{Active: &off}, owner))
	noErr(t, a.DeleteStaff(ctx, s.branchID, s.rider2, owner))
	_, err = a.SetFeature(ctx, owner, s.branchID, "staff", false)
	noErr(t, err)

	// ---- off: nobody is added or let in again
	person := func() app.NewUser {
		return app.NewUser{Username: uniq("new"), Password: "password1", DisplayName: "New", Role: "cashier"}
	}
	_, err = a.CreateStaffBy(ctx, s.branchID, person(), owner)
	wantCode(t, err, "FEATURE_OFF")
	wantCode(t, a.UpdateStaff(ctx, s.branchID, s.rider1, app.StaffPatch{Active: &yes}, owner), "FEATURE_OFF")
	// the owner's own account is theirs
	name, pw := "Ana", "password1"
	noErr(t, a.UpdateStaff(ctx, s.branchID, owner.ID, app.StaffPatch{DisplayName: &name}, owner))
	noErr(t, a.ChangeOwnPassword(ctx, s.branchID, "password7", app.OwnPassword{Current: pw}, owner))
	noErr(t, a.ChangeOwnPassword(ctx, s.branchID, pw, app.OwnPassword{Current: "password7"}, owner))

	// and runs the store alone: an order taken, packed, picked up and paid
	me := app.Actor{Type: "staff", ID: owner.ID}
	switchModule(t, s.branchID, "kitchen_plus", false)
	switchModule(t, s.branchID, "kitchen", false)
	o := s.place(t, "pickup", s.cart())
	o, err = a.Accept(ctx, o.ID, o.Version, me)
	noErr(t, err)
	checked(t, "the owner took it", o.ID)
	o, err = a.MadeHere(ctx, o.ID, 1, me)
	noErr(t, err)
	o, err = a.StaffHandoff(ctx, o.ID, me)
	noErr(t, err)
	if o.FulfillmentStatus != "picked_up" || o.PaymentStatus != "paid" {
		t.Fatalf("the owner alone: %s %s", o.FulfillmentStatus, o.PaymentStatus)
	}
	checked(t, "picked up and paid", o.ID)

	// ---- 配送 needs 员工 and brings it back; people are added as before
	switchModule(t, s.branchID, "own_riders", true)
	if on, err := a.FeatureOn(ctx, s.branchID, "staff"); err != nil || !on {
		t.Fatalf("配送 on without 员工: %v %v", on, err)
	}
	noErr(t, a.UpdateStaff(ctx, s.branchID, s.rider1, app.StaffPatch{Active: &yes}, owner))
	_, err = a.CreateStaffBy(ctx, s.branchID, person(), owner)
	noErr(t, err)
}

// The head office adds nobody to a store with 员工 off; the people it has
// there itself do not keep the switch on. A store it opens with people has
// 员工 on, whatever new stores start with.
func TestStaffOffOfAChain(t *testing.T) {
	a, ctx := need(t), context.Background()
	resetPlatformFeatures(ctx, a)
	t.Cleanup(func() { resetPlatformFeatures(ctx, a) })
	c := newChain(t)
	boss := c.scope(t, c.boss)
	for _, k := range needStaff {
		switchModule(t, c.b2, k, false)
	}
	members, err := a.ListStaff(ctx, c.b2)
	noErr(t, err)
	off := false
	for _, m := range members {
		if m.Active && m.Via == "" && m.Role != "owner" {
			noErr(t, a.UpdateStaff(ctx, c.b2, m.ID, app.StaffPatch{Active: &off}, c.boss))
		}
	}
	switchModule(t, c.b2, "staff", false)
	nu := func() *app.NewUser {
		return &app.NewUser{Username: uniq("hq"), Password: "password1", DisplayName: "Joy"}
	}
	_, err = a.HQAddToStore(ctx, boss, c.boss, 0, app.HQAddInput{BranchID: c.b2, Role: "cashier", New: nu()}, time.Now())
	wantCode(t, err, "FEATURE_OFF")
	switchModule(t, c.b2, "staff", true)
	_, err = a.HQAddToStore(ctx, boss, c.boss, 0, app.HQAddInput{BranchID: c.b2, Role: "cashier", New: nu()}, time.Now())
	noErr(t, err)

	// the platform starts new stores without 员工 (and what needs it)
	_, err = a.DB.Exec(ctx, `UPDATE platform_features SET new_for = '{}' WHERE feature IN ('staff', 'own_riders')`)
	noErr(t, err)
	a.ForgetPlatformFeatures()
	opened := func(people []app.HQOpenPerson) bool {
		t.Helper()
		b, err := a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: uniq("分店"), Modes: []string{"pickup"}, Place: manila(), From: c.branchID, People: people})
		noErr(t, err)
		on, err := a.FeatureOn(ctx, b.BranchID, "staff")
		noErr(t, err)
		return on
	}
	if opened(nil) {
		t.Fatal("opened with nobody: 员工 on")
	}
	if !opened([]app.HQOpenPerson{{New: nu(), Role: "cashier"}}) {
		t.Fatal("opened with people: 员工 off")
	}
}

// A merchant who only hires has no 进阶功能 and adds people as it always
// did; once it sells, 员工 is on while it has people, whatever the platform
// has new stores start with.
func TestStaffOfAHiringMerchantThatSells(t *testing.T) {
	a, ctx := need(t), context.Background()
	resetPlatformFeatures(ctx, a)
	t.Cleanup(func() { resetPlatformFeatures(ctx, a) })
	_, err := a.DB.Exec(ctx, `UPDATE platform_features SET new_for = '{}' WHERE feature IN ('staff', 'own_riders')`)
	noErr(t, err)
	a.ForgetPlatformFeatures()
	for _, people := range []bool{false, true} {
		out := signup(t, hireOnlyInput(signupPhone()))
		if people {
			_, err := a.CreateStaffBy(ctx, out.BranchID, app.NewUser{Username: uniq("hi"), Password: "password1", DisplayName: "Joy", Role: "manager"}, out.User)
			noErr(t, err)
		}
		noErr(t, a.OpenOrdering(ctx, out.BranchID, []string{"pickup"}, app.Actor{Type: "user", ID: out.User.ID}))
		if on, err := a.FeatureOn(ctx, out.BranchID, "staff"); err != nil || on != people {
			t.Fatalf("with people %v: 员工 on %v, %v", people, on, err)
		}
	}
}
