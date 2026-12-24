-- +goose Up
-- 用户等级第三批（docs/USER_LEVEL_DESIGN.md 第 8.2 节，DJ35）：等级券。
-- 升级券、每月券就是平台券：每个国家各一个批次（来源 level_up、
-- level_month），面额和门槛在每张券自己身上（按等级不一样），批次只管
-- 统计和开关。level_grants 记谁、哪一级或哪个月拿过，防重复发。

-- 来源清单别的功能也会加：在现有清单上添，不整个重写。
-- +goose StatementBegin
DO $$
DECLARE def TEXT;
BEGIN
    SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint
        WHERE conname = 'coupon_batches_source_check' AND conrelid = 'coupon_batches'::regclass;
    IF def NOT LIKE '%level_up%' THEN
        ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_source_check;
        EXECUTE 'ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_source_check '
            || replace(def, 'ARRAY[', 'ARRAY[''level_up''::text, ''level_month''::text, ');
    END IF;
END $$;
-- +goose StatementEnd

-- 一个国家一种等级券只有一个批次
CREATE UNIQUE INDEX coupon_batches_level ON coupon_batches (country_code, source) WHERE source IN ('level_up', 'level_month');

CREATE TABLE level_grants (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('up', 'month')),
    -- 为哪一级发的
    level       INT NOT NULL CHECK (level > 1),
    -- 每月券：那个月的 1 号（马尼拉）；升级券没有
    month       DATE,
    coupon_id   BIGINT NOT NULL REFERENCES customer_coupons(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((kind = 'month') = (month IS NOT NULL))
);
-- 同一级的升级券一辈子一张；每月券一个月一张
CREATE UNIQUE INDEX level_grants_up ON level_grants (customer_id, level) WHERE kind = 'up';
CREATE UNIQUE INDEX level_grants_month ON level_grants (customer_id, month) WHERE kind = 'month';
CREATE INDEX level_grants_coupon ON level_grants (coupon_id);

-- 每月券在当月第一次每日计算（和 1 号的复核）之后发，一个月一次
ALTER TABLE level_runs DROP CONSTRAINT level_runs_kind_check;
ALTER TABLE level_runs ADD CONSTRAINT level_runs_kind_check CHECK (kind IN ('daily', 'review', 'manual', 'coupons'));
ALTER TABLE level_runs ADD COLUMN coupons INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE level_runs DROP COLUMN coupons;
DELETE FROM level_runs WHERE kind = 'coupons';
ALTER TABLE level_runs DROP CONSTRAINT level_runs_kind_check;
ALTER TABLE level_runs ADD CONSTRAINT level_runs_kind_check CHECK (kind IN ('daily', 'review', 'manual'));
DROP TABLE level_grants;
DROP INDEX coupon_batches_level;
-- 发出去的券留着（可能已经用在订单上），批次改成手动发的、已结束
UPDATE coupon_batches SET source = 'manual', status = 'ended' WHERE source IN ('level_up', 'level_month');
UPDATE customer_coupons SET source = 'manual' WHERE source IN ('level_up', 'level_month');
-- +goose StatementBegin
DO $$
DECLARE def TEXT;
BEGIN
    SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint
        WHERE conname = 'coupon_batches_source_check' AND conrelid = 'coupon_batches'::regclass;
    ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_source_check;
    EXECUTE 'ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_source_check '
        || replace(def, '''level_up''::text, ''level_month''::text, ', '');
END $$;
-- +goose StatementEnd
