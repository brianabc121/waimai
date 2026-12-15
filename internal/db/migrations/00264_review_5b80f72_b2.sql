-- +goose Up
-- Review 5b80f72, batch 2 (balances and the books).

-- B04-4. The platform freezes one customer's balance at a store (an account
-- taken over, a dispute), and it freezes all of a store's (a store that
-- closed). They were one mark: giving a store its balances back freed the
-- customer frozen on their own too. frozen_own is the first of the two;
-- frozen stays the one mark everything reads (it is set by either).
ALTER TABLE wallet_accounts ADD COLUMN frozen_own BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE wallet_accounts ADD CONSTRAINT wallet_accounts_frozen_own CHECK (frozen OR NOT frozen_own);
-- an account frozen now, at a store whose balances are not: it was frozen on its own
UPDATE wallet_accounts w SET frozen_own = true
WHERE w.frozen AND w.customer_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.credit_frozen
    AND (b.id = w.branch_id OR (b.merchant_id = w.merchant_id AND b.currency = w.currency)));
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'waimai_app') THEN
        GRANT UPDATE (frozen_own) ON wallet_accounts TO waimai_app;
    END IF;
END $$;
-- +goose StatementEnd

-- M3-1. 00206 (fines and bonuses) rebuilt the two lists of kinds from a
-- list written out, without the suppliers' kinds of 00220. It was merged
-- after 00220, and a migration merged late is still run (WithAllowMissing):
-- on a database that had 00220 already, the suppliers' kinds were dropped,
-- and a supplier's account could not be opened nor a receipt booked. They are
-- put back where missing (00206 itself now adds to the list it finds).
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
        CONTINUE WHEN r.more <@ have;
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
    ('supplier_reverse', 'supplier_due', false), ('supplier_reverse', 'store_purchase', false)
    ON CONFLICT DO NOTHING;

-- M1-8. Only a posting moves a balance. The guard let any update of balance,
-- posting_seq or last_hash through that came from inside a trigger (one
-- level down), not only the posting trigger's: a trigger written later that
-- set a balance would have passed, with no posting, unseen until the next
-- check of the chains. Two more things are asked now. At once: the change is
-- one posting on (the number goes up by one and has a hash). When the
-- transaction ends: the account's head is its last posting as written (the
-- posting trigger moves the balance just before its posting is stored, so
-- this is looked at afterwards).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_balance_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
        AND (pg_trigger_depth() < 2 OR NEW.posting_seq <> OLD.posting_seq + 1 OR NEW.last_hash IS NULL) THEN
        RAISE EXCEPTION 'a wallet balance only changes by a posting';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.branch_id IS DISTINCT FROM OLD.branch_id OR NEW.currency <> OLD.currency
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id
        OR NEW.supplier_id IS DISTINCT FROM OLD.supplier_id OR NEW.merchant_id IS DISTINCT FROM OLD.merchant_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION wallet_account_head() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM wallet_postings p WHERE p.account_id = NEW.id AND p.seq = NEW.posting_seq
            AND p.hash IS NOT DISTINCT FROM NEW.last_hash AND p.balance_after = NEW.balance) THEN
        RAISE EXCEPTION 'wallet account %: its balance was changed to % (number %) with no posting saying so', NEW.id, NEW.balance,
            NEW.posting_seq;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER wallet_account_head AFTER UPDATE ON wallet_accounts DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
    EXECUTE FUNCTION wallet_account_head();

-- M1-9. A key already written writes nothing (o_fresh false), as before. It
-- is the same journal only if it is: another kind, store, currency or
-- postings under a key in the books was answered the same way, nothing
-- booked and nothing said, and the record that asked for it no longer agreed
-- with the books until a nightly check. It is refused now.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_post_journal(p_kind TEXT, p_idem TEXT, p_branch BIGINT, p_currency TEXT, p_order BIGINT,
    p_refund BIGINT, p_topup BIGINT, p_cashout BIGINT, p_actor_type TEXT, p_actor_id BIGINT, p_approved BIGINT,
    p_note TEXT, p_reverses BIGINT, p_accounts BIGINT[], p_amounts BIGINT[], p_at TIMESTAMPTZ DEFAULT NULL,
    OUT o_id BIGINT, OUT o_fresh BOOLEAN)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    s BIGINT := 0;
    n INT := 0;
    i INT;
    m BIGINT;
    was wallet_journals;
