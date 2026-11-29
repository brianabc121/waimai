-- +goose Up
-- Files kept in an object store (docs/OBJECT_STORAGE_DESIGN.md §5). One row
-- per file, from the moment a browser asks to upload it:
--   pending   an address to upload to was given out; the file may be in tmp/
--   ready     uploaded, checked and copied to its place
--   rejected  uploaded, but not what it claimed to be; deleted at once
--   expired   never uploaded, or never reported as uploaded, within a day
--   trashed   no longer used by anything; kept under trash/ for 30 days
--   deleted   gone from the store
-- The token is what an address of the file carries (/api/v1/images/<token>);
-- the key is where it is in the bucket.
CREATE TABLE uploads (
    id            BIGSERIAL PRIMARY KEY,
    token         TEXT NOT NULL UNIQUE,
    kind          TEXT NOT NULL,
    bucket        TEXT NOT NULL CHECK (bucket IN ('public','private')),
    key           TEXT NOT NULL,
    mime          TEXT NOT NULL,
    size          BIGINT NOT NULL CHECK (size > 0),
    branch_id     BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    actor_type    TEXT NOT NULL,
    actor_id      BIGINT,
    -- direct: sent by the browser straight to the store, not through this server
    direct        BOOLEAN NOT NULL,
    state         TEXT NOT NULL CHECK (state IN ('pending','ready','rejected','expired','trashed','deleted')),
    reject_reason TEXT NOT NULL DEFAULT '',
    -- refs: in how many places the file was in use when last looked (refs_at);
    -- used_at: the last time it was seen in use.
    refs          INT NOT NULL DEFAULT 0,
    refs_at       TIMESTAMPTZ,
    used_at       TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at  TIMESTAMPTZ,
    trashed_at    TIMESTAMPTZ,
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX uploads_state ON uploads (state, created_at);
CREATE INDEX uploads_actor ON uploads (actor_type, actor_id, created_at);
CREATE INDEX uploads_branch ON uploads (branch_id, created_at) WHERE branch_id IS NOT NULL;

-- +goose Down
DROP TABLE uploads;
