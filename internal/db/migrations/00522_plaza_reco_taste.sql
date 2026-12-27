-- +goose Up
-- 广场推荐 第三批上 (docs/PLAZA_RECO_DESIGN.md §8, §9.3, §10): what each reader
-- likes is kept as they read, and "推荐" is put in order by it. No money, no
-- balance.

-- What a reader likes (RC41–RC44): a line for each interest tag and each
-- keyword they met. The same thing done is written to two ledgers that
-- fade at their own pace: w_long (a half in 30 days) and w_recent (a half
-- in 3 days), both as they were at updated_at; what they are now is worked
-- out when they are read or written. now_w is the heaviest thing done with
-- it in this sitting (the half hour before now_at): the third ledger, gone
-- when the sitting is. The two ledgers may be under nothing ("不感兴趣", a
-- like taken back): that counts as nothing, and is undone to the point.
CREATE TABLE customer_interests (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('tag', 'kw')),
    -- reco_tags.id or reco_keywords.id
    ref_id      BIGINT NOT NULL,
    w_long      REAL NOT NULL DEFAULT 0,
    w_recent    REAL NOT NULL DEFAULT 0,
    now_w       REAL NOT NULL DEFAULT 0 CHECK (now_w >= 0 AND now_w <= 1),
    now_at      TIMESTAMPTZ,
    -- picked: the reader said so themselves (the first time, or "+ 添加")
    picked      BOOLEAN NOT NULL DEFAULT false,
    -- muted_until: "少看这类内容", for a tag
    muted_until TIMESTAMPTZ,
    -- skips: posts of the tag met in "推荐" in a row without one opened
    -- (RC42: at three the tag loses a little); now_skips: the same within
    -- this sitting, from skip_at on (RC80)
    skips       SMALLINT NOT NULL DEFAULT 0,
    now_skips   SMALLINT NOT NULL DEFAULT 0,
    skip_at     TIMESTAMPTZ,
    -- fresh_run: times in a row "换换口味" showed the tag and it was not
    -- opened; fresh_until: not shown there until then (RC83)
    fresh_run   SMALLINT NOT NULL DEFAULT 0,
    fresh_until TIMESTAMPTZ,
    -- under: for a keyword, the tag of the post it was last met on (the
    -- reader's page lists their words under their tags)
    under       INT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, kind, ref_id)
);
-- how many people like a tag or a word (the platform's pages)
CREATE INDEX customer_interests_ref ON customer_interests (kind, ref_id);

-- How close a reader is to a writer (c: a person, b: a brand) and which
-- form they like (f: 0 pictures and text, 1 videos): RC41.
CREATE TABLE customer_affinity (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('c', 'b', 'f')),
    ref_id      BIGINT NOT NULL,
    w           REAL NOT NULL DEFAULT 0 CHECK (w >= 0),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, kind, ref_id)
);

-- "不感兴趣" (RC68): the post it was said of, and which of the three was
-- meant: the post alone, its writer, or its kind (tag_id). The post is not
-- recommended to them again (RC54); taken back, the line goes.
CREATE TABLE post_feedback (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    post_id     BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('post', 'author', 'tag')),
    tag_id      INT REFERENCES reco_tags(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, post_id)
);
CREATE INDEX post_feedback_post ON post_feedback (post_id, created_at);
CREATE INDEX post_feedback_day ON post_feedback (created_at);

-- "不看这位作者": not recommended any more; no block, the writer is not
-- told, their page and "关注" are as before.
CREATE TABLE customer_quiet_authors (
    -- id: what the reader's page takes a line back by
    id          BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('c', 'b')),
    author_id   BIGINT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, kind, author_id)
);

-- The reader's own settings (RC69): reco_on, "按我的兴趣推荐"; reco_orders,
-- their orders may say what they like (the kind of store alone); reco_mix,
-- more of the city, even, or more from everywhere (RC12); reco_asked_at,
-- when they were asked to pick interests (once, RC48); reco_reset_at, when
-- they last cleared what "推荐" remembers of them.
ALTER TABLE community_profiles
    ADD COLUMN reco_on BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN reco_orders BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN reco_mix TEXT NOT NULL DEFAULT 'even' CHECK (reco_mix IN ('local', 'even', 'wide')),
    ADD COLUMN reco_asked_at TIMESTAMPTZ,
    ADD COLUMN reco_reset_at TIMESTAMPTZ;

-- the orders whose kind of store was written to their customers' interests
ALTER TABLE post_attribution ADD COLUMN taste_until TIMESTAMPTZ NOT NULL DEFAULT now();

-- via: "换换口味" has its own line among where a post was met
ALTER TABLE post_seen DROP CONSTRAINT post_seen_via_check;
ALTER TABLE post_seen ADD CONSTRAINT post_seen_via_check
    CHECK (via IN ('', 'rec:city', 'rec:follow', 'rec:hot', 'rec:country', 'rec:world', 'rec:trial', 'rec:fresh', 'near', 'hot', 'more'));

-- +goose Down
DELETE FROM post_seen WHERE via = 'rec:fresh';
ALTER TABLE post_seen DROP CONSTRAINT post_seen_via_check;
ALTER TABLE post_seen ADD CONSTRAINT post_seen_via_check
    CHECK (via IN ('', 'rec:city', 'rec:follow', 'rec:hot', 'rec:country', 'rec:world', 'rec:trial', 'near', 'hot', 'more'));
ALTER TABLE post_attribution DROP COLUMN taste_until;
ALTER TABLE community_profiles DROP COLUMN reco_on, DROP COLUMN reco_orders, DROP COLUMN reco_mix, DROP COLUMN reco_asked_at, DROP COLUMN reco_reset_at;
DROP TABLE customer_quiet_authors;
DROP TABLE post_feedback;
DROP TABLE customer_affinity;
DROP TABLE customer_interests;
