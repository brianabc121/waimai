-- +goose Up
-- 客户端下单有自己的开关（docs/MERCHANT_FEATURES_DESIGN.md 第 22.4 节，brian 2027-01-02）：
-- 关着时顾客在店铺页只能看商品，不能下单、拼单、自己加单，商城也不列这家店；店员照样替顾客下单。
-- 老店照 feature_on 一直开着；这以前按普通版开张的店照旧开着；以后新开的卖商品的店
-- 由平台“新店默认打开”开着（平台能在自助开店设置里改）。
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'online_orders', true, 'system', now() FROM branches WHERE features_basic
ON CONFLICT DO NOTHING;
INSERT INTO platform_features (feature, new_for) VALUES ('online_orders', '{goods}')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM platform_features WHERE feature = 'online_orders';
DELETE FROM branch_features WHERE feature = 'online_orders';
