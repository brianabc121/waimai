-- +goose Up
-- 商家余额 (docs/PLATFORM_FEE_DESIGN.md §13.6; rules W66, W70, W71 of
-- docs/BALANCE_CHECK.md). What the platform owes a merchant for its coupons
-- is the merchant's balance: a book of its own beside the fee book, never set
-- against the fees by itself. Only an administrator takes money out of it:
-- a transfer to the merchant, or a move to pay the merchant's platform fees
-- that writes one line in each book, each with its note.

-- ---- the books (BALANCE_CHECK.md §2) ----
-- Four accounts of a merchant, one set per currency, in the merchant's book:
-- mb_balance what the platform owes it now (≥ 0), mb_coupon what its coupon
-- statements brought in (≤ 0), mb_paid what the platform transferred to it
-- (≥ 0), mb_fee what was moved to pay its platform fees (≥ 0). The four add
-- up to 0 (W70): balance = brought in − transferred − moved to the fees.
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee']),
            ('wallet_journals', 'wallet_journals_kind_check',
                ARRAY['mb_coupon', 'mb_payout', 'mb_payout_revoke', 'mb_to_fee', 'mb_to_fee_revoke', 'fee_offset_revoke']))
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
-- like the fee accounts, a merchant's only, never a store's or the platform's
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived',
            'mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'mb_' OR merchant_id IS NOT NULL));
-- fee_offset is from now on the fee book's side of a move out of the
-- merchant's balance, done by an administrator; fee_offset_revoke takes
-- one back
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('mb_coupon', 'mb_balance', false), ('mb_coupon', 'mb_coupon', false),
    ('mb_payout', 'mb_balance', false), ('mb_payout', 'mb_paid', false),
    ('mb_payout_revoke', 'mb_balance', false), ('mb_payout_revoke', 'mb_paid', false),
    ('mb_to_fee', 'mb_balance', false), ('mb_to_fee', 'mb_fee', false),
    ('mb_to_fee_revoke', 'mb_balance', false), ('mb_to_fee_revoke', 'mb_fee', false),
    ('fee_offset_revoke', 'fee_due', false), ('fee_offset_revoke', 'fee_offset', false)
    ON CONFLICT DO NOTHING;

-- A journal of a merchant's book is done at one of the merchant's stores of
-- its currency (W47). Like a platform fee (00359), a coupon statement
-- follows its orders' money: its journal is done at the statement's store,
-- in the statement's currency, also when the store has moved country since.
-- For the balance's kinds, too, only whose store it is is asked. The rest of
-- the function is as it was (00359).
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

-- ---- what is taken out of a balance ----
-- A withdrawal: the platform transferred so much to the merchant ('payout':
-- the day and the transfer's reference), or moved so much to pay the
-- merchant's platform fees ('fee': note is what the balance's line says,
-- fee_note what the fee book's line says, fee_key the fee book's journal).
-- Booked once (mb_payout:<id> or mb_to_fee:<id>, W71); found wrong, it is
-- revoked by journals the other way, never rewritten. carried: written by
-- this migration for a statement paid or set against the fees before it;
-- booked_at is when its journal was written (carried rows: by the next
-- round of the statements, after the statements themselves).
CREATE TABLE merchant_withdrawals (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    kind         TEXT NOT NULL CHECK (kind IN ('payout', 'fee')),
    amount       BIGINT NOT NULL CHECK (amount > 0),
    paid_on      DATE,
    transfer_ref TEXT NOT NULL DEFAULT '' CHECK (char_length(transfer_ref) <= 100),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    fee_note     TEXT NOT NULL DEFAULT '' CHECK (char_length(fee_note) <= 200),
    fee_key      TEXT,
    status       TEXT NOT NULL DEFAULT 'done' CHECK (status IN ('done', 'revoked')),
    carried      BOOLEAN NOT NULL DEFAULT false,
    booked_at    TIMESTAMPTZ,
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_by   BIGINT,
    revoked_at   TIMESTAMPTZ,
    revoke_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(revoke_note) <= 200),
    CONSTRAINT merchant_withdrawals_kind CHECK ((kind = 'payout') = (paid_on IS NOT NULL) AND (kind = 'fee') = (fee_key IS NOT NULL)),
    CONSTRAINT merchant_withdrawals_revoked CHECK ((status = 'revoked') = (revoked_at IS NOT NULL)),
    CONSTRAINT merchant_withdrawals_booked CHECK (carried OR booked_at IS NOT NULL)
);
CREATE INDEX merchant_withdrawals_merchant ON merchant_withdrawals (merchant_id, id DESC);
CREATE UNIQUE INDEX merchant_withdrawals_fee_key ON merchant_withdrawals (fee_key) WHERE fee_key IS NOT NULL;
CREATE INDEX merchant_withdrawals_unbooked ON merchant_withdrawals (id) WHERE booked_at IS NULL;

