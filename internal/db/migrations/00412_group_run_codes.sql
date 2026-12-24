-- +goose Up
-- 店铺拼单码 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31; batch 5b): one code a
-- brand, on a poster "扫码一起点" (the store's page ?start=<code>), and under
-- its receipts when the store turns that on. Scanned, the store's page opens
-- with 发起拼单, a customer's group order in no group. A new code puts the old
-- one out. What it brought: the scans by day, and the group orders started
-- from it (whether they were ordered is the group order's own).
ALTER TABLE brands ADD COLUMN run_code TEXT CHECK (run_code ~ '^[a-z0-9]{8}$'),
    ADD COLUMN run_code_receipt BOOLEAN NOT NULL DEFAULT false;
CREATE UNIQUE INDEX brands_run_code ON brands (run_code) WHERE run_code IS NOT NULL;

ALTER TABLE group_carts ADD COLUMN from_code BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX group_carts_from_code ON group_carts (brand_id, created_at) WHERE from_code;

CREATE TABLE group_run_code_days (
    brand_id BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    day      DATE NOT NULL,
    scans    INT NOT NULL DEFAULT 0 CHECK (scans >= 0),
    PRIMARY KEY (brand_id, day)
);

-- +goose Down
DROP TABLE group_run_code_days;
DROP INDEX group_carts_from_code;
ALTER TABLE group_carts DROP COLUMN from_code;
DROP INDEX brands_run_code;
ALTER TABLE brands DROP COLUMN run_code_receipt, DROP COLUMN run_code;
