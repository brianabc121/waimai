package app

// 商家拼单's saved places (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ32, SJ33,
// mockup 08): a brand saves the places it often takes runs to, picks one
// when starting a run, and prints its lasting code for the lobby
// (/go/p/<code>): who scans it sees the runs there today, or when the next
// one is, and may ask to be told when one starts. A place may have a weekly
// plan: on its days, at the hour the store set, the clock starts that day's
// run as the one who set the plan, sends it to the plan's groups and tells
// the place's watchers. A run the plan started is like any other: the store
// changes or calls it off on its page.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// runPlacesMax: a store saves so many places at most
	runPlacesMax = 50
	// runSkipsMax: a plan skips so many days ahead at most
	runSkipsMax = 60
	// runPostLead: a plan's run is sent at least so long before its deadline
	runPostLead = 10 * time.Minute
)

var (
	errRunPlaceNotFound = Err(http.StatusNotFound, "RUN_PLACE_NOT_FOUND", "the place is not there")
	errRunPlanTime      = Err(http.StatusUnprocessableEntity, "RUN_PLAN_TIME", "the plan sends the group order at least 10 minutes before its deadline, and early enough to make the goods")
)

// RunPlaceIn is a place as the store saves it (SJ3's fields).
type RunPlaceIn struct {
	BrandID int64    `json:"brand_id"`
	Name    string   `json:"name"`
	Line    string   `json:"line"`
	Lat     *float64 `json:"lat"`
	Lng     *float64 `json:"lng"`
	Shelf   string   `json:"shelf"`
}

// RunPlanRun is what a plan's runs are, besides the place and the time.
type RunPlanRun struct {
	Fee         int64            `json:"fee"`
	MinOrder    int64            `json:"min_order"`
	NeedOrders  *int             `json:"need_orders"`
	NeedAmount  *int64           `json:"need_amount"`
	MaxOrders   *int             `json:"max_orders"`
	Items       []GroupRunItemIn `json:"items"`
	Note        string           `json:"note"`
	OnPage      bool             `json:"on_page"`
	WaitMinutes int              `json:"wait_minutes"`
	Pay         string           `json:"pay"`
}

// RunPlan is a place's weekly plan (SJ33). No days: no plan.
type RunPlan struct {
	// Days: ISO weekdays, 1 = Monday
	Days []int `json:"days"`
	// Serve: the time the orders are for; CloseBefore: the deadline, so many
	// minutes before; Post: when the run is started and sent, on the store's clock
	Serve       string     `json:"serve"`
	CloseBefore int        `json:"close_before"`
	Post        string     `json:"post"`
	Groups      []int64    `json:"groups"`
	Tell        bool       `json:"tell"`
	Run         RunPlanRun `json:"run"`
	// Skips: days it is not sent (YYYY-MM-DD, the store's)
	Skips  []string `json:"skips"`
	Paused bool     `json:"paused"`
}

