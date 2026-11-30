-- +goose Up
-- Customer groups ("粉丝群", docs/CUSTOMER_GROUP_DESIGN.md): a brand's groups
-- of customers who joined by themselves, where the store's staff talk to
-- them. The messages live here, not in OpenIM (§17.1): the members are never
-- shown to other customers, and every rule is checked in one place.

-- The platform's numbers (§6, §11): one row, JSON over the defaults in the code.
CREATE TABLE group_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- Groups by country (§12.6): open, staff only, or closed; local_only lets
-- only the country's own phone numbers speak. A country without a row is open.
CREATE TABLE group_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    mode         TEXT NOT NULL DEFAULT 'open' CHECK (mode IN ('open', 'staff', 'closed')),
    local_only   BOOLEAN NOT NULL DEFAULT false,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL
);
-- Q16: Vietnam only for +84 numbers, Australia staff only until a lawyer says otherwise
INSERT INTO group_countries (country_code, mode, local_only) VALUES ('VN', 'open', true), ('AU', 'staff', false);

-- A store's own numbers over the platform's (§6.1, §11.1); NULL keeps the platform's.
CREATE TABLE group_store_limits (
    branch_id   BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    max_groups  INT CHECK (max_groups BETWEEN 1 AND 50),
    max_members INT CHECK (max_members BETWEEN 10 AND 2000),
    offers_day  INT CHECK (offers_day BETWEEN 0 AND 20),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  BIGINT REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE chat_groups (
    id             BIGSERIAL PRIMARY KEY,
    branch_id      BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id       BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    name           TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    intro          TEXT NOT NULL DEFAULT '' CHECK (length(intro) <= 800),
    -- the notice at the top (§8.2): one, with at most one card
    notice         TEXT NOT NULL DEFAULT '' CHECK (length(notice) <= 2000),
    notice_cards   JSONB NOT NULL DEFAULT '[]',
    notice_at      TIMESTAMPTZ,
    -- what a new member alone sees when they join (§7.2)
    welcome        TEXT NOT NULL DEFAULT '' CHECK (length(welcome) <= 2000),
    welcome_cards  JSONB NOT NULL DEFAULT '[]',
    -- who may speak (§6.2) and how often
    speak          TEXT NOT NULL DEFAULT 'ordered' CHECK (speak IN ('all', 'ordered', 'staff')),
    slow_secs      INT NOT NULL DEFAULT 30 CHECK (slow_secs IN (0, 10, 30, 60, 300)),
    -- everyone but the staff quiet until then
    muted_until    TIMESTAMPTZ,
    -- the group a brand's code fills first (§7.4)
    is_default     BOOLEAN NOT NULL DEFAULT false,
    status         TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'dissolved')),
    dissolved_at   TIMESTAMPTZ,
    dissolved_note TEXT NOT NULL DEFAULT '' CHECK (length(dissolved_note) <= 1000),
    -- the platform's: customers may not speak (§12.5), and no offers until then (§11.5)
    platform_staff_only BOOLEAN NOT NULL DEFAULT false,
    offers_paused_until TIMESTAMPTZ,
    paused_note    TEXT NOT NULL DEFAULT '' CHECK (length(paused_note) <= 1000),
    members        INT NOT NULL DEFAULT 0 CHECK (members >= 0),
    last_seq       BIGINT NOT NULL DEFAULT 0,
    last_at        TIMESTAMPTZ,
    last_kind      TEXT NOT NULL DEFAULT '',
    last_text      TEXT NOT NULL DEFAULT '',
    -- what the store's desk has read (all its staff share it, like the chats)
    store_read_seq BIGINT NOT NULL DEFAULT 0,
    created_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX chat_groups_branch ON chat_groups (branch_id, brand_id);
CREATE UNIQUE INDEX chat_groups_one_default ON chat_groups (brand_id) WHERE is_default AND status = 'active';

