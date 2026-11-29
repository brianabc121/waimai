-- +goose Up
-- The message assistant (docs/MESSAGE_ASSISTANT_DESIGN.md): a language model
-- answers a customer first in the store's chat (and in platform support),
-- asks what the customer needs, and hands a summary to the staff.

-- A store's own settings. A store without a row has the defaults: on, as
-- soon as a customer writes (Q1, Q2).
CREATE TABLE assist_settings (
    branch_id         BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    enabled           BOOLEAN NOT NULL DEFAULT true,
    -- instant: 3 seconds after the customer; idle: when nobody answered for
    -- idle_minutes; closed: only outside opening hours
    mode              TEXT NOT NULL DEFAULT 'instant' CHECK (mode IN ('instant', 'idle', 'closed')),
    idle_minutes      INT NOT NULL DEFAULT 3 CHECK (idle_minutes IN (1, 3, 5)),
    name              TEXT NOT NULL DEFAULT '',  -- '' = 智能助手 in the customer's language
    greeting          TEXT NOT NULL DEFAULT '',  -- '' = the standard first sentence
    -- the kinds of request the assistant takes in; any other is handed on at once
    intents           TEXT[] NOT NULL DEFAULT '{order_status,aftersale,change_order,product,booking,invoice,store_info,other}',
    booking_questions TEXT[] NOT NULL DEFAULT '{}', -- asked as well about bookings and large orders (5 at most)
    handoff_words     TEXT[] NOT NULL DEFAULT '{}', -- always handed to the staff
    updated_by        BIGINT REFERENCES users(id),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- What the assistant knows besides the store's data: the store's own
-- questions and answers, or the platform's (branch_id NULL).
CREATE TABLE assist_faqs (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    question   TEXT NOT NULL,
    answer     TEXT NOT NULL,
    sort       INT NOT NULL DEFAULT 0,
    updated_by BIGINT REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_faqs_branch ON assist_faqs (branch_id, sort, id);

-- One inquiry: from the customer's first message to the staff's "done".
CREATE TABLE assist_cases (
    id             BIGSERIAL PRIMARY KEY,
    kind           TEXT NOT NULL CHECK (kind IN ('store', 'support')),
    -- chat_threads.id for a store, support_threads.id for platform support
    thread_id      BIGINT NOT NULL,
    branch_id      BIGINT REFERENCES branches(id) ON DELETE CASCADE, -- the store; in support, a store that writes
    brand_id       BIGINT,
    customer_id    BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    party          TEXT NOT NULL DEFAULT '', -- support: c_<id> or b_<id>
    status         TEXT NOT NULL CHECK (status IN ('active', 'confirming', 'pending', 'handling', 'answered', 'done')),
    intent         TEXT NOT NULL DEFAULT '',
    urgent         BOOLEAN NOT NULL DEFAULT false,
    lang           TEXT NOT NULL DEFAULT '',
    -- what was learnt so far: [{key, label, value, src: [message ids]}]
    fields         JSONB NOT NULL DEFAULT '[]',
    answered       JSONB NOT NULL DEFAULT '[]', -- what the assistant already told the customer
    turns          INT NOT NULL DEFAULT 0,      -- the assistant's answers
    handoff_reason TEXT NOT NULL DEFAULT '',
    confirmed      BOOLEAN,                     -- NULL: the customer was not asked
    summary        JSONB,
    summary_lang   TEXT NOT NULL DEFAULT '',
    started_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    first_reply_ms INT,
    last_bot_at    TIMESTAMPTZ,
    handed_at      TIMESTAMPTZ,
    taken_by       BIGINT REFERENCES users(id),
    taken_at       TIMESTAMPTZ,
    done_by        BIGINT REFERENCES users(id),
    done_at        TIMESTAMPTZ,
    rating         TEXT CHECK (rating IN ('good', 'bad')),
    rated_by       BIGINT REFERENCES users(id),
    rated_at       TIMESTAMPTZ,
    -- the staff looked at the conversation when the assistant was to answer:
    -- it waited once (§5.1)
    waited         BOOLEAN NOT NULL DEFAULT false,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- one inquiry in progress per conversation
CREATE UNIQUE INDEX assist_cases_open ON assist_cases (kind, thread_id) WHERE status IN ('active', 'confirming', 'pending', 'handling');
CREATE INDEX assist_cases_thread ON assist_cases (kind, thread_id, id DESC);
CREATE INDEX assist_cases_branch ON assist_cases (branch_id, started_at DESC);
CREATE INDEX assist_cases_time ON assist_cases (started_at DESC);

-- What was sent to the model and what came back, for 30 days (Q12).
CREATE TABLE assist_call_logs (
    id         BIGSERIAL PRIMARY KEY,
    case_id    BIGINT REFERENCES assist_cases(id) ON DELETE CASCADE,
    step       TEXT NOT NULL, -- reply, lookup, summary, try
    model      TEXT NOT NULL DEFAULT '',
    input      TEXT NOT NULL DEFAULT '',
    output     TEXT NOT NULL DEFAULT '',
    error      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_call_logs_case ON assist_call_logs (case_id, id);
CREATE INDEX assist_call_logs_time ON assist_call_logs (created_at);

-- Which inquiry a message belongs to, whether the assistant wrote it, the
-- sender's own id of it (what the chat pages know a message by) and, for a
-- customer's tap on a button under the assistant's message, what it meant
-- (confirm, amend, staff).
ALTER TABLE chat_messages ADD COLUMN assist_case_id BIGINT REFERENCES assist_cases(id) ON DELETE SET NULL,
    ADD COLUMN bot BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN client_msg_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN assist_act TEXT NOT NULL DEFAULT '';
ALTER TABLE support_messages ADD COLUMN assist_case_id BIGINT REFERENCES assist_cases(id) ON DELETE SET NULL,
    ADD COLUMN bot BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN client_msg_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN assist_act TEXT NOT NULL DEFAULT '';
CREATE INDEX chat_messages_case ON chat_messages (assist_case_id) WHERE assist_case_id IS NOT NULL;
CREATE INDEX support_messages_case ON support_messages (assist_case_id) WHERE assist_case_id IS NOT NULL;

-- The assistant's settings are a new permission: managers who answer
-- customers have it, order takers do not (§7.5).
UPDATE branch_role_perms SET perms = array_append(perms, 'chat.assistant')
    WHERE role = 'manager' AND 'chat.reply' = ANY(perms) AND NOT 'chat.assistant' = ANY(perms);

-- +goose Down
UPDATE branch_role_perms SET perms = array_remove(perms, 'chat.assistant');
DROP INDEX support_messages_case;
DROP INDEX chat_messages_case;
ALTER TABLE support_messages DROP COLUMN assist_act, DROP COLUMN client_msg_id, DROP COLUMN bot, DROP COLUMN assist_case_id;
ALTER TABLE chat_messages DROP COLUMN assist_act, DROP COLUMN client_msg_id, DROP COLUMN bot, DROP COLUMN assist_case_id;
DROP TABLE assist_call_logs;
DROP TABLE assist_cases;
DROP TABLE assist_faqs;
DROP TABLE assist_settings;
