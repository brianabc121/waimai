-- +goose Up
-- 河马新闻第二批 (docs/NEWS_DESIGN.md §13): the sources' RSS read into the
-- inbox, the same event from several sources made one lead, the licences of
-- the sources whose whole text may be copied, topics, complaints.

-- reading a source (§6.4): asked again only when it changed; a source that
-- fails waits longer each time, and turns red after a day of failing
ALTER TABLE news_sources
    ADD COLUMN etag          TEXT NOT NULL DEFAULT '',
    ADD COLUMN last_modified TEXT NOT NULL DEFAULT '',
    ADD COLUMN fails         INT NOT NULL DEFAULT 0,
    ADD COLUMN next_fetch_at TIMESTAMPTZ,
    -- copyright complaints that held (§4.6)
    ADD COLUMN complaints    INT NOT NULL DEFAULT 0;

-- 授权记录 (§4.2, §6.5): what a licensed source lets us do, until when
CREATE TABLE news_licenses (
    id          BIGSERIAL PRIMARY KEY,
    source_id   BIGINT NOT NULL REFERENCES news_sources(id) ON DELETE CASCADE,
    -- the whole text, a summary, the pictures
    scope       TEXT NOT NULL DEFAULT 'full' CHECK (scope IN ('full', 'summary', 'image')),
    starts_on   DATE NOT NULL DEFAULT current_date,
    -- NULL: no end
    ends_on     DATE,
    may_retitle BOOLEAN NOT NULL DEFAULT false,
    -- the copies may be found by search engines (we are named the first to publish)
    may_index   BOOLEAN NOT NULL DEFAULT false,
    contact     TEXT NOT NULL DEFAULT '' CHECK (length(contact) <= 200),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    -- the signed licence, a picture kept privately: in the database, or the object store's key
    file_data   BYTEA,
    file_object TEXT,
    -- told the desk it ends in two weeks; took its copies down when it ended
    reminded_at TIMESTAMPTZ,
    ended_at    TIMESTAMPTZ,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_on IS NULL OR ends_on >= starts_on)
);
CREATE INDEX news_licenses_source ON news_licenses (source_id);

-- 线索 (§6.4): one event, however many sources told it
CREATE TABLE news_leads (
    id          BIGSERIAL PRIMARY KEY,
    -- in Chinese when the model has read it, else the first source's title
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    -- the model's one sentence
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    section_id  BIGINT REFERENCES news_sections(id) ON DELETE SET NULL,
    country     TEXT NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    plaza_id    BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    weight      TEXT NOT NULL DEFAULT 'normal' CHECK (weight IN ('normal', 'important', 'urgent')),
    status      TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'written', 'ignored', 'merged')),
    merged_into BIGINT REFERENCES news_leads(id) ON DELETE SET NULL,
    article_id  BIGINT REFERENCES news_articles(id) ON DELETE SET NULL,
    first_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the model has looked (or there was none to ask)
    ai_at       TIMESTAMPTZ,
    handled_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_leads_open ON news_leads (status, first_at DESC);
CREATE INDEX news_leads_unread ON news_leads (id) WHERE ai_at IS NULL;

-- what a source's RSS brought (§6.4): the title, the link, the time and a
-- summary of at most 300 characters; never the text
CREATE TABLE news_feed_items (
    id           BIGSERIAL PRIMARY KEY,
    source_id    BIGINT NOT NULL REFERENCES news_sources(id) ON DELETE CASCADE,
    lead_id      BIGINT REFERENCES news_leads(id) ON DELETE SET NULL,
    url          TEXT NOT NULL UNIQUE,
    title        TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    summary      TEXT NOT NULL DEFAULT '' CHECK (length(summary) <= 300),
    lang         TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ,
    fetched_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_feed_items_lead ON news_feed_items (lead_id);
CREATE INDEX news_feed_items_recent ON news_feed_items (fetched_at DESC);
CREATE INDEX news_feed_items_source ON news_feed_items (source_id, fetched_at DESC);

-- 专题 (§6.6): stories picked together, with a page of their own
CREATE TABLE news_topics (
    id         BIGSERIAL PRIMARY KEY,
    slug       TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(slug) <= 60),
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    names      JSONB NOT NULL DEFAULT '{}',
    intro      TEXT NOT NULL DEFAULT '' CHECK (length(intro) <= 300),
    cover      JSONB,
    starts_on  DATE,
    ends_on    DATE,
    active     BOOLEAN NOT NULL DEFAULT true,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE news_articles
    ADD COLUMN topic_id   BIGINT REFERENCES news_topics(id) ON DELETE SET NULL,
    -- a licensed copy names its licence (§4.1)
    ADD COLUMN license_id BIGINT REFERENCES news_licenses(id) ON DELETE SET NULL,
    ADD COLUMN lead_id    BIGINT REFERENCES news_leads(id) ON DELETE SET NULL,
    -- the facts of an AI draft the editor checks one by one: [{"x": "3 月 1 日", "ok": true}]
    ADD COLUMN facts      JSONB NOT NULL DEFAULT '[]';
CREATE INDEX news_articles_topic ON news_articles (topic_id, published_at DESC) WHERE status = 'published';
CREATE INDEX news_articles_license ON news_articles (license_id) WHERE license_id IS NOT NULL;

-- 投诉 (§4.6, §6.9): anyone, signed in or not, with an e-mail to answer to
CREATE TABLE news_complaints (
    id          BIGSERIAL PRIMARY KEY,
    article_id  BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    reason      TEXT NOT NULL CHECK (reason IN ('copyright', 'privacy', 'false', 'other')),
    body        TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    email       TEXT NOT NULL CHECK (length(email) BETWEEN 3 AND 200),
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    ip_hash     TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'rejected', 'corrected', 'removed')),
    result      TEXT NOT NULL DEFAULT '' CHECK (length(result) <= 1000),
    handled_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    handled_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_complaints_open ON news_complaints (status, created_at);
CREATE INDEX news_complaints_ip ON news_complaints (ip_hash, created_at);

-- +goose Down
DROP TABLE news_complaints;
ALTER TABLE news_articles DROP COLUMN facts, DROP COLUMN lead_id, DROP COLUMN license_id, DROP COLUMN topic_id;
DROP TABLE news_topics;
DROP TABLE news_feed_items;
DROP TABLE news_leads;
DROP TABLE news_licenses;
ALTER TABLE news_sources DROP COLUMN complaints, DROP COLUMN next_fetch_at, DROP COLUMN fails, DROP COLUMN last_modified, DROP COLUMN etag;
