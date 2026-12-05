-- +goose Up
-- Security plan batch 3 (docs/SECURITY_DESIGN.md §6.2.3): the files of
-- conversations (pictures, voice messages, videos and their stills) are kept
-- sealed with the month's chat key, in the database or in the private
-- bucket alike. sealed_key is the key's number: what a key past keeping
-- still seals is sealed again with the evidence key before it goes
-- (keepSurvivors); NULL: not sealed.
ALTER TABLE chat_images ADD COLUMN sealed_key INT;
ALTER TABLE support_images ADD COLUMN sealed_key INT;
ALTER TABLE chat_group_images ADD COLUMN sealed_key INT;
ALTER TABLE chat_media ADD COLUMN sealed_key INT;
ALTER TABLE rider_media ADD COLUMN sealed_key INT;

-- +goose Down
ALTER TABLE chat_images DROP COLUMN sealed_key;
ALTER TABLE support_images DROP COLUMN sealed_key;
ALTER TABLE chat_group_images DROP COLUMN sealed_key;
ALTER TABLE chat_media DROP COLUMN sealed_key;
ALTER TABLE rider_media DROP COLUMN sealed_key;
