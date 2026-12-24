-- +goose Up
-- 平台推单补齐第 2 批：谁配送 (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5).
-- A pushed order says who delivers it: the platform's rider, the customer
-- (both as before), or the store itself. A store-delivered platform order is
-- a delivery of the store's: it has the address and the number to call, the
-- delivery fee the customer paid on the platform (rule KF8), goes over the
-- dispatch desk to one of the store's riders, and the platform hears how far
-- the rider is (delivery.*).

ALTER TABLE orders DROP CONSTRAINT orders_platform_pickup_check;
ALTER TABLE orders ADD CONSTRAINT orders_platform_pickup_check
    CHECK (platform_pickup IN ('', 'rider', 'customer', 'store'));
-- only a store-delivered platform order is a delivery, and it always is
ALTER TABLE orders ADD CONSTRAINT orders_platform_store_delivery
    CHECK (platform_id IS NULL OR (platform_pickup = 'store') = (service_type = 'delivery'));

-- The number a platform gives for the customer is often its relay number
-- with an extension the rider dials after it.
ALTER TABLE orders ADD COLUMN contact_pin TEXT NOT NULL DEFAULT '';

-- The store takes the orders of this platform that it delivers itself (Q2):
-- each shop on a platform says so, off until the owner turns it on.
ALTER TABLE branch_platforms ADD COLUMN store_delivery BOOLEAN NOT NULL DEFAULT false;

-- +goose StatementBegin
-- the platform hears that the store's status is other than it was (it reads
-- it again) when the store starts or stops taking the orders it delivers too
CREATE OR REPLACE FUNCTION partner_shop_terms() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.partner_id IS NOT NULL AND (NEW.markup_bp, NEW.round_step) IS DISTINCT FROM (OLD.markup_bp, OLD.round_step) THEN
        NEW.catalog_changed_at := now();
    END IF;
    IF NEW.partner_id IS NOT NULL AND (NEW.enabled, NEW.store_delivery) IS DISTINCT FROM (OLD.enabled, OLD.store_delivery) THEN
        PERFORM partner_tell(NEW.partner_id, NEW.branch_id, NEW.platform_id, NEW.shop_ref, 'store.status_changed', NEW.branch_id, '{}');
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd

-- A pushed order's address is kept to deliver it, no longer (Q5): 30 days
-- after it is over the number, the unit and the way in are blanked
-- (contact_masked_at says when).
ALTER TABLE platform_pushes ADD COLUMN contact_masked_at TIMESTAMPTZ,
    -- when the platform promised the customer the order
    ADD COLUMN deliver_by TIMESTAMPTZ,
    -- the delivery fee the platform said the customer paid, of an order the
    -- store delivers itself: the order's delivery fee is this (rule KF8)
    ADD COLUMN delivery_fee BIGINT NOT NULL DEFAULT 0 CHECK (delivery_fee >= 0);

ALTER TABLE partner_callbacks DROP CONSTRAINT partner_callbacks_type_check;
ALTER TABLE partner_callbacks ADD CONSTRAINT partner_callbacks_type_check CHECK (type IN ('order.accepted', 'order.rejected',
    'order.ready', 'order.cancelled_by_store', 'catalog.changed', 'item.sold_out', 'item.back_in_stock', 'store.status_changed',
    'delivery.assigned', 'delivery.picked_up', 'delivery.delivered', 'delivery.failed'));

-- +goose StatementBegin
-- phone_masked hides the middle of a number: +63917***4567.
CREATE FUNCTION phone_masked(p TEXT) RETURNS TEXT LANGUAGE sql IMMUTABLE AS $f$
    SELECT CASE WHEN p IS NULL OR p = '' THEN ''
        WHEN length(p) <= 7 THEN '***' || right(p, 2)
        ELSE left(p, length(p) - 7) || '***' || right(p, 4) END;
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
-- a pushed order: accepted or rejected here (pushed to wait for the store),
-- ready (packed), cancelled by the store; and of one the store delivers
-- itself, its rider left with it, delivered it, or could not
CREATE OR REPLACE FUNCTION partner_order_callbacks() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
    t TEXT;
    d JSONB;
