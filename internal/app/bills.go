package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Bills (docs/COUPON_DESIGN.md §8, §9): every delivery, pickup and service
// order of a period with what each discount took off, the sums per kind of
// discount, and the monthly statements of what the platform owes a store for
// its coupons. Days are the store's own days; a service order counts on the
// day it was booked for.

const billMaxDays = 366

// BillDiscount is one discount on one order, with where its coupon came from.
type BillDiscount struct {
	OrderDiscount
	Source string `json:"source"` // repurchase, claim, new_customer, manual; "" for a promotion
}

// BillOrder is one row of the bill. State is completed, cancelled, failed
// (delivery did not happen) or open; only completed orders count in the sums,
// and the others show 0 for what was paid.
type BillOrder struct {
	ID             int64     `json:"id"`
	BrandID        int64     `json:"brand_id"`
	OrderNo        string    `json:"order_no"` // the platform-wide order number (docs/ORDER_NO_DESIGN.md §6.2)
	PublicNo       string    `json:"public_no"`
	CreatedAt      time.Time `json:"created_at"`
	At             time.Time `json:"at"`   // when it counts: placed, a service order's booked time
	Kind           string    `json:"kind"` // goods, service, parcel
	ServiceType    string    `json:"service_type"`
	State          string    `json:"state"`
	Food           int64     `json:"food"` // the dishes at full price
	DeliveryFee    int64     `json:"delivery_fee"`
	Promotion      int64     `json:"promotion"`
	DishPromotion  int64     `json:"dish_promotion"`
	StoreFree      int64     `json:"store_free"`
	StoreThreshold int64     `json:"store_threshold"`
	StoreDelivery  int64     `json:"store_delivery"`
	PlatformFree   int64     `json:"platform_free"`
	// DeliveryPlatform is what a delivery platform (Grab, foodpanda) gave of
	// its own on its order. It is the platform's to pay with the order, not
	// ours: it has its own column and is in no "the platform owes" figure
	// (review 5b80f72 B05-3).
	DeliveryPlatform int64          `json:"delivery_platform"`
	Paid             int64          `json:"paid"`    // what the customer paid
	Takings          int64          `json:"takings"` // paid + the platform's coupon + a delivery platform's own discount
	Discounts        []BillDiscount `json:"discounts"`
	// PlatformFee is what the order owes the platform now: charged when it
	// was completed, less what refunds took off it (docs/PLATFORM_FEE_DESIGN.md
	// §4.6, FW11). The store owes it; it is no part of Paid or Takings.
	PlatformFee int64 `json:"platform_fee"`
}

func (o *BillOrder) add(x *BillOrder) {
	o.Food += x.Food
	o.DeliveryFee += x.DeliveryFee
	o.Promotion += x.Promotion
	o.DishPromotion += x.DishPromotion
	o.StoreFree += x.StoreFree
	o.StoreThreshold += x.StoreThreshold
	o.StoreDelivery += x.StoreDelivery
	o.PlatformFree += x.PlatformFree
	o.DeliveryPlatform += x.DeliveryPlatform
	o.Paid += x.Paid
	o.Takings += x.Takings
	o.PlatformFee += x.PlatformFee
}

type BillList struct {
	Timezone string      `json:"timezone"`
	From     string      `json:"from"`
	To       string      `json:"to"`
	Currency string      `json:"currency"`
	Orders   []BillOrder `json:"orders"`
	// Sum, Count and Done are of every order of the period that the filter
	// lets through, whichever page Orders is (docs/MERCHANT_PERF_DESIGN.md SD9)
	Sum   BillOrder `json:"sum"`   // completed orders only
	Count int       `json:"count"` // orders
	Done  int       `json:"done"`  // completed ones, those in Sum
	Shown int       `json:"shown"` // the rows in Orders
	Page  int       `json:"page"`  // from 1
	Size  int       `json:"size"`  // rows a page; 0: all of them
}

