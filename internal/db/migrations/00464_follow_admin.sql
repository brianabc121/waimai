-- +goose Up
-- 社区 → 关注 in the platform's back office (docs/FOLLOW_DESIGN.md §15,
-- GS59, GS72, GS80–GS85): followers that came in a way that looks made up,
-- those the platform decided not to count, an account kept from following
-- for a while, accounts left out of "推荐关注", and the day's numbers. No
-- one's money is here.

-- an account whose new followers look made up (GS81): a day's surge of
-- followers who never wrote and never ordered, or many who followed each
-- other the same day. fans: the followers it is about, which are not counted
-- once the platform finds them made up (GS82). One open line an account.
CREATE TABLE follow_suspects (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    why         TEXT NOT NULL CHECK (why IN ('surge', 'mutual')),
    fresh       INT NOT NULL CHECK (fresh >= 0),
    hollow      INT NOT NULL CHECK (hollow >= 0),
    young       INT NOT NULL DEFAULT 0 CHECK (young >= 0),
    usual       NUMERIC(8,1) NOT NULL DEFAULT 0,
    fans        BIGINT[] NOT NULL DEFAULT '{}',
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'ok', 'fake', 'undone')),
    action_id   BIGINT REFERENCES moderation_actions(id) ON DELETE SET NULL,
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    decided_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decided_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(customer_id, brand_id) = 1)
);
CREATE UNIQUE INDEX follow_suspects_open_person ON follow_suspects (customer_id) WHERE status = 'open' AND customer_id IS NOT NULL;
CREATE UNIQUE INDEX follow_suspects_open_brand ON follow_suspects (brand_id) WHERE status = 'open' AND brand_id IS NOT NULL;
CREATE INDEX follow_suspects_status ON follow_suspects (status, id DESC);

-- a follower the platform found made up: the relation stays as it is (the
-- follower still reads the account's posts), and is not in the account's
-- number nor in its list of followers (GS18, GS82)
CREATE TABLE fake_fans (
    customer_id     BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    target_customer BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    target_brand    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    suspect_id      BIGINT NOT NULL REFERENCES follow_suspects(id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(target_customer, target_brand) = 1)
);
CREATE UNIQUE INDEX fake_fans_person ON fake_fans (target_customer, customer_id) WHERE target_customer IS NOT NULL;
CREATE UNIQUE INDEX fake_fans_brand ON fake_fans (target_brand, customer_id) WHERE target_brand IS NOT NULL;
CREATE INDEX fake_fans_who ON fake_fans (customer_id);
CREATE INDEX fake_fans_suspect ON fake_fans (suspect_id);

-- follow_stop_until: may not follow anyone until then (GS83);
-- no_suggest_until: not in "推荐关注" until then (GS59; year 9999: until the
-- platform says otherwise)
ALTER TABLE community_profiles ADD COLUMN follow_stop_until TIMESTAMPTZ, ADD COLUMN no_suggest_until TIMESTAMPTZ;
ALTER TABLE brands ADD COLUMN no_suggest_until TIMESTAMPTZ;

-- who opened the page "关注" a day (each once), and the day's numbers of
-- following (GS84): people who opened the page, and how often a post that
-- "推荐" showed because the reader follows its writer was seen and opened.
-- follow_visits is kept three days (it only keeps a person from counting
-- twice); follow_days is a line a day and stays.
CREATE TABLE follow_visits (
    day         DATE NOT NULL,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    PRIMARY KEY (day, customer_id)
);
CREATE TABLE follow_days (
    day       DATE PRIMARY KEY,
    opens     INT NOT NULL DEFAULT 0 CHECK (opens >= 0),
    mix_views INT NOT NULL DEFAULT 0 CHECK (mix_views >= 0),
    mix_opens INT NOT NULL DEFAULT 0 CHECK (mix_opens >= 0)
);

-- the platform's decisions about following: follow_stop (一段时间不能关注别人),
-- fans_fake (认定刷粉); a report of a page can say "反复关注骚扰我"; a case
-- closed by keeping the account from following. Other migrations change
-- these lists too, so this adds to whatever list is there.
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'moderation_actions_kind_check' AND c.conrelid = 'moderation_actions'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['follow_stop', 'fans_fake']) k ORDER BY k);
    ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
    EXECUTE format('ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'content_reports_reason_check' AND c.conrelid = 'content_reports'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['follow_spam']) k ORDER BY k);
    ALTER TABLE content_reports DROP CONSTRAINT content_reports_reason_check;
    EXECUTE format('ALTER TABLE content_reports ADD CONSTRAINT content_reports_reason_check CHECK (reason IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'moderation_cases_decision_check' AND c.conrelid = 'moderation_cases'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['follow_stop']) k ORDER BY k);
    ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_decision_check;
    EXECUTE format('ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_decision_check CHECK (decision IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM moderation_actions WHERE kind IN ('follow_stop', 'fans_fake');
DELETE FROM content_reports WHERE reason = 'follow_spam';
UPDATE moderation_cases SET decision = 'keep' WHERE decision = 'follow_stop';
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'moderation_actions_kind_check' AND c.conrelid = 'moderation_actions'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (ARRAY['follow_stop', 'fans_fake']) ORDER BY k);
    ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
    EXECUTE format('ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'content_reports_reason_check' AND c.conrelid = 'content_reports'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'follow_spam' ORDER BY k);
    ALTER TABLE content_reports DROP CONSTRAINT content_reports_reason_check;
    EXECUTE format('ALTER TABLE content_reports ADD CONSTRAINT content_reports_reason_check CHECK (reason IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));

    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'moderation_cases_decision_check' AND c.conrelid = 'moderation_cases'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'follow_stop' ORDER BY k);
    ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_decision_check;
    EXECUTE format('ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_decision_check CHECK (decision IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP TABLE follow_days;
DROP TABLE follow_visits;
ALTER TABLE brands DROP COLUMN no_suggest_until;
ALTER TABLE community_profiles DROP COLUMN follow_stop_until, DROP COLUMN no_suggest_until;
DROP TABLE fake_fans;
DROP TABLE follow_suspects;
