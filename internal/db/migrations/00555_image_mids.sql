-- 广场提速第二批（docs/PLAZA_PERF_DESIGN.md PF8）：公开图片再存一份宽 480 的中图，给卡片用

-- +goose Up
-- Beside the small copy, 320 wide, a middle one of 480 for the cards two
-- in a row on a phone. Kept as the small one is: its bytes (mid) or an object;
-- mid_made with neither says the picture itself is to be used. Those of the
-- pictures there are already are made by the worker.
ALTER TABLE image_smalls ADD COLUMN mid BYTEA, ADD COLUMN mid_object TEXT, ADD COLUMN mid_made BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE image_smalls DROP COLUMN mid, DROP COLUMN mid_object, DROP COLUMN mid_made;