// orderDoneSQL is "the order is completed": goods and parcels delivered or
// picked up, a service order paid at the end (service_status 'done', which
// sets completed_at). Bills, the platform's monthly statements and its
// coupon figures all count by it, so a service booked in the mall with a
// platform coupon is paid back like a goods order (codex review 08d6ec0 H04,
// N2; docs/ORDER_KIND_DESIGN.md §8.4).
const orderDoneSQL = `(o.fulfillment_status IN ('delivered','picked_up') OR o.service_status = 'done')`

// billKindsSQL: the orders on a bill — delivery, pickup and parcels, and
// service orders (visit, home); eat-in has none of the coupons it is about.
const billKindsSQL = `o.service_type IN ('delivery','pickup','visit','home')`

// billAtSQL is when an order counts on the bill: placed, or for a service
// order the time it was booked for (the day it happens, K6).
const billAtSQL = `(CASE WHEN o.kind = 'service' THEN o.starts_at ELSE o.created_at END)`

// billOnDays: the order counts on the bill of one of the store's days. The
// two times it may count by are named apart first, each has its index.
func billOnDays(from, to string) string {
	return billAt(func(col string) string { return nearDays(col, from, to) },
		func(col string) string { return onDays(col, "b.timezone", from, to) })
}

func billAt(near, in func(col string) string) string {
	return `((o.kind <> 'service' AND ` + near("o.created_at") + `) OR (o.kind = 'service' AND ` + near("o.starts_at") + `))
		AND ` + in(billAtSQL)
}

const billState = `CASE WHEN ` + orderDoneSQL + ` THEN 'completed'
	WHEN o.acceptance_status IN ('rejected','cancelled') THEN 'cancelled'
	WHEN o.fulfillment_status = 'delivery_failed' THEN 'failed' ELSE 'open' END`

// billDays checks a period of the store's days.
func billDays(from, to string) error {
	f, err1 := time.Parse("2006-01-02", from)
	t, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil {
		return ErrValidation("from and to must be dates like 2026-11-21")
	}
	if t.Before(f) {
		return ErrValidation("to is before from")
	}
	if t.Sub(f) >= billMaxDays*24*time.Hour { // both days are read
		return ErrValidation("the period is too long")
	}
	return nil
}

// billPageRows is how many orders a page of the bill has (a var for the
// tests); billReadRows how many one read of the stable interface has at most
// (its export has them all).
var billPageRows = 100

const billReadRows = 2000

// BillsPage is a page of the bill, from 1, the newest orders first, with the
// sums of the whole period. filter: "" all, "coupon" any coupon, "none" no
// discount at all, or one kind (promotion, store_free, ...). brands narrows it
// to some of the store's brands (nil: the whole store).
func (a *App) BillsPage(ctx context.Context, branchID int64, brands []int64, from, to, filter string, page int) (*BillList, error) {
	return a.bills(ctx, branchID, brands, from, to, filter, min(max(page, 1), 1_000_000), billPageRows)
}

// Bills is the first billReadRows orders of the period, for the stable
// interface, with the sums of all of them.
func (a *App) Bills(ctx context.Context, branchID int64, brands []int64, from, to, filter string) (*BillList, error) {
	return a.bills(ctx, branchID, brands, from, to, filter, 1, billReadRows)
}

// BillsFile is Bills with every order of the period, for the Excel file:
// its total row is of all of them, like the summary sheet beside it (review
// 5b80f72 B30-9). It adds up the rows it lists; a page's sums come from
// billTotals. The two must agree (TestPricingSampleSDS1_BillPages).
func (a *App) BillsFile(ctx context.Context, branchID int64, brands []int64, from, to, filter string) (*BillList, error) {
	return a.bills(ctx, branchID, brands, from, to, filter, 1, 0)
}

