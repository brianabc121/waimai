package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 推广金 (docs/MALL_ADS_DESIGN.md §9; docs/BALANCE_CHECK.md W73, W76–W78):
// what a merchant pays ahead for its ads in the mall. A book of its own,
// one per merchant and currency in the merchant's book, beside its balance
// with the platform and its platform fees, and never set against either by
// itself (brian 2026-12-24: 两边是彼此独立的两个额度). Paid first and spent
// after, it never goes below 0. Money comes in by a transfer the platform
// found in its account (a top-up the merchant sent in, or a receipt the
// platform wrote), or by an administrator moving it out of the merchant's
// balance (WithdrawMerchantBalance, one line in each book); it leaves by the
// clicks (the second batch) and by what the platform pays back outside the
// system. The platform gives none away (TG46).

const (
	acctTgBalance = "tg_balance" // what it holds now (≥ 0)
	acctTgPaid    = "tg_paid"    // what transfers brought in (≤ 0)
	acctTgFromMB  = "tg_from_mb" // what was moved in out of the merchant's balance (≤ 0)
	acctTgSpent   = "tg_spent"   // what the clicks took, less those given back (≥ 0)
	acctTgOut     = "tg_out"     // what the platform paid back to the merchant (≥ 0)
)

// tgPair opens (and locks) tg_balance and one more account of a merchant's
// 推广金 of a currency, at one of its stores. A change that touches the
// merchant's balance as well locks the balance first (mbPair), then these;
// none touches these and the fee book.
func tgPair(ctx context.Context, tx pgx.Tx, other string, merchantID, branchID int64, currency string) (bal, acct *walletAcct, err error) {
	if err := merchantBookZone(ctx, tx, merchantID, branchID); err != nil {
		return nil, nil, err
	}
	if bal, err = bookAccount(ctx, tx, acctTgBalance, branchID, merchantID, 0, currency); err != nil {
		return nil, nil, err
	}
	acct, err = bookAccount(ctx, tx, other, branchID, merchantID, 0, currency)
	return bal, acct, err
}

// tgAvailable is what of a held 推广金 may be spent or taken out: what it
// holds less the clicks paid for and not booked yet (the hour's, booked at
// its end; docs/MALL_ADS_DESIGN.md §9.2). bal is the merchant's
// tg_balance in the currency, held (bookAccount): a click is charged
// holding it too, so the two never both take the last of it.
func tgAvailable(ctx context.Context, q Querier, bal *walletAcct, merchantID int64, currency string) (int64, error) {
	pending, err := tgPending(ctx, q, merchantID, currency)
	return bal.Balance - pending, err
}

// tgPending is what the clicks paid for and not booked yet come to.
func tgPending(ctx context.Context, q Querier, merchantID int64, currency string) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(price), 0)::bigint FROM tg_clicks
		WHERE merchant_id = $1 AND currency = $2 AND charged AND journal_id IS NULL AND backed_at IS NULL`, merchantID, currency).Scan(&n)
	return n, err
}

// tgBookOf says whether a merchant keeps 推广金 in a currency: a store of
// it, or 推广金 kept in it before the store moved.
func tgBookOf(ctx context.Context, q Querier, merchantID int64, currency string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = $1 AND b.currency = $2)
		OR EXISTS (SELECT 1 FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'tg_balance' AND w.currency = $2)`,
		merchantID, currency).Scan(&ok)
	return ok, err
}

// errTgShort: more than the 推广金 has to spare.
func errTgShort(code, msg string, most int64, currency string) *Error {
	return ErrD(http.StatusConflict, code, msg, map[string]any{"most": max(most, 0), "currency": currency})
}

func needIdem(key string) error {
	if key == "" || len(key) > 100 {
		return ErrValidation("Idempotency-Key header is required")
	}
	return nil
}

// ---- transfers in (TG44, W76) ----

