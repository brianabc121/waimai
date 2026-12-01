-- Customers write in the plaza of every country (brian, 2026-12-01): a
-- country is open unless the platform says stores only or closed
-- (docs/FEED_PLAZA_DESIGN.md §13.3). Vietnam stays +84 numbers only.

-- +goose Up
ALTER TABLE plaza_countries ALTER COLUMN mode SET DEFAULT 'open';
UPDATE plaza_countries SET mode = 'open', updated_at = now() WHERE mode = 'stores';

-- +goose Down
ALTER TABLE plaza_countries ALTER COLUMN mode SET DEFAULT 'stores';
