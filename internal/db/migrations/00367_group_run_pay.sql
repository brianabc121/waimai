-- +goose Up
-- 商家拼单 paid first (docs/MERCHANT_GROUP_ORDER_DESIGN.md §20.2, SJ42–SJ47;
-- brian 2026-12-23): a run may say its orders are paid before its deadline.
-- There is no payment gateway: the store puts up the code of each online way
-- it takes, the customer transfers and sends a screenshot, the store says it
-- saw the money. A balance that covers the order pays it as it is placed.
ALTER TABLE group_runs ADD COLUMN pay TEXT NOT NULL DEFAULT 'any' CHECK (pay IN ('any', 'first'));

-- the pictures: a store's code to be paid with, a customer's screenshot of a
-- transfer. Private: a code to the customers of an order it is for, a
-- screenshot to the store and the customer who sent it.
CREATE TABLE store_pay_files (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('code', 'proof')),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    image       BYTEA,
    object      TEXT,
    created_by  BIGINT,
    customer_id BIGINT REFERENCES customers(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT store_pay_files_who CHECK ((kind = 'proof') = (customer_id IS NOT NULL)),
    CONSTRAINT store_pay_files_kept CHECK (image IS NOT NULL OR object IS NOT NULL)
);

-- a store's code for one of the online ways it takes (SJ43): the name and
-- the number of the account are the customer's to check before paying
CREATE TABLE store_pay_codes (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    channel_id BIGINT NOT NULL REFERENCES pay_channels(id),
    file_id    BIGINT NOT NULL REFERENCES store_pay_files(id),
    holder     TEXT NOT NULL DEFAULT '' CHECK (char_length(holder) <= 30),
    account    TEXT NOT NULL DEFAULT '' CHECK (char_length(account) <= 40),
    updated_by BIGINT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX store_pay_codes_channel ON store_pay_codes (branch_id, channel_id);

-- a customer saying they paid an order by transfer (SJ45): the amount is
-- what was left to pay when they said it; the store confirms or refuses it.
-- One waits at a time.
CREATE TABLE order_pay_claims (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    channel_id  BIGINT NOT NULL REFERENCES pay_channels(id),
    method      TEXT NOT NULL,
    amount      BIGINT NOT NULL CHECK (amount > 0),
    ref         TEXT NOT NULL DEFAULT '' CHECK (char_length(ref) <= 40),
    file_id     BIGINT NOT NULL REFERENCES store_pay_files(id),
    status      TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted', 'confirmed', 'refused')),
    customer_id BIGINT REFERENCES customers(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at  TIMESTAMPTZ,
    decided_by  BIGINT
);
CREATE UNIQUE INDEX order_pay_claims_waiting ON order_pay_claims (order_id) WHERE status = 'submitted';
CREATE INDEX order_pay_claims_order ON order_pay_claims (order_id, id);

-- +goose Down
DROP TABLE IF EXISTS order_pay_claims;
DROP TABLE IF EXISTS store_pay_codes;
DROP TABLE IF EXISTS store_pay_files;
ALTER TABLE group_runs DROP COLUMN IF EXISTS pay;
