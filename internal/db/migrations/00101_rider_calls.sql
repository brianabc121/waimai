-- +goose Up
-- Voice calls between a customer and the rider of an order
-- (docs/RIDER_CHAT_DESIGN.md §8). The sound goes through LiveKit; this table
-- is who rang whom, whether it was answered and how long they spoke. A call
-- that ended leaves a line in the conversation (rider_messages, kind 'call').
CREATE TABLE rider_calls (
    id             BIGSERIAL PRIMARY KEY,
    order_id       BIGINT NOT NULL REFERENCES rider_threads(order_id) ON DELETE CASCADE,
    rider_id       BIGINT NOT NULL REFERENCES users(id),
    customer_id    BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    caller         TEXT NOT NULL CHECK (caller IN ('customer', 'rider')),
    state          TEXT NOT NULL DEFAULT 'ringing' CHECK (state IN ('ringing', 'active', 'ended')),
    -- ok: they spoke and one hung up. missed: nobody answered. cancelled: the
    -- caller gave up. declined: the other side refused. busy: the other side
    -- was in another call. dropped: one side disappeared during the call.
    result         TEXT NOT NULL DEFAULT '' CHECK (result IN ('', 'ok', 'missed', 'cancelled', 'declined', 'busy', 'dropped')),
    started_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    answered_at    TIMESTAMPTZ,
    ended_at       TIMESTAMPTZ,
    -- when each side's page last asked about the call: a side that stops
    -- asking has lost its connection or closed the page
    caller_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    callee_seen_at TIMESTAMPTZ,
    sec            INT NOT NULL DEFAULT 0
);
CREATE INDEX rider_calls_live ON rider_calls (id) WHERE state <> 'ended';
CREATE INDEX rider_calls_rider ON rider_calls (rider_id) WHERE state <> 'ended';
CREATE INDEX rider_calls_customer ON rider_calls (customer_id) WHERE state <> 'ended';
CREATE INDEX rider_calls_order ON rider_calls (order_id, id);

-- +goose Down
DROP TABLE rider_calls;
