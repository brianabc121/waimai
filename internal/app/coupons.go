package app

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Coupons (docs/COUPON_DESIGN.md). A customer holds coupons; at checkout one
// of each kind can be used, on top of the store's promotion. They are taken
// off in a fixed order: spend-threshold, then no-minimum, then delivery fee,
// all paid by the store; the platform coupon comes last and is paid by the
// platform.

const (
	CouponStoreFree      = "store_free"
	CouponStoreThreshold = "store_threshold"
	CouponStoreDelivery  = "store_delivery"
	CouponPlatformFree   = "platform_free"
)

// couponOrder is the order coupons are applied in.
var couponOrder = []string{CouponStoreThreshold, CouponStoreFree, CouponStoreDelivery, CouponPlatformFree}

// discountOrder is couponOrder and then the platform's own discount on a
// platform order, which is not a coupon anyone holds.
var discountOrder = append(append([]string{}, couponOrder...), KindPlatformPromo)

func validCouponKind(k string) bool {
	for _, x := range couponOrder {
		if x == k {
			return true
		}
	}
	return false
}

// CustomerCoupon is one coupon a customer holds.
type CustomerCoupon struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Issuer   string `json:"issuer"`
	BranchID *int64 `json:"branch_id"`
	// BrandID is the brand a store coupon works at (named by StoreSlug, StoreName).
	BrandID     *int64 `json:"brand_id"`
	StoreSlug   string `json:"store_slug"`
	StoreName   string `json:"store_name"`
	StoreNameEn string `json:"store_name_en"`
	Currency    string `json:"currency"`
	Name        string `json:"name"`
	NameEn      string `json:"name_en"`
	// NameTr is the name in the customer's language, when it differs.
	NameTr string `json:"name_tr,omitempty"`
	// Value is the amount off; 0 on a delivery coupon means the whole fee.
	Value     int64      `json:"value"`
	Threshold int64      `json:"threshold"`
	Source    string     `json:"source"`
	IssuedAt  time.Time  `json:"issued_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	Status    string     `json:"status"` // available, used, expired
	OrderID   *int64     `json:"-"`
	UsedAt    *time.Time `json:"used_at"`
	// Where a platform coupon works: a country, maybe one province of it.
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Province    string `json:"province"`
	// OrderKinds are the orders it is for: goods, service or both
	// (docs/ORDER_KIND_DESIGN.md K3), as its batch said when it was given.
	OrderKinds []string `json:"order_kinds"`
	// Chain says where a head office coupon works (issuer hq): its store
	// is the one where it was claimed.
	Chain *CouponChain `json:"chain,omitempty"`

	scope          string
	scopeBranchIDs []int64
	// a head office coupon's merchant, brands, groups and who pays (LS3, LS4)
	merchantID    *int64
	mainBrand     bool
	chainBrandIDs []int64
	hqGroupIDs    []int64
	hqFunded      bool
	// notHere: a head office coupon of the store's merchant that does not
	// work at this store or brand (shown, not usable)
	notHere bool
}

// CouponChain is where a head office coupon works, in words: "一品湘全部门店"
// or "马尼拉区 4 家店" (docs/CHAIN_DESIGN.md §10.2).
type CouponChain struct {
	// Name is the merchant's.
	Name string `json:"name"`
	// All: every store of it; else Stores stores, those of Groups (and some
	// more) when it was claimed.
	All    bool     `json:"all"`
	Groups []string `json:"groups"`
	Stores int      `json:"stores"`
	// Brands: the head office brands whose outlets it is for, when it is
	// not for the stores' main brands.
	Brands []string `json:"brands"`
}

// CouponChoice is a coupon as the checkout offers it: whether it can be used
// on this cart, why not, and what it would take off.
type CouponChoice struct {
	CustomerCoupon
	Usable bool `json:"usable"`
	// Reason is "" when usable, else not_here (a head office coupon for
	// other stores or brands), below_threshold, delivery_only or no_saving.
	Reason string `json:"reason"`
	// Short is how much more food is needed when below the threshold.
	Short    int64 `json:"short"`
	Saves    int64 `json:"saves"`
	Selected bool  `json:"selected"`
}

// AppliedCoupon is a coupon used on a quote.
type AppliedCoupon struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Amount   int64  `json:"amount"`
	FundedBy string `json:"funded_by"`
	// HQFunded: a head office coupon the head office pays for (LS4).
	HQFunded bool `json:"hq_funded,omitempty"`
}

// OrderDiscount is one thing taken off an order: the promotion or a coupon.
type OrderDiscount struct {
	Kind     string `json:"kind"`
	FundedBy string `json:"funded_by"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Amount   int64  `json:"amount"`
	CouponID *int64 `json:"coupon_id"`
}

