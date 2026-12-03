-- 选项模板第二批 (docs/OPTION_TEMPLATE_DESIGN.md §8): a price changed for
-- one item only (T3), choices hidden on one item, choices picked to start
-- with, minutes a choice adds (for services) and notes for the whole order
-- by way of selling. A store's industry examples come from its business
-- type (no column).

-- +goose Up

-- a choice may add minutes (服务行业: 加项 +15 分钟, 时长 90 分钟) and may
-- be picked to start with (中杯)
ALTER TABLE option_templates ADD COLUMN timed BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE option_template_items
    ADD COLUMN extra_min INT NOT NULL DEFAULT 0 CHECK (extra_min BETWEEN 0 AND 600),
    ADD COLUMN preset BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE options
    ADD COLUMN extra_min INT NOT NULL DEFAULT 0 CHECK (extra_min BETWEEN 0 AND 600),
    ADD COLUMN preset BOOLEAN NOT NULL DEFAULT false,
    -- T3: the price was set on this item and the template's price does not
    -- replace it
    ADD COLUMN price_custom BOOLEAN NOT NULL DEFAULT false;

-- T3: what one item changes of a priced template's choice. price NULL
-- follows the template; hidden leaves the choice off this item.
CREATE TABLE menu_item_option_overrides (
    item_id           BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    template_item_id  BIGINT NOT NULL REFERENCES option_template_items(id) ON DELETE CASCADE,
    price             BIGINT CHECK (price >= 0 AND price <= 100000000),
    hidden            BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (item_id, template_item_id),
    CHECK (price IS NOT NULL OR hidden)
);
CREATE INDEX menu_item_option_overrides_choice ON menu_item_option_overrides (template_item_id);

-- notes for the whole order (整单备注): where each one is offered
CREATE TABLE option_template_modes (
    template_id  BIGINT NOT NULL REFERENCES option_templates(id) ON DELETE CASCADE,
    mode         TEXT NOT NULL CHECK (mode IN ('delivery', 'pickup', 'dine_in', 'manual', 'booking')),
    PRIMARY KEY (template_id, mode)
);

-- the tags of the notes for the whole order the customer or staff picked,
-- under the template's title then (T2: never money)
ALTER TABLE orders ADD COLUMN note_tags JSONB NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE orders DROP COLUMN note_tags;
DROP TABLE option_template_modes;
DROP TABLE menu_item_option_overrides;
ALTER TABLE options DROP COLUMN price_custom, DROP COLUMN preset, DROP COLUMN extra_min;
ALTER TABLE option_template_items DROP COLUMN preset, DROP COLUMN extra_min;
ALTER TABLE option_templates DROP COLUMN timed;
