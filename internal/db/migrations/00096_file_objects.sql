-- +goose Up
-- The other files move to the object store too (docs/OBJECT_STORAGE_DESIGN.md,
-- second batch). A row holds the file itself, as before, or "object": the
-- token of the file's row in uploads. Rows written while files went to the
-- database keep their bytes.
ALTER TABLE store_media ADD COLUMN object TEXT, ADD COLUMN poster_object TEXT,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT store_media_file CHECK (content IS NOT NULL OR object IS NOT NULL);
ALTER TABLE mall_banners ADD COLUMN object TEXT;
ALTER TABLE chat_images ADD COLUMN object TEXT,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT chat_images_file CHECK (content IS NOT NULL OR object IS NOT NULL);
ALTER TABLE support_images ADD COLUMN object TEXT,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT support_images_file CHECK (content IS NOT NULL OR object IS NOT NULL);
ALTER TABLE delivery_proofs ADD COLUMN object TEXT,
    ALTER COLUMN image DROP NOT NULL,
    ADD CONSTRAINT delivery_proofs_file CHECK (image IS NOT NULL OR object IS NOT NULL);
ALTER TABLE customer_address_photos ADD COLUMN object TEXT,
    ALTER COLUMN image DROP NOT NULL,
    ADD CONSTRAINT customer_address_photos_file CHECK (image IS NOT NULL OR object IS NOT NULL);
ALTER TABLE customer_avatars ADD COLUMN object TEXT,
    ALTER COLUMN image DROP NOT NULL,
    ADD CONSTRAINT customer_avatars_file CHECK (image IS NOT NULL OR object IS NOT NULL);

-- What the weekly comparison of the buckets with this table found
-- (design §6, case 6). Nothing here is deleted by itself.
CREATE TABLE upload_strays (
    id         BIGSERIAL PRIMARY KEY,
    -- orphan: a file in the bucket that no row knows; missing: a row whose file is gone
    problem    TEXT NOT NULL CHECK (problem IN ('orphan','missing')),
    bucket     TEXT NOT NULL CHECK (bucket IN ('public','private')),
    key        TEXT NOT NULL,
    size       BIGINT NOT NULL DEFAULT 0,
    found_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    seen_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (bucket, key)
);

-- What the clean-up did, a row per day it did anything, for the back office.
CREATE TABLE upload_runs (
    id         BIGSERIAL PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('clean','reconcile')),
    at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    expired    INT NOT NULL DEFAULT 0,
    trashed    INT NOT NULL DEFAULT 0,
    deleted    INT NOT NULL DEFAULT 0,
    orphans    INT NOT NULL DEFAULT 0,
    missing    INT NOT NULL DEFAULT 0
);
CREATE INDEX upload_runs_at ON upload_runs (kind, at);

-- +goose Down
DROP TABLE upload_runs;
DROP TABLE upload_strays;
DELETE FROM customer_avatars WHERE image IS NULL;
DELETE FROM customer_address_photos WHERE image IS NULL;
DELETE FROM delivery_proofs WHERE image IS NULL;
DELETE FROM support_images WHERE content IS NULL;
DELETE FROM chat_images WHERE content IS NULL;
DELETE FROM store_media WHERE content IS NULL;
ALTER TABLE customer_avatars DROP CONSTRAINT customer_avatars_file, ALTER COLUMN image SET NOT NULL, DROP COLUMN object;
ALTER TABLE customer_address_photos DROP CONSTRAINT customer_address_photos_file, ALTER COLUMN image SET NOT NULL, DROP COLUMN object;
ALTER TABLE delivery_proofs DROP CONSTRAINT delivery_proofs_file, ALTER COLUMN image SET NOT NULL, DROP COLUMN object;
ALTER TABLE support_images DROP CONSTRAINT support_images_file, ALTER COLUMN content SET NOT NULL, DROP COLUMN object;
ALTER TABLE chat_images DROP CONSTRAINT chat_images_file, ALTER COLUMN content SET NOT NULL, DROP COLUMN object;
ALTER TABLE mall_banners DROP COLUMN object;
ALTER TABLE store_media DROP CONSTRAINT store_media_file, ALTER COLUMN content SET NOT NULL, DROP COLUMN object, DROP COLUMN poster_object;
