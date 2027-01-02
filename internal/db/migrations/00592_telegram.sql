-- +goose Up
-- 聊天和 Telegram 互通 (docs/TELEGRAM_DESIGN.md): a customer or a store
-- connects a Telegram bot of their own; what Telegram users write to it comes
-- into our conversations, and answers go out through it. (The tables tg_…
-- are the ads', which have nothing to do with Telegram.)

-- The platform's switches (HT27), one row: countries where it is off, and
-- the platform's own bot that makes the users' bots with a tap (HT2).
CREATE TABLE telegram_settings (
    id                BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    customers_on      BOOLEAN NOT NULL DEFAULT true,
    stores_on         BOOLEAN NOT NULL DEFAULT true,
    countries_off     TEXT[] NOT NULL DEFAULT '{}',
    manager_bot_id    BIGINT NOT NULL DEFAULT 0,
    manager_username  TEXT NOT NULL DEFAULT '',
    manager_sealed    BYTEA,
    manager_error     TEXT NOT NULL DEFAULT '',
    manager_update_id BIGINT NOT NULL DEFAULT 0,
    manager_poll_by   TEXT NOT NULL DEFAULT '',
    manager_poll_until TIMESTAMPTZ,
    hook_base         TEXT NOT NULL DEFAULT '',
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO telegram_settings DEFAULT VALUES;

CREATE TABLE telegram_bots (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id     BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id       BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    bot_user_id     BIGINT NOT NULL,
    username        TEXT NOT NULL,
    name            TEXT NOT NULL DEFAULT '',
    -- the bot's whole power: sealed, shown to nobody (HT24)
    token_sealed    BYTEA,
    made_by         TEXT NOT NULL CHECK (made_by IN ('token', 'managed')),
    added_by        BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- bad_token: Telegram no longer takes it (HT7); stopped: by the platform;
    -- off: disconnected, its conversations stay to read
    state           TEXT NOT NULL DEFAULT 'on' CHECK (state IN ('on', 'paused', 'bad_token', 'stopped', 'off')),
    stop_note       TEXT NOT NULL DEFAULT '',
    greeting_on     BOOLEAN NOT NULL DEFAULT true,
    greeting        TEXT NOT NULL DEFAULT '' CHECK (char_length(greeting) <= 300),
    -- where someone who found the bot by themselves goes (HT10)
    strangers       TEXT NOT NULL DEFAULT 'requests' CHECK (strangers IN ('requests', 'chats')),
    update_id       BIGINT NOT NULL DEFAULT 0,
    -- how its messages are fetched: '' by asking, or the address it was told
    hook_key        TEXT NOT NULL,
    hook_secret     TEXT NOT NULL,
    hook_at         TEXT NOT NULL DEFAULT '',
    poll_by         TEXT NOT NULL DEFAULT '',
    poll_until      TIMESTAMPTZ,
    hold_until      TIMESTAMPTZ,
    heard_at        TIMESTAMPTZ,
    last_error      TEXT NOT NULL DEFAULT '',
    last_error_at   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    off_at          TIMESTAMPTZ,
    CHECK ((customer_id IS NULL) <> (branch_id IS NULL)),
    CHECK ((state = 'off') = (token_sealed IS NULL))
);
-- a bot is connected to one account, an account has one bot (HT3, HT4)
CREATE UNIQUE INDEX telegram_bots_bot ON telegram_bots (bot_user_id) WHERE state <> 'off';
CREATE UNIQUE INDEX telegram_bots_customer ON telegram_bots (customer_id) WHERE state <> 'off';
CREATE UNIQUE INDEX telegram_bots_branch ON telegram_bots (branch_id) WHERE state <> 'off';
CREATE UNIQUE INDEX telegram_bots_hook ON telegram_bots (hook_key);

-- Links (HT9, HT23): the one anyone may use, and those for one person.
CREATE TABLE telegram_links (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    bot_id     BIGINT NOT NULL REFERENCES telegram_bots(id) ON DELETE CASCADE,
    code       TEXT NOT NULL UNIQUE,
    once       BOOLEAN NOT NULL,
    remark     TEXT NOT NULL DEFAULT '' CHECK (char_length(remark) <= 20),
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ,
    used_at    TIMESTAMPTZ,
    used_by    BIGINT
);
CREATE UNIQUE INDEX telegram_links_public ON telegram_links (bot_id) WHERE NOT once;
CREATE INDEX telegram_links_bot ON telegram_links (bot_id, id DESC);

-- A conversation with a Telegram user through a bot.
CREATE TABLE telegram_chats (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    bot_id        BIGINT NOT NULL REFERENCES telegram_bots(id) ON DELETE CASCADE,
    customer_id   BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id     BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    tg_user_id    BIGINT NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    username      TEXT NOT NULL DEFAULT '',
    lang          TEXT NOT NULL DEFAULT '',
    remark        TEXT NOT NULL DEFAULT '' CHECK (char_length(remark) <= 20),
    came_by       TEXT NOT NULL DEFAULT 'self' CHECK (came_by IN ('link', 'invite', 'self')),
    link_id       BIGINT REFERENCES telegram_links(id) ON DELETE SET NULL,
    -- empty: among the strangers (HT10); let be: gone from there too
    accepted_at   TIMESTAMPTZ,
    ignored_at    TIMESTAMPTZ,
    -- kept on the owner's list of contacts (HT11)
    contact_at    TIMESTAMPTZ,
    greeted_at    TIMESTAMPTZ,
    away_told_at  TIMESTAMPTZ,
    -- the owner does not want them; they stopped the bot
    blocked_at    TIMESTAMPTZ,
    gone_at       TIMESTAMPTZ,
    -- a store's: who of its customers they are, once they signed in from
    -- the store's link
    linked_id     BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    linked_code   TEXT,
    linked_code_at TIMESTAMPTZ,
    -- the last message, as the lists show it; none yet: in no list
    last_id       BIGINT NOT NULL DEFAULT 0,
    last_kind     TEXT NOT NULL DEFAULT '',
    last_sender   TEXT NOT NULL DEFAULT '',
    last_text     TEXT NOT NULL DEFAULT '',
    last_sealed   BYTEA,
    last_at       TIMESTAMPTZ,
    unread        INT NOT NULL DEFAULT 0,
    read_id       BIGINT NOT NULL DEFAULT 0,
    marked_at     TIMESTAMPTZ,
    cleared_id    BIGINT NOT NULL DEFAULT 0,
    -- what waits to go out: when the next may, and who is sending it now
    next_at       TIMESTAMPTZ,
    busy_until    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((customer_id IS NULL) <> (branch_id IS NULL)),
    UNIQUE (bot_id, tg_user_id)
);
CREATE INDEX telegram_chats_customer ON telegram_chats (customer_id, last_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX telegram_chats_branch ON telegram_chats (branch_id, last_at DESC) WHERE branch_id IS NOT NULL;
CREATE UNIQUE INDEX telegram_chats_code ON telegram_chats (linked_code) WHERE linked_code IS NOT NULL;
CREATE INDEX telegram_chats_linked ON telegram_chats (linked_id) WHERE linked_id IS NOT NULL;
CREATE INDEX telegram_chats_next ON telegram_chats (next_at) WHERE next_at IS NOT NULL;

CREATE TABLE telegram_messages (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    chat_id     BIGINT NOT NULL REFERENCES telegram_chats(id) ON DELETE CASCADE,
    sender      TEXT NOT NULL CHECK (sender IN ('me', 'them', 'system')),
    by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('text', 'image', 'voice', 'video', 'location', 'card', 'other', 'note')),
    -- words people wrote are in sealed (chat_seal.go), body then empty
    body        TEXT NOT NULL DEFAULT '',
    sealed      BYTEA,
    has_link    BOOLEAN NOT NULL DEFAULT false,
    data        JSONB NOT NULL DEFAULT '{}',
    data_sealed BYTEA,
    lang        TEXT NOT NULL DEFAULT '',
    tr          JSONB NOT NULL DEFAULT '{}',
    client_id   TEXT,
    reply_to    BIGINT REFERENCES telegram_messages(id) ON DELETE SET NULL,
    -- its number in Telegram
    tg_id       BIGINT,
    -- what we sent: queued, sent, or not and why (HT16); tried: a request is
    -- out, and whether it arrived is not known until it answers
    state       TEXT NOT NULL DEFAULT '' CHECK (state IN ('', 'sending', 'sent', 'failed', 'unsure')),
    why         TEXT NOT NULL DEFAULT '',
    tries       INT NOT NULL DEFAULT 0,
    tried_at    TIMESTAMPTZ,
    -- a file of theirs still to be fetched from Telegram
    file_id     TEXT NOT NULL DEFAULT '',
    file_state  TEXT NOT NULL DEFAULT '' CHECK (file_state IN ('', 'wait', 'gone')),
    file_tries  INT NOT NULL DEFAULT 0,
    file_next   TIMESTAMPTZ,
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    edited_at   TIMESTAMPTZ,
    recalled_at TIMESTAMPTZ
);
CREATE INDEX telegram_messages_chat ON telegram_messages (chat_id, id DESC);
CREATE UNIQUE INDEX telegram_messages_client ON telegram_messages (chat_id, client_id) WHERE client_id IS NOT NULL;
CREATE UNIQUE INDEX telegram_messages_tg ON telegram_messages (chat_id, tg_id) WHERE tg_id IS NOT NULL;
CREATE INDEX telegram_messages_out ON telegram_messages (chat_id, id) WHERE state = 'sending';
CREATE INDEX telegram_messages_files ON telegram_messages (file_next) WHERE file_state = 'wait';
CREATE INDEX telegram_messages_age ON telegram_messages (sent_at);

-- The pictures, voice messages and videos of these conversations, sealed as
-- the other conversations' (file_seal.go); small: a picture's small copy, a
-- video's still.
CREATE TABLE telegram_files (
    token        TEXT PRIMARY KEY,
    chat_id      BIGINT NOT NULL REFERENCES telegram_chats(id) ON DELETE CASCADE,
    sender       TEXT NOT NULL CHECK (sender IN ('me', 'them')),
    kind         TEXT NOT NULL CHECK (kind IN ('image', 'voice', 'video')),
    mime         TEXT NOT NULL,
    size         BIGINT NOT NULL,
    sec          INT NOT NULL DEFAULT 0,
    width        INT NOT NULL DEFAULT 0,
    height       INT NOT NULL DEFAULT 0,
    content      BYTEA,
    object       TEXT,
    small        BYTEA,
    small_object TEXT,
    sealed_key   INT,
    used         BOOLEAN NOT NULL DEFAULT false,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (content IS NOT NULL OR object IS NOT NULL)
);
CREATE INDEX telegram_files_chat ON telegram_files (chat_id, created_at);
CREATE INDEX telegram_files_age ON telegram_files (created_at);

-- What was taken in already: Telegram may say it again.
CREATE TABLE telegram_updates (
    bot_id    BIGINT NOT NULL REFERENCES telegram_bots(id) ON DELETE CASCADE,
    update_id BIGINT NOT NULL,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (bot_id, update_id)
);
CREATE INDEX telegram_updates_age ON telegram_updates (at);

-- The way from our page to the platform's bot and back (HT2): a code for ten
-- minutes, used once.
CREATE TABLE telegram_setups (
    code        TEXT PRIMARY KEY,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    user_id     BIGINT REFERENCES users(id) ON DELETE CASCADE,
    bot_name    TEXT NOT NULL,
    bot_username TEXT NOT NULL,
    tg_user_id  BIGINT,
    state       TEXT NOT NULL DEFAULT 'new' CHECK (state IN ('new', 'opened', 'done', 'failed')),
    why         TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    CHECK ((customer_id IS NULL) <> (branch_id IS NULL))
);
CREATE INDEX telegram_setups_tg ON telegram_setups (tg_user_id, created_at DESC) WHERE tg_user_id IS NOT NULL;

-- What the owner of a bot said about a Telegram user, and those the platform
-- keeps out of every bot.
CREATE TABLE telegram_reports (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    chat_id     BIGINT NOT NULL REFERENCES telegram_chats(id) ON DELETE CASCADE,
    by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reason      TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 300),
    message_ids BIGINT[] NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ,
    closed_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    result      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX telegram_reports_open ON telegram_reports (id) WHERE closed_at IS NULL;
CREATE INDEX telegram_reports_chat ON telegram_reports (chat_id);

CREATE TABLE telegram_bans (
    tg_user_id BIGINT PRIMARY KEY,
    name       TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- these conversations are pinned, muted and put away as the others: one more
-- kind for a list that only grows (as 00494)
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'inbox_prefs_kind_check' AND c.conrelid = 'inbox_prefs'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['telegram']) k ORDER BY k);
    ALTER TABLE inbox_prefs DROP CONSTRAINT inbox_prefs_kind_check;
    EXECUTE format('ALTER TABLE inbox_prefs ADD CONSTRAINT inbox_prefs_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM inbox_prefs WHERE kind = 'telegram';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'inbox_prefs_kind_check' AND c.conrelid = 'inbox_prefs'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'telegram' ORDER BY k);
    ALTER TABLE inbox_prefs DROP CONSTRAINT inbox_prefs_kind_check;
    EXECUTE format('ALTER TABLE inbox_prefs ADD CONSTRAINT inbox_prefs_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP TABLE telegram_bans;
DROP TABLE telegram_reports;
DROP TABLE telegram_setups;
DROP TABLE telegram_updates;
DROP TABLE telegram_files;
DROP TABLE telegram_messages;
DROP TABLE telegram_chats;
DROP TABLE telegram_links;
DROP TABLE telegram_bots;
DROP TABLE telegram_settings;
