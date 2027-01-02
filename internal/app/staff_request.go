package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Staff requests (docs/STAFF_REQUEST_DESIGN.md §5): a person asks the store
// for something (leave, a missed clocking put right, anything else); a
// manager with the permission or the owner decides. This file is the
// requests; leave.go is what leave takes.

// PermRequestApprove: deciding the staff's requests (§11).
const PermRequestApprove = "request.approve"

// The kinds (§5.1) and the letters of their numbers: the first batch's,
// the rota's (swap, give away or pick up a shift; overtime), money's
// (borrowing, an expense claim, buying for the store) and leaving.
var requestKinds = []string{"leave", "punch", "swap", "overtime", "advance", "expense", "purchase", "resign", "other"}

var requestPrefix = map[string]string{"leave": "QJ", "punch": "BK", "swap": "HB", "overtime": "JB", "advance": "JK", "expense": "BX",
	"purchase": "CG", "resign": "LZ", "other": "SQ"}

// moneyKind: a request that moves money (§7)
func moneyKind(kind string) bool { return kind == "advance" || kind == "expense" || kind == "purchase" }

func requestNo(kind string, no int) string { return fmt.Sprintf("%s-%04d", requestPrefix[kind], no) }

// Limits.
const (
	rqTitleMax  = 60
	rqBodyMax   = 1000
	rqNoteMax   = 500
	rqFilesMax  = 6
	rqPastDays  = 60 // a leave or a clocking at most this far back
	rqRemindAge = 24 * time.Hour
	rqBlackouts = 20
)

var (
	errRqKindOff  = Err(http.StatusConflict, "KIND_OFF", "the store does not take this kind of request")
	errRqOwnerAsk = Err(http.StatusUnprocessableEntity, "OWNER_NO_REQUEST", "the owner does not ask anyone")
	errRqNotYours = Err(http.StatusForbidden, "NOT_YOURS", "this is someone else's request")
	errRqDecide   = Err(http.StatusForbidden, "CANNOT_DECIDE", "you cannot decide this request")
	errRqNoBox    = Err(http.StatusForbidden, "FORBIDDEN", "your role cannot see the staff's requests")
)

// ---- the store's settings (§5.3, §6.3) ----

// RequestKindSetting is one kind: taken or not, and who approves it.
type RequestKindSetting struct {
	On bool `json:"on"`
	// any (a manager or the owner), owner; for swaps also none (a swap
	// within a post goes through once the colleague says yes, §6.7)
	Approver string `json:"approver"`
}

// Blackout is a stretch of days no leave may be asked for.
type Blackout struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note"`
}

// RequestSettings is a store's rules for requests.
type RequestSettings struct {
	Kinds      map[string]RequestKindSetting `json:"kinds"`
	NoticeDays int                           `json:"notice_days"`
	Blackout   []Blackout                    `json:"blackout"`
	PunchFlag  int                           `json:"punch_flag"`
	ProofDays  int                           `json:"proof_days"`
	DayHours   float64                       `json:"day_hours"`
	// OwnerOver: a claim above it goes to the owner after a manager (nil:
	// the default line, ₱1,000 or so in the store's money); AdvanceCap: the
	// most one person may owe the store with what they ask (nil: no limit)
	OwnerOver  *int64 `json:"owner_over"`
	AdvanceCap *int64 `json:"advance_cap"`
	// OwnerOverDefault: the line that holds while OwnerOver is not set, for
	// the page to say (read only). The settings page wrote "不限" in the
	// empty box while claims above this still went on to the owner (review
	// 21f1e0c, found while fixing batch 2 and left for the pages' batch).
	OwnerOverDefault int64 `json:"owner_over_default"`
	// PurchaseOver: spending more than so many percent over a purchase's
	// budget, the approver looks again before it is settled (§7.3)
	PurchaseOver int        `json:"purchase_over"`
	UpdatedBy    string     `json:"updated_by"`
	UpdatedAt    *time.Time `json:"updated_at"`
}

func requestSettings(ctx context.Context, q Querier, branchID int64) (*RequestSettings, error) {
	s := &RequestSettings{Kinds: map[string]RequestKindSetting{}, NoticeDays: 3, Blackout: []Blackout{}, PunchFlag: 3, ProofDays: 90, DayHours: 8,
		PurchaseOver: 10, OwnerOverDefault: defaultOwnerOver}
	var kinds map[string]RequestKindSetting
	var at time.Time
	err := q.QueryRow(ctx, `SELECT r.kinds, r.notice_days, r.blackout, r.punch_flag, r.proof_days, r.day_hours::float8,
			r.owner_over, r.advance_cap, r.purchase_over, COALESCE(u.display_name, ''), r.updated_at
		FROM request_settings r LEFT JOIN users u ON u.id = r.updated_by WHERE r.branch_id=$1`, branchID).
		Scan(&kinds, &s.NoticeDays, &s.Blackout, &s.PunchFlag, &s.ProofDays, &s.DayHours, &s.OwnerOver, &s.AdvanceCap, &s.PurchaseOver,
			&s.UpdatedBy, &at)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if err == nil {
		s.UpdatedAt = &at
	}
	if s.Blackout == nil {
		s.Blackout = []Blackout{}
	}
	for _, k := range requestKinds {
		v, ok := kinds[k]
		if !ok {
			v = RequestKindSetting{On: true}
		}
		if v.Approver != "owner" && !(k == "swap" && v.Approver == "none") {
			v.Approver = "any"
		}
		if k == "advance" || k == "resign" {
			// only the owner lends the store's money (§7.1), and lets
			// someone go (§7.7)
			v.Approver = "owner"
		}
		s.Kinds[k] = v
	}
	return s, nil
}

// RequestSettingsOf reads a store's settings.
func (a *App) RequestSettingsOf(ctx context.Context, branchID int64) (*RequestSettings, error) {
	return requestSettings(ctx, a.DB, branchID)
}

