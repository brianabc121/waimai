package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// The platform's fee on orders (平台服务费, docs/PLATFORM_FEE_DESIGN.md; rules
// FW1–FW11 of docs/PRICING_CHECK.md, W63, W64, W68 of docs/BALANCE_CHECK.md).
// An order placed in the mall owes the platform 5% of what the store sold
// on it, one placed on the store's own page 0.5%: the rates are the
// platform's to set (fee_rates). The order keeps where it was placed and the
// rate that counted then (snapOrderFee); the fee is booked once, when the
// order is completed (chargeOrderFee), and what a refund by dish afterwards
// takes off it is booked back (refundOrderFee). The store owes it and pays
// later: the books are the merchant's, one per currency (fee_due,
// fee_charged). Nothing of the order's own money changes by it (FW9). It is
// not the service charge of a table (orders.service_charge) nor a delivery
// platform's commission (order_platform_fees).

// Where an order was placed, as the fee sees it: the order's type, but for
// a shipment the customer asked for, whose type says the store's own page
// wherever it was asked (docs/PARCEL_DESIGN.md §21.2).
const (
	FeeMall     = "mall"
	FeeWeb      = "web"
	FeeDineIn   = "dine_in"
	FeeStaff    = "staff"
	FeeWalkIn   = "walk_in" // a service order of a guest who came without booking
	FeePlatform = "platform"
)

// FeeSources and FeeKinds are what a rate is set for.
var (
	FeeSources = []string{FeeMall, FeeWeb, FeeDineIn, FeeStaff, FeeWalkIn, FeePlatform}
	FeeKinds   = []string{KindGoods, KindService, KindParcel}
)

const (
	acctFeeDue      = "fee_due"      // what the merchant owes the platform; below 0: paid ahead
	acctFeeCharged  = "fee_charged"  // what was charged less what was given back (≤ 0)
	acctFeeReceived = "fee_received" // what the platform confirmed it got, less what it paid back (≥ 0)
	acctFeeOffset   = "fee_offset"   // what the platform paid in out of the merchant's balance, by hand (≥ 0; merchant_balance.go)
	acctFeeWaived   = "fee_waived"   // what the platform took off (≥ 0)
)

// feeSource is the fee's source of a shipment the customer asked for: the
// store's own page or the mall, as the server saw the request (FW1).
func feeSource(ownSite bool) string {
	if ownSite {
		return FeeWeb
	}
	return FeeMall
}

// snapOrderFee keeps where the order was placed and the rate that counts
// for it now (FW1, FW2): the merchant's own while it lasts, else its
// country's, else the platform's (fee_rate_at). source "" is the order's
// type. An order placed again under another source before anything was
// charged (a shipment, stamped first) takes that source's rate.
func snapOrderFee(ctx context.Context, tx pgx.Tx, orderID int64, source string) error {
	_, err := tx.Exec(ctx, `INSERT INTO order_fees (order_id, merchant_id, branch_id, currency, kind, source, rate_bp, cap, rate_id)
		SELECT o.id, o.merchant_id, o.branch_id, o.currency, o.kind, x.source, COALESCE(r.rate_bp, 0),
			CASE WHEN r.rate_bp > 0 AND r.cap_currency = o.currency THEN r.cap ELSE 0 END, r.id
		FROM orders o JOIN branches b ON b.id = o.branch_id
			CROSS JOIN LATERAL (SELECT CASE WHEN $2 <> '' THEN $2 ELSE o.order_type END AS source) x
			LEFT JOIN LATERAL fee_rate_at(o.merchant_id, b.country_code, o.kind, x.source, now()) r ON true
		WHERE o.id = $1
		ON CONFLICT (order_id) DO UPDATE SET source = EXCLUDED.source, rate_bp = EXCLUDED.rate_bp, cap = EXCLUDED.cap,
			rate_id = EXCLUDED.rate_id WHERE order_fees.charged_at IS NULL`, orderID, source)
	return wrap("order fee", err)
}

// feeAccounts opens (and locks) a merchant's two fee accounts of a
// currency that an order's fee moves, at one of its stores.
func feeAccounts(ctx context.Context, tx pgx.Tx, merchantID, branchID int64, currency string) (due, charged *walletAcct, err error) {
	return feePair(ctx, tx, acctFeeCharged, merchantID, branchID, currency)
}

