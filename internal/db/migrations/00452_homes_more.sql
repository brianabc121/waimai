-- +goose Up
-- 房屋第二批② (docs/HOMES_DESIGN.md §8–§10, FY9, FY35–FY45, FY49, FY50):
-- those who look for a home say so (求租求购) and landlords and agents
-- answer with one of their homes; a visit is asked for, answered and asked
-- about afterwards (约看房, 看完问一句, 看过的人说); anyone may say a home is
-- gone (有人说已经租出了); a search is kept and new homes are told
-- (找房提醒); those who keep a home hear it got cheaper. Still no money
-- here (§17.7).

-- 一条求租求购 (FY41): a customer's, one to rent and one to buy at a time,
-- 30 days; never a phone number: answered only from a home (FY42, FY43)
CREATE TABLE house_wants (
    id           BIGSERIAL PRIMARY KEY,
    code         TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{8}$'),
    customer_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    deal         TEXT NOT NULL CHECK (deal IN ('rent', 'sale')),
    -- whole, room, bed to rent; ready, presale to buy; none said is any
    kinds        TEXT[] NOT NULL DEFAULT '{}',
    -- where: one to three areas or buildings of the city, in words, and
    -- the city's circle it is read in (FY2)
    places       TEXT[] NOT NULL CHECK (cardinality(places) BETWEEN 1 AND 3),
    plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    lat          DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng          DOUBLE PRECISION NOT NULL CHECK (lng BETWEEN -180 AND 180),
    country_code TEXT NOT NULL,
    -- at most so much (a month, or in all), minor units
    budget       BIGINT NOT NULL CHECK (budget > 0),
    currency     TEXT NOT NULL,
    -- bedrooms at least: 0 a studio
    beds         INT CHECK (beds BETWEEN 0 AND 20),
    move_in      DATE,
    months       INT CHECK (months BETWEEN 1 AND 120),
    people       INT CHECK (people BETWEEN 1 AND 20),
    pets         TEXT NOT NULL DEFAULT '' CHECK (pets IN ('', 'yes', 'no')),
    furnish      TEXT NOT NULL DEFAULT '' CHECK (furnish IN ('', 'full', 'half', 'none')),
    -- to buy: in a foreigner's name, cash or a loan
    foreign_name BOOLEAN,
    pay          TEXT NOT NULL DEFAULT '' CHECK (pay IN ('', 'cash', 'loan')),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 100),
    lang         TEXT NOT NULL DEFAULT '',
    -- 要不要中介联系 (FY41): no keeps the stores' button away
    agents_ok    BOOLEAN NOT NULL DEFAULT true,
    status       TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('published', 'folded', 'removed', 'deleted')),
    -- found (找到了, FY45), or past its days
    phase        TEXT NOT NULL DEFAULT 'open' CHECK (phase IN ('open', 'found', 'expired')),
    expires_at   TIMESTAMPTZ NOT NULL,
    reminded_at  TIMESTAMPTZ,
    -- new homes that fit it are told like a kept search (FY44, FY9)
    seen_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_day     DATE,
    sent_n       INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX house_wants_live ON house_wants (lat, lng) WHERE status = 'published' AND phase = 'open';
CREATE INDEX house_wants_customer ON house_wants (customer_id, id DESC);
CREATE INDEX house_wants_ending ON house_wants (expires_at) WHERE phase = 'open';

-- who answered a want with which home (FY43): 20 people a want a day; a
-- person answers 10 wants a day, a store's brand 30
CREATE TABLE house_want_answers (
    want_id     BIGINT NOT NULL REFERENCES house_wants(id) ON DELETE CASCADE,
    house_id    BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    thread_id   BIGINT REFERENCES deal_threads(id) ON DELETE SET NULL,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (want_id, house_id),
    CHECK ((customer_id IS NULL) <> (brand_id IS NULL))
);
CREATE INDEX house_want_answers_customer ON house_want_answers (customer_id, at) WHERE customer_id IS NOT NULL;
CREATE INDEX house_want_answers_brand ON house_want_answers (brand_id, at) WHERE brand_id IS NOT NULL;
-- the conversation a want started: its first card says which want
ALTER TABLE deal_threads ADD COLUMN house_want_id BIGINT REFERENCES house_wants(id) ON DELETE SET NULL;

