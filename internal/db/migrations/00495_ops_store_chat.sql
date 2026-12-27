-- 运营号私聊商家 (docs/OPS_API_DESIGN.md YY51, YY52, YY56): an account of the
-- platform writes to a store in the store's chat (chat_threads), as a
-- customer does. Who began it and by which key are kept beside it, for the
-- account's numbers (the account always writes first: a store writes first
-- only to who ordered from it, and an account never orders). No money, no
-- balance.

-- +goose Up
CREATE TABLE ops_store_chats (
    thread_id  BIGINT PRIMARY KEY REFERENCES chat_threads(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES customers(id),
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    key_id     BIGINT REFERENCES ops_keys(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ops_store_chats_pair ON ops_store_chats (account_id, branch_id);
CREATE INDEX ops_store_chats_branch_idx ON ops_store_chats (branch_id, created_at DESC);
CREATE INDEX ops_store_chats_first_idx ON ops_store_chats (created_at);

-- +goose Down
DROP TABLE ops_store_chats;
