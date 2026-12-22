package app

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// AI 搜索第三批 (docs/GEO_DESIGN.md §6.7, §7): the lists' orders, the
// closing times, the shares and the busiest hours, with numbers worked out
// by hand.

func cityCard(id int64, sales int, rating float64, reviews int, pickup bool, opened, open, close string) *MallStore {
	o, err := time.Parse("2006-01-02", opened)
	if err != nil {
		panic(err)
	}
	s := &MallStore{MonthlySales: sales, Pickup: pickup, reviews: reviews,
		brand:  &Brand{ID: id, IsMain: true},
		branch: &Branch{OpenedAt: &o, OpenTime: open, CloseTime: close, Timezone: "Asia/Manila"}}
	if rating > 0 {
		s.Rating = &rating
	}
	return s
}

func TestCityClosesAt(t *testing.T) {
	for _, c := range []struct {
		open, close string
		at          int
		late        bool
	}{
		{"10:00", "22:00", 22 * 60, false},
		{"17:00", "23:00", 23 * 60, true},     // 23:00 is late
		{"09:00", "22:59", 22*60 + 59, false}, // a minute before is not
		{"11:00", "02:00", 26 * 60, true},     // past midnight: the next day's 02:00
		{"18:00", "24:00", 24 * 60, true},
		{"00:00", "00:00", 48 * 60, true}, // all day: after any other
		{"bad", "22:00", 0, false},
		{"10:00", "", 0, false},
	} {
		at, late := closesAt(&Branch{OpenTime: c.open, CloseTime: c.close})
		if at != c.at || late != c.late {
			t.Fatalf("%s–%s: %d %v, want %d %v", c.open, c.close, at, late, c.at, c.late)
		}
	}
	if at, late := closesAt(nil); at != 0 || late {
		t.Fatal("no branch")
	}
}

