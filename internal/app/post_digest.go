package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// What a day brought the writers (docs/PLAZA_RECO_DESIGN.md §11, RC74): one
// line a day at most, in their messages and nowhere else (no push), to
// those whose posts were met by someone the day before. The day is the
// database's, as the days of post_seen are.

// postDigestInterval is how often the worker looks whether the day before
// was told.
const postDigestInterval = 10 * time.Minute

// postDigest is a writer's day.
type postDigest struct {
	customerID                             int64
	posts, people, cities, likes, comments int
}

// postDigestSQL counts a day ($1) for every customer whose posts were met
// that day: the posts met, the people who met them (signed in, as the heat
// counts them: not the writer, whose own looks are not kept, nor the
// platform's own accounts), the cities they read in, and the likes and the
// comments of others that day.
const postDigestSQL = `WITH mine AS (
		SELECT p.id, p.customer_id FROM posts p
		WHERE p.author = 'customer' AND p.customer_id IS NOT NULL AND p.status IN ('published', 'folded')
	), met AS (
		SELECT m.customer_id, count(DISTINCT m.id)::int AS posts, count(DISTINCT s.who)::int AS people
		FROM post_seen s JOIN mine m ON m.id = s.post_id
			JOIN customers c ON s.who = 'c:' || c.id AND c.ops_at IS NULL
		WHERE s.kind = 'view' AND s.day = $1::date AND s.who ~ '^c:[0-9]+$'
		GROUP BY 1
	), city AS (
		SELECT m.customer_id, count(DISTINCT d.plaza_id)::int AS cities
		FROM post_city_daily d JOIN mine m ON m.id = d.post_id WHERE d.day = $1::date AND d.views > 0 GROUP BY 1
	), lk AS (
		SELECT m.customer_id, count(*)::int AS likes
		FROM post_likes l JOIN mine m ON m.id = l.post_id
		WHERE l.created_at >= $1::date AND l.created_at < $1::date + 1 AND l.customer_id <> m.customer_id GROUP BY 1
	), cm AS (
		SELECT m.customer_id, count(*)::int AS comments
		FROM post_comments k JOIN mine m ON m.id = k.post_id
		WHERE k.created_at >= $1::date AND k.created_at < $1::date + 1 AND k.status = 'published'
			AND k.customer_id IS DISTINCT FROM m.customer_id GROUP BY 1
	)
	SELECT met.customer_id, met.posts, met.people, coalesce(city.cities, 0), coalesce(lk.likes, 0), coalesce(cm.comments, 0)
	FROM met LEFT JOIN city USING (customer_id) LEFT JOIN lk USING (customer_id) LEFT JOIN cm USING (customer_id)
	WHERE met.people > 0 ORDER BY 1`

// storeDigest is a store's day.
type storeDigest struct {
	branchID                               int64
	posts, people, cities, likes, comments int
}

// storeDigestSQL is postDigestSQL for the stores: their own posts, wherever
// they were met (the plaza, the page "关注", the store's page), and the
// comments customers left.
const storeDigestSQL = `WITH mine AS (
		SELECT p.id, p.branch_id FROM posts p
		WHERE p.author = 'brand' AND p.branch_id IS NOT NULL AND p.status IN ('published', 'folded')
	), met AS (
		SELECT m.branch_id, count(DISTINCT m.id)::int AS posts, count(DISTINCT s.who)::int AS people
		FROM post_seen s JOIN mine m ON m.id = s.post_id
			JOIN customers c ON s.who = 'c:' || c.id AND c.ops_at IS NULL
		WHERE s.kind = 'view' AND s.day = $1::date AND s.who ~ '^c:[0-9]+$'
		GROUP BY 1
	), city AS (
		SELECT m.branch_id, count(DISTINCT d.plaza_id)::int AS cities
		FROM post_city_daily d JOIN mine m ON m.id = d.post_id WHERE d.day = $1::date AND d.views > 0 GROUP BY 1
	), lk AS (
		SELECT m.branch_id, count(*)::int AS likes
		FROM post_likes l JOIN mine m ON m.id = l.post_id
		WHERE l.created_at >= $1::date AND l.created_at < $1::date + 1 GROUP BY 1
	), cm AS (
		SELECT m.branch_id, count(*)::int AS comments
		FROM post_comments k JOIN mine m ON m.id = k.post_id
		WHERE k.created_at >= $1::date AND k.created_at < $1::date + 1 AND k.status = 'published' AND k.author = 'customer' GROUP BY 1
	)
	SELECT met.branch_id, met.posts, met.people, coalesce(city.cities, 0), coalesce(lk.likes, 0), coalesce(cm.comments, 0)
	FROM met LEFT JOIN city USING (branch_id) LEFT JOIN lk USING (branch_id) LEFT JOIN cm USING (branch_id)
	WHERE met.people > 0 ORDER BY 1`

