-- +goose Up
-- The platform-wide order number (docs/ORDER_NO_DESIGN.md §4; Q1–Q5): every
-- order gets one the moment it is made, 20 digits that never change:
--
--   20261215 123541  48291  2
--   └ the store's local time ┘ └random┘ └Damm check digit
--
-- It is unique over the platform and says nothing about how many orders there
-- are (the tail is random, not a running number). It is text everywhere: 20
-- digits do not fit a BIGINT, a JavaScript number or an Excel cell.

-- The Damm check digit of a string of digits (§4.3): it catches every single
-- wrong digit and every swap of two neighbours. The same table is in
-- internal/orderno and web/src/orderNo.ts.
-- +goose StatementBegin
CREATE FUNCTION order_no_check(digits TEXT) RETURNS INT LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE
    t CONSTANT INT[] := ARRAY[
        0,3,1,7,5,9,8,6,4,2,  7,0,9,2,1,5,4,8,6,3,  4,2,0,6,8,7,1,3,5,9,  1,7,5,0,9,8,3,4,2,6,
        6,1,2,3,0,4,5,9,7,8,  3,6,7,4,2,0,9,5,8,1,  5,8,6,9,7,2,0,1,3,4,  8,9,4,5,3,6,2,0,1,7,
        9,4,3,8,6,1,7,2,0,5,  2,5,8,1,4,3,6,7,9,0];
    i INT := 0;
BEGIN
    FOR k IN 1..length(digits) LOOP
        i := t[i * 10 + (ascii(substr(digits, k, 1)) - 48) + 1];
    END LOOP;
    RETURN i;
END $$;
-- +goose StatementEnd

-- Every number ever given out, so two orders made at the same moment can
-- never take the same one: claiming waits for a claim of the same number not
-- yet committed, and a number is never given out again, even after its order
-- is gone.
CREATE TABLE order_no_claims (
    no TEXT PRIMARY KEY
);

-- A new number for an order made at p_at in a store in the zone p_tz: the
-- local time to the second, 5 digits from the strong random of
-- gen_random_uuid() and the check digit; a number taken already is drawn
-- again.
-- +goose StatementBegin
CREATE FUNCTION new_order_no(p_at TIMESTAMPTZ, p_tz TEXT) RETURNS TEXT LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    head TEXT := to_char(p_at AT TIME ZONE p_tz, 'YYYYMMDDHH24MISS');
    cand TEXT;
BEGIN
    FOR n IN 1..100 LOOP
        cand := head || lpad(((('x' || substr(replace(gen_random_uuid()::text, '-', ''), 1, 8))::bit(32)::bigint) % 100000)::text, 5, '0');
        cand := cand || order_no_check(cand)::text;
        INSERT INTO order_no_claims (no) VALUES (cand) ON CONFLICT DO NOTHING;
        IF FOUND THEN
            RETURN cand;
        END IF;
    END LOOP;
    RAISE EXCEPTION 'no free order number at %', head;
END $$;
-- +goose StatementEnd

ALTER TABLE orders ADD COLUMN order_no TEXT;

-- The orders there are (demo data, test databases) get theirs from when they
-- were made. Nothing else about them changes, so their triggers (updated_at,
-- events to webhooks and platforms) stay quiet.
ALTER TABLE orders DISABLE TRIGGER USER;
UPDATE orders o SET order_no = new_order_no(o.created_at, b.timezone) FROM branches b WHERE b.id = o.branch_id;
ALTER TABLE orders ENABLE TRIGGER USER;

ALTER TABLE orders ALTER COLUMN order_no SET NOT NULL,
    ADD CONSTRAINT orders_order_no_shape CHECK (order_no ~ '^[0-9]{20}$' AND order_no_check(order_no) = 0);
CREATE UNIQUE INDEX orders_order_no ON orders (order_no);

-- Every way an order is made (customers, staff, tables, platforms, the open
-- API, service and parcel orders, demo data, tests) gets its number here,
-- from created_at in the store's time zone; once given it never changes.
-- +goose StatementBegin
CREATE FUNCTION orders_order_no() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.order_no IS NULL OR NEW.order_no = '' THEN
            NEW.order_no := new_order_no(NEW.created_at, (SELECT b.timezone FROM branches b WHERE b.id = NEW.branch_id));
        END IF;
    ELSIF NEW.order_no IS DISTINCT FROM OLD.order_no THEN
        RAISE EXCEPTION 'an order number never changes (order %)', OLD.id;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_order_no BEFORE INSERT OR UPDATE OF order_no ON orders
    FOR EACH ROW EXECUTE FUNCTION orders_order_no();

-- +goose Down
DROP TRIGGER orders_order_no ON orders;
DROP FUNCTION orders_order_no();
DROP INDEX orders_order_no;
ALTER TABLE orders DROP CONSTRAINT orders_order_no_shape, DROP COLUMN order_no;
DROP FUNCTION new_order_no(TIMESTAMPTZ, TEXT);
DROP TABLE order_no_claims;
DROP FUNCTION order_no_check(TEXT);
