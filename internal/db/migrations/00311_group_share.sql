-- +goose Up
-- A group's QR card, shared (brian 2026-12-20: "为商家群组新增一个分享二维码
-- 的功能，用户可以扫码识别打开加入群组"): the store shows it from the group
-- desk, a member from the group's info and passes it to friends. Those who
-- join by a member's card come with the source 'share', so the store sees in
-- the member list who came by a friend.
ALTER TABLE chat_group_members DROP CONSTRAINT IF EXISTS chat_group_members_source_check;
ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_source_check
    CHECK (source IN ('store', 'order', 'qr', 'invite', 'post', 'share'));

-- +goose Down
UPDATE chat_group_members SET source = 'qr' WHERE source = 'share';
ALTER TABLE chat_group_members DROP CONSTRAINT IF EXISTS chat_group_members_source_check;
ALTER TABLE chat_group_members ADD CONSTRAINT chat_group_members_source_check
    CHECK (source IN ('store', 'order', 'qr', 'invite', 'post'));