// TgTopup is money transferred to the platform for a merchant's ads: what
// the merchant says it sent, or a receipt the platform wrote itself.
type TgTopup struct {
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

const tgTopupCols = `p.id, p.merchant_id, m.name, p.branch_id, b.name, p.currency, p.source, p.amount, COALESCE(p.account_id, 0), p.method,
	p.paid_at, p.ref_tail, p.proof_file IS NOT NULL, p.note, p.status, p.confirmed, p.decided_at, p.decide_note, p.revoked_at,
	p.revoke_note, COALESCE(u.display_name, ''), COALESCE(d.display_name, ''), p.created_at`

const tgTopupFrom = ` FROM tg_topups p JOIN merchants m ON m.id = p.merchant_id JOIN branches b ON b.id = p.branch_id
	LEFT JOIN users u ON u.id = p.created_by LEFT JOIN users d ON d.id = p.decided_by`

func scanTgTopup(r pgx.Row, platform bool) (*TgTopup, error) {
	var p TgTopup
	err := r.Scan(&p.ID, &p.MerchantID, &p.MerchantName, &p.BranchID, &p.BranchName, &p.Currency, &p.Source, &p.Amount, &p.AccountID,
		&p.Method, &p.PaidAt, &p.RefTail, &p.Proof, &p.Note, &p.Status, &p.Confirmed, &p.DecidedAt, &p.DecideNote, &p.RevokedAt,
		&p.RevokeNote, &p.By, &p.DecidedBy, &p.CreatedAt)
	if !platform {
		// the merchant sees that the platform decided, not which
		// administrator; a receipt the platform wrote is the platform's
		p.DecidedBy = ""
		if p.Source == "platform" {
			p.By = ""
		}
	}
	return &p, err
}

// TgTopupList is a page of top-ups, newest first.
type TgTopupList struct {
	Topups []*TgTopup `json:"topups"`
	More   bool       `json:"more"`
	// Waiting is how many the platform has not decided yet (the platform's list).
	Waiting int `json:"waiting"`
}

const tgPage = 100

func (a *App) listTgTopups(ctx context.Context, platform bool, where string, args ...any) (*TgTopupList, error) {
	out := &TgTopupList{Topups: []*TgTopup{}}
	err := rowsEach(ctx, a.DB, `SELECT `+tgTopupCols+tgTopupFrom+` WHERE `+where+` ORDER BY p.id DESC LIMIT `+fmt.Sprint(tgPage+1),
		args, func(r pgx.Rows) error {
			p, err := scanTgTopup(r, platform)
			if err == nil {
				out.Topups = append(out.Topups, p)
			}
			return err
		})
	if len(out.Topups) > tgPage {
		out.Topups, out.More = out.Topups[:tgPage], true
	}
	return out, err
}

func (a *App) tgTopup(ctx context.Context, id int64, platform bool) (*TgTopup, error) {
	p, err := scanTgTopup(a.DB.QueryRow(ctx, `SELECT `+tgTopupCols+tgTopupFrom+` WHERE p.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// AdminTgTopups lists the top-ups: status "" is all, merchantID 0 every
// merchant's.
func (a *App) AdminTgTopups(ctx context.Context, status string, merchantID, before int64) (*TgTopupList, error) {
	switch status {
	case "", "submitted", "confirmed", "rejected", "withdrawn", "revoked":
	default:
		return nil, ErrValidation("status is submitted, confirmed, rejected, withdrawn or revoked")
	}
	out, err := a.listTgTopups(ctx, true, `($1 = '' OR p.status = $1) AND ($2::bigint = 0 OR p.merchant_id = $2)
		AND ($3::bigint = 0 OR p.id < $3)`, status, merchantID, before)
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_topups WHERE status = 'submitted'`).Scan(&out.Waiting)
	return out, err
}

// TgTopupProof is the photo sent with a top-up: to its merchant's stores
// (branchID) or the platform (0).
func (a *App) TgTopupProof(ctx context.Context, branchID, id int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM tg_topups p JOIN fee_files f ON f.id = p.proof_file
		WHERE p.id = $1 AND ($2::bigint = 0 OR p.merchant_id = (SELECT b.merchant_id FROM branches b WHERE b.id = $2))`, id, branchID)
}

// TgTopupInput is what a merchant says of a transfer it made for its ads:
// as for the fees (FeePayInput), to one of the same accounts.
type TgTopupInput struct {
	Currency  string     `json:"currency"` // "": the store's
	Amount    int64      `json:"amount"`
	AccountID int64      `json:"account_id"`
	PaidAt    *time.Time `json:"paid_at"`
	RefTail   string     `json:"ref_tail"`
	ProofID   int64      `json:"proof_id"`
	Note      string     `json:"note"`
}

// proofFree holds the photo of a transfer and says whether it is the
// merchant's own, and whether a transfer sent in before has it: a top-up or
// a payment of the fees (W76), or the same picture a person's top-up of
// their 个人推广金 (W83); one taken back or turned down does not count
// (shotCounts). Held, two sent at once with the same photo wait for each
// other, here and in SubmitFeePayment.
func proofFree(ctx context.Context, tx pgx.Tx, proofID, merchantID int64) (own, used bool, err error) {
	var id int64
	err = tx.QueryRow(ctx, `SELECT f.id FROM fee_files f WHERE f.id = $1 AND f.kind = 'proof' AND f.merchant_id = $2 FOR UPDATE`,
		proofID, merchantID).Scan(&id)
	if isNoRows(err) {
		return false, false, nil
	} else if err != nil {
		return false, false, err
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fee_payments WHERE proof_file = $1 AND `+shotCounts+`)
		OR EXISTS (SELECT 1 FROM tg_topups WHERE proof_file = $1 AND `+shotCounts+`)`, id).Scan(&used)
	if err != nil || used {
		return true, used, err
	}
	used, err = shotUsed(ctx, tx, id, false)
	return true, used, err
}

// SubmitTgTopup is a store's owner saying the merchant transferred money
// to the platform for its ads (TG44). Nothing is booked: the platform
// confirms what arrived first (a photo can be made up).
func (a *App) SubmitTgTopup(ctx context.Context, u *User, branchID int64, idemKey string, in TgTopupInput) (*TgTopup, error) {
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
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("tg-topup:%d", b.MerchantID)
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
		if ok, err := tgBookOf(ctx, tx, b.MerchantID, in.Currency); err != nil {
			return err
		} else if !ok {
			return ErrValidation("the merchant keeps no money in that currency")
		}
		var title string
		err := tx.QueryRow(ctx, `SELECT title FROM fee_pay_accounts WHERE id = $1 AND active AND currency = $2`, in.AccountID, in.Currency).
			Scan(&title)
		if isNoRows(err) {
			return Err(http.StatusUnprocessableEntity, "FEE_PAY_ACCOUNT", "that way to pay is not offered any more: pick another")
		} else if err != nil {
			return err
		}
		if own, used, err := proofFree(ctx, tx, in.ProofID, b.MerchantID); err != nil {
			return err
		} else if !own {
			return ErrValidation("add a photo of the transfer")
		} else if used {
			return Err(http.StatusConflict, "TG_PROOF_USED", "this photo was sent in already (for the 推广金 or the platform's fees): add the photo of this transfer")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tg_topups (merchant_id, branch_id, currency, source, amount, account_id, method, paid_at,
			ref_tail, proof_file, note, created_by) VALUES ($1,$2,$3,'merchant',$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			b.MerchantID, branchID, in.Currency, in.Amount, in.AccountID, title, in.PaidAt, in.RefTail, in.ProofID, in.Note, u.ID).
			Scan(&id); err != nil {
			return wrap("tg top-up", err)
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "tg.topup_submitted", map[string]any{"topup": id,
			"amount": in.Amount, "currency": in.Currency}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgTopup(ctx, id, false)
}

// errTgTopupDecided: the top-up is not waiting any more.
func errTgTopupDecided(status string) *Error {
	return ErrD(http.StatusConflict, "TG_TOPUP_DECIDED", "this top-up is not waiting any more: look again", map[string]any{"status": status})
}

// WithdrawTgTopup takes back a top-up the platform has not decided yet
// (a wrong amount, the wrong photo): the merchant sends it again.
func (a *App) WithdrawTgTopup(ctx context.Context, u *User, branchID, id int64) (*TgTopup, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT p.status FROM tg_topups p WHERE p.id = $1 AND p.source = 'merchant'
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
			return errTgTopupDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_topups SET status = 'withdrawn', decided_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "tg.topup_withdrawn", map[string]any{"topup": id})
	})
	if err != nil {
		return nil, err
	}
	return a.tgTopup(ctx, id, false)
}

