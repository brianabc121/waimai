-- +goose Up
-- New stores and the platform's checks on them (docs/MERCHANT_SIGNUP_DESIGN.md
-- §8, §9): the self-service sign-up settings, the limits of a store's first
-- weeks, the warning signs the platform looks at, and stores that never open.

-- The platform's settings of the self-service sign-up (§9.4), one row. The
-- keys of the human check (Turnstile) are with the other keys, in
-- platform_settings.
CREATE TABLE signup_settings (
    id               BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    enabled          BOOLEAN NOT NULL DEFAULT true,
    -- auto: a store opens when its owner says so; platform: the owner asks
    -- and the platform agrees (§8.6, for when fake stores come in numbers)
    approval         TEXT NOT NULL DEFAULT 'auto' CHECK (approval IN ('auto', 'platform')),
    -- where stores may be opened: the number's country and the store's; empty is everywhere
    countries        TEXT[] NOT NULL DEFAULT '{}',
    per_ip_day       INT NOT NULL DEFAULT 3 CHECK (per_ip_day BETWEEN 1 AND 1000),
    new_days         INT NOT NULL DEFAULT 30 CHECK (new_days BETWEEN 1 AND 365),
    -- a new store's limits (§8.2)
    new_sms_day      INT NOT NULL DEFAULT 50 CHECK (new_sms_day BETWEEN 0 AND 100000),
    new_vision_day   INT NOT NULL DEFAULT 20 CHECK (new_vision_day BETWEEN 0 AND 10000),
    new_staff_max    INT NOT NULL DEFAULT 10 CHECK (new_staff_max BETWEEN 0 AND 10000),
    new_upload_mb    INT NOT NULL DEFAULT 500 CHECK (new_upload_mb BETWEEN 1 AND 1000000),
    new_stored_value BOOLEAN NOT NULL DEFAULT false,
    -- customers' reports that take a new store off the mall
    report_hide      INT NOT NULL DEFAULT 2 CHECK (report_hide BETWEEN 1 AND 100),
    -- stores still getting ready, with no order, after this many days are archived
    archive_days     INT NOT NULL DEFAULT 90 CHECK (archive_days BETWEEN 14 AND 3650),
    -- well-known names: a store named like one is marked, never refused
    brands           TEXT[] NOT NULL DEFAULT '{}',
    -- codes texted on the whole platform in 24 hours that call for a look
    otp_alert_day    INT NOT NULL DEFAULT 2000 CHECK (otp_alert_day BETWEEN 1 AND 10000000),
    -- shown on the sign-up page while it is closed: how to reach the platform
    contact          TEXT NOT NULL DEFAULT '' CHECK (length(contact) <= 200),
    updated_by       BIGINT REFERENCES users(id),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO signup_settings DEFAULT VALUES;

-- Warning signs on a merchant (§8.3), raised by the system for the platform
-- to look at. A cleared one stays as a record; one of each kind is open at a time.
CREATE TABLE merchant_flags (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    kind        TEXT NOT NULL CHECK (kind IN ('same_ip', 'brand', 'phone_country', 'repeat', 'reported',
                    'sms_cap', 'cancels', 'idle')),
    detail      TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 500),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    cleared_at  TIMESTAMPTZ,
    cleared_by  BIGINT REFERENCES users(id)
);
CREATE UNIQUE INDEX merchant_flags_open ON merchant_flags (merchant_id, kind) WHERE cleared_at IS NULL;
CREATE INDEX merchant_flags_merchant ON merchant_flags (merchant_id, created_at DESC);

-- Texts a store sent a day (order updates, queue calls, chat reminders):
-- a new store stops at its daily cap.
CREATE TABLE store_sms_days (
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    day       DATE NOT NULL,
    sent      INT NOT NULL DEFAULT 0,
    refused   INT NOT NULL DEFAULT 0,
    PRIMARY KEY (branch_id, day)
);

-- a sign-up refused for the country it is from
ALTER TABLE signup_attempts DROP CONSTRAINT signup_attempts_outcome_check;
ALTER TABLE signup_attempts ADD CONSTRAINT signup_attempts_outcome_check
    CHECK (outcome IN ('created', 'limited', 'robot', 'phone_taken', 'closed', 'country'));

-- open_requested_at: the owner asked to open while the platform's agreement
-- is needed (§8.6).
ALTER TABLE branches ADD COLUMN open_requested_at TIMESTAMPTZ;

-- archived_at: suspended by the system because the store never opened
-- (§8.7); its owner can bring it back. restored_at: when the owner last did,
-- from which the days until archiving count again.
ALTER TABLE merchants ADD COLUMN archived_at TIMESTAMPTZ, ADD COLUMN restored_at TIMESTAMPTZ;

-- the merchants within their time as a new store, for the platform's list
CREATE INDEX merchants_new ON merchants (new_until) WHERE source = 'self' AND reviewed_at IS NULL AND deleted_at IS NULL;

-- +goose Down
DROP INDEX merchants_new;
ALTER TABLE merchants DROP COLUMN archived_at, DROP COLUMN restored_at;
ALTER TABLE branches DROP COLUMN open_requested_at;
DROP TABLE store_sms_days;
DELETE FROM signup_attempts WHERE outcome = 'country';
ALTER TABLE signup_attempts DROP CONSTRAINT signup_attempts_outcome_check;
ALTER TABLE signup_attempts ADD CONSTRAINT signup_attempts_outcome_check
    CHECK (outcome IN ('created', 'limited', 'robot', 'phone_taken', 'closed'));
DROP TABLE merchant_flags;
DROP TABLE signup_settings;
