package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Warnings and praise (docs/STAFF_REQUEST_DESIGN.md §8.2, §8.4): what the
// store gives a person, numbered per store and kind. A reminder or a written
// warning counts once sent; a final warning first gives the person days to
// explain (§8.3), then whoever gave it or the owner reviews it. Signing is
// not agreeing; a person who will not sign is recorded before a witness. A
// warning counts its months, then stays on file without counting toward the
// next level. Fines and bonuses, which move money, are in discipline_money.go.

var warnLevels = []string{"note", "written", "final"}

var actionPrefix = map[string]string{"warning": "JG", "fine": "FK", "reward": "JL"}

func actionNo(kind string, no int) string { return fmt.Sprintf("%s-%04d", actionPrefix[kind], no) }

const (
	actFactsMax   = 2000
	actExpectMax  = 1000
	actExplainMax = 1000
	actNoteMax    = 500
	actFilesMax   = 6
	actMarksMax   = 31
	actMarkDays   = 31 // the clockings offered for a warning about attendance
	actListMax    = 300
)

var (
	errActNoLevel = ErrValidation("a warning is a reminder (note), a written or a final warning; a fine is a fine; a reward is praise or a bonus")
	errActClosed  = ErrInvalidState("this has been revoked")
)

// ActionMark is a clocking carried into a warning from attendance.
type ActionMark struct {
	Day    string `json:"day"`
	Start  int    `json:"start"` // the shift's start, minutes after midnight
	Late   int    `json:"late"`
	Early  int    `json:"early"`
	Absent bool   `json:"absent"`
}

// ActionRule is the rule a warning stands on, as it was when it was sent.
type ActionRule struct {
	ID      int64  `json:"id"`
	No      int    `json:"no"`
	Cat     string `json:"cat"`
	Body    string `json:"body"`
	Version int    `json:"version"`
	// ReadAt: when the person read this wording; ReadOld: they read an
	// earlier one only
	ReadAt  *time.Time `json:"read_at"`
	ReadOld bool       `json:"read_old,omitempty"`
}

