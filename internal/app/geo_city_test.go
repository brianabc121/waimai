package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// AI 搜索第三批 (docs/GEO_DESIGN.md §6.7, §7, §11.2): a city page's lists,
// the monthly data of a city as a draft for the news desk, and the platform
// as one organisation.

type cityShop struct {
	s                 *store
	name, open, close string
}

// nameCity gives the stores their names and hours, in Manila's time.
func nameCity(t *testing.T, shops ...cityShop) {
	t.Helper()
	for _, x := range shops {
		_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET name=$2, open_time=$3, close_time=$4, timezone='Asia/Manila' WHERE id=$1`,
			x.s.branchID, x.name, x.open, x.close)
		noErr(t, err)
	}
}

func rankKeys(l []app.CityRank) []string {
	out := []string{}
	for _, x := range l {
		out = append(out, x.Key)
	}
	return out
}

func rankOf(t *testing.T, l []app.CityRank, key string) app.CityRank {
	t.Helper()
	for _, x := range l {
		if x.Key == key {
			return x
		}
	}
	t.Fatalf("no %s in %v", key, rankKeys(l))
	return app.CityRank{}
}

// rankRows is a list as "name metric" lines.
func rankRows(r app.CityRank) []string {
	out := []string{}
	for _, it := range r.Items {
		out = append(out, strings.TrimSpace(it.Name+" "+it.Metric))
	}
	return out
}

// The lists (§6.7): worked out once a day from what the cards show, kept
// with that day; a list too short is not shown, a store that left is left
// out; the first screen says them with how they are ranked and the first is
// an ordered ItemList.
func TestGEOCityLists(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	s1 := cityStore(t, p, "chinese")
	s2 := cityStore(t, p, "chinese")
	s3 := cityStore(t, p, "drinks")
	s4 := cityStore(t, p, "chinese")
	id, slug := citySlug(t, s1)
	base := "/mall/" + cc + "/" + slug
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	// sold in the last 30 days (月售): 甲 3, 丙 2, 乙 1, 丁 none
	for s, n := range map[*store]int{s1: 3, s3: 2, s2: 1} {
		for range n {
			o := s.place(t, "delivery", s.cart())
			exec(`UPDATE orders SET acceptance_status='accepted' WHERE id=$1`, o.ID)
		}
	}
	nameCity(t, cityShop{s1, "甲店", "10:00", "22:00"}, cityShop{s2, "乙店", "11:00", "02:00"},
		cityShop{s3, "丙店", "00:00", "00:00"}, cityShop{s4, "丁店", "17:00", "23:00"})
	// 丁 opened five days ago; the others 90 days ago
	exec(`UPDATE branches SET opened_at = now() - interval '5 days' WHERE id=$1`, s4.branchID)
	manila, _ := time.LoadLocation("Asia/Manila")
	now := time.Now()
	today := now.In(manila).Format("2006-01-02")
	var opened time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT opened_at FROM branches WHERE id=$1`, s4.branchID).Scan(&opened))

	// none worked out yet: no lists
	c, err := a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if len(c.Lists) != 0 || c.Report != nil {
		t.Fatalf("before: %+v %+v", c.Lists, c.Report)
	}
	_, err = a.MakeCityListsAt(ctx, now, false)
	noErr(t, err)

	c, err = a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	// no store has 10 reviews: no "评分最高"
	if got := rankKeys(c.Lists); !slices.Equal(got, []string{"top", "new", "late", "pickup"}) {
		t.Fatalf("lists %v", got)
	}
	top := rankOf(t, c.Lists, "top")
	if top.Title != "本月最多人点" || !slices.Equal(rankRows(top), []string{"甲店 月售 3", "丙店 月售 2", "乙店 月售 1"}) ||
		top.Note != "按近 30 天在河马点餐上的订单数排序（和店铺卡片上的“月售”是同一个数），"+today+" 更新。" ||
		top.Items[0].Place != "Poblacion · 中餐" || top.Items[1].Place != "Poblacion · 饮品" || top.Items[0].Slug != s1.slug {
		t.Fatalf("top: %+v", top)
	}
	if got := rankRows(rankOf(t, c.Lists, "new")); !slices.Equal(got, []string{"丁店 " + opened.In(manila).Format("2006-01-02") + " 开业"}) {
		t.Fatalf("new: %v", got)
	}
	// 甲 closes at 22:00: not late
	if got := rankRows(rankOf(t, c.Lists, "late")); !slices.Equal(got, []string{"丙店 24 小时营业", "乙店 营业到次日 02:00", "丁店 营业到 23:00"}) {
		t.Fatalf("late: %v", got)
	}
	if got := rankRows(rankOf(t, c.Lists, "pickup")); !slices.Equal(got, []string{"甲店 月售 3", "丙店 月售 2", "乙店 月售 1", "丁店"}) {
		t.Fatalf("pickup: %v", got)
	}

	// in English
	en, err := a.MallCityPage(ctx, cc, slug, "", 1, "en")
	noErr(t, err)
	if l := rankOf(t, en.Lists, "top"); l.Title != "Most ordered this month" || l.Items[0].Metric != "3 sold this month" || !strings.HasSuffix(l.Note, "Updated "+today+".") {
		t.Fatalf("en: %+v", l)
	}

	// the first screen and the structured data
	h := pageAt(t, a, base)
	for _, w := range []string{"<h2>本月最多人点</h2>", "Poblacion · 中餐 · 月售 3", "（和店铺卡片上的“月售”是同一个数）", "<h2>营业到很晚</h2>", "营业到次日 02:00"} {
		if !strings.Contains(h.Body, w) {
			t.Fatalf("first screen lacks %s: %s", w, h.Body)
		}
	}
	var ranked map[string]any
	for _, x := range pageLD(t, h)["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == "ItemList" {
			ranked = m
		}
	}
	if ranked == nil || ranked["name"] != c.H1+" · 本月最多人点" || ranked["numberOfItems"] != float64(3) ||
		ranked["itemListOrder"] != "https://schema.org/ItemListOrderDescending" || !strings.Contains(ranked["description"].(string), today) {
		t.Fatalf("ItemList: %v", ranked)
	}
	if first := ranked["itemListElement"].([]any)[0].(map[string]any); first["name"] != "甲店" || first["position"] != float64(1) ||
		!strings.Contains(h.Body, `href="`+first["url"].(string)) {
		t.Fatalf("first: %v", first)
	}

	// a kind of store: its own lists (中餐: 甲 乙 丁; only two sold, two late)
	ch, err := a.MallCityPage(ctx, cc, slug, "chinese", 1, "zh")
	noErr(t, err)
	if got := rankKeys(ch.Lists); !slices.Equal(got, []string{"new", "pickup"}) {
		t.Fatalf("中餐 lists %v", got)
	}
	if got := rankRows(rankOf(t, ch.Lists, "pickup")); !slices.Equal(got, []string{"甲店 月售 3", "乙店 月售 1", "丁店"}) {
		t.Fatalf("中餐 pickup: %v", got)
	}
	// the second page of a city has none
	if c2, err := a.MallCityPage(ctx, cc, slug, "", 2, "zh"); err == nil && len(c2.Lists) != 0 {
		t.Fatalf("page 2: %v", rankKeys(c2.Lists))
	}

	// kept for the day: a turn the same day does not work them out again,
	// before 03:00 the next day neither, from 03:00 it does
	dayOf := func() string {
		var d time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT day FROM geo_city_lists WHERE plaza_id=$1 AND cat=''`, id).Scan(&d))
		return d.Format("2006-01-02")
	}
	var cats []string
	rows, err := a.DB.Query(ctx, `SELECT cat FROM geo_city_lists WHERE plaza_id=$1 ORDER BY cat`, id)
	noErr(t, err)
	for rows.Next() {
		var k string
		noErr(t, rows.Scan(&k))
		cats = append(cats, k)
	}
	rows.Close()
	if dayOf() != today || !slices.Equal(cats, []string{"", "chinese", "drinks"}) {
		t.Fatalf("kept %s %v", dayOf(), cats)
	}
	local := now.In(manila)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 2, 30, 0, 0, manila)
	_, err = a.MakeCityListsAt(ctx, next, true)
	noErr(t, err)
	if dayOf() != today {
		t.Fatalf("worked out before 03:00: %s", dayOf())
	}
	_, err = a.MakeCityListsAt(ctx, next.Add(time.Hour), true)
	noErr(t, err)
	if want := next.Format("2006-01-02"); dayOf() != want {
		t.Fatalf("the next day: %s, want %s", dayOf(), want)
	}

	// a store leaving the mall leaves the lists at once: top has two left, not shown
	exec(`UPDATE branches SET mall_hidden=true WHERE id=$1`, s3.branchID)
	c, err = a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	// (top: 甲 乙; late: 乙 丁; pickup: 甲 乙 丁)
	if got := rankKeys(c.Lists); !slices.Equal(got, []string{"new", "pickup"}) {
		t.Fatalf("after 丙 left: %v", got)
	}
	if got := rankRows(rankOf(t, c.Lists, "pickup")); !slices.Equal(got, []string{"甲店 月售 3", "乙店 月售 1", "丁店"}) {
		t.Fatalf("pickup after 丙 left: %v", got)
	}
}

// The monthly data (§7): from 03:00 on the 1st, last month of a city with
// enough completed takeaway orders becomes a draft signed 河马数据 — ranks
// and shares, no money; once; an editor publishes it and the city page
// links to it.
func TestGEOCityReport(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	s1 := cityStore(t, p, "chinese")
	s2 := cityStore(t, p, "chinese")
	s3 := cityStore(t, p, "drinks")
	id, slug := citySlug(t, s1)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	manila, _ := time.LoadLocation("Asia/Manila")
	// a month of its own, years ahead, that no other test has orders in
	year := 2031 + int(time.Now().UnixNano()/1e3%40)
	at := func(day, h, m int) time.Time { return time.Date(year, 3, day, h, m, 0, 0, manila) }
	done := func(s *store, service string, when time.Time) *app.Order {
		t.Helper()
		o := s.place(t, service, s.cart())
		end := map[string]string{"delivery": "delivered", "pickup": "picked_up"}[service]
		exec(`UPDATE orders SET acceptance_status='accepted', fulfillment_status=$2, created_at=$3 WHERE id=$1`, o.ID, end, when)
		return o
	}
	// 甲 three delivered (12:10, 12:40, 13:20), 乙 two picked up (19:00,
	// 19:30), 丙 one delivered (12:50): six. 甲's first tea taken back, the
	// way a store takes one back (the order's money follows).
	first := s1.place(t, "delivery", s1.cart())
	var tea int64
	for _, it := range first.Items {
		if it.ItemID == s1.tea {
			tea = it.ID
		}
	}
	_, err := a.VoidLine(ctx, tea, app.VoidInput{ReasonKind: "customer", Reason: "不要了", ExpectedVersion: first.Version}, s1.staff, true)
	noErr(t, err)
	checked(t, "甲's tea taken back", first.ID)
	exec(`UPDATE orders SET acceptance_status='accepted', fulfillment_status='delivered', created_at=$2 WHERE id=$1`, first.ID, at(5, 12, 10))
	done(s1, "delivery", at(5, 12, 40))
	done(s1, "delivery", at(5, 13, 20))
	done(s2, "pickup", at(6, 19, 0))
	done(s2, "pickup", at(6, 19, 30))
	done(s3, "delivery", at(7, 12, 50))
	// not counted: refused, not handed over yet, another month, a platform's
	o := s3.place(t, "delivery", s3.cart())
	exec(`UPDATE orders SET acceptance_status='rejected', created_at=$2 WHERE id=$1`, o.ID, at(8, 12, 0))
	o = s1.place(t, "delivery", s1.cart())
	exec(`UPDATE orders SET acceptance_status='accepted', fulfillment_status='out_for_delivery', created_at=$2 WHERE id=$1`, o.ID, at(8, 12, 0))
	done(s2, "pickup", time.Date(year, 4, 1, 0, 30, 0, 0, manila))
	// 丙 on a delivery platform of the test's country, an order it sent:
	// placed the way staff put one in
	grab, err := a.SavePlatform(ctx, adminActor(t), 0, app.PlatformInput{Name: "CityEats", Prefix: fmt.Sprintf("C%d", time.Now().UnixNano()%1e8),
		Countries: []string{p.cc}, Color: "#123456", Active: true})
	noErr(t, err)
	commission, markup := 2500, 0
	_, err = a.SaveBranchPlatforms(ctx, s3.branchID, 0, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
		ShopRef: uniq("shop-"), OwnCommission: &commission, OwnMarkup: &markup, RoundStep: 100}})
	noErr(t, err)
	g, err := a.PlacePlatformOrder(ctx, s3.branchID, s3.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab, PlatformNo: uniq("GF-"),
		CustomerName: "Ann", Items: []app.StaffLine{{ItemID: s3.chicken, Qty: 2, OptionIDs: []int64{s3.spiceMild}}, {ItemID: s3.tea, Qty: 1}}})
	noErr(t, err)
	checked(t, "丙's Grab order", g.ID)
	exec(`UPDATE orders SET acceptance_status='accepted', fulfillment_status=CASE WHEN service_type='pickup' THEN 'picked_up' ELSE 'delivered' END,
		created_at=$2 WHERE id=$1`, g.ID, at(9, 12, 0))
	nameCity(t, cityShop{s1, "甲店", "00:00", "00:00"}, cityShop{s2, "乙店", "00:00", "00:00"}, cityShop{s3, "丙店", "00:00", "00:00"})
	// 丙 opened that month
	exec(`UPDATE branches SET opened_at=$2 WHERE id=$1`, s3.branchID, at(3, 9, 0))

	month := fmt.Sprintf("%d-03-01", year)
	report := func() (data map[string]any, article int64) {
		t.Helper()
		var raw []byte
		var art *int64
		err := a.DB.QueryRow(ctx, `SELECT data, article_id FROM geo_city_reports WHERE plaza_id=$1 AND month=$2`, id, month).Scan(&raw, &art)
		if err != nil {
			return nil, 0
		}
		noErr(t, json.Unmarshal(raw, &data))
		if art != nil {
			article = *art
		}
		return data, article
	}
	// the 1st before 03:00: not yet
	_, err = a.MakeCityReportsAt(ctx, time.Date(year, 4, 1, 2, 0, 0, 0, manila), 5, 3)
	noErr(t, err)
	if d, _ := report(); d != nil {
		t.Fatalf("before 03:00: %v", d)
	}
	// needing seven orders: kept, no draft, not looked at again
	_, err = a.MakeCityReportsAt(ctx, time.Date(year, 4, 1, 3, 30, 0, 0, manila), 7, 3)
	noErr(t, err)
	if d, art := report(); d == nil || d["skip"] != "orders" || d["orders"] != float64(6) || art != 0 {
		t.Fatalf("too few: %v %d", d, art)
	}
	exec(`DELETE FROM geo_city_reports WHERE plaza_id=$1`, id)
	// needing four stores: kept, no draft
	_, err = a.MakeCityReportsAt(ctx, time.Date(year, 4, 1, 3, 30, 0, 0, manila), 5, 4)
	noErr(t, err)
	if d, art := report(); d == nil || d["skip"] != "stores" || art != 0 {
		t.Fatalf("too few stores: %v %d", d, art)
	}
	exec(`DELETE FROM geo_city_reports WHERE plaza_id=$1`, id)

	_, err = a.MakeCityReportsAt(ctx, time.Date(year, 4, 2, 10, 0, 0, 0, manila), 5, 3)
	noErr(t, err)
	d, artID := report()
	if d == nil || artID == 0 || d["skip"] != nil {
		t.Fatalf("draft: %v %d", d, artID)
	}
	// hand-worked:
	// delivery 4 of 6 = 66.7%, pickup 33.3%: whole, 67 and 33
	// kinds: 中餐 5 of 6 = 83.3%, 饮品 1 = 16.7%: 83 + 16 = 99, 0.7 > 0.3 → 83, 17
	// hours (Manila): 12:00 three, 13:00 one, 19:00 two: 12–14 has four, 4/6 = 66.7% → 67
	// products, portions (2 chicken, 1 tea, 1 water an order): 甲 chicken 6,
	// 乙 chicken 4, 甲 water 3, then the twos — 甲 tea (one taken back), 乙 tea,
	// 乙 water, 丙 chicken: equal ones by store, then by product — then the
	// ones; ten at most, nine here
	want := map[string]any{"month": fmt.Sprintf("%d-03", year), "orders": float64(6), "stores": float64(3), "delivery": float64(67),
		"peak_from": float64(12), "peak_share": float64(67), "new_stores": float64(1)}
	for k, v := range want {
		if d[k] != v {
			t.Fatalf("%s: %v, want %v (%v)", k, d[k], v, d)
		}
	}
	js, _ := json.Marshal(d)
	for _, w := range []string{`"top_stores":["甲店","乙店","丙店"]`, `"kinds":[{"name":"中餐","share":83},{"name":"饮品","share":17}]`,
		`"top_items":[["chicken","甲店"],["chicken","乙店"],["water","甲店"],["tea","甲店"],["tea","乙店"],["water","乙店"],["chicken","丙店"],["tea","丙店"],["water","丙店"]]`} {
		if !strings.Contains(string(js), w) {
			t.Fatalf("want %s in %s", w, js)
		}
	}
	for _, no := range []string{"price", "amount", "total", "money"} {
		if strings.Contains(string(js), no) {
			t.Fatalf("%q in the data: %s", no, js)
		}
	}

	// once: another turn makes no second draft
	_, err = a.MakeCityReportsAt(ctx, time.Date(year, 4, 3, 10, 0, 0, 0, manila), 5, 3)
	noErr(t, err)
	var drafts int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM news_articles WHERE plaza_id=$1 AND byline='河马数据'`, id).Scan(&drafts))
	if drafts != 1 {
		t.Fatalf("%d drafts", drafts)
	}

	// the draft: any editor's to check; each number to tick
	plain, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	art, err := a.NewsDeskArticleOf(ctx, plain, artID)
	noErr(t, err)
	if art.Status != "draft" || art.Title != "3 月"+p.city+"外卖数据：chicken卖得最多" || art.Scope != "city" || art.PlazaID != id ||
		art.Country != p.cc || !art.MayEdit || art.Author.Name != "河马数据" || len(art.Facts) != 7 || !slices.Contains(art.Missing, "facts") {
		t.Fatalf("draft: %+v", art)
	}
	if art.Body[0].X != "3 月，"+p.city+"在河马点餐上完成的外卖和自取订单里，中餐占 83%，饮品占 17%。12:00–14:00 是下单最多的两个小时，占全天的 67%。" ||
		art.Body[2].T != "table" || !slices.Equal(art.Body[2].Rows[3], []string{"4", "tea", "甲店"}) || art.Body[6].T != "bars" ||
		art.Sources[0].URL != "https://order.test/mall/"+cc+"/"+slug {
		t.Fatalf("body: %+v sources %+v", art.Body, art.Sources)
	}
	facts := art.Facts
	for i := range facts {
		facts[i].OK = true
	}
	in := app.NewsIn{Kind: art.Kind, Title: art.Title, Dek: art.Dek, Body: art.Body, Impact: art.Impact, Cover: newsCover(t, lead),
		SectionID: art.SectionID, Scope: art.Scope, Country: art.Country, PlazaID: art.PlazaID, CommentMode: art.CommentMode,
		CommentDays: &art.CommentDays, Sources: art.Sources, Facts: facts,
		Checks: map[string]bool{"facts": true, "sources": true, "no_names": true}}
	_, err = a.SaveNews(ctx, lead, artID, in)
	noErr(t, err)
	st, err := a.PublishNews(ctx, lead, artID)
	noErr(t, err)
	if st != "published" {
		t.Fatalf("published: %s", st)
	}
	v, err := a.NewsDetail(ctx, app.NewsViewer{Lang: "zh", Country: p.cc}, artID)
	noErr(t, err)
	if v.Author.Name != "河马数据" {
		t.Fatalf("byline: %+v", v.Author)
	}
	nh := pageAt(t, a, "/news/"+strconv.FormatInt(artID, 10))
	m := ldScript.FindStringSubmatch(nh.Tags())
	if m == nil {
		t.Fatalf("no structured data: %s", nh.Tags())
	}
	var any_ any
	noErr(t, json.Unmarshal([]byte(m[1]), &any_))
	ld, _ := json.Marshal(any_)
	for _, w := range []string{`"author":[{"@type":"Organization","name":"河马数据"`, `"parentOrganization":{"@id":"https://order.test/#org"}`} {
		if !strings.Contains(string(ld), w) {
			t.Fatalf("news structured data lacks %s: %s", w, ld)
		}
	}
	if !strings.Contains(nh.Body, `<table class="fs-table">`) || !strings.Contains(nh.Body, "<td>83%</td>") {
		t.Fatalf("news first screen: %s", nh.Body)
	}

	// the city page links to it
	c, err := a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Report == nil || c.Report.ID != artID || c.Report.Path != "/news/"+strconv.FormatInt(artID, 10) {
		t.Fatalf("report link: %+v", c.Report)
	}
	h := pageAt(t, a, "/mall/"+cc+"/"+slug)
	if !strings.Contains(h.Body, "每月外卖数据 · <a href=\"/news/"+strconv.FormatInt(artID, 10)+"\">") {
		t.Fatalf("city first screen: %s", h.Body)
	}
}