-- The codes of /g/<code> (§7.4): a brand's own (group_id NULL), which fills
-- its groups in turn, and each group's.
CREATE TABLE group_codes (
    code       TEXT PRIMARY KEY CHECK (code ~ '^[a-z0-9]{6,16}$'),
    brand_id   BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    group_id   BIGINT REFERENCES chat_groups(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX group_codes_brand ON group_codes (brand_id) WHERE group_id IS NULL;
CREATE UNIQUE INDEX group_codes_group ON group_codes (group_id) WHERE group_id IS NOT NULL;

-- A customer in a group. Leaving keeps the row (left_at); joining again
-- opens it again. One group of a brand at a time (§6.1).
CREATE TABLE chat_group_members (
    group_id      BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    brand_id      BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    source        TEXT NOT NULL DEFAULT 'qr' CHECK (source IN ('store', 'order', 'qr', 'invite', 'post')),
    joined_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    left_at       TIMESTAMPTZ,
    left_how      TEXT NOT NULL DEFAULT '' CHECK (left_how IN ('', 'self', 'removed', 'banned', 'moved', 'dissolved')),
    muted_until   TIMESTAMPTZ,
    read_seq      BIGINT NOT NULL DEFAULT 0,
    -- the newest message that @-ed or answered them (§8.5)
    alert_seq     BIGINT NOT NULL DEFAULT 0,
    -- pushes for every message, at most one in 30 minutes (§8.6)
    notify        BOOLEAN NOT NULL DEFAULT false,
    notified_at   TIMESTAMPTZ,
    -- the notice is "new" until they open the group after it changed (§8.2)
    notice_seen_at TIMESTAMPTZ,
    last_spoke_at TIMESTAMPTZ,
    PRIMARY KEY (group_id, customer_id)
);
CREATE UNIQUE INDEX chat_group_members_one_a_brand ON chat_group_members (brand_id, customer_id) WHERE left_at IS NULL;
CREATE INDEX chat_group_members_customer ON chat_group_members (customer_id) WHERE left_at IS NULL;

-- Who came and went and what the staff and the platform did (§9.4, §12.5).
CREATE TABLE chat_group_log (
    id          BIGSERIAL PRIMARY KEY,
    group_id    BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    action      TEXT NOT NULL CHECK (action IN ('create', 'join', 'leave', 'move', 'remove', 'ban', 'unban', 'mute', 'unmute',
        'mute_all', 'delete', 'settings', 'notice', 'reset_code', 'dissolve', 'restore', 'pause', 'unpause', 'staff_only', 'open_up')),
    source      TEXT NOT NULL DEFAULT '',
    detail      JSONB NOT NULL DEFAULT '{}',
    by_user     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    by_platform BOOLEAN NOT NULL DEFAULT false,
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX chat_group_log_group ON chat_group_log (group_id, at DESC);
CREATE INDEX chat_group_log_customer ON chat_group_log (customer_id, at DESC) WHERE action = 'join';

-- Kept out of every group of the brand (§9.4).
CREATE TABLE chat_group_bans (
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    by_user     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (brand_id, customer_id)
);

-- "不看 TA 的消息" (§8.7): only the one who hides knows.
CREATE TABLE chat_group_hides (
    group_id    BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    hidden_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, customer_id, hidden_id)
);

-- A picture for a group, kept before it is sent: a customer's is checked by
-- the model first (§12.1 step 5).
CREATE TABLE chat_group_images (
    token       TEXT PRIMARY KEY,
    group_id    BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    user_id     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    content     BYTEA,
    object      TEXT,
    review      TEXT NOT NULL DEFAULT 'pass' CHECK (review IN ('pass', 'suspect', 'violation')),
    review_note TEXT NOT NULL DEFAULT '',
    used        BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX chat_group_images_customer ON chat_group_images (customer_id, created_at);

CREATE TABLE chat_group_messages (
    id          BIGSERIAL PRIMARY KEY,
    group_id    BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    seq         BIGINT NOT NULL,
    author      TEXT NOT NULL CHECK (author IN ('customer', 'staff')),
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    user_id     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    staff_name  TEXT NOT NULL DEFAULT '',
    staff_owner BOOLEAN NOT NULL DEFAULT false,
    -- a sticker's body is its number, as in the other conversations
    kind        TEXT NOT NULL CHECK (kind IN ('text', 'sticker', 'image', 'cards')),
    body        TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 3000),
    image       TEXT NOT NULL DEFAULT '',
    cards       JSONB NOT NULL DEFAULT '[]',
    reply_to    BIGINT REFERENCES chat_group_messages(id) ON DELETE SET NULL,
    -- customers the staff @-ed; a customer @-ing the store
    mentions    BIGINT[] NOT NULL DEFAULT '{}',
    at_store    BOOLEAN NOT NULL DEFAULT false,
    -- the same words again and again (§11.2): a hash of the text as the word list reads it
    norm_hash   TEXT NOT NULL DEFAULT '',
    lang        TEXT NOT NULL DEFAULT '',
    client_id   TEXT NOT NULL DEFAULT '' CHECK (length(client_id) <= 64),
    -- pending: a picture the platform looks at first, seen by its sender alone;
    -- folded: reported enough, hidden from customers (§12.1)
    status      TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('pending', 'published', 'folded', 'removed', 'deleted')),
    deleted_by  TEXT NOT NULL DEFAULT '' CHECK (deleted_by IN ('', 'self', 'staff', 'platform')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    gone_at     TIMESTAMPTZ,
    UNIQUE (group_id, seq)
);
CREATE INDEX chat_group_messages_customer ON chat_group_messages (customer_id, created_at) WHERE customer_id IS NOT NULL;
CREATE INDEX chat_group_messages_group_time ON chat_group_messages (group_id, created_at);
CREATE UNIQUE INDEX chat_group_messages_client ON chat_group_messages (group_id, author, coalesce(customer_id, 0), coalesce(user_id, 0), client_id)
    WHERE client_id <> '';

-- the platform's queue takes group messages and groups (§12.3)
-- Other features add their own kinds to the same three lists (jobs and
-- deals in 00130, listings in 00131) in migrations that may run before or
-- after this one, so this adds 'gmsg' and 'group' to whatever list is there
-- instead of writing the list out.
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('content_reports', 'content_reports_target_kind_check'),
            ('moderation_cases', 'moderation_cases_target_kind_check'),
            ('moderation_actions', 'moderation_actions_target_kind_check')) v(tbl, con) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['gmsg', 'group']) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (target_kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- the store's "管理客户群" (Q19): owners and managers have it, order takers not
UPDATE branch_role_perms SET perms = perms || '{group.manage}'
    WHERE role = 'manager' AND 'chat.reply' = ANY(perms) AND NOT ('group.manage' = ANY(perms));

-- +goose Down
UPDATE branch_role_perms SET perms = array_remove(perms, 'group.manage');
DELETE FROM moderation_actions WHERE target_kind IN ('gmsg', 'group');
DELETE FROM moderation_cases WHERE target_kind IN ('gmsg', 'group');
DELETE FROM content_reports WHERE target_kind IN ('gmsg', 'group');
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('content_reports', 'content_reports_target_kind_check'),
            ('moderation_cases', 'moderation_cases_target_kind_check'),
            ('moderation_actions', 'moderation_actions_target_kind_check')) v(tbl, con) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k NOT IN ('gmsg', 'group') ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (target_kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
DROP TABLE chat_group_messages;
DROP TABLE chat_group_images;
DROP TABLE chat_group_hides;
DROP TABLE chat_group_bans;
DROP TABLE chat_group_log;
DROP TABLE chat_group_members;
DROP TABLE group_codes;
DROP TABLE chat_groups;
DROP TABLE group_store_limits;
DROP TABLE group_countries;
DROP TABLE group_settings;
