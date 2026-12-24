-- +goose Up
-- 活动召集 (docs/MEETUP_DESIGN.md): someone names a time, a place and what
-- for, and how many; others sign up, and it is on once enough came. The
-- platform never handles money here: a fee is words (HZ11, HZ66). Each
-- meetup has one post (posts.meetup_id): its comments are the meetup's
-- talk, and it is checked, reported and taken down as the plaza's posts are.

-- the platform's numbers (§11): one row
CREATE TABLE meetup_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE meetups (
    id            BIGSERIAL PRIMARY KEY,
    -- its link, /events/<code> (HZ32); a new one when the host changes it
    code          TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{8}$'),
    -- who holds it: a customer, or a brand of a store (the third part)
    host_kind     TEXT NOT NULL CHECK (host_kind IN ('customer', 'brand')),
    customer_id   BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    brand_id      BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    branch_id     BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    by_user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    title         TEXT NOT NULL CHECK (char_length(title) BETWEEN 4 AND 40),
    intro         TEXT NOT NULL DEFAULT '' CHECK (char_length(intro) <= 1000),
    lang          TEXT NOT NULL DEFAULT '',
    category      TEXT NOT NULL CHECK (category IN ('food', 'sport', 'outdoor', 'hobby', 'family', 'learn', 'festival',
                                                    'charity', 'hometown', 'store', 'other')),
    -- pictures as a post's [{"t":"image","url","w","h"}]: the first is the cover
    photos        JSONB NOT NULL DEFAULT '[]',
    starts_at     TIMESTAMPTZ NOT NULL,
    ends_at       TIMESTAMPTZ NOT NULL,
    -- the clock of the place, its times are shown in
    tz            TEXT NOT NULL DEFAULT '',
    -- public: a place on the map; store: one of the stores here; private: a
    -- home or an office, its line shown to those let in only (HZ6, HZ58)
    place_kind    TEXT NOT NULL CHECK (place_kind IN ('public', 'store', 'private')),
    place_name    TEXT NOT NULL DEFAULT '' CHECK (char_length(place_name) <= 60),
    place_line    TEXT NOT NULL DEFAULT '' CHECK (char_length(place_line) <= 200),
    lat           DOUBLE PRECISION NOT NULL,
    lng           DOUBLE PRECISION NOT NULL,
    -- the city of the address there (Makati), the city of the plaza, the country
    area          TEXT NOT NULL DEFAULT '' CHECK (char_length(area) <= 80),
    plaza_id      BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    country_code  TEXT NOT NULL DEFAULT '',
    -- the store it is at (place_kind store), as one of its brands
    at_branch_id  BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    at_brand_id   BIGINT REFERENCES brands(id) ON DELETE SET NULL,
    -- the host counts: at least and at most, with friends (HZ7, HZ56)
    min_people    INT CHECK (min_people IS NULL OR min_people >= 3),
    max_people    INT NOT NULL CHECK (max_people BETWEEN 3 AND 500),
    plus_max      INT NOT NULL DEFAULT 0 CHECK (plus_max BETWEEN 0 AND 5),
    closes_at     TIMESTAMPTZ NOT NULL,
    -- approve: sign-ups wait for the host (HZ9); questions: up to three (HZ10)
    approve       BOOLEAN NOT NULL DEFAULT false,
    questions     JSONB NOT NULL DEFAULT '[]',
    -- the fee in words only (HZ11): free, aa, pay, or class (a store's class, the third part)
    fee_kind      TEXT NOT NULL DEFAULT 'free' CHECK (fee_kind IN ('free', 'aa', 'pay', 'class')),
    fee_text      TEXT NOT NULL DEFAULT '' CHECK (char_length(fee_text) <= 60),
    -- public: the channel, search; groups: the groups it went to; link: whoever has it (HZ12)
    audience      TEXT NOT NULL DEFAULT 'public' CHECK (audience IN ('public', 'groups', 'link')),
    -- the people going are shown to each other (HZ17)
    list_shown    BOOLEAN NOT NULL DEFAULT true,
    -- open: taking sign-ups; on: enough came by the deadline (成行); cancelled
    -- by its host or for too few; done once over; removed by the platform
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'on', 'cancelled', 'done', 'removed')),
    -- why it ended: host (with the host's words), few, nobody, platform
    end_why       TEXT NOT NULL DEFAULT '' CHECK (end_why IN ('', 'host', 'few', 'nobody', 'platform')),
    end_note      TEXT NOT NULL DEFAULT '' CHECK (char_length(end_note) <= 200),
    ended_at      TIMESTAMPTZ,
    -- called off within a day of its start (HZ22): the host's record says so
    late_cancel   BOOLEAN NOT NULL DEFAULT false,
    -- its post: the talk, the likes, the checks (one post a meetup)
    post_id       BIGINT REFERENCES posts(id) ON DELETE SET NULL,
    -- how many, the host and friends counted (kept by the sign-ups)
    going         INT NOT NULL DEFAULT 1 CHECK (going >= 0),
    interested    INT NOT NULL DEFAULT 0 CHECK (interested >= 0),
    -- time or place moved since the first sign-up (HZ14: twice at most); the deadline put off once
    moves         INT NOT NULL DEFAULT 0 CHECK (moves BETWEEN 0 AND 2),
    extended      BOOLEAN NOT NULL DEFAULT false,
    -- the reminders sent: eve (the evening before), soon (two hours before), few (3 places left)
    told          TEXT[] NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((host_kind = 'customer') = (customer_id IS NOT NULL)),
    CHECK ((host_kind = 'brand') = (brand_id IS NOT NULL AND branch_id IS NOT NULL)),
    CHECK (ends_at > starts_at),
    CHECK (closes_at <= starts_at),
    CHECK (min_people IS NULL OR min_people <= max_people),
    CHECK (place_kind <> 'store' OR at_branch_id IS NOT NULL OR status IN ('cancelled', 'done', 'removed'))
);
CREATE INDEX meetups_customer ON meetups (customer_id, starts_at) WHERE customer_id IS NOT NULL;
CREATE INDEX meetups_brand ON meetups (brand_id, starts_at) WHERE brand_id IS NOT NULL;
CREATE INDEX meetups_live ON meetups (starts_at) WHERE status IN ('open', 'on');
CREATE INDEX meetups_point ON meetups (lat, lng) WHERE status IN ('open', 'on') AND audience = 'public';
CREATE INDEX meetups_at_branch ON meetups (at_branch_id, starts_at) WHERE at_branch_id IS NOT NULL;

