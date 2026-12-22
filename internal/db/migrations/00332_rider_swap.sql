-- +goose Up
-- 配送途中换骑手, batch 1 of docs/RIDER_SWAP_DESIGN.md (§7, rules JJ1–JJ5):
-- a rider whose vehicle broke down or who had an accident on the way says so
-- once for all the orders they carry; the store sends another rider to take
-- the bags over on the road (meet) or has them brought back to the store
-- (back, the failed delivery of docs/DELIVERY_FAIL_DESIGN.md). The orders'
-- money does not change (JJ1); the change of an order goes with its bag
-- (JJ3).

-- One breakdown of a rider. status: open (nobody sent yet), arranged (some
-- of the orders have a rider coming), done (none of them left with the
-- rider), fixed (the rider went on themselves). cleared_at: the rider is
-- back in the queue (they said it is fixed, came back to the store or went
-- off duty); till then they are not given new orders (Q8).
CREATE TABLE rider_troubles (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    rider_id    BIGINT NOT NULL REFERENCES users(id),
    kind        TEXT NOT NULL CHECK (kind IN ('vehicle', 'accident', 'other')),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    food        TEXT NOT NULL DEFAULT 'ok' CHECK (food IN ('ok', 'damaged', 'unknown')),
    lat         DOUBLE PRECISION,
    lng         DOUBLE PRECISION,
    -- how old the phone's position was when it was taken, and how far off
    located_at  TIMESTAMPTZ,
    accuracy    REAL,
    place_note  TEXT NOT NULL DEFAULT '' CHECK (length(place_note) <= 200),
    photo       TEXT NOT NULL DEFAULT '' CHECK (length(photo) <= 300),
    -- the rider themselves, or the staff who heard it on the phone
    reported_by BIGINT REFERENCES users(id),
    by_staff    BOOLEAN NOT NULL DEFAULT false,
    reported_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'arranged', 'done', 'fixed')),
    arranged_at TIMESTAMPTZ,
    ended_at    TIMESTAMPTZ,
    cleared_at  TIMESTAMPTZ,
    CHECK (kind <> 'other' OR length(note) > 0),
    CHECK ((lat IS NULL) = (lng IS NULL)),
    CHECK (lat IS NOT NULL OR length(place_note) > 0),
    CHECK ((status IN ('done', 'fixed')) = (ended_at IS NOT NULL)),
    CHECK (cleared_at IS NULL OR status IN ('done', 'fixed'))
);
-- a rider has at most one breakdown not dealt with
CREATE UNIQUE INDEX rider_troubles_open ON rider_troubles (rider_id) WHERE cleared_at IS NULL;
CREATE INDEX rider_troubles_branch ON rider_troubles (branch_id, reported_at);

