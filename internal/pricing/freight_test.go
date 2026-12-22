package pricing

import (
	"slices"
	"testing"
)

// The lines of docs/PARCEL_DESIGN.md §10.3 (PHP, in centavos).
var (
	airGeneral = LinePlan{Calc: CalcFirstExtra, Divisor: 6000, StepG: 500, MinG: 1000,
		FirstG: 1000, FirstPrice: 30000, ExtraG: 500, ExtraPrice: 12000,
		OverG: 30000, OverCm: 120, OverFee: 50000}
	seaGeneral = LinePlan{Calc: CalcTiers, Divisor: 6000, StepG: 500, MinG: 3000,
		Tiers: []Tier{{UpToG: 10000, PerKg: 9500}, {UpToG: 30000, PerKg: 8500}, {PerKg: 7500}}}
	seaBulky = LinePlan{Calc: CalcVolume, StepG: 500, CbmPrice: 900000, MinCC: 100000}
)

// TestFreight checks the edges of JY1–JY6 with numbers worked out by hand.
func TestFreight(t *testing.T) {
	one := func(p LinePlan, boxes ...Box) FreightResult {
		t.Helper()
		r, err := Freight(p, boxes)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// JY1: 30 × 20 × 10 = 6,000 cm³ → 1,000 g by volume; actual 800 g → 1,000 g,
	// exactly the first weight: only the first weight's price
	if r := one(airGeneral, Box{800, 30, 20, 10}); r.ChargeG != 1000 || r.Freight != 30000 || r.Boxes[0].VolumeG != 1000 {
		t.Fatalf("exactly the first weight: %+v", r)
	}
	// 1,001 g → rounded up to 1,500 g: one extra step
	if r := one(airGeneral, Box{1001, 10, 10, 10}); r.ChargeG != 1500 || r.Freight != 42000 {
		t.Fatalf("one gram over the first: %+v", r)
	}
	// a light box is charged the minimum (100 g → 500 g, then the line's 1 kg)
	if r := one(airGeneral, Box{100, 5, 5, 5}); r.ChargeG != 1000 || r.Freight != 30000 {
		t.Fatalf("below the minimum: %+v", r)
	}
	// volume weight rounds up to the gram: 7 × 7 × 7 = 343 cm³ × 1000 ÷ 6000 = 57.17 → 58 g
	if c, _ := airGeneral.ChargeBox(Box{10, 7, 7, 7}); c.VolumeG != 58 || c.ChargeG != 500 {
		t.Fatalf("volume weight: %+v", c)
	}
	// 免抛: no divisor, only the actual weight
	free := airGeneral
	free.Divisor = 0
	if r := one(free, Box{2000, 100, 100, 100}); r.ChargeG != 2000 || r.Boxes[0].VolumeG != 0 || r.Freight != 54000 {
		t.Fatalf("actual weight only: %+v", r)
	}
	// JY6: over in weight and in length is still one surcharge; exactly at the limit is not over
	if r := one(airGeneral, Box{30001, 121, 10, 10}, Box{30000, 120, 10, 10}); r.OverBoxes != 1 || r.Surcharge != 50000 {
		t.Fatalf("surcharge: %+v", r)
	}
	// limits: a box over them cannot go
	lim := airGeneral
	lim.MaxG, lim.MaxCm = 40000, 150
	if r := one(lim, Box{1000, 151, 10, 10}); !r.TooBig || !r.Boxes[0].TooBig {
		t.Fatalf("too big: %+v", r)
	}
	// JY4: exactly the end of a tier is in it ("到 10 kg" includes 10 kg)
	if r := one(seaGeneral, Box{10000, 10, 10, 10}); r.Tier != 1 || r.Freight != 95000 {
		t.Fatalf("end of a tier: %+v", r)
	}
	if r := one(seaGeneral, Box{10001, 10, 10, 10}); r.Tier != 2 || r.ChargeG != 10500 || r.Freight != 89250 {
		t.Fatalf("past a tier: %+v", r)
	}
	// a price per kg that is not whole: 3,500 g × ₱95.55 = 334.425 → 334.43, rounded once
	odd := seaGeneral
	odd.Tiers = []Tier{{UpToG: 10000, PerKg: 9555}, {PerKg: 9000}}
	if r := one(odd, Box{3500, 10, 10, 10}); r.Freight != 33443 {
		t.Fatalf("rounded once: %+v", r)
	}
	// dips: 10 kg at ₱95 = 950.00 but 10.5 kg at ₱85 = 892.50; 30 kg at ₱85 =
	// 2,550.00 but 30.5 kg at ₱75 = 2,287.50
	if d := seaGeneral.TierDips(); !slices.Equal(d, []int64{10000, 30000}) {
		t.Fatalf("dips: %v", d)
	}
	if d := airGeneral.TierDips(); len(d) != 0 {
		t.Fatalf("no tiers, no dips: %v", d)
	}
	// JY5: the least volume
	if r := one(seaBulky, Box{5000, 40, 40, 40}); r.CC != 100000 || r.Freight != 90000 {
		t.Fatalf("least volume: %+v", r)
	}
	// 0.0101 m³ rounds up to 0.02 m³ … still under the least
	if r := one(seaBulky, Box{5000, 101, 100, 1}); r.CC != 100000 {
		t.Fatalf("volume rounding: %+v", r)
	}
	if r := one(seaBulky, Box{5000, 101, 100, 11}); r.CC != 120000 || r.Freight != 108000 {
		t.Fatalf("volume rounding up: %+v", r)
	}
	// bad input
	if _, err := Freight(airGeneral, nil); err != ErrNoBoxes {
		t.Fatalf("no boxes: %v", err)
	}
	if _, err := Freight(airGeneral, []Box{{0, 1, 1, 1}}); err != ErrBadBox {
		t.Fatalf("no weight: %v", err)
	}
	bad := seaGeneral
	bad.Tiers = []Tier{{UpToG: 10000, PerKg: 1}, {UpToG: 5000, PerKg: 1}, {PerKg: 1}}
	if _, err := Freight(bad, []Box{{1, 1, 1, 1}}); err != ErrBadPlan {
		t.Fatalf("tiers out of order: %v", err)
	}
	// JY7, JY8
	if StorageDays([]int{34, 15}, 30) != 4 || StorageDays([]int{30, 0}, 30) != 0 {
		t.Fatal("storage days")
	}
	if v, _ := Insurance(50000, 200, 2000); v != 2000 {
		t.Fatalf("the least insurance: %d", v)
	}
	if v, _ := Insurance(123456, 150, 0); v != 1852 { // 1,234.56 × 1.5% = 18.5184 → 18.52
		t.Fatalf("insurance rounding: %d", v)
	}
	if v, _ := Convert(12345, 7543); v != 93118 { // ¥123.45 × 7.543 = 931.17735 → 931.18
		t.Fatalf("convert: %d", v)
	}
}

// TestPricingCheckSamplesParcel is docs/PRICING_CHECK.md §4 S54–S57
// (docs/PARCEL_DESIGN.md §10.3 JY-S1–JY-S4): every number worked out by hand.
func TestPricingCheckSamplesParcel(t *testing.T) {
	// S54 JY-S1: one box 40 × 30 × 25, 4.32 kg on air general
	r, err := Freight(airGeneral, []Box{{4320, 40, 30, 25}})
	if err != nil || r.Boxes[0].VolumeG != 5000 || r.ChargeG != 5000 || r.Freight != 126000 || r.Surcharge != 0 {
		t.Fatalf("S54 freight: %+v %v", r, err)
	}
	storage := int64(StorageDays([]int{34, 15}, 30)) * 500
	declared, _ := Convert(80000, 7500) // ¥800.00 at 7.5
	ins, _ := Insurance(declared, 200, 2000)
	if storage != 2000 || declared != 600000 || ins != 12000 {
		t.Fatalf("S54 storage %d declared %d insurance %d", storage, declared, ins)
	}
	lines := []Line{{Key: "freight", Amount: 126000}, {Key: "reinforce", Amount: 5000}, {Key: "photo", Amount: 4000},
		{Key: "storage", Amount: 2000}, {Key: "insurance", Amount: 12000}}
	res, err := Price(Input{Lines: lines, Adjustments: []Adjustment{{Kind: "store_threshold", Stage: StageOrder, Amount: 10000}}})
	if err != nil {
		t.Fatal(err)
	}
	disc := []int64{}
	for _, l := range res.Lines {
		disc = append(disc, l.Discount)
	}
	if res.Totals.Subtotal != 149000 || res.Totals.GoodsDiscount != 10000 || res.Totals.Total != 139000 ||
		!slices.Equal(disc, []int64{8456, 336, 269, 134, 805}) {
		t.Fatalf("S54: %+v %v", res.Totals, disc)
	}

	// S55 JY-S2: two boxes, each rounded on its own; the second is too long
	r, err = Freight(airGeneral, []Box{{9800, 50, 37, 40}, {3210, 122, 20, 15}})
	if err != nil || r.Boxes[0].VolumeG != 12334 || r.Boxes[0].ChargeG != 12500 || r.Boxes[1].ChargeG != 6500 ||
		!r.Boxes[1].Over || r.ChargeG != 19000 || r.Freight != 462000 || r.Surcharge != 50000 {
		t.Fatalf("S55 freight: %+v %v", r, err)
	}
	res, err = Price(Input{Lines: []Line{{Key: "freight", Amount: 462000}, {Key: "over", Amount: 50000}},
		Fees:        Fees{Delivery: 15000},
		Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 20000}}})
	if err != nil || res.Totals.Total != 507000 || res.Lines[0].Discount != 18047 || res.Lines[1].Discount != 1953 ||
		res.Totals.Delivery != 15000 {
		t.Fatalf("S55: %+v %+v %v", res.Totals, res.Lines, err)
	}

	// S56 JY-S3: (a) the least weight, (b) a dip, (c) by volume
	if r, _ := Freight(seaGeneral, []Box{{2100, 30, 20, 15}}); r.Boxes[0].VolumeG != 1500 || r.ChargeG != 3000 || r.Freight != 28500 {
		t.Fatalf("S56 (a): %+v", r)
	}
	if r, _ := Freight(seaGeneral, []Box{{30400, 60, 50, 45}}); r.Boxes[0].VolumeG != 22500 || r.ChargeG != 30500 || r.Tier != 3 || r.Freight != 228750 {
		t.Fatalf("S56 (b): %+v", r)
	}
	if r, _ := Freight(seaGeneral, []Box{{30000, 60, 50, 45}}); r.Tier != 2 || r.Freight != 255000 {
		t.Fatalf("S56 (b) 30 kg: %+v", r)
	}
	if r, _ := Freight(seaBulky, []Box{{60000, 120, 80, 60}, {40000, 90, 60, 50}}); r.CC != 850000 || r.Freight != 765000 {
		t.Fatalf("S56 (c): %+v", r)
	}

	// S57 JY-S4: another line on the same box; quoted again at today's price
	if r, _ := Freight(seaGeneral, []Box{{4320, 40, 30, 25}}); r.ChargeG != 5000 || r.Freight != 47500 {
		t.Fatalf("S57 sea: %+v", r)
	}
	if 47500+5000+4000+2000+12000 != 70500 {
		t.Fatal("S57 sea total")
	}
	dearer := airGeneral
	dearer.ExtraPrice = 13000
	r, _ = Freight(dearer, []Box{{4320, 40, 30, 25}})
	storage = int64(StorageDays([]int{42, 23}, 30)) * 500
	res, _ = Price(Input{Lines: []Line{{Key: "freight", Amount: r.Freight}, {Key: "reinforce", Amount: 5000},
		{Key: "photo", Amount: 4000}, {Key: "storage", Amount: storage}, {Key: "insurance", Amount: 12000}},
		Adjustments: []Adjustment{{Kind: "store_threshold", Stage: StageOrder, Amount: 10000}}})
	if r.Freight != 134000 || storage != 6000 || res.Totals.Subtotal != 161000 || res.Totals.Total != 151000 {
		t.Fatalf("S57 again: freight %d storage %d %+v", r.Freight, storage, res.Totals)
	}

	// S60 (docs/PARCEL_DESIGN.md §21): the S54 lines with the parcel offer
	// 满 1,200 减 50 and a top-up's no-minimum coupon 50.00. The offer first:
	// 5,000 × each ÷ 149,000 = 4,228.19 / 167.79 / 134.23 / 67.11 / 402.68,
	// floored 4,998, the 2 cents to reinforcing and insurance → 4,228, 168,
	// 134, 67, 403. The coupon over what is left (121,772 / 4,832 / 3,866 /
	// 1,933 / 11,597 of 144,000): 4,228.19 / 167.78 / 134.24 / 67.12 / 402.67
	// → the same. Each line 8,456 / 336 / 268 / 134 / 806 (one coupon of
	// 100.00 gave 8,456 / 336 / 269 / 134 / 805 in S54); to pay 1,390.00.
	// The transfer not seen, the coupon goes back: 1,490.00 − 50.00 = 1,440.00.
	res, err = Price(Input{Lines: lines, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 5000},
		{Kind: "store_free", Stage: StageOrder, Amount: 5000}}})
	disc = disc[:0]
	for _, l := range res.Lines {
		disc = append(disc, l.Discount)
	}
	if err != nil || res.Totals.GoodsDiscount != 10000 || res.Totals.Total != 139000 ||
		!slices.Equal(disc, []int64{8456, 336, 268, 134, 806}) {
		t.Fatalf("S60: %+v %v %v", res.Totals, disc, err)
	}
	res, err = Price(Input{Lines: lines, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 5000}}})
	if err != nil || res.Totals.Total != 144000 {
		t.Fatalf("S60 the coupon back: %+v %v", res.Totals, err)
	}
}

