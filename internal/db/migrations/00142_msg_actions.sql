-- +goose Up
-- Quote, react and recall (docs/IM_UX_DESIGN.md §6.6–§6.9) in the one-to-one
-- conversations: a store's, platform support, the rider's, second-hand and
-- job ones. A recalled message keeps its words for the platform (disputes
-- and reports); the two sides see that it was recalled.
ALTER TABLE chat_messages ADD COLUMN reply_to BIGINT REFERENCES chat_messages(id) ON DELETE SET NULL,
    ADD COLUMN recalled_at TIMESTAMPTZ;
ALTER TABLE support_messages ADD COLUMN reply_to BIGINT REFERENCES support_messages(id) ON DELETE SET NULL,
    ADD COLUMN recalled_at TIMESTAMPTZ;
ALTER TABLE rider_messages ADD COLUMN reply_to BIGINT REFERENCES rider_messages(id) ON DELETE SET NULL,
    ADD COLUMN recalled_at TIMESTAMPTZ;
ALTER TABLE deal_messages ADD COLUMN reply_to BIGINT REFERENCES deal_messages(id) ON DELETE SET NULL,
    ADD COLUMN recalled_at TIMESTAMPTZ;
ALTER TABLE chat_group_messages ADD COLUMN recalled_at TIMESTAMPTZ;

-- One reaction from each side on a message: tapping the same one again takes
-- it back, another one replaces it. who is the side's account (c_1, b_2,
-- s_2, p_1) in a store's chat and support, the side (customer, rider,
-- other) in a rider's and a deal's, the customer (c_1) in a group.
CREATE TABLE msg_reactions (
    kind   TEXT NOT NULL CHECK (kind IN ('store', 'support', 'rider', 'deal', 'group')),
    msg_id BIGINT NOT NULL,
    who    TEXT NOT NULL,
    emoji  TEXT NOT NULL,
    at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, msg_id, who)
);

-- +goose Down
DROP TABLE msg_reactions;
ALTER TABLE chat_group_messages DROP COLUMN recalled_at;
ALTER TABLE deal_messages DROP COLUMN reply_to, DROP COLUMN recalled_at;
ALTER TABLE rider_messages DROP COLUMN reply_to, DROP COLUMN recalled_at;
ALTER TABLE support_messages DROP COLUMN reply_to, DROP COLUMN recalled_at;
ALTER TABLE chat_messages DROP COLUMN reply_to, DROP COLUMN recalled_at;
