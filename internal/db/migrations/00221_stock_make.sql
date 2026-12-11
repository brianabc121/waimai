-- +goose Up
-- Inventory, fourth batch, second part (docs/INVENTORY_DESIGN.md §6.3, KC11):
-- a semi-finished item kept in stock (半成品“管库存”) is made in batches. A
-- batch made (加工单 SC-) takes its parts out at the average cost
-- (make_out) and puts the item in at what they were worth (make_in): the
-- amount in = the amounts out (KC11). What came out may be written (this
-- batch made only 1,900 g of 2,000 g): its cost is still what was used, so
-- the average cost goes up, and the yield (出成率) is in the list. Within 7
-- days a manager may undo one: the parts come back at what they went out
-- at, the item goes back out at what it came in at.

ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return', 'make'));
-- a batch made: of which semi-finished item, how many batches (thousandths),
-- what the recipe says they make, what they made
ALTER TABLE stock_docs ADD COLUMN make_item BIGINT REFERENCES stock_items(id);
ALTER TABLE stock_docs ADD COLUMN make_batches BIGINT CHECK (make_batches > 0);
ALTER TABLE stock_docs ADD COLUMN make_plan BIGINT CHECK (make_plan > 0);
ALTER TABLE stock_docs ADD COLUMN make_qty BIGINT CHECK (make_qty > 0);
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_make CHECK ((kind = 'make') = (make_item IS NOT NULL)
    AND (kind = 'make') = (make_batches IS NOT NULL) AND (kind = 'make') = (make_plan IS NOT NULL)
    AND (kind = 'make') = (make_qty IS NOT NULL));
CREATE INDEX stock_docs_make_item ON stock_docs (make_item) WHERE make_item IS NOT NULL;

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return',
    'make_out', 'make_in'));

-- a batch made is what the semi-finished item was bought at: it sets the
-- last price, which prices its book below zero (KC3)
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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM set_config('stock.posting', 'on', true);
    INSERT INTO stock_levels AS l (branch_id, stock_item_id, qty, amount, last_amt, last_qty)
    VALUES (NEW.branch_id, NEW.stock_item_id, NEW.qty, NEW.amount,
        CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.amount ELSE 0 END,
        CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.qty ELSE 0 END)
    ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET
        qty = l.qty + NEW.qty,
        amount = l.amount + NEW.amount,
        last_amt = CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.amount ELSE l.last_amt END,
        last_qty = CASE WHEN NEW.kind = 'receive' AND NEW.qty > 0 THEN NEW.qty ELSE l.last_qty END,
        updated_at = now();
    PERFORM set_config('stock.posting', 'off', true);
    RETURN NULL;
END $$;
-- +goose StatementEnd
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return'));
DROP INDEX stock_docs_make_item;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_make;
ALTER TABLE stock_docs DROP COLUMN make_qty;
ALTER TABLE stock_docs DROP COLUMN make_plan;
ALTER TABLE stock_docs DROP COLUMN make_batches;
ALTER TABLE stock_docs DROP COLUMN make_item;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check
    CHECK (kind IN ('receive', 'opening', 'count', 'waste', 'order', 'return'));
