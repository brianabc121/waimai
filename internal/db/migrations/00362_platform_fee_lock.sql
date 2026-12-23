-- +goose Up
-- 平台服务费，第三批：欠费停用 (docs/PLATFORM_FEE_DESIGN.md §4.4, §4.8–§4.11,
-- §13.3; rules FW12–FW14 of docs/PRICING_CHECK.md, W69 of
-- docs/BALANCE_CHECK.md). A merchant that owes the platform's fee up to its
-- limit, or has left its oldest fee unpaid too long, can only look: its
-- stores, head office, workbench and keys read, pay the fee and finish what
-- was begun; customers find it closed. Paid off, it works again by itself.
-- Nothing of the books changes here: no account, no journal kind.

-- ---- the limits (§4.4) ----
-- What a merchant may owe in a currency before it is stopped, set by the
-- platform. A currency without a row has no limit: its fees are booked and
-- nobody is stopped for them (the platform's page says so). warn1_pct and
-- warn2_pct of the limit are the two reminders; overdue_days is how long
-- the oldest unpaid fee may stand (0: no such rule), and what is owed at or
-- below small_amount is not stopped for standing long.
CREATE TABLE fee_limits (
    currency     TEXT PRIMARY KEY CHECK (length(currency) = 3),
    limit_amount BIGINT NOT NULL CHECK (limit_amount > 0),
    warn1_pct    INT NOT NULL DEFAULT 70,
    warn2_pct    INT NOT NULL DEFAULT 90,
    overdue_days INT NOT NULL DEFAULT 60 CHECK (overdue_days BETWEEN 0 AND 3650),
    small_amount BIGINT NOT NULL DEFAULT 0 CHECK (small_amount >= 0),
    updated_by   BIGINT,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fee_limits_warn CHECK (warn1_pct BETWEEN 1 AND 99 AND warn2_pct BETWEEN 1 AND 99 AND warn1_pct < warn2_pct),
    CONSTRAINT fee_limits_small CHECK (small_amount < limit_amount)
);

-- A limit of one merchant's own (a wider one that was agreed), in place of
-- its currency's until `until` (NULL: until it is taken away).
CREATE TABLE fee_merchant_limits (
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    limit_amount BIGINT NOT NULL CHECK (limit_amount > 0),
    until        TIMESTAMPTZ,
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    set_by       BIGINT,
    set_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, currency)
);

-- ---- where a merchant's fee book of a currency stands (FW12–FW14) ----
-- locked_at: stopped for this book since then, for owing the limit
-- ('limit') or for its oldest unpaid fee standing too long ('overdue'), with
-- what was owed and the limit of that moment. It ends when the book is paid
-- off, never by paying a part. warned and late_warned are the reminders
-- sent (the first, the second), so that each goes once; grace_until: the
-- limit went down below what is owed, and the book is not stopped for the
-- limit before then. The row is written under the lock of the book's
-- fee_due account, like the book itself.
CREATE TABLE fee_book_states (
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    warned       INT NOT NULL DEFAULT 0 CHECK (warned IN (0, 1, 2)),
    late_warned  INT NOT NULL DEFAULT 0 CHECK (late_warned IN (0, 1, 2)),
    locked_at    TIMESTAMPTZ,
    lock_why     TEXT NOT NULL DEFAULT '' CHECK (lock_why IN ('', 'limit', 'overdue')),
    lock_due     BIGINT NOT NULL DEFAULT 0,
    lock_limit   BIGINT NOT NULL DEFAULT 0,
    grace_until  TIMESTAMPTZ,
    PRIMARY KEY (merchant_id, currency),
    CONSTRAINT fee_book_states_lock CHECK ((locked_at IS NULL) = (lock_why = ''))
);
CREATE INDEX fee_book_states_locked ON fee_book_states (merchant_id) WHERE locked_at IS NOT NULL;

-- The platform lets a stopped merchant work until a time (at most 7 days,
-- §4.11), with why and who.
ALTER TABLE merchants ADD COLUMN fee_pass_until TIMESTAMPTZ,
    ADD COLUMN fee_pass_note TEXT NOT NULL DEFAULT '' CHECK (char_length(fee_pass_note) <= 200),
    ADD COLUMN fee_pass_by BIGINT,
    ADD COLUMN fee_pass_at TIMESTAMPTZ;

