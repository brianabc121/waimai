-- +goose Up
-- 付款时优先用余额第一批（docs/BALANCE_FIRST_DESIGN.md §4.3、§4.4、§7，规则 W57、W58）:
-- a round sent from a signed-in phone at the table says whose phone it was
-- (the store's checkout panel knows the customer by it, §4.5); the
-- customers who ordered or paid from their phone at a sitting are its
-- guests, and only a guest of an open table pays its bill from their
-- store balance (W57). A customer's add-on that waits for the store keeps
-- whether they paid it from their balance (§4.3): the balance pays when
-- the store takes it.
ALTER TABLE order_batches
    ADD COLUMN customer_id BIGINT REFERENCES customers(id),
    ADD COLUMN use_credit BOOLEAN NOT NULL DEFAULT false;

CREATE TABLE table_guests (
    session_id  BIGINT NOT NULL REFERENCES dining_sessions(id),
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    first_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, customer_id)
);

-- +goose Down
DROP TABLE table_guests;
ALTER TABLE order_batches DROP COLUMN use_credit, DROP COLUMN customer_id;
