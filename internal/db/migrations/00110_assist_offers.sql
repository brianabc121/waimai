-- +goose Up
-- The message assistant knows the store's offers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
-- §5): it may bring one up itself, once an inquiry, where the store lets it
-- ("主动提活动", on unless the store turns it off). promo_mentioned is the
-- offer it brought up, in its words, and when: once per inquiry, and the
-- weekly report counts the orders after it.
ALTER TABLE assist_settings ADD COLUMN promote BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE assist_cases ADD COLUMN promo_mentioned TEXT NOT NULL DEFAULT '',
    ADD COLUMN promo_mentioned_at TIMESTAMPTZ;

-- The debug page keeps the cards under each answer and the offer it brought up.
ALTER TABLE assist_debug_results ADD COLUMN cards JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN mentioned TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE assist_debug_results DROP COLUMN mentioned, DROP COLUMN cards;
ALTER TABLE assist_cases DROP COLUMN promo_mentioned_at, DROP COLUMN promo_mentioned;
ALTER TABLE assist_settings DROP COLUMN promote;
