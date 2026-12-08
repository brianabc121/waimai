-- +goose Up
-- Daily checklists, the third batch (docs/CHECKLIST_DESIGN.md §9.3–9.5, §10,
-- §16): items done by scanning a code stuck where they are done; marks sent
-- later from a phone that had no signal; what looks wrong about a mark
-- (marks.flags, already there) and about a photo; how far from the store is
-- "not in the store"; the platform's own templates.

-- the code printed and stuck where the item is done (§5.4): made when the
-- item is saved, kept while it is
ALTER TABLE checklist_items ADD COLUMN scan_code TEXT CHECK (scan_code ~ '^[A-Z0-9]{8}$');
CREATE UNIQUE INDEX checklist_items_scan ON checklist_items (scan_code) WHERE scan_code IS NOT NULL;

-- done on a phone without signal and sent when it came back, with the
-- phone's time (§7.7)
ALTER TABLE checklist_marks ADD COLUMN offline BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX checklist_marks_flagged ON checklist_marks (run_id) WHERE flags <> '{}';
-- an item's earlier answers and photos (the same number again, the same photo)
CREATE INDEX checklist_marks_item_done ON checklist_marks (item_id, done_at) WHERE status = 'done';

-- a photo's perceptual hash (64 bits, worked out on the phone before the
-- watermark), when the phone says the picture was shot, and what looks wrong
-- about it: not_live (shot well before it was sent), same_photo
ALTER TABLE checklist_photos
    ADD COLUMN phash   BIGINT,
    ADD COLUMN shot_at TIMESTAMPTZ,
    ADD COLUMN flags   TEXT[] NOT NULL DEFAULT '{}';

-- farther than this from the store is "not in the store" (§10)
ALTER TABLE checklist_settings ADD COLUMN away_m INT NOT NULL DEFAULT 300 CHECK (away_m BETWEEN 50 AND 5000);

-- the platform's templates (§16): one written in the back office, or one of
-- the built-in ones changed or turned off (same key). Written in Chinese;
-- the platform's translation job does the other languages.
CREATE TABLE checklist_platform_templates (
    id         BIGSERIAL PRIMARY KEY,
    key        TEXT NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9_]{1,40}$'),
    kind       TEXT NOT NULL CHECK (kind IN ('food', 'drink', 'retail', 'beauty', 'parcel', 'rider')),
    status     TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('on', 'off')),
    sort       INT NOT NULL DEFAULT 0,
    body       JSONB NOT NULL,
    updated_by BIGINT REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DELETE FROM content_translations WHERE branch_id IS NULL AND entity = 'ck_template';
DROP TABLE checklist_platform_templates;
ALTER TABLE checklist_settings DROP COLUMN away_m;
ALTER TABLE checklist_photos DROP COLUMN flags, DROP COLUMN shot_at, DROP COLUMN phash;
DROP INDEX checklist_marks_item_done;
DROP INDEX checklist_marks_flagged;
ALTER TABLE checklist_marks DROP COLUMN offline;
DROP INDEX checklist_items_scan;
ALTER TABLE checklist_items DROP COLUMN scan_code;
