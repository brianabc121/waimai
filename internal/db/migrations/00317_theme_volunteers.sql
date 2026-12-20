-- +goose Up
-- The stores whose owners asked to try new store templates before they are
-- listed (docs/STORE_THEME_DESIGN.md §8.6, mockup 03 "抢先用新模板"; third
-- batch, §17.14): the platform finds them first when it picks the stores of
-- a trial, and an owner is told when the store is put on one.
CREATE TABLE theme_volunteers (
    branch_id BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    by_user   BIGINT REFERENCES users(id) ON DELETE SET NULL
);
-- +goose Down
DROP TABLE theme_volunteers;