// A news table and a bar chart (§7): checked like the rest of a news.
func TestNewsTableBlocks(t *testing.T) {
	ctx := context.Background()
	lead, _ := newsEditor(t, true)
	cc := newsCountry()
	save := func(b ...app.NewsBlock) error {
		in := newsReport(t, lead, "local", cc, "表格测试")
		in.Body = append(in.Body, b...)
		_, err := testApp.SaveNews(ctx, lead, 0, in)
		return err
	}
	long := strings.Repeat("长", 101)
	for _, bad := range [][]app.NewsBlock{
		{{T: "table", Rows: [][]string{{"没有表头"}}}},
		{{T: "table", Head: []string{"1", "2", "3", "4", "5", "6", "7"}}},
		{{T: "table", Head: []string{"a"}, Rows: [][]string{{long}}}},
		{{T: "bars", Rows: [][]string{{"中餐", "101"}}}},
		{{T: "bars", Rows: [][]string{{"中餐", "一半"}}}},
		{{T: "bars", Rows: [][]string{{"中餐"}}}},
	} {
		if err := save(bad...); codeOf(err) != "VALIDATION" {
			t.Fatalf("%+v saved: %v", bad, err)
		}
	}
	in := newsReport(t, lead, "local", cc, "表格测试")
	in.Body = append(in.Body, app.NewsBlock{T: "table", Head: []string{"#", "商品"}, Rows: [][]string{{"1", " 小炒肉 ", "多的一格"}, {"", ""}, {"2"}}},
		app.NewsBlock{T: "bars", Rows: [][]string{{"中餐", " 60 "}, {"", "10"}, {"饮品", "40"}}},
		// added and left empty: dropped
		app.NewsBlock{T: "table"}, app.NewsBlock{T: "bars"})
	id, err := testApp.SaveNews(ctx, lead, 0, in)
	noErr(t, err)
	art, err := testApp.NewsDeskArticleOf(ctx, lead, id)
	noErr(t, err)
	tb, bars := art.Body[len(art.Body)-2], art.Body[len(art.Body)-1]
	// cells trimmed and cut to the head, empty rows dropped; a bar without a name dropped
	if fmt.Sprint(tb.Rows) != "[[1 小炒肉] [2 ]]" || fmt.Sprint(bars.Rows) != "[[中餐 60] [饮品 40]]" {
		t.Fatalf("table %v bars %v", tb.Rows, bars.Rows)
	}
}

