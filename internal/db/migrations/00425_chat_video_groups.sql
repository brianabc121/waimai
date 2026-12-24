-- +goose Up
-- 聊天视频第 2 批② (docs/CHAT_VIDEO_DESIGN.md §8, §11): a store's customer
-- group and a group customers made take videos. The video is kept with the
-- chats' other files (chat_media, its peer g_<group>, as the voice messages
-- of a group customers made) and sent as a message of kind 'video' carrying
-- its token, the way a voice message carries its own. One the model says
-- breaks the rules stays with its sender alone (status 'pending') until the
-- platform, asked by an appeal, lets it out. Other migrations change the
-- list of kinds too, so this adds to whatever list is there. No money, no
-- balance.
ALTER TABLE chat_group_messages ADD COLUMN video TEXT NOT NULL DEFAULT '';
CREATE INDEX chat_group_messages_video ON chat_group_messages (video) WHERE video <> '';
-- a held video says why from its row (videos.ai_*)
CREATE INDEX videos_chat_file ON videos (chat_file) WHERE chat_file IS NOT NULL;
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_messages_kind_check' AND c.conrelid = 'chat_group_messages'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['video']) k ORDER BY k);
    ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
    EXECUTE format('ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM chat_group_messages WHERE kind = 'video';
DELETE FROM chat_media WHERE kind = 'video' AND peer LIKE 'g\_%';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_messages_kind_check' AND c.conrelid = 'chat_group_messages'::regclass;
    have := ARRAY(SELECT k FROM unnest(have) k WHERE k <> 'video' ORDER BY k);
    ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
    EXECUTE format('ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP INDEX videos_chat_file;
DROP INDEX chat_group_messages_video;
ALTER TABLE chat_group_messages DROP COLUMN video;
