-- 广场提速第三批（docs/PLAZA_PERF_DESIGN.md PF13–PF15）

-- +goose Up
-- One more list made with the heat: of each city its posts that may travel
-- by what they are and did well at home (kind travel), the best first. The
-- reader's "推荐" asks of the heads of its places together, and this is the
-- one it had to go through ten thousand posts for.
ALTER TABLE plaza_picks DROP CONSTRAINT plaza_picks_kind_check,
    ADD CONSTRAINT plaza_picks_kind_check CHECK (kind IN ('good', 'travel'));
-- when the lists were made, and what a post had to have passed by then: a
-- list made long ago, or by stricter rules than those asked by, is not used
ALTER TABLE community_settings
    ADD COLUMN picks_at    TIMESTAMPTZ,
    ADD COLUMN picks_views INT NOT NULL DEFAULT 0,
    ADD COLUMN picks_q     INT NOT NULL DEFAULT 0;

-- "推荐" opened again within ten minutes goes on with the reader's last pool
-- (PF14); again: false once something was done by hand that may let other
-- posts in
ALTER TABLE reco_pools ADD COLUMN again BOOLEAN NOT NULL DEFAULT true;
CREATE INDEX reco_pools_reader ON reco_pools (customer_id, plaza_id, made_at DESC) WHERE customer_id IS NOT NULL;

-- Who left the community, whose posts stay in their city, and which stores
-- are paused in the plaza is asked for every post shown: few they are, and
-- each asking went through all of the profiles, and all the platform ever did
CREATE INDEX community_profiles_off ON community_profiles (customer_id) WHERE off_at IS NOT NULL;
CREATE INDEX community_profiles_home ON community_profiles (customer_id) WHERE NOT far_ok;
CREATE INDEX moderation_actions_pause ON moderation_actions (branch_id) WHERE kind = 'plaza_pause' AND lifted_at IS NULL;

-- +goose Down
DROP INDEX moderation_actions_pause;
DROP INDEX community_profiles_home;
DROP INDEX community_profiles_off;
DROP INDEX reco_pools_reader;
ALTER TABLE reco_pools DROP COLUMN again;
ALTER TABLE community_settings DROP COLUMN picks_at, DROP COLUMN picks_views, DROP COLUMN picks_q;
DELETE FROM plaza_picks WHERE kind = 'travel';
ALTER TABLE plaza_picks DROP CONSTRAINT plaza_picks_kind_check,
    ADD CONSTRAINT plaza_picks_kind_check CHECK (kind IN ('good'));
