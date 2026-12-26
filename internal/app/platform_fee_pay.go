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

// Paying the platform's fees (docs/PLATFORM_FEE_DESIGN.md §4.7, §13.2;
// rules W65–W67 of docs/BALANCE_CHECK.md). There is no payment online: a
// merchant transfers what it owes to one of the platform's accounts and
// says so with a photo; an administrator confirms what arrived, and only
// then is it booked (fee_pay). The platform may also write a receipt itself,
// take off part of what is owed (fee_waive), correct a mistake (fee_adjust)
// and pay back what a merchant paid ahead (fee_refund), each with its
// reason and a line in the platform's log. Paying more than is owed leaves
// the merchant paid ahead: the next fees come out of that.

// ---- where the platform is paid ----

// FeePayAccount is one way to pay the platform in a country.
type FeePayAccount struct {
	ID        int64  `json:"id"`
	Country   string `json:"country"`
	Currency  string `json:"currency"`
	Title     string `json:"title"`
	Holder    string `json:"holder"`
	AccountNo string `json:"account_no"`
	Note      string `json:"note"`
	QR        bool   `json:"qr"`
	Active    bool   `json:"active"`
	Sort      int    `json:"sort"`
}

// FeePayAccountInput is what the platform writes of one. QRFile nil keeps
// the picture as it is, 0 takes it away.
type FeePayAccountInput struct {
	Country   string `json:"country"`
	Title     string `json:"title"`
	Holder    string `json:"holder"`
	AccountNo string `json:"account_no"`
	Note      string `json:"note"`
	QRFile    *int64 `json:"qr_file"`
	Active    bool   `json:"active"`
	Sort      int    `json:"sort"`
}

const feePayAccountCols = `a.id, a.country, a.currency, a.title, a.holder, a.account_no, a.note, a.qr_file IS NOT NULL, a.active, a.sort`

func scanFeePayAccount(r pgx.Row) (*FeePayAccount, error) {
	var a FeePayAccount
	err := r.Scan(&a.ID, &a.Country, &a.Currency, &a.Title, &a.Holder, &a.AccountNo, &a.Note, &a.QR, &a.Active, &a.Sort)
	return &a, err
}

func (a *App) listFeePayAccounts(ctx context.Context, where string, args ...any) ([]*FeePayAccount, error) {
	out := []*FeePayAccount{}
	err := rowsEach(ctx, a.DB, `SELECT `+feePayAccountCols+` FROM fee_pay_accounts a WHERE `+where+`
		ORDER BY a.country, NOT a.active, a.sort, a.id`, args, func(r pgx.Rows) error {
		x, err := scanFeePayAccount(r)
		if err == nil {
			out = append(out, x)
		}
		return err
	})
	return out, err
}

// AdminFeePayAccounts lists every way to pay the platform.
func (a *App) AdminFeePayAccounts(ctx context.Context) ([]*FeePayAccount, error) {
	return a.listFeePayAccounts(ctx, `true`)
}

// FeePayAccounts lists the ways a store's merchant can pay a book of a
// currency ("": the store's own).
func (a *App) FeePayAccounts(ctx context.Context, branchID int64, currency string) ([]*FeePayAccount, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if currency == "" {
		currency = b.Currency
	}
	return a.listFeePayAccounts(ctx, `a.active AND a.currency = $1`, currency)
}

