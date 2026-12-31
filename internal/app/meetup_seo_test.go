package app_test

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// ldEvent is the Event in a meetup page's @graph.
func ldEvent(t *testing.T, h *app.PageHead) map[string]any {
	t.Helper()
	for _, x := range pageLD(t, h)["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == "Event" {
			return m
		}
	}
	t.Fatalf("no Event in %v", h.JSONLD)
	return nil
}

// The channel's map (HZ29) and search engines (HZ67, HZ68): every meetup
// listed has its pin, a private place only an area round a point some
// hundred metres off; a meetup for everyone, without the host's yes, at a
// public place gets schema.org Event (free 0, paid there its amount, AA no
// offer; cancelled, rescheduled with the start before), its city's page and
// the sitemap; one at home, with the host's yes or for the link only is
// noindex and nowhere listed; its post's page is not listed either.
func TestMeetupMapAndSEO(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	c := newMeetupCity(t)
	cc := strings.ToLower(c.p.cc)
	_, slug := citySlug(t, c.s)
	city := "/events/" + cc + "/" + slug

	freeHost, payHost, aaHost := meetupHost(t), meetupHost(t), meetupHost(t)
	free, err := c.start(t, freeHost, func(in *app.MeetupIn) { in.Title, in.FeeKind, in.FeeText = "公园晨跑 "+wordOf("r", 5), "free", "" })
	noErr(t, err)
	pay, err := c.start(t, payHost, func(in *app.MeetupIn) {
		in.Title, in.Category, in.FeeKind, in.FeeText = "陶艺体验 "+wordOf("p", 5), "hobby", "pay", "每人 ₱1,200（含材料）"
		in.StartsAt = time.Now().Add(60 * time.Hour)
	})
	noErr(t, err)
	aa, err := c.start(t, aaHost, nil)
	noErr(t, err)
	home, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) {
		in.Title, in.Category = "家里桌游夜 "+wordOf("h", 5), "hobby"
		in.PlaceKind, in.PlaceName, in.PlaceLine = "private", "我家", "Unit 12B, 5 Rizal St"
	})
	noErr(t, err)
	ask, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) { in.Approve = true })
	noErr(t, err)
	link, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) { in.Audience, in.ToFeed = "link", false })
	noErr(t, err)

	// the map: the first 150 at once, each with its pin
	out, err := testApp.Meetups(ctx, app.MeetupQuery{PlazaID: c.plaza, Map: true})
	noErr(t, err)
	pins := map[int64]*app.MeetupPin{}
	for _, m := range out.Pins {
		pins[m.ID] = m.Pin
	}
	if p := pins[free.ID]; p == nil || p.Lat != c.at[0] || p.Lng != c.at[1] || p.AreaM != 0 {
		t.Fatalf("a public place's pin is its point: %+v", p)
	}
	p := pins[home.ID]
	if p == nil || p.AreaM != 700 {
		t.Fatalf("a private place's pin is an area: %+v", p)
	}
	off := math.Hypot((p.Lat-c.at[0])*111320, (p.Lng-c.at[1])*111320*math.Cos(c.at[0]*math.Pi/180))
	if off < 250 || off > 550 || pins[link.ID] != nil {
		t.Fatalf("the area's middle is %.0f m off; the link's meetup on the map: %v", off, pins[link.ID] != nil)
	}
	if pg := meetupPage(t, 0, home.Code); pg.At[0] != p.Lat || pg.At[1] != p.Lng {
		t.Fatalf("the map and the page give the same point: %v %+v", pg.At, p)
	}
	if len(out.Meetups) != 0 || len(out.Pins) == 0 {
		t.Fatalf("the map is given %d cards and %d pins", len(out.Meetups), len(out.Pins))
	}
	// a pin tapped: its card alone, never the link's by its code
	tapped, err := testApp.Meetups(ctx, app.MeetupQuery{PlazaID: c.plaza, Codes: []string{home.Code, link.Code}})
	noErr(t, err)
	if len(tapped.Meetups) != 1 || tapped.Meetups[0].ID != home.ID || tapped.Meetups[0].PlaceName != "" || tapped.More {
		t.Fatalf("the cards of the pins tapped: %+v", tapped.Meetups)
	}
	if card := listed(t, app.MeetupQuery{PlazaID: c.plaza}, free.ID); card == nil || card.Pin == nil {
		t.Fatal("the list's cards have their pins too")
	}

	// a free one at a public place: Event, price 0
	pp := "/events/" + free.Code
	h := pageAt(t, a, pp)
	if h.Status != 200 || h.Robots != "" || !strings.HasSuffix(h.Canonical, pp) || !strings.Contains(h.Body, "公园晨跑") ||
		!strings.Contains(h.Body, `href="`+city+`"`) || !strings.Contains(h.Body, `href="/events/`+pay.Code+`"`) {
		t.Fatalf("free: %d %q %q %s", h.Status, h.Robots, h.Canonical, h.Body)
	}
	ev := ldEvent(t, h)
	loc := ev["location"].(map[string]any)
	geo := loc["geo"].(map[string]any)
	offer, _ := ev["offers"].(map[string]any)
	pg := meetupPage(t, 0, free.Code)
	if ev["eventStatus"] != "https://schema.org/EventScheduled" || ev["eventAttendanceMode"] != "https://schema.org/OfflineEventAttendanceMode" ||
		geo["latitude"] != c.at[0] || loc["name"] != "BGC 羽毛球馆 3 号场" || offer == nil || offer["price"] != "0" {
		t.Fatalf("free's Event: %v", ev)
	}
	if st, _ := time.Parse(time.RFC3339, ev["startDate"].(string)); !st.Equal(pg.StartsAt.Truncate(time.Second)) {
		t.Fatalf("its start: %v, not %v", ev["startDate"], pg.StartsAt)
	}
	if org := ev["organizer"].(map[string]any); org["@type"] != "Person" || org["name"] != pg.Host.Name {
		t.Fatalf("its host: %v", org)
	}
	// paid there: the amount its words give
	if ev := ldEvent(t, pageAt(t, a, "/events/"+pay.Code)); ev["offers"].(map[string]any)["price"] != "1200" {
		t.Fatalf("paid there: %v", ev["offers"])
	}
	// AA: no offer
	if ev := ldEvent(t, pageAt(t, a, "/events/"+aa.Code)); ev["offers"] != nil {
		t.Fatalf("AA has no price: %v", ev["offers"])
	}

	// rescheduled: the start it had before
	ap := meetupPage(t, aaHost, aa.Code)
	at := c.at
	noErr(t, testApp.EditMeetup(ctx, aaHost, aa.ID, app.MeetupIn{Title: ap.Title, Intro: ap.Intro, Category: ap.Category, StartsAt: ap.StartsAt.Add(3 * time.Hour),
		Minutes: int(ap.EndsAt.Sub(ap.StartsAt).Minutes()), PlaceKind: "public", PlaceName: ap.PlaceName, At: &at, MaxPeople: ap.MaxPeople,
		CloseMinutes: int(ap.StartsAt.Sub(ap.ClosesAt).Minutes()), FeeKind: ap.FeeKind, FeeText: ap.FeeText, Audience: "public", ToFeed: true, Words: "周六来打球"}))
	h = pageAt(t, a, "/events/"+aa.Code)
	ev = ldEvent(t, h)
	before, _ := ev["previousStartDate"].([]any)
	if ev["eventStatus"] != "https://schema.org/EventRescheduled" || len(before) != 1 {
		t.Fatalf("rescheduled: %v", ev)
	}
	if was, _ := time.Parse(time.RFC3339, before[0].(string)); !was.Equal(ap.StartsAt.Truncate(time.Second)) || !strings.Contains(h.Body, "fs-notice") {
		t.Fatalf("the start before: %v, not %v; %s", before[0], ap.StartsAt, h.Body)
	}

	// cancelled: still there, and said so
	noErr(t, testApp.CancelMeetup(ctx, freeHost, free.ID, "下雨了"))
	if ev := ldEvent(t, pageAt(t, a, pp)); ev["eventStatus"] != "https://schema.org/EventCancelled" || ev["offers"].(map[string]any)["availability"] != "https://schema.org/Discontinued" {
		t.Fatalf("cancelled: %v", ev)
	}

	// at home, with the host's yes, for the link only: noindex, no Event, no address
	for name, m := range map[string]*app.SavedMeetup{"home": home, "ask": ask, "link": link} {
		h := pageAt(t, a, "/events/"+m.Code)
		if h.Status != 200 || h.Robots != "noindex" || h.JSONLD != nil || h.Title == "" {
			t.Fatalf("%s: %d %q %v", name, h.Status, h.Robots, h.JSONLD)
		}
	}
	if h := pageAt(t, a, "/events/"+home.Code); strings.Contains(h.Body, "Unit 12B") || strings.Contains(h.Body, "我家") {
		t.Fatalf("a private place's address: %s", h.Body)
	}

	// the city's page: those to come given to search engines
	h = pageAt(t, a, city)
	if h.Status != 200 || h.Robots != "" || h.Canonical != "https://order.test"+city {
		t.Fatalf("city: %d %q %q", h.Status, h.Robots, h.Canonical)
	}
	for code, in := range map[string]bool{pay.Code: true, aa.Code: true, free.Code: false, home.Code: false, ask.Code: false, link.Code: false} {
		if strings.Contains(h.Body, `href="/events/`+code+`"`) != in {
			t.Fatalf("city lists %s: %v; %s", code, !in, h.Body)
		}
	}
	if page := pageLD(t, h)["@graph"].([]any)[0].(map[string]any); page["@type"] != "CollectionPage" {
		t.Fatalf("city data: %v", page)
	}
	if h := pageAt(t, a, "/events"); !strings.Contains(h.Body, `href="`+city+`"`) {
		t.Fatalf("the channel's page lacks the city: %s", h.Body)
	}
	if h := pageAt(t, a, "/events/"+cc+"/no-such-city"); h.Status != 404 {
		t.Fatalf("no such city: %d", h.Status)
	}

	// the sitemap: the city, those given (cancelled too), not the rest
	doc := sitemapDoc(t, a, "/sitemap-events.xml")
	for code, in := range map[string]bool{pay.Code: true, aa.Code: true, free.Code: true, home.Code: false, ask.Code: false, link.Code: false} {
		if strings.Contains(doc, "/events/"+code+"</loc>") != in {
			t.Fatalf("sitemap has %s: %v", code, !in)
		}
	}
	if !strings.Contains(doc, "<loc>https://order.test"+city+"</loc>") || !strings.Contains(sitemapDoc(t, a, "/sitemap.xml"), "/sitemap-events.xml") {
		t.Fatalf("the sitemap lacks the city: %s", doc)
	}

	// the meetup's post is not listed on its own: its meetup's page is
	if h := pageAt(t, a, fmt.Sprintf("/p/%d", pay.PostID)); h.Robots != "noindex" {
		t.Fatalf("a meetup's post: %q", h.Robots)
	}
	// the host lets no search engine show what they post
	searchOK(t, payHost, false, "all")
	if h := pageAt(t, a, "/events/"+pay.Code); h.Robots != "noindex" || strings.Contains(sitemapDoc(t, a, "/sitemap-events.xml"), "/events/"+pay.Code+"<") {
		t.Fatalf("switched off: %q", h.Robots)
	}

	// addresses: a code in small letters leads to its own; a new one is not a page
	if h := pageAt(t, a, "/events/"+strings.ToLower(aa.Code)); h.Status != 301 || h.Location != "/events/"+aa.Code {
		t.Fatalf("small letters: %d %q", h.Status, h.Location)
	}
	if h := pageAt(t, a, "/events/ZZZZ9999"); h.Status != 404 {
		t.Fatalf("no such meetup: %d", h.Status)
	}
	if !app.IsPublicPage("/events/"+aa.Code) || !app.IsPublicPage("/th/events/"+cc+"/"+slug) || !app.IsPublicPage("/events") || app.IsPublicPage("/events/new") {
		t.Fatal("the events' pages are public pages")
	}
}
