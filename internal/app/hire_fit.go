package app

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// 适合我的 (docs/JOBS_RESEARCH_DESIGN.md §3): a job set against the reader's
// job card: the kind of job, the kind of work, the languages, the time.
// Only what the two say is compared, in this one place (hireFitFrom): what
// either leaves open is not known (""), never a miss. Nothing is guessed of
// what someone likes, and the poster never hears of it.

// JobFit is what of a job matches the reader's card: yes, no, or "" where
// one of the two does not say.
type JobFit struct {
	Cat  string `json:"cat"`
	Kind string `json:"kind"`
	Lang string `json:"lang"`
	Time string `json:"time"`
	// Why the time does not: days (too many a week, or a day they have not), part (of the day)
	Why string `json:"why,omitempty"`
	// Part: the part of the day it does match by (morning, noon, evening)
	Part string `json:"part,omitempty"`
	// Miss: how many of the four do not match
	Miss int `json:"miss"`
}

// JobFits is how many jobs of the place match all of the card, and how many
// all but one thing.
type JobFits struct {
	All  int `json:"all"`
	Near int `json:"near"`
}

// JobReach is how far a job is on its page: from the place on the reader's
// card, or from where they are. Near: within hireNearKm.
type JobReach struct {
	Metres int  `json:"m"`
	Card   bool `json:"card,omitempty"`
	Near   bool `json:"near"`
}

// hirePartSQL is the part of the day a time from a start to an end (HH:MM)
// is of: 早 from five to before eleven; 晚 from four in the afternoon on,
// before five, or from noon on till half past nine or past midnight; 中 what
// is between.
func hirePartSQL(from, to string) string {
	return `CASE WHEN ` + from + ` < '05:00' OR ` + from + ` >= '16:00' OR ` + from + ` >= '12:00' AND (` + to + ` >= '21:30' OR ` + to + ` <= ` + from + `) THEN 'evening'
		WHEN ` + from + ` < '11:00' THEN 'morning' ELSE 'noon' END`
}

// hireFitFrom is the jobs (j) with the card of a customer (k) and what of
// each matches it (f: cat, kind, lang, tm, part, miss).
func hireFitFrom(customerID int64) string {
	day := `extract(isodow FROM (g->>'date')::date)::int`
	return `hire_posts j JOIN seeker_cards k ON k.customer_id = ` + strconv.FormatInt(customerID, 10) + `
		CROSS JOIN LATERAL (SELECT
			CASE WHEN cardinality(k.wants) = 0 THEN '' WHEN j.category = ANY(k.wants) THEN 'yes' ELSE 'no' END AS cat,
			CASE WHEN cardinality(k.kinds) = 0 OR j.kind = ANY(k.kinds) THEN 'yes' ELSE 'no' END AS kind,
			CASE WHEN jsonb_array_length(j.langs) = 0 THEN 'yes' WHEN jsonb_array_length(k.langs) = 0 THEN ''
				WHEN EXISTS (SELECT 1 FROM jsonb_array_elements(j.langs) w WHERE NOT EXISTS (SELECT 1 FROM jsonb_array_elements(k.langs) h
					WHERE h->>'code' = w->>'code' AND (h->>'level' = 'fluent' OR w->>'level' <> 'fluent'))) THEN 'no' ELSE 'yes' END AS lang,
			CASE WHEN j.kind = 'gig' AND jsonb_array_length(j.gig_dates) > 0 THEN
					CASE WHEN cardinality(k.days) > 0 AND EXISTS (SELECT 1 FROM jsonb_array_elements(j.gig_dates) g WHERE ` + day + ` <> ALL(k.days)) THEN 'days'
						WHEN cardinality(k.parts) > 0 AND EXISTS (SELECT 1 FROM jsonb_array_elements(j.gig_dates) g
							WHERE ` + hirePartSQL(`g->>'start'`, `g->>'end'`) + ` <> ALL(k.parts)) THEN 'part' ELSE 'yes' END
				WHEN j.days_week > 0 AND cardinality(k.days) > 0 AND j.days_week > cardinality(k.days) THEN 'days'
				WHEN cardinality(k.parts) > 0 AND jsonb_array_length(j.shifts) > 0 AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(j.shifts) s
					WHERE ` + hirePartSQL(`s->>'start'`, `s->>'end'`) + ` = ANY(k.parts)) THEN 'part'
				WHEN j.days_week > 0 OR jsonb_array_length(j.shifts) > 0 THEN 'yes' ELSE '' END AS tm,
			CASE WHEN cardinality(k.parts) > 0 THEN coalesce((SELECT x.part FROM (
					SELECT ` + hirePartSQL(`s->>'start'`, `s->>'end'`) + ` AS part, n FROM jsonb_array_elements(j.shifts) WITH ORDINALITY AS e(s, n)
					UNION ALL SELECT ` + hirePartSQL(`g->>'start'`, `g->>'end'`) + `, n FROM jsonb_array_elements(j.gig_dates) WITH ORDINALITY AS e(g, n)) x
				WHERE x.part = ANY(k.parts) ORDER BY x.n LIMIT 1), '') ELSE '' END AS part
		) f0 CROSS JOIN LATERAL (SELECT f0.*, (f0.cat = 'no')::int + (f0.kind = 'no')::int + (f0.lang = 'no')::int + (f0.tm IN ('days', 'part'))::int AS miss) f`
}

