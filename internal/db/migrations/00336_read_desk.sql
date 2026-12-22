-- +goose Up
-- 聊天已读/未读第二批 (docs/READ_RECEIPT_DESIGN.md §6.2, §12.3): "不用回" on a
-- conversation seen and not answered keeps the other side's message it was
-- said of; their next one is waited on again.
ALTER TABLE chat_threads ADD COLUMN store_skip_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE support_threads ADD COLUMN platform_skip_id BIGINT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE chat_threads DROP COLUMN store_skip_id;
ALTER TABLE support_threads DROP COLUMN platform_skip_id;
