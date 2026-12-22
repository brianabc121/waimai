package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The rota (docs/STAFF_REQUEST_DESIGN.md §6.2, Q4): one sheet a week, a row
// a person, a cell a day. A week nobody has made yet is the template (the
// week as it usually is); the first change makes it, from the template, and
// from then on its shifts are its own. Bookings, leave and the checklists
// read who works when from here; the people see it once it is published.

// PermRotaManage: making and publishing the rota (§11).
const PermRotaManage = "rota.manage"

// rotaWho is a person of the rota: a staff account, or someone who serves
// guests without one (service_staff). Exactly one is set.
type rotaWho struct{ user, staff int64 }

func (w rotaWho) key() string {
	if w.user != 0 {
		return "u" + strconv.FormatInt(w.user, 10)
	}
	if w.staff != 0 {
		return "s" + strconv.FormatInt(w.staff, 10)
	}
	return ""
}

// args is the (user_id, staff_id) of the person; both nil: an open shift.
func (w rotaWho) args() (*int64, *int64) {
	switch {
	case w.user != 0:
		return &w.user, nil
	case w.staff != 0:
		return nil, &w.staff
	}
	return nil, nil
}

func parseWho(s string) (rotaWho, bool) {
	if len(s) < 2 {
		return rotaWho{}, false
	}
	id, err := strconv.ParseInt(s[1:], 10, 64)
	if err != nil || id <= 0 {
		return rotaWho{}, false
	}
	switch s[0] {
	case 'u':
		return rotaWho{user: id}, true
	case 's':
		return rotaWho{staff: id}, true
	}
	return rotaWho{}, false
}

func whoOf(user, staff *int64) rotaWho {
	if user != nil {
		return rotaWho{user: *user}
	}
	if staff != nil {
		return rotaWho{staff: *staff}
	}
	return rotaWho{}
}

// whoServes is the rota person of someone who serves guests.
func whoServes(s *ServiceStaff) rotaWho {
	if s.UserID != nil {
		return rotaWho{user: *s.UserID}
	}
	return rotaWho{staff: s.ID}
}

// RotaSpan is one stretch of a day: minutes from the day's midnight (a night
// shift ends past 1440), the shift's name (早班; "@all" is 全天) and the post.
type RotaSpan struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
	Post  string `json:"post"`
}

var rotaPostRe = regexp.MustCompile(`^(|station:\d+|custom:\d+|packing|rider|warehouse|pickup_point)$`)

func cleanRotaSpans(in []RotaSpan) ([]RotaSpan, error) {
	out := make([]RotaSpan, 0, len(in))
	for _, s := range in {
		s.Label, s.Post = strings.TrimSpace(s.Label), strings.TrimSpace(s.Post)
		switch {
		// it starts on its own day: one on the day after is that day's, where
		// its overlaps are checked (review 5b80f72 B16-35)
		case s.Start < 0 || s.Start > 1439 || s.End <= s.Start || s.End > s.Start+1440:
			return nil, ErrValidation("a shift starts within the day and lasts at most a day")
		case len([]rune(s.Label)) > 20:
			return nil, ErrValidation("a shift's name is at most 20 characters")
		// "|" parts the published week's entries (review 5b80f72 B16-36)
		case strings.Contains(s.Label, "|"):
			return nil, ErrValidation("a shift's name has no |")
		case !rotaPostRe.MatchString(s.Post):
			return nil, ErrValidation("unknown post")
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b RotaSpan) int { return a.Start - b.Start })
	if len(out) > 4 {
		return nil, ErrValidation("at most 4 shifts a day")
	}
	for i := 1; i < len(out); i++ {
		if out[i].Start < out[i-1].End {
			return nil, ErrValidation("the shifts of a day overlap")
		}
	}
	return out, nil
}

// postKeyOf is how a post is named in the rota: station:3, custom:5, packing …
func postKeyOf(p Post) string {
	switch {
	case p.Kind == PostStation && p.StationID != nil:
		return "station:" + strconv.FormatInt(*p.StationID, 10)
	case p.Kind == PostCustom && p.CustomPostID != nil:
		return "custom:" + strconv.FormatInt(*p.CustomPostID, 10)
	}
	return p.Kind
}

// mondayOf is the Monday of a day's week (the rota's weeks start on Monday).
func mondayOf(d time.Time) time.Time {
	back := (int(d.Weekday()) + 6) % 7
	return d.AddDate(0, 0, -back)
}

const dayFmt = "2006-01-02"

// at is minute m of a day in the store's time zone, however long the day.
func rotaAt(day time.Time, m int, loc *time.Location) time.Time {
	y, mo, d := day.Date()
	return time.Date(y, mo, d, 0, m, 0, 0, loc)
}

// ---- the template ----

type rotaTemplateRow struct {
	who     rotaWho
	weekday int
	span    RotaSpan
}

func loadRotaTemplates(ctx context.Context, q Querier, branchID int64) (map[string][7][]RotaSpan, error) {
	out := map[string][7][]RotaSpan{}
	err := rowsEach(ctx, q, `SELECT user_id, staff_id, weekday, start_min, end_min, label, post FROM rota_templates
		WHERE branch_id=$1 ORDER BY weekday, start_min`, []any{branchID}, func(r pgx.Rows) error {
		var u, s *int64
		var wd int
		var sp RotaSpan
		if err := r.Scan(&u, &s, &wd, &sp.Start, &sp.End, &sp.Label, &sp.Post); err != nil {
			return err
		}
		k := whoOf(u, s).key()
		w := out[k]
		w[wd] = append(w[wd], sp)
		out[k] = w
		return nil
	})
	return out, err
}

// lockRotaTemplate takes the store's template (and its least per post) for
// the transaction: two saves of one cell at once would each delete the old
// rows and both insert theirs (review 5b80f72 B16-8).
func lockRotaTemplate(ctx context.Context, tx pgx.Tx, branchID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('rota-template:' || $1::bigint::text))`, branchID)
	return err
}

// setTemplateDay replaces a person's template on a weekday.
func setTemplateDay(ctx context.Context, tx pgx.Tx, branchID int64, who rotaWho, weekday int, spans []RotaSpan) error {
	if err := lockRotaTemplate(ctx, tx, branchID); err != nil {
		return err
	}
	u, s := who.args()
	if _, err := tx.Exec(ctx, `DELETE FROM rota_templates WHERE branch_id=$1 AND user_id IS NOT DISTINCT FROM $2
		AND staff_id IS NOT DISTINCT FROM $3 AND weekday=$4`, branchID, u, s, weekday); err != nil {
		return err
	}
	for _, sp := range spans {
		if _, err := tx.Exec(ctx, `INSERT INTO rota_templates (branch_id, user_id, staff_id, weekday, start_min, end_min, label, post)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, branchID, u, s, weekday, sp.Start, sp.End, sp.Label, sp.Post); err != nil {
			return err
		}
	}
	return nil
}

// ---- making a week ----

// rotaInUse says the store keeps a rota: someone has a template, or a week was made.
func rotaInUse(ctx context.Context, q Querier, branchID int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_templates WHERE branch_id=$1)
		OR EXISTS (SELECT 1 FROM rota_weeks WHERE branch_id=$1)`, branchID).Scan(&ok)
	return ok, err
}

// makeWeek makes the week of monday from the template if nobody has yet.
// fill false makes it empty (a copy fills it next).
func makeWeek(ctx context.Context, tx pgx.Tx, branchID int64, loc *time.Location, monday time.Time, by *int64, fill bool) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO rota_weeks (branch_id, monday, made_by) VALUES ($1,$2::date,$3) ON CONFLICT DO NOTHING`,
		branchID, monday.Format(dayFmt), by)
	if err != nil || tag.RowsAffected() == 0 || !fill {
		return tag.RowsAffected() > 0, err
	}
	return true, fillFromTemplate(ctx, tx, branchID, loc, monday)
}

