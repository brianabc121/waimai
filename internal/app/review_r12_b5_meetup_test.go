package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Code review R12 (main d70f746), the fifth part: 活动召集 (docs/reviews/R12-d70f746.md §7.5).

// inOf is a meetup as its host's form sends it again, changed by mod.
func inOf(p *app.MeetupPage, mod func(*app.MeetupIn)) app.MeetupIn {
	at := app.LatLng{p.At[0], p.At[1]}
	in := app.MeetupIn{Title: p.Title, Intro: p.Intro, Category: p.Category, StartsAt: p.StartsAt, Minutes: int(p.EndsAt.Sub(p.StartsAt).Minutes()),
		PlaceKind: p.PlaceKind, PlaceName: p.PlaceName, PlaceLine: p.PlaceLine, At: &at, MinPeople: p.MinPeople, MaxPeople: p.MaxPeople,
		PlusMax: p.PlusMax, CloseMinutes: int(p.StartsAt.Sub(p.ClosesAt).Minutes()), Approve: p.Approve, Questions: p.Questions,
		FeeKind: p.FeeKind, FeeText: p.FeeText, Audience: p.Audience, Words: "周六来打球", ToFeed: p.Audience == "public", NotesOK: true}
	if mod != nil {
		mod(&in)
	}
	return in
}

func setMeetup(t *testing.T, id int64, set string, args ...any) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE meetups SET `+set+` WHERE id=$1`, append([]any{id}, args...)...)
	noErr(t, err)
}

// weekOn puts a meetup's start an hour ago: the next week of its series is due.
func weekOn(t *testing.T, id int64) {
	t.Helper()
	setMeetup(t, id, `starts_at = now() - interval '1 hour', ends_at = now() + interval '1 hour', closes_at = now() - interval '3 hours',
		told = array_append(told, 'closed')`)
}

func meetupClock(t *testing.T) {
	t.Helper()
	_, err := testApp.RunMeetupClock(context.Background())
	noErr(t, err)
}

func roleIn(t *testing.T, id, who int64) (status string, late bool) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT status, late_leave FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, id, who).Scan(&status, &late)
	if err != nil && strings.Contains(err.Error(), "no rows") {
		return "", false
	}
	noErr(t, err)
	return status, late
}

func joins(t *testing.T, id int64, want string, who ...int64) {
	t.Helper()
	for _, c := range who {
		j, err := testApp.JoinMeetup(context.Background(), c, id, app.MeetupJoinIn{})
		noErr(t, err)
		if j.Status != want {
			t.Fatalf("signed up: %s, want %s", j.Status, want)
		}
	}
}

// B47a-12: a store goes with the two who came ("就这些人，去！"): the fewest
// a meetup asks for is three, and the table refused two. With two it then asks
// for no number at all: kept as three, the page said both that it is on and
// that one more is needed (review bea0966 B46…B48-5). B47a-27: the
// number its host asked for is kept for the weeks after, and none is made
// up where none was asked.
func TestReviewR12B5GoAnyway(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	five := 5
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.MinPeople = &five })
	noErr(t, err)
	joins(t, m.ID, "going", old(t), old(t))
	noErr(t, testApp.StoreGoAnyway(ctx, c.s.branchID, 0, m.ID))
	if p := meetupPage(t, old(t), m.Code); !p.On || p.MinPeople != nil {
		t.Fatalf("on with the two who came: %+v", p.MeetupCard)
	}

	host := meetupHost(t)
	next := func(min *int) *int {
		m, err := c.start(t, host, func(in *app.MeetupIn) { in.Weeks, in.MinPeople, in.MaxPeople = 4, min, 10 })
		noErr(t, err)
		joins(t, m.ID, "going", old(t), old(t), old(t))
		noErr(t, testApp.GoAnyway(ctx, host, m.ID))
		p := meetupPage(t, host, m.Code)
		if min == nil && p.MinPeople != nil || min != nil && *p.MinPeople != 4 {
			t.Fatalf("this week's fewest: %v", p.MinPeople)
		}
		// held again from its page, the form has what was asked for
		if min == nil && p.MinOwn != nil || min != nil && (p.MinOwn == nil || *p.MinOwn != *min) {
			t.Fatalf("the host asked for %v, the page says %v", min, p.MinOwn)
		}
		weekOn(t, m.ID)
		meetupClock(t)
		var got *int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT min_people FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1) AND series_no=2`, m.ID).Scan(&got))
		return got
	}
	if got := next(nil); got != nil {
		t.Fatalf("none asked for: the next week asks for %d", *got)
	}
	if got := next(&five); got == nil || *got != 5 {
		t.Fatalf("five asked for: the next week asks for %v", got)
	}
}

