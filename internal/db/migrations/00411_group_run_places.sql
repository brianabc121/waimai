-- +goose Up
-- 商家拼单's saved places and their weekly plan (docs/MERCHANT_GROUP_ORDER_DESIGN.md
-- SJ32, SJ33; batch 5a). A place is a brand's: where its runs are taken
-- (picked when starting one), with a lasting code for a poster in the lobby,
-- /go/p/<code>, and the customers who asked to be told of its runs. The plan
-- is on the place, not a table of its own: a place has one (§20.10).
CREATE TABLE group_run_places (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    brand_id    BIGINT NOT NULL REFERENCES brands(id),
    -- its poster's link, /go/p/<code>
    code        TEXT NOT NULL,
    name        TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 30),
    line        TEXT NOT NULL DEFAULT '' CHECK (char_length(line) <= 300),
    lat         DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng         DOUBLE PRECISION NOT NULL CHECK (lng BETWEEN -180 AND 180),
    shelf       TEXT NOT NULL DEFAULT '' CHECK (char_length(shelf) <= 50),
    -- 每周自动发 (SJ33): on these days (ISO, 1 = Monday) at post_at, on the
    -- store's clock, a run for serve_at that day is started, closing
    -- close_before minutes earlier, sent to these groups and told to the
    -- place's watchers; plan_run is the rest of it (fee, minimum, 成团, goods,
    -- note, pay...), as GroupRunIn has them
    plan_days   INT[] NOT NULL DEFAULT '{}',
    plan_serve  TEXT NOT NULL DEFAULT '12:00' CHECK (plan_serve ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    plan_close_before INT NOT NULL DEFAULT 60 CHECK (plan_close_before BETWEEN 20 AND 720),
    plan_post   TEXT NOT NULL DEFAULT '09:00' CHECK (plan_post ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    plan_groups BIGINT[] NOT NULL DEFAULT '{}',
    plan_tell   BOOLEAN NOT NULL DEFAULT true,
    plan_run    JSONB NOT NULL DEFAULT '{}',
    -- the days it is not started (a holiday), and stopped for a while
    plan_skips  DATE[] NOT NULL DEFAULT '{}',
    plan_paused BOOLEAN NOT NULL DEFAULT false,
    -- when the clock starts the next one; NULL: no plan, or paused
    plan_next   TIMESTAMPTZ,
    -- who set it: the runs are started, and sent to the groups, as them
    plan_by     BIGINT REFERENCES users(id),
    -- the last day it came: the run started, or why none (late, closed, sender_gone, same, error)
    plan_last_on  DATE,
    plan_last_run BIGINT,
    plan_last_why TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT group_run_places_days CHECK (plan_days <@ ARRAY[1, 2, 3, 4, 5, 6, 7])
);
CREATE UNIQUE INDEX group_run_places_code ON group_run_places (code);
CREATE INDEX group_run_places_branch ON group_run_places (branch_id, id);
CREATE INDEX group_run_places_due ON group_run_places (plan_next) WHERE plan_next IS NOT NULL;

-- "有拼单时提醒我" (SJ32): told when a run for the place starts, until they stop it
CREATE TABLE group_run_watchers (
    place_id    BIGINT NOT NULL REFERENCES group_run_places(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (place_id, customer_id)
);
CREATE INDEX group_run_watchers_customer ON group_run_watchers (customer_id);

-- a run at a saved place, and the day of its plan it was started for: one
-- a day (a place taken away leaves its runs as they were)
ALTER TABLE group_runs ADD COLUMN place_id BIGINT REFERENCES group_run_places(id) ON DELETE SET NULL,
    ADD COLUMN plan_day DATE;
CREATE INDEX group_runs_place ON group_runs (place_id, serve_at DESC) WHERE place_id IS NOT NULL;
CREATE UNIQUE INDEX group_runs_plan_day ON group_runs (place_id, plan_day) WHERE plan_day IS NOT NULL;

-- +goose Down
DROP INDEX group_runs_plan_day;
DROP INDEX group_runs_place;
ALTER TABLE group_runs DROP COLUMN plan_day, DROP COLUMN place_id;
DROP TABLE group_run_watchers;
DROP TABLE group_run_places;
