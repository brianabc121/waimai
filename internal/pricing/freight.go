package pricing

import (
	"errors"
	"math/bits"
)

// Freight is what a consolidated parcel shipment's boxes cost to send on a
// line (docs/PARCEL_DESIGN.md §10, rules JY1–JY5): the chargeable weight of
// each box, of the shipment, the freight and the surcharge for boxes over the
// line's weight or length. It is a pure function like Price: weights are
// whole grams, lengths whole centimetres, amounts hundredths of the currency.
//
// The freight, the surcharge, the fixed fee, the extras, the storage fee and
// the insurance become fee lines of the order (line_kind 'fee'); the pricing
// engine then prices them like any lines. Nothing here is a stage of it.

// The ways a line charges (JY3–JY5).
const (
	CalcFirstExtra = "first_extra" // first weight + each extra step
	CalcTiers      = "tiers"       // the whole shipment at the price per kg of its tier
	CalcVolume     = "volume"      // per cubic metre
)

// CCPerStep is what a shipment's volume is rounded up to: 0.01 m³ (JY5).
const CCPerStep = 10000

// Tier is one tier of a line's price per kilogram: up to UpToG grams (0 =
// above the tier before, without end), PerKg a kilogram.
type Tier struct {
	UpToG int64 `json:"upto_g"`
	PerKg int64 `json:"per_kg"`
}

// LinePlan is how a line charges, as the line's snapshot keeps it.
type LinePlan struct {
	Calc string `json:"calc"`
	// Divisor turns cm³ into volume weight: kg = cm³ ÷ Divisor; 0 = only the
	// actual weight counts (免抛).
	Divisor int64 `json:"divisor"`
	// StepG is what each box's chargeable weight is rounded up to (100, 500,
	// 1000 g); MinG the least a shipment is charged for.
	StepG int64 `json:"step_g"`
	MinG  int64 `json:"min_g"`
	// first_extra: FirstG at FirstPrice, then each ExtraG (or part) at ExtraPrice.
	FirstG     int64 `json:"first_g"`
	FirstPrice int64 `json:"first_price"`
	ExtraG     int64 `json:"extra_g"`
	ExtraPrice int64 `json:"extra_price"`
	// tiers: in order of UpToG, the last without end (UpToG 0).
	Tiers []Tier `json:"tiers"`
	// volume: a cubic metre at CbmPrice; MinCC the least volume charged (cm³).
	CbmPrice int64 `json:"cbm_price"`
	MinCC    int64 `json:"min_cc"`
	// A box heavier than OverG grams or with a side longer than OverCm pays
	// OverFee once (0 = no such limit).
	OverG   int64 `json:"over_g"`
	OverCm  int64 `json:"over_cm"`
	OverFee int64 `json:"over_fee"`
	// No box may weigh more than MaxG or have a side longer than MaxCm (0 = no limit).
	MaxG  int64 `json:"max_g"`
	MaxCm int64 `json:"max_cm"`
}

// Box is one box of a shipment, as measured: its weight and three sides,
// each rounded up to a whole centimetre.
type Box struct {
	WeightG int64 `json:"weight_g"`
	L       int64 `json:"l"`
	W       int64 `json:"w"`
	H       int64 `json:"h"`
}

// BoxCharge is a box as charged.
type BoxCharge struct {
	CC      int64 `json:"cc"`       // its volume, cm³
	VolumeG int64 `json:"volume_g"` // its volume weight (0 when the line has no divisor)
	ChargeG int64 `json:"charge_g"` // the larger of the two, rounded up to the line's step
	Over    bool  `json:"over"`     // over the line's weight or length: pays the surcharge
	TooBig  bool  `json:"too_big"`  // over the line's limit: cannot go on it
}

// FreightResult is what a shipment's boxes cost on a line.
type FreightResult struct {
	Boxes []BoxCharge `json:"boxes"`
	// ChargeG is the shipment's chargeable weight: the boxes' added, at
	// least the line's minimum (JY2). CC is its volume rounded up to
	// 0.01 m³, at least the minimum (JY5; volume lines only).
	ChargeG int64 `json:"charge_g"`
	CC      int64 `json:"cc"`
	// Tier is the tier the shipment fell in (tiers lines), 1-based.
	Tier      int   `json:"tier,omitempty"`
	Freight   int64 `json:"freight"`
	OverBoxes int   `json:"over_boxes"`
	Surcharge int64 `json:"surcharge"`
	// TooBig says a box is over the line's limits.
	TooBig bool `json:"too_big"`
}

