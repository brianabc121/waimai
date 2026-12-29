-- +goose Up
-- 广场分类信息竞价推广 第三批上：招聘的广告 (docs/LISTING_ADS_DESIGN.md §5.1,
-- §6.1, TG75, TG84). The stores' plans of the jobs channel were allowed by
-- 00530 already (tg_plans.channel, tg_bids.kind 'jobs', tg_plan_items and
-- tg_clicks target 'job', the floor ₱1.00); this lets a person's 推一推
-- promote a job they posted themselves (家政、育儿、家教、司机……).

ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_channel_check;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_channel_check CHECK (channel IN ('homes', 'yp', 'market', 'jobs'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_target_kind_check;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_target_kind_check CHECK (target_kind IN ('house', 'yp', 'market', 'job'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_kind_check;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_kind_check
    CHECK (kind IN ('homes_rent', 'homes_sale', 'homes_biz', 'yp', 'market', 'jobs'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_target;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_target CHECK ((channel = 'homes') = (target_kind = 'house') AND (channel = 'yp') = (target_kind = 'yp')
    AND (channel = 'market') = (target_kind = 'market') AND (channel = 'jobs') = (target_kind = 'job')
    AND (channel = 'homes') = (kind IN ('homes_rent', 'homes_sale', 'homes_biz')) AND (channel = 'yp') = (kind = 'yp')
    AND (channel = 'market') = (kind = 'market') AND (channel = 'jobs') = (kind = 'jobs'));

ALTER TABLE tgc_clicks DROP CONSTRAINT tgc_clicks_channel_check;
ALTER TABLE tgc_clicks ADD CONSTRAINT tgc_clicks_channel_check CHECK (channel IN ('homes', 'yp', 'market', 'jobs'));
ALTER TABLE tgc_clicks DROP CONSTRAINT tgc_clicks_target_kind_check;
ALTER TABLE tgc_clicks ADD CONSTRAINT tgc_clicks_target_kind_check CHECK (target_kind IN ('house', 'yp', 'market', 'job'));
ALTER TABLE tgc_clicks DROP CONSTRAINT tgc_clicks_kind_check;
ALTER TABLE tgc_clicks ADD CONSTRAINT tgc_clicks_kind_check
    CHECK (kind IN ('homes_rent', 'homes_sale', 'homes_biz', 'yp', 'market', 'jobs'));

-- +goose Down
DELETE FROM tgc_appeals WHERE click_id IN (SELECT id FROM tgc_clicks WHERE channel = 'jobs');
DELETE FROM tgc_clicks WHERE channel = 'jobs';
DELETE FROM tgc_day_spend WHERE boost_id IN (SELECT id FROM tg_boosts WHERE channel = 'jobs');
DELETE FROM tgc_shows WHERE boost_id IN (SELECT id FROM tg_boosts WHERE channel = 'jobs');
DELETE FROM tg_boosts WHERE channel = 'jobs';
ALTER TABLE tgc_clicks DROP CONSTRAINT tgc_clicks_kind_check;
ALTER TABLE tgc_clicks ADD CONSTRAINT tgc_clicks_kind_check CHECK (kind IN ('homes_rent', 'homes_sale', 'homes_biz', 'yp', 'market'));
ALTER TABLE tgc_clicks DROP CONSTRAINT tgc_clicks_target_kind_check;
ALTER TABLE tgc_clicks ADD CONSTRAINT tgc_clicks_target_kind_check CHECK (target_kind IN ('house', 'yp', 'market'));
ALTER TABLE tgc_clicks DROP CONSTRAINT tgc_clicks_channel_check;
ALTER TABLE tgc_clicks ADD CONSTRAINT tgc_clicks_channel_check CHECK (channel IN ('homes', 'yp', 'market'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_target;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_target CHECK ((channel = 'homes') = (target_kind = 'house') AND (channel = 'yp') = (target_kind = 'yp')
    AND (channel = 'homes') = (kind IN ('homes_rent', 'homes_sale', 'homes_biz')) AND (channel = 'yp') = (kind = 'yp'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_kind_check;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_kind_check CHECK (kind IN ('homes_rent', 'homes_sale', 'homes_biz', 'yp', 'market'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_target_kind_check;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_target_kind_check CHECK (target_kind IN ('house', 'yp', 'market'));
ALTER TABLE tg_boosts DROP CONSTRAINT tg_boosts_channel_check;
ALTER TABLE tg_boosts ADD CONSTRAINT tg_boosts_channel_check CHECK (channel IN ('homes', 'yp', 'market'));
