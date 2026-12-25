package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), batch 3: who may see,
// write and come into a meetup and its group. Each test failed before its fix.

// again is what the host's form sends back of a meetup, changed by mod.
func (c *meetupCity) again(t *testing.T, host int64, code string, mod func(*app.MeetupIn)) app.MeetupIn {
	t.Helper()
	p := meetupPage(t, host, code)
	at := c.at
	in := app.MeetupIn{Title: p.Title, Intro: p.Intro, Category: p.Category, StartsAt: p.StartsAt, Minutes: 120,
		PlaceKind: p.PlaceKind, PlaceName: p.PlaceName, PlaceLine: p.PlaceLine, At: &at, MaxPeople: p.MaxPeople,
		FeeKind: p.FeeKind, FeeText: p.FeeText, Audience: p.Audience, Questions: p.Questions, NotesOK: true}
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT body, plaza <> '' FROM posts WHERE id=$1`, p.Post.ID).Scan(&in.Words, &in.ToFeed))
	mod(&in)
	return in
}

func plazaRow(t *testing.T, post int64) (status, plaza string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, plaza FROM posts WHERE id=$1`, post).Scan(&status, &plaza))
	return status, plaza
}

func openCases(t *testing.T, post int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).Scan(&n))
	return n
}

// B47a-1, B47a-11: a private place is on no list where it really is. Asked
// from points 50 km away the list goes by the place its pin shows, so it
// comes and goes at a border that is not the home's; and its name is not
// found by a search.
func TestReviewR12B3PrivatePlaceNotFound(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	name := "Tower " + wordOf("t", 6) + " 1203"
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.PlaceKind, in.PlaceName, in.PlaceLine = "private", name, "Unit 1203, 5 Rizal St"
	})
	noErr(t, err)
	var lat, lng, pLat, pLng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT m.lat, m.lng, p.lat, p.lng FROM meetups m JOIN posts p ON p.id = m.post_id WHERE m.id=$1`, m.ID).Scan(&lat, &lng, &pLat, &pLng))
	if metres(lat, lng, pLat, pLng) < 20 {
		t.Skip("its pin fell on the place itself")
	}
	// one 50 km from the home on the side its pin is not on: in reach of the
	// home, out of reach of the pin
	d := metres(lat, lng, pLat, pLng)
	uLat, uLng := (lat-pLat)/d, (lng-pLng)/d
	far := 49990.0
	near := app.LatLng{lat + uLat*far, lng + uLng*far}
	for ; metres(near[0], near[1], lat, lng) > 49990; far -= 10 {
		near = app.LatLng{lat + uLat*far, lng + uLng*far}
	}
	if listed(t, app.MeetupQuery{At: &near, Country: "PH"}, m.ID) != nil {
		t.Fatal("found at the home's own border")
	}
	onPin := app.LatLng{pLat, pLng}
	if listed(t, app.MeetupQuery{At: &onPin, Country: "PH"}, m.ID) == nil {
		t.Fatal("it is on the list where its pin is")
	}
	if listed(t, app.MeetupQuery{PlazaID: c.plaza, Q: name[:9]}, m.ID) != nil {
		t.Fatal("a private place's name is found by a search")
	}
	if listed(t, app.MeetupQuery{PlazaID: c.plaza, Q: meetupPage(t, host, m.Code).Title}, m.ID) == nil {
		t.Fatal("its title is")
	}
}

// B47a-2: the model reads a customer's meetup whole, its words and its
// pictures, not only the line of its post, which may be empty.
func TestReviewR12B3ModelReadsTheMeetup(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts = 0, 0, 50
		r.AIOn, r.AIModel = true, "stub"
	})
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Intro, in.Words = "一起玩 违规测试", "" })
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	if st, _ := plazaRow(t, m.PostID); st == "published" || openCases(t, m.PostID) != 1 {
		t.Fatalf("read as empty and let out: %s, %d cases", st, openCases(t, m.PostID))
	}
	ok, err := c.start(t, host, func(in *app.MeetupIn) { in.Words = "" })
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	if st, _ := plazaRow(t, ok.PostID); st != "published" {
		t.Fatalf("a clean one: %s", st)
	}
}

// B47a-3, B47a-5: what a meetup says anew is read again as a new one is: a
// new account's waits for the platform, words to look at first hold it while
// the model still reads, and one kept from writing changes only when and
// where it is.
func TestReviewR12B3MeetupChangedIsReadAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	admin := adminActor(t)
	a := testApp

	// a new account's, passed by the platform, then made to say another thing
	fresh := pal(t)
	m, err := c.start(t, fresh, nil)
	noErr(t, err)
	if st, _ := plazaRow(t, m.PostID); st != "pending" {
		t.Fatalf("a new account's waits: %s", st)
	}
	noErr(t, a.DecideCase(ctx, admin, openCaseOf(t, "post", m.PostID), app.DecideIn{Decision: "keep"}))
	// a new time alone is not looked at again
	noErr(t, a.EditMeetup(ctx, fresh, m.ID, c.again(t, fresh, m.Code, func(in *app.MeetupIn) { in.StartsAt = in.StartsAt.Add(time.Hour) })))
	if st, _ := plazaRow(t, m.PostID); st != "published" {
		t.Fatalf("a new time alone: %s", st)
	}
	noErr(t, a.EditMeetup(ctx, fresh, m.ID, c.again(t, fresh, m.Code, func(in *app.MeetupIn) { in.Intro = "换了一段完全不同的介绍" })))
	if st, _ := plazaRow(t, m.PostID); st != "pending" || openCases(t, m.PostID) != 1 {
		t.Fatalf("changed after it was passed: %s", st)
	}

	// kept from writing: the words stay, the time may move
	host := meetupHost(t)
	k, err := c.start(t, host, nil)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = now() + interval '1 day' WHERE customer_id=$1`, host)
	noErr(t, err)
	wantCode(t, a.EditMeetup(ctx, host, k.ID, c.again(t, host, k.Code, func(in *app.MeetupIn) { in.Title = "换个标题" })), "MUTED")
	noErr(t, a.EditMeetup(ctx, host, k.ID, c.again(t, host, k.Code, func(in *app.MeetupIn) { in.StartsAt = in.StartsAt.Add(time.Hour) })))

	// while the model reads it, words that must be looked at first
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts = 0, 0, 50
		r.AIOn, r.AIModel = true, "stub"
	})
	h2 := meetupHost(t)
	x, err := c.start(t, h2, nil)
	noErr(t, err)
	if st, _ := plazaRow(t, x.PostID); st != "checking" {
		t.Fatalf("being read: %s", st)
	}
	noErr(t, a.EditMeetup(ctx, h2, x.ID, c.again(t, h2, x.Code, func(in *app.MeetupIn) { in.Intro = "先转账付定金留位置" })))
	noErr(t, a.RunJobs(ctx))
	if st, _ := plazaRow(t, x.PostID); st != "pending" || openCases(t, x.PostID) != 1 {
		t.Fatalf("out with words to look at first: %s, %d cases", st, openCases(t, x.PostID))
	}
}

