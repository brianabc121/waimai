-- +goose Up
-- Security plan batch 3 (docs/SECURITY_DESIGN.md SEC-7, Q4): the chat server
-- OpenIM is gone; store chats and platform support only travel through this
-- system. The accounts made in OpenIM and the switch between the two engines
-- have nothing left to say.
DROP TABLE chat_accounts;
DELETE FROM platform_settings WHERE key = 'CHAT_ENGINE';

-- +goose Down
CREATE TABLE chat_accounts (
    im_user_id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
