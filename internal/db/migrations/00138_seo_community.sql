-- +goose Up
-- Search engines and what customers write (docs/SEO_DESIGN.md §8.5–§8.8,
-- fourth batch): a customer's switch for search engines, and when a
-- listing's, a post's or a person's page last changed, for the sitemaps and
-- for telling search engines.

-- "让搜索引擎显示我发的内容" (§8.5, Q11): on unless they turn it off.
ALTER TABLE community_profiles
    ADD COLUMN search_ok BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN seo_at    TIMESTAMPTZ NOT NULL DEFAULT now();
CREATE INDEX community_profiles_seo_at ON community_profiles (seo_at);

ALTER TABLE market_listings ADD COLUMN seo_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE market_listings SET seo_at = greatest(updated_at, coalesce(sold_at, updated_at));
CREATE INDEX market_listings_seo_at ON market_listings (seo_at);

ALTER TABLE posts ADD COLUMN seo_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE posts SET seo_at = greatest(publish_at, coalesce(edited_at, publish_at), coalesce(gone_at, publish_at));
CREATE INDEX posts_seo_at ON posts (seo_at);

-- +goose StatementBegin
CREATE FUNCTION seo_at_now() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.seo_at := now();
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- what a listing's page shows and whether it is listed; not its views or wants
CREATE TRIGGER market_listings_seo BEFORE UPDATE ON market_listings FOR EACH ROW
    WHEN ((OLD.status, OLD.held, OLD.phase, OLD.expires_at, OLD.plaza_id, OLD.category, OLD.title, OLD.body, OLD.lang,
           OLD.condition, OLD.price, OLD.currency, OLD.free, OLD.haggle, OLD.deliver, OLD.photos, OLD.area)
      IS DISTINCT FROM
          (NEW.status, NEW.held, NEW.phase, NEW.expires_at, NEW.plaza_id, NEW.category, NEW.title, NEW.body, NEW.lang,
           NEW.condition, NEW.price, NEW.currency, NEW.free, NEW.haggle, NEW.deliver, NEW.photos, NEW.area))
    EXECUTE FUNCTION seo_at_now();

-- what a post's page shows and whether it is listed; not its likes or comments
CREATE TRIGGER posts_seo BEFORE UPDATE ON posts FOR EACH ROW
    WHEN ((OLD.status, OLD.held, OLD.body, OLD.lang, OLD.media, OLD.cards, OLD.edited_at, OLD.plaza_id, OLD.plaza, OLD.topic, OLD.tag_brand_id)
      IS DISTINCT FROM
          (NEW.status, NEW.held, NEW.body, NEW.lang, NEW.media, NEW.cards, NEW.edited_at, NEW.plaza_id, NEW.plaza, NEW.topic, NEW.tag_brand_id))
    EXECUTE FUNCTION seo_at_now();

-- A person's switch, who may see their page, or the community taken from
-- them: their page, posts and listings are told again (§8.5 point 3).
-- +goose StatementBegin
CREATE FUNCTION community_profiles_seo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.seo_at := now();
    UPDATE posts SET seo_at = now() WHERE customer_id = NEW.customer_id AND status = 'published';
    UPDATE market_listings SET seo_at = now() WHERE customer_id = NEW.customer_id AND status = 'published';
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER community_profiles_seo BEFORE UPDATE ON community_profiles FOR EACH ROW
    WHEN ((OLD.search_ok, OLD.visibility, OLD.off_at IS NULL, OLD.handle) IS DISTINCT FROM (NEW.search_ok, NEW.visibility, NEW.off_at IS NULL, NEW.handle))
    EXECUTE FUNCTION community_profiles_seo();

-- +goose Down
DROP TRIGGER community_profiles_seo ON community_profiles;
DROP FUNCTION community_profiles_seo();
DROP TRIGGER posts_seo ON posts;
DROP TRIGGER market_listings_seo ON market_listings;
DROP FUNCTION seo_at_now();
DROP INDEX posts_seo_at;
ALTER TABLE posts DROP COLUMN seo_at;
DROP INDEX market_listings_seo_at;
ALTER TABLE market_listings DROP COLUMN seo_at;
DROP INDEX community_profiles_seo_at;
ALTER TABLE community_profiles DROP COLUMN seo_at, DROP COLUMN search_ok;
