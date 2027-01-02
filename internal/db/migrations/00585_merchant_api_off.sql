-- +goose Up
-- 商家 API（F35 开放接口）默认关着（docs/MERCHANT_FEATURES_DESIGN.md 第 22.6 节、
-- GJ32，brian 2027-01-02）：不管什么时候开的店，店主没打开过就是关着，密钥连不上、
-- Webhook 不发。已经有密钥或 Webhook 在用的店开着，正在跑的程序不断。
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION feature_on(bid bigint, key text) RETURNS boolean LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT COALESCE(
        (SELECT f.enabled FROM branch_features f WHERE f.branch_id = bid AND f.feature = key),
        (SELECT NOT b.features_basic AND key NOT IN ('stock', 'work_shifts', 'scheduled', 'meet_spot', 'open_api')
            FROM branches b WHERE b.id = bid),
        false)
$$;
-- +goose StatementEnd
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT b.id, 'open_api', true, 'system', now() FROM branches b
WHERE EXISTS (SELECT 1 FROM api_keys k WHERE k.merchant_id = b.merchant_id AND open_key_reaches(k.id, b.id))
    OR EXISTS (SELECT 1 FROM webhook_endpoints w WHERE w.merchant_id = b.merchant_id AND w.key_id IS NULL
        AND w.deleted_at IS NULL AND w.status = 'active' AND (w.all_branches OR b.id = ANY (w.branch_ids)))
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM branch_features WHERE feature = 'open_api' AND source = 'system';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION feature_on(bid bigint, key text) RETURNS boolean LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT COALESCE(
        (SELECT f.enabled FROM branch_features f WHERE f.branch_id = bid AND f.feature = key),
        (SELECT NOT b.features_basic AND key NOT IN ('stock', 'work_shifts', 'scheduled', 'meet_spot')
            FROM branches b WHERE b.id = bid),
        false)
$$;
-- +goose StatementEnd
