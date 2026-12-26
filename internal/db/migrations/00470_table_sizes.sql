-- +goose Up
-- 每晚记一次各表多大（docs/RECOMPUTE_DESIGN.md CF11、CF18）：量到了条件在平台后台提示，“慢查询”页看每张表长多快。
CREATE TABLE table_sizes (
    day         DATE NOT NULL,
    tbl         TEXT NOT NULL,
    -- 表和索引，不算另存的长内容（图片、文件）
    bytes       BIGINT NOT NULL,
    -- 全部
    total_bytes BIGINT NOT NULL,
    -- 数据库自己估的行数
    row_count   BIGINT NOT NULL,
    PRIMARY KEY (day, tbl)
);

-- +goose Down
DROP TABLE table_sizes;
