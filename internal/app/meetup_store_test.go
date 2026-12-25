package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 活动召集第三批 (docs/MEETUP_DESIGN.md §9, HZ43–HZ53): a store's own
// meetups, the ones customers hold at a store, a class's seats as sign-ups,
// the coupon of checking in.

// storeStart is the city's first store starting a meetup as its main brand.
func (c *meetupCity) storeStart(t *testing.T, mod func(*app.MeetupIn)) (*app.SavedMeetup, error) {
	t.Helper()
	in := app.MeetupIn{Title: "周六手冲咖啡品鉴 " + wordOf("c", 4), Intro: "店里请大家尝新到的豆子", Category: "store",
		StartsAt: time.Now().Add(50 * time.Hour), Minutes: 90, MaxPeople: 12, FeeKind: "free", Audience: "public",
		ToFeed: true, Words: "周六来店里喝咖啡", NotesOK: true}
	if mod != nil {
		mod(&in)
	}
	return testApp.StoreCreateMeetup(context.Background(), c.s.branchID, 0, in, uniq("k"))
}

func storeTab(t *testing.T, branchID int64, tab string) *app.StoreMeetupList {
	t.Helper()
	out, err := testApp.StoreMeetups(context.Background(), branchID, tab)
	noErr(t, err)
	return out
}

