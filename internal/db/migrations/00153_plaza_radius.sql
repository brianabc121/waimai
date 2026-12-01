-- The plaza, the second-hand channel and the jobs read "a city and 100 km
-- around it" (docs/PLAZA_RADIUS_DESIGN.md, brian 2026-12-01, first part):
-- a city has a middle and a reach; each post has a point of its own.

-- +goose Up
-- the middle the platform set (the middle of the city's stores when NULL), and its reach (the country's when NULL)
ALTER TABLE plazas
    ADD COLUMN center_lat DOUBLE PRECISION CHECK (center_lat BETWEEN -90 AND 90),
    ADD COLUMN center_lng DOUBLE PRECISION CHECK (center_lng BETWEEN -180 AND 180),
    ADD COLUMN radius_km  INT CHECK (radius_km BETWEEN 5 AND 500),
    ADD CONSTRAINT plazas_center CHECK ((center_lat IS NULL) = (center_lng IS NULL));
ALTER TABLE plaza_countries ADD COLUMN radius_km INT NOT NULL DEFAULT 100 CHECK (radius_km BETWEEN 5 AND 500);

-- where a post is (§7): a store's own place; for a customer's, the store they
-- tagged or where they were, some hundred metres off; area is the city of
-- the address there (Makati), shown on the card
ALTER TABLE posts
    ADD COLUMN lat  DOUBLE PRECISION,
    ADD COLUMN lng  DOUBLE PRECISION,
    ADD COLUMN area TEXT NOT NULL DEFAULT '' CHECK (length(area) <= 80),
    ADD CONSTRAINT posts_point CHECK ((lat IS NULL) = (lng IS NULL));
CREATE INDEX posts_plaza_point ON posts (lat, lng) WHERE status = 'published' AND plaza = 'in';

-- the posts there are: a store's where the store is; a tagged one where the
-- tagged store is; any other where the middle of its city is
UPDATE posts p SET lat = b.lat, lng = b.lng, area = left(b.city, 80)
    FROM branches b WHERE p.author = 'brand' AND b.id = p.branch_id AND b.lat IS NOT NULL AND b.lng IS NOT NULL;
UPDATE posts p SET lat = b.lat, lng = b.lng, area = left(b.city, 80)
    FROM brands br JOIN branches b ON b.id = br.branch_id
    WHERE p.author = 'customer' AND p.lat IS NULL AND br.id = p.tag_brand_id AND b.lat IS NOT NULL AND b.lng IS NOT NULL;
UPDATE posts p SET lat = m.lat, lng = m.lng, area = left(z.name, 80)
    FROM plazas z JOIN (SELECT pc.plaza_id, avg(b.lat) lat, avg(b.lng) lng FROM branches b
            JOIN plaza_cities pc ON pc.country_code = upper(b.country_code) AND pc.province = b.province AND pc.city = b.city
            WHERE b.deleted_at IS NULL AND b.lat IS NOT NULL AND b.lng IS NOT NULL GROUP BY pc.plaza_id) m ON m.plaza_id = z.id
    WHERE p.author = 'customer' AND p.lat IS NULL AND p.plaza_id = z.id;

-- +goose Down
DROP INDEX IF EXISTS posts_plaza_point;
ALTER TABLE posts DROP CONSTRAINT IF EXISTS posts_point, DROP COLUMN IF EXISTS area, DROP COLUMN IF EXISTS lng, DROP COLUMN IF EXISTS lat;
ALTER TABLE plaza_countries DROP COLUMN IF EXISTS radius_km;
ALTER TABLE plazas DROP CONSTRAINT IF EXISTS plazas_center, DROP COLUMN IF EXISTS radius_km,
    DROP COLUMN IF EXISTS center_lng, DROP COLUMN IF EXISTS center_lat;
