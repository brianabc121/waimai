-- +goose Up
-- Groups customers make themselves (docs/USER_GROUP_DESIGN.md §14.1, brian
-- 2026-12-23: "自动识别导流和诈骗话术并禁言 这个不需要 其他全部落实"). They
-- share the fan groups' tables and are told apart by kind: an own group has
-- no store (branch_id and brand_id empty), its owner is a customer, people
-- come in by a member's link and the owner and up to five admins keep it.
ALTER TABLE chat_groups ADD COLUMN kind TEXT NOT NULL DEFAULT 'fan' CHECK (kind IN ('fan', 'own'));
ALTER TABLE chat_groups ALTER COLUMN branch_id DROP NOT NULL;
ALTER TABLE chat_groups ALTER COLUMN brand_id DROP NOT NULL;
ALTER TABLE chat_groups
    ADD COLUMN owner_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    -- the country whose switch rules the group (ZQ28): where its owner was when it was made
    ADD COLUMN country_code TEXT NOT NULL DEFAULT '' CHECK (country_code ~ '^([A-Z]{2})?$'),
    -- the token of the picture the owner chose (chat_group_images); empty: the members' faces
    ADD COLUMN avatar TEXT NOT NULL DEFAULT '',
    ADD COLUMN join_approval BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN members_hidden BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN new_see_days INT NOT NULL DEFAULT 0 CHECK (new_see_days IN (0, 3)),
    ADD COLUMN invite_by_members BOOLEAN NOT NULL DEFAULT true,
    -- what every member's link gets (ZQ10): days it lasts (0: always), people it lets in (0: any number)
    ADD COLUMN link_days INT NOT NULL DEFAULT 7 CHECK (link_days IN (0, 1, 7, 30)),
    ADD COLUMN link_max INT NOT NULL DEFAULT 0 CHECK (link_max IN (0, 10, 50, 100)),
    -- the member the owner offered the group to, until they say yes
    ADD COLUMN transfer_to BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    ADD COLUMN transfer_at TIMESTAMPTZ,
    ADD CONSTRAINT chat_groups_kind_store CHECK ((kind = 'fan') = (brand_id IS NOT NULL) AND (kind = 'fan') = (branch_id IS NOT NULL)),
    ADD CONSTRAINT chat_groups_own_owner CHECK (kind = 'own' OR owner_id IS NULL);
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_speak_check;
ALTER TABLE chat_groups ADD CONSTRAINT chat_groups_speak_check
    CHECK (CASE WHEN kind = 'own' THEN speak IN ('all', 'admins') ELSE speak IN ('all', 'ordered', 'staff') END);
CREATE INDEX chat_groups_owner ON chat_groups (owner_id) WHERE kind = 'own';

ALTER TABLE chat_group_members ALTER COLUMN brand_id DROP NOT NULL;
ALTER TABLE chat_group_members
    ADD COLUMN role TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('member', 'admin', 'owner')),
    ADD COLUMN invited_by BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    ADD COLUMN link_id BIGINT,
    -- an own group's pushes (ZQ15): '' follows the group's size
    ADD COLUMN notify_mode TEXT NOT NULL DEFAULT '' CHECK (notify_mode IN ('', 'all', 'mention', 'off')),
    ADD COLUMN nick TEXT NOT NULL DEFAULT '' CHECK (length(nick) <= 80);
CREATE UNIQUE INDEX chat_group_members_one_owner ON chat_group_members (group_id) WHERE role = 'owner' AND left_at IS NULL;
CREATE INDEX chat_group_members_invited ON chat_group_members (invited_by) WHERE invited_by IS NOT NULL;

ALTER TABLE chat_group_messages ADD COLUMN at_all BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE chat_group_log ADD COLUMN by_customer BIGINT REFERENCES customers(id) ON DELETE SET NULL;

-- the lists of values grow where they stand: other threads add to them too
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('chat_group_members', 'chat_group_members_source_check', 'source', ARRAY['link', 'create']),
        ('chat_group_messages', 'chat_group_messages_kind_check', 'kind', ARRAY['voice', 'sys']),
        ('chat_group_messages', 'chat_group_messages_deleted_by_check', 'deleted_by', ARRAY['admin']),
        ('chat_group_log', 'chat_group_log_action_check', 'action', ARRAY['promote', 'demote', 'transfer', 'approve', 'reject',
            'link_reset', 'link_revoke', 'edit', 'unmute', 'unban', 'remove', 'own_create'])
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

