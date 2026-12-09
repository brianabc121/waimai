-- +goose Up
-- Inventory, second batch, second part (docs/INVENTORY_DESIGN.md §10, §27.7):
-- a checklist item proven by stock. "count" (收档盘点): the item opens the
-- store's count sheet of that name ('' any sheet), and handing the count in
-- ticks it; "receive" (收货): taking goods in ticks it. The checklist is the
-- merchant's and runs in several stores, so a sheet is found by its name, as
-- the checklist finds a post by its name. A mark keeps the document that
-- ticked it.
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_method_check;
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_method_check
    CHECK (method IN ('tick', 'photo', 'text', 'number', 'okfail', 'scan', 'count', 'receive'));
ALTER TABLE checklist_items ADD COLUMN count_sheet TEXT NOT NULL DEFAULT '' CHECK (length(count_sheet) <= 40);
ALTER TABLE checklist_marks ADD COLUMN stock_doc_id BIGINT REFERENCES stock_docs(id) ON DELETE SET NULL;
CREATE INDEX checklist_marks_stock_open ON checklist_marks (method) WHERE status = 'todo' AND method IN ('count', 'receive');

-- +goose Down
DROP INDEX checklist_marks_stock_open;
ALTER TABLE checklist_marks DROP COLUMN stock_doc_id;
ALTER TABLE checklist_items DROP COLUMN count_sheet;
UPDATE checklist_items SET method = 'tick' WHERE method IN ('count', 'receive');
UPDATE checklist_marks SET method = 'tick' WHERE method IN ('count', 'receive');
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_method_check;
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_method_check
    CHECK (method IN ('tick', 'photo', 'text', 'number', 'okfail', 'scan'));
