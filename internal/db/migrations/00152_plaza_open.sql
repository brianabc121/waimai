-- Customers write in the plaza of every country (brian, 2026-12-01): a
-- country is open unless the platform says stores only or closed
-- (docs/FEED_PLAZA_DESIGN.md §13.3). Vietnam stays +84 numbers only.
--
-- What Up does, said plainly (review 5b80f72 M2-9): every country that was
-- "stores" becomes "open", the ones the platform had set to it by hand too,
-- for "stores" was also what a country started as and the two cannot be told
-- apart. The site had not opened when this ran, so no country was held back
-- on purpose; from here on "stores" is only ever the platform's choice. Down
-- puts the default back and leaves the countries open: which were "stores"
-- before is not kept.

-- +goose Up
ALTER TABLE plaza_countries ALTER COLUMN mode SET DEFAULT 'open';
UPDATE plaza_countries SET mode = 'open', updated_at = now() WHERE mode = 'stores';

-- +goose Down
ALTER TABLE plaza_countries ALTER COLUMN mode SET DEFAULT 'stores';
