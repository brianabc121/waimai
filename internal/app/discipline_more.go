package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the back office is told might be worth a warning or praise, the
// honour board and a person's file (docs/STAFF_REQUEST_DESIGN.md §8.2, §8.4,
// §8.5). Suggestions only point: the manager opens the letter, nothing is
// sent by itself. They come from what the store already keeps — attendance
// against the rota, five stars a customer gave the person serving them, the
// daily checklists — and stop showing once a letter was written from one or
// it was set aside. The honour board is off until the owner turns it on and
// shows only the praise the person agreed to show, never the money.

const (
	hintKeyMax = 60
	// hintCkMin: items on the person's checklists in the month before all
	// of them on time counts for something
	hintCkMin = 10
	// hintShiftsMin: shifts in the month before none late, early, missed
	// or on leave counts as full attendance
	hintShiftsMin = 8
	// hintReviewDays: how far back five stars from a customer are offered
	hintReviewDays = 30
	hintReviewsMax = 5
	honorMax       = 50
	honorReasonMax = 60
)

// hintKinds: what a suggestion may be written into.
var hintKinds = map[string][]string{
	"late":       {"warning", "fine"},
	"review":     {"reward"},
	"checklist":  {"reward"},
	"attendance": {"reward"},
}

var hintOrder = []string{"late", "review", "checklist", "attendance"}

// parseHintKey reads kind:user:rest.
func parseHintKey(key string) (string, int64, bool) {
	parts := strings.SplitN(key, ":", 3)
	if len(key) > hintKeyMax || len(parts) != 3 || parts[2] == "" || hintKinds[parts[0]] == nil {
		return "", 0, false
	}
	uid, err := strconv.ParseInt(parts[1], 10, 64)
	return parts[0], uid, err == nil && uid > 0
}

func checkHintKey(in *ActionInput) error {
	if in.Hint == "" {
		return nil
	}
	kind, uid, ok := parseHintKey(in.Hint)
	if !ok || uid != in.UserID || !slices.Contains(hintKinds[kind], in.Kind) {
		return ErrValidation("the suggestion is not for this person or this kind of letter")
	}
	return nil
}

// HintReview is five stars a customer gave the person.
type HintReview struct {
	ID      int64  `json:"id"`
	Day     string `json:"day"`
	Comment string `json:"comment"`
	Name    string `json:"name"`
}

// DisciplineHint is one suggestion. Kind: late (this month, a warning),
// review (five stars from customers, praise), checklist (last month all on
// time, praise), attendance (last month no shift late, early, missed or on
// leave, praise).
type DisciplineHint struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	// Month: the month it is about (YYYY-MM)
	Month string `json:"month"`
	// Count: times late; reviews; checklist items; shifts
	Count int `json:"count"`
	// Days: the days late
	Days []string `json:"days,omitempty"`
	// RuleID: the store's first rule about attendance, to stand on
	RuleID  *int64       `json:"rule_id"`
	Reviews []HintReview `json:"reviews,omitempty"`
}

func monthStart(now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	return time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
}

