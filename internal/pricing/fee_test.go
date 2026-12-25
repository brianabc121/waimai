package pricing

import (
	"strings"
	"testing"
)

// The platform's fee (docs/PLATFORM_FEE_DESIGN.md §9.3; PRICING_CHECK.md §4,
// samples FW-S1 – FW-S11). Every number here was worked out by hand in the
// document, not read off the program.
func TestPricingCheckSamplesPlatformFee(t *testing.T) {
	price := func(name string, in Input) Totals {
		t.Helper()
		r, err := Price(in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bad := Check(in, r); bad != nil {
			t.Fatalf("%s:\n%s", name, strings.Join(bad, "\n"))
		}
		return r.Totals
	}
	cases := []struct {
		name string
		in   Input
		// total is what the customer pays; base what the fee is worked out
		// on; mall and own the fee at 5% and at 0.5%
		total, base, mall, own int64
	}{
		// FW-S1, FW-S2: 380.00 + 10.00 + 49.00 = 439.00; 439.00 − 49.00 = 390.00;
		// 390.00 × 5% = 19.50, × 0.5% = 1.95
		{"FW-S1 没有优惠", Input{Lines: []Line{{Key: "rice", Amount: 12000}, {Key: "noodle", Amount: 26000}},
			Fees: Fees{Packaging: 1000, Delivery: 4900}}, 43900, 39000, 1950, 195},
		// FW-S3: 620.00 + 10.00 + 60.00 − 100.00 − 20.00 − 30.00 = 540.00;
		// 540.00 − (60.00 − 20.00) + 30.00 = 530.00 = 620.00 + 10.00 − 100.00; × 5% = 26.50, × 0.5% = 2.65
		{"FW-S3 店铺满减 + 店铺配送费券 + 平台券", Input{Lines: []Line{{Key: "rice", Amount: 36000}, {Key: "noodle", Amount: 26000}},
			Fees: Fees{Packaging: 1000, Delivery: 6000}, Adjustments: []Adjustment{
				{Kind: "promotion", Stage: StageOrder, Amount: 10000},
				{Kind: "store_delivery", Stage: StageDelivery, Amount: 2000},
				{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 3000}}}, 54000, 53000, 2650, 265},
		// FW-S4: 500.00 + 50.00 + 12% of 500.00 = 610.00; 610.00 − 50.00 − 60.00 = 500.00; × 5% = 25.00, × 0.5% = 2.50
		{"FW-S4 外加税 12%", Input{Lines: []Line{{Key: "soup", Amount: 50000}}, Fees: Fees{TaxRateBP: 1200, Delivery: 5000}},
			61000, 50000, 2500, 250},
		// FW-S6 step 1: the 120.00 dish gone: 260.00 + 10.00 + 49.00 = 319.00; base 270.00; × 5% = 13.50
		{"FW-S6 退掉 120.00 的一件以后", Input{Lines: []Line{{Key: "noodle", Amount: 26000}}, Fees: Fees{Packaging: 1000, Delivery: 4900}},
			31900, 27000, 1350, 135},
		// FW-S11: a table, tax in the prices, 20% off, a 10% service charge and 0.84 rounded off:
		// 368.00 − 73.60 = 294.40; service 29.44; 323.84 − 0.84 = 323.00;
		// base 368.00 + 29.44 − 73.60 − 0.84 = 323.00; × 5% = 16.15, × 0.5% = 1.615 → 1.62
		{"FW-S11 堂食含税、8 折、服务费 10%、抹零 0.84", Input{
			Lines: []Line{{Key: "a", Amount: 16900}, {Key: "b", Amount: 16900}, {Key: "w", Amount: 3000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 1000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, PercentBP: 2000},
				{Kind: "round_off", Stage: StageRound, Amount: 84}}}, 32300, 32300, 1615, 162},
		// KF-S8 (评估 96a6f25 第 7 批, the bill read from the stable API): tea 69.00 × 2 and delivery
		// 50.00 = 188.00; base 188.00 − 50.00 = 138.00; × 5% = 6.90, × 0.5% = 0.69
		{"KF-S8 报表样例的外卖单", Input{Lines: []Line{{Key: "tea", Amount: 13800}}, Fees: Fees{Delivery: 5000}},
			18800, 13800, 690, 69},
		// KF-S8 after one tea is refunded (FW7): 69.00 + 50.00 = 119.00; base 69.00; × 5% = 3.45,
		// × 0.5% = 0.345 → 0.35
		{"KF-S8 退掉一杯茶以后", Input{Lines: []Line{{Key: "tea", Amount: 6900}}, Fees: Fees{Delivery: 5000}},
			11900, 6900, 345, 35},
	}
	for _, c := range cases {
		tot := price(c.name, c.in)
		if tot.Total != c.total || FeeBase(tot) != c.base || FeeBasePaid(tot) != c.base {
			t.Errorf("%s: total %d, base %d sold / %d paid; want %d and %d", c.name, tot.Total, FeeBase(tot), FeeBasePaid(tot), c.total, c.base)
		}
		if got := PlatformFee(c.base, 500, 0); got != c.mall {
			t.Errorf("%s: the mall's fee %d, want %d", c.name, got, c.mall)
		}
		if got := PlatformFee(c.base, 50, 0); got != c.own {
			t.Errorf("%s: the own page's fee %d, want %d", c.name, got, c.own)
		}
	}
	// FW-S5: 187.00 × 0.5% = 0.935 → 0.94; 45.00 × 0.5% = 0.225 → 0.23; 0.90 × 0.5% = 0.0045 → 0.00;
	// 4,200.00 × 5% = 210.00, at most 150.00 an order → 150.00
	// FW-S6 step 2: nothing left → 0. FW-S10: 390.00 × 3% = 11.70; × 6% would be 23.40.
	fees := []struct {
		base      int64
		bp        int
		cap, want int64
	}{{18700, 50, 0, 94}, {4500, 50, 0, 23}, {90, 50, 0, 0}, {420000, 500, 15000, 15000}, {420000, 500, 0, 21000},
		{0, 500, 0, 0}, {39000, 300, 0, 1170}, {39000, 600, 0, 2340}, {39000, 0, 0, 0}, {18700, 500, 15000, 935}}
	for _, f := range fees {
		if got := PlatformFee(f.base, f.bp, f.cap); got != f.want {
			t.Errorf("FW-S5: %d at %dbp (cap %d) = %d, want %d", f.base, f.bp, f.cap, got, f.want)
		}
	}
	// FW-S16 (FW15): two of 195.00, 390.00 × 5% = 19.50, corrected to a half, 9.75. One given back:
	// 195.00 × 5% = 9.75, a half of it 4.875 → 4.88; both: nothing. 19.50 corrected up to 25.00, one given
	// back: 9.75 × 25.00 / 19.50 = 12.50. Corrected to nothing: nothing whatever is left. Never corrected: 9.75
	for _, f := range [][4]int64{{975, 1950, 975, 488}, {0, 1950, 975, 0}, {1950, 1950, 975, 975}, {975, 1950, 2500, 1250},
		{975, 1950, 0, 0}, {975, 0, 0, 975}} {
		if got := FeeCorrected(f[0], f[1], f[2]); got != f[3] {
			t.Errorf("FW-S16: %d of an order corrected from %d to %d = %d, want %d", f[0], f[1], f[2], got, f[3])
		}
	}
	// C12 is looked at: totals whose two bases differ are caught
	in := cases[1].in
	r, _ := Price(in)
	r.Totals.DeliveryDiscount -= 100
	caught := false
	for _, p := range Check(in, r) {
		caught = caught || strings.HasPrefix(p, "C12")
	}
	if !caught {
		t.Error("C12: a delivery discount that does not add up is not caught")
	}
	// never below 0, whatever the totals say
	if FeeBase(Totals{Subtotal: 100, GoodsDiscount: 500}) != 0 || FeeBasePaid(Totals{Total: 100, Delivery: 500}) != 0 {
		t.Error("a base below 0")
	}
}
