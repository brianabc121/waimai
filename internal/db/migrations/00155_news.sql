-- +goose Up

-- 新闻 (docs/NEWS_DESIGN.md), the first batch (§13): the platform's editors
-- write and publish; every signed-in customer reads, likes, saves, comments
-- and passes the news on; search engines read the pages.

-- 新闻编辑 (§6.10): an account of the platform's back office that sees the
-- news only. The platform's administrators write news too; one who has a row
-- here signs with its name, otherwise as "河马新闻编辑部".
CREATE TABLE news_editors (
    user_id    BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    -- the byline: a pen name is fine, but it stays the same (§7.6)
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    -- the author page /news/author/<slug>
    slug       TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,39}$'),
    bio        TEXT NOT NULL DEFAULT '' CHECK (length(bio) <= 300),
    -- the address of the editor's picture (news_images), or ''
    avatar     TEXT NOT NULL DEFAULT '',
    -- may review sensitive news, push, take down another's news, and run the
    -- sections, the licences, the complaints and the numbers (§6.10)
    can_review BOOLEAN NOT NULL DEFAULT false,
    active     BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- 栏目 (§5.2, §6.6, Q2): the platform renames, orders, adds and hides them.
CREATE TABLE news_sections (
    id           BIGSERIAL PRIMARY KEY,
    code         TEXT NOT NULL UNIQUE CHECK (code ~ '^[a-z][a-z0-9-]{1,30}$'),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 12),
    -- the name in the other languages ("多语言")
    names        JSONB NOT NULL DEFAULT '{}',
    sort         INT NOT NULL DEFAULT 0,
    -- where its news usually are: the visitor's country (or city), or everywhere (中国, 国际)
    scope        TEXT NOT NULL DEFAULT 'country' CHECK (scope IN ('country', 'global')),
    -- 安全提醒: a yellow mark before the title
    alert        BOOLEAN NOT NULL DEFAULT false,
    -- the comments of its news, unless the editor picks otherwise (§5.4)
    comment_mode TEXT NOT NULL DEFAULT 'open' CHECK (comment_mode IN ('open', 'review', 'off')),
    -- its news need a second editor before they go out (§6.3, Q6)
    review       BOOLEAN NOT NULL DEFAULT false,
    -- shown in 推荐
    in_feed      BOOLEAN NOT NULL DEFAULT true,
    -- the countries it shows in; empty: all
    countries    TEXT[] NOT NULL DEFAULT '{}',
    active       BOOLEAN NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO news_sections (code, name, sort, scope, alert, comment_mode, review) VALUES
    ('local', '本地', 10, 'country', false, 'open', false),
    ('visa', '签证移民', 20, 'country', false, 'open', false),
    ('safety', '安全提醒', 30, 'country', true, 'review', true),
    ('community', '华社活动', 40, 'country', false, 'open', false),
    ('life', '生活', 50, 'country', false, 'open', false),
    ('china', '中国', 60, 'global', false, 'review', true),
    ('world', '国际', 70, 'global', false, 'review', false);

