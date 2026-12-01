package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The security findings of the code review of 58fcf7d (2026-12-01), batch 2:
// H1–H3, M1–M9, L1–L9.

// H1: a number typed into the back office is not a verified one. An owner
// who left a back office open cannot have their account taken over by
// someone typing their own number in and asking for a texted code.
func TestStaffNumberTypedInIsNotVerified(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	phone := signupPhone()
	out := signup(t, signupInput(phone))
	owner := userByLogin(t, out.User.Username)
	str := func(v string) *string { return &v }

	// the same number saved again with the rest of the form keeps its check
	noErr(t, a.UpdateStaff(ctx, out.BranchID, owner.ID, app.StaffPatch{DisplayName: str("Ann"), Phone: str(phone)}, owner))
	_, _, err := a.LoginTo(ctx, phone, "password1", app.EntryOffice)
	noErr(t, err)

	stranger := signupPhone()
	noErr(t, a.UpdateStaff(ctx, out.BranchID, owner.ID, app.StaffPatch{Phone: str(stranger)}, owner))
	_, err = a.PasswordResetOTP(ctx, stranger, "")
	wantCode(t, err, "PHONE_UNKNOWN")
	_, _, err = a.LoginTo(ctx, stranger, "password1", app.EntryOffice)
	wantCode(t, err, "BAD_CREDENTIALS")
	var verified bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone_verified_at IS NOT NULL FROM users WHERE id=$1`, owner.ID).Scan(&verified))
	if verified {
		t.Fatal("a number typed in is not verified")
	}
	// the old number is free again for its owner to bind
	_, err = a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone)
	noErr(t, err)
	if _, err := a.BindPhoneOTP(ctx, owner.ID, phone, ""); err != nil {
		t.Fatalf("binding the number back: %v", err)
	}
}

// H2: a new password, or the account turned off, ends the person's sign-ins
// as signing out does: the phone gets no more pushes and the shift ends.
func TestStaffSignedOutEverywhere(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	rider := func() int64 {
		name := uniq("r")
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "R", Role: "staff",
			Posts: []app.PostInput{{Kind: app.PostRider}}})
		noErr(t, err)
		token, _, _, err := a.TokenLogin(ctx, name, "password1")
		noErr(t, err)
		_, err = a.RegisterDevice(ctx, id, "android", "fcm-"+name, "1.0", token)
		noErr(t, err)
		_, err = a.SetDuty(ctx, id, true, token)
		noErr(t, err)
		return id
	}
	gone := func(id int64, how string) {
		t.Helper()
		var devices int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM rider_devices WHERE user_id=$1`, id).Scan(&devices))
		st, err := a.RiderStatus(ctx, id)
		noErr(t, err)
		if devices != 0 || st.OnDuty {
			t.Fatalf("%s: %d phones still get pushes, on duty %v", how, devices, st.OnDuty)
		}
	}
	r1 := rider()
	noErr(t, a.ResetStaffPassword(ctx, s.branchID, r1, "password2", owner))
	gone(r1, "new password")
	r2 := rider()
	off := false
	noErr(t, a.UpdateStaff(ctx, s.branchID, r2, app.StaffPatch{Active: &off}, owner))
	gone(r2, "turned off")
	r3 := rider()
	_, err := a.AdminResetPassword(ctx, adminActor(t), r3)
	noErr(t, err)
	gone(r3, "the platform's new password")
}

