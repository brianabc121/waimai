-- 日志和通知只留一段时间（docs/RECOMPUTE_DESIGN.md CF17）：按时间找最旧的几百条
-- 删掉，internal/app/retention.go。

-- +goose Up
CREATE INDEX audit_logs_time ON audit_logs (created_at);
-- 店铺统计的“配送失败”“损耗”从操作记录里加：只找这一种（这种记录不删）
CREATE INDEX audit_logs_fail_closed ON audit_logs (branch_id, created_at) WHERE action = 'order.closed_after_failed_delivery';
CREATE INDEX customer_messages_time ON customer_messages (created_at);
-- 删一条通知要看余额自动抵扣有没有指着它
CREATE INDEX wallet_auto_uses_message ON wallet_auto_uses (message_id);
CREATE INDEX handoff_checks_time ON handoff_checks (created_at);
CREATE INDEX card_events_time ON card_events (at);
CREATE INDEX post_heat_log_time ON post_heat_log (at) WHERE what <> 'up' OR tier < 1;

-- 模型调用明细删掉前，按月、按店合计进这里；月份按 UTC
CREATE TABLE ai_call_months (
    month              DATE NOT NULL,
    merchant_id        BIGINT REFERENCES merchants(id),
    branch_id          BIGINT REFERENCES branches(id),
    feature            TEXT NOT NULL,
    model              TEXT NOT NULL,
    source             TEXT NOT NULL,
    calls              BIGINT NOT NULL,
    failed             BIGINT NOT NULL,
    input_tokens       BIGINT NOT NULL,
    output_tokens      BIGINT NOT NULL,
    cache_read_tokens  BIGINT NOT NULL,
    cache_write_tokens BIGINT NOT NULL,
    cost_usd           NUMERIC(16,6) NOT NULL,
    unpriced           BIGINT NOT NULL
);
CREATE UNIQUE INDEX ai_call_months_key ON ai_call_months (month, merchant_id, branch_id, feature, model, source) NULLS NOT DISTINCT;

-- +goose Down
DROP TABLE ai_call_months;
DROP INDEX post_heat_log_time;
DROP INDEX card_events_time;
DROP INDEX handoff_checks_time;
DROP INDEX wallet_auto_uses_message;
DROP INDEX customer_messages_time;
DROP INDEX audit_logs_fail_closed;
DROP INDEX audit_logs_time;
