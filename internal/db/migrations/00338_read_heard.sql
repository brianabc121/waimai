-- +goose Up
-- 聊天已读/未读第二批下② (docs/READ_RECEIPT_DESIGN.md §8, §9). A voice
-- message (a video) played once by the side it was sent to: when, and at a
-- store or the platform who. The other side's reaction to one's message,
-- once its writer saw it: until then the "❤" button of the conversation
-- counts it. The reactions there already are seen.
ALTER TABLE chat_messages ADD COLUMN heard_at TIMESTAMPTZ,
    ADD COLUMN heard_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE support_messages ADD COLUMN heard_at TIMESTAMPTZ,
    ADD COLUMN heard_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE rider_messages ADD COLUMN heard_at TIMESTAMPTZ,
    ADD COLUMN heard_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE msg_reactions ADD COLUMN seen_at TIMESTAMPTZ DEFAULT now();
ALTER TABLE msg_reactions ALTER COLUMN seen_at DROP DEFAULT;

-- +goose Down
ALTER TABLE msg_reactions DROP COLUMN seen_at;
ALTER TABLE rider_messages DROP COLUMN heard_by, DROP COLUMN heard_at;
ALTER TABLE support_messages DROP COLUMN heard_by, DROP COLUMN heard_at;
ALTER TABLE chat_messages DROP COLUMN heard_by, DROP COLUMN heard_at;
