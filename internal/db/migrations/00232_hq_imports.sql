-- +goose Up
-- Chain stores, second batch, second half, part four (docs/CHAIN_DESIGN.md
-- §7.1, §24.8): the head office's goods by Excel. An import of the head
-- office is a menu_imports row like a store's, kept with the head office's
-- first store (as its pictures are, App.HQMediaStore) and marked with the
-- merchant; it writes hq_items, never a store's menu, and a store's own import
-- pages do not show it.
ALTER TABLE menu_imports ADD COLUMN hq_merchant_id BIGINT REFERENCES merchants(id);
CREATE INDEX menu_imports_hq ON menu_imports (hq_merchant_id, id DESC) WHERE hq_merchant_id IS NOT NULL;

-- +goose Down
DROP INDEX menu_imports_hq;
ALTER TABLE menu_imports DROP COLUMN hq_merchant_id;
