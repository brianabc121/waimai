package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A store that takes bookings says so where search engines and AI answers
// read it (docs/BOOKING_DESIGN.md §13, docs/SERVICE_DESIGN.md §12 第五批):
// the glance and facts of its page, its first screen and its structured
// data. The prices are those the store's page lists (base price, "起" where
// a senior person costs more), never worked out; the next free time is the
// booking page's first, looked up by the same code.
func TestServiceSearchFacts(t *testing.T) {
	ctx := context.Background()
	s := newHairShop(t)
	a := seoApp(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`UPDATE branches SET business_type='hair', city='Makati' WHERE id=$1`, s.branchID)
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brand))
	own, err := a.StoreHome(ctx, brand, "https://order.test")
	noErr(t, err)
	host := strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/")
	page := func(lang string) *app.PageHead {
		t.Helper()
		h, err := a.PageHead(ctx, "https://"+host, host, "/", lang)
		noErr(t, err)
		if h == nil || h.Status != 200 || h.Facts == nil {
			t.Fatalf("own page: %+v", h)
		}
		return h
	}
	// the booking page's first free time for the first service (男士剪发, anyone, at the store)
	nextFree := func() string {
		t.Helper()
		days, err := a.BookingSlots(ctx, s.slug, app.SlotsInput{From: s.day(0).Format("2006-01-02"), Days: 7, Where: "visit",
			Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut}}})
		noErr(t, err)
		for _, d := range days.Days {
			if len(d.Times) > 0 {
				return d.Day + " " + d.Times[0]
			}
		}
		t.Fatal("the cut has no free time this week")
		return ""
	}

	// ---- a salon that also sells goods ----
	h := page("zh")
	next := nextFree()
	// hand-worked: cut 300.00 (380.00, 450.00 for senior people → 起), colour
	// 1,200.00 (1,500.00, 1,800.00 → 起), scalp care 280.00; Ken and Mia
	// online; the shampoo is goods, not booked
	for _, w := range []string{"可在线预约：男士剪发 ₱300 起、染发 ₱1,200 起、头皮护理 ₱280。", "2 位发型师可约。", "最近空档：" + next + "。",
		"<h3>男士剪发</h3><p>45 分钟</p></div> <span class=\"fs-price\">₱300 起</span>", "<h3>染发</h3><p>100 分钟</p>",
		"<h3>头皮护理</h3><p>30 分钟</p></div> <span class=\"fs-price\">₱280</span>"} {
		if !strings.Contains(h.Body, w) {
			t.Fatalf("want %q in the first screen %s", w, h.Body)
		}
	}
	if !strings.Contains(h.Facts.Glance, "可在线预约：男士剪发") || !hasFact(h.Facts, "可以在线预约") || hasFact(h.Facts, "上门服务") {
		t.Fatalf("facts %+v", h.Facts)
	}
	if !strings.Contains(h.Body, `<li><a href="https://`+host+`/book">可以在线预约</a></li>`) {
		t.Fatalf("no booking link in %s", h.Body)
	}
	st := ldStore(t, pageLD(t, h))
	if st["@type"] != "HairSalon" {
		t.Fatalf("@type %v", st["@type"])
	}
	offers := map[string]map[string]any{}
	for _, x := range st["makesOffer"].([]any) {
		o := x.(map[string]any)
		offers[o["itemOffered"].(map[string]any)["name"].(string)] = o
	}
	if len(offers) != 3 || offers["洗发水"] != nil {
		t.Fatalf("makesOffer %v", offers)
	}
	minPrice := func(name string) any {
		ps, _ := offers[name]["priceSpecification"].(map[string]any)
		return ps["minPrice"]
	}
	if minPrice("男士剪发") != "300.00" || minPrice("染发") != "1200.00" || offers["头皮护理"]["price"] != "280.00" ||
		offers["头皮护理"]["priceCurrency"] != "PHP" {
		t.Fatalf("offers %v", offers)
	}
	// it takes orders too: both actions
	acts, ok := st["potentialAction"].([]any)
	if !ok || len(acts) != 2 || acts[0].(map[string]any)["@type"] != "OrderAction" {
		t.Fatalf("potentialAction %v", st["potentialAction"])
	}
	reserve := acts[1].(map[string]any)
	if reserve["@type"] != "ReserveAction" || reserve["target"].(map[string]any)["urlTemplate"] != "https://"+host+"/book" {
		t.Fatalf("reserve %v", reserve)
	}
	// in English the store's word is left out
	if en := page("en"); !strings.Contains(en.Body, "Book online: 男士剪发 ₱300 from") || !strings.Contains(en.Body, "2 people take bookings online.") {
		t.Fatalf("English first screen %s", en.Body)
	}

	// the merchant's "搜索和 AI" tab: the booking link for the Google profile;
	// the services count as what the page lists (5 products + 3 services)
	tab, err := a.MerchantSEOOf(ctx, s.branchID, 0, "https://order.test")
	noErr(t, err)
	if tab.Book != "https://"+host+"/book?utm_source=google&utm_medium=gbp" {
		t.Fatalf("booking link %q", tab.Book)
	}
	for _, c := range tab.Checks {
		if c.Key == "items" && c.N != 8 {
			t.Fatalf("items %d, want 8", c.N)
		}
	}

	// ---- the same salon taking bookings only ----
	exec(`UPDATE branches SET delivery_enabled=false, pickup_enabled=false WHERE id=$1`, s.branchID)
	exec(`UPDATE menu_items SET published=false WHERE branch_id=$1 AND kind<>'service'`, s.branchID)
	_, err = a.SaveModes(ctx, s.branchID, []string{"visit"}, s.staff0())
	noErr(t, err)
	h = page("zh")
	st = ldStore(t, pageLD(t, h))
	// hand-worked: its services go from 280.00 to 1,200.00
	if !strings.Contains(h.Title, "在线预约") || h.Facts.PriceRange != "₱280–₱1,200" || st["priceRange"] != "₱280–₱1,200" {
		t.Fatalf("title %q, range %q / %v", h.Title, h.Facts.PriceRange, st["priceRange"])
	}
	if r, ok := st["potentialAction"].(map[string]any); !ok || r["@type"] != "ReserveAction" {
		t.Fatalf("potentialAction %v", st["potentialAction"])
	}
	if _, ok := st["areaServed"]; ok {
		t.Fatalf("a store guests come to serves its address: %v", st["areaServed"])
	}

	// ---- coming to homes only: serves its city ----
	_, err = a.SaveModes(ctx, s.branchID, []string{"home"}, s.staff0())
	noErr(t, err)
	h = page("zh")
	st = ldStore(t, pageLD(t, h))
	if !strings.Contains(h.Body, "只上门服务，没有门店接待。") || !hasFact(h.Facts, "上门服务") {
		t.Fatalf("home only: %s", h.Body)
	}
	if area, _ := st["areaServed"].(map[string]any); area["name"] != "Makati" {
		t.Fatalf("areaServed %v", st["areaServed"])
	}

	// ---- nothing booked online: nothing said ----
	exec(`UPDATE menu_items SET published=false WHERE branch_id=$1`, s.branchID)
	h = page("zh")
	if strings.Contains(h.Body, "可在线预约") || hasFact(h.Facts, "可以在线预约") {
		t.Fatalf("a store with nothing to book says it takes bookings: %s", h.Body)
	}
	if _, ok := ldStore(t, pageLD(t, h))["makesOffer"]; ok {
		t.Fatal("makesOffer without services")
	}
}

