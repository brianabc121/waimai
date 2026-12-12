-- +goose Up
-- Inventory forms, third batch (docs/INVENTORY_FORM_DESIGN.md §13, Q16–Q23):
-- templates of the documents a store writes again and again (出入库模板).
-- A template is a document kept: its kind, who it is for (a supplier, the
-- other store, the reason of a write-off), the stock items in their order and
-- unit, and how many of each a new document starts with: filled up to the
-- usual level (标准量 − 现有 − 在途, rounded up in the line's unit), so many
-- every time, or blank to be written each time. No price is kept (Q22): a
-- document made from it goes the usual way and keeps nothing of it but which
-- template it came from (how often a template is used, the checklist item it
-- ticks). A template is the store's.

CREATE TABLE stock_templates (
    id             BIGSERIAL PRIMARY KEY,
    branch_id      BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('order', 'receive', 'request', 'transfer', 'waste')),
    name           TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    -- an order's supplier; goods in from a supplier, or from a name (菜市场)
    supplier_id    BIGINT REFERENCES suppliers(id),
    supplier_name  TEXT NOT NULL DEFAULT '' CHECK (length(supplier_name) <= 60),
    -- the store asked or sent to
    other_branch   BIGINT REFERENCES branches(id),
    -- a write-off's reason
    reason_id      BIGINT REFERENCES waste_reasons(id),
    uses           INT NOT NULL DEFAULT 0,
    used_at        TIMESTAMPTZ,
    archived       BOOLEAN NOT NULL DEFAULT false,
    created_by     BIGINT REFERENCES users(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT stock_templates_order CHECK (kind <> 'order' OR supplier_id IS NOT NULL),
    CONSTRAINT stock_templates_other CHECK ((kind IN ('request', 'transfer')) = (other_branch IS NOT NULL)),
    CONSTRAINT stock_templates_reason CHECK (kind = 'waste' OR reason_id IS NULL)
);
CREATE INDEX stock_templates_branch ON stock_templates (branch_id, kind) WHERE NOT archived;

-- how: par 补到标准量, fixed 固定数 (unit_qty, thousandths of the line's
-- unit), blank 空着每次填. A unit of the stock item taken away turns the
-- line into the base unit (the stock item's save does it).
CREATE TABLE stock_template_lines (
    id             BIGSERIAL PRIMARY KEY,
    template_id    BIGINT NOT NULL REFERENCES stock_templates(id) ON DELETE CASCADE,
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    unit_id        BIGINT REFERENCES stock_units(id) ON DELETE SET NULL,
    how            TEXT NOT NULL CHECK (how IN ('par', 'fixed', 'blank')),
    unit_qty       BIGINT CHECK (unit_qty > 0),
    sort           INT NOT NULL DEFAULT 0,
    CONSTRAINT stock_template_lines_fixed CHECK ((how = 'fixed') = (unit_qty IS NOT NULL))
);
CREATE INDEX stock_template_lines_template ON stock_template_lines (template_id, sort);
CREATE INDEX stock_template_lines_item ON stock_template_lines (stock_item_id);

-- the template a document was made from
ALTER TABLE stock_docs ADD COLUMN template_id BIGINT REFERENCES stock_templates(id);
CREATE INDEX stock_docs_template ON stock_docs (template_id) WHERE template_id IS NOT NULL;

-- +goose Down
DROP INDEX stock_docs_template;
ALTER TABLE stock_docs DROP COLUMN template_id;
DROP TABLE stock_template_lines;
DROP TABLE stock_templates;
