-- Store posts and the moderation under them (docs/FEED_PLAZA_DESIGN.md,
-- first part, §5, §6, §11): a brand writes posts like a WeChat Moments feed,
-- customers like them and comment, the store answers and folds comments,
-- and the platform checks what is written: a word list, contact details,
-- a model, reports, one queue of cases, what was decided and the notices,
-- and one appeal against each decision.

-- +goose Up

-- One post. In this part only brands write (author 'brand'); customers'
-- posts in the plaza come with the second part.
CREATE TABLE posts (
    id          BIGSERIAL PRIMARY KEY,
    author      TEXT NOT NULL CHECK (author IN ('brand', 'customer')),
    -- a brand's post: the store and the brand; a customer's: the customer
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    -- the member of staff who wrote it
    by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    body        TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 4000),
    -- the language it was written in (the writer's page), for "translate"
    lang        TEXT NOT NULL DEFAULT '',
    -- the template it started from: new, special, event, closed, soldout or ''
    template    TEXT NOT NULL DEFAULT '',
    -- pictures [{"t":"image","url","w","h"}] or one video [{"t":"video","url","poster","w","h","media"}]
    media       JSONB NOT NULL DEFAULT '[]',
    -- cards [{"k","id","b"}], as in card messages (docs/CARD_MESSAGE_DESIGN.md)
    cards       JSONB NOT NULL DEFAULT '[]',
    -- scheduled: waits for publish_at; checking: the model is reading it;
    -- pending: held for the platform (only the writer sees it, "审核中");
    -- folded: reported enough to be hidden until the platform decides;
    -- removed: taken down by the platform; deleted: by the writer
    status      TEXT NOT NULL CHECK (status IN ('scheduled', 'checking', 'pending', 'published', 'folded', 'removed', 'deleted')),
    -- held for the platform before going out: shown again as published once kept
    held        BOOLEAN NOT NULL DEFAULT false,
    comments_on BOOLEAN NOT NULL DEFAULT true,
    pinned_at   TIMESTAMPTZ,
    publish_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    edited_at   TIMESTAMPTZ,
    -- removed or deleted: the platform keeps it 90 days, then it is gone (Q30)
    gone_at     TIMESTAMPTZ,
    likes       INT NOT NULL DEFAULT 0,
    comments    INT NOT NULL DEFAULT 0,
    -- translations of the body by language ('' while one is being made)
    tr          JSONB NOT NULL DEFAULT '{}',
    CHECK ((author = 'brand') = (brand_id IS NOT NULL)),
    CHECK ((author = 'customer') = (customer_id IS NOT NULL)),
    CHECK (author <> 'brand' OR branch_id IS NOT NULL)
);
CREATE INDEX posts_brand ON posts (brand_id, publish_at DESC) WHERE author = 'brand';
CREATE INDEX posts_branch ON posts (branch_id, created_at DESC);
CREATE INDEX posts_customer ON posts (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX posts_due ON posts (publish_at) WHERE status = 'scheduled';
CREATE INDEX posts_gone ON posts (gone_at) WHERE gone_at IS NOT NULL;

-- A comment, or an answer to one: one level only (parent_id is the comment
-- answered at the top; reply_to the one whose writer is named).
CREATE TABLE post_comments (
    id          BIGSERIAL PRIMARY KEY,
    post_id     BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    parent_id   BIGINT REFERENCES post_comments(id) ON DELETE CASCADE,
    reply_to    BIGINT REFERENCES post_comments(id) ON DELETE SET NULL,
    author      TEXT NOT NULL CHECK (author IN ('customer', 'brand')),
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    body        TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1500),
    lang        TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL CHECK (status IN ('checking', 'pending', 'published', 'folded', 'removed', 'deleted')),
    held        BOOLEAN NOT NULL DEFAULT false,
    -- folded by the store (Q8): shown behind "有 1 条评论被商家折叠 · 查看"
    store_folded_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    gone_at     TIMESTAMPTZ,
    tr          JSONB NOT NULL DEFAULT '{}',
    CHECK ((author = 'customer') = (customer_id IS NOT NULL)),
    CHECK ((author = 'brand') = (brand_id IS NOT NULL))
);
CREATE INDEX post_comments_post ON post_comments (post_id, id);
CREATE INDEX post_comments_customer ON post_comments (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX post_comments_gone ON post_comments (gone_at) WHERE gone_at IS NOT NULL;

CREATE TABLE post_likes (
    post_id     BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (post_id, customer_id)
);
CREATE INDEX post_likes_customer ON post_likes (customer_id, created_at);

-- A post's video is kept as the store's promotional media are, but is not
-- one of the pictures at the top of the store page.
ALTER TABLE store_media ADD COLUMN purpose TEXT NOT NULL DEFAULT 'carousel' CHECK (purpose IN ('carousel', 'post'));

-- What a customer is in the community: the public number of their page
-- (never the customer's id), whether they said they are old enough and
-- took the rules, how long they may not write, what was held against them.
CREATE TABLE community_profiles (
    customer_id BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    handle      TEXT NOT NULL UNIQUE,
    age_ok_at   TIMESTAMPTZ,
    rules_ok_at TIMESTAMPTZ,
    -- no writing until then; 'infinity' for ever
    muted_until TIMESTAMPTZ,
    -- decisions held against them (overturned ones taken off), and the last one
    strikes     INT NOT NULL DEFAULT 0 CHECK (strikes >= 0),
    struck_at   TIMESTAMPTZ,
    -- the community switched off for them (said to be under age): reading only, their words hidden
    off_at      TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A report of a post, a comment or a person's page.
CREATE TABLE content_reports (
    id          BIGSERIAL PRIMARY KEY,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('post', 'comment', 'person')),
    target_id   BIGINT NOT NULL,
    -- a customer reports, or a store reports a comment under its post
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    reason      TEXT NOT NULL CHECK (reason IN ('illegal', 'sexual', 'violence', 'harass', 'privacy', 'scam', 'fake', 'spam', 'minor', 'other')),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 1500),
    -- what the report counts towards folding (§11.3)
    weight      NUMERIC(3,1) NOT NULL CHECK (weight > 0),
    case_id     BIGINT,
    -- what came of it, told to the reporter: removed or kept
    outcome     TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('', 'removed', 'kept')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((customer_id IS NULL) <> (branch_id IS NULL))
);
CREATE UNIQUE INDEX content_reports_once ON content_reports (target_kind, target_id, coalesce(customer_id, 0), coalesce(branch_id, 0));
CREATE INDEX content_reports_customer ON content_reports (customer_id, created_at) WHERE customer_id IS NOT NULL;
CREATE INDEX content_reports_case ON content_reports (case_id);

-- Something the platform has to look at: one open case per post, comment
-- or person, however many reasons it has.
CREATE TABLE moderation_cases (
    id           BIGSERIAL PRIMARY KEY,
    target_kind  TEXT NOT NULL CHECK (target_kind IN ('post', 'comment', 'person')),
    target_id    BIGINT NOT NULL,
    -- whose it is
    customer_id  BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    branch_id    BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    -- why: held before going out, the model, reports, a random check, a word
    -- added later, the same text again and again
    sources      TEXT[] NOT NULL,
    -- 1 hidden (folded, or held as against the rules), 2 held before going out, 3 the rest
    priority     INT NOT NULL CHECK (priority BETWEEN 1 AND 3),
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    ai_verdict   TEXT NOT NULL DEFAULT '' CHECK (ai_verdict IN ('', 'pass', 'suspect', 'violation', 'error')),
    ai_rule      INT NOT NULL DEFAULT 0 CHECK (ai_rule BETWEEN 0 AND 6),
    ai_reason    TEXT NOT NULL DEFAULT '',
    hit_words    TEXT[] NOT NULL DEFAULT '{}',
    report_score NUMERIC(6,1) NOT NULL DEFAULT 0,
    opened_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at    TIMESTAMPTZ,
    closed_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- keep, remove, or severe (§11.6: removed, muted for ever, evidence only)
    decision     TEXT NOT NULL DEFAULT '' CHECK (decision IN ('', 'keep', 'remove', 'severe')),
    rule         INT NOT NULL DEFAULT 0 CHECK (rule BETWEEN 0 AND 6),
    note         TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX moderation_cases_open ON moderation_cases (target_kind, target_id) WHERE status = 'open';
CREATE INDEX moderation_cases_queue ON moderation_cases (priority, opened_at) WHERE status = 'open';
CREATE INDEX moderation_cases_customer ON moderation_cases (customer_id, opened_at);
CREATE INDEX moderation_cases_branch ON moderation_cases (branch_id, opened_at);

-- What the platform did to a post, a comment or a person, with the notice
-- that told them and the one appeal they may make (§11.4, §11.5).
CREATE TABLE moderation_actions (
    id          BIGSERIAL PRIMARY KEY,
    case_id     BIGINT REFERENCES moderation_cases(id) ON DELETE SET NULL,
    -- remove: a post or a comment; mute: no writing for a while; cleanup:
    -- everything of a person over the last days; severe: §11.6
    kind        TEXT NOT NULL CHECK (kind IN ('remove', 'mute', 'cleanup', 'severe')),
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE SET NULL,
    target_kind TEXT NOT NULL DEFAULT '' CHECK (target_kind IN ('', 'post', 'comment')),
    target_id   BIGINT NOT NULL DEFAULT 0,
    -- the opening words the notice quotes
    excerpt     TEXT NOT NULL DEFAULT '',
    rule        INT NOT NULL DEFAULT 0 CHECK (rule BETWEEN 0 AND 6),
    -- found by the system (words, the model, reports) rather than a person looking first
    auto        BOOLEAN NOT NULL DEFAULT false,
    until       TIMESTAMPTZ,
    days        INT NOT NULL DEFAULT 0,
    removed     INT NOT NULL DEFAULT 0,
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
    by_admin    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    appeal      TEXT NOT NULL DEFAULT '' CHECK (appeal IN ('', 'open', 'upheld', 'overturned')),
    appeal_text TEXT NOT NULL DEFAULT '' CHECK (length(appeal_text) <= 3000),
    appeal_at   TIMESTAMPTZ,
    appeal_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    appeal_done_at TIMESTAMPTZ,
    appeal_note TEXT NOT NULL DEFAULT '' CHECK (length(appeal_note) <= 1000),
    -- a mute lifted early
    lifted_at   TIMESTAMPTZ,
    -- what a clean-up took down [{"k":"post"|"comment","id"}], put back if the appeal wins
    targets     JSONB NOT NULL DEFAULT '[]',
    CHECK ((customer_id IS NULL) <> (branch_id IS NULL))
);
CREATE INDEX moderation_actions_customer ON moderation_actions (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX moderation_actions_branch ON moderation_actions (branch_id, created_at DESC) WHERE branch_id IS NOT NULL;
CREATE INDEX moderation_actions_appeals ON moderation_actions (appeal_at) WHERE appeal = 'open';

-- The word list (§11.1): block stops the words going out, watch holds them
-- for the platform, rude asks the writer first whether they mean it.
CREATE TABLE community_words (
    id         BIGSERIAL PRIMARY KEY,
    word       TEXT NOT NULL UNIQUE CHECK (length(word) BETWEEN 1 AND 100),
    kind       TEXT NOT NULL CHECK (kind IN ('block', 'watch', 'rude')),
    rule       INT NOT NULL DEFAULT 0 CHECK (rule BETWEEN 0 AND 6),
    hits       INT NOT NULL DEFAULT 0,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The platform's rules of the community: one row, the numbers as JSON over
-- the defaults in the code (community.go).
CREATE TABLE community_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

ALTER TABLE customer_messages DROP CONSTRAINT customer_messages_kind_check;
ALTER TABLE customer_messages ADD CONSTRAINT customer_messages_kind_check
    CHECK (kind IN ('order', 'service', 'wallet', 'community'));

-- when the store last read its posts' comments: newer ones put a dot on the menu (§16)
ALTER TABLE branches ADD COLUMN posts_seen_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE branches DROP COLUMN posts_seen_at;
DELETE FROM customer_messages WHERE kind = 'community';
ALTER TABLE customer_messages DROP CONSTRAINT customer_messages_kind_check;
ALTER TABLE customer_messages ADD CONSTRAINT customer_messages_kind_check CHECK (kind IN ('order', 'service', 'wallet'));
DROP TABLE community_settings;
DROP TABLE community_words;
DROP TABLE moderation_actions;
DROP TABLE moderation_cases;
DROP TABLE content_reports;
DROP TABLE community_profiles;
DELETE FROM store_media WHERE purpose = 'post';
ALTER TABLE store_media DROP COLUMN purpose;
DROP TABLE post_likes;
DROP TABLE post_comments;
DROP TABLE posts;
