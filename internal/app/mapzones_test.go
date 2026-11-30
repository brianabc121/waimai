package app_test

import (
	"context"
	"math"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

var mapOrigin = app.LatLng{14.55, 121.02}

// m moves from the test origin by metres east and north.
func m(east, north float64) app.LatLng {
	const perDeg = 111320.0
	return app.LatLng{mapOrigin[0] + north/perDeg, mapOrigin[1] + east/(perDeg*math.Cos(mapOrigin[0]*math.Pi/180))}
}

func box(x0, y0, x1, y1 float64) app.Polygon {
	return app.Polygon{m(x0, y0), m(x1, y0), m(x1, y1), m(x0, y1)}
}

// mapsOn is the test app as where the platform has a map key. The test
// database has none, so once an earlier test's job has read the saved keys
// again (freshSettings) testApp itself has the map off.
func mapsOn() *app.App {
	on := *testApp
	on.MapsOff = false
	return &on
}

func (s *store) quoteAt(service string, p app.LatLng) (*app.Quote, error) {
	return mapsOn().CreateQuote(context.Background(), s.slug, app.QuoteInput{ServiceType: service, Lat: &p[0], Lng: &p[1],
		Items: s.cart()}, "+639170000001")
}

func TestMapZones(t *testing.T) {
	s := newStore(t, true)
	a, ctx := mapsOn(), context.Background()

	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: 95, Lng: 0})
	wantCode(t, err, "VALIDATION")
	store := m(500, 500)
	b, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1], Address: "1 Map St"})
	noErr(t, err)
	if b.Lat == nil || *b.Lat != store[0] || b.Address != "1 Map St" || b.ZoneMode != "list" || b.ZoneToleranceM != 200 {
		t.Fatalf("branch after location: %+v", b)
	}
	// The region read off the map is kept with the location: it stays while
	// the store stays, and goes when the store moves without a new one.
	_, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1], Region: &app.Region{CountryCode: "PHL"}})
	wantCode(t, err, "VALIDATION")
	b, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1],
		Region: &app.Region{CountryCode: "ph", Country: "Philippines", Province: "Metro Manila", City: " Makati ", District: "Bel-Air", PostalCode: "1209"}})
	noErr(t, err)
	if b.CountryCode != "PH" || b.Country != "Philippines" || b.Province != "Metro Manila" || b.City != "Makati" || b.District != "Bel-Air" || b.PostalCode != "1209" || b.Address != "1 Map St" {
		t.Fatalf("region after location: %+v", b)
	}
	b, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1]})
	noErr(t, err)
	if b.CountryCode != "PH" || b.City != "Makati" {
		t.Fatalf("region lost though the store did not move: %+v", b)
	}
	if b.Currency != "PHP" {
		t.Fatalf("currency of a store in the Philippines: %q", b.Currency)
	}
	// The store's money follows its country, and an unknown country keeps it.
	b, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1], Region: &app.Region{CountryCode: "SG", Country: "Singapore"}})
	noErr(t, err)
	if b.Currency != "SGD" {
		t.Fatalf("currency after moving to Singapore: %q", b.Currency)
	}
	b, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1], Region: &app.Region{CountryCode: "AQ"}})
	noErr(t, err)
	if b.Currency != "SGD" {
		t.Fatalf("currency changed for a country without one: %q", b.Currency)
	}
	b, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1], Region: &app.Region{CountryCode: "PH", Country: "Philippines", City: "Makati"}})
	noErr(t, err)
	moved := m(5000, 5000)
	b, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: moved[0], Lng: moved[1]})
	noErr(t, err)
	if b.CountryCode != "" || b.City != "" || b.Currency != "PHP" {
		t.Fatalf("stale region kept after the store moved: %+v", b)
	}
	_, err = a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1]})
	noErr(t, err)
	// Customers can no longer be made to pick an area from a list.
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "list", ZoneToleranceM: 200})
	wantCode(t, err, "VALIDATION")

	// Outlines are validated.
	eta := 25
	near := app.ZoneInput{Name: "near", Fee: 4900, MinOrder: 20000, Active: true, Polygon: box(0, 0, 1000, 1000),
		Color: "#2a78d6", EtaMinutes: &eta}
	bow := near
	bow.Polygon = app.Polygon{m(0, 0), m(1000, 1000), m(1000, 0), m(0, 1000)}
	_, err = a.SaveZone(ctx, s.branchID, 0, bow)
	wantCode(t, err, "ZONE_SELF_INTERSECTS")
	far := near
	far.Polygon = box(50000, 0, 51000, 1000)
	_, err = a.SaveZone(ctx, s.branchID, 0, far)
	wantCode(t, err, "VALIDATION")
	badColor := near
	badColor.Color = "blue"
	_, err = a.SaveZone(ctx, s.branchID, 0, badColor)
	wantCode(t, err, "VALIDATION")

	nearID, err := a.SaveZone(ctx, s.branchID, 0, near)
	noErr(t, err)
	// "wide" overlaps near's right half and leaves a 50 m gap to "east".
	wideID, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "wide", Fee: 9900, Active: true,
		Polygon: box(500, 0, 2000, 1000)})
	noErr(t, err)
	eastID, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "east", Fee: 12900, Active: true,
		Polygon: box(2050, 0, 3000, 1000)})
	noErr(t, err)

	// The priority order must name every zone exactly once.
	wantCode(t, a.ReorderZones(ctx, s.branchID, []int64{nearID, wideID}), "VALIDATION")
	wantCode(t, a.ReorderZones(ctx, s.branchID, []int64{nearID, nearID, wideID, eastID}), "VALIDATION")
	noErr(t, a.ReorderZones(ctx, s.branchID, []int64{nearID, wideID, eastID, s.zoneID}))

	menu, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	if len(menu.Zones) != 4 || menu.Zones[0].ID != nearID || len(menu.Zones[0].Polygon) != 4 ||
		menu.Zones[0].Color != "#2a78d6" || *menu.Zones[0].EtaMinutes != 25 || menu.Zones[3].Polygon == nil ||
		len(menu.Zones[3].Polygon) != 0 {
		t.Fatalf("zones: %+v", menu.Zones)
	}

	// Still in list mode: the pin is ignored and the chosen zone is used.
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Lat: &store[0],
		Lng: &store[1], Items: s.cart()}, "")
	noErr(t, err)
	if q.ZoneName != "Z" || q.Totals.DeliveryFee != 6900 {
		t.Fatalf("list mode quote: %+v", q)
	}

	b, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 200})
	noErr(t, err)
	if b.ZoneMode != "map" {
		t.Fatalf("zone mode: %+v", b)
	}

	// Map mode: a zone id from the browser means nothing without a pin.
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: s.cart()}, "")
	wantCode(t, err, "OUT_OF_ZONE")
	// ... and is ignored with one: the pin is inside "near", the id says "east".
	p := m(200, 500)
	q, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &eastID, Lat: &p[0], Lng: &p[1],
		Items: s.cart()}, "")
	noErr(t, err)
	if q.ZoneName != "near" || q.Totals.DeliveryFee != 4900 || q.ZoneDistanceM != nil {
		t.Fatalf("pin inside near: %+v", q)
	}

	fee := func(name string, at app.LatLng, zone string, want int64, dist int) {
		t.Helper()
		q, err := s.quoteAt("delivery", at)
		noErr(t, err)
		got := 0
		if q.ZoneDistanceM != nil {
			got = *q.ZoneDistanceM
		}
		if q.ZoneName != zone || q.Totals.DeliveryFee != want || got != dist {
			t.Fatalf("%s: zone %q fee %d distance %d, want %q %d %d", name, q.ZoneName, q.Totals.DeliveryFee, got, zone, want, dist)
		}
	}
	fee("overlap goes to the earlier zone", m(750, 500), "near", 4900, 0)
	fee("only in wide", m(1500, 500), "wide", 9900, 0)
	fee("gap, nearer to wide", m(2010, 500), "wide", 9900, 10)
	fee("gap, nearer to east", m(2040, 500), "east", 12900, 10)
	fee("outside the outer edge, within tolerance", m(-150, 500), "near", 4900, 150)
	_, err = s.quoteAt("delivery", m(-400, 500))
	wantCode(t, err, "OUT_OF_ZONE")
	// Pickup needs no pin.
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: s.cart()}, "")
	noErr(t, err)

	loc, err := a.Locate(ctx, s.slug, m(-400, 500)[0], m(-400, 500)[1])
	noErr(t, err)
	if loc.Zone != nil || loc.Nearest == nil || loc.Nearest.Name != "near" || loc.Nearest.DistanceM != 400 {
		t.Fatalf("locate out of range: %+v %+v", loc, loc.Nearest)
	}
	loc, err = a.Locate(ctx, s.slug, m(2010, 500)[0], m(2010, 500)[1])
	noErr(t, err)
	if loc.Zone == nil || loc.Zone.Name != "wide" || loc.DistanceM != 10 {
		t.Fatalf("locate in the gap: %+v", loc)
	}

	// Reordering changes who owns the overlap; an old quote must be confirmed again.
	old, err := s.quoteAt("delivery", m(750, 500))
	noErr(t, err)
	noErr(t, a.ReorderZones(ctx, s.branchID, []int64{wideID, nearID, eastID, s.zoneID}))
	fee("overlap after reordering", m(750, 500), "wide", 9900, 0)
	in := app.PlaceOrderInput{QuoteID: old.ID, CustomerName: "Ann", AddressLine: "1 Main St"}
	_, err = a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), in)
	wantCode(t, err, "QUOTE_CHANGED")

	// A disabled zone steps aside: the zone below takes the overlap.
	_, err = a.SaveZone(ctx, s.branchID, wideID, app.ZoneInput{Name: "wide", Fee: 9900, Active: false,
		Polygon: box(500, 0, 2000, 1000)})
	noErr(t, err)
	fee("overlap with wide disabled", m(750, 500), "near", 4900, 0)

	// Zero tolerance: strictly inside or nothing.
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = s.quoteAt("delivery", m(-10, 500))
	wantCode(t, err, "OUT_OF_ZONE")
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 501})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 200})
	noErr(t, err)

	// The order remembers the pin and how far outside the outline it was.
	at := m(-150, 500)
	q, err = s.quoteAt("delivery", at)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"),
		app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.ZoneName != "near" || o.DestLat == nil || *o.DestLat != at[0] || *o.DestLng != at[1] ||
		o.ZoneDistanceM == nil || *o.ZoneDistanceM != 150 {
		t.Fatalf("order location: %+v", o)
	}

	// Deleting a zone keeps history.
	noErr(t, a.DeleteZone(ctx, s.branchID, eastID))
	wantCode(t, a.DeleteZone(ctx, s.branchID, eastID), "NOT_FOUND")
	other := newStore(t, true)
	wantCode(t, a.DeleteZone(ctx, other.branchID, nearID), "NOT_FOUND")
	_, err = a.SaveZone(ctx, other.branchID, nearID, near)
	wantCode(t, err, "NOT_FOUND")
	o, err = a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.ZoneName != "near" {
		t.Fatalf("order after zone changes: %+v", o)
	}

	// Where the platform has no map key there is no pin: the area named in
	// the request is used, and the outlines stay.
	off := *a
	off.MapsOff = true
	zid := s.zoneID
	lq, err := off.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &zid, Items: s.cart()}, "+639170000001")
	noErr(t, err)
	if lq.ZoneName != "Z" {
		t.Fatalf("without a map: %+v", lq)
	}
	menu, err = a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	if len(menu.Zones) != 3 || len(menu.Zones[0].Polygon) != 4 {
		t.Fatalf("zones afterwards: %+v", menu.Zones)
	}
}