// M1: one who owns store A and takes orders at store B: B's manager cannot
// change the account (password, number, turning it off), which would reach
// A. What only concerns B, and the form saved as it is, still can.
func TestManagerCannotReachAnotherStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	storeA, storeB := newStore(t, true), newStore(t, true)
	ownerA := userByLogin(t, storeA.ownerName)
	_, err := a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'cashier')`, ownerA.ID, storeB.branchID)
	noErr(t, err)
	mname := uniq("m")
	_, err = a.CreateStaff(ctx, storeB.branchID, app.NewUser{Username: mname, Password: "password1", DisplayName: "M", Role: "manager"})
	noErr(t, err)
	manager := userByLogin(t, mname)
	str := func(v string) *string { return &v }
	off := false

	wantCode(t, a.ResetStaffPassword(ctx, storeB.branchID, ownerA.ID, "password9", manager), "OWNER_ONLY")
	wantCode(t, a.UpdateStaff(ctx, storeB.branchID, ownerA.ID, app.StaffPatch{Active: &off}, manager), "OWNER_ONLY")
	wantCode(t, a.UpdateStaff(ctx, storeB.branchID, ownerA.ID, app.StaffPatch{Phone: str("09170000000")}, manager), "OWNER_ONLY")
	b := staffOf(t, storeB.branchID, ownerA.ID)
	noErr(t, a.UpdateStaff(ctx, storeB.branchID, ownerA.ID, app.StaffPatch{Username: str(b.Username), DisplayName: str(b.DisplayName),
		Phone: str(b.Phone), Posts: &[]app.PostInput{}}, manager))
	_, _, err = a.Login(ctx, storeA.ownerName, "password1")
	noErr(t, err)

	// B's owner, who does not own A, cannot either; A's last owner is not turned off
	ownerB := userByLogin(t, storeB.ownerName)
	wantCode(t, a.UpdateStaff(ctx, storeB.branchID, ownerA.ID, app.StaffPatch{Active: &off}, ownerB), "OWNER_ONLY")
	// one who owns both stores can
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'owner')`, ownerB.ID, storeA.branchID)
	noErr(t, err)
	noErr(t, a.ResetStaffPassword(ctx, storeB.branchID, ownerA.ID, "password8", userByLogin(t, storeB.ownerName)))
}

// M9: a retired account lets its number go: its owner opens a store with it.
func TestDeletedStaffNumberIsFree(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	phone := signupPhone()
	out := signup(t, signupInput(phone))
	second := uniq("o")
	_, err := a.CreateStaff(ctx, out.BranchID, app.NewUser{Username: second, Password: "password1", DisplayName: "O2", Role: "owner"})
	noErr(t, err)
	noErr(t, a.DeleteStaff(ctx, out.BranchID, out.User.ID, userByLogin(t, second)))
	_, err = a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone)
	noErr(t, err)
	again := signup(t, signupInput(phone))
	if again.User.ID == out.User.ID {
		t.Fatal("a new account")
	}
	_, _, err = a.LoginTo(ctx, phone, "password1", app.EntryOffice)
	noErr(t, err)
}

// H3: one who left, was removed or banned reads nothing new by asking for
// the news, as the page does every 30 seconds.
func TestLeftMemberReadsNothingNew(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob, cat, dan := eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	for _, c := range []int64{ann, bob, cat, dan} {
		joinGroup(t, c, code)
	}
	first := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "第一条"})
	noErr(t, a.LeaveGroup(ctx, ann, gid))
	noErr(t, a.RemoveGroupMember(ctx, s.branchID, owner, gid, bob))
	noErr(t, a.BanGroupMember(ctx, s.branchID, owner, gid, cat))
	second := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "踢人以后的消息"})
	// a member still in reacts to the first one: members read the change
	noErr(t, a.GroupReactTo(ctx, dan, gid, first.Seq, "👍"))
	if ch, err := a.GroupChanged(ctx, dan, gid, second.Seq, first.SentAt.Add(-1), "zh"); err != nil || len(ch) == 0 {
		t.Fatalf("a member reads what changed: %v %+v", err, ch)
	}
	for _, c := range []int64{ann, bob, cat} {
		n, err := a.GroupNews(ctx, c, gid, first.Seq, "zh")
		noErr(t, err)
		if len(n.Messages) != 0 || n.State == "" {
			t.Fatalf("customer %d reads %+v after leaving", c, n.Messages)
		}
		ch, err := a.GroupChanged(ctx, c, gid, second.Seq, first.SentAt.Add(-1), "zh")
		noErr(t, err)
		if len(ch) != 0 {
			t.Fatalf("customer %d reads what changed: %+v", c, ch)
		}
	}
}

