-- +goose Up
-- Review 5b80f72, batch 9.

-- B17b-16: the merchant was given the default shelves of manuals once; a
-- merchant that deleted them all does not get them back.
ALTER TABLE merchants ADD COLUMN training_shelves_made BOOLEAN NOT NULL DEFAULT false;
UPDATE merchants m SET training_shelves_made = true
WHERE EXISTS (SELECT 1 FROM training_categories c WHERE c.merchant_id = m.id);

-- B18-11: a time's own closing, kept when a retest or a redo puts it off,
-- so taking the retest back brings it back.
ALTER TABLE checklist_runs ADD COLUMN closes_planned TIMESTAMPTZ;
UPDATE checklist_runs SET closes_planned = closes_at;

-- +goose Down
ALTER TABLE checklist_runs DROP COLUMN closes_planned;
ALTER TABLE merchants DROP COLUMN training_shelves_made;
