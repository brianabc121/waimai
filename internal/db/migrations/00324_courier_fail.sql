-- +goose Up
-- 送不到的外卖单第二批下（docs/DELIVERY_FAIL_DESIGN.md §4.5、§8，规则 SB1、SB2）:
-- an outside courier that could not deliver brings the order back
-- ("送失败带回"): its job ends failed, with why (one of four; the words
-- with it go in note). What it handed the store as it left goes back to it,
-- as when it is called off (PS6).
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_status_check;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_status_check CHECK (status IN ('active', 'done', 'cancelled', 'failed'));
ALTER TABLE courier_jobs
    ADD COLUMN fail_code TEXT NOT NULL DEFAULT '' CHECK (fail_code IN ('', 'unreachable', 'refused', 'address', 'other')),
    ADD CONSTRAINT courier_jobs_fail_code CHECK ((status = 'failed') = (fail_code <> ''));

-- +goose Down
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_fail_code, DROP COLUMN fail_code;
UPDATE courier_jobs SET status = 'cancelled' WHERE status = 'failed';
ALTER TABLE courier_jobs DROP CONSTRAINT courier_jobs_status_check;
ALTER TABLE courier_jobs ADD CONSTRAINT courier_jobs_status_check CHECK (status IN ('active', 'done', 'cancelled'));