// TestPricingCheckSamplesParcelAftersale is docs/PRICING_CHECK.md §4 S58
// (docs/PARCEL_DESIGN.md §18, JY12 and the return fee of JY6): every number
// worked out by hand. The S54 shipment (freight 1,260.00, parcels declared
// ¥500.00 and ¥300.00, ¥1 = ₱7.5, the line pays 3 times the freight).
func TestPricingCheckSamplesParcelAftersale(t *testing.T) {
	both, _ := Convert(50000+30000, 7500) // ¥800.00 → ₱6,000.00
	one, _ := Convert(30000, 7500)        // ¥300.00 → ₱2,250.00
	if both != 600000 || one != 225000 {
		t.Fatalf("S58 declared %d %d", both, one)
	}
	for _, c := range []struct {
		name     string
		insured  bool
		declared int64
		want     int64
	}{
		{"(a) insured, both lost: what they were declared at", true, both, 600000},
		{"(b) not insured, both lost: 1,260.00 × 3 under 6,000.00", false, both, 378000},
		{"(c) not insured, the ¥300.00 one broken: 3,780.00 capped at 2,250.00", false, one, 225000},
		{"(d) not insured, nothing declared: 3,780.00, nothing caps it", false, 0, 378000},
	} {
		if got, err := ClaimSuggest(c.insured, c.declared, 126000, 3); err != nil || got != c.want {
			t.Errorf("S58 %s: %d %v, want %d", c.name, got, err, c.want)
		}
	}
	// (e) sending one parcel back: 80.00 a parcel, and it stayed 40 days with 30 free
	storage := int64(StorageDays([]int{40}, 30)) * 500
	res, err := Price(Input{Lines: []Line{{Key: "return", Amount: 1 * 8000}, {Key: "storage", Amount: storage}}})
	if err != nil || storage != 5000 || res.Totals.Total != 13000 {
		t.Fatalf("S58 (e): storage %d %+v %v", storage, res.Totals, err)
	}
}

