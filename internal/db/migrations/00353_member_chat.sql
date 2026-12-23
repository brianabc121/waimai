-- 群友私聊 (docs/USER_GROUP_DESIGN.md §21; brian 2026-12-23: “群组里 用户之间
-- 可以私聊”, “商家粉丝群之间 也可以私聊”): two members of one group, a store's
-- or one customers made, talk in private. It is a third kind of the
-- conversations of 00130 (deal_threads): one per pair of customers, whoever
-- wrote first being its customer side and the other its seller side.

-- +goose Up

-- the group the two were in when it began ("来自群聊"): gone with the group
ALTER TABLE deal_threads ADD COLUMN group_id BIGINT REFERENCES chat_groups(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX deal_threads_member ON deal_threads (least(customer_id, seller_id), greatest(customer_id, seller_id)) WHERE kind = 'member';

-- “允许群友私聊我”, in the privacy settings: on unless turned off
ALTER TABLE community_profiles ADD COLUMN dm_ok BOOLEAN NOT NULL DEFAULT true;

-- The lists of values grow where they stand: other threads add to them too.
-- The inbox keeps a customer's pin, mute and archive of a private chat (dm);
-- 'hiring' (the side of a person who posted a job) was never added to the
-- list, so pinning or muting such a conversation failed.
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['member']),
        ('inbox_prefs', 'inbox_prefs_kind_check', 'kind', ARRAY['dm', 'hiring'])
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
DELETE FROM deal_threads WHERE kind = 'member';
DELETE FROM inbox_prefs WHERE kind IN ('dm', 'hiring');
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['member']),
        ('inbox_prefs', 'inbox_prefs_kind_check', 'kind', ARRAY['dm', 'hiring'])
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
ALTER TABLE community_profiles DROP COLUMN dm_ok;
DROP INDEX deal_threads_member;
ALTER TABLE deal_threads DROP COLUMN group_id;
