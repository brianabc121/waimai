-- +goose Up
-- 竞价推广第二批下（docs/MALL_ADS_DESIGN.md §18.3，TG42）：推广金不够付一次
-- 点击（计划停了）、不到三天的预算时，告诉店主一次；钱回到线上以后删掉这一
-- 行，下次不够再说。只是记“说过了”，不动钱。
CREATE TABLE tg_tells (
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    currency    TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('out', 'low')),
    available   BIGINT NOT NULL,
    told_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, currency, kind)
);

-- +goose Down
DROP TABLE tg_tells;
