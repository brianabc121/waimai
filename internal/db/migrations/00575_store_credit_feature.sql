-- +goose Up
-- 退款和找零存店铺余额 (docs/MERCHANT_FEATURES_DESIGN.md F20) takes over the
-- store's switch of change kept as a balance (GJ21: branch_features is the
-- one place a switch is kept). A store that had it on keeps the feature as
-- feature_on says (on, but for a store that began basic); one that had it
-- off has the feature off. The country's switch (cash_rules.change_credit)
-- stays the platform's.
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'store_credit', false, 'system', now() FROM branches WHERE NOT change_credit
ON CONFLICT (branch_id, feature) DO NOTHING;
ALTER TABLE branches DROP COLUMN change_credit;

-- +goose Down
ALTER TABLE branches ADD COLUMN change_credit boolean NOT NULL DEFAULT true;
UPDATE branches b SET change_credit = feature_on(b.id, 'store_credit');
DELETE FROM branch_features WHERE feature = 'store_credit' AND source = 'system';