// feePair opens (and locks) fee_due and one more account of a merchant's
// fee book of a currency, at one of its stores. They are locked last in a
// transaction, fee_due first, so that two changes to one merchant's fees at
// once wait for each other and never both ways.
func feePair(ctx context.Context, tx pgx.Tx, other string, merchantID, branchID int64, currency string) (due, acct *walletAcct, err error) {
	// the zone the merchant's book closes its days in, written down with
	// its first fee account: its shared wallet's when it has one, else
	// this store's
	if _, err := tx.Exec(ctx, `INSERT INTO wallet_books (scope_id, timezone)
		SELECT -$1::bigint, COALESCE((SELECT mw.timezone FROM merchant_wallets mw WHERE mw.merchant_id = $1
				ORDER BY mw.created_at, mw.currency LIMIT 1), (SELECT b.timezone FROM branches b WHERE b.id = $2), 'UTC')
		ON CONFLICT (scope_id) DO NOTHING`, merchantID, branchID); err != nil {
		return nil, nil, wrap("fee book", err)
	}
	if due, err = bookAccount(ctx, tx, acctFeeDue, branchID, merchantID, 0, currency); err != nil {
		return nil, nil, err
	}
	acct, err = bookAccount(ctx, tx, other, branchID, merchantID, 0, currency)
	return due, acct, err
}

// orderFeeRow is an order's fee as kept, read under the order's lock.
type orderFeeRow struct {
	MerchantID, BranchID int64
	Currency             string
	RateBP               int
	Cap, Fee             int64
	Charged              bool
	RefundBase           *int64
	Completed            bool // the order has been completed
	Base                 int64
	// the platform's corrections of the order, last left at AdjTo of the
	// AdjFrom its rate gave then (0: never corrected; FW15)
	AdjFrom, AdjTo int64
}

// rated is what the order's rate gives on base (FW5).
func (f *orderFeeRow) rated(base int64) int64 { return pricing.PlatformFee(base, f.RateBP, f.Cap) }

// left is what the order comes to now: as completed, or after its refunds.
func (f *orderFeeRow) left() int64 {
	if f.RefundBase != nil {
		return *f.RefundBase
	}
	return f.Base
}

// readOrderFee reads (and locks) the order's fee row; nil for an order
// from before the platform had fees.
func readOrderFee(ctx context.Context, tx pgx.Tx, orderID int64) (*orderFeeRow, error) {
	var f orderFeeRow
	err := tx.QueryRow(ctx, `SELECT f.merchant_id, f.branch_id, f.currency, f.rate_bp, f.cap, f.fee, f.charged_at IS NOT NULL,
			f.refund_base, o.completed_at IS NOT NULL, f.base, COALESCE(f.adjusted_from, 0), COALESCE(f.adjusted_to, 0)
		FROM order_fees f JOIN orders o ON o.id = f.order_id
		WHERE f.order_id = $1 FOR UPDATE OF f`, orderID).Scan(&f.MerchantID, &f.BranchID, &f.Currency, &f.RateBP, &f.Cap, &f.Fee,
		&f.Charged, &f.RefundBase, &f.Completed, &f.Base, &f.AdjFrom, &f.AdjTo)
	if isNoRows(err) {
		return nil, nil
	}
	return &f, err
}

// storedFeeBase is what the platform's fee of the order as it is stored is
// worked out on, both ways: base from what was sold (FW4, the engine's
// totals of the order priced again as stored) and paid from what the order
// says is paid (FW3, the stored amounts, with the engine's word on what
// came off the delivery fee). They are one amount on a sound order; the
// money check says so when they are not (FW3).
func storedFeeBase(ctx context.Context, q Querier, orderID int64) (base, paid int64, err error) {
	m, err := loadMoney(ctx, q, orderID)
	if err != nil {
		return 0, 0, err
	}
	var total, ship, tax, platf int64
	var incl bool
	if err := q.QueryRow(ctx, `SELECT total, delivery_fee, tax_amount, tax_inclusive, platform_subsidy FROM orders WHERE id=$1`,
		orderID).Scan(&total, &ship, &tax, &incl, &platf); err != nil {
		return 0, 0, err
	}
	stored := pricing.Totals{Total: total, Delivery: ship, Tax: tax, TaxInclusive: incl, PlatformDiscount: platf}
	p, err := priceMoney(m.storedInput())
	if err != nil {
		// An order that does not price again is the money check's to report
		// (R1); it is charged on what it says is paid, nothing taken to
		// have come off the delivery fee, which is never too much.
		paid = pricing.FeeBasePaid(stored)
		return paid, paid, nil
	}
	stored.DeliveryDiscount = p.Result.Totals.DeliveryDiscount
	return pricing.FeeBase(p.Result.Totals), pricing.FeeBasePaid(stored), nil
}