// SaveFeePayAccount writes one way to pay the platform (id 0: a new one).
func (a *App) SaveFeePayAccount(ctx context.Context, actor AdminActor, id int64, in FeePayAccountInput) (*FeePayAccount, error) {
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.Title, in.Holder, in.AccountNo, in.Note = strings.TrimSpace(in.Title), strings.TrimSpace(in.Holder),
		strings.TrimSpace(in.AccountNo), strings.TrimSpace(in.Note)
	cur := CurrencyOf(in.Country)
	if cur == "" {
		return nil, ErrValidation("country must be a country stores are in")
	}
	if n := len([]rune(in.Title)); n < 1 || n > 60 {
		return nil, ErrValidation("say what the way to pay is called, in at most 60 characters")
	}
	if len([]rune(in.Holder)) > 100 || len([]rune(in.AccountNo)) > 100 || len([]rune(in.Note)) > 300 {
		return nil, ErrValidation("the holder and the number are at most 100 characters, the note 300")
	}
	if in.AccountNo == "" && (in.QRFile == nil && id == 0 || in.QRFile != nil && *in.QRFile == 0) {
		return nil, ErrValidation("give the account's number or a picture of its code")
	}
	if in.Sort < 0 || in.Sort > 9999 {
		return nil, ErrValidation("the order is between 0 and 9999")
	}
	var out *FeePayAccount
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.QRFile != nil && *in.QRFile != 0 {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fee_files WHERE id = $1 AND kind = 'qr')`, *in.QRFile).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("no such picture")
			}
		}
		if id == 0 {
			var qr *int64
			if in.QRFile != nil && *in.QRFile != 0 {
				qr = in.QRFile
			}
			if err := tx.QueryRow(ctx, `INSERT INTO fee_pay_accounts (country, currency, title, holder, account_no, note, qr_file, active,
				sort, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, in.Country, cur, in.Title, in.Holder, in.AccountNo,
				in.Note, qr, in.Active, in.Sort, actor.ID).Scan(&id); err != nil {
				return wrap("save pay account", err)
			}
		} else {
			// a payment keeps the name of the way it was sent by, so an
			// account may change; its country stays (the payments sent to it
			// are in that country's money)
			tag, err := tx.Exec(ctx, `UPDATE fee_pay_accounts SET title=$2, holder=$3, account_no=$4, note=$5, active=$6, sort=$7,
				qr_file = CASE WHEN $8::bigint IS NULL THEN qr_file WHEN $8 = 0 THEN NULL ELSE $8 END, updated_at = now()
				WHERE id=$1 AND country=$9`, id, in.Title, in.Holder, in.AccountNo, in.Note, in.Active, in.Sort, in.QRFile, in.Country)
			if err != nil {
				return wrap("save pay account", err)
			}
			if tag.RowsAffected() == 0 {
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fee_pay_accounts WHERE id=$1)`, id).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return ErrNotFound
				}
				return ErrValidation("an account keeps its country: add another for another country")
			}
			var bare bool
			if err := tx.QueryRow(ctx, `SELECT account_no = '' AND qr_file IS NULL FROM fee_pay_accounts WHERE id=$1`, id).Scan(&bare); err != nil {
				return err
			}
			if bare {
				return ErrValidation("give the account's number or a picture of its code")
			}
		}
		if err := adminAudit(ctx, tx, actor, "fee_pay_account.saved", "fee_pay_account", id, in); err != nil {
			return err
		}
		var err error
		out, err = scanFeePayAccount(tx.QueryRow(ctx, `SELECT `+feePayAccountCols+` FROM fee_pay_accounts a WHERE a.id=$1`, id))
		return err
	})
	return out, err
}

// AddFeeFile keeps a picture: a payment's proof (of the store's merchant)
// or a pay account's code (the platform's, branchID 0).
func (a *App) AddFeeFile(ctx context.Context, kind string, branchID, by int64, up Upload) (int64, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the picture must be a JPEG of at most 600 KB")
	}
	uploadKind := "fee_qr"
	var merchant, branch *int64
	if kind == "proof" {
		uploadKind = "fee_proof"
		b, err := a.BranchByID(ctx, branchID)
		if err != nil {
			return 0, err
		}
		merchant, branch = &b.MerchantID, &branchID
	} else if kind != "qr" || branchID != 0 {
		return 0, ErrValidation("kind is proof or qr")
	}
	f, err := a.place(ctx, uploadKind, branchID, up, jpegOnly)
	if err != nil {
		return 0, err
	}
	var id int64
	// a proof's fingerprint: the same picture is of one transfer, a
	// person's top-up and a merchant's never share it (W83)
	var sum []byte
	if kind == "proof" {
		sum = a.shotSum(ctx, up.Data, f.Object)
	}
	err = a.DB.QueryRow(ctx, `INSERT INTO fee_files (kind, merchant_id, branch_id, image, object, created_by, sha256)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, kind, merchant, branch, f.Data, f.Object, by, sum).Scan(&id)
	return id, err
}

// FeePayAccountQR is the picture of an account's code: to a store, of an
// account it can pay (branchID 0: the platform, any).
func (a *App) FeePayAccountQR(ctx context.Context, branchID, id int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM fee_pay_accounts a JOIN fee_files f ON f.id = a.qr_file
		WHERE a.id = $1 AND ($2::bigint = 0 OR a.active)`, id, branchID)
}

// FeeFile is a picture the platform put and has not used yet (the form's
// preview), or any, to the platform.
func (a *App) FeeFile(ctx context.Context, id int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM fee_files f WHERE f.id = $1`, id)
}

