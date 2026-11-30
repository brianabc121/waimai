-- +goose Up
-- Customer groups, second batch (docs/CUSTOMER_GROUP_DESIGN.md §9.5, §9.6,
-- §10.1–10.4, §11.1, §11.5): the joining gift, coupons only the group can
-- claim, rush coupons, polls, scheduled messages, the offers a day, the
-- brake and the numbers. The coupons are coupon_batches of a new source,
-- given by issueCoupon and used at checkout like every store coupon (§13).

-- group coupons: a group-only batch, a rush (starts_at), the joining gift (one a brand)
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_source_check;
ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_source_check
    CHECK (source IN ('repurchase', 'claim', 'new_customer', 'manual', 'topup', 'group'));
ALTER TABLE coupon_batches
    ADD COLUMN starts_at TIMESTAMPTZ,
    ADD COLUMN join_gift BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT coupon_batches_group_only CHECK (source = 'group' OR (starts_at IS NULL AND NOT join_gift));
CREATE UNIQUE INDEX coupon_batches_join_gift ON coupon_batches (brand_id) WHERE join_gift AND status <> 'ended';

-- The joining gift a customer got from a brand: once in a lifetime (§10.1, Q6).
CREATE TABLE chat_group_gifts (
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    group_id    BIGINT REFERENCES chat_groups(id) ON DELETE SET NULL,
    batch_id    BIGINT NOT NULL REFERENCES coupon_batches(id),
    coupon_id   BIGINT NOT NULL REFERENCES customer_coupons(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (brand_id, customer_id)
);
CREATE INDEX chat_group_gifts_group ON chat_group_gifts (group_id, at);

-- A perk sent to some of a brand's groups (§10.2–10.4): a coupon only the
-- groups can claim, a rush coupon (the batch's starts_at), or a poll.
CREATE TABLE group_perks (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('coupon', 'rush', 'poll')),
    batch_id    BIGINT REFERENCES coupon_batches(id),
    group_ids   BIGINT[] NOT NULL,
    -- a poll: the question, its options ({"text", "item_id"}), one or more choices, the deadline
    question    TEXT NOT NULL DEFAULT '' CHECK (length(question) <= 400),
    options     JSONB NOT NULL DEFAULT '[]',
    multi       BOOLEAN NOT NULL DEFAULT false,
    ends_at     TIMESTAMPTZ,
    -- a rush: those who asked were told it starts (reminded_at) and that it started (started_at);
    -- gone_at is when the last coupon was taken
    reminded_at TIMESTAMPTZ,
    started_at  TIMESTAMPTZ,
    gone_at     TIMESTAMPTZ,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'ended')),
    client_key  TEXT NOT NULL DEFAULT '' CHECK (length(client_key) <= 64),
    schedule_id BIGINT,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((kind = 'poll') = (batch_id IS NULL)),
    CHECK (kind <> 'poll' OR ends_at IS NOT NULL)
);
CREATE INDEX group_perks_brand ON group_perks (branch_id, brand_id, created_at DESC);
CREATE UNIQUE INDEX group_perks_key ON group_perks (branch_id, client_key) WHERE client_key <> '';
CREATE INDEX group_perks_rush ON group_perks (id) WHERE kind = 'rush' AND started_at IS NULL;

