-- +goose Up
-- 代码审查 d70f746 第 3 批（权限和隐私，docs/reviews/R12-d70f746.md 第 7.3 节）

-- B42-3：拼单里进来了、还没加商品的人，发起人也能移出。按这一行的编号指人，
-- 不把顾客编号给发起人看。
ALTER TABLE group_cart_people ADD COLUMN id BIGINT GENERATED ALWAYS AS IDENTITY;
CREATE UNIQUE INDEX group_cart_people_id ON group_cart_people (id);

-- B43-28：拼单转账的截图不再永久保存（没随申报交的留 1 天，看过的留 90 天，
-- 见 group_runs_pay.go 的 runProofCleanup）；申报记录、单号照留。
ALTER TABLE order_pay_claims ALTER COLUMN file_id DROP NOT NULL;
ALTER TABLE order_pay_claims DROP CONSTRAINT order_pay_claims_file_id_fkey;
ALTER TABLE order_pay_claims ADD CONSTRAINT order_pay_claims_file_id_fkey
    FOREIGN KEY (file_id) REFERENCES store_pay_files(id) ON DELETE SET NULL;

-- B47a-4：活动发起以后再补发到动态的，算补发那天的一条发言。
ALTER TABLE posts ADD COLUMN feed_at TIMESTAMPTZ;

-- B48-7：消息列表预览的是哪一条。进群、改名的灰字和还在等审的消息会让 last_seq
-- 往前走，但不改预览，撤回、删除时要按这一条判断预览要不要清。
ALTER TABLE chat_groups ADD COLUMN last_msg_seq BIGINT NOT NULL DEFAULT 0;
UPDATE chat_groups g SET last_msg_seq = coalesce((SELECT max(m.seq) FROM chat_group_messages m
    WHERE m.group_id = g.id AND m.kind <> 'sys' AND m.status <> 'pending'), 0);

-- M3-3：不能建群、不能办活动的永久停用，注销时也随手机号留着（和禁言、二手、
-- 招聘一样，00344）。
ALTER TABLE phone_stops ADD COLUMN groups_off BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN meetups_off BOOLEAN NOT NULL DEFAULT false;

-- B38…-6：模板自动停用按“每个网络地址最多算 3 次”的出错数，一个地址报多少次都
-- 凑不出那 1%；errors、fallbacks 照旧是报上来的全部。
ALTER TABLE theme_stats_hourly ADD COLUMN bad_counted INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE theme_stats_hourly DROP COLUMN bad_counted;
ALTER TABLE phone_stops DROP COLUMN meetups_off, DROP COLUMN groups_off;
ALTER TABLE chat_groups DROP COLUMN last_msg_seq;
ALTER TABLE posts DROP COLUMN feed_at;
DELETE FROM order_pay_claims WHERE file_id IS NULL;
ALTER TABLE order_pay_claims ALTER COLUMN file_id SET NOT NULL;
ALTER TABLE order_pay_claims DROP CONSTRAINT order_pay_claims_file_id_fkey;
ALTER TABLE order_pay_claims ADD CONSTRAINT order_pay_claims_file_id_fkey FOREIGN KEY (file_id) REFERENCES store_pay_files(id);
DROP INDEX group_cart_people_id;
ALTER TABLE group_cart_people DROP COLUMN id;
