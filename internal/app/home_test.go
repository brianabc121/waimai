package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Home visits (docs/SERVICE_DESIGN.md §5.9, rule G7, PRICING_CHECK.md S52):
// booked at an address in the store's areas, the fee for coming charged as
// the order's delivery fee (not taxed, not in a threshold, taken off by a
// free-delivery promotion, refunded with the last line), the way there and
// back kept free, and on the day set off, arrived near the address, help
// called and dealt with — every money step checked.

// homeShop is G-S2's cleaning store: daily cleaning 800.00 for 2 hours, "3
// hours" +350.00 and 60 minutes, done at the store or at home; a treatment
// done only at the store; coming costs 100.00 (the area's fee); tax 12%
// included. Ann and Bea go to homes; Cat works only at the store.
type homeShop struct {
	*svcShop
	clean, inStore int64
	windows        int64
	h2, h3         int64
	users          map[string]int64
	// home is the customer's address (in the area), far one outside it
	home, far    app.LatLng
	cust         int64
	phone        string
	addr, farway int64
}

func newHomeShop(t *testing.T) *homeShop {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := &homeShop{svcShop: newSvcShop(t), users: map[string]int64{}}
	_, err := a.SaveModes(ctx, s.branchID, []string{"visit", "home"}, s.staff0())
	noErr(t, err)
	set, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	if set.Settings.HomeTrip != 30 || set.Settings.HomeLeadMin != 120 {
		t.Fatalf("home visit defaults %+v", set.Settings)
	}
	set.Settings.MaxFuture = 10
	noErr(t, a.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	at := m(500, 500)
	_, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Clean St"})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 10000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	for _, n := range []string{"Ann", "Bea"} {
		u, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq(n), Password: "password1", DisplayName: n, Role: "staff"})
		noErr(t, err)
		s.users[n] = u
		id, err := a.SaveServiceStaff(ctx, s.branchID, 0, app.ServiceStaffInput{Name: n, Gender: "f", Online: true, UserID: &u,
			HomeOK: true}, s.staff0())
		noErr(t, err)
		s.staff[n] = id
	}
	s.person(t, "Cat", "", "f")
	// a person goes to homes only with an account to sign in with on the day
	_, err = a.SaveServiceStaff(ctx, s.branchID, s.staff["Cat"], app.ServiceStaffInput{Name: "Cat", Gender: "f", Online: true,
		HomeOK: true}, s.staff0())
	wantCode(t, err, "HOME_NEEDS_ACCOUNT")
	dur, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "时长", Title: "时长",
		Priced: true, Timed: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "2 小时", Preset: true},
			{Name: "3 小时", Price: 35000, ExtraMin: 60}}})
	noErr(t, err)
	tpl := []int64{dur}
	s.clean = s.service(t, 0, app.ItemInput{Name: "日常保洁", Price: 80000, TemplateIDs: &tpl, Service: &app.ServiceSpec{DurDo: 120,
		StaffNeed: 1, OnlineBookable: true, Where: app.WhereBoth}})
	s.inStore = s.service(t, 0, app.ItemInput{Name: "店内护理", Price: 30000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true}})
	s.windows = s.service(t, 0, app.ItemInput{Name: "擦窗", Price: 20000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		Where: app.WhereHome}})
	dg := groupOf(findItem(mustStorefront(t, s.slug), s.clean), "时长")
	s.h2, s.h3 = optionOf(dg, "2 小时").ID, optionOf(dg, "3 小时").ID
	s.cust, s.phone = customer(t)
	s.home, s.far = m(1000, 1000), m(5000, 5000)
	for _, p := range []struct {
		at  app.LatLng
		out *int64
	}{{s.home, &s.addr}, {s.far, &s.farway}} {
		ad, err := a.SaveAddress(ctx, s.cust, 0, app.AddressInput{ContactName: "王女士", PlaceName: "Garden Tower", Unit: "8F-2",
			Phone: s.phone, Lat: &p.at[0], Lng: &p.at[1]})
		noErr(t, err)
		*p.out = ad.ID
	}
	return s
}

