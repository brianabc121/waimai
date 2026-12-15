-- +goose Up
-- The open API, batch 2 下 (docs/OPEN_API_DESIGN.md §5.2): a key the boss
-- of a chain makes may also do some of the head office's work (总部商品库、
-- 下发、活动、合并报表): what it may do there, beside its store permissions.
ALTER TABLE api_keys ADD COLUMN hq_perms TEXT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE api_keys DROP COLUMN IF EXISTS hq_perms;
