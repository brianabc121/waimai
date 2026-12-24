-- +goose Up
-- 活动召集第四批① (docs/MEETUP_GROUP_DESIGN.md): check-in is the host's
-- choice and off unless they turn it on (HZ69, HZ75: meetups made before
-- keep theirs); the meetup's group takes those who only want to come too,
-- for so many hours unless they sign up (HZ76–HZ88).

ALTER TABLE meetups ALTER COLUMN checkin SET DEFAULT false;

ALTER TABLE meetups
    -- one not signed up asks to come into its group, and its host says (HZ76, HZ79)
    ADD COLUMN group_ask   BOOLEAN NOT NULL DEFAULT false,
    -- one not signed up is in its group so many hours, then let go (HZ76, HZ81)
    ADD COLUMN group_hours INT NOT NULL DEFAULT 24 CHECK (group_hours IN (2, 6, 12, 24, 48, 72));

ALTER TABLE chat_group_members
    -- in a meetup's group before signing up: let go then unless they sign up
    -- (HZ81); empty once they did, and for its host
    ADD COLUMN meetup_until  TIMESTAMPTZ,
    -- told once that the time is near (HZ83)
    ADD COLUMN meetup_warned BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX chat_group_members_meetup_until ON chat_group_members (meetup_until) WHERE meetup_until IS NOT NULL AND left_at IS NULL;

-- they come in before signing up (source meetup_pre), and are let go when
-- the time is up or sign-ups close (left_how meetup_pre: not again by this way)
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_source_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['meetup_pre']) k ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_source_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_source_check CHECK (source IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_left_how_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['meetup_pre']) k ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_left_how_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_left_how_check CHECK (left_how IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
UPDATE chat_group_members SET source = 'meetup' WHERE source = 'meetup_pre';
UPDATE chat_group_members SET left_how = 'meetup' WHERE left_how = 'meetup_pre';
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_source_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'meetup_pre' ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_source_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_source_check CHECK (source IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_left_how_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'meetup_pre' ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_left_how_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_left_how_check CHECK (left_how IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP INDEX chat_group_members_meetup_until;
ALTER TABLE chat_group_members DROP COLUMN meetup_warned, DROP COLUMN meetup_until;
ALTER TABLE meetups DROP COLUMN group_hours, DROP COLUMN group_ask;
ALTER TABLE meetups ALTER COLUMN checkin SET DEFAULT true;
