package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 活动召集 (docs/MEETUP_DESIGN.md): starting one, signing up, the waiting
// list, the deadline and the reminders, who sees what, the platform.

// meetupCity is a city of the plaza customers see (three stores), with the
// community's numbers set so the tests' posts go out at once.
type meetupCity struct {
	p      plazaPlace
	s      *store
	plaza  int64
	at     app.LatLng
	stores []*store
}

func newMeetupCity(t *testing.T) *meetupCity {
	t.Helper()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.Limited.Posts = 0, 0, 50, 50, 50
	})
	c := &meetupCity{p: newPlace(t), s: newStore(t, false)}
	c.p.in(t, c.s, 0)
	c.stores = []*store{c.s}
	for range 2 {
		o := newStore(t, false)
		c.p.in(t, o, 0.01)
		c.stores = append(c.stores, o)
	}
	c.plaza = plazaOf(t, c.s)
	c.at = app.LatLng{c.p.lat + 0.02, c.p.lng}
	return c
}

// host is a customer a month old who read the host's notes; one who never
// ordered, so the platform does not look at their meetups first.
func meetupHost(t *testing.T) int64 {
	t.Helper()
	return old(t)
}

func (c *meetupCity) start(t *testing.T, host int64, mod func(*app.MeetupIn)) (*app.SavedMeetup, error) {
	t.Helper()
	at := c.at
	in := app.MeetupIn{Title: "周六羽毛球 " + wordOf("b", 6), Intro: "一起打球，新手也欢迎", Category: "sport",
		StartsAt: time.Now().Add(50 * time.Hour), Minutes: 120, PlaceKind: "public", PlaceName: "BGC 羽毛球馆 3 号场", At: &at,
		MaxPeople: 4, FeeKind: "aa", FeeText: "约 250，场地费", Audience: "public", ToFeed: true, Words: "周六来打球", NotesOK: true}
	if mod != nil {
		mod(&in)
	}
	return testApp.CreateMeetup(context.Background(), host, in, uniq("k"))
}

// meetupRules sets the platform's numbers of meetups for a test and puts
// the defaults back after it.
func meetupRules(t *testing.T, mod func(*app.MeetupRules)) {
	t.Helper()
	ctx := context.Background()
	admin := adminActor(t)
	base, err := testApp.MeetupRulesOf(ctx)
	noErr(t, err)
	r := base
	mod(&r)
	_, err = testApp.SaveMeetupRules(ctx, admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveMeetupRules(context.Background(), admin, base)
		noErr(t, err)
	})
}

