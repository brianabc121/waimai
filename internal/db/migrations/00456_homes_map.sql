-- 广场“房屋”第三批① (docs/HOMES_DESIGN.md §23.8): 地图找房 (FY8)、楼盘页 (FY75)、
-- 楼盘合并 (FY76)、同楼盘在租 (FY77)、离常去的地方多远 (FY78).
-- +goose Up

-- a building (a condominium, an office tower) homes are in: a public place,
-- its page /homes/b/<code>. Made from the names listers give (the delivery
-- addresses of address_book are customers' own and never shown); the
-- platform renames and merges them. keys: every name it went by, as
-- normText has it, so a home listed again under an old name finds it; one
-- merged points at the building it is now.
CREATE TABLE house_buildings (
    id           BIGSERIAL PRIMARY KEY,
    code         TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{8}$'),
    country_code TEXT NOT NULL,
    plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    name         TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    -- another name it is known by (中文 / English), the platform's
    alias        TEXT NOT NULL DEFAULT '' CHECK (char_length(alias) <= 80),
    keys         TEXT[] NOT NULL,
    area         TEXT NOT NULL DEFAULT '' CHECK (char_length(area) <= 80),
    lat          DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng          DOUBLE PRECISION NOT NULL CHECK (lng BETWEEN -180 AND 180),
    merged_into  BIGINT REFERENCES house_buildings(id) ON DELETE SET NULL,
    merged_at    TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (merged_into IS NULL OR merged_into <> id)
);
CREATE INDEX house_buildings_keys ON house_buildings USING gin (keys);
CREATE INDEX house_buildings_where ON house_buildings (country_code, lat, lng) WHERE merged_into IS NULL;

ALTER TABLE house_listings ADD COLUMN building_id BIGINT REFERENCES house_buildings(id) ON DELETE SET NULL;
CREATE INDEX house_listings_building ON house_listings (building_id) WHERE building_id IS NOT NULL;

-- a customer's places they often go (公司、学校), two at most (FY78): the
-- straight line from a home to each; their own, never shown to anyone
CREATE TABLE house_places (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    slot        INT NOT NULL CHECK (slot IN (1, 2)),
    label       TEXT NOT NULL CHECK (label IN ('work', 'school', 'other')),
    name        TEXT NOT NULL DEFAULT '' CHECK (char_length(name) <= 20),
    lat         DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng         DOUBLE PRECISION NOT NULL CHECK (lng BETWEEN -180 AND 180),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, slot)
);

-- +goose Down
DROP TABLE house_places;
DROP INDEX house_listings_building;
ALTER TABLE house_listings DROP COLUMN building_id;
DROP TABLE house_buildings;