// The platform as one organisation (§11.2): the same @id on the mall's home
// and the news' publisher; the company website's when there is one, with
// the mall and the platform's other pages as sameAs.
func TestGEOPlatformOrg(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	org := func() map[string]any {
		t.Helper()
		for _, x := range pageLD(t, pageAt(t, a, "/"))["@graph"].([]any) {
			if m := x.(map[string]any); m["@type"] == "Organization" {
				return m
			}
		}
		t.Fatal("no Organization on the mall's home")
		return nil
	}
	o := org()
	if o["@id"] != "https://order.test/#org" || o["name"] != "河马点餐系统" || o["url"] != "https://order.test/" ||
		fmt.Sprint(o["alternateName"]) != "[河马点餐 Hippo Order]" || o["logo"].(map[string]any)["url"] != "https://order.test/icons/hippo-512.png" {
		t.Fatalf("org: %v", o)
	}

	r, err := a.SEOStatus(ctx, "https://order.test")
	noErr(t, err)
	rules := r.Rules
	was := rules.SameAs
	t.Cleanup(func() {
		rules.SameAs = was
		_, _ = a.SaveSEORules(context.Background(), adminActor(t), rules)
	})
	for _, bad := range [][]string{{"http://facebook.com/hippo"}, {"youtube"}, {"https://" + strings.Repeat("a", 300) + ".com"}} {
		rules.SameAs = bad
		if _, err := a.SaveSEORules(ctx, adminActor(t), rules); codeOf(err) != "VALIDATION" {
			t.Fatalf("%v saved: %v", bad, err)
		}
	}
	rules.SameAs = []string{" https://www.youtube.com/@hippo ", "", "https://www.facebook.com/hippo", "https://www.youtube.com/@hippo"}
	saved, err := a.SaveSEORules(ctx, adminActor(t), rules)
	noErr(t, err)
	if fmt.Sprint(saved.SameAs) != "[https://www.youtube.com/@hippo https://www.facebook.com/hippo]" {
		t.Fatalf("saved %v", saved.SameAs)
	}
	a.SiteURL = "https://hippo.test"
	o = org()
	if o["@id"] != "https://hippo.test/#org" || o["url"] != "https://hippo.test/" ||
		fmt.Sprint(o["sameAs"]) != "[https://order.test/ https://www.youtube.com/@hippo https://www.facebook.com/hippo]" {
		t.Fatalf("org with the website: %v", o)
	}
	for _, x := range pageLD(t, pageAt(t, a, "/"))["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == "WebSite" && m["publisher"].(map[string]any)["@id"] != "https://hippo.test/#org" {
			t.Fatalf("website: %v", m)
		}
	}
	if h, err := a.PageHead(ctx, "https://order.test", "order.test", "/", "en"); err != nil || !strings.Contains(h.Tags(), `"name":"Hippo Order"`) {
		t.Fatalf("en: %v %v", err, h)
	}
}