// fillFromTemplate adds the template's shifts to a made week, for the people
// still in the store.
func fillFromTemplate(ctx context.Context, tx pgx.Tx, branchID int64, loc *time.Location, monday time.Time) error {
	rows, err := tx.Query(ctx, `SELECT t.user_id, t.staff_id, t.weekday, t.start_min, t.end_min, t.label, t.post FROM rota_templates t
		WHERE t.branch_id=$1 AND (
			(t.user_id IS NOT NULL AND EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id = r.user_id
				WHERE r.user_id = t.user_id AND r.branch_id = t.branch_id AND u.active AND u.deleted_at IS NULL))
			OR (t.staff_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_staff s WHERE s.id = t.staff_id AND s.active)))`, branchID)
	if err != nil {
		return err
	}
	tmpl, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rotaTemplateRow, error) {
		var t rotaTemplateRow
		var u, s *int64
		err := r.Scan(&u, &s, &t.weekday, &t.span.Start, &t.span.End, &t.span.Label, &t.span.Post)
		t.who = whoOf(u, s)
		return t, err
	})
	if err != nil {
		return err
	}
	for i := 0; i < 7; i++ {
		day := monday.AddDate(0, 0, i)
		for _, t := range tmpl {
			if t.weekday != int(day.Weekday()) {
				continue
			}
			if err := addRotaShift(ctx, tx, branchID, loc, monday, day, t.who, t.span, "template"); err != nil {
				return err
			}
		}
	}
	return nil
}

func addRotaShift(ctx context.Context, tx pgx.Tx, branchID int64, loc *time.Location, monday, day time.Time, who rotaWho, sp RotaSpan, source string) error {
	u, s := who.args()
	_, err := tx.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, staff_id, open, start_min, end_min, starts_at, ends_at,
		label, post, source) VALUES ($1,$2::date,$3::date,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, branchID, monday.Format(dayFmt), day.Format(dayFmt),
		u, s, u == nil && s == nil, sp.Start, sp.End, rotaAt(day, sp.Start, loc), rotaAt(day, sp.End, loc), sp.Label, sp.Post, source)
	return err
}

// refilledWeek: a week filled again (copy, template) next to what a leave,
// a swap, a pickup or overtime made of it, which stayed. A shift filled in
// that one of those already holds (the same day, times, name and post, the
// same person's or taken from them) goes; the people on an approved leave
// then, whose shifts have no mark of it, have them given up or kept as
// approving does by default (review 5b80f72 B16-1).
func refilledWeek(ctx context.Context, tx pgx.Tx, branchID int64, loc *time.Location, monday time.Time) error {
	m := monday.Format(dayFmt)
	if _, err := tx.Exec(ctx, `DELETE FROM rota_shifts n USING rota_shifts k
		WHERE n.branch_id=$1 AND n.monday=$2::date AND n.source IN ('template', 'copy') AND n.leave_request_id IS NULL
			AND k.branch_id=$1 AND k.monday=$2::date AND k.id <> n.id AND (k.leave_request_id IS NOT NULL OR k.source IN ('swap', 'pickup', 'overtime'))
			AND k.day = n.day AND k.start_min = n.start_min AND k.end_min = n.end_min AND k.label = n.label AND k.post = n.post
			AND ((n.user_id IS NOT NULL AND (n.user_id = k.user_id OR n.user_id = k.from_user_id))
				OR (n.staff_id IS NOT NULL AND n.staff_id = k.staff_id)
				OR (n.open AND k.source = 'pickup'))`, branchID, m); err != nil {
		return err
	}
	sunday := monday.AddDate(0, 0, 7)
	rows, err := tx.Query(ctx, `SELECT l.request_id, l.user_id, l.unit, l.starts_at, l.ends_at FROM staff_leaves l
		WHERE l.status='approved' AND l.starts_at < $3 AND l.ends_at > $2
			AND l.branch_id IN (SELECT id FROM branches WHERE merchant_id = (SELECT merchant_id FROM branches WHERE id=$1))
			AND EXISTS (SELECT 1 FROM rota_shifts s WHERE s.branch_id=$1 AND s.monday=$4::date AND s.user_id = l.user_id)`,
		branchID, rotaAt(monday, 0, loc).Add(-24*time.Hour), rotaAt(sunday, 0, loc).Add(24*time.Hour), m)
	if err != nil {
		return err
	}
	type lv struct {
		request, user int64
		unit          string
		starts, ends  time.Time
	}
	leaves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (lv, error) {
		var x lv
		return x, r.Scan(&x.request, &x.user, &x.unit, &x.starts, &x.ends)
	})
	if err != nil {
		return err
	}
	for _, l := range leaves {
		if err := leaveDefaultShifts(ctx, tx, []int64{branchID}, l.request, l.user, l.unit, l.starts, l.ends); err != nil {
			return err
		}
	}
	return nil
}

// makeWeeksFor makes the weeks of [first, last] (a leave asked for) where
// the store keeps a rota, so that each shift in it has its number.
func makeWeeksFor(ctx context.Context, tx pgx.Tx, branchID int64, loc *time.Location, first, last time.Time, by *int64) error {
	use, err := rotaInUse(ctx, tx, branchID)
	if err != nil || !use {
		return err
	}
	for m := mondayOf(first); !m.After(last); m = m.AddDate(0, 0, 7) {
		if _, err := makeWeek(ctx, tx, branchID, loc, m, by, true); err != nil {
			return err
		}
	}
	return nil
}

// ---- who works when ----

// RotaShift is one shift of the rota.
type RotaShift struct {
	ID      int64  `json:"id"` // 0: from the template, the week not made yet
	Day     string `json:"day"`
	Who     string `json:"who"` // u12, s5; "" open
	Open    bool   `json:"open"`
	FromWho string `json:"from_who,omitempty"`
	RotaSpan
	Source         string `json:"source"`
	LeaveRequestID *int64 `json:"leave_request_id,omitempty"`
	// Changed: not as the people were last sent
	Changed bool `json:"changed,omitempty"`
}

func (s *RotaShift) entry() string {
	return fmt.Sprintf("%s|%d|%d|%s|%s", s.Day, s.Start, s.End, s.Label, s.Post)
}

// rotaDays is the shifts of [from, to]: those of made weeks, and the
// template's for the days of weeks not made.
type rotaDays struct {
	made   map[string]bool // Mondays
	tmpl   map[string][7][]RotaSpan
	shifts []*RotaShift
	byCell map[string][]*RotaShift // who|day
}

