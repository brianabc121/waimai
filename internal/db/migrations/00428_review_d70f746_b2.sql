-- +goose Up
-- Fixes of the review of main d70f746, batch 2 (docs/reviews/R12-d70f746.md §7.2).

-- B44-3 (docs/PLATFORM_FEE_DESIGN.md §4.7; FW15, W63): a correction that
-- takes something off is of one order, so that a refund of that order later
-- does not give the same fee back again. adjusted is what the platform's
-- corrections of the order come to (below 0: less); the order's fee is then
-- no longer the rate on its base, but adjusted_to for the adjusted_from that
-- the rate gave when it was last corrected, and a refund leaves it that share.
ALTER TABLE order_fees ADD COLUMN adjusted BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN adjusted_from BIGINT CHECK (adjusted_from > 0),
    ADD COLUMN adjusted_to BIGINT CHECK (adjusted_to >= 0),
    ADD CONSTRAINT order_fees_adjusted CHECK ((adjusted_from IS NULL) = (adjusted_to IS NULL)
        AND (adjusted = 0 OR adjusted_from IS NOT NULL)),
    DROP CONSTRAINT order_fees_sum,
    ADD CONSTRAINT order_fees_sum CHECK (fee = charged - returned + adjusted);

-- B44-6, M3-2 (FW12, W69): taking back a payment confirmed by mistake is no
-- new fee: what is owed again is as old as the fees it had paid. The payment
-- is left out of the reading already (it is below 0), and so is what takes
-- it back.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fee_oldest_unpaid(p_account BIGINT) RETURNS TIMESTAMPTZ LANGUAGE plpgsql STABLE AS $f$
DECLARE
    due BIGINT;
    run BIGINT := 0;
    r RECORD;
BEGIN
    SELECT balance INTO due FROM wallet_accounts WHERE id = p_account;
    IF due IS NULL OR due <= 0 THEN
        RETURN NULL;
    END IF;
    FOR r IN SELECT p.amount, j.created_at FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
        WHERE p.account_id = p_account AND p.amount > 0 AND j.kind NOT IN ('fee_pay_revoke', 'fee_offset_revoke')
        ORDER BY p.seq DESC
    LOOP
        run := run + r.amount;
        IF run >= due THEN
            RETURN r.created_at;
        END IF;
    END LOOP;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- B44-15 (W65): the photo of a transfer is of one payment.
CREATE UNIQUE INDEX fee_payments_proof ON fee_payments (proof_file) WHERE proof_file IS NOT NULL;

-- B34-10 (docs/VOID_ITEM_DESIGN.md §5): a line that went into a bag stays
-- packed when the order is opened again (something taken off it, or added):
-- taken off later, it is lost like the first one. Until the order is made
-- again from the start.
ALTER TABLE order_items ADD COLUMN packed BOOLEAN NOT NULL DEFAULT false;
UPDATE order_items i SET packed = true FROM orders o WHERE o.id = i.order_id AND o.packing_status = 'packed'
    AND o.service_type <> 'dine_in' AND i.prep_status <> 'cancelled';

-- +goose Down
ALTER TABLE order_items DROP COLUMN packed;
DROP INDEX fee_payments_proof;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fee_oldest_unpaid(p_account BIGINT) RETURNS TIMESTAMPTZ LANGUAGE plpgsql STABLE AS $f$
DECLARE
    due BIGINT;
    run BIGINT := 0;
    r RECORD;
BEGIN
    SELECT balance INTO due FROM wallet_accounts WHERE id = p_account;
    IF due IS NULL OR due <= 0 THEN
        RETURN NULL;
    END IF;
    FOR r IN SELECT p.amount, j.created_at FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
        WHERE p.account_id = p_account AND p.amount > 0 ORDER BY p.seq DESC
    LOOP
        run := run + r.amount;
        IF run >= due THEN
            RETURN r.created_at;
        END IF;
    END LOOP;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
-- a correction written on an order counts into its fee before this: back to
-- what the books say
ALTER TABLE order_fees DROP CONSTRAINT order_fees_sum, DROP CONSTRAINT order_fees_adjusted;
UPDATE order_fees SET fee = fee - adjusted WHERE adjusted <> 0;
ALTER TABLE order_fees ADD CONSTRAINT order_fees_sum CHECK (fee = charged - returned),
    DROP COLUMN adjusted, DROP COLUMN adjusted_from, DROP COLUMN adjusted_to;
