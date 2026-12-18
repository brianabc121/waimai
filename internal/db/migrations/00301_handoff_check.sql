-- +goose Up
-- 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): before a delivery of the
-- store's own leaves, whoever hands it over types the last 3 digits of the
-- order number printed big on the bag's ticket.
--
-- The store's switch, on the dispatch desk (Q2): on for every store.
ALTER TABLE branches ADD COLUMN handoff_check BOOLEAN NOT NULL DEFAULT true;

-- When a ticket of the order was last printed (Q12): the check needs one.
ALTER TABLE orders ADD COLUMN ticket_printed_at TIMESTAMPTZ;

-- The rider of the task typed the right digits (§5.2, §5.3): who and when.
-- Taking the rider off, giving it to another, taking the handover back or
-- sending it out again after a failed delivery clears it (§5.6).
ALTER TABLE delivery_tasks ADD COLUMN checked_at TIMESTAMPTZ,
    ADD COLUMN checked_by BIGINT REFERENCES users(id);

-- Every try, right or wrong (Q10, §8). order_id: the order the try was
-- for; none from the rider's list when the digits were of no order of
-- theirs. matched_order_id: the order of the store the digits are of, when
-- there is one. tripped: the 5th wrong try in a row, which makes the
-- person wait a minute (Q6). offline: the phone checked it without signal
-- and the server checked it again when it was sent (Q9).
CREATE TABLE handoff_checks (
    id               BIGSERIAL PRIMARY KEY,
    branch_id        BIGINT NOT NULL REFERENCES branches(id),
    order_id         BIGINT REFERENCES orders(id),
    actor_type       TEXT NOT NULL CHECK (actor_type IN ('rider', 'staff', 'key')),
    actor_id         BIGINT,
    typed            TEXT NOT NULL CHECK (typed ~ '^[0-9]{3}$'),
    ok               BOOLEAN NOT NULL,
    matched_order_id BIGINT REFERENCES orders(id),
    offline          BOOLEAN NOT NULL DEFAULT false,
    tripped          BOOLEAN NOT NULL DEFAULT false,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX handoff_checks_actor_idx ON handoff_checks (actor_type, actor_id, id DESC);
CREATE INDEX handoff_checks_branch_idx ON handoff_checks (branch_id, created_at);
CREATE INDEX handoff_checks_order_idx ON handoff_checks (order_id);
CREATE INDEX handoff_checks_matched_idx ON handoff_checks (matched_order_id);

-- +goose Down
DROP TABLE handoff_checks;
ALTER TABLE delivery_tasks DROP COLUMN checked_by, DROP COLUMN checked_at;
ALTER TABLE orders DROP COLUMN ticket_printed_at;
ALTER TABLE branches DROP COLUMN handoff_check;
