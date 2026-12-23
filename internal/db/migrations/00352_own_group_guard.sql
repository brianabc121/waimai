-- +goose Up
-- Groups customers make themselves, what guards them (docs/USER_GROUP_DESIGN.md
-- §9 and §10): reports that fold a message and stop a group taking people in,
-- a link stopped when too many new accounts come by it, the same words sent
-- to group after group, and the platform's own hand: pausing, closing, and
-- keeping one who had groups closed from making more.
ALTER TABLE chat_groups
    -- nobody comes in for now (ZQ24): many reported it (reports), or the platform said so
    ADD COLUMN joins_paused_at TIMESTAMPTZ,
    ADD COLUMN joins_paused_how TEXT NOT NULL DEFAULT '' CHECK (joins_paused_how IN ('', 'reports', 'platform')),
    ADD CONSTRAINT chat_groups_joins_paused CHECK ((joins_paused_at IS NULL) = (joins_paused_how = '')),
    -- who closed it: its owner, the platform (ZQ25 counts these), or nobody (auto: left empty, its country closed)
    ADD COLUMN dissolved_how TEXT NOT NULL DEFAULT '' CHECK (dissolved_how IN ('', 'owner', 'platform', 'auto'));

-- a link stopped by the brake (ZQ17) stays stopped until the owner or an admin opens it again
ALTER TABLE group_links ADD COLUMN reopened_at TIMESTAMPTZ;

-- one the platform keeps from making groups (ZQ27): until a day, or for good
CREATE TABLE own_group_blocks (
    customer_id BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    until TIMESTAMPTZ,
    note TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    by_admin BIGINT REFERENCES users(id) ON DELETE SET NULL,
    at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- the same picture sent to group after group (ZQ20): what it is, without keeping it longer
ALTER TABLE chat_group_images ADD COLUMN print TEXT NOT NULL DEFAULT '';

-- the list of values grows where it stands: other threads add to it too
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('chat_group_log', 'chat_group_log_action_check', 'action', ARRAY['joins_off', 'joins_on', 'link_stop', 'link_reopen'])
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
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    DELETE FROM chat_group_log WHERE action IN ('joins_off', 'joins_on', 'link_stop', 'link_reopen');
    FOR r IN SELECT * FROM (VALUES
        ('chat_group_log', 'chat_group_log_action_check', 'action', ARRAY['joins_off', 'joins_on', 'link_stop', 'link_reopen'])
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
ALTER TABLE chat_group_images DROP COLUMN print;
DROP TABLE own_group_blocks;
ALTER TABLE group_links DROP COLUMN reopened_at;
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_joins_paused;
ALTER TABLE chat_groups DROP COLUMN dissolved_how, DROP COLUMN joins_paused_how, DROP COLUMN joins_paused_at;
