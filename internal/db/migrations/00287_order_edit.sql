-- +goose Up
-- Changing an order's details after it was placed, batch 1
-- (docs/ORDER_EDIT_DESIGN.md §5, §13): staff change who to reach, the unit,
-- the way in, the place within the same delivery area, the note and the
-- time; nothing of the money moves.

-- the latest change, for the "changed" tag of the order lists
ALTER TABLE orders ADD COLUMN details_changed_at TIMESTAMPTZ;

-- One row a change, only ever added to: who, why, what (each field before
-- and after), who was told. The rider's "seen" is the one thing filled in
-- later.
CREATE TABLE order_changes (
    id            BIGSERIAL PRIMARY KEY,
    order_id      BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    actor_type    TEXT NOT NULL CHECK (actor_type IN ('staff', 'customer', 'key')),
    actor_id      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reason        TEXT NOT NULL CHECK (reason IN ('message', 'call', 'typo', 'other')),
    reason_note   TEXT NOT NULL DEFAULT '' CHECK (length(reason_note) <= 200),
    -- [{"field": "contact_phone", "from": "…", "to": "…"}, …]
    fields        JSONB NOT NULL CHECK (jsonb_typeof(fields) = 'array' AND jsonb_array_length(fields) > 0),
    -- the rider on the order then, pushed to; when they opened the task after
    rider_id      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    rider_seen_at TIMESTAMPTZ,
    told_customer BOOLEAN NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX order_changes_order_idx ON order_changes (order_id, id);

-- +goose StatementBegin
CREATE FUNCTION order_changes_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    -- a person or a rider who is gone takes their id off, nothing else moves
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

-- order.details_changed (§10): which fields, never their values; the order
-- itself goes with the event as the reads show it
CREATE FUNCTION open_order_change_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM open_event(NEW.branch_id, 'order.details_changed', 'order', NEW.order_id,
        jsonb_build_object('fields', (SELECT jsonb_agg(f->>'field') FROM jsonb_array_elements(NEW.fields) f)));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER order_changes_append_only BEFORE UPDATE ON order_changes
    FOR EACH ROW EXECUTE FUNCTION order_changes_append_only();
CREATE TRIGGER open_order_change_events AFTER INSERT ON order_changes
    FOR EACH ROW EXECUTE FUNCTION open_order_change_events();

-- order.edit (Q1): managers and order takers have it by default, so a store
-- whose owner saved its roles before it existed gives it to them now, where
-- they can read orders.
UPDATE branch_role_perms SET perms = array_append(perms, 'order.edit')
WHERE role IN ('manager', 'cashier') AND NOT 'order.edit' = ANY (perms) AND 'order.view' = ANY (perms);
UPDATE hq_role_perms SET perms = array_append(perms, 'order.edit')
WHERE role IN ('manager', 'cashier') AND NOT 'order.edit' = ANY (perms) AND 'order.view' = ANY (perms);

-- +goose Down
UPDATE hq_role_perms SET perms = array_remove(perms, 'order.edit');
UPDATE branch_role_perms SET perms = array_remove(perms, 'order.edit');
DROP TRIGGER open_order_change_events ON order_changes;
DROP TRIGGER order_changes_append_only ON order_changes;
DROP FUNCTION open_order_change_events();
DROP FUNCTION order_changes_append_only();
DROP TABLE order_changes;
ALTER TABLE orders DROP COLUMN details_changed_at;
