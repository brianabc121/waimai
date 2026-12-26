-- +goose Up
-- 广场分类信息竞价推广 第三批下：收尾 (docs/LISTING_ADS_DESIGN.md §9.3, §9.4,
-- §10, §20.9). A report of a store's ad of a listing keeps which listing
-- it was, as its click does (tg_clicks.channel, target_kind, target_id),
-- so the platform sees what was reported; the mall's have none. Nothing
-- else is kept: 带来的咨询 (TG99) is read from the clicks and the asks
-- themselves, and a person's month of 个人推广金 from its journals.

ALTER TABLE tg_reports
    ADD COLUMN channel     TEXT NOT NULL DEFAULT 'mall' CHECK (channel IN ('mall', 'homes', 'yp', 'jobs')),
    ADD COLUMN target_kind TEXT NOT NULL DEFAULT '' CHECK (target_kind IN ('', 'house', 'yp', 'job')),
    ADD COLUMN target_id   BIGINT,
    ADD CONSTRAINT tg_reports_target CHECK ((channel = 'mall') = (target_kind = '') AND (target_kind = '') = (target_id IS NULL));

-- +goose Down
ALTER TABLE tg_reports DROP CONSTRAINT tg_reports_target;
ALTER TABLE tg_reports DROP COLUMN target_id, DROP COLUMN target_kind, DROP COLUMN channel;
