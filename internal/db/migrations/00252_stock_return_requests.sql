-- +goose Up
-- 店员申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13): someone at work
-- who was ticked 申请退货 asks for some of a line of a goods-in from a
-- supplier of the last 7 days to go back (how many, in the line's unit, at
-- most what came less what was asked already), why, with photos. The ask
-- moves no stock and no money; a person who may confirm it (the new
-- inventory.return_confirm, managers by default) sends it back as a return
-- (退回单 TG-, the same as any), writes it off instead (报损单 BS-, its
-- approval line as any), or says no and why.
CREATE TABLE stock_return_requests (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    receipt_line  BIGINT NOT NULL REFERENCES stock_doc_lines(id),
    -- so many of the line's unit (thousandths), and in base thousandths
    unit_qty      BIGINT NOT NULL CHECK (unit_qty > 0),
    qty           BIGINT NOT NULL CHECK (qty > 0),
    reason        TEXT NOT NULL CHECK (reason IN ('broken', 'wrong', 'expired', 'quality', 'other')),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'returned', 'wasted', 'rejected')),
    asked_by      BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_by    BIGINT REFERENCES users(id),
    decided_at    TIMESTAMPTZ,
    reject_note   TEXT NOT NULL DEFAULT '' CHECK (length(reject_note) <= 200),
    -- the return or the waste it became
    doc_id        BIGINT REFERENCES stock_docs(id),
    idem          TEXT UNIQUE,
    CONSTRAINT stock_return_requests_doc CHECK ((status IN ('returned', 'wasted')) = (doc_id IS NOT NULL)),
    CONSTRAINT stock_return_requests_decided CHECK ((status = 'pending') = (decided_at IS NULL)),
    CONSTRAINT stock_return_requests_no CHECK (status <> 'rejected' OR reject_note <> '')
);
CREATE INDEX stock_return_requests_open ON stock_return_requests (branch_id) WHERE status = 'pending';
CREATE INDEX stock_return_requests_line ON stock_return_requests (receipt_line);
CREATE INDEX stock_return_requests_asker ON stock_return_requests (asked_by, created_at);

-- the photos of an ask; they go with the return or the waste it becomes
ALTER TABLE stock_photos ADD COLUMN request_id BIGINT REFERENCES stock_return_requests(id);
CREATE INDEX stock_photos_request ON stock_photos (request_id) WHERE request_id IS NOT NULL;

-- +goose Down
DROP INDEX stock_photos_request;
ALTER TABLE stock_photos DROP COLUMN request_id;
DROP TABLE stock_return_requests;
