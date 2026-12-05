-- +goose Up
-- Adding a delivery address starts on the map (docs/ADDRESS_PICK_DESIGN.md
-- section 10): the places listed around the pin come from the address book
-- first, Google only where the book has too few. For that the book also
-- learns the places customers had food delivered to, and says which of them
-- may be offered to other customers.

-- customer: a customer's order was delivered there (rememberDelivered)
ALTER TABLE address_book DROP CONSTRAINT IF EXISTS address_book_source_check;
ALTER TABLE address_book ADD CONSTRAINT address_book_source_check
    CHECK (source IN ('staff', 'admin', 'import', 'customer'));

ALTER TABLE address_book
    -- how many different customers had an order delivered here: a spot with
    -- no Google place id (most likely one family's house) is offered to
    -- others only once two have (section 10.3)
    ADD COLUMN customers INT NOT NULL DEFAULT 0,
    -- when somebody last chose it (from Google's suggestions, or by the pin
    -- Google named): what Google gave is offered for 30 days after that and
    -- not longer (Q15). NULL for what the platform wrote itself.
    ADD COLUMN google_at TIMESTAMPTZ,
    -- three customers said it is wrong: not offered until the platform looked (section 10.4)
    ADD COLUMN held      BOOLEAN NOT NULL DEFAULT false,
    -- the position as a point (x lng, y lat), so the nearest are found with
    -- PostgreSQL's own GiST index and <-> (no PostGIS)
    ADD COLUMN pt        point GENERATED ALWAYS AS (point(lng, lat)) STORED;
CREATE INDEX address_book_pt ON address_book USING gist (pt);
UPDATE address_book SET google_at = last_used_at WHERE source <> 'admin';

-- Which customers had an order delivered to an entry: only to count them.
-- No page shows it; it goes when the customer closes the account.
CREATE TABLE address_book_customers (
    book_id     BIGINT NOT NULL REFERENCES address_book(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (book_id, customer_id)
);
CREATE INDEX address_book_customers_customer ON address_book_customers (customer_id);

-- "Is this place wrong? Tell us": a customer's report, for the platform to check.
CREATE TABLE address_book_reports (
    id          BIGSERIAL PRIMARY KEY,
    book_id     BIGINT NOT NULL REFERENCES address_book(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- name: the name is wrong; place: it is somewhere else; gone: there is no such place
    reason      TEXT NOT NULL CHECK (reason IN ('name', 'place', 'gone', 'other')),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    -- where the customer says it really is (reason place)
    lat         DOUBLE PRECISION CHECK (lat BETWEEN -90 AND 90),
    lng         DOUBLE PRECISION CHECK (lng BETWEEN -180 AND 180),
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at     TIMESTAMPTZ,
    done_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    CHECK ((lat IS NULL) = (lng IS NULL))
);
-- one open report per customer and place
CREATE UNIQUE INDEX address_book_reports_open ON address_book_reports (book_id, customer_id) WHERE status = 'open';
CREATE INDEX address_book_reports_customer ON address_book_reports (customer_id, created_at);

-- A saved address remembers Google's id of the place picked, so an order to
-- it carries the id and the book can tell one place from another.
ALTER TABLE customer_addresses ADD COLUMN place_id TEXT NOT NULL DEFAULT '' CHECK (length(place_id) <= 300);

-- +goose Down
ALTER TABLE customer_addresses DROP COLUMN place_id;
DROP TABLE address_book_reports;
DROP TABLE address_book_customers;
DROP INDEX address_book_pt;
ALTER TABLE address_book DROP COLUMN pt, DROP COLUMN held, DROP COLUMN google_at, DROP COLUMN customers;
DELETE FROM address_book WHERE source = 'customer';
ALTER TABLE address_book DROP CONSTRAINT address_book_source_check;
ALTER TABLE address_book ADD CONSTRAINT address_book_source_check CHECK (source IN ('staff', 'admin', 'import'));