// RunPlace is a saved place as the store reads it.
type RunPlace struct {
	ID      int64   `json:"id"`
	BrandID int64   `json:"brand_id"`
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Line    string  `json:"line"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Shelf   string  `json:"shelf"`
	Plan    RunPlan `json:"plan"`
	// Next: when the plan's next run is for (its serve time), nil without one
	Next *time.Time `json:"next,omitempty"`
	// the last day the plan came: the run it started, or why none
	LastOn  string `json:"last_on,omitempty"`
	LastRun *int64 `json:"last_run,omitempty"`
	LastWhy string `json:"last_why,omitempty"`
	// Watchers: who asked to be told; Avg: the orders of a run there in the
	// last 4 weeks, on average (nil: no run)
	Watchers int      `json:"watchers"`
	Avg      *float64 `json:"avg,omitempty"`
	// the poster's link: <store_no>.<site domain>/go/p/<code>
	BrandName string `json:"brand_name"`
	StoreNo   int    `json:"store_no"`
	Slug      string `json:"slug"`
	Logo      string `json:"logo,omitempty"`
}

// placeRow is a place as the code reads it.
type placeRow struct {
	id, branchID, brandID int64
	code, name, line      string
	lat, lng              float64
	shelf                 string
	days                  []int
	serve, post           string
	closeBefore           int
	groups                []int64
	tell                  bool
	run                   RunPlanRun
	skips                 []time.Time
	paused                bool
	next                  *time.Time
	by                    *int64
	lastOn                *time.Time
	lastRun               *int64
	lastWhy               string
}

const placeCols = `id, branch_id, brand_id, code, name, line, lat, lng, shelf, plan_days, plan_serve, plan_close_before, plan_post,
	plan_groups, plan_tell, plan_run, plan_skips, plan_paused, plan_next, plan_by, plan_last_on, plan_last_run, plan_last_why`

func scanPlace(row pgx.Row) (*placeRow, error) {
	var p placeRow
	var run []byte
	err := row.Scan(&p.id, &p.branchID, &p.brandID, &p.code, &p.name, &p.line, &p.lat, &p.lng, &p.shelf, &p.days, &p.serve,
		&p.closeBefore, &p.post, &p.groups, &p.tell, &run, &p.skips, &p.paused, &p.next, &p.by, &p.lastOn, &p.lastRun, &p.lastWhy)
	if isNoRows(err) {
		return nil, errRunPlaceNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(run, &p.run)
	if p.run.Items == nil {
		p.run.Items = []GroupRunItemIn{}
	}
	return &p, nil
}

// storePlace is a place of the store that this one of its staff may work on.
func storePlace(ctx context.Context, q Querier, branchID, id int64, u *User, lock bool) (*placeRow, error) {
	sql := `SELECT ` + placeCols + ` FROM group_run_places WHERE id=$1 AND branch_id=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	p, err := scanPlace(q.QueryRow(ctx, sql, id, branchID))
	if err != nil {
		return nil, err
	}
	if groupMayUse(u, branchID, p.brandID) != nil {
		return nil, errRunPlaceNotFound
	}
	return p, nil
}

// clockAt is the minutes of the day of "HH:MM".
func clockAt(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// planAt is a time of the day d on the store's clock.
func planAt(d time.Time, hm string, loc *time.Location) time.Time {
	m, _ := clockAt(hm)
	return time.Date(d.Year(), d.Month(), d.Day(), m/60, m%60, 0, 0, loc)
}

// nextPlanAt is the first time after `after` the plan sends a run: on one of
// its days, not one it skips. nil: none (no days).
func nextPlanAt(after time.Time, loc *time.Location, post string, days []int, skips []time.Time) *time.Time {
	if len(days) == 0 {
		return nil
	}
	l := after.In(loc)
	// far enough for skips that all fall on the plan's one weekday: with fewer
	// days it had no next one, and stopped for good (review d70f746 B43-12)
	for i := 0; i <= 7*(len(skips)+1); i++ {
		d := l.AddDate(0, 0, i)
		t := planAt(d, post, loc)
		if !t.After(after) || !slices.Contains(days, isoWeekday(t)) {
			continue
		}
		if slices.ContainsFunc(skips, func(s time.Time) bool { return s.Year() == t.Year() && s.YearDay() == t.YearDay() }) {
			continue
		}
		return &t
	}
	return nil
}

// cleanPlace checks a place as the store wrote it.
func (a *App) cleanPlace(ctx context.Context, in *RunPlaceIn) error {
	in.Name, in.Line, in.Shelf = strings.TrimSpace(in.Name), strings.TrimSpace(in.Line), strings.TrimSpace(in.Shelf)
	n := utf8.RuneCountInString
	if in.Name == "" || n(in.Name) > runPlaceNameMax {
		return ErrValidation("the place's name is 1 to 30 characters")
	}
	if in.Lat == nil || in.Lng == nil || *in.Lat < -90 || *in.Lat > 90 || *in.Lng < -180 || *in.Lng > 180 {
		return ErrValidation("put the place on the map")
	}
	if n(in.Line) > runPlaceLineMax || n(in.Shelf) > runShelfMax {
		return ErrValidation("the address is at most 300 characters, where food is left at most 50")
	}
	for _, s := range []string{in.Name, in.Shelf} {
		if err := a.groupTextOK(ctx, s, runPlaceLineMax); err != nil {
			return err
		}
	}
	return nil
}

// newPlaceCode is a place's lasting code: one no other place has.
func newPlaceCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		c := newGoCode()
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_run_places WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

// SaveRunPlace saves a place of one of the store's brands (SJ32): a new one
// when id is 0. A place keeps its code and its brand.
func (a *App) SaveRunPlace(ctx context.Context, branchID, id int64, u *User, in RunPlaceIn) (*RunPlace, error) {
	if err := a.cleanPlace(ctx, &in); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			p, err := storePlace(ctx, tx, branchID, id, u, true)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE group_run_places SET name=$2, line=$3, lat=$4, lng=$5, shelf=$6, updated_at=now() WHERE id=$1`,
				p.id, in.Name, in.Line, *in.Lat, *in.Lng, in.Shelf); err != nil {
				return err
			}
			return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.place_saved", map[string]any{"place_id": p.id})
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		br, err := loadBrand(ctx, tx, branchID, in.BrandID)
		if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, br.ID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM group_run_places WHERE branch_id=$1`, branchID).Scan(&n); err != nil {
			return err
		}
		if n >= runPlacesMax {
			return ErrD(http.StatusConflict, "RUN_PLACES_MANY", "a store saves 50 places at most", map[string]any{"limit": runPlacesMax})
		}
		code, err := newPlaceCode(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO group_run_places (branch_id, brand_id, code, name, line, lat, lng, shelf)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, branchID, br.ID, code, in.Name, in.Line, *in.Lat, *in.Lng, in.Shelf).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.place_saved", map[string]any{"place_id": id, "new": true})
	})
	if err != nil {
		return nil, err
	}
	return a.runPlaceOf(ctx, branchID, id)
}

