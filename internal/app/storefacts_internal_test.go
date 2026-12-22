package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The glance put together from each piece, and without the ones a store
// does not have (docs/GEO_DESIGN.md §6.2). The texts are the built-in ones
// (no platform corrections: the app has no database here).
func TestGlancePieces(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC) // 10:00 in Manila
	item := func(name string, price int64, sold int) Item {
		return Item{Name: name, Price: price, Sold: sold, DeliveryAvailable: true, PickupAvailable: true}
	}
	full := &Storefront{
		Branch: &Branch{Name: "好吃党", District: "Legaspi Village", City: "Makati", DeliveryEnabled: true, PickupEnabled: true,
			OpenTime: "10:00", CloseTime: "21:00", Currency: "PHP", Timezone: "Asia/Manila", MinOrderAmount: 10000,
			SchedulingEnabled: true},
		Categories: []Category{{Name: "面", Items: []Item{item("红烧牛肉面", 28000, 40), item("卤肉饭", 18000, 30),
			item("珍珠奶茶", 12000, 25), item("餐具", 0, 99), item("小菜", 15000, 0), item("烤鸭", 48000, 2)}}},
		Rating: ReviewSummary{Average: 4.66, Count: 200, Recent: 132},
	}
	row := factsRow{staffLangs: []string{"zh", "en"}, features: []string{"halal", "private_room", "parking", "wifi"},
		chat: true, queue: true, changed: &at}
	pay := &PayOptions{Cash: true, Channels: []PayChannel{{Name: "GCash", Names: map[string]string{"zh": "GCash"}}, {Name: "Maya"}}}
	zh := (&page{a: &App{}, ctx: ctx, lang: "zh"}).factsOf(full, row, pay, []string{"中餐", "面食"})
	// hand-worked: six products, the free cutlery left out of the range:
	// ₱120 (珍珠奶茶) to ₱480 (烤鸭); the most ordered leave the cutlery out
	// too: 红烧牛肉面 40, 卤肉饭 30, 珍珠奶茶 25
	want := "好吃党位于Makati Legaspi Village，经营中餐、面食。可以外卖、自取，营业时间星期一至星期日 10:00 ~ 21:00。" +
		"共 6 个商品，价格 ₱120–₱480。最多人点的是红烧牛肉面、卤肉饭、珍珠奶茶。付款方式：现金、GCash、Maya。店员会说普通话、英语。" +
		"特色：清真、有包厢、可停车。顾客评分 4.7（132 条评价）。资料更新于 2026-11-28。"
	if zh.Glance != want {
		t.Fatalf("zh glance\n got %s\nwant %s", zh.Glance, want)
	}
	var lines []string
	for _, f := range zh.Facts {
		lines = append(lines, f.Label+"="+f.Text)
	}
	wantLines := "付款方式=现金、GCash、Maya|店员会说=普通话、英语|特色=清真、有包厢、可停车、有 Wi-Fi|起送价=₱100|=可以预约下单|=到店可以扫码排队取号|=可以在线给店铺发消息"
	if strings.Join(lines, "|") != wantLines {
		t.Fatalf("facts\n got %s\nwant %s", strings.Join(lines, "|"), wantLines)
	}
	if zh.PriceRange != "₱120–₱480" || strings.Join(zh.payEn, ", ") != "Cash, GCash, Maya" {
		t.Fatalf("range %q, pay %v", zh.PriceRange, zh.payEn)
	}

	en := (&page{a: &App{}, ctx: ctx, lang: "en"}).factsOf(full, row, pay, []string{"Chinese", "Noodles"})
	wantEn := "好吃党 is in Legaspi Village, Makati, serving Chinese, Noodles. Delivery & Pickup. Hours: Every day 10:00 – 21:00. " +
		"6 products, priced ₱120–₱480. Most ordered: 红烧牛肉面, 卤肉饭, 珍珠奶茶. Payment: Cash, GCash, Maya. Staff speak Mandarin, English. " +
		"Features: Halal, Private dining room, Parking. Rated 4.7 from 132 reviews. Updated 2026-11-28."
	if en.Glance != wantEn {
		t.Fatalf("en glance\n got %s\nwant %s", en.Glance, wantEn)
	}

	// little to say: no place, no kinds, pickup only, four products (no
	// range), nothing ordered yet (the first three, "招牌有"), no payment, no
	// languages, four reviews (no rating), a store that just opened
	opened := time.Date(2026, 12, 1, 16, 30, 0, 0, time.UTC) // 2 December in Manila
	bare := &Storefront{
		Branch:     &Branch{Name: "小店", PickupEnabled: true, OpenTime: "18:00", CloseTime: "02:00", Currency: "PHP", Timezone: "Asia/Manila"},
		Categories: []Category{{Name: "A", Items: []Item{item("甲", 5000, 0), item("乙", 6000, 0), item("丙", 7000, 0), item("丁", 8000, 0)}}},
		Rating:     ReviewSummary{Average: 5, Count: 4},
	}
	got := (&page{a: &App{}, ctx: ctx, lang: "zh"}).factsOf(bare, factsRow{opened: &opened}, nil, nil)
	if want := "这里是小店。可以自取，营业时间星期一至星期日 18:00 ~ 次日02:00。共 4 个商品。招牌有甲、乙、丙。资料更新于 2026-12-02。"; got.Glance != want {
		t.Fatalf("bare glance\n got %s\nwant %s", got.Glance, want)
	}
	if len(got.Facts) != 0 || got.PriceRange != "" {
		t.Fatalf("bare facts %+v %q", got.Facts, got.PriceRange)
	}
	// nothing on sale, no date: the place, the hours
	none := &Storefront{Branch: &Branch{Name: "空店", City: "Makati", OpenTime: "09:00", CloseTime: "09:00"}}
	if got := (&page{a: &App{}, ctx: ctx, lang: "zh"}).factsOf(none, factsRow{}, nil, nil).Glance; got != "空店位于Makati。营业时间全天。" {
		t.Fatalf("empty store %q", got)
	}
}

