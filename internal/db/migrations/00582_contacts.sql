-- +goose Up
-- 联系人、群聊列表和陌生消息 (docs/CONTACTS_DESIGN.md)

-- Whom a customer keeps on their list of contacts. Two who follow each other
-- are on each other's without a row here; a row says what the customer did:
-- 'added' put them on the list by hand, 'hidden' took them off it though the
-- two follow each other, '' only wrote a name for them (remark).
-- The number of its own, not the two people, is the key: a contact that is
-- no customer of ours can come later (person_id left empty).
CREATE TABLE customer_contacts (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    person_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    state      TEXT NOT NULL DEFAULT '' CHECK (state IN ('', 'added', 'hidden')),
    remark     TEXT NOT NULL DEFAULT '' CHECK (char_length(remark) <= 20),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (owner_id <> person_id)
);
CREATE UNIQUE INDEX customer_contacts_pair ON customer_contacts (owner_id, person_id);
CREATE INDEX customer_contacts_person ON customer_contacts (person_id);

-- A private chat begun by someone who is no contact waits under 陌生消息 until
-- the one it was sent to takes it (or answers), or lets it be. Only the side
-- that did not begin it: 'other' (seller_id).
ALTER TABLE deal_threads
    ADD COLUMN other_accepted_at TIMESTAMPTZ,
    ADD COLUMN other_ignored_at  TIMESTAMPTZ;
-- who answered has taken it
UPDATE deal_threads t SET other_accepted_at = now()
    WHERE t.kind = 'member' AND EXISTS (SELECT 1 FROM deal_messages m WHERE m.thread_id = t.id AND m.sender = 'other');
CREATE INDEX deal_threads_strangers ON deal_threads (seller_id, last_at DESC)
    WHERE kind = 'member' AND other_accepted_at IS NULL AND other_ignored_at IS NULL;

-- 谁能主动私聊我: mates (group mates and contacts), contacts, none; and the
-- reminder, once a day at most, that strangers wrote
ALTER TABLE community_profiles
    ADD COLUMN dm_who TEXT NOT NULL DEFAULT 'mates' CHECK (dm_who IN ('mates', 'contacts', 'none')),
    ADD COLUMN strangers_tell BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN strangers_told_at TIMESTAMPTZ;
UPDATE community_profiles SET dm_who = 'none' WHERE NOT dm_ok;
ALTER TABLE community_profiles DROP COLUMN dm_ok;

-- +goose Down
ALTER TABLE community_profiles ADD COLUMN dm_ok BOOLEAN NOT NULL DEFAULT true;
UPDATE community_profiles SET dm_ok = false WHERE dm_who = 'none';
ALTER TABLE community_profiles DROP COLUMN dm_who, DROP COLUMN strangers_tell, DROP COLUMN strangers_told_at;
DROP INDEX deal_threads_strangers;
ALTER TABLE deal_threads DROP COLUMN other_accepted_at, DROP COLUMN other_ignored_at;
DROP TABLE customer_contacts;
