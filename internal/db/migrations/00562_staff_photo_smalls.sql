-- 商家端提速第三批（docs/MERCHANT_PERF_DESIGN.md SD17）：员工拍的照片多存一张宽 480 的小图，列表先下小图

-- +goose Up
-- Beside each photo that staff take (a checklist's, a stock document's, a
-- parcel's, a receipt's) a copy 480 wide for the lists: its bytes (small) or
-- its file in the object store, made as the photo comes in. Neither: the
-- photo itself is used (it is no wider, or came in before this).
ALTER TABLE checklist_photos ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
ALTER TABLE checklist_refs ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
ALTER TABLE stock_photos ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
ALTER TABLE parcel_photos ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT;
-- a receipt taken again keeps its number, so when its photo came in is part
-- of its address: a browser that keeps the small copy a day asks anew
ALTER TABLE staff_receipts ADD COLUMN small BYTEA, ADD COLUMN small_object TEXT, ADD COLUMN photo_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE staff_receipts DROP COLUMN small, DROP COLUMN small_object, DROP COLUMN photo_at;
ALTER TABLE parcel_photos DROP COLUMN small, DROP COLUMN small_object;
ALTER TABLE stock_photos DROP COLUMN small, DROP COLUMN small_object;
ALTER TABLE checklist_refs DROP COLUMN small, DROP COLUMN small_object;
ALTER TABLE checklist_photos DROP COLUMN small, DROP COLUMN small_object;