// RemoveRunPlace takes a place away: its code no longer leads anywhere, its
// plan stops and its watchers are forgotten; its runs stay as they were.
func (a *App) RemoveRunPlace(ctx context.Context, branchID, id int64, u *User) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := storePlace(ctx, tx, branchID, id, u, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM group_run_places WHERE id=$1`, p.id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.place_removed", map[string]any{"place_id": p.id, "name": p.name})
	})
}

// SaveRunPlan sets a place's weekly plan (SJ33). Its runs are checked as
// the store would start them by hand (cleanRun), all but the time, which
// is checked when each is started; they are started and sent as u. A plan
// is stopped (paused, or without a day) whatever it says: one that no longer
// checks out (the last pay code taken down, no more delivering) keeps the
// rest as it was (review d70f746 B43-11).
func (a *App) SaveRunPlan(ctx context.Context, branchID, id int64, u *User, in RunPlan) (*RunPlace, error) {
	if u == nil {
		return nil, ErrNotFound
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
		if err != nil {
			return err
		}
		p, err := storePlace(ctx, tx, branchID, id, u, true)
		if err != nil {
			return err
		}
		days := []int{}
		for _, d := range in.Days {
			if d < 1 || d > 7 {
				return ErrValidation("days are 1 (Monday) to 7 (Sunday)")
			}
			if !slices.Contains(days, d) {
				days = append(days, d)
			}
		}
		slices.Sort(days)
		in.Days = days
		run, skips, err := a.cleanRunPlan(ctx, tx, b, p, &in)
		var no *Error
		switch {
		case err == nil:
			var next *time.Time
			if !in.Paused {
				next = nextPlanAt(time.Now(), b.location(), in.Post, days, skips)
			}
			if _, err := tx.Exec(ctx, `UPDATE group_run_places SET plan_days=$2, plan_serve=$3, plan_close_before=$4, plan_post=$5, plan_groups=$6,
					plan_tell=$7, plan_run=$8, plan_skips=$9, plan_paused=$10, plan_next=$11, plan_by=$12, updated_at=now() WHERE id=$1`,
				p.id, days, in.Serve, in.CloseBefore, in.Post, in.Groups, in.Tell, run, skips, in.Paused, next, u.ID); err != nil {
				return err
			}
		case errors.As(err, &no) && (in.Paused || len(days) == 0):
			if _, err := tx.Exec(ctx, `UPDATE group_run_places SET plan_days=$2, plan_paused=$3, plan_next=NULL, plan_by=$4, updated_at=now()
				WHERE id=$1`, p.id, days, in.Paused, u.ID); err != nil {
				return err
			}
		default:
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.plan_saved", map[string]any{"place_id": p.id, "days": days, "paused": in.Paused})
	})
	if err != nil {
		return nil, err
	}
	return a.runPlaceOf(ctx, branchID, id)
}

// cleanRunPlan checks what a plan of place p says, its days aside: the
// times, the groups it goes to (in.Groups), the run it starts, and the days
// it skips, those still to come.
func (a *App) cleanRunPlan(ctx context.Context, tx pgx.Tx, b *Branch, p *placeRow, in *RunPlan) (run []byte, skips []time.Time, err error) {
	br, err := loadBrand(ctx, tx, b.ID, p.brandID)
	if err != nil {
		return nil, nil, err
	}
	if in.Serve == "" {
		in.Serve = "12:00"
	}
	if in.Post == "" {
		in.Post = "09:00"
	}
	if in.CloseBefore == 0 {
		in.CloseBefore = int(runCloseDefault / time.Minute)
	}
	serve, ok1 := clockAt(in.Serve)
	post, ok2 := clockAt(in.Post)
	if !ok1 || !ok2 {
		return nil, nil, ErrValidation("times are HH:MM")
	}
	if in.CloseBefore < int(runCloseLead/time.Minute) || in.CloseBefore > 720 {
		return nil, nil, Err(http.StatusUnprocessableEntity, "RUN_TIME", "the deadline is at least 20 minutes before the time")
	}
	if serve-in.CloseBefore < post+int(runPostLead/time.Minute) || serve < post+b.PrepMinutes {
		return nil, nil, errRunPlanTime
	}
	// the groups: the brand's, still there. One the plan had that closed
	// since is taken off it, as the page has no box to take it off with
	// (review d70f746 B43-17)
	in.Groups = uniqIDs(in.Groups)
	if len(in.Groups) > 0 {
		rows, err := tx.Query(ctx, `SELECT id FROM chat_groups WHERE id = ANY($1) AND branch_id=$2 AND brand_id=$3 AND status='active' AND meetup_id IS NULL`,
			in.Groups, b.ID, br.ID)
		if err != nil {
			return nil, nil, err
		}
		mine, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, nil, err
		}
		gone := func(g int64) bool { return !slices.Contains(mine, g) }
		if slices.ContainsFunc(in.Groups, func(g int64) bool { return gone(g) && !slices.Contains(p.groups, g) }) {
			return nil, nil, ErrValidation("a group is not the brand's")
		}
		in.Groups = slices.DeleteFunc(in.Groups, gone)
	}
	// a run is an offer to a fan group, and none goes out at night: the plan
	// would start its run each day and never send it (review d70f746 B43-22)
	if len(in.Groups) > 0 && len(in.Days) > 0 && !in.Paused {
		rules, err := a.groupRules(ctx)
		if err != nil {
			return nil, nil, err
		}
		if inQuiet(post/60, rules.QuietFrom, rules.QuietTo) {
			return nil, nil, errSchedule("SCHEDULE_QUIET", "no offers at night", map[string]any{"from": rules.QuietFrom, "to": rules.QuietTo})
		}
	}
	// the run, as the store would start it by hand; the time is checked each day
	if len(in.Days) > 0 {
		if err := runBrandOK(br); err != nil {
			return nil, nil, err
		}
	}
	day := time.Now().In(b.location())
	at := planAt(day, in.Serve, b.location())
	closes := at.Add(-time.Duration(in.CloseBefore) * time.Minute)
	r := in.Run
	ri := GroupRunIn{BrandID: br.ID, Mode: "drop", PlaceName: p.name, PlaceLine: p.line, PlaceLat: &p.lat, PlaceLng: &p.lng,
		PlaceShelf: p.shelf, ServeAt: at, ClosesAt: &closes, Fee: r.Fee, MinOrder: r.MinOrder, NeedOrders: r.NeedOrders,
		NeedAmount: r.NeedAmount, MaxOrders: r.MaxOrders, Items: r.Items, Note: r.Note, OnPage: r.OnPage, WaitMinutes: r.WaitMinutes, Pay: r.Pay}
	same := &runRow{serveAt: at.UTC().Truncate(time.Minute), closesAt: closes.UTC().Truncate(time.Minute)}
	if err := a.cleanRun(ctx, tx, b, &ri, same, time.Now()); err != nil {
		return nil, nil, err
	}
	if ri.Items == nil {
		ri.Items = []GroupRunItemIn{}
	}
	run, _ = json.Marshal(RunPlanRun{Fee: ri.Fee, MinOrder: ri.MinOrder, NeedOrders: ri.NeedOrders, NeedAmount: ri.NeedAmount,
		MaxOrders: ri.MaxOrders, Items: ri.Items, Note: ri.Note, OnPage: ri.OnPage, WaitMinutes: ri.WaitMinutes, Pay: ri.Pay})
	// the days skipped: those still to come
	today := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	skips = []time.Time{}
	for _, s := range in.Skips {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil, nil, ErrValidation("a day skipped is YYYY-MM-DD")
		}
		if !d.Before(today) && !slices.ContainsFunc(skips, d.Equal) {
			skips = append(skips, d)
		}
	}
	if len(skips) > runSkipsMax {
		return nil, nil, ErrValidation("a plan skips 60 days at most")
	}
	slices.SortFunc(skips, func(x, y time.Time) int { return x.Compare(y) })
	return run, skips, nil
}

// RunPlaces are the store's places of the brands this one of its staff works on.
func (a *App) RunPlaces(ctx context.Context, branchID int64, u *User) ([]*RunPlace, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, brand_id FROM group_run_places WHERE branch_id=$1 ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	type ib struct{ id, brand int64 }
	ids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ib, error) {
		var x ib
		return x, r.Scan(&x.id, &x.brand)
	})
	if err != nil {
		return nil, err
	}
	out := []*RunPlace{}
	for _, x := range ids {
		if groupMayUse(u, branchID, x.brand) != nil {
			continue
		}
		p, err := a.runPlaceOf(ctx, branchID, x.id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// runPlaceOf is one place of the store as it reads it.
func (a *App) runPlaceOf(ctx context.Context, branchID, id int64) (*RunPlace, error) {
	p, err := storePlace(ctx, a.DB, branchID, id, nil, false)
	if err != nil {
		return nil, err
	}
	var tz string
	v := &RunPlace{ID: p.id, BrandID: p.brandID, Code: p.code, Name: p.name, Line: p.line, Lat: p.lat, Lng: p.lng, Shelf: p.shelf,
		LastRun: p.lastRun, LastWhy: p.lastWhy,
		Plan: RunPlan{Days: p.days, Serve: p.serve, CloseBefore: p.closeBefore, Post: p.post, Groups: p.groups, Tell: p.tell, Run: p.run,
			Skips: []string{}, Paused: p.paused}}
	for _, s := range p.skips {
		v.Plan.Skips = append(v.Plan.Skips, s.Format("2006-01-02"))
	}
	if p.lastOn != nil {
		v.LastOn = p.lastOn.Format("2006-01-02")
	}
	if err := a.DB.QueryRow(ctx, `SELECT b.timezone, br.name, br.store_no, br.slug, COALESCE(NULLIF(br.logo_url, ''), b.logo_url),
			(SELECT count(*)::int FROM group_run_watchers w WHERE w.place_id=$3)
		FROM branches b JOIN brands br ON br.id=$2 AND br.branch_id=b.id WHERE b.id=$1`, branchID, p.brandID, p.id).Scan(
		&tz, &v.BrandName, &v.StoreNo, &v.Slug, &v.Logo, &v.Watchers); err != nil {
		return nil, err
	}
	// the orders of its runs of the last 4 weeks that went ahead, a run on average
	if err := a.DB.QueryRow(ctx, `SELECT avg(n)::float8 FROM (SELECT (SELECT count(*) FROM orders o WHERE o.group_run_id = r.id
			AND o.acceptance_status IN ('pending', 'accepted')) AS n
		FROM group_runs r WHERE r.place_id=$1 AND r.status IN ('closed', 'done') AND r.serve_at > now() - interval '28 days') x`, p.id).Scan(&v.Avg); err != nil {
		return nil, err
	}
	if p.next != nil {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		at := planAt(p.next.In(loc), p.serve, loc)
		v.Next = &at
	}
	return v, nil
}

// placeForRun is the saved place a run is started at: of the store and of a
// brand the staff works on (u nil: the plan's own clock).
func placeForRun(ctx context.Context, q Querier, branchID int64, u *User, in *GroupRunIn) error {
	p, err := storePlace(ctx, q, branchID, in.PlaceID, u, false)
	if err != nil {
		return err
	}
	if in.Mode != "drop" {
		return ErrValidation("a saved place is for a group order taken to one place")
	}
	in.BrandID = p.brandID
	in.PlaceName, in.PlaceLine, in.PlaceShelf = p.name, p.line, p.shelf
	lat, lng := p.lat, p.lng
	in.PlaceLat, in.PlaceLng = &lat, &lng
	return nil
}

// tellPlaceWatchers leaves a note to each who asked to be told of the
// place's runs (SJ32), and their phones are told after the run commits.
func tellPlaceWatchers(ctx context.Context, tx pgx.Tx, runID, placeID int64) error {
	var place, brand, code, tz string
	var serve, closes time.Time
	if err := tx.QueryRow(ctx, `SELECT r.place_name, br.name, r.code, b.timezone, r.serve_at, r.closes_at
		FROM group_runs r JOIN brands br ON br.id = r.brand_id JOIN branches b ON b.id = r.branch_id WHERE r.id=$1`, runID).Scan(
		&place, &brand, &code, &tz, &serve, &closes); err != nil {
		return err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	day, at, by := serve.In(loc).Format("01-02"), serve.In(loc).Format("15:04"), closes.In(loc).Format("15:04")
	// the whole date: the page writes it the reader's way (review d70f746 F17-5: it read "Invalid Date")
	args, _ := json.Marshal(map[string]string{"place": place, "brand": brand, "day": serve.In(loc).Format(time.DateOnly), "time": at, "closes": by})
	// and their inboxes hear of it (tellID)
	var told int
	err = tx.QueryRow(ctx, `WITH i AS (INSERT INTO customer_messages (customer_id, kind, title, title_en, body, body_en, link, msg_key, msg_args)
		SELECT w.customer_id, 'community', $2, $3, $4, $5, $6, 'run.place', $7 FROM group_run_watchers w WHERE w.place_id=$1 RETURNING customer_id)
		SELECT count(pg_notify($8, json_build_object('c', i.customer_id, 'k', $9::text)::text)) FROM i`, placeID,
		fmt.Sprintf("%s 有拼单了：%s %s 送到", place, day, at), fmt.Sprintf("Group order to %s: %s %s", place, day, at),
		fmt.Sprintf("%s · %s 截单", brand, by), fmt.Sprintf("%s · orders close %s", brand, by), "/go/"+code, args, NotifyChannel, InboxNotices).Scan(&told)
	if err != nil {
		return err
	}
	if told == 0 {
		return nil
	}
	return enqueue(ctx, tx, "run_place_push", runPlacePushJob{RunID: runID, PlaceID: placeID})
}

type runPlacePushJob struct {
	RunID   int64 `json:"run_id"`
	PlaceID int64 `json:"place_id"`
}

// runRunPlacePush tells the watchers' phones of a run at their place. A
// phone that fails is passed over: the note is in their messages already.
func (a *App) runRunPlacePush(ctx context.Context, p runPlacePushJob) error {
	var place, brand, code, tz string
	var serve time.Time
	err := a.DB.QueryRow(ctx, `SELECT r.place_name, br.name, r.code, b.timezone, r.serve_at
		FROM group_runs r JOIN brands br ON br.id = r.brand_id JOIN branches b ON b.id = r.branch_id WHERE r.id=$1 AND r.status='open'`,
		p.RunID).Scan(&place, &brand, &code, &tz, &serve)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	rows, err := a.DB.Query(ctx, `SELECT customer_id FROM group_run_watchers WHERE place_id=$1 ORDER BY customer_id`, p.PlaceID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, c := range ids {
		if err := a.pushCustomer(ctx, c, PushMessage{TitleKey: "sys.push.run.place", Args: []string{"place", place, "time", serve.In(loc).Format("15:04")},
			Body: brand, Tag: "run-" + code, URL: "/go/" + code}); err != nil {
			log.Printf("group runs: telling customer %d of run %d: %v", c, p.RunID, err)
		}
	}
	return nil
}

// runPlacePlans starts the runs of the plans whose hour came (SJ33), one
// transaction each. It returns how many it started.
func (a *App) runPlacePlans(ctx context.Context) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM group_run_places WHERE plan_next <= now() ORDER BY plan_next LIMIT $1`, runsPerTick)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, id := range ids {
		made, err := a.runPlan(ctx, id)
		if made {
			n++
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("plan of place %d: %w", id, err))
		}
	}
	return n, errors.Join(errs...)
}

