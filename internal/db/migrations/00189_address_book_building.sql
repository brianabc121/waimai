-- +goose Up
-- A building of a compound is part of the address (docs/ADDRESS_UNIT_DESIGN.md
-- section 20): one house number of a compound can stand for buildings hundreds
-- of metres apart, so the address book keeps one entry a building, each with
-- its own pin, and the compound itself (no building) as one more.
ALTER TABLE address_book
    -- the building as it is written in the line ("5棟", "Tower D"); '' for none
    ADD COLUMN building     TEXT NOT NULL DEFAULT '',
    -- the building as its number or letter alone ("5棟", "五栋", "Building 5" are
    -- all "5"), which tells two buildings apart (app.buildingKey)
    ADD COLUMN building_key TEXT NOT NULL DEFAULT '',
    -- compound: the pin is the compound's, used for the building before anybody
    -- knew where the building is (Q5). The first rider who hands an order over
    -- there puts it where the building is.
    ADD COLUMN pin_from     TEXT NOT NULL DEFAULT '' CHECK (pin_from IN ('', 'compound')),
    ADD CONSTRAINT address_book_building CHECK ((building = '') = (building_key = ''));
-- the compound: the line without its building ("高雄市左营區雨杉路111號"), what
-- the entries of one compound share and what a search matches
ALTER TABLE address_book ADD COLUMN base_key TEXT GENERATED ALWAYS AS (addr_key(replace(line, building, ''))) STORED;

DROP INDEX address_book_uniq;
CREATE UNIQUE INDEX address_book_uniq ON address_book (country_code, province, city, base_key, building_key);
CREATE INDEX address_book_base_trgm ON address_book USING gin (base_key gin_trgm_ops);

-- +goose Down
DROP INDEX address_book_base_trgm;
DROP INDEX address_book_uniq;
ALTER TABLE address_book DROP COLUMN base_key;
ALTER TABLE address_book DROP CONSTRAINT address_book_building, DROP COLUMN pin_from, DROP COLUMN building_key, DROP COLUMN building;
CREATE UNIQUE INDEX address_book_uniq ON address_book (country_code, province, city, line_key);
