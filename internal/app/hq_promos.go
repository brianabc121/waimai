package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The head office's promotions (总部活动, docs/CHAIN_DESIGN.md §10.1, §24.15,
// rules LS2 and LS4 of docs/PRICING_CHECK.md §2.2h).
//
// The head office writes a promotion once: what it takes off, as a store's
// promotion does, and which stores (every store, some groups and stores),
// brands (each store's main brand, the outlets of some head office brands)
// and, for an item promotion, which head office goods it is for. Every store
// it is for gets a copy of its own in promotions (hq_promotion_id), with the
// store's copies of the goods and the store's brands in place of the head
// office's (syncHQPromos). Quotes, orders and the storefront take the copy as
// one of the store's promotions: the head office's and the store's own are
// chosen from together, one on the whole order, by the rules as they are
// (LS2). A copy follows the head office: when it changes the promotion, a
// store's groups or brands, or the goods it hands down. A store cannot change
// a copy (errHQPromo). The quota and the limit per customer of a head office
// promotion count at every store together (the head office row's used_count,
// promotion_redemptions.hq_promotion_id).
//
// Who pays (LS4): a head office promotion is the head office's (hq_funded,
// the default) or the store's; the store's own promotions are the store's.
// On the order it is the store's discount all the same (funded_by 'store',
// D3); order_discounts.hq_funded keeps who paid when the order took it, and
// only the reports (ReconDiscounts.HQ) read it.

// PermHQPromos is the head office's promotions and the stores' (第四批).
const PermHQPromos = "hq.promos"

var (
	errHQPromo         = Err(http.StatusForbidden, "HQ_PROMO", "this promotion is the head office's: change it at the head office")
	errHQPromoLocalOff = Err(http.StatusForbidden, "HQ_PROMO_LOCAL_OFF", "the head office runs the promotions of its stores")
)

