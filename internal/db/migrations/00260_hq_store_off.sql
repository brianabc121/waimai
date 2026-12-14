-- +goose Up
-- The head office takes its goods off sale at some stores (在门店下架) and
-- back (在门店上架): docs/BULK_OFFSALE_DESIGN.md §6.3, brian chose Q1–Q8 A on
-- 2026-12-14. hq_off is kept by the store's copy of the good: off sale at
-- once, the store cannot put it on sale itself, a hand-down keeps it off
-- (must-sell goods too). hq_off_prev is whether the store had it on sale
-- before, for putting it back as it was. A store opened later gets the good
-- on sale as usual.
ALTER TABLE menu_items
    ADD COLUMN hq_off      BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN hq_off_prev BOOLEAN,
    ADD COLUMN hq_off_at   TIMESTAMPTZ,
    ADD COLUMN hq_off_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD CONSTRAINT menu_items_hq_off CHECK (NOT hq_off OR (hq_item_id IS NOT NULL AND NOT published AND hq_off_prev IS NOT NULL));

-- the records (下发记录) keep these next to the hand-downs: kind says which,
-- the lines say which store's good and whether it was on sale before
ALTER TABLE hq_publishes
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'publish' CHECK (kind IN ('publish', 'store_off', 'store_on'));
ALTER TABLE hq_publish_lines DROP CONSTRAINT hq_publish_lines_action_check;
ALTER TABLE hq_publish_lines ADD CONSTRAINT hq_publish_lines_action_check
    CHECK (action IN ('add', 'link', 'update', 'off', 'store_off', 'store_on'));

-- +goose Down
DELETE FROM hq_publishes WHERE kind <> 'publish';
ALTER TABLE hq_publish_lines DROP CONSTRAINT hq_publish_lines_action_check;
ALTER TABLE hq_publish_lines ADD CONSTRAINT hq_publish_lines_action_check CHECK (action IN ('add', 'link', 'update', 'off'));
ALTER TABLE hq_publishes DROP COLUMN kind;
ALTER TABLE menu_items DROP CONSTRAINT menu_items_hq_off, DROP COLUMN hq_off_by, DROP COLUMN hq_off_at,
    DROP COLUMN hq_off_prev, DROP COLUMN hq_off;
