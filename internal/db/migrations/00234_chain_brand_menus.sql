-- +goose Up
-- The head office's brand menus (docs/CHAIN_DESIGN.md §8.2, §24.12, rule LS13
-- of docs/PRICING_CHECK.md §2.2h). An outlet's brand menu is what it already
-- was (brand_items of the outlet's brands row, docs/MULTI_BRAND_DESIGN.md
-- §5); the head office may now write it once for the whole brand: it picks
-- head office goods, names them, gives them pictures and a brand price, and
-- hands the menu down. Each outlet's copy points at the store's own copy of
-- the good (menu_items.hq_item_id), so the pricing engine, the order
-- snapshots, the kitchen and the platforms keep reading brand_items as before.

-- The head office's draft: what the brand menu page edits.
ALTER TABLE chain_brands
    -- the head office writes the brand's menu (false: each outlet's own, as before)
    ADD COLUMN own_menu        BOOLEAN NOT NULL DEFAULT false,
    -- the outlets may add their store's own goods to it (Q6)
    ADD COLUMN outlet_local    BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN menu_changed_at TIMESTAMPTZ,
    -- the menu as it was last handed down (NULL: never): own_menu,
    -- outlet_local, categories and items, each item with the head office's
    -- brand price (NULL: the store's price)
    ADD COLUMN menu_live       JSONB,
    ADD COLUMN menu_published_at TIMESTAMPTZ;

CREATE TABLE hq_brand_categories (
    id              BIGSERIAL PRIMARY KEY,
    chain_brand_id  BIGINT NOT NULL REFERENCES chain_brands(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    name_en         TEXT NOT NULL DEFAULT '',
    sort            INT NOT NULL DEFAULT 0
);
CREATE INDEX hq_brand_categories_brand ON hq_brand_categories (chain_brand_id, sort);

CREATE TABLE hq_brand_items (
    chain_brand_id  BIGINT NOT NULL REFERENCES chain_brands(id) ON DELETE CASCADE,
    hq_item_id      BIGINT NOT NULL REFERENCES hq_items(id) ON DELETE CASCADE,
    category_id     BIGINT REFERENCES hq_brand_categories(id) ON DELETE SET NULL,
    -- empty: the good's own name, picture; NULL price: each store's price
    name            TEXT NOT NULL DEFAULT '',
    name_en         TEXT NOT NULL DEFAULT '',
    image_url       TEXT NOT NULL DEFAULT '',
    price           BIGINT CHECK (price >= 0),
    published       BOOLEAN NOT NULL DEFAULT true,
    sort            INT NOT NULL DEFAULT 0,
    PRIMARY KEY (chain_brand_id, hq_item_id)
);
CREATE INDEX hq_brand_items_item ON hq_brand_items (hq_item_id);

-- An outlet's rows the head office handed down: locked at the store. The
-- category keeps the head office's category it came from (no reference: the
-- draft may drop it before the next hand-down), so a hand-down updates it in
-- place and the store's own goods put in it stay there.
ALTER TABLE brand_categories ADD COLUMN hq_category_id BIGINT;
CREATE UNIQUE INDEX brand_categories_hq ON brand_categories (brand_id, hq_category_id) WHERE hq_category_id IS NOT NULL;

-- hq_price is the head office's brand price the row's price was worked out
-- from, pct_bp and round_to the price plan the store's copy of the good was
-- last handed down with (LS1); the database holds the sum (LS13), as
-- pricing.PlanPrice does it: up to a multiple of round_to, never below 0.
ALTER TABLE brand_items
    ADD COLUMN hq       BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN hq_price BIGINT,
    ADD COLUMN pct_bp   INT,
    ADD COLUMN round_to BIGINT;
ALTER TABLE brand_items ADD CONSTRAINT brand_items_hq_price CHECK (
    NOT hq AND hq_price IS NULL AND pct_bp IS NULL AND round_to IS NULL
    OR hq AND hq_price IS NULL AND price IS NULL AND pct_bp IS NULL AND round_to IS NULL
    OR hq AND hq_price >= 0 AND pct_bp IS NOT NULL AND round_to >= 1 AND price IS NOT NULL AND price = CASE
        WHEN hq_price * (10000 + pct_bp) <= 0 THEN 0
        ELSE (hq_price * (10000 + pct_bp) + 10000 * round_to - 1) / (10000 * round_to) * round_to END);

-- +goose Down
ALTER TABLE brand_items DROP CONSTRAINT brand_items_hq_price;
ALTER TABLE brand_items DROP COLUMN hq, DROP COLUMN hq_price, DROP COLUMN pct_bp, DROP COLUMN round_to;
DROP INDEX brand_categories_hq;
ALTER TABLE brand_categories DROP COLUMN hq_category_id;
DROP TABLE hq_brand_items;
DROP TABLE hq_brand_categories;
ALTER TABLE chain_brands DROP COLUMN own_menu, DROP COLUMN outlet_local, DROP COLUMN menu_changed_at,
    DROP COLUMN menu_live, DROP COLUMN menu_published_at;
