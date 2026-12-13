-- +goose Up
-- No more requests (要货单 YH-, brian 2026-12-13: "取消要货单，直接改为只需要写
-- 调货单就可以了", docs/INVENTORY_DESIGN.md §12): goods move between stores
-- only by a transfer (调拨单 DB-) the sending store writes. Requests, their
-- templates and the checklist items made from those templates go; such an
-- item is ticked by hand from now on. The project is not live yet
-- (no data kept).

ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_other;
ALTER TABLE stock_docs DROP COLUMN request_id;
DELETE FROM stock_photos WHERE doc_id IN (SELECT id FROM stock_docs WHERE kind = 'request');
DELETE FROM stock_doc_lines WHERE doc_id IN (SELECT id FROM stock_docs WHERE kind = 'request');
DELETE FROM stock_docs WHERE kind = 'request';
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return', 'make', 'transfer'));
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_other CHECK ((kind = 'transfer') = (other_branch IS NOT NULL)
    AND other_branch IS DISTINCT FROM branch_id);

DELETE FROM stock_templates WHERE kind = 'request';
ALTER TABLE stock_templates DROP CONSTRAINT stock_templates_kind_check;
ALTER TABLE stock_templates ADD CONSTRAINT stock_templates_kind_check CHECK (kind IN ('order', 'receive', 'transfer', 'waste'));
ALTER TABLE stock_templates DROP CONSTRAINT stock_templates_other;
ALTER TABLE stock_templates ADD CONSTRAINT stock_templates_other CHECK ((kind = 'transfer') = (other_branch IS NOT NULL));
DELETE FROM stock_template_dismissals WHERE kind = 'request';
ALTER TABLE stock_template_dismissals DROP CONSTRAINT stock_template_dismissals_kind_check;
ALTER TABLE stock_template_dismissals ADD CONSTRAINT stock_template_dismissals_kind_check
    CHECK (kind IN ('order', 'receive', 'transfer', 'waste'));

UPDATE checklist_marks m SET method = 'tick' FROM checklist_items i
    WHERE m.item_id = i.id AND i.tpl_kind = 'request' AND m.method = 'template';
UPDATE checklist_items SET method = 'tick', tpl_kind = '', tpl_name = '' WHERE tpl_kind = 'request';
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_tpl_kind_check;
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_tpl_kind_check CHECK (tpl_kind IN ('', 'receive', 'waste', 'transfer'));

-- +goose Down
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_tpl_kind_check;
ALTER TABLE checklist_items ADD CONSTRAINT checklist_items_tpl_kind_check
    CHECK (tpl_kind IN ('', 'receive', 'waste', 'request', 'transfer'));
ALTER TABLE stock_template_dismissals DROP CONSTRAINT stock_template_dismissals_kind_check;
ALTER TABLE stock_template_dismissals ADD CONSTRAINT stock_template_dismissals_kind_check
    CHECK (kind IN ('order', 'receive', 'request', 'transfer', 'waste'));
ALTER TABLE stock_templates DROP CONSTRAINT stock_templates_other;
ALTER TABLE stock_templates ADD CONSTRAINT stock_templates_other CHECK ((kind IN ('request', 'transfer')) = (other_branch IS NOT NULL));
ALTER TABLE stock_templates DROP CONSTRAINT stock_templates_kind_check;
ALTER TABLE stock_templates ADD CONSTRAINT stock_templates_kind_check CHECK (kind IN ('order', 'receive', 'request', 'transfer', 'waste'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_other;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_other CHECK ((kind IN ('transfer', 'request')) = (other_branch IS NOT NULL)
    AND other_branch IS DISTINCT FROM branch_id);
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return', 'make', 'transfer', 'request'));
ALTER TABLE stock_docs ADD COLUMN request_id BIGINT REFERENCES stock_docs(id);
