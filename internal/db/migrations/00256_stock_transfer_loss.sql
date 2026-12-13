-- +goose Up
-- Transfers (docs/INVENTORY_DESIGN.md §12, 27.16; brian chose A on
-- 2026-12-13, G1): what came short is taken in with a photo, and when the
-- sending store is to bear it, it says whether it agrees (认) or not (不认).
-- One it does not agree to waits for the head office (the boss, or an
-- administrator who runs the stores) to say which store bears it. Nothing
-- of the amounts changes (KC10): only who bears what was lost (loss_by).
--   asked     taken in short, the sending store to bear it: waits for it
--   agreed    the sending store agreed
--   disputed  it did not: waits for the head office
--   decided   the head office said who bears it
ALTER TABLE stock_docs ADD COLUMN loss_state TEXT CHECK (loss_state IN ('asked', 'agreed', 'disputed', 'decided'));
-- why the sending store does not agree
ALTER TABLE stock_docs ADD COLUMN loss_note TEXT NOT NULL DEFAULT '';
ALTER TABLE stock_docs ADD COLUMN loss_answered_by BIGINT REFERENCES users(id);
ALTER TABLE stock_docs ADD COLUMN loss_answered_at TIMESTAMPTZ;
ALTER TABLE stock_docs ADD COLUMN loss_decided_by BIGINT REFERENCES users(id);
ALTER TABLE stock_docs ADD COLUMN loss_decided_at TIMESTAMPTZ;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_loss_state CHECK (loss_state IS NULL OR kind = 'transfer' AND status = 'done');
CREATE INDEX stock_docs_loss_open ON stock_docs (branch_id) WHERE loss_state IN ('asked', 'disputed');

-- +goose Down
DROP INDEX stock_docs_loss_open;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_loss_state;
ALTER TABLE stock_docs DROP COLUMN loss_decided_at;
ALTER TABLE stock_docs DROP COLUMN loss_decided_by;
ALTER TABLE stock_docs DROP COLUMN loss_answered_at;
ALTER TABLE stock_docs DROP COLUMN loss_answered_by;
ALTER TABLE stock_docs DROP COLUMN loss_note;
ALTER TABLE stock_docs DROP COLUMN loss_state;
