-- +goose Up
-- Changing an order's details after it was placed, batch 2 middle
-- (docs/ORDER_EDIT_DESIGN.md §7, §13): the customer changes their own order.
-- Before the store accepts it the change counts at once; after, it is a
-- request the store says yes or no to within addon_confirm_minutes (Q10),
-- dropped when the rider takes the order or it closes. Each order takes two
-- of the customer's own changes (Q11).

-- the customer's own change says so; one the store accepted points at its
-- request
ALTER TABLE order_changes DROP CONSTRAINT order_changes_reason_check,
    ADD CONSTRAINT order_changes_reason_check CHECK (reason IN ('message', 'call', 'typo', 'other', 'customer'));

-- One row a request: what the customer asked for (to be applied as it is
-- when the store says yes), each field before and after as it was asked,
-- the area and the money as quoted then, and how it ended.
CREATE TABLE order_change_requests (
    id            BIGSERIAL PRIMARY KEY,
    order_id      BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    customer_id   BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    -- the change, as the store's own change takes it
    input         JSONB NOT NULL CHECK (jsonb_typeof(input) = 'object'),
    -- [{"field": "address_line", "from": "…", "to": "…"}, …]
    fields        JSONB NOT NULL CHECK (jsonb_typeof(fields) = 'array' AND jsonb_array_length(fields) > 0),
    zone_from     TEXT NOT NULL DEFAULT '',
    zone_to       TEXT NOT NULL DEFAULT '',
    -- the delivery fee and the amount to pay as quoted; NULL when the money
    -- stays
    fee_from      BIGINT,
    fee_to        BIGINT,
    total_from    BIGINT,
    total_to      BIGINT,
    status        TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'accepted', 'rejected', 'expired', 'withdrawn')),
    -- why the store said no: too far, already on the way, or in a word
    reject_reason TEXT NOT NULL DEFAULT '' CHECK (reject_reason IN ('', 'far', 'on_way', 'other')),
    reject_note   TEXT NOT NULL DEFAULT '' CHECK (length(reject_note) <= 200),
    -- why it was dropped: no answer in time, the rider took the order, it closed
    end_reason    TEXT NOT NULL DEFAULT '' CHECK (end_reason IN ('', 'timeout', 'picked_up', 'closed')),
    expires_at    TIMESTAMPTZ NOT NULL,
    decided_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decided_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT order_change_requests_decided CHECK ((status = 'pending') = (decided_at IS NULL)),
    CONSTRAINT order_change_requests_rejected CHECK ((status = 'rejected') = (reject_reason <> '')),
    CONSTRAINT order_change_requests_ended CHECK ((status = 'expired') = (end_reason <> '')),
    CONSTRAINT order_change_requests_money_whole CHECK ((fee_from IS NULL) = (fee_to IS NULL)
        AND (fee_from IS NULL) = (total_from IS NULL) AND (fee_from IS NULL) = (total_to IS NULL))
);
-- one waiting request an order
CREATE UNIQUE INDEX order_change_requests_waiting ON order_change_requests (order_id) WHERE status = 'pending';
CREATE INDEX order_change_requests_order_idx ON order_change_requests (order_id, id);
CREATE INDEX order_change_requests_due_idx ON order_change_requests (expires_at) WHERE status = 'pending';

ALTER TABLE order_changes ADD COLUMN request_id BIGINT REFERENCES order_change_requests(id) ON DELETE CASCADE,
    -- the customer's own change is theirs, the request's the customer's too
    ADD CONSTRAINT order_changes_customer_reason CHECK ((actor_type = 'customer') = (reason = 'customer')),
    ADD CONSTRAINT order_changes_request_customer CHECK (request_id IS NULL OR actor_type = 'customer');
CREATE UNIQUE INDEX order_changes_request_once ON order_changes (request_id) WHERE request_id IS NOT NULL;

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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_changes_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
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
DROP INDEX order_changes_request_once;
ALTER TABLE order_changes DROP CONSTRAINT order_changes_request_customer, DROP CONSTRAINT order_changes_customer_reason,
    DROP COLUMN request_id;
DROP TABLE order_change_requests;
DELETE FROM order_changes WHERE reason = 'customer';
ALTER TABLE order_changes DROP CONSTRAINT order_changes_reason_check,
    ADD CONSTRAINT order_changes_reason_check CHECK (reason IN ('message', 'call', 'typo', 'other'));
