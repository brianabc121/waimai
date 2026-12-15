-- +goose Up
-- Review 5b80f72, batch 10.
-- B19-7: a customer's message the assistant took while it was on the
-- conversation never counted as unread for the store (or the platform):
-- taking it back does not take one off what is unread.
ALTER TABLE chat_messages ADD COLUMN quiet BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE support_messages ADD COLUMN quiet BOOLEAN NOT NULL DEFAULT false;
-- B20-9: a sticker sent once is never taken back as if it had not been
-- uploaded, though the days counted go after 400 days.
ALTER TABLE stickers ADD COLUMN sent_ever BOOLEAN NOT NULL DEFAULT false;
UPDATE stickers SET sent_ever = true WHERE id IN (SELECT sticker_id FROM sticker_daily);
-- B21-15: a poll's results go to its groups once.
ALTER TABLE group_perks ADD COLUMN result_posted_at TIMESTAMPTZ;
-- B22b-14: a judged learning is "apply" until it is written, so one that
-- stopped there is taken up again.
ALTER TABLE assist_learn_work DROP CONSTRAINT assist_learn_work_stage_check;
ALTER TABLE assist_learn_work ADD CONSTRAINT assist_learn_work_stage_check
    CHECK (stage IN ('extract', 'trial', 'judge', 'apply', 'done', 'failed'));

-- +goose Down
UPDATE assist_learn_work SET stage = 'failed' WHERE stage = 'apply';
ALTER TABLE assist_learn_work DROP CONSTRAINT assist_learn_work_stage_check;
ALTER TABLE assist_learn_work ADD CONSTRAINT assist_learn_work_stage_check
    CHECK (stage IN ('extract', 'trial', 'judge', 'done', 'failed'));
ALTER TABLE group_perks DROP COLUMN result_posted_at;
ALTER TABLE stickers DROP COLUMN sent_ever;
ALTER TABLE support_messages DROP COLUMN quiet;
ALTER TABLE chat_messages DROP COLUMN quiet;
