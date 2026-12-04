-- +goose Up
-- 快递集运第四批（下）：会员等级价、AI 读面单、第三方轨迹（docs/PARCEL_DESIGN.md §20）

-- 会员等级（门店在集运设置里定最多三个等级和运费折扣，JY13）；0 是没有等级
ALTER TABLE store_members ADD COLUMN parcel_level SMALLINT NOT NULL DEFAULT 0 CHECK (parcel_level BETWEEN 0 AND 3);

-- 面单照片（只有店里的人和包裹的主人看得到）和模型最后一次从面单上读到的
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_kind_check,
    ADD CONSTRAINT parcel_photos_kind_check CHECK (kind IN ('outside', 'open', 'box', 'claim', 'damage', 'payout', 'label'));
ALTER TABLE parcels ADD COLUMN label_read JSONB;

-- 第三方轨迹（17TRACK）：末端快递单号登记的时间、最后查的时间、状态和对方给的事件
ALTER TABLE parcel_shipments ADD COLUMN track_at TIMESTAMPTZ,
    ADD COLUMN track_checked_at TIMESTAMPTZ,
    ADD COLUMN track_status TEXT NOT NULL DEFAULT '' CHECK (length(track_status) <= 40),
    ADD COLUMN track_events JSONB NOT NULL DEFAULT '[]';
CREATE INDEX parcel_shipments_track ON parcel_shipments (track_checked_at NULLS FIRST) WHERE track_at IS NOT NULL;

-- +goose Down
DROP INDEX parcel_shipments_track;
ALTER TABLE parcel_shipments DROP COLUMN track_events, DROP COLUMN track_status, DROP COLUMN track_checked_at, DROP COLUMN track_at;
ALTER TABLE parcels DROP COLUMN label_read;
DELETE FROM parcel_photos WHERE kind = 'label';
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_kind_check,
    ADD CONSTRAINT parcel_photos_kind_check CHECK (kind IN ('outside', 'open', 'box', 'claim', 'damage', 'payout'));
ALTER TABLE store_members DROP COLUMN parcel_level;
