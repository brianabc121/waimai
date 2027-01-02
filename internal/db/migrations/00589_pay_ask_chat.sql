-- +goose Up
-- 让 TA 帮忙付款第三批 (docs/PAY_FOR_ME_DESIGN.md §4–§6, §15.3): a request to
-- pay sent in the chats: to a friend's private chat (thread_id, customer_id),
-- or to a group customers made (group_id), once to each. msg_id is its card.
CREATE TABLE pay_ask_sends (
    id          BIGSERIAL PRIMARY KEY,
    ask_id      BIGINT NOT NULL REFERENCES pay_asks(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id),
    thread_id   BIGINT REFERENCES deal_threads(id) ON DELETE SET NULL,
    group_id    BIGINT REFERENCES chat_groups(id) ON DELETE CASCADE,
    msg_id      BIGINT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT pay_ask_sends_to CHECK (num_nonnulls(customer_id, group_id) = 1)
);
CREATE UNIQUE INDEX pay_ask_sends_friend ON pay_ask_sends (ask_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE UNIQUE INDEX pay_ask_sends_group ON pay_ask_sends (ask_id, group_id) WHERE group_id IS NOT NULL;
CREATE INDEX pay_ask_sends_to_one ON pay_ask_sends (customer_id, created_at) WHERE customer_id IS NOT NULL;

-- who looked at the request, and who said 这次不了: for the one who asked only
CREATE TABLE pay_ask_looks (
    ask_id      BIGINT NOT NULL REFERENCES pay_asks(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    declined_at TIMESTAMPTZ,
    PRIMARY KEY (ask_id, customer_id)
);

-- the one who asked was told that its time is nearly up; their thanks once paid
ALTER TABLE pay_asks ADD COLUMN warned_at TIMESTAMPTZ,
    ADD COLUMN thanks TEXT NOT NULL DEFAULT '' CHECK (char_length(thanks) <= 50);

-- the card in a private chat, and the grey line once it is paid
-- +goose StatementBegin
DO $$
DECLARE kinds TEXT;
BEGIN
    SELECT string_agg(quote_literal(k), ',') INTO kinds FROM (
        SELECT DISTINCT (regexp_matches(pg_get_constraintdef(c.oid), '''([a-z_]+)''', 'g'))[1] k
        FROM pg_constraint c WHERE c.conname = 'deal_messages_kind_check' AND c.conrelid = 'deal_messages'::regclass
        UNION SELECT 'payask') x;
    ALTER TABLE deal_messages DROP CONSTRAINT deal_messages_kind_check;
    EXECUTE format('ALTER TABLE deal_messages ADD CONSTRAINT deal_messages_kind_check CHECK (kind IN (%s))', kinds);
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM deal_messages WHERE kind = 'payask';
-- +goose StatementBegin
DO $$
DECLARE kinds TEXT;
BEGIN
    SELECT string_agg(quote_literal(k), ',') INTO kinds FROM (
        SELECT DISTINCT (regexp_matches(pg_get_constraintdef(c.oid), '''([a-z_]+)''', 'g'))[1] k
        FROM pg_constraint c WHERE c.conname = 'deal_messages_kind_check' AND c.conrelid = 'deal_messages'::regclass) x
    WHERE k <> 'payask';
    ALTER TABLE deal_messages DROP CONSTRAINT deal_messages_kind_check;
    EXECUTE format('ALTER TABLE deal_messages ADD CONSTRAINT deal_messages_kind_check CHECK (kind IN (%s))', kinds);
END $$;
-- +goose StatementEnd
ALTER TABLE pay_asks DROP COLUMN thanks, DROP COLUMN warned_at;
DROP TABLE pay_ask_looks;
DROP TABLE pay_ask_sends;
