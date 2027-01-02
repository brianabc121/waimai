package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The second batch of services (docs/SERVICE_DESIGN.md §5.7–§5.8, §9;
// docs/BOOKING_DESIGN.md §9–§10, §13): numbers for a service, the rotation
// and the board, "I'm here", the cards, the records, stars for the person,
// the marketplace's "到店服务" and licences.

func deskWait(t *testing.T, d *app.ServiceDesk, kind string, id int64) *app.DeskWait {
	t.Helper()
	for i := range d.Waiting {
		w := &d.Waiting[i]
		if w.Kind == kind && ((kind == "ticket" && w.TicketID == id) || (kind == "order" && w.LineID == id)) {
			return w
		}
	}
	t.Fatalf("the board has no waiting %s %d: %+v", kind, id, d.Waiting)
	return nil
}

func deskStaff(t *testing.T, d *app.ServiceDesk, id int64) *app.DeskStaff {
	t.Helper()
	for i := range d.Staff {
		if d.Staff[i].ID == id {
			return &d.Staff[i]
		}
	}
	t.Fatalf("the board has no person %d", id)
	return nil
}

// serviceQueue turns numbers for services on, with a rotation rule.
func (s *svcShop) serviceQueue(t *testing.T, rotation string) {
	t.Helper()
	ctx := context.Background()
	qs, err := testApp.QueueSettings(ctx, s.branchID)
	noErr(t, err)
	qs.Service = true
	_, err = testApp.SaveQueueSettings(ctx, s.branchID, qs, s.staff0())
	noErr(t, err)
	set, err := testApp.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.Rotation = rotation
	noErr(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
}

// S45 R-S1: numbers taken at the door of the sample spa (tax 12% included,
// the fee for asking someone 50.00, "1,000 off 100").
//
// (a) A001, full body 60 minutes, anyone: the rotation gives Lily (senior
// therapist). The store gave her, the guest did not ask: the base price,
// no level, no fee for asking (BK2, G2) → 600.00, tax 600.00 × 12/112 =
// 64.285… → 64.29.
//
// (b) A002, two people: the first asks for Mei (技师, no level price) by
// name → 600.00 + 50.00 = 650.00; the second anyone (Tom) 600.00 = 1,250.00
// ≥ 1,000 → − 100.00 split 650 : 600 = 52.00 / 48.00, nets 598.00 / 552.00
// = 1,150.00; tax 1,150.00 × 12/112 = 123.214… → 123.21, split by the nets
// 64.069… / 59.140… → 123.20, the first's fraction is larger: 64.07 / 59.14.
func TestPricingSampleS45_RotationAndNumbers(t *testing.T) {
	s := newMassageShop(t)
	s.inDaytime(t)
	ctx := context.Background()
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减100", Kind: "amount_off", Threshold: 100000, Value: 10000})
	s.serviceQueue(t, app.RotFreeLongest)

	// (a) anyone: the board suggests someone of the rotation
	a1, err := testApp.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 1, Source: "staff", ItemID: s.body}, s.staff0())
	noErr(t, err)
	if !strings.HasPrefix(a1.Number, "A") || a1.Service == "" {
		t.Fatalf("a number for a service: %+v", a1)
	}
	d, err := testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	w := deskWait(t, d, "ticket", a1.ID)
	if w.Suggest == nil || !w.Suggest.Rotation || w.Suggest.StaffID == 0 || w.Status != "waiting" {
		t.Fatalf("R-S1 suggestion %+v / %+v", w, w.Suggest)
	}
	oa, err := testApp.DeskStart(ctx, s.branchID, app.DeskStartInput{TicketID: a1.ID, StaffID: s.staff["Lily"],
		ResourceID: s.rooms["大厅1"]}, s.staff0())
	noErr(t, err)
	o := s.order(t, oa)
	checked(t, "R-S1(a) started from the number", oa)
	body := lineFor(t, o, s.body, 1)
	if body.UnitPrice != 60000 || !slices.Equal(optionNames(body), []string{"60 分钟+0"}) || body.Svc.StaffChosen || *body.Svc.StaffID != s.staff["Lily"] ||
		body.Svc.Status != app.LineInService || o.Service.Status != app.SvcInService {
		t.Fatalf("R-S1(a) line %d %v %+v / %s", body.UnitPrice, optionNames(body), body.Svc, o.Service.Status)
	}
	if o.Totals.Total != 60000 || o.Totals.TaxAmount != 6429 || o.Totals.Discount != 0 {
		t.Fatalf("R-S1(a) totals %+v", o.Totals)
	}
	// the number is done and points at the order; starting it again is the same order
	again, err := testApp.DeskStart(ctx, s.branchID, app.DeskStartInput{TicketID: a1.ID, StaffID: s.staff["Lily"]}, s.staff0())
	noErr(t, err)
	if again != oa {
		t.Fatalf("starting a number twice made order %d, then %d", oa, again)
	}

	// (b) two people, the first asks for Mei by name
	a2, err := testApp.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 2, Source: "staff", ItemID: s.body,
		StaffID: s.staff["Mei"]}, s.staff0())
	noErr(t, err)
	d, err = testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	w = deskWait(t, d, "ticket", a2.ID)
	if !w.Chosen || w.StaffID == nil || *w.StaffID != s.staff["Mei"] || w.People != 2 {
		t.Fatalf("R-S1(b) waiting %+v", w)
	}
	ob, err := testApp.DeskStart(ctx, s.branchID, app.DeskStartInput{TicketID: a2.ID}, s.staff0())
	noErr(t, err)
	o = s.order(t, ob)
	checked(t, "R-S1(b) started from the number", ob)
	mei, tom := lineFor(t, o, s.body, 1), lineFor(t, o, s.body, 2)
	if mei.UnitPrice != 65000 || !slices.Equal(optionNames(mei), []string{"60 分钟+0", "点钟+5000"}) || !mei.Svc.StaffChosen ||
		*mei.Svc.StaffID != s.staff["Mei"] {
		t.Fatalf("R-S1(b) Mei %d %v %+v", mei.UnitPrice, optionNames(mei), mei.Svc)
	}
	if tom.UnitPrice != 60000 || !slices.Equal(optionNames(tom), []string{"60 分钟+0"}) || tom.Svc.StaffChosen || tom.Svc.StaffID == nil || *tom.Svc.StaffID != s.staff["Tom"] {
		t.Fatalf("R-S1(b) friend %d %v %+v", tom.UnitPrice, optionNames(tom), tom.Svc)
	}
	if o.Totals.Subtotal != 125000 || o.Totals.Discount != 10000 || o.Totals.Total != 115000 || o.Totals.TaxAmount != 12321 ||
		mei.DiscountShare != 5200 || tom.DiscountShare != 4800 || mei.TaxShare != 6407 || tom.TaxShare != 5914 {
		t.Fatalf("R-S1(b) totals %+v; Mei %d/%d friend %d/%d", o.Totals, mei.DiscountShare, mei.TaxShare, tom.DiscountShare, tom.TaxShare)
	}
	// Tom's second guest is started by hand; both are paid
	noErr(t, testApp.LineAction(ctx, ob, tom.ID, "start", 0, s.staff0()))
	checked(t, "R-S1(b) friend started", ob)
	s.pay(t, s.order(t, oa))
	checked(t, "R-S1(a) paid", oa)
	s.pay(t, s.order(t, ob))
	checked(t, "R-S1(b) paid", ob)

	// the board counts: Lily one of the rotation, Mei one asked for (点钟不占轮), Tom one of the rotation
	d, err = testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	lily, meiS, tomS := deskStaff(t, d, s.staff["Lily"]), deskStaff(t, d, s.staff["Mei"]), deskStaff(t, d, s.staff["Tom"])
	if lily.Any != 1 || lily.Chosen != 0 || meiS.Any != 0 || meiS.Chosen != 1 || tomS.Any != 1 {
		t.Fatalf("counts Lily %d/%d Mei %d/%d Tom %d/%d", lily.Any, lily.Chosen, meiS.Any, meiS.Chosen, tomS.Any, tomS.Chosen)
	}
}