// storePromoFree says whether a store may write its promotion id (0: a new
// one) of kind: not a head office promotion's copy, and none of its own while
// the head office keeps the stores to its promotions (purchase limits are
// not offers, and stay the store's).
func storePromoFree(ctx context.Context, q Querier, branchID, id int64, kind string) error {
	if id != 0 {
		var hq bool
		err := q.QueryRow(ctx, `SELECT hq_promotion_id IS NOT NULL FROM promotions WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&hq)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if hq {
			return errHQPromo
		}
	}
	if promoRules[kind].limit != "" {
		return nil
	}
	var local bool
	err := q.QueryRow(ctx, `SELECT m.local_promos FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`,
		branchID).Scan(&local)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if !local {
		return errHQPromoLocalOff
	}
	return nil
}

// HQPromotionInput is a head office promotion as the head office writes it:
// a store's promotion (PromotionInput, whose ItemIDs and GiftItemID are head
// office goods here, and whose BrandIDs are not used) and where it applies.
type HQPromotionInput struct {
	PromotionInput
	// Currency: the stores of this currency get it (its amounts are in it).
	Currency string `json:"currency"`
	// Stores: every store, or some groups and stores.
	Stores HQItemScope `json:"stores"`
	// MainBrand: each store's main brand; ChainBrandIDs: the outlets of
	// these head office brands.
	MainBrand     bool    `json:"main_brand"`
	ChainBrandIDs []int64 `json:"chain_brand_ids"`
	// HQFunded: the head office pays for it (LS4); false, the store does.
	HQFunded bool `json:"hq_funded"`
}

// HQPromoCopy is one store's copy of a head office promotion.
type HQPromoCopy struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	// Used: the store's own uses.
	Used int `json:"used"`
}

// HQPromotion is a head office promotion with its copies.
type HQPromotion struct {
	ID int64 `json:"id"`
	HQPromotionInput
	UsedCount int       `json:"used_count"`
	Status    string    `json:"status"`
	LiveNow   bool      `json:"live_now"`
	UpdatedAt time.Time `json:"updated_at"`
	// Copies: the stores that have it, live ones first; a store it is no
	// longer for keeps its copy, ended.
	Copies []HQPromoCopy `json:"copies"`
}

// HQStorePromo is a store's own promotion, as the head office sees it.
type HQStorePromo struct {
	BranchID int64 `json:"branch_id"`
	Promotion
}

// HQPromoStore is a store the head office's promotions may be for.
type HQPromoStore struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Currency string  `json:"currency"`
	Groups   []int64 `json:"groups"`
}

// HQPromoBrand is a head office brand a promotion may be for.
type HQPromoBrand struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// HQPromoGroup is a store group, by name.
type HQPromoGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// HQPromoGood is a head office good an item promotion may be on.
type HQPromoGood struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Price    int64  `json:"price"`
	Category string `json:"category"`
	// Choose: the customer must choose something on it (not a gift).
	Choose bool `json:"choose"`
}

// HQPromos is the head office's promotions page (效果图 11).
type HQPromos struct {
	// Goods: the head office's goods (in its currency), for item promotions.
	Goods      []HQPromoGood `json:"goods"`
	Promotions []HQPromotion `json:"promotions"`
	// LocalPromos: the stores may run promotions of their own.
	LocalPromos bool `json:"local_promos"`
	// Own: the stores' own promotions not ended, read only.
	Own      []HQStorePromo `json:"own"`
	Stores   []HQPromoStore `json:"stores"`
	Groups   []HQPromoGroup `json:"groups"`
	Brands   []HQPromoBrand `json:"brands"`
	Currency string         `json:"currency"`
}

const hqPromoCols = `h.id, h.currency, h.scope, h.name, h.name_en, h.kind, h.threshold, h.value, h.max_discount,
	h.applies_delivery, h.applies_pickup, h.starts_at, h.ends_at, h.daily_start, h.daily_end, h.total_quota,
	h.per_phone_limit, h.used_count, h.status, h.scope_all,
	ARRAY(SELECT s.group_id FROM hq_promotion_scopes s WHERE s.hq_promotion_id = h.id AND s.group_id IS NOT NULL ORDER BY s.group_id),
	ARRAY(SELECT s.branch_id FROM hq_promotion_scopes s WHERE s.hq_promotion_id = h.id AND s.branch_id IS NOT NULL ORDER BY s.branch_id),
	h.main_brand, h.chain_brand_ids, h.hq_item_ids, h.gift_hq_item_id, h.hq_funded, h.updated_at`

func loadHQPromos(ctx context.Context, q Querier, merchantID int64, where string, args ...any) ([]HQPromotion, error) {
	out := []HQPromotion{}
	err := rowsEach(ctx, q, `SELECT `+hqPromoCols+` FROM hq_promotions h WHERE h.merchant_id=$1 AND `+where+` ORDER BY h.id`,
		append([]any{merchantID}, args...), func(r pgx.Rows) error {
			var p HQPromotion
			in := &p.HQPromotionInput
			if err := r.Scan(&p.ID, &in.Currency, &in.Scope, &in.Name, &in.NameEn, &in.Kind, &in.Threshold, &in.Value,
				&in.MaxDiscount, &in.AppliesDelivery, &in.AppliesPickup, &in.StartsAt, &in.EndsAt, &in.DailyStart, &in.DailyEnd,
				&in.TotalQuota, &in.PerPhoneLimit, &p.UsedCount, &p.Status, &in.Stores.All, &in.Stores.Groups, &in.Stores.Stores,
				&in.MainBrand, &in.ChainBrandIDs, &in.ItemIDs, &in.GiftItemID, &in.HQFunded, &p.UpdatedAt); err != nil {
				return err
			}
			in.BrandIDs, in.ParcelLines, p.Copies = []int64{}, []int64{}, []HQPromoCopy{}
			out = append(out, p)
			return nil
		})
	return out, err
}

// HQPromotions is the head office's promotions page.
func (a *App) HQPromotions(ctx context.Context, s *HQScope) (*HQPromos, error) {
	if !s.Can(PermHQPromos) {
		return nil, errHQForbidden
	}
	out := &HQPromos{Own: []HQStorePromo{}, Stores: []HQPromoStore{}, Groups: []HQPromoGroup{}, Brands: []HQPromoBrand{},
		Goods: []HQPromoGood{}}
	var err error
	if out.Promotions, err = loadHQPromos(ctx, a.DB, s.MerchantID, "true"); err != nil {
		return nil, err
	}
	if out.Currency, err = hqCurrency(ctx, a.DB, s.MerchantID); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT local_promos FROM merchants WHERE id=$1`, s.MerchantID).Scan(&out.LocalPromos); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT i.id, i.code, i.name, i.price, c.name,
			EXISTS (SELECT 1 FROM jsonb_array_elements(i.groups) g WHERE COALESCE((g->>'min_select')::int, 0) > 0)
				OR EXISTS (SELECT 1 FROM hq_option_templates t WHERE t.id = ANY(i.template_ids) AND t.min_select > 0)
		FROM hq_items i JOIN hq_categories c ON c.id = i.category_id
		WHERE i.merchant_id=$1 AND NOT i.archived ORDER BY c.sort, c.id, i.sort, i.id`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var g HQPromoGood
		if err := r.Scan(&g.ID, &g.Code, &g.Name, &g.Price, &g.Category, &g.Choose); err != nil {
			return err
		}
		out.Goods = append(out.Goods, g)
		return nil
	}); err != nil {
		return nil, err
	}
	if out.Stores, out.Groups, out.Brands, err = hqPickers(ctx, a.DB, s); err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, x := range out.Stores {
		names[x.ID] = x.Name
	}
	// the copies, store by store
	idx := map[int64]int{}
	ids := make([]int64, len(out.Promotions))
	for i, p := range out.Promotions {
		idx[p.ID], ids[i] = i, p.ID
	}
	if err := rowsEach(ctx, a.DB, `SELECT p.hq_promotion_id, p.branch_id, p.status, p.used_count FROM promotions p
		JOIN branches b ON b.id = p.branch_id
		WHERE p.hq_promotion_id = ANY($1) AND b.deleted_at IS NULL AND b.id = ANY($2)
		ORDER BY p.status = 'ended', p.branch_id`, []any{ids, s.Branches}, func(r pgx.Rows) error {
		var hid int64
		var c HQPromoCopy
		if err := r.Scan(&hid, &c.BranchID, &c.Status, &c.Used); err != nil {
			return err
		}
		c.Name = names[c.BranchID]
		p := &out.Promotions[idx[hid]]
		p.Copies = append(p.Copies, c)
		return nil
	}); err != nil {
		return nil, err
	}
	// whether each would apply now, by its first store's clock
	for i := range out.Promotions {
		p := &out.Promotions[i]
		loc := time.UTC
		if len(p.Copies) > 0 {
			if b, err := a.BranchByID(ctx, p.Copies[0].BranchID); err == nil {
				loc = b.location()
			}
		}
		pp := Promotion{Status: p.Status, StartsAt: p.StartsAt, EndsAt: p.EndsAt, DailyStart: p.DailyStart, DailyEnd: p.DailyEnd,
			TotalQuota: p.TotalQuota, UsedCount: p.UsedCount}
		pp.setLive(time.Now(), loc)
		p.LiveNow = pp.LiveNow
	}
	// the stores' own promotions, not ended
	for _, bid := range s.Branches {
		ps, err := loadPromotions(ctx, a.DB, bid, "p.hq_promotion_id IS NULL AND p.status <> 'ended'", "")
		if err != nil {
			return nil, err
		}
		b, err := a.BranchByID(ctx, bid)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			p.setLive(time.Now(), b.location())
			out.Own = append(out.Own, HQStorePromo{BranchID: bid, Promotion: p})
		}
	}
	return out, nil
}

// clean checks a head office promotion as written.
func (in *HQPromotionInput) clean() error {
	if in.Scope == "parcel" {
		return ErrValidation("the head office's promotions are for goods, tables and services")
	}
	in.BrandIDs = nil
	if err := in.PromotionInput.validate(); err != nil {
		return err
	}
	in.BrandIDs, in.ParcelLines = []int64{}, []int64{}
	if in.ItemIDs == nil {
		in.ItemIDs = []int64{}
	}
	if in.Stores.Groups == nil {
		in.Stores.Groups = []int64{}
	}
	if in.Stores.Stores == nil {
		in.Stores.Stores = []int64{}
	}
	if in.Stores.All {
		in.Stores.Groups, in.Stores.Stores = []int64{}, []int64{}
	} else if len(in.Stores.Groups) == 0 && len(in.Stores.Stores) == 0 {
		return ErrValidation("pick the stores the promotion is for")
	}
	in.ChainBrandIDs = uniqueIDs(in.ChainBrandIDs)
	if !in.MainBrand && len(in.ChainBrandIDs) == 0 {
		return ErrValidation("pick the brands the promotion is for")
	}
	return nil
}

// hqPickers are the stores (of the scope), groups and head office brands a
// promotion or a coupon may be for.
func hqPickers(ctx context.Context, q Querier, s *HQScope) ([]HQPromoStore, []HQPromoGroup, []HQPromoBrand, error) {
	stores, groups, brands := []HQPromoStore{}, []HQPromoGroup{}, []HQPromoBrand{}
	if err := rowsEach(ctx, q, `SELECT b.id, b.name, b.currency,
			ARRAY(SELECT gm.group_id FROM store_group_members gm WHERE gm.branch_id = b.id ORDER BY gm.group_id)
		FROM branches b WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND b.id = ANY($2) ORDER BY b.id`,
		[]any{s.MerchantID, s.Branches}, func(r pgx.Rows) error {
			var x HQPromoStore
			if err := r.Scan(&x.ID, &x.Name, &x.Currency, &x.Groups); err != nil {
				return err
			}
			stores = append(stores, x)
			return nil
		}); err != nil {
		return nil, nil, nil, err
	}
	if err := rowsEach(ctx, q, `SELECT id, name FROM store_groups WHERE merchant_id=$1 ORDER BY position, id`,
		[]any{s.MerchantID}, func(r pgx.Rows) error {
			var g HQPromoGroup
			if err := r.Scan(&g.ID, &g.Name); err != nil {
				return err
			}
			groups = append(groups, g)
			return nil
		}); err != nil {
		return nil, nil, nil, err
	}
	if err := rowsEach(ctx, q, `SELECT id, name, color FROM chain_brands WHERE merchant_id=$1 AND status='active' ORDER BY sort, id`,
		[]any{s.MerchantID}, func(r pgx.Rows) error {
			var b HQPromoBrand
			if err := r.Scan(&b.ID, &b.Name, &b.Color); err != nil {
				return err
			}
			brands = append(brands, b)
			return nil
		}); err != nil {
		return nil, nil, nil, err
	}
	return stores, groups, brands, nil
}

// checkHQTargets checks what a head office promotion or coupon is for: a
// currency some store sells in, and the merchant's own groups, stores and
// head office brands.
func checkHQTargets(ctx context.Context, tx pgx.Tx, merchantID int64, currency string, stores HQItemScope, chainBrands []int64) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND currency=$2`,
		merchantID, currency).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrValidation("no store sells in this currency")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM store_groups WHERE merchant_id=$1 AND id = ANY($2)`,
		merchantID, stores.Groups).Scan(&n); err != nil {
		return err
	}
	if n != len(stores.Groups) {
		return ErrValidation("a group is not this merchant's")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($2)`,
		merchantID, stores.Stores).Scan(&n); err != nil {
		return err
	}
	if n != len(stores.Stores) {
		return ErrValidation("a store is not this merchant's")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM chain_brands WHERE merchant_id=$1 AND id = ANY($2)`,
		merchantID, chainBrands).Scan(&n); err != nil {
		return err
	}
	if n != len(chainBrands) {
		return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "a brand is not this head office's")
	}
	return nil
}

// HQSavePromotion creates (id 0, as a draft) or changes a head office
// promotion. Its stores' copies follow at once; orders that took it keep
// their own terms (D7c) and who paid then (LS4).
func (a *App) HQSavePromotion(ctx context.Context, s *HQScope, by *User, id int64, in HQPromotionInput) (int64, error) {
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
		var n int
		// the goods: the head office's, of the promotion's currency
		if len(in.ItemIDs) > 0 {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE merchant_id=$1 AND id = ANY($2) AND NOT archived AND currency=$3`,
				s.MerchantID, in.ItemIDs, in.Currency).Scan(&n); err != nil {
				return err
			}
			if n != len(in.ItemIDs) {
				return ErrValidation("a chosen good is not in the head office's goods")
			}
		}
		// the gift: given as it is, so nothing the customer must choose
		if in.GiftItemID != nil {
			var choose bool
			err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jsonb_array_elements(i.groups) g WHERE COALESCE((g->>'min_select')::int, 0) > 0)
					OR EXISTS (SELECT 1 FROM hq_option_templates t WHERE t.id = ANY(i.template_ids) AND t.min_select > 0)
				FROM hq_items i WHERE i.id=$1 AND i.merchant_id=$2 AND NOT i.archived AND i.currency=$3`,
				*in.GiftItemID, s.MerchantID, in.Currency).Scan(&choose)
			if isNoRows(err) {
				return ErrValidation("the gift is not in the head office's goods")
			} else if err != nil {
				return err
			}
			if choose {
				return Err(http.StatusUnprocessableEntity, "GIFT_HAS_OPTIONS",
					"the gift cannot be an item with a required choice (a size, a flavour)")
			}
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO hq_promotions (merchant_id, currency, scope, name, name_en, kind, threshold,
					value, max_discount, applies_delivery, applies_pickup, starts_at, ends_at, daily_start, daily_end, total_quota,
					per_phone_limit, scope_all, main_brand, chain_brand_ids, hq_item_ids, gift_hq_item_id, hq_funded, updated_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24) RETURNING id`,
				s.MerchantID, in.Currency, in.Scope, in.Name, in.NameEn, in.Kind, in.Threshold, in.Value, in.MaxDiscount,
				in.AppliesDelivery, in.AppliesPickup, in.StartsAt, in.EndsAt, in.DailyStart, in.DailyEnd, in.TotalQuota,
				in.PerPhoneLimit, in.Stores.All, in.MainBrand, in.ChainBrandIDs, in.ItemIDs, in.GiftItemID, in.HQFunded, by.ID).Scan(&id); err != nil {
				return err
			}
		} else {
			var status, scope, cur string
			var used int
			err := tx.QueryRow(ctx, `SELECT status, scope, currency, used_count FROM hq_promotions WHERE id=$1 AND merchant_id=$2 FOR UPDATE`,
				id, s.MerchantID).Scan(&status, &scope, &cur, &used)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			switch {
			case scope != in.Scope:
				return ErrValidation("a promotion cannot move between delivery and dine-in; create a new one")
			case cur != in.Currency:
				return ErrValidation("a promotion keeps its currency; create a new one")
			case status == "ended":
				return ErrInvalidState("an ended promotion cannot be edited")
			case in.TotalQuota != nil && *in.TotalQuota < used:
				return ErrValidation("the quota cannot be lower than what was already used")
			}
			if _, err := tx.Exec(ctx, `UPDATE hq_promotions SET name=$3, name_en=$4, kind=$5, threshold=$6, value=$7, max_discount=$8,
					applies_delivery=$9, applies_pickup=$10, starts_at=$11, ends_at=$12, daily_start=$13, daily_end=$14, total_quota=$15,
					per_phone_limit=$16, scope_all=$17, main_brand=$18, chain_brand_ids=$19, hq_item_ids=$20, gift_hq_item_id=$21,
					hq_funded=$22, updated_by=$23, updated_at=now()
				WHERE id=$1 AND merchant_id=$2`,
				id, s.MerchantID, in.Name, in.NameEn, in.Kind, in.Threshold, in.Value, in.MaxDiscount, in.AppliesDelivery,
				in.AppliesPickup, in.StartsAt, in.EndsAt, in.DailyStart, in.DailyEnd, in.TotalQuota, in.PerPhoneLimit, in.Stores.All,
				in.MainBrand, in.ChainBrandIDs, in.ItemIDs, in.GiftItemID, in.HQFunded, by.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hq_promotion_scopes WHERE hq_promotion_id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hq_promotion_scopes (hq_promotion_id, group_id) SELECT $1, unnest($2::bigint[])`,
			id, in.Stores.Groups); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hq_promotion_scopes (hq_promotion_id, branch_id) SELECT $1, unnest($2::bigint[])`,
			id, in.Stores.Stores); err != nil {
			return err
		}
		if err := syncHQPromos(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "promos.save", map[string]any{"id": id, "name": in.Name, "kind": in.Kind,
			"threshold": in.Threshold, "value": in.Value, "hq_funded": in.HQFunded})
	})
	return id, err
}

