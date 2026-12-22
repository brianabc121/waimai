package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Buying for the store (docs/STAFF_REQUEST_DESIGN.md §7.3): a purchase is
// asked with a budget and how it is paid — the store gives the money first
// (advance), the person pays and claims it back (self), or the store pays the
// supplier itself (supplier). Approved, it is bought; the person hands in the
// receipts and it is settled: what was spent becomes the store's cost and
// the person's account (staff_expense), so money given first comes back or is
// made up through the account (§7.5, "多退少补"). Spending more than the store's
// percentage over the budget, the approver looks again first. Paid to the
// supplier, nothing goes through the person or the books: only the drawer's
// cash counts (P7).

var purchaseWays = []string{"advance", "self", "supplier"}

// PurchaseAsk is a purchase as asked: the budget, how it is paid, where.
type PurchaseAsk struct {
	Amount int64  `json:"amount"`
	How    string `json:"how"`
	Vendor string `json:"vendor"`
}

// SupplierPay is money the store paid a supplier for a purchase.
type SupplierPay struct {
	ID        int64      `json:"id"`
	RequestID int64      `json:"request_id"`
	Amount    int64      `json:"amount"`
	Currency  string     `json:"currency"`
	Way       string     `json:"way"`
	Vendor    string     `json:"vendor"`
	Ref       string     `json:"ref"`
	Note      string     `json:"note"`
	By        string     `json:"by"`
	At        time.Time  `json:"at"`
	Cancelled *time.Time `json:"cancelled_at"`
}

// PurchaseView is where a purchase stands.
type PurchaseView struct {
	How    string `json:"how"`
	Vendor string `json:"vendor"`
	Budget int64  `json:"budget"`
	// Over: the store's percentage; Line: the most that may be spent
	// without the approver looking again
	Over int   `json:"over"`
	Line int64 `json:"line"`
	// Settle: "" (approved, being bought), check (spent over the line, with
	// the approver), done; Spent: what it came to
	Settle string     `json:"settle"`
	Spent  *int64     `json:"spent"`
	DoneAt *time.Time `json:"done_at"`
	// Advanced: given to the person before buying, not undone
	Advanced int64 `json:"advanced"`
	// paid to the supplier (not undone), and what may still be
	Supplier     []SupplierPay `json:"supplier"`
	SupplierPaid int64         `json:"supplier_paid"`
	SupplierLeft int64         `json:"supplier_left"`
	MaySupplier  bool          `json:"may_supplier"`
	// MayCallOff: approved and nothing moved yet; CanSettle: the person
	// hands in the receipts (or says it came); CanCheck: the approver looks
	MayCallOff bool `json:"may_call_off"`
	CanSettle  bool `json:"can_settle"`
	CanCheck   bool `json:"can_check"`
}

// purchaseLine is the most a purchase may come to without another look.
func purchaseLine(budget int64, over int) int64 {
	return budget + budget*int64(over)/100
}

func purchaseHow(r *requestRow) string {
	if r.detail.Purchase == nil {
		return ""
	}
	return r.detail.Purchase.How
}

// checkPurchase reads a purchase as asked: what (the title), the budget,
// how it is paid.
func checkPurchase(in *RequestInput) error {
	if in.Title == "" {
		return ErrValidation("say what to buy")
	}
	p := in.Purchase
	if p == nil || p.Amount <= 0 || p.Amount > moneyMax {
		return ErrValidation("say about how much it costs")
	}
	if !slices.Contains(purchaseWays, p.How) {
		return ErrValidation("how is advance, self or supplier")
	}
	var err error
	p.Vendor, err = cleanText(p.Vendor, 60, "the shop")
	return err
}

