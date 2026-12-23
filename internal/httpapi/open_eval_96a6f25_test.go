package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// What the evaluation of the merchants' open API at main 96a6f25
// (2026-12-23) found, fixed: each test here failed before its fix.

// jobApplication is a job of the store with one application to it.
func jobApplication(t *testing.T, f *fixture, title string) int64 {
	t.Helper()
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=14.6, lng=120.98, address='1 Rizal St', country_code='PH', city=$2, district='D',
		opened_at=now() - interval '90 days', created_at=now() - interval '90 days' WHERE id=$1`, f.branchID, uniq("city"))
	noErr(t, err)
	job, err := a.CreateJob(ctx, f.branchID, 0, app.JobIn{Category: "waiter", Title: title, Kind: "part", Headcount: 2,
		PayMin: 70000, PayMax: 85000, PayUnit: "day", Perks: []string{"meals"}, Langs: []app.JobLang{{Code: "zh", Level: "speak"}},
		Experience: "any", Permit: "have", Body: "周六周日中午，招待客人、上菜、收台。"}, uniq("k"))
	noErr(t, err)
	// out now, whatever the platform's rules hold a new store's job for
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET status='published', phase='open' WHERE id=$1`, job.ID)
	noErr(t, err)
	cid := customerID(t, verifiedCustomer(t))
	_, err = a.SaveSeekerCard(ctx, cid, app.SeekerCard{Name: "小林", Wants: []string{"waiter"}, Kinds: []string{"part"},
		Days: []int{6, 7}, Parts: []string{"noon"}, Area: "Binondo", Langs: []app.JobLang{{Code: "zh", Level: "fluent"}},
		Experience: []app.SeekerExp{{Cat: "waiter", Span: "y1"}}, Intro: "做过一年服务员", AgeOK: true}, false)
	noErr(t, err)
	out, err := a.Apply(ctx, cid, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	return out.ID
}

// A key marks an applicant hired, and never makes the member of staff's
// account with it: staff accounts are people's to make
// (docs/OPEN_API_DESIGN.md §6.3). The hire page's own switch for that
// (add_staff) made one for a key, signed in like any cashier and out of the
// key's reach to stop.
func TestEvalKeyHireMakesNoStaffAccount(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{
		"perms": []string{app.PermHireManage, app.PermStaffView, app.PermStaffManage}, "pii": true})
	as := []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	c := keyed(t, token)
	users := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM user_branch_roles WHERE branch_id=$1`, f.branchID).Scan(&n))
		return
	}
	before := users()

	id := jobApplication(t, f, "周末服务员")
	path := fmt.Sprintf("/merchant/branches/%d/hire/applications/%d/hire", f.branchID, id)
	name := uniq("hired")
	staff := map[string]any{"username": name, "password": "password1", "display_name": "小林", "role": "cashier"}
	// however the field is spelled, as the binding reads it
	for _, field := range []string{"add_staff", "Add_Staff", "ADD_STAFF"} {
		out := c.want(403, "KEY_NOT_ALLOWED", "POST", path, map[string]any{field: true, "staff": staff}, as...)
		if d := out["error"].(map[string]any)["details"].(map[string]any); d["why"] != "never" {
			t.Fatalf("%s: %v", field, d)
		}
	}
	c.want(403, "KEY_NOT_ALLOWED", "POST", path, map[string]any{"add_staff": false, "Add_Staff": true, "staff": staff}, as...)
	if n := users(); n != before {
		t.Fatalf("a key made staff: %d, were %d", n, before)
	}
	newClient(t).want(401, "BAD_CREDENTIALS", "POST", "/auth/login", map[string]string{"username": name, "password": "password1"})
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM hire_applications WHERE id=$1`, id).Scan(&status))
	if status == "hired" {
		t.Fatal("a refused hire marked the application")
	}

	// the function refuses a key too, whatever route reaches it
	caller, err := a.OpenCallerByKey(ctx, token)
	noErr(t, err)
	_, err = a.Hire(ctx, f.branchID, caller.User, id, app.HireIn{AddStaff: true,
		Staff: app.NewUser{Username: name, Password: "password1", DisplayName: "小林", Role: "cashier"}})
	var e *app.Error
	if !errors.As(err, &e) || e.Code != "KEY_NOT_ALLOWED" {
		t.Fatalf("the function with a key: %v", err)
	}

	// hired without an account is a key's, as the page sends it
	c.want(200, "", "POST", path, map[string]any{"add_staff": false}, as...)
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM hire_applications WHERE id=$1`, id).Scan(&status))
	if status != "hired" || users() != before {
		t.Fatalf("hired by a key: %s, staff %d (were %d)", status, users(), before)
	}

	// a person with the staff page still hires with an account
	id2 := jobApplication(t, f, "平日晚班服务员")
	out := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/hire/applications/%d/hire", f.branchID, id2),
		map[string]any{"add_staff": true, "staff": staff})
	if out["user_id"] == nil || users() != before+1 {
		t.Fatalf("hired by the owner: %v, staff %d (were %d)", out, users(), before)
	}
}
