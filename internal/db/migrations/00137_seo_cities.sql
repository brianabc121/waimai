-- +goose Up
-- Search engines, third batch (docs/SEO_DESIGN.md §8, §9, §13.2).

-- A city's address: /mall/ph/makati, /jobs/ph/makati. The city is the
-- plaza's (one thing in the plaza, the mall and the search engines, §8.1);
-- its slug is made from its English name, unique in its country, and kept
-- when the city is renamed. The platform may change it; the old one then
-- leads to the new one (301), also after cities are merged.
-- +goose StatementBegin
CREATE FUNCTION seo_slug(t TEXT) RETURNS TEXT LANGUAGE sql IMMUTABLE AS $$
    SELECT trim(both '-' FROM regexp_replace(lower(coalesce(t, '')), '[^a-z0-9]+', '-', 'g'))
$$;
-- +goose StatementEnd

CREATE TABLE plaza_slug_history (
    country_code TEXT NOT NULL,
    slug         TEXT NOT NULL,
    plaza_id     BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    changed_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (country_code, slug)
);
CREATE INDEX plaza_slug_history_plaza ON plaza_slug_history (plaza_id);

ALTER TABLE plazas ADD COLUMN slug TEXT;

-- +goose StatementBegin
CREATE FUNCTION plazas_slug() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.slug IS NULL OR NEW.slug = '' THEN
        NEW.slug := left(seo_slug(coalesce(nullif(NEW.names->>'en', ''), NEW.name)), 50);
        IF NEW.slug = '' OR NEW.slug ~ '^[0-9]+$' THEN
            NEW.slug := 'city-' || NEW.id;
        ELSIF EXISTS (SELECT 1 FROM plazas WHERE country_code = NEW.country_code AND slug = NEW.slug AND id <> NEW.id)
           OR EXISTS (SELECT 1 FROM plaza_slug_history WHERE country_code = NEW.country_code AND slug = NEW.slug AND plaza_id <> NEW.id) THEN
            NEW.slug := NEW.slug || '-' || NEW.id;
        END IF;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER plazas_slug BEFORE INSERT OR UPDATE OF slug ON plazas
    FOR EACH ROW EXECUTE FUNCTION plazas_slug();

UPDATE plazas SET slug = NULL;
ALTER TABLE plazas ALTER COLUMN slug SET NOT NULL;
ALTER TABLE plazas ADD CONSTRAINT plazas_slug_unique UNIQUE (country_code, slug);

-- +goose StatementBegin
CREATE FUNCTION plazas_slug_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO plaza_slug_history (country_code, slug, plaza_id) VALUES (OLD.country_code, OLD.slug, NEW.id)
    ON CONFLICT (country_code, slug) DO UPDATE SET plaza_id = EXCLUDED.plaza_id, changed_at = now();
    -- a slug taken back is the city's own again
    DELETE FROM plaza_slug_history WHERE country_code = NEW.country_code AND slug = NEW.slug;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER plazas_slug_history AFTER UPDATE OF slug ON plazas
    FOR EACH ROW WHEN (OLD.slug IS DISTINCT FROM NEW.slug)
    EXECUTE FUNCTION plazas_slug_history();

