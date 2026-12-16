-- +goose Up
-- The open API, batch 3 (docs/OPEN_API_DESIGN.md §6.8): what happened at a
-- merchant's stores, written in the same transaction as the change (an
-- outbox), and sent to the merchant's own addresses (webhooks) or read
-- back with GET /open/v1/events.

-- One row a change: what changed (type, the object), at which store, and
-- what it was before. The object itself is read when it is sent, as the
-- stable API reads it.
CREATE TABLE open_events (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL,
    branch_id    BIGINT NOT NULL,
    type         TEXT NOT NULL,
    object_kind  TEXT NOT NULL,
    object_id    BIGINT NOT NULL,
    previous     JSONB NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- handed to the addresses that want it; a transaction that commits
    -- late is still picked up (no cursor to have passed it)
    fanned_at    TIMESTAMPTZ
);
CREATE INDEX open_events_merchant_idx ON open_events (merchant_id, id);
CREATE INDEX open_events_unfanned_idx ON open_events (id) WHERE fanned_at IS NULL;
CREATE INDEX open_events_object_idx ON open_events (object_kind, object_id, id);
CREATE INDEX open_events_at_idx ON open_events (created_at);

-- A merchant's address that is sent its events (§6.8): at most 10 a
-- merchant, HTTPS only (checked when saved). The signing secret is sealed (vault "settings"):
-- sending needs it. One made with a key (key_id) gets what the key may read.
CREATE TABLE webhook_endpoints (
    id              BIGSERIAL PRIMARY KEY,
    merchant_id     BIGINT NOT NULL REFERENCES merchants(id),
    key_id          BIGINT REFERENCES api_keys(id),
    url             TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    secret          BYTEA NOT NULL,
    secret_last4    TEXT NOT NULL,
    -- the secret before "换一个" signs too until old_until (7 days)
    old_secret      BYTEA,
    old_until       TIMESTAMPTZ,
    types           TEXT[] NOT NULL,
    all_branches    BOOLEAN NOT NULL DEFAULT false,
    branch_ids      BIGINT[] NOT NULL DEFAULT '{}',
    pii             BOOLEAN NOT NULL DEFAULT false,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    disabled_at     TIMESTAMPTZ,
    disabled_reason TEXT NOT NULL DEFAULT '',
    -- failing since the first failure after the last success
    failing_since   TIMESTAMPTZ,
    last_ok_at      TIMESTAMPTZ,
    last_fail_at    TIMESTAMPTZ,
    created_by      BIGINT NOT NULL REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    CHECK (cardinality(types) > 0)
);
CREATE INDEX webhook_endpoints_merchant_idx ON webhook_endpoints (merchant_id) WHERE deleted_at IS NULL;

-- An event to an address: tried until it answers 2xx, for 3 days.
CREATE TABLE webhook_deliveries (
    id           BIGSERIAL PRIMARY KEY,
    endpoint_id  BIGINT NOT NULL REFERENCES webhook_endpoints(id),
    event_id     BIGINT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'failed')),
    attempts     INT NOT NULL DEFAULT 0,
    next_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ,
    last_code    INT NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    last_ms      INT NOT NULL DEFAULT 0,
    last_at      TIMESTAMPTZ,
    done_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (endpoint_id, event_id)
);
CREATE INDEX webhook_deliveries_due_idx ON webhook_deliveries (next_at) WHERE status = 'pending';
CREATE INDEX webhook_deliveries_endpoint_idx ON webhook_deliveries (endpoint_id, id DESC);

