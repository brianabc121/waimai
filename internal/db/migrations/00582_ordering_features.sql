-- +goose Up
-- 堂食下单、扫码下单、外卖下单各自一个开关（docs/MERCHANT_FEATURES_DESIGN.md 第 22.2 节，
-- brian 2027-01-02 “堂食下单/扫码下单/外卖下单/客户端下单/厨房/配送/库存/员工 这些都是单独的模块”）：
--   dine_orders     店员在桌台替客人点单、加单；关着时开台、看单、上桌、退货、结账在桌台页
--   scan_orders     客人扫桌码（或桌上平板）自己点单
--   delivery_orders 店员替顾客下外卖、自取单，给已有的单加单
-- 老店照 feature_on 一直开着；这以前按普通版开张的店照旧开着；以后新开的卖商品的店
-- 由平台“新店默认打开”开着（平台能在自助开店设置里改）。
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT b.id, k, true, 'system', now() FROM branches b, unnest('{dine_orders,scan_orders,delivery_orders}'::text[]) k WHERE b.features_basic
ON CONFLICT DO NOTHING;
INSERT INTO platform_features (feature, new_for)
SELECT k, '{goods}' FROM unnest('{dine_orders,scan_orders,delivery_orders}'::text[]) k
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM platform_features WHERE feature IN ('dine_orders', 'scan_orders', 'delivery_orders');
DELETE FROM branch_features WHERE feature IN ('dine_orders', 'scan_orders', 'delivery_orders');
