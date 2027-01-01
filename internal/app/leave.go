package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Leave (docs/STAFF_REQUEST_DESIGN.md §6): the merchant's kinds of leave,
// what each person has left of them, and how long a leave asked for takes.
// Leave is counted in days or hours, never in money: it is not in the
// balance ledger (§6.3, §16.1).

// rqBranch is what requests need of a store.
type rqBranch struct {
	id, merchantID int64
	name, country  string
	loc            *time.Location
}

func loadRqBranch(ctx context.Context, q Querier, branchID int64) (*rqBranch, error) {
	b := &rqBranch{id: branchID}
	var tz string
	err := q.QueryRow(ctx, `SELECT merchant_id, name, timezone, country_code FROM branches WHERE id=$1`, branchID).
		Scan(&b.merchantID, &b.name, &tz, &b.country)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if b.loc, err = time.LoadLocation(tz); err != nil {
		b.loc = time.UTC
	}
	return b, nil
}

// day is local midnight of the day d (YYYY-MM-DD).
func (b *rqBranch) day(d string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", d, b.loc)
	if err != nil {
		return t, ErrValidation("days are like 2026-12-12")
	}
	return t, nil
}

func (b *rqBranch) today(now time.Time) string { return now.In(b.loc).Format("2006-01-02") }

// LeaveType is one kind of leave of a merchant.
type LeaveType struct {
	ID   int64  `json:"id"`
	Code string `json:"code"` // annual, sick ...; "" for the merchant's own
	// Name: the merchant's own name (translated to the reader), or a name
	// they gave a kind the platform gives; "" shows the system's name
	Name         string   `json:"name"`
	Color        string   `json:"color"`
	Paid         bool     `json:"paid"`
	Unit         string   `json:"unit"` // day, hour
	HoursOK      bool     `json:"hours_ok"`
	Yearly       *float64 `json:"yearly"` // nil: no limit
	AfterMonths  int      `json:"after_months"`
	EachMax      *float64 `json:"each_max"`
	ProofOver    *float64 `json:"proof_over"`
	CarryMax     float64  `json:"carry_max"`
	GrantOn      string   `json:"grant_on"` // jan1, hired
	FromOvertime bool     `json:"from_overtime"`
	Sort         int      `json:"sort"`
	Active       bool     `json:"active"`
}

// limited says the kind has a balance: given each year, or earned.
func (t *LeaveType) limited() bool { return t.Yearly != nil || t.FromOvertime }

// leaveDefaults are the kinds a new merchant starts with, by the country of
// its store (§6.3, §15); the owner changes them as they like. The
// Philippines: service incentive leave of 5 days after a year (Labor Code
// art. 95), 105 days of maternity leave (RA 11210), 7 of paternity
// (RA 8187) and 7 for a solo parent after 6 months (RA 11861). Elsewhere a
// plain set until the platform fills that country in.
func leaveDefaults(country string) []LeaveType {
	annual := LeaveType{Code: "annual", Color: "#d9480f", Paid: true, Unit: "day", Yearly: f64(5), AfterMonths: 12, GrantOn: "jan1"}
	sick := LeaveType{Code: "sick", Color: "#1d4ed8", Unit: "day", ProofOver: f64(1), GrantOn: "jan1"}
	personal := LeaveType{Code: "personal", Color: "#7c3aed", Unit: "day", HoursOK: true, GrantOn: "jan1"}
	comp := LeaveType{Code: "comp", Color: "#18794e", Paid: true, Unit: "hour", FromOvertime: true, GrantOn: "jan1"}
	out := []LeaveType{annual, sick, personal, comp}
	if strings.EqualFold(country, "PH") {
		out = append(out,
			// for the people it is for, not given to everyone each year:
			// a limit on each leave, with a proof
			LeaveType{Code: "maternity", Color: "#be185d", Paid: true, Unit: "day", EachMax: f64(105), ProofOver: f64(0), GrantOn: "jan1"},
			LeaveType{Code: "paternity", Color: "#0e7490", Paid: true, Unit: "day", EachMax: f64(7), ProofOver: f64(0), GrantOn: "jan1"},
			LeaveType{Code: "solo_parent", Color: "#b45309", Paid: true, Unit: "day", EachMax: f64(7), AfterMonths: 6, ProofOver: f64(0), GrantOn: "jan1"})
	}
	for i := range out {
		out[i].Sort = i
		out[i].Active = true
	}
	return out
}

const leaveTypeCols = `id, code, name, color, paid, unit, hours_ok, yearly::float8, after_months, each_max::float8, proof_over::float8,
	carry_max::float8, grant_on, from_overtime, sort, active`

func scanLeaveType(r pgx.Row) (*LeaveType, error) {
	t := &LeaveType{}
	return t, r.Scan(&t.ID, &t.Code, &t.Name, &t.Color, &t.Paid, &t.Unit, &t.HoursOK, &t.Yearly, &t.AfterMonths, &t.EachMax, &t.ProofOver,
		&t.CarryMax, &t.GrantOn, &t.FromOvertime, &t.Sort, &t.Active)
}

