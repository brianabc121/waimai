-- +goose Up
-- Security plan batch 3 (docs/SECURITY_DESIGN.md §6.2.3): where people were,
-- what they answered about themselves and what the message assistant keeps
-- of them are kept sealed.
--
-- A location a customer sends a store: the point, the place's name and
-- address and the note, sealed together with the month's chat key (JSON);
-- NULL once cleared (30 days). A location message of an order's
-- conversation is sealed as the words are (rider_messages.sealed).
ALTER TABLE chat_locations DROP COLUMN lat, DROP COLUMN lng, DROP COLUMN acc,
    DROP COLUMN name, DROP COLUMN addr, DROP COLUMN note,
    ADD COLUMN sealed BYTEA;

-- A guest's profile card: the answers and what needs care in them (a
-- pregnancy, an allergy) sealed together with the form key (JSON).
ALTER TABLE profile_cards DROP COLUMN answers, DROP COLUMN alerts,
    ADD COLUMN sealed BYTEA;

-- The message assistant: its memories of customers are sealed with the
-- assistant's key (fp: a keyed fingerprint of the words, to find the same
-- said again); what went to its models and came back, with the month's log
-- key. Nothing kept from before (not launched).
DELETE FROM assist_memories;
-- and the customers it remembered, who count towards a store's most
-- (review 5b80f72 M2-10)
DELETE FROM assist_memory_people;
ALTER TABLE assist_memories DROP COLUMN text,
    ADD COLUMN sealed BYTEA NOT NULL,
    ADD COLUMN fp TEXT NOT NULL DEFAULT '';
CREATE INDEX assist_memories_fp ON assist_memories (customer_id, fp);
-- An inquiry's need with the customer's words, what the assistant told
-- them, the card for the staff and the summary of a long conversation:
-- each sealed with the month's chat key.
ALTER TABLE assist_cases DROP COLUMN fields, DROP COLUMN answered, DROP COLUMN summary, DROP COLUMN rolling_summary,
    ADD COLUMN fields BYTEA, ADD COLUMN answered BYTEA, ADD COLUMN summary BYTEA, ADD COLUMN rolling_summary BYTEA;
DELETE FROM assist_call_logs;
ALTER TABLE assist_call_logs DROP COLUMN input, DROP COLUMN output,
    ADD COLUMN sealed BYTEA;

-- +goose Down
ALTER TABLE assist_cases DROP COLUMN fields, DROP COLUMN answered, DROP COLUMN summary, DROP COLUMN rolling_summary,
    ADD COLUMN fields JSONB NOT NULL DEFAULT '[]', ADD COLUMN answered JSONB NOT NULL DEFAULT '[]', ADD COLUMN summary JSONB,
    ADD COLUMN rolling_summary TEXT NOT NULL DEFAULT '';
ALTER TABLE assist_call_logs DROP COLUMN sealed,
    ADD COLUMN input TEXT NOT NULL DEFAULT '', ADD COLUMN output TEXT NOT NULL DEFAULT '';
DELETE FROM assist_memories;
DELETE FROM assist_memory_people;
DROP INDEX assist_memories_fp;
ALTER TABLE assist_memories DROP COLUMN sealed, DROP COLUMN fp,
    ADD COLUMN text TEXT NOT NULL;
ALTER TABLE profile_cards DROP COLUMN sealed,
    ADD COLUMN answers JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN alerts TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE chat_locations DROP COLUMN sealed,
    ADD COLUMN lat DOUBLE PRECISION, ADD COLUMN lng DOUBLE PRECISION,
    ADD COLUMN acc INT NOT NULL DEFAULT 0, ADD COLUMN name TEXT NOT NULL DEFAULT '',
    ADD COLUMN addr TEXT NOT NULL DEFAULT '', ADD COLUMN note TEXT NOT NULL DEFAULT '';
