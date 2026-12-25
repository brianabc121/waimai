-- +goose Up
-- 推广金 (docs/MALL_ADS_DESIGN.md §9, the first batch; rules W73, W76–W78 of
-- docs/BALANCE_CHECK.md). What a merchant pays ahead for its ads in the mall
-- is a third book beside its balance with the platform and its platform
-- fees: one per merchant and currency, in the merchant's book, paid first
-- and spent after, never below 0. Money comes in only by a transfer the
-- platform found in its account, or by an administrator moving it out of
-- the merchant's balance (one line in each book, each with its note); it
-- leaves by the clicks (the second batch) and by what the platform pays
-- back. Nothing moves between it and the other two by itself.

-- ---- the books (BALANCE_CHECK.md §2) ----
-- Five accounts of a merchant's 推广金, one set per currency: tg_balance
-- what it holds now (≥ 0), tg_paid what transfers brought in (≤ 0),
-- tg_from_mb what was moved in out of its balance (≤ 0), tg_spent what the
-- clicks took (≥ 0), tg_out what the platform paid back (≥ 0). The five add
-- up to 0 (W73). The balance has one more account, mb_tg, what was moved
-- out of it to the 推广金 (≥ 0): its six add up to 0 (W70).
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check',
                ARRAY['tg_balance', 'tg_paid', 'tg_from_mb', 'tg_spent', 'tg_out', 'mb_tg']),
            ('wallet_journals', 'wallet_journals_kind_check',
                ARRAY['tg_pay', 'tg_pay_revoke', 'mb_to_tg', 'mb_to_tg_revoke', 'tg_from_mb', 'tg_from_mb_revoke', 'tg_refund',
                    'tg_refund_revoke']))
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
-- a merchant's only, as the balance's and the fees' (00402)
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
-- W78 a tg_ journal moves the 推广金's accounts only; mb_to_tg the balance's
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('tg_pay', 'tg_balance', false), ('tg_pay', 'tg_paid', false),
    ('tg_pay_revoke', 'tg_balance', false), ('tg_pay_revoke', 'tg_paid', false),
    ('mb_to_tg', 'mb_balance', false), ('mb_to_tg', 'mb_tg', false),
    ('mb_to_tg_revoke', 'mb_balance', false), ('mb_to_tg_revoke', 'mb_tg', false),
    ('tg_from_mb', 'tg_balance', false), ('tg_from_mb', 'tg_from_mb', false),
    ('tg_from_mb_revoke', 'tg_balance', false), ('tg_from_mb_revoke', 'tg_from_mb', false),
    ('tg_refund', 'tg_balance', false), ('tg_refund', 'tg_out', false),
    ('tg_refund_revoke', 'tg_balance', false), ('tg_refund_revoke', 'tg_out', false)
    ON CONFLICT DO NOTHING;

-- A journal of a merchant's book is done at one of the merchant's stores of
-- its currency (W47). The 推广金, like the balance and the fees (00400),
-- is the merchant's whichever store: only whose store it is is asked. The
-- rest of the function is as it was (00400).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_post_journal(p_kind TEXT, p_idem TEXT, p_branch BIGINT, p_currency TEXT, p_order BIGINT,
    p_refund BIGINT, p_topup BIGINT, p_cashout BIGINT, p_actor_type TEXT, p_actor_id BIGINT, p_approved BIGINT,
    p_note TEXT, p_reverses BIGINT, p_accounts BIGINT[], p_amounts BIGINT[], p_at TIMESTAMPTZ DEFAULT NULL,
    OUT o_id BIGINT, OUT o_fresh BOOLEAN)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    s BIGINT := 0;
    n INT := 0;
    i INT;
    m BIGINT;
    was wallet_journals;