func loadRotaDays(ctx context.Context, q Querier, branchID int64, loc *time.Location, from, to time.Time) (*rotaDays, error) {
	rd := &rotaDays{made: map[string]bool{}}
	m0, m1 := mondayOf(from).Format(dayFmt), mondayOf(to).Format(dayFmt)
	if err := rowsEach(ctx, q, `SELECT to_char(monday, 'YYYY-MM-DD') FROM rota_weeks WHERE branch_id=$1 AND monday BETWEEN $2::date AND $3::date`,
		[]any{branchID, m0, m1}, func(r pgx.Rows) error {
			var m string
			if err := r.Scan(&m); err != nil {
				return err
			}
			rd.made[m] = true
			return nil
		}); err != nil {
		return nil, err
	}
	var err error
	if rd.tmpl, err = loadRotaTemplates(ctx, q, branchID); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT id, to_char(day, 'YYYY-MM-DD'), user_id, staff_id, open, from_user_id, start_min, end_min,
		label, post, source, leave_request_id FROM rota_shifts WHERE branch_id=$1 AND day BETWEEN $2::date AND $3::date
		ORDER BY day, start_min, id`, []any{branchID, from.Format(dayFmt), to.Format(dayFmt)}, func(r pgx.Rows) error {
		s := &RotaShift{}
		var u, st, fu *int64
		if err := r.Scan(&s.ID, &s.Day, &u, &st, &s.Open, &fu, &s.Start, &s.End, &s.Label, &s.Post, &s.Source, &s.LeaveRequestID); err != nil {
			return err
		}
		s.Who = whoOf(u, st).key()
		if fu != nil {
			s.FromWho = rotaWho{user: *fu}.key()
		}
		rd.shifts = append(rd.shifts, s)
		return nil
	}); err != nil {
		return nil, err
	}
	// the days of weeks not made: the template
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if rd.made[mondayOf(d).Format(dayFmt)] {
			continue
		}
		for who, week := range rd.tmpl {
			for _, sp := range week[int(d.Weekday())] {
				rd.shifts = append(rd.shifts, &RotaShift{Day: d.Format(dayFmt), Who: who, RotaSpan: sp, Source: "template"})
			}
		}
	}
	sort.SliceStable(rd.shifts, func(i, j int) bool {
		a, b := rd.shifts[i], rd.shifts[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		return a.Start < b.Start
	})
	rd.byCell = map[string][]*RotaShift{}
	for _, s := range rd.shifts {
		rd.byCell[s.Who+"|"+s.Day] = append(rd.byCell[s.Who+"|"+s.Day], s)
	}
	return rd, nil
}

// of is a person's shifts on a day.
func (rd *rotaDays) of(who string, day string) []*RotaShift {
	return rd.byCell[who+"|"+day]
}

// spans is a person's hours on a day (bookings), and whether the day is
// not as the template has it (its own hours, "Own" on the calendar).
func (rd *rotaDays) spans(who string, day time.Time) ([]Span, bool) {
	k := day.Format(dayFmt)
	out := []Span{}
	for _, s := range rd.of(who, k) {
		out = append(out, Span{s.Start, s.End})
	}
	own := false
	if rd.made[mondayOf(day).Format(dayFmt)] {
		t := rd.tmpl[who][int(day.Weekday())]
		own = len(t) != len(out)
		for i := 0; !own && i < len(t); i++ {
			own = t[i].Start != out[i][0] || t[i].End != out[i][1]
		}
	}
	return out, own
}

// scheduled says the person is on the rota at all (a template, or a shift
// in the days): only then do days without a shift not count as leave.
func (rd *rotaDays) scheduled(who string) bool {
	for _, d := range rd.tmpl[who] {
		if len(d) > 0 {
			return true
		}
	}
	for _, s := range rd.shifts {
		if s.Who == who || s.FromWho == who && s.LeaveRequestID != nil {
			return true
		}
	}
	return false
}

// ---- the week as the back office sees it ----

// RotaPerson is one row of the sheet.
type RotaPerson struct {
	Who     string `json:"who"`
	UserID  *int64 `json:"user_id"`
	StaffID *int64 `json:"staff_id"`
	Name    string `json:"name"`
	Role    string `json:"role"` // owner, manager, cashier, staff; "" no account
	Posts   []Post `json:"posts"`
	// Group: the row's group (manager, a post key, desk, service, none)
	Group string  `json:"group"`
	Hours float64 `json:"hours"`
	Over  bool    `json:"over"`
}

// RotaGroup is one group of rows: a post (Name for stations and the
// owner's other posts) or manager / desk / service / none.
type RotaGroup struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// RotaChoice is a shift to pick with a tap: the store's shifts, or its hours.
type RotaChoice struct {
	RotaSpan
	Color string `json:"color"`
}

// RotaMin is a least number of people (§6.2).
type RotaMin struct {
	ID    int64  `json:"id"`
	Post  string `json:"post"`
	Days  int    `json:"days"` // bit 0 Sunday … bit 6 Saturday
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
	Min   int    `json:"min"`
}

// RotaShort is a stretch with fewer people than the least.
type RotaShort struct {
	Day   string `json:"day"`
	Post  string `json:"post"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
	Have  int    `json:"have"`
	Min   int    `json:"min"`
}

// RotaLeave is a leave over the week; Mine / office: its kind.
type RotaLeave struct {
	Who       string    `json:"who"`
	RequestID int64     `json:"request_id"`
	No        string    `json:"no,omitempty"`
	TypeCode  string    `json:"type_code,omitempty"`
	TypeName  string    `json:"type_name,omitempty"`
	First     string    `json:"first"`
	Last      string    `json:"last"`
	Unit      string    `json:"unit"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Approved  bool      `json:"approved"`
}

// RotaClash is a shift that overlaps one of the person's in another store.
type RotaClash struct {
	Who   string `json:"who"`
	Day   string `json:"day"`
	Start int    `json:"start"`
	Store string `json:"store"`
}

// RotaWeek is the sheet of one week.
type RotaWeek struct {
	Monday   string       `json:"monday"`
	Days     []string     `json:"days"`
	Today    string       `json:"today"`
	Made     bool         `json:"made"`
	People   []RotaPerson `json:"people"`
	Groups   []RotaGroup  `json:"groups"`
	Shifts   []*RotaShift `json:"shifts"`
	Leaves   []RotaLeave  `json:"leaves"`
	Short    []RotaShort  `json:"short"`
	Clashes  []RotaClash  `json:"clashes"`
	Choices  []RotaChoice `json:"choices"`
	Mins     []RotaMin    `json:"mins"`
	HoursMax int          `json:"hours_max"`
	Grace    int          `json:"grace"`
	// published: when, by whom; Changes: people whose shifts are not as sent
	PublishedAt  *time.Time `json:"published_at"`
	PublishedBy  string     `json:"published_by"`
	Changes      int        `json:"changes"`
	ChangedCells []string   `json:"changed_cells"` // "u12|2026-12-08"
	// Asks: leave asked for over the week, waiting
	Asks []RotaLeave `json:"asks"`
	// HasTemplate: someone has a template (按每周模板排 means something)
	HasTemplate bool `json:"has_template"`
	Service     bool `json:"service"`
}

type rotaPeople struct {
	people []RotaPerson
	groups []RotaGroup
}

// loadRotaPeople is the rows of the sheet: everyone on the staff, and the
// people who serve guests without an account.
func loadRotaPeople(ctx context.Context, q Querier, branchID int64) (*rotaPeople, error) {
	rp := &rotaPeople{}
	rows, err := q.Query(ctx, `SELECT u.id, u.display_name, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY CASE r.role WHEN 'owner' THEN 0 WHEN 'manager' THEN 1 ELSE 2 END, u.id`, branchID)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RotaPerson, error) {
		var p RotaPerson
		var id int64
		err := r.Scan(&id, &p.Name, &p.Role)
		p.UserID, p.Who = &id, rotaWho{user: id}.key()
		return p, err
	})
	if err != nil {
		return nil, err
	}
	posts, err := loadPosts(ctx, q, `p.branch_id=$1`, branchID)
	if err != nil {
		return nil, err
	}
	// people with an account who serve guests (a hairdresser without a post)
	serves := map[int64]bool{}
	if err := rowsEach(ctx, q, `SELECT user_id FROM service_staff WHERE branch_id=$1 AND active AND user_id IS NOT NULL`, []any{branchID},
		func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			serves[id] = true
			return err
		}); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	group := func(key, kind, name string) {
		if !seen[key] {
			seen[key] = true
			rp.groups = append(rp.groups, RotaGroup{Key: key, Kind: kind, Name: name})
		}
	}
	// the groups in a steady order: managers, the posts (in the kitchen's
	// order), the order takers, those who serve, the rest
	group("manager", "manager", "")
	var postGroups []RotaGroup
	pseen := map[string]bool{}
	for i := range people {
		p := &people[i]
		p.Posts = posts[postKey{*p.UserID, branchID}]
		if p.Posts == nil {
			p.Posts = []Post{}
		}
		for _, x := range p.Posts {
			if k := postKeyOf(x); !pseen[k] {
				pseen[k] = true
				postGroups = append(postGroups, RotaGroup{Key: k, Kind: x.Kind, Name: x.StationName + x.CustomName})
			}
		}
		switch {
		case p.Role == "owner" || p.Role == "manager":
			p.Group = "manager"
		case len(p.Posts) > 0:
			p.Group = postKeyOf(p.Posts[0])
		case serves[*p.UserID]:
			p.Group = "service"
		case p.Role == "cashier":
			p.Group = "desk"
		default:
			p.Group = "none"
		}
	}
	order := map[string]int{PostStation: 0, PostCustom: 1, PostPacking: 2, PostWarehouse: 3, PostPickup: 4, PostRider: 5}
	sort.SliceStable(postGroups, func(i, j int) bool { return order[postGroups[i].Kind] < order[postGroups[j].Kind] })
	for _, g := range postGroups {
		group(g.Key, g.Kind, g.Name)
	}
	group("desk", "desk", "")
	// those who serve without an account
	if err := rowsEach(ctx, q, `SELECT id, name FROM service_staff WHERE branch_id=$1 AND active AND user_id IS NULL ORDER BY sort, id`,
		[]any{branchID}, func(r pgx.Rows) error {
			var p RotaPerson
			var id int64
			if err := r.Scan(&id, &p.Name); err != nil {
				return err
			}
			p.StaffID, p.Who, p.Group, p.Posts = &id, rotaWho{staff: id}.key(), "service", []Post{}
			people = append(people, p)
			return nil
		}); err != nil {
		return nil, err
	}
	group("service", "service", "")
	group("none", "none", "")
	rp.people = people
	return rp, nil
}

func (rp *rotaPeople) has(who string) bool {
	return slices.ContainsFunc(rp.people, func(p RotaPerson) bool { return p.Who == who })
}

func rotaHoursMax(ctx context.Context, q Querier, branchID int64) (int, error) {
	n := 48
	err := q.QueryRow(ctx, `SELECT week_hours_max FROM rota_settings WHERE branch_id=$1`, branchID).Scan(&n)
	if isNoRows(err) {
		return 48, nil
	}
	return n, err
}

func loadRotaMins(ctx context.Context, q Querier, branchID int64) ([]RotaMin, error) {
	rows, err := q.Query(ctx, `SELECT id, post, days, start_min, end_min, label, min_people FROM rota_min_staff WHERE branch_id=$1
		ORDER BY start_min, post, id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RotaMin, error) {
		var m RotaMin
		return m, r.Scan(&m.ID, &m.Post, &m.Days, &m.Start, &m.End, &m.Label, &m.Min)
	})
}

