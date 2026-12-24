package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// inGroup says whether the customer is in the group now.
func inGroup(t *testing.T, groupID, customerID int64) bool {
	t.Helper()
	var in bool
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$2
		AND left_at IS NULL)`, groupID, customerID).Scan(&in))
	return in
}

// endedAgo puts a meetup's end so long ago.
func endedAgo(t *testing.T, id int64, ago time.Duration) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE meetups SET ended_at = now() - $2::interval WHERE id=$1`, id, ago.String())
	noErr(t, err)
}

// The meetup's group (HZ40–HZ42): those going are in it, unless they
// unticked it or left it; nobody comes in by a link; it is none of its
// host's groups; a week after the meetup it closes, or its host keeps it
// with those who stay.
func TestMeetupGroup(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.Group = 8, &on })
	noErr(t, err)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	for _, who := range []int64{ann, cat, dan} {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{NoGroup: true})
	noErr(t, err)
	p := meetupPage(t, ann, m.Code)
	if !p.GroupOn || p.GroupID == 0 {
		t.Fatalf("ann going is in its group: %+v", p.GroupOn)
	}
	gid := p.GroupID
	if !inGroup(t, gid, host) || !inGroup(t, gid, ann) || inGroup(t, gid, bob) {
		t.Fatal("the host and ann in it, bob unticked it")
	}
	if meetupPage(t, bob, m.Code).GroupID != 0 {
		t.Fatal("bob's page has no group")
	}
	// none of the host's groups; no link, no handing it over
	q, err := testApp.OwnGroupQuota(ctx, host, "")
	noErr(t, err)
	if q.Owned != 0 {
		t.Fatalf("a meetup's group is none of the host's own groups: %d", q.Owned)
	}
	_, err = testApp.OwnGroupLink(ctx, host, gid)
	wantCode(t, err, "MEETUP_GROUP_LINK")
	wantCode(t, testApp.OfferOwnGroup(ctx, host, gid, handleOf(t, ann)), "MEETUP_GROUP_OWNER")

	// leaving the meetup is leaving the group; leaving the group keeps one out of it
	noErr(t, testApp.LeaveMeetup(ctx, ann, m.ID))
	if inGroup(t, gid, ann) {
		t.Fatal("ann left the meetup and the group")
	}
	noErr(t, testApp.LeaveGroup(ctx, cat, gid))
	var noGroup bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT no_group FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, cat).Scan(&noGroup))
	if inGroup(t, gid, cat) || !noGroup || meetupPage(t, cat, m.Code).GroupID != 0 {
		t.Fatal("cat left the group, still going: the group stays without her")
	}
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if !inGroup(t, gid, ann) {
		t.Fatal("ann signs up again and is in it again")
	}

	// over: kept by its host, with those who say they stay
	wantCode(t, testApp.KeepMeetupGroup(ctx, host, m.ID), "MEETUP_GROUP_KEEP")
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	wantCode(t, testApp.KeepMeetupGroup(ctx, ann, m.ID), "MEETUP_NOT_HOST")
	noErr(t, testApp.KeepMeetupGroup(ctx, host, m.ID))
	if msgs(t, dan, "meetup.group_keep") != 1 || msgs(t, ann, "meetup.group_keep") != 1 {
		t.Fatal("each member is asked whether they stay")
	}
	noErr(t, testApp.StayInMeetupGroup(ctx, dan, gid, true))
	// the day before: said in the group; a week after: who did not stay goes
	endedAgo(t, m.ID, 6*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var warned bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT meetup_warned_at IS NOT NULL FROM chat_groups WHERE id=$1`, gid).Scan(&warned))
	if !warned || !inGroup(t, gid, ann) {
		t.Fatal("warned a day before, all still in it")
	}
	endedAgo(t, m.ID, 7*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var state, status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT meetup_state, status FROM chat_groups WHERE id=$1`, gid).Scan(&state, &status))
	if state != "kept" || status != "active" || !inGroup(t, gid, host) || !inGroup(t, gid, dan) || inGroup(t, gid, ann) {
		t.Fatalf("kept with the host and dan: %s %s", state, status)
	}
	if q, err := testApp.OwnGroupQuota(ctx, host, ""); err != nil || q.Owned != 1 {
		t.Fatalf("kept, it is one of the host's groups: %+v %v", q, err)
	}

	// one not kept closes a week after; a store's meetup has none
	m2, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, bob, m2.ID, app.MeetupJoinIn{})
	noErr(t, err)
	g2 := meetupPage(t, bob, m2.Code).GroupID
	if g2 == 0 {
		t.Fatal("bob is in the second one's group")
	}
	noErr(t, testApp.SetMeetupGroup(ctx, host, m2.ID, false))
	if inGroup(t, g2, bob) || meetupPage(t, host, m2.Code).GroupOn {
		t.Fatal("turned off, the group closes")
	}
	noErr(t, testApp.SetMeetupGroup(ctx, host, m2.ID, true))
	g3 := meetupPage(t, bob, m2.Code).GroupID
	if g3 == 0 || g3 == g2 {
		t.Fatal("on again: a new group with bob in it")
	}
	// its host closes it from the group: the meetup has none
	noErr(t, testApp.DissolveOwnGroup(ctx, host, g3))
	if p := meetupPage(t, host, m2.Code); p.GroupOn || p.GroupID != 0 {
		t.Fatal("closed in the group, the meetup has no group")
	}
	noErr(t, testApp.SetMeetupGroup(ctx, host, m2.ID, true))
	g3 = meetupPage(t, bob, m2.Code).GroupID
	if g3 == 0 {
		t.Fatal("on again after it was closed")
	}
	meetupAt(t, m2.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	endedAgo(t, m2.ID, 7*24*time.Hour+time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, g3).Scan(&status))
	if status != "dissolved" {
		t.Fatalf("closed a week after: %s", status)
	}
}

