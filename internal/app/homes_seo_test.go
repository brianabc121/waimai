package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 房屋第三批② (docs/HOMES_DESIGN.md §23.9): what search engines and AI
// answers are given of homes. Prices are only shown, never paid.

// ldOf is the node of a type in a page's @graph.
func ldOf(t *testing.T, h *app.PageHead, typ string) map[string]any {
	t.Helper()
	for _, x := range pageLD(t, h)["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == typ {
			return m
		}
	}
	t.Fatalf("no %s in %v", typ, h.JSONLD)
	return nil
}

// A home out now gets its page (RealEstateListing: rent a month, the
// building's address and point, never the lister's number); its city's
// page from three homes and its bedrooms' from two, with what each kind
// asks; its building's from two; the sitemap has them. One rented is
// still there and says so, noindex; one deleted is gone; one whose lister
// lets no search engine show them is noindex and in no list.
func TestHouseSEO(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	for range 2 {
		h.p.in(t, newStore(t, false), 0.01)
	}
	_, slug := citySlug(t, h.s)
	cc := strings.ToLower(h.p.cc)
	city := "/homes/rent/" + cc + "/" + slug

	tower := word("Seo Tower ")
	var homes []*app.SavedHouse
	var listers []int64
	for i, price := range []int64{3200000, 3600000, 3800000} {
		who := h.lister(t)
		in := h.homeIn(t, who)
		in.Building, in.Price = tower, price
		if i == 2 {
			in.Building, in.Lat = "", in.Lat+0.004 // a house of its own street: no building
			in.Street = "Rizal St"
		}
		homes = append(homes, h.listHome(t, who, in))
		listers = append(listers, who)
	}
	b := houseBuildingOf(t, homes[0].Code)
	if b == "" || houseBuildingOf(t, homes[1].Code) != b {
		t.Fatalf("the two in the tower: %q", b)
	}

	// a home's page (a fake country: in dollars)
	pp := "/homes/" + homes[0].Code
	pg := pageAt(t, a, pp)
	if pg.Status != 200 || pg.Robots != "" || pg.Canonical != "https://order.test"+pp || !strings.Contains(pg.Title, "一房一厅") ||
		!strings.Contains(pg.Body, `href="/homes/b/`+b+`"`) || !strings.Contains(pg.Body, `href="`+city+`"`) ||
		!strings.Contains(pg.Body, "$32,000/月") || !strings.Contains(pg.Body, "平台不经手钱") {
		t.Fatalf("a home: %d %q %q %q %s", pg.Status, pg.Robots, pg.Canonical, pg.Title, pg.Body)
	}
	for _, s := range []string{"9171234567", "viber"} {
		if strings.Contains(pg.Body, s) || strings.Contains(pg.Tags(), s) {
			t.Fatalf("the lister's number on the page: %s", s)
		}
	}
	listing := ldOf(t, pg, "RealEstateListing")
	offer := listing["offers"].(map[string]any)
	item := offer["itemOffered"].(map[string]any)
	addr := item["address"].(map[string]any)
	if offer["price"] != "32000" || offer["priceCurrency"] != "USD" || offer["businessFunction"] != "http://purl.org/goodrelations/v1#LeaseOut" ||
		offer["priceSpecification"].(map[string]any)["unitCode"] != "MON" || item["@type"] != "Apartment" || item["numberOfBedrooms"] != float64(1) ||
		addr["streetAddress"] != tower || item["geo"] == nil {
		t.Fatalf("its listing: %v", listing)
	}
	if by := offer["offeredBy"].(map[string]any); by["@type"] != "Person" || by["name"] == "" {
		t.Fatalf("who lists it: %v", by)
	}
	// a house with no building: no point, its street
	item = ldOf(t, pageAt(t, a, "/homes/"+homes[2].Code), "RealEstateListing")["offers"].(map[string]any)["itemOffered"].(map[string]any)
	if item["geo"] != nil || item["address"].(map[string]any)["streetAddress"] != "Rizal St" {
		t.Fatalf("no building: %v", item)
	}

	// the building's page: two homes, what a one-bedroom asks there
	bp := "/homes/b/" + b
	pg = pageAt(t, a, bp)
	if pg.Status != 200 || pg.Robots != "" || !strings.Contains(pg.Body, `href="/homes/`+homes[0].Code+`"`) ||
		!strings.Contains(pg.Body, `href="/homes/`+homes[1].Code+`"`) || strings.Contains(pg.Body, `href="/homes/`+homes[2].Code+`"`) ||
		!strings.Contains(pg.Body, "$32,000–$36,000/月") {
		t.Fatalf("the building: %d %q %s", pg.Status, pg.Robots, pg.Body)
	}
	if c := ldOf(t, pg, "ApartmentComplex"); c["name"] != tower {
		t.Fatalf("the building's data: %v", c)
	}

	// the city's page: three homes to rent, what a one-bedroom asks
	pg = pageAt(t, a, city)
	if pg.Status != 200 || pg.Robots != "" || pg.Canonical != "https://order.test"+city || !strings.Contains(pg.Body, "现在在租 3 套") ||
		!strings.Contains(pg.Body, "$32,000–$38,000/月") || !strings.Contains(pg.Body, "中间价 $36,000") || !strings.Contains(pg.Body, `href="`+bp+`"`) {
		t.Fatalf("the city: %d %q %q %s", pg.Status, pg.Robots, pg.Canonical, pg.Body)
	}
	for _, x := range homes {
		if !strings.Contains(pg.Body, `href="/homes/`+x.Code+`"`) {
			t.Fatalf("the city lacks %s", x.Code)
		}
	}
	if page := ldOf(t, pg, "CollectionPage"); page["mainEntity"].(map[string]any)["numberOfItems"] != float64(3) {
		t.Fatalf("the city's list: %v", page)
	}
	// one bedroom: three of them; two bedrooms, for sale: none, not listed
	if pg := pageAt(t, a, city+"/1br"); pg.Status != 200 || pg.Robots != "" || !strings.Contains(pg.Body, `href="/homes/`+homes[1].Code+`"`) {
		t.Fatalf("one bedroom: %d %q", pg.Status, pg.Robots)
	}
	for _, x := range []string{city + "/2br", "/homes/sale/" + cc + "/" + slug} {
		if pg := pageAt(t, a, x); pg.Status != 200 || pg.Robots != "noindex, follow" || strings.Contains(pg.Body, `href="/homes/`+homes[0].Code+`"`) {
			t.Fatalf("%s: %d %q", x, pg.Status, pg.Robots)
		}
	}
	if pg := pageAt(t, a, "/homes"); pg.Status != 200 || !strings.Contains(pg.Body, `href="`+city+`"`) {
		t.Fatalf("the channel's page lacks the city: %s", pg.Body)
	}
	if pg := pageAt(t, a, "/homes/rent/"+cc+"/no-such-city"); pg.Status != 404 {
		t.Fatalf("no such city: %d", pg.Status)
	}
	if pg := pageAt(t, a, "/homes/biz/"+cc+"/"+slug+"/1br"); pg.Status != 301 || pg.Location != "/homes/biz/"+cc+"/"+slug {
		t.Fatalf("shops have no bedrooms: %d %q", pg.Status, pg.Location)
	}

	// the sitemap
	doc := sitemapDoc(t, a, "/sitemap-homes.xml")
	for _, x := range []string{city, city + "/1br", bp, "/homes/" + homes[0].Code, "/homes/" + homes[2].Code} {
		if !strings.Contains(doc, "<loc>https://order.test"+x+"</loc>") {
			t.Fatalf("the sitemap lacks %s: %s", x, doc)
		}
	}
	if strings.Contains(doc, city+"/2br<") || !strings.Contains(sitemapDoc(t, a, "/sitemap.xml"), "/sitemap-homes.xml") {
		t.Fatalf("the sitemap: %s", doc)
	}

	// rented: still there, said so, noindex, out of the lists
	noErr(t, testApp.SetHousePhase(ctx, listers[1], homes[1].Code, app.HousePhaseIn{Phase: "done"}))
	pg = pageAt(t, a, "/homes/"+homes[1].Code)
	if pg.Status != 200 || pg.Robots != "noindex" || pg.JSONLD != nil || !strings.Contains(pg.Body, "这套已经租出了") {
		t.Fatalf("rented: %d %q %s", pg.Status, pg.Robots, pg.Body)
	}
	if pg := pageAt(t, a, city); strings.Contains(pg.Body, `href="/homes/`+homes[1].Code+`"`) || pg.Robots != "noindex, follow" {
		t.Fatalf("the city with two: %q", pg.Robots)
	}
	if pg := pageAt(t, a, bp); pg.Robots != "noindex, follow" {
		t.Fatalf("a building with one: %q", pg.Robots)
	}
	// the lister lets no search engine show them
	searchOK(t, listers[0], false, "all")
	if pg := pageAt(t, a, pp); pg.Robots != "noindex" || pg.JSONLD != nil || strings.Contains(sitemapDoc(t, a, "/sitemap-homes.xml"), pp+"<") {
		t.Fatalf("switched off: %q", pg.Robots)
	}
	// deleted: gone
	noErr(t, testApp.DeleteHouse(ctx, listers[2], homes[2].Code))
	if pg := pageAt(t, a, "/homes/"+homes[2].Code); pg.Status != 410 {
		t.Fatalf("deleted: %d", pg.Status)
	}

	// addresses: small letters lead to its own; no such home or building
	if pg := pageAt(t, a, "/homes/"+strings.ToLower(homes[0].Code)); pg.Status != 301 || pg.Location != pp {
		t.Fatalf("small letters: %d %q", pg.Status, pg.Location)
	}
	for _, x := range []string{"/homes/ZZZZ9999", "/homes/b/ZZZZ9999"} {
		if pg := pageAt(t, a, x); pg.Status != 404 {
			t.Fatalf("%s: %d", x, pg.Status)
		}
	}
	for x, public := range map[string]bool{"/homes": true, pp: true, bp: true, city: true, city + "/studio": true, "/th/homes/sale/" + cc + "/" + slug: true,
		"/homes/new": false, "/homes/wanted": false, "/homes/wanted/new": false, pp + "/edit": false, city + "/4br": false} {
		if app.IsPublicPage(x) != public {
			t.Fatalf("%s public: %v", x, !public)
		}
	}
	// what one writes and what one wants are kept out
	txt, err := a.Robots(ctx, "order.test", "https://order.test")
	noErr(t, err)
	for _, x := range []string{"/homes/new", "/homes/*/edit", "/homes/wanted", "/th/homes/new"} {
		if !strings.Contains(txt, "Disallow: "+x+"\n") {
			t.Fatalf("robots.txt lets in %s: %s", x, txt)
		}
	}
	for _, x := range []string{"/homes/new", "/homes/wanted/AB12CD34", pp + "/edit"} {
		if !app.PrivatePage(x) {
			t.Fatalf("%s is not private", x)
		}
	}
}

