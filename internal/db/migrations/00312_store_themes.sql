-- +goose Up
-- The store page's templates (docs/STORE_THEME_DESIGN.md §11, first batch).
--
-- The store's picture and cover belong to the store, not to a template, so
-- that changing templates never loses them (Q5): they move to the branch, as
-- a brand has its own already. Project not launched: nothing is carried over.
ALTER TABLE branches ADD COLUMN logo_url TEXT NOT NULL DEFAULT '',
                     ADD COLUMN cover_url TEXT NOT NULL DEFAULT '';

-- Which template a store shows on each way in (delivery, the table's QR menu,
-- the table tablet) and how the owner set it up: one row a store and channel,
-- and one a brand of the store that is set apart from the store (brand_id 0
-- is the store itself; a brand with no row of its own shows the store's, Q6).
-- A look is {theme, version, preset, settings, sections}: version "" follows
-- the version the platform lists. The draft is what the owner edits; guests
-- see published until it is published. No published look yet: a brand
-- shows the store's, a store the default (classic).
CREATE TABLE store_themes (
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id     BIGINT NOT NULL DEFAULT 0,
    channel      TEXT NOT NULL CHECK (channel IN ('delivery', 'qr', 'ipad')),
    published    JSONB,
    draft        JSONB,
    published_at TIMESTAMPTZ,
    published_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, brand_id, channel)
);

DROP TRIGGER seo_page_look ON channel_templates;
DROP TABLE channel_templates;

-- the store's page for search engines shows its picture and its look
CREATE TRIGGER seo_page_pictures AFTER UPDATE ON branches FOR EACH ROW
    WHEN ((OLD.logo_url, OLD.cover_url) IS DISTINCT FROM (NEW.logo_url, NEW.cover_url))
    EXECUTE FUNCTION seo_page_changed('id');
CREATE TRIGGER seo_page_look AFTER UPDATE ON store_themes FOR EACH ROW
    WHEN (OLD.published IS DISTINCT FROM NEW.published) EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_look_new AFTER INSERT ON store_themes FOR EACH ROW
    WHEN (NEW.published IS NOT NULL) EXECUTE FUNCTION seo_page_changed('branch');

-- +goose Down
DROP TRIGGER seo_page_look_new ON store_themes;
DROP TRIGGER seo_page_look ON store_themes;
DROP TRIGGER seo_page_pictures ON branches;
DROP TABLE store_themes;
CREATE TABLE channel_templates (
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    channel      TEXT NOT NULL CHECK (channel IN ('delivery','qr','ipad')),
    published    JSONB NOT NULL,
    draft        JSONB,
    published_at TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, channel)
);
CREATE TRIGGER seo_page_look AFTER UPDATE ON channel_templates FOR EACH ROW
    WHEN (OLD.published IS DISTINCT FROM NEW.published) EXECUTE FUNCTION seo_page_changed('branch');
ALTER TABLE branches DROP COLUMN cover_url, DROP COLUMN logo_url;