// StaffAction is a warning or praise as the back office or the person reads it.
type StaffAction struct {
	ID        int64  `json:"id"`
	No        string `json:"no"`
	Kind      string `json:"kind"`
	Level     string `json:"level"`
	FromLevel string `json:"from_level,omitempty"`
	Status    string `json:"status"`
	// State: draft, explaining, review (explained, or the days are over),
	// effective, expired, revoked
	State        string       `json:"state"`
	UserID       int64        `json:"user_id"`
	UserName     string       `json:"user_name"`
	UserRole     string       `json:"user_role"`
	HiredOn      *string      `json:"hired_on"`
	Rule         *ActionRule  `json:"rule"`
	Facts        string       `json:"facts"`
	Marks        []ActionMark `json:"marks"`
	Expect       string       `json:"expect"`
	Months       *int         `json:"months"`
	ExpiresOn    *string      `json:"expires_on"`
	SentAt       *time.Time   `json:"sent_at"`
	EffectiveAt  *time.Time   `json:"effective_at"`
	ExplainUntil *time.Time   `json:"explain_until"`
	Explain      string       `json:"explain"`
	ExplainedAt  *time.Time   `json:"explained_at"`
	Review       string       `json:"review"`
	ReviewNote   string       `json:"review_note"`
	ReviewedBy   string       `json:"reviewed_by"`
	ReviewedAt   *time.Time   `json:"reviewed_at"`
	AckAt        *time.Time   `json:"ack_at"`
	RefusedAt    *time.Time   `json:"refused_at"`
	Witness      string       `json:"witness"`
	SeenAt       *time.Time   `json:"seen_at"`
	IssuedByID   int64        `json:"issued_by_id"`
	IssuedBy     string       `json:"issued_by"`
	IssuedRole   string       `json:"issued_role"`
	RevokedBy    string       `json:"revoked_by"`
	RevokedAt    *time.Time   `json:"revoked_at"`
	RevokeNote   string       `json:"revoke_note"`
	Files        []int64      `json:"files"`
	CreatedAt    time.Time    `json:"created_at"`
	// money, of a fine or bonus (§8.3, §8.4): how much and how it moves —
	// cash, with the pay, or (a fine) recorded only; FromAmount: before the
	// review lessened it; Moved: handed in (a fine) or paid (a bonus) against
	// it and not undone
	Amount      int64      `json:"amount"`
	Currency    string     `json:"currency"`
	How         string     `json:"how"`
	FromAmount  *int64     `json:"from_amount"`
	ConfirmedBy string     `json:"confirmed_by"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	Moved       int64      `json:"moved"`
	// GiveBack: a fine revoked after cash was handed in — what the store
	// may give back now (no more than it owes the person)
	GiveBack int64 `json:"give_back,omitempty"`
	// Hint: the suggestion it was written from (§8.2, §8.4); Public: the
	// person agreed to show it on the honour board
	Hint    string `json:"hint,omitempty"`
	Public  bool   `json:"public"`
	Store   string `json:"store"`
	Country string `json:"country"`
	// Mine: the reader is the person
	Mine bool `json:"mine"`
	// what the reader may do: the back office
	CanEdit   bool `json:"can_edit"`
	CanReview bool `json:"can_review"`
	CanRevoke bool `json:"can_revoke"`
	CanRefuse bool `json:"can_refuse"`
	CanFile   bool `json:"can_file"`
	// a manager's fine or bonus, for the owner; money to take in or pay out
	CanConfirm bool `json:"can_confirm"`
	CanCollect bool `json:"can_collect"`
	CanPay     bool `json:"can_pay"`
	// the person
	CanAck     bool `json:"can_ack"`
	CanExplain bool `json:"can_explain"`
	// CanPublic: praise or a bonus in effect, in a store with the honour
	// board on — the person may put it there or take it off
	CanPublic bool `json:"can_public"`
}

type actRow struct {
	StaffAction
	merchantID, branchID int64
	no                   int
	ruleID, witnessID    *int64
	tr                   map[string]string
	reminded             []string
	journalID, reverseID *int64
	loc                  *time.Location
}

const actionSelect = `SELECT x.id, x.merchant_id, x.branch_id, x.kind, x.no, x.level, x.from_level, x.status, x.user_id, x.rule_id, x.rule,
		x.facts, x.marks, x.expect, x.months, x.expires_on::text, x.sent_at, x.effective_at, x.explain_until, x.explain, x.explained_at,
		x.review, x.review_note, x.reviewed_at, x.ack_at, x.refused_at, x.witness_id, x.seen_at, x.issued_by, x.revoked_at, x.revoke_note,
		x.tr, x.reminded, x.created_at, x.amount, x.currency, x.how, x.from_amount, x.confirmed_at, COALESCE(cf.display_name, ''),
		x.journal_id, x.reverse_journal, x.hint, x.public,
		COALESCE((SELECT sum(m.amount) FROM staff_money_moves m WHERE m.action_id = x.id AND m.cancelled_at IS NULL), 0)::bigint,
		u.display_name, COALESCE(ur.role, ''), ur.hired_on::text, iu.display_name, COALESCE(ir.role, ''), COALESCE(rv.display_name, ''),
		COALESCE(rk.display_name, ''), COALESCE(w.display_name, x.witness_name), b.name, b.country_code, b.timezone,
		ARRAY(SELECT f.id FROM staff_action_files f WHERE f.action_id = x.id ORDER BY f.id)
	FROM staff_actions x JOIN users u ON u.id = x.user_id
		LEFT JOIN user_branch_roles ur ON ur.user_id = x.user_id AND ur.branch_id = x.branch_id
		JOIN users iu ON iu.id = x.issued_by LEFT JOIN user_branch_roles ir ON ir.user_id = x.issued_by AND ir.branch_id = x.branch_id
		LEFT JOIN users rv ON rv.id = x.reviewed_by LEFT JOIN users rk ON rk.id = x.revoked_by LEFT JOIN users w ON w.id = x.witness_id
		LEFT JOIN users cf ON cf.id = x.confirmed_by JOIN branches b ON b.id = x.branch_id`

func scanAction(row pgx.Row) (*actRow, error) {
	x := &actRow{}
	var rule []byte
	var tz string
	err := row.Scan(&x.ID, &x.merchantID, &x.branchID, &x.Kind, &x.no, &x.Level, &x.FromLevel, &x.Status, &x.UserID, &x.ruleID, &rule,
		&x.Facts, &x.Marks, &x.Expect, &x.Months, &x.ExpiresOn, &x.SentAt, &x.EffectiveAt, &x.ExplainUntil, &x.Explain, &x.ExplainedAt,
		&x.Review, &x.ReviewNote, &x.ReviewedAt, &x.AckAt, &x.RefusedAt, &x.witnessID, &x.SeenAt, &x.IssuedByID, &x.RevokedAt, &x.RevokeNote,
		&x.tr, &x.reminded, &x.CreatedAt, &x.Amount, &x.Currency, &x.How, &x.FromAmount, &x.ConfirmedAt, &x.ConfirmedBy,
		&x.journalID, &x.reverseID, &x.Hint, &x.Public, &x.Moved,
		&x.UserName, &x.UserRole, &x.HiredOn, &x.IssuedBy, &x.IssuedRole, &x.ReviewedBy,
		&x.RevokedBy, &x.Witness, &x.Store, &x.Country, &tz, &x.Files)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "no such warning or praise")
	}
	if err != nil {
		return nil, err
	}
	x.No = actionNo(x.Kind, x.no)
	if len(rule) > 0 {
		x.Rule = &ActionRule{}
		if err := json.Unmarshal(rule, x.Rule); err != nil {
			return nil, err
		}
	}
	if x.Marks == nil {
		x.Marks = []ActionMark{}
	}
	if x.tr == nil {
		x.tr = map[string]string{}
	}
	if x.loc, err = time.LoadLocation(tz); err != nil {
		x.loc = time.UTC
	}
	return x, nil
}

// hiddenFromThePerson says the person it is about does not see it yet: a
// draft, or a bonus the owner has not confirmed. Signing for it, its photos
// and its words in another language go by the same as reading it (review
// 5b80f72 B16-19: an unconfirmed bonus could be marked seen, its photos and
// its reason read, by its number).
func hiddenFromThePerson(status, level string) bool {
	return status == "draft" || status == "pending_owner" && level == "bonus"
}

func loadAction(ctx context.Context, q Querier, id int64) (*actRow, error) {
	return scanAction(q.QueryRow(ctx, actionSelect+` WHERE x.id=$1`, id))
}

func lockAction(ctx context.Context, tx pgx.Tx, id int64) (*actRow, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM staff_actions WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	return loadAction(ctx, tx, id)
}

// state reads the status at now: a final warning or a fine past its days
// waits for review; a warning past its months has expired; a manager's fine
// or bonus waits for the owner to confirm.
func (x *actRow) state(now time.Time) string {
	switch x.Status {
	case "pending_owner":
		return "confirm"
	case "explaining":
		if x.ExplainUntil != nil && !now.Before(*x.ExplainUntil) {
			return "review"
		}
	case "effective":
		if x.ExpiresOn != nil && now.In(x.loc).Format(dayFmt) > *x.ExpiresOn {
			return "expired"
		}
	}
	return x.Status
}

// view fills what the reader may do; office: read in the back office.
func (x *actRow) view(u *User, now time.Time, office bool) *StaffAction {
	v := x.StaffAction
	v.State = x.state(now)
	v.Mine = u.ID == x.UserID
	open := v.State != "draft" && v.State != "revoked"
	if office && !v.Mine {
		owner := u.RoleIn(x.branchID) == "owner"
		issuer := u.ID == x.IssuedByID
		v.CanEdit = v.State == "draft" && (issuer || owner)
		v.CanReview = v.State == "review" && (issuer || owner)
		// money in effect is taken back by whoever decides the staff's money
		v.CanRevoke = open && (issuer || owner) && (x.journalID == nil || decidesMoney(u, x.branchID))
		v.CanRefuse = x.Kind != "reward" && open && x.AckAt == nil && x.RefusedAt == nil
		v.CanFile = v.State != "revoked" && (issuer || owner)
		v.CanConfirm = x.Status == "pending_owner" && decidesMoney(u, x.branchID)
		inEffect := x.Status == "effective" && x.How == "cash" && x.Amount > x.Moved && mayPay(u, x.branchID) == nil
		v.CanCollect = inEffect && x.Level == "fine"
		v.CanPay = inEffect && x.Level == "bonus"
	}
	if v.Mine && !office {
		switch x.Kind {
		case "warning", "fine":
			v.CanAck = open && x.AckAt == nil
			// a fine is explained before it is reviewed
			v.CanExplain = open && x.ReviewedAt == nil && v.State != "expired" &&
				(x.Kind == "warning" || x.Status == "explaining" || x.Status == "review")
		case "reward":
			v.CanAck = open && x.SeenAt == nil
		}
	}
	return &v
}

// ---- what the back office writes ----

// ActionInput is a warning or praise as written.
type ActionInput struct {
	Kind   string       `json:"kind"`
	Level  string       `json:"level"`
	UserID int64        `json:"user_id"`
	RuleID *int64       `json:"rule_id"`
	Facts  string       `json:"facts"`
	Marks  []ActionMark `json:"marks"`
	Expect string       `json:"expect"`
	Months *int         `json:"months"`
	// a fine's or bonus's money (§8.3, §8.4)
	Amount int64  `json:"amount"`
	How    string `json:"how"`
	// Hint: written from a suggestion (its key, from StaffActionHints); kept
	// with it, so the suggestion goes away
	Hint string `json:"hint"`
	// Send: send it now, not keep a draft
	Send bool `json:"send"`
}

// checkActionInput reads what was written; send: it goes now, so the facts
// are a must.
func checkActionInput(ctx context.Context, q Querier, b *rqBranch, u *User, in *ActionInput, send bool) (*ruleRow, error) {
	switch in.Kind {
	case "warning":
		if !slices.Contains(warnLevels, in.Level) {
			return nil, errActNoLevel
		}
	case "fine":
		if in.Level != "fine" {
			return nil, errActNoLevel
		}
	case "reward":
		if in.Level != "praise" && in.Level != "bonus" {
			return nil, errActNoLevel
		}
	default:
		return nil, ErrValidation("a warning, a fine or a reward")
	}
	if in.UserID == u.ID {
		return nil, Err(http.StatusForbidden, "SELF", "not to yourself")
	}
	role, err := roleOf(ctx, q, b.id, in.UserID)
	if err != nil {
		return nil, err
	}
	var active bool
	if role != "" {
		if err := q.QueryRow(ctx, `SELECT active AND deleted_at IS NULL FROM users WHERE id=$1`, in.UserID).Scan(&active); err != nil {
			return nil, err
		}
	}
	if role == "" || !active {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "the person does not work in this store")
	}
	if role == "owner" {
		return nil, Err(http.StatusForbidden, "OWNER", "the owner is not given warnings or praise")
	}
	// only the owner warns or fines a manager, as only the owner decides a
	// manager's requests (§5.3)
	if in.Kind != "reward" && role == "manager" && u.RoleIn(b.id) != "owner" {
		return nil, Err(http.StatusForbidden, "OWNER_ONLY", "only the owner warns a manager")
	}
	if err := checkMoney(ctx, q, b, in, send); err != nil {
		return nil, err
	}
	if err := checkHintKey(in); err != nil {
		return nil, err
	}
	if in.Facts, err = cleanText(in.Facts, actFactsMax, "what happened"); err != nil {
		return nil, err
	}
	if in.Expect, err = cleanText(in.Expect, actExpectMax, "what is expected"); err != nil {
		return nil, err
	}
	if send && in.Facts == "" {
		return nil, ErrValidation(map[string]string{"warning": "write what happened", "fine": "write what happened",
			"reward": "write what it is for"}[in.Kind])
	}
	if len(in.Marks) > actMarksMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d clockings", actMarksMax))
	}
	if in.Marks == nil {
		in.Marks = []ActionMark{}
	}
	for _, m := range in.Marks {
		if _, err := time.Parse(dayFmt, m.Day); err != nil || m.Start < 0 || m.Start >= 48*60 || m.Late < 0 || m.Early < 0 ||
			m.Late > 24*60 || m.Early > 24*60 {
			return nil, ErrValidation("a clocking is a day, a start and minutes late or early")
		}
	}
	if in.Kind != "warning" {
		in.Months, in.Marks = nil, []ActionMark{}
	} else if in.Months != nil && (*in.Months < 1 || *in.Months > 36) {
		return nil, ErrValidation("a warning counts 1 to 36 months")
	}
	if in.RuleID == nil {
		if in.Kind != "reward" {
			return nil, ErrValidation("a warning or fine stands on one of the store's rules")
		}
		return nil, nil
	}
	r, err := scanRule(q.QueryRow(ctx, `SELECT `+ruleCols+` FROM store_rules r WHERE r.id=$1 AND r.merchant_id=$2`, *in.RuleID, b.merchantID))
	if err != nil {
		return nil, err
	}
	if !r.Active || !ruleHere(r, b.id) {
		return nil, ErrValidation("the rule is stopped, or not for this store")
	}
	return r, nil
}

// ruleSnapshot is the rule as the person had it: the wording now, and
// whether they read it (§8.1).
func ruleSnapshot(ctx context.Context, q Querier, r *ruleRow, userID int64) (*ActionRule, error) {
	s := &ActionRule{ID: r.ID, No: r.No, Cat: r.Cat, Body: r.Body, Version: r.Version}
	var at time.Time
	var ver int
	err := q.QueryRow(ctx, `SELECT read_at, version FROM store_rule_reads WHERE rule_id=$1 AND user_id=$2`, r.ID, userID).Scan(&at, &ver)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if err == nil {
		if ver == r.Version {
			s.ReadAt = &at
		} else {
			s.ReadOld = true
		}
	}
	return s, nil
}

// NewStaffAction writes a warning or praise, kept as a draft or sent.
func (a *App) NewStaffAction(ctx context.Context, u *User, branchID int64, in ActionInput, now time.Time) (*StaffAction, error) {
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
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := checkActionInput(ctx, tx, b, u, &in, in.Send)
		if err != nil {
			return err
		}
		if in.Kind == "warning" && in.Months == nil {
			m := s.months(in.Level)
			in.Months = &m
		}
		// the numbers of a store's warnings and praise count on, one at a time
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(2051, $1::int)`, b.id%2147483647); err != nil {
			return err
		}
		var no int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(no), 0) + 1 FROM staff_actions WHERE branch_id=$1 AND kind=$2`, b.id, in.Kind).
			Scan(&no); err != nil {
			return err
		}
		var ruleID *int64
		if r != nil {
			ruleID = &r.ID
		}
		cur := ""
		if moneyLevel(in.Level) {
			if cur, err = branchCurrency(ctx, tx, b.id); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO staff_actions (merchant_id, branch_id, kind, no, level, user_id, rule_id, facts, marks, expect,
				months, issued_by, amount, currency, how, hint) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
			b.merchantID, b.id, in.Kind, no, in.Level, in.UserID, ruleID, in.Facts, in.Marks, in.Expect, in.Months, u.ID,
			in.Amount, cur, in.How, in.Hint).Scan(&id); err != nil {
			return err
		}
		if !in.Send {
			return nil
		}
		x, err := lockAction(ctx, tx, id)
		if err != nil {
			return err
		}
		return a.sendAction(ctx, tx, b, s, x, r, u, now)
	})
	if err != nil {
		return nil, err
	}
	return a.StaffActionOf(ctx, u, branchID, id, now)
}

// SaveStaffAction changes a draft; send: and sends it.
func (a *App) SaveStaffAction(ctx context.Context, u *User, branchID, id int64, in ActionInput, now time.Time) (*StaffAction, error) {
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
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := lockAction(ctx, tx, id)
		if err != nil || x.branchID != branchID {
			return orNotFound(err)
		}
		if !x.view(u, now, true).CanEdit {
			return ErrInvalidState("only a draft is changed, by who wrote it or the owner")
		}
		// the kind stays: its number is the kind's; the suggestion it came
		// from, while it is for the same person
		in.Kind, in.Hint = x.Kind, x.Hint
		if in.UserID != x.UserID {
			in.Hint = ""
		}
		r, err := checkActionInput(ctx, tx, b, u, &in, in.Send)
		if err != nil {
			return err
		}
		if in.Kind == "warning" && in.Months == nil {
			m := s.months(in.Level)
			in.Months = &m
		}
		var ruleID *int64
		if r != nil {
			ruleID = &r.ID
		}
		cur := ""
		if moneyLevel(in.Level) {
			if cur, err = branchCurrency(ctx, tx, b.id); err != nil {
				return err
			}
		}
		// the translations of the words before go with them (review 5b80f72
		// B16-5)
		if _, err := tx.Exec(ctx, `UPDATE staff_actions SET level=$2, user_id=$3, rule_id=$4, facts=$5, marks=$6, expect=$7, months=$8,
				amount=$9, currency=$10, how=$11, hint=$12,
				tr = tr - ARRAY(SELECT k FROM jsonb_object_keys(tr) k WHERE k LIKE 'facts:%' OR k LIKE 'expect:%'),
				updated_at=now() WHERE id=$1`, id, in.Level, in.UserID, ruleID, in.Facts, in.Marks,
			in.Expect, in.Months, in.Amount, cur, in.How, in.Hint); err != nil {
			return err
		}
		if !in.Send {
			return nil
		}
		if x, err = loadAction(ctx, tx, id); err != nil {
			return err
		}
		return a.sendAction(ctx, tx, b, s, x, r, u, now)
	})
	if err != nil {
		return nil, err
	}
	return a.StaffActionOf(ctx, u, branchID, id, now)
}

func orNotFound(err error) error {
	if err == nil {
		return Err(http.StatusNotFound, "NOT_FOUND", "no such warning or praise")
	}
	return err
}

// sendAction gives the person what was written: a reminder, a written
// warning and praise count now; a final warning and a fine give days to
// explain; a bonus takes effect, or waits for the owner (§8.4).
func (a *App) sendAction(ctx context.Context, tx pgx.Tx, b *rqBranch, s *DisciplineSettings, x *actRow, r *ruleRow, by *User,
	now time.Time) error {
	var snap any
	if r != nil {
		rs, err := ruleSnapshot(ctx, tx, r, x.UserID)
		if err != nil {
			return err
		}
		snap = rs
	}
	title := "sys.push.jg.praise"
	args := []string{"no", x.No, "store", b.name}
	switch {
	case x.Level == "final" || x.Level == "fine":
		days := s.explainDays()
		if _, err := tx.Exec(ctx, `UPDATE staff_actions SET status='explaining', rule=$2, sent_at=$3, explain_until=$4, updated_at=now()
			WHERE id=$1`, x.ID, snap, now, now.Add(time.Duration(days)*24*time.Hour)); err != nil {
			return err
		}
		title = "sys.push.jg." + x.Level
		args = append(args, "days", fmt.Sprint(days))
		if x.Level == "fine" {
			args = append(args, "amount", fmtMoney(x.Amount, x.Currency))
		}
	case x.Level == "bonus":
		// it takes effect now, or once the owner confirms it; the person is
		// told then
		if _, err := tx.Exec(ctx, `UPDATE staff_actions SET rule=$2, sent_at=$3, updated_at=now() WHERE id=$1`, x.ID, snap, now); err != nil {
			return err
		}
		return settleMoney(ctx, tx, x, by, now)
	default:
		var expires *string
		if x.Kind == "warning" {
			e := expiresOn(now, b.loc, *x.Months)
			expires = &e
			title = "sys.push.jg." + x.Level
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_actions SET status='effective', rule=$2, sent_at=$3, effective_at=$3, expires_on=$4::date,
				updated_at=now() WHERE id=$1`, x.ID, snap, now, expires); err != nil {
			return err
		}
	}
	return pushAction(ctx, tx, x.UserID, x, title, args, false)
}

