-- +goose Up
-- The store page's templates, the owner's side (docs/STORE_THEME_DESIGN.md
-- §7.2–§7.4, second batch).
--
-- Every look a store publishes on a channel is kept, the newest 20 of each
-- store, brand and channel: who published it and when, and the look itself,
-- so that the owner can go back to any of them (publishing it again).
-- restored_from is the one it was taken back from.
CREATE TABLE store_theme_history (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id      BIGINT NOT NULL DEFAULT 0,
    channel       TEXT NOT NULL CHECK (channel IN ('delivery', 'qr', 'ipad')),
    look          JSONB NOT NULL,
    published_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    restored_from BIGINT
);
CREATE INDEX store_theme_history_of ON store_theme_history (branch_id, brand_id, channel, id DESC);

-- A link to look at a look before it is published, on the owner's own phone
-- or anyone's they give it to, for an hour: the store's page drawn with it,
-- which guests never see. Kept here rather than in the link so that the
-- link (and its QR code) stays short.
CREATE TABLE store_theme_previews (
    token      TEXT PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id   BIGINT NOT NULL DEFAULT 0,
    channel    TEXT NOT NULL CHECK (channel IN ('delivery', 'qr', 'ipad')),
    look       JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX store_theme_previews_expiry ON store_theme_previews (expires_at);

-- +goose Down
DROP TABLE store_theme_previews;
DROP TABLE store_theme_history;