// rotaChoices is what a cell offers with a tap: the store's shifts when it
// has them on (and the whole day across them), else its opening hours.
func rotaChoices(ctx context.Context, q Querier, b *Branch) ([]RotaChoice, error) {
	out := []RotaChoice{}
	var on bool
	if err := q.QueryRow(ctx, `SELECT work_shifts_on FROM branches WHERE id=$1`, b.ID).Scan(&on); err != nil {
		return nil, err
	}
	if on {
		p, err := workShiftCurrent(ctx, q, b.ID)
		if err != nil {
			return nil, err
		}
		if p != nil && p.Enabled && len(p.Shifts) > 0 {
			ds := clockMin(p.DayStart)
			lo, hi := 2880, 0
			for _, s := range p.Shifts {
				st := (ds + s.StartOff) % 1440
				en := st + (s.EndOff - s.StartOff)
				out = append(out, RotaChoice{RotaSpan: RotaSpan{Start: st, End: en, Label: s.Name}, Color: s.Color})
				lo, hi = min(lo, st), max(hi, en)
			}
			if len(p.Shifts) > 1 && hi-lo <= 1440 {
				out = append(out, RotaChoice{RotaSpan: RotaSpan{Start: lo, End: hi, Label: "@all"}})
			}
			return out, nil
		}
	}
	for _, s := range b.storeSpans() {
		out = append(out, RotaChoice{RotaSpan: RotaSpan{Start: s[0], End: s[1]}})
	}
	return out, nil
}

// publishedOf reads what the people of a week were last sent.
func publishedOf(ctx context.Context, q Querier, branchID int64, monday string) (map[string][]string, *time.Time, string, int, error) {
	var snap map[string][]string
	var at *time.Time
	var by string
	var version int
	err := q.QueryRow(ctx, `SELECT w.published, w.published_at, COALESCE(u.display_name, ''), w.version FROM rota_weeks w
		LEFT JOIN users u ON u.id = w.published_by WHERE w.branch_id=$1 AND w.monday=$2::date`, branchID, monday).
		Scan(&snap, &at, &by, &version)
	if isNoRows(err) {
		return nil, nil, "", 0, nil
	}
	return snap, at, by, version, err
}

// snapshotOf is the week's shifts as sent to the people: by person, and the
// open ones under "open".
func snapshotOf(shifts []*RotaShift) map[string][]string {
	out := map[string][]string{}
	for _, s := range shifts {
		k := s.Who
		if s.Open {
			k = "open"
		}
		out[k] = append(out[k], s.entry())
	}
	for k := range out {
		slices.Sort(out[k])
	}
	return out
}

