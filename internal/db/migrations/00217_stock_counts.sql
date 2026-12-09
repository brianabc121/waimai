-- +goose Up
-- Inventory, second batch, first part (docs/INVENTORY_DESIGN.md §10): counts.
-- A count sheet (盘点表) says what is counted, by whom, blind or not, and
-- whether a count without a line over the line takes effect by itself. A
-- count (盘点单 PD-) is a document: counting, handed in, then taken (the
-- book becomes what was counted: 盘盈 / 盘亏 moves) or voided. Each line keeps
-- the book of the moment it was written down and what was ordered and not
-- made yet then, so a count taken while the store sells is right (KC9).

CREATE TABLE count_sheets (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    -- 全盘: every stock item the store has; else the items, places and
    -- categories chosen (any of them)
    full_count    BOOLEAN NOT NULL DEFAULT false,
    item_ids      BIGINT[] NOT NULL DEFAULT '{}',
    place_ids     BIGINT[] NOT NULL DEFAULT '{}',
    category_ids  BIGINT[] NOT NULL DEFAULT '{}',
    -- who counts it; none: whoever does the store's 库存日常
    user_ids      BIGINT[] NOT NULL DEFAULT '{}',
    blind         BOOLEAN NOT NULL DEFAULT true,
    auto_post     BOOLEAN NOT NULL DEFAULT false,
    sort          INT NOT NULL DEFAULT 0,
    archived      BOOLEAN NOT NULL DEFAULT false,
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX count_sheets_branch ON count_sheets (branch_id) WHERE NOT archived;

ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive', 'opening', 'count'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_status_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_status_check CHECK (status IN ('counting', 'submitted', 'posted', 'voided'));
ALTER TABLE stock_docs ADD COLUMN sheet_id BIGINT REFERENCES count_sheets(id);
ALTER TABLE stock_docs ADD COLUMN name TEXT NOT NULL DEFAULT '';
ALTER TABLE stock_docs ADD COLUMN blind BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE stock_docs ADD COLUMN auto_post BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE stock_docs ADD COLUMN submitted_at TIMESTAMPTZ;
ALTER TABLE stock_docs ADD COLUMN submitted_by BIGINT REFERENCES users(id);
ALTER TABLE stock_docs ADD COLUMN posted_at TIMESTAMPTZ;
ALTER TABLE stock_docs ADD COLUMN posted_by BIGINT REFERENCES users(id);
CREATE INDEX stock_docs_open ON stock_docs (branch_id, kind, status) WHERE status IN ('counting', 'submitted');

CREATE TABLE stock_count_lines (
    id             BIGSERIAL PRIMARY KEY,
    doc_id         BIGINT NOT NULL REFERENCES stock_docs(id) ON DELETE CASCADE,
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    sort           INT NOT NULL DEFAULT 0,
    -- where it is kept, as it was named when the count began
    place          TEXT NOT NULL DEFAULT '',
    -- what was counted (thousandths of the base unit), as typed (2 箱 3 盒),
    -- when and by whom; null while not counted
    qty            BIGINT CHECK (qty >= 0),
    typed          TEXT NOT NULL DEFAULT '' CHECK (length(typed) <= 120),
    counted_at     TIMESTAMPTZ,
    counted_by     BIGINT REFERENCES users(id),
    -- the book at that moment, and what orders not made yet had taken of it
    book           BIGINT,
    pending        BIGINT NOT NULL DEFAULT 0,
    -- 复盘: counted again, blind; the first count kept
    recount        BOOLEAN NOT NULL DEFAULT false,
    recount_by     BIGINT REFERENCES users(id),
    first_qty      BIGINT,
    -- 盘盈 (+) / 盘亏 (−) when it was taken, and its amount (KC9)
    diff           BIGINT,
    amount         BIGINT,
    UNIQUE (doc_id, stock_item_id)
);

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss'));

-- the line of a count (§10): a line differs too much from 写下那一刻的账面
-- when its amount is this much or more, or this share of what it should be
ALTER TABLE inventory_settings ADD COLUMN count_amount BIGINT NOT NULL DEFAULT 50000 CHECK (count_amount >= 0);
ALTER TABLE inventory_settings ADD COLUMN count_pct INT NOT NULL DEFAULT 10 CHECK (count_pct BETWEEN 0 AND 100);

-- +goose Down
ALTER TABLE inventory_settings DROP COLUMN count_pct;
ALTER TABLE inventory_settings DROP COLUMN count_amount;
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill'));
DROP TABLE stock_count_lines;
DELETE FROM stock_docs WHERE kind = 'count' AND NOT EXISTS (SELECT 1 FROM stock_moves m WHERE m.doc_id = stock_docs.id);
DROP INDEX stock_docs_open;
ALTER TABLE stock_docs DROP COLUMN posted_by;
ALTER TABLE stock_docs DROP COLUMN posted_at;
ALTER TABLE stock_docs DROP COLUMN submitted_by;
ALTER TABLE stock_docs DROP COLUMN submitted_at;
ALTER TABLE stock_docs DROP COLUMN auto_post;
ALTER TABLE stock_docs DROP COLUMN blind;
ALTER TABLE stock_docs DROP COLUMN name;
ALTER TABLE stock_docs DROP COLUMN sheet_id;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_status_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_status_check CHECK (status IN ('posted', 'voided'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive', 'opening'));
DROP TABLE count_sheets;
