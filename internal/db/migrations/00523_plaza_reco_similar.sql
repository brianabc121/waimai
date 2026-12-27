-- +goose Up
-- 广场推荐第三批中（docs/PLAZA_RECO_DESIGN.md 第 8.4、9.1 节，RC79–RC81）：
-- “喜欢这条的人还喜欢”和相关追推。不动金额，不动余额。

-- 哪两条动态像（RC81）：同时喜欢两条的人数 ÷ √（喜欢这条的人数 × 喜欢那条的人数），
-- 每小时算一次（后台任务 post_similar），每条留最像的 20 条。
-- sim：像的程度，0–1；common：同时喜欢两条的人数（按人头数，不打折）。
CREATE TABLE post_similar (
    post_id  BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    other_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    sim      REAL NOT NULL CHECK (sim > 0 AND sim <= 1),
    common   INT NOT NULL CHECK (common > 0),
    PRIMARY KEY (post_id, other_id),
    CHECK (post_id <> other_id)
);
CREATE INDEX post_similar_other ON post_similar (other_id);

-- 算到哪了：这个时刻以后有新互动的动态下一次重算；空着是还没算过。
ALTER TABLE post_attribution ADD COLUMN similar_until TIMESTAMPTZ;

-- 读者最近互动过的动态（每人留最近 20 条）：认真看、点赞、收藏、评论、分享、
-- 从它关注了作者。两个用处：“口味相近的人”那一层拿候选和这 20 条比（第 8.2
-- 节）；刚做完的那几条（30 分钟内）带出相似的内容（相关追推，RC79）。
-- act：对它做过的最重的一件事。brought：它带出来、已经给读者看过的动态
-- （最多 6 条）；passed：带出来的连着几条没点开（到 2 就不再追，RC80）。
CREATE TABLE customer_recent_acts (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    post_id     BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    act         TEXT NOT NULL CHECK (act IN ('read', 'like', 'save', 'comment', 'share', 'follow')),
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    brought     BIGINT[] NOT NULL DEFAULT '{}',
    passed      INT NOT NULL DEFAULT 0,
    PRIMARY KEY (customer_id, post_id)
);
CREATE INDEX customer_recent_acts_post ON customer_recent_acts (post_id);

-- 在“推荐”里是怎么来的，多两种：追推带出来的（rec:like）、喜欢这条的人还喜欢（rec:alike）
ALTER TABLE post_seen DROP CONSTRAINT post_seen_via_check;
ALTER TABLE post_seen ADD CONSTRAINT post_seen_via_check
    CHECK (via IN ('', 'rec:city', 'rec:follow', 'rec:hot', 'rec:country', 'rec:world', 'rec:trial', 'rec:fresh', 'rec:like', 'rec:alike', 'near', 'hot', 'more'));

-- +goose Down
DELETE FROM post_seen WHERE via IN ('rec:like', 'rec:alike');
ALTER TABLE post_seen DROP CONSTRAINT post_seen_via_check;
ALTER TABLE post_seen ADD CONSTRAINT post_seen_via_check
    CHECK (via IN ('', 'rec:city', 'rec:follow', 'rec:hot', 'rec:country', 'rec:world', 'rec:trial', 'rec:fresh', 'near', 'hot', 'more'));
DROP TABLE customer_recent_acts;
ALTER TABLE post_attribution DROP COLUMN similar_until;
DROP TABLE post_similar;
