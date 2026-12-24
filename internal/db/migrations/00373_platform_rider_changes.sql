-- +goose Up
-- The platform's rider, in full (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8,
-- batch 1): who they are by the platform's own number, how to reach them,
-- their plate, when they are due at the store; that the platform took the
-- order off a rider (unassigned); who had it before; and every step kept.
-- No money moves.
ALTER TABLE platform_pushes
    ADD COLUMN rider_ref   TEXT NOT NULL DEFAULT '' CHECK (char_length(rider_ref) <= 60),
    ADD COLUMN rider_phone TEXT NOT NULL DEFAULT '' CHECK (char_length(rider_phone) <= 40),
    ADD COLUMN rider_plate TEXT NOT NULL DEFAULT '' CHECK (char_length(rider_plate) <= 20),
    ADD COLUMN rider_eta   TIMESTAMPTZ,
    -- the rider before this one, once the platform changed them (or took
    -- the order off them and has nobody yet)
    ADD COLUMN rider_was_ref   TEXT NOT NULL DEFAULT '',
    ADD COLUMN rider_was_name  TEXT NOT NULL DEFAULT '',
    ADD COLUMN rider_was_plate TEXT NOT NULL DEFAULT '',
    -- the rider changed while the order was packed and waiting: the desk is
    -- told once (Q15), until someone there says they saw it
    ADD COLUMN rider_swapped_at   TIMESTAMPTZ,
    ADD COLUMN rider_swap_seen_at TIMESTAMPTZ,
    ADD COLUMN rider_swap_seen_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD CONSTRAINT platform_pushes_rider_swap_seen CHECK (rider_swap_seen_at IS NULL OR rider_swapped_at IS NOT NULL),
    DROP CONSTRAINT platform_pushes_rider_status_check,
    ADD CONSTRAINT platform_pushes_rider_status_check
        CHECK (rider_status IN ('', 'assigned', 'arrived', 'picked_up', 'delivered', 'failed', 'unassigned'));

-- platform_rider_events is what the platform said of its rider, step by
-- step: only added to.
CREATE TABLE platform_rider_events (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    status      TEXT NOT NULL CHECK (status IN ('assigned', 'arrived', 'picked_up', 'delivered', 'failed', 'unassigned')),
    rider_ref   TEXT NOT NULL DEFAULT '',
    rider_name  TEXT NOT NULL DEFAULT '',
    rider_phone TEXT NOT NULL DEFAULT '',
    rider_plate TEXT NOT NULL DEFAULT '',
    eta         TIMESTAMPTZ,
    -- another rider than the one before
    swapped     BOOLEAN NOT NULL DEFAULT false,
    -- said after the order was taken away: handed on to another rider on
    -- the way, the order's own state does not go back
    on_the_way  BOOLEAN NOT NULL DEFAULT false,
    occurred_at TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX platform_rider_events_order_idx ON platform_rider_events (order_id, id);

-- +goose StatementBegin
CREATE FUNCTION platform_rider_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    -- 30 days on the rider's number and plate are blanked, nothing else moves
    IF (NEW.id, NEW.order_id, NEW.branch_id, NEW.status, NEW.rider_ref, NEW.rider_name, NEW.eta, NEW.swapped, NEW.on_the_way,
            NEW.occurred_at, NEW.created_at)
        IS DISTINCT FROM (OLD.id, OLD.order_id, OLD.branch_id, OLD.status, OLD.rider_ref, OLD.rider_name, OLD.eta, OLD.swapped,
            OLD.on_the_way, OLD.occurred_at, OLD.created_at)
        OR NEW.rider_phone NOT IN ('', OLD.rider_phone) OR NEW.rider_plate NOT IN ('', OLD.rider_plate) THEN
        RAISE EXCEPTION 'platform_rider_events rows are only added to';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER platform_rider_events_append_only BEFORE UPDATE ON platform_rider_events
    FOR EACH ROW EXECUTE FUNCTION platform_rider_events_append_only();

-- +goose Down
DROP TABLE platform_rider_events;
DROP FUNCTION platform_rider_events_append_only();
UPDATE platform_pushes SET rider_status = '' WHERE rider_status = 'unassigned';
ALTER TABLE platform_pushes
    DROP CONSTRAINT platform_pushes_rider_status_check,
    ADD CONSTRAINT platform_pushes_rider_status_check
        CHECK (rider_status IN ('', 'assigned', 'arrived', 'picked_up', 'delivered', 'failed')),
    DROP CONSTRAINT platform_pushes_rider_swap_seen,
    DROP COLUMN rider_swap_seen_by, DROP COLUMN rider_swap_seen_at, DROP COLUMN rider_swapped_at,
    DROP COLUMN rider_was_plate, DROP COLUMN rider_was_name, DROP COLUMN rider_was_ref,
    DROP COLUMN rider_eta, DROP COLUMN rider_plate, DROP COLUMN rider_phone, DROP COLUMN rider_ref;