-- Each try of a delivery: when, what the address answered, how long it
-- took (§9.2: an event's every try, for the owner and the platform).
CREATE TABLE webhook_attempts (
    id           BIGSERIAL PRIMARY KEY,
    delivery_id  BIGINT NOT NULL REFERENCES webhook_deliveries(id) ON DELETE CASCADE,
    n            INT NOT NULL,
    ok           BOOLEAN NOT NULL,
    code         INT NOT NULL DEFAULT 0,
    error        TEXT NOT NULL DEFAULT '',
    ms           INT NOT NULL DEFAULT 0,
    at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX webhook_attempts_delivery_idx ON webhook_attempts (delivery_id, id);

-- +goose StatementBegin
-- open_listener: the merchant of a store, when it has a key not revoked or
-- an address; NULL otherwise, and nothing is written.
CREATE FUNCTION open_listener(p_branch BIGINT) RETURNS BIGINT LANGUAGE sql STABLE AS $f$
    SELECT b.merchant_id FROM branches b
    WHERE b.id = p_branch AND (
        EXISTS (SELECT 1 FROM api_keys k WHERE k.merchant_id = b.merchant_id AND k.revoked_at IS NULL)
        OR EXISTS (SELECT 1 FROM webhook_endpoints w WHERE w.merchant_id = b.merchant_id AND w.deleted_at IS NULL))
$f$;

CREATE FUNCTION open_event(p_branch BIGINT, p_type TEXT, p_kind TEXT, p_id BIGINT, p_prev JSONB) RETURNS void
LANGUAGE plpgsql AS $f$
DECLARE m BIGINT;
BEGIN
    m := open_listener(p_branch);
    IF m IS NOT NULL THEN
        INSERT INTO open_events (merchant_id, branch_id, type, object_kind, object_id, previous)
        VALUES (m, p_branch, p_type, p_kind, p_id, COALESCE(p_prev, '{}'));
    END IF;
END
$f$;

-- orders: made, its states, its goods (an add-on, a return), cancelled
CREATE FUNCTION open_order_events() RETURNS trigger LANGUAGE plpgsql AS $f$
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

-- goods: sold out, back, changed
CREATE FUNCTION open_item_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'item.updated', 'item', NEW.id, '{}');
    ELSIF NEW.sold_out AND NOT OLD.sold_out THEN
        PERFORM open_event(NEW.branch_id, 'item.sold_out', 'item', NEW.id, '{}');
    ELSIF OLD.sold_out AND NOT NEW.sold_out THEN
        PERFORM open_event(NEW.branch_id, 'item.back_in_stock', 'item', NEW.id, '{}');
    ELSIF (NEW.name, NEW.price, NEW.published, NEW.archived, NEW.category_id, NEW.description, NEW.image_url, NEW.local_price, NEW.hq_off)
        IS DISTINCT FROM (OLD.name, OLD.price, OLD.published, OLD.archived, OLD.category_id, OLD.description, OLD.image_url, OLD.local_price, OLD.hq_off) THEN
        PERFORM open_event(NEW.branch_id, 'item.updated', 'item', NEW.id,
            jsonb_build_object('name', OLD.name, 'price', OLD.price, 'published', OLD.published, 'archived', OLD.archived));
    END IF;
    RETURN NULL;
END
$f$;

-- members: made, changed
CREATE FUNCTION open_member_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'member.created', 'member', NEW.id, '{}');
    ELSIF (NEW.status, NEW.phone, NEW.name, NEW.contact, NEW.address_line, NEW.address_unit, NEW.note, NEW.expires_at, NEW.member_no)
        IS DISTINCT FROM (OLD.status, OLD.phone, OLD.name, OLD.contact, OLD.address_line, OLD.address_unit, OLD.note, OLD.expires_at, OLD.member_no) THEN
        PERFORM open_event(NEW.branch_id, 'member.updated', 'member', NEW.id, jsonb_build_object('status', OLD.status));
    END IF;
    RETURN NULL;
END
$f$;

-- the store: open, paused, its hours, closed down
CREATE FUNCTION open_store_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF (NEW.paused, NEW.open_time, NEW.close_time, NEW.opened_at, NEW.deleted_at)
        IS DISTINCT FROM (OLD.paused, OLD.open_time, OLD.close_time, OLD.opened_at, OLD.deleted_at) THEN
        PERFORM open_event(NEW.id, 'store.status_changed', 'store', NEW.id,
            jsonb_build_object('paused', OLD.paused, 'open_time', OLD.open_time, 'close_time', OLD.close_time));
    END IF;
    RETURN NULL;
