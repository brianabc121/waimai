package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Classes (课程名额, docs/SERVICE_DESIGN.md §5.11, G9, Q36; PRICING_CHECK.md
// G9, S53; BALANCE_CHECK.md W25, B-S20): the timetable, seats booked online
// and at the desk, the waitlist moving up, late cancels and missed classes
// taking a use of the guest's card, checked in and paid with the card.
// Every number here was worked out by hand in those documents; never copy a
// number from the program's output into this file.

// classShop is the sample yoga studio: flow yoga 450.00 for 60 minutes, a
// class taught by Ana or Ben in studio A or B (the seats are the session's, not the room's); a
// private lesson 1,500.00 booked by time; tax 12% included; cards on (PH).
type classShop struct {
	*hairShop
	yoga, private int64
}

func newClassShop(t *testing.T) *classShop {
	t.Helper()
	s := &classShop{hairShop: newPackShop(t)}
	ana, ben := s.person(t, "Ana", "", "f"), s.person(t, "Ben", "", "m")
	room := s.roomKind(t, "教室", 10, 0, "A", "B")
	s.yoga = s.service(t, 0, app.ItemInput{Name: "流瑜伽团课", Price: 45000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true, BookShape: app.ShapeClass, StaffIDs: []int64{ana, ben}, RoomKinds: []int64{room}}})
	s.private = s.service(t, 0, app.ItemInput{Name: "私教课", Price: 150000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true, StaffIDs: []int64{ana, ben}}})
	return s
}

// schedule puts the yoga class on the timetable.
func (s *classShop) schedule(t *testing.T, teacher, room string, start time.Time, seats, online, weeks int) int64 {
	t.Helper()
	id, err := testApp.SaveClass(context.Background(), s.branchID, 0, s.classIn(teacher, room, start, seats, online, weeks), s.staff0())
	noErr(t, err)
	return id
}

func (s *classShop) classIn(teacher, room string, start time.Time, seats, online, weeks int) app.ClassInput {
	staff, res := s.staff[teacher], s.rooms[room]
	return app.ClassInput{ItemID: s.yoga, StaffID: &staff, ResourceID: &res, Start: start, Seats: seats, OnlineSeats: online, Weeks: weeks}
}

// seat is a guest booking a seat on the store's page (wait: or a place on
// the waitlist when it is full).
func (s *classShop) seat(phone string, session int64, wait bool) (*app.SeatResult, error) {
	return testApp.BookClass(context.Background(), s.slug, phone, uniq("seat"), session,
		app.SeatInput{CustomerName: "顾客", Waitlist: wait})
}

// member is the desk booking a seat for someone (force: past the seats;
// wait: the waitlist).
func (s *classShop) member(phone string, session int64, wait, force bool) (*app.SeatResult, error) {
	return testApp.StaffAddSeat(context.Background(), s.branchID, session, uniq("seat"), app.SeatInput{Waitlist: wait, Force: force,
		Member: app.MemberInput{Phone: phone, Name: "会员", Source: "phone"}}, s.staff0())
}

func (s *classShop) class(t *testing.T, id int64) *app.ClassSession {
	t.Helper()
	c, err := testApp.ClassOf(context.Background(), s.branchID, id)
	noErr(t, err)
	return c
}

// statuses are the roster's seats by phone.
func statuses(c *app.ClassSession) map[string]string {
	out := map[string]string{}
	for _, x := range c.Roster {
		out[x.Phone] = x.Status
	}
	return out
}

func rosterSeat(t *testing.T, c *app.ClassSession, phone string) app.Seat {
	t.Helper()
	for _, x := range c.Roster {
		if x.Phone == phone {
			return x
		}
	}
	t.Fatalf("class %d has no seat of %s: %+v", c.ID, phone, c.Roster)
	return app.Seat{}
}

