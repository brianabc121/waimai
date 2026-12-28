package app

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Every night the orders' money is worked out again and compared with what
// is stored (docs/RECOMPUTE_DESIGN.md CF13): the orders touched in the last
// two days, and one in thirty of all the others, so that thirty nights go
// over everything. It is `make pricing-check-db` (CheckOrderMoney) run by the
// worker, and like that it only reads: an order that breaks a rule is kept in
// stored_faults, shown and told, and nobody's money is changed.

const (
	faultOrderMoney = "order_money"

	// nightHour is when a night's checks start, in Manila: before the first
	// breakfast shops of the stores' countries open.
	nightHour = 3

	orderCheckBack  = 48 * time.Hour
	orderCheckParts = 30
	// An order somebody is changing while it is read can look wrong: it is
	// said to be wrong when it is again after each of these pauses.
	orderCheckPauses = 2
	orderCheckPause  = time.Second
	// orderCheckGiveUp is how many orders in a row may fail to be read
	// before the run stops: that is the database's trouble, not theirs.
	orderCheckGiveUp = 20
	// orderFaultText is how much of an order's broken rules is kept.
	orderFaultText = 1000
	// nightFaultsKept is how many faults a run writes down: a rule that all of
	// a sudden no order follows does not give a list to go through one by one.
	// How many there were in all is noted with the run.
	nightFaultsKept = 200
)

// nightOf is when the night now belongs to started: the last 03:00 in Manila.
func nightOf(now time.Time) time.Time {
	loc, err := time.LoadLocation(geoCheckZone)
	if err != nil {
		loc = time.UTC
	}
	l := now.In(loc)
	at := time.Date(l.Year(), l.Month(), l.Day(), nightHour, 0, 0, 0, loc)
	if at.After(l) {
		at = at.AddDate(0, 0, -1)
	}
	return at
}

// nightRun is how far a nightly check is: when it last ran and how often it
// did, and whether this night's run is still to come. A night without a
// worker is made up for as soon as there is one.
type nightRun struct {
	last *time.Time
	runs int
	due  bool
}

func nightRunOf(ctx context.Context, q Querier, kind string, now time.Time) (nightRun, error) {
	var r nightRun
	err := q.QueryRow(ctx, `SELECT max(ran_at), count(*)::int FROM stored_checks WHERE kind = $1`, kind).Scan(&r.last, &r.runs)
	r.due = r.last == nil || r.last.Before(nightOf(now))
	return r, err
}

// atNight runs a night's check when it is due, on one worker at a time: the
// others find the lock taken and look again later. The lock lasts as long as
// its transaction, which works through a connection pooler too.
func (a *App) atNight(ctx context.Context, kind string, run func(context.Context, nightRun) (int, error)) (int, error) {
	// most of the times it is asked there is nothing to do
	if r, err := nightRunOf(ctx, a.DB, kind, time.Now()); err != nil || !r.due {
		return 0, err
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // it only holds the lock
	var mine bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('night:' || $1::text, 0))`, kind).Scan(&mine); err != nil || !mine {
		return 0, err
	}
	r, err := nightRunOf(ctx, tx, kind, time.Now())
	if err != nil || !r.due {
		return 0, err
	}
	return run(ctx, r)
}

// OrderMoneyDue checks the night's orders, once a night, and answers how many
// break a rule.
func (a *App) OrderMoneyDue(ctx context.Context) (int, error) {
	return a.atNight(ctx, faultOrderMoney, func(ctx context.Context, r nightRun) (int, error) {
		since := time.Now().Add(-orderCheckBack)
		if r.last != nil && r.last.Add(-time.Hour).Before(since) {
			since = r.last.Add(-time.Hour) // after nights without a worker
		}
		// the parts go by the runs, not by the date, so that a night left
		// out leaves no part of the orders out
		ids, err := a.ordersToCheck(ctx, since, r.runs%orderCheckParts)
		if err != nil {
			return 0, err
		}
		return a.RecheckOrders(ctx, ids)
	})
}

// ordersToCheck are the orders changed since a moment, one part in thirty of
// all, and those already known to break a rule.
func (a *App) ordersToCheck(ctx context.Context, since time.Time, part int) ([]int64, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM orders WHERE updated_at >= $1 OR id % $2 = $3
		UNION SELECT ref_id FROM stored_faults WHERE kind = $4 AND fixed_at IS NULL ORDER BY 1`, since, orderCheckParts, part, faultOrderMoney)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// RecheckOrders checks these orders with CheckOrderMoney, writes down which
