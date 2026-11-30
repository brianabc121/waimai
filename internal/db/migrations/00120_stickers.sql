-- Stickers and GIFs in conversations (docs/STICKER_DESIGN.md). The platform
-- adds them in its back office; a message carries only the sticker's number
-- ({"t":"sticker","id":…}), and whoever opens it looks the sticker up as it
-- is now. Static stickers come in packs (表情组), GIFs in categories (分类),
-- one GIF in any number of them.

-- +goose Up
CREATE TABLE sticker_packs (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    -- the pack the system ships ('hippo'): it can be changed and switched off, not deleted
    builtin     TEXT UNIQUE,
    -- the sticker shown on the pack's tab; NULL: its first
    icon_id     BIGINT,
    sort        INT NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('on', 'off')),
    -- a pack of a season shows only within these
    show_from   TIMESTAMPTZ,
    show_to     TIMESTAMPTZ,
    -- whether customers may send its stickers (the stores always may)
    customer_ok BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sticker_categories (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    -- NULL: the GIF of the category sent most in 7 days
    cover_id    BIGINT,
    sort        INT NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('on', 'off')),
    -- a festival's category: shown, and first, only within these
    show_from   TIMESTAMPTZ,
    show_to     TIMESTAMPTZ,
    -- the words over the category's grid; empty: its GIFs' commonest tags
    filters     TEXT[] NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE stickers (
    id            BIGSERIAL PRIMARY KEY,
    kind          TEXT NOT NULL CHECK (kind IN ('static', 'gif')),
    pack_id       BIGINT REFERENCES sticker_packs(id) ON DELETE SET NULL,
    -- the stickers the system ships: 'hippo:<n>'
    builtin       TEXT UNIQUE,
    name          TEXT NOT NULL,
    -- what it says: the lists, notices, the message assistant and screen readers
    -- read this; '' is the name
    meaning       TEXT NOT NULL DEFAULT '',
    tags          TEXT[] NOT NULL DEFAULT '{}',
    emojis        TEXT[] NOT NULL DEFAULT '{}',
    -- who may send it. default: a static sticker anybody, a GIF customers as
    -- the platform's setting says and stores with the store membership
    customer_send TEXT NOT NULL DEFAULT 'default' CHECK (customer_send IN ('default', 'yes', 'no')),
    store_send    TEXT NOT NULL DEFAULT 'default' CHECK (store_send IN ('default', 'member', 'all')),
    -- shown to the panels of these languages only; empty: all
    langs         TEXT[] NOT NULL DEFAULT '{}',
    show_from     TIMESTAMPTZ,
    show_to       TIMESTAMPTZ,
    -- deleted: taken away for good (a complaint about rights); its files are
    -- gone and old messages show it is no longer there
    status        TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'on', 'off', 'deleted')),
    delete_reason TEXT NOT NULL DEFAULT '',
    -- pin: first in "everybody sends"; out: never in it
    hot           TEXT NOT NULL DEFAULT '' CHECK (hot IN ('', 'pin', 'out')),
    sort          INT NOT NULL DEFAULT 0,
    -- the frame the still picture is made of
    still_ms      INT NOT NULL DEFAULT 0,
    width         INT NOT NULL DEFAULT 0,
    height        INT NOT NULL DEFAULT 0,
    duration_ms   INT NOT NULL DEFAULT 0,
    frames        INT NOT NULL DEFAULT 1,
    orig_name     TEXT NOT NULL DEFAULT '',
    orig_mime     TEXT NOT NULL DEFAULT '',
    orig_size     INT NOT NULL DEFAULT 0,
    -- of the original: the same file is not added twice
    sha256        TEXT NOT NULL DEFAULT '',
    -- a perceptual hash of the still: files that look alike are pointed out
    phash         BIGINT NOT NULL DEFAULT 0,
    created_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE UNIQUE INDEX stickers_sha ON stickers (sha256) WHERE sha256 <> '' AND status <> 'deleted';
CREATE INDEX stickers_pack ON stickers (pack_id, sort, id) WHERE status <> 'deleted';
CREATE INDEX stickers_kind ON stickers (kind, status, created_at);
ALTER TABLE sticker_packs ADD CONSTRAINT sticker_packs_icon FOREIGN KEY (icon_id) REFERENCES stickers(id) ON DELETE SET NULL;
ALTER TABLE sticker_categories ADD CONSTRAINT sticker_categories_cover FOREIGN KEY (cover_id) REFERENCES stickers(id) ON DELETE SET NULL;

