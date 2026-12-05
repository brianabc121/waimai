-- +goose Up
-- Security plan batch 3 (docs/SECURITY_DESIGN.md §6.2.3, Q3, Q6, Q10): the
-- words people write in the conversations are kept sealed with the month's
-- chat key (vault.go), not in body: body keeps what the system writes (a
-- sticker's number, a picture's token, a card's references, a code). The
-- lists' previews of a text are sealed too. has_link is noted when a text is
-- written, for the page of a conversation's links, since the words can no
-- longer be searched in the database.
ALTER TABLE chat_messages ADD COLUMN sealed BYTEA, ADD COLUMN has_link BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE support_messages ADD COLUMN sealed BYTEA, ADD COLUMN has_link BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE rider_messages ADD COLUMN sealed BYTEA, ADD COLUMN has_link BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE chat_group_messages ADD COLUMN sealed BYTEA, ADD COLUMN has_link BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE deal_messages ADD COLUMN sealed BYTEA, ADD COLUMN has_link BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE chat_threads ADD COLUMN last_sealed BYTEA;
ALTER TABLE support_threads ADD COLUMN last_sealed BYTEA;
ALTER TABLE rider_threads ADD COLUMN last_sealed BYTEA;
ALTER TABLE deal_threads ADD COLUMN last_sealed BYTEA;
ALTER TABLE chat_groups ADD COLUMN last_sealed BYTEA;

-- +goose Down
ALTER TABLE chat_groups DROP COLUMN last_sealed;
ALTER TABLE deal_threads DROP COLUMN last_sealed;
ALTER TABLE rider_threads DROP COLUMN last_sealed;
ALTER TABLE support_threads DROP COLUMN last_sealed;
ALTER TABLE chat_threads DROP COLUMN last_sealed;
ALTER TABLE deal_messages DROP COLUMN sealed, DROP COLUMN has_link;
ALTER TABLE chat_group_messages DROP COLUMN sealed, DROP COLUMN has_link;
ALTER TABLE rider_messages DROP COLUMN sealed, DROP COLUMN has_link;
ALTER TABLE support_messages DROP COLUMN sealed, DROP COLUMN has_link;
ALTER TABLE chat_messages DROP COLUMN sealed, DROP COLUMN has_link;