// runPlan starts one plan's run of the day. The plan moves to its next day
// first, so that a day that fails is not tried again and again; the place
// keeps why it was not started.
func (a *App) runPlan(ctx context.Context, id int64) (bool, error) {
	var p *placeRow
	var b *Branch
	var due time.Time
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		p, err = scanPlace(tx.QueryRow(ctx, `SELECT `+placeCols+` FROM group_run_places WHERE id=$1 AND plan_next <= now() FOR UPDATE SKIP LOCKED`, id))
		if err == errRunPlaceNotFound {
			p = nil
			return nil
		} else if err != nil {
			return err
		}
		if b, err = scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, p.branchID)); err != nil {
			return err
		}
		due = *p.next
		next := nextPlanAt(time.Now(), b.location(), p.post, p.days, p.skips)
		_, err = tx.Exec(ctx, `UPDATE group_run_places SET plan_next=$2, plan_last_on=$3, plan_last_run=NULL, plan_last_why='' WHERE id=$1`,
			id, next, due.In(b.location()).Format("2006-01-02"))
		return err
	})
	if err != nil || p == nil {
		return false, err
	}
	why, runID, err := a.startPlanRun(ctx, p, b, due)
	if _, e := a.DB.Exec(ctx, `UPDATE group_run_places SET plan_last_run=$2, plan_last_why=$3 WHERE id=$1`, id, runID, why); e != nil && err == nil {
		err = e
	}
	return runID != nil, err
}

