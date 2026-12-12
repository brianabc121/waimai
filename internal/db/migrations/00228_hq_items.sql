-- +goose Up
-- Chain stores, second batch, first half (docs/CHAIN_DESIGN.md §7, Q5–Q9):
-- the head office's goods (总部商品库) and handing them down (下发).
--
-- A head office good is written once here; handing it down writes a copy into
-- each store's own menu (menu_items with hq_item_id), so the pricing engine,
-- the order snapshots, the kitchen, stock and the brand menus keep reading the
-- store's menu as before (Q5). The store's price is worked out when the good
-- is handed down: the head office's price, then the price plan of the store's
-- group (±%, rounded up, or a price written for the good), then the store's
-- own price within what the head office allows (rule LS1 of
-- docs/PRICING_CHECK.md §2.2h).

CREATE TABLE hq_categories (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    name         TEXT NOT NULL,
    name_en      TEXT NOT NULL DEFAULT '',
    sort         INT NOT NULL DEFAULT 0,
    archived     BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX hq_categories_merchant ON hq_categories (merchant_id);

CREATE TABLE hq_items (
    id                 BIGSERIAL PRIMARY KEY,
    merchant_id        BIGINT NOT NULL REFERENCES merchants(id),
    category_id        BIGINT NOT NULL REFERENCES hq_categories(id),
    code               TEXT NOT NULL DEFAULT '',
    name               TEXT NOT NULL,
    name_en            TEXT NOT NULL DEFAULT '',
    description        TEXT NOT NULL DEFAULT '',
    image_url          TEXT NOT NULL DEFAULT '',
    photos             JSONB NOT NULL DEFAULT '[]',
    details            TEXT NOT NULL DEFAULT '',
    needs_prep         BOOLEAN NOT NULL DEFAULT true,
    dine_in_available  BOOLEAN NOT NULL DEFAULT true,
    delivery_available BOOLEAN NOT NULL DEFAULT true,
    pickup_available   BOOLEAN NOT NULL DEFAULT true,
    -- its own option groups, as the store's item form writes them
    -- (OptionGroupInput); the item note is on every item anyway (Q64)
    groups             JSONB NOT NULL DEFAULT '[]',
    -- the head office's price, in the head office's currency: only stores
    -- with that currency take the good
    currency           TEXT NOT NULL,
    price              BIGINT NOT NULL CHECK (price >= 0),
    -- every store sells it at the head office's price (rice, bags)
    no_plan            BOOLEAN NOT NULL DEFAULT false,
    -- what a store may do with the price (§7.3): nothing, within ±range_bp of
    -- its plan price, anything
    price_rule         TEXT NOT NULL DEFAULT 'range' CHECK (price_rule IN ('locked', 'range', 'free')),
    range_bp           INT NOT NULL DEFAULT 1000 CHECK (range_bp BETWEEN 0 AND 9000),
    -- the stores must sell it: they cannot take it off sale (sold out is always theirs)
    must_sell          BOOLEAN NOT NULL DEFAULT false,
    -- the stores it is for: every store, or the groups and stores of hq_item_scopes
    scope_all          BOOLEAN NOT NULL DEFAULT true,
    sort               INT NOT NULL DEFAULT 0,
    archived           BOOLEAN NOT NULL DEFAULT false,
    changed_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at       TIMESTAMPTZ,
    updated_by         BIGINT REFERENCES users(id)
);
CREATE INDEX hq_items_merchant ON hq_items (merchant_id);

CREATE TABLE hq_item_scopes (
    hq_item_id  BIGINT NOT NULL REFERENCES hq_items(id) ON DELETE CASCADE,
    group_id    BIGINT REFERENCES store_groups(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    CHECK ((group_id IS NULL) <> (branch_id IS NULL))
);
CREATE UNIQUE INDEX hq_item_scopes_group ON hq_item_scopes (hq_item_id, group_id) WHERE group_id IS NOT NULL;
CREATE UNIQUE INDEX hq_item_scopes_branch ON hq_item_scopes (hq_item_id, branch_id) WHERE branch_id IS NOT NULL;

-- A price plan is a store group's: +15% for the airport stores, rounded up to
-- ₱5 (round_to in minor units, 1 = not rounded). A store in two groups with
-- plans takes the plan that comes first (sort). A good may have its own price
-- in a plan (price_plan_items), written instead of the percentage.
CREATE TABLE price_plans (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    group_id     BIGINT NOT NULL UNIQUE REFERENCES store_groups(id) ON DELETE CASCADE,
    pct_bp       INT NOT NULL DEFAULT 0 CHECK (pct_bp BETWEEN -9000 AND 100000),
    round_to     BIGINT NOT NULL DEFAULT 1 CHECK (round_to BETWEEN 1 AND 100000),
    sort         INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE price_plan_items (
    plan_id     BIGINT NOT NULL REFERENCES price_plans(id) ON DELETE CASCADE,
    hq_item_id  BIGINT NOT NULL REFERENCES hq_items(id) ON DELETE CASCADE,
    price       BIGINT NOT NULL CHECK (price >= 0),
    PRIMARY KEY (plan_id, hq_item_id)
);

-- A store's copy. plan_price is the price the head office handed down (after
-- the plan); local_price is the store's own, NULL when it sells at the plan
-- price; price = COALESCE(local_price, plan_price) (LS1). price_rule,
-- range_bp and must_sell are what the head office allowed when it handed the
-- good down.
ALTER TABLE menu_items
    ADD COLUMN hq_item_id  BIGINT REFERENCES hq_items(id),
    ADD COLUMN plan_price  BIGINT,
    ADD COLUMN local_price BIGINT,
    ADD COLUMN price_rule  TEXT CHECK (price_rule IN ('locked', 'range', 'free')),
    ADD COLUMN range_bp    INT,
    ADD COLUMN must_sell   BOOLEAN NOT NULL DEFAULT false;
CREATE UNIQUE INDEX menu_items_hq ON menu_items (branch_id, hq_item_id) WHERE hq_item_id IS NOT NULL;
-- LS1 held by the database whatever writes the row (the menu page, Excel, the
-- picture import, the platform): the price is the store's own or the plan
-- price, and the store's own is one the head office allows
-- (pricing.LocalPriceOK).
ALTER TABLE menu_items ADD CONSTRAINT menu_items_hq_price CHECK (hq_item_id IS NULL OR (
    plan_price IS NOT NULL AND price_rule IS NOT NULL AND range_bp IS NOT NULL
    AND price = COALESCE(local_price, plan_price)
    AND (local_price IS NULL
        OR price_rule = 'free' AND local_price >= 0
        OR price_rule = 'range' AND local_price * 10000 >= plan_price * (10000 - range_bp)
            AND local_price * 10000 <= plan_price * (10000 + range_bp))));

ALTER TABLE menu_categories ADD COLUMN hq_category_id BIGINT REFERENCES hq_categories(id);
CREATE UNIQUE INDEX menu_categories_hq ON menu_categories (branch_id, hq_category_id) WHERE hq_category_id IS NOT NULL;

-- Q6: stores may add goods of their own unless the boss says only the head office's
ALTER TABLE merchants
    ADD COLUMN local_items BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN items_published_at TIMESTAMPTZ;

-- Every hand-down (下发) and what it did at each store (§7.5). after holds what
-- the price was worked out from, so the check (LS1) can work it out again.
CREATE TABLE hq_publishes (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    by_user      BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    items        INT NOT NULL,
    stores       INT NOT NULL,
    lines        INT NOT NULL
);
CREATE INDEX hq_publishes_merchant ON hq_publishes (merchant_id, id DESC);
CREATE TABLE hq_publish_lines (
    id            BIGSERIAL PRIMARY KEY,
    publish_id    BIGINT NOT NULL REFERENCES hq_publishes(id) ON DELETE CASCADE,
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    hq_item_id    BIGINT NOT NULL REFERENCES hq_items(id),
    menu_item_id  BIGINT REFERENCES menu_items(id) ON DELETE SET NULL,
    action        TEXT NOT NULL CHECK (action IN ('add', 'link', 'update', 'off')),
    before        JSONB,
    after         JSONB
);
CREATE INDEX hq_publish_lines_publish ON hq_publish_lines (publish_id);
CREATE INDEX hq_publish_lines_item ON hq_publish_lines (menu_item_id, id DESC);

-- +goose Down
DROP TABLE hq_publish_lines;
DROP TABLE hq_publishes;
ALTER TABLE merchants DROP COLUMN local_items, DROP COLUMN items_published_at;
DROP INDEX menu_categories_hq;
ALTER TABLE menu_categories DROP COLUMN hq_category_id;
DROP INDEX menu_items_hq;
ALTER TABLE menu_items DROP CONSTRAINT menu_items_hq_price;
ALTER TABLE menu_items DROP COLUMN hq_item_id, DROP COLUMN plan_price, DROP COLUMN local_price,
    DROP COLUMN price_rule, DROP COLUMN range_bp, DROP COLUMN must_sell;
DROP TABLE price_plan_items;
DROP TABLE price_plans;
DROP TABLE hq_item_scopes;
DROP TABLE hq_items;
DROP TABLE hq_categories;