// at3 is a 3-hour cleaning, by whom asked (0 anyone).
func (s *homeShop) at3(staff int64) app.ServiceLineInput {
	return app.ServiceLineInput{Guest: 1, ItemID: s.clean, OptionIDs: []int64{s.h3}, StaffID: staff}
}

func (s *homeShop) at2(staff int64) app.ServiceLineInput {
	return app.ServiceLineInput{Guest: 1, ItemID: s.clean, OptionIDs: []int64{s.h2}, StaffID: staff}
}

func (s *homeShop) input(start time.Time, where string, addr int64, lines ...app.ServiceLineInput) app.BookingInput {
	in := app.BookingInput{Start: start, Lines: lines, CustomerName: "王女士", Where: where}
	if addr != 0 {
		in.AddressID = &addr
	}
	return in
}

// bookAt is the customer's own booking at their saved address (where home)
// or at the store (where "").
func (s *homeShop) bookAt(t *testing.T, start time.Time, where string, lines ...app.ServiceLineInput) (*app.Order, error) {
	t.Helper()
	addr := int64(0)
	if where == "home" {
		addr = s.addr
	}
	out, err := testApp.Book(context.Background(), s.slug, s.phone, uniq("home"), s.input(start, where, addr, lines...))
	if err != nil {
		return nil, err
	}
	s.tokens[out.OrderID] = out.AccessToken
	return s.order(t, out.OrderID), nil
}

