-- +goose Up
-- 消息助手下发 (连锁店第五批下②, docs/CHAIN_DESIGN.md §13, §24.21).
--
-- The message assistant's switch and when it answers join the head
-- office's template of store settings (key assist: {on, when}), handed down
-- like the others (locked or suggested).
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay', 'assist'));

-- The head office's questions and answers (总部通用问答): every store of the
-- merchant's assistant reads them besides its own, as it reads the
-- platform's in support. One row a question, kept once for the merchant (no
-- copy in the stores): the store's knowledge (learning, merging, tidying,
-- its limit) works on branch_id and never sees them; the platform's own
-- questions are the rows with neither a store nor a merchant.
ALTER TABLE assist_faqs ADD COLUMN merchant_id BIGINT REFERENCES merchants(id) ON DELETE CASCADE;
ALTER TABLE assist_faqs ADD CONSTRAINT assist_faqs_hq CHECK (merchant_id IS NULL
    OR (branch_id IS NULL AND kind = 'faq' AND origin = 'manual' AND status = 'active'));
CREATE INDEX assist_faqs_merchant ON assist_faqs (merchant_id, sort, id) WHERE merchant_id IS NOT NULL;

-- +goose Down
DROP INDEX assist_faqs_merchant;
DELETE FROM assist_faqs WHERE merchant_id IS NOT NULL;
ALTER TABLE assist_faqs DROP CONSTRAINT assist_faqs_hq;
ALTER TABLE assist_faqs DROP COLUMN merchant_id;
DELETE FROM branch_hq_settings WHERE key = 'assist';
DELETE FROM hq_settings WHERE key = 'assist';
ALTER TABLE hq_settings DROP CONSTRAINT hq_settings_key_check;
ALTER TABLE hq_settings ADD CONSTRAINT hq_settings_key_check CHECK (key IN ('tax', 'service', 'packaging', 'min_order',
    'accept', 'addon', 'prep', 'cook_target', 'kitchen_slow', 'hours', 'pay'));
