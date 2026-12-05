-- +goose Up
-- Security plan batch 3 (docs/SECURITY_DESIGN.md §6.2.3, SEC-3, Q4, Q5): the
-- stored sensitive data is sealed with a data key of its purpose and month,
-- and each data key with the master key DATA_KEY, which is not in the
-- database. A month's key is destroyed once all of that month is past
-- keeping: from then on its data cannot be read, in old backups either.
CREATE TABLE data_keys (
    id           SERIAL PRIMARY KEY,
    -- chat, evidence, assist, form: a key a month; id, settings: one key
    purpose      TEXT NOT NULL,
    -- the first day of the month the key seals; 1970-01-01 for one key
    month        DATE NOT NULL,
    -- the key, sealed with the master key; NULL once destroyed
    wrapped      BYTEA,
    -- which master key sealed it (a hash of it, not the key)
    master_id    TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    destroyed_at TIMESTAMPTZ,
    UNIQUE (purpose, month),
    CHECK ((wrapped IS NULL) = (destroyed_at IS NOT NULL))
);

-- +goose Down
DROP TABLE data_keys;
