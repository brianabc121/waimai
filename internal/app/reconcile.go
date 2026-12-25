package app

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The store's reconciliation page (docs/CHECKOUT_DISCOUNT_DESIGN.md §8): what
// came in by payment method, the owner's check of each online payment, the
// cash counted in the drawer, and who gave which discounts. A day is the
// store's own day; an order counts on the day it was paid.

// payTypeSQL is how an order was paid; older orders without a recorded type
// were cash, unless they were paid online before they were placed.
const payTypeSQL = `COALESCE(NULLIF(o.pay_type, ''), CASE WHEN o.payment_method = 'prepaid' THEN 'online' ELSE 'cash' END)`

// reconWin is the period a reconciliation covers: the store's days from..to
// or, with shift set, the shift days from..to (docs/SHIFT_DESIGN.md §5),
// narrowed by def to one shift (its id) or to the time outside the shifts
// (-1). Both kinds run the same queries, so a shift's figures are worked out
// exactly like the day's.
type reconWin struct {
	from, to string
	shift    bool
	def      int64
}

// in says a time falls in the period; $1 is the store, $2 and $3 the days.
// work_shift_at puts every moment in one shift day and one shift (or outside
// them), so the shifts of a day never count anything twice.
func (w reconWin) in(col string) string {
	if !w.shift {
		return onDays(col, "b.timezone", "$2", "$3")
	}
	// the days around the period first, so an index on the time is of use
	s := `(` + w.near(col) + `
		AND (work_shift_at($1, ` + col + `)).shift_day BETWEEN $2::date AND $3::date`
	switch {
	case w.def > 0:
		s += ` AND (work_shift_at($1, ` + col + `)).def_id = ` + strconv.FormatInt(w.def, 10)
	case w.def < 0:
		s += ` AND (work_shift_at($1, ` + col + `)).def_id IS NULL`
	}
	return s + `)`
}

// near holds for every time in the period and for those of the days around
// it: what an index is asked for before in says which of them count.
func (w reconWin) near(col string) string {
	if !w.shift {
		return nearDays(col, "$2", "$3")
	}
	return col + ` >= $2::date - 2 AND ` + col + ` < $3::date + 3`
}

// paid is the orders paid in the period. A platform order the platform
// cancelled brings nothing: the platform does not pay for it
// (docs/ORDER_TYPES_DESIGN.md §7.4). Nor does an order paid in advance that
// was cancelled or rejected: what it took in goes back to the customer
// (overpaid, docs/PRICING_CHECK.md P6); but a failed delivery closed brings
// what the store kept of it (cameToSQL, docs/DELIVERY_FAIL_DESIGN.md SB4).
func (w reconWin) paid() string {
	return w.paidAll() + `
	AND NOT ` + noTakingsSQL
}

// noTakingsSQL says a paid order o brings nothing (paid).
const noTakingsSQL = `(o.acceptance_status IN ('cancelled', 'rejected') AND (o.order_type = 'platform' OR ` + prepaidSQL + `)
	AND o.fail_kept = 0)`

// liveSQL leaves out the paid orders cancelled: a failed delivery closed
// keeping some of what was paid counts for that, not for the discounts it
// had (its promotion's use and its coupons went back, SB3).
const liveSQL = `o.acceptance_status NOT IN ('cancelled', 'rejected')`

// paidAll is every order paid in the period, cancelled ones too.
func (w reconWin) paidAll() string {
	return `o.branch_id = $1 AND o.payment_status = 'paid' AND o.paid_at IS NOT NULL
	AND ` + w.in("o.paid_at") + `
	AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`
}

// paidInPeriod is the orders paid on the store's days $2..$3.
var paidInPeriod = reconWin{}.paid()

// takenSQL is what an order's payment method took: what the order came to
// less the parts paid from a balance, stored value, a pack or a top-up in
// cash. The row of a method and the list of its payments both count it here
// (review 5b80f72 B05-2). The top-up is what of it is the order's: not what
// an outside courier handed over too much and has back (topupSQL, PS12).
var takenSQL = `(` + receivableSQL + ` - o.credit_paid - ` + topupSQL + ` - o.pack_paid)`

// liveRefund leaves out what a platform took back on an order cancelled
// afterwards: paid() no longer counts the order, so its deduction is not
// among the refunds either (review 5b80f72 B03-6). For queries that name
// the refund r and its order o.
const liveRefund = `NOT (r.pay_type = 'platform' AND o.acceptance_status IN ('cancelled', 'rejected'))`

// Brands narrows a page that can be read for the whole store or by brand
// (docs/MULTI_BRAND_DESIGN.md §12) to some of the store's brands; nil is the
// whole store, which is the only view that shows the cash drawer, since the
// cash of every brand is in one drawer.

// ReconRow is one payment method's takings.
type ReconRow struct {
	PayType   string `json:"pay_type"`
	ChannelID int64  `json:"channel_id"`
	// PlatformID is the delivery platform of a "platform" row, whose amount is
	// what the platform owes the store (receivableSQL).
	PlatformID int64             `json:"platform_id"`
	Name       string            `json:"name"`
	Names      map[string]string `json:"names"`
	Count      int               `json:"count"`
	Amount     int64             `json:"amount"`
	Dine       int64             `json:"dine"`
	Takeaway   int64             `json:"takeaway"` // delivery and pickup
	// online only: how many the owner found arrived, found wrong, or has not checked
	OK        int `json:"ok"`
	Problem   int `json:"problem"`
	Unchecked int `json:"unchecked"`
	// stored value only: its principal and bonus parts
	Principal int64 `json:"principal,omitempty"`
	Bonus     int64 `json:"bonus,omitempty"`
}

