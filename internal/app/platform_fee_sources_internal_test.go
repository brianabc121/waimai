package app

import "testing"

// The mark on 来源占比 (docs/PLATFORM_FEE_DESIGN.md §13.4): the mall's part
// of the orders customers placed themselves, by hand, and the three things
// that must all hold for a merchant to be marked.
//
//	12 mall, 3 link: 12 / 15 = 80%;  4 mall, 16 link: 4 / 20 = 20%: down 60 points
//	1 mall, 2 link: 1 / 3 = 33.3% → 33%;  2 mall, 1 link: 66.7% → 67%
func TestFeeSourceMark(t *testing.T) {
	count := func(mall, web int) FeeSourceCount {
		c := FeeSourceCount{Mall: mall, Web: web}
		c.share()
		return c
	}
	for _, c := range []struct {
		mall, web, want int
	}{{12, 3, 80}, {4, 16, 20}, {1, 2, 33}, {2, 1, 67}, {5, 0, 100}, {0, 7, 0}, {1, 1, 50}} {
		if got := count(c.mall, c.web).MallShare; got == nil || *got != c.want {
			t.Fatalf("%d mall and %d link orders: the mall's share %v, want %d", c.mall, c.web, got, c.want)
		}
	}
	if count(0, 0).MallShare != nil {
		t.Fatal("no orders placed by customers: there is no share to say")
	}
	for _, c := range []struct {
		what        string
		now, before FeeSourceCount
		drop        int
		none, watch bool
	}{
		{"mall orders gave way to link orders", count(4, 16), count(12, 3), 60, false, true},
		{"exactly the 20 points, exactly 10 mall orders before", count(6, 4), count(10, 2), 23, false, true},
		{"19 points is not enough", count(13, 7), count(21, 4), 19, false, false},
		{"too few mall orders before to judge by", count(1, 9), count(9, 1), 80, false, false},
		{"the share fell but link orders did not grow (the mall just had fewer)", count(3, 5), count(12, 5), 33, false, false},
		{"the share rose", count(12, 3), count(10, 10), -30, false, false},
		{"nothing before", count(3, 9), count(0, 0), 0, true, false},
		{"nothing now", count(0, 0), count(12, 3), 0, true, false},
	} {
		drop, watch := feeSourceMark(c.now, c.before)
		if (drop == nil) != c.none || (drop != nil && *drop != c.drop) || watch != c.watch {
			t.Fatalf("%s: drop %v (want %d, none %v), marked %v (want %v)", c.what, drop, c.drop, c.none, watch, c.watch)
		}
	}
	if feeSourceMinMall != 10 || feeSourceDrop != 20 {
		t.Fatalf("the rule the cases above were worked for changed: %d mall orders, %d points", feeSourceMinMall, feeSourceDrop)
	}
}
