-- +goose Up
-- 班次和交班点钞 (docs/MERCHANT_FEATURES_DESIGN.md F14) takes over the
-- store's switch of shifts (GJ21: branch_features is the one place a switch
-- is kept). A store that never switched it has it off (feature_on), as the
-- old switch was by default; one that had it on keeps it on. The times stay
-- in work_shift_plans, which say from which shift day shifts run.
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'work_shifts', true, 'system', now() FROM branches WHERE work_shifts_on
ON CONFLICT (branch_id, feature) DO NOTHING;
ALTER TABLE branches DROP COLUMN work_shifts_on;

-- +goose Down
ALTER TABLE branches ADD COLUMN work_shifts_on boolean NOT NULL DEFAULT false;
UPDATE branches b SET work_shifts_on = feature_on(b.id, 'work_shifts');
DELETE FROM branch_features WHERE feature = 'work_shifts' AND source = 'system';