-- a member's own link into the group (ZQ9): /j/<code>
CREATE TABLE group_links (
    id BIGSERIAL PRIMARY KEY,
    code TEXT NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9]{8,20}$'),
    group_id BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ,
    max_uses INT NOT NULL DEFAULT 0 CHECK (max_uses >= 0),
    uses INT NOT NULL DEFAULT 0 CHECK (uses >= 0),
    revoked_at TIMESTAMPTZ,
    -- reset: every link of the group was; admin: this one, by the owner or an admin; left: its member is out; auto: stopped by a brake
    revoked_how TEXT NOT NULL DEFAULT '' CHECK (revoked_how IN ('', 'reset', 'admin', 'left', 'auto', 'expired')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX group_links_live ON group_links (group_id, customer_id) WHERE revoked_at IS NULL;
ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_link_id_fkey FOREIGN KEY (link_id) REFERENCES group_links(id) ON DELETE SET NULL;

-- asking to come into a group that looks at who comes (ZQ12)
CREATE TABLE group_join_requests (
    id BIGSERIAL PRIMARY KEY,
    group_id BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    link_id BIGINT REFERENCES group_links(id) ON DELETE SET NULL,
    note TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'withdrawn')),
    decided_by BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    decided_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX group_join_requests_pending ON group_join_requests (group_id, customer_id) WHERE status = 'pending';
CREATE INDEX group_join_requests_group ON group_join_requests (group_id, created_at DESC);
CREATE INDEX group_join_requests_customer ON group_join_requests (customer_id, created_at DESC);
-- when the owner and the admins were last told that people wait (one push an hour)
ALTER TABLE chat_groups ADD COLUMN requests_told_at TIMESTAMPTZ;

-- put out for good by the owner or an admin: this group only (a fan group's ban is the brand's)
CREATE TABLE own_group_bans (
    group_id BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    by_customer BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, customer_id)
);

-- "群主须知" read once before the first group (ZQ4)
ALTER TABLE community_profiles ADD COLUMN group_owner_ok_at TIMESTAMPTZ;

-- the platform's switch of own groups by country (ZQ28)
ALTER TABLE group_countries ADD COLUMN own_mode TEXT NOT NULL DEFAULT 'open' CHECK (own_mode IN ('open', 'join_only', 'closed'));

-- the platform's numbers for own groups (ZQ5–ZQ7), apart from the fan groups' rules
ALTER TABLE group_settings ADD COLUMN own_rules JSONB NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE group_settings DROP COLUMN own_rules;
ALTER TABLE group_countries DROP COLUMN own_mode;
ALTER TABLE community_profiles DROP COLUMN group_owner_ok_at;
DROP TABLE own_group_bans;
DROP TABLE group_join_requests;
ALTER TABLE chat_group_members DROP CONSTRAINT chat_group_members_link_id_fkey;
DROP TABLE group_links;
DELETE FROM chat_groups WHERE kind = 'own';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    DELETE FROM chat_group_log WHERE action IN ('promote', 'demote', 'transfer', 'approve', 'reject', 'link_reset', 'link_revoke', 'edit',
        'unmute', 'unban', 'remove', 'own_create');
    FOR r IN SELECT * FROM (VALUES
        ('chat_group_members', 'chat_group_members_source_check', 'source', ARRAY['link', 'create']),
        ('chat_group_messages', 'chat_group_messages_kind_check', 'kind', ARRAY['voice', 'sys']),
        ('chat_group_messages', 'chat_group_messages_deleted_by_check', 'deleted_by', ARRAY['admin']),
        ('chat_group_log', 'chat_group_log_action_check', 'action', ARRAY['promote', 'demote', 'transfer', 'approve', 'reject',
            'link_reset', 'link_revoke', 'edit', 'unmute', 'unban', 'remove', 'own_create'])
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
ALTER TABLE chat_group_log DROP COLUMN by_customer;
ALTER TABLE chat_group_messages DROP COLUMN at_all;
DROP INDEX chat_group_members_invited;
DROP INDEX chat_group_members_one_owner;
ALTER TABLE chat_group_members DROP COLUMN role, DROP COLUMN invited_by, DROP COLUMN link_id, DROP COLUMN notify_mode, DROP COLUMN nick;
ALTER TABLE chat_group_members ALTER COLUMN brand_id SET NOT NULL;
DROP INDEX chat_groups_owner;
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_speak_check;
ALTER TABLE chat_groups ADD CONSTRAINT chat_groups_speak_check CHECK (speak IN ('all', 'ordered', 'staff'));
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_own_owner, DROP CONSTRAINT chat_groups_kind_store;
ALTER TABLE chat_groups DROP COLUMN requests_told_at, DROP COLUMN transfer_at, DROP COLUMN transfer_to, DROP COLUMN link_max, DROP COLUMN link_days,
    DROP COLUMN invite_by_members, DROP COLUMN new_see_days, DROP COLUMN members_hidden, DROP COLUMN join_approval, DROP COLUMN avatar,
    DROP COLUMN country_code, DROP COLUMN owner_id, DROP COLUMN kind;
ALTER TABLE chat_groups ALTER COLUMN brand_id SET NOT NULL;
ALTER TABLE chat_groups ALTER COLUMN branch_id SET NOT NULL;
