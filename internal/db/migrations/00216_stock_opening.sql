-- +goose Up
-- Inventory, first batch, last part (docs/INVENTORY_DESIGN.md §5.6): the
-- opening stock from a sheet is one document (期初单 QC-), its lines goods in
-- at what they cost, undone as a whole within 7 days (撤销: the quantities
-- taken back out at the average cost of the moment, as new moves).
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive', 'opening'));
ALTER TABLE stock_docs ADD COLUMN voided_at TIMESTAMPTZ;
ALTER TABLE stock_docs ADD COLUMN voided_by BIGINT REFERENCES users(id);

-- The workbench's 库存 (§15): a workbench person the owner ticked (能收货、
-- 盘点、报损) has the store's 库存日常 there, as a back-office account with
-- inventory.daily has.
ALTER TABLE user_branch_roles ADD COLUMN stock_daily BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE user_branch_roles DROP COLUMN stock_daily;
ALTER TABLE stock_docs DROP COLUMN voided_by;
ALTER TABLE stock_docs DROP COLUMN voided_at;
DELETE FROM stock_docs WHERE kind = 'opening' AND NOT EXISTS (SELECT 1 FROM stock_moves m WHERE m.doc_id = stock_docs.id);
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_kind_check;
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_kind_check CHECK (kind IN ('receive'));
