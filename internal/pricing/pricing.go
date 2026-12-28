// Package pricing is the one place an order's money is worked out
// (docs/PRICING_REVIEW.md §5). It is a pure function: it reads nothing and
// writes nothing, so the same input always gives the same amounts, and every
// screen that shows or changes an order (quote, order, add-on, void, discount
// at checkout, table bill, refund) prices it here.
//
// Amounts are integers in hundredths of the currency. Rates are basis points
// (1200 = 12%). Rounding is half up, once per amount.
//
// The order of work is fixed (§5.1):
//
//  1. dishes at their price
//  2. discounts on chosen dishes (StageItem)
//  3. discounts on all the dishes: promotions, store coupons (StageOrder)
//  4. the percentage off given at checkout (StageStaff)
//  5. service charge, packaging and delivery fees; discounts on the delivery fee
//  6. tax
//  7. what the platform pays for (StagePlatform)
//  8. a round-off or a typed amount to pay (StageRound)
//  9. cash taken to the smallest unit of the country, when it is taken
//     (StageCash, docs/CASH_CHANGE_DESIGN.md §5.2)
//
// Every discount on dishes is shared out to the dishes it covers, in
// proportion to what each still costs, so that a dish can later be refunded
// for exactly what was paid for it.
package pricing

import (
	"errors"
	"math"
	"math/bits"
	"slices"
	"sort"
	"time"
)

// Stage is where in the order of work an adjustment is taken off.
type Stage int

const (
	StageItem     Stage = iota + 1 // chosen dishes (second at half price, a dish at 20% off)
	StageOrder                     // all the dishes (spend X save Y, store coupons)
	StageStaff                     // the percentage off given at checkout
	StageDelivery                  // the delivery fee (free delivery, delivery coupons)
	StagePlatform                  // paid by the platform, off what is left to pay
	StageRound                     // a round-off or the amount to pay typed in
	StageCash                      // cash taken to the smallest unit (cash_round): off, or added when rounded up
)

// Line is one dish line of the order.
type Line struct {
	Key    string // the caller's id for the line
	Amount int64  // unit price × quantity, options included
}

// Fees are the rates and fees the order was priced with.
type Fees struct {
	TaxRateBP       int
	TaxInclusive    bool
	ServiceChargeBP int
	Packaging       int64
	Delivery        int64
}

// Adjustment is one thing taken off: a promotion, a coupon, a discount at
// checkout or a round-off. Exactly how much is worked out from Amount,
// PercentBP, Cap and Keep and limited to what is left at its stage.
type Adjustment struct {
	Kind     string // promotion, store_threshold, store_free, store_delivery, platform_free, staff_percent, round_off, set_total, ...
	Ref      int64  // the promotion's or coupon's id
	Name     string
	NameEn   string
	FundedBy string // store or platform
	Stage    Stage
	// Amount is a fixed amount off (Stage* except StageRound); for
	// set_total it is the amount to pay, for round_off the amount taken off;
	// for cash_round (StageCash) the amount taken off, less than 0 when the
	// cash was rounded up.
	Amount int64
	// PercentBP takes this share off what is left at the stage (2000 =
	// 20% off). For StageStaff it is instead the share still charged
	// (9000 = 10% off), as the checkout screen sends it.
	PercentBP int
	// Cap limits a percentage (0 = none).
	Cap int64
	// Whole takes all that is left (free delivery, a delivery coupon of 0).
	Whole bool
	// Lines limits an item discount to these lines' keys (StageItem only).
	Lines []string
}

// Applied is an adjustment with what it actually took off.
type Applied struct {
	Adjustment
	Off int64 `json:"off"`
	// PerLine is how Off is shared out over the dish lines (dish stages only).
	PerLine map[string]int64 `json:"per_line,omitempty"`
}