// B47a-13 (B47b-3, F20-14): a class's meetup with a seat booked is changed
// as any, and its sign-ups still close as it starts.
func TestReviewR12B5ClassEdited(t *testing.T) {
	need(t)
	ctx := context.Background()
	x := newClassMeetup(t, soon(50*time.Hour), 10, 3)
	edit := func(title string) {
		t.Helper()
		noErr(t, testApp.StoreEditMeetup(ctx, x.branchID, 0, x.m.ID, app.MeetupIn{Title: title, Intro: "第一次来也可以", Category: "learn",
			FeeKind: "class", ClassID: x.session, Audience: "public", NotesOK: true}))
		if p := x.card(t, 0); p.Title != title || !p.ClosesAt.Equal(p.StartsAt) {
			t.Fatalf("%s: closes %s, starts %s", p.Title, p.ClosesAt, p.StartsAt)
		}
	}
	edit("周末体验课，没人约时改")
	joins(t, x.m.ID, "going", old(t))
	edit("周末体验课，有人约了改")
}

// B47a-14: a deadline put off by an edit is a deadline again: those asking
// then hear their answer when it comes.
func TestReviewR12B5DeadlineAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Approve, in.CloseMinutes = true, 24*60 })
	noErr(t, err)
	joins(t, m.ID, "pending", old(t))
	noErr(t, testApp.MeetupDecide(ctx, host, m.ID, firstAsking(t, host, m.ID), "approve"))
	setMeetup(t, m.ID, `closes_at = now() - interval '1 minute'`)
	meetupClock(t)
	p := meetupPage(t, host, m.Code)
	noErr(t, testApp.EditMeetup(ctx, host, m.ID, inOf(p, func(in *app.MeetupIn) { in.CloseMinutes = 120 })))
	ann := old(t)
	joins(t, m.ID, "pending", ann)
	setMeetup(t, m.ID, `closes_at = now() - interval '1 minute'`)
	meetupClock(t)
	if st, _ := roleIn(t, m.ID, ann); st != "declined" || msgs(t, ann, "meetup.declined") != 1 {
		t.Fatalf("asked before the new deadline, unanswered: %s, told %d", st, msgs(t, ann, "meetup.declined"))
	}
}

func firstAsking(t *testing.T, host, id int64) string {
	t.Helper()
	list, err := testApp.MeetupPeople(context.Background(), host, id)
	noErr(t, err)
	for _, p := range list {
		if p.Status == "pending" {
			return p.Handle
		}
	}
	t.Fatal("nobody asks")
	return ""
}

// B47a-15: the deadline comes while the platform still looks at what the
// host changed: those going are told it is off, and why.
func TestReviewR12B5UnreadAtItsDeadline(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 10 })
	noErr(t, err)
	ann, bob := old(t), old(t)
	joins(t, m.ID, "going", ann, bob)
	noErr(t, testApp.EditMeetup(ctx, host, m.ID, inOf(meetupPage(t, host, m.Code), func(in *app.MeetupIn) { in.Intro = "场地要交押金 100" })))
	setMeetup(t, m.ID, `closes_at = now() - interval '1 minute'`)
	meetupClock(t)
	var status, why string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status, end_why FROM meetups WHERE id=$1`, m.ID).Scan(&status, &why))
	if status != "cancelled" || why != "review" {
		t.Fatalf("not looked at in time: %s, %s", status, why)
	}
	for _, who := range []int64{ann, bob, host} {
		if msgs(t, who, "meetup.unread") != 1 || msgs(t, who, "meetup.nobody") != 0 {
			t.Fatalf("told it is off: %d, that nobody signed up: %d", msgs(t, who, "meetup.unread"), msgs(t, who, "meetup.nobody"))
		}
	}
}

// B47a-16: "退出" to a move is with no late mark for one asked who did not
// answer yet, not for anyone at any time. B47a-17: of a class's it gives
// the seat up.
func TestReviewR12B5MoveAnswered(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 10 })
	noErr(t, err)
	ann, bob, cat := old(t), old(t), old(t)
	joins(t, m.ID, "going", ann, bob, cat)
	near := func() {
		t.Helper()
		setMeetup(t, m.ID, `starts_at = now() + interval '10 minutes', ends_at = now() + interval '2 hours', closes_at = now() - interval '1 hour', told = array_append(told, 'closed'), status='on'`)
	}
	near()
	noErr(t, testApp.AnswerMove(ctx, ann, m.ID, false))
	if st, late := roleIn(t, m.ID, ann); st != "left" || !late {
		t.Fatalf("never moved, left ten minutes before: %s, late %v", st, late)
	}
	// moved: bob says yes, then leaves late; cat was asked and says no
	setMeetup(t, m.ID, `moves = 1`)
	noErr(t, testApp.AnswerMove(ctx, bob, m.ID, true))
	noErr(t, testApp.AnswerMove(ctx, bob, m.ID, false))
	if st, late := roleIn(t, m.ID, bob); st != "left" || !late {
		t.Fatalf("said yes, left ten minutes before: %s, late %v", st, late)
	}
	noErr(t, testApp.AnswerMove(ctx, cat, m.ID, false))
	if st, late := roleIn(t, m.ID, cat); st != "left" || late {
		t.Fatalf("asked and said no: %s, late %v", st, late)
	}

	x := newClassMeetup(t, soon(50*time.Hour), 10, 3)
	dan := old(t)
	j, err := testApp.JoinMeetup(ctx, dan, x.m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	noErr(t, testApp.AnswerMove(ctx, dan, x.m.ID, false))
	if o := x.order(t, j.Seat.Order.OrderID); o.AcceptanceStatus != "cancelled" {
		t.Fatalf("a class's: the seat's order %s", o.AcceptanceStatus)
	}
	checked(t, "a seat given up answering a move", j.Seat.Order.OrderID)
	if st, _ := roleIn(t, x.m.ID, dan); st != "left" {
		t.Fatalf("a class's: %s", st)
	}
}

// B47a-18: a no from the host leaves a place for the first waiting.
// B47a-19: one signing up gets the place a waiting group does not fit in.
// B47a-20: one who has to be asked for is asked for, from the wait too.
func TestReviewR12B5Places(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	host := meetupHost(t)
	// four with the host: one going, two asking, one waiting
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.Approve = 3, true })
	noErr(t, err)
	ann, bob, cat := old(t), old(t), old(t)
	joins(t, m.ID, "pending", ann, bob)
	joins(t, m.ID, "wait", cat)
	noErr(t, testApp.MeetupDecide(ctx, host, m.ID, handleOf(t, ann), "decline"))
	if st, _ := roleIn(t, m.ID, cat); st != "pending" {
		t.Fatalf("a place came free: %s", st)
	}

	// six: the host and three; a group of four waits, one more comes in
	m, err = c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.PlusMax = 6, 3 })
	noErr(t, err)
	joins(t, m.ID, "going", old(t), old(t), old(t))
	four := old(t)
	j, err := testApp.JoinMeetup(ctx, four, m.ID, app.MeetupJoinIn{Plus: 3})
	noErr(t, err)
	if j.Status != "wait" {
		t.Fatalf("four where two fit: %s", j.Status)
	}
	joins(t, m.ID, "going", old(t), old(t))
	joins(t, m.ID, "wait", old(t))

	// full; one who missed many waits, then is asked for
	m, err = c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 3 })
	noErr(t, err)
	gone, missed := old(t), old(t)
	joins(t, m.ID, "going", gone, old(t))
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET meetup_ask_until = now() + interval '10 days' WHERE customer_id=$1`, missed)
	noErr(t, err)
	joins(t, m.ID, "wait", missed)
	before := msgs(t, host, "meetup.ask")
	noErr(t, testApp.LeaveMeetup(ctx, gone, m.ID))
	if st, _ := roleIn(t, m.ID, missed); st != "pending" || msgs(t, host, "meetup.ask") != before+1 {
		t.Fatalf("missed many: %s, the host asked %d", st, msgs(t, host, "meetup.ask")-before)
	}
}

