-- +goose Up
-- 平台运营接口第四批上② (docs/OPS_API_DESIGN.md §11, YY71–YY79): the
-- leads a key pushes into 新闻 › 采集箱, the drafts it writes for an editor
-- and the 修改稿 it sends for a published news. Nothing goes out without
-- the editor: the key never publishes (Q12). No money, no balance.

-- A lead pushed through /ops/v1 is kept as an item of a source as the feeds
-- are (YY71), with the key that pushed it: the inbox says "接口".
ALTER TABLE news_feed_items ADD COLUMN ops_key_id BIGINT REFERENCES ops_keys(id);
CREATE INDEX news_feed_items_ops ON news_feed_items (fetched_at) WHERE ops_key_id IS NOT NULL;

-- A news a key wrote (YY72–YY74): which key, and the save it made last.
-- ops_rev = rev while nobody on the desk saved it since; once an editor
-- saved it, it is theirs and the key changes it no more.
ALTER TABLE news_articles ADD COLUMN ops_key_id BIGINT REFERENCES ops_keys(id);
ALTER TABLE news_articles ADD COLUMN ops_rev INT;
CREATE INDEX news_articles_ops ON news_articles (ops_key_id, id DESC) WHERE ops_key_id IS NOT NULL;
CREATE INDEX news_articles_ops_day ON news_articles (created_at) WHERE ops_key_id IS NOT NULL;

-- the pictures a key sent for its drafts, so many an hour (YY76)
ALTER TABLE news_images ADD COLUMN ops_key_id BIGINT REFERENCES ops_keys(id);
CREATE INDEX news_images_ops ON news_images (ops_key_id, created_at) WHERE ops_key_id IS NOT NULL;

-- the notes say what the key did (YY78): made the draft, changed it, sent a
-- 修改稿; the key's name in body
ALTER TABLE news_notes DROP CONSTRAINT news_notes_kind_check;
ALTER TABLE news_notes ADD CONSTRAINT news_notes_kind_check
    CHECK (kind IN ('note', 'return', 'approve', 'submit', 'takeover', 'ops_create', 'ops_edit', 'ops_update'));

-- a batch of leads (kind news_leads), beside posts and the directory's entries
ALTER TABLE ops_jobs DROP CONSTRAINT ops_jobs_kind_check;
ALTER TABLE ops_jobs ADD CONSTRAINT ops_jobs_kind_check CHECK (kind IN ('posts', 'directory', 'news_leads'));

-- +goose Down
DELETE FROM ops_jobs WHERE kind = 'news_leads';
ALTER TABLE ops_jobs DROP CONSTRAINT ops_jobs_kind_check;
ALTER TABLE ops_jobs ADD CONSTRAINT ops_jobs_kind_check CHECK (kind IN ('posts', 'directory'));
DELETE FROM news_notes WHERE kind IN ('ops_create', 'ops_edit', 'ops_update');
ALTER TABLE news_notes DROP CONSTRAINT news_notes_kind_check;
ALTER TABLE news_notes ADD CONSTRAINT news_notes_kind_check CHECK (kind IN ('note', 'return', 'approve', 'submit', 'takeover'));
ALTER TABLE news_images DROP COLUMN ops_key_id;
ALTER TABLE news_articles DROP COLUMN ops_rev;
ALTER TABLE news_articles DROP COLUMN ops_key_id;
ALTER TABLE news_feed_items DROP COLUMN ops_key_id;
