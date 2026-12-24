package app

// Platform orders (docs/ORDER_TYPES_DESIGN.md §7, §9): an order a customer
// placed on Grab, foodpanda or another delivery platform, typed in by staff
// from the platform's tablet. It is numbered with the platform's prefix and
// its own number (Grab GF-123), priced at the platform's prices with tax
// included, carries at most two discounts (the store's own offer on the
// platform and the platform's), is paid on the platform and goes to the
// kitchen at once. What the store pays the platform (its commission and
// other charges) is kept apart from the order's amounts, in
// order_platform_fees.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// The discount kinds of a platform order.
const (
	// KindPlatformMerchantPromo is the store's own offer on the platform: a
	// fixed amount off the whole order that the store pays (the order's
	// promotion, stage "order").
	KindPlatformMerchantPromo = "platform_merchant_promo"
	// KindPlatformPromo is the platform's own discount: after tax, paid by
	// the platform, it does not lower what the store is owed.
	KindPlatformPromo = "platform_promo"
)

// platformMerchantPromo is a platform order's own offer as a promotion, from
// its discount row: the amount typed in is its value.
func platformMerchantPromo(name, nameEn string, rule []byte, amount int64) *Promotion {
	var r dishRule
	_ = json.Unmarshal(rule, &r)
	if r.Value <= 0 {
		r.Value = amount
	}
	return &Promotion{Kind: KindPlatformMerchantPromo, Name: name, NameEn: nameEn, Value: r.Value, Status: "active"}
}

// platformPricer prices dishes on one platform for one store.
type platformPricer struct {
	PlatformID int64
	MarkupBP   int
	Step       int64
	// own are the prices the store set by hand, by dish.
	own map[int64]int64
}

// dish is a dish's platform price: the one set by hand, or the store price
// with the markup, rounded.
func (pp *platformPricer) dish(itemID, price int64) int64 {
	if v, ok := pp.own[itemID]; ok {
		return v
	}
	return pricing.PlatformPrice(price, pp.MarkupBP, pp.Step)
}

// option is an option's extra price on the platform, with the markup, rounded.
func (pp *platformPricer) option(delta int64) int64 {
	if delta < 0 {
		return -pricing.PlatformPrice(-delta, pp.MarkupBP, pp.Step)
	}
	return pricing.PlatformPrice(delta, pp.MarkupBP, pp.Step)
}

// The prices set by hand on a platform are the main brand's: another brand's
// platform prices are its own prices with its markup.
func loadPlatformPricer(ctx context.Context, q Querier, branchID, platformID int64, markup int, step int64, mainBrand bool) (*platformPricer, error) {
	pp := &platformPricer{PlatformID: platformID, MarkupBP: markup, Step: step, own: map[int64]int64{}}
	if !mainBrand {
		return pp, nil
	}
	rows, err := q.Query(ctx, `SELECT p.item_id, p.price FROM item_platform_prices p JOIN menu_items m ON m.id = p.item_id
		WHERE m.branch_id = $1 AND p.platform_id = $2`, branchID, platformID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, price int64
		if err := rows.Scan(&id, &price); err != nil {
			return nil, err
		}
		pp.own[id] = price
	}
	return pp, rows.Err()
}

// orderPlatformPricer is the pricer of a platform order's add-ons: the markup
// and rounding the order was placed with (a later change of the store's terms
// does not reach it), nil for other orders.
func orderPlatformPricer(ctx context.Context, q Querier, orderID int64) (*platformPricer, error) {
	var branchID int64
	var platformID *int64
	var markup int
	var step int64
	var main bool
	if err := q.QueryRow(ctx, `SELECT o.branch_id, o.platform_id, o.platform_markup_bp, o.platform_round_step,
			COALESCE((SELECT is_main FROM brands WHERE id = o.brand_id), true)
		FROM orders o WHERE o.id=$1`, orderID).Scan(&branchID, &platformID, &markup, &step, &main); err != nil {
		return nil, err
	}
	if platformID == nil {
		return nil, nil
	}
	return loadPlatformPricer(ctx, q, branchID, *platformID, markup, step, main)
}

// ---- the store's charges on an order ----

// PlatformFee is one charge of the platform on an order.
type PlatformFee struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"` // commission, other
	RateBP   int    `json:"rate_bp"`
	BaseKind string `json:"base_kind"`
	Base     int64  `json:"base"`
	Amount   int64  `json:"amount"`
	Manual   bool   `json:"manual"`
	Reason   string `json:"reason"`
}

// PlatformInfo is what a platform order shows besides its amounts.
type PlatformInfo struct {
	PlatformID int64             `json:"platform_id"`
	Name       string            `json:"name"`
	Names      map[string]string `json:"names"`
	Prefix     string            `json:"prefix"`
	Color      string            `json:"color"`
	LogoURL    string            `json:"logo_url"`
	OrderNo    string            `json:"order_no"`
	Pickup     string            `json:"pickup"` // rider, customer, store (the store delivers it itself)
	MarkupBP   int               `json:"markup_bp"`
	Fees       []PlatformFee     `json:"fees"`
	// Receivable is what the platform owes the store for the order: what the
	// customer paid and the platform's own discount, less what the platform
	// took back (Deducted), and what it added since (Credited: 平台补款,
	// rule KF12). Payout is Receivable less the charges.
	Receivable int64 `json:"receivable"`
	Commission int64 `json:"commission"`
	OtherFees  int64 `json:"other_fees"`
	Deducted   int64 `json:"deducted"`
	Credited   int64 `json:"credited"`
	Payout     int64 `json:"payout"`
	// Credits are the platform's credits on the order, oldest first.
	Credits []PlatformCredit `json:"credits,omitempty"`
	// Push is how the order came when a partner pushed it
	// (docs/OPEN_API_DESIGN.md §7): nil when staff typed it in.
	Push *PlatformPushInfo `json:"push,omitempty"`
}

