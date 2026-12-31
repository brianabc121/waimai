-- +goose Up
-- 跑腿费店付现金（docs/COURIER_PICKUP_DESIGN.md §14.2–14.4，brian 2026-12-31
-- 选“全部按推荐（Q9–Q11）”）: what the store paid the courier in cash at the
-- counter as it handed over the bag (its fee, or what the courier kept of the
-- money for the door: the order is paid in full all the same, PS5), out of
-- the drawer on the day it was handed over; and what of it the courier gave
-- back when it came back with the order or was called off (Q11: it keeps its
-- fee unless the staff say less), into the drawer on that day.
ALTER TABLE courier_jobs
    ADD COLUMN fee_cash BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN fee_back BIGINT NOT NULL DEFAULT 0;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_fee_cash
    CHECK (fee_cash >= 0 AND fee_back >= 0 AND fee_back <= fee_cash
        AND (status <> 'booked' OR fee_cash = 0)
        AND (fee_back = 0 OR status IN ('failed', 'cancelled')));
CREATE INDEX courier_jobs_fee_paid ON courier_jobs (branch_id, handed_at) WHERE fee_cash > 0;

-- +goose Down
DROP INDEX courier_jobs_fee_paid;
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_fee_cash;
ALTER TABLE courier_jobs DROP COLUMN fee_back, DROP COLUMN fee_cash;
