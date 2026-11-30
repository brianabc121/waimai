-- Location cards (docs/CARD_MESSAGE_DESIGN.md §9). The rider and the customer
-- send where they are in the order's conversation: a message of kind
-- 'location' whose body is {"lat","lng","acc","name","addr","note"}. A
-- customer sends "my location" to a store as a card that names a row of
-- chat_locations. Both lose the point 30 days after (§9.6, Q21).

-- +goose Up
ALTER TABLE rider_messages DROP CONSTRAINT rider_messages_kind_check;
ALTER TABLE rider_messages ADD CONSTRAINT rider_messages_kind_check
    CHECK (kind IN ('text','quick','image','voice','video','call','event','location'));

CREATE TABLE chat_locations (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- NULL once cleared: the card then only says a location was sent
    lat         DOUBLE PRECISION,
    lng         DOUBLE PRECISION,
    -- how exact the phone said it was, in metres; 0 for a place picked on the map
    acc         INT NOT NULL DEFAULT 0,
    name        TEXT NOT NULL DEFAULT '',
    addr        TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    cleared_at  TIMESTAMPTZ
);
CREATE INDEX chat_locations_customer_idx ON chat_locations (customer_id, created_at);
CREATE INDEX chat_locations_age_idx ON chat_locations (created_at) WHERE cleared_at IS NULL;

-- +goose Down
DROP TABLE chat_locations;
DELETE FROM rider_messages WHERE kind = 'location';
ALTER TABLE rider_messages DROP CONSTRAINT rider_messages_kind_check;
ALTER TABLE rider_messages ADD CONSTRAINT rider_messages_kind_check
    CHECK (kind IN ('text','quick','image','voice','video','call','event'));
