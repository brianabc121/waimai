package app

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Swapping, giving away and picking up shifts (docs/STAFF_REQUEST_DESIGN.md
// §6.7), and overtime with the time off it earns (§6.8). A swap or a shift
// given to someone waits for that person's yes first (status peer); then a
// manager approves it, or — where the store lets swaps within a post go
// through by themselves — it is done at once. An open shift is picked up
// by asking for it: several may ask, the manager picks one, the others are
// told it was taken. Approved, the rota changes, and so does the week the
// people were sent (they see it at once, without the manager publishing).

// rqSwapAge: a swap nobody answered lapses after a day (§6.7).
const rqSwapAge = 24 * time.Hour

// overtime limits: at least a quarter of an hour, at most 16 hours
const (
	otMinMinutes = 15
	otMaxMinutes = 16 * 60
	otAheadDays  = 60
)

var (
	errSwapNotMine = Err(http.StatusConflict, "SHIFT_NOT_YOURS", "this shift is not yours on the rota")
	errSwapStarted = Err(http.StatusConflict, "SHIFT_STARTED", "the shift has started")
	errSwapChanged = Err(http.StatusConflict, "SHIFT_CHANGED", "the shift changed on the rota since it was asked")
	errSwapTaken   = Err(http.StatusConflict, "SHIFT_TAKEN", "somebody has this shift now")
	errSwapAsked   = Err(http.StatusConflict, "SWAP_ASKED", "this shift is asked about already")
	errSwapGone    = Err(http.StatusConflict, "SHIFT_GONE", "the shift is no longer on the rota")
	errNoCompType  = Err(http.StatusConflict, "NO_COMP_TYPE", "the store has no kind of leave for time off in lieu")
)

// SwapShift is a shift as a swap names it, kept as it was when asked.
type SwapShift struct {
	ID  int64  `json:"id"`
	Day string `json:"day"`
	RotaSpan
	Who string `json:"who"` // its holder when asked; "" open
}

// SwapAsk is a swap (two shifts change hands), a shift given away (to
// someone, or given up to the post: To 0) or an open shift picked up.
type SwapAsk struct {
	Mode    string     `json:"mode"` // swap, give, pickup
	ShiftID int64      `json:"shift_id"`
	WithID  int64      `json:"with_id,omitempty"`
	To      int64      `json:"to,omitempty"`
	Shift   *SwapShift `json:"shift,omitempty"`
	With    *SwapShift `json:"with,omitempty"`
	// PeerID: the colleague who says yes first; SamePost: both of one post
	PeerID   *int64 `json:"peer_id,omitempty"`
	SamePost bool   `json:"same_post"`
}

// SwapView is a swap as a request shows it: with the names.
type SwapView struct {
	SwapAsk
	PeerName string `json:"peer_name"`
	ToName   string `json:"to_name"`
	// for the colleague asked: they may answer
	CanAnswer bool `json:"can_answer"`
}

// OvertimeAsk is overtime (§6.8): the day, from when to when (an end not
// after the start is the next day), and how it is made up: time off (comp)
// or paid (pay: only listed for the monthly sheet, the money is not here).
type OvertimeAsk struct {
	Day   string  `json:"day"`
	Start string  `json:"start"`
	End   string  `json:"end"`
	Pay   string  `json:"pay"`
	Hours float64 `json:"hours"`
	// the shift put on the rota for it once approved
	ShiftID *int64 `json:"shift_id,omitempty"`
}

// rotaRow is one shift of the rota as stored.
type rotaRow struct {
	id           int64
	monday, day  string
	user, staff  *int64
	open         bool
	start, end   int
	starts, ends time.Time
	label, post  string
}

func (s *rotaRow) entry() string {
	return fmt.Sprintf("%s|%d|%d|%s|%s", s.day, s.start, s.end, s.label, s.post)
}

func (s *rotaRow) swapShift() *SwapShift {
	return &SwapShift{ID: s.id, Day: s.day, RotaSpan: RotaSpan{Start: s.start, End: s.end, Label: s.label, Post: s.post},
		Who: whoOf(s.user, s.staff).key()}
}

func (s *SwapShift) entry() string {
	return fmt.Sprintf("%s|%d|%d|%s|%s", s.Day, s.Start, s.End, s.Label, s.Post)
}

func loadRotaRow(ctx context.Context, q Querier, branchID, id int64, lock bool) (*rotaRow, error) {
	sql := `SELECT id, to_char(monday, 'YYYY-MM-DD'), to_char(day, 'YYYY-MM-DD'), user_id, staff_id, open, start_min, end_min,
		starts_at, ends_at, label, post FROM rota_shifts WHERE id=$1 AND branch_id=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	s := &rotaRow{}
	err := q.QueryRow(ctx, sql, id, branchID).Scan(&s.id, &s.monday, &s.day, &s.user, &s.staff, &s.open, &s.start, &s.end,
		&s.starts, &s.ends, &s.label, &s.post)
	if isNoRows(err) {
		return nil, errSwapGone
	}
	return s, err
}

// freeFor says the person may take a shift then: no other shift at the time
// (in any store), not on leave.
func freeFor(ctx context.Context, q Querier, userID int64, starts, ends time.Time, skip ...int64) error {
	if skip == nil {
		skip = []int64{}
	}
	var busy, off bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_shifts WHERE user_id=$1 AND starts_at < $3 AND ends_at > $2
			AND id <> ALL($4)),
		EXISTS (SELECT 1 FROM staff_leaves WHERE user_id=$1 AND status='approved' AND starts_at < $3 AND ends_at > $2)`,
		userID, starts, ends, skip).Scan(&busy, &off); err != nil {
		return err
	}
	name := func() string {
		n, _ := userName(ctx, q, userID)
		return n
	}
	switch {
	case busy:
		return ErrD(http.StatusConflict, "SWAP_BUSY", "the person has another shift then", map[string]any{"name": name()})
	case off:
		return ErrD(http.StatusConflict, "SWAP_LEAVE", "the person is on leave then", map[string]any{"name": name()})
	}
	return nil
}