// Without a platform map key customers cannot pin an address: a store that
// was switched to the map still sells by zone list.
func TestMapModeNeedsPlatformKey(t *testing.T) {
	s := newStore(t, true)
	a, ctx := mapsOn(), context.Background()
	store := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1]})
	noErr(t, err)
	id, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "drawn", Fee: 1000, Active: true, Polygon: box(0, 0, 1000, 1000)})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 200})
	noErr(t, err)

	off := *a
	off.MapsOff = true
	sf, err := off.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Branch.ZoneMode != "list" {
		t.Fatalf("storefront zone mode = %q, want list", sf.Branch.ZoneMode)
	}
	in := app.QuoteInput{ServiceType: "delivery", ZoneID: &id, Items: s.cart()}
	_, err = off.CreateQuote(ctx, s.slug, in, "+639170000001")
	noErr(t, err)
	_, err = a.CreateQuote(ctx, s.slug, in, "+639170000001")
	wantCode(t, err, "OUT_OF_ZONE") // with a key the pin is required

}

// Cutting an overlap reshapes several zones at once: all are saved or none.
func TestZoneBatch(t *testing.T) {
	s := newStore(t, true)
	a, ctx := testApp, context.Background()
	store := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: store[0], Lng: store[1]})
	noErr(t, err)
	old, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "old", Fee: 1000, Active: true, Polygon: box(0, 0, 1000, 1000)})
	noErr(t, err)

	// The new zone takes the right half; the old one keeps the left, and a
	// second piece is saved as a zone of its own.
	batch := app.ZoneBatch{Zones: []app.ZoneChange{
		{ID: old, ZoneInput: app.ZoneInput{Name: "old", Fee: 1000, Active: true, Polygon: box(0, 0, 500, 1000)}},
		{ZoneInput: app.ZoneInput{Name: "new", Fee: 2000, Active: true, Polygon: box(500, 0, 1500, 1000)}},
		{ZoneInput: app.ZoneInput{Name: "old-2", Fee: 1000, Active: true, Polygon: box(1500, 0, 1800, 1000)}},
	}}
	ids, err := a.SaveZones(ctx, s.branchID, batch)
	noErr(t, err)
	if len(ids) != 3 || ids[0] != old || ids[1] == 0 || ids[2] == 0 {
		t.Fatalf("ids = %v", ids)
	}
	menu, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	shape := map[string]int{}
	for _, z := range menu.Zones {
		shape[z.Name] = len(z.Polygon)
	}
	if shape["old"] != 4 || shape["new"] != 4 || shape["old-2"] != 4 {
		t.Fatalf("zones after the batch: %v", shape)
	}

	// One bad outline leaves everything as it was.
	bad := app.ZoneBatch{Zones: []app.ZoneChange{
		{ID: old, ZoneInput: app.ZoneInput{Name: "renamed", Fee: 1000, Active: true, Polygon: box(0, 0, 400, 1000)}},
		{ZoneInput: app.ZoneInput{Name: "bow", Fee: 1, Active: true, Polygon: app.Polygon{m(0, 0), m(1000, 1000), m(1000, 0), m(0, 1000)}}},
	}, Delete: []int64{ids[2]}}
	_, err = a.SaveZones(ctx, s.branchID, bad)
	wantCode(t, err, "ZONE_SELF_INTERSECTS")
	menu, err = a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	names := map[string]bool{}
	for _, z := range menu.Zones {
		names[z.Name] = true
	}
	if names["renamed"] || names["bow"] || !names["old"] || !names["old-2"] {
		t.Fatalf("a failed batch changed something: %v", names)
	}

	// Undo: put the old outline back and drop the piece that was split off.
	_, err = a.SaveZones(ctx, s.branchID, app.ZoneBatch{Zones: []app.ZoneChange{
		{ID: old, ZoneInput: app.ZoneInput{Name: "old", Fee: 1000, Active: true, Polygon: box(0, 0, 1000, 1000)}},
	}, Delete: []int64{ids[2]}})
	noErr(t, err)
	_, err = a.SaveZones(ctx, s.branchID, app.ZoneBatch{Delete: []int64{ids[2]}})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.SaveZones(ctx, s.branchID, app.ZoneBatch{})
	wantCode(t, err, "VALIDATION")
}
