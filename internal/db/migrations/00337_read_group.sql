-- +goose Up
-- 聊天已读/未读第二批下, 粉丝群 (docs/READ_RECEIPT_DESIGN.md §7): the
-- store's "不用回" on a group's last question to it (§6.2) and its own
-- "mark unread" (§6.3), as on the store's chats. How far the store read is
-- chat_groups.store_read_seq; each step is a row of im_reads (kind group,
-- to_id a message's seq).
ALTER TABLE chat_groups ADD COLUMN store_skip_seq BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN store_marked_at TIMESTAMPTZ,
    ADD COLUMN store_marked_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE chat_groups DROP COLUMN store_marked_by, DROP COLUMN store_marked_at, DROP COLUMN store_skip_seq;
