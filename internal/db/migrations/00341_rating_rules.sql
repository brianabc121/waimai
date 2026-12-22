-- +goose Up
-- 商家评分规则 (docs/RATING_DESIGN.md): how the platform works out a store's
-- score, one row the platform administrator sets on /admin/ratings. A store
-- with too few reviews in the last months shows the default score; with
-- enough, the average of those reviews.
CREATE TABLE rating_settings (
    id            BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    -- the score of a store without enough recent reviews
    default_score NUMERIC(2, 1) NOT NULL DEFAULT 5.0 CHECK (default_score BETWEEN 1 AND 5),
    -- the score is of the reviews of the last this many months
    months        INT NOT NULL DEFAULT 2 CHECK (months BETWEEN 1 AND 24),
    -- how many reviews of those months a store needs before they count
    min_reviews   INT NOT NULL DEFAULT 1 CHECK (min_reviews BETWEEN 1 AND 1000),
    updated_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO rating_settings DEFAULT VALUES;

-- +goose Down
DROP TABLE rating_settings;
