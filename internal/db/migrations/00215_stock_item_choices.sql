-- +goose Up
-- Inventory, first batch, last part (docs/INVENTORY_DESIGN.md §5.5, §6.1,
-- §6.2, §7.1): an item's own 用料 for a template choice, in place of the
-- template's (个别商品单独改, as an item's own price of a choice); barcodes;
-- and a service's consumables, taken when it is paid (no new table: a
-- service item takes its recipe like goods, at checkout).

-- a row of an item's own: item_id set; the template's: item_id NULL
ALTER TABLE option_stock_lines ADD COLUMN item_id BIGINT REFERENCES menu_items(id) ON DELETE CASCADE;
ALTER TABLE option_stock_lines DROP CONSTRAINT option_stock_lines_template_item_id_stock_item_id_key;
CREATE UNIQUE INDEX option_stock_lines_one ON option_stock_lines (template_item_id, COALESCE(item_id, 0), stock_item_id);
CREATE INDEX option_stock_lines_item ON option_stock_lines (item_id) WHERE item_id IS NOT NULL;

-- the item takes its own rows for the choice, maybe none at all
CREATE TABLE item_choice_stock (
    item_id           BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    template_item_id  BIGINT NOT NULL REFERENCES option_template_items(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, template_item_id)
);

-- barcodes (§5.5): a product may have several; a packing unit its own (扫箱码
-- 就是 1 箱). One code is one thing in a merchant.
CREATE TABLE stock_barcodes (
    id             BIGSERIAL PRIMARY KEY,
    merchant_id    BIGINT NOT NULL REFERENCES merchants(id),
    code           TEXT NOT NULL CHECK (code ~ '^[0-9A-Za-z.-]{4,32}$'),
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    unit_id        BIGINT REFERENCES stock_units(id) ON DELETE CASCADE,
    UNIQUE (merchant_id, code)
);
CREATE INDEX stock_barcodes_item ON stock_barcodes (stock_item_id);

-- +goose Down
DROP TABLE stock_barcodes;
DROP TABLE item_choice_stock;
DELETE FROM option_stock_lines WHERE item_id IS NOT NULL;
DROP INDEX option_stock_lines_item;
DROP INDEX option_stock_lines_one;
ALTER TABLE option_stock_lines ADD CONSTRAINT option_stock_lines_template_item_id_stock_item_id_key UNIQUE (template_item_id, stock_item_id);
ALTER TABLE option_stock_lines DROP COLUMN item_id;