// startPlanRun starts the run of a plan's day as the one who set the plan,
// and sends it to the plan's groups. why says why not, or what was not done.
func (a *App) startPlanRun(ctx context.Context, p *placeRow, b *Branch, due time.Time) (string, *int64, error) {
	if time.Since(due) > scheduleLate {
		return "late", nil, nil
	}
	var u *User
	if p.by != nil {
		var err error
		if u, err = a.loadUser(ctx, *p.by); err != nil && err != ErrNotFound {
			return "error", nil, err
		}
	}
	// who may no longer run group orders sets none off either (review d70f746
	// B43-18)
	if u == nil || !u.MayUseBrand(p.branchID, p.brandID) || !u.Can(p.branchID, PermGroupManage) {
		return "sender_gone", nil, nil
	}
	// a store paused, not opened, or that may only look for what it owes the
	// platform starts nothing by itself (as a scheduled send, groups_plan.go)
	var closed bool
	if err := a.DB.QueryRow(ctx, `SELECT paused OR opened_at IS NULL OR fee_locked(merchant_id) IS NOT NULL FROM branches WHERE id=$1`,
		p.branchID).Scan(&closed); err != nil {
		return "error", nil, err
	}
	if closed {
		return "closed", nil, nil
	}
	loc := b.location()
	at := planAt(due.In(loc), p.serve, loc)
	closes := at.Add(-time.Duration(p.closeBefore) * time.Minute)
	r := p.run
	day := due.In(loc).Format("2006-01-02")
	in := GroupRunIn{PlaceID: p.id, Mode: "drop", ServeAt: at, ClosesAt: &closes, Fee: r.Fee, MinOrder: r.MinOrder, NeedOrders: r.NeedOrders,
		NeedAmount: r.NeedAmount, MaxOrders: r.MaxOrders, Items: r.Items, Note: r.Note, OnPage: r.OnPage, WaitMinutes: r.WaitMinutes,
		Pay: r.Pay, Tell: p.tell, Key: fmt.Sprintf("plan-%d-%s", p.id, day), planDay: day}
	run, err := a.StartGroupRun(ctx, p.branchID, u, in)
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			return "error", nil, err
		}
		switch e.Code {
		case "RUN_SAME":
			return "same", nil, nil
		case "SCHEDULE_INVALID", "SERVICE_UNAVAILABLE":
			return "closed", nil, nil
		case "RUN_MANY":
			return "many", nil, nil
		case "RUN_TIME":
			// so late that its deadline has passed
			return "late", nil, nil
		}
		log.Printf("group runs: plan of place %d on %s: %v", p.id, day, err)
		return "error", nil, nil
	}
	id := run.ID
	if len(p.groups) == 0 {
		return "", &id, nil
	}
	if _, err := a.SendGroupPerk(ctx, p.branchID, u, GroupPerkIn{Kind: "run", BrandID: p.brandID, GroupIDs: p.groups, RunID: id,
		Key: fmt.Sprintf("plan-run-%d", id), skipBlocked: true}); err != nil {
		var e *Error
		if !errors.As(err, &e) {
			return "not_sent", &id, err
		}
		log.Printf("group runs: plan of place %d on %s, to the groups: %v", p.id, day, err)
		return "not_sent", &id, nil
	}
	return "", &id, nil
}

