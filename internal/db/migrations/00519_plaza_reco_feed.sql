-- +goose Up
-- 广场推荐 第二批上 (docs/PLAZA_RECO_DESIGN.md §5, §6, §9, §16): "推荐" is put
-- together in four steps (find, leave out, score, mix), ten posts at a time
-- from a pool kept for the reader. No money, no balance.

-- n: how many times this person saw the post that day (a page load each);
-- one seen twice, or opened, is not recommended again for a while (RC52).
ALTER TABLE post_seen ADD COLUMN n INT NOT NULL DEFAULT 1 CHECK (n >= 1);

-- The numbers "推荐" goes by (RecoRules, reco_rules.go): saved ones over the
-- defaults.
ALTER TABLE community_settings ADD COLUMN reco_rules JSONB NOT NULL DEFAULT '{}';

-- A reader's pool (RC65): what was found for them, left out and all, when
-- they opened "推荐" of a city, and what of it went out so far, in order.
-- token is what the page asks for the next ten with. cands is not written
-- again after it is made. Pools are thrown away some hours old.
CREATE TABLE reco_pools (
    token       TEXT PRIMARY KEY,
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    plaza_id    BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    made_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    topic       TEXT NOT NULL DEFAULT '',
    q           TEXT NOT NULL DEFAULT '',
    cands       JSONB NOT NULL,
    shown       BIGINT[] NOT NULL DEFAULT '{}',
    -- before: what earlier pools of this reading showed (a pool that ran dry
    -- or grew old is made again without them)
    before      BIGINT[] NOT NULL DEFAULT '{}',
    -- local_end: the city's own ran out before the post at this place, -1 not yet
    local_end   INT NOT NULL DEFAULT -1
);
CREATE INDEX reco_pools_made ON reco_pools (made_at);

-- what may be read past its city by what it is (RC4): looked for by country
CREATE INDEX posts_travel ON posts (plaza_id, publish_at DESC) WHERE travel IN ('country', 'any') AND status = 'published' AND plaza = 'in';

-- +goose Down
DROP INDEX posts_travel;
DROP TABLE reco_pools;
ALTER TABLE community_settings DROP COLUMN reco_rules;
ALTER TABLE post_seen DROP COLUMN n;