// expiresOn: the last day a warning counts, so many months from the day.
func expiresOn(now time.Time, loc *time.Location, months int) string {
	d := now.In(loc)
	return addMonths(time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc), months).Format(dayFmt)
}

// addMonths is the same day so many months on, or the last day of that month
// when it is shorter: 31 August + 6 months is 28 February, not 3 March
// (review 5b80f72 B16-23).
func addMonths(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d, last)-1)
}

// pushAction tells someone about a warning or praise; office: the link opens
// the back office.
func pushAction(ctx context.Context, tx pgx.Tx, userID int64, x *actRow, titleKey string, args []string, office bool) error {
	url := fmt.Sprintf("/work?tab=me&action=%d", x.ID)
	if office {
		url = fmt.Sprintf("/merchant/requests?tab=discipline&action=%d", x.ID)
	}
	msg := PushMessage{TitleKey: titleKey, Body: x.No, Tag: fmt.Sprintf("action-%d", x.ID), URL: url, Args: args}
	return enqueue(ctx, tx, "push", pushJob{UserID: userID, Message: msg})
}

// DropStaffAction throws a draft away.
func (a *App) DropStaffAction(ctx context.Context, u *User, branchID, id int64, now time.Time) error {
	if err := mayDiscipline(u, branchID); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := lockAction(ctx, tx, id)
		if err != nil || x.branchID != branchID {
			return orNotFound(err)
		}
		if !x.view(u, now, true).CanEdit {
			return ErrInvalidState("only a draft is thrown away")
		}
		_, err = tx.Exec(ctx, `DELETE FROM staff_actions WHERE id=$1`, id)
		return err
	})
}

