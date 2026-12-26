package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

// Batches of coupons other than the welcome-back gift: coupons a store lets
// customers claim on its page, and platform coupons, given to new customers
// or by hand (docs/COUPON_DESIGN.md §3.5, §7).

// BatchStats says what became of a batch's coupons.
type BatchStats struct {
	Issued int   `json:"issued"`
	Used   int   `json:"used"`
	Open   int   `json:"open"`
	Spent  int64 `json:"spent"` // what used coupons took off, on orders that were not cancelled
}

type BatchRow struct {
	CouponBatch
	Stats BatchStats `json:"stats"`
	// StoreNames names the stores in Scope (platform batches).
	StoreNames []string `json:"store_names,omitempty"`
}

type CouponBatchInput struct {
	Name        string  `json:"name"`
	NameEn      string  `json:"name_en"`
	Kind        string  `json:"kind"`
	Value       int64   `json:"value"`
	Threshold   int64   `json:"threshold"`
	ValidDays   int     `json:"valid_days"`
	TotalQuota  *int    `json:"total_quota"`
	PerCustomer *int    `json:"per_customer"`
	Budget      *int64  `json:"budget"`
	Currency    string  `json:"currency"`
	Source      string  `json:"source"`
	Scope       string  `json:"scope"`
	ScopeIDs    []int64 `json:"scope_branch_ids"`
	// CountryCode is where a platform batch works (required); Province keeps
	// it to one province, "" being the whole country.
	CountryCode string `json:"country_code"`
	Province    string `json:"province"`
	// BrandID is the brand a store batch gives coupons of (0 = the main
	// brand); set when it is created.
	BrandID int64 `json:"brand_id"`
	// OrderKinds are the orders the coupons are for (goods, service; none =
	// goods orders), docs/ORDER_KIND_DESIGN.md K3.
	OrderKinds []string `json:"order_kinds"`

	country string // filled from the stores in that country
}

// cleanKinds checks the orders a batch's coupons are for: goods orders when
// none is said; a coupon off the delivery fee is for goods or parcel orders
// (on a parcel order it is the fee for bringing the boxes, JY10).
func (in *CouponBatchInput) cleanKinds() error {
	on := map[string]bool{}
	for _, k := range in.OrderKinds {
		switch k {
		case KindGoods, KindService, KindParcel:
			on[k] = true
		default:
			return ErrValidation("order kinds are goods, service and parcel")
		}
	}
	if len(on) == 0 {
		on[KindGoods] = true
	}
	if in.Kind == CouponStoreDelivery && on[KindService] {
		return ErrValidation("a coupon off the delivery fee is for goods and parcel orders only")
	}
	in.OrderKinds = []string{}
	for _, k := range []string{KindGoods, KindService, KindParcel} {
		if on[k] {
			in.OrderKinds = append(in.OrderKinds, k)
		}
	}
	return nil
}

// storeKinds are the orders a coupon the store gives on its own (a top-up
// gift, a fan-group coupon) is for: every kind of order the store sells,
// without service orders for a coupon off the delivery fee (as cleanKinds).
// A store that sells none of them gives one for goods orders, as before
// (docs/PARCEL_DESIGN.md §21.3).
func storeKinds(b *Branch, kind string) []string {
	out := []string{}
	if b.SellsGoods() {
		out = append(out, KindGoods)
	}
	if b.SellsServices() && kind != CouponStoreDelivery {
		out = append(out, KindService)
	}
	if b.SellsParcel() {
		out = append(out, KindParcel)
	}
	if len(out) == 0 {
		out = append(out, KindGoods)
	}
	return out
}

