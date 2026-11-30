-- +goose Up
-- A store's old addresses (docs/SEO_DESIGN.md §5.4): when the platform
-- changes a store's slug, /mall/s/<old slug> answers 301 to the new one, so
-- search results, shared links and printed QR codes keep working. The main
-- brand follows the store's slug (branches_main_brand), so watching brands
-- catches every change.
CREATE TABLE slug_history (
    slug       TEXT PRIMARY KEY,
    brand_id   BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX slug_history_brand ON slug_history (brand_id);

-- +goose StatementBegin
CREATE FUNCTION brands_slug_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO slug_history (slug, brand_id) VALUES (OLD.slug, NEW.id)
    ON CONFLICT (slug) DO UPDATE SET brand_id = EXCLUDED.brand_id, changed_at = now();
    -- a slug taken back is the brand's own again
    DELETE FROM slug_history WHERE slug = NEW.slug;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER brands_slug_history AFTER UPDATE OF slug ON brands
    FOR EACH ROW WHEN (OLD.slug IS DISTINCT FROM NEW.slug)
    EXECUTE FUNCTION brands_slug_history();

-- +goose Down
DROP TRIGGER brands_slug_history ON brands;
DROP FUNCTION brands_slug_history();
DROP TABLE slug_history;
