package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The second part of docs/PLAZA_RADIUS_DESIGN.md: cities whose middles are
// close merge by themselves into the one with more stores (§5.3), the
// platform sets a city's middle and reach and its country's (§11), and the
// city pages list what is in the circle (§10).

func adminCity(t *testing.T, id int64) *app.AdminPlaza {
	t.Helper()
	list, err := testApp.AdminPlazas(context.Background())
	noErr(t, err)
	for i := range list.Plazas {
		if list.Plazas[i].ID == id {
			return &list.Plazas[i]
		}
	}
	return nil
}

func mergeHint(t *testing.T, into, from int64) *app.PlazaMergeHint {
	t.Helper()
	list, err := testApp.AdminPlazas(context.Background())
	noErr(t, err)
	for _, h := range list.Hints {
		if h.Into == into && h.From == from {
			return &h
		}
	}
	return nil
}

func customerCity(t *testing.T, id int64) *app.PlazaCity {
	t.Helper()
	list, err := testApp.PlazaCities(context.Background(), 0, nil, "zh")
	noErr(t, err)
	for _, c := range list.Countries {
		for _, x := range c.Cities {
			if x.ID == id {
				return &x
			}
		}
	}
	return nil
}

func TestPlazaAutoMerge(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	admin := adminActor(t)
	p := newPlace(t)
	// the big city: three stores
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	big := plazaOf(t, s)
	// a city 11 km off with one store and its post; one 111 km off
	near := newStore(t, false)
	p.cityAt(t, near, p.city+"-Near", 0.1)
	nearID := plazaOf(t, near)
	post := storePost(t, near, "隔壁市的店")
	far := newStore(t, false)
	p.cityAt(t, far, p.city+"-Far", 1)
	farID := plazaOf(t, far)
	if nearID == big || farID == big || farID == nearID {
		t.Fatal("a country that merges none by itself keeps its cities")
	}
	var nearSlug string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT slug FROM plazas WHERE id=$1`, nearID).Scan(&nearSlug))
	// the platform is told the two near ones could be one
	if h := mergeHint(t, big, nearID); h == nil || h.Km < 10 || h.Km > 12 {
		t.Fatalf("merge hint: %+v", h)
	}
	if mergeHint(t, big, farID) != nil || mergeHint(t, nearID, farID) != nil {
		t.Fatal("111 km is not one place")
	}

	// the country merges cities 30 km apart: the near one goes into the big one, with its post
	km := 30
	noErr(t, testApp.SavePlazaCountry(ctx, admin, p.cc, app.PlazaCountryIn{Mode: "open", MergeKm: &km}))
	if plazaOf(t, near) != big || plazaOf(t, far) != farID {
		t.Fatal("merged into the one with more stores; the far one stays")
	}
	var pid int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT plaza_id FROM posts WHERE id=$1`, post).Scan(&pid))
	if pid != big {
		t.Fatalf("its post went with it: %d", pid)
	}
	page, err := testApp.MallCityPage(ctx, strings.ToLower(p.cc), nearSlug, "", 1, "zh")
	noErr(t, err)
	if page.Moved == "" {
		t.Fatal("its old address leads to the city it went into")
	}
	c := adminCity(t, big)
	if c == nil || c.NoAuto || !slices.ContainsFunc(c.Places, func(x app.AdminPlazaPlace) bool { return x.City == p.city+"-Near" && x.Auto }) {
		t.Fatalf("the platform's page says it went in by itself: %+v", c)
	}
	if mergeHint(t, big, nearID) != nil {
		t.Fatal("no hint for what is merged")
	}
	// a new store's city 5 km off goes in at once
	e := newStore(t, false)
	p.cityAt(t, e, p.city+"-New", 0.05)
	if plazaOf(t, e) != big {
		t.Fatal("a new city near one goes into it")
	}
	// customers find the city by the places in it
	if x := customerCity(t, big); x == nil || !slices.Contains(x.Places, p.city+"-Near") || !slices.Contains(x.Places, p.city+"-New") {
		t.Fatalf("the places in the city: %+v", x)
	}

	// split out by the platform: never merged back by itself, but suggested
	newID, err := testApp.SplitPlaza(ctx, admin, big, app.PlazaPlaceIn{Country: p.cc, Province: "P", City: p.city + "-Near"})
	noErr(t, err)
	_, err = testApp.AutoMergePlazas(ctx)
	noErr(t, err)
	if plazaOf(t, near) != newID || plazaOf(t, e) != big {
		t.Fatal("what the platform split out stays out")
	}
	if c := adminCity(t, newID); c == nil || !c.NoAuto {
		t.Fatalf("split out: %+v", c)
	}
	if mergeHint(t, big, newID) == nil {
		t.Fatal("the platform may still merge it")
	}
	// merged by hand: the platform's, not "自动"
	noErr(t, testApp.MergePlazas(ctx, admin, big, []int64{newID}))
	c = adminCity(t, big)
	if plazaOf(t, near) != big || c == nil || !c.NoAuto || slices.ContainsFunc(c.Places, func(x app.AdminPlazaPlace) bool { return x.City == p.city+"-Near" && x.Auto }) {
		t.Fatalf("merged by hand: %+v", c)
	}
	// out of reach
	bad := 101
	wantCode(t, testApp.SavePlazaCountry(ctx, admin, p.cc, app.PlazaCountryIn{Mode: "open", MergeKm: &bad}), "VALIDATION")
}

