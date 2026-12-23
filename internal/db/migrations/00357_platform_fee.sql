-- +goose Up
-- 平台服务费，第一批：计费和记账 (docs/PLATFORM_FEE_DESIGN.md §4.1–4.5, §9;
-- rules FW1–FW11 of docs/PRICING_CHECK.md, W63, W64, W68 of
-- docs/BALANCE_CHECK.md). An order placed in the mall owes the platform 5% of
-- what the store sold on it, one placed on the store's own page 0.5%; the
-- store owes it from the moment the order is completed and pays later. This
-- batch only keeps the books: nothing is locked for what is owed yet.

-- The rates (§4.4), only ever added to: the one that counts for an order is
-- the merchant's own (while it lasts), else its country's, else the
-- platform's, each the row that began last. A row without a rate ends an own
-- or a country's rate from then on; a row called off never began. The most
-- one order is charged (cap) is in one currency's money, so it counts only
-- for orders in that currency.
CREATE TABLE fee_rates (
    id           BIGSERIAL PRIMARY KEY,
    scope        TEXT NOT NULL CHECK (scope IN ('default', 'country', 'merchant')),
    country      TEXT NOT NULL DEFAULT '' CHECK (country ~ '^([A-Z]{2})?$'),
    merchant_id  BIGINT REFERENCES merchants(id),
    kind         TEXT NOT NULL CHECK (kind IN ('goods', 'service', 'parcel')),
    source       TEXT NOT NULL CHECK (source IN ('mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform')),
    rate_bp      INT CHECK (rate_bp BETWEEN 0 AND 10000),
    cap          BIGINT NOT NULL DEFAULT 0 CHECK (cap >= 0),
    cap_currency TEXT NOT NULL DEFAULT '',
    starts_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    ends_at      TIMESTAMPTZ,
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    cancelled_at TIMESTAMPTZ,
    cancelled_by BIGINT,
    CONSTRAINT fee_rates_scope CHECK ((scope = 'country') = (country <> '') AND (scope = 'merchant') = (merchant_id IS NOT NULL)),
    CONSTRAINT fee_rates_cap CHECK ((cap = 0) = (cap_currency = '') AND (rate_bp IS NOT NULL OR cap = 0)),
    CONSTRAINT fee_rates_span CHECK (ends_at IS NULL OR (ends_at > starts_at AND rate_bp IS NOT NULL))
);
CREATE INDEX fee_rates_key ON fee_rates (scope, country, COALESCE(merchant_id, 0), kind, source, starts_at DESC, id DESC)
    WHERE cancelled_at IS NULL;

-- A rate is never rewritten (FW2: an order keeps the rate it was placed
-- under, and the row it names says what that was): only called off before
-- it begins.
-- +goose StatementBegin
CREATE FUNCTION fee_rates_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'a platform fee rate is never deleted';
    END IF;
    IF (to_jsonb(NEW) - 'cancelled_at' - 'cancelled_by') <> (to_jsonb(OLD) - 'cancelled_at' - 'cancelled_by')
        OR OLD.cancelled_at IS NOT NULL OR OLD.starts_at <= now() THEN
        RAISE EXCEPTION 'a platform fee rate is only called off before it begins';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fee_rates_keep BEFORE UPDATE OR DELETE ON fee_rates FOR EACH ROW EXECUTE FUNCTION fee_rates_keep();

-- fee_rate_at: the rate for an order of p_kind from p_source at a store of
-- p_merchant in p_country at p_at, as one row (no row: no rate was ever set,
-- nothing is charged).
-- +goose StatementBegin
CREATE FUNCTION fee_rate_at(p_merchant BIGINT, p_country TEXT, p_kind TEXT, p_source TEXT, p_at TIMESTAMPTZ)
    RETURNS SETOF fee_rates LANGUAGE sql STABLE AS $$
    SELECT r.* FROM (VALUES (1, 'merchant'), (2, 'country'), (3, 'default')) s(n, scope)
    CROSS JOIN LATERAL (SELECT f.* FROM fee_rates f
        WHERE f.scope = s.scope AND f.kind = p_kind AND f.source = p_source AND f.cancelled_at IS NULL AND f.starts_at <= p_at
            AND CASE s.scope WHEN 'merchant' THEN f.merchant_id = p_merchant WHEN 'country' THEN f.country = upper(p_country)
                ELSE true END
        ORDER BY f.starts_at DESC, f.id DESC LIMIT 1) r
    WHERE r.rate_bp IS NOT NULL AND (r.ends_at IS NULL OR r.ends_at > p_at)
    ORDER BY s.n LIMIT 1