// The rotation's three rules and a skip with its reason (§5.7).
func TestDeskRotationAndSkips(t *testing.T) {
	s := newMassageShop(t)
	s.inDaytime(t)
	ctx := context.Background()
	s.serviceQueue(t, app.RotFewestAny)
	// "加钟" is for staff to add: the guest's number page does not offer it
	more := s.service(t, 0, app.ItemInput{Name: "加钟 30 分钟", Price: 25000, Service: &app.ServiceSpec{DurDo: 30, StaffNeed: 1}})
	// the queue is for services alone: the guest's page offers no tables
	pub, err := testApp.PublicQueue(ctx, s.slug)
	noErr(t, err)
	if len(pub.Groups) != 0 || pub.Service == nil || pub.Service.StaffWord == "" || pub.Service.StaffWordEn == "" ||
		slices.ContainsFunc(pub.Service.Items, func(it app.DeskItem) bool { return it.ID == more }) ||
		!slices.ContainsFunc(pub.Service.Items, func(it app.DeskItem) bool { return it.ID == s.foot }) {
		t.Fatalf("the guest's page of a spa: %+v %+v", pub.Groups, pub.Service)
	}
	_, err = testApp.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 1, Source: "qr", ItemID: more}, app.Actor{Type: "customer"})
	wantCode(t, err, "ITEM_UNAVAILABLE")
	// Mei takes a guest of the rotation and is done with them: she is free
	// again, with one guest nobody asked for
	out, err := testApp.StaffBook(ctx, s.branchID, uniq("walk"), app.BookingInput{WalkIn: true, CustomerName: "散客",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.foot, StaffID: s.staff["Mei"], ByStore: true}}}, s.staff0())
	noErr(t, err)
	o := s.order(t, out.OrderID)
	foot := lineFor(t, o, s.foot, 1)
	if foot.Svc.StaffChosen || foot.UnitPrice != 40000 {
		t.Fatalf("given by the rotation: %d %+v", foot.UnitPrice, foot.Svc)
	}
	checked(t, "rotation walk-in", out.OrderID)
	noErr(t, testApp.LineAction(ctx, out.OrderID, foot.ID, "start", 0, s.staff0()))
	noErr(t, testApp.LineAction(ctx, out.OrderID, foot.ID, "finish", 0, s.staff0()))
	checked(t, "rotation walk-in done", out.OrderID)

	turn := func(d *app.ServiceDesk) []string {
		var names []string
		for _, st := range d.Staff {
			if st.Turn > 0 {
				for len(names) < st.Turn {
					names = append(names, "")
				}
				names[st.Turn-1] = st.Name
			}
		}
		return names
	}
	d, err := testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	// fewest of the rotation first: Lily and Tom have none, Mei one
	if got := turn(d); len(got) != 3 || got[2] != "Mei" {
		t.Fatalf("fewest_any: %v", got)
	}
	tk, err := testApp.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 1, Source: "staff", ItemID: s.foot, Gender: "f"}, s.staff0())
	noErr(t, err)
	d, err = testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	// a woman for anyone: Lily (Tom is a man); skipped with a reason, the board offers Mei
	w := deskWait(t, d, "ticket", tk.ID)
	if w.Suggest == nil || w.Suggest.StaffID != s.staff["Lily"] {
		t.Fatalf("women only, Lily first: %+v", w.Suggest)
	}
	wantCode(t, testApp.DeskSkip(ctx, s.branchID, app.DeskSkipInput{StaffID: s.staff["Lily"], TicketID: tk.ID}, s.staff0()), "VALIDATION")
	noErr(t, testApp.DeskSkip(ctx, s.branchID, app.DeskSkipInput{StaffID: s.staff["Lily"], TicketID: tk.ID, Reason: "顾客上次说力度太重"}, s.staff0()))
	d, err = testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	w = deskWait(t, d, "ticket", tk.ID)
	if w.Suggest == nil || w.Suggest.StaffID != s.staff["Mei"] {
		t.Fatalf("after skipping Lily: %+v", w.Suggest)
	}
	skips, err := testApp.DeskSkips(ctx, s.branchID, time.Now().In(s.loc).Format("2006-01"))
	noErr(t, err)
	found := false
	for _, sk := range skips {
		found = found || (sk.StaffID == s.staff["Lily"] && sk.Count == 1)
	}
	if !found {
		t.Fatalf("this month's skips %+v", skips)
	}
	// a break keeps Mei out of the suggestion
	noErr(t, testApp.DeskBreak(ctx, s.branchID, s.staff["Mei"], 30, "", s.staff0()))
	d, err = testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	if st := deskStaff(t, d, s.staff["Mei"]); st.State != "break" {
		t.Fatalf("Mei on a break: %s", st.State)
	}

	// fixed order: the people in their order, after whoever started last
	set, err := testApp.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.Rotation = app.RotFixed
	noErr(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	d, err = testApp.ServiceDeskOf(ctx, s.branchID, "zh")
	noErr(t, err)
	if d.Rotation != app.RotFixed || len(turn(d)) == 0 {
		t.Fatalf("fixed: %s %v", d.Rotation, turn(d))
	}
	set.Settings.Rotation = "nonsense"
	wantCode(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()), "VALIDATION")
}