func fundedBy(kind string) string {
	if kind == CouponPlatformFree {
		return "platform"
	}
	return "store"
}

const couponCols = `c.id, c.kind, c.issuer, c.branch_id, c.brand_id, COALESCE(br.slug, b.slug, ''), COALESCE(br.name, b.name, ''),
	COALESCE(br.name_en, b.name_en, ''),
	c.currency, c.name, c.name_en, c.value, c.threshold, c.source, c.issued_at, c.expires_at,
	CASE WHEN c.status = 'used' THEN 'used' WHEN c.status = 'void' OR c.expires_at <= now() THEN 'expired' ELSE 'available' END,
	c.order_id, c.used_at, c.country, c.country_code, c.province, c.scope, c.scope_branch_ids, c.order_kinds,
	c.merchant_id, c.main_brand, c.chain_brand_ids, c.hq_group_ids, c.hq_funded`

func queryCoupons(ctx context.Context, q Querier, where string, args ...any) ([]CustomerCoupon, error) {
	rows, err := q.Query(ctx, `SELECT `+couponCols+` FROM customer_coupons c LEFT JOIN branches b ON b.id = c.branch_id
		LEFT JOIN brands br ON br.id = c.brand_id
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CustomerCoupon{}
	for rows.Next() {
		var c CustomerCoupon
		if err := rows.Scan(&c.ID, &c.Kind, &c.Issuer, &c.BranchID, &c.BrandID, &c.StoreSlug, &c.StoreName, &c.StoreNameEn,
			&c.Currency, &c.Name, &c.NameEn, &c.Value, &c.Threshold, &c.Source, &c.IssuedAt, &c.ExpiresAt, &c.Status,
			&c.OrderID, &c.UsedAt, &c.Country, &c.CountryCode, &c.Province, &c.scope, &c.scopeBranchIDs, &c.OrderKinds,
			&c.merchantID, &c.mainBrand, &c.chainBrandIDs, &c.hqGroupIDs, &c.hqFunded); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, fillChains(ctx, q, out)
}

// fillChains says in words where each head office coupon works: its
// merchant's name, and the groups and brands it is for.
func fillChains(ctx context.Context, q Querier, cs []CustomerCoupon) error {
	var ms, gs, bs []int64
	for _, c := range cs {
		if c.Issuer == "hq" && c.merchantID != nil {
			ms = append(ms, *c.merchantID)
			gs = append(gs, c.hqGroupIDs...)
			bs = append(bs, c.chainBrandIDs...)
		}
	}
	if len(ms) == 0 {
		return nil
	}
	merchants, groups, brands := map[int64]string{}, map[int64]string{}, map[int64]string{}
	if err := rowsEach(ctx, q, `SELECT 'm', id, name FROM merchants WHERE id = ANY($1)
		UNION ALL SELECT 'g', id, name FROM store_groups WHERE id = ANY($2)
		UNION ALL SELECT 'b', id, name FROM chain_brands WHERE id = ANY($3)`, []any{uniqueIDs(ms), uniqueIDs(gs), uniqueIDs(bs)},
		func(r pgx.Rows) error {
			var k, name string
			var id int64
			if err := r.Scan(&k, &id, &name); err != nil {
				return err
			}
			map[string]map[int64]string{"m": merchants, "g": groups, "b": brands}[k][id] = name
			return nil
		}); err != nil {
		return err
	}
	for i := range cs {
		c := &cs[i]
		if c.Issuer != "hq" || c.merchantID == nil {
			continue
		}
		ch := &CouponChain{Name: merchants[*c.merchantID], All: c.scope == "all", Groups: []string{}, Brands: []string{}}
		if !ch.All {
			ch.Stores = len(c.scopeBranchIDs)
			for _, g := range c.hqGroupIDs {
				if n, ok := groups[g]; ok {
					ch.Groups = append(ch.Groups, n)
				}
			}
		}
		if !c.mainBrand {
			for _, b := range c.chainBrandIDs {
				if n, ok := brands[b]; ok {
					ch.Brands = append(ch.Brands, n)
				}
			}
		}
		c.Chain = ch
	}
	return nil
}

// worksAt says whether a store's, the platform's or the head office's
// coupon covers the store. A head office coupon works at the stores of its
// merchant, of its currency, it was for when claimed (LS3); fitsBrand says
// whether it is for the brand too.
func (c *CustomerCoupon) worksAt(b *Branch) bool {
	if c.Issuer == "store" {
		return c.BranchID != nil && *c.BranchID == b.ID
	}
	if c.Issuer == "hq" {
		return c.merchantID != nil && *c.merchantID == b.MerchantID && c.Currency == b.Currency &&
			(c.scope == "all" || slices.Contains(c.scopeBranchIDs, b.ID))
	}
	if c.Currency != b.Currency {
		return false
	}
	if c.CountryCode != "" && !strings.EqualFold(c.CountryCode, b.CountryCode) ||
		c.Province != "" && !strings.EqualFold(c.Province, b.Province) {
		return false
	}
	in := false
	for _, id := range c.scopeBranchIDs {
		if id == b.ID {
			in = true
		}
	}
	switch c.scope {
	case "only":
		return in
	case "except":
		return !in
	}
	return true
}

// fitsBrand says whether a head office coupon is for a store's brand: the
// store's main brand, or an outlet of one of its head office brands. Every
// other coupon is checked by its store (worksAt, D13).
func (c *CustomerCoupon) fitsBrand(isMain bool, chainBrand *int64) bool {
	if c.Issuer != "hq" {
		return true
	}
	return c.mainBrand && isMain || chainBrand != nil && slices.Contains(c.chainBrandIDs, *chainBrand)
}

// walletFor lists the customer's unused, unexpired coupons that work at the
// store. On the store's own page only the store's coupons do: platform
// coupons are for the mall (docs/ORDER_TYPES_DESIGN.md §9.4).
//
// A store coupon works only at the brand that gave it
// (docs/MULTI_BRAND_DESIGN.md §10); platform coupons at every brand. A head
// office coupon works at the stores and brands it is for, on the mall and
// on the store's own page alike (docs/CHAIN_DESIGN.md §10.2); one of the
// store's merchant that is for other stores or brands is listed too, marked
// notHere, so the checkout can say why it cannot be used.
func walletFor(ctx context.Context, q Querier, phone string, b *Branch, brandID int64, ownSite bool) ([]CustomerCoupon, error) {
	if phone == "" {
		return nil, nil
	}
	cs, err := queryCoupons(ctx, q, `c.customer_id = (SELECT id FROM customers WHERE phone=$1) AND c.status='unused'
		AND c.expires_at > now() AND ((c.issuer = 'store' AND c.branch_id = $2 AND c.brand_id = $4)
			OR (c.issuer = 'platform' AND c.currency = $3) OR (c.issuer = 'hq' AND c.merchant_id = $5 AND c.currency = $3))
		ORDER BY c.expires_at, c.id`, phone, b.ID, b.Currency, brandID, b.MerchantID)
	if err != nil {
		return nil, err
	}
	isMain, chainBrand := true, (*int64)(nil)
	if brandID != 0 {
		if err := q.QueryRow(ctx, `SELECT is_main, chain_brand_id FROM brands WHERE id=$1`, brandID).Scan(&isMain, &chainBrand); err != nil &&
			!isNoRows(err) {
			return nil, err
		}
	}
	out := cs[:0]
	for _, c := range cs {
		if c.Issuer == "hq" {
			c.notHere = !c.worksAt(b) || !c.fitsBrand(isMain, chainBrand)
			out = append(out, c)
			continue
		}
		if c.worksAt(b) && !(ownSite && (c.Issuer == "platform" || fundedBy(c.Kind) == "platform")) {
			out = append(out, c)
		}
	}
	return out, nil
}

// ownSiteOrder says the order was made on the store's own page (an Online-
// order, order_type web): platform coupons are not for it (rule D12,
// docs/ORDER_TYPES_DESIGN.md §9.4). A service order booked there and a
// parcel order the customer asked for themselves are such orders too, so
// their checkouts leave platform coupons out like the goods checkout does
// (docs/PARCEL_DESIGN.md §21.2).
func ownSiteOrder(ctx context.Context, q Querier, orderID int64) (bool, error) {
	var own bool
	err := q.QueryRow(ctx, `SELECT order_type = 'web' FROM orders WHERE id=$1`, orderID).Scan(&own)
	return own, err
}

// couponPick is the outcome of choosing coupons for a cart.
type couponPick struct {
	choices  []CouponChoice
	applied  []AppliedCoupon
	merchant Discount // what the store's coupons take off
	platform *CouponChoice
}

// pickCoupons decides which coupons a cart uses. want nil means "choose for
// me": in each kind the one that saves most, the one expiring first on a tie.
// Otherwise want lists the chosen ids; ids that cannot be used are dropped.
// Thresholds are checked against the original item subtotal; the amounts are
// limited by what the promotion and earlier coupons left.
func pickCoupons(wallet []CustomerCoupon, want []int64, auto bool, service string, subtotal, fee int64, promo Discount) (*couponPick, error) {
	wanted := map[int64]bool{}
	for _, id := range want {
		wanted[id] = true
	}
	if !auto {
		seen := map[string]bool{}
		for _, c := range wallet {
			if wanted[c.ID] {
				if seen[c.Kind] {
					return nil, ErrValidation("only one coupon of each kind can be used")
				}
				seen[c.Kind] = true
			}
		}
	}
	goods, ship := subtotal-promo.Goods, fee-promo.Delivery
	res := &couponPick{choices: []CouponChoice{}, applied: []AppliedCoupon{}}
	// only the coupons for this kind of order are offered at all (K3)
	orderKind := orderKindOf(service)
	for _, kind := range couponOrder {
		var group []CouponChoice
		for _, c := range wallet {
			if c.Kind != kind || !slices.Contains(c.OrderKinds, orderKind) {
				continue
			}
			ch := CouponChoice{CustomerCoupon: c}
			switch {
			case c.notHere:
				ch.Reason = "not_here"
			case kind == CouponStoreDelivery && service != "delivery" && service != promoParcelHome:
				ch.Reason = "delivery_only"
			case subtotal < c.Threshold:
				ch.Reason, ch.Short = "below_threshold", c.Threshold-subtotal
			}
			switch kind {
			case CouponStoreThreshold, CouponStoreFree:
				ch.Saves = min(c.Value, goods)
			case CouponStoreDelivery:
				ch.Saves = ship
				if c.Value > 0 {
					ch.Saves = min(c.Value, ship)
				}
			case CouponPlatformFree:
				ch.Saves = c.Value // limited to what is left to pay, later
			}
			if ch.Reason == "" && ch.Saves <= 0 {
				ch.Reason = "no_saving"
			}
			ch.Usable = ch.Reason == ""
			if !ch.Usable {
				ch.Saves = 0
			}
			group = append(group, ch)
		}
		// usable first, then what saves most, then what expires first
		sort.SliceStable(group, func(i, j int) bool {
			a, b := group[i], group[j]
			if a.Usable != b.Usable {
				return a.Usable
			}
			if a.Saves != b.Saves {
				return a.Saves > b.Saves
			}
			return a.ExpiresAt.Before(b.ExpiresAt)
		})
		sel := -1
		for i := range group {
			if group[i].Usable && (auto || wanted[group[i].ID]) {
				sel = i
				break
			}
		}
		if sel >= 0 {
			ch := &group[sel]
			ch.Selected = true
			switch kind {
			case CouponStoreThreshold, CouponStoreFree:
				goods -= ch.Saves
				res.merchant.Goods += ch.Saves
			case CouponStoreDelivery:
				ship -= ch.Saves
				res.merchant.Delivery += ch.Saves
			}
			if kind != CouponPlatformFree {
				res.applied = append(res.applied, AppliedCoupon{ID: ch.ID, Kind: kind, Name: ch.Name, NameEn: ch.NameEn,
					Amount: ch.Saves, FundedBy: "store", HQFunded: ch.hqFunded})
			}
		}
		res.choices = append(res.choices, group...)
		if sel >= 0 && kind == CouponPlatformFree {
			res.platform = &res.choices[len(res.choices)-len(group)+sel]
		}
	}
	return res, nil
}

// used is what the pick takes off, as an order records it: the store's
// coupons (a head office coupon with who pays for it, LS4), then the
// platform's.
func (p *couponPick) used() []orderCoupon {
	out := []orderCoupon{}
	for _, c := range p.applied {
		id := c.ID
		out = append(out, orderCoupon{CouponID: &id, Kind: c.Kind, FundedBy: c.FundedBy, Name: c.Name, NameEn: c.NameEn,
			Amount: c.Amount, HQFunded: c.HQFunded})
	}
	if pl := p.platform; pl != nil {
		id := pl.ID
		out = append(out, orderCoupon{CouponID: &id, Kind: pl.Kind, FundedBy: "platform", Name: pl.Name, NameEn: pl.NameEn,
			Amount: pl.Value})
	}
	return out
}

// applyCoupons prices the cart with its promotion and coupons: the store's
// coupons after the promotion and before tax, the platform coupon off what is
// left to pay at the end (money.go).
func applyCoupons(quote *Quote, wallet []CustomerCoupon, cfg TaxConfig, dish []*Promotion, dishAdj []pricing.Adjustment,
	promo *Promotion, fee int64, promoD Discount) error {
	in := quote.Input
	var sub int64
	lines := []pricing.Line{}
	for i, l := range quote.Lines {
		sub += l.LineTotal
		lines = append(lines, pricing.Line{Key: strconv.Itoa(i), Amount: l.LineTotal})
	}
	// A coupon's threshold is on the dishes after the dish promotions (a
	// discounted dish, the second one half price) and before the order's
	// promotion: the same amount the order's promotion is judged on
	// (docs/COUPON_DESIGN.md §4, review 58fcf7d D2).
	sub -= dishOff(dishAdj)
	pick, err := pickCoupons(wallet, derefIDs(in.CouponIDs), in.CouponIDs == nil, in.ServiceType, sub, fee, promoD)
	if err != nil {
		return err
	}
	pr, err := priceMoney(moneyIn{Lines: lines, Fees: cfg, Delivery: fee, Dish: dishAdj, DishPromos: dish, Promo: promo,
		PromoOff: promoD, Coupons: pick.used()})
	if err != nil {
		return err
	}
	quote.Totals, quote.promo, quote.pr = pr.Totals, pr.Promo, pr
	quote.DishDiscounts = pr.dishDiscounts()
	quote.Coupons = []AppliedCoupon{}
	ids := []int64{}
	for _, c := range pr.Coupons {
		if c.FundedBy == "platform" {
			pick.platform.Saves = c.Amount
			if c.Amount == 0 {
				pick.platform.Selected = false
				continue
			}
		}
		quote.Coupons = append(quote.Coupons, AppliedCoupon{ID: *c.CouponID, Kind: c.Kind, Name: c.Name, NameEn: c.NameEn,
			Amount: c.Amount, FundedBy: c.FundedBy, HQFunded: c.HQFunded})
		ids = append(ids, *c.CouponID)
	}
	quote.CouponChoices = pick.choices
	quote.Input.CouponIDs = &ids // placing the order uses exactly these
	return nil
}

func derefIDs(p *[]int64) []int64 {
	if p == nil {
		return nil
	}
	return *p
}

// claimCoupons marks the quote's coupons used by the order and records every
// discount on it. A coupon used meanwhile (another phone, another order)
// fails the order with QUOTE_CHANGED.
func claimCoupons(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, phone string, q *Quote, lineIDs []int64) error {
	for _, c := range q.Coupons {
		tag, err := tx.Exec(ctx, `UPDATE customer_coupons SET status='used', order_id=$2, used_at=now()
			WHERE id=$1 AND status='unused' AND expires_at > now()
				AND customer_id = (SELECT id FROM customers WHERE phone=$3)`, c.ID, orderID, phone)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "QUOTE_CHANGED", "a coupon is no longer available, please confirm the new amount")
		}
	}
	return recordDiscounts(ctx, tx, b.ID, orderID, q, lineIDs)
}

// recordDiscounts writes a new order's discount rows (its promotion and
// coupons), who pays for them and each dish line's share; lineIDs are the
// order_items ids of the quote's lines, in order.
func recordDiscounts(ctx context.Context, tx pgx.Tx, branchID, orderID int64, q *Quote, lineIDs []int64) error {
	p := quotePriced(q, lineIDs)
	if err := saveDiscountRows(ctx, tx, branchID, orderID, p); err != nil {
		return err
	}
	if err := saveLineShares(ctx, tx, orderID, p.Result, p.ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE orders SET merchant_discount=$2, platform_subsidy=$3 WHERE id=$1`,
		orderID, q.Totals.MerchantDiscount, q.Totals.PlatformSubsidy)
	return err
}