// RotaWeekOf reads the sheet of the week of day.
func (a *App) RotaWeekOf(ctx context.Context, u *User, branchID int64, day, lang string, now time.Time) (*RotaWeek, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	d := now.In(loc)
	if day != "" {
		if d, err = time.ParseInLocation(dayFmt, day, loc); err != nil {
			return nil, ErrValidation("week is a day like 2026-12-07")
		}
	}
	monday := mondayOf(time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc))
	sunday := monday.AddDate(0, 0, 6)
	out := &RotaWeek{Monday: monday.Format(dayFmt), Today: now.In(loc).Format(dayFmt), Shifts: []*RotaShift{}, Leaves: []RotaLeave{},
		Short: []RotaShort{}, Clashes: []RotaClash{}, ChangedCells: []string{}, Asks: []RotaLeave{}}
	for i := 0; i < 7; i++ {
		out.Days = append(out.Days, monday.AddDate(0, 0, i).Format(dayFmt))
	}
	rp, err := loadRotaPeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.People, out.Groups = rp.people, rp.groups
	rd, err := loadRotaDays(ctx, a.DB, branchID, loc, monday, sunday)
	if err != nil {
		return nil, err
	}
	out.Made = rd.made[out.Monday]
	out.HasTemplate = len(rd.tmpl) > 0
	for _, s := range rd.shifts {
		if s.Open || rp.has(s.Who) {
			out.Shifts = append(out.Shifts, s)
		}
	}
	if out.Grace, err = rotaGrace(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.HoursMax, err = rotaHoursMax(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	hours := map[string]float64{}
	for _, s := range out.Shifts {
		if !s.Open {
			hours[s.Who] += float64(s.End-s.Start) / 60
		}
	}
	for i := range out.People {
		p := &out.People[i]
		p.Hours = round2(hours[p.Who])
		p.Over = p.Hours > float64(out.HoursMax)
	}
	if out.Choices, err = rotaChoices(ctx, a.DB, b); err != nil {
		return nil, err
	}
	if out.Mins, err = loadRotaMins(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	out.Short = rotaShort(out.Shifts, out.Mins, monday, nil)
	// leave over the week (approved, and asked for)
	if out.Leaves, out.Asks, err = a.rotaLeaves(ctx, a.DB, branchID, lang, monday, sunday.AddDate(0, 0, 1), true); err != nil {
		return nil, err
	}
	// what the people were last sent
	snap, at, by, _, err := publishedOf(ctx, a.DB, branchID, out.Monday)
	if err != nil {
		return nil, err
	}
	out.PublishedAt, out.PublishedBy = at, by
	if at != nil {
		now := snapshotOf(out.Shifts)
		changed := map[string]bool{}
		cells := map[string]bool{}
		for _, s := range out.Shifts {
			k := s.Who
			if s.Open {
				k = "open"
			}
			if !slices.Contains(snap[k], s.entry()) {
				s.Changed = true
				changed[k] = true
				cells[k+"|"+s.Day] = true
			}
		}
		for k, list := range snap {
			for _, e := range list {
				if !slices.Contains(now[k], e) {
					changed[k] = true
					cells[k+"|"+strings.SplitN(e, "|", 2)[0]] = true
				}
			}
		}
		delete(changed, "open")
		out.Changes = len(changed)
		for c := range cells {
			out.ChangedCells = append(out.ChangedCells, c)
		}
		slices.Sort(out.ChangedCells)
	}
	// the same person in another store at the same time
	if err := rowsEach(ctx, a.DB, `SELECT s.user_id, to_char(s.starts_at AT TIME ZONE $4, 'YYYY-MM-DD'), s.starts_at, s.ends_at, b.name
		FROM rota_shifts s JOIN branches b ON b.id = s.branch_id
		WHERE s.branch_id <> $1 AND s.user_id IS NOT NULL AND s.starts_at < $3 AND s.ends_at > $2
		AND EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.user_id = s.user_id AND r.branch_id = $1)`,
		[]any{branchID, monday, sunday.AddDate(0, 0, 2), b.Timezone}, func(r pgx.Rows) error {
			var uid int64
			var dd, store string
			var from, to time.Time
			if err := r.Scan(&uid, &dd, &from, &to, &store); err != nil {
				return err
			}
			who := rotaWho{user: uid}.key()
			for _, s := range out.Shifts {
				day, _ := time.ParseInLocation(dayFmt, s.Day, loc)
				if s.Who == who && rotaAt(day, s.Start, loc).Before(to) && from.Before(rotaAt(day, s.End, loc)) {
					out.Clashes = append(out.Clashes, RotaClash{Who: who, Day: s.Day, Start: s.Start, Store: store})
				}
			}
			return nil
		}); err != nil {
		return nil, err
	}
	out.Service = b.SellsServices()
	return out, nil
}

// rotaShort is where a week has fewer people than the least (§6.2): a
// shift counts for a rule on its day when it is of the post (any post for
// a rule without one) and covers the rule's stretch. skip leaves out
// shifts (a person going on leave).
func rotaShort(shifts []*RotaShift, mins []RotaMin, monday time.Time, skip func(*RotaShift) bool) []RotaShort {
	out := []RotaShort{}
	for i := 0; i < 7; i++ {
		day := monday.AddDate(0, 0, i)
		k := day.Format(dayFmt)
		for _, m := range mins {
			if m.Days&(1<<int(day.Weekday())) == 0 {
				continue
			}
			have := 0
			for _, s := range shifts {
				if s.Day == k && !s.Open && (m.Post == "" || s.Post == m.Post) && s.Start <= m.Start && s.End >= m.End &&
					(skip == nil || !skip(s)) {
					have++
				}
			}
			if have < m.Min {
				out = append(out, RotaShort{Day: k, Post: m.Post, Start: m.Start, End: m.End, Label: m.Label, Have: have, Min: m.Min})
			}
		}
	}
	return out
}

// rotaLeaves reads the leave over [from, to): approved, and (asks) waiting.
// full: with the kind and the number (the back office, the person's own).
func (a *App) rotaLeaves(ctx context.Context, q Querier, branchID int64, lang string, from, to time.Time, full bool) ([]RotaLeave, []RotaLeave, error) {
	b, err := loadRqBranch(ctx, q, branchID)
	if err != nil {
		return nil, nil, err
	}
	list, err := a.leaveTypes(ctx, q, b, lang, false)
	if err != nil {
		return nil, nil, err
	}
	types := map[int64]*LeaveType{}
	for _, t := range list {
		types[t.ID] = t
	}
	leaves, asks := []RotaLeave{}, []RotaLeave{}
	// approved at another of the merchant's stores too: the person is away
	// here as well (review 5b80f72 B16-2). Of the people of this store only:
	// the leave of everyone at the merchant's other stores came with it,
	// people this store has nothing to do with (review 21f1e0c B12b…B16-6).
	err = rowsEach(ctx, q, `SELECT l.user_id, l.request_id, r.no, r.kind, l.type_id, to_char(l.first_day, 'YYYY-MM-DD'),
		to_char(l.last_day, 'YYYY-MM-DD'), l.unit, l.starts_at, l.ends_at, l.status
		FROM staff_leaves l JOIN staff_requests r ON r.id = l.request_id
		WHERE l.status IN ('asked', 'approved') AND l.starts_at < $3 AND l.ends_at > $2
		AND (l.branch_id=$1 OR (l.status = 'approved'
			AND l.branch_id IN (SELECT id FROM branches WHERE merchant_id = (SELECT merchant_id FROM branches WHERE id=$1))
			AND l.user_id IN (SELECT user_id FROM user_branch_roles WHERE branch_id=$1)))
		AND (l.status = 'approved' OR r.status = 'pending') ORDER BY l.starts_at`, []any{branchID, from, to}, func(r pgx.Rows) error {
		var x RotaLeave
		var uid, typeID int64
		var no int
		var kind, status string
		if err := r.Scan(&uid, &x.RequestID, &no, &kind, &typeID, &x.First, &x.Last, &x.Unit, &x.StartsAt, &x.EndsAt, &status); err != nil {
			return err
		}
		x.Who, x.Approved = rotaWho{user: uid}.key(), status == "approved"
		if full {
			x.No = requestNo(kind, no)
			if t := types[typeID]; t != nil {
				x.TypeCode, x.TypeName = t.Code, t.Name
			}
		}
		if x.Approved {
			leaves = append(leaves, x)
		} else {
			asks = append(asks, x)
		}
		return nil
	})
	return leaves, asks, err
}

// ---- changing the sheet ----

// rotaWeekFor checks a day and makes its week (from the template).
func (a *App) rotaWeekFor(ctx context.Context, tx pgx.Tx, b *Branch, u *User, day string) (time.Time, time.Time, error) {
	loc := b.location()
	d, err := time.ParseInLocation(dayFmt, day, loc)
	if err != nil {
		return d, d, ErrValidation("day is like 2026-12-07")
	}
	monday := mondayOf(d)
	if _, err = makeWeek(ctx, tx, b.ID, loc, monday, &u.ID, true); err != nil {
		return d, monday, err
	}
	return d, monday, lockRotaWeek(ctx, tx, b.ID, monday)
}

// lockRotaWeek makes the changes to one week of a store's rota go one at a
// time: two saving the same cell at once would otherwise both delete the
// old shifts and both add theirs (codex review 08d6ec0 M13). Saving a cell,
// filling the week and publishing take it, after the week is made.
func lockRotaWeek(ctx context.Context, tx pgx.Tx, branchID int64, monday time.Time) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM rota_weeks WHERE branch_id=$1 AND monday=$2::date FOR UPDATE`, branchID, monday.Format(dayFmt))
	return err
}

func rotaChanged(ctx context.Context, tx pgx.Tx, branchID int64, u *User, action string, detail map[string]any) error {
	if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "rota."+action, detail); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID})
}

// RotaCellInput is a person's shifts on a day.
type RotaCellInput struct {
	Day    string     `json:"day"`
	Who    string     `json:"who"`
	Shifts []RotaSpan `json:"shifts"`
}

// SetRotaCell replaces a person's shifts on a day.
func (a *App) SetRotaCell(ctx context.Context, u *User, branchID int64, in RotaCellInput) error {
	spans, err := cleanRotaSpans(in.Shifts)
	if err != nil {
		return err
	}
	who, ok := parseWho(in.Who)
	if !ok {
		return ErrValidation("who is u<user> or s<person>")
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return err
	}
	rp, err := loadRotaPeople(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	if !rp.has(who.key()) {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		day, monday, err := a.rotaWeekFor(ctx, tx, b, u, in.Day)
		if err != nil {
			return err
		}
		uid, sid := who.args()
		if _, err := tx.Exec(ctx, `DELETE FROM rota_shifts WHERE branch_id=$1 AND day=$2::date AND user_id IS NOT DISTINCT FROM $3
			AND staff_id IS NOT DISTINCT FROM $4`, branchID, in.Day, uid, sid); err != nil {
			return err
		}
		for _, sp := range spans {
			if err := addRotaShift(ctx, tx, branchID, b.location(), monday, day, who, sp, "manual"); err != nil {
				return err
			}
		}
		return rotaChanged(ctx, tx, branchID, u, "cell", map[string]any{"day": in.Day, "who": in.Who, "shifts": spans})
	})
}

// RotaShiftAct lets a shift go (open: anyone of the post may take it), gives
// one to someone (assign, who), or takes an open one away (delete).
func (a *App) RotaShiftAct(ctx context.Context, u *User, branchID, id int64, action, whoKey string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := loadRotaRow(ctx, tx, branchID, id, true)
		if errors.Is(err, errSwapGone) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		holder, open, day := x.user, x.open, x.day
		was := whoOf(x.user, x.staff).key()
		if open {
			was = "open"
		}
		switch action {
		case "open":
			if open {
				return ErrInvalidState("this shift is open already")
			}
			// open again: the post is told again (review 5b80f72 B16-7)
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=true, from_user_id=COALESCE(user_id, from_user_id), user_id=NULL, staff_id=NULL,
				announced_at=NULL WHERE id=$1`, id); err != nil {
				return err
			}
		case "assign":
			who, ok := parseWho(whoKey)
			if !ok {
				return ErrValidation("who is u<user> or s<person>")
			}
			rp, err := loadRotaPeople(ctx, tx, branchID)
			if err != nil {
				return err
			}
			if !rp.has(who.key()) {
				return ErrNotFound
			}
			uid, sid := who.args()
			// not to someone at work or on leave then, as a leave's or a
			// swap's shift is not (review 5b80f72 B16-29)
			if uid != nil && (holder == nil || *holder != *uid) {
				if err := freeFor(ctx, tx, *uid, x.starts, x.ends, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=false, user_id=$2, staff_id=$3,
				from_user_id=CASE WHEN user_id IS DISTINCT FROM $2 THEN COALESCE(user_id, from_user_id) ELSE from_user_id END WHERE id=$1`,
				id, uid, sid); err != nil {
				return err
			}
			if uid != nil && (holder == nil || *holder != *uid) {
				// the week they were sent shows it, as the push says (review
				// 5b80f72 B16-25)
				if err := patchPublished(ctx, tx, branchID, []snapMove{{x.monday, x.entry(), was, who.key()}}); err != nil {
					return err
				}
				if err := pushRota(ctx, tx, []int64{*uid}, "sys.push.ro.given", day, branchID); err != nil {
					return err
				}
			}
		case "delete":
			// only an open shift: someone's is given up first (review
			// 5b80f72 B16-30)
			if !open {
				return ErrInvalidState("only an open shift is taken away: let it go first")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM rota_shifts WHERE id=$1`, id); err != nil {
				return err
			}
		default:
			return ErrValidation("action is open, assign or delete")
		}
		return rotaChanged(ctx, tx, branchID, u, "shift_"+action, map[string]any{"shift_id": id, "who": whoKey})
	})
}

