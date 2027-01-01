package app

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Work shifts (docs/SHIFT_DESIGN.md): the owner cuts the store's day into
// named stretches. They are time, not something staff open and close: an
// order, a payment or a clocking-on falls in the shift its time is in, as
// the database function work_shift_at says. Not to be confused with
// staff_shifts (shifts.go), which is attendance.

const (
	workShiftsMin = 2
	workShiftsMax = 6
)

var (
	workShiftColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	workShiftColors  = []string{"#d98a1f", "#a02c20", "#3b47b5", "#1f7a35", "#7a3b9c", "#1c7f8a"}

	errWorkShiftOverlap = Err(http.StatusBadRequest, "SHIFT_TIMES_OVERLAP", "the shifts overlap or are not in the order of the day")
	errWorkShiftLong    = Err(http.StatusBadRequest, "SHIFT_TIMES_LONG", "the shifts together are longer than 24 hours")
)

// WorkShift is one shift of a version. Start and End are the store's clock
// times; an End that is not after Start is on the next day.
type WorkShift struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	Start string `json:"start"`
	End   string `json:"end"`
	// minutes after the start of the shift day
	StartOff int `json:"start_off"`
	EndOff   int `json:"end_off"`
}

// WorkShiftPlan is one version of the store's shifts, in force from the
// shift day EffectiveDay on. Enabled false switches shifts off.
type WorkShiftPlan struct {
	ID           int64       `json:"id"`
	EffectiveDay string      `json:"effective_day"`
	DayStart     string      `json:"day_start"`
	Enabled      bool        `json:"enabled"`
	Shifts       []WorkShift `json:"shifts"`
}

// WorkShiftNow is the shift the store is in right now.
type WorkShiftNow struct {
	ShiftDay string     `json:"shift_day"`
	Shift    *WorkShift `json:"shift"` // nil outside the shifts
}

// WorkShiftSettings is what the settings page and the back office's top bar read.
type WorkShiftSettings struct {
	// On: the store has 班次 on (docs/MERCHANT_FEATURES_DESIGN.md F14); Ever:
	// it has had shifts at all (turned on, a store sets the times first).
	On       bool   `json:"on"`
	Ever     bool   `json:"ever"`
	Timezone string `json:"timezone"`
	// Current is the version in force now, Next the saved one that is not yet.
	Current *WorkShiftPlan `json:"current"`
	Next    *WorkShiftPlan `json:"next"`
	Now     *WorkShiftNow  `json:"now"`
}

// WorkShiftInput is what the owner saves: the shifts' times.
type WorkShiftInput struct {
	Shifts []WorkShiftEntry `json:"shifts"`
}

type WorkShiftEntry struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Start string `json:"start"`
	End   string `json:"end"`
}

func hhmmMin(s string) int {
	var h, m int
	fmt.Sscanf(s, "%d:%d", &h, &m)
	return h*60 + m
}

