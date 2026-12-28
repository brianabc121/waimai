-- 审查 R13（main bea0966）第 6 批：黄页和汇率（docs/reviews/R13-bea0966.md 第 7.6 节）。

-- +goose Up

-- A directory entry's conversation is with the one who keeps it: another
-- keeper (claimed, or given back to its owner, HY43) has one of their own
-- (B52a-12, M3-8).
DROP INDEX deal_threads_yp;
CREATE UNIQUE INDEX deal_threads_yp ON deal_threads (yp_entry_id, customer_id, seller_id) WHERE kind = 'yp';

-- What an entry the platform folded was before: paused, or folded waiting on
-- its keeper; '' out (B52a-20).
ALTER TABLE yp_entries ADD COLUMN fold_from TEXT NOT NULL DEFAULT ''
    CHECK (fold_from IN ('', 'paused', 'stale', 'flags', 'unkept', 'store'));

-- A store that only lists homes, as store_hire says of one only hiring (B52b-16).
ALTER TABLE yp_entries ADD COLUMN store_homes BOOLEAN NOT NULL DEFAULT false;

-- 汇率: the hook was told of it (B53-3); a money added later whose five years
-- are still to be read (B53-2); when the history is read next after a failure
-- (B53-9).
ALTER TABLE fx_held ADD COLUMN told BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fx_currencies ADD COLUMN history_due BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fx_meta
    ADD COLUMN backfill_tries INT NOT NULL DEFAULT 0,
    ADD COLUMN backfill_next TIMESTAMPTZ NOT NULL DEFAULT '-infinity';

-- +goose Down
ALTER TABLE fx_meta DROP COLUMN backfill_next, DROP COLUMN backfill_tries;
ALTER TABLE fx_currencies DROP COLUMN history_due;
ALTER TABLE fx_held DROP COLUMN told;
ALTER TABLE yp_entries DROP COLUMN store_homes;
ALTER TABLE yp_entries DROP COLUMN fold_from;
DROP INDEX deal_threads_yp;
DELETE FROM deal_threads t WHERE t.kind = 'yp' AND EXISTS (SELECT 1 FROM deal_threads o
    WHERE o.kind = 'yp' AND o.yp_entry_id = t.yp_entry_id AND o.customer_id = t.customer_id AND o.id > t.id);
CREATE UNIQUE INDEX deal_threads_yp ON deal_threads (yp_entry_id, customer_id) WHERE kind = 'yp';
