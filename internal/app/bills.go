package app

import (
	"context"
	"fmt"
	"net/http"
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
	Sum      BillOrder   `json:"sum"` // completed orders only
	Count    int         `json:"count"`
	Shown    int         `json:"shown"` // the page's rows are cut at billPageRows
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
	if t.Sub(f) > billMaxDays*24*time.Hour {
		return ErrValidation("the period is too long")
	}
	return nil
}

// Bills lists the orders of a period. filter: "" all, "coupon" any coupon,
// "none" no discount at all, or one kind (promotion, store_free, ...).
// brands narrows it to some of the store's brands (nil: the whole store).
func (a *App) Bills(ctx context.Context, branchID int64, brands []int64, from, to, filter string) (*BillList, error) {
	return a.bills(ctx, branchID, brands, from, to, filter, billPageRows)
}

// billPageRows is how many orders the page lists; the file has them all.
const billPageRows = 2000

// BillsFile is Bills with every order of the period, for the Excel file:
// its total row is of all of them, like the summary sheet beside it (review
// 5b80f72 B30-9).
func (a *App) BillsFile(ctx context.Context, branchID int64, brands []int64, from, to, filter string) (*BillList, error) {
	return a.bills(ctx, branchID, brands, from, to, filter, 0)
}

func (a *App) bills(ctx context.Context, branchID int64, brands []int64, from, to, filter string, limit int) (*BillList, error) {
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
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.brand_id, o.order_no, o.public_no, o.created_at, `+billAtSQL+`, o.kind, o.service_type, `+billState+`,
			o.subtotal, o.delivery_fee, o.total, o.platform_subsidy, o.order_type = 'platform',
			COALESCE((SELECT f.fee FROM order_fees f WHERE f.order_id = o.id), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.branch_id = $1 AND `+billKindsSQL+`
			AND (`+billAtSQL+` AT TIME ZONE b.timezone)::date BETWEEN $2::date AND $3::date
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`+cond+`
		ORDER BY `+billAtSQL+` DESC, o.id DESC`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	out := &BillList{Timezone: b.Timezone, From: from, To: to, Currency: b.Currency, Orders: []BillOrder{}}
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
		out.Count++
		if limit > 0 && len(out.Orders) >= limit {
			continue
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
			switch d.Kind {
			case "promotion":
				o.Promotion += d.Amount
			case "dish_promotion":
				o.DishPromotion += d.Amount
			case CouponStoreFree:
				o.StoreFree += d.Amount
			case CouponStoreThreshold:
				o.StoreThreshold += d.Amount
			case CouponStoreDelivery:
				o.StoreDelivery += d.Amount
			case CouponPlatformFree:
				o.PlatformFree += d.Amount
			}
		}
		if err := drows.Err(); err != nil {
			return nil, err
		}
	}
	for i := range out.Orders {
		if out.Orders[i].State == "completed" {
			out.Sum.add(&out.Orders[i])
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
	s := &BillSummary{From: from, To: to, Currency: b.Currency, Timezone: b.Timezone, Kinds: []BillKind{}, Days: []BillDay{}, ByKind: []BillOrderKind{}}
	in := `o.branch_id = $1 AND ` + billKindsSQL + `
		AND (` + billAtSQL + ` AT TIME ZONE b.timezone)::date BETWEEN $2::date AND $3::date
		AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`
	done := ` AND ` + orderDoneSQL
	err = a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`),
			count(*) FILTER (WHERE o.acceptance_status IN ('rejected','cancelled')),
			COALESCE(sum(o.subtotal) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`), 0),
			COALESCE(sum(o.merchant_discount) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`), 0),
			COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type <> 'platform'`+done+`), 0),
			COALESCE(sum(o.platform_subsidy) FILTER (WHERE o.order_type = 'platform'`+done+`), 0),
			COALESCE(sum(o.total) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`), 0),
			COALESCE(sum(o.credit_paid) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`), 0),
			COALESCE(sum(o.stored_principal_paid) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`), 0),
			COALESCE(sum(o.stored_bonus_paid) FILTER (WHERE `+strings.TrimPrefix(done, " AND ")+`), 0)
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE `+in, branchID, from, to, brands).
		Scan(&s.Orders, &s.Cancelled, &s.Food, &s.MerchantDiscount, &s.PlatformDiscount, &s.DeliveryPlatform, &s.Paid, &s.PaidByCredit,
			&s.StoredPrincipal, &s.StoredBonus)
	if err != nil {
		return nil, err
	}
	s.Takings = s.Paid + s.PlatformDiscount + s.DeliveryPlatform
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(r.amount), 0), COALESCE(sum(r.to_credit + r.revoked_credit), 0),
			COALESCE(sum(r.principal_part + r.bonus_part), 0) FROM order_refunds r
		JOIN orders o ON o.id = r.order_id JOIN branches b ON b.id = o.branch_id WHERE `+in+done, branchID, from, to, brands).
		Scan(&s.Refunded, &s.RefundedToCredit, &s.RefundedToStored); err != nil {
		return nil, err
	}
	// top-ups by the brand they were taken at (rule R: brands add up)
	var st ReconStored
	if err := storedRecon(ctx, a.DB, branchID, brands, reconWin{from: from, to: to}, &st); err != nil {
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
			AND (c.issued_at AT TIME ZONE b.timezone)::date BETWEEN $2::date AND $3::date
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
	return s, err
}

// settlementsOf are a store's statements; with brands (a person working on
// some brands, or the bill of some brands), each is those brands' part of
// it — their orders and the platform's coupons on them — and the statements
// with none of their orders are left out. The statement is still the
// store's, paid to the store: the transfer's reference is left out of a part
// (codex review 08d6ec0 M05).
func settlementsOf(ctx context.Context, q Querier, branchID int64, brands []int64) ([]Settlement, error) {
	all, err := listSettlements(ctx, q, `s.branch_id=$1`, branchID)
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
		st.Orders, st.Amount, st.TransferRef, st.Part = p.orders, p.amount, "", true
		// what went against the platform fees is of the whole statement, not of a part of it
		st.FeeOffset, st.Transfer = 0, 0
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
	ID          int64      `json:"id"`
	BranchID    int64      `json:"branch_id"`
	StoreName   string     `json:"store_name"`
	StoreSlug   string     `json:"store_slug"`
	Month       string     `json:"month"` // 2026-10
	Currency    string     `json:"currency"`
	Orders      int        `json:"orders"`
	Amount      int64      `json:"amount"`
	Status      string     `json:"status"` // pending, paid
	PaidOn      *string    `json:"paid_on"`
	TransferRef string     `json:"transfer_ref"`
	PaidAt      *time.Time `json:"paid_at"`
	// FeeOffset is how much of the statement was set against the platform
	// fees the merchant owed when it was written (docs/PLATFORM_FEE_DESIGN.md
	// §4.7). Transfer is what the platform transfers: Amount − FeeOffset,
	// worked out here and only shown by the pages.
	FeeOffset int64 `json:"fee_offset"`
	Transfer  int64 `json:"transfer"`
	// Part: Orders and Amount are some brands' part of the store's
	// statement (settlementsOf)
	Part bool `json:"part,omitempty"`
}

func listSettlements(ctx context.Context, q Querier, where string, args ...any) ([]Settlement, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.branch_id, b.name, b.slug, to_char(s.month, 'YYYY-MM'), s.currency, s.orders,
			s.amount, s.status, to_char(s.paid_on, 'YYYY-MM-DD'), s.transfer_ref, s.paid_at, s.fee_offset
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
		WHERE `+where+` ORDER BY s.month DESC, s.status, b.name LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Settlement{}
	for rows.Next() {
		var s Settlement
		if err := rows.Scan(&s.ID, &s.BranchID, &s.StoreName, &s.StoreSlug, &s.Month, &s.Currency, &s.Orders, &s.Amount,
			&s.Status, &s.PaidOn, &s.TransferRef, &s.PaidAt, &s.FeeOffset); err != nil {
			return nil, err
		}
		s.Transfer = s.Amount - s.FeeOffset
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
// is written when it runs again; a statement already written, pending or
// paid, is never touched (review 2e50bcc M03). It is safe to run any number
// of times. A delivery platform's order is left out: what that platform paid
// towards it, it pays the store itself (docs/ORDER_TYPES_DESIGN.md §9.1).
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
	// a merchant that owes platform fees is paid the rest only (W66)
	return int(tag.RowsAffected()), a.offsetSettlements(ctx)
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
			o.total, o.platform_subsidy
		FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
		JOIN orders o ON o.branch_id = s.branch_id AND o.currency = s.currency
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
			&o.PlatformFree); err != nil {
			return nil, err
		}
		o.Takings = o.Paid + o.PlatformFree
		out = append(out, o)
	}
	return out, rows.Err()
}

// ---- the platform's side ----

func (a *App) ListSettlements(ctx context.Context, status string) ([]Settlement, error) {
	switch status {
	case "":
		return listSettlements(ctx, a.DB, `true`)
	case "pending", "paid":
		return listSettlements(ctx, a.DB, `s.status=$1`, status)
	}
	return nil, ErrValidation("status must be pending or paid")
}

// MarkSettlementPaid records the platform's transfer to the store. Sent
// again with the same Idempotency-Key (a double click, a lost answer) it
// finds the first one done instead of saying it is already paid (review
// 58fcf7d J24).
func (a *App) MarkSettlementPaid(ctx context.Context, actor AdminActor, id int64, paidOn, ref, idemKey string) error {
	if _, err := time.Parse("2006-01-02", paidOn); err != nil {
		return ErrValidation("the date paid must be like 2026-12-05")
	}
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 100 {
		return ErrValidation("give the transfer reference")
	}
	// what is transferred is what the fees did not take (W66): looked at
	// before it is paid, when the round that writes the statements did not
	// get to it. On its own, so that it stays when all of the statement
	// went against the fees and there is nothing left to mark paid.
	if err := a.inTx(ctx, func(tx pgx.Tx) error { return offsetSettlement(ctx, tx, id) }); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var amount, offset int64
		err := tx.QueryRow(ctx, `SELECT status, amount, fee_offset FROM platform_settlements WHERE id=$1 FOR UPDATE`, id).
			Scan(&status, &amount, &offset)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("settlement-paid:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]string{paidOn, ref}), &done); err != nil || replayed {
			return err
		}
		if status == "paid" && offset > 0 && offset == amount {
			return Err(http.StatusConflict, "SETTLEMENT_OFFSET",
				"all of this statement went against the platform fees the merchant owed: nothing is left to transfer")
		}
		if status == "paid" {
			return ErrInvalidState("this statement is already paid")
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_settlements SET status='paid', paid_on=$2, transfer_ref=$3, paid_by=$4,
			paid_at=now() WHERE id=$1`, id, paidOn, ref, actor.ID); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "settlement.paid", "platform_settlement", id, map[string]any{"paid_on": paidOn, "ref": ref}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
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
			AND `+billAtSQL+` >= $1::date - interval '1 day' AND `+billAtSQL+` < $2::date + interval '2 days'
			AND (`+billAtSQL+` AT TIME ZONE b.timezone)::date BETWEEN $1::date AND $2::date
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
