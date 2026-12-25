package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// ldMain is the thing an entry's page is about, the first of its @graph.
func ldMain(t *testing.T, h *app.PageHead) map[string]any {
	t.Helper()
	g := pageLD(t, h)["@graph"].([]any)
	return g[0].(map[string]any)
}

// The directory for search engines (HY63, HY64): an entry kept by the one
// it is of gets the closest kind of LocalBusiness with its address, point,
// number, hours, languages and price note, never stars; a person's
// services a Service with neither their number nor where they start; one
// someone else recommended and nobody claimed, one with the yellow bar, one
// of a writer who lets no search engine show what they post are noindex
// with no number; a city's page and its categories list those given, the
// sitemap has them, and a store's entry and its page link each other.
func TestYpSEO(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	c := ypCity(t)
	cc := strings.ToLower(c.p.cc)
	_, slug := citySlug(t, c.s)
	city := "/directory/" + cc + "/" + slug

	owner := old(t)
	week := app.YpHours{Mode: "week", Days: [][][2]string{{{"09:00", "18:00"}}, {{"09:00", "18:00"}}, {{"09:00", "18:00"}}, {{"09:00", "18:00"}},
		{{"09:00", "18:00"}}, {{"10:00", "14:00"}}, {}}}
	mover, err := c.ypShop(t, owner, func(in *app.YpIn) {
		in.Category, in.Name, in.Tagline = "movers", "飞快搬家 "+wordOf("m", 5), "小搬大搬都接"
		in.Phones, in.PriceNote, in.Hours, in.Website = []string{phoneOf(t, owner)}, "小搬 ₱1,500 起，按楼层加价", week, "https://movers.example.com"
	})
	noErr(t, err)
	second, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Category, in.Name = "movers", "蚂蚁搬家 "+wordOf("a", 5) })
	noErr(t, err)
	helper := old(t)
	person, err := testApp.CreateYp(ctx, helper, app.YpIn{Kind: "person", Own: true, Category: "aircon", Name: "阿强空调清洗 " + wordOf("q", 4),
		Intro: "上门清洗挂机柜机", PlaceMode: "visit", At: &app.LatLng{c.p.lat, c.p.lng + 0.02}, VisitKm: 5, Address: "my home 5F",
		Phones: []string{phoneOf(t, helper)}, Hours: app.YpHours{Mode: "ask"}, Langs: []string{"zh", "tl"}, NotesOK: true, NotSame: true}, uniq("yp"))
	noErr(t, err)
	tip, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own, in.Category, in.Name = false, "movers", "街口搬家 "+wordOf("t", 5) })
	noErr(t, err)

	// a business of its owner's: MovingCompany with all it says
	pp := "/directory/" + mover.Code
	h := pageAt(t, a, pp)
	if h.Status != 200 || h.Robots != "" || h.Canonical != "https://order.test"+pp || !strings.Contains(h.Body, "飞快搬家") ||
		!strings.Contains(h.Body, `href="`+city+`"`) || !strings.Contains(h.Body, `href="`+city+`/movers"`) || !strings.Contains(h.Body, "fs-glance") {
		t.Fatalf("an owner's: %d %q %q %s", h.Status, h.Robots, h.Canonical, h.Body)
	}
	num := phoneOf(t, owner)
	if !strings.Contains(h.Body, `href="tel:&#43;`+strings.TrimPrefix(num, "+")+`"`) || !strings.Contains(h.Body, "movers.example.com") || !strings.Contains(h.Body, "周一–周五 09:00–18:00") ||
		!strings.Contains(h.Body, `href="/directory/`+second.Code+`"`) {
		t.Fatalf("its number, website, hours, the others nearby: %s", h.Body)
	}
	m := ldMain(t, h)
	addr, _ := m["address"].(map[string]any)
	hours, _ := m["openingHoursSpecification"].([]any)
	if m["@type"] != "MovingCompany" || m["telephone"] != num || m["priceRange"] != "小搬 ₱1,500 起，按楼层加价" || m["aggregateRating"] != nil ||
		addr["streetAddress"] != "Jupiter St 12, Makati" || m["geo"] == nil || len(hours) != 2 {
		t.Fatalf("its structured data: %v", m)
	}
	if langs, _ := m["knowsLanguage"].([]any); len(langs) != 2 || langs[0] != "zh" {
		t.Fatalf("its languages: %v", m["knowsLanguage"])
	}
	if pg := pageLD(t, h)["@graph"].([]any)[1].(map[string]any); pg["@type"] != "WebPage" || pg["dateModified"] == nil {
		t.Fatalf("the page: %v", pg)
	}

	// a person's services: a Service, by a person; no number, no home
	h = pageAt(t, a, "/directory/"+person.Code)
	m = ldMain(t, h)
	if h.Robots != "" || m["@type"] != "Service" || m["telephone"] != nil || m["address"] != nil || m["provider"].(map[string]any)["@type"] != "Person" {
		t.Fatalf("a person's: %q %v", h.Robots, m)
	}
	if hp := phoneOf(t, helper); strings.Contains(h.Body, hp) || strings.Contains(h.Body, "tel:") || strings.Contains(h.Body, "my home") ||
		strings.Contains(h.Tags(), hp) || !strings.Contains(h.Body, "5 公里") {
		t.Fatalf("a person's page shows their number or home: %s", h.Body)
	}

	// recommended by someone, nobody claimed it: shown, not listed, no number
	h = pageAt(t, a, "/directory/"+tip.Code)
	if h.Status != 200 || h.Robots != "noindex" || h.JSONLD != nil || strings.Contains(h.Body, "tel:") || !strings.Contains(h.Body, "未认领") {
		t.Fatalf("unclaimed: %d %q %s", h.Status, h.Robots, h.Body)
	}
	// the yellow bar: not listed while it hangs
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET flag_until = now() + interval '7 days', flag_reason = 'closed' WHERE code=$1`, second.Code)
	noErr(t, err)
	if h := pageAt(t, a, "/directory/"+second.Code); h.Robots != "noindex" || strings.Contains(h.Body, "tel:") {
		t.Fatalf("the yellow bar: %q", h.Robots)
	}

	// the city's page and its category's: those given only
	h = pageAt(t, a, city)
	for code, in := range map[string]bool{mover.Code: true, person.Code: true, tip.Code: false, second.Code: false} {
		if strings.Contains(h.Body, `href="/directory/`+code+`"`) != in {
			t.Fatalf("the city lists %s: %v; %s", code, !in, h.Body)
		}
	}
	if pg := pageLD(t, h)["@graph"].([]any)[0].(map[string]any); pg["@type"] != "CollectionPage" || !strings.Contains(h.Body, `href="`+city+`/movers"`) {
		t.Fatalf("city data: %v %s", pg, h.Body)
	}
	cat := pageAt(t, a, city+"/movers")
	if cat.Status != 200 || !strings.Contains(cat.Body, `href="/directory/`+mover.Code+`"`) || strings.Contains(cat.Body, `href="/directory/`+person.Code+`"`) {
		t.Fatalf("the category: %d %s", cat.Status, cat.Body)
	}
	if cat.Robots != "noindex, follow" {
		// one given is a thin page: shown, not listed
		t.Fatalf("one mover given: %q", cat.Robots)
	}
	if h := pageAt(t, a, city+"/no-such-cat"); h.Status != 404 {
		t.Fatalf("no such category: %d", h.Status)
	}
	if h := pageAt(t, a, "/directory"); !strings.Contains(h.Body, `href="`+city+`"`) {
		t.Fatalf("the directory's page lacks the city: %s", h.Body)
	}

	// the sitemap
	doc := sitemapDoc(t, a, "/sitemap-directory.xml")
	for code, in := range map[string]bool{mover.Code: true, person.Code: true, tip.Code: false, second.Code: false} {
		if strings.Contains(doc, "/directory/"+code+"</loc>") != in {
			t.Fatalf("the sitemap has %s: %v", code, !in)
		}
	}
	if !strings.Contains(sitemapDoc(t, a, "/sitemap.xml"), "/sitemap-directory.xml") {
		t.Fatal("the index lacks the directory's sitemap")
	}

	// a store's entry and its page link each other
	_, own := ypStore(t, c)
	h = pageAt(t, a, "/directory/"+own.Code)
	m = ldMain(t, h)
	home, _ := m["url"].(string)
	if h.Robots != "" || !strings.HasSuffix(home, ".shops.test/") || !strings.Contains(h.Body, `href="`+home+`"`) || m["telephone"] == nil {
		t.Fatalf("a store's entry: %q %v %s", h.Robots, m["url"], h.Body)
	}
	if sp := pageAt(t, a, "/mall/s/"+c.s.slug); !strings.Contains(sp.Body, `href="/directory/`+own.Code+`"`) {
		t.Fatalf("the store's page in the mall lacks its entry: %s", sp.Body)
	}
	host := strings.TrimSuffix(strings.TrimPrefix(home, "https://"), "/")
	sp, err := a.PageHead(ctx, "https://"+host, host, "/", "zh")
	noErr(t, err)
	if sp == nil || !strings.Contains(sp.Body, `href="https://order.test/directory/`+own.Code+`"`) {
		t.Fatalf("the store's own page lacks its entry: %v", sp)
	}

	// the writer lets no search engine show what they post
	searchOK(t, owner, false, "all")
	if h := pageAt(t, a, pp); h.Robots != "noindex" || strings.Contains(h.Body, "tel:") || strings.Contains(sitemapDoc(t, a, "/sitemap-directory.xml"), pp+"<") {
		t.Fatalf("switched off: %q", h.Robots)
	}

	// addresses: small letters lead to its own; no such entry; the private ones
	if h := pageAt(t, a, "/directory/"+strings.ToLower(person.Code)); h.Status != 301 || h.Location != "/directory/"+person.Code {
		t.Fatalf("small letters: %d %q", h.Status, h.Location)
	}
	if h := pageAt(t, a, "/directory/ZZZZ9999"); h.Status != 404 {
		t.Fatalf("no such entry: %d", h.Status)
	}
	if !app.IsPublicPage("/directory/"+person.Code) || !app.IsPublicPage("/th"+city+"/movers") || !app.IsPublicPage("/directory") ||
		app.IsPublicPage("/directory/new") || app.IsPublicPage("/directory/search") {
		t.Fatal("the directory's pages are public pages")
	}
	if !app.PrivatePage("/directory/new") || !app.PrivatePage("/directory/"+person.Code+"/edit") || app.PrivatePage(pp) {
		t.Fatal("listing and editing are kept from search engines")
	}
	// deleted: gone
	noErr(t, testApp.DeleteYp(ctx, helper, person.Code))
	if h := pageAt(t, a, "/directory/"+person.Code); h.Status != 410 {
		t.Fatalf("deleted: %d", h.Status)
	}
}
