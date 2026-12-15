-- +goose Up
-- A choice the head office takes out of one of its option templates stays,
-- marked removed, while a store's copy of the template still has it: the next
-- hand-down takes it out of the copies. Until then the store's choice still
-- says which of the head office's it is, so LS9 (docs/PRICING_CHECK.md
-- §2.2h) goes on checking its price instead of calling it a stray (review
-- 5b80f72 B09-2).
ALTER TABLE hq_option_template_items ADD COLUMN removed BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
DELETE FROM hq_option_template_items WHERE removed;
ALTER TABLE hq_option_template_items DROP COLUMN removed;
