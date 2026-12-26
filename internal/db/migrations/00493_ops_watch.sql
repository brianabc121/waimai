-- +goose Up
-- 平台运营接口第二批上④ (docs/OPS_API_DESIGN.md YY9, YY24, YY92): an
-- account reported or blocked too much is paused by itself; the platform's
-- four alerts of the accounts; "这是我的信息 / 我的作品，请删除". No money,
-- no balance.

-- ops_watch_at: when the watch paused the account (only the back office
-- lets it write again); ops_watch_from: reports and blocks count from
-- here, when the back office let it write again
ALTER TABLE customers ADD COLUMN ops_watch_at TIMESTAMPTZ,
    ADD COLUMN ops_watch_from TIMESTAMPTZ;

ALTER TABLE open_alerts DROP CONSTRAINT open_alerts_kind_check;
ALTER TABLE open_alerts ADD CONSTRAINT open_alerts_kind_check CHECK (kind IN ('errors', 'limited', 'push_refused', 'mismatch',
    'webhook_failing', 'key_countries', 'revoked_tried', 'busy', 'ops_source_ending',
    'ops_account_watch', 'ops_job_refused', 'ops_city_over', 'ops_key_tried'));

-- What someone asks to be taken down of what an account wrote (YY92):
-- their own information, or their work. Anyone may, signed in or not, with
-- an email to be answered at; handled within two working days.
CREATE TABLE ops_takedowns (
    id          BIGSERIAL PRIMARY KEY,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('post', 'comment', 'account')),
    target_id   BIGINT NOT NULL,
    account_id  BIGINT NOT NULL REFERENCES customers(id),
    reason      TEXT NOT NULL CHECK (reason IN ('mine', 'work')),
    body        TEXT NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    email       TEXT NOT NULL CHECK (char_length(email) BETWEEN 3 AND 200),
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    ip_hash     TEXT NOT NULL DEFAULT '',
    -- the community's case it waits in (社区审核, at the top: "删除请求")
    case_id     BIGINT REFERENCES moderation_cases(id) ON DELETE SET NULL,
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'rejected', 'removed')),
    result      TEXT NOT NULL DEFAULT '' CHECK (char_length(result) <= 1000),
    handled_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    handled_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ops_takedowns_open ON ops_takedowns (status, created_at);
CREATE INDEX ops_takedowns_ip ON ops_takedowns (ip_hash, created_at);
CREATE INDEX ops_takedowns_case ON ops_takedowns (case_id) WHERE status = 'open';

-- +goose Down
DROP TABLE ops_takedowns;
DELETE FROM open_alerts WHERE kind IN ('ops_account_watch', 'ops_job_refused', 'ops_city_over', 'ops_key_tried');
ALTER TABLE open_alerts DROP CONSTRAINT open_alerts_kind_check;
ALTER TABLE open_alerts ADD CONSTRAINT open_alerts_kind_check CHECK (kind IN ('errors', 'limited', 'push_refused', 'mismatch',
    'webhook_failing', 'key_countries', 'revoked_tried', 'busy', 'ops_source_ending'));
ALTER TABLE customers DROP COLUMN ops_watch_from, DROP COLUMN ops_watch_at;
