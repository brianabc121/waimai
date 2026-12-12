package pricing

// Chain stores (docs/CHAIN_DESIGN.md §7.4, rule LS1 of docs/PRICING_CHECK.md
// §2.2h): what a store sells a head office good for. The head office's price
// goes through the price plan of the store's group, and the store may then
// set its own price within what the head office allows. Only whole minor
// units, no floats.

// PlanPrice is the store's plan price for a good: the head office's price hq
// moved by the plan's percentage pctBP (hundredths of a percent: +1500 is
// +15%, -500 is −5%) and rounded up to a multiple of roundTo minor units
// (1: not rounded; 500: up to ₱5). A price written for the good in the plan
// (fixed) is taken as it is. A store with no plan has pctBP 0 and roundTo 1,
// so it sells at the head office's price.
func PlanPrice(hq, pctBP, roundTo int64, fixed *int64) int64 {
	if fixed != nil {
		return *fixed
	}
	if roundTo < 1 {
		roundTo = 1
	}
	num := hq * (10000 + pctBP) // in ten-thousandths of a minor unit
	if num <= 0 {
		return 0
	}
	den := 10000 * roundTo
	return (num + den - 1) / den * roundTo
}

// PriceRange is what a store may set its own price to when the head office
// allows ±rangeBP of the plan price (1000 is ±10%): from low to high, both
// included; low is rounded up and high down to whole minor units.
func PriceRange(plan, rangeBP int64) (low, high int64) {
	low = (plan*(10000-rangeBP) + 9999) / 10000
	if low < 0 {
		low = 0
	}
	high = plan * (10000 + rangeBP) / 10000
	return low, high
}

// LocalPriceOK says whether a store's own price may stand under the head
// office's rule: "locked" allows none, "range" allows PriceRange of the plan
// price, "free" any price from 0.
func LocalPriceOK(rule string, plan, rangeBP, local int64) bool {
	switch rule {
	case "free":
		return local >= 0
	case "range":
		low, high := PriceRange(plan, rangeBP)
		return local >= low && local <= high
	}
	return false
}
