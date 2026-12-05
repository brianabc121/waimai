-- +goose Up
-- Accounts and looking at chats (docs/SECURITY_DESIGN.md SEC-6, SEC-8).

-- Two-step sign-in with an authenticator app (TOTP). The secret is sealed
-- with the server's key and bound to the account; totp_step is the last
-- 30-second step a code was taken for, so that one code works once.
ALTER TABLE users ADD COLUMN totp_secret BYTEA,
    ADD COLUMN totp_on_at TIMESTAMPTZ,
    ADD COLUMN totp_step BIGINT NOT NULL DEFAULT 0;

-- Ten one-time codes for when the phone is lost; only their hashes.
CREATE TABLE user_backup_codes (
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash BYTEA NOT NULL,
    used_at   TIMESTAMPTZ,
    PRIMARY KEY (user_id, code_hash)
);

-- A password that was right, waiting for the code. setup_secret: the secret
-- shown to one who must turn two steps on at this sign-in.
CREATE TABLE login_tickets (
    token_hash   BYTEA PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('cookie', 'token')),
    entry        TEXT NOT NULL CHECK (entry IN ('office', 'work', 'admin')),
    setup_secret BYTEA,
    -- only while OTP_DEV_ECHO is on (tests, demos; refused in production):
    -- the code the answer gave, good for this ticket, so that signing the
    -- same account in twice in 30 seconds does not reuse the app's code
    dev_code     TEXT,
    tries        INT NOT NULL DEFAULT 0,
    expires_at   TIMESTAMPTZ NOT NULL
);
CREATE INDEX login_tickets_expires ON login_tickets (expires_at);

-- Wrong passwords and codes per account (u:<id>), or per name nobody has
-- (n:<name>, so that a lock does not tell which names exist): ten in 15
-- minutes lock the account for 15 minutes.
CREATE TABLE login_failures (
    key          TEXT PRIMARY KEY,
    fails        INT NOT NULL DEFAULT 0,
    since        TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ
);

-- The platform's sign-in ends after 12 hours without use (and after 7 days
-- in any case): seen_at is when its person last did something.
ALTER TABLE sessions ADD COLUMN seen_at TIMESTAMPTZ NOT NULL DEFAULT now();

-- Every time the platform opens a conversation it is not part of, who, when,
-- which and why (SEC-8). Kept a year.
CREATE TABLE admin_view_logs (
    id          BIGSERIAL PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users(id),
    -- store_chat: a customer and a store; rider_chat: a customer and the
    -- rider of an order; group: a store's customer group; assist_case: what
    -- the message assistant made of a conversation; support: the platform's
    -- own conversations, noted without asking (reason support)
    kind        TEXT NOT NULL CHECK (kind IN ('store_chat', 'rider_chat', 'group', 'assist_case', 'support')),
    target_id   BIGINT NOT NULL,
    branch_id   BIGINT,
    customer_id BIGINT,
    reason      TEXT NOT NULL CHECK (reason IN ('report', 'support', 'dispute', 'other')),
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    ip          TEXT NOT NULL DEFAULT '',
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (reason <> 'other' OR note <> '')
);
CREATE INDEX admin_view_logs_at ON admin_view_logs (at DESC);
CREATE INDEX admin_view_logs_user ON admin_view_logs (user_id, at DESC);
CREATE INDEX admin_view_logs_target ON admin_view_logs (kind, target_id, at DESC);

-- one alert an hour per account that opened too many
CREATE TABLE admin_view_alerts (
    user_id BIGINT NOT NULL REFERENCES users(id),
    hour    TIMESTAMPTZ NOT NULL,
    views   INT NOT NULL,
    PRIMARY KEY (user_id, hour)
);

-- The codes stores text to sell a card or top up an account, per number
-- (docs/SECURITY_REVIEW_NEW_MODULES.md R9: how often a store may text one).
CREATE INDEX wallet_verifications_phone ON wallet_verifications (phone, created_at DESC);

-- An address's readings of the day, when nobody signed in reads (R26: at
-- most so many count).
CREATE INDEX news_seen_who ON news_seen (who, day);
-- a link passed on, opened: once a reader a day for each code, apart from
-- the reading (one address is one reader, but each link was opened)
ALTER TABLE news_seen DROP CONSTRAINT news_seen_kind_check,
    ADD CONSTRAINT news_seen_kind_check CHECK (kind IN ('read', 'done', 'open'));

-- +goose Down
DELETE FROM news_seen WHERE kind = 'open';
ALTER TABLE news_seen DROP CONSTRAINT news_seen_kind_check,
    ADD CONSTRAINT news_seen_kind_check CHECK (kind IN ('read', 'done'));
DROP INDEX news_seen_who;
DROP INDEX wallet_verifications_phone;
DROP TABLE admin_view_alerts;
DROP TABLE admin_view_logs;
ALTER TABLE sessions DROP COLUMN seen_at;
DROP TABLE login_failures;
DROP TABLE login_tickets;
DROP TABLE user_backup_codes;
ALTER TABLE users DROP COLUMN totp_step, DROP COLUMN totp_on_at, DROP COLUMN totp_secret;
