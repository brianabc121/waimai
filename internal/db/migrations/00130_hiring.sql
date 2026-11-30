-- 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7, first part): a store posts
-- jobs for itself, customers keep a short job card and apply with a copy
-- of it, the store and the applicant talk in a conversation of their own,
-- an interview card, and the hire that becomes a member of staff.
--
-- The conversation (deal_threads, deal_messages) is the base the second
-- part's buying and selling uses too: one conversation per application, or
-- per listing and buyer, opened from it and closed some time after it ends.

-- +goose Up

-- The platform's switches by country (§11): jobs on or off, the second-hand
-- market open, read only or off, numbers of that country only, and the age
-- an applicant says they are. A country without a row has the defaults in
-- the code (channels.go).
CREATE TABLE channel_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    jobs_on      BOOLEAN NOT NULL DEFAULT true,
    market       TEXT NOT NULL DEFAULT 'view' CHECK (market IN ('open', 'view', 'off')),
    local_phone  BOOLEAN NOT NULL DEFAULT false,
    market_age   INT NOT NULL DEFAULT 16 CHECK (market_age BETWEEN 13 AND 21),
    apply_age    INT NOT NULL DEFAULT 18 CHECK (apply_age BETWEEN 16 AND 21),
    -- the perks a job there can tick besides the common ones (e.g. sss, philhealth, pagibig)
    perks        TEXT[] NOT NULL DEFAULT '{}',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- The platform's numbers of the two channels (§9, §8): one row, JSON over the
-- defaults in the code, as community_settings.
CREATE TABLE channel_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- What a job is (§7.2): the platform's list. The names are the pages' own
-- texts by code; the platform orders and hides them, and says which back-
-- office role and which post a hire of that kind is offered (§7.5).
CREATE TABLE hire_categories (
    code      TEXT PRIMARY KEY CHECK (code ~ '^[a-z_]{2,20}$'),
    sort      INT NOT NULL DEFAULT 0,
    active    BOOLEAN NOT NULL DEFAULT true,
    role      TEXT NOT NULL DEFAULT 'staff' CHECK (role IN ('staff', 'cashier', 'manager')),
    post_kind TEXT NOT NULL DEFAULT '' CHECK (post_kind IN ('', 'station', 'packing', 'rider'))
);
INSERT INTO hire_categories (code, sort, role, post_kind) VALUES
    ('waiter', 1, 'staff', ''), ('cashier', 2, 'cashier', ''), ('cook', 3, 'staff', 'station'),
    ('kitchen_help', 4, 'staff', 'station'), ('dishwasher', 5, 'staff', ''), ('packer', 6, 'staff', 'packing'),
    ('rider', 7, 'staff', 'rider'), ('drinks', 8, 'staff', 'station'), ('manager', 9, 'manager', ''), ('other', 10, 'staff', '');

-- The local minimum wage the platform looks up (§11): only a hint on the form,
-- never a block. Amounts in the minor unit of the country's money.
CREATE TABLE hire_min_wages (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    -- a province or city the amount is for; '' for the whole country
    region       TEXT NOT NULL DEFAULT '' CHECK (length(region) <= 60),
    amount       BIGINT NOT NULL CHECK (amount > 0),
    unit         TEXT NOT NULL CHECK (unit IN ('hour', 'day', 'month')),
    currency     TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    since        DATE,
    source       TEXT NOT NULL DEFAULT '' CHECK (length(source) <= 500),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (country_code, region)
);