// FeePaymentProof is the photo sent with a payment: to its merchant's
// stores (branchID) or the platform (0).
func (a *App) FeePaymentProof(ctx context.Context, branchID, id int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM fee_payments p JOIN fee_files f ON f.id = p.proof_file
		WHERE p.id = $1 AND ($2::bigint = 0 OR p.merchant_id = (SELECT b.merchant_id FROM branches b WHERE b.id = $2))`, id, branchID)
}

// ---- payments ----

// FeePayment is a payment of platform fees: what a merchant says it sent,
// or a receipt the platform wrote itself.
type FeePayment struct {
	ID           int64      `json:"id"`
	MerchantID   int64      `json:"merchant_id"`
	MerchantName string     `json:"merchant_name"`
	BranchID     int64      `json:"branch_id"`
	BranchName   string     `json:"branch_name"`
	Currency     string     `json:"currency"`
	Source       string     `json:"source"` // merchant, platform
	Amount       int64      `json:"amount"`
	AccountID    int64      `json:"account_id,omitempty"`
	Method       string     `json:"method"`
	PaidAt       *time.Time `json:"paid_at,omitempty"`
	RefTail      string     `json:"ref_tail"`
	Proof        bool       `json:"proof"`
	Note         string     `json:"note"`
	DueThen      int64      `json:"due_then"`
	Status       string     `json:"status"` // submitted, confirmed, rejected, withdrawn, revoked
	Confirmed    *int64     `json:"confirmed,omitempty"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	DecideNote   string     `json:"decide_note"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokeNote   string     `json:"revoke_note"`
	By           string     `json:"by"`
	// DecidedBy is the administrator, to the platform only.
	DecidedBy string    `json:"decided_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

const feePaymentCols = `p.id, p.merchant_id, m.name, p.branch_id, b.name, p.currency, p.source, p.amount, COALESCE(p.account_id, 0), p.method,
	p.paid_at, p.ref_tail, p.proof_file IS NOT NULL, p.note, p.due_then, p.status, p.confirmed, p.decided_at, p.decide_note, p.revoked_at,
	p.revoke_note, COALESCE(u.display_name, ''), COALESCE(d.display_name, ''), p.created_at`

const feePaymentFrom = ` FROM fee_payments p JOIN merchants m ON m.id = p.merchant_id JOIN branches b ON b.id = p.branch_id
	LEFT JOIN users u ON u.id = p.created_by LEFT JOIN users d ON d.id = p.decided_by`

func scanFeePayment(r pgx.Row, platform bool) (*FeePayment, error) {
	var p FeePayment
	err := r.Scan(&p.ID, &p.MerchantID, &p.MerchantName, &p.BranchID, &p.BranchName, &p.Currency, &p.Source, &p.Amount, &p.AccountID,
		&p.Method, &p.PaidAt, &p.RefTail, &p.Proof, &p.Note, &p.DueThen, &p.Status, &p.Confirmed, &p.DecidedAt, &p.DecideNote,
		&p.RevokedAt, &p.RevokeNote, &p.By, &p.DecidedBy, &p.CreatedAt)
	if !platform {
		// a store sees that the platform decided, not which administrator;
		// a receipt the platform wrote is the platform's
		p.DecidedBy = ""
		if p.Source == "platform" {
			p.By = ""
		}
	}
	return &p, err
}

const feePaymentPage = 100

// FeePaymentList is a page of payments, newest first.
type FeePaymentList struct {
	Payments []*FeePayment `json:"payments"`
	More     bool          `json:"more"`
	// Waiting is how many the platform has not decided yet (the platform's list).
	Waiting int `json:"waiting"`
}

func (a *App) listFeePayments(ctx context.Context, platform bool, where string, args ...any) (*FeePaymentList, error) {
	out := &FeePaymentList{Payments: []*FeePayment{}}
	err := rowsEach(ctx, a.DB, `SELECT `+feePaymentCols+feePaymentFrom+` WHERE `+where+` ORDER BY p.id DESC LIMIT `+
		fmt.Sprint(feePaymentPage+1), args, func(r pgx.Rows) error {
		p, err := scanFeePayment(r, platform)
		if err == nil {
			out.Payments = append(out.Payments, p)
		}
		return err
	})
	if len(out.Payments) > feePaymentPage {
		out.Payments, out.More = out.Payments[:feePaymentPage], true
	}
	return out, err
}

// FeePayments lists the payments of a store's merchant (all its stores':
// the fees are the merchant's).
func (a *App) FeePayments(ctx context.Context, branchID, before int64) (*FeePaymentList, error) {
	return a.listFeePayments(ctx, false, `p.merchant_id = (SELECT x.merchant_id FROM branches x WHERE x.id = $1)
		AND ($2::bigint = 0 OR p.id < $2)`, branchID, before)
}

// AdminFeePayments lists payments to the platform: status "" is all,
// merchantID 0 every merchant's.
func (a *App) AdminFeePayments(ctx context.Context, status string, merchantID, before int64) (*FeePaymentList, error) {
	switch status {
	case "", "submitted", "confirmed", "rejected", "withdrawn", "revoked":
	default:
		return nil, ErrValidation("status is submitted, confirmed, rejected, withdrawn or revoked")
	}
	out, err := a.listFeePayments(ctx, true, `($1 = '' OR p.status = $1) AND ($2::bigint = 0 OR p.merchant_id = $2)
		AND ($3::bigint = 0 OR p.id < $3)`, status, merchantID, before)
	if err != nil {
		return nil, err
	}
	out.Waiting, err = a.FeePaymentsWaiting(ctx)
	return out, err
}

// FeePaymentsWaiting is how many payments wait for the platform.
func (a *App) FeePaymentsWaiting(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM fee_payments WHERE status = 'submitted'`).Scan(&n)
	return n, err
}

// FeePayInput is what a merchant says of a transfer it made.
type FeePayInput struct {
	Currency  string     `json:"currency"` // "": the store's
	Amount    int64      `json:"amount"`
	AccountID int64      `json:"account_id"`
	PaidAt    *time.Time `json:"paid_at"`
	RefTail   string     `json:"ref_tail"`
	ProofID   int64      `json:"proof_id"`
	Note      string     `json:"note"`
}

var feeRefTail = regexp.MustCompile(`^[0-9A-Za-z]{4,8}$`)

// feePayOldest is how far back a transfer may have been made.
const feePayOldest = 90 * 24 * time.Hour

// feeBookOf says whether a merchant keeps money in a currency: a store of
// it, or fees booked in it before the store moved.
func feeBookOf(ctx context.Context, q Querier, merchantID int64, currency string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = $1 AND b.currency = $2)
		OR EXISTS (SELECT 1 FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'fee_due' AND w.currency = $2)`,
		merchantID, currency).Scan(&ok)
	return ok, err
}

