package pricing

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// The hand-worked samples of docs/PRICING_CHECK.md §4. Every number here was
// worked out by hand (and again in a separate script), not read off the
// engine: if one changes, the engine changed how money is worked out, and the
// document and brian must agree first.
//
// The store: tax 12% not included, service charge 5%, packaging 10.00,
// delivery 69.00; chicken ×2 = 338.00, water = 30.00.
// S9a platform prices, worked out by hand (PRICING_CHECK.md §4).
func TestPlatformPrice(t *testing.T) {
	for _, c := range []struct {
		price  int64
		markup int
		step   int64
		want   int64
	}{
		{16900, 2000, 100, 20300},  // 169.00 × 1.2 = 202.80 → 203.00
		{3000, 2000, 100, 3600},    // 30.00 × 1.2 = 36.00
		{16900, 2000, 0, 20280},    // not rounded: 202.80
		{16900, 2000, 500, 20500},  // to 5: 202.80 → 205.00
		{16900, 2000, 1000, 20000}, // to 10: 202.80 → 200.00
		{9999, 1250, 0, 11249},     // 99.99 × 1.125 = 112.48875 → 112.49
		{17999, 1250, 100, 20200},  // 179.99 × 1.125 = 202.48875 → 202.00 (once, not via 202.49)
		{12750, 0, 500, 13000},     // no markup, to 5: 127.50 → 130.00 (half up)
		{12740, 0, 500, 12500},     // 127.40 → 125.00
		{0, 3000, 100, 0},
		// S10a (docs/MULTI_BRAND_DESIGN.md §11.4): each brand's price with its own markup on Grab
		{5200, 1500, 100, 6000}, // 好吃党 Grab: 辣椒炒肉 52.00 × 1.15 = 59.80 → 60.00
		{300, 1500, 100, 300},   // 好吃党 Grab: 米饭 3.00 × 1.15 = 3.45 → 3.00
		{5800, 2000, 100, 7000}, // 一品湘 Grab: 小炒肉 58.00 × 1.2 = 69.60 → 70.00
		{300, 2000, 100, 400},   // 一品湘 Grab: 米饭 3.00 × 1.2 = 3.60 → 4.00
		// KF-S6, KF-S7 (审查 a8647ba F-1, F-2): the platform's default markup goes 0 → 5%, and a
		// shop's own markup set to 20% after a catalog already went out
		{16900, 500, 100, 17700},  // KF-S6: 169.00 × 1.05 = 177.45 → 177.00
		{17400, 2000, 100, 20900}, // KF-S7: 174.00 × 1.2 = 208.80 → 209.00
	} {
		if got := PlatformPrice(c.price, c.markup, c.step); got != c.want {
			t.Errorf("PlatformPrice(%d, %d, %d) = %d, want %d", c.price, c.markup, c.step, got, c.want)
		}
	}
}

// TestPlatformCommission: S9's commission (docs/ORDER_TYPES_DESIGN.md §10.3), hand worked.
func TestPlatformCommission(t *testing.T) {
	for _, c := range []struct {
		base int64
		rate int
		want int64
	}{
		// 30% × 392.00 = 117.60; payout 392.00 − 117.60 = 274.40. KF-S13: the same order once the
		// platform says the store delivers it for 49.00: the fee is not in the base, 117.60 still;
		// the platform owes 421.00 + 20.00 = 441.00, payout 323.40
		{39200, 3000, 11760},
		{36007, 3000, 10802}, // 30% × 360.07 = 108.021 → 108.02; payout 252.05
		{44200, 3000, 13260}, // on the original amount: 30% × 442.00 = 132.60
		{33333, 1550, 5167},  // 15.5% × 333.33 = 51.666 → 51.67
		{10001, 2250, 2250},  // 22.5% × 100.01 = 22.50225 → 22.50
		{100, 5000, 50},
		{0, 3000, 0},
		{50000, 0, 0},
		// S10a: 好吃党 Grab 25% of 126.00 = 31.50, payout 94.50; 一品湘 Grab 30% of 148.00 = 44.40, payout 103.60
		{12600, 2500, 3150},
		{14800, 3000, 4440},
		// KF-S1: 30% of 396.00 (paid 376.00 + the platform's 20.00) = 118.80, payout 277.20;
		// KF-S3: 30% of 455.00 = 136.50, payout 318.50
		{39600, 3000, 11880},
		{45500, 3000, 13650},
		// KF-S1 after the water: 30% × 364.04 = 109.212 → 109.21, payout 254.83; KF-S3 after the
		// 椰子冻: 30% × 410.00 = 123.00, payout 287.00
		{36404, 3000, 10921},
		{41000, 3000, 12300},
		// KF-S9 (KF9): 20% of the goods less the store's offer, 330.00 − 30.00 = 300.00, the
		// delivery fee 49.00 not in the base: 60.00; the platform owes 329.00 + 20.00 = 349.00,
		// payout 289.00. (Were the fee in the base it would be 20% × 349.00 = 69.80.)
		{30000, 2000, 6000},
		// KF-S10 (KF10): the platform changed KF-S9's order to 奶茶 × 3: 20% of 360.00 − 30.00 =
		// 330.00 is 66.00; the platform owes 359.00 + 20.00 = 379.00, payout 313.00 (and 333.00
		// once the delivery fee is 69.00: the fee is not in the base). The other changed orders:
		// 20% × (210.00 − 30.00) = 36.00; 20% × (215.00 − 25.00) = 38.00; 20% × (185.00 − 25.00)
		// = 32.00; 20% × (125.00 − 20.00) = 21.00; before the store accepts 20% × 180.00 = 36.00
		{33000, 2000, 6600},
		{18000, 2000, 3600},
		{19000, 2000, 3800},
		{16000, 2000, 3200},
		{10500, 2000, 2100},
		// over HTTP (TestPlatformPushAPI): 30% × 255.00 = 76.50, payout 178.50
		{25500, 3000, 7650},
	} {
		if got := Commission(c.base, c.rate); got != c.want {
			t.Errorf("Commission(%d, %d) = %d, want %d", c.base, c.rate, got, c.want)
		}
	}
}

