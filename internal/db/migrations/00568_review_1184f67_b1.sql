-- +goose Up
-- 审查 1184f67（R14）第 1 批（docs/reviews/R14-1184f67.md 第 7.1 节）。

-- F17-8（brian 2027-01-01 定）: the fee an outside courier asks for as it
-- comes back with the order may be more than what the store paid it in cash as
-- it left (docs/COURIER_PICKUP_DESIGN.md §14.3): the difference, paid then,
-- goes out of the drawer on that day.
ALTER TABLE courier_jobs ADD COLUMN fee_more BIGINT NOT NULL DEFAULT 0;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_fee_more
    CHECK (fee_more = 0 OR (fee_more > 0 AND fee_back = 0 AND fee_by = 'store_cash' AND status IN ('failed', 'cancelled')
        AND handed_at IS NOT NULL));
DROP INDEX courier_jobs_fee_paid;
CREATE INDEX courier_jobs_fee_paid ON courier_jobs (branch_id, handed_at) WHERE fee_cash > 0 OR fee_more > 0;
-- what went out with a courier is counted on the day it was handed over
-- (B34…-7), no longer on the day it was written down
CREATE INDEX courier_jobs_handed_on ON courier_jobs (branch_id, handed_at) WHERE handed_at IS NOT NULL;

-- B34…-3, -4: an outside courier is written down first and comes for the bag
-- later (00566). The platform of a pushed order the store delivers itself
-- heard "delivery.assigned" as it was written down, the order still in the
-- kitchen, and nothing when it never came; the link or the service typed
-- after that it never heard of. It hears of it as the courier is handed the
-- bag, again when its service or link changes on the way, and that nobody has
-- it when it is called off on the way.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_delivery_courier() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
    off BOOLEAN := false;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'active' THEN
        off := NEW.status = 'cancelled';
        IF NOT off AND (NEW.status <> 'active' OR (NEW.service, NEW.track_url) IS NOT DISTINCT FROM (OLD.service, OLD.track_url)) THEN
            RETURN NULL; -- delivered, or back with it: the order says so
        END IF;
    ELSIF NEW.status <> 'active' THEN
        RETURN NULL;
    END IF;
    -- an order that closes takes its courier with it: order.cancelled_by_store says so
    SELECT p.* INTO pp FROM platform_pushes p JOIN orders o ON o.id = p.order_id
        WHERE p.order_id = NEW.order_id AND o.platform_pickup = 'store' AND o.acceptance_status = 'accepted';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF off THEN
        PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, 'delivery.unassigned', NEW.order_id,
            jsonb_build_object('platform_order_no', pp.platform_order_no, 'at', now()));
    ELSE
        PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, 'delivery.assigned', NEW.order_id,
            jsonb_build_object('platform_order_no', pp.platform_order_no, 'at', now(), 'rider_name', NEW.service,
                'rider_phone', '', 'courier', true, 'track_url', NEW.track_url));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
DROP TRIGGER partner_delivery_courier ON courier_jobs;
CREATE TRIGGER partner_delivery_courier AFTER INSERT OR UPDATE OF status, service, track_url ON courier_jobs
    FOR EACH ROW EXECUTE FUNCTION partner_delivery_courier();

-- +goose Down
DROP TRIGGER partner_delivery_courier ON courier_jobs;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_delivery_courier() RETURNS trigger LANGUAGE plpgsql AS $f$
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
DROP INDEX courier_jobs_handed_on;
DROP INDEX courier_jobs_fee_paid;
CREATE INDEX courier_jobs_fee_paid ON courier_jobs (branch_id, handed_at) WHERE fee_cash > 0;
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_fee_more;
ALTER TABLE courier_jobs DROP COLUMN fee_more;
