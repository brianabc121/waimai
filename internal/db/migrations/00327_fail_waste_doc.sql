-- +goose Up
-- 送失败带回走报损 (docs/FAIL_WASTE_STATS_DESIGN.md §3, rule SB5): a failed
-- delivery closed writes a waste (报损单) of what came back, of the built-in
-- reason 送失败带回; what can still be sold goes back into stock instead.
ALTER TABLE waste_reasons DROP CONSTRAINT waste_reasons_code_check;
ALTER TABLE waste_reasons ADD CONSTRAINT waste_reasons_code_check CHECK (code IN ('expired', 'spoiled', 'botched', 'spilled',
    'staff_meal', 'tasting', 'use', 'other', 'failed_delivery'));
-- the merchants whose reasons were seeded already; the others get it with them
INSERT INTO waste_reasons (merchant_id, code, photo, wasted, sort)
    SELECT DISTINCT merchant_id, 'failed_delivery', false, true, 9 FROM waste_reasons
    ON CONFLICT (merchant_id, code) DO NOTHING;

-- the failed delivery such a waste came back with (one waste an order; not
-- order_id, which is a receipt's purchase order), and what of its goods was
-- wasted and put back: [{"name", "qty", "back"}]
ALTER TABLE stock_docs ADD COLUMN fail_order_id BIGINT REFERENCES orders(id);
ALTER TABLE stock_docs ADD COLUMN goods JSONB;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_fail_order CHECK (fail_order_id IS NULL OR kind = 'waste');
CREATE UNIQUE INDEX stock_docs_fail_order ON stock_docs (fail_order_id) WHERE fail_order_id IS NOT NULL;

-- every failed delivery (§4.3): a rider's (or the staff for one), a
-- courier's brought back. A delivery tried again keeps the one before here.
CREATE TABLE delivery_fails (
    id              BIGSERIAL PRIMARY KEY,
    branch_id       BIGINT NOT NULL REFERENCES branches(id),
    order_id        BIGINT NOT NULL REFERENCES orders(id),
    rider_id        BIGINT REFERENCES users(id),
    courier_job_id  BIGINT REFERENCES courier_jobs(id),
    code            TEXT NOT NULL DEFAULT '',
    words           TEXT NOT NULL DEFAULT '',
    by_id           BIGINT REFERENCES users(id),
    at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((rider_id IS NULL) <> (courier_job_id IS NULL))
);
CREATE INDEX delivery_fails_branch_at ON delivery_fails (branch_id, at);
CREATE INDEX delivery_fails_order ON delivery_fails (order_id);

-- +goose Down
DROP TABLE delivery_fails;
DROP INDEX stock_docs_fail_order;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_fail_order, DROP COLUMN goods, DROP COLUMN fail_order_id;
UPDATE waste_reasons SET code = NULL, name = '送失败带回' WHERE code = 'failed_delivery';
ALTER TABLE waste_reasons DROP CONSTRAINT waste_reasons_code_check;
ALTER TABLE waste_reasons ADD CONSTRAINT waste_reasons_code_check CHECK (code IN ('expired', 'spoiled', 'botched', 'spilled',
    'staff_meal', 'tasting', 'use', 'other'));