BEGIN
    IF COALESCE(array_length(p_accounts, 1), 0) <> COALESCE(array_length(p_amounts, 1), 0) THEN
        RAISE EXCEPTION 'wallet journal %: accounts and amounts differ in number', p_idem;
    END IF;
    FOR i IN 1 .. COALESCE(array_length(p_amounts, 1), 0) LOOP
        IF p_amounts[i] <> 0 THEN
            s := s + p_amounts[i];
            n := n + 1;
        END IF;
    END LOOP;
    IF n < 2 OR s <> 0 THEN
        RAISE EXCEPTION 'wallet journal % does not balance', p_idem;
    END IF;
    SELECT max(w.merchant_id) INTO m FROM wallet_accounts w WHERE w.id = ANY (p_accounts);
    IF m IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.id = p_branch AND b.merchant_id = m
            AND b.currency = p_currency) THEN
        RAISE EXCEPTION 'wallet journal % of merchant %''s book is not done at one of its stores of %', p_idem, m, p_currency;
    END IF;
    INSERT INTO wallet_journals (kind, idem_key, branch_id, merchant_id, currency, order_id, refund_id, topup_id, cashout_id,
        actor_type, actor_id, approved_by, note, reverses, created_at)
        VALUES (p_kind, p_idem, p_branch, m, p_currency, p_order, p_refund, p_topup, p_cashout, COALESCE(p_actor_type, ''),
            p_actor_id, p_approved, left(COALESCE(p_note, ''), 200), p_reverses, COALESCE(p_at, now()))
        ON CONFLICT (idem_key) DO NOTHING RETURNING id INTO o_id;
    IF o_id IS NULL THEN
        SELECT * INTO was FROM wallet_journals WHERE idem_key = p_idem;
        o_id := was.id;
        o_fresh := false;
        IF was.kind <> p_kind OR was.branch_id IS DISTINCT FROM p_branch OR was.currency <> p_currency OR EXISTS (
            SELECT 1 FROM (SELECT p.account_id AS a, sum(p.amount) AS m FROM wallet_postings p WHERE p.journal_id = was.id GROUP BY 1) x
            FULL JOIN (SELECT t.a, sum(t.m) AS m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 GROUP BY 1) y USING (a)
            WHERE x.m IS DISTINCT FROM y.m) THEN
            RAISE EXCEPTION 'wallet journal % is in the books already (journal %) as another: the same key, not the same kind, store, currency or postings',
                p_idem, was.id;
        END IF;
        RETURN;
    END IF;
    o_fresh := true;
    INSERT INTO wallet_postings (journal_id, account_id, amount)
        SELECT o_id, t.a, t.m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 ORDER BY t.a;
END $$;
-- +goose StatementEnd

-- M1-6. A book's days are closed one after another, each once it has ended.
-- The function took its caller's word for both: a day skipped was never in
-- any closed day, and the next opened from the wrong closing; a day to come,
-- closed, kept every day before it from closing. The first day closed is
-- the book's first (or an empty day before it); every other is the day after
-- the last.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_close_day(p_scope BIGINT, p_day DATE) RETURNS INT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    tz TEXT;
    n INT;
    last DATE;
    first DATE;