// The minimum order as the mall's list shows it: the lowest among the
// drawn delivery areas, each at least the store's own.
func TestMinOrderFrom(t *testing.T) {
	drawn := Polygon{{14.55, 121.02}, {14.56, 121.02}, {14.56, 121.03}}
	br := &Branch{MinOrderAmount: 10000}
	for _, x := range []struct {
		zones []Zone
		want  int64
		from  bool
	}{
		{nil, 10000, false},
		{[]Zone{{MinOrder: 5000, Active: true}}, 10000, false}, // not drawn: the store's own
		{[]Zone{{MinOrder: 5000, Active: true, Polygon: drawn}}, 10000, false},
		{[]Zone{{MinOrder: 15000, Active: true, Polygon: drawn}, {MinOrder: 20000, Active: true, Polygon: drawn}}, 15000, true},
		{[]Zone{{MinOrder: 20000, Active: true, Polygon: drawn}, {MinOrder: 30000, Active: false, Polygon: drawn}}, 20000, false},
	} {
		if m, from := minOrderFrom(br, x.zones); m != x.want || from != x.from {
			t.Fatalf("%+v: %d %v, want %d %v", x.zones, m, from, x.want, x.from)
		}
	}
}

// Every text of the facts in all twelve languages, each list's choices too.
func TestFactTextsInEveryLanguage(t *testing.T) {
	keys := []string{}
	for k := range sysTexts {
		if strings.HasPrefix(k, "sys.geo.") {
			keys = append(keys, k)
		}
	}
	for _, c := range StaffLangs {
		keys = append(keys, "sys.seo.jb.lang."+c)
	}
	for _, c := range StoreFeatures {
		keys = append(keys, "sys.geo.ft."+c)
		if featureNamesEn[c] == "" {
			t.Fatalf("no English name for %s", c)
		}
	}
	for _, c := range StaffLangs {
		if staffLangTags[c] == "" {
			t.Fatalf("no language tag for %s", c)
		}
	}
	if len(keys) < 40 {
		t.Fatalf("only %d keys", len(keys))
	}
	for _, k := range keys {
		for _, l := range Langs {
			if strings.TrimSpace(sysTexts[k][l]) == "" {
				t.Fatalf("%s has no %s", k, l)
			}
		}
		// the same names to fill in, in every language
		for _, l := range Langs {
			if holes(sysTexts[k][l]) != holes(sysTexts[k]["en"]) {
				t.Fatalf("%s in %s fills %s, English %s", k, l, holes(sysTexts[k][l]), holes(sysTexts[k]["en"]))
			}
		}
	}
}

// holes are the {names} of a text, sorted.
func holes(s string) string {
	var out []string
	for {
		i := strings.Index(s, "{")
		j := strings.Index(s, "}")
		if i < 0 || j < i {
			break
		}
		out = append(out, s[i+1:j])
		s = s[j+1:]
	}
	sortStrings(out)
	return strings.Join(out, ",")
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