// LineResult is a dish line with its share of everything.
type LineResult struct {
	Key      string `json:"key"`
	Amount   int64  `json:"amount"`
	Discount int64  `json:"discount"` // store-paid discounts on it (item, order, staff stages)
	Net      int64  `json:"net"`      // Amount − Discount
	Service  int64  `json:"service"`  // its share of the service charge
	Tax      int64  `json:"tax"`      // its share of the tax
}

// Totals is the order's bill.
type Totals struct {
	Subtotal         int64
	Packaging        int64
	Delivery         int64
	ServiceCharge    int64
	Tax              int64
	TaxInclusive     bool
	TaxRateBP        int
	GoodsDiscount    int64 // item and order stages
	DeliveryDiscount int64
	StaffDiscount    int64
	PlatformDiscount int64
	RoundOff         int64
	// CashRound is what the cash was rounded by when it was taken (LQ5):
	// taken off, less than 0 when rounded up.
	CashRound int64
	Total     int64
}

// Input is everything needed to price an order.
type Input struct {
	Lines       []Line
	Fees        Fees
	Adjustments []Adjustment
}

// Result is the priced order.
type Result struct {
	Lines   []LineResult
	Applied []Applied
	Totals  Totals
}

// Errors for a round-off or a typed amount that does not fit.
var (
	ErrRoundTooBig = errors.New("the round-off is more than the amount to pay")
	ErrSetTooBig   = errors.New("the amount to pay cannot be more than the bill")
)

// MulDivRound returns a*b/d rounded half up (a, b ≥ 0, d > 0). The product
// is taken in 128 bits, so two large amounts of a currency with big numbers
// (dong, rupiah) do not overflow on the way (review 5b80f72 B01-6); a result
// too big for an int64 is the largest one.
func MulDivRound(a, b, d int64) int64 {
	if a < 0 || b < 0 || d <= 0 {
		return (a*b + d/2) / d
	}
	q, r, ok := mulDivWide(a, b, d)
	if !ok {
		return math.MaxInt64
	}
	if r >= d-d/2 && q < math.MaxInt64 {
		q++
	}
	return q
}

// MulDivFloor returns a*b/d rounded down (a, b ≥ 0, d > 0): the cash part of
// a refund is never rounded up (docs/REFUND_BALANCE_DESIGN.md §6.2). It does
// not overflow on the way either.
func MulDivFloor(a, b, d int64) int64 {
	if a < 0 || b < 0 || d <= 0 {
		return a * b / d
	}
	q, _, ok := mulDivWide(a, b, d)
	if !ok {
		return math.MaxInt64
	}
	return q
}

// mulDivWide is a*b/d and its remainder with the product in 128 bits
// (a, b ≥ 0, d > 0); ok is false when the quotient does not fit an int64.
func mulDivWide(a, b, d int64) (q, r int64, ok bool) {
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	if hi >= uint64(d) {
		return 0, 0, false
	}
	uq, ur := bits.Div64(hi, lo, uint64(d))
	if uq > math.MaxInt64 {
		return 0, 0, false
	}
	return int64(uq), int64(ur), true
}

