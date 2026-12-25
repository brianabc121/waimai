package app

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// The sums of a reconciliation that the head office's pages show too. Each
// function here reads them for one store (its own pages: Reconciliation, the
// shift report, BillSummary) or for several stores in one go (reconWin.many:
// hq_recon.go), in the same words, and gives them by store. So there is one
// place that says what a sum is, and a store on the head office's page is to
// the cent what it is on its own (docs/PRICING_CHECK.md LS6).

// methodRow is a row of a payment method with the cash part of its orders'
// top-ups (rule P1), which belongs to the cash row.
type methodRow struct {
	ReconRow
	topUp int64
}

// methodRows is the takings of the period by payment method, in the order
// the page lists them.
func methodRows(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64][]methodRow, error) {
	out := map[int64][]methodRow{}
	err := rowsEach(ctx, q, `SELECT b.id, `+payTypeSQL+` AS pt, COALESCE(o.pay_channel_id, 0),
			CASE WHEN `+payTypeSQL+` = 'platform' THEN COALESCE(o.platform_id, 0) ELSE 0 END,
			COALESCE(max(c.name), max(dp.name), max(o.pay_method), ''), COALESCE(max(c.names::text), max(dp.names::text), '{}'),
			count(*), COALESCE(sum(`+takenSQL+`), 0),
			COALESCE(sum(`+takenSQL+`) FILTER (WHERE o.service_type = 'dine_in'), 0),
			COALESCE(sum(`+takenSQL+`) FILTER (WHERE o.service_type <> 'dine_in'), 0),
			count(*) FILTER (WHERE pc.status = 'ok'), count(*) FILTER (WHERE pc.status = 'problem'),
			count(*) FILTER (WHERE pc.status IS NULL), COALESCE(sum(`+topupSQL+`), 0)
		FROM `+w.of("orders", "o")+`
			LEFT JOIN pay_channels c ON c.id = o.pay_channel_id
			LEFT JOIN payment_checks pc ON pc.order_id = o.id
			LEFT JOIN delivery_platforms dp ON dp.id = o.platform_id
		WHERE `+w.paid()+`
		GROUP BY 1, 2, 3, 4 ORDER BY 1, CASE `+payTypeSQL+` WHEN 'cash' THEN 0 WHEN 'card' THEN 1 WHEN 'online' THEN 2 ELSE 3 END,
			min(COALESCE(c.sort, dp.sort, 999)), 3, 4`, w.args(branchID, brands), func(rows pgx.Rows) error {
		var id int64
		var r methodRow
		var names string
		if err := rows.Scan(&id, &r.PayType, &r.ChannelID, &r.PlatformID, &r.Name, &names, &r.Count, &r.Amount, &r.Dine, &r.Takeaway,
			&r.OK, &r.Problem, &r.Unchecked, &r.topUp); err != nil {
			return err
		}
		r.Names = jsonNames(names)
		out[id] = append(out[id], r)
		return nil
	})
	return out, err
}

// balanceRows is what store balances and stored value paid of the period's
// orders (Principal and Bonus: stored value's two parts).
type balanceRows struct{ credit, stored ReconRow }