CREATE TABLE sticker_category_items (
    category_id BIGINT NOT NULL REFERENCES sticker_categories(id) ON DELETE CASCADE,
    sticker_id  BIGINT NOT NULL REFERENCES stickers(id) ON DELETE CASCADE,
    sort        INT NOT NULL DEFAULT 0,
    PRIMARY KEY (category_id, sticker_id)
);
CREATE INDEX sticker_category_items_sticker ON sticker_category_items (sticker_id);

-- The files a sticker is shown with (§12.1): send (the message), panel (a
-- cell of the panel), still (before it plays, after 5 seconds) and gif (for
-- old phones). In the database (data) or the public bucket of the object
-- store (object: the token of its row in uploads).
CREATE TABLE sticker_files (
    id         BIGSERIAL PRIMARY KEY,
    sticker_id BIGINT NOT NULL REFERENCES stickers(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('send', 'panel', 'still', 'gif')),
    -- its address: /api/v1/sticker-files/<token>.<ext>
    token      TEXT NOT NULL UNIQUE,
    mime       TEXT NOT NULL,
    size       INT NOT NULL,
    width      INT NOT NULL DEFAULT 0,
    height     INT NOT NULL DEFAULT 0,
    data       BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (sticker_id, role)
);

-- The file the platform uploaded, kept and never sent (the private bucket).
CREATE TABLE sticker_originals (
    sticker_id BIGINT PRIMARY KEY REFERENCES stickers(id) ON DELETE CASCADE,
    mime       TEXT NOT NULL,
    size       INT NOT NULL,
    data       BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Words a sticker is found by (§10.1): its name, meaning, tags, emoji, the
-- name of its categories and, made by the system, the pinyin, the initials,
-- the traditional characters and the name in the other languages. Each is
-- kept lower case, half width and without spaces.
CREATE TABLE sticker_terms (
    sticker_id BIGINT NOT NULL REFERENCES stickers(id) ON DELETE CASCADE,
    term       TEXT NOT NULL,
    source     TEXT NOT NULL CHECK (source IN ('name', 'meaning', 'tag', 'emoji', 'category', 'pinyin', 'initials', 'hant', 'tr')),
    lang       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (sticker_id, term, source)
);
CREATE INDEX sticker_terms_term ON sticker_terms (term text_pattern_ops);
CREATE INDEX sticker_terms_trgm ON sticker_terms USING gin (term gin_trgm_ops);

-- A search of one of these words is a search of them all.
CREATE TABLE sticker_synonyms (
    id         BIGSERIAL PRIMARY KEY,
    words      TEXT[] NOT NULL CHECK (cardinality(words) >= 2),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO sticker_synonyms (words) VALUES
    ('{谢谢,感谢,多谢,谢了,thanks,thankyou,thx,tq,🙏}'),
    ('{好的,好,ok,okay,收到,没问题,嗯嗯,👌}'),
    ('{催单,催,快点,快一点,等餐,饿了,hurry}'),
    ('{抱歉,对不起,不好意思,sorry,🙇}'),
    ('{晚安,睡觉,goodnight,gn,🌙}'),
    ('{早上好,早安,早,morning,☀️}'),
    ('{拜拜,再见,bye,👋}'),
    ('{赞,棒,好评,厉害,👍}'),
    ('{比心,爱你,love,❤️}'),
    ('{开心,高兴,哈哈,happy,😄}');

-- Each one's own "frequently used" (§11.1): a customer, a store (the whole
-- store, Q13) or an administrator. score = old × 0.5^(days since ÷ 7) + 1.
CREATE TABLE sticker_uses (
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    admin_id    BIGINT REFERENCES users(id) ON DELETE CASCADE,
    sticker_id  BIGINT NOT NULL REFERENCES stickers(id) ON DELETE CASCADE,
    score       DOUBLE PRECISION NOT NULL,
    last_at     TIMESTAMPTZ NOT NULL,
    CHECK (num_nonnulls(customer_id, branch_id, admin_id) = 1)
);
CREATE UNIQUE INDEX sticker_uses_who ON sticker_uses (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), sticker_id);

-- Favourites (§11.3, Q11): 100 each at most.
CREATE TABLE sticker_favs (
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    admin_id    BIGINT REFERENCES users(id) ON DELETE CASCADE,
    sticker_id  BIGINT NOT NULL REFERENCES stickers(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(customer_id, branch_id, admin_id) = 1)
);
CREATE UNIQUE INDEX sticker_favs_who ON sticker_favs (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), sticker_id);

