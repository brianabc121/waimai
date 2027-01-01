-- +goose Up
-- Review bea0966 (R13), first batch: the money of the ads (docs/reviews/R13-bea0966.md §7).

-- M3-11 (W73): a merchant's 推广金 is never below nothing, in the database
-- too, as a person's is.
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_not_negative,
    ADD CONSTRAINT wallet_accounts_not_negative CHECK (kind NOT IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal', 'tg_balance', 'tgc_balance') OR balance >= 0);

-- B45-6 (W71): one transfer to a merchant is written down once: the same
-- reference again only when the first was taken back (the statements paid
-- before 00400, carried over, one transfer for several, are left alone).
CREATE UNIQUE INDEX merchant_withdrawals_ref_once ON merchant_withdrawals (merchant_id, currency, upper(btrim(transfer_ref)))
    WHERE kind = 'payout' AND status = 'done' AND NOT carried AND transfer_ref <> '';

-- B50d-2 (TG94, W65, W76, W83): the photo of a transfer that was taken back
-- or turned down before anything was booked may be sent in again; one that
-- waits, was confirmed, or was confirmed and taken back may not.
DROP INDEX fee_payments_proof;
CREATE UNIQUE INDEX fee_payments_proof ON fee_payments (proof_file)
    WHERE proof_file IS NOT NULL AND status NOT IN ('withdrawn', 'rejected');
DROP INDEX tg_topups_proof_once;
CREATE UNIQUE INDEX tg_topups_proof_once ON tg_topups (proof_file)
    WHERE proof_file IS NOT NULL AND status NOT IN ('withdrawn', 'rejected');
DROP INDEX tgc_topups_proof_once;
CREATE UNIQUE INDEX tgc_topups_proof_once ON tgc_topups (proof_file) WHERE status NOT IN ('withdrawn', 'rejected');

-- +goose Down
-- A photo sent in again after its first payment was taken back or turned down
-- (review 1184f67 M3-7). Nothing was booked for the first: it gives up its
-- photo, and where a payment may not be without one, it goes.
DELETE FROM tgc_topups p WHERE status IN ('withdrawn', 'rejected')
    AND EXISTS (SELECT 1 FROM tgc_topups q WHERE q.proof_file = p.proof_file AND q.id > p.id);
DELETE FROM tg_topups p WHERE status IN ('withdrawn', 'rejected')
    AND EXISTS (SELECT 1 FROM tg_topups q WHERE q.proof_file = p.proof_file AND q.id > p.id);
UPDATE fee_payments p SET proof_file = NULL WHERE status IN ('withdrawn', 'rejected')
    AND EXISTS (SELECT 1 FROM fee_payments q WHERE q.proof_file = p.proof_file AND q.id > p.id);
DROP INDEX tgc_topups_proof_once;
CREATE UNIQUE INDEX tgc_topups_proof_once ON tgc_topups (proof_file);
DROP INDEX tg_topups_proof_once;
CREATE UNIQUE INDEX tg_topups_proof_once ON tg_topups (proof_file) WHERE proof_file IS NOT NULL;
DROP INDEX fee_payments_proof;
CREATE UNIQUE INDEX fee_payments_proof ON fee_payments (proof_file) WHERE proof_file IS NOT NULL;
DROP INDEX merchant_withdrawals_ref_once;
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_not_negative,
    ADD CONSTRAINT wallet_accounts_not_negative CHECK (kind NOT IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal', 'tgc_balance') OR balance >= 0);
