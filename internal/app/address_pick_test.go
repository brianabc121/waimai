package app_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Adding an address starts on the map (docs/ADDRESS_PICK_DESIGN.md): the
// list under the pin is the address book's places around it. These tests
// keep to a spot of their own in the South Pacific, a new one each run, so
// nothing other tests put in the book is near.

type pickShop struct {
	*store
	base app.LatLng
	city string
}

// at moves from the shop's spot by metres east and north.
func (p *pickShop) at(east, north float64) app.LatLng {
	const perDeg = 111320.0
	return app.LatLng{p.base[0] + north/perDeg, p.base[1] + east/(perDeg*math.Cos(p.base[0]*math.Pi/180))}
}

func newPickShop(t *testing.T) *pickShop {
	t.Helper()
	s := newStore(t, false)
	a, ctx := mapsOn(), context.Background()
	p := &pickShop{store: s, base: app.LatLng{-50 - float64(seq.Add(1)%50)/10, -150 + float64(time.Now().UnixNano()%100000)/1000},
		city: uniq("Pick")}
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: p.base[0], Lng: p.base[1]})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', country='Philippines', province='Metro Manila', city=$2
		WHERE id=$1`, s.branchID, p.city)
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 5000, Active: true,
		Polygon: app.Polygon{p.at(-3000, -3000), p.at(3000, -3000), p.at(3000, 3000), p.at(-3000, 3000)}})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	return p
}

// save keeps an address in a customer's book, picked on the map.
func (p *pickShop) save(t *testing.T, customerID int64, phone, name, street, placeID string, at app.LatLng) int64 {
	t.Helper()
	ad, err := testApp.SaveAddress(context.Background(), customerID, 0, app.AddressInput{ContactName: "Ann", Phone: phone,
		PlaceName: name, PlaceAddress: street, PlaceID: placeID, Lat: &at[0], Lng: &at[1], Unit: "18F Unit 1803", Note: "ring twice"})
	noErr(t, err)
	if ad.PlaceID != placeID {
		t.Fatalf("saved place id %q, want %q", ad.PlaceID, placeID)
	}
	return ad.ID
}

// order is a customer's own delivery order to a saved address.
func (p *pickShop) order(t *testing.T, phone string, addressID int64) *app.Order {
	t.Helper()
	a, ctx := mapsOn(), context.Background()
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &addressID,
		Items: []app.QuoteLineInput{{ItemID: p.tea, Qty: 1}}}, phone)
	noErr(t, err)
	out, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, out.AccessToken)
	noErr(t, err)
	return o
}

// deliver takes an order to the door, cash collected in full.
func (p *pickShop) deliver(t *testing.T, o *app.Order) {
	t.Helper()
	deliverCollect(t, p.store, o, o.Totals.Total)
}

func (p *pickShop) bookAt(t *testing.T, line string) *app.BookAddress {
	t.Helper()
	city := p.city
	l, err := testApp.ListBook(context.Background(), app.BookFilter{City: &city, Q: line})
	noErr(t, err)
	for i := range l.Items {
		if l.Items[i].Line == line {
			return &l.Items[i]
		}
	}
	return nil
}

func nearby(t *testing.T, at app.LatLng) []app.AddressHint {
	t.Helper()
	hs, err := testApp.SuggestAddresses(context.Background(), app.AddressAsk{Near: &at})
	noErr(t, err)
	return hs
}

func hintLines(hs []app.AddressHint) string {
	var out []string
	for _, h := range hs {
		out = append(out, h.Line)
	}
	return strings.Join(out, " | ")
}

// A customer's place goes into the book only once the order was delivered,
// and only the place: never the unit, the note, the contact. A place Google
// knows is offered to others after one delivery; a spot with no Google id
// after two different customers had orders delivered there.
func TestCustomerPlaceIntoBook(t *testing.T) {
	p := newPickShop(t)
	ctx := context.Background()
	ann, annPhone := customer(t)
	bob, bobPhone := customer(t)

	tower := uniq("Asten Tower")
	towerAt := p.at(60, 0)
	towerAddr := p.save(t, ann, annPhone, tower, "Yakal St, Makati", "ChIJ-"+tower, towerAt)
	o := p.order(t, annPhone, towerAddr)
	if p.bookAt(t, tower+", Yakal St, Makati") != nil {
		t.Fatal("in the book before it was delivered")
	}
	p.deliver(t, o)
	x := p.bookAt(t, tower+", Yakal St, Makati")
	if x == nil || x.Source != "customer" || x.Customers != 1 || x.Uses != 1 || x.PlaceName != tower || x.PlaceID != "ChIJ-"+tower ||
		!x.Public || x.GoogleAt == nil {
		t.Fatalf("delivered place: %+v", x)
	}
	var stored string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT row_to_json(a)::text FROM address_book a WHERE id=$1`, x.ID).Scan(&stored))
	for _, private := range []string{"Unit 1803", "18F", "ring twice", "Ann", annPhone} {
		if strings.Contains(stored, private) {
			t.Fatalf("the book keeps %q: %s", private, stored)
		}
	}
	if o.PlaceName != tower {
		t.Fatalf("order place name %q", o.PlaceName)
	}

	// Around a point 100 m away: the tower, how far, its id to report it.
	hs := nearby(t, p.at(60, 100))
	if len(hs) != 1 || hs[0].BookID != x.ID || hs[0].DistanceM == nil || *hs[0].DistanceM < 95 || *hs[0].DistanceM > 105 ||
		hs[0].Popular || hs[0].Unit != "" || hs[0].Note != "" || hs[0].Kind != "book" {
		t.Fatalf("nearby: %+v", hs)
	}
	// The same place again is one entry, counted, its name and pin kept.
	towerAgain := p.save(t, ann, annPhone, tower+" Lobby", "Yakal St", "ChIJ-"+tower, p.at(70, 5))
	p.deliver(t, p.order(t, annPhone, towerAgain))
	x = p.bookAt(t, tower+", Yakal St, Makati")
	if x.Uses != 2 || x.Customers != 1 || x.Lat != towerAt[0] || x.PlaceName != tower {
		t.Fatalf("same place twice: %+v", x)
	}

	// A spot with no Google id: one customer's house until a second customer goes there.
	lane := uniq("12 Quiet Lane")
	laneAt := p.at(-300, 200)
	annLane := p.save(t, ann, annPhone, lane, "", "", laneAt)
	p.deliver(t, p.order(t, annPhone, annLane))
	p.deliver(t, p.order(t, annPhone, annLane))
	y := p.bookAt(t, lane)
	if y == nil || y.Customers != 1 || y.Uses != 2 || y.Public {
		t.Fatalf("one customer's spot: %+v", y)
	}
	if strings.Contains(hintLines(nearby(t, laneAt)), lane) {
		t.Fatal("one customer's spot offered to others")
	}
	// nor is it offered from the book to staff typing at an order desk (the
	// store's own deliveries are, as always: they are the store's customers)
	hs, err := testApp.AddressHints(ctx, p.branchID, 0, lane, "")
	noErr(t, err)
	for _, h := range hs {
		if h.Kind == "book" && h.Line == lane {
			t.Fatalf("the book offers one customer's spot to staff: %+v", hs)
		}
	}
	bobLane := p.save(t, bob, bobPhone, lane, "", "", p.at(-302, 201))
	p.deliver(t, p.order(t, bobPhone, bobLane))
	y = p.bookAt(t, lane)
	if y.Customers != 2 || !y.Public || !strings.Contains(hintLines(nearby(t, laneAt)), lane) {
		t.Fatalf("two customers' spot: %+v", y)
	}

	// Cancelled and refused orders put nothing in.
	gone := uniq("Nowhere Plaza")
	goneAddr := p.save(t, bob, bobPhone, gone, "1 Nowhere Rd", "ChIJ-"+gone, p.at(500, 500))
	o = p.order(t, bobPhone, goneAddr)
	_, err = testApp.Reject(ctx, o.ID, o.Version, "busy", p.staff)
	noErr(t, err)
	if p.bookAt(t, gone+", 1 Nowhere Rd") != nil {
		t.Fatal("a refused order's place went into the book")
	}

	// Q15: thirty days after anybody last chose it, Google's part is not offered.
	_, err = testApp.DB.Exec(ctx, `UPDATE address_book SET google_at = now() - interval '31 days' WHERE id=$1`, x.ID)
	noErr(t, err)
	if strings.Contains(hintLines(nearby(t, towerAt)), tower) {
		t.Fatal("a place chosen 31 days ago is still offered")
	}
	p.deliver(t, p.order(t, annPhone, towerAddr))
	if !strings.Contains(hintLines(nearby(t, towerAt)), tower) {
		t.Fatal("chosen again, the place is offered again")
	}

	// Closing the account takes the customer out of the counts.
	noErr(t, testApp.CloseAccount(ctx, bob, "注销"))
	if y = p.bookAt(t, lane); y.Customers != 1 || y.Public {
		t.Fatalf("after closing an account: %+v", y)
	}
}

