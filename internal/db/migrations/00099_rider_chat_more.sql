-- +goose Up
-- Rider chat, second part (docs/RIDER_CHAT_DESIGN.md): a complaint of the
-- customer or the rider about their conversation, for the platform.
CREATE TABLE rider_reports (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES rider_threads(order_id) ON DELETE CASCADE,
    reported_by TEXT NOT NULL CHECK (reported_by IN ('customer','rider')),
    rider_id    BIGINT REFERENCES users(id),
    reason      TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 2000),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at TIMESTAMPTZ
);
CREATE INDEX rider_reports_order_idx ON rider_reports (order_id);
CREATE INDEX rider_reports_open_idx ON rider_reports (created_at DESC) WHERE resolved_at IS NULL;

-- +goose Down
DROP TABLE rider_reports;
