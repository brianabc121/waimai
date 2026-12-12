-- +goose Up
-- Writing stock documents on a computer (docs/INVENTORY_FORM_DESIGN.md §14.4,
-- Q26; the second batch): a stock item may have a code of the merchant's
-- own (编号), found by in the grid's stock item cell, on Excel sheets and
-- when rows are pasted; no two stock items of a merchant have the same one
-- (letters in either case are the same). The items this store wrote on its
-- documents in the last 30 days come first in the grid's list, found by
-- the store and the time.
ALTER TABLE stock_items ADD COLUMN code TEXT NOT NULL DEFAULT '' CHECK (length(code) <= 20 AND code = btrim(code));
CREATE UNIQUE INDEX stock_items_code ON stock_items (merchant_id, lower(code)) WHERE code <> '';
CREATE INDEX stock_docs_branch_time ON stock_docs (branch_id, created_at);

-- +goose Down
DROP INDEX stock_docs_branch_time;
DROP INDEX stock_items_code;
ALTER TABLE stock_items DROP COLUMN code;