var (
	ErrNoBoxes  = errors.New("a shipment needs at least one box")
	ErrBadBox   = errors.New("a box needs a weight and three sides")
	ErrBadPlan  = errors.New("the line's prices are incomplete")
	ErrTooLarge = errors.New("the numbers are too large")
)

// ceilDiv is ⌈a ÷ b⌉ for a ≥ 0, b > 0.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// roundHalf is a × b ÷ c rounded half up, for a, b ≥ 0 and c > 0, without overflow.
func roundHalf(a, b, c int64) (int64, error) {
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	lo, carry := bits.Add64(lo, uint64(c/2), 0)
	hi += carry
	if hi >= uint64(c) {
		return 0, ErrTooLarge
	}
	q, _ := bits.Div64(hi, lo, uint64(c))
	if q > 1<<62 {
		return 0, ErrTooLarge
	}
	return int64(q), nil
}

// Valid says the plan can price a shipment.
func (p LinePlan) Valid() error {
	if p.StepG <= 0 || p.MinG < 0 || p.Divisor < 0 || p.OverG < 0 || p.OverCm < 0 || p.OverFee < 0 || p.MaxG < 0 || p.MaxCm < 0 {
		return ErrBadPlan
	}
	switch p.Calc {
	case CalcFirstExtra:
		if p.FirstG <= 0 || p.ExtraG <= 0 || p.FirstPrice < 0 || p.ExtraPrice < 0 {
			return ErrBadPlan
		}
	case CalcTiers:
		if len(p.Tiers) == 0 {
			return ErrBadPlan
		}
		var last int64
		for i, t := range p.Tiers {
			end := i == len(p.Tiers)-1
			if t.PerKg < 0 || (end && t.UpToG != 0) || (!end && t.UpToG <= last) {
				return ErrBadPlan
			}
			last = t.UpToG
		}
	case CalcVolume:
		if p.CbmPrice < 0 || p.MinCC < 0 {
			return ErrBadPlan
		}
	default:
		return ErrBadPlan
	}
	return nil
}

// ChargeBox is one box as charged on the plan (JY1, JY6).
func (p LinePlan) ChargeBox(b Box) (BoxCharge, error) {
	if b.WeightG <= 0 || b.L <= 0 || b.W <= 0 || b.H <= 0 || b.L > 1000 || b.W > 1000 || b.H > 1000 || b.WeightG > 10_000_000 {
		return BoxCharge{}, ErrBadBox
	}
	c := BoxCharge{CC: b.L * b.W * b.H}
	if p.Divisor > 0 {
		c.VolumeG = ceilDiv(c.CC*1000, p.Divisor)
	}
	c.ChargeG = ceilDiv(max(b.WeightG, c.VolumeG), p.StepG) * p.StepG
	long := max(b.L, b.W, b.H)
	c.Over = (p.OverG > 0 && b.WeightG > p.OverG) || (p.OverCm > 0 && long > p.OverCm)
	c.TooBig = (p.MaxG > 0 && b.WeightG > p.MaxG) || (p.MaxCm > 0 && long > p.MaxCm)
	return c, nil
}

