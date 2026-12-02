-- AI 搜索第三批 (docs/GEO_DESIGN.md §6.7, §7): the city pages' lists, worked
-- out each night, and the monthly data of a city, a draft for the news desk.

-- +goose Up
-- A city page's lists (本月最多人点, 评分最高, 新开的店, 营业到很晚, 可以到店自取):
-- the brands in their order, for the city (cat '') and each kind of store in
-- it, as worked out on the city's day.
CREATE TABLE geo_city_lists (
    plaza_id BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    cat      TEXT NOT NULL DEFAULT '',
    day      DATE NOT NULL,
    -- {"top": [brand ids], "rated": [...], "new": [...], "late": [...], "pickup": [...]}
    lists    JSONB NOT NULL DEFAULT '{}',
    made_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (plaza_id, cat)
);

-- 每月城市外卖数据 (§7): one row a city and month once looked at; a city
-- with too few orders keeps its row with no draft, so it is not looked at
-- again. article_id is the draft the news desk got.
CREATE TABLE geo_city_reports (
    plaza_id   BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    -- the first day of the month the numbers are of
    month      DATE NOT NULL,
    article_id BIGINT REFERENCES news_articles(id) ON DELETE SET NULL,
    -- the numbers the draft was written from: counts, ranks and shares, no money
    data       JSONB NOT NULL DEFAULT '{}',
    made_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (plaza_id, month)
);
CREATE INDEX geo_city_reports_article ON geo_city_reports (article_id) WHERE article_id IS NOT NULL;

-- who signs a news the platform's numbers wrote (河马数据), instead of its author
ALTER TABLE news_articles ADD COLUMN byline TEXT NOT NULL DEFAULT '' CHECK (length(byline) <= 30);

-- +goose Down
ALTER TABLE news_articles DROP COLUMN IF EXISTS byline;
DROP TABLE IF EXISTS geo_city_reports;
DROP TABLE IF EXISTS geo_city_lists;
