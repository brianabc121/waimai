package stock

import (
	"math"
	"math/rand"
	"testing"
)

// g is grams (or ml, or pieces) in thousandths.
func g(n float64) int64 { return int64(math.Round(n * Milli)) }

// TestStockCheckSamples are the hand-worked samples KC-S1 to KC-S4 of
// docs/PRICING_CHECK.md §4 (docs/INVENTORY_DESIGN.md §20.5). The numbers
// were worked by hand; do not copy them from the program's output.
func TestStockCheckSamples(t *testing.T) {
	t.Run("KC-S1 一杯奶茶扣什么、多少钱", func(t *testing.T) {
		const (
			tea, milk, syrup, cupL, cupM, lid, straw, pearl, rawPearl, sugar = 1, 2, 3, 4, 5, 6, 7, 8, 9, 10
			medium, large, morePearl, lessSugar                              = 11, 12, 21, 31
		)
		// average costs that come out in whole cents
		levels := map[int64]Level{
			tea:      {Qty: g(1000), Amount: 80000},  // ₱0.80 / g
			milk:     {Qty: g(10000), Amount: 95000}, // ₱0.095 / ml
			syrup:    {Qty: g(1000), Amount: 6000},   // ₱0.06 / ml
			cupL:     {Qty: g(100), Amount: 32000},   // ₱3.20
			cupM:     {Qty: g(100), Amount: 28000},   // ₱2.80
			lid:      {Qty: g(100), Amount: 9000},    // ₱0.90
			straw:    {Qty: g(100), Amount: 3000},    // ₱0.30
			rawPearl: {Qty: g(1000), Amount: 12000},  // ₱0.12 / g
			sugar:    {Qty: g(1000), Amount: 10000},  // ₱0.10 / g
		}
		rows := []RecipeLine{
			{Stock: tea, Spec: medium, Qty: g(8)}, {Stock: tea, Spec: large, Qty: g(10)},
			{Stock: milk, Spec: medium, Qty: g(80)}, {Stock: milk, Spec: large, Qty: g(120)},
			{Stock: syrup, Spec: medium, Qty: g(20)}, {Stock: syrup, Spec: large, Qty: g(30)},
			{Stock: cupM, Spec: medium, Qty: g(1)}, {Stock: cupL, Spec: large, Qty: g(1)},
			{Stock: lid, Qty: g(1)}, {Stock: straw, Qty: g(1)},
		}
		opts := []OptLine{
			{Choice: morePearl, Stock: pearl, Add: true, Qty: g(40)},
			{Choice: lessSugar, Stock: syrup, Pct: -50},
		}
		semis := map[int64]Semi{pearl: {Batch: g(2000), Parts: []Part{{rawPearl, g(900)}, {sugar, g(120)}}}}

		big := Need(rows, opts, map[int64]int{large: 1, morePearl: 1, lessSugar: 1}, false, semis)
		wantBig := map[int64]int64{tea: g(10), milk: g(120), syrup: g(15), cupL: g(1), lid: g(1), straw: g(1),
			rawPearl: g(18), sugar: g(2.4)}
		same(t, "大杯 · 加珍珠 · 少糖", big, wantBig)
		mid := Need(rows, opts, map[int64]int{medium: 1}, false, semis)
		same(t, "中杯", mid, map[int64]int64{tea: g(8), milk: g(80), syrup: g(20), cupM: g(1), lid: g(1), straw: g(1)})

		cost := func(need map[int64]int64) int64 {
			var sum int64
			for id, q := range need {
				l, amt := Out(levels[id], q)
				levels[id] = l
				sum += amt
			}
			return sum
		}
		if c := cost(big); c != 2710 {
			t.Fatalf("大杯一行 %d, want ₱27.10", c)
		}
		if c := cost(mid); c != 1920 {
			t.Fatalf("中杯一行 %d, want ₱19.20", c)
		}
		// 外卖才扣的袋子: only for takeout
		rows = append(rows, RecipeLine{Stock: 99, Qty: g(1), Only: "takeout"})
		if n := Need(rows, nil, map[int64]int{medium: 1}, false, semis); n[99] != 0 {
			t.Fatalf("a bag for dine-in %v", n)
		}
		if n := Need(rows, nil, map[int64]int{medium: 1}, true, semis); n[99] != g(1) {
			t.Fatalf("no bag for takeout %v", n)
		}
	})

	t.Run("KC-S2 平均成本、四舍五入、出完清零", func(t *testing.T) {
		var l Level
		var adj, amt int64
		l, adj = In(l, g(12000), 114000, true)
		l, adj2 := In(l, g(6000), 61200, true)
		if adj != 0 || adj2 != 0 || l.Qty != g(18000) || l.Amount != 175200 {
			t.Fatalf("after the receipts %+v", l)
		}
		steps := []struct {
			q, amt, left int64
		}{
			{g(320), 3115, 172085},  // 320 × 1,752.00 ÷ 18,000 = 31.1467
			{g(1000), 9733, 162352}, // 1,000 × 1,720.85 ÷ 17,680 = 97.3331
			{g(180), 1752, 160600},  // 180 × 1,623.52 ÷ 16,680 = 17.5200
			{g(16500), 160600, 0},   // the last of it takes all that is left
		}
		for i, s := range steps {
			l, amt = Out(l, s.q)
			if amt != s.amt || l.Amount != s.left {
				t.Fatalf("step %d: took %d left %d, want %d / %d", i, amt, l.Amount, s.amt, s.left)
			}
		}
		if l.Qty != 0 || l.Amount != 0 {
			t.Fatalf("empty but %+v", l)
		}
	})

	t.Run("KC-S3 账面不够照卖，再进货补差", func(t *testing.T) {
		l := Level{Qty: g(50), Amount: 1500, LastAmt: 1500, LastQty: g(50)}
		l, amt := Out(l, g(80))
		if amt != 2400 || l.Qty != g(-30) || l.Amount != -900 {
			t.Fatalf("selling 80 of 50: took %d, %+v", amt, l)
		}
		l, adj := In(l, g(500), 17500, true)
		if adj != -150 || l.Qty != g(470) || l.Amount != 16450 {
			t.Fatalf("the receipt: adjust %d, %+v", adj, l)
		}
		// 15.00 + 175.00 = 24.00 + 1.50 + 164.50
		if 1500+17500 != 2400+150+16450 {
			t.Fatal("the sums")
		}
	})

	t.Run("KC-S4 退货：没做的退回，做了的记损耗，按原来扣的退", func(t *testing.T) {
		milk := Level{Qty: g(10000), Amount: 95000}
		milk, sold := Out(milk, g(360))
		if sold != 3420 {
			t.Fatalf("3 cups of milk %d", sold)
		}
		// not made yet: 1 of 3 comes back
		q, amt := Share(g(360), 3420, 1, 3)
		if q != g(120) || amt != 1140 {
			t.Fatalf("1 of 3: %d %d", q, amt)
		}
		milk, _ = In(milk, q, amt, false)
		// new milk comes in at another price: the line keeps its own
		milk, _ = In(milk, g(12000), 116760, true)
		q2, amt2 := Share(g(240), 3420-1140, 1, 2)
		if q2 != g(120) || amt2 != 1140 {
			t.Fatalf("1 of 2: %d %d", q2, amt2)
		}
		// the last one given back takes what is left
		q3, amt3 := Share(g(120), 1140, 1, 1)
		if q3 != g(120) || amt3 != 1140 {
			t.Fatalf("the last: %d %d", q3, amt3)
		}
	})
}

