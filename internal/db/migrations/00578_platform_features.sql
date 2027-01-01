-- +goose Up
-- 商家端普通版和进阶功能第二批⑤（docs/MERCHANT_FEATURES_DESIGN.md 第 11 节、GJ18、第 21.8 节）：
-- 平台后台“商户 → 自助开店设置”的“进阶功能”一块：按经营方式设新店默认打开哪些、
-- 让某项不开放。每家店开没开仍只存在 branch_features（GJ21）：不开放只是不让再打开，
-- “一起关掉”是平台照店主自己关的规矩替各店关（source = platform），不改 feature_on。
CREATE TABLE platform_features (
    feature text PRIMARY KEY CHECK (feature ~ '^[a-z_]{2,20}$'),
    -- new_for: the kinds of store that have it on when they open (goods
    -- 卖商品, services 卖服务, parcel 集运); empty is off (普通版, Q6)
    new_for text[] NOT NULL DEFAULT '{}' CHECK (new_for <@ ARRAY['goods', 'services', 'parcel']),
    -- closed: no store turns it on (不开放); the stores that have it keep it
    -- unless the platform turned it off for them (closed_off)
    closed boolean NOT NULL DEFAULT false,
    -- closed_off: 不开放时已经打开的店一起关掉 (the stores with something
    -- in use skipped, as the owner's switch would be)
    closed_off boolean NOT NULL DEFAULT false CHECK (closed OR NOT closed_off),
    updated_by bigint REFERENCES users(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE platform_features;