// RotaWeekAct fills a week: copy (last week's), template (the template's),
// or saves it as the template (save_template).
func (a *App) RotaWeekAct(ctx context.Context, u *User, branchID int64, day, action string) error {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return err
	}
	loc := b.location()
	d, err := time.ParseInLocation(dayFmt, day, loc)
	if err != nil {
		return ErrValidation("week is a day like 2026-12-07")
	}
	monday := mondayOf(d)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		switch action {
		case "copy", "template":
			if _, err := makeWeek(ctx, tx, branchID, loc, monday, &u.ID, false); err != nil {
				return err
			}
			if err := lockRotaWeek(ctx, tx, branchID, monday); err != nil {
				return err
			}
			// what a leave, a swap, a pickup or overtime made of the week stays:
			// filled again, the people on leave are not put back on their shifts
			// and who took them keeps them (review 5b80f72 B16-1)
			if _, err := tx.Exec(ctx, `DELETE FROM rota_shifts WHERE branch_id=$1 AND monday=$2::date AND leave_request_id IS NULL
				AND source NOT IN ('swap', 'pickup', 'overtime')`, branchID, monday.Format(dayFmt)); err != nil {
				return err
			}
			if action == "template" {
				if err := fillFromTemplate(ctx, tx, branchID, loc, monday); err != nil {
					return err
				}
				if err := refilledWeek(ctx, tx, branchID, loc, monday); err != nil {
					return err
				}
				break
			}
			prev := monday.AddDate(0, 0, -7)
			rd, err := loadRotaDays(ctx, tx, branchID, loc, prev, prev.AddDate(0, 0, 6))
			if err != nil {
				return err
			}
			rp, err := loadRotaPeople(ctx, tx, branchID)
			if err != nil {
				return err
			}
			for _, s := range rd.shifts {
				// overtime was that week's only (review 5b80f72 B16-34)
				if s.Source == "overtime" {
					continue
				}
				who := s.Who
				// a shift given up for a leave goes back to its own person
				if s.LeaveRequestID != nil && s.FromWho != "" {
					who = s.FromWho
				}
				w, _ := parseWho(who)
				if who != "" && !rp.has(who) {
					continue
				}
				sd, _ := time.ParseInLocation(dayFmt, s.Day, loc)
				if err := addRotaShift(ctx, tx, branchID, loc, monday, sd.AddDate(0, 0, 7), w, s.RotaSpan, "copy"); err != nil {
					return err
				}
			}
			if err := refilledWeek(ctx, tx, branchID, loc, monday); err != nil {
				return err
			}
		case "save_template":
			if err := lockRotaTemplate(ctx, tx, branchID); err != nil {
				return err
			}
			rd, err := loadRotaDays(ctx, tx, branchID, loc, monday, monday.AddDate(0, 0, 6))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM rota_templates WHERE branch_id=$1`, branchID); err != nil {
				return err
			}
			for _, s := range rd.shifts {
				// overtime is not the usual week (review 5b80f72 B16-34)
				if s.Source == "overtime" {
					continue
				}
				who := s.Who
				if s.LeaveRequestID != nil && s.FromWho != "" {
					who = s.FromWho
				}
				w, ok := parseWho(who)
				if !ok {
					continue
				}
				sd, _ := time.ParseInLocation(dayFmt, s.Day, loc)
				uid, sid := w.args()
				if _, err := tx.Exec(ctx, `INSERT INTO rota_templates (branch_id, user_id, staff_id, weekday, start_min, end_min, label, post)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, branchID, uid, sid, int(sd.Weekday()), s.Start, s.End, s.Label, s.Post); err != nil {
					return err
				}
			}
		default:
			return ErrValidation("action is copy, template or save_template")
		}
		return rotaChanged(ctx, tx, branchID, u, "week_"+action, map[string]any{"monday": monday.Format(dayFmt)})
	})
}

