package pricing

// SubsidyKept is what the platform's coupons still take off an order once
// dishes were given back by a refund (docs/PRICING_CHECK.md BT1): what they
// take off the order priced again without everything given back (t, as the
// refund priced it: stage 7, at most what is left to pay), never more than
// they did before; nothing once the refund empties the order, when the last
// dish takes everything that is left with it (D7). The platform owes the
// merchant that much for the order; the rest of what it had paid comes back
// out of the merchant's balance.
func SubsidyKept(before int64, t Totals, last bool) int64 {
	if last {
		return 0
	}
	return max(0, min(before, t.PlatformDiscount))
}