// ownerLineStep is a manager's approval of a claim or a purchase above the
// store's line (§5.3, "超 ₱1,000 店主再批"): handed on to the owner (false).
// The owner and whoever may see the staff's accounts decide it themselves.
func ownerLineStep(ctx context.Context, tx pgx.Tx, r *requestRow, by *User, amount int64, note string, now time.Time) (bool, error) {
	s, err := requestSettings(ctx, tx, r.branchID)
	if err != nil {
		return false, err
	}
	line := int64(defaultOwnerOver)
	if s.OwnerOver != nil {
		line = *s.OwnerOver
	}
	if r.approver == "owner" || by.RoleIn(r.branchID) == "owner" || by.Can(r.branchID, PermStaffMoney) || amount <= line {
		return true, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_requests SET approver='owner', amount=$2, updated_at=$3 WHERE id=$1`, r.id, amount, now); err != nil {
		return false, err
	}
	if err := addStep(ctx, tx, r.id, &by.ID, "approve", note); err != nil {
		return false, err
	}
	owners, err := requestApprovers(ctx, tx, r.branchID, r.userID, true)
	if err != nil {
		return false, err
	}
	who, err := userName(ctx, tx, r.userID)
	if err != nil {
		return false, err
	}
	return false, pushRequest(ctx, tx, owners, r, "sys.push.rq.forward", who, note, true)
}

// purchaseMoved: money was given for it or paid to its supplier (not undone).
func purchaseMoved(ctx context.Context, q Querier, requestID int64) (bool, error) {
	var moved bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_money_moves WHERE request_id=$1 AND cancelled_at IS NULL)
		OR EXISTS (SELECT 1 FROM staff_supplier_pays WHERE request_id=$1 AND cancelled_at IS NULL)`, requestID).Scan(&moved)
	return moved, err
}

// payAgainst is the kind of money paid against an approved request now and
// the most it may be: a borrowing all of it (advance); a claim what was
// approved (pay); a purchase given first, the budget before it is settled
// (advance), and, settled, what was spent less what was given (pay).
func payAgainst(r *requestRow, paid int64) (string, int64) {
	switch r.kind {
	case "advance":
		return "advance", max(0, r.amount-paid)
	case "expense":
		return "pay", max(0, r.amount-paid)
	case "purchase":
		how := purchaseHow(r)
		switch {
		case r.settle == "" && how == "advance":
			return "advance", max(0, r.amount-paid)
		case r.settle == "done" && how != "supplier" && r.spent != nil:
			return "pay", max(0, *r.spent-paid)
		}
	}
	return "", 0
}

// requestToPay is the most that may still be paid against an approved
// request and what is to be: money given first all of it; what the store
// owes for a claim or a purchase no more than it owes the person now (what
// they owe it goes first, §7.2 "冲借款").
func requestToPay(r *requestRow, paid, due int64) (int64, int64) {
	kind, may := payAgainst(r, paid)
	if kind == "pay" {
		return may, min(may, max(0, due))
	}
	return may, may
}

func supplierPays(ctx context.Context, q Querier, where string, args ...any) ([]SupplierPay, error) {
	out := []SupplierPay{}
	err := rowsEach(ctx, q, `SELECT s.id, s.request_id, s.amount, s.currency, s.way, s.vendor, s.ref, s.note, COALESCE(u.display_name, ''),
			s.created_at, s.cancelled_at
		FROM staff_supplier_pays s LEFT JOIN users u ON u.id = s.by_user WHERE `+where+` ORDER BY s.id DESC LIMIT 100`, args,
		func(r pgx.Rows) error {
			var x SupplierPay
			if err := r.Scan(&x.ID, &x.RequestID, &x.Amount, &x.Currency, &x.Way, &x.Vendor, &x.Ref, &x.Note, &x.By, &x.At,
				&x.Cancelled); err != nil {
				return err
			}
			out = append(out, x)
			return nil
		})
	return out, err
}