// HQSetPromotionStatus publishes, pauses, resumes or ends a head office
// promotion, at every store that has it: draft → active; active ↔ paused;
// anything → ended (final).
func (a *App) HQSetPromotionStatus(ctx context.Context, s *HQScope, by *User, id int64, to string) error {
	if s.ReadOnly || !s.Can(PermHQPromos) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var from string
		err := tx.QueryRow(ctx, `SELECT status FROM hq_promotions WHERE id=$1 AND merchant_id=$2 FOR UPDATE`, id, s.MerchantID).Scan(&from)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if from == to {
			return nil
		}
		ok := false
		switch to {
		case "active":
			ok = from == "draft" || from == "paused"
		case "paused":
			ok = from == "active"
		case "ended":
			ok = true
		default:
			return ErrValidation("status must be active, paused or ended")
		}
		if !ok {
			return ErrInvalidState("cannot change a " + from + " promotion to " + to)
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_promotions SET status=$2, updated_by=$3, updated_at=now() WHERE id=$1`, id, to, by.ID); err != nil {
			return err
		}
		if err := syncHQPromos(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "promos."+to, map[string]any{"id": id, "from": from})
	})
}

// HQPromoSettings is what the head office lets its stores do.
type HQPromoSettings struct {
	// LocalPromos: the stores may run promotions of their own.
	LocalPromos bool `json:"local_promos"`
}

// HQSavePromoSettings sets whether the stores may run promotions of their
// own. Turned off, the stores' running promotions are paused (purchase
// limits stay), and they cannot start one until it is turned on again;
// turned on again, the stores resume them themselves.
func (a *App) HQSavePromoSettings(ctx context.Context, s *HQScope, by *User, in HQPromoSettings) (paused int, err error) {
	if s.ReadOnly || !s.Can(PermHQPromos) {
		return 0, errHQForbidden
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE merchants SET local_promos=$2 WHERE id=$1`, s.MerchantID, in.LocalPromos); err != nil {
			return err
		}
		if !in.LocalPromos {
			type stop struct{ id, branch int64 }
			var stops []stop
			if err := rowsEach(ctx, tx, `UPDATE promotions p SET status='paused', updated_at=now() FROM branches b
				WHERE b.id = p.branch_id AND b.merchant_id=$1 AND p.hq_promotion_id IS NULL AND p.status='active'
					AND p.kind NOT IN `+limitKindsSQL+` RETURNING p.id, p.branch_id`, []any{s.MerchantID}, func(r pgx.Rows) error {
				var x stop
				if err := r.Scan(&x.id, &x.branch); err != nil {
					return err
				}
				stops = append(stops, x)
				return nil
			}); err != nil {
				return err
			}
			seen := map[int64]bool{}
			for _, x := range stops {
				if err := audit(ctx, tx, x.branch, 0, Actor{Type: "staff", ID: by.ID}, "promotion.paused",
					map[string]any{"promotion_id": x.id, "from": "active", "why": "hq_local_promos_off"}); err != nil {
					return err
				}
				if !seen[x.branch] {
					seen[x.branch] = true
					if err := branchChanged(ctx, tx, x.branch); err != nil {
						return err
					}
				}
			}
			paused = len(stops)
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "promos.local", map[string]any{"local_promos": in.LocalPromos, "paused": paused})
	})
	return paused, err
}

