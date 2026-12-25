package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋第三批① (docs/HOMES_DESIGN.md §23.8): the channel's map, buildings and
// their pages, what the same kind asks in a building, and the places one
// often goes. Prices are only shown and compared, never paid.

func houseBuildingOf(t *testing.T, code string) string {
	t.Helper()
	page, err := testApp.HouseOf(context.Background(), code, 0, nil, "zh")
	noErr(t, err)
	return page.BuildingCode
}

func houseBuildingID(t *testing.T, code string) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM house_buildings WHERE code=$1`, code).Scan(&id))
	return id
}

// One name near is one building, however it is written; far, another. A
// building's page counts what is out in it and what each kind asks; a home
// shows the same kind's asking prices from three on; the platform renames
// and merges, and old names and pages lead to the building it is now.
func TestHouseBuildings(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	name := word("Palm Grove ")

	a := h.lister(t)
	in := h.homeIn(t, a)
	in.Building = name
	first := h.listHome(t, a, in)
	b1 := houseBuildingOf(t, first.Code)
	if b1 == "" {
		t.Fatal("a home in a building is in it")
	}
	// the same name, other spaces and case, 300 m off: the same building
	b := h.lister(t)
	in = h.homeIn(t, b)
	in.Building, in.Lat, in.Price = "  "+strings.ToLower(name)+" ", in.Lat+0.003, 3600000
	second := h.listHome(t, b, in)
	if got := houseBuildingOf(t, second.Code); got != b1 {
		t.Fatalf("the same name near is the same building: %s, %s", got, b1)
	}
	// the same name 3.3 km away: another
	c := h.lister(t)
	in = h.homeIn(t, c)
	in.Building, in.Lat = name, in.Lat+0.03
	far := h.listHome(t, c, in)
	b3 := houseBuildingOf(t, far.Code)
	if b3 == "" || b3 == b1 {
		t.Fatalf("far, another building: %s, %s", b3, b1)
	}
	// a house names no building
	d := h.lister(t)
	in = h.homeIn(t, d)
	in.Building, in.Tower, in.FloorBand, in.Street = "", "", "", "Jupiter St "+word("")
	house := h.listHome(t, d, in)
	if got := houseBuildingOf(t, house.Code); got != "" {
		t.Fatalf("a house is in no building: %s", got)
	}

	// two of a kind: no asking prices on the page yet (FY77)
	p, err := testApp.HouseOf(ctx, first.Code, 0, nil, "zh")
	noErr(t, err)
	if p.Same != nil {
		t.Fatalf("two are not enough: %+v", p.Same)
	}
	// two more one-bedroom flats, ₱42,000 and ₱40,000, and a flat of two bedrooms
	for _, x := range []struct {
		price int64
		beds  int
	}{{4200000, 1}, {4000000, 1}, {6500000, 2}} {
		who := h.lister(t)
		in = h.homeIn(t, who)
		in.Building, in.Lat, in.Price, in.Beds = name, in.Lat+0.001, x.price, x.beds
		h.listHome(t, who, in)
	}
	// ₱36,000, ₱38,000, ₱40,000, ₱42,000: four, the middle (38,000 + 40,000) ÷ 2 = ₱39,000
	p, err = testApp.HouseOf(ctx, first.Code, 0, nil, "zh")
	noErr(t, err)
	if p.Same == nil || p.Same.N != 4 || p.Same.Min != 3600000 || p.Same.Max != 4200000 || p.Same.Median != 3900000 {
		t.Fatalf("the same kind in the building: %+v", p.Same)
	}

	page, err := testApp.HouseBuildingOf(ctx, b1, 0, "zh")
	noErr(t, err)
	if page.Name != name || page.Rent != 5 || page.Sale != 0 || len(page.Homes) != 5 || page.Moved != "" {
		t.Fatalf("the building's page: %+v", page)
	}
	if len(page.Ranges) != 2 || page.Ranges[0].Beds != 1 || page.Ranges[0].N != 4 || page.Ranges[0].Median != 3900000 ||
		page.Ranges[1].Beds != 2 || page.Ranges[1].N != 1 || page.Ranges[1].Min != 6500000 || page.Ranges[1].Median != 0 {
		t.Fatalf("what each kind asks: %+v", page.Ranges)
	}
	if len(page.Near) == 0 || page.Near[0].Code != b3 || page.Near[0].N != 1 {
		t.Fatalf("the building near: %+v", page.Near)
	}

	// the map: the building's five on its point, the far one, the house in its circle
	plaza := housePlaza(t, first.Code)
	m, err := testApp.HousesOnMap(ctx, app.HouseQuery{PlazaID: plaza})
	noErr(t, err)
	var inB, inFar, circle *app.HouseMapPin
	for i := range m.Pins {
		switch x := &m.Pins[i]; {
		case x.Building == b1:
			inB = x
		case x.Building == b3:
			inFar = x
		case x.Code == house.Code:
			circle = x
		}
	}
	if inB == nil || inB.N != 5 || inB.Min != 3600000 || inB.Max != 6500000 || inB.Name != name {
		t.Fatalf("the building's pin: %+v", inB)
	}
	if inFar == nil || inFar.N != 1 || circle == nil || circle.AreaM != 500 || circle.Building != "" {
		t.Fatalf("the far building and the house: %+v %+v", inFar, circle)
	}
	// 1 bedroom only: four in the building
	m, err = testApp.HousesOnMap(ctx, app.HouseQuery{PlazaID: plaza, Beds: []int{1}})
	noErr(t, err)
	for _, x := range m.Pins {
		if x.Building == b1 && (x.N != 4 || x.Max != 4200000) {
			t.Fatalf("filtered on the map: %+v", x)
		}
	}
	// 搜这一片: a part of the map round the far building only
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM house_buildings WHERE code=$1`, b3).Scan(&lat, &lng))
	box := [4]float64{lat - 0.004, lng - 0.004, lat + 0.004, lng + 0.004}
	m, err = testApp.HousesOnMap(ctx, app.HouseQuery{PlazaID: plaza, Box: &box})
	noErr(t, err)
	if len(m.Pins) != 1 || m.Pins[0].Building != b3 || m.Homes != 1 {
		t.Fatalf("this part of the map: %+v", m.Pins)
	}
	list, err := testApp.Houses(ctx, app.HouseQuery{PlazaID: plaza, Box: &box})
	noErr(t, err)
	if len(list.Homes) != 1 || list.Homes[0].Code != far.Code || list.Homes[0].BuildingCode != b3 {
		t.Fatalf("the list of this part: %+v", list.Homes)
	}
	huge := [4]float64{lat - 3, lng - 3, lat + 3, lng + 3}
	_, err = testApp.HousesOnMap(ctx, app.HouseQuery{PlazaID: plaza, Box: &huge})
	wantCode(t, err, "VALIDATION")

	// the platform: renamed, the old name still finds it; merged, the far one leads to it
	admin := adminActor(t)
	id1, id3 := houseBuildingID(t, b1), houseBuildingID(t, b3)
	found, _, err := testApp.AdminHouseBuildings(ctx, name, "", false, 0)
	noErr(t, err)
	if len(found) != 2 || found[0].Code != b1 || found[0].Live != 5 || found[1].Code != b3 {
		t.Fatalf("the platform's list: %+v", found)
	}
	tower := word("Palm Grove Tower ")
	noErr(t, testApp.SaveHouseBuilding(ctx, admin, id1, app.HouseBuildingIn{Name: tower, Alias: "棕榈园" + word("")}))
	e := h.lister(t)
	in = h.homeIn(t, e)
	in.Building = name
	again := h.listHome(t, e, in)
	if got := houseBuildingOf(t, again.Code); got != b1 {
		t.Fatalf("its old name finds it: %s", got)
	}
	noErr(t, testApp.MergeHouseBuilding(ctx, admin, id3, id1))
	if got := houseBuildingOf(t, far.Code); got != b1 {
		t.Fatalf("the far one's home moved: %s", got)
	}
	moved, err := testApp.HouseBuildingOf(ctx, b3, 0, "zh")
	noErr(t, err)
	if moved.Moved != b1 {
		t.Fatalf("the merged one's page: %+v", moved)
	}
	page, err = testApp.HouseBuildingOf(ctx, b1, 0, "zh")
	noErr(t, err)
	if page.Name != tower || page.Rent != 7 {
		t.Fatalf("after: %+v", page)
	}
	err = testApp.MergeHouseBuilding(ctx, admin, id3, id1)
	wantCode(t, err, "HOUSE_BUILDING_MERGED")
	err = testApp.MergeHouseBuilding(ctx, admin, id1, id1)
	wantCode(t, err, "VALIDATION")
	// a home near the far one, by its name: the building it is now
	f := h.lister(t)
	in = h.homeIn(t, f)
	in.Building, in.Lat = name, lat
	near := h.listHome(t, f, in)
	if got := houseBuildingOf(t, near.Code); got != b1 {
		t.Fatalf("a merged name follows: %s", got)
	}
	_, err = testApp.HouseBuildingOf(ctx, "ZZZZZZZZ", 0, "zh")
	wantCode(t, err, "HOUSE_BUILDING_NOT_FOUND")
}

