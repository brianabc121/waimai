-- +goose Up
-- Inventory, third batch, first part (docs/INVENTORY_DESIGN.md §9): buying.
-- Suppliers and what each supplies; purchase orders (订货单 DH-) written by
-- hand or from the suggestions and sent as a text; goods received against
-- an order (short, something else instead, refused at the door), the
-- delivery note's photos, a price alert, a line of fees; a receipt
-- corrected within 7 days (更正: the old one goes back out at what it came
-- in at, the new one comes in); goods returned to the supplier (退回 TG-).
-- What the store owes a supplier is in the wallet books (BALANCE_CHECK.md
-- §2, W37–W40): every receipt from a supplier is a supplier_bill, every
-- return a supplier_return, a correction reverses the bill. Paying the
-- supplier (the drawer, a transfer, the owner) is the second part.

-- the merchant's suppliers (§9.1), shared by its stores
CREATE TABLE suppliers (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    -- the built-in one may keep no name of its own (shown as 菜市场 / 零买
    -- in the reader's language)
    name          TEXT NOT NULL CHECK (length(name) <= 60),
    contact       TEXT NOT NULL DEFAULT '' CHECK (length(contact) <= 40),
    phone         TEXT NOT NULL DEFAULT '' CHECK (length(phone) <= 30),
    -- where the orders go: WhatsApp, 微信, LINE, Telegram, Viber and the id there
    chat          TEXT NOT NULL DEFAULT '' CHECK (chat IN ('', 'whatsapp', 'wechat', 'line', 'telegram', 'viber')),
    chat_id       TEXT NOT NULL DEFAULT '' CHECK (length(chat_id) <= 60),
    -- the language orders are written in ('' the store's)
    lang          TEXT NOT NULL DEFAULT '' CHECK (length(lang) <= 10),
    -- paid when the goods come (现结) or by the month (月结, so many days after)
    terms         TEXT NOT NULL DEFAULT 'cash' CHECK (terms IN ('cash', 'month')),
    terms_days    INT NOT NULL DEFAULT 30 CHECK (terms_days BETWEEN 1 AND 120),
    -- the days it delivers: bit 0 Sunday … bit 6 Saturday (0: any day)
    deliver_days  INT NOT NULL DEFAULT 0 CHECK (deliver_days BETWEEN 0 AND 127),
    -- order before this time for the next delivery ('' any time), HH:MM
    order_before  TEXT NOT NULL DEFAULT '' CHECK (order_before = '' OR order_before ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    min_amount    BIGINT NOT NULL DEFAULT 0 CHECK (min_amount >= 0),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    -- the built-in 菜市场 / 零买 (one a merchant, paid on the spot)
    market        BOOLEAN NOT NULL DEFAULT false,
    archived      BOOLEAN NOT NULL DEFAULT false,
    CHECK (market OR length(name) >= 1),
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX suppliers_merchant ON suppliers (merchant_id, archived);
CREATE UNIQUE INDEX suppliers_market ON suppliers (merchant_id) WHERE market;

-- what a supplier supplies: its own code and name of it, the unit it is
-- bought in, the least it takes; one supplier is an item's main one (the
-- suggestions group by it)
CREATE TABLE supplier_items (
    supplier_id    BIGINT NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE,
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    code           TEXT NOT NULL DEFAULT '' CHECK (length(code) <= 30),
    name           TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 60),
    unit_id        BIGINT REFERENCES stock_units(id) ON DELETE SET NULL,
    -- thousandths of the unit
    min_qty        BIGINT NOT NULL DEFAULT 0 CHECK (min_qty >= 0),
    main           BOOLEAN NOT NULL DEFAULT false,
    sort           INT NOT NULL DEFAULT 0,
    PRIMARY KEY (supplier_id, stock_item_id)
);
CREATE INDEX supplier_items_item ON supplier_items (stock_item_id);
CREATE UNIQUE INDEX supplier_items_main ON supplier_items (stock_item_id) WHERE main;

-- orders (DH-: draft → sent → partly in → all in, or closed with the rest
-- not wanted) and returns (TG-) are documents too
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_status_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_status_check
    CHECK (status IN ('counting', 'submitted', 'waiting', 'rejected', 'posted', 'voided', 'draft', 'sent', 'partial', 'done', 'closed'));
ALTER TABLE stock_docs ADD COLUMN supplier_id BIGINT REFERENCES suppliers(id);
-- a receipt of an order; a correction: the receipt it takes the place of
ALTER TABLE stock_docs ADD COLUMN order_id BIGINT REFERENCES stock_docs(id);
ALTER TABLE stock_docs ADD COLUMN corrects BIGINT REFERENCES stock_docs(id);
-- fees (运费、杂费) of a receipt: owed to the supplier, not in any price
ALTER TABLE stock_docs ADD COLUMN fee BIGINT NOT NULL DEFAULT 0 CHECK (fee >= 0);
-- an order: the day it should come; when it was sent
ALTER TABLE stock_docs ADD COLUMN deliver_on DATE;
ALTER TABLE stock_docs ADD COLUMN sent_at TIMESTAMPTZ;
-- the wallet journal of a receipt from a supplier (supplier_bill) or of a
-- return (supplier_return); of a corrected receipt, the reversal
ALTER TABLE stock_docs ADD COLUMN journal_id BIGINT REFERENCES wallet_journals(id);
ALTER TABLE stock_docs ADD COLUMN void_journal BIGINT REFERENCES wallet_journals(id);
CREATE INDEX stock_docs_supplier ON stock_docs (supplier_id) WHERE supplier_id IS NOT NULL;
CREATE INDEX stock_docs_order ON stock_docs (order_id) WHERE order_id IS NOT NULL;
CREATE UNIQUE INDEX stock_docs_corrects ON stock_docs (corrects) WHERE corrects IS NOT NULL;
CREATE INDEX stock_docs_orders_open ON stock_docs (branch_id) WHERE kind = 'order' AND status IN ('sent', 'partial');

-- a receipt line of an order line; something else that came instead
-- (sub_for: what was ordered); refused at the door (base thousandths, not
-- taken in); the price per unit as written; more than the last price by so
-- many percent. A return line: what the supplier takes it back at (bill)
-- and why.
ALTER TABLE stock_doc_lines ADD COLUMN order_line BIGINT REFERENCES stock_doc_lines(id);
ALTER TABLE stock_doc_lines ADD COLUMN sub_for BIGINT REFERENCES stock_items(id);
ALTER TABLE stock_doc_lines ADD COLUMN rejected BIGINT NOT NULL DEFAULT 0 CHECK (rejected >= 0);
ALTER TABLE stock_doc_lines ADD COLUMN price BIGINT CHECK (price >= 0);
ALTER TABLE stock_doc_lines ADD COLUMN price_up INT;
ALTER TABLE stock_doc_lines ADD COLUMN bill BIGINT CHECK (bill >= 0);
ALTER TABLE stock_doc_lines ADD COLUMN reason TEXT CHECK (reason IN ('broken', 'wrong', 'expired', 'quality', 'other'));
CREATE INDEX stock_doc_lines_order_line ON stock_doc_lines (order_line) WHERE order_line IS NOT NULL;

-- the photos of a receipt (送货单、发票) and of a return
-- (stock_photos.doc_id, as for a waste)

-- a receipt corrected: each line goes back out at what it came in at
-- (receive_back); goods back to the supplier at the average cost
-- (supplier_return)
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return'));

-- a price more than the last by this many percent is marked (0: never)
ALTER TABLE inventory_settings ADD COLUMN price_alert INT NOT NULL DEFAULT 10 CHECK (price_alert BETWEEN 0 AND 100);

-- ---- the wallet books: owed to suppliers (BALANCE_CHECK.md §2) ----
-- supplier_due: a supplier's account at a store (+ the store owes it);
-- store_purchase: what the store bought from suppliers (≤ 0)
ALTER TABLE wallet_accounts ADD COLUMN supplier_id BIGINT REFERENCES suppliers(id);
ALTER TABLE wallet_accounts ADD CONSTRAINT wallet_accounts_supplier CHECK ((kind = 'supplier_due') = (supplier_id IS NOT NULL));
DROP INDEX wallet_accounts_key;
CREATE UNIQUE INDEX wallet_accounts_key ON wallet_accounts (kind, COALESCE(branch_id, 0), COALESCE(customer_id, 0),
    COALESCE(staff_user_id, 0), COALESCE(supplier_id, 0), currency);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_balance_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
        AND pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'a wallet balance only changes by a posting';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.branch_id IS DISTINCT FROM OLD.branch_id OR NEW.currency <> OLD.currency
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id
        OR NEW.supplier_id IS DISTINCT FROM OLD.supplier_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
-- The kinds are added to the lists as they are (the staff's books add theirs
-- in their own migrations).
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['supplier_due', 'store_purchase']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['supplier_bill', 'supplier_return', 'supplier_reverse']))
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
    ('supplier_bill', 'supplier_due', false), ('supplier_bill', 'store_purchase', false),
    ('supplier_return', 'supplier_due', false), ('supplier_return', 'store_purchase', false),
    ('supplier_reverse', 'supplier_due', false), ('supplier_reverse', 'store_purchase', false);

