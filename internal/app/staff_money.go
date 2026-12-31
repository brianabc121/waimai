package app

import (
	"context"
	"fmt"
	"math/bits"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Staff money (docs/STAFF_REQUEST_DESIGN.md §7, §16; docs/BALANCE_CHECK.md
// §2 staff_ accounts, W28–W32): borrowing (advance, JK-) and expense claims
// (expense, BX-) are requests; what the store pays a person and what they
// hand back are moves, each one journal in the books. A person's account at
// a store (staff_due) is one number: positive the store owes them, negative
// they owe the store. Cash from the drawer counts in the drawer's
// reconciliation and the shift's count at the moment it moved.

// PermRequestPay: paying the staff and taking money back from them (§11).
const PermRequestPay = "request.pay"

// PermStaffMoney: reading the staff's accounts (§11).
const PermStaffMoney = "staff.money"

const (
	acctStaffDue  = "staff_due"        // a person's account at a store
	acctStaffCash = "store_staff_cash" // the drawer's side: paid out +, handed back −
	acctStaffBank = "store_staff_bank" // outside the drawer: transfers, the owner's own pocket
	acctStaffCost = "store_staff_cost" // what the staff paid for the store and claimed (≤ 0)
)

var (
	receiptCats = []string{"food", "supplies", "transport", "repair", "other"}
	moneyWays   = []string{"cash", "bank", "owner"}
	advanceWays = []string{"cash", "payroll", "expense"}
)

const (
	receiptsMax = 10
	// moneyMax is the most one request or move may be, in cents
	moneyMax = 100_000_000_00
	// receiptDays: a receipt at most so many days old
	receiptDays = 90
	// defaultOwnerOver: an expense claim above it goes to the owner after a
	// manager (§5.3, "超 ₱1,000 店主再批"), in the store's currency
	defaultOwnerOver = 1_000_00
	// photoNear: two receipt photos this many bits apart or fewer look the same
	photoNear = 6
)

var errPhotoMissing = Err(http.StatusConflict, "RECEIPT_PHOTO", "a receipt has no photo yet")

func errAdvanceCap(cap, owed int64) *Error {
	return ErrD(http.StatusConflict, "ADVANCE_CAP", "this would be more than the store lets one person owe",
		map[string]any{"cap": cap, "owed": owed})
}

func errPayTooMuch(left int64) *Error {
	return ErrD(http.StatusConflict, "PAY_TOO_MUCH", "more than is to be paid", map[string]any{"left": left})
}

func errNothingOwed(owed int64) *Error {
	return ErrD(http.StatusConflict, "NOTHING_OWED", "they owe the store less than that", map[string]any{"owed": owed})
}

// AdvanceAsk is borrowing from the store (§7.1): how much, how it comes back.
type AdvanceAsk struct {
	Amount int64 `json:"amount"`
	// Repay: in cash, from the pay (so much a month) or against later claims
	Repay    string `json:"repay"`
	PerMonth int64  `json:"per_month"`
	ByDay    string `json:"by_day"`
}

// ReceiptIn is a receipt as the person enters it; the photo follows. ID:
// one already there (a claim sent again keeps its photos).
type ReceiptIn struct {
	ID       int64  `json:"id"`
	Amount   int64  `json:"amount"`
	Day      string `json:"day"`
	Vendor   string `json:"vendor"`
	Category string `json:"category"`
}

// ExpenseAsk is an expense claim: its receipts (§7.2).
type ExpenseAsk struct {
	Receipts []ReceiptIn `json:"receipts"`
}

// ReceiptCall is an approver's word on one receipt.
type ReceiptCall struct {
	ID   int64  `json:"id"`
	OK   bool   `json:"ok"`
	Note string `json:"note"`
}

// StaffReceipt is a receipt as a request shows it.
type StaffReceipt struct {
	ID       int64  `json:"id"`
	Amount   int64  `json:"amount"`
	Day      string `json:"day"`
	Vendor   string `json:"vendor"`
	Category string `json:"category"`
	Photo    bool   `json:"photo"`
	PhotoV   int64  `json:"photo_v,omitempty"` // when it came in: part of its address, as one taken again keeps its id
	OK       *bool  `json:"ok"`
	Note     string `json:"note"`
	// Same: other claims of the store with the same amount, day and shop,
	// or a photo that looks the same ("可能重复"), for the approver
	Same []string `json:"same"`
}

// StaffMove is money between the store and a person.
type StaffMove struct {
	ID        int64      `json:"id"`
	UserID    int64      `json:"user_id"`
	UserName  string     `json:"user_name"`
	RequestID *int64     `json:"request_id"`
	RequestNo string     `json:"request_no"`
	Kind      string     `json:"kind"` // advance, pay, receive
	Amount    int64      `json:"amount"`
	Currency  string     `json:"currency"`
	Way       string     `json:"way"`
	Ref       string     `json:"ref"`
	Note      string     `json:"note"`
	By        string     `json:"by"`
	At        time.Time  `json:"at"`
	Received  *time.Time `json:"received_at"`
	Disputed  *time.Time `json:"disputed_at"`
	Cancelled *time.Time `json:"cancelled_at"`
	// Stale: paid out a week ago and the person still has not said they
	// got it (marked for the owner, §7.4)
	Stale bool `json:"stale"`
}

// RequestMoney is what a borrowing or a claim stands at.
type RequestMoney struct {
	Currency string `json:"currency"`
	Asked    int64  `json:"asked"`
	Approved int64  `json:"approved"`
	// Paid against this request (not undone); MayPay the most that may
	// still be; ToPay what is still to be paid: a claim of someone who owes
	// the store went against what they owe (§7.2, "冲借款") as far as it did
	Paid   int64 `json:"paid"`
	MayPay int64 `json:"may_pay"`
	ToPay  int64 `json:"to_pay"`
	// Due: the person's account at the store now (+ owed to them, − they owe)
	Due int64 `json:"due"`
	// Borrowed: the person's borrowings approved in the last 12 months
	Borrowed int         `json:"borrowed"`
	Cap      *int64      `json:"cap"`
	Moves    []StaffMove `json:"moves"`
	// Late: owed to the person for a week and not paid (§7.4)
	Late bool `json:"late"`
}

func branchCurrency(ctx context.Context, q Querier, branchID int64) (string, error) {
	var c string
	err := q.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, branchID).Scan(&c)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return c, err
}

// rqNoSQL is a request's number in SQL (r: the request's alias), as
// requestNo writes it.
func rqNoSQL(r string) string {
	var b strings.Builder
	b.WriteString("CASE " + r + ".kind")
	for _, k := range requestKinds {
		b.WriteString(" WHEN '" + k + "' THEN '" + requestPrefix[k] + "-'")
	}
	b.WriteString(" END || lpad(" + r + ".no::text, greatest(4, length(" + r + ".no::text)), '0')")
	return b.String()
}

// staffBook opens (when missing) and locks an account of the staff's
// books: a person's (staff_due, staffUserID) or the store's (0). The
// person's is locked before the store's (BALANCE_CHECK.md §6).
func staffBook(ctx context.Context, tx pgx.Tx, kind string, branchID, staffUserID int64, currency string) (int64, int64, error) {
	var who *int64
	if kind == acctStaffDue {
		who = &staffUserID
	} else {
		staffUserID = 0
	}
	if _, err := tx.Exec(ctx, `INSERT INTO wallet_accounts (kind, branch_id, staff_user_id, currency) VALUES ($1,$2,$3,$4)
		ON CONFLICT DO NOTHING`, kind, branchID, who, currency); err != nil {
		return 0, 0, fmt.Errorf("open staff account: %w", err)
	}
	var id, bal int64
	err := tx.QueryRow(ctx, `SELECT id, balance FROM wallet_accounts WHERE kind=$1 AND branch_id=$2
		AND COALESCE(staff_user_id, 0)=$3 AND currency=$4 FOR UPDATE`, kind, branchID, staffUserID, currency).Scan(&id, &bal)
	return id, bal, err
}

// staffDue reads a person's account at a store (0 when none).
func staffDue(ctx context.Context, q Querier, branchID, userID int64, currency string) (int64, error) {
	var bal int64
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT balance FROM wallet_accounts WHERE kind='staff_due' AND branch_id=$1
		AND staff_user_id=$2 AND currency=$3), 0)`, branchID, userID, currency).Scan(&bal)
	return bal, err
}

// wayAcct is the store's account a way of paying moves.
func wayAcct(way string) string {
	if way == "cash" {
		return acctStaffCash
	}
	return acctStaffBank
}

// postStaff writes one journal of the staff's books: due on the person's
// account, the opposite on the store's account of kind other.
func postStaff(ctx context.Context, tx pgx.Tx, kind, idem string, branchID, userID int64, currency, other string, due int64,
	actor Actor, note string, reverses int64) (int64, error) {
	p, _, err := staffBook(ctx, tx, acctStaffDue, branchID, userID, currency)
	if err != nil {
		return 0, err
	}
	s, _, err := staffBook(ctx, tx, other, branchID, 0, currency)
	if err != nil {
		return 0, err
	}
	id, fresh, err := postJournal(ctx, tx, journal{Kind: kind, Idem: idem, BranchID: branchID, Currency: currency, Actor: actor,
		Note: note, Reverses: reverses}, posting{p, due}, posting{s, -due})
	if err == nil && !fresh {
		return 0, Err(http.StatusConflict, "WALLET_DUPLICATE", "this was booked already: look again")
	}
	return id, err
}

// ---- the requests ----

// checkAdvance reads a borrowing as asked (§7.1).
func checkAdvance(ctx context.Context, q Querier, b *rqBranch, userID int64, in *AdvanceAsk, s *RequestSettings, skip int64,
	now time.Time) error {
	if in == nil || in.Amount <= 0 || in.Amount > moneyMax {
		return ErrValidation("say how much")
	}
	if !slices.Contains(advanceWays, in.Repay) {
		return ErrValidation("repay is cash, payroll or expense")
	}
	if in.Repay == "payroll" {
		if in.PerMonth <= 0 || in.PerMonth > in.Amount {
			return ErrValidation("say how much comes off the pay each month")
		}
	} else {
		in.PerMonth = 0
	}
	if in.ByDay != "" {
		d, err := b.day(in.ByDay)
		if err != nil {
			return err
		}
		if d.Before(mustDay(b, b.today(now))) {
			return ErrValidation("the day to pay back by is past")
		}
	}
	if s.AdvanceCap == nil {
		return nil
	}
	cur, err := branchCurrency(ctx, q, b.id)
	if err != nil {
		return err
	}
	owes, err := owedWithAsked(ctx, q, b.id, userID, cur, skip)
	if err != nil {
		return err
	}
	if owes+in.Amount > *s.AdvanceCap {
		return errAdvanceCap(*s.AdvanceCap, owes)
	}
	return nil
}

// owedWithAsked is what a person owes a store and has asked to borrow
// besides (approved and not yet paid, or waiting).
func owedWithAsked(ctx context.Context, q Querier, branchID, userID int64, currency string, skip int64) (int64, error) {
	due, err := staffDue(ctx, q, branchID, userID, currency)
	if err != nil {
		return 0, err
	}
	var asked int64
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(r.amount - COALESCE((SELECT sum(m.amount) FROM staff_money_moves m
			WHERE m.request_id = r.id AND m.kind = 'advance' AND m.cancelled_at IS NULL), 0)), 0)
		FROM staff_requests r WHERE r.branch_id=$1 AND r.user_id=$2 AND r.kind='advance' AND r.id <> $3
			AND r.status IN ('pending', 'returned', 'approved')`, branchID, userID, skip).Scan(&asked); err != nil {
		return 0, err
	}
	return max(0, -due) + max(0, asked), nil
}