// quotePriced is a quote's amounts as saveMoney takes them, its lines being
// the order_items lineIDs.
func quotePriced(q *Quote, lineIDs []int64) *priced {
	p := &priced{Totals: q.Totals, Promo: q.promo}
	if q.pr != nil {
		cp := *q.pr
		p = &cp
		p.Totals = q.Totals
	} else {
		for _, c := range q.Coupons {
			id := c.ID
			p.Coupons = append(p.Coupons, orderCoupon{CouponID: &id, Kind: c.Kind, FundedBy: c.FundedBy, Name: c.Name,
				NameEn: c.NameEn, Amount: c.Amount, HQFunded: c.HQFunded})
		}
	}
	if p.Promo == nil && q.Totals.PromotionID != 0 {
		p.Promo = &Promotion{ID: q.Totals.PromotionID}
	}
	p.ids = map[string]int64{}
	for i, id := range lineIDs {
		p.ids[strconv.Itoa(i)] = id
	}
	return p
}

// releaseCoupons gives a rejected or cancelled order's coupons back. They keep
// their expiry date; one that expired meanwhile comes back expired.
func releaseCoupons(ctx context.Context, tx pgx.Tx, orderID int64) error {
	// a coupon that came with a top-up undone since goes, like the ones the
	// undoing found unused (codex review 979ad91 M5); so does a level coupon
	// of a customer whose level was frozen since, like those the freeze
	// found unused (docs/USER_LEVEL_DESIGN.md DJ33)
	_, err := tx.Exec(ctx, `UPDATE customer_coupons c SET order_id=NULL, used_at=NULL,
		status = CASE WHEN EXISTS (SELECT 1 FROM topups tp WHERE tp.id = c.topup_id AND tp.status = 'revoked')
				OR (c.`+levelCouponSQL+` AND EXISTS (SELECT 1 FROM customer_levels l
					WHERE l.customer_id = c.customer_id AND l.frozen_until > now()))
			THEN 'void' ELSE 'unused' END
		WHERE c.order_id=$1 AND c.status='used'`, orderID)
	return err
}