// rules sets the store's class rules: the minutes before a class its
// waitlist closes and a cancel is late (0 is none; the defaults are 120 and
// 240).
func (s *classShop) rules(t *testing.T, waitMin, lateMin int, deduct bool) {
	t.Helper()
	ctx := context.Background()
	set, err := testApp.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.ClassWaitMin, set.Settings.ClassLateMin, set.Settings.ClassDeduct = waitMin, lateMin, deduct
	noErr(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
}

// soon is a minute-whole time d from now.
func soon(d time.Duration) time.Time { return time.Now().Add(d).Truncate(time.Minute) }

// phones are new guests' phone numbers.
func phones(t *testing.T, n int) []string {
	t.Helper()
	out := make([]string, n)
	for i := range out {
		_, out[i] = customer(t)
	}
	return out
}

func onePhone(t *testing.T) string { return phones(t, 1)[0] }

// The timetable and the seats: a weekly series, the teacher and the room
// taken once per session, the online seats, the waitlist moving up (an
// online guest needs an online seat), more seats, the class cancelled, two
// guests at the last seat, checked in, missed and missed taken back.
func TestClassSeats(t *testing.T) {
	s := newClassShop(t)
	ctx := context.Background()

	// four weeks of Ana's class in studio A, 3 seats, 2 of them online
	s1 := s.schedule(t, "Ana", "A", s.at(2, 10, 0), 3, 2, 4)
	week, err := testApp.ClassWeekOf(ctx, s.branchID, s.day(2).Format("2006-01-02"), 28)
	noErr(t, err)
	if len(week.Sessions) != 4 || week.Sessions[0].ID != s1 || len(week.Items) != 1 || week.Items[0].ID != s.yoga ||
		week.Rules.WaitMin != 120 || week.Rules.LateMin != 240 || week.Rules.Deduct {
		t.Fatalf("timetable %+v", week)
	}
	for i, c := range week.Sessions {
		if c.SeriesID == nil || *c.SeriesID != s1 || !c.StartsAt.Equal(s.at(2+7*i, 10, 0)) || !c.EndsAt.Equal(s.at(2+7*i, 11, 0)) ||
			c.Seats != 3 || c.OnlineSeats != 2 || c.StaffName != "Ana" || c.RoomName != "A" {
			t.Fatalf("week %d: %+v", i+1, c)
		}
	}
	// Ana teaches then, studio A is used then: the second week clashes
	_, err = testApp.SaveClass(ctx, s.branchID, 0, s.classIn("Ana", "B", s.at(9, 10, 30), 5, 5, 1), s.staff0())
	wantCode(t, err, "SLOT_TAKEN")
	_, err = testApp.SaveClass(ctx, s.branchID, 0, s.classIn("Ben", "A", s.at(2, 10, 30), 5, 5, 1), s.staff0())
	wantCode(t, err, "SLOT_TAKEN")
	// a class is booked as a seat, not as a time
	_, err = testApp.Book(ctx, s.slug, onePhone(t), uniq("bk"), app.BookingInput{Start: s.at(2, 10, 0), CustomerName: "顾客",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.yoga}}})
	wantCode(t, err, "CLASS_BY_SESSION")
	// a private lesson then is Ben's: Ana teaches the class
	_, err = testApp.Book(ctx, s.slug, onePhone(t), uniq("bk"), app.BookingInput{Start: s.at(2, 10, 0), CustomerName: "顾客",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.private, StaffID: s.staff["Ana"]}}})
	if err == nil {
		t.Fatal("Ana booked for a private lesson in her class")
	}
	lesson := s.book(t, onePhone(t), s.at(2, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.private})
	if l := lineFor(t, lesson, s.private, 1); *l.Svc.StaffID != s.staff["Ben"] {
		t.Fatalf("the private lesson went to %d, not Ben", *l.Svc.StaffID)
	}
	// and now Ben cannot take a class then
	_, err = testApp.SaveClass(ctx, s.branchID, 0, s.classIn("Ben", "B", s.at(2, 10, 0), 5, 5, 1), s.staff0())
	wantCode(t, err, "SLOT_TAKEN")

	// two guests online, the third online seat is not there
	g := phones(t, 8)
	r1, err := s.seat(g[0], s1, false)
	noErr(t, err)
	if r1.Status != app.SeatBooked || r1.Order == nil || r1.Order.PublicNo[:2] != "S-" {
		t.Fatalf("seat 1: %+v", r1)
	}
	o1 := s.order(t, r1.Order.OrderID)
	checked(t, "seat booked", o1.ID)
	if o1.Kind != app.KindService || o1.Service.Status != app.SvcBooked || o1.Service.ClassID == nil || *o1.Service.ClassID != s1 ||
		o1.Totals.Total != 45000 || o1.Totals.TaxAmount != 4821 || len(o1.Items) != 1 || o1.Items[0].Qty != 1 ||
		o1.Items[0].UnitPrice != 45000 || *o1.Items[0].Svc.StaffID != s.staff["Ana"] || o1.Items[0].Svc.StaffChosen ||
		!o1.Service.StartsAt.Equal(s.at(2, 10, 0)) {
		t.Fatalf("seat order %s %+v %+v %+v", o1.Kind, o1.Service, o1.Totals, o1.Items)
	}
	_, err = s.seat(g[0], s1, false)
	wantCode(t, err, "CLASS_ALREADY")
	// a seat's order does not move
	wantCode(t, testApp.MoveService(ctx, o1.ID, app.MoveInput{Start: ptrTime(s.at(3, 10, 0))}, s.staff0()), "CLASS_NO_MOVE")
	_, err = s.seat(g[1], s1, false)
	noErr(t, err)
	_, err = s.seat(g[2], s1, false)
	wantCode(t, err, "CLASS_FULL")
	w3, err := s.seat(g[2], s1, true)
	noErr(t, err)
	if w3.Status != app.SeatWaitlist || w3.WaitPos != 1 || w3.Order != nil {
		t.Fatalf("waitlist %+v", w3)
	}
	// the desk has the last seat (not an online one), then a waitlist
	m4, err := s.member(g[3], s1, false, false)
	noErr(t, err)
	if m4.Status != app.SeatBooked {
		t.Fatalf("desk seat %+v", m4)
	}
	_, err = s.member(g[4], s1, false, false)
	wantCode(t, err, "CLASS_FULL")
	m5, err := s.member(g[4], s1, true, false)
	noErr(t, err)
	if m5.Status != app.SeatWaitlist || m5.WaitPos != 2 {
		t.Fatalf("desk waitlist %+v", m5)
	}
	mine, err := testApp.StoreClassesOf(ctx, s.slug, g[2], s.day(2).Format("2006-01-02"), 1)
	noErr(t, err)
	if len(mine.Sessions) != 1 || mine.Sessions[0].Left != 0 || mine.Sessions[0].Mine == nil ||
		mine.Sessions[0].Mine.Status != app.SeatWaitlist || mine.Sessions[0].Mine.WaitPos != 1 || !mine.Sessions[0].WaitOpen {
		t.Fatalf("the guest's timetable %+v", mine.Sessions)
	}
	// the first guest gives the seat up in time: the first waiting (online,
	// with an online seat free now) gets it, with an order of their own
	noErr(t, testApp.CancelMySeat(ctx, s.slug, g[0], s1))
	o1 = s.order(t, o1.ID)
	checked(t, "seat given up", o1.ID)
	c := s.class(t, s1)
	st := statuses(c)
	if o1.Service.Status != app.SvcCancelled || st[g[0]] != app.SeatCancelled || st[g[2]] != app.SeatBooked ||
		st[g[4]] != app.SeatWaitlist || c.Booked != 3 || c.Online != 2 || c.Waiting != 1 {
		t.Fatalf("after the first gave up: %s %v %+v", o1.Service.Status, st, c)
	}
	up := rosterSeat(t, c, g[2])
	if up.OrderID == nil || up.Total != 45000 {
		t.Fatalf("moved up %+v", up)
	}
	checked(t, "moved up", *up.OrderID)
	// the second online guest gives up: the desk's member waiting gets it
	noErr(t, testApp.CancelMySeat(ctx, s.slug, g[1], s1))
	c = s.class(t, s1)
	if st = statuses(c); st[g[4]] != app.SeatBooked || c.Booked != 3 || c.Online != 1 || c.Waiting != 0 {
		t.Fatalf("after the second gave up: %v %+v", st, c)
	}
	// fewer seats than taken: no; one more seat: the next waiting gets it
	_, err = s.seat(g[5], s1, true)
	noErr(t, err)
	in := s.classIn("Ana", "A", time.Time{}, 2, 2, 1)
	_, err = testApp.SaveClass(ctx, s.branchID, s1, in, s.staff0())
	wantCode(t, err, "CLASS_SEATS")
	in.Seats = 4
	_, err = testApp.SaveClass(ctx, s.branchID, s1, in, s.staff0())
	noErr(t, err)
	c = s.class(t, s1)
	if st = statuses(c); st[g[5]] != app.SeatBooked || c.Seats != 4 || c.Booked != 4 || c.Online != 2 {
		t.Fatalf("after one more seat: %v %+v", st, c)
	}
	// Ben takes the class over: the seats not paid are his
	in.StaffID = ptrID(s.staff["Ben"])
	_, err = testApp.SaveClass(ctx, s.branchID, s1, in, s.staff0())
	wantCode(t, err, "SLOT_TAKEN") // his private lesson
	noErr(t, testApp.CancelService(ctx, lesson.ID, "customer", "", s.staff0()))
	_, err = testApp.SaveClass(ctx, s.branchID, s1, in, s.staff0())
	noErr(t, err)
	if o := s.order(t, *rosterSeat(t, s.class(t, s1), g[2]).OrderID); *o.Items[0].Svc.StaffID != s.staff["Ben"] {
		t.Fatalf("the seat stayed with %d", *o.Items[0].Svc.StaffID)
	}

	// an online guest waiting needs an online seat: Ana's class in studio B,
	// 2 seats, 1 online
	s2 := s.schedule(t, "Ana", "B", s.at(3, 10, 0), 2, 1, 1)
	h := phones(t, 3)
	r7, err := s.seat(h[0], s2, false)
	noErr(t, err)
	w8, err := s.seat(h[1], s2, true)
	noErr(t, err)
	if w8.Status != app.SeatWaitlist {
		t.Fatalf("the online seat is taken: %+v", w8)
	}
	m9, err := s.member(h[2], s2, false, false)
	noErr(t, err)
	noErr(t, testApp.StaffCancelSeat(ctx, s.branchID, s2, m9.SeatID, false, "店里调课", s.staff0()))
	c = s.class(t, s2)
	if st = statuses(c); st[h[1]] != app.SeatWaitlist || st[h[2]] != app.SeatCancelled || c.Booked != 1 {
		t.Fatalf("a desk seat freed is no online seat: %v %+v", st, c)
	}
	noErr(t, testApp.StaffCancelSeat(ctx, s.branchID, s2, r7.SeatID, true, "", s.staff0()))
	c = s.class(t, s2)
	if st = statuses(c); st[h[0]] != app.SeatCancelled || st[h[1]] != app.SeatBooked || c.Online != 1 {
		t.Fatalf("the online seat freed: %v %+v", st, c)
	}

	// the store cancels the class: every seat's order is cancelled by the
	// store, the waitlist is told, Ana is free then
	_, err = s.member(h[2], s2, false, false)
	noErr(t, err)
	_, err = s.seat(h[0], s2, true)
	noErr(t, err)
	var seated []int64
	for _, x := range s.class(t, s2).Roster {
		if x.Status == app.SeatBooked {
			seated = append(seated, *x.OrderID)
		}
	}
	noErr(t, testApp.CancelClass(ctx, s.branchID, s2, "老师生病", s.staff0()))
	c = s.class(t, s2)
	if st = statuses(c); !c.Cancelled || c.CancelReason != "老师生病" || c.Booked != 0 || c.Waiting != 0 ||
		st[h[0]] != app.SeatCancelled || st[h[1]] != app.SeatCancelled || st[h[2]] != app.SeatCancelled {
		t.Fatalf("cancelled class: %v %+v", st, c)
	}
	for _, id := range seated {
		o := s.order(t, id)
		checked(t, "class cancelled", o.ID)
		if o.Service.Status != app.SvcCancelled || o.Service.CancelBy != "store" || o.Service.CancelReason != "老师生病" {
			t.Fatalf("seat order of the cancelled class: %+v", o.Service)
		}
	}
	if len(seated) != 2 {
		t.Fatalf("seats before the class was cancelled: %v", seated)
	}
	_, err = s.seat(onePhone(t), s2, false)
	wantCode(t, err, "CLASS_CANCELLED")
	s.book(t, onePhone(t), s.at(3, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.private, StaffID: s.staff["Ana"]})

	// two guests at the last seat at once: one seat, one full
	s3 := s.schedule(t, "Ana", "A", s.at(4, 10, 0), 1, 1, 1)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, p := range phones(t, 2) {
		wg.Add(1)
		go func(i int, p string) {
			defer wg.Done()
			_, errs[i] = s.seat(p, s3, false)
		}(i, p)
	}
	wg.Wait()
	full := 0
	for _, err := range errs {
		var ae *app.Error
		if errors.As(err, &ae) && ae.Code == "CLASS_FULL" {
			full++
		} else {
			noErr(t, err)
		}
	}
	if c = s.class(t, s3); full != 1 || c.Booked != 1 {
		t.Fatalf("the last seat: %v, %+v", errs, c)
	}
}