-- who is in a meetup and how (HZ15–HZ19): the host is not a row of it
CREATE TABLE meetup_people (
    meetup_id   BIGINT NOT NULL REFERENCES meetups(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- going; pending the host's yes; wait (候补); interested; left; declined
    -- by the host or at the deadline; removed by the host; missed: still
    -- waiting when it closed
    status      TEXT NOT NULL CHECK (status IN ('going', 'pending', 'wait', 'interested', 'left', 'declined', 'removed', 'missed')),
    -- friends they bring, who take places
    plus        INT NOT NULL DEFAULT 0 CHECK (plus BETWEEN 0 AND 5),
    -- their answers to the host's questions, sealed (purpose form): the host
    -- and they alone read them; gone 90 days after the meetup (§13)
    answers     BYTEA,
    -- not on the list others see (HZ17)
    hidden      BOOLEAN NOT NULL DEFAULT false,
    -- when they asked: the order of the waiting and the pending
    asked_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- left within the last two hours or after the deadline (HZ18)
    late_leave  BOOLEAN NOT NULL DEFAULT false,
    -- answered a move with "还去" or "退出" (HZ20); a move asks again
    moved_ok    BOOLEAN,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (meetup_id, customer_id)
);
CREATE INDEX meetup_people_customer ON meetup_people (customer_id, status);
CREATE INDEX meetup_people_line ON meetup_people (meetup_id, status, asked_at);

-- the groups a meetup for groups only went to (HZ12): their members see it
CREATE TABLE meetup_groups (
    meetup_id BIGINT NOT NULL REFERENCES meetups(id) ON DELETE CASCADE,
    group_id  BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    PRIMARY KEY (meetup_id, group_id)
);

-- a meetup's one post: its talk, checked as the plaza's posts are
ALTER TABLE posts ADD COLUMN meetup_id BIGINT REFERENCES meetups(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX posts_one_a_meetup ON posts (meetup_id) WHERE meetup_id IS NOT NULL AND status <> 'deleted';

-- the platform's switch by country (HZ62): open, stores (only stores hold
-- them), off (none may be started; those there go on)
ALTER TABLE plaza_countries ADD COLUMN meetup_mode TEXT NOT NULL DEFAULT 'open' CHECK (meetup_mode IN ('open', 'stores', 'off'));

-- the host's notes were read (HZ54), asked once; the platform kept one from
-- holding meetups until then (§11: 30 days, or for good: infinity)
ALTER TABLE community_profiles ADD COLUMN meetup_ok_at TIMESTAMPTZ,
    ADD COLUMN meetup_blocked_until TIMESTAMPTZ;

-- +goose Down
ALTER TABLE community_profiles DROP COLUMN meetup_blocked_until, DROP COLUMN meetup_ok_at;
ALTER TABLE plaza_countries DROP COLUMN meetup_mode;
DROP INDEX posts_one_a_meetup;
ALTER TABLE posts DROP COLUMN meetup_id;
DROP TABLE meetup_groups;
DROP TABLE meetup_people;
DROP TABLE meetups;
DROP TABLE meetup_settings;
