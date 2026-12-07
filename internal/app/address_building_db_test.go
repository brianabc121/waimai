package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/ADDRESS_UNIT_DESIGN.md section 20: a building of a compound is part
// of the address. The book keeps one entry a building beside the compound's;
// a building whose pin is still the compound's goes where the first rider
// handed an order over (Q5), and nothing else moves by itself.

type bookRow struct {
	id                  int64
	line, building, pin string
	lat, lng            float64
	drops, reports      int
}

// entriesOf: the book's entries of the compound base in the store's region, the compound's first.
func entriesOf(t *testing.T, branchID int64, base string) []bookRow {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT a.id, a.line, a.building, a.pin_from, a.lat, a.lng, a.drops,
		(SELECT count(*) FROM address_book_reports r WHERE r.book_id = a.id AND r.reason = 'drop' AND r.status = 'open')
		FROM address_book a JOIN branches b ON b.id = $1
		WHERE a.country_code = b.country_code AND a.province = b.province AND a.city = b.city AND a.base_key = addr_key($2)
		ORDER BY a.building_key, a.id`, branchID, base)
	noErr(t, err)
	defer rows.Close()
	var out []bookRow
	for rows.Next() {
		var r bookRow
		noErr(t, rows.Scan(&r.id, &r.line, &r.building, &r.pin, &r.lat, &r.lng, &r.drops, &r.reports))
		out = append(out, r)
	}
	noErr(t, rows.Err())
	return out
}

func TestBuildingBook(t *testing.T) {
	p := placeShop(t)
	ctx, a := context.Background(), mapsOn()
	_, phone1 := customer(t)
	_, phone2 := customer(t)
	_, phone3 := customer(t)
	gate := p.at(0, 1000)
	base := uniq("雨杉路") + "號"

	// the compound, then two of its buildings with the compound's pin (a place without them chosen)
	p.staffOrder(t, phone1, base, "google", gate)
	o5 := p.staffOrder(t, phone2, base+"5棟", "compound", gate).Order
	p.staffOrder(t, phone3, base+"6棟", "compound", gate)
	es := entriesOf(t, p.branchID, base)
	if len(es) != 3 || es[0].building != "" || es[0].pin != "" || es[1].building != "5棟" || es[1].pin != "compound" ||
		es[2].building != "6棟" || es[2].pin != "compound" || es[1].line != base+"5棟" {
		t.Fatalf("entries: %+v", es)
	}

	// however the building is written, the desk is offered its own entry first, the compound's
	// after it, and no other building of the compound
	hs, err := a.AddressHints(ctx, p.branchID, 0, base+"五栋", "")
	noErr(t, err)
	var books []app.AddressHint
	for _, h := range hs {
		if h.Kind == "book" {
			books = append(books, h)
		}
	}
	if len(books) != 2 || books[0].Line != base+"5棟" || books[0].Pin != "compound" || books[1].Line != base {
		t.Fatalf("hints for 五栋: %+v", books)
	}
	// typed without a building: the compound and its buildings
	hs, err = a.AddressHints(ctx, p.branchID, 0, base, "")
	noErr(t, err)
	n := 0
	for _, h := range hs {
		if h.Kind == "book" && strings.HasPrefix(h.Line, base) {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("hints for the compound: %+v", hs)
	}

	// the first rider at 5棟, 300 m from the gate: that is where 5棟 is; no report, the compound's entry as it was
	at5 := p.at(0, 1300)
	p.deliverAt(t, o5, &at5, 15)
	es = entriesOf(t, p.branchID, base)
	if es[1].pin != "" || !near(es[1].lat, at5[0]) || !near(es[1].lng, at5[1]) || es[1].drops != 1 || es[1].reports != 0 ||
		!near(es[0].lat, gate[0]) || es[0].reports != 0 || es[2].pin != "compound" {
		t.Fatalf("after the first drop at 5棟: %+v", es)
	}
	hs, err = a.AddressHints(ctx, p.branchID, 0, base+"5棟", "")
	noErr(t, err)
	if len(hs) == 0 || hs[0].Line != base+"5棟" || hs[0].Pin == "compound" || !near(*hs[0].Lat, at5[0]) {
		t.Fatalf("5棟 placed: %+v", hs)
	}

	// from now on nothing moves by itself: a drop 400 m off 5棟 is reported, on 5棟's entry
	_, phone4 := customer(t)
	o := p.staffOrder(t, phone4, base+"5棟", "book", at5).Order
	off := p.at(0, 1700)
	p.deliverAt(t, o, &off, 15)
	es = entriesOf(t, p.branchID, base)
	if !near(es[1].lat, at5[0]) || es[1].reports != 1 || es[0].reports != 0 {
		t.Fatalf("a drop off 5棟: %+v", es)
	}

	// a drop further than a building can be from its compound: not taken for 6棟
	_, phone5 := customer(t)
	o = p.staffOrder(t, phone5, base+"6棟", "compound", gate).Order
	far := p.at(0, 2500)
	p.deliverAt(t, o, &far, 15)
	es = entriesOf(t, p.branchID, base)
	if es[2].pin != "compound" || !near(es[2].lat, gate[0]) || es[2].reports != 1 {
		t.Fatalf("a drop 1.5 km off: %+v", es)
	}

	// a building said in the unit ("7栋1203室") is an entry of the compound, with the order's own pin
	_, phone6 := customer(t)
	m := app.MemberInput{Phone: phone6, Source: "wechat", AddressLine: base, AddressUnit: "7栋1203室", Lat: &off[0], Lng: &off[1], PinSource: "staff"}
	_, err = a.PlaceStaffOrder(ctx, p.branchID, p.staff, uniq("k"), app.StaffOrderInput{Member: m, ServiceType: "delivery",
		Items: []app.StaffLine{{ItemID: p.tea, Qty: 1}}})
	noErr(t, err)
	es = entriesOf(t, p.branchID, base)
	if len(es) != 4 || es[3].building != "7栋" || es[3].line != base+"7栋" || es[3].pin != "" || !near(es[3].lat, off[0]) {
		t.Fatalf("a building in the unit: %+v", es)
	}
}