// text is the line of a store's day, in the platform's notes to the store
// (as the note of a post that rose is, tellHeatUp).
func (d storeDigest) text() string {
	s := fmt.Sprintf("昨天店铺的 %d 条动态被 %d 人看到", d.posts, d.people)
	if d.cities > 1 {
		s = fmt.Sprintf("昨天店铺的 %d 条动态被 %d 个城市的 %d 人看到", d.posts, d.cities, d.people)
	}
	if d.likes+d.comments > 0 {
		s += fmt.Sprintf("，收到 %d 个赞、%d 条评论", d.likes, d.comments)
	}
	return s + "。在“店铺动态”里能看到每条动态是从哪里被看到的。"
}

// RunPostDigest tells the writers what the day before brought, once: the
// number of customers told. Whoever was met by nobody is told nothing. The
// stores are told of their own posts the same way, in the platform's notes.
func (a *App) RunPostDigest(ctx context.Context) (int, error) {
	var done bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_digest_days WHERE day = current_date - 1)`).Scan(&done); err != nil || done {
		return 0, err
	}
	told := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		told = 0
		// the day is taken first: of two workers, one tells
		var day time.Time
		err := tx.QueryRow(ctx, `INSERT INTO post_digest_days (day) VALUES (current_date - 1) ON CONFLICT DO NOTHING RETURNING day`).Scan(&day)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		var list []postDigest
		if err := rowsEach(ctx, tx, postDigestSQL, []any{day}, func(rows pgx.Rows) error {
			var d postDigest
			if err := rows.Scan(&d.customerID, &d.posts, &d.people, &d.cities, &d.likes, &d.comments); err != nil {
				return err
			}
			list = append(list, d)
			return nil
		}); err != nil {
			return err
		}
		for _, d := range list {
			if err := tell(ctx, tx, d.customerID, d.message()); err != nil {
				return err
			}
		}
		told = len(list)
		var stores []storeDigest
		if err := rowsEach(ctx, tx, storeDigestSQL, []any{day}, func(rows pgx.Rows) error {
			var d storeDigest
			if err := rows.Scan(&d.branchID, &d.posts, &d.people, &d.cities, &d.likes, &d.comments); err != nil {
				return err
			}
			stores = append(stores, d)
			return nil
		}); err != nil {
			return err
		}
		for _, d := range stores {
			if err := enqueue(ctx, tx, "community_store_note", &storeNoteJob{BranchID: d.branchID, Text: d.text()}); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE post_digest_days SET told = $2, stores = $3 WHERE day = $1`, day, told, len(stores))
		return err
	})
	return told, err
}

// message is the line of a writer's day: with the cities when the readers
// were in more than one (_c), and with the likes and the comments when
// there were any (without: _v, a day nobody did more than look is not told
// as "0 likes, 0 comments").
func (d postDigest) message() Message {
	m := Message{Kind: "community", Link: "/me/community", Title: "昨天你的动态", TitleEn: "Your posts yesterday", Key: "community.digest",
		Args: map[string]string{"posts": fmt.Sprint(d.posts), "people": fmt.Sprint(d.people), "cities": fmt.Sprint(d.cities),
			"likes": fmt.Sprint(d.likes), "comments": fmt.Sprint(d.comments)}}
	m.Body = fmt.Sprintf("昨天你的 %d 条动态被 %d 人看到", d.posts, d.people)
	m.BodyEn = fmt.Sprintf("Yesterday %d people saw your posts (%d)", d.people, d.posts)
	far, quiet := d.cities > 1, d.likes+d.comments == 0
	if far {
		m.Body = fmt.Sprintf("昨天你的 %d 条动态被 %d 个城市的 %d 人看到", d.posts, d.cities, d.people)
		m.BodyEn = fmt.Sprintf("Yesterday %d people in %d cities saw your posts (%d)", d.people, d.cities, d.posts)
	}
	switch {
	case far && quiet:
		m.Key = "community.digest_cv"
	case far:
		m.Key = "community.digest_c"
	case quiet:
		m.Key = "community.digest_v"
	}
	if quiet {
		m.Body, m.BodyEn = m.Body+"。", m.BodyEn+"."
		return m
	}
	m.Body += fmt.Sprintf("，收到 %d 个赞、%d 条评论。", d.likes, d.comments)
	m.BodyEn += fmt.Sprintf(": %d likes, %d comments.", d.likes, d.comments)
	return m
}