// B47a-4: sent to the feed by a change, a meetup is a post of the day as one
// sent there from the start: past the day's posts, or in a city customers
// may only read, it is refused; where posts wait, it waits.
func TestReviewR12B3MeetupSentToTheFeedLater(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 1, 1 })
	host := meetupHost(t)
	first, err := c.start(t, host, func(in *app.MeetupIn) { in.ToFeed = false })
	noErr(t, err)
	_, err = customerPost(t, host, c.s, "今天的一条 "+wordOf("w", 6))
	noErr(t, err)
	toFeed := func(in *app.MeetupIn) { in.ToFeed = true }
	wantCode(t, testApp.EditMeetup(ctx, host, first.ID, c.again(t, host, first.Code, toFeed)), "DAILY_LIMIT")

	h2 := meetupHost(t)
	m, err := c.start(t, h2, func(in *app.MeetupIn) { in.ToFeed = false })
	noErr(t, err)
	state := func(st string) {
		noErr(t, testApp.SetPlazaState(ctx, adminActor(t), c.plaza, app.PlazaStateIn{State: st}))
	}
	state("readonly")
	wantCode(t, testApp.EditMeetup(ctx, h2, m.ID, c.again(t, h2, m.Code, toFeed)), "PLAZA_READONLY")
	state("strict")
	noErr(t, testApp.EditMeetup(ctx, h2, m.ID, c.again(t, h2, m.Code, toFeed)))
	if st, _ := plazaRow(t, m.PostID); st != "pending" {
		t.Fatalf("a strict city: %s", st)
	}
	// and counts for the day it is sent
	state("normal")
	h3 := meetupHost(t)
	k, err := c.start(t, h3, func(in *app.MeetupIn) { in.ToFeed = false })
	noErr(t, err)
	noErr(t, testApp.EditMeetup(ctx, h3, k.ID, c.again(t, h3, k.Code, toFeed)))
	_, err = customerPost(t, h3, c.s, "又一条 "+wordOf("w", 6))
	wantCode(t, err, "DAILY_LIMIT")
}