// A class under way: guests checked in, the ones not there missed 15
// minutes after the start, a miss taken back, the rest paid at the desk.
func TestClassUnderWay(t *testing.T) {
	s := newClassShop(t)
	ctx := context.Background()
	id := s.schedule(t, "Ana", "A", soon(-30*time.Minute), 5, 5, 1)
	_, err := s.seat(onePhone(t), id, false)
	wantCode(t, err, "CLASS_STARTED")
	g := phones(t, 3)
	for _, p := range g {
		_, err := s.member(p, id, false, false)
		noErr(t, err)
	}
	wantCode(t, testApp.CancelClass(ctx, s.branchID, id, "", s.staff0()), "CLASS_STARTED")
	c := s.class(t, id)
	first := rosterSeat(t, c, g[0])
	noErr(t, testApp.ArriveService(ctx, *first.OrderID, s.staff0()))
	checked(t, "checked in", *first.OrderID)
	n, err := testApp.MarkClassNoShows(ctx, s.branchID, id, s.staff0())
	noErr(t, err)
	c = s.class(t, id)
	st := statuses(c)
	if n != 2 || st[g[0]] != app.SeatAttended || st[g[1]] != app.SeatNoShow || st[g[2]] != app.SeatNoShow || c.Attended != 1 {
		t.Fatalf("missed %d: %v %+v", n, st, c)
	}
	late := rosterSeat(t, c, g[1])
	checked(t, "missed", *late.OrderID)
	// they came after all
	noErr(t, testApp.UndoNoShow(ctx, *late.OrderID, s.staff0()))
	noErr(t, testApp.ArriveService(ctx, *late.OrderID, s.staff0()))
	checked(t, "miss taken back", *late.OrderID)
	if st = statuses(s.class(t, id)); st[g[1]] != app.SeatAttended {
		t.Fatalf("taken back: %v", st)
	}
	// nobody has a card: the desk takes the money
	paid, left, err := testApp.ClassCardPay(ctx, s.branchID, id, s.staff0())
	noErr(t, err)
	if paid != 0 || len(left) != 2 {
		t.Fatalf("card pay %d %v", paid, left)
	}
	o := s.pay(t, s.order(t, *first.OrderID))
	if o.Totals.Total != 45000 || o.Totals.TaxAmount != 4821 {
		t.Fatalf("paid %+v", o.Totals)
	}
	checked(t, "paid", o.ID)
}

