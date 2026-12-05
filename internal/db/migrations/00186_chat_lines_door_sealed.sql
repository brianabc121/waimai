-- +goose Up
-- Security plan batch 4 (docs/SECURITY_DESIGN.md §6.4, Q12, Q13).
-- A relay the administrator marks as taking customers' chats: the model
-- maker's own service, or one that promised in writing to keep nothing.
-- The message assistant, chat translation, parcel labels and the like go
-- only to those (Anthropic itself always may).
ALTER TABLE ai_relays ADD COLUMN chat_ok BOOLEAN NOT NULL DEFAULT false;

-- Door photos are kept sealed from now on (the door key, addresses.go):
-- those kept as they were sent go (nothing is live yet).
DELETE FROM customer_address_photos;
UPDATE customer_addresses SET photo_at = NULL WHERE photo_at IS NOT NULL;

-- +goose Down
ALTER TABLE ai_relays DROP COLUMN chat_ok;
