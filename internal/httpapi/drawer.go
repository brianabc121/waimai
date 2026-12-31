package httpapi

// drawerLabel names a line of what the drawer's cash is made of
// (app.ReconCash.Drawer) for the exports, as the pages do; w picks the
// language.
func drawerLabel(w func(zh, en string) string, kind string) string {
	switch kind {
	case "counter":
		return w("店里收的现金", "Cash taken at the store")
	case "rider_returned":
		return w("骑手已交回（按交回那天）", "Handed in by riders (on the day handed in)")
	case "change_in":
		return w("骑手交回的找零存入（顾客的余额，不算营业额）", "Change stored for customers, handed in by riders (their balances, not takings)")
	case "refunded":
		return w("现金退款", "Cash refunds")
	case "stored_in":
		return w("储值收的现金", "Cash for stored value")
	case "stored_out":
		return w("储值退的现金", "Stored value paid back in cash")
	case "overpaid":
		return w("预付单多收的现金（减已退的）", "Cash taken in advance beyond the orders (less given back)")
	case "courier_over":
		return w("跑腿多交的现金（减已退跑腿的）", "Handed over too much by couriers (less given back)")
	case "courier_fee":
		return w("跑腿费（店付现金，减跑腿退回的）", "Courier fees paid in cash at the counter (less given back)")
	case "packs_in":
		return w("次卡收的现金", "Cash for session cards")
	case "packs_out":
		return w("退次卡付的现金", "Session cards given back in cash")
	case "tips":
		return w("代收小费（现金）", "Cash tips held for staff")
	case "claims_out":
		return w("集运赔付付的现金", "Parcel claims paid in cash")
	case "staff_out":
		return w("付给员工的现金", "Cash paid to staff")
	case "staff_in":
		return w("员工交回的现金", "Cash handed back by staff")
	case "supplier_out":
		return w("付给供应商的现金", "Cash paid to suppliers")
	case "supplier_in":
		return w("供应商退回的现金", "Cash given back by suppliers")
	case "float_out":
		return w("发给骑手的备用金", "Change float given to riders")
	case "float_in":
		return w("骑手交回的备用金", "Change float handed back by riders")
	}
	return kind
}
