-- +goose Up
-- 出入库模板, third batch, second part (docs/INVENTORY_FORM_DESIGN.md §13.6):
-- a checklist item "按模板做一张单" (method template): the store's template of
-- that kind and name (found by name in each store, as a count sheet is) opens
-- filled in, and a document made from it ticks the item; 今天没有 ticks it
-- with none. An order template may be told on the order day: a draft from it
-- before the supplier's "order before", once a delivery day, and the owner
-- told again when it has not gone by then.
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_method_check;
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_method_check
    CHECK (method IN ('tick', 'photo', 'text', 'number', 'okfail', 'scan', 'count', 'receive', 'template'));
ALTER TABLE checklist_items ADD COLUMN tpl_kind TEXT NOT NULL DEFAULT ''
    CHECK (tpl_kind IN ('', 'receive', 'waste', 'request', 'transfer'));
ALTER TABLE checklist_items ADD COLUMN tpl_name TEXT NOT NULL DEFAULT '' CHECK (length(tpl_name) <= 40);
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_tpl CHECK ((method = 'template') = (tpl_kind <> '' AND tpl_name <> ''));
DROP INDEX checklist_marks_stock_open;
CREATE INDEX checklist_marks_stock_open ON checklist_marks (method) WHERE status = 'todo' AND method IN ('count', 'receive', 'template');

ALTER TABLE stock_templates ADD COLUMN remind BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE stock_templates ADD CONSTRAINT stock_templates_remind CHECK (NOT remind OR kind = 'order');
CREATE TABLE stock_template_drafts (
    template_id BIGINT NOT NULL REFERENCES stock_templates(id) ON DELETE CASCADE,
    deliver_on  DATE NOT NULL,
    doc_id      BIGINT REFERENCES stock_docs(id) ON DELETE SET NULL,
    late_told   BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (template_id, deliver_on)
);
CREATE INDEX stock_template_drafts_doc ON stock_template_drafts (doc_id);

-- +goose Down
DROP TABLE stock_template_drafts;
ALTER TABLE stock_templates DROP CONSTRAINT stock_templates_remind;
ALTER TABLE stock_templates DROP COLUMN remind;
DROP INDEX checklist_marks_stock_open;
CREATE INDEX checklist_marks_stock_open ON checklist_marks (method) WHERE status = 'todo' AND method IN ('count', 'receive');
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_tpl;
UPDATE checklist_items SET method = 'tick' WHERE method = 'template';
UPDATE checklist_marks SET method = 'tick' WHERE method = 'template';
ALTER TABLE checklist_items DROP COLUMN tpl_name;
ALTER TABLE checklist_items DROP COLUMN tpl_kind;
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_method_check;
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_method_check
    CHECK (method IN ('tick', 'photo', 'text', 'number', 'okfail', 'scan', 'count', 'receive'));
