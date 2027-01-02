package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// "最早可约" on a store's page (docs/SERVICE_STORE_STYLE_DESIGN.md FD3, FD7):
// each day's first time is the booking page's first for the store's
// shortest service, each person's theirs for the shortest they do; nothing
// of its own rules.
func TestBookingSoon(t *testing.T) {
	ctx := context.Background()
	s := newHairShop(t)
	// a new App each time: an answer is kept for a minute
	soon := func() *app.BookingSoon {
		t.Helper()
		out, err := seoApp(t).BookingSoon(ctx, s.slug)
		noErr(t, err)
		return out
	}
	slots := func(item, staff int64) []app.SlotDay {
		t.Helper()
		days, err := testApp.BookingSlots(ctx, s.slug, app.SlotsInput{From: s.day(0).Format("2006-01-02"), Days: 7,
			Lines: []app.ServiceLineInput{{Guest: 1, ItemID: item, StaffID: staff}}})
		noErr(t, err)
		return days.Days
	}
	same := func(name string, got *app.BookingSoon, item int64) {
		t.Helper()
		want := slots(item, 0)
		if got.ItemID != item || len(got.Days) != len(want) {
			t.Fatalf("%s: item %d, %d days, want %d, %d", name, got.ItemID, len(got.Days), item, len(want))
		}
		for i, d := range want {
			first := ""
			if len(d.Times) > 0 {
				first = d.Times[0]
			}
			if g := got.Days[i]; g.Day != d.Day || g.First != first || g.Full != d.Full {
				t.Fatalf("%s: day %d is %+v, the booking page says %q full %v", name, i, g, first, d.Full)
			}
		}
	}
	next := func(got *app.BookingSoon, who string) string {
		t.Helper()
		for _, x := range got.Staff {
			if x.ID == s.staff[who] {
				return x.Next
			}
		}
		t.Fatalf("%s is not in %+v", who, got.Staff)
		return ""
	}

	// the shortest is 头皮护理 (30 min), not the first on the page
	got := soon()
	same("open", got, s.scalp)
	if got.Days[1].First != "00:00" { // open all day, tomorrow from midnight
		t.Fatalf("tomorrow from %q", got.Days[1].First)
	}

	// Ken off today, in from 10:00 tomorrow; Mia off both days
	tomorrow := s.day(1).Format("2006-01-02")
	off, morning := []app.Span{}, []app.Span{{600, 720}}
	for _, d := range []struct {
		who, day string
		hours    *[]app.Span
	}{{"Ken", s.day(0).Format("2006-01-02"), &off}, {"Ken", tomorrow, &morning}, {"Mia", s.day(0).Format("2006-01-02"), &off}, {"Mia", tomorrow, &off}} {
		noErr(t, testApp.SetStaffDay(ctx, s.branchID, s.staff[d.who], d.day, d.hours, "", s.staff0()))
	}
	got = soon()
	same("days off", got, s.scalp)
	if got.Days[0].First != "" || !got.Days[0].Full || got.Days[1].First != "10:00" {
		t.Fatalf("days off: %+v", got.Days[:2])
	}
	if n := next(got, "Ken"); n != tomorrow+" 10:00" {
		t.Fatalf("Ken from %q", n)
	}
	if n := next(got, "Mia"); n != s.day(2).Format("2006-01-02")+" 00:00" {
		t.Fatalf("Mia from %q", n)
	}

	// booked: 10:00–10:30 is gone, steps of the store's (15 min by default)
	_, phone := customer(t)
	s.book(t, phone, s.at(1, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.scalp, StaffID: s.staff["Ken"]})
	got = soon()
	same("booked", got, s.scalp)
	if n := next(got, "Ken"); n != tomorrow+" 10:30" {
		t.Fatalf("Ken after a booking from %q", n)
	}

	// kept for a minute: the same App still says what it read
	a := seoApp(t)
	before, err := a.BookingSoon(ctx, s.slug)
	noErr(t, err)
	s.service(t, s.scalp, app.ItemInput{Name: "头皮护理", Price: 28000, Service: &app.ServiceSpec{DurDo: 30, StaffNeed: 1}})
	if again, err := a.BookingSoon(ctx, s.slug); err != nil || again.ItemID != before.ItemID {
		t.Fatalf("not kept: %+v %v", again, err)
	}
	// no longer booked online: the cut (45 min) is the shortest then
	same("not online", soon(), s.cut)

	// one only Mia does: Ken's own shortest is asked of him
	s.cutIn.Service.StaffIDs = []int64{s.staff["Mia"]}
	s.service(t, s.cut, s.cutIn)
	got = soon()
	same("Mia's cut", got, s.cut)
	first := ""
	for _, d := range slots(s.colour, s.staff["Ken"]) {
		if len(d.Times) > 0 {
			first = d.Day + " " + d.Times[0]
			break
		}
	}
	if n := next(got, "Ken"); n == "" || n != first {
		t.Fatalf("Ken's colour from %q, want %q", n, first)
	}

	// a store that takes no bookings has none
	_, err = testApp.BookingSoon(ctx, newStore(t, true).slug)
	wantCode(t, err, "NOT_FOUND")
}

