package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// The cold start's overview (docs/OPS_API_DESIGN.md YY98, mockup 09): city
// by city, the real posts beside the accounts' and the accounts' share; what
// real people answered them; who follows, reports and blocks them; how the
// checks went; and day by day for eight weeks. Only read.

const opsOverviewDays = 56

// OpsCityOverview is one city's cold start.
type OpsCityOverview struct {
	PlazaID  int64  `json:"plaza_id"`
	Name     string `json:"name"`
	Accounts int    `json:"accounts"`
	// Today: the accounts' posts today, beside the city's cap of the day
	Today int `json:"today"`
	opsCityCap
	// Real7, Ops7: the posts of the last 7 days, real (customers' and
	// stores') and the accounts'; Share: the accounts' per cent of them
	Real7 int     `json:"real_7"`
	Ops7  int     `json:"ops_7"`
	Share float64 `json:"share"`
	// Replies7: comments of real people under the accounts' posts
	Replies7 int `json:"replies_7"`
	// Followers: real people following the accounts of the city
	Followers int `json:"followers"`
	// Reporters7, Blocks7, Viewers7: of the accounts' weeks (the watch's)
	Reporters7 int `json:"reporters_7"`
	Blocks7    int `json:"blocks_7"`
	Viewers7   int `json:"viewers_7"`
	Watched    int `json:"watched"`
	// Checked30, Removed30: the checks of the accounts' posts decided in 30
	// days, and those taken down
	Checked30 int `json:"checked_30"`
	Removed30 int `json:"removed_30"`
}

// OpsOverviewDay is a day of the eight weeks.
type OpsOverviewDay struct {
	Day  string `json:"day"`
	Real int    `json:"real"`
	Ops  int    `json:"ops"`
}

// OpsOverview is every city with an account, and the days of one of them
// (or of all of them).
type OpsOverview struct {
	Cities []OpsCityOverview `json:"cities"`
	Days   []OpsOverviewDay  `json:"days"`
}

// realPostSQL: a post of the plaza that counts as real (opsCapOf's).
const realPostSQL = `p.plaza = 'in' AND p.ops_src IS NULL AND p.status IN ('published', 'folded')`

// AdminOpsOverview reads the cold start city by city, and the days of
// plazaID (0: all the cities together).
func (a *App) AdminOpsOverview(ctx context.Context, plazaID int64) (*OpsOverview, error) {
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	today := opsDay(time.Now())
	out := &OpsOverview{Cities: []OpsCityOverview{}, Days: []OpsOverviewDay{}}
	err = rowsEach(ctx, a.DB, `WITH cities AS (
			SELECT p.plaza_id AS id FROM customers c JOIN community_profiles p ON p.customer_id = c.id
				WHERE c.ops_at IS NOT NULL AND c.closed_at IS NULL AND p.plaza_id IS NOT NULL
			UNION SELECT plaza_id FROM ops_posts WHERE day > $1::date - $2::int AND plaza_id IS NOT NULL)
		SELECT z.id, z.name,
			(SELECT count(*) FROM customers c JOIN community_profiles p ON p.customer_id = c.id
				WHERE c.ops_at IS NOT NULL AND c.closed_at IS NULL AND p.plaza_id = z.id),
			(SELECT count(*) FROM ops_posts WHERE plaza_id = z.id AND day = $1::date),
			(SELECT count(*) FROM posts p WHERE p.plaza_id = z.id AND `+realPostSQL+` AND p.publish_at > now() - interval '7 days'
				AND `+opsOut("p.customer_id")+`),
			(SELECT count(*) FROM ops_posts o JOIN posts p ON p.id = o.post_id WHERE o.plaza_id = z.id
				AND p.status IN ('published', 'folded') AND p.publish_at > now() - interval '7 days'),
			(SELECT count(*) FROM post_comments k JOIN ops_posts o ON o.post_id = k.post_id WHERE o.plaza_id = z.id
				AND k.author = 'customer' AND k.status = 'published' AND k.created_at > now() - interval '7 days' AND `+opsOut("k.customer_id")+`),
			(SELECT count(*) FROM customer_follows f JOIN customers c ON c.id = f.target_id JOIN community_profiles p ON p.customer_id = c.id
				WHERE c.ops_at IS NOT NULL AND c.closed_at IS NULL AND p.plaza_id = z.id AND NOT f.by_ops),
			(SELECT count(*) FROM moderation_cases m JOIN ops_posts o ON m.target_kind = 'post' AND m.target_id = o.post_id
				WHERE o.plaza_id = z.id AND 'ops_check' = ANY(m.sources) AND m.status = 'closed' AND m.closed_at > now() - interval '30 days'),
			(SELECT count(*) FROM moderation_cases m JOIN ops_posts o ON m.target_kind = 'post' AND m.target_id = o.post_id
				WHERE o.plaza_id = z.id AND 'ops_check' = ANY(m.sources) AND m.status = 'closed' AND m.closed_at > now() - interval '30 days'
					AND m.decision IN ('remove', 'severe'))
		FROM cities JOIN plazas z ON z.id = cities.id ORDER BY z.name, z.id`, []any{today, opsOverviewDays}, func(r pgx.Rows) error {
		var c OpsCityOverview
		if err := r.Scan(&c.PlazaID, &c.Name, &c.Accounts, &c.Today, &c.Real7, &c.Ops7, &c.Replies7, &c.Followers, &c.Checked30, &c.Removed30); err != nil {
			return err
		}
		if n := c.Real7 + c.Ops7; n > 0 {
			c.Share = float64(c.Ops7*1000/n) / 10
		}
		out.Cities = append(out.Cities, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	week, err := opsWatchRows(ctx, a.DB, 0)
	if err != nil {
		return nil, err
	}
	for i := range out.Cities {
		c := &out.Cities[i]
		if c.opsCityCap, err = opsCapOf(ctx, a.DB, rules, c.PlazaID, today); err != nil {
			return nil, err
		}
		for _, w := range week {
			if w.PlazaID == c.PlazaID {
				c.Reporters7 += w.Reporters
				c.Blocks7 += w.Blocks
				c.Viewers7 += w.Views
				if w.Watched {
					c.Watched++
				}
			}
		}
	}
	// the days: the accounts' by the day they count on, the real ones by
	// the day they came out on (the platform's clock)
	err = rowsEach(ctx, a.DB, `WITH days AS (SELECT d::date AS day FROM generate_series($1::date - ($2::int - 1), $1::date, interval '1 day') d)
		SELECT to_char(days.day, 'YYYY-MM-DD'),
			(SELECT count(*) FROM posts p WHERE ($3::bigint = 0 OR p.plaza_id = $3) AND p.plaza_id IS NOT NULL AND `+realPostSQL+`
				AND p.publish_at >= days.day::timestamp AT TIME ZONE '`+opsZone+`'
				AND p.publish_at < (days.day + 1)::timestamp AT TIME ZONE '`+opsZone+`' AND `+opsOut("p.customer_id")+`),
			(SELECT count(*) FROM ops_posts o JOIN posts p ON p.id = o.post_id WHERE ($3::bigint = 0 OR o.plaza_id = $3) AND o.day = days.day
				AND p.status IN ('published', 'folded'))
		FROM days ORDER BY days.day`, []any{today, opsOverviewDays, plazaID}, func(r pgx.Rows) error {
		var d OpsOverviewDay
		err := r.Scan(&d.Day, &d.Real, &d.Ops)
		out.Days = append(out.Days, d)
		return err
	})
	return out, err
}
