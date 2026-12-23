-- +goose Up
-- Code review R11 (main 21f1e0c), batch 7: the rest of the server.

-- B05…B08-2: when the money reminder last looked at a request and could not
-- remind yet (what the person owes the store covers the claim for now).
-- Those looked at wait behind the ones not looked at, so that they cannot
-- fill every turn.
ALTER TABLE staff_requests ADD COLUMN money_looked_at TIMESTAMPTZ;

-- B12b…B16-3: parcels told the second time that their keeping ends, before
-- 00270 added when they were told. With no time they were neither told
-- again nor let go, for good. They count as told now: two more days.
UPDATE parcels SET expiry_reminded_at = now() WHERE expiry_reminded = 2 AND expiry_reminded_at IS NULL;

-- B28…B30-6: the extension typed with the phone of an application to open a
-- store (the site's form, a customer's): it was read and dropped.
ALTER TABLE merchant_applications ADD COLUMN phone_ext TEXT NOT NULL DEFAULT '' CHECK (phone_ext ~ '^[0-9]{0,8}$');

-- M3-1: a booking that is not forced may not be put over a forced one
-- (00280), but one already under it may give time back: clocked off early,
-- finished sooner, a room ready sooner. The trigger asked of every change of
-- the time, and those were refused as "busy then".
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION service_busy_over_forced() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.forced THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE' AND NOT OLD.forced AND OLD.kind = NEW.kind
        AND OLD.staff_id IS NOT DISTINCT FROM NEW.staff_id AND OLD.resource_id IS NOT DISTINCT FROM NEW.resource_id
        AND OLD.during @> NEW.during THEN
        RETURN NEW;
    END IF;
    IF NEW.staff_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_busy b
            WHERE b.staff_id = NEW.staff_id AND b.forced AND b.id <> NEW.id AND b.during && NEW.during
              AND NOT (b.kind = 'trip' AND NEW.kind = 'trip')) THEN
        RAISE EXCEPTION 'the person is busy then' USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'service_busy_staff';
    END IF;
    IF NEW.resource_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_busy b
            WHERE b.resource_id = NEW.resource_id AND b.forced AND b.id <> NEW.id AND b.during && NEW.during) THEN
        RAISE EXCEPTION 'the room is busy then' USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'service_busy_resource';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- M3-2: order.delivery_failed says why: the rider's reason, and with no
-- rider the outside courier's (courier_jobs, 00324), whose delivery task was
-- taken away when the order was handed over, so the event said ''.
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

-- M3-5: a brand's code is no other merchant's store code either. 00280
-- looked at a store's code against the others' brands; a brand written
-- after was looked at against chain brands only, and a store whose main
-- brand is an outlet keeps its own code outside brands.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION brands_chain_code() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.chain_brand_id IS NOT NULL THEN
        IF NEW.code IS DISTINCT FROM (SELECT code FROM chain_brands WHERE id = NEW.chain_brand_id) THEN
            RAISE EXCEPTION 'an outlet carries its brand''s code' USING ERRCODE = 'check_violation',
                CONSTRAINT = 'brands_outlet_code';
        END IF;
    ELSIF NEW.code <> '' AND (EXISTS (SELECT 1 FROM chain_brands WHERE code = NEW.code)
        OR EXISTS (SELECT 1 FROM branches b WHERE b.store_code = NEW.code
            AND b.merchant_id <> (SELECT m.merchant_id FROM branches m WHERE m.id = NEW.branch_id))) THEN
        RAISE EXCEPTION 'brand code taken' USING ERRCODE = 'unique_violation', CONSTRAINT = 'brands_code';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION brands_chain_code() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.chain_brand_id IS NOT NULL THEN
        IF NEW.code IS DISTINCT FROM (SELECT code FROM chain_brands WHERE id = NEW.chain_brand_id) THEN
            RAISE EXCEPTION 'an outlet carries its brand''s code' USING ERRCODE = 'check_violation',
                CONSTRAINT = 'brands_outlet_code';
        END IF;
    ELSIF NEW.code <> '' AND EXISTS (SELECT 1 FROM chain_brands WHERE code = NEW.code) THEN
        RAISE EXCEPTION 'brand code taken' USING ERRCODE = 'unique_violation', CONSTRAINT = 'brands_code';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION service_busy_over_forced() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.forced THEN
        RETURN NEW;
    END IF;
    IF NEW.staff_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_busy b
            WHERE b.staff_id = NEW.staff_id AND b.forced AND b.id <> NEW.id AND b.during && NEW.during
              AND NOT (b.kind = 'trip' AND NEW.kind = 'trip')) THEN
        RAISE EXCEPTION 'the person is busy then' USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'service_busy_staff';
    END IF;
    IF NEW.resource_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_busy b
            WHERE b.resource_id = NEW.resource_id AND b.forced AND b.id <> NEW.id AND b.during && NEW.during) THEN
        RAISE EXCEPTION 'the room is busy then' USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'service_busy_resource';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
ALTER TABLE merchant_applications DROP COLUMN phone_ext;
ALTER TABLE staff_requests DROP COLUMN money_looked_at;
