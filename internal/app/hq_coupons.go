package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

// The head office's coupons (连锁券, docs/CHAIN_DESIGN.md §10.2, §24.16,
// rule LS3 of docs/PRICING_CHECK.md §2.2h).
//
// The head office makes coupons to claim, as a store does (the same kinds,
// amounts, days, quota and limit per customer), and says where they work:
// every store, or some groups and stores; each store's main brand and/or
// the outlets of some head office brands; and who pays (LS4, the head
// office by default). A customer claims one on the page of any store and
// brand it is for (issueCouponAt): the coupon is given there, lasts by that
// store's clock and keeps where it works as it was then (every store of the
// merchant of its currency, or the stores it was for then). It is used at
// any of them like the store's own coupon: one of each kind, after the
// promotion, the store's discount on the order (funded_by 'store', D3),
// order_discounts.hq_funded saying the head office pays. The quota and the
// limit per customer are the batch's, over every store. A store sees the
// head office's coupons on its coupon page and cannot change them
// (errHQCoupon).

var errHQCoupon = Err(http.StatusForbidden, "HQ_COUPON", "this coupon is the head office's: change it at the head office")

// hqBatchStoresSQL is the stores a head office batch (alias b) of scope only
// is for now: those it names and those of its groups, of its currency.
const hqBatchStoresSQL = `ARRAY(SELECT hb.id FROM branches hb WHERE hb.merchant_id = b.merchant_id AND hb.deleted_at IS NULL
	AND hb.currency = b.currency AND (hb.id = ANY(b.scope_branch_ids) OR EXISTS (SELECT 1 FROM store_group_members gm
		WHERE gm.branch_id = hb.id AND gm.group_id = ANY(b.hq_group_ids))) ORDER BY hb.id)`

// hqBatchAt is the condition that a head office batch (alias b) is for the
// store whose id is branch, now (any of its brands).
func hqBatchAt(branch string) string {
	return `(b.issuer = 'hq' AND EXISTS (SELECT 1 FROM branches hb WHERE hb.id = ` + branch + ` AND hb.merchant_id = b.merchant_id
		AND hb.currency = b.currency AND hb.deleted_at IS NULL AND (b.scope = 'all' OR hb.id = ANY(b.scope_branch_ids)
			OR EXISTS (SELECT 1 FROM store_group_members gm WHERE gm.branch_id = hb.id AND gm.group_id = ANY(b.hq_group_ids)))))`
}

// hqBatchFor is hqBatchAt for the brand whose is_main and chain_brand_id
// are isMain and chainBrand.
func hqBatchFor(branch, isMain, chainBrand string) string {
	return `(` + hqBatchAt(branch) + ` AND ((b.main_brand AND ` + isMain + `) OR COALESCE(` + chainBrand +
		` = ANY(b.chain_brand_ids), false)))`
}

// hqCouponAt is the condition that a head office coupon (alias c) works at
// the store whose id is branch, as CustomerCoupon.worksAt says (LS3).
func hqCouponAt(c, branch string) string {
	return `EXISTS (SELECT 1 FROM branches hb WHERE hb.id = ` + branch + ` AND hb.merchant_id = ` + c + `.merchant_id
		AND hb.currency = ` + c + `.currency AND (` + c + `.scope = 'all' OR hb.id = ANY(` + c + `.scope_branch_ids)))`
}