func TestRankCity(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	a := cityCard(1, 120, 4.6, 30, true, "2025-01-01", "10:00", "22:00")
	b := cityCard(2, 300, 4.2, 12, false, "2026-11-20", "11:00", "02:00")
	c := cityCard(3, 300, 4.8, 8, true, "2026-11-30", "00:00", "00:00")
	d := cityCard(4, 0, 0, 2, true, "2026-12-01", "17:00", "23:00")
	e := cityCard(5, 45, 4.6, 50, true, "2026-10-01", "09:00", "23:30")
	// e is a brand of its store made later: it opened when the brand did
	e.brand.IsMain, e.brand.CreatedAt = false, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	got := rankCity([]*MallStore{a, b, c, d, e}, now)
	want := map[string][]int64{
		// sold this month, most first; b and c both 300: the higher rated (c 4.8) first; d sold none
		"top": {3, 2, 1, 5},
		// rated with 10 reviews or more (c has 8, d none); a and e both 4.6: more reviews (e 50) first
		"rated": {5, 1, 2},
		// opened in the last 30 days, newest first: d 12-01, c 11-30, b 11-20, e (its brand) 11-15; a long ago
		"new": {4, 3, 2, 5},
		// closing at 23:00 or later, latest first: c all day, b 02:00, e 23:30, d 23:00; a 22:00 is not late
		"late": {3, 2, 5, 4},
		// to pick up from (not b), most sold first: c 300, a 120, e 45, d 0
		"pickup": {3, 1, 5, 4},
	}
	for k, w := range want {
		if !slices.Equal(got[k], w) {
			t.Fatalf("%s: %v, want %v", k, got[k], w)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("lists %v", got)
	}

	// too few for a list: two sold, two late, two rated; one new is enough
	got = rankCity([]*MallStore{a, b, cityCard(6, 0, 0, 0, false, "2020-01-01", "10:00", "21:00")}, now)
	if _, ok := got["top"]; ok {
		t.Fatalf("two stores sold: %v", got)
	}
	if !slices.Equal(got["new"], []int64{2}) || len(got) != 1 {
		t.Fatalf("one new: %v", got)
	}

	// ten places at most; equal ones go to the brand made first
	var many []*MallStore
	for i := range 12 {
		many = append(many, cityCard(int64(100-i), 50, 0, 0, false, "2020-01-01", "10:00", "21:00"))
	}
	if top := rankCity(many, now)["top"]; !slices.Equal(top, []int64{89, 90, 91, 92, 93, 94, 95, 96, 97, 98}) {
		t.Fatalf("ten places: %v", top)
	}

	// a store opening tomorrow is not new yet; one 29½ days ago still is,
	// one 30½ days ago no more
	soon := cityCard(7, 0, 0, 0, false, "2026-12-03", "10:00", "21:00")
	edge := cityCard(8, 0, 0, 0, false, "2026-11-03", "10:00", "21:00")
	gone := cityCard(9, 0, 0, 0, false, "2026-11-02", "10:00", "21:00")
	if n := rankCity([]*MallStore{soon, edge, gone}, now)["new"]; !slices.Equal(n, []int64{8}) {
		t.Fatalf("new: %v", n)
	}
}

func TestWholeShares(t *testing.T) {
	for _, c := range []struct{ in, want []int }{
		{[]int{7, 2, 1}, []int{70, 20, 10}},
		// 66.67 + 33.33: the larger remainder gets the point left
		{[]int{2, 1}, []int{67, 33}},
		// 33.33 each: the first gets it
		{[]int{1, 1, 1}, []int{34, 33, 33}},
		// 45.45 + 27.27 + 27.27: 45 + 27 + 27 = 99, the 0.45 is the largest
		{[]int{5, 3, 3}, []int{46, 27, 27}},
		// 3/8 37.5, 3/8 37.5, 1/8 12.5, 1/8 12.5: 37 + 37 + 12 + 12 = 98, the first two get one
		{[]int{3, 3, 1, 1}, []int{38, 38, 12, 12}},
		{[]int{0, 0}, []int{0, 0}},
	} {
		got := wholeShares(c.in)
		sum := 0
		for _, v := range got {
			sum += v
		}
		if !slices.Equal(got, c.want) || (sum != 100 && sum != 0) {
			t.Fatalf("%v: %v, want %v", c.in, got, c.want)
		}
	}
}

func TestPeakHours(t *testing.T) {
	var h [24]int
	// 11:00 10, 12:00 30, 13:00 25, 18:00 20, 19:00 35: 120 in all;
	// 12–14 has 55 and 18–20 has 55 too: the earlier, 55/120 = 45.8% → 46
	h[11], h[12], h[13], h[18], h[19] = 10, 30, 25, 20, 35
	if from, share := peakHours(h); from != 12 || share != 46 {
		t.Fatalf("lunch: %d %d", from, share)
	}
	// 23:00 10 and 00:00 10 of 25: 23:00–01:00, 80%
	h = [24]int{}
	h[23], h[0], h[12] = 10, 10, 5
	if from, share := peakHours(h); from != 23 || share != 80 {
		t.Fatalf("midnight: %d %d", from, share)
	}
	// 1 of 8 is 12.5%: half goes up, 13
	h = [24]int{}
	for i := range 8 {
		h[i*3] = 1
	}
	if from, share := peakHours(h); from != 0 || share != 13 {
		t.Fatalf("flat: %d %d", from, share)
	}
	if from, share := peakHours([24]int{}); from != 0 || share != 0 {
		t.Fatal("no orders")
	}
}

func TestCityDraft(t *testing.T) {
	manila, _ := time.LoadLocation("Asia/Manila")
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, manila)
	d := &CityData{Month: "2026-11", Orders: 812, Stores: 14,
		TopStores: []string{"一品湘", "茶小白", "好吃党"},
		TopItems:  [][2]string{{"小炒肉", "一品湘"}, {"珍珠奶茶", "茶小白"}},
		Kinds:     []CityShare{{"中餐", 50}, {"茶饮", 30}, {cityDataOther, 20}},
		Delivery:  75, PeakFrom: 11, PeakShare: 46, NewStores: 2}
	in := cityDraft("Makati", from, d, "https://order.test/mall/ph/makati")
	if in.Title != "11 月Makati外卖数据：小炒肉卖得最多" || in.Kind != "report" || in.Scope != "city" || in.Lang != "zh" {
		t.Fatalf("draft: %+v", in)
	}
	text := []string{}
	for _, b := range in.Body {
		text = append(text, b.T+":"+b.X)
	}
	want := []string{
		"p:11 月，Makati在河马点餐上完成的外卖和自取订单里，中餐占 50%，茶饮占 30%。11:00–13:00 是下单最多的两个小时，占全天的 46%。",
		"h:卖得最多的 2 个商品", "table:", "h:下单最多的 3 家店", "table:", "h:各类店铺的订单占比", "bars:",
		"p:卖得最多的是一品湘的小炒肉，下单最多的店是一品湘。外卖占 75%，到店自取占 25%。这个月Makati新开了 2 家店。",
	}
	if len(text) != len(want)+1 || !slices.Equal(text[:len(want)], want) {
		t.Fatalf("body:\n%s", strings.Join(text, "\n"))
	}
	if !strings.Contains(in.Body[len(want)].X, "2026 年 11 月 1–30 日在Makati完成的外卖和自取订单") {
		t.Fatalf("how it was counted: %s", in.Body[len(want)].X)
	}
	if !slices.Equal(in.Body[2].Rows[1], []string{"2", "珍珠奶茶", "茶小白"}) || !slices.Equal(in.Body[4].Rows[2], []string{"3", "好吃党"}) ||
		!slices.Equal(in.Body[6].Rows[2], []string{cityDataOther, "20"}) {
		t.Fatalf("tables: %+v", in.Body)
	}
	// the orders (812) and the stores (14) are not said; no money anywhere
	all := in.Title + in.Dek + strings.Join(text, "") + strings.Join(in.Impact, "")
	for _, b := range in.Body {
		for _, r := range b.Rows {
			all += strings.Join(r, "")
		}
	}
	for _, no := range []string{"812", "14 家", "₱", "$", "元"} {
		if strings.Contains(all, no) {
			t.Fatalf("%q in the draft: %s", no, all)
		}
	}
	// each number for the editor to tick, none ticked, each a phrase of the
	// text so that it is marked there
	facts := []string{}
	for _, f := range in.Facts {
		facts = append(facts, f.X)
		if f.OK {
			t.Fatalf("ticked: %+v", f)
		}
	}
	if !slices.Equal(facts, []string{"卖得最多的是一品湘的小炒肉", "下单最多的店是一品湘", "中餐占 50%", "茶饮占 30%",
		"11:00–13:00 是下单最多的两个小时，占全天的 46%", "外卖占 75%，到店自取占 25%", "新开了 2 家店"}) {
		t.Fatalf("facts: %q", facts)
	}
	for _, st := range newsFactStates(&in, "") {
		if !st.Found || !st.Open {
			t.Fatalf("a fact not in the text: %+v", st)
		}
	}
	if len(in.Sources) != 1 || in.Sources[0].URL != "https://order.test/mall/ph/makati" || len(in.Impact) != 2 {
		t.Fatalf("sources %+v impact %v", in.Sources, in.Impact)
	}

	// a product too long for the title: the title without it; February has 28 days
	d.TopItems[0][0] = strings.Repeat("长", 30)
	in = cityDraft("Makati", time.Date(2027, 2, 1, 0, 0, 0, 0, manila), d, "")
	if in.Title != "2 月Makati外卖数据" || len(in.Sources) != 0 || !strings.Contains(in.Body[len(in.Body)-1].X, "2027 年 2 月 1–28 日") {
		t.Fatalf("long: %q %+v", in.Title, in.Body[len(in.Body)-1])
	}
}