// balancePaid is what store balances paid (docs/REFUND_BALANCE_DESIGN.md
// §10.2): its own row, whatever paid the rest; its orders are already counted
// in methodRows; and stored value its own (docs/STORED_VALUE_DESIGN.md §10).
func balancePaid(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]balanceRows, error) {
	const refundCredit = `(o.credit_paid - o.stored_principal_paid - o.stored_bonus_paid)`
	const storedPaid = `(o.stored_principal_paid + o.stored_bonus_paid)`
	return sumsByStore(ctx, q, `SELECT b.id, count(*) FILTER (WHERE `+refundCredit+` > 0), COALESCE(sum(`+refundCredit+`), 0),
			COALESCE(sum(`+refundCredit+`) FILTER (WHERE o.service_type = 'dine_in'), 0),
			COALESCE(sum(`+refundCredit+`) FILTER (WHERE o.service_type <> 'dine_in'), 0),
			count(*) FILTER (WHERE `+storedPaid+` > 0), COALESCE(sum(`+storedPaid+`), 0),
			COALESCE(sum(`+storedPaid+`) FILTER (WHERE o.service_type = 'dine_in'), 0),
			COALESCE(sum(`+storedPaid+`) FILTER (WHERE o.service_type <> 'dine_in'), 0),
			COALESCE(sum(o.stored_principal_paid), 0), COALESCE(sum(o.stored_bonus_paid), 0)
		FROM `+w.of("orders", "o")+` WHERE `+w.paid()+` AND o.credit_paid > 0 GROUP BY b.id`, w.args(branchID, brands),
		func(x *balanceRows) []any {
			return []any{&x.credit.Count, &x.credit.Amount, &x.credit.Dine, &x.credit.Takeaway,
				&x.stored.Count, &x.stored.Amount, &x.stored.Dine, &x.stored.Takeaway, &x.stored.Principal, &x.stored.Bonus}
		})
}

// packsPaid is what session cards paid of the period's orders (BK6): Orders,
// Paid, Principal and Discount of ReconPacks.
func packsPaid(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]ReconPacks, error) {
	return sumsByStore(ctx, q, `SELECT b.id, count(*), COALESCE(sum(o.pack_paid), 0),
			COALESCE(sum(o.pack_principal_paid), 0), COALESCE(sum(o.pack_discount_paid), 0)
		FROM `+w.of("orders", "o")+` WHERE `+w.paid()+` AND o.pack_paid > 0 GROUP BY b.id`, w.args(branchID, brands),
		func(x *ReconPacks) []any { return []any{&x.Orders, &x.Paid, &x.Principal, &x.Discount} })
}

// takings is what a store took in a period: how many orders were paid, what
// they came to, by what they were paid with, and the cash of top-ups in it.
type takings struct {
	Rows  []ReconRow
	Count int
	Total int64
	TopUp int64
}

// takingsOf makes the rows of the page of the sums above.
func takingsOf(methods []methodRow, bal balanceRows, packs ReconPacks) takings {
	out := takings{Rows: []ReconRow{}}
	for _, m := range methods {
		r := m.ReconRow
		// the cash part of orders paid in advance another way is cash
		// (rule P1): it is in the cash row, not in the row of their method
		out.TopUp += m.topUp
		if r.PayType == "credit" {
			// paid in full from a store balance: the balance row below has the money
			out.Count += r.Count
			continue
		}
		if r.PayType != "online" {
			r.OK, r.Problem, r.Unchecked = 0, 0, 0
			if r.PayType != "platform" {
				r.Name = ""
			}
		}
		out.Count += r.Count
		out.Total += r.Amount
		out.Rows = append(out.Rows, r)
	}
	if out.TopUp > 0 {
		i := slices.IndexFunc(out.Rows, func(r ReconRow) bool { return r.PayType == "cash" })
		if i < 0 {
			out.Rows = slices.Insert(out.Rows, 0, ReconRow{PayType: "cash", Names: map[string]string{}})
			i = 0
		}
		out.Rows[i].Amount += out.TopUp
		out.Rows[i].Takeaway += out.TopUp
		out.Total += out.TopUp
	}
	credit, stored := bal.credit, bal.stored
	credit.PayType, credit.Names = "store_credit", map[string]string{}
	stored.PayType, stored.Names = "stored_value", map[string]string{}
	pack := ReconRow{PayType: "pack", Names: map[string]string{}, Count: packs.Orders, Amount: packs.Paid,
		Takeaway: packs.Paid, Principal: packs.Principal, Bonus: packs.Discount}
	for _, r := range []ReconRow{credit, stored, pack} {
		if r.Count > 0 {
			out.Total += r.Amount
			out.Rows = append(out.Rows, r)
		}
	}
	return out
}

// counterSum is the cash taken at the counter and what the store gave away
// on the orders themselves.
type counterSum struct {
	counter, lateCash, waived int64
	// the discounts by promotions, by the staff, rounded off and by cash
	// rounding, of orders not cancelled
	promotion, staff, roundOff, cashRound int64
	failKept                              int64
}

