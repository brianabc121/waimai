-- +goose Up
-- Supplier notes read off their photos (供应商票据拍照识别, first batch,
-- docs/INVOICE_SCAN_DESIGN.md v0.2): a note (up to 3 pages) is read on the
-- server while the phone waits or goes away, fills the receipt it is taken
-- in by, and is taken in once. Not launched: the names remembered before
-- are replaced, not carried over.

-- on unless the platform turns it off (Q2); so many notes a store a day
ALTER TABLE stock_platform RENAME COLUMN invoice_day TO note_day;
ALTER TABLE stock_platform ALTER COLUMN note_day SET DEFAULT 30;
ALTER TABLE stock_platform ALTER COLUMN invoice_on SET DEFAULT true;
UPDATE stock_platform SET invoice_on = true, note_day = 30;

-- a note photographed for a receipt: reading (on the server), ready (its
-- lines made ready for the receipt, in result), failed (why in failed),
-- used (taken in: the receipt with note_id), dropped (put away by who took
-- it, or not taken in within 3 days). print is the pages' fingerprint: the
-- same pages again are the same note, not read twice.
CREATE TABLE stock_notes (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    status      TEXT NOT NULL DEFAULT 'reading' CHECK (status IN ('reading', 'ready', 'failed', 'used', 'dropped')),
    failed      TEXT NOT NULL DEFAULT '' CHECK (length(failed) <= 20),
    supplier_id BIGINT REFERENCES suppliers(id),
    print       TEXT NOT NULL DEFAULT '',
    result      JSONB,
    read_at     TIMESTAMPTZ,
    done_at     TIMESTAMPTZ
);
CREATE INDEX stock_notes_branch ON stock_notes (branch_id, created_at DESC);
CREATE INDEX stock_notes_print ON stock_notes (branch_id, print) WHERE print <> '';

-- a note's pages, in order
ALTER TABLE stock_photos ADD COLUMN note_id BIGINT REFERENCES stock_notes(id) ON DELETE SET NULL;
ALTER TABLE stock_photos ADD COLUMN page SMALLINT CHECK (page BETWEEN 1 AND 3);
CREATE INDEX stock_photos_note ON stock_photos (note_id) WHERE note_id IS NOT NULL;

-- a receipt of a note (W54): one standing receipt a note; its number as
-- on the note and folded (spaces, case) for finding the same note again of
-- the same supplier; who said it is another note of the same number
-- (owners and managers, Q5); what was shared into its lines below them
-- (whole-note discount, tax added: KC17)
ALTER TABLE stock_docs ADD COLUMN note_id BIGINT REFERENCES stock_notes(id);
ALTER TABLE stock_docs ADD COLUMN note_no TEXT NOT NULL DEFAULT '' CHECK (length(note_no) <= 40);
ALTER TABLE stock_docs ADD COLUMN note_key TEXT NOT NULL DEFAULT '' CHECK (length(note_key) <= 40);
ALTER TABLE stock_docs ADD COLUMN dup_by BIGINT REFERENCES users(id);
ALTER TABLE stock_docs ADD COLUMN adjust BIGINT NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX stock_docs_note ON stock_docs (note_id) WHERE note_id IS NOT NULL AND status = 'posted';
CREATE INDEX stock_docs_note_key ON stock_docs (note_key) WHERE note_key <> '' AND status = 'posted';

-- what a line got of the note's discount or tax (cents; in its amount)
ALTER TABLE stock_doc_lines ADD COLUMN alloc BIGINT NOT NULL DEFAULT 0;

-- the names on suppliers' notes (§6.3) and their units (§6.4): this
-- supplier (0: none on the list) writes this name (folded) in this unit
-- (folded, '' none written) for so many (ratio, thousandths) of this unit
-- of this stock item; who said so the first time
DROP TABLE stock_invoice_names;
CREATE TABLE stock_vendor_names (
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    supplier_key  BIGINT NOT NULL DEFAULT 0,
    name_key      TEXT NOT NULL CHECK (length(name_key) BETWEEN 1 AND 80),
    unit_key      TEXT NOT NULL DEFAULT '' CHECK (length(unit_key) <= 20),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    unit_text     TEXT NOT NULL DEFAULT '' CHECK (length(unit_text) <= 20),
    stock_item_id BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    unit_id       BIGINT REFERENCES stock_units(id) ON DELETE CASCADE,
    ratio         BIGINT NOT NULL DEFAULT 1000 CHECK (ratio > 0),
    uses          INT NOT NULL DEFAULT 1,
    confirmed_by  BIGINT REFERENCES users(id),
    used_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, supplier_key, name_key, unit_key)
);

-- +goose Down
DROP TABLE stock_vendor_names;
CREATE TABLE stock_invoice_names (
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    supplier_key  BIGINT NOT NULL DEFAULT 0,
    name_key      TEXT NOT NULL CHECK (length(name_key) BETWEEN 1 AND 80),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    stock_item_id BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    unit_id       BIGINT REFERENCES stock_units(id) ON DELETE CASCADE,
    used_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, supplier_key, name_key)
);
ALTER TABLE stock_doc_lines DROP COLUMN alloc;
DROP INDEX stock_docs_note_key;
DROP INDEX stock_docs_note;
ALTER TABLE stock_docs DROP COLUMN adjust, DROP COLUMN dup_by, DROP COLUMN note_key, DROP COLUMN note_no, DROP COLUMN note_id;
DROP INDEX stock_photos_note;
ALTER TABLE stock_photos DROP COLUMN page, DROP COLUMN note_id;
DROP TABLE stock_notes;
ALTER TABLE stock_platform ALTER COLUMN invoice_on SET DEFAULT false;
ALTER TABLE stock_platform ALTER COLUMN note_day SET DEFAULT 20;
ALTER TABLE stock_platform RENAME COLUMN note_day TO invoice_day;