// PlatformPushInfo is a pushed order's own facts (§7.5, §7.6): who pushed
// it, what the platform said the customer paid beside what we worked out
// (KF3), how many lines hang on 未对应商品 (KF4), the platform's rider.
type PlatformPushInfo struct {
	PartnerID      int64      `json:"partner_id"`
	PartnerName    string     `json:"partner_name"`
	AmountCheck    string     `json:"amount_check"`
	PlatformPaid   int64      `json:"platform_paid"`
	OurTotal       int64      `json:"our_total"`
	Difference     int64      `json:"difference"`
	UnmatchedLines int        `json:"unmatched_lines"`
	CommissionSet  bool       `json:"commission_given"`
	RiderStatus    string     `json:"rider_status"`
	RiderName      string     `json:"rider_name"`
	RiderAt        *time.Time `json:"rider_at"`
	// The platform's rider in full (docs/PLATFORM_ORDER_CHANGES_DESIGN.md
	// §8): its own number of them, their number and plate as the platform
	// gave them, when they are due at the store; RiderWas the rider before
	// once the platform changed them; RiderSwappedAt when that happened
	// with the bag packed and waiting, RiderSwapSeenAt when the desk said
	// it saw it (Q15); RiderLog the latest steps, oldest first.
	RiderRef        string           `json:"rider_ref"`
	RiderPhone      string           `json:"rider_phone"`
	RiderPlate      string           `json:"rider_plate"`
	RiderETA        *time.Time       `json:"rider_eta"`
	RiderWas        *PushRiderWas    `json:"rider_was,omitempty"`
	RiderSwappedAt  *time.Time       `json:"rider_swapped_at"`
	RiderSwapSeenAt *time.Time       `json:"rider_swap_seen_at"`
	RiderLog        []PushRiderEvent `json:"rider_log"`
	CancelReason    string           `json:"cancel_reason"`
	// TypedFirst: staff had typed the order in before it was pushed; the
	// push hangs on it (review a8647ba E-3)
	TypedFirst bool `json:"typed_first"`
	// Of an order the store delivers itself
	// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5): DeliverBy is when the
	// platform promised it to its customer; ContactMaskedAt is when who
	// received it was hidden (30 days after it ended, §5.5).
	DeliverBy       *time.Time `json:"deliver_by"`
	ContactMaskedAt *time.Time `json:"contact_masked_at"`
	// Unmatched are the lines on 未对应商品 (their order items, a void's
	// split parts too), for the order desk to mark and match.
	Unmatched []PushUnmatched `json:"unmatched"`
	// Revision is the version the order stands at (1: as pushed),
	// RevisionSeen the one the order desk has seen (知道了): a change newer
	// than that is in red on the desk. Revisions are the changes the
	// platform made, oldest first (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7.2).
	Revision     int            `json:"revision"`
	RevisionSeen int            `json:"revision_seen"`
	Revisions    []PushRevision `json:"revisions"`
}

// PushUnmatched is a line of the order that hangs on 未对应商品: the
// platform's number and name of it.
type PushUnmatched struct {
	ItemIDs []int64 `json:"order_item_ids"`
	Ref     string  `json:"ref"`
	Name    string  `json:"name"`
}

// platformReceivable is what the platform owes the store for an order: what
// the customer paid and the platform's own discount, less what the platform
// took back. platformPayout is that less the platform's charges. The block on
// the order, the quote when it is entered and the check on a new charge all
// count it here (review 58fcf7d J16).
func platformReceivable(total, platformSubsidy, deducted, credited int64) int64 {
	return total + platformSubsidy - deducted + credited
}

func platformPayout(receivable, charges int64) int64 {
	return receivable - charges
}

// commissionBase is what a commission is counted on: the dishes after the
// store's discount, or before it.
func commissionBase(kind string, subtotal, merchantDiscount int64) int64 {
	if kind == "original" {
		return subtotal
	}
	return max(0, subtotal-merchantDiscount)
}

// refreshPlatformFees works a platform order's commission out again after its
// amounts changed (an add-on, a void): rate × base, unless staff typed it.
// Other orders are left alone.
func refreshPlatformFees(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var sub, merch int64
	var isPlatform bool
	if err := tx.QueryRow(ctx, `SELECT subtotal, merchant_discount, order_type = 'platform' FROM orders WHERE id=$1`,
		orderID).Scan(&sub, &merch, &isPlatform); err != nil {
		return err
	}
	if !isPlatform {
		return nil
	}
	var id int64
	var rate int
	var kind string
	var manual bool
	err := tx.QueryRow(ctx, `SELECT id, rate_bp, base_kind, manual FROM order_platform_fees
		WHERE order_id=$1 AND kind='commission' FOR UPDATE`, orderID).Scan(&id, &rate, &kind, &manual)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	base := commissionBase(kind, sub, merch)
	if manual {
		_, err = tx.Exec(ctx, `UPDATE order_platform_fees SET base=$2, updated_at=now() WHERE id=$1`, id, base)
	} else {
		_, err = tx.Exec(ctx, `UPDATE order_platform_fees SET base=$2, amount=$3, updated_at=now() WHERE id=$1`,
			id, base, pricing.Commission(base, rate))
	}
	return err
}

