package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 到店服务's list (docs/MALL_LISTS_DESIGN.md): what a card says, the filters,
// the search, classes and places.

// inMall lists the store in a city of the test's own.
func (s *svcShop) inMall(t *testing.T, city, industry string) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET city=$2, business_type=$3, country_code='PH', currency='PHP',
		mall_listed=true, mall_hidden=false, opened_at=now() WHERE id=$1`, s.branchID, city, industry)
	noErr(t, err)
}

func mallServices(t *testing.T, q app.MallServiceQuery) *app.MallServiceList {
	t.Helper()
	if q.Lang == "" {
		q.Lang = "zh"
	}
	l, err := testApp.MallServices(context.Background(), q)
	noErr(t, err)
	return l
}

// mallCard is the store's card; nil when the list has none.
func mallCard(l *app.MallServiceList, slug string) *app.MallService {
	for i := range l.Stores {
		if l.Stores[i].Slug == slug {
			return &l.Stores[i]
		}
	}
	return nil
}

func linesText(c *app.MallService) string {
	out := []string{}
	for _, l := range c.Lines {
		x := fmt.Sprintf("%s %d分 %d", l.Name, l.Minutes, l.Price)
		if l.From {
			x += "起"
		}
		out = append(out, x)
	}
	return strings.Join(out, " | ")
}

// The card names the shortest service guests book themselves, its times the
// booking page's own (LB3), and the first other one on the store's page.
func TestMallServiceCard(t *testing.T) {
	ctx := context.Background()
	s, city := newHairShop(t), uniq("Card")
	s.inDaytime(t)
	s.inMall(t, city, "hair")
	l := mallServices(t, app.MallServiceQuery{City: city})
	c := mallCard(l, s.slug)
	// 头皮护理 is 30 minutes at 280.00; 男士剪发 is 300.00, more for a senior
	if c == nil || linesText(c) != "头皮护理 30分 28000 | 男士剪发 45分 30000起" {
		t.Fatalf("the card's lines: %+v", c)
	}
	if c.Staff != 2 || c.StaffWord != "发型师" || !c.Visit || c.Home || !c.Looked || c.Reviews != 0 || !c.RatingDefault {
		t.Fatalf("the card: %+v", c)
	}
	free, err := testApp.BookingSlots(ctx, s.slug, app.SlotsInput{From: time.Now().In(s.loc).Format("2006-01-02"), Days: 2,
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.scalp}}})
	noErr(t, err)
	days := free.Days
	if len(c.Times) != 3 || !eqStrings(c.Times, days[0].Times[:3]) || c.Day != days[0].Day || c.InDays != 0 || c.Where != "visit" {
		t.Fatalf("times %v on %s (%d), the booking page's %v", c.Times, c.Day, c.InDays, days[0].Times[:3])
	}
	// the store's own page starts from the same service and says the same time
	// (docs/SERVICE_STORE_STYLE_DESIGN.md FD3)
	soon, err := testApp.BookingSoon(ctx, s.slug)
	noErr(t, err)
	if soon.ItemID != s.scalp || soon.Days[0].Day != c.Day || soon.Days[0].First != c.Times[0] {
		t.Fatalf("the store's page says %+v, the list %s %v", soon.Days[0], c.Day, c.Times)
	}
	// another language: no word for the people, no name made up
	if c := mallCard(mallServices(t, app.MallServiceQuery{City: city, Lang: "th"}), s.slug); c.StaffWord != "" || c.Lines[0].NameTr != "" {
		t.Fatalf("in Thai: %+v", c)
	}
	// a paused store is listed without times
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET paused=true WHERE id=$1`, s.branchID)
	noErr(t, err)
	if c := mallCard(mallServices(t, app.MallServiceQuery{City: city}), s.slug); c == nil || !c.Paused || len(c.Times) != 0 || len(c.Lines) != 2 {
		t.Fatalf("paused: %+v", c)
	}
}