// SaveRequestSettings changes a store's settings; only the owner.
func (a *App) SaveRequestSettings(ctx context.Context, u *User, branchID int64, in RequestSettings) (*RequestSettings, error) {
	if u.RoleIn(branchID) != "owner" {
		return nil, errOwnerOnlyRq
	}
	kinds := map[string]RequestKindSetting{}
	for _, k := range requestKinds {
		v, ok := in.Kinds[k]
		if !ok {
			v = RequestKindSetting{On: true}
		}
		if v.Approver == "" {
			v.Approver = "any"
		}
		if v.Approver != "owner" && v.Approver != "any" && !(k == "swap" && v.Approver == "none") {
			return nil, ErrValidation("approver is any or owner (none for swaps)")
		}
		kinds[k] = v
	}
	if in.NoticeDays < 0 || in.NoticeDays > 60 || in.PunchFlag < 0 || in.PunchFlag > 31 || in.DayHours < 1 || in.DayHours > 24 ||
		in.PurchaseOver < 0 || in.PurchaseOver > 100 {
		return nil, ErrValidation("a number is out of range")
	}
	if !slices.Contains([]int{30, 90, 180, 365}, in.ProofDays) {
		return nil, ErrValidation("proof_days is 30, 90, 180 or 365")
	}
	for _, v := range []*int64{in.OwnerOver, in.AdvanceCap} {
		if v != nil && (*v <= 0 || *v > moneyMax) {
			return nil, ErrValidation("an amount is out of range")
		}
	}
	if len(in.Blackout) > rqBlackouts {
		return nil, ErrValidation(fmt.Sprintf("at most %d stretches without leave", rqBlackouts))
	}
	if in.Blackout == nil {
		in.Blackout = []Blackout{}
	}
	for i, x := range in.Blackout {
		f, err1 := time.Parse("2006-01-02", x.From)
		t, err2 := time.Parse("2006-01-02", x.To)
		if err1 != nil || err2 != nil || t.Before(f) {
			return nil, ErrValidation("a stretch without leave runs from a day to a day not before it")
		}
		in.Blackout[i].Note = strings.TrimSpace(x.Note)
		if utf8.RuneCountInString(in.Blackout[i].Note) > 30 {
			return nil, ErrValidation("a note is at most 30 characters")
		}
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO request_settings (branch_id, kinds, notice_days, blackout, punch_flag, proof_days, day_hours,
			owner_over, advance_cap, purchase_over, updated_by, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,now())
		ON CONFLICT (branch_id) DO UPDATE SET kinds=$2, notice_days=$3, blackout=$4, punch_flag=$5, proof_days=$6, day_hours=$7,
			owner_over=$8, advance_cap=$9, purchase_over=$10, updated_by=$11, updated_at=now()`, branchID, kinds, in.NoticeDays, in.Blackout,
		in.PunchFlag, in.ProofDays, in.DayHours, in.OwnerOver, in.AdvanceCap, in.PurchaseOver, u.ID)
	if err != nil {
		return nil, err
	}
	return requestSettings(ctx, a.DB, branchID)
}

// ---- a request ----

// PunchAsk is a missed clocking (§6.8): the day, which end was missed and
// when it really was. both: the whole shift was missed.
type PunchAsk struct {
	Day   string `json:"day"`
	Which string `json:"which"` // on, off, both
	On    string `json:"on"`
	Off   string `json:"off"`
}

// requestDetail is the kind's own fields, kept with the request.
type requestDetail struct {
	Punch    *PunchAsk    `json:"punch,omitempty"`
	CoverID  *int64       `json:"cover_id,omitempty"`
	Swap     *SwapAsk     `json:"swap,omitempty"`
	Overtime *OvertimeAsk `json:"overtime,omitempty"`
	Advance  *AdvanceAsk  `json:"advance,omitempty"`
	Purchase *PurchaseAsk `json:"purchase,omitempty"`
	Resign   *ResignAsk   `json:"resign,omitempty"`
}

// RequestInput is a request as sent: by the person, or written down for
// them by a manager (UserID).
type RequestInput struct {
	BranchID int64        `json:"branch_id"`
	Kind     string       `json:"kind"`
	Title    string       `json:"title"`
	Body     string       `json:"body"`
	Leave    *LeaveAsk    `json:"leave"`
	Punch    *PunchAsk    `json:"punch"`
	Swap     *SwapAsk     `json:"swap"`
	Overtime *OvertimeAsk `json:"overtime"`
	Advance  *AdvanceAsk  `json:"advance"`
	Expense  *ExpenseAsk  `json:"expense"`
	Purchase *PurchaseAsk `json:"purchase"`
	Resign   *ResignAsk   `json:"resign"`
	UserID   int64        `json:"user_id"`
}

// RequestFile is a photo with a request.
type RequestFile struct {
	ID     int64     `json:"id"`
	By     string    `json:"by"`
	Mine   bool      `json:"mine"`
	Purged bool      `json:"purged"`
	At     time.Time `json:"at"`
}

// RequestStep is one thing that happened to a request.
type RequestStep struct {
	Action string    `json:"action"`
	By     string    `json:"by"`
	ByID   *int64    `json:"by_id"`
	Note   string    `json:"note"`
	At     time.Time `json:"at"`
}

// RequestLeave is a leave as a request shows it.
type RequestLeave struct {
	TypeID    int64     `json:"type_id"`
	TypeCode  string    `json:"type_code"`
	TypeName  string    `json:"type_name"`
	Paid      bool      `json:"paid"`
	QuotaUnit string    `json:"quota_unit"` // day, hour
	Unit      string    `json:"unit"`       // day, half, hour
	Half      string    `json:"half"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	// by the hour: the clock times in the store's time zone
	Start     string     `json:"start,omitempty"`
	End       string     `json:"end,omitempty"`
	Amount    float64    `json:"amount"`
	Status    string     `json:"status"`
	BackOn    string     `json:"back_on"`
	CoverID   *int64     `json:"cover_id"`
	CoverName string     `json:"cover_name"`
	Look      *LeaveLook `json:"look,omitempty"`
}

// LeaveLook is what the person and the approver see beside a leave (§6.4,
// §9): what is left, notice, days without leave, the person's bookings.
type LeaveLook struct {
	Days        float64        `json:"days"`
	WorkDays    []string       `json:"work_days"`
	Scheduled   bool           `json:"scheduled"`
	Left        *float64       `json:"left"`
	LeftAfter   *float64       `json:"left_after"`
	Over        float64        `json:"over"`
	Eligible    bool           `json:"eligible"`
	EligibleOn  string         `json:"eligible_on,omitempty"`
	NoticeDays  int            `json:"notice_days"`
	Ahead       int            `json:"ahead"`
	NoticeShort bool           `json:"notice_short"`
	Blackout    []Blackout     `json:"blackout"`
	ProofNeeded bool           `json:"proof_needed"`
	ProofDue    *time.Time     `json:"proof_due,omitempty"`
	Recent      int            `json:"recent"`
	Bookings    []LeaveBooking `json:"bookings"`
	// Shifts: the person's shifts on the rota the leave takes (§6.4)
	Shifts []LeaveShift `json:"shifts"`
}

// LeaveBooking is a service booking of the person during a leave: to give
// to someone else or move (§6.4).
type LeaveBooking struct {
	OrderID  int64     `json:"order_id"`
	No       string    `json:"no"`
	Customer string    `json:"customer"`
	Service  string    `json:"service"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// PunchLook is the shift a missed clocking changes (§6.8).
type PunchLook struct {
	ShiftID   *int64     `json:"shift_id"`
	StartedAt *time.Time `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	EndReason string     `json:"end_reason"`
	// Change: edit (that shift), add (a new one); Problem: why it cannot be done
	Change  string `json:"change"`
	Problem string `json:"problem,omitempty"`
	// Month: the person's missed clockings this month; Flag past the store's limit
	Month int  `json:"month"`
	Flag  bool `json:"flag"`
	// OffAt is when the clocking off is put, for a night shift ended the next
	// morning (review 5b80f72 B16-6)
	OffAt *time.Time `json:"off_at,omitempty"`
}

// RevokeAsk is the person asking to call off an approved leave, or to come
// back early (From: the first day back).
type RevokeAsk struct {
	AskedAt time.Time `json:"asked_at"`
	From    string    `json:"from"`
	Note    string    `json:"note"`
}

// StaffRequest is a request as the person or an approver sees it.
type StaffRequest struct {
	ID         int64         `json:"id"`
	BranchID   int64         `json:"branch_id"`
	BranchName string        `json:"branch_name"`
	Kind       string        `json:"kind"`
	No         string        `json:"no"`
	UserID     int64         `json:"user_id"`
	UserName   string        `json:"user_name"`
	Role       string        `json:"role"`
	Posts      []Post        `json:"posts"`
	HiredOn    string        `json:"hired_on"`
	Status     string        `json:"status"`
	Approver   string        `json:"approver"`
	Title      string        `json:"title"`
	Body       string        `json:"body"`
	Leave      *RequestLeave `json:"leave,omitempty"`
	Punch      *PunchAsk     `json:"punch,omitempty"`
	PunchLook  *PunchLook    `json:"punch_look,omitempty"`
	Swap       *SwapView     `json:"swap,omitempty"`
	Overtime   *OvertimeAsk  `json:"overtime,omitempty"`
	Advance    *AdvanceAsk   `json:"advance,omitempty"`
	Purchase   *PurchaseView `json:"purchase,omitempty"`
	Resign     *ResignView   `json:"resign,omitempty"`
	// a borrowing's or a claim's amount (a claim's: its receipts', then
	// what is approved) in the store's money
	Amount      int64          `json:"amount"`
	Currency    string         `json:"currency"`
	Receipts    []StaffReceipt `json:"receipts,omitempty"`
	Money       *RequestMoney  `json:"money,omitempty"`
	Revoke      *RevokeAsk     `json:"revoke,omitempty"`
	FiledBy     string         `json:"filed_by"`
	DecidedBy   string         `json:"decided_by"`
	DecidedAt   *time.Time     `json:"decided_at"`
	SubmittedAt time.Time      `json:"submitted_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	FileCount   int            `json:"file_count"`
	Files       []RequestFile  `json:"files,omitempty"`
	Steps       []RequestStep  `json:"steps,omitempty"`
	// for the reader
	Mine        bool `json:"mine"`
	CanDecide   bool `json:"can_decide"`
	CanWithdraw bool `json:"can_withdraw"`
	CanRevoke   bool `json:"can_revoke"`
	CanEdit     bool `json:"can_edit"`
	CanFile     bool `json:"can_file"`
	// the colleague a swap waits for may say yes or no
	CanAnswer bool `json:"can_answer"`
	// money may be paid against it
	CanPay bool `json:"can_pay"`
}

// requestRow is a request as stored.
type requestRow struct {
	id, merchantID, branchID, userID int64
	kind                             string
	no                               int
	status, approver, title, body    string
	detail                           requestDetail
	revokeAsked                      *time.Time
	revokeFrom, revokeNote           string
	filedBy, decidedBy               *int64
	decidedAt                        *time.Time
	submitted, updated               time.Time
	amount                           int64
	currency                         string
	// a purchase: what it came to, where it stands after approval ("",
	// check, done); a purchase settled or a leaving carried out (doneAt);
	// the person's account when they left (unsettled)
	spent     *int64
	settle    string
	doneAt    *time.Time
	unsettled *int64
}

const requestCols = `r.id, r.merchant_id, r.branch_id, r.user_id, r.kind, r.no, r.status, r.approver, r.title, r.body, r.detail,
	r.revoke_asked_at, COALESCE(to_char(r.revoke_from, 'YYYY-MM-DD'), ''), r.revoke_note, r.filed_by, r.decided_by, r.decided_at,
	r.submitted_at, r.updated_at, r.amount, r.currency, r.spent, COALESCE(r.settle, ''), r.done_at, r.unsettled`

func scanRequestRow(row pgx.Row) (*requestRow, error) {
	r := &requestRow{}
	err := row.Scan(&r.id, &r.merchantID, &r.branchID, &r.userID, &r.kind, &r.no, &r.status, &r.approver, &r.title, &r.body,
		&r.detail, &r.revokeAsked, &r.revokeFrom, &r.revokeNote, &r.filedBy, &r.decidedBy, &r.decidedAt, &r.submitted, &r.updated,
		&r.amount, &r.currency, &r.spent, &r.settle, &r.doneAt, &r.unsettled)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return r, err
}

func loadRequestRow(ctx context.Context, q Querier, id int64) (*requestRow, error) {
	return scanRequestRow(q.QueryRow(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.id=$1`, id))
}

func lockRequestRow(ctx context.Context, tx pgx.Tx, id int64) (*requestRow, error) {
	return scanRequestRow(tx.QueryRow(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.id=$1 FOR UPDATE`, id))
}

// leaveRow is a request's leave as stored.
type leaveRow struct {
	id, typeID          int64
	unit, half          string
	first, last, backOn string
	starts, ends        time.Time
	amount              float64
	status              string
}

func loadLeaveRow(ctx context.Context, q Querier, requestID int64) (*leaveRow, error) {
	l := &leaveRow{}
	err := q.QueryRow(ctx, `SELECT id, type_id, unit, half, to_char(first_day, 'YYYY-MM-DD'), to_char(last_day, 'YYYY-MM-DD'),
			COALESCE(to_char(back_on, 'YYYY-MM-DD'), ''), starts_at, ends_at, amount::float8, status
		FROM staff_leaves WHERE request_id=$1`, requestID).
		Scan(&l.id, &l.typeID, &l.unit, &l.half, &l.first, &l.last, &l.backOn, &l.starts, &l.ends, &l.amount, &l.status)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return l, err
}

// ---- who decides ----

// mayBoxRequests: the owner, or someone with the permission, sees a
// store's requests. The platform's look at a store does not (§11: the
// staff's privacy).
func mayBoxRequests(u *User, branchID int64) error {
	switch {
	case u.RoleIn(branchID) == "owner", u.Can(branchID, PermRequestApprove):
		return nil
	case u.RoleIn(branchID) == "":
		return ErrNotFound
	}
	return errRqNoBox
}

// needsOwner says only the owner may decide: the store's rule for the kind,
// handed on to the owner, or a manager's own request (§5.3).
func needsOwner(r *requestRow, requesterRole string) bool {
	return r.approver == "owner" || requesterRole == "manager" || requesterRole == "owner"
}

func mayDecide(u *User, r *requestRow, requesterRole string) bool {
	if u.ID == r.userID {
		return false
	}
	role := u.RoleIn(r.branchID)
	if role == "owner" {
		return true
	}
	if !u.Can(r.branchID, PermRequestApprove) {
		return false
	}
	// a claim above the store's line: whoever may see the staff's accounts
	// decides it like the owner (§11), unless it is a manager's own
	if (r.kind == "expense" || r.kind == "purchase") && r.approver == "owner" && requesterRole != "manager" && requesterRole != "owner" &&
		u.Can(r.branchID, PermStaffMoney) {
		return true
	}
	return !needsOwner(r, requesterRole)
}

func roleOf(ctx context.Context, q Querier, branchID, userID int64) (string, error) {
	var role string
	err := q.QueryRow(ctx, `SELECT role FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2`, branchID, userID).Scan(&role)
	if isNoRows(err) {
		return "", nil
	}
	return role, err
}

// requestApprovers is who may decide a request of the person: the owners,
// and unless ownerOnly the managers and order takers allowed to.
func requestApprovers(ctx context.Context, q Querier, branchID, requester int64, ownerOnly bool) ([]int64, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	type person struct {
		id   int64
		role string
	}
	var people []person
	if err := rowsEach(ctx, q, `SELECT u.id, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY u.id`, []any{branchID}, func(r pgx.Rows) error {
		var p person
		if err := r.Scan(&p.id, &p.role); err != nil {
			return err
		}
		people = append(people, p)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, p := range people {
		if p.id == requester && (p.role == "manager" || p.role == "owner") {
			ownerOnly = true
		}
	}
	var out []int64
	for _, p := range people {
		if p.id == requester {
			continue
		}
		if p.role == "owner" || (!ownerOnly && (p.role == "manager" || p.role == "cashier") &&
			slices.Contains(permsFor(conf, branchID, p.role), PermRequestApprove)) {
			out = append(out, p.id)
		}
	}
	return out, nil
}

// ---- reminders ----

// pushRequest tells people about a request: the title names it in each
// phone's language; the body is its number and the note, if any. office:
// the link opens the back office (approvers), else the workbench (the person).
func pushRequest(ctx context.Context, tx pgx.Tx, users []int64, r *requestRow, titleKey, name, note string, office bool) error {
	url := fmt.Sprintf("/work?tab=me&request=%d", r.id)
	if office {
		url = fmt.Sprintf("/merchant/requests?id=%d", r.id)
	}
	no := requestNo(r.kind, r.no)
	body := no
	if n := clipNote(note, 80); n != "" {
		body += " · " + n
	}
	for _, uid := range users {
		msg := PushMessage{TitleKey: titleKey, Body: body, Tag: fmt.Sprintf("request-%d", r.id), URL: url,
			Args: []string{"name", name, "no", no}, ArgKeys: []string{"kind", "sys.rq.kind." + r.kind}}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: uid, Message: msg}); err != nil {
			return err
		}
	}
	return nil
}

func clipNote(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

func userName(ctx context.Context, q Querier, id int64) (string, error) {
	var n string
	err := q.QueryRow(ctx, `SELECT display_name FROM users WHERE id=$1`, id).Scan(&n)
	return n, err
}

func addStep(ctx context.Context, tx pgx.Tx, requestID int64, by *int64, action, note string) error {
	_, err := tx.Exec(ctx, `INSERT INTO staff_request_steps (request_id, user_id, action, note) VALUES ($1,$2,$3,$4)`,
		requestID, by, action, note)
	return err
}

// ---- making a request ----

func cleanText(s string, max int, what string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", ErrValidation(fmt.Sprintf("%s is at most %d characters", what, max))
	}
	return s, nil
}

// checkPunch reads a missed clocking.
func checkPunch(b *rqBranch, p *PunchAsk, now time.Time) error {
	if p == nil {
		return ErrValidation("the day and the time are required")
	}
	d, err := b.day(p.Day)
	if err != nil {
		return err
	}
	if d.After(now) || d.Before(now.AddDate(0, 0, -rqPastDays)) {
		return ErrValidation(fmt.Sprintf("the day is today or within %d days before", rqPastDays))
	}
	switch p.Which {
	case "on":
		p.Off = ""
	case "off":
		p.On = ""
	case "both":
	default:
		return ErrValidation("which is on, off or both")
	}
	for _, t := range []string{p.On, p.Off} {
		if t == "" {
			continue
		}
		if _, ok := parseClock(t); !ok {
			return ErrValidation("times are like 09:58")
		}
	}
	if (p.Which != "off" && p.On == "") || (p.Which != "on" && p.Off == "") {
		return ErrValidation("the time is required")
	}
	return nil
}

// punchTimes turns a missed clocking into instants; an end before the start
// is the next morning.
func punchTimes(b *rqBranch, p *PunchAsk) (on, off *time.Time) {
	d := mustDay(b, p.Day)
	at := func(s string) *time.Time {
		m, ok := parseClock(s)
		if !ok {
			return nil
		}
		t := time.Date(d.Year(), d.Month(), d.Day(), 0, m, 0, 0, b.loc)
		return &t
	}
	on, off = at(p.On), at(p.Off)
	if on != nil && off != nil && !off.After(*on) {
		t := off.AddDate(0, 0, 1)
		off = &t
	}
	return on, off
}

// emergencyLeave: kinds asked for when something happens, not planned, so
// notice and the days without leave do not apply.
func emergencyLeave(code string) bool {
	return code == "sick" || code == "maternity" || code == "paternity" || code == "bereavement" || code == "solo_parent"
}

func blackoutHits(s *RequestSettings, first, last string) []Blackout {
	out := []Blackout{}
	for _, x := range s.Blackout {
		if x.From <= last && x.To >= first {
			out = append(out, x)
		}
	}
	return out
}

// leaveFor reads the kind and works out a leave asked for.
func (a *App) leaveFor(ctx context.Context, q Querier, b *rqBranch, userID int64, in *LeaveAsk, s *RequestSettings, now time.Time) (*leaveSpan, error) {
	if in == nil {
		return nil, ErrValidation("the leave is required")
	}
	t, err := scanLeaveType(q.QueryRow(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE id=$1 AND merchant_id=$2`, in.TypeID, b.merchantID))
	if isNoRows(err) || (err == nil && !t.Active) {
		return nil, Err(http.StatusUnprocessableEntity, "LEAVE_TYPE", "pick a kind of leave the store gives")
	}
	if err != nil {
		return nil, err
	}
	sp, err := spanLeave(ctx, q, b, userID, t, *in, s.DayHours)
	if err != nil {
		return nil, err
	}
	if sp.starts.Before(now.AddDate(0, 0, -rqPastDays)) {
		return nil, ErrValidation(fmt.Sprintf("a leave starts at most %d days back", rqPastDays))
	}
	return sp, nil
}