// platformInfo reads what the orders of ids carry from their platform, by order.
func platformInfo(ctx context.Context, q Querier, ids []int64) (map[int64]*PlatformInfo, error) {
	out := map[int64]*PlatformInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT o.id, p.id, p.name, p.names, p.prefix, p.color, p.logo_url, o.platform_order_no,
		o.platform_pickup, o.platform_markup_bp, o.total, o.platform_subsidy,
		COALESCE((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = o.id), 0),
		COALESCE((SELECT sum(c.amount) FROM platform_credits c WHERE c.order_id = o.id), 0)
		FROM orders o JOIN delivery_platforms p ON p.id = o.platform_id WHERE o.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var x PlatformInfo
		var names []byte
		var total, subsidy int64
		if err := rows.Scan(&id, &x.PlatformID, &x.Name, &names, &x.Prefix, &x.Color, &x.LogoURL, &x.OrderNo, &x.Pickup,
			&x.MarkupBP, &total, &subsidy, &x.Deducted, &x.Credited); err != nil {
			rows.Close()
			return nil, err
		}
		x.Names = map[string]string{}
		_ = json.Unmarshal(names, &x.Names)
		x.Receivable = platformReceivable(total, subsidy, x.Deducted, x.Credited)
		x.Fees = []PlatformFee{}
		out[id] = &x
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT order_id, id, kind, rate_bp, base_kind, base, amount, manual, reason
		FROM order_platform_fees WHERE order_id = ANY($1) ORDER BY kind, id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var oid int64
		var f PlatformFee
		if err := rows.Scan(&oid, &f.ID, &f.Kind, &f.RateBP, &f.BaseKind, &f.Base, &f.Amount, &f.Manual, &f.Reason); err != nil {
			return nil, err
		}
		if x := out[oid]; x != nil {
			x.Fees = append(x.Fees, f)
			if f.Kind == "commission" {
				x.Commission += f.Amount
			} else {
				x.OtherFees += f.Amount
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, x := range out {
		x.Payout = platformPayout(x.Receivable, x.Commission+x.OtherFees)
	}
	rows, err = q.Query(ctx, `SELECT pp.order_id, pp.partner_id, p.name, pp.amount_check, pp.platform_paid, pp.our_total,
		pp.unmatched_lines, pp.commission_given IS NOT NULL, pp.rider_status, pp.rider_name, pp.rider_at, pp.cancel_reason,
		pp.typed_first, pp.deliver_by, pp.contact_masked_at, pp.rider_ref, pp.rider_phone, pp.rider_plate, pp.rider_eta,
		pp.rider_was_ref, pp.rider_was_name, pp.rider_was_plate, pp.rider_swapped_at, pp.rider_swap_seen_at,
		pp.revision, pp.revision_seen
		FROM platform_pushes pp JOIN open_partners p ON p.id = pp.partner_id WHERE pp.order_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var oid int64
		var x PlatformPushInfo
		var was PushRiderWas
		if err := rows.Scan(&oid, &x.PartnerID, &x.PartnerName, &x.AmountCheck, &x.PlatformPaid, &x.OurTotal, &x.UnmatchedLines,
			&x.CommissionSet, &x.RiderStatus, &x.RiderName, &x.RiderAt, &x.CancelReason, &x.TypedFirst, &x.DeliverBy,
			&x.ContactMaskedAt, &x.RiderRef, &x.RiderPhone, &x.RiderPlate, &x.RiderETA, &was.Ref, &was.Name, &was.Plate,
			&x.RiderSwappedAt, &x.RiderSwapSeenAt, &x.Revision, &x.RevisionSeen); err != nil {
			return nil, err
		}
		if was.Ref != "" || was.Name != "" {
			x.RiderWas = &was
		}
		x.RiderLog = []PushRiderEvent{}
		x.Revisions = []PushRevision{}
		x.Difference = x.OurTotal - x.PlatformPaid
		x.Unmatched = []PushUnmatched{}
		if info := out[oid]; info != nil {
			info.Push = &x
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// the lines not matched, each with the rows it is now (a partial void
	// splits a line: same item, name, price and batch)
	err = rowsEach(ctx, q, `SELECT l.order_id, l.ref, l.name, COALESCE((SELECT array_agg(c.id ORDER BY c.id) FROM order_items c
			WHERE c.order_id = p.order_id AND c.item_id = p.item_id AND c.name = p.name AND c.unit_price = p.unit_price
				AND c.batch_id = p.batch_id), '{}')
		FROM platform_push_lines l JOIN order_items p ON p.id = l.order_item_id
		WHERE l.order_id = ANY($1) AND l.matched = 'none' ORDER BY l.order_id, l.seq`, []any{ids}, func(r pgx.Rows) error {
		var oid int64
		var u PushUnmatched
		if err := r.Scan(&oid, &u.Ref, &u.Name, &u.ItemIDs); err != nil {
			return err
		}
		if info := out[oid]; info != nil && info.Push != nil {
			info.Push.Unmatched = append(info.Push.Unmatched, u)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := loadPushRevisions(ctx, q, ids, out); err != nil {
		return nil, err
	}
	if err := loadPlatformCredits(ctx, q, ids, out); err != nil {
		return nil, err
	}
	return out, loadPushRiderLogs(ctx, q, ids, out)
}

// ---- entering an order ----

// PlatformOrderInput is a platform order as staff copy it from the platform.
type PlatformOrderInput struct {
	PlatformID int64 `json:"platform_id"`
	// BrandID is the brand whose shop on the platform took the order (0 = the main one).
	BrandID int64 `json:"brand_id"`
	// PlatformNo is the platform's own number of the order (GF-123).
	PlatformNo string `json:"platform_no"`
	// Pickup is who collects it: the platform's rider (default) or the customer.
	Pickup       string     `json:"pickup"`
	ScheduledFor *time.Time `json:"scheduled_for"`
	CustomerName string     `json:"customer_name"`
	// CustomerPhoneRaw: the number a platform pushed, as it came (pushes
	// only); ContactPhone: that number kept whole when it reads as one (the
	// number staff and the rider call, never the order's customer_phone)
	CustomerPhoneRaw string      `json:"-"`
	ContactPhone     string      `json:"-"`
	Note             string      `json:"note"`
	StaffNote        string      `json:"staff_note"`
	Items            []StaffLine `json:"items"`
	// PackagingFee is what the platform lets the store charge for packing.
	PackagingFee int64 `json:"packaging_fee"`
	// MerchantPromo is the store's own offer on the platform, PlatformPromo
	// the platform's; both are amounts off the whole order.
	MerchantPromo int64 `json:"merchant_promo"`
	PlatformPromo int64 `json:"platform_promo"`
	// Commission replaces the commission worked out from the rate, with a reason.
	Commission       *int64 `json:"commission"`
	CommissionReason string `json:"commission_reason"`
	// ExpectedTotal is the amount the staff member saw.
	ExpectedTotal *int64 `json:"expected_total"`
	// Delivery is where an order the store delivers itself goes, and the
	// delivery fee the customer paid the platform for it (a pushed order
	// with Pickup store only: docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5,
	// rule KF8); nil for every other platform order.
	Delivery *platformDelivery `json:"-"`
}

// platformDelivery is the address of a store-delivered platform order as
// the platform gave it, the store's delivery area it falls in when it gave
// the point (none: the order is taken all the same, Q4), and the fee.
type platformDelivery struct {
	Line, Unit, Note string
	Lat, Lng         *float64
	ZoneID           *int64
	ZoneName         string
	ZoneDistanceM    *int
	Pin              string
	Fee              int64
}

// PlatformQuote is a platform order priced, before it is placed.
type PlatformQuote struct {
	Currency string      `json:"currency"`
	Lines    []QuoteLine `json:"lines"`
	Totals   Totals      `json:"totals"`
	// Receivable is what the platform owes the store: the total and the
	// platform's discount. Payout is that less the commission.
	Receivable     int64  `json:"receivable"`
	CommissionRate int    `json:"commission_rate_bp"`
	CommissionBase string `json:"commission_base"`
	Commission     int64  `json:"commission"`
	CommissionAuto int64  `json:"commission_auto"`
	Payout         int64  `json:"payout"`
	// Duplicate is the order already entered with this platform number today.
	Duplicate *PlatformDuplicate `json:"duplicate,omitempty"`

	platform *BranchPlatform
	pr       *priced
	pricer   *platformPricer
	no       string
	brand    *Brand
}

// PlatformDuplicate is an order already entered with the same platform number.
type PlatformDuplicate struct {
	OrderID   int64     `json:"order_id"`
	PublicNo  string    `json:"public_no"`
	CreatedAt time.Time `json:"created_at"`
}

var platformNoRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}\-_#./ ]{0,39}$`)

func (in *PlatformOrderInput) check() error {
	in.PlatformNo = strings.TrimSpace(in.PlatformNo)
	in.CustomerName, in.Note, in.StaffNote = strings.TrimSpace(in.CustomerName), strings.TrimSpace(in.Note), strings.TrimSpace(in.StaffNote)
	in.CommissionReason = strings.TrimSpace(in.CommissionReason)
	if in.Pickup == "" {
		in.Pickup = "rider"
	}
	// staff type in what the platform's rider or the customer comes for;
	// an order the store delivers itself only comes pushed, with its address
	if in.Pickup != "rider" && in.Pickup != "customer" || in.Delivery != nil {
		return ErrValidation("pickup must be rider or customer")
	}
	if len([]rune(in.CustomerName)) > 60 || len([]rune(in.Note)) > 300 || len([]rune(in.StaffNote)) > 300 ||
		len([]rune(in.CommissionReason)) > 200 {
		return ErrValidation("text too long")
	}
	for _, v := range []int64{in.PackagingFee, in.MerchantPromo, in.PlatformPromo} {
		if v < 0 || v > 100_000_000 {
			return ErrValidation("amounts must be between 0 and 1,000,000")
		}
	}
	if in.Commission != nil {
		if *in.Commission < 0 || *in.Commission > 100_000_000 {
			return ErrValidation("invalid commission")
		}
		if in.CommissionReason == "" {
			return ErrValidation("say why the commission was changed")
		}
	}
	return nil
}

// checkNo checks the platform's number, needed to place the order.
func (in *PlatformOrderInput) checkNo() error {
	if !platformNoRe.MatchString(in.PlatformNo) {
		return ErrValidation("enter the platform's order number")
	}
	return nil
}

// platformQuote prices a platform order: the platform's prices, tax
// included, no service charge or delivery fee, the store's offer on the
// whole order, the platform's after tax; and the commission.
func platformQuote(ctx context.Context, q Querier, b *Branch, in PlatformOrderInput) (*PlatformQuote, error) {
	if in.PlatformID == 0 {
		return nil, ErrValidation("choose the platform")
	}
	// the brand's shop on the platform: its terms, its menu and prices
	brand, err := orderBrand(ctx, q, b.ID, in.BrandID)
	if err != nil {
		return nil, err
	}
	list, err := branchPlatforms(ctx, q, b.ID, brand.ID, true)
	if err != nil {
		return nil, err
	}
	var bp *BranchPlatform
	for i := range list {
		if list[i].ID == in.PlatformID && list[i].Active {
			bp = &list[i]
		}
	}
	if bp == nil {
		return nil, Err(http.StatusUnprocessableEntity, "PLATFORM_OFF", "the store does not sell on this platform")
	}
	pp, err := loadPlatformPricer(ctx, q, b.ID, bp.ID, bp.Markup, bp.RoundStep, brand.IsMain)
	if err != nil {
		return nil, err
	}
	service := "delivery"
	if in.Pickup == "customer" {
		service = "pickup"
	}
	items := []QuoteLineInput{}
	for _, l := range in.Items {
		items = append(items, QuoteLineInput{ItemID: l.ItemID, Qty: l.Qty, OptionIDs: l.OptionIDs,
			Note: strings.TrimSpace(l.Note), NoteTagIDs: l.NoteTagIDs, repeat: true, force: true})
	}
	lines, _, err := priceLinesOn(ctx, q, b.ID, brand, service, items, pp)
	if err != nil {
		return nil, err
	}
	out, err := platformMoney(b, bp, brand, pp, in, lines)
	if err != nil {
		return nil, err
	}
	if in.PlatformNo != "" {
		if out.Duplicate, err = platformDuplicate(ctx, q, b, bp.ID, in.PlatformNo); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// platformMoney prices a platform order's lines: the platform's prices, tax
// included, no service charge, the store's offer on the whole order, the
// platform's after tax; and the commission. The lines come at our platform
// prices (staff typing it in) or at the platform's own (a pushed order,
// docs/OPEN_API_DESIGN.md rule KF1). A delivery fee only on an order the
// store delivers itself: what the customer paid the platform for it (rule
// KF8); it is in the total and so in what the platform owes the store, and
// not in what the commission is worked out on (KF9: commissionBase reads
// the goods).
func platformMoney(b *Branch, bp *BranchPlatform, brand *Brand, pp *platformPricer, in PlatformOrderInput, lines []QuoteLine) (*PlatformQuote, error) {
	var sub int64
	for i := range lines {
		lines[i].Basket = 1
		sub += lines[i].LineTotal
	}
	if in.MerchantPromo > sub {
		return nil, ErrValidation("the store's offer is more than the dishes")
	}
	mi := platformMoneyIn(b, bp, in)
	for i, l := range lines {
		mi.Lines = append(mi.Lines, pricing.Line{Key: strconv.Itoa(i), Amount: l.LineTotal})
	}
	p, err := priceMoney(mi)
	if err != nil {
		return nil, err
	}
	t := p.Totals
	if t.PlatformSubsidy != in.PlatformPromo {
		return nil, ErrValidation("the platform's discount is more than the order")
	}
	out := &PlatformQuote{Currency: b.Currency, Lines: lines, Totals: t, Receivable: platformReceivable(t.Total, t.PlatformSubsidy, 0, 0),
		CommissionRate: bp.Commission, CommissionBase: bp.CommissionBase, platform: bp, pr: p, pricer: pp, no: in.PlatformNo,
		brand: brand}
	out.CommissionAuto = pricing.Commission(commissionBase(bp.CommissionBase, t.Subtotal, t.MerchantDiscount), bp.Commission)
	out.Commission = out.CommissionAuto
	if in.Commission != nil {
		out.Commission = *in.Commission
	}
	out.Payout = platformPayout(out.Receivable, out.Commission)
	return out, nil
}

// platformMoneyIn is a platform order as the engine takes it, its lines
// still to be put in: the store's tax, the packing fee the platform lets it
// charge, the delivery fee of an order the store delivers itself (KF8), the
// store's own offer on the platform as the order's promotion and the
// platform's as a coupon it pays for. One place for the order when it is
// made (platformMoney) and when the platform changes it (PushReplace, KF10).
func platformMoneyIn(b *Branch, bp *BranchPlatform, in PlatformOrderInput) moneyIn {
	mi := moneyIn{Fees: TaxConfig{TaxRateBP: b.TaxRateBP, TaxInclusive: true, PackagingFee: in.PackagingFee}}
	if in.Delivery != nil {
		mi.Delivery = in.Delivery.Fee
	}
	if in.MerchantPromo > 0 {
		mi.Promo = &Promotion{Kind: KindPlatformMerchantPromo, Name: platformOfferName(bp), NameEn: bp.Name + " offer", Value: in.MerchantPromo,
			Status: "active"}
		mi.PromoOff = Discount{Goods: in.MerchantPromo}
	}
	if in.PlatformPromo > 0 {
		mi.Coupons = []orderCoupon{{Kind: KindPlatformPromo, FundedBy: "platform", Name: bp.Name,
			NameEn: bp.Name, Amount: in.PlatformPromo}}
	}
	return mi
}

// platformOfferName is how the store's offer on a platform is named on the order.
func platformOfferName(bp *BranchPlatform) string { return bp.Name + " 商家活动" }

// platformDuplicate finds an order of this business day with the same
// platform number that was not cancelled.
func platformDuplicate(ctx context.Context, q Querier, b *Branch, platformID int64, no string) (*PlatformDuplicate, error) {
	var d PlatformDuplicate
	err := q.QueryRow(ctx, `SELECT id, public_no, created_at FROM orders WHERE branch_id=$1 AND platform_id=$2
		AND lower(platform_order_no) = lower($3) AND biz_date = $4::date AND acceptance_status NOT IN ('rejected','cancelled')
		ORDER BY id DESC LIMIT 1`, b.ID, platformID, no, b.businessDay(time.Now()).Format("2006-01-02")).
		Scan(&d.OrderID, &d.PublicNo, &d.CreatedAt)
	if isNoRows(err) {
		return nil, nil
	}
	return &d, err
}

// PlatformQuote prices what staff have entered so far.
func (a *App) PlatformQuote(ctx context.Context, branchID int64, in PlatformOrderInput) (*PlatformQuote, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return platformQuote(ctx, a.DB, b, in)
}

// PlacePlatformOrder enters a platform order. It is accepted at once and goes
// to the kitchen; nothing is sent to the customer, who follows it on the platform.
func (a *App) PlacePlatformOrder(ctx context.Context, branchID int64, actor Actor, idemKey string, in PlatformOrderInput) (*Order, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	if err := in.checkNo(); err != nil {
		return nil, err
	}
	var orderID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("platform-order:%d", b.ID)
		var rec staffPlaced
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &rec)
		if err != nil {
			return err
		}
		if replayed {
			orderID = rec.OrderID
			return nil
		}
		// no new order while the merchant can only look for its fees (FW13)
		if err := feeLockedStore(ctx, tx, b); err != nil {
			return err
		}
		// one number of a platform is entered once a day: two staff typing the same order wait for each other
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			fmt.Sprintf("platform-no:%d:%d:%s", b.ID, in.PlatformID, strings.ToLower(in.PlatformNo))); err != nil {
			return err
		}
		cur, err := platformQuote(ctx, tx, b, in)
		if err != nil {
			return err
		}
		if d := cur.Duplicate; d != nil {
			return ErrD(http.StatusConflict, "DUPLICATE", "this platform order was entered already", d)
		}
		if in.ExpectedTotal != nil && *in.ExpectedTotal != cur.Totals.Total {
			return ErrD(http.StatusConflict, "QUOTE_CHANGED", "the amount changed, please confirm it again",
				map[string]any{"total": cur.Totals.Total})
		}
		if cur.Payout < 0 {
			return ErrValidation("the commission is more than the store receives for this order")
		}
		bp := cur.platform
		t := cur.Totals
		if orderID, _, err = insertPlatformOrder(ctx, tx, a, b, actor, cur, in, ""); err != nil {
			return err
		}
		manual := in.Commission != nil
		if err := audit(ctx, tx, b.ID, orderID, actor, "order.platform_placed", map[string]any{"platform": bp.Name,
			"platform_no": in.PlatformNo, "total": t.Total, "merchant_promo": in.MerchantPromo,
			"platform_promo": in.PlatformPromo, "commission": cur.Commission, "commission_manual": manual}); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, staffPlaced{OrderID: orderID}); err != nil {
			return err
		}
		// Taken on the platform already: straight to the kitchen (§13,
		// question 15), in the same transaction, so that a saved order is
		// never left waiting (review 5b80f72 B03-4).
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return a.acceptTx(ctx, tx, o, actor)
	})
	if err != nil {
		return nil, wrap("place platform order", err)
	}
	return loadOrder(ctx, a.DB, orderID)
}

