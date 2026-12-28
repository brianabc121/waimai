-- +goose Up
-- 代码审查 R13 第 8 批（docs/reviews/R13-bea0966.md 第 7.8 节）：广场、推荐、关注、动态、群
-- 读者“清空推荐记录”那一刻，当天已经记下的次数：推荐只看这之后的
ALTER TABLE post_seen ADD COLUMN forgot INT NOT NULL DEFAULT 0;
-- 这个兴趣的分是什么时候从没有变成有的（“新长出来的”按它算，不按建行的时间）
ALTER TABLE customer_interests ADD COLUMN grew_at TIMESTAMPTZ;
-- 连着划过去的是哪几条；最近一次因为连着划过去扣了多少、什么时候扣的、是哪几条：
-- 其中一条随后又被点开，这次扣的还回去
ALTER TABLE customer_interests ADD COLUMN skip_posts BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN skip_cut_posts BIGINT[] NOT NULL DEFAULT '{}', ADD COLUMN skip_cut_at TIMESTAMPTZ,
    ADD COLUMN skip_cut_long REAL NOT NULL DEFAULT 0, ADD COLUMN skip_cut_recent REAL NOT NULL DEFAULT 0;
-- 永久停用房屋随号码保留时，当时停用的是哪条规则（新账号照它写记录，可以申诉）
ALTER TABLE phone_stops ADD COLUMN house_rule INT NOT NULL DEFAULT 0;
-- 亲近度从什么时候开始记：取消一个更早的赞、收藏、关注时不扣它
ALTER TABLE customer_affinity ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now();
-- 店里看过粉丝列表的时间按品牌记：看了一个品牌的，另一个品牌的新粉丝还是新的
ALTER TABLE brands ADD COLUMN fans_seen_at TIMESTAMPTZ;
UPDATE brands br SET fans_seen_at = b.fans_seen_at FROM branches b WHERE b.id = br.branch_id AND b.fans_seen_at IS NOT NULL;
ALTER TABLE branches DROP COLUMN fans_seen_at;
-- 模型读这条动态时说的原话：平台把手动改过的一样交还时照它重算，不丢掉
ALTER TABLE posts ADD COLUMN tag_said JSONB;
-- 平台撤销过的“没来”留着记录，发起人之后可以补记到场（原来这样补记会报错）
ALTER TABLE meetup_people DROP CONSTRAINT meetup_people_check;
ALTER TABLE meetup_people ADD CONSTRAINT meetup_people_check CHECK (noshow_at IS NULL OR arrived_at IS NULL OR noshow_state = 'lifted');

-- +goose Down
UPDATE meetup_people SET noshow_at = NULL WHERE noshow_at IS NOT NULL AND arrived_at IS NOT NULL;
ALTER TABLE meetup_people DROP CONSTRAINT meetup_people_check;
ALTER TABLE meetup_people ADD CONSTRAINT meetup_people_check CHECK (noshow_at IS NULL OR arrived_at IS NULL);
ALTER TABLE posts DROP COLUMN tag_said;
ALTER TABLE branches ADD COLUMN fans_seen_at TIMESTAMPTZ;
UPDATE branches b SET fans_seen_at = x.at FROM (SELECT branch_id, max(fans_seen_at) AS at FROM brands GROUP BY 1) x WHERE x.branch_id = b.id;
ALTER TABLE brands DROP COLUMN fans_seen_at;
ALTER TABLE customer_affinity DROP COLUMN created_at;
ALTER TABLE phone_stops DROP COLUMN house_rule;
ALTER TABLE customer_interests DROP COLUMN skip_cut_recent, DROP COLUMN skip_cut_long, DROP COLUMN skip_cut_at,
    DROP COLUMN skip_cut_posts, DROP COLUMN skip_posts;
ALTER TABLE customer_interests DROP COLUMN grew_at;
ALTER TABLE post_seen DROP COLUMN forgot;