BEGIN
    IF p_scope = 0 THEN
        tz := 'UTC';
    ELSIF p_scope < 0 THEN
        SELECT timezone INTO tz FROM merchant_wallets WHERE merchant_id = -p_scope ORDER BY created_at, currency LIMIT 1;
    ELSE
        SELECT timezone INTO tz FROM branches WHERE id = p_scope;
    END IF;
    SELECT day INTO last FROM wallet_days_closed WHERE scope_id = p_scope;
    IF last >= p_day THEN
        RETURN 0;
    END IF;
    IF p_day >= (now() AT TIME ZONE COALESCE(tz, 'UTC'))::date THEN
        RAISE EXCEPTION 'wallet day % of book % has not ended', p_day, p_scope;
    END IF;
    IF last IS NOT NULL THEN
        IF p_day <> last + 1 THEN
            RAISE EXCEPTION 'wallet day % of book %: the day after the last one closed (%) is closed first', p_day, p_scope, last;
        END IF;
    ELSE
        SELECT min((j.created_at AT TIME ZONE tz)::date) INTO first FROM wallet_accounts w
            JOIN wallet_postings p ON p.account_id = w.id JOIN wallet_journals j ON j.id = p.journal_id
            WHERE w.scope_id = p_scope;
        IF first < p_day THEN
            RAISE EXCEPTION 'wallet day % of book %: its first day (%) is closed first', p_day, p_scope, first;
        END IF;
    END IF;
    INSERT INTO wallet_daily_balances (account_id, day, opening, credits, debits, closing, postings)
    SELECT w.id, p_day, COALESCE(prev.closing, 0), COALESCE(mv.credits, 0), COALESCE(mv.debits, 0),
        COALESCE(prev.closing, 0) + COALESCE(mv.credits, 0) - COALESCE(mv.debits, 0), COALESCE(mv.n, 0)
    FROM wallet_accounts w
    LEFT JOIN LATERAL (SELECT d.closing FROM wallet_daily_balances d WHERE d.account_id = w.id AND d.day < p_day
        ORDER BY d.day DESC LIMIT 1) prev ON true
    LEFT JOIN LATERAL (SELECT sum(p.amount) FILTER (WHERE p.amount > 0) AS credits,
            -sum(p.amount) FILTER (WHERE p.amount < 0) AS debits, count(*) AS n
        FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
        WHERE p.account_id = w.id AND (j.created_at AT TIME ZONE tz)::date = p_day) mv ON true
    WHERE w.scope_id = p_scope AND (mv.n > 0 OR prev.closing IS NOT NULL);
    GET DIAGNOSTICS n = ROW_COUNT;
    INSERT INTO wallet_days_closed (scope_id, day) VALUES (p_scope, p_day)
        ON CONFLICT (scope_id) DO UPDATE SET day = EXCLUDED.day, closed_at = now();
    RETURN n;
END $$;
-- +goose StatementEnd

-- +goose Down
-- the functions as 00239 left them
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_close_day(p_scope BIGINT, p_day DATE) RETURNS INT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    tz TEXT;
    n INT;