// ReconCash is where the cash of the period is.
type ReconCash struct {
	Counter int64 `json:"counter"` // paid in cash at the store: tables and pickups
	// RiderCollected is what riders took in at the door in the period;
	// RiderPending of it what was not handed in and checked by the end of
	// the period. RiderReturned is what riders handed in in the period, on
	// the day the store checked it, whenever they took it in; RiderEarlier of
	// it what they took in before the period (rule P3, review 2e50bcc M02).
	RiderCollected int64 `json:"rider_collected"`
	RiderReturned  int64 `json:"rider_returned"`
	RiderEarlier   int64 `json:"rider_earlier"`
	RiderPending   int64 `json:"rider_pending"`
	// Change customers had put into their balances instead of getting it
	// back at the door (docs/CHANGE_TO_BALANCE_DESIGN.md §4.8, LQ16): cash
	// the riders hold besides the orders' and hand in with it, no takings.
	// ChangeTaken is what riders took of it in the period (ChangeCount
	// orders), ChangePending of it what was not handed in by its end,
	// ChangeIn what they handed in in the period, on the day the store
	// checked it. None of it is in the four figures above.
	ChangeTaken   int64 `json:"change_taken"`
	ChangeCount   int   `json:"change_count"`
	ChangePending int64 `json:"change_pending"`
	ChangeIn      int64 `json:"change_in"`
	// Refunded is cash given back for dishes in the period: on the day the
	// cash left the drawer, which for a refund first put into a balance and
	// then paid in cash after all is the day it was changed.
	Refunded int64 `json:"refunded"`
	// TopUp is the difference of orders paid in advance that came in cash
	// (dishes added after they were paid), part of the cash row. LateCash is
	// cash taken at the store for orders a rider collected too little for,
	// part of Counter. Waived is what the store let go of such orders, in no
	// row. RiderShort is what riders did not collect in the period on orders
	// still unpaid: nobody has said yet whether it came in.
	TopUp      int64 `json:"top_up"`
	LateCash   int64 `json:"late_cash"`
	Waived     int64 `json:"waived"`
	RiderShort int64 `json:"rider_short"`
	// StoredIn is cash taken for stored value, less top-ups undone; StoredOut
	// stored value paid back in cash (docs/STORED_VALUE_DESIGN.md §10).
	StoredIn  int64 `json:"stored_in"`
	StoredOut int64 `json:"stored_out"`
	// Overpaid is cash taken in advance beyond what the orders came to, less
	// what of it went back from the drawer (ReconOverpaid).
	Overpaid int64 `json:"overpaid"`
	// CourierOver is cash outside couriers handed over beyond what their
	// orders came to, less what of it went back to them from the drawer
	// (ReconOverpaid.CourierIn, CourierOut; PS12).
	CourierOver int64 `json:"courier_over"`
	// PacksIn is cash taken for session cards, PacksOut cards given back in
	// cash (BK6); Tips is cash tips less those given back in cash (G8).
	PacksIn  int64 `json:"packs_in"`
	PacksOut int64 `json:"packs_out"`
	Tips     int64 `json:"tips"`
	// ClaimsOut is cash paid for parcel claims from the drawer: claims paid
	// in cash, and claims paid into a balance turned into cash (JY12).
	ClaimsOut int64 `json:"claims_out"`
	// StaffOut is cash paid to the staff from the drawer less what of it was
	// undone; StaffIn cash the staff handed back (ReconStaff, P7).
	StaffOut int64 `json:"staff_out"`
	StaffIn  int64 `json:"staff_in"`
	// SupplierOut is cash paid to suppliers from the drawer less what of it
	// was undone: for staff purchases (P7) and for the goods taken in
	// (ReconSuppliers, KC15); SupplierIn cash suppliers gave back into it,
	// less what of it was undone.
	SupplierOut int64 `json:"supplier_out"`
	SupplierIn  int64 `json:"supplier_in"`
	// FloatOut is the change float given to riders from the drawer; FloatIn
	// what of floats came back into it, with gaps handed in after all
	// (LQ8, docs/CASH_CHANGE_DESIGN.md §5.4). FloatOwed is all that is out
	// now and the gaps not settled, of any day (Reconcile.Floats by rider).
	// Not takings.
	FloatOut  int64 `json:"float_out"`
	FloatIn   int64 `json:"float_in"`
	FloatOwed int64 `json:"float_owed"`
	// Expected is what the drawer should hold: cash at the store plus what
	// riders handed in, less cash refunds, plus stored value in cash less
	// stored value paid back in cash, plus cash taken in advance beyond what
	// the orders came to and not given back, plus cards sold in cash less
	// cards given back in cash, plus cash tips, less cash paid for claims,
	// less cash paid to the staff and to suppliers, plus cash the staff
	// handed back and suppliers gave back, less the riders' floats given
	// plus what of them came back.
	Expected int64 `json:"expected"`
}

// ReconStored is the period's stored value (docs/STORED_VALUE_DESIGN.md
// §10): money taken in advance, not takings. Top-ups count on the day they
// were paid, undoing on the day it was done.
type ReconStored struct {
	Count   int   `json:"count"`
	Paid    int64 `json:"paid"`  // principal taken in
	Bonus   int64 `json:"bonus"` // bonus given with it
	Cash    int64 `json:"cash"`
	Card    int64 `json:"card"`
	Online  int64 `json:"online"`
	Revoked int64 `json:"revoked"` // principal of top-ups undone
	// RevokedCash is the part of Revoked given back from the drawer.
	RevokedCash int64 `json:"revoked_cash"`
	// RevokedBonus is the bonus of the top-ups undone.
	RevokedBonus int64 `json:"revoked_bonus"`
	// Spent is stored value spent on the period's orders: principal and bonus.
	SpentPrincipal int64 `json:"spent_principal"`
	SpentBonus     int64 `json:"spent_bonus"`
	// Cashouts: stored value paid back; CashoutCash of it from the drawer.
	Cashouts    int   `json:"cashouts"`
	PaidOut     int64 `json:"paid_out"`
	CashoutCash int64 `json:"cashout_cash"`
	Clawback    int64 `json:"clawback"`
	// ChangeIn is change of orders paid at the door that customers had put
	// into their stored value in the period (ChangeCount orders), less what
	// of it was taken out again: no top-up, no bonus on it, counted the day
	// it was stored (docs/CHANGE_TO_BALANCE_DESIGN.md §4.8). Its cash comes
	// into the drawer with the riders' (ReconCash.ChangeIn).
	ChangeIn    int64 `json:"change_in"`
	ChangeCount int   `json:"change_count"`
}

// ReconRefunds is money given back by dish in the period, whenever the
// order was paid (docs/PRICING_REVIEW.md, problem 7).
type ReconRefunds struct {
	Count int   `json:"count"`
	Total int64 `json:"total"`
	Cash  int64 `json:"cash"`
	// ToCredit went into customers' store balances: no money left the store
	// (docs/REFUND_BALANCE_DESIGN.md §10.2).
	ToCredit int64 `json:"to_credit"`
	// ToStored went back into stored value (part of to_credit in the
	// database, apart here).
	ToStored int64 `json:"to_stored"`
}

// ReconClaims is what the store paid for parcel claims in the period
// (赔付支出, docs/PARCEL_DESIGN.md §5.7, JY12): not refunds, nothing of the
// orders changes. Total is what was paid into balances and outside the
// system on the days the claims were decided; Revoked is what was paid
// into balances and turned into cash in the period (its cash leaves the
// drawer then; it does not add to Total, it was counted when paid).
type ReconClaims struct {
	Count       int   `json:"count"`
	ToBalance   int64 `json:"to_balance"`
	Offline     int64 `json:"offline"`
	OfflineCash int64 `json:"offline_cash"`
	Revoked     int64 `json:"revoked"`
	RevokedCash int64 `json:"revoked_cash"`
	Total       int64 `json:"total"`
}

// ReconCouriers is what outside couriers charged for the orders handed to
// them in the period (docs/DISPATCH_DESIGN.md PS5), as the staff typed it:
// for reference only. The store paid it in the courier's app, not from the
// drawer; it is no part of the takings, the totals or the cash expected.
type ReconCouriers struct {
	Count int   `json:"count"`
	Fee   int64 `json:"fee"`
}

// ReconOverpaid is what orders paid in advance took in beyond what they came
// to (dishes taken off, or cancelled), and what of it the staff gave back
// (overpaid.go, docs/PRICING_CHECK.md P6). It is not takings: the orders
// count at what they came to. In counts on the day the order was paid, Out
// on the day the money went back; Owed is all that is still to go back, of
// any day.
type ReconOverpaid struct {
	In         int64 `json:"in"`
	CashIn     int64 `json:"cash_in"`
	Out        int64 `json:"out"`
	CashOut    int64 `json:"cash_out"`
	Owed       int64 `json:"owed"`
	OwedOrders int   `json:"owed_orders"`
	// What outside couriers handed over as they left beyond what their
	// orders came to afterwards (PS12), all of it cash: CourierIn on the day
	// the order was paid, CourierOut on the day it went back to the courier,
	// CourierOwed all that is still to go back. It is no part of the four
	// figures above, which are the customers' money.
	CourierIn         int64 `json:"courier_in"`
	CourierOut        int64 `json:"courier_out"`
	CourierOwed       int64 `json:"courier_owed"`
	CourierOwedOrders int   `json:"courier_owed_orders"`
}

