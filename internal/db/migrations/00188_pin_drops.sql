-- +goose Up
-- Where the rider handed the order over (docs/MANUAL_ADDRESS_DESIGN.md §11;
-- the second batch). The customer is not asked in the system: staff find
-- the place themselves and check it with the customer in WeChat (§7, brian
-- 2026-12-06). A rider's drop far from the pin is kept for staff and the
-- platform to see; nothing moves by itself.

-- No location link: a pin the customer confirmed on one is gone, so the
-- surest pins are the rider's and those the customer sent.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pin_rank(s TEXT) RETURNS INT LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE s WHEN 'rider' THEN 4 WHEN 'paste' THEN 3 WHEN 'chat' THEN 3
        WHEN 'mine' THEN 2 WHEN 'book' THEN 2 WHEN 'store' THEN 2 WHEN 'google' THEN 1 WHEN 'staff' THEN 1 ELSE 0 END
$$;
-- +goose StatementEnd

ALTER TABLE orders
    -- where the rider's phone was when "delivered" was pressed (§11.1)
    ADD COLUMN drop_lat     DOUBLE PRECISION CHECK (drop_lat BETWEEN -90 AND 90),
    ADD COLUMN drop_lng     DOUBLE PRECISION CHECK (drop_lng BETWEEN -180 AND 180),
    ADD COLUMN drop_acc_m   INT,
    ADD CONSTRAINT orders_drop_pair CHECK ((drop_lat IS NULL) = (drop_lng IS NULL));

-- A number's address: where the rider last handed it over when that was
-- off the pin (§11.2: staff are told, nothing moves by itself).
ALTER TABLE store_member_addresses
    ADD COLUMN drop_lat DOUBLE PRECISION CHECK (drop_lat BETWEEN -90 AND 90),
    ADD COLUMN drop_lng DOUBLE PRECISION CHECK (drop_lng BETWEEN -180 AND 180),
    ADD COLUMN drop_at  TIMESTAMPTZ;

-- The address book counts how often a rider handed food over right at the pin (§11.3).
ALTER TABLE address_book ADD COLUMN drops INT NOT NULL DEFAULT 0;

-- A rider delivered far from the pin: the platform's "待核对" list gets it,
-- from the order (reason drop, where the rider was).
ALTER TABLE address_book_reports
    ALTER COLUMN customer_id DROP NOT NULL,
    ADD COLUMN rider_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN order_id BIGINT REFERENCES orders(id) ON DELETE SET NULL,
    DROP CONSTRAINT address_book_reports_reason_check,
    ADD CONSTRAINT address_book_reports_reason_check CHECK (reason IN ('name', 'place', 'gone', 'other', 'drop'));
CREATE UNIQUE INDEX address_book_reports_order ON address_book_reports (book_id, order_id) WHERE order_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS address_book_reports_order;
DELETE FROM address_book_reports WHERE customer_id IS NULL;
ALTER TABLE address_book_reports
    DROP CONSTRAINT address_book_reports_reason_check,
    ADD CONSTRAINT address_book_reports_reason_check CHECK (reason IN ('name', 'place', 'gone', 'other')),
    DROP COLUMN order_id, DROP COLUMN rider_id,
    ALTER COLUMN customer_id SET NOT NULL;
ALTER TABLE address_book DROP COLUMN drops;
ALTER TABLE store_member_addresses DROP COLUMN drop_at, DROP COLUMN drop_lng, DROP COLUMN drop_lat;
ALTER TABLE orders DROP CONSTRAINT orders_drop_pair, DROP COLUMN drop_acc_m, DROP COLUMN drop_lng, DROP COLUMN drop_lat;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pin_rank(s TEXT) RETURNS INT LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE s WHEN 'link' THEN 4 WHEN 'rider' THEN 4 WHEN 'paste' THEN 3 WHEN 'chat' THEN 3
        WHEN 'mine' THEN 2 WHEN 'book' THEN 2 WHEN 'store' THEN 2 WHEN 'google' THEN 1 WHEN 'staff' THEN 1 ELSE 0 END
$$;
-- +goose StatementEnd
