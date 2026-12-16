package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 11: the address book and the desk's hints (B27).

// B27-3: a drop at the address book's pin counts for the place, though the
// order's own pin was off: the place is not reported for it.
func TestReviewB11DropByBookPin(t *testing.T) {
	p := placeShop(t)
	_, phone1 := customer(t)
	_, phone2 := customer(t)
	line := uniq("Greenbelt 3, Legazpi St ")
	p.staffOrder(t, phone1, line, "paste", p.at(0, 1000))
	// another number pins the same place 400 m off; the rider hands it over at the place
	o := p.staffOrder(t, phone2, line, "paste", p.at(0, 1400)).Order
	at := p.at(20, 1010)
	p.deliverAt(t, o, &at, 15)
	if drops, rep := bookOf(t, p.branchID, line); drops != 1 || rep != 0 {
		t.Fatalf("handed over at the book's pin: %d drops, %d reports", drops, rep)
	}
}

// B27-11: an order whose line has its unit in it too finds its entry.
func TestReviewB11DropUnitInLine(t *testing.T) {
	p := placeShop(t)
	ctx, a := context.Background(), mapsOn()
	_, phone := customer(t)
	place := uniq("Trump Tower Century City ")
	pin := p.at(0, 900)
	m := app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "4001 " + place, AddressUnit: "4001", Lat: &pin[0], Lng: &pin[1], PinSource: "paste"}
	out, err := a.PlaceStaffOrder(ctx, p.branchID, p.staff, uniq("k"), app.StaffOrderInput{Member: m,
		ServiceType: "delivery", Items: []app.StaffLine{{ItemID: p.tea, Qty: 1}}})
	noErr(t, err)
	at := p.at(10, 910)
	p.deliverAt(t, out.Order, &at, 15)
	if drops, rep := bookOf(t, p.branchID, place); drops != 1 || rep != 0 {
		t.Fatalf("the entry without the unit: %d drops, %d reports", drops, rep)
	}
}

// B27-10: a building taken out of an entry's line makes it the compound's
// own: its pin is no longer "the compound's".
func TestReviewB11BookBuildingTakenOut(t *testing.T) {
	p := placeShop(t)
	ctx, a := context.Background(), mapsOn()
	_, phone := customer(t)
	base := uniq("雨杉路") + "號"
	gate := p.at(0, 1000)
	p.staffOrder(t, phone, base+"5棟", "compound", gate)
	es := entriesOf(t, p.branchID, base)
	if len(es) != 1 || es[0].pin != "compound" {
		t.Fatalf("entries %+v", es)
	}
	var r app.AddrRegion
	noErr(t, a.DB.QueryRow(ctx, `SELECT country_code, country, province, city FROM address_book WHERE id=$1`, es[0].id).
		Scan(&r.CountryCode, &r.Country, &r.Province, &r.City))
	_, err := a.SaveBookAddress(ctx, adminActor(t), es[0].id, app.BookInput{AddrRegion: r, Line: base, Lat: es[0].lat, Lng: es[0].lng})
	noErr(t, err)
	es = entriesOf(t, p.branchID, base)
	if len(es) != 1 || es[0].building != "" || es[0].pin != "" {
		t.Fatalf("the building taken out: %+v", es)
	}
}

// B27-12: a number's own place cut off its four is still offered from the
// address book.
func TestReviewB11HintsMineCut(t *testing.T) {
	p := placeShop(t)
	ctx, a := context.Background(), mapsOn()
	_, phone := customer(t)
	w := word("tw")
	var lines []string
	for i := range 6 {
		l := fmt.Sprintf("%s Tower %c, Makati", w, 'A'+i)
		lines = append(lines, l)
		p.staffOrder(t, phone, l, "paste", p.at(100*float64(i), 1000))
	}
	hs, err := a.AddressHints(ctx, p.branchID, 0, w, phone)
	noErr(t, err)
	mine, found := 0, map[string]string{}
	for _, h := range hs {
		if h.Kind == "mine" {
			mine++
		}
		found[h.Line] = h.Kind
	}
	if mine != 4 {
		t.Fatalf("the number's own: %d (%+v)", mine, hs)
	}
	for _, l := range lines {
		if found[l] == "" {
			t.Fatalf("%q not offered at all: %+v", l, hs)
		}
	}
}