// samePost says b is of the shift's post (a shift without one: the same
// group of the rota as a).
func samePost(rp *rotaPeople, post, a, b string) bool {
	var pa, pb *RotaPerson
	for i := range rp.people {
		switch rp.people[i].Who {
		case a:
			pa = &rp.people[i]
		case b:
			pb = &rp.people[i]
		}
	}
	if pb == nil {
		return false
	}
	if post != "" {
		return slices.ContainsFunc(pb.Posts, func(x Post) bool { return postKeyOf(x) == post })
	}
	return pa != nil && pa.Group == pb.Group
}

// checkSwap reads a swap as asked and fills in the shifts, the colleague
// and whether both are of the post. skip: the request itself (sent again).
func checkSwap(ctx context.Context, q Querier, b *rqBranch, userID int64, in *SwapAsk, now time.Time, skip int64) error {
	if in == nil || in.ShiftID == 0 {
		return ErrValidation("say which shift")
	}
	x, err := loadRotaRow(ctx, q, b.id, in.ShiftID, false)
	if err != nil {
		return err
	}
	if !x.starts.After(now) {
		return errSwapStarted
	}
	rp, err := loadRotaPeople(ctx, q, b.id)
	if err != nil {
		return err
	}
	me := rotaWho{user: userID}.key()
	in.Shift, in.With, in.PeerID, in.SamePost = x.swapShift(), nil, nil, false
	var peer int64
	switch in.Mode {
	case "swap":
		if x.user == nil || *x.user != userID {
			return errSwapNotMine
		}
		y, err := loadRotaRow(ctx, q, b.id, in.WithID, false)
		if err != nil {
			return err
		}
		if y.user == nil || *y.user == userID {
			return ErrValidation("swap with a shift of someone else")
		}
		if !y.starts.After(now) {
			return errSwapStarted
		}
		peer, in.With, in.To = *y.user, y.swapShift(), 0
		pk := rotaWho{user: peer}.key()
		if err := freeFor(ctx, q, userID, y.starts, y.ends, x.id, y.id); err != nil {
			return err
		}
		if err := freeFor(ctx, q, peer, x.starts, x.ends, x.id, y.id); err != nil {
			return err
		}
		in.SamePost = samePost(rp, x.post, me, pk) && samePost(rp, y.post, pk, me)
	case "give":
		if x.user == nil || *x.user != userID {
			return errSwapNotMine
		}
		in.WithID = 0
		if in.To != 0 {
			if in.To == userID {
				return ErrValidation("give the shift to someone else")
			}
			peer = in.To
			// a colleague of the store first: who has a shift or a leave then,
			// and their name, is not told of anyone at all (review 5b80f72 B16-11)
			if err := swapColleague(rp, peer); err != nil {
				return err
			}
			if err := freeFor(ctx, q, peer, x.starts, x.ends, x.id); err != nil {
				return err
			}
			in.SamePost = samePost(rp, x.post, me, rotaWho{user: peer}.key())
		}
	case "pickup":
		if !x.open {
			return errSwapTaken
		}
		in.WithID, in.To = 0, 0
		if err := freeFor(ctx, q, userID, x.starts, x.ends, x.id); err != nil {
			return err
		}
		from := ""
		if x.post == "" {
			// an open shift without a post: of the group of the one who had it
			var fu *int64
			if err := q.QueryRow(ctx, `SELECT from_user_id FROM rota_shifts WHERE id=$1`, x.id).Scan(&fu); err != nil {
				return err
			}
			if fu != nil {
				from = rotaWho{user: *fu}.key()
			}
		}
		in.SamePost = samePost(rp, x.post, from, me)
	default:
		return ErrValidation("mode is swap, give or pickup")
	}
	if peer != 0 {
		if err := swapColleague(rp, peer); err != nil {
			return err
		}
		in.PeerID = &peer
	}
	// one request at a time about a shift (an open one: one each)
	ids := []int64{x.id}
	if in.With != nil {
		ids = append(ids, in.With.ID)
	}
	cond := `(r.detail->'swap'->>'mode' <> 'pickup' AND $3::bigint > 0 AND ((r.detail->'swap'->>'shift_id')::bigint = ANY($2)
		OR (r.detail->'swap'->>'with_id')::bigint = ANY($2)))`
	if in.Mode == "pickup" {
		cond = `(r.detail->'swap'->>'mode' = 'pickup' AND (r.detail->'swap'->>'shift_id')::bigint = ANY($2) AND r.user_id = $3)`
	}
	var asked bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_requests r WHERE r.branch_id=$1 AND r.kind='swap'
		AND r.status IN ('peer', 'pending', 'returned') AND r.id <> $4 AND `+cond+`)`, b.id, ids, userID, skip).Scan(&asked); err != nil {
		return err
	}
	if asked {
		return errSwapAsked
	}
	return nil
}

// swapColleague checks the one a shift is swapped with or given to works
// in the store and is not the owner.
func swapColleague(rp *rotaPeople, peer int64) error {
	pk := rotaWho{user: peer}.key()
	if !rp.has(pk) || slices.ContainsFunc(rp.people, func(p RotaPerson) bool { return p.Who == pk && p.Role == "owner" }) {
		return ErrValidation("the colleague works in the store, and is not the owner")
	}
	return nil
}

// snapMove moves one shift of a week the people were sent: from a person
// (or "open") to another; "" from: a new shift.
type snapMove struct{ monday, entry, from, to string }

// patchPublished changes the weeks the people were sent as a swap or
// overtime changed the rota: they see it without the manager publishing,
// and the other changes the manager has not sent stay unsent.
func patchPublished(ctx context.Context, tx pgx.Tx, branchID int64, moves []snapMove) error {
	by := map[string][]snapMove{}
	var mondays []string
	for _, m := range moves {
		if by[m.monday] == nil {
			mondays = append(mondays, m.monday)
		}
		by[m.monday] = append(by[m.monday], m)
	}
	slices.Sort(mondays)
	for _, monday := range mondays {
		var snap map[string][]string
		err := tx.QueryRow(ctx, `SELECT published FROM rota_weeks WHERE branch_id=$1 AND monday=$2::date AND published_at IS NOT NULL
			FOR UPDATE`, branchID, monday).Scan(&snap)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		if snap == nil {
			snap = map[string][]string{}
		}
		for _, m := range by[monday] {
			if m.from != "" {
				if i := slices.Index(snap[m.from], m.entry); i >= 0 {
					snap[m.from] = slices.Delete(snap[m.from], i, i+1)
				}
				if len(snap[m.from]) == 0 {
					delete(snap, m.from)
				}
			}
			if m.to != "" {
				snap[m.to] = append(snap[m.to], m.entry)
				slices.Sort(snap[m.to])
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE rota_weeks SET published=$3 WHERE branch_id=$1 AND monday=$2::date`, branchID, monday,
			jsonOf(snap)); err != nil {
			return err
		}
	}
	return nil
}

