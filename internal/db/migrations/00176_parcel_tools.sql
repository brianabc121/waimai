-- +goose Up
-- 快递集运第四批（上）：仓库提效（docs/PARCEL_DESIGN.md §5.3、§5.6、§5.9、第 19 节）
-- Excel 导入入库：合作仓的照片可以只给链接；合作仓账号：仓库岗位可以只管一个仓、
-- 自提点岗位只管一个自提点，合作方的人只看唛头、看不到顾客名字和电话。
-- 标签纸和电子秤不进数据库（标签纸在 branches.parcel_settings，电子秤是浏览器里的）。

ALTER TABLE parcels ADD COLUMN photo_link TEXT NOT NULL DEFAULT ''
    CHECK (photo_link = '' OR (photo_link ~ '^https?://' AND length(photo_link) <= 500));

ALTER TABLE staff_posts ADD COLUMN parcel_warehouse_id BIGINT REFERENCES parcel_warehouses (id) ON DELETE SET NULL,
    ADD COLUMN parcel_point_id BIGINT REFERENCES parcel_points (id) ON DELETE SET NULL,
    ADD COLUMN partner BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT staff_posts_parcel_place CHECK ((parcel_warehouse_id IS NULL OR kind = 'warehouse')
        AND (parcel_point_id IS NULL OR kind = 'pickup_point') AND (NOT partner OR kind IN ('warehouse', 'pickup_point')));

-- +goose Down
ALTER TABLE staff_posts DROP CONSTRAINT staff_posts_parcel_place, DROP COLUMN partner, DROP COLUMN parcel_point_id,
    DROP COLUMN parcel_warehouse_id;
ALTER TABLE parcels DROP COLUMN photo_link;
