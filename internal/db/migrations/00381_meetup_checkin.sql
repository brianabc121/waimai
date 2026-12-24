-- +goose Up
-- 活动召集第二批① (docs/MEETUP_DESIGN.md §8.1, §8.2): check-in on the day,
-- no-shows and what follows, photos after (晒一晒).

-- the host may hold it without check-in (HZ34); no-shows are kept only where it is on
ALTER TABLE meetups ADD COLUMN checkin BOOLEAN NOT NULL DEFAULT true;

ALTER TABLE meetup_people
    -- their own check-in code, four digits, shown to its host to scan or type (HZ34)
    ADD COLUMN pass        TEXT CHECK (pass ~ '^[0-9]{4}$'),
    -- here: when, and how (scan: they scanned the host's code; pass: the
    -- host took their code; list: the host ticked them)
    ADD COLUMN arrived_at  TIMESTAMPTZ,
    ADD COLUMN arrived_how TEXT NOT NULL DEFAULT '' CHECK (arrived_how IN ('', 'scan', 'pass', 'list')),
    -- marked 没来 by its host after it (HZ35); what they said within 7 days,
    -- and the platform's answer: said (waiting), kept, lifted (not counted)
    ADD COLUMN noshow_at   TIMESTAMPTZ,
    ADD COLUMN noshow_note TEXT NOT NULL DEFAULT '' CHECK (char_length(noshow_note) <= 300),
    ADD COLUMN noshow_said_at TIMESTAMPTZ,
    ADD COLUMN noshow_state TEXT NOT NULL DEFAULT '' CHECK (noshow_state IN ('', 'said', 'kept', 'lifted')),
    ADD CHECK (noshow_at IS NULL OR arrived_at IS NULL);
CREATE UNIQUE INDEX meetup_people_pass ON meetup_people (meetup_id, pass) WHERE pass IS NOT NULL;
CREATE INDEX meetup_people_noshow ON meetup_people (customer_id, noshow_at) WHERE noshow_at IS NOT NULL;
CREATE INDEX meetup_people_said ON meetup_people (noshow_said_at) WHERE noshow_state = 'said';

-- missed 3 in 90 days: their sign-ups wait for the hosts until then (HZ36)
ALTER TABLE community_profiles ADD COLUMN meetup_ask_until TIMESTAMPTZ;

-- 晒一晒 (HZ37): a post of one who went, or of its host, about it. In the
-- feed when they said so; else seen on the meetup's page alone, as a
-- meetup's own post is (posts.meetup_id).
ALTER TABLE posts ADD COLUMN shot_of BIGINT REFERENCES meetups(id) ON DELETE SET NULL;
CREATE INDEX posts_shot_of ON posts (shot_of, created_at) WHERE shot_of IS NOT NULL;
ALTER TABLE posts ADD CHECK (meetup_id IS NULL OR shot_of IS NULL);
-- the host folded it on the meetup's page: shown to its writer and the host alone
ALTER TABLE posts ADD COLUMN shot_folded BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE posts DROP COLUMN shot_folded;
ALTER TABLE posts DROP COLUMN shot_of;
ALTER TABLE community_profiles DROP COLUMN meetup_ask_until;
DROP INDEX meetup_people_said;
DROP INDEX meetup_people_noshow;
DROP INDEX meetup_people_pass;
ALTER TABLE meetup_people DROP COLUMN noshow_state, DROP COLUMN noshow_said_at, DROP COLUMN noshow_note, DROP COLUMN noshow_at,
    DROP COLUMN arrived_how, DROP COLUMN arrived_at, DROP COLUMN pass;
ALTER TABLE meetups DROP COLUMN checkin;
