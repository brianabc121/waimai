-- +goose Up
-- Reading a pasted message, the second batch (docs/ADDRESS_PASTE_DESIGN.md
-- sections 8, 9 and 12): the platform's switch for asking a model when the
-- rules are not sure, what is kept of each paste (never its words), the
-- messages customers said were read wrong (their words sealed, 7 days) and
-- the platform's own cases made from them.

-- the one row of the platform's settings (section 8): off until the platform
-- turns it on; at most so many model calls a customer and a store a day
CREATE TABLE address_parse_settings (
    id           BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    model_on     BOOLEAN NOT NULL DEFAULT false,
    model        TEXT NOT NULL DEFAULT 'claude-haiku-5-5' CHECK (model <> '' AND length(model) <= 80),
    customer_day INT NOT NULL DEFAULT 5 CHECK (customer_day >= 0 AND customer_day <= 100),
    store_day    INT NOT NULL DEFAULT 200 CHECK (store_day >= 0 AND store_day <= 10000),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT REFERENCES users(id)
);
INSERT INTO address_parse_settings DEFAULT VALUES;

-- one paste read (section 9): what was found, not what it said. Read again
-- (a part said to be another kind, the model asked) it is the same row.
CREATE TABLE address_parses (
    id           BIGSERIAL PRIMARY KEY,
    at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    source       TEXT NOT NULL CHECK (source IN ('customer', 'desk')),
    customer_id  BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    -- the store: the customer's page's, the order desk's
    branch_id    BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    country      TEXT NOT NULL DEFAULT '',
    -- the language by its letters (zh, en, th, ...), for the page's table
    lang         TEXT NOT NULL DEFAULT '',
    chars        INT NOT NULL DEFAULT 0,
    -- the fields found (name, phone, address, unit, note, point) and the ones
    -- the rules were not sure of
    found        TEXT[] NOT NULL DEFAULT '{}',
    unsure       TEXT[] NOT NULL DEFAULT '{}',
    places       INT NOT NULL DEFAULT 0,
    millis       INT NOT NULL DEFAULT 0,
    reads        INT NOT NULL DEFAULT 1,
    -- the model: '' not asked, ok, none (nothing it said was in the text),
    -- failed, limit (the day's calls were used up)
    model        TEXT NOT NULL DEFAULT '' CHECK (model IN ('', 'ok', 'none', 'failed', 'limit')),
    model_fields TEXT[] NOT NULL DEFAULT '{}',
    model_millis INT NOT NULL DEFAULT 0,
    -- saved: the address saved (a customer) or the order placed (the desk),
    -- and the fields changed by hand before that
    saved_at     TIMESTAMPTZ,
    changed      TEXT[] NOT NULL DEFAULT '{}',
    reported     BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX address_parses_at ON address_parses (at);
CREATE INDEX address_parses_customer ON address_parses (customer_id, at) WHERE customer_id IS NOT NULL;

-- the model calls of a day: c a customer, b a store
CREATE TABLE address_parse_quota (
    kind CHAR(1) NOT NULL CHECK (kind IN ('c', 'b')),
    who  BIGINT NOT NULL,
    day  DATE NOT NULL,
    n    INT NOT NULL DEFAULT 0,
    PRIMARY KEY (kind, who, day)
);

-- "识别得不对" (section 9): the text, how it was read and what the customer
-- saved in the end, sealed ("paste" keys), deleted after 7 days
CREATE TABLE address_parse_reports (
    id          BIGSERIAL PRIMARY KEY,
    parse_id    BIGINT NOT NULL UNIQUE REFERENCES address_parses(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    data        BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL DEFAULT now() + interval '7 days'
);
CREATE INDEX address_parse_reports_expires ON address_parse_reports (expires_at);

-- the platform's cases ("加进测试集"): a report the platform made into a case,
-- its numbers made up, with the right answer; sealed ("paste_case")
CREATE TABLE address_parse_cases (
    id         BIGSERIAL PRIMARY KEY,
    lang       TEXT NOT NULL DEFAULT '',
    country    TEXT NOT NULL DEFAULT '',
    data       BYTEA NOT NULL,
    added_by   BIGINT REFERENCES users(id),
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE address_parse_cases;
DROP TABLE address_parse_reports;
DROP TABLE address_parse_quota;
DROP TABLE address_parses;
DROP TABLE address_parse_settings;