// feeStore is a store of the merchant to name on a journal the platform
// writes in its fee book: one that keeps the currency when there is one.
func feeStore(ctx context.Context, q Querier, merchantID int64, currency string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT b.id FROM branches b WHERE b.merchant_id = $1
		ORDER BY b.currency <> $2, b.deleted_at IS NOT NULL, b.id LIMIT 1`, merchantID, currency).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// SubmitFeePayment is a store's owner saying the merchant transferred money
// to the platform (§4.7 step 3). Nothing is booked: the platform confirms
// what arrived first (a photo can be made up, Q13). More than is owed may
// be sent: the rest is paid ahead.
func (a *App) SubmitFeePayment(ctx context.Context, u *User, branchID int64, idemKey string, in FeePayInput) (*FeePayment, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	in.Currency, in.RefTail, in.Note = strings.ToUpper(strings.TrimSpace(in.Currency)), strings.TrimSpace(in.RefTail), strings.TrimSpace(in.Note)
	if in.Currency == "" {
		in.Currency = b.Currency
	}
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much was sent")
	}
	if !feeRefTail.MatchString(in.RefTail) {
		return nil, ErrValidation("give the last 4 characters of the transfer's reference")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if in.PaidAt == nil {
		return nil, ErrValidation("say when it was sent")
	}
	if in.ProofID <= 0 {
		return nil, ErrValidation("add a photo of the transfer")
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("fee-pay:%d", b.MerchantID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &id); err != nil || replayed {
			return err
		}
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
			return err
		}
		if in.PaidAt.After(now.Add(10*time.Minute)) || in.PaidAt.Before(now.Add(-feePayOldest)) {
			return ErrValidation("the time it was sent is in the last 90 days")
		}
		if ok, err := feeBookOf(ctx, tx, b.MerchantID, in.Currency); err != nil {
			return err
		} else if !ok {
			return ErrValidation("the merchant keeps no fees in that currency")
		}
		var title string
		err := tx.QueryRow(ctx, `SELECT title FROM fee_pay_accounts WHERE id = $1 AND active AND currency = $2`, in.AccountID, in.Currency).
			Scan(&title)
		if isNoRows(err) {
			return Err(http.StatusUnprocessableEntity, "FEE_PAY_ACCOUNT", "that way to pay is not offered any more: pick another")
		} else if err != nil {
			return err
		}
		// the photo is the merchant's own and of no other payment, nor of a
		// top-up of its 推广金 (W76), looked for once the photo is held: two
		// payments sent at once with the same one both found it free (review
		// d70f746 B44-15)
		if own, used, err := proofFree(ctx, tx, in.ProofID, b.MerchantID); err != nil {
			return err
		} else if !own || used {
			return ErrValidation("add a photo of the transfer")
		}
		due, _, err := feePair(ctx, tx, acctFeeReceived, b.MerchantID, branchID, in.Currency)
		if err != nil {
			return err
		}
		// the time is the clock's, now that the book is held: a payment that
		// waited for the fee that stopped the merchant was sent in after it (FW14)
		if err := tx.QueryRow(ctx, `INSERT INTO fee_payments (merchant_id, branch_id, currency, source, amount, account_id, method, paid_at,
			ref_tail, proof_file, note, due_then, created_by, created_at)
			VALUES ($1,$2,$3,'merchant',$4,$5,$6,$7,$8,$9,$10,$11,$12,clock_timestamp()) RETURNING id`,
			b.MerchantID, branchID, in.Currency, in.Amount, in.AccountID, title, in.PaidAt, in.RefTail, in.ProofID, in.Note, due.Balance,
			u.ID).Scan(&id); err != nil {
			return wrap("fee payment", err)
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "fee.pay_submitted", map[string]any{"payment": id,
			"amount": in.Amount, "currency": in.Currency, "due": due.Balance}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.feePayment(ctx, id, false)
}

func (a *App) feePayment(ctx context.Context, id int64, platform bool) (*FeePayment, error) {
	p, err := scanFeePayment(a.DB.QueryRow(ctx, `SELECT `+feePaymentCols+feePaymentFrom+` WHERE p.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// errFeePayDecided: the payment is not waiting any more.
func errFeePayDecided(status string) *Error {
	return ErrD(http.StatusConflict, "FEE_PAY_DECIDED", "this payment is not waiting any more: look again", map[string]any{"status": status})
}

// WithdrawFeePayment takes back a payment the platform has not decided
// yet (a wrong amount, the wrong photo): the merchant sends it again.
func (a *App) WithdrawFeePayment(ctx context.Context, u *User, branchID, id int64) (*FeePayment, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT p.status FROM fee_payments p WHERE p.id = $1 AND p.source = 'merchant'
			AND p.merchant_id = (SELECT b.merchant_id FROM branches b WHERE b.id = $2) FOR UPDATE OF p`, id, branchID).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "withdrawn" {
			return nil // pressed twice
		}
		if status != "submitted" {
			return errFeePayDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE fee_payments SET status = 'withdrawn', decided_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "fee.pay_withdrawn", map[string]any{"payment": id})
	})
	if err != nil {
		return nil, err
	}
	return a.feePayment(ctx, id, false)
}

// feeReason is the reason an administrator gives: every change of what a
// merchant owes by the platform's hand has one (W67).
func feeReason(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := len([]rune(s)); n < 2 || n > 200 {
		return "", ErrValidation("write why, in 2 to 200 characters")
	}
	return s, nil
}

// bookFeePay books a confirmed payment, once (W65): fee_due −x,
// fee_received +x, under the payment's own key. dueThen is what the
// merchant owed when it sent the payment in, at sent: confirmed at no less,
// the book counts as paid off and a merchant stopped before that works
// again, although orders completed since added a little (FW14).
func bookFeePay(ctx context.Context, tx pgx.Tx, id, merchantID, branchID int64, currency string, x, dueThen int64, sent time.Time,
	actor AdminActor, note string) error {
	due, recv, err := feePair(ctx, tx, acctFeeReceived, merchantID, branchID, currency)
	if err != nil {
		return err
	}
	if err := postNew(ctx, tx, journal{Kind: "fee_pay", Idem: fmt.Sprintf("fee_pay:%d", id), BranchID: branchID, Currency: currency,
		Actor: Actor{Type: "admin", ID: actor.ID}, Note: note}, posting{due.ID, -x}, posting{recv.ID, x}); err != nil {
		return err
	}
	opt := feeSync{By: actor}
	if dueThen > 0 && x >= dueThen {
		opt.PaidOff = &sent
	}
	return feeBookSync(ctx, tx, merchantID, currency, opt)
}

// ConfirmFeePayment books a payment the platform found in its account
// (§4.7 step 4): at what the merchant said, or at what arrived when that
// is another amount (amount above 0).
func (a *App) ConfirmFeePayment(ctx context.Context, actor AdminActor, id, amount int64, note, idemKey string) (*FeePayment, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if amount < 0 || amount > moneyMax {
		return nil, ErrValidation("say how much arrived")
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var p FeePayment
		var dueThen int64
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, amount, status, due_then, created_at FROM fee_payments
			WHERE id = $1 FOR UPDATE`, id).Scan(&p.MerchantID, &p.BranchID, &p.Currency, &p.Amount, &p.Status, &dueThen, &p.CreatedAt)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("fee-pay-confirm:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]any{amount, note}), &done); err != nil || replayed {
			return err
		}
		if p.Status != "submitted" {
			return errFeePayDecided(p.Status)
		}
		x := p.Amount
		if amount > 0 {
			x = amount
		}
		if x != p.Amount && note == "" {
			return ErrValidation("write why it is another amount than the merchant said")
		}
		if err := bookFeePay(ctx, tx, id, p.MerchantID, p.BranchID, p.Currency, x, dueThen, p.CreatedAt, actor, note); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fee_payments SET status = 'confirmed', confirmed = $2, decided_by = $3, decided_at = now(),
			decide_note = $4 WHERE id = $1`, id, x, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "fee.pay_confirmed", "fee_payment", id, map[string]any{"merchant": p.MerchantID,
			"currency": p.Currency, "said": p.Amount, "confirmed": x, "note": note}); err != nil {
			return err
		}
		if err := feePayNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.feePayment(ctx, id, true)
}

// RejectFeePayment sends a payment back with why (nothing arrived, the
// photo is of something else): nothing is booked.
func (a *App) RejectFeePayment(ctx context.Context, actor AdminActor, id int64, note string) (*FeePayment, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, was string
		var merchant int64
		err := tx.QueryRow(ctx, `SELECT status, decide_note, merchant_id FROM fee_payments WHERE id = $1 FOR UPDATE`, id).Scan(&status, &was, &merchant)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "rejected" && was == note {
			return nil // pressed twice
		}
		if status != "submitted" {
			return errFeePayDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE fee_payments SET status = 'rejected', decided_by = $2, decided_at = now(), decide_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := feePayNote(ctx, tx, id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "fee.pay_rejected", "fee_payment", id, map[string]any{"merchant": merchant, "note": note})
	})
	if err != nil {
		return nil, err
	}
	return a.feePayment(ctx, id, true)
}

// errFeeShort: the change would leave an account of the fee book on the
// wrong side of 0.
func errFeeShort(code, msg string, most int64, currency string) *Error {
	return ErrD(http.StatusConflict, code, msg, map[string]any{"most": most, "currency": currency})
}

// RevokeFeePayment takes back a confirmed payment that was confirmed by
// mistake (W65): a journal the other way, the first one stays as it was.
func (a *App) RevokeFeePayment(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*FeePayment, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var p FeePayment
		var x *int64
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, status, confirmed FROM fee_payments WHERE id = $1 FOR UPDATE`, id).
			Scan(&p.MerchantID, &p.BranchID, &p.Currency, &p.Status, &x)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("fee-pay-revoke:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(note), &done); err != nil || replayed {
			return err
		}
		if p.Status != "confirmed" || x == nil {
			return errFeePayDecided(p.Status)
		}
		var paid int64
		if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("fee_pay:%d", id)).Scan(&paid); err != nil {
			return wrap("the payment's journal", err)
		}
		due, recv, err := feePair(ctx, tx, acctFeeReceived, p.MerchantID, p.BranchID, p.Currency)
		if err != nil {
			return err
		}
		if recv.Balance < *x {
			// part of it was paid back to the merchant since
			return errFeeShort("FEE_REVOKE_SHORT", "part of this payment was paid back to the merchant since: correct that first",
				recv.Balance, p.Currency)
		}
		if err := postNew(ctx, tx, journal{Kind: "fee_pay_revoke", Idem: fmt.Sprintf("fee_pay_revoke:%d", id), BranchID: p.BranchID,
			Currency: p.Currency, Actor: Actor{Type: "admin", ID: actor.ID}, Note: note, Reverses: paid},
			posting{due.ID, *x}, posting{recv.ID, -*x}); err != nil {
			return err
		}
		// what is owed is back: at the limit the merchant can only look again
		// the fees it had paid are owed again, and as old as they were
		if err := feeBookSync(ctx, tx, p.MerchantID, p.Currency, feeSync{Late: true, By: actor}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fee_payments SET status = 'revoked', revoked_by = $2, revoked_at = now(), revoke_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "fee.pay_revoked", "fee_payment", id, map[string]any{"merchant": p.MerchantID,
			"currency": p.Currency, "amount": *x, "note": note}); err != nil {
			return err
		}
		if err := feePayNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.feePayment(ctx, id, true)
}

