package app

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// 招聘 on a map and by the day (docs/JOBS_RESEARCH_DESIGN.md §3): a store's
// jobs are one pin with the pay of the best of them for the reader, a
// person's a circle of 500 m round the point shown (the real place is never
// read here); the one-off jobs of the next days by the first of their days;
// and the jobs a customer keeps.

const (
	// jobMapCap: the jobs a map shows at most; more, and it asks to come closer
	jobMapCap = 500
	// jobPinIDs: a pin names so many of its store's jobs
	jobPinIDs = 20
	// jobAreaM is the circle a person's job is somewhere in
	jobAreaM = 500
	// jobGigsMax: the one-off jobs of a calendar
	jobGigsMax = 200
)

// JobPin is a store on the map, or a person's job.
type JobPin struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	// N: how many jobs; IDs theirs, those that fit the reader first, then
	// the newest; the title and the pay are the first one's
	N        int     `json:"n"`
	IDs      []int64 `json:"ids"`
	Title    string  `json:"title"`
	PayMin   int64   `json:"pay_min"`
	PayMax   int64   `json:"pay_max"`
	PayUnit  string  `json:"pay_unit"`
	Currency string  `json:"currency"`
	// Fit: the first one matches all of the reader's card
	Fit bool `json:"fit,omitempty"`
	// AreaM: the circle a person's job is in
	AreaM int `json:"area_m,omitempty"`
}

// JobMap is the channel's map.
type JobMap struct {
	Pins []*JobPin `json:"pins"`
	// Jobs: how many are on it; Cut: there are more, come closer
	Jobs int  `json:"jobs"`
	Cut  bool `json:"cut,omitempty"`
}

