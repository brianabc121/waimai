-- +goose Up
-- AI 搜索第一批“看得见” (docs/GEO_DESIGN.md §5): an order whose customer
-- came from an AI assistant, and which one; the visits AI assistants send
-- and the reads of the AI crawlers, counted by the day. Only numbers: no
-- address, no IP, nobody. Not money.

-- ai: the customer opened the store from ChatGPT, Perplexity, Gemini …
-- (came_ai says which); '' otherwise and for orders before this.
ALTER TABLE orders DROP CONSTRAINT orders_came_from_check;
ALTER TABLE orders ADD CONSTRAINT orders_came_from_check
    CHECK (came_from IN ('', 'search', 'gbp', 'social', 'direct', 'ai'));
ALTER TABLE orders ADD COLUMN came_ai TEXT NOT NULL DEFAULT ''
    CHECK (came_ai IN ('', 'chatgpt', 'perplexity', 'gemini', 'copilot', 'claude', 'deepseek', 'doubao', 'yuanbao', 'kimi', 'other_ai')),
    ADD CONSTRAINT orders_came_ai_only_ai CHECK (came_ai = '' OR came_from = 'ai');

-- A visit an AI assistant sent: the first page a customer opened from its
-- answer (by the Referer or utm_source), by the day (UTC), the AI, the
-- sort of page and the store's brand (0 when it is not a store's page).
CREATE TABLE geo_visits (
    day      DATE NOT NULL,
    ai       TEXT NOT NULL,
    kind     TEXT NOT NULL,
    brand_id BIGINT NOT NULL DEFAULT 0,
    n        BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, ai, kind, brand_id)
);
CREATE INDEX geo_visits_brand ON geo_visits (brand_id, day) WHERE brand_id <> 0;

-- A crawler's reads, known by the name in its User-Agent: of a page (by
-- its sort), robots.txt or a sitemap, by the day (UTC) and the status
-- answered. class: index (search engines and AI search), user (an AI
-- opening the page for someone asking it right now), training. brand_id
-- is kept for the "user" class only, for the store's "AI 助手来过".
CREATE TABLE geo_bot_hits (
    day      DATE NOT NULL,
    bot      TEXT NOT NULL,
    class    TEXT NOT NULL CHECK (class IN ('index', 'user', 'training')),
    kind     TEXT NOT NULL,
    brand_id BIGINT NOT NULL DEFAULT 0,
    status   INT NOT NULL,
    n        BIGINT NOT NULL DEFAULT 0,
    last_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (day, bot, kind, brand_id, status)
);
CREATE INDEX geo_bot_hits_brand ON geo_bot_hits (brand_id, day) WHERE brand_id <> 0;

-- when the counting started: the "never came in 7 days" alerts wait for a
-- week of it
CREATE TABLE geo_state (
    id    BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    since TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO geo_state DEFAULT VALUES;

-- +goose Down
DROP TABLE geo_state;
DROP TABLE geo_bot_hits;
DROP TABLE geo_visits;
ALTER TABLE orders DROP CONSTRAINT orders_came_ai_only_ai;
ALTER TABLE orders DROP COLUMN came_ai;
ALTER TABLE orders DROP CONSTRAINT orders_came_from_check;
UPDATE orders SET came_from = '' WHERE came_from = 'ai';
ALTER TABLE orders ADD CONSTRAINT orders_came_from_check
    CHECK (came_from IN ('', 'search', 'gbp', 'social', 'direct'));
