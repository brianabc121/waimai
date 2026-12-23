-- +goose Up
-- 顾客自己建群 第一批下（三）(docs/USER_GROUP_DESIGN.md 第 7.4 节、Q13)：群里的语音消息。
-- 录音和一对一聊天的放在同一张表 chat_media（peer 写成 g_<群号>），
-- 群消息只记录音的 token。
ALTER TABLE chat_group_messages ADD COLUMN voice TEXT NOT NULL DEFAULT '';
CREATE INDEX chat_group_messages_voice ON chat_group_messages (voice) WHERE voice <> '';

-- +goose Down
DROP INDEX chat_group_messages_voice;
DELETE FROM chat_media WHERE peer LIKE 'g\_%';
DELETE FROM chat_group_messages WHERE kind = 'voice';
ALTER TABLE chat_group_messages DROP COLUMN voice;