// B47a-21 (M3-6): one whose account closes is out of the meetups to come,
// and those waiting get their places.
func TestReviewR12B5AccountClosed(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.PlusMax = 4, 1 })
	noErr(t, err)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	joins(t, m.ID, "going", ann)
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{Plus: 1})
	noErr(t, err)
	joins(t, m.ID, "wait", cat, dan)
	noErr(t, testApp.CloseAccount(ctx, bob, "注销"))
	if p := meetupPage(t, host, m.Code); p.Going != 4 || p.Waiting != 0 {
		t.Fatalf("going %d, waiting %d", p.Going, p.Waiting)
	}
	for _, who := range []int64{cat, dan} {
		if st, _ := roleIn(t, m.ID, who); st != "going" {
			t.Fatalf("waited for a place: %s", st)
		}
	}
	// waiting for a class's seat: gone from its waitlist
	x := newClassMeetup(t, soon(50*time.Hour), 10, 3)
	joins(t, x.m.ID, "going", old(t), old(t), old(t))
	eve := old(t)
	_, err = testApp.JoinMeetup(ctx, eve, x.m.ID, app.MeetupJoinIn{Wait: true})
	noErr(t, err)
	noErr(t, testApp.CloseAccount(ctx, eve, "注销"))
	for _, st := range statuses(x.class(t, x.session)) {
		if st == app.SeatWaitlist {
			t.Fatal("still on the class's waitlist")
		}
	}
}

// B47a-23, B47b-10: in the group before signing up, then asked for or
// waiting: no time on them any more, and no word that it runs out.
func TestReviewR12B5SignedUpInTheGroup(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	ownRules(t, nil)
	host := meetupHost(t)
	on, no := true, false
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Approve, in.Group, in.GroupAsk, in.MaxPeople = true, &on, &no, 3 })
	noErr(t, err)
	gid := groupOfMeetup(t, m.ID)
	ann, bob, cat := old(t), old(t), old(t)
	for _, who := range []int64{ann, cat} {
		_, err = testApp.JoinMeetupGroup(ctx, who, m.ID, app.MeetupGroupIn{})
		noErr(t, err)
		if preUntilOf(t, gid, who) == nil {
			t.Fatal("not signed up: on their time")
		}
	}
	joins(t, m.ID, "pending", ann, bob)
	joins(t, m.ID, "wait", cat)
	for _, who := range []int64{ann, cat} {
		if preUntilOf(t, gid, who) != nil || !inGroup(t, gid, who) {
			t.Fatal("signed up: in it with no time on them")
		}
	}
	// nor from a time left on them before: nobody signed up is told
	preAt(t, gid, ann, time.Hour, 23*time.Hour)
	meetupClock(t)
	if msgs(t, ann, "meetup.group_soon") != 0 {
		t.Fatal("asked for already, told to sign up")
	}
}

