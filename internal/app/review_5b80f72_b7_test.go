package app_test

// Review 5b80f72, batch 7: new stores and the platform's tools (opening,
// archiving, links, jobs, the overview, signing out).

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// B12b-3: a store whose merchant was stopped after it asked to open is not
// opened by the platform.
func TestReviewB7ApproveStopped(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.Approval = "platform" })
	out := signup(t, signupInput(signupPhone()))
	readyToOpen(t, out.BranchID, 0)
	_, err := a.OpenStore(ctx, out.BranchID, true, app.Actor{Type: "staff", ID: out.User.ID})
	noErr(t, err)
	merchant := merchantOfBranch(t, out.BranchID)
	admin := adminActor(t)
	noErr(t, a.SuspendMerchant(ctx, admin, merchant, "checking"))
	_, err = a.ApproveOpen(ctx, admin, merchant)
	wantCode(t, err, "MERCHANT_SUSPENDED")
	var opened *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT opened_at FROM branches WHERE id=$1`, out.BranchID).Scan(&opened))
	if opened != nil {
		t.Fatal("a suspended store was opened")
	}
}

// B12b-4: a second store asking to open shows on the platform's list, with
// the approve button; B12b-9: a store waiting for the platform is not
// archived as never opened.
func TestReviewB7SecondStoreAsks(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.Approval = "platform"; s.ArchiveDays = 14 })
	out := signup(t, signupInput(signupPhone()))
	readyToOpen(t, out.BranchID, 0)
	merchant := merchantOfBranch(t, out.BranchID)
	admin := adminActor(t)
	_, err := a.OpenStore(ctx, out.BranchID, true, app.Actor{Type: "staff", ID: out.User.ID})
	noErr(t, err)

	// fifteen days on, still waiting for the platform: not archived
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET created_at = now() - interval '15 days' WHERE id=$1`, merchant)
	noErr(t, err)
	_, err = a.SweepNewStores(ctx)
	noErr(t, err)
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM merchants WHERE id=$1`, merchant).Scan(&status))
	if status != "active" {
		t.Fatalf("a store waiting for the platform was archived: %s", status)
	}
	n, err := a.ApproveOpen(ctx, admin, merchant)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("opened %d", n)
	}

	// the first store open, a second one asks
	slug := uniq("second")
	second, err := a.CreateBranch(ctx, admin, merchant, app.BranchInput{Name: "Second", Slug: slug, Timezone: "Asia/Bangkok",
		Currency: "THB", Preparing: true})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_requested_at = now(), lat = 13.75, lng = 100.5 WHERE id=$1`, second)
	noErr(t, err)
	readyToOpen(t, second, 0)
	l, err := a.AdminNewStores(ctx, app.NewStoreFilter{Show: "requested", Q: slug})
	noErr(t, err)
	if len(l.Items) != 1 || l.Items[0].BranchID != second || l.Items[0].OpenRequestedAt == nil || l.Counts["requested"] < 1 {
		t.Fatalf("the second store's request: %+v %v", l.Items, l.Counts)
	}
	d, err := a.AdminNewStore(ctx, merchant)
	noErr(t, err)
	if d.BranchID != second || d.OpenRequestedAt == nil {
		t.Fatalf("the drawer shows store %d, asked %v", d.BranchID, d.OpenRequestedAt)
	}
	n, err = a.ApproveOpen(ctx, admin, merchant)
	noErr(t, err)
	var opened *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT opened_at FROM branches WHERE id=$1`, second).Scan(&opened))
	if n != 1 || opened == nil {
		t.Fatalf("the second store: %d opened %v", n, opened)
	}
}

// B12b-5: a merchant who only hired and opens ordering has its days to get
// ready from then, not from when it signed up. B12b-15: the hiring guide's
// job may be put off.
func TestReviewB7HireOpensOrdering(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.ArchiveDays = 90 })
	out := signup(t, hireOnlyInput(signupPhone()))
	merchant := merchantOfBranch(t, out.BranchID)
	_, err := a.DB.Exec(ctx, `UPDATE merchants SET created_at = now() - interval '120 days' WHERE id=$1`, merchant)
	noErr(t, err)
	noErr(t, a.OpenOrdering(ctx, out.BranchID, []string{"pickup"}, app.Actor{Type: "staff", ID: out.User.ID}))
	_, err = a.SweepNewStores(ctx)
	noErr(t, err)
	var status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM merchants WHERE id=$1`, merchant).Scan(&status))
	if status != "active" {
		t.Fatalf("archived as soon as it opened ordering: %s", status)
	}
	// the hiring guide's job and the parcel guide's steps may be put off
	for _, step := range []string{"job", "warehouse", "lines", "handover", "check", "checklist"} {
		noErr(t, a.GuideSkip(ctx, out.BranchID, step, true))
	}
}