-- "提醒我" of a rush (§10.3)
CREATE TABLE group_perk_reminders (
    perk_id     BIGINT NOT NULL REFERENCES group_perks(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (perk_id, customer_id)
);

-- A vote (§10.4, Q10): who voted is kept only so that one votes once and
-- changes once; no page ever shows it.
CREATE TABLE group_poll_votes (
    perk_id     BIGINT NOT NULL REFERENCES group_perks(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    choices     INT[] NOT NULL,
    changes     INT NOT NULL DEFAULT 0,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (perk_id, customer_id)
);

-- A message about a perk; offer: an offer of the store's, counted against the day's (§11.1)
ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check
    CHECK (kind IN ('text', 'sticker', 'image', 'cards', 'perk'));
ALTER TABLE chat_group_messages
    ADD COLUMN perk_id BIGINT REFERENCES group_perks(id) ON DELETE SET NULL,
    ADD COLUMN offer BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX chat_group_messages_offers ON chat_group_messages (group_id, created_at) WHERE offer;
CREATE INDEX chat_group_messages_perk ON chat_group_messages (perk_id) WHERE perk_id IS NOT NULL;

-- the rush a member asked to hear of started (§8.5): red until they open the group
ALTER TABLE chat_group_members ADD COLUMN rush_at TIMESTAMPTZ;

-- Taps on the cards and perks of a group's messages (§9.6): an order within
-- a day after is one the group brought.
CREATE TABLE chat_group_taps (
    msg_id      BIGINT NOT NULL REFERENCES chat_group_messages(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    group_id    BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (msg_id, customer_id)
);
CREATE INDEX chat_group_taps_customer ON chat_group_taps (customer_id, at);
CREATE INDEX chat_group_taps_group ON chat_group_taps (group_id, at);

-- Scheduled messages and the perks calendar (§9.5): once on a day, or every
-- week on some days, at a time of the store's day.
CREATE TABLE group_schedules (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    group_ids   BIGINT[] NOT NULL,
    -- what is sent: {"kind": text|cards|perk, "body", "cards", "perk"}
    what        JSONB NOT NULL,
    offer       BOOLEAN NOT NULL DEFAULT false,
    at_time     TEXT NOT NULL CHECK (at_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    once_on     DATE,
    weekdays    INT[] NOT NULL DEFAULT '{}',
    next_at     TIMESTAMPTZ,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'done', 'cancelled')),
    -- the last time it came: sent, partly (some groups skipped), skipped; and why, by group
    last_at     TIMESTAMPTZ,
    last_result TEXT NOT NULL DEFAULT '' CHECK (last_result IN ('', 'sent', 'partly', 'skipped')),
    last_skips  JSONB NOT NULL DEFAULT '[]',
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((once_on IS NULL) <> (cardinality(weekdays) = 0))
);
CREATE INDEX group_schedules_due ON group_schedules (next_at) WHERE status = 'active';
CREATE INDEX group_schedules_brand ON group_schedules (branch_id, brand_id);

-- who paused a group's offers: the platform, or the brake (§11.5)
ALTER TABLE chat_groups ADD COLUMN paused_by TEXT NOT NULL DEFAULT '' CHECK (paused_by IN ('', 'platform', 'auto'));
UPDATE chat_groups SET paused_by = 'platform' WHERE offers_paused_until IS NOT NULL;

ALTER TABLE chat_group_log DROP CONSTRAINT chat_group_log_action_check;
ALTER TABLE chat_group_log ADD CONSTRAINT chat_group_log_action_check CHECK (action IN ('create', 'join', 'leave', 'move', 'remove',
    'ban', 'unban', 'mute', 'unmute', 'mute_all', 'delete', 'settings', 'notice', 'reset_code', 'dissolve', 'restore', 'pause',
    'unpause', 'staff_only', 'open_up', 'gift', 'perk', 'perk_end', 'brake'));

-- +goose Down
ALTER TABLE chat_group_log DROP CONSTRAINT chat_group_log_action_check;
DELETE FROM chat_group_log WHERE action IN ('gift', 'perk', 'perk_end', 'brake');
ALTER TABLE chat_group_log ADD CONSTRAINT chat_group_log_action_check CHECK (action IN ('create', 'join', 'leave', 'move', 'remove',
    'ban', 'unban', 'mute', 'unmute', 'mute_all', 'delete', 'settings', 'notice', 'reset_code', 'dissolve', 'restore', 'pause',
    'unpause', 'staff_only', 'open_up'));
ALTER TABLE chat_groups DROP COLUMN paused_by;
DROP TABLE group_schedules;
DROP TABLE chat_group_taps;
ALTER TABLE chat_group_members DROP COLUMN rush_at;
DELETE FROM chat_group_messages WHERE kind = 'perk';
ALTER TABLE chat_group_messages DROP COLUMN perk_id, DROP COLUMN offer;
ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN ('text', 'sticker', 'image', 'cards'));
DROP TABLE group_poll_votes;
DROP TABLE group_perk_reminders;
DROP TABLE group_perks;
DROP TABLE chat_group_gifts;
DROP INDEX coupon_batches_join_gift;
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_group_only, DROP COLUMN starts_at, DROP COLUMN join_gift;
-- the group coupons stay with what was given; their source becomes a store's claimable batch, paused
UPDATE coupon_batches SET source = 'claim', status = CASE WHEN status = 'active' THEN 'paused' ELSE status END WHERE source = 'group';
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_source_check;
ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_source_check CHECK (source IN ('repurchase', 'claim', 'new_customer', 'manual', 'topup'));
