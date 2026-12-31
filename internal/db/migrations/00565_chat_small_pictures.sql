-- +goose Up
-- docs/IM_PERF_DESIGN.md LT12: beside a picture of a conversation lies a copy
-- 480 wide, sealed as the picture is, and the conversation shows that one.
-- One without it (no wider than that, or in before there were any) is shown
-- itself.
ALTER TABLE chat_images ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
ALTER TABLE support_images ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
ALTER TABLE chat_group_images ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
ALTER TABLE rider_media ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;

-- +goose Down
ALTER TABLE chat_images DROP COLUMN small, DROP COLUMN small_object;
ALTER TABLE support_images DROP COLUMN small, DROP COLUMN small_object;
ALTER TABLE chat_group_images DROP COLUMN small, DROP COLUMN small_object;
ALTER TABLE rider_media DROP COLUMN small, DROP COLUMN small_object;
