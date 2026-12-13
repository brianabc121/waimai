-- +goose Up
-- 常报的 (docs/INVENTORY_FORM_DESIGN.md §8): what a store's manager pins to
-- the first cells of a write-off, a stock item or a product (员工餐 …), in
-- their order; the rest of the 8 cells are what the store wrote off most
-- in the last 30 days.
CREATE TABLE waste_pins (
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    sort          INT NOT NULL,
    stock_item_id BIGINT REFERENCES stock_items(id) ON DELETE CASCADE,
    item_id       BIGINT REFERENCES menu_items(id) ON DELETE CASCADE,
    CHECK ((stock_item_id IS NULL) <> (item_id IS NULL)),
    PRIMARY KEY (branch_id, sort)
);
CREATE UNIQUE INDEX waste_pins_stock ON waste_pins (branch_id, stock_item_id) WHERE stock_item_id IS NOT NULL;
CREATE UNIQUE INDEX waste_pins_item ON waste_pins (branch_id, item_id) WHERE item_id IS NOT NULL;

-- +goose Down
DROP TABLE waste_pins;
