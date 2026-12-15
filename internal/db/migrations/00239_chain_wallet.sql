-- +goose Up
-- The chain's one wallet (连锁店第五批上, docs/CHAIN_DESIGN.md §9.2, §17.3,
-- §24.17; rules W47–W49, W51 of docs/BALANCE_CHECK.md).
--
-- The books have had two kinds of book: a store's (accounts with branch_id)
-- and the platform's (neither). A third is the merchant's: accounts with
-- merchant_id and no branch_id, for the balances a customer holds at every
-- store of the merchant in one currency when the boss picks "全连锁通用".
-- Only the kinds of the refund balance and stored value go there; session
-- cards, the staff's and the suppliers' books stay at each store. A journal
-- in a merchant's book still names the store that did it (branch_id, 办理门店)
-- and also the book (merchant_id).

-- ---- the merchant's choice, per currency ----
CREATE TABLE merchant_wallets (
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    mode         TEXT NOT NULL CHECK (mode IN ('store', 'chain')),
    -- the merchant's books close their days in this time zone (the first
    -- store's when the wallet was first set)
    timezone     TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, currency)
);
-- Each change of mode. after_journal: every wallet journal of the merchant's
-- stores in this currency with a greater id is under the new mode (W49);
-- the merge's own journals come after it.
CREATE TABLE merchant_wallet_moves (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    currency      TEXT NOT NULL CHECK (length(currency) = 3),
    mode          TEXT NOT NULL CHECK (mode IN ('store', 'chain')),
    after_journal BIGINT NOT NULL,
    idem_key      TEXT NOT NULL UNIQUE CHECK (length(idem_key) BETWEEN 1 AND 200),
    customers     INT NOT NULL DEFAULT 0,
    moved         BIGINT NOT NULL DEFAULT 0,
    by_user       BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX merchant_wallet_moves_merchant ON merchant_wallet_moves (merchant_id, currency, after_journal);

-- ---- accounts and journals in a merchant's book ----
ALTER TABLE wallet_accounts ADD COLUMN merchant_id BIGINT REFERENCES merchants(id);
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge')));
-- scope_id: the book (a store's id, 0 the platform, minus a merchant's id)
ALTER TABLE wallet_accounts ADD COLUMN scope_id BIGINT GENERATED ALWAYS AS
    (CASE WHEN merchant_id IS NOT NULL THEN -merchant_id ELSE COALESCE(branch_id, 0) END) STORED;
DROP INDEX wallet_accounts_key;
CREATE UNIQUE INDEX wallet_accounts_key ON wallet_accounts (kind, COALESCE(branch_id, 0), COALESCE(merchant_id, 0),
    COALESCE(customer_id, 0), COALESCE(staff_user_id, 0), COALESCE(supplier_id, 0), currency);
CREATE INDEX wallet_accounts_merchant ON wallet_accounts (merchant_id, currency) WHERE merchant_id IS NOT NULL;

ALTER TABLE wallet_journals ADD COLUMN merchant_id BIGINT REFERENCES merchants(id);
ALTER TABLE wallet_journals ADD CONSTRAINT wallet_journals_book CHECK (merchant_id IS NULL OR branch_id IS NOT NULL);
CREATE INDEX wallet_journals_merchant ON wallet_journals (merchant_id) WHERE merchant_id IS NOT NULL;

-- store_merge: what moved between a store's book and its merchant's when the
-- wallets were put together (merge_out at the store, merge_in at the
-- merchant's), so each book still adds up to 0 (W48).
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_merge']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['merge_out', 'merge_in']))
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
    ('merge_out', 'store_credit', false), ('merge_out', 'stored_principal', false), ('merge_out', 'stored_bonus', false),
    ('merge_out', 'store_merge', false),
    ('merge_in', 'store_credit', false), ('merge_in', 'stored_principal', false), ('merge_in', 'stored_bonus', false),
    ('merge_in', 'store_merge', false);

-- One row per customer and store whose balances went into the merchant's
-- wallet: what moved, and the bonus the store had given the customer since
-- the customer's last payback there (and the principal topped up), which a
-- payback from the merchant's wallet still counts (W14 across the merge, W51).
CREATE TABLE wallet_merges (
    id           BIGSERIAL PRIMARY KEY,
    move_id      BIGINT NOT NULL REFERENCES merchant_wallet_moves(id),
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    customer_id  BIGINT NOT NULL REFERENCES customers(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    credit       BIGINT NOT NULL CHECK (credit >= 0),
    principal    BIGINT NOT NULL CHECK (principal >= 0),
    bonus        BIGINT NOT NULL CHECK (bonus >= 0),
    bonus_given  BIGINT NOT NULL CHECK (bonus_given >= 0),
    topped_up    BIGINT NOT NULL CHECK (topped_up >= 0),
    out_journal  BIGINT NOT NULL REFERENCES wallet_journals(id),
    in_journal   BIGINT NOT NULL REFERENCES wallet_journals(id),
    UNIQUE (move_id, branch_id, customer_id)
);
CREATE INDEX wallet_merges_customer ON wallet_merges (customer_id, merchant_id, currency);
-- what moved stays as it was written (W51 reads it), and so does each change
-- of mode but for its totals, written once the merge is done
CREATE TRIGGER wallet_merges_frozen BEFORE UPDATE OR DELETE ON wallet_merges
    FOR EACH ROW EXECUTE FUNCTION wallet_frozen_rows();
-- +goose StatementBegin
CREATE FUNCTION merchant_wallet_moves_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR NEW.merchant_id <> OLD.merchant_id OR NEW.currency <> OLD.currency OR NEW.mode <> OLD.mode
        OR NEW.after_journal <> OLD.after_journal OR NEW.idem_key <> OLD.idem_key OR NEW.created_at <> OLD.created_at
        OR NEW.by_user IS DISTINCT FROM OLD.by_user THEN
        RAISE EXCEPTION 'merchant_wallet_moves keeps each change as it was made';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER merchant_wallet_moves_kept BEFORE UPDATE OR DELETE ON merchant_wallet_moves
    FOR EACH ROW EXECUTE FUNCTION merchant_wallet_moves_kept();

-- The hash of a posting also covers its journal's book; it is left out
-- while empty, so the chains written before stay as they are.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_posting_hash(prev BYTEA, seq BIGINT, journal_id BIGINT, account_id BIGINT, amount BIGINT,
    after BIGINT, j wallet_journals) RETURNS BYTEA LANGUAGE sql STABLE AS $$
    SELECT sha256(convert_to(concat_ws('|', COALESCE(encode(prev, 'hex'), ''), seq, journal_id, account_id, amount, after,
        j.kind, j.idem_key, COALESCE(j.branch_id, 0), j.currency, COALESCE(j.order_id, 0), COALESCE(j.refund_id, 0),
        COALESCE(j.topup_id, 0), COALESCE(j.cashout_id, 0), COALESCE(j.reverses, 0), j.actor_type,
        COALESCE(j.actor_id, 0), COALESCE(j.approved_by, 0), j.note, j.merchant_id), 'UTF8'))
$$;
-- +goose StatementEnd

-- A posting's account is in its journal's book: the merchant's for a
-- journal of a merchant's book, else the journal's store (or the platform).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    j wallet_journals;
    a wallet_accounts;
BEGIN
    SELECT * INTO j FROM wallet_journals WHERE id = NEW.journal_id;
    SELECT * INTO a FROM wallet_accounts WHERE id = NEW.account_id FOR UPDATE;
    IF j.currency IS DISTINCT FROM a.currency THEN
        RAISE EXCEPTION 'wallet posting currency % does not match its journal %', a.currency, j.currency;
    END IF;
    IF a.merchant_id IS NOT NULL THEN
        IF j.merchant_id IS DISTINCT FROM a.merchant_id THEN
            RAISE EXCEPTION 'wallet posting on account % of a merchant''s book that is not journal %''s', a.id, j.id;
        END IF;
    ELSIF j.merchant_id IS NOT NULL OR j.branch_id IS DISTINCT FROM a.branch_id THEN
        RAISE EXCEPTION 'wallet posting on account % of another store than journal %', a.id, j.id;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM wallet_journal_rules r WHERE r.journal_kind = j.kind AND r.account_kind = a.kind AND NOT r.legacy) THEN
        RAISE EXCEPTION 'a % journal may not post to a % account', j.kind, a.kind;
    END IF;
    NEW.balance_after := a.balance + NEW.amount;
    NEW.seq := a.posting_seq + 1;
    NEW.hash := wallet_posting_hash(a.last_hash, NEW.seq, NEW.journal_id, NEW.account_id, NEW.amount, NEW.balance_after, j);
    UPDATE wallet_accounts SET balance = NEW.balance_after, posting_seq = NEW.seq, last_hash = NEW.hash, updated_at = now()
        WHERE id = NEW.account_id;
    RETURN NEW;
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
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id
        OR NEW.supplier_id IS DISTINCT FROM OLD.supplier_id OR NEW.merchant_id IS DISTINCT FROM OLD.merchant_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- The one way in now also writes the journal's book: the merchant whose
-- accounts it posts to, if any. A journal of a merchant's book is done at
-- one of the merchant's stores of its currency (W47).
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

-- A merchant's book closes its days as its own scope (minus the merchant's
-- id), in the time zone of its wallet.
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

-- +goose Down
-- The books only move forward: once a merchant's book holds a posting it
-- cannot be taken back. With none, the columns and kinds go.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM wallet_journals WHERE merchant_id IS NOT NULL OR kind IN ('merge_out', 'merge_in')) THEN
        RAISE EXCEPTION '00239 cannot be undone: a merchant''s book has postings; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_close_day(p_scope BIGINT, p_day DATE) RETURNS INT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    tz TEXT;
    n INT;
