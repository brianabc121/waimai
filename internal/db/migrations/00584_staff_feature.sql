-- +goose Up
-- 员工有自己的开关（docs/MERCHANT_FEATURES_DESIGN.md 第 22.5 节，brian 2027-01-02）：
-- 关着时没有员工页，不能加人、不能恢复停用的人；还有店主以外的人能登录就关不掉。
-- 老店照 feature_on 一直开着；这以前按普通版开张的店照旧开着；以后新开的店由平台
-- “新店默认打开”开着（平台能在自助开店设置里改）。
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'staff', true, 'system', now() FROM branches WHERE features_basic
ON CONFLICT DO NOTHING;
INSERT INTO platform_features (feature, new_for) VALUES ('staff', '{goods,services,parcel}')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM platform_features WHERE feature = 'staff';
DELETE FROM branch_features WHERE feature = 'staff';