// The filters, the kinds of store around and the order.
func TestMallServiceFilters(t *testing.T) {
	ctx, a, city := context.Background(), testApp, uniq("Filt")
	hair, spa, clean := newHairShop(t), newMassageShop(t), newHomeShop(t)
	for s, ind := range map[*svcShop]string{hair.svcShop: "hair", spa.svcShop: "massage", clean.svcShop: "domestic"} {
		s.inDaytime(t)
		s.inMall(t, city, ind)
	}
	// the spa takes bookings a day ahead: nothing today
	set, err := a.BookingSetupOf(ctx, spa.branchID)
	noErr(t, err)
	set.Settings.LeadMin = 24 * 60
	noErr(t, a.SaveBookingSetup(ctx, spa.branchID, *set, spa.staff0()))
	slugs := func(q app.MallServiceQuery) string {
		t.Helper()
		q.City = city
		l := mallServices(t, q)
		names := map[string]string{hair.slug: "hair", spa.slug: "spa", clean.slug: "clean"}
		out := []string{}
		for _, s := range l.Stores {
			out = append(out, names[s.Slug])
		}
		// whatever is picked, the kinds of store around
		if got := fmt.Sprint(l.Industries); got != "[{hair 1} {massage 1} {domestic 1}]" {
			t.Fatalf("%+v: kinds %s", q, got)
		}
		return fmt.Sprint(strings.Join(out, " "), " later ", l.Later)
	}
	for _, x := range []struct {
		q    app.MallServiceQuery
		want string
	}{
		{app.MallServiceQuery{}, "hair spa clean later 0"},
		{app.MallServiceQuery{Industry: "massage"}, "spa later 0"},
		{app.MallServiceQuery{Industry: "pet"}, " later 0"},
		{app.MallServiceQuery{Home: true}, "clean later 0"},
		{app.MallServiceQuery{Licensed: true}, " later 0"},
		{app.MallServiceQuery{Today: true, Industry: "hair"}, "hair later 0"},
		{app.MallServiceQuery{Today: true, Industry: "massage"}, " later 1"},
	} {
		if got := slugs(x.q); got != x.want {
			t.Errorf("%+v: %q, want %q", x.q, got, x.want)
		}
	}
	// a country the platform turned home visits off in
	noErr(t, a.SaveHomeCountry(ctx, app.HomeCountry{CountryCode: "PH", Enabled: false}, app.AdminActor{ID: 1}))
	t.Cleanup(func() {
		_ = a.SaveHomeCountry(context.Background(), app.HomeCountry{CountryCode: "PH", Enabled: true}, app.AdminActor{ID: 1})
	})
	if got := slugs(app.MallServiceQuery{Home: true}); got != " later 0" {
		t.Errorf("home visits off: %q", got)
	}
	// the spa's guest gave 4 stars: the most reviewed of the city, and below
	// the 5 a store without reviews has
	o := spa.place(t, "pickup", []app.QuoteLineInput{{ItemID: spa.tea, Qty: 1}})
	_, err = a.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, display_name)
		VALUES ($1, $2, 4, 4, 4, '顾客')`, spa.branchID, o.ID)
	noErr(t, err)
	if got := slugs(app.MallServiceQuery{}); got != "spa hair clean later 0" {
		t.Errorf("the most reviewed first: %q", got)
	}
	if got := slugs(app.MallServiceQuery{Sort: "rating"}); got != "hair clean spa later 0" {
		t.Errorf("by score: %q", got)
	}
	_, err = a.MallServices(ctx, app.MallServiceQuery{City: city, Sort: "price"})
	wantCode(t, err, "VALIDATION")
}

// A search looks at the stores' names and their services', in every language.
func TestMallServiceSearch(t *testing.T) {
	ctx, a, city := context.Background(), testApp, uniq("Find")
	hair, spa := newHairShop(t), newMassageShop(t)
	hair.inMall(t, city, "hair")
	spa.inMall(t, city, "massage")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET name='河马足道', name_en='Hippo Spa' WHERE id=$1`, spa.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		VALUES ('item', $1, 'name', 'th', $2, 'นวดทั้งตัว', 'human', '')`, spa.body, spa.branchID)
	noErr(t, err)
	for _, x := range []struct{ q, lang, slug, lines string }{
		{"足道", "zh", spa.slug, "足底按摩 60分 40000 | 全身推拿 60分 60000起"},
		{"hippo", "en", spa.slug, "足底按摩 60分 40000 | 全身推拿 60分 60000起"},
		// the service found comes first
		{"推拿", "zh", spa.slug, "全身推拿 60分 60000起 | 足底按摩 60分 40000"},
		{"นวด", "th", spa.slug, "全身推拿 60分 60000起 | 足底按摩 60分 40000"},
		{"染", "zh", hair.slug, "染发 100分 120000起 | 男士剪发 45分 30000起"},
		// what guests do not book themselves, and goods, are not found
		{"加钟", "zh", "", ""},
		{"洗发水", "zh", "", ""},
		{"100%", "zh", "", ""},
	} {
		q := app.MallServiceQuery{City: city, Q: x.q, Lang: x.lang}
		l := mallServices(t, q)
		n := l.Total
		if n != len(l.Stores) {
			t.Errorf("%s: counted %d, listed %d", x.q, n, len(l.Stores))
		}
		if x.slug == "" {
			if n != 0 {
				t.Errorf("%s finds %+v", x.q, l.Stores)
			}
			continue
		}
		if n != 1 || l.Stores[0].Slug != x.slug || linesText(&l.Stores[0]) != x.lines {
			t.Errorf("%s: %d found, %s", x.q, n, linesText(&l.Stores[0]))
		} else if x.lang == "th" && l.Stores[0].Lines[0].NameTr != "นวดทั้งตัว" {
			t.Errorf("the name in Thai: %+v", l.Stores[0].Lines[0])
		}
	}
}

// The marketplace's "全部" shows the nearest few and says how many there are
// (docs/BOOKING_DESIGN.md §13); so does its search.
func TestMallServicesFirstFewAndTotal(t *testing.T) {
	ctx, at := context.Background(), app.LatLng{-31.5, 88.25} // a spot nobody else is near
	shops := make([]*massageShop, 4)
	for i := range shops {
		shops[i] = newMassageShop(t)
		_, err := testApp.DB.Exec(ctx, `UPDATE branches SET business_type='massage', country_code='PH', lat=$2, lng=$3,
			mall_listed=true, mall_hidden=false, opened_at=now() WHERE id=$1`, shops[i].branchID, at[0]+float64(100*(i+1))/111320.0, at[1])
		noErr(t, err)
	}
	check := func(what string, q app.MallServiceQuery, stores, total int) {
		t.Helper()
		q.At, q.Lang = &at, "zh"
		l := mallServices(t, q)
		if len(l.Stores) != stores || l.Total != total {
			t.Fatalf("%s: %d of %d, want %d of %d", what, len(l.Stores), l.Total, stores, total)
		}
		for i, c := range l.Stores {
			if c.Slug != shops[i].slug || !c.Looked {
				t.Errorf("%s, card %d: %s (looked up: %v), want %s", what, i, c.Slug, c.Looked, shops[i].slug)
			}
		}
	}
	check("the whole list", app.MallServiceQuery{}, 4, 4)
	check("the first three", app.MallServiceQuery{Limit: 3}, 3, 4)
	check("the first two a search finds", app.MallServiceQuery{Q: "推拿", Limit: 2}, 2, 4)
	// one that only comes to homes, where its country has that off, is not
	// counted either
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET service_modes='{home}' WHERE id=$1`, shops[3].branchID)
	noErr(t, err)
	check("without the one that may not come to homes", app.MallServiceQuery{Limit: 3}, 3, 3)
	_, err = testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Limit: -1})
	wantCode(t, err, "VALIDATION")
}