// A real estate agent's page (it never opens, and is listed all the same):
// its card, its license and the homes it lists, a RealEstateAgent on its
// own page; its homes say who lists them and link there; it is in no list
// of a city's stores.
func TestHouseSEOAgent(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	for range 2 {
		h.p.in(t, newStore(t, false), 0.01)
	}
	ag := &homesCity{&market{p: h.p, s: newStore(t, false)}}
	h.p.in(t, ag.s, 0.01)
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET service_modes = '{homes}', business_type = 'real_estate', opened_at = NULL WHERE id=$1`, ag.s.branchID)
	noErr(t, err)
	bid, owner, brand := ag.s.branchID, storeOwner(t, ag.s), mainBrand(t, ag.s.branchID)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: "REB 0012345"}))
	home, err := testApp.CreateStoreHouse(ctx, bid, owner, ag.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	var slug string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, brand).Scan(&slug))

	// in the mall: its card, pointing at its own page
	pg := pageAt(t, a, "/mall/s/"+slug)
	own, err := a.StoreHome(ctx, brand, "https://order.test")
	noErr(t, err)
	if pg.Status != 200 || pg.Robots != "" || pg.Canonical != own || !strings.Contains(pg.Title, "房产中介") ||
		!strings.Contains(pg.Body, `href="/homes/`+home.Code+`"`) || !strings.Contains(pg.Body, "REB 0012345") || !strings.Contains(pg.Body, "现在在租 1 套、在售 0 套") {
		t.Fatalf("the agent in the mall: %d %q %q %q %s", pg.Status, pg.Robots, pg.Canonical, pg.Title, pg.Body)
	}
	if strings.Contains(pg.Body, "9181112222") {
		t.Fatal("the number of a home on the agent's page")
	}
	// on its own page: a RealEstateAgent with its license and its homes
	host := strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/")
	oh, err := a.PageHead(ctx, "https://"+host, host, "/", "zh")
	noErr(t, err)
	org := ldOf(t, oh, "RealEstateAgent")
	if id, _ := org["identifier"].(map[string]any); id == nil || id["value"] != "REB 0012345" {
		t.Fatalf("the agent: %v", org)
	}
	if list := ldOf(t, oh, "ItemList"); list["numberOfItems"] != float64(1) {
		t.Fatalf("its homes: %v", list)
	}
	// the home: who lists it, with its page
	pg = pageAt(t, a, "/homes/"+home.Code)
	by := ldOf(t, pg, "RealEstateListing")["offers"].(map[string]any)["offeredBy"].(map[string]any)
	if by["@type"] != "RealEstateAgent" || by["url"] != own || !strings.Contains(pg.Body, `href="`+own+`"`) {
		t.Fatalf("who lists it: %v", by)
	}
	// it sells nothing: not among a city's stores
	_, citySlug := citySlug(t, h.s)
	if pg := pageAt(t, a, "/mall/"+strings.ToLower(h.p.cc)+"/"+citySlug); strings.Contains(pg.Body, slug) {
		t.Fatalf("an agent among the city's stores: %s", pg.Body)
	}
}
