-- +goose Up
-- 付款时优先用余额第二批（docs/BALANCE_FIRST_DESIGN.md §4.6、§7，规则 W55）:
-- the delivery desk texts the customer a code before the order exists: the
-- code names the store and the number (desk_spend), and is tied to the
-- order it pays when it is used. An order placed before the customer read
-- the code out keeps what the balance should pay (credit_wanted, shown as
-- 余额待确认) and the code it was sent (credit_verify_id), so the order's
-- page takes the code without sending another.
ALTER TABLE wallet_verifications ADD COLUMN branch_id BIGINT REFERENCES branches(id);
ALTER TABLE wallet_verifications DROP CONSTRAINT wallet_verifications_purpose_check,
    ADD CONSTRAINT wallet_verifications_purpose_check CHECK (purpose IN ('spend', 'refund', 'topup', 'pack', 'desk_spend'));
ALTER TABLE wallet_verifications DROP CONSTRAINT wallet_verifications_subject,
    ADD CONSTRAINT wallet_verifications_subject CHECK (
        (purpose <> 'desk_spend' AND branch_id IS NULL AND num_nonnulls(order_id, topup_id, pack_id) = 1)
        OR (purpose = 'desk_spend' AND branch_id IS NOT NULL AND topup_id IS NULL AND pack_id IS NULL));
CREATE INDEX wallet_verifications_desk ON wallet_verifications (branch_id, created_at DESC) WHERE branch_id IS NOT NULL;

ALTER TABLE orders
    ADD COLUMN credit_wanted BIGINT NOT NULL DEFAULT 0 CHECK (credit_wanted >= 0),
    ADD COLUMN credit_verify_id BIGINT REFERENCES wallet_verifications(id);

-- +goose Down
ALTER TABLE orders DROP COLUMN credit_verify_id, DROP COLUMN credit_wanted;
DELETE FROM wallet_verifications WHERE purpose = 'desk_spend';
DROP INDEX wallet_verifications_desk;
ALTER TABLE wallet_verifications DROP CONSTRAINT wallet_verifications_subject,
    ADD CONSTRAINT wallet_verifications_subject CHECK (num_nonnulls(order_id, topup_id, pack_id) = 1);
ALTER TABLE wallet_verifications DROP CONSTRAINT wallet_verifications_purpose_check,
    ADD CONSTRAINT wallet_verifications_purpose_check CHECK (purpose IN ('spend', 'refund', 'topup', 'pack'));
ALTER TABLE wallet_verifications DROP COLUMN branch_id;
