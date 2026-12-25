-- 广场“房屋”第三批③下 (docs/HOMES_DESIGN.md §23.11): 预售许可“平台查过”
-- (FY58). A presale's license to sell (house_listings.license_no) the
-- platform found in the official list (DHSUD in the Philippines): the page
-- says 平台查过 · 12 月 20 日 beside the number. The number changed, it is
-- not checked any more (homes_write.go).
-- +goose Up
ALTER TABLE house_listings
    ADD COLUMN license_checked_at TIMESTAMPTZ,
    ADD COLUMN license_checked_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

COMMENT ON COLUMN house_listings.license_checked_at IS 'the platform found license_no in the official list (FY58); cleared when the number changes';

-- 执照核对's list of presales not looked at yet
CREATE INDEX house_listings_presale_todo ON house_listings (created_at DESC)
    WHERE kind = 'presale' AND license_no <> '' AND license_checked_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS house_listings_presale_todo;
ALTER TABLE house_listings DROP COLUMN IF EXISTS license_checked_by, DROP COLUMN IF EXISTS license_checked_at;
