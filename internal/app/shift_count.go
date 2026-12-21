package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Counting the drawer at the end of a shift (docs/SHIFT_DESIGN.md §5.5).
// Nobody has to: a shift that was not counted takes payments like any other
// and locks nothing. A count is a note beside the figures; it changes no
// order and books nothing. Counting again is a correction, kept in the
// audit log.

var errShiftCounted = Err(http.StatusForbidden, "SHIFT_COUNTED", "this shift was counted already; a correction needs the reconciliation permission")

// ShiftCountSum is the counts of one day's shifts added up.
type ShiftCountSum struct {
	Shifts   int   `json:"shifts"`
	Expected int64 `json:"expected"`
	Counted  int64 `json:"counted"`
}

func shiftCountSum(ctx context.Context, q Querier, branchID int64, day string) (*ShiftCountSum, error) {
	var s ShiftCountSum
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(expected), 0), COALESCE(sum(counted), 0) FROM cash_counts
		WHERE branch_id=$1 AND day=$2::date AND shift_def_id IS NOT NULL`, branchID, day).Scan(&s.Shifts, &s.Expected, &s.Counted); err != nil {
		return nil, err
	}
	if s.Shifts == 0 {
		return nil, nil
	}
	return &s, nil
}

// shiftCounts returns the counts of a shift day, by shift.
func shiftCounts(ctx context.Context, q Querier, branchID int64, day string) (map[int64]*CashCount, error) {
	rows, err := q.Query(ctx, `SELECT k.shift_def_id, to_char(k.day, 'YYYY-MM-DD'), k.expected, k.counted, k.note,
			COALESCE(u.display_name, ''), k.created_at, k.corrections
		FROM cash_counts k LEFT JOIN users u ON u.id = k.counted_by
		WHERE k.branch_id=$1 AND k.day=$2::date AND k.shift_def_id IS NOT NULL`, branchID, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*CashCount{}
	for rows.Next() {
		var id int64
		var c CashCount
		if err := rows.Scan(&id, &c.Day, &c.Expected, &c.Counted, &c.Note, &c.CountedBy, &c.At, &c.Corrections); err != nil {
			return nil, err
		}
		out[id] = &c
	}
	return out, rows.Err()
}

// ShiftCountShift is one shift on the counting sheet.
type ShiftCountShift struct {
	ID    int64     `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
	Start string    `json:"start"`
	End   string    `json:"end"`
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	// Started: a shift that has not begun cannot be counted. Running: it has
	// not ended, so what the drawer should hold still moves.
	Started bool `json:"started"`
	Running bool `json:"running"`
	// Expected is what the drawer should hold for the shift as of now: cash
	// taken at the store and handed in by riders, less cash given back.
	Expected int64      `json:"expected"`
	Count    *CashCount `json:"count"`
}

// ShiftCountSheet is the counting sheet of one shift day.
type ShiftCountSheet struct {
	Day      string            `json:"day"`
	Timezone string            `json:"timezone"`
	Currency string            `json:"currency"`
	Shifts   []ShiftCountShift `json:"shifts"`
	// Failed are the deliveries that failed and wait for the store now, to
	// hand over with the shift (docs/DELIVERY_FAIL_DESIGN.md §4.3, Q6).
	Failed []FailedOpen `json:"failed"`
}

