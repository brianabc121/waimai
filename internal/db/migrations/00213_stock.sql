-- +goose Up
-- Inventory (docs/INVENTORY_DESIGN.md), the first batch: stock items, their
-- units, categories and places; what each store has of them and what it
-- is worth (moving average cost); every change as an append-only move; how
-- an item is taken from stock when it is sold (not at all, by the piece, or
-- by its recipe, with the specs, the choices and semi-finished items); and
-- direct receipts (RK-). The old "限量库存" (menu_items.stock_qty) is
-- replaced by an item taken by the piece (§6.4): nothing is carried over,
-- the project has not launched.
--
-- Quantities are thousandths of the item's base unit (1 g is 1000);
-- amounts are cents. Nothing here writes an order's amounts (KC7).

ALTER TABLE menu_items DROP COLUMN stock_qty;

-- a store's inventory settings (§5.4, §8)
CREATE TABLE inventory_settings (
    branch_id   BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    -- the store manages inventory (Q2): recipes are taken from stock. A store
    -- that has not turned it on still has items limited by the piece (§6.4).
    enabled     BOOLEAN NOT NULL DEFAULT false,
    enabled_at  TIMESTAMPTZ,
    -- customers see "仅剩 N 份" from this many down; 0 never
    left_hint   INT NOT NULL DEFAULT 5 CHECK (left_hint BETWEEN 0 AND 99),
    updated_by  BIGINT REFERENCES users(id),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- the merchant's own categories (§5.3)
CREATE TABLE stock_categories (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    sort         INT NOT NULL DEFAULT 0,
    archived     BOOLEAN NOT NULL DEFAULT false,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stock_categories_merchant ON stock_categories (merchant_id);

-- what a merchant keeps (§5.1): shared by its stores
CREATE TABLE stock_items (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    -- raw 原料, pack 包材, semi 半成品, product 成品, supply 耗材
    class         TEXT NOT NULL CHECK (class IN ('raw', 'pack', 'semi', 'product', 'supply')),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    category_id   BIGINT REFERENCES stock_categories(id),
    -- the base unit: a code of the common ones (g, kg, ml, l, pc, ...) or the
    -- merchant's own word
    unit          TEXT NOT NULL CHECK (length(unit) BETWEEN 1 AND 12),
    -- a semi-finished item: taken from its parts when sold (expand), or kept
    -- in stock and made in batches (stock, the fourth batch); batch_qty is
    -- what one batch makes
    semi_mode     TEXT NOT NULL DEFAULT 'expand' CHECK (semi_mode IN ('expand', 'stock')),
    batch_qty     BIGINT NOT NULL DEFAULT 0 CHECK (batch_qty >= 0),
    -- "卖完就停" for a store that has not set its own (Q7): on for products
    stop_default  BOOLEAN NOT NULL DEFAULT false,
    -- made for an item taken by the piece (§6.1): renamed with it
    for_item      BIGINT REFERENCES menu_items(id),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    archived      BOOLEAN NOT NULL DEFAULT false,
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stock_items_merchant ON stock_items (merchant_id, archived);
CREATE UNIQUE INDEX stock_items_for_item ON stock_items (for_item) WHERE for_item IS NOT NULL;

-- packing units (§5.2): 盒 = 1,000 ml, 箱 = 12 盒
CREATE TABLE stock_units (
    id             BIGSERIAL PRIMARY KEY,
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    name           TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 12),
    -- how many thousandths of the base unit one of it is
    factor         BIGINT NOT NULL CHECK (factor > 0),
    buy_default    BOOLEAN NOT NULL DEFAULT false,
    sort           INT NOT NULL DEFAULT 0
);
CREATE INDEX stock_units_item ON stock_units (stock_item_id);

-- a semi-finished item's recipe (§6.3): one batch of batch_qty takes these
CREATE TABLE stock_semi_parts (
    semi_id   BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    part_id   BIGINT NOT NULL REFERENCES stock_items(id),
    qty       BIGINT NOT NULL CHECK (qty > 0),
    sort      INT NOT NULL DEFAULT 0,
    PRIMARY KEY (semi_id, part_id),
    CHECK (semi_id <> part_id)
);

-- where things are kept in a store (§5.3), in the order of a count
CREATE TABLE stock_places (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    sort       INT NOT NULL DEFAULT 0,
    archived   BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX stock_places_branch ON stock_places (branch_id);

-- one store's book of one stock item (§5.4, §14.1). qty and amount change
-- only with a move (the trigger below); the rest is the store's settings.
CREATE TABLE stock_levels (
    branch_id      BIGINT NOT NULL REFERENCES branches(id),
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    qty            BIGINT NOT NULL DEFAULT 0,
    amount         BIGINT NOT NULL DEFAULT 0,
    -- the last purchase: last_amt for last_qty (prices a book below zero)
    last_amt       BIGINT NOT NULL DEFAULT 0,
    last_qty       BIGINT NOT NULL DEFAULT 0 CHECK (last_qty >= 0),
    -- remind below this (a quantity, or so many days of use); fill up to par
    alert_qty      BIGINT CHECK (alert_qty >= 0),
    alert_days     INT CHECK (alert_days BETWEEN 1 AND 60),
    par_qty        BIGINT CHECK (par_qty >= 0),
    par_days       INT CHECK (par_days BETWEEN 1 AND 90),
    -- 卖完就停 (Q7); NULL: the item's default
    stop           BOOLEAN,
    -- a stock item of the merchant this store does not use
    unused         BOOLEAN NOT NULL DEFAULT false,
    places         BIGINT[] NOT NULL DEFAULT '{}',
    -- 每天开店自动补到 N 份 (今日限量, §6.4)
    refill_to      BIGINT CHECK (refill_to >= 0),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, stock_item_id)
);
CREATE INDEX stock_levels_item ON stock_levels (stock_item_id);

-- documents (§9.3 and the later batches): RK- receipts first
CREATE TABLE stock_docs (
    id             BIGSERIAL PRIMARY KEY,
    branch_id      BIGINT NOT NULL REFERENCES branches(id),
    kind           TEXT NOT NULL CHECK (kind IN ('receive')),
    seq            INT NOT NULL,
    status         TEXT NOT NULL DEFAULT 'posted' CHECK (status IN ('posted', 'voided')),
    -- who it came from (a supplier of the third batch, or just a name)
    supplier_name  TEXT NOT NULL DEFAULT '' CHECK (length(supplier_name) <= 60),
    note           TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    total          BIGINT NOT NULL DEFAULT 0,
    idem           TEXT UNIQUE,
    created_by     BIGINT REFERENCES users(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, kind, seq)
);

CREATE TABLE stock_doc_lines (
    id             BIGSERIAL PRIMARY KEY,
    doc_id         BIGINT NOT NULL REFERENCES stock_docs(id),
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    -- as typed: so many of a unit (12 盒), its name then, and in base units
    unit_id        BIGINT REFERENCES stock_units(id),
    unit_name      TEXT NOT NULL DEFAULT '',
    unit_qty       BIGINT NOT NULL,
    qty            BIGINT NOT NULL,
    amount         BIGINT NOT NULL,
    sort           INT NOT NULL DEFAULT 0
);
CREATE INDEX stock_doc_lines_doc ON stock_doc_lines (doc_id);

-- every change of a book (KC1): appended, never changed. kind:
--   receive 入库, sale 销售出库, sale_back 销售冲回, void_waste 退货损耗,
--   adjust 改数量 (限量 set by hand, a count of the later batch), cost_adjust
--   成本补差 (qty 0), refill 今日备货
CREATE TABLE stock_moves (
    id             BIGSERIAL PRIMARY KEY,
    branch_id      BIGINT NOT NULL REFERENCES branches(id),
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    kind           TEXT NOT NULL CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
                       'cost_adjust', 'refill')),
    qty            BIGINT NOT NULL,
    amount         BIGINT NOT NULL,
    -- what an order took: the line, and how many portions it had then
    order_id       BIGINT,
    order_item_id  BIGINT,
    portions       INT,
    doc_id         BIGINT REFERENCES stock_docs(id),
    -- 仍然卖: sold past an empty book of a 卖完就停 item, by whom (KC8)
    forced         BOOLEAN NOT NULL DEFAULT false,
    user_id        BIGINT REFERENCES users(id),
    note           TEXT NOT NULL DEFAULT '',
    idem           TEXT UNIQUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX stock_moves_level ON stock_moves (branch_id, stock_item_id, id);
CREATE INDEX stock_moves_line ON stock_moves (order_item_id) WHERE order_item_id IS NOT NULL;
CREATE INDEX stock_moves_order ON stock_moves (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX stock_moves_branch_time ON stock_moves (branch_id, created_at);

-- +goose StatementBegin
CREATE FUNCTION stock_moves_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'stock moves are never changed: post a new one (KC1)';
END $$;
-- +goose StatementEnd
CREATE TRIGGER stock_moves_frozen BEFORE UPDATE OR DELETE ON stock_moves
    FOR EACH ROW EXECUTE FUNCTION stock_moves_frozen();

-- a move changes the book: the only way qty and amount change (KC2, KC3)
-- +goose StatementBegin
CREATE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM set_config('stock.posting', 'on', true);
    INSERT INTO stock_levels AS l (branch_id, stock_item_id, qty, amount, last_amt, last_qty)
    VALUES (NEW.branch_id, NEW.stock_item_id, NEW.qty, NEW.amount,
        CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.amount ELSE 0 END,
        CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.qty ELSE 0 END)
    ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET
        qty = l.qty + NEW.qty,
        amount = l.amount + NEW.amount,
        last_amt = CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.amount ELSE l.last_amt END,
        last_qty = CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.qty ELSE l.last_qty END,
        updated_at = now();
    PERFORM set_config('stock.posting', 'off', true);
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER stock_moves_post AFTER INSERT ON stock_moves
    FOR EACH ROW EXECUTE FUNCTION stock_moves_post();

-- +goose StatementBegin
CREATE FUNCTION stock_levels_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('stock.posting', true) IS DISTINCT FROM 'on' THEN
        IF TG_OP = 'INSERT' AND (NEW.qty <> 0 OR NEW.amount <> 0 OR NEW.last_amt <> 0 OR NEW.last_qty <> 0) THEN
            RAISE EXCEPTION 'a book starts empty: post a move (KC2)';
        END IF;
        IF TG_OP = 'UPDATE' AND (NEW.qty <> OLD.qty OR NEW.amount <> OLD.amount
                OR NEW.last_amt <> OLD.last_amt OR NEW.last_qty <> OLD.last_qty) THEN
            RAISE EXCEPTION 'a book changes only with a move (KC2)';
        END IF;
        IF TG_OP = 'DELETE' THEN
            RAISE EXCEPTION 'a book is never deleted';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER stock_levels_guard BEFORE INSERT OR UPDATE OR DELETE ON stock_levels
    FOR EACH ROW EXECUTE FUNCTION stock_levels_guard();

-- how an item is taken from stock (§6.1); no row: not at all
CREATE TABLE menu_item_stock (
    item_id        BIGINT PRIMARY KEY REFERENCES menu_items(id) ON DELETE CASCADE,
    mode           TEXT NOT NULL CHECK (mode IN ('count', 'recipe')),
    -- by the piece: the stock item it is
    stock_item_id  BIGINT REFERENCES stock_items(id),
    updated_by     BIGINT REFERENCES users(id),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((mode = 'count') = (stock_item_id IS NOT NULL))
);
CREATE INDEX menu_item_stock_stock ON menu_item_stock (stock_item_id);

-- an item's recipe (§6.2): per portion, for one spec (a choice of a "选规格"
-- template) or for every spec (NULL); channel: '' always, takeout
-- (delivery and pickup), dine_in
CREATE TABLE recipe_lines (
    id             BIGSERIAL PRIMARY KEY,
    item_id        BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    spec_id        BIGINT REFERENCES option_template_items(id) ON DELETE CASCADE,
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    qty            BIGINT NOT NULL CHECK (qty >= 0),
    -- 出成率: the net quantity it is for and the yield, kept to change later
    yield_pct      INT CHECK (yield_pct BETWEEN 1 AND 100),
    channel        TEXT NOT NULL DEFAULT '' CHECK (channel IN ('', 'takeout', 'dine_in')),
    sort           INT NOT NULL DEFAULT 0,
    UNIQUE NULLS NOT DISTINCT (item_id, stock_item_id, spec_id)
);
CREATE INDEX recipe_lines_stock ON recipe_lines (stock_item_id);

-- what a template's choice does to the recipe (§6.2): add (加珍珠 +40 g, by
-- the portions chosen) or adjust the row the recipe has (少糖 −50%)
CREATE TABLE option_stock_lines (
    id                BIGSERIAL PRIMARY KEY,
    template_item_id  BIGINT NOT NULL REFERENCES option_template_items(id) ON DELETE CASCADE,
    stock_item_id     BIGINT NOT NULL REFERENCES stock_items(id),
    mode              TEXT NOT NULL CHECK (mode IN ('add', 'adjust')),
    qty               BIGINT NOT NULL DEFAULT 0 CHECK (qty >= 0),
    pct               INT NOT NULL DEFAULT 0 CHECK (pct BETWEEN -100 AND 100),
    channel           TEXT NOT NULL DEFAULT '' CHECK (channel IN ('', 'takeout', 'dine_in')),
    UNIQUE (template_item_id, stock_item_id)
);
CREATE INDEX option_stock_lines_stock ON option_stock_lines (stock_item_id);

-- +goose Down
DROP TABLE option_stock_lines;
DROP TABLE recipe_lines;
DROP TABLE menu_item_stock;
DROP TABLE stock_moves;
DROP FUNCTION stock_moves_post;
DROP FUNCTION stock_moves_frozen;
DROP TABLE stock_doc_lines;
DROP TABLE stock_docs;
DROP TABLE stock_levels;
DROP FUNCTION stock_levels_guard;
DROP TABLE stock_places;
DROP TABLE stock_semi_parts;
DROP TABLE stock_units;
DROP TABLE stock_items;
DROP TABLE stock_categories;
DROP TABLE inventory_settings;
ALTER TABLE menu_items ADD COLUMN stock_qty INT CHECK (stock_qty IS NULL OR stock_qty >= 0);