// counterSums is the cash at the counter: orders paid in cash at the store,
// the difference of prepaid pickups (P1), and what came in afterwards for
// orders a rider collected too little for (P2). The difference is counted
// once: an order corrected to cash afterwards has it in its own amount too.
// With it what the store gave away on the orders.
func counterSums(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]counterSum, error) {
	return sumsByStore(ctx, q, `SELECT b.id,
			COALESCE(sum(`+cameToSQL+` - o.credit_paid - `+topupSQL+` - o.pack_paid) FILTER (WHERE `+payTypeSQL+` = 'cash' AND cc.id IS NULL), 0)
				+ COALESCE(sum(`+topupSQL+`) FILTER (WHERE cc.id IS NULL), 0) + COALESCE(sum(o.late_cash), 0),
			COALESCE(sum(o.late_cash), 0), COALESCE(sum(o.short_waived), 0),
			COALESCE(sum(GREATEST(0, o.discount - o.platform_subsidy - COALESCE((SELECT sum(d.amount) FROM order_discounts d
				WHERE d.order_id = o.id AND d.kind NOT IN ('promotion','dish_promotion') AND d.funded_by = 'store'), 0)))
				FILTER (WHERE `+liveSQL+`), 0),
			COALESCE(sum(o.staff_discount) FILTER (WHERE `+liveSQL+`), 0), COALESCE(sum(o.round_off) FILTER (WHERE `+liveSQL+`), 0),
			COALESCE(sum(o.cash_round) FILTER (WHERE `+liveSQL+`), 0), COALESCE(sum(o.fail_kept), 0)
		FROM `+w.of("orders", "o")+`
			LEFT JOIN cash_collections cc ON cc.order_id = o.id
		WHERE `+w.paid()+` GROUP BY b.id`, w.args(branchID, brands), func(x *counterSum) []any {
		return []any{&x.counter, &x.lateCash, &x.waived, &x.promotion, &x.staff, &x.roundOff, &x.cashRound, &x.failKept}
	})
}

// discountSum is what is in the orders' lists of discounts: the coupons the
// store paid for; of what the store gave, what the head office pays for (LS4,
// docs/CHAIN_DESIGN.md §10.1); and the two discounts of platform orders.
type discountSum struct{ coupon, hq, platformMerchant, platformSubsidy int64 }

func discountSums(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]discountSum, error) {
	const ours = `(` + liveSQL + ` AND d.funded_by = 'store')`
	return sumsByStore(ctx, q, `SELECT b.id,
			COALESCE(sum(d.amount) FILTER (WHERE `+ours+` AND d.kind NOT IN ('promotion','dish_promotion','platform_merchant_promo')), 0),
			COALESCE(sum(d.amount) FILTER (WHERE `+ours+` AND d.hq_funded), 0),
			COALESCE(sum(d.amount) FILTER (WHERE d.kind = 'platform_merchant_promo' AND o.order_type = 'platform'), 0),
			COALESCE(sum(d.amount) FILTER (WHERE d.kind = 'platform_promo' AND o.order_type = 'platform'), 0)
		FROM `+w.of("orders", "o")+` JOIN order_discounts d ON d.order_id = o.id
		WHERE `+w.paid()+` GROUP BY b.id`, w.args(branchID, brands), func(x *discountSum) []any {
		return []any{&x.coupon, &x.hq, &x.platformMerchant, &x.platformSubsidy}
	})
}

// discountsOf puts what the store gave away together.
func discountsOf(k counterSum, d discountSum) ReconDiscounts {
	out := ReconDiscounts{Promotion: k.promotion, Coupon: d.coupon, Staff: k.staff, RoundOff: k.roundOff, CashRound: k.cashRound,
		PlatformMerchant: d.platformMerchant, PlatformSubsidy: d.platformSubsidy, HQ: d.hq}
	out.Total = out.Promotion + out.Coupon + out.Staff + out.RoundOff + out.CashRound + out.PlatformMerchant
	return out
}

