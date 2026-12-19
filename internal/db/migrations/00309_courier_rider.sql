-- +goose Up
-- 交给外部跑腿改成店员自己写（docs/DISPATCH_DESIGN.md §23，brian 2026-12-20）：
-- the platform is any name the staff type (no list of services: many
-- countries have none of Lalamove, GrabExpress, Borzo); who came for the bag
-- is written down (name, phone, plate, as typed); the tracking link stays.
-- The courier's order number goes: the link says where it is. The fee may
-- be left out (0); it is still for reference only (PS5).
ALTER TABLE courier_jobs
    DROP COLUMN ref,
    ADD COLUMN rider TEXT NOT NULL DEFAULT '' CHECK (length(rider) <= 100);

-- +goose Down
ALTER TABLE courier_jobs
    DROP COLUMN rider,
    ADD COLUMN ref TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 60);
