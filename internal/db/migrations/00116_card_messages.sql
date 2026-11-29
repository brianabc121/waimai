-- +goose Up
-- Card messages (docs/CARD_MESSAGE_DESIGN.md, first part): a message of a
-- store's chat or of the platform's support can be a row of cards — products,
-- offers, coupons to claim, top-up tiers, a store, an order, a customer's own
-- coupon. The message keeps only kinds and numbers (body: their JSON, with
-- the price each product had when it was sent); whoever opens it sees them as
-- they are now.

ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_kind_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_kind_check
    CHECK (kind IN ('text','image','order','system','cards'));
ALTER TABLE support_messages DROP CONSTRAINT support_messages_kind_check;
ALTER TABLE support_messages ADD CONSTRAINT support_messages_kind_check
    CHECK (kind IN ('text','image','order','cards'));
-- a page of messages asks for the prices its cards were sent with
CREATE INDEX chat_messages_cards ON chat_messages (client_msg_id) WHERE kind = 'cards';
CREATE INDEX support_messages_cards ON support_messages (client_msg_id) WHERE kind = 'cards';

-- What a customer did with the cards of a message (§11.4, §12): opened one,
-- claimed the coupon of one. Shown to the store under its own message only
-- (Q15), never as a trail of what the customer looked at (Q16).
CREATE TABLE card_events (
    id            BIGSERIAL PRIMARY KEY,
    -- chat: a store's chat (chat_threads); support: the platform's (support_threads)
    chat          TEXT NOT NULL CHECK (chat IN ('chat', 'support')),
    thread_id     BIGINT NOT NULL,
    client_msg_id TEXT NOT NULL,
    k             TEXT NOT NULL,
    card_id       BIGINT NOT NULL,
    customer_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    event         TEXT NOT NULL CHECK (event IN ('open', 'claim')),
    at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (chat, client_msg_id, k, card_id, customer_id, event)
);
CREATE INDEX card_events_thread ON card_events (chat, thread_id, at);

-- +goose Down
DROP TABLE card_events;
DROP INDEX support_messages_cards;
DROP INDEX chat_messages_cards;
DELETE FROM support_messages WHERE kind = 'cards';
DELETE FROM chat_messages WHERE kind = 'cards';
ALTER TABLE support_messages DROP CONSTRAINT support_messages_kind_check;
ALTER TABLE support_messages ADD CONSTRAINT support_messages_kind_check CHECK (kind IN ('text','image','order'));
ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_kind_check;
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_kind_check CHECK (kind IN ('text','image','order','system'));
