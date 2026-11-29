-- +goose Up
-- Card messages, second part (docs/CARD_MESSAGE_DESIGN.md §7, §8): sending
-- cards to several customers at once, the store's offers outside the
-- 48-hour window and their limits, customers saying no to a store's offers,
-- the automatic brake and the platform's watch over all of it.

-- When the customer last wrote in the conversation: within the window (§8.1)
-- anything the store sends there is an answer, not an offer.
ALTER TABLE chat_threads ADD COLUMN customer_said_at TIMESTAMPTZ,
    -- the last message is one of the store's offers: the customer's list tags it (§8.4)
    ADD COLUMN last_promo BOOLEAN NOT NULL DEFAULT false;
UPDATE chat_threads t SET customer_said_at = m.at
    FROM (SELECT thread_id, max(sent_at) AS at FROM chat_messages WHERE sender = 'customer' GROUP BY thread_id) m
    WHERE m.thread_id = t.id;
CREATE INDEX chat_threads_branch_said ON chat_threads (branch_id, customer_said_at);

-- a message that was one of the store's offers (no push, no text, "no more offers" under it)
ALTER TABLE chat_messages ADD COLUMN promo BOOLEAN NOT NULL DEFAULT false;

-- The platform's limits (§8.2, §8.4, §8.5). One row; none means the defaults.
CREATE TABLE card_send_settings (
    id           BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    -- the customer wrote within this many hours: an answer, not an offer
    window_hours INT NOT NULL DEFAULT 48 CHECK (window_hours BETWEEN 1 AND 168),
    -- offers one customer gets from one store in 7 days, and from all stores in a day
    store_week   INT NOT NULL DEFAULT 1 CHECK (store_week BETWEEN 0 AND 20),
    platform_day INT NOT NULL DEFAULT 3 CHECK (platform_day BETWEEN 0 AND 50),
    -- customers a store reaches by sending to conditions a day; a new store fewer
    store_day    INT NOT NULL DEFAULT 200 CHECK (store_day BETWEEN 0 AND 100000),
    new_day      INT NOT NULL DEFAULT 50 CHECK (new_day BETWEEN 0 AND 100000),
    -- who may get offers: ordered or wrote within this many days
    reach_days   INT NOT NULL DEFAULT 90 CHECK (reach_days BETWEEN 7 AND 365),
    -- no sending to conditions in these hours of the store's day
    quiet_from   INT NOT NULL DEFAULT 21 CHECK (quiet_from BETWEEN 0 AND 23),
    quiet_to     INT NOT NULL DEFAULT 9 CHECK (quiet_to BETWEEN 0 AND 23),
    -- the brake: no-more-offers and reports in 7 days over this share of
    -- the customers reached, and at least this many, pause the store
    brake_pct    INT NOT NULL DEFAULT 5 CHECK (brake_pct BETWEEN 1 AND 100),
    brake_min    INT NOT NULL DEFAULT 5 CHECK (brake_min BETWEEN 1 AND 10000),
    brake_days   INT NOT NULL DEFAULT 7 CHECK (brake_days BETWEEN 1 AND 90),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- A store's sending to conditions paused by the brake or the platform, and
-- its own daily number when the platform set one.
ALTER TABLE branches ADD COLUMN card_send_paused_until TIMESTAMPTZ,
    ADD COLUMN card_send_pause_by TEXT NOT NULL DEFAULT '' CHECK (card_send_pause_by IN ('', 'brake', 'platform')),
    ADD COLUMN card_send_pause_note TEXT NOT NULL DEFAULT '' CHECK (length(card_send_pause_note) <= 200),
    ADD COLUMN card_send_day INT CHECK (card_send_day BETWEEN 0 AND 100000);

-- the customer's switch for all stores' offers (§8.3); NULL: on
ALTER TABLE customers ADD COLUMN promo_off_at TIMESTAMPTZ;

-- A customer said no more offers from a store's brand (§8.3).
CREATE TABLE card_optouts (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    -- message: under an offer; report: when reporting the store; settings: "my → message settings"
    via         TEXT NOT NULL CHECK (via IN ('message', 'report', 'settings')),
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, brand_id)
);
CREATE INDEX card_optouts_branch ON card_optouts (branch_id, at);

