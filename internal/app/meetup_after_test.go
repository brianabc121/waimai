package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 活动召集第二批① (docs/MEETUP_DESIGN.md §8.1, §8.2): check-in on the day,
// 没来 and what follows, 晒一晒.

// meetupAt moves a meetup's clock for a test: it starts so long from now
// (before now when negative) and lasts two hours; its deadline is gone.
func meetupAt(t *testing.T, id int64, starts time.Duration) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE meetups SET starts_at = now() + $2::interval, ends_at = now() + $2::interval + interval '2 hours',
			closes_at = now() + $2::interval - interval '1 hour', told = array_append(told, 'closed'),
			status = CASE WHEN status = 'open' THEN 'on' ELSE status END WHERE id=$1`, id, starts.String())
	noErr(t, err)
}

func personIn(t *testing.T, host, id, who int64) *app.MeetupPerson {
	t.Helper()
	list, err := testApp.MeetupPeople(context.Background(), host, id)
	noErr(t, err)
	h := handleOf(t, who)
	for i := range list {
		if list[i].Handle == h {
			return &list[i]
		}
	}
	return nil
}

// Check-in opens an hour before its start: those going scan the host's
// code of the minute, or the host takes their own four digits; after its
// end the host marks who did not come, they say why, the platform answers
// (HZ34, HZ35).
func TestMeetupCheckIn(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	c := newMeetupCity(t)
	host := meetupHost(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople, in.Checkin = 6, &on })
	noErr(t, err)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	for _, who := range []int64{ann, bob, cat} {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	noErr(t, testApp.InterestMeetup(ctx, dan, m.ID, "", true))
	pa, pb := meetupPage(t, ann, m.Code), meetupPage(t, bob, m.Code)
	if len(pa.Pass) != 4 || len(pb.Pass) != 4 || pa.Pass == pb.Pass || !pa.Checkin || pa.CheckinOpen {
		t.Fatalf("their own codes, check-in held and not open yet: %q %q %v %v", pa.Pass, pb.Pass, pa.Checkin, pa.CheckinOpen)
	}
	if meetupPage(t, dan, m.Code).Pass != "" {
		t.Fatal("one interested has no code")
	}
	// two days before: shut
	_, err = testApp.CheckinCode(ctx, host, m.ID)
	wantCode(t, err, "MEETUP_CHECKIN_SHUT")

	// half an hour before its start: open
	meetupAt(t, m.ID, 30*time.Minute)
	_, err = testApp.CheckinCode(ctx, ann, m.ID)
	wantCode(t, err, "MEETUP_NOT_HOST")
	code, err := testApp.CheckinCode(ctx, host, m.ID)
	noErr(t, err)
	if code.Token == "" || code.Path != "/events/"+m.Code+"?ci="+code.Token || code.Left < 1 || code.Left > 60 || code.Going != 3 || code.Arrived != 0 {
		t.Fatalf("the host's code: %+v", code)
	}
	wantCode(t, testApp.CheckIn(ctx, ann, m.ID, "0123456789abcdef"), "MEETUP_CHECKIN_CODE")
	noErr(t, testApp.CheckIn(ctx, ann, m.ID, code.Token))
	noErr(t, testApp.CheckIn(ctx, ann, m.ID, code.Token)) // twice is once
	wantCode(t, testApp.CheckIn(ctx, dan, m.ID, code.Token), "MEETUP_NOT_GOING")
	if p := meetupPage(t, ann, m.Code); p.ArrivedAt == nil || !p.CheckinOpen {
		t.Fatalf("ann is here: %+v", p.ArrivedAt)
	}
	// the host takes bob's own code
	_, err = testApp.CheckInPass(ctx, host, m.ID, "0000")
	wantCode(t, err, "MEETUP_PASS")
	got, err := testApp.CheckInPass(ctx, host, m.ID, pb.Pass)
	noErr(t, err)
	if got.Handle != handleOf(t, bob) {
		t.Fatalf("bob's code: %+v", got)
	}
	if p := personIn(t, host, m.ID, ann); p.ArrivedAt == nil || p.ArrivedHow != "scan" {
		t.Fatalf("ann scanned: %+v", p)
	}
	if p := personIn(t, host, m.ID, bob); p.ArrivedAt == nil || p.ArrivedHow != "pass" {
		t.Fatalf("bob was taken: %+v", p)
	}
	// 没来 waits for its end
	wantCode(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, cat), "noshow"), "MEETUP_NOSHOW_SHUT")
	// ticked and taken back on the list
	noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, cat), "arrived"))
	if p := personIn(t, host, m.ID, cat); p.ArrivedHow != "list" {
		t.Fatalf("cat ticked: %+v", p)
	}
	noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, cat), "clear"))
	if p := personIn(t, host, m.ID, cat); p.ArrivedAt != nil {
		t.Fatal("cat taken back")
	}

	// an hour after its end: done; those who went asked for photos
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, ann, "meetup.after") != 1 || msgs(t, bob, "meetup.after") != 1 || msgs(t, host, "meetup.after") != 1 || msgs(t, cat, "meetup.after") != 0 {
		t.Fatal("those who went and the host are asked for photos")
	}
	p := meetupPage(t, 0, m.Code)
	if p.Phase != "done" || p.Went != 3 {
		t.Fatalf("over, the host and two went: %s %d", p.Phase, p.Went)
	}
	wantCode(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, ann), "noshow"), "MEETUP_ARRIVED")
	wantCode(t, testApp.MeetupMark(ctx, ann, m.ID, handleOf(t, cat), "noshow"), "MEETUP_NOT_HOST")
	noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, cat), "noshow"))
	if msgs(t, cat, "meetup.noshow") != 1 {
		t.Fatal("cat is told")
	}
	pc := meetupPage(t, cat, m.Code)
	if pc.NoShow == nil || pc.NoShow.State != "" || pc.NoShow.SayUntil.Sub(pc.NoShow.At) != 7*24*time.Hour {
		t.Fatalf("cat's 没来: %+v", pc.NoShow)
	}
	// cat says why, once
	wantCode(t, testApp.SayNoShow(ctx, cat, m.ID, ""), "VALIDATION")
	noErr(t, testApp.SayNoShow(ctx, cat, m.ID, "我到了，发起人没看到我，我在 2 号场"))
	wantCode(t, testApp.SayNoShow(ctx, cat, m.ID, "again"), "MEETUP_NOSHOW_SAID")
	wantCode(t, testApp.SayNoShow(ctx, bob, m.ID, "not me"), "MEETUP_NOSHOW_SAID")
	list, _, err := testApp.AdminNoShows(ctx, "said", 0)
	noErr(t, err)
	var said *app.AdminNoShow
	for i := range list {
		if list[i].MeetupID == m.ID && list[i].CustomerID == cat {
			said = &list[i]
		}
	}
	if said == nil || said.Note == "" || said.Count != 1 || said.Who.Handle != handleOf(t, cat) || said.Host.Handle != handleOf(t, host) {
		t.Fatalf("the platform reads what cat said: %+v", said)
	}
	tab, err := testApp.AdminMeetups(ctx, "all", "", "", 0)
	noErr(t, err)
	if tab.NoShows < 1 {
		t.Fatal("the tab counts those waiting")
	}
	noErr(t, testApp.DecideNoShow(ctx, admin, m.ID, cat, true, "照片里能看到她"))
	wantCode(t, testApp.DecideNoShow(ctx, admin, m.ID, cat, false, ""), "MEETUP_NOSHOW_DONE")
	if msgs(t, cat, "meetup.noshow_lifted") != 1 || meetupPage(t, cat, m.Code).NoShow.State != "lifted" {
		t.Fatal("lifted, cat is told")
	}
	// a day after its end: nothing marked any more
	meetupAt(t, m.ID, -27*time.Hour)
	wantCode(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, cat), "clear"), "MEETUP_NOSHOW_SHUT")
}

// Missed twice (the rules say 2 here) in the days counted: one's next
// sign-ups wait for the hosts, who see how many; taken back, no longer
// (HZ36). A meetup held without check-in keeps no 没来.
func TestMeetupNoShowsAsk(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.NoShowMax, r.PerDay, r.MaxOpen = 2, 20, 20 })
	host := meetupHost(t)
	dan := old(t)
	var ids []int64
	for range 2 {
		m, err := c.start(t, host, nil)
		noErr(t, err)
		_, err = testApp.JoinMeetup(ctx, dan, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		meetupAt(t, m.ID, -3*time.Hour)
		noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, dan), "noshow"))
		ids = append(ids, m.ID)
	}
	third, err := c.start(t, host, nil)
	noErr(t, err)
	j, err := testApp.JoinMeetup(ctx, dan, third.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if j.Status != "pending" {
		t.Fatalf("missed twice: the host says: %s", j.Status)
	}
	if p := personIn(t, host, third.ID, dan); p == nil || p.NoShows != 2 {
		t.Fatalf("the host sees how many: %+v", p)
	}
	noErr(t, testApp.LeaveMeetup(ctx, dan, third.ID))
	// the host takes one back: dan signs up as anyone
	noErr(t, testApp.MeetupMark(ctx, host, ids[1], handleOf(t, dan), "clear"))
	j, err = testApp.JoinMeetup(ctx, dan, third.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if j.Status != "going" {
		t.Fatalf("missed once now: %s", j.Status)
	}
	if p := personIn(t, host, third.ID, dan); p.NoShows != 0 {
		t.Fatal("the number is shown while they wait for the host alone")
	}

	// held without check-in (the default now, HZ69): no codes to scan,
	// nobody ticked as here; 没来 marked all the same (HZ72), with what follows
	free, err := c.start(t, host, nil)
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, dan, free.ID, app.MeetupJoinIn{})
	noErr(t, err)
	meetupAt(t, free.ID, 30*time.Minute)
	if p := meetupPage(t, dan, free.Code); p.Checkin || p.CheckinOpen {
		t.Fatal("no check-in")
	}
	_, err = testApp.CheckinCode(ctx, host, free.ID)
	wantCode(t, err, "MEETUP_CHECKIN_OFF")
	wantCode(t, testApp.MeetupMark(ctx, host, free.ID, handleOf(t, dan), "arrived"), "MEETUP_CHECKIN_OFF")
	meetupAt(t, free.ID, -3*time.Hour)
	noErr(t, testApp.MeetupMark(ctx, host, free.ID, handleOf(t, dan), "noshow"))
	if p := meetupPage(t, dan, free.Code); p.NoShow == nil || msgs(t, dan, "meetup.noshow") != 3 {
		t.Fatalf("marked 没来 without check-in, told as ever: %+v", p.NoShow)
	}
	noErr(t, testApp.MeetupMark(ctx, host, free.ID, handleOf(t, dan), "clear"))
}

// 晒一晒 (HZ37): those who went and the host, after its end; to the feed
// with its card when they say, else on its page alone; the host folds one.
func TestMeetupShots(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Checkin = &on })
	noErr(t, err)
	ann, bob, eve := old(t), old(t), old(t)
	for _, who := range []int64{ann, bob} {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	photo := func(who int64) []app.PostPhoto {
		ph, err := testApp.SavePostPhoto(ctx, who, app.Upload{Data: smallJPEG(t)}, 8, 8)
		noErr(t, err)
		return []app.PostPhoto{*ph}
	}
	shoot := func(who int64, feed bool) (*app.SavedPost, error) {
		return testApp.ShootMeetup(ctx, who, m.ID, app.MeetupShotIn{Body: "打得很开心", Photos: photo(who), ToFeed: feed}, uniq("k"))
	}
	// not before its end
	_, err = shoot(ann, false)
	wantCode(t, err, "MEETUP_NO_SHOT")
	meetupAt(t, m.ID, 30*time.Minute)
	code, err := testApp.CheckinCode(ctx, host, m.ID)
	noErr(t, err)
	noErr(t, testApp.CheckIn(ctx, ann, m.ID, code.Token))
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)

	if p := meetupPage(t, ann, m.Code); !p.MayShoot || !p.ShotToFeed {
		t.Fatal("ann went: she may post, to the feed too")
	}
	if meetupPage(t, bob, m.Code).MayShoot || meetupPage(t, eve, m.Code).MayShoot {
		t.Fatal("bob did not check in, eve was not in it")
	}
	_, err = shoot(bob, false)
	wantCode(t, err, "MEETUP_NO_SHOT")
	_, err = testApp.ShootMeetup(ctx, ann, m.ID, app.MeetupShotIn{Body: "no picture"}, uniq("k"))
	wantCode(t, err, "VALIDATION")
	inFeed, err := shoot(ann, true)
	noErr(t, err)
	onPage, err := shoot(host, false)
	noErr(t, err)
	if inFeed.Status != "published" || onPage.Status != "published" {
		t.Fatalf("out: %+v %+v", inFeed, onPage)
	}
	feed := feedIDs(t, app.PostViewer{}, c.plaza, app.PlazaQuery{Tab: "new"})
	if !has(feed, inFeed.ID) || has(feed, onPage.ID) {
		t.Fatal("one to the feed, one on its page alone")
	}
	p := meetupPage(t, eve, m.Code)
	if len(p.Shots) != 2 || p.Shots[0].PostID != onPage.ID || !p.Shots[1].InFeed || len(p.Shots[1].Media) != 1 || p.Shots[0].Face.Handle != handleOf(t, host) {
		t.Fatalf("its page shows both, newest first: %+v", p.Shots)
	}
	if p.Shots[0].Mine || !meetupPage(t, host, m.Code).Shots[0].Mine {
		t.Fatal("mine to its writer alone")
	}
	if p.ShotCount != 2 {
		t.Fatalf("the card counts them: %d", p.ShotCount)
	}
	// the host folds ann's: gone for others, kept for her and the host
	wantCode(t, testApp.FoldShot(ctx, ann, m.ID, inFeed.ID, true), "MEETUP_NOT_HOST")
	noErr(t, testApp.FoldShot(ctx, host, m.ID, inFeed.ID, true))
	if len(meetupPage(t, eve, m.Code).Shots) != 1 || len(meetupPage(t, ann, m.Code).Shots) != 2 || !meetupPage(t, host, m.Code).Shots[1].Folded {
		t.Fatal("folded: seen by its writer and the host")
	}
	wantCode(t, testApp.FoldShot(ctx, host, m.ID, onPage.ID+1000000, true), "POST_NOT_FOUND")

	// a link's meetup: its photos stay on its page
	link, err := c.start(t, host, func(in *app.MeetupIn) { in.Audience, in.ToFeed = "link", false })
	noErr(t, err)
	meetupAt(t, link.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if meetupPage(t, host, link.Code).ShotToFeed {
		t.Fatal("not to the feed")
	}
	sp, err := testApp.ShootMeetup(ctx, host, link.ID, app.MeetupShotIn{Body: "合影", Photos: photo(host), ToFeed: true}, uniq("k"))
	noErr(t, err)
	if has(feedIDs(t, app.PostViewer{}, c.plaza, app.PlazaQuery{Tab: "new"}), sp.ID) {
		t.Fatal("a link's meetup's photos stay off the feed")
	}
}

// Check-in is the host's choice, off unless they say (HZ69–HZ75). By hand,
// without it: the host and Ann, Bob, Cat going (4), Cat marked 没来 after
// its end, so 4 − 1 = 3 went; Cat writes no 晒一晒, Ann does. The host turns
// it on and off until a day after its end, not off once someone checked in,
// nor for a meetup with a coupon of checking in.
func TestMeetupCheckinChoice(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay, r.MaxOpen = 20, 20 })
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	ann, bob, cat := old(t), old(t), old(t)
	for _, who := range []int64{ann, bob, cat} {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	if p := meetupPage(t, ann, m.Code); p.Checkin || p.Pass != "" {
		t.Fatalf("off unless its host says: %v %q", p.Checkin, p.Pass)
	}
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, cat), "noshow"))
	if p := meetupPage(t, ann, m.Code); p.Going != 4 || p.Went != 3 || !p.MayShoot {
		t.Fatalf("went: the host, Ann and Bob: %d of %d, Ann shoots %v", p.Went, p.Going, p.MayShoot)
	}
	if meetupPage(t, cat, m.Code).MayShoot {
		t.Fatal("Cat did not come: no 晒一晒")
	}

	// on and off before it; not off once one checked in
	x, err := c.start(t, host, nil)
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, ann, x.ID, app.MeetupJoinIn{})
	noErr(t, err)
	wantCode(t, testApp.SetMeetupCheckin(ctx, ann, x.ID, true), "MEETUP_NOT_HOST")
	noErr(t, testApp.SetMeetupCheckin(ctx, host, x.ID, true))
	if p := meetupPage(t, ann, x.Code); !p.Checkin || len(p.Pass) != 4 {
		t.Fatalf("on: her code: %v %q", p.Checkin, p.Pass)
	}
	noErr(t, testApp.SetMeetupCheckin(ctx, host, x.ID, false))
	noErr(t, testApp.SetMeetupCheckin(ctx, host, x.ID, true))
	meetupAt(t, x.ID, 30*time.Minute)
	code, err := testApp.CheckinCode(ctx, host, x.ID)
	noErr(t, err)
	noErr(t, testApp.CheckIn(ctx, ann, x.ID, code.Token))
	wantCode(t, testApp.SetMeetupCheckin(ctx, host, x.ID, false), "MEETUP_CHECKIN_TAKEN")
	// a day after its end: as it is
	y, err := c.start(t, host, nil)
	noErr(t, err)
	meetupAt(t, y.ID, -27*time.Hour)
	wantCode(t, testApp.SetMeetupCheckin(ctx, host, y.ID, true), "MEETUP_CHECKIN_SHUT")
	// turned on after its end, 没来 still marked
	z, err := c.start(t, host, nil)
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, bob, z.ID, app.MeetupJoinIn{})
	noErr(t, err)
	meetupAt(t, z.ID, -3*time.Hour)
	noErr(t, testApp.SetMeetupCheckin(ctx, host, z.ID, true))
	noErr(t, testApp.MeetupMark(ctx, host, z.ID, handleOf(t, bob), "noshow"))
}