func msgs(t *testing.T, customerID int64, key string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key=$2`, customerID, key).Scan(&n))
	return n
}

func meetupPage(t *testing.T, viewer int64, code string) *app.MeetupPage {
	t.Helper()
	p, err := testApp.MeetupByCode(context.Background(), viewer, code, "zh", nil)
	noErr(t, err)
	return p
}

func listed(t *testing.T, q app.MeetupQuery, id int64) *app.MeetupCard {
	t.Helper()
	out, err := testApp.Meetups(context.Background(), q)
	noErr(t, err)
	for _, m := range out.Meetups {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// zoneAtNight is a time zone where it is past nine in the evening now: six
// hours on it is tomorrow there.
func zoneAtNight() string {
	off := (21 - time.Now().UTC().Hour() + 24) % 24
	if off > 12 {
		off -= 24
	}
	return fmt.Sprintf("Etc/GMT%+d", -off)
}

// A meetup goes out with its post in the feed; people sign up, bring
// friends, wait for a place and move up when one leaves (HZ15–HZ19).
func TestMeetupSignUps(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	min3 := 3
	m, err := c.start(t, host, func(in *app.MeetupIn) { in.MinPeople, in.PlusMax = &min3, 1 })
	noErr(t, err)
	if m.Status != "open" || len(m.Code) != 8 || m.PostID == 0 {
		t.Fatalf("started: %+v", m)
	}
	// its post is in the feed, with its card read now
	if !has(feedIDs(t, app.PostViewer{}, c.plaza, app.PlazaQuery{Tab: "new"}), m.PostID) {
		t.Fatal("its post is in the feed")
	}
	q, err := testApp.MeetupQuotaOf(ctx, host, c.p.cc)
	noErr(t, err)
	if q.Open != 1 || q.Max != 3 || q.Why != "" || q.NeedNotes {
		t.Fatalf("quota: %+v", q)
	}
	// its post changes and goes with the meetup, not as a post
	wantCode(t, testApp.DeleteMyPost(ctx, host, m.PostID), "MEETUP_POST")

	ann, bob, cat := old(t), old(t), old(t)
	j, err := testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{Plus: 1})
	noErr(t, err)
	if j.Status != "going" {
		t.Fatalf("ann goes: %+v", j)
	}
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{Plus: 2})
	wantCode(t, err, "VALIDATION")
	j, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if j.Status != "going" {
		t.Fatalf("bob goes: %+v", j)
	}
	// host 1 + ann and a friend 2 + bob 1 = 4, full: cat waits
	j, err = testApp.JoinMeetup(ctx, cat, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if j.Status != "wait" {
		t.Fatalf("cat waits: %+v", j)
	}
	card := listed(t, app.MeetupQuery{PlazaID: c.plaza, Viewer: cat}, m.ID)
	if card == nil || card.Going != 4 || card.Phase != "full" || card.Waiting != 1 || card.Mine != "wait" || card.HostKind != "customer" {
		t.Fatalf("the channel's card: %+v", card)
	}
	if len(card.Faces) != 2 {
		t.Fatalf("the faces of those going: %+v", card.Faces)
	}
	// signed up twice is the same sign-up
	j, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{Plus: 1})
	noErr(t, err)
	if j.Status != "going" {
		t.Fatalf("again: %+v", j)
	}
	// the host does not sign up
	_, err = testApp.JoinMeetup(ctx, host, m.ID, app.MeetupJoinIn{})
	wantCode(t, err, "MEETUP_HOST")

	// ann leaves: two places, cat moves up and is told (HZ19)
	noErr(t, testApp.LeaveMeetup(ctx, ann, m.ID))
	p := meetupPage(t, cat, m.Code)
	if p.Mine != "going" || p.Going != 3 || msgs(t, cat, "meetup.in") != 1 {
		t.Fatalf("cat moved up: mine %s going %d", p.Mine, p.Going)
	}
	if len(p.People) != 2 || p.HostStats == nil || p.Post == nil || p.Post.ID != m.PostID {
		t.Fatalf("its page: %+v", p)
	}
	// interested: counted, told when only a few places are left
	dan := old(t)
	noErr(t, testApp.InterestMeetup(ctx, dan, m.ID, "", true))
	if p := meetupPage(t, dan, m.Code); p.Interested != 1 || p.Mine != "interested" {
		t.Fatalf("dan is interested: %+v", p.MeetupCard)
	}
	// the card in a chat and on the feed is the same, read now (HZ31, HZ33)
	views, err := testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: dan}, []app.CardRef{{K: "meetup", ID: m.ID}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State != "ok" || views[0].Meetup == nil || views[0].Meetup.Going != 3 || views[0].Meetup.Mine != "interested" {
		t.Fatalf("its card: %+v", views)
	}
	detail, err := testApp.PostDetail(ctx, app.PostViewer{}, m.PostID)
	noErr(t, err)
	if len(detail.Cards) != 1 || detail.Cards[0].Meetup == nil || detail.Cards[0].Meetup.Code != m.Code {
		t.Fatalf("its post's card: %+v", detail.Cards)
	}

	// after sign-ups: what it is stays; its time moves twice at most, everyone told (HZ14, HZ20)
	page := meetupPage(t, host, m.Code)
	if !page.Taken {
		t.Fatal("people signed up")
	}
	edit := func(mod func(*app.MeetupIn)) error {
		at := c.at
		in := app.MeetupIn{Title: page.Title, Intro: page.Intro, Category: page.Category, StartsAt: page.StartsAt,
			Minutes: int(page.EndsAt.Sub(page.StartsAt).Minutes()), PlaceKind: "public", PlaceName: page.PlaceName, At: &at,
			MinPeople: page.MinPeople, MaxPeople: page.MaxPeople, PlusMax: page.PlusMax, CloseMinutes: int(page.StartsAt.Sub(page.ClosesAt).Minutes()),
			FeeKind: page.FeeKind, FeeText: page.FeeText, Audience: "public", ToFeed: true, Words: "周六来打球"}
		mod(&in)
		return testApp.EditMeetup(ctx, host, m.ID, in)
	}
	wantCode(t, edit(func(in *app.MeetupIn) { in.Category = "food" }), "MEETUP_FIXED")
	wantCode(t, edit(func(in *app.MeetupIn) { in.MaxPeople = 3 }), "MEETUP_FEWER")
	noErr(t, edit(func(in *app.MeetupIn) { in.StartsAt = in.StartsAt.Add(time.Hour) }))
	if msgs(t, bob, "meetup.moved") != 1 || msgs(t, cat, "meetup.moved") != 1 {
		t.Fatal("those going are told it moved")
	}
	// bob leaves for the move: not a late one
	noErr(t, testApp.AnswerMove(ctx, bob, m.ID, false))
	var late bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT late_leave FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, bob).Scan(&late))
	if late {
		t.Fatal("leaving for a move is not late")
	}
	noErr(t, testApp.AnswerMove(ctx, cat, m.ID, true))
	// more places: dan signs up, it is 3 again
	page = meetupPage(t, host, m.Code)
	noErr(t, edit(func(in *app.MeetupIn) { in.StartsAt = page.StartsAt; in.MaxPeople = 6 }))
	_, err = testApp.JoinMeetup(ctx, dan, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	page = meetupPage(t, host, m.Code)
	noErr(t, edit(func(in *app.MeetupIn) { in.StartsAt = page.StartsAt.Add(time.Hour) }))
	page = meetupPage(t, host, m.Code)
	if page.Moves != 2 {
		t.Fatalf("moved twice: %d", page.Moves)
	}
	wantCode(t, edit(func(in *app.MeetupIn) { in.StartsAt = page.StartsAt.Add(time.Hour) }), "MEETUP_MOVES")

	// the deadline: three, it is on; everyone told (HZ21)
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '1 minute', created_at = now() - interval '3 days' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	p = meetupPage(t, cat, m.Code)
	if !p.On || p.Phase != "closed" || msgs(t, cat, "meetup.on") != 1 || msgs(t, host, "meetup.on") != 1 {
		t.Fatalf("on: %+v", p.MeetupCard)
	}
	_, err = testApp.JoinMeetup(ctx, old(t), m.ID, app.MeetupJoinIn{})
	wantCode(t, err, "MEETUP_CLOSED")
	// the evening before, two hours before, then over
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET starts_at = now() + interval '6 hours', ends_at = now() + interval '8 hours', tz=$2 WHERE id=$1`,
		m.ID, zoneAtNight())
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, cat, "meetup.eve") != 1 {
		t.Fatal("the evening before")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET starts_at = now() + interval '1 hour' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if msgs(t, cat, "meetup.soon") != 1 || msgs(t, dan, "meetup.soon") != 1 || msgs(t, cat, "meetup.eve") != 1 {
		t.Fatal("two hours before, once")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '4 hours', starts_at = now() - interval '3 hours', ends_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	p = meetupPage(t, cat, m.Code)
	if p.Phase != "done" {
		t.Fatalf("over: %s", p.Phase)
	}
	been, err := testApp.MyMeetups(ctx, cat, "been", 0)
	noErr(t, err)
	if len(been.Meetups) != 1 || been.Meetups[0].ID != m.ID {
		t.Fatalf("cat went: %+v", been.Meetups)
	}
	if listed(t, app.MeetupQuery{PlazaID: c.plaza}, m.ID) != nil || listed(t, app.MeetupQuery{PlazaID: c.plaza, Past: true}, m.ID) == nil {
		t.Fatal("over: in the past ones")
	}
}

// Too few by the deadline, or nobody: called off, everyone told; the host
// may say "就这些人，去！" first, or call it off with a reason (HZ21, HZ22).
func TestMeetupCalledOff(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	// three open at once at most (HZ2); two a day is the other test's
	meetupRules(t, func(r *app.MeetupRules) { r.PerDay = 10 })
	five := 5
	few, err := c.start(t, host, func(in *app.MeetupIn) { in.MinPeople, in.MaxPeople = &five, 8 })
	noErr(t, err)
	nobody, err := c.start(t, host, nil)
	noErr(t, err)
	goNow, err := c.start(t, host, func(in *app.MeetupIn) { in.MinPeople, in.MaxPeople = &five, 8 })
	noErr(t, err)
	_, err = c.start(t, host, nil)
	wantCode(t, err, "MEETUP_LIMIT")
	ann, bob := old(t), old(t)
	for _, id := range []int64{few.ID, goNow.ID} {
		for _, who := range []int64{ann, bob} {
			_, err := testApp.JoinMeetup(ctx, who, id, app.MeetupJoinIn{})
			noErr(t, err)
		}
	}
	// three are enough for the host
	wantCode(t, testApp.GoAnyway(ctx, ann, goNow.ID), "MEETUP_NOT_HOST")
	noErr(t, testApp.GoAnyway(ctx, host, goNow.ID))
	if p := meetupPage(t, ann, goNow.Code); !p.On || *p.MinPeople != 3 {
		t.Fatalf("on now: %+v", p.MeetupCard)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id = ANY($1)`, []int64{few.ID, nobody.ID, goNow.ID})
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	p := meetupPage(t, ann, few.Code)
	if p.Phase != "cancelled" || p.EndWhy != "few" || msgs(t, ann, "meetup.few_off") != 1 || msgs(t, host, "meetup.few_off") != 1 {
		t.Fatalf("too few: %+v", p)
	}
	p = meetupPage(t, host, nobody.Code)
	if p.Phase != "cancelled" || p.EndWhy != "nobody" || msgs(t, host, "meetup.nobody") != 1 {
		t.Fatalf("nobody: %+v", p)
	}
	if p := meetupPage(t, ann, goNow.Code); p.Phase != "closed" || !p.On {
		t.Fatalf("it went on: %+v", p.MeetupCard)
	}
	// called off by its host, with words, within a day: a late one (HZ22)
	late, err := c.start(t, host, func(in *app.MeetupIn) { in.StartsAt = time.Now().Add(5 * time.Hour); in.CloseMinutes = 60 })
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, bob, late.ID, app.MeetupJoinIn{})
	noErr(t, err)
	wantCode(t, testApp.CancelMeetup(ctx, host, late.ID, ""), "VALIDATION")
	noErr(t, testApp.CancelMeetup(ctx, host, late.ID, "下雨了"))
	p = meetupPage(t, bob, late.Code)
	if p.Phase != "cancelled" || p.EndNote != "下雨了" || msgs(t, bob, "meetup.cancelled") != 1 || p.HostStats.LateCancels != 1 {
		t.Fatalf("called off: %+v", p)
	}
	views, err := testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: bob}, []app.CardRef{{K: "meetup", ID: late.ID}}, "zh")
	noErr(t, err)
	if views[0].State != "off" {
		t.Fatalf("its card: %+v", views[0])
	}
}

// Asked for the host's yes, with questions; a home's address only to those
// let in (HZ9, HZ10, HZ58); the deadline takes those not let in off.
func TestMeetupApproveAndPrivate(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	_, err := c.start(t, host, func(in *app.MeetupIn) { in.PlaceKind, in.PlaceLine = "private", "" })
	wantCode(t, err, "VALIDATION")
	_, err = c.start(t, host, func(in *app.MeetupIn) { in.Questions = []string{"你的微信号是？"} })
	wantCode(t, err, "MEETUP_ASK_CONTACT")
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.Title, in.Category = "家里桌游夜", "hobby"
		in.PlaceKind, in.PlaceName, in.PlaceLine = "private", "我家", "Unit 12B, 5 Rizal St"
		in.Approve, in.Questions, in.MaxPeople = true, []string{"玩过狼人杀吗？"}, 6
	})
	noErr(t, err)
	ann, bob := old(t), old(t)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	wantCode(t, err, "MEETUP_ANSWERS")
	j, err := testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{Answers: []string{"玩过很多次"}})
	noErr(t, err)
	if j.Status != "pending" || msgs(t, host, "meetup.ask") != 1 {
		t.Fatalf("ann waits for the host: %+v", j)
	}
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{Answers: []string{"没有"}})
	noErr(t, err)
	p := meetupPage(t, ann, m.Code)
	if p.PlaceLine != "" || p.PlaceName != "" || p.Mine != "pending" {
		t.Fatalf("not let in yet: no address: %+v", p)
	}
	if card := listed(t, app.MeetupQuery{PlazaID: c.plaza}, m.ID); card == nil || card.PlaceName != "" || card.PlaceKind != "private" {
		t.Fatalf("a home is not named: %+v", card)
	}
	people, err := testApp.MeetupPeople(ctx, host, m.ID)
	noErr(t, err)
	if len(people) != 2 || people[0].Status != "pending" || len(people[0].Answers) != 1 || people[0].Answers[0] != "玩过很多次" {
		t.Fatalf("the host's list: %+v", people)
	}
	_, err = testApp.MeetupPeople(ctx, ann, m.ID)
	wantCode(t, err, "MEETUP_NOT_HOST")
	noErr(t, testApp.MeetupDecide(ctx, host, m.ID, handleOf(t, ann), "approve"))
	p = meetupPage(t, ann, m.Code)
	if p.Mine != "going" || p.PlaceLine != "Unit 12B, 5 Rizal St" || p.PlaceName != "我家" || msgs(t, ann, "meetup.approved") != 1 {
		t.Fatalf("let in: %+v", p)
	}
	// bob is not decided by the deadline: not let in (HZ9)
	_, err = testApp.DB.Exec(ctx, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	if p := meetupPage(t, bob, m.Code); p.Mine != "declined" || msgs(t, bob, "meetup.declined") != 1 || p.PlaceLine != "" {
		t.Fatalf("bob not let in: %+v", p.MeetupCard)
	}
}

// Who sees it (HZ12): those with its link, the members of its groups;
// the link changed, the old one is dead (HZ32); never in the channel.
func TestMeetupAudience(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	ownRules(t, nil)
	host := meetupHost(t)
	link, err := c.start(t, host, func(in *app.MeetupIn) { in.Audience = "link" })
	noErr(t, err)
	ann := old(t)
	if p := meetupPage(t, ann, link.Code); p.Audience != "link" {
		t.Fatalf("with the link: %+v", p.MeetupCard)
	}
	if listed(t, app.MeetupQuery{PlazaID: c.plaza}, link.ID) != nil || has(feedIDs(t, app.PostViewer{}, c.plaza, app.PlazaQuery{Tab: "new"}), link.PostID) {
		t.Fatal("a link's meetup is not in the channel nor the feed")
	}
	_, err = testApp.PostDetail(ctx, app.PostViewer{CustomerID: ann}, link.PostID)
	wantCode(t, err, "POST_NOT_FOUND")
	_, err = testApp.JoinMeetup(ctx, ann, link.ID, app.MeetupJoinIn{})
	wantCode(t, err, "MEETUP_NOT_FOUND")
	_, err = testApp.JoinMeetup(ctx, ann, link.ID, app.MeetupJoinIn{Code: link.Code})
	noErr(t, err)
	code, err := testApp.NewMeetupLink(ctx, host, link.ID)
	noErr(t, err)
	_, err = testApp.MeetupByCode(ctx, old(t), link.Code, "zh", nil)
	wantCode(t, err, "MEETUP_NOT_FOUND")
	if p := meetupPage(t, ann, code); p.Mine != "going" {
		t.Fatal("ann is still in it")
	}
	views, err := testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: old(t)},
		[]app.CardRef{{K: "meetup", ID: link.ID, N: link.Code}, {K: "meetup", ID: link.ID, N: code}}, "zh")
	noErr(t, err)
	if len(views) != 2 || views[0].State != "invalid" || views[1].State != "ok" {
		t.Fatalf("an old link's card is dead: %+v", views)
	}

	// for a group only: its members see it, others are told it is a group's
	gid := ownGroup(t, host)
	member := old(t)
	_, err = testApp.JoinOwnGroup(ctx, member, app.OwnJoinIn{Code: ownLink(t, host, gid)})
	noErr(t, err)
	_, err = c.start(t, member, func(in *app.MeetupIn) { in.Audience, in.Groups = "groups", []int64{gid + 100000} })
	wantCode(t, err, "VALIDATION")
	grp, err := c.start(t, host, func(in *app.MeetupIn) { in.Audience, in.Groups = "groups", []int64{gid} })
	noErr(t, err)
	if p := meetupPage(t, member, grp.Code); p.Audience != "groups" {
		t.Fatal("a member sees it")
	}
	_, err = testApp.MeetupByCode(ctx, old(t), grp.Code, "zh", nil)
	wantCode(t, err, "MEETUP_GROUPS_ONLY")
	if listed(t, app.MeetupQuery{PlazaID: c.plaza}, grp.ID) != nil {
		t.Fatal("not in the channel")
	}
}

// A new account's meetups are looked at first, one at a time, ten people
// at most; words that may not be held stop it, words of money hold it; the
// platform takes it down and its people are told; twice, and the host holds
// none for a while (HZ2, HZ54–HZ57); a country switched off takes none (HZ62).
func TestMeetupPlatform(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	admin := adminActor(t)
	newbie := pal(t)
	_, err := c.start(t, newbie, func(in *app.MeetupIn) { in.NotesOK = false })
	wantCode(t, err, "MEETUP_NOTES")
	_, err = c.start(t, newbie, func(in *app.MeetupIn) { in.MaxPeople = 12 })
	wantCode(t, err, "VALIDATION")
	held, err := c.start(t, newbie, nil)
	noErr(t, err)
	if held.Status != "review" {
		t.Fatalf("a new account's is looked at first: %+v", held)
	}
	_, err = c.start(t, newbie, nil)
	wantCode(t, err, "MEETUP_LIMIT")
	_, err = testApp.MeetupByCode(ctx, old(t), held.Code, "zh", nil)
	wantCode(t, err, "MEETUP_NOT_FOUND")
	if p := meetupPage(t, newbie, held.Code); p.Phase != "review" {
		t.Fatalf("its host sees it waiting: %s", p.Phase)
	}
	list, err := testApp.AdminMeetups(ctx, "review", "", c.p.cc, 0)
	noErr(t, err)
	if len(list.Meetups) != 1 || list.Meetups[0].ID != held.ID || list.Meetups[0].CaseID == 0 {
		t.Fatalf("the platform's tab: %+v", list.Meetups)
	}
	noErr(t, testApp.DecideCase(ctx, admin, list.Meetups[0].CaseID, app.DecideIn{Decision: "keep"}))
	if p := meetupPage(t, old(t), held.Code); p.Phase != "signing" {
		t.Fatalf("let out: %s", p.Phase)
	}

	host := meetupHost(t)
	_, err = c.start(t, host, func(in *app.MeetupIn) { in.Intro = "教你炒虚拟币，稳赚" })
	wantCode(t, err, "MEETUP_FORBIDDEN")
	for i := range 2 {
		m, err := c.start(t, host, func(in *app.MeetupIn) { in.Intro = "报名先交定金" })
		noErr(t, err)
		if m.Status != "review" {
			t.Fatalf("money words are looked at first: %+v", m)
		}
		// let out, people sign up, then taken down
		var caseID int64
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, m.PostID).Scan(&caseID))
		noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "keep"}))
		ann := old(t)
		_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "post", ID: m.PostID, Reason: "scam"}))
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, m.PostID).Scan(&caseID))
		noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2}))
		_, err = testApp.RunMeetupClock(ctx)
		noErr(t, err)
		p := meetupPage(t, ann, m.Code)
		if p.Phase != "removed" || p.EndWhy != "platform" || msgs(t, ann, "meetup.removed") != 1 || msgs(t, host, "meetup.removed") != i+1 {
			t.Fatalf("taken down: %+v", p.MeetupCard)
		}
	}
	_, err = c.start(t, host, nil)
	wantCode(t, err, "MEETUP_BLOCKED")
	_, err = testApp.AdminMeetups(ctx, "all", "", c.p.cc, 0)
	noErr(t, err)

	// the platform's switch of a country
	other := meetupHost(t)
	noErr(t, testApp.SetMeetupCountry(ctx, admin, c.p.cc, "off"))
	_, err = c.start(t, other, nil)
	wantCode(t, err, "MEETUP_OFF")
	q, err := testApp.MeetupQuotaOf(ctx, other, c.p.cc)
	noErr(t, err)
	if q.Why != "closed" {
		t.Fatalf("closed here: %+v", q)
	}
	noErr(t, testApp.SetMeetupCountry(ctx, admin, c.p.cc, "open"))
	_, err = c.start(t, other, nil)
	noErr(t, err)

	// the rules: saved, and back
	r, err := testApp.MeetupRulesOf(ctx)
	noErr(t, err)
	r.MaxOpen = 0
	_, err = testApp.SaveMeetupRules(ctx, admin, r)
	wantCode(t, err, "VALIDATION")
}

// What the pages need of the first part's second half (docs/MEETUP_DESIGN.md
// §20.2): a store picked by its address, a country's switch with no city,
// who signs up after a move is not asked about it, the host's own page,
// the messages' time and rule, a host kept from meetups for good.
func TestMeetupPageBits(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	admin := adminActor(t)
	host := meetupHost(t)

	// at a store, picked by its address in the mall's search
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.PlaceKind, in.PlaceName, in.StoreSlug, in.Lang = "store", "", c.s.slug, "zh"
	})
	noErr(t, err)
	p := meetupPage(t, host, m.Code)
	if p.PlaceKind != "store" || p.Store == nil || p.PlaceName == "" {
		t.Fatalf("at the store: %+v", p.MeetupCard)
	}
	_, err = c.start(t, host, func(in *app.MeetupIn) { in.PlaceKind, in.StoreSlug = "store", "no-such-store-"+wordOf("x", 4) })
	wantCode(t, err, "MEETUP_STORE")
	// the host's own page says its language and that its post is in the feed
	if p.Lang == "" || !p.InFeed {
		t.Fatalf("the host's page: lang %q in feed %v", p.Lang, p.InFeed)
	}
	if q := meetupPage(t, old(t), m.Code); q.Lang != "" || q.InFeed {
		t.Fatal("only its host reads those")
	}

	// the channel's switch with no city: what the plaza's menu asks
	out, err := testApp.Meetups(ctx, app.MeetupQuery{Country: c.p.cc})
	noErr(t, err)
	if out.Mode != "open" {
		t.Fatalf("open here: %s", out.Mode)
	}
	noErr(t, testApp.SetMeetupCountry(ctx, admin, c.p.cc, "stores"))
	out, err = testApp.Meetups(ctx, app.MeetupQuery{Country: c.p.cc})
	noErr(t, err)
	noErr(t, testApp.SetMeetupCountry(ctx, admin, c.p.cc, "open"))
	if out.Mode != "stores" {
		t.Fatalf("stores only here: %s", out.Mode)
	}

	// moved once: who goes is asked, who signs up after knows the new time
	ann, bob := old(t), old(t)
	_, err = testApp.JoinMeetup(ctx, ann, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	at := c.at
	moved := p.StartsAt.Add(2 * time.Hour)
	noErr(t, testApp.EditMeetup(ctx, host, m.ID, app.MeetupIn{Title: p.Title, Intro: p.Intro, Category: p.Category, StartsAt: moved,
		Minutes: int(p.EndsAt.Sub(p.StartsAt).Minutes()), PlaceKind: "store", StoreSlug: c.s.slug, At: &at,
		MaxPeople: p.MaxPeople, CloseMinutes: int(p.StartsAt.Sub(p.ClosesAt).Minutes()), FeeKind: p.FeeKind, FeeText: p.FeeText,
		Audience: "public", ToFeed: true, Words: "周六来打球", Lang: "zh"}))
	if a := meetupPage(t, ann, m.Code); a.MovedOK != nil {
		t.Fatalf("ann is asked: %v", *a.MovedOK)
	}
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	if b := meetupPage(t, bob, m.Code); b.MovedOK == nil || !*b.MovedOK {
		t.Fatal("bob signed up after it moved: not asked")
	}
	// the message of the move has the time for the reader's own clock
	var args map[string]string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT msg_args FROM customer_messages WHERE customer_id=$1 AND msg_key='meetup.moved'`, ann).Scan(&args))
	when, err := time.Parse(time.RFC3339, args["at"])
	noErr(t, err)
	if !when.Equal(moved.Truncate(time.Second)) || args["tz"] == "" || args["title"] != p.Title || args["when"] == "" {
		t.Fatalf("its words: %+v", args)
	}

	// kept from meetups for good, the tab reads it; lifted, they may again
	noErr(t, testApp.BlockMeetupHost(ctx, admin, m.ID, -1, "多次骗报名费"))
	_, err = c.start(t, host, nil)
	wantCode(t, err, "MEETUP_BLOCKED")
	list, err := testApp.AdminMeetups(ctx, "all", m.Code, "", 0)
	noErr(t, err)
	if len(list.Meetups) != 1 || list.Meetups[0].BlockedUntil == nil || list.Meetups[0].BlockedUntil.Year() != 9999 {
		t.Fatalf("for good: %+v", list.Meetups)
	}
	noErr(t, testApp.BlockMeetupHost(ctx, admin, m.ID, 0, ""))
	_, err = c.start(t, host, nil)
	noErr(t, err)

	// taken down for a rule: its number goes with the message
	var caseID int64
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "post", ID: m.PostID, Reason: "scam"}))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, m.PostID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 3}))
	_, err = testApp.RunMeetupClock(ctx)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT msg_args FROM customer_messages WHERE customer_id=$1 AND msg_key='meetup.removed'`, bob).Scan(&args))
	if args["rule"] != "3" {
		t.Fatalf("the rule: %+v", args)
	}
}

// A card shows the first few of those going that do not hide, however many
// there are; none where the list is kept to those in it.
func TestMeetupCardFaces(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	m, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) { in.MaxPeople = 10 })
	noErr(t, err)
	var going []string
	for i := range 8 {
		who := old(t)
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{Hidden: i == 1})
		noErr(t, err)
		if i != 1 {
			going = append(going, handleOf(t, who))
		}
	}
	faces := func() (out []string) {
		card := listed(t, app.MeetupQuery{PlazaID: c.plaza}, m.ID)
		if card == nil || card.Going != 9 || card.Waiting != 0 || card.Mine != "" {
			t.Fatalf("its card: %+v", card)
		}
		for _, f := range card.Faces {
			out = append(out, f.Handle)
		}
		return out
	}
	if got := faces(); !slices.Equal(got, going[:5]) {
		t.Fatalf("the first five not hiding: %v of %v", got, going)
	}
	tamper(t, `UPDATE meetups SET list_shown = false WHERE id = $1`, m.ID)
	if got := faces(); len(got) != 0 {
		t.Fatalf("its list is not shown: %v", got)
	}
}