// B47b-2 (F20-20): a class's sign-ups are in its group, go with their seat
// whoever takes it, and stay out when they said so.
func TestReviewR12B5ClassGroup(t *testing.T) {
	need(t)
	ctx := context.Background()
	x := newClassMeetup(t, soon(50*time.Hour), 10, 3)
	on := true
	noErr(t, testApp.StoreEditMeetup(ctx, x.branchID, 0, x.m.ID, app.MeetupIn{Title: "周末体验课，有群", Category: "learn",
		FeeKind: "class", ClassID: x.session, Audience: "public", Group: &on, NotesOK: true}))
	gid := groupOfMeetup(t, x.m.ID)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	orders := map[int64]int64{}
	for _, who := range []int64{ann, bob} {
		j, err := testApp.JoinMeetup(ctx, who, x.m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		orders[who] = j.Seat.Order.OrderID
	}
	_, err := testApp.JoinMeetup(ctx, cat, x.m.ID, app.MeetupJoinIn{NoGroup: true})
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, dan, x.m.ID, app.MeetupJoinIn{Wait: true})
	noErr(t, err)
	if !inGroup(t, gid, ann) || !inGroup(t, gid, bob) || inGroup(t, gid, cat) || inGroup(t, gid, dan) {
		t.Fatalf("a seat is in it, not one who said no nor one waiting: %v %v %v %v", inGroup(t, gid, ann), inGroup(t, gid, bob), inGroup(t, gid, cat), inGroup(t, gid, dan))
	}
	// ann gives hers up, dan moves up into it
	noErr(t, testApp.LeaveMeetup(ctx, ann, x.m.ID))
	if inGroup(t, gid, ann) {
		t.Fatal("gave the seat up, still in it")
	}
	meetupClock(t)
	if !inGroup(t, gid, dan) {
		t.Fatal("moved up from the waitlist, not in it")
	}
	// the desk cancels bob's
	noErr(t, testApp.CancelService(ctx, orders[bob], "store", "临时有事", x.staff0()))
	meetupClock(t)
	if inGroup(t, gid, bob) {
		t.Fatal("cancelled at the desk, still in it")
	}
}

// B47a-24: the post's words changed, what they were translated to is gone.
// B47a-25: everyday words are not the ones refused.
func TestReviewR12B5Words(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.Title, in.Intro = "儿童画画 "+wordOf("h", 4), "请自带彩笔，大约会有 20 人来"
	})
	noErr(t, err)
	tr := func() string {
		var s string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT tr::text FROM posts WHERE id=$1`, m.PostID).Scan(&s))
		return s
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET tr='{"en": {"body": "Come and play on Saturday"}}' WHERE id=$1`, m.PostID)
	noErr(t, err)
	p := meetupPage(t, host, m.Code)
	noErr(t, testApp.EditMeetup(ctx, host, m.ID, inOf(p, func(in *app.MeetupIn) { in.MaxPeople = 9 })))
	if tr() == "{}" {
		t.Fatal("its words are as they were: so is what they were translated to")
	}
	noErr(t, testApp.EditMeetup(ctx, host, m.ID, inOf(p, func(in *app.MeetupIn) { in.MaxPeople, in.Words = 9, "每人 200，现场付" })))
	if tr() != "{}" {
		t.Fatalf("its words changed: %s", tr())
	}
	for _, w := range []string{"约会交友专场", "带彩头的牌局"} {
		_, err = c.start(t, host, func(in *app.MeetupIn) { in.Intro = w })
		wantCode(t, err, "MEETUP_FORBIDDEN")
	}
}

// B47a-26: what its host sent anyway the first week the clock sends too.
// B47a-38: a week held for the platform is not told as open.
func TestReviewR12B5SeriesAnyway(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.Weeks, in.Questions, in.Anyway = 4, []string{"你住址离球场多远？"}, true
	})
	noErr(t, err)
	weekOn(t, m.ID)
	setMeetup(t, m.ID, `intro='场地要先交押金'`)
	meetupClock(t)
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1)`, m.ID).Scan(&n))
	if n != 2 || msgs(t, host, "meetup.series_failed") != 0 {
		t.Fatalf("weeks made %d, failed %d", n, msgs(t, host, "meetup.series_failed"))
	}
	if msgs(t, host, "meetup.series_made") != 0 || msgs(t, host, "meetup.series_review") != 1 {
		t.Fatalf("held: told open %d, waiting %d", msgs(t, host, "meetup.series_made"), msgs(t, host, "meetup.series_review"))
	}
}

// B47a-28: stopped while the clock was reading the week, no week is made.
func TestReviewR12B5SeriesStoppedMeanwhile(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Weeks = 4 })
	noErr(t, err)
	weekOn(t, m.ID)
	// its host's hand is on the series: the clock read it and waits there
	tx, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `UPDATE meetup_series SET stopped_at=now() WHERE id = (SELECT series_id FROM meetups WHERE id=$1)`, m.ID)
	noErr(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := testApp.RunMeetupClock(ctx)
		done <- err
	}()
	time.Sleep(700 * time.Millisecond)
	noErr(t, tx.Commit(ctx))
	noErr(t, <-done)
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE series_id = (SELECT series_id FROM meetups WHERE id=$1)`, m.ID).Scan(&n))
	if n != 1 || msgs(t, host, "meetup.series_made") != 0 || msgs(t, host, "meetup.series_failed") != 0 {
		t.Fatalf("stopped: weeks %d, told made %d, failed %d", n, msgs(t, host, "meetup.series_made"), msgs(t, host, "meetup.series_failed"))
	}
}