// insertPlatformOrder writes a priced platform order: the order, its lines
// (source "platform_push" for a pushed order's, rule KF1), the stock it
// takes, its commission and its amounts. It is not accepted yet.
func insertPlatformOrder(ctx context.Context, tx pgx.Tx, a *App, b *Branch, actor Actor, cur *PlatformQuote, in PlatformOrderInput, source string) (int64, []int64, error) {
	bp := cur.platform
	biz := b.businessDay(time.Now()).Format("2006-01-02")
	no := orderNo{Type: TypePlatform, Public: bp.Prefix + " " + in.PlatformNo, BizDate: biz}
	nonce := randomBytes(16)
	if err := moneyEvent(ctx, tx, "placed", 0, actor); err != nil {
		return 0, nil, err
	}
	t := cur.Totals
	// an order the store delivers itself is a delivery with its address (the
	// platform's, never an address of a customer of ours: no address_id, no
	// member); every other platform order is come for at the store
	service, dv := "pickup", &platformDelivery{}
	if in.Delivery != nil {
		service, dv = "delivery", in.Delivery
	}
	var orderID int64
	err := tx.QueryRow(ctx, `INSERT INTO orders (merchant_id, branch_id, public_no, access_token_hash, token_nonce, channel, service_type, customer_name, customer_phone, note, currency,
		subtotal, packaging_fee, delivery_fee, service_charge, service_charge_bp, tax_amount, tax_inclusive, tax_rate_bp,
		discount, total, payment_method, payment_status, pay_type, amount_received, accept_deadline,
		scheduled_for, release_at, placed_by, staff_note,
		platform_id, platform_order_no, platform_pickup, platform_markup_bp, platform_round_step, brand_id, customer_phone_raw, contact_phone,
		address_line, address_unit, address_note, dest_lat, dest_lng, zone_id, zone_name, zone_distance_m, contact_pin)
		VALUES ($1,$2,$3,$4,$5,'staff',$28,$6,'',$7,$8,$9,$10,$29,0,0,$11,true,$12,$13,$14,'prepaid','paid','platform',$14,
			now() + make_interval(mins => $15), $16::timestamptz, $16::timestamptz - make_interval(mins => $17),
			NULLIF($18, 0), $19, $20, $21, $22, $23, $24, $25, $26, $27,
			$30, $31, $32, $33, $34, $35, $36, $37, $38)
		RETURNING id`,
		b.MerchantID, b.ID, no.Public, hashToken(a.orderToken(nonce)), nonce, in.CustomerName, in.Note,
		b.Currency, t.Subtotal, t.PackagingFee, t.TaxAmount, t.TaxRateBP, t.Discount, t.Total,
		b.AcceptTimeoutMinutes, in.ScheduledFor, b.PrepMinutes, actor.ID, in.StaffNote,
		bp.ID, in.PlatformNo, in.Pickup, cur.pricer.MarkupBP, cur.pricer.Step, cur.brand.ID, in.CustomerPhoneRaw, in.ContactPhone,
		service, t.DeliveryFee, dv.Line, dv.Unit, dv.Note, dv.Lat, dv.Lng, dv.ZoneID, dv.ZoneName, dv.ZoneDistanceM, dv.Pin).Scan(&orderID)
	if err != nil {
		return 0, nil, wrap("insert platform order", err)
	}
	if err := stampOrder(ctx, tx, orderID, no, ""); err != nil {
		return 0, nil, err
	}
	var batchID int64
	if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq) VALUES ($1, 1) RETURNING id`,
		orderID).Scan(&batchID); err != nil {
		return 0, nil, err
	}
	lineIDs := []int64{}
	for _, l := range cur.Lines {
		opts, _ := json.Marshal(l.Options)
		var lineID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name,
			name_en, unit_price, qty, line_total, options, note, needs_prep, basket_no, name_customer, note_tags, base_name, price_source)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,1,'',$13,$14,$15) RETURNING id`, orderID, b.ID, batchID, l.ItemID, l.Name,
			l.NameEn, l.UnitPrice, l.Qty, l.LineTotal, opts, l.Note, l.NeedsPrep, noteTagsJSON(l.NoteTags), l.BaseName, source).Scan(&lineID); err != nil {
			return 0, nil, wrap("insert order item", err)
		}
		lineIDs = append(lineIDs, lineID)
	}
	// a platform's order was sold already: it is taken even past an
	// empty book (仍然卖), the store sees it below zero
	if err := stockSell(ctx, tx, batchID, actor, true); err != nil {
		return 0, nil, err
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_platform_fees (order_id, branch_id, platform_id, kind, rate_bp,
		base_kind, amount, manual, reason, created_by) VALUES ($1,$2,$3,'commission',$4,$5,$6,$7,$8,$9)`,
		orderID, b.ID, bp.ID, bp.Commission, bp.CommissionBase, cur.Commission, in.Commission != nil, in.CommissionReason, by); err != nil {
		return 0, nil, err
	}
	p := cur.pr
	p.ids = map[string]int64{}
	for i, id := range lineIDs {
		p.ids[strconv.Itoa(i)] = id
	}
	if err := saveMoney(ctx, tx, b, orderID, p, false); err != nil {
		return 0, nil, err
	}
	return orderID, lineIDs, nil
}

// ---- after the order ----

// SetPlatformCommission types the commission of a platform order (with a
// reason), or with amount nil works it out from the rate again.
func (a *App) SetPlatformCommission(ctx context.Context, orderID int64, amount *int64, reason string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if amount != nil && (*amount < 0 || *amount > 100_000_000) {
		return nil, ErrValidation("invalid commission")
	}
	if amount != nil && reason == "" {
		return nil, ErrValidation("say why the commission was changed")
	}
	if len([]rune(reason)) > 200 {
		return nil, ErrValidation("text too long")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		var id, before int64
		err := tx.QueryRow(ctx, `SELECT id, amount FROM order_platform_fees WHERE order_id=$1 AND kind='commission' FOR UPDATE`,
			o.ID).Scan(&id, &before)
		if isNoRows(err) {
			return ErrInvalidState("not a platform order")
		} else if err != nil {
			return err
		}
		if amount != nil {
			_, err = tx.Exec(ctx, `UPDATE order_platform_fees SET amount=$2, manual=true, reason=$3, updated_at=now() WHERE id=$1`,
				id, *amount, reason)
		} else {
			_, err = tx.Exec(ctx, `UPDATE order_platform_fees SET manual=false, reason='', updated_at=now() WHERE id=$1`, id)
		}
		if err != nil {
			return err
		}
		if err := refreshPlatformFees(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := checkPayout(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		return audit(ctx, tx, o.BranchID, o.ID, actor, "order.platform_commission",
			map[string]any{"before": before, "amount": amount, "reason": reason})
	})
}

// checkPayout refuses charges that are more than the store gets for the order
// (D11); what the platform took back later is not counted.
func checkPayout(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var total, subsidy, charges int64
	if err := tx.QueryRow(ctx, `SELECT o.total, o.platform_subsidy,
		COALESCE((SELECT sum(f.amount) FROM order_platform_fees f WHERE f.order_id = o.id), 0)
		FROM orders o WHERE o.id=$1`, orderID).Scan(&total, &subsidy, &charges); err != nil {
		return err
	}
	if platformPayout(platformReceivable(total, subsidy, 0, 0), charges) < 0 {
		return ErrValidation("the charges are more than the store receives for this order")
	}
	return nil
}

// AddPlatformFee records another charge of the platform on an order (an
// advertising fee, a packaging charge). The same Idempotency-Key records it
// once: a double click or a retry after a lost reply does not charge twice.
func (a *App) AddPlatformFee(ctx context.Context, orderID int64, amount int64, reason, idemKey string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if amount <= 0 || amount > 100_000_000 {
		return nil, ErrValidation("the amount must be more than 0")
	}
	if reason == "" || len([]rune(reason)) > 200 {
		return nil, ErrValidation("say what the charge is for")
	}
	// recorded once: without a key a second press would be a second charge
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		scope := fmt.Sprintf("platform-fee:%d", o.ID)
		req := hashJSON(map[string]any{"amount": amount, "reason": reason})
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, req, &done); err != nil || replayed {
			return err
		}
		var platformID *int64
		if err := tx.QueryRow(ctx, `SELECT platform_id FROM orders WHERE id=$1`, o.ID).Scan(&platformID); err != nil {
			return err
		}
		if platformID == nil {
			return ErrInvalidState("not a platform order")
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_platform_fees (order_id, branch_id, platform_id, kind, base_kind,
			amount, manual, reason, created_by) VALUES ($1,$2,$3,'other','',$4,true,$5,$6)`,
			o.ID, o.BranchID, *platformID, amount, reason, by); err != nil {
			return err
		}
		if err := checkPayout(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.platform_fee", map[string]any{"amount": amount, "reason": reason}); err != nil {
			return err
		}
		// a key's charge counts against its cap for the day (KF6)
		if err := keyMoneyMove(ctx, tx, actor, o.BranchID, MovePlatformFee, amount, o.ID, 0); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
}

