-- +goose Up
-- A read-only key (docs/OPEN_API_DESIGN.md §5.2, §14.1 评估 96a6f25 第 6 批):
-- whatever its permissions, it may only read (GET); every write is refused
-- at the door, at the stable API and at the back office's routes alike.
ALTER TABLE api_keys ADD COLUMN read_only BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE api_keys DROP COLUMN IF EXISTS read_only;