// B47a-29: a week on is the same hour where it is held, over the day the
// clocks change there (New York, 14 March 2027: 15:00 stays 15:00).
func TestReviewR12B5SeriesOverTheClockChange(t *testing.T) {
	need(t)
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Weeks = 4 })
	noErr(t, err)
	ny, err := time.LoadLocation("America/New_York")
	noErr(t, err)
	first := time.Date(2027, 3, 13, 15, 0, 0, 0, ny)
	setMeetup(t, m.ID, `starts_at=$2, ends_at=$2::timestamptz + interval '2 hours', closes_at=$2::timestamptz - interval '2 hours', tz='America/New_York'`, first)
	p := meetupPage(t, host, m.Code)
	if p.Series == nil || p.Series.Next == nil || !p.Series.Next.Equal(time.Date(2027, 3, 20, 15, 0, 0, 0, ny)) {
		t.Fatalf("the next week: %+v", p.Series)
	}
}

// B47a-30: "明天的活动" is said the day before only: not of one moved to
// today, whose eight in the evening was yesterday's.
func TestReviewR12B5EveIsTheDayBefore(t *testing.T) {
	need(t)
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	ann := old(t)
	joins(t, m.ID, "going", ann)
	// nine in the morning where it is held, and it starts there at noon
	off := (9 - time.Now().UTC().Hour() + 24) % 24
	if off > 12 {
		off -= 24
	}
	setMeetup(t, m.ID, `starts_at = now() + interval '3 hours', ends_at = now() + interval '5 hours', closes_at = now() + interval '1 hour',
		created_at = now() - interval '5 days', tz=$2`, fmt.Sprintf("Etc/GMT%+d", -off))
	meetupClock(t)
	if msgs(t, ann, "meetup.eve") != 0 {
		t.Fatal("today's, told as tomorrow's")
	}
}

// B47a-31: "本周末" ends with the Sunday of this week.
func TestReviewR12B5Weekend(t *testing.T) {
	need(t)
	for _, x := range []struct {
		today, day string
		in         bool
	}{
		// 2026-12-25 is a Friday
		{"2026-12-25", "2026-12-25", false}, {"2026-12-25", "2026-12-26", true}, {"2026-12-25", "2026-12-27", true},
		{"2026-12-26", "2026-12-26", true}, {"2026-12-26", "2026-12-27", true},
		{"2026-12-27", "2026-12-27", true}, {"2026-12-27", "2027-01-02", false},
		{"2026-12-28", "2027-01-02", true}, {"2026-12-28", "2027-01-03", true}, {"2026-12-28", "2027-01-04", false},
	} {
		var in bool
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT `+app.WeekendSQL(`$1::date`, `$2::date`), x.day, x.today).Scan(&in))
		if in != x.in {
			t.Fatalf("today %s, a meetup on %s: this weekend's %v", x.today, x.day, in)
		}
	}
}

// B47a-35 (B47b-12): what hangs on a meetup and has ended since holds up no
// other change; hung now, it is read.
func TestReviewR12B5HungStays(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	batch := meetupBatch(t, c.s, "签到券", app.CouponStoreThreshold, 1000, 10000)
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.CouponBatch = batch })
	noErr(t, err)
	setMeetup(t, m.ID, `go_code='gone1234'`)
	_, err = testApp.DB.Exec(ctx, `UPDATE coupon_batches SET status='paused' WHERE id=$1`, batch)
	noErr(t, err)
	in := app.MeetupIn{Title: "周六手冲咖啡，改了介绍", Intro: "带上自己的杯子", Category: "store", StartsAt: meetupPage(t, 0, m.Code).StartsAt, Minutes: 90,
		MaxPeople: 12, FeeKind: "free", Audience: "public", CouponBatch: batch, GoCode: "gone1234", NotesOK: true}
	noErr(t, testApp.StoreEditMeetup(ctx, c.s.branchID, 0, m.ID, in))
	in.GoCode = "gone5678"
	wantCode(t, testApp.StoreEditMeetup(ctx, c.s.branchID, 0, m.ID, in), "MEETUP_GO_CODE")
	in.GoCode, in.CouponBatch = "", meetupBatch(t, c.s, "停了的券", app.CouponStoreThreshold, 1000, 10000)
	_, err = testApp.DB.Exec(ctx, `UPDATE coupon_batches SET status='paused' WHERE id=$1`, in.CouponBatch)
	noErr(t, err)
	wantCode(t, testApp.StoreEditMeetup(ctx, c.s.branchID, 0, m.ID, in), "MEETUP_COUPON")
}

// B47a-36: a late leave stays on the host's list, whatever is tapped after.
func TestReviewR12B5LateLeaveStays(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	ann, bob := old(t), old(t)
	joins(t, m.ID, "going", ann)
	setMeetup(t, m.ID, `starts_at = now() + interval '30 minutes', ends_at = now() + interval '2 hours', closes_at = now() - interval '1 hour', told = array_append(told, 'closed'), status='on'`)
	noErr(t, testApp.LeaveMeetup(ctx, ann, m.ID))
	for _, on := range []bool{true, false} {
		noErr(t, testApp.InterestMeetup(ctx, ann, m.ID, "", on))
		if p := personIn(t, host, m.ID, ann); p == nil || p.Status != "left" || !p.LateLeave {
			t.Fatalf("interested %v: the host sees %+v", on, p)
		}
	}
	// one who only looked leaves nothing
	noErr(t, testApp.InterestMeetup(ctx, bob, m.ID, "", true))
	noErr(t, testApp.InterestMeetup(ctx, bob, m.ID, "", false))
	if st, _ := roleIn(t, m.ID, bob); st != "" {
		t.Fatalf("was only interested: %s", st)
	}
}

// B47a-37: a group a meetup went to is not taken off it; more may be added.
func TestReviewR12B5GroupsStay(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	ownRules(t, func(r *app.OwnRules) { r.MaxOwned = 20 })
	host := meetupHost(t)
	group := func() int64 {
		// Anyway: wordOf spells with a–j, and a store of the test database
		// (BGC) can sit inside it, asking LIKE_BRAND; that is tested elsewhere
		id, err := testApp.CreateOwnGroup(ctx, host, app.OwnGroupIn{Name: "球友 " + wordOf("g", 4), Country: "PH", NotesOK: true, Anyway: true})
		noErr(t, err)
		return id
	}
	a, b, d := group(), group(), group()
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Audience, in.Groups, in.ToFeed = "groups", []int64{a, b}, false })
	noErr(t, err)
	p := meetupPage(t, host, m.Code)
	to := func(ids ...int64) error {
		return testApp.EditMeetup(ctx, host, m.ID, inOf(p, func(in *app.MeetupIn) { in.Groups = ids }))
	}
	wantCode(t, to(a), "MEETUP_NARROWER")
	noErr(t, to(a, b, d))
	// one closed since may go
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_groups SET status='dissolved' WHERE id=$1`, b)
	noErr(t, err)
	noErr(t, to(a, d))
}

