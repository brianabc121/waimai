package app

import (
	"reflect"
	"testing"
)

func p64(n int64) *int64 { return &n }

// Prices as printed, worked out by hand: the amount in the store's currency
// times 100 (docs/MENU_IMAGE_IMPORT_DESIGN.md §11).
func TestParseMenuPrice(t *testing.T) {
	good := map[string]int64{
		"₱95":        9500,
		"180P":       18000,
		"P 180":      18000,
		"1,200":      120000,
		"1,200.50":   120050,
		"1.200,50":   120050,
		"1.200":      120000, // three digits after the dot are thousands
		"12,50":      1250,
		"12.5":       1250,
		"8.90":       890,
		"RM 8.90":    890,
		"12K":        1200000,
		"12.5k":      1250000,
		"+15":        1500,
		"１８０":        18000, // full-width digits
		"￥38":        3800,
		"38元":        3800,
		" 95 ":       9500,
		"10,000,000": 1000000000,
		// a K followed by the currency is still thousands (J11): 25 × 1000 = 25,000.00
		"25k đ":    2500000,
		"12K VND":  1200000,
		"12.5K ₫":  1250000,
		"30 K":     3000000,
		"KRW 3500": 350000, // KRW is a currency, not thousands
		"₫25k":     2500000,
		// a short name with a dot, and ",-" for no cents (review 5b80f72 B11-12)
		"Rs. 95":      9500,
		"Rp. 25.000":  2500000,
		"25.000,-":    2500000,
		"Rp 25.000.-": 2500000,
		"95.":         9500,
		"0.50":        50,
	}
	for text, want := range good {
		if got, ok := parseMenuPrice(text); !ok || got != want {
			t.Errorf("%q: got %d %v, want %d", text, got, ok, want)
		}
	}
	// a price that starts with its decimal point is asked for, not read as
	// 100 times more (review 21f1e0c B09+B10+B11+B12a-2: ".50" was 50.00)
	for _, text := range []string{"", "时价", "95-120", "95/110", "95 110", "0", "0.00", "-5", "10,000,001", "1.2.3", "12,5,0", "abc", "9½", "3 for 100",
		".50", "$.75", "₱.50", "+.50", ",50", "RM .90", "P.5", ".200", ".5.0", "Rs.95"} {
		if got, ok := parseMenuPrice(text); ok {
			t.Errorf("%q: accepted as %d", text, got)
		}
	}
}

// 小份 180 / 中份 210 / 大份 240: the item costs the lowest, 180.00, and the
// sizes add 0, 30.00 and 60.00. By hand: 21000-18000 = 3000, 24000-18000 = 6000.
func TestImageRowSpecs(t *testing.T) {
	r := ImageRow{Variants: []ImageVariant{{Name: "大份", Price: p64(24000)}, {Name: "小份", Price: p64(18000)}, {Name: "中份", Price: p64(21000)}}}
	if b := r.base(); b == nil || *b != 18000 {
		t.Fatalf("base: %v", b)
	}
	g := r.specs()
	if len(g) != 1 || g[0].Name != "规格" || g[0].MinSelect != 1 || g[0].MaxSelect != 1 {
		t.Fatalf("group: %+v", g)
	}
	want := []OptionInput{{Name: "大份", PriceDelta: 6000}, {Name: "小份", PriceDelta: 0}, {Name: "中份", PriceDelta: 3000}}
	if !reflect.DeepEqual(g[0].Options, want) {
		t.Fatalf("options: %+v", g[0].Options)
	}
	// one size without a price: the row has no price at all
	r.Variants[1].Price = nil
	if r.base() != nil || r.specs() != nil {
		t.Fatal("a size without a price must leave the row without one")
	}
	// one price only
	one := ImageRow{Price: p64(9500)}
	if b := one.base(); b == nil || *b != 9500 || one.specs() != nil {
		t.Fatal("single price")
	}
}

func TestNames(t *testing.T) {
	same := [][2]string{{"珍珠奶茶", "珍珠 奶茶"}, {"Ａ１ Milk Tea", "a1 milk tea"}, {"鳳梨酥", "凤梨酥"}, {"薯条（大）", "薯条(大)"}}
	for _, p := range same {
		if normName(p[0]) != normName(p[1]) {
			t.Errorf("%q and %q should compare equal: %q / %q", p[0], p[1], normName(p[0]), normName(p[1]))
		}
	}
	near := [][2]string{{"牛肉面", "招牌牛肉面"}, {"黑糖波霸鲜奶茶", "黑糖波霸鲜奶"}, {"Pearl Milk Tea", "Pearl Milk Teas"}}
	for _, p := range near {
		if !nearName(normName(p[0]), normName(p[1])) {
			t.Errorf("%q and %q should be close", p[0], p[1])
		}
	}
	far := [][2]string{{"红烧牛肉面", "招牌牛肉面"}, {"茶", "珍珠奶茶"}, {"奶茶", "珍珠奶茶波霸鲜奶"}, {"绿茶", "红茶"}, {"薯条", "鸡排"}}
	for _, p := range far {
		if nearName(normName(p[0]), normName(p[1])) {
			t.Errorf("%q and %q should not be close", p[0], p[1])
		}
	}
}