// bookTgPay books a top-up the platform confirmed, once (W76): tg_balance
// +x, tg_paid −x, under the top-up's own key.
func bookTgPay(ctx context.Context, tx pgx.Tx, id, merchantID, branchID int64, currency string, x int64, actor AdminActor, note string) error {
	bal, paid, err := tgPair(ctx, tx, acctTgPaid, merchantID, branchID, currency)
	if err != nil {
		return err
	}
	return postNew(ctx, tx, journal{Kind: "tg_pay", Idem: fmt.Sprintf("tg_pay:%d", id), BranchID: branchID, Currency: currency,
		Actor: Actor{Type: "admin", ID: actor.ID}, Note: note}, posting{bal.ID, x}, posting{paid.ID, -x})
}

// ConfirmTgTopup books a top-up the platform found in its account: at what
// the merchant said, or at what arrived when that is another amount
// (amount above 0, with why).
func (a *App) ConfirmTgTopup(ctx context.Context, actor AdminActor, id, amount int64, note, idemKey string) (*TgTopup, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if amount < 0 || amount > moneyMax {
		return nil, ErrValidation("say how much arrived")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var p TgTopup
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, amount, status FROM tg_topups WHERE id = $1 FOR UPDATE`, id).
			Scan(&p.MerchantID, &p.BranchID, &p.Currency, &p.Amount, &p.Status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tg-topup-confirm:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]any{amount, note}), &done); err != nil || replayed {
			return err
		}
		if p.Status != "submitted" {
			return errTgTopupDecided(p.Status)
		}
		x := p.Amount
		if amount > 0 {
			x = amount
		}
		if x != p.Amount && note == "" {
			return ErrValidation("write why it is another amount than the merchant said")
		}
		if err := bookTgPay(ctx, tx, id, p.MerchantID, p.BranchID, p.Currency, x, actor, note); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_topups SET status = 'confirmed', confirmed = $2, decided_by = $3, decided_at = now(),
			decide_note = $4 WHERE id = $1`, id, x, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.topup_confirmed", "tg_topup", id, map[string]any{"merchant": p.MerchantID,
			"currency": p.Currency, "said": p.Amount, "confirmed": x, "note": note}); err != nil {
			return err
		}
		if err := tgTopupNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgTopup(ctx, id, true)
}

// RejectTgTopup sends a top-up back with why (nothing arrived, the photo is
// of something else): nothing is booked.
func (a *App) RejectTgTopup(ctx context.Context, actor AdminActor, id int64, note string) (*TgTopup, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, was string
		var merchant int64
		err := tx.QueryRow(ctx, `SELECT status, decide_note, merchant_id FROM tg_topups WHERE id = $1 FOR UPDATE`, id).Scan(&status, &was, &merchant)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "rejected" && was == note {
			return nil // pressed twice
		}
		if status != "submitted" {
			return errTgTopupDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_topups SET status = 'rejected', decided_by = $2, decided_at = now(), decide_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.topup_rejected", "tg_topup", id, map[string]any{"merchant": merchant, "note": note}); err != nil {
			return err
		}
		return tgTopupNote(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgTopup(ctx, id, true)
}

// RevokeTgTopup takes back a top-up that was confirmed by mistake (W76): a
// journal the other way, the first one stays as it was. What was spent of
// it cannot come back: the 推广金 must have it to spare (TG_REVOKE_SHORT).
func (a *App) RevokeTgTopup(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgTopup, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var p TgTopup
		var x *int64
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, status, confirmed FROM tg_topups WHERE id = $1 FOR UPDATE`, id).
			Scan(&p.MerchantID, &p.BranchID, &p.Currency, &p.Status, &x)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tg-topup-revoke:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(note), &done); err != nil || replayed {
			return err
		}
		if p.Status != "confirmed" || x == nil {
			return errTgTopupDecided(p.Status)
		}
		var first int64
		if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("tg_pay:%d", id)).Scan(&first); err != nil {
			return wrap("the top-up's journal", err)
		}
		bal, paid, err := tgPair(ctx, tx, acctTgPaid, p.MerchantID, p.BranchID, p.Currency)
		if err != nil {
			return err
		}
		avail, err := tgAvailable(ctx, tx, bal, p.MerchantID, p.Currency)
		if err != nil {
			return err
		}
		if avail < *x {
			return errTgShort("TG_REVOKE_SHORT", "the 推广金 does not hold this much any more (what was spent cannot come back): correct it another way",
				avail, p.Currency)
		}
		if err := postNew(ctx, tx, journal{Kind: "tg_pay_revoke", Idem: fmt.Sprintf("tg_pay_revoke:%d", id), BranchID: p.BranchID,
			Currency: p.Currency, Actor: Actor{Type: "admin", ID: actor.ID}, Note: note, Reverses: first},
			posting{bal.ID, -*x}, posting{paid.ID, *x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_topups SET status = 'revoked', revoked_by = $2, revoked_at = now(), revoke_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.topup_revoked", "tg_topup", id, map[string]any{"merchant": p.MerchantID,
			"currency": p.Currency, "amount": *x, "note": note, "balance_before": bal.Balance, "balance_after": bal.Balance - *x}); err != nil {
			return err
		}
		if err := tgTopupNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgTopup(ctx, id, true)
}

// TgReceiptInput is money for the ads the platform got without the
// merchant sending it in here: cash to a salesperson, a transfer found in
// the account.
type TgReceiptInput struct {
	Currency string     `json:"currency"`
	Amount   int64      `json:"amount"`
	Method   string     `json:"method"`
	PaidAt   *time.Time `json:"paid_at"`
	Note     string     `json:"note"`
}

// tgHand is what the platform's own changes to a merchant's 推广金 share:
// the merchant is there and keeps money in the currency, the request is
// done once, a store of the merchant is named on the journal.
func (a *App) tgHand(ctx context.Context, merchantID int64, currency *string, idemKey, what string, req, out any,
	fn func(tx pgx.Tx, branchID int64) error) error {
	*currency = strings.ToUpper(strings.TrimSpace(*currency))
	if err := needIdem(idemKey); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("admin-tg-%s:%d", what, merchantID)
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
		if ok, err := tgBookOf(ctx, tx, merchantID, *currency); err != nil {
			return err
		} else if !ok {
			return ErrValidation("the merchant keeps no money in that currency")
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

// RecordTgReceipt writes money for the ads the platform got itself: booked
// at once, as a confirmed top-up of the platform's, with why.
func (a *App) RecordTgReceipt(ctx context.Context, actor AdminActor, merchantID int64, in TgReceiptInput, idemKey string) (*TgTopup, error) {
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
	err = a.tgHand(ctx, merchantID, &in.Currency, idemKey, "receipt", in, &id, func(tx pgx.Tx, branchID int64) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
			return err
		}
		if in.PaidAt != nil && (in.PaidAt.After(now.Add(10*time.Minute)) || in.PaidAt.Before(now.Add(-feePayOldest))) {
			return ErrValidation("the time it was paid is in the last 90 days")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tg_topups (merchant_id, branch_id, currency, source, amount, method, paid_at, note,
			status, confirmed, decided_by, decided_at, decide_note, created_by)
			VALUES ($1,$2,$3,'platform',$4,$5,$6,$7,'confirmed',$4,$8,now(),$7,$8) RETURNING id`, merchantID, branchID, in.Currency,
			in.Amount, in.Method, in.PaidAt, in.Note, actor.ID).Scan(&id); err != nil {
			return wrap("tg receipt", err)
		}
		if err := bookTgPay(ctx, tx, id, merchantID, branchID, in.Currency, in.Amount, actor, in.Note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.receipt", "tg_topup", id, map[string]any{"merchant": merchantID, "currency": in.Currency,
			"amount": in.Amount, "method": in.Method, "note": in.Note}); err != nil {
			return err
		}
		return tgTopupNote(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgTopup(ctx, id, true)
}