// B47a-39, B47b-1: a store that is gone takes its meetups and their groups
// with it, and one meetup that cannot be done holds up none of the others.
func TestReviewR12B5ClockGoesOn(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	on := true
	over, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	gid := groupOfMeetup(t, over.ID)
	meetupAt(t, over.ID, -3*time.Hour)
	meetupClock(t)
	endedAgo(t, over.ID, 8*24*time.Hour)
	next, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	ann := old(t)
	joins(t, next.ID, "going", ann)
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET deleted_at=now() WHERE id=$1`, c.s.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE branches SET deleted_at=NULL WHERE id=$1`, c.s.branchID)
	})
	meetupClock(t)
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM chat_groups WHERE id=$1`, gid).Scan(&status))
	if status != "dissolved" {
		t.Fatalf("the group of a store that is gone: %s", status)
	}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM meetups WHERE id=$1`, next.ID).Scan(&status))
	if status != "cancelled" || msgs(t, ann, "meetup.cancelled") != 1 {
		t.Fatalf("its meetup to come: %s, told %d", status, msgs(t, ann, "meetup.cancelled"))
	}

	// one that fails each time: the one after it closes all the same
	c = newMeetupCity(t)
	host := meetupHost(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	bad, err := c.start(t, host, nil)
	noErr(t, err)
	good, err := c.start(t, host, nil)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `CREATE OR REPLACE FUNCTION review_b5_fails() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN RAISE EXCEPTION 'broken'; END $f$`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER review_b5_fails BEFORE UPDATE ON meetups FOR EACH ROW WHEN (OLD.id = %d AND NEW.status <> OLD.status)
		EXECUTE FUNCTION review_b5_fails()`, bad.ID))
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS review_b5_fails ON meetups; DROP FUNCTION IF EXISTS review_b5_fails()`)
	})
	setMeetup(t, bad.ID, `closes_at = now() - interval '2 minutes'`)
	setMeetup(t, good.ID, `closes_at = now() - interval '1 minute'`)
	if _, err = testApp.RunMeetupClock(ctx); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("it says which could not be done: %v", err)
	}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM meetups WHERE id=$1`, good.ID).Scan(&status))
	if status != "cancelled" {
		t.Fatalf("the one after it: %s", status)
	}
}

// B47b-4: a store's meetup that does not go to the feed today is with the
// meetups all the same, and goes another day. B47b-18: not while the
// platform paused the community.
func TestReviewR12B5NotInTheFeedToday(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.StorePostsDay = 1 })
	_, err := c.storeStart(t, nil)
	noErr(t, err)
	m, err := c.storeStart(t, nil)
	noErr(t, err)
	q := app.MeetupQuery{PlazaID: c.plaza}
	if m.Feed != "out" || listed(t, q, m.ID) == nil {
		t.Fatalf("the second of the day: feed %s, in the channel %v", m.Feed, listed(t, q, m.ID) != nil)
	}
	feed, err := testApp.StoreMeetupFeed(ctx, c.s.branchID, 0, m.ID)
	noErr(t, err)
	if feed != "out" || listed(t, q, m.ID) == nil {
		t.Fatalf("sent again the same day: feed %s, in the channel %v", feed, listed(t, q, m.ID) != nil)
	}
	noErr(t, testApp.SetCommunityPause(ctx, adminActor(t), true))
	t.Cleanup(func() { noErr(t, testApp.SetCommunityPause(context.Background(), adminActor(t), false)) })
	_, err = testApp.StoreMeetupFeed(ctx, c.s.branchID, 0, m.ID)
	wantCode(t, err, "COMMUNITY_PAUSED")
	noErr(t, testApp.SetCommunityPause(ctx, adminActor(t), false))
	meetupRules(t, func(r *app.MeetupRules) { r.StorePostsDay = 2 })
	feed, err = testApp.StoreMeetupFeed(ctx, c.s.branchID, 0, m.ID)
	noErr(t, err)
	if feed != "in" || plazaState(t, m.PostID) != "in" {
		t.Fatalf("with one left that day: %s", feed)
	}
}

// B47b-11: called off, its group says it closes three days after, as it
// does. B47b-17: kept after it said it closes, it says anew who goes.
func TestReviewR12B5GroupCloses(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	ownRules(t, func(r *app.OwnRules) { r.MaxOwned = 20 })
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	host := meetupHost(t)
	on := true
	off, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	ann := old(t)
	joins(t, off.ID, "going", ann)
	gid := groupOfMeetup(t, off.ID)
	noErr(t, testApp.CancelMeetup(ctx, host, off.ID, "下雨了"))
	aboutAt(t, "called off now", groupPage(t, ann, gid).Own.Meetup.Until, time.Now().Add(3*24*time.Hour))

	kept, err := c.start(t, host, func(in *app.MeetupIn) { in.Group = &on })
	noErr(t, err)
	joins(t, kept.ID, "going", ann)
	gid = groupOfMeetup(t, kept.ID)
	meetupAt(t, kept.ID, -3*time.Hour)
	meetupClock(t)
	endedAgo(t, kept.ID, 6*24*time.Hour+time.Hour)
	meetupClock(t)
	noErr(t, testApp.KeepMeetupGroup(ctx, host, kept.ID))
	meetupClock(t)
	var soon int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND body LIKE '%meetup_keep_soon%'`, gid).Scan(&soon))
	if soon != 1 {
		t.Fatalf("who does not stay goes tomorrow: said %d times", soon)
	}
}

