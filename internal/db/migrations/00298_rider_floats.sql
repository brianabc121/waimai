-- +goose Up
-- The riders' change float, batch 3 of docs/CASH_CHANGE_DESIGN.md (§5.4,
-- §14.5; Q14–Q16; rules LQ8–LQ10).
--
-- A float is the drawer's cash lent to a rider to give change with: out of
-- the drawer the moment it is given, back in the moment it comes back (LQ8,
-- like the staff's cash, P7). It is not takings: no order, bill or monthly
-- statement reads it. One row a float given; it is out until the desk
-- writes down what came back: all of it (returned) or less (short). The gap
-- of a short float stays in the rider's name until it is handed in after
-- all (paid, into the drawer then) or the owner lets it go (waived, no cash
-- moves); whether the rider makes it good is the owner's to settle (Q16).
CREATE TABLE rider_floats (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    rider_id    BIGINT NOT NULL REFERENCES users(id),
    currency    TEXT NOT NULL,
    amount      BIGINT NOT NULL CHECK (amount > 0),
    given_by    BIGINT,
    given_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    status      TEXT NOT NULL DEFAULT 'out' CHECK (status IN ('out', 'returned', 'short')),
    returned    BIGINT NOT NULL DEFAULT 0 CHECK (returned >= 0),
    returned_by BIGINT,
    returned_at TIMESTAMPTZ,
    settle      TEXT NOT NULL DEFAULT '' CHECK (settle IN ('', 'paid', 'waived')),
    settle_note TEXT NOT NULL DEFAULT '' CHECK (length(settle_note) <= 200),
    settled_by  BIGINT,
    settled_at  TIMESTAMPTZ,
    CHECK ((status = 'out') = (returned_at IS NULL)),
    CHECK (status <> 'out' OR returned = 0),
    CHECK (status <> 'returned' OR returned = amount),
    CHECK (status <> 'short' OR returned < amount),
    CHECK ((settle = '') = (settled_at IS NULL)),
    CHECK (settle = '' OR status = 'short'),
    CHECK (settle <> 'waived' OR length(settle_note) > 0)
);
CREATE INDEX rider_floats_open ON rider_floats (branch_id, rider_id, id)
    WHERE status = 'out' OR (status = 'short' AND settle = '');
CREATE INDEX rider_floats_given ON rider_floats (branch_id, given_at);
CREATE INDEX rider_floats_back ON rider_floats (branch_id, returned_at) WHERE returned_at IS NOT NULL;
CREATE INDEX rider_floats_settled ON rider_floats (branch_id, settled_at) WHERE settle = 'paid';

-- The store's settings (配送调度 → 骑手零钱): how much a rider is given
-- (NULL: the country's suggestion, once the platform checked its cash table;
-- 0: the store gives no float), how to make it up (a hint for whoever counts
-- it: [{"v": note or coin in cents, "n": how many}], the system keeps only
-- the amount) and when it comes back: at the end of the shift (default) or
-- after every trip (Q14).
ALTER TABLE branches
    ADD COLUMN rider_float_default BIGINT CHECK (rider_float_default >= 0),
    ADD COLUMN rider_float_mix JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(rider_float_mix) = 'array'),
    ADD COLUMN rider_float_return TEXT NOT NULL DEFAULT 'shift' CHECK (rider_float_return IN ('shift', 'trip'));

-- +goose Down
ALTER TABLE branches DROP COLUMN rider_float_return, DROP COLUMN rider_float_mix, DROP COLUMN rider_float_default;
DROP TABLE rider_floats;
