-- +goose Up
-- Inventory, fifth batch (docs/INVENTORY_DESIGN.md §12, Q18, KC10): goods
-- move between the stores of one merchant. A transfer (调拨单 DB-) is the
-- sending store's: sent, its lines leave its book at the average cost of
-- the moment (transfer_out) and are on the way (在途); the other store
-- takes them in as they came (transfer_in, at the sent amount × what came
-- ÷ what was sent, which sets its last price like a purchase); what did not
-- come is lost on the way (途中损耗), borne by the sending store unless it
-- is set to the receiving one: amount sent = amount in + amount lost
-- (KC10). Before it is taken in the sender may call it back (every line
-- back at what it went out at). A request (要货单 YH-) is the asking
-- store's: the other store sends what it can as a transfer.

ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return', 'make', 'transfer', 'request'));
-- the other store (a transfer: where it goes; a request: who is asked);
-- who bears what was lost on the way; when it was taken in and by whom; a
-- transfer sent for a request
ALTER TABLE stock_docs ADD COLUMN other_branch BIGINT REFERENCES branches(id);
ALTER TABLE stock_docs ADD COLUMN loss_by TEXT CHECK (loss_by IN ('from', 'to'));
ALTER TABLE stock_docs ADD COLUMN received_at TIMESTAMPTZ;
ALTER TABLE stock_docs ADD COLUMN received_by BIGINT REFERENCES users(id);
ALTER TABLE stock_docs ADD COLUMN request_id BIGINT REFERENCES stock_docs(id);
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_other CHECK ((kind IN ('transfer', 'request')) = (other_branch IS NOT NULL)
    AND other_branch IS DISTINCT FROM branch_id);
CREATE INDEX stock_docs_other_branch ON stock_docs (other_branch, kind) WHERE other_branch IS NOT NULL;
-- a transfer's line: what came (base thousandths) and what it came in at
ALTER TABLE stock_doc_lines ADD COLUMN got BIGINT CHECK (got >= 0);
ALTER TABLE stock_doc_lines ADD COLUMN got_amount BIGINT;

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return',
    'make_out', 'make_in', 'transfer_out', 'transfer_in'));

-- on the way longer than 3 days: told once a day; a request: told once
ALTER TABLE stock_alerts DROP CONSTRAINT stock_alerts_kind_check;
ALTER TABLE stock_alerts ADD CONSTRAINT stock_alerts_kind_check CHECK (kind IN ('low', 'refill', 'near', 'expired', 'transit'));

-- goods taken in from another store are what the store bought them at:
-- they set the last price (KC3), as a receipt and a batch made do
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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    buy BOOLEAN := NEW.kind IN ('receive', 'make_in') AND NEW.qty > 0;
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
DELETE FROM stock_alerts WHERE kind = 'transit';
ALTER TABLE stock_alerts DROP CONSTRAINT stock_alerts_kind_check;
ALTER TABLE stock_alerts ADD CONSTRAINT stock_alerts_kind_check CHECK (kind IN ('low', 'refill', 'near', 'expired'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return',
    'make_out', 'make_in'));
ALTER TABLE stock_doc_lines DROP COLUMN got_amount;
ALTER TABLE stock_doc_lines DROP COLUMN got;
DROP INDEX stock_docs_other_branch;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_other;
ALTER TABLE stock_docs DROP COLUMN request_id;
ALTER TABLE stock_docs DROP COLUMN received_by;
ALTER TABLE stock_docs DROP COLUMN received_at;
ALTER TABLE stock_docs DROP COLUMN loss_by;
ALTER TABLE stock_docs DROP COLUMN other_branch;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return', 'make'));
