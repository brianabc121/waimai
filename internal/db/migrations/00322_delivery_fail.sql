-- +goose Up
-- 送不到的外卖单第一批（docs/DELIVERY_FAIL_DESIGN.md §4.1–§4.3、§4.6、§7）:
-- a rider who cannot reach the customer waits at the door first (Q1, Q2),
-- with how often they called and texted; a door photo goes with "cannot
-- reach" and "refused" (Q3, delivery_proofs as for a delivery, or the phone
-- keeps it while there is no signal: photo_later). Why it failed is a code
-- (fail_code) besides the words (fail_reason), when and by whom.
ALTER TABLE delivery_tasks
    ADD COLUMN wait_started_at TIMESTAMPTZ,
    ADD COLUMN wait_minutes INT NOT NULL DEFAULT 0 CHECK (wait_minutes BETWEEN 0 AND 30),
    ADD COLUMN calls INT NOT NULL DEFAULT 0 CHECK (calls >= 0),
    ADD COLUMN texts INT NOT NULL DEFAULT 0 CHECK (texts >= 0),
    ADD COLUMN fail_code TEXT NOT NULL DEFAULT ''
        CHECK (fail_code IN ('', 'unreachable', 'refused', 'address', 'vehicle', 'other')),
    ADD COLUMN failed_at TIMESTAMPTZ,
    ADD COLUMN failed_by BIGINT REFERENCES users(id),
    ADD COLUMN photo_later BOOLEAN NOT NULL DEFAULT false;

-- whose fault a failed delivery was, from why it failed (§4.4: cannot reach
-- or refused, the customer's; the vehicle, the store's); a customer's is
-- what the store is told of next time (§4.6, Q9). The customer said "I am
-- here, bring it again" (§4.2, Q5).
ALTER TABLE orders
    ADD COLUMN fail_fault TEXT NOT NULL DEFAULT '' CHECK (fail_fault IN ('', 'customer', 'store')),
    ADD COLUMN redeliver_asked_at TIMESTAMPTZ;
CREATE INDEX orders_fail_phone_idx ON orders (merchant_id, customer_phone, created_at) WHERE fail_fault = 'customer';
CREATE INDEX orders_fail_member_idx ON orders (member_id, created_at) WHERE fail_fault = 'customer';

-- the store's minutes (§6): how long a rider waits at the door, how long a
-- failed delivery may wait before the store is reminded
ALTER TABLE branches
    ADD COLUMN fail_wait_minutes INT NOT NULL DEFAULT 10 CHECK (fail_wait_minutes BETWEEN 3 AND 30),
    ADD COLUMN fail_remind_minutes INT NOT NULL DEFAULT 15 CHECK (fail_remind_minutes BETWEEN 5 AND 60);

-- order.delivery_failed (§7): besides order.status_changed, with why
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_order_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'order.created', 'order', NEW.id, '{}');
        RETURN NULL;
    END IF;
    IF NEW.acceptance_status = 'cancelled' AND OLD.acceptance_status IS DISTINCT FROM 'cancelled' THEN
        PERFORM open_event(NEW.branch_id, 'order.cancelled', 'order', NEW.id,
            jsonb_build_object('acceptance_status', OLD.acceptance_status, 'fulfillment_status', OLD.fulfillment_status));
    ELSIF (NEW.acceptance_status, NEW.packing_status, NEW.fulfillment_status, NEW.payment_status, NEW.service_status)
        IS DISTINCT FROM (OLD.acceptance_status, OLD.packing_status, OLD.fulfillment_status, OLD.payment_status, OLD.service_status) THEN
        PERFORM open_event(NEW.branch_id, 'order.status_changed', 'order', NEW.id,
            jsonb_build_object('acceptance_status', OLD.acceptance_status, 'packing_status', OLD.packing_status,
                'fulfillment_status', OLD.fulfillment_status, 'payment_status', OLD.payment_status, 'service_status', OLD.service_status));
        IF NEW.fulfillment_status = 'delivery_failed' AND OLD.fulfillment_status IS DISTINCT FROM 'delivery_failed' THEN
            PERFORM open_event(NEW.branch_id, 'order.delivery_failed', 'order', NEW.id,
                jsonb_build_object('fulfillment_status', OLD.fulfillment_status,
                    'fail_code', COALESCE((SELECT t.fail_code FROM delivery_tasks t WHERE t.order_id = NEW.id), ''),
                    'fail_fault', NEW.fail_fault));
        END IF;
    END IF;
    IF NEW.subtotal IS DISTINCT FROM OLD.subtotal THEN
        PERFORM open_event(NEW.branch_id, 'order.items_changed', 'order', NEW.id,
            jsonb_build_object('subtotal', OLD.subtotal, 'total', OLD.total));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_order_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'order.created', 'order', NEW.id, '{}');
        RETURN NULL;
    END IF;
    IF NEW.acceptance_status = 'cancelled' AND OLD.acceptance_status IS DISTINCT FROM 'cancelled' THEN
        PERFORM open_event(NEW.branch_id, 'order.cancelled', 'order', NEW.id,
            jsonb_build_object('acceptance_status', OLD.acceptance_status, 'fulfillment_status', OLD.fulfillment_status));
    ELSIF (NEW.acceptance_status, NEW.packing_status, NEW.fulfillment_status, NEW.payment_status, NEW.service_status)
        IS DISTINCT FROM (OLD.acceptance_status, OLD.packing_status, OLD.fulfillment_status, OLD.payment_status, OLD.service_status) THEN
        PERFORM open_event(NEW.branch_id, 'order.status_changed', 'order', NEW.id,
            jsonb_build_object('acceptance_status', OLD.acceptance_status, 'packing_status', OLD.packing_status,
                'fulfillment_status', OLD.fulfillment_status, 'payment_status', OLD.payment_status, 'service_status', OLD.service_status));
    END IF;
    IF NEW.subtotal IS DISTINCT FROM OLD.subtotal THEN
        PERFORM open_event(NEW.branch_id, 'order.items_changed', 'order', NEW.id,
            jsonb_build_object('subtotal', OLD.subtotal, 'total', OLD.total));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
DELETE FROM open_events WHERE type = 'order.delivery_failed';
ALTER TABLE branches DROP COLUMN fail_remind_minutes, DROP COLUMN fail_wait_minutes;
DROP INDEX orders_fail_member_idx;
DROP INDEX orders_fail_phone_idx;
ALTER TABLE orders DROP COLUMN redeliver_asked_at, DROP COLUMN fail_fault;
ALTER TABLE delivery_tasks
    DROP COLUMN photo_later,
    DROP COLUMN failed_by,
    DROP COLUMN failed_at,
    DROP COLUMN fail_code,
    DROP COLUMN texts,
    DROP COLUMN calls,
    DROP COLUMN wait_minutes,
    DROP COLUMN wait_started_at;
