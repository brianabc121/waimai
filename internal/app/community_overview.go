package app

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// The platform's "社区总览" (docs/FEED_PLAZA_DESIGN.md §11.8, §15, Q34): a
// month of the community — what was written, reported and decided, how long
// the queue took, appeals and how many were turned round — the queue now
// and day by day, and what the plaza brought each city: people who saw,
// opened and went to stores, and the finished orders that followed, beside
// all the finished orders of the city's stores.

// OverviewCounts is what was written and done in the month.
type OverviewCounts struct {
	CustomerPosts int `json:"customer_posts"`
	StorePosts    int `json:"store_posts"`
	Comments      int `json:"comments"`
	Reports       int `json:"reports"`
	CasesOpened   int `json:"cases_opened"`
	CasesClosed   int `json:"cases_closed"`
	// AvgMinutes: from opening to a decision, cases a person decided.
	AvgMinutes int `json:"avg_minutes"`
	// HeldAvgMinutes: the same for what waited before going out; HeldIn30
	// of them in 30 minutes or less (the aim, Q34), out of Held.
	HeldAvgMinutes int `json:"held_avg_minutes"`
	Held           int `json:"held"`
	HeldIn30       int `json:"held_in_30"`
	Removed        int `json:"removed"`
	Muted          int `json:"muted"`
	Appeals        int `json:"appeals"`
	Overturned     int `json:"overturned"`
	Upheld         int `json:"upheld"`
}

// OverviewQueue is the queue as it is now.
type OverviewQueue struct {
	P1      int        `json:"p1"`
	P2      int        `json:"p2"`
	P3      int        `json:"p3"`
	Appeals int        `json:"appeals"`
	Oldest  *time.Time `json:"oldest,omitempty"`
}

// OverviewHeat is how the hot posts stand now (docs/PLAZA_HEAT_DESIGN.md
// §9.4): On: they are read further away at all; Far: posts read past
// their city; Waiting: those that wait for the platform to go further.
type OverviewHeat struct {
	On      bool `json:"on"`
	Far     int  `json:"far"`
	Waiting int  `json:"waiting"`
}