// ---- paid back (TG47) ----

// TgRefund is a merchant asking for what is left of its 推广金 back, and
// what the platform did with it.
type TgRefund struct {
	ID           int64      `json:"id"`
	MerchantID   int64      `json:"merchant_id"`
	MerchantName string     `json:"merchant_name"`
	BranchID     int64      `json:"branch_id"`
	Currency     string     `json:"currency"`
	Amount       int64      `json:"amount"`
	SendTo       string     `json:"send_to"`
	Note         string     `json:"note"`
	Status       string     `json:"status"` // asked, paid, rejected, withdrawn, revoked
	Paid         *int64     `json:"paid,omitempty"`
	PaidOn       *string    `json:"paid_on,omitempty"`
	TransferRef  string     `json:"transfer_ref"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	DecideNote   string     `json:"decide_note"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokeNote   string     `json:"revoke_note"`
	By           string     `json:"by"`
	DecidedBy    string     `json:"decided_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

const tgRefundCols = `r.id, r.merchant_id, m.name, r.branch_id, r.currency, r.amount, r.send_to, r.note, r.status, r.paid,
	to_char(r.paid_on, 'YYYY-MM-DD'), r.transfer_ref, r.decided_at, r.decide_note, r.revoked_at, r.revoke_note,
	COALESCE(u.display_name, ''), COALESCE(d.display_name, ''), r.created_at`

const tgRefundFrom = ` FROM tg_refunds r JOIN merchants m ON m.id = r.merchant_id LEFT JOIN users u ON u.id = r.created_by
	LEFT JOIN users d ON d.id = r.decided_by`

func scanTgRefund(row pgx.Row, platform bool) (*TgRefund, error) {
	var r TgRefund
	err := row.Scan(&r.ID, &r.MerchantID, &r.MerchantName, &r.BranchID, &r.Currency, &r.Amount, &r.SendTo, &r.Note, &r.Status, &r.Paid,
		&r.PaidOn, &r.TransferRef, &r.DecidedAt, &r.DecideNote, &r.RevokedAt, &r.RevokeNote, &r.By, &r.DecidedBy, &r.CreatedAt)
	if !platform {
		r.DecidedBy = ""
	}
	return &r, err
}

// TgRefundList is a page of requests to be paid back, newest first.
type TgRefundList struct {
	Refunds []*TgRefund `json:"refunds"`
	More    bool        `json:"more"`
	// Waiting is how many the platform has not decided yet (the platform's list).
	Waiting int `json:"waiting"`
}

func (a *App) listTgRefunds(ctx context.Context, platform bool, where string, args ...any) (*TgRefundList, error) {
	out := &TgRefundList{Refunds: []*TgRefund{}}
	err := rowsEach(ctx, a.DB, `SELECT `+tgRefundCols+tgRefundFrom+` WHERE `+where+` ORDER BY r.id DESC LIMIT `+fmt.Sprint(tgPage+1),
		args, func(row pgx.Rows) error {
			r, err := scanTgRefund(row, platform)
			if err == nil {
				out.Refunds = append(out.Refunds, r)
			}
			return err
		})
	if len(out.Refunds) > tgPage {
		out.Refunds, out.More = out.Refunds[:tgPage], true
	}
	return out, err
}

func (a *App) tgRefund(ctx context.Context, id int64, platform bool) (*TgRefund, error) {
	r, err := scanTgRefund(a.DB.QueryRow(ctx, `SELECT `+tgRefundCols+tgRefundFrom+` WHERE r.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return r, err
}

