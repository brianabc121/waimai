-- +goose Up
-- The store page's templates, the platform's side (docs/STORE_THEME_DESIGN.md
-- §8.5, §8.6, §10, §11; third batch, §17.11).
--
-- A template's code comes with the build (web/src/themes/<key>/, registered
-- in internal/app/store_themes.go); the server records each one it carries
-- when it starts (SyncThemes). Whether stores may use it is decided here:
--   new     in the build, not yet open to any store (waiting for review)
--   trial   open to the stores on trial (theme_trials) only
--   listed  open to every store, in the market
--   blocked open to none; the stores using it show classic again
-- state_before is where unblocking goes back to.
CREATE TABLE themes (
    key            TEXT PRIMARY KEY,
    state          TEXT NOT NULL DEFAULT 'new' CHECK (state IN ('new', 'trial', 'listed', 'blocked')),
    state_before   TEXT NOT NULL DEFAULT 'new' CHECK (state_before IN ('new', 'trial', 'listed')),
    listed_version TEXT NOT NULL DEFAULT '',
    listed_at      TIMESTAMPTZ,
    blocked_reason TEXT NOT NULL DEFAULT '',
    blocked_at     TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Every version of a template a build has carried, and its review: the
-- automatic checks' report (the template's part of theme-report.json, from
-- CI or make theme-check), the reviewer's look at what a machine cannot
-- judge (checks: MB10, MB13, MB21-MB24, each "ok" or what is wrong) and
-- the outcome.
CREATE TABLE theme_versions (
    id          BIGSERIAL PRIMARY KEY,
    theme       TEXT NOT NULL REFERENCES themes(key) ON DELETE CASCADE,
    version     TEXT NOT NULL,
    manifest    JSONB NOT NULL DEFAULT '{}',
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    review      TEXT NOT NULL DEFAULT 'waiting' CHECK (review IN ('waiting', 'passed', 'returned')),
    report      JSONB,
    report_at   TIMESTAMPTZ,
    report_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    checks      JSONB NOT NULL DEFAULT '{}',
    note        TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    reviewed_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    UNIQUE (theme, version)
);

-- The report's screenshots, made small (JPEG), for the review's wall:
-- path as in the report (shots/<key>/T01.phone.orange.png, diff/...).
CREATE TABLE theme_report_shots (
    version_id BIGINT NOT NULL REFERENCES theme_versions(id) ON DELETE CASCADE,
    path       TEXT NOT NULL,
    jpeg       BYTEA NOT NULL,
    PRIMARY KEY (version_id, path)
);

-- The stores trying a template before it is listed (§8.6): picked by the
-- platform; ends_at closes the week its numbers are read over, the store
-- keeps the template until the platform lists it or ends the trial.
CREATE TABLE theme_trials (
    theme      TEXT NOT NULL REFERENCES themes(key) ON DELETE CASCADE,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ends_at    TIMESTAMPTZ NOT NULL,
    added_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    PRIMARY KEY (theme, branch_id)
);
CREATE INDEX theme_trials_branch ON theme_trials (branch_id);

-- classic is the page as it was before templates: listed, its first
-- version passed. It is also where every other template falls back to.
INSERT INTO themes (key, state, state_before, listed_version, listed_at) VALUES ('classic', 'listed', 'listed', '1.0.0', now());
INSERT INTO theme_versions (theme, version, review, note, reviewed_at)
    VALUES ('classic', '1.0.0', 'passed', '模板以前的点单页原样搬过来，不另审', now());

-- +goose Down
DROP TABLE theme_trials;
DROP TABLE theme_report_shots;
DROP TABLE theme_versions;
DROP TABLE themes;