func (in *CouponBatchInput) validate(platform bool) error {
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	if platform {
		in.Kind = CouponPlatformFree
	}
	if err := in.cleanKinds(); err != nil {
		return err
	}
	// 60 letters, as the page allows: counted in bytes, a name of 21
	// Chinese characters the page took was refused here (review 21f1e0c
	// B01-2)
	if utf8.RuneCountInString(in.Name) > 60 || utf8.RuneCountInString(in.NameEn) > 60 {
		return ErrValidation("the name is too long")
	}
	if in.ValidDays < 1 || in.ValidDays > 365 {
		return ErrValidation("the coupon must last 1 to 365 days")
	}
	if in.TotalQuota != nil && *in.TotalQuota < 1 || in.PerCustomer != nil && *in.PerCustomer < 1 {
		return ErrValidation("limits must be at least 1")
	}
	if in.Threshold < 0 || in.Value < 0 {
		return ErrValidation("amounts cannot be negative")
	}
	if platform {
		in.Kind, in.Threshold, in.TotalQuota, in.PerCustomer = CouponPlatformFree, 0, nil, nil
		if in.Value <= 0 {
			return ErrValidation("the amount off must be greater than 0")
		}
		if in.Name == "" {
			return ErrValidation("name is required")
		}
		if in.Source != "new_customer" && in.Source != "manual" {
			return ErrValidation("source must be new_customer or manual")
		}
		in.CountryCode, in.Province = strings.ToUpper(strings.TrimSpace(in.CountryCode)), strings.TrimSpace(in.Province)
		if len(in.CountryCode) != 2 {
			return ErrValidation("choose the country")
		}
		if in.Budget != nil && *in.Budget < in.Value {
			return ErrValidation("the budget must cover at least one coupon")
		}
		switch in.Scope {
		case "", "all":
			in.Scope, in.ScopeIDs = "all", []int64{}
		case "only", "except":
			if len(in.ScopeIDs) == 0 {
				return ErrValidation("choose the stores")
			}
		default:
			return ErrValidation("scope must be all, only or except")
		}
		return nil
	}
	in.Budget, in.Source, in.Scope, in.ScopeIDs = nil, "claim", "all", []int64{}
	if in.PerCustomer == nil {
		one := 1
		in.PerCustomer = &one
	}
	r := RepurchaseInput{Kind: in.Kind, Value: in.Value, Threshold: in.Threshold, ValidDays: 1}
	if err := r.validate(); err != nil {
		return err
	}
	// what the kind's rules made of the minimum is what is saved: a coupon
	// with no minimum spend has none (review 5b80f72 B01-5)
	in.Threshold = r.Threshold
	return nil
}

// batchStatsSQL counts a batch's coupons. A coupon joins only the discount
// line of the order it is used on now: an order that was cancelled keeps its
// line while the coupon went back and was used again (review 5b80f72 B01-4).
const batchStatsSQL = `SELECT b.id, count(c.id),
		count(c.id) FILTER (WHERE c.status='used'),
		count(c.id) FILTER (WHERE c.status='unused' AND c.expires_at > now()),
		COALESCE(sum(d.amount) FILTER (WHERE c.status='used'), 0)
	FROM coupon_batches b LEFT JOIN customer_coupons c ON c.batch_id = b.id
	LEFT JOIN order_discounts d ON d.coupon_id = c.id AND d.order_id = c.order_id AND c.status='used'
	WHERE b.id = ANY($1) GROUP BY b.id`

