-- +goose Up
-- How a store template does once stores show it (docs/STORE_THEME_DESIGN.md
-- §9; third batch, §17.13).
--
-- The store page's shells count, for each template version and hour, the
-- pages opened with it (opens), those it broke on (errors: a template that
-- throws gives way to classic, so these are fallbacks too), those that gave
-- way to classic for any reason (fallbacks: not come in 3 seconds, not
-- downloaded, broken), those something was added to the cart on (adds) and
-- that went on to checkout (checkouts), and how long the first screen took:
-- ms counts the opens in buckets (ThemeMsBuckets in
-- internal/app/store_themes_stats.go). Nothing on who the guest is.
CREATE TABLE theme_stats_hourly (
    theme     TEXT NOT NULL,
    version   TEXT NOT NULL,
    hour      TIMESTAMPTZ NOT NULL,
    opens     INTEGER NOT NULL DEFAULT 0,
    errors    INTEGER NOT NULL DEFAULT 0,
    fallbacks INTEGER NOT NULL DEFAULT 0,
    adds      INTEGER NOT NULL DEFAULT 0,
    checkouts INTEGER NOT NULL DEFAULT 0,
    ms        INTEGER[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (theme, version, hour)
);
CREATE INDEX theme_stats_hourly_hour ON theme_stats_hourly (hour);

-- blocked_auto: blocked by the watch, not by a person. watch_from: the
-- watch reads only the hours begun since (set when a template is unblocked:
-- the hour it broke in does not count again).
ALTER TABLE themes ADD COLUMN blocked_auto BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE themes ADD COLUMN watch_from TIMESTAMPTZ;

-- What the watch told the platform: a template it blocked (more than 1% of
-- 200 or more opens broke), or one whose guests went from the cart to
-- checkout 30% less than the same hour a week before (told, not blocked).
-- One a template, kind and hour.
CREATE TABLE theme_alerts (
    id      BIGSERIAL PRIMARY KEY,
    theme   TEXT NOT NULL REFERENCES themes(key) ON DELETE CASCADE,
    version TEXT NOT NULL,
    kind    TEXT NOT NULL CHECK (kind IN ('blocked', 'conversion')),
    hour    TIMESTAMPTZ NOT NULL,
    facts   JSONB NOT NULL DEFAULT '{}',
    at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at TIMESTAMPTZ,
    read_at TIMESTAMPTZ,
    read_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    UNIQUE (theme, kind, hour)
);
-- +goose Down
DROP TABLE theme_alerts;
ALTER TABLE themes DROP COLUMN watch_from;
ALTER TABLE themes DROP COLUMN blocked_auto;
DROP TABLE theme_stats_hourly;