// purchaseView is where a purchase stands, for its reader.
func (a *App) purchaseView(ctx context.Context, q Querier, u *User, r *requestRow, m *RequestMoney, role string,
	now time.Time) (*PurchaseView, error) {
	s, err := requestSettings(ctx, q, r.branchID)
	if err != nil {
		return nil, err
	}
	v := &PurchaseView{How: purchaseHow(r), Budget: r.amount, Over: s.PurchaseOver, Line: purchaseLine(r.amount, s.PurchaseOver),
		Settle: r.settle, Spent: r.spent, DoneAt: r.doneAt, Supplier: []SupplierPay{}}
	if r.detail.Purchase != nil {
		v.Vendor = r.detail.Purchase.Vendor
	}
	for _, x := range m.Moves {
		if x.Kind == "advance" && x.Cancelled == nil {
			v.Advanced += x.Amount
		}
	}
	if v.How == "supplier" {
		if v.Supplier, err = supplierPays(ctx, q, `s.request_id = $1`, r.id); err != nil {
			return nil, err
		}
		for _, x := range v.Supplier {
			if x.Cancelled == nil {
				v.SupplierPaid += x.Amount
			}
		}
		v.SupplierLeft = max(0, v.Line-v.SupplierPaid)
		v.MaySupplier = r.status == "approved" && v.SupplierLeft > 0
	}
	approved := r.status == "approved"
	v.MayCallOff = approved && r.settle == "" && v.Advanced == 0 && v.SupplierPaid == 0
	v.CanSettle = approved && r.settle == "" && u.ID == r.userID
	v.CanCheck = approved && r.settle == "check" && mayDecide(u, r, role)
	return v, nil
}

// SavePurchaseReceipts keeps the receipts of a purchase bought (the photos
// follow, one by one); none: nothing was bought.
func (a *App) SavePurchaseReceipts(ctx context.Context, u *User, id int64, in ExpenseAsk, now time.Time) (*StaffRequest, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if r.kind != "purchase" || r.status != "approved" || r.settle != "" {
			return ErrInvalidState("the receipts are handed in once, while it is being bought")
		}
		if purchaseHow(r) == "supplier" {
			return ErrInvalidState("the store pays the supplier: no receipts of yours")
		}
		b, err := loadRqBranch(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		if len(in.Receipts) > 0 {
			if _, err := checkExpense(b, &in, now); err != nil {
				return err
			}
		}
		_, err = saveReceipts(ctx, tx, b.id, r.id, in.Receipts)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.RequestOf(ctx, u, id, "", now)
}

// saveReceipts keeps a request's receipts as sent: the ones not sent go,
// the ones kept are looked at afresh. It answers their sum.
func saveReceipts(ctx context.Context, tx pgx.Tx, branchID, id int64, receipts []ReceiptIn) (int64, error) {
	keep := []int64{}
	for _, x := range receipts {
		if x.ID != 0 {
			keep = append(keep, x.ID)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM staff_receipts WHERE request_id=$1 AND NOT (id = ANY($2))`, id, keep); err != nil {
		return 0, err
	}
	var sum int64
	for i, x := range receipts {
		sum += x.Amount
		if x.ID != 0 {
			tag, err := tx.Exec(ctx, `UPDATE staff_receipts SET sort=$3, amount=$4, day=$5, vendor=$6, category=$7, ok=NULL, note=''
				WHERE id=$2 AND request_id=$1`, id, x.ID, i, x.Amount, x.Day, x.Vendor, x.Category)
			if err != nil {
				return 0, err
			}
			if tag.RowsAffected() == 0 {
				return 0, ErrValidation("a receipt of another request")
			}
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_receipts (request_id, branch_id, sort, amount, day, vendor, category)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, branchID, i, x.Amount, x.Day, x.Vendor, x.Category); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// SettlePurchase is the person handing in a purchase: the receipts (with
// their photos) of what they bought, or — the store paying the supplier —
// that it came. Within the line it is settled at once; over it, the
// approver looks first.
func (a *App) SettlePurchase(ctx context.Context, u *User, id int64, now time.Time) (*StaffRequest, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockMine(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if r.kind != "purchase" || r.status != "approved" || r.settle != "" {
			return ErrInvalidState("this purchase is not being bought")
		}
		if purchaseHow(r) == "supplier" {
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET settle='done', done_at=$2, updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
				return err
			}
			return addStep(ctx, tx, r.id, &u.ID, "settle", "")
		}
		var n int
		var sum int64
		var missing bool
		if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0), COALESCE(bool_or(image IS NULL AND object IS NULL), false)
			FROM staff_receipts WHERE request_id=$1`, r.id).Scan(&n, &sum, &missing); err != nil {
			return err
		}
		if missing {
			return errPhotoMissing
		}
		if n == 0 && purchaseHow(r) == "self" {
			return ErrValidation("hand in the receipts of what you bought")
		}
		s, err := requestSettings(ctx, tx, r.branchID)
		if err != nil {
			return err
		}
		if err := addStep(ctx, tx, r.id, &u.ID, "settle", ""); err != nil {
			return err
		}
		if sum > purchaseLine(r.amount, s.PurchaseOver) {
			// over the line: the approver looks first
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET settle='check', spent=$2, updated_at=$3 WHERE id=$1`, r.id, sum, now); err != nil {
				return err
			}
			who, err := requestApprovers(ctx, tx, r.branchID, r.userID, r.approver == "owner")
			if err != nil {
				return err
			}
			return pushRequest(ctx, tx, who, r, "sys.push.rq.check", u.DisplayName, fmtMoney(sum, r.currency), true)
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_receipts SET ok=true WHERE request_id=$1`, r.id); err != nil {
			return err
		}
		return finishPurchase(ctx, tx, r, sum, Actor{Type: "staff", ID: u.ID}, now)
	})
	if err != nil {
		return nil, err
	}
	return a.RequestOf(ctx, u, id, "", now)
}

