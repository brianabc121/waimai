-- 服务第一批 (docs/SERVICE_DESIGN.md §12, docs/BOOKING_DESIGN.md,
-- docs/ORDER_KIND_DESIGN.md §12): services are items with a length, people
-- who do them on a timetable, rooms and beds they take, and a booking is a
-- service order (S-1532) from the moment it is made. Neither a person nor a
-- room can be booked twice at once: the database refuses it.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- ---- the store's rules (docs/BOOKING_DESIGN.md §7.3) ----
ALTER TABLE branches
    ADD COLUMN booking_settings JSONB NOT NULL DEFAULT '{}',
    -- K4: a service order takes the service charge only when the store says so
    ADD COLUMN service_fee_on_service BOOLEAN NOT NULL DEFAULT false;

-- ---- levels and the people who serve (§6) ----
CREATE TABLE staff_levels (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    name_en    TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 60),
    sort       INT NOT NULL DEFAULT 0,
    UNIQUE (id, branch_id)
);

CREATE TABLE service_staff (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    -- the staff account, when the person signs in (the work app's "my day");
    -- a person who does not sign in is only a name
    user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    photo      TEXT NOT NULL DEFAULT '' CHECK (length(photo) <= 500),
    level_id   BIGINT,
    bio        TEXT NOT NULL DEFAULT '' CHECK (length(bio) <= 300),
    tags       TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 8),
    gender     TEXT NOT NULL DEFAULT '' CHECK (gender IN ('', 'f', 'm')),
    online     BOOLEAN NOT NULL DEFAULT true,
    color      TEXT NOT NULL DEFAULT '' CHECK (color = '' OR color ~ '^#[0-9a-fA-F]{6}$'),
    sort       INT NOT NULL DEFAULT 0,
    active     BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, branch_id),
    FOREIGN KEY (level_id, branch_id) REFERENCES staff_levels(id, branch_id)
);
CREATE UNIQUE INDEX service_staff_user ON service_staff (branch_id, user_id) WHERE user_id IS NOT NULL;

-- the week's hours ([[600, 1200], [1260, 1320]] in minutes of the day) and
-- a day's own hours ([] = a day off), in the store's time zone
CREATE TABLE staff_hours (
    staff_id   BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    weekday    SMALLINT NOT NULL CHECK (weekday BETWEEN 0 AND 6),
    hours      JSONB NOT NULL DEFAULT '[]',
    PRIMARY KEY (staff_id, weekday)
);
CREATE TABLE staff_days (
    staff_id   BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    day        DATE NOT NULL,
    hours      JSONB NOT NULL DEFAULT '[]',
    note       TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 60),
    PRIMARY KEY (staff_id, day)
);

-- ---- rooms, beds and chairs (docs/SERVICE_DESIGN.md §5.3) ----
CREATE TABLE resource_kinds (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    name_en    TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 60),
    -- how many guests at once (a double room 2)
    capacity   SMALLINT NOT NULL DEFAULT 1 CHECK (capacity BETWEEN 1 AND 10),
    -- making it ready again after a guest (clean sheets)
    tidy_min   INT NOT NULL DEFAULT 10 CHECK (tidy_min BETWEEN 0 AND 240),
    -- G5: what a guest pays for it (房费), 0 for none
    fee        BIGINT NOT NULL DEFAULT 0 CHECK (fee BETWEEN 0 AND 100000000),
    sort       INT NOT NULL DEFAULT 0,
    archived   BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (id, branch_id)
);
CREATE TABLE resources (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind_id    BIGINT NOT NULL,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    -- G5: this one's own fee (the one with a bath), NULL = the kind's
    fee        BIGINT CHECK (fee BETWEEN 0 AND 100000000),
    online     BOOLEAN NOT NULL DEFAULT true,
    active     BOOLEAN NOT NULL DEFAULT true,
    color      TEXT NOT NULL DEFAULT '' CHECK (color = '' OR color ~ '^#[0-9a-fA-F]{6}$'),
    sort       INT NOT NULL DEFAULT 0,
    UNIQUE (id, branch_id),
    FOREIGN KEY (kind_id, branch_id) REFERENCES resource_kinds(id, branch_id)
);

