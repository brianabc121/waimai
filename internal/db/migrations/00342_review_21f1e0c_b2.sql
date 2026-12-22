-- +goose Up
-- Review 21f1e0c, batch 2 (balances and stock).

-- M3-12 (brian 2026-12-22): the lines a store draws around its customers'
-- balances have no number until the owner sets one; until then they are
-- about ₱2,000.00 / ₱5,000.00 in the store's own money (internal/app
-- balance_limits.go). One default for every currency was S$2,000.00 in
-- Singapore and ₫2,000 in Vietnam. A store still at the old default follows
-- its currency from now on.
ALTER TABLE branches
    ALTER COLUMN credit_approve_over DROP NOT NULL, ALTER COLUMN credit_approve_over DROP DEFAULT,
    ALTER COLUMN credit_daily_limit DROP NOT NULL, ALTER COLUMN credit_daily_limit DROP DEFAULT,
    ALTER COLUMN auto_spend_max DROP NOT NULL, ALTER COLUMN auto_spend_max DROP DEFAULT,
    ALTER COLUMN topup_approve_over DROP NOT NULL, ALTER COLUMN topup_approve_over DROP DEFAULT;
UPDATE branches SET credit_approve_over = NULL WHERE credit_approve_over = 200000;
UPDATE branches SET credit_daily_limit = NULL WHERE credit_daily_limit = 500000;
UPDATE branches SET auto_spend_max = NULL WHERE auto_spend_max = 200000;
UPDATE branches SET topup_approve_over = NULL WHERE topup_approve_over = 500000;

-- B02+B03+B04-3: a code the staff typed in names the customer it was for
-- when it is used. The check of the books (W55) found the customer by the
-- number the code was texted to, and a customer who closed their account
-- has no number any more: every balance they had paid with on a code was
-- reported as taken without one.
ALTER TABLE wallet_verifications ADD COLUMN customer_id BIGINT REFERENCES customers(id);
UPDATE wallet_verifications v SET customer_id = c.id FROM customers c
    WHERE c.phone = v.phone AND v.consumed_at IS NOT NULL AND v.purpose IN ('spend', 'desk_spend', 'refund');

-- F05a+F05b-3: a stock document knows what was sent under its key, so the
-- same key with other lines is not answered with the old document.
ALTER TABLE stock_docs ADD COLUMN idem_hash BYTEA;

-- M3-8: the book of a stock item changes only with a move (KC2). The guard
-- let through whatever came from inside a trigger, not only the posting
-- trigger's: a trigger written later that set a book would have passed with
-- no move, unseen until the next check of the books (as the wallet's guard
-- did until 00264). A change of a book now names the move it comes with
-- (last_move), and the guard reads that move: of this book, not the one
-- before, and by exactly what the book changes. A book is never deleted.
ALTER TABLE stock_levels ADD COLUMN last_move BIGINT;
UPDATE stock_levels l SET last_move = (SELECT max(m.id) FROM stock_moves m
    WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_levels_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    m stock_moves;
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'a book is never deleted';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.qty = 0 AND NEW.amount = 0 AND NEW.last_amt = 0 AND NEW.last_qty = 0 AND NEW.last_move IS NULL THEN
            RETURN NEW;
        END IF;
        IF pg_trigger_depth() < 2 THEN
            RAISE EXCEPTION 'a book starts empty: post a move (KC2)';
        END IF;
        SELECT * INTO m FROM stock_moves WHERE id = NEW.last_move;
        IF NOT FOUND OR m.branch_id <> NEW.branch_id OR m.stock_item_id <> NEW.stock_item_id
                OR m.qty <> NEW.qty OR m.amount <> NEW.amount
                OR NOT (NEW.last_amt = 0 AND NEW.last_qty = 0 OR NEW.last_amt = m.amount AND NEW.last_qty = m.qty) THEN
            RAISE EXCEPTION 'a book starts with its first move (KC2)';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.branch_id <> OLD.branch_id OR NEW.stock_item_id <> OLD.stock_item_id THEN
        RAISE EXCEPTION 'a book stays its store''s and its stock item''s';
    END IF;
    IF NEW.qty = OLD.qty AND NEW.amount = OLD.amount AND NEW.last_amt = OLD.last_amt AND NEW.last_qty = OLD.last_qty
            AND NEW.last_move IS NOT DISTINCT FROM OLD.last_move THEN
        RETURN NEW;
    END IF;
    IF pg_trigger_depth() < 2 OR NEW.last_move IS NULL OR NEW.last_move IS NOT DISTINCT FROM OLD.last_move THEN
        RAISE EXCEPTION 'a book changes only with a move (KC2)';
    END IF;
    SELECT * INTO m FROM stock_moves WHERE id = NEW.last_move;
    IF NOT FOUND OR m.branch_id <> NEW.branch_id OR m.stock_item_id <> NEW.stock_item_id
            OR m.qty <> NEW.qty - OLD.qty OR m.amount <> NEW.amount - OLD.amount
            OR NOT (NEW.last_amt = OLD.last_amt AND NEW.last_qty = OLD.last_qty OR NEW.last_amt = m.amount AND NEW.last_qty = m.qty) THEN
        RAISE EXCEPTION 'a book changes only with a move, and by what the move says (KC2)';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION stock_moves_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    buy BOOLEAN := NEW.kind IN ('receive', 'make_in', 'transfer_in') AND NEW.qty > 0 AND NOT NEW.gift;
BEGIN
    INSERT INTO stock_levels AS l (branch_id, stock_item_id, qty, amount, last_amt, last_qty, last_move)
    VALUES (NEW.branch_id, NEW.stock_item_id, NEW.qty, NEW.amount,
        CASE WHEN buy THEN NEW.amount ELSE 0 END,
        CASE WHEN buy THEN NEW.qty ELSE 0 END, NEW.id)
    ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET
        qty = l.qty + NEW.qty,
        amount = l.amount + NEW.amount,
        last_amt = CASE WHEN buy THEN NEW.amount ELSE l.last_amt END,
        last_qty = CASE WHEN buy THEN NEW.qty ELSE l.last_qty END,
        last_move = NEW.id,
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
ALTER TABLE stock_levels DROP COLUMN last_move;
ALTER TABLE stock_docs DROP COLUMN idem_hash;
ALTER TABLE wallet_verifications DROP COLUMN customer_id;
UPDATE branches SET credit_approve_over = COALESCE(credit_approve_over, 200000), credit_daily_limit = COALESCE(credit_daily_limit, 500000),
    auto_spend_max = COALESCE(auto_spend_max, 200000), topup_approve_over = COALESCE(topup_approve_over, 500000);
ALTER TABLE branches
    ALTER COLUMN credit_approve_over SET DEFAULT 200000, ALTER COLUMN credit_approve_over SET NOT NULL,
    ALTER COLUMN credit_daily_limit SET DEFAULT 500000, ALTER COLUMN credit_daily_limit SET NOT NULL,
    ALTER COLUMN auto_spend_max SET DEFAULT 200000, ALTER COLUMN auto_spend_max SET NOT NULL,
    ALTER COLUMN topup_approve_over SET DEFAULT 500000, ALTER COLUMN topup_approve_over SET NOT NULL;
