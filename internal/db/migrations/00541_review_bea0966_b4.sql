-- 审查 bea0966 第 4 批（docs/reviews/R13-bea0966.md 第 7.4 节）：推广其余的问题。

-- +goose Up
-- 平台对一个计划的搜索词说过的话（能买、不能买）：店主把词删掉再加回来，照旧
CREATE TABLE tg_word_looks (
    plan_id     BIGINT NOT NULL REFERENCES tg_plans(id),
    term        TEXT NOT NULL CHECK (term <> ''),
    status      TEXT NOT NULL CHECK (status IN ('ok', 'refused')),
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    reviewed_by BIGINT REFERENCES users(id),
    reviewed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (plan_id, term)
);
INSERT INTO tg_word_looks (plan_id, term, status, note, reviewed_by, reviewed_at)
    SELECT plan_id, term, status, note, reviewed_by, reviewed_at FROM tg_bids
    WHERE kind = 'search' AND term <> '' AND reviewed_at IS NOT NULL AND status IN ('ok', 'refused') AND why IN ('', 'platform');

-- 一个人同时只有一条没解除的禁投（和商家的一样）：已经重复的，留最后一条
UPDATE tgc_blocks k SET lifted_at = now(), lifted_by = COALESCE(k.created_by, (SELECT min(id) FROM users)), lift_note = '和后来那条重复'
    WHERE k.lifted_at IS NULL AND EXISTS (SELECT 1 FROM tgc_blocks n WHERE n.customer_id = k.customer_id AND n.lifted_at IS NULL AND n.id > k.id);
DROP INDEX tgc_blocks_customer;
CREATE UNIQUE INDEX tgc_blocks_standing ON tgc_blocks (customer_id) WHERE lifted_at IS NULL;

-- +goose Down
DROP INDEX tgc_blocks_standing;
CREATE INDEX tgc_blocks_customer ON tgc_blocks (customer_id) WHERE lifted_at IS NULL;
DROP TABLE tg_word_looks;