// Two places one often goes; the list from one of them, nearest first, and
// how far a home is from each, in a straight line (FY78).
func TestHousePlaces(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	a := h.lister(t)
	in := h.homeIn(t, a)
	near := h.listHome(t, a, in)
	b := h.lister(t)
	in2 := h.homeIn(t, b)
	in2.Lat = in.Lat + 0.03
	far := h.listHome(t, b, in2)
	plaza := housePlaza(t, near.Code)

	reader := eater(t, h.s)
	_, err := testApp.SaveHousePlace(ctx, reader, 3, app.HousePlaceIn{Label: "work", Lat: in.Lat, Lng: in.Lng})
	wantCode(t, err, "HOUSE_PLACE_NOT_FOUND")
	_, err = testApp.SaveHousePlace(ctx, reader, 1, app.HousePlaceIn{Label: "other", Lat: in.Lat, Lng: in.Lng})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SaveHousePlace(ctx, reader, 1, app.HousePlaceIn{Label: "work"})
	wantCode(t, err, "VALIDATION")
	// the office by the far home, the school by the near one
	_, err = testApp.SaveHousePlace(ctx, reader, 1, app.HousePlaceIn{Label: "work", Name: "ignored", Lat: in2.Lat, Lng: in2.Lng})
	noErr(t, err)
	_, err = testApp.SaveHousePlace(ctx, reader, 2, app.HousePlaceIn{Label: "other", Name: "健身房", Lat: in.Lat, Lng: in.Lng})
	noErr(t, err)
	places, err := testApp.HousePlaces(ctx, reader)
	noErr(t, err)
	if len(places) != 2 || places[0].Label != "work" || places[0].Name != "" || places[1].Name != "健身房" {
		t.Fatalf("the places: %+v", places)
	}

	// nearest to the office first, the distances from it
	list, err := testApp.Houses(ctx, app.HouseQuery{Viewer: reader, PlazaID: plaza, Sort: "near", From: 1})
	noErr(t, err)
	if list.From == nil || list.From.Label != "work" || len(list.Homes) < 2 {
		t.Fatalf("from the office: %+v", list)
	}
	at := map[string]int{}
	for i, x := range list.Homes {
		at[x.Code] = i
	}
	if at[far.Code] > at[near.Code] || *list.Homes[at[far.Code]].DistanceKm != 0.5 {
		t.Fatalf("the far home is by the office: %+v", list.Homes)
	}
	// 0.03° of latitude is 3.3 km
	if d := *list.Homes[at[near.Code]].DistanceKm; d < 3.2 || d > 3.4 {
		t.Fatalf("the near home from the office: %v", d)
	}
	// someone else's places are not theirs to count from
	other := eater(t, h.s)
	list, err = testApp.Houses(ctx, app.HouseQuery{Viewer: other, PlazaID: plaza, Sort: "near", From: 1})
	noErr(t, err)
	if list.From != nil {
		t.Fatalf("no places of their own: %+v", list.From)
	}

	page, err := testApp.HouseOf(ctx, near.Code, reader, nil, "zh")
	noErr(t, err)
	if len(page.Places) != 2 || page.Places[0].Slot != 1 || page.Places[0].Km < 3.2 || page.Places[1].Km != 0.5 || page.Places[1].Name != "健身房" {
		t.Fatalf("how far from each: %+v", page.Places)
	}
	page, err = testApp.HouseOf(ctx, near.Code, 0, nil, "zh")
	noErr(t, err)
	if page.Places != nil {
		t.Fatalf("nobody signed in: %+v", page.Places)
	}
	noErr(t, testApp.DropHousePlace(ctx, reader, 2))
	wantCode(t, testApp.DropHousePlace(ctx, reader, 2), "HOUSE_PLACE_NOT_FOUND")
	places, err = testApp.HousePlaces(ctx, reader)
	noErr(t, err)
	if len(places) != 1 {
		t.Fatalf("one left: %+v", places)
	}
}