// loadDiscounts fills in each order's discount lines.
func loadDiscounts(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT order_id, kind, funded_by, name, name_en, amount, coupon_id
		FROM order_discounts WHERE order_id = ANY($1) ORDER BY order_id,
			array_position(ARRAY['promotion','dish_promotion','store_threshold','store_free','store_delivery','platform_free'], kind), id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var d OrderDiscount
		var orderID int64
		if err := rows.Scan(&orderID, &d.Kind, &d.FundedBy, &d.Name, &d.NameEn, &d.Amount, &d.CouponID); err != nil {
			return err
		}
		byID[orderID].Discounts = append(byID[orderID].Discounts, d)
	}
	return rows.Err()
}

// ---- issuing ----

// expiryFor is the end of the valid_days-th day (the day of issue is day 1)
// on the store's clock.
func expiryFor(now time.Time, loc *time.Location, days int) time.Time {
	l := now.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+days, 0, 0, 0, 0, loc)
}

// giftRepurchase gives the brand's repurchase coupon when a customer's first
// order at that brand is completed (each brand has its own rule and its
// coupons only work there, docs/MULTI_BRAND_DESIGN.md §10). It runs in the
// transaction that completes the order, so a rolled-back completion gives nothing.
func (a *App) giftRepurchase(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var branchID, brandID, subtotal int64
	var customerID *int64
	var service, brandName, brandNameEn, kind string
	if err := tx.QueryRow(ctx, `SELECT o.branch_id, o.brand_id, br.name, br.name_en, o.customer_id, o.subtotal, o.service_type, o.kind
		FROM orders o JOIN brands br ON br.id = o.brand_id WHERE o.id=$1`, orderID).
		Scan(&branchID, &brandID, &brandName, &brandNameEn, &customerID, &subtotal, &service, &kind); err != nil {
		return err
	}
	if customerID == nil || (service != "delivery" && service != "pickup") || kind != KindGoods {
		return nil
	}
	var bt CouponBatch
	err := tx.QueryRow(ctx, `SELECT `+batchCols+` FROM coupon_batches
		WHERE branch_id=$1 AND brand_id=$2 AND source='repurchase' AND status='active' FOR UPDATE`, branchID, brandID).Scan(bt.scan()...)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	if subtotal < bt.MinOrder {
		return nil
	}
	var before bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE customer_id=$1 AND branch_id=$2 AND id <> $3
		AND brand_id=$4 AND service_type IN ('delivery','pickup') AND fulfillment_status IN ('delivered','picked_up'))`,
		*customerID, branchID, orderID, brandID).Scan(&before); err != nil || before {
		return err
	}
	b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return err
	}
	now := time.Now()
	if bt.MonthlyCap != nil {
		l := now.In(b.location())
		month := time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, b.location())
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE batch_id=$1 AND issued_at >= $2`,
			bt.ID, month).Scan(&n); err != nil {
			return err
		}
		if n >= *bt.MonthlyCap {
			return nil
		}
	}
	exp := expiryFor(now, b.location(), bt.ValidDays)
	var couponID int64
	err = tx.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, currency, name,
		name_en, value, threshold, source, source_order_id, expires_at, brand_id)
		VALUES ($1,$2,'store',$3,$4,$5,$6,$7,$8,$9,'repurchase',$10,$11,$12)
		ON CONFLICT (batch_id, customer_id) WHERE source = 'repurchase' DO NOTHING RETURNING id`,
		bt.ID, *customerID, bt.Kind, branchID, b.Currency, bt.Name, bt.NameEn, bt.Value, bt.Threshold, orderID, exp, brandID).Scan(&couponID)
	if isNoRows(err) {
		return nil // already had it
	} else if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET issued_count = issued_count + 1 WHERE id=$1`, bt.ID); err != nil {
		return err
	}
	zh, en := couponWords(bt.Kind, bt.Value, bt.Threshold, b.Currency)
	day := exp.Add(-time.Second).In(b.location())
	// the coupon is the brand's: its name in both languages (review 5b80f72 B01-8)
	return tell(ctx, tx, *customerID, Message{Kind: "wallet",
		Title:   brandName + "送你一张" + zh,
		TitleEn: pickName(brandNameEn, brandName) + " sent you a coupon: " + en,
		Body:    day.Format("1月2日") + "前在本店下单可用", BodyEn: "Use it at this store by " + day.Format("2 Jan"),
		Link: "/me/coupons", Key: "store_coupon", Args: map[string]string{"store": brandName, "store_en": brandNameEn,
			"kind": bt.Kind, "value": strconv.FormatInt(bt.Value, 10), "threshold": strconv.FormatInt(bt.Threshold, 10),
			"currency": b.Currency, "day": day.Format("2006-01-02")}})
}