// FeeReceiptInput is a payment the platform got without the merchant
// saying so here: cash to a salesperson, a transfer found in the account.
type FeeReceiptInput struct {
	Currency string     `json:"currency"`
	Amount   int64      `json:"amount"`
	Method   string     `json:"method"`
	PaidAt   *time.Time `json:"paid_at"`
	Note     string     `json:"note"`
}

// feeHand is what the platform's own changes to a merchant's fees share:
// the merchant and its book of the currency are there, the request is done
// once, a store of the merchant is named on the journal.
func (a *App) feeHand(ctx context.Context, merchantID int64, currency *string, idemKey, what string, req, out any,
	fn func(tx pgx.Tx, branchID int64) error) error {
	*currency = strings.ToUpper(strings.TrimSpace(*currency))
	if idemKey == "" || len(idemKey) > 100 {
		return ErrValidation("Idempotency-Key header is required")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("admin-fee-%s:%d", what, merchantID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(req), out); err != nil || replayed {
			return err
		}
		var there bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchants WHERE id = $1)`, merchantID).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		if ok, err := feeBookOf(ctx, tx, merchantID, *currency); err != nil {
			return err
		} else if !ok {
			return ErrValidation("the merchant keeps no fees in that currency")
		}
		branchID, err := feeStore(ctx, tx, merchantID, *currency)
		if err != nil {
			return err
		}
		if err := fn(tx, branchID); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
}

// RecordFeeReceipt writes a payment the platform got itself (§4.7): booked
// at once, as a confirmed payment of the platform's.
func (a *App) RecordFeeReceipt(ctx context.Context, actor AdminActor, merchantID int64, in FeeReceiptInput, idemKey string) (*FeePayment, error) {
	note, err := feeReason(in.Note)
	if err != nil {
		return nil, err
	}
	in.Note, in.Method = note, strings.TrimSpace(in.Method)
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much was received")
	}
	if n := len([]rune(in.Method)); n < 1 || n > 60 {
		return nil, ErrValidation("say how it was paid, in at most 60 characters")
	}
	var id int64
	err = a.feeHand(ctx, merchantID, &in.Currency, idemKey, "receipt", in, &id, func(tx pgx.Tx, branchID int64) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
			return err
		}
		if in.PaidAt != nil && (in.PaidAt.After(now.Add(10*time.Minute)) || in.PaidAt.Before(now.Add(-feePayOldest))) {
			return ErrValidation("the time it was paid is in the last 90 days")
		}
		due, _, err := feePair(ctx, tx, acctFeeReceived, merchantID, branchID, in.Currency)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO fee_payments (merchant_id, branch_id, currency, source, amount, method, paid_at, note,
			due_then, status, confirmed, decided_by, decided_at, decide_note, created_by)
			VALUES ($1,$2,$3,'platform',$4,$5,$6,$7,$8,'confirmed',$4,$9,now(),$7,$9) RETURNING id`, merchantID, branchID, in.Currency,
			in.Amount, in.Method, in.PaidAt, in.Note, due.Balance, actor.ID).Scan(&id); err != nil {
			return wrap("fee receipt", err)
		}
		if err := bookFeePay(ctx, tx, id, merchantID, branchID, in.Currency, in.Amount, due.Balance, now, actor, in.Note); err != nil {
			return err
		}
		if err := feePayNote(ctx, tx, id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "fee.receipt", "fee_payment", id, map[string]any{"merchant": merchantID, "currency": in.Currency,
			"amount": in.Amount, "method": in.Method, "note": in.Note})
	})
	if err != nil {
		return nil, err
	}
	return a.feePayment(ctx, id, true)
}