func TestPricingCheckSamples(t *testing.T) {
	store := Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000, Delivery: 6900}
	two := []Line{{Key: "chicken", Amount: 33800}, {Key: "water", Amount: 3000}}
	pickup := Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000}
	type want struct {
		goods, staff, ship, svc, tax, platform, round, cash, total int64
		disc, svcs, taxs                                           []int64 // per line
	}
	cases := []struct {
		name string
		in   Input
		want want
	}{
		{"S1 外卖无优惠", Input{Lines: two, Fees: store},
			want{svc: 1840, tax: 4757, total: 51297, disc: []int64{0, 0}, svcs: []int64{1690, 150}, taxs: []int64{4259, 378}}},
		{"S2 满减100 + 无门槛券50，分摊到每道菜", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 10000},
			{Kind: "store_free", Stage: StageOrder, Amount: 5000}}},
			want{goods: 15000, svc: 1090, tax: 2867, total: 33657,
				disc: []int64{13777, 1223}, svcs: []int64{1001, 89}, taxs: []int64{2523, 224}}},
		{"S3 满减 + 9折 + 配送费券20 + 平台券10 + 抹零0.97", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "round_off", Stage: StageRound, Amount: 97}, // given out of order on purpose: stages decide
			{Kind: "platform_free", Stage: StagePlatform, Amount: 1000},
			{Kind: "staff_percent", Stage: StageStaff, PercentBP: 9000},
			{Kind: "store_delivery", Stage: StageDelivery, Amount: 2000},
			{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 10000, staff: 2680, ship: 2000, svc: 1206, tax: 3159, platform: 1000, round: 97, total: 33288,
				disc: []int64{11647, 1033}, svcs: []int64{1108, 98}, taxs: []int64{2791, 248}}},
		{"S4 堂食含税 8折活动 服务费10%", Input{
			Lines:       []Line{{Key: "a", Amount: 16900}, {Key: "b", Amount: 16900}, {Key: "w", Amount: 3000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 1000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, PercentBP: 2000}}},
			want{goods: 7360, svc: 2944, tax: 3470, total: 32384,
				disc: []int64{3380, 3380, 600}, svcs: []int64{1352, 1352, 240}, taxs: []int64{1594, 1593, 283}}},
		{"S5 第二份半价只落在鸡上，再满减", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "dish_second", Stage: StageItem, Amount: 8450, Lines: []string{"chicken"}},
			{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 18450, svc: 918, tax: 2432, total: 29600,
				disc: []int64{17392, 1058}, svcs: []int64{821, 97}, taxs: []int64{2067, 245}}},
		{"S6 改实收 300.00", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 10000},
			{Kind: "set_total", Stage: StageRound, Amount: 30000}}},
			want{goods: 10000, svc: 1340, tax: 3497, round: 9537, total: 30000,
				disc: []int64{9185, 815}, svcs: []int64{1231, 109}, taxs: []int64{3102, 275}}},
		{"S7 含税 + 免配送费：配送费不计税", Input{Lines: []Line{{Key: "x", Amount: 10000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 500, Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageDelivery, Whole: true}}},
			want{ship: 6900, tax: 1125, total: 10500, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{1071}}},
		// docs/ORDER_TYPES_DESIGN.md §10.3: a Grab order at platform prices (chicken 203.00 × 2, water 36.00),
		// tax included, the store's offer 50.00 on the whole order, Grab's own 20.00 after tax.
		{"S9 平台单：商家出资50 + 平台出资20，含税", Input{
			Lines: []Line{{Key: "chicken", Amount: 40600}, {Key: "water", Amount: 3600}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 5000}}},
			want{goods: 5000, tax: 4200, platform: 2000, total: 37200,
				disc: []int64{4593, 407}, svcs: []int64{0, 0}, taxs: []int64{3858, 342}}},
		// The water voided by the store: the store's offer keeps the chicken's share, 45.93.
		{"S9 店铺原因退一瓶水", Input{
			Lines: []Line{{Key: "chicken", Amount: 40600}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 4593},
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000}}},
			want{goods: 4593, tax: 3858, platform: 2000, total: 34007,
				disc: []int64{4593}, svcs: []int64{0}, taxs: []int64{3858}}},
		// KF-S1 (docs/OPEN_API_DESIGN.md §13.3): a pushed Grab order at the platform's prices, the
		// chicken 205.00 × 2 (not our 203.00) and water 36.00; the store's 50.00 is 50 × 410 / 446 =
		// 45.9641 and 50 × 36 / 446 = 4.0359, 45.96 + 4.03 leaves a cent for the larger fraction,
		// the water: 45.96 / 4.04. Tax included on 396.00: 42.4286 → 42.43; by line 364.04 × 12 /
		// 112 = 39.0043 and 31.96 × 12 / 112 = 3.4243, the cent left to the first of a tie: 39.01 /
		// 3.42. Paid 446.00 − 50.00 − 20.00 = 376.00, as the platform said.
		{"KF-S1 推单以平台单价为准：商家出资50 + 平台出资20，含税", Input{
			Lines: []Line{{Key: "chicken", Amount: 41000}, {Key: "water", Amount: 3600}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 5000}}},
			want{goods: 5000, tax: 4243, platform: 2000, total: 37600,
				disc: []int64{4596, 404}, svcs: []int64{0, 0}, taxs: []int64{3901, 342}}},
		// KF-S1, the store voids the water (its fault): the store's offer keeps the chicken's
		// 45.96; 410.00 − 45.96 − 20.00 = 344.04, tax 364.04 × 12 / 112 = 39.0043 → 39.00.
		{"KF-S1 店铺原因退水", Input{
			Lines: []Line{{Key: "chicken", Amount: 41000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 4596},
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000}}},
			want{goods: 4596, tax: 3900, platform: 2000, total: 34404,
				disc: []int64{4596}, svcs: []int64{0}, taxs: []int64{3900}}},
		// KF-S3: the chicken and an unmatched 椰子冻 45.00 at the platform's price, no offers: tax
		// 455.00 × 12 / 112 = 48.75 exactly; by line 43.9286 and 4.8214, the cent to the larger
		// fraction, the chicken: 43.93 / 4.82.
		{"KF-S3 推单有一行未对应商品", Input{
			Lines: []Line{{Key: "chicken", Amount: 41000}, {Key: "unmatched", Amount: 4500}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 4875, total: 45500, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{4393, 482}}},
		// KF-S9 (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §10.3, rules KF8, KF9): a pushed order
		// the store delivers itself, milk tea 120.00 × 2 and a cake 90.00, the store's offer
		// 30.00, the platform's 20.00, the delivery fee 49.00 the customer paid the platform.
		// The store's 30.00 by line: 30 × 240 / 330 = 21.8181 and 30 × 90 / 330 = 8.1818, 21.81 +
		// 8.18 leaves a cent for the larger fraction, the tea: 21.82 / 8.18. Tax included on
		// the goods less the store's offer, the delivery fee carries none (C7): 300.00 × 12 / 112
		// = 32.1428 → 32.14; the 32.14 by line as 218.18 : 81.82 of 300.00 (GZ-S1's way, the
		// whole tax split, not each line's own): 3214 × 21818 / 30000 = 2337.4350 (left 13,052)
		// and 3214 × 8182 / 30000 = 876.5649 (left 16,948), 23.37 + 8.76 leaves a cent for the
		// larger remainder, the cake: 23.37 / 8.77. To pay 330.00 − 30.00 − 20.00 + 49.00 =
		// 329.00, as the platform said.
		{"KF-S9 商家配送的平台单：商家出资30 + 平台出资20 + 配送费49，含税", Input{
			Lines: []Line{{Key: "tea", Amount: 24000}, {Key: "cake", Amount: 9000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 4900},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 3214, platform: 2000, total: 32900,
				disc: []int64{2182, 818}, svcs: []int64{0, 0}, taxs: []int64{2337, 877}}},
		// KF-S9 without the fee (the same order for the platform's rider, or a store-delivered
		// one the platform charges nothing for): 330.00 − 30.00 − 20.00 = 280.00, the tax and
		// the split by line the same, since the delivery fee is in neither.
		{"KF-S9 同一张单没有配送费", Input{
			Lines: []Line{{Key: "tea", Amount: 24000}, {Key: "cake", Amount: 9000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 3214, platform: 2000, total: 28000,
				disc: []int64{2182, 818}, svcs: []int64{0, 0}, taxs: []int64{2337, 877}}},
		// KF-S13 (rules KF2, KF8): S9 typed in by staff first, 372.00; then the platform pushes it
		// as one the store delivers, its fee 49.00: 442.00 − 50.00 − 20.00 + 49.00 = 421.00. The
		// offer by line 50 × 406 / 442 = 45.9276 and 50 × 36 / 442 = 4.0723, the cent left to the
		// chicken: 45.93 / 4.07. The tax as it was, the fee carries none: 392.00 × 12 / 112 =
		// 42.00; 4200 × 36007 / 39200 = 3857.8928 and 4200 × 3193 / 39200 = 342.1071: 38.58 / 3.42.
		{"KF-S13 手录的单平台说由商家配送：商家出资50 + 平台出资20 + 配送费49，含税", Input{
			Lines: []Line{{Key: "chicken", Amount: 40600}, {Key: "water", Amount: 3600}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 4900},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 5000}}},
			want{goods: 5000, tax: 4200, platform: 2000, total: 42100,
				disc: []int64{4593, 407}, svcs: []int64{0, 0}, taxs: []int64{3858, 342}}},
		// KF-S11 (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6, rule KF11): the platform moves
		// KF-S9's order to another address once the rider has left, the delivery fee 49.00 →
		// 69.00. Only the fee is another number: the goods 330.00, the store's 30.00 and its
		// split 21.82 / 8.18, the tax 32.14 and its split 23.37 / 8.77 are the order's own (the
		// fee carries no tax, C7, and takes no share of an offer, C4). To pay 330.00 − 30.00 −
		// 20.00 + 69.00 = 349.00, 20.00 more than before, the fee's 69.00 − 49.00.
		{"KF-S11 平台改地址：KF-S9 的单配送费 49 → 69", Input{
			Lines: []Line{{Key: "tea", Amount: 24000}, {Key: "cake", Amount: 9000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 6900},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 3214, platform: 2000, total: 34900,
				disc: []int64{2182, 818}, svcs: []int64{0, 0}, taxs: []int64{2337, 877}}},
		// KF-S11, then the fee alone 69.00 → 59.00: 330.00 − 30.00 − 20.00 + 59.00 = 339.00.
		{"KF-S11 只改配送费 69 → 59", Input{
			Lines: []Line{{Key: "tea", Amount: 24000}, {Key: "cake", Amount: 9000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 5900},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 3214, platform: 2000, total: 33900,
				disc: []int64{2182, 818}, svcs: []int64{0, 0}, taxs: []int64{2337, 877}}},
		// KF-S10 (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7, rule KF10): the platform changes
		// KF-S9's order while the kitchen works on it: 奶茶 × 3, the 蛋糕 gone. The order is two
		// lines of 奶茶 now, the 2 pushed (240.00) and the 1 added (120.00): 360.00. The store's
		// 30.00 by line: 30 × 240/360 = 20.00, 30 × 120/360 = 10.00, to the cent. Tax on 330.00
		// × 12/112 = 35.3571 → 35.36; by weight 220.00 : 110.00 → 23.5733 (rest 1/3), 11.7866
		// (rest 2/3): 23.57 + 11.78 = 35.35, the cent to the added line: 23.57, 11.79. To pay
		// 360.00 − 30.00 − 20.00 + 49.00 = 359.00: what the same order pushed anew comes to.
		{"KF-S10 平台改单：奶茶 ×3、去掉蛋糕", Input{
			Lines: []Line{{Key: "tea", Amount: 24000}, {Key: "tea+1", Amount: 12000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 4900},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 3536, platform: 2000, total: 35900,
				disc: []int64{2000, 1000}, svcs: []int64{0, 0}, taxs: []int64{2357, 1179}}},
		// The design's KF-S11, on KF-S10's order once its rider has left: the fee 49.00 → 69.00
		// and nothing else, 360.00 − 30.00 − 20.00 + 69.00 = 379.00, the tax the same.
		{"KF-S11 接着 KF-S10：配送费 49 → 69", Input{
			Lines: []Line{{Key: "tea", Amount: 24000}, {Key: "tea+1", Amount: 12000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 6900},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 3536, platform: 2000, total: 37900,
				disc: []int64{2000, 1000}, svcs: []int64{0, 0}, taxs: []int64{2357, 1179}}},
		// KF-S10's other changes, on an order the platform's rider comes for (no delivery fee).
		// One 奶茶 fewer (it was being made): 120.00 + 90.00 = 210.00. The store's 30.00: 30 ×
		// 120/210 = 17.1428 → 17.14, 30 × 90/210 = 12.8571 → 12.85, the cent to the 蛋糕: 17.14,
		// 12.86. Tax on 180.00 × 12/112 = 19.2857 → 19.29; by weight 102.86 : 77.14 → 11.0231
		// (rest 5,694), 8.2668 (rest 12,306): 11.02 + 8.26, the cent to the 蛋糕: 11.02, 8.27.
		// To pay 210.00 − 30.00 − 20.00 = 160.00.
		{"KF-S10 减一杯已经在做的奶茶", Input{
			Lines: []Line{{Key: "tea", Amount: 12000}, {Key: "cake", Amount: 9000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 2000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 1929, platform: 2000, total: 16000,
				disc: []int64{1714, 1286}, svcs: []int64{0, 0}, taxs: []int64{1102, 827}}},
		// A new price alone, other offers and a packing fee: 奶茶 125.00 + 蛋糕 90.00 = 215.00,
		// the store gives 25.00, the platform 10.00, packing 5.00. The 25.00: 25 × 125/215 =
		// 14.5348 → 14.53, 25 × 90/215 = 10.4651 → 10.46, the cent to the 蛋糕 (the larger rest):
		// 14.53, 10.47. Tax on (190.00 + 5.00) × 12/112 = 20.8928 → 20.89; by weight 110.47 :
		// 79.53 : 5.00 → 11.8344 (rest 8,683), 8.5199 (rest 19,317), 0.5356 (rest 11,000): 11.83
		// + 8.51 + 0.53 = 20.87, a cent each to the 蛋糕 and the packing: 11.83, 8.52. To pay
		// 215.00 + 5.00 − 25.00 − 10.00 = 185.00.
		{"KF-S10 只改单价、优惠和包装费", Input{
			Lines: []Line{{Key: "tea", Amount: 12500}, {Key: "cake", Amount: 9000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 500},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 1000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 2500}}},
			want{goods: 2500, tax: 2089, platform: 1000, total: 18500,
				disc: []int64{1453, 1047}, svcs: []int64{0, 0}, taxs: []int64{1183, 852}}},
		// The 蛋糕 gone, a 椰子冻 at 60.00 we do not know: 125.00 + 60.00 = 185.00. The 25.00:
		// 25 × 125/185 = 16.8918 → 16.89, 25 × 60/185 = 8.1081 → 8.10, the cent to the 椰子冻:
		// 16.89, 8.11. Tax on (160.00 + 5.00) × 12/112 = 17.6785 → 17.68; by weight 108.11 :
		// 51.89 : 5.00 → 11.5841 (rest 6,848), 5.5600 (rest 152), 0.5357 (rest 9,500): 11.58 +
		// 5.56 + 0.53 = 17.67, the cent to the packing: 11.58, 5.56. To pay 185.00 + 5.00 −
		// 25.00 − 10.00 = 155.00 (the platform says 150.00: 5.00 apart).
		{"KF-S10 加一行对不上的商品", Input{
			Lines: []Line{{Key: "tea", Amount: 12500}, {Key: "jelly", Amount: 6000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 500},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 1000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 2500}}},
			want{goods: 2500, tax: 1768, platform: 1000, total: 15500,
				disc: []int64{1689, 811}, svcs: []int64{0, 0}, taxs: []int64{1158, 556}}},
		// The 奶茶 alone, the store gives 20.00: tax on (105.00 + 5.00) × 12/112 = 11.7857 →
		// 11.79; by weight 105.00 : 5.00 → 11.2540 (rest 4,500), 0.5359 (rest 6,500): 11.25 +
		// 0.53, the cent to the packing: 11.25. To pay 125.00 + 5.00 − 20.00 − 10.00 = 100.00.
		{"KF-S10 只剩一杯奶茶", Input{
			Lines: []Line{{Key: "tea", Amount: 12500}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 500},
			Adjustments: []Adjustment{
				{Kind: "platform_promo", FundedBy: "platform", Stage: StagePlatform, Amount: 1000},
				{Kind: "platform_merchant_promo", FundedBy: "store", Stage: StageOrder, Amount: 2000}}},
			want{goods: 2000, tax: 1179, platform: 1000, total: 10000,
				disc: []int64{2000}, svcs: []int64{0}, taxs: []int64{1125}}},
		// KF-S5 (审查 a8647ba C2-2): a pickup at a store with no tax, service or packaging, tea
		// 120.00 + water 180.00 = 300.00, the key's half off: 150.00 off, 120 × 0.5 = 60.00 and
		// 180 × 0.5 = 90.00 by line, 150.00 to pay.
		{"KF-S5 密钥打5折", Input{
			Lines:       []Line{{Key: "tea", Amount: 12000}, {Key: "water", Amount: 18000}},
			Adjustments: []Adjustment{{Kind: "staff_percent", Stage: StageStaff, PercentBP: 5000}}},
			want{staff: 15000, total: 15000, disc: []int64{6000, 9000}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// KF-S5 after an add-on of 60 waters (60 × 180.00 = 10,800.00): 11,100.00 half off =
		// 5,550.00 off, 5,400.00 of it on the new line; 5,550.00 to pay. The key's day counts
		// 150.00 + 5,400.00 = 5,550.00.
		{"KF-S5 加单 60 瓶水", Input{
			Lines:       []Line{{Key: "tea", Amount: 12000}, {Key: "water", Amount: 18000}, {Key: "water60", Amount: 1080000}},
			Adjustments: []Adjustment{{Kind: "staff_percent", Stage: StageStaff, PercentBP: 5000}}},
			want{staff: 555000, total: 555000, disc: []int64{6000, 9000, 540000}, svcs: []int64{0, 0, 0}, taxs: []int64{0, 0, 0}}},
		// GZ-S1 (docs/ORDER_EDIT_DESIGN.md §12.2): 无盐地瓜条 99.00 × 2 + 卤肉饭 159.00 = 357.00,
		// packaging 10.00, 满 200 减 20, 12% tax included, delivery 49.00 then 69.00 in another area.
		// The 20.00 off by line, largest remainder: 20 × 198/357 = 11.0924 → 11.09 (rest 8,700),
		// 20 × 159/357 = 8.9076 → 8.90 (rest 27,000), the cent left to 卤肉饭: 11.09 + 8.91.
		// Tax on (357 − 20 + 10) = 347.00 × 12/112 = 37.1786 → 37.18 (delivery untaxed, C7); by
		// weight 186.91 : 150.09 : 10.00 → 20.0268 (rest 23,738), 16.0817 (rest 5,862), 1.0715
		// (rest 5,100): 20.02 + 16.08 + 1.07 = 37.17, the cent to 地瓜条: 20.03, 16.08.
		// To pay 357 + 10 + 49 − 20 = 396.00; in the other area 357 + 10 + 69 − 20 = 416.00, the
		// tax the same.
		{"GZ-S1 换区前：马卡蒂 CBD 配送费 49", Input{
			Lines:       []Line{{Key: "potato", Amount: 19800}, {Key: "rice", Amount: 15900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 1000, Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 2000}}},
			want{goods: 2000, tax: 3718, total: 39600, disc: []int64{1109, 891}, svcs: []int64{0, 0}, taxs: []int64{2003, 1608}}},
		{"GZ-S1 换到萨尔塞多村：配送费 69，税不变", Input{
			Lines:       []Line{{Key: "potato", Amount: 19800}, {Key: "rice", Amount: 15900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 1000, Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 2000}}},
			want{goods: 2000, tax: 3718, total: 41600, disc: []int64{1109, 891}, svcs: []int64{0, 0}, taxs: []int64{2003, 1608}}},
		// GZ-S2: 380.00 of goods, 满 300 免配送费, in the 69.00 area: the whole new fee off, 380.00.
		{"GZ-S2 免配送费换到 69 的区：全免", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageDelivery, Amount: 6900}}},
			want{ship: 6900, total: 38000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// GZ-S3: a store delivery coupon of 50.00 took 49.00 off; in the 69.00 area it takes no
		// more than it did (Q8 A): 380 + 69 − 49 = 400.00.
		{"GZ-S3 配送费券最多减上次减的 49", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "store_delivery", Stage: StageDelivery, Amount: 4900}}},
			want{ship: 4900, total: 40000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// GZ-S4, GZ-S5, GZ-S7: 380.00, 满 300 减 30: 380 − 30 + 69 = 419.00 and 380 − 30 + 49 = 399.00.
		{"GZ-S4 满 300 减 30，配送费 69", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 41900, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		{"GZ-S4 换到 49 的区", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 39900, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		// GZ-S6: the same order with a round-off of 9.00 (399.00 → 390.00) moves to the 69.00
		// area: the round-off stays, 380 − 30 + 69 − 9 = 410.00.
		{"GZ-S6 抹零 9.00 的单换到 69 的区", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "round_off", Stage: StageRound, Amount: 900}}},
			want{goods: 3000, round: 900, total: 41000, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		// GZ-S8 (GZ9): the rider set off, the address changes and staff type 80.00:
		// 380 − 30 + 80 = 430.00.
		{"GZ-S8 骑手出发后改地址，配送费店员手填 80", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 8000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 43000, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		// GZ-S9 (GZ4, GZ10): the customer moves the order to 萨尔塞多村 before the store
		// accepts it, 380 − 30 + 69 = 419.00; asks to move back to 马卡蒂 CBD; the store adds
		// rice 159.00 (380 + 159 − 30 + 69 = 578.00) and then says yes, priced as the order is
		// then: 539 − 30 + 49 = 558.00, not the 399.00 quoted to the customer.
		{"GZ-S9 顾客接单前自己改到萨尔塞多村", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 41900, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		{"GZ-S9 店里加单卤肉饭 159", Input{
			Lines: []Line{{Key: "set", Amount: 38000}, {Key: "rice", Amount: 15900}}, Fees: Fees{Delivery: 6900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 57800, disc: []int64{2115, 885}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		{"GZ-S9 店里同意改回马卡蒂 CBD，按那一刻的订单重算", Input{
			Lines: []Line{{Key: "set", Amount: 38000}, {Key: "rice", Amount: 15900}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 55800, disc: []int64{2115, 885}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// GZ-S10 (GZ11, JY11): a parcel, air freight one box of 2,000 g: 300.00 + 2 × 120.00 = 540.00,
		// no tax; the home fee of its area: Quezon 150.00 → 690.00, Makati 200.00 → 740.00, Pasay
		// 100.00 → 640.00; at a pickup point no fee, 540.00.
		{"GZ-S10 集运单送到 Quezon：运费 540 + 上门费 150", Input{
			Lines: []Line{{Key: "freight", Amount: 54000}}, Fees: Fees{Delivery: 15000}},
			want{total: 69000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"GZ-S10 (a) 改到 Makati：上门费 200", Input{
			Lines: []Line{{Key: "freight", Amount: 54000}}, Fees: Fees{Delivery: 20000}},
			want{total: 74000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"GZ-S10 (b) 改到 Pasay：上门费 100", Input{
			Lines: []Line{{Key: "freight", Amount: 54000}}, Fees: Fees{Delivery: 10000}},
			want{total: 64000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"GZ-S10 (c) 自提点：上门费 0", Input{
			Lines: []Line{{Key: "freight", Amount: 54000}}},
			want{total: 54000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// GZ-S11 (GZ12, G7): a home cleaning, 3 hours 1,150.00, 满 900 减 80, 12% tax included,
		// moved from the 100.00 area to the 150.00 one: 1,150 − 80 + 150 = 1,220.00, tax
		// 1,070 × 12 / 112 = 114.64 as before (the fee is not taxed); (b) 2 hours 800.00 moved by
		// its customer: 800 + 150 = 950.00 (the fee does not reach 900), tax 85.71; (c) with
		// "free home visit": the whole 150.00 off, 1,150.00, tax 1,150 × 12 / 112 = 123.21.
		{"GZ-S11 (a) 上门保洁 3 小时改到 150 的区", Input{
			Lines:       []Line{{Key: "clean", Amount: 115000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 15000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 8000}}},
			want{goods: 8000, tax: 11464, total: 122000, disc: []int64{8000}, svcs: []int64{0}, taxs: []int64{11464}}},
		{"GZ-S11 (b) 2 小时顾客自己改到 150 的区", Input{
			Lines: []Line{{Key: "clean", Amount: 80000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 15000}},
			want{tax: 8571, total: 95000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{8571}}},
		{"GZ-S11 (c) 免上门费的单改到 150 的区：全免", Input{
			Lines:       []Line{{Key: "clean", Amount: 115000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 15000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageDelivery, Amount: 15000}}},
			want{ship: 15000, tax: 12321, total: 115000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{12321}}},
		// GZ-S12 (GZ13, KF6): a key with 动钱 moves the 380.00 set from 萨尔塞多村 to 马卡蒂 CBD:
		// 380 + 69 = 449.00 → 380 + 49 = 429.00, the 20.00 less counted against its cap of 25.00
		// a day; back to 69.00 counts 0; 20.00 less again would make 40.00, over 25.00.
		{"GZ-S12 密钥改资料前：萨尔塞多村 69", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 6900}},
			want{total: 44900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"GZ-S12 (a) 密钥换到马卡蒂 CBD 49", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 4900}},
			want{total: 42900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S1 (docs/CASH_CHANGE_DESIGN.md §11, LQ1): the same 399.00 order, the rider on the way,
		// 10% off: 380 − 30 = 350.00 of goods, 35.00 off them (the fee is not discounted),
		// 350 − 35 + 49 = 364.00 at the door.
		{"LQ-S1 骑手出发后打 9 折", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "staff_percent", Stage: StageStaff, PercentBP: 9000}}},
			want{goods: 3000, staff: 3500, total: 36400, disc: []int64{6500}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S8 (LQ11): paid 399.00 from the balance, the rider on the way, 350.00 typed:
		// 49.00 taken off at the end, 399 − 49 = 350.00.
		{"LQ-S8 骑手出发后改实收 350", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "set_total", Stage: StageRound, Amount: 35000}}},
			want{goods: 3000, round: 4900, total: 35000, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S9 (LQ7, GZ9): the customer said they pay with ₱400 for 399.00; on the way the
		// address moves at a fee of 80.00 typed: 380 − 30 + 80 = 430.00. What they said is no
		// input of the engine (in no amount): the rider is told 430 − 400 = 30.00 short.
		{"LQ-S9 顾客说用 400 付，出发后改地址手填配送费 80", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 8000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 43000, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S3 (LQ4, LQ5): goods 379.00, spend 300 save 30, the 49 area: 379 − 30 + 49 = 398.00; 10% off
		// on the way: (379 − 30) × 10% = 34.90 → 363.10. Cash at the door taken to ₱1, down: 0.10 off,
		// 363.00 paid. The same order paid online at the door: not rounded, 363.10.
		{"LQ-S3 出发后 9 折 363.10", Input{
			Lines: []Line{{Key: "set", Amount: 37900}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "staff_percent", Stage: StageStaff, PercentBP: 9000}}},
			want{goods: 3000, staff: 3490, total: 36310, disc: []int64{6490}, svcs: []int64{0}, taxs: []int64{0}}},
		{"LQ-S3 现金收 363，凑掉 0.10", Input{
			Lines: []Line{{Key: "set", Amount: 37900}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "staff_percent", Stage: StageStaff, PercentBP: 9000},
				{Kind: "cash_round", Stage: StageCash, Amount: 10}}},
			want{goods: 3000, staff: 3490, cash: 10, total: 36300, disc: []int64{6490}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S4 (LQ4): the same 363.10 with 40.00 of store balance: cash 323.10 → 323.00, 0.10 off,
		// 363.00 paid. With 40.10 of balance the cash is 323.00 already: nothing rounded, 363.10.
		{"LQ-S4 余额付 40，现金 323.10 凑到 323", Input{
			Lines: []Line{{Key: "set", Amount: 37900}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "staff_percent", Stage: StageStaff, PercentBP: 9000},
				{Kind: "cash_round", Stage: StageCash, Amount: 10}}},
			want{goods: 3000, staff: 3490, cash: 10, total: 36300, disc: []int64{6490}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S5 (LQ4, Q10): RM23.48 of cash, the local rule to the nearest 5 sen: 3 sen is more than
		// half of 5, rounded up to RM23.50, 0.02 added. An order of RM23.48 (goods 23.48).
		{"LQ-S5 马来西亚 23.48 四舍五入到 23.50", Input{
			Lines:       []Line{{Key: "a", Amount: 2348}},
			Adjustments: []Adjustment{{Kind: "cash_round", Stage: StageCash, Amount: -2}}},
			want{cash: -2, total: 2350, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"LQ-S5 马来西亚 23.47 向下到 23.45", Input{
			Lines:       []Line{{Key: "a", Amount: 2347}},
			Adjustments: []Adjustment{{Kind: "cash_round", Stage: StageCash, Amount: 2}}},
			want{cash: 2, total: 2345, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ5 with a typed amount to pay: 350.50 taken in cash to ₱1 down: 0.50 off, 350.00
		// paid (C9 counts the typed amount before the cash rounding).
		{"LQ5 改实收 350.50 后现金收 350", Input{
			Lines: []Line{{Key: "set", Amount: 38000}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000},
				{Kind: "set_total", Stage: StageRound, Amount: 35050},
				{Kind: "cash_round", Stage: StageCash, Amount: 50}}},
			want{goods: 3000, round: 4850, cash: 50, total: 35000, disc: []int64{3000}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S1–PS-S6 (docs/DISPATCH_DESIGN.md §13.2; rules PS1–PS7): the dispatch desk
		// works out no money, the orders are what the engine makes of them, 马卡蒂 CBD 49.00, no
		// tax: A 330 + 49 = 379.00, B 207 + 49 = 256.00, C 199.50 + 49 = 248.50, F 251 + 49 =
		// 300.00. At the door A 379.00, B 0 (paid when ordered), C 248.50 − 100.00 of the
		// balance = 148.50; Jun holds 379.00 + 148.50 = 527.50 (350.00 + 148.50 = 498.50 when A's
		// customer gave 350.00, 29.00 short; counted 500.00, 27.50 apart and no hand-in).
		{"PS-S1 A 货到付款", Input{
			Lines: []Line{{Key: "a", Amount: 33000}}, Fees: Fees{Delivery: 4900}},
			want{total: 37900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S1 B 下单时已付", Input{
			Lines: []Line{{Key: "b", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 25600, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S1 C 余额付 100，门口收 148.50", Input{
			Lines: []Line{{Key: "c", Amount: 19950}}, Fees: Fees{Delivery: 4900}},
			want{total: 24850, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S5 F 撤回出发后换人送", Input{
			Lines: []Line{{Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// LQ-S10 a table's bill of 174.48 (no tax, no service charge) paid in cash at the
		// counter, to ₱1 down: 0.48 off, 174.00 paid.
		{"LQ-S10 堂食 174.48 现金收 174", Input{
			Lines:       []Line{{Key: "a48", Amount: 17448}},
			Adjustments: []Adjustment{{Kind: "cash_round", Stage: StageCash, Amount: 48}}},
			want{cash: 48, total: 17400, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// ZT-S1 a table of 507.00, 30.00 off over 300.00, 5% service, 12% tax included:
		// 477.00 + 23.85 = 500.85, of it 53.66 tax; called off, there is nothing to pay.
		{"ZT-S1 堂食一桌 500.85", Input{
			Lines:       []Line{{Key: "chicken", Amount: 33800}, {Key: "tea", Amount: 6900}, {Key: "limited", Amount: 10000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, svc: 2385, tax: 5366, total: 50085,
				disc: []int64{2000, 408, 592}, svcs: []int64{1590, 325, 470}, taxs: []int64{3577, 731, 1058}}},
		{"ZT-S1 整桌取消", Input{Fees: Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500}}, want{}},
		// ZT-S3 the 174.48 closed in cash (LQ-S10) was a card: the 0.48 is back on the bill.
		{"ZT-S3 其实是刷卡，不凑整", Input{Lines: []Line{{Key: "p1", Amount: 17448}}},
			want{total: 17448, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// ZT-S4 a table of one chicken 169.00 with a free tea: 169.00 × 5% = 8.45, 177.45, of it
		// 177.45 × 12 ÷ 112 = 19.0125 → 19.01 tax. The tea is made: who may not void made goods
		// calls nothing off, still 177.45; with the word for it nothing is left to pay.
		{"ZT-S4 送的茶做好了，没授权整桌不动 177.45", Input{
			Lines: []Line{{Key: "chicken", Amount: 16900}, {Key: "gift", Amount: 0}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500}},
			want{svc: 845, tax: 1901, total: 17745, disc: []int64{0, 0}, svcs: []int64{845, 0}, taxs: []int64{1901, 0}}},
		// GJ-S1 (docs/MERCHANT_FEATURES_DESIGN.md §16): a pickup of four teas, 276.00. With 第二件半价
		// the second and the fourth are 34.50 off each: 207.00; 5% is 10.35; tax 12% of 207.00 + 10.00 +
		// 10.35 = 227.35 is 27.282 → 27.28, by 217.35 / 10.00: 26.0801 / 1.1999 → 26.08 + 1.19, the cent to
		// the packaging: 26.08 / 1.20. 254.63. Ended and 商品营销 turned off, the same four teas: 5% is
		// 13.80; 12% of 299.80 is 35.976 → 35.98, by 289.80 / 10.00: 34.7799 / 1.2001 → 34.77 + 1.20, the
		// cent to the tea: 34.78. 335.78.
		{"GJ-S1 四杯茶第二件半价 254.63", Input{Lines: []Line{{Key: "tea", Amount: 27600}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_second", Stage: StageItem, Amount: 6900, Lines: []string{"tea"}}}},
			want{goods: 6900, svc: 1035, tax: 2728, total: 25463, disc: []int64{6900}, svcs: []int64{1035}, taxs: []int64{2608}}},
		{"GJ-S1 商品营销关掉后的新单 335.78", Input{Lines: []Line{{Key: "tea", Amount: 27600}}, Fees: pickup},
			want{svc: 1380, tax: 3598, total: 33578, disc: []int64{0}, svcs: []int64{1380}, taxs: []int64{3478}}},
		// GJ-S2: 优惠活动和券 turned off, the store coupon "20.00 over 100.00" the customer holds still
		// takes its money off a chicken of 169.00: 149.00; 5% is 7.45; 12% of 149.00 + 10.00 + 7.45 =
		// 166.45 is 19.974 → 19.97, by 156.45 / 10.00: 18.7702 / 1.1998 → 18.77 + 1.19, the cent to the
		// packaging: 18.77 / 1.20. 186.42.
		{"GJ-S2 关掉优惠后用手上的满100减20券 186.42", Input{Lines: []Line{{Key: "chicken", Amount: 16900}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "store_threshold", Stage: StageOrder, Amount: 2000}}},
			want{goods: 2000, svc: 745, tax: 1997, total: 18642, disc: []int64{2000}, svcs: []int64{745}, taxs: []int64{1877}}},
		// GJ-S3 (F16): a cut asked of Ken, director, 450.00, 12% tax included: 450.00 × 12 ÷ 112 =
		// 48.2142… → 48.21. Its commission is TestPricingCheckSamplesStaffAndCards'.
		{"GJ-S3 总监剪发 450.00，含税 48.21", Input{Lines: []Line{{Key: "cut", Amount: 45000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 4821, total: 45000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{4821}}},
		// DF-S1 (让 TA 帮忙付款): who pays moves no price: 150.00 + 180.00 + 90.00 + 49.00 = 469.00;
		// the tea is out: 379.00. DF-S2: 30.00 off 300.00: 420.00 − 30.00 + 49.00 = 439.00, by goods:
		// 30.00 × 150 ÷ 420 = 10.714, × 180 = 12.857, × 90 = 6.428 → 10.71 + 12.85 + 6.42, the two
		// cents to the largest rests: 10.71, 12.86, 6.43.
		{"DF-S1 朋友帮忙付 469.00", Input{Lines: []Line{{Key: "rice", Amount: 15000}, {Key: "noodles", Amount: 18000}, {Key: "tea", Amount: 9000}},
			Fees: Fees{Delivery: 4900}},
			want{total: 46900, disc: []int64{0, 0, 0}, svcs: []int64{0, 0, 0}, taxs: []int64{0, 0, 0}}},
		{"DF-S1 奶茶卖完 379.00", Input{Lines: []Line{{Key: "rice", Amount: 15000}, {Key: "noodles", Amount: 18000}}, Fees: Fees{Delivery: 4900}},
			want{total: 37900, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		{"DF-S2 满300减30，朋友帮忙付 439.00", Input{Lines: []Line{{Key: "rice", Amount: 15000}, {Key: "noodles", Amount: 18000}, {Key: "tea", Amount: 9000}},
			Fees: Fees{Delivery: 4900}, Adjustments: []Adjustment{{Kind: "amount_off", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 43900, disc: []int64{1071, 1286, 643}, svcs: []int64{0, 0, 0}, taxs: []int64{0, 0, 0}}},
		// LQ-S12 a service of 180.00, 12% tax included (180.00 × 12 ÷ 112 = 19.2857 → 19.29),
		// 179.60 typed at checkout (0.40 off), paid in cash to ₱1 down: 0.60 off, 179.00 paid;
		// the tax stays 19.29 (C9, C11).
		{"LQ-S12 服务单改实收 179.60 后现金收 179", Input{
			Lines: []Line{{Key: "table", Amount: 18000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "set_total", Stage: StageRound, Amount: 17960},
				{Kind: "cash_round", Stage: StageCash, Amount: 60}}},
			want{round: 40, cash: 60, tax: 1929, total: 17900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{1929}}},
		// PS-S4 (rules PS5, PS6): an outside courier takes D, paid online.
		// The courier's 95.00 is in no total: what the order costs is the same.
		{"PS-S4 D 在线付清，交 Lalamove", Input{
			Lines: []Line{{Key: "d", Amount: 37100}}, Fees: Fees{Delivery: 4900}},
			want{total: 42000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S13, PS-S14 (rules PS5, PS6, LQ5, P1; brian 2026-12-21): the courier hands the store what
		// is due at the door as it leaves. E 251.00 + 49.00 = 300.00, all of it in cash, nothing to round
		// (the cash table not checked). K 207.00 + 49.00 = 256.00 paid by GCash, F 251.00 added on, no
		// second delivery fee: 507.00, 251.00 of it in cash. C 199.50 + 49.00 = 248.50 with 248.20 of
		// balance: 0.30 left, in cash to ₱1 down 0.00, 0.30 rounded off as the courier leaves, 248.20
		// paid. B-S62: the same C with 100.00 of balance, 148.50 at the door: the balance moves no
		// price, 248.50.
		{"PS-S13 E 货到付款交跑腿，跑腿先交 300", Input{
			Lines: []Line{{Key: "e", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S14 K GCash 付 256 加 F，应付 507", Input{
			Lines: []Line{{Key: "h", Amount: 20700}, {Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 50700, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		{"PS-S14 C 余额付 248.20 剩 0.30，跑腿先交 0", Input{
			Lines: []Line{{Key: "c", Amount: 19950}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "cash_round", Stage: StageCash, Amount: 30}}},
			want{cash: 30, total: 24820, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"B-S62 C 余额付 100，跑腿先交 148.50", Input{
			Lines: []Line{{Key: "c", Amount: 19950}}, Fees: Fees{Delivery: 4900}},
			want{total: 24850, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// SB-S1–SB-S6 (docs/DELIVERY_FAIL_DESIGN.md §8.2): two pearl milk teas, 165.50 × 2 = 331.00, and the
		// 49.00 of 马卡蒂 CBD: 380.00, however it was paid. Closing it after a failed delivery changes none of
		// it (SB3, SB5): what is kept is worked out apart (TestPricingCheckFailKept).
		{"SB-S1 两杯珍珠奶茶送失败，关闭前后应付不变", Input{
			Lines: []Line{{Key: "tea", Amount: 33100}}, Fees: Fees{Delivery: 4900}},
			want{total: 38000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// SB-S7 (rules SB1, SB2, PS5, PS6): E 251.00 + 49.00 = 300.00 cash on delivery; the courier hands over
		// 300.00, brings it back and has the 300.00 back, Jun takes 300.00 at the door: 300.00 all along, the
		// courier's 90.00 no part of it.
		{"SB-S7 E 交跑腿送失败带回，再派 Jun", Input{
			Lines: []Line{{Key: "e", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// JJ-S1–JJ-S3 (docs/RIDER_SWAP_DESIGN.md §8, rules JJ1–JJ5): Jun's motorbike breaks down with B and C
		// on board, after A. A 331.00 + 49.00 = 380.00 cash; B 207.00 + 49.00 = 256.00 by GCash; C 199.00 +
		// 49.00 = 248.00, 100.00 of it balance, 148.00 at the door. Whoever brings them (Rommel on the road,
		// JJ-S1, JJ-S2) or brought back and sent again (JJ-S3, no second delivery fee, SB2): the same amounts.
		{"JJ-S1 A Jun 送到，门口收 380", Input{
			Lines: []Line{{Key: "a", Amount: 33100}}, Fees: Fees{Delivery: 4900}},
			want{total: 38000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"JJ-S1 B GCash 付 256，路上换 Rommel", Input{
			Lines: []Line{{Key: "b", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 25600, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"JJ-S1 C 余额付 100、门口收 148，路上换 Rommel", Input{
			Lines: []Line{{Key: "c", Amount: 19900}}, Fees: Fees{Delivery: 4900}},
			want{total: 24800, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"JJ-S3 C 带回店里再派 Rommel，配送费不另收", Input{
			Lines: []Line{{Key: "c", Amount: 19900}}, Fees: Fees{Delivery: 4900}},
			want{total: 24800, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// JJ-S4 (rule JJ6): D, two pearl milk teas paid by GCash, 165.50 × 2 = 331.00 + 49.00 = 380.00; the
		// tea spilled, the store makes it again and Rommel takes it from the store: still 380.00, no second
		// delivery fee, nothing more to pay. The spilled portion's 60.00 of stock is a waste, not money.
		{"JJ-S4 D 店里重做，Rommel 从店里送", Input{
			Lines: []Line{{Key: "tea", Amount: 33100}}, Fees: Fees{Delivery: 4900}},
			want{total: 38000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S8 (rule PS5, docs/DISPATCH_DESIGN.md §23): the platform, the rider and the link are typed, the fee
		// left out: H 207.00 + 49.00 = 256.00 paid online costs the same with any courier, no fee or 60.00.
		{"PS-S8 H 在线付清，交自己写的平台", Input{
			Lines: []Line{{Key: "h", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 25600, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S6 (rule PS7): very busy is +30 minutes; the same cart costs the same, 330.00 + 49.00.
		{"PS-S6 很忙：时间多 30 分钟，钱一样", Input{
			Lines: []Line{{Key: "a", Amount: 33000}}, Fees: Fees{Delivery: 4900}},
			want{total: 37900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S7 (rules PS5, PS6, review 4985cb9 C-3, C-4): F 251 + 49 = 300.00, the amount to pay set to
		// 0.00 before it leaves: 300.00 off, 0 at the door, a courier delivers it paid. C 199.50 + 49 =
		// 248.50 with 248.20 of balance: 0.30 left; a rider takes 0.00 in cash (₱1 down), 0.30 rounded
		// off, 248.20 paid (a courier the same since 2026-12-21, PS-S13).
		{"PS-S7 F 改实收 0，跑腿送达", Input{
			Lines: []Line{{Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "set_total", Stage: StageRound, Amount: 0}}},
			want{round: 30000, total: 0, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S7 C 余额付 248.20 剩 0.30，骑手现金收 0", Input{
			Lines: []Line{{Key: "c", Amount: 19950}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "cash_round", Stage: StageCash, Amount: 30}}},
			want{cash: 30, total: 24820, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// docs/MULTI_BRAND_DESIGN.md §11.3: one cart (pork × 2, rice × 2) at two brands of one store,
		// 12% tax included, delivery 50.00. The engine sees only each brand's prices and promotion.
		{"S10 一品湘：库价 58.00，满100减15", Input{
			Lines:       []Line{{Key: "pork", Amount: 11600}, {Key: "rice", Amount: 600}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 5000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 1500}}},
			want{goods: 1500, tax: 1146, total: 15700,
				disc: []int64{1426, 74}, svcs: []int64{0, 0}, taxs: []int64{1090, 56}}},
		{"S10 好吃党：品牌价 52.00，满100减10", Input{
			Lines:       []Line{{Key: "pork", Amount: 10400}, {Key: "rice", Amount: 600}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 5000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 1000}}},
			want{goods: 1000, tax: 1071, total: 15000,
				disc: []int64{945, 55}, svcs: []int64{0, 0}, taxs: []int64{1013, 58}}},
		{"S10 好吃党没有自己的活动：一品湘的不跨品牌", Input{
			Lines: []Line{{Key: "pork", Amount: 10400}, {Key: "rice", Amount: 600}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 5000}},
			want{tax: 1179, total: 16000,
				disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{1115, 64}}},
		// S12, S13 (docs/CODE_REVIEW_FIX_PLAN.md H07): a pickup of three waters, 15.00 off, and
		// the order after one and after two of them are refunded.
		{"S12 自取三瓶水，第二份半价", Input{Lines: []Line{{Key: "water", Amount: 9000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_second", Stage: StageItem, Amount: 1500, Lines: []string{"water"}}}},
			want{goods: 1500, svc: 375, tax: 1065, total: 9940, disc: []int64{1500}, svcs: []int64{375}, taxs: []int64{945}}},
		{"S12 退一瓶后：两瓶，第二份半价", Input{Lines: []Line{{Key: "water", Amount: 6000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_second", Stage: StageItem, Amount: 1500, Lines: []string{"water"}}}},
			want{goods: 1500, svc: 225, tax: 687, total: 6412, disc: []int64{1500}, svcs: []int64{225}, taxs: []int64{567}}},
		{"S13 退一瓶后：两瓶，不到满减门槛", Input{Lines: []Line{{Key: "water", Amount: 6000}}, Fees: pickup},
			want{svc: 300, tax: 876, total: 8176, disc: []int64{0}, svcs: []int64{300}, taxs: []int64{756}}},
		{"S12 S13 退两瓶后：一瓶", Input{Lines: []Line{{Key: "water", Amount: 3000}}, Fees: pickup},
			want{svc: 150, tax: 498, total: 4648, disc: []int64{0}, svcs: []int64{150}, taxs: []int64{378}}},
		{"S13 店铺原因退一瓶后：满减留 10.00", Input{Lines: []Line{{Key: "water", Amount: 6000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 1000}}},
			want{goods: 1000, svc: 250, tax: 750, total: 7000, disc: []int64{1000}, svcs: []int64{250}, taxs: []int64{630}}},
		{"S13 店铺原因退两瓶后：满减留 5.00", Input{Lines: []Line{{Key: "water", Amount: 3000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 500}}},
			want{goods: 500, svc: 125, tax: 435, total: 4060, disc: []int64{500}, svcs: []int64{125}, taxs: []int64{315}}},
		// S15 (docs/CODE_REVIEW_FIX_PLAN.md M01): four waters, 15.00 off for spending 90.00.
		// 120.00 − 15.00 = 105.00, service 5.25, packaging 10.00, tax 120.25 × 12% = 14.43.
		// After one is returned the order is S13's three waters with the same 15.00 off: 99.40.
		{"S15 自取四瓶水，满 90 减 15", Input{Lines: []Line{{Key: "water", Amount: 12000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 1500}}},
			want{goods: 1500, svc: 525, tax: 1443, total: 13468, disc: []int64{1500}, svcs: []int64{525}, taxs: []int64{1323}}},
		{"S15 退一瓶后：三瓶，仍按下单时的满 90 减 15", Input{Lines: []Line{{Key: "water", Amount: 9000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 1500}}},
			want{goods: 1500, svc: 375, tax: 1065, total: 9940, disc: []int64{1500}, svcs: []int64{375}, taxs: []int64{945}}},
		// S16 (docs/CODE_REVIEW_FIX_PLAN.md M02): a tea delivered (161.34, sample S11 C) gets a water added.
		// 99.00, service 4.95, packaging 10.00, tax 113.95 × 12% = 13.67, delivery 69.00 untaxed: 196.62.
		// Each dish's tax: tea (69.00 + 3.45) × 12% = 8.69, water (30.00 + 1.50) × 12% = 3.78; packaging's 1.20.
		{"S16 外卖茶加一瓶水", Input{Lines: []Line{{Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}},
			Fees: Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000, Delivery: 6900}},
			want{svc: 495, tax: 1367, total: 19662, disc: []int64{0, 0}, svcs: []int64{345, 150}, taxs: []int64{869, 378}}},
		// S24 (CODEX_REVIEW_979ad91 M2): the water of S16 taken off before the order is accepted, then
		// another tea added: two teas 138.00, service 6.90 (3.45 each), packaging 10.00,
		// tax 154.90 × 12% = 18.588 → 18.59, delivery 69.00 untaxed: 242.49. The teas' own tax leaves out
		// the packaging's 1.20: 17.39, 8.695 each → 8.69 + 8.69, the cent left to the first: 8.70 and 8.69.
		{"S24 外卖茶，退掉水之后再加一杯茶", Input{Lines: []Line{{Key: "tea", Amount: 6900}, {Key: "tea2", Amount: 6900}},
			Fees: Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000, Delivery: 6900}},
			want{svc: 690, tax: 1859, total: 24249, disc: []int64{0, 0}, svcs: []int64{345, 345}, taxs: []int64{870, 869}}},
		// S27 (CODEX_REVIEW_979ad91 N3): a pickup of tea and water paid in advance, the water taken off
		// before the customer collects it. Tea and water 99.00, service 4.95 (3.45 + 1.50), packaging 10.00,
		// tax 113.95 × 12% = 13.674 → 13.67 (tea 8.69, water 3.78, the packaging's 1.20): 127.62.
		// The tea alone: 69.00, service 3.45, tax 82.45 × 12% = 9.894 → 9.89, of it the packaging's
		// 9.89 × 10.00 / 82.45 = 1.1995 → 1.20 and the tea's 8.69: 92.34. 35.28 was paid too much.
		{"S27 自取茶加水（预付）", Input{Lines: []Line{{Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}}, Fees: pickup},
			want{svc: 495, tax: 1367, total: 12762, disc: []int64{0, 0}, svcs: []int64{345, 150}, taxs: []int64{869, 378}}},
		{"S27 退掉水之后只剩茶", Input{Lines: []Line{{Key: "tea", Amount: 6900}}, Fees: pickup},
			want{svc: 345, tax: 989, total: 9234, disc: []int64{0}, svcs: []int64{345}, taxs: []int64{869}}},
		// S19: the second one at half price counts in pairs. Waters at 30.00, pickup.
		// 4: 120.00 − 2 × 15.00 = 90.00, service 4.50, packaging 10.00, tax 104.50 × 12% = 12.54: 117.04.
		// 5: the fifth is at its price again. 150.00 − 30.00 = 120.00, service 6.00, tax 136.00 × 12% = 16.32: 152.32.
		// The water's own tax leaves out the packaging's 1.20: 94.50 × 12% = 11.34 and 126.00 × 12% = 15.12.
		{"S19 自取四瓶水，第二件半价（两件一组）", Input{Lines: []Line{{Key: "water", Amount: 12000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_second", Stage: StageItem, Amount: 3000, Lines: []string{"water"}}}},
			want{goods: 3000, svc: 450, tax: 1254, total: 11704, disc: []int64{3000}, svcs: []int64{450}, taxs: []int64{1134}}},
		{"S19 自取五瓶水，第五件原价", Input{Lines: []Line{{Key: "water", Amount: 15000}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_second", Stage: StageItem, Amount: 3000, Lines: []string{"water"}}}},
			want{goods: 3000, svc: 600, tax: 1632, total: 15232, disc: []int64{3000}, svcs: []int64{600}, taxs: []int64{1512}}},
		// S20: buy a tea, get a water free. The gift is a line of 0: it takes no
		// discount, service charge or tax, and counts toward no threshold. Pickup.
		// Two teas 138.00 and their two free waters: service 6.90, packaging 10.00,
		// tax 154.90 × 12% = 18.59: 173.49. The teas' own tax leaves out the
		// packaging's 1.20: 144.90 × 12% = 17.39.
		{"S20 自取两杯茶，送两瓶水（赠品 0 元）", Input{Lines: []Line{{Key: "tea", Amount: 13800}, {Key: "gift", Amount: 0}}, Fees: pickup},
			want{svc: 690, tax: 1859, total: 17349, disc: []int64{0, 0}, svcs: []int64{690, 0}, taxs: []int64{1739, 0}}},
		// With a water bought as well (30.00) the dishes are 168.00 and reach
		// "150 off 20": 148.00. The 20.00 is shared 138 : 30 = 16.43 and 3.57,
		// nothing to the gift. Service 7.40 (6.08 and 1.32), tax 165.40 × 12% =
		// 19.85 (tea 127.65 × 12% = 15.32, water 27.75 × 12% = 3.33, packaging 1.20): 185.25.
		{"S20 两杯茶 + 买一瓶水 + 送两瓶水，满150减20", Input{Lines: []Line{{Key: "tea", Amount: 13800}, {Key: "water", Amount: 3000},
			{Key: "gift", Amount: 0}}, Fees: pickup, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 2000}}},
			want{goods: 2000, svc: 740, tax: 1985, total: 18525, disc: []int64{1643, 357, 0}, svcs: []int64{608, 132, 0},
				taxs: []int64{1532, 333, 0}}},
		// S21 (docs/MENU_IMAGE_IMPORT_DESIGN.md §11): a price list prints 牛肉面 小份 180 / 大份 240. The import
		// writes the item at 180.00 with a size group, 大份 +60.00. Pickup, two 大份: (180.00 + 60.00) × 2 = 480.00,
		// service 24.00, packaging 10.00, tax 514.00 × 12% = 61.68: 575.68. The line's own tax: 504.00 × 12% = 60.48.
		{"S21 图片导入的规格商品：大份两份", Input{Lines: []Line{{Key: "noodle", Amount: 48000}}, Fees: pickup},
			want{svc: 2400, tax: 6168, total: 57568, disc: []int64{0}, svcs: []int64{2400}, taxs: []int64{6048}}},
		// A later import changes the price to 190.00; the size still adds 60.00. One 大份: 250.00,
		// service 12.50, packaging 10.00, tax 272.50 × 12% = 32.70: 305.20. Line tax 262.50 × 12% = 31.50.
		{"S21 再次导入改价 190 后：大份一份", Input{Lines: []Line{{Key: "noodle", Amount: 25000}}, Fees: pickup},
			want{svc: 1250, tax: 3270, total: 30520, disc: []int64{0}, svcs: []int64{1250}, taxs: []int64{3150}}},
		// The second import is taken back: 180.00 again. One 大份: 240.00, service 12.00, packaging 10.00,
		// tax 262.00 × 12% = 31.44: 293.44. Line tax 252.00 × 12% = 30.24.
		{"S21 撤销改价后：大份一份", Input{Lines: []Line{{Key: "noodle", Amount: 24000}}, Fees: pickup},
			want{svc: 1200, tax: 3144, total: 29344, disc: []int64{0}, svcs: []int64{1200}, taxs: []int64{3024}}},
		// S29 (docs/CUSTOMER_GROUP_DESIGN.md §13): a group coupon is a store coupon. The joining gift, no
		// minimum 20.00, with the store's 100 off: the 100.00 as in S2 (91.85 / 8.15, 246.15 / 21.85 left),
		// then the 20.00 on 268.00: 18.3694 / 1.6306 → 18.36 + 1.63, the cent to the chicken: 18.37 / 1.63.
		// Each dish: 110.22 / 9.78; net 227.78 / 20.22 = 248.00. Service 12.40: 11.389 / 1.011 → 11.39 / 1.01.
		// Tax (248.00 + 10.00 + 12.40) × 12% = 32.448 → 32.45; by 239.17 / 21.23 / 10.00: 28.702 / 2.548 / 1.200
		// → 28.70 + 2.54 + 1.20, the cent to the water: 28.70 / 2.55. 368 + 10 + 69 + 12.40 − 120 + 32.45 = 371.85.
		{"S29 外卖满减100 + 进群礼无门槛券20", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 10000},
			{Kind: "store_free", Stage: StageOrder, Amount: 2000}}},
			want{goods: 12000, svc: 1240, tax: 3245, total: 37185,
				disc: []int64{11022, 978}, svcs: []int64{1139, 101}, taxs: []int64{2870, 255}}},
		// S30: a rush's "300 off 40" and the joining gift, no promotion, in the coupons' order (threshold,
		// then no minimum; the threshold on the goods' prices, 368.00). 40.00 on 368.00: 36.7391 / 3.2609 → 36.73 + 3.26, the cent to the chicken: 36.74 / 3.26,
		// 301.26 / 26.74 left; 20.00 on 328.00: 18.3695 / 1.6305 → 18.37 / 1.63. Each dish: 55.11 / 4.89;
		// net 282.89 / 25.11 = 308.00. Service 15.40: 14.1445 / 1.2555 → 14.14 + 1.25, the cent to the water:
		// 14.14 / 1.26. Tax (308.00 + 10.00 + 15.40) × 12% = 40.008 → 40.01; by 297.03 / 26.37 / 10.00:
		// 35.6454 / 3.1646 / 1.2001 → 35.64 + 3.16 + 1.20, the cent to the chicken: 35.65 / 3.16.
		// 368 + 10 + 69 + 15.40 − 60 + 40.01 = 442.41.
		{"S30 外卖抢到的满300减40 + 进群礼无门槛券20", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "store_threshold", Stage: StageOrder, Amount: 4000},
			{Kind: "store_free", Stage: StageOrder, Amount: 2000}}},
			want{goods: 6000, svc: 1540, tax: 4001, total: 44241,
				disc: []int64{5511, 489}, svcs: []int64{1414, 126}, taxs: []int64{3565, 316}}},
		// S31 (review 58fcf7d D1): pickup, a tea and two waters, "100 off 20". 20.00 on 69 : 60:
		// 10.6977 / 9.3023 → 10.69 + 9.30, the cent to the tea: 10.70 / 9.30; net 58.30 / 50.70 = 109.00.
		// Service 5.45: 2.915 / 2.535 → 2.91 + 2.53, the same fraction, the cent to the first: 2.92 / 2.53.
		// Tax (109.00 + 10.00 + 5.45) × 12% = 14.934 → 14.93; by 61.22 / 53.23 / 10.00: 7.3444 / 6.3859 /
		// 1.1997 → 7.34 + 6.38 + 1.19, two cents to the packaging and the water: 7.34 / 6.39 / 1.20. 139.38.
		{"S31 自取茶 + 两瓶水，满100减20", Input{Lines: []Line{{Key: "tea", Amount: 6900}, {Key: "water", Amount: 6000}},
			Fees: pickup, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 2000}}},
			want{goods: 2000, svc: 545, tax: 1493, total: 13938, disc: []int64{1070, 930}, svcs: []int64{292, 253}, taxs: []int64{734, 639}}},
		// A water voided for the customer's reason: 99.00 is under the order's own 100 (its stored terms,
		// not the store's new "50 off 10"); another promotion "90 off 5" takes over. 5.00 on 69 : 30:
		// 3.4848 / 1.5152 → 3.48 + 1.51, the cent to the water: 3.48 / 1.52; net 65.52 / 28.48 = 94.00.
		// Service 4.70: 3.276 / 1.424 → 3.28 / 1.42. Tax (94.00 + 10.00 + 4.70) × 12% = 13.044 → 13.04; by
		// 68.80 / 29.90 / 10.00: 8.2535 / 3.5869 / 1.1996 → 8.25 + 3.58 + 1.19, two cents to the packaging
		// and the water: 8.25 / 3.59 / 1.20. 121.74. (Without the other promotion it is S27's 127.62.)
		{"S31 退一瓶水后换成满90减5", Input{Lines: []Line{{Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}},
			Fees: pickup, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 500}}},
			want{goods: 500, svc: 470, tax: 1304, total: 12174, disc: []int64{348, 152}, svcs: []int64{328, 142}, taxs: []int64{825, 359}}},
		// S34 (review 58fcf7d D2): pickup, the second tea half price, a "120 off 20" coupon judged on the
		// dishes after the dish promotion. Two teas: 138.00 − 34.50 = 103.50, short of 120.00: no coupon.
		// Service 103.50 × 5% = 5.175 → 5.18; tax 118.68 × 12% = 14.2416 → 14.24, the packaging's
		// 14.24 × 10.00 / 118.68 = 1.1999 → 1.20, the tea's 13.04. 132.92.
		{"S34 自取两杯茶第二杯半价，满120减20的券不够门槛", Input{Lines: []Line{{Key: "tea", Amount: 13800}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "dish_second", Stage: StageItem, Amount: 3450, Lines: []string{"tea"}}}},
			want{goods: 3450, svc: 518, tax: 1424, total: 13292, disc: []int64{3450}, svcs: []int64{518}, taxs: []int64{1304}}},
		// Three teas: 207.00 − 34.50 = 172.50 ≥ 120.00, the coupon − 20.00 = 152.50. Service 7.625 → 7.63;
		// tax 170.13 × 12% = 20.4156 → 20.42, the packaging's 20.42 × 10.00 / 170.13 = 1.2003 → 1.20 (the
		// tea's 19.2197 has the larger fraction and takes the cent: 19.22). 190.55.
		{"S34 自取三杯茶第二杯半价，再用满120减20的券", Input{Lines: []Line{{Key: "tea", Amount: 20700}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "dish_second", Stage: StageItem, Amount: 3450, Lines: []string{"tea"}},
				{Kind: "store_threshold", Stage: StageOrder, Amount: 2000}}},
			want{goods: 5450, svc: 763, tax: 2042, total: 19055, disc: []int64{5450}, svcs: []int64{763}, taxs: []int64{1922}}},
		// S37 (docs/ORDER_KIND_DESIGN.md K-S1): a store that sells goods and services, tax 12% included,
		// no service charge or packaging. The delivery promotion "500 off 50" and the service
		// promotion "1,500 off 150" never mix (rules K2, K3).
		// (a) A goods order delivered: 380.00 + 260.00 = 640.00 ≥ 500 → − 50.00 split 380 : 260:
		// 29.6875 / 20.3125 → 29.68 + 20.31 = 49.99, the shampoo's larger fraction takes the cent:
		// 29.69 / 20.31; nets 350.31 / 239.69 = 590.00. Tax 590.00 × 12/112 = 63.214 → 63.21 (the
		// delivery fee is not taxed), split 37.5307 / 25.6793 → 37.53 + 25.67 = 63.20, the oil's larger
		// fraction takes the cent: 37.53 / 25.68. Payable 590.00 + 49.00 = 639.00.
		{"S37 K-S1(a) 商品订单外卖满500减50，服务活动不看", Input{Lines: []Line{{Key: "shampoo", Amount: 38000}, {Key: "oil", Amount: 26000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 5000}}},
			want{goods: 5000, tax: 6321, total: 63900, disc: []int64{2969, 2031}, svcs: []int64{0, 0}, taxs: []int64{3753, 2568}}},
		// (b) A service order: colour 1,200.00 + scalp care 280.00 + a shampoo sold at the till 380.00 =
		// 1,860.00 ≥ 1,500 → the service promotion − 150.00 split 1,200 : 280 : 380: 96.7741 / 22.5806 /
		// 30.6451 → 149.99, the shampoo takes the cent: 96.77 / 22.58 / 30.65; nets 1,103.23 / 257.42 /
		// 349.35 = 1,710.00. Tax 1,710.00 × 12/112 = 183.214 → 183.21, split 118.2004 / 27.5801 / 37.4295
		// → 183.20, the shampoo takes the cent: 118.20 / 27.58 / 37.43. Payable 1,710.00.
		{"S37 K-S1(b) 服务订单满1500减150，店里卖的洗发水也算门槛", Input{Lines: []Line{{Key: "colour", Amount: 120000}, {Key: "scalp", Amount: 28000},
			{Key: "shampoo", Amount: 38000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 15000}}},
			want{goods: 15000, tax: 18321, total: 171000, disc: []int64{9677, 2258, 3065}, svcs: []int64{0, 0, 0}, taxs: []int64{11820, 2758, 3743}}},
		// (c) Without the shampoo: 1,480.00 < 1,500, no promotion. Tax 1,480.00 × 12/112 = 158.571 →
		// 158.57, split 128.5703 / 29.9997 → 158.56, the scalp care takes the cent: 128.57 / 30.00.
		{"S37 K-S1(c) 服务订单不买洗发水，不够满1500", Input{Lines: []Line{{Key: "colour", Amount: 120000}, {Key: "scalp", Amount: 28000}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 15857, total: 148000, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{12857, 3000}}},
		// S38 (docs/OPTION_TEMPLATE_DESIGN.md T-S1): milk tea 120.00, large +20.00 (a spec template),
		// pearls +15.00 twice and coconut jelly +15.00 (a priced add-on template), sugar and ice tags free.
		// One cup = 120.00 + 20.00 + 15.00 × 2 + 15.00 = 185.00; the two cups have different item notes so
		// they are two lines of 185.00 (T6). Tax 12% included: 370.00 × 12/112 = 39.642 → 39.64, split
		// 1 : 1 → 19.82 / 19.82. Payable 370.00, the same as one line of two.
		{"S38 T-S1 奶茶两杯备注不同分两行，规格加料按模板加价，口味和备注0元", Input{Lines: []Line{{Key: "tea1", Amount: 18500}, {Key: "tea2", Amount: 18500}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 3964, total: 37000, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{1982, 1982}}},
		{"S38 T-S1 同样两杯一行×2", Input{Lines: []Line{{Key: "tea", Amount: 37000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 3964, total: 37000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{3964}}},
		// S39 (docs/OPTION_TEMPLATE_DESIGN.md T-S2): the cup size template has large +20.00; cheese foam
		// tea 150.00 set its own large at +30.00 (T3), milk tea 120.00 follows the template (medium +0).
		// Lines 150.00 + 30.00 = 180.00 (not 170.00) and 120.00; 300.00 ≥ 300 → − 30.00 split 180 : 120 =
		// 18.00 / 12.00 exactly; nets 162.00 / 108.00 = 270.00. Tax 12% included: 270.00 × 12/112 =
		// 28.928 → 28.93, split 162 : 108 → 17.358 / 11.572 → 28.92, the cheese foam's larger fraction
		// takes the cent: 17.36 / 11.57. Payable 270.00.
		{"S39 T-S2 单品改价大杯+30不跟模板，再满300减30", Input{Lines: []Line{{Key: "cheese", Amount: 18000}, {Key: "milk", Amount: 12000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, tax: 2893, total: 27000, disc: []int64{1800, 1200}, svcs: []int64{0, 0}, taxs: []int64{1736, 1157}}},
		// Service orders (服务第一批), the sample stores of docs/BOOKING_DESIGN.md §14.3 and
		// docs/SERVICE_DESIGN.md §10.3: tax 12% included, no service charge or packaging.
		// S40 BK-S1: a cut asked of the director 300.00 + 150.00 (his level, a system spec) = 450.00 and a
		// colour by anyone at the base price 1,200.00 = 1,650.00 ≥ 1,000 → − 150.00 split 450 : 1,200:
		// 40.909 / 109.0909 → 149.99, the cut's larger fraction takes the cent: 40.91 / 109.09; nets
		// 409.09 / 1,090.91 = 1,500.00. Tax 1,500.00 × 12/112 = 160.714 → 160.71, split 43.829 / 116.880
		// → 160.70, the cut takes the cent: 43.83 / 116.88. Payable 1,500.00.
		{"S40 BK-S1 指定总监剪发 + 不指定染发，服务活动满1000减150", Input{Lines: []Line{{Key: "cut", Amount: 45000}, {Key: "colour", Amount: 120000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 15000}}},
			want{goods: 15000, tax: 16071, total: 150000, disc: []int64{4091, 10909}, svcs: []int64{0, 0}, taxs: []int64{4383, 11688}}},
		// S41 BK-S2 (a): the cut quoted 300.00 and now 350.00 → 300.00 (the lower); scalp care added at
		// the store at today's 280.00 = 580.00. Tax 580.00 × 12/112 = 62.142 → 62.14, split 32.1413 /
		// 29.9986 → 62.13, the scalp care takes the cent: 32.14 / 30.00. Payable 580.00.
		{"S41 BK-S2(a) 报价300现价350取低，当场加头皮护理", Input{Lines: []Line{{Key: "cut", Amount: 30000}, {Key: "scalp", Amount: 28000}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 6214, total: 58000, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{3214, 3000}}},
		// (b) now 260.00 → 260.00; + 280.00 = 540.00. Tax 540.00 × 12/112 = 57.857 → 57.86, split
		// 27.8607 / 29.9993 → 57.85, the scalp care takes the cent: 27.86 / 30.00. Payable 540.00.
		{"S41 BK-S2(b) 报价300现价260取低", Input{Lines: []Line{{Key: "cut", Amount: 26000}, {Key: "scalp", Amount: 28000}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 5786, total: 54000, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{2786, 3000}}},
		// S42 G-S1: two guests in one order. Full body 600.00 + 90 minutes 300.00 + senior therapist
		// 100.00 + the fee for asking 50.00 = 1,050.00; 30 more minutes 250.00 (no fee for asking);
		// the friend's foot massage by anyone 400.00 = 1,700.00 ≥ 1,000 → − 100.00 split 1,050 : 250 :
		// 400: 61.764 / 14.705 / 23.529 → 99.98, two cents by the larger fractions (foot .94, more .58):
		// 61.76 / 14.71 / 23.53; nets 988.24 / 235.29 / 376.47 = 1,600.00. Tax 1,600.00 × 12/112 =
		// 171.428 → 171.43, split 105.8837 / 25.2099 / 40.3364 → 171.41, two cents (more .99, foot
		// .64): 105.88 / 25.21 / 40.34. Payable 1,600.00.
		{"S42 G-S1 两位一张单：指定高级技师推拿90分钟+点钟、加钟、朋友足底，满1000减100", Input{Lines: []Line{{Key: "body", Amount: 105000},
			{Key: "more", Amount: 25000}, {Key: "foot", Amount: 40000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 10000, tax: 17143, total: 160000, disc: []int64{6176, 1471, 2353}, svcs: []int64{0, 0, 0},
				taxs: []int64{10588, 2521, 4034}}},
		// S43 G-S5: full body 600.00 + 90 minutes 300.00 + oil 150.00 = 1,050.00 and a private room's
		// fee 100.00 (a line of its own) = 1,150.00 ≥ 1,000 → − 100.00 split 1,050 : 100: 91.304 / 8.695
		// → 99.99, the room takes the cent: 91.30 / 8.70; nets 958.70 / 91.30 = 1,050.00. Tax 1,050.00 ×
		// 12/112 = 112.50, split 102.7178 / 9.7821 → 112.49, the massage takes the cent: 102.72 / 9.78.
		{"S43 G-S5 全身按摩90分钟+精油+独立房间房费，满1000减100", Input{Lines: []Line{{Key: "body", Amount: 105000}, {Key: "room", Amount: 10000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 10000, tax: 11250, total: 105000, disc: []int64{9130, 870}, svcs: []int64{0, 0}, taxs: []int64{10272, 978}}},
		// The store moved the guest to the hall (no room fee): 1,050.00 − 100.00 = 950.00, tax 950.00 ×
		// 12/112 = 101.785 → 101.79.
		{"S43 G-S5 店里原因换到大厅，没有房费", Input{Lines: []Line{{Key: "body", Amount: 105000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 10000, tax: 10179, total: 95000, disc: []int64{10000}, svcs: []int64{0}, taxs: []int64{10179}}},
		// S44 K-S2: the quote 1,050.00 with promotion B "Friday 1,000 off 150" (the service's day) →
		// 900.00, tax 900.00 × 12/112 = 96.428 → 96.43; at the store the same (the quote is lower than
		// today's 1,130.00, B on its terms beats A's 100.00). Moved by the guest: A → 950.00, tax 101.79.
		{"S44 K-S2 约时按服务那天选活动B，到店仍按报价和B", Input{Lines: []Line{{Key: "body", Amount: 105000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 15000}}},
			want{goods: 15000, tax: 9643, total: 90000, disc: []int64{15000}, svcs: []int64{0}, taxs: []int64{9643}}},
		{"S44 K-S2 顾客自己改约到周六，活动重选A", Input{Lines: []Line{{Key: "body", Amount: 105000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 10000, tax: 10179, total: 95000, disc: []int64{10000}, svcs: []int64{0}, taxs: []int64{10179}}},
		// Service orders (服务第二批): numbers taken at the door of the sample spa, tax 12% included.
		// S45 R-S1 (a): the rotation gives Lily (senior therapist) to a guest who asked for anyone: the
		// base price 600.00, no level, no fee for asking (BK2, G2). Tax 600.00 × 12/112 = 64.285 → 64.29.
		{"S45 R-S1(a) 轮钟派的人按不指定算", Input{Lines: []Line{{Key: "body", Amount: 60000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 6429, total: 60000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{6429}}},
		// (b) two people: the first asks for Mei (no level price) by name 600.00 + 50.00 = 650.00, the
		// second anyone 600.00 = 1,250.00 ≥ 1,000 → − 100.00 split 650 : 600 = 52.00 / 48.00 exactly;
		// nets 598.00 / 552.00 = 1,150.00. Tax 1,150.00 × 12/112 = 123.214 → 123.21, split 64.0692 /
		// 59.1408 → 123.20, the first's fraction is larger: 64.07 / 59.14. Payable 1,150.00.
		{"S45 R-S1(b) 两位一个号：一位点名Mei+点钟，一位谁都行，满1000减100", Input{Lines: []Line{{Key: "mei", Amount: 65000},
			{Key: "tom", Amount: 60000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 10000}}},
			want{goods: 10000, tax: 12321, total: 115000, disc: []int64{5200, 4800}, svcs: []int64{0, 0}, taxs: []int64{6407, 5914}}},
		// S51 G-S3 (服务第四批): a billiard table 17:20 to 19:04 is 2 standard blocks 2 × 90.00 = 180.00
		// and 2 peak blocks 2 × 120.00 = 240.00 (the blocks are TestPricingCheckSamplesTimed's), drinks
		// 2 × 60.00 = 120.00: 540.00. Tax 540.00 × 12/112 = 57.857 → 57.86, split 180 : 240 : 120, in
		// cents 5786 × 180/540 = 1928.67, × 240/540 = 2571.56, × 120/540 = 1285.78 → 1928 + 2571 + 1285 =
		// 5784, the two cents go to the larger fractions .78 (drinks) and .67 (standard): 19.29 / 25.71 /
		// 12.86. Payable 540.00.
		{"S51 G-S3 台球17:20开台19:04结账：平时2块+高峰2块+饮料", Input{Lines: []Line{{Key: "plain", Amount: 18000},
			{Key: "peak", Amount: 24000}, {Key: "drinks", Amount: 12000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 5786, total: 54000, disc: []int64{0, 0, 0}, svcs: []int64{0, 0, 0}, taxs: []int64{1929, 2571, 1286}}},
		// The same table closed at 18:54: the last block's 4 minutes are within the grace, 2 standard
		// blocks 180.00 and 1 peak 120.00, drinks 120.00: 420.00. Tax 420.00 × 12/112 = 45.00 exactly,
		// in cents 4500 × 180/420 = 1928.57, × 120/420 = 1285.71 twice → 1928 + 1285 + 1285 = 4498, the
		// two .71 take a cent each: 19.28 / 12.86 / 12.86.
		{"S51 G-S3 同一张台18:54结账，最后4分钟在宽限内不收", Input{Lines: []Line{{Key: "plain", Amount: 18000},
			{Key: "peak", Amount: 12000}, {Key: "drinks", Amount: 12000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 4500, total: 42000, disc: []int64{0, 0, 0}, svcs: []int64{0, 0, 0}, taxs: []int64{1928, 1286, 1286}}},
		// S52 G-S2 (服务第四批): daily cleaning at home 800.00 for 2 hours, "3 hours" +350.00, coming
		// costs 100.00 (the order's delivery fee), "900 off 80", tax 12% included. (a) 3 hours: the
		// service 1,150.00 ≥ 900 → − 80.00, net 1,070.00; tax 1,070.00 × 12/112 = 114.642 → 114.64 (the
		// fee is not taxed); payable 1,150.00 + 100.00 − 80.00 = 1,170.00.
		{"S52 G-S2(a) 上门保洁3小时+上门费，满900减80，上门费不计税", Input{Lines: []Line{{Key: "clean", Amount: 115000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 10000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 8000}}},
			want{goods: 8000, tax: 11464, total: 117000, disc: []int64{8000}, svcs: []int64{0}, taxs: []int64{11464}}},
		// (b) 2 hours: the service 800.00 < 900 (the threshold does not count the fee, though 800 +
		// 100 = 900) → nothing off; tax 800.00 × 12/112 = 85.714 → 85.71; payable 800.00 + 100.00 =
		// 900.00.
		{"S52 G-S2(b) 上门保洁2小时：800+上门费100也不够满900", Input{Lines: []Line{{Key: "clean", Amount: 80000}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 10000}},
			want{tax: 8571, total: 90000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{8571}}},
		// (c) the store also runs "free home visit" (免上门费, a free-delivery promotion of the service
		// kind). An order takes one promotion, the one taking off more: 100.00 > 80.00, so the fee goes
		// and the 80.00 does not; the service 1,150.00 has nothing off, tax 1,150.00 × 12/112 =
		// 123.214 → 123.21; payable 1,150.00 + 100.00 − 100.00 = 1,150.00.
		{"S52 G-S2(c) 3小时，满900减80和免上门费只取大的：免上门费", Input{Lines: []Line{{Key: "clean", Amount: 115000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 10000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageDelivery, Whole: true}}},
			want{ship: 10000, tax: 12321, total: 115000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{12321}}},
		// (d) 2 hours with the free home visit: 800.00, tax 85.71 as (b); payable 800.00 + 100.00 −
		// 100.00 = 800.00.
		{"S52 G-S2(d) 2小时+免上门费", Input{Lines: []Line{{Key: "clean", Amount: 80000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, Delivery: 10000},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageDelivery, Whole: true}}},
			want{ship: 10000, tax: 8571, total: 80000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{8571}}},
		// S53 G9 (服务第四批): a seat of flow yoga is one line, quantity 1, at the class's price 450.00;
		// tax 450.00 × 12/112 = 48.214 → 48.21; payable 450.00 (the card pays it at checkout, BK6: the
		// order's money stays as it is).
		{"S53 G9 瑜伽团课一个名额", Input{Lines: []Line{{Key: "yoga", Amount: 45000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true}},
			want{tax: 4821, total: 45000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{4821}}},
		// S63 (codex review 08d6ec0 H04): a cut booked in the mall, tax 12% included, a platform coupon
		// after tax. Ken 450.00: tax 450.00 × 12/112 = 48.214 → 48.21, less 50.00: 400.00. Mia 380.00:
		// tax 380.00 × 12/112 = 40.714 → 40.71, less 30.00: 350.00. The statement is 50.00 + 30.00.
		{"S63 服务订单用平台券 Ken", Input{Lines: []Line{{Key: "cut", Amount: 45000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "platform_free", Stage: StagePlatform, Amount: 5000}}},
			want{tax: 4821, platform: 5000, total: 40000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{4821}}},
		{"S63 服务订单用平台券 Mia", Input{Lines: []Line{{Key: "cut", Amount: 38000}}, Fees: Fees{TaxRateBP: 1200, TaxInclusive: true},
			Adjustments: []Adjustment{{Kind: "platform_free", Stage: StagePlatform, Amount: 3000}}},
			want{tax: 4071, platform: 3000, total: 35000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{4071}}},
		// S64 (review 5b80f72 B01-1): a table, tax 12% included, service 5%, "spend 300, 30 off" on every round.
		// Round 1, chicken × 2 338.00 and a tea 69.00 = 407.00: the 30.00 splits 30 × 338/407 = 24.914 → 24.91 and
		// 30 × 69/407 = 5.086 → 5.09; 313.09 and 63.91 are left, 377.00; service 15.6545 → 15.65 and 3.1955 → 3.20,
		// 18.85; tax (377.00 + 18.85) × 12/112 = 42.4125 → 42.41: 328.74 × 12/112 = 35.22 and 67.11 × 12/112 = 7.19;
		// payable 377.00 + 18.85 = 395.85.
		{"S64 堂食满300减30 第一轮", Input{Lines: []Line{{Key: "chicken", Amount: 33800}, {Key: "tea", Amount: 6900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, svc: 1885, tax: 4241, total: 39585,
				disc: []int64{2491, 509}, svcs: []int64{1565, 320}, taxs: []int64{3522, 719}}},
		// Round 2, the same again, 814.00: the 30.00 is still one 30.00, 30 × 338/814 = 12.457 → 12.46 on each
		// chicken line and 30 × 69/814 = 2.543 → 2.54 on each tea; 325.54 and 66.46 are left on each pair, 784.00;
		// service 16.277 → 16.28 and 3.323 → 3.32 a pair, 39.20; tax (784.00 + 39.20) × 12/112 = 88.20 exactly:
		// 341.82 × 12/112 = 36.6236 and 69.78 × 12/112 = 7.4764, the two larger remainders (the teas) round up:
		// 36.62, 7.48, 36.62, 7.48; payable 784.00 + 39.20 = 823.20.
		{"S64 堂食满300减30 第二轮", Input{Lines: []Line{{Key: "chicken", Amount: 33800}, {Key: "tea", Amount: 6900},
			{Key: "chicken2", Amount: 33800}, {Key: "tea2", Amount: 6900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, svc: 3920, tax: 8820, total: 82320,
				disc: []int64{1246, 254, 1246, 254}, svcs: []int64{1628, 332, 1628, 332}, taxs: []int64{3662, 748, 3662, 748}}},
		// S65 (review 5b80f72 B01-2): pickup, chicken 20% off when the goods reach 350.00. Chicken × 2 338.00 and a
		// water 30.00 = 368.00: 67.60 off the chicken, 270.40 + 30.00 = 300.40; service 13.52 + 1.50 = 15.02;
		// tax (300.40 + 10.00 + 15.02) × 12% = 39.0504 → 39.05 (the lines' own: 283.92 × 12% = 34.07 and
		// 31.50 × 12% = 3.78); payable 300.40 + 15.02 + 10.00 + 39.05 = 364.47.
		{"S65 鸡8折满350 下单", Input{Lines: two, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_percent", Stage: StageItem, PercentBP: 2000, Lines: []string{"chicken"}}}},
			want{goods: 6760, svc: 1502, tax: 3905, total: 36447, disc: []int64{6760, 0}, svcs: []int64{1352, 150}, taxs: []int64{3407, 378}}},
		// The customer drops the water: 338.00 is under 350.00, nothing off. Service 16.90,
		// tax (338.00 + 10.00 + 16.90) × 12% = 43.788 → 43.79 (the chicken's own 354.90 × 12% = 42.588 → 42.59): 408.69.
		{"S65 顾客退水后不到门槛", Input{Lines: []Line{{Key: "chicken", Amount: 33800}}, Fees: pickup},
			want{svc: 1690, tax: 4379, total: 40869, disc: []int64{0}, svcs: []int64{1690}, taxs: []int64{4259}}},
		// The store is out of water instead: the 20% stays. 270.40, service 13.52,
		// tax (270.40 + 10.00 + 13.52) × 12% = 35.2704 → 35.27 (the chicken's own 34.07): 329.19.
		{"S65 店铺原因退水，活动保留", Input{Lines: []Line{{Key: "chicken", Amount: 33800}}, Fees: pickup, Adjustments: []Adjustment{
			{Kind: "dish_percent", Stage: StageItem, PercentBP: 2000, Lines: []string{"chicken"}}}},
			want{goods: 6760, svc: 1352, tax: 3527, total: 32919, disc: []int64{6760}, svcs: []int64{1352}, taxs: []int64{3407}}},
		// S72: staff pickup, 220 + 30 for a large bowl + 2×40 kelp + 15 egg = 345;
		// add 10 packaging for a total of 355. The item note is free.
		{"S72 代客自取选规格与多份加料", Input{Lines: []Line{{Key: "noodles", Amount: 34500}}, Fees: Fees{Packaging: 1000}},
			want{total: 35500, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// S73: a table, tax 12% included, service 5%. 盐酥鸡 169.00 with basil × 3 (3 × 10.00) and garlic
		// 5.00 is 204.00 a portion, two portions 408.00; service 408.00 × 5% = 20.40; payable 428.40;
		// tax 428.40 × 12/112 = 45.90. One sent back (the guests' reason): 204.00, service 10.20,
		// payable 214.20, tax 214.20 × 12/112 = 22.95.
		{"S73 堂食加九层塔三份", Input{Lines: []Line{{Key: "chicken", Amount: 40800}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500}},
			want{svc: 2040, tax: 4590, total: 42840, disc: []int64{0}, svcs: []int64{2040}, taxs: []int64{4590}}},
		{"S73 退掉一份", Input{Lines: []Line{{Key: "chicken", Amount: 20400}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500}},
			want{svc: 1020, tax: 2295, total: 21420, disc: []int64{0}, svcs: []int64{1020}, taxs: []int64{2295}}},
		// S74: 338.00 − 33.80 for the dishes + 10.00 packaging + (49.00 − 49.00) delivery = 314.20.
		{"S74 代客外卖商品和配送费优惠分开", Input{Lines: []Line{{Key: "chicken", Amount: 33800}}, Fees: Fees{Packaging: 1000, Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "dish_percent", Stage: StageItem, PercentBP: 1000, Lines: []string{"chicken"}},
				{Kind: "promotion", Stage: StageDelivery, Amount: 4900}}},
			want{goods: 3380, ship: 4900, total: 31420, disc: []int64{3380}, svcs: []int64{0}, taxs: []int64{0}}},
		// S75 (review 21f1e0c B01-1, brian 2026-12-22): a table, tax 12% in the prices, service 5%, 满300减30.
		// Chicken × 2 338.00 and a tea 69.00 = 407.00: 30.00 shared 24.914 / 5.086 → 24.91 / 5.09 (the tea's
		// fraction is larger); 313.09 + 63.91 = 377.00; service 15.6545 / 3.1955 → 15.65 / 3.20 = 18.85;
		// payable 395.85; tax 395.85 × 12/112 = 42.4125 → 42.41 (35.22 + 7.19).
		{"S75 堂食满300减30 下单", Input{Lines: []Line{{Key: "chicken", Amount: 33800}, {Key: "tea", Amount: 6900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, svc: 1885, tax: 4241, total: 39585, disc: []int64{2491, 509}, svcs: []int64{1565, 320}, taxs: []int64{3522, 719}}},
		// The kitchen is out of one chicken (the store's fault): 238.00 keeps 30.00 × 238 ÷ 407 = 17.5429… →
		// 17.54, shared 12.4549 / 5.0851 → 12.45 / 5.09; 156.55 + 63.91 = 220.46; service 7.8275 / 3.1955 →
		// 7.83 / 3.19 = 11.02 (11.023); payable 231.48; tax 231.48 × 12/112 = 24.8014 → 24.80: 17.6121 /
		// 7.1893 → 17.61 / 7.19.
		{"S75 店铺原因退一份鸡，活动按比例留", Input{Lines: []Line{{Key: "chicken", Amount: 16900}, {Key: "tea", Amount: 6900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 1754}}},
			want{goods: 1754, svc: 1102, tax: 2480, total: 23148, disc: []int64{1245, 509}, svcs: []int64{783, 319}, taxs: []int64{1761, 719}}},
		// A water 30.00 added: 268.00 is under 300.00, and the 17.54 kept stays (the floor): shared 11.0606 /
		// 4.5159 / 1.9634 → 11.06 / 4.52 / 1.96; 157.94 + 64.48 + 28.04 = 250.46; service 7.897 / 3.224 /
		// 1.402 → 7.90 / 3.22 / 1.40 = 12.52 (12.523); payable 262.98; tax 262.98 × 12/112 = 28.1764 → 28.18:
		// 17.7686 / 7.2536 / 3.1543 → 17.77 / 7.25 / 3.16.
		{"S75 加一瓶水不到门槛，留下的不少", Input{
			Lines:       []Line{{Key: "chicken", Amount: 16900}, {Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 1754}}},
			want{goods: 1754, svc: 1252, tax: 2818, total: 26298,
				disc: []int64{1106, 452, 196}, svcs: []int64{790, 322, 140}, taxs: []int64{1777, 725, 316}}},
		// Another tea added: 337.00 reaches 300.00 again, 30.00 off: 15.0445 / 6.1424 / 2.6706 / 6.1424 →
		// 15.05 / 6.14 / 2.67 / 6.14; 153.95 + 62.86 + 27.33 + 62.86 = 307.00; service 7.6975 / 3.143 /
		// 1.3665 / 3.143 → 7.70 / 3.14 / 1.37 / 3.14 = 15.35; payable 322.35; tax 322.35 × 12/112 = 34.5375 →
		// 34.54: 17.3196 / 7.0714 / 3.075 / 7.0714 → 17.32 / 7.07 / 3.08 / 7.07.
		{"S75 再加一杯茶到门槛，重新满减30", Input{
			Lines:       []Line{{Key: "chicken", Amount: 16900}, {Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}, {Key: "tea2", Amount: 6900}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, svc: 1535, tax: 3454, total: 32235,
				disc: []int64{1505, 614, 267, 614}, svcs: []int64{770, 314, 137, 314}, taxs: []int64{1732, 707, 308, 707}}},
		// The guests send that tea back: 268.00, priced on what is left, nothing off: service 8.45 / 3.45 /
		// 1.50 = 13.40; payable 281.40; tax 281.40 × 12/112 = 30.15: 19.0125 / 7.7625 / 3.375 → 19.01 / 7.76 / 3.38.
		{"S75 顾客退掉那杯茶，不到门槛", Input{
			Lines: []Line{{Key: "chicken", Amount: 16900}, {Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500}},
			want{svc: 1340, tax: 3015, total: 28140, disc: []int64{0, 0, 0}, svcs: []int64{845, 345, 150}, taxs: []int64{1901, 776, 338}}},
		// S76 (review 21f1e0c B01-8): the same table rules, 满100减10 with one use in all. Water × 4 120.00 −
		// 10.00 = 110.00, service 5.50, payable 115.50, tax 115.50 × 12/112 = 12.375 → 12.38. The use is taken
		// by another table; a water added: 150.00, no promotion: service 6.00 + 1.50 = 7.50, payable 157.50,
		// tax 157.50 × 12/112 = 16.875 → 16.88: 13.50 / 3.375 → 13.50 / 3.38.
		{"S76 堂食满100减10 下单", Input{Lines: []Line{{Key: "water", Amount: 12000}},
			Fees:        Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 1000}}},
			want{goods: 1000, svc: 550, tax: 1238, total: 11550, disc: []int64{1000}, svcs: []int64{550}, taxs: []int64{1238}}},
		{"S76 名额被别桌用完后加单，没有满减", Input{Lines: []Line{{Key: "water", Amount: 12000}, {Key: "water2", Amount: 3000}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 500}},
			want{svc: 750, tax: 1688, total: 15750, disc: []int64{0, 0}, svcs: []int64{600, 150}, taxs: []int64{1350, 338}}},
		// HD-S1 to HD-S5 (docs/USER_GROUP_DESIGN.md §12): the orders of a group (拼单) are ordinary orders, priced
		// as any other (HD1); who owes what of them is TestPricingCheckGroupSplit.
		// HD-S1: A 150.00, B 180.00, C 90.00 = 420.00; 满300减30 shared 10.714 / 12.857 / 6.428 → 10.71 /
		// 12.85 / 6.42 = 29.98, the two cents to the larger fractions C and B: 10.71 / 12.86 / 6.43.
		// 420.00 − 30.00 + 49.00 = 439.00.
		{"HD-S1 拼单三个人，满300减30，配送费49", Input{
			Lines:       []Line{{Key: "a", Amount: 15000}, {Key: "b", Amount: 18000}, {Key: "c", Amount: 9000}},
			Fees:        Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}},
			want{goods: 3000, total: 43900, disc: []int64{1071, 1286, 643}, svcs: []int64{0, 0, 0}, taxs: []int64{0, 0, 0}}},
		// HD-S2: A 90.00 × 2 = 180.00, B 200.00 = 380.00; A's coupon 25.00 shared 11.842 / 13.157 → 11.84 /
		// 13.15, the cent to B's larger fraction: 11.84 / 13.16. 380.00 − 25.00 + 59.00 − 20.00 + 5.00 = 399.00.
		{"HD-S2 拼单两个人，无门槛券25，配送费59减20，包装费5", Input{
			Lines: []Line{{Key: "tea", Amount: 18000}, {Key: "chicken", Amount: 20000}},
			Fees:  Fees{Packaging: 500, Delivery: 5900},
			Adjustments: []Adjustment{{Kind: "store_free", Stage: StageOrder, Amount: 2500},
				{Kind: "store_delivery", Stage: StageDelivery, Amount: 2000}}},
			want{goods: 2500, ship: 2000, total: 39900, disc: []int64{1184, 1316}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// HD-S3: A 150.00, B 10.00, delivery 49.00, the platform's coupon 80.00, which is on no line:
		// 160.00 + 49.00 − 80.00 = 129.00.
		{"HD-S3 拼单两个人，平台券80比配送费49多", Input{
			Lines:       []Line{{Key: "a", Amount: 15000}, {Key: "b", Amount: 1000}},
			Fees:        Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 8000}}},
			want{platform: 8000, total: 12900, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// HD-S3b: A 150.00, B 180.00, delivery 49.00, the platform's coupon 30.00: 330.00 + 49.00 − 30.00 = 349.00.
		{"HD-S3b 拼单两个人，平台券30比配送费49少", Input{
			Lines:       []Line{{Key: "a", Amount: 15000}, {Key: "b", Amount: 18000}},
			Fees:        Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 3000}}},
			want{platform: 3000, total: 34900, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// HD-S5: prices include 12% tax, A 100.00, B 60.00, packaging 5.00, delivery 69.00: 160.00 + 5.00 +
		// 69.00 = 234.00. Tax 165.00 × 12/112 = 17.678 → 17.68, shared over 100.00 / 60.00 / 5.00: 10.715 /
		// 6.429 / 0.535 → 10.71 / 6.42 / 0.53 = 17.66, the two cents to B (.909) and the packaging (.576).
		{"HD-S5 拼单两个人，含税，包装费5，配送费69", Input{
			Lines: []Line{{Key: "a", Amount: 10000}, {Key: "b", Amount: 6000}},
			Fees:  Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 500, Delivery: 6900}},
			want{tax: 1768, total: 23400, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{1071, 643}}},
		// KF-S8 (评估 96a6f25 第 7 批, the reports read from the stable API): a store without tax, service
		// charge or packaging, tea 69.00, delivery 50.00. O1, delivered: 69.00 × 2 + 50.00 = 188.00.
		{"KF-S8 报表样例的外卖单：茶 69.00 × 2，配送费 50.00", Input{
			Lines: []Line{{Key: "tea", Amount: 13800}}, Fees: Fees{Delivery: 5000}},
			want{total: 18800, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// O2, turned down by the store: 69.00 + 50.00 = 119.00 (it counts in no total).
		{"KF-S8 报表样例被拒的外卖单：茶 69.00，配送费 50.00", Input{
			Lines: []Line{{Key: "tea", Amount: 6900}}, Fees: Fees{Delivery: 5000}},
			want{total: 11900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// O3, picked up: 69.00 × 2 = 138.00, of which the customer's balance pays 69.00.
		{"KF-S8 报表样例的自取单：茶 69.00 × 2", Input{
			Lines: []Line{{Key: "tea", Amount: 13800}}},
			want{total: 13800, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// BT-S1 (docs/PLATFORM_FEE_DESIGN.md §13.8, rule BT1): what the platform's coupon takes off an order
		// priced again without the dishes a refund gave back is what the platform still owes the merchant
		// for it. A store without tax, service charge or packaging, pickup. Order A: rice 120.00 + noodles
		// 130.00 × 2 = 380.00, the platform's coupon 50.00: 330.00 to pay.
		{"BT-S1 A 自取 380.00，平台券 50.00", Input{
			Lines:       []Line{{Key: "rice", Amount: 12000}, {Key: "noodle", Amount: 26000}},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{platform: 5000, total: 33000, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// the rice given back: 260.00 − 50.00 = 210.00; the coupon still takes its 50.00
		{"BT-S1 A 退掉饭，平台券照抵 50.00", Input{
			Lines:       []Line{{Key: "noodle", Amount: 26000}},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{platform: 5000, total: 21000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// Order B: tea 30.00 + cake 200.00 = 230.00, the platform's coupon 50.00: 180.00 to pay.
		{"BT-S1 B 自取 230.00，平台券 50.00", Input{
			Lines:       []Line{{Key: "tea", Amount: 3000}, {Key: "cake", Amount: 20000}},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{platform: 5000, total: 18000, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// the cake given back: the tea's 30.00 is all that is left for the coupon to take off (C10)
		{"BT-S1 B 退掉蛋糕只剩茶 30.00，平台券只抵 30.00", Input{
			Lines:       []Line{{Key: "tea", Amount: 3000}},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{platform: 3000, total: 0, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// docs/USER_LEVEL_DESIGN.md §8.2 (DJ35): a level coupon is a platform coupon that may ask for a
		// minimum spend. The minimum is judged once, at checkout; in the engine the coupon is the
		// platform's amount after tax, as S3's. DJ-S5: "满 200 减 20" on chicken 169.00 + tea 69.00,
		// pickup, tax on top: service 238.00 × 5% = 11.90; tax (238.00 + 10.00 + 11.90) × 12% =
		// 31.188 → 31.19; 291.09 − 20.00 = 271.09. The tax is shared by the largest remainder over
		// chicken 177.45, tea 72.45 (each with its service) and the packaging 10.00: 21.295 / 8.694 /
		// 1.200 → 21.29 + 8.69 + 1.20 = 31.18, the cent left to the chicken (.5 is the largest): 21.30.
		{"DJ-S5 等级券 满200减20：鸡 + 茶 238.00 自取", Input{Lines: []Line{{Key: "chicken", Amount: 16900}, {Key: "tea", Amount: 6900}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 2000}}},
			want{svc: 1190, tax: 3119, platform: 2000, total: 27109, disc: []int64{0, 0}, svcs: []int64{845, 345}, taxs: []int64{2130, 869}}},
		// The tea refunded: the order without it is chicken 169.00, service 8.45, tax (169.00 + 10.00 +
		// 8.45) × 12% = 22.494 → 22.49; 209.94 − 20.00 = 189.94: the refund is 271.09 − 189.94 = 81.15.
		{"DJ-S5 退掉茶以后的单", Input{Lines: []Line{{Key: "chicken", Amount: 16900}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 2000}}},
			want{svc: 845, tax: 2249, platform: 2000, total: 18994, disc: []int64{0}, svcs: []int64{845}, taxs: []int64{2129}}},
		// DJ-S6: "满 400 减 50" on 2 chicken 338.00 + tea 69.00 + water 30.00 = 437.00: service 21.85; tax
		// (437.00 + 10.00 + 21.85) × 12% = 56.262 → 56.26; 525.11 − 50.00 = 475.11.
		{"DJ-S6 等级券 满400减50：437.00 自取", Input{Lines: []Line{{Key: "chicken", Amount: 33800}, {Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}},
			Fees:        pickup,
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{svc: 2185, tax: 5626, platform: 5000, total: 47511, disc: []int64{0, 0, 0}, svcs: []int64{1690, 345, 150},
				taxs: []int64{4259, 869, 378}}},
		// The chicken returned (the customer's change of mind): tea + water 99.00, service 4.95, tax
		// (99.00 + 10.00 + 4.95) × 12% = 13.674 → 13.67; 127.62 − 50.00 = 77.62. The coupon stays whole.
		{"DJ-S6 顾客原因退掉鸡：不到门槛，券照旧", Input{Lines: []Line{{Key: "tea", Amount: 6900}, {Key: "water", Amount: 3000}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{svc: 495, tax: 1367, platform: 5000, total: 7762, disc: []int64{0, 0}, svcs: []int64{345, 150}, taxs: []int64{869, 378}}},
		// The tea too: water 30.00, service 1.50, tax (30.00 + 10.00 + 1.50) × 12% = 4.98; 46.48 is less
		// than the coupon, which takes 46.48 and no more: nothing to pay.
		{"DJ-S6 再退掉茶：券封顶到还剩的应付", Input{Lines: []Line{{Key: "water", Amount: 3000}}, Fees: pickup,
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: 5000}}},
			want{svc: 150, tax: 498, platform: 4648, total: 0, disc: []int64{0}, svcs: []int64{150}, taxs: []int64{378}}},
		// HZ-S1 (docs/MEETUP_DESIGN.md HZ64): the store's 满300减50 given at a meetup's check-in is any
		// coupon of the store's. 卤肉饭 150.00 × 2 = 300.00, the threshold reached; packaging 10.00,
		// delivery 49.00: 300.00 − 50.00 + 10.00 + 49.00 = 309.00, the 50.00 all on the one line.
		{"HZ-S1 活动签到领的满300减50，卤肉饭150×2，包装费10，配送费49", Input{
			Lines:       []Line{{Key: "rice", Amount: 30000}},
			Fees:        Fees{Packaging: 1000, Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "store_threshold", Stage: StageOrder, Amount: 5000}}},
			want{goods: 5000, total: 30900, disc: []int64{5000}, svcs: []int64{0}, taxs: []int64{0}}},
		// HZ-S2 (HZ65): a class's seat booked from a store's meetup is a service order at the class's
		// price, 800.00, with no offer: 800.00 (what pays it is the balance's, BALANCE_CHECK §4).
		{"HZ-S2 活动报名约到的课程名额 800", Input{
			Lines: []Line{{Key: "class", Amount: 80000}}},
			want{total: 80000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// SJ-S7 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ33): a run the weekly plan started is priced
		// as one started by hand: 卤肉饭 150.00 + 珍珠奶茶 90.00 = 240.00, the plan's fee each 15.00:
		// 255.00; the same cart outside the run, the area's 49.00: 289.00.
		{"SJ-S7 每周自动发的拼单，每人配送费 15", Input{
			Lines: []Line{{Key: "rice", Amount: 15000}, {Key: "tea", Amount: 9000}}, Fees: Fees{Delivery: 1500}},
			want{total: 25500, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		{"SJ-S7 同一购物车不在拼单里，区域配送费 49", Input{
			Lines: []Line{{Key: "rice", Amount: 15000}, {Key: "tea", Amount: 9000}}, Fees: Fees{Delivery: 4900}},
			want{total: 28900, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		// SJ-S8 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ35): an order of a run one came into by its
		// link, wherever it was passed on, is the run's: 卤肉饭 150.00 × 2 = 300.00, the run's fee each 20.00:
		// 320.00; the same cart outside the run, the area's 49.00: 349.00.
		{"SJ-S8 从拼单链接加入，每人配送费 20", Input{
			Lines: []Line{{Key: "rice", Amount: 30000}}, Fees: Fees{Delivery: 2000}},
			want{total: 32000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"SJ-S8 同一购物车不在拼单里，区域配送费 49", Input{
			Lines: []Line{{Key: "rice", Amount: 30000}}, Fees: Fees{Delivery: 4900}},
			want{total: 34900, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S19 (rules PS5, PS6, LQ5; review d70f746 B35+B41-5): 251.40 + 49.00 = 300.40 handed to a
		// courier, who pays as it leaves: in cash to ₱1 down 300.00, 0.40 rounded off. It was GCash
		// after all: no rounding, 300.40; called off, brought back or closed, 300.40 is due again.
		{"PS-S19 跑腿先交现金，凑掉 0.40", Input{
			Lines: []Line{{Key: "f", Amount: 25140}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "cash_round", Stage: StageCash, Amount: 40}}},
			want{cash: 40, total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S19 其实是 GCash 转的，不凑整", Input{
			Lines: []Line{{Key: "f", Amount: 25140}}, Fees: Fees{Delivery: 4900}},
			want{total: 30040, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S21 (rules PS5, PS13; docs/COURIER_PICKUP_DESIGN.md, brian 2026-12-31): a courier written
		// down while E is cooking moves no price: 251.00 + 49.00 = 300.00. B 207.00 added on before the
		// courier comes, no second delivery fee: 251 + 207 + 49 = 507.00, what it hands over then. H
		// 207.00 + 49.00 = 256.00 paid by GCash, booked first and handed over: the same 256.00.
		{"PS-S21 E 登记跑腿，还是 300", Input{
			Lines: []Line{{Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S21 E 跑腿来之前加 B，交出时收 507", Input{
			Lines: []Line{{Key: "f", Amount: 25100}, {Key: "b", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 50700, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		{"PS-S21 H GCash 付清先登记再交，256", Input{
			Lines: []Line{{Key: "b", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 25600, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S21 v0.2 (PS13, §14 Q10 A): what the store pays the courier at the counter is no part
		// of the order: E2, L, L2, M are F 251.00 + 49.00 = 300.00 whatever the courier kept of it;
		// H2 is B 207.00 + 49.00 = 256.00 with the store paying 80.00 besides.
		{"PS-S21 E2、L、L2、M 店付跑腿费，订单还是 300", Input{
			Lines: []Line{{Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S21 H2 GCash 付清、店付跑腿 80，订单还是 256", Input{
			Lines: []Line{{Key: "b", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 25600, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S21 v0.3 (PS13, brian 2027-01-01, review 1184f67 F17-8): a courier back with the order is
		// paid more than as it left (60.00, 90.00, 30.00): the order is F 251.00 + 49.00 = 300.00 still.
		{"PS-S21 N、P、Q、R 跑腿带回时店里再付，订单还是 300", Input{
			Lines: []Line{{Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// PS-S22 (rule PS1, docs/RIDER_VERIFY_DESIGN.md): giving an order to a rider, its ticket
		// checked or taken back moves it on the desk and no price: F 251.00 + 49.00 = 300.00 for E
		// and G, B 207.00 + 49.00 = 256.00 for H.
		{"PS-S22 E、G 派给骑手，还是 300", Input{
			Lines: []Line{{Key: "f", Amount: 25100}}, Fees: Fees{Delivery: 4900}},
			want{total: 30000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"PS-S22 H GCash 付清派给骑手，还是 256", Input{
			Lines: []Line{{Key: "b", Amount: 20700}}, Fees: Fees{Delivery: 4900}},
			want{total: 25600, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// SJ-S9 (rules SJ35, SJ45, SJ47, P6; review d70f746 B43-3): a run paid first, 15.00 of
		// delivery each. D 150.00 + 90.00 + 15.00 = 255.00; E 180.00 + 15.00 = 195.00, the 50.00 of
		// balance it takes moves no price; F and G 150.00 + 15.00 = 165.00 each.
		{"SJ-S9 D 必须先付款的拼单 255", Input{
			Lines: []Line{{Key: "rice", Amount: 15000}, {Key: "tea", Amount: 9000}}, Fees: Fees{Delivery: 1500}},
			want{total: 25500, disc: []int64{0, 0}, svcs: []int64{0, 0}, taxs: []int64{0, 0}}},
		{"SJ-S9 E 余额付 50，应付还是 195", Input{
			Lines: []Line{{Key: "noodles", Amount: 18000}}, Fees: Fees{Delivery: 1500}},
			want{total: 19500, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		{"SJ-S9 F、G 各 165", Input{
			Lines: []Line{{Key: "rice", Amount: 15000}}, Fees: Fees{Delivery: 1500}},
			want{total: 16500, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// S78 (rule G6; review d70f746 B09…B23-1): a class of 60 minutes at 500.00, done in a room
		// charged by the time: its own price and nothing of the room, moved or not.
		{"S78 台球课 60 分钟 500，不收场地的时间", Input{Lines: []Line{{Key: "class", Amount: 50000}}},
			want{total: 50000, disc: []int64{0}, svcs: []int64{0}, taxs: []int64{0}}},
		// S82 (docs/FOLLOW_DESIGN.md §23.7, GS77): the gift to a new follower is a store coupon. No
		// minimum 25.00, alone, on 338.00 / 30.00: 22.9620 / 2.0380 → 22.96 + 2.03, the cent to the
		// water (the larger fraction): 22.96 / 2.04; net 315.04 / 27.96 = 343.00. Service 17.15: 15.752 /
		// 1.398 → 15.75 + 1.39, the cent to the water: 15.75 / 1.40. Tax (343.00 + 10.00 + 17.15) × 12% =
		// 44.418 → 44.42; by 330.79 / 29.36 / 10.00: 39.6966 / 3.5234 / 1.2001 → 39.69 + 3.52 + 1.20, the
		// cent to the chicken: 39.70 / 3.52. 368 + 10 + 69 + 17.15 − 25 + 44.42 = 483.57.
		{"S82 外卖关注礼无门槛券25", Input{Lines: two, Fees: store, Adjustments: []Adjustment{
			{Kind: "store_free", Stage: StageOrder, Amount: 2500}}},
			want{goods: 2500, svc: 1715, tax: 4442, total: 48357,
				disc: []int64{2296, 204}, svcs: []int64{1575, 140}, taxs: []int64{3970, 352}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Price(c.in)
			if err != nil {
				t.Fatal(err)
			}
			if bad := Check(c.in, r); bad != nil {
				t.Fatal(strings.Join(bad, "\n"))
			}
			g := r.Totals
			got := want{goods: g.GoodsDiscount, staff: g.StaffDiscount, ship: g.DeliveryDiscount, svc: g.ServiceCharge,
				tax: g.Tax, platform: g.PlatformDiscount, round: g.RoundOff, cash: g.CashRound, total: g.Total}
			for _, l := range r.Lines {
				got.disc, got.svcs, got.taxs = append(got.disc, l.Discount), append(got.svcs, l.Service), append(got.taxs, l.Tax)
			}
			w := c.want
			if got.goods != w.goods || got.staff != w.staff || got.ship != w.ship || got.svc != w.svc || got.tax != w.tax ||
				got.platform != w.platform || got.round != w.round || got.cash != w.cash || got.total != w.total ||
				!slices.Equal(got.disc, w.disc) || !slices.Equal(got.svcs, w.svcs) || !slices.Equal(got.taxs, w.taxs) {
				t.Fatalf("\n got %+v\nwant %+v", got, w)
			}
		})
	}
}

// The samples of the third batch of services (PRICING_CHECK.md §4, BK5, BK6,
// G8) that are not the engine's: the commission bases of a paid order and
// what each use of a session card takes. Every number is worked out by hand.
func TestPricingCheckSamplesStaffAndCards(t *testing.T) {
	// S49 BK-S4: BK-S1's lines (nets 409.09 / 1,090.91, taxes 43.83 / 116.88, tax included)
	// set to 1,400.00 at checkout: 100.00 shared 27.2726 / 72.7273 → 27.27 + 72.72 = 99.99, the
	// colour's fraction is larger: 27.27 / 72.73. Bases 337.99 / 901.30 (= 1,400.00 − 160.71);
	// cut asked 30% → 101.397 → 101.40, colour by anyone 15% → 135.195 → 135.20 (half up).
	bases, shares := StaffBases([]int64{40909, 109091}, []int64{4383, 11688}, 10000, true)
	if !slices.Equal(shares, []int64{2727, 7273}) || !slices.Equal(bases, []int64{33799, 90130}) ||
		Commission(33799, 3000) != 10140 || Commission(90130, 1500) != 13520 {
		t.Fatalf("S49 BK-S4: bases %v shares %v, commission %d / %d", bases, shares, Commission(33799, 3000), Commission(90130, 1500))
	}
	// S50 G-S4: G-S1's lines (nets 988.24 / 235.29 / 376.47, taxes 105.88 / 25.21 / 40.34), no
	// round-off; the tip is not a line. Bases 882.36 / 210.08 / 336.13 (= 1,600.00 − 171.43);
	// Lily asked 30%: 264.708 → 264.71 and 63.024 → 63.02; Mei anyone 20%: 67.226 → 67.23.
	bases, shares = StaffBases([]int64{98824, 23529, 37647}, []int64{10588, 2521, 4034}, 0, true)
	if !slices.Equal(shares, []int64{0, 0, 0}) || !slices.Equal(bases, []int64{88236, 21008, 33613}) ||
		Commission(88236, 3000) != 26471 || Commission(21008, 3000) != 6302 || Commission(33613, 2000) != 6723 {
		t.Fatalf("S50 G-S4: bases %v", bases)
	}
	// GJ-S3 (docs/MERCHANT_FEATURES_DESIGN.md F16): the cut of 450.00, tax 48.21, nothing off:
	// base 450.00 − 48.21 = 401.79; asked 30%: 120.537 → 120.54. 业绩提成 turned off and on
	// again, the report says the same.
	bases, shares = StaffBases([]int64{45000}, []int64{4821}, 0, true)
	if !slices.Equal(shares, []int64{0}) || !slices.Equal(bases, []int64{40179}) || Commission(40179, 3000) != 12054 {
		t.Fatalf("GJ-S3: bases %v, commission %d", bases, Commission(40179, 3000))
	}
	// prices before tax: the tax is on top, the base is the net less its round-off share
	bases, _ = StaffBases([]int64{10000, 5000}, []int64{1200, 600}, 300, false)
	if !slices.Equal(bases, []int64{9800, 4900}) {
		t.Fatalf("tax on top: bases %v", bases)
	}
	// S46 BK-S3: 2,500.00 for 10 uses: 250.00 a use. S47: 1,000.00 for 3 uses: 333.333… up →
	// 333.34, then 666.66 ÷ 2 = 333.33, then the rest 333.33.
	if CardShare(250000, 10) != 25000 || CardShare(225000, 9) != 25000 || CardShare(100000, 3) != 33334 ||
		CardShare(66666, 2) != 33333 || CardShare(33333, 1) != 33333 {
		t.Fatalf("card shares %d %d %d %d %d", CardShare(250000, 10), CardShare(225000, 9), CardShare(100000, 3),
			CardShare(66666, 2), CardShare(33333, 1))
	}
	// S53: 4,000.00 for 10 uses: 400.00 a use. B-S20 (BALANCE_CHECK.md): 1,000.00 for 3 uses, a late
	// cancel takes 333.34 (as S47's first use), a miss 666.66 ÷ 2 = 333.33; the miss given back
	// leaves 666.66 for 2 uses again, and the class then takes 333.33.
	if CardShare(400000, 10) != 40000 || CardShare(100000, 3) != 33334 || CardShare(66666, 2) != 33333 {
		t.Fatalf("S53 / B-S20 card shares %d %d %d", CardShare(400000, 10), CardShare(100000, 3), CardShare(66666, 2))
	}
}

// randomInput is an order with every kind of adjustment the engine knows, in
// a random order, with odd amounts (0, more than there is, below 0).
func randomInput(rng *rand.Rand) Input {
	n := 1 + rng.Intn(7)
	in := Input{Fees: Fees{TaxRateBP: []int{0, 600, 700, 1000, 1200}[rng.Intn(5)], TaxInclusive: rng.Intn(2) == 0,
		ServiceChargeBP: []int{0, 500, 1000}[rng.Intn(3)], Packaging: int64(rng.Intn(3)) * 499,
		Delivery: int64(rng.Intn(3)) * 3450}}
	keys := []string{}
	for i := 0; i < n; i++ {
		k := string(rune('a' + i))
		keys = append(keys, k)
		amt := int64(rng.Intn(60000))
		if rng.Intn(10) == 0 {
			amt = 0
		}
		in.Lines = append(in.Lines, Line{Key: k, Amount: amt})
	}
	amt := func(top int) int64 {
		switch rng.Intn(8) {
		case 0:
			return 0
		case 1:
			return -int64(rng.Intn(100))
		case 2:
			return int64(rng.Intn(top)) * 50 // can be more than there is
		}
		return int64(rng.Intn(top))
	}
	pick := func() []string {
		var ks []string
		for _, k := range keys {
			if rng.Intn(2) == 0 {
				ks = append(ks, k)
			}
		}
		return ks
	}
	for k := rng.Intn(9); k > 0; k-- {
		var a Adjustment
		switch rng.Intn(11) {
		case 0:
			a = Adjustment{Kind: "dish_percent", Stage: StageItem, PercentBP: 1 + rng.Intn(10000), Lines: pick()}
		case 1:
			a = Adjustment{Kind: "dish_second", Stage: StageItem, Amount: amt(20000), Lines: pick()}
		case 2:
			a = Adjustment{Kind: "promotion", Stage: StageOrder, Amount: amt(30000)}
		case 3:
			a = Adjustment{Kind: "promotion", Stage: StageOrder, PercentBP: 1 + rng.Intn(5000), Cap: int64(rng.Intn(3)) * 2000}
		case 4:
			a = Adjustment{Kind: "store_free", Stage: StageOrder, Amount: amt(8000)}
		case 5:
			a = Adjustment{Kind: "store_free", Stage: StageOrder, Whole: true}
		case 6:
			a = Adjustment{Kind: "staff_percent", Stage: StageStaff, PercentBP: []int{0, 9000, 8500, 9999, 1}[rng.Intn(5)]}
		case 7:
			a = Adjustment{Kind: "store_delivery", Stage: StageDelivery, Amount: amt(5000), Whole: rng.Intn(4) == 0}
		case 8:
			a = Adjustment{Kind: "platform_free", Stage: StagePlatform, Amount: amt(5000)}
		case 9:
			a = Adjustment{Kind: "round_off", Stage: StageRound, Amount: int64(rng.Intn(100))}
		case 10:
			a = Adjustment{Kind: "set_total", Stage: StageRound, Amount: int64(rng.Intn(40000))}
		}
		in.Adjustments = append(in.Adjustments, a)
	}
	return in
}

// The rules of §2 hold for any order.
func TestPricingCheckRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(20261125))
	errs := 0
	for k := 0; k < 50000; k++ {
		in := randomInput(rng)
		r, err := Price(in)
		if err != nil {
			errs++
			continue // a round-off or amount to pay above the bill is refused, nothing is saved
		}
		if bad := Check(in, r); bad != nil {
			t.Fatalf("case %d %+v:\n%s", k, in, strings.Join(bad, "\n"))
		}
	}
	if errs > 25000 {
		t.Fatalf("%d of 50000 refused: the cases test too little", errs)
	}
}

// §3 the answers do not depend on how the order is written down.
func TestPricingCheckMetamorphic(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for k := 0; k < 20000; k++ {
		in := randomInput(rng)
		r, err := Price(in)
		if err != nil {
			continue
		}
		// M1 the lines in another order: the same totals
		sh := in
		sh.Lines = slices.Clone(in.Lines)
		rng.Shuffle(len(sh.Lines), func(i, j int) { sh.Lines[i], sh.Lines[j] = sh.Lines[j], sh.Lines[i] })
		if r2, err := Price(sh); err != nil || r2.Totals != r.Totals {
			t.Fatalf("case %d: lines reordered %+v\n%+v", k, r2.Totals, r.Totals)
		}
		// M2 an adjustment that takes nothing off changes nothing
		z := in
		z.Adjustments = append(slices.Clone(in.Adjustments), Adjustment{Kind: "promotion", Stage: StageOrder})
		if r2, err := Price(z); err != nil || r2.Totals != r.Totals {
			t.Fatalf("case %d: a 0 promotion changed %+v\n%+v", k, r2.Totals, r.Totals)
		}
		// M3 a bigger discount on the dishes never makes the bill bigger
		// (before a typed amount to pay, which fixes it)
		if !slices.ContainsFunc(in.Adjustments, func(a Adjustment) bool { return a.Stage == StageRound }) {
			more := in
			more.Adjustments = append(slices.Clone(in.Adjustments),
				Adjustment{Kind: "store_free", Stage: StageOrder, Amount: 1 + int64(rng.Intn(5000))})
			if r2, err := Price(more); err != nil || r2.Totals.Total > r.Totals.Total {
				t.Fatalf("case %d: more off, total %d > %d", k, r2.Totals.Total, r.Totals.Total)
			}
		}
		// M4 tax not included costs exactly the tax more than tax included
		// at the same rate on the same order, before the platform and round-offs
		ex, inc := in, in
		ex.Fees.TaxInclusive, inc.Fees.TaxInclusive = false, true
		ex.Adjustments = withoutStages(in.Adjustments, StagePlatform, StageRound)
		inc.Adjustments = ex.Adjustments
		re, err1 := Price(ex)
		ri, err2 := Price(inc)
		if err1 != nil || err2 != nil || re.Totals.Total-ri.Totals.Total != re.Totals.Tax {
			t.Fatalf("case %d: tax excluded %d, included %d, tax %d", k, re.Totals.Total, ri.Totals.Total, re.Totals.Tax)
		}
	}
}

func withoutStages(as []Adjustment, ss ...Stage) []Adjustment {
	out := []Adjustment{}
	for _, a := range as {
		if !slices.Contains(ss, a.Stage) {
			out = append(out, a)
		}
	}
	return out
}

// Check itself catches a wrong price: each of these is a price made wrong by
// hand and must be reported.
func TestPricingCheckCatches(t *testing.T) {
	in := Input{Lines: []Line{{Key: "a", Amount: 33800}, {Key: "b", Amount: 3000}},
		Fees: Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000, Delivery: 6900},
		Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 10000},
			{Kind: "staff_percent", Stage: StageStaff, PercentBP: 9000}}}
	good, err := Price(in)
	if err != nil || Check(in, good) != nil {
		t.Fatal(err, Check(in, good))
	}
	breaks := map[string]func(r *Result){
		"total off by one":           func(r *Result) { r.Totals.Total++ },
		"tax off by one":             func(r *Result) { r.Totals.Tax++ },
		"share moved between lines":  func(r *Result) { r.Applied[0].PerLine["a"]--; r.Applied[0].PerLine["b"]++ },
		"line discount not shared":   func(r *Result) { r.Lines[1].Discount++; r.Lines[1].Net-- },
		"service not shared whole":   func(r *Result) { r.Lines[0].Service-- },
		"promotion took more":        func(r *Result) { r.Applied[0].Off++; r.Applied[0].PerLine["a"]++ },
		"staff percent on the total": func(r *Result) { r.Applied[1].Off += 100 },
	}
	for name, br := range breaks {
		r, _ := Price(in)
		br(&r)
		if Check(in, r) == nil {
			t.Errorf("%s: not caught", name)
		}
	}

	// C10 (review 58fcf7d J22): two platform coupons and a round-off. Moving
	// money between them keeps every total, so only the rule of each one
	// catches it. Pickup tea 92.34 by hand: 69.00 + service 3.45 + packaging
	// 10.00 + tax 82.45 × 12% = 9.89 → 92.34; coupons 10.00 and 5.00 leave
	// 77.34, a round-off of 0.34 leaves 77.00.
	tea := Input{Lines: []Line{{Key: "tea", Amount: 6900}},
		Fees: Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000},
		Adjustments: []Adjustment{{Kind: "platform_free", Stage: StagePlatform, Amount: 1000},
			{Kind: "platform_free", Stage: StagePlatform, Amount: 500},
			{Kind: "round_off", Stage: StageRound, Amount: 34}}}
	r, err := Price(tea)
	if err != nil || Check(tea, r) != nil || r.Totals.Total != 7700 || r.Applied[0].Off != 1000 || r.Applied[1].Off != 500 || r.Applied[2].Off != 34 {
		t.Fatal(err, Check(tea, r), r.Totals, r.Applied)
	}
	for name, br := range map[string]func(r *Result){
		"platform coupons swapped": func(r *Result) { r.Applied[0].Off, r.Applied[1].Off = 500, 1000 },
		"round-off moved to platform": func(r *Result) {
			r.Applied[1].Off += 34
			r.Applied[2].Off -= 34
			r.Totals.PlatformDiscount += 34
			r.Totals.RoundOff -= 34
		},
		"platform coupon over its sum": func(r *Result) { r.Applied[0].Off += 10; r.Applied[1].Off -= 10 },
	} {
		r, _ := Price(tea)
		br(&r)
		if Check(tea, r) == nil {
			t.Errorf("%s: not caught", name)
		}
	}
	// set_total: typed 80.00 of 77.34 left after the coupons takes 77.34 − 80.00 < 0: refused by the engine;
	// typed 70.00 takes 7.34
	set := Input{Lines: tea.Lines, Fees: tea.Fees, Adjustments: []Adjustment{{Kind: "platform_free", Stage: StagePlatform, Amount: 1500},
		{Kind: "set_total", Stage: StageRound, Amount: 7000}}}
	if r, err := Price(set); err != nil || Check(set, r) != nil || r.Applied[1].Off != 734 || r.Totals.Total != 7000 {
		t.Fatal(err, Check(set, r), r.Applied)
	}

	// C4 on a big order in dong (J22): 40,000,000 đ and 10,000,000 đ with
	// 45,000,000 đ off. The shares by hand: 45,000,000 × 4/5 = 36,000,000 đ
	// and 9,000,000 đ; share × base is past int64, and is no false alarm.
	big := Input{Lines: []Line{{Key: "a", Amount: 4_000_000_000}, {Key: "b", Amount: 1_000_000_000}},
		Adjustments: []Adjustment{{Kind: "store_free", Stage: StageOrder, Amount: 4_500_000_000}}}
	r, err = Price(big)
	if err != nil || Check(big, r) != nil || r.Applied[0].PerLine["a"] != 3_600_000_000 || r.Applied[0].PerLine["b"] != 900_000_000 {
		t.Fatal(err, Check(big, r), r.Applied)
	}
	r.Applied[0].PerLine["a"] -= 100
	r.Applied[0].PerLine["b"] += 100
	r.Lines[0].Discount -= 100
	r.Lines[0].Net += 100
	r.Lines[1].Discount += 100
	r.Lines[1].Net -= 100
	if Check(big, r) == nil {
		t.Error("a share 1.00 off on a big order: not caught")
	}
}

// W-S1, W-S2 (docs/PRICING_CHECK.md §4): the cash share of a refund from an
// order paid partly from a store balance is rounded down, worked out by hand.
// The whole split (running total, what was refunded before) is
// TestRefundSplitSamples in internal/app.
func TestMulDivFloorSamples(t *testing.T) {
	for _, c := range []struct{ a, b, d, want int64 }{
		{6000, 10000, 15000, 4000},   // W-S1: 60.00 × 100/150 = 40.00
		{9999, 24900, 29900, 8326},   // W-S2: 8326.93 → 8326
		{29900, 24900, 29900, 24900}, // W-S2, all of it: exactly the cash paid
		{1, 2, 3, 0},                 // 0.67 → 0
	} {
		if got := MulDivFloor(c.a, c.b, c.d); got != c.want {
			t.Errorf("MulDivFloor(%d, %d, %d) = %d, want %d", c.a, c.b, c.d, got, c.want)
		}
	}
}

// TestPricingCheckSamplesTimed is G-S3's blocks (rule G6, PRICING_CHECK.md
// §4 S51) and the rule's edges, worked out by hand. Peak hours are the
// sample hall's: weekdays 18:00 to 02:00 the next morning, weekends all day.
func TestPricingCheckSamplesTimed(t *testing.T) {
	manila := time.FixedZone("PHT", 8*3600)
	at := func(day, hour, min, sec int) time.Time { return time.Date(2026, 12, day, hour, min, sec, 0, manila) }
	peak := func(t time.Time) bool {
		m := t.Hour()*60 + t.Minute()
		day, prev := t.Weekday(), (t.Weekday()+6)%7
		weekday := func(d time.Weekday) bool { return d >= time.Monday && d <= time.Friday }
		return day == time.Saturday || day == time.Sunday || (weekday(day) && m >= 18*60) || (weekday(prev) && m < 2*60)
	}
	table := BlockPlan{BlockMin: 30, Price: 9000, PeakPrice: 12000, GraceMin: 5, MinBlocks: 1, Peak: peak}
	type blk struct {
		hh, mm int
		peak   bool
		price  int64
	}
	check := func(name string, from, to time.Time, p BlockPlan, wantMin int, want []blk, groups []BlockGroup) {
		t.Helper()
		min, got := SplitBlocks(from, to, p)
		ok := min == wantMin && len(got) == len(want)
		for i := 0; ok && i < len(got); i++ {
			w := want[i]
			ok = got[i].Start.Hour() == w.hh && got[i].Start.Minute() == w.mm && got[i].Peak == w.peak && got[i].Price == w.price
		}
		if g := GroupBlocks(got); !ok || !slices.Equal(g, groups) {
			t.Fatalf("%s: %d minutes, blocks %+v, groups %+v", name, min, got, g)
		}
	}
	// 2026-12-03 is a Thursday. 17:20 to 19:04:59 is 104 minutes (seconds dropped): blocks start
	// 17:20, 17:50 (standard), 18:20 (peak), 18:50 (peak, 14 minutes used > 5 of grace).
	check("S51 G-S3 17:20–19:04", at(3, 17, 20, 0), at(3, 19, 4, 59), table, 104,
		[]blk{{17, 20, false, 9000}, {17, 50, false, 9000}, {18, 20, true, 12000}, {18, 50, true, 12000}},
		[]BlockGroup{{Peak: false, Price: 9000, Count: 2}, {Peak: true, Price: 12000, Count: 2}})
	// 18:54: 94 minutes, the fourth block's 4 minutes are within the grace.
	check("S51 G-S3 17:20–18:54", at(3, 17, 20, 0), at(3, 18, 54, 0), table, 94,
		[]blk{{17, 20, false, 9000}, {17, 50, false, 9000}, {18, 20, true, 12000}},
		[]BlockGroup{{Peak: false, Price: 9000, Count: 2}, {Peak: true, Price: 12000, Count: 1}})
	// A block costs what it costs when it starts: 17:59 to 18:30 is 31 minutes, the block from
	// 17:59 is standard though most of it is peak, and the 1 minute after it is within the grace.
	check("starts before peak", at(3, 17, 59, 0), at(3, 18, 30, 0), table, 31,
		[]blk{{17, 59, false, 9000}}, []BlockGroup{{Peak: false, Price: 9000, Count: 1}})
	// Opened by mistake: 4 minutes, within the grace, nothing; 0 minutes, nothing.
	check("within the grace", at(3, 15, 0, 0), at(3, 15, 4, 59), table, 4, nil, []BlockGroup{})
	check("no time", at(3, 15, 0, 0), at(3, 15, 0, 0), table, 0, nil, []BlockGroup{})
	// The small karaoke room: hour blocks, 400.00 / peak 550.00, 10 minutes of grace. Thursday 01:00
	// to 03:30 is 150 minutes: 01:00 is still Wednesday's peak (to 02:00), 02:00 and 03:00 are not;
	// the last block's 30 minutes are more than the grace.
	room := BlockPlan{BlockMin: 60, Price: 40000, PeakPrice: 55000, GraceMin: 10, MinBlocks: 1, Peak: peak}
	check("past midnight", at(3, 1, 0, 0), at(3, 3, 30, 0), room, 150,
		[]blk{{1, 0, true, 55000}, {2, 0, false, 40000}, {3, 0, false, 40000}},
		[]BlockGroup{{Peak: true, Price: 55000, Count: 1}, {Peak: false, Price: 40000, Count: 2}})
	// Saturday is peak all day: 10:00 to 11:15 is 75 minutes, 15 > 10 → two peak blocks.
	check("weekend", at(5, 10, 0, 0), at(5, 11, 15, 0), room, 75,
		[]blk{{10, 0, true, 55000}, {11, 0, true, 55000}}, []BlockGroup{{Peak: true, Price: 55000, Count: 2}})
	// The big room charges at least 2 blocks: 15:00 to 15:40 is 40 minutes, one block used, the
	// second goes on after it, at 16:00, standard: 2 × 700.00.
	big := BlockPlan{BlockMin: 60, Price: 70000, PeakPrice: 90000, GraceMin: 10, MinBlocks: 2, Peak: peak}
	check("at least 2 blocks", at(3, 15, 0, 0), at(3, 15, 40, 0), big, 40,
		[]blk{{15, 0, false, 70000}, {16, 0, false, 70000}}, []BlockGroup{{Peak: false, Price: 70000, Count: 2}})
	// … and the extra block takes its own moment's price: 17:30 to 17:50 → 17:30 standard, 18:30 peak.
	check("extra block at peak", at(3, 17, 30, 0), at(3, 17, 50, 0), big, 20,
		[]blk{{17, 30, false, 70000}, {18, 30, true, 90000}},
		[]BlockGroup{{Peak: false, Price: 70000, Count: 1}, {Peak: true, Price: 90000, Count: 1}})
	// The grace is given once a visit, on its first stretch: a stretch that goes on after a pause
	// or on the table moved to is cut with no grace (review 5b80f72 B14-9). 34 minutes, a pause and
	// 34 more: 14:00–14:34 is one block (4 ≤ 5 of grace), 15:00–15:34 goes on with no grace: 15:00
	// and 15:30 (4 > 0) → two; three blocks, the same as 68 minutes at a stretch (14:00–15:08: 14:00,
	// 14:30, 15:00 with 8 > 5).
	on := BlockPlan{BlockMin: 30, Price: 9000, PeakPrice: 12000, GraceMin: 0, MinBlocks: 1, Peak: peak}
	check("first stretch 34 minutes", at(3, 14, 0, 0), at(3, 14, 34, 0), table, 34,
		[]blk{{14, 0, false, 9000}}, []BlockGroup{{Peak: false, Price: 9000, Count: 1}})
	check("going on 34 minutes", at(3, 15, 0, 0), at(3, 15, 34, 0), on, 34,
		[]blk{{15, 0, false, 9000}, {15, 30, false, 9000}}, []BlockGroup{{Peak: false, Price: 9000, Count: 2}})
	check("68 minutes at a stretch", at(3, 14, 0, 0), at(3, 15, 8, 0), table, 68,
		[]blk{{14, 0, false, 9000}, {14, 30, false, 9000}, {15, 0, false, 9000}}, []BlockGroup{{Peak: false, Price: 9000, Count: 3}})
	// Going on for 5 minutes is a block (pausing every 5 minutes is not free); for no time, nothing.
	check("going on 5 minutes", at(3, 15, 0, 0), at(3, 15, 5, 0), on, 5,
		[]blk{{15, 0, false, 9000}}, []BlockGroup{{Peak: false, Price: 9000, Count: 1}})
	check("going on, no time", at(3, 15, 0, 0), at(3, 15, 0, 30), on, 0, nil, []BlockGroup{})
}

// LS-S1 (docs/PRICING_CHECK.md §4, rule LS1): a head office good at ₱380.00;
// the airport plan +15% rounded up to ₱5, the Cebu plan −5% up to ₱5, BGC no
// plan; the stores may change the price ±10% of their plan price. All hand-worked.
func TestPricingCheckSamplesChain(t *testing.T) {
	// 380.00 × 1.15 = 437.00 → ₱440.00; 380.00 × 0.95 = 361.00 → ₱365.00; BGC ₱380.00
	if PlanPrice(38000, 1500, 500, nil) != 44000 || PlanPrice(38000, -500, 500, nil) != 36500 || PlanPrice(38000, 0, 1, nil) != 38000 {
		t.Fatalf("plan prices: %d %d %d, hand-worked 44000 36500 38000",
			PlanPrice(38000, 1500, 500, nil), PlanPrice(38000, -500, 500, nil), PlanPrice(38000, 0, 1, nil))
	}
	// a price written for the good in the plan is taken as it is
	if fixed := int64(41000); PlanPrice(38000, 1500, 500, &fixed) != 41000 {
		t.Fatal("a written price")
	}
	// T3 ±10% of 440.00: 396.00 to 484.00, so 470.00 may stand and 490.00 not
	if low, high := PriceRange(44000, 1000); low != 39600 || high != 48400 {
		t.Fatalf("T3 range %d–%d, hand-worked 39600–48400", low, high)
	}
	if !LocalPriceOK("range", 44000, 1000, 47000) || LocalPriceOK("range", 44000, 1000, 49000) {
		t.Fatal("T3 470.00 allowed, 490.00 not")
	}
	// Cebu ±10% of 365.00: 328.50 to 401.50, so 320.00 may not
	if low, high := PriceRange(36500, 1000); low != 32850 || high != 40150 {
		t.Fatalf("Cebu range %d–%d, hand-worked 32850–40150", low, high)
	}
	if LocalPriceOK("range", 36500, 1000, 32000) || !LocalPriceOK("range", 36500, 1000, 32850) {
		t.Fatal("Cebu 320.00 not allowed, 328.50 is")
	}
	// the head office's price becomes 400.00: BGC 400.00; Cebu 400.00 × 0.95 = 380.00 (a
	// multiple of 5 already); T3 400.00 × 1.15 = 460.00, range 414.00 to 506.00, 470.00 stays
	if PlanPrice(40000, 0, 1, nil) != 40000 || PlanPrice(40000, -500, 500, nil) != 38000 || PlanPrice(40000, 1500, 500, nil) != 46000 {
		t.Fatal("plan prices after the change")
	}
	if low, high := PriceRange(46000, 1000); low != 41400 || high != 50600 || !LocalPriceOK("range", 46000, 1000, 47000) {
		t.Fatalf("T3 new range %d–%d, hand-worked 41400–50600", low, high)
	}
	// locked allows no price of the store's own; free any
	if LocalPriceOK("locked", 44000, 0, 44000) || !LocalPriceOK("free", 44000, 0, 1) {
		t.Fatal("locked and free")
	}
	// rounding to the cent: 99.99 × 1.07 = 106.9893 → 106.99 (round_to 1 is one cent)
	if PlanPrice(9999, 700, 1, nil) != 10699 {
		t.Fatalf("106.9893 rounds up to 106.99: %d", PlanPrice(9999, 700, 1, nil))
	}

	// LS-S1a (scheduled hand-down and going back): the draft written after the
	// time was set, 420.00 × 1.15 = 483.00 → 485.00, is what T3 would sell at
	// had it gone down; the hand-down set at 400.00 gives 460.00, and T3's own
	// 470.00 is within 414.00–506.00 so it stays
	if PlanPrice(42000, 1500, 500, nil) != 48500 {
		t.Fatalf("the draft: %d, hand-worked 48500", PlanPrice(42000, 1500, 500, nil))
	}
	// going back to 380.00: the plan price 440.00 again, range 396.00–484.00,
	// 470.00 still within it, so T3 keeps it
	if PlanPrice(38000, 1500, 500, nil) != 44000 || !LocalPriceOK("range", 44000, 1000, 47000) {
		t.Fatal("going back keeps T3's own price")
	}

	// LS-S1b (the head office's option templates, rule LS9): 珍珠奶茶 120.00 at T3 is
	// 120.00 × 1.15 = 138.00 → 140.00, 红茶 80.00 × 1.15 = 92.00 → 95.00; the choices keep
	// the head office's prices (a plan does not touch them): 大杯 +6.00 (the good's own),
	// 珍珠 +10.00, 芝士奶盖 +15.00
	if PlanPrice(12000, 1500, 500, nil) != 14000 || PlanPrice(8000, 1500, 500, nil) != 9500 {
		t.Fatal("珍珠奶茶 140.00, 红茶 95.00")
	}
	// T3's own prices within ±10% of the head office's: 珍珠 10.00 → 9.00–11.00, 9.50 may
	// stand; 芝士奶盖 15.00 → 13.50–16.50, 17.00 may not, 16.00 may
	if low, high := PriceRange(1000, 1000); low != 900 || high != 1100 || !LocalPriceOK("range", 1000, 1000, 950) {
		t.Fatalf("珍珠 range %d–%d, hand-worked 900–1100", low, high)
	}
	if low, high := PriceRange(1500, 1000); low != 1350 || high != 1650 || LocalPriceOK("range", 1500, 1000, 1700) ||
		!LocalPriceOK("range", 1500, 1000, 1600) {
		t.Fatalf("芝士奶盖 range %d–%d, hand-worked 1350–1650", low, high)
	}
	// two 珍珠奶茶 大杯 + 珍珠 + 芝士奶盖 and a 红茶 + 珍珠: (140.00 + 6.00 + 9.50 + 16.00) × 2
	// = 343.00, 95.00 + 10.00 = 105.00, 448.00 in all
	if (14000+600+950+1600)*2 != 34300 || 34300+9500+1000 != 44800 {
		t.Fatal("448.00")
	}
	// 珍珠 becomes 12.00 → 10.80–13.20: T3's 9.50 goes back to 12.00; 芝士奶盖 16.00 stays
	if low, high := PriceRange(1200, 1000); low != 1080 || high != 1320 || LocalPriceOK("range", 1200, 1000, 950) {
		t.Fatalf("珍珠 new range %d–%d, hand-worked 1080–1320", low, high)
	}
	if 14000+600+1200+1600 != 17400 {
		t.Fatal("174.00")
	}
	// locked: no price of the store's own for a choice
	if LocalPriceOK("locked", 1200, 0, 1250) {
		t.Fatal("locked")
	}

	// LS-S1c (what the head office's goods take from stock, LS10): no plan at T3 or BGC, so
	// 珍珠奶茶 is the head office's 120.00 and 红茶 80.00; 大杯 +5.00, 珍珠 +10.00. Stock does not
	// touch the money (KC7): 珍珠奶茶 大杯 + 珍珠 135.00 and 红茶 + 珍珠 90.00 are 225.00; a 大杯
	// after the recipe changed 125.00; a 中杯 at BGC under its own 仅剩 5 份 120.00; two 瓶装水 60.00
	if PlanPrice(12000, 0, 1, nil) != 12000 || PlanPrice(8000, 0, 1, nil) != 8000 {
		t.Fatal("no plan: the head office's prices")
	}
	if 12000+500+1000 != 13500 || 13500+8000+1000 != 22500 || 12000+500 != 12500 || 3000*2 != 6000 {
		t.Fatal("225.00, 125.00, 60.00")
	}
	// what T3's order takes at its averages (tea 0.80 / g, milk 0.095 / ml, a 大杯 cup 3.20, a 中杯
	// 2.80, a lid 0.90, pearls 0.12 / g): 珍珠奶茶 10 g 8.00 + 120 ml 11.40 + 3.20 + 0.90 + its own
	// 50 g 6.00 = 29.50; 红茶 5 g 4.00 + 2.80 + 0.90 + the template's 40 g 4.80 = 12.50; the 大杯
	// at 130 ml: 8.00 + 12.35 + 3.20 + 0.90 = 24.45
	if 800+1140+320+90+600 != 2950 || 400+280+90+480 != 1250 || 800+1235+320+90 != 2445 {
		t.Fatal("29.50, 12.50, 24.45")
	}
	// LS-S1d (the head office's goods by Excel, LS11): the sheet writes the head office's price and
	// nothing else; the stores' prices are LS1's. T3 (+15%, up to 5.00): 小炒黄牛肉 380.00 × 1.15 =
	// 437.00 → 440.00, 酸梅汤 80.00 × 1.15 = 92.00 → 95.00; Second (−5%, up to 5.00): 380.00 × 0.95 =
	// 361.00 → 365.00, 80.00 × 0.95 = 76.00 → 80.00; 米饭 not in price plans 25.00 at both
	if PlanPrice(38000, 1500, 500, nil) != 44000 || PlanPrice(8000, 1500, 500, nil) != 9500 ||
		PlanPrice(38000, -500, 500, nil) != 36500 || PlanPrice(8000, -500, 500, nil) != 8000 {
		t.Fatal("440.00, 95.00, 365.00, 80.00")
	}
	// T3's own 470.00 is within 440.00 ± 10% (396.00–484.00); an order of a 小炒黄牛肉 and two
	// 米饭 is 440.00 + 50.00 = 490.00
	if lo, hi := PriceRange(44000, 1000); lo != 39600 || hi != 48400 || !LocalPriceOK("range", 44000, 1000, 47000) || 44000+2*2500 != 49000 {
		t.Fatal("396.00–484.00, 490.00")
	}
	// the sheet again with 400.00: T3 400.00 × 1.15 = 460.00, its 470.00 within 414.00–506.00 stays;
	// Second 400.00 × 0.95 = 380.00
	if PlanPrice(40000, 1500, 500, nil) != 46000 || PlanPrice(40000, -500, 500, nil) != 38000 {
		t.Fatal("460.00, 380.00")
	}
	if lo, hi := PriceRange(46000, 1000); lo != 41400 || hi != 50600 || !LocalPriceOK("range", 46000, 1000, 47000) {
		t.Fatal("414.00–506.00")
	}
	// LS-S1e (the head office's goods from a picture, LS12): the picture writes the head office's
	// price only. 牛肉面 小份 180 / 大份 240: the good 180.00, 大份 +60.00. T3 (+15%, up to 5.00):
	// 180.00 × 1.15 = 207.00 → 210.00, 柠檬茶 60.00 × 1.15 = 69.00 → 70.00, 酸梅汤 90.00 × 1.15 =
	// 103.50 → 105.00; Second (−5%): 171.00 → 175.00, 57.00 → 60.00, 85.50 → 90.00
	if PlanPrice(18000, 1500, 500, nil) != 21000 || PlanPrice(6000, 1500, 500, nil) != 7000 || PlanPrice(9000, 1500, 500, nil) != 10500 ||
		PlanPrice(18000, -500, 500, nil) != 17500 || PlanPrice(6000, -500, 500, nil) != 6000 || PlanPrice(9000, -500, 500, nil) != 9000 {
		t.Fatal("210.00, 70.00, 105.00; 175.00, 60.00, 90.00")
	}
	// the size's extra is not moved by the plan (LS9): a 大份 牛肉面 and two 柠檬茶 at T3 are
	// (210.00 + 60.00) + 2 × 70.00 = 410.00; taken back, 酸梅汤 80.00 handed down again is 95.00
	// at T3 (92.00 → 95.00) and 80.00 at Second (76.00 → 80.00)
	if 21000+6000+2*7000 != 41000 || PlanPrice(8000, 1500, 500, nil) != 9500 || PlanPrice(8000, -500, 500, nil) != 8000 {
		t.Fatal("410.00, 95.00, 80.00")
	}

	// LS-S1f (the head office's brand menu, LS13): 好吃党's brand prices go through the plan the
	// store's copy of the good was handed down with, never a price the plan writes for the good.
	// 小炒黄牛肉 380.00 / brand 招牌黄牛肉 350.00, 米饭 3.00 (no plan) / brand 2.00, 柠檬茶 42.00 no
	// brand price. Makati (no plan): 350.00, 2.00, 42.00. T3 (+15%, up to 5.00): the store
	// 380.00 × 1.15 = 437.00 → 440.00, 42.00 × 1.15 = 48.30 → 50.00 (its own 52.00, within
	// 45.00–55.00); the brand 350.00 × 1.15 = 402.50 → 405.00, 米饭 2.00, 柠檬茶 the store's 52.00
	if PlanPrice(38000, 1500, 500, nil) != 44000 || PlanPrice(4200, 1500, 500, nil) != 5000 ||
		PlanPrice(35000, 1500, 500, nil) != 40500 || PlanPrice(35000, 0, 1, nil) != 35000 || PlanPrice(200, 0, 1, nil) != 200 {
		t.Fatal("440.00, 50.00; 405.00, 350.00, 2.00")
	}
	if lo, hi := PriceRange(5000, 1000); lo != 4500 || hi != 5500 || !LocalPriceOK("range", 5000, 1000, 5200) {
		t.Fatalf("T3's 柠檬茶 own price range %d–%d, hand-worked 45.00–55.00", lo, hi)
	}
	// T3 好吃党: 2 × 405.00 + 2.00 + 52.00 = 864.00; the same cart at T3 itself 2 × 440.00 + 3.00 + 52.00 = 935.00
	if 2*40500+200+5200 != 86400 || 2*44000+300+5200 != 93500 {
		t.Fatal("864.00, 935.00")
	}
	// the brand price 360.00 handed down: Makati 360.00, T3 360.00 × 1.15 = 414.00 → 415.00
	if PlanPrice(36000, 0, 1, nil) != 36000 || PlanPrice(36000, 1500, 500, nil) != 41500 {
		t.Fatal("360.00, 415.00")
	}
	// the airport plan +20%, only 柠檬茶 handed down: its plan 42.00 × 1.2 = 50.40 → 55.00, own
	// 52.00 within 49.50–60.50 stays; 招牌黄牛肉 still 415.00 (its copy still at +15%). Then 小炒黄牛肉
	// handed down: the store 380.00 × 1.2 = 456.00 → 460.00, the brand 360.00 × 1.2 = 432.00 → 435.00;
	// 1 × 招牌黄牛肉 + 1 × 柠檬茶 at T3 好吃党 = 435.00 + 52.00 = 487.00
	if lo, hi := PriceRange(PlanPrice(4200, 2000, 500, nil), 1000); PlanPrice(4200, 2000, 500, nil) != 5500 || lo != 4950 || hi != 6050 ||
		PlanPrice(38000, 2000, 500, nil) != 46000 || PlanPrice(36000, 2000, 500, nil) != 43500 || 43500+5200 != 48700 {
		t.Fatal("55.00 (49.50–60.50), 460.00, 435.00, 487.00")
	}

	// LS6 (the sales report, second batch ⑥): a good's sales are its lines before tax (BK5),
	// added up store by store. T's table, tax 12% inside: 2 × 酸梅汤 160.00 + water 30.00 =
	// 190.00, tax 190.00 × 12/112 = 20.357 → 20.36, shared 17.145 / 3.215 → 17.14 + 3.21 short
	// a cent, 酸梅汤's fraction bigger → 17.15 / 3.21; bases 142.85 and 26.79. T's pickup 80.00:
	// tax 8.571 → 8.57, base 71.43. S has no tax: 80.00 + 160.00 + 80.00. 酸梅汤 together
	// 142.85 + 71.43 + 320.00 = 534.28; the pickups 71.43 + 160.00 = 231.43
	if tax := MulDivRound(19000, 1200, 11200); tax != 2036 {
		t.Fatalf("T's table's tax %d, hand-worked 20.36", tax)
	}
	shares := Share(2036, []int64{16000, 3000}, []bool{true, true})
	bases, _ := StaffBases([]int64{16000, 3000}, shares, 0, true)
	pick, _ := StaffBases([]int64{8000}, []int64{MulDivRound(8000, 1200, 11200)}, 0, true)
	if shares[0] != 1715 || shares[1] != 321 || bases[0] != 14285 || bases[1] != 2679 || pick[0] != 7143 ||
		bases[0]+pick[0]+8000+16000+8000 != 53428 || pick[0]+16000 != 23143 {
		t.Fatalf("shares %v, bases %v, pickup %v; hand-worked 17.15 / 3.21, 142.85 / 26.79, 71.43", shares, bases, pick)
	}

	// LS6 narrowed to a head office brand (third batch ③ part ②): only the brand's outlets'
	// orders, each store's line its takings page for that brand. T (its own brand gone up):
	// pickup 2 × 酸梅汤 80.00 = 160.00. S: its own brand's 饭 45.00, the outlet's 酸梅汤 +
	// 饭 = 125.00. Whole: T 160.00, S 170.00 from 2, together 330.00 from 3; 一品湘: T 160.00,
	// S 125.00 from 1, together 285.00 from 2; 酸梅汤 3 for 240.00, 饭 1 for 45.00
	if t1, s1, s2 := int64(2*8000), int64(4500), int64(8000+4500); t1 != 16000 || s2 != 12500 || t1+s1+s2 != 33000 ||
		t1+s2 != 28500 || 3*8000 != 24000 {
		t.Fatal("160.00, 125.00, 330.00, 285.00")
	}

	// LS-S2 (the head office's promotion, fourth batch ①, rules LS2 and LS4): BGC, pickup, no
	// tax or packaging. 小炒黄牛肉 400.00 + 农家小炒肉 320.00 = 720.00. One on the whole order: the
	// head office's 满500减60 beats the store's own 满500减50, so 60.00; the coupon 满300减40 on
	// the goods' 720.00, 40.00; to pay 720.00 − 60.00 − 40.00 = 620.00. Shares (D9, largest
	// remainder): 6,000 × 400/720 = 3,333.3 and 2,666.7 → 3,333 + 2,666 = 5,999, the cent to the
	// bigger remainder → 33.33 / 26.67; 4,000 → 2,222.2 and 1,777.8 → 2,222 + 1,777 = 3,999 →
	// 22.22 / 17.78. Each line 55.55 and 44.45, together 100.00, all the store's (D3); of it the
	// head office pays its 60.00 and the stores 40.00 (LS4: 60.00 + 40.00 = the 100.00)
	ls2, err := Price(Input{Lines: []Line{{Key: "beef", Amount: 40000}, {Key: "pork", Amount: 32000}},
		Adjustments: []Adjustment{
			{Kind: "promotion", Stage: StageOrder, Amount: 6000, FundedBy: "store"},
			{Kind: "store_threshold", Stage: StageOrder, Amount: 4000, FundedBy: "store"}}})
	if err != nil {
		t.Fatal(err)
	}
	if ls2.Totals.Subtotal != 72000 || ls2.Totals.GoodsDiscount != 10000 || ls2.Totals.Total != 62000 {
		t.Fatalf("LS-S2 totals %+v, hand-worked 720.00 − 100.00 = 620.00", ls2.Totals)
	}
	if p, c := ls2.Applied[0], ls2.Applied[1]; p.Off != 6000 || p.PerLine["beef"] != 3333 || p.PerLine["pork"] != 2667 ||
		c.Off != 4000 || c.PerLine["beef"] != 2222 || c.PerLine["pork"] != 1778 {
		t.Fatalf("LS-S2 shares %v / %v, hand-worked 33.33 / 26.67 and 22.22 / 17.78", p.PerLine, c.PerLine)
	}
	if b, k := ls2.Lines[0], ls2.Lines[1]; b.Discount != 5555 || k.Discount != 4445 || b.Net != 34445 || k.Net != 27555 {
		t.Fatalf("LS-S2 lines %+v %+v, hand-worked 55.55 / 44.45 off, 344.45 / 275.55 left", b, k)
	}
	if hq, store := int64(6000), int64(4000); hq+store != ls2.Totals.GoodsDiscount {
		t.Fatal("LS4: the head office's part and the stores' part are the store's discounts")
	}

	// LS-S2 with the chain coupon (fourth batch ②, rule LS3): the 满300减40 is the head
	// office's, claimed at Makati for 马尼拉区 (BGC and Makati), the head office paying. At BGC
	// the same 620.00 and shares as above; the head office pays all of the 100.00 (its
	// promotion 60.00 + its coupon 40.00), the store none. At Cebu, not in 马尼拉区, the coupon
	// does not apply ("only at 马尼拉区"): 720.00 − 60.00 = 660.00, the promotion shared as
	// above, 33.33 / 26.67, leaving 400.00 − 33.33 = 366.67 and 320.00 − 26.67 = 293.33
	if hq, store := int64(6000+4000), int64(0); hq+store != ls2.Totals.GoodsDiscount || ls2.Totals.Total != 62000 {
		t.Fatal("LS4 with the chain coupon: 100.00 the head office's, 0 the store's")
	}
	cebu, err := Price(Input{Lines: []Line{{Key: "beef", Amount: 40000}, {Key: "pork", Amount: 32000}},
		Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 6000, FundedBy: "store"}}})
	if err != nil {
		t.Fatal(err)
	}
	if cebu.Totals.Total != 66000 || cebu.Applied[0].PerLine["beef"] != 3333 || cebu.Applied[0].PerLine["pork"] != 2667 ||
		cebu.Lines[0].Net != 36667 || cebu.Lines[1].Net != 29333 {
		t.Fatalf("LS-S2 at Cebu %+v %+v, hand-worked 660.00, 366.67 / 293.33", cebu.Totals, cebu.Lines)
	}

	// LS-S4 设置下发 (fifth batch 下①, rule LS14): the head office locks tax 12% included,
	// suggests a 5% service charge and locks a 15.00 packaging fee; a pickup of one 330.00 good:
	//   service charge 330.00 × 5% = 16.50
	//   tax ⌊(330.00 + 15.00 + 16.50) × 12 ÷ 112 + ½⌋ = ⌊3,873.21⌋ = 38.73, included
	//   total 330.00 + 15.00 + 16.50 = 361.50
	fees := func(taxBP int, incl bool, svcBP int) Input {
		return Input{Lines: []Line{{Key: "w01", Amount: 33000}}, Fees: Fees{TaxRateBP: taxBP, TaxInclusive: incl,
			ServiceChargeBP: svcBP, Packaging: 1500}}
	}
	ls4, err := Price(fees(1200, true, 500))
	if err != nil {
		t.Fatal(err)
	}
	if x := ls4.Totals; x.ServiceCharge != 1650 || x.Tax != 3873 || x.Packaging != 1500 || x.Total != 36150 {
		t.Fatalf("LS-S4 the first hand-down %+v, hand-worked 16.50 service, 38.73 tax in 361.50", x)
	}
	// the head office then hands tax 12% on top down; the store had changed the suggested
	// service charge to 8%, kept:
	//   service 330.00 × 8% = 26.40; base 330.00 + 15.00 + 26.40 = 371.40
	//   tax 371.40 × 12% = 44.568 → 44.57; total 371.40 + 44.57 = 415.97
	ls4b, err := Price(fees(1200, false, 800))
	if err != nil {
		t.Fatal(err)
	}
	if x := ls4b.Totals; x.ServiceCharge != 2640 || x.Tax != 4457 || x.Total != 41597 {
		t.Fatalf("LS-S4 the second hand-down %+v, hand-worked 26.40 service, 44.57 tax, 415.97", x)
	}
	// overridden, the 5% again: base 361.50, tax 43.38, total 404.88
	ls4c, err := Price(fees(1200, false, 500))
	if err != nil {
		t.Fatal(err)
	}
	if x := ls4c.Totals; x.ServiceCharge != 1650 || x.Tax != 4338 || x.Total != 40488 {
		t.Fatalf("LS-S4 overridden %+v, hand-worked 16.50 service, 43.38 tax, 404.88", x)
	}
}

// TestPricingCheckChangeFor: the change given for an order (docs/RIDER_FINISH_DESIGN.md
// §4.1, §8.2, rule PS8), hand-worked: the customer's word less what is to
// take, else made up to a note customers usually hold (₱500, ₱1,000 in the
// Philippines), else nothing worked out.
func TestPricingCheckChangeFor(t *testing.T) {
	php := []int64{50000, 100000}
	p := func(v int64) *int64 { return &v }
	for _, c := range []struct {
		name   string
		due    int64
		tender *int64
		big    []int64
		change int64
		guess  bool
	}{
		{"PS-S9 H 门口收 380 顾客用 500 付", 38000, p(50000), php, 12000, false},
		{"PS-S9 J 门口收 255 顾客用 300 付", 25500, p(30000), php, 4500, false},
		{"PS-S9 K 已付", 0, nil, php, 0, false},
		{"JJ-S1 A 门口收 380 顾客用 500 付", 38000, p(50000), php, 12000, false},
		{"JJ-S1 C 门口收 148 顾客没说：凑到 500", 14800, nil, php, 35200, true},
		{"没说：380 凑到 500", 38000, nil, php, 12000, true},
		{"没说：620 凑到 1,000", 62000, nil, php, 38000, true},
		{"没说：1,240 凑到 1,500", 124000, nil, php, 26000, true},
		{"没说：正好 1,000 不找", 100000, nil, php, 0, true},
		{"顾客说的正好", 25000, p(25000), php, 0, false},
		{"顾客说的不够了（出发后改了地址）：按大钞推算", 41000, p(40000), php, 9000, true},
		{"现金表没核对：不推算，店员自己填", 38000, nil, nil, 0, false},
		{"现金表没核对：顾客说了照说的", 38000, p(100000), nil, 62000, false},
		{"有零头 ₱363.50 凑到 500", 36350, nil, php, 13650, true},
	} {
		change, guess := ChangeFor(c.due, c.tender, c.big)
		if change != c.change || guess != c.guess {
			t.Errorf("%s: %d, guess %v; hand-worked %d, %v", c.name, change, guess, c.change, c.guess)
		}
	}
}

// TestPricingCheckFailKept: what the store keeps of a failed delivery it
// closes (docs/DELIVERY_FAIL_DESIGN.md §8, rule SB3, samples SB-S1–SB-S5),
// hand-worked: kept out of what was paid in advance first, then out of the
// balance; the balance gets the rest back at once, what was paid in advance
// beyond kept goes back the way it came (P6).
func TestPricingCheckFailKept(t *testing.T) {
	for _, c := range []struct {
		name                   string
		kept, prepaid, credit  int64
		kp, kc, back, overpaid int64
		ok                     bool
	}{
		{"SB-S1 货到付款没收到钱：只能扣 0", 0, 0, 0, 0, 0, 0, 0, true},
		{"SB-S1 货到付款没收到钱：扣 1 分不行", 1, 0, 0, 0, 0, 0, 0, false},
		{"SB-S2 GCash 预付 380 扣 200", 20000, 38000, 0, 20000, 0, 0, 18000, true},
		{"SB-S3 余额付 380 扣 100", 10000, 0, 38000, 0, 10000, 28000, 0, true},
		{"SB-S4 余额 100 + GCash 280 扣 200：先扣预付", 20000, 28000, 10000, 20000, 0, 10000, 8000, true},
		{"SB-S4 同一单扣 300：预付扣完再扣余额 20", 30000, 28000, 10000, 28000, 2000, 8000, 0, true},
		{"SB-S4 同一单不退：全扣", 38000, 28000, 10000, 28000, 10000, 0, 0, true},
		{"SB-S4 同一单扣 380.01：超过已收", 38001, 28000, 10000, 0, 0, 0, 0, false},
		{"SB-S5 店里原因全退（扣 0）", 0, 38000, 0, 0, 0, 0, 38000, true},
		{"扣配送费 49：GCash 预付 380", 4900, 38000, 0, 4900, 0, 0, 33100, true},
		{"扣负数不行", -1, 38000, 0, 0, 0, 0, 0, false},
	} {
		kp, kc, ok := FailKept(c.kept, c.prepaid, c.credit)
		if ok != c.ok {
			t.Errorf("%s: ok %v, hand-worked %v", c.name, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if kp != c.kp || kc != c.kc || c.credit-kc != c.back || c.prepaid-kp != c.overpaid {
			t.Errorf("%s: kept %d of what was paid in advance and %d of the balance, %d back into it, %d to give back; hand-worked %d, %d, %d, %d",
				c.name, kp, kc, c.credit-kc, c.prepaid-kp, c.kp, c.kc, c.back, c.overpaid)
		}
	}
}

// TestCashRoundSamples: the cash taken to the smallest unit of the country
// (docs/PRICING_CHECK.md LQ4, samples LQ-S3–LQ-S5), worked out by hand.
func TestCashRoundSamples(t *testing.T) {
	for _, c := range []struct {
		name       string
		due, unit  int64
		mode       string
		off, after int64
	}{
		{"LQ-S3 ₱363.10 到 ₱1 向下", 36310, 100, "down", 10, 36300},
		{"LQ-S4 余额付 40 后 ₱323.10", 32310, 100, "down", 10, 32300},
		{"LQ-S4 余额付 40.10 后 ₱323.00 不用凑", 32300, 100, "down", 0, 32300},
		{"LQ-S5 RM23.47 向下", 2347, 5, "down", 2, 2345},
		{"LQ-S5 RM23.48 向下", 2348, 5, "down", 3, 2345},
		{"LQ-S5 RM23.47 四舍五入", 2347, 5, "nearest", 2, 2345},
		{"LQ-S5 RM23.48 四舍五入向上", 2348, 5, "nearest", -2, 2350},
		{"十分位一半向上 NZ$12.35", 1235, 10, "nearest", -5, 1240},
		{"不凑整", 36310, 100, "none", 0, 36310},
		{"最小单位是 1 分", 36310, 1, "down", 0, 36310},
		{"没有要收的", 0, 100, "down", 0, 0},
		{"越南 ₫185,650 到 ₫1,000 向下", 18565000, 100000, "down", 65000, 18500000},
		{"PS-S7 余额付后剩 ₱0.30 到 ₱1 向下", 30, 100, "down", 30, 0},
		{"PS-S14 C 跑腿先交 ₱0.30 到 ₱1 向下", 30, 100, "down", 30, 0},
	} {
		off := CashRound(c.due, c.unit, c.mode)
		if off != c.off || c.due-off != c.after {
			t.Errorf("%s: %d off, %d after; hand-worked %d, %d", c.name, off, c.due-off, c.off, c.after)
		}
	}
}

// TestPricingCheckChange checks how the change of a note is given (rule LQ14,
// docs/CHANGE_TO_BALANCE_DESIGN.md §4.2, samples ZL-S1–ZL-S7 of
// docs/PRICING_CHECK.md §4). Every figure is worked out by hand from the
// countries' notes, none read off the program.
func TestPricingCheckChange(t *testing.T) {
	// the notes of the countries' cash tables, in cents
	ph := []int64{5000, 10000, 20000, 50000, 100000}                                               // ₱50 ₱100 ₱200 ₱500 ₱1,000
	us := []int64{100, 500, 1000, 2000, 5000, 10000}                                               // $1 $5 $10 $20 $50 $100
	sg := []int64{200, 500, 1000, 5000, 10000}                                                     // S$2 S$5 S$10 S$50 S$100
	my := []int64{100, 500, 1000, 2000, 5000, 10000}                                               // RM1 RM5 RM10 RM20 RM50 RM100
	jp := []int64{100000, 500000, 1000000}                                                         // ¥1,000 ¥5,000 ¥10,000
	vn := []int64{100000, 200000, 500000, 1000000, 2000000, 5000000, 10000000, 20000000, 50000000} // ₫1,000 … ₫500,000
	cases := []struct {
		name        string
		change      int64
		to          string
		notes       []int64
		back, store int64
	}{
		// ZL-S1: ₱430 paid with ₱1,000 → change 1,000 − 430 = 570
		{"ZL-S1 全部存余额", 57000, ChangeCredit, ph, 0, 57000},
		{"ZL-S1 找现金", 57000, ChangeCash, ph, 57000, 0},
		// 570 = 500 + 50 + 20: notes 550, the 20 is coins
		{"ZL-S1 找纸币", 57000, ChangeNotes, ph, 55000, 2000},
		// ZL-S3: ₱363.10 taken as ₱363, paid with ₱500 → 137 = 100 + 37
		{"ZL-S3 找纸币 137", 13700, ChangeNotes, ph, 10000, 3700},
		// ZL-S4: said ₱1,000, handed over ₱500 → 500 − 430 = 70, all stored
		{"ZL-S4 给 500 全存", 7000, ChangeCredit, ph, 0, 7000},
		// the same 70 the notes way: one ₱50, 20 stored
		{"ZL-S4 给 500 找纸币", 7000, ChangeNotes, ph, 5000, 2000},
		// ZL-S5: 430 − 38.10 = 391.90, taken as 391; 1,000 − 391 = 609 = 500 + 100 + 9
		{"ZL-S5 改价后全存", 60900, ChangeCredit, ph, 0, 60900},
		{"ZL-S5 改价后找纸币", 60900, ChangeNotes, ph, 60000, 900},
		// ZL-S6: 430 − 120 from the balance = 310 at the door, ₱500 → 190 = 100 + 50 + 40
		{"ZL-S6 余额先扣后全存", 19000, ChangeCredit, ph, 0, 19000},
		{"ZL-S6 余额先扣后找纸币", 19000, ChangeNotes, ph, 15000, 4000},
		// ZL-S7: ₱80 with ₱2,000 → 1,920 = 1,000 + 500 + 200 + 200 + 20
		{"ZL-S7 找纸币 1,920", 192000, ChangeNotes, ph, 190000, 2000},
		// less than the smallest note: no notes at all
		{"菲律宾 49 没有纸币", 4900, ChangeNotes, ph, 0, 4900},
		// $12.65 with $20 → 7.35: $5 + $1 + $1, 35¢ stored
		{"美国 7.35", 735, ChangeNotes, us, 700, 35},
		// S$6.70 with S$10 → 3.30: one S$2 (2 + 2 = 4 is too much), 1.30 stored
		{"新加坡 3.30", 330, ChangeNotes, sg, 200, 130},
		// S$3 exactly: S$2 and S$5 cannot make 3, so 2 back and 1 stored
		{"新加坡 3.00", 300, ChangeNotes, sg, 200, 100},
		// S$7.30: 5 + 2, 30¢ stored; S$1.30: no note that small
		{"新加坡 7.30", 730, ChangeNotes, sg, 700, 30},
		{"新加坡 1.30", 130, ChangeNotes, sg, 0, 130},
		// RM3.45: three RM1, 45 sen stored
		{"马来西亚 3.45", 345, ChangeNotes, my, 300, 45},
		// ¥2,380 with ¥3,000 → 620: the smallest note is ¥1,000
		{"日本 620", 62000, ChangeNotes, jp, 0, 62000},
		// ₫185,000 with ₫200,000 → 15,000 = 10,000 + 5,000: all notes, nothing to store
		{"越南 15,000", 1500000, ChangeNotes, vn, 1500000, 0},
		// nothing over, an unknown way, no notes known
		{"刚好", 0, ChangeCredit, ph, 0, 0},
		{"不认识的给法当找现金", 57000, "wallet", ph, 57000, 0},
		{"没有现金表找纸币", 57000, ChangeNotes, nil, 0, 57000},
	}
	for _, c := range cases {
		back, store := ChangeSplit(c.change, c.to, c.notes)
		if back != c.back || store != c.store {
			t.Errorf("%s: %d as %s → back %d store %d, want %d / %d", c.name, c.change, c.to, back, store, c.back, c.store)
		}
		// LQ13: nothing is made or lost, and neither part is negative
		if back+store != max(0, c.change) || back < 0 || store < 0 {
			t.Errorf("%s: back %d + store %d is not the change %d", c.name, back, store, c.change)
		}
	}
	// the most notes make: any way of giving them, never over the amount
	notes := []struct {
		amount int64
		ns     []int64
		want   int64
	}{
		{13700, ph, 10000}, {4999, ph, 0}, {5000, ph, 5000}, {99900, ph, 95000},
		{330, sg, 200}, {600, sg, 600}, {100, sg, 0}, {900, sg, 900}, // 6 = 2+2+2; 9 = 5+2+2
		{62000, jp, 0}, {1234500, jp, 1200000}, // ¥12,345 → ¥12,000 = 10,000 + 1,000 + 1,000
		{735, us, 700}, {0, us, 0}, {-100, us, 0},
		// notes of 3 and 7 units: 11 is not made (3+3+3 = 9, 7+3 = 10), 12 = 3 × 4 is
		{1100, []int64{300, 700}, 1000}, {1200, []int64{300, 700}, 1200}, {500, []int64{300, 700}, 300},
		// a great amount in notes of 3 and 7: everything from (3−1)(7−1) = 12 units up is made
		{100_000_000_00, []int64{300, 700}, 100_000_000_00},
		// one note typed with zeros too many (review d70f746 B01…-8), units of
		// 1: 60,000,000 = 3 × 20,000,000 with none of the big one; 60,000,001
		// = 50,000,000 + 3 × 3,333,333 = 59,999,999 + 2 over, but 3 ×
		// 20,000,000 = 60,000,000 leaves 1; 50,000,002 = 50,000,000 + 2 over,
		// 3 × 16,666,667 = 50,000,001 leaves 1
		{60_000_000, []int64{3, 50_000_000}, 60_000_000}, {60_000_001, []int64{3, 50_000_000}, 60_000_000},
		{50_000_002, []int64{3, 50_000_000}, 50_000_001}, {50_000_003, []int64{3, 50_000_000}, 50_000_003}, // the big one and a 3
		// 7s: 7 × 7,142,857 = 49,999,999; 50,000,005 is the big one and 5 over
		{50_000_005, []int64{7, 50_000_000}, 50_000_000},
		// every note past what is tried one by one: the biggest that fit
		{9_000_010, []int64{2_000_003, 5_000_002}, 9_000_008}, // 5,000,002 + 2 × 2,000,003
		// and not only them one after another (review bea0966 B01…B08-2): one
		// of 3,000,001 leaves 1,000,001 over, two of 2,000,001 are 4,000,002
		{4_000_002, []int64{2_000_001, 3_000_001}, 4_000_002},
		// 7,000,005 = 3 × 2,000,001 = 6,000,003, 1,000,002 over; 2 × 2,000,001
		// + 3,000,001 = 7,000,003, 2 over; 2 × 3,000,001 leaves 1,000,003
		{7_000_005, []int64{2_000_001, 3_000_001}, 7_000_003},
	}
	for _, n := range notes {
		if got := NotesUpTo(n.amount, n.ns); got != n.want {
			t.Errorf("NotesUpTo(%d, %v) = %d, want %d", n.amount, n.ns, got, n.want)
		}
	}
	// the most one order stores: the biggest note less the smallest unit of cash
	// ₱1,000 − ₱1 = ₱999; $100 − 1¢ = $99.99; ¥10,000 − ¥1 = ¥9,999; S$100 − 5¢ = S$99.95
	maxes := []struct {
		set   int64
		ns    []int64
		unit  int64
		want  int64
		label string
	}{
		{0, ph, 100, 99900, "菲律宾"}, {0, us, 1, 9999, "美国"}, {0, jp, 100, 999900, "日本"}, {0, sg, 5, 9995, "新加坡"},
		{50000, ph, 100, 50000, "平台改小到 500"}, {0, nil, 100, 0, "没有纸币"}, {0, ph, 0, 99999, "单位 0 当 1 分"},
	}
	for _, m := range maxes {
		if got := ChangeMax(m.set, m.ns, m.unit); got != m.want {
			t.Errorf("ChangeMax %s = %d, want %d", m.label, got, m.want)
		}
	}
	// ZL-S7: ₱1,920 is more than ₱999, the notes way stores ₱20
	if _, store := ChangeSplit(192000, ChangeCredit, ph); store <= ChangeMax(0, ph, 100) {
		t.Errorf("ZL-S7: all of 1,920 stored is within the most one order stores")
	}
	if _, store := ChangeSplit(192000, ChangeNotes, ph); store != 2000 || store > ChangeMax(0, ph, 100) {
		t.Errorf("ZL-S7: the notes way stores %d", store)
	}
	// ZL-S3 and ZL-S5 at the door: cash is taken to the peso, down
	if CashRound(36310, 100, "down") != 10 || CashRound(39190, 100, "down") != 90 {
		t.Errorf("cash rounding: %d, %d", CashRound(36310, 100, "down"), CashRound(39190, 100, "down"))
	}
}

// TestPricingCheckGroupSplit: what each person of a group order (拼单) owes the one who paid it
// (docs/USER_GROUP_DESIGN.md §12, rules HD3 to HD7; docs/PRICING_CHECK.md §4 HD-S1 to HD-S7). The
// orders are priced by the engine as any other; the amounts here are worked out by hand.
func TestPricingCheckGroupSplit(t *testing.T) {
	// goods is each person's lines as the engine priced them (HD3): amount − discount + service
	// charge, + tax where it is on top; who[j] is the person of line j, left[j] the portions of
	// qty[j] still there (nil: all of them).
	goods := func(in Input, who []int, qty, left []int) []GroupPerson {
		t.Helper()
		r, err := Price(in)
		if err != nil {
			t.Fatal(err)
		}
		if bad := Check(in, r); bad != nil {
			t.Fatal(strings.Join(bad, "\n"))
		}
		people := make([]GroupPerson, slices.Max(who)+1)
		for j, l := range r.Lines {
			share := l.Net + l.Service
			if !in.Fees.TaxInclusive {
				share += l.Tax
			}
			q, n := 1, 1
			if qty != nil {
				q, n = qty[j], left[j]
			}
			people[who[j]].Goods += GroupLineGoods(share, q, n)
			people[who[j]].Head = people[who[j]].Head || n > 0
		}
		return people
	}
	s1 := Input{Lines: []Line{{Key: "a", Amount: 15000}, {Key: "b", Amount: 18000}, {Key: "c", Amount: 9000}},
		Fees: Fees{Delivery: 4900}, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}}
	s2 := Input{Lines: []Line{{Key: "tea", Amount: 18000}, {Key: "chicken", Amount: 20000}}, Fees: Fees{Packaging: 500, Delivery: 5900},
		Adjustments: []Adjustment{{Kind: "store_free", Stage: StageOrder, Amount: 2500}, {Kind: "store_delivery", Stage: StageDelivery, Amount: 2000}}}
	platform := func(b, off int64) Input {
		return Input{Lines: []Line{{Key: "a", Amount: 15000}, {Key: "b", Amount: b}}, Fees: Fees{Delivery: 4900},
			Adjustments: []Adjustment{{Kind: "platform_free", FundedBy: "platform", Stage: StagePlatform, Amount: off}}}
	}
	cases := []struct {
		name   string
		total  int64
		people []GroupPerson
		goods  []int64 // each one's goods, by hand
		whole  int64
		due    []int64
	}{
		// HD-S1: goods 150.00 − 10.71 / 180.00 − 12.86 / 90.00 − 6.43 = 139.29 / 167.14 / 83.57 = 390.00;
		// whole 439.00 − 390.00 = 49.00 = 16.33 × 3 + 0.01, the cent to A who started it.
		{"HD-S1 三个人，满300减30，配送费49", 43900, goods(s1, []int{0, 1, 2}, nil, nil),
			[]int64{13929, 16714, 8357}, 4900, []int64{15563, 18347, 9990}},
		// HD-S2: goods 180.00 − 11.84 / 200.00 − 13.16 = 168.16 / 186.84 = 355.00; whole 399.00 − 355.00 =
		// 44.00 (delivery 59.00 − 20.00 + packaging 5.00), 22.00 each.
		{"HD-S2 两个人，无门槛券25，配送费59减20，包装费5", 39900, goods(s2, []int{0, 1}, nil, nil),
			[]int64{16816, 18684}, 4400, []int64{19016, 20884}},
		// HD-S3 (HD4a): goods 150.00 / 10.00; whole 129.00 − 160.00 = −31.00: 31.00 off the goods in
		// proportion, 31 × 150/160 = 29.0625 / 31 × 10/160 = 1.9375 → 29.06 / 1.93 = 30.99, the cent to B
		// (.75 over .25): 29.06 / 1.94. A 120.94, B 8.06.
		{"HD-S3 平台券80比配送费49多：多出的31按商品金额比例减", 12900, goods(platform(1000, 8000), []int{0, 1}, nil, nil),
			[]int64{15000, 1000}, -3100, []int64{12094, 806}},
		// HD-S3b: the platform's 30.00 takes the delivery fee down first: whole 349.00 − 330.00 = 19.00, 9.50 each.
		{"HD-S3b 平台券30比配送费49少：先抵配送费再平分", 34900, goods(platform(18000, 3000), []int{0, 1}, nil, nil),
			[]int64{15000, 18000}, 1900, []int64{15950, 18950}},
		// HD-S4 (S1's order, tax and service charge on top): A the chicken 338.00 + 16.90 + 42.59 = 397.49, B
		// the water 30.00 + 1.50 + 3.78 = 35.28; whole 512.97 − 432.77 = 80.20 (delivery 69.00, packaging
		// 10.00 and its tax 1.20), 40.10 each.
		{"HD-S4 税和服务费另计：各人的税和服务费跟自己的商品", 51297, goods(Input{
			Lines: []Line{{Key: "chicken", Amount: 33800}, {Key: "water", Amount: 3000}},
			Fees:  Fees{TaxRateBP: 1200, ServiceChargeBP: 500, Packaging: 1000, Delivery: 6900}}, []int{0, 1}, nil, nil),
			[]int64{39749, 3528}, 8020, []int64{43759, 7538}},
		// HD-S5 (prices include tax): the tax is inside the prices, nothing added: goods 100.00 / 60.00; whole
		// 234.00 − 160.00 = 74.00 (delivery 69.00, packaging 5.00), 37.00 each.
		{"HD-S5 含税：税在价格里", 23400, goods(Input{Lines: []Line{{Key: "a", Amount: 10000}, {Key: "b", Amount: 6000}},
			Fees: Fees{TaxRateBP: 1200, TaxInclusive: true, Packaging: 500, Delivery: 6900}}, []int{0, 1}, nil, nil),
			[]int64{10000, 6000}, 7400, []int64{13700, 9700}},
		// HD-S6 (HD6, HD7): HD-S1 delivered, C's tea refunded 90.00 (the other two still reach 300.00 and
		// keep the 30.00). 439.00 − 90.00 = 349.00; C has nothing left and is no head; A and B as they were:
		// whole 349.00 − 139.29 − 167.14 = 42.57 = 21.28 × 2 + 0.01. A 160.58 (was 155.63), B 188.42 (was
		// 183.47), C 0 (was 99.90).
		{"HD-S6 HD-S1 送达后退掉 C 的奶茶 90", 34900, goods(s1, []int{0, 1, 2}, []int{1, 1, 1}, []int{1, 1, 0}),
			[]int64{13929, 16714, 0}, 4257, []int64{16058, 18842, 0}},
		// HD-S7 (HD6): HD-S2 delivered, one of A's two teas refunded 90.00. 399.00 − 90.00 = 309.00; A's line
		// 168.16 for one of two: 84.08; whole 309.00 − 84.08 − 186.84 = 38.08, 19.04 each. A 103.12, B 205.88.
		{"HD-S7 HD-S2 送达后退掉 A 两杯里的一杯 90", 30900, goods(s2, []int{0, 1}, []int{2, 1}, []int{1, 1}),
			[]int64{8408, 18684}, 3808, []int64{10312, 20588}},
		// everything refunded but the 49.00 delivery fee the store kept: nobody is left to share it, it stays
		// with A who paid
		{"全部商品退完，配送费 49 没退：留给发起人", 4900, goods(s1, []int{0, 1, 2}, []int{1, 1, 1}, []int{0, 0, 0}),
			[]int64{0, 0, 0}, 4900, []int64{4900, 0, 0}},
		// one who started it and added nothing: no head, owes nothing; B and C share the 49.00 evenly, the
		// cent to B who came first. 180.00 + 90.00 + 49.00 = 319.00: B 204.50, C 114.50.
		{"发起人自己没加商品", 31900, []GroupPerson{{}, {Goods: 18000, Head: true}, {Goods: 9000, Head: true}},
			[]int64{0, 18000, 9000}, 4900, []int64{0, 20450, 11450}},
		// seven people at 10.00 each and a fee of 0.50: 0.07 each and one cent over, to the first
		{"七个人分 0.50：每人 7 分，第一个人多 1 分", 7050, []GroupPerson{{Goods: 1000, Head: true}, {Goods: 1000, Head: true},
			{Goods: 1000, Head: true}, {Goods: 1000, Head: true}, {Goods: 1000, Head: true}, {Goods: 1000, Head: true}, {Goods: 1000, Head: true}},
			[]int64{1000, 1000, 1000, 1000, 1000, 1000, 1000}, 50, []int64{1008, 1007, 1007, 1007, 1007, 1007, 1007}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gs []int64
			for _, p := range c.people {
				gs = append(gs, p.Goods)
			}
			if !slices.Equal(gs, c.goods) {
				t.Fatalf("goods %v, by hand %v", gs, c.goods)
			}
			due, whole := GroupSplit(c.total, c.people)
			if whole != c.whole || !slices.Equal(due, c.due) {
				t.Fatalf("\n got %v whole %d\nwant %v whole %d", due, whole, c.due, c.whole)
			}
			if bad := CheckGroupSplit(c.total, c.people, due); bad != nil {
				t.Fatal(strings.Join(bad, "\n"))
			}
		})
	}
	// a line of three at 100.00: two left 66.66, one left 33.33, none 0; of one, all or nothing
	if GroupLineGoods(10000, 3, 2) != 6666 || GroupLineGoods(10000, 3, 1) != 3333 || GroupLineGoods(10000, 3, 0) != 0 ||
		GroupLineGoods(10000, 3, 3) != 10000 || GroupLineGoods(0, 3, 2) != 0 {
		t.Fatal("GroupLineGoods")
	}

	// the check catches a split that is wrong: a cent moved between two people, a cent lost, the odd
	// cent given to the wrong head, someone below 0
	people := goods(s1, []int{0, 1, 2}, nil, nil)
	for name, due := range map[string][]int64{
		"a cent moved":    {15564, 18346, 9990},
		"a cent lost":     {15563, 18347, 9989},
		"the cent to C":   {15562, 18347, 9991},
		"someone below 0": {43901, 0, -1},
	} {
		if CheckGroupSplit(43900, people, due) == nil {
			t.Fatalf("%s: the check let it through", name)
		}
	}
	if CheckGroupSplit(12900, goods(platform(1000, 8000), []int{0, 1}, nil, nil), []int64{11900, 1000}) == nil {
		t.Fatal("all of what is over taken off one person: the check let it through")
	}

	// any order, any people: the split holds its rules
	rng := rand.New(rand.NewSource(20261223))
	for range 20000 {
		n := 1 + rng.Intn(20)
		people := make([]GroupPerson, n)
		var sum int64
		for i := range people {
			if rng.Intn(5) > 0 {
				people[i] = GroupPerson{Goods: int64(rng.Intn(200000)), Head: true}
				if rng.Intn(8) == 0 {
					people[i].Head = false // the rest of a line given back for less than it came to
				}
			}
			sum += people[i].Goods
		}
		// a whole-order part of fees, or less than nothing by as much as the goods
		total := sum + int64(rng.Intn(20000))
		if rng.Intn(3) == 0 {
			total = sum - int64(rng.Int63n(sum+1))
		}
		due, _ := GroupSplit(total, people)
		if bad := CheckGroupSplit(total, people, due); bad != nil {
			t.Fatalf("total %d people %+v due %v:\n%s", total, people, due, strings.Join(bad, "\n"))
		}
	}
}

// TestPricingCheckGroupTreat: a group order whose starter treats everyone (我请客, HD8,
// docs/MERCHANT_GROUP_ORDER_DESIGN.md FX9, docs/PRICING_CHECK.md §4 HD-S11). The order is
// priced like any other; the others owe nothing and the starter all of it; what each one
// ordered is still the split of HD3–HD7, shown to the starter alone. Worked out by hand.
func TestPricingCheckGroupTreat(t *testing.T) {
	// HD-S11: HD-S1's order (A 卤肉饭 150.00, B 牛肉面 180.00, C 奶茶 90.00, 满300减30,
	// delivery 49.00) → 420.00 − 30.00 + 49.00 = 439.00.
	in := Input{Lines: []Line{{Key: "a", Amount: 15000}, {Key: "b", Amount: 18000}, {Key: "c", Amount: 9000}},
		Fees: Fees{Delivery: 4900}, Adjustments: []Adjustment{{Kind: "promotion", Stage: StageOrder, Amount: 3000}}}
	r, err := Price(in)
	if err != nil {
		t.Fatal(err)
	}
	if bad := Check(in, r); bad != nil {
		t.Fatal(strings.Join(bad, "\n"))
	}
	if r.Totals.Total != 43900 {
		t.Fatalf("HD-S11: the order comes to %d, by hand 439.00", r.Totals.Total)
	}
	people := make([]GroupPerson, 3)
	for i, l := range r.Lines {
		people[i] = GroupPerson{Goods: l.Net, Head: true}
	}
	// what each one ordered (shown to A alone): HD-S1's split, 155.63 / 183.47 / 99.90
	spent, _ := GroupSplit(r.Totals.Total, people)
	if want := []int64{15563, 18347, 9990}; !slices.Equal(spent, want) {
		t.Fatalf("HD-S11: each one ordered %v, by hand %v", spent, want)
	}
	if bad := CheckGroupSplit(r.Totals.Total, people, spent); bad != nil {
		t.Fatal(strings.Join(bad, "\n"))
	}
	// what they owe A: B 0, C 0; A pays all of 439.00
	owe := GroupTreat(r.Totals.Total, len(people))
	if want := []int64{43900, 0, 0}; !slices.Equal(owe, want) {
		t.Fatalf("HD-S11: they owe %v, by hand %v", owe, want)
	}
	if bad := CheckGroupTreat(r.Totals.Total, owe); bad != nil {
		t.Fatal(strings.Join(bad, "\n"))
	}
	// the check finds a treated one who is said to owe something, and a starter who pays less than all
	if bad := CheckGroupTreat(43900, []int64{43800, 100, 0}); len(bad) != 2 {
		t.Fatalf("a broken treat: %v", bad)
	}
	// one alone treats themselves: they pay all of it
	if owe := GroupTreat(12900, 1); !slices.Equal(owe, []int64{12900}) || CheckGroupTreat(12900, owe) != nil {
		t.Fatalf("one alone: %v", owe)
	}
}

// HD6 (docs/USER_GROUP_DESIGN.md §12, docs/PRICING_CHECK.md §4 HD-S6 to HD-S10): how a refund
// comes off the goods of those whose portions it gave back. The numbers were worked out by hand.
func TestPricingCheckGroupRefund(t *testing.T) {
	cases := []struct {
		name     string
		amount   int64
		portions []int64
		off      []int64
		over     int64
		// the split afterwards: the order's total less the refund, each one's portions still
		// there (and whether they are a head), and what each owes
		total int64
		rest  []GroupPerson
		whose []int // whose portions[i] were
		due   []int64
	}{
		// HD-S6: C's tea came to 83.57 and 90.00 went back: all of it off, 6.43 over (the part of the
		// 30.00 the other two keep), which comes off the 49.00: 42.57, 21.29 / 21.28.
		{"HD-S6 退 C 的奶茶 90：商品份 83.57 减完，多的 6.43 从整单份里减", 9000, []int64{8357}, []int64{8357}, 643,
			34900, []GroupPerson{{Goods: 13929, Head: true}, {Goods: 16714, Head: true}, {}}, []int{2}, []int64{16058, 18842, 0}},
		// HD-S7: one of A's two teas: 168.16 − 84.08 = 84.08 for it, 90.00 back: 5.92 over; 44.00 − 5.92
		// = 38.08, 19.04 each.
		{"HD-S7 退 A 两杯里的一杯 90：这一杯 84.08 减完，多的 5.92 从整单份里减", 9000, []int64{8408}, []int64{8408}, 592,
			30900, []GroupPerson{{Goods: 8408, Head: true}, {Goods: 18684, Head: true}}, []int{0}, []int64{10312, 20588}},
		// HD-S8: the store gives back only 50.00 for C's tea: 83.57 − 50.00 = 33.57 stays C's, who has no
		// portion left and is no head. 439.00 − 50.00 = 389.00; whole 389.00 − 139.29 − 167.14 − 33.57 =
		// 49.00, 24.50 each to A and B. A 163.79, B 191.64, C 33.57.
		{"HD-S8 C 的奶茶只退了 50：没退的 33.57 还是 C 的", 5000, []int64{8357}, []int64{5000}, 0,
			38900, []GroupPerson{{Goods: 13929, Head: true}, {Goods: 16714, Head: true}, {}}, []int{2}, []int64{16379, 19164, 3357}},
		// HD-S9: B's noodles go back for B's own reason; the other two no longer reach 300.00 and the order
		// loses its 30.00: 240.00 + 49.00 = 289.00, so 150.00 goes back, not the 167.14 the noodles came
		// to. The 17.14 stays B's: who broke the offer carries it. A and C as they were, 24.50 of the fee
		// each: A 163.79, B 17.14, C 108.07.
		{"HD-S9 退 B 的牛肉面后不够满减：少退的 17.14 算 B 的", 15000, []int64{16714}, []int64{15000}, 0,
			28900, []GroupPerson{{Goods: 13929, Head: true}, {}, {Goods: 8357, Head: true}}, []int{1}, []int64{16379, 1714, 10807}},
		// HD-S10: one refund of 200.00 for one of A's teas (84.08) and B's chicken (186.84), 270.92
		// together: 200 × 84.08 / 270.92 = 62.0699… and 200 × 186.84 / 270.92 = 137.9300… → 62.06 + 137.93
		// = 199.99, the cent to the tea (.9984 over .0016): 62.07 / 137.93. Left with them: A 22.01, B
		// 48.91. 399.00 − 200.00 = 199.00; A's other tea 84.08 + 22.01 = 106.09, B 48.91 and no head;
		// whole 199.00 − 155.00 = 44.00, all A's. A 150.09, B 48.91.
		{"HD-S10 一笔退款退两个人的，少退的按比例留给各人", 20000, []int64{8408, 18684}, []int64{6207, 13793}, 0,
			19900, []GroupPerson{{Goods: 8408, Head: true}, {}}, []int{0, 1}, []int64{15009, 4891}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			off, over := GroupRefund(c.amount, c.portions)
			if !slices.Equal(off, c.off) || over != c.over {
				t.Fatalf("\n got %v over %d\nwant %v over %d", off, over, c.off, c.over)
			}
			if bad := CheckGroupRefund(c.amount, c.portions, off); bad != nil {
				t.Fatal(strings.Join(bad, "\n"))
			}
			people := slices.Clone(c.rest)
			for i, k := range c.whose {
				people[k].Goods += c.portions[i] - off[i]
			}
			due, _ := GroupSplit(c.total, people)
			if !slices.Equal(due, c.due) {
				t.Fatalf("after it: got %v, want %v", due, c.due)
			}
			if bad := CheckGroupSplit(c.total, people, due); bad != nil {
				t.Fatal(strings.Join(bad, "\n"))
			}
		})
	}

	// the check catches what is wrong: more off a line than it came to, a cent lost, all of a short
	// refund taken off one line
	for name, c := range map[string]struct {
		amount        int64
		portions, off []int64
	}{
		"more than the line":  {9000, []int64{8357}, []int64{9000}},
		"a cent lost":         {5000, []int64{8357}, []int64{4999}},
		"all off one line":    {20000, []int64{8408, 18684}, []int64{1316, 18684}},
		"a cent to the wrong": {20000, []int64{8408, 18684}, []int64{6205, 13795}},
	} {
		if CheckGroupRefund(c.amount, c.portions, c.off) == nil {
			t.Fatalf("%s: the check let it through", name)
		}
	}

	// any refund, any lines
	rng := rand.New(rand.NewSource(20261224))
	for range 20000 {
		portions := make([]int64, 1+rng.Intn(6))
		var sum int64
		for i := range portions {
			if rng.Intn(6) > 0 {
				portions[i] = int64(rng.Intn(100000))
			}
			sum += portions[i]
		}
		amount := int64(rng.Int63n(sum + 20000))
		off, over := GroupRefund(amount, portions)
		if bad := CheckGroupRefund(amount, portions, off); bad != nil {
			t.Fatalf("amount %d portions %v off %v:\n%s", amount, portions, off, strings.Join(bad, "\n"))
		}
		var took int64
		for _, v := range off {
			took += v
		}
		if took+over != amount {
			t.Fatalf("amount %d: %d off the lines and %d over", amount, took, over)
		}
	}
}

// TG-S1–TG-S7, TG-S9 (docs/PRICING_CHECK.md §2.2s, docs/MALL_ADS_DESIGN.md
// §7.3–§7.5): what a click on an ad costs, worked by hand. Scores are bid
// (centavos) × quality (hundredths); prices in centavos.
func TestPricingCheckSamplesTg(t *testing.T) {
	// TG-S1 a search for 奶茶, floor ₱2.00, two places:
	// 茶屿 ₱5.00 × 1.30 = 6.50, 小满 ₱6.00 × 0.90 = 5.40, 椰林 ₱3.00 × 1.10 = 3.30,
	// 糖水阿婆 ₱2.50 × 0.70 = 1.75 below the floor.
	if s := TgScore(500, 130); s != 65000 {
		t.Fatalf("TG-S1 茶屿's score %d, hand-worked 6.50", s)
	}
	if s := TgScore(250, 70); s >= 200*100 {
		t.Fatalf("TG-S1 糖水阿婆's score %d is not below the floor 2.00", s)
	}
	// 茶屿: 5.40 ÷ 1.30 = 4.1538 → 4.16 + 0.01 = 4.17
	if p := TgPrice(TgScore(600, 90), 130, 500, 200); p != 417 {
		t.Fatalf("TG-S1 茶屿 pays %d, hand-worked 4.17", p)
	}
	// 小满: 3.30 ÷ 0.90 = 3.6667 → 3.67 + 0.01 = 3.68
	if p := TgPrice(TgScore(300, 110), 90, 600, 200); p != 368 {
		t.Fatalf("TG-S1 小满 pays %d, hand-worked 3.68", p)
	}
	// TG-S2 nobody next: bid ₱3.00, quality 1.00, floor ₱1.00 → ₱1.00
	if p := TgPrice(0, 100, 300, 100); p != 100 {
		t.Fatalf("TG-S2 alone pays %d, hand-worked 1.00", p)
	}
	// TG-S3 two at ₱4.00 × 1.00: 4.00 ÷ 1.00 + 0.01 = 4.01 > 4.00 → ₱4.00
	if p := TgPrice(TgScore(400, 100), 100, 400, 100); p != 400 {
		t.Fatalf("TG-S3 pays %d, hand-worked 4.00 (the bid)", p)
	}
	// TG-S4 ₱2.50 × 0.70 = 1.75 < 2.00: out; ₱3.00 × 0.70 = 2.10 ≥ 2.00: in
	if TgScore(250, 70) >= 20000 || TgScore(300, 70) < 20000 {
		t.Fatalf("TG-S4 scores %d and %d against the floor 2.00", TgScore(250, 70), TgScore(300, 70))
	}
	// TG-S5 is the day's budget (297.50 + 4.17 = 301.67 > 300.00: not charged),
	// worked in internal/app (TestTgBudgetLastClick).
	// TG-S6 the quality: score 4.6 → E 1.1; city 4% (4 of 100), 800 shows and
	// 40 clicks → (40 + 10) ÷ (800 + 250) = 4.76% → 1.19; the word in a
	// dish's name → R 1.2; q = 1.1 × 1.19 × 1.2 = 1.5708 → 1.57
	e, ok := TgExperience(4.6, false)
	c := TgClickRate(40, 800, 4, 100)
	if !ok || e != 110 || c != 119 || TgQuality(e, c, 120) != 157 {
		t.Fatalf("TG-S6 E %d, C %d, q %d; hand-worked 1.10, 1.19, 1.57", e, c, TgQuality(e, c, 120))
	}
	// the rest of E's table, C with nothing to go on and its bounds, R's distances
	for _, x := range []struct {
		r    float64
		made bool
		e    int
		ok   bool
	}{{4.8, false, 120, true}, {4.7, false, 110, true}, {4.5, false, 110, true}, {4.4, false, 100, true},
		{4.0, false, 100, true}, {3.9, false, 80, true}, {3.5, false, 80, true}, {3.4, false, 0, false}, {5.0, true, 100, true}} {
		if e, ok := TgExperience(x.r, x.made); e != x.e || ok != x.ok {
			t.Fatalf("TG21 score %.1f (made %v): E %d %v, want %d %v", x.r, x.made, e, ok, x.e, x.ok)
		}
	}
	// a new plan 1.00; 0 clicks of 1,000 shown in a 4% city: 10 ÷ 1,250 = 0.8% → 0.2, kept at 0.8;
	// 200 of 1,000: 210 ÷ 1,250 = 16.8% → 4.2, kept at 1.2
	if TgClickRate(0, 0, 4, 100) != 100 || TgClickRate(0, 1000, 4, 100) != 80 || TgClickRate(200, 1000, 4, 100) != 120 || TgClickRate(5, 50, 0, 0) != 100 {
		t.Fatalf("TG22 C: %d %d %d %d", TgClickRate(0, 0, 4, 100), TgClickRate(0, 1000, 4, 100), TgClickRate(200, 1000, 4, 100), TgClickRate(5, 50, 0, 0))
	}
	if TgReachNearby(2000) != 110 || TgReachNearby(2001) != 100 || TgReachNearby(5000) != 100 || TgReachNearby(5001) != 90 {
		t.Fatal("TG23 R at 2 km and 5 km")
	}
	// 4.8 × 1.00 × 1.1 = 1.32; 0.8 × 1.2 × 0.9 = 0.864 → 0.86; 1.1 × 1.05 × 1.1 = 1.2705 → 1.27
	if TgQuality(120, 100, 110) != 132 || TgQuality(80, 120, 90) != 86 || TgQuality(110, 105, 110) != 127 {
		t.Fatalf("TG20 q: %d %d %d", TgQuality(120, 100, 110), TgQuality(80, 120, 90), TgQuality(110, 105, 110))
	}
	// TG-S7 and TG-S9 are who is next, worked in internal/app (TestTgPlaces);
	// TG-S9's price: 3.30 ÷ 1.30 = 2.5385 → 2.54 + 0.01 = 2.55
	if p := TgPrice(TgScore(300, 110), 130, 500, 200); p != 255 {
		t.Fatalf("TG-S9 pays %d, hand-worked 2.55", p)
	}
	// never below the floor: next 1.00 × 1.00 over 1.50 → 0.6667 → 0.67 + 0.01 = 0.68 < 1.00 → 1.00
	if p := TgPrice(TgScore(100, 100), 150, 300, 100); p != 100 {
		t.Fatalf("TG26 floor: %d", p)
	}
	// TG-S11 (the third batch) C of two plans in one city over 14 days:
	// A 40 clicks of 800 shown, B 60 of 1,700; the city 100 of 2,500 = 4%.
	// A: (40 + 10) × 2,500 ÷ (800 × 100 + 10 × 2,500) = 125,000 ÷ 105,000 = 1.1905 → 1.19
	// B: (60 + 10) × 2,500 ÷ (1,700 × 100 + 10 × 2,500) = 175,000 ÷ 195,000 = 0.8974 → 0.90
	if a, b := TgClickRate(40, 800, 100, 2500), TgClickRate(60, 1700, 100, 2500); a != 119 || b != 90 {
		t.Fatalf("TG-S11 C %d and %d, hand-worked 1.19 and 0.90", a, b)
	}
	// TG23 in a search: the words in a good's name 1.2, else 1.0; TG-S12's
	// q: score 4.9 (E 1.2) × C 0.90 × 1.2 = 1.296 → 1.30; only in its
	// search words: 1.2 × 0.90 × 1.0 = 1.08
	if TgReachSearch(true) != 120 || TgReachSearch(false) != 100 {
		t.Fatal("TG23 R in a search")
	}
	if e, _ := TgExperience(4.9, false); TgQuality(e, 90, TgReachSearch(true)) != 130 || TgQuality(e, 90, TgReachSearch(false)) != 108 {
		t.Fatalf("TG-S12 q %d and %d, hand-worked 1.30 and 1.08", TgQuality(e, 90, 120), TgQuality(e, 90, 100))
	}
	// TG24 (TG-S14) the points the owner reads: q × 6, half up, 1 to 10.
	// 1.30 × 6 = 7.8 → 8; 1.32 × 6 = 7.92 → 8; 1.10 × 6 = 6.6 → 7;
	// 1.00 × 6 = 6; 0.90 × 6 = 5.4 → 5; 0.64 × 6 = 3.84 → 4;
	// 1.73 × 6 = 10.38 → 10 (no more than 10); 0.10 × 6 = 0.6 → 1 (no less)
	for q, want := range map[int]int{130: 8, 132: 8, 110: 7, 100: 6, 90: 5, 64: 4, 173: 10, 10: 1} {
		if got := TgPoints(q); got != want {
			t.Fatalf("TG-S14 q %d: %d points, hand-worked %d", q, got, want)
		}
	}
	// TG-S17 (the head office's plan, TG8): 一品湘 3.00 × 1.00 = 300 at the
	// 2nd place, F next 2.50 × 1.10 = 275: 275 ÷ 1.00 = 2.75 + 0.01 = 2.76,
	// no more than the bid 3.00; two paid clicks 2.76 + 2.76 = 5.52
	if p := TgPrice(27500, 100, 300, 100); p != 276 || 2*p != 552 {
		t.Fatalf("TG-S17 pays %d, hand-worked 2.76", p)
	}
	// ---- the plaza's listings (docs/LISTING_ADS_DESIGN.md §7.3–§7.5, §13.1) ----
	// TG-S18 homes for rent in Makati, 12 homes so two places, floor ₱2.00:
	// 嘉华 ₱6.00 × (1.2 × 1.04 × 1.00 = 1.248 → 1.25) = 7.50, 王姐 ₱4.50 ×
	// (1.1 × 1.20 × 1.00 = 1.32) = 5.94, 安居 ₱5.00 × (1.0 × 0.90 × 1.00) = 4.50,
	// 阿杰 ₱3.00 × (0.8 × 0.80 × 1.00 = 0.64) = 1.92 below the floor
	if q := TgQuality(120, 104, 100); q != 125 || TgScore(600, q) != 75000 {
		t.Fatalf("TG-S18 嘉华's q %d, hand-worked 1.25 and 7.50", q)
	}
	if q := TgQuality(110, 120, 100); q != 132 || TgScore(450, q) != 59400 {
		t.Fatalf("TG-S18 王姐's q %d, hand-worked 1.32 and 5.94", q)
	}
	if TgScore(500, TgQuality(100, 90, 100)) != 45000 || TgScore(300, TgQuality(80, 80, 100)) >= 200*100 {
		t.Fatal("TG-S18 安居 4.50, 阿杰 1.92 below the floor 2.00")
	}
	// 嘉华: 5.94 ÷ 1.25 = 4.752 → 4.76 + 0.01 = 4.77; 王姐: 4.50 ÷ 1.32 = 3.4091 → 3.41 + 0.01 = 3.42
	if p := TgPrice(59400, 125, 600, 200); p != 477 {
		t.Fatalf("TG-S18 嘉华 pays %d, hand-worked 4.77", p)
	}
	if p := TgPrice(45000, 132, 450, 200); p != 342 {
		t.Fatalf("TG-S18 王姐 pays %d, hand-worked 3.42", p)
	}
	// TG-S20 one promoter, its best listing (TG88): 嘉华's three at ₱6.00 of
	// q 1.25, 1.10, 0.95 bid with the 1.25 one, the next is 王姐's 5.94 →
	// ₱4.77; its own 1.10 one (6.60) next would be 6.60 ÷ 1.25 = 5.28 → 5.29
	if p := TgPrice(TgScore(600, 110), 125, 600, 200); p != 529 {
		t.Fatalf("TG-S20 the wrong price %d, hand-worked 5.29", p)
	}
	// TG-S22 an ad fits the filters: 阿杰's 3-bedroom ₱52,000 one (6.20) is
	// not in the list, 嘉华 still pays by 王姐's 5.94 (₱4.77), not
	// 6.20 ÷ 1.25 = 4.96 → 4.97
	if p := TgPrice(62000, 125, 600, 200); p != 497 {
		t.Fatalf("TG-S22 the wrong price %d, hand-worked 4.97", p)
	}
	// TG83 E from how complete (TG84): 90 and up 1.2, 75 1.1, 60 1.0, 40 0.8, below 40 none
	for _, x := range []struct {
		score, e int
		ok       bool
	}{{100, 120, true}, {90, 120, true}, {89, 110, true}, {75, 110, true}, {74, 100, true}, {60, 100, true}, {59, 80, true}, {40, 80, true},
		{39, 0, false}, {0, 0, false}} {
		if e, ok := TgListingE(x.score); e != x.e || ok != x.ok {
			t.Fatalf("TG83 complete %d: E %d %v, want %d %v", x.score, e, ok, x.e, x.ok)
		}
	}
	// TG86 R: within 3 km 1.1, to 10 km 1.0, farther 0.9; the words in the title 1.2
	if TgReachListing(3000) != 110 || TgReachListing(3001) != 100 || TgReachListing(10000) != 100 || TgReachListing(10001) != 90 ||
		TgReachTitle(true) != 120 || TgReachTitle(false) != 100 {
		t.Fatal("TG86 R at 3 km and 10 km, in the title")
	}
	// TG-S23 the bid suggested (TG81): 2.40, 3.10, 3.42, 4.77, 5.00 → the
	// median 3.42 (floor 2.00, at most 10.00); only three clicks → 2.00 × 1.5 = 3.00
	if s := TgSuggest([]int64{477, 240, 500, 342, 310}, 200); s != 342 {
		t.Fatalf("TG-S23 suggests %d, hand-worked 3.42", s)
	}
	if s := TgSuggest([]int64{240, 310, 342}, 200); s != 300 {
		t.Fatalf("TG-S23 with three clicks suggests %d, hand-worked 3.00", s)
	}
	// six: 2.40 3.10 [3.42 4.77] 5.00 5.10 → (3.42 + 4.77) ÷ 2 = 4.095 → 4.10;
	// a median below the floor goes up to it, one past five times it down
	if TgSuggest([]int64{240, 310, 342, 477, 500, 510}, 200) != 410 || TgSuggest([]int64{100, 100, 100, 100, 100}, 200) != 200 ||
		TgSuggest([]int64{2000, 2000, 2000, 2000, 2000}, 200) != 1000 || TgSuggest(nil, 50) != 75 {
		t.Fatal("TG81 the even median and the bounds")
	}
	// TG-S19 二手's q: 4 photos 25 + how worn 10 + 42 characters of intro 15
	// + where to meet 15 + 2 good reviews 10 + no price new 0 = 75 → E 1.1;
	// its 12 clicks of 300 shown, the city's 3% (90 of 3,000): (12 + 10) ×
	// 3,000 ÷ (300 × 90 + 10 × 3,000) = 66,000 ÷ 57,000 = 1.1579 → C 1.16;
	// "冰箱" in the title → R 1.2; q = 1.1 × 1.16 × 1.2 = 1.5312 → 1.53
	e19, ok := TgListingE(25 + 10 + 15 + 15 + 10 + 0)
	c19 := TgClickRate(12, 300, 90, 3000)
	if !ok || e19 != 110 || c19 != 116 || TgQuality(e19, c19, TgReachTitle(true)) != 153 {
		t.Fatalf("TG-S19 E %d C %d q %d, hand-worked 1.10, 1.16, 1.53", e19, c19, TgQuality(e19, c19, TgReachTitle(true)))
	}
	// TG-S21 a 推一推's most (TG89): ₱20.00 a day, 3 days, the bid ₱0.80;
	// the day took ₱19.60, this click ₱0.62: 19.60 + 0.62 = 20.22 > 20.00 →
	// not paid, the day stops; ₱0.40 fits (20.00); all of it ₱60.00 at most:
	// begun at noon it runs into a fourth day of the calendar, which took
	// nothing yet, all of it took 59.60: + 0.62 = 60.22 > 60.00, + 0.40 fits
	if TgBoostRoom(1960, 1960, 62, 2000, 3) != "budget" || TgBoostRoom(1960, 1960, 40, 2000, 3) != "" {
		t.Fatal("TG-S21 the day's most: 19.60 + 0.62 over 20.00, 19.60 + 0.40 not")
	}
	if TgBoostRoom(0, 5960, 62, 2000, 3) != "total" || TgBoostRoom(0, 5960, 40, 2000, 3) != "" {
		t.Fatal("TG-S21 the whole's most: 59.60 + 0.62 over 60.00, 59.60 + 0.40 not")
	}
	// TG-S25 招聘 (TG84, TG86): ten jobs by 附近, so the 2nd and 6th places;
	// the floor ₱1.00.
	//   好味餐厅 (a store, ₱3.00): the pay 25 + its shifts and 5 days a week
	//     15 + the district 10 + 31 characters of duties 15 + meals 10 + the
	//     store's cover 10 + 4 applications, 2 of them opened within 48 hours
	//     (half is enough) 15 = 100 → E 1.2; 1.8 km off → R 1.1; C 1.00;
	//     q = 1.2 × 1.00 × 1.1 = 1.32; 3.00 × 1.32 = 3.96
	//   李太太 (a person, ₱2.50): 25 + 15 + 10 + 15 + 10 + no photo 0 + no
	//     application 0 = 75 → E 1.1; 4.2 km → R 1.0; q 1.10; 2.50 × 1.10 = 2.75
	//   阿明 (a person): 25 + the area 10 = 35 → below 40, not promoted
	// 好味 2nd: 2.75 ÷ 1.32 = 2.0833 → 2.09 + 0.01 = ₱2.10; 李太太 6th,
	// nobody after her: the floor ₱1.00
	e25a, okA := TgListingE(25 + 15 + 10 + 15 + 10 + 10 + 15)
	e25b, okB := TgListingE(25 + 15 + 10 + 15 + 10 + 0 + 0)
	_, okC := TgListingE(25 + 10)
	qa, qb := TgQuality(e25a, 100, TgReachListing(1800)), TgQuality(e25b, 100, TgReachListing(4200))
	if !okA || !okB || okC || e25a != 120 || e25b != 110 || qa != 132 || qb != 110 {
		t.Fatalf("TG-S25 E %d %d q %d %d (阿明 %v), hand-worked 1.2 1.1, 1.32 1.10 and 阿明 out", e25a, e25b, qa, qb, okC)
	}
	sa, sb := TgScore(300, qa), TgScore(250, qb)
	if sa != 39600 || sb != 27500 || TgPrice(sb, qa, 300, 100) != 210 || TgPrice(0, qb, 250, 100) != 100 {
		t.Fatalf("TG-S25 scores %d %d, prices %d %d; hand-worked 3.96 2.75, ₱2.10 and the floor ₱1.00", sa, sb, TgPrice(sb, qa, 300, 100),
			TgPrice(0, qb, 250, 100))
	}
	// TG-S26 带来的咨询 (TG99; the asks themselves are counted on the real
	// database, TestTgListingAsks): ten homes to rent, the 2nd and 6th
	// places, the floor ₱2.00; 嘉华 (₱6.00) and 王府 (₱5.00), both complete
	// 100 → E 1.2 and C 1.00: q 1.20 each; 7.20 and 6.00. 嘉华 2nd: 6.00 ÷
	// 1.20 = 5.00 + 0.01 = ₱5.01; 王府 6th, nobody after: ₱2.00
	e26, ok26 := TgListingE(100)
	q26 := TgQuality(e26, 100, 100)
	sj, sw := TgScore(600, q26), TgScore(500, q26)
	if !ok26 || q26 != 120 || sj != 72000 || sw != 60000 || TgPrice(sw, q26, 600, 200) != 501 || TgPrice(0, q26, 500, 200) != 200 {
		t.Fatalf("TG-S26 q %d, scores %d %d, prices %d %d; hand-worked 1.20, 7.20 6.00, ₱5.01 and the floor ₱2.00", q26, sj, sw,
			TgPrice(sw, q26, 600, 200), TgPrice(0, q26, 500, 200))
	}
	// TG-S27 下一名 (TG6, TG26; review bea0966 B50a-3): the 2nd place, the
	// floor ₱1.00, q 1.10 each (E 1.00, C 1.00, R 1.10). 甲 is 1st without
	// ads and bids ₱6.00: 6.60; 乙, 4th, ₱7.00: 7.70; 丙, 5th, ₱3.00: 3.30.
	// 乙 takes it; 甲 would not pay for a place below its own, so the next
	// is 丙: 3.30 ÷ 1.10 = 3.00 + 0.01 = ₱3.01 (which of them is the next:
	// TestTgPlaces and, on the real database, TestR13TgNextIsNotAhead)
	q27 := TgQuality(100, 100, 110)
	s1, s2, s3 := TgScore(600, q27), TgScore(700, q27), TgScore(300, q27)
	if q27 != 110 || s1 != 66000 || s2 != 77000 || s3 != 33000 || TgPrice(s3, q27, 700, 100) != 301 {
		t.Fatalf("TG-S27 q %d, scores %d %d %d, price %d; hand-worked 1.10, 6.60 7.70 3.30, ₱3.01", q27, s1, s2, s3, TgPrice(s3, q27, 700, 100))
	}
	// TG-S29 a bid below the floor (TG17, TG26; review bea0966, the group of
	// B01…-3): ₱0.80 at the floor ₱1.00, q 1.50, so 1.20 by the score. No
	// auction takes it; what the plan's page guesses with is no more than
	// the bid: the next's 0.90 → 0.90 ÷ 1.50 = 0.60 + 0.01 = 0.61, raised to
	// the floor 1.00, held to the bid ₱0.80; nobody next: ₱0.80
	if p, alone := TgPrice(9000, 150, 80, 100), TgPrice(0, 150, 80, 100); p != 80 || alone != 80 {
		t.Fatalf("TG-S29 pays %d and alone %d, hand-worked 0.80 both", p, alone)
	}
}