$$;
-- +goose StatementEnd

-- The platform's own rates to begin with (§4.1): the mall 5%, the store's
-- own page 0.5%, whatever is ordered. Orders the staff enter, tables and
-- delivery platforms have no row: 0 until the platform sets one.
INSERT INTO fee_rates (scope, kind, source, rate_bp, note)
    SELECT 'default', k, s.source, s.rate_bp, '初始费率'
    FROM unnest(ARRAY['goods', 'service', 'parcel']) k, (VALUES ('mall', 500), ('web', 50)) s(source, rate_bp);

-- An order's platform fee (§4.3). Written when the order is placed: where it
-- was ordered (FW1; a shipment's own page or the mall is kept here, its
-- order_type says web either way), and the rate and cap that counted then
-- (FW2). When the order is completed base is what the store sold on it,
-- worked out both ways (FW3 base_paid, FW4 base), and fee = charged is
-- booked (fee_charge). A refund by dish keeps refund_base, what the order
-- comes to without everything given back, completed or not; after the order
-- was completed it also books what the fee went down by (fee_return,
-- order_fee_returns). fee is what the order owes now: charged − returned.
CREATE TABLE order_fees (
    order_id    BIGINT PRIMARY KEY REFERENCES orders(id),
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    currency    TEXT NOT NULL,
    kind        TEXT NOT NULL,
    source      TEXT NOT NULL CHECK (source IN ('mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform')),
    rate_bp     INT NOT NULL DEFAULT 0 CHECK (rate_bp BETWEEN 0 AND 10000),
    cap         BIGINT NOT NULL DEFAULT 0 CHECK (cap >= 0),
    rate_id     BIGINT REFERENCES fee_rates(id),
    base        BIGINT NOT NULL DEFAULT 0 CHECK (base >= 0),
    base_paid   BIGINT NOT NULL DEFAULT 0 CHECK (base_paid >= 0),
    fee         BIGINT NOT NULL DEFAULT 0 CHECK (fee >= 0),
    charged     BIGINT NOT NULL DEFAULT 0 CHECK (charged >= 0),
    returned    BIGINT NOT NULL DEFAULT 0 CHECK (returned >= 0),
    charged_at  TIMESTAMPTZ,
    refund_base BIGINT CHECK (refund_base >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT order_fees_sum CHECK (fee = charged - returned),
    CONSTRAINT order_fees_charged CHECK (charged_at IS NOT NULL OR (charged = 0 AND base = 0 AND base_paid = 0)),
    CONSTRAINT order_fees_rate CHECK (rate_bp > 0 OR (charged = 0 AND cap = 0))
);
-- What each refund by dish after the order was completed left of its fee
-- (FW7): the base the order comes to without everything given back so far,
-- and the fee before and after; what went down is booked as a fee_return.
CREATE TABLE order_fee_returns (
    refund_id  BIGINT PRIMARY KEY REFERENCES order_refunds(id),
    order_id   BIGINT NOT NULL REFERENCES order_fees(order_id),
    base       BIGINT NOT NULL CHECK (base >= 0),
    fee_before BIGINT NOT NULL,
    fee_after  BIGINT NOT NULL CHECK (fee_after >= 0 AND fee_after <= fee_before),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX order_fee_returns_order ON order_fee_returns (order_id);
CREATE INDEX order_fees_merchant ON order_fees (merchant_id, currency, charged_at DESC) WHERE charged_at IS NOT NULL;
CREATE INDEX order_fees_branch ON order_fees (branch_id, charged_at DESC) WHERE charged_at IS NOT NULL;

-- ---- the books (BALANCE_CHECK.md §2) ----
-- A merchant's platform fees are a book of the merchant's (W47, W48), one
-- per currency: fee_due is what it owes the platform (above 0) or has paid
-- ahead (below), fee_charged what was charged less what was given back
-- (≤ 0). fee_charge books a completed order's fee (fee_due +x, fee_charged
-- −x), fee_return what a refund afterwards took off it (the other way).
-- Paying, offsetting and waiving come with the next batch.
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['fee_due', 'fee_charged']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['fee_charge', 'fee_return']))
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
-- the fee accounts are a merchant's only, never a store's or the platform's
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_scope,
    ADD CONSTRAINT wallet_accounts_scope CHECK ((left(kind, 9) = 'platform_') = (branch_id IS NULL AND merchant_id IS NULL)
        AND (branch_id IS NULL OR merchant_id IS NULL)
        AND (merchant_id IS NULL OR kind IN ('store_credit', 'store_refund', 'store_sales', 'stored_principal', 'stored_bonus',
            'store_topup', 'store_bonus', 'store_stored_sales', 'store_cashout', 'store_clawback', 'store_bonus_void', 'store_merge',
            'store_change', 'fee_due', 'fee_charged'))
        AND (left(kind, 4) <> 'fee_' OR merchant_id IS NOT NULL));
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('fee_charge', 'fee_due', false), ('fee_charge', 'fee_charged', false),
    ('fee_return', 'fee_due', false), ('fee_return', 'fee_charged', false)
    ON CONFLICT DO NOTHING;

