-- +goose Up
-- 河马新闻第三批 (docs/NEWS_DESIGN.md §13): pushes, the share codes and
-- what they bring, the counts of each news a day, the news's card in the
-- fan groups.

-- A reader's pushes (§5.7) and the place their news is of: kept when they
-- open the channel signed in, so that a push goes to the readers of its
-- country (and, for a city's safety alert, of its city).
CREATE TABLE news_prefs (
    customer_id BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    alert       BOOLEAN NOT NULL DEFAULT true,
    daily       BOOLEAN NOT NULL DEFAULT false,
    country     TEXT NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    plaza_id    BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_prefs_country ON news_prefs (country);

-- a news ticked "推送" was pushed then (or found nobody to push to)
ALTER TABLE news_articles ADD COLUMN pushed_at TIMESTAMPTZ;

-- What was pushed: a safety alert, or a country's morning news (每日要闻),
-- on that country's day.
CREATE TABLE news_push_log (
    id         BIGSERIAL PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('alert', 'daily')),
    article_id BIGINT REFERENCES news_articles(id) ON DELETE SET NULL,
    country    TEXT NOT NULL DEFAULT '',
    plaza_id   BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    day        DATE NOT NULL,
    sent       INT NOT NULL DEFAULT 0,
    done_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX news_push_one_daily ON news_push_log (country, day) WHERE kind = 'daily';
CREATE UNIQUE INDEX news_push_one_alert ON news_push_log (article_id) WHERE kind = 'alert';

-- who was sent which push on which of their days: the caps (two alerts, one
-- morning news a day) and no push twice
CREATE TABLE news_push_sent (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    log_id      BIGINT NOT NULL REFERENCES news_push_log(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('alert', 'daily')),
    day         DATE NOT NULL,
    PRIMARY KEY (customer_id, log_id)
);
CREATE INDEX news_push_sent_day ON news_push_sent (customer_id, day, kind);

-- 转发码 (§5.5): eight letters on a link passed on, with the way it went;
-- who passed it on is not kept.
CREATE TABLE news_shares (
    code       TEXT PRIMARY KEY CHECK (code ~ '^[A-Za-z0-9]{8}$'),
    article_id BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    way        TEXT NOT NULL CHECK (length(way) BETWEEN 1 AND 20),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_shares_article ON news_shares (article_id, way);

-- what a code brought a day: people who opened it, and who signed up after
CREATE TABLE news_share_daily (
    code    TEXT NOT NULL REFERENCES news_shares(code) ON DELETE CASCADE,
    day     DATE NOT NULL,
    opens   INT NOT NULL DEFAULT 0,
    signups INT NOT NULL DEFAULT 0,
    PRIMARY KEY (code, day)
);
CREATE INDEX news_share_daily_day ON news_share_daily (day);

-- a new customer who came by a code, once
CREATE TABLE news_share_signups (
    customer_id BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    code        TEXT NOT NULL REFERENCES news_shares(code) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Once a person a day (§6.8, §10): who is the customer, or a hash of the
-- address and the browser with a key of the day; kept two days.
CREATE TABLE news_seen (
    article_id BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('read', 'done')),
    who        TEXT NOT NULL,
    day        DATE NOT NULL,
    PRIMARY KEY (article_id, kind, who, day)
);
CREATE INDEX news_seen_day ON news_seen (day);

-- A news's day: readers, those who read to the end (75%), and where the
-- readers came from.
CREATE TABLE news_stats_daily (
    article_id  BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    day         DATE NOT NULL,
    reads       INT NOT NULL DEFAULT 0,
    done        INT NOT NULL DEFAULT 0,
    from_search INT NOT NULL DEFAULT 0,
    from_share  INT NOT NULL DEFAULT 0,
    from_push   INT NOT NULL DEFAULT 0,
    PRIMARY KEY (article_id, day)
);
CREATE INDEX news_stats_daily_day ON news_stats_daily (day);

-- The addresses that read the news in a month, by the country they are in
-- (§2.3: Singapore's licence counts them). Only a hash of the month's.
CREATE TABLE news_ip_month (
    month   DATE NOT NULL,
    country TEXT NOT NULL,
    who     TEXT NOT NULL,
    PRIMARY KEY (month, country, who)
);

-- 群主 may keep the news out of a group (§5.5)
ALTER TABLE chat_groups ADD COLUMN news_on BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE chat_groups DROP COLUMN news_on;
DROP TABLE news_ip_month;
DROP TABLE news_stats_daily;
DROP TABLE news_seen;
DROP TABLE news_share_signups;
DROP TABLE news_share_daily;
DROP TABLE news_shares;
DROP TABLE news_push_sent;
DROP TABLE news_push_log;
ALTER TABLE news_articles DROP COLUMN pushed_at;
DROP TABLE news_prefs;
