package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/ADDRESS_UNIT_DESIGN.md section 7: a unit typed into the address line
// as well as its own box stays out of the book, staff order or customer's.
func TestBookDropsUnit(t *testing.T) {
	p := placeShop(t)
	ctx := context.Background()
	_, phone := customer(t)

	// the desk: "4001 Trump Tower …" with 4001 in the unit box too
	tag := uniq("Trump Tower ")
	at := p.at(0, 1000)
	m := app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "4001 " + tag, AddressUnit: "4001", Lat: &at[0], Lng: &at[1], PinSource: "map"}
	_, err := mapsOn().PlaceStaffOrder(ctx, p.branchID, p.staff, uniq("k"), app.StaffOrderInput{Member: m,
		ServiceType: "delivery", Items: []app.StaffLine{{ItemID: p.tea, Qty: 1}}})
	noErr(t, err)
	if p.bookAt(t, tag) == nil || p.bookAt(t, "4001 "+tag) != nil {
		t.Fatalf("staff order: the book has %q, want %q", hintLines(nearby(t, at)), tag)
	}

	// a building's own number is not taken for the unit
	avida := uniq("Avida Tower ") + " 2"
	at2 := p.at(300, 1000)
	m = app.MemberInput{Phone: phone, Source: "wechat", AddressLine: avida, AddressUnit: "2", Lat: &at2[0], Lng: &at2[1], PinSource: "map"}
	_, err = mapsOn().PlaceStaffOrder(ctx, p.branchID, p.staff, uniq("k"), app.StaffOrderInput{Member: m,
		ServiceType: "delivery", Items: []app.StaffLine{{ItemID: p.tea, Qty: 1}}})
	noErr(t, err)
	if p.bookAt(t, avida) == nil {
		t.Fatalf("staff order: %q not in the book as it was", avida)
	}

	// a customer's own order, the unit typed with the place's name
	cust, custPhone := customer(t)
	tower := uniq("Asten Tower")
	towerAt := p.at(600, 0)
	ad, err := testApp.SaveAddress(ctx, cust, 0, app.AddressInput{ContactName: "Ann", Phone: custPhone,
		PlaceName: "1803 " + tower, PlaceAddress: "Yakal St, Makati", PlaceID: "ChIJ-" + tower, Lat: &towerAt[0], Lng: &towerAt[1], Unit: "1803"})
	noErr(t, err)
	o := p.order(t, custPhone, ad.ID)
	p.deliver(t, o)
	if p.bookAt(t, tower+", Yakal St, Makati") == nil {
		t.Fatalf("customer order: the book has %q", hintLines(nearby(t, towerAt)))
	}
}