BEGIN
    IF COALESCE(array_length(p_accounts, 1), 0) <> COALESCE(array_length(p_amounts, 1), 0) THEN
        RAISE EXCEPTION 'wallet journal %: accounts and amounts differ in number', p_idem;
    END IF;
    FOR i IN 1 .. COALESCE(array_length(p_amounts, 1), 0) LOOP
        IF p_amounts[i] <> 0 THEN
            s := s + p_amounts[i];
            n := n + 1;
        END IF;
    END LOOP;
    IF n < 2 OR s <> 0 THEN
        RAISE EXCEPTION 'wallet journal % does not balance', p_idem;
    END IF;
    SELECT max(w.merchant_id) INTO m FROM wallet_accounts w WHERE w.id = ANY (p_accounts);
    IF m IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.id = p_branch AND b.merchant_id = m
            AND (b.currency = p_currency OR starts_with(p_kind, 'fee_') OR starts_with(p_kind, 'mb_') OR starts_with(p_kind, 'tg_'))) THEN
        RAISE EXCEPTION 'wallet journal % of merchant %''s book is not done at one of its stores of %', p_idem, m, p_currency;
    END IF;
    INSERT INTO wallet_journals (kind, idem_key, branch_id, merchant_id, currency, order_id, refund_id, topup_id, cashout_id,
        actor_type, actor_id, approved_by, note, reverses, created_at)
        VALUES (p_kind, p_idem, p_branch, m, p_currency, p_order, p_refund, p_topup, p_cashout, COALESCE(p_actor_type, ''),
            p_actor_id, p_approved, left(COALESCE(p_note, ''), 200), p_reverses, COALESCE(p_at, now()))
        ON CONFLICT (idem_key) DO NOTHING RETURNING id INTO o_id;
    IF o_id IS NULL THEN
        SELECT * INTO was FROM wallet_journals WHERE idem_key = p_idem;
        o_id := was.id;
        o_fresh := false;
        IF was.kind <> p_kind OR was.branch_id IS DISTINCT FROM p_branch OR was.currency <> p_currency OR EXISTS (
            SELECT 1 FROM (SELECT p.account_id AS a, sum(p.amount) AS m FROM wallet_postings p WHERE p.journal_id = was.id GROUP BY 1) x
            FULL JOIN (SELECT t.a, sum(t.m) AS m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 GROUP BY 1) y USING (a)
            WHERE x.m IS DISTINCT FROM y.m) THEN
            RAISE EXCEPTION 'wallet journal % is in the books already (journal %) as another: the same key, not the same kind, store, currency or postings',
                p_idem, was.id;
        END IF;
        RETURN;
    END IF;
    o_fresh := true;
    INSERT INTO wallet_postings (journal_id, account_id, amount)
        SELECT o_id, t.a, t.m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 ORDER BY t.a;
END $$;
-- +goose StatementEnd

-- ---- a transfer in (TG44, W76) ----
-- What a merchant's owner says it transferred to the platform for its ads,
-- with the photo of it, to one of the platform's accounts (fee_pay_accounts:
-- the same ones as for the fees); or what the platform got itself (source
-- platform: confirmed at once). Booked once when the platform confirms what
-- arrived (tg_pay:<id>); found wrong, revoked by a journal the other way
-- (tg_pay_revoke:<id>), never rewritten. A photo is of one transfer: of one
-- top-up here, and of no payment of the fees (the photo's row is held
-- while that is looked for, here and there).
CREATE TABLE tg_topups (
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
    CONSTRAINT tg_topups_confirmed CHECK ((status IN ('confirmed', 'revoked')) = (confirmed IS NOT NULL)),
    CONSTRAINT tg_topups_decided CHECK ((status = 'submitted') = (decided_at IS NULL)),
    CONSTRAINT tg_topups_revoked CHECK ((status = 'revoked') = (revoked_at IS NOT NULL)),
    CONSTRAINT tg_topups_platform CHECK (source = 'merchant' OR status IN ('confirmed', 'revoked')),
    CONSTRAINT tg_topups_proof CHECK (source = 'platform' OR proof_file IS NOT NULL)
);
CREATE INDEX tg_topups_merchant ON tg_topups (merchant_id, id DESC);
CREATE INDEX tg_topups_waiting ON tg_topups (id) WHERE status = 'submitted';
CREATE UNIQUE INDEX tg_topups_proof_once ON tg_topups (proof_file) WHERE proof_file IS NOT NULL;

-- ---- paid back (TG47) ----
-- A merchant's owner asks for what is left of its 推广金 back, saying where
-- to send it; the platform sends it outside the system and writes the day
-- and the transfer's reference, which books it (tg_refund:<id>). What came
-- in out of the balance is paid back the same way, never into the balance.
-- One request of a merchant and currency waits at a time.
CREATE TABLE tg_refunds (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    amount       BIGINT NOT NULL CHECK (amount > 0),
    send_to      TEXT NOT NULL CHECK (char_length(send_to) BETWEEN 2 AND 200),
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
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tg_refunds_paid CHECK ((status IN ('paid', 'revoked')) = (paid IS NOT NULL AND paid_on IS NOT NULL AND transfer_ref <> '')),
    CONSTRAINT tg_refunds_decided CHECK ((status = 'asked') = (decided_at IS NULL)),
    CONSTRAINT tg_refunds_revoked CHECK ((status = 'revoked') = (revoked_at IS NOT NULL))
);
CREATE INDEX tg_refunds_merchant ON tg_refunds (merchant_id, id DESC);
CREATE UNIQUE INDEX tg_refunds_waiting ON tg_refunds (merchant_id, currency) WHERE status = 'asked';

-- ---- out of the balance into the 推广金 (TG44, W77) ----
-- A third way out of a merchant's balance, by an administrator only: moved
-- to its 推广金. note is what the balance's line says, tg_note what the
-- 推广金's line says; booked once in each book in one transaction
-- (mb_to_tg:<id>, tg_from_mb:<id>), taken back in both at once.
ALTER TABLE merchant_withdrawals ADD COLUMN tg_note TEXT NOT NULL DEFAULT '' CHECK (char_length(tg_note) <= 200),
    DROP CONSTRAINT merchant_withdrawals_kind_check, ADD CONSTRAINT merchant_withdrawals_kind_check CHECK (kind IN ('payout', 'fee', 'tg')),
    DROP CONSTRAINT merchant_withdrawals_kind,
    ADD CONSTRAINT merchant_withdrawals_kind CHECK ((kind = 'payout') = (paid_on IS NOT NULL) AND (kind = 'fee') = (fee_key IS NOT NULL)
        AND (kind = 'tg') = (tg_note <> ''));