// The store's cuts: a seat given up within 4 hours of the start is a late
// cancel (the store's rule shown on the guest's order); the waitlist still
// moves up until 2 hours before, then closes.
func TestClassLateAndWaitCut(t *testing.T) {
	s := newClassShop(t)
	ctx := context.Background()
	id := s.schedule(t, "Ana", "A", soon(3*time.Hour), 1, 1, 1)
	g := phones(t, 3)
	r, err := s.seat(g[0], id, false)
	noErr(t, err)
	o := s.order(t, r.Order.OrderID)
	noErr(t, testApp.CustomerOrderView(ctx, o))
	if o.Service.LateFrom == nil || !o.Service.LateFrom.Equal(o.Service.StartsAt.Add(-240*time.Minute)) || o.Service.LateDeduct ||
		!o.Service.ChangeOpen {
		t.Fatalf("the guest's order: %+v", o.Service)
	}
	_, err = s.seat(g[1], id, true)
	noErr(t, err)
	noErr(t, testApp.CancelMySeat(ctx, s.slug, g[0], id))
	c := s.class(t, id)
	st := statuses(c)
	if st[g[0]] != app.SeatLateCancel || st[g[1]] != app.SeatBooked || rosterSeat(t, c, g[0]).Forfeited != 0 {
		t.Fatalf("late cancel: %v %+v", st, c.Roster)
	}
	checked(t, "late cancel", r.Order.OrderID)
	// a waitlist past the cut: closed, and the guests waiting are told
	_, err = s.seat(g[2], id, true)
	noErr(t, err)
	s.rules(t, 200, 240, false)
	_, err = s.seat(onePhone(t), id, true)
	wantCode(t, err, "CLASS_WAIT_CLOSED")
	n, err := testApp.ExpireClassWaits(ctx)
	noErr(t, err)
	if st = statuses(s.class(t, id)); n < 1 || st[g[2]] != app.SeatWaitExpired {
		t.Fatalf("expired %d: %v", n, st)
	}
}