// JobsOnMap is the map of a query: what is out with its filters in the
// city's circle, or in the part of the map shown.
func (a *App) JobsOnMap(ctx context.Context, q JobQuery) (*JobMap, error) {
	q.Far = false
	look, err := a.jobLook(ctx, &q)
	if err != nil {
		return nil, err
	}
	out := &JobMap{Pins: []*JobPin{}}
	if look.area.near == nil && look.area.box == nil {
		return out, nil // nowhere to look
	}
	table, fits := jobTable, false
	if q.CustomerID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM seeker_cards WHERE customer_id=$1)`, q.CustomerID).Scan(&fits); err != nil {
			return nil, err
		}
		if fits {
			table = jobFitTable(q.CustomerID)
		}
	}
	picks, _, err := table.first(ctx, a.DB, look.area, listOrder{key: newestKey}, look.tests, false, jobMapCap+1)
	if err != nil {
		return nil, err
	}
	if len(picks) > jobMapCap {
		picks, out.Cut = picks[:jobMapCap], true
	}
	type row struct {
		branch int64
		pin    JobPin
	}
	rows := map[int64]*row{}
	if err := rowsEach(ctx, a.DB, `SELECT id, CASE WHEN poster = 'person' THEN 0 ELSE coalesce(branch_id, 0) END, title, pay_min, pay_max, pay_unit, currency
		FROM hire_posts WHERE id = ANY($1)`, []any{pickedIDs(picks)}, func(r pgx.Rows) error {
		var id int64
		x := &row{}
		if err := r.Scan(&id, &x.branch, &x.pin.Title, &x.pin.PayMin, &x.pin.PayMax, &x.pin.PayUnit, &x.pin.Currency); err != nil {
			return err
		}
		rows[id] = x
		return nil
	}); err != nil {
		return nil, err
	}
	stores := map[int64]*JobPin{}
	for _, p := range picks {
		x := rows[p.id]
		if x == nil || p.lat == 0 && p.lng == 0 {
			continue
		}
		out.Jobs++
		pin := stores[x.branch]
		if x.branch == 0 || pin == nil {
			pin = &x.pin
			pin.Lat, pin.Lng, pin.Fit = p.lat, p.lng, fits && p.aux < 2
			if x.branch == 0 {
				pin.AreaM = jobAreaM
			} else {
				stores[x.branch] = pin
			}
			out.Pins = append(out.Pins, pin)
		}
		if pin.N++; len(pin.IDs) < jobPinIDs {
			pin.IDs = append(pin.IDs, p.id)
		}
	}
	return out, nil
}

// JobsByID are the cards of jobs still out, in the order asked: a pin's of the map.
func (a *App) JobsByID(ctx context.Context, customerID int64, ids []int64, lat, lng *float64) ([]*JobCard, error) {
	if len(ids) > jobPinIDs {
		ids = ids[:jobPinIDs]
	}
	list, err := a.candidateJobs(ctx, ` AND j.id = ANY($2)`, ids)
	if err != nil {
		return nil, err
	}
	picks := make([]listPick, len(ids))
	for i, id := range ids {
		picks[i].id = id
	}
	list = inPicked(picks, list, func(c *JobCard) int64 { return c.ID })
	if at := latLngOf(lat, lng); at != nil {
		for _, c := range list {
			c.setDistance(*at)
		}
	}
	return list, a.dressForReader(ctx, customerID, list)
}

// ---- 短工日历 ----

// JobGigList is the one-off jobs of the next days: those whose next day
// comes first, first. Today is the day it is there.
type JobGigList struct {
	Today string     `json:"today"`
	Jobs  []*JobCard `json:"jobs"`
}

// JobGigs are the one-off jobs of a query still to come.
func (a *App) JobGigs(ctx context.Context, q JobQuery) (*JobGigList, error) {
	q.Far, q.Kind = false, "gig"
	look, err := a.jobLook(ctx, &q)
	if err != nil {
		return nil, err
	}
	loc := time.UTC
	switch {
	case look.city != nil:
		loc = zoneAt(look.country, *look.city.Center)
	case look.from != nil:
		loc = zoneAt("", *look.from)
	}
	out := &JobGigList{Today: time.Now().In(loc).Format(time.DateOnly), Jobs: []*JobCard{}}
	next := `(SELECT min(g->>'date') FROM jsonb_array_elements(j.gig_dates) g WHERE g->>'date' >= '` + out.Today + `')`
	t := *jobTable
	t.aux = `coalesce(` + next + `::date - date '2000-01-01', 0)::float8`
	picks, _, err := t.first(ctx, a.DB, look.area, listOrder{key: func(p *listPick) float64 { return p.aux }},
		func(arg func(any) string) string { return look.tests(arg) + ` AND ` + next + ` IS NOT NULL` }, false, jobGigsMax)
	if err != nil {
		return nil, err
	}
	if out.Jobs, err = a.jobCards(ctx, picks, look.from); err != nil {
		return nil, err
	}
	return out, a.dressForReader(ctx, q.CustomerID, out.Jobs)
}

// ---- 收藏 ----

// jobFavsMax jobs a customer keeps at a time
const jobFavsMax = 200

// FavJob keeps a job, or lets it go.
func (a *App) FavJob(ctx context.Context, customerID, id int64, on bool) error {
	if !on {
		_, err := a.DB.Exec(ctx, `DELETE FROM hire_favs WHERE post_id=$1 AND customer_id=$2`, id, customerID)
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hire_favs:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		var out, kept bool
		var n int
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hire_posts WHERE id=$1 AND status='published'),
				EXISTS (SELECT 1 FROM hire_favs WHERE post_id=$1 AND customer_id=$2), (SELECT count(*) FROM hire_favs WHERE customer_id=$2)`,
			id, customerID).Scan(&out, &kept, &n); err != nil {
			return err
		}
		switch {
		case !out:
			return errJobNotFound
		case kept:
			return nil
		case n >= jobFavsMax:
			return ErrD(http.StatusConflict, "JOB_FAVS_FULL", "you keep as many jobs as you can", map[string]any{"limit": jobFavsMax})
		}
		_, err := tx.Exec(ctx, `INSERT INTO hire_favs (post_id, customer_id) VALUES ($1, $2)`, id, customerID)
		return err
	})
}

// MyJobFavs are the jobs a customer keeps, the last kept first; those
// closed or ended say so, those taken down or deleted are left out.
func (a *App) MyJobFavs(ctx context.Context, customerID int64) ([]*JobCard, error) {
	var picks []listPick
	over := map[int64]bool{}
	if err := rowsEach(ctx, a.DB, `SELECT f.post_id, j.phase = 'open' AND j.expires_at <= now() OR NOT `+jobPosterSQL+`
		FROM hire_favs f JOIN hire_posts j ON j.id = f.post_id LEFT JOIN branches b ON b.id = j.branch_id LEFT JOIN merchants m ON m.id = b.merchant_id
			LEFT JOIN customers pc ON pc.id = j.customer_id
		WHERE f.customer_id=$1 AND j.status = 'published' ORDER BY f.created_at DESC, f.post_id DESC LIMIT $2`, []any{customerID, jobFavsMax}, func(r pgx.Rows) error {
		var p listPick
		var ended bool
		if err := r.Scan(&p.id, &ended); err != nil {
			return err
		}
		picks, over[p.id] = append(picks, p), ended
		return nil
	}); err != nil {
		return nil, err
	}
	list, err := a.jobCards(ctx, picks, nil)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.Status = ""; over[c.ID] && c.Phase == "open" {
			c.Phase = "closed"
		}
	}
	return list, a.dressForReader(ctx, customerID, list)
}