// trips are a person's (staffID 0: anyone's) stretches on the way, as the
// books keep them.
func trips(t *testing.T, orderID, staffID int64) [][2]time.Time {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT lower(sb.during), upper(sb.during) FROM service_busy sb
		JOIN order_items i ON i.id = sb.order_item_id WHERE i.order_id=$1 AND ($2 = 0 OR sb.staff_id=$2) AND sb.kind='trip'
		ORDER BY 1`, orderID, staffID)
	noErr(t, err)
	defer rows.Close()
	out := [][2]time.Time{}
	for rows.Next() {
		var w [2]time.Time
		noErr(t, rows.Scan(&w[0], &w[1]))
		out = append(out, w)
	}
	noErr(t, rows.Err())
	return out
}

func sameSpans(got [][2]time.Time, want ...[2]time.Time) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !got[i][0].Equal(want[i][0]) || !got[i][1].Equal(want[i][1]) {
			return false
		}
	}
	return true
}

// S52 G-S2: daily cleaning at home, "900 off 80", coming 100.00, tax 12%
// included.
//
//	(a) 3 hours: 1,150.00 − 80.00 = 1,070.00 net, tax 114.64, + 100.00 = 1,170.00
//	(b) 2 hours: 800.00 (800 + 100 still not 900), tax 85.71, + 100.00 = 900.00
//	(c) "free home visit" too: 100.00 > 80.00, the fee goes: 1,150.00, tax 123.21
//	(d) 2 hours, free home visit: 800.00, tax 85.71
//	at the store, 3 hours: 1,070.00, tax 114.64, no fee and the free visit does nothing
func TestPricingSampleS52_HomeCleaning(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满900减80", Kind: "amount_off", Threshold: 90000, Value: 8000})
	ann, bea := s.staff["Ann"], s.staff["Bea"]

	// the estimate shows the fee and the way kept
	e, err := a.EstimateBooking(ctx, s.slug, s.phone, s.input(s.at(2, 10, 0), "home", s.addr, s.at3(ann)))
	noErr(t, err)
	if e.Home == nil || e.Home.Fee != 10000 || e.Trip != 30 || e.Totals.Subtotal != 115000 || e.Totals.DeliveryFee != 10000 ||
		e.Totals.Discount != 8000 || e.Totals.TaxAmount != 11464 || e.Totals.Total != 117000 {
		t.Fatalf("G-S2 (a) estimate home %+v trip %d totals %+v", e.Home, e.Trip, e.Totals)
	}
	// (a) booked with Ann at 10:00: the way there 9:30–10:00 and back 13:00–13:30 are kept
	oa, err := s.bookAt(t, s.at(2, 10, 0), "home", s.at3(ann))
	noErr(t, err)
	checked(t, "G-S2 (a) booked", oa.ID)
	line := lineFor(t, oa, s.clean, 1)
	if oa.ServiceType != "home" || oa.Totals.Subtotal != 115000 || oa.Totals.DeliveryFee != 10000 || oa.Totals.Discount != 8000 ||
		oa.Totals.TaxAmount != 11464 || oa.Totals.Total != 117000 || line.UnitPrice != 115000 || line.DiscountShare != 8000 ||
		line.TaxShare != 11464 || oa.AddressLine == "" || oa.AddressUnit != "8F-2" {
		t.Fatalf("G-S2 (a) %s totals %+v line %+v address %q %q", oa.ServiceType, oa.Totals, line, oa.AddressLine, oa.AddressUnit)
	}
	if w := trips(t, oa.ID, ann); !sameSpans(w, [2]time.Time{s.at(2, 9, 30), s.at(2, 10, 0)}, [2]time.Time{s.at(2, 13, 0), s.at(2, 13, 30)}) {
		t.Fatalf("G-S2 (a) the way kept %v", w)
	}

	// (b) Ann again right after: the way from one home to the next is one trip
	ob, err := s.bookAt(t, s.at(2, 13, 30), "home", s.at2(ann))
	noErr(t, err)
	checked(t, "G-S2 (b) booked", ob.ID)
	if ob.Totals.Subtotal != 80000 || ob.Totals.DeliveryFee != 10000 || ob.Totals.Discount != 0 || ob.Totals.TaxAmount != 8571 ||
		ob.Totals.Total != 90000 {
		t.Fatalf("G-S2 (b) totals %+v", ob.Totals)
	}
	// but not before she can be there: 13:15 needs the way from 12:45, while she is cleaning (a)
	_, err = s.bookAt(t, s.at(2, 13, 15), "home", s.at2(ann))
	wantCode(t, err, "SLOT_TAKEN")
	// nor at the store while on the way back from (a)
	_, err = s.bookAt(t, s.at(2, 13, 0), "", s.at2(ann))
	wantCode(t, err, "SLOT_TAKEN")
	// someone who does not go to homes is not sent, asked or not
	_, err = s.bookAt(t, s.at(3, 10, 0), "home", s.at2(s.staff["Cat"]))
	wantCode(t, err, "STAFF_UNAVAILABLE")
	// a service done only at the store is not booked at a home, and no home is outside the areas
	_, err = s.bookAt(t, s.at(3, 10, 0), "home", app.ServiceLineInput{Guest: 1, ItemID: s.inStore})
	wantCode(t, err, "NOT_DONE_THERE")
	_, err = a.Book(ctx, s.slug, s.phone, uniq("far"), s.input(s.at(3, 10, 0), "home", s.farway, s.at2(0)))
	wantCode(t, err, "OUT_OF_ZONE")
	// too soon to plan the way (2 hours ahead at least)
	_, err = s.bookAt(t, time.Now().Add(time.Hour).Truncate(time.Hour), "home", s.at2(0))
	wantCode(t, err, "TOO_SOON")

	// on the day of (a): Ann sets off, arrives near the address, calls for help
	wantCode(t, a.HomeDepart(ctx, oa.ID, s.users["Bea"], s.staff0()), "NOT_YOUR_LINE")
	noErr(t, a.HomeDepart(ctx, oa.ID, s.users["Ann"], s.staff0()))
	wantCode(t, a.HomeDepart(ctx, oa.ID, s.users["Ann"], s.staff0()), "INVALID_STATE")
	oa = s.order(t, oa.ID)
	if len(oa.Service.Trips) != 1 || oa.Service.Trips[0].StaffID != ann || oa.Service.Trips[0].DepartedAt == nil ||
		oa.Service.Trips[0].ArrivedAt != nil {
		t.Fatalf("set off %+v", oa.Service.Trips)
	}
	var open bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT ended_at IS NULL FROM rider_threads WHERE order_id=$1 AND rider_id=$2`, oa.ID, s.users["Ann"]).Scan(&open))
	if !open {
		t.Fatal("the conversation did not open when Ann set off")
	}
	_, err = a.HomeArrive(ctx, oa.ID, s.users["Ann"], nil, s.staff0())
	wantCode(t, err, "NEED_LOCATION")
	off := m(1500, 1500)
	_, err = a.HomeArrive(ctx, oa.ID, s.users["Ann"], &off, s.staff0())
	wantCode(t, err, "TOO_FAR")
	near := m(1050, 1000)
	d, err := a.HomeArrive(ctx, oa.ID, s.users["Ann"], &near, s.staff0())
	noErr(t, err)
	oa = s.order(t, oa.ID)
	checked(t, "G-S2 (a) arrived", oa.ID)
	if d < 45 || d > 55 || oa.Service.Status != app.SvcArrived || oa.Service.Trips[0].ArrivedAt == nil || *oa.Service.Trips[0].ArrivedM != d {
		t.Fatalf("arrived %d m: %s %+v", d, oa.Service.Status, oa.Service.Trips)
	}
	noErr(t, a.StaffHelp(ctx, oa.ID, s.users["Ann"], app.HelpInput{Note: "门打不开", Lat: near[0], Lng: near[1]}, s.staff0()))
	// pressed twice in a minute is one call
	noErr(t, a.StaffHelp(ctx, oa.ID, s.users["Ann"], app.HelpInput{}, s.staff0()))
	noErr(t, a.CustomerHelp(ctx, s.tokens[oa.ID], app.HelpInput{Note: "联系不上"}))
	oa = s.order(t, oa.ID)
	if oa.Service.HelpOpen != 2 {
		t.Fatalf("calls for help open %d", oa.Service.HelpOpen)
	}
	day, err := a.HomeDayOf(ctx, s.branchID, s.day(2).Format("2006-01-02"))
	noErr(t, err)
	if len(day.Orders) != 2 || len(day.Help) != 2 || day.Trip != 30 {
		t.Fatalf("the day of home visits: %d orders, %d calls, trip %d", len(day.Orders), len(day.Help), day.Trip)
	}
	for _, h := range day.Help {
		if h.Side == "staff" {
			noErr(t, a.HandleHelp(ctx, s.branchID, h.ID, "已联系顾客", s.staff0()))
			wantCode(t, a.HandleHelp(ctx, s.branchID, h.ID, "", s.staff0()), "NOT_FOUND")
		} else {
			noErr(t, a.AdminHandleHelp(ctx, h.ID, "平台已回电", adminActor(t)))
		}
	}
	if oa = s.order(t, oa.ID); oa.Service.HelpOpen != 0 {
		t.Fatalf("calls for help still open %d", oa.Service.HelpOpen)
	}
	// paid: the conversation ends with the visit
	oa = s.pay(t, oa)
	checked(t, "G-S2 (a) paid", oa.ID)
	noErr(t, a.DB.QueryRow(ctx, `SELECT ended_at IS NULL FROM rider_threads WHERE order_id=$1`, oa.ID).Scan(&open))
	if open {
		t.Fatal("the conversation is still open after the visit was paid")
	}
	// the last line refunded takes the fee with it (D7): 1,070.00 + 100.00
	rq, _, err := a.Refund(ctx, oa.ID, app.RefundInput{Lines: refundLines(line.ID, 1), Reason: "不满意", Method: "现金", Dry: true}, s.staff0())
	noErr(t, err)
	if rq.Suggested != 117000 {
		t.Fatalf("G-S2 (a) refund quote %+v", rq)
	}
	_, _, err = a.Refund(ctx, oa.ID, app.RefundInput{Lines: refundLines(line.ID, 1), Reason: "不满意", Method: "现金"}, s.staff0())
	noErr(t, err)
	checked(t, "G-S2 (a) refunded", oa.ID)

	// (c), (d) the store adds "free home visit": an order takes the promotion taking off more
	s.promo(t, app.PromotionInput{Scope: "service", Name: "免上门费", Kind: "free_delivery"})
	oc, err := s.bookAt(t, s.at(3, 10, 0), "home", s.at3(bea))
	noErr(t, err)
	checked(t, "G-S2 (c) booked", oc.ID)
	if oc.Totals.DeliveryFee != 10000 || oc.Totals.Discount != 10000 || oc.Totals.TaxAmount != 12321 || oc.Totals.Total != 115000 ||
		lineFor(t, oc, s.clean, 1).DiscountShare != 0 {
		t.Fatalf("G-S2 (c) totals %+v", oc.Totals)
	}
	od, err := s.bookAt(t, s.at(3, 14, 0), "home", s.at2(bea))
	noErr(t, err)
	checked(t, "G-S2 (d) booked", od.ID)
	if od.Totals.DeliveryFee != 10000 || od.Totals.Discount != 10000 || od.Totals.TaxAmount != 8571 || od.Totals.Total != 80000 {
		t.Fatalf("G-S2 (d) totals %+v", od.Totals)
	}
	// at the store: no fee, the free visit does nothing, "900 off 80" does
	ov, err := s.bookAt(t, s.at(4, 10, 0), "", s.at3(0))
	noErr(t, err)
	checked(t, "G-S2 at the store booked", ov.ID)
	if ov.ServiceType != "visit" || ov.Totals.DeliveryFee != 0 || ov.Totals.Discount != 8000 || ov.Totals.TaxAmount != 11464 ||
		ov.Totals.Total != 107000 || len(trips(t, ov.ID, 0)) != 0 {
		t.Fatalf("G-S2 at the store totals %+v", ov.Totals)
	}

	// (b) was booked before the free home visit: at checkout it takes the promotion saving more
	// (K6), the fee: 800.00 + 100.00 − 100.00 = 800.00, tax 85.71 (as (d))
	near = m(1000, 1010)
	_, err = a.HomeArrive(ctx, ob.ID, s.users["Ann"], &near, s.staff0())
	noErr(t, err)
	checked(t, "G-S2 (b) arrived", ob.ID)
	ob = s.pay(t, ob)
	checked(t, "G-S2 (b) paid", ob.ID)
	if ob.Totals.DeliveryFee != 10000 || ob.Totals.Discount != 10000 || ob.Totals.TaxAmount != 8571 || ob.Totals.Total != 80000 {
		t.Fatalf("G-S2 (b) paid %+v", ob.Totals)
	}
	// (c) cancelled: its way is free again
	noErr(t, a.CancelService(ctx, oc.ID, "store", "顾客改期", s.staff0()))
	checked(t, "G-S2 (c) cancelled", oc.ID)
	if w := trips(t, oc.ID, bea); len(w) != 0 {
		t.Fatalf("a cancelled visit keeps the way %v", w)
	}
}