-- ---- the coupon statements ----
-- A statement is no longer paid one by one: written, its amount goes into
-- the merchant's balance (mb_coupon:<id>, W70), booked_at says when. What
-- was paid or set against the fees before is carried over as withdrawals,
-- so that every statement is booked whole and the balance is what was still
-- to transfer: a paid one's transfer as a payout, what went against the fees
-- as a move to the fees (its fee_offset journal is the one already there).
ALTER TABLE platform_settlements ADD COLUMN booked_at TIMESTAMPTZ;
INSERT INTO merchant_withdrawals (merchant_id, branch_id, currency, kind, amount, fee_note, fee_key, note, carried, created_at)
    SELECT b.merchant_id, s.branch_id, s.currency, 'fee', s.fee_offset, 'coupon statement ' || to_char(s.month, 'YYYY-MM'),
        'fee_offset:' || s.id, 'coupon statement ' || to_char(s.month, 'YYYY-MM'), true, COALESCE(s.fee_offset_at, s.created_at)
    FROM platform_settlements s JOIN branches b ON b.id = s.branch_id WHERE s.fee_offset > 0 ORDER BY s.id;
INSERT INTO merchant_withdrawals (merchant_id, branch_id, currency, kind, amount, paid_on, transfer_ref, note, carried, created_by, created_at)
    SELECT b.merchant_id, s.branch_id, s.currency, 'payout', s.amount - s.fee_offset,
        COALESCE(s.paid_on, (COALESCE(s.paid_at, s.created_at) AT TIME ZONE b.timezone)::date), left(s.transfer_ref, 100),
        'coupon statement ' || to_char(s.month, 'YYYY-MM'), true, s.paid_by, COALESCE(s.paid_at, s.created_at)
    FROM platform_settlements s JOIN branches b ON b.id = s.branch_id WHERE s.status = 'paid' AND s.amount > s.fee_offset ORDER BY s.id;
ALTER TABLE platform_settlements DROP CONSTRAINT platform_settlements_fee_offset, DROP COLUMN fee_offset_at, DROP COLUMN fee_offset,
    DROP COLUMN status, DROP COLUMN paid_on, DROP COLUMN transfer_ref, DROP COLUMN paid_by, DROP COLUMN paid_at;
CREATE INDEX platform_settlements_unbooked ON platform_settlements (id) WHERE booked_at IS NULL;

-- +goose Down
DROP INDEX platform_settlements_unbooked;
ALTER TABLE platform_settlements ADD COLUMN status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid')),
    ADD COLUMN paid_on DATE, ADD COLUMN transfer_ref TEXT NOT NULL DEFAULT '', ADD COLUMN paid_by BIGINT REFERENCES users(id),
    ADD COLUMN paid_at TIMESTAMPTZ, ADD COLUMN fee_offset BIGINT NOT NULL DEFAULT 0, ADD COLUMN fee_offset_at TIMESTAMPTZ,
    ADD CONSTRAINT platform_settlements_fee_offset CHECK (fee_offset BETWEEN 0 AND amount AND (fee_offset = 0 OR fee_offset_at IS NOT NULL));
UPDATE platform_settlements SET fee_offset_at = created_at;
CREATE INDEX platform_settlements_status ON platform_settlements (status, month DESC);
ALTER TABLE platform_settlements DROP COLUMN booked_at;
DROP TABLE merchant_withdrawals;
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
            AND (b.currency = p_currency OR starts_with(p_kind, 'fee_'))) THEN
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
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('mb_coupon', 'mb_payout', 'mb_payout_revoke', 'mb_to_fee', 'mb_to_fee_revoke',
    'fee_offset_revoke');