-- The time zone a merchant's book closes its days in. Until now a merchant
-- had a book only once its stores shared one wallet, and its days closed in
-- that wallet's zone (merchant_wallets). A merchant that only owes platform
-- fees has no such row: the zone is written down here when its first fee
-- account is opened, and stays (a book's closed days are never moved). A
-- book with a row here closes by it, whatever wallets come later.
CREATE TABLE wallet_books (
    scope_id   BIGINT PRIMARY KEY CHECK (scope_id < 0),
    timezone   TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementBegin
CREATE FUNCTION wallet_books_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'a book keeps the time zone its days close in';
END $$;
-- +goose StatementEnd
CREATE TRIGGER wallet_books_keep BEFORE UPDATE OR DELETE ON wallet_books FOR EACH ROW EXECUTE FUNCTION wallet_books_keep();

-- +goose StatementBegin
CREATE FUNCTION wallet_book_tz(p_scope BIGINT) RETURNS TEXT LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN p_scope = 0 THEN 'UTC'
        WHEN p_scope < 0 THEN COALESCE((SELECT k.timezone FROM wallet_books k WHERE k.scope_id = p_scope),
            (SELECT mw.timezone FROM merchant_wallets mw WHERE mw.merchant_id = -p_scope ORDER BY mw.created_at, mw.currency LIMIT 1))
        ELSE (SELECT b.timezone FROM branches b WHERE b.id = p_scope) END
$$;
-- +goose StatementEnd

-- wallet_close_day as 00264 left it, the book's zone read by wallet_book_tz.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_close_day(p_scope BIGINT, p_day DATE) RETURNS INT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    tz TEXT;
    n INT;
    last DATE;
    first DATE;
BEGIN
    tz := wallet_book_tz(p_scope);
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

-- A journal of a merchant's book is done at one of the merchant's stores of
-- its currency (W47). A platform fee follows its order's money (FW6): the
-- journal is done at the order's store, in the order's currency, also when
-- the store has moved country since and keeps another money now. For the
-- fee kinds only whose store it is is asked. The rest of the function is as
-- it was (00264).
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
            AND (b.currency = p_currency OR starts_with(p_kind, 'fee_'))) THEN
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

-- +goose Down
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
DROP FUNCTION wallet_book_tz(BIGINT);
DROP TABLE wallet_books;
DROP FUNCTION wallet_books_keep();
DROP TABLE order_fee_returns;
DROP TABLE order_fees;
DROP FUNCTION fee_rate_at(BIGINT, TEXT, TEXT, TEXT, TIMESTAMPTZ);
DROP TABLE fee_rates;
DROP FUNCTION fee_rates_keep();
-- The books keep their journals (they are never deleted, W68), so the fee
-- kinds stay in the lists of kinds and in the rules.