// storeHQBatch is what a store gets for a batch id that is not its own:
// errHQCoupon for its head office's, else ErrNotFound.
func storeHQBatch(ctx context.Context, q Querier, branchID, id int64) error {
	var hq bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coupon_batches cb JOIN branches b ON b.merchant_id = cb.merchant_id
		WHERE cb.id=$1 AND cb.issuer='hq' AND b.id=$2)`, id, branchID).Scan(&hq); err != nil {
		return err
	}
	if hq {
		return errHQCoupon
	}
	return ErrNotFound
}

// HQCouponInput is a head office coupon to claim as the head office writes it.
type HQCouponInput struct {
	Name        string   `json:"name"`
	NameEn      string   `json:"name_en"`
	Kind        string   `json:"kind"`
	Value       int64    `json:"value"`
	Threshold   int64    `json:"threshold"`
	ValidDays   int      `json:"valid_days"`
	TotalQuota  *int     `json:"total_quota"`
	PerCustomer *int     `json:"per_customer"`
	OrderKinds  []string `json:"order_kinds"`
	// Currency: its amounts, and the stores it works at (the head office's
	// when empty).
	Currency string `json:"currency"`
	// Stores: every store, or some groups and stores.
	Stores HQItemScope `json:"stores"`
	// MainBrand: each store's main brand; ChainBrandIDs: the outlets of
	// these head office brands.
	MainBrand     bool    `json:"main_brand"`
	ChainBrandIDs []int64 `json:"chain_brand_ids"`
	// HQFunded: the head office pays for it (LS4); false, the store it is used at.
	HQFunded bool `json:"hq_funded"`
}

// clean checks a head office coupon as written, as a store's coupon to claim.
func (in *HQCouponInput) clean() error {
	b := CouponBatchInput{Name: in.Name, NameEn: in.NameEn, Kind: in.Kind, Value: in.Value, Threshold: in.Threshold,
		ValidDays: in.ValidDays, TotalQuota: in.TotalQuota, PerCustomer: in.PerCustomer, OrderKinds: in.OrderKinds}
	if err := b.validate(false); err != nil {
		return err
	}
	if slices.Contains(b.OrderKinds, KindParcel) {
		return ErrValidation("the head office's coupons are for goods and service orders")
	}
	in.Name, in.NameEn, in.Threshold, in.PerCustomer, in.OrderKinds = b.Name, b.NameEn, b.Threshold, b.PerCustomer, b.OrderKinds
	if in.Kind == CouponStoreFree {
		in.Threshold = 0
	}
	if in.Stores.Groups == nil {
		in.Stores.Groups = []int64{}
	}
	if in.Stores.Stores == nil {
		in.Stores.Stores = []int64{}
	}
	in.Stores.Groups, in.Stores.Stores = uniqueIDs(in.Stores.Groups), uniqueIDs(in.Stores.Stores)
	if in.Stores.All {
		in.Stores.Groups, in.Stores.Stores = []int64{}, []int64{}
	} else if len(in.Stores.Groups) == 0 && len(in.Stores.Stores) == 0 {
		return ErrValidation("pick the stores the coupon is for")
	}
	in.ChainBrandIDs = uniqueIDs(in.ChainBrandIDs)
	if !in.MainBrand && len(in.ChainBrandIDs) == 0 {
		return ErrValidation("pick the brands the coupon is for")
	}
	return nil
}

// HQCouponStore is how a head office coupon went at one store: claimed on
// its page, used on its orders and what those took off.
type HQCouponStore struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Claimed  int    `json:"claimed"`
	Used     int    `json:"used"`
	Spent    int64  `json:"spent"`
}

// HQCoupon is a head office coupon batch, store by store.
type HQCoupon struct {
	BatchRow
	// Stores: where it is for, as written.
	Stores  HQItemScope     `json:"stores"`
	ByStore []HQCouponStore `json:"by_store"`
}

// HQCoupons is the head office's coupons page (效果图 11).
type HQCoupons struct {
	Coupons  []HQCoupon     `json:"coupons"`
	Stores   []HQPromoStore `json:"stores"`
	Groups   []HQPromoGroup `json:"groups"`
	Brands   []HQPromoBrand `json:"brands"`
	Currency string         `json:"currency"`
}

// HQCouponsOf is the head office's coupons page. Each coupon's stores are
// those of the scope (an area manager sees their own).
func (a *App) HQCouponsOf(ctx context.Context, s *HQScope) (*HQCoupons, error) {
	if !s.Can(PermHQPromos) {
		return nil, errHQForbidden
	}
	out := &HQCoupons{Coupons: []HQCoupon{}}
	var err error
	if out.Stores, out.Groups, out.Brands, err = hqPickers(ctx, a.DB, s); err != nil {
		return nil, err
	}
	if out.Currency, err = hqCurrency(ctx, a.DB, s.MerchantID); err != nil {
		return nil, err
	}
	rows, err := listBatches(ctx, a.DB, `issuer='hq' AND merchant_id=$1`, s.MerchantID)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, x := range out.Stores {
		names[x.ID] = x.Name
	}
	idx := map[int64]int{}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		c := HQCoupon{BatchRow: r, ByStore: []HQCouponStore{},
			Stores: HQItemScope{All: r.Scope == "all", Groups: r.HQGroupIDs, Stores: r.ScopeIDs}}
		idx[r.ID], ids[i] = i, r.ID
		out.Coupons = append(out.Coupons, c)
	}
	err = rowsEach(ctx, a.DB, `SELECT x.batch_id, x.branch_id, sum(x.claimed)::int, sum(x.used)::int, sum(x.spent)::bigint FROM (
			SELECT c.batch_id, c.branch_id, 1 AS claimed, 0 AS used, 0 AS spent FROM customer_coupons c WHERE c.batch_id = ANY($1)
			UNION ALL
			SELECT c.batch_id, o.branch_id, 0, 1, COALESCE((SELECT sum(d.amount) FROM order_discounts d WHERE d.coupon_id = c.id), 0)
			FROM customer_coupons c JOIN orders o ON o.id = c.order_id WHERE c.batch_id = ANY($1) AND c.status = 'used'
		) x WHERE x.branch_id = ANY($2) GROUP BY x.batch_id, x.branch_id ORDER BY x.batch_id, x.branch_id`, []any{ids, s.Branches},
		func(r pgx.Rows) error {
			var bid int64
			var x HQCouponStore
			if err := r.Scan(&bid, &x.BranchID, &x.Claimed, &x.Used, &x.Spent); err != nil {
				return err
			}
			x.Name = names[x.BranchID]
			c := &out.Coupons[idx[bid]]
			c.ByStore = append(c.ByStore, x)
			return nil
		})
	return out, err
}

// HQSaveCoupon creates (id 0, running at once) or changes a head office
// coupon. Coupons already claimed keep their amounts, days, stores and who
// pays.
func (a *App) HQSaveCoupon(ctx context.Context, s *HQScope, by *User, id int64, in HQCouponInput) (int64, error) {
	if s.ReadOnly || !s.Can(PermHQPromos) {
		return 0, errHQForbidden
	}
	if err := in.clean(); err != nil {
		return 0, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if in.Currency == "" {
			cur, err := hqCurrency(ctx, tx, s.MerchantID)
			if err != nil {
				return err
			}
			in.Currency = cur
		}
		if err := checkHQTargets(ctx, tx, s.MerchantID, in.Currency, in.Stores, in.ChainBrandIDs); err != nil {
			return err
		}
		scope := "only"
		if in.Stores.All {
			scope = "all"
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, merchant_id, kind, source, name, name_en, currency, value,
					threshold, valid_days, total_quota, per_customer, order_kinds, scope, scope_branch_ids, hq_group_ids, main_brand,
					chain_brand_ids, hq_funded)
				VALUES ('hq',$1,$2,'claim',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
				s.MerchantID, in.Kind, in.Name, in.NameEn, in.Currency, in.Value, in.Threshold, in.ValidDays, in.TotalQuota,
				in.PerCustomer, in.OrderKinds, scope, in.Stores.Stores, in.Stores.Groups, in.MainBrand, in.ChainBrandIDs,
				in.HQFunded).Scan(&id); err != nil {
				return err
			}
		} else {
			var status, cur string
			var issued int
			err := tx.QueryRow(ctx, `SELECT status, currency, issued_count FROM coupon_batches WHERE id=$1 AND issuer='hq'
				AND merchant_id=$2 FOR UPDATE`, id, s.MerchantID).Scan(&status, &cur, &issued)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			switch {
			case status == "ended":
				return ErrInvalidState("an ended batch cannot be edited")
			case cur != in.Currency:
				return ErrValidation("a coupon keeps its currency; create a new one")
			case in.TotalQuota != nil && *in.TotalQuota < issued:
				return ErrValidation("the number cannot be lower than what was already given out")
			}
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET kind=$3, name=$4, name_en=$5, value=$6, threshold=$7,
					valid_days=$8, total_quota=$9, per_customer=$10, order_kinds=$11, scope=$12, scope_branch_ids=$13,
					hq_group_ids=$14, main_brand=$15, chain_brand_ids=$16, hq_funded=$17, updated_at=now()
				WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID, in.Kind, in.Name, in.NameEn, in.Value, in.Threshold,
				in.ValidDays, in.TotalQuota, in.PerCustomer, in.OrderKinds, scope, in.Stores.Stores, in.Stores.Groups,
				in.MainBrand, in.ChainBrandIDs, in.HQFunded); err != nil {
				return err
			}
		}
		if err := hqCouponsChanged(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "coupons.save", map[string]any{"id": id, "name": in.Name, "kind": in.Kind,
			"threshold": in.Threshold, "value": in.Value, "hq_funded": in.HQFunded})
	})
	return id, err
}

// HQSetCouponStatus pauses, resumes or ends a head office coupon at every
// store. Coupons already claimed stay usable.
func (a *App) HQSetCouponStatus(ctx context.Context, s *HQScope, by *User, id int64, to string) error {
	if s.ReadOnly || !s.Can(PermHQPromos) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		from, err := setBatchStatus(ctx, tx, `issuer='hq' AND merchant_id=$2`, id, to, s.MerchantID)
		if err != nil || from == to {
			return err
		}
		if err := hqCouponsChanged(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "coupons."+to, map[string]any{"id": id, "from": from})
	})
}

// hqCouponsChanged tells the merchant's stores' pages their coupons to
// claim changed.
func hqCouponsChanged(ctx context.Context, tx pgx.Tx, merchantID int64) error {
	var ids []int64
	if err := rowsEach(ctx, tx, `SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id`, []any{merchantID},
		func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
			return nil
		}); err != nil {
		return err
	}
	for _, id := range ids {
		if err := branchChanged(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// HQStoreCoupon is a head office coupon as a store sees it (read only): how
// it went at this store.
type HQStoreCoupon struct {
	CouponBatch
	Here HQCouponStore `json:"here"`
}

// StoreHQCoupons lists the head office's coupons that are for the store now
// (any of its brands), not ended, with how they went here.
func (a *App) StoreHQCoupons(ctx context.Context, branchID int64) ([]HQStoreCoupon, error) {
	out := []HQStoreCoupon{}
	err := rowsEach(ctx, a.DB, `SELECT `+batchCols+`,
			(SELECT count(*) FROM customer_coupons c WHERE c.batch_id = b.id AND c.branch_id = $1),
			(SELECT count(*) FROM customer_coupons c JOIN orders o ON o.id = c.order_id WHERE c.batch_id = b.id AND c.status = 'used'
				AND o.branch_id = $1),
			(SELECT COALESCE(sum(d.amount), 0) FROM customer_coupons c JOIN orders o ON o.id = c.order_id
				JOIN order_discounts d ON d.coupon_id = c.id AND d.order_id = c.order_id WHERE c.batch_id = b.id AND c.status = 'used' AND o.branch_id = $1)
		FROM coupon_batches b WHERE `+hqBatchAt("$1")+` AND b.status <> 'ended' ORDER BY b.id DESC`,
		[]any{branchID}, func(r pgx.Rows) error {
			var x HQStoreCoupon
			if err := r.Scan(append(x.scan(), &x.Here.Claimed, &x.Here.Used, &x.Here.Spent)...); err != nil {
				return err
			}
			x.Here.BranchID = branchID
			out = append(out, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// a batch only for the outlets of head office brands the store has
	// none of is not for it
	var outlets []int64
	if err := rowsEach(ctx, a.DB, `SELECT chain_brand_id FROM brands WHERE branch_id=$1 AND chain_brand_id IS NOT NULL`,
		[]any{branchID}, func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			outlets = append(outlets, id)
			return nil
		}); err != nil {
		return nil, err
	}
	var main bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE branch_id=$1 AND is_main)`, branchID).Scan(&main); err != nil {
		return nil, err
	}
	kept := out[:0]
	for _, x := range out {
		if x.MainBrand && main || slices.ContainsFunc(x.ChainBrandIDs, func(id int64) bool { return slices.Contains(outlets, id) }) {
			kept = append(kept, x)
		}
	}
	return kept, nil
}