// RefusedStaffAction records a warning given in person that the person
// would not sign for, before a witness: a colleague, or a name (§8.2).
func (a *App) RefusedStaffAction(ctx context.Context, u *User, branchID, id int64, witnessID *int64, witnessName string, now time.Time) (*StaffAction, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	name, err := cleanText(witnessName, 40, "the witness's name")
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := lockAction(ctx, tx, id)
		if err != nil || x.branchID != branchID {
			return orNotFound(err)
		}
		if !x.view(u, now, true).CanRefuse {
			return ErrInvalidState("only a warning sent and not signed for")
		}
		if witnessID != nil {
			if *witnessID == x.UserID || *witnessID == u.ID {
				return ErrValidation("the witness is someone else")
			}
			role, err := roleOf(ctx, tx, branchID, *witnessID)
			if err != nil {
				return err
			}
			if role == "" {
				return ErrValidation("the witness works in this store")
			}
			name = ""
		} else if name == "" {
			return ErrValidation("who saw it?")
		}
		_, err = tx.Exec(ctx, `UPDATE staff_actions SET refused_at=$2, witness_id=$3, witness_name=$4, updated_at=now() WHERE id=$1`,
			id, now, witnessID, name)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.StaffActionOf(ctx, u, branchID, id, now)
}