// AdminTgRefunds lists the requests to be paid back: status "" is all,
// merchantID 0 every merchant's.
func (a *App) AdminTgRefunds(ctx context.Context, status string, merchantID, before int64) (*TgRefundList, error) {
	switch status {
	case "", "asked", "paid", "rejected", "withdrawn", "revoked":
	default:
		return nil, ErrValidation("status is asked, paid, rejected, withdrawn or revoked")
	}
	out, err := a.listTgRefunds(ctx, true, `($1 = '' OR r.status = $1) AND ($2::bigint = 0 OR r.merchant_id = $2)
		AND ($3::bigint = 0 OR r.id < $3)`, status, merchantID, before)
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_refunds WHERE status = 'asked'`).Scan(&out.Waiting)
	return out, err
}

// TgRefundAsk is what a merchant's owner asks back: so much of a currency
// (at most what is to spare), and where the platform sends it.
type TgRefundAsk struct {
	Currency string `json:"currency"` // "": the store's
	Amount   int64  `json:"amount"`
	SendTo   string `json:"send_to"`
	Note     string `json:"note"`
}

// AskTgRefund is a store's owner asking for 推广金 back (TG47). Nothing is
// booked until the platform sent it; one request waits at a time, and
// while it waits the merchant's plans in the currency stop (no ads, a
// card shown before costs nothing), so what is asked stays there.
func (a *App) AskTgRefund(ctx context.Context, u *User, branchID int64, idemKey string, in TgRefundAsk) (*TgRefund, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	in.Currency, in.SendTo, in.Note = strings.ToUpper(strings.TrimSpace(in.Currency)), strings.TrimSpace(in.SendTo), strings.TrimSpace(in.Note)
	if in.Currency == "" {
		in.Currency = b.Currency
	}
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much to pay back")
	}
	if n := len([]rune(in.SendTo)); n < 2 || n > 200 {
		return nil, ErrValidation("say where to send it: the bank or wallet, the name and the account, in at most 200 characters")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("tg-refund:%d", b.MerchantID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &id); err != nil || replayed {
			return err
		}
		if ok, err := tgBookOf(ctx, tx, b.MerchantID, in.Currency); err != nil {
			return err
		} else if !ok {
			return ErrValidation("the merchant keeps no money in that currency")
		}
		bal, _, err := tgPair(ctx, tx, acctTgOut, b.MerchantID, branchID, in.Currency)
		if err != nil {
			return err
		}
		var waiting int64
		err = tx.QueryRow(ctx, `SELECT id FROM tg_refunds WHERE merchant_id = $1 AND currency = $2 AND status = 'asked'`, b.MerchantID,
			in.Currency).Scan(&waiting)
		if err == nil {
			return ErrD(http.StatusConflict, "TG_REFUND_WAITING", "a request to pay the 推广金 back waits for the platform already",
				map[string]any{"id": waiting})
		} else if !isNoRows(err) {
			return err
		}
		avail, err := tgAvailable(ctx, tx, bal, b.MerchantID, in.Currency)
		if err != nil {
			return err
		}
		if in.Amount > avail {
			return errTgShort("TG_SHORT", "more than the 推广金 holds cannot be paid back", avail, in.Currency)
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tg_refunds (merchant_id, branch_id, currency, amount, send_to, note, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, b.MerchantID, branchID, in.Currency, in.Amount, in.SendTo, in.Note, u.ID).
			Scan(&id); err != nil {
			return wrap("tg refund", err)
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "tg.refund_asked", map[string]any{"refund": id,
			"amount": in.Amount, "currency": in.Currency}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgRefund(ctx, id, false)
}

// errTgRefundDecided: the request is not waiting any more.
func errTgRefundDecided(status string) *Error {
	return ErrD(http.StatusConflict, "TG_REFUND_DECIDED", "this request is not waiting any more: look again", map[string]any{"status": status})
}

// WithdrawTgRefund takes back a request the platform has not decided yet.
func (a *App) WithdrawTgRefund(ctx context.Context, u *User, branchID, id int64) (*TgRefund, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT r.status FROM tg_refunds r WHERE r.id = $1
			AND r.merchant_id = (SELECT b.merchant_id FROM branches b WHERE b.id = $2) FOR UPDATE OF r`, id, branchID).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "withdrawn" {
			return nil // pressed twice
		}
		if status != "asked" {
			return errTgRefundDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_refunds SET status = 'withdrawn', decided_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "tg.refund_withdrawn", map[string]any{"refund": id})
	})
	if err != nil {
		return nil, err
	}
	return a.tgRefund(ctx, id, false)
}

// TgRefundPay is what the platform sent back: the day, the transfer's
// reference, and so much (0: what was asked) with why when it is less.
type TgRefundPay struct {
	Amount      int64  `json:"amount"`
	PaidOn      string `json:"paid_on"`
	TransferRef string `json:"transfer_ref"`
	Note        string `json:"note"`
}

