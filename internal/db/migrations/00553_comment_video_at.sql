-- +goose Up
-- 视频动态弹幕第二批“写”（docs/VIDEO_DANMAKU_DESIGN.md DK16、第 10 节）：边看边写的评论记下是视频的第几秒，
-- 别人看到那一秒它就从画面顶上飘过。空：没有（从开头插空飘）；-1：写的人点了 ✕，只留在评论区，不飘。
-- 只给一级评论；换了视频就清空（-1 留着）。
ALTER TABLE post_comments ADD COLUMN video_at integer CHECK (video_at >= -1);

-- +goose Down
ALTER TABLE post_comments DROP COLUMN video_at;