BEGIN
    IF (NEW.acceptance_status, NEW.packing_status, NEW.fulfillment_status)
        IS NOT DISTINCT FROM (OLD.acceptance_status, OLD.packing_status, OLD.fulfillment_status) THEN
        RETURN NULL;
    END IF;
    SELECT * INTO pp FROM platform_pushes WHERE order_id = NEW.id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    d := jsonb_build_object('platform_order_no', pp.platform_order_no);
    IF NEW.acceptance_status IS DISTINCT FROM OLD.acceptance_status THEN
        IF OLD.acceptance_status = 'pending' AND pp.accept_mode = 'store' AND NEW.acceptance_status = 'accepted' THEN
            t := 'order.accepted';
        ELSIF OLD.acceptance_status = 'pending' AND pp.accept_mode = 'store' AND NEW.acceptance_status IN ('rejected', 'cancelled')
            AND pp.cancelled_at IS NULL THEN
            t := 'order.rejected';
        ELSIF NEW.acceptance_status IN ('cancelled', 'rejected') AND pp.cancelled_at IS NULL THEN
            t := 'order.cancelled_by_store';
        END IF;
    ELSIF NEW.packing_status = 'packed' AND OLD.packing_status IS DISTINCT FROM 'packed' THEN
        t := 'order.ready';
    END IF;
    IF t IS NOT NULL THEN
        -- the partner that pushed it, even when the shop was taken off since
        PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, t, NEW.id, d);
    END IF;
    IF NEW.platform_pickup = 'store' AND NEW.fulfillment_status IS DISTINCT FROM OLD.fulfillment_status
        AND NEW.acceptance_status = 'accepted' THEN
        t := NULL;
        IF NEW.fulfillment_status = 'out_for_delivery' AND OLD.fulfillment_status NOT IN ('out_for_delivery', 'arrived') THEN
            t := 'delivery.picked_up';
            d := d || jsonb_build_object('at', now());
        ELSIF NEW.fulfillment_status = 'delivered' THEN
            t := 'delivery.delivered';
            d := d || jsonb_build_object('at', now());
        ELSIF NEW.fulfillment_status = 'delivery_failed' THEN
            t := 'delivery.failed';
            d := d || jsonb_build_object('at', now(), 'reason', COALESCE(
                (SELECT NULLIF(k.fail_code, '') FROM delivery_tasks k WHERE k.order_id = NEW.id),
                (SELECT j.fail_code FROM courier_jobs j WHERE j.order_id = NEW.id AND j.status = 'failed'
                    ORDER BY j.id DESC LIMIT 1), 'other'));
        END IF;
        IF t IS NOT NULL THEN
            PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, t, NEW.id, d);
        END IF;
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
-- the store gave a pushed order it delivers itself to one of its riders, or
-- to another one: the platform hears who (the name, the number masked: Q13)
CREATE FUNCTION partner_delivery_assigned() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
BEGIN
    IF NEW.status NOT IN ('assigned', 'picked_up', 'arrived') THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.rider_id = OLD.rider_id AND (NEW.status <> 'assigned' OR OLD.status = 'assigned') THEN
        RETURN NULL;
    END IF;
    SELECT p.* INTO pp FROM platform_pushes p JOIN orders o ON o.id = p.order_id
        WHERE p.order_id = NEW.order_id AND o.platform_pickup = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, 'delivery.assigned', NEW.order_id,
        (SELECT jsonb_build_object('platform_order_no', pp.platform_order_no, 'at', now(),
            'rider_name', u.display_name, 'rider_phone', phone_masked(u.phone))
        FROM users u WHERE u.id = NEW.rider_id));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER partner_delivery_assigned AFTER INSERT OR UPDATE OF rider_id, status ON delivery_tasks
    FOR EACH ROW EXECUTE FUNCTION partner_delivery_assigned();