// More done at a home moves the way back after it; a home visit moved keeps
// its way; the platform turns home visits off by country, and massage at
// home waits for its check (Q34).
func TestHomeVisitRules(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	// the fee told before there is an address is the areas' (docs/SERVICE_STORE_STYLE_DESIGN.md FD21)
	info, err := a.StoreBookingInfo(ctx, s.slug, "zh")
	noErr(t, err)
	if !info.Settings.Home || info.Settings.HomeFee != [2]int64{10000, 10000} {
		t.Fatalf("told before the address: %+v", info.Settings)
	}
	ann := s.staff["Ann"]
	o, err := s.bookAt(t, s.at(1, 10, 0), "home", s.at2(ann))
	noErr(t, err)
	if o.Totals.DeliveryFee != info.Settings.HomeFee[0] {
		t.Fatalf("told %d, charged %d", info.Settings.HomeFee[0], o.Totals.DeliveryFee)
	}
	if w := trips(t, o.ID, ann); !sameSpans(w, [2]time.Time{s.at(1, 9, 30), s.at(1, 10, 0)}, [2]time.Time{s.at(1, 12, 0), s.at(1, 12, 30)}) {
		t.Fatalf("the way kept %v", w)
	}
	// moved an hour later: the way moves with it
	later := s.at(1, 11, 0)
	noErr(t, a.MoveService(ctx, o.ID, app.MoveInput{Start: &later}, s.staff0()))
	checked(t, "moved", o.ID)
	if w := trips(t, o.ID, ann); !sameSpans(w, [2]time.Time{s.at(1, 10, 30), s.at(1, 11, 0)}, [2]time.Time{s.at(1, 13, 0), s.at(1, 13, 30)}) {
		t.Fatalf("the way after the move %v", w)
	}
	// on the day she does one more hour there: the way back follows it
	near := s.home
	noErr(t, a.HomeDepart(ctx, o.ID, s.users["Ann"], s.staff0()))
	_, err = a.HomeArrive(ctx, o.ID, s.users["Ann"], &near, s.staff0())
	noErr(t, err)
	o = s.order(t, o.ID)
	err = a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: s.inStore, StaffID: ann}},
		ExpectedVersion: o.Version}, s.staff0())
	wantCode(t, err, "NOT_DONE_THERE")
	noErr(t, a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: s.windows, StaffID: ann}},
		ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "more done at the home", o.ID)
	if w := trips(t, o.ID, ann); !sameSpans(w, [2]time.Time{s.at(1, 10, 30), s.at(1, 11, 0)}, [2]time.Time{s.at(1, 14, 0), s.at(1, 14, 30)}) {
		t.Fatalf("the way back after more %v", w)
	}

	// the platform turns home visits off in the store's country
	_, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: m(500, 500)[0], Lng: m(500, 500)[1],
		Region: &app.Region{CountryCode: "KH", Country: "Cambodia", City: "Phnom Penh"}})
	noErr(t, err)
	admin := adminActor(t)
	noErr(t, a.SaveHomeCountry(ctx, app.HomeCountry{CountryCode: "kh", Enabled: false, Note: "暂停"}, admin))
	defer func() {
		noErr(t, a.SaveHomeCountry(ctx, app.HomeCountry{CountryCode: "KH", Enabled: true}, admin))
	}()
	_, err = s.bookAt(t, s.at(3, 10, 0), "home", s.at2(0))
	wantCode(t, err, "HOME_UNAVAILABLE")
	// the store keeps taking bookings at the store
	_, err = s.bookAt(t, s.at(3, 10, 0), "", s.at2(0))
	noErr(t, err)
	noErr(t, a.SaveHomeCountry(ctx, app.HomeCountry{CountryCode: "KH", Enabled: true}, admin))
	_, err = s.bookAt(t, s.at(3, 14, 0), "home", s.at2(0))
	noErr(t, err)

	// a massage store's home visits wait for the platform
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type='massage', home_review='' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit", "home"}, s.staff0())
	noErr(t, err)
	_, err = s.bookAt(t, s.at(4, 10, 0), "home", s.at2(0))
	wantCode(t, err, "HOME_UNDER_REVIEW")
	ha, err := a.HomeAdminOf(ctx)
	noErr(t, err)
	found := false
	for _, st := range ha.Stores {
		found = found || (st.BranchID == s.branchID && st.Review == "pending")
	}
	if !found {
		t.Fatal("the massage store is not in the platform's queue")
	}
	noErr(t, a.ReviewHome(ctx, s.branchID, false, "缺少资质", admin))
	_, err = s.bookAt(t, s.at(4, 10, 0), "home", s.at2(0))
	wantCode(t, err, "HOME_UNDER_REVIEW")
	noErr(t, a.ReviewHome(ctx, s.branchID, true, "", admin))
	_, err = s.bookAt(t, s.at(4, 10, 0), "home", s.at2(0))
	noErr(t, err)

	// a store only coming to homes takes no bookings at the store
	_, err = a.SaveModes(ctx, s.branchID, []string{"home"}, s.staff0())
	noErr(t, err)
	_, other := customer(t)
	_, err = a.Book(ctx, s.slug, other, uniq("visit"), s.input(s.at(5, 10, 0), "", 0, s.at2(0)))
	wantCode(t, err, "VISIT_UNAVAILABLE")
}