// heatStanding counts the posts read past their city now and those that
// wait for the platform: for "社区总览" and the menu's number.
func heatStanding(ctx context.Context, q Querier) (OverviewHeat, error) {
	var h OverviewHeat
	rules, err := readHeatRules(ctx, q)
	if err != nil || rules.Mode != "on" {
		return h, err
	}
	h.On = true
	err = q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.reach_km > 0), count(*) FILTER (WHERE `+heatStates["wait"]+`)
		FROM posts p WHERE (p.reach_km > 0 OR p.reach_wait <> '') AND `+heatLiveSQL).Scan(&h.Far, &h.Waiting)
	return h, err
}

// OverviewDay is one of the last 30 days: cases opened and closed; and
// the second-hand market's and the jobs' day (docs/SECONDHAND_JOBS_DESIGN.md
// §12): listings put up, sold, conversations started, warnings shown; jobs
// put up, applications, people hired.
type OverviewDay struct {
	Day      string `json:"day"`
	Opened   int    `json:"opened"`
	Closed   int    `json:"closed"`
	Listings int    `json:"listings"`
	Sold     int    `json:"sold"`
	Deals    int    `json:"deals"`
	Tips     int    `json:"tips"`
	Jobs     int    `json:"jobs"`
	Applies  int    `json:"applies"`
	Hired    int    `json:"hired"`
}

// OverviewMarket is the month of the second-hand market and of the jobs.
type OverviewMarket struct {
	Listings int `json:"listings"`
	Sold     int `json:"sold"`
	Deals    int `json:"deals"`
	Tips     int `json:"tips"`
	Jobs     int `json:"jobs"`
	Applies  int `json:"applies"`
	Hired    int `json:"hired"`
	// the jobs by who posted them: stores, merchants who only hire, people
	// (docs/OPEN_HIRING_DESIGN.md §12)
	JobsStore    int `json:"jobs_store"`
	JobsHireOnly int `json:"jobs_hire_only"`
	JobsPerson   int `json:"jobs_person"`
}

// OverviewCity is what the plaza brought a city in the month.
type OverviewCity struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Country       string `json:"country"`
	CustomerPosts int    `json:"customer_posts"`
	StorePosts    int    `json:"store_posts"`
	Views         int    `json:"views"`
	Opens         int    `json:"opens"`
	Enters        int    `json:"enters"`
	// Orders the plaza brought; AllOrders every finished order of the
	// city's stores in the month.
	Orders    int `json:"orders"`
	AllOrders int `json:"all_orders"`
}

// CommunityOverview is the page.
type CommunityOverview struct {
	Month  string         `json:"month"`
	Months []string       `json:"months"`
	Counts OverviewCounts `json:"counts"`
	Queue  OverviewQueue  `json:"queue"`
	Heat   OverviewHeat   `json:"heat"`
	Days   []OverviewDay  `json:"days"`
	Cities []OverviewCity `json:"cities"`
	Market OverviewMarket `json:"market"`
}

var monthRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// marketDaySQL counts the market's and the jobs' doings from $1 to $2.
const marketDaySQL = `(SELECT count(*) FROM market_listings WHERE created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM market_listings WHERE phase = 'sold' AND sold_at >= $1 AND sold_at < $2),
		(SELECT count(*) FROM deal_threads WHERE kind = 'listing' AND opened_at >= $1 AND opened_at < $2),
		(SELECT count(*) FROM deal_messages m JOIN deal_threads t ON t.id = m.thread_id
			WHERE t.kind = 'listing' AND m.kind = 'tip' AND m.sent_at >= $1 AND m.sent_at < $2),
		(SELECT count(*) FROM hire_posts WHERE created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM hire_applications WHERE created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM hire_applications WHERE status = 'hired' AND updated_at >= $1 AND updated_at < $2)`

// CommunityOverview reads month ("2026-11"; "" is this one).
func (a *App) CommunityOverview(ctx context.Context, month string) (*CommunityOverview, error) {
	now := time.Now().UTC()
	if month == "" {
		month = now.Format("2006-01")
	}
	if !monthRe.MatchString(month) {
		return nil, ErrValidation("month is YYYY-MM")
	}
	start, _ := time.Parse("2006-01", month)
	end := start.AddDate(0, 1, 0)
	out := &CommunityOverview{Month: month, Months: []string{}, Days: []OverviewDay{}, Cities: []OverviewCity{}}
	for i := 0; i < 12; i++ {
		out.Months = append(out.Months, time.Date(now.Year(), now.Month()-time.Month(i), 1, 0, 0, 0, 0, time.UTC).Format("2006-01"))
	}
	c := &out.Counts
	if err := a.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM posts WHERE author='customer' AND created_at >= $1 AND created_at < $2 AND `+opsOut("posts.customer_id")+`),
		(SELECT count(*) FROM posts WHERE author='brand' AND yp_id IS NULL AND created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM post_comments WHERE created_at >= $1 AND created_at < $2 AND `+opsOut("post_comments.customer_id")+`),
		(SELECT count(*) FROM content_reports WHERE created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM moderation_cases WHERE opened_at >= $1 AND opened_at < $2),
		(SELECT count(*) FROM moderation_cases WHERE status='closed' AND closed_at >= $1 AND closed_at < $2),
		(SELECT coalesce(round(avg(extract(epoch FROM closed_at - opened_at)) / 60), 0)::int FROM moderation_cases
			WHERE status='closed' AND closed_by IS NOT NULL AND closed_at >= $1 AND closed_at < $2),
		(SELECT coalesce(round(avg(extract(epoch FROM closed_at - opened_at)) / 60), 0)::int FROM moderation_cases
			WHERE status='closed' AND closed_by IS NOT NULL AND 'prereview' = ANY(sources) AND closed_at >= $1 AND closed_at < $2),
		(SELECT count(*) FROM moderation_cases
			WHERE status='closed' AND closed_by IS NOT NULL AND 'prereview' = ANY(sources) AND closed_at >= $1 AND closed_at < $2),
		(SELECT count(*) FROM moderation_cases WHERE status='closed' AND closed_by IS NOT NULL AND 'prereview' = ANY(sources)
			AND closed_at - opened_at <= interval '30 minutes' AND closed_at >= $1 AND closed_at < $2),
		(SELECT count(*) FROM moderation_actions WHERE kind IN ('remove', 'severe') AND created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM moderation_actions WHERE kind = 'mute' AND created_at >= $1 AND created_at < $2),
		(SELECT count(*) FROM moderation_actions WHERE appeal_at >= $1 AND appeal_at < $2),
		(SELECT count(*) FROM moderation_actions WHERE appeal = 'overturned' AND appeal_at >= $1 AND appeal_at < $2),
		(SELECT count(*) FROM moderation_actions WHERE appeal = 'upheld' AND appeal_at >= $1 AND appeal_at < $2)`, start, end).
		Scan(&c.CustomerPosts, &c.StorePosts, &c.Comments, &c.Reports, &c.CasesOpened, &c.CasesClosed, &c.AvgMinutes,
			&c.HeldAvgMinutes, &c.Held, &c.HeldIn30, &c.Removed, &c.Muted, &c.Appeals, &c.Overturned, &c.Upheld); err != nil {
		return nil, err
	}
	q := &out.Queue
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE priority = 1), count(*) FILTER (WHERE priority = 2),
		count(*) FILTER (WHERE priority >= 3), min(opened_at), (SELECT count(*) FROM moderation_actions WHERE appeal = 'open')
		FROM moderation_cases WHERE status = 'open'`).Scan(&q.P1, &q.P2, &q.P3, &q.Oldest, &q.Appeals); err != nil {
		return nil, err
	}
	var err error
	if out.Heat, err = heatStanding(ctx, a.DB); err != nil {
		return nil, err
	}
	mk := &out.Market
	if err := a.DB.QueryRow(ctx, `SELECT `+marketDaySQL, start, end).
		Scan(&mk.Listings, &mk.Sold, &mk.Deals, &mk.Tips, &mk.Jobs, &mk.Applies, &mk.Hired); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE j.poster = 'store' AND NOT ('hire' = ANY (b.service_modes))),
			count(*) FILTER (WHERE j.poster = 'store' AND 'hire' = ANY (b.service_modes)), count(*) FILTER (WHERE j.poster = 'person')
		FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id WHERE j.created_at >= $1 AND j.created_at < $2`, start, end).
		Scan(&mk.JobsStore, &mk.JobsHireOnly, &mk.JobsPerson); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT to_char(d, 'YYYY-MM-DD'),
		(SELECT count(*) FROM moderation_cases WHERE opened_at >= d AND opened_at < d + interval '1 day'),
		(SELECT count(*) FROM moderation_cases WHERE status='closed' AND closed_at >= d AND closed_at < d + interval '1 day'),
		`+strings.ReplaceAll(strings.ReplaceAll(marketDaySQL, "$1", "d"), "$2", "(d + interval '1 day')")+`
		FROM generate_series(current_date - 29, current_date, interval '1 day') d ORDER BY d`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d OverviewDay
		if err := rows.Scan(&d.Day, &d.Opened, &d.Closed, &d.Listings, &d.Sold, &d.Deals, &d.Tips, &d.Jobs, &d.Applies, &d.Hired); err != nil {
			rows.Close()
			return nil, err
		}
		out.Days = append(out.Days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// all the city's orders finished in the month, booked whenever: as the
	// plaza's own, which go by when they finished (review 5b80f72 B24-28)
	rows, err = a.DB.Query(ctx, `SELECT p.id, p.name, p.country_code,
		(SELECT count(*) FROM posts x WHERE x.author='customer' AND x.plaza_id = p.id AND x.created_at >= $1 AND x.created_at < $2),
		(SELECT count(*) FROM posts x WHERE x.author='brand' AND x.plaza = 'in' AND x.plaza_id = p.id AND x.created_at >= $1 AND x.created_at < $2),
		coalesce(s.views, 0), coalesce(s.opens, 0), coalesce(s.enters, 0),
		(SELECT count(*) FROM post_orders po JOIN posts x ON x.id = po.post_id
			WHERE po.plaza AND x.plaza_id = p.id AND po.completed_at >= $1 AND po.completed_at < $2),
		(SELECT count(*) FROM orders o JOIN branches b ON b.id = o.branch_id JOIN `+plazaCityOf+`
			WHERE pc.plaza_id = p.id AND o.created_at < $2 AND o.completed_at >= $1 AND o.completed_at < $2)
		FROM plazas p
		LEFT JOIN (SELECT x.plaza_id, sum(d.pz_views)::int AS views, sum(d.pz_opens)::int AS opens, sum(d.pz_enters)::int AS enters
			FROM post_stats_daily d JOIN posts x ON x.id = d.post_id WHERE d.day >= $1::date AND d.day < $2::date GROUP BY x.plaza_id) s
			ON s.plaza_id = p.id
		ORDER BY p.country_code, p.id`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x OverviewCity
		if err := rows.Scan(&x.ID, &x.Name, &x.Country, &x.CustomerPosts, &x.StorePosts, &x.Views, &x.Opens, &x.Enters,
			&x.Orders, &x.AllOrders); err != nil {
			return nil, err
		}
		out.Cities = append(out.Cities, x)
	}
	return out, rows.Err()
}