// CashCount is the cash counted in the drawer on one day.
type CashCount struct {
	Day       string    `json:"day"`
	Expected  int64     `json:"expected"`
	Counted   int64     `json:"counted"`
	Note      string    `json:"note"`
	CountedBy string    `json:"counted_by"`
	At        time.Time `json:"at"`
	// Corrections is how often a shift's count was put right afterwards.
	Corrections int `json:"corrections,omitempty"`
}

// Diff is what the count found more (or, negative, less) than expected.
func (k CashCount) Diff() int64 { return k.Counted - k.Expected }

// DrawerLine is one of the sums the drawer's cash is made of: below 0 for
// what went out of it.
type DrawerLine struct {
	Kind   string // the figure's name in ReconCash's JSON
	Amount int64
}

// Drawer is what Expected is made of, line by line: Expected is their sum,
// and what lists them (the exports) adds up to it.
func (c ReconCash) Drawer() []DrawerLine {
	return []DrawerLine{
		{"counter", c.Counter}, {"rider_returned", c.RiderReturned}, {"change_in", c.ChangeIn}, {"refunded", -c.Refunded},
		{"stored_in", c.StoredIn}, {"stored_out", -c.StoredOut}, {"overpaid", c.Overpaid}, {"courier_over", c.CourierOver},
		{"packs_in", c.PacksIn}, {"packs_out", -c.PacksOut}, {"tips", c.Tips}, {"claims_out", -c.ClaimsOut},
		{"staff_out", -c.StaffOut}, {"staff_in", c.StaffIn}, {"supplier_out", -c.SupplierOut}, {"supplier_in", c.SupplierIn},
		{"float_out", -c.FloatOut}, {"float_in", c.FloatIn},
	}
}

// ReconDiscounts is what the store gave away in the period.
type ReconDiscounts struct {
	Promotion int64 `json:"promotion"`
	Coupon    int64 `json:"coupon"`
	Staff     int64 `json:"staff"`     // percentage off at checkout
	RoundOff  int64 `json:"round_off"` // round-offs and typed amounts
	// CashRound is what cash was rounded by when it was taken (LQ6): the
	// store's, on its own line, not a discount at checkout; less than 0 when
	// the local rule rounded up more than down.
	CashRound int64 `json:"cash_round"`
	// PlatformMerchant is the store's own offers on delivery platforms;
	// PlatformSubsidy the platforms' discounts on them, which the platforms pay
	// and so are not part of Total.
	PlatformMerchant int64 `json:"platform_merchant"`
	PlatformSubsidy  int64 `json:"platform_subsidy"`
	Total            int64 `json:"total"`
	// HQ is the part of Total the head office pays for (its promotions and
	// coupons, LS4); the rest is the store's own.
	HQ int64 `json:"hq"`
}

type Reconcile struct {
	Timezone  string         `json:"timezone"`
	From      string         `json:"from"`
	To        string         `json:"to"`
	Currency  string         `json:"currency"`
	Count     int            `json:"count"`
	Total     int64          `json:"total"`
	Rows      []ReconRow     `json:"rows"`
	Cash      ReconCash      `json:"cash"`
	Discounts ReconDiscounts `json:"discounts"`
	Refunds   ReconRefunds   `json:"refunds"`
	Stored    ReconStored    `json:"stored"`
	// Packs is the period's session cards and Tips its tips (service
	// orders; docs/SERVICE_DESIGN.md §5.12).
	Packs    ReconPacks    `json:"packs"`
	Tips     ReconTips     `json:"tips"`
	Overpaid ReconOverpaid `json:"overpaid"`
	// Claims is what parcel claims paid in the period.
	Claims ReconClaims `json:"claims"`
	// Couriers is what outside couriers charged, for reference (PS5).
	Couriers ReconCouriers `json:"couriers"`
	// Staff is the money between the store and its staff (whole store only).
	Staff ReconStaff `json:"staff"`
	// Floats is the riders' change float out now and the gaps not settled,
	// by rider (whole store only, LQ8).
	Floats []ReconFloat `json:"floats"`
	// paying the suppliers of the goods taken in (进货付款, the whole store
	// only, KC15)
	Suppliers ReconSuppliers `json:"suppliers"`
	// FailKept is what of Total failed deliveries closed for the customer's
	// fault kept of what was paid (docs/DELIVERY_FAIL_DESIGN.md SB4): 其中送失败扣下.
	FailKept int64 `json:"fail_kept"`
	// Net is Total less the refunds.
	Net int64 `json:"net"`
	// Problems counts online payments marked wrong, in any period.
	Problems int `json:"problems"`
	// CashCount is the day's count when the period is one day.
	CashCount *CashCount `json:"cash_count"`
	// ShiftCounts sums up the counts made at the end of that day's shifts
	// (docs/SHIFT_DESIGN.md §5.5); nil when no shift was counted.
	ShiftCounts *ShiftCountSum `json:"shift_counts,omitempty"`
	// Platforms is the delivery platforms' block; Types the takings by order type.
	Platforms []ReconPlatform `json:"platforms"`
	Types     []ReconType     `json:"types"`
	// Whole is the whole store's view: only it shows the cash drawer (Cash
	// and CashCount are empty otherwise). Brands is the takings by brand.
	Whole  bool         `json:"whole"`
	Brands []ReconBrand `json:"brands"`
}