// break a rule and tells the platform, and answers how many do. One that was
// wrong and is right now is closed. It changes nothing of any order.
func (a *App) RecheckOrders(ctx context.Context, ids []int64) (int, error) {
	bad := map[int64]string{}
	// Only the first look stops at so many in a row: the ones that could not
	// be read are looked at again side by side, and twenty that had been
	// among thousands stopped the whole run then, every night (review
	// bea0966 B58-1). They are written down as they are.
	look := func(ids []int64, giveUp bool) error {
		failed := 0
		for _, id := range ids {
			lines, err := a.CheckOrderMoney(ctx, id)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				var there bool
				if e := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id = $1)`, id).Scan(&there); e != nil {
					return e
				}
				if !there {
					delete(bad, id)
					continue
				}
				if failed++; giveUp && failed >= orderCheckGiveUp {
					return fmt.Errorf("order %d: %w", id, err)
				}
				// one order that cannot be read is something to look at, and
				// must not keep the others from being checked
				lines = []string{"查不了：" + err.Error()}
			} else {
				failed = 0
			}
			if len(lines) > 0 {
				bad[id] = truncate(strings.Join(lines, "；"), orderFaultText)
			} else {
				delete(bad, id)
			}
		}
		return nil
	}
	if err := look(ids, true); err != nil {
		return 0, wrap("check orders", err)
	}
	for i := 0; i < orderCheckPauses && len(bad) > 0; i++ {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(orderCheckPause):
		}
		again := make([]int64, 0, len(bad))
		for id := range bad {
			again = append(again, id)
		}
		slices.Sort(again)
		if err := look(again, false); err != nil {
			return 0, wrap("check orders again", err)
		}
	}
	wrong := make([]int64, 0, len(bad))
	for id := range bad {
		wrong = append(wrong, id)
	}
	slices.Sort(wrong)
	stores := map[int64]int64{}
	if err := rowsEach(ctx, a.DB, `SELECT id, branch_id FROM orders WHERE id = ANY($1)`, []any{wrong}, func(r pgx.Rows) error {
		var id, store int64
		err := r.Scan(&id, &store)
		stores[id] = store
		return err
	}); err != nil {
		return 0, err
	}
	var faults []storedFault
	for _, id := range wrong {
		faults = append(faults, storedFault{Kind: faultOrderMoney, RefID: id, ScopeID: stores[id], Live: bad[id]})
	}
	if err := a.keepNightFaults(ctx, faultOrderMoney, faults, 0, ` AND ref_id = ANY($2)`, ids); err != nil {
		return 0, err
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO stored_checks (kind, checked, wrong) VALUES ($1, $2, $3)`, faultOrderMoney, len(ids), len(faults)); err != nil {
		return 0, err
	}
	return len(faults), a.tellFaults(ctx)
}

// keepNightFaults writes down what a night's check found of a kind and closes
// what it no longer finds, among those that the condition looked picks out.
// One an administrator has seen is not raised again while it says the same;
// with a quiet time it is raised again once that is over, whatever it says.
func (a *App) keepNightFaults(ctx context.Context, kind string, found []storedFault, quiet time.Duration, looked string, args ...any) error {
	type key struct {
		ref  int64
		part string
	}
	seen, still := map[key]string{}, []string{}
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT ON (ref_id, part) ref_id, part, live FROM stored_faults
		WHERE kind = $1 AND fixed_by IS NOT NULL AND ($2 = 0 OR fixed_at > now() - make_interval(secs => $2)) ORDER BY ref_id, part, id DESC`,
		[]any{kind, quiet.Seconds()}, func(r pgx.Rows) error {
			var k key
			var live string
			err := r.Scan(&k.ref, &k.part, &live)
			seen[k] = live
			return err
		}); err != nil {
		return err
	}
	var keep []storedFault
	for _, f := range found {
		still = append(still, strconv.FormatInt(f.RefID, 10)+" "+f.Part)
		if live, ok := seen[key{f.RefID, f.Part}]; !ok || (quiet == 0 && live != f.Live) {
			keep = append(keep, f)
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE stored_faults SET fixed_at = now() WHERE kind = $1 AND fixed_at IS NULL
		AND ref_id || ' ' || part <> ALL($`+strconv.Itoa(len(args)+2)+`)`+looked, append(append([]any{kind}, args...), still)...); err != nil {
		return err
	}
	keep = keep[:min(len(keep), nightFaultsKept)]
	for _, f := range keep {
		log.Printf("night check: %s %d %s: %s", f.Kind, f.RefID, f.Part, f.Live)
	}
	return a.keepFaults(ctx, keep)
}