func listBatches(ctx context.Context, q Querier, where string, args ...any) ([]BatchRow, error) {
	rows, err := q.Query(ctx, `SELECT `+batchCols+` FROM coupon_batches WHERE `+where+` ORDER BY status='ended', id DESC`, args...)
	if err != nil {
		return nil, err
	}
	out := []BatchRow{}
	byID := map[int64]*BatchRow{}
	ids := []int64{}
	for rows.Next() {
		var r BatchRow
		if err := rows.Scan(r.scan()...); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
		ids = append(ids, r.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		byID[out[i].ID] = &out[i]
	}
	rows, err = q.Query(ctx, batchStatsSQL, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var s BatchStats
		if err := rows.Scan(&id, &s.Issued, &s.Used, &s.Open, &s.Spent); err != nil {
			return nil, err
		}
		byID[id].Stats = s
	}
	return out, rows.Err()
}

// ---- issuing ----

// issueCoupon gives one coupon of a batch to a customer. It takes the batch's
// quota and budget atomically and keeps to its per-customer limit (platform
// coupons: one each). It returns 0 when nothing may be given.
func issueCoupon(ctx context.Context, tx pgx.Tx, batchID, customerID int64) (int64, error) {
	return issueCouponAt(ctx, tx, batchID, customerID, nil, 0)
}

// issueCouponAt is issueCoupon claimed on the page of a store and brand: a
// head office coupon (issuer hq) is given there, lasts by that store's clock
// and keeps where it works as the head office says now: every store, or the
// stores it names and those of its groups (docs/CHAIN_DESIGN.md §10.2).
func issueCouponAt(ctx context.Context, tx pgx.Tx, batchID, customerID int64, at *Branch, atBrand int64) (int64, error) {
	// one customer at a time, so two quick taps do not both pass the limit
	if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
		return 0, err
	}
	// the batch is locked before its value is read: the coupon given and the
	// budget it takes are the same value, even when an admin edits the batch
	// meanwhile (codex review 979ad91 M4)
	var bt CouponBatch
	err := tx.QueryRow(ctx, `SELECT `+batchCols+` FROM coupon_batches WHERE id=$1 FOR UPDATE`, batchID).Scan(bt.scan()...)
	if isNoRows(err) {
		return 0, ErrNotFound
	} else if err != nil {
		return 0, err
	}
	if bt.Issuer == "hq" && at == nil {
		return 0, ErrValidation("a head office coupon is claimed at one of its stores")
	}
	limit := 1
	if bt.PerCustomer != nil {
		limit = *bt.PerCustomer
	}
	var had int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE batch_id=$1 AND customer_id=$2`,
		batchID, customerID).Scan(&had); err != nil {
		return 0, err
	}
	if had >= limit {
		return 0, nil
	}
	// the budget counts the coupons given at the value each was given at,
	// not today's value times how many were given
	given, err := batchGiven(ctx, tx, batchID)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `UPDATE coupon_batches SET issued_count = issued_count + 1 WHERE id=$1 AND status='active'
		AND (total_quota IS NULL OR issued_count < total_quota)
		AND (budget IS NULL OR $2 + value <= budget) RETURNING issued_count`, batchID, given).Scan(new(int))
	if isNoRows(err) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	now := time.Now()
	exp := now.Add(time.Duration(bt.ValidDays) * 24 * time.Hour)
	if bt.BranchID != nil {
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, *bt.BranchID))
		if err != nil {
			return 0, err
		}
		exp = expiryFor(now, b.location(), bt.ValidDays)
	}
	var id int64
	if bt.Issuer == "hq" {
		exp = expiryFor(now, at.location(), bt.ValidDays)
		stores := []int64{}
		if bt.Scope == "only" {
			if err := tx.QueryRow(ctx, `SELECT `+hqBatchStoresSQL+` FROM coupon_batches b WHERE b.id=$1`, bt.ID).Scan(&stores); err != nil {
				return 0, err
			}
		}
		err = tx.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, brand_id, currency, name,
			name_en, value, threshold, scope, scope_branch_ids, source, expires_at, merchant_id, hq_group_ids, main_brand,
			chain_brand_ids, hq_funded)
			VALUES ($1,$2,'hq',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19) RETURNING id`,
			bt.ID, customerID, bt.Kind, at.ID, atBrand, bt.Currency, bt.Name, bt.NameEn, bt.Value, bt.Threshold, bt.Scope, stores,
			bt.Source, exp, bt.MerchantID, bt.HQGroupIDs, bt.MainBrand, bt.ChainBrandIDs, bt.HQFunded).Scan(&id)
		return id, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO customer_coupons (batch_id, customer_id, issuer, kind, branch_id, currency, name,
		name_en, value, threshold, scope, scope_branch_ids, source, expires_at, country_code, country, province)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
		bt.ID, customerID, bt.Issuer, bt.Kind, bt.BranchID, bt.Currency, bt.Name, bt.NameEn, bt.Value, bt.Threshold,
		bt.Scope, bt.ScopeIDs, bt.Source, exp, bt.CountryCode, bt.Country, bt.Province).Scan(&id)
	return id, err
}