-- A job a store posts for itself. The place of work is the store's address,
-- never anything else (§7.1). status is what the platform's checks did with
-- it (as a post: pending while held, folded when reported enough, removed
-- by the platform, deleted by the store); phase is the store's: hiring,
-- full, closed, or past its date.
CREATE TABLE hire_posts (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    -- the brand whose name the job shows (Q26: the job is the store's)
    brand_id    BIGINT REFERENCES brands(id) ON DELETE SET NULL,
    by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    category    TEXT NOT NULL REFERENCES hire_categories(code),
    title       TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 20),
    kind        TEXT NOT NULL CHECK (kind IN ('full', 'part', 'hourly')),
    headcount   INT NOT NULL CHECK (headcount BETWEEN 1 AND 20),
    -- the pay is a range, always (Q17), in the store's money
    pay_min     BIGINT NOT NULL CHECK (pay_min > 0),
    pay_max     BIGINT NOT NULL CHECK (pay_max >= pay_min),
    pay_unit    TEXT NOT NULL CHECK (pay_unit IN ('hour', 'day', 'month')),
    currency    TEXT NOT NULL,
    pay_note    TEXT NOT NULL DEFAULT '' CHECK (char_length(pay_note) <= 40),
    -- the store's shifts ticked, as they were: [{"name","start","end"}]
    shifts      JSONB NOT NULL DEFAULT '[]',
    hours_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(hours_note) <= 60),
    days_week   INT NOT NULL DEFAULT 0 CHECK (days_week BETWEEN 0 AND 7),
    hours_week  INT NOT NULL DEFAULT 0 CHECK (hours_week BETWEEN 0 AND 84),
    perks       TEXT[] NOT NULL DEFAULT '{}',
    -- [{"code":"zh","level":"speak"|"fluent"}]
    langs       JSONB NOT NULL DEFAULT '[]',
    experience  TEXT NOT NULL DEFAULT 'any' CHECK (experience IN ('any', '1y', '3y')),
    -- have: needs the right to work there already; help: the store helps and pays (Q20)
    permit      TEXT NOT NULL CHECK (permit IN ('have', 'help')),
    body        TEXT NOT NULL DEFAULT '' CHECK (char_length(body) <= 1000),
    lang        TEXT NOT NULL DEFAULT '',
    -- [{"url","w","h"}]: the store, the kitchen, the staff room; at most 6
    photos      JSONB NOT NULL DEFAULT '[]',
    status      TEXT NOT NULL CHECK (status IN ('pending', 'published', 'folded', 'removed', 'deleted')),
    held        BOOLEAN NOT NULL DEFAULT false,
    -- why it waits for the platform, or what the platform should look at:
    -- new_store, struck, high_pay, low_pay, words
    flags       TEXT[] NOT NULL DEFAULT '{}',
    phase       TEXT NOT NULL DEFAULT 'open' CHECK (phase IN ('open', 'full', 'closed', 'expired')),
    expires_at  TIMESTAMPTZ NOT NULL,
    -- when it went out (after the platform looked, for one held)
    published_at TIMESTAMPTZ,
    -- the store was told it ends in three days
    reminded_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ,
    gone_at     TIMESTAMPTZ,
    views       INT NOT NULL DEFAULT 0,
    applies     INT NOT NULL DEFAULT 0,
    tr          JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX hire_posts_branch ON hire_posts (branch_id, created_at DESC);
CREATE INDEX hire_posts_live ON hire_posts (expires_at) WHERE status = 'published' AND phase = 'open';
CREATE INDEX hire_posts_gone ON hire_posts (gone_at) WHERE gone_at IS NOT NULL;

-- A customer's job card (§7.4): what they want to do and when, the languages
-- they speak and what they did before. Never a birthday, a sex, a photo, an
-- identity document, a visa or a past pay (Q20, Q22). The place is shown by
-- its area's name only.
CREATE TABLE seeker_cards (
    customer_id BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 20),
    wants       TEXT[] NOT NULL DEFAULT '{}',
    kinds       TEXT[] NOT NULL DEFAULT '{}',
    -- 1 Monday … 7 Sunday; morning, noon, evening
    days        INT[] NOT NULL DEFAULT '{}',
    parts       TEXT[] NOT NULL DEFAULT '{}',
    start_on    DATE,
    area        TEXT NOT NULL DEFAULT '' CHECK (char_length(area) <= 60),
    lat         DOUBLE PRECISION,
    lng         DOUBLE PRECISION,
    langs       JSONB NOT NULL DEFAULT '[]',
    -- [{"cat","years","note"}], at most 5
    experience  JSONB NOT NULL DEFAULT '[]',
    intro       TEXT NOT NULL DEFAULT '' CHECK (char_length(intro) <= 200),
    -- said they are old enough and take the rules of the channel, on the first application
    age_ok_at   TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One application (§7.4): the store gets a copy of the card as it was, the