// billTotals adds up every order of a bill, whatever page is looked at: how
// many there are, how many are completed, and of those the money columns of
// BillOrder. from is the FROM and WHERE of the bill's orders, with its args.
func (a *App) billTotals(ctx context.Context, from string, args []any, out *BillList) error {
	s := &out.Sum
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE x.done), COALESCE(sum(x.subtotal) FILTER (WHERE x.done), 0),
			COALESCE(sum(x.delivery_fee) FILTER (WHERE x.done), 0), COALESCE(sum(x.total) FILTER (WHERE x.done), 0),
			COALESCE(sum(x.total + x.platform_subsidy) FILTER (WHERE x.done), 0),
			COALESCE(sum(x.platform_subsidy) FILTER (WHERE x.done AND x.dp), 0),
			COALESCE(sum(f.fee) FILTER (WHERE x.done), 0)
		FROM (SELECT o.id, o.subtotal, o.delivery_fee, o.total, o.platform_subsidy, o.order_type = 'platform' AS dp, `+billState+` = 'completed' AS done
			`+from+`) x LEFT JOIN order_fees f ON f.order_id = x.id`, args...).
		Scan(&out.Count, &out.Done, &s.Food, &s.DeliveryFee, &s.Paid, &s.Takings, &s.DeliveryPlatform, &s.PlatformFee); err != nil {
		return err
	}
	if out.Done == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT d.kind, sum(d.amount) FROM order_discounts d
		WHERE d.order_id IN (SELECT o.id `+from+` AND `+orderDoneSQL+`) GROUP BY d.kind`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var amount int64
		if err := rows.Scan(&kind, &amount); err != nil {
			return err
		}
		s.takeOff(kind, amount)
	}
	return rows.Err()
}

// takeOff puts a discount in its column.
func (o *BillOrder) takeOff(kind string, amount int64) {
	switch kind {
	case "promotion":
		o.Promotion += amount
	case "dish_promotion":
		o.DishPromotion += amount
	case CouponStoreFree:
		o.StoreFree += amount
	case CouponStoreThreshold:
		o.StoreThreshold += amount
	case CouponStoreDelivery:
		o.StoreDelivery += amount
	case CouponPlatformFree:
		o.PlatformFree += amount
	}
}

