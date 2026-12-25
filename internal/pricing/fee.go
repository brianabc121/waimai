package pricing

// The platform's fee on an order (docs/PLATFORM_FEE_DESIGN.md §4.2, rules
// FW3–FW5 of docs/PRICING_CHECK.md): a share of what the store sold on it.
// It is the store's cost, owed to the platform; nothing the customer pays
// changes by it.

// FeeBase is what the platform's fee is worked out on (FW4): the dishes,
// the packaging and the service charge, less what the store itself took off
// them: its discounts on the dishes, the percentage off and the round-off at
// checkout, and what the cash was rounded by. The delivery fee and a tax
// added on top are no part of it; what the platform paid of the order is
// (the store is paid that back). Never below 0.
func FeeBase(t Totals) int64 {
	return max(0, t.Subtotal+t.Packaging+t.ServiceCharge-t.GoodsDiscount-t.StaffDiscount-t.RoundOff-t.CashRound)
}

// FeeBasePaid is the same amount from the other end (FW3): what the customer
// pays, less the delivery fee still charged and the tax added on top, with
// what the platform paid of it. It is FeeBase to the cent on every order
// the engine priced (Check, C12).
func FeeBasePaid(t Totals) int64 {
	base := t.Total - (t.Delivery - t.DeliveryDiscount) + t.PlatformDiscount
	if !t.TaxInclusive {
		base -= t.Tax
	}
	return max(0, base)
}

// PlatformFee is the platform's fee on base at rateBP (500 is 5%), rounded
// half up to the cent like a delivery platform's commission, and never more
// than cap when there is one (FW5). No rate or nothing sold: nothing.
func PlatformFee(base int64, rateBP int, cap int64) int64 {
	fee := Commission(base, rateBP)
	if cap > 0 && fee > cap {
		return cap
	}
	return fee
}

// FeeCorrected is what a refund leaves of an order's fee once the platform
// corrected it by hand (FW15): the correction left to of the from that the
// rate gave on the order then, so of the fee the rate gives on what is left
// of it now the same share is due, rounded half up to the cent. 19.50
// corrected to 9.75, and half of the order given back: 9.75 × 9.75 / 19.50 =
// 4.88. Never corrected (from 0): the rate's fee.
func FeeCorrected(rated, from, to int64) int64 {
	if from <= 0 {
		return rated
	}
	return MulDivRound(rated, max(to, 0), from)
}
