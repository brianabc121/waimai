-- +goose Up
-- The assistant remembers its customers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6,
-- docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8.4): what a customer said of
-- themselves (tastes, allergies, habits, how to deliver) and one line on each
-- inquiry. Kept per store and brand, the platform's support apart, never
-- across merchants; the staff and the customer both see it and may delete
-- it. It goes 180 days after it was last said, when the customer asks, and
-- when the store already remembers its most customers (500 by default): then
-- the one who wrote longest ago is forgotten.
CREATE TABLE assist_memories (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE CASCADE, -- NULL: the platform's support
    brand_id    BIGINT NOT NULL DEFAULT 0,                        -- 0: no brand (support, or a store without)
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- diet, allergy, habit, note: what the customer said of themselves;
    -- episode: one line on an inquiry; summary: older episodes folded together
    kind        TEXT NOT NULL CHECK (kind IN ('diet', 'allergy', 'habit', 'note', 'episode', 'summary')),
    text        TEXT NOT NULL,
    src_msg_ids BIGINT[] NOT NULL DEFAULT '{}', -- the customer's own messages it comes from ("原话")
    case_id     BIGINT REFERENCES assist_cases(id) ON DELETE SET NULL,
    -- replaced: the customer said otherwise later; kept until it expires
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'replaced')),
    replaced_by BIGINT,
    said_at     TIMESTAMPTZ NOT NULL DEFAULT now(), -- last said: 180 days later it goes
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_memories_store ON assist_memories (branch_id, customer_id);
CREATE INDEX assist_memories_customer ON assist_memories (customer_id);
CREATE INDEX assist_memories_said ON assist_memories (said_at);
CREATE UNIQUE INDEX assist_memories_episode ON assist_memories (case_id) WHERE kind = 'episode';

-- The customers a store remembers, one row each however many brands they
-- wrote to (scope 0: the platform's support), by when they last wrote: the
-- one who wrote longest ago goes first when the store is full.
CREATE TABLE assist_memory_people (
    scope       BIGINT NOT NULL,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    last_msg_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (scope, customer_id)
);
CREATE INDEX assist_memory_people_last ON assist_memory_people (scope, last_msg_at);

-- How many customers were forgotten because the store was full: the count
-- only, never who or what.
CREATE TABLE assist_memory_drops (
    scope BIGINT NOT NULL,
    day   DATE NOT NULL,
    n     INT NOT NULL DEFAULT 0,
    PRIMARY KEY (scope, day)
);

-- A customer asked the store (or support) to forget them: what was being
-- read of their words before then is dropped when it comes back (a batch can
-- take hours). Kept a week.
CREATE TABLE assist_memory_forgets (
    scope       BIGINT NOT NULL,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, customer_id)
);

-- memory_upto: the customer's messages up to this one were read for memories.
-- told_waiting_at: the assistant told the customer, once, that the staff
-- are on their earlier question (§6.3).
ALTER TABLE assist_cases ADD COLUMN memory_upto BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN told_waiting_at TIMESTAMPTZ;
-- "记住顾客的偏好": on unless the store turns it off.
ALTER TABLE assist_settings ADD COLUMN remember BOOLEAN NOT NULL DEFAULT true;
-- Per customer at most memory_items (and one summary); per store at most
-- max_people customers. The platform's row sets the defaults.
ALTER TABLE assist_kb_limits ADD COLUMN memory_items INT, ADD COLUMN max_people INT;
UPDATE assist_kb_limits SET memory_items = 20, max_people = 500 WHERE branch_id = 0;

-- +goose Down
ALTER TABLE assist_kb_limits DROP COLUMN max_people, DROP COLUMN memory_items;
ALTER TABLE assist_settings DROP COLUMN remember;
ALTER TABLE assist_cases DROP COLUMN told_waiting_at, DROP COLUMN memory_upto;
DROP TABLE assist_memory_forgets;
DROP TABLE assist_memory_drops;
DROP TABLE assist_memory_people;
DROP TABLE assist_memories;