// RunPlacePublic is a place's code as anyone who scans it reads it (SJ32):
// the brand, the place's name, its runs still taking orders and when the
// plan's next one is. Never the place's address or its shelf.
type RunPlacePublic struct {
	Code     string          `json:"code"`
	Name     string          `json:"name"`
	Store    string          `json:"store"`
	Slug     string          `json:"slug"`
	StoreNo  int             `json:"store_no"`
	Logo     string          `json:"logo,omitempty"`
	Currency string          `json:"currency"`
	Timezone string          `json:"timezone"`
	Runs     []StoreRunStrip `json:"runs"`
	// Days and Next: the plan's days, and when its next run is for
	Days     []int      `json:"days"`
	Next     *time.Time `json:"next,omitempty"`
	Watching bool       `json:"watching"`
	Watchers int        `json:"watchers"`
}

// runPlaceCode is a place's code as it was typed off a poster: a phone's
// keyboard makes its first letter a capital (review d70f746 B43-30).
func runPlaceCode(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// RunPlaceByCode is a place's page; customerID 0 when not signed in.
func (a *App) RunPlaceByCode(ctx context.Context, code string, customerID int64) (*RunPlacePublic, error) {
	p, err := scanPlace(a.DB.QueryRow(ctx, `SELECT `+placeCols+` FROM group_run_places WHERE code=$1`, runPlaceCode(code)))
	if err != nil {
		return nil, err
	}
	v := &RunPlacePublic{Code: p.code, Name: p.name, Runs: []StoreRunStrip{}, Days: []int{}}
	if err := a.DB.QueryRow(ctx, `SELECT br.name, br.slug, br.store_no, COALESCE(NULLIF(br.logo_url, ''), b.logo_url), b.currency, b.timezone,
			EXISTS (SELECT 1 FROM group_run_watchers w WHERE w.place_id=$3 AND w.customer_id=$4),
			(SELECT count(*)::int FROM group_run_watchers w WHERE w.place_id=$3)
		FROM branches b JOIN brands br ON br.id=$2 AND br.branch_id=b.id WHERE b.id=$1 AND br.status='active'`, p.branchID, p.brandID, p.id, customerID).Scan(
		&v.Store, &v.Slug, &v.StoreNo, &v.Logo, &v.Currency, &v.Timezone, &v.Watching, &v.Watchers); err != nil {
		if isNoRows(err) {
			return nil, errRunPlaceNotFound
		}
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT code, mode, place_name, serve_at, closes_at, fee FROM group_runs
		WHERE place_id=$1 AND status='open' AND closes_at > now() ORDER BY serve_at, id LIMIT $2`, p.id, storeRunsShown)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x StoreRunStrip
		if err := rows.Scan(&x.Code, &x.Mode, &x.PlaceName, &x.ServeAt, &x.ClosesAt, &x.Fee); err != nil {
			return nil, err
		}
		v.Runs = append(v.Runs, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if p.next != nil {
		loc, err := time.LoadLocation(v.Timezone)
		if err != nil {
			loc = time.UTC
		}
		at := planAt(p.next.In(loc), p.serve, loc)
		v.Next, v.Days = &at, p.days
	}
	return v, nil
}

// WatchRunPlace is a customer asking to be told when a run at the place
// starts, or no longer (SJ32). It says whether they are told now.
func (a *App) WatchRunPlace(ctx context.Context, code string, customerID int64, on bool) (bool, error) {
	var id int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM group_run_places WHERE code=$1`, runPlaceCode(code)).Scan(&id); err != nil {
		if isNoRows(err) {
			return false, errRunPlaceNotFound
		}
		return false, err
	}
	var err error
	if on {
		_, err = a.DB.Exec(ctx, `INSERT INTO group_run_watchers (place_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, customerID)
	} else {
		_, err = a.DB.Exec(ctx, `DELETE FROM group_run_watchers WHERE place_id=$1 AND customer_id=$2`, id, customerID)
	}
	return on, err
}