func TestClassifyRows(t *testing.T) {
	items := []catItem{
		{ID: 1, Name: "珍珠奶茶", Code: "A1", Category: "奶茶", Price: 11900, Published: true},
		{ID: 2, Name: "冰柠檬茶", Category: "果茶", Price: 6900, Published: true},
		{ID: 3, Name: "招牌牛肉面", Code: "N1", Category: "面", Price: 18000},
	}
	cats := map[string]bool{"奶茶": true, "果茶": true, "面": true}
	rows := []ImageRow{
		{ID: 1, Code: "a1", Category: "奶茶", Name: "珍珠奶茶", Price: p64(11900)},
		{ID: 2, Code: "B1", Category: "果茶", Name: "冰柠檬茶", Price: p64(7400)},
		{ID: 3, Code: "A9", Category: "小吃", Name: "盐酥鸡", Price: p64(15000)},
		{ID: 4, Code: "N1", Category: "面", Name: "红烧牛肉面", Price: p64(19000)},
		{ID: 5, Category: "面", Name: "牛肉面", Price: p64(18000)},
		{ID: 6, Category: "面", Name: "时价鱼"},
		{ID: 7, Category: "小吃", Name: "薯条", Price: p64(8500)},
		{ID: 8, Category: "小吃", Name: "薯 条", Price: p64(9000)},
		{ID: 9, Category: "", Name: "可乐", Price: p64(5000)},
	}
	classifyRows(rows, items, cats)
	type want struct {
		status, decision string
		match            int64
		reasons          []string
		blockers         []string
	}
	wants := []want{
		{"same", "skip", 1, nil, nil},
		{"price", "skip", 2, nil, nil},
		{"new", "create", 0, nil, nil},
		{"fix", "skip", 3, []string{"code_conflict"}, nil},
		{"maybe", "", 3, nil, []string{"need_choice"}},
		{"fix", "skip", 0, []string{"price_missing"}, nil},
		{"fix", "skip", 0, []string{"dup_in_batch"}, nil},
		{"fix", "skip", 0, []string{"dup_in_batch"}, nil},
		{"fix", "skip", 0, []string{"category_missing"}, nil},
	}
	for i, w := range wants {
		r := rows[i]
		var m int64
		if r.Match != nil {
			m = r.Match.ItemID
		}
		if r.Status != w.status || r.Decision != w.decision || m != w.match ||
			!reflect.DeepEqual(append([]string{}, r.Reasons...), append([]string{}, w.reasons...)) ||
			!reflect.DeepEqual(append([]string{}, r.Blockers...), append([]string{}, w.blockers...)) {
			t.Errorf("row %d %s: status=%s decision=%q match=%d reasons=%v blockers=%v; want %+v", r.ID, r.Name, r.Status, r.Decision, m, r.Reasons, r.Blockers, w)
		}
	}
	if rows[0].Code != "A1" {
		t.Errorf("codes are compared in capitals: %q", rows[0].Code)
	}
	// 冰柠檬茶 has no code in the store and B1 is free: it may be written onto it.
	if m := rows[1].Match; !m.CodeDiffers || !m.CodeFree || m.By != "name" {
		t.Errorf("code of row 2: %+v", m)
	}
	if !rows[2].NewCategory || rows[0].NewCategory {
		t.Errorf("new category: %v %v", rows[2].NewCategory, rows[0].NewCategory)
	}
	plan := planRows(rows)
	if plan.Create != 1 || plan.Blocked != 1 {
		t.Errorf("plan: %+v", plan)
	}

	// The merchant's choices survive a second pass; a choice the status no
	// longer allows does not.
	rows[1].Decision, rows[1].Chosen, rows[1].SetCode = "update", true, true
	rows[4].Decision, rows[4].Chosen = "update", true
	rows[0].Decision, rows[0].Chosen = "create", true // "same" cannot be created again
	classifyRows(rows, items, cats)
	if rows[1].Decision != "update" || !rows[1].SetCode || rows[4].Decision != "update" || len(rows[4].Blockers) != 0 {
		t.Errorf("kept choices: %+v / %+v", rows[1], rows[4])
	}
	if rows[0].Decision != "skip" || rows[0].Chosen {
		t.Errorf("an impossible choice goes back to the default: %+v", rows[0])
	}
	// Creating a second item under a code the store already uses is stopped.
	again := []ImageRow{{ID: 1, Code: "A1", Category: "奶茶", Name: "珍珠奶茶", Price: p64(12500), Decision: "create", Chosen: true}}
	classifyRows(again, items, cats)
	if again[0].Status != "price" || !reflect.DeepEqual(again[0].Blockers, []string{"code_taken"}) {
		t.Errorf("code taken: %+v", again[0])
	}
	// The catalogue's price moved: the row that was "same" is "price" now.
	items[0].Price = 12900
	classifyRows(rows, items, cats)
	if rows[0].Status != "price" || rows[0].Decision != "skip" {
		t.Errorf("after a price change: %+v", rows[0])
	}
}

func TestPricesNotIn(t *testing.T) {
	if got := numbersIn("₱1,200 95.00 12,50 1.200.000 A1 ０８ 1.200 1.200,50 1,200.5"); !reflect.DeepEqual(got, []string{"1200", "95", "12.5", "1200000", "1", "8", "1200", "1200.5", "1200.5"}) {
		t.Fatalf("numbers: %v", got)
	}
	items := []ReadItem{
		{PriceText: "₱1,200"},
		{PriceText: "95.00"},
		{Variants: []ReadVariant{{Name: "小", PriceText: "180P"}, {Name: "大", PriceText: "240P"}}},
		{PriceText: "时价"},
	}
	got := pricesNotIn(items, "红烧肉 1200\n炒饭 95\n鱼 180 24O")
	if !reflect.DeepEqual(got, map[int]bool{2: true}) {
		t.Fatalf("unchecked: %v", got)
	}
}