// S53 G9 (docs/SERVICE_DESIGN.md §10.3): a seat of flow yoga 450.00, tax 12%
// included: 450 × 12/112 = 48.214… → 48.21. Paid with the card "瑜伽 10 次"
// 4,000.00 (worth 450.00 a use, the class's price): principal 4,000.00 ÷ 10
// = 400.00 + card discount 50.00, nothing to pay, pay type credit (P5).
// Another guest without a card pays 450.00 at the desk.
func TestPricingSampleS53_ClassPack(t *testing.T) {
	s := newClassShop(t)
	ctx := context.Background()
	plan := s.plan(t, "瑜伽 10 次", s.yoga, 10, 400000)
	_, phone := customer(t)
	p := s.sellPack(t, phone, plan)
	id := s.schedule(t, "Ana", "A", soon(-20*time.Minute), 15, 12, 1)
	other := onePhone(t)
	for _, x := range []string{phone, other} {
		_, err := s.member(x, id, false, false)
		noErr(t, err)
	}
	c := s.class(t, id)
	mine, theirs := rosterSeat(t, c, phone), rosterSeat(t, c, other)
	if mine.Card != "瑜伽 10 次" || mine.CardLeft != 10 || theirs.Card != "" {
		t.Fatalf("roster cards %+v / %+v", mine, theirs)
	}
	for _, x := range []app.Seat{mine, theirs} {
		checked(t, "S53 booked", *x.OrderID)
		noErr(t, testApp.ArriveService(ctx, *x.OrderID, s.staff0()))
		checked(t, "S53 checked in", *x.OrderID)
	}
	paid, left, err := testApp.ClassCardPay(ctx, s.branchID, id, s.staff0())
	noErr(t, err)
	if paid != 1 || !slices.Equal(left, []string{"会员"}) {
		t.Fatalf("card pay %d %v", paid, left)
	}
	o := s.order(t, *mine.OrderID)
	checked(t, "S53 paid with the card", o.ID)
	if o.Totals.Total != 45000 || o.Totals.TaxAmount != 4821 || o.PackPaid != 45000 || o.PackPrincipalPaid != 40000 ||
		o.PackDiscountPaid != 5000 || o.Due != 0 || o.PayType != "credit" || o.PaymentStatus != "paid" || o.Service.Status != app.SvcDone {
		t.Fatalf("S53 card: total %d tax %d, card %d (%d + %d), due %d, %s %s %s", o.Totals.Total, o.Totals.TaxAmount, o.PackPaid,
			o.PackPrincipalPaid, o.PackDiscountPaid, o.Due, o.PayType, o.PaymentStatus, o.Service.Status)
	}
	if x := s.pack(t, p.ID); x.PrincipalLeft != 360000 || x.UsesLeft != 9 {
		t.Fatalf("card after a class %+v", x)
	}
	o = s.pay(t, s.order(t, *theirs.OrderID))
	checked(t, "S53 paid at the desk", o.ID)
	if o.Totals.Total != 45000 || o.Totals.TaxAmount != 4821 || o.PackPaid != 0 || o.PayType != "cash" {
		t.Fatalf("S53 cash %+v %d %s", o.Totals, o.PackPaid, o.PayType)
	}
	wantBooks(t, "S53", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -400000, "store_pack_sales": 45000,
		"store_pack_discount": -5000})
	walletClean(t)
}