-- 约看房 (FY35): asked by who wants to see it, in the home's conversation;
-- the lister confirms, offers another time or says no; either side calls
-- it off with a reason. 2 hours before both hear it; 2 hours after the
-- visitor is asked how it went (FY37), the lister whether they came
CREATE TABLE house_viewings (
    id           BIGSERIAL PRIMARY KEY,
    house_id     BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    thread_id    BIGINT NOT NULL REFERENCES deal_threads(id) ON DELETE CASCADE,
    customer_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- the card in the conversation
    message_id   BIGINT,
    at           TIMESTAMPTZ NOT NULL,
    people       INT NOT NULL DEFAULT 1 CHECK (people BETWEEN 1 AND 10),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 100),
    -- asked, offered (the lister said another time), confirmed, declined,
    -- cancelled
    state        TEXT NOT NULL DEFAULT 'asked' CHECK (state IN ('asked', 'offered', 'confirmed', 'declined', 'cancelled')),
    cancel_by    TEXT NOT NULL DEFAULT '' CHECK (cancel_by IN ('', 'customer', 'other')),
    cancel_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(cancel_note) <= 100),
    reminded_at  TIMESTAMPTZ,
    asked_at     TIMESTAMPTZ,
    -- the lister's word: did they come (FY38)
    came         TEXT NOT NULL DEFAULT '' CHECK (came IN ('', 'yes', 'no')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX house_viewings_house ON house_viewings (house_id, at DESC);
CREATE INDEX house_viewings_customer ON house_viewings (customer_id, at DESC);
CREATE INDEX house_viewings_due ON house_viewings (at) WHERE state = 'confirmed';
CREATE UNIQUE INDEX house_viewings_open ON house_viewings (thread_id) WHERE state IN ('asked', 'offered', 'confirmed') AND asked_at IS NULL;

-- 看完以后问一句 (FY37): the visitor's word on a visit, once; the lister may
-- answer one that says it differs (FY38)
CREATE TABLE house_feedback (
    viewing_id   BIGINT PRIMARY KEY REFERENCES house_viewings(id) ON DELETE CASCADE,
    house_id     BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    customer_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- same, differs, fake (not this home, or no such home), pay_first
    -- (asked money before), missed (did not go)
    answer       TEXT NOT NULL CHECK (answer IN ('same', 'differs', 'fake', 'pay_first', 'missed')),
    -- what differed: older, size, furniture, price, other
    differs      TEXT[] NOT NULL DEFAULT '{}',
    -- why it was missed: they (the lister did not come), me, moved
    missed       TEXT NOT NULL DEFAULT '' CHECK (missed IN ('', 'they', 'me', 'moved')),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 100),
    reply        TEXT NOT NULL DEFAULT '' CHECK (char_length(reply) <= 100),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX house_feedback_house ON house_feedback (house_id, created_at DESC);

-- 有人说已经租出了 (FY50): one word a person a home; three people in 30
-- days put the yellow bar up (said_gone_at), the lister has 3 days to say
-- it is still there (said_kept_at: what was said before no longer counts)
CREATE TABLE house_gone (
    house_id    BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    what        TEXT NOT NULL CHECK (what IN ('done', 'gone')),
    weight      INT NOT NULL DEFAULT 1,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (house_id, customer_id)
);
ALTER TABLE house_listings ADD COLUMN said_gone_at TIMESTAMPTZ,
    ADD COLUMN said_kept_at TIMESTAMPTZ,
    -- the last time those who keep it heard it got cheaper (FY49: once in 7 days)
    ADD COLUMN cut_told_at TIMESTAMPTZ,
    -- 看过的人说 (FY40): visitors who said it is as listed, and who said it
    -- is not this home, there is none, or money was asked first
    ADD COLUMN seen_same INT NOT NULL DEFAULT 0,
    ADD COLUMN seen_bad INT NOT NULL DEFAULT 0;

-- 找房提醒 (FY9): a search kept, five a person; new homes it finds are
-- told, three times a day at most, not at night
CREATE TABLE house_alerts (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    plaza_id    BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    -- the filters of the channel (HouseQuery), as the list takes them
    query       JSONB NOT NULL DEFAULT '{}',
    name        TEXT NOT NULL DEFAULT '' CHECK (char_length(name) <= 60),
    -- homes first out after this are new to it
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_day    DATE,
    sent_n      INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX house_alerts_customer ON house_alerts (customer_id);

-- a want is reported and goes through the community's queue like a home
-- (FY41–FY43); the card of a visit in a conversation
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['house_want']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['house_want']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['house_want']),
            ('deal_messages', 'deal_messages_kind_check', 'kind', ARRAY['viewing'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM moderation_actions WHERE target_kind = 'house_want';
DELETE FROM moderation_cases WHERE target_kind = 'house_want';
DELETE FROM content_reports WHERE target_kind = 'house_want';
DELETE FROM deal_messages WHERE kind = 'viewing';
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['house_want']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['house_want']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['house_want']),
            ('deal_messages', 'deal_messages_kind_check', 'kind', ARRAY['viewing'])) v(tbl, con, col, less) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT k FROM unnest(have) k WHERE NOT k = ANY (r.less) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
DROP TABLE house_alerts;
ALTER TABLE house_listings DROP COLUMN seen_bad, DROP COLUMN seen_same, DROP COLUMN cut_told_at, DROP COLUMN said_kept_at, DROP COLUMN said_gone_at;
DROP TABLE house_gone;
DROP TABLE house_feedback;
DROP TABLE house_viewings;
ALTER TABLE deal_threads DROP COLUMN house_want_id;
DROP TABLE house_want_answers;
DROP TABLE house_wants;