-- One order's change of rider on the road. mode: meet (another rider takes
-- the bag at the meeting point), back (the rider brings it back to the
-- store: a failed delivery, fail_code vehicle, JJ5), remake (batch 2).
-- status: going (the new rider is on the way), done (taken over, or
-- brought back), cancelled (the rider went on, or the store took it back),
-- missed (the new rider did not get the bag). float_with: the order's
-- change goes with the bag (JJ3). lost_at: the new rider cannot find the
-- rider (the store is told).
CREATE TABLE rider_swaps (
    id            BIGSERIAL PRIMARY KEY,
    trouble_id    BIGINT NOT NULL REFERENCES rider_troubles(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    order_id      BIGINT NOT NULL REFERENCES orders(id),
    from_rider_id BIGINT NOT NULL REFERENCES users(id),
    to_rider_id   BIGINT REFERENCES users(id),
    mode          TEXT NOT NULL CHECK (mode IN ('meet', 'back', 'remake')),
    status        TEXT NOT NULL CHECK (status IN ('going', 'done', 'cancelled', 'missed')),
    meet_lat      DOUBLE PRECISION,
    meet_lng      DOUBLE PRECISION,
    meet_note     TEXT NOT NULL DEFAULT '' CHECK (length(meet_note) <= 200),
    -- when the new rider should be at the meeting point and at the door,
    -- and how much later than promised that is (0 not later)
    eta_meet      TIMESTAMPTZ,
    eta_drop      TIMESTAMPTZ,
    late_minutes  INT NOT NULL DEFAULT 0 CHECK (late_minutes >= 0),
    float_with    BOOLEAN NOT NULL DEFAULT false,
    -- the new rider set off from the store (given change there, JJ3)
    from_store    BOOLEAN NOT NULL DEFAULT false,
    told_customer BOOLEAN NOT NULL DEFAULT false,
    arranged_by   BIGINT REFERENCES users(id),
    arranged_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    taken_at      TIMESTAMPTZ,
    taken_by      BIGINT REFERENCES users(id),
    -- how far from the meeting point the new rider was when they took it
    taken_m       INT,
    ended_at      TIMESTAMPTZ,
    end_note      TEXT NOT NULL DEFAULT '' CHECK (length(end_note) <= 200),
    lost_at       TIMESTAMPTZ,
    CHECK ((mode = 'meet') = (to_rider_id IS NOT NULL)),
    CHECK (mode = 'meet' OR status = 'done'),
    CHECK (to_rider_id IS NULL OR to_rider_id <> from_rider_id),
    CHECK ((meet_lat IS NULL) = (meet_lng IS NULL)),
    CHECK ((status = 'going') = (ended_at IS NULL)),
    CHECK ((taken_at IS NOT NULL) = (mode = 'meet' AND status = 'done'))
);
-- an order is on its way to one new rider at a time
CREATE UNIQUE INDEX rider_swaps_going ON rider_swaps (order_id) WHERE status = 'going';
CREATE INDEX rider_swaps_order ON rider_swaps (order_id, id);
CREATE INDEX rider_swaps_trouble ON rider_swaps (trouble_id);
CREATE INDEX rider_swaps_to ON rider_swaps (to_rider_id) WHERE status = 'going';

-- the moment the new rider took the bag over (the task's rider changed)
ALTER TABLE delivery_tasks ADD COLUMN taken_over_at TIMESTAMPTZ;

-- a trip's order handed over to another rider on the road; the new rider's
-- trip row says which swap it came from (§4.8)
ALTER TABLE rider_trip_orders DROP CONSTRAINT IF EXISTS rider_trip_orders_outcome_check;
ALTER TABLE rider_trip_orders ADD CONSTRAINT rider_trip_orders_outcome_check
    CHECK (outcome IN ('', 'delivered', 'failed', 'removed', 'handed'));
ALTER TABLE rider_trip_orders ADD COLUMN from_swap_id BIGINT REFERENCES rider_swaps(id);

-- the change that went with its bag to another rider (JJ3): whose it was and when
ALTER TABLE rider_floats ADD COLUMN moved_from BIGINT REFERENCES users(id),
    ADD COLUMN moved_at TIMESTAMPTZ,
    ADD CHECK ((moved_from IS NULL) = (moved_at IS NULL));

-- the store is reminded of a breakdown nobody was sent to every so many minutes (Q9)
ALTER TABLE branches ADD COLUMN swap_remind_minutes INT NOT NULL DEFAULT 5
    CHECK (swap_remind_minutes BETWEEN 3 AND 30);

-- +goose Down
ALTER TABLE branches DROP COLUMN swap_remind_minutes;
ALTER TABLE rider_floats DROP COLUMN moved_at, DROP COLUMN moved_from;
ALTER TABLE rider_trip_orders DROP COLUMN from_swap_id;
DELETE FROM rider_trip_orders WHERE outcome = 'handed';
ALTER TABLE rider_trip_orders DROP CONSTRAINT IF EXISTS rider_trip_orders_outcome_check;
ALTER TABLE rider_trip_orders ADD CONSTRAINT rider_trip_orders_outcome_check
    CHECK (outcome IN ('', 'delivered', 'failed', 'removed'));
ALTER TABLE delivery_tasks DROP COLUMN taken_over_at;
DROP TABLE rider_swaps;
DROP TABLE rider_troubles;
