-- +goose Up
-- 让 TA 帮忙付款 (docs/PAY_FOR_ME_DESIGN.md, DF1–DF15; brian 2027-01-02): the
-- one who placed an order asks a friend to pay all of it, from the friend's
-- balance at the store or by a transfer to the store's code. Everything the
-- order gives back then goes to the friend (orders.payer_customer_id, NULL:
-- the one who placed it pays).

-- who paid an order for the one who placed it (DF10, DF12)
ALTER TABLE orders ADD COLUMN payer_customer_id BIGINT REFERENCES customers(id);
CREATE INDEX orders_payer ON orders (payer_customer_id, created_at DESC) WHERE payer_customer_id IS NOT NULL;
ALTER TABLE orders ADD CONSTRAINT orders_payer_other CHECK (payer_customer_id IS DISTINCT FROM customer_id OR customer_id IS NULL);

-- placed to be paid by a friend first and nobody did yet (DF3): the store
-- does not see it, its time to accept does not run
ALTER TABLE orders ADD COLUMN awaiting_payer BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE orders ADD CONSTRAINT orders_awaiting_payer CHECK (NOT awaiting_payer OR acceptance_status = 'pending');

-- one asking: first (the order waits for it) or later (an order paid at the
-- door goes its way meanwhile). holder is who is paying now, until
-- hold_until, what was to pay when they began; paid_by who paid, also by a
-- transfer that came after the asking was over (DF-S6).
CREATE TABLE pay_asks (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    timing      TEXT NOT NULL CHECK (timing IN ('first', 'later')),
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 50),
    code        TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'expired', 'ended')),
    end_reason  TEXT NOT NULL DEFAULT '' CHECK (end_reason IN ('', 'self', 'withdrawn', 'closed', 'handed')),
    expires_at  TIMESTAMPTZ,
    holder_id   BIGINT REFERENCES customers(id),
    hold_until  TIMESTAMPTZ,
    hold_amount BIGINT CHECK (hold_amount > 0),
    paid_by     BIGINT REFERENCES customers(id),
    paid_how    TEXT CHECK (paid_how IN ('credit', 'transfer')),
    paid_amount BIGINT CHECK (paid_amount > 0),
    paid_at     TIMESTAMPTZ,
    claim_id    BIGINT REFERENCES order_pay_claims(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at    TIMESTAMPTZ,
    CONSTRAINT pay_asks_first_ends CHECK ((timing = 'first') = (expires_at IS NOT NULL) OR status <> 'open'),
    CONSTRAINT pay_asks_hold CHECK (num_nonnulls(holder_id, hold_until, hold_amount) IN (0, 3)),
    CONSTRAINT pay_asks_paid CHECK (num_nonnulls(paid_by, paid_how, paid_amount, paid_at) IN (0, 4)),
    CONSTRAINT pay_asks_paid_status CHECK (status <> 'paid' OR paid_by IS NOT NULL),
    CONSTRAINT pay_asks_claim CHECK ((paid_how = 'transfer') = (claim_id IS NOT NULL) OR paid_how IS NULL AND claim_id IS NULL),
    CONSTRAINT pay_asks_other CHECK (paid_by <> customer_id AND holder_id <> customer_id),
    CONSTRAINT pay_asks_over CHECK ((status = 'open') = (ended_at IS NULL))
);
CREATE UNIQUE INDEX pay_asks_code ON pay_asks (code);
CREATE UNIQUE INDEX pay_asks_open ON pay_asks (order_id) WHERE status = 'open';
CREATE UNIQUE INDEX pay_asks_one_payer ON pay_asks (order_id) WHERE paid_by IS NOT NULL;
CREATE INDEX pay_asks_order ON pay_asks (order_id, id);
CREATE INDEX pay_asks_customer ON pay_asks (customer_id, created_at DESC);
CREATE INDEX pay_asks_due ON pay_asks (expires_at) WHERE status = 'open' AND timing = 'first';

-- who began to pay an asking, and what was to pay then: one whose money
-- comes after it was over may still say so (§8)
CREATE TABLE pay_ask_holds (
    id          BIGSERIAL PRIMARY KEY,
    ask_id      BIGINT NOT NULL REFERENCES pay_asks(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    amount      BIGINT NOT NULL CHECK (amount > 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX pay_ask_holds_who ON pay_ask_holds (ask_id, customer_id, id DESC);

-- the webhooks hear of an order once the store does (DF3): while it waits for
-- a friend to pay, nothing is said of it; paid (or its transfer sent), it is
-- made; one nobody paid never was
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_order_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NOT NEW.awaiting_payer THEN
            PERFORM open_event(NEW.branch_id, 'order.created', 'order', NEW.id, '{}');
        END IF;
        RETURN NULL;
    END IF;
    IF OLD.awaiting_payer OR NEW.awaiting_payer THEN
        IF EXISTS (SELECT 1 FROM open_events e WHERE e.object_kind = 'order' AND e.object_id = NEW.id AND e.type = 'order.created') THEN
            -- told of before (a transfer the store did not see): it hears how it ends
            IF NEW.awaiting_payer THEN
                RETURN NULL;
            END IF;
        ELSE
            IF NOT NEW.awaiting_payer AND NEW.acceptance_status NOT IN ('cancelled', 'rejected') THEN
                PERFORM open_event(NEW.branch_id, 'order.created', 'order', NEW.id, '{}');
            END IF;
            RETURN NULL;
        END IF;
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
                    'fail_code', COALESCE(
                        (SELECT NULLIF(t.fail_code, '') FROM delivery_tasks t WHERE t.order_id = NEW.id),
                        (SELECT j.fail_code FROM courier_jobs j WHERE j.order_id = NEW.id AND j.status = 'failed'
                            ORDER BY j.id DESC LIMIT 1), ''),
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
        IF NEW.fulfillment_status = 'delivery_failed' AND OLD.fulfillment_status IS DISTINCT FROM 'delivery_failed' THEN
            PERFORM open_event(NEW.branch_id, 'order.delivery_failed', 'order', NEW.id,
                jsonb_build_object('fulfillment_status', OLD.fulfillment_status,
                    'fail_code', COALESCE(
                        (SELECT NULLIF(t.fail_code, '') FROM delivery_tasks t WHERE t.order_id = NEW.id),
                        (SELECT j.fail_code FROM courier_jobs j WHERE j.order_id = NEW.id AND j.status = 'failed'
                            ORDER BY j.id DESC LIMIT 1), ''),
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
DROP TABLE IF EXISTS pay_ask_holds;
DROP TABLE IF EXISTS pay_asks;
ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_awaiting_payer;
ALTER TABLE orders DROP COLUMN IF EXISTS awaiting_payer;
ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_payer_other;
ALTER TABLE orders DROP COLUMN IF EXISTS payer_customer_id;