-- 来源 (§4.2): where the news come from and what may be done with them. The
-- first batch keeps them by hand; the second reads their RSS.
CREATE TABLE news_sources (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    url         TEXT NOT NULL DEFAULT '',
    rss         TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'other' CHECK (kind IN ('gov', 'embassy', 'local', 'chinese', 'group', 'other')),
    country     TEXT NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    plaza_id    BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    lang        TEXT NOT NULL DEFAULT '',
    -- 能怎么用: only a link (the default), short quotes, the whole text under a licence, public (governments)
    use_kind    TEXT NOT NULL DEFAULT 'link' CHECK (use_kind IN ('link', 'quote', 'licensed', 'public')),
    trust       TEXT NOT NULL DEFAULT 'normal' CHECK (trust IN ('official', 'major', 'normal', 'watch')),
    every_min   INT NOT NULL DEFAULT 15 CHECK (every_min BETWEEN 5 AND 120),
    status      TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok', 'error', 'off')),
    fetched_at  TIMESTAMPTZ,
    error       TEXT NOT NULL DEFAULT '',
    error_since TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- 新闻的图 (§4.4): covers, pictures in the text, the editors' pictures. The
-- browser has drawn or shrunk them to a JPEG; served at /api/v1/images/<token>.
CREATE TABLE news_images (
    token      TEXT PRIMARY KEY,
    image      BYTEA,
    object     TEXT,
    w          INT NOT NULL DEFAULT 0,
    h          INT NOT NULL DEFAULT 0,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (image IS NOT NULL OR object IS NOT NULL)
);

-- 稿件 (§4.1, §8): a report, a brief, a licensed copy or a link.
CREATE TABLE news_articles (
    id             BIGSERIAL PRIMARY KEY,
    kind           TEXT NOT NULL DEFAULT 'report' CHECK (kind IN ('report', 'brief', 'repost', 'link')),
    status         TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'review', 'scheduled', 'published', 'removed')),
    lang           TEXT NOT NULL DEFAULT 'zh',
    title          TEXT NOT NULL DEFAULT '' CHECK (length(title) <= 60),
    dek            TEXT NOT NULL DEFAULT '' CHECK (length(dek) <= 120),
    -- the text as blocks: [{"t":"p","x":"…"}, {"t":"h","x":"…"}, {"t":"ul","items":[…]},
    -- {"t":"quote","x":"…","by":"…"}, {"t":"img","url":"…","w":…,"h":…,"credit":"…"}, {"t":"store","id":…}]
    body           JSONB NOT NULL DEFAULT '[]',
    -- 对你有什么影响: lines
    impact         JSONB NOT NULL DEFAULT '[]',
    -- {"url","w","h","small","credit_kind","credit"}; credit_kind: own, licensed, public, stock, title
    cover          JSONB,
    section_id     BIGINT NOT NULL REFERENCES news_sections(id),
    -- global: every country with news; country: one country; city: one city of the plaza
    scope          TEXT NOT NULL DEFAULT 'country' CHECK (scope IN ('global', 'country', 'city')),
    country        TEXT NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    plaza_id       BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    weight         TEXT NOT NULL DEFAULT 'normal' CHECK (weight IN ('normal', 'important', 'top')),
    pinned_until   TIMESTAMPTZ,
    -- 涉及案件 / 伤亡 / 政治宗教民族 / 未成年人: case, casualty, politics, minor (§6.3)
    sensitive      TEXT[] NOT NULL DEFAULT '{}',
    -- 待证实: one source to be watched only (§4.3 rule 2)
    unconfirmed    BOOLEAN NOT NULL DEFAULT false,
    comment_mode   TEXT NOT NULL DEFAULT 'open' CHECK (comment_mode IN ('open', 'review', 'off')),
    comment_days   INT NOT NULL DEFAULT 7 CHECK (comment_days BETWEEN 0 AND 365),
    -- the comments close then (Q8); set when it goes out, changed by an editor
    comments_until TIMESTAMPTZ,
    push           BOOLEAN NOT NULL DEFAULT false,
    used_ai        BOOLEAN NOT NULL DEFAULT false,
    -- [{"source_id","name","url","title","lang","use"}]; use: ref, quote, image
    sources        JSONB NOT NULL DEFAULT '[]',
    -- the editor's checklist: what is ticked (§6.3)
    checks         JSONB NOT NULL DEFAULT '{}',
    link_url       TEXT NOT NULL DEFAULT '',
    author_id      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reviewer_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    submitted_at   TIMESTAMPTZ,
    -- why the reviewer sent it back
    review_note    TEXT NOT NULL DEFAULT '',
    publish_at     TIMESTAMPTZ,
    published_at   TIMESTAMPTZ,
    -- the text last changed (dateModified): comments and likes do not count
    modified_at    TIMESTAMPTZ,
    removed_at     TIMESTAMPTZ,
    removed_reason TEXT NOT NULL DEFAULT '',
    removed_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- translations a reader asked for, by language
    tr             JSONB NOT NULL DEFAULT '{}',
    likes          INT NOT NULL DEFAULT 0,
    comments       INT NOT NULL DEFAULT 0,
    saves          INT NOT NULL DEFAULT 0,
    shares         INT NOT NULL DEFAULT 0,
    views          INT NOT NULL DEFAULT 0,
    -- what the search looks in: the title and the lead
    search         TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_articles_out ON news_articles (published_at DESC) WHERE status = 'published';
CREATE INDEX news_articles_desk ON news_articles (status, updated_at DESC);
CREATE INDEX news_articles_due ON news_articles (publish_at) WHERE status = 'scheduled';
CREATE INDEX news_articles_author ON news_articles (author_id, published_at DESC) WHERE status = 'published';
CREATE INDEX news_articles_search ON news_articles USING gin (search gin_trgm_ops) WHERE status = 'published';

