-- +goose Up
-- 顾客自己建群 第二批（一）(docs/USER_GROUP_DESIGN.md 第 11.1 节)：群里的投票。
-- 问题和选项的文字跟着那条群消息（kind 'poll'）分级加密存，这里只记投票的状态和每人选了什么。
CREATE TABLE own_polls (
    id          BIGSERIAL PRIMARY KEY,
    group_id    BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    msg_id      BIGINT NOT NULL UNIQUE REFERENCES chat_group_messages(id) ON DELETE CASCADE,
    -- 发起人
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    options     INT NOT NULL CHECK (options BETWEEN 2 AND 10),
    multi       BOOLEAN NOT NULL DEFAULT false,
    -- 公开：选项下面写谁选了它；不公开时谁也看不到谁选了什么
    named       BOOLEAN NOT NULL DEFAULT false,
    ends_at     TIMESTAMPTZ NOT NULL,
    -- 结束：到时间（time）、发起人提前结束（starter）、群主或管理员结束（keeper）
    ended_at    TIMESTAMPTZ,
    ended_how   TEXT NOT NULL DEFAULT '' CHECK (ended_how IN ('', 'time', 'starter', 'keeper')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX own_polls_group ON own_polls (group_id) WHERE ended_at IS NULL;
CREATE INDEX own_polls_due ON own_polls (ends_at) WHERE ended_at IS NULL;

CREATE TABLE own_poll_votes (
    poll_id     BIGINT NOT NULL REFERENCES own_polls(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    choices     INT[] NOT NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (poll_id, customer_id)
);

-- the list of kinds grows where it stands: other threads add to it too
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_messages_kind_check' AND c.conrelid = 'chat_group_messages'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['poll']) k ORDER BY k);
    ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
    EXECUTE format('ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM chat_group_messages WHERE kind = 'poll';
DROP TABLE own_poll_votes;
DROP TABLE own_polls;
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_messages_kind_check' AND c.conrelid = 'chat_group_messages'::regclass;
    have := ARRAY(SELECT k FROM unnest(have) k WHERE k <> 'poll' ORDER BY k);
    ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
    EXECUTE format('ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