-- What happened to a merchant for what it owes: the reminders, stopped,
-- working again, let through and that ending, a limit that went down below
-- what it owes. Only added to.
CREATE TABLE fee_events (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    currency     TEXT NOT NULL DEFAULT '',
    kind         TEXT NOT NULL CHECK (kind IN ('warn1', 'warn2', 'late1', 'late2', 'locked', 'unlocked', 'pass', 'pass_off', 'pass_end',
        'limit_down')),
    why          TEXT NOT NULL DEFAULT '',
    due          BIGINT NOT NULL DEFAULT 0,
    limit_amount BIGINT NOT NULL DEFAULT 0,
    until        TIMESTAMPTZ,
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    by_id        BIGINT,
    by_name      TEXT NOT NULL DEFAULT '',
    at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- told_at: when the platform's alert webhook heard of it (a merchant stopped)
    told_at      TIMESTAMPTZ
);
CREATE INDEX fee_events_merchant ON fee_events (merchant_id, id DESC);
CREATE INDEX fee_events_kind ON fee_events (kind, at DESC);
-- the platform's alert webhook hears once of a payment that waits to be confirmed (§4.8)
ALTER TABLE fee_payments ADD COLUMN told_at TIMESTAMPTZ;

-- +goose StatementBegin
-- fee_locked: since when a merchant is stopped for what it owes, NULL when
-- it is not: one of its books is stopped and the platform is not letting it
-- through now. Every place that asks reads this, so a pass ends by the
-- clock, with nothing to run.
CREATE FUNCTION fee_locked(p_merchant BIGINT) RETURNS TIMESTAMPTZ LANGUAGE sql STABLE AS $f$
    SELECT min(s.locked_at) FROM fee_book_states s
    WHERE s.merchant_id = p_merchant AND s.locked_at IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM merchants m WHERE m.id = p_merchant AND m.fee_pass_until > now())
$f$;

-- fee_limit_of: the limit that counts for a merchant's book now: its own
-- while that lasts, else its currency's; NULL when neither is set.
CREATE FUNCTION fee_limit_of(p_merchant BIGINT, p_currency TEXT) RETURNS BIGINT LANGUAGE sql STABLE AS $f$
    SELECT COALESCE(
        (SELECT x.limit_amount FROM fee_merchant_limits x WHERE x.merchant_id = p_merchant AND x.currency = p_currency
            AND (x.until IS NULL OR x.until > now())),
        (SELECT l.limit_amount FROM fee_limits l WHERE l.currency = p_currency))
$f$;

-- fee_oldest_unpaid: when the oldest part of what an account (fee_due) is
-- owed was booked. What is paid settles the oldest fees first, so what is
-- owed now is the newest amounts booked against the merchant, back to where
-- they add up to it: read from the newest, stopping there.
CREATE FUNCTION fee_oldest_unpaid(p_account BIGINT) RETURNS TIMESTAMPTZ LANGUAGE plpgsql STABLE AS $f$
DECLARE
    due BIGINT;
    run BIGINT := 0;
    r RECORD;
BEGIN
    SELECT balance INTO due FROM wallet_accounts WHERE id = p_account;
    IF due IS NULL OR due <= 0 THEN
        RETURN NULL;
    END IF;
    FOR r IN SELECT p.amount, j.created_at FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
        WHERE p.account_id = p_account AND p.amount > 0 ORDER BY p.seq DESC
    LOOP
        run := run + r.amount;
        IF run >= due THEN
            RETURN r.created_at;
        END IF;
    END LOOP;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION fee_oldest_unpaid(BIGINT);
DROP FUNCTION fee_limit_of(BIGINT, TEXT);
DROP FUNCTION fee_locked(BIGINT);
ALTER TABLE fee_payments DROP COLUMN told_at;
DROP TABLE fee_events;
ALTER TABLE merchants DROP COLUMN fee_pass_at, DROP COLUMN fee_pass_by, DROP COLUMN fee_pass_note, DROP COLUMN fee_pass_until;
DROP TABLE fee_book_states;
DROP TABLE fee_merchant_limits;
DROP TABLE fee_limits;
