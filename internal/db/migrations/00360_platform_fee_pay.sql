-- +goose Up
-- 平台服务费，第二批：付款 (docs/PLATFORM_FEE_DESIGN.md §4.5, §4.7, §13.2;
-- rules W65–W67 of docs/BALANCE_CHECK.md). A merchant pays what it owes by
-- a transfer outside this system and says so with a photo; the platform
-- confirms what arrived. The platform may also write a receipt itself, take
-- off part of what is owed, correct a mistake, pay a payment ahead back, and
-- sets what it owes a store for its coupons against what the merchant owes.
-- Nothing is locked for what is owed yet (the third batch).

-- ---- the books (BALANCE_CHECK.md §2) ----
-- Three more accounts of a merchant's fee book, each ≥ 0: fee_received what
-- the platform confirmed it got (less what it paid back), fee_offset what
-- coupon statements were set against, fee_waived what the platform took off.
-- The five add up to 0 (W63), so what is owed = charged − received − offset
-- − waived.
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['fee_received', 'fee_offset', 'fee_waived']),
            ('wallet_journals', 'wallet_journals_kind_check',
                ARRAY['fee_pay', 'fee_pay_revoke', 'fee_offset', 'fee_waive', 'fee_adjust', 'fee_refund']))
            v(tbl, con, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        CONTINUE WHEN r.more <@ have;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL));
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('fee_pay', 'fee_due', false), ('fee_pay', 'fee_received', false),
    ('fee_pay_revoke', 'fee_due', false), ('fee_pay_revoke', 'fee_received', false),
    ('fee_offset', 'fee_due', false), ('fee_offset', 'fee_offset', false),
    ('fee_waive', 'fee_due', false), ('fee_waive', 'fee_waived', false),
    ('fee_adjust', 'fee_due', false), ('fee_adjust', 'fee_charged', false),
    ('fee_refund', 'fee_due', false), ('fee_refund', 'fee_received', false)
    ON CONFLICT DO NOTHING;

-- ---- pictures: a payment's proof, a receiving account's code ----
-- Private: a proof to its merchant and the platform, a code to who is
-- signed in to a back office.
CREATE TABLE fee_files (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('proof', 'qr')),
    merchant_id BIGINT REFERENCES merchants(id),
    branch_id   BIGINT REFERENCES branches(id),
    image       BYTEA,
    object      TEXT,
    created_by  BIGINT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fee_files_whose CHECK ((kind = 'proof') = (merchant_id IS NOT NULL)),
    CONSTRAINT fee_files_kept CHECK (image IS NOT NULL OR object IS NOT NULL)
);

-- Where the platform is paid (§4.7), a country's ways: a bank account, a
-- wallet. The currency is the country's; a merchant paying a book of that
-- currency is shown them.
CREATE TABLE fee_pay_accounts (
    id         BIGSERIAL PRIMARY KEY,
    country    TEXT NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    currency   TEXT NOT NULL CHECK (length(currency) = 3),
    title      TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 60),
    holder     TEXT NOT NULL DEFAULT '' CHECK (char_length(holder) <= 100),
    account_no TEXT NOT NULL DEFAULT '' CHECK (char_length(account_no) <= 100),
    note       TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    qr_file    BIGINT REFERENCES fee_files(id),
    active     BOOLEAN NOT NULL DEFAULT true,
    sort       INT NOT NULL DEFAULT 0,
    created_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX fee_pay_accounts_currency ON fee_pay_accounts (currency, sort, id) WHERE active;

-- A payment (§4.7): what a merchant says it sent ('merchant': submitted,
-- then confirmed at what arrived, rejected with why, or withdrawn by the
-- merchant before either), or a receipt the platform wrote itself
-- ('platform': confirmed from the start). A confirmed one is booked once
-- (fee_pay, key fee_pay:<id>, W65); found wrong, it is revoked by a
-- journal the other way, never rewritten.
CREATE TABLE fee_payments (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    source       TEXT NOT NULL CHECK (source IN ('merchant', 'platform')),
    amount       BIGINT NOT NULL CHECK (amount > 0),
    account_id   BIGINT REFERENCES fee_pay_accounts(id),
    method       TEXT NOT NULL DEFAULT '' CHECK (char_length(method) <= 60),
    paid_at      TIMESTAMPTZ,
    ref_tail     TEXT NOT NULL DEFAULT '' CHECK (ref_tail ~ '^[0-9A-Za-z]{0,8}$'),
    proof_file   BIGINT REFERENCES fee_files(id),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    due_then     BIGINT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted', 'confirmed', 'rejected', 'withdrawn', 'revoked')),
    confirmed    BIGINT CHECK (confirmed > 0),
    decided_by   BIGINT,
    decided_at   TIMESTAMPTZ,
    decide_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(decide_note) <= 200),
    revoked_by   BIGINT,
    revoked_at   TIMESTAMPTZ,
    revoke_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(revoke_note) <= 200),
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fee_payments_confirmed CHECK ((status IN ('confirmed', 'revoked')) = (confirmed IS NOT NULL)),
    CONSTRAINT fee_payments_decided CHECK ((status = 'submitted') = (decided_at IS NULL)),
    CONSTRAINT fee_payments_revoked CHECK ((status = 'revoked') = (revoked_at IS NOT NULL)),
    CONSTRAINT fee_payments_platform CHECK (source = 'merchant' OR status IN ('confirmed', 'revoked'))
);
CREATE INDEX fee_payments_merchant ON fee_payments (merchant_id, id DESC);
CREATE INDEX fee_payments_waiting ON fee_payments (id) WHERE status = 'submitted';

-- ---- what the platform owes for its coupons, set against the fees (§4.7, W66) ----
-- fee_offset: how much of the statement went against what the merchant
-- owed when the statement was written; what is transferred is amount −
-- fee_offset. fee_offset_at: when that was looked at (once a statement).
ALTER TABLE platform_settlements ADD COLUMN fee_offset BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN fee_offset_at TIMESTAMPTZ,
    ADD CONSTRAINT platform_settlements_fee_offset CHECK (fee_offset BETWEEN 0 AND amount AND (fee_offset = 0 OR fee_offset_at IS NOT NULL));
-- the statements written before this are not looked at again
UPDATE platform_settlements SET fee_offset_at = created_at;

-- ---- notices ----
-- A higher rate is told to the merchants it will count for (§4.8), once.
ALTER TABLE fee_rates ADD COLUMN raise BOOLEAN NOT NULL DEFAULT false;
CREATE TABLE fee_rate_notes (
    rate_id   BIGINT PRIMARY KEY REFERENCES fee_rates(id),
    merchants INT NOT NULL DEFAULT 0,
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- A month's statement is told once it is over (§4.5), once a book.
CREATE TABLE fee_statement_notes (
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    currency    TEXT NOT NULL,
    month       DATE NOT NULL,
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, currency, month)
);

-- +goose Down
DROP TABLE fee_statement_notes;
DROP TABLE fee_rate_notes;
ALTER TABLE fee_rates DROP COLUMN raise;
ALTER TABLE platform_settlements DROP CONSTRAINT platform_settlements_fee_offset, DROP COLUMN fee_offset_at, DROP COLUMN fee_offset;
DROP TABLE fee_payments;
DROP TABLE fee_pay_accounts;
DROP TABLE fee_files;
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('fee_pay', 'fee_pay_revoke', 'fee_offset', 'fee_waive', 'fee_adjust', 'fee_refund');
