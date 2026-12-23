-- +goose Up
-- The owner is reminded of a key that expires within 14 days and of one
-- nobody has used for 90 days (docs/OPEN_API_DESIGN.md §5.2, §14.1 评估
-- 96a6f25 第 4 批). Each is told once: what the last telling was for.

-- the expiry the owner was told of: a new date is told again
ALTER TABLE api_keys ADD COLUMN expiry_told TIMESTAMPTZ;
-- when the owner was told that it lies unused: told again only once it has
-- been used after that and lies unused again
ALTER TABLE api_keys ADD COLUMN unused_told_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE api_keys DROP COLUMN IF EXISTS expiry_told;
ALTER TABLE api_keys DROP COLUMN IF EXISTS unused_told_at;
