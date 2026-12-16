-- +goose Up
-- 总部模板 (docs/INVENTORY_FORM_DESIGN.md §13.7): a template of the merchant's
-- head office, for every store or the groups and stores chosen; the stores use
-- it as it is (only the boss and the head office's administrators change it),
-- and a store's own template of the same kind and name (复制一份) takes its
-- place there. A store's template has branch_id, a head office's
-- hq_merchant_id. A head office's order template does not remind (a store's
-- copy does).
ALTER TABLE stock_templates
    ALTER COLUMN branch_id DROP NOT NULL,
    ADD COLUMN hq_merchant_id BIGINT REFERENCES merchants(id) ON DELETE CASCADE,
    ADD COLUMN scope_all BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN scope_groups BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN scope_branches BIGINT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT stock_templates_owner CHECK ((branch_id IS NULL) <> (hq_merchant_id IS NULL)),
    ADD CONSTRAINT stock_templates_hq_remind CHECK (hq_merchant_id IS NULL OR NOT remind),
    ADD CONSTRAINT stock_templates_scope CHECK (hq_merchant_id IS NOT NULL
        OR NOT scope_all AND scope_groups = '{}' AND scope_branches = '{}');
CREATE INDEX stock_templates_hq ON stock_templates (hq_merchant_id, kind) WHERE hq_merchant_id IS NOT NULL AND NOT archived;

-- +goose Down
-- the forms made from a head office's template keep themselves, without it
-- (review 5b80f72 M3-7)
UPDATE stock_docs SET template_id = NULL WHERE template_id IN (SELECT id FROM stock_templates WHERE hq_merchant_id IS NOT NULL);
DELETE FROM stock_templates WHERE hq_merchant_id IS NOT NULL;
DROP INDEX stock_templates_hq;
ALTER TABLE stock_templates
    DROP CONSTRAINT stock_templates_scope,
    DROP CONSTRAINT stock_templates_hq_remind,
    DROP CONSTRAINT stock_templates_owner,
    DROP COLUMN scope_branches,
    DROP COLUMN scope_groups,
    DROP COLUMN scope_all,
    DROP COLUMN hq_merchant_id,
    ALTER COLUMN branch_id SET NOT NULL;
