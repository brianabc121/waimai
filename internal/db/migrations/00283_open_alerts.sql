-- +goose Up
-- The open API, sixth batch, first part (docs/OPEN_API_DESIGN.md §9.5, Q22):
-- the alerts. The worker looks every minute; what holds opens an alert (one
-- open at a time for a thing), told once to the alert webhook and, when it is
-- a merchant's, to the store owner; what has not held for 30 minutes closes.

CREATE TABLE open_alerts (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('errors', 'limited', 'push_refused', 'mismatch', 'webhook_failing',
        'key_countries', 'revoked_tried', 'busy')),
    -- what it is about: a key, a partner, a webhook address, or the server (all 0)
    key_id      BIGINT NOT NULL DEFAULT 0,
    partner_id  BIGINT NOT NULL DEFAULT 0,
    endpoint_id BIGINT NOT NULL DEFAULT 0,
    merchant_id BIGINT NOT NULL DEFAULT 0,
    -- the numbers that set it off, the latest look's
    facts       JSONB NOT NULL DEFAULT '{}',
    opened_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the last look that found it still so
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ,
    -- told to the alert webhook (WALLET_ALERT_WEBHOOK), to the store owner
    sent_at     TIMESTAMPTZ,
    noted_at    TIMESTAMPTZ,
    -- an administrator clicked 知道了: the red dot goes, the line stays while it lasts
    read_at     TIMESTAMPTZ,
    read_by     BIGINT REFERENCES users(id)
);
CREATE UNIQUE INDEX open_alerts_open_idx ON open_alerts (kind, key_id, partner_id, endpoint_id) WHERE closed_at IS NULL;
CREATE INDEX open_alerts_opened_idx ON open_alerts (opened_at DESC);

-- The country a call came from, as the CDN in front says (CF-IPCountry);
-- empty without one. A key called from 3 countries in an hour is an alert.
ALTER TABLE open_api_requests ADD COLUMN country TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE open_api_requests DROP COLUMN country;
DROP TABLE open_alerts;