// B47a-6, B47a-7: the line that says where a public place is, and what is
// said of calling it off, are read by all: both are held to the words of the
// intro. A private address is for those let in, and nobody reads it for them.
func TestReviewR12B3PlaceAndNoteWords(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	_, err := c.start(t, host, func(in *app.MeetupIn) { in.PlaceLine = "比特币群里见" })
	wantCode(t, err, "MEETUP_FORBIDDEN")
	_, err = c.start(t, host, func(in *app.MeetupIn) { in.PlaceLine = "加微信 abc123 再告诉你" })
	wantCode(t, err, "CONTACT_FOUND")
	held, err := c.start(t, host, func(in *app.MeetupIn) { in.PlaceLine = "先转定金再说在哪" })
	noErr(t, err)
	if st, _ := plazaRow(t, held.PostID); st != "pending" {
		t.Fatalf("words to look at first in the place: %s", st)
	}
	h2 := meetupHost(t)
	_, err = c.start(t, h2, func(in *app.MeetupIn) {
		in.PlaceKind, in.PlaceName, in.PlaceLine = "private", "我家", "押金亭旁边 5 楼"
	})
	noErr(t, err)

	h3 := meetupHost(t)
	m, err := c.start(t, h3, nil)
	noErr(t, err)
	wantCode(t, testApp.CancelMeetup(ctx, h3, m.ID, "改到新群，加微信 abc123"), "CONTACT_FOUND")
	wantCode(t, testApp.CancelMeetup(ctx, h3, m.ID, "都去炒币了"), "MEETUP_FORBIDDEN")
	noErr(t, testApp.CancelMeetup(ctx, h3, m.ID, "场馆要先付定金，办不成了"))
	if openCases(t, m.PostID) != 1 {
		t.Fatal("called off with words to look at: the platform reads it")
	}
}

// B47a-8: a weekly meetup the platform took a week of down is not made again.
func TestReviewR12B3SeriesTakenDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Weeks = 4 })
	noErr(t, err)
	noErr(t, testApp.DecideCase(ctx, adminActor(t), reported(t, m.PostID), app.DecideIn{Decision: "remove", Rule: 1}))
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET starts_at = starts_at - interval '3 days', ends_at = ends_at - interval '3 days',
		closes_at = closes_at - interval '3 days' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	var made int
	var stopped bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM meetups x WHERE x.series_id = s.id), s.stopped_at IS NOT NULL
		FROM meetup_series s JOIN meetups m ON m.series_id = s.id WHERE m.id=$1`, m.ID).Scan(&made, &stopped))
	if made != 1 || !stopped {
		t.Fatalf("made again after it was taken down: %d of them, stopped %v", made, stopped)
	}
}

// reported opens a case of a post, as somebody's report does.
func reported(t *testing.T, post int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO moderation_cases (target_kind, target_id, customer_id, branch_id, sources, priority)
		SELECT 'post', id, customer_id, branch_id, '{report}', 2 FROM posts WHERE id=$1 RETURNING id`, post).Scan(&id))
	return id
}