// couponWords describes a coupon in a few words, Chinese and English.
func couponWords(kind string, value, threshold int64, currency string) (string, string) {
	v, th := fmtMoney(value, currency), fmtMoney(threshold, currency)
	switch kind {
	case CouponStoreThreshold:
		// the amount off first, as the delivery ones (review 5b80f72 B01-15)
		return "满" + th + "减" + v + "券", v + " off over " + th
	case CouponPlatformFree:
		// a level coupon may ask for a minimum spend (docs/USER_LEVEL_DESIGN.md DJ35)
		if threshold > 0 {
			return "满" + th + "减" + v + "券", v + " off over " + th
		}
	case CouponStoreDelivery:
		if value == 0 {
			if threshold > 0 {
				return "满" + th + "免配送费券", "free delivery over " + th
			}
			return "免配送费券", "free delivery coupon"
		}
		if threshold > 0 {
			return "满" + th + "配送费减" + v + "券", v + " off delivery over " + th
		}
		return "配送费减" + v + "券", v + " off delivery"
	}
	return v + "无门槛券", v + " off, no minimum"
}

// RemindExpiringCoupons leaves one message for each coupon that runs out in
// the next three days and has not been used. Coupons given less than a day
// ago are left alone.
func (a *App) RemindExpiringCoupons(ctx context.Context) (int, error) {
	// marked and told in one go: a message that fails leaves every coupon
	// of the round to the next one, none marked without its message
	// (review 58fcf7d L46)
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE customer_coupons c SET reminded_at = now()
			WHERE c.status='unused' AND c.reminded_at IS NULL AND c.expires_at > now()
				AND c.expires_at <= now() + interval '3 days' AND c.issued_at < now() - interval '1 day'
			RETURNING c.customer_id, c.kind, c.value, c.threshold, c.currency, c.expires_at,
				COALESCE((SELECT br.name FROM brands br WHERE br.id = c.brand_id), (SELECT name FROM merchants m WHERE m.id = c.merchant_id),
					(SELECT name FROM branches b WHERE b.id = c.branch_id), ''),
				COALESCE((SELECT NULLIF(br.name_en, '') FROM brands br WHERE br.id = c.brand_id), ''),
				c.issuer, c.country, c.province, c.scope, cardinality(c.scope_branch_ids)`)
		if err != nil {
			return err
		}
		type due struct {
			cust                      int64
			kind, cur, store          string
			storeEn                   string // the brand's English name, when it has one
			issuer, country, province string
			scope                     string
			stores                    int
			value, threshold          int64
			exp                       time.Time
		}
		var list []due
		for rows.Next() {
			var d due
			if err := rows.Scan(&d.cust, &d.kind, &d.value, &d.threshold, &d.cur, &d.exp, &d.store, &d.storeEn,
				&d.issuer, &d.country, &d.province, &d.scope, &d.stores); err != nil {
				rows.Close()
				return err
			}
			list = append(list, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range list {
			zh, en := couponWords(d.kind, d.value, d.threshold, d.cur)
			// whose it is: the brand that gave it (the customer knows the
			// brand, not the merchant behind it), by its English name in the
			// English words; a platform coupon says where it works, which is
			// one country at most (review 21f1e0c B01-4, B01-9)
			body, bodyEn := platformWhere(d.country, d.province, d.scope, d.stores)
			args := map[string]string{"kind": d.kind, "value": strconv.FormatInt(d.value, 10),
				"threshold": strconv.FormatInt(d.threshold, 10), "currency": d.cur}
			if d.issuer != "platform" && d.store != "" {
				body, bodyEn = d.store, d.store
				if d.storeEn != "" {
					bodyEn = d.storeEn
				}
			} else if d.country == "" && d.province == "" && d.stores == 0 {
				args["_body"] = "msg.any_store"
			}
			if err := tell(ctx, tx, d.cust, Message{Kind: "wallet", Title: "你的" + zh + "快过期了",
				TitleEn: "Your coupon expires soon: " + en, Body: body, BodyEn: bodyEn, Link: "/me/coupons",
				Key: "coupon_expiring", Args: args}); err != nil {
				return err
			}
		}
		n = len(list)
		return nil
	})
	return n, err
}

// MyCoupons lists a customer's coupons: available ones first, those running
// out soonest at the top; then used and expired ones, newest first.
func (a *App) MyCoupons(ctx context.Context, customerID int64) ([]CustomerCoupon, error) {
	return queryCoupons(ctx, a.DB, `c.customer_id=$1 ORDER BY
		(c.status='unused' AND c.expires_at > now()) DESC,
		CASE WHEN c.status='unused' AND c.expires_at > now() THEN c.expires_at END,
		COALESCE(c.used_at, c.expires_at) DESC, c.id DESC LIMIT 200`, customerID)
}

// OwnSiteCoupons keeps, of the customer's coupons, those a store's own page
// shows: the store's own of this brand, and the head office's that work at
// this store and brand, as its checkout offers them (walletFor; review
// 5b80f72 B31-2: a chain coupon claimed at another store was hidden here).
func (a *App) OwnSiteCoupons(ctx context.Context, list []CustomerCoupon, branchID, brandID int64) ([]CustomerCoupon, error) {
	var b *Branch
	isMain, chainBrand := true, (*int64)(nil)
	out := list[:0]
	for _, c := range list {
		switch c.Issuer {
		case "store":
			if c.BranchID != nil && *c.BranchID == branchID && c.BrandID != nil && *c.BrandID == brandID {
				out = append(out, c)
			}
		case "hq":
			if b == nil {
				var err error
				if b, err = readBranch(ctx, a.DB, branchID); err != nil {
					return nil, err
				}
				if brandID != 0 {
					if err := a.DB.QueryRow(ctx, `SELECT is_main, chain_brand_id FROM brands WHERE id=$1`, brandID).
						Scan(&isMain, &chainBrand); err != nil && !isNoRows(err) {
						return nil, err
					}
				}
			}
			if c.worksAt(b) && c.fitsBrand(isMain, chainBrand) {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// orderGift is the coupon an order earned, if any.
func orderGift(ctx context.Context, q Querier, orderID int64) (*CustomerCoupon, error) {
	cs, err := queryCoupons(ctx, q, `c.source_order_id=$1 ORDER BY c.id LIMIT 1`, orderID)
	if err != nil || len(cs) == 0 {
		return nil, err
	}
	return &cs[0], nil
}
