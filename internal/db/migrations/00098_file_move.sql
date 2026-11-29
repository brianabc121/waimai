-- +goose Up
-- Moving the files that are kept in the database to the object store
-- (docs/OBJECT_STORAGE_DESIGN.md §10). A moved row holds both its bytes and
-- "object" until an administrator clears the bytes.
ALTER TABLE store_images ADD COLUMN object TEXT,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT store_images_file CHECK (content IS NOT NULL OR object IS NOT NULL);

-- The one move there is.
--   idle     never started
--   running  the worker copies files
--   paused   stopped by an administrator; goes on where it stopped
--   clearing the worker empties the bytes of the rows that were moved
-- read_from: where a row that has both its bytes and an object is read from.
CREATE TABLE file_move (
    id           INT PRIMARY KEY CHECK (id = 1),
    status       TEXT NOT NULL DEFAULT 'idle' CHECK (status IN ('idle','running','paused','clearing')),
    read_from    TEXT NOT NULL DEFAULT 'store' CHECK (read_from IN ('store','db')),
    copied       INT NOT NULL DEFAULT 0,
    copied_bytes BIGINT NOT NULL DEFAULT 0,
    cleared      INT NOT NULL DEFAULT 0,
    started_at   TIMESTAMPTZ,
    -- copied_at: when the last file to copy was copied
    copied_at    TIMESTAMPTZ,
    cleared_at   TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO file_move (id) VALUES (1);

-- Files that could not be copied or cleared; three failures and a file is
-- left alone until an administrator says to try again.
CREATE TABLE file_move_failures (
    source   TEXT NOT NULL,
    row_key  TEXT NOT NULL,
    attempts INT NOT NULL DEFAULT 1,
    error    TEXT NOT NULL,
    at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source, row_key)
);

-- +goose Down
DROP TABLE file_move_failures;
DROP TABLE file_move;
DELETE FROM store_images WHERE content IS NULL;
ALTER TABLE store_images DROP CONSTRAINT store_images_file, ALTER COLUMN content SET NOT NULL, DROP COLUMN object;
