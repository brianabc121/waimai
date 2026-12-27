-- +goose Up
-- 广场推荐第二批下②（docs/PLAZA_RECO_DESIGN.md 第 11、12.1 节）：平台的“总览”
-- 和每个城市的体检表，商家每条动态按来源的数字。

-- 一个人哪一天在哪里看到这条动态的（第一次看到时记下，之后不改）：
-- via 是广场里的哪一处（“推荐”里按它是怎么来的分，“附近”，“热门”，详情页下面的
-- “更多推荐”），city 是他当时在看哪个城市的广场（0：没有）。
ALTER TABLE post_seen ADD COLUMN via TEXT NOT NULL DEFAULT ''
    CHECK (via IN ('', 'rec:city', 'rec:follow', 'rec:hot', 'rec:country', 'rec:world', 'rec:trial', 'near', 'hot', 'more'));
ALTER TABLE post_seen ADD COLUMN city BIGINT NOT NULL DEFAULT 0;
-- 总览按天数“推荐”里的记录
CREATE INDEX post_seen_rec ON post_seen (day) WHERE via LIKE 'rec:%';

-- 一条动态每天从每个来源被多少人看过、点开、进店（商家按来源看）：
-- 推荐、附近、关注、热门、店铺页、其他（个人主页、直接打开的链接、群、更多推荐）。
CREATE TABLE post_src_daily (
    post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    day     DATE NOT NULL,
    src     TEXT NOT NULL CHECK (src IN ('rec', 'near', 'follow', 'hot', 'store', 'other')),
    views   INT NOT NULL DEFAULT 0,
    opens   INT NOT NULL DEFAULT 0,
    enters  INT NOT NULL DEFAULT 0,
    PRIMARY KEY (post_id, day, src)
);

-- 顾客是从哪个来源碰到这条动态的，带来的订单算在哪个来源上（只记来源，订单本身不动）。
ALTER TABLE post_touches ADD COLUMN src TEXT NOT NULL DEFAULT '' CHECK (src IN ('', 'rec', 'near', 'follow', 'hot', 'store', 'other'));
ALTER TABLE post_orders ADD COLUMN src TEXT NOT NULL DEFAULT '' CHECK (src IN ('', 'rec', 'near', 'follow', 'hot', 'store', 'other'));

-- 新动态的保底曝光（RC28）结束时有多少人看到过：满了目标人数那一刻，或者发出满 24 小时那一刻。
-- NULL：还在试水，或者这条动态没有保底。
ALTER TABLE posts ADD COLUMN trial_seen INT;
CREATE INDEX posts_trial_open ON posts (publish_at) WHERE trial_seen IS NULL AND status = 'published' AND plaza = 'in';

-- 总览算一次存下来（一个国家一天一份，'' 是全平台）；页面读存下来的，过一个小时再打开才重算。
CREATE TABLE reco_boards (
    country TEXT NOT NULL,
    day     DATE NOT NULL,
    data    JSONB NOT NULL,
    at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (country, day)
);

-- 商家的每天汇总（RC74）哪一天说过了。
ALTER TABLE post_digest_days ADD COLUMN stores INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE post_digest_days DROP COLUMN stores;
DROP TABLE reco_boards;
DROP INDEX posts_trial_open;
ALTER TABLE posts DROP COLUMN trial_seen;
ALTER TABLE post_orders DROP COLUMN src;
ALTER TABLE post_touches DROP COLUMN src;
DROP TABLE post_src_daily;
DROP INDEX post_seen_rec;
ALTER TABLE post_seen DROP COLUMN city;
ALTER TABLE post_seen DROP COLUMN via;