// jobFitTable is the jobs set against a customer's card: those that match
// all of it, then those that miss one thing. aux says how many it misses
// and whether a person posted it.
func jobFitTable(customerID int64) *listTable {
	t := *jobTable
	t.from = hireFitFrom(customerID)
	t.aux = `(f.miss * 2 + CASE WHEN j.poster = 'person' THEN 1 ELSE 0 END)::float8`
	t.group = func(p *listPick) int { return int(p.aux) / 2 }
	return &t
}

// fitTest: what "适合我的" shows misses one thing at most.
func fitTest(tests listTests) listTests {
	return func(arg func(any) string) string { return tests(arg) + ` AND f.miss <= 1` }
}

// countFits counts the jobs of the place that match a customer's card; nil
// when they have none.
func (a *App) countFits(ctx context.Context, customerID int64, area listArea, tests listTests) (*JobFits, error) {
	if customerID == 0 {
		return nil, nil
	}
	var has bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM seeker_cards WHERE customer_id=$1)`, customerID).Scan(&has); err != nil || !has {
		return nil, err
	}
	t := jobFitTable(customerID)
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	out := &JobFits{}
	err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE f.miss = 0), count(*) FILTER (WHERE f.miss = 1) FROM `+t.from+`
		WHERE `+t.phases[0]+t.around(area, arg)+` AND `+t.pass(area, tests, arg), replan(args)...).Scan(&out.All, &out.Near)
	return out, err
}

// readerJobs says on cards what is the reader's own: what of each matches
// their card, and which they keep.
func (a *App) readerJobs(ctx context.Context, customerID int64, list []*JobCard) error {
	if customerID == 0 || len(list) == 0 {
		return nil
	}
	ids, by := make([]int64, len(list)), map[int64]*JobCard{}
	for i, c := range list {
		ids[i], by[c.ID] = c.ID, c
	}
	if err := rowsEach(ctx, a.DB, `SELECT j.id, f.cat, f.kind, f.lang, f.tm, f.part, f.miss FROM `+hireFitFrom(customerID)+` WHERE j.id = ANY($1)`,
		[]any{ids}, func(r pgx.Rows) error {
			var id int64
			var f JobFit
			if err := r.Scan(&id, &f.Cat, &f.Kind, &f.Lang, &f.Time, &f.Part, &f.Miss); err != nil {
				return err
			}
			if f.Time == "days" || f.Time == "part" {
				f.Time, f.Why = "no", f.Time
			}
			if f.Time != "yes" {
				f.Part = ""
			}
			by[id].Fit = &f
			return nil
		}); err != nil {
		return err
	}
	return rowsEach(ctx, a.DB, `SELECT post_id FROM hire_favs WHERE customer_id=$1 AND post_id = ANY($2)`, []any{customerID, ids}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		by[id].Fav = true
		return nil
	})
}

// jobReach is how far a job is for a customer with a card: from the place
// on it, else from where they are.
func (a *App) jobReach(ctx context.Context, customerID int64, c *JobCard, at *LatLng) (*JobReach, error) {
	if c.Fit == nil || c.lat == nil || c.lng == nil {
		return nil, nil
	}
	var lat, lng *float64
	if err := a.DB.QueryRow(ctx, `SELECT lat, lng FROM seeker_cards WHERE customer_id=$1`, customerID).Scan(&lat, &lng); err != nil {
		return nil, err
	}
	from := latLngOf(lat, lng)
	card := from != nil
	if !card {
		from = at
	}
	if from == nil {
		return nil, nil
	}
	m := jobMetres(*from, LatLng{*c.lat, *c.lng}, c.Poster == "person")
	return &JobReach{Metres: m, Card: card, Near: m <= hireNearKm*1000}, nil
}