// B12b-14: a store that takes bookings or parcels on later gets what
// signing up with them gives: its industry's booking rules and questions,
// the usual parcel extras.
func TestReviewB7ModesLater(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET business_type='massage' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.SaveModes(ctx, s.branchID, []string{"delivery", "pickup", "visit"}, s.staff)
	noErr(t, err)
	var empty bool
	var forms int
	noErr(t, a.DB.QueryRow(ctx, `SELECT booking_settings = '{}'::jsonb, (SELECT count(*) FROM profile_forms WHERE branch_id=$1)
		FROM branches WHERE id=$1`, s.branchID).Scan(&empty, &forms))
	if empty || forms == 0 {
		t.Fatalf("no booking rules (%v) or questions (%d)", empty, forms)
	}
	// rules of its own stay when the way is taken on again
	_, err = a.DB.Exec(ctx, `UPDATE branches SET booking_settings = '{"own": true}' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.SaveModes(ctx, s.branchID, []string{"delivery", "pickup", "visit", "parcel"}, s.staff)
	noErr(t, err)
	var own bool
	var extras int
	noErr(t, a.DB.QueryRow(ctx, `SELECT booking_settings ? 'own', (SELECT count(*) FROM parcel_extras WHERE branch_id=$1)
		FROM branches WHERE id=$1`, s.branchID).Scan(&own, &extras))
	if !own || extras == 0 {
		t.Fatalf("own rules kept %v, parcel extras %d", own, extras)
	}
	_, err = a.SaveModes(ctx, s.branchID, []string{"delivery", "pickup", "parcel"}, s.staff)
	noErr(t, err)
	var again int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_extras WHERE branch_id=$1`, s.branchID).Scan(&again))
	if again != extras {
		t.Fatalf("the extras made again: %d, were %d", again, extras)
	}
}

// B12b-6: a store's link is none of a brand's, nor another store's old one.
func TestReviewB7SlugTaken(t *testing.T) {
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	s := newStore(t, true)
	merchant := merchantOfBranch(t, s.branchID)
	br, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "Noodle", Code: brandCode("N"), Delivery: true})
	noErr(t, err)
	in := func(slug string) app.BranchInput {
		return app.BranchInput{Name: "B", Slug: slug, Timezone: "Asia/Manila", Currency: "PHP"}
	}
	_, err = a.CreateBranch(ctx, admin, merchant, in(br.Slug))
	wantCode(t, err, "SLUG_TAKEN")

	// the store moves: its old link still leads to it
	other := newStore(t, true)
	old := s.slug
	noErr(t, a.UpdateBranch(ctx, admin, s.branchID, in(uniq("moved"))))
	_, err = a.CreateBranch(ctx, admin, merchant, in(old))
	wantCode(t, err, "SLUG_TAKEN")
	wantCode(t, a.UpdateBranch(ctx, admin, other.branchID, in(old)), "SLUG_TAKEN")
	wantCode(t, a.UpdateBranch(ctx, admin, other.branchID, in(br.Slug)), "SLUG_TAKEN")
	// a new brand does not take it either
	br2, err := a.CreateBrand(ctx, other.branchID, other.staff, app.BrandInput{Name: "Rice", Code: brandCode("R"), Delivery: true})
	noErr(t, err)
	if br2.Slug == old {
		t.Fatalf("a brand took the old link %q", old)
	}
	// the store takes its own old link back
	noErr(t, a.UpdateBranch(ctx, admin, s.branchID, in(old)))
}