// refundSums is the refunds as they were made in the period: one put into a
// balance and changed to cash later stays "into a balance" here (to_credit +
// revoked_credit is what went in); its cash leaves the drawer on the day it
// was changed (ReconCash.Refunded). docs/PRICING_CHECK.md S32.
func refundSums(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]ReconRefunds, error) {
	return sumsByStore(ctx, q, `SELECT b.id, count(*), COALESCE(sum(r.amount), 0),
			COALESCE(sum(r.amount - r.to_credit - r.revoked_credit) FILTER (WHERE r.pay_type = 'cash'), 0),
			COALESCE(sum(r.to_credit + r.revoked_credit - r.principal_part - r.bonus_part), 0), COALESCE(sum(r.principal_part + r.bonus_part), 0)
		FROM `+w.of("order_refunds", "r")+` JOIN orders o ON o.id = r.order_id
		WHERE r.branch_id = `+w.store()+` AND `+w.in("r.created_at")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4)) AND `+liveRefund+` GROUP BY b.id`, w.args(branchID, brands),
		func(x *ReconRefunds) []any { return []any{&x.Count, &x.Total, &x.Cash, &x.ToCredit, &x.ToStored} })
}

// storedIn is the period's top-ups and what of them was undone, and the
// change put into stored value (Count to RevokedBonus, ChangeIn and
// ChangeCount of ReconStored).
func storedIn(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]ReconStored, error) {
	out, err := sumsByStore(ctx, q, `SELECT b.id, count(*) FILTER (WHERE t.paid_at IS NOT NULL AND `+w.in("t.paid_at")+`),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+`), 0),
			COALESCE(sum(t.bonus) FILTER (WHERE `+w.in("t.paid_at")+`), 0),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+` AND t.pay_type = 'cash'), 0),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+` AND t.pay_type = 'card'), 0),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+` AND t.pay_type = 'online'), 0),
			COALESCE(sum(t.pay) FILTER (WHERE t.status = 'revoked' AND `+w.in("t.revoked_at")+`), 0),
			COALESCE(sum(t.pay) FILTER (WHERE t.status = 'revoked' AND `+w.in("t.revoked_at")+` AND t.pay_type = 'cash'), 0),
			COALESCE(sum(t.bonus) FILTER (WHERE t.status = 'revoked' AND `+w.in("t.revoked_at")+`), 0)
		FROM `+w.of("topups", "t")+`
		WHERE t.branch_id = `+w.store()+` AND t.status IN ('paid', 'revoked') AND ($4::bigint[] IS NULL OR t.brand_id = ANY($4))
		GROUP BY b.id`, w.args(branchID, brands), func(x *ReconStored) []any {
		return []any{&x.Count, &x.Paid, &x.Bonus, &x.Cash, &x.Card, &x.Online, &x.Revoked, &x.RevokedCash, &x.RevokedBonus}
	})
	if err != nil {
		return nil, err
	}
	type change struct {
		in    int64
		count int
	}
	changed, err := sumsByStore(ctx, q, `SELECT b.id, COALESCE(sum(p.amount), 0), count(DISTINCT j.order_id) FILTER (WHERE j.kind = 'change_in')
		FROM `+w.of("wallet_journals", "j")+` JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts wa ON wa.id = p.account_id AND wa.kind = 'stored_principal'
			JOIN orders o ON o.id = j.order_id
		WHERE j.branch_id = `+w.store()+` AND j.kind IN ('change_in', 'change_revoke') AND `+w.in("j.created_at")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4)) GROUP BY b.id`, w.args(branchID, brands),
		func(x *change) []any { return []any{&x.in, &x.count} })
	if err != nil {
		return nil, err
	}
	for id, c := range changed {
		x := out[id]
		x.ChangeIn, x.ChangeCount = c.in, c.count
		out[id] = x
	}
	return out, nil
}

