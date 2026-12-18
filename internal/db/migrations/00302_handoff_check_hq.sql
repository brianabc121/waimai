-- +goose Up
-- 出发前核对订单号, second batch (docs/HANDOFF_CHECK_DESIGN.md §7): a
-- chain's head office hands the store's switch down with the other store
-- settings (key handoff_check: {on}), locked or suggested.
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist', 'handoff_check'));

-- +goose Down
DELETE FROM branch_hq_settings WHERE key = 'handoff_check';
DELETE FROM hq_settings WHERE key = 'handoff_check';
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist'));