// finishPurchase settles a purchase at what was spent: the store's cost,
// on the person's account (staff_expense; nothing when nothing was spent).
func finishPurchase(ctx context.Context, tx pgx.Tx, r *requestRow, spent int64, actor Actor, now time.Time) error {
	var jid *int64
	if spent > 0 {
		id, err := postStaff(ctx, tx, "staff_expense", fmt.Sprintf("staff_expense:%d", r.id), r.branchID, r.userID, r.currency,
			acctStaffCost, spent, actor, "", 0)
		if err != nil {
			return err
		}
		jid = &id
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_requests SET settle='done', spent=$2, done_at=$3, journal_id=$4, updated_at=$3 WHERE id=$1`,
		r.id, spent, now, jid); err != nil {
		return err
	}
	r.settle, r.spent = "done", &spent
	var by *int64
	if actor.Type == "staff" {
		by = &actor.ID
	}
	return addStep(ctx, tx, r.id, by, "settled", "")
}

// CheckPurchase is the approver's look at a purchase that came to more than
// the line: the word on each receipt (refused ones need a reason), then
// settled at what is approved; or returned to the person to put right.
func (a *App) CheckPurchase(ctx context.Context, u *User, branchID, id int64, in DecideInput, now time.Time) (*StaffRequest, error) {
	if in.Action != "approve" && in.Action != "return" {
		return nil, ErrValidation("action is approve or return")
	}
	note, err := cleanText(in.Note, rqNoteMax, "the note")
	if err != nil {
		return nil, err
	}
	if in.Action == "return" && note == "" {
		return nil, ErrValidation("say what is missing")
	}
	// The button's Idempotency-Key (in.IdemKey): settled once, and pressed
	// again because the answer was lost it is answered with the purchase as
	// it is, not "its state changed" (review 21f1e0c F08+F09a+F09b-13; the
	// journal itself was written once either way, by its own key).
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("rq_settle:%d", id), in.IdemKey, in, func() error {
			r, err := lockRequestRow(ctx, tx, id)
			if err != nil {
				return err
			}
			if r.branchID != branchID || r.kind != "purchase" {
				return ErrNotFound
			}
			role, err := roleOf(ctx, tx, r.branchID, r.userID)
			if err != nil {
				return err
			}
			if r.userID == u.ID || !mayDecide(u, r, role) {
				return errRqDecide
			}
			if r.status != "approved" || r.settle != "check" {
				return ErrInvalidState("this purchase does not wait for a look")
			}
			if in.Action == "return" {
				if _, err := tx.Exec(ctx, `UPDATE staff_requests SET settle=NULL, spent=NULL, updated_at=$2 WHERE id=$1`, r.id, now); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE staff_receipts SET ok=NULL, note='' WHERE request_id=$1`, r.id); err != nil {
					return err
				}
				if err := addStep(ctx, tx, r.id, &u.ID, "return", note); err != nil {
					return err
				}
				return pushRequest(ctx, tx, []int64{r.userID}, r, "sys.push.rq.returned", u.DisplayName, note, false)
			}
			sum, err := decideReceiptsAllowNone(ctx, tx, r, in.Receipts, true)
			if err != nil {
				return err
			}
			if err := finishPurchase(ctx, tx, r, sum, Actor{Type: "staff", ID: u.ID}, now); err != nil {
				return err
			}
			if err := addStep(ctx, tx, r.id, &u.ID, "approve", note); err != nil {
				return err
			}
			return pushRequest(ctx, tx, []int64{r.userID}, r, "sys.push.rq.settled", u.DisplayName, fmtMoney(sum, r.currency), false)
		})
	})
	if err != nil {
		return nil, err
	}
	return a.RequestOf(ctx, u, id, "", now)
}

