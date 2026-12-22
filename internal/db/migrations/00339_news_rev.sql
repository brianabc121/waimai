-- +goose Up
-- 新闻写稿页改版第一批 (docs/NEWS_DESK_DESIGN.md §10.3, §13.1): the page
-- saves on its own as the editor writes, and says which save it read. A
-- save of an older one is refused, so one editor's words do not quietly
-- write over another's.
ALTER TABLE news_articles ADD COLUMN rev INT NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE news_articles DROP COLUMN rev;