// syncHQPromosAt brings the head office promotions of the merchants of some
// stores to them (after a hand-down, a new store, a new outlet).
func syncHQPromosAt(ctx context.Context, tx pgx.Tx, branchIDs []int64) error {
	var ms []int64
	if err := rowsEach(ctx, tx, `SELECT DISTINCT merchant_id FROM branches WHERE id = ANY($1)`, []any{branchIDs}, func(r pgx.Rows) error {
		var m int64
		if err := r.Scan(&m); err != nil {
			return err
		}
		ms = append(ms, m)
		return nil
	}); err != nil {
		return err
	}
	for _, m := range ms {
		if err := syncHQPromos(ctx, tx, m); err != nil {
			return err
		}
	}
	return nil
}

// hqPromoStore is a store as the copies are worked out for it.
type hqPromoStore struct {
	id       int64
	currency string
	main     int64
	groups   []int64
}

// syncHQPromos makes every store's copies of the merchant's head office
// promotions what the head office says now. A store has a copy of a
// promotion that is not a draft when it is open (not closed), sells in the
// promotion's currency, is one of its stores, has one of its brands and, for
// an item promotion, the goods (and the gift, with nothing to choose). A copy
// takes the head office's status; a store it is no longer for keeps its copy
// ended. Only what changes is written.
func syncHQPromos(ctx context.Context, tx pgx.Tx, merchantID int64) error {
	// an ended promotion only matters while a copy of it has not ended: the
	// stores opened since do not get it ended, and the list does not grow
	// with every promotion there ever was (review 5b80f72 B10-7)
	ps, err := loadHQPromos(ctx, tx, merchantID, `h.status <> 'draft' AND (h.status <> 'ended'
		OR EXISTS (SELECT 1 FROM promotions x WHERE x.hq_promotion_id = h.id AND x.status <> 'ended'))`)
	if err != nil || len(ps) == 0 {
		return err
	}
	var stores []hqPromoStore
	if err := rowsEach(ctx, tx, `SELECT b.id, b.currency,
			COALESCE((SELECT br.id FROM brands br WHERE br.branch_id = b.id AND br.is_main ORDER BY br.id LIMIT 1), 0),
			ARRAY(SELECT gm.group_id FROM store_group_members gm WHERE gm.branch_id = b.id)
		FROM branches b WHERE b.merchant_id=$1 AND b.deleted_at IS NULL ORDER BY b.id`, []any{merchantID}, func(r pgx.Rows) error {
		var x hqPromoStore
		if err := r.Scan(&x.id, &x.currency, &x.main, &x.groups); err != nil {
			return err
		}
		stores = append(stores, x)
		return nil
	}); err != nil {
		return err
	}
	// the stores' outlets of head office brands: (store, brand) → brands.id
	outlets := map[[2]int64]int64{}
	if err := rowsEach(ctx, tx, `SELECT br.branch_id, br.chain_brand_id, br.id FROM brands br JOIN branches b ON b.id = br.branch_id
		WHERE b.merchant_id=$1 AND br.chain_brand_id IS NOT NULL`, []any{merchantID}, func(r pgx.Rows) error {
		var bid, cb, id int64
		if err := r.Scan(&bid, &cb, &id); err != nil {
			return err
		}
		outlets[[2]int64{bid, cb}] = id
		return nil
	}); err != nil {
		return err
	}
	// the stores' copies of head office goods: (store, good) → menu_items.id,
	// and whether the customer must choose something on it
	items := map[[2]int64][]int64{}
	choose := map[int64]bool{}
	if err := rowsEach(ctx, tx, `SELECT m.branch_id, m.hq_item_id, m.id,
			EXISTS (SELECT 1 FROM option_groups g WHERE g.item_id = m.id AND g.min_select > 0)
		FROM menu_items m JOIN branches b ON b.id = m.branch_id
		WHERE b.merchant_id=$1 AND m.hq_item_id IS NOT NULL AND NOT m.archived ORDER BY m.id`, []any{merchantID}, func(r pgx.Rows) error {
		var bid, hid, id int64
		var ch bool
		if err := r.Scan(&bid, &hid, &id, &ch); err != nil {
			return err
		}
		k := [2]int64{bid, hid}
		items[k] = append(items[k], id)
		choose[id] = ch
		return nil
	}); err != nil {
		return err
	}
	ids := make([]int64, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	type copyRow struct {
		id     int64
		status string
		items  []int64
	}
	copies := map[[2]int64]*copyRow{}
	if err := rowsEach(ctx, tx, `SELECT p.hq_promotion_id, p.branch_id, p.id, p.status,
			ARRAY(SELECT pi.item_id FROM promotion_items pi WHERE pi.promotion_id = p.id ORDER BY pi.item_id)
		FROM promotions p WHERE p.hq_promotion_id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var hid, bid int64
		var c copyRow
		if err := r.Scan(&hid, &bid, &c.id, &c.status, &c.items); err != nil {
			return err
		}
		copies[[2]int64{hid, bid}] = &c
		return nil
	}); err != nil {
		return err
	}
	touched := map[int64]bool{}
	for i := range ps {
		p := &ps[i]
		r := promoRules[p.Kind]
		goods := r.dish || r.limit != "" || r.gift
		for _, st := range stores {
			cp := copies[[2]int64{p.ID, st.id}]
			if cp == nil && p.Status == "ended" {
				continue // never ran at this store
			}
			in := st.currency == p.Currency && (p.Stores.All || slices.Contains(p.Stores.Stores, st.id) ||
				slices.ContainsFunc(st.groups, func(g int64) bool { return slices.Contains(p.Stores.Groups, g) }))
			// the store's brands it is for
			var brands []int64
			if in {
				if p.MainBrand && st.main != 0 {
					brands = append(brands, st.main)
				}
				for _, cb := range p.ChainBrandIDs {
					if id, ok := outlets[[2]int64{st.id, cb}]; ok {
						brands = append(brands, id)
					}
				}
				brands = uniqueIDs(brands)
				in = len(brands) > 0
			}
			// the store's goods it is for, and the gift
			mine := []int64{}
			var gift *int64
			if in && goods {
				for _, h := range p.ItemIDs {
					mine = append(mine, items[[2]int64{st.id, h}]...)
				}
				mine = uniqueIDs(mine)
				in = len(mine) > 0
				if in && p.GiftItemID != nil {
					for _, g := range items[[2]int64{st.id, *p.GiftItemID}] {
						if !choose[g] {
							g := g
							gift = &g
							break
						}
					}
					in = gift != nil
				}
			}
			if !in {
				if cp != nil && cp.status != "ended" {
					if _, err := tx.Exec(ctx, `UPDATE promotions SET status='ended', updated_at=now() WHERE id=$1`, cp.id); err != nil {
						return err
					}
					touched[st.id] = true
				}
				continue
			}
			args := []any{p.Name, p.NameEn, p.Kind, p.Threshold, p.Value, p.MaxDiscount, p.AppliesDelivery, p.AppliesPickup,
				p.StartsAt, p.EndsAt, p.DailyStart, p.DailyEnd, p.TotalQuota, p.PerPhoneLimit, p.Scope, brands, gift, p.Status, p.HQFunded}
			if cp == nil {
				var id int64
				if err := tx.QueryRow(ctx, `INSERT INTO promotions (name, name_en, kind, threshold, value, max_discount, applies_delivery,
						applies_pickup, starts_at, ends_at, daily_start, daily_end, total_quota, per_phone_limit, scope, brand_ids,
						gift_item_id, status, hq_funded, parcel_lines, branch_id, hq_promotion_id)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,'{}',$20,$21) RETURNING id`,
					append(args, st.id, p.ID)...).Scan(&id); err != nil {
					return err
				}
				cp = &copyRow{id: id, items: []int64{}}
				touched[st.id] = true
			} else {
				tag, err := tx.Exec(ctx, `UPDATE promotions SET name=$1, name_en=$2, kind=$3, threshold=$4, value=$5, max_discount=$6,
						applies_delivery=$7, applies_pickup=$8, starts_at=$9, ends_at=$10, daily_start=$11, daily_end=$12, total_quota=$13,
						per_phone_limit=$14, scope=$15, brand_ids=$16, gift_item_id=$17, status=$18, hq_funded=$19, updated_at=now()
					WHERE id=$20 AND (name, name_en, kind, threshold, value, max_discount, applies_delivery, applies_pickup, starts_at,
						ends_at, daily_start, daily_end, total_quota, per_phone_limit, scope, brand_ids, gift_item_id, status, hq_funded)
						IS DISTINCT FROM ($1::text, $2::text, $3::text, $4::bigint, $5::bigint, $6::bigint, $7::boolean, $8::boolean,
						$9::timestamptz, $10::timestamptz, $11::text, $12::text, $13::int, $14::int, $15::text, $16::bigint[], $17::bigint,
						$18::text, $19::boolean)`, append(args, cp.id)...)
				if err != nil {
					return err
				}
				if tag.RowsAffected() > 0 {
					touched[st.id] = true
				}
			}
			if !slices.Equal(cp.items, mine) {
				if _, err := tx.Exec(ctx, `DELETE FROM promotion_items WHERE promotion_id=$1`, cp.id); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO promotion_items (promotion_id, item_id) SELECT $1, unnest($2::bigint[])`,
					cp.id, mine); err != nil {
					return err
				}
				touched[st.id] = true
			}
		}
	}
	for bid := range touched {
		if err := branchChanged(ctx, tx, bid); err != nil {
			return err
		}
	}
	return nil
}

// StoreLocalPromos says whether a store may run promotions of its own (the
// head office may keep its stores to its own promotions).
func (a *App) StoreLocalPromos(ctx context.Context, branchID int64) (bool, error) {
	var local bool
	err := a.DB.QueryRow(ctx, `SELECT m.local_promos FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`,
		branchID).Scan(&local)
	if isNoRows(err) {
		return false, ErrNotFound
	}
	return local, err
}