-- phone number only when the applicant gave it. Withdrawn, the copy is gone.
CREATE TABLE hire_applications (
    id            BIGSERIAL PRIMARY KEY,
    post_id       BIGINT NOT NULL REFERENCES hire_posts(id) ON DELETE CASCADE,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    customer_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    card          JSONB NOT NULL DEFAULT '{}',
    phone         TEXT NOT NULL DEFAULT '',
    -- said they have the right to work the job asks for: only for this application
    permit_ok     BOOLEAN NOT NULL DEFAULT false,
    note          TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    status        TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'seen', 'talking', 'interview', 'hired', 'rejected', 'withdrawn', 'closed')),
    -- why it did not fit, for the store's own counts; never told to the applicant
    reject_reason TEXT NOT NULL DEFAULT '' CHECK (reject_reason IN ('', 'experience', 'hours', 'language', 'distance', 'filled', 'other')),
    -- the interview: {"at","who","bring","reply":"","ok","change","note","reminded"}
    interview     JSONB,
    hired_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    seen_at       TIMESTAMPTZ,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the store was told of it in the morning round-up (§14)
    nagged_at     TIMESTAMPTZ,
    UNIQUE (post_id, customer_id)
);
CREATE INDEX hire_applications_branch ON hire_applications (branch_id, status, created_at DESC);
CREATE INDEX hire_applications_customer ON hire_applications (customer_id, created_at DESC);

-- The person a hire became (§7.5).
ALTER TABLE users ADD COLUMN hired_from BIGINT REFERENCES hire_applications(id) ON DELETE SET NULL;

-- The platform stopped the store posting jobs until then ('infinity' for ever).
ALTER TABLE branches ADD COLUMN hire_off_until TIMESTAMPTZ;
-- the store last read its applications: newer ones put a dot on the menu
ALTER TABLE branches ADD COLUMN hire_seen_at TIMESTAMPTZ;

-- A conversation about an application (here) or a listing (the second part):
-- the customer on one side, the store (or the seller) on the other. It
-- closes a while after what it is about ends; then both only read, and it is
-- deleted after 180 days (§6.4, §10).
CREATE TABLE deal_threads (
    id             BIGSERIAL PRIMARY KEY,
    kind           TEXT NOT NULL CHECK (kind IN ('application', 'listing')),
    application_id BIGINT UNIQUE REFERENCES hire_applications(id) ON DELETE CASCADE,
    listing_id     BIGINT,
    -- the applicant or the buyer
    customer_id    BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- the other side: a store, or the selling customer
    branch_id      BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    seller_id      BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    opened_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- set when what it is about ended: writing stops then
    closes_at      TIMESTAMPTZ,
    -- deleted then, unless a report keeps it longer
    delete_at      TIMESTAMPTZ,
    last_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_text      TEXT NOT NULL DEFAULT '',
    last_sender    TEXT NOT NULL DEFAULT '',
    customer_unread INT NOT NULL DEFAULT 0,
    other_unread    INT NOT NULL DEFAULT 0,
    customer_read_id BIGINT NOT NULL DEFAULT 0,
    other_read_id    BIGINT NOT NULL DEFAULT 0,
    customer_blocked_at TIMESTAMPTZ,
    other_blocked_at    TIMESTAMPTZ,
    -- what the checks found in the other side's words, added up (§8.4)
    risk           INT NOT NULL DEFAULT 0,
    CHECK ((kind = 'application') = (application_id IS NOT NULL)),
    CHECK ((branch_id IS NULL) <> (seller_id IS NULL))
);
CREATE INDEX deal_threads_customer ON deal_threads (customer_id, last_at DESC);
CREATE INDEX deal_threads_branch ON deal_threads (branch_id, last_at DESC) WHERE branch_id IS NOT NULL;
CREATE INDEX deal_threads_seller ON deal_threads (seller_id, last_at DESC) WHERE seller_id IS NOT NULL;
CREATE INDEX deal_threads_delete ON deal_threads (delete_at) WHERE delete_at IS NOT NULL;

-- One message. A tip is the system's note under a message that looked like
-- a scam, shown to the side it warns only (for_side).
CREATE TABLE deal_messages (
    id         BIGSERIAL PRIMARY KEY,
    thread_id  BIGINT NOT NULL REFERENCES deal_threads(id) ON DELETE CASCADE,
    sender     TEXT NOT NULL CHECK (sender IN ('customer', 'other', 'system')),
    -- the member of staff who wrote for the store
    by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- text; interview, phone_ask, phone, hired, rejected: the cards of an
    -- application; tip: a warning; event: a note of what happened
    kind       TEXT NOT NULL CHECK (kind IN ('text', 'interview', 'phone_ask', 'phone', 'hired', 'rejected', 'tip', 'event')),
    body       TEXT NOT NULL DEFAULT '' CHECK (char_length(body) <= 1000),
    data       JSONB NOT NULL DEFAULT '{}',
    -- what the checks found in it: contact, otp, money, fee, papers, place, abroad
    risk       TEXT[] NOT NULL DEFAULT '{}',
    -- '' both sides; customer or other: only that side sees it
    for_side   TEXT NOT NULL DEFAULT '' CHECK (for_side IN ('', 'customer', 'other')),
    lang       TEXT NOT NULL DEFAULT '',
    client_id  TEXT NOT NULL DEFAULT '',
    -- removed: the platform took it down after a report; both sides see a note instead
    status     TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('published', 'removed')),
    sent_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX deal_messages_thread ON deal_messages (thread_id, id);
