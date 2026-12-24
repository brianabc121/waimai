-- +goose Up
-- 活动召集, the second part's second piece (docs/MEETUP_DESIGN.md §8.3,
-- §8.4, §20.4): held again (HZ38), every week (HZ39), the meetup's group
-- (HZ40–HZ43).

-- every week: each one its own meetup with its own list; the series makes
-- the next a week before it starts (HZ39)
CREATE TABLE meetup_series (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    weeks       INT NOT NULL CHECK (weeks BETWEEN 2 AND 12),
    -- the weeks gone through: made, skipped, or not made (the host may not
    -- hold another now)
    done        INT NOT NULL DEFAULT 1 CHECK (done >= 1),
    -- the weeks the host skipped (2 is the second week)
    skips       INT[] NOT NULL DEFAULT '{}',
    stopped_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (done <= weeks)
);

ALTER TABLE meetups
    -- held again from this one (HZ38): who went to it is told
    ADD COLUMN again_of  BIGINT REFERENCES meetups(id) ON DELETE SET NULL,
    ADD COLUMN series_id BIGINT REFERENCES meetup_series(id) ON DELETE SET NULL,
    ADD COLUMN series_no INT CHECK (series_no IS NULL OR series_no BETWEEN 1 AND 12),
    -- the meetup's group is on (HZ40); the group is chat_groups.meetup_id
    ADD COLUMN group_on  BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT meetups_series CHECK ((series_id IS NULL) = (series_no IS NULL));
CREATE UNIQUE INDEX meetups_series_no ON meetups (series_id, series_no) WHERE series_id IS NOT NULL;
CREATE INDEX meetups_again_of ON meetups (again_of) WHERE again_of IS NOT NULL;

-- left out of the meetup's group: unticked when signing up, or left it (HZ40)
ALTER TABLE meetup_people ADD COLUMN no_group BOOLEAN NOT NULL DEFAULT false;

-- “又办了” no more from this host (HZ38): a customer's or a brand's
CREATE TABLE meetup_again_off (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    host_kind   TEXT NOT NULL CHECK (host_kind IN ('customer', 'brand')),
    host_id     BIGINT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, host_kind, host_id)
);
-- one “又办了” a host a week to each (HZ38)
CREATE TABLE meetup_again_told (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    host_kind   TEXT NOT NULL CHECK (host_kind IN ('customer', 'brand')),
    host_id     BIGINT NOT NULL,
    told_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, host_kind, host_id)
);

-- the meetup's group: an own group of its host (HZ40); live while the
-- meetup is, keep once the host asked to keep it, kept when it became a
-- plain own group (HZ42)
ALTER TABLE chat_groups
    ADD COLUMN meetup_id    BIGINT REFERENCES meetups(id) ON DELETE SET NULL,
    ADD COLUMN meetup_state TEXT NOT NULL DEFAULT '' CHECK (meetup_state IN ('', 'live', 'keep', 'kept')),
    -- the day before it closes, said in the group (HZ42)
    ADD COLUMN meetup_warned_at TIMESTAMPTZ,
    ADD CONSTRAINT chat_groups_meetup CHECK (meetup_state = '' OR kind = 'own');
CREATE UNIQUE INDEX chat_groups_meetup_live ON chat_groups (meetup_id) WHERE status = 'active' AND meetup_state IN ('live', 'keep');
-- a member said they stay when the host keeps the group (HZ42)
ALTER TABLE chat_group_members ADD COLUMN meetup_stay BOOLEAN NOT NULL DEFAULT false;

-- members come in by signing up (source meetup) and are let go when the
-- group is kept without them (left_how meetup)
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_source_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['meetup']) k ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_source_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_source_check CHECK (source IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_left_how_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['meetup']) k ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_left_how_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_left_how_check CHECK (left_how IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
UPDATE chat_group_members SET source = 'link' WHERE source = 'meetup';
UPDATE chat_group_members SET left_how = 'removed' WHERE left_how = 'meetup';
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_source_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'meetup' ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_source_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_source_check CHECK (source IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_members_left_how_check' AND c.conrelid = 'chat_group_members'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'meetup' ORDER BY k);
    ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_left_how_check;
    EXECUTE format('ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_left_how_check CHECK (left_how IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
ALTER TABLE chat_group_members DROP COLUMN meetup_stay;
DROP INDEX chat_groups_meetup_live;
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_meetup, DROP COLUMN meetup_warned_at, DROP COLUMN meetup_state, DROP COLUMN meetup_id;
DROP TABLE meetup_again_told;
DROP TABLE meetup_again_off;
ALTER TABLE meetup_people DROP COLUMN no_group;
DROP INDEX meetups_again_of;
DROP INDEX meetups_series_no;
ALTER TABLE meetups DROP CONSTRAINT meetups_series, DROP COLUMN group_on, DROP COLUMN series_no, DROP COLUMN series_id, DROP COLUMN again_of;
DROP TABLE meetup_series;
