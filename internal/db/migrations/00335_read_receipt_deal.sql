-- +goose Up
-- 聊天已读/未读第一批下 (docs/READ_RECEIPT_DESIGN.md §6.3, §12.3): the store's
-- "标为未读" on an application's conversation, one for the whole store.
ALTER TABLE deal_threads ADD COLUMN other_marked_at TIMESTAMPTZ,
    ADD COLUMN other_marked_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE deal_threads DROP COLUMN other_marked_at, DROP COLUMN other_marked_by;