// ---- how lately a poster came, and how soon they answer ----

const (
	// hireCameMost days: longer ago is said as this
	hireCameMost = 31
	// hireAnswersMin answers in hireAnswersDays before a speed is said;
	// slower than hireAnswerSlow hours, none is
	hireAnswersMin  = 3
	hireAnswersDays = 90
	hireAnswerSlow  = 72
)

// jobPosters says on cards how lately the poster had their messages open,
// to the day (a store's people who hire; a person unless they hide it,
// 消息设置), and how soon they answer: the middle one of the applications of
// the last 90 days, one never answered being the slowest (those of the last
// day are left out: there was no time yet).
//
// A reader who hides when they were online sees no other person's either
// (customersPresence).
func (a *App) jobPosters(ctx context.Context, customerID int64, list []*JobCard) error {
	if len(list) == 0 {
		return nil
	}
	type who struct{ branch, person int64 }
	var branches, people []int64
	by := map[who][]*JobCard{}
	for _, c := range list {
		w := who{branch: c.branchID}
		if c.Poster == "person" {
			w = who{person: c.customerID}
		}
		if by[w] == nil {
			if w.person != 0 {
				people = append(people, w.person)
			} else {
				branches = append(branches, w.branch)
			}
		}
		by[w] = append(by[w], c)
	}
	now := time.Now()
	came := func(w who, at time.Time) {
		for _, c := range by[w] {
			d := daysAgo(now, at, jobZone(c))
			c.Store.CameDays = &d
		}
	}
	if err := rowsEach(ctx, a.DB, `SELECT b.id, 0::bigint, p.seen_at FROM unnest($1::bigint[]) b(id) JOIN presence p ON p.seat = 'b' || b.id || '.`+DeskHire+`'
		UNION ALL SELECT 0, c.id, p.seen_at FROM customers c JOIN presence p ON p.seat = 'c' || c.id WHERE c.id = ANY($2) AND NOT c.online_hidden
			AND NOT EXISTS (SELECT 1 FROM customers v WHERE v.id = $3 AND v.online_hidden)`,
		[]any{branches, people, customerID}, func(r pgx.Rows) error {
			var w who
			var at time.Time
			if err := r.Scan(&w.branch, &w.person, &at); err != nil {
				return err
			}
			came(w, at)
			return nil
		}); err != nil {
		return err
	}
	return rowsEach(ctx, a.DB, `SELECT branch, person, h FROM (
			SELECT coalesce(x.branch_id, 0) AS branch, coalesce(x.poster_id, 0) AS person, count(x.answered_at) AS n,
				percentile_disc(0.5) WITHIN GROUP (ORDER BY coalesce(extract(epoch FROM x.answered_at - x.created_at)::float8 / 3600, 1e6)) AS h
			FROM hire_applications x WHERE (x.branch_id = ANY($1) OR x.poster_id = ANY($2)) AND x.status <> 'withdrawn'
				AND x.created_at > now() - make_interval(days => $3) AND (x.answered_at IS NOT NULL OR x.created_at < now() - interval '1 day')
			GROUP BY 1, 2) s WHERE n >= $4 AND h <= $5`, []any{branches, people, hireAnswersDays, hireAnswersMin, hireAnswerSlow}, func(r pgx.Rows) error {
		var w who
		var h float64
		if err := r.Scan(&w.branch, &w.person, &h); err != nil {
			return err
		}
		for _, c := range by[w] {
			c.Store.AnswerH = max(1, int(math.Ceil(h-0.01)))
		}
		return nil
	})
}

// jobZone is the time zone of the place of a job.
func jobZone(c *JobCard) *time.Location {
	if c.lat == nil || c.lng == nil {
		return time.UTC
	}
	return zoneAt(c.country, LatLng{*c.lat, *c.lng})
}

// zoneAt is the time zone of a place.
func zoneAt(cc string, at LatLng) *time.Location {
	loc, err := time.LoadLocation(TimezoneOf(cc, at[0], at[1]))
	if err != nil {
		return time.UTC
	}
	return loc
}

// daysAgo is how many days of the calendar lie between a moment and now,
// hireCameMost at most.
func daysAgo(now, at time.Time, loc *time.Location) int {
	day := func(t time.Time) time.Time {
		y, m, d := t.In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return min(hireCameMost, max(0, int(day(now).Sub(day(at)).Hours()/24)))
}