// FeeChangeInput is a change of what a merchant owes by the platform's
// hand: so much, in a currency, and why. A correction may be of one order
// (OrderNo, its order or public number), and one that takes something off
// that an order was charged always is (AdjustFee).
type FeeChangeInput struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	Note     string `json:"note"`
	OrderNo  string `json:"order_no,omitempty"`
}

// feeChange books one of the platform's own changes (W67): the journal
// carries the reason, and the platform's log a line that names the journal.
func (a *App) feeChange(ctx context.Context, actor AdminActor, merchantID int64, in FeeChangeInput, idemKey, kind, other string,
	post func(tx pgx.Tx, of feeChangeOf, due, acct *walletAcct) (dueBy int64, err error)) (*FeeSummary, error) {
	note, err := feeReason(in.Note)
	if err != nil {
		return nil, err
	}
	in.Note, in.OrderNo = note, strings.TrimSpace(in.OrderNo)
	if in.OrderNo != "" && kind != "fee_adjust" {
		return nil, ErrValidation("only a correction is of one order")
	}
	var jid int64
	err = a.feeHand(ctx, merchantID, &in.Currency, idemKey, kind, in, &jid, func(tx pgx.Tx, branchID int64) error {
		var of feeChangeOf
		if in.OrderNo != "" {
			// the order before the book, as a refund of it locks them
			if of, err = feeOrderOf(ctx, tx, merchantID, in.Currency, in.OrderNo); err != nil {
				return err
			}
			branchID = of.Fee.BranchID
		}
		due, acct, err := feePair(ctx, tx, other, merchantID, branchID, in.Currency)
		if err != nil {
			return err
		}
		by, err := post(tx, of, due, acct)
		if err != nil {
			return err
		}
		// the key is the button's: pressed again with the same key, the
		// request is found above and nothing is booked twice
		var fresh bool
		jid, fresh, err = postJournal(ctx, tx, journal{Kind: kind, Idem: fmt.Sprintf("%s:%d:%s", kind, merchantID, idemKey),
			BranchID: branchID, Currency: in.Currency, OrderID: of.OrderID, Actor: Actor{Type: "admin", ID: actor.ID}, Note: in.Note},
			posting{due.ID, by}, posting{acct.ID, -by})
		if err != nil {
			return err
		}
		if !fresh {
			return Err(http.StatusConflict, "WALLET_DUPLICATE", "this change was already booked: look again")
		}
		if err := feeBookSync(ctx, tx, merchantID, in.Currency, feeSync{By: actor}); err != nil {
			return err
		}
		entry := map[string]any{"merchant": merchantID, "currency": in.Currency, "amount": in.Amount, "note": in.Note,
			"due_before": due.Balance, "due_after": due.Balance + by}
		if of.OrderID != 0 {
			entry["order_id"], entry["public_no"], entry["order_fee"] = of.OrderID, of.PublicNo, of.Fee.Fee+by
		}
		return adminAudit(ctx, tx, actor, strings.Replace(kind, "fee_", "fee.", 1), "wallet_journal", jid, entry)
	})
	if err != nil {
		return nil, err
	}
	return a.feeSummary(ctx, merchantID)
}

