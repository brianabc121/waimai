-- +goose Up
-- Every file the database keeps can go to the object store (2026-12-16
-- check of where files are kept, docs/OBJECT_STORAGE_DESIGN.md §16.7).

-- The rider chat's pictures, voice messages and videos: in the private
-- bucket when there is one, sealed as the other chats' files are.
ALTER TABLE rider_media ADD COLUMN object TEXT, ADD COLUMN poster_object TEXT,
    ALTER COLUMN content DROP NOT NULL,
    ADD CONSTRAINT rider_media_kept CHECK (content IS NOT NULL OR object IS NOT NULL);

-- A file moved from the database keeps its bytes here until an
-- administrator clears them (§10): a row may hold both for a while. These
-- tables said one or the other.
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
    FOR r IN SELECT c.conrelid::regclass::text AS tbl, c.conname
        FROM pg_constraint c
        WHERE c.contype = 'c'
          AND c.conrelid::regclass::text IN ('service_record_photos', 'parcel_photos', 'checklist_refs', 'stock_photos')
          AND pg_get_constraintdef(c.oid) LIKE '%(image IS NULL) <> (object IS NULL)%'
    LOOP
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.conname);
    END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE service_record_photos ADD CONSTRAINT service_record_photos_kept CHECK (image IS NOT NULL OR object IS NOT NULL);
ALTER TABLE parcel_photos ADD CONSTRAINT parcel_photos_kept CHECK (image IS NOT NULL OR object IS NOT NULL);
ALTER TABLE checklist_refs ADD CONSTRAINT checklist_refs_kept CHECK (image IS NOT NULL OR object IS NOT NULL);
ALTER TABLE stock_photos ADD CONSTRAINT stock_photos_kept CHECK (image IS NOT NULL OR object IS NOT NULL);

-- +goose Down
UPDATE stock_photos SET image = NULL WHERE image IS NOT NULL AND object IS NOT NULL;
UPDATE checklist_refs SET image = NULL WHERE image IS NOT NULL AND object IS NOT NULL;
UPDATE parcel_photos SET image = NULL WHERE image IS NOT NULL AND object IS NOT NULL;
UPDATE service_record_photos SET image = NULL WHERE image IS NOT NULL AND object IS NOT NULL;
ALTER TABLE stock_photos DROP CONSTRAINT stock_photos_kept, ADD CHECK ((image IS NULL) <> (object IS NULL));
ALTER TABLE checklist_refs DROP CONSTRAINT checklist_refs_kept, ADD CHECK ((image IS NULL) <> (object IS NULL));
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_kept, ADD CHECK ((image IS NULL) <> (object IS NULL));
ALTER TABLE service_record_photos DROP CONSTRAINT service_record_photos_kept, ADD CHECK ((image IS NULL) <> (object IS NULL));
DELETE FROM rider_media WHERE content IS NULL;
ALTER TABLE rider_media DROP CONSTRAINT rider_media_kept, ALTER COLUMN content SET NOT NULL,
    DROP COLUMN poster_object, DROP COLUMN object;
