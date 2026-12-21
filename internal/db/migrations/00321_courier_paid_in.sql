-- +goose Up
-- 交给外部跑腿不再管门口要不要收钱（docs/DISPATCH_DESIGN.md §26，brian
-- 2026-12-21：“跑腿出发的时候就需要由跑腿把钱给我们”）: the courier hands
-- the store what is to collect at the door as it leaves with the order.
-- paid_in says it did (the order was paid then, in cash at the counter),
-- cash how much of it in cash. A courier called off has it back.
ALTER TABLE courier_jobs
    ADD COLUMN paid_in BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN cash BIGINT NOT NULL DEFAULT 0 CHECK (cash >= 0);

-- +goose Down
ALTER TABLE courier_jobs
    DROP COLUMN cash,
    DROP COLUMN paid_in;