// SupplierPayInput is money the store pays a purchase's supplier.
type SupplierPayInput struct {
	RequestID int64  `json:"request_id"`
	Amount    int64  `json:"amount"`
	Way       string `json:"way"`
	Vendor    string `json:"vendor"`
	Ref       string `json:"ref"`
	Note      string `json:"note"`
}

// PaySupplier pays a purchase's supplier for the store (§7.4): from the
// drawer, by transfer or from the owner's pocket; up to the purchase's line.
// Not through the person and not in the books; the drawer's cash counts in
// the reconciliation (P7). One Idempotency-Key, one payment.
func (a *App) PaySupplier(ctx context.Context, u *User, branchID int64, in SupplierPayInput, idemKey string, now time.Time) (*SupplierPay, error) {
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
	for _, f := range []struct {
		v    *string
		n    int
		what string
	}{{&in.Vendor, 60, "the supplier"}, {&in.Ref, 60, "the reference"}, {&in.Note, 200, "the note"}} {
		if *f.v, err = cleanText(*f.v, f.n, f.what); err != nil {
			return nil, err
		}
	}
	var id int64
	sent := hashJSON(in) // as sent: a retried transaction fills in the supplier on a copy (B05-8)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		in := in
		scope := fmt.Sprintf("staff-supplier:%d", branchID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, sent, &id); err != nil || replayed {
			return err
		}
		r, err := lockRequestRow(ctx, tx, in.RequestID)
		if err != nil {
			return err
		}
		if r.branchID != branchID || r.kind != "purchase" || purchaseHow(r) != "supplier" {
			return ErrNotFound
		}
		if r.status != "approved" {
			return ErrInvalidState("only an approved purchase is paid")
		}
		s, err := requestSettings(ctx, tx, branchID)
		if err != nil {
			return err
		}
		var paid int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM staff_supplier_pays WHERE request_id=$1 AND cancelled_at IS NULL`,
			r.id).Scan(&paid); err != nil {
			return err
		}
		if left := purchaseLine(r.amount, s.PurchaseOver) - paid; in.Amount > left {
			return errPayTooMuch(max(0, left))
		}
		if in.Vendor == "" && r.detail.Purchase != nil {
			in.Vendor = r.detail.Purchase.Vendor
		}
		if err := tx.QueryRow(ctx, `INSERT INTO staff_supplier_pays (branch_id, request_id, amount, currency, way, vendor, ref, note, by_user,
				idem_key, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			branchID, r.id, in.Amount, r.currency, in.Way, in.Vendor, in.Ref, in.Note, u.ID, scope+":"+idemKey, now).Scan(&id); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.supplier",
			map[string]any{"pay": id, "request": r.id, "amount": in.Amount, "way": in.Way}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	ps, err := supplierPays(ctx, a.DB, `s.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	return &ps[0], nil
}

// CancelSupplierPay undoes a payment to a supplier written down by mistake:
// cash comes back to the drawer at this moment (P7).
func (a *App) CancelSupplierPay(ctx context.Context, u *User, branchID, payID int64, now time.Time) error {
	if err := mayPay(u, branchID); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var requestID int64
		var canc *time.Time
		err := tx.QueryRow(ctx, `SELECT request_id, cancelled_at FROM staff_supplier_pays WHERE id=$1 AND branch_id=$2 FOR UPDATE`,
			payID, branchID).Scan(&requestID, &canc)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil || canc != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_supplier_pays SET cancelled_at=$2, cancelled_by=$3 WHERE id=$1`, payID, now, u.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.supplier_cancel",
			map[string]any{"pay": payID, "request": requestID})
	})
}
