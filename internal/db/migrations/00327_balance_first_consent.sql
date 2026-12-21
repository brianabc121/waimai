-- +goose Up
-- 付款时优先用余额第三批（docs/BALANCE_FIRST_DESIGN.md §4.7、§7，Q7、Q8，规则 W55、W56）:
-- two more ways for the customer to say yes when the staff use their store
-- balance, besides a texted code.
--
-- A balance pay code: six digits the customer shows on their phone, good
-- for 60 seconds and one use. It is for the customer's wallet at a store,
-- or at all the stores of a chain whose wallet is shared (merchant_id).
-- Five wrong tries in ten minutes lock the customer's codes for ten minutes.
CREATE TABLE wallet_pay_codes (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    branch_id   BIGINT REFERENCES branches(id),
    merchant_id BIGINT REFERENCES merchants(id),
    currency    TEXT NOT NULL CHECK (length(currency) = 3),
    code_hash   BYTEA NOT NULL,
    attempts    INT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    order_id    BIGINT REFERENCES orders(id),
    CONSTRAINT wallet_pay_codes_book CHECK (num_nonnulls(branch_id, merchant_id) = 1),
    CONSTRAINT wallet_pay_codes_used CHECK ((consumed_at IS NULL) = (order_id IS NULL))
);
CREATE INDEX wallet_pay_codes_customer ON wallet_pay_codes (customer_id, created_at DESC);
CREATE INDEX wallet_pay_codes_order ON wallet_pay_codes (order_id) WHERE order_id IS NOT NULL;

-- The customer lets the store use their balance on orders the staff place
-- for them, up to cap an order. Only the customer opens it; the customer or
-- the staff (on the customer's word) close it. A new cap closes the old row
-- and opens another, so what an order was taken under stays as it was.
CREATE TABLE wallet_auto_spend (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    branch_id   BIGINT REFERENCES branches(id),
    merchant_id BIGINT REFERENCES merchants(id),
    currency    TEXT NOT NULL CHECK (length(currency) = 3),
    cap         BIGINT NOT NULL CHECK (cap > 0),
    opened_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ,
    closed_by   TEXT CHECK (closed_by IN ('customer', 'staff')),
    closed_user BIGINT REFERENCES users(id),
    CONSTRAINT wallet_auto_spend_book CHECK (num_nonnulls(branch_id, merchant_id) = 1),
    CONSTRAINT wallet_auto_spend_closed CHECK ((closed_at IS NULL) = (closed_by IS NULL))
);
CREATE UNIQUE INDEX wallet_auto_spend_open ON wallet_auto_spend (customer_id, COALESCE(branch_id, 0), COALESCE(merchant_id, 0), currency)
    WHERE closed_at IS NULL;

-- Every time the staff took from a balance under it: how much, the cap the
-- order was under then (the customer's, no more than the store's highest),
-- and the message the customer got (W56).
CREATE TABLE wallet_auto_uses (
    id          BIGSERIAL PRIMARY KEY,
    auto_id     BIGINT NOT NULL REFERENCES wallet_auto_spend(id),
    order_id    BIGINT NOT NULL REFERENCES orders(id),
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    amount      BIGINT NOT NULL CHECK (amount > 0),
    cap         BIGINT NOT NULL CHECK (cap > 0),
    message_id  BIGINT NOT NULL REFERENCES customer_messages(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX wallet_auto_uses_order ON wallet_auto_uses (order_id);
CREATE INDEX wallet_auto_uses_auto ON wallet_auto_uses (auto_id, created_at DESC);

-- The most a customer may let the store take an order (0: the store takes
-- no balance without a code or a pay code).
ALTER TABLE branches ADD COLUMN auto_spend_max BIGINT NOT NULL DEFAULT 200000 CHECK (auto_spend_max >= 0);

-- +goose Down
ALTER TABLE branches DROP COLUMN auto_spend_max;
DROP TABLE wallet_auto_uses;
DROP TABLE wallet_auto_spend;
DROP TABLE wallet_pay_codes;