// chargeOrderFee books the platform's fee of an order that has just been
// completed (FW6): once, on what the order comes to at that moment, at the
// rate it was placed under. Called last in the transaction that completes
// the order, under the order's lock. An order without a rate, or one
// charged already, is left alone.
func chargeOrderFee(ctx context.Context, tx pgx.Tx, orderID int64) error {
	f, err := readOrderFee(ctx, tx, orderID)
	if err != nil || f == nil || f.Charged || f.RateBP == 0 || !f.Completed {
		return err
	}
	base, paid, err := storedFeeBase(ctx, tx, orderID)
	if err != nil {
		return err
	}
	// dishes given back before it was completed (a shipment lost on the
	// way, JY12) are no part of what was sold
	if f.RefundBase != nil {
		base, paid = *f.RefundBase, *f.RefundBase
	}
	fee := f.rated(base)
	if _, err := tx.Exec(ctx, `UPDATE order_fees SET base=$2, base_paid=$3, fee=$4, charged=$4, charged_at=now()
		WHERE order_id=$1`, orderID, base, paid, fee); err != nil {
		return wrap("charge order fee", err)
	}
	if fee == 0 {
		return nil
	}
	due, charged, err := feeAccounts(ctx, tx, f.MerchantID, f.BranchID, f.Currency)
	if err != nil {
		return err
	}
	if err := postNew(ctx, tx, journal{Kind: "fee_charge", Idem: fmt.Sprintf("fee_charge:%d", orderID), BranchID: f.BranchID,
		Currency: f.Currency, OrderID: orderID, Actor: Actor{Type: "system"}},
		posting{due.ID, fee}, posting{charged.ID, -fee}); err != nil {
		return err
	}
	// what is owed went up: at the limit the merchant can only look from
	// this moment (FW12)
	return feeBookSync(ctx, tx, f.MerchantID, f.Currency, feeSync{})
}

// refundFeeBase is what the platform's fee is worked out on once dishes
// were given back: the order priced without them (t, as the refund priced
// it), the round-off given at checkout and what the cash was rounded by
// staying with the order (refundTotal); nothing when the refund empties the
// order (the last dish takes the fees with it, S11).
func (m *orderMoney) refundFeeBase(t pricing.Totals, last bool) int64 {
	if last {
		return 0
	}
	t.RoundOff, t.CashRound = m.RoundOff, m.CashRound
	return pricing.FeeBase(t)
}

// refundOrderFee follows a refund by dish (FW7): base is what the order
// comes to now without everything given back. Before the order is
// completed that is only kept, for the day it is; afterwards the fee is the
// rate on that base (the share of it the platform's correction left, FW15),
// never more than it was, and what it went down by goes back to the
// merchant (fee_return). Called last in the refund's transaction, under the
// order's lock.
func refundOrderFee(ctx context.Context, tx pgx.Tx, orderID, refundID, base int64, actor Actor) error {
	f, err := readOrderFee(ctx, tx, orderID)
	if err != nil || f == nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE order_fees SET refund_base=$2 WHERE order_id=$1`, orderID, base); err != nil {
		return wrap("order fee after refund", err)
	}
	if !f.Charged {
		return nil
	}
	now := min(f.Fee, pricing.FeeCorrected(f.rated(base), f.AdjFrom, f.AdjTo))
	if _, err := tx.Exec(ctx, `INSERT INTO order_fee_returns (refund_id, order_id, base, fee_before, fee_after) VALUES ($1,$2,$3,$4,$5)`,
		refundID, orderID, base, f.Fee, now); err != nil {
		return wrap("order fee return", err)
	}
	back := f.Fee - now
	if back == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE order_fees SET fee=$2, returned=returned+$3 WHERE order_id=$1`, orderID, now, back); err != nil {
		return wrap("order fee return", err)
	}
	due, charged, err := feeAccounts(ctx, tx, f.MerchantID, f.BranchID, f.Currency)
	if err != nil {
		return err
	}
	if err := postNew(ctx, tx, journal{Kind: "fee_return", Idem: fmt.Sprintf("fee_return:%d:%d", orderID, refundID), BranchID: f.BranchID,
		Currency: f.Currency, OrderID: orderID, RefundID: refundID, Actor: actor},
		posting{due.ID, -back}, posting{charged.ID, back}); err != nil {
		return err
	}
	return feeBookSync(ctx, tx, f.MerchantID, f.Currency, feeSync{})
}

