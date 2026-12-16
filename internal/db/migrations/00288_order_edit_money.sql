-- +goose Up
-- Changing an order's details after it was placed, batch 2 above
-- (docs/ORDER_EDIT_DESIGN.md §6, §8, §12; brian 2026-12-16): staff move a
-- delivery to another delivery area (the fee follows the area, GZ1–GZ8), or
-- after the rider set off to any place at a fee they type (GZ9), or after a
-- failed delivery before it goes again (Q12). The change writes down the
-- area and the money before and after.

ALTER TABLE order_changes
    ADD COLUMN zone_from  TEXT NOT NULL DEFAULT '',
    ADD COLUMN zone_to    TEXT NOT NULL DEFAULT '',
    -- the delivery fee and the amount to pay before and after; NULL when
    -- the change moved no money
    ADD COLUMN fee_from   BIGINT,
    ADD COLUMN fee_to     BIGINT,
    ADD COLUMN total_from BIGINT,
    ADD COLUMN total_to   BIGINT,
    -- staff typed the fee (outside the areas, or after the rider set off)
    ADD COLUMN fee_typed  BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT order_changes_money_whole CHECK ((fee_from IS NULL) = (fee_to IS NULL)
        AND (fee_from IS NULL) = (total_from IS NULL) AND (fee_from IS NULL) = (total_to IS NULL)
        AND (fee_from IS NULL OR (fee_from >= 0 AND fee_to >= 0 AND total_from >= 0 AND total_to >= 0))),
    ADD CONSTRAINT order_changes_typed_money CHECK (NOT fee_typed OR fee_to IS NOT NULL);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_changes_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    -- a person or a rider who is gone takes their id off, nothing else moves
    IF (NEW.id, NEW.order_id, NEW.branch_id, NEW.actor_type, NEW.reason, NEW.reason_note, NEW.fields,
            NEW.told_customer, NEW.created_at, NEW.zone_from, NEW.zone_to, NEW.fee_from, NEW.fee_to, NEW.total_from,
            NEW.total_to, NEW.fee_typed)
        IS DISTINCT FROM (OLD.id, OLD.order_id, OLD.branch_id, OLD.actor_type, OLD.reason, OLD.reason_note, OLD.fields,
            OLD.told_customer, OLD.created_at, OLD.zone_from, OLD.zone_to, OLD.fee_from, OLD.fee_to, OLD.total_from,
            OLD.total_to, OLD.fee_typed)
        OR (NEW.actor_id IS NOT NULL AND NEW.actor_id IS DISTINCT FROM OLD.actor_id)
        OR (NEW.rider_id IS NOT NULL AND NEW.rider_id IS DISTINCT FROM OLD.rider_id)
        OR (OLD.rider_seen_at IS NOT NULL AND NEW.rider_seen_at IS DISTINCT FROM OLD.rider_seen_at) THEN
        RAISE EXCEPTION 'order_changes rows are only added to; rider_seen_at is filled in once';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_changes_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF (NEW.id, NEW.order_id, NEW.branch_id, NEW.actor_type, NEW.reason, NEW.reason_note, NEW.fields,
            NEW.told_customer, NEW.created_at)
        IS DISTINCT FROM (OLD.id, OLD.order_id, OLD.branch_id, OLD.actor_type, OLD.reason, OLD.reason_note, OLD.fields,
            OLD.told_customer, OLD.created_at)
        OR (NEW.actor_id IS NOT NULL AND NEW.actor_id IS DISTINCT FROM OLD.actor_id)
        OR (NEW.rider_id IS NOT NULL AND NEW.rider_id IS DISTINCT FROM OLD.rider_id)
        OR (OLD.rider_seen_at IS NOT NULL AND NEW.rider_seen_at IS DISTINCT FROM OLD.rider_seen_at) THEN
        RAISE EXCEPTION 'order_changes rows are only added to; rider_seen_at is filled in once';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd
ALTER TABLE order_changes DROP CONSTRAINT order_changes_typed_money, DROP CONSTRAINT order_changes_money_whole,
    DROP COLUMN fee_typed, DROP COLUMN total_to, DROP COLUMN total_from, DROP COLUMN fee_to, DROP COLUMN fee_from,
    DROP COLUMN zone_to, DROP COLUMN zone_from;