// PayTgRefund books what the platform sent back for a request (TG47),
// once: tg_balance −x, tg_out +x, under the request's own key. At most what
// was asked, and what the 推广金 holds.
func (a *App) PayTgRefund(ctx context.Context, actor AdminActor, id int64, in TgRefundPay, idemKey string) (*TgRefund, error) {
	in.TransferRef, in.Note = strings.TrimSpace(in.TransferRef), strings.TrimSpace(in.Note)
	if err := paidOnOK(in.PaidOn); err != nil {
		return nil, err
	}
	if in.TransferRef == "" || len([]rune(in.TransferRef)) > 100 {
		return nil, ErrValidation("give the transfer reference")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if in.Amount < 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much was sent")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var r TgRefund
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, amount, status FROM tg_refunds WHERE id = $1 FOR UPDATE`, id).
			Scan(&r.MerchantID, &r.BranchID, &r.Currency, &r.Amount, &r.Status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tg-refund-pay:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &done); err != nil || replayed {
			return err
		}
		if r.Status != "asked" {
			return errTgRefundDecided(r.Status)
		}
		x := r.Amount
		if in.Amount > 0 {
			x = in.Amount
		}
		if x > r.Amount {
			return errTgShort("TG_REFUND_OVER", "no more than was asked is paid back", r.Amount, r.Currency)
		}
		if x != r.Amount && in.Note == "" {
			return ErrValidation("write why less than was asked is paid back")
		}
		bal, out, err := tgPair(ctx, tx, acctTgOut, r.MerchantID, r.BranchID, r.Currency)
		if err != nil {
			return err
		}
		avail, err := tgAvailable(ctx, tx, bal, r.MerchantID, r.Currency)
		if err != nil {
			return err
		}
		if x > avail {
			return errTgShort("TG_SHORT", "more than the 推广金 holds cannot be paid back", avail, r.Currency)
		}
		note := in.Note
		if note == "" {
			note = in.TransferRef
		}
		if err := postNew(ctx, tx, journal{Kind: "tg_refund", Idem: fmt.Sprintf("tg_refund:%d", id), BranchID: r.BranchID,
			Currency: r.Currency, Actor: Actor{Type: "admin", ID: actor.ID}, Note: note}, posting{bal.ID, -x}, posting{out.ID, x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_refunds SET status = 'paid', paid = $2, paid_on = $3::date, transfer_ref = $4, decided_by = $5,
			decided_at = now(), decide_note = $6 WHERE id = $1`, id, x, in.PaidOn, in.TransferRef, actor.ID, in.Note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.refund_paid", "tg_refund", id, map[string]any{"merchant": r.MerchantID,
			"currency": r.Currency, "asked": r.Amount, "paid": x, "paid_on": in.PaidOn, "ref": in.TransferRef, "note": in.Note,
			"balance_before": bal.Balance, "balance_after": bal.Balance - x}); err != nil {
			return err
		}
		if err := tgRefundNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgRefund(ctx, id, true)
}