// B-S20 W25 (BALANCE_CHECK.md §4): the store takes a use of the card for a
// late cancel and a missed class (class_deduct on). The card "瑜伽 3 次"
// 1,000.00, flow yoga 450.00.
//
//	late cancel: 1,000.00 ÷ 3 = 333.333… up → 333.34 to the store's card
//	forfeits; the card 666.66, 2 uses
//	missed: 666.66 ÷ 2 = 333.33; the card 333.33, 1 use; forfeits 666.67
//	the miss taken back: 333.33 back; the card 666.66, 2 uses; forfeits 333.34
//	the class: 666.66 ÷ 2 = 333.33 + discount 116.67 = 450.00; the card
//	333.33, 1 use
//	given back for the customer's reasons: 1,000.00 − 450.00 (a class at its
//	price) − 333.34 (the use taken) = 216.66 paid, 333.33 − 216.66 =
//	116.67 kept back
//
// The store's books: card money in −1,000.00, forfeits 333.34, sales 450.00,
// card discount −116.67, paid out 216.66, kept back 116.67 (they sum to 0).
func TestBalanceSampleClassForfeit(t *testing.T) {
	s := newClassShop(t)
	ctx := context.Background()
	s.rules(t, 120, 240, true)
	plan := s.plan(t, "瑜伽 3 次", s.yoga, 3, 100000)
	_, phone := customer(t)
	p := s.sellPack(t, phone, plan)
	books := map[string]int64{"store_pack_in": -100000}
	wantBooks(t, "B-S20 sold", storeBooks(t, s.branchID), books)

	// given up 3 hours before (the cut is 4): late, a use taken
	late := s.schedule(t, "Ana", "A", soon(3*time.Hour), 15, 12, 1)
	r, err := s.seat(phone, late, false)
	noErr(t, err)
	o := s.order(t, r.Order.OrderID)
	noErr(t, testApp.CustomerOrderView(ctx, o))
	if !o.Service.LateDeduct {
		t.Fatalf("the guest is not told a late cancel takes a use: %+v", o.Service)
	}
	noErr(t, testApp.CancelMySeat(ctx, s.slug, phone, late))
	checked(t, "B-S20 late cancel", o.ID)
	if x := s.pack(t, p.ID); x.PrincipalLeft != 66666 || x.UsesLeft != 2 {
		t.Fatalf("after the late cancel %+v", x)
	}
	if seat := rosterSeat(t, s.class(t, late), phone); seat.Status != app.SeatLateCancel || seat.Forfeited != 33334 {
		t.Fatalf("late seat %+v", seat)
	}
	books["store_pack_forfeit"] = 33334
	wantBooks(t, "B-S20 late cancel", storeBooks(t, s.branchID), books)
	walletClean(t)
	// given up in time, or by the store: nothing taken
	early := s.schedule(t, "Ana", "A", s.at(3, 10, 0), 15, 12, 1)
	_, err = s.seat(phone, early, false)
	noErr(t, err)
	noErr(t, testApp.CancelMySeat(ctx, s.slug, phone, early))
	r, err = s.seat(phone, early, false)
	noErr(t, err)
	noErr(t, testApp.CancelClass(ctx, s.branchID, early, "停电", s.staff0()))
	if x := s.pack(t, p.ID); x.PrincipalLeft != 66666 || x.UsesLeft != 2 {
		t.Fatalf("taken for an early cancel %+v", x)
	}
	wantBooks(t, "B-S20 in time", storeBooks(t, s.branchID), books)

	// missed: a use taken; taken back: the use back
	now := s.schedule(t, "Ana", "A", soon(-30*time.Minute), 15, 12, 1)
	_, err = s.member(phone, now, false, false)
	noErr(t, err)
	n, err := testApp.MarkClassNoShows(ctx, s.branchID, now, s.staff0())
	noErr(t, err)
	seat := rosterSeat(t, s.class(t, now), phone)
	if n != 1 || seat.Status != app.SeatNoShow || seat.Forfeited != 33333 {
		t.Fatalf("missed %d %+v", n, seat)
	}
	if x := s.pack(t, p.ID); x.PrincipalLeft != 33333 || x.UsesLeft != 1 {
		t.Fatalf("after the miss %+v", x)
	}
	books["store_pack_forfeit"] = 66667
	wantBooks(t, "B-S20 missed", storeBooks(t, s.branchID), books)
	walletClean(t)
	noErr(t, testApp.UndoNoShow(ctx, *seat.OrderID, s.staff0()))
	if x := s.pack(t, p.ID); x.PrincipalLeft != 66666 || x.UsesLeft != 2 || x.Status != "active" {
		t.Fatalf("after the miss taken back %+v", x)
	}
	books["store_pack_forfeit"] = 33334
	wantBooks(t, "B-S20 miss taken back", storeBooks(t, s.branchID), books)
	walletClean(t)

	// they came: the card pays the class
	noErr(t, testApp.ArriveService(ctx, *seat.OrderID, s.staff0()))
	paid, _, err := testApp.ClassCardPay(ctx, s.branchID, now, s.staff0())
	noErr(t, err)
	o = s.order(t, *seat.OrderID)
	checked(t, "B-S20 paid with the card", o.ID)
	if paid != 1 || o.PackPaid != 45000 || o.PackPrincipalPaid != 33333 || o.PackDiscountPaid != 11667 || o.Due != 0 {
		t.Fatalf("B-S20 class: card %d (%d + %d), due %d", o.PackPaid, o.PackPrincipalPaid, o.PackDiscountPaid, o.Due)
	}
	if x := s.pack(t, p.ID); x.PrincipalLeft != 33333 || x.UsesLeft != 1 {
		t.Fatalf("after the class %+v", x)
	}
	books["store_pack_sales"], books["store_pack_discount"] = 45000, -11667
	wantBooks(t, "B-S20 class", storeBooks(t, s.branchID), books)
	walletClean(t)

	// the day's reconciliation shows the uses taken and given back
	r2, err := testApp.Reconciliation(ctx, s.branchID, nil, storeDay(s.svcShop), storeDay(s.svcShop))
	noErr(t, err)
	if r2.Packs.Forfeits != 2 || r2.Packs.ForfeitAmount != 66667 || r2.Packs.Unforfeits != 1 || r2.Packs.UnforfeitAmt != 33333 {
		t.Fatalf("reconciliation %+v", r2.Packs)
	}

	// given back: the use taken counts as used
	q, err := testApp.QuotePackRefund(ctx, s.branchID, p.ID, "customer")
	noErr(t, err)
	if q.Principal != 33333 || q.Used != 78334 || q.Paid != 21666 || q.Kept != 11667 {
		t.Fatalf("quote %+v", q)
	}
	_, err = testApp.RefundPack(ctx, s.branchID, p.ID, app.PackRefundInput{Reason: "customer", PayType: "cash", Note: "搬家",
		IdemKey: uniq("pr")},
		ownerOf(t, s.branchID))
	noErr(t, err)
	books["store_pack_cashout"], books["store_pack_clawback"] = 21666, 11667
	wantBooks(t, "B-S20 given back", storeBooks(t, s.branchID), books)
	walletClean(t)
}

