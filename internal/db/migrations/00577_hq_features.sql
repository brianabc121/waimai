-- +goose Up
-- 商家端普通版和进阶功能第二批④ (docs/MERCHANT_FEATURES_DESIGN.md §10, GJ16):
-- a chain's head office hands down every 进阶功能 with the other store
-- settings (keys f.<feature>: {on}), turned on or off, locked or suggested.
-- The check of 3 digits, handed down on its own before (handoff_check), is
-- one of them now: f.handoff_check.
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
UPDATE hq_settings SET key = 'f.handoff_check' WHERE key = 'handoff_check';
UPDATE branch_hq_settings SET key = 'f.handoff_check' WHERE key = 'handoff_check';
UPDATE hq_setting_publish_lines SET key = 'f.handoff_check' WHERE key = 'handoff_check';
UPDATE hq_setting_publishes SET settings = (settings - 'handoff_check') || jsonb_build_object('f.handoff_check', settings -> 'handoff_check')
WHERE settings ? 'handoff_check';
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist',
    'theme_delivery', 'theme_qr', 'theme_ipad') OR key LIKE 'f.%');
-- A feature a hand-down could not turn off at a store (what is in use
-- there, or the features on that need it) or on (what the store has to set
-- up first): the check, as the store's own switch would answer it.
ALTER TABLE hq_setting_publish_lines ADD COLUMN checks JSONB;
-- Whether the head office locks a feature is what it last handed the store
-- (branch_hq_settings, mode lock): the column kept for it was never written.
ALTER TABLE branch_features DROP COLUMN locked;

-- +goose Down
ALTER TABLE branch_features ADD COLUMN locked boolean NOT NULL DEFAULT false;
ALTER TABLE hq_setting_publish_lines DROP COLUMN checks;
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
DELETE FROM branch_hq_settings WHERE key LIKE 'f.%' AND key <> 'f.handoff_check';
DELETE FROM hq_settings WHERE key LIKE 'f.%' AND key <> 'f.handoff_check';
UPDATE hq_settings SET key = 'handoff_check' WHERE key = 'f.handoff_check';
UPDATE branch_hq_settings SET key = 'handoff_check' WHERE key = 'f.handoff_check';
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist', 'handoff_check',
    'theme_delivery', 'theme_qr', 'theme_ipad'));