// RejectTgRefund turns a request down with why: nothing is booked.
func (a *App) RejectTgRefund(ctx context.Context, actor AdminActor, id int64, note string) (*TgRefund, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, was string
		var merchant int64
		err := tx.QueryRow(ctx, `SELECT status, decide_note, merchant_id FROM tg_refunds WHERE id = $1 FOR UPDATE`, id).Scan(&status, &was, &merchant)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "rejected" && was == note {
			return nil // pressed twice
		}
		if status != "asked" {
			return errTgRefundDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_refunds SET status = 'rejected', decided_by = $2, decided_at = now(), decide_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.refund_rejected", "tg_refund", id, map[string]any{"merchant": merchant, "note": note}); err != nil {
			return err
		}
		return tgRefundNote(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgRefund(ctx, id, true)
}

// RevokeTgRefund takes back a payment back that was written by mistake
// (nothing was sent, or to the wrong merchant): a journal the other way,
// the first one stays as it was; the money is in the 推广金 again.
func (a *App) RevokeTgRefund(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgRefund, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var r TgRefund
		var x *int64
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, status, paid FROM tg_refunds WHERE id = $1 FOR UPDATE`, id).
			Scan(&r.MerchantID, &r.BranchID, &r.Currency, &r.Status, &x)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tg-refund-revoke:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(note), &done); err != nil || replayed {
			return err
		}
		if r.Status != "paid" || x == nil {
			return errTgRefundDecided(r.Status)
		}
		var first int64
		if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("tg_refund:%d", id)).Scan(&first); err != nil {
			return wrap("the payment back's journal", err)
		}
		bal, out, err := tgPair(ctx, tx, acctTgOut, r.MerchantID, r.BranchID, r.Currency)
		if err != nil {
			return err
		}
		if err := postNew(ctx, tx, journal{Kind: "tg_refund_revoke", Idem: fmt.Sprintf("tg_refund_revoke:%d", id), BranchID: r.BranchID,
			Currency: r.Currency, Actor: Actor{Type: "admin", ID: actor.ID}, Note: note, Reverses: first},
			posting{bal.ID, *x}, posting{out.ID, -*x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_refunds SET status = 'revoked', revoked_by = $2, revoked_at = now(), revoke_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tg.refund_revoked", "tg_refund", id, map[string]any{"merchant": r.MerchantID,
			"currency": r.Currency, "amount": *x, "note": note}); err != nil {
			return err
		}
		if err := tgRefundNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgRefund(ctx, id, true)
}

// ---- reading it ----

// TgWallet is a merchant's 推广金 of one currency, from the books.
type TgWallet struct {
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name,omitempty"`
	Currency     string `json:"currency"`
	// Available is what may be spent or taken out now; Balance is what the
	// books hold (the clicks of the hour not booked yet, Pending, are not
	// off it).
	Available int64 `json:"available"`
	Balance   int64 `json:"balance"`
	Pending   int64 `json:"pending"`
	// Balance = PaidIn + FromBalance − Spent − PaidBack (W73).
	PaidIn      int64 `json:"paid_in"`
	FromBalance int64 `json:"from_balance"`
	Spent       int64 `json:"spent"`
	PaidBack    int64 `json:"paid_back"`
}

func (a *App) tgWallets(ctx context.Context, platform bool, where string, args ...any) ([]TgWallet, error) {
	out := []TgWallet{}
	err := rowsEach(ctx, a.DB, `SELECT w.merchant_id, m.name, w.currency,
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_balance'), 0), -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_paid'), 0),
			-COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_from_mb'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_spent'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tg_out'), 0),
			(SELECT COALESCE(sum(c.price), 0)::bigint FROM tg_clicks c WHERE c.merchant_id = w.merchant_id AND c.currency = w.currency
				AND c.charged AND c.journal_id IS NULL AND c.backed_at IS NULL)
		FROM wallet_accounts w JOIN merchants m ON m.id = w.merchant_id
		WHERE starts_with(w.kind, 'tg_') AND `+where+`
		GROUP BY w.merchant_id, m.name, w.currency ORDER BY 4 DESC, m.name, w.merchant_id, w.currency LIMIT 1000`, args, func(r pgx.Rows) error {
		var t TgWallet
		if err := r.Scan(&t.MerchantID, &t.MerchantName, &t.Currency, &t.Balance, &t.PaidIn, &t.FromBalance, &t.Spent, &t.PaidBack, &t.Pending); err != nil {
			return err
		}
		t.Available = t.Balance - t.Pending
		if !platform {
			t.MerchantName = ""
		}
		out = append(out, t)
		return nil
	})
	return out, err
}

// TgLine is a line of a 推广金's book: what a journal did to what it holds.
type TgLine struct {
	ID        int64     `json:"id"` // to go on from (before)
	JournalID int64     `json:"journal_id"`
	Kind      string    `json:"kind"`
	Amount    int64     `json:"amount"`
	After     int64     `json:"after"`
	Note      string    `json:"note"`
	By        string    `json:"by,omitempty"`
	At        time.Time `json:"at"`
	// Of is the top-up, request or withdrawal it books (its key's number); 0
	// of an hour's clicks (TgcLine.Of).
	Of int64 `json:"of"`
}

const tgLinePage = 200

// tgLines is a page of a merchant's book of a currency, the newest first:
// before 0 is the first page, else the lines written before that one; more
// says there are older ones.
func (a *App) tgLines(ctx context.Context, platform bool, merchantID int64, currency string, before int64) ([]TgLine, bool, error) {
	out := []TgLine{}
	err := rowsEach(ctx, a.DB, `SELECT p.id, j.id, j.kind, p.amount, p.balance_after, j.note, COALESCE(u.display_name, ''), j.created_at,
			CASE WHEN j.kind = 'tg_charge' THEN 0 ELSE COALESCE(substring(j.idem_key from ':([0-9]+)$')::bigint, 0) END
		FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id JOIN wallet_journals j ON j.id = p.journal_id
		LEFT JOIN users u ON u.id = j.actor_id AND j.actor_type = 'admin'
		WHERE w.merchant_id = $1 AND w.currency = $2 AND w.kind = 'tg_balance' AND ($3::bigint = 0 OR p.id < $3)
		ORDER BY p.id DESC LIMIT `+fmt.Sprint(tgLinePage+1), []any{merchantID, currency, before}, func(r pgx.Rows) error {
		var l TgLine
		if err := r.Scan(&l.ID, &l.JournalID, &l.Kind, &l.Amount, &l.After, &l.Note, &l.By, &l.At, &l.Of); err != nil {
			return err
		}
		if !platform {
			l.By = ""
		}
		out = append(out, l)
		return nil
	})
	if len(out) > tgLinePage {
		return out[:tgLinePage], true, err
	}
	return out, false, err
}

// TgBefore is where each list of a page of 推广金 goes on from (its last
// row's id); 0: its first page.
type TgBefore struct {
	Lines   int64
	Topups  int64
	Refunds int64
}

// TgPage is a store's page of its merchant's 推广金: every currency's
// wallet, and of one (the store's unless asked) its book, its top-ups and
// its requests to be paid back.
type TgPage struct {
	Currency string     `json:"currency"`
	Timezone string     `json:"timezone"` // the store's, for the times on the page
	Wallets  []TgWallet `json:"wallets"`
	Lines    []TgLine   `json:"lines"`
	// LinesMore: there are older lines than these.
	LinesMore bool          `json:"lines_more"`
	Topups    *TgTopupList  `json:"topups"`
	Refunds   *TgRefundList `json:"refunds"`
	// Balance and FeeDue are the merchant's two other books with the
	// platform in the currency, shown beside it and never set against it.
	MerchantBalance int64 `json:"merchant_balance"`
	FeeDue          int64 `json:"fee_due"`
}

// MerchantTg is the store's page of its merchant's 推广金, each list from
// where before says.
func (a *App) MerchantTg(ctx context.Context, branchID int64, currency string, before TgBefore) (*TgPage, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &TgPage{Currency: strings.ToUpper(strings.TrimSpace(currency)), Timezone: b.Timezone}
	if out.Currency == "" {
		out.Currency = b.Currency
	}
	if out.Wallets, err = a.tgWallets(ctx, false, `w.merchant_id = $1`, b.MerchantID); err != nil {
		return nil, err
	}
	if out.Lines, out.LinesMore, err = a.tgLines(ctx, false, b.MerchantID, out.Currency, before.Lines); err != nil {
		return nil, err
	}
	if out.Topups, err = a.listTgTopups(ctx, false, `p.merchant_id = $1 AND p.currency = $2 AND ($3::bigint = 0 OR p.id < $3)`,
		b.MerchantID, out.Currency, before.Topups); err != nil {
		return nil, err
	}
	if out.Refunds, err = a.listTgRefunds(ctx, false, `r.merchant_id = $1 AND r.currency = $2 AND ($3::bigint = 0 OR r.id < $3)`,
		b.MerchantID, out.Currency, before.Refunds); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'mb_balance'
			AND w.currency = $2), 0), COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'fee_due'
			AND w.currency = $2), 0)`, b.MerchantID, out.Currency).Scan(&out.MerchantBalance, &out.FeeDue)
	return out, err
}

// TgBoard is the platform's page of the merchants' 推广金.
type TgBoard struct {
	Wallets []TgWallet `json:"wallets"`
	// Lines: one merchant's book of one currency, when both are asked.
	Lines []TgLine `json:"lines,omitempty"`
	// LinesMore: there are older ones than these.
	LinesMore bool `json:"lines_more,omitempty"`
	Topups    int  `json:"topups_waiting"`
	Refunds   int  `json:"refunds_waiting"`
}

// AdminTgWallets lists every merchant's 推广金, the largest first; q:
// merchants whose name has it; merchantID above 0: that merchant's only,
// and with a currency its book (before: the lines older than that one).
func (a *App) AdminTgWallets(ctx context.Context, q string, merchantID int64, currency string, before int64) (*TgBoard, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 60 {
		return nil, ErrValidation("the search is at most 60 characters")
	}
	out := &TgBoard{}
	var err error
	if out.Wallets, err = a.tgWallets(ctx, true, `($1 = '' OR strpos(lower(m.name), lower($1)) > 0) AND ($2 = 0 OR m.id = $2)`,
		q, merchantID); err != nil {
		return nil, err
	}
	if currency = strings.ToUpper(strings.TrimSpace(currency)); merchantID > 0 && currency != "" {
		if out.Lines, out.LinesMore, err = a.tgLines(ctx, true, merchantID, currency, before); err != nil {
			return nil, err
		}
	}
	err = a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM tg_topups WHERE status = 'submitted'),
		(SELECT count(*) FROM tg_refunds WHERE status = 'asked')`).Scan(&out.Topups, &out.Refunds)
	return out, err
}