-- When a store's page last changed, for the sitemaps' lastmod and for
-- telling search engines (IndexNow, §9.1, §9.3): what the page shows (its
-- name, address, hours, products and prices, look), not its orders. A table
-- of its own, so that a product saved does not wait on the store's row,
-- which every order takes.
CREATE TABLE seo_page_changes (
    branch_id  BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX seo_page_changes_at ON seo_page_changes (changed_at);

-- +goose StatementBegin
CREATE FUNCTION seo_page_touch(bid BIGINT) RETURNS void LANGUAGE sql AS $$
    INSERT INTO seo_page_changes (branch_id, changed_at)
    SELECT bid, now() WHERE EXISTS (SELECT 1 FROM branches WHERE id = bid)
    ON CONFLICT (branch_id) DO UPDATE SET changed_at = now() WHERE seo_page_changes.changed_at < now()
$$;

-- the table's own branch_id, else its brand's store
CREATE FUNCTION seo_page_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'DELETE' THEN r := OLD; ELSE r := NEW; END IF;
    IF TG_ARGV[0] = 'brand' THEN
        PERFORM seo_page_touch((SELECT branch_id FROM brands WHERE id = r.brand_id));
    ELSIF TG_ARGV[0] = 'id' THEN
        PERFORM seo_page_touch(r.id);
    ELSE
        PERFORM seo_page_touch(r.branch_id);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER seo_page_branch AFTER UPDATE ON branches FOR EACH ROW
    WHEN ((OLD.slug, OLD.name, OLD.name_en, OLD.address, OLD.phone, OLD.currency, OLD.delivery_enabled, OLD.pickup_enabled,
           OLD.open_time, OLD.close_time, OLD.lat, OLD.lng, OLD.notice, OLD.intro, OLD.country_code, OLD.province, OLD.city,
           OLD.district, OLD.postal_code, OLD.menu_langs_off, OLD.opened_at, OLD.business_type, OLD.deleted_at, OLD.mall_listed,
           OLD.mall_hidden, OLD.tagline)
      IS DISTINCT FROM
          (NEW.slug, NEW.name, NEW.name_en, NEW.address, NEW.phone, NEW.currency, NEW.delivery_enabled, NEW.pickup_enabled,
           NEW.open_time, NEW.close_time, NEW.lat, NEW.lng, NEW.notice, NEW.intro, NEW.country_code, NEW.province, NEW.city,
           NEW.district, NEW.postal_code, NEW.menu_langs_off, NEW.opened_at, NEW.business_type, NEW.deleted_at, NEW.mall_listed,
           NEW.mall_hidden, NEW.tagline))
    EXECUTE FUNCTION seo_page_changed('id');
CREATE TRIGGER seo_page_items AFTER INSERT OR DELETE ON menu_items FOR EACH ROW EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_items_edit AFTER UPDATE ON menu_items FOR EACH ROW
    WHEN ((OLD.name, OLD.name_en, OLD.description, OLD.image_url, OLD.price, OLD.published, OLD.sold_out, OLD.delivery_available,
           OLD.pickup_available, OLD.sort, OLD.archived, OLD.category_id)
      IS DISTINCT FROM
          (NEW.name, NEW.name_en, NEW.description, NEW.image_url, NEW.price, NEW.published, NEW.sold_out, NEW.delivery_available,
           NEW.pickup_available, NEW.sort, NEW.archived, NEW.category_id))
    EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_categories AFTER INSERT OR UPDATE OR DELETE ON menu_categories FOR EACH ROW EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_kinds AFTER INSERT OR DELETE ON branch_categories FOR EACH ROW EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_look AFTER UPDATE ON channel_templates FOR EACH ROW
    WHEN (OLD.published IS DISTINCT FROM NEW.published) EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_brands AFTER INSERT OR UPDATE OR DELETE ON brands FOR EACH ROW EXECUTE FUNCTION seo_page_changed('branch');
CREATE TRIGGER seo_page_brand_items AFTER INSERT OR UPDATE OR DELETE ON brand_items FOR EACH ROW EXECUTE FUNCTION seo_page_changed('brand');
CREATE TRIGGER seo_page_brand_categories AFTER INSERT OR UPDATE OR DELETE ON brand_categories FOR EACH ROW EXECUTE FUNCTION seo_page_changed('brand');

-- what each store page had until now: when it opened
INSERT INTO seo_page_changes (branch_id, changed_at)
SELECT id, coalesce(opened_at, created_at) FROM branches WHERE deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- When a job's page last changed, for the sitemap and for telling Google
-- (§9.4): what it shows and whether it is open, not its views or applies.
ALTER TABLE hire_posts ADD COLUMN seo_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE hire_posts SET seo_at = greatest(updated_at, coalesce(closed_at, updated_at), coalesce(gone_at, updated_at));
CREATE INDEX hire_posts_seo_at ON hire_posts (seo_at);

-- +goose StatementBegin
CREATE FUNCTION hire_posts_seo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.seo_at := now();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER hire_posts_seo BEFORE UPDATE ON hire_posts FOR EACH ROW
    WHEN ((OLD.status, OLD.phase, OLD.expires_at, OLD.held, OLD.branch_id, OLD.brand_id, OLD.category, OLD.title, OLD.kind,
           OLD.headcount, OLD.pay_min, OLD.pay_max, OLD.pay_unit, OLD.pay_note, OLD.shifts, OLD.hours_note, OLD.days_week,
           OLD.hours_week, OLD.perks, OLD.langs, OLD.experience, OLD.permit, OLD.body, OLD.lang, OLD.photos, OLD.tr)
      IS DISTINCT FROM
          (NEW.status, NEW.phase, NEW.expires_at, NEW.held, NEW.branch_id, NEW.brand_id, NEW.category, NEW.title, NEW.kind,
           NEW.headcount, NEW.pay_min, NEW.pay_max, NEW.pay_unit, NEW.pay_note, NEW.shifts, NEW.hours_note, NEW.days_week,
           NEW.hours_week, NEW.perks, NEW.langs, NEW.experience, NEW.permit, NEW.body, NEW.lang, NEW.photos, NEW.tr))
    EXECUTE FUNCTION hire_posts_seo();

-- The platform's settings for search engines (§13.2): the thresholds, the
-- AI crawlers, the codes that prove the site is ours, the IndexNow key.
-- Defaults in the code, as community_settings.
CREATE TABLE seo_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- What was told to search engines (§9.3, §9.4): where the last run got to,
-- and the last calls, for the platform's page.
CREATE TABLE seo_notify_state (
    kind       TEXT PRIMARY KEY CHECK (kind IN ('indexnow', 'google_jobs')),
    cursor_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_at    TIMESTAMPTZ,
    last_count INT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT ''
);
CREATE TABLE seo_notify_log (
    id      BIGSERIAL PRIMARY KEY,
    kind    TEXT NOT NULL,
    url     TEXT NOT NULL,
    action  TEXT NOT NULL DEFAULT '',
    status  INT NOT NULL DEFAULT 0,
    error   TEXT NOT NULL DEFAULT '',
    at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX seo_notify_log_at ON seo_notify_log (kind, at DESC);

-- +goose Down
DROP TABLE seo_notify_log;
DROP TABLE seo_notify_state;
DROP TABLE seo_settings;
DROP TRIGGER hire_posts_seo ON hire_posts;
DROP FUNCTION hire_posts_seo();
ALTER TABLE hire_posts DROP COLUMN seo_at;
DROP TRIGGER seo_page_brand_categories ON brand_categories;
DROP TRIGGER seo_page_brand_items ON brand_items;
DROP TRIGGER seo_page_brands ON brands;
DROP TRIGGER seo_page_look ON channel_templates;
DROP TRIGGER seo_page_kinds ON branch_categories;
DROP TRIGGER seo_page_categories ON menu_categories;
DROP TRIGGER seo_page_items_edit ON menu_items;
DROP TRIGGER seo_page_items ON menu_items;
DROP TRIGGER seo_page_branch ON branches;
DROP FUNCTION seo_page_changed();
DROP FUNCTION seo_page_touch(BIGINT);
DROP TABLE seo_page_changes;
DROP TRIGGER plazas_slug_history ON plazas;
DROP FUNCTION plazas_slug_history();
DROP TRIGGER plazas_slug ON plazas;
DROP FUNCTION plazas_slug();
ALTER TABLE plazas DROP COLUMN slug;
DROP TABLE plaza_slug_history;
DROP FUNCTION seo_slug(TEXT);
