-- +goose Up
-- 跑腿来取（docs/COURIER_PICKUP_DESIGN.md，brian 2026-12-31 选“全部按推荐落实”）:
-- an outside courier is booked first and written down on the order
-- (booked: the order stays at the counter, nothing is paid, the customer is
-- not told), and handed the bag when it comes (active, from handed_at: the
-- order is on the road and paid then, PS5). One courier at a time, booked
-- or on the way. Who pays its fee (v0.2, §14.1): the store in cash at the
-- counter, the store in the courier's app already, or the customer at the
-- door.
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_status_check;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_status_check
    CHECK (status IN ('booked', 'active', 'done', 'cancelled', 'failed'));
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_check;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_check CHECK ((status IN ('booked', 'active')) = (ended_at IS NULL));
ALTER TABLE courier_jobs
    ADD COLUMN handed_at TIMESTAMPTZ,
    ADD COLUMN handed_by BIGINT,
    ADD COLUMN fee_by TEXT NOT NULL DEFAULT 'store_cash' CHECK (fee_by IN ('store_cash', 'store_app', 'customer'));
-- every courier before this went with the order as it was written down
UPDATE courier_jobs SET handed_at = created_at, handed_by = created_by;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_booked
    CHECK (status <> 'booked' OR (handed_at IS NULL AND NOT paid_in AND cash = 0));
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_handed
    CHECK (status NOT IN ('active', 'done', 'failed') OR handed_at IS NOT NULL);
DROP INDEX courier_jobs_one_active;
CREATE UNIQUE INDEX courier_jobs_one_active ON courier_jobs (order_id) WHERE status IN ('booked', 'active');

-- +goose Down
DROP INDEX courier_jobs_one_active;
UPDATE courier_jobs SET status = 'cancelled', ended_at = now() WHERE status = 'booked';
CREATE UNIQUE INDEX courier_jobs_one_active ON courier_jobs (order_id) WHERE status = 'active';
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_handed, DROP CONSTRAINT courier_jobs_booked;
ALTER TABLE courier_jobs DROP COLUMN fee_by, DROP COLUMN handed_by, DROP COLUMN handed_at;
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_check;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_check CHECK ((status = 'active') = (ended_at IS NULL));
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_status_check;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_status_check
    CHECK (status IN ('active', 'done', 'cancelled', 'failed'));
