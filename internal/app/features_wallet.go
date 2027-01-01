package app

import "context"

// The 进阶功能 that keep customers' money (docs/MERCHANT_FEATURES_DESIGN.md
// F18–F20, F25, §16, GJ6, GJ7): turned off, nothing new is sold or stored,
// and what customers and the store already hold stays: it is spent, paid
// back and looked at as before. The pages where it is looked at stay while
// money is there (featureKept).

// the store's own 充值送 still on and the top-ups waiting at the counter
// (F18): the head office's offers are the head office's
func storedGoing(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	out, err := countItems(ctx, q, "stored_campaigns_on", `SELECT name FROM stored_campaigns WHERE branch_id = $1
		AND status = 'active' AND (ends_at IS NULL OR ends_at > now()) ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	waiting, err := countItems(ctx, q, "topups_waiting", `SELECT code FROM topups WHERE branch_id = $1
		AND status = 'pending' AND expires_at > now() ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	return append(out, waiting...), nil
}

// the cards being sold at the counter, the customer's code not read out yet
// (F19); the cards sold are used and paid back as before
func packSalesGoing(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "pack_sales_waiting", `SELECT name FROM customer_packs WHERE branch_id = $1
		AND status = 'pending' AND pending_until > now() ORDER BY id`, branchID)
}

// the store's own ad plans still showing (F25): a head office brand's are
// the head office's
func tgPlansLive(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "tg_plans_live", `SELECT br.name FROM tg_plans p JOIN brands br ON br.id = p.brand_id
		WHERE p.branch_id = $1 AND p.active ORDER BY p.id`, branchID)
}

// featureKeptSQL is, for a store b, the features of money whose pages stay
// though they are off, because money is still there (GJ7): the stored value
// of a store that sold top-ups; the refund balances and the change kept as
// a balance (which is stored principal, docs/CHANGE_TO_BALANCE_DESIGN.md),
// both on 店铺余额; the cards sold (次卡); the merchant's 推广金. A feature
// on is not looked into (CASE, not AND: at every sign-in).
func featureKeptSQL(b string) string {
	return `ARRAY(SELECT k FROM unnest(ARRAY['stored', 'store_credit', 'packs', 'tg']) k WHERE CASE
		WHEN feature_on(` + b + `.id, k) THEN false
		WHEN k = 'stored' THEN EXISTS (SELECT 1 FROM topups t WHERE t.branch_id = ` + b + `.id AND t.status = 'paid')
			AND EXISTS (SELECT 1 FROM wallet_accounts w WHERE ` + inBook("w", b+".id") + `
			AND w.kind IN ('stored_principal', 'stored_bonus') AND w.balance <> 0)
		WHEN k = 'store_credit' THEN EXISTS (SELECT 1 FROM wallet_accounts w WHERE ` + inBook("w", b+".id") + `
			AND w.kind IN ('store_credit', 'stored_principal') AND w.balance <> 0)
		WHEN k = 'packs' THEN EXISTS (SELECT 1 FROM customer_packs c WHERE c.branch_id = ` + b + `.id AND c.status = 'active')
		ELSE EXISTS (SELECT 1 FROM wallet_accounts w WHERE w.merchant_id = ` + b + `.merchant_id AND w.kind = 'tg_balance'
			AND w.balance <> 0) END)`
}