// ensureLeaveTypes gives a merchant without kinds of leave the defaults of
// the store's country.
func ensureLeaveTypes(ctx context.Context, q Querier, b *rqBranch) error {
	var have bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leave_types WHERE merchant_id=$1)`, b.merchantID).Scan(&have); err != nil || have {
		return err
	}
	for _, t := range leaveDefaults(b.country) {
		if _, err := q.Exec(ctx, `INSERT INTO leave_types (merchant_id, branch_id, code, color, paid, unit, hours_ok, yearly,
				after_months, each_max, proof_over, grant_on, from_overtime, sort) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			ON CONFLICT (merchant_id, code) WHERE code <> '' DO NOTHING`, b.merchantID, b.id, t.Code, t.Color, t.Paid, t.Unit,
			t.HoursOK, t.Yearly, t.AfterMonths, t.EachMax, t.ProofOver, t.GrantOn, t.FromOvertime, t.Sort); err != nil {
			return err
		}
	}
	return nil
}

// leaveTypes reads a merchant's kinds of leave, their names in lang.
func (a *App) leaveTypes(ctx context.Context, q Querier, b *rqBranch, lang string, activeOnly bool) ([]*LeaveType, error) {
	if err := ensureLeaveTypes(ctx, q, b); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE merchant_id=$1 AND (active OR NOT $2)
		ORDER BY sort, id`, b.merchantID, activeOnly)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*LeaveType, error) { return scanLeaveType(r) })
	if err != nil {
		return nil, err
	}
	return out, a.translateLeaveTypes(ctx, q, lang, out)
}