// applySwap does an approved swap: the shifts change hands as asked, if
// they are still as they were.
func applySwap(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, now time.Time) error {
	sw := r.detail.Swap
	if sw == nil || sw.Shift == nil {
		return ErrValidation("say which shift")
	}
	x, err := loadRotaRow(ctx, tx, b.id, sw.ShiftID, true)
	if err != nil {
		return err
	}
	if !x.starts.After(now) {
		return errSwapStarted
	}
	me := r.userID
	mine := x.user != nil && *x.user == me && x.entry() == sw.Shift.entry()
	uk := func(id int64) string { return rotaWho{user: id}.key() }
	var moves []snapMove
	var told []int64
	switch sw.Mode {
	case "swap":
		y, err := loadRotaRow(ctx, tx, b.id, sw.WithID, true)
		if err != nil {
			return err
		}
		if sw.PeerID == nil || sw.With == nil || !mine || y.user == nil || *y.user != *sw.PeerID || y.entry() != sw.With.entry() {
			return errSwapChanged
		}
		if !y.starts.After(now) {
			return errSwapStarted
		}
		peer := *sw.PeerID
		if err := freeFor(ctx, tx, me, y.starts, y.ends, x.id, y.id); err != nil {
			return err
		}
		if err := freeFor(ctx, tx, peer, x.starts, x.ends, x.id, y.id); err != nil {
			return err
		}
		for _, s := range []struct {
			id, to, from int64
		}{{x.id, peer, me}, {y.id, me, peer}} {
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET user_id=$2, from_user_id=$3, source='swap' WHERE id=$1`, s.id, s.to, s.from); err != nil {
				return err
			}
		}
		moves = []snapMove{{x.monday, x.entry(), uk(me), uk(peer)}, {y.monday, y.entry(), uk(peer), uk(me)}}
		told = []int64{peer}
	case "give":
		if !mine {
			return errSwapChanged
		}
		if sw.To != 0 {
			if err := freeFor(ctx, tx, sw.To, x.starts, x.ends, x.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET user_id=$2, from_user_id=$3, source='swap' WHERE id=$1`, x.id, sw.To, me); err != nil {
				return err
			}
			moves, told = []snapMove{{x.monday, x.entry(), uk(me), uk(sw.To)}}, []int64{sw.To}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=true, user_id=NULL, from_user_id=$2, source='swap', announced_at=NULL
				WHERE id=$1`, x.id, me); err != nil {
				return err
			}
			moves = []snapMove{{x.monday, x.entry(), uk(me), "open"}}
		}
	case "pickup":
		if !x.open {
			return errSwapTaken
		}
		if x.entry() != sw.Shift.entry() {
			return errSwapChanged
		}
		if err := freeFor(ctx, tx, me, x.starts, x.ends, x.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=false, user_id=$2, source='pickup' WHERE id=$1`, x.id, me); err != nil {
			return err
		}
		moves = []snapMove{{x.monday, x.entry(), "open", uk(me)}}
		// the others who asked for it: taken
		rows, err := tx.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.branch_id=$1 AND r.kind='swap' AND r.id <> $2
			AND r.status IN ('peer', 'pending', 'returned') AND r.detail->'swap'->>'mode' = 'pickup'
			AND (r.detail->'swap'->>'shift_id')::bigint = $3 FOR UPDATE`, b.id, r.id, x.id)
		if err != nil {
			return err
		}
		others, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(row) })
		if err != nil {
			return err
		}
		for _, o := range others {
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='rejected', decided_at=$2, updated_at=$2 WHERE id=$1`, o.id, now); err != nil {
				return err
			}
			if err := addStep(ctx, tx, o.id, nil, "taken", ""); err != nil {
				return err
			}
			o.status = "rejected"
			if err := pushRequest(ctx, tx, []int64{o.userID}, o, "sys.push.rq.taken", "", "", false); err != nil {
				return err
			}
		}
	default:
		return ErrValidation("mode is swap, give or pickup")
	}
	if err := patchPublished(ctx, tx, b.id, moves); err != nil {
		return err
	}
	if err := pushRota(ctx, tx, told, "sys.push.ro.given", x.day, b.id); err != nil {
		return err
	}
	if err := audit(ctx, tx, b.id, 0, Actor{Type: "system"}, "rota.swap", map[string]any{"request_id": r.id, "mode": sw.Mode,
		"shift_id": x.id}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: b.id})
}

