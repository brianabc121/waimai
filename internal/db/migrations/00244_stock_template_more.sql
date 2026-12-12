-- +goose Up
-- 存成模板？ turned down (不用, docs/INVENTORY_FORM_DESIGN.md §13.4): the
-- store is not asked again about this kind of document to this one (target:
-- s:<supplier>, n:<name goods came from>, b:<other store>, r:<reason>).
CREATE TABLE stock_template_dismissals (
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('order', 'receive', 'request', 'transfer', 'waste')),
    target       TEXT NOT NULL CHECK (length(target) BETWEEN 1 AND 80),
    dismissed_by BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, kind, target)
);

-- +goose Down
DROP TABLE stock_template_dismissals;
