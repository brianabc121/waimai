-- +goose Up
-- A refund's record keeps who made it, when, why and with whose say-so, not
-- only its amounts (review 58fcf7d L12). Only a revoke changes it afterwards:
-- what it moves from to_credit into revoked_credit, and with it how and when
-- the money went back (pay_type, method, revoked_at, revoked_by).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_refunds_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.amount <> OLD.amount OR NEW.cash_part <> OLD.cash_part OR NEW.principal_part <> OLD.principal_part
        OR NEW.bonus_part <> OLD.bonus_part OR NEW.order_id <> OLD.order_id OR NEW.branch_id <> OLD.branch_id
        OR NEW.lines::text <> OLD.lines::text THEN
        RAISE EXCEPTION 'a refund keeps its amounts';
    END IF;
    IF NEW.to_credit + NEW.revoked_credit <> OLD.to_credit + OLD.revoked_credit OR NEW.revoked_credit < OLD.revoked_credit THEN
        RAISE EXCEPTION 'a refund into a balance only changes by a revoke, which is kept';
    END IF;
    IF NEW.created_at <> OLD.created_at OR NEW.refunded_by IS DISTINCT FROM OLD.refunded_by
        OR NEW.approved_by IS DISTINCT FROM OLD.approved_by OR NEW.reason <> OLD.reason
        OR NEW.reason_kind <> OLD.reason_kind OR NEW.consent <> OLD.consent
        OR NEW.aftersale_id IS DISTINCT FROM OLD.aftersale_id THEN
        RAISE EXCEPTION 'a refund keeps who made it, when and why';
    END IF;
    IF NEW.revoked_credit = OLD.revoked_credit AND (NEW.pay_type <> OLD.pay_type OR NEW.method <> OLD.method
        OR NEW.revoked_at IS DISTINCT FROM OLD.revoked_at OR NEW.revoked_by IS DISTINCT FROM OLD.revoked_by) THEN
        RAISE EXCEPTION 'how a refund was paid changes only by a revoke';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- The platform's reason for keeping customers quiet has its own column; it
-- shared paused_note with the reason offers are paused, and each overwrote
-- the other (review 58fcf7d L54). A group kept quiet now takes its note
-- from there.
ALTER TABLE chat_groups ADD COLUMN staff_only_note text NOT NULL DEFAULT '';
UPDATE chat_groups SET staff_only_note = paused_note WHERE platform_staff_only;

-- The jobs told to Google go 50 a run, in the order they changed; the
-- cursor keeps the last one told as well as its time, so jobs changed at
-- the same moment as it are not passed over (review 58fcf7d L55). The
-- largest id: everything at cursor_at was told.
ALTER TABLE seo_notify_state ADD COLUMN cursor_id BIGINT NOT NULL DEFAULT 9223372036854775807;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_refunds_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.amount <> OLD.amount OR NEW.cash_part <> OLD.cash_part OR NEW.principal_part <> OLD.principal_part
        OR NEW.bonus_part <> OLD.bonus_part OR NEW.order_id <> OLD.order_id OR NEW.branch_id <> OLD.branch_id
        OR NEW.lines::text <> OLD.lines::text THEN
        RAISE EXCEPTION 'a refund keeps its amounts';
    END IF;
    IF NEW.to_credit + NEW.revoked_credit <> OLD.to_credit + OLD.revoked_credit OR NEW.revoked_credit < OLD.revoked_credit THEN
        RAISE EXCEPTION 'a refund into a balance only changes by a revoke, which is kept';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

ALTER TABLE chat_groups DROP COLUMN staff_only_note;
ALTER TABLE seo_notify_state DROP COLUMN cursor_id;