// otMinutes reads HH:MM; ok false for anything else.
func otMinutes(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// overtimeSpan is the overtime's minutes from the day's midnight (the end
// past 1440: the next day).
func overtimeSpan(o *OvertimeAsk) (int, int) {
	s, _ := otMinutes(o.Start)
	e, _ := otMinutes(o.End)
	if e <= s {
		e += 1440
	}
	return s, e
}

// compType is the merchant's kind of leave that overtime goes to.
func compType(ctx context.Context, q Querier, merchantID int64) (*LeaveType, error) {
	t, err := scanLeaveType(q.QueryRow(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE merchant_id=$1 AND from_overtime AND active
		ORDER BY sort, id LIMIT 1`, merchantID))
	if isNoRows(err) {
		return nil, errNoCompType
	}
	return t, err
}

// checkOvertime reads overtime as asked: a day not too far back or ahead,
// a quarter of an hour to 16 hours, paid or as time off.
func checkOvertime(ctx context.Context, q Querier, b *rqBranch, in *OvertimeAsk, now time.Time) error {
	if in == nil {
		return ErrValidation("say when the overtime is")
	}
	d, err := b.day(in.Day)
	if err != nil {
		return err
	}
	today := mustDay(b, b.today(now))
	if d.Before(today.AddDate(0, 0, -rqPastDays)) || d.After(today.AddDate(0, 0, otAheadDays)) {
		return ErrValidation(fmt.Sprintf("overtime is within %d days back and %d days ahead", rqPastDays, otAheadDays))
	}
	if _, ok := otMinutes(in.Start); !ok {
		return ErrValidation("start is a time like 18:00")
	}
	if _, ok := otMinutes(in.End); !ok {
		return ErrValidation("end is a time like 20:00")
	}
	s, e := overtimeSpan(in)
	if e-s < otMinMinutes || e-s > otMaxMinutes {
		return ErrValidation("overtime is a quarter of an hour to 16 hours")
	}
	switch in.Pay {
	case "comp":
		if _, err := compType(ctx, q, b.merchantID); err != nil {
			return err
		}
	case "pay":
	default:
		return ErrValidation("pay is comp (time off) or pay")
	}
	in.Hours = math.Round(float64(e-s)/60*100) / 100
	in.ShiftID = nil
	return nil
}

// applyOvertime does approved overtime: a shift on the rota for it (where
// the store keeps one and the person has nothing then), and the hours of
// time off.
func applyOvertime(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, by *User) error {
	ot := r.detail.Overtime
	if ot == nil {
		return ErrValidation("say when the overtime is")
	}
	day := mustDay(b, ot.Day)
	s, e := overtimeSpan(ot)
	starts, ends := rotaAt(day, s, b.loc), rotaAt(day, e, b.loc)
	use, err := rotaInUse(ctx, tx, b.id)
	if err != nil {
		return err
	}
	if use {
		if err := makeWeeksFor(ctx, tx, b.id, b.loc, day, day, &by.ID); err != nil {
			return err
		}
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_shifts WHERE user_id=$1 AND starts_at < $3 AND ends_at > $2)`,
			r.userID, starts, ends).Scan(&busy); err != nil {
			return err
		}
		if !busy {
			monday := mondayOf(day)
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, start_min, end_min, starts_at, ends_at, source)
				VALUES ($1,$2::date,$3::date,$4,$5,$6,$7,$8,'overtime') RETURNING id`, b.id, monday.Format(dayFmt), ot.Day, r.userID, s, e,
				starts, ends).Scan(&id); err != nil {
				return err
			}
			ot.ShiftID = &id
			entry := fmt.Sprintf("%s|%d|%d||", ot.Day, s, e)
			if err := patchPublished(ctx, tx, b.id, []snapMove{{monday.Format(dayFmt), entry, "", rotaWho{user: r.userID}.key()}}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET detail=$2 WHERE id=$1`, r.id, r.detail); err != nil {
				return err
			}
		}
	}
	if ot.Pay != "comp" {
		return nil
	}
	t, err := compType(ctx, tx, b.merchantID)
	if err != nil {
		return err
	}
	amount := ot.Hours
	if t.Unit == "day" {
		st, err := requestSettings(ctx, tx, b.id)
		if err != nil {
			return err
		}
		amount = round2(ot.Hours / st.DayHours)
	}
	_, err = tx.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, request_id, by_user)
		VALUES ($1,$2,$3,'overtime',$4,$5,$6)`, b.merchantID, r.userID, t.ID, amount, r.id, by.ID)
	return err
}

// ---- the colleague's answer ----

// AnswerSwap is the colleague's yes or no to a swap or a shift given to
// them. A yes goes to the approvers, or through at once where the store
// lets swaps within a post go by themselves.
func (a *App) AnswerSwap(ctx context.Context, u *User, id int64, yes bool, now time.Time) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRequestRow(ctx, tx, id)
		if err != nil {
			return err
		}
		sw := r.detail.Swap
		if r.kind != "swap" || sw == nil || sw.PeerID == nil || *sw.PeerID != u.ID {
			return ErrNotFound
		}
		if r.status != "peer" {
			return ErrInvalidState("this was answered already")
		}
		name, err := userName(ctx, tx, r.userID)
		if err != nil {
			return err
		}
		if !yes {
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='rejected', decided_at=$2, updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
				return err
			}
			r.status = "rejected"
			if err := addStep(ctx, tx, r.id, &u.ID, "peer_no", ""); err != nil {
				return err
			}
			return pushRequest(ctx, tx, []int64{r.userID}, r, "sys.push.rq.peer_no", u.DisplayName, "", false)
		}
		b, err := loadRqBranch(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		// still as asked, and both still free
		was := sw.Shift.entry()
		var wasWith string
		if sw.With != nil {
			wasWith = sw.With.entry()
		}
		// the one asked is the one saying yes: when the manager gave their
		// shift to someone else meanwhile, it is not that one's yes (review 5b80f72 B16-27)
		var wasPeer int64
		if sw.PeerID != nil {
			wasPeer = *sw.PeerID
		}
		if err := checkSwap(ctx, tx, b, r.userID, sw, now, r.id); err != nil {
			return err
		}
		if sw.Shift.entry() != was || (sw.With != nil && sw.With.entry() != wasWith) {
			return errSwapChanged
		}
		if sw.PeerID == nil || *sw.PeerID != wasPeer || wasPeer != u.ID {
			return errSwapChanged
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='pending', detail=$2, updated_at=$3 WHERE id=$1`, r.id, r.detail, now); err != nil {
			return err
		}
		r.status = "pending"
		if err := addStep(ctx, tx, r.id, &u.ID, "peer_yes", ""); err != nil {
			return err
		}
		s, err := requestSettings(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		role, err := roleOf(ctx, tx, r.branchID, r.userID)
		if err != nil {
			return err
		}
		if s.Kinds["swap"].Approver == "none" && sw.SamePost && role != "manager" {
			if err := applySwap(ctx, tx, b, r, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='approved', decided_at=$2, updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
				return err
			}
			r.status = "approved"
			if err := addStep(ctx, tx, r.id, nil, "auto", ""); err != nil {
				return err
			}
			return pushRequest(ctx, tx, []int64{r.userID}, r, "sys.push.rq.approved", u.DisplayName, "", false)
		}
		approvers, err := requestApprovers(ctx, tx, r.branchID, r.userID, r.approver == "owner")
		if err != nil {
			return err
		}
		return pushRequest(ctx, tx, approvers, r, "sys.push.rq.new", name, "", true)
	})
}

