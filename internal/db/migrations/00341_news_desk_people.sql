-- +goose Up
-- 新闻写稿页改版第三批 (docs/NEWS_DESK_DESIGN.md §9–§12, §13.1): one editor
-- at a time and taking over, the notes between editors with @, what a
-- published news says waiting in its 修改稿 until 更新 (a fact changed in a
-- news that is reviewed waits for a reviewer), the versions compared and
-- brought back, and a preview link for someone outside the desk.

-- who is writing it now: kept up every 30 seconds by their page, gone after 90
ALTER TABLE news_articles ADD COLUMN editing_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE news_articles ADD COLUMN editing_at TIMESTAMPTZ;
-- 修改稿: the title, lead, text, 影响, cover, sources and facts of a published
-- news as changed, not yet out; with fact_changed, correction and note once
-- it waits for a reviewer (pending_review)
ALTER TABLE news_articles ADD COLUMN pending JSONB;
ALTER TABLE news_articles ADD COLUMN pending_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE news_articles ADD COLUMN pending_at TIMESTAMPTZ;
ALTER TABLE news_articles ADD COLUMN pending_review BOOLEAN NOT NULL DEFAULT false;
-- how many times it was sent to a reviewer ("第 2 次提交")
ALTER TABLE news_articles ADD COLUMN submits INT NOT NULL DEFAULT 0;

-- a version is what it said before an update (update), or what was sent to a
-- reviewer (submit: "和上次比" is with the one before)
ALTER TABLE news_versions ADD COLUMN kind TEXT NOT NULL DEFAULT 'update' CHECK (kind IN ('update', 'submit'));
ALTER TABLE news_versions ADD COLUMN fact_changed BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE news_versions ADD COLUMN cover JSONB;
ALTER TABLE news_versions ADD COLUMN sources JSONB;

-- 备注: editors talk about a news; readers never see them. Sent back,
-- submitted, approved, taken over are written here on their own.
CREATE TABLE news_notes (
    id         BIGSERIAL PRIMARY KEY,
    article_id BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    kind       TEXT NOT NULL DEFAULT 'note' CHECK (kind IN ('note', 'return', 'approve', 'submit', 'takeover')),
    body       TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 500),
    -- a sentence of the text the note is about
    quote      TEXT NOT NULL DEFAULT '' CHECK (length(quote) <= 200),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_notes_article ON news_notes (article_id, id);

-- who was @-ed in a note, and whether they have read it
CREATE TABLE news_note_reads (
    note_id BIGINT NOT NULL REFERENCES news_notes(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    read_at TIMESTAMPTZ,
    PRIMARY KEY (note_id, user_id)
);
CREATE INDEX news_note_reads_unread ON news_note_reads (user_id) WHERE read_at IS NULL;

-- 预览链接: 24 hours, read only, for someone not on the desk
CREATE TABLE news_preview_links (
    token      TEXT PRIMARY KEY,
    article_id BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_preview_links_expires ON news_preview_links (expires_at);

-- +goose Down
DROP TABLE news_preview_links;
DROP TABLE news_note_reads;
DROP TABLE news_notes;
ALTER TABLE news_versions DROP COLUMN sources;
ALTER TABLE news_versions DROP COLUMN cover;
ALTER TABLE news_versions DROP COLUMN fact_changed;
ALTER TABLE news_versions DROP COLUMN kind;
ALTER TABLE news_articles DROP COLUMN submits;
ALTER TABLE news_articles DROP COLUMN pending_review;
ALTER TABLE news_articles DROP COLUMN pending_at;
ALTER TABLE news_articles DROP COLUMN pending_by;
ALTER TABLE news_articles DROP COLUMN pending;
ALTER TABLE news_articles DROP COLUMN editing_at;
ALTER TABLE news_articles DROP COLUMN editing_by;
