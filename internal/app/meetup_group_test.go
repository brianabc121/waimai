package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 活动群先进群聊聊 (docs/MEETUP_GROUP_DESIGN.md HZ76–HZ91): one who only
// wants to come is in the meetup's group first, for the host's hours, or
// until sign-ups close; let go then unless they signed up, and back in only
// by signing up.

// preUntilOf is when the customer is let go from the group unless they sign
// up; nil when they are in it as one signed up, or not in it.
func preUntilOf(t *testing.T, groupID, customerID int64) *time.Time {
	t.Helper()
	var u *time.Time
	err := testApp.DB.QueryRow(context.Background(), `SELECT meetup_until FROM chat_group_members WHERE group_id=$1 AND customer_id=$2
		AND left_at IS NULL`, groupID, customerID).Scan(&u)
	if err != nil && !strings.Contains(err.Error(), "no rows") {
		noErr(t, err)
	}
	return u
}

// preAt moves one's time in the group: until so long from now, in it since so long ago.
func preAt(t *testing.T, groupID, customerID int64, until, since time.Duration) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE chat_group_members SET meetup_until = now() + $3::interval,
		joined_at = now() - $4::interval WHERE group_id=$1 AND customer_id=$2`, groupID, customerID, until.String(), since.String())
	noErr(t, err)
}

func aboutAt(t *testing.T, what string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil || got.Sub(want).Abs() > 2*time.Minute {
		t.Fatalf("%s: %v, want about %v", what, got, want)
	}
}

// Straight in (HZ78, HZ81–HZ86). By hand, the host's 24 hours of the
// default and sign-ups closing 50 hours from now: one coming in now is let
// go 24 hours from now. With 2 hours: 2 hours from now. Told once two hours
// before (they were in it longer than that), let go at their time, and the
// ones signed up stay; sign-ups closed: all not signed up go at once.
func TestMeetupPreGroup(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	hp := meetupPage(t, host, m.Code)
	if !hp.GroupOn || hp.GroupAsk || hp.GroupHours != 24 {
		t.Fatalf("a public place, no asking: straight in, for 24 hours: %v %v %d", hp.GroupOn, hp.GroupAsk, hp.GroupHours)
	}
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)

	// ann comes in before signing up
	j, err := testApp.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	gid := j.GroupID
	aboutAt(t, "ann's time", j.Until, time.Now().Add(24*time.Hour))
	if j.Asked || gid == 0 || !inGroup(t, gid, ann) {
		t.Fatalf("ann is in it: %+v", j)
	}
	if p := meetupPage(t, ann, m.Code); p.MyGroup != "pre" || p.GroupID != gid || p.GroupPre != 1 || p.Going != 1 {
		t.Fatalf("her page: in it, not signed up: %q %d %d", p.MyGroup, p.GroupPre, p.Going)
	}
	people, err := testApp.MeetupGroupPeopleOf(ctx, host, m.ID)
	noErr(t, err)
	if people.Signed != 1 || len(people.Pre) != 1 || people.Pre[0].Who.Handle != handleOf(t, ann) || people.Pre[0].Until == nil {
		t.Fatalf("the host sees her apart, with her time: %+v", people)
	}
	_, err = testApp.MeetupGroupPeopleOf(ctx, ann, m.ID)
	wantCode(t, err, "MEETUP_NOT_HOST")
	// again: where she is, her time not moved on
	again, err := testApp.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	if again.GroupID != gid || again.Until == nil || again.Until.Sub(*j.Until).Abs() > time.Millisecond {
		t.Fatalf("in it already: %+v", again)
	}

	// not in private while she has not signed up, either way (HZ86)
	_, err = testApp.StartDM(ctx, ann, handleOf(t, host))
	wantCode(t, err, "DM_MEETUP_PRE")
	_, err = testApp.StartDM(ctx, host, handleOf(t, ann))
	wantCode(t, err, "DM_MEETUP_PRE")

	// she signs up: one of them, no time any more
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if preUntilOf(t, gid, ann) != nil || !inGroup(t, gid, ann) {
		t.Fatal("signed up, in it for good")
	}
	if p := meetupPage(t, ann, m.Code); p.MyGroup != "in" || p.GroupUntil != nil {
		t.Fatalf("signed up: %q", p.MyGroup)
	}
	_, err = testApp.StartDM(ctx, ann, handleOf(t, host))
	noErr(t, err)

	// the host's hours: 2/6/12/24/48/72 only; those in it keep theirs
	wantCode(t, testApp.SetMeetupGroupWith(ctx, host, m.ID, app.MeetupGroupSet{On: true, Hours: 7}), "VALIDATION")
	wantCode(t, testApp.SetMeetupGroupWith(ctx, ann, m.ID, app.MeetupGroupSet{On: true, Hours: 2}), "MEETUP_NOT_HOST")
	noErr(t, testApp.SetMeetupGroupWith(ctx, host, m.ID, app.MeetupGroupSet{On: true, Hours: 2}))
	jb, err := testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	aboutAt(t, "bob's time, 2 hours", jb.Until, time.Now().Add(2*time.Hour))
	noErr(t, testApp.SetMeetupGroupWith(ctx, host, m.ID, app.MeetupGroupSet{On: true, Hours: 24}))
	aboutAt(t, "bob keeps his", preUntilOf(t, gid, bob), time.Now().Add(2*time.Hour))

	// near his time: told once (he was in it longer than the two hours)
	preAt(t, gid, bob, 90*time.Minute, 5*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, bob, "meetup.group_soon") != 1 || !inGroup(t, gid, bob) {
		t.Fatalf("told once: %d", msgs(t, bob, "meetup.group_soon"))
	}
	// one whose whole time is two hours is not told
	jc, err := testApp.JoinMeetupGroup(ctx, cat, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	preAt(t, gid, cat, 90*time.Minute, 30*time.Minute)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if jc.GroupID != gid || msgs(t, cat, "meetup.group_soon") != 0 {
		t.Fatal("cat came in for two hours: not told")
	}

	// his time is up: let go, told; ann signed up stays
	preAt(t, gid, bob, -time.Minute, 24*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if inGroup(t, gid, bob) || msgs(t, bob, "meetup.group_out") != 1 || !inGroup(t, gid, ann) || !inGroup(t, gid, cat) {
		t.Fatal("bob let go, ann and cat in it")
	}
	var how string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT left_how FROM chat_group_members WHERE group_id=$1 AND customer_id=$2`, gid, bob).Scan(&how))
	if how != "meetup_pre" {
		t.Fatalf("let go by his time: %s", how)
	}
	// back in only by signing up (HZ84)
	if p := meetupPage(t, bob, m.Code); p.MyGroup != "out" || p.GroupID != 0 {
		t.Fatalf("his page: let go: %q", p.MyGroup)
	}
	_, err = testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_PRE_OUT")
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if !inGroup(t, gid, bob) || preUntilOf(t, gid, bob) != nil {
		t.Fatal("signed up, bob is back in it")
	}
	// one who signed up and left the meetup is out of the group with it
	noErr(t, testApp.LeaveMeetup(ctx, bob, m.ID))
	if inGroup(t, gid, bob) {
		t.Fatal("bob left the meetup and its group")
	}

	// one who left it of their own comes in again, on a new time
	_, err = testApp.JoinMeetupGroup(ctx, dan, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	noErr(t, testApp.LeaveGroup(ctx, dan, gid))
	jd, err := testApp.JoinMeetupGroup(ctx, dan, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	if jd.GroupID != gid || !inGroup(t, gid, dan) {
		t.Fatal("dan left and came in again")
	}

	// sign-ups close: all not signed up go at once, those signed up stay
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
	noErr(t, err)
	eve := old(t)
	_, err = testApp.JoinMeetupGroup(ctx, eve, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_CLOSED")
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if inGroup(t, gid, cat) || inGroup(t, gid, dan) || !inGroup(t, gid, ann) || !inGroup(t, gid, host) {
		t.Fatal("cat and dan let go at the close, ann and the host stay")
	}
	if msgs(t, cat, "meetup.group_out") != 1 || msgs(t, dan, "meetup.group_out") != 1 {
		t.Fatal("each told")
	}
}

// How many (HZ87, HZ88): a group takes as many not signed up as the
// meetup's places, ten at least; one is in five groups at most without
// signing up, one new one; one who came into ten in an hour, or was let go
// by three hosts in 30 days, asks the host at the next.
func TestMeetupPreGroupLimits(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	host := meetupHost(t)
	on := true
	open := func() *app.SavedMeetup {
		m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
		noErr(t, err)
		return m
	}

	// places 4: ten at least
	m := open()
	for range 10 {
		_, err := testApp.JoinMeetupGroup(ctx, old(t), m.ID, app.MeetupGroupIn{})
		noErr(t, err)
	}
	if p := meetupPage(t, host, m.Code); p.GroupPre != 10 || !p.GroupFull {
		t.Fatalf("ten not signed up, full: %d %v", p.GroupPre, p.GroupFull)
	}
	late := old(t)
	_, err := testApp.JoinMeetupGroup(ctx, late, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_PRE_FULL")
	// signing up still takes them in
	_, err = testApp.JoinMeetup(ctx, late, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if !inGroup(t, meetupPage(t, late, m.Code).GroupID, late) {
		t.Fatal("signed up, in it")
	}

	// five groups at most, one for a new account
	ann := old(t)
	for range 5 {
		_, err := testApp.JoinMeetupGroup(ctx, ann, open().ID, app.MeetupGroupIn{})
		noErr(t, err)
	}
	_, err = testApp.JoinMeetupGroup(ctx, ann, open().ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_PRE_MANY")
	if e, ok := err.(*app.Error); !ok || e.Details.(map[string]any)["limit"] != 5 {
		t.Fatalf("five at most: %v", err)
	}
	newbie := pal(t)
	_, err = testApp.JoinMeetupGroup(ctx, newbie, open().ID, app.MeetupGroupIn{})
	noErr(t, err)
	_, err = testApp.JoinMeetupGroup(ctx, newbie, open().ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_PRE_MANY")

	// ten groups in an hour: the next one asks its host
	bob := old(t)
	for range 10 {
		_, err := testApp.DB.Exec(ctx, `INSERT INTO chat_group_log (group_id, customer_id, action, source) VALUES ($1,$2,'join','meetup_pre')`,
			meetupPage(t, host, m.Code).GroupID, bob)
		noErr(t, err)
	}
	j, err := testApp.JoinMeetupGroup(ctx, bob, open().ID, app.MeetupGroupIn{})
	noErr(t, err)
	if !j.Asked || j.GroupID != 0 {
		t.Fatalf("bob asks: %+v", j)
	}
	// let go by three hosts in 30 days: asks too
	cat := old(t)
	for range 3 {
		h := meetupHost(t)
		x, err := c.start(t, h, func(in *app.MeetupIn) { in.Group = &on })
		noErr(t, err)
		_, err = testApp.JoinMeetupGroup(ctx, cat, x.ID, app.MeetupGroupIn{})
		noErr(t, err)
		g := meetupPage(t, cat, x.Code).GroupID
		noErr(t, testApp.RemoveOwnMember(ctx, h, g, handleOf(t, cat), false))
		if p := meetupPage(t, cat, x.Code); p.MyGroup != "out" {
			t.Fatalf("taken out by its host: %q", p.MyGroup)
		}
		_, err = testApp.JoinMeetupGroup(ctx, cat, x.ID, app.MeetupGroupIn{})
		wantCode(t, err, "MEETUP_PRE_OUT")
	}
	j, err = testApp.JoinMeetupGroup(ctx, cat, open().ID, app.MeetupGroupIn{})
	noErr(t, err)
	if !j.Asked {
		t.Fatalf("cat asks: %+v", j)
	}
}

// Asking the host (HZ79, HZ82): the host's yes lets one in on their time,
// no is not explained and keeps them from asking again for a while; one
// may take it back; it lapses when sign-ups close. A private place's
// meetup asks unless its host says no.
func TestMeetupPreGroupAsk(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.Group, in.PlaceKind, in.PlaceName, in.PlaceLine = &on, "private", "我家", "Unit 12, Rockwell"
	})
	noErr(t, err)
	if p := meetupPage(t, host, m.Code); !p.GroupAsk {
		t.Fatal("a private place: asking, unless its host says no")
	}
	ann, bob, cat := old(t), old(t), old(t)
	j, err := testApp.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{Note: "想先问问路线"})
	noErr(t, err)
	if !j.Asked || j.GroupID != 0 {
		t.Fatalf("ann asks: %+v", j)
	}
	var gid int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM chat_groups WHERE meetup_id=$1 AND status='active'`, m.ID).Scan(&gid))
	if inGroup(t, gid, ann) || meetupPage(t, ann, m.Code).MyGroup != "asked" {
		t.Fatal("ann waits")
	}
	if p := meetupPage(t, host, m.Code); p.GroupAsks != 1 {
		t.Fatalf("its host sees one asking: %d", p.GroupAsks)
	}
	_, err = testApp.MeetupGroupAsks(ctx, ann, m.ID)
	wantCode(t, err, "NOT_MEMBER")
	asks, err := testApp.MeetupGroupAsks(ctx, host, m.ID)
	noErr(t, err)
	if len(asks) != 1 || asks[0].Note != "想先问问路线" {
		t.Fatalf("its host's list: %+v", asks)
	}
	noErr(t, testApp.DecideMeetupGroupAsk(ctx, host, m.ID, asks[0].ID, true))
	if !inGroup(t, gid, ann) || msgs(t, ann, "meetup.group_in") != 1 {
		t.Fatal("let in, told")
	}
	aboutAt(t, "her time from the yes", preUntilOf(t, gid, ann), time.Now().Add(24*time.Hour))

	// bob asks and takes it back; asks again and is told no
	_, err = testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	noErr(t, testApp.WithdrawMeetupGroupAsk(ctx, bob, m.ID))
	if p := meetupPage(t, bob, m.Code); p.MyGroup != "" {
		t.Fatalf("taken back: %q", p.MyGroup)
	}
	_, err = testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	asks, err = testApp.MeetupGroupAsks(ctx, host, m.ID)
	noErr(t, err)
	if len(asks) != 1 {
		t.Fatalf("bob's again: %+v", asks)
	}
	noErr(t, testApp.DecideMeetupGroupAsk(ctx, host, m.ID, asks[0].ID, false))
	if inGroup(t, gid, bob) || msgs(t, bob, "meetup.group_no") != 1 {
		t.Fatal("not let in, told")
	}
	_, err = testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "JOIN_WAIT")
	// signing up still takes him in
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if !inGroup(t, gid, bob) {
		t.Fatal("bob signed up, in it")
	}

	// cat asks; sign-ups close: it lapses
	_, err = testApp.JoinMeetupGroup(ctx, cat, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM group_join_requests WHERE group_id=$1 AND customer_id=$2`, gid, cat).Scan(&status))
	if status != "expired" || inGroup(t, gid, ann) {
		t.Fatalf("cat's lapsed (%s), ann let go at the close", status)
	}

	// its host says straight in
	m2, err := c.start(t, host, func(in *app.MeetupIn) {
		off := false
		in.Group, in.GroupAsk, in.PlaceKind, in.PlaceName, in.PlaceLine = &on, &off, "private", "我家", "Unit 12, Rockwell"
	})
	noErr(t, err)
	j, err = testApp.JoinMeetupGroup(ctx, cat, m2.ID, app.MeetupGroupIn{})
	noErr(t, err)
	if j.Asked || j.GroupID == 0 {
		t.Fatalf("straight in: %+v", j)
	}
}

// Called off (HZ90): its group says so and closes three days after, not to
// be kept; nobody is let go meanwhile. Taken down by the platform: it
// closes at once.
func TestMeetupPreGroupCalledOff(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	host := meetupHost(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	ann, bob := old(t), old(t)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	j, err := testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	noErr(t, err)
	gid := j.GroupID
	noErr(t, testApp.CancelMeetup(ctx, host, m.ID, "下雨了"))
	var lines int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='sys' AND body LIKE '%meetup_off%'`, gid).Scan(&lines))
	if lines != 1 || !inGroup(t, gid, ann) || !inGroup(t, gid, bob) {
		t.Fatalf("the group says it, all still in it: %d", lines)
	}
	wantCode(t, testApp.KeepMeetupGroup(ctx, host, m.ID), "MEETUP_GROUP_KEEP")
	preAt(t, gid, bob, -time.Minute, 24*time.Hour)
	endedAgo(t, m.ID, 2*24*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, gid).Scan(&status))
	if status != "active" || !inGroup(t, gid, bob) {
		t.Fatalf("two days after: still there, bob too: %s", status)
	}
	endedAgo(t, m.ID, 3*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, gid).Scan(&status))
	if status != "dissolved" || inGroup(t, gid, ann) {
		t.Fatalf("three days after: closed: %s", status)
	}

	// taken down by the platform: at once
	x, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	j, err = testApp.JoinMeetupGroup(ctx, bob, x.ID, app.MeetupGroupIn{})
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "post", ID: x.PostID, Reason: "scam"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, x.PostID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, j.GroupID).Scan(&status))
	if status != "dissolved" || inGroup(t, j.GroupID, bob) {
		t.Fatalf("taken down: closed at once: %s", status)
	}
}