// batchGiven is what the coupons a batch gave out are worth, each at the
// value it was given at.
func batchGiven(ctx context.Context, q Querier, batchID int64) (int64, error) {
	var given int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(value), 0) FROM customer_coupons WHERE batch_id=$1`, batchID).Scan(&given)
	return given, err
}

// giftNewCustomer gives a customer who just signed up every running
// new-customer platform coupon of the country of their phone number.
func giftNewCustomer(ctx context.Context, tx pgx.Tx, customerID int64) error {
	var phone string
	if err := tx.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&phone); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id, value, currency, country_code, country, province, scope, cardinality(scope_branch_ids) FROM coupon_batches
		WHERE issuer='platform' AND source='new_customer' AND status='active' ORDER BY id`)
	if err != nil {
		return err
	}
	type b struct {
		id, value         int64
		cur               string
		country, province string
		scope             string
		stores            int
	}
	var list []b
	for rows.Next() {
		var x b
		var cc string
		if err := rows.Scan(&x.id, &x.value, &x.cur, &cc, &x.country, &x.province, &x.scope, &x.stores); err != nil {
			rows.Close()
			return err
		}
		if phoneIn(phone, cc) {
			list = append(list, x)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range list {
		id, err := issueCoupon(ctx, tx, x.id, customerID)
		if err != nil {
			return err
		}
		if id != 0 {
			// where it works, not "any store" (review 21f1e0c B01-9)
			zh, en := platformWhere(x.country, x.province, x.scope, x.stores)
			args := map[string]string{"value": strconv.FormatInt(x.value, 10), "currency": x.cur}
			// the same for a page that says it in its reader's language
			// (messageText): its own words said "any store" of every one
			// (review d70f746 B01…-3)
			if where := strings.TrimSpace(x.country + " " + x.province); where != "" {
				args["where"], args["stores"] = where, "area"
				if x.stores > 0 {
					args["stores"] = x.scope
				}
			}
			if err := tell(ctx, tx, customerID, Message{Kind: "wallet", Title: "新人礼：" + fmtMoney(x.value, x.cur) + "无门槛券已放入你的账户",
				TitleEn: "Welcome gift: " + fmtMoney(x.value, x.cur) + " off your first orders",
				Body:    zh + "，下单时自动使用", BodyEn: en + "; it applies by itself at checkout", Link: "/me/coupons",
				Key: "welcome_gift", Args: args}); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- the store's claimable coupons ----

// ListStoreBatches lists the store's claimable batches, and its group
// coupons (source group: the joining gift, group-only coupons and rushes,
// docs/CUSTOMER_GROUP_DESIGN.md §10.2), which may be paused or ended here
// but are set in the groups; and its gift to new followers (source follow,
// docs/FOLLOW_DESIGN.md GS77), set with its followers.
func (a *App) ListStoreBatches(ctx context.Context, branchID int64) ([]BatchRow, error) {
	return listBatches(ctx, a.DB, `branch_id=$1 AND source IN ('claim', 'group', 'follow')`, branchID)
}

// StoreBatchBrand is the brand a store's claimable batch (or group coupon, or gift to new followers)
// belongs to (0 = the main brand, for batches from before brands).
func (a *App) StoreBatchBrand(ctx context.Context, branchID, id int64) (int64, error) {
	var brand *int64
	err := a.DB.QueryRow(ctx, `SELECT brand_id FROM coupon_batches WHERE id=$1 AND branch_id=$2 AND source IN ('claim', 'group', 'follow')`,
		id, branchID).Scan(&brand)
	if isNoRows(err) {
		return 0, storeHQBatch(ctx, a.DB, branchID, id)
	}
	if brand == nil {
		return 0, err
	}
	return *brand, err
}

func (a *App) SaveStoreBatch(ctx context.Context, branchID, id int64, in CouponBatchInput, actor Actor) (int64, error) {
	if err := in.validate(false); err != nil {
		return 0, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return 0, err
	}
	brand, err := loadBrand(ctx, a.DB, branchID, in.BrandID)
	if err == ErrNotFound {
		return 0, Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
	} else if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, kind, source, name, name_en, currency,
				value, threshold, valid_days, total_quota, per_customer, brand_id, order_kinds)
				VALUES ('store',$1,$2,'claim',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
				RETURNING id`, branchID, in.Kind, in.Name, in.NameEn, b.Currency, in.Value, in.Threshold, in.ValidDays,
				in.TotalQuota, in.PerCustomer, brand.ID, in.OrderKinds).Scan(&id); err != nil {
				return err
			}
		} else {
			var status string
			var issued int
			err := tx.QueryRow(ctx, `SELECT status, issued_count FROM coupon_batches WHERE id=$1 AND branch_id=$2
				AND source='claim' FOR UPDATE`, id, branchID).Scan(&status, &issued)
			if isNoRows(err) {
				return storeHQBatch(ctx, tx, branchID, id)
			} else if err != nil {
				return err
			}
			if status == "ended" {
				return ErrInvalidState("an ended batch cannot be edited")
			}
			if in.TotalQuota != nil && *in.TotalQuota < issued {
				return ErrValidation("the number cannot be lower than what was already given out")
			}
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET kind=$2, name=$3, name_en=$4, value=$5, threshold=$6,
				valid_days=$7, total_quota=$8, per_customer=$9, order_kinds=$10, updated_at=now() WHERE id=$1`, id, in.Kind, in.Name,
				in.NameEn, in.Value, in.Threshold, in.ValidDays, in.TotalQuota, in.PerCustomer, in.OrderKinds); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "coupon.batch_saved", map[string]any{"batch_id": id, "input": in}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return id, err
}

// setBatchStatus pauses, resumes or ends a batch. Coupons already given stay usable.
func setBatchStatus(ctx context.Context, tx pgx.Tx, where string, id int64, to string, args ...any) (string, error) {
	var from string
	err := tx.QueryRow(ctx, `SELECT status FROM coupon_batches WHERE id=$1 AND `+where+` FOR UPDATE`,
		append([]any{id}, args...)...).Scan(&from)
	if isNoRows(err) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	switch {
	case from == to:
		return from, nil
	case to != "active" && to != "paused" && to != "ended":
		return "", ErrValidation("status must be active, paused or ended")
	case from == "ended":
		return "", ErrInvalidState("an ended batch cannot be changed")
	}
	_, err = tx.Exec(ctx, `UPDATE coupon_batches SET status=$2, updated_at=now() WHERE id=$1`, id, to)
	return from, err
}

func (a *App) SetStoreBatchStatus(ctx context.Context, branchID, id int64, to string, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		from, err := setBatchStatus(ctx, tx, `branch_id=$2 AND source IN ('claim', 'group', 'follow')`, id, to, branchID)
		if err == ErrNotFound {
			return storeHQBatch(ctx, tx, branchID, id)
		}
		if err != nil || from == to {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "coupon.batch_"+to, map[string]any{"batch_id": id, "from": from}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// ClaimableCoupon is a batch on the store page, with whether this customer
// may still claim one.
type ClaimableCoupon struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	// NameTr is the name in the customer's language, when it differs.
	NameTr    string `json:"name_tr,omitempty"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	ValidDays int    `json:"valid_days"`
	// Claimed says the customer reached their limit; Gone that none are left.
	Claimed bool `json:"claimed"`
	Gone    bool `json:"gone"`
	// Chain: a head office coupon, and where it works (docs/CHAIN_DESIGN.md §10.2).
	Chain *CouponChain `json:"chain,omitempty"`
}

// StoreCoupons lists what a store's page offers to claim: the brand's own
// and the head office's for this store and brand. customerID 0 is someone
// not logged in.
func (a *App) StoreCoupons(ctx context.Context, slug string, customerID int64) ([]ClaimableCoupon, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	out := []ClaimableCoupon{}
	var hq []CustomerCoupon // the head office's, to say where they work
	err = rowsEach(ctx, a.DB, `SELECT b.id, b.kind, b.name, b.name_en, b.value, b.threshold, b.valid_days,
			(SELECT count(*) FROM customer_coupons c WHERE c.batch_id = b.id AND c.customer_id = $2) >= COALESCE(b.per_customer, 1),
			b.total_quota IS NOT NULL AND b.issued_count >= b.total_quota,
			b.issuer, b.merchant_id, b.scope, CASE WHEN b.issuer = 'hq' AND b.scope = 'only' THEN `+hqBatchStoresSQL+` ELSE '{}' END,
			b.hq_group_ids, b.main_brand, b.chain_brand_ids
		FROM coupon_batches b WHERE ((b.issuer = 'store' AND b.branch_id=$1 AND b.brand_id=$3) OR `+hqBatchFor("$1", "$4", "$5::bigint")+`)
			AND b.source='claim' AND b.status='active'
		ORDER BY b.value DESC, b.id`, []any{b.ID, customerID, br.ID, br.IsMain, br.ChainBrandID}, func(r pgx.Rows) error {
		var c ClaimableCoupon
		var h CustomerCoupon
		if err := r.Scan(&c.ID, &c.Kind, &c.Name, &c.NameEn, &c.Value, &c.Threshold, &c.ValidDays, &c.Claimed, &c.Gone,
			&h.Issuer, &h.merchantID, &h.scope, &h.scopeBranchIDs, &h.hqGroupIDs, &h.mainBrand, &h.chainBrandIDs); err != nil {
			return err
		}
		h.ID = c.ID
		if h.Issuer == "hq" {
			hq = append(hq, h)
		}
		out = append(out, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := fillChains(ctx, a.DB, hq); err != nil {
		return nil, err
	}
	for _, h := range hq {
		for i := range out {
			if out[i].ID == h.ID {
				out[i].Chain = h.Chain
			}
		}
	}
	return out, nil
}

// ClaimCoupon gives the customer one coupon of a batch the store's page
// offers: the brand's own, or the head office's for this store and brand,
// given here (issueCouponAt).
func (a *App) ClaimCoupon(ctx context.Context, slug string, batchID, customerID int64) (*CustomerCoupon, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coupon_batches b WHERE b.id=$1 AND b.source='claim'
			AND ((b.issuer = 'store' AND b.branch_id=$2 AND b.brand_id=$3) OR `+hqBatchFor("$2", "$4", "$5::bigint")+`))`,
			batchID, b.ID, br.ID, br.IsMain, br.ChainBrandID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		id, err = issueCouponAt(ctx, tx, batchID, customerID, b, br.ID)
		if err != nil {
			return err
		}
		if id == 0 {
			return Err(http.StatusConflict, "COUPON_UNAVAILABLE", "this coupon is no longer available to you")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	cs, err := queryCoupons(ctx, a.DB, `c.id=$1`, id)
	if err != nil || len(cs) == 0 {
		return nil, err
	}
	return &cs[0], nil
}

// ---- platform coupons ----

func (a *App) ListPlatformBatches(ctx context.Context) ([]BatchRow, error) {
	list, err := listBatches(ctx, a.DB, `issuer='platform'`)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if len(list[i].ScopeIDs) == 0 {
			continue
		}
		rows, err := a.DB.Query(ctx, `SELECT name FROM branches WHERE id = ANY($1) ORDER BY id`, list[i].ScopeIDs)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return nil, err
			}
			list[i].StoreNames = append(list[i].StoreNames, n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// platformWhere says where a platform coupon works, for a message's second
// line: the country, the province when it has one, and that it is some
// stores only when it names them. A platform coupon is one country's at
// most: "any store on the platform" was said of one that works at two
// stores of one province (review 21f1e0c B01-9). One that leaves some stores
// out (scope except) names those, and works at all the others (review
// d70f746 B01…-7: it said "some stores only").
func platformWhere(country, province, scope string, stores int) (zh, en string) {
	where := strings.TrimSpace(country + " " + province)
	switch {
	case scope == "except" && stores > 0 && where != "":
		return "限" + where + "店铺使用，少数几家除外", "Stores in " + where + ", a few excepted"
	case scope == "except" && stores > 0:
		return "全平台通用，少数几家除外", "Any store on the platform, a few excepted"
	case stores > 0 && where != "":
		return "限" + where + "的指定店铺使用", "Some stores in " + where + " only"
	case stores > 0:
		return "限指定店铺使用", "Some stores only"
	case where != "":
		return "限" + where + "店铺使用", "Stores in " + where
	}
	return "全平台通用", "Any store on the platform"
}

func (a *App) SavePlatformBatch(ctx context.Context, actor AdminActor, id int64, in CouponBatchInput) (int64, error) {
	if err := in.validate(true); err != nil {
		return 0, err
	}
	// the money of the country is the money of its stores
	err := a.DB.QueryRow(ctx, `SELECT currency, max(country) FROM branches WHERE deleted_at IS NULL AND country_code=$1
		GROUP BY currency ORDER BY count(*) DESC LIMIT 1`, in.CountryCode).Scan(&in.Currency, &in.country)
	if isNoRows(err) {
		return 0, ErrValidation("there is no store in that country yet")
	} else if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, name_en, currency, value,
				valid_days, budget, scope, scope_branch_ids, country_code, country, province, order_kinds)
				VALUES ('platform','platform_free',$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
				RETURNING id`, in.Source, in.Name, in.NameEn, in.Currency, in.Value, in.ValidDays, in.Budget, in.Scope,
				in.ScopeIDs, in.CountryCode, in.country, in.Province, in.OrderKinds).Scan(&id); err != nil {
				return err
			}
		} else {
			var status, source string
			err := tx.QueryRow(ctx, `SELECT status, source FROM coupon_batches WHERE id=$1 AND issuer='platform'
				FOR UPDATE`, id).Scan(&status, &source)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			// a level coupon's batch follows the levels' rules (DJ35)
			if slices.Contains(levelCouponSources, source) {
				return errLevelBatch
			}
			if status == "ended" {
				return ErrInvalidState("an ended batch cannot be edited")
			}
			// what was given out keeps its value: a new value only counts for the coupons still to come
			given, err := batchGiven(ctx, tx, id)
			if err != nil {
				return err
			}
			if in.Budget != nil && *in.Budget < given {
				return ErrValidation("the budget cannot be lower than what was already given out")
			}
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET source=$2, name=$3, name_en=$4, currency=$5, value=$6,
				valid_days=$7, budget=$8, scope=$9, scope_branch_ids=$10, country_code=$11, country=$12, province=$13,
				order_kinds=$14, updated_at=now() WHERE id=$1`, id, in.Source, in.Name, in.NameEn, in.Currency, in.Value, in.ValidDays,
				in.Budget, in.Scope, in.ScopeIDs, in.CountryCode, in.country, in.Province, in.OrderKinds); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "coupon.platform_saved", "coupon_batch", id, in)
	})
	return id, err
}

func (a *App) SetPlatformBatchStatus(ctx context.Context, actor AdminActor, id int64, to string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// a level coupon's batch runs or pauses with its country's switch
		// in the levels' rules (DJ35)
		var level bool
		if err := tx.QueryRow(ctx, `SELECT `+levelCouponSQL+` FROM coupon_batches WHERE id=$1 AND issuer='platform'`, id).Scan(&level); err != nil && !isNoRows(err) {
			return err
		}
		if level {
			return errLevelBatch
		}
		from, err := setBatchStatus(ctx, tx, `issuer='platform'`, id, to)
		if err != nil || from == to {
			return err
		}
		return adminAudit(ctx, tx, actor, "coupon.platform_"+to, "coupon_batch", id, map[string]any{"from": from})
	})
}