// The list under the pin: within a kilometre, nearest first, at most twelve,
// what people use often marked; never a held place.
func TestNearbyBook(t *testing.T) {
	p := newPickShop(t)
	ctx := context.Background()
	region := app.AddrRegion{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: p.city}
	add := func(line string, at app.LatLng) int64 {
		t.Helper()
		x, err := testApp.SaveBookAddress(ctx, adminActor(t), 0, app.BookInput{AddrRegion: region, Line: line, Lat: at[0], Lng: at[1]})
		noErr(t, err)
		return x.ID
	}
	tag := uniq("N")
	far := add(tag+" far", p.at(0, 1100))
	for i := 14; i >= 1; i-- {
		add(tag+" "+strings.Repeat("x", i), p.at(float64(i*60), 0))
	}
	hs := nearby(t, p.base)
	if len(hs) != 12 || hs[0].Line != tag+" x" || hs[11].Line != tag+" "+strings.Repeat("x", 12) {
		t.Fatalf("nearest twelve: %s", hintLines(hs))
	}
	for i, h := range hs {
		if h.BookID == far || h.DistanceM == nil || (i > 0 && *h.DistanceM < *hs[i-1].DistanceM) || h.Lat == nil {
			t.Fatalf("order or distance: %+v", hs)
		}
	}
	// used three times: popular
	_, err := testApp.DB.Exec(ctx, `UPDATE address_book SET uses = 3 WHERE id=$1`, hs[1].BookID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE address_book SET held = true WHERE id=$1`, hs[0].BookID)
	noErr(t, err)
	hs = nearby(t, p.base)
	if hs[0].Line != tag+" xx" || !hs[0].Popular || hs[1].Popular {
		t.Fatalf("held and popular: %s %+v", hintLines(hs), hs[0])
	}
	// one letter typed reads nothing; a point that is not one reads nothing
	for _, ask := range []app.AddressAsk{{Q: "x", Near: &p.base}, {Near: &app.LatLng{999, 0}}} {
		hs, err := testApp.SuggestAddresses(ctx, ask)
		noErr(t, err)
		if len(hs) != 0 {
			t.Fatalf("%+v: %s", ask, hintLines(hs))
		}
	}
	// typed words near a point say how far each is
	hs, err = testApp.SuggestAddresses(ctx, app.AddressAsk{Q: tag + " far", Near: &p.base})
	noErr(t, err)
	if len(hs) == 0 || hs[0].BookID != far || hs[0].DistanceM == nil || *hs[0].DistanceM < 1090 || *hs[0].DistanceM > 1110 {
		t.Fatalf("search near a point: %+v", hs)
	}
}

// "Is this place wrong?": three customers' reports hold a place until the
// platform checked it.
func TestAddressReport(t *testing.T) {
	p := newPickShop(t)
	ctx := context.Background()
	region := app.AddrRegion{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: p.city}
	x, err := testApp.SaveBookAddress(ctx, adminActor(t), 0, app.BookInput{AddrRegion: region, Line: uniq("Wrong Tower"),
		Lat: p.base[0], Lng: p.base[1]})
	noErr(t, err)
	c1, _ := customer(t)
	c2, _ := customer(t)
	c3, _ := customer(t)

	wantCode(t, testApp.ReportBookAddress(ctx, c1, x.ID, app.BookReportInput{Reason: "bad"}), "VALIDATION")
	wantCode(t, testApp.ReportBookAddress(ctx, c1, x.ID, app.BookReportInput{Reason: "other", Note: strings.Repeat("长", 201)}), "VALIDATION")
	there := p.at(30, 30)
	noErr(t, testApp.ReportBookAddress(ctx, c1, x.ID, app.BookReportInput{Reason: "place", Lat: &there[0], Lng: &there[1]}))
	// a second report by the same customer replaces the first
	noErr(t, testApp.ReportBookAddress(ctx, c1, x.ID, app.BookReportInput{Reason: "name", Note: "it is called Right Tower"}))
	noErr(t, testApp.ReportBookAddress(ctx, c2, x.ID, app.BookReportInput{Reason: "gone"}))
	if hs := nearby(t, p.base); len(hs) != 1 {
		t.Fatalf("two reports do not hold it: %+v", hs)
	}
	noErr(t, testApp.ReportBookAddress(ctx, c3, x.ID, app.BookReportInput{Reason: "other"}))
	if hs := nearby(t, p.base); len(hs) != 0 {
		t.Fatalf("three reports hold it: %+v", hs)
	}
	// what is not offered cannot be reported
	if err := testApp.ReportBookAddress(ctx, c3, x.ID, app.BookReportInput{Reason: "other"}); err != app.ErrNotFound {
		t.Fatalf("report of a held place: %v", err)
	}

	// The platform's page lists it to check, with the reports, and who sent them is not said.
	city := p.city
	l, err := testApp.ListBook(ctx, app.BookFilter{City: &city, Check: true})
	noErr(t, err)
	if l.Total != 1 || l.Items[0].ID != x.ID || !l.Items[0].Held || l.Items[0].Reports != 3 || l.Items[0].Public {
		t.Fatalf("to check: %+v", l.Items)
	}
	rs, err := testApp.BookReports(ctx, x.ID)
	noErr(t, err)
	if len(rs) != 3 || rs[0].Status != "open" {
		t.Fatalf("reports: %+v", rs)
	}
	var named bool
	for _, r := range rs {
		named = named || (r.Reason == "name" && r.Note == "it is called Right Tower" && r.Lat == nil)
	}
	if !named {
		t.Fatalf("the replaced report: %+v", rs)
	}
	y, err := testApp.CheckBookAddress(ctx, adminActor(t), x.ID)
	noErr(t, err)
	if y.Held || y.Reports != 0 || !y.Public || len(nearby(t, p.base)) != 1 {
		t.Fatalf("checked: %+v", y)
	}
	if l, _ = testApp.ListBook(ctx, app.BookFilter{City: &city, Check: true}); l.Total != 0 {
		t.Fatalf("still to check: %+v", l.Items)
	}

	// Ten reports a day each.
	for i := 0; i < 9; i++ {
		z, err := testApp.SaveBookAddress(ctx, adminActor(t), 0, app.BookInput{AddrRegion: region, Line: uniq("Spam Tower"),
			Lat: p.base[0], Lng: p.base[1]})
		noErr(t, err)
		noErr(t, testApp.ReportBookAddress(ctx, c1, z.ID, app.BookReportInput{Reason: "other"}))
	}
	wantCode(t, testApp.ReportBookAddress(ctx, c1, x.ID, app.BookReportInput{Reason: "other"}), "REPORT_LIMIT")
	noErr(t, testApp.ReportBookAddress(ctx, c2, x.ID, app.BookReportInput{Reason: "other"}))
}

// The label "父母家" (Q10) is one of the four; others are refused.
func TestAddressParentsLabel(t *testing.T) {
	ctx := context.Background()
	id, phone := customer(t)
	at := app.LatLng{14.55, 121.02}
	in := app.AddressInput{ContactName: "陈志明", Title: "mr", Phone: phone, PlaceName: "Legaspi Park Tower", Lat: &at[0], Lng: &at[1],
		Unit: "8F", Label: "parents"}
	ad, err := testApp.SaveAddress(ctx, id, 0, in)
	noErr(t, err)
	if ad.Label != "parents" {
		t.Fatalf("label %q", ad.Label)
	}
	in.Label = "uncle"
	_, err = testApp.SaveAddress(ctx, id, ad.ID, in)
	wantCode(t, err, "VALIDATION")
}
