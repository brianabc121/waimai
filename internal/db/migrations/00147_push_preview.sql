-- +goose Up
-- A customer's reminders show what was written ("一品湘：好的，马上换成可乐",
-- the first 40 characters) unless they switch that off in the message
-- settings (docs/IM_UX_DESIGN.md §7.2, Q15). Texts never carry it.
ALTER TABLE customers ADD COLUMN push_preview BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE customers DROP COLUMN push_preview;
