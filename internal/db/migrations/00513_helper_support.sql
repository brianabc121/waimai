-- +goose Up
-- 功能助手第三批下（docs/HELPER_DESIGN.md ZS18、ZS31）：点 👎 后“哪里不对”那句话（可不填，打码后存），
-- 和别的字一样 30 天后清空。转人工记在 result = 'support'，平台客服会话里那张“来自功能助手”的卡读这一行。
ALTER TABLE helper_asks ADD COLUMN feedback_note text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE helper_asks DROP COLUMN feedback_note;
