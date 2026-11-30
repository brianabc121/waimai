-- +goose Up
-- When a message of a rider's conversation or a group was last recalled or
-- reacted to (docs/IM_UX_DESIGN.md §6.8, §6.9): a page asks for
-- what changed since it last read, as these conversations are read by "what
-- is new after the last message" and would not see an older one change.
ALTER TABLE rider_messages ADD COLUMN changed_at TIMESTAMPTZ;
ALTER TABLE chat_group_messages ADD COLUMN changed_at TIMESTAMPTZ;
CREATE INDEX rider_messages_changed ON rider_messages (order_id, changed_at) WHERE changed_at IS NOT NULL;
CREATE INDEX chat_group_messages_changed ON chat_group_messages (group_id, changed_at) WHERE changed_at IS NOT NULL;

-- +goose Down
DROP INDEX chat_group_messages_changed;
DROP INDEX rider_messages_changed;
ALTER TABLE chat_group_messages DROP COLUMN changed_at;
ALTER TABLE rider_messages DROP COLUMN changed_at;