// RotaTemplate is the week as it usually is.
type RotaTemplate struct {
	People  []RotaPerson             `json:"people"`
	Groups  []RotaGroup              `json:"groups"`
	Week    map[string][7][]RotaSpan `json:"week"`
	Choices []RotaChoice             `json:"choices"`
}

// RotaTemplateOf reads the template.
func (a *App) RotaTemplateOf(ctx context.Context, branchID int64) (*RotaTemplate, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	rp, err := loadRotaPeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &RotaTemplate{People: rp.people, Groups: rp.groups}
	if out.Week, err = loadRotaTemplates(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	for i := range out.People {
		w := out.Week[out.People[i].Who]
		for _, d := range w {
			for _, s := range d {
				out.People[i].Hours += float64(s.End-s.Start) / 60
			}
		}
		out.People[i].Hours = round2(out.People[i].Hours)
	}
	out.Choices, err = rotaChoices(ctx, a.DB, b)
	return out, err
}

// RotaTemplateCellInput is a person's template on a weekday (0 Sunday).
type RotaTemplateCellInput struct {
	Weekday int        `json:"weekday"`
	Who     string     `json:"who"`
	Shifts  []RotaSpan `json:"shifts"`
}

// SetRotaTemplateCell replaces a person's template on a weekday.
func (a *App) SetRotaTemplateCell(ctx context.Context, u *User, branchID int64, in RotaTemplateCellInput) error {
	spans, err := cleanRotaSpans(in.Shifts)
	if err != nil {
		return err
	}
	who, ok := parseWho(in.Who)
	if !ok || in.Weekday < 0 || in.Weekday > 6 {
		return ErrValidation("who is u<user> or s<person>, weekday 0 (Sunday) to 6")
	}
	rp, err := loadRotaPeople(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	if !rp.has(who.key()) {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := setTemplateDay(ctx, tx, branchID, who, in.Weekday, spans); err != nil {
			return err
		}
		return rotaChanged(ctx, tx, branchID, u, "template", map[string]any{"weekday": in.Weekday, "who": in.Who, "shifts": spans})
	})
}

// SaveRotaMins replaces the least numbers of people.
func (a *App) SaveRotaMins(ctx context.Context, u *User, branchID int64, mins []RotaMin) ([]RotaMin, error) {
	if len(mins) > 40 {
		return nil, ErrValidation("at most 40 rules")
	}
	for i := range mins {
		m := &mins[i]
		sp, err := cleanRotaSpans([]RotaSpan{{Start: m.Start, End: m.End, Label: m.Label, Post: m.Post}})
		if err != nil {
			return nil, err
		}
		m.Label, m.Post = sp[0].Label, sp[0].Post
		if m.Days < 1 || m.Days > 127 || m.Min < 1 || m.Min > 50 {
			return nil, ErrValidation("days are a week's bits, the least 1 to 50")
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockRotaTemplate(ctx, tx, branchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rota_min_staff WHERE branch_id=$1`, branchID); err != nil {
			return err
		}
		for _, m := range mins {
			if _, err := tx.Exec(ctx, `INSERT INTO rota_min_staff (branch_id, post, days, start_min, end_min, label, min_people)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`, branchID, m.Post, m.Days, m.Start, m.End, m.Label, m.Min); err != nil {
				return err
			}
		}
		return rotaChanged(ctx, tx, branchID, u, "mins", map[string]any{"rules": len(mins)})
	})
	if err != nil {
		return nil, err
	}
	return loadRotaMins(ctx, a.DB, branchID)
}

// SaveRotaSettings sets the hours a week past which a person is pointed out.
func (a *App) SaveRotaSettings(ctx context.Context, u *User, branchID int64, hoursMax int, grace *int) error {
	if hoursMax < 1 || hoursMax > 168 {
		return ErrValidation("hours a week are 1 to 168")
	}
	if grace != nil && (*grace < 0 || *grace > 60) {
		return ErrValidation("the minutes not marked late are 0 to 60")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO rota_settings (branch_id, week_hours_max, grace_min, updated_by) VALUES ($1,$2,COALESCE($3, 5),$4)
			ON CONFLICT (branch_id) DO UPDATE SET week_hours_max=EXCLUDED.week_hours_max, grace_min=COALESCE($3, rota_settings.grace_min),
				updated_by=EXCLUDED.updated_by, updated_at=now()`, branchID, hoursMax, grace, u.ID); err != nil {
			return err
		}
		return rotaChanged(ctx, tx, branchID, u, "settings", map[string]any{"week_hours_max": hoursMax, "grace_min": grace})
	})
}

// rotaGrace is the minutes late or early not marked (§6.9).
func rotaGrace(ctx context.Context, q Querier, branchID int64) (int, error) {
	n := 5
	err := q.QueryRow(ctx, `SELECT grace_min FROM rota_settings WHERE branch_id=$1`, branchID).Scan(&n)
	if isNoRows(err) {
		return 5, nil
	}
	return n, err
}

// PublishRota sends the week to the people (§6.2): the first time to
// everyone on it, later only to those whose shifts changed.
func (a *App) PublishRota(ctx context.Context, u *User, branchID int64, day string, now time.Time) (int, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return 0, err
	}
	sent := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		_, monday, err := a.rotaWeekFor(ctx, tx, b, u, day)
		if err != nil {
			return err
		}
		m := monday.Format(dayFmt)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM rota_weeks WHERE branch_id=$1 AND monday=$2::date FOR UPDATE`, branchID, m); err != nil {
			return err
		}
		rd, err := loadRotaDays(ctx, tx, branchID, b.location(), monday, monday.AddDate(0, 0, 6))
		if err != nil {
			return err
		}
		snap, _, _, _, err := publishedOf(ctx, tx, branchID, m)
		if err != nil {
			return err
		}
		// the shifts the week shows: of the people still in the store, and
		// open ones; someone who left is not sent theirs, and the week is not
		// left showing changes nobody can send (review 5b80f72 B16-16)
		rp, err := loadRotaPeople(ctx, tx, branchID)
		if err != nil {
			return err
		}
		shown := make([]*RotaShift, 0, len(rd.shifts))
		for _, s := range rd.shifts {
			if s.Open || rp.has(s.Who) {
				shown = append(shown, s)
			}
		}
		next := snapshotOf(shown)
		var users []int64
		for _, k := range unionKeys(snap, next) {
			if k == "open" || slices.Equal(snap[k], next[k]) {
				continue
			}
			if w, ok := parseWho(k); ok && w.user != 0 {
				users = append(users, w.user)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE rota_weeks SET published=$3, published_at=$4, published_by=$5, version=version+1
			WHERE branch_id=$1 AND monday=$2::date`, branchID, m, jsonOf(next), now, u.ID); err != nil {
			return err
		}
		sent = len(users)
		if err := pushRota(ctx, tx, users, "sys.push.ro.published", m, branchID); err != nil {
			return err
		}
		return rotaChanged(ctx, tx, branchID, u, "publish", map[string]any{"monday": m, "people": len(users)})
	})
	return sent, err
}