// The store page's tags of its offers (FD2): the booking answer names those
// for bookings that run now, and no other; what one takes off stays the
// server's sum at the booking.
func TestStoreBookingOffers(t *testing.T) {
	ctx := context.Background()
	s := newHairShop(t)
	offers := func() []int64 {
		t.Helper()
		b, err := testApp.StoreBookingInfo(ctx, s.slug, "zh")
		noErr(t, err)
		ids := []int64{}
		for _, p := range b.Promotions {
			ids = append(ids, p.ID)
		}
		return ids
	}
	if got := offers(); len(got) != 0 {
		t.Fatalf("no offers yet: %v", got)
	}
	s.promo(t, app.PromotionInput{Name: "满500减50", Kind: "amount_off", Threshold: 50000, Value: 5000})
	svc := s.promo(t, app.PromotionInput{Scope: "service", Name: "满1500减150", Kind: "amount_off", Threshold: 150000, Value: 15000})
	if got := offers(); len(got) != 1 || got[0] != svc {
		t.Fatalf("offers %v, want the one for bookings, %d", got, svc)
	}
	noErr(t, testApp.SetPromotionStatus(ctx, s.branchID, svc, "paused", s.store.staff))
	if got := offers(); len(got) != 0 {
		t.Fatalf("a paused offer is still named: %v", got)
	}
}

// The booking page's people each say when they are free first
// (docs/SERVICE_STORE_STYLE_DESIGN.md FD12): the same first time the page
// shows once they are picked, for the services picked and what the other
// guests asked for.
func TestBookingPeople(t *testing.T) {
	ctx := context.Background()
	s := newHairShop(t)
	tomorrow := s.day(1).Format("2006-01-02")
	ask := func(people bool, lines ...app.ServiceLineInput) *app.Slots {
		t.Helper()
		out, err := testApp.BookingSlots(ctx, s.slug, app.SlotsInput{From: tomorrow, Days: 3, People: people, Lines: lines})
		noErr(t, err)
		return out
	}
	first := func(lines ...app.ServiceLineInput) string {
		for _, d := range ask(false, lines...).Days {
			if len(d.Times) > 0 {
				return d.Day + " " + d.Times[0]
			}
		}
		return ""
	}
	// Ken in from 10:00 to 12:00 tomorrow, Mia off: back the day after
	off, morning := []app.Span{}, []app.Span{{600, 720}}
	noErr(t, testApp.SetStaffDay(ctx, s.branchID, s.staff["Ken"], tomorrow, &morning, "", s.staff0()))
	noErr(t, testApp.SetStaffDay(ctx, s.branchID, s.staff["Mia"], tomorrow, &off, "", s.staff0()))

	ken, mia := s.staff["Ken"], s.staff["Mia"]
	cut := app.ServiceLineInput{Guest: 1, ItemID: s.cut}
	by := func(l app.ServiceLineInput, id int64) app.ServiceLineInput { l.StaffID = id; return l }
	if out := ask(false, cut); out.People != nil {
		t.Fatalf("nobody asked who is free: %+v", out.People)
	}
	check := func(name string, got []app.PersonSlot, want ...app.PersonSlot) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %+v, want %+v", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: %+v, want %+v", name, got[i], want[i])
			}
		}
	}
	later := s.day(2).Format("2006-01-02") + " 00:00"
	// whoever is picked now, the answer is the same
	for _, id := range []int64{0, mia} {
		check("the cut", ask(true, by(cut, id)).People, app.PersonSlot{Guest: 1, ID: 0, Next: tomorrow + " 10:00"},
			app.PersonSlot{Guest: 1, ID: ken, Next: tomorrow + " 10:00"}, app.PersonSlot{Guest: 1, ID: mia, Next: later})
	}
	if f := first(by(cut, mia)); f != later {
		t.Fatalf("the page says Mia from %q", f)
	}

	// two guests at once take both of them, from the day Mia is back; one
	// cannot have who the other asked for, and "anyone" leaves them alone
	two := app.ServiceLineInput{Guest: 2, ItemID: s.cut, StaffID: ken}
	check("two guests", ask(true, cut, two).People,
		app.PersonSlot{Guest: 1, ID: 0, Next: later}, app.PersonSlot{Guest: 1, ID: ken}, app.PersonSlot{Guest: 1, ID: mia, Next: later},
		app.PersonSlot{Guest: 2, ID: 0, Next: later}, app.PersonSlot{Guest: 2, ID: ken, Next: later}, app.PersonSlot{Guest: 2, ID: mia, Next: later})

	// one who does only one of the two services: theirs is theirs, anyone does the other
	s.cutIn.Service.StaffIDs = []int64{mia}
	s.service(t, s.cut, s.cutIn)
	scalp := app.ServiceLineInput{Guest: 1, ItemID: s.scalp}
	check("the cut is Mia's", ask(true, cut, scalp).People, app.PersonSlot{Guest: 1, ID: 0, Next: first(cut, scalp)},
		app.PersonSlot{Guest: 1, ID: ken, Next: first(cut, by(scalp, ken))}, app.PersonSlot{Guest: 1, ID: mia, Next: first(by(cut, mia), by(scalp, mia))})
}
