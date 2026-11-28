-- +goose Up
-- Importing goods from pictures of a price list (docs/MENU_IMAGE_IMPORT_DESIGN.md).
-- An import is either a spreadsheet or a set of pictures; a picture import
-- can be taken back, so it keeps what it changed.
ALTER TABLE menu_imports
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'excel' CHECK (kind IN ('excel', 'image')),
    ADD COLUMN notes JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN undo JSONB,
    ADD COLUMN undone_at TIMESTAMPTZ,
    ADD COLUMN undone_by BIGINT,
    ADD COLUMN undo_result JSONB,
    ADD COLUMN uploader TEXT NOT NULL DEFAULT '',
    ADD COLUMN price_count INT NOT NULL DEFAULT 0;
ALTER TABLE menu_imports DROP CONSTRAINT menu_imports_status_check;
ALTER TABLE menu_imports ADD CONSTRAINT menu_imports_status_check
    CHECK (status IN ('pending', 'parsed', 'failed', 'applied', 'undone', 'cancelled'));

-- One uploaded picture and what the model read from it.
CREATE TABLE menu_import_images (
    id            BIGSERIAL PRIMARY KEY,
    import_id     BIGINT NOT NULL REFERENCES menu_imports(id) ON DELETE CASCADE,
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    seq           INT NOT NULL,
    filename      TEXT NOT NULL DEFAULT '',
    media_type    TEXT NOT NULL DEFAULT 'image/jpeg',
    content       BYTEA,                 -- removed 30 days after the import ended
    sha256        TEXT NOT NULL,
    width         INT NOT NULL DEFAULT 0,
    height        INT NOT NULL DEFAULT 0,
    pages         INT NOT NULL DEFAULT 1,
    status        TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'reading', 'done', 'failed')),
    error         TEXT NOT NULL DEFAULT '',  -- a code: unreadable, not_price_list, no_items, service, off, refused, too_many
    attempts      INT NOT NULL DEFAULT 0,
    model         TEXT NOT NULL DEFAULT '',
    input_tokens  INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    item_count    INT NOT NULL DEFAULT 0,
    cached        BOOLEAN NOT NULL DEFAULT false, -- the result of the same picture read earlier was used
    price_checked BOOLEAN NOT NULL DEFAULT false, -- prices were compared with a second text reading
    result        JSONB,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at    TIMESTAMPTZ,
    finished_at   TIMESTAMPTZ
);
CREATE INDEX menu_import_images_import ON menu_import_images (import_id, seq);
CREATE INDEX menu_import_images_branch ON menu_import_images (branch_id, created_at DESC);
CREATE INDEX menu_import_images_sha ON menu_import_images (branch_id, sha256) WHERE status = 'done';

-- The import that made an item, so that taking the import back finds it.
ALTER TABLE menu_items ADD COLUMN import_id BIGINT;
CREATE INDEX menu_items_import ON menu_items (import_id) WHERE import_id IS NOT NULL;

-- +goose Down
DROP INDEX menu_items_import;
ALTER TABLE menu_items DROP COLUMN import_id;
DROP TABLE menu_import_images;
DELETE FROM menu_imports WHERE kind = 'image';
ALTER TABLE menu_imports DROP CONSTRAINT menu_imports_status_check;
ALTER TABLE menu_imports ADD CONSTRAINT menu_imports_status_check
    CHECK (status IN ('pending', 'parsed', 'failed', 'applied'));
ALTER TABLE menu_imports DROP COLUMN kind, DROP COLUMN notes, DROP COLUMN undo, DROP COLUMN undone_at,
    DROP COLUMN undone_by, DROP COLUMN undo_result, DROP COLUMN uploader, DROP COLUMN price_count;
