-- +goose Up
-- 新闻写稿页改版第二批 (docs/NEWS_DESK_DESIGN.md §6, §12.3, §13.1): the
-- checks are marked in the text, the style rules and the platform's word
-- list, and a brief that is out of date after a while.

-- a brief may say until when it holds: after it, it leaves the channel's
-- picks and 今日要闻, and its page says it may be out of date
ALTER TABLE news_articles ADD COLUMN expires_at TIMESTAMPTZ;
-- the places the editor let be ("这处不改"): a rule and the words with
-- what comes before them
ALTER TABLE news_articles ADD COLUMN style_skip JSONB NOT NULL DEFAULT '[]';

-- the word list (§6.3): which word is written how, and why
CREATE TABLE news_style_words (
    id         BIGSERIAL PRIMARY KEY,
    word       TEXT NOT NULL UNIQUE,
    suggest    TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    active     BOOLEAN NOT NULL DEFAULT true,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- a rule of the code turned off or on, by whom and why; no row: the rule
-- as the code has it (the rules on, the model's check "ai" off)
CREATE TABLE news_style_rules (
    rule       TEXT PRIMARY KEY,
    active     BOOLEAN NOT NULL,
    why        TEXT NOT NULL DEFAULT '',
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- "这条规则不对？": an editor says a mark was wrong, the administrators look
CREATE TABLE news_style_reports (
    id         BIGSERIAL PRIMARY KEY,
    rule       TEXT NOT NULL,
    word_id    BIGINT REFERENCES news_style_words(id) ON DELETE CASCADE,
    text       TEXT NOT NULL,
    context    TEXT NOT NULL DEFAULT '',
    article_id BIGINT REFERENCES news_articles(id) ON DELETE SET NULL,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at    TIMESTAMPTZ
);
CREATE INDEX news_style_reports_open ON news_style_reports (created_at) WHERE done_at IS NULL;

-- +goose Down
DROP TABLE news_style_reports;
DROP TABLE news_style_rules;
DROP TABLE news_style_words;
ALTER TABLE news_articles DROP COLUMN style_skip;
ALTER TABLE news_articles DROP COLUMN expires_at;