-- 版本 (§6.3): each save of a published news, who and what, and why when a fact changed
CREATE TABLE news_versions (
    id         BIGSERIAL PRIMARY KEY,
    article_id BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    title      TEXT NOT NULL,
    dek        TEXT NOT NULL,
    body       JSONB NOT NULL,
    impact     JSONB NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_versions_article ON news_versions (article_id, id DESC);

-- 参考资料 (§6.3): what the editor pasted, for the editors and the checks
-- only, never shown; emptied after 30 days
CREATE TABLE news_refs (
    article_id BIGINT PRIMARY KEY REFERENCES news_articles(id) ON DELETE CASCADE,
    text       TEXT NOT NULL CHECK (length(text) <= 30000),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 更正记录 (§4.3 rule 7): shown at the end of the news
CREATE TABLE news_corrections (
    id         BIGSERIAL PRIMARY KEY,
    article_id BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    note       TEXT NOT NULL CHECK (length(note) BETWEEN 1 AND 300),
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX news_corrections_article ON news_corrections (article_id, id);

-- 有用 and 收藏 (§5.4)
CREATE TABLE news_likes (
    article_id  BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (article_id, customer_id)
);
CREATE INDEX news_likes_customer ON news_likes (customer_id, created_at);
CREATE TABLE news_saves (
    article_id  BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (article_id, customer_id)
);
CREATE INDEX news_saves_customer ON news_saves (customer_id, created_at DESC);

-- 评论 (§5.4): as post_comments; an editor answers as 河马新闻 (author 'editor')
CREATE TABLE news_comments (
    id          BIGSERIAL PRIMARY KEY,
    article_id  BIGINT NOT NULL REFERENCES news_articles(id) ON DELETE CASCADE,
    parent_id   BIGINT REFERENCES news_comments(id) ON DELETE CASCADE,
    reply_to    BIGINT REFERENCES news_comments(id) ON DELETE SET NULL,
    author      TEXT NOT NULL CHECK (author IN ('customer', 'editor')),
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    editor_id   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    body        TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1500),
    lang        TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL CHECK (status IN ('checking', 'pending', 'published', 'folded', 'removed', 'deleted')),
    held        BOOLEAN NOT NULL DEFAULT false,
    -- 编辑精选 (§5.4): at most three a news
    picked_at   TIMESTAMPTZ,
    likes       INT NOT NULL DEFAULT 0,
    same_key    TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    gone_at     TIMESTAMPTZ,
    tr          JSONB NOT NULL DEFAULT '{}',
    CHECK ((author = 'customer') = (customer_id IS NOT NULL))
);
CREATE INDEX news_comments_article ON news_comments (article_id, id);
CREATE INDEX news_comments_customer ON news_comments (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX news_comments_same ON news_comments (same_key, created_at) WHERE same_key <> '';
CREATE TABLE news_comment_likes (
    comment_id  BIGINT NOT NULL REFERENCES news_comments(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, customer_id)
);
CREATE INDEX news_comment_likes_customer ON news_comment_likes (customer_id, created_at);

-- 发到广场 (§5.5): a customer's post that passes a news on
ALTER TABLE posts ADD COLUMN news_id BIGINT REFERENCES news_articles(id) ON DELETE SET NULL;

-- the platform opens the channel by country (§5.1)
ALTER TABLE channel_countries ADD COLUMN news_on BOOLEAN NOT NULL DEFAULT true;

-- a comment of a news is reported and decided as the community's are. Other
-- migrations change these lists too, in any order, so this adds to them.
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['news_comment']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['news_comment']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['news_comment'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM moderation_actions WHERE target_kind = 'news_comment';
DELETE FROM moderation_cases WHERE target_kind = 'news_comment';
DELETE FROM content_reports WHERE target_kind = 'news_comment';
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['news_comment']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['news_comment']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['news_comment'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.more) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE channel_countries DROP COLUMN news_on;
ALTER TABLE posts DROP COLUMN news_id;
DROP TABLE news_comment_likes;
DROP TABLE news_comments;
DROP TABLE news_saves;
DROP TABLE news_likes;
DROP TABLE news_corrections;
DROP TABLE news_refs;
DROP TABLE news_versions;
DROP TABLE news_articles;
DROP TABLE news_images;
DROP TABLE news_sources;
DROP TABLE news_sections;
DROP TABLE news_editors;