-- One "send to…" of a store (§7.1, §7.2).
CREATE TABLE card_sends (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE SET NULL,
    by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- pick: customers a member of staff ticked (20 at most); target: by conditions
    mode        TEXT NOT NULL CHECK (mode IN ('pick', 'target')),
    cards       JSONB NOT NULL,
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 1000),
    filters     JSONB NOT NULL DEFAULT '{}',
    -- customers the conditions found, and those left out with why (reason → count)
    matched     INT NOT NULL DEFAULT 0,
    skipped     JSONB NOT NULL DEFAULT '{}',
    status      TEXT NOT NULL DEFAULT 'sending' CHECK (status IN ('sending', 'paused', 'stopped', 'done')),
    -- who paused it: store, brake, platform
    paused_by   TEXT NOT NULL DEFAULT '',
    idem_key    TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ,
    UNIQUE (branch_id, idem_key)
);
CREATE INDEX card_sends_branch ON card_sends (branch_id, created_at DESC);
CREATE INDEX card_sends_created ON card_sends (created_at DESC);

-- Each customer of a sending.
CREATE TABLE card_send_targets (
    send_id       BIGINT NOT NULL REFERENCES card_sends(id) ON DELETE CASCADE,
    customer_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'skipped', 'failed')),
    reason        TEXT NOT NULL DEFAULT '',
    -- it went out as one of the store's offers (outside the window, or to conditions)
    promo         BOOLEAN NOT NULL DEFAULT false,
    -- the card message, once the chat server took it: card_events name it
    client_msg_id TEXT,
    sent_at       TIMESTAMPTZ,
    PRIMARY KEY (send_id, customer_id)
);
CREATE INDEX card_send_targets_pending ON card_send_targets (send_id) WHERE status = 'pending';
CREATE INDEX card_send_targets_msg ON card_send_targets (client_msg_id) WHERE client_msg_id IS NOT NULL;
CREATE INDEX card_send_targets_customer ON card_send_targets (customer_id, sent_at) WHERE status = 'sent';

-- Every offer a customer got from a store (§8.2): the limits count these.
-- send_id: from a sending; NULL: a member of staff sent it in the conversation.
CREATE TABLE card_promos (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    send_id     BIGINT REFERENCES card_sends(id) ON DELETE SET NULL,
    im_msg_id   TEXT UNIQUE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX card_promos_customer ON card_promos (customer_id, at);
CREATE INDEX card_promos_branch ON card_promos (branch_id, customer_id, at);

-- the new permission (§8.6): managers who answer customers have it, as before the owner changes it
UPDATE branch_role_perms SET perms = array_append(perms, 'card.send')
    WHERE role = 'manager' AND 'chat.reply' = ANY(perms) AND NOT 'card.send' = ANY(perms);

-- +goose Down
UPDATE branch_role_perms SET perms = array_remove(perms, 'card.send');
DROP TABLE card_promos;
DROP TABLE card_send_targets;
DROP TABLE card_sends;
DROP TABLE card_optouts;
ALTER TABLE customers DROP COLUMN promo_off_at;
ALTER TABLE branches DROP COLUMN card_send_day, DROP COLUMN card_send_pause_note, DROP COLUMN card_send_pause_by,
    DROP COLUMN card_send_paused_until;
DROP TABLE card_send_settings;
ALTER TABLE chat_messages DROP COLUMN promo;
DROP INDEX chat_threads_branch_said;
ALTER TABLE chat_threads DROP COLUMN last_promo, DROP COLUMN customer_said_at;