END
$f$;

-- a table: sat at, paid and left
CREATE FUNCTION open_table_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'table.opened', 'table_session', NEW.id, '{}');
    ELSIF NEW.closed_at IS NOT NULL AND OLD.closed_at IS NULL THEN
        PERFORM open_event(NEW.branch_id, 'table.closed', 'table_session', NEW.id, jsonb_build_object('status', OLD.status));
    END IF;
    RETURN NULL;
END
$f$;

-- stock: a document took effect; an item fell under its line (the daily look)
CREATE FUNCTION open_stock_doc_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.posted_at IS NOT NULL AND (TG_OP = 'INSERT' OR OLD.posted_at IS NULL) THEN
        PERFORM open_event(NEW.branch_id, 'stock.doc_posted', 'stock_doc', NEW.id, jsonb_build_object('kind', NEW.kind));
    END IF;
    RETURN NULL;
END
$f$;

CREATE FUNCTION open_stock_alert_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.kind = 'low' AND NEW.ref ~ '^[0-9]+$' THEN
        PERFORM open_event(NEW.branch_id, 'stock.low', 'stock_item', NEW.ref::bigint, '{}');
    END IF;
    RETURN NULL;
END
$f$;

CREATE FUNCTION open_review_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM open_event(NEW.branch_id, 'review.created', 'review', NEW.id, '{}');
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER open_order_events AFTER INSERT OR UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION open_order_events();
CREATE TRIGGER open_item_events AFTER INSERT OR UPDATE ON menu_items FOR EACH ROW EXECUTE FUNCTION open_item_events();
CREATE TRIGGER open_member_events AFTER INSERT OR UPDATE ON store_members FOR EACH ROW EXECUTE FUNCTION open_member_events();
CREATE TRIGGER open_store_events AFTER UPDATE ON branches FOR EACH ROW EXECUTE FUNCTION open_store_events();
CREATE TRIGGER open_table_events AFTER INSERT OR UPDATE ON dining_sessions FOR EACH ROW EXECUTE FUNCTION open_table_events();
CREATE TRIGGER open_stock_doc_events AFTER INSERT OR UPDATE ON stock_docs FOR EACH ROW EXECUTE FUNCTION open_stock_doc_events();
CREATE TRIGGER open_stock_alert_events AFTER INSERT ON stock_alerts FOR EACH ROW EXECUTE FUNCTION open_stock_alert_events();
CREATE TRIGGER open_review_events AFTER INSERT ON reviews FOR EACH ROW EXECUTE FUNCTION open_review_events();

-- +goose Down
DROP TRIGGER open_review_events ON reviews;
DROP TRIGGER open_stock_alert_events ON stock_alerts;
DROP TRIGGER open_stock_doc_events ON stock_docs;
DROP TRIGGER open_table_events ON dining_sessions;
DROP TRIGGER open_store_events ON branches;
DROP TRIGGER open_member_events ON store_members;
DROP TRIGGER open_item_events ON menu_items;
DROP TRIGGER open_order_events ON orders;
DROP FUNCTION open_review_events();
DROP FUNCTION open_stock_alert_events();
DROP FUNCTION open_stock_doc_events();
DROP FUNCTION open_table_events();
DROP FUNCTION open_store_events();
DROP FUNCTION open_member_events();
DROP FUNCTION open_item_events();
DROP FUNCTION open_order_events();
DROP FUNCTION open_event(BIGINT, TEXT, TEXT, BIGINT, JSONB);
DROP FUNCTION open_listener(BIGINT);
DROP TABLE webhook_attempts;
DROP TABLE webhook_deliveries;
DROP TABLE webhook_endpoints;
DROP TABLE open_events;
