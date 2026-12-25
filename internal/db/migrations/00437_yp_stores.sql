-- +goose Up
-- 黄页第二批① (docs/YELLOW_PAGES_DESIGN.md HY41, HY44–HY49): the stores'
-- entries. Each brand of a store that opened has one of its own (auto),
-- kept from its shop: its name, address, hours, number and pictures follow
-- the shop; the store adds a line, its languages, a price note, pictures
-- and an intro, and may switch it off. A store may list up to three more of
-- the same shop under other categories (宴会外烩, 批发), and claim one
-- someone else listed of it: the two become one. Still no money (§16.7).

-- the shop's kind → the directory's category (HY45, HY59): by its business
-- type ('type:hair'), else its first mall category ('cat:drinks'), else
-- 'default'; the platform changes it in the back office
CREATE TABLE yp_store_map (
    source      TEXT PRIMARY KEY CHECK (source ~ '^(type|cat):[a-z0-9_-]{1,30}$' OR source = 'default'),
    category_id BIGINT NOT NULL REFERENCES yp_categories(id) ON DELETE CASCADE,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- a business of no other kind (a company that only hires, HY48)
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT id, 'other-business', '{"zh": "其他商家", "en": "Other businesses"}', 'open', '{business}', 200
  FROM yp_categories WHERE slug = 'business';

INSERT INTO yp_store_map (source, category_id)
  SELECT v.source, c.id FROM (VALUES
    ('type:quick', 'snacks'), ('type:full', 'chinese-restaurant'), ('type:tea', 'tea-coffee'), ('type:bakery', 'bakery'),
    ('type:mart', 'chinese-grocery'), ('type:hair', 'hair'), ('type:nails', 'nails'), ('type:skin', 'skincare'),
    ('type:massage', 'massage'), ('type:pet', 'pets'), ('type:photo', 'photo'), ('type:car', 'car-repair'),
    ('type:venue', 'sports-venue'), ('type:fitness', 'fitness'), ('type:tutor', 'tutoring'), ('type:service', 'cleaning'),
    ('type:parcel', 'forwarding'),
    ('cat:chinese', 'chinese-restaurant'), ('cat:fastfood', 'snacks'), ('cat:bento', 'snacks'), ('cat:drinks', 'tea-coffee'),
    ('cat:snacks', 'snacks'), ('cat:dessert', 'bakery'), ('cat:light', 'snacks'),
    ('default', 'other-business')
  ) v(source, slug) JOIN yp_categories c ON c.slug = v.slug;

-- a store's entry, from its shop: its logo and cover, its page in the mall
-- (在线点单), paused (暂停营业, HY37), one that only hires (看职位, HY48);
-- an entry made one with another points to it (HY41)
ALTER TABLE yp_entries
    ADD COLUMN logo         TEXT NOT NULL DEFAULT '',
    ADD COLUMN cover        TEXT NOT NULL DEFAULT '',
    ADD COLUMN store_slug   TEXT NOT NULL DEFAULT '',
    ADD COLUMN store_paused BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN store_hire   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN merged_into  BIGINT REFERENCES yp_entries(id) ON DELETE SET NULL,
    ADD CONSTRAINT yp_entries_auto_store CHECK (NOT auto OR branch_id IS NOT NULL);
CREATE UNIQUE INDEX yp_entries_auto ON yp_entries (brand_id) WHERE auto AND status <> 'deleted';
CREATE INDEX yp_entries_branch ON yp_entries (branch_id) WHERE branch_id IS NOT NULL;

-- what people did with an entry beside opening it (its post's numbers
-- count that, post_stats_daily): asked the way (nav), asked the store
-- (ask); once a person or device a day, kept 31 days (HY47)
CREATE TABLE yp_hits (
    entry_id BIGINT NOT NULL REFERENCES yp_entries(id) ON DELETE CASCADE,
    kind     TEXT NOT NULL CHECK (kind IN ('nav', 'ask')),
    who      TEXT NOT NULL,
    day      DATE NOT NULL DEFAULT current_date,
    PRIMARY KEY (entry_id, kind, who, day)
);
CREATE INDEX yp_hits_day ON yp_hits (day);

-- +goose Down
DROP TABLE yp_hits;
DROP INDEX yp_entries_branch;
DROP INDEX yp_entries_auto;
ALTER TABLE yp_entries DROP CONSTRAINT yp_entries_auto_store, DROP COLUMN merged_into, DROP COLUMN store_hire,
    DROP COLUMN store_paused, DROP COLUMN store_slug, DROP COLUMN cover, DROP COLUMN logo;
DELETE FROM yp_entries e USING yp_categories c WHERE e.category_id = c.id AND c.slug = 'other-business';
DROP TABLE yp_store_map;
DELETE FROM yp_categories WHERE slug = 'other-business';