// Staff booking a home visit type the address: a customer's saved address is
// theirs alone, so a phone number and an address id (ids count up) do not
// read where someone lives (docs/SECURITY_REVIEW_NEW_MODULES.md R1).
func TestHomeStaffTypeTheAddress(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	in := s.input(s.at(2, 10, 0), "home", s.addr, s.at2(0))
	in.Member = app.MemberInput{Phone: s.phone, Name: "王女士", Source: "wechat"}
	_, err := a.StaffEstimate(ctx, s.branchID, in)
	wantCode(t, err, "VALIDATION")
	_, err = a.StaffBook(ctx, s.branchID, uniq("r1"), in, s.staff0())
	wantCode(t, err, "VALIDATION")
	// typed with its pin, the same place is fine
	in.AddressID = nil
	in.AddressLine, in.AddressUnit, in.Lat, in.Lng = "Garden Tower", "8F-2", &s.home[0], &s.home[1]
	e, err := a.StaffEstimate(ctx, s.branchID, in)
	noErr(t, err)
	if e.Home == nil || e.Home.Line != "Garden Tower" {
		t.Fatalf("typed home %+v", e.Home)
	}
	// the customer still books at their own saved address
	_, err = s.bookAt(t, s.at(2, 14, 0), "home", s.at2(0))
	noErr(t, err)
}