// ---- the worker (§17.3 rota_open_notice) ----

// RotaOpenNotice lets swaps nobody answered in a day lapse, and tells the
// people of the post about open shifts of weeks sent to them, once.
func (a *App) RotaOpenNotice(ctx context.Context) (int, error) {
	return a.rotaOpenNoticeAt(ctx, time.Now())
}

func (a *App) rotaOpenNoticeAt(ctx context.Context, now time.Time) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.status='peer' AND r.submitted_at < $1
		ORDER BY r.id LIMIT 500`, now.Add(-rqSwapAge))
	if err != nil {
		return 0, err
	}
	lapsed, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) })
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range lapsed {
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE staff_requests SET status='expired', updated_at=$2 WHERE id=$1 AND status='peer'`, r.id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			n++
			r.status = "expired"
			if err := addStep(ctx, tx, r.id, nil, "expire", ""); err != nil {
				return err
			}
			return pushRequest(ctx, tx, []int64{r.userID}, r, "sys.push.rq.expired", "", "", false)
		}); err != nil {
			return n, err
		}
	}
	// open shifts of weeks sent to the people, not started, not told yet
	type openShift struct {
		row    rotaRow
		branch int64
		from   *int64
		sent   map[string][]string
	}
	rows, err = a.DB.Query(ctx, `SELECT s.id, s.branch_id, to_char(s.monday, 'YYYY-MM-DD'), to_char(s.day, 'YYYY-MM-DD'), s.start_min,
			s.end_min, s.starts_at, s.ends_at, s.label, s.post, s.from_user_id, w.published
		FROM rota_shifts s JOIN rota_weeks w ON w.branch_id = s.branch_id AND w.monday = s.monday
		WHERE s.open AND s.announced_at IS NULL AND s.starts_at > $1 AND w.published_at IS NOT NULL AND feature_on(s.branch_id, 'rota')
			-- only those in the week as sent: the rest would fill the 200 and never be told
			AND COALESCE(w.published->'open', '[]'::jsonb) ? (to_char(s.day, 'YYYY-MM-DD') || '|' || s.start_min || '|' || s.end_min || '|' || s.label || '|' || s.post)
		ORDER BY s.starts_at LIMIT 200`, now)
	if err != nil {
		return n, err
	}
	opens, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (openShift, error) {
		var o openShift
		err := row.Scan(&o.row.id, &o.branch, &o.row.monday, &o.row.day, &o.row.start, &o.row.end, &o.row.starts, &o.row.ends,
			&o.row.label, &o.row.post, &o.from, &o.sent)
		o.row.open = true
		return o, err
	})
	if err != nil {
		return n, err
	}
	people := map[int64]*rotaPeople{}
	for _, o := range opens {
		// told once it is in the week as sent (the manager published it)
		if !slices.Contains(o.sent["open"], o.row.entry()) {
			continue
		}
		if people[o.branch] == nil {
			if people[o.branch], err = loadRotaPeople(ctx, a.DB, o.branch); err != nil {
				return n, err
			}
		}
		rp := people[o.branch]
		from := ""
		if o.from != nil {
			from = rotaWho{user: *o.from}.key()
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE rota_shifts SET announced_at=$2 WHERE id=$1 AND announced_at IS NULL`, o.row.id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			var users []int64
			for _, p := range rp.people {
				if p.UserID == nil || p.Who == from || p.Role == "owner" || !samePost(rp, o.row.post, from, p.Who) {
					continue
				}
				// free that day: no shift then, not on leave
				var busy bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_shifts WHERE user_id=$1 AND day=$2::date)
					OR EXISTS (SELECT 1 FROM staff_leaves WHERE user_id=$1 AND status='approved' AND starts_at < $4 AND ends_at > $3)`,
					*p.UserID, o.row.day, o.row.starts, o.row.ends).Scan(&busy); err != nil {
					return err
				}
				if !busy {
					users = append(users, *p.UserID)
				}
			}
			n++
			return pushRota(ctx, tx, users, "sys.push.ro.open", o.row.day, o.branch)
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