// checkExpense reads the receipts of a claim (§7.2).
func checkExpense(b *rqBranch, in *ExpenseAsk, now time.Time) (int64, error) {
	if in == nil || len(in.Receipts) == 0 {
		return 0, ErrValidation("a claim has at least one receipt")
	}
	if len(in.Receipts) > receiptsMax {
		return 0, ErrValidation(fmt.Sprintf("at most %d receipts", receiptsMax))
	}
	today := mustDay(b, b.today(now))
	var sum int64
	for i := range in.Receipts {
		x := &in.Receipts[i]
		if x.Amount <= 0 || x.Amount > moneyMax {
			return 0, ErrValidation("say how much each receipt is")
		}
		d, err := b.day(x.Day)
		if err != nil {
			return 0, err
		}
		if d.After(today) || d.Before(today.AddDate(0, 0, -receiptDays)) {
			return 0, ErrValidation(fmt.Sprintf("a receipt of the last %d days", receiptDays))
		}
		if !slices.Contains(receiptCats, x.Category) {
			return 0, ErrValidation("category is food, supplies, transport, repair or other")
		}
		if x.Vendor, err = cleanText(x.Vendor, 60, "the shop"); err != nil {
			return 0, err
		}
		sum += x.Amount
	}
	if sum > moneyMax {
		return 0, ErrValidation("too much for one claim")
	}
	return sum, nil
}