// A record's photos go to the person who serves the guest, not to everyone
// at the store; someone removed from a store no longer works there from the
// workbench, though they still work at another store
// (docs/SECURITY_REVIEW_NEW_MODULES.md R2, R7).
func TestServiceStaffReachOnlyTheirOwn(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	ann, bea := s.users["Ann"], s.users["Bea"]
	o, err := s.bookAt(t, s.at(1, 10, 0), "", s.at2(s.staff["Ann"]))
	noErr(t, err)
	line := lineFor(t, o, s.clean, 1)
	_, err = a.SaveRecord(ctx, s.branchID, line.ID, app.RecordInput{Note: "ok", PhotoConsent: true}, s.staff0())
	noErr(t, err)
	rec, err := a.AddRecordPhoto(ctx, s.branchID, line.ID, "before", app.Upload{Data: tinyJPEG})
	noErr(t, err)
	photo := rec.Photos[0].ID
	_, err = a.StaffRecordPhoto(ctx, ann, photo)
	noErr(t, err)
	// Bea works here but does not serve this guest
	_, err = a.StaffRecordPhoto(ctx, bea, photo)
	wantCode(t, err, "NOT_FOUND")
	// once the guest is on her days she sees their last time
	_, err = s.bookAt(t, s.at(2, 14, 0), "", s.at2(s.staff["Bea"]))
	noErr(t, err)
	_, err = a.StaffRecordPhoto(ctx, bea, photo)
	noErr(t, err)

	// Ann also works at another store; removed from this one, she no longer
	// sees or starts its services
	other := newStore(t, true)
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'staff')`, ann, other.branchID)
	noErr(t, err)
	day, err := a.MyServiceDayOf(ctx, ann, s.at(1, 0, 0).Format("2006-01-02"))
	noErr(t, err)
	if len(day.Orders) != 1 {
		t.Fatalf("Ann's day %d orders", len(day.Orders))
	}
	noErr(t, a.DeleteStaff(ctx, s.branchID, ann, userByLogin(t, s.ownerName)))
	day, err = a.MyServiceDayOf(ctx, ann, s.at(1, 0, 0).Format("2006-01-02"))
	noErr(t, err)
	if len(day.Orders) != 0 || len(day.StaffIDs) != 0 {
		t.Fatalf("removed, Ann still has %d orders %v", len(day.Orders), day.StaffIDs)
	}
	_, err = a.StaffRecordPhoto(ctx, ann, photo)
	wantCode(t, err, "NOT_FOUND")
	wantCode(t, a.LineAction(ctx, o.ID, line.ID, "start", ann, s.staff0()), "NOT_YOUR_LINE")
	// the booking stays with the person's name for the store to hand on
	var user *int64
	var online bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT user_id, online FROM service_staff WHERE id=$1`, s.staff["Ann"]).Scan(&user, &online))
	if user != nil || online {
		t.Fatalf("still signed in as the person: %v %v", user, online)
	}
}

