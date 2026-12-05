-- +goose Up
-- Asking the customer where, and learning it from the rider
-- (docs/MANUAL_ADDRESS_DESIGN.md §7, §10, §11; the second batch).

-- A link the store sends a customer, who puts the pin on their own phone
-- (§7). Only the token's hash is kept. What the customer answered (the
-- point, the place, the unit, a note for the rider) is sealed with the
-- month's chat key, as a location sent in the chat is. The link belongs to
-- the store and the number; placing the order hangs it on the order, and
-- the customer may still move the pin until the rider picks the food up.
CREATE TABLE place_requests (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE SET NULL,
    token_hash  BYTEA NOT NULL UNIQUE,
    phone       TEXT NOT NULL DEFAULT '',
    order_id    BIGINT REFERENCES orders(id) ON DELETE SET NULL,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    answers     INT NOT NULL DEFAULT 0,
    answered_at TIMESTAMPTZ,
    sealed      BYTEA
);
CREATE INDEX place_requests_branch ON place_requests (branch_id, created_at);
CREATE INDEX place_requests_order ON place_requests (order_id) WHERE order_id IS NOT NULL;

ALTER TABLE orders
    -- staff could not ask the customer: the rider calls before going in (§10)
    ADD COLUMN pin_unsure   BOOLEAN NOT NULL DEFAULT false,
    -- when the pin moved after the order was placed (the customer's link, the rider's drop)
    ADD COLUMN pin_moved_at TIMESTAMPTZ,
    -- the delivery area the customer's pin went into (NULL until it moved;
    -- '' outside all), and its fee: the order keeps its own fee (Q12), staff
    -- are told of the difference
    ADD COLUMN pin_zone     TEXT,
    ADD COLUMN pin_zone_fee BIGINT,
    -- where the rider's phone was when "delivered" was pressed (§11.1)
    ADD COLUMN drop_lat     DOUBLE PRECISION CHECK (drop_lat BETWEEN -90 AND 90),
    ADD COLUMN drop_lng     DOUBLE PRECISION CHECK (drop_lng BETWEEN -180 AND 180),
    ADD COLUMN drop_acc_m   INT,
    ADD CONSTRAINT orders_drop_pair CHECK ((drop_lat IS NULL) = (drop_lng IS NULL));

-- A number's address: when the customer or the rider confirmed where it is;
-- and where the rider last handed it over when that was off the pin (§11.2:
-- staff are told, nothing moves by itself).
ALTER TABLE store_member_addresses
    ADD COLUMN pin_confirmed_at TIMESTAMPTZ,
    ADD COLUMN drop_lat DOUBLE PRECISION CHECK (drop_lat BETWEEN -90 AND 90),
    ADD COLUMN drop_lng DOUBLE PRECISION CHECK (drop_lng BETWEEN -180 AND 180),
    ADD COLUMN drop_at  TIMESTAMPTZ;

-- The address book learns which places a customer or a rider confirmed
-- (they come first in the lists), and how often a rider handed food over
-- right at the pin (§11.3).
ALTER TABLE address_book
    ADD COLUMN confirmed    TEXT NOT NULL DEFAULT '' CHECK (confirmed IN ('', 'customer', 'rider')),
    ADD COLUMN confirmed_at TIMESTAMPTZ,
    ADD COLUMN drops        INT NOT NULL DEFAULT 0;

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
ALTER TABLE address_book DROP COLUMN drops, DROP COLUMN confirmed_at, DROP COLUMN confirmed;
ALTER TABLE store_member_addresses DROP COLUMN drop_at, DROP COLUMN drop_lng, DROP COLUMN drop_lat, DROP COLUMN pin_confirmed_at;
ALTER TABLE orders DROP CONSTRAINT orders_drop_pair, DROP COLUMN drop_acc_m, DROP COLUMN drop_lng, DROP COLUMN drop_lat,
    DROP COLUMN pin_zone_fee, DROP COLUMN pin_zone, DROP COLUMN pin_moved_at, DROP COLUMN pin_unsure;
DROP TABLE place_requests;