-- whoever manages the stock may buy: 进货付款 stays the owner's to give
-- (inventory.purchase, Q19)

-- +goose Down
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('supplier_bill', 'supplier_return', 'supplier_reverse');
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['supplier_due', 'store_purchase']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['supplier_bill', 'supplier_return', 'supplier_reverse']))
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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_balance_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
        AND pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'a wallet balance only changes by a posting';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.branch_id IS DISTINCT FROM OLD.branch_id OR NEW.currency <> OLD.currency
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
DROP INDEX wallet_accounts_key;
CREATE UNIQUE INDEX wallet_accounts_key ON wallet_accounts (kind, COALESCE(branch_id, 0), COALESCE(customer_id, 0),
    COALESCE(staff_user_id, 0), currency);
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_supplier;
ALTER TABLE wallet_accounts DROP COLUMN supplier_id;
ALTER TABLE inventory_settings DROP COLUMN price_alert;
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back'));
DROP INDEX stock_doc_lines_order_line;
ALTER TABLE stock_doc_lines DROP COLUMN reason;
ALTER TABLE stock_doc_lines DROP COLUMN bill;
ALTER TABLE stock_doc_lines DROP COLUMN price_up;
ALTER TABLE stock_doc_lines DROP COLUMN price;
ALTER TABLE stock_doc_lines DROP COLUMN rejected;
ALTER TABLE stock_doc_lines DROP COLUMN sub_for;
ALTER TABLE stock_doc_lines DROP COLUMN order_line;
DELETE FROM stock_photos p USING stock_docs d WHERE d.id = p.doc_id AND d.kind IN ('order', 'return');
DELETE FROM stock_doc_lines l USING stock_docs d WHERE d.id = l.doc_id AND d.kind = 'order';
DROP INDEX stock_docs_orders_open;
DROP INDEX stock_docs_corrects;
DROP INDEX stock_docs_order;
DROP INDEX stock_docs_supplier;
ALTER TABLE stock_docs DROP COLUMN void_journal;
ALTER TABLE stock_docs DROP COLUMN journal_id;
ALTER TABLE stock_docs DROP COLUMN sent_at;
ALTER TABLE stock_docs DROP COLUMN deliver_on;
ALTER TABLE stock_docs DROP COLUMN fee;
ALTER TABLE stock_docs DROP COLUMN corrects;
ALTER TABLE stock_docs DROP COLUMN order_id;
ALTER TABLE stock_docs DROP COLUMN supplier_id;
DELETE FROM stock_docs WHERE kind = 'order';
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_status_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_status_check
    CHECK (status IN ('counting', 'submitted', 'waiting', 'rejected', 'posted', 'voided'));
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive', 'opening', 'count', 'waste'));
DROP TABLE supplier_items;
DROP TABLE suppliers;
