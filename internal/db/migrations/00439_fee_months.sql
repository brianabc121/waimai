-- +goose Up
-- 平台服务费和余额流水少算重复的（docs/RECOMPUTE_DESIGN.md CF5、CF9、CF10）

-- 一个商户某段时间的凭证（服务费页“本月”、月账单、商户欠费列表、按日期看明细）：以前只按商户找，再把它的全部历史翻一遍
DROP INDEX wallet_journals_merchant;
CREATE INDEX wallet_journals_merchant ON wallet_journals (merchant_id, created_at) WHERE merchant_id IS NOT NULL;
-- 平台看全部店铺某几天的流水
CREATE INDEX wallet_journals_created ON wallet_journals (created_at);

-- 过完的月份的服务费月账单存下来（CF9）：账本只加不改，按入账时间算月份，过完就不会再变。
-- 一行是“账本 × 月 × 凭证种类 × 订单来源”；页面读它，只现算之后的月份。每晚验算（stored_faults 的 fee_month）。
CREATE TABLE fee_months (
    account_id BIGINT NOT NULL REFERENCES wallet_accounts (id), -- 商户的 fee_due 账户
    month      DATE NOT NULL CHECK (EXTRACT(day FROM month) = 1),
    kind       TEXT NOT NULL,
    source     TEXT NOT NULL DEFAULT '', -- 只有 fee_charge 分来源
    lines      INT NOT NULL CHECK (lines > 0),
    amount     BIGINT NOT NULL,
    PRIMARY KEY (account_id, month, kind, source)
);
-- 每本账存到哪个月（那个月和以前的都存好了，没有动过的月份没有行）
CREATE TABLE fee_months_closed (
    account_id BIGINT PRIMARY KEY REFERENCES wallet_accounts (id),
    month      DATE NOT NULL CHECK (EXTRACT(day FROM month) = 1),
    closed_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- wallet_close_day 和 00359 的一样，只是这一天的流水从这本账那几天的凭证找，不再把每个账户从第一笔翻起。
-- （凭证和账户同一本账由 wallet_post 保证：门店的账户只收这家店的凭证，商户的账户只收这个商户的。）
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_close_day(p_scope BIGINT, p_day DATE) RETURNS INT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    tz TEXT;
    n INT;
    last DATE;
    first DATE;
    since TIMESTAMPTZ := (p_day - 1)::timestamp AT TIME ZONE 'UTC'; -- 不管哪个时区，这一天都在里面
    until TIMESTAMPTZ := (p_day + 2)::timestamp AT TIME ZONE 'UTC';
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
    WITH j AS MATERIALIZED (
        SELECT x.id, x.created_at FROM wallet_journals x
            WHERE p_scope > 0 AND x.branch_id = p_scope AND x.merchant_id IS NULL AND x.created_at >= since AND x.created_at < until
        UNION ALL SELECT x.id, x.created_at FROM wallet_journals x
            WHERE p_scope < 0 AND x.merchant_id = -p_scope AND x.created_at >= since AND x.created_at < until
        UNION ALL SELECT x.id, x.created_at FROM wallet_journals x
            WHERE p_scope = 0 AND x.branch_id IS NULL AND x.merchant_id IS NULL AND x.created_at >= since AND x.created_at < until),
    mv AS MATERIALIZED (
        SELECT p.account_id, sum(p.amount) FILTER (WHERE p.amount > 0) AS credits,
            -sum(p.amount) FILTER (WHERE p.amount < 0) AS debits, count(*) AS n
        FROM j JOIN wallet_postings p ON p.journal_id = j.id
        WHERE (j.created_at AT TIME ZONE tz)::date = p_day GROUP BY 1)
    SELECT w.id, p_day, COALESCE(prev.closing, 0), COALESCE(mv.credits, 0), COALESCE(mv.debits, 0),
        COALESCE(prev.closing, 0) + COALESCE(mv.credits, 0) - COALESCE(mv.debits, 0), COALESCE(mv.n, 0)
    FROM wallet_accounts w
    LEFT JOIN LATERAL (SELECT d.closing FROM wallet_daily_balances d WHERE d.account_id = w.id AND d.day < p_day
        ORDER BY d.day DESC LIMIT 1) prev ON true
    LEFT JOIN mv ON mv.account_id = w.id
    WHERE w.scope_id = p_scope AND (mv.n > 0 OR prev.closing IS NOT NULL);
    GET DIAGNOSTICS n = ROW_COUNT;
    INSERT INTO wallet_days_closed (scope_id, day) VALUES (p_scope, p_day)
        ON CONFLICT (scope_id) DO UPDATE SET day = EXCLUDED.day, closed_at = now();
    RETURN n;
END $$;
-- +goose StatementEnd

-- wallet_chain_breaks 和 00085 的一样，只是查新写的那些（p_since > 0，每小时一次）时，账户的笔数看最后一笔的编号，
-- 不再把账户的全部明细数一遍：新写的每一笔都查过“前一笔在不在”。每天那次（p_since = 0）照旧从第一笔数。
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_chain_breaks(p_since BIGINT) RETURNS TABLE (b_account BIGINT, b_seq BIGINT, b_problem TEXT)
LANGUAGE plpgsql STABLE AS $$
DECLARE
    p RECORD;
    q RECORD;
    a RECORD;
    j wallet_journals;
    prev BYTEA;
    prevbal BIGINT;
BEGIN
    FOR p IN SELECT * FROM wallet_postings WHERE id > p_since ORDER BY account_id, seq LOOP
        IF p.seq = 1 THEN
            prev := NULL;
            prevbal := 0;
        ELSE
            SELECT hash, balance_after INTO q FROM wallet_postings WHERE account_id = p.account_id AND seq = p.seq - 1;
            IF NOT FOUND THEN
                b_account := p.account_id; b_seq := p.seq; b_problem := 'posting before it is missing';
                RETURN NEXT;
                CONTINUE;
            END IF;
            prev := q.hash;
            prevbal := q.balance_after;
        END IF;
        IF p.balance_after <> prevbal + p.amount THEN
            b_account := p.account_id; b_seq := p.seq; b_problem := 'balance after does not follow';
            RETURN NEXT;
        END IF;
        SELECT * INTO j FROM wallet_journals WHERE id = p.journal_id;
        IF p.hash IS DISTINCT FROM wallet_posting_hash(prev, p.seq, p.journal_id, p.account_id, p.amount, p.balance_after, j) THEN
            b_account := p.account_id; b_seq := p.seq; b_problem := 'hash does not match';
            RETURN NEXT;
        END IF;
    END LOOP;
    FOR a IN SELECT w.id, w.balance, w.posting_seq, w.last_hash, h.hash AS h, h.balance_after AS bal,
            CASE WHEN p_since = 0 THEN (SELECT count(*) FROM wallet_postings x WHERE x.account_id = w.id) ELSE COALESCE(h.seq, 0) END AS n
        FROM wallet_accounts w LEFT JOIN LATERAL (SELECT x.hash, x.balance_after, x.seq FROM wallet_postings x
            WHERE x.account_id = w.id ORDER BY x.seq DESC LIMIT 1) h ON true
        WHERE p_since = 0 OR w.id IN (SELECT x.account_id FROM wallet_postings x WHERE x.id > p_since) LOOP
        IF a.posting_seq <> a.n OR a.last_hash IS DISTINCT FROM a.h OR a.balance <> COALESCE(a.bal, 0) THEN
            b_account := a.id; b_seq := a.posting_seq; b_problem := 'account head does not match its last posting';
            RETURN NEXT;
        END IF;
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_chain_breaks(p_since BIGINT) RETURNS TABLE (b_account BIGINT, b_seq BIGINT, b_problem TEXT)
LANGUAGE plpgsql STABLE AS $$
DECLARE
    p RECORD;
    q RECORD;
    a RECORD;
    j wallet_journals;
    prev BYTEA;
    prevbal BIGINT;
BEGIN
    FOR p IN SELECT * FROM wallet_postings WHERE id > p_since ORDER BY account_id, seq LOOP
        IF p.seq = 1 THEN
            prev := NULL;
            prevbal := 0;
        ELSE
            SELECT hash, balance_after INTO q FROM wallet_postings WHERE account_id = p.account_id AND seq = p.seq - 1;
            IF NOT FOUND THEN
                b_account := p.account_id; b_seq := p.seq; b_problem := 'posting before it is missing';
                RETURN NEXT;
                CONTINUE;
            END IF;
            prev := q.hash;
            prevbal := q.balance_after;
        END IF;
        IF p.balance_after <> prevbal + p.amount THEN
            b_account := p.account_id; b_seq := p.seq; b_problem := 'balance after does not follow';
            RETURN NEXT;
        END IF;
        SELECT * INTO j FROM wallet_journals WHERE id = p.journal_id;
        IF p.hash IS DISTINCT FROM wallet_posting_hash(prev, p.seq, p.journal_id, p.account_id, p.amount, p.balance_after, j) THEN
            b_account := p.account_id; b_seq := p.seq; b_problem := 'hash does not match';
            RETURN NEXT;
        END IF;
    END LOOP;
    FOR a IN SELECT w.id, w.balance, w.posting_seq, w.last_hash,
            (SELECT count(*) FROM wallet_postings x WHERE x.account_id = w.id) AS n,
            (SELECT x.hash FROM wallet_postings x WHERE x.account_id = w.id ORDER BY x.seq DESC LIMIT 1) AS h,
            (SELECT x.balance_after FROM wallet_postings x WHERE x.account_id = w.id ORDER BY x.seq DESC LIMIT 1) AS bal
        FROM wallet_accounts w
        WHERE p_since = 0 OR EXISTS (SELECT 1 FROM wallet_postings x WHERE x.account_id = w.id AND x.id > p_since) LOOP
        IF a.posting_seq <> a.n OR a.last_hash IS DISTINCT FROM a.h OR a.balance <> COALESCE(a.bal, 0) THEN
            b_account := a.id; b_seq := a.posting_seq; b_problem := 'account head does not match its last posting';
            RETURN NEXT;
        END IF;
    END LOOP;
END $$;
-- +goose StatementEnd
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
DELETE FROM stored_faults WHERE kind = 'fee_month';
DROP TABLE fee_months_closed;
DROP TABLE fee_months;
DROP INDEX wallet_journals_created;
DROP INDEX wallet_journals_merchant;
CREATE INDEX wallet_journals_merchant ON wallet_journals (merchant_id) WHERE merchant_id IS NOT NULL;
