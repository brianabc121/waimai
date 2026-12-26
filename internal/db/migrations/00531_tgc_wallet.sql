-- +goose Up
-- 广场分类信息竞价推广第二批上①（docs/LISTING_ADS_DESIGN.md §8.2、§9.4、§12、§13.2，
-- 规则 TG93–TG97，余额 W80、W83、W84）：个人推广金。个人（顾客）为“推一推”先充的钱，
-- 单独一本账：每人每种币种一本，四个账户挂在顾客身上（不属于任何门店、商户），
-- 先充后用、永远不欠；只有线下转账一条路进来（平台确认到账才记），只退回当初付款的账户，
-- 平台不送。和商家推广金、商家余额、服务费、店铺余额、储值、次卡之间没有任何凭证往来。
-- 点击扣钱（tgc_charge、tgc_click_back）和推一推在第二批上②。

-- ---- the books (BALANCE_CHECK.md §2.2) ----
-- Four accounts of a person's 推广金, one set per currency: tgc_balance what
-- it holds now (≥ 0), tgc_paid what transfers brought in (≤ 0), tgc_spent
-- what the clicks took (≥ 0), tgc_out what the platform paid back (≥ 0).
-- The four add up to 0 (W80). Six journals move them, each only them (W84).
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check',
                ARRAY['tgc_balance', 'tgc_paid', 'tgc_spent', 'tgc_out']),
            ('wallet_journals', 'wallet_journals_kind_check',
                ARRAY['tgc_pay', 'tgc_pay_revoke', 'tgc_charge', 'tgc_click_back', 'tgc_refund', 'tgc_refund_revoke']))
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
-- W84 a tgc_ journal moves a person's 推广金's accounts only
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('tgc_pay', 'tgc_balance', false), ('tgc_pay', 'tgc_paid', false),
    ('tgc_pay_revoke', 'tgc_balance', false), ('tgc_pay_revoke', 'tgc_paid', false),
    ('tgc_charge', 'tgc_balance', false), ('tgc_charge', 'tgc_spent', false),
    ('tgc_click_back', 'tgc_balance', false), ('tgc_click_back', 'tgc_spent', false),
    ('tgc_refund', 'tgc_balance', false), ('tgc_refund', 'tgc_out', false),
    ('tgc_refund_revoke', 'tgc_balance', false), ('tgc_refund_revoke', 'tgc_out', false)
    ON CONFLICT DO NOTHING;