-- How often each was sent a day, by customers, stores and the platform (§11.2).
-- Counts only: never who sent what to whom.
CREATE TABLE sticker_daily (
    day        DATE NOT NULL,
    sticker_id BIGINT NOT NULL REFERENCES stickers(id) ON DELETE CASCADE,
    side       TEXT NOT NULL CHECK (side IN ('customer', 'store', 'platform')),
    n          INT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, sticker_id, side)
);
CREATE INDEX sticker_daily_sticker ON sticker_daily (sticker_id, day);

-- Searches a day (§9.5): how often a word was looked for, found nothing, led
-- to a sticker sent. Never who searched.
CREATE TABLE sticker_search_daily (
    day      DATE NOT NULL,
    term     TEXT NOT NULL,
    searches INT NOT NULL DEFAULT 0,
    empty    INT NOT NULL DEFAULT 0,
    picked   INT NOT NULL DEFAULT 0,
    -- "noted, a sticker is to be found for it"
    noted    BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (day, term)
);

-- The platform's settings of stickers. version goes up with every change of
-- a sticker, a pack or a category: the panels read theirs again.
CREATE TABLE sticker_settings (
    id           INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    -- Q2: customers send GIFs, free
    customer_gif BOOLEAN NOT NULL DEFAULT true,
    version      BIGINT NOT NULL DEFAULT 1,
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO sticker_settings (id) VALUES (1);

-- The store membership (商家会员, §8): a store sends GIFs while it is one.
-- The platform opens it in its back office once it has been paid outside
-- this system, or gives a trial or a gift; pay_note is words only, never an
-- amount in any account (Q23). A row is never changed but to stop it early
-- (with the reason); a renewal is a new row from the end of the last one.
CREATE TABLE branch_memberships (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('paid', 'trial', 'gift')),
    starts_at   TIMESTAMPTZ NOT NULL,
    ends_at     TIMESTAMPTZ NOT NULL CHECK (ends_at > starts_at),
    pay_note    TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '',
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    stopped_at  TIMESTAMPTZ,
    stop_reason TEXT NOT NULL DEFAULT '',
    stopped_by  BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX branch_memberships_branch ON branch_memberships (branch_id, ends_at);

-- The reminders sent before a membership ends (Q25): 7 days and 1 day before.
CREATE TABLE membership_reminders (
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    ends_at   TIMESTAMPTZ NOT NULL,
    days      INT NOT NULL,
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, ends_at, days)
);

-- An owner tapped "ask the platform to open it" (§9.6 "想开通").
CREATE TABLE membership_asks (
    branch_id BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    asked_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    asked_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- What the store membership pages say about the price and how to reach the
-- platform: the platform writes it (Q3), no price is in the code.
CREATE TABLE membership_settings (
    id         INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    price_note TEXT NOT NULL DEFAULT '',
    wechat     TEXT NOT NULL DEFAULT 'abcfood123',
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO membership_settings (id) VALUES (1);

ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_kind_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_kind_check
    CHECK (kind IN ('text','image','order','system','cards','sticker'));
ALTER TABLE support_messages DROP CONSTRAINT support_messages_kind_check;
ALTER TABLE support_messages ADD CONSTRAINT support_messages_kind_check
    CHECK (kind IN ('text','image','order','cards','sticker'));

-- +goose Down
DELETE FROM support_messages WHERE kind = 'sticker';
DELETE FROM chat_messages WHERE kind = 'sticker';
ALTER TABLE support_messages DROP CONSTRAINT support_messages_kind_check;
ALTER TABLE support_messages ADD CONSTRAINT support_messages_kind_check CHECK (kind IN ('text','image','order','cards'));
ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_kind_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_kind_check CHECK (kind IN ('text','image','order','system','cards'));
DROP TABLE membership_settings;
DROP TABLE membership_asks;
DROP TABLE membership_reminders;
DROP TABLE branch_memberships;
DROP TABLE sticker_settings;
DROP TABLE sticker_search_daily;
DROP TABLE sticker_daily;
DROP TABLE sticker_favs;
DROP TABLE sticker_uses;
DROP TABLE sticker_synonyms;
DROP TABLE sticker_terms;
DROP TABLE sticker_originals;
DROP TABLE sticker_files;
DROP TABLE sticker_category_items;
ALTER TABLE sticker_categories DROP CONSTRAINT sticker_categories_cover;
ALTER TABLE sticker_packs DROP CONSTRAINT sticker_packs_icon;
DROP TABLE stickers;
DROP TABLE sticker_categories;
DROP TABLE sticker_packs;
