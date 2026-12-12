-- +goose Up
-- Taking goods in as the delivery note says (docs/INVENTORY_FORM_DESIGN.md
-- §5–§7, §16; the first batch): what came short and what was refused are
-- kept apart, a refused line says why and shows a photo, a line given for
-- nothing (送的) is said so, staff may pay a supplier paid on the spot from
-- the drawer up to a line the owner sets, and the owner ticks off what the
-- receipts asked them to look at.

-- a receipt line against an order: how much less came than was still to
-- come (少送, base thousandths); why what was refused at the door was
-- refused; goods given for nothing (送的: at ₱0, the only way a line is)
ALTER TABLE stock_doc_lines
    ADD COLUMN short         BIGINT NOT NULL DEFAULT 0 CHECK (short >= 0),
    ADD COLUMN reject_reason TEXT,
    ADD COLUMN gift          BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT stock_doc_lines_gift CHECK (NOT gift OR amount = 0);

-- a photo of what was refused, on its line
ALTER TABLE stock_photos ADD COLUMN doc_line_id BIGINT REFERENCES stock_doc_lines(id);
CREATE INDEX stock_photos_doc_line ON stock_photos (doc_line_id) WHERE doc_line_id IS NOT NULL;

-- goods given for nothing come in at 0 and leave the last price as it was
-- (KC3, KC16): a gift is no purchase
ALTER TABLE stock_moves ADD COLUMN gift BOOLEAN NOT NULL DEFAULT false;

-- the owner looked at what a receipt asked of them (收货要你看的)
ALTER TABLE stock_docs
    ADD COLUMN seen_at TIMESTAMPTZ,
    ADD COLUMN seen_by BIGINT REFERENCES users(id);

-- a workbench person may pay a supplier paid on the spot from the drawer
-- when taking its goods in, at most this much at a time (cents; NULL: may not)
ALTER TABLE user_branch_roles ADD COLUMN stock_pay_limit BIGINT CHECK (stock_pay_limit > 0);

-- why goods are refused at the door, as the store says it (NULL: the four
-- of the system: broken, expired, stale, wrong)
ALTER TABLE inventory_settings ADD COLUMN reject_reasons TEXT[];

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    buy BOOLEAN := NEW.kind IN ('receive', 'make_in', 'transfer_in') AND NEW.qty > 0 AND NOT NEW.gift;
BEGIN
    PERFORM set_config('stock.posting', 'on', true);
    INSERT INTO stock_levels AS l (branch_id, stock_item_id, qty, amount, last_amt, last_qty)
    VALUES (NEW.branch_id, NEW.stock_item_id, NEW.qty, NEW.amount,
        CASE WHEN buy THEN NEW.amount ELSE 0 END,
        CASE WHEN buy THEN NEW.qty ELSE 0 END)
    ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET
        qty = l.qty + NEW.qty,
        amount = l.amount + NEW.amount,
        last_amt = CASE WHEN buy THEN NEW.amount ELSE l.last_amt END,
        last_qty = CASE WHEN buy THEN NEW.qty ELSE l.last_qty END,
        updated_at = now();
    PERFORM set_config('stock.posting', 'off', true);
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    buy BOOLEAN := NEW.kind IN ('receive', 'make_in', 'transfer_in') AND NEW.qty > 0;
BEGIN
    PERFORM set_config('stock.posting', 'on', true);
    INSERT INTO stock_levels AS l (branch_id, stock_item_id, qty, amount, last_amt, last_qty)
    VALUES (NEW.branch_id, NEW.stock_item_id, NEW.qty, NEW.amount,
        CASE WHEN buy THEN NEW.amount ELSE 0 END,
        CASE WHEN buy THEN NEW.qty ELSE 0 END)
    ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET
        qty = l.qty + NEW.qty,
        amount = l.amount + NEW.amount,
        last_amt = CASE WHEN buy THEN NEW.amount ELSE l.last_amt END,
        last_qty = CASE WHEN buy THEN NEW.qty ELSE l.last_qty END,
        updated_at = now();
    PERFORM set_config('stock.posting', 'off', true);
    RETURN NULL;
END $$;
-- +goose StatementEnd
ALTER TABLE inventory_settings DROP COLUMN reject_reasons;
ALTER TABLE user_branch_roles DROP COLUMN stock_pay_limit;
ALTER TABLE stock_docs DROP COLUMN seen_by;
ALTER TABLE stock_docs DROP COLUMN seen_at;
ALTER TABLE stock_moves DROP COLUMN gift;
DROP INDEX stock_photos_doc_line;
ALTER TABLE stock_photos DROP COLUMN doc_line_id;
ALTER TABLE stock_doc_lines DROP CONSTRAINT stock_doc_lines_gift;
ALTER TABLE stock_doc_lines DROP COLUMN gift;
ALTER TABLE stock_doc_lines DROP COLUMN reject_reason;
ALTER TABLE stock_doc_lines DROP COLUMN short;
