-- +goose Up
-- docs/IM_PERF_DESIGN.md LT4: how many notifications a second the database
-- sends, as each API process hears them, and the most in the last day.
ALTER TABLE api_instances ADD COLUMN hints DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN hints_most DOUBLE PRECISION NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE api_instances DROP COLUMN hints, DROP COLUMN hints_most;