// ReconBrand is one brand's share of the period (rule R: the brands add up
// to the view they are part of).
type ReconBrand struct {
	BrandID int64  `json:"brand_id"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Amount  int64  `json:"amount"`
	Refunds int64  `json:"refunds"`
	// Platform is what the platforms owe for the brand's shops, Commission
	// what they charge for them.
	Platform   int64 `json:"platform"`
	Commission int64 `json:"commission"`
}

// Reconciliation sums up a period's takings by payment method, of the whole
// store (brands nil) or of some of its brands.
func (a *App) Reconciliation(ctx context.Context, branchID int64, brands []int64, from, to string) (*Reconcile, error) {
	return a.reconcile(ctx, branchID, brands, reconWin{from: from, to: to})
}

// reconcile is Reconciliation for any period. A period of shifts has no
// platform, order type and brand blocks and no cash count: the shift report
// has its own.
func (a *App) reconcile(ctx context.Context, branchID int64, brands []int64, w reconWin) (*Reconcile, error) {
	from, to := w.from, w.to
	paidInPeriod := w.paid()
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &Reconcile{Timezone: b.Timezone, From: from, To: to, Currency: b.Currency, Rows: []ReconRow{}, Whole: brands == nil,
		Brands: []ReconBrand{}, Floats: []ReconFloat{}}
	rows, err := a.DB.Query(ctx, `SELECT `+payTypeSQL+` AS pt, COALESCE(o.pay_channel_id, 0),
			CASE WHEN `+payTypeSQL+` = 'platform' THEN COALESCE(o.platform_id, 0) ELSE 0 END,
			COALESCE(max(c.name), max(dp.name), max(o.pay_method), ''), COALESCE(max(c.names::text), max(dp.names::text), '{}'),
			count(*), COALESCE(sum(`+takenSQL+`), 0),
			COALESCE(sum(`+takenSQL+`) FILTER (WHERE o.service_type = 'dine_in'), 0),
			COALESCE(sum(`+takenSQL+`) FILTER (WHERE o.service_type <> 'dine_in'), 0),
			count(*) FILTER (WHERE pc.status = 'ok'), count(*) FILTER (WHERE pc.status = 'problem'),
			count(*) FILTER (WHERE pc.status IS NULL), COALESCE(sum(`+topupSQL+`), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id
			LEFT JOIN pay_channels c ON c.id = o.pay_channel_id
			LEFT JOIN payment_checks pc ON pc.order_id = o.id
			LEFT JOIN delivery_platforms dp ON dp.id = o.platform_id
		WHERE `+paidInPeriod+`
		GROUP BY 1, 2, 3 ORDER BY CASE `+payTypeSQL+` WHEN 'cash' THEN 0 WHEN 'card' THEN 1 WHEN 'online' THEN 2 ELSE 3 END,
			min(COALESCE(c.sort, dp.sort, 999)), 2, 3`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r ReconRow
		var names string
		var topUp int64
		if err := rows.Scan(&r.PayType, &r.ChannelID, &r.PlatformID, &r.Name, &names, &r.Count, &r.Amount, &r.Dine, &r.Takeaway,
			&r.OK, &r.Problem, &r.Unchecked, &topUp); err != nil {
			rows.Close()
			return nil, err
		}
		// the cash part of orders paid in advance another way is cash
		// (rule P1): it is in the cash row, not in the row of their method
		out.Cash.TopUp += topUp
		r.Names = jsonNames(names)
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
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Cash.TopUp > 0 {
		i := slices.IndexFunc(out.Rows, func(r ReconRow) bool { return r.PayType == "cash" })
		if i < 0 {
			out.Rows = slices.Insert(out.Rows, 0, ReconRow{PayType: "cash", Names: map[string]string{}})
			i = 0
		}
		out.Rows[i].Amount += out.Cash.TopUp
		out.Rows[i].Takeaway += out.Cash.TopUp
		out.Total += out.Cash.TopUp
	}
	// what store balances paid (docs/REFUND_BALANCE_DESIGN.md §10.2): its own
	// row, whatever paid the rest; its orders are already counted above
	// and stored value its own (docs/STORED_VALUE_DESIGN.md §10)
	credit := ReconRow{PayType: "store_credit", Names: map[string]string{}}
	stored := ReconRow{PayType: "stored_value", Names: map[string]string{}}
	const refundCredit = `(o.credit_paid - o.stored_principal_paid - o.stored_bonus_paid)`
	const storedPaid = `(o.stored_principal_paid + o.stored_bonus_paid)`
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+refundCredit+` > 0), COALESCE(sum(`+refundCredit+`), 0),
			COALESCE(sum(`+refundCredit+`) FILTER (WHERE o.service_type = 'dine_in'), 0),
			COALESCE(sum(`+refundCredit+`) FILTER (WHERE o.service_type <> 'dine_in'), 0),
			count(*) FILTER (WHERE `+storedPaid+` > 0), COALESCE(sum(`+storedPaid+`), 0),
			COALESCE(sum(`+storedPaid+`) FILTER (WHERE o.service_type = 'dine_in'), 0),
			COALESCE(sum(`+storedPaid+`) FILTER (WHERE o.service_type <> 'dine_in'), 0),
			COALESCE(sum(o.stored_principal_paid), 0), COALESCE(sum(o.stored_bonus_paid), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+paidInPeriod+` AND o.credit_paid > 0`,
		branchID, from, to, brands).Scan(&credit.Count, &credit.Amount, &credit.Dine, &credit.Takeaway,
		&stored.Count, &stored.Amount, &stored.Dine, &stored.Takeaway, &stored.Principal, &stored.Bonus); err != nil {
		return nil, err
	}
	// what session cards paid (BK6): a row of its own, like stored value
	if err := packRecon(ctx, a.DB, branchID, brands, w, &out.Packs); err != nil {
		return nil, err
	}
	pack := ReconRow{PayType: "pack", Names: map[string]string{}, Count: out.Packs.Orders, Amount: out.Packs.Paid,
		Takeaway: out.Packs.Paid, Principal: out.Packs.Principal, Bonus: out.Packs.Discount}
	for _, r := range []ReconRow{credit, stored, pack} {
		if r.Count > 0 {
			out.Total += r.Amount
			out.Rows = append(out.Rows, r)
		}
	}
	out.Stored.SpentPrincipal, out.Stored.SpentBonus = stored.Principal, stored.Bonus
	if err := storedRecon(ctx, a.DB, branchID, brands, w, &out.Stored); err != nil {
		return nil, err
	}
	// tips (G8): apart from the takings
	if err := tipRecon(ctx, a.DB, branchID, brands, w, &out.Tips); err != nil {
		return nil, err
	}
	// cash at the counter: orders paid in cash at the store, the difference
	// of prepaid pickups (P1), and what came in afterwards for orders a
	// rider collected too little for (P2). The difference is counted once:
	// an order corrected to cash afterwards has it in its own amount too.
	if err := a.DB.QueryRow(ctx, `SELECT
			COALESCE(sum(`+cameToSQL+` - o.credit_paid - `+topupSQL+` - o.pack_paid) FILTER (WHERE `+payTypeSQL+` = 'cash' AND cc.id IS NULL), 0)
				+ COALESCE(sum(`+topupSQL+`) FILTER (WHERE cc.id IS NULL), 0) + COALESCE(sum(o.late_cash), 0),
			COALESCE(sum(o.late_cash), 0), COALESCE(sum(o.short_waived), 0),
			COALESCE(sum(GREATEST(0, o.discount - o.platform_subsidy - COALESCE((SELECT sum(d.amount) FROM order_discounts d
				WHERE d.order_id = o.id AND d.kind NOT IN ('promotion','dish_promotion') AND d.funded_by = 'store'), 0)))
				FILTER (WHERE `+liveSQL+`), 0),
			COALESCE(sum(o.staff_discount) FILTER (WHERE `+liveSQL+`), 0), COALESCE(sum(o.round_off) FILTER (WHERE `+liveSQL+`), 0),
			COALESCE(sum(o.cash_round) FILTER (WHERE `+liveSQL+`), 0), COALESCE(sum(o.fail_kept), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id
			LEFT JOIN cash_collections cc ON cc.order_id = o.id
		WHERE `+paidInPeriod, branchID, from, to, brands).Scan(&out.Cash.Counter, &out.Cash.LateCash, &out.Cash.Waived,
		&out.Discounts.Promotion, &out.Discounts.Staff, &out.Discounts.RoundOff, &out.Discounts.CashRound, &out.FailKept); err != nil {
		return nil, err
	}
	// What riders took in counts on the day they took it, whether or not it
	// was all that was due: the cash of an order collected short is in the
	// rider's hands, then in the drawer, like any other (P3). It comes into
	// the drawer on the day the store checks what they handed in
	// (reconciled_at), which may be a later day: a day looked at again after
	// that stays as it was (review 2e50bcc M02, sample S36). A shift's
	// figures are worked out the same way, so the shifts of a day still add
	// up to the day.
	took, handed := w.in("cc.created_at"), w.in("COALESCE(cc.reconciled_at, cc.created_at)")
	// What a rider hands in for an order is its cash and the change of it
	// that went into the customer's balance (LQ16): the order's cash first,
	// the change stored with what is handed in beyond it. The two are kept
	// apart: the change is the customers' money, not takings.
	const all = `COALESCE(cc.amount_returned, cc.amount_collected + cc.change_in)`
	const chg = `LEAST(cc.change_in, GREATEST(0, ` + all + ` - cc.amount_collected))`
	const back = `(` + all + ` - ` + chg + `)`
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(cc.amount_collected) FILTER (WHERE `+took+`), 0),
			COALESCE(sum(`+back+`) FILTER (WHERE cc.reconcile_status <> 'pending' AND `+handed+`), 0),
			COALESCE(sum(`+back+`) FILTER (WHERE cc.reconcile_status <> 'pending' AND `+handed+` AND (`+took+`) IS NOT TRUE), 0),
			COALESCE(sum(cc.amount_collected) FILTER (WHERE `+took+` AND (cc.reconcile_status = 'pending' OR (`+handed+`) IS NOT TRUE)), 0),
			COALESCE(sum(GREATEST(0, cc.amount_due - cc.amount_collected)) FILTER (WHERE o.payment_status = 'unpaid' AND `+took+`), 0),
			COALESCE(sum(cc.change_in) FILTER (WHERE `+took+`), 0),
			count(*) FILTER (WHERE cc.change_in > 0 AND `+took+`),
			COALESCE(sum(cc.change_in) FILTER (WHERE `+took+` AND (cc.reconcile_status = 'pending' OR (`+handed+`) IS NOT TRUE)), 0),
			COALESCE(sum(`+chg+`) FILTER (WHERE cc.reconcile_status <> 'pending' AND `+handed+`), 0)
		FROM cash_collections cc JOIN orders o ON o.id = cc.order_id JOIN branches b ON b.id = cc.branch_id
		WHERE cc.branch_id = $1 AND (`+w.near("cc.created_at")+` OR `+w.near("cc.reconciled_at")+`)
			AND (`+took+` OR (cc.reconcile_status <> 'pending' AND `+handed+`))
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`, branchID, from, to, brands).Scan(&out.Cash.RiderCollected,
		&out.Cash.RiderReturned, &out.Cash.RiderEarlier, &out.Cash.RiderPending, &out.Cash.RiderShort,
		&out.Cash.ChangeTaken, &out.Cash.ChangeCount, &out.Cash.ChangePending, &out.Cash.ChangeIn); err != nil {
		return nil, err
	}
	// The cash of a refund left the drawer on the day of the refund; of one
	// first put into a balance and paid in cash after all, on the day it was
	// changed (the amount taken back out of the balance).
	if err := a.DB.QueryRow(ctx, `SELECT
			COALESCE((SELECT sum(r.amount - r.to_credit - r.revoked_credit) FROM order_refunds r JOIN orders o ON o.id = r.order_id
				WHERE r.branch_id = b.id AND r.pay_type = 'cash' AND `+w.in("r.created_at")+`
					AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))), 0)
			+ COALESCE((SELECT sum(r.revoked_credit) FROM order_refunds r JOIN orders o ON o.id = r.order_id
				WHERE r.branch_id = b.id AND r.revoked_at IS NOT NULL AND `+w.in("r.revoked_at")+`
					AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))), 0)
		FROM branches b WHERE b.id = $1`, branchID, from, to, brands).Scan(&out.Cash.Refunded); err != nil {
		return nil, err
	}
	// The refunds as they were made that day: one put into a balance and
	// changed to cash later stays "into a balance" here (to_credit +
	// revoked_credit is what went in); its cash leaves the drawer on the
	// day it was changed (Cash.Refunded above). docs/PRICING_CHECK.md S32.
	if err := a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(r.amount), 0),
			COALESCE(sum(r.amount - r.to_credit - r.revoked_credit) FILTER (WHERE r.pay_type = 'cash'), 0),
			COALESCE(sum(r.to_credit + r.revoked_credit - r.principal_part - r.bonus_part), 0), COALESCE(sum(r.principal_part + r.bonus_part), 0)
		FROM order_refunds r JOIN branches b ON b.id = r.branch_id JOIN orders o ON o.id = r.order_id
		WHERE r.branch_id = $1 AND `+w.in("r.created_at")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4)) AND `+liveRefund,
		branchID, from, to, brands).Scan(&out.Refunds.Count, &out.Refunds.Total, &out.Refunds.Cash, &out.Refunds.ToCredit,
		&out.Refunds.ToStored); err != nil {
		return nil, err
	}
	if err := overpaidRecon(ctx, a.DB, branchID, brands, w, &out.Overpaid); err != nil {
		return nil, err
	}
	if err := claimsRecon(ctx, a.DB, branchID, brands, w, &out.Claims); err != nil {
		return nil, err
	}
	// outside couriers' fees, on the day the order went with them, cancelled
	// ones at what was typed (PS5): counted nowhere else
	if err := a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(j.fee), 0)
		FROM courier_jobs j JOIN orders o ON o.id = j.order_id JOIN branches b ON b.id = j.branch_id
		WHERE j.branch_id = $1 AND `+w.in("j.created_at")+` AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`,
		branchID, w.from, w.to, brands).Scan(&out.Couriers.Count, &out.Couriers.Fee); err != nil {
		return nil, err
	}
	if out.Whole {
		if err := staffRecon(ctx, a.DB, branchID, w, &out.Staff); err != nil {
			return nil, err
		}
		if err := supplierRecon(ctx, a.DB, branchID, w, &out.Suppliers); err != nil {
			return nil, err
		}
		if out.Floats, err = floatRecon(ctx, a.DB, branchID, w, &out.Cash); err != nil {
			return nil, err
		}
	}
	out.Net = out.Total - out.Refunds.Total
	out.Cash.StoredIn = out.Stored.Cash - out.Stored.RevokedCash
	out.Cash.StoredOut = out.Stored.CashoutCash
	out.Cash.Overpaid = out.Overpaid.CashIn - out.Overpaid.CashOut
	out.Cash.CourierOver = out.Overpaid.CourierIn - out.Overpaid.CourierOut
	out.Cash.PacksIn, out.Cash.PacksOut = out.Packs.Cash, out.Packs.PaidCash
	out.Cash.Tips = out.Tips.Cash - out.Tips.RefundedCash
	out.Cash.ClaimsOut = out.Claims.OfflineCash + out.Claims.RevokedCash
	out.Cash.StaffOut, out.Cash.StaffIn = out.Staff.CashOut-out.Staff.CashBack, out.Staff.CashIn
	out.Cash.SupplierOut = out.Staff.SupplierCash - out.Staff.SupplierBack + out.Suppliers.PayCash - out.Suppliers.PayBack
	out.Cash.SupplierIn = out.Suppliers.RefundCash - out.Suppliers.RefundBack
	for _, l := range out.Cash.Drawer() {
		out.Cash.Expected += l.Amount
	}
	// coupons the store paid for; and of what the store gave, what the head
	// office pays for (LS4, docs/CHAIN_DESIGN.md §10.1)
	if err := a.DB.QueryRow(ctx, `SELECT
			COALESCE(sum(d.amount) FILTER (WHERE d.kind NOT IN ('promotion','dish_promotion','platform_merchant_promo')), 0),
			COALESCE(sum(d.amount) FILTER (WHERE d.hq_funded), 0)
		FROM order_discounts d JOIN orders o ON o.id = d.order_id JOIN branches b ON b.id = o.branch_id
		WHERE `+paidInPeriod+` AND `+liveSQL+` AND d.funded_by = 'store'`,
		branchID, from, to, brands).Scan(&out.Discounts.Coupon, &out.Discounts.HQ); err != nil {
		return nil, err
	}
	// the two discounts of platform orders
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(d.amount) FILTER (WHERE d.kind = 'platform_merchant_promo'), 0),
			COALESCE(sum(d.amount) FILTER (WHERE d.kind = 'platform_promo'), 0)
		FROM order_discounts d JOIN orders o ON o.id = d.order_id JOIN branches b ON b.id = o.branch_id
		WHERE `+paidInPeriod+` AND o.order_type = 'platform'`, branchID, from, to, brands).
		Scan(&out.Discounts.PlatformMerchant, &out.Discounts.PlatformSubsidy); err != nil {
		return nil, err
	}
	out.Discounts.Total = out.Discounts.Promotion + out.Discounts.Coupon + out.Discounts.Staff + out.Discounts.RoundOff +
		out.Discounts.CashRound + out.Discounts.PlatformMerchant
	if w.shift {
		if !out.Whole {
			out.Cash = ReconCash{}
		}
		return out, nil
	}
	if out.Platforms, err = platformRecon(ctx, a.DB, branchID, brands, from, to); err != nil {
		return nil, err
	}
	if out.Types, err = typeRecon(ctx, a.DB, branchID, brands, from, to); err != nil {
		return nil, err
	}
	if out.Brands, err = brandRecon(ctx, a.DB, branchID, brands, from, to); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM payment_checks pc JOIN orders o ON o.id = pc.order_id
		WHERE pc.branch_id=$1 AND pc.status='problem' AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2))`, branchID, brands).
		Scan(&out.Problems); err != nil {
		return nil, err
	}
	if !out.Whole {
		// the drawer is the store's: a brand's view does not show it
		out.Cash = ReconCash{}
	}
	if from == to && out.Whole {
		out.CashCount, err = a.cashCount(ctx, a.DB, branchID, from)
		if err != nil {
			return nil, err
		}
		if out.ShiftCounts, err = shiftCountSum(ctx, a.DB, branchID, from); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// claimsRecon is the period's parcel claims: paid on the day they were
// decided, turned into cash on the day that was done.
func claimsRecon(ctx context.Context, q Querier, branchID int64, brands []int64, w reconWin, out *ReconClaims) error {
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(c.amount) FILTER (WHERE c.method = 'balance'), 0),
			COALESCE(sum(c.amount) FILTER (WHERE c.method = 'offline'), 0),
			COALESCE(sum(c.amount) FILTER (WHERE c.method = 'offline' AND c.offline_way = 'cash'), 0)
		FROM parcel_claims c JOIN orders o ON o.id = c.order_id JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND c.status = 'paid' AND `+w.in("c.decided_at")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`, branchID, w.from, w.to, brands).
		Scan(&out.Count, &out.ToBalance, &out.Offline, &out.OfflineCash); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(r.amount), 0), COALESCE(sum(r.amount) FILTER (WHERE r.way = 'cash'), 0)
		FROM parcel_claim_revokes r JOIN parcel_claims c ON c.id = r.claim_id JOIN orders o ON o.id = c.order_id
		JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND `+w.in("r.created_at")+` AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`,
		branchID, w.from, w.to, brands).Scan(&out.Revoked, &out.RevokedCash); err != nil {
		return err
	}
	out.Total = out.ToBalance + out.Offline
	return nil
}

// overpaidRecon fills what orders paid in advance took in too much in the
// period and what of it went back (ReconOverpaid).
func overpaidRecon(ctx context.Context, q Querier, branchID int64, brands []int64, w reconWin, out *ReconOverpaid) error {
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(`+overpaidSQL+`), 0),
			COALESCE(sum(`+overpaidSQL+`) FILTER (WHERE `+payTypeSQL+` = 'cash'), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+w.paidAll()+` AND `+prepaidSQL,
		branchID, w.from, w.to, brands).Scan(&out.In, &out.CashIn); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(x.amount), 0), COALESCE(sum(x.amount) FILTER (WHERE x.pay_type = 'cash'), 0)
		FROM order_overpaid_refunds x JOIN orders o ON o.id = x.order_id JOIN branches b ON b.id = x.branch_id
		WHERE x.branch_id = $1 AND x.payee = 'customer' AND `+w.in("x.created_at")+` AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`,
		branchID, w.from, w.to, brands).Scan(&out.Out, &out.CashOut); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(`+overpaidSQL+` - `+overpaidBackSQL+`), 0), count(*)
		FROM orders o WHERE o.branch_id = $1 AND `+owedBackSQL+`
			AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2))`, branchID, brands).Scan(&out.Owed, &out.OwedOrders); err != nil {
		return err
	}
	// what outside couriers handed over beyond what their orders came to
	// (PS12): in on the day the order was paid (the courier left with it),
	// out on the day it went back to the courier, all of it cash
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(`+courierOverSQL+`), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+w.paidAll()+` AND o.service_type = 'delivery'
			AND o.amount_received IS NOT NULL`, branchID, w.from, w.to, brands).Scan(&out.CourierIn); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(x.amount), 0)
		FROM order_overpaid_refunds x JOIN orders o ON o.id = x.order_id JOIN branches b ON b.id = x.branch_id
		WHERE x.branch_id = $1 AND x.payee = 'courier' AND `+w.in("x.created_at")+` AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`,
		branchID, w.from, w.to, brands).Scan(&out.CourierOut); err != nil {
		return err
	}
	return q.QueryRow(ctx, `SELECT COALESCE(sum(`+courierOverSQL+` - `+courierBackSQL+`), 0), count(*)
		FROM orders o WHERE o.branch_id = $1 AND o.id IN (SELECT j.order_id FROM courier_jobs j WHERE j.branch_id = $1 AND j.paid_in
				AND j.status IN ('active', 'done'))
			AND `+courierOverSQL+` > `+courierBackSQL+`
			AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2))`, branchID, brands).Scan(&out.CourierOwed, &out.CourierOwedOrders)
}

