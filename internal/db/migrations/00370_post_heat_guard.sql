-- +goose Up
-- 广场热度第三批 (docs/PLAZA_HEAT_DESIGN.md §6.5, §9.4, §10, third part):
-- a city that takes no posts from afar, and posts the platform should look
-- at before they go further. The tiers of a country and whether hot posts
-- cross its border are numbers of the rules (community_settings.heat_rules).
-- No money, no balance.

-- heat_in: the city's plaza shows hot posts from past its circle (§12.1).
ALTER TABLE plazas ADD COLUMN heat_in BOOLEAN NOT NULL DEFAULT true;

-- heat_flag: why a post looks made up, as the worker found it: surge (many
-- people within an hour, most of whom never ordered), mutual (people whose
-- own posts its writer liked or commented back), bait (its words ask for
-- likes or comments, by the word list's kind "heat"). The first found
-- stays. While the platform has not looked (heat_flag_ok) the post goes no
-- further than it is (reach_wait suspect).
ALTER TABLE posts
    ADD COLUMN heat_flag    TEXT NOT NULL DEFAULT '' CHECK (heat_flag IN ('', 'surge', 'mutual', 'bait')),
    ADD COLUMN heat_flag_at TIMESTAMPTZ,
    ADD COLUMN heat_flag_ok BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX posts_heat_flag ON posts (id) WHERE heat_flag <> '' AND NOT heat_flag_ok;

ALTER TABLE posts DROP CONSTRAINT posts_reach_wait_check;
ALTER TABLE posts ADD CONSTRAINT posts_reach_wait_check CHECK (reach_wait IN ('', 'review', 'new', 'reports', 'suspect'));

-- flag: the worker found the post doubtful (the note says why and by what numbers).
ALTER TABLE post_heat_log DROP CONSTRAINT post_heat_log_what_check;
ALTER TABLE post_heat_log ADD CONSTRAINT post_heat_log_what_check
    CHECK (what IN ('up', 'down', 'out', 'in', 'pass', 'hold', 'manual', 'local', 'auto', 'gamed', 'expire', 'edit', 'far_off', 'flag'));

-- The word list's fourth kind: words that trade something for likes and
-- comments ("点赞抽奖"). They stop nothing from being written; a post with
-- one waits for the platform before it is read further away (§10).
ALTER TABLE community_words DROP CONSTRAINT community_words_kind_check;
ALTER TABLE community_words ADD CONSTRAINT community_words_kind_check CHECK (kind IN ('block', 'watch', 'rude', 'heat'));
INSERT INTO community_words (word, kind) VALUES
    ('点赞抽奖', 'heat'), ('评论抽奖', 'heat'), ('转发抽奖', 'heat'), ('点赞送', 'heat'), ('评论送', 'heat'),
    ('集赞', 'heat'), ('互赞', 'heat'), ('求互赞', 'heat'), ('帮忙点赞', 'heat'), ('like and win', 'heat')
ON CONFLICT (word) DO NOTHING;

-- +goose Down
DELETE FROM community_words WHERE kind = 'heat';
ALTER TABLE community_words DROP CONSTRAINT community_words_kind_check;
ALTER TABLE community_words ADD CONSTRAINT community_words_kind_check CHECK (kind IN ('block', 'watch', 'rude'));
DELETE FROM post_heat_log WHERE what = 'flag';
ALTER TABLE post_heat_log DROP CONSTRAINT post_heat_log_what_check;
ALTER TABLE post_heat_log ADD CONSTRAINT post_heat_log_what_check
    CHECK (what IN ('up', 'down', 'out', 'in', 'pass', 'hold', 'manual', 'local', 'auto', 'gamed', 'expire', 'edit', 'far_off'));
UPDATE posts SET reach_wait = '' WHERE reach_wait = 'suspect';
ALTER TABLE posts DROP CONSTRAINT posts_reach_wait_check;
ALTER TABLE posts ADD CONSTRAINT posts_reach_wait_check CHECK (reach_wait IN ('', 'review', 'new', 'reports'));
DROP INDEX posts_heat_flag;
ALTER TABLE posts DROP COLUMN heat_flag, DROP COLUMN heat_flag_at, DROP COLUMN heat_flag_ok;
ALTER TABLE plazas DROP COLUMN heat_in;