// WaiveFee takes part of what a merchant owes off (§4.7): at most what it
// owes, so that waiving never leaves it paid ahead.
func (a *App) WaiveFee(ctx context.Context, actor AdminActor, merchantID int64, in FeeChangeInput, idemKey string) (*FeeSummary, error) {
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much is taken off")
	}
	return a.feeChange(ctx, actor, merchantID, in, idemKey, "fee_waive", acctFeeWaived, func(_ pgx.Tx, _ feeChangeOf, due, _ *walletAcct) (int64, error) {
		if in.Amount > due.Balance {
			return 0, errFeeShort("FEE_WAIVE_OVER", "more than the merchant owes cannot be taken off", max(due.Balance, 0), in.Currency)
		}
		return -in.Amount, nil
	})
}

// feeChangeOf is the order a correction is of, locked (OrderID 0: of none).
type feeChangeOf struct {
	OrderID  int64
	PublicNo string
	Fee      *orderFeeRow
}

// feeOrderOf finds and locks the merchant's order of this number that was
// charged a fee in the currency.
func feeOrderOf(ctx context.Context, tx pgx.Tx, merchantID int64, currency, no string) (feeChangeOf, error) {
	var of feeChangeOf
	var ids []int64
	if err := pgxCollectInt64(ctx, tx, &ids, `SELECT f.order_id FROM order_fees f JOIN orders o ON o.id = f.order_id
		WHERE f.merchant_id = $1 AND f.currency = $2 AND f.charged_at IS NOT NULL AND f.charged > 0
			AND (upper(o.order_no) = upper($3) OR upper(o.public_no) = upper($3)) ORDER BY 1 LIMIT 2`, merchantID, currency, no); err != nil {
		return of, err
	}
	switch len(ids) {
	case 0:
		return of, ErrD(http.StatusUnprocessableEntity, "FEE_ORDER_NONE", "the merchant has no order of this number that a fee was charged on",
			map[string]any{"order_no": no})
	case 2:
		return of, ErrD(http.StatusUnprocessableEntity, "FEE_ORDER_MANY", "more than one of the merchant's stores has an order of this number: give the long order number",
			map[string]any{"order_no": no})
	}
	of.OrderID = ids[0]
	if _, err := lockOrder(ctx, tx, of.OrderID); err != nil {
		return of, err
	}
	if err := tx.QueryRow(ctx, `SELECT public_no FROM orders WHERE id = $1`, of.OrderID).Scan(&of.PublicNo); err != nil {
		return of, err
	}
	var err error
	of.Fee, err = readOrderFee(ctx, tx, of.OrderID)
	return of, err
}

