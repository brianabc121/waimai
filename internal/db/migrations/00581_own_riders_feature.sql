-- +goose Up
-- 配送开关（docs/MERCHANT_FEATURES_DESIGN.md 第 22.3 节、GJ27，brian 2027-01-02）：
-- 店里自己的骑手（订单页骑手栏、派给骑手、员工岗位“骑手”、员工工作台的骑手）成了进阶功能“配送”。
-- 老店照 feature_on 一直开着；这以前按普通版开张的店照旧开着；以后新开的卖商品、集运的店
-- 由平台“新店默认打开”开着（平台能在自助开店设置里改）。叫跑腿是普通版，不跟这个开关。
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'own_riders', true, 'system', now() FROM branches WHERE features_basic
ON CONFLICT DO NOTHING;
INSERT INTO platform_features (feature, new_for) VALUES ('own_riders', '{goods,parcel}')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM platform_features WHERE feature = 'own_riders';
DELETE FROM branch_features WHERE feature = 'own_riders';
