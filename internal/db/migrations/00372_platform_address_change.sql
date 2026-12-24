-- +goose Up
-- Batch 3 of docs/PLATFORM_ORDER_CHANGES_DESIGN.md (§6, rule KF11): the
-- platform changes where an order the store delivers goes, who receives it
-- and what its customer paid for the delivery, until it is delivered
-- (PATCH /platform/v1/orders/{no}/delivery).

-- A change of the platform's is written down with the order's other changes
-- (order_changes, only ever added to): its own kind of actor, its own reason,
-- the platform's words in reason_note.
ALTER TABLE order_changes DROP CONSTRAINT order_changes_actor_type_check,
    ADD CONSTRAINT order_changes_actor_type_check CHECK (actor_type IN ('staff', 'customer', 'key', 'platform')),
    DROP CONSTRAINT order_changes_reason_check,
    ADD CONSTRAINT order_changes_reason_check CHECK (reason IN ('message', 'call', 'typo', 'other', 'customer', 'discount', 'platform')),
    ADD CONSTRAINT order_changes_platform_reason CHECK ((actor_type = 'platform') = (reason = 'platform'));

-- What the platform sent each time, as it came (sealed, kept 30 days as the
-- push itself is), when it says the change happened, and what became of it:
-- applied (change_id is the change it made), same (nothing was different) or
-- ignored (older than a change already made: they may arrive out of order).
CREATE TABLE platform_push_changes (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id),
    partner_id  BIGINT NOT NULL REFERENCES open_partners(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    kind        TEXT NOT NULL CHECK (kind IN ('delivery')),
    occurred_at TIMESTAMPTZ NOT NULL,
    outcome     TEXT NOT NULL CHECK (outcome IN ('applied', 'same', 'ignored')),
    change_id   BIGINT REFERENCES order_changes(id),
    reason      TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 200),
    -- the delivery fee and what the customer paid, when it gave them
    fee         BIGINT CHECK (fee >= 0),
    paid        BIGINT CHECK (paid >= 0),
    body        BYTEA,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- applied: it changed the order's details (change_id), or only said again what the customer paid
    CHECK (CASE WHEN outcome = 'applied' THEN change_id IS NOT NULL OR paid IS NOT NULL ELSE change_id IS NULL END)
);
CREATE INDEX platform_push_changes_order_idx ON platform_push_changes (order_id, id);

-- +goose StatementBegin
-- order_change_masked is a change's fields with who received the order
-- hidden: the number, the unit and the way in blank, the name cut to its
-- first letter. For the changes a platform made to an order the store
-- delivered, 30 days after it (MaskPushContacts; §5.5, Q5).
CREATE FUNCTION order_change_masked(fields JSONB) RETURNS JSONB LANGUAGE sql IMMUTABLE AS $f$
    SELECT COALESCE(jsonb_agg(CASE
            WHEN f->>'field' IN ('contact_phone', 'address_unit', 'address_note')
                THEN f || jsonb_build_object('from', '', 'to', '')
            WHEN f->>'field' = 'customer_name'
                THEN f || jsonb_build_object(
                    'from', CASE WHEN COALESCE(f->>'from', '') = '' THEN '' ELSE left(f->>'from', 1) || '**' END,
                    'to', CASE WHEN COALESCE(f->>'to', '') = '' THEN '' ELSE left(f->>'to', 1) || '**' END)
            ELSE f END ORDER BY ord), '[]'::jsonb)
    FROM jsonb_array_elements(fields) WITH ORDINALITY AS x(f, ord);
$f$;