// One phone does not fill a small store (R3, R4): a line names a few of the
// service's own options; a guest books up to four people and eight
// services at a time, holds up to a day of services ahead at a store, and
// moves a booking themselves a few times.
func TestBookingFloodLimits(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	day := s.at(1, 0, 0).Format("2006-01-02")
	many := make([]int64, 41)
	for i := range many {
		many[i] = s.h2
	}
	_, err := a.BookingSlots(ctx, s.slug, app.SlotsInput{From: day, Days: 1, Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.clean,
		OptionIDs: many}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.BookingSlots(ctx, s.slug, app.SlotsInput{From: day, Days: 1, Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.clean,
		OptionIDs: []int64{s.h2 + 1_000_000}}}})
	wantCode(t, err, "OPTIONS_INVALID")
	_, err = a.BookingSlots(ctx, s.slug, app.SlotsInput{From: day, Days: 1, Lines: []app.ServiceLineInput{s.at2(0)}})
	noErr(t, err)

	five := []app.ServiceLineInput{}
	for g := 1; g <= 5; g++ {
		l := s.at2(0)
		l.Guest = g
		five = append(five, l)
	}
	_, err = a.Book(ctx, s.slug, s.phone, uniq("big"), s.input(s.at(1, 10, 0), "", 0, five...))
	wantCode(t, err, "VALIDATION")
	nine := []app.ServiceLineInput{}
	for i := 0; i < 9; i++ {
		nine = append(nine, s.at2(0))
	}
	_, err = a.Book(ctx, s.slug, s.phone, uniq("long"), s.input(s.at(1, 10, 0), "", 0, nine...))
	wantCode(t, err, "VALIDATION")

	// two people for three hours a day: about a day of services ahead, then
	// no more
	pair := func() []app.ServiceLineInput {
		x, y := s.at3(0), s.at3(0)
		y.Guest = 2
		return []app.ServiceLineInput{x, y}
	}
	var first *app.Order
	for i := 1; ; i++ {
		o, err := s.bookAt(t, s.at(i, 10, 0), "", pair()...)
		if err != nil {
			wantCode(t, err, "TOO_MANY_BOOKINGS")
			if i < 4 {
				t.Fatalf("refused after %d bookings of 6 hours", i-1)
			}
			break
		}
		if i > 5 {
			t.Fatal("a sixth booking of 6 hours went in")
		}
		if first == nil {
			first = o
		}
	}

	// moved three times by the guest, then the store moves it
	for i, h := range []int{11, 12, 13, 14} {
		err := a.CustomerMoveService(ctx, s.tokens[first.ID], s.at(1, h, 0))
		if i < 3 {
			noErr(t, err)
		} else {
			wantCode(t, err, "MOVED_ENOUGH")
		}
	}
	later := s.at(1, 14, 0)
	noErr(t, a.MoveService(ctx, first.ID, app.MoveInput{Start: &later}, s.staff0()))
}