var reviewResults = []string{"keep", "lessen", "drop"}

// ReviewStaffAction decides a final warning or a fine once the person
// explained or the days are over: keep it, lessen it (a final warning to a
// written one, a fine to amount, less than it was), or drop it (§8.3). A
// fine kept or lessened takes effect, or waits for the owner (§8.3: a
// manager's fines are confirmed).
func (a *App) ReviewStaffAction(ctx context.Context, u *User, branchID, id int64, result, note string, amount int64,
	now time.Time) (*StaffAction, error) {
	return a.ReviewStaffActionKeyed(ctx, u, branchID, id, result, note, amount, "", now)
}

// ReviewStaffActionKeyed is ReviewStaffAction for a button: sent again with
// the same Idempotency-Key it answers with the letter as it is, reviewed.
func (a *App) ReviewStaffActionKeyed(ctx context.Context, u *User, branchID, id int64, result, note string, amount int64,
	idemKey string, now time.Time) (*StaffAction, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	if !slices.Contains(reviewResults, result) {
		return nil, ErrValidation("keep, lessen or drop")
	}
	note, err := cleanText(note, actNoteMax, "the reason")
	if err != nil {
		return nil, err
	}
	if note == "" && result != "keep" {
		return nil, ErrValidation("say why")
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	s, err := disciplineSettings(ctx, a.DB, b)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("action_review:%d", id), idemKey, map[string]any{"result": result, "note": note, "amount": amount}, func() error {
			x, err := lockAction(ctx, tx, id)
			if err != nil || x.branchID != branchID {
				return orNotFound(err)
			}
			if !x.view(u, now, true).CanReview {
				return ErrInvalidState("it is not waiting for review, or not yours to review")
			}
			switch {
			case result == "drop":
				_, err = tx.Exec(ctx, `UPDATE staff_actions SET status='revoked', review='drop', review_note=$2, reviewed_by=$3, reviewed_at=$4,
				revoked_by=$3, revoked_at=$4, updated_at=now() WHERE id=$1`, id, note, u.ID, now)
			case x.Level == "fine":
				from := (*int64)(nil)
				if result == "lessen" {
					if amount <= 0 || amount >= x.Amount {
						return ErrValidation("a fine lessened is less than it was, and more than nothing")
					}
					was := x.Amount
					from, x.Amount = &was, amount
				}
				if _, err := tx.Exec(ctx, `UPDATE staff_actions SET amount=$2, from_amount=$3, review=$4, review_note=$5, reviewed_by=$6,
					reviewed_at=$7, updated_at=now() WHERE id=$1`, id, x.Amount, from, result, note, u.ID, now); err != nil {
					return err
				}
				if err := pushAction(ctx, tx, x.UserID, x, "sys.push.jg.reviewed_"+result, []string{"no", x.No}, false); err != nil {
					return err
				}
				return settleMoney(ctx, tx, x, u, now)
			default:
				level, from, months := x.Level, "", s.months(x.Level)
				if x.Months != nil {
					months = *x.Months
				}
				if result == "lessen" {
					level, from, months = "written", x.Level, s.months("written")
				}
				_, err = tx.Exec(ctx, `UPDATE staff_actions SET status='effective', level=$2, from_level=$3, months=$4, review=$5, review_note=$6,
					reviewed_by=$7, reviewed_at=$8, effective_at=$8, expires_on=$9::date, updated_at=now() WHERE id=$1`,
					id, level, from, months, result, note, u.ID, now, expiresOn(now, b.loc, months))
			}
			if err != nil {
				return err
			}
			return pushAction(ctx, tx, x.UserID, x, "sys.push.jg.reviewed_"+result, []string{"no", x.No}, false)
		})
	})
	if err != nil {
		return nil, err
	}
	return a.StaffActionOf(ctx, u, branchID, id, now)
}

// RevokeStaffAction takes back a warning or praise given wrongly: it stays
// on file, marked revoked, and does not count.
func (a *App) RevokeStaffAction(ctx context.Context, u *User, branchID, id int64, note string, now time.Time) (*StaffAction, error) {
	return a.RevokeStaffActionKeyed(ctx, u, branchID, id, note, "", now)
}