// problemCounts is how many online payments of the stores are marked wrong,
// of any day.
func problemCounts(ctx context.Context, q Querier, stores, brands []int64) (map[int64]int, error) {
	return sumsByStore(ctx, q, `SELECT pc.branch_id, count(*) FROM payment_checks pc JOIN orders o ON o.id = pc.order_id
		WHERE pc.branch_id = ANY($1) AND pc.status = 'problem' AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2))
		GROUP BY pc.branch_id`, []any{stores, brands}, func(n *int) []any { return []any{n} })
}

// commissions is what the delivery platforms charge on the period's orders
// (platformRecon's Commission, every shop of the store).
func commissions(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]int64, error) {
	return sumsByStore(ctx, q, `SELECT b.id, COALESCE(sum(f.amount), 0)
		FROM `+w.of("orders", "o")+` JOIN delivery_platforms p ON p.id = o.platform_id
			JOIN order_platform_fees f ON f.order_id = o.id AND f.kind = 'commission'
		WHERE `+w.paid()+` AND o.order_type = 'platform' GROUP BY b.id`, w.args(branchID, brands),
		func(n *int64) []any { return []any{n} })
}

// billIn is the orders on the bill of the period, done or not.
func billIn(w reconWin) string {
	return `o.branch_id = ` + w.store() + ` AND ` + billKindsSQL + `
		AND ` + billAt(w.near, w.in) + `
		AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`
}

// billSums is the bill's sums (BillSummary's, from Orders to StoredBonus and
// what was refunded).
func billSums(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64) (map[int64]BillSummary, error) {
	out, err := sumsByStore(ctx, q, `SELECT b.id, count(*) FILTER (WHERE `+orderDoneSQL+`),
			count(*) FILTER (WHERE o.acceptance_status IN ('rejected','cancelled')),
			COALESCE(sum(o.subtotal) FILTER (WHERE `+orderDoneSQL+`), 0),
			COALESCE(sum(o.merchant_discount) FILTER (WHERE `+orderDoneSQL+`), 0),
			COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type <> 'platform' AND `+orderDoneSQL+`), 0),
			COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type = 'platform' AND `+orderDoneSQL+`), 0),
			COALESCE(sum(o.total) FILTER (WHERE `+orderDoneSQL+`), 0),
			COALESCE(sum(o.credit_paid) FILTER (WHERE `+orderDoneSQL+`), 0),
			COALESCE(sum(o.stored_principal_paid) FILTER (WHERE `+orderDoneSQL+`), 0),
			COALESCE(sum(o.stored_bonus_paid) FILTER (WHERE `+orderDoneSQL+`), 0)
		FROM `+w.of("orders", "o")+` WHERE `+billIn(w)+` GROUP BY b.id`, w.args(branchID, brands), func(s *BillSummary) []any {
		return []any{&s.Orders, &s.Cancelled, &s.Food, &s.MerchantDiscount, &s.PlatformDiscount, &s.DeliveryPlatform, &s.Paid,
			&s.PaidByCredit, &s.StoredPrincipal, &s.StoredBonus}
	})
	if err != nil {
		return nil, err
	}
	back, err := sumsByStore(ctx, q, `SELECT b.id, COALESCE(sum(r.amount), 0), COALESCE(sum(r.to_credit + r.revoked_credit), 0),
			COALESCE(sum(r.principal_part + r.bonus_part), 0)
		FROM `+w.of("orders", "o")+` JOIN order_refunds r ON r.order_id = o.id
		WHERE `+billIn(w)+` AND `+orderDoneSQL+` GROUP BY b.id`, w.args(branchID, brands), func(s *BillSummary) []any {
		return []any{&s.Refunded, &s.RefundedToCredit, &s.RefundedToStored}
	})
	if err != nil {
		return nil, err
	}
	for id, s := range out {
		r := back[id] // refunds are of orders on the bill, so a store that has some is in out
		s.Refunded, s.RefundedToCredit, s.RefundedToStored = r.Refunded, r.RefundedToCredit, r.RefundedToStored
		s.Takings = s.Paid + s.PlatformDiscount + s.DeliveryPlatform
		out[id] = s
	}
	return out, nil
}