-- ---- services are items (docs/BOOKING_DESIGN.md §5) ----
ALTER TABLE menu_items
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'goods' CHECK (kind IN ('goods', 'service', 'fee')),
    -- do, wait (the guest stays, the person may take someone else), do again
    ADD COLUMN dur_do INT NOT NULL DEFAULT 0 CHECK (dur_do BETWEEN 0 AND 720),
    ADD COLUMN dur_wait INT NOT NULL DEFAULT 0 CHECK (dur_wait BETWEEN 0 AND 720),
    ADD COLUMN dur_do2 INT NOT NULL DEFAULT 0 CHECK (dur_do2 BETWEEN 0 AND 720),
    -- the person's time to tidy up after, unseen by guests
    ADD COLUMN buffer_min INT NOT NULL DEFAULT 0 CHECK (buffer_min BETWEEN 0 AND 120),
    ADD COLUMN online_bookable BOOLEAN NOT NULL DEFAULT true,
    -- the price is a starting price ("₱1,200 起"), set at the desk
    ADD COLUMN price_from BOOLEAN NOT NULL DEFAULT false,
    -- how many people it takes: 0 only a room (a pool table), 2 four hands
    ADD COLUMN staff_need SMALLINT NOT NULL DEFAULT 1 CHECK (staff_need BETWEEN 0 AND 2),
    -- G2: the fee when the guest asks for someone (点钟费), NULL = the store's
    ADD COLUMN chosen_fee BIGINT CHECK (chosen_fee BETWEEN 0 AND 100000000),
    ADD CONSTRAINT menu_items_service_length CHECK (kind <> 'service' OR dur_do > 0),
    ADD CONSTRAINT menu_items_wait_between CHECK (dur_wait = 0 OR dur_do2 > 0);

-- BK2: a service's price for a level; a level without one is the base price
CREATE TABLE item_level_prices (
    item_id    BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    level_id   BIGINT NOT NULL REFERENCES staff_levels(id) ON DELETE CASCADE,
    price      BIGINT NOT NULL CHECK (price BETWEEN 0 AND 100000000),
    PRIMARY KEY (item_id, level_id)
);
-- who can do a service (none = everyone)
CREATE TABLE item_staff (
    item_id    BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    staff_id   BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, staff_id)
);
-- the kinds of room a service can use, the first (sort 0) taken when the
-- guest does not pick; none = it takes no room
CREATE TABLE menu_item_resource_kinds (
    item_id    BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    kind_id    BIGINT NOT NULL REFERENCES resource_kinds(id) ON DELETE CASCADE,
    sort       INT NOT NULL DEFAULT 0,
    PRIMARY KEY (item_id, kind_id)
);

-- ---- service orders (docs/ORDER_KIND_DESIGN.md §5, §12.1) ----
ALTER TABLE orders DROP CONSTRAINT orders_service_type_check,
    ADD CONSTRAINT orders_service_type_check CHECK (service_type IN ('delivery', 'pickup', 'dine_in', 'visit'));
ALTER TABLE orders DROP CONSTRAINT orders_order_type_check,
    ADD CONSTRAINT orders_order_type_check CHECK (order_type IN ('dine_in', 'staff', 'platform', 'mall', 'web', 'walk_in'));
ALTER TABLE orders
    ADD COLUMN service_status TEXT CHECK (service_status IN
        ('pending', 'booked', 'arrived', 'in_service', 'to_pay', 'done', 'cancelled', 'no_show')),
    ADD COLUMN starts_at     TIMESTAMPTZ,
    ADD COLUMN ends_at       TIMESTAMPTZ,
    ADD COLUMN guests        SMALLINT NOT NULL DEFAULT 1 CHECK (guests BETWEEN 1 AND 9),
    ADD COLUMN checked_in_at TIMESTAMPTZ,
    ADD COLUMN no_show_at    TIMESTAMPTZ,
    ADD COLUMN cancel_by     TEXT NOT NULL DEFAULT '' CHECK (cancel_by IN ('', 'customer', 'store')),
    ADD COLUMN cancel_reason TEXT NOT NULL DEFAULT '' CHECK (length(cancel_reason) <= 200),
    -- a service order is one in every way: delivered at the store, booked
    -- from somewhere a goods order is not (walk-in), with its own status; the
    -- goods order's packing and delivery stay at rest. A cancelled or missed
    -- booking is a cancelled order, so every list of sales leaves it out
    -- (K7, docs/ORDER_KIND_DESIGN.md §11.2)
    ADD CONSTRAINT orders_service_shape CHECK (
        (kind = 'service') = (service_type = 'visit')
        AND (kind = 'service') = (service_status IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL)
        AND (kind = 'service' OR order_type <> 'walk_in')
        AND (kind = 'goods' OR (order_type IN ('mall', 'web', 'staff', 'walk_in')
            AND acceptance_status = CASE WHEN service_status IN ('cancelled', 'no_show') THEN 'cancelled' ELSE 'accepted' END
            AND packing_status = 'none' AND fulfillment_status = 'none'))
    );