BEGIN
    IF p_scope = 0 THEN
        tz := 'UTC';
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
    WHERE COALESCE(w.branch_id, 0) = p_scope AND (mv.n > 0 OR prev.closing IS NOT NULL);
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
    INSERT INTO wallet_journals (kind, idem_key, branch_id, currency, order_id, refund_id, topup_id, cashout_id,
        actor_type, actor_id, approved_by, note, reverses, created_at)
        VALUES (p_kind, p_idem, p_branch, p_currency, p_order, p_refund, p_topup, p_cashout, COALESCE(p_actor_type, ''),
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
DROP TABLE wallet_merges;
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('merge_out', 'merge_in');
-- (the accounts of the merchants' books and of the merges hold no posting,
-- as checked above: they are the only wallet accounts ever deleted, and the
-- trigger that keeps accounts steps aside for it. Left on, it refused this
-- with "wallet_accounts is append-only" although nothing was posted;
-- review 5b80f72 M3-6)
ALTER TABLE wallet_accounts DISABLE TRIGGER wallet_accounts_kept;
DELETE FROM wallet_accounts WHERE kind = 'store_merge' OR merchant_id IS NOT NULL;
ALTER TABLE wallet_accounts ENABLE TRIGGER wallet_accounts_kept;
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_merge']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['merge_out', 'merge_in']))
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
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id
        OR NEW.supplier_id IS DISTINCT FROM OLD.supplier_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_post() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    j wallet_journals;
    a wallet_accounts;
BEGIN
    SELECT * INTO j FROM wallet_journals WHERE id = NEW.journal_id;
    SELECT * INTO a FROM wallet_accounts WHERE id = NEW.account_id FOR UPDATE;
    IF j.currency IS DISTINCT FROM a.currency THEN
        RAISE EXCEPTION 'wallet posting currency % does not match its journal %', a.currency, j.currency;
    END IF;
    IF j.branch_id IS DISTINCT FROM a.branch_id THEN
        RAISE EXCEPTION 'wallet posting on account % of another store than journal %', a.id, j.id;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM wallet_journal_rules r WHERE r.journal_kind = j.kind AND r.account_kind = a.kind AND NOT r.legacy) THEN
        RAISE EXCEPTION 'a % journal may not post to a % account', j.kind, a.kind;
    END IF;
    NEW.balance_after := a.balance + NEW.amount;
    NEW.seq := a.posting_seq + 1;
    NEW.hash := wallet_posting_hash(a.last_hash, NEW.seq, NEW.journal_id, NEW.account_id, NEW.amount, NEW.balance_after, j);
    UPDATE wallet_accounts SET balance = NEW.balance_after, posting_seq = NEW.seq, last_hash = NEW.hash, updated_at = now()
        WHERE id = NEW.account_id;
    RETURN NEW;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_posting_hash(prev BYTEA, seq BIGINT, journal_id BIGINT, account_id BIGINT, amount BIGINT,
    after BIGINT, j wallet_journals) RETURNS BYTEA LANGUAGE sql STABLE AS $$
    SELECT sha256(convert_to(concat_ws('|', COALESCE(encode(prev, 'hex'), ''), seq, journal_id, account_id, amount, after,
        j.kind, j.idem_key, COALESCE(j.branch_id, 0), j.currency, COALESCE(j.order_id, 0), COALESCE(j.refund_id, 0),
        COALESCE(j.topup_id, 0), COALESCE(j.cashout_id, 0), COALESCE(j.reverses, 0), j.actor_type,
        COALESCE(j.actor_id, 0), COALESCE(j.approved_by, 0), j.note), 'UTF8'))
$$;
-- +goose StatementEnd
DROP INDEX wallet_journals_merchant;
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_book;
ALTER TABLE wallet_journals DROP COLUMN merchant_id;
DROP INDEX wallet_accounts_merchant;
DROP INDEX wallet_accounts_key;
CREATE UNIQUE INDEX wallet_accounts_key ON wallet_accounts (kind, COALESCE(branch_id, 0), COALESCE(customer_id, 0),
    COALESCE(staff_user_id, 0), COALESCE(supplier_id, 0), currency);
ALTER TABLE wallet_accounts DROP COLUMN scope_id;
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL));
ALTER TABLE wallet_accounts DROP COLUMN merchant_id;
DROP TABLE merchant_wallet_moves;
DROP FUNCTION merchant_wallet_moves_kept();
DROP TABLE merchant_wallets;
