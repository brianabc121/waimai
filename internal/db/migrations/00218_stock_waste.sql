-- +goose Up
-- Inventory, second batch, second part (docs/INVENTORY_DESIGN.md §11): waste.
-- A waste (报损单 BS-) is a document of stock items going out for a reason:
-- the stock items as written, or a product's portions taken apart by its
-- recipe. It takes effect at once, or, above what the store set and made by
-- someone who does not manage the stock, waits for a manager (待批: the book
-- does not change until then). Within 7 days a manager may undo one: what
-- went out comes back at what it went out at (waste_back).

-- the merchant's reasons, shared by its stores; the built-in ones have a
-- code (shown in the reader's language unless renamed), the merchant's own
-- only a name
CREATE TABLE waste_reasons (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    code         TEXT CHECK (code IN ('expired', 'spoiled', 'botched', 'spilled', 'staff_meal', 'tasting', 'use', 'other')),
    name         TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 20),
    -- a photo is a must (default: expired, spoiled)
    photo        BOOLEAN NOT NULL DEFAULT false,
    -- counted as food wasted; 员工餐、试吃送人、领用 are waste of stock but
    -- not of food (grey in the report)
    wasted       BOOLEAN NOT NULL DEFAULT true,
    sort         INT NOT NULL DEFAULT 0,
    archived     BOOLEAN NOT NULL DEFAULT false,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (merchant_id, code),
    CHECK (code IS NOT NULL OR length(name) > 0)
);

ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive', 'opening', 'count', 'waste'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_status_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_status_check
    CHECK (status IN ('counting', 'submitted', 'waiting', 'rejected', 'posted', 'voided'));
ALTER TABLE stock_docs ADD COLUMN reason_id BIGINT REFERENCES waste_reasons(id);
-- a product wasted (做坏了 1 杯大杯鲜奶茶): which, as named then, how many
ALTER TABLE stock_docs ADD COLUMN item_id BIGINT REFERENCES menu_items(id) ON DELETE SET NULL;
ALTER TABLE stock_docs ADD COLUMN item_name TEXT NOT NULL DEFAULT '';
ALTER TABLE stock_docs ADD COLUMN portions INT CHECK (portions > 0);
-- why a manager sent it back
ALTER TABLE stock_docs ADD COLUMN reject_note TEXT NOT NULL DEFAULT '' CHECK (length(reject_note) <= 200);
-- made on the workbench (where its maker hears that it was sent back)
ALTER TABLE stock_docs ADD COLUMN on_work BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX stock_docs_waiting ON stock_docs (branch_id) WHERE status = 'waiting';

-- the photos of a waste, uploaded before it is made, then attached
CREATE TABLE stock_photos (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    doc_id      BIGINT REFERENCES stock_docs(id),
    image       BYTEA,
    object      TEXT,
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((image IS NULL) <> (object IS NULL))
);
CREATE INDEX stock_photos_doc ON stock_photos (doc_id);

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back'));

-- a waste worth more than this (at the average cost when it is written)
-- waits for a manager; 0: none waits
ALTER TABLE inventory_settings ADD COLUMN waste_approve BIGINT NOT NULL DEFAULT 50000 CHECK (waste_approve >= 0);

-- +goose Down
ALTER TABLE inventory_settings DROP COLUMN waste_approve;
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss'));
DROP TABLE stock_photos;
DROP INDEX stock_docs_waiting;
DELETE FROM stock_doc_lines l USING stock_docs d WHERE d.id = l.doc_id AND d.kind = 'waste'
    AND NOT EXISTS (SELECT 1 FROM stock_moves m WHERE m.doc_id = d.id);
DELETE FROM stock_docs d WHERE d.kind = 'waste' AND NOT EXISTS (SELECT 1 FROM stock_moves m WHERE m.doc_id = d.id);
ALTER TABLE stock_docs DROP COLUMN on_work;
ALTER TABLE stock_docs DROP COLUMN reject_note;
ALTER TABLE stock_docs DROP COLUMN portions;
ALTER TABLE stock_docs DROP COLUMN item_name;
ALTER TABLE stock_docs DROP COLUMN item_id;
ALTER TABLE stock_docs DROP COLUMN reason_id;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_status_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_status_check CHECK (status IN ('counting', 'submitted', 'posted', 'voided'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive', 'opening', 'count'));
DROP TABLE waste_reasons;