// RevokeStaffActionKeyed is RevokeStaffAction for a button: sent again with
// the same Idempotency-Key it answers with the letter as it is, revoked.
func (a *App) RevokeStaffActionKeyed(ctx context.Context, u *User, branchID, id int64, note, idemKey string, now time.Time) (*StaffAction, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	note, err := cleanText(note, actNoteMax, "the reason")
	if err != nil {
		return nil, err
	}
	if note == "" {
		return nil, ErrValidation("say why")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("action_revoke:%d", id), idemKey, map[string]any{"note": note}, func() error {
			x, err := lockAction(ctx, tx, id)
			if err != nil || x.branchID != branchID {
				return orNotFound(err)
			}
			if !x.view(u, now, true).CanRevoke {
				return ErrInvalidState("only what was sent, by who gave it or the owner")
			}
			// a fine or bonus in effect: its journal booked back (§8.3)
			rev, err := reverseMoney(ctx, tx, x, u, note)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE staff_actions SET status='revoked', revoked_by=$2, revoked_at=$3, revoke_note=$4, reverse_journal=$5,
			updated_at=now() WHERE id=$1`, id, u.ID, now, note, rev); err != nil {
				return err
			}
			if x.Status == "pending_owner" && x.Level == "bonus" {
				// the person never saw it
				return nil
			}
			return pushAction(ctx, tx, x.UserID, x, "sys.push.jg.revoked", []string{"no", x.No}, false)
		})
	})
	if err != nil {
		return nil, err
	}
	return a.StaffActionOf(ctx, u, branchID, id, now)
}

// ---- what the person does (§8.2, §9) ----

// AckStaffAction: the person signed for a warning ("received", not
// "agreed"), or saw their praise. Signing a final warning in its days to
// explain is saying they have nothing to add: it goes to review.
func (a *App) AckStaffAction(ctx context.Context, u *User, id int64, now time.Time) (*StaffAction, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := lockAction(ctx, tx, id)
		if err != nil || x.UserID != u.ID || hiddenFromThePerson(x.Status, x.Level) {
			return orNotFound(err)
		}
		if !x.view(u, now, false).CanAck {
			return ErrInvalidState("nothing to sign for")
		}
		if x.Kind == "reward" {
			_, err = tx.Exec(ctx, `UPDATE staff_actions SET seen_at=$2, updated_at=now() WHERE id=$1`, id, now)
			return err
		}
		// a warning or a fine
		if _, err = tx.Exec(ctx, `UPDATE staff_actions SET ack_at=$2, status = CASE WHEN status='explaining' THEN 'review' ELSE status END,
			updated_at=now() WHERE id=$1`, id, now); err != nil {
			return err
		}
		// signed in its days: it goes to review, and whoever gave it is told,
		// as when it is explained (review 5b80f72 B16-4)
		if x.Status == "explaining" {
			return pushAction(ctx, tx, x.IssuedByID, x, "sys.push.jg.acked", []string{"no", x.No, "name", x.UserName}, true)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.MyStaffActionOf(ctx, u, id, "", now)
}

// ExplainStaffAction keeps the person's own words on a warning. On a final
// warning in its days, it goes to review, and whoever gave it is told.
func (a *App) ExplainStaffAction(ctx context.Context, u *User, id int64, text string, now time.Time) (*StaffAction, error) {
	text, err := cleanText(text, actExplainMax, "your explanation")
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, ErrValidation("write your explanation")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := lockAction(ctx, tx, id)
		if err != nil || x.UserID != u.ID {
			return orNotFound(err)
		}
		if !x.view(u, now, false).CanExplain {
			return ErrInvalidState("this cannot be explained any more")
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_actions SET explain=$2, explained_at=$3,
				status = CASE WHEN status='explaining' THEN 'review' ELSE status END, tr = tr - ARRAY(SELECT k FROM jsonb_object_keys(tr) k WHERE k LIKE 'explain:%'),
				updated_at=now() WHERE id=$1`, id, text, now); err != nil {
			return err
		}
		return pushAction(ctx, tx, x.IssuedByID, x, "sys.push.jg.explained", []string{"no", x.No, "name", x.UserName}, true)
	})
	if err != nil {
		return nil, err
	}
	return a.MyStaffActionOf(ctx, u, id, "", now)
}

// ---- reading ----