func unionKeys(a, b map[string][]string) []string {
	out := []string{}
	for k := range a {
		out = append(out, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// pushRota tells people their rota changed; the link opens the week.
func pushRota(ctx context.Context, tx pgx.Tx, users []int64, titleKey, day string, branchID int64) error {
	for _, uid := range users {
		msg := PushMessage{TitleKey: titleKey, Body: day, Tag: fmt.Sprintf("rota-%d-%s", branchID, day),
			URL: "/work?tab=me&rota=" + day, Args: []string{"day", day}}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: uid, Message: msg}); err != nil {
			return err
		}
	}
	return nil
}

// ---- the person's own (the workbench, §9) ----

// MyRotaShift is a shift as the people see it.
type MyRotaShift struct {
	// ID: the shift on the rota as it is now (0: changed since it was sent)
	ID    int64  `json:"id"`
	Day   string `json:"day"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
	Post  string `json:"post"`
	// Ask: the person's request about it, waiting (peer, pending, returned)
	Ask string `json:"ask,omitempty"`
}

func (s *MyRotaShift) entry() string {
	return fmt.Sprintf("%s|%d|%d|%s|%s", s.Day, s.Start, s.End, s.Label, s.Post)
}

// MyRotaPerson is a colleague's row on the store's sheet.
type MyRotaPerson struct {
	Who    string        `json:"who"`
	Name   string        `json:"name"`
	Group  string        `json:"group"`
	Shifts []MyRotaShift `json:"shifts"`
}

// MyRota is a week as it was published: the person's shifts, and everyone's.
type MyRota struct {
	Monday      string         `json:"monday"`
	Days        []string       `json:"days"`
	Today       string         `json:"today"`
	Published   bool           `json:"published"`
	PublishedAt *time.Time     `json:"published_at"`
	Mine        []MyRotaShift  `json:"mine"`
	Hours       float64        `json:"hours"`
	People      []MyRotaPerson `json:"people"`
	Groups      []RotaGroup    `json:"groups"`
	Open        []MyRotaShift  `json:"open"`
	// leave: the person's own with its kind; the others' only that they are off
	Leaves []RotaLeave `json:"leaves"`
	// Uses: the store keeps a rota at all
	Uses bool `json:"uses"`
	// Swaps: the store takes swaps (§6.7)
	Swaps bool `json:"swaps"`
}

func parseEntry(e string) (MyRotaShift, bool) {
	p := strings.SplitN(e, "|", 5)
	if len(p) != 5 {
		return MyRotaShift{}, false
	}
	s, err1 := strconv.Atoi(p[1])
	t, err2 := strconv.Atoi(p[2])
	return MyRotaShift{Day: p[0], Start: s, End: t, Label: p[3], Post: p[4]}, err1 == nil && err2 == nil
}

// MyRotaOf reads the published week of day for the person.
func (a *App) MyRotaOf(ctx context.Context, u *User, branchID int64, day, lang string, now time.Time) (*MyRota, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	d := now.In(loc)
	if day != "" {
		if d, err = time.ParseInLocation(dayFmt, day, loc); err != nil {
			return nil, ErrValidation("week is a day like 2026-12-07")
		}
	}
	monday := mondayOf(time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc))
	out := &MyRota{Monday: monday.Format(dayFmt), Today: now.In(loc).Format(dayFmt), Mine: []MyRotaShift{}, People: []MyRotaPerson{},
		Open: []MyRotaShift{}, Leaves: []RotaLeave{}}
	for i := 0; i < 7; i++ {
		out.Days = append(out.Days, monday.AddDate(0, 0, i).Format(dayFmt))
	}
	if out.Uses, err = rotaInUse(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	snap, at, _, _, err := publishedOf(ctx, a.DB, branchID, out.Monday)
	if err != nil {
		return nil, err
	}
	out.Published, out.PublishedAt = at != nil, at
	me := rotaWho{user: u.ID}.key()
	rp, err := loadRotaPeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.Groups = rp.groups
	if at != nil {
		for _, p := range rp.people {
			row := MyRotaPerson{Who: p.Who, Name: p.Name, Group: p.Group, Shifts: []MyRotaShift{}}
			for _, e := range snap[p.Who] {
				if s, ok := parseEntry(e); ok {
					row.Shifts = append(row.Shifts, s)
				}
			}
			out.People = append(out.People, row)
		}
		for _, e := range snap["open"] {
			if s, ok := parseEntry(e); ok {
				out.Open = append(out.Open, s)
			}
		}
		if err := a.myRotaIDs(ctx, u, b, monday, out); err != nil {
			return nil, err
		}
		for _, p := range out.People {
			if p.Who == me {
				out.Mine = p.Shifts
				for _, s := range p.Shifts {
					out.Hours += float64(s.End-s.Start) / 60
				}
				out.Hours = round2(out.Hours)
			}
		}
	}
	leaves, _, err := a.rotaLeaves(ctx, a.DB, branchID, lang, monday, monday.AddDate(0, 0, 7), true)
	if err != nil {
		return nil, err
	}
	for _, l := range leaves {
		if l.Who != me {
			l.No, l.TypeCode, l.TypeName, l.RequestID = "", "", "", 0
		}
		out.Leaves = append(out.Leaves, l)
	}
	return out, nil
}

// myRotaIDs puts the rota's shift numbers on the week as it was sent (a
// shift changed since has none: it cannot be swapped), and marks the shifts
// the person asked about.
func (a *App) myRotaIDs(ctx context.Context, u *User, b *Branch, monday time.Time, out *MyRota) error {
	live, err := loadRotaDays(ctx, a.DB, b.ID, b.location(), monday, monday.AddDate(0, 0, 6))
	if err != nil {
		return err
	}
	pool := map[string][]int64{}
	for _, s := range live.shifts {
		if s.ID == 0 {
			continue
		}
		k := s.Who
		if s.Open {
			k = "open"
		}
		pool[k+"#"+s.entry()] = append(pool[k+"#"+s.entry()], s.ID)
	}
	take := func(who string, sh *MyRotaShift) {
		k := who + "#" + sh.entry()
		if ids := pool[k]; len(ids) > 0 {
			sh.ID, pool[k] = ids[0], ids[1:]
		}
	}
	for i := range out.People {
		for j := range out.People[i].Shifts {
			take(out.People[i].Who, &out.People[i].Shifts[j])
		}
	}
	for j := range out.Open {
		take("open", &out.Open[j])
	}
	asks := map[int64]string{}
	if err := rowsEach(ctx, a.DB, `SELECT COALESCE((detail->'swap'->>'shift_id')::bigint, 0), COALESCE((detail->'swap'->>'with_id')::bigint, 0),
		status FROM staff_requests WHERE branch_id=$1 AND user_id=$2 AND kind='swap' AND status IN ('peer', 'pending', 'returned')`,
		[]any{b.ID, u.ID}, func(r pgx.Rows) error {
			var x, y int64
			var st string
			if err := r.Scan(&x, &y, &st); err != nil {
				return err
			}
			asks[x], asks[y] = st, st
			return nil
		}); err != nil {
		return err
	}
	for i := range out.People {
		for j := range out.People[i].Shifts {
			if sh := &out.People[i].Shifts[j]; sh.ID != 0 {
				sh.Ask = asks[sh.ID]
			}
		}
	}
	for j := range out.Open {
		if sh := &out.Open[j]; sh.ID != 0 {
			sh.Ask = asks[sh.ID]
		}
	}
	s, err := requestSettings(ctx, a.DB, b.ID)
	if err != nil {
		return err
	}
	out.Swaps = s.Kinds["swap"].On
	return nil
}