// "I'm here" from the door's code (BOOKING_DESIGN §9.4): the guest's own
// booking today, checked in as the desk does.
func TestCustomerArrive(t *testing.T) {
	s := newHairShop(t)
	s.inDaytime(t)
	ctx := context.Background()
	cid, phone := customer(t)
	o := s.book(t, phone, time.Now().Add(time.Hour).Truncate(15*time.Minute).Add(15*time.Minute), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	checked(t, "arrive booked", o.ID)
	list, err := testApp.MyBookingsToday(ctx, s.slug, cid)
	noErr(t, err)
	if len(list) != 1 || list[0].OrderID != o.ID || list[0].Status != app.SvcBooked {
		t.Fatalf("today's bookings %+v", list)
	}
	other, _ := customer(t)
	wantCode(t, testApp.CustomerArrive(ctx, s.slug, other, o.ID), "NOT_FOUND")
	noErr(t, testApp.CustomerArrive(ctx, s.slug, cid, o.ID))
	checked(t, "arrive checked in by the guest", o.ID)
	o = s.order(t, o.ID)
	if o.Service.Status != app.SvcArrived || o.Service.CheckedInAt == nil {
		t.Fatalf("checked in: %+v", o.Service)
	}
	noErr(t, testApp.CustomerArrive(ctx, s.slug, cid, o.ID)) // twice is fine
}

// Cards about the pet, a vaccine that ran out, and the store refusing it (§5.8).
func TestProfileCardsAndExpiry(t *testing.T) {
	s := newSvcShop(t)
	ctx := context.Background()
	noErr(t, testApp.SetServiceIndustry(ctx, s.branchID, "pet"))
	s.person(t, "Ann", "", "f")
	bath := s.service(t, 0, app.ItemInput{Name: "洗澡", Price: 50000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1, OnlineBookable: true}})
	forms, err := testApp.ProfileForms(ctx, s.branchID)
	noErr(t, err)
	var pet *app.ProfileForm
	for i := range forms {
		if forms[i].Subject == "pet" {
			pet = &forms[i]
		}
	}
	if pet == nil || !pet.On || pet.Version != 1 {
		t.Fatalf("the pet form of the industry: %+v", forms)
	}
	cid, phone := customer(t)
	o := s.book(t, phone, s.at(1, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: bath, CardName: "豆豆"})
	checked(t, "card booked", o.ID)
	mine, err := testApp.MyStoreCards(ctx, s.slug, cid)
	noErr(t, err)
	if len(mine.Cards) != 1 || mine.Cards[0].Name != "豆豆" || mine.Cards[0].Subject != "pet" {
		t.Fatalf("a card with only a name: %+v", mine.Cards)
	}
	card := mine.Cards[0].ID
	oc, err := testApp.StaffOrderCards(ctx, o.ID)
	noErr(t, err)
	if len(oc.Lines) != 1 || oc.Lines[0].CardID == nil || *oc.Lines[0].CardID != card {
		t.Fatalf("the line is for 豆豆: %+v", oc.Lines)
	}
	yesterday := time.Now().In(s.loc).AddDate(0, 0, -1).Format("2006-01-02")
	// without the consent the store wrote, the guest cannot save it
	_, err = testApp.SaveMyCard(ctx, s.slug, cid, card, app.CardInput{Subject: "pet", Name: "豆豆",
		Answers: map[string]any{"q1": "狗", "q4": yesterday, "q5": "会咬人"}}, 0, 0)
	wantCode(t, err, "CONSENT_NEEDED")
	_, err = testApp.SaveMyCard(ctx, s.slug, cid, card, app.CardInput{Subject: "pet", Name: "豆豆",
		Answers: map[string]any{"q1": "狗", "q4": yesterday, "q5": "会咬人"}, Consent: true}, 0, 0)
	noErr(t, err)
	mine, err = testApp.MyStoreCards(ctx, s.slug, cid)
	noErr(t, err)
	if c := mine.Cards[0]; !c.Expired || c.ExpiresOn == nil || *c.ExpiresOn != yesterday || len(c.Alerts) != 1 {
		t.Fatalf("expired, may bite: %+v", c)
	}
	// the answers and what needs care in them are kept sealed (docs/SECURITY_DESIGN.md §6.2.3)
	var kept []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT sealed FROM profile_cards WHERE id=$1`, card).Scan(&kept))
	if len(kept) == 0 || strings.Contains(string(kept), "会咬人") || strings.Contains(string(kept), "狗") {
		t.Fatalf("the card's answers are kept as they were given: %q", kept)
	}
	est, err := testApp.EstimateBooking(ctx, s.slug, phone, app.BookingInput{Start: s.at(2, 10, 0),
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: bath, CardID: card}}})
	noErr(t, err)
	if len(est.Warnings) != 1 || est.Warnings[0].Code != "expired_card" || est.Warnings[0].Block {
		t.Fatalf("a warning, not refused: %+v", est.Warnings)
	}
	set, err := testApp.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.ExpiredCard = "block"
	noErr(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	_, err = testApp.Book(ctx, s.slug, phone, uniq("bk"), app.BookingInput{Start: s.at(2, 10, 0), CustomerName: "顾客",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: bath, CardID: card}}})
	wantCode(t, err, "CARD_EXPIRED")
	// another guest's card cannot be named
	_, other := customer(t)
	_, err = testApp.Book(ctx, s.slug, other, uniq("bk"), app.BookingInput{Start: s.at(2, 11, 0), CustomerName: "顾客",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: bath, CardID: card}}})
	wantCode(t, err, "VALIDATION")
	// the guest deletes it
	noErr(t, testApp.DeleteMyCard(ctx, cid, card))
	all, err := testApp.MyCards(ctx, cid)
	noErr(t, err)
	if len(all) != 0 {
		t.Fatalf("deleted: %+v", all)
	}
}

// The record of a service: a note, photos only with consent, the last one
// shown next time (BOOKING_DESIGN §10.1); stars for the person (§10.3).
func TestServiceRecordsAndStars(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.colour, StaffID: s.staff["Ken"]})
	line := lineFor(t, o, s.colour, 1)
	_, err := testApp.AddRecordPhoto(ctx, s.branchID, line.ID, "before", app.Upload{Data: tinyJPEG})
	wantCode(t, err, "NO_PHOTO_CONSENT")
	rec, err := testApp.SaveRecord(ctx, s.branchID, line.ID, app.RecordInput{Note: "7 号色 + 6% 双氧，停 35 分钟"}, s.staff0())
	noErr(t, err)
	if rec.Staff != "Ken" || rec.PhotoConsent {
		t.Fatalf("record %+v", rec)
	}
	_, err = testApp.AddRecordPhoto(ctx, s.branchID, line.ID, "before", app.Upload{Data: tinyJPEG})
	wantCode(t, err, "NO_PHOTO_CONSENT")
	_, err = testApp.SaveRecord(ctx, s.branchID, line.ID, app.RecordInput{Note: rec.Note, PhotoConsent: true}, s.staff0())
	noErr(t, err)
	for i := 0; i < 4; i++ {
		rec, err = testApp.AddRecordPhoto(ctx, s.branchID, line.ID, "after", app.Upload{Data: tinyJPEG})
		noErr(t, err)
	}
	_, err = testApp.AddRecordPhoto(ctx, s.branchID, line.ID, "after", app.Upload{Data: tinyJPEG})
	wantCode(t, err, "TOO_MANY_PHOTOS")
	f, err := testApp.RecordPhotoFile(ctx, s.branchID, rec.Photos[0].ID)
	noErr(t, err)
	if len(f.Data) == 0 && f.URL == "" {
		t.Fatal("the photo is not there")
	}
	other := newHairShop(t)
	_, err = testApp.RecordPhotoFile(ctx, other.branchID, rec.Photos[0].ID)
	wantCode(t, err, "NOT_FOUND")
	noErr(t, testApp.DeleteRecordPhoto(ctx, s.branchID, rec.Photos[0].ID, s.staff0()))

	// done and paid: the guest rates the store and Ken; no taste or packaging
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.pay(t, o)
	checked(t, "record order paid", o.ID)
	token := s.tokens[o.ID]
	rv, err := testApp.OrderReview(ctx, token)
	noErr(t, err)
	if !rv.CanReview || !rv.Service || len(rv.Staff) != 1 || rv.Staff[0].ID != s.staff["Ken"] {
		t.Fatalf("review offered %+v", rv)
	}
	_, err = testApp.SubmitReview(ctx, token, app.ReviewInput{Rating: 5, Staff: []app.StaffStars{{StaffID: s.staff["Mia"], Stars: 5}}})
	wantCode(t, err, "VALIDATION")
	rv, err = testApp.SubmitReview(ctx, token, app.ReviewInput{Rating: 4, Staff: []app.StaffStars{{StaffID: s.staff["Ken"], Stars: 5}}})
	noErr(t, err)
	if rv.Review == nil || len(rv.Review.Staff) != 1 || rv.Review.Staff[0].Stars != 5 {
		t.Fatalf("reviewed %+v", rv.Review)
	}
	info, err := testApp.StoreBookingInfo(ctx, s.slug, "zh")
	noErr(t, err)
	for _, p := range info.Staff {
		// one review: counted, its stars not shown until there are five
		if p.ID == s.staff["Ken"] && (p.Reviews != 1 || p.Stars != 0) {
			t.Fatalf("Ken's stars %+v", p)
		}
	}

	// the next booking shows this record as the last one
	o2 := s.book(t, phone, s.at(3, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	recs, err := testApp.StaffOrderRecords(ctx, s.branchID, o2.ID)
	noErr(t, err)
	if recs.Last == nil || recs.Last.ID != rec.ID || len(recs.Last.Photos) != 3 || len(recs.Lines) != 0 {
		t.Fatalf("the last record %+v", recs)
	}
	ms, err := testApp.MemberServiceOf(ctx, s.branchID, phone)
	noErr(t, err)
	if len(ms.Bookings) != 2 || len(ms.Records) != 1 {
		t.Fatalf("the member's service side %d bookings, %d records", len(ms.Bookings), len(ms.Records))
	}
}

// Licences by country (SERVICE_DESIGN §9): until checked, not in the
// marketplace; hours within the licence's.
func TestLicencesAndMallServices(t *testing.T) {
	s := newMassageShop(t)
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET business_type='massage', country_code='SG', lat=1.3, lng=103.85,
		mall_listed=true, mall_hidden=false, opened_at=now() WHERE id=$1`, s.branchID)
	noErr(t, err)
	at := app.LatLng{1.3001, 103.8501}
	listed := func() *app.MallService {
		list, err := testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Industry: "massage", Lang: "zh"})
		noErr(t, err)
		for i := range list.Stores {
			if list.Stores[i].Slug == s.slug {
				return &list.Stores[i]
			}
		}
		return nil
	}
	admin := app.AdminActor{ID: 1}
	from, to := 7*60, 22*60+30
	// the platform's rule for Singapore's massage stores, off to start with
	in := app.LicenceRule{CountryCode: "sg", Industry: "massage", Name: "警方按摩店执照", NameEn: "Massage establishment licence",
		Fields: []app.LicenceField{{Key: "number", Label: "执照号"}}, OpenFrom: &from, OpenTo: &to}
	var ruleID int64
	for _, r := range mustRules(t) {
		if r.CountryCode == "SG" && r.Industry == "massage" {
			ruleID = r.ID
		}
	}
	rule, err := testApp.SaveLicenceRule(ctx, ruleID, in, admin)
	noErr(t, err)
	t.Cleanup(func() { _ = testApp.DeleteLicenceRule(context.Background(), rule.ID, admin) })
	card := listed()
	if card == nil || len(card.Lines) != 2 || card.Lines[0].Price != 40000 || card.Staff != 3 || card.StaffWord != "技师" ||
		len(card.Times) == 0 || card.DistanceM == nil || len(card.Licensed) != 0 {
		t.Fatalf("the spa in 到店服务: %+v", card)
	}
	_, err = testApp.SaveLicenceRule(ctx, 0, in, admin)
	wantCode(t, err, "RULE_EXISTS")
	in.Active = true
	rule, err = testApp.SaveLicenceRule(ctx, rule.ID, in, admin)
	noErr(t, err)
	if listed() != nil {
		t.Fatal("not in the marketplace before the licence is checked")
	}
	_, err = testApp.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", TaxRateBP: 1200, TaxInclusive: true,
		AcceptTimeoutMinutes: 10, OpenTime: "06:00", CloseTime: "23:00"})
	wantCode(t, err, "HOURS_LIMITED")
	_, err = testApp.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "T", TaxRateBP: 1200, TaxInclusive: true,
		AcceptTimeoutMinutes: 10, OpenTime: "09:00", CloseTime: "22:00"})
	noErr(t, err)
	_, err = testApp.SubmitLicence(ctx, s.branchID, rule.ID, app.LicenceInput{Answers: map[string]string{}}, nil, s.staff0())
	wantCode(t, err, "VALIDATION")
	lic, err := testApp.SubmitLicence(ctx, s.branchID, rule.ID, app.LicenceInput{Answers: map[string]string{"number": "ME-2026-0001"}}, nil, s.staff0())
	noErr(t, err)
	if lic.Status != "pending" {
		t.Fatalf("submitted %+v", lic)
	}
	pending, err := testApp.AdminLicences(ctx, "pending")
	noErr(t, err)
	if !slices.ContainsFunc(pending, func(x *app.BranchLicence) bool { return x.ID == lic.ID && x.StoreSlug == s.slug }) {
		t.Fatal("the platform sees it waiting")
	}
	wantCode(t, testApp.ReviewLicence(ctx, lic.ID, "rejected", "", admin), "VALIDATION")
	noErr(t, testApp.ReviewLicence(ctx, lic.ID, "verified", "", admin))
	done, err := testApp.AdminLicences(ctx, "done")
	noErr(t, err)
	if !slices.ContainsFunc(done, func(x *app.BranchLicence) bool { return x.ID == lic.ID && x.Status == "verified" }) {
		t.Fatal("the platform's done list has it")
	}
	card = listed()
	if card == nil || len(card.Licensed) != 1 {
		t.Fatalf("listed with its licence: %+v", card)
	}
	info, err := testApp.StoreBookingInfo(ctx, s.slug, "zh")
	noErr(t, err)
	if len(info.Licensed) != 1 || info.Licensed[0] != rule.Name {
		t.Fatalf("the page says 已登记执照: %v", info.Licensed)
	}

	// a massage store's words: a service named with a word the platform
	// looks at first is not saved; each post goes to the platform's queue
	watch := word("可疑词")
	_, err = testApp.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: watch, Kind: "watch", Rule: 2})
	noErr(t, err)
	_, err = testApp.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: s.cat, Name: "全身 " + watch, Price: 50000,
		Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1}})
	wantCode(t, err, "SERVICE_WORDS")
	post, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Template: "new", Body: "新到精油，欢迎来体验"}, uniq("p"))
	noErr(t, err)
	var looked bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_cases WHERE target_kind='post' AND target_id=$1
		AND 'industry' = ANY(sources) AND status='open')`, post.IDs[0]).Scan(&looked))
	if !looked {
		t.Fatal("a massage store's post waits for a person's look")
	}
}

func mustRules(t *testing.T) []*app.LicenceRule {
	t.Helper()
	list, err := testApp.LicenceRules(context.Background())
	noErr(t, err)
	return list
}

// The booking card: a service with its next free times; the order card of
// a service order (BOOKING_DESIGN §13).
func TestBookingCard(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	refs := []app.CardRef{{K: "svc", ID: s.cut, B: s.staff["Ken"]}}
	views, err := testApp.CardViews(ctx, app.CardViewer{Kind: "customer"}, refs, "zh")
	noErr(t, err)
	v := views[0]
	if v.State != "ok" || v.Name != "男士剪发" || v.Staff != "Ken" || v.Minutes != 45 || len(v.Slots) == 0 || v.Slug != s.slug {
		t.Fatalf("booking card %+v", v)
	}
	n := 0
	for _, d := range v.Slots {
		n += len(d.Times)
	}
	if n > 6 {
		t.Fatalf("at most 6 times: %d", n)
	}
	// the store's drawer: its services, each with the people who do it
	picks, err := testApp.StoreCardPicks(ctx, s.branchID, 0, 0, "svc", "zh")
	noErr(t, err)
	i := slices.IndexFunc(picks, func(p app.CardPick) bool { return p.Card.ID == s.cut })
	if i < 0 || picks[i].Card.K != "svc" || picks[i].View.Minutes != 45 || picks[i].Why != "" ||
		!slices.ContainsFunc(picks[i].Staff, func(x app.CardPickStaff) bool { return x.ID == s.staff["Ken"] }) {
		t.Fatalf("the drawer's booking tab: %+v", picks)
	}
	cid, phone := customer(t)
	o := s.book(t, phone, s.at(2, 11, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	views, err = testApp.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: cid}, []app.CardRef{{K: "order", N: o.OrderNo}}, "zh")
	noErr(t, err)
	if v := views[0]; v.OrderKind != "service" || v.StartsAt == nil || v.Name != "男士剪发" || v.Status != "svc_booked" {
		t.Fatalf("service order card %+v", v)
	}
}