// DeletePlatformFee takes back another charge entered by mistake.
func (a *App) DeletePlatformFee(ctx context.Context, orderID, feeID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		var amount int64
		err := tx.QueryRow(ctx, `DELETE FROM order_platform_fees WHERE id=$1 AND order_id=$2 AND kind='other' RETURNING amount`,
			feeID, o.ID).Scan(&amount)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		return audit(ctx, tx, o.BranchID, o.ID, actor, "order.platform_fee_deleted", map[string]any{"amount": amount})
	})
}

// RecordPlatformDeduction records money the platform took back from the store
// for an order (a complaint, a missing dish). The platform refunds the
// customer itself; the store only keeps the record, as a refund paid by the
// platform, so the reconciliation shows it (§7.4). The same Idempotency-Key
// records it once.
func (a *App) RecordPlatformDeduction(ctx context.Context, orderID int64, amount int64, reason, idemKey string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if amount <= 0 {
		return nil, ErrValidation("the amount must be more than 0")
	}
	if reason == "" || len([]rune(reason)) > 200 {
		return nil, ErrValidation("say why the platform took it back")
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		scope := fmt.Sprintf("platform-deduction:%d", o.ID)
		req := hashJSON(map[string]any{"amount": amount, "reason": reason})
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, req, &done); err != nil || replayed {
			return err
		}
		if _, err := recordPlatformDeduction(ctx, tx, o, amount, reason, actor); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, true); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// recordPlatformDeduction writes what the platform took back on the locked