// translateLeaveTypes puts the merchant's own names into lang (§13).
func (a *App) translateLeaveTypes(ctx context.Context, q Querier, lang string, types []*LeaveType) error {
	if !IsLang(lang) || len(types) == 0 {
		return nil
	}
	var ids []int64
	for _, t := range types {
		if t.Name != "" {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tr := map[int64]string{}
	err := rowsEach(ctx, q, `SELECT t.entity_id, t.text FROM content_translations t JOIN leave_types l ON l.id = t.entity_id
		JOIN branches b ON b.id = l.branch_id
		WHERE t.entity = 'leave_type' AND t.field = 'name' AND t.entity_id = ANY($1) AND t.lang = $2 AND b.menu_lang <> $2
			AND `+transShownSQL("t", "l.name", "b.menu_lang"), []any{ids, lang}, func(r pgx.Rows) error {
		var id int64
		var s string
		if err := r.Scan(&id, &s); err != nil {
			return err
		}
		tr[id] = s
		return nil
	})
	for _, t := range types {
		if s, ok := tr[t.ID]; ok && s != "" {
			t.Name = s
		}
	}
	return err
}

// LeaveTypes lists the kinds of leave for the settings page.
func (a *App) LeaveTypes(ctx context.Context, branchID int64, lang string) ([]*LeaveType, error) {
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	return a.leaveTypes(ctx, a.DB, b, lang, false)
}

const (
	leaveTypesMax = 20
	leaveNameMax  = 20
)

var errOwnerOnlyRq = Err(http.StatusForbidden, "OWNER_ONLY", "only the owner changes this")

// SaveLeaveType adds a kind of leave (in.ID 0) or changes one (§6.3); only
// the owner. A kind the platform gives keeps its code; the owner may name
// it, change the days and turn it off.
func (a *App) SaveLeaveType(ctx context.Context, u *User, branchID int64, in LeaveType) (*LeaveType, error) {
	if u.RoleIn(branchID) != "owner" {
		return nil, errOwnerOnlyRq
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > leaveNameMax {
		return nil, ErrValidation(fmt.Sprintf("a name is at most %d characters", leaveNameMax))
	}
	if in.Color != "" && (len(in.Color) != 7 || in.Color[0] != '#') {
		return nil, ErrValidation("color is like #d9480f")
	}
	if in.Unit != "day" && in.Unit != "hour" {
		return nil, ErrValidation("unit is day or hour")
	}
	if in.GrantOn != "jan1" && in.GrantOn != "hired" {
		return nil, ErrValidation("grant_on is jan1 or hired")
	}
	if (in.Yearly != nil && (*in.Yearly < 0 || *in.Yearly > 400)) || (in.EachMax != nil && (*in.EachMax < 0 || *in.EachMax > 400)) ||
		in.AfterMonths < 0 || in.AfterMonths > 120 ||
		(in.ProofOver != nil && *in.ProofOver < 0) || in.CarryMax < 0 || in.CarryMax > 400 {
		return nil, ErrValidation("a number is out of range")
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := ensureLeaveTypes(ctx, tx, b); err != nil {
			return err
		}
		if in.ID == 0 {
			if in.Name == "" {
				return ErrValidation("a name is required")
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM leave_types WHERE merchant_id=$1`, b.merchantID).Scan(&n); err != nil {
				return err
			}
			if n >= leaveTypesMax {
				return ErrValidation(fmt.Sprintf("at most %d kinds of leave", leaveTypesMax))
			}
			return tx.QueryRow(ctx, `INSERT INTO leave_types (merchant_id, branch_id, name, color, paid, unit, hours_ok, yearly,
					after_months, each_max, proof_over, carry_max, grant_on, sort, active, updated_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`, b.merchantID, b.id, in.Name, in.Color,
				in.Paid, in.Unit, in.HoursOK, in.Yearly, in.AfterMonths, in.EachMax, in.ProofOver, in.CarryMax, in.GrantOn, n, in.Active,
				u.ID).Scan(&id)
		}
		var code string
		var unit string
		err := tx.QueryRow(ctx, `SELECT code, unit FROM leave_types WHERE id=$1 AND merchant_id=$2 FOR UPDATE`, in.ID, b.merchantID).Scan(&code, &unit)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// days and hours are not the same numbers: a kind already given or
		// taken keeps its unit (review 5b80f72 B16-15)
		if in.Unit != unit {
			var used bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leave_ledger WHERE type_id=$1)
				OR EXISTS (SELECT 1 FROM staff_leaves WHERE type_id=$1)`, in.ID).Scan(&used); err != nil {
				return err
			}
			if used {
				return Err(http.StatusConflict, "LEAVE_UNIT_IN_USE", "this kind of leave has been given or taken: its unit stays")
			}
		}
		if code == "" && in.Name == "" {
			return ErrValidation("a name is required")
		}
		id = in.ID
		_, err = tx.Exec(ctx, `UPDATE leave_types SET name=$2, color=$3, paid=$4, unit=$5, hours_ok=$6, yearly=$7, after_months=$8,
				each_max=$9, proof_over=$10, carry_max=$11, grant_on=$12, active=$13, updated_by=$14, updated_at=now()
			WHERE id=$1`, id, in.Name, in.Color, in.Paid, in.Unit, in.HoursOK, in.Yearly, in.AfterMonths, in.EachMax, in.ProofOver,
			in.CarryMax, in.GrantOn, in.Active, u.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	// the merchant's own name into the staff's languages (§13)
	if in.Name != "" {
		_ = a.QueueTranslate(ctx, branchID, false)
	}
	return scanLeaveType(a.DB.QueryRow(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE id=$1`, id))
}

// ---- how long a leave takes ----

// LeaveAsk is a leave as the person asks for it.
type LeaveAsk struct {
	TypeID int64  `json:"type_id"`
	Unit   string `json:"unit"` // day, half, hour
	From   string `json:"from"` // the first day
	To     string `json:"to"`   // the last day (a whole-day leave)
	Half   string `json:"half"` // am, pm
	// by the hour: the clock times on From
	Start string `json:"start"`
	End   string `json:"end"`
	// CoverID: the colleague the person asked to cover (§5.1)
	CoverID *int64 `json:"cover_id"`
}

// leaveSpan is a leave worked out: when it runs and how much it takes.
type leaveSpan struct {
	typ             *LeaveType
	unit, half      string
	first, last     string
	starts, ends    time.Time
	amount          float64 // in the kind's unit
	days            float64 // in days, for the proof rule
	workDays        []string
	scheduled       bool // counted on the person's service schedule
	scheduleWorkDay map[string]bool
}

const leaveDaysMax = 180

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func parseClock(s string) (int, bool) {
	var h, m int
	// four digits: no sign, no space ("-1:30", " 9:00"; review 5b80f72 B16-17)
	if len(s) != 5 || s[2] != ':' || strings.IndexFunc(s[:2]+s[3:], func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, false
	}
	if _, err := fmt.Sscanf(s, "%02d:%02d", &h, &m); err != nil || h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// spanLeave works out a leave asked for: its stretch of time and how much of
// the kind it takes. Days the person is not on their service schedule do not
// count (§6.3: "只算排了班的日子"); without one every day counts.
func spanLeave(ctx context.Context, q Querier, b *rqBranch, userID int64, typ *LeaveType, in LeaveAsk, dayHours float64) (*leaveSpan, error) {
	s := &leaveSpan{typ: typ, unit: in.Unit}
	first, err := b.day(in.From)
	if err != nil {
		return nil, err
	}
	switch in.Unit {
	case "day":
		if in.To == "" {
			in.To = in.From
		}
		last, err := b.day(in.To)
		if err != nil {
			return nil, err
		}
		if last.Before(first) {
			return nil, ErrValidation("the last day is before the first")
		}
		if last.Sub(first) > leaveDaysMax*24*time.Hour {
			return nil, ErrValidation(fmt.Sprintf("a leave is at most %d days", leaveDaysMax))
		}
		s.first, s.last = in.From, in.To
		s.starts, s.ends = first, last.AddDate(0, 0, 1)
	case "half":
		if in.Half != "am" && in.Half != "pm" {
			return nil, ErrValidation("half is am or pm")
		}
		s.half, s.first, s.last = in.Half, in.From, in.From
		noon := first.Add(12 * time.Hour)
		if in.Half == "am" {
			s.starts, s.ends = first, noon
		} else {
			s.starts, s.ends = noon, first.AddDate(0, 0, 1)
		}
	case "hour":
		if typ.Unit != "hour" && !typ.HoursOK {
			return nil, Err(http.StatusUnprocessableEntity, "LEAVE_NO_HOURS", "this kind of leave is taken by the day")
		}
		a, ok1 := parseClock(in.Start)
		z, ok2 := parseClock(in.End)
		if !ok1 || !ok2 || z <= a {
			return nil, ErrValidation("start and end are clock times like 14:00, the end after the start")
		}
		s.first, s.last = in.From, in.From
		s.starts = time.Date(first.Year(), first.Month(), first.Day(), 0, a, 0, 0, b.loc)
		s.ends = time.Date(first.Year(), first.Month(), first.Day(), 0, z, 0, 0, b.loc)
	default:
		return nil, ErrValidation("unit is day, half or hour")
	}
	// the person's service schedule, if they serve guests in this store
	work, scheduled, err := scheduleDays(ctx, q, b, userID, s.first, s.last)
	if err != nil {
		return nil, err
	}
	s.scheduled, s.scheduleWorkDay = scheduled, work
	for d := first; !d.After(mustDay(b, s.last)); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		if !scheduled || work[k] {
			s.workDays = append(s.workDays, k)
		}
	}
	switch in.Unit {
	case "day":
		s.days = float64(len(s.workDays))
	case "half":
		if len(s.workDays) > 0 {
			s.days = 0.5
		}
	case "hour":
		// at most a day for each day: 12 hours of a long shift are a day
		// off, not one and a half (review 5b80f72 B16-22)
		if len(s.workDays) > 0 {
			s.days = min(round2(s.ends.Sub(s.starts).Hours()/dayHours), float64(len(s.workDays)))
		}
	}
	if typ.Unit == "hour" {
		if in.Unit == "hour" {
			s.amount = round2(s.ends.Sub(s.starts).Hours())
			if len(s.workDays) == 0 {
				s.amount = 0
			}
		} else {
			s.amount = round2(s.days * dayHours)
		}
	} else {
		s.amount = s.days
	}
	return s, nil
}

func mustDay(b *rqBranch, d string) time.Time {
	t, _ := b.day(d)
	return t
}

// scheduleDays reads which days of [first, last] the person works on the
// store's rota (docs/STAFF_REQUEST_DESIGN.md §6.3: "只算排了班的日子"): a
// shift that day, theirs or given up for a leave. ok is false when the
// person is not on the rota at all.
func scheduleDays(ctx context.Context, q Querier, b *rqBranch, userID int64, first, last string) (map[string]bool, bool, error) {
	from, to := mustDay(b, first), mustDay(b, last)
	rd, err := loadRotaDays(ctx, q, b.id, b.loc, from, to)
	if err != nil {
		return nil, false, err
	}
	who := rotaWho{user: userID}.key()
	if !rd.scheduled(who) {
		// no shift in these days is days off, not "no rota", when the person
		// is on it around them: a store copying its weeks has no template
		// (review 5b80f72 B16-12, B16-28)
		var on bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_templates WHERE branch_id=$1 AND user_id=$2)
			OR EXISTS (SELECT 1 FROM rota_shifts WHERE branch_id=$1 AND (user_id=$2 OR from_user_id=$2)
				AND day BETWEEN $3::date - 28 AND $4::date + 28)`, b.id, userID, first, last).Scan(&on); err != nil {
			return nil, false, err
		}
		if !on {
			return nil, false, nil
		}
	}
	out := map[string]bool{}
	for _, s := range rd.shifts {
		if s.Who == who || (s.FromWho == who && s.LeaveRequestID != nil) {
			out[s.Day] = true
		}
	}
	return out, true, nil
}

// ---- what a person has left ----

// LeaveBalance is one kind of leave of one person.
type LeaveBalance struct {
	Type *LeaveType `json:"type"`
	// Left is what remains (nil: no limit); Pending is what leave waiting to
	// be approved would take
	Left    *float64 `json:"left"`
	Pending float64  `json:"pending"`
	// Used this calendar year, and given this year
	Used    float64 `json:"used"`
	Granted float64 `json:"granted"`
	// Eligible: past AfterMonths since the hire date (EligibleOn)
	Eligible   bool   `json:"eligible"`
	EligibleOn string `json:"eligible_on,omitempty"`
}

// hiredOn is the earliest hire date the person has in the merchant's
// stores; without one, the day their account was made.
func hiredOn(ctx context.Context, q Querier, merchantID, userID int64, loc *time.Location) (time.Time, bool, error) {
	var d *time.Time
	var added *time.Time
	err := q.QueryRow(ctx, `SELECT min(r.hired_on), min(u.created_at) FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
		JOIN users u ON u.id = r.user_id WHERE b.merchant_id=$1 AND r.user_id=$2`, merchantID, userID).Scan(&d, &added)
	if err != nil {
		return time.Time{}, false, err
	}
	if d != nil {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc), true, nil
	}
	if added != nil {
		a := added.In(loc)
		return time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, loc), false, nil
	}
	return time.Time{}, false, nil
}

// leaveSums reads, for the people of a merchant, the sum of each kind
// (what is left), what was used and given this year, and what asked-for
// leave would take.
type leaveSum struct{ left, used, granted, pending float64 }

// The year is the store's (tz): a grant made at its midnight on 1 January is
// that year's, though UTC is still in the last (review 5b80f72 B16-13).
func leaveSums(ctx context.Context, q Querier, merchantID int64, users []int64, year int, tz string) (map[[2]int64]*leaveSum, error) {
	out := map[[2]int64]*leaveSum{}
	get := func(u, t int64) *leaveSum {
		k := [2]int64{u, t}
		if out[k] == nil {
			out[k] = &leaveSum{}
		}
		return out[k]
	}
	err := rowsEach(ctx, q, `SELECT user_id, type_id, sum(amount)::float8,
			COALESCE(-sum(amount) FILTER (WHERE kind IN ('use', 'return') AND extract(year FROM at AT TIME ZONE $4) = $3), 0)::float8,
			COALESCE(sum(amount) FILTER (WHERE kind IN ('grant', 'overtime') AND extract(year FROM at AT TIME ZONE $4) = $3), 0)::float8
		FROM leave_ledger WHERE merchant_id=$1 AND user_id = ANY($2) GROUP BY user_id, type_id`, []any{merchantID, users, year, tz},
		func(r pgx.Rows) error {
			var u, t int64
			var x leaveSum
			if err := r.Scan(&u, &t, &x.left, &x.used, &x.granted); err != nil {
				return err
			}
			s := get(u, t)
			s.left, s.used, s.granted = round2(x.left), round2(x.used), round2(x.granted)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT l.user_id, l.type_id, sum(l.amount)::float8 FROM staff_leaves l
		JOIN staff_requests r ON r.id = l.request_id
		WHERE l.merchant_id=$1 AND l.user_id = ANY($2) AND l.status='asked' AND r.status IN ('pending', 'returned')
		GROUP BY l.user_id, l.type_id`, []any{merchantID, users}, func(r pgx.Rows) error {
		var u, t int64
		var p float64
		if err := r.Scan(&u, &t, &p); err != nil {
			return err
		}
		get(u, t).pending = round2(p)
		return nil
	})
	return out, err
}

func (a *App) balancesOf(ctx context.Context, q Querier, b *rqBranch, userID int64, types []*LeaveType, now time.Time) ([]LeaveBalance, error) {
	sums, err := leaveSums(ctx, q, b.merchantID, []int64{userID}, now.In(b.loc).Year(), b.loc.String())
	if err != nil {
		return nil, err
	}
	hired, _, err := hiredOn(ctx, q, b.merchantID, userID, b.loc)
	if err != nil {
		return nil, err
	}
	out := []LeaveBalance{}
	for _, t := range types {
		x := LeaveBalance{Type: t, Eligible: true}
		s := sums[[2]int64{userID, t.ID}]
		if s == nil {
			s = &leaveSum{}
		}
		x.Used, x.Granted, x.Pending = s.used, s.granted, s.pending
		if t.limited() {
			v := s.left
			x.Left = &v
		}
		if t.AfterMonths > 0 && !hired.IsZero() {
			on := addMonths(hired, t.AfterMonths)
			x.EligibleOn = on.Format("2006-01-02")
			x.Eligible = !on.After(now)
		}
		out = append(out, x)
	}
	return out, nil
}

// MyLeaveBalance is what the person has of each kind of leave (§9).
func (a *App) MyLeaveBalance(ctx context.Context, u *User, branchID int64, lang string, now time.Time) ([]LeaveBalance, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	types, err := a.leaveTypes(ctx, a.DB, b, lang, true)
	if err != nil {
		return nil, err
	}
	return a.balancesOf(ctx, a.DB, b, u.ID, types, now)
}

// LeavePeople is the "假期" tab (§10): everyone's balances, and who is off
// today and this week.
type LeavePeople struct {
	Types  []*LeaveType     `json:"types"`
	People []LeavePerson    `json:"people"`
	Off    []LeaveOffPerson `json:"off"`
	Today  string           `json:"today"`
}

type LeavePerson struct {
	UserID   int64          `json:"user_id"`
	Name     string         `json:"name"`
	Role     string         `json:"role"`
	HiredOn  string         `json:"hired_on"`
	Balances []LeaveBalance `json:"balances"`
}

// LeaveOffPerson is a person off some time this week.
type LeaveOffPerson struct {
	RequestID int64     `json:"request_id"`
	No        string    `json:"no"`
	UserID    int64     `json:"user_id"`
	Name      string    `json:"name"`
	TypeID    int64     `json:"type_id"`
	First     string    `json:"first"`
	Last      string    `json:"last"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Unit      string    `json:"unit"`
	Amount    float64   `json:"amount"`
	Today     bool      `json:"today"`
}

// LeavePeopleOf reads the "假期" tab of a store.
func (a *App) LeavePeopleOf(ctx context.Context, u *User, branchID int64, lang string, now time.Time) (*LeavePeople, error) {
	if err := mayBoxRequests(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	types, err := a.leaveTypes(ctx, a.DB, b, lang, true)
	if err != nil {
		return nil, err
	}
	out := &LeavePeople{Types: types, People: []LeavePerson{}, Off: []LeaveOffPerson{}, Today: b.today(now)}
	err = rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, r.role, COALESCE(to_char(r.hired_on, 'YYYY-MM-DD'), '')
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL AND r.role <> 'owner' ORDER BY u.id`, []any{branchID},
		func(r pgx.Rows) error {
			var p LeavePerson
			if err := r.Scan(&p.UserID, &p.Name, &p.Role, &p.HiredOn); err != nil {
				return err
			}
			out.People = append(out.People, p)
			return nil
		})
	if err != nil {
		return nil, err
	}
	for i := range out.People {
		if out.People[i].Balances, err = a.balancesOf(ctx, a.DB, b, out.People[i].UserID, types, now); err != nil {
			return nil, err
		}
	}
	// off today or in the next seven days
	today := mustDay(b, out.Today)
	err = rowsEach(ctx, a.DB, `SELECT r.id, r.kind, r.no, l.user_id, u.display_name, l.type_id, to_char(l.first_day, 'YYYY-MM-DD'),
			to_char(l.last_day, 'YYYY-MM-DD'), l.starts_at, l.ends_at, l.unit, l.amount::float8
		FROM staff_leaves l JOIN staff_requests r ON r.id = l.request_id JOIN users u ON u.id = l.user_id
		WHERE l.branch_id=$1 AND l.status='approved' AND l.starts_at < $3 AND l.ends_at > $2 ORDER BY l.starts_at, l.id`,
		[]any{branchID, today, today.AddDate(0, 0, 7)}, func(r pgx.Rows) error {
			var x LeaveOffPerson
			var kind string
			var no int
			if err := r.Scan(&x.RequestID, &kind, &no, &x.UserID, &x.Name, &x.TypeID, &x.First, &x.Last, &x.StartsAt, &x.EndsAt,
				&x.Unit, &x.Amount); err != nil {
				return err
			}
			x.No = requestNo(kind, no)
			x.Today = x.StartsAt.Before(today.AddDate(0, 0, 1)) && x.EndsAt.After(today)
			out.Off = append(out.Off, x)
			return nil
		})
	return out, err
}

// LeaveAdjust is the owner adding or taking leave by hand, with a reason.
type LeaveAdjust struct {
	UserID int64   `json:"user_id"`
	TypeID int64   `json:"type_id"`
	Amount float64 `json:"amount"`
	Reason string  `json:"reason"`
}

// AdjustLeave records the owner's change to what a person has (§6.3).
func (a *App) AdjustLeave(ctx context.Context, u *User, branchID int64, in LeaveAdjust) error {
	if u.RoleIn(branchID) != "owner" {
		return errOwnerOnlyRq
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.Amount = round2(in.Amount)
	if in.Reason == "" {
		return ErrValidation("a reason is required")
	}
	if utf8.RuneCountInString(in.Reason) > 200 {
		return ErrValidation("the reason is too long")
	}
	if in.Amount == 0 || math.Abs(in.Amount) > 400 {
		return ErrValidation("the amount is not zero and at most 400")
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2)
			AND EXISTS (SELECT 1 FROM leave_types WHERE id=$3 AND merchant_id=$4)`, branchID, in.UserID, in.TypeID, b.merchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, by_user, note)
			VALUES ($1,$2,$3,'adjust',$4,$5,$6)`, b.merchantID, in.UserID, in.TypeID, in.Amount, u.ID, in.Reason); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "leave.adjust", map[string]any{
			"user_id": in.UserID, "type_id": in.TypeID, "amount": in.Amount, "reason": in.Reason})
	})
}

// LeaveEntry is one line of a person's leave record.
type LeaveEntry struct {
	TypeID int64     `json:"type_id"`
	Kind   string    `json:"kind"`
	Amount float64   `json:"amount"`
	No     string    `json:"no,omitempty"`
	By     string    `json:"by"`
	Note   string    `json:"note"`
	At     time.Time `json:"at"`
}

// LeaveRecord lists every change to one person's leave, newest first.
func (a *App) LeaveRecord(ctx context.Context, u *User, branchID, userID int64) ([]LeaveEntry, error) {
	if err := mayBoxRequests(u, branchID); err != nil {
		return nil, err
	}
	// someone of this store, and a manager's or the owner's for the owner
	// only, as their requests are (needsOwner): the record is read by the
	// merchant, and a store's manager read anyone's of the merchant, the
	// other stores' and the managers' with the notes on them (review 5b80f72
	// B16-21)
	role, err := roleOf(ctx, a.DB, branchID, userID)
	if err != nil {
		return nil, err
	}
	if role == "" || userID != u.ID && u.RoleIn(branchID) != "owner" && (role == "manager" || role == "owner") {
		return nil, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := []LeaveEntry{}
	err = rowsEach(ctx, a.DB, `SELECT l.type_id, l.kind, l.amount::float8, COALESCE(r.kind, ''), COALESCE(r.no, 0),
			COALESCE(x.display_name, ''), l.note, l.at
		FROM leave_ledger l LEFT JOIN staff_requests r ON r.id = l.request_id LEFT JOIN users x ON x.id = l.by_user
		WHERE l.merchant_id=$1 AND l.user_id=$2 ORDER BY l.at DESC, l.id DESC LIMIT 200`, []any{b.merchantID, userID},
		func(r pgx.Rows) error {
			var e LeaveEntry
			var kind string
			var no int
			if err := r.Scan(&e.TypeID, &e.Kind, &e.Amount, &kind, &no, &e.By, &e.Note, &e.At); err != nil {
				return err
			}
			if kind != "" {
				e.No = requestNo(kind, no)
			}
			out = append(out, e)
			return nil
		})
	return out, err
}

// ---- giving leave each year (§17.3 leave_grant) ----

// grantKey names the grant due on a day: the year (given on 1 January) or
// the anniversary of the hire date, once the person has served AfterMonths.
// "" when none is due yet.
func grantKey(t *LeaveType, hired, today time.Time) (string, time.Time) {
	if hired.IsZero() {
		return "", time.Time{}
	}
	eligible := addMonths(hired, t.AfterMonths)
	if today.Before(eligible) {
		return "", time.Time{}
	}
	if t.GrantOn == "hired" {
		// the last anniversary of the hire date on or before today, not
		// before the person became eligible
		y := today.Year()
		ann := time.Date(y, hired.Month(), hired.Day(), 0, 0, 0, 0, today.Location())
		if ann.After(today) {
			ann = ann.AddDate(-1, 0, 0)
		}
		if ann.Before(eligible) {
			ann = eligible
		}
		return "H" + ann.Format("2006-01-02"), ann
	}
	jan1 := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, today.Location())
	if jan1.Before(eligible) {
		jan1 = eligible
	}
	return fmt.Sprintf("Y%d", today.Year()), jan1
}

// GrantLeave gives each person the leave due to them (§6.3): on 1 January or
// on the anniversary of their hire, once they have served the months; what
// is left over past the kind's carry is taken off first. Each grant is made
// once (grant_key). People whose last day is over leave the store first
// (carryOutResigns, §7.7).
func (a *App) GrantLeave(ctx context.Context) (int, error) {
	now := time.Now()
	// people whose last day is over leave the store (§7.7)
	// a leaving that fails does not stop the grants (review 5b80f72 B16-32)
	n, err1 := a.carryOutResigns(ctx, now)
	m, err2 := a.grantLeaveAt(ctx, now)
	return n + m, errors.Join(err1, err2)
}

func (a *App) grantLeaveAt(ctx context.Context, now time.Time) (int, error) {
	type row struct {
		merchantID int64
		tz         string
		types      []*LeaveType
	}
	var merchants []*row
	err := rowsEach(ctx, a.DB, `SELECT m.id, (SELECT b.timezone FROM branches b WHERE b.merchant_id = m.id ORDER BY b.id LIMIT 1)
		FROM merchants m WHERE EXISTS (SELECT 1 FROM leave_types t WHERE t.merchant_id = m.id AND t.active AND t.yearly IS NOT NULL)
			-- 申请审批 on in one of its stores (docs/MERCHANT_FEATURES_DESIGN.md GJ19)
			AND EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL AND feature_on(b.id, 'requests'))`,
		nil, func(r pgx.Rows) error {
			x := &row{}
			if err := r.Scan(&x.merchantID, &x.tz); err != nil {
				return err
			}
			merchants = append(merchants, x)
			return nil
		})
	if err != nil {
		return 0, err
	}
	made := 0
	// a merchant that fails is said and the others get theirs (review
	// 5b80f72 B16-32)
	var errs []error
	for _, m := range merchants {
		n, err := a.grantMerchant(ctx, m.merchantID, m.tz, now)
		made += n
		if err != nil {
			errs = append(errs, fmt.Errorf("leave grants of merchant %d: %w", m.merchantID, err))
		}
	}
	return made, errors.Join(errs...)
}

// grantMerchant makes a merchant's grants due today.
func (a *App) grantMerchant(ctx context.Context, merchantID int64, tz string, now time.Time) (int, error) {
	made := 0
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	rows, err := a.DB.Query(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE merchant_id=$1 AND active AND yearly IS NOT NULL
			ORDER BY id`, merchantID)
	if err != nil {
		return made, err
	}
	types, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*LeaveType, error) { return scanLeaveType(r) })
	if err != nil {
		return made, err
	}
	var users []int64
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT r.user_id FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
			JOIN users u ON u.id = r.user_id WHERE b.merchant_id=$1 AND r.role <> 'owner' AND u.active AND u.deleted_at IS NULL
			ORDER BY 1`, []any{merchantID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		users = append(users, id)
		return nil
	}); err != nil {
		return made, err
	}
	for _, uid := range users {
		hired, _, err := hiredOn(ctx, a.DB, merchantID, uid, loc)
		if err != nil {
			return made, err
		}
		for _, t := range types {
			key, _ := grantKey(t, hired, today)
			if key == "" {
				continue
			}
			n, err := a.grantOne(ctx, merchantID, uid, t, key, hired, today)
			if err != nil {
				return made, err
			}
			made += n
		}
	}
	return made, nil
}

// grantTooSoon says whether the grant of an anniversary (key) comes less
// than a year of service after the last one made (last): the hire date put
// right makes another anniversary, not a second grant that year (review
// 5b80f72 B16-14). The days are those the grants are for (their keys), not
// when they were written; and the first grant, made the day the months were
// served (first) and not on an anniversary, does not put the next
// anniversary off. Told by when the last was written, a kind given after 6
// months gave the second year's leave 6 months late, every year after too,
// and so did a kind set up between two anniversaries (review 21f1e0c
// B12b…B16-7).
func grantTooSoon(last, key, first string) bool {
	was, err1 := time.Parse("H2006-01-02", last)
	now, err2 := time.Parse("H2006-01-02", key)
	if err1 != nil || err2 != nil {
		return false
	}
	if last == first && now.After(was) {
		return false
	}
	return was.AddDate(1, 0, -2).After(now)
}

// grantYearOn says a year has gone by today since the last grant (its key):
// an anniversary that came too soon is made up for then. Its key stays the
// same until the next one, so it was refused every day of that year, and
// the year's leave was never given (review d70f746 B09…B23-3).
func grantYearOn(last string, today time.Time) bool {
	was, err := time.Parse("H2006-01-02", last)
	if err != nil {
		return true
	}
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	return !was.AddDate(1, 0, -2).After(day)
}

// grantServed says whether the last grant (its key) was already this
// anniversary's (key), given on another day: the hire date was put right
// after it. It was the one nearest to it, or the first one when it came
// before the months were served. Made up for a year later besides, and
// again on the next anniversary a few months after, it was a year's leave
// too much (review bea0966 B09…B23-1). A grant from before the person was
// hired is of an earlier time at the merchant.
func grantServed(last, key, first string, hired time.Time) bool {
	was, err1 := time.Parse("H2006-01-02", last)
	now, err2 := time.Parse("H2006-01-02", key)
	from, err3 := time.Parse("H2006-01-02", first)
	if err1 != nil || err2 != nil || err3 != nil || !was.Before(now) ||
		was.Before(time.Date(hired.Year(), hired.Month(), hired.Day(), 0, 0, 0, 0, time.UTC)) {
		return false
	}
	if !was.After(from) {
		return !now.After(from)
	}
	before := now.AddDate(-1, 0, 0)
	if before.Before(from) {
		before = from
	}
	return now.Sub(was) < was.Sub(before)
}

// grantOne makes one grant (and the expiry of what is not carried) unless
// it was made before. The person has been at work since hired.
func (a *App) grantOne(ctx context.Context, merchantID, userID int64, t *LeaveType, key string, hired, today time.Time) (int, error) {
	made := 0
	// the key of the grant of the day the kind's months were served (grantTooSoon)
	first := "H" + addMonths(hired, t.AfterMonths).Format("2006-01-02")
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one person's leave at a time
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, userID); err != nil {
			return err
		}
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leave_ledger WHERE merchant_id=$1 AND user_id=$2 AND type_id=$3
			AND kind='grant' AND grant_key=$4)`, merchantID, userID, t.ID, key).Scan(&done); err != nil || done {
			return err
		}
		// a year of service between grants on the anniversary: the hire date
		// put right (or the account's day taken for it until then) makes
		// another anniversary, not a second grant that year (grantTooSoon); it
		// is given once the year since the last is over
		if strings.HasPrefix(key, "H") {
			var last string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(max(grant_key), '') FROM leave_ledger WHERE merchant_id=$1 AND user_id=$2
				AND type_id=$3 AND kind='grant' AND grant_key LIKE 'H%'`, merchantID, userID, t.ID).Scan(&last); err != nil {
				return err
			}
			if grantServed(last, key, first, hired) || grantTooSoon(last, key, first) && !grantYearOn(last, today) {
				return nil
			}
		}
		var left float64
		var granted bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::float8, bool_or(kind = 'grant') IS TRUE FROM leave_ledger
			WHERE merchant_id=$1 AND user_id=$2 AND type_id=$3`, merchantID, userID, t.ID).Scan(&left, &granted); err != nil {
			return err
		}
		// what is left of the grants before, past the carry, goes
		if granted && round2(left-t.CarryMax) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, grant_key)
				VALUES ($1,$2,$3,'expire',$4,$5) ON CONFLICT DO NOTHING`, merchantID, userID, t.ID, -round2(left-t.CarryMax), key); err != nil {
				return err
			}
		}
		if *t.Yearly > 0 {
			tag, err := tx.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, grant_key)
				VALUES ($1,$2,$3,'grant',$4,$5) ON CONFLICT DO NOTHING`, merchantID, userID, t.ID, *t.Yearly, key)
			if err != nil {
				return err
			}
			made = int(tag.RowsAffected())
		}
		return nil
	})
	return made, err
}

