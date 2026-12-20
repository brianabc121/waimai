-- +goose Up
-- 店铺模板第二批下 (docs/STORE_THEME_DESIGN.md §6.4, §17.9; docs/CHAIN_DESIGN.md
-- §13): a chain's head office hands down the store page's look of each way
-- in (theme_delivery, theme_qr, theme_ipad: {look}) with the other store
-- settings, locked or suggested. Each store keeps its own picks in it (the
-- goods, category and picture a block shows): the head office's look has
-- them empty.
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist', 'handoff_check',
    'theme_delivery', 'theme_qr', 'theme_ipad'));

-- +goose Down
DELETE FROM branch_hq_settings WHERE key IN ('theme_delivery', 'theme_qr', 'theme_ipad');
DELETE FROM hq_settings WHERE key IN ('theme_delivery', 'theme_qr', 'theme_ipad');
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist', 'handoff_check'));