// order, in the caller's transaction: an order_refunds row with the method
// "platform" (D7: no more than the order's amount still kept), counted
// against a key's cap (KF6). Returns the row.
func recordPlatformDeduction(ctx context.Context, tx pgx.Tx, o *lockedOrder, amount int64, reason string, actor Actor) (int64, error) {
	var platformID *int64
	var refunded int64
	if err := tx.QueryRow(ctx, `SELECT platform_id, COALESCE((SELECT sum(amount) FROM order_refunds r WHERE r.order_id = o.id), 0)
		FROM orders o WHERE o.id=$1`, o.ID).Scan(&platformID, &refunded); err != nil {
		return 0, err
	}
	if platformID == nil {
		return 0, ErrInvalidState("not a platform order")
	}
	if o.Acceptance == "rejected" || o.Acceptance == "cancelled" {
		return 0, ErrInvalidState("the order was cancelled")
	}
	if amount > o.Total-refunded {
		return 0, ErrValidation("more than the order's amount")
	}
	var by, approvedBy *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	if actor.ApprovedBy != 0 {
		approvedBy = &actor.ApprovedBy
	}
	var refundID int64
	if err := tx.QueryRow(ctx, `INSERT INTO order_refunds (order_id, branch_id, lines, amount, method, reason, reason_kind,
		refunded_by, approved_by, pay_type) VALUES ($1,$2,'[]',$3,'platform',$4,'store',$5,$6,'platform') RETURNING id`,
		o.ID, o.BranchID, amount, reason, by, approvedBy).Scan(&refundID); err != nil {
		return 0, err
	}
	if err := bump(ctx, tx, o.ID); err != nil {
		return 0, err
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.platform_deduction",
		map[string]any{"amount": amount, "reason": reason}); err != nil {
		return 0, err
	}
	// a key's record counts against its cap for the day (KF6)
	if err := keyMoneyMove(ctx, tx, actor, o.BranchID, MovePlatformDeduction, amount, o.ID, refundID); err != nil {
		return 0, err
	}
	return refundID, nil
}