CREATE INDEX orders_service_day ON orders (branch_id, starts_at) WHERE kind = 'service';
CREATE INDEX orders_service_customer ON orders (customer_id, starts_at) WHERE kind = 'service' AND customer_id IS NOT NULL;

ALTER TABLE order_items
    ADD COLUMN line_kind        TEXT NOT NULL DEFAULT 'goods' CHECK (line_kind IN ('goods', 'service', 'fee')),
    ADD COLUMN staff_id         BIGINT REFERENCES service_staff(id),
    -- the guest asked for this person (点钟 / 指定)
    ADD COLUMN staff_chosen     BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN level_id         BIGINT REFERENCES staff_levels(id) ON DELETE SET NULL,
    ADD COLUMN guest_no         SMALLINT NOT NULL DEFAULT 1 CHECK (guest_no BETWEEN 1 AND 9),
    ADD COLUMN guest_name       TEXT NOT NULL DEFAULT '' CHECK (length(guest_name) <= 30),
    ADD COLUMN resource_id      BIGINT REFERENCES resources(id),
    ADD COLUMN resource_kind_id BIGINT REFERENCES resource_kinds(id),
    ADD COLUMN starts_at        TIMESTAMPTZ,
    ADD COLUMN wait_from        TIMESTAMPTZ,
    ADD COLUMN wait_to          TIMESTAMPTZ,
    ADD COLUMN ends_at          TIMESTAMPTZ,
    ADD COLUMN tidy_to          TIMESTAMPTZ,
    ADD COLUMN svc_status       TEXT CHECK (svc_status IN ('waiting', 'in_service', 'done')),
    ADD COLUMN started_at       TIMESTAMPTZ,
    ADD COLUMN finished_at      TIMESTAMPTZ,
    -- K5: what one of it cost when booked (the quote), for lines booked ahead
    ADD COLUMN booked_unit      BIGINT,
    -- a goods line sold in a service order: who sold it (commission, batch 3)
    ADD COLUMN sold_by          BIGINT REFERENCES users(id),
    -- G3: an extension (加钟) of this line
    ADD COLUMN extends_id       BIGINT REFERENCES order_items(id),
    ADD CONSTRAINT order_items_service_line CHECK (
        (line_kind = 'service') = (svc_status IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL));

-- K1: a goods order holds goods lines only
-- +goose StatementBegin
CREATE FUNCTION order_items_kind_fits() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.line_kind <> 'goods' AND (SELECT kind FROM orders WHERE id = NEW.order_id) <> 'service' THEN
        RAISE EXCEPTION 'a goods order holds goods only (order %)', NEW.order_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER order_items_kind_fits BEFORE INSERT OR UPDATE OF line_kind ON order_items
    FOR EACH ROW EXECUTE FUNCTION order_items_kind_fits();

-- §7.5: a guest who missed bookings books online only for the store to
-- confirm, until the store trusts them again (from the member page)
CREATE TABLE booking_trust (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    phone      TEXT NOT NULL,
    trusted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    trusted_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    PRIMARY KEY (branch_id, phone)
);

-- Who and what is busy when. A line takes its person for the doing and the
-- tidying (not the waiting) and its room for the whole stay and the room's
-- tidying; a lock takes a person or a room off the books. Two of them never
-- overlap for one person or one room, unless staff forced it.
CREATE TABLE service_busy (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    order_item_id BIGINT REFERENCES order_items(id) ON DELETE CASCADE,
    staff_id      BIGINT REFERENCES service_staff(id) ON DELETE CASCADE,
    resource_id   BIGINT REFERENCES resources(id) ON DELETE CASCADE,
    during        TSTZRANGE NOT NULL CHECK (NOT isempty(during) AND lower(during) IS NOT NULL AND upper(during) IS NOT NULL),
    kind          TEXT NOT NULL CHECK (kind IN ('do', 'tidy', 'stay', 'lock')),
    forced        BOOLEAN NOT NULL DEFAULT false,
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 60),
    created_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((staff_id IS NULL) <> (resource_id IS NULL)),
    CHECK ((kind = 'lock') = (order_item_id IS NULL)),
    CONSTRAINT service_busy_staff EXCLUDE USING gist (staff_id WITH =, during WITH &&) WHERE (staff_id IS NOT NULL AND NOT forced),
    CONSTRAINT service_busy_resource EXCLUDE USING gist (resource_id WITH =, during WITH &&) WHERE (resource_id IS NOT NULL AND NOT forced)
);
CREATE INDEX service_busy_branch ON service_busy USING gist (branch_id, during);
CREATE INDEX service_busy_line ON service_busy (order_item_id) WHERE order_item_id IS NOT NULL;

