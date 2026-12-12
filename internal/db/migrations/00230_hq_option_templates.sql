-- +goose Up
-- Chain stores, second batch, second half, part two (docs/CHAIN_DESIGN.md
-- §7.6): the head office's option templates (选项模板: specs, things to add,
-- flavours, docs/OPTION_TEMPLATE_DESIGN.md), put on its goods and handed down
-- with them.
--
-- A store gets its own copy of each head office template its goods use
-- (option_templates.hq_template_id, the choices by hq_item_id): locked at the
-- store but for choices sold out, which are the store's. A good's own price
-- of a choice, or a choice left off it (单品改价, OPTION_TEMPLATE §6), is
-- written at the head office (hq_items.option_prices) and goes down as the
-- store good's override with the head office's price kept (hq_price); the
-- store may sell the choice at its own price (local_price) only as the good's
-- price rule lets it (§7.3: never when locked, within ±range of the head
-- office's price, or any): rule LS9 of docs/PRICING_CHECK.md §2.2h.
CREATE TABLE hq_option_templates (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    purpose     TEXT NOT NULL CHECK (purpose IN ('spec', 'addon', 'flavor')),
    name        TEXT NOT NULL,
    title       TEXT NOT NULL,
    title_en    TEXT NOT NULL DEFAULT '',
    icon        TEXT NOT NULL DEFAULT '',
    min_select  INT NOT NULL DEFAULT 0 CHECK (min_select >= 0),
    max_select  INT NOT NULL DEFAULT 0 CHECK (max_select >= 0),
    allow_qty   BOOLEAN NOT NULL DEFAULT false,
    priced      BOOLEAN NOT NULL DEFAULT false,
    timed       BOOLEAN NOT NULL DEFAULT false,
    sort        INT NOT NULL DEFAULT 0,
    -- taken out (删除): the goods stop using it; the stores' copies go at
    -- the next hand-down of the goods that used it
    archived    BOOLEAN NOT NULL DEFAULT false,
    updated_by  BIGINT REFERENCES users(id),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (max_select = 0 OR max_select >= min_select)
);
CREATE UNIQUE INDEX hq_option_templates_name ON hq_option_templates (merchant_id, name) WHERE NOT archived;

CREATE TABLE hq_option_template_items (
    id          BIGSERIAL PRIMARY KEY,
    template_id BIGINT NOT NULL REFERENCES hq_option_templates(id) ON DELETE CASCADE,
    code        TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL,
    name_en     TEXT NOT NULL DEFAULT '',
    price       BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    active      BOOLEAN NOT NULL DEFAULT true,
    sort        INT NOT NULL DEFAULT 0,
    extra_min   INT NOT NULL DEFAULT 0,
    preset      BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX hq_option_template_items_tpl ON hq_option_template_items (template_id);

-- the templates a head office good uses, in order, and what it changes of
-- their choices ([{template_item_id, price, hidden}], OptionOverride)
ALTER TABLE hq_items
    ADD COLUMN template_ids  BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN option_prices JSONB NOT NULL DEFAULT '[]';

ALTER TABLE option_templates ADD COLUMN hq_template_id BIGINT REFERENCES hq_option_templates(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX option_templates_hq ON option_templates (branch_id, hq_template_id) WHERE hq_template_id IS NOT NULL;
ALTER TABLE option_template_items ADD COLUMN hq_item_id BIGINT REFERENCES hq_option_template_items(id) ON DELETE SET NULL;

-- on a head office good: what the head office sells the choice for on it
-- (hq_price) and the store's own price (local_price); price is the one sold
ALTER TABLE menu_item_option_overrides
    ADD COLUMN hq_price    BIGINT,
    ADD COLUMN local_price BIGINT,
    ADD CONSTRAINT menu_item_option_overrides_hq CHECK (
        hq_price IS NULL AND local_price IS NULL
        OR hq_price >= 0 AND (local_price IS NULL OR local_price >= 0) AND price = COALESCE(local_price, hq_price));

-- +goose Down
ALTER TABLE menu_item_option_overrides DROP CONSTRAINT menu_item_option_overrides_hq,
    DROP COLUMN local_price, DROP COLUMN hq_price;
ALTER TABLE option_template_items DROP COLUMN hq_item_id;
DROP INDEX option_templates_hq;
ALTER TABLE option_templates DROP COLUMN hq_template_id;
ALTER TABLE hq_items DROP COLUMN option_prices, DROP COLUMN template_ids;
DROP TABLE hq_option_template_items;
DROP TABLE hq_option_templates;
