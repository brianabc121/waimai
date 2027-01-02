-- +goose Up
-- 厨房开关（docs/MERCHANT_FEATURES_DESIGN.md 第 22 节、GJ25，brian 2027-01-02）：
-- 后厨屏和员工工作台的后厨、打包成了进阶功能“厨房”。老店照 feature_on 一直开着；
-- 这以前就按普通版开张的店也照旧有后厨屏，只有以后新开的店默认关。
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'kitchen', true, 'system', now() FROM branches WHERE features_basic
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM branch_features WHERE feature = 'kitchen';