-- +goose Down
ALTER TABLE merchant_withdrawals DROP CONSTRAINT merchant_withdrawals_kind,
    ADD CONSTRAINT merchant_withdrawals_kind CHECK ((kind = 'payout') = (paid_on IS NOT NULL) AND (kind = 'fee') = (fee_key IS NOT NULL)),
    DROP CONSTRAINT merchant_withdrawals_kind_check, ADD CONSTRAINT merchant_withdrawals_kind_check CHECK (kind IN ('payout', 'fee')),
    DROP COLUMN tg_note;
DROP TABLE tg_refunds;
DROP TABLE tg_topups;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_post_journal(p_kind TEXT, p_idem TEXT, p_branch BIGINT, p_currency TEXT, p_order BIGINT,
    p_refund BIGINT, p_topup BIGINT, p_cashout BIGINT, p_actor_type TEXT, p_actor_id BIGINT, p_approved BIGINT,
    p_note TEXT, p_reverses BIGINT, p_accounts BIGINT[], p_amounts BIGINT[], p_at TIMESTAMPTZ DEFAULT NULL,
    OUT o_id BIGINT, OUT o_fresh BOOLEAN)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    s BIGINT := 0;
    n INT := 0;
    i INT;
    m BIGINT;
    was wallet_journals;
BEGIN
    IF COALESCE(array_length(p_accounts, 1), 0) <> COALESCE(array_length(p_amounts, 1), 0) THEN
        RAISE EXCEPTION 'wallet journal %: accounts and amounts differ in number', p_idem;
    END IF;
    FOR i IN 1 .. COALESCE(array_length(p_amounts, 1), 0) LOOP
        IF p_amounts[i] <> 0 THEN
            s := s + p_amounts[i];
            n := n + 1;
        END IF;
    END LOOP;
    IF n < 2 OR s <> 0 THEN
        RAISE EXCEPTION 'wallet journal % does not balance', p_idem;
    END IF;
    SELECT max(w.merchant_id) INTO m FROM wallet_accounts w WHERE w.id = ANY (p_accounts);
    IF m IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.id = p_branch AND b.merchant_id = m
            AND (b.currency = p_currency OR starts_with(p_kind, 'fee_') OR starts_with(p_kind, 'mb_'))) THEN
        RAISE EXCEPTION 'wallet journal % of merchant %''s book is not done at one of its stores of %', p_idem, m, p_currency;
    END IF;
    INSERT INTO wallet_journals (kind, idem_key, branch_id, merchant_id, currency, order_id, refund_id, topup_id, cashout_id,
        actor_type, actor_id, approved_by, note, reverses, created_at)
        VALUES (p_kind, p_idem, p_branch, m, p_currency, p_order, p_refund, p_topup, p_cashout, COALESCE(p_actor_type, ''),
            p_actor_id, p_approved, left(COALESCE(p_note, ''), 200), p_reverses, COALESCE(p_at, now()))
        ON CONFLICT (idem_key) DO NOTHING RETURNING id INTO o_id;
    IF o_id IS NULL THEN
        SELECT * INTO was FROM wallet_journals WHERE idem_key = p_idem;
        o_id := was.id;
        o_fresh := false;
        IF was.kind <> p_kind OR was.branch_id IS DISTINCT FROM p_branch OR was.currency <> p_currency OR EXISTS (
            SELECT 1 FROM (SELECT p.account_id AS a, sum(p.amount) AS m FROM wallet_postings p WHERE p.journal_id = was.id GROUP BY 1) x
            FULL JOIN (SELECT t.a, sum(t.m) AS m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 GROUP BY 1) y USING (a)
            WHERE x.m IS DISTINCT FROM y.m) THEN
            RAISE EXCEPTION 'wallet journal % is in the books already (journal %) as another: the same key, not the same kind, store, currency or postings',
                p_idem, was.id;
        END IF;
        RETURN;
    END IF;
    o_fresh := true;
    INSERT INTO wallet_postings (journal_id, account_id, amount)
        SELECT o_id, t.a, t.m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 ORDER BY t.a;
END $$;
-- +goose StatementEnd
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('tg_pay', 'tg_pay_revoke', 'mb_to_tg', 'mb_to_tg_revoke', 'tg_from_mb',
    'tg_from_mb_revoke', 'tg_refund', 'tg_refund_revoke');
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived',
            'mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee', 'mb_back'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'mb_' OR merchant_id IS NOT NULL));
