-- +goose Up
-- Review d70f746, batch 7 (docs/reviews/R12-d70f746.md §7.7).

-- a version of a news keeps the address a link went to with its words
-- (B25…-13); NULL: a version of before it was kept
ALTER TABLE news_versions ADD COLUMN link_url TEXT;

-- +goose Down
ALTER TABLE news_versions DROP COLUMN link_url;