type IssueInput struct {
	// All gives one to every customer; otherwise Phones lists who gets one.
	All    bool     `json:"all"`
	Phones []string `json:"phones"`
	// customers: the customer the platform's support gives one to
	// (GivePlatformCoupon); not part of the page's request
	customers []int64
}

type IssueResult struct {
	Given    int      `json:"given"`
	Skipped  int      `json:"skipped"` // already had one, or the budget ran out
	NotFound []string `json:"not_found"`
	// Bad are the lines that are not a phone number (docs/PHONE_CHECK_DESIGN.md
	// §10): the others are given out all the same
	Bad []IssueBadLine `json:"bad"`
}

// IssueBadLine is a line of the list that is not a number: its place (from
// 1), as written, and why (TOO_SHORT …, with need for how many digits).
type IssueBadLine struct {
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Code    string `json:"code"`
	Need    int    `json:"need,omitempty"`
	Country string `json:"country,omitempty"`
}

// IssuePlatform hands out a manual platform batch.
func (a *App) IssuePlatform(ctx context.Context, actor AdminActor, id int64, in IssueInput) (*IssueResult, error) {
	res := &IssueResult{NotFound: []string{}, Bad: []IssueBadLine{}}
	if !in.All && len(in.Phones) == 0 && len(in.customers) == 0 {
		return nil, ErrValidation("give a list of phone numbers, or choose everyone")
	}
	if len(in.Phones) > 5000 {
		return nil, ErrValidation("at most 5000 numbers at a time")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var source, status, name, cc, where string
		var value int64
		var cur string
		err := tx.QueryRow(ctx, `SELECT source, status, name, value, currency, country_code, country || CASE WHEN province <> ''
			THEN ' ' || province ELSE '' END FROM coupon_batches WHERE id=$1 AND issuer='platform'`, id).
			Scan(&source, &status, &name, &value, &cur, &cc, &where)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "active" {
			return ErrInvalidState("start the batch before giving it out")
		}
		// only a manual batch is handed out: a new customer's, a referral's
		// keep their budget for those they are for (review 5b80f72 B01-9)
		if source != "manual" {
			return ErrValidation("only a manual batch is given out by hand")
		}
		var ids []int64
		if in.All {
			// everyone with a phone number of the batch's country
			dial, ok := dialCodes[cc]
			if !ok {
				return ErrValidation("the batch has no country")
			}
			rows, err := tx.Query(ctx, `SELECT id FROM customers WHERE phone LIKE $1 ORDER BY id`, "+"+dial+"%")
			if err != nil {
				return err
			}
			for rows.Next() {
				var x int64
				if err := rows.Scan(&x); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, x)
			}
			rows.Close()
			// a read cut short is not "everyone": given to those read so far
			// and called done, the rest never had theirs and nobody knew
			// (review 21f1e0c B01-5)
			if err := rows.Err(); err != nil {
				return err
			}
		} else if len(in.customers) > 0 {
			for _, cid := range in.customers {
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id=$1)`, cid).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					res.NotFound = append(res.NotFound, strconv.FormatInt(cid, 10))
					continue
				}
				ids = append(ids, cid)
			}
		} else {
			// each line read as a number of the batch's country when written
			// without its code; a line that is not one is said, the others go
			seen := map[string]bool{}
			for i, raw := range in.Phones {
				raw = strings.TrimSpace(raw)
				if raw == "" {
					continue
				}
				r := phone.Check(raw, cc, phone.Contact)
				if r.Error != "" {
					res.Bad = append(res.Bad, IssueBadLine{Line: i + 1, Text: raw, Code: "PHONE_" + r.Error, Need: r.Need, Country: r.Country})
					continue
				}
				if seen[r.E164] {
					continue
				}
				seen[r.E164] = true
				var x int64
				err := tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, r.E164).Scan(&x)
				if isNoRows(err) {
					res.NotFound = append(res.NotFound, raw)
					continue
				} else if err != nil {
					return err
				}
				ids = append(ids, x)
			}
		}
		for _, cid := range ids {
			cp, err := issueCoupon(ctx, tx, id, cid)
			if err != nil {
				return err
			}
			if cp == 0 {
				res.Skipped++
				continue
			}
			res.Given++
			if err := tell(ctx, tx, cid, Message{Kind: "wallet", Title: "平台送你一张" + fmtMoney(value, cur) + "无门槛券",
				TitleEn: "A " + fmtMoney(value, cur) + " coupon from us", Body: name + " · 限" + where + "店铺使用", BodyEn: name + " · stores in " + where,
				Link: "/me/coupons", Key: "platform_coupon", Args: map[string]string{"value": strconv.FormatInt(value, 10), "currency": cur}}); err != nil {
				return err
			}
		}
		meta := map[string]any{"all": in.All, "given": res.Given, "skipped": res.Skipped}
		if len(in.customers) > 0 {
			meta["support"], meta["customers"] = true, in.customers // given from the platform's support (a card)
		}
		return adminAudit(ctx, tx, actor, "coupon.platform_issued", "coupon_batch", id, meta)
	})
	return res, err
}

// PlatformCouponSummary is the top of the platform coupon page, one row per
// currency, since amounts of different money do not add up.
type PlatformCouponSummary struct {
	Currency    string `json:"currency"`
	MonthSpent  int64  `json:"month_spent"` // platform coupons on completed orders this month
	MonthOrders int    `json:"month_orders"`
	OpenCount   int    `json:"open_count"` // given, not yet used nor expired
	OpenValue   int64  `json:"open_value"`
}

func (a *App) PlatformCouponSummary(ctx context.Context) ([]PlatformCouponSummary, error) {
	rows, err := a.DB.Query(ctx, `WITH spent AS (
			SELECT o.currency, sum(o.platform_subsidy) AS amt, count(*) AS n FROM orders o
			WHERE o.platform_subsidy > 0 AND o.order_type <> 'platform' AND `+orderDoneSQL+`
				AND o.completed_at >= date_trunc('month', now()) GROUP BY o.currency),
		open AS (
			SELECT currency, count(*) AS n, sum(value) AS amt FROM customer_coupons
			WHERE issuer='platform' AND status='unused' AND expires_at > now() GROUP BY currency)
		SELECT COALESCE(s.currency, o.currency), COALESCE(s.amt, 0), COALESCE(s.n, 0), COALESCE(o.n, 0), COALESCE(o.amt, 0)
		FROM spent s FULL JOIN open o ON o.currency = s.currency ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlatformCouponSummary{}
	for rows.Next() {
		var x PlatformCouponSummary
		if err := rows.Scan(&x.Currency, &x.MonthSpent, &x.MonthOrders, &x.OpenCount, &x.OpenValue); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// CouponCountry is a country with stores, for choosing where a platform
// batch works.
type CouponCountry struct {
	CountryCode string   `json:"country_code"`
	Country     string   `json:"country"`
	Currency    string   `json:"currency"`
	Stores      int      `json:"stores"`
	Provinces   []string `json:"provinces"`
}

func (a *App) CouponCountries(ctx context.Context) ([]CouponCountry, error) {
	rows, err := a.DB.Query(ctx, `SELECT country_code, max(country), mode() WITHIN GROUP (ORDER BY currency), count(*),
			COALESCE(array_agg(DISTINCT province ORDER BY province) FILTER (WHERE province <> ''), '{}')
		FROM branches WHERE deleted_at IS NULL AND country_code <> ''
		GROUP BY country_code ORDER BY count(*) DESC, country_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CouponCountry{}
	for rows.Next() {
		var c CouponCountry
		if err := rows.Scan(&c.CountryCode, &c.Country, &c.Currency, &c.Stores, &c.Provinces); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