// B47b-14: with check-in held and nobody checked in, it brought nobody.
// B47b-20: those checked in are counted with their friends, as going is.
func TestReviewR12B5StoreStats(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	on := true
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Checkin, in.PlusMax = &on, 2 })
	noErr(t, err)
	ann := old(t)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{Plus: 2})
	noErr(t, err)
	meetupAt(t, m.ID, -time.Hour)
	order := c.s.place(t, "pickup", c.s.cart()).ID
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET customer_id=$2, completed_at=now(), created_at=now() - interval '10 minutes',
		brand_id=(SELECT brand_id FROM meetups WHERE id=$3) WHERE id=$1`, order, ann, m.ID)
	noErr(t, err)
	st, err := testApp.StoreMeetupStats(ctx, c.s.branchID, m.ID)
	noErr(t, err)
	if st.Arrived != 0 || st.Buyers != 0 || st.Orders != 0 || st.Amount != 0 {
		t.Fatalf("nobody checked in: %+v", st)
	}
	noErr(t, testApp.StoreMeetupMark(ctx, c.s.branchID, 0, m.ID, handleOf(t, ann), "arrived"))
	st, err = testApp.StoreMeetupStats(ctx, c.s.branchID, m.ID)
	noErr(t, err)
	if st.Going != 3 || st.Arrived != 3 || st.Buyers != 1 || st.Orders != 1 {
		t.Fatalf("ann and two friends checked in: %+v", st)
	}
}

// B47b-15: the platform sees which store marked one as 没来.
func TestReviewR12B5NoShowOfAStore(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	m, err := c.storeStart(t, nil)
	noErr(t, err)
	ann := old(t)
	joins(t, m.ID, "going", ann)
	meetupAt(t, m.ID, -3*time.Hour)
	noErr(t, testApp.StoreMeetupMark(ctx, c.s.branchID, 0, m.ID, handleOf(t, ann), "noshow"))
	noErr(t, testApp.SayNoShow(ctx, ann, m.ID, "我到了，在二楼"))
	for off := 0; ; {
		list, more, err := testApp.AdminNoShows(ctx, "", off)
		noErr(t, err)
		for _, x := range list {
			if x.MeetupID == m.ID {
				if x.Host.Name == "" {
					t.Fatalf("its host: %+v", x.Host)
				}
				return
			}
		}
		if off += len(list); !more {
			t.Fatal("not on the platform's list")
		}
	}
}

// B47b-21: a class of twenty minutes has its meetup. B47b-22: checked in at
// the desk, the seat is not given up from the page, and it says so.
func TestReviewR12B5ShortClassAndArrived(t *testing.T) {
	need(t)
	ctx := context.Background()
	x := newClassMeetup(t, soon(90*time.Minute), 10, 3)
	ann := old(t)
	j, err := testApp.JoinMeetup(ctx, ann, x.m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	noErr(t, testApp.ArriveService(ctx, j.Seat.Order.OrderID, x.staff0()))
	wantCode(t, testApp.LeaveMeetup(ctx, ann, x.m.ID), "MEETUP_CLASS_HERE")
	if st, _ := roleIn(t, x.m.ID, ann); st != "going" {
		t.Fatalf("checked in: %s", st)
	}

	session, err := testApp.SaveClass(ctx, x.branchID, 0, x.classIn("Ana", "A", soon(70*time.Hour), 10, 5, 1), x.staff0())
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE class_sessions SET ends_at = starts_at + interval '20 minutes' WHERE id=$1`, session)
	noErr(t, err)
	m, err := testApp.StoreCreateMeetup(ctx, x.branchID, 0, app.MeetupIn{Title: "二十分钟体验课 " + wordOf("y", 4), Category: "learn",
		FeeKind: "class", ClassID: session, Audience: "public", NotesOK: true}, uniq("k"))
	noErr(t, err)
	if p := meetupPage(t, 0, m.Code); p.EndsAt.Sub(p.StartsAt) != 20*time.Minute {
		t.Fatalf("as long as its class: %s", p.EndsAt.Sub(p.StartsAt))
	}
	// only a class's may be so short
	c := newMeetupCity(t)
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.Minutes = 20 })
	wantCode(t, err, "VALIDATION")
}