// ---- who is off ----

// leaveOff is an approved leave in the books.
type leaveOff struct {
	requestID, userID, typeID int64
	starts, ends              time.Time
	typeCode, typeName        string
}

// approvedLeaves reads the approved leave of a merchant's people that
// overlaps [from, to); users narrows it (nil: everyone).
func approvedLeaves(ctx context.Context, q Querier, branchID int64, from, to time.Time, users []int64) ([]leaveOff, error) {
	var out []leaveOff
	err := rowsEach(ctx, q, `SELECT l.request_id, l.user_id, l.type_id, l.starts_at, l.ends_at, t.code, t.name FROM staff_leaves l
		JOIN leave_types t ON t.id = l.type_id
		WHERE l.merchant_id = (SELECT merchant_id FROM branches WHERE id=$1) AND l.status='approved'
			AND l.starts_at < $3 AND l.ends_at > $2 AND ($4::bigint[] IS NULL OR l.user_id = ANY($4))
		ORDER BY l.starts_at, l.id`, []any{branchID, from, to, users}, func(r pgx.Rows) error {
		var x leaveOff
		if err := r.Scan(&x.requestID, &x.userID, &x.typeID, &x.starts, &x.ends, &x.typeCode, &x.typeName); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// onLeaveAt is the people of a store's merchant on approved leave at t.
func onLeaveAt(ctx context.Context, q Querier, branchID int64, t time.Time) (map[int64]bool, error) {
	list, err := approvedLeaves(ctx, q, branchID, t, t.Add(time.Second), nil)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, x := range list {
		out[x.userID] = true
	}
	return out, nil
}

// AttendanceLeave is a leave on the attendance page (§6.5).
type AttendanceLeave struct {
	RequestID int64     `json:"request_id"`
	UserID    int64     `json:"user_id"`
	TypeCode  string    `json:"type_code"`
	TypeName  string    `json:"type_name"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
}

func attendanceLeaves(ctx context.Context, q Querier, branchID int64, from, to time.Time) ([]AttendanceLeave, error) {
	list, err := approvedLeaves(ctx, q, branchID, from, to, nil)
	if err != nil {
		return nil, err
	}
	out := []AttendanceLeave{}
	for _, x := range list {
		out = append(out, AttendanceLeave{RequestID: x.requestID, UserID: x.userID, TypeCode: x.typeCode, TypeName: x.typeName,
			StartsAt: x.starts, EndsAt: x.ends})
	}
	return out, nil
}

// serviceLeaveSpans is the approved leave of a store's service staff with
// an account, as stretches they cannot be booked (§6.5).
func serviceLeaveSpans(ctx context.Context, q Querier, branchID int64, staff []*ServiceStaff, from, to time.Time) ([]busySpan, []leaveOff, error) {
	byUser := map[int64][]int64{}
	var users []int64
	for _, s := range staff {
		if s.UserID != nil {
			if byUser[*s.UserID] == nil {
				users = append(users, *s.UserID)
			}
			byUser[*s.UserID] = append(byUser[*s.UserID], s.ID)
		}
	}
	if len(users) == 0 {
		return nil, nil, nil
	}
	list, err := approvedLeaves(ctx, q, branchID, from, to, users)
	if err != nil {
		return nil, nil, err
	}
	var out []busySpan
	for _, x := range list {
		for _, sid := range byUser[x.userID] {
			out = append(out, busySpan{staff: sid, from: x.starts, to: x.ends, kind: "leave"})
		}
	}
	return out, list, nil
}

// noteLeaveWork tells the approvers when someone on leave clocks on (§6.5:
// "请假日上班").
func (a *App) noteLeaveWork(ctx context.Context, u *User, branchID int64, now time.Time) error {
	list, err := approvedLeaves(ctx, a.DB, branchID, now, now.Add(time.Second), []int64{u.ID})
	if err != nil || len(list) == 0 {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := loadRequestRow(ctx, tx, list[0].requestID)
		if err != nil {
			return err
		}
		who, err := requestApprovers(ctx, tx, r.branchID, r.userID, r.approver == "owner")
		if err != nil {
			return err
		}
		return pushRequest(ctx, tx, who, r, "sys.push.rq.leave_work", u.DisplayName, "", true)
	})
}

// leaveNow is the person's leave at the time, if any: the workbench's line
// "你在休假" (§6.5).
type LeaveNow struct {
	RequestID int64     `json:"request_id"`
	TypeCode  string    `json:"type_code"`
	TypeName  string    `json:"type_name"`
	EndsAt    time.Time `json:"ends_at"`
	Last      string    `json:"last"`
}

func myLeaveNow(ctx context.Context, q Querier, b *rqBranch, userID int64, now time.Time) (*LeaveNow, error) {
	list, err := approvedLeaves(ctx, q, b.id, now, now.Add(time.Second), []int64{userID})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	x := list[0]
	return &LeaveNow{RequestID: x.requestID, TypeCode: x.typeCode, TypeName: x.typeName, EndsAt: x.ends,
		Last: x.ends.Add(-time.Second).In(b.loc).Format("2006-01-02")}, nil
}
