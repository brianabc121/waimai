-- +goose Up
-- 平台运营接口第四批上③（docs/OPS_API_DESIGN.md 第 12 节，YY80–YY88）：
-- 币种的“数据来源”（自动 / 接口推送）和页面上写的来源说明；接口推送和报改错
-- 先扣下的价记是哪种、哪把密钥、为什么改；每次推送记一行取数记录。

ALTER TABLE fx_currencies
    ADD COLUMN feed TEXT NOT NULL DEFAULT 'auto' CHECK (feed IN ('auto', 'push')),
    -- the page's line of where a pushed price is from, by language
    ADD COLUMN push_note JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(push_note) = 'object');

-- jump: the source's read jumped too far (HL43); push: a key's price that
-- did; fix: a key's report of a wrong price, held whatever it is (YY84)
ALTER TABLE fx_held
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'jump' CHECK (kind IN ('jump', 'push', 'fix')),
    ADD COLUMN ops_key_id BIGINT REFERENCES ops_keys(id),
    ADD COLUMN reason TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 300),
    -- a fix of a currency with no price yet has nothing it is told against
    ALTER COLUMN prev_day DROP NOT NULL,
    ALTER COLUMN prev_per_usd DROP NOT NULL;
CREATE INDEX fx_held_key ON fx_held (ops_key_id, created_at DESC) WHERE ops_key_id IS NOT NULL;
CREATE INDEX fx_held_fix ON fx_held (ccy, day) WHERE kind = 'fix' AND status IN ('pending', 'confirmed');

ALTER TABLE fx_fetches DROP CONSTRAINT fx_fetches_kind_check;
ALTER TABLE fx_fetches ADD CONSTRAINT fx_fetches_kind_check
    CHECK (kind IN ('hourly', 'manual', 'backfill', 'currencies', 'push'));
ALTER TABLE fx_fetches ADD COLUMN ops_key_id BIGINT REFERENCES ops_keys(id);

-- +goose Down
DELETE FROM fx_fetches WHERE kind = 'push';
ALTER TABLE fx_fetches DROP COLUMN ops_key_id;
ALTER TABLE fx_fetches DROP CONSTRAINT fx_fetches_kind_check;
ALTER TABLE fx_fetches ADD CONSTRAINT fx_fetches_kind_check CHECK (kind IN ('hourly', 'manual', 'backfill', 'currencies'));

DROP INDEX fx_held_fix;
DROP INDEX fx_held_key;
DELETE FROM fx_held WHERE prev_day IS NULL OR prev_per_usd IS NULL;
ALTER TABLE fx_held
    ALTER COLUMN prev_day SET NOT NULL,
    ALTER COLUMN prev_per_usd SET NOT NULL,
    DROP COLUMN reason,
    DROP COLUMN ops_key_id,
    DROP COLUMN kind;

ALTER TABLE fx_currencies DROP COLUMN push_note, DROP COLUMN feed;