// AdjustFee corrects what was charged (§4.7): above 0 the merchant owes
// that much more, below 0 that much less. Less is of the order that was
// charged too much (FW15): at most what its fee is now, and it goes into
// the order's fee, so that a refund of that order later gives back only
// what is left of it. (Written on the merchant alone, the refund gave the
// whole fee back again, review d70f746 B44-3.) Of no order, it takes back
// only what was added without one before.
func (a *App) AdjustFee(ctx context.Context, actor AdminActor, merchantID int64, in FeeChangeInput, idemKey string) (*FeeSummary, error) {
	if in.Amount == 0 || in.Amount > moneyMax || in.Amount < -moneyMax {
		return nil, ErrValidation("say by how much: above 0 the merchant owes more, below 0 less")
	}
	return a.feeChange(ctx, actor, merchantID, in, idemKey, "fee_adjust", acctFeeCharged, func(tx pgx.Tx, of feeChangeOf, due, _ *walletAcct) (int64, error) {
		if of.OrderID == 0 {
			if in.Amount > 0 {
				return in.Amount, nil
			}
			// fee_charged (≤ 0) stays at least the orders' fees below 0
			var added int64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(p.amount), 0) FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
				WHERE p.account_id = $1 AND j.kind = 'fee_adjust' AND j.order_id IS NULL`, due.ID).Scan(&added); err != nil {
				return 0, err
			}
			if -in.Amount > added {
				if added <= 0 {
					return 0, Err(http.StatusUnprocessableEntity, "FEE_ADJUST_ORDER", "say which order was charged too much")
				}
				return 0, errFeeShort("FEE_ADJUST_OVER", "without an order, no more than was added without one can be taken back", added, in.Currency)
			}
			return in.Amount, nil
		}
		f := of.Fee
		if f.Fee+in.Amount < 0 {
			return 0, errFeeShort("FEE_ADJUST_OVER", "more than the order's fee cannot be corrected away", f.Fee, in.Currency)
		}
		// what the rate gives on the order as it is now; an order given back
		// whole owes no fee, and there is nothing of it to correct
		rated := f.rated(f.left())
		if rated == 0 {
			return 0, Err(http.StatusConflict, "FEE_ORDER_EMPTY", "nothing of this order is charged any more: correct it without an order")
		}
		if _, err := tx.Exec(ctx, `UPDATE order_fees SET fee = fee + $2, adjusted = adjusted + $2, adjusted_from = $3, adjusted_to = fee + $2
			WHERE order_id = $1`, of.OrderID, in.Amount, rated); err != nil {
			return 0, wrap("correct order fee", err)
		}
		return in.Amount, nil
	})
}

// RefundFeePrepaid pays a merchant back what it paid ahead (§4.5: a store
// that closes): at most what is paid ahead, and what the platform got.
func (a *App) RefundFeePrepaid(ctx context.Context, actor AdminActor, merchantID int64, in FeeChangeInput, idemKey string) (*FeeSummary, error) {
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much is paid back")
	}
	return a.feeChange(ctx, actor, merchantID, in, idemKey, "fee_refund", acctFeeReceived, func(_ pgx.Tx, _ feeChangeOf, due, recv *walletAcct) (int64, error) {
		if most := min(-due.Balance, recv.Balance); in.Amount > most {
			return 0, errFeeShort("FEE_REFUND_OVER", "more than the merchant paid ahead cannot be paid back", max(most, 0), in.Currency)
		}
		return in.Amount, nil
	})
}

// ---- the month's statement (§4.5) ----

// FeeStatement is a month of a merchant's fee book in one currency, from
// the books: what it opened with, what was charged (by where the orders
// were placed), given back, paid, paid in out of the merchant's balance by
// the platform (Offset, less what was taken back), taken off and corrected,
// and what it closed with. It is for checking, not another amount to pay.
type FeeStatement struct {
	Month    string        `json:"month"` // 2026-12
	Currency string        `json:"currency"`
	Opening  int64         `json:"opening"`
	Charged  int64         `json:"charged"`
	Sources  []FeeBySource `json:"sources"`
	Returned int64         `json:"returned"`
	Paid     int64         `json:"paid"`
	Offset   int64         `json:"offset"`
	Waived   int64         `json:"waived"`
	Adjusted int64         `json:"adjusted"`
	Closing  int64         `json:"closing"`
	// Open: the month is not over yet, the numbers still move.
	Open bool `json:"open"`
}

// feeStatementMonths is how many months back the statements go.
const feeStatementMonths = 24

// feeStatements works the months out of the book's postings on fee_due,
// oldest first, and answers the newest feeStatementMonths, newest first.
// Months in which nothing moved are left out. The months that are over were
// added up once (fee_months); what came after them is read from the book,
// and the whole book when a kept month is known not to match it.
func (a *App) feeStatements(ctx context.Context, merchantID int64, currency string) ([]FeeStatement, error) {
	var all []FeeStatement
	var now string
	if err := a.DB.QueryRow(ctx, `SELECT to_char(now() AT TIME ZONE `+feeBookZone("$1::bigint")+`, 'YYYY-MM')`, merchantID).Scan(&now); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `WITH k AS MATERIALIZED (SELECT w.id, w.merchant_id, `+feeBookZone("w.merchant_id")+` AS tz,
				CASE WHEN NOT EXISTS (SELECT 1 FROM stored_faults s WHERE s.kind = '`+faultFeeMonth+`' AND s.ref_id = w.id AND s.fixed_at IS NULL)
					THEN c.month END AS after
			FROM wallet_accounts w LEFT JOIN fee_months_closed c ON c.account_id = w.id
			WHERE w.merchant_id = $1 AND w.kind = 'fee_due' AND w.currency = $2)
		SELECT to_char(x.month, 'YYYY-MM'), x.kind, x.source, x.lines, x.amount
		FROM (SELECT m.month, m.kind, m.source, m.lines, m.amount FROM k JOIN fee_months m ON m.account_id = k.id AND m.month <= k.after
			UNION ALL SELECT l.month, l.kind, l.source, l.lines, l.amount FROM (`+feeMonthLines+`) l) x
		ORDER BY x.month, array_position(ARRAY['mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform'], x.source), x.kind`,
		[]any{merchantID, currency}, func(r pgx.Rows) error {
			var month, kind, source string
			var n int
			var sum int64
			if err := r.Scan(&month, &kind, &source, &n, &sum); err != nil {
				return err
			}
			if len(all) == 0 || all[len(all)-1].Month != month {
				s := FeeStatement{Month: month, Currency: currency, Sources: []FeeBySource{}, Open: month == now}
				if len(all) > 0 {
					s.Opening = all[len(all)-1].Closing
				}
				s.Closing = s.Opening
				all = append(all, s)
			}
			s := &all[len(all)-1]
			s.Closing += sum
			switch kind {
			case "fee_charge":
				s.Charged += sum
				s.Sources = append(s.Sources, FeeBySource{Source: source, Orders: n, Fee: sum})
			case "fee_return":
				s.Returned -= sum
			case "fee_pay", "fee_pay_revoke", "fee_refund":
				s.Paid -= sum
			case "fee_offset", "fee_offset_revoke":
				s.Offset -= sum
			case "fee_waive":
				s.Waived -= sum
			case "fee_adjust":
				s.Adjusted += sum
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	out := []FeeStatement{}
	for i := len(all) - 1; i >= 0 && len(out) < feeStatementMonths; i-- {
		out = append(out, all[i])
	}
	return out, nil
}

// FeeStatements is the months of a store's merchant's fee book of a
// currency ("": the store's).
func (a *App) FeeStatements(ctx context.Context, branchID int64, currency string) ([]FeeStatement, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if currency == "" {
		currency = b.Currency
	}
	return a.feeStatements(ctx, b.MerchantID, strings.ToUpper(currency))
}

// AdminFeeStatements is the same, of any merchant.
func (a *App) AdminFeeStatements(ctx context.Context, merchantID int64, currency string) ([]FeeStatement, error) {
	return a.feeStatements(ctx, merchantID, strings.ToUpper(strings.TrimSpace(currency)))
}