// saveRequestMoney keeps the amount of a borrowing or a claim, and a
// claim's receipts (their photos follow, one by one).
func saveRequestMoney(ctx context.Context, tx pgx.Tx, b *rqBranch, id int64, in *RequestInput) error {
	var amount int64
	switch in.Kind {
	case "advance":
		amount = in.Advance.Amount
	case "purchase":
		amount = in.Purchase.Amount
	case "expense":
		sum, err := saveReceipts(ctx, tx, b.id, id, in.Expense.Receipts)
		if err != nil {
			return err
		}
		amount = sum
	default:
		return nil
	}
	cur, err := branchCurrency(ctx, tx, b.id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE staff_requests SET amount=$2, currency=$3 WHERE id=$1`, id, amount, cur)
	return err
}

// AddReceiptPhoto puts the photo of one receipt of the person's claim.
func (a *App) AddReceiptPhoto(ctx context.Context, u *User, requestID, receiptID int64, up Upload) error {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	r, err := loadRequestRow(ctx, a.DB, requestID)
	if err != nil {
		return err
	}
	if r.userID != u.ID || (r.kind != "expense" && r.kind != "purchase") {
		return ErrNotFound
	}
	f, err := a.placePhoto(ctx, "staff_receipt", r.branchID, up)
	if err != nil {
		return err
	}
	var hash *int64
	if h, ok := photoHash(f.body); ok {
		hash = &h
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, requestID)
		if err != nil {
			return err
		}
		if r.kind == "expense" && r.status != "pending" && r.status != "returned" {
			return ErrInvalidState("this claim was decided already")
		}
		if r.kind == "purchase" && (r.status != "approved" || r.settle != "") {
			return ErrInvalidState("the receipts of this purchase were handed in")
		}
		tag, err := tx.Exec(ctx, `UPDATE staff_receipts SET image=$3, object=$4, photo_hash=$5, small=$6, small_object=$7, photo_at=clock_timestamp()
			WHERE id=$2 AND request_id=$1`, requestID, receiptID, f.Data, f.Object, hash, f.Small, f.SmallObject)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ReceiptPhotoOf answers a receipt's photo to the person or whoever may see
// the store's requests.
func (a *App) ReceiptPhotoOf(ctx context.Context, u *User, receiptID int64, small bool) (File, error) {
	var branchID, owner int64
	err := a.DB.QueryRow(ctx, `SELECT r.branch_id, r.user_id FROM staff_receipts x
		JOIN staff_requests r ON r.id = x.request_id WHERE x.id=$1 AND (x.image IS NOT NULL OR x.object IS NOT NULL)`, receiptID).
		Scan(&branchID, &owner)
	if isNoRows(err) {
		return File{}, errRqNoPhoto
	}
	if err != nil {
		return File{}, err
	}
	if owner != u.ID && mayBoxRequests(u, branchID) != nil {
		return File{}, errRqNoPhoto
	}
	return a.photoBy(ctx, errRqNoPhoto, small, "", `SELECT %s FROM staff_receipts p WHERE p.id=$1`, receiptID)
}

// decideReceipts keeps an approver's word on each receipt (a receipt not
// named is kept as it was, at first approved) and answers what is approved.
func decideReceipts(ctx context.Context, tx pgx.Tx, r *requestRow, calls []ReceiptCall) (int64, error) {
	return decideReceiptsAllowNone(ctx, tx, r, calls, false)
}

// decideReceiptsAllowNone: none approved is a purchase that came to nothing
// (none true), not a claim.
func decideReceiptsAllowNone(ctx context.Context, tx pgx.Tx, r *requestRow, calls []ReceiptCall, none bool) (int64, error) {
	for _, c := range calls {
		note, err := cleanText(c.Note, 200, "the note")
		if err != nil {
			return 0, err
		}
		if !c.OK && note == "" {
			return 0, ErrValidation("say why a receipt is not approved")
		}
		tag, err := tx.Exec(ctx, `UPDATE staff_receipts SET ok=$3, note=$4 WHERE id=$2 AND request_id=$1`, r.id, c.ID, c.OK, note)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			return 0, ErrValidation("a receipt of another claim")
		}
	}
	var sum int64
	var missing bool
	if _, err := tx.Exec(ctx, `UPDATE staff_receipts SET ok=true WHERE request_id=$1 AND ok IS NULL`, r.id); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount) FILTER (WHERE ok), 0),
			COALESCE(bool_or(image IS NULL AND object IS NULL), false) FROM staff_receipts WHERE request_id=$1`, r.id).
		Scan(&sum, &missing); err != nil {
		return 0, err
	}
	if missing {
		return 0, errPhotoMissing
	}
	if sum == 0 && !none {
		return 0, ErrValidation("no receipt is approved: refuse the claim instead")
	}
	return sum, nil
}

