-- +goose Up
-- 少算重复的第一批上（docs/RECOMPUTE_DESIGN.md CF1–CF3）：只加索引，算出来的数一分不变。

-- CF1 接单扣库存、分配后厨档口时找“这一批的商品”，以前把全平台的订单明细翻一遍
CREATE INDEX order_items_batch ON order_items (batch_id);
-- CF3 进货报表找一张库存单据的流水，以前把全部库存流水翻一遍
CREATE INDEX stock_moves_doc ON stock_moves (doc_id) WHERE doc_id IS NOT NULL;
-- CF2 删一条消息或评论时，数据库要找“谁引用了它”“谁是它的回复”，这几列以前没有索引
CREATE INDEX chat_messages_reply_to ON chat_messages (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX support_messages_reply_to ON support_messages (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX rider_messages_reply_to ON rider_messages (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX deal_messages_reply_to ON deal_messages (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX chat_group_messages_reply_to ON chat_group_messages (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX post_comments_reply_to ON post_comments (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX post_comments_parent ON post_comments (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX news_comments_reply_to ON news_comments (reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX news_comments_parent ON news_comments (parent_id) WHERE parent_id IS NOT NULL;

-- +goose Down
DROP INDEX news_comments_parent;
DROP INDEX news_comments_reply_to;
DROP INDEX post_comments_parent;
DROP INDEX post_comments_reply_to;
DROP INDEX chat_group_messages_reply_to;
DROP INDEX deal_messages_reply_to;
DROP INDEX rider_messages_reply_to;
DROP INDEX support_messages_reply_to;
DROP INDEX chat_messages_reply_to;
DROP INDEX stock_moves_doc;
DROP INDEX order_items_batch;
