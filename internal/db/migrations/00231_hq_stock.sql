-- +goose Up
-- Chain stores, second batch, second half, part three (docs/CHAIN_DESIGN.md
-- §7.7): what the head office's goods take from stock (用料,
-- docs/INVENTORY_DESIGN.md §6), written at the head office and handed down
-- with the goods, locked at the stores. Stock items are the merchant's
-- already; how many a store has, takes in and counts stays the store's.
--
-- A good's 用料 is a part of the good (and of its versions, hq_publish_items):
-- {"mode": "" | "count" | "recipe", "stock_item_id": the stock item it is
-- sold by the piece as (0: the good's own, one for the whole chain), "lines":
-- its recipe (a spec is a choice of a head office 选规格 template), "choices":
-- its own rows for template choices}. A template choice's rows are the
-- template's.
ALTER TABLE hq_items ADD COLUMN stock JSONB NOT NULL DEFAULT '{}';
ALTER TABLE hq_option_template_items ADD COLUMN stock JSONB NOT NULL DEFAULT '[]';

-- the stock item a head office good sold by the piece is (its quantity is
-- each store's own), named as the good
ALTER TABLE stock_items ADD COLUMN for_hq_item BIGINT REFERENCES hq_items(id);
CREATE UNIQUE INDEX stock_items_for_hq_item ON stock_items (for_hq_item) WHERE for_hq_item IS NOT NULL;

-- what the head office handed down for a store's copy: '' (not from stock),
-- count, recipe. The store's own 仅剩 N 份 (its own stock item, for_item) may
-- stand over '' and, while the store does not manage inventory (the recipe is
-- not taken there), over recipe; then the recipe rows stay, for the day it
-- does.
ALTER TABLE menu_items ADD COLUMN hq_stock TEXT NOT NULL DEFAULT '' CHECK (hq_stock IN ('', 'count', 'recipe'));

-- +goose Down
ALTER TABLE menu_items DROP COLUMN hq_stock;
DROP INDEX stock_items_for_hq_item;
ALTER TABLE stock_items DROP COLUMN for_hq_item;
ALTER TABLE hq_option_template_items DROP COLUMN stock;
ALTER TABLE hq_items DROP COLUMN stock;