// A store whose shortest service is a class says the next sessions with
// seats left; with none this week, the times of what is booked by the time.
func TestMallServiceClasses(t *testing.T) {
	s, city := newClassShop(t), uniq("Yoga")
	s.inMall(t, city, "fitness")
	// the hair shop's own services go: a studio of classes and private lessons
	_, err := testApp.DB.Exec(context.Background(), `UPDATE menu_items SET online_bookable=false WHERE id = ANY($1)`, []int64{s.cut, s.colour, s.scalp})
	noErr(t, err)
	card := func() *app.MallService {
		t.Helper()
		return mallCard(mallServices(t, app.MallServiceQuery{City: city}), s.slug)
	}
	c := card()
	if linesText(c) != "私教课 60分 150000 | 流瑜伽团课 60分 45000" || len(c.Classes) != 0 || len(c.Times) == 0 {
		t.Fatalf("no sessions yet: %s, %+v", linesText(c), c)
	}
	// tomorrow's first is full for guests online, its second has two left;
	// the day after has more
	full := s.schedule(t, "Ana", "A", s.at(1, 9, 0), 5, 1, 1)
	_, phone := customer(t)
	_, err = s.seat(phone, full, false)
	noErr(t, err)
	s.schedule(t, "Ana", "A", s.at(1, 11, 0), 2, 2, 1)
	// another class of the day
	pilates := s.service(t, 0, app.ItemInput{Name: "普拉提", Price: 50000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true, BookShape: app.ShapeClass, StaffIDs: []int64{s.staff["Ana"], s.staff["Ben"]}, RoomKinds: []int64{s.kinds["教室"]}}})
	in := s.classIn("Ben", "B", s.at(1, 19, 0), 8, 6, 1)
	in.ItemID = pilates
	_, err = testApp.SaveClass(context.Background(), s.branchID, 0, in, s.staff0())
	noErr(t, err)
	s.schedule(t, "Ben", "B", s.at(1, 21, 0), 8, 8, 1)
	s.schedule(t, "Ana", "A", s.at(2, 9, 0), 8, 8, 1)
	c = card()
	if linesText(c) != "流瑜伽团课 60分 45000 | 私教课 60分 150000" || len(c.Times) != 0 || c.InDays != 1 || c.Day != s.day(1).Format("2006-01-02") ||
		len(c.Classes) != 2 || c.Classes[0].At != "11:00" || c.Classes[0].Left != 2 || c.Classes[1].At != "19:00" || c.Classes[1].Left != 6 {
		t.Fatalf("the sessions: %s, %+v", linesText(c), c)
	}
	if l := mallServices(t, app.MallServiceQuery{City: city, Today: true}); len(l.Stores) != 0 || l.Later != 1 {
		t.Fatalf("no class today: %+v", l)
	}
	// a search for the other class: its session only
	if c := mallCard(mallServices(t, app.MallServiceQuery{City: city, Q: "普拉提"}), s.slug); len(c.Classes) != 1 || c.Classes[0].At != "19:00" ||
		linesText(c) != "普拉提 60分 50000 | 流瑜伽团课 60分 45000" {
		t.Fatalf("the other class found: %s, %+v", linesText(c), c)
	}
	// and for the lesson, its times
	if c := mallCard(mallServices(t, app.MallServiceQuery{City: city, Q: "私教"}), s.slug); len(c.Classes) != 0 || len(c.Times) == 0 ||
		linesText(c) != "私教课 60分 150000 | 流瑜伽团课 60分 45000" {
		t.Fatalf("the lesson found: %s, %+v", linesText(c), c)
	}
}