func inTab(l *app.StoreMeetupList, id int64) *app.MeetupCard {
	for _, m := range l.Meetups {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// A store's meetup goes out at once as its brand's (HZ44): its post is the
// brand's, in the feed apart from the store's one post a day (two a day of
// its own, HZ13); an offer is not a meetup (HZ45); at the store or a public
// place, never someone's home; no series of its own; the store is no one
// counted; it is edited, listed and called off from the store's list.
func TestStoreMeetups(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	brand := brandOf(t, s.branchID)

	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.Items = []int64{s.tea, s.water} })
	noErr(t, err)
	if m.Status != "open" || m.PostID == 0 || m.Feed != "in" {
		t.Fatalf("started: %+v", m)
	}
	var author, topic string
	var brandOn int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT author, topic, brand_id FROM posts WHERE id=$1`, m.PostID).Scan(&author, &topic, &brandOn))
	if author != "brand" || topic != "meetup" || brandOn != brand {
		t.Fatalf("its post: %s %s brand %d (want %d)", author, topic, brandOn, brand)
	}
	if !has(feedIDs(t, app.PostViewer{}, c.plaza, app.PlazaQuery{Tab: "new"}), m.PostID) {
		t.Fatal("its post is in the feed")
	}
	// the store's own post of the day still goes to the plaza: a meetup's does not take it
	day, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "今天上新"}, uniq("k"))
	noErr(t, err)
	if plazaState(t, day.IDs[0]) != "in" {
		t.Fatalf("the store's post of the day: %s", plazaState(t, day.IDs[0]))
	}
	// its post goes with the meetup, not as a post
	wantCode(t, testApp.DeletePost(ctx, s.branchID, m.PostID), "MEETUP_POST")

	// an offer is no meetup, unless the store says so (HZ45)
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.Title = "周末全场满300减50 " + wordOf("d", 3) })
	wantCode(t, err, "MEETUP_PROMO")
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.Title = "第二杯半价品鉴会 " + wordOf("d", 3) })
	wantCode(t, err, "MEETUP_PROMO")
	two, err := c.storeStart(t, func(in *app.MeetupIn) { in.Title = "周末全场满300减50 " + wordOf("d", 3); in.Anyway = true })
	noErr(t, err)
	if two.Feed != "in" {
		t.Fatalf("the second of the day is in the feed: %s", two.Feed)
	}
	// a third the same day: on the store's page and with the meetups, not in
	// the feed (HZ13, StorePostsDay 2); out is the platform's word alone
	three, err := c.storeStart(t, nil)
	noErr(t, err)
	if three.Feed != "out" || plazaState(t, three.PostID) != "" {
		t.Fatalf("the third of the day: %s, %q", three.Feed, plazaState(t, three.PostID))
	}
	// at someone's home: no; every week: no (copied from the list instead)
	at := c.at
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.PlaceKind, in.PlaceName, in.At = "private", "我家", &at })
	wantCode(t, err, "MEETUP_STORE_PLACE")
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.Weeks = 3 })
	wantCode(t, err, "VALIDATION")
	// goods not of the store's, a group order not of the store's, a coupon not of the store's
	other := newStore(t, false)
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.Items = []int64{other.tea} })
	wantCode(t, err, "MEETUP_GOODS")
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.GoCode = "abc123" })
	wantCode(t, err, "MEETUP_GO_CODE")
	theirs := other.give(t, old(t), app.CouponStoreFree, 1000, 0, 7)
	var theirBatch int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT batch_id FROM customer_coupons WHERE id=$1`, theirs).Scan(&theirBatch))
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.CouponBatch = theirBatch })
	wantCode(t, err, "MEETUP_COUPON")
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.FanGroup = true })
	wantCode(t, err, "MEETUP_NO_FANS")

	// at most so many of the brand's at once
	meetupRules(t, func(r *app.MeetupRules) { r.StoreOpen = 3 })
	_, err = c.storeStart(t, nil)
	wantCode(t, err, "MEETUP_LIMIT")

	// signing up: the store is nobody counted; the page shows the brand and its goods
	ann, bob := old(t), old(t)
	for _, who := range []int64{ann, bob} {
		j, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
		if j.Status != "going" {
			t.Fatalf("goes: %+v", j)
		}
	}
	p := meetupPage(t, ann, m.Code)
	if p.HostKind != "brand" || p.Going != 2 || p.Mine != "going" || p.PlaceKind != "store" || p.Store == nil || len(p.Items) != 2 {
		t.Fatalf("its page: kind %s going %d mine %s place %s store %+v items %d", p.HostKind, p.Going, p.Mine, p.PlaceKind, p.Store, len(p.Items))
	}
	if p.ItemIDs != nil || p.BrandID != 0 {
		t.Fatalf("what the store set is the store's: %v %d", p.ItemIDs, p.BrandID)
	}
	// the store's own page of it
	mine, err := testApp.MeetupByID(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, m.ID, "zh")
	noErr(t, err)
	if mine.Mine != "host" || mine.BrandID != brand || len(mine.ItemIDs) != 2 {
		t.Fatalf("the store's page: mine %s brand %d items %v", mine.Mine, mine.BrandID, mine.ItemIDs)
	}
	people, err := testApp.StoreMeetupPeople(ctx, s.branchID, m.ID)
	noErr(t, err)
	if len(people) != 2 {
		t.Fatalf("those going: %+v", people)
	}
	// another store's hand is not on it
	_, err = testApp.StoreMeetupPeople(ctx, other.branchID, m.ID)
	wantCode(t, err, "MEETUP_NOT_HOST")
	wantCode(t, testApp.StoreCancelMeetup(ctx, other.branchID, 0, m.ID, "不办了"), "MEETUP_NOT_HOST")

	// edited from the list: the words change; its goods go
	in := app.MeetupIn{Title: "周六手冲咖啡品鉴（改）", Intro: p.Intro, Category: "store", StartsAt: p.StartsAt, Minutes: 90,
		MaxPeople: 12, FeeKind: "free", Audience: "public", NotesOK: true}
	noErr(t, testApp.StoreEditMeetup(ctx, s.branchID, 0, m.ID, in))
	if p := meetupPage(t, ann, m.Code); p.Title != "周六手冲咖啡品鉴（改）" || len(p.Items) != 0 {
		t.Fatalf("edited: %s %d", p.Title, len(p.Items))
	}
	// the list's tabs
	open := storeTab(t, s.branchID, "open")
	if card := inTab(open, m.ID); card == nil || card.Mine != "host" || card.Going != 2 || card.HostKind != "brand" {
		t.Fatalf("the open tab: %+v", card)
	}
	if inTab(storeTab(t, other.branchID, "open"), m.ID) != nil {
		t.Fatal("another store's list")
	}
	stats, err := testApp.StoreMeetupStats(ctx, s.branchID, m.ID)
	noErr(t, err)
	if stats.Going != 2 || stats.Arrived != 0 || stats.Coupons != 0 || stats.Orders != 0 {
		t.Fatalf("what it brought: %+v", stats)
	}
	// called off: those going are told
	noErr(t, testApp.StoreCancelMeetup(ctx, s.branchID, 0, three.ID, "人太少"))
	if inTab(storeTab(t, s.branchID, "cancelled"), three.ID) == nil || inTab(storeTab(t, s.branchID, "open"), three.ID) != nil {
		t.Fatal("called off: on the cancelled tab")
	}
	noErr(t, testApp.StoreCancelMeetup(ctx, s.branchID, 0, m.ID, "下雨"))
	if msgs(t, ann, "meetup.cancelled") != 1 || msgs(t, bob, "meetup.cancelled") != 1 {
		t.Fatal("those going are told it is off")
	}
}

