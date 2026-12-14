-- +goose Up
-- Bulk on and off sale (docs/BULK_OFFSALE_DESIGN.md §4.4, brian chose Q1–Q8
-- A on 2026-12-14): a store's own goods it deleted are listed under 已删除
-- with who deleted them and when, and can be brought back (as 已下架).
-- Deleted before this column existed: no time, no one.
ALTER TABLE menu_items ADD COLUMN archived_at TIMESTAMPTZ;
ALTER TABLE menu_items ADD COLUMN archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE menu_items DROP COLUMN archived_by;
ALTER TABLE menu_items DROP COLUMN archived_at;