// storedRecon fills the period's top-ups, undoing and paying back. A
// brand's view has the top-ups taken at its brands; stored value paid back
// is the store's, so only the whole store's view has it.
func storedRecon(ctx context.Context, q Querier, branchID int64, brands []int64, w reconWin, out *ReconStored) error {
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE t.paid_at IS NOT NULL AND `+w.in("t.paid_at")+`),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+`), 0),
			COALESCE(sum(t.bonus) FILTER (WHERE `+w.in("t.paid_at")+`), 0),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+` AND t.pay_type = 'cash'), 0),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+` AND t.pay_type = 'card'), 0),
			COALESCE(sum(t.pay) FILTER (WHERE `+w.in("t.paid_at")+` AND t.pay_type = 'online'), 0),
			COALESCE(sum(t.pay) FILTER (WHERE t.status = 'revoked' AND `+w.in("t.revoked_at")+`), 0),
			COALESCE(sum(t.pay) FILTER (WHERE t.status = 'revoked' AND `+w.in("t.revoked_at")+` AND t.pay_type = 'cash'), 0),
			COALESCE(sum(t.bonus) FILTER (WHERE t.status = 'revoked' AND `+w.in("t.revoked_at")+`), 0)
		FROM topups t JOIN branches b ON b.id = t.branch_id
		WHERE t.branch_id = $1 AND t.status IN ('paid', 'revoked') AND ($4::bigint[] IS NULL OR t.brand_id = ANY($4))`,
		branchID, w.from, w.to, brands).Scan(&out.Count, &out.Paid, &out.Bonus, &out.Cash, &out.Card, &out.Online, &out.Revoked,
		&out.RevokedCash, &out.RevokedBonus); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(p.amount), 0), count(DISTINCT j.order_id) FILTER (WHERE j.kind = 'change_in')
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts wa ON wa.id = p.account_id AND wa.kind = 'stored_principal'
			JOIN orders o ON o.id = j.order_id JOIN branches b ON b.id = j.branch_id
		WHERE j.branch_id = $1 AND j.kind IN ('change_in', 'change_revoke') AND `+w.in("j.created_at")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`, branchID, w.from, w.to, brands).
		Scan(&out.ChangeIn, &out.ChangeCount); err != nil {
		return err
	}
	if brands != nil {
		return nil
	}
	return q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(c.paid_out), 0),
			COALESCE(sum(c.paid_out) FILTER (WHERE c.pay_type = 'cash'), 0), COALESCE(sum(c.clawback), 0)
		FROM stored_cashouts c JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND `+w.in("c.created_at"), branchID, w.from, w.to).
		Scan(&out.Cashouts, &out.PaidOut, &out.CashoutCash, &out.Clawback)
}

func jsonNames(s string) map[string]string {
	out := map[string]string{}
	_ = json.Unmarshal([]byte(s), &out)
	return out
}

func (a *App) cashCount(ctx context.Context, q Querier, branchID int64, day string) (*CashCount, error) {
	var c CashCount
	var at time.Time
	err := q.QueryRow(ctx, `SELECT to_char(k.day, 'YYYY-MM-DD'), k.expected, k.counted, k.note,
			COALESCE(u.display_name, ''), k.created_at
		FROM cash_counts k LEFT JOIN users u ON u.id = k.counted_by
		WHERE k.branch_id=$1 AND k.day=$2::date AND k.shift_def_id IS NULL`, branchID, day).
		Scan(&c.Day, &c.Expected, &c.Counted, &c.Note, &c.CountedBy, &at)
	if isNoRows(err) {
		return nil, nil
	}
	c.At = at
	return &c, err
}

// SaveCashCount records the cash counted in the drawer on one day. What the
// drawer should hold is worked out again now, so a late payment is included.
func (a *App) SaveCashCount(ctx context.Context, branchID int64, day string, counted int64, note string, actor Actor) (*CashCount, error) {
	if err := billDays(day, day); err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	if counted < 0 || len([]rune(note)) > 200 {
		return nil, ErrValidation("invalid count")
	}
	r, err := a.Reconciliation(ctx, branchID, nil, day, day)
	if err != nil {
		return nil, err
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO cash_counts (branch_id, day, expected, counted, note, counted_by)
			VALUES ($1, $2::date, $3, $4, $5, $6)
			ON CONFLICT (branch_id, day) WHERE shift_def_id IS NULL DO UPDATE SET expected=$3, counted=$4, note=$5, counted_by=$6, created_at=now()`,
			branchID, day, r.Cash.Expected, counted, note, by); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "cash.counted", map[string]any{"day": day, "expected": r.Cash.Expected,
			"counted": counted, "note": note})
	})
	if err != nil {
		return nil, err
	}
	return a.cashCount(ctx, a.DB, branchID, day)
}