// StaffActionOf reads one for the back office.
func (a *App) StaffActionOf(ctx context.Context, u *User, branchID, id int64, now time.Time) (*StaffAction, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	x, err := loadAction(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	if x.branchID != branchID || (x.Status == "draft" && x.IssuedByID != u.ID && u.RoleIn(branchID) != "owner") {
		return nil, orNotFound(nil)
	}
	v := x.view(u, now, true)
	if x.Status == "revoked" && x.Level == "fine" && x.Moved > 0 && mayPay(u, branchID) == nil {
		// cash handed in for a fine taken back goes back to the person
		// (§8.3), as any money the store owes them
		due, err := staffDue(ctx, a.DB, branchID, x.UserID, x.Currency)
		if err != nil {
			return nil, err
		}
		v.GiveBack = max(0, min(x.Moved, due))
	}
	return v, nil
}

// MyStaffActionOf reads one of the person's own.
func (a *App) MyStaffActionOf(ctx context.Context, u *User, id int64, lang string, now time.Time) (*StaffAction, error) {
	x, err := loadAction(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	// a bonus the owner has not confirmed is not the person's yet
	if x.UserID != u.ID || hiddenFromThePerson(x.Status, x.Level) {
		return nil, orNotFound(nil)
	}
	v := x.view(u, now, false)
	if x.Kind == "reward" && x.Status == "effective" {
		if v.CanPublic, err = honorOn(ctx, a.DB, x.branchID); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// ActionQuery filters the back office's list.
type ActionQuery struct {
	Kind string `form:"kind"`
	User int64  `form:"user"`
}

// ActionBox is the back office's "奖惩" tab: the store's warnings and praise
// (drafts only the reader's own, or every draft for the owner), what waits
// for the reader's review, and the people they may be given to.
type ActionBox struct {
	Items    []*StaffAction      `json:"items"`
	Review   int                 `json:"review"`
	People   []RequestPerson     `json:"people"`
	Settings *DisciplineSettings `json:"settings"`
	Today    string              `json:"today"`
	Owner    bool                `json:"owner"`
	// fines and bonuses: the store's money, whether the reader decides it
	// (no confirming needed), and what the store's country says (§8.3)
	Currency     string             `json:"currency"`
	DecidesMoney bool               `json:"decides_money"`
	Law          *DisciplineCountry `json:"law"`
}

func (a *App) StaffActionsOf(ctx context.Context, u *User, branchID int64, q ActionQuery, now time.Time) (*ActionBox, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &ActionBox{Items: []*StaffAction{}, People: []RequestPerson{}, Today: b.today(now), Owner: u.RoleIn(branchID) == "owner",
		DecidesMoney: decidesMoney(u, branchID)}
	if out.Settings, err = disciplineSettings(ctx, a.DB, b); err != nil {
		return nil, err
	}
	if out.Currency, err = branchCurrency(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Law, err = disciplineCountry(ctx, a.DB, b.country); err != nil {
		return nil, err
	}
	people, err := storePeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		if p.Role != "owner" && p.ID != u.ID {
			out.People = append(out.People, p)
		}
	}
	err = rowsEach(ctx, a.DB, actionSelect+` WHERE x.branch_id=$1 AND (x.status <> 'draft' OR x.issued_by=$2 OR $3)
			AND ($4 = '' OR x.kind = $4) AND ($5 = 0 OR x.user_id = $5)
		ORDER BY x.id DESC LIMIT `+fmt.Sprint(actListMax), []any{branchID, u.ID, out.Owner, q.Kind, q.User}, func(row pgx.Rows) error {
		x, err := scanAction(row)
		if err != nil {
			return err
		}
		v := x.view(u, now, true)
		if v.CanReview || v.CanConfirm {
			out.Review++
		}
		out.Items = append(out.Items, v)
		return nil
	})
	return out, err
}

// disciplineBadge counts what waits for the reader's review in a store, and
// the fines and bonuses waiting for them to confirm.
func disciplineBadge(ctx context.Context, q Querier, u *User, branchID int64, now time.Time) (int, error) {
	if mayDiscipline(u, branchID) != nil {
		return 0, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM staff_actions WHERE branch_id=$1 AND user_id <> $2 AND (
			(($3 OR issued_by = $2) AND (status='review' OR (status='explaining' AND explain_until <= $4)))
			OR ($5 AND status='pending_owner'))`,
		branchID, u.ID, u.RoleIn(branchID) == "owner", now, decidesMoney(u, branchID)).Scan(&n)
	return n, err
}

// MyActions is the workbench's "奖惩": the person's own, newest first.
type MyActions struct {
	Items []*StaffAction `json:"items"`
	// ToAck: warnings not signed for and praise not seen
	ToAck int `json:"to_ack"`
	// Unread: the store's rules the person has not read in their wording now
	Unread int `json:"unread"`
	// Law: what the store's country says about fines (§8.3)
	Law *DisciplineCountry `json:"law"`
	// Honor: the month's honour board, where the store has one (§8.4)
	Honor *HonorBoard `json:"honor"`
}

func (a *App) MyStaffActionsOf(ctx context.Context, u *User, branchID int64, now time.Time) (*MyActions, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &MyActions{Items: []*StaffAction{}}
	if out.Law, err = disciplineCountry(ctx, a.DB, b.country); err != nil {
		return nil, err
	}
	board, err := honorOn(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if board {
		if out.Honor, err = honorBoard(ctx, a.DB, b, now); err != nil {
			return nil, err
		}
	}
	if u.RoleIn(branchID) != "owner" {
		if out.Unread, err = unreadRules(ctx, a.DB, b.merchantID, branchID, u.ID); err != nil {
			return nil, err
		}
	}
	err = rowsEach(ctx, a.DB, actionSelect+` WHERE x.branch_id=$1 AND x.user_id=$2 AND x.status <> 'draft'
		AND NOT (x.status = 'pending_owner' AND x.level = 'bonus') ORDER BY x.id DESC LIMIT `+
		fmt.Sprint(actListMax), []any{branchID, u.ID}, func(row pgx.Rows) error {
		x, err := scanAction(row)
		if err != nil {
			return err
		}
		v := x.view(u, now, false)
		v.CanPublic = board && x.Kind == "reward" && x.Status == "effective"
		if v.CanAck {
			out.ToAck++
		}
		out.Items = append(out.Items, v)
		return nil
	})
	return out, err
}

// ---- helping to write one (§8.2) ----

// ActionBrief is an earlier warning on the same rule.
type ActionBrief struct {
	ID        int64   `json:"id"`
	No        string  `json:"no"`
	Level     string  `json:"level"`
	Day       string  `json:"day"`
	ExpiresOn *string `json:"expires_on"`
}

// ActionHint is what the back office shows while writing a warning: the
// person, the rule and whether they read it, the warnings on the same rule
// still counting (the next level is suggested), and for a rule about
// attendance the clockings of the last month marked against the rota.
type ActionHint struct {
	HiredOn *string        `json:"hired_on"`
	Active  int            `json:"active"`
	Rule    *ActionRule    `json:"rule"`
	Same    []ActionBrief  `json:"same"`
	Level   string         `json:"level"`
	Marks   []ActionMark   `json:"marks"`
	Months  map[string]int `json:"months"`
}

func (a *App) StaffActionHint(ctx context.Context, u *User, branchID, userID int64, ruleID *int64, now time.Time) (*ActionHint, error) {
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
	out := &ActionHint{Same: []ActionBrief{}, Marks: []ActionMark{}, Level: "note",
		Months: map[string]int{"note": s.NoteMonths, "written": s.WrittenMonths, "final": s.FinalMonths}}
	err = a.DB.QueryRow(ctx, `SELECT hired_on::text FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2 AND role <> 'owner'`, branchID, userID).
		Scan(&out.HiredOn)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "the person does not work in this store")
	}
	if err != nil {
		return nil, err
	}
	today := b.today(now)
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM staff_actions WHERE branch_id=$1 AND user_id=$2 AND kind='warning'
		AND status='effective' AND expires_on >= $3::date`, branchID, userID, today).Scan(&out.Active); err != nil {
		return nil, err
	}
	if ruleID == nil {
		return out, nil
	}
	r, err := scanRule(a.DB.QueryRow(ctx, `SELECT `+ruleCols+` FROM store_rules r WHERE r.id=$1 AND r.merchant_id=$2`, *ruleID, b.merchantID))
	if err != nil {
		return nil, err
	}
	if out.Rule, err = ruleSnapshot(ctx, a.DB, r, userID); err != nil {
		return nil, err
	}
	if r.Level != "" {
		out.Level = r.Level
	}
	// a warning on the same rule still counting: one level up (§8.2)
	top := -1
	err = rowsEach(ctx, a.DB, `SELECT id, no, level, (sent_at AT TIME ZONE $4)::date::text, expires_on::text FROM staff_actions
		WHERE branch_id=$1 AND user_id=$2 AND rule_id=$3 AND kind='warning' AND status='effective' AND expires_on >= $5::date
		ORDER BY id DESC`, []any{branchID, userID, r.ID, b.loc.String(), today}, func(row pgx.Rows) error {
		var x ActionBrief
		var no int
		if err := row.Scan(&x.ID, &no, &x.Level, &x.Day, &x.ExpiresOn); err != nil {
			return err
		}
		x.No = actionNo("warning", no)
		top = max(top, slices.Index(warnLevels, x.Level))
		out.Same = append(out.Same, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if top >= 0 {
		out.Level = warnLevels[min(top+1, len(warnLevels)-1)]
	}
	if r.Cat == "attendance" {
		end := now
		start := now.AddDate(0, 0, -actMarkDays)
		rc, err := attendanceAgainstRota(ctx, a.DB, branchID, b.loc, start, end, now)
		if err != nil {
			return nil, err
		}
		for _, p := range rc.plans {
			if p.UserID == userID && !p.Leave && (p.Late > 0 || p.Early > 0 || p.Absent) {
				out.Marks = append(out.Marks, ActionMark{Day: p.Day, Start: p.Start, Late: p.Late, Early: p.Early, Absent: p.Absent})
			}
		}
		slices.SortFunc(out.Marks, func(x, y ActionMark) int { return strings.Compare(x.Day, y.Day) })
	}
	return out, nil
}

// ---- photos and translations ----

// AddStaffActionFile keeps a photo of what happened (§14: private).
func (a *App) AddStaffActionFile(ctx context.Context, u *User, branchID, id int64, up Upload, now time.Time) (int64, error) {
	if err := mayDiscipline(u, branchID); err != nil {
		return 0, err
	}
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	x, err := loadAction(ctx, a.DB, id)
	if err != nil || x.branchID != branchID {
		return 0, orNotFound(err)
	}
	if !x.view(u, now, true).CanFile {
		return 0, ErrInvalidState("photos are added by who wrote it or the owner")
	}
	f, err := a.place(ctx, "staff_action", branchID, up, jpegOnly)
	if err != nil {
		return 0, err
	}
	var fid int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := lockAction(ctx, tx, id); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM staff_action_files WHERE action_id=$1`, id).Scan(&n); err != nil {
			return err
		}
		if n >= actFilesMax {
			return Err(http.StatusConflict, "TOO_MANY_PHOTOS", fmt.Sprintf("at most %d photos", actFilesMax))
		}
		return tx.QueryRow(ctx, `INSERT INTO staff_action_files (action_id, branch_id, user_id, image, object) VALUES ($1,$2,$3,$4,$5)
			RETURNING id`, id, branchID, u.ID, f.Data, f.Object).Scan(&fid)
	})
	return fid, err
}

// DropStaffActionFile takes a photo off a draft.
func (a *App) DropStaffActionFile(ctx context.Context, u *User, branchID, fileID int64, now time.Time) error {
	if err := mayDiscipline(u, branchID); err != nil {
		return err
	}
	var id int64
	if err := a.DB.QueryRow(ctx, `SELECT action_id FROM staff_action_files WHERE id=$1 AND branch_id=$2`, fileID, branchID).Scan(&id); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	x, err := loadAction(ctx, a.DB, id)
	if err != nil {
		return err
	}
	if !x.view(u, now, true).CanEdit {
		return ErrInvalidState("photos come off a draft only")
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM staff_action_files WHERE id=$1`, fileID)
	return err
}

// StaffActionFileOf answers a photo to the person, or to whoever gives
// warnings in the store.
func (a *App) StaffActionFileOf(ctx context.Context, u *User, fileID int64) (File, error) {
	var branchID, owner int64
	var status, level string
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT x.branch_id, x.user_id, x.status, x.level, f.image, f.object FROM staff_action_files f
		JOIN staff_actions x ON x.id = f.action_id WHERE f.id=$1`, fileID).Scan(&branchID, &owner, &status, &level, &data, &object)
	if isNoRows(err) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	if (owner != u.ID || hiddenFromThePerson(status, level)) && mayDiscipline(u, branchID) != nil {
		return File{}, ErrNotFound
	}
	return a.fileOf(ctx, data, object)
}

// ActionText is a warning's words in another language, for the letter in
// two languages (§8.2) or a manager reading the person's explanation (§13).
type ActionText struct {
	Facts   string `json:"facts"`
	Expect  string `json:"expect"`
	Rule    string `json:"rule"`
	Explain string `json:"explain"`
}

// TranslateStaffAction puts a warning's words into lang by machine, when
// asked; kept, so it is asked once.
func (a *App) TranslateStaffAction(ctx context.Context, u *User, id int64, lang string, now time.Time) (*ActionText, error) {
	if !IsLang(lang) {
		return nil, ErrValidation("unknown language")
	}
	x, err := loadAction(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	if (x.UserID != u.ID || hiddenFromThePerson(x.Status, x.Level)) && mayDiscipline(u, x.branchID) != nil {
		return nil, ErrNotFound
	}
	var from string
	if err := a.DB.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, x.branchID).Scan(&from); err != nil {
		return nil, err
	}
	src := map[string]string{"facts": x.Facts, "expect": x.Expect, "explain": x.Explain}
	if x.Rule != nil {
		src["rule"] = x.Rule.Body
	}
	out := map[string]string{}
	add := map[string]string{}
	for f, text := range src {
		if strings.TrimSpace(text) == "" {
			continue
		}
		if done, ok := x.tr[f+":"+lang]; ok {
			out[f] = done
			continue
		}
		// the person writes in their own language: let the machine tell
		w := from
		if f == "explain" {
			w = ""
		}
		s, err := a.translateText(withAIUse(ctx, AIUse{Feature: "staff_translate", BranchID: x.branchID, ActorKind: "staff", ActorID: u.ID,
			RefKind: "staff_action", RefID: x.ID, Detail: f + "→" + lang}), w, lang, text)
		if err != nil {
			return nil, err
		}
		out[f], add[f+":"+lang] = s, s
	}
	if len(add) > 0 {
		if _, err := a.DB.Exec(ctx, `UPDATE staff_actions SET tr = tr || $2::jsonb WHERE id=$1`, x.ID, add); err != nil {
			return nil, err
		}
	}
	return &ActionText{Facts: out["facts"], Expect: out["expect"], Rule: out["rule"], Explain: out["explain"]}, nil
}

// ---- reminders (§17.3, run with the requests' reminders) ----

// remindActions: a day before a final warning's days end the person is told;
// when they end, whoever gave it is asked to review.
func (a *App) remindActions(ctx context.Context, now time.Time) (int, error) {
	type due struct {
		id   int64
		what string
	}
	var list []due
	err := rowsEach(ctx, a.DB, `SELECT id, CASE WHEN explain_until <= $1 THEN 'review' ELSE 'explain_end' END FROM staff_actions
		WHERE status='explaining' AND ((explain_until <= $1::timestamptz AND NOT 'review' = ANY(reminded))
			OR (explain_until <= $1::timestamptz + interval '1 day' AND explain_until > $1::timestamptz AND NOT 'explain_end' = ANY(reminded)))
		ORDER BY id LIMIT 500`, []any{now}, func(row pgx.Rows) error {
		var d due
		if err := row.Scan(&d.id, &d.what); err != nil {
			return err
		}
		list = append(list, d)
		return nil
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE staff_actions SET reminded = array_append(reminded, $2) WHERE id=$1 AND NOT $2 = ANY(reminded)`, d.id, d.what)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			x, err := loadAction(ctx, tx, d.id)
			if err != nil {
				return err
			}
			n++
			if d.what == "explain_end" {
				return pushAction(ctx, tx, x.UserID, x, "sys.push.jg.explain_end", []string{"no", x.No}, false)
			}
			return pushAction(ctx, tx, x.IssuedByID, x, "sys.push.jg.review_due", []string{"no", x.No, "name", x.UserName}, true)
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