-- A service order is in a shift's sales when it is paid, not when it was
-- booked a month before (K7: a cancelled booking was never a sale).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION orders_work_shift() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind = 'service' THEN
        IF NEW.service_status = 'done' THEN
            SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
                FROM work_shift_at(NEW.branch_id, COALESCE(NEW.paid_at, now())) s;
        ELSE
            NEW.shift_day := NULL;
            NEW.shift_def_id := NULL;
        END IF;
        RETURN NEW;
    END IF;
    SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
        FROM work_shift_at(NEW.branch_id, COALESCE(NEW.created_at, now())) s;
    RETURN NEW;
END $$;
-- +goose StatementEnd
DROP TRIGGER orders_work_shift ON orders;
CREATE TRIGGER orders_work_shift BEFORE INSERT OR UPDATE OF created_at, service_status ON orders
    FOR EACH ROW EXECUTE FUNCTION orders_work_shift();

-- +goose Down
-- Service orders are in the books (their batches, payments, the wallet's
-- journal, which is only added to), and the narrower checks below would
-- refuse them: once there are any, this cannot be undone, as 00239 and
-- 00241 say (review 5b80f72 M2-7, M3-7).
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM orders WHERE kind = 'service' OR order_type = 'walk_in' OR service_type = 'visit') THEN
        RAISE EXCEPTION '00167 cannot be undone: there are service orders; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER orders_work_shift ON orders;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION orders_work_shift() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
        FROM work_shift_at(NEW.branch_id, COALESCE(NEW.created_at, now())) s;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_work_shift BEFORE INSERT OR UPDATE OF created_at ON orders
    FOR EACH ROW EXECUTE FUNCTION orders_work_shift();
DROP TABLE service_busy;
DROP TABLE booking_trust;
DROP TRIGGER order_items_kind_fits ON order_items;
DROP FUNCTION order_items_kind_fits();
DELETE FROM order_items WHERE line_kind <> 'goods';
ALTER TABLE order_items DROP CONSTRAINT order_items_service_line,
    DROP COLUMN extends_id, DROP COLUMN sold_by, DROP COLUMN booked_unit, DROP COLUMN finished_at, DROP COLUMN started_at,
    DROP COLUMN svc_status, DROP COLUMN tidy_to, DROP COLUMN ends_at, DROP COLUMN wait_to, DROP COLUMN wait_from,
    DROP COLUMN starts_at, DROP COLUMN resource_kind_id, DROP COLUMN resource_id, DROP COLUMN guest_name,
    DROP COLUMN guest_no, DROP COLUMN level_id, DROP COLUMN staff_chosen, DROP COLUMN staff_id, DROP COLUMN line_kind;
DROP INDEX orders_service_customer;
DROP INDEX orders_service_day;
ALTER TABLE orders DROP CONSTRAINT orders_service_shape,
    DROP COLUMN cancel_reason, DROP COLUMN cancel_by, DROP COLUMN no_show_at, DROP COLUMN checked_in_at,
    DROP COLUMN guests, DROP COLUMN ends_at, DROP COLUMN starts_at, DROP COLUMN service_status;
ALTER TABLE orders DROP CONSTRAINT orders_order_type_check,
    ADD CONSTRAINT orders_order_type_check CHECK (order_type IN ('dine_in', 'staff', 'platform', 'mall', 'web'));
ALTER TABLE orders DROP CONSTRAINT orders_service_type_check,
    ADD CONSTRAINT orders_service_type_check CHECK (service_type IN ('delivery', 'pickup', 'dine_in'));
DROP TABLE menu_item_resource_kinds;
DROP TABLE item_staff;
DROP TABLE item_level_prices;
ALTER TABLE menu_items DROP CONSTRAINT menu_items_wait_between, DROP CONSTRAINT menu_items_service_length,
    DROP COLUMN chosen_fee, DROP COLUMN staff_need, DROP COLUMN price_from, DROP COLUMN online_bookable,
    DROP COLUMN buffer_min, DROP COLUMN dur_do2, DROP COLUMN dur_wait, DROP COLUMN dur_do, DROP COLUMN kind;
DROP TABLE resources;
DROP TABLE resource_kinds;
DROP TABLE staff_days;
DROP TABLE staff_hours;
DROP TABLE service_staff;
DROP TABLE staff_levels;
ALTER TABLE branches DROP COLUMN service_fee_on_service, DROP COLUMN booking_settings;