// S59 会员等级价 (JY13): hand-worked, docs/PRICING_CHECK.md §4.
func TestPricingCheckSamplesParcelLevel(t *testing.T) {
	// (a) sea general, one box 10.30 kg 40 × 30 × 30: volume 6,000 g, charged
	// 10,500 g, tier 2 at 85.00/kg = 892.50; VIP at 97%: 865.725 → 865.73
	r, err := Freight(seaGeneral, []Box{{10300, 40, 30, 30}})
	if err != nil || r.Boxes[0].VolumeG != 6000 || r.ChargeG != 10500 || r.Tier != 2 || r.Freight != 89250 {
		t.Fatalf("S59 (a) freight: %+v %v", r, err)
	}
	if f, err := LevelFreight(r.Freight, 9700); err != nil || f != 86573 {
		t.Fatalf("S59 (a) VIP: %d %v", f, err)
	}
	// (b) S54's box on air general (1,260.00) for SVIP at 90%: 1,134.00; the
	// extras, storage and insurance are not at the level's price, so the
	// shipment comes to 1,134.00 + 50.00 + 40.00 + 20.00 + 120.00 = 1,364.00
	r, err = Freight(airGeneral, []Box{{4320, 40, 30, 25}})
	if err != nil || r.Freight != 126000 {
		t.Fatalf("S59 (b) freight: %+v %v", r, err)
	}
	f, err := LevelFreight(r.Freight, 9000)
	if err != nil || f != 113400 {
		t.Fatalf("S59 (b) SVIP: %d %v", f, err)
	}
	res, err := Price(Input{Lines: []Line{{Key: "freight", Amount: f}, {Key: "reinforce", Amount: 5000}, {Key: "photo", Amount: 4000},
		{Key: "storage", Amount: 2000}, {Key: "insurance", Amount: 12000}}})
	if err != nil || res.Totals.Total != 136400 {
		t.Fatalf("S59 (b) total: %+v %v", res.Totals, err)
	}
	// (c) no level, or 100%, is the freight; a rate over 100% is refused
	for _, rate := range []int{0, 10000} {
		if f, _ := LevelFreight(89250, rate); f != 89250 {
			t.Fatalf("S59 (c) rate %d: %d", rate, f)
		}
	}
	if _, err := LevelFreight(89250, 10001); err == nil {
		t.Fatal("S59 (c) a rate over 100% was taken")
	}
}