// expenseStep is an approval of a claim: the receipts' word, then — above
// the store's line, by a manager — handed on to the owner (done false), or
// booked (staff_expense: the person's account up by what is approved, the
// store's cost down by it).
func (a *App) expenseStep(ctx context.Context, tx pgx.Tx, r *requestRow, by *User, calls []ReceiptCall, note string,
	now time.Time) (bool, error) {
	sum, err := decideReceipts(ctx, tx, r, calls)
	if err != nil {
		return false, err
	}
	if done, err := ownerLineStep(ctx, tx, r, by, sum, note, now); err != nil || !done {
		return false, err
	}
	jid, err := postStaff(ctx, tx, "staff_expense", fmt.Sprintf("staff_expense:%d", r.id), r.branchID, r.userID, r.currency,
		acctStaffCost, sum, Actor{Type: "staff", ID: by.ID}, "", 0)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE staff_requests SET amount=$2, journal_id=$3 WHERE id=$1`, r.id, sum, jid)
	return true, err
}

// approveAdvance checks a borrowing again when the owner approves it: the
// store's limit may have been reached since.
func approveAdvance(ctx context.Context, tx pgx.Tx, r *requestRow) error {
	s, err := requestSettings(ctx, tx, r.branchID)
	if err != nil {
		return err
	}
	if s.AdvanceCap == nil {
		return nil
	}
	owes, err := owedWithAsked(ctx, tx, r.branchID, r.userID, r.currency, r.id)
	if err != nil {
		return err
	}
	if owes+r.amount > *s.AdvanceCap {
		return errAdvanceCap(*s.AdvanceCap, owes)
	}
	return nil
}

// paidAgainst is what was paid out against a request and not undone, in
// the request's own money (codex review 08d6ec0 H05, W44).
func paidAgainst(ctx context.Context, q Querier, requestID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(m.amount), 0) FROM staff_money_moves m JOIN staff_requests r ON r.id = m.request_id
		WHERE m.request_id=$1 AND m.kind IN ('advance', 'pay') AND m.cancelled_at IS NULL AND m.currency = r.currency`, requestID).Scan(&n)
	return n, err
}

