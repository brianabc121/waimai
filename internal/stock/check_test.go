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

	t.Run("KC-S21 送的东西：摊薄平均成本、不改最近进价、账面为负照样补差", func(t *testing.T) {
		// 1,000 straws at ₱300.00
		l, _ := In(Level{}, g(1000), 30000, true)
		// 500 given for nothing: 300.00 ÷ 1,500 = 0.20 each, the last price stays
		l, adj := In(l, g(500), 0, false)
		if adj != 0 || l.Qty != g(1500) || l.Amount != 30000 || l.LastAmt != 30000 || l.LastQty != g(1000) {
			t.Fatalf("given: adjust %d, %+v", adj, l)
		}
		l, amt := Out(l, g(300)) // 300 × 0.20
		if amt != 6000 || l.Amount != 24000 {
			t.Fatalf("300 used: took %d, %+v", amt, l)
		}
		l, amt = Out(l, g(1500)) // 1,200 for 240.00, 300 more at the last 0.30
		if amt != 33000 || l.Qty != g(-300) || l.Amount != -9000 {
			t.Fatalf("1,500 used: took %d, %+v", amt, l)
		}
		// 500 more given: 200 left worth nothing, the 300 taken at 0.30 made good
		l, adj = In(l, g(500), 0, false)
		if adj != 9000 || l.Qty != g(200) || l.Amount != 0 || l.LastAmt != 30000 {
			t.Fatalf("given below zero: adjust %d, %+v", adj, l)
		}
		l, adj = In(l, g(1000), 28000, true)
		if adj != 0 || l.Qty != g(1200) || l.Amount != 28000 || l.LastAmt != 28000 || l.LastQty != g(1000) {
			t.Fatalf("bought again: adjust %d, %+v", adj, l)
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

	t.Run("SB-S8 送失败带回：放回一瓶水，其余报损", func(t *testing.T) {
		// docs/FAIL_WASTE_STATS_DESIGN.md §7: two teas took milk 400 ml
		// 40.00, pearl 100 g 12.00, cup 2 6.00; two bottles of water 2
		// 12.00; the bag 1 2.00: 72.00 in all
		water := Level{Qty: g(24), Amount: 14400}
		water, sold := Out(water, g(2))
		if sold != 1200 {
			t.Fatalf("2 bottles %d, hand-worked 6.00 × 2 = 12.00", sold)
		}
		// one bottle goes back (KC4), the other is wasted: what is left
		q, amt := Share(g(2), 1200, 1, 2)
		if q != g(1) || amt != 600 {
			t.Fatalf("1 of 2 back: %d %d", q, amt)
		}
		water, _ = In(water, q, amt, false)
		wq, wamt := Share(g(2)-q, 1200-amt, 1, 1)
		if wq != g(1) || wamt != 600 || water.Qty != g(23) || water.Amount != 13800 {
			t.Fatalf("1 wasted %d %d, the book %+v", wq, wamt, water)
		}
		// the teas whole: a line given back all of it takes all it took
		if _, milk := Share(g(400), 4000, 2, 2); milk != 4000 {
			t.Fatalf("the milk of 2 of 2: %d", milk)
		}
		waste := 4000 + 1200 + 600 + wamt + 200
		if waste != 6600 || waste+amt != 7200 {
			t.Fatalf("the waste %d + back %d; hand-worked 66.00 + 6.00 = 72.00", waste, amt)
		}
	})

	t.Run("JJ-S4 店里重做：原来那份报损，按现在的平均成本", func(t *testing.T) {
		// docs/RIDER_SWAP_DESIGN.md §4.9, rule JJ6: two teas took milk 400 ml
		// 40.00, pearl 100 g 12.00, cup 2 6.00, the bag 1 2.00: 60.00. The
		// sale stays (KC6); the portion the rider carried is wasted again at
		// the average cost of now: the same 60.00, the book 120.00 down.
		milk := Level{Qty: g(10000), Amount: 100000} // ₱0.10 / ml
		milk, sold := Out(milk, g(400))
		milk, wasted := Out(milk, g(400))
		if sold != 4000 || wasted != 4000 || milk.Qty != g(9200) || milk.Amount != 92000 {
			t.Fatalf("milk sold %d wasted %d, the book %+v; hand-worked 40.00, 40.00, 9,200 ml 920.00", sold, wasted, milk)
		}
		pearl, cup, bag := Level{Qty: g(1000), Amount: 12000}, Level{Qty: g(100), Amount: 30000}, Level{Qty: g(100), Amount: 20000}
		_, p := Out(pearl, g(100))
		_, c := Out(cup, g(2))
		_, b := Out(bag, g(1))
		if waste := wasted + p + c + b; waste != 6000 || sold+p+c+b+waste != 12000 {
			t.Fatalf("the waste %d; hand-worked 40.00 + 12.00 + 6.00 + 2.00 = 60.00, 120.00 down in all", waste)
		}
		// milk came in at another price before it was made again: 1,000 ml
		// at 100.00 less 400 sold leaves 600 ml 60.00; 1,000 ml at 120.00 in:
		// 1,600 ml 180.00; the waste 400 × 180.00 ÷ 1,600 = 45.00, not the
		// 40.00 of the sale
		m := Level{Qty: g(1000), Amount: 10000}
		m, _ = Out(m, g(400))
		m, _ = In(m, g(1000), 12000, true)
		if _, w := Out(m, g(400)); w != 4500 {
			t.Fatalf("the waste at the new average %d; hand-worked 45.00", w)
		}
	})

	t.Run("KC-S7 半成品管库存：做一批、卖、倒掉", func(t *testing.T) {
		// 生珍珠 1,000 g for 120.00 (0.12 / g), 黑糖 1,000 g for 100.00 (0.10 / g)
		raw := Level{Qty: g(1000), Amount: 12000, LastAmt: 12000, LastQty: g(1000)}
		sugar := Level{Qty: g(1000), Amount: 10000, LastAmt: 10000, LastQty: g(1000)}
		// one cup was sold before any batch: −40 g at nothing (never made)
		pearl, first := Out(Level{}, g(40))
		if first != 0 || pearl.Qty != -g(40) || pearl.Amount != 0 {
			t.Fatalf("the cup before the batch: %d, %+v", first, pearl)
		}
		// a batch: 900 g × 0.12 = 108.00, 120 g × 0.10 = 12.00, in at 120.00 (KC11)
		raw, a := Out(raw, g(900))
		sugar, b := Out(sugar, g(120))
		if a != 10800 || b != 1200 {
			t.Fatalf("the parts %d + %d", a, b)
		}
		// 2,000 g in on −40 g: 1,960 g should be worth 1,960 × 0.06 = 117.60,
		// the cup sold before gets its cost, 2.40 (成本补差 −2.40)
		pearl, adj := In(pearl, g(2000), a+b, true)
		if adj != -240 || pearl.Qty != g(1960) || pearl.Amount != 11760 {
			t.Fatalf("the batch in: adj %d, %+v", adj, pearl)
		}
		// 29 more cups, 40 g each at 2.40: 69.60
		var sold int64
		for range 29 {
			var x int64
			pearl, x = Out(pearl, g(40))
			sold += x
		}
		if sold != 6960 || pearl.Qty != g(800) || pearl.Amount != 4800 {
			t.Fatalf("29 cups %d, %+v", sold, pearl)
		}
		// 4 hours on, 800 g thrown away: all that is left, 48.00
		pearl, waste := Out(pearl, g(800))
		if waste != 4800 || pearl != (Level{LastAmt: 12000, LastQty: g(2000)}) {
			t.Fatalf("thrown away %d, %+v", waste, pearl)
		}
		// 120.00 = 30 cups (0 + 2.40 adjusted + 69.60 = 72.00) + 48.00
		if a+b != first-adj+sold+waste || first-adj+sold != 7200 {
			t.Fatalf("120.00 is not 72.00 + 48.00")
		}
		// a batch that made only 1,900 g: the same 120.00, the first cup
		// 40 × 120.00 ÷ 1,900 = 2.5263 → 2.53; yield 95%
		p2, _ := In(Level{}, g(1900), 12000, true)
		if _, cup := Out(p2, g(40)); cup != 253 {
			t.Fatalf("a cup of the 1,900 g batch %d", cup)
		}
		if y := MulDiv(g(1900), 10000, g(2000)); y != 9500 {
			t.Fatalf("yield %d", y)
		}
		_ = raw
	})

	t.Run("KC-S6 调拨，路上少了", func(t *testing.T) {
		// 总店 生珍珠 10,000 g for 1,200.00 (0.12 / g); 5,000 g sent and
		// held, taken in with nothing between: out at the average then,
		// 600.00 (KC4), 5,000 g / 600.00 left
		hq := Level{Qty: g(10000), Amount: 120000, LastAmt: 120000, LastQty: g(10000)}
		hq, sent := Out(hq, g(5000))
		if sent != 60000 || hq.Qty != g(5000) || hq.Amount != 60000 {
			t.Fatalf("sent %d, %+v", sent, hq)
		}
		// BGC 店 took in 4,800 g: 600.00 × 4,800 ÷ 5,000 = 576.00; lost on
		// the way 200 g, 24.00: 600.00 = 576.00 + 24.00 (KC10)
		got := MulDiv(sent, g(4800), g(5000))
		if got != 57600 || sent-got != 2400 {
			t.Fatalf("taken in %d, lost %d", got, sent-got)
		}
		// BGC 店 had 2,000 g / 260.00: 6,800 g / 836.00, the last price
		// 576.00 for 4,800 g (0.12 / g), the average 836.00 ÷ 6,800 = 0.1229
		bgc := Level{Qty: g(2000), Amount: 26000, LastAmt: 26000, LastQty: g(2000)}
		bgc, adj := In(bgc, g(4800), got, true)
		if adj != 0 || bgc != (Level{Qty: g(6800), Amount: 83600, LastAmt: 57600, LastQty: g(4800)}) {
			t.Fatalf("BGC 店 adj %d, %+v", adj, bgc)
		}
		if _, one := Out(bgc, g(1000)); one != 12294 {
			t.Fatalf("1,000 g at the average %d", one)
		}
		// BGC 店 at −100 g instead (sold at the last price 0.13: −13.00):
		// 4,700 g should be worth 4,700 × 0.12 = 564.00, −13.00 + 576.00 =
		// 563.00, 成本补差 +1.00 (KC5)
		neg := Level{Qty: g(-100), Amount: -1300, LastAmt: 26000, LastQty: g(2000)}
		neg, adj = In(neg, g(4800), got, true)
		if adj != 100 || neg.Qty != g(4700) || neg.Amount != 56400 {
			t.Fatalf("on −100 g: adj %d, %+v", adj, neg)
		}
		// 总店 sends 1,000 g more and calls it back before it is taken in:
		// only held (待扣减), nothing left the book, nothing comes back
		// (2026-12-13: the sender's book gives it only when it is taken in)
	})

	t.Run("KC-S24 在途期间进了货、盘了点，收货时才扣发货店", func(t *testing.T) {
		// 总店 生珍珠 5,000 g for 600.00 (0.12 / g); DB-0001 2,000 g to BGC
		// 店: the book stays, 2,000 g held, 3,000 g there; about 240.00
		hq := Level{Qty: g(5000), Amount: 60000, LastAmt: 60000, LastQty: g(5000)}
		held := g(2000)
		if _, about := Out(hq, held); about != 24000 || hq.Qty-held != g(3000) {
			t.Fatalf("about %d, there %d", about, hq.Qty-held)
		}
		// buys 5,000 g for 750.00: 10,000 g / 1,350.00 (0.135 / g); about
		// 270.00 now
		hq, adj := In(hq, g(5000), 75000, true)
		if adj != 0 || hq.Qty != g(10000) || hq.Amount != 135000 {
			t.Fatalf("bought: adj %d, %+v", adj, hq)
		}
		if _, about := Out(hq, held); about != 27000 {
			t.Fatalf("about %d after buying", about)
		}
		// counts 7,900 g on the shelf: there should be 10,000 − 2,000 =
		// 8,000, short 100 g at 1,350.00 ÷ 10,000 = 13.50: 9,900 g / 1,336.50
		diff := g(7900) - (hq.Qty - held)
		hq, short := Out(hq, -diff)
		if diff != g(-100) || short != 1350 || hq.Qty != g(9900) || hq.Amount != 133650 {
			t.Fatalf("counted: %d, short %d, %+v", diff, short, hq)
		}
		// BGC 店 takes all 2,000 g in: 总店 gives 2,000 × 1,336.50 ÷ 9,900 =
		// 270.00, 7,900 g / 1,066.50 left, nothing held; BGC 店 2,000 g /
		// 270.00
		hq, sent := Out(hq, held)
		if sent != 27000 || hq.Qty != g(7900) || hq.Amount != 106650 {
			t.Fatalf("taken in: sent %d, %+v", sent, hq)
		}
		bgc, adj := In(Level{}, g(2000), MulDiv(sent, g(2000), g(2000)), true)
		if adj != 0 || bgc.Qty != g(2000) || bgc.Amount != 27000 {
			t.Fatalf("BGC 店 adj %d, %+v", adj, bgc)
		}
		// every cent: 600.00 + 750.00 = 13.50 + 270.00 + 1,066.50
		if 60000+75000 != 1350+27000+106650 {
			t.Fatal("the sums")
		}
	})

	t.Run("KC-S25 送的生珍珠调出去，调入店不改最近进价", func(t *testing.T) {
		// 总店 1,000 g given for nothing (KC16): 1,000 g / 0.00, no last price
		hq, adj := In(Level{}, g(1000), 0, false)
		if adj != 0 || hq.Qty != g(1000) || hq.Amount != 0 || hq.LastQty != 0 {
			t.Fatalf("given: adj %d, %+v", adj, hq)
		}
		// (1,001 g and, with 600 g held, 500 g do not go: E2, in the real
		// store test.) DB-0003 1,000 g taken in: 总店 gives 1,000 g at 0.00
		hq, sent := Out(hq, g(1000))
		if sent != 0 || hq.Qty != 0 || hq.Amount != 0 {
			t.Fatalf("sent %d, %+v", sent, hq)
		}
		// BGC 店 had 1,000 g bought for 300.00; in at 0.00 × 1,000 ÷ 1,000 =
		// 0.00 as goods given: 2,000 g / 300.00 (0.15 / g), the last price
		// still 300.00 for 1,000 g, not 0.00
		bgc := Level{Qty: g(1000), Amount: 30000, LastAmt: 30000, LastQty: g(1000)}
		in := MulDiv(sent, g(1000), g(1000))
		bgc, adj = In(bgc, g(1000), in, in != 0)
		if adj != 0 || bgc.Qty != g(2000) || bgc.Amount != 30000 || bgc.LastAmt != 30000 || bgc.LastQty != g(1000) {
			t.Fatalf("BGC 店 adj %d, %+v", adj, bgc)
		}
		if avg := MulDiv(bgc.Amount, g(1), bgc.Qty); avg != 15 {
			t.Fatalf("0.15 a gram, got %d", avg)
		}
	})

	t.Run("KC-S16 更正入库单：价格录错、数量录错", func(t *testing.T) {
		// 鲜奶 RK 10 盒 × ₱95 = 950.00, sold 4,000 ml at 380.00; the price
		// was ₱98: back out at 950.00 (−4,000 at the last price 0.095 is
		// −380.00, KC3 holds), then 980.00 in: the 6,000 left are worth
		// 588.00, the 4,000 sold cost 12.00 more
		l := Level{}
		l, _ = In(l, g(10000), 95000, true)
		l, sold := Out(l, g(4000))
		if sold != 38000 || l.Amount != 57000 {
			t.Fatalf("sold %d, %+v", sold, l)
		}
		l, adj := Back(l, g(10000), 95000)
		if adj != 0 || l.Qty != g(-4000) || l.Amount != -38000 {
			t.Fatalf("back: adjust %d, %+v", adj, l)
		}
		l, adj = In(l, g(10000), 98000, true)
		if adj != -1200 || l.Qty != g(6000) || l.Amount != 58800 {
			t.Fatalf("again: adjust %d, %+v", adj, l)
		}
		// 980.00 = 380.00 + 12.00 + 588.00
		if 98000 != 38000+1200+58800 {
			t.Fatal("the sums")
		}

		// 吸管 RK-1 500 × 0.30 = 150.00, RK-2 500 × 0.35 = 175.00, 800 sold
		// at 260.00; RK-1 was 300 for 90.00: back out 500 / 150.00 leaves
		// −300 / −85.00, KC3 wants −300 × 0.35 = −105.00 (adjust −20.00);
		// 300 / 90.00 in brings it to 0 / 0.00 (adjust +15.00)
		s := Level{}
		s, _ = In(s, g(500), 15000, true)
		s, _ = In(s, g(500), 17500, true)
		s, sold = Out(s, g(800))
		if sold != 26000 || s.Qty != g(200) || s.Amount != 6500 {
			t.Fatalf("straws sold %d, %+v", sold, s)
		}
		s, adj = Back(s, g(500), 15000)
		if adj != -2000 || s.Qty != g(-300) || s.Amount != -10500 {
			t.Fatalf("straws back: adjust %d, %+v", adj, s)
		}
		s, adj = In(s, g(300), 9000, true)
		if adj != 1500 || s.Qty != 0 || s.Amount != 0 {
			t.Fatalf("straws again: adjust %d, %+v", adj, s)
		}
		// all that came in (90.00 + 175.00) is what was sold: 260.00 + 5.00
		if 9000+17500 != 26000+2000-1500 {
			t.Fatal("the straws' sums")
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

// TestStockReplay runs tens of thousands of random receipts, sales, returns,
// receipts corrected and counts and checks KC2–KC4 after every one: the book is the sum of the
// moves, the amount is the sum of their amounts, an empty book is worth 0,
// a book above zero is worth ≥ 0, one below zero is worth qty × the last
// price, and every cent that came in went out or is still there.
func TestStockReplay(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for round := 0; round < 200; round++ {
		var l Level
		var sumQ, sumA, in, out int64
		type sale struct{ q, a int64 }
		var sales, recs []sale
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
				recs = append(recs, sale{q, a})
			case k == 9 && len(recs) > 0 && r.Intn(2) == 0: // a receipt corrected: back out at what it came in at
				j := r.Intn(len(recs))
				c := recs[j]
				recs = append(recs[:j], recs[j+1:]...)
				var adj int64
				l, adj = Back(l, c.q, c.a)
				sumQ -= c.q
				sumA += -c.a + adj
				in -= c.a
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

// KC-S22 (docs/PRICING_CHECK.md, KC17): a note's whole-note discount
// shared into its lines, worked by hand in docs/INVOICE_SCAN_DESIGN.md §7.3.
func TestStockSampleKCS22Spread(t *testing.T) {
	// 生珍珠 240.00, 黑糖 115.00, 椰果 400.00; −20.00 off the note
	// −2000 × 24000 ÷ 75500 = −635.76…, −2000 × 11500 ÷ 75500 = −304.63…,
	// −2000 × 40000 ÷ 75500 = −1059.60…: −635, −304, −1059 = −1998; the 2
	// cents left to the largest fractions, .76 and .63
	a := []int64{24000, 11500, 40000}
	got := Spread(-2000, a, []bool{true, true, true})
	if got[0] != -636 || got[1] != -305 || got[2] != -1059 {
		t.Fatalf("all taken in: %v", got)
	}
	// in at 233.64 + 111.95 + 389.41 = 735.00; + 50.00 delivery = 785.00
	if a[0]+got[0] != 23364 || a[1]+got[1] != 11195 || a[2]+got[2] != 38941 || 23364+11195+38941+5000 != 78500 {
		t.Fatalf("the amounts: %v", got)
	}
	// 黑糖 all refused: −2000 × 24000 ÷ 64000 = −750, × 40000 ÷ 64000 = −1250
	got = Spread(-2000, a, []bool{true, false, true})
	if got[0] != -750 || got[1] != 0 || got[2] != -1250 || 23250+38750+5000 != 67000 {
		t.Fatalf("黑糖 refused: %v", got)
	}
	// tax below the lines, 12% of 755.00 = 90.60: 2880 + 1380 + 4800
	got = Spread(9060, a, []bool{true, true, true})
	if got[0] != 2880 || got[1] != 1380 || got[2] != 4800 {
		t.Fatalf("tax: %v", got)
	}
	// one cent among three of the same: the earlier line
	got = Spread(-1, []int64{100, 100, 100}, []bool{true, true, true})
	if got[0] != -1 || got[1] != 0 || got[2] != 0 {
		t.Fatalf("one cent: %v", got)
	}
	// 2 cents among 1.00, 3.00: −0.5 and −1.5, 0 and −1; the cent left to
	// the larger of the same fraction (.5); 5 cents: 1.25 and 3.75, 1 and 3,
	// the cent left to .75; more off than the lines are worth; no line to
	// share into
	got = Spread(-2, []int64{100, 300}, []bool{true, true})
	if got[0] != 0 || got[1] != -2 {
		t.Fatalf("two cents: %v", got)
	}
	got = Spread(5, []int64{100, 300}, []bool{true, true})
	if got[0] != 1 || got[1] != 4 {
		t.Fatalf("five cents: %v", got)
	}
	if Spread(-500, []int64{100, 300}, []bool{true, true}) != nil {
		t.Fatal("more off than the lines")
	}
	if Spread(-100, []int64{100, 0}, []bool{false, true}) != nil {
		t.Fatal("no line takes part")
	}
	if got = Spread(0, []int64{100}, []bool{true}); got[0] != 0 {
		t.Fatal("nothing to share")
	}
}