// Freight prices boxes on the plan (JY1–JY6).
func Freight(p LinePlan, boxes []Box) (FreightResult, error) {
	if err := p.Valid(); err != nil {
		return FreightResult{}, err
	}
	if len(boxes) == 0 {
		return FreightResult{}, ErrNoBoxes
	}
	if len(boxes) > 200 {
		return FreightResult{}, ErrTooLarge
	}
	r := FreightResult{Boxes: make([]BoxCharge, 0, len(boxes))}
	var cc int64
	for _, b := range boxes {
		c, err := p.ChargeBox(b)
		if err != nil {
			return FreightResult{}, err
		}
		r.Boxes = append(r.Boxes, c)
		// JY2: each box rounded on its own, then added
		r.ChargeG += c.ChargeG
		cc += c.CC
		if c.Over {
			r.OverBoxes++
		}
		r.TooBig = r.TooBig || c.TooBig
	}
	r.ChargeG = max(r.ChargeG, p.MinG)
	switch p.Calc {
	case CalcFirstExtra:
		// JY3
		r.Freight = p.FirstPrice
		if r.ChargeG > p.FirstG {
			// the units times their price, too large said so as the
			// other two ways of charging do (review 21f1e0c B01-7: it
			// wrapped around to some other amount)
			extra, err := roundHalf(ceilDiv(r.ChargeG-p.FirstG, p.ExtraG), p.ExtraPrice, 1)
			if err != nil {
				return FreightResult{}, err
			}
			r.Freight += extra
		}
	case CalcTiers:
		// JY4: the whole shipment at its tier's price, rounded once
		for i, t := range p.Tiers {
			if t.UpToG == 0 || r.ChargeG <= t.UpToG {
				r.Tier = i + 1
				f, err := roundHalf(r.ChargeG, t.PerKg, 1000)
				if err != nil {
					return FreightResult{}, err
				}
				r.Freight = f
				break
			}
		}
	case CalcVolume:
		// JY5
		r.CC = max(ceilDiv(cc, CCPerStep)*CCPerStep, p.MinCC)
		f, err := roundHalf(r.CC, p.CbmPrice, 1_000_000)
		if err != nil {
			return FreightResult{}, err
		}
		r.Freight = f
	}
	r.Surcharge = int64(r.OverBoxes) * p.OverFee
	return r, nil
}

// TierDips are the tiers' ends past which a little more weight costs less
// (JY4, sample JY-S3 (b)): the shop is warned, nothing is refused. Each is the
// end of the cheaper-past tier, in grams.
func (p LinePlan) TierDips() []int64 {
	out := []int64{}
	if p.Calc != CalcTiers || p.Valid() != nil {
		return out
	}
	for i := 0; i+1 < len(p.Tiers); i++ {
		end := p.Tiers[i].UpToG
		at, _ := roundHalf(end, p.Tiers[i].PerKg, 1000)
		past, _ := roundHalf(end+p.StepG, p.Tiers[i+1].PerKg, 1000)
		if past < at {
			out = append(out, end)
		}
	}
	return out
}

// StorageDays is how many days past the free ones each parcel stayed (JY7):
// days are calendar days on the warehouse's clock, from the day it came in
// to the day packing was asked for.
func StorageDays(days []int, free int) int {
	n := 0
	for _, d := range days {
		n += max(0, d-free)
	}
	return n
}

// Insurance is what insuring declared costs at rateBP, never less than least
// (JY8): rounded half up, once.
func Insurance(declared int64, rateBP int, least int64) (int64, error) {
	if declared < 0 || rateBP < 0 || least < 0 {
		return 0, ErrBadPlan
	}
	f, err := roundHalf(declared, int64(rateBP), 10000)
	if err != nil {
		return 0, err
	}
	return max(f, least), nil
}

// Convert is an amount in one currency in another at rate (how much of the
// other one unit of the first is, in thousandths: 7.5 = 7500), rounded half
// up once. Both amounts are hundredths.
func Convert(amount, rateMilli int64) (int64, error) {
	if amount < 0 || rateMilli < 0 {
		return 0, ErrBadPlan
	}
	return roundHalf(amount, rateMilli, 1000)
}

// ClaimSuggest is what a store is offered to pay for parcels lost or
// damaged on the way (JY12): insured, what they were declared at; not
// insured, the shipment's freight times the line's multiple, never more
// than what they were declared at. Declared is in the store's currency; 0
// is nothing declared, and then nothing caps it.
func ClaimSuggest(insured bool, declared, freight int64, times int) (int64, error) {
	if declared < 0 || freight < 0 || times < 0 {
		return 0, ErrBadPlan
	}
	if insured {
		return declared, nil
	}
	s, err := roundHalf(freight, int64(times), 1)
	if err != nil {
		return 0, err
	}
	if declared > 0 && s > declared {
		return declared, nil
	}
	return s, nil
}

// LevelFreight is a member's freight at their level's price (JY13, 快递集运
// 第四批): the line's freight times the level's rate (9700 = 97% of it),
// rounded half up once. A rate of 10000 (or 0: no level) is the freight
// itself. Only the freight line is priced so: surcharges, fixed fees,
// extras, storage and insurance are not.
func LevelFreight(freight int64, rateBP int) (int64, error) {
	if freight < 0 || rateBP < 0 || rateBP > 10000 {
		return 0, ErrBadPlan
	}
	if rateBP == 0 || rateBP == 10000 {
		return freight, nil
	}
	return roundHalf(freight, int64(rateBP), 10000)
}