// checkLeave refuses a leave over another leave of the person's. Days
// without leave do not stop it: the leave is marked with them for whoever
// approves (Q7 A "提醒但不拦", the look's blackout; review 5b80f72 B16-24).
func checkLeave(ctx context.Context, q Querier, b *rqBranch, userID int64, sp *leaveSpan, s *RequestSettings, skip int64) error {
	var clash bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_leaves l WHERE l.merchant_id=$1 AND l.user_id=$2
		AND l.status IN ('asked', 'approved') AND l.request_id <> $3 AND l.starts_at < $5 AND l.ends_at > $4)`,
		b.merchantID, userID, skip, sp.starts, sp.ends).Scan(&clash); err != nil {
		return err
	}
	if clash {
		return Err(http.StatusConflict, "LEAVE_OVERLAP", "this overlaps another leave of yours")
	}
	return nil
}

// lockRqPerson makes one person's requests at a merchant wait for each
// other: two leaves sent at the same moment cannot both pass the overlap
// check, nor two borrowings the limit, and an approval sees what the other
// did (codex review 08d6ec0 M10). Taken before the checks, by a new request,
// one sent again and an approval.
func lockRqPerson(ctx context.Context, tx pgx.Tx, merchantID, userID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1208, hashtext($1))`, fmt.Sprintf("rq:%d:%d", merchantID, userID))
	return err
}

func insertLeave(ctx context.Context, tx pgx.Tx, b *rqBranch, requestID, userID int64, sp *leaveSpan) error {
	// the weeks of the leave are made, so that each shift it takes has its
	// number for the approver to decide on (§6.4)
	if err := makeWeeksFor(ctx, tx, b.id, b.loc, mustDay(b, sp.first), mustDay(b, sp.last), nil); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO staff_leaves (request_id, merchant_id, branch_id, user_id, type_id, unit, half, first_day, last_day,
			starts_at, ends_at, amount) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		requestID, b.merchantID, b.id, userID, sp.typ.ID, sp.unit, sp.half, sp.first, sp.last, sp.starts, sp.ends, sp.amount)
	return err
}

// requestCheck reads and checks the request's own fields: the title and
// words, a leave, a missed clocking. The leave comes back worked out.
func (a *App) requestCheck(ctx context.Context, q Querier, b *rqBranch, userID int64, in *RequestInput, s *RequestSettings, skip int64,
	now time.Time) (*leaveSpan, requestDetail, error) {
	var det requestDetail
	var err error
	if in.Title, err = cleanText(in.Title, rqTitleMax, "the title"); err != nil {
		return nil, det, err
	}
	if in.Body, err = cleanText(in.Body, rqBodyMax, "the reason"); err != nil {
		return nil, det, err
	}
	switch in.Kind {
	case "other":
		if in.Title == "" {
			return nil, det, ErrValidation("a title is required")
		}
	case "punch":
		if err := checkPunch(b, in.Punch, now); err != nil {
			return nil, det, err
		}
		det.Punch = in.Punch
		in.Title = ""
	case "leave":
		sp, err := a.leaveFor(ctx, q, b, userID, in.Leave, s, now)
		if err != nil {
			return nil, det, err
		}
		if err := checkLeave(ctx, q, b, userID, sp, s, skip); err != nil {
			return nil, det, err
		}
		if c := in.Leave.CoverID; c != nil {
			var ok bool
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id = r.user_id
				WHERE r.branch_id=$1 AND r.user_id=$2 AND u.active AND u.deleted_at IS NULL)`, b.id, *c).Scan(&ok); err != nil {
				return nil, det, err
			}
			if !ok || *c == userID {
				return nil, det, ErrValidation("the person to cover works in the store, and is not you")
			}
			det.CoverID = c
		}
		in.Title = ""
		return sp, det, nil
	case "swap":
		if err := checkSwap(ctx, q, b, userID, in.Swap, now, skip); err != nil {
			return nil, det, err
		}
		det.Swap = in.Swap
		in.Title = ""
	case "overtime":
		if err := checkOvertime(ctx, q, b, in.Overtime, now); err != nil {
			return nil, det, err
		}
		det.Overtime = in.Overtime
		in.Title = ""
	case "advance":
		if err := checkAdvance(ctx, q, b, userID, in.Advance, s, skip, now); err != nil {
			return nil, det, err
		}
		det.Advance = in.Advance
		in.Title = ""
	case "expense":
		if _, err := checkExpense(b, in.Expense, now); err != nil {
			return nil, det, err
		}
		in.Title = ""
	case "purchase":
		if err := checkPurchase(in); err != nil {
			return nil, det, err
		}
		det.Purchase = in.Purchase
	case "resign":
		if err := checkResign(ctx, q, b, userID, in.Resign, skip, now); err != nil {
			return nil, det, err
		}
		det.Resign = in.Resign
		in.Title = ""
	default:
		return nil, det, ErrValidation("kind is leave, punch, swap, overtime, advance, expense, purchase, resign or other")
	}
	return nil, det, nil
}

// NewRequest makes a request: the person's own, or one a manager writes
// down for someone (in.UserID; approved at once, "店里代填", §6.6).
func (a *App) NewRequest(ctx context.Context, u *User, in RequestInput, now time.Time) (*StaffRequest, error) {
	role := u.RoleIn(in.BranchID)
	if role == "" {
		return nil, ErrNotFound
	}
	filing := in.UserID != 0 && in.UserID != u.ID
	who := u.ID
	if filing {
		who = in.UserID
		if role != "owner" && !u.Can(in.BranchID, PermRequestApprove) {
			return nil, errRqDecide
		}
		r, err := roleOf(ctx, a.DB, in.BranchID, who)
		if err != nil {
			return nil, err
		}
		if r == "" {
			return nil, ErrNotFound
		}
		if r == "owner" {
			return nil, errRqOwnerAsk
		}
		if r == "manager" && role != "owner" {
			return nil, errRqDecide
		}
	} else if role == "owner" {
		return nil, errRqOwnerAsk
	}
	// 申请审批 off: nothing new is asked (docs/MERCHANT_FEATURES_DESIGN.md F13)
	if err := needFeature(ctx, a.DB, in.BranchID, "requests"); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, in.BranchID)
	if err != nil {
		return nil, err
	}
	s, err := requestSettings(ctx, a.DB, b.id)
	if err != nil {
		return nil, err
	}
	if k, ok := s.Kinds[in.Kind]; ok && !k.On && !filing {
		return nil, errRqKindOff
	}
	if filing && in.Kind == "swap" {
		return nil, ErrValidation("a manager changes the rota itself, not by a swap")
	}
	// a claim or a purchase comes with its receipts' photos, from the
	// person; a borrowing or a leaving date written down for someone is the
	// owner's (§7.1, §7.7)
	if filing && (in.Kind == "expense" || in.Kind == "purchase" || ((in.Kind == "advance" || in.Kind == "resign") && role != "owner")) {
		return nil, errRqDecide
	}
	if err := ensureLeaveTypes(ctx, a.DB, b); err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockRqPerson(ctx, tx, b.merchantID, who); err != nil {
			return err
		}
		sp, det, err := a.requestCheck(ctx, tx, b, who, &in, s, 0, now)
		if err != nil {
			return err
		}
		// the numbers of a store's requests count on, one at a time
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(199, $1::int)`, b.id%2147483647); err != nil {
			return err
		}
		var no int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(no), 0) + 1 FROM staff_requests WHERE branch_id=$1 AND kind=$2`,
			b.id, in.Kind).Scan(&no); err != nil {
			return err
		}
		approver := s.Kinds[in.Kind].Approver
		if approver == "none" {
			approver = "any"
		}
		// a swap or a shift given to someone waits for that person first
		status := "pending"
		if det.Swap != nil && det.Swap.PeerID != nil {
			status = "peer"
		}
		var filedBy *int64
		if filing {
			filedBy = &u.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO staff_requests (merchant_id, branch_id, kind, no, user_id, status, approver, title, body,
				detail, filed_by, submitted_at, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$12,$12) RETURNING id`,
			b.merchantID, b.id, in.Kind, no, who, status, approver, in.Title, in.Body, det, filedBy, now).Scan(&id); err != nil {
			return err
		}
		if sp != nil {
			if err := insertLeave(ctx, tx, b, id, who, sp); err != nil {
				return err
			}
		}
		if err := saveRequestMoney(ctx, tx, b, id, &in); err != nil {
			return err
		}
		r, err := lockRequestRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if !filing {
			if err := addStep(ctx, tx, id, &u.ID, "submit", ""); err != nil {
				return err
			}
			if status == "peer" {
				return pushRequest(ctx, tx, []int64{*det.Swap.PeerID}, r, "sys.push.rq.peer_ask", u.DisplayName, "", false)
			}
			approvers, err := requestApprovers(ctx, tx, b.id, who, approver == "owner")
			if err != nil {
				return err
			}
			return pushRequest(ctx, tx, approvers, r, "sys.push.rq.new", u.DisplayName, "", true)
		}
		if err := addStep(ctx, tx, id, &u.ID, "filed", ""); err != nil {
			return err
		}
		// filled in for someone by a manager where the store has the owner
		// decide this kind: it waits for the owner, as the person's own
		// would (review 5b80f72 B16-10: approved at once, the comp hours of
		// an overtime were given with no owner's look)
		if role != "owner" && approver == "owner" {
			approvers, err := requestApprovers(ctx, tx, b.id, who, true)
			if err != nil {
				return err
			}
			return pushRequest(ctx, tx, approvers, r, "sys.push.rq.new", u.DisplayName, "", true)
		}
		if err := a.approve(ctx, tx, b, r, u, nil, now); err != nil {
			return err
		}
		return pushRequest(ctx, tx, []int64{who}, r, "sys.push.rq.filed", u.DisplayName, "", false)
	})
	if err != nil {
		return nil, err
	}
	return a.RequestOf(ctx, u, id, "", now)
}

