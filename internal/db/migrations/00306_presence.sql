-- +goose Up
-- 在线和多久前在线 (docs/IM_UX_DESIGN.md §6.18): the side of a conversation
-- sees whether the other side has a page of the site in front of them now,
-- or when they last had. A page in view says so every 45 seconds and when it
-- goes out of view (presence.go). seat is who:
--   c<id>          a customer
--   u<id>          a member of staff, a rider or an administrator
--   b<id>.chat     a store, as its customers' conversations see it: someone
--                  who may answer them has the back office open
--   b<id>.support  a store, as the platform sees it ("平台消息")
--   b<id>.hire     a store, as those who applied for its jobs see it
--   p.support      the platform, as those who write to it see it
-- away: the person's page went out of view, so they are not online even
-- within the 90 seconds; only a person's own seat (c, u) goes away, a store's
-- and the platform's wait until nobody there said so for 90 seconds.
CREATE TABLE presence (
    seat    TEXT PRIMARY KEY,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    away    BOOLEAN NOT NULL DEFAULT false
);

-- 消息设置 → 显示我的在线状态: off, stores, riders and other customers do
-- not see it (the platform's support still does); nor does the customer see
-- other customers'.
ALTER TABLE customers ADD COLUMN online_hidden BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE customers DROP COLUMN online_hidden;
DROP TABLE presence;
