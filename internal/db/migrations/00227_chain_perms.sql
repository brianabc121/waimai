-- +goose Up
-- Chain stores, first batch, second half (docs/CHAIN_DESIGN.md §11.3, Q22):
-- the head office keeps one table of what a store's managers and order
-- takers may do and hands it down to every store (门店角色权限表下发). Each
-- store keeps its own copy in branch_role_perms as before, so every check of
-- a store reads what it always read; the head office's table is where the
-- copies come from. Whether a store's owner may change their copy afterwards
-- is the boss's choice (store_perms_own, default no: every store the same).

CREATE TABLE hq_role_perms (
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    role         TEXT NOT NULL CHECK (role IN ('cashier', 'manager')),
    perms        TEXT[] NOT NULL,
    updated_by   BIGINT REFERENCES users(id),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, role)
);

ALTER TABLE merchants
    ADD COLUMN store_perms_own BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN perms_pushed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE merchants DROP COLUMN store_perms_own, DROP COLUMN perms_pushed_at;
DROP TABLE hq_role_perms;