CREATE UNIQUE INDEX deal_messages_client ON deal_messages (thread_id, sender, client_id) WHERE client_id <> '';

-- Jobs and conversations go through the community's queue: new kinds of
-- what is reported, looked at and decided, and the reasons of a job.
ALTER TABLE content_reports DROP CONSTRAINT content_reports_target_kind_check;
ALTER TABLE content_reports ADD CONSTRAINT content_reports_target_kind_check
    CHECK (target_kind IN ('post', 'comment', 'person', 'job', 'deal'));
ALTER TABLE content_reports DROP CONSTRAINT content_reports_reason_check;
ALTER TABLE content_reports ADD CONSTRAINT content_reports_reason_check
    CHECK (reason IN ('illegal', 'sexual', 'violence', 'harass', 'privacy', 'scam', 'fake', 'spam', 'minor', 'other',
        'fee', 'place', 'pay', 'discrim', 'filled'));
ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_target_kind_check;
ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_target_kind_check
    CHECK (target_kind IN ('post', 'comment', 'person', 'job', 'deal'));
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_target_kind_check;
-- the lists keep what the plaza's migration (00122) adds: person, plaza_out, plaza_pause
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_target_kind_check
    CHECK (target_kind IN ('', 'post', 'comment', 'person', 'job', 'deal'));
-- stop a store posting jobs (§8.6)
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check
    CHECK (kind IN ('remove', 'mute', 'cleanup', 'severe', 'plaza_out', 'plaza_pause', 'hire_off'));

ALTER TABLE customer_messages DROP CONSTRAINT customer_messages_kind_check;
ALTER TABLE customer_messages ADD CONSTRAINT customer_messages_kind_check
    CHECK (kind IN ('order', 'service', 'wallet', 'community', 'jobs'));

-- +goose Down
DELETE FROM customer_messages WHERE kind = 'jobs';
ALTER TABLE customer_messages DROP CONSTRAINT customer_messages_kind_check;
ALTER TABLE customer_messages ADD CONSTRAINT customer_messages_kind_check CHECK (kind IN ('order', 'service', 'wallet', 'community'));
DELETE FROM moderation_actions WHERE kind = 'hire_off' OR target_kind IN ('job', 'deal');
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check
    CHECK (kind IN ('remove', 'mute', 'cleanup', 'severe', 'plaza_out', 'plaza_pause'));
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_target_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_target_kind_check CHECK (target_kind IN ('', 'post', 'comment', 'person'));
DELETE FROM moderation_cases WHERE target_kind IN ('job', 'deal');
ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_target_kind_check;
ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_target_kind_check CHECK (target_kind IN ('post', 'comment', 'person'));
DELETE FROM content_reports WHERE target_kind IN ('job', 'deal');
ALTER TABLE content_reports DROP CONSTRAINT content_reports_reason_check;
ALTER TABLE content_reports ADD CONSTRAINT content_reports_reason_check
    CHECK (reason IN ('illegal', 'sexual', 'violence', 'harass', 'privacy', 'scam', 'fake', 'spam', 'minor', 'other'));
ALTER TABLE content_reports DROP CONSTRAINT content_reports_target_kind_check;
ALTER TABLE content_reports ADD CONSTRAINT content_reports_target_kind_check CHECK (target_kind IN ('post', 'comment', 'person'));
DROP TABLE deal_messages;
DROP TABLE deal_threads;
ALTER TABLE branches DROP COLUMN hire_seen_at;
ALTER TABLE branches DROP COLUMN hire_off_until;
ALTER TABLE users DROP COLUMN hired_from;
DROP TABLE hire_applications;
DROP TABLE seeker_cards;
DROP TABLE hire_posts;
DROP TABLE hire_min_wages;
DROP TABLE hire_categories;
DROP TABLE channel_settings;
DROP TABLE channel_countries;
