-- +goose Up
-- Review 5b80f72, batch 3 (stock quantities and cost).

-- M3-8: the book of a stock item changes only with a move (KC2). The guard
-- took the word of a session setting (stock.posting) that any statement
-- can set; it asks instead whether it runs under a trigger: stock_moves_post
-- writes the book from inside its own trigger, so the guard runs one level
-- below it, and a statement written straight at stock_levels never does.
-- (As the wallet's guard has it since 00085.)
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_levels_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF pg_trigger_depth() < 2 THEN
        IF TG_OP = 'INSERT' AND (NEW.qty <> 0 OR NEW.amount <> 0 OR NEW.last_amt <> 0 OR NEW.last_qty <> 0) THEN
            RAISE EXCEPTION 'a book starts empty: post a move (KC2)';
        END IF;
        IF TG_OP = 'UPDATE' AND (NEW.qty <> OLD.qty OR NEW.amount <> OLD.amount
                OR NEW.last_amt <> OLD.last_amt OR NEW.last_qty <> OLD.last_qty) THEN
            RAISE EXCEPTION 'a book changes only with a move (KC2)';
        END IF;
        IF TG_OP = 'DELETE' THEN
            RAISE EXCEPTION 'a book is never deleted';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    buy BOOLEAN := NEW.kind IN ('receive', 'make_in', 'transfer_in') AND NEW.qty > 0 AND NOT NEW.gift;
BEGIN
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
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_levels_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('stock.posting', true) IS DISTINCT FROM 'on' THEN
        IF TG_OP = 'INSERT' AND (NEW.qty <> 0 OR NEW.amount <> 0 OR NEW.last_amt <> 0 OR NEW.last_qty <> 0) THEN
            RAISE EXCEPTION 'a book starts empty: post a move (KC2)';
        END IF;
        IF TG_OP = 'UPDATE' AND (NEW.qty <> OLD.qty OR NEW.amount <> OLD.amount
                OR NEW.last_amt <> OLD.last_amt OR NEW.last_qty <> OLD.last_qty) THEN
            RAISE EXCEPTION 'a book changes only with a move (KC2)';
        END IF;
        IF TG_OP = 'DELETE' THEN
            RAISE EXCEPTION 'a book is never deleted';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