// B47a-9: one the host blocked does not come in again on having been in it
// once; nor by the group.
func TestReviewR12B3BlockedDoesNotComeBack(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, bob, ann := meetupHost(t), old(t), old(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.Group, in.PlaceKind, in.PlaceName, in.PlaceLine, in.MaxPeople = &on, "private", "我家", "Unit 12B, 5 Rizal St", 4
	})
	noErr(t, err)
	for _, who := range []int64{bob, ann} {
		_, err = testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	noErr(t, testApp.LeaveMeetup(ctx, bob, m.ID))
	noErr(t, testApp.Block(ctx, host, handleOf(t, bob), true))
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	wantCode(t, err, "MEETUP_NOT_LET_IN")
	_, err = testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
	wantCode(t, err, "MEETUP_NOT_LET_IN")
	if p := meetupPage(t, bob, m.Code); p.Mine == "going" || p.PlaceLine != "" {
		t.Fatalf("blocked, he reads the address: %q %q", p.Mine, p.PlaceLine)
	}
}

// A place that comes free passes over one its host blocked while they waited.
func TestReviewR12B3BlockedWaitsOn(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, ann, dan, bob, cat := meetupHost(t), old(t), old(t), old(t), old(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 3 })
	noErr(t, err)
	for _, who := range []int64{ann, dan, bob, cat} {
		_, err = testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	noErr(t, testApp.Block(ctx, host, handleOf(t, bob), true))
	noErr(t, testApp.LeaveMeetup(ctx, ann, m.ID))
	var bobIs, catIs string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT max(status) FILTER (WHERE customer_id=$2), max(status) FILTER (WHERE customer_id=$3)
		FROM meetup_people WHERE meetup_id=$1`, m.ID, bob, cat).Scan(&bobIs, &catIs))
	if bobIs != "wait" || catIs != "going" {
		t.Fatalf("bob blocked %s, cat next %s", bobIs, catIs)
	}
}

// B47a-10: who sees it only gets wider, from the start: narrowed to those
// with its link, it was in the feed with its link.
func TestReviewR12B3AudienceNotNarrower(t *testing.T) {
	need(t)
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	wantCode(t, testApp.EditMeetup(context.Background(), host, m.ID, c.again(t, host, m.Code, func(in *app.MeetupIn) { in.Audience = "link" })), "MEETUP_NARROWER")
	if _, pl := plazaRow(t, m.PostID); pl != "in" {
		t.Fatalf("the feed has it as it was: %q", pl)
	}
}

// B47a-22, B47b-6: a no from the host, or the deadline passing with no
// answer, takes one out of its group too, whose own time in it was off when
// they signed up.
func TestReviewR12B3DeclinedLeavesTheGroup(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, bob, eve := meetupHost(t), old(t), old(t)
	on, off := true, false
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group, in.GroupAsk, in.Approve, in.MaxPeople = &on, &off, true, 8 })
	noErr(t, err)
	gid := groupOfMeetup(t, m.ID)
	for _, who := range []int64{bob, eve} {
		_, err = testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		_, err = testApp.JoinMeetupGroup(ctx, who, m.ID, app.MeetupGroupIn{})
		noErr(t, err)
		if !inGroup(t, gid, who) {
			t.Fatal("one who asked to sign up comes in")
		}
	}
	noErr(t, testApp.MeetupDecide(ctx, host, m.ID, handleOf(t, bob), "decline"))
	if inGroup(t, gid, bob) {
		t.Fatal("declined, he reads its group on")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if inGroup(t, gid, eve) {
		t.Fatal("no answer by the deadline, she reads its group on")
	}
}

// B47a-32: "held again" goes to neither of two who blocked the other.
func TestReviewR12B3AgainNotToBlocked(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, ann, bob, cat := meetupHost(t), old(t), old(t), old(t)
	meetupRules(t, func(r *app.MeetupRules) { r.MaxOpen, r.PerDay = 20, 20 })
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MaxPeople = 8 })
	noErr(t, err)
	for _, who := range []int64{ann, bob, cat} {
		_, err = testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.Block(ctx, ann, handleOf(t, host), true))
	noErr(t, testApp.Block(ctx, host, handleOf(t, bob), true))
	_, err = c.start(t, host, func(in *app.MeetupIn) { in.AgainOf = m.ID })
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, ann, "meetup.again") != 0 || msgs(t, bob, "meetup.again") != 0 || msgs(t, cat, "meetup.again") != 1 {
		t.Fatalf("told: ann %d, bob %d, cat %d", msgs(t, ann, "meetup.again"), msgs(t, bob, "meetup.again"), msgs(t, cat, "meetup.again"))
	}
}

// B47a-33, B47a-34: a customer's meetup held at a store is the store's to
// see once it is out, not while the platform looks at it nor taken down; and
// one whose host's community is off is gone for those not signed in too.
func TestReviewR12B3WhoSeesAMeetup(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.PlaceKind, in.PlaceName, in.StoreSlug = "store", "", c.s.slug })
	noErr(t, err)
	store := app.CardViewer{Kind: "store", BranchID: c.s.branchID}
	_, err = testApp.MeetupByID(ctx, store, m.ID, "zh")
	noErr(t, err)
	for _, st := range []string{"pending", "checking", "removed"} {
		_, err = testApp.DB.Exec(ctx, `UPDATE posts SET status=$2 WHERE id=$1`, m.PostID, st)
		noErr(t, err)
		if _, err := testApp.MeetupByID(ctx, store, m.ID, "zh"); err == nil {
			t.Fatalf("the store reads one %s", st)
		}
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET status='published' WHERE id=$1`, m.PostID)
	noErr(t, err)
	if meetupPage(t, 0, m.Code).ID != m.ID {
		t.Fatal("anyone reads it")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET off_at = now() WHERE customer_id=$1`, host)
	noErr(t, err)
	if _, err := testApp.MeetupByCode(ctx, 0, m.Code, "zh", nil); err == nil {
		t.Fatal("its host's community is off, and it is still read without signing in")
	}
}

// B47b-5: a store's meetup the platform keeps out of the plaza is not sent
// back there by the store.
func TestReviewR12B3KeptOutOfThePlaza(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	m, err := c.storeStart(t, nil)
	noErr(t, err)
	_, was := plazaRow(t, m.PostID)
	noErr(t, testApp.DecideCase(ctx, adminActor(t), reported(t, m.PostID), app.DecideIn{Decision: "out", Rule: 1}))
	if _, pl := plazaRow(t, m.PostID); pl != "out" {
		t.Fatalf("from %q, taken out: %q", was, pl)
	}
	_, _ = testApp.StoreMeetupFeed(ctx, c.s.branchID, 0, m.ID)
	if _, pl := plazaRow(t, m.PostID); pl != "out" {
		t.Fatalf("the store sent it back: %q", pl)
	}
}

// B47b-7: leaving the group and coming back does not start its time anew
// (HZ81): by hand, 23 of the 24 hours used, coming back has one hour left;
// all of it used, no more.
func TestReviewR12B3GroupTimeNotAnew(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, bob := meetupHost(t), old(t)
	on, off := true, false
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group, in.GroupAsk = &on, &off })
	noErr(t, err)
	gid := groupOfMeetup(t, m.ID)
	enter := func() error {
		_, err := testApp.JoinMeetupGroup(ctx, bob, m.ID, app.MeetupGroupIn{})
		return err
	}
	cameIn := func(ago time.Duration) {
		_, err := testApp.DB.Exec(ctx, `UPDATE chat_group_log SET at = now() - $3::interval WHERE group_id=$1 AND customer_id=$2 AND action='join'`, gid, bob, ago.String())
		noErr(t, err)
	}
	noErr(t, enter())
	noErr(t, testApp.LeaveGroup(ctx, bob, gid))
	cameIn(23 * time.Hour)
	noErr(t, enter())
	aboutAt(t, "an hour left", preUntilOf(t, gid, bob), time.Now().Add(time.Hour))
	noErr(t, testApp.LeaveGroup(ctx, bob, gid))
	cameIn(25 * time.Hour)
	wantCode(t, enter(), "MEETUP_PRE_OUT")
	// signed up, he is in it as the rest
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if !inGroup(t, gid, bob) {
		t.Fatal("signed up, he comes in")
	}
}

// B47b-8, B47b-9: a meetup's group that takes nobody in for now, or that the
// platform paused, takes nobody of the meetup; one kept out of the brand's
// groups since they asked is not let in by an old request.
func TestReviewR12B3PausedGroupTakesNobody(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	on, off := true, false
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group, in.GroupAsk = &on, &off })
	noErr(t, err)
	gid := groupOfMeetup(t, m.ID)
	for _, set := range []string{`joins_paused_at = now(), joins_paused_how = 'reports'`, `platform_staff_only = true`} {
		_, err = testApp.DB.Exec(ctx, `UPDATE chat_groups SET `+set+` WHERE id=$1`, gid)
		noErr(t, err)
		who := old(t)
		if _, err := testApp.JoinMeetupGroup(ctx, who, m.ID, app.MeetupGroupIn{}); err == nil || inGroup(t, gid, who) {
			t.Fatalf("in with %s", set)
		}
		// signing up is not stopped by it, and lets nobody into the group
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		if inGroup(t, gid, who) {
			t.Fatalf("in by the sign-up with %s", set)
		}
		_, err = testApp.DB.Exec(ctx, `UPDATE chat_groups SET joins_paused_at = NULL, joins_paused_how = '', platform_staff_only = false WHERE id=$1`, gid)
		noErr(t, err)
	}

	sm, err := c.storeStart(t, func(in *app.MeetupIn) { in.Group, in.GroupAsk = &on, &on })
	noErr(t, err)
	sg := groupOfMeetup(t, sm.ID)
	bob := old(t)
	_, err = testApp.JoinMeetupGroup(ctx, bob, sm.ID, app.MeetupGroupIn{Note: "想先聊聊"})
	noErr(t, err)
	asks, err := testApp.StoreMeetupGroupAsks(ctx, c.s.branchID, sm.ID)
	noErr(t, err)
	if len(asks) != 1 {
		t.Fatalf("%d asked", len(asks))
	}
	_, err = testApp.DB.Exec(ctx, `INSERT INTO chat_group_bans (brand_id, customer_id) SELECT brand_id, $2 FROM chat_groups WHERE id=$1`, sg, bob)
	noErr(t, err)
	if err := testApp.StoreDecideMeetupGroupAsk(ctx, c.s.branchID, 0, sm.ID, asks[0].ID, true); err == nil || inGroup(t, sg, bob) {
		t.Fatal("kept out of the brand's groups, let in by an old request")
	}
}

// B47b-13: a mark the platform took back is not the host's to make again.
func TestReviewR12B3MarkTheAnswered(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, bob := meetupHost(t), old(t)
	on := true
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.Checkin = &on })
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, bob), "noshow"))
	noErr(t, testApp.SayNoShow(ctx, bob, m.ID, "我到了，签到码扫不上"))
	noErr(t, testApp.DecideNoShow(ctx, adminActor(t), m.ID, bob, true, ""))
	if p := personIn(t, host, m.ID, bob); p == nil || !p.NoShowDone {
		t.Fatalf("the host is told it is answered: %+v", p)
	}
	for _, what := range []string{"clear", "noshow"} {
		wantCode(t, testApp.MeetupMark(ctx, host, m.ID, handleOf(t, bob), what), "MEETUP_NOSHOW_DONE")
	}
	var state string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT noshow_state FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, bob).Scan(&state))
	if state != "lifted" {
		t.Fatalf("lifted by the platform: %q", state)
	}
}

// B47b-23: so many posts of photos of one meetup are one's.
func TestReviewR12B3ShotsOfOne(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	meetupAt(t, m.ID, -3*time.Hour)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	shoot := func() (*app.SavedPost, error) {
		ph, err := testApp.SavePostPhoto(ctx, host, app.Upload{Data: smallJPEG(t)}, 8, 8)
		noErr(t, err)
		return testApp.ShootMeetup(ctx, host, m.ID, app.MeetupShotIn{Body: "打得很开心", Photos: []app.PostPhoto{*ph}, Anyway: true}, uniq("k"))
	}
	var ids []int64
	for range 5 {
		p, err := shoot()
		noErr(t, err)
		ids = append(ids, p.ID)
	}
	_, err = shoot()
	wantCode(t, err, "MEETUP_SHOTS")
	noErr(t, testApp.DeleteMyPost(ctx, host, ids[0]))
	p, err := shoot()
	noErr(t, err)
	if slices.Contains(ids, p.ID) {
		t.Fatal("a new one in the place of the one taken off")
	}
}