// A studio with classes says so; its class is offered at the page's price;
// the next free time is that of the first service booked by the time (the
// cut: a class is not booked by the time).
func TestServiceSearchClasses(t *testing.T) {
	ctx := context.Background()
	s := newClassShop(t)
	a := seoApp(t)
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brand))
	own, err := a.StoreHome(ctx, brand, "https://order.test")
	noErr(t, err)
	host := strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/")
	h, err := a.PageHead(ctx, "https://"+host, host, "/", "zh")
	noErr(t, err)
	days, err := a.BookingSlots(ctx, s.slug, app.SlotsInput{From: s.day(0).Format("2006-01-02"), Days: 7, Where: "visit",
		Lines: []app.ServiceLineInput{{Guest: 1, ItemID: s.cut}}})
	noErr(t, err)
	next := ""
	for _, d := range days.Days {
		if len(d.Times) > 0 {
			next = d.Day + " " + d.Times[0]
			break
		}
	}
	if next == "" {
		t.Fatal("the cut has no free time this week")
	}
	// hand-worked: flow yoga 450.00 for 60 minutes, the private lesson 1,500.00
	for _, w := range []string{"有课程表，可以按节约课。", "最近空档：" + next + "。",
		"<h3>流瑜伽团课</h3><p>60 分钟</p></div> <span class=\"fs-price\">₱450</span>", "<h3>私教课</h3><p>60 分钟</p></div> <span class=\"fs-price\">₱1,500</span>"} {
		if !strings.Contains(h.Body, w) {
			t.Fatalf("want %q in %s", w, h.Body)
		}
	}
	found := false
	for _, x := range ldStore(t, pageLD(t, h))["makesOffer"].([]any) {
		o := x.(map[string]any)
		if o["itemOffered"].(map[string]any)["name"] == "流瑜伽团课" {
			found = o["price"] == "450.00"
		}
	}
	if !found {
		t.Fatal("the class is not offered at 450.00")
	}
}

func hasFact(f *app.StoreFacts, text string) bool {
	for _, l := range f.Facts {
		if l.Text == text {
			return true
		}
	}
	return false
}