// W25 catches a use taken that the books do not match, and a use taken
// on a seat that was neither given up late nor missed.
func TestClassForfeitCheckCatchesTampering(t *testing.T) {
	s := newClassShop(t)
	ctx := context.Background()
	s.rules(t, 120, 240, true)
	_, phone := customer(t)
	s.sellPack(t, phone, s.plan(t, "瑜伽 3 次", s.yoga, 3, 100000))
	id := s.schedule(t, "Ana", "A", soon(time.Hour), 15, 12, 1)
	r, err := s.seat(phone, id, false)
	noErr(t, err)
	noErr(t, testApp.CancelMySeat(ctx, s.slug, phone, id))
	walletClean(t)
	var fid int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM pack_forfeits WHERE seat_id=$1`, r.SeatID).Scan(&fid))
	caught := func(sql, undo string, args ...any) {
		t.Helper()
		_, err := testApp.DB.Exec(ctx, sql, args...)
		noErr(t, err)
		bad, err := testApp.CheckWallet(ctx)
		noErr(t, err)
		_, err = testApp.DB.Exec(ctx, undo, args...)
		noErr(t, err)
		if !slices.ContainsFunc(bad, func(b string) bool { return strings.HasPrefix(b, "W25") }) {
			t.Fatalf("W25 not caught after %s: %v", sql, bad)
		}
	}
	caught(`UPDATE pack_forfeits SET principal = principal + 1 WHERE id=$1`, `UPDATE pack_forfeits SET principal = principal - 1 WHERE id=$1`, fid)
	caught(`UPDATE class_seats SET status = 'cancelled' WHERE id=$1`, `UPDATE class_seats SET status = 'late_cancel' WHERE id=$1`, r.SeatID)
	walletClean(t)
}

func ptrTime(t time.Time) *time.Time { return &t }

func ptrID(id int64) *int64 { return &id }

// A seat is a booking (docs/SECURITY_REVIEW_NEW_MODULES.md R8): one number
// holds as many bookings ahead as the store takes (3 by default, a place on
// a waitlist too), and a guest who often missed asks the store, who books
// them.
func TestClassSeatsKeepBookingRules(t *testing.T) {
	s := newClassShop(t)
	first := s.schedule(t, "Ana", "A", s.at(2, 10, 0), 5, 5, 4)
	week, err := testApp.ClassWeekOf(context.Background(), s.branchID, s.day(2).Format("2006-01-02"), 28)
	noErr(t, err)
	if len(week.Sessions) != 4 || week.Sessions[0].ID != first {
		t.Fatalf("timetable %+v", week.Sessions)
	}
	phone := onePhone(t)
	var orders []int64
	for i, c := range week.Sessions {
		out, err := s.seat(phone, c.ID, false)
		if i < 3 {
			noErr(t, err)
			orders = append(orders, out.Order.OrderID)
			continue
		}
		wantCode(t, err, "TOO_MANY_BOOKINGS")
	}
	// missed twice: no more seats online, the desk books them
	_, err = testApp.DB.Exec(context.Background(), `UPDATE orders SET service_status='no_show', acceptance_status='cancelled', no_show_at=now() WHERE id = ANY($1)`,
		orders[:2])
	noErr(t, err)
	_, err = s.seat(phone, week.Sessions[3].ID, false)
	wantCode(t, err, "CLASS_ASK_STORE")
	_, err = s.member(phone, week.Sessions[3].ID, false, false)
	noErr(t, err)
}