// A customer's meetup at a store (HZ49): the store sees it on its list with
// a dot until it looks, may answer under its post and report it.
func TestStoreMeetupsHere(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	noErr(t, testApp.StoreMeetupsSeen(ctx, s.branchID))
	host := meetupHost(t)
	m, err := c.start(t, host, func(in *app.MeetupIn) {
		in.PlaceKind, in.PlaceName, in.At, in.StoreBrand = "store", "", nil, brandOf(t, s.branchID)
		in.Category = "food"
	})
	noErr(t, err)
	n, err := testApp.StoreMeetupBadge(ctx, s.branchID)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("the dot: %d", n)
	}
	here := storeTab(t, s.branchID, "here")
	if card := inTab(here, m.ID); card == nil || card.HostKind != "customer" || card.Mine != "" || here.HereNew != 1 {
		t.Fatalf("the here tab: %+v new %d", card, here.HereNew)
	}
	noErr(t, testApp.StoreMeetupsSeen(ctx, s.branchID))
	if n, _ := testApp.StoreMeetupBadge(ctx, s.branchID); n != 0 {
		t.Fatalf("looked: %d", n)
	}
	// the store answers under its post, as at its own
	r, err := testApp.StoreComment(ctx, s.branchID, 0, m.PostID, app.CommentIn{Body: "欢迎来，给大家留了靠窗的位子"})
	noErr(t, err)
	if r.ID == 0 {
		t.Fatalf("answered: %+v", r)
	}
	// not a meetup at another store
	other := newStore(t, false)
	_, err = testApp.StoreComment(ctx, other.branchID, 0, m.PostID, app.CommentIn{Body: "也来我们店"})
	if err == nil {
		t.Fatal("another store answered under a meetup held elsewhere")
	}
	wantCode(t, testApp.StoreReportMeetup(ctx, other.branchID, m.ID, "spam", ""), "MEETUP_NOT_FOUND")
	noErr(t, testApp.StoreReportMeetup(ctx, s.branchID, m.ID, "spam", "在店里卖别家的东西"))
	// the store is no host of it
	_, err = testApp.StoreMeetupPeople(ctx, s.branchID, m.ID)
	wantCode(t, err, "MEETUP_NOT_HOST")
}