// approve makes a request approved and does what that brings (§5.1):
// leave is taken off the balance; a missed clocking is put into the
// attendance.
func (a *App) approve(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, by *User, shifts []ShiftChoice, now time.Time) error {
	if err := lockRqPerson(ctx, tx, r.merchantID, r.userID); err != nil {
		return err
	}
	switch r.kind {
	case "leave":
		l, err := loadLeaveRow(ctx, tx, r.id)
		if err != nil {
			return err
		}
		// another leave of theirs approved over the same time is not taken
		// off the balance twice (codex review 08d6ec0 M10)
		var clash bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_leaves o, staff_leaves l WHERE l.id=$1
			AND o.merchant_id=l.merchant_id AND o.user_id=l.user_id AND o.id <> l.id AND o.status='approved'
			AND o.starts_at < l.ends_at AND o.ends_at > l.starts_at)`, l.id).Scan(&clash); err != nil {
			return err
		}
		if clash {
			return Err(http.StatusConflict, "LEAVE_OVERLAP", "this overlaps another leave of theirs already approved")
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_leaves SET status='approved' WHERE id=$1`, l.id); err != nil {
			return err
		}
		// the shifts it takes: given up, given to someone, or kept (§6.4)
		if err := applyLeaveShifts(ctx, tx, b, r, l, shifts, by); err != nil {
			return err
		}
		if l.amount > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, request_id, by_user)
				VALUES ($1,$2,$3,'use',$4,$5,$6)`, r.merchantID, r.userID, l.typeID, -l.amount, r.id, by.ID); err != nil {
				return err
			}
		}
	case "swap":
		if err := applySwap(ctx, tx, b, r, now); err != nil {
			return err
		}
	case "overtime":
		if err := applyOvertime(ctx, tx, b, r, by); err != nil {
			return err
		}
	case "advance":
		if err := approveAdvance(ctx, tx, r); err != nil {
			return err
		}
	case "resign":
		if err := approveResign(ctx, tx, b, r, now); err != nil {
			return err
		}
	case "punch":
		look, err := punchLook(ctx, tx, b, r, now)
		if err != nil {
			return err
		}
		if look.Problem != "" {
			return ErrD(http.StatusConflict, "PUNCH_"+strings.ToUpper(look.Problem), "the attendance cannot be put right this way", look)
		}
		on, off := punchTimes(b, r.detail.Punch)
		if look.OffAt != nil {
			off = look.OffAt
		}
		reason := "补卡 " + requestNo(r.kind, r.no)
		if look.Change == "add" {
			if _, err := addShiftTx(ctx, tx, r.branchID, ShiftInput{UserID: r.userID, StartedAt: on, EndedAt: off}, reason, by); err != nil {
				return err
			}
		} else {
			in := ShiftInput{StartedAt: on, EndedAt: off}
			if err := editShiftTx(ctx, tx, r.branchID, *look.ShiftID, in, reason, by, now); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE staff_requests SET status='approved', decided_by=$2, decided_at=$3, updated_at=$3 WHERE id=$1`,
		r.id, by.ID, now)
	r.status = "approved"
	return err
}

