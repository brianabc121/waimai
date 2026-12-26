-- 广场“房屋”第二批③ (docs/HOMES_DESIGN.md §23.7): 同时发到动态 (FY29) and
-- the home's card (FY18).
-- +goose Up

-- a home sent to the plaza's feed: its post carries the home's card; one a
-- home, seen while the home is out (houseOutSQL)
ALTER TABLE posts ADD COLUMN house_id BIGINT REFERENCES house_listings(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX posts_house ON posts (house_id) WHERE house_id IS NOT NULL;

-- a real estate agency's brand is in the directory as 房产中介 (HY48, §23.7)
INSERT INTO yp_store_map (source, category_id)
SELECT 'type:real_estate', id FROM yp_categories WHERE slug = 'real-estate'
ON CONFLICT (source) DO NOTHING;

-- +goose Down
DELETE FROM yp_store_map WHERE source = 'type:real_estate';
DROP INDEX posts_house;
ALTER TABLE posts DROP COLUMN house_id;