// checkOrderFee checks one order's platform fee against the order and the
// books (FW3–FW7, W64). An order without a fee row has nothing to check.
func checkOrderFee(ctx context.Context, q Querier, orderID int64) ([]string, error) {
	p := orderProblems{}
	err := checkOrdersFee(ctx, q, []int64{orderID}, p)
	return p[orderID], err
}

// checkOrdersFee is checkOrderFee for many orders at once.
func checkOrdersFee(ctx context.Context, q Querier, ids []int64, bad orderProblems) error {
	return rowsEach(ctx, q, `SELECT f.order_id, f.rate_bp, f.cap, f.base, f.base_paid, f.fee, f.charged, f.returned, f.refund_base,
			f.charged_at IS NOT NULL, o.completed_at IS NOT NULL, o.acceptance_status, f.source,
			COALESCE(r.back, 0), COALESCE(r.last_after, f.charged),
			COALESCE(b.charges, 0), COALESCE(b.returns, 0), COALESCE(b.charged, 0), COALESCE(b.back, 0), COALESCE(b.strays, 0),
			f.adjusted, COALESCE(f.adjusted_from, 0), COALESCE(f.adjusted_to, 0), COALESCE(b.adjusted, 0)
		FROM order_fees f JOIN orders o ON o.id = f.order_id
		LEFT JOIN (SELECT r.order_id, sum(r.fee_before - r.fee_after) AS back,
				(array_agg(r.fee_after ORDER BY r.refund_id DESC))[1] AS last_after
			FROM order_fee_returns r WHERE r.order_id = ANY($1) GROUP BY r.order_id) r ON r.order_id = f.order_id
		LEFT JOIN (SELECT x.order_id, count(*) FILTER (WHERE x.kind = 'fee_charge') AS charges,
				count(*) FILTER (WHERE x.kind = 'fee_return') AS returns,
				sum(x.due) FILTER (WHERE x.kind = 'fee_charge') AS charged,
				-sum(x.due) FILTER (WHERE x.kind = 'fee_return') AS back,
				sum(x.due) FILTER (WHERE x.kind = 'fee_adjust') AS adjusted,
				count(*) FILTER (WHERE x.kind = 'fee_return' AND NOT EXISTS (SELECT 1 FROM order_fee_returns r
					JOIN wallet_postings p ON p.journal_id = x.id JOIN wallet_accounts w ON w.id = p.account_id AND w.kind = 'fee_due'
					WHERE r.refund_id = x.refund_id AND r.order_id = x.order_id AND -p.amount = r.fee_before - r.fee_after)) AS strays
			FROM (SELECT j.id, j.order_id, j.kind, j.refund_id, sum(p.amount) FILTER (WHERE w.kind = 'fee_due') AS due
				FROM wallet_journals j LEFT JOIN wallet_postings p ON p.journal_id = j.id LEFT JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.order_id = ANY($1) AND j.kind IN ('fee_charge', 'fee_return', 'fee_adjust') GROUP BY j.id) x
			GROUP BY x.order_id) b ON b.order_id = f.order_id
		WHERE f.order_id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var rate int
		var cap, base, paid, fee, charged, returned, backRows, lastAfter, postedCharge, postedBack int64
		var refundBase *int64
		var isCharged, completed bool
		var status, source string
		var charges, returns, strayReturns int
		var adjusted, adjFrom, adjTo, postedAdj int64
		if err := r.Scan(&id, &rate, &cap, &base, &paid, &fee, &charged, &returned, &refundBase, &isCharged, &completed, &status, &source,
			&backRows, &lastAfter, &charges, &returns, &postedCharge, &postedBack, &strayReturns, &adjusted, &adjFrom, &adjTo, &postedAdj); err != nil {
			return err
		}
		fail := func(f string, v ...any) { bad.fail(id, f, v...) }
		// FW6 only a completed order is charged, once
		if isCharged && !completed {
			fail("FW6 the platform fee was charged on an order that is not completed (%s)", status)
		}
		if postedAdj != adjusted || (!isCharged && adjusted != 0) {
			fail("FW15 corrected by %d on the order (charged %v), the books hold %d of fee_adjust", adjusted, isCharged, postedAdj)
		}
		if !isCharged && (charges > 0 || returns > 0) {
			fail("W64 %d fee_charge and %d fee_return journals on an order no fee was charged on", charges, returns)
		}
		if !isCharged {
			return nil
		}
		// FW3, FW4 the base is one amount from what was sold and from what is paid
		if base != paid {
			fail("FW3 the platform fee's base is %d from what was sold, %d from what is paid", base, paid)
		}
		// FW5 the fee charged is the rate on the base, capped
		want := pricing.PlatformFee(base, rate, cap)
		if charged != want {
			fail("FW5 charged %d: %d at %dbp (cap %d, %s) gives %d", charged, base, rate, cap, source, want)
		}
		// FW7 what refunds took off is what their rows say, and the fee now is
		// no more than the rate on what is left of the order; of an order the
		// platform corrected, the share of it the correction left (FW15)
		if returned != backRows || fee != charged-returned+adjusted || (adjFrom == 0 && fee != lastAfter) {
			fail("FW7 fee %d after giving back %d (corrected by %d); the refunds' rows say %d after giving back %d", fee, returned, adjusted,
				lastAfter, backRows)
		}
		if refundBase != nil {
			if most := pricing.FeeCorrected(pricing.PlatformFee(*refundBase, rate, cap), adjFrom, adjTo); fee > most {
				fail("FW7 fee %d, more than %d, on an order that comes to %d after refunds (%dbp, cap %d, corrected to %d of %d)", fee, most,
					*refundBase, rate, cap, adjTo, adjFrom)
			}
		}
		// W64 the books say the same: one fee_charge of what was charged (none
		// for nothing), and the fee_returns of what went back, each its refund's
		wantCharges := 1
		if charged == 0 {
			wantCharges = 0
		}
		if charges != wantCharges || postedCharge != charged {
			fail("W64 charged %d, the books hold %d fee_charge of %d", charged, charges, postedCharge)
		}
		if postedBack != returned || strayReturns > 0 {
			fail("W64 gave back %d, the books hold %d fee_return of %d (%d not their refund's)", returned, returns, postedBack, strayReturns)
		}
		return nil
	})
}

// checkFeeBooks checks the merchants' fee books whole (W63–W67): each
// merchant's accounts of a currency add up to 0, are on their side of 0 and
// hold what its orders owe now and what was corrected; every order a fee
// journal names agrees with it; no fee journal is without its order; the
// payments, what was paid in out of the merchant's balance and the
// platform's own changes are each booked once and as they say
// (checkFeePayBooks).
func checkFeeBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W63 the five accounts add up to 0; fee_charged is never above 0, the
	// other three never below; fee_charged is what the merchant's orders of
	// the currency owe now (what the platform corrected on them counted in)
	// and what it corrected that is of no order, which is never below 0:
	// less is always of an order (FW15)
	err := rowsEach(ctx, q, `SELECT COALESCE(a.merchant_id, o.merchant_id), COALESCE(a.currency, o.currency),
			COALESCE(a.due, 0), COALESCE(a.charged, 0), COALESCE(a.received, 0), COALESCE(a.set_off, 0), COALESCE(a.waived, 0),
			COALESCE(o.fee, 0), COALESCE(a.adjusted, 0)
		FROM (SELECT w.merchant_id, w.currency, COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'fee_due'), 0) AS due,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'fee_charged'), 0) AS charged,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'fee_received'), 0) AS received,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'fee_offset'), 0) AS set_off,
				COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'fee_waived'), 0) AS waived,
				COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
						JOIN wallet_accounts d ON d.id = p.account_id
					WHERE j.kind = 'fee_adjust' AND j.order_id IS NULL AND d.kind = 'fee_due' AND d.merchant_id = w.merchant_id AND d.currency = w.currency), 0)
					AS adjusted
			FROM wallet_accounts w WHERE w.kind IN ('fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived') GROUP BY 1, 2) a
		FULL JOIN (SELECT f.merchant_id, f.currency, sum(f.fee) AS fee FROM order_fees f WHERE f.charged_at IS NOT NULL
			GROUP BY 1, 2 HAVING sum(f.charged) <> 0) o ON o.merchant_id = a.merchant_id AND o.currency = a.currency
		WHERE COALESCE(a.due, 0) + COALESCE(a.charged, 0) + COALESCE(a.received, 0) + COALESCE(a.set_off, 0) + COALESCE(a.waived, 0) <> 0
			OR COALESCE(a.charged, 0) > 0 OR COALESCE(a.received, 0) < 0 OR COALESCE(a.set_off, 0) < 0 OR COALESCE(a.waived, 0) < 0
			OR -COALESCE(a.charged, 0) <> COALESCE(o.fee, 0) + COALESCE(a.adjusted, 0) OR COALESCE(a.adjusted, 0) < 0
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var m, due, charged, received, off, waived, fee, adjusted int64
		var cur string
		if err := r.Scan(&m, &cur, &due, &charged, &received, &off, &waived, &fee, &adjusted); err != nil {
			return err
		}
		fail("W63 merchant %d's platform fees (%s): owes %d, charged %d, received %d, set off %d, waived %d; its orders owe %d, corrected by %d besides",
			m, cur, due, -charged, received, off, waived, fee, adjusted)
		return nil
	})
	if err != nil {
		return nil, err
	}
	more, err := checkFeePayBooks(ctx, q)
	if err != nil {
		return nil, err
	}
	bad = append(bad, more...)
	// W69 who is stopped for what it owes follows the books (FW12–FW14)
	if more, err = checkFeeLocks(ctx, q); err != nil {
		return nil, err
	}
	bad = append(bad, more...)
	// W64 a fee journal is an order's, and the order's row agrees with it
	var orders []int64
	err = rowsEach(ctx, q, `SELECT j.id, j.kind, COALESCE(j.order_id, 0), f.order_id IS NOT NULL
		FROM wallet_journals j LEFT JOIN order_fees f ON f.order_id = j.order_id
		WHERE j.kind IN ('fee_charge', 'fee_return') OR (j.kind = 'fee_adjust' AND j.order_id IS NOT NULL) ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id, order int64
		var kind string
		var has bool
		if err := r.Scan(&id, &kind, &order, &has); err != nil {
			return err
		}
		if !has {
			fail("W64 %s journal %d is of no order with a platform fee (order %d)", kind, id, order)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// ... and every order's row is what the books hold for it (the orders
	// that are not are then looked at one by one)
	if err := pgxCollectInt64(ctx, q, &orders, `SELECT f.order_id FROM order_fees f
		LEFT JOIN LATERAL (SELECT COALESCE(sum(p.amount), 0) AS net, count(*) FILTER (WHERE j.kind = 'fee_charge') AS charges
			FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
			WHERE j.order_id = f.order_id AND j.kind IN ('fee_charge', 'fee_return', 'fee_adjust') AND w.kind = 'fee_due') x ON true
		WHERE x.net <> f.fee OR x.charges <> CASE WHEN f.charged > 0 THEN 1 ELSE 0 END ORDER BY 1`); err != nil {
		return nil, err
	}
	odd := orderProblems{}
	if err := checkOrdersFee(ctx, q, orders, odd); err != nil {
		return nil, err
	}
	for _, id := range orders {
		for _, s := range odd[id] {
			fail("order %d: %s", id, s)
		}
	}
	return bad, nil
}