func (a *App) bills(ctx context.Context, branchID int64, brands []int64, from, to, filter string, page, size int) (*BillList, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	cond := ""
	switch filter {
	case "":
	case "coupon":
		cond = ` AND EXISTS (SELECT 1 FROM order_discounts d WHERE d.order_id = o.id AND d.kind NOT IN ('promotion','dish_promotion'))`
	case "none":
		cond = ` AND NOT EXISTS (SELECT 1 FROM order_discounts d WHERE d.order_id = o.id)`
	case "promotion", "dish_promotion", CouponStoreFree, CouponStoreThreshold, CouponStoreDelivery, CouponPlatformFree:
		cond = ` AND EXISTS (SELECT 1 FROM order_discounts d WHERE d.order_id = o.id AND d.kind = '` + filter + `')`
	default:
		return nil, ErrValidation("unknown filter")
	}
	of, args := `FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.branch_id = $1 AND `+billKindsSQL+`
			AND `+billOnDays("$2", "$3")+`
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`+cond, []any{branchID, from, to, brands}
	out := &BillList{Timezone: b.Timezone, From: from, To: to, Currency: b.Currency, Orders: []BillOrder{}, Page: page, Size: size}
	limit := ""
	if size > 0 {
		if err := a.billTotals(ctx, of, args, out); err != nil {
			return nil, err
		}
		limit = fmt.Sprintf(" LIMIT %d OFFSET %d", size, (page-1)*size)
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.brand_id, o.order_no, o.public_no, o.created_at, `+billAtSQL+`, o.kind, o.service_type, `+billState+`,
			o.subtotal, o.delivery_fee, o.total, o.platform_subsidy, o.order_type = 'platform',
			COALESCE((SELECT f.fee FROM order_fees f WHERE f.order_id = o.id), 0)
		`+of+`
		ORDER BY `+billAtSQL+` DESC, o.id DESC`+limit, args...)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*BillOrder{}
	var ids []int64
	for rows.Next() {
		var o BillOrder
		var total, subsidy int64
		var onPlatform bool
		if err := rows.Scan(&o.ID, &o.BrandID, &o.OrderNo, &o.PublicNo, &o.CreatedAt, &o.At, &o.Kind, &o.ServiceType, &o.State, &o.Food, &o.DeliveryFee,
			&total, &subsidy, &onPlatform, &o.PlatformFee); err != nil {
			rows.Close()
			return nil, err
		}
		o.Discounts = []BillDiscount{}
		if o.State == "completed" {
			o.Paid, o.Takings = total, total+subsidy
			if onPlatform {
				o.DeliveryPlatform = subsidy
			}
		}
		out.Orders = append(out.Orders, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out.Orders {
		byID[out.Orders[i].ID] = &out.Orders[i]
		ids = append(ids, out.Orders[i].ID)
	}
	out.Shown = len(out.Orders)
	if len(ids) > 0 {
		drows, err := a.DB.Query(ctx, `SELECT d.order_id, d.kind, d.funded_by, d.name, d.name_en, d.amount, d.coupon_id,
				COALESCE(c.source, '')
			FROM order_discounts d LEFT JOIN customer_coupons c ON c.id = d.coupon_id
			WHERE d.order_id = ANY($1) ORDER BY d.order_id,
				array_position(ARRAY['promotion','dish_promotion','store_threshold','store_free','store_delivery','platform_free'], d.kind), d.id`, ids)
		if err != nil {
			return nil, err
		}
		defer drows.Close()
		for drows.Next() {
			var d BillDiscount
			var orderID int64
			if err := drows.Scan(&orderID, &d.Kind, &d.FundedBy, &d.Name, &d.NameEn, &d.Amount, &d.CouponID, &d.Source); err != nil {
				return nil, err
			}
			o := byID[orderID]
			o.Discounts = append(o.Discounts, d)
			if o.State != "completed" {
				continue // given back, or nothing was collected
			}
			o.takeOff(d.Kind, d.Amount)
		}
		if err := drows.Err(); err != nil {
			return nil, err
		}
	}
	if size == 0 {
		out.Count = len(out.Orders)
		for i := range out.Orders {
			if out.Orders[i].State == "completed" {
				out.Done++
				out.Sum.add(&out.Orders[i])
			}
		}
	}
	return out, nil
}

// ---- the summary ----

type BillKind struct {
	Kind     string `json:"kind"`
	FundedBy string `json:"funded_by"`
	Orders   int    `json:"orders"`
	Amount   int64  `json:"amount"`
}

type BillDay struct {
	Day      string `json:"day"`
	Orders   int    `json:"orders"`
	Food     int64  `json:"food"`
	Discount int64  `json:"discount"`
	Paid     int64  `json:"paid"`
	Takings  int64  `json:"takings"`
}

type BillSummary struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Currency string `json:"currency"`
	// Timezone is the store's: its days are the summary's days, and the page's
	// 今天 / 本月 are taken on it too (review 5b80f72 F03-14)
	Timezone         string `json:"timezone"`
	Orders           int    `json:"orders"` // completed
	Cancelled        int    `json:"cancelled"`
	Food             int64  `json:"food"`
	MerchantDiscount int64  `json:"merchant_discount"`
	PlatformDiscount int64  `json:"platform_discount"`
	// DeliveryPlatform is what delivery platforms gave of their own on their
	// orders: part of the takings, not of PlatformDiscount, which is what
	// this platform owes the store (review 5b80f72 B05-3).
	DeliveryPlatform int64 `json:"delivery_platform"`
	Paid             int64 `json:"paid"`
	Takings          int64 `json:"takings"`
	// Refunded is money given back by dish on the period's completed orders,
	// RefundedToCredit the part of it that went into store balances; PaidByCredit
	// is what store balances paid of Paid (docs/REFUND_BALANCE_DESIGN.md §10.2).
	Refunded         int64 `json:"refunded"`
	RefundedToCredit int64 `json:"refunded_to_credit"`
	PaidByCredit     int64 `json:"paid_by_credit"`
	// Stored value (docs/STORED_VALUE_DESIGN.md §8.5, §10): StoredPrincipal
	// and StoredBonus are the part of PaidByCredit it paid, the bonus being
	// the store's marketing cost; RefundedToStored the part of
	// RefundedToCredit that went back into it; StoredTopups the principal
	// taken in the period (net of top-ups undone), StoredGiven the bonus given.
	StoredPrincipal  int64      `json:"stored_principal"`
	StoredBonus      int64      `json:"stored_bonus"`
	RefundedToStored int64      `json:"refunded_to_stored"`
	StoredTopups     int64      `json:"stored_topups"`
	StoredGiven      int64      `json:"stored_given"`
	Kinds            []BillKind `json:"kinds"` // every kind, in the order of the bill
	Repurchase       struct {
		Issued int   `json:"issued"`
		Used   int   `json:"used"`
		Sales  int64 `json:"sales"`
	} `json:"repurchase"`
	Days        []BillDay    `json:"days"`
	Settlements []Settlement `json:"settlements"`
	// Balances is the merchant's balance of each currency — what the
	// platform owes it for its coupons — and Withdrawals what the platform
	// took out of it, newest first (merchant_balance.go). The merchant's,
	// whichever store asks; left out for who sees some brands only.
	Balances    []MerchantBalance     `json:"balances"`
	Withdrawals []*MerchantWithdrawal `json:"withdrawals"`
	// WithdrawalsMore: there are older ones (StoreWithdrawals).
	WithdrawalsMore bool `json:"withdrawals_more,omitempty"`
	// ByKind is the completed orders by kind of order — goods, service,
	// parcel, those there are — adding up to the totals above
	// (docs/ORDER_KIND_DESIGN.md §8.4: the two kinds apart).
	ByKind []BillOrderKind `json:"by_kind"`
}

// BillOrderKind is one kind of order's part of a bill.
type BillOrderKind struct {
	Kind     string `json:"kind"`
	Orders   int    `json:"orders"`
	Food     int64  `json:"food"`
	Discount int64  `json:"discount"` // the store's and the platform's
	Paid     int64  `json:"paid"`
	Takings  int64  `json:"takings"`
}

var billKinds = []string{"promotion", "dish_promotion", CouponStoreFree, CouponStoreThreshold, CouponStoreDelivery, CouponPlatformFree}

// BillSummary sums up the bill of the whole store (brands nil) or of some
// of its brands.
func (a *App) BillSummary(ctx context.Context, branchID int64, brands []int64, from, to string) (*BillSummary, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	w := reconWin{from: from, to: to}
	in, done := billIn(w), ` AND `+orderDoneSQL
	sums, err := billSums(ctx, a.DB, w, branchID, brands)
	if err != nil {
		return nil, err
	}
	x := sums[branchID]
	s := &x
	s.From, s.To, s.Currency, s.Timezone = from, to, b.Currency, b.Timezone
	s.Kinds, s.Days, s.ByKind = []BillKind{}, []BillDay{}, []BillOrderKind{}
	// top-ups by the brand they were taken at (rule R: brands add up)
	var st ReconStored
	if err := storedRecon(ctx, a.DB, branchID, brands, w, &st); err != nil {
		return nil, err
	}
	s.StoredTopups, s.StoredGiven = st.Paid-st.Revoked, st.Bonus-st.RevokedBonus

	got := map[string]BillKind{}
	rows, err := a.DB.Query(ctx, `SELECT d.kind, count(DISTINCT d.order_id), sum(d.amount)
		FROM order_discounts d JOIN orders o ON o.id = d.order_id JOIN branches b ON b.id = o.branch_id
		WHERE `+in+done+` GROUP BY d.kind`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k BillKind
		if err := rows.Scan(&k.Kind, &k.Orders, &k.Amount); err != nil {
			rows.Close()
			return nil, err
		}
		got[k.Kind] = k
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, k := range billKinds {
		x := got[k]
		x.Kind, x.FundedBy = k, fundedBy(k)
		if k == "promotion" || k == "dish_promotion" {
			x.FundedBy = "store"
		}
		s.Kinds = append(s.Kinds, x)
	}

	// the welcome-back coupon: given in the period, and of those, used
	err = a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.status='used'),
			COALESCE(sum(o.subtotal) FILTER (WHERE c.status='used' AND `+orderDoneSQL+`), 0)
		FROM customer_coupons c JOIN branches b ON b.id = c.branch_id LEFT JOIN orders o ON o.id = c.order_id
		WHERE c.branch_id=$1 AND c.source='repurchase'
			AND `+onDays("c.issued_at", "b.timezone", "$2", "$3")+`
			AND ($4::bigint[] IS NULL OR c.brand_id = ANY($4))`, branchID, from, to, brands).
		Scan(&s.Repurchase.Issued, &s.Repurchase.Used, &s.Repurchase.Sales)
	if err != nil {
		return nil, err
	}

	rows, err = a.DB.Query(ctx, `SELECT to_char((`+billAtSQL+` AT TIME ZONE b.timezone)::date, 'YYYY-MM-DD'), count(*),
			sum(o.subtotal), sum(o.discount), sum(o.total), sum(o.total + o.platform_subsidy)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+in+done+` GROUP BY 1 ORDER BY 1`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d BillDay
		if err := rows.Scan(&d.Day, &d.Orders, &d.Food, &d.Discount, &d.Paid, &d.Takings); err != nil {
			rows.Close()
			return nil, err
		}
		s.Days = append(s.Days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT o.kind, count(*), sum(o.subtotal), sum(o.merchant_discount + o.platform_subsidy),
			sum(o.total), sum(o.total + o.platform_subsidy)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+in+done+`
		GROUP BY o.kind ORDER BY array_position(ARRAY['goods','service','parcel'], o.kind)`, []any{branchID, from, to, brands},
		func(r pgx.Rows) error {
			var k BillOrderKind
			if err := r.Scan(&k.Kind, &k.Orders, &k.Food, &k.Discount, &k.Paid, &k.Takings); err != nil {
				return err
			}
			s.ByKind = append(s.ByKind, k)
			return nil
		}); err != nil {
		return nil, err
	}
	s.Settlements, err = settlementsOf(ctx, a.DB, branchID, brands)
	if err != nil || brands != nil {
		// the balance is the merchant's, not a brand's: who sees some
		// brands only is not shown it
		return s, err
	}
	return s, a.storeMerchantBalance(ctx, branchID, s)
}

// settlementsOf are a store's statements; with brands (a person working on
// some brands, or the bill of some brands), each is those brands' part of
// it — their orders and the platform's coupons on them — and the statements
// with none of their orders are left out (codex review 08d6ec0 M05).
func settlementsOf(ctx context.Context, q Querier, branchID int64, brands []int64) ([]Settlement, error) {
	all, err := listSettlements(ctx, q, settlementsShown, `s.branch_id=$1`, branchID)
	if err != nil || brands == nil {
		return all, err
	}
	type part struct {
		orders int
		amount int64
	}
	parts := map[int64]part{}
	if err := rowsEach(ctx, q, `SELECT s.id, count(*), sum(o.platform_subsidy)
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
		JOIN orders o ON o.branch_id = s.branch_id AND o.currency = s.currency
		WHERE s.branch_id=$1 AND o.brand_id = ANY($2::bigint[]) AND `+settlementOrderSQL+`
		GROUP BY s.id`, []any{branchID, brands}, func(r pgx.Rows) error {
		var id int64
		var p part
		if err := r.Scan(&id, &p.orders, &p.amount); err != nil {
			return err
		}
		parts[id] = p
		return nil
	}); err != nil {
		return nil, err
	}
	out := []Settlement{}
	for _, st := range all {
		p, ok := parts[st.ID]
		if !ok {
			continue
		}
		st.Orders, st.Amount, st.Part = p.orders, p.amount, true
		out = append(out, st)
	}
	return out, nil
}

// settlementOrderSQL: order o (of store b) is behind statement s.
const settlementOrderSQL = `o.platform_subsidy > 0 AND o.order_type <> 'platform' AND ` + orderDoneSQL + `
	AND (o.completed_at AT TIME ZONE b.timezone) >= s.month
	AND (o.completed_at AT TIME ZONE b.timezone) < (s.month + interval '1 month')`

// ---- what the platform owes for its coupons ----

type Settlement struct {
	ID        int64  `json:"id"`
	BranchID  int64  `json:"branch_id"`
	StoreName string `json:"store_name"`
	StoreSlug string `json:"store_slug"`
	Month     string `json:"month"` // 2026-10
	Currency  string `json:"currency"`
	Orders    int    `json:"orders"`
	Amount    int64  `json:"amount"`
	// BookedAt: a statement from before the coupons went into the
	// merchant's balance order by order (00401) says when its amount went
	// in whole. nil for every statement since: its orders went in one by
	// one as they were completed (docs/PLATFORM_FEE_DESIGN.md §13.7, W70),
	// and the statement is their summary.
	BookedAt *time.Time `json:"booked_at"`
	// Part: Orders and Amount are some brands' part of the store's
	// statement (settlementsOf)
	Part bool `json:"part,omitempty"`
}

// settlementsShown is how many statements a list holds at most.
const settlementsShown = 500

func listSettlements(ctx context.Context, q Querier, limit int, where string, args ...any) ([]Settlement, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.branch_id, b.name, b.slug, to_char(s.month, 'YYYY-MM'), s.currency, s.orders,
			s.amount, s.booked_at
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id JOIN merchants m ON m.id = b.merchant_id
		WHERE `+where+` ORDER BY s.month DESC, b.name, s.id LIMIT `+strconv.Itoa(limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Settlement{}
	for rows.Next() {
		var s Settlement
		if err := rows.Scan(&s.ID, &s.BranchID, &s.StoreName, &s.StoreSlug, &s.Month, &s.Currency, &s.Orders, &s.Amount,
			&s.BookedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// settlementMonthsBack is how many of a store's complete months
// MakeSettlements looks over for a statement that was never written.
const settlementMonthsBack = 12

// MakeSettlements writes the statement of every store whose customers used
// platform coupons on completed orders, once the store's month is over. It
// writes each month of the last twelve that has none yet (one per store,
// month and currency), so a month missed while the worker was down or failing
// is written when it runs again; a statement already written is never
// touched (review 2e50bcc M03). It is safe to run any number of times. A
// delivery platform's order is left out: what that platform paid towards it,
// it pays the store itself (docs/ORDER_TYPES_DESIGN.md §9.1). A statement
// books nothing: what the platform's coupons took off an order went into
// its merchant's balance when the order was completed (bookOrderSubsidy,
// W70; docs/PLATFORM_FEE_DESIGN.md §13.7), and the statement is the month's
// summary of it, to check against. The round also books what is not in the
// balances yet from before that (bookMerchantBalances).
func (a *App) MakeSettlements(ctx context.Context) (int, error) {
	tag, err := a.DB.Exec(ctx, `INSERT INTO platform_settlements (branch_id, month, currency, orders, amount)
		SELECT b.id, date_trunc('month', o.completed_at AT TIME ZONE b.timezone)::date AS month, o.currency,
			count(*), sum(o.platform_subsidy)
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.platform_subsidy > 0 AND o.order_type <> 'platform' AND `+orderDoneSQL+`
			AND o.completed_at >= now() - make_interval(days => 31 * ($1 + 1))
			AND (o.completed_at AT TIME ZONE b.timezone) >= date_trunc('month', now() AT TIME ZONE b.timezone) - make_interval(months => $1)
			AND (o.completed_at AT TIME ZONE b.timezone) < date_trunc('month', now() AT TIME ZONE b.timezone)
		GROUP BY b.id, month, o.currency
		ON CONFLICT (branch_id, month, currency) DO NOTHING`, settlementMonthsBack)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), a.bookMerchantBalances(ctx)
}

// SettlementOrders lists the orders behind a statement. branchID 0 is the
// platform, which may look at any store's; brands, when not nil, keeps those
// brands' orders only (settlementsOf).
func (a *App) SettlementOrders(ctx context.Context, branchID, id int64, brands []int64) ([]BillOrder, error) {
	var bid int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM platform_settlements WHERE id=$1`, id).Scan(&bid)
	if isNoRows(err) || err == nil && branchID != 0 && bid != branchID {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.created_at, o.completed_at, o.kind, o.service_type, o.subtotal, o.delivery_fee,
			o.total, o.platform_subsidy, COALESCE(pf.fee, 0)
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
		JOIN orders o ON o.branch_id = s.branch_id AND o.currency = s.currency
		LEFT JOIN order_fees pf ON pf.order_id = o.id
		WHERE s.id=$1 AND ($2::bigint[] IS NULL OR o.brand_id = ANY($2)) AND `+settlementOrderSQL+`
		ORDER BY o.completed_at`, id, brands)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BillOrder{}
	for rows.Next() {
		o := BillOrder{State: "completed", Discounts: []BillDiscount{}}
		if err := rows.Scan(&o.ID, &o.OrderNo, &o.PublicNo, &o.CreatedAt, &o.At, &o.Kind, &o.ServiceType, &o.Food, &o.DeliveryFee, &o.Paid,
			&o.PlatformFree, &o.PlatformFee); err != nil {
			return nil, err
		}
		o.Takings = o.Paid + o.PlatformFree
		out = append(out, o)
	}
	return out, rows.Err()
}

// ---- the platform's side ----

// ListSettlements lists the stores' statements, newest month first, of the
// merchants and stores whose name holds q (all, when empty). more says that
// older ones are not in the list: they were left out without a word
// (review d70f746 F06…F09b-17).
func (a *App) ListSettlements(ctx context.Context, q string) (list []Settlement, more bool, err error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 60 {
		return nil, false, ErrValidation("the search is at most 60 characters")
	}
	list, err = listSettlements(ctx, a.DB, settlementsShown+1,
		`$1 = '' OR strpos(lower(m.name || ' ' || b.name || ' ' || b.slug), lower($1)) > 0`, q)
	if len(list) > settlementsShown {
		list, more = list[:settlementsShown], true
	}
	return list, more, err
}

// StoreBill is one store's line on the platform's bill page.
type StoreBill struct {
	BranchID         int64  `json:"branch_id"`
	Name             string `json:"name"`
	Slug             string `json:"slug"`
	Currency         string `json:"currency"`
	Orders           int    `json:"orders"`
	Food             int64  `json:"food"`
	MerchantDiscount int64  `json:"merchant_discount"`
	PlatformDiscount int64  `json:"platform_discount"`
	Paid             int64  `json:"paid"`
}

// StoreBills sums each store's completed orders of a period (each store's own days).
func (a *App) StoreBills(ctx context.Context, from, to string) ([]StoreBill, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, b.slug, o.currency, count(*), sum(o.subtotal), sum(o.merchant_discount),
			COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type <> 'platform'), 0), sum(o.total)
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE `+billKindsSQL+` AND `+orderDoneSQL+`
			AND `+billOnDays("$1", "$2")+`
		GROUP BY b.id, b.name, b.slug, o.currency ORDER BY sum(o.total) DESC`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoreBill{}
	for rows.Next() {
		var s StoreBill
		if err := rows.Scan(&s.BranchID, &s.Name, &s.Slug, &s.Currency, &s.Orders, &s.Food, &s.MerchantDiscount,
			&s.PlatformDiscount, &s.Paid); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
