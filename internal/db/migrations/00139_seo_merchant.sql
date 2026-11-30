-- +goose Up
-- Search engines, fifth batch (docs/SEO_DESIGN.md §13.1, §13.2, §14): a
-- brand's pages elsewhere (Facebook, Instagram, TikTok, its Google Maps
-- place), written into its structured data as sameAs; where an order's
-- customer came from; a city's second-hand or plaza kept out of search
-- engines by the platform.

-- {"facebook": "https://…", "instagram": …, "tiktok": …, "google_maps": …}
ALTER TABLE brands ADD COLUMN same_as JSONB NOT NULL DEFAULT '{}';

-- search (a search engine), gbp (the store's Google Business Profile),
-- social (a social network or chat app), direct; '' before this was kept
-- and for orders a member of staff took. Not money.
ALTER TABLE orders ADD COLUMN came_from TEXT NOT NULL DEFAULT ''
    CHECK (came_from IN ('', 'search', 'gbp', 'social', 'direct'));
CREATE INDEX orders_came_from ON orders (branch_id, created_at) WHERE came_from <> '';

ALTER TABLE plazas
    ADD COLUMN seo_market_off BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN seo_plaza_off  BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE plazas DROP COLUMN seo_plaza_off, DROP COLUMN seo_market_off;
DROP INDEX orders_came_from;
ALTER TABLE orders DROP COLUMN came_from;
ALTER TABLE brands DROP COLUMN same_as;