// Held again (HZ38): its host holds one that is over again; those going to
// it are told once it is out, not who said no more of the host, and one a
// week from a host at most.
func TestMeetupAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, other := meetupHost(t), meetupHost(t)
	meetupRules(t, func(r *app.MeetupRules) { r.MaxOpen, r.PerDay = 20, 20 })
	m1, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 8 })
	noErr(t, err)
	ann, bob, cat := old(t), old(t), old(t)
	for _, who := range []int64{ann, bob, cat} {
		_, err := testApp.JoinMeetup(ctx, who, m1.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	// only the host's own, once it is over
	_, err = c.start(t, host, func(in *app.MeetupIn) { in.AgainOf = m1.ID })
	wantCode(t, err, "MEETUP_AGAIN")
	meetupAt(t, m1.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	_, err = c.start(t, other, func(in *app.MeetupIn) { in.AgainOf = m1.ID })
	wantCode(t, err, "MEETUP_AGAIN")

	m2, err := c.start(t, host, func(in *app.MeetupIn) { in.AgainOf = m1.ID })
	noErr(t, err)
	// cat said no more of this host's, on its page
	if p := meetupPage(t, cat, m2.Code); p.AgainOff == nil || *p.AgainOff {
		t.Fatal("cat may say no more of this host's")
	}
	noErr(t, testApp.SetMeetupAgainOff(ctx, cat, m2.ID, true))
	_, err = testApp.JoinMeetup(ctx, bob, m2.ID, app.MeetupJoinIn{})
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, ann, "meetup.again") != 1 || msgs(t, bob, "meetup.again") != 0 || msgs(t, cat, "meetup.again") != 0 || msgs(t, host, "meetup.again") != 0 {
		t.Fatal("ann is told; bob signed up already, cat said no more, the host is not told")
	}
	// held again within the week: told once a week
	m3, err := c.start(t, host, func(in *app.MeetupIn) { in.AgainOf = m1.ID })
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, ann, "meetup.again") != 1 {
		t.Fatal("one a week from a host")
	}
	_ = m3
}

// Every week (HZ39): a week before each start the clock makes the next as
// the last one was, each its own meetup; a week its host skipped is passed
// over; stopped, no more.
func TestMeetupSeries(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	// one open and one a day: the weeks the clock makes are not held back by them
	meetupRules(t, func(r *app.MeetupRules) { r.MaxOpen, r.PerDay = 1, 1 })
	_, err := c.start(t, host, func(in *app.MeetupIn) { in.Weeks = 13 })
	wantCode(t, err, "VALIDATION")
	on := true
	m1, err := c.start(t, host, func(in *app.MeetupIn) { in.Weeks, in.Group = 4, &on })
	noErr(t, err)
	p := meetupPage(t, host, m1.Code)
	if p.SeriesNo != 1 || p.Weeks != 4 || p.Series == nil || p.Series.Next == nil || p.Series.NextNo != 2 || p.Series.Skipped {
		t.Fatalf("the first of four: %+v %+v", p.SeriesNo, p.Series)
	}
	first := p.StartsAt
	// a week ahead the next is made
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var made int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1)`, m1.ID).Scan(&made))
	if made != 1 {
		t.Fatal("not a week before yet")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET starts_at = starts_at - interval '3 days', ends_at = ends_at - interval '3 days',
		closes_at = closes_at - interval '3 days', told = array_append(told, 'closed') WHERE id=$1`, m1.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var m2 int64
	var code string
	var starts time.Time
	var groupOn bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id, code, starts_at, group_on FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1)
		AND series_no = 2`, m1.ID).Scan(&m2, &code, &starts, &groupOn))
	if !starts.Equal(first.Add(-72*time.Hour).AddDate(0, 0, 7)) || !groupOn {
		t.Fatalf("the second a week on, as the first: %s %v", starts, groupOn)
	}
	if msgs(t, host, "meetup.series_made") != 1 {
		t.Fatal("its host hears the next is open")
	}
	// one the host starts is
	_, err = c.start(t, host, nil)
	wantCode(t, err, "MEETUP_LIMIT")
	// the third skipped, the fourth stopped
	noErr(t, testApp.MeetupSeriesDo(ctx, host, m2, "skip"))
	if p := meetupPage(t, host, code); p.Series == nil || !p.Series.Skipped || p.SeriesNo != 2 || p.Series.NextNo != 3 {
		t.Fatal("the next week skipped")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET starts_at = now() - interval '1 hour', ends_at = now() + interval '1 hour',
		closes_at = now() - interval '2 hours', told = array_append(told, 'closed') WHERE id=$1`, m2)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var done int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT done FROM meetup_series WHERE id = (SELECT series_id FROM meetups WHERE id=$1)`, m1.ID).Scan(&done))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1)`, m1.ID).Scan(&made))
	if done != 3 || made != 2 {
		t.Fatalf("the third passed over: done %d, made %d", done, made)
	}
	noErr(t, testApp.MeetupSeriesDo(ctx, host, m2, "stop"))
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1)`, m1.ID).Scan(&made))
	if p := meetupPage(t, host, code); made != 2 || p.Series == nil || !p.Series.Stopped || p.Series.Next != nil {
		t.Fatal("stopped: no fourth")
	}
	wantCode(t, testApp.MeetupSeriesDo(ctx, old(t), m2, "stop"), "MEETUP_NOT_HOST")
}