func TestPlazaCircleSettings(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	admin := adminActor(t)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	id := plazaOf(t, s)
	if c := adminCity(t, id); c == nil || c.RadiusKm != 100 || c.OwnRadius != nil || c.CenterSet || c.Center == nil || c.CircleStores != 3 {
		t.Fatalf("the middle of its stores and the country's 100 km: %+v", c)
	}
	// the country's reach
	r := 80
	noErr(t, testApp.SavePlazaCountry(ctx, admin, p.cc, app.PlazaCountryIn{Mode: "open", RadiusKm: &r}))
	if c := customerCity(t, id); c == nil || c.RadiusKm != 80 {
		t.Fatalf("the country's reach: %+v", c)
	}
	// the city's own middle, 11 km north, and reach
	post := storePost(t, s, "圈里的店")
	mid := app.LatLng{p.lat + 0.1, p.lng}
	noErr(t, testApp.SavePlazaCircle(ctx, admin, id, app.PlazaCircleIn{Center: &mid, RadiusKm: 30}))
	c := adminCity(t, id)
	if c == nil || !c.CenterSet || c.Center == nil || c.Center[0] != mid[0] || c.RadiusKm != 30 || c.OwnRadius == nil || *c.OwnRadius != 30 {
		t.Fatalf("set by the platform: %+v", c)
	}
	if !has(feedIDs(t, app.PostViewer{}, id, app.PlazaQuery{Tab: "new"}), post) {
		t.Fatal("11 km from the middle, in 30 km")
	}
	noErr(t, testApp.SavePlazaCircle(ctx, admin, id, app.PlazaCircleIn{Center: &mid, RadiusKm: 5}))
	if has(feedIDs(t, app.PostViewer{}, id, app.PlazaQuery{Tab: "new"}), post) {
		t.Fatal("11 km from the middle is past 5 km")
	}
	if c := adminCity(t, id); c.CircleStores != 0 {
		t.Fatalf("no store in 5 km: %+v", c)
	}
	// back to the middle of its stores and the country's reach
	noErr(t, testApp.SavePlazaCircle(ctx, admin, id, app.PlazaCircleIn{}))
	if c := adminCity(t, id); c.CenterSet || c.OwnRadius != nil || c.RadiusKm != 80 {
		t.Fatalf("the stores' middle and the country's reach again: %+v", c)
	}
	wantCode(t, testApp.SavePlazaCircle(ctx, admin, id, app.PlazaCircleIn{RadiusKm: 3}), "VALIDATION")
	wantCode(t, testApp.SavePlazaCircle(ctx, admin, id, app.PlazaCircleIn{Center: &app.LatLng{91, 0}}), "VALIDATION")
	wantCode(t, testApp.SavePlazaCircle(ctx, admin, 0, app.PlazaCircleIn{}), "PLAZA_NOT_FOUND")
}

// The city pages of the jobs and the plaza list what is in the circle (§10):
// a store of a city 40 km off is there, one 167 km off is not.
func TestSEOCityCircle(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	a := seoApp(t)
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	var stores []*store
	for _, k := range []string{"chinese", "chinese", "drinks"} {
		stores = append(stores, cityStore(t, p, k))
	}
	near := cityStore(t, plazaPlace{cc: p.cc, city: uniq("Near"), lat: p.lat + 0.36, lng: p.lng}, "chinese")
	far := cityStore(t, plazaPlace{cc: p.cc, city: uniq("Far"), lat: p.lat + 1.5, lng: p.lng}, "chinese")
	id, slug := citySlug(t, stores[0])
	if plazaOf(t, near) == id || plazaOf(t, far) == id {
		t.Fatal("three cities")
	}
	j1, jn, jf := postJob(t, stores[0], waiterJob()), postJob(t, near, waiterJob()), postJob(t, far, waiterJob())
	c, err := a.JobsCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	ids := []int64{}
	for _, j := range c.Jobs {
		ids = append(ids, j.ID)
	}
	if c.Total != 2 || !has(ids, j1.ID) || !has(ids, jn.ID) || has(ids, jf.ID) {
		t.Fatalf("the jobs in 100 km: %v", ids)
	}
	// the plaza's city page
	mine := storePost(t, stores[0], "本店新品上市，欢迎大家来尝尝 "+word("x"))
	other := storePost(t, near, "四十公里外的店今天开业，前五十位送饮料 "+word("x"))
	gone := storePost(t, far, "一百多公里外的店今天开业，全场八折优惠 "+word("x"))
	h := pageAt(t, a, "/plaza/"+cc+"/"+slug)
	for _, x := range []struct {
		id   int64
		want bool
	}{{mine, true}, {other, true}, {gone, false}} {
		if strings.Contains(h.Body, fmt.Sprintf(`/p/%d"`, x.id)) != x.want {
			t.Fatalf("plaza city page, post %d in it %v: %s", x.id, x.want, h.Body)
		}
	}
}
