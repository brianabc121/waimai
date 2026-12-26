-- 黄页 站内咨询 (docs/YELLOW_PAGES_DESIGN.md HY13, §22.5): someone asks the
-- keeper of a person's service, or of a shop not on the platform, without
-- their number. A fourth kind of the conversations of 00130 (deal_threads):
-- one per entry and asker, the asker its customer side and the entry's
-- keeper its seller side; the same warnings, no links, block and report.

-- +goose Up

ALTER TABLE deal_threads ADD COLUMN yp_entry_id BIGINT REFERENCES yp_entries(id) ON DELETE CASCADE;
ALTER TABLE deal_threads ADD CONSTRAINT deal_threads_yp_check CHECK ((kind = 'yp') = (yp_entry_id IS NOT NULL));
CREATE UNIQUE INDEX deal_threads_yp ON deal_threads (yp_entry_id, customer_id) WHERE kind = 'yp';

-- The lists of values grow where they stand: other threads add to them too.
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['yp']),
        ('inbox_prefs', 'inbox_prefs_kind_check', 'kind', ARRAY['yp'])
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
DELETE FROM deal_threads WHERE kind = 'yp';
DELETE FROM inbox_prefs WHERE kind = 'yp';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['yp']),
        ('inbox_prefs', 'inbox_prefs_kind_check', 'kind', ARRAY['yp'])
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
DROP INDEX deal_threads_yp;
ALTER TABLE deal_threads DROP CONSTRAINT deal_threads_yp_check;
ALTER TABLE deal_threads DROP COLUMN yp_entry_id;
