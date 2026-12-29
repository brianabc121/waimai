-- +goose Up
-- 竞价推广第三批下之三（docs/MALL_ADS_DESIGN.md §18.7）：总部品牌的推广计划。
-- 一个总部品牌一个计划（TG16），总部开、总部改（TG14 连锁店的总部老板）：
-- 计划不挂某一家店的品牌（brand_id 空），挂总部品牌（chain_brand_id）；
-- 广告卡是这个品牌能送到顾客的最近一家分店（TG8），点击记在那家分店。
-- branch_id 还是必填：总部品牌的计划记的是“它的店”，开计划时总部页面
-- 走的那家店（HQFeeStore），当天预算按那家店的日子算、币种按那家店的。
ALTER TABLE tg_plans ALTER COLUMN brand_id DROP NOT NULL,
    ADD COLUMN chain_brand_id BIGINT REFERENCES chain_brands(id),
    ADD CONSTRAINT tg_plans_whose CHECK (num_nonnulls(brand_id, chain_brand_id) = 1);
CREATE UNIQUE INDEX tg_plans_chain ON tg_plans (chain_brand_id) WHERE chain_brand_id IS NOT NULL;

-- +goose Down
DROP INDEX tg_plans_chain;
-- the head offices' plans go with everything of theirs: without its brand a
-- plan is nobody's, and this migration could not be run again
DELETE FROM tg_reports WHERE plan_id IN (SELECT id FROM tg_plans WHERE chain_brand_id IS NOT NULL);
DELETE FROM tg_rates WHERE plan_id IN (SELECT id FROM tg_plans WHERE chain_brand_id IS NOT NULL);
DELETE FROM tg_appeals WHERE click_id IN (SELECT c.id FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id WHERE p.chain_brand_id IS NOT NULL);
DELETE FROM tg_clicks WHERE plan_id IN (SELECT id FROM tg_plans WHERE chain_brand_id IS NOT NULL);
DELETE FROM tg_day_spend WHERE plan_id IN (SELECT id FROM tg_plans WHERE chain_brand_id IS NOT NULL);
DELETE FROM tg_shows WHERE plan_id IN (SELECT id FROM tg_plans WHERE chain_brand_id IS NOT NULL);
DELETE FROM tg_bids WHERE plan_id IN (SELECT id FROM tg_plans WHERE chain_brand_id IS NOT NULL);
DELETE FROM tg_plans WHERE chain_brand_id IS NOT NULL;
ALTER TABLE tg_plans DROP CONSTRAINT tg_plans_whose, DROP COLUMN chain_brand_id, ALTER COLUMN brand_id SET NOT NULL;