// ---- telling the merchant ----

func tgHolds(ctx context.Context, q Querier, merchantID int64, currency string) (int64, error) {
	var bal int64
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1
		AND w.kind = 'tg_balance' AND w.currency = $2), 0)`, merchantID, currency).Scan(&bal)
	return bal, wrap("the 推广金 of a merchant", err)
}

// tgTopupNote tells the merchant what the platform did with a top-up, as it
// is once the transaction is in: queued with the change, so that a request
// cut off does not lose it, and asked for again with the same key nothing
// more is said (review bea0966 B50a-4, B50a-17).
func tgTopupNote(ctx context.Context, tx pgx.Tx, id int64) error {
	p, err := scanTgTopup(tx.QueryRow(ctx, `SELECT `+tgTopupCols+tgTopupFrom+` WHERE p.id = $1`, id), true)
	if err != nil {
		return wrap("推广金 top-up note", err)
	}
	holds, err := tgHolds(ctx, tx, p.MerchantID, p.Currency)
	if err != nil {
		return err
	}
	left := fmtMoney(holds, p.Currency)
	var zh, en string
	switch p.Status {
	case "confirmed":
		x := fmtMoney(*p.Confirmed, p.Currency)
		if p.Source == "platform" {
			zh = fmt.Sprintf("【推广金】平台记了一笔收款 %s（%s，%s），已充进推广金。推广金现在 %s。", x, p.Method, p.Note, left)
			en = fmt.Sprintf("[Ads credit] The platform wrote down %s received (%s, %s) and put it into your ads credit. It holds %s now.",
				x, p.Method, p.Note, left)
		} else {
			zh = fmt.Sprintf("【推广金】你转的 %s 平台已确认到账，充进推广金。推广金现在 %s。", x, left)
			en = fmt.Sprintf("[Ads credit] The platform confirmed your transfer of %s and put it into your ads credit. It holds %s now.", x, left)
		}
	case "rejected":
		zh = fmt.Sprintf("【推广金】你提交的转账充值 %s 平台没有确认：%s。", fmtMoney(p.Amount, p.Currency), p.DecideNote)
		en = fmt.Sprintf("[Ads credit] The platform did not confirm your top-up of %s: %s.", fmtMoney(p.Amount, p.Currency), p.DecideNote)
	case "revoked":
		x := fmtMoney(*p.Confirmed, p.Currency)
		zh = fmt.Sprintf("【推广金】之前确认的充值 %s 已撤销：%s。推广金现在 %s。", x, p.RevokeNote, left)
		en = fmt.Sprintf("[Ads credit] The top-up of %s confirmed before was taken back: %s. Your ads credit holds %s now.", x, p.RevokeNote, left)
	default:
		return nil
	}
	return feeNoteTx(ctx, tx, p.MerchantID, zh+"\n"+en)
}

// tgRefundNote tells the merchant what the platform did with a request to
// be paid back.
func tgRefundNote(ctx context.Context, tx pgx.Tx, id int64) error {
	r, err := scanTgRefund(tx.QueryRow(ctx, `SELECT `+tgRefundCols+tgRefundFrom+` WHERE r.id = $1`, id), true)
	if err != nil {
		return wrap("推广金 refund note", err)
	}
	holds, err := tgHolds(ctx, tx, r.MerchantID, r.Currency)
	if err != nil {
		return err
	}
	left := fmtMoney(holds, r.Currency)
	var zh, en string
	switch r.Status {
	case "paid":
		x, day := fmtMoney(*r.Paid, r.Currency), ""
		if r.PaidOn != nil {
			day = *r.PaidOn
		}
		zh = fmt.Sprintf("【推广金】平台已退回推广金 %s（%s，流水号 %s）。推广金现在 %s。", x, day, r.TransferRef, left)
		en = fmt.Sprintf("[Ads credit] The platform paid %s of your ads credit back (%s, reference %s). It holds %s now.", x, day, r.TransferRef, left)
	case "rejected":
		zh = fmt.Sprintf("【推广金】你申请退回的 %s 平台没有办理：%s。", fmtMoney(r.Amount, r.Currency), r.DecideNote)
		en = fmt.Sprintf("[Ads credit] The platform did not pay back the %s you asked for: %s.", fmtMoney(r.Amount, r.Currency), r.DecideNote)
	case "revoked":
		x := fmtMoney(*r.Paid, r.Currency)
		zh = fmt.Sprintf("【推广金】之前记的退回 %s 已撤销：%s。推广金现在 %s。", x, r.RevokeNote, left)
		en = fmt.Sprintf("[Ads credit] The payment back of %s written before was taken back: %s. Your ads credit holds %s now.", x, r.RevokeNote, left)
	default:
		return nil
	}
	return feeNoteTx(ctx, tx, r.MerchantID, zh+"\n"+en)
}