// M4, M5: a changed post is looked at again when it was one of a new
// writer's first, and one folded after reports stays folded.
func TestChangedPostIsLookedAtAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 1, 20 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	ann := eater(t, s)
	first, err := customerPost(t, ann, s, "第一条晒单")
	noErr(t, err)
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, first.ID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "keep"}))
	if postStatus(t, "post", first.ID) != "published" {
		t.Fatal("let out")
	}
	ed, err := testApp.EditCustomerPost(ctx, ann, first.ID, app.CustomerPostIn{Body: "改成别的内容了", Topic: "show"})
	noErr(t, err)
	if ed.Status != "pending" || postStatus(t, "post", first.ID) != "pending" {
		t.Fatalf("a new writer's first post changed after review: %s", ed.Status)
	}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, first.ID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "keep"}))

	second, err := customerPost(t, ann, s, "第二条")
	noErr(t, err)
	if second.Status != "published" {
		t.Fatalf("the second goes out: %s", second.Status)
	}
	// folded by reports (the platform's fold, set here directly)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET status='folded' WHERE id=$1`, second.ID)
	noErr(t, err)
	ed, err = testApp.EditCustomerPost(ctx, ann, second.ID, app.CustomerPostIn{Body: "第二条改了一下", Topic: "show"})
	noErr(t, err)
	if ed.Status != "folded" || postStatus(t, "post", second.ID) != "folded" {
		t.Fatalf("folded and changed: %s", ed.Status)
	}
}

// M6: the community's sign-up form does not change a muted customer's name,
// nor a name changed in the last 7 days.
func TestJoiningAgainKeepsNameRules(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	ann := eater(t, s)
	_, err := testApp.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: "安安"})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET name_at = now() WHERE customer_id=$1`, ann)
	noErr(t, err)
	_, err = testApp.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: "又改名"})
	wantCode(t, err, "NAME_TOO_SOON")
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET name_at = now() - interval '8 days', muted_until = now() + interval '1 day'
		WHERE customer_id=$1`, ann)
	noErr(t, err)
	_, err = testApp.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: "禁言中改名"})
	wantCode(t, err, "MUTED")
	var name string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT nickname FROM customers WHERE id=$1`, ann).Scan(&name))
	if name != "安安" {
		t.Fatalf("the name became %q", name)
	}
}

// M7: an application the store said no to stays a "no" when the applicant
// takes it back: sending it again is not a new application.
func TestRejectedApplicationStaysRejected(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))
	owner := hireOwner(t, s)
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	ap, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, SharePhone: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.RejectApplication(ctx, s.branchID, owner.ID, ap.ID, "hours"))
	noErr(t, testApp.WithdrawApplication(ctx, cust, ap.ID))
	if st := mustApplication(t, ap.ID); st != "rejected" {
		t.Fatalf("taken back after a no: %s", st)
	}
	var card, phone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT card::text, phone FROM hire_applications WHERE id=$1`, ap.ID).Scan(&card, &phone))
	if card != "{}" || phone != "" {
		t.Fatalf("the copy of the card goes: %s %s", card, phone)
	}
	_, err = testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	wantCode(t, err, "APPLIED")
}

// L6: one blocked either way cannot like the post, and is not named among
// those who liked it.
func TestBlockedCannotLike(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	ann, bob := eater(t, s), eater(t, s)
	_, err := testApp.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true, Nickname: "阿博"})
	noErr(t, err)
	post, err := customerPost(t, ann, s, "安的动态")
	noErr(t, err)
	_, err = testApp.LikePost(ctx, bob, post.ID, true)
	noErr(t, err)
	d, err := testApp.PostDetail(ctx, app.PostViewer{CustomerID: ann}, post.ID)
	noErr(t, err)
	if len(d.Likers) != 1 || d.Likers[0] != "阿博" {
		t.Fatalf("likers %v", d.Likers)
	}
	bobMe, err := testApp.CommunityOf(ctx, bob)
	noErr(t, err)
	noErr(t, testApp.Block(ctx, ann, bobMe.Handle, true))
	d, err = testApp.PostDetail(ctx, app.PostViewer{CustomerID: ann}, post.ID)
	noErr(t, err)
	if len(d.Likers) != 0 {
		t.Fatalf("a blocked liker is named: %v", d.Likers)
	}
	_, err = testApp.LikePost(ctx, bob, post.ID, false)
	noErr(t, err)
	_, err = testApp.LikePost(ctx, bob, post.ID, true)
	wantCode(t, err, "POST_NOT_FOUND")
}
