-- +goose Up
-- "怎么做" on a checklist item (docs/CHECKLIST_DESIGN.md §5.4, Q20): a
-- training manual of the merchant's hung on the item, the whole of it or one
-- of its steps (a step keeps its id from draft to publication). Staff who do
-- the item open it from the item, where they may read the manual.
ALTER TABLE checklist_items ADD COLUMN manual_id BIGINT REFERENCES training_manuals(id) ON DELETE SET NULL,
    ADD COLUMN manual_step BIGINT;
CREATE INDEX checklist_items_manual ON checklist_items (manual_id) WHERE manual_id IS NOT NULL;

-- +goose Down
DROP INDEX checklist_items_manual;
ALTER TABLE checklist_items DROP COLUMN manual_step, DROP COLUMN manual_id;