-- +goose StatementBegin
-- or handed it to an outside courier (docs/DISPATCH_DESIGN.md §20): the
-- platform hears which service has it and its tracking link. What staff
-- typed about the courier's rider (a name, a number, a plate) stays with the
-- store.
CREATE FUNCTION partner_delivery_courier() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
BEGIN
    SELECT p.* INTO pp FROM platform_pushes p JOIN orders o ON o.id = p.order_id
        WHERE p.order_id = NEW.order_id AND o.platform_pickup = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, 'delivery.assigned', NEW.order_id,
        jsonb_build_object('platform_order_no', pp.platform_order_no, 'at', now(), 'rider_name', NEW.service,
            'rider_phone', '', 'courier', true, 'track_url', NEW.track_url));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER partner_delivery_courier AFTER INSERT ON courier_jobs
    FOR EACH ROW EXECUTE FUNCTION partner_delivery_courier();

-- +goose Down
DROP TRIGGER partner_delivery_courier ON courier_jobs;
DROP FUNCTION partner_delivery_courier();
DROP TRIGGER partner_delivery_assigned ON delivery_tasks;
DROP FUNCTION partner_delivery_assigned();
DELETE FROM partner_callbacks WHERE type LIKE 'delivery.%';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_order_callbacks() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
    t TEXT;
BEGIN
    IF (NEW.acceptance_status, NEW.packing_status) IS NOT DISTINCT FROM (OLD.acceptance_status, OLD.packing_status) THEN
        RETURN NULL;
    END IF;
    SELECT * INTO pp FROM platform_pushes WHERE order_id = NEW.id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF NEW.acceptance_status IS DISTINCT FROM OLD.acceptance_status THEN
        IF OLD.acceptance_status = 'pending' AND pp.accept_mode = 'store' AND NEW.acceptance_status = 'accepted' THEN
            t := 'order.accepted';
        ELSIF OLD.acceptance_status = 'pending' AND pp.accept_mode = 'store' AND NEW.acceptance_status IN ('rejected', 'cancelled')
            AND pp.cancelled_at IS NULL THEN
            t := 'order.rejected';
        ELSIF NEW.acceptance_status IN ('cancelled', 'rejected') AND pp.cancelled_at IS NULL THEN
            t := 'order.cancelled_by_store';
        END IF;
    ELSIF NEW.packing_status = 'packed' AND OLD.packing_status IS DISTINCT FROM 'packed' THEN
        t := 'order.ready';
    END IF;
    IF t IS NOT NULL THEN
        PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, t, NEW.id,
            jsonb_build_object('platform_order_no', pp.platform_order_no));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
DROP FUNCTION phone_masked(TEXT);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_shop_terms() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.partner_id IS NOT NULL AND (NEW.markup_bp, NEW.round_step) IS DISTINCT FROM (OLD.markup_bp, OLD.round_step) THEN
        NEW.catalog_changed_at := now();
    END IF;
    IF NEW.partner_id IS NOT NULL AND NEW.enabled IS DISTINCT FROM OLD.enabled THEN
        PERFORM partner_tell(NEW.partner_id, NEW.branch_id, NEW.platform_id, NEW.shop_ref, 'store.status_changed', NEW.branch_id, '{}');
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd
ALTER TABLE partner_callbacks DROP CONSTRAINT partner_callbacks_type_check;
ALTER TABLE partner_callbacks ADD CONSTRAINT partner_callbacks_type_check CHECK (type IN ('order.accepted', 'order.rejected',
    'order.ready', 'order.cancelled_by_store', 'catalog.changed', 'item.sold_out', 'item.back_in_stock', 'store.status_changed'));
ALTER TABLE platform_pushes DROP COLUMN contact_masked_at, DROP COLUMN deliver_by, DROP COLUMN delivery_fee;
ALTER TABLE branch_platforms DROP COLUMN store_delivery;
ALTER TABLE orders DROP COLUMN contact_pin;
ALTER TABLE orders DROP CONSTRAINT orders_platform_store_delivery;
ALTER TABLE orders DROP CONSTRAINT orders_platform_pickup_check;
ALTER TABLE orders ADD CONSTRAINT orders_platform_pickup_check CHECK (platform_pickup IN ('', 'rider', 'customer'));
