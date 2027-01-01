-- +goose Up
-- 商家端普通版和进阶功能第一批上（docs/MERCHANT_FEATURES_DESIGN.md 第 14 节、GJ21）：
-- 每家店开了哪些进阶功能只存在 branch_features 一个地方。

-- features_basic: the store began as the basic back office (普通版, GJ1):
-- a feature it never switched is off. A store made before (and the demo
-- stores, the tests' stores) has what it had: a feature it never switched
-- is on, but for the few whose old switch was off by default.
ALTER TABLE branches ADD COLUMN features_basic boolean NOT NULL DEFAULT false;

CREATE TABLE branch_features (
    branch_id bigint NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    feature text NOT NULL CHECK (feature ~ '^[a-z_]{2,20}$'),
    enabled boolean NOT NULL,
    -- the head office set it for its stores (GJ16): the store cannot switch it
    locked boolean NOT NULL DEFAULT false,
    changed_by bigint REFERENCES users(id) ON DELETE SET NULL,
    changed_at timestamptz NOT NULL DEFAULT now(),
    -- owner: 店主; hq: 总部; platform: 平台; combo: 常用组合; system: moved
    -- from an old switch
    source text NOT NULL DEFAULT 'owner' CHECK (source IN ('owner', 'hq', 'platform', 'combo', 'system')),
    PRIMARY KEY (branch_id, feature)
);
-- the stores that have a feature on, for the jobs that go over them (GJ19)
CREATE INDEX branch_features_on ON branch_features (feature, branch_id) WHERE enabled;

-- each switch (GJ17): who, when, on or off, from where
CREATE TABLE branch_feature_log (
    id bigserial PRIMARY KEY,
    branch_id bigint NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    feature text NOT NULL,
    enabled boolean NOT NULL,
    actor_id bigint REFERENCES users(id) ON DELETE SET NULL,
    source text NOT NULL CHECK (source IN ('owner', 'hq', 'platform', 'combo', 'system')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX branch_feature_log_branch ON branch_feature_log (branch_id, id DESC);

-- feature_on: whether the store has the feature. A store that never switched
-- it has it when it did not begin basic, but for the features whose old
-- switch was off by default (库存, 班次, 预约单, 见面点). One SELECT of
-- subqueries, so that the planner inlines it.
-- +goose StatementBegin
CREATE FUNCTION feature_on(bid bigint, key text) RETURNS boolean LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT COALESCE(
        (SELECT f.enabled FROM branch_features f WHERE f.branch_id = bid AND f.feature = key),
        (SELECT NOT b.features_basic AND key NOT IN ('stock', 'work_shifts', 'scheduled', 'meet_spot')
            FROM branches b WHERE b.id = bid),
        false)
$$;
-- +goose StatementEnd

-- the old switches move in (GJ21); 班次 (work_shifts_on) moves with the
-- features that touch money, in the second batch
INSERT INTO branch_features (branch_id, feature, enabled, source, changed_at)
SELECT id, 'handoff_check', handoff_check, 'system', now() FROM branches
UNION ALL SELECT id, 'scheduled', scheduling_enabled, 'system', now() FROM branches
UNION ALL SELECT id, 'baskets', baskets_enabled, 'system', now() FROM branches
UNION ALL SELECT id, 'meet_spot', meet_spot, 'system', now() FROM branches
UNION ALL SELECT branch_id, 'stock', enabled, 'system', now() FROM inventory_settings;

-- the store's page for search engines is made again when what it says
-- changes: 预约单 was one of its facts
DROP TRIGGER seo_page_facts ON branches;
CREATE TRIGGER seo_page_facts AFTER UPDATE ON branches FOR EACH ROW
    WHEN (OLD.staff_langs IS DISTINCT FROM NEW.staff_langs OR OLD.features IS DISTINCT FROM NEW.features
          OR OLD.pay_settings IS DISTINCT FROM NEW.pay_settings OR OLD.min_order_amount IS DISTINCT FROM NEW.min_order_amount
          OR OLD.chat_enabled IS DISTINCT FROM NEW.chat_enabled
          OR (OLD.queue_settings -> 'restaurant') IS DISTINCT FROM (NEW.queue_settings -> 'restaurant'))
    EXECUTE FUNCTION seo_page_changed('id');
CREATE TRIGGER seo_page_features AFTER INSERT OR UPDATE OR DELETE ON branch_features FOR EACH ROW
    EXECUTE FUNCTION seo_page_changed('branch_id');

ALTER TABLE branches DROP COLUMN handoff_check;
ALTER TABLE branches DROP COLUMN scheduling_enabled;
ALTER TABLE branches DROP COLUMN baskets_enabled;
ALTER TABLE branches DROP COLUMN meet_spot;
ALTER TABLE inventory_settings DROP COLUMN enabled;

-- +goose Down
ALTER TABLE inventory_settings ADD COLUMN enabled boolean NOT NULL DEFAULT false;
ALTER TABLE branches ADD COLUMN meet_spot boolean NOT NULL DEFAULT false;
ALTER TABLE branches ADD COLUMN baskets_enabled boolean NOT NULL DEFAULT true;
ALTER TABLE branches ADD COLUMN scheduling_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE branches ADD COLUMN handoff_check boolean NOT NULL DEFAULT true;
UPDATE inventory_settings s SET enabled = feature_on(s.branch_id, 'stock');
UPDATE branches b SET meet_spot = feature_on(b.id, 'meet_spot'), baskets_enabled = feature_on(b.id, 'baskets'),
    scheduling_enabled = feature_on(b.id, 'scheduled'), handoff_check = feature_on(b.id, 'handoff_check');
CREATE INDEX branches_meet_spot ON branches (lat, lng) WHERE meet_spot AND deleted_at IS NULL;
DROP TRIGGER seo_page_features ON branch_features;
DROP TRIGGER seo_page_facts ON branches;
CREATE TRIGGER seo_page_facts AFTER UPDATE ON branches FOR EACH ROW
    WHEN (OLD.staff_langs IS DISTINCT FROM NEW.staff_langs OR OLD.features IS DISTINCT FROM NEW.features
          OR OLD.pay_settings IS DISTINCT FROM NEW.pay_settings OR OLD.min_order_amount IS DISTINCT FROM NEW.min_order_amount
          OR OLD.scheduling_enabled IS DISTINCT FROM NEW.scheduling_enabled OR OLD.chat_enabled IS DISTINCT FROM NEW.chat_enabled
          OR (OLD.queue_settings -> 'restaurant') IS DISTINCT FROM (NEW.queue_settings -> 'restaurant'))
    EXECUTE FUNCTION seo_page_changed('id');
DROP FUNCTION feature_on(bigint, text);
DROP TABLE branch_feature_log;
DROP TABLE branch_features;
ALTER TABLE branches DROP COLUMN features_basic;
