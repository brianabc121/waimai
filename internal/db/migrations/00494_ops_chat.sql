-- 运营号私聊 (docs/OPS_API_DESIGN.md §9.2, YY51–YY60): a person and an
-- account of the platform talk in private. A sixth kind of the
-- conversations of 00130 (deal_threads): the person its customer side, the
-- account its seller side, one for a pair; who began it, by which key, and
-- whether a person of the platform took it over from the script are kept
-- beside it. The account's address hears of each message (ops.chat.message).

-- +goose Up

CREATE TABLE ops_chats (
    thread_id  BIGINT PRIMARY KEY REFERENCES deal_threads(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES customers(id),
    person_id  BIGINT NOT NULL REFERENCES customers(id),
    -- ops: the account wrote first (counts in its numbers, YY52, YY56); person
    first_by   TEXT NOT NULL CHECK (first_by IN ('ops', 'person')),
    key_id     BIGINT REFERENCES ops_keys(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- 转人工 (YY50, YY55): the person asked for someone, or the script handed
    -- it over; the key only reads it then, the back office answers
    human_at   TIMESTAMPTZ,
    human_why  TEXT NOT NULL DEFAULT '' CHECK (human_why IN ('', 'asked', 'script', 'admin'))
);
CREATE UNIQUE INDEX ops_chats_pair ON ops_chats (account_id, person_id);
CREATE INDEX ops_chats_person_idx ON ops_chats (person_id, created_at DESC) WHERE first_by = 'ops';
CREATE INDEX ops_chats_first_idx ON ops_chats (created_at) WHERE first_by = 'ops';

ALTER TABLE ops_callbacks DROP CONSTRAINT ops_callbacks_type_check;
ALTER TABLE ops_callbacks ADD CONSTRAINT ops_callbacks_type_check
    CHECK (type IN ('ops.job.finished', 'ops.content.decided', 'ops.chat.message'));

-- The lists of values grow where they stand: other threads add to them too.
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['ops']),
        ('inbox_prefs', 'inbox_prefs_kind_check', 'kind', ARRAY['ops'])
    ) AS t(tbl, con, col, add) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.add) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM deal_threads WHERE kind = 'ops';
DELETE FROM inbox_prefs WHERE kind = 'ops';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['ops']),
        ('inbox_prefs', 'inbox_prefs_kind_check', 'kind', ARRAY['ops'])
    ) AS t(tbl, con, col, add) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.add) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
DELETE FROM ops_callbacks WHERE type = 'ops.chat.message';
ALTER TABLE ops_callbacks DROP CONSTRAINT ops_callbacks_type_check;
ALTER TABLE ops_callbacks ADD CONSTRAINT ops_callbacks_type_check
    CHECK (type IN ('ops.job.finished', 'ops.content.decided'));
DROP TABLE ops_chats;