// staffMoneyOpen says whether money between the store and its staff is
// still open: anyone's account not at zero, in any money, a borrowing, claim
// or purchase asked and not decided, or one approved with money still to go
// out; a fine or bonus with money sent and not yet in effect or revoked, or
// in effect in cash and not all handed in or paid (W44).
func staffMoneyOpen(ctx context.Context, q Querier, branchID int64) (bool, error) {
	var open bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_accounts WHERE kind = 'staff_due' AND branch_id = $1 AND balance <> 0)
		OR EXISTS (SELECT 1 FROM staff_requests WHERE branch_id = $1 AND kind IN ('advance', 'expense', 'purchase')
			AND status IN ('pending', 'returned'))
		OR EXISTS (SELECT 1 FROM staff_actions x WHERE x.branch_id = $1 AND x.level IN ('fine', 'bonus') AND x.how IN ('cash', 'payroll')
			AND x.amount > 0 AND (x.status IN ('explaining', 'review', 'pending_owner')
				OR (x.status = 'effective' AND x.how = 'cash' AND x.amount > COALESCE((SELECT sum(m.amount) FROM staff_money_moves m
					WHERE m.action_id = x.id AND m.cancelled_at IS NULL), 0))))`, branchID).Scan(&open); err != nil || open {
		return open, err
	}
	rows, err := toPayRows(ctx, q, branchID)
	return len(rows) > 0, err
}

// checkCurrencyChange stops a store's money changing (its country moved)
// while money between it and its staff is open: the staff accounts are kept
// in one money, and what was approved in the old one would be paid in the
// new (codex review 08d6ec0 H05, BALANCE_CHECK.md W44). Settle first.
func checkCurrencyChange(ctx context.Context, q Querier, branchID int64, from, to string) error {
	if to == "" || to == from {
		return nil
	}
	open, err := staffMoneyOpen(ctx, q, branchID)
	if err != nil || !open {
		return err
	}
	return ErrD(http.StatusConflict, "STAFF_MONEY_OPEN",
		"money between the store and its staff is not settled: settle it before the store's currency changes",
		map[string]any{"from": from, "to": to})
}

// toPayRows are a store's approved borrowings, claims and purchases with
// money to go out yet: a borrowing or a purchase's money given first not
// all paid out, a claim or a purchase settled while the store owes the
// person something, a purchase whose supplier was not paid yet.
func toPayRows(ctx context.Context, q Querier, branchID int64) ([]*requestRow, error) {
	var out []*requestRow
	err := rowsEach(ctx, q, `SELECT `+requestCols+` FROM staff_requests r
		CROSS JOIN LATERAL (SELECT COALESCE((SELECT sum(m.amount) FROM staff_money_moves m WHERE m.request_id = r.id
				AND m.kind IN ('advance', 'pay') AND m.cancelled_at IS NULL AND m.currency = r.currency), 0) AS paid,
			COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.kind = 'staff_due' AND w.branch_id = r.branch_id
				AND w.staff_user_id = r.user_id AND w.currency = r.currency), 0) AS due,
			COALESCE(r.detail->'purchase'->>'how', '') AS how) x
		WHERE r.branch_id=$1 AND r.status = 'approved' AND (
			(r.kind = 'advance' AND r.amount > x.paid)
			OR (r.kind = 'expense' AND r.amount > x.paid AND x.due > 0)
			OR (r.kind = 'purchase' AND r.settle IS NULL AND x.how = 'advance' AND r.amount > x.paid)
			OR (r.kind = 'purchase' AND r.settle = 'done' AND x.how <> 'supplier' AND r.spent > x.paid AND x.due > 0)
			OR (r.kind = 'purchase' AND x.how = 'supplier' AND r.settle IS NULL
				AND NOT EXISTS (SELECT 1 FROM staff_supplier_pays s WHERE s.request_id = r.id AND s.cancelled_at IS NULL)))
		ORDER BY r.decided_at, r.id LIMIT 300`, []any{branchID}, func(row pgx.Rows) error {
		x, err := scanRequestRow(row)
		if err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// requestMoney is what a borrowing or a claim stands at, for its view.
func (a *App) requestMoney(ctx context.Context, q Querier, r *requestRow, boss bool, now time.Time) (*RequestMoney, []StaffReceipt, error) {
	m := &RequestMoney{Currency: r.currency, Asked: r.amount, Moves: []StaffMove{}}
	var err error
	if m.Paid, err = paidAgainst(ctx, q, r.id); err != nil {
		return nil, nil, err
	}
	if m.Due, err = staffDue(ctx, q, r.branchID, r.userID, r.currency); err != nil {
		return nil, nil, err
	}
	if r.status == "approved" {
		m.Approved = r.amount
		m.MayPay, m.ToPay = requestToPay(r, m.Paid, m.Due)
		since := r.decidedAt
		if r.kind == "purchase" {
			since = r.doneAt
		}
		m.Late = r.kind != "advance" && m.ToPay > 0 && since != nil && since.Before(now.Add(-moneyLateAge))
	}
	if m.Moves, err = staffMoves(ctx, q, `m.request_id = $1`, r.id); err != nil {
		return nil, nil, err
	}
	var receipts []StaffReceipt
	if r.kind == "advance" {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM staff_requests WHERE branch_id=$1 AND user_id=$2 AND kind='advance'
			AND status='approved' AND decided_at > $3`, r.branchID, r.userID, now.AddDate(-1, 0, 0)).Scan(&m.Borrowed); err != nil {
			return nil, nil, err
		}
		s, err := requestSettings(ctx, q, r.branchID)
		if err != nil {
			return nil, nil, err
		}
		m.Cap = s.AdvanceCap
		return m, nil, nil
	}
	receipts = []StaffReceipt{}
	type hashed struct {
		i int
		h int64
	}
	var mine []hashed
	if err := rowsEach(ctx, q, `SELECT id, amount, to_char(day, 'YYYY-MM-DD'), vendor, category, image IS NOT NULL OR object IS NOT NULL,
			ok, note, photo_hash, coalesce(extract(epoch FROM photo_at) * 1000, 0)::bigint FROM staff_receipts WHERE request_id=$1 ORDER BY sort, id`, []any{r.id}, func(row pgx.Rows) error {
		var x StaffReceipt
		var h *int64
		if err := row.Scan(&x.ID, &x.Amount, &x.Day, &x.Vendor, &x.Category, &x.Photo, &x.OK, &x.Note, &h, &x.PhotoV); err != nil {
			return err
		}
		x.Same = []string{}
		if h != nil {
			mine = append(mine, hashed{len(receipts), *h})
		}
		receipts = append(receipts, x)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	if !boss {
		return m, receipts, nil
	}
	// the same receipt in another claim of the store (a hint, not a stop)
	for i := range receipts {
		x := &receipts[i]
		if err := rowsEach(ctx, q, `SELECT DISTINCT `+rqNoSQL("r")+` FROM staff_receipts o
			JOIN staff_requests r ON r.id = o.request_id
			WHERE o.branch_id=$1 AND o.request_id <> $2 AND o.amount=$3 AND o.day=$4::date AND lower(o.vendor) = lower($5)
				AND r.status NOT IN ('withdrawn', 'rejected')`, []any{r.branchID, r.id, x.Amount, x.Day, x.Vendor}, func(row pgx.Rows) error {
			var no string
			if err := row.Scan(&no); err != nil {
				return err
			}
			x.Same = append(x.Same, no)
			return nil
		}); err != nil {
			return nil, nil, err
		}
	}
	if len(mine) > 0 {
		if err := rowsEach(ctx, q, `SELECT `+rqNoSQL("r")+`, o.photo_hash FROM staff_receipts o
			JOIN staff_requests r ON r.id = o.request_id
			WHERE o.branch_id=$1 AND o.request_id <> $2 AND o.photo_hash IS NOT NULL AND o.created_at > $3
				AND r.status NOT IN ('withdrawn', 'rejected')`, []any{r.branchID, r.id, now.AddDate(0, 0, -2*receiptDays)},
			func(row pgx.Rows) error {
				var no string
				var h int64
				if err := row.Scan(&no, &h); err != nil {
					return err
				}
				for _, x := range mine {
					if bits.OnesCount64(uint64(x.h^h)) <= photoNear && !slices.Contains(receipts[x.i].Same, no) {
						receipts[x.i].Same = append(receipts[x.i].Same, no)
					}
				}
				return nil
			}); err != nil {
			return nil, nil, err
		}
	}
	return m, receipts, nil
}

// ---- moves ----

var moveCols = `m.id, m.user_id, COALESCE(u.display_name, ''), m.request_id,
	COALESCE((SELECT ` + rqNoSQL("r") + ` FROM staff_requests r WHERE r.id = m.request_id), ''),
	m.kind, m.amount, m.currency, m.way, m.ref, m.note, COALESCE(b.display_name, ''), m.created_at, m.received_at, m.disputed_at,
	m.cancelled_at, m.kind <> 'receive' AND m.received_at IS NULL AND m.disputed_at IS NULL AND m.cancelled_at IS NULL
		AND m.created_at < now() - interval '7 days'`

func staffMoves(ctx context.Context, q Querier, where string, args ...any) ([]StaffMove, error) {
	out := []StaffMove{}
	err := rowsEach(ctx, q, `SELECT `+moveCols+` FROM staff_money_moves m LEFT JOIN users u ON u.id = m.user_id
		LEFT JOIN users b ON b.id = m.by_user WHERE `+where+` ORDER BY m.id DESC LIMIT 200`, args, func(r pgx.Rows) error {
		var x StaffMove
		if err := r.Scan(&x.ID, &x.UserID, &x.UserName, &x.RequestID, &x.RequestNo, &x.Kind, &x.Amount, &x.Currency, &x.Way, &x.Ref,
			&x.Note, &x.By, &x.At, &x.Received, &x.Disputed, &x.Cancelled, &x.Stale); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// StaffMoveInput is money paid to a person or taken back from them.
type StaffMoveInput struct {
	UserID int64 `json:"user_id"`
	// RequestID: paying a borrowing or a claim (what it still may take)
	RequestID int64 `json:"request_id"`
	// ActionID: paying a bonus, or a fine handed in (§8.3, §8.4)
	ActionID int64  `json:"action_id"`
	Amount   int64  `json:"amount"`
	Way      string `json:"way"`
	Ref      string `json:"ref"`
	Note     string `json:"note"`
}

func mayPay(u *User, branchID int64) error {
	switch {
	case u.RoleIn(branchID) == "owner", u.Can(branchID, PermRequestPay):
		return nil
	case u.RoleIn(branchID) == "":
		return ErrNotFound
	}
	return Err(http.StatusForbidden, "FORBIDDEN", "you may not pay the staff")
}

// PayStaff pays a person (§7.4): a borrowing (staff_advance), a claim or
// what the store owes them (staff_pay). From the drawer, by transfer or out
// of the owner's pocket. One Idempotency-Key, one payment.
func (a *App) PayStaff(ctx context.Context, u *User, branchID int64, in StaffMoveInput, idemKey string, now time.Time) (*StaffMove, error) {
	return a.moveMoney(ctx, u, branchID, in, false, idemKey, now)
}

// ReceiveFromStaff takes money back from a person (staff_receive): a
// borrowing paid back, at most what they owe.
func (a *App) ReceiveFromStaff(ctx context.Context, u *User, branchID int64, in StaffMoveInput, idemKey string, now time.Time) (*StaffMove, error) {
	return a.moveMoney(ctx, u, branchID, in, true, idemKey, now)
}

func (a *App) moveMoney(ctx context.Context, u *User, branchID int64, in StaffMoveInput, receive bool, idemKey string, now time.Time) (*StaffMove, error) {
	if err := mayPay(u, branchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(idemKey) == "" {
		return nil, ErrValidation("a payment carries an Idempotency-Key")
	}
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much")
	}
	if !slices.Contains(moneyWays, in.Way) {
		return nil, ErrValidation("way is cash, bank or owner")
	}
	var err error
	if in.Ref, err = cleanText(in.Ref, 60, "the reference"); err != nil {
		return nil, err
	}
	if in.Note, err = cleanText(in.Note, 200, "the note"); err != nil {
		return nil, err
	}
	cur, err := branchCurrency(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var id int64
	// the request as sent: a retried transaction fills in who and the money
	// on copies (review 5b80f72 B05-8)
	sent := hashJSON([]any{in, receive})
	branchCur := cur
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		in, cur := in, branchCur
		scope := fmt.Sprintf("staff-money:%d", branchID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, sent, &id); err != nil || replayed {
			return err
		}
		kind := "pay"
		if in.ActionID != 0 {
			if in.RequestID != 0 {
				return ErrValidation("against a request or a fine or bonus, not both")
			}
			who, actCur, err := actionMoveCheck(ctx, tx, branchID, in.ActionID, receive, in.Amount)
			if err != nil {
				return err
			}
			// in the money it was written in, whatever the store's is now (W44)
			in.UserID, cur = who, actCur
		}
		if in.RequestID != 0 {
			if receive {
				return ErrValidation("money taken back is not against a request")
			}
			r, err := lockRequestRow(ctx, tx, in.RequestID)
			if err != nil {
				return err
			}
			if r.branchID != branchID || !moneyKind(r.kind) {
				return ErrNotFound
			}
			if r.status != "approved" {
				return ErrInvalidState("only an approved request is paid")
			}
			// in the money it was approved in, whatever the store's is now
			// (codex review 08d6ec0 H05, W44)
			cur = r.currency
			paid, err := paidAgainst(ctx, tx, r.id)
			if err != nil {
				return err
			}
			k, left := payAgainst(r, paid)
			if k == "" {
				return ErrInvalidState("nothing is paid on this request now")
			}
			if in.Amount > left {
				return errPayTooMuch(left)
			}
			in.UserID, kind = r.userID, k
		}
		// someone who left with money between them and the store is still
		// paid or pays back (§7.7, "离职未结")
		if role, err := roleOf(ctx, tx, branchID, in.UserID); err != nil {
			return err
		} else if role == "" {
			var book bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_accounts WHERE kind='staff_due' AND branch_id=$1
				AND staff_user_id=$2 AND currency=$3 AND balance <> 0)`, branchID, in.UserID, cur).Scan(&book); err != nil {
				return err
			}
			if !book {
				return ErrNotFound
			}
		}
		// the person's account first (BALANCE_CHECK.md §6)
		_, due, err := staffBook(ctx, tx, acctStaffDue, branchID, in.UserID, cur)
		if err != nil {
			return err
		}
		amount := -in.Amount
		jkind := "staff_" + kind
		switch {
		case receive:
			// a fine is handed in up to what is left of it, whatever else
			// is between them
			kind, jkind, amount = "receive", "staff_receive", in.Amount
			if in.ActionID == 0 && in.Amount > -due {
				return errNothingOwed(max(0, -due))
			}
		case in.RequestID == 0 && in.ActionID == 0 && in.Amount > due:
			// paying what the store owes them, no more
			return errPayTooMuch(max(0, due))
		}
		// the move's number first: its journal's key names it
		if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('staff_money_moves', 'id'))`).Scan(&id); err != nil {
			return err
		}
		jid, err := postStaff(ctx, tx, jkind, fmt.Sprintf("%s:%d", jkind, id), branchID, in.UserID, cur, wayAcct(in.Way), amount,
			Actor{Type: "staff", ID: u.ID}, in.Note, 0)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_money_moves (id, branch_id, user_id, request_id, kind, amount, currency, way, ref,
				note, by_user, idem_key, journal_id, created_at, action_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			id, branchID, in.UserID, nzID(in.RequestID), kind, in.Amount, cur, in.Way, in.Ref, in.Note, u.ID, scope+":"+idemKey, jid,
			now, nzID(in.ActionID)); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff."+kind,
			map[string]any{"move": id, "user": in.UserID, "amount": in.Amount, "way": in.Way}); err != nil {
			return err
		}
		if !receive {
			if err := pushMoney(ctx, tx, in.UserID, id, "sys.push.jc.paid", u.DisplayName, in.Amount, cur,
				"/work?tab=me&ledger=1"); err != nil {
				return err
			}
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return moveOf(ctx, a.DB, id)
}

func nzID(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

func moveOf(ctx context.Context, q Querier, id int64) (*StaffMove, error) {
	ms, err := staffMoves(ctx, q, `m.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	return &ms[0], nil
}

// pushMoney tells a person about money between them and the store: the
// title in their phone's language, the amount as the body.
func pushMoney(ctx context.Context, tx pgx.Tx, userID, moveID int64, key, name string, amount int64, currency, url string) error {
	msg := PushMessage{TitleKey: key, Body: fmtMoney(amount, currency), Tag: fmt.Sprintf("staff-money-%d", moveID), URL: url,
		Args: []string{"name", name}}
	return enqueue(ctx, tx, "push", pushJob{UserID: userID, Message: msg})
}

// AnswerMoney is the person saying they got money paid to them (§7.4), or
// not: then it goes back to whoever paid, to undo or look into.
func (a *App) AnswerMoney(ctx context.Context, u *User, moveID int64, got bool, now time.Time) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var userID, by, branchID, amount int64
		var kind, cur string
		var recv, disp, canc *time.Time
		err := tx.QueryRow(ctx, `SELECT user_id, by_user, branch_id, kind, amount, currency, received_at, disputed_at, cancelled_at
			FROM staff_money_moves WHERE id=$1 FOR UPDATE`, moveID).Scan(&userID, &by, &branchID, &kind, &amount, &cur, &recv, &disp, &canc)
		if isNoRows(err) || (err == nil && userID != u.ID) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if kind == "receive" || canc != nil || recv != nil {
			return ErrInvalidState("nothing to say about this one")
		}
		if got {
			_, err = tx.Exec(ctx, `UPDATE staff_money_moves SET received_at=$2, disputed_at=NULL WHERE id=$1`, moveID, now)
			return err
		}
		if disp != nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_money_moves SET disputed_at=$2 WHERE id=$1`, moveID, now); err != nil {
			return err
		}
		return pushMoney(ctx, tx, by, moveID, "sys.push.jc.not_received", u.DisplayName, amount, cur,
			fmt.Sprintf("/merchant/requests?tab=ledger&user=%d", userID))
	})
}

// CancelMove undoes money paid out that the person says they did not get
// (staff_reverse): their account and the store's side go back; cash comes
// back to the drawer at this moment.
func (a *App) CancelMove(ctx context.Context, u *User, branchID, moveID int64, now time.Time) error {
	if err := mayPay(u, branchID); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var userID, amount, jid int64
		var kind, cur, way string
		var recv, canc *time.Time
		err := tx.QueryRow(ctx, `SELECT user_id, kind, amount, currency, way, journal_id, received_at, cancelled_at FROM staff_money_moves
			WHERE id=$1 AND branch_id=$2 FOR UPDATE`, moveID, branchID).Scan(&userID, &kind, &amount, &cur, &way, &jid, &recv, &canc)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if canc != nil {
			return nil
		}
		if kind == "receive" || recv != nil {
			return ErrInvalidState("only money the person did not confirm can be undone")
		}
		rid, err := postStaff(ctx, tx, "staff_reverse", fmt.Sprintf("staff_reverse:move:%d", moveID), branchID, userID, cur,
			wayAcct(way), amount, Actor{Type: "staff", ID: u.ID}, "not received", jid)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_money_moves SET cancelled_at=$2, cancel_journal=$3, cancelled_by=$4 WHERE id=$1`,
			moveID, now, rid, u.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.cancel", map[string]any{"move": moveID})
	})
}

// ---- the accounts ----

// LedgerLine is a person's account at a store (§7.5).
type LedgerLine struct {
	UserID   int64  `json:"user_id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Gone     bool   `json:"gone"`
	Currency string `json:"currency"`
	// Due: + the store owes them, − they owe the store
	Due int64 `json:"due"`
	// ToPay: approved borrowings not paid out yet, and what the store owes
	// them (claims)
	ToPay int64 `json:"to_pay"`
	// Unconfirmed: paid out, the person has not said they got it; Disputed:
	// they said they did not
	Unconfirmed int64 `json:"unconfirmed"`
	Disputed    int   `json:"disputed"`
}

// LedgerEntry is one change to a person's account.
type LedgerEntry struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	Amount    int64     `json:"amount"`
	Balance   int64     `json:"balance"`
	RequestNo string    `json:"request_no"`
	Way       string    `json:"way"`
	MoveID    *int64    `json:"move_id"`
	Note      string    `json:"note"`
}

// StaffLedger is a store's accounts with its staff.
type StaffLedger struct {
	Currency string       `json:"currency"`
	Lines    []LedgerLine `json:"lines"`
	// Owed: what the staff owe the store in all; Owing: what it owes them
	Owed  int64 `json:"owed"`
	Owing int64 `json:"owing"`
	// CanPay: the reader may pay and take back
	CanPay bool `json:"can_pay"`
}

func mayLedger(u *User, branchID int64) error {
	switch {
	case u.RoleIn(branchID) == "owner", u.Can(branchID, PermStaffMoney):
		return nil
	case u.RoleIn(branchID) == "":
		return ErrNotFound
	}
	return Err(http.StatusForbidden, "FORBIDDEN", "you may not see the staff's accounts")
}

// StaffLedgerOf is a store's accounts with its staff: everyone working
// there, and anyone gone who still has a balance.
// staffGoneSQL says a person has left the store (u: users, ubr: their role
// here), the same in the list and on their own page (review 5b80f72 B05-15).
const staffGoneSQL = `(ubr.user_id IS NULL OR NOT u.active OR u.deleted_at IS NOT NULL)`

func (a *App) StaffLedgerOf(ctx context.Context, u *User, branchID int64) (*StaffLedger, error) {
	if err := mayLedger(u, branchID); err != nil {
		return nil, err
	}
	cur, err := branchCurrency(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &StaffLedger{Currency: cur, Lines: []LedgerLine{}, CanPay: mayPay(u, branchID) == nil}
	err = rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, COALESCE(ubr.role, ''), `+staffGoneSQL+`,
			COALESCE(w.balance, 0),
			COALESCE((SELECT sum(r.amount - COALESCE((SELECT sum(m.amount) FROM staff_money_moves m WHERE m.request_id = r.id
				AND m.kind IN ('advance', 'pay') AND m.cancelled_at IS NULL), 0)) FROM staff_requests r
				WHERE r.branch_id = $1 AND r.user_id = u.id AND r.status = 'approved' AND (r.kind = 'advance'
					OR (r.kind = 'purchase' AND r.settle IS NULL AND r.detail->'purchase'->>'how' = 'advance'))), 0),
			COALESCE((SELECT sum(m.amount) FROM staff_money_moves m WHERE m.branch_id = $1 AND m.user_id = u.id
				AND m.kind <> 'receive' AND m.received_at IS NULL AND m.cancelled_at IS NULL), 0),
			(SELECT count(*) FROM staff_money_moves m WHERE m.branch_id = $1 AND m.user_id = u.id AND m.disputed_at IS NOT NULL
				AND m.cancelled_at IS NULL)
		FROM users u LEFT JOIN user_branch_roles ubr ON ubr.user_id = u.id AND ubr.branch_id = $1
		LEFT JOIN wallet_accounts w ON w.kind = 'staff_due' AND w.branch_id = $1 AND w.staff_user_id = u.id AND w.currency = $2
		WHERE (ubr.user_id IS NOT NULL AND ubr.role <> 'owner') OR COALESCE(w.balance, 0) <> 0
		ORDER BY u.display_name, u.id`, []any{branchID, cur}, func(r pgx.Rows) error {
		x := LedgerLine{Currency: cur}
		if err := r.Scan(&x.UserID, &x.Name, &x.Role, &x.Gone, &x.Due, &x.ToPay, &x.Unconfirmed, &x.Disputed); err != nil {
			return err
		}
		x.ToPay += max(0, x.Due)
		if x.Due < 0 {
			out.Owed -= x.Due
		} else {
			out.Owing += x.Due
		}
		out.Lines = append(out.Lines, x)
		return nil
	})
	return out, err
}

// LedgerOfPerson is one person's account at a store: every change, the
// money moved, what is still to be paid.
type LedgerOfPerson struct {
	LedgerLine
	Entries []LedgerEntry  `json:"entries"`
	Moves   []StaffMove    `json:"moves"`
	Open    []StaffRequest `json:"open"`
}

// StaffLedgerPerson reads one person's account at a store for the office.
func (a *App) StaffLedgerPerson(ctx context.Context, u *User, branchID, userID int64, now time.Time) (*LedgerOfPerson, error) {
	if err := mayLedger(u, branchID); err != nil {
		return nil, err
	}
	// someone of this store: working here, or with money or requests here
	// once; anyone else's name is not this store's to read (codex review
	// 08d6ec0 M19)
	var ours bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2)
		OR EXISTS (SELECT 1 FROM wallet_accounts WHERE kind='staff_due' AND branch_id=$1 AND staff_user_id=$2)
		OR EXISTS (SELECT 1 FROM staff_requests WHERE branch_id=$1 AND user_id=$2)`, branchID, userID).Scan(&ours); err != nil {
		return nil, err
	} else if !ours {
		return nil, ErrNotFound
	}
	return a.ledgerOf(ctx, u, branchID, userID, now)
}

// MyLedger is the person's own account at the store (the workbench's
// "我的往来").
func (a *App) MyLedger(ctx context.Context, u *User, branchID int64, now time.Time) (*LedgerOfPerson, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	return a.ledgerOf(ctx, u, branchID, u.ID, now)
}

func (a *App) ledgerOf(ctx context.Context, u *User, branchID, userID int64, now time.Time) (*LedgerOfPerson, error) {
	cur, err := branchCurrency(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &LedgerOfPerson{LedgerLine: LedgerLine{UserID: userID, Currency: cur}, Entries: []LedgerEntry{}, Open: []StaffRequest{}}
	if err := a.DB.QueryRow(ctx, `SELECT u.display_name, COALESCE(ubr.role, ''), `+staffGoneSQL+`
		FROM users u LEFT JOIN user_branch_roles ubr ON ubr.user_id = u.id AND ubr.branch_id = $1 WHERE u.id = $2`, branchID, userID).
		Scan(&out.Name, &out.Role, &out.Gone); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if out.Due, err = staffDue(ctx, a.DB, branchID, userID, cur); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT j.created_at, j.kind, p.amount, p.balance_after, j.note,
			COALESCE(m.id, c.id), COALESCE(m.way, c.way, ''),
			COALESCE((SELECT `+rqNoSQL("r")+` FROM staff_requests r
				WHERE r.id = COALESCE(m.request_id, c.request_id) OR r.journal_id = j.id LIMIT 1),
				(SELECT CASE x.kind WHEN 'fine' THEN 'FK-' ELSE 'JL-' END || lpad(x.no::text, greatest(4, length(x.no::text)), '0') FROM staff_actions x
				WHERE x.id = COALESCE(m.action_id, c.action_id) OR x.journal_id = j.id OR x.reverse_journal = j.id LIMIT 1), '')
		FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id JOIN wallet_journals j ON j.id = p.journal_id
		LEFT JOIN staff_money_moves m ON m.journal_id = j.id LEFT JOIN staff_money_moves c ON c.cancel_journal = j.id
		WHERE w.kind = 'staff_due' AND w.branch_id = $1 AND w.staff_user_id = $2 AND w.currency = $3
		ORDER BY p.seq DESC LIMIT 200`, []any{branchID, userID, cur}, func(r pgx.Rows) error {
		var e LedgerEntry
		if err := r.Scan(&e.At, &e.Kind, &e.Amount, &e.Balance, &e.Note, &e.MoveID, &e.Way, &e.RequestNo); err != nil {
			return err
		}
		out.Entries = append(out.Entries, e)
		return nil
	}); err != nil {
		return nil, err
	}
	if out.Moves, err = staffMoves(ctx, a.DB, `m.branch_id = $1 AND m.user_id = $2`, branchID, userID); err != nil {
		return nil, err
	}
	for _, m := range out.Moves {
		if m.Kind != "receive" && m.Received == nil && m.Cancelled == nil {
			out.Unconfirmed += m.Amount
			if m.Disputed != nil {
				out.Disputed++
			}
		}
	}
	var rows []*requestRow
	if err := rowsEach(ctx, a.DB, `SELECT `+requestCols+` FROM staff_requests r WHERE r.branch_id=$1 AND r.user_id=$2
		AND r.kind IN ('advance', 'expense', 'purchase') AND r.status = 'approved' ORDER BY r.id`, []any{branchID, userID}, func(row pgx.Rows) error {
		x, err := scanRequestRow(row)
		if err != nil {
			return err
		}
		rows = append(rows, x)
		return nil
	}); err != nil {
		return nil, err
	}
	views, err := a.viewRequests(ctx, a.DB, u, rows, "", now, false)
	if err != nil {
		return nil, err
	}
	out.ToPay = max(0, out.Due)
	for i, r := range rows {
		paid, err := paidAgainst(ctx, a.DB, r.id)
		if err != nil {
			return nil, err
		}
		may, left := requestToPay(r, paid, out.Due)
		if k, _ := payAgainst(r, paid); k == "advance" {
			out.ToPay += left
		}
		if left > 0 {
			v := views[i]
			v.Money = &RequestMoney{Currency: cur, Asked: r.amount, Approved: r.amount, Paid: paid, MayPay: may, ToPay: left, Due: out.Due,
				Moves: []StaffMove{}}
			v.CanPay = mayPay(u, branchID) == nil
			out.Open = append(out.Open, *v)
		}
	}
	return out, nil
}