// JY3 (review 21f1e0c B01-7): the extra weight times its price says so when
// it is too large, as the tiers and the volume do; it wrapped around before.
//
//	divisor 1, to the gram, first 1 g at 0.00, each further gram 1,000,000.00:
//	a box of 1000 × 1000 × 1000 cm is 10⁹ cm³ × 1000 ÷ 1 = 10¹² g;
//	(10¹² − 1) × 10⁸ cents is about 10²⁰, more than an int64 holds (9.2 × 10¹⁸)
//	an everyday line (÷ 6000, to 500 g, first 1 kg 180.00, each 500 g 45.00)
//	with 200 such boxes: 10¹² ÷ 6000 = 166,666,666.67 → 166,666,667 g → 166,667,000 g
//	a box, 33,333,400,000 g in all; (33,333,400,000 − 1,000) ÷ 500 = 66,666,798
//	steps × 45.00 = 3,000,005,910.00, + 180.00 = 3,000,006,090.00
func TestFreightFirstExtraTooLarge(t *testing.T) {
	huge := Box{WeightG: 1000, L: 1000, W: 1000, H: 1000}
	wild := LinePlan{Calc: CalcFirstExtra, Divisor: 1, StepG: 1, MinG: 1, FirstG: 1, FirstPrice: 0, ExtraG: 1, ExtraPrice: 100000000}
	if r, err := Freight(wild, []Box{huge}); err != ErrTooLarge {
		t.Fatalf("10¹² g at 1,000,000.00 a gram: %+v %v; hand-worked too large", r, err)
	}
	day := LinePlan{Calc: CalcFirstExtra, Divisor: 6000, StepG: 500, MinG: 1000, FirstG: 1000, FirstPrice: 18000, ExtraG: 500, ExtraPrice: 4500}
	boxes := make([]Box, 200)
	for i := range boxes {
		boxes[i] = huge
	}
	r, err := Freight(day, boxes)
	if err != nil || r.ChargeG != 33333400000 || r.Freight != 300000609000 {
		t.Fatalf("200 of the largest boxes: %d g, %d, %v; hand-worked 33,333,400,000 g, 3,000,006,090.00", r.ChargeG, r.Freight, err)
	}
}