// F20-19: an answer is read with the question it answers, whatever the
// host asks now.
func TestReviewR12B5AnswersKeepTheirQuestion(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Questions = []string{"有没有过敏？", "会不会开车？"} })
	noErr(t, err)
	ann := old(t)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{Answers: []string{"花生过敏", "会"}})
	noErr(t, err)
	noErr(t, testApp.EditMeetup(ctx, host, m.ID, inOf(meetupPage(t, host, m.Code), func(in *app.MeetupIn) { in.Questions = []string{"会不会开车？"} })))
	p := personIn(t, host, m.ID, ann)
	if p == nil || !slices.Equal(p.Asked, []string{"有没有过敏？", "会不会开车？"}) || !slices.Equal(p.Answers, []string{"花生过敏", "会"}) {
		t.Fatalf("asked and answered: %+v", p)
	}
}

// F20-6: the platform's age for meetups may be above the community's 16: who
// said 16 is told the age asked, in the quota and in the answer, and once
// said, they host and sign up.
func TestReviewR12B5AgeAsked(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, ann := meetupHost(t), old(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	meetupRules(t, func(r *app.MeetupRules) { r.AgeMin = 18 })
	q, err := testApp.MeetupQuotaOf(ctx, ann, c.p.cc)
	noErr(t, err)
	if q.Why != "gate" || q.AgeMin != 18 {
		t.Fatalf("quota: %+v", q)
	}
	asked := func(err error) {
		t.Helper()
		wantCode(t, err, "COMMUNITY_GATE")
		var e *app.Error
		if !errors.As(err, &e) {
			t.Fatalf("%v", err)
		}
		if d, _ := e.Details.(map[string]any); d["age_min"] != 18 {
			t.Fatalf("the age asked: %v", e.Details)
		}
	}
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	asked(err)
	_, err = c.start(t, ann, nil)
	asked(err)
	_, err = testApp.JoinCommunity(ctx, ann, app.CommunityJoin{Nickname: "安安", AgeOK: true, RulesOK: true, AgeMin: q.AgeMin})
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
}

// F20-12, F20-31: a meetup opened by its number has its host's state and its
// case with it; the host is found by their handle, with its @ or without.
func TestReviewR12B5AdminOpensAny(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	noErr(t, testApp.BlockMeetupHost(ctx, adminActor(t), m.ID, 30, "测试"))
	pg, err := testApp.AdminMeetupOf(ctx, m.ID)
	noErr(t, err)
	if pg.Row == nil || pg.Row.ID != m.ID || pg.Row.BlockedUntil == nil || time.Until(*pg.Row.BlockedUntil) < 29*24*time.Hour {
		t.Fatalf("its host's state: %+v", pg.Row)
	}
	for _, q := range []string{pg.Host.Handle, "@" + pg.Host.Handle, " @" + pg.Host.Handle} {
		l, err := testApp.AdminMeetups(ctx, "all", q, "", 0)
		noErr(t, err)
		if len(l.Meetups) != 1 || l.Meetups[0].ID != m.ID {
			t.Fatalf("%q: %d found", q, len(l.Meetups))
		}
	}
}
