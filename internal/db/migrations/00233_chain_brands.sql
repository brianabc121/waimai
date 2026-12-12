-- +goose Up
-- Brands up to the head office (docs/CHAIN_DESIGN.md §8.1, §9.1, §24.11).
-- A chain brand (一品湘) belongs to the merchant: its name, code (the staff
-- order numbers YPX000112), colour, pictures and members. A store that
-- "opens" the brand has an outlet of it, which is still a row of brands
-- (一品湘（BGC 店）): its own page, hours, pause, platforms, reviews, and
-- everything orders, members, coupons and chats already hang on. The outlet
-- carries its brand's code, colour and pictures; the head office changes them
-- for every outlet at once.
CREATE TABLE chain_brands (
    id              BIGSERIAL PRIMARY KEY,
    merchant_id     BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    name_en         TEXT NOT NULL DEFAULT '',
    -- unique over the platform, with every store's and brand's own code
    code            TEXT NOT NULL,
    -- the brand's page, /mall/b/<slug>
    slug            TEXT NOT NULL,
    color           TEXT NOT NULL DEFAULT '#a02c20',
    logo_url        TEXT NOT NULL DEFAULT '',
    cover_url       TEXT NOT NULL DEFAULT '',
    intro           TEXT NOT NULL DEFAULT '',
    -- the outlet the brand's members are kept under (its first): one member
    -- list and one run of numbers for every outlet (§9.1)
    member_brand_id BIGINT REFERENCES brands(id),
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
    sort            INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chain_brands_code UNIQUE (code),
    CONSTRAINT chain_brands_slug UNIQUE (slug)
);
CREATE INDEX chain_brands_merchant ON chain_brands (merchant_id, sort, id);

ALTER TABLE brands ADD COLUMN chain_brand_id BIGINT REFERENCES chain_brands(id);
-- one outlet of a brand per store
CREATE UNIQUE INDEX brands_chain_outlet ON brands (branch_id, chain_brand_id) WHERE chain_brand_id IS NOT NULL;
CREATE INDEX brands_chain ON brands (chain_brand_id) WHERE chain_brand_id IS NOT NULL;
-- outlets share their brand's code
DROP INDEX brands_code;
CREATE UNIQUE INDEX brands_code ON brands (code) WHERE code <> '' AND chain_brand_id IS NULL;

-- A code is one shop's or one chain brand's: an outlet carries its brand's
-- code, any other brand a code no chain brand has.
-- +goose StatementBegin
CREATE FUNCTION brands_chain_code() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.chain_brand_id IS NOT NULL THEN
        IF NEW.code IS DISTINCT FROM (SELECT code FROM chain_brands WHERE id = NEW.chain_brand_id) THEN
            RAISE EXCEPTION 'an outlet carries its brand''s code' USING ERRCODE = 'check_violation',
                CONSTRAINT = 'brands_outlet_code';
        END IF;
    ELSIF NEW.code <> '' AND EXISTS (SELECT 1 FROM chain_brands WHERE code = NEW.code) THEN
        RAISE EXCEPTION 'brand code taken' USING ERRCODE = 'unique_violation', CONSTRAINT = 'brands_code';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER brands_chain_code BEFORE INSERT OR UPDATE OF code, chain_brand_id ON brands
    FOR EACH ROW EXECUTE FUNCTION brands_chain_code();

-- A store of the merchant's own may keep the code as its store code: the
-- store whose brand became the chain brand does (its main brand, now an
-- outlet, numbers with the brand's code).
-- +goose StatementBegin
CREATE FUNCTION chain_brands_code() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM brands WHERE code = NEW.code AND chain_brand_id IS DISTINCT FROM NEW.id)
        OR EXISTS (SELECT 1 FROM branches WHERE store_code = NEW.code AND merchant_id <> NEW.merchant_id) THEN
        RAISE EXCEPTION 'brand code taken' USING ERRCODE = 'unique_violation', CONSTRAINT = 'brands_code';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER chain_brands_code BEFORE INSERT OR UPDATE OF code ON chain_brands
    FOR EACH ROW EXECUTE FUNCTION chain_brands_code();

-- The main brand follows the store's name and code, unless it is an outlet:
-- then they are the brand's (the outlet's name is the head office's).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION branches_main_brand() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO brands (branch_id, name, name_en, code, store_no, slug, dine_in, delivery, is_main)
        VALUES (NEW.id, NEW.name, NEW.name_en, NEW.store_code, NEW.store_no, NEW.slug, true, true, true);
    ELSIF (NEW.name, NEW.name_en, NEW.store_code, NEW.store_no, NEW.slug)
        IS DISTINCT FROM (OLD.name, OLD.name_en, OLD.store_code, OLD.store_no, OLD.slug) THEN
        UPDATE brands SET name = CASE WHEN chain_brand_id IS NULL THEN NEW.name ELSE name END,
            name_en = CASE WHEN chain_brand_id IS NULL THEN NEW.name_en ELSE name_en END,
            code = CASE WHEN chain_brand_id IS NULL THEN NEW.store_code ELSE code END,
            store_no = NEW.store_no, slug = NEW.slug
        WHERE branch_id = NEW.id AND is_main;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- The numbers a member had before joining a chain brand's list (§24.11): the
-- staff orders numbered with them still end with one of the member's numbers (LS5).
ALTER TABLE store_members ADD COLUMN former_nos INT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE store_members DROP COLUMN former_nos;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION branches_main_brand() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO brands (branch_id, name, name_en, code, store_no, slug, dine_in, delivery, is_main)
        VALUES (NEW.id, NEW.name, NEW.name_en, NEW.store_code, NEW.store_no, NEW.slug, true, true, true);
    ELSIF (NEW.name, NEW.name_en, NEW.store_code, NEW.store_no, NEW.slug)
        IS DISTINCT FROM (OLD.name, OLD.name_en, OLD.store_code, OLD.store_no, OLD.slug) THEN
        UPDATE brands SET name = NEW.name, name_en = NEW.name_en, code = NEW.store_code,
            store_no = NEW.store_no, slug = NEW.slug
        WHERE branch_id = NEW.id AND is_main;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP TRIGGER chain_brands_code ON chain_brands;
DROP FUNCTION chain_brands_code();
DROP TRIGGER brands_chain_code ON brands;
DROP FUNCTION brands_chain_code();
DROP INDEX brands_code;
-- an outlet goes back to a brand of its own store: the main brand to the
-- store's code, any other to no code
UPDATE brands br SET code = b.store_code FROM branches b WHERE b.id = br.branch_id AND br.chain_brand_id IS NOT NULL AND br.is_main;
UPDATE brands SET code = '' WHERE chain_brand_id IS NOT NULL AND NOT is_main;
CREATE UNIQUE INDEX brands_code ON brands (code) WHERE code <> '';
DROP INDEX brands_chain;
DROP INDEX brands_chain_outlet;
ALTER TABLE brands DROP COLUMN chain_brand_id;
DROP TABLE chain_brands;