-- the rows are only added to; one thing more may happen to a platform's
-- change: who received the order is hidden, by order_change_masked and
-- nothing else
CREATE OR REPLACE FUNCTION order_changes_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    -- a person or a rider who is gone takes their id off, nothing else moves
    IF (NEW.id, NEW.order_id, NEW.branch_id, NEW.actor_type, NEW.reason, NEW.reason_note,
            NEW.told_customer, NEW.created_at, NEW.zone_from, NEW.zone_to, NEW.fee_from, NEW.fee_to, NEW.total_from,
            NEW.total_to, NEW.fee_typed, NEW.request_id)
        IS DISTINCT FROM (OLD.id, OLD.order_id, OLD.branch_id, OLD.actor_type, OLD.reason, OLD.reason_note,
            OLD.told_customer, OLD.created_at, OLD.zone_from, OLD.zone_to, OLD.fee_from, OLD.fee_to, OLD.total_from,
            OLD.total_to, OLD.fee_typed, OLD.request_id)
        OR (NEW.fields IS DISTINCT FROM OLD.fields
            AND NOT (OLD.actor_type = 'platform' AND NEW.fields = order_change_masked(OLD.fields)))
        OR (NEW.actor_id IS NOT NULL AND NEW.actor_id IS DISTINCT FROM OLD.actor_id)
        OR (NEW.rider_id IS NOT NULL AND NEW.rider_id IS DISTINCT FROM OLD.rider_id)
        OR (OLD.rider_seen_at IS NOT NULL AND NEW.rider_seen_at IS DISTINCT FROM OLD.rider_seen_at) THEN
        RAISE EXCEPTION 'order_changes rows are only added to; rider_seen_at is filled in once';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd

-- order.amount_mismatch again (KF3) when the platform's change leaves the
-- two amounts apart: with a new fee it says again what its customer paid
CREATE TRIGGER open_push_events_again AFTER UPDATE OF platform_paid, our_total ON platform_pushes FOR EACH ROW
    WHEN (NEW.amount_check = 'mismatch' AND (NEW.platform_paid, NEW.our_total) IS DISTINCT FROM (OLD.platform_paid, OLD.our_total))
    EXECUTE FUNCTION open_push_events();

-- +goose Down
DROP TRIGGER open_push_events_again ON platform_pushes;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_changes_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    -- a person or a rider who is gone takes their id off, nothing else moves
    IF (NEW.id, NEW.order_id, NEW.branch_id, NEW.actor_type, NEW.reason, NEW.reason_note, NEW.fields,
            NEW.told_customer, NEW.created_at, NEW.zone_from, NEW.zone_to, NEW.fee_from, NEW.fee_to, NEW.total_from,
            NEW.total_to, NEW.fee_typed, NEW.request_id)
        IS DISTINCT FROM (OLD.id, OLD.order_id, OLD.branch_id, OLD.actor_type, OLD.reason, OLD.reason_note, OLD.fields,
            OLD.told_customer, OLD.created_at, OLD.zone_from, OLD.zone_to, OLD.fee_from, OLD.fee_to, OLD.total_from,
            OLD.total_to, OLD.fee_typed, OLD.request_id)
        OR (NEW.actor_id IS NOT NULL AND NEW.actor_id IS DISTINCT FROM OLD.actor_id)
        OR (NEW.rider_id IS NOT NULL AND NEW.rider_id IS DISTINCT FROM OLD.rider_id)
        OR (OLD.rider_seen_at IS NOT NULL AND NEW.rider_seen_at IS DISTINCT FROM OLD.rider_seen_at) THEN
        RAISE EXCEPTION 'order_changes rows are only added to; rider_seen_at is filled in once';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd
DROP FUNCTION order_change_masked(JSONB);
DROP TABLE platform_push_changes;
-- the platform's changes go with the batch
DELETE FROM order_changes WHERE actor_type = 'platform';
ALTER TABLE order_changes DROP CONSTRAINT order_changes_platform_reason,
    DROP CONSTRAINT order_changes_reason_check,
    ADD CONSTRAINT order_changes_reason_check CHECK (reason IN ('message', 'call', 'typo', 'other', 'customer', 'discount')),
    DROP CONSTRAINT order_changes_actor_type_check,
    ADD CONSTRAINT order_changes_actor_type_check CHECK (actor_type IN ('staff', 'customer', 'key'));
