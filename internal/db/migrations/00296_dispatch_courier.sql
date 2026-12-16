-- +goose Up
-- The dispatch desk, second batch, second half (docs/DISPATCH_DESIGN.md §13,
-- §20): orders handed to an outside courier when the store's riders are not
-- enough, and how busy the store is.

-- An order sent with a courier app (Lalamove, GrabExpress…): booked in that
-- app by the staff, written down here. Only an order paid in full goes
-- (PS5): the courier takes no money for the store. What the courier charged
-- is kept for reference: it is no part of the order, the takings, the
-- bills or the drawer (PS5); the reconciliation lists it apart. One order
-- has one courier at a time; a cancelled one keeps its fee as typed.
CREATE TABLE courier_jobs (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    order_id    BIGINT NOT NULL REFERENCES orders(id),
    service     TEXT NOT NULL CHECK (length(service) BETWEEN 1 AND 40),
    ref         TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 60),
    track_url   TEXT NOT NULL DEFAULT '' CHECK (length(track_url) <= 500),
    fee         BIGINT NOT NULL CHECK (fee >= 0),
    currency    TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'done', 'cancelled')),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    created_by  BIGINT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_by    BIGINT,
    ended_at    TIMESTAMPTZ,
    CHECK ((status = 'active') = (ended_at IS NULL))
);
CREATE UNIQUE INDEX courier_jobs_one_active ON courier_jobs (order_id) WHERE status = 'active';
CREATE INDEX courier_jobs_branch ON courier_jobs (branch_id, created_at);

-- How busy the store is (Q14): quiet, normal, busy, very busy, each some
-- minutes on top of the time an order is promised (the desk's colours) and
-- the time customers are told; the owner sets the minutes. No money changes
-- (PS7). The log keeps when each level began, so an order is promised by
-- the level when it was accepted.
ALTER TABLE branches
    ADD COLUMN busy_level SMALLINT NOT NULL DEFAULT 1 CHECK (busy_level BETWEEN 0 AND 3),
    ADD COLUMN busy_minutes INT[] NOT NULL DEFAULT '{-15,0,15,30}'
        CHECK (array_length(busy_minutes, 1) = 4 AND -60 <= ALL (busy_minutes) AND 120 >= ALL (busy_minutes));

CREATE TABLE branch_busy_log (
    id        BIGSERIAL PRIMARY KEY,
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    level     SMALLINT NOT NULL CHECK (level BETWEEN 0 AND 3),
    minutes   INT NOT NULL,
    by_user   BIGINT,
    at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX branch_busy_log_at ON branch_busy_log (branch_id, at DESC, id DESC);

-- +goose Down
DROP TABLE branch_busy_log;
ALTER TABLE branches DROP COLUMN busy_minutes, DROP COLUMN busy_level;
DROP TABLE courier_jobs;
