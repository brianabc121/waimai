-- +goose Up
-- 聊天视频 (docs/CHAT_VIDEO_DESIGN.md, first part: a store's chat, the
-- platform's support and the rider chat). The long videos of posts take
-- videos of the chats too: sent a minute at a time, sealed by this server as
-- each piece comes (never straight to the bucket), joined, kept sealed with
-- the conversation's files and sent into it by the server. No money, no
-- balance.

ALTER TABLE videos
    -- post: a post's video; chat: one sent into a conversation
    ADD COLUMN use        TEXT NOT NULL DEFAULT 'post' CHECK (use IN ('post', 'chat')),
    -- chat: where it goes and who sends it (kind, self, peer, staff, order,
    -- client_id, reply), as the page that began it was allowed
    ADD COLUMN conv       JSONB NOT NULL DEFAULT '{}',
    -- chat: when its sender pressed "send": it goes as soon as every piece is here
    ADD COLUMN asked_at   TIMESTAMPTZ,
    -- chat: the file it became (chat_media, rider_media), and the message
    -- that carried it
    ADD COLUMN chat_file  TEXT,
    ADD COLUMN message    TEXT,
    -- chat: the sender put away the one that did not go
    ADD COLUMN put_away_at TIMESTAMPTZ;

ALTER TABLE videos DROP CONSTRAINT videos_actor_type_check;
ALTER TABLE videos ADD CONSTRAINT videos_actor_type_check CHECK (actor_type IN ('staff', 'customer', 'admin', 'rider'));
-- sending: made, its message on its way
ALTER TABLE videos DROP CONSTRAINT videos_state_check;
ALTER TABLE videos ADD CONSTRAINT videos_state_check
    CHECK (state IN ('uploading', 'joining', 'rendering', 'checking', 'sending', 'ready', 'failed'));
-- refused: the conversation would not take it any more (closed, blocked)
ALTER TABLE videos DROP CONSTRAINT videos_error_check;
ALTER TABLE videos ADD CONSTRAINT videos_error_check
    CHECK (error IN ('', 'bad', 'short', 'long', 'server', 'expired', 'cancelled', 'refused'));

-- a person sends one video of a post and one of a chat at a time: the chat's
-- goes first while the other waits (§6.3)
DROP INDEX videos_one_at_a_time;
CREATE UNIQUE INDEX videos_one_at_a_time ON videos (actor_type, actor_id, use) WHERE state = 'uploading';
CREATE INDEX videos_chat ON videos ((conv->>'key'), created_at) WHERE use = 'chat';

-- a piece of a chat's video, sealed, when there is no object store (a minute at most, Q10)
ALTER TABLE video_parts ADD COLUMN content BYTEA;

-- how large a video's picture is, for its bubble
ALTER TABLE chat_media ADD COLUMN width INT NOT NULL DEFAULT 0, ADD COLUMN height INT NOT NULL DEFAULT 0;
ALTER TABLE rider_media ADD COLUMN width INT NOT NULL DEFAULT 0, ADD COLUMN height INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE rider_media DROP COLUMN width, DROP COLUMN height;
ALTER TABLE chat_media DROP COLUMN width, DROP COLUMN height;
ALTER TABLE video_parts DROP COLUMN content;
DROP INDEX videos_chat;
DELETE FROM videos WHERE use = 'chat';
DROP INDEX videos_one_at_a_time;
CREATE UNIQUE INDEX videos_one_at_a_time ON videos (actor_type, actor_id) WHERE state = 'uploading';
ALTER TABLE videos DROP CONSTRAINT videos_error_check;
ALTER TABLE videos ADD CONSTRAINT videos_error_check
    CHECK (error IN ('', 'bad', 'short', 'long', 'server', 'expired', 'cancelled'));
ALTER TABLE videos DROP CONSTRAINT videos_state_check;
ALTER TABLE videos ADD CONSTRAINT videos_state_check
    CHECK (state IN ('uploading', 'joining', 'rendering', 'checking', 'ready', 'failed'));
ALTER TABLE videos DROP CONSTRAINT videos_actor_type_check;
ALTER TABLE videos ADD CONSTRAINT videos_actor_type_check CHECK (actor_type IN ('staff', 'customer'));
ALTER TABLE videos DROP COLUMN use, DROP COLUMN conv, DROP COLUMN asked_at, DROP COLUMN chat_file, DROP COLUMN message, DROP COLUMN put_away_at;
