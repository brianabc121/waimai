-- +goose Up
-- Voice messages and short videos in a store's chat and the platform's support
-- (docs/IM_UX_DESIGN.md §6.11, §12.6), with this system as the chat engine.
-- Recorded the same way as in the rider chat (rider_media): turned into what
-- every phone plays, a voice message kept here, a video in the object store
-- (only offered when there is one). A message carries the file's token.
-- And the customer's one-tap sentences in a store's chat (§6.5, Q26): kind
-- 'quick', the body its code, each side reading it in their own language.
CREATE TABLE chat_media (
    token         TEXT PRIMARY KEY,
    -- who recorded it and for whom, as the conversation names them: c_5, b_2, s_2, p_1
    owner         TEXT NOT NULL,
    peer          TEXT NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('voice', 'video')),
    mime          TEXT NOT NULL,
    size          BIGINT NOT NULL,
    sec           INT NOT NULL DEFAULT 0,
    content       BYTEA,
    object        TEXT,
    poster        BYTEA,
    poster_object TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (content IS NOT NULL OR object IS NOT NULL)
);
CREATE INDEX chat_media_owner ON chat_media (owner, kind, created_at);

ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_kind_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_kind_check
    CHECK (kind IN ('text','image','order','system','cards','sticker','voice','video','quick'));
ALTER TABLE support_messages DROP CONSTRAINT support_messages_kind_check;
ALTER TABLE support_messages ADD CONSTRAINT support_messages_kind_check
    CHECK (kind IN ('text','image','order','cards','sticker','voice','video'));

-- +goose Down
DELETE FROM chat_messages WHERE kind IN ('voice','video','quick');
DELETE FROM support_messages WHERE kind IN ('voice','video');
ALTER TABLE support_messages DROP CONSTRAINT support_messages_kind_check;
ALTER TABLE support_messages ADD CONSTRAINT support_messages_kind_check
    CHECK (kind IN ('text','image','order','cards','sticker'));
ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_kind_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_kind_check
    CHECK (kind IN ('text','image','order','system','cards','sticker'));
DROP TABLE chat_media;
