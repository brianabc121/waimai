-- +goose Up
-- 外卖货到付款“免找零”：顾客给大钞，找零存进他在这家店的余额（储值本金），
-- 第一批 (docs/CHANGE_TO_BALANCE_DESIGN.md §4, §9; rules LQ13–LQ16 of
-- docs/PRICING_CHECK.md, W59, W60, W62 of docs/BALANCE_CHECK.md).

-- The country's part of it, on 付款方式 → 现金和零钱 (§4.11): the switch
-- (it counts only with stored value on in the country and the table checked),
-- the most one order may store (0: the biggest note less the smallest unit,
-- Q4) and whether "notes back, the coins stored" is offered (Q3). On by
-- default where stored value is (Q11).
ALTER TABLE cash_rules ADD COLUMN change_credit BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN change_max BIGINT NOT NULL DEFAULT 0 CHECK (change_max >= 0),
    ADD COLUMN change_notes BOOLEAN NOT NULL DEFAULT true;
UPDATE cash_rules SET change_credit = true WHERE country IN ('PH', 'MY', 'SG');

-- The store's switch (店铺设置 → 收款, Q10): on by default.
ALTER TABLE branches ADD COLUMN change_credit BOOLEAN NOT NULL DEFAULT true;

-- How the customer wants the change of the note they pay with (§4.2): the
-- rider gives it all in cash (cash), it all goes into their balance (credit),
-- or the notes back and the rest stored (notes). Only with a note said.
ALTER TABLE orders ADD COLUMN change_to TEXT CHECK (change_to IN ('cash', 'credit', 'notes')),
    ADD CONSTRAINT orders_change_to_tender CHECK (change_to IS NULL OR cash_tender IS NOT NULL);

-- What the customer handed over at the door, of it what went into the
-- balance and what the rider gave back in cash (§4.6, LQ13), the way it was
-- given as it was at the door, and the most one order could store then (LQ14,
-- W60). Handed over at least what was due: it is what was taken, stored and
-- given back; less: all of it taken, nothing stored nor given back. Rows
-- written before, or by a page that does not say what was handed over: none.
ALTER TABLE cash_collections ADD COLUMN amount_given BIGINT CHECK (amount_given >= 0),
    ADD COLUMN change_in BIGINT NOT NULL DEFAULT 0 CHECK (change_in >= 0),
    ADD COLUMN change_cash BIGINT NOT NULL DEFAULT 0 CHECK (change_cash >= 0),
    ADD COLUMN change_to TEXT CHECK (change_to IN ('cash', 'credit', 'notes')),
    ADD COLUMN change_cap BIGINT CHECK (change_cap >= 0),
    ADD CONSTRAINT cash_collections_given CHECK (CASE
        WHEN amount_given IS NULL THEN change_in = 0 AND change_cash = 0
        WHEN amount_given >= amount_due THEN amount_collected = amount_due
            AND amount_given = amount_collected + change_in + change_cash
        ELSE amount_collected = amount_given AND change_in = 0 AND change_cash = 0 END),
    ADD CONSTRAINT cash_collections_stored CHECK (
        (change_in = 0 OR (COALESCE(change_to, '') IN ('credit', 'notes') AND COALESCE(change_in <= change_cap, false)))
        AND (change_to IS DISTINCT FROM 'credit' OR change_cash = 0)
        AND (change_to IS NOT NULL OR (change_in = 0 AND change_cash = 0)));

-- ---- the books (BALANCE_CHECK.md §2) ----
-- store_change: the cash the store took for change stored into balances (≤ 0);
-- change_in stores it (the customer's principal +x, store_change −x),
-- change_revoke takes back what was stored by mistake (batch 2). Like the
-- rest of stored value they are the merchant's when its stores share one
-- wallet (W47–W49).
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_change']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['change_in', 'change_revoke']))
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
            'store_change')));
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('change_in', 'stored_principal', false), ('change_in', 'store_change', false),
    ('change_revoke', 'stored_principal', false), ('change_revoke', 'store_change', false)
    ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('change_in', 'change_revoke');
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge')));
ALTER TABLE cash_collections DROP CONSTRAINT cash_collections_stored, DROP CONSTRAINT cash_collections_given,
    DROP COLUMN change_cap, DROP COLUMN change_to, DROP COLUMN change_cash, DROP COLUMN change_in, DROP COLUMN amount_given;
ALTER TABLE orders DROP CONSTRAINT orders_change_to_tender, DROP COLUMN change_to;
ALTER TABLE branches DROP COLUMN change_credit;
ALTER TABLE cash_rules DROP COLUMN change_notes, DROP COLUMN change_max, DROP COLUMN change_credit;
