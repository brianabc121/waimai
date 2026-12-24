-- +goose Up
-- 活动召集第四批② (docs/MEETUP_GROUP_DESIGN.md HZ89): a store's meetup may
-- have its group too. It is the brand's, a 粉丝群 its staff speak in as the
-- store, held by the meetup while it lives (meetup_state 'live', never kept:
-- it closes a week after). Its members are in it by the meetup, not by the
-- brand: chat_group_members.brand_id is empty for them, so they stay in the
-- brand's own 粉丝群 too and none of the brand's counts, codes or gifts see
-- them.
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_meetup,
    ADD CONSTRAINT chat_groups_meetup CHECK (meetup_state = '' OR kind = 'own' OR (kind = 'fan' AND meetup_state = 'live'));

-- +goose Down
-- the stores' meetup groups close: nobody is left in them
UPDATE chat_group_members SET left_at = now(), left_how = 'dissolved'
    WHERE left_at IS NULL AND group_id IN (SELECT id FROM chat_groups WHERE kind = 'fan' AND meetup_state <> '');
UPDATE chat_groups SET status = 'dissolved', dissolved_at = coalesce(dissolved_at, now()), meetup_state = '', members = 0
    WHERE kind = 'fan' AND meetup_state <> '';
ALTER TABLE chat_groups DROP CONSTRAINT chat_groups_meetup,
    ADD CONSTRAINT chat_groups_meetup CHECK (meetup_state = '' OR kind = 'own');
