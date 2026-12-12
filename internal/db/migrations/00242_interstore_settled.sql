-- +goose Up
-- 店间往来 (连锁店第五批中②, docs/CHAIN_DESIGN.md §9.3, §24.19; rule W50 of
-- docs/BALANCE_CHECK.md).
--
-- The report itself is read from the books: what each store of a merchant's
-- shared wallet took in, used, paid out and is given of the bonus clawed
-- back. Nothing moves between the stores (one boss). The boss may mark a
-- month "本月已结" (settled): only a mark, with the figures as they were
-- then, so the page can say when the month moved after it was marked.
CREATE TABLE interstore_settled (
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    currency    TEXT NOT NULL CHECK (length(currency) = 3),
    month       DATE NOT NULL CHECK (extract(day FROM month) = 1),
    -- each store's 往来 (in cents) when it was marked: {"store id": net}
    nets        JSONB NOT NULL DEFAULT '{}',
    settled_by  BIGINT REFERENCES users(id),
    settled_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, currency, month)
);

-- +goose Down
DROP TABLE interstore_settled;