// Price works an order out. Adjustments of one stage are taken in the order
// given; stages always go in their fixed order.
func Price(in Input) (Result, error) {
	n := len(in.Lines)
	left := make([]int64, n) // what each line still costs
	res := Result{Lines: make([]LineResult, n)}
	var sub int64
	for i, l := range in.Lines {
		left[i] = max(l.Amount, 0)
		sub += left[i]
		res.Lines[i] = LineResult{Key: l.Key, Amount: left[i]}
	}
	t := Totals{Subtotal: sub, Packaging: in.Fees.Packaging, Delivery: in.Fees.Delivery,
		TaxInclusive: in.Fees.TaxInclusive, TaxRateBP: in.Fees.TaxRateBP}

	byStage := func(s Stage) []int {
		var idx []int
		for i, a := range in.Adjustments {
			if a.Stage == s {
				idx = append(idx, i)
			}
		}
		return idx
	}
	applied := make([]Applied, len(in.Adjustments))
	for i, a := range in.Adjustments {
		applied[i] = Applied{Adjustment: a}
	}

	// stages 2 to 4: the dishes
	for _, s := range []Stage{StageItem, StageOrder, StageStaff} {
		for _, i := range byStage(s) {
			a := in.Adjustments[i]
			cover := make([]bool, n)
			var base int64
			for j := range in.Lines {
				if s != StageItem || len(a.Lines) == 0 || contains(a.Lines, in.Lines[j].Key) {
					cover[j] = true
					base += left[j]
				}
			}
			var off int64
			switch {
			case s == StageStaff:
				if a.PercentBP > 0 {
					off = base - MulDivRound(base, int64(a.PercentBP), 10000)
				}
			case a.Whole:
				off = base
			case a.PercentBP > 0:
				off = MulDivRound(base, int64(a.PercentBP), 10000)
				if a.Cap > 0 {
					off = min(off, a.Cap)
				}
			default:
				off = a.Amount
			}
			off = min(max(off, 0), base)
			per := Share(off, left, cover)
			applied[i].Off, applied[i].PerLine = off, map[string]int64{}
			for j, v := range per {
				if v != 0 {
					left[j] -= v
					res.Lines[j].Discount += v
					applied[i].PerLine[in.Lines[j].Key] += v
				}
			}
			if s == StageStaff {
				t.StaffDiscount += off
			} else {
				t.GoodsDiscount += off
			}
		}
	}

	// stage 5: delivery fee discounts
	shipLeft := max(in.Fees.Delivery, 0)
	for _, i := range byStage(StageDelivery) {
		a := in.Adjustments[i]
		off := a.Amount
		if a.Whole {
			off = shipLeft
		}
		off = min(max(off, 0), shipLeft)
		shipLeft -= off
		applied[i].Off = off
		t.DeliveryDiscount += off
	}

	// stages 5 and 6: service charge and tax, worked out on the whole and
	// then shared out to the lines
	var goods int64
	for j := range left {
		goods += left[j]
		res.Lines[j].Net = left[j]
	}
	t.ServiceCharge = MulDivRound(goods, int64(in.Fees.ServiceChargeBP), 10000)
	base := goods + t.Packaging + t.ServiceCharge
	rate := int64(in.Fees.TaxRateBP)
	if in.Fees.TaxInclusive {
		t.Tax = MulDivRound(base, rate, 10000+rate)
	} else {
		t.Tax = MulDivRound(base, rate, 10000)
	}
	all := make([]bool, n)
	for j := range all {
		all[j] = true
	}
	for j, v := range Share(t.ServiceCharge, left, all) {
		res.Lines[j].Service = v
	}
	// the tax is shared over the lines (with their service) and the packaging
	w := make([]int64, n+1)
	for j := range left {
		w[j] = left[j] + res.Lines[j].Service
	}
	w[n] = t.Packaging
	cov := append(append([]bool{}, all...), true)
	for j, v := range Share(t.Tax, w, cov)[:n] {
		res.Lines[j].Tax = v
	}

	t.Total = sub + t.Packaging + t.Delivery + t.ServiceCharge - t.GoodsDiscount - t.StaffDiscount - t.DeliveryDiscount
	if !in.Fees.TaxInclusive {
		t.Total += t.Tax
	}

	// stage 7: the platform's part
	for _, i := range byStage(StagePlatform) {
		off := min(max(in.Adjustments[i].Amount, 0), t.Total)
		applied[i].Off = off
		t.PlatformDiscount += off
		t.Total -= off
	}

	// stage 8: round-off or the amount to pay
	for _, i := range byStage(StageRound) {
		a := in.Adjustments[i]
		var off int64
		if a.Kind == "set_total" {
			if a.Amount > t.Total {
				return res, ErrSetTooBig
			}
			off = t.Total - max(a.Amount, 0)
		} else {
			if a.Amount > t.Total {
				return res, ErrRoundTooBig
			}
			off = max(a.Amount, 0)
		}
		applied[i].Off = off
		t.RoundOff += off
		t.Total -= off
	}

	// stage 9: the cash taken to the smallest unit, either way (LQ5)
	for _, i := range byStage(StageCash) {
		off := in.Adjustments[i].Amount
		if off > t.Total {
			return res, ErrRoundTooBig
		}
		applied[i].Off = off
		t.CashRound += off
		t.Total -= off
	}

	res.Applied = applied
	res.Totals = t
	return res, nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Share splits amount over the covered weights in proportion, by the largest
// remainder, so that the parts always add up to amount and none is more than
// its weight. Uncovered or zero weights get nothing.
func Share(amount int64, weights []int64, cover []bool) []int64 {
	out := make([]int64, len(weights))
	var total int64
	for i, w := range weights {
		if cover[i] && w > 0 {
			total += w
		}
	}
	if amount <= 0 || total <= 0 {
		return out
	}
	amount = min(amount, total)
	type rem struct {
		i int
		r int64
	}
	var rems []rem
	var given int64
	for i, w := range weights {
		if !cover[i] || w <= 0 {
			continue
		}
		q, r := mulDiv(amount, w, total)
		out[i] = q
		given += q
		rems = append(rems, rem{i, r})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for k := 0; given < amount; k++ {
		i := rems[k%len(rems)].i
		if out[i] < weights[i] {
			out[i]++
			given++
		}
	}
	return out
}

// mulDiv returns a*b/d and its remainder without overflowing (a, b ≥ 0, d > 0, a ≤ d).
func mulDiv(a, b, d int64) (int64, int64) {
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	q, r := bits.Div64(hi, lo, uint64(d))
	return int64(q), int64(r)
}

// PlatformPrice is a dish's price on a delivery platform worked out from the
// store's own price (docs/ORDER_TYPES_DESIGN.md §6): the price with the
// markup, rounded half up to the step (cents; 0 rounds to the cent). It is
// rounded once, from the exact amount, so 202.495 with a step of 1.00 is
// 202.00, not 202.50 and then 203.00.
func PlatformPrice(price int64, markupBP int, step int64) int64 {
	if step <= 0 {
		step = 1
	}
	return MulDivRound(price, int64(10000+markupBP), 10000*step) * step
}

// Commission is what a delivery platform charges on base at rateBP (3000 is
// 30%), rounded half up to the cent (docs/ORDER_TYPES_DESIGN.md §9.1). It is
// a cost of the store, not part of what the customer pays. A person's
// commission on a line's base (BK5) is worked out the same way.
func Commission(base int64, rateBP int) int64 {
	if base <= 0 || rateBP <= 0 {
		return 0
	}
	return MulDivRound(base, int64(rateBP), 10000)
}

// StaffBases is what each line of a paid order really brought in, the base
// of its person's commission (rule BK5, docs/BOOKING_DESIGN.md §12): its net
// (after promotions, coupons and the percentage off at checkout), less its
// tax when prices include tax, less its share of the round-off or typed
// amount at checkout, shared over the nets like any order discount. It
// returns the bases and those shares.
func StaffBases(nets, taxes []int64, roundOff int64, taxInclusive bool) (bases, shares []int64) {
	weights := make([]int64, len(nets))
	all := make([]bool, len(nets))
	for i, n := range nets {
		weights[i], all[i] = max(0, n), true
	}
	shares = Share(roundOff, weights, all)
	bases = make([]int64, len(nets))
	for i, n := range nets {
		tax := taxes[i]
		if !taxInclusive {
			tax = 0
		}
		bases[i] = n - tax - shares[i]
	}
	return bases, shares
}

// CardShare is the principal one use of a session card takes (rule BK6):
// what is left of its price over the uses left, rounded up to the cent; the
// last use takes the rest, so the uses add up to the price exactly.
func CardShare(principal int64, usesLeft int) int64 {
	if usesLeft <= 1 {
		return principal
	}
	return (principal + int64(usesLeft) - 1) / int64(usesLeft)
}

// BlockPlan is how a place charged by the time it is used (rule G6:
// billiard tables, karaoke rooms, courts) is charged: blocks of BlockMin
// minutes, at Price, or PeakPrice when a block starts in peak hours (Peak
// says which); a last, short block of at most GraceMin minutes is not
// charged; once used for more than GraceMin minutes, at least MinBlocks
// blocks are.
type BlockPlan struct {
	BlockMin  int
	Price     int64
	PeakPrice int64
	GraceMin  int
	MinBlocks int
	Peak      func(time.Time) bool
}

// Block is one block of a timed stretch: when it starts, and its price.
type Block struct {
	Start time.Time
	Peak  bool
	Price int64
}

// BlockGroup is blocks of the same price, one line of the bill.
type BlockGroup struct {
	Peak  bool
	Price int64
	Count int
}

// SplitBlocks cuts a stretch from start to end into the blocks it is
// charged (rule G6). The time used is whole minutes, seconds dropped. Blocks
// run from start, BlockMin minutes each; the last one, when short, is
// charged only if longer than GraceMin minutes. A stretch of at most
// GraceMin minutes is not charged at all (a table opened by mistake); a
// longer one is charged at least MinBlocks blocks, the extra ones going on
// after the time used. Each block costs what it costs at the moment it
// starts. It returns the minutes used and the blocks.
func SplitBlocks(start, end time.Time, p BlockPlan) (int, []Block) {
	minutes := 0
	if end.After(start) {
		minutes = int(end.Sub(start) / time.Minute)
	}
	if p.BlockMin <= 0 || minutes <= p.GraceMin {
		return minutes, nil
	}
	n := minutes / p.BlockMin
	if rest := minutes % p.BlockMin; rest > p.GraceMin {
		n++
	}
	n = max(n, p.MinBlocks)
	blocks := make([]Block, n)
	for i := range blocks {
		at := start.Add(time.Duration(i*p.BlockMin) * time.Minute)
		peak := p.Peak != nil && p.Peak(at)
		price := p.Price
		if peak {
			price = p.PeakPrice
		}
		blocks[i] = Block{Start: at, Peak: peak, Price: price}
	}
	return minutes, blocks
}

// GroupBlocks puts blocks of the same price together, in the order they
// first come: "台费（平时 30 分钟）× 2".
func GroupBlocks(blocks []Block) []BlockGroup {
	out := []BlockGroup{}
	for _, b := range blocks {
		i := slices.IndexFunc(out, func(g BlockGroup) bool { return g.Peak == b.Peak && g.Price == b.Price })
		if i < 0 {
			out = append(out, BlockGroup{Peak: b.Peak, Price: b.Price})
			i = len(out) - 1
		}
		out[i].Count++
	}
	return out
}

// ChangeFor is the change the store gives the rider for one order paid in
// cash at the door (docs/RIDER_FINISH_DESIGN.md §4.1, rule PS8): due is what
// is to take there (rounded as cash is, LQ4). The customer said what they
// will pay with (tender, LQ7) and it covers due: that less due. Otherwise a
// guess (guess true): due made up to the smallest whole number of any note
// customers usually hold (big, from the country's cash table once the
// platform checked it), less due. No such notes, nothing is worked out (the
// desk types it). Nothing to take, nothing to give.
// ₱380 with ₱500 and ₱1,000 notes → ₱500, 120; ₱620 → ₱1,000, 380; ₱1,240 → ₱1,500, 260.
func ChangeFor(due int64, tender *int64, big []int64) (change int64, guess bool) {
	if due <= 0 {
		return 0, false
	}
	if tender != nil && *tender >= due {
		return *tender - due, false
	}
	best := int64(0)
	for _, b := range big {
		if b <= 0 {
			continue
		}
		if up := (due + b - 1) / b * b; best == 0 || up < best {
			best = up
		}
	}
	if best == 0 {
		return 0, false
	}
	return best - due, true
}

// FailKept splits what the store keeps of a failed delivery it closes, the
// customer's fault (docs/DELIVERY_FAIL_DESIGN.md §8, rule SB3): kept comes
// out of what was paid in advance first (prepaid), then out of the store
// balance (credit). kp is the part kept of what was paid in advance, kc of
// the balance; the balance gets credit − kc back at once, and prepaid − kp
// is to go back the way it was paid (P6). ok is false when kept is below 0
// or more than was paid.
// ₱200 of ₱380 paid by GCash → 200, 0 (₱180 to give back); ₱100 of ₱380
// from the balance → 0, 100 (₱280 back into it); ₱200 of ₱100 balance +
// ₱280 GCash → 200, 0 (the ₱100 back, ₱80 to give back).
func FailKept(kept, prepaid, credit int64) (kp, kc int64, ok bool) {
	prepaid, credit = max(0, prepaid), max(0, credit)
	if kept < 0 || kept > prepaid+credit {
		return 0, 0, false
	}
	kp = min(kept, prepaid)
	return kp, kept - kp, true
}

// DeskCredit is what a customer's store balance pays of an order the staff
// place for them, as it is placed (docs/BALANCE_FIRST_DESIGN.md §4.6, Q3,
// Q8): as much as the balance holds, up to the total, and on the customer's
// standing yes no more than its cap an order (cap 0: no cap). The rest is
// collected at the door or the counter.
// ₱415.50 with ₱270.00 held → 270.00 (145.50 to collect); a cap of ₱200.00 →
// 200.00 (215.50); ₱500.00 held → 415.50 (nothing).
func DeskCredit(total, balance, cap int64) int64 {
	pays := max(0, min(total, balance))
	if cap > 0 {
		pays = min(pays, cap)
	}
	return pays
}

// CashRound is what cash of due is rounded by to the smallest unit of the
// country's money (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4): down, the part
// below the unit taken off; nearest, below half of it taken off and from half
// up the rest added (a negative amount); none (or no unit), nothing.
// ₱390.10 by ₱1 down → 0.10; RM23.47 by 5 sen nearest → 0.02, RM23.48 → −0.02.
func CashRound(due, unit int64, mode string) int64 {
	if due <= 0 || unit <= 1 {
		return 0
	}
	r := due % unit
	switch mode {
	case "down":
		return r
	case "nearest":
		if 2*r < unit {
			return r
		}
		return r - unit
	}
	return 0
}

// The ways the change of a note is given (docs/CHANGE_TO_BALANCE_DESIGN.md
// §4.2): the rider gives it all back in cash, it all goes into the
// customer's balance at the store, or the notes back and the rest stored.
const (
	ChangeCash   = "cash"
	ChangeCredit = "credit"
	ChangeNotes  = "notes"
)

// notesDP is how far the notes are tried one amount at a time, in units of
// what they all divide by; no country's cash table comes near it, but one
// typed wrong may be past it (notesFar).
const notesDP = 1_000_000

// NotesUpTo is the most that can be given in the notes (each as many times
// as wanted) without going over amount: ₱137 in notes of ₱50 and up is ₱100,
// S$3.30 in notes of S$2 and S$5 is S$2, ¥620 in notes of ¥1,000 and up is 0.
func NotesUpTo(amount int64, notes []int64) int64 {
	var ns []int64
	for _, n := range notes {
		if n > 0 && n <= amount {
			ns = append(ns, n)
		}
	}
	if amount <= 0 || len(ns) == 0 {
		return 0
	}
	slices.Sort(ns)
	g := ns[0]
	for _, n := range ns[1:] {
		g = gcd(g, n)
	}
	units, lo, hi := amount/g, ns[0]/g, ns[len(ns)-1]/g
	// from (lo−1)(hi−1) units up, every whole number of units is made
	// (Schur's bound on the Frobenius number)
	if lo == 1 || units/(hi-1) >= lo-1 {
		return units * g
	}
	if hi > notesDP {
		for i := range ns {
			ns[i] /= g
		}
		return notesFar(units, ns) * g
	}
	// whole biggest notes first while it is too far to try one by one
	var base int64
	if units > notesDP {
		k := (units-notesDP)/hi + 1
		base, units = k*hi, units-k*hi
	}
	can := make([]bool, units+1)
	can[0] = true
	best := int64(0)
	for u := int64(1); u <= units; u++ {
		for _, n := range ns {
			if s := n / g; s <= u && can[u-s] {
				can[u], best = true, u
				break
			}
		}
	}
	return (base + best) * g
}

// notesFar is NotesUpTo where the biggest note is too big to try the amounts
// one by one, as when a note of a country's table was typed with zeros too
// many (review d70f746 B01…-8: it asked for a table of less than nothing).
// ns are sorted, in units they divide by. For every remainder by the
// smallest note, the least the other notes make with it: from there on every
// amount with that remainder is made. Where the smallest is itself past
// notesDP, how many of each are tried (notesFew).
func notesFar(units int64, ns []int64) int64 {
	lo := ns[0]
	if lo > notesDP {
		return notesFew(units, ns)
	}
	const none = math.MaxInt64
	least := make([]int64, lo)
	for i := range least {
		least[i] = none
	}
	least[0] = 0
	for _, n := range ns[1:] {
		// round each cycle of the remainders this note leads through, twice:
		// the second time from its least
		apart := gcd(lo, n)
		for start := range apart {
			for r, i := start, int64(0); i < 2*(lo/apart); i++ {
				next := (r + n) % lo
				if at := least[r]; at != none && at+n <= units && at+n < least[next] {
					least[next] = at + n
				}
				r = next
			}
		}
	}
	best := int64(0)
	for _, at := range least {
		if at <= units {
			best = max(best, units-(units-at)%lo)
		}
	}
	return best
}

// notesFew is notesFar where even the smallest note is past notesDP: few of
// them fit into any amount, so how many of each is tried, the biggest first
// and the most of it first. (The biggest that fit, one after another, left
// 1,000,001 of 4,000,002 that two of the smaller make to the last cent, and
// the store gave that much change too little, review bea0966 B01…B08-2.) It
// stops at the first that is exact, and after notesDP tries at the best one
// found.
func notesFew(units int64, ns []int64) int64 {
	var best int64
	tries := notesDP
	var try func(i int, got int64)
	try = func(i int, got int64) {
		n := ns[i]
		if i == 0 {
			best = max(best, got+(units-got)/n*n)
			tries--
			return
		}
		for k := (units - got) / n; k >= 0 && best < units && tries > 0; k-- {
			try(i-1, got+k*n)
		}
	}
	try(len(ns)-1, 0)
	return best
}

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// ChangeSplit is how the change of a note is given (rule LQ14): back is
// what the rider gives back in cash, store what goes into the customer's
// balance at the store. cash: all of it back. credit: all of it stored.
// notes: the most the country's notes make of it back, the rest stored.
// Any other way is cash.
// ₱570 → cash 570, 0; credit 0, 570; notes (₱50 and up) 550, 20.
func ChangeSplit(change int64, to string, notes []int64) (back, store int64) {
	if change <= 0 {
		return 0, 0
	}
	switch to {
	case ChangeCredit:
		return 0, change
	case ChangeNotes:
		back = NotesUpTo(change, notes)
		return back, change - back
	}
	return change, 0
}

// ChangeMax is the most one order may store of its change (rule LQ14,
// Q4): set, what the platform set for the country; 0, the biggest note
// less the smallest unit of cash (₱1,000 − ₱1 = ₱999): more than a note of
// change is a top-up, not change. No notes: nothing.
func ChangeMax(set int64, notes []int64, unit int64) int64 {
	if set > 0 {
		return set
	}
	if len(notes) == 0 {
		return 0
	}
	return max(0, slices.Max(notes)-max(unit, 1))
}
