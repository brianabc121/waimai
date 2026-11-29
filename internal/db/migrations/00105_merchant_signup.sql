-- +goose Up
-- Merchants open their own store (docs/MERCHANT_SIGNUP_DESIGN.md, first
-- part): an account with a verified mobile number, a store that starts
-- "getting ready" until its owner opens it, a link to try ordering while it
-- is, and the codes texted for signing up and for a forgotten password.

-- A verified number belongs to one account; numbers typed in by hand before
-- (phone_verified_at empty) are left as they are.
ALTER TABLE users ADD COLUMN phone_verified_at TIMESTAMPTZ;
CREATE UNIQUE INDEX users_verified_phone ON users (phone) WHERE phone_verified_at IS NOT NULL;

-- What a texted code is for: a code sent to sign a customer in does not open
-- a store, and the other way round.
ALTER TABLE phone_verifications ADD COLUMN purpose TEXT NOT NULL DEFAULT 'customer'
    CHECK (purpose IN ('customer', 'merchant_signup', 'password_reset', 'phone_bind'));
CREATE INDEX phone_verifications_purpose_idx ON phone_verifications (phone, purpose, created_at DESC);

-- source: who opened the store. A self-service store keeps where the sign-up
-- came from, and until when it is a new store (§8.2).
ALTER TABLE merchants
    ADD COLUMN source TEXT NOT NULL DEFAULT 'platform' CHECK (source IN ('platform', 'self')),
    ADD COLUMN signup_ip TEXT NOT NULL DEFAULT '',
    ADD COLUMN signup_device TEXT NOT NULL DEFAULT '' CHECK (length(signup_device) <= 64),
    ADD COLUMN signup_from TEXT NOT NULL DEFAULT '' CHECK (signup_from IN ('', 'site', 'login', 'me', 'other')),
    ADD COLUMN new_until TIMESTAMPTZ,
    ADD COLUMN reviewed_at TIMESTAMPTZ,
    ADD COLUMN reviewed_by BIGINT REFERENCES users(id);

-- opened_at empty: the store is getting ready. Customers see it as "opening
-- soon" and cannot order; staff can do everything. Every store there is now
-- has been open all along.
ALTER TABLE branches
    ADD COLUMN opened_at TIMESTAMPTZ,
    ADD COLUMN business_type TEXT NOT NULL DEFAULT ''
        CHECK (business_type IN ('', 'quick', 'full', 'tea', 'bakery', 'mart', 'other')),
    ADD COLUMN service_modes TEXT[] NOT NULL DEFAULT '{}'
        CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in']),
    -- the link to try ordering is derived from this nonce and the server's
    -- secret; a new nonce ends the old link (at most 5 a day)
    ADD COLUMN try_nonce BYTEA,
    ADD COLUMN try_day DATE,
    ADD COLUMN try_count INT NOT NULL DEFAULT 0;
UPDATE branches SET opened_at = created_at;

-- Every finished or refused sign-up, for the per-address cap (§8.5).
CREATE TABLE signup_attempts (
    id          BIGSERIAL PRIMARY KEY,
    ip          TEXT NOT NULL DEFAULT '',
    device      TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL DEFAULT '',
    outcome     TEXT NOT NULL CHECK (outcome IN ('created', 'limited', 'robot', 'phone_taken', 'closed')),
    merchant_id BIGINT REFERENCES merchants(id),
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX signup_attempts_ip ON signup_attempts (ip, at DESC) WHERE ip <> '';
CREATE INDEX signup_attempts_at ON signup_attempts (at DESC);

-- Applications sent from the customer's "My" page no longer wait for the
-- platform: whoever is still waiting is told to open the store themselves.
ALTER TABLE merchant_applications DROP CONSTRAINT merchant_applications_status_check;
ALTER TABLE merchant_applications ADD CONSTRAINT merchant_applications_status_check
    CHECK (status IN ('pending', 'approved', 'rejected', 'self_signup'));
INSERT INTO customer_messages (customer_id, kind, title, title_en, body, body_en, link, msg_key, msg_args)
SELECT customer_id, 'service', '现在可以直接开店了：' || store_name, 'You can now open your store yourself: ' || store_name,
       '不用等平台审核了：注册后马上进商家后台，按开店引导一步步做好，自己点“开始营业”。',
       'No need to wait for the platform: sign up, follow the opening guide in the back office and open when you are ready.',
       '/signup?from=me', 'apply_self', jsonb_build_object('store', store_name)
FROM merchant_applications WHERE status = 'pending' AND source = 'app' AND customer_id IS NOT NULL;
UPDATE merchant_applications SET status = 'self_signup', decided_at = now(),
       reply = '现在可以直接开店了 / You can now open your store yourself'
WHERE status = 'pending' AND source = 'app';

-- +goose Down
UPDATE merchant_applications SET status = 'pending', decided_at = NULL, reply = '' WHERE status = 'self_signup';
ALTER TABLE merchant_applications DROP CONSTRAINT merchant_applications_status_check;
ALTER TABLE merchant_applications ADD CONSTRAINT merchant_applications_status_check
    CHECK (status IN ('pending', 'approved', 'rejected'));
DROP TABLE signup_attempts;
ALTER TABLE branches DROP COLUMN opened_at, DROP COLUMN business_type, DROP COLUMN service_modes,
    DROP COLUMN try_nonce, DROP COLUMN try_day, DROP COLUMN try_count;
ALTER TABLE merchants DROP COLUMN source, DROP COLUMN signup_ip, DROP COLUMN signup_device, DROP COLUMN signup_from,
    DROP COLUMN new_until, DROP COLUMN reviewed_at, DROP COLUMN reviewed_by;
DROP INDEX phone_verifications_purpose_idx;
ALTER TABLE phone_verifications DROP COLUMN purpose;
DROP INDEX users_verified_phone;
ALTER TABLE users DROP COLUMN phone_verified_at;
