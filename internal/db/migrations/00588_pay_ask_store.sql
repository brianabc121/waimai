-- +goose Up
-- 让 TA 帮忙付款第二批（docs/PAY_FOR_ME_DESIGN.md 第 7 节、第 15.2 节）。
-- 平台的规矩：每人同时几张、一天几张（DF14、DF15），哪些国家不开放；没有这一行就照出厂的。
CREATE TABLE pay_ask_settings (
    id            BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules         JSONB NOT NULL DEFAULT '{}',
    countries_off TEXT[] NOT NULL DEFAULT '{}',
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by    BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- 店铺的开关 F50（Q11：传过收款码的店默认开，能关）：老店照 feature_on 一直开着，
-- 以前按普通版开张的店记成开着，以后新开的卖商品的店由平台“新店默认打开”开着。
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'pay_ask', true, 'system', now() FROM branches WHERE features_basic
ON CONFLICT DO NOTHING;
INSERT INTO platform_features (feature, new_for) VALUES ('pay_ask', '{goods}')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM platform_features WHERE feature = 'pay_ask';
DELETE FROM branch_features WHERE feature = 'pay_ask';
DROP TABLE pay_ask_settings;
