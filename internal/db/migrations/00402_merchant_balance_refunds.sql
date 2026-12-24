-- +goose Up
-- 商家余额：退款后平台券补贴跟着收回 (docs/PLATFORM_FEE_DESIGN.md §13.8; rule
-- BT1 of docs/PRICING_CHECK.md, rule W72 of docs/BALANCE_CHECK.md). A refund
-- by dish prices the order again without the dishes given back; what the
-- platform's coupons still take off that order is what stays the merchant's.
-- The rest leaves the merchant's balance in the refund's own transaction,
-- one journal per refund (mb_coupon_back:<refund id>).

-- ---- the books (BALANCE_CHECK.md §2) ----
-- One more account of a merchant's balance: mb_back, what refunds took back
-- out of it (≥ 0). The five add up to 0: balance = brought in − taken back
-- − transferred − moved to the fees. mb_coupon stays what the coupons
-- brought in, order by order (W70). A balance that was transferred or moved
-- to the fees before the refund goes below 0: the merchant owes that much,
-- and what its next orders bring in fills it first. Nothing is taken out
-- of a balance that is not above 0 (W71).
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['mb_back']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['mb_coupon_back']))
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
-- a merchant's only, as the balance's other accounts (00400)
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged', 'fee_received', 'fee_offset', 'fee_waived',
            'mb_balance', 'mb_coupon', 'mb_paid', 'mb_fee', 'mb_back'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL)
        AND (left(kind, 3) <> 'mb_' OR merchant_id IS NOT NULL));
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('mb_coupon_back', 'mb_balance', false), ('mb_coupon_back', 'mb_back', false)
    ON CONFLICT DO NOTHING;

-- ---- what each refund left of an order's platform coupons ----
-- One row for every refund by dish that left the platform's coupons less of
-- the order to take off (BT1): what they took off before it and after
-- (subsidy_before of an order's first row is its platform_subsidy, of the
-- next one the row before's subsidy_after; 0 once the last dish is given
-- back). booked_at is when the difference left the merchant's balance
-- (mb_coupon_back:<refund id>, W72): with the refund when the order's
-- coupons are in the balance, else the moment the order is completed and
-- they go in.
CREATE TABLE order_subsidy_returns (
    refund_id      BIGINT PRIMARY KEY REFERENCES order_refunds(id),
    order_id       BIGINT NOT NULL REFERENCES orders(id),
    subsidy_before BIGINT NOT NULL CHECK (subsidy_before > 0),
    subsidy_after  BIGINT NOT NULL CHECK (subsidy_after >= 0),
    booked_at      TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT order_subsidy_returns_less CHECK (subsidy_after < subsidy_before)
);
CREATE INDEX order_subsidy_returns_order ON order_subsidy_returns (order_id);

-- +goose Down
DROP TABLE order_subsidy_returns;
DELETE FROM wallet_journal_rules WHERE journal_kind = 'mb_coupon_back';