// StaffActionHints are the suggestions at the top of the "奖惩" tab (§8.2,
// §8.4), for the people the reader may write to.
func (a *App) StaffActionHints(ctx context.Context, u *User, branchID int64, now time.Time) ([]DisciplineHint, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	s, err := disciplineSettings(ctx, a.DB, b)
	if err != nil {
		return nil, err
	}
	owner := u.RoleIn(branchID) == "owner"
	people, err := storePeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	who := map[int64]RequestPerson{}
	for _, p := range people {
		if p.Role != "owner" && p.ID != u.ID {
			who[p.ID] = p
		}
	}
	// written from, or set aside
	done := map[string]bool{}
	if err := rowsEach(ctx, a.DB, `SELECT hint FROM staff_actions WHERE branch_id=$1 AND hint <> ''
		UNION SELECT key FROM discipline_hint_drops WHERE branch_id=$1`, []any{branchID}, func(r pgx.Rows) error {
		var k string
		if err := r.Scan(&k); err != nil {
			return err
		}
		done[k] = true
		return nil
	}); err != nil {
		return nil, err
	}
	out := []DisciplineHint{}
	add := func(h DisciplineHint) {
		p, ok := who[h.UserID]
		if !ok || done[h.Key] {
			return
		}
		// only the owner warns a manager (§8.2)
		if h.Kind == "late" && p.Role == "manager" && !owner {
			return
		}
		h.Name, h.Role = p.Name, p.Role
		out = append(out, h)
	}
	this0 := monthStart(now, b.loc)
	last0 := this0.AddDate(0, -1, 0)
	thisM, lastM := this0.Format("2006-01"), last0.Format("2006-01")
	key := func(kind string, uid int64, rest string) string {
		return kind + ":" + strconv.FormatInt(uid, 10) + ":" + rest
	}

	// attendance against the rota: late this month, full last month
	rc, err := attendanceAgainstRota(ctx, a.DB, branchID, b.loc, last0, now, now)
	if err != nil {
		return nil, err
	}
	if rc.clocks {
		type tally struct {
			late          []string
			shifts, marks int
		}
		this, last := map[int64]*tally{}, map[int64]*tally{}
		for _, p := range rc.plans {
			m := this
			switch {
			case strings.HasPrefix(p.Day, lastM):
				m = last
			case !strings.HasPrefix(p.Day, thisM):
				continue
			}
			t := m[p.UserID]
			if t == nil {
				t = &tally{}
				m[p.UserID] = t
			}
			t.shifts++
			if p.Leave || p.Late > 0 || p.Early > 0 || p.Absent {
				t.marks++
			}
			if !p.Leave && p.Late > 0 {
				t.late = append(t.late, p.Day)
			}
		}
		if s.LateHint > 0 {
			// the store's first rule about attendance; a warning or fine
			// on one this month means it is in hand already
			var rule *int64
			err := a.DB.QueryRow(ctx, `SELECT r.id FROM store_rules r WHERE r.merchant_id=$1 AND r.active AND r.cat='attendance'
				AND `+ruleHereSQL(2)+` ORDER BY r.no LIMIT 1`, b.merchantID, branchID).Scan(&rule)
			if err != nil && !isNoRows(err) {
				return nil, err
			}
			handled := map[int64]bool{}
			if err := rowsEach(ctx, a.DB, `SELECT DISTINCT x.user_id FROM staff_actions x JOIN store_rules r ON r.id = x.rule_id
				WHERE x.branch_id=$1 AND x.kind IN ('warning', 'fine') AND x.status NOT IN ('draft', 'revoked') AND r.cat='attendance'
				AND x.sent_at >= $2`, []any{branchID, this0}, func(r pgx.Rows) error {
				var id int64
				if err := r.Scan(&id); err != nil {
					return err
				}
				handled[id] = true
				return nil
			}); err != nil {
				return nil, err
			}
			for uid, t := range this {
				if len(t.late) >= s.LateHint && !handled[uid] {
					add(DisciplineHint{Key: key("late", uid, thisM), Kind: "late", UserID: uid, Month: thisM, Count: len(t.late),
						Days: t.late, RuleID: rule})
				}
			}
		}
		for uid, t := range last {
			if t.shifts >= hintShiftsMin && t.marks == 0 {
				add(DisciplineHint{Key: key("attendance", uid, lastM), Kind: "attendance", UserID: uid, Month: lastM, Count: t.shifts})
			}
		}
	}

	// last month's daily checklists, every item on time
	st, err := a.ChecklistStats(ctx, branchID, last0.Format(dayFmt), this0.AddDate(0, 0, -1).Format(dayFmt), now)
	if err != nil {
		return nil, err
	}
	for _, p := range st.People {
		if p.Rate != nil && *p.Rate == 100 && p.Should >= hintCkMin {
			add(DisciplineHint{Key: key("checklist", p.ID, lastM), Kind: "checklist", UserID: p.ID, Month: lastM, Count: p.Should})
		}
	}

	// five stars from customers for the person who served them, since the
	// last praise written from such a suggestion or the last set aside
	reviews := map[int64]*DisciplineHint{}
	var order []int64
	if err := rowsEach(ctx, a.DB, `SELECT s.user_id, r.id, (r.created_at AT TIME ZONE $3)::date::text, r.comment, r.display_name
		FROM review_staff rs JOIN reviews r ON r.id = rs.review_id JOIN service_staff s ON s.id = rs.staff_id
		WHERE s.branch_id=$1 AND r.branch_id=$1 AND s.user_id IS NOT NULL AND rs.stars = 5 AND r.created_at > $2
			AND r.created_at > COALESCE((SELECT max(x.created_at) FROM staff_actions x WHERE x.branch_id=$1 AND x.user_id = s.user_id
				AND x.hint LIKE 'review:' || s.user_id || ':%'), '-infinity')
			AND r.created_at > COALESCE((SELECT max(d.created_at) FROM discipline_hint_drops d WHERE d.branch_id=$1
				AND d.key LIKE 'review:' || s.user_id || ':%'), '-infinity')
		ORDER BY r.id DESC`, []any{branchID, now.AddDate(0, 0, -hintReviewDays), b.loc.String()}, func(r pgx.Rows) error {
		var uid int64
		var v HintReview
		if err := r.Scan(&uid, &v.ID, &v.Day, &v.Comment, &v.Name); err != nil {
			return err
		}
		h := reviews[uid]
		if h == nil {
			// the newest names the suggestion: another review makes a new one
			h = &DisciplineHint{Key: key("review", uid, strconv.FormatInt(v.ID, 10)), Kind: "review", UserID: uid,
				Month: thisM}
			reviews[uid] = h
			order = append(order, uid)
		}
		h.Count++
		if len(h.Reviews) < hintReviewsMax {
			v.Comment = clipNote(v.Comment, 200)
			h.Reviews = append(h.Reviews, v)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, uid := range order {
		add(*reviews[uid])
	}
	slices.SortStableFunc(out, func(x, y DisciplineHint) int {
		if d := slices.Index(hintOrder, x.Kind) - slices.Index(hintOrder, y.Kind); d != 0 {
			return d
		}
		return strings.Compare(x.Name, y.Name)
	})
	return out, nil
}

// DropStaffActionHint sets a suggestion aside: it does not come back.
func (a *App) DropStaffActionHint(ctx context.Context, u *User, branchID int64, key string) error {
	if err := mayDiscipline(u, branchID); err != nil {
		return err
	}
	if _, _, ok := parseHintKey(key); !ok {
		return ErrValidation("no such suggestion")
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO discipline_hint_drops (branch_id, key, dropped_by) VALUES ($1,$2,$3)
		ON CONFLICT (branch_id, key) DO NOTHING`, branchID, key, u.ID)
	return err
}

// ---- the honour board (§8.4) ----

// HonorItem is praise or a bonus on the board: who and why, never how much.
type HonorItem struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Level  string `json:"level"`
	Reason string `json:"reason"`
	Day    string `json:"day"`
}

// HonorBoard is the month's praise of those who agreed to show it.
type HonorBoard struct {
	Month string      `json:"month"`
	Items []HonorItem `json:"items"`
}

func honorOn(ctx context.Context, q Querier, branchID int64) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT honor_board FROM discipline_settings WHERE branch_id=$1`, branchID).Scan(&on)
	if isNoRows(err) {
		return false, nil
	}
	return on, err
}

func honorBoard(ctx context.Context, q Querier, b *rqBranch, now time.Time) (*HonorBoard, error) {
	m0 := monthStart(now, b.loc)
	out := &HonorBoard{Month: m0.Format("2006-01"), Items: []HonorItem{}}
	err := rowsEach(ctx, q, `SELECT x.id, u.display_name, x.level, x.facts, (x.effective_at AT TIME ZONE $3)::date::text
		FROM staff_actions x JOIN users u ON u.id = x.user_id
		WHERE x.branch_id=$1 AND x.kind='reward' AND x.public AND x.status='effective' AND x.effective_at >= $2
			AND u.active AND u.deleted_at IS NULL
		ORDER BY x.effective_at DESC, x.id DESC LIMIT `+strconv.Itoa(honorMax), []any{b.id, m0, b.loc.String()}, func(r pgx.Rows) error {
		var h HonorItem
		var facts string
		if err := r.Scan(&h.ID, &h.Name, &h.Level, &facts, &h.Day); err != nil {
			return err
		}
		line, _, _ := strings.Cut(strings.TrimSpace(facts), "\n")
		h.Reason = clipNote(line, honorReasonMax)
		out.Items = append(out.Items, h)
		return nil
	})
	return out, err
}

// SetStaffActionPublic: the person puts their praise or bonus on the
// honour board, or takes it off.
func (a *App) SetStaffActionPublic(ctx context.Context, u *User, id int64, on bool, now time.Time) (*StaffAction, error) {
	x, err := loadAction(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	if x.UserID != u.ID || x.Status == "draft" || (x.Status == "pending_owner" && x.Level == "bonus") {
		return nil, orNotFound(nil)
	}
	if x.Kind != "reward" || x.Status != "effective" {
		return nil, ErrInvalidState("only praise or a bonus in effect goes on the honour board")
	}
	board, err := honorOn(ctx, a.DB, x.branchID)
	if err != nil {
		return nil, err
	}
	if !board && on {
		return nil, ErrInvalidState("the store has no honour board")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE staff_actions SET public=$2, updated_at=now() WHERE id=$1`, id, on); err != nil {
		return nil, err
	}
	return a.MyStaffActionOf(ctx, u, id, "", now)
}

// ---- a person's file (§8.5) ----

// StaffFileMoney is the person's account with the store: + the store owes
// them, − they owe the store.
type StaffFileMoney struct {
	Due      int64  `json:"due"`
	Currency string `json:"currency"`
}

// StaffFile is the "档案" of one person in a store: when they started, their
// leave, requests, warnings and praise, and their account — each part only
// for those who may read it (§11), null otherwise.
type StaffFile struct {
	UserID  int64   `json:"user_id"`
	Name    string  `json:"name"`
	Role    string  `json:"role"`
	Active  bool    `json:"active"`
	HiredOn *string `json:"hired_on"`
	// Days: since the hire date
	Days  *int   `json:"days"`
	Today string `json:"today"`
	// Leave and Requests: for who decides requests
	Leave    []LeaveBalance  `json:"leave"`
	Requests []*StaffRequest `json:"requests"`
	// Actions: for who gives warnings and praise, drafts left out;
	// Warnings: those still counting
	Actions  []*StaffAction `json:"actions"`
	Warnings int            `json:"warnings"`
	// Money: for who decides the staff's money
	Money *StaffFileMoney `json:"money"`
}

var errNoFile = Err(http.StatusForbidden, "FORBIDDEN", "your role cannot read the staff's files")

// StaffFileOf reads a person's file.
func (a *App) StaffFileOf(ctx context.Context, u *User, branchID, userID int64, lang string, now time.Time) (*StaffFile, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	boxOK, discOK, moneyOK := mayBoxRequests(u, branchID) == nil, mayDiscipline(u, branchID) == nil, decidesMoney(u, branchID)
	if !boxOK && !discOK && !moneyOK {
		return nil, errNoFile
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	f := &StaffFile{UserID: userID, Today: b.today(now)}
	err = a.DB.QueryRow(ctx, `SELECT u.display_name, r.role, u.active AND u.deleted_at IS NULL, r.hired_on::text
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id WHERE r.branch_id=$1 AND r.user_id=$2`, branchID, userID).
		Scan(&f.Name, &f.Role, &f.Active, &f.HiredOn)
	if isNoRows(err) || (err == nil && f.Role == "owner") {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "the person does not work in this store")
	}
	if err != nil {
		return nil, err
	}
	if f.HiredOn != nil {
		if d, err := b.day(*f.HiredOn); err == nil {
			t, _ := b.day(f.Today)
			n := int(t.Sub(d).Hours()/24 + 0.5)
			f.Days = &n
		}
	}
	if boxOK {
		types, err := a.leaveTypes(ctx, a.DB, b, lang, true)
		if err != nil {
			return nil, err
		}
		if f.Leave, err = a.balancesOf(ctx, a.DB, b, userID, types, now); err != nil {
			return nil, err
		}
		box, err := a.RequestBoxOf(ctx, u, branchID, RequestQuery{Box: "all", UserID: userID}, lang, now)
		if err != nil {
			return nil, err
		}
		f.Requests = box.Items
	}
	if discOK {
		box, err := a.StaffActionsOf(ctx, u, branchID, ActionQuery{User: userID}, now)
		if err != nil {
			return nil, err
		}
		f.Actions = []*StaffAction{}
		for _, x := range box.Items {
			if x.State == "draft" {
				continue
			}
			if x.Kind == "warning" && x.State == "effective" {
				f.Warnings++
			}
			f.Actions = append(f.Actions, x)
		}
	}
	if moneyOK {
		m := &StaffFileMoney{}
		if m.Currency, err = branchCurrency(ctx, a.DB, branchID); err != nil {
			return nil, err
		}
		if m.Due, err = staffDue(ctx, a.DB, branchID, userID, m.Currency); err != nil {
			return nil, err
		}
		f.Money = m
	}
	return f, nil
}