BEGIN
    IF p_scope = 0 THEN
        tz := 'UTC';
    ELSIF p_scope < 0 THEN
        SELECT timezone INTO tz FROM merchant_wallets WHERE merchant_id = -p_scope ORDER BY created_at, currency LIMIT 1;
    ELSE
        SELECT timezone INTO tz FROM branches WHERE id = p_scope;
    END IF;
    IF EXISTS (SELECT 1 FROM wallet_days_closed WHERE scope_id = p_scope AND day >= p_day) THEN
        RETURN 0;
    END IF;
    INSERT INTO wallet_daily_balances (account_id, day, opening, credits, debits, closing, postings)
    SELECT w.id, p_day, COALESCE(prev.closing, 0), COALESCE(mv.credits, 0), COALESCE(mv.debits, 0),
        COALESCE(prev.closing, 0) + COALESCE(mv.credits, 0) - COALESCE(mv.debits, 0), COALESCE(mv.n, 0)
    FROM wallet_accounts w
    LEFT JOIN LATERAL (SELECT d.closing FROM wallet_daily_balances d WHERE d.account_id = w.id AND d.day < p_day
        ORDER BY d.day DESC LIMIT 1) prev ON true
    LEFT JOIN LATERAL (SELECT sum(p.amount) FILTER (WHERE p.amount > 0) AS credits,
            -sum(p.amount) FILTER (WHERE p.amount < 0) AS debits, count(*) AS n
        FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
        WHERE p.account_id = w.id AND (j.created_at AT TIME ZONE tz)::date = p_day) mv ON true
    WHERE w.scope_id = p_scope AND (mv.n > 0 OR prev.closing IS NOT NULL);
    GET DIAGNOSTICS n = ROW_COUNT;
    INSERT INTO wallet_days_closed (scope_id, day) VALUES (p_scope, p_day)
        ON CONFLICT (scope_id) DO UPDATE SET day = EXCLUDED.day, closed_at = now();
    RETURN n;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_post_journal(p_kind TEXT, p_idem TEXT, p_branch BIGINT, p_currency TEXT, p_order BIGINT,
    p_refund BIGINT, p_topup BIGINT, p_cashout BIGINT, p_actor_type TEXT, p_actor_id BIGINT, p_approved BIGINT,
    p_note TEXT, p_reverses BIGINT, p_accounts BIGINT[], p_amounts BIGINT[], p_at TIMESTAMPTZ DEFAULT NULL,
    OUT o_id BIGINT, OUT o_fresh BOOLEAN)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    s BIGINT := 0;
    n INT := 0;
    i INT;
    m BIGINT;
BEGIN
    IF COALESCE(array_length(p_accounts, 1), 0) <> COALESCE(array_length(p_amounts, 1), 0) THEN
        RAISE EXCEPTION 'wallet journal %: accounts and amounts differ in number', p_idem;
    END IF;
    FOR i IN 1 .. COALESCE(array_length(p_amounts, 1), 0) LOOP
        IF p_amounts[i] <> 0 THEN
            s := s + p_amounts[i];
            n := n + 1;
        END IF;
    END LOOP;
    IF n < 2 OR s <> 0 THEN
        RAISE EXCEPTION 'wallet journal % does not balance', p_idem;
    END IF;
    SELECT max(w.merchant_id) INTO m FROM wallet_accounts w WHERE w.id = ANY (p_accounts);
    IF m IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.id = p_branch AND b.merchant_id = m
            AND b.currency = p_currency) THEN
        RAISE EXCEPTION 'wallet journal % of merchant %''s book is not done at one of its stores of %', p_idem, m, p_currency;
    END IF;
    INSERT INTO wallet_journals (kind, idem_key, branch_id, merchant_id, currency, order_id, refund_id, topup_id, cashout_id,
        actor_type, actor_id, approved_by, note, reverses, created_at)
        VALUES (p_kind, p_idem, p_branch, m, p_currency, p_order, p_refund, p_topup, p_cashout, COALESCE(p_actor_type, ''),
            p_actor_id, p_approved, left(COALESCE(p_note, ''), 200), p_reverses, COALESCE(p_at, now()))
        ON CONFLICT (idem_key) DO NOTHING RETURNING id INTO o_id;
    IF o_id IS NULL THEN
        SELECT id INTO o_id FROM wallet_journals WHERE idem_key = p_idem;
        o_fresh := false;
        RETURN;
    END IF;
    o_fresh := true;
    INSERT INTO wallet_postings (journal_id, account_id, amount)
        SELECT o_id, t.a, t.m FROM unnest(p_accounts, p_amounts) AS t(a, m) WHERE t.m <> 0 ORDER BY t.a;
END $$;
-- +goose StatementEnd
DROP TRIGGER wallet_account_head ON wallet_accounts;
DROP FUNCTION wallet_account_head();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_balance_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
        AND pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'a wallet balance only changes by a posting';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.branch_id IS DISTINCT FROM OLD.branch_id OR NEW.currency <> OLD.currency
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id
        OR NEW.supplier_id IS DISTINCT FROM OLD.supplier_id OR NEW.merchant_id IS DISTINCT FROM OLD.merchant_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_frozen_own;
ALTER TABLE wallet_accounts DROP COLUMN frozen_own;