// The coupon of checking in (HZ47): the store's own claimable coupon, given
// once a meetup when one checks in, never at sign-up; at most CouponsDay a
// day from meetups; one is told.
func TestStoreMeetupCoupon(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	batch := meetupBatch(t, s, "满300减50", app.CouponStoreThreshold, 5000, 30000)
	m, err := c.storeStart(t, func(in *app.MeetupIn) { in.CouponBatch = batch })
	noErr(t, err)
	ann, bob := old(t), old(t)
	for _, who := range []int64{ann, bob} {
		_, err := testApp.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
		noErr(t, err)
	}
	p := meetupPage(t, ann, m.Code)
	if p.Coupon == nil || p.Coupon.Value != 5000 || p.Coupon.Threshold != 30000 || p.Coupon.Given {
		t.Fatalf("its coupon, not given at sign-up: %+v", p.Coupon)
	}
	if couponsOf(t, ann, batch) != 0 {
		t.Fatal("given at sign-up")
	}
	meetupAt(t, m.ID, 30*time.Minute)
	code, err := testApp.StoreCheckinCode(ctx, s.branchID, m.ID)
	noErr(t, err)
	noErr(t, testApp.CheckIn(ctx, ann, m.ID, code.Token))
	noErr(t, testApp.CheckIn(ctx, ann, m.ID, code.Token))
	if couponsOf(t, ann, batch) != 1 || msgs(t, ann, "meetup.coupon") != 1 {
		t.Fatalf("checked in: %d coupons, told %d", couponsOf(t, ann, batch), msgs(t, ann, "meetup.coupon"))
	}
	if p := meetupPage(t, ann, m.Code); p.Coupon == nil || !p.Coupon.Given {
		t.Fatalf("its page says it was given: %+v", p.Coupon)
	}
	// the store takes bob's own code
	got, err := testApp.StoreCheckInPass(ctx, s.branchID, 0, m.ID, meetupPage(t, bob, m.Code).Pass)
	noErr(t, err)
	if got.Handle != handleOf(t, bob) || couponsOf(t, bob, batch) != 1 {
		t.Fatalf("bob taken: %+v, %d coupons", got, couponsOf(t, bob, batch))
	}
	// ticked off and on again: not twice
	noErr(t, testApp.StoreMeetupMark(ctx, s.branchID, 0, m.ID, handleOf(t, bob), "clear"))
	noErr(t, testApp.StoreMeetupMark(ctx, s.branchID, 0, m.ID, handleOf(t, bob), "arrived"))
	if couponsOf(t, bob, batch) != 1 {
		t.Fatalf("ticked again: %d coupons", couponsOf(t, bob, batch))
	}
	stats, err := testApp.StoreMeetupStats(ctx, s.branchID, m.ID)
	noErr(t, err)
	if stats.Arrived != 2 || stats.Coupons != 2 || stats.Used != 0 {
		t.Fatalf("what it brought: %+v", stats)
	}

	// CouponsDay: a second meetup the same day gives ann none
	meetupRules(t, func(r *app.MeetupRules) { r.CouponsDay = 1 })
	batch2 := meetupBatch(t, s, "无门槛10元", app.CouponStoreFree, 1000, 0)
	m2, err := c.storeStart(t, func(in *app.MeetupIn) { in.CouponBatch = batch2 })
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, ann, m2.ID, app.MeetupJoinIn{})
	noErr(t, err)
	meetupAt(t, m2.ID, 30*time.Minute)
	code, err = testApp.StoreCheckinCode(ctx, s.branchID, m2.ID)
	noErr(t, err)
	noErr(t, testApp.CheckIn(ctx, ann, m2.ID, code.Token))
	if couponsOf(t, ann, batch2) != 0 || msgs(t, ann, "meetup.coupon") != 1 {
		t.Fatalf("a day's coupons: %d", couponsOf(t, ann, batch2))
	}
	// a batch paused since: none either, and a new one cannot hang it
	_, err = testApp.DB.Exec(ctx, `UPDATE coupon_batches SET status='paused' WHERE id=$1`, batch)
	noErr(t, err)
	_, err = c.storeStart(t, func(in *app.MeetupIn) { in.CouponBatch = batch })
	wantCode(t, err, "MEETUP_COUPON")
}

// meetupBatch is a claimable coupon of the store's main brand.
func meetupBatch(t *testing.T, s *store, name, kind string, value, threshold int64) int64 {
	t.Helper()
	id, err := testApp.SaveStoreBatch(context.Background(), s.branchID, 0, app.CouponBatchInput{Name: name, Kind: kind, Value: value,
		Threshold: threshold, ValidDays: 30}, s.staff)
	noErr(t, err)
	return id
}