// OnlinePayment is one order paid online, with the owner's check.
type OnlinePayment struct {
	OrderID     int64             `json:"order_id"`
	OrderNo     string            `json:"order_no"`
	PublicNo    string            `json:"public_no"`
	PaidAt      time.Time         `json:"paid_at"`
	ServiceType string            `json:"service_type"`
	TableName   string            `json:"table_name"`
	ChannelID   int64             `json:"channel_id"`
	Method      string            `json:"method"`
	Names       map[string]string `json:"names"`
	Amount      int64             `json:"amount"`
	// Overpaid is what came in beyond the amount, to go back (P6).
	Overpaid  int64      `json:"overpaid"`
	Staff     string     `json:"staff"`  // the rider, or who placed it
	Status    string     `json:"status"` // "", ok, problem
	Note      string     `json:"note"`
	CheckedBy string     `json:"checked_by"`
	CheckedAt *time.Time `json:"checked_at"`
}

// OnlinePayments lists a period's online payments; channelID and status
// ("", ok, problem, unchecked) narrow it down.
func (a *App) OnlinePayments(ctx context.Context, branchID int64, brands []int64, from, to string, channelID int64, status string) ([]OnlinePayment, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	cond := ""
	switch status {
	case "":
	case "ok", "problem":
		cond = ` AND pc.status = '` + status + `'`
	case "unchecked":
		cond = ` AND pc.status IS NULL`
	default:
		return nil, ErrValidation("unknown status")
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.paid_at, o.service_type, o.table_name,
			COALESCE(o.pay_channel_id, 0), COALESCE(c.name, o.pay_method), COALESCE(c.names::text, '{}'), `+takenSQL+`, `+overpaidSQL+`,
			COALESCE((SELECT u.display_name FROM delivery_tasks t JOIN users u ON u.id = t.rider_id
				WHERE t.order_id = o.id AND t.status = 'delivered'), (SELECT u.display_name FROM users u WHERE u.id = o.placed_by), ''),
			COALESCE(pc.status, ''), COALESCE(pc.note, ''), COALESCE(cu.display_name, ''), pc.checked_at
		FROM orders o JOIN branches b ON b.id = o.branch_id
			LEFT JOIN pay_channels c ON c.id = o.pay_channel_id
			LEFT JOIN payment_checks pc ON pc.order_id = o.id
			LEFT JOIN users cu ON cu.id = pc.checked_by
		WHERE `+paidInPeriod+` AND `+payTypeSQL+` = 'online' AND ($5 = 0 OR o.pay_channel_id = $5)`+cond+`
		ORDER BY o.paid_at DESC, o.id DESC LIMIT 2000`, branchID, from, to, brands, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OnlinePayment{}
	for rows.Next() {
		var p OnlinePayment
		var names string
		if err := rows.Scan(&p.OrderID, &p.OrderNo, &p.PublicNo, &p.PaidAt, &p.ServiceType, &p.TableName, &p.ChannelID, &p.Method, &names,
			&p.Amount, &p.Overpaid, &p.Staff, &p.Status, &p.Note, &p.CheckedBy, &p.CheckedAt); err != nil {
			return nil, err
		}
		p.Names = jsonNames(names)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetPaymentChecks marks online payments as arrived ("ok"), wrong
// ("problem", with a note) or not checked yet ("").
// brands are those the person works on (nil: all): a batch with another
// brand's order in it is refused whole (review 2e50bcc M01).
func (a *App) SetPaymentChecks(ctx context.Context, branchID int64, orderIDs []int64, status, note string, actor Actor, brands []int64) error {
	note = strings.TrimSpace(note)
	switch {
	case len(orderIDs) == 0 || len(orderIDs) > 2000:
		return ErrValidation("choose the payments to mark")
	case status != "" && status != "ok" && status != "problem":
		return ErrValidation("status must be ok or problem")
	case status == "problem" && note == "":
		return ErrValidation("say what is wrong")
	case len([]rune(note)) > 200:
		return ErrValidation("the note is at most 200 characters")
	}
	if status != "problem" {
		note = ""
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		orderIDs = slices.Compact(slices.Sorted(slices.Values(orderIDs)))
		var n, theirs int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE $3::bigint[] IS NULL OR o.brand_id = ANY($3))
			FROM orders o WHERE o.id = ANY($1) AND o.branch_id = $2
			AND o.payment_status = 'paid' AND `+payTypeSQL+` = 'online'`, orderIDs, branchID, brands).Scan(&n, &theirs); err != nil {
			return err
		}
		if n != len(orderIDs) {
			return ErrValidation("only this store's paid online payments can be checked")
		}
		if theirs != n {
			return errNotYourBrand
		}
		if status == "" {
			if _, err := tx.Exec(ctx, `DELETE FROM payment_checks WHERE order_id = ANY($1)`, orderIDs); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `INSERT INTO payment_checks (order_id, branch_id, status, note, checked_by)
			SELECT unnest($1::bigint[]), $2, $3, $4, $5
			ON CONFLICT (order_id) DO UPDATE SET status=$3, note=$4, checked_by=$5, checked_at=now()`,
			orderIDs, branchID, status, note, by); err != nil {
			return err
		}
		for _, id := range orderIDs {
			if err := audit(ctx, tx, branchID, id, actor, "payment.checked", map[string]any{"status": status, "note": note}); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// PaymentCheck is an order's check on the order page.
type PaymentCheck struct {
	Status    string    `json:"status"`
	Note      string    `json:"note"`
	CheckedBy string    `json:"checked_by"`
	CheckedAt time.Time `json:"checked_at"`
}

func (a *App) OrderPaymentCheck(ctx context.Context, orderID int64) (*PaymentCheck, error) {
	var p PaymentCheck
	err := a.DB.QueryRow(ctx, `SELECT pc.status, pc.note, COALESCE(u.display_name, ''), pc.checked_at
		FROM payment_checks pc LEFT JOIN users u ON u.id = pc.checked_by WHERE pc.order_id=$1`, orderID).
		Scan(&p.Status, &p.Note, &p.CheckedBy, &p.CheckedAt)
	if isNoRows(err) {
		return nil, nil
	}
	return &p, err
}

// DiscountEntry is one order's discount at checkout.
type DiscountEntry struct {
	OrderID     int64     `json:"order_id"`
	OrderNo     string    `json:"order_no"`
	PublicNo    string    `json:"public_no"`
	At          time.Time `json:"at"`
	ServiceType string    `json:"service_type"`
	TableName   string    `json:"table_name"`
	PercentBP   int       `json:"percent_bp"`
	Mode        string    `json:"mode"`
	Staff       int64     `json:"staff"`
	RoundOff    int64     `json:"round_off"`
	Total       int64     `json:"total"`
	Reason      string    `json:"reason"`
	By          string    `json:"by"`
	ApprovedBy  string    `json:"approved_by"`
}

type DiscountByStaff struct {
	StaffID *int64 `json:"staff_id"` // nil: not written down who gave it
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Amount  int64  `json:"amount"`
}

type DiscountByPromo struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Scope  string `json:"scope"`
	Count  int    `json:"count"`
	Amount int64  `json:"amount"`
}

type DiscountLog struct {
	Entries []DiscountEntry   `json:"entries"`
	ByStaff []DiscountByStaff `json:"by_staff"`
	ByPromo []DiscountByPromo `json:"by_promo"`
}

// Discounts lists a period's discounts at checkout, totals them by who gave
// them, and totals the promotions (dine-in and delivery apart).
func (a *App) Discounts(ctx context.Context, branchID int64, brands []int64, from, to string) (*DiscountLog, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	out := &DiscountLog{Entries: []DiscountEntry{}, ByStaff: []DiscountByStaff{}, ByPromo: []DiscountByPromo{}}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.paid_at, o.service_type, o.table_name, o.adj_percent_bp,
			o.adj_mode, o.staff_discount, o.round_off, o.total, o.adj_reason, o.adj_by,
			COALESCE((SELECT u.display_name FROM users u WHERE u.id = o.adj_by), ''),
			COALESCE((SELECT u.display_name FROM users u WHERE u.id = o.adj_approved_by), '')
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE `+paidInPeriod+` AND `+liveSQL+` AND (o.adj_percent_bp > 0 OR o.adj_mode <> '')
		ORDER BY o.paid_at DESC, o.id DESC LIMIT 2000`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	// by the person, not by the name: two cashiers can share one
	// (review 5b80f72 B05-14)
	byStaff := map[int64]*DiscountByStaff{}
	var order []int64
	for rows.Next() {
		var e DiscountEntry
		var by *int64
		if err := rows.Scan(&e.OrderID, &e.OrderNo, &e.PublicNo, &e.At, &e.ServiceType, &e.TableName, &e.PercentBP, &e.Mode, &e.Staff,
			&e.RoundOff, &e.Total, &e.Reason, &by, &e.By, &e.ApprovedBy); err != nil {
			rows.Close()
			return nil, err
		}
		out.Entries = append(out.Entries, e)
		var key int64
		if by != nil {
			key = *by
		}
		s := byStaff[key]
		if s == nil {
			s = &DiscountByStaff{StaffID: by, Name: e.By}
			byStaff[key] = s
			order = append(order, key)
		}
		s.Count++
		s.Amount += e.Staff + e.RoundOff
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, n := range order {
		out.ByStaff = append(out.ByStaff, *byStaff[n])
	}
	slices.SortStableFunc(out.ByStaff, func(x, y DiscountByStaff) int { return cmp.Compare(y.Amount, x.Amount) })
	prs, err := a.DB.Query(ctx, `SELECT p.id, p.name, p.name_en, p.scope, count(*),
			COALESCE(sum(GREATEST(0, o.discount - o.platform_subsidy - COALESCE((SELECT sum(d.amount) FROM order_discounts d
				WHERE d.order_id = o.id AND d.kind <> 'promotion' AND d.funded_by = 'store'), 0))), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id JOIN promotions p ON p.id = o.promotion_id
		WHERE `+paidInPeriod+` AND `+liveSQL+`
		GROUP BY p.id ORDER BY p.scope, 6 DESC`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	defer prs.Close()
	for prs.Next() {
		var p DiscountByPromo
		if err := prs.Scan(&p.ID, &p.Name, &p.NameEn, &p.Scope, &p.Count, &p.Amount); err != nil {
			return nil, err
		}
		out.ByPromo = append(out.ByPromo, p)
	}
	return out, prs.Err()
}
