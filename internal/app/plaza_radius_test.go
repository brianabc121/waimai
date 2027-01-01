package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The plaza read "a city and 100 km around it" (docs/PLAZA_RADIUS_DESIGN.md):
// what a city of the addresses next door posts shows; what is 150 km off
// is past the circle ("更远的动态"); another country's never shows; a
// customer's post is where they are, some hundred metres off, or where their
// address, their last order or the city they look at is.

// placeNear is a city of another country's addresses at a point.
func placeNear(t *testing.T, lat, lng float64) plazaPlace {
	t.Helper()
	o := newPlace(t)
	o.lat, o.lng = lat, lng
	return o
}

// cityAt puts a store in a city of the place's country with its own name, dLat north of the place.
func (p plazaPlace) cityAt(t *testing.T, s *store, city string, dLat float64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5,
		opened_at=coalesce(opened_at, now()), mall_listed=true, mall_hidden=false WHERE id=$1`, s.branchID, p.cc, city, p.lat+dLat, p.lng)
	noErr(t, err)
}

func farIDs(t *testing.T, v app.PostViewer, plazaID int64, at *app.LatLng) ([]int64, map[int64]app.FeedPost) {
	t.Helper()
	page, err := testApp.PlazaFeed(context.Background(), v, plazaID, app.PlazaQuery{Tab: "new", Far: true, At: at})
	noErr(t, err)
	ids, byID := []int64{}, map[int64]app.FeedPost{}
	for _, p := range page.Posts {
		ids, byID[p.ID] = append(ids, p.ID), p
	}
	return ids, byID
}

func TestPlazaRadius(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	// the city: three stores around its middle
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	manila := plazaOf(t, s)
	// a city of the addresses 5–6 km off (Makati), with one store: not a city customers see
	mk := newStore(t, false)
	p.cityAt(t, mk, p.city+"-Makati", 0.05)
	makati := plazaOf(t, mk)
	// a city some 155 km off, with three stores
	fs := newStore(t, false)
	p.cityAt(t, fs, p.city+"-Far", 1.4)
	for range 2 {
		p.cityAt(t, newStore(t, false), p.city+"-Far", 1.41)
	}
	farCity := plazaOf(t, fs)
	// another country 3 km off
	o := placeNear(t, p.lat+0.03, p.lng)
	os := newStore(t, false)
	o.in(t, os, 0)
	if makati == manila || farCity == manila || plazaOf(t, os) == manila {
		t.Fatal("four cities of the addresses")
	}

	list, err := testApp.PlazaCities(ctx, 0, nil, "zh")
	noErr(t, err)
	var city *app.PlazaCity
	for _, c := range list.Countries {
		for _, x := range c.Cities {
			if x.ID == manila {
				city = &x
			}
		}
	}
	if city == nil || city.RadiusKm != 100 {
		t.Fatalf("a city reads 100 km around it by default: %+v", city)
	}

	inCity := storePost(t, s, "马尼拉的店")
	nextDoor := storePost(t, mk, "Makati 的店")
	far := storePost(t, fs, "155 公里外的店")
	abroad := storePost(t, os, "隔壁国家的店")
	for _, id := range []int64{inCity, nextDoor, far, abroad} {
		if plazaState(t, id) != "in" {
			t.Fatalf("a store's post on the map goes to the plaza: %d %s", id, plazaState(t, id))
		}
	}
	reader := &app.LatLng{p.lat + 0.05, p.lng}
	page, err := testApp.PlazaFeed(ctx, app.PostViewer{Lang: "zh"}, manila, app.PlazaQuery{Tab: "new", At: reader})
	noErr(t, err)
	byID := map[int64]app.FeedPost{}
	for _, x := range page.Posts {
		byID[x.ID] = x
	}
	if _, ok := byID[inCity]; !ok {
		t.Fatal("the city's own store")
	}
	nd, ok := byID[nextDoor]
	if !ok || nd.Area != p.city+"-Makati" || nd.Km == nil || *nd.Km != 0 {
		t.Fatalf("the city next door is in the circle, said with its area and how far from the reader: %+v", nd)
	}
	if m := byID[inCity]; m.Km == nil || *m.Km < 5 || *m.Km > 7 {
		t.Fatalf("whole km from the reader: %+v", m.Km)
	}
	if _, ok := byID[far]; ok {
		t.Fatal("155 km off is past the circle")
	}
	if _, ok := byID[abroad]; ok {
		t.Fatal("another country never shows")
	}
	// past the circle: the country's, nearest first, with how far
	ids, fb := farIDs(t, app.PostViewer{}, manila, nil)
	if !has(ids, far) || has(ids, inCity) || has(ids, nextDoor) || has(ids, abroad) {
		t.Fatalf("更远的动态: %v", ids)
	}
	// more than 100 km away a post does not say where it is (brian
	// 2026-12-27): from the middle when the reader is not known, 155 km
	if f := fb[far]; f.Km != nil || f.Area != "" || f.City != "" {
		t.Fatalf("155 km from the middle, the reader not known: %v km, at %q of %q", f.Km, f.Area, f.City)
	}
	// from a reader 67 km north of the middle it is 89 km: said with its
	// place and how far
	_, nearer := farIDs(t, app.PostViewer{}, manila, &app.LatLng{p.lat + 0.6, p.lng})
	if f := nearer[far]; f.Km == nil || *f.Km < 85 || *f.Km > 93 || f.Area != p.city+"-Far" || f.City == "" {
		t.Fatalf("89 km from the reader: %v km, at %q of %q", f.Km, f.Area, f.City)
	}
	// "推荐" reads it too; the old tab "关注" is a page of its own now (docs/FOLLOW_DESIGN.md GS38)
	if !has(feedIDs(t, app.PostViewer{}, manila, app.PlazaQuery{At: reader}), nextDoor) {
		t.Fatal("推荐 reads the circle")
	}
	if _, err := testApp.PlazaFeed(context.Background(), app.PostViewer{}, manila, app.PlazaQuery{Tab: "follow"}); err == nil {
		t.Fatal("the tab 关注 is gone from a city's plaza")
	}

	// a store not on the map: its post stays out of the plaza (Q7)
	nomap := newStore(t, false)
	p.in(t, nomap, 0.02)
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET lat=NULL, lng=NULL WHERE id=$1`, nomap.branchID)
	noErr(t, err)
	if id := storePost(t, nomap, "没有位置"); plazaState(t, id) != "out" {
		t.Fatal("a store not on the map: out of the plaza")
	}
	reach, err := testApp.StorePosts(ctx, nomap.branchID, 0, nil, "", 0)
	noErr(t, err)
	if reach.Reach == nil || reach.Reach.Located || reach.Reach.City == "" {
		t.Fatalf("the store's page says it is not on the map: %+v", reach.Reach)
	}

	// a customer where they are: the point is some hundred metres off, in the
	// city of the nearest store; written while looking at another city, it is still theirs
	ann := eater(t, s)
	at := app.LatLng{p.lat + 0.05, p.lng}
	where, err := testApp.PostWhereOf(ctx, ann, &at, farCity, "", "zh")
	noErr(t, err)
	if where.City == nil || where.City.ID != manila || where.Area != p.city+"-Makati" || where.By != "position" {
		t.Fatalf("where a post would go: the city they are in, not the one they look at: %+v %+v", where, where.City)
	}
	here, err := testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "在 Makati 吃早茶 " + word("b"), Topic: "show", At: &at, PlazaID: farCity}, uniq("k"))
	noErr(t, err)
	var lat, lng float64
	var plazaID int64
	var area string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng, plaza_id, area FROM posts WHERE id=$1`, here.ID).Scan(&lat, &lng, &plazaID, &area))
	if m := metres(at[0], at[1], lat, lng); m < 290 || m > 510 {
		t.Fatalf("some hundred metres off: %.0f m", m)
	}
	if plazaID != manila || area != p.city+"-Makati" {
		t.Fatalf("the city it is of: %d %s", plazaID, area)
	}
	if !has(feedIDs(t, app.PostViewer{}, manila, app.PlazaQuery{Tab: "new"}), here.ID) ||
		has(feedIDs(t, app.PostViewer{}, farCity, app.PlazaQuery{Tab: "new"}), here.ID) {
		t.Fatal("it shows where it is")
	}
	// no position: their address, else their last order's store
	_, err = testApp.DB.Exec(ctx, `INSERT INTO customer_addresses (customer_id, contact_name, phone, place_name, lat, lng, is_default)
		VALUES ($1, '安', '+639170000000', 'Home', $2, $3, true)`, ann, p.lat+1.4, p.lng)
	noErr(t, err)
	where, err = testApp.PostWhereOf(ctx, ann, nil, manila, "", "zh")
	noErr(t, err)
	if where.City == nil || where.City.ID != farCity || where.By != "address" {
		t.Fatalf("no position: the address: %+v", where)
	}
	bob := eater(t, s)
	where, err = testApp.PostWhereOf(ctx, bob, nil, farCity, "", "zh")
	noErr(t, err)
	if where.City == nil || where.City.ID != manila || where.By != "order" {
		t.Fatalf("no position, no address: the last order's store: %+v", where)
	}
	// none of those: the city they look at, at its middle; none of that either: choose one
	cy, _ := customer(t)
	_, err = testApp.JoinCommunity(ctx, cy, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	where, err = testApp.PostWhereOf(ctx, cy, nil, manila, "", "zh")
	noErr(t, err)
	if where.City == nil || where.City.ID != manila || where.By != "city" {
		t.Fatalf("the city they look at: %+v", where)
	}
	_, err = testApp.PostWhereOf(ctx, cy, nil, 0, "", "zh")
	wantCode(t, err, "PLAZA_UNKNOWN")
	mid, err := testApp.CreateCustomerPost(ctx, cy, app.CustomerPostIn{Body: "第一次来广场 " + word("b"), Topic: "ask", PlazaID: manila}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT plaza_id FROM posts WHERE id=$1`, mid.ID).Scan(&plazaID))
	if plazaID != manila {
		t.Fatal("written at the middle of the city they look at")
	}
	// tagging a store: where the store is
	var orderNo string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, bob).Scan(&orderNo))
	where, err = testApp.PostWhereOf(ctx, bob, &app.LatLng{p.lat + 1.4, p.lng}, 0, orderNo, "zh")
	noErr(t, err)
	if where.City == nil || where.City.ID != manila || where.By != "store" || where.Area != p.city {
		t.Fatalf("a tagged store's place: %+v", where)
	}
}
