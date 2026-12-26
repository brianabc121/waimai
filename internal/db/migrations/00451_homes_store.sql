-- +goose Up
-- 房屋第二批①：商家发房源 (docs/HOMES_DESIGN.md §11, FY51–FY58). A store
-- lists homes in the name of one of its brands, each with the member of
-- staff who handles it (负责的经纪人); an agent opens a store that only
-- lists homes (service_modes ['homes'], like ['hire']: in no mall, sells
-- nothing, never opens). Homes not built yet (期房), shops and offices are
-- the stores' only. Still no money here (§17.7).

-- 房产中介: only homes, alone like hire
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'home', 'parcel', 'hire', 'homes']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire'])
        AND (NOT 'homes' = ANY (service_modes) OR service_modes = ARRAY['homes']));
-- the platform stopped the store listing homes until then (FY68)
ALTER TABLE branches ADD COLUMN house_off_until TIMESTAMPTZ;

-- the member of staff who handles a store's home (FY54): their name and
-- number show on it; one who leaves the store leaves it to the store
ALTER TABLE house_listings ADD COLUMN agent_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- a shop's: on the street (临街, FY17)
    ADD COLUMN frontage BOOLEAN;
COMMENT ON COLUMN house_listings.license_no IS 'the permit of the home itself: a home not built yet, its license to sell (FY58)';
CREATE UNIQUE INDEX house_listings_store_idem ON house_listings (branch_id, idem_key) WHERE idem_key <> '' AND branch_id IS NOT NULL;
CREATE INDEX house_listings_branch ON house_listings (branch_id, id DESC) WHERE branch_id IS NOT NULL;
CREATE INDEX house_listings_agent ON house_listings (agent_user_id) WHERE agent_user_id IS NOT NULL;

-- when one first opened a home's page: the store's numbers of 7 and 30 days (FY57)
ALTER TABLE house_views ADD COLUMN at TIMESTAMPTZ NOT NULL DEFAULT now();
CREATE INDEX house_views_at ON house_views (house_id, at);

-- the numbers of an agent's license (FY56): the store's (a brand's, the
-- broker's license, PRC REB in the Philippines) or a member of staff's own
-- (PRC); checked_at once the platform found it in the official list
-- (第三批), a year good
CREATE TABLE house_licenses (
    id          BIGSERIAL PRIMARY KEY,
    brand_id    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    user_id     BIGINT REFERENCES users(id) ON DELETE CASCADE,
    number      TEXT NOT NULL CHECK (char_length(number) BETWEEN 1 AND 40),
    checked_at  TIMESTAMPTZ,
    checked_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    CHECK (num_nonnulls(brand_id, user_id) = 1)
);
CREATE UNIQUE INDEX house_licenses_brand ON house_licenses (brand_id) WHERE brand_id IS NOT NULL;
CREATE UNIQUE INDEX house_licenses_user ON house_licenses (user_id) WHERE user_id IS NOT NULL;

-- what a country calls the numbers, whether they are a must, and where one
-- checks them (FY56, FY58): the store's (agent_no), its people's (staff_no),
-- a home not built yet's (presale_no)
ALTER TABLE house_countries ADD COLUMN agent_no_name TEXT NOT NULL DEFAULT '' CHECK (char_length(agent_no_name) <= 30),
    ADD COLUMN staff_no_name TEXT NOT NULL DEFAULT '' CHECK (char_length(staff_no_name) <= 30),
    ADD COLUMN agent_no_required BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN agent_check_url TEXT NOT NULL DEFAULT '' CHECK (agent_check_url = '' OR agent_check_url ~ '^https://'),
    ADD COLUMN presale_no_name TEXT NOT NULL DEFAULT '' CHECK (char_length(presale_no_name) <= 30),
    ADD COLUMN presale_no_required BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN presale_check_url TEXT NOT NULL DEFAULT '' CHECK (presale_check_url = '' OR presale_check_url ~ '^https://');
-- the Philippines (RA 9646, PD 957): a broker's PRC REB, the salesperson's
-- PRC number, the DHSUD License to Sell
INSERT INTO house_countries (country_code, rent_line, line_advance, line_deposit) VALUES ('PH', 1000000, 1, 2) ON CONFLICT (country_code) DO NOTHING;
UPDATE house_countries SET agent_no_name = 'PRC REB', staff_no_name = 'PRC', agent_no_required = true,
    agent_check_url = 'https://online.prc.gov.ph/Verification', presale_no_name = 'DHSUD LTS', presale_no_required = true,
    presale_check_url = 'https://dhsud.gov.ph/'
WHERE country_code = 'PH';

-- 发房源 (FY52): the owner and, by default, the managers. A store whose
-- owner saved its roles before it existed gives it to its managers.
UPDATE branch_role_perms SET perms = array_append(perms, 'house.write')
WHERE role = 'manager' AND NOT 'house.write' = ANY (perms);
UPDATE hq_role_perms SET perms = array_append(perms, 'house.write')
WHERE role = 'manager' AND NOT 'house.write' = ANY (perms);

-- +goose Down
UPDATE hq_role_perms SET perms = array_remove(perms, 'house.write');
UPDATE branch_role_perms SET perms = array_remove(perms, 'house.write');
ALTER TABLE house_countries DROP COLUMN presale_check_url, DROP COLUMN presale_no_required, DROP COLUMN presale_no_name,
    DROP COLUMN agent_check_url, DROP COLUMN agent_no_required, DROP COLUMN staff_no_name, DROP COLUMN agent_no_name;
DROP TABLE house_licenses;
DROP INDEX house_views_at;
ALTER TABLE house_views DROP COLUMN at;
DELETE FROM house_listings WHERE branch_id IS NOT NULL;
DROP INDEX house_listings_agent;
DROP INDEX house_listings_branch;
DROP INDEX house_listings_store_idem;
COMMENT ON COLUMN house_listings.license_no IS NULL;
ALTER TABLE house_listings DROP COLUMN frontage, DROP COLUMN agent_user_id;
ALTER TABLE branches DROP COLUMN house_off_until;
UPDATE branches SET service_modes = ARRAY['hire'] WHERE service_modes = ARRAY['homes'];
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'home', 'parcel', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));
