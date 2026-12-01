-- +goose Up
-- "通常 X 分钟内回复" over a store's chat (docs/IM_UX_DESIGN.md §6.3, Q17):
-- shown by default; the store can turn it off.
ALTER TABLE branches ADD COLUMN chat_reply_time BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE branches DROP COLUMN chat_reply_time;