func same(t *testing.T, what string, got, want map[int64]int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
}

// TestStockReplay runs tens of thousands of random receipts, sales, returns
// and counts and checks KC2–KC4 after every one: the book is the sum of the
// moves, the amount is the sum of their amounts, an empty book is worth 0,
// a book above zero is worth ≥ 0, one below zero is worth qty × the last
// price, and every cent that came in went out or is still there.
func TestStockReplay(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for round := 0; round < 200; round++ {
		var l Level
		var sumQ, sumA, in, out int64
		type sale struct{ q, a int64 }
		var sales []sale
		for i := 0; i < 300; i++ {
			switch k := r.Intn(10); {
			case k < 3: // a receipt at a price that does not divide evenly
				q := int64(r.Intn(20000)+1) * 37
				a := int64(r.Intn(90000) + 1)
				var adj int64
				l, adj = In(l, q, a, true)
				sumQ += q
				sumA += a + adj
				in += a
				out -= adj
			case k < 8: // a sale
				q := int64(r.Intn(4000) + 1)
				var a int64
				l, a = Out(l, q)
				sumQ -= q
				sumA -= a
				out += a
				sales = append(sales, sale{q, a})
			case len(sales) > 0: // part of a sale comes back
				j := r.Intn(len(sales))
				s := sales[j]
				q, a := Share(s.q, s.a, 1, 2)
				var adj int64
				l, adj = In(l, q, a, false)
				sumQ += q
				sumA += a + adj
				out -= a + adj
				sales[j] = sale{s.q - q, s.a - a}
			}
			if l.Qty != sumQ || l.Amount != sumA {
				t.Fatalf("round %d step %d: %+v vs %d / %d", round, i, l, sumQ, sumA)
			}
			switch {
			case l.Qty == 0 && l.Amount != 0:
				t.Fatalf("round %d step %d: empty but worth %d", round, i, l.Amount)
			case l.Qty > 0 && l.Amount < 0:
				t.Fatalf("round %d step %d: worth less than nothing %+v", round, i, l)
			case l.Qty < 0 && l.Amount != l.AtLast(l.Qty):
				t.Fatalf("round %d step %d: below zero at %d, want %d", round, i, l.Amount, l.AtLast(l.Qty))
			}
			if in != out+l.Amount {
				t.Fatalf("round %d step %d: in %d out %d left %d", round, i, in, out, l.Amount)
			}
		}
	}
}

func TestExpandAndLoops(t *testing.T) {
	// 卤汁 made of 酱料 made of 酱油: two levels, then the raw item
	semis := map[int64]Semi{
		1: {Batch: g(1000), Parts: []Part{{2, g(500)}, {3, g(100)}}},
		2: {Batch: g(100), Parts: []Part{{4, g(50)}}},
	}
	got := Expand(map[int64]int64{1: g(200)}, semis)
	same(t, "two levels", got, map[int64]int64{4: g(50), 3: g(20)})
	if Loops(1, semis) {
		t.Fatal("two levels are allowed")
	}
	semis[4] = Semi{Batch: g(10), Parts: []Part{{5, g(1)}}}
	if !Loops(1, semis) {
		t.Fatal("three levels are not")
	}
	semis = map[int64]Semi{1: {Batch: g(10), Parts: []Part{{2, g(1)}}}, 2: {Batch: g(10), Parts: []Part{{1, g(1)}}}}
	if !Loops(1, semis) {
		t.Fatal("made of itself")
	}
	if MulDiv(-5, 1, 2) != -3 || MulDiv(5, 1, 2) != 3 || MulDiv(4, 1, 3) != 1 {
		t.Fatal("rounding half away from zero")
	}
	if Left(g(26400), g(120)) != 220 || Left(g(26400), g(80)) != 330 || Left(g(-5), g(1)) != 0 {
		t.Fatal("还能做")
	}
}
