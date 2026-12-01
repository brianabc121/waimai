-- +goose Up
-- Translation in a store's chat and the platform's support
-- (docs/IM_UX_DESIGN.md §6.13), as in the rider chat: the language a text was
-- written in is in its ex ("lang", said by the server from the writer's page);
-- tr keeps its translations by language, made the first time someone who
-- reads another language opens it ('' while it is being made).
ALTER TABLE chat_messages ADD COLUMN tr JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE support_messages ADD COLUMN tr JSONB NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE support_messages DROP COLUMN tr;
ALTER TABLE chat_messages DROP COLUMN tr;
