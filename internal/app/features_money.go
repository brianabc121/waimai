package app

// 进阶功能里动钱的几项 (docs/MERCHANT_FEATURES_DESIGN.md §16, GJ7): turning
// one off stops only what is new. What is running is finished first (GJ6,
// the blocks here), so that no order costs something else after the
// switch; what the customers already hold (a store coupon, a balance, a
// card) is used, refunded and read as before.

import (
	"context"
	"slices"
)

// isItemPromo says a promotion's kind is 商品营销's (F21): on chosen items
// (a discount, the second one, a limit, a gift), not on the whole order.
func isItemPromo(kind string) bool {
	r := promoRules[kind]
	return r.dish || r.limit != "" || r.gift
}

// itemPromoKinds are the kinds of 商品营销, sorted.
func itemPromoKinds() []string {
	out := []string{}
	for k := range promoRules {
		if isItemPromo(k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// promoFeature is the feature whose page writes a promotion of this kind.
func promoFeature(kind string) string {
	if isItemPromo(kind) {
		return "item_promos"
	}
	return "promos"
}

// promoFeatureHeld refuses a new promotion, or one started again, of a
// feature the store has off (GJ8). Pausing and ending stay: they stop.
func promoFeatureHeld(ctx context.Context, q Querier, branchID int64, kind string) error {
	return needFeature(ctx, q, branchID, promoFeature(kind))
}

// the store's own promotions on the whole order still going, and its store
// coupons still given out (F42): the head office's copies are the head
// office's, which no switch of a store stops (§10)
func promosRunning(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	out, err := countItems(ctx, q, "promos_active", `SELECT name FROM promotions WHERE branch_id = $1 AND status = 'active'
		AND hq_promotion_id IS NULL AND NOT (kind = ANY ($2)) AND kind <> $3 AND (ends_at IS NULL OR ends_at > now()) ORDER BY id`,
		branchID, itemPromoKinds(), KindPlatformMerchantPromo)
	if err != nil {
		return nil, err
	}
	// 店铺领券 and 复购礼券, the page's own (a top-up's are 充值送's, a
	// group's 粉丝群's, a follow's 店铺动态's)
	coupons, err := countItems(ctx, q, "coupons_active", `SELECT name FROM coupon_batches WHERE branch_id = $1 AND issuer = 'store'
		AND source IN ('claim', 'repurchase') AND status = 'active' ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	return append(out, coupons...), nil
}

// the store's own 商品营销 still going (F21): turned off while one is on,
// what the customers see in their baskets would change
func itemPromosRunning(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "item_promos_active", `SELECT name FROM promotions WHERE branch_id = $1 AND status = 'active'
		AND hq_promotion_id IS NULL AND kind = ANY ($2) AND (ends_at IS NULL OR ends_at > now()) ORDER BY id`,
		branchID, itemPromoKinds())
}

// the group orders open to join, and the places whose weekly plan starts
// them by itself (F24)
func groupRunsGoing(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	out, err := countItems(ctx, q, "group_runs_open", `SELECT code FROM group_runs WHERE branch_id = $1 AND status = 'open' ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	plans, err := countItems(ctx, q, "run_plans_on", `SELECT name FROM group_run_places WHERE branch_id = $1 AND plan_next IS NOT NULL
		ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	return append(out, plans...), nil
}

// groupCartsOpen: customers' own 拼单 still taking goods or waiting for
// whoever started it to check out. Turning 客户端下单 off does not wait for
// them (the store does not see them): it is said they can no longer order
func groupCartsOpen(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	bs, err := countItems(ctx, q, "group_carts_open", `SELECT '#' || id FROM group_carts WHERE branch_id = $1 AND status = 'open' ORDER BY id`, branchID)
	for i := range bs {
		bs[i].Notice, bs[i].Items = true, nil
	}
	return bs, err
}

// needFeature refuses what starts something of a feature the store has
// off (GJ8), where the address does not say the feature: a basic page's
// part of it, or a write two features share.
func needFeature(ctx context.Context, q Querier, branchID int64, key string) error {
	on, err := featureLive(ctx, q, branchID, key)
	if err != nil || on {
		return err
	}
	return ErrFeatureOff(key)
}

// featureLive says whether what belongs to a feature works at the store: it
// is on, or the store has no 进阶功能 (one that only hires or lists homes,
// GJ20), or is of a kind without such a feature (GJ2) and keeps what it
// always had, as the back office's gate (User.FeatureOff) does.
func featureLive(ctx context.Context, q Querier, branchID int64, key string) (bool, error) {
	on, err := featureOn(ctx, q, branchID, key)
	if err != nil || on {
		return on, err
	}
	st, err := featStoreAt(ctx, q, branchID)
	if err != nil {
		return false, err
	}
	d, ok := featureOf(key)
	return st.slim || !ok || !st.has(d), nil
}