func couponsOf(t *testing.T, customerID, batch int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_coupons WHERE customer_id=$1 AND batch_id=$2`,
		customerID, batch).Scan(&n))
	return n
}

// classMeetup is a class shop in the city's plaza, and a store's meetup of
// one of its sessions.
type classMeetup struct {
	*classShop
	session int64
	m       *app.SavedMeetup
}

func newClassMeetup(t *testing.T, start time.Time, seats, online int) *classMeetup {
	t.Helper()
	p := newPlace(t)
	s := newClassShop(t)
	p.in(t, s.store, 0)
	return classMeetupOf(t, s, s.yoga, start, seats, online)
}

// classMeetupOf puts a session of a class of the shop's (its item) on the
// timetable, taught by Ana in studio A, and starts its meetup.
func classMeetupOf(t *testing.T, s *classShop, item int64, start time.Time, seats, online int) *classMeetup {
	t.Helper()
	in := s.classIn("Ana", "A", start, seats, online, 1)
	in.ItemID = item
	session, err := testApp.SaveClass(context.Background(), s.branchID, 0, in, s.staff0())
	noErr(t, err)
	x := &classMeetup{classShop: s, session: session}
	m, err := testApp.StoreCreateMeetup(context.Background(), s.branchID, 0, app.MeetupIn{Title: "周末体验课 " + wordOf("y", 4),
		Intro: "第一次来也可以", Category: "learn", FeeKind: "class", ClassID: x.session, Audience: "public", NotesOK: true}, uniq("k"))
	noErr(t, err)
	x.m = m
	return x
}

func (x *classMeetup) card(t *testing.T, viewer int64) *app.MeetupPage {
	t.Helper()
	return meetupPage(t, viewer, x.m.Code)
}

// A class's meetup (HZ50–HZ52): its time and places are its session's;
// signing up books a seat of it as the store's page does (a service order
// at the class's price), full one waits on its waitlist; the sign-up moves
// with the seat whoever moves it; the class called off calls it off.
func TestStoreMeetupClass(t *testing.T) {
	need(t)
	ctx := context.Background()
	start := soon(50 * time.Hour)
	x := newClassMeetup(t, start, 10, 3)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	p := x.card(t, ann)
	if p.FeeKind != "class" || p.MaxPeople != 3 || !p.StartsAt.Equal(start) || p.Class == nil || p.Class.Price != 45000 ||
		p.Class.Left != 3 || p.Class.SessionID != x.session {
		t.Fatalf("its page: kind %s max %d starts %v class %+v", p.FeeKind, p.MaxPeople, p.StartsAt, p.Class)
	}
	// one meetup a session
	_, err := testApp.StoreCreateMeetup(ctx, x.branchID, 0, app.MeetupIn{Title: "再来一个流瑜伽", Category: "learn", FeeKind: "class",
		ClassID: x.session, Audience: "public", NotesOK: true}, uniq("k"))
	wantCode(t, err, "MEETUP_CLASS_TAKEN")

	orders := map[int64]int64{}
	for _, who := range []int64{ann, bob, cat} {
		j, err := testApp.JoinMeetup(ctx, who, x.m.ID, app.MeetupJoinIn{Name: "学员"})
		noErr(t, err)
		if j.Status != "going" || j.Seat == nil || j.Seat.Order == nil || j.Seat.Order.OrderID == 0 {
			t.Fatalf("a seat: %+v", j)
		}
		orders[who] = j.Seat.Order.OrderID
		o := x.order(t, j.Seat.Order.OrderID)
		if o.Totals.Total != 45000 || o.OrderType != app.TypeMall || o.Service == nil || o.Service.ClassID == nil || *o.Service.ClassID != x.session {
			t.Fatalf("its order: total %d type %s service %+v", o.Totals.Total, o.OrderType, o.Service)
		}
		checked(t, "a seat booked from a meetup", o.ID)
	}
	if again, err := testApp.JoinMeetup(ctx, ann, x.m.ID, app.MeetupJoinIn{}); err != nil || again.Status != "going" {
		t.Fatalf("again is the same: %+v %v", again, err)
	}
	if n := len(statuses(x.class(t, x.session))); n != 3 {
		t.Fatalf("three seats: %d", n)
	}
	// full: one waits only when they say so
	_, err = testApp.JoinMeetup(ctx, dan, x.m.ID, app.MeetupJoinIn{})
	wantCode(t, err, "CLASS_FULL")
	j, err := testApp.JoinMeetup(ctx, dan, x.m.ID, app.MeetupJoinIn{Wait: true})
	noErr(t, err)
	if j.Status != "wait" || j.Seat.Status != app.SeatWaitlist {
		t.Fatalf("dan waits: %+v", j)
	}
	if p := x.card(t, dan); p.Going != 3 || p.Mine != "wait" || p.Class.Left != 0 {
		t.Fatalf("full: going %d mine %s left %d", p.Going, p.Mine, p.Class.Left)
	}
	// ann leaves: her seat given up as on the store's page, dan moves up with an order of his own
	noErr(t, testApp.LeaveMeetup(ctx, ann, x.m.ID))
	if o := x.order(t, orders[ann]); o.AcceptanceStatus != "cancelled" {
		t.Fatalf("ann's order: %s", o.AcceptanceStatus)
	}
	checked(t, "a seat given up from a meetup", orders[ann])
	if p := x.card(t, dan); p.Going != 3 || p.Mine != "going" {
		t.Fatalf("dan moved up: going %d mine %s", p.Going, p.Mine)
	}
	if p := x.card(t, ann); p.Mine != "left" && p.Mine != "" {
		t.Fatalf("ann left: %s", p.Mine)
	}
	// the store cancels bob's seat at the desk: he is no longer going
	noErr(t, testApp.CancelService(ctx, orders[bob], "store", "临时有事", x.staff0()))
	if p := x.card(t, bob); p.Going != 2 || p.Mine == "going" {
		t.Fatalf("bob's seat cancelled: going %d mine %s", p.Going, p.Mine)
	}
	// the meetup's own hand: no people let in by hand, no calling it off but on the timetable
	list, err := testApp.StoreMeetupPeople(ctx, x.branchID, x.m.ID)
	noErr(t, err)
	if len(list) != 4 {
		t.Fatalf("two going, two who left: %+v", list)
	}
	wantCode(t, testApp.StoreMeetupDecide(ctx, x.branchID, 0, x.m.ID, handleOf(t, cat), "remove"), "MEETUP_CLASS_DESK")
	wantCode(t, testApp.StoreCancelMeetup(ctx, x.branchID, 0, x.m.ID, "不办了"), "MEETUP_CLASS_OFF")
	// its session's online seats, its places
	in := x.classIn("Ana", "A", start, 10, 5, 1)
	_, err = testApp.SaveClass(ctx, x.branchID, x.session, in, x.staff0())
	noErr(t, err)
	if p := x.card(t, cat); p.MaxPeople != 5 {
		t.Fatalf("more online seats: %d", p.MaxPeople)
	}
	// the class called off: the meetup too; those with a seat hear it as the
	// class's (their order's message), those interested as the meetup's
	eve := old(t)
	noErr(t, testApp.InterestMeetup(ctx, eve, x.m.ID, "", true))
	noErr(t, testApp.CancelClass(ctx, x.branchID, x.session, "老师生病", x.staff0()))
	if p := x.card(t, cat); p.Phase != "cancelled" || p.Going != 0 || p.Mine == "going" {
		t.Fatalf("called off with its class: %s going %d mine %s", p.Phase, p.Going, p.Mine)
	}
	if o := x.order(t, orders[cat]); o.AcceptanceStatus != "cancelled" {
		t.Fatalf("cat's order: %s", o.AcceptanceStatus)
	}
	checked(t, "a seat of a class called off", orders[cat])
	if msgs(t, eve, "meetup.cancelled") != 1 || msgs(t, cat, "meetup.cancelled") != 0 {
		t.Fatalf("told: eve %d, cat %d", msgs(t, eve, "meetup.cancelled"), msgs(t, cat, "meetup.cancelled"))
	}
}

// A class's meetup checks in at the class's desk (HZ51): the seat checked
// in is the sign-up checked in, and its coupon given; the meetup's own
// check-in is the desk's.
func TestStoreMeetupClassArrives(t *testing.T) {
	need(t)
	ctx := context.Background()
	x := newClassMeetup(t, soon(90*time.Minute), 10, 3)
	ann := old(t)
	j, err := testApp.JoinMeetup(ctx, ann, x.m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	_, err = testApp.StoreCheckinCode(ctx, x.branchID, x.m.ID)
	wantCode(t, err, "CHECKIN_CLASS")
	noErr(t, testApp.ArriveService(ctx, j.Seat.Order.OrderID, x.staff0()))
	people, err := testApp.MeetupByID(ctx, app.CardViewer{Kind: "customer", CustomerID: ann}, x.m.ID, "zh")
	noErr(t, err)
	if people.ArrivedAt == nil {
		t.Fatal("checked in at the desk is checked in")
	}
	var how string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT arrived_how FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, x.m.ID, ann).Scan(&how))
	if how != "class" {
		t.Fatalf("how: %s", how)
	}
}

// What the back office's form may hang on a meetup (HZ43, HZ46, HZ47,
// HZ50, HZ53): the brand's coupons still given out, the sessions to come of
// its classes booked online that no meetup has yet; the store page's first
// page has the brand's meetups to come (近期活动), gone once called off.
func TestStoreMeetupPicks(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	s := c.s
	p, err := testApp.StoreMeetupPicks(ctx, s.branchID, 0)
	noErr(t, err)
	if len(p.Batches) != 0 || len(p.Classes) != 0 || len(p.Runs) != 0 || p.Fans || p.BrandID != brandOf(t, s.branchID) {
		t.Fatalf("nothing yet: %+v", p)
	}
	batch := meetupBatch(t, s, "签到礼 "+wordOf("q", 3), "store_threshold", 5000, 30000)
	p, err = testApp.StoreMeetupPicks(ctx, s.branchID, 0)
	noErr(t, err)
	if len(p.Batches) != 1 || p.Batches[0].ID != batch || p.Batches[0].Value != 5000 || p.Batches[0].Threshold != 30000 || p.Batches[0].Source != "claim" {
		t.Fatalf("its coupon: %+v", p.Batches)
	}
	other := newStore(t, false)
	if _, err := testApp.StoreMeetupPicks(ctx, s.branchID, brandOf(t, other.branchID)); err != app.ErrNotFound {
		t.Fatalf("another store's brand: %v", err)
	}

	// the store page: its meetups to come on the first page only
	m, err := c.storeStart(t, nil)
	noErr(t, err)
	f, err := testApp.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if len(f.Meetups) != 1 || f.Meetups[0].ID != m.ID || f.Meetups[0].HostKind != "brand" {
		t.Fatalf("近期活动: %+v", f.Meetups)
	}
	f, err = testApp.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 10)
	noErr(t, err)
	if len(f.Meetups) != 0 {
		t.Fatalf("not on the next page: %d", len(f.Meetups))
	}
	noErr(t, testApp.StoreCancelMeetup(ctx, s.branchID, 0, m.ID, "下雨了"))
	f, err = testApp.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if len(f.Meetups) != 0 {
		t.Fatalf("called off: %d", len(f.Meetups))
	}

	// a class's sessions: the one on a meetup is not offered, one to come is
	x := newClassMeetup(t, time.Now().Add(50*time.Hour), 5, 3)
	next, err := testApp.SaveClass(ctx, x.branchID, 0, x.classIn("Ana", "A", time.Now().Add(80*time.Hour), 6, 4, 1), x.staff0())
	noErr(t, err)
	shut, err := testApp.SaveClass(ctx, x.branchID, 0, x.classIn("Ana", "A", time.Now().Add(100*time.Hour), 6, 0, 1), x.staff0())
	noErr(t, err)
	p, err = testApp.StoreMeetupPicks(ctx, x.branchID, 0)
	noErr(t, err)
	var ids []int64
	for _, cl := range p.Classes {
		ids = append(ids, cl.SessionID)
	}
	if !slices.Contains(ids, next) || slices.Contains(ids, x.session) || slices.Contains(ids, shut) {
		t.Fatalf("sessions %v: want %d, not %d (on a meetup) nor %d (none online)", ids, next, x.session, shut)
	}
	for _, cl := range p.Classes {
		if cl.SessionID == next && (cl.OnlineSeats != 4 || cl.Price <= 0 || cl.Currency == "") {
			t.Fatalf("the session: %+v", cl)
		}
	}
}
