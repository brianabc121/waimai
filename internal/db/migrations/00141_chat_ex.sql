-- +goose Up
-- What travels with a message (docs/IM_UX_DESIGN.md §11.4): which member of
-- staff wrote, the brand, the assistant's buttons and cards. OpenIM kept it
-- with its own copy; with this system as the chat engine the pages read the
-- history from here, so it is kept here too. NULL: nothing travelled with it
-- (and every message from before this migration).
ALTER TABLE chat_messages ADD COLUMN ex JSONB;
ALTER TABLE support_messages ADD COLUMN ex JSONB;

-- +goose Down
ALTER TABLE support_messages DROP COLUMN ex;
ALTER TABLE chat_messages DROP COLUMN ex;