func minHHMM(m int) string {
	m = ((m % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// layoutWorkShifts checks what the owner typed and turns the clock times
// into minutes after the start of the shift day, which is the first shift's
// start.
func layoutWorkShifts(in []WorkShiftEntry) (dayStart int, out []WorkShift, err error) {
	if len(in) < workShiftsMin || len(in) > workShiftsMax {
		return 0, nil, ErrValidation(fmt.Sprintf("a store has %d to %d shifts", workShiftsMin, workShiftsMax))
	}
	seen := map[string]bool{}
	end := 0
	for i, e := range in {
		name := strings.TrimSpace(e.Name)
		if name == "" || len([]rune(name)) > 20 {
			return 0, nil, ErrValidation("every shift needs a name of at most 20 characters")
		}
		if seen[strings.ToLower(name)] {
			return 0, nil, ErrValidation("two shifts have the same name")
		}
		seen[strings.ToLower(name)] = true
		if !hhmmRe.MatchString(e.Start) || !hhmmRe.MatchString(e.End) {
			return 0, nil, ErrValidation("shift times are written HH:MM")
		}
		color := e.Color
		if !workShiftColorRe.MatchString(color) {
			color = workShiftColors[i%len(workShiftColors)]
		}
		if i == 0 {
			dayStart = hhmmMin(e.Start)
		}
		so := ((hhmmMin(e.Start)-dayStart)%1440 + 1440) % 1440
		length := ((hhmmMin(e.End)-hhmmMin(e.Start))%1440 + 1440) % 1440
		if length == 0 {
			length = 1440
		}
		if so < end {
			return 0, nil, errWorkShiftOverlap
		}
		if so+length > 1440 {
			return 0, nil, errWorkShiftLong
		}
		end = so + length
		out = append(out, WorkShift{Name: name, Color: strings.ToLower(color), Start: e.Start, End: e.End, StartOff: so, EndOff: end})
	}
	return dayStart, out, nil
}

const workShiftPlanCols = `p.id, to_char(p.effective_day, 'YYYY-MM-DD'), p.day_start_min, p.enabled`

// the start of a version's first shift day, compared with the store's clock
const workShiftPlanStart = `p.effective_day + make_interval(mins => p.day_start_min)`

func scanWorkShiftPlan(ctx context.Context, q Querier, where string, args ...any) (*WorkShiftPlan, error) {
	var p WorkShiftPlan
	var ds int
	err := q.QueryRow(ctx, `SELECT `+workShiftPlanCols+` FROM work_shift_plans p JOIN branches b ON b.id = p.branch_id WHERE `+where, args...).
		Scan(&p.ID, &p.EffectiveDay, &ds, &p.Enabled)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.DayStart = minHHMM(ds)
	p.Shifts = []WorkShift{}
	rows, err := q.Query(ctx, `SELECT id, name, color, start_off, end_off FROM work_shift_defs WHERE plan_id=$1 ORDER BY seq`, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s WorkShift
		if err := rows.Scan(&s.ID, &s.Name, &s.Color, &s.StartOff, &s.EndOff); err != nil {
			return nil, err
		}
		s.Start, s.End = minHHMM(ds+s.StartOff), minHHMM(ds+s.EndOff)
		p.Shifts = append(p.Shifts, s)
	}
	return &p, rows.Err()
}

func workShiftCurrent(ctx context.Context, q Querier, branchID int64) (*WorkShiftPlan, error) {
	return scanWorkShiftPlan(ctx, q, `p.branch_id=$1 AND `+workShiftPlanStart+` <= (now() AT TIME ZONE b.timezone)
		ORDER BY p.effective_day DESC LIMIT 1`, branchID)
}

func workShiftSettings(ctx context.Context, q Querier, branchID int64) (*WorkShiftSettings, error) {
	var s WorkShiftSettings
	err := q.QueryRow(ctx, `SELECT feature_on(b.id, 'work_shifts'), timezone, EXISTS (SELECT 1 FROM work_shift_plans p WHERE p.branch_id = b.id AND p.enabled)
		FROM branches b WHERE id=$1`, branchID).Scan(&s.On, &s.Timezone, &s.Ever)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if s.Current, err = workShiftCurrent(ctx, q, branchID); err != nil {
		return nil, err
	}
	if s.Next, err = scanWorkShiftPlan(ctx, q, `p.branch_id=$1 AND `+workShiftPlanStart+` > (now() AT TIME ZONE b.timezone)
		ORDER BY p.effective_day LIMIT 1`, branchID); err != nil {
		return nil, err
	}
	var day *string
	var def *int64
	if err := q.QueryRow(ctx, `SELECT to_char(s.shift_day, 'YYYY-MM-DD'), s.def_id FROM work_shift_at($1, now()) s`, branchID).Scan(&day, &def); err != nil {
		return nil, err
	}
	if day != nil {
		s.Now = &WorkShiftNow{ShiftDay: *day}
		if def != nil && s.Current != nil {
			for i := range s.Current.Shifts {
				if s.Current.Shifts[i].ID == *def {
					s.Now.Shift = &s.Current.Shifts[i]
				}
			}
		}
	}
	return &s, nil
}

// WorkShifts returns the store's shift settings.
func (a *App) WorkShifts(ctx context.Context, branchID int64) (*WorkShiftSettings, error) {
	return workShiftSettings(ctx, a.DB, branchID)
}

func sameWorkShifts(p *WorkShiftPlan, dayStart int, shifts []WorkShift) bool {
	if p == nil || !p.Enabled || p.DayStart != minHHMM(dayStart) || len(p.Shifts) != len(shifts) {
		return false
	}
	for i, s := range shifts {
		o := p.Shifts[i]
		if o.Name != s.Name || o.Color != s.Color || o.StartOff != s.StartOff || o.EndOff != s.EndOff {
			return false
		}
	}
	return true
}

// SaveWorkShifts changes the times of the store's shifts (docs/SHIFT_DESIGN.md
// §5.4); whether it has shifts is the 进阶功能 page's switch (docs/
// MERCHANT_FEATURES_DESIGN.md F14: workShiftsOn, workShiftsOff).
func (a *App) SaveWorkShifts(ctx context.Context, branchID int64, in WorkShiftInput, actor Actor) (*WorkShiftSettings, error) {
	if _, _, err := layoutWorkShifts(in.Shifts); err != nil {
		return nil, err
	}
	var out *WorkShiftSettings
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := setWorkShifts(ctx, tx, branchID, in.Shifts, true, actor); err != nil {
			return err
		}
		var err error
		out, err = workShiftSettings(ctx, tx, branchID)
		return err
	})
	return out, err
}

// setWorkShifts puts shifts on with the times given, or off with none, in
// the caller's transaction. The past is never touched:
//   - switching on, when shifts are off, starts with the shift day that is
//     running now (orders placed earlier that day stay without a shift);
//   - new times, and switching off, start with the next shift day; the shift
//     running now ends as it was set.
//
// A version saved earlier that is not in force yet is replaced. held: times
// are saved only while the store has 班次 on.
func setWorkShifts(ctx context.Context, tx pgx.Tx, branchID int64, in []WorkShiftEntry, held bool, actor Actor) error {
	on := len(in) > 0
	var dayStart int
	var shifts []WorkShift
	if on {
		var err error
		if dayStart, shifts, err = layoutWorkShifts(in); err != nil {
			return err
		}
	}
	var tz string
	var live bool
	if err := tx.QueryRow(ctx, `SELECT timezone, feature_on(id, 'work_shifts') FROM branches WHERE id=$1 FOR UPDATE`,
		branchID).Scan(&tz, &live); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if held && !live {
		return ErrFeatureOff("work_shifts")
	}
	cur, err := workShiftCurrent(ctx, tx, branchID)
	if err != nil {
		return err
	}
	// whatever was saved for later has not happened: the new save replaces it
	if _, err := tx.Exec(ctx, `DELETE FROM work_shift_plans p USING branches b WHERE b.id = p.branch_id AND p.branch_id=$1
		AND `+workShiftPlanStart+` > (now() AT TIME ZONE b.timezone)`, branchID); err != nil {
		return err
	}
	running := cur != nil && cur.Enabled
	var planID int64
	var from string
	switch {
	case !on && !running, on && sameWorkShifts(cur, dayStart, shifts):
		// nothing changes from here on
	case !on:
		err = tx.QueryRow(ctx, `INSERT INTO work_shift_plans (branch_id, effective_day, day_start_min, enabled, created_by)
			SELECT $1, ((now() AT TIME ZONE $2) - make_interval(mins => p.day_start_min))::date + 1, p.day_start_min, false, NULLIF($4::bigint, 0)
			FROM work_shift_plans p WHERE p.id=$3 RETURNING id, to_char(effective_day, 'YYYY-MM-DD')`,
			branchID, tz, cur.ID, actor.ID).Scan(&planID, &from)
	default:
		// Today's shift day by the new times; a running version keeps today.
		// Switching back on drops an "off" that started today, so that the
		// shifts are back from now and not from tomorrow.
		// floor: the new times never take a day already under way. While
		// running, that is the running version's next shift day (by its
		// own day start, review 5b80f72 B05-1); after an "off" dropped
		// here, the day the "off" began (B05-4).
		base := `((now() AT TIME ZONE $2) - make_interval(mins => $3))::date`
		var floor *time.Time
		if running {
			base += ` + 1`
			var next time.Time
			if err := tx.QueryRow(ctx, `SELECT ((now() AT TIME ZONE $2) - make_interval(mins => day_start_min))::date + 1
				FROM work_shift_plans WHERE id=$1`, cur.ID, tz).Scan(&next); err != nil {
				return err
			}
			floor = &next
		} else if cur != nil {
			var off time.Time
			err := tx.QueryRow(ctx, `DELETE FROM work_shift_plans WHERE id=$1 AND NOT enabled
				AND effective_day >= ((now() AT TIME ZONE $2) - make_interval(mins => $3))::date RETURNING effective_day`,
				cur.ID, tz, dayStart).Scan(&off)
			if err == nil {
				floor = &off
			} else if !isNoRows(err) {
				return err
			}
		}
		err = tx.QueryRow(ctx, `INSERT INTO work_shift_plans (branch_id, effective_day, day_start_min, enabled, created_by)
			VALUES ($1, GREATEST(`+base+`, COALESCE((SELECT max(effective_day) + 1 FROM work_shift_plans WHERE branch_id=$1), `+base+`), $5::date),
				$3, true, NULLIF($4::bigint, 0)) RETURNING id, to_char(effective_day, 'YYYY-MM-DD')`,
			branchID, tz, dayStart, actor.ID, floor).Scan(&planID, &from)
		for i, s := range shifts {
			if err != nil {
				break
			}
			_, err = tx.Exec(ctx, `INSERT INTO work_shift_defs (plan_id, seq, name, color, start_off, end_off) VALUES ($1,$2,$3,$4,$5,$6)`,
				planID, i+1, s.Name, s.Color, s.StartOff, s.EndOff)
		}
	}
	if err != nil {
		return err
	}
	return audit(ctx, tx, branchID, 0, actor, "work_shifts.saved", map[string]any{"on": on, "from": from, "shifts": in})
}
