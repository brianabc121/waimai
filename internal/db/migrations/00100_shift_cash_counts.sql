-- +goose Up
-- Counting the drawer at the end of a shift (docs/SHIFT_DESIGN.md §5.5): a
-- store with shifts can count once per shift, besides the count of the whole
-- day it always had. A count is a note of cash; it books nothing.
ALTER TABLE cash_counts DROP CONSTRAINT cash_counts_pkey;
ALTER TABLE cash_counts
    ADD COLUMN id           BIGSERIAL PRIMARY KEY,
    -- the shift counted; NULL is the count of the whole day
    ADD COLUMN shift_def_id BIGINT REFERENCES work_shift_defs(id) ON DELETE CASCADE,
    -- how often the count was put right after it was first made
    ADD COLUMN corrections  INT NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX cash_counts_day ON cash_counts (branch_id, day) WHERE shift_def_id IS NULL;
CREATE UNIQUE INDEX cash_counts_shift ON cash_counts (branch_id, day, shift_def_id) WHERE shift_def_id IS NOT NULL;

-- Managers count by default; the owner may tick it for other roles.
UPDATE branch_role_perms SET perms = perms || ARRAY['cash.count']
    WHERE role = 'manager' AND NOT 'cash.count' = ANY(perms);

-- +goose Down
UPDATE branch_role_perms SET perms = array_remove(perms, 'cash.count');
DELETE FROM cash_counts WHERE shift_def_id IS NOT NULL;
DROP INDEX cash_counts_shift;
DROP INDEX cash_counts_day;
ALTER TABLE cash_counts DROP COLUMN corrections, DROP COLUMN shift_def_id, DROP COLUMN id;
ALTER TABLE cash_counts ADD PRIMARY KEY (branch_id, day);