// ShiftCountSheet lists a shift day's shifts with what each drawer should
// hold and its count. An empty day is the running shift day.
func (a *App) ShiftCountSheet(ctx context.Context, branchID int64, day string) (*ShiftCountSheet, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &ShiftCountSheet{Day: day, Timezone: b.Timezone, Currency: b.Currency, Shifts: []ShiftCountShift{}}
	if out.Failed, err = failedOpen(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if day == "" {
		var d *string
		if err := a.DB.QueryRow(ctx, `SELECT to_char(s.shift_day, 'YYYY-MM-DD') FROM work_shift_at($1, now()) s`, branchID).Scan(&d); err != nil {
			return nil, err
		}
		if d == nil {
			return out, nil
		}
		out.Day = *d
	} else if err := billDays(day, day); err != nil {
		return nil, err
	}
	_, p, _, err := workShiftPlanOn(ctx, a.DB, branchID, out.Day)
	if err != nil || p == nil || !p.Enabled {
		return out, err
	}
	counts, err := shiftCounts(ctx, a.DB, branchID, out.Day)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	d, _ := time.ParseInLocation("2006-01-02", out.Day, loc)
	ds := hhmmMin(p.DayStart)
	now := time.Now()
	for _, s := range p.Shifts {
		x := ShiftCountShift{ID: s.ID, Name: s.Name, Color: s.Color, Start: s.Start, End: s.End,
			From: time.Date(d.Year(), d.Month(), d.Day(), 0, ds+s.StartOff, 0, 0, loc),
			To:   time.Date(d.Year(), d.Month(), d.Day(), 0, ds+s.EndOff, 0, 0, loc), Count: counts[s.ID]}
		x.Started, x.Running = !now.Before(x.From), now.Before(x.To)
		if x.Started {
			r, err := a.reconcile(ctx, branchID, nil, reconWin{from: out.Day, to: out.Day, shift: true, def: s.ID})
			if err != nil {
				return nil, err
			}
			x.Expected = r.Cash.Expected
		}
		out.Shifts = append(out.Shifts, x)
	}
	return out, nil
}

// SaveShiftCount records the cash counted at the end of a shift. What the
// drawer should hold is worked out again now. A shift that was counted
// already is only counted again by someone who may correct.
func (a *App) SaveShiftCount(ctx context.Context, branchID int64, day string, shiftID, counted int64, note string, mayCorrect bool, actor Actor) (*CashCount, error) {
	if err := billDays(day, day); err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	if counted < 0 || len([]rune(note)) > 200 {
		return nil, ErrValidation("invalid count")
	}
	sheet, err := a.ShiftCountSheet(ctx, branchID, day)
	if err != nil {
		return nil, err
	}
	var sh *ShiftCountShift
	for i := range sheet.Shifts {
		if sheet.Shifts[i].ID == shiftID {
			sh = &sheet.Shifts[i]
		}
	}
	switch {
	case sh == nil:
		return nil, ErrValidation("no such shift on that day")
	case !sh.Started:
		return nil, ErrValidation("the shift has not started")
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// two first counts of one shift at once: the second waits here and
		// then finds the first (review 58fcf7d L16), instead of failing on
		// the row the first one wrote
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cash_count:' || $1::bigint || ':' || $2::text || ':' || $3::bigint, 0))`,
			branchID, day, shiftID); err != nil {
			return err
		}
		var oldExpected, oldCounted int64
		var oldNote string
		err := tx.QueryRow(ctx, `SELECT expected, counted, note FROM cash_counts
			WHERE branch_id=$1 AND day=$2::date AND shift_def_id=$3 FOR UPDATE`, branchID, day, shiftID).Scan(&oldExpected, &oldCounted, &oldNote)
		switch {
		case isNoRows(err):
			if _, err := tx.Exec(ctx, `INSERT INTO cash_counts (branch_id, day, shift_def_id, expected, counted, note, counted_by)
				VALUES ($1, $2::date, $3, $4, $5, $6, $7)`, branchID, day, shiftID, sh.Expected, counted, note, by); err != nil {
				return err
			}
			return audit(ctx, tx, branchID, 0, actor, "cash.shift_counted", map[string]any{"day": day, "shift_id": shiftID,
				"shift": sh.Name, "expected": sh.Expected, "counted": counted, "note": note})
		case err != nil:
			return err
		case !mayCorrect:
			return errShiftCounted
		}
		if _, err := tx.Exec(ctx, `UPDATE cash_counts SET expected=$4, counted=$5, note=$6, counted_by=$7, created_at=now(),
			corrections = corrections + 1 WHERE branch_id=$1 AND day=$2::date AND shift_def_id=$3`,
			branchID, day, shiftID, sh.Expected, counted, note, by); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "cash.shift_count_corrected", map[string]any{"day": day, "shift_id": shiftID,
			"shift": sh.Name, "expected": sh.Expected, "counted": counted, "note": note,
			"was_expected": oldExpected, "was_counted": oldCounted, "was_note": oldNote})
	})
	if err != nil {
		return nil, err
	}
	m, err := shiftCounts(ctx, a.DB, branchID, day)
	if err != nil {
		return nil, err
	}
	return m[shiftID], nil
}
