-- +goose Up
-- Review 5b80f72, batch 6.

-- B07-4: a note is read by one reader only. Taking it is setting this; a
-- second reading of the same note (the same photos sent again while it was
-- being read) finds it set and reads nothing, so the model is paid once.
ALTER TABLE stock_notes ADD COLUMN read_started_at TIMESTAMPTZ;

-- B10-3: a chain closed down to one store keeps its head office: what the
-- head office locked, handed down or keeps at the store stays its to change
-- (a merchant that never had a second store has none).
ALTER TABLE merchants ADD COLUMN hq_kept BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE merchants DROP COLUMN hq_kept;
ALTER TABLE stock_notes DROP COLUMN read_started_at;