// B12b-11: a training video's job given up leaves its file failed, to
// upload again, not processing for good.
func TestReviewB7DiscardTrainingJob(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	merchant := merchantOfBranch(t, s.branchID)
	var file, job int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO training_files (merchant_id, branch_id, kind, mime, src_mime, src_data, state)
		VALUES ($1, $2, 'video', 'video/mp4', 'video/mp4', '\x00'::bytea, 'processing') RETURNING id`, merchant, s.branchID).Scan(&file))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO jobs (kind, payload, run_at, attempts)
		VALUES ('training_video', jsonb_build_object('file', $1::bigint), now() + interval '1 hour', 2) RETURNING id`, file).Scan(&job))
	defer func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM jobs WHERE id=$1`, job)
	}()
	admin := adminActor(t)
	noErr(t, a.DiscardJob(ctx, admin, job))
	var state, msg string
	noErr(t, a.DB.QueryRow(ctx, `SELECT state, error FROM training_files WHERE id=$1`, file).Scan(&state, &msg))
	if state != "failed" || msg == "" {
		t.Fatalf("the file after its job was given up: %s %q", state, msg)
	}
	// brought back, it is processing again
	noErr(t, a.RetryJob(ctx, admin, job))
	noErr(t, a.DB.QueryRow(ctx, `SELECT state FROM training_files WHERE id=$1`, file).Scan(&state))
	if state != "processing" {
		t.Fatalf("retried: %s", state)
	}
	noErr(t, a.DiscardJob(ctx, admin, job))
}

// B12b-12: a store still getting ready is not open on the overview,
// whatever its hours.
func TestReviewB7OverviewOpen(t *testing.T) {
	a, ctx := need(t), context.Background()
	before, err := a.AdminOverview(ctx)
	noErr(t, err)
	out := signup(t, signupInput(signupPhone()))
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, out.BranchID)
	noErr(t, err)
	after, err := a.AdminOverview(ctx)
	noErr(t, err)
	if after.StoresTotal != before.StoresTotal+1 || after.StoresOpen != before.StoresOpen {
		t.Fatalf("stores %d → %d, open %d → %d", before.StoresTotal, after.StoresTotal, before.StoresOpen, after.StoresOpen)
	}
}

// B12b-20: no opening reminder to a store waiting for the platform, nor to
// one stopped.
func TestReviewB7RemindersSkip(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.Approval = "platform" })
	asked := signup(t, signupInput(signupPhone()))
	readyToOpen(t, asked.BranchID, 0)
	_, err := a.OpenStore(ctx, asked.BranchID, true, app.Actor{Type: "staff", ID: asked.User.ID})
	noErr(t, err)
	stopped := signup(t, signupInput(signupPhone()))
	noErr(t, a.SuspendMerchant(ctx, adminActor(t), merchantOfBranch(t, stopped.BranchID), "checking"))
	due := signup(t, signupInput(signupPhone()))
	for _, b := range []int64{asked.BranchID, stopped.BranchID, due.BranchID} {
		_, err = a.DB.Exec(ctx, `UPDATE branches SET created_at = now() - interval '2 days' WHERE id=$1`, b)
		noErr(t, err)
	}
	_, err = a.RemindPreparing(ctx)
	noErr(t, err)
	reminded := func(b int64) []int32 {
		var days []int32
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce((SELECT reminded FROM branch_onboarding WHERE branch_id=$1), '{}')`, b).Scan(&days))
		return days
	}
	if d := reminded(asked.BranchID); len(d) != 0 {
		t.Fatalf("the store waiting for the platform was reminded %v", d)
	}
	if d := reminded(stopped.BranchID); len(d) != 0 {
		t.Fatalf("the stopped store was reminded %v", d)
	}
	if d := reminded(due.BranchID); !slices.Equal(d, []int32{1}) {
		t.Fatalf("the store getting ready: %v", d)
	}
}

// B12b-13: staff signed out because their store was deleted are off their
// shift too.
func TestReviewB7DeleteEndsShifts(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	cashier := uniq("c")
	id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: cashier, Password: "password1", DisplayName: "C", Role: "cashier"})
	noErr(t, err)
	userByLogin(t, cashier)
	var hash []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT token_hash FROM sessions WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, id).Scan(&hash))
	var shift int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO staff_shifts (user_id, branch_id, started_at, session) VALUES ($1, $2, now() - interval '1 hour', $3)
		RETURNING id`, id, s.branchID, hash).Scan(&shift))
	merchant := merchantOfBranch(t, s.branchID)
	admin := adminActor(t)
	noErr(t, a.SuspendMerchant(ctx, admin, merchant, "closing"))
	noErr(t, a.DeleteMerchant(ctx, admin, merchant, "T"))
	var ended *time.Time
	var sessions int
	noErr(t, a.DB.QueryRow(ctx, `SELECT ended_at, (SELECT count(*) FROM sessions WHERE user_id=$2) FROM staff_shifts WHERE id=$1`,
		shift, id).Scan(&ended, &sessions))
	if ended == nil || sessions != 0 {
		t.Fatalf("after the delete: shift ended %v, %d sessions", ended, sessions)
	}
}