// punchLook finds the shift a missed clocking changes: the day's shift
// that started after the time missed (clocked on late), the day's shift that
// the system ended or is still running (clocking off missed), or none (the
// whole shift missed: added).
func punchLook(ctx context.Context, q Querier, b *rqBranch, r *requestRow, now time.Time) (*PunchLook, error) {
	p := r.detail.Punch
	out := &PunchLook{}
	if p == nil {
		return out, nil
	}
	day := mustDay(b, p.Day)
	monthStart := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, b.loc)
	if err := q.QueryRow(ctx, `SELECT count(*) FROM staff_requests WHERE branch_id=$1 AND user_id=$2 AND kind='punch'
		AND status IN ('pending', 'approved') AND (detail->'punch'->>'day')::date >= $3::date AND (detail->'punch'->>'day')::date < $4::date`,
		r.branchID, r.userID, monthStart.Format("2006-01-02"), monthStart.AddDate(0, 1, 0).Format("2006-01-02")).Scan(&out.Month); err != nil {
		return nil, err
	}
	s, err := requestSettings(ctx, q, r.branchID)
	if err != nil {
		return nil, err
	}
	out.Flag = s.PunchFlag > 0 && out.Month > s.PunchFlag
	on, off := punchTimes(b, p)
	type sh struct {
		id         int64
		start      time.Time
		end        *time.Time
		endReason  string
		editReason string
	}
	// the day's shifts, and the day before's (a night shift running into this
	// morning) apart
	var shifts, before []sh
	if err := rowsEach(ctx, q, `SELECT id, started_at, ended_at, end_reason, edit_reason FROM staff_shifts
		WHERE user_id=$1 AND branch_id=$2 AND NOT voided AND started_at >= $3 AND started_at < $4 ORDER BY started_at`,
		[]any{r.userID, r.branchID, day.AddDate(0, 0, -1), day.AddDate(0, 0, 1)}, func(row pgx.Rows) error {
			var x sh
			if err := row.Scan(&x.id, &x.start, &x.end, &x.endReason, &x.editReason); err != nil {
				return err
			}
			if x.start.Before(day) {
				before = append(before, x)
			} else {
				shifts = append(shifts, x)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	pick := func(x sh) {
		id := x.id
		out.ShiftID, out.StartedAt, out.EndedAt, out.EndReason, out.Change = &id, &x.start, x.end, x.endReason, "edit"
	}
	// already put right by this request
	reason := "补卡 " + requestNo(r.kind, r.no)
	for _, x := range append(before, shifts...) {
		if x.editReason == reason {
			pick(x)
			if p.Which == "off" && x.end != nil {
				e := *x.end
				out.OffAt = &e
			}
			return out, nil
		}
	}
	switch p.Which {
	case "on":
		for _, x := range shifts {
			if x.start.After(*on) {
				pick(x)
				return out, nil
			}
		}
		out.Problem = "no_shift"
	case "off":
		for i := len(shifts) - 1; i >= 0; i-- {
			x := shifts[i]
			if !x.start.Before(*off) {
				continue
			}
			if x.end == nil || x.endReason == "auto" || x.end.After(*off) || x.end.Before(*off) {
				pick(x)
				return out, nil
			}
		}
		// a night shift whose clocking off is missing, ended the next
		// morning: the day is the shift's (off the day after) or the
		// morning's (the shift began the day before; review 5b80f72 B16-6)
		missing := func(x sh) bool { return x.end == nil || x.endReason == "auto" }
		next := off.AddDate(0, 0, 1)
		// one whose end would be still to come is passed over for the
		// shift of the night before: someone on nights again tonight who
		// asks for this morning's clocking off means last night's shift,
		// not tonight's, whose end tomorrow morning was refused as not
		// come yet (review 21f1e0c B12b…B16-18). It is taken, and refused
		// so, only when no other fits.
		var later *sh
		var laterAt time.Time
		for _, c := range []struct {
			list []sh
			at   time.Time
		}{{shifts, next}, {before, *off}} {
			for i := len(c.list) - 1; i >= 0; i-- {
				x := c.list[i]
				if missing(x) && x.start.Before(c.at) && c.at.Sub(x.start) <= 24*time.Hour {
					if c.at.After(now) {
						if later == nil {
							later, laterAt = &x, c.at
						}
						continue
					}
					pick(x)
					at := c.at
					out.OffAt = &at
					return out, nil
				}
			}
		}
		if later != nil {
			pick(*later)
			out.OffAt, out.Problem = &laterAt, "future"
			return out, nil
		}
		out.Problem = "no_shift"
	case "both":
		for _, x := range shifts {
			end := now
			if x.end != nil {
				end = *x.end
			}
			if x.start.Before(*off) && end.After(*on) {
				pick(x)
				out.Problem = "overlap"
				return out, nil
			}
		}
		out.Change = "add"
	}
	if off != nil && off.After(now) {
		out.Problem = "future"
	}
	return out, nil
}

// ---- reading ----

// RequestOf reads one request for the person who made it or someone who
// may see the store's requests; lang names the kinds of leave.
func (a *App) RequestOf(ctx context.Context, u *User, id int64, lang string, now time.Time) (*StaffRequest, error) {
	r, err := loadRequestRow(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	mine := r.userID == u.ID
	boss := mayBoxRequests(u, r.branchID) == nil
	asked := r.detail.Swap != nil && r.detail.Swap.PeerID != nil && *r.detail.Swap.PeerID == u.ID
	if !mine && !boss && !asked {
		return nil, ErrNotFound
	}
	list, err := a.viewRequests(ctx, a.DB, u, []*requestRow{r}, lang, now, true)
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// viewRequests turns stored requests into what the reader sees; full adds
// the steps, the files and what the approver weighs.
func (a *App) viewRequests(ctx context.Context, q Querier, u *User, rows []*requestRow, lang string, now time.Time, full bool) ([]*StaffRequest, error) {
	out := make([]*StaffRequest, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	var ids, users []int64
	branches := map[int64]*rqBranch{}
	for _, r := range rows {
		ids = append(ids, r.id)
		users = append(users, r.userID)
		if r.filedBy != nil {
			users = append(users, *r.filedBy)
		}
		if r.decidedBy != nil {
			users = append(users, *r.decidedBy)
		}
		if r.detail.CoverID != nil {
			users = append(users, *r.detail.CoverID)
		}
		if sw := r.detail.Swap; sw != nil {
			if sw.PeerID != nil {
				users = append(users, *sw.PeerID)
			}
			if sw.To != 0 {
				users = append(users, sw.To)
			}
		}
		if branches[r.branchID] == nil {
			b, err := loadRqBranch(ctx, q, r.branchID)
			if err != nil {
				return nil, err
			}
			branches[r.branchID] = b
		}
	}
	names := map[int64]string{}
	if err := rowsEach(ctx, q, `SELECT id, display_name FROM users WHERE id = ANY($1)`, []any{users}, func(r pgx.Rows) error {
		var id int64
		var n string
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		names[id] = n
		return nil
	}); err != nil {
		return nil, err
	}
	type roleKey struct{ branch, user int64 }
	roles := map[roleKey][2]string{}
	if err := rowsEach(ctx, q, `SELECT branch_id, user_id, role, COALESCE(to_char(hired_on, 'YYYY-MM-DD'), '') FROM user_branch_roles
		WHERE user_id = ANY($1)`, []any{users}, func(r pgx.Rows) error {
		var k roleKey
		var role, hired string
		if err := r.Scan(&k.branch, &k.user, &role, &hired); err != nil {
			return err
		}
		roles[k] = [2]string{role, hired}
		return nil
	}); err != nil {
		return nil, err
	}
	posts, err := loadPosts(ctx, q, `p.user_id = ANY($1)`, users)
	if err != nil {
		return nil, err
	}
	// leave
	leaves := map[int64]*leaveRow{}
	if err := rowsEach(ctx, q, `SELECT request_id, id, type_id, unit, half, to_char(first_day, 'YYYY-MM-DD'), to_char(last_day, 'YYYY-MM-DD'),
			COALESCE(to_char(back_on, 'YYYY-MM-DD'), ''), starts_at, ends_at, amount::float8, status
		FROM staff_leaves WHERE request_id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var rid int64
		l := &leaveRow{}
		if err := r.Scan(&rid, &l.id, &l.typeID, &l.unit, &l.half, &l.first, &l.last, &l.backOn, &l.starts, &l.ends, &l.amount, &l.status); err != nil {
			return err
		}
		leaves[rid] = l
		return nil
	}); err != nil {
		return nil, err
	}
	types := map[int64]*LeaveType{}
	for _, b := range branches {
		list, err := a.leaveTypes(ctx, q, b, lang, false)
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			types[t.ID] = t
		}
	}
	fileCount := map[int64]int{}
	if err := rowsEach(ctx, q, `SELECT request_id, count(*) FROM staff_request_files WHERE request_id = ANY($1) GROUP BY request_id`,
		[]any{ids}, func(r pgx.Rows) error {
			var id int64
			var n int
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			fileCount[id] = n
			return nil
		}); err != nil {
		return nil, err
	}
	for _, r := range rows {
		b := branches[r.branchID]
		rr := roles[roleKey{r.branchID, r.userID}]
		x := &StaffRequest{ID: r.id, BranchID: r.branchID, BranchName: b.name, Kind: r.kind, No: requestNo(r.kind, r.no), UserID: r.userID,
			UserName: names[r.userID], Role: rr[0], HiredOn: rr[1], Posts: posts[postKey{r.userID, r.branchID}], Status: r.status,
			Approver: r.approver, Title: r.title, Body: r.body, DecidedAt: r.decidedAt, SubmittedAt: r.submitted, UpdatedAt: r.updated,
			FileCount: fileCount[r.id], Mine: r.userID == u.ID}
		if x.Posts == nil {
			x.Posts = []Post{}
		}
		if needsOwner(r, rr[0]) {
			x.Approver = "owner"
		}
		if r.filedBy != nil {
			x.FiledBy = names[*r.filedBy]
		}
		if r.decidedBy != nil {
			x.DecidedBy = names[*r.decidedBy]
		}
		if r.revokeAsked != nil {
			x.Revoke = &RevokeAsk{AskedAt: *r.revokeAsked, From: r.revokeFrom, Note: r.revokeNote}
		}
		x.Punch = r.detail.Punch
		x.Overtime = r.detail.Overtime
		x.Advance, x.Amount, x.Currency = r.detail.Advance, r.amount, r.currency
		if sw := r.detail.Swap; sw != nil {
			v := &SwapView{SwapAsk: *sw}
			if sw.PeerID != nil {
				v.PeerName = names[*sw.PeerID]
				v.CanAnswer = r.status == "peer" && *sw.PeerID == u.ID
			}
			if sw.To != 0 {
				v.ToName = names[sw.To]
			}
			x.Swap, x.CanAnswer = v, v.CanAnswer
		}
		if l := leaves[r.id]; l != nil {
			t := types[l.typeID]
			rl := &RequestLeave{TypeID: l.typeID, Unit: l.unit, Half: l.half, From: l.first, To: l.last, StartsAt: l.starts, EndsAt: l.ends,
				Amount: l.amount, Status: l.status, BackOn: l.backOn, CoverID: r.detail.CoverID}
			if t != nil {
				rl.TypeCode, rl.TypeName, rl.Paid, rl.QuotaUnit = t.Code, t.Name, t.Paid, t.Unit
			}
			if rl.Unit == "hour" {
				rl.Start, rl.End = l.starts.In(b.loc).Format("15:04"), l.ends.In(b.loc).Format("15:04")
			}
			if r.detail.CoverID != nil {
				rl.CoverName = names[*r.detail.CoverID]
			}
			x.Leave = rl
		}
		ended := x.Leave != nil && !x.Leave.EndsAt.After(now)
		x.CanDecide = mayDecide(u, r, rr[0]) && (r.status == "pending" || (r.status == "approved" && r.kind == "leave" && !ended))
		x.CanWithdraw = x.Mine && (r.status == "pending" || r.status == "returned" || r.status == "peer")
		x.CanEdit = x.Mine && r.status == "returned"
		x.CanRevoke = x.Mine && r.status == "approved" && r.kind == "leave" && !ended && r.revokeAsked == nil
		x.CanFile = x.Mine && (r.status == "pending" || r.status == "returned" || r.status == "approved") && x.FileCount < rqFilesMax
		if moneyKind(r.kind) {
			// what it stands at; the same receipt elsewhere only in full, for
			// whoever decides
			boss := full && mayBoxRequests(u, r.branchID) == nil
			var err error
			if x.Money, x.Receipts, err = a.requestMoney(ctx, q, r, boss, now); err != nil {
				return nil, err
			}
			x.CanPay = r.status == "approved" && x.Money.MayPay > 0 && mayPay(u, r.branchID) == nil
			// an approved borrowing not paid out yet can be called off
			if r.kind == "advance" && r.status == "approved" && x.Money.Paid == 0 && mayDecide(u, r, x.Role) {
				x.CanDecide = true
			}
			if r.kind == "purchase" {
				if x.Purchase, err = a.purchaseView(ctx, q, u, r, x.Money, x.Role, now); err != nil {
					return nil, err
				}
				if r.status == "approved" && (r.settle == "check" || (r.settle == "" && x.Purchase.MayCallOff)) && mayDecide(u, r, x.Role) {
					x.CanDecide = true
				}
				x.CanPay = x.CanPay || (x.Purchase.MaySupplier && mayPay(u, r.branchID) == nil)
			}
		}
		if r.kind == "resign" {
			var err error
			if x.Resign, err = resignView(ctx, q, branches[r.branchID], r, now); err != nil {
				return nil, err
			}
			if r.status == "approved" && r.doneAt == nil && mayDecide(u, r, x.Role) {
				x.CanDecide = true
			}
		}
		out = append(out, x)
	}
	if !full {
		return out, nil
	}
	for i, r := range rows {
		x := out[i]
		boss := mayBoxRequests(u, r.branchID) == nil
		b := branches[r.branchID]
		x.Steps = []RequestStep{}
		if err := rowsEach(ctx, q, `SELECT s.action, COALESCE(u.display_name, ''), s.user_id, s.note, s.at FROM staff_request_steps s
			LEFT JOIN users u ON u.id = s.user_id WHERE s.request_id=$1 ORDER BY s.id`, []any{r.id}, func(row pgx.Rows) error {
			var s RequestStep
			if err := row.Scan(&s.Action, &s.By, &s.ByID, &s.Note, &s.At); err != nil {
				return err
			}
			x.Steps = append(x.Steps, s)
			return nil
		}); err != nil {
			return nil, err
		}
		x.Files = []RequestFile{}
		if err := rowsEach(ctx, q, `SELECT f.id, COALESCE(u.display_name, ''), f.user_id = $2, f.purged_at IS NOT NULL, f.created_at
			FROM staff_request_files f LEFT JOIN users u ON u.id = f.user_id WHERE f.request_id=$1 ORDER BY f.id`, []any{r.id, u.ID},
			func(row pgx.Rows) error {
				var f RequestFile
				var mine *bool
				if err := row.Scan(&f.ID, &f.By, &mine, &f.Purged, &f.At); err != nil {
					return err
				}
				f.Mine = mine != nil && *mine
				x.Files = append(x.Files, f)
				return nil
			}); err != nil {
			return nil, err
		}
		if x.Leave != nil {
			s, err := requestSettings(ctx, q, r.branchID)
			if err != nil {
				return nil, err
			}
			look, err := a.leaveLook(ctx, q, b, r, leaves[r.id], types[x.Leave.TypeID], s, len(x.Files) > 0, boss, now)
			if err != nil {
				return nil, err
			}
			x.Leave.Look = look
		}
		if r.kind == "punch" && boss {
			if x.PunchLook, err = punchLook(ctx, q, b, r, now); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// leaveLook works out what the person and the approver weigh: what is left,
// notice, days without leave, the proof, how often lately, the bookings.
func (a *App) leaveLook(ctx context.Context, q Querier, b *rqBranch, r *requestRow, l *leaveRow, t *LeaveType, s *RequestSettings,
	hasFiles, boss bool, now time.Time) (*LeaveLook, error) {
	look := &LeaveLook{NoticeDays: s.NoticeDays, Blackout: []Blackout{}, Bookings: []LeaveBooking{}, WorkDays: []string{}, Eligible: true,
		Shifts: []LeaveShift{}}
	if t == nil || l == nil {
		return look, nil
	}
	var err error
	if look.Shifts, err = a.leaveShifts(ctx, q, b, r, l, boss && r.status == "pending"); err != nil {
		return nil, err
	}
	work, scheduled, err := scheduleDays(ctx, q, b, r.userID, l.first, l.last)
	if err != nil {
		return nil, err
	}
	look.Scheduled = scheduled
	for d := mustDay(b, l.first); !d.After(mustDay(b, l.last)); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		if !scheduled || work[k] {
			look.WorkDays = append(look.WorkDays, k)
		}
	}
	switch {
	case t.Unit == "hour":
		look.Days = round2(l.amount / s.DayHours)
	default:
		look.Days = l.amount
	}
	bal, err := a.balancesOf(ctx, q, b, r.userID, []*LeaveType{t}, now)
	if err != nil {
		return nil, err
	}
	look.Eligible, look.EligibleOn = bal[0].Eligible, bal[0].EligibleOn
	if left := bal[0].Left; left != nil {
		v := *left
		look.Left = &v
		after := v
		if l.status == "asked" {
			after = round2(v - l.amount)
		}
		look.LeftAfter = &after
		if after < 0 {
			look.Over = round2(-after)
		}
	}
	if t.EachMax != nil && l.amount > *t.EachMax {
		look.Over = max(look.Over, round2(l.amount-*t.EachMax))
	}
	asked := r.submitted.In(b.loc)
	askedDay := time.Date(asked.Year(), asked.Month(), asked.Day(), 0, 0, 0, 0, b.loc)
	look.Ahead = int(mustDay(b, l.first).Sub(askedDay).Hours() / 24)
	look.NoticeShort = !emergencyLeave(t.Code) && r.filedBy == nil && look.Ahead < s.NoticeDays
	if !emergencyLeave(t.Code) {
		look.Blackout = blackoutHits(s, l.first, l.last)
	}
	if t.ProofOver != nil && look.Days > *t.ProofOver {
		look.ProofNeeded = !hasFiles
		due := r.submitted.Add(72 * time.Hour)
		look.ProofDue = &due
	}
	if !boss {
		return look, nil
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM staff_requests WHERE user_id=$1 AND merchant_id=$2 AND kind='leave'
		AND status='approved' AND id <> $3 AND submitted_at > $4`, r.userID, r.merchantID, r.id, now.AddDate(0, -3, 0)).Scan(&look.Recent); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT DISTINCT ON (o.id) o.id, o.public_no, o.customer_name, oi.name, lower(sb.during), upper(sb.during)
		FROM service_busy sb JOIN service_staff ss ON ss.id = sb.staff_id JOIN order_items oi ON oi.id = sb.order_item_id
		JOIN orders o ON o.id = oi.order_id
		WHERE ss.user_id=$1 AND ss.branch_id IN (SELECT id FROM branches WHERE merchant_id=$2) AND sb.kind='do'
			AND sb.during && tstzrange($3, $4) AND o.service_status NOT IN ('cancelled', 'no_show', 'done')
		ORDER BY o.id, lower(sb.during)`, []any{r.userID, r.merchantID, l.starts, l.ends}, func(row pgx.Rows) error {
		var x LeaveBooking
		if err := row.Scan(&x.OrderID, &x.No, &x.Customer, &x.Service, &x.StartsAt, &x.EndsAt); err != nil {
			return err
		}
		look.Bookings = append(look.Bookings, x)
		return nil
	})
	slices.SortFunc(look.Bookings, func(x, y LeaveBooking) int { return x.StartsAt.Compare(y.StartsAt) })
	return look, err
}

// LeavePreview works out a leave before it is asked for (§9: "填请假单时
// 自动显示"): how many days, what would be left, notice, the days without
// leave, the person's bookings.
func (a *App) LeavePreview(ctx context.Context, u *User, branchID int64, in LeaveAsk, lang string, now time.Time) (*RequestLeave, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	s, err := requestSettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if err := ensureLeaveTypes(ctx, a.DB, b); err != nil {
		return nil, err
	}
	sp, err := a.leaveFor(ctx, a.DB, b, u.ID, &in, s, now)
	if err != nil {
		return nil, err
	}
	types, err := a.leaveTypes(ctx, a.DB, b, lang, false)
	if err != nil {
		return nil, err
	}
	var t *LeaveType
	for _, x := range types {
		if x.ID == sp.typ.ID {
			t = x
		}
	}
	r := &requestRow{merchantID: b.merchantID, branchID: b.id, userID: u.ID, kind: "leave", submitted: now}
	l := &leaveRow{typeID: sp.typ.ID, unit: sp.unit, half: sp.half, first: sp.first, last: sp.last, starts: sp.starts, ends: sp.ends,
		amount: sp.amount, status: "asked"}
	look, err := a.leaveLook(ctx, a.DB, b, r, l, t, s, false, true, now)
	if err != nil {
		return nil, err
	}
	look.Recent = 0
	// a clash is said, not refused here
	out := &RequestLeave{TypeID: t.ID, TypeCode: t.Code, TypeName: t.Name, Paid: t.Paid, QuotaUnit: t.Unit, Unit: sp.unit, Half: sp.half,
		From: sp.first, To: sp.last, StartsAt: sp.starts, EndsAt: sp.ends, Amount: sp.amount, Status: "preview", Look: look}
	if sp.unit == "hour" {
		out.Start, out.End = sp.starts.In(b.loc).Format("15:04"), sp.ends.In(b.loc).Format("15:04")
	}
	return out, nil
}

// ---- the box (§10) ----

// RequestQuery narrows the store's requests.
type RequestQuery struct {
	Box    string // todo, all, topay (approved borrowings and claims with money still to go out)
	Kind   string
	Status string
	UserID int64
	From   string
	To     string
}

// RequestBox is the "待处理" or "全部申请" tab.
type RequestBox struct {
	Items  []*StaffRequest `json:"items"`
	Counts map[string]int  `json:"counts"` // what waits for the reader, by kind
	Todo   int             `json:"todo"`
	// ToPay: approved borrowings and claims with money to go out yet
	ToPay  int             `json:"to_pay"`
	People []RequestPerson `json:"people"`
	Today  string          `json:"today"`
	// Currency: the store's, for the money written down for a person
	Currency string `json:"currency"`
}

// RequestPerson is someone of the store, to file for or to pick.
type RequestPerson struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func storePeople(ctx context.Context, q Querier, branchID int64) ([]RequestPerson, error) {
	out := []RequestPerson{}
	err := rowsEach(ctx, q, `SELECT u.id, u.display_name, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY u.display_name, u.id`, []any{branchID}, func(r pgx.Rows) error {
		var p RequestPerson
		if err := r.Scan(&p.ID, &p.Name, &p.Role); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// requestTodoSQL: the request r waits for somebody's decision.
const requestTodoSQL = `(r.status='pending' OR (r.status='approved' AND (r.revoke_asked_at IS NOT NULL OR r.settle = 'check')))`

// todoRows reads what waits for the reader in a store: requests waiting,
// and approved leave the person asked to call off.
func todoRows(ctx context.Context, q Querier, u *User, branchID int64) ([]*requestRow, error) {
	rows, err := q.Query(ctx, `SELECT `+requestCols+`, COALESCE(x.role, '') FROM staff_requests r
		LEFT JOIN user_branch_roles x ON x.branch_id = r.branch_id AND x.user_id = r.user_id
		WHERE r.branch_id=$1 AND `+requestTodoSQL+`
		ORDER BY r.submitted_at, r.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*requestRow
	for rows.Next() {
		r := &requestRow{}
		var role string
		if err := rows.Scan(&r.id, &r.merchantID, &r.branchID, &r.userID, &r.kind, &r.no, &r.status, &r.approver, &r.title, &r.body,
			&r.detail, &r.revokeAsked, &r.revokeFrom, &r.revokeNote, &r.filedBy, &r.decidedBy, &r.decidedAt, &r.submitted, &r.updated,
			&r.amount, &r.currency, &r.spent, &r.settle, &r.doneAt, &r.unsettled, &role); err != nil {
			return nil, err
		}
		if mayDecide(u, r, role) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// RequestBoxOf reads the store's requests for the back office.
func (a *App) RequestBoxOf(ctx context.Context, u *User, branchID int64, q RequestQuery, lang string, now time.Time) (*RequestBox, error) {
	if err := mayBoxRequests(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	todo, err := todoRows(ctx, a.DB, u, branchID)
	if err != nil {
		return nil, err
	}
	out := &RequestBox{Counts: map[string]int{}, Todo: len(todo), Today: b.today(now)}
	if out.Currency, err = branchCurrency(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	for _, r := range todo {
		out.Counts[r.kind]++
	}
	if out.People, err = storePeople(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	topay, err := toPayRows(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.ToPay = len(topay)
	var rows []*requestRow
	if q.Box == "topay" {
		rows = topay
	} else if q.Box == "all" {
		where := []string{"r.branch_id=$1"}
		args := []any{branchID}
		add := func(cond string, v any) {
			args = append(args, v)
			where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
		}
		if slices.Contains(requestKinds, q.Kind) {
			add("r.kind=?", q.Kind)
		}
		if q.Status != "" {
			add("r.status=?", q.Status)
		}
		if q.UserID != 0 {
			add("r.user_id=?", q.UserID)
		}
		b, err := loadRqBranch(ctx, a.DB, branchID)
		if err != nil {
			return nil, err
		}
		if q.From != "" {
			d, err := b.day(q.From)
			if err != nil {
				return nil, err
			}
			add("r.submitted_at >= ?", d)
		}
		if q.To != "" {
			d, err := b.day(q.To)
			if err != nil {
				return nil, err
			}
			add("r.submitted_at < ?", d.AddDate(0, 0, 1))
		}
		list, err := a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE `+strings.Join(where, " AND ")+`
			ORDER BY r.submitted_at DESC, r.id DESC LIMIT 300`, args...)
		if err != nil {
			return nil, err
		}
		rows, err = pgx.CollectRows(list, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) })
		if err != nil {
			return nil, err
		}
	} else {
		for _, r := range todo {
			if q.Kind == "" || q.Kind == r.kind {
				rows = append(rows, r)
			}
		}
	}
	if out.Items, err = a.viewRequests(ctx, a.DB, u, rows, lang, now, false); err != nil {
		return nil, err
	}
	return out, nil
}

// RequestBadge is the number on the side menu: what waits for the reader.
func (a *App) RequestBadge(ctx context.Context, u *User, branchID int64) (int, error) {
	n := 0
	if mayBoxRequests(u, branchID) == nil {
		todo, err := todoRows(ctx, a.DB, u, branchID)
		if err != nil {
			return 0, err
		}
		n = len(todo)
	}
	// and the final warnings waiting for the reader's review (§10)
	d, err := disciplineBadge(ctx, a.DB, u, branchID, time.Now())
	return n + d, err
}

// ---- the person's own (§9) ----

// MyRequests is the "申请" block of the workbench's Me tab.
type MyRequests struct {
	Kinds []string        `json:"kinds"`
	Items []*StaffRequest `json:"items"`
	// Asks: swaps and shifts colleagues ask the person to say yes to (§6.7)
	Asks      []*StaffRequest `json:"asks"`
	Open      int             `json:"open"`
	Todo      int             `json:"todo"`
	OnLeave   *LeaveNow       `json:"on_leave"`
	Mates     []RequestPerson `json:"mates"`
	Approvers []string        `json:"approvers"`
	Owner     bool            `json:"owner"`
	// the store's day today, and how many days ahead a leave is asked
	Today      string `json:"today"`
	NoticeDays int    `json:"notice_days"`
	// money (§7): the store's currency, the person's account there (+ owed
	// to them, − they owe), the most one may owe, and the money paid out to
	// them they have not said they got
	Currency    string `json:"currency"`
	Due         int64  `json:"due"`
	AdvanceCap  *int64 `json:"advance_cap"`
	Unconfirmed int    `json:"unconfirmed"`
}

// MyRequestsOf reads the person's requests in a store.
func (a *App) MyRequestsOf(ctx context.Context, u *User, branchID int64, lang string, now time.Time) (*MyRequests, error) {
	role := u.RoleIn(branchID)
	if role == "" {
		return nil, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	s, err := requestSettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &MyRequests{Kinds: []string{}, Mates: []RequestPerson{}, Approvers: []string{}, Owner: role == "owner",
		Today: b.today(now), NoticeDays: s.NoticeDays, AdvanceCap: s.AdvanceCap}
	if out.Currency, err = branchCurrency(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Due, err = staffDue(ctx, a.DB, branchID, u.ID, out.Currency); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM staff_money_moves WHERE branch_id=$1 AND user_id=$2 AND kind <> 'receive'
		AND received_at IS NULL AND disputed_at IS NULL AND cancelled_at IS NULL`, branchID, u.ID).Scan(&out.Unconfirmed); err != nil {
		return nil, err
	}
	for _, k := range requestKinds {
		if s.Kinds[k].On {
			out.Kinds = append(out.Kinds, k)
		}
	}
	list, err := a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.branch_id=$1 AND r.user_id=$2
		ORDER BY r.submitted_at DESC, r.id DESC LIMIT 50`, branchID, u.ID)
	if err != nil {
		return nil, err
	}
	rows, err := pgx.CollectRows(list, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) })
	if err != nil {
		return nil, err
	}
	if out.Items, err = a.viewRequests(ctx, a.DB, u, rows, lang, now, false); err != nil {
		return nil, err
	}
	for _, x := range out.Items {
		switch {
		case x.Status == "pending" || x.Status == "peer":
			out.Open++
		case x.Status == "returned":
			out.Todo++
		case x.Purchase != nil && x.Status == "approved" && x.Purchase.Settle == "":
			// bought: the receipts to hand in
			out.Todo++
		}
	}
	list, err = a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.branch_id=$1 AND r.status='peer'
		AND (r.detail->'swap'->>'peer_id')::bigint = $2 ORDER BY r.submitted_at, r.id`, branchID, u.ID)
	if err != nil {
		return nil, err
	}
	if rows, err = pgx.CollectRows(list, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) }); err != nil {
		return nil, err
	}
	if out.Asks, err = a.viewRequests(ctx, a.DB, u, rows, lang, now, false); err != nil {
		return nil, err
	}
	out.Todo += len(out.Asks)
	if out.OnLeave, err = myLeaveNow(ctx, a.DB, b, u.ID, now); err != nil {
		return nil, err
	}
	people, err := storePeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		if p.ID != u.ID && p.Role != "owner" {
			out.Mates = append(out.Mates, p)
		}
	}
	who, err := requestApprovers(ctx, a.DB, branchID, u.ID, false)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		if slices.Contains(who, p.ID) {
			out.Approvers = append(out.Approvers, p.Name)
		}
	}
	return out, nil
}

// ---- the person's moves ----

// lockMine locks a request of the person.
func lockMine(ctx context.Context, tx pgx.Tx, u *User, id int64) (*requestRow, error) {
	r, err := lockRequestRow(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if r.userID != u.ID {
		return nil, ErrNotFound
	}
	return r, nil
}

// ResubmitRequest sends back a request returned for more (§5.2), changed.
func (a *App) ResubmitRequest(ctx context.Context, u *User, id int64, in RequestInput, now time.Time) (*StaffRequest, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if r.status != "returned" {
			return ErrInvalidState("only a request returned for more can be sent again")
		}
		b, err := loadRqBranch(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		s, err := requestSettings(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		in.Kind, in.BranchID = r.kind, r.branchID
		if err := lockRqPerson(ctx, tx, b.merchantID, u.ID); err != nil {
			return err
		}
		sp, det, err := a.requestCheck(ctx, tx, b, u.ID, &in, s, r.id, now)
		if err != nil {
			return err
		}
		// a swap or a shift given to someone goes back to them first: what
		// they agreed to before is not what is sent now (codex review 08d6ec0 M11)
		status := "pending"
		if det.Swap != nil && det.Swap.PeerID != nil {
			status = "peer"
		}
		if sp != nil {
			if _, err := tx.Exec(ctx, `DELETE FROM staff_leaves WHERE request_id=$1`, r.id); err != nil {
				return err
			}
			if err := insertLeave(ctx, tx, b, r.id, u.ID, sp); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status=$6, title=$2, body=$3, detail=$4, submitted_at=$5,
			reminded_at=NULL, updated_at=$5 WHERE id=$1`, r.id, in.Title, in.Body, det, now, status); err != nil {
			return err
		}
		if err := saveRequestMoney(ctx, tx, b, r.id, &in); err != nil {
			return err
		}
		r.status, r.detail = status, det
		if err := addStep(ctx, tx, r.id, &u.ID, "resubmit", ""); err != nil {
			return err
		}
		if status == "peer" {
			return pushRequest(ctx, tx, []int64{*det.Swap.PeerID}, r, "sys.push.rq.peer_ask", u.DisplayName, "", false)
		}
		approvers, err := requestApprovers(ctx, tx, r.branchID, u.ID, r.approver == "owner")
		if err != nil {
			return err
		}
		return pushRequest(ctx, tx, approvers, r, "sys.push.rq.new", u.DisplayName, "", true)
	})
	if err != nil {
		return nil, err
	}
	return a.RequestOf(ctx, u, id, "", now)
}

// WithdrawRequest takes back a request nobody decided yet (§5.2).
func (a *App) WithdrawRequest(ctx context.Context, u *User, id int64, now time.Time) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if r.status != "pending" && r.status != "returned" && r.status != "peer" {
			return ErrInvalidState("a decided request cannot be taken back; ask to call it off")
		}
		was := r.status
		if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='withdrawn', updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_leaves SET status='dropped' WHERE request_id=$1`, r.id); err != nil {
			return err
		}
		if err := addStep(ctx, tx, r.id, &u.ID, "withdraw", ""); err != nil {
			return err
		}
		if was != "pending" {
			return nil
		}
		approvers, err := requestApprovers(ctx, tx, r.branchID, u.ID, r.approver == "owner")
		if err != nil {
			return err
		}
		return pushRequest(ctx, tx, approvers, r, "sys.push.rq.withdrawn", u.DisplayName, "", true)
	})
}

// AskRevoke asks to call off an approved leave not over yet; once it has
// started, from is the first day back (coming back early, §6.6).
func (a *App) AskRevoke(ctx context.Context, u *User, id int64, from, note string, now time.Time) error {
	note, err := cleanText(note, 200, "the note")
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if r.kind != "leave" || r.status != "approved" {
			return ErrInvalidState("only an approved leave can be called off")
		}
		if r.revokeAsked != nil {
			return ErrInvalidState("you asked already")
		}
		if err := needFeature(ctx, tx, r.branchID, "requests"); err != nil {
			return err
		}
		l, err := loadLeaveRow(ctx, tx, r.id)
		if err != nil {
			return err
		}
		if !l.ends.After(now) {
			return ErrInvalidState("this leave is over")
		}
		b, err := loadRqBranch(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		var back any
		if l.starts.Before(now) {
			if from == "" {
				from = b.today(now)
			}
			if _, err := b.day(from); err != nil {
				return err
			}
			// back on its first day is the whole leave called off (review
			// 5b80f72 B16-3)
			if from < l.first || from > l.last || from < b.today(now) {
				return ErrValidation("the first day back is a day of the leave, from today on")
			}
			back = from
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_requests SET revoke_asked_at=$2, revoke_from=$3, revoke_note=$4, reminded_at=NULL,
			updated_at=$2 WHERE id=$1`, r.id, now, back, note); err != nil {
			return err
		}
		if err := addStep(ctx, tx, r.id, &u.ID, "revoke_ask", note); err != nil {
			return err
		}
		approvers, err := requestApprovers(ctx, tx, r.branchID, u.ID, r.approver == "owner")
		if err != nil {
			return err
		}
		return pushRequest(ctx, tx, approvers, r, "sys.push.rq.revoke_ask", u.DisplayName, note, true)
	})
}

// CommentRequest writes a line under a request (§5.2): the person, or
// whoever may see the store's requests; the other side hears of it.
func (a *App) CommentRequest(ctx context.Context, u *User, id int64, note string) error {
	note, err := cleanText(note, rqNoteMax, "the note")
	if err != nil {
		return err
	}
	if note == "" {
		return ErrValidation("write something")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRequestRow(ctx, tx, id)
		if err != nil {
			return err
		}
		mine := r.userID == u.ID
		if !mine && mayBoxRequests(u, r.branchID) != nil {
			return ErrNotFound
		}
		if err := addStep(ctx, tx, r.id, &u.ID, "comment", note); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_requests SET updated_at=now() WHERE id=$1`, r.id); err != nil {
			return err
		}
		if mine {
			approvers, err := requestApprovers(ctx, tx, r.branchID, u.ID, r.approver == "owner")
			if err != nil {
				return err
			}
			return pushRequest(ctx, tx, approvers, r, "sys.push.rq.comment", u.DisplayName, note, true)
		}
		return pushRequest(ctx, tx, []int64{r.userID}, r, "sys.push.rq.comment", u.DisplayName, note, false)
	})
}

// ---- photos ----

// AddRequestFile adds a photo to the person's request: with it, or later
// (a doctor's note within three days, §5.1).
func (a *App) AddRequestFile(ctx context.Context, u *User, id int64, up Upload) (int64, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	r, err := loadRequestRow(ctx, a.DB, id)
	if err != nil {
		return 0, err
	}
	if r.userID != u.ID {
		return 0, ErrNotFound
	}
	f, err := a.place(ctx, "staff_proof", r.branchID, up, jpegOnly)
	if err != nil {
		return 0, err
	}
	var fid int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if r.status != "pending" && r.status != "returned" && r.status != "approved" {
			return ErrInvalidState("this request is closed")
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM staff_request_files WHERE request_id=$1`, r.id).Scan(&n); err != nil {
			return err
		}
		if n >= rqFilesMax {
			return Err(http.StatusConflict, "TOO_MANY_PHOTOS", fmt.Sprintf("at most %d photos", rqFilesMax))
		}
		if err := tx.QueryRow(ctx, `INSERT INTO staff_request_files (request_id, branch_id, user_id, image, object)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, r.id, r.branchID, u.ID, f.Data, f.Object).Scan(&fid); err != nil {
			return err
		}
		if r.status == "approved" {
			return addStep(ctx, tx, r.id, &u.ID, "file", "")
		}
		return nil
	})
	return fid, err
}

// DeleteRequestFile drops a photo of the person's request not decided yet.
func (a *App) DeleteRequestFile(ctx context.Context, u *User, fileID int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM staff_request_files f USING staff_requests r WHERE f.id=$1 AND r.id = f.request_id
		AND f.user_id=$2 AND r.status IN ('pending', 'returned')`, fileID, u.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

var errRqNoPhoto = Err(http.StatusNotFound, "NOT_FOUND", "the photo is not there (it may have been kept its time and deleted)")

// RequestFileOf answers a photo to the person or whoever may see the store's
// requests (§14).
func (a *App) RequestFileOf(ctx context.Context, u *User, fileID int64) (File, error) {
	var branchID, owner int64
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT r.branch_id, r.user_id, f.image, f.object FROM staff_request_files f
		JOIN staff_requests r ON r.id = f.request_id WHERE f.id=$1 AND f.purged_at IS NULL`, fileID).Scan(&branchID, &owner, &data, &object)
	if isNoRows(err) {
		return File{}, errRqNoPhoto
	}
	if err != nil {
		return File{}, err
	}
	if owner != u.ID && mayBoxRequests(u, branchID) != nil {
		return File{}, errRqNoPhoto
	}
	return a.fileOf(ctx, data, object)
}

// ---- deciding (§5.2, §5.3, §6.6) ----

// Decide actions.
var requestActions = []string{"approve", "reject", "return", "forward", "revoke", "revoke_no"}

// DecideRequest approves, refuses, returns for more or hands on to the owner
// a request; on an approved leave, calls it off (revoke) or says no to the
// person's asking to (revoke_no).
func (a *App) DecideRequest(ctx context.Context, u *User, branchID, id int64, action, note string, now time.Time) (*StaffRequest, error) {
	return a.DecideRequestWith(ctx, u, branchID, id, action, note, nil, now)
}

// DecideRequestWith decides a request; approving a leave, shifts says what
// becomes of each shift it takes (the ones not named are given up).
func (a *App) DecideRequestWith(ctx context.Context, u *User, branchID, id int64, action, note string, shifts []ShiftChoice,
	now time.Time) (*StaffRequest, error) {
	return a.DecideRequestFull(ctx, u, branchID, id, DecideInput{Action: action, Note: note, Shifts: shifts}, now)
}

// DecideInput is a decision: approving a leave, what becomes of its
// shifts; approving a claim, the word on each receipt (§7.2: some may be
// refused, with a reason; the ones not named are approved).
type DecideInput struct {
	Action   string        `json:"action"`
	Note     string        `json:"note"`
	Shifts   []ShiftChoice `json:"shifts"`
	Receipts []ReceiptCall `json:"receipts"`
	// IdemKey is the button's Idempotency-Key: the same decision sent again
	// with it answers with the request as it is, and is not made twice.
	IdemKey string `json:"-"`
}

// DecideRequestFull decides a request.
func (a *App) DecideRequestFull(ctx context.Context, u *User, branchID, id int64, in DecideInput, now time.Time) (*StaffRequest, error) {
	action, shifts := in.Action, in.Shifts
	if !slices.Contains(requestActions, action) {
		return nil, ErrValidation("action is approve, reject, return, forward, revoke or revoke_no")
	}
	note, err := cleanText(in.Note, rqNoteMax, "the note")
	if err != nil {
		return nil, err
	}
	if action == "return" && note == "" {
		return nil, ErrValidation("say what is missing")
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("rq_decide:%d", id), in.IdemKey, in, func() error {
			r, err := lockRequestRow(ctx, tx, id)
			if err != nil {
				return err
			}
			if r.branchID != branchID {
				return ErrNotFound
			}
			role, err := roleOf(ctx, tx, r.branchID, r.userID)
			if err != nil {
				return err
			}
			if r.userID == u.ID {
				return Err(http.StatusForbidden, "OWN_REQUEST", "nobody decides their own request")
			}
			if !mayDecide(u, r, role) {
				return errRqDecide
			}
			push := func(key string) error {
				return pushRequest(ctx, tx, []int64{r.userID}, r, key, u.DisplayName, note, false)
			}
			switch action {
			case "approve", "reject", "return", "forward":
				if r.status != "pending" {
					return ErrInvalidState("this request was decided already")
				}
			}
			switch action {
			case "approve":
				if r.kind == "expense" {
					// the receipts' word; above the store's line a manager's
					// approval goes on to the owner
					done, err := a.expenseStep(ctx, tx, r, u, in.Receipts, note, now)
					if err != nil || !done {
						return err
					}
				}
				if r.kind == "purchase" {
					// a budget above the store's line goes on to the owner
					done, err := ownerLineStep(ctx, tx, r, u, r.amount, note, now)
					if err != nil || !done {
						return err
					}
				}
				if err := a.approve(ctx, tx, b, r, u, shifts, now); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "approve", note); err != nil {
					return err
				}
				return push("sys.push.rq.approved")
			case "reject":
				if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='rejected', decided_by=$2, decided_at=$3, updated_at=$3 WHERE id=$1`,
					r.id, u.ID, now); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE staff_leaves SET status='dropped' WHERE request_id=$1`, r.id); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "reject", note); err != nil {
					return err
				}
				return push("sys.push.rq.rejected")
			case "return":
				if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='returned', updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "return", note); err != nil {
					return err
				}
				return push("sys.push.rq.returned")
			case "forward":
				if u.RoleIn(branchID) == "owner" || needsOwner(r, role) {
					return ErrInvalidState("this request is the owner's already")
				}
				if _, err := tx.Exec(ctx, `UPDATE staff_requests SET approver='owner', updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "forward", note); err != nil {
					return err
				}
				owners, err := requestApprovers(ctx, tx, r.branchID, r.userID, true)
				if err != nil {
					return err
				}
				who, err := userName(ctx, tx, r.userID)
				if err != nil {
					return err
				}
				return pushRequest(ctx, tx, owners, r, "sys.push.rq.forward", who, note, true)
			case "revoke":
				if (r.kind == "advance" || r.kind == "purchase" || r.kind == "resign") && r.status == "approved" {
					// a borrowing or a purchase approved and no money moved on it
					// yet, a leaving not carried out yet, is called off
					if err := mayCallOff(ctx, tx, r); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='revoked', updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
						return err
					}
					if err := addStep(ctx, tx, r.id, &u.ID, "revoke", note); err != nil {
						return err
					}
					return push("sys.push.rq.revoked")
				}
				if r.kind != "leave" || r.status != "approved" {
					return ErrInvalidState("only an approved leave can be called off")
				}
				if err := a.revokeLeave(ctx, tx, b, r, u, now); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "revoke", note); err != nil {
					return err
				}
				return push("sys.push.rq.revoked")
			case "revoke_no":
				if r.status != "approved" || r.revokeAsked == nil {
					return ErrInvalidState("nobody asked to call this off")
				}
				if _, err := tx.Exec(ctx, `UPDATE staff_requests SET revoke_asked_at=NULL, revoke_from=NULL, revoke_note='', updated_at=$2
				WHERE id=$1`, r.id, now); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "revoke_no", note); err != nil {
					return err
				}
				return push("sys.push.rq.revoke_no")
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return a.RequestOf(ctx, u, id, "", now)
}

// revokeLeave calls off an approved leave (§6.6): one not started is called
// off whole and its days go back; one started ends the day before the
// person comes back (what they asked, else today), and the days not taken
// go back.
func (a *App) revokeLeave(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, by *User, now time.Time) error {
	l, err := loadLeaveRow(ctx, tx, r.id)
	if err != nil {
		return err
	}
	if !l.ends.After(now) {
		return ErrInvalidState("this leave is over")
	}
	back := r.revokeFrom
	if l.starts.Before(now) && back == "" {
		back = b.today(now)
	}
	if !l.starts.Before(now) || back == "" || back <= l.first || l.unit != "day" {
		// all of it
		if _, err := tx.Exec(ctx, `UPDATE staff_leaves SET status='revoked' WHERE id=$1`, l.id); err != nil {
			return err
		}
		if err := releaseLeaveShifts(ctx, tx, r); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_requests SET status='revoked', revoke_asked_at=NULL, updated_at=$2 WHERE id=$1`,
			r.id, now); err != nil {
			return err
		}
		r.status = "revoked"
		return leaveBack(ctx, tx, r, l.typeID, l.amount, by)
	}
	if back > l.last {
		return ErrValidation("the first day back is after the leave")
	}
	t, err := scanLeaveType(tx.QueryRow(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE id=$1`, l.typeID))
	if err != nil {
		return err
	}
	s, err := requestSettings(ctx, tx, r.branchID)
	if err != nil {
		return err
	}
	last := mustDay(b, back).AddDate(0, 0, -1).Format("2006-01-02")
	sp, err := spanLeave(ctx, tx, b, r.userID, t, LeaveAsk{TypeID: t.ID, Unit: "day", From: l.first, To: last}, s.DayHours)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_leaves SET orig_ends_at=COALESCE(orig_ends_at, ends_at), ends_at=$2, last_day=$3,
		amount=$4, back_on=$5 WHERE id=$1`, l.id, sp.ends, sp.last, sp.amount, back); err != nil {
		return err
	}
	// the shifts kept under the leave from the day back are the person's
	// again (review 5b80f72 B16-31)
	if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET leave_request_id=NULL WHERE leave_request_id=$1 AND user_id=$2 AND starts_at >= $3`,
		r.id, r.userID, sp.ends); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_requests SET revoke_asked_at=NULL, revoke_from=NULL, updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
		return err
	}
	return leaveBack(ctx, tx, r, l.typeID, round2(l.amount-sp.amount), by)
}

func leaveBack(ctx context.Context, tx pgx.Tx, r *requestRow, typeID int64, amount float64, by *User) error {
	if amount <= 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO leave_ledger (merchant_id, user_id, type_id, kind, amount, request_id, by_user)
		VALUES ($1,$2,$3,'return',$4,$5,$6)`, r.merchantID, r.userID, typeID, amount, r.id, by.ID)
	return err
}

// ---- the worker (§17.3 request_remind) ----

// RemindRequests reminds, once, of requests nobody decided in a day (the
// approvers and the owners, §5.3), and deletes the photos of leave kept
// their time (§14).
func (a *App) RemindRequests(ctx context.Context) (int, error) {
	return a.remindRequestsAt(ctx, time.Now())
}

func (a *App) remindRequestsAt(ctx context.Context, now time.Time) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r
		WHERE r.reminded_at IS NULL AND ((r.status='pending' AND r.submitted_at < $1)
			OR (r.status='approved' AND r.revoke_asked_at < $1)) AND feature_on(r.branch_id, 'requests') ORDER BY r.id LIMIT 500`, now.Add(-rqRemindAge))
	if err != nil {
		return 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) })
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range list {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE staff_requests SET reminded_at=$2 WHERE id=$1 AND reminded_at IS NULL`, r.id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			who, err := requestApprovers(ctx, tx, r.branchID, r.userID, r.approver == "owner")
			if err != nil {
				return err
			}
			name, err := userName(ctx, tx, r.userID)
			if err != nil {
				return err
			}
			n++
			return pushRequest(ctx, tx, who, r, "sys.push.rq.remind", name, "", true)
		})
		if err != nil {
			return n, err
		}
	}
	// money: paid out and not said got, borrowings to pay back, money owed
	// to the person not paid (§7.4)
	m, err := a.remindMoney(ctx, now)
	n += m
	if err != nil {
		return n, err
	}
	// final warnings: their days to explain end, then the review (§8.3)
	m, err = a.remindActions(ctx, now)
	n += m
	if err != nil {
		return n, err
	}
	// the photos of a leave, kept the store's days once it was decided, or
	// since it was taken back or sent back and left so: those have no
	// decision's time, and their photos were kept for ever (review 5b80f72
	// B16-20)
	tag, err := a.DB.Exec(ctx, `UPDATE staff_request_files f SET image=NULL, object=NULL, purged_at=$1::timestamptz
		FROM staff_requests r WHERE r.id = f.request_id AND f.purged_at IS NULL AND r.kind='leave' AND r.status <> 'pending'
			AND COALESCE(r.decided_at, r.updated_at) < $1::timestamptz - make_interval(days =>
				COALESCE((SELECT s.proof_days FROM request_settings s WHERE s.branch_id = r.branch_id), 90))`, now)
	if err != nil {
		return n, err
	}
	return n + int(tag.RowsAffected()), nil
}