-- A person's 推广金 is the person's, of no store and no merchant: like the
-- platform's balance it is in the book without a store (W15), its four
-- accounts the customer's (customer_id), what it holds never below 0. Its
-- journals are of no store either (branch_id NULL, as platform_adjust's).
-- The rest of each constraint is as it was (00435, 00169, 00085).
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_' OR left(kind, 4) = 'tgc_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived',
            'mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee', 'mb_back', 'mb_tg',
            'tg_balance', 'tg_paid', 'tg_from_mb', 'tg_spent', 'tg_out'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'mb_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'tg_' OR merchant_id IS NOT NULL));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_customer,
    ADD CONSTRAINT wallet_accounts_customer CHECK ((kind IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal', 'tgc_balance', 'tgc_paid', 'tgc_spent', 'tgc_out')) = (customer_id IS NOT NULL));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_not_negative,
    ADD CONSTRAINT wallet_accounts_not_negative CHECK (kind NOT IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal', 'tgc_balance') OR balance >= 0);
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_scope,
    ADD CONSTRAINT wallet_journals_scope CHECK ((kind = 'platform_adjust' OR left(kind, 4) = 'tgc_') = (branch_id IS NULL));

-- ---- the photo of a transfer (TG94, W83) ----
-- A person's photo of a transfer is kept with the merchants' (fee_files,
-- kind proof), the person's (customer_id). A photo is of one transfer in
-- the three books together (服务费付款、商家推广金、个人推广金): the same
-- upload is used once (its id), and so are the same bytes uploaded again
-- (sha256, when the bytes were read).
ALTER TABLE fee_files
    ADD COLUMN customer_id BIGINT REFERENCES customers(id),
    ADD COLUMN sha256 BYTEA CHECK (sha256 IS NULL OR length(sha256) = 32),
    DROP CONSTRAINT fee_files_whose,
    ADD CONSTRAINT fee_files_whose CHECK ((kind = 'proof') = (merchant_id IS NOT NULL OR customer_id IS NOT NULL)
        AND (merchant_id IS NULL OR customer_id IS NULL) AND (customer_id IS NULL OR branch_id IS NULL));
CREATE INDEX fee_files_sha256 ON fee_files (sha256) WHERE sha256 IS NOT NULL;
CREATE INDEX fee_files_customer ON fee_files (customer_id, id DESC) WHERE customer_id IS NOT NULL;

-- ---- the limits (TG94, Q9) ----
-- by currency, as the book is: a transfer in at least and at most so much,
-- the 推广金 holds at most so much (no more top-ups once there), a 推一推
-- takes at least so much a day. The Philippines to begin with: ₱100–₱5,000,
-- at most ₱20,000, ₱20 a day.
CREATE TABLE tgc_limits (
    currency   TEXT PRIMARY KEY CHECK (length(currency) = 3),
    topup_min  BIGINT NOT NULL CHECK (topup_min > 0),
    topup_max  BIGINT NOT NULL,
    cap        BIGINT NOT NULL,
    min_daily  BIGINT NOT NULL CHECK (min_daily > 0),
    updated_by BIGINT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tgc_limits_order CHECK (topup_max >= topup_min AND cap >= topup_max)
);
INSERT INTO tgc_limits (currency, topup_min, topup_max, cap, min_daily) VALUES ('PHP', 10000, 500000, 2000000, 2000);

-- ---- a transfer in (TG94, W83) ----
-- What a person says they transferred to the platform for their 推一推,
-- with the photo of it, to one of the platform's accounts (the same as the
-- merchants'), and from which account of theirs (sealed: the platform pays
-- back only to it; the page shows its last characters). Booked once when the
-- platform confirms what arrived (tgc_pay:<id>); found wrong, revoked by a
-- journal the other way (tgc_pay_revoke:<id>), never rewritten.
CREATE TABLE tgc_topups (
    id           BIGSERIAL PRIMARY KEY,
    customer_id  BIGINT NOT NULL REFERENCES customers(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    amount       BIGINT NOT NULL CHECK (amount > 0),
    account_id   BIGINT NOT NULL REFERENCES fee_pay_accounts(id),
    method       TEXT NOT NULL CHECK (char_length(method) BETWEEN 1 AND 60),
    paid_at      TIMESTAMPTZ NOT NULL,
    ref_tail     TEXT NOT NULL CHECK (ref_tail ~ '^[0-9A-Za-z]{4,8}$'),
    proof_file   BIGINT NOT NULL REFERENCES fee_files(id),
    payer        BYTEA NOT NULL,
    payer_tail   TEXT NOT NULL CHECK (char_length(payer_tail) BETWEEN 1 AND 4),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    status       TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted', 'confirmed', 'rejected', 'withdrawn', 'revoked')),
    confirmed    BIGINT CHECK (confirmed > 0),
    decided_by   BIGINT,
    decided_at   TIMESTAMPTZ,
    decide_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(decide_note) <= 200),
    revoked_by   BIGINT,
    revoked_at   TIMESTAMPTZ,
    revoke_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(revoke_note) <= 200),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tgc_topups_confirmed CHECK ((status IN ('confirmed', 'revoked')) = (confirmed IS NOT NULL AND decided_by IS NOT NULL)),
    CONSTRAINT tgc_topups_decided CHECK ((status = 'submitted') = (decided_at IS NULL)),
    CONSTRAINT tgc_topups_revoked CHECK ((status = 'revoked') = (revoked_at IS NOT NULL AND revoke_note <> ''))
);
CREATE INDEX tgc_topups_customer ON tgc_topups (customer_id, id DESC);
CREATE INDEX tgc_topups_waiting ON tgc_topups (id) WHERE status = 'submitted';
CREATE UNIQUE INDEX tgc_topups_proof_once ON tgc_topups (proof_file);

-- ---- paid back (TG95, W83) ----
-- A person asks for what is left back; the platform sends it outside the
-- system, only to the account of the top-up confirmed last (topup_id, its
-- last characters kept here as it was), and writes the day and the
-- transfer's reference, which books it (tgc_refund:<id>). One request of a
-- person and currency waits at a time.
CREATE TABLE tgc_refunds (
    id           BIGSERIAL PRIMARY KEY,
    customer_id  BIGINT NOT NULL REFERENCES customers(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    amount       BIGINT NOT NULL CHECK (amount > 0),
    topup_id     BIGINT NOT NULL REFERENCES tgc_topups(id),
    payer_tail   TEXT NOT NULL CHECK (char_length(payer_tail) BETWEEN 1 AND 4),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    status       TEXT NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'paid', 'rejected', 'withdrawn', 'revoked')),
    paid         BIGINT CHECK (paid > 0),
    paid_on      DATE,
    transfer_ref TEXT NOT NULL DEFAULT '' CHECK (char_length(transfer_ref) <= 100),
    decided_by   BIGINT,
    decided_at   TIMESTAMPTZ,
    decide_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(decide_note) <= 200),
    revoked_by   BIGINT,
    revoked_at   TIMESTAMPTZ,
    revoke_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(revoke_note) <= 200),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tgc_refunds_paid CHECK ((status IN ('paid', 'revoked')) = (paid IS NOT NULL AND paid_on IS NOT NULL AND transfer_ref <> ''
        AND decided_by IS NOT NULL)),
    CONSTRAINT tgc_refunds_decided CHECK ((status = 'asked') = (decided_at IS NULL)),
    CONSTRAINT tgc_refunds_revoked CHECK ((status = 'revoked') = (revoked_at IS NOT NULL AND revoke_note <> ''))
);
CREATE INDEX tgc_refunds_customer ON tgc_refunds (customer_id, id DESC);
CREATE UNIQUE INDEX tgc_refunds_waiting ON tgc_refunds (customer_id, currency) WHERE status = 'asked';

-- +goose Down
DROP TABLE tgc_refunds;
DROP TABLE tgc_topups;
DROP TABLE tgc_limits;
DELETE FROM fee_files WHERE customer_id IS NOT NULL;
ALTER TABLE fee_files DROP CONSTRAINT fee_files_whose, DROP COLUMN sha256, DROP COLUMN customer_id,
    ADD CONSTRAINT fee_files_whose CHECK ((kind = 'proof') = (merchant_id IS NOT NULL));
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_scope,
    ADD CONSTRAINT wallet_journals_scope CHECK ((kind = 'platform_adjust') = (branch_id IS NULL));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_not_negative,
    ADD CONSTRAINT wallet_accounts_not_negative CHECK (kind NOT IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal') OR balance >= 0);
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_customer,
    ADD CONSTRAINT wallet_accounts_customer CHECK ((kind IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal')) = (customer_id IS NOT NULL));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived',
            'mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee', 'mb_back', 'mb_tg',
            'tg_balance', 'tg_paid', 'tg_from_mb', 'tg_spent', 'tg_out'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'mb_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'tg_' OR merchant_id IS NOT NULL));
DELETE FROM wallet_journal_rules WHERE starts_with(journal_kind, 'tgc_');
