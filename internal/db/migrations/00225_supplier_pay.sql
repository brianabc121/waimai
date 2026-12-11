-- +goose Up
-- Inventory, third batch, second part (docs/INVENTORY_DESIGN.md §9.5, §20.3,
-- §20.4): paying suppliers. Paid on the spot when the goods come (现结) or
-- against the month's statement (月结: tick the receipts, pay all or part),
-- from the drawer, by transfer or out of the owner's pocket; a supplier's
-- discount (供应商折让, the odd cents written off); money a supplier gives
-- back (退钱, after a return). Each is a supplier_moves row and one journal
-- of the wallet books (BALANCE_CHECK.md §2, W41–W43): supplier_pay,
-- supplier_refund, supplier_discount; one written wrong is undone within 7
-- days (supplier_reverse). The drawer's cash counts at the moment it moved
-- (PRICING_CHECK.md P7, KC15): paid out, it leaves; given back, it comes in;
-- undone, it comes back the moment it was undone.

CREATE TABLE supplier_moves (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    supplier_id   BIGINT NOT NULL REFERENCES suppliers(id),
    kind          TEXT NOT NULL CHECK (kind IN ('pay', 'refund', 'discount')),
    amount        BIGINT NOT NULL CHECK (amount > 0),
    currency      TEXT NOT NULL,
    -- the drawer's cash, a transfer (GCash, the bank), the owner's own
    -- pocket; a discount moves no money, a refund never goes to the owner
    way           TEXT CHECK (way IN ('cash', 'bank', 'owner')),
    ref           TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 60),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    -- the receipt paid on the spot, the return whose money came back
    doc_id        BIGINT REFERENCES stock_docs(id),
    -- the receipts ticked on the statement (what this paid, as the store saw it)
    docs          BIGINT[] NOT NULL DEFAULT '{}',
    journal_id    BIGINT NOT NULL REFERENCES wallet_journals(id),
    idem          TEXT UNIQUE,
    by_user       BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- written wrong: undone (the drawer's cash back at that moment)
    undone_at     TIMESTAMPTZ,
    undone_by     BIGINT REFERENCES users(id),
    undo_journal  BIGINT REFERENCES wallet_journals(id),
    CONSTRAINT supplier_moves_way CHECK ((kind = 'discount') = (way IS NULL) AND (kind <> 'refund' OR way <> 'owner')),
    CONSTRAINT supplier_moves_undo CHECK ((undone_at IS NULL) = (undo_journal IS NULL))
);
CREATE INDEX supplier_moves_book ON supplier_moves (branch_id, supplier_id, created_at);
CREATE INDEX supplier_moves_day ON supplier_moves (branch_id, created_at) WHERE way = 'cash';
CREATE INDEX supplier_moves_undone ON supplier_moves (branch_id, undone_at) WHERE way = 'cash' AND undone_at IS NOT NULL;
CREATE INDEX supplier_moves_doc ON supplier_moves (doc_id) WHERE doc_id IS NOT NULL;

-- a transfer's screenshot (as a receipt's delivery note)
ALTER TABLE stock_photos ADD COLUMN move_id BIGINT REFERENCES supplier_moves(id);
CREATE INDEX stock_photos_move ON stock_photos (move_id) WHERE move_id IS NOT NULL;

-- a monthly supplier's receipt still owed 3 days before it falls due: told once
ALTER TABLE stock_docs ADD COLUMN due_told_at TIMESTAMPTZ;
-- goods a staff purchase bought, taken in with it (一并入库, §9.7): no
-- supplier's bill, the money is the purchase's
ALTER TABLE stock_docs ADD COLUMN staff_request_id BIGINT REFERENCES staff_requests(id);
CREATE UNIQUE INDEX stock_docs_staff_request ON stock_docs (staff_request_id) WHERE staff_request_id IS NOT NULL AND status = 'posted';

-- ---- the wallet books (BALANCE_CHECK.md §2) ----
-- store_supplier_cash: the drawer's cash and the suppliers (paid +, given
-- back −); store_supplier_bank: the rest (transfers, the owner's pocket)
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_supplier_cash', 'store_supplier_bank']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['supplier_pay', 'supplier_refund', 'supplier_discount']))
            v(tbl, con, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('supplier_pay', 'supplier_due', false), ('supplier_pay', 'store_supplier_cash', false), ('supplier_pay', 'store_supplier_bank', false),
    ('supplier_refund', 'supplier_due', false), ('supplier_refund', 'store_supplier_cash', false), ('supplier_refund', 'store_supplier_bank', false),
    ('supplier_discount', 'supplier_due', false), ('supplier_discount', 'store_purchase', false),
    ('supplier_reverse', 'store_supplier_cash', false), ('supplier_reverse', 'store_supplier_bank', false);

-- +goose Down
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('supplier_pay', 'supplier_refund', 'supplier_discount')
    OR (journal_kind = 'supplier_reverse' AND account_kind IN ('store_supplier_cash', 'store_supplier_bank'));
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_supplier_cash', 'store_supplier_bank']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['supplier_pay', 'supplier_refund', 'supplier_discount']))
            v(tbl, con, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.more) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
DROP INDEX stock_docs_staff_request;
ALTER TABLE stock_docs DROP COLUMN staff_request_id;
ALTER TABLE stock_docs DROP COLUMN due_told_at;
DROP INDEX stock_photos_move;
ALTER TABLE stock_photos DROP COLUMN move_id;
DROP TABLE supplier_moves;
