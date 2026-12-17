-- +goose Up
-- The store's daily number (docs/ORDER_SEQ_DESIGN.md §6): every goods order
-- of a store, whatever its brand or type, takes the next number of the day
-- when the store takes it on (#1, #2, …), and the count starts again at the
-- store's reset time. day_seq is the number, seq_day the business day it
-- belongs to (the day the order starts being made); both stay empty until
-- the store takes the order on, and for service and parcel orders. A store
-- never has two of one number on a day.
ALTER TABLE orders ADD COLUMN day_seq INT, ADD COLUMN seq_day DATE,
    ADD CONSTRAINT orders_day_seq_whole CHECK ((day_seq IS NULL) = (seq_day IS NULL) AND (day_seq IS NULL OR day_seq > 0)),
    ADD CONSTRAINT orders_day_seq_goods CHECK (day_seq IS NULL OR kind = 'goods');
CREATE UNIQUE INDEX orders_day_seq ON orders (branch_id, seq_day, day_seq) WHERE day_seq IS NOT NULL;

-- The number part of the order number on the pickup screen collided across
-- types (DineIn-5, Hippo-5, Online-5): the daily number takes its place
-- everywhere (§6; not launched, nothing kept).
ALTER TABLE orders DROP COLUMN pickup_code;

-- A new reset time takes effect from the next business day (§4.3):
-- day_reset_next from day_reset_from on, day_reset_time until then.
ALTER TABLE branches ADD COLUMN day_reset_next TEXT, ADD COLUMN day_reset_from DATE,
    ADD CONSTRAINT branches_day_reset_next CHECK ((day_reset_next IS NULL) = (day_reset_from IS NULL));

-- branch_biz_day is the store's business day at t, as Branch.businessDay()
-- has it: before the reset time it is still the day before; a reset time
-- set for later applies from day_reset_from at its own time.
CREATE FUNCTION branch_biz_day(bid BIGINT, t TIMESTAMPTZ) RETURNS DATE LANGUAGE sql STABLE AS $f$
    SELECT CASE
        WHEN b.day_reset_from IS NULL THEN ((t AT TIME ZONE b.timezone) - b.day_reset_time::interval)::date
        WHEN (t AT TIME ZONE b.timezone) >= b.day_reset_from + b.day_reset_next::interval
            THEN ((t AT TIME ZONE b.timezone) - b.day_reset_next::interval)::date
        ELSE LEAST(((t AT TIME ZONE b.timezone) - b.day_reset_time::interval)::date, b.day_reset_from - 1)
    END
    FROM branches b WHERE b.id = bid
$f$;

-- +goose Down
DROP FUNCTION branch_biz_day(BIGINT, TIMESTAMPTZ);
UPDATE branches SET day_reset_time = day_reset_next WHERE day_reset_next IS NOT NULL;
ALTER TABLE branches DROP COLUMN day_reset_from, DROP COLUMN day_reset_next;
ALTER TABLE orders ADD COLUMN pickup_code TEXT NOT NULL DEFAULT '';
UPDATE orders SET pickup_code = COALESCE(day_seq::text, '');
ALTER TABLE orders ALTER COLUMN pickup_code DROP DEFAULT;
DROP INDEX orders_day_seq;
ALTER TABLE orders DROP COLUMN seq_day, DROP COLUMN day_seq;