// A place with tables charged by the time is listed with its prices and the
// tables free now, though guests book nothing and it names no people.
func TestMallServiceVenue(t *testing.T) {
	ctx, city := context.Background(), uniq("Pool")
	s := newVenueShop(t, time.Now().Add(6*time.Hour))
	s.inMall(t, city, "venue")
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, PeakPrice: 12000, MinBlocks: 1, GraceMin: 5,
		Peaks: []app.PeakSpan{{Days: []int{0, 1, 2, 3, 4, 5, 6}, From: "18:00", To: "23:00"}}})
	card := func(q app.MallServiceQuery) *app.MallService {
		t.Helper()
		q.City = city
		return mallCard(mallServices(t, q), s.slug)
	}
	c := card(app.MallServiceQuery{Industry: "venue", Today: true})
	if c == nil || linesText(c) != "台球桌 30分 9000起" || !c.Lines[0].Table || len(c.Times) != 0 || c.Venue == nil || *c.Venue != (app.MallVenue{Tables: 3, Free: 3, Open: true}) {
		t.Fatalf("the place: %+v", c)
	}
	s.open(t, "台球2")
	if c := card(app.MallServiceQuery{Q: "台球"}); c == nil || c.Venue.Free != 2 {
		t.Fatalf("one in use: %+v", c)
	}
	// shut now: open again tomorrow
	now := time.Now().In(s.loc)
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET open_time=$2, close_time=$3 WHERE id=$1`, s.branchID, "00:00", now.Format("15:04"))
	noErr(t, err)
	if now.Format("15:04") == "00:00" {
		return // a store open from 00:00 to 00:00 never shuts
	}
	if c := card(app.MallServiceQuery{}); c == nil || c.Venue.Open || c.Venue.OpensAt != "00:00" || !c.Venue.Tomorrow {
		t.Fatalf("shut: %+v", c.Venue)
	}
	if l := mallServices(t, app.MallServiceQuery{City: city, Today: true}); len(l.Stores) != 0 || l.Later != 1 {
		t.Fatalf("shut for today: %+v", l)
	}
}

// 到店服务 for search engines: the stores in plain HTML with the first
// service and its price, in the sitemap, and the store's own site has no
// such page.
func TestMallServicesPage(t *testing.T) {
	ctx, a := context.Background(), seoApp(t)
	s, city := newHairShop(t), uniq("SeoSvc")
	s.inMall(t, city, "hair")
	// the list takes the most reviewed: this one before what other tests left
	others := []int64{}
	noErr(t, a.DB.QueryRow(ctx, `WITH u AS (UPDATE branches SET mall_listed=false WHERE id<>$1 AND mall_listed AND service_modes && ARRAY['visit', 'home'] RETURNING id)
		SELECT coalesce(array_agg(id), '{}') FROM u`, s.branchID).Scan(&others))
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `UPDATE branches SET mall_listed=true WHERE id = ANY($1)`, others) })
	for _, at := range []string{"/services", "/en/services/"} {
		if !app.IsPublicPage(at) {
			t.Fatal(at, "is not a public page")
		}
	}
	h, err := a.PageHead(ctx, "https://order.test", "order.test", "/services", "zh")
	noErr(t, err)
	c := mallCard(mallServices(t, app.MallServiceQuery{CountryCode: "PH", City: city}), s.slug)
	if h == nil || h.Robots != "" || h.Canonical != "https://order.test/services" || !strings.Contains(h.Title, "到店服务") ||
		!strings.Contains(h.Body, "/mall/s/"+s.slug) || !strings.Contains(h.Body, c.Lines[0].Name) || len(h.Alternates) == 0 {
		t.Fatalf("page %+v", h)
	}
	if doc := sitemapDoc(t, a, "/sitemap-mall.xml"); !strings.Contains(doc, "https://order.test/services</loc>") {
		t.Fatal("not in the sitemap")
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET mall_listed=false WHERE id=$1`, s.branchID)
	noErr(t, err)
	h, err = a.PageHead(ctx, "https://order.test", "order.test", "/services", "en")
	noErr(t, err)
	if h == nil || h.Robots == "" {
		t.Fatalf("no store, indexed: %+v", h)
	}
	if doc := sitemapDoc(t, a, "/sitemap-mall.xml"); strings.Contains(doc, "https://order.test/services</loc>") {
		t.Fatal("no store, in the sitemap")
	}
}
