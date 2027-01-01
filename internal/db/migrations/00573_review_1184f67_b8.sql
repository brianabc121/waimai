-- Review R14 (main 1184f67), batch 8 (docs/reviews/R14-1184f67.md section 7.8).

-- +goose Up

-- What goes with a home or an entry of the yellow pages is found by it alone
-- (M3-3): posts_house and posts_one_a_yp leave out the deleted posts, so each
-- home deleted read the whole of posts.
CREATE INDEX posts_of_house ON posts (house_id) WHERE house_id IS NOT NULL;
CREATE INDEX posts_of_yp ON posts (yp_id) WHERE yp_id IS NOT NULL;

-- The helper's night asks for each question of the last thirty days how the
-- way shown after it ended (helper_learn.go); the rows are kept a year (M3-5).
CREATE INDEX helper_walks_ask ON helper_walks (ask_id) WHERE ask_id IS NOT NULL;

-- +goose Down
DROP INDEX helper_walks_ask;
DROP INDEX posts_of_yp;
DROP INDEX posts_of_house;
