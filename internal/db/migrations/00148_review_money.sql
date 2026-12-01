-- +goose Up
-- A store whose balances the platform froze (it is closing) sells no stored
-- value either: a customer who held nothing there, or never had an account,
-- cannot top up (review 58fcf7d J5). Accounts opened while it is set start
-- frozen, like the store's others.
ALTER TABLE branches ADD COLUMN credit_frozen BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE branches DROP COLUMN credit_frozen;
