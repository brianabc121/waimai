-- +goose Up
-- The platform can stop a rider from writing to and calling customers
-- (docs/RIDER_CHAT_DESIGN.md §7.2); their conversations stay readable.
ALTER TABLE users ADD COLUMN rider_chat_off_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE users DROP COLUMN rider_chat_off_at;
