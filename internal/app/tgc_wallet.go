package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 个人推广金 (docs/LISTING_ADS_DESIGN.md §8.2, TG93–TG97;
// docs/BALANCE_CHECK.md W80, W83, W84): what a person pays ahead for their
// 推一推 in the plaza's channels. A book of its own, one per person and
// currency, the person's (customer_id) and of no store or merchant: paid
// first and spent after, never below 0, used for nothing but 推一推 (not
// for orders, not moved to anyone, not to a merchant's 推广金, not to or
// from a store's balance or stored value). Money comes in only by a
// transfer the platform found in its account, and leaves by the clicks (the
// second batch's second part) and by what the platform pays back, only to
// the account the person paid from. The platform gives none away (TG96).

const (
	acctTgcBalance = "tgc_balance" // what it holds now (≥ 0)
	acctTgcPaid    = "tgc_paid"    // what transfers brought in (≤ 0)
	acctTgcSpent   = "tgc_spent"   // what the clicks took, less those given back (≥ 0)
	acctTgcOut     = "tgc_out"     // what the platform paid back to the person (≥ 0)

	// the sealed account a person paid from (vault purpose "payer")
	tgcPayerPurpose = "payer"
)

// tgcPayerWhat binds a sealed account to its person: copied to another
// person's row it does not open.
func tgcPayerWhat(customerID int64) string { return fmt.Sprintf("tgc_payer:%d", customerID) }

// tgcPair opens (and locks, after the person's row) tgc_balance and one
// more account of a person's 推广金 of a currency.
func tgcPair(ctx context.Context, tx pgx.Tx, other string, customerID int64, currency string) (bal, acct *walletAcct, err error) {
	if bal, err = bookAccount(ctx, tx, acctTgcBalance, 0, 0, customerID, currency); err != nil {
		return nil, nil, err
	}
	acct, err = bookAccount(ctx, tx, other, 0, 0, customerID, currency)
	return bal, acct, err
}

// tgcAvailable is what of a held 推广金 may be spent or taken out: what it
// holds less the clicks paid for and not booked yet (TG93, as the
// merchants', tgAvailable).
func tgcAvailable(ctx context.Context, q Querier, bal *walletAcct, customerID int64, currency string) (int64, error) {
	pending, err := tgcPending(ctx, q, customerID, currency)
	return bal.Balance - pending, err
}

// tgcPending is what a person's clicks paid for and not booked yet come to
// (their 推一推's, tg_boost_ads.go).
func tgcPending(ctx context.Context, q Querier, customerID int64, currency string) (int64, error) {
	var v int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(price), 0)::bigint FROM tgc_clicks WHERE customer_id = $1 AND currency = $2 AND charged
		AND journal_id IS NULL AND backed_at IS NULL`, customerID, currency).Scan(&v)
	return v, err
}

// TgcLimits are a currency's limits of a person's 推广金 (TG94, Q9).
type TgcLimits struct {
	Currency string `json:"currency"`
	TopupMin int64  `json:"topup_min"`
	TopupMax int64  `json:"topup_max"`
	Cap      int64  `json:"cap"`
	MinDaily int64  `json:"min_daily"`
}

func tgcLimitsOf(ctx context.Context, q Querier, currency string) (*TgcLimits, error) {
	l := TgcLimits{Currency: currency}
	err := q.QueryRow(ctx, `SELECT topup_min, topup_max, cap, min_daily FROM tgc_limits WHERE currency = $1`, currency).
		Scan(&l.TopupMin, &l.TopupMax, &l.Cap, &l.MinDaily)
	if isNoRows(err) {
		return nil, nil
	}
	return &l, err
}

func tgcAllLimits(ctx context.Context, q Querier) ([]TgcLimits, error) {
	out := []TgcLimits{}
	err := rowsEach(ctx, q, `SELECT currency, topup_min, topup_max, cap, min_daily FROM tgc_limits ORDER BY currency`, nil,
		func(r pgx.Rows) error {
			var l TgcLimits
			if err := r.Scan(&l.Currency, &l.TopupMin, &l.TopupMax, &l.Cap, &l.MinDaily); err != nil {
				return err
			}
			out = append(out, l)
			return nil
		})
	return out, err
}

// tgcCurrencies are the currencies a person's 推广金 can be in: those of
// the platform's stores, of the floors of its ads and of its accounts to
// pay to. Any other is a slip of the pen, and every person would be offered
// it (review bea0966 F25a-30).
func tgcCurrencies(ctx context.Context, q Querier) ([]string, error) {
	out := []string{}
	err := rowsEach(ctx, q, `SELECT currency FROM tg_floors UNION SELECT currency FROM fee_pay_accounts WHERE active
		UNION SELECT currency FROM branches WHERE deleted_at IS NULL UNION SELECT currency FROM tgc_limits ORDER BY 1`, nil, func(r pgx.Rows) error {
		var c string
		if err := r.Scan(&c); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// SetTgcLimits writes a currency's limits (§9.4): the platform's, with its
// line in the platform's log.
func (a *App) SetTgcLimits(ctx context.Context, actor AdminActor, in TgcLimits) ([]TgcLimits, error) {
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if can, err := tgcCurrencies(ctx, a.DB); err != nil {
		return nil, err
	} else if !slices.Contains(can, in.Currency) {
		return nil, ErrD(http.StatusUnprocessableEntity, "TGC_CURRENCY", "a currency the platform has stores, ads or an account to pay to in",
			map[string]any{"currencies": can})
	}
	if in.TopupMin <= 0 || in.TopupMax < in.TopupMin || in.Cap < in.TopupMax || in.Cap > moneyMax || in.MinDaily <= 0 || in.MinDaily > in.Cap {
		return nil, ErrValidation("the least top-up is above 0, the most at least the least, what it holds at most at least the most top-up, the least a day above 0")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		was, err := tgcLimitsOf(ctx, tx, in.Currency)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tgc_limits (currency, topup_min, topup_max, cap, min_daily, updated_by, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,now()) ON CONFLICT (currency) DO UPDATE SET topup_min = EXCLUDED.topup_min,
				topup_max = EXCLUDED.topup_max, cap = EXCLUDED.cap, min_daily = EXCLUDED.min_daily, updated_by = EXCLUDED.updated_by,
				updated_at = now()`, in.Currency, in.TopupMin, in.TopupMax, in.Cap, in.MinDaily, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tgc.limits", "tgc_limits", 0, map[string]any{"before": was, "after": in})
	})
	if err != nil {
		return nil, err
	}
	return tgcAllLimits(ctx, a.DB)
}

// ---- the photo of a transfer (TG94, W83) ----

// tgcProofsLeft is how many photos a person may have sent with no top-up.
const tgcProofsLeft = 10

const tgcProofLoose = `NOT EXISTS (SELECT 1 FROM tgc_topups t WHERE t.proof_file = f.id)`

// tgcProofCleanup drops the photos no top-up was sent with: the page was
// closed, or another one was picked. They show a bank's account.
var tgcProofCleanup = []string{`DELETE FROM fee_files f WHERE f.kind = 'proof' AND f.customer_id IS NOT NULL
	AND f.created_at < now() - interval '1 day' AND ` + tgcProofLoose}

// AddTgcProof keeps a person's photo of a transfer before the top-up is
// sent: its bytes' fingerprint with it, so that the same picture uploaded
// again is found used (shotUsed).
func (a *App) AddTgcProof(ctx context.Context, customerID int64, up Upload) (int64, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the picture must be a JPEG of at most 600 KB")
	}
	up.By = UploadActor{Type: "customer", ID: customerID}
	// a person has so many not sent with a top-up yet; those left over go
	// after a day (tgcProofCleanup; review bea0966 B50d-16)
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM fee_files f WHERE f.customer_id = $1 AND f.kind = 'proof' AND `+tgcProofLoose, customerID).Scan(&left); err != nil {
		return 0, err
	}
	if left >= tgcProofsLeft {
		return 0, Err(http.StatusTooManyRequests, "TOO_MANY_REQUESTS", "too many photos not used yet: send the top-up with one, or try again tomorrow")
	}
	f, err := a.place(ctx, "tgc_proof", 0, up, jpegOnly)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.DB.QueryRow(ctx, `INSERT INTO fee_files (kind, customer_id, image, object, sha256) VALUES ('proof',$1,$2,$3,$4) RETURNING id`,
		customerID, f.Data, f.Object, a.shotSum(ctx, up.Data, f.Object)).Scan(&id)
	return id, err
}

// shotSum is a picture's sha256: of its bytes, or read back from the object
// store when it went there straight; nil when it cannot be read.
func (a *App) shotSum(ctx context.Context, data []byte, object *string) []byte {
	if len(data) == 0 && object != nil {
		data = a.objectBytes(ctx, *object)
	}
	if len(data) == 0 {
		return nil
	}
	s := sha256.Sum256(data)
	return s[:]
}

// shotUsed holds a photo's fingerprint and says whether the same picture
// is the photo of a transfer sent in before, in any of the three books
// (服务费付款、商家推广金、个人推广金, W83): those of a person's top-ups
// to anyone's, theirs or a merchant's; a merchant's to a person's (two of
// one merchant are of one upload, W76). sameAll: look in all three books
// (a person's photo), else in the persons' only (a merchant's). A transfer
// taken back or turned down before anything was booked does not count: its
// photo may be sent in again (a wrong amount; review bea0966 B50d-2).
func shotUsed(ctx context.Context, tx pgx.Tx, fileID int64, sameAll bool) (bool, error) {
	var sum []byte
	if err := tx.QueryRow(ctx, `SELECT sha256 FROM fee_files WHERE id = $1`, fileID).Scan(&sum); err != nil || sum == nil {
		return false, err
	}
	// two sent at once with the same picture, uploaded twice, wait for each other
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('tg-shot:' || encode($1::bytea, 'hex'), 0))`, sum); err != nil {
		return false, err
	}
	var used bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tgc_topups t JOIN fee_files f ON f.id = t.proof_file WHERE f.sha256 = $1 AND t.`+shotCounts+`)
		OR ($2 AND (EXISTS (SELECT 1 FROM tg_topups t JOIN fee_files f ON f.id = t.proof_file WHERE f.sha256 = $1 AND t.`+shotCounts+`)
			OR EXISTS (SELECT 1 FROM fee_payments t JOIN fee_files f ON f.id = t.proof_file WHERE f.sha256 = $1 AND t.`+shotCounts+`)))`,
		sum, sameAll).Scan(&used)
	return used, err
}

// shotCounts: a transfer whose photo is used up (TG94, W65, W76, W83): it
// waits, was confirmed, or was confirmed and taken back.
const shotCounts = `status IN ('submitted', 'confirmed', 'revoked')`

// errTgShotUsed: the photo is of a transfer sent in before (B-S102).
var errTgShotUsed = Err(http.StatusConflict, "TG_SHOT_USED",
	"this photo was sent in already (for the platform's fees or for ads): add the photo of this transfer")

// ---- transfers in (TG94, W83) ----

// TgcTopup is money a person transferred to the platform for their 推一推.
type TgcTopup struct {
	ID         int64      `json:"id"`
	CustomerID int64      `json:"customer_id"`
	Currency   string     `json:"currency"`
	Amount     int64      `json:"amount"`
	AccountID  int64      `json:"account_id"`
	Method     string     `json:"method"`
	PaidAt     time.Time  `json:"paid_at"`
	RefTail    string     `json:"ref_tail"`
	PayerTail  string     `json:"payer_tail"`
	Note       string     `json:"note"`
	Status     string     `json:"status"` // submitted, confirmed, rejected, withdrawn, revoked
	Confirmed  *int64     `json:"confirmed,omitempty"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	DecideNote string     `json:"decide_note"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	RevokeNote string     `json:"revoke_note"`
	CreatedAt  time.Time  `json:"created_at"`
	// to the platform only: who it is, who decided
	Name      string `json:"name,omitempty"`
	Phone     string `json:"phone,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
}

const tgcTopupCols = `p.id, p.customer_id, p.currency, p.amount, p.account_id, p.method, p.paid_at, p.ref_tail, p.payer_tail, p.note,
	p.status, p.confirmed, p.decided_at, p.decide_note, p.revoked_at, p.revoke_note, p.created_at, c.nickname, c.phone,
	COALESCE(d.display_name, '')`

const tgcTopupFrom = ` FROM tgc_topups p JOIN customers c ON c.id = p.customer_id LEFT JOIN users d ON d.id = p.decided_by`

func scanTgcTopup(r pgx.Row, platform bool) (*TgcTopup, error) {
	var p TgcTopup
	err := r.Scan(&p.ID, &p.CustomerID, &p.Currency, &p.Amount, &p.AccountID, &p.Method, &p.PaidAt, &p.RefTail, &p.PayerTail, &p.Note,
		&p.Status, &p.Confirmed, &p.DecidedAt, &p.DecideNote, &p.RevokedAt, &p.RevokeNote, &p.CreatedAt, &p.Name, &p.Phone, &p.DecidedBy)
	if platform {
		p.Phone = maskPhone(p.Phone)
	} else {
		p.Name, p.Phone, p.DecidedBy = "", "", ""
	}
	return &p, err
}

// TgcTopupList is a page of a person's top-ups, newest first.
type TgcTopupList struct {
	Topups []*TgcTopup `json:"topups"`
	More   bool        `json:"more"`
	// Waiting is how many the platform has not decided yet (the platform's list).
	Waiting int `json:"waiting"`
}

func (a *App) listTgcTopups(ctx context.Context, platform bool, where string, args ...any) (*TgcTopupList, error) {
	out := &TgcTopupList{Topups: []*TgcTopup{}}
	err := rowsEach(ctx, a.DB, `SELECT `+tgcTopupCols+tgcTopupFrom+` WHERE `+where+` ORDER BY p.id DESC LIMIT `+fmt.Sprint(tgPage+1),
		args, func(r pgx.Rows) error {
			p, err := scanTgcTopup(r, platform)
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

func (a *App) tgcTopup(ctx context.Context, id int64, platform bool) (*TgcTopup, error) {
	p, err := scanTgcTopup(a.DB.QueryRow(ctx, `SELECT `+tgcTopupCols+tgcTopupFrom+` WHERE p.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// AdminTgcTopups lists the persons' top-ups: status "" is all, customerID
// 0 everyone's.
func (a *App) AdminTgcTopups(ctx context.Context, status string, customerID, before int64) (*TgcTopupList, error) {
	switch status {
	case "", "submitted", "confirmed", "rejected", "withdrawn", "revoked":
	default:
		return nil, ErrValidation("status is submitted, confirmed, rejected, withdrawn or revoked")
	}
	out, err := a.listTgcTopups(ctx, true, `($1 = '' OR p.status = $1) AND ($2::bigint = 0 OR p.customer_id = $2)
		AND ($3::bigint = 0 OR p.id < $3)`, status, customerID, before)
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM tgc_topups WHERE status = 'submitted'`).Scan(&out.Waiting)
	return out, err
}

// TgcTopupProof is the photo sent with a top-up: to its person
// (customerID) or the platform (0).
func (a *App) TgcTopupProof(ctx context.Context, customerID, id int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM tgc_topups p JOIN fee_files f ON f.id = p.proof_file
		WHERE p.id = $1 AND ($2::bigint = 0 OR p.customer_id = $2)`, id, customerID)
}

// TgcPayAccountQR is the picture of the code of an account the platform is
// paid on, to a person: of an active one.
func (a *App) TgcPayAccountQR(ctx context.Context, id int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM fee_pay_accounts a JOIN fee_files f ON f.id = a.qr_file
		WHERE a.id = $1 AND a.active`, id)
}

// TgcTopupInput is what a person says of a transfer they made for their
// 推一推: to which of the platform's accounts, from which of theirs (the
// platform pays back only to it), the photo of it.
type TgcTopupInput struct {
	Amount    int64      `json:"amount"`
	AccountID int64      `json:"account_id"`
	PaidAt    *time.Time `json:"paid_at"`
	RefTail   string     `json:"ref_tail"`
	Payer     string     `json:"payer"`
	ProofID   int64      `json:"proof_id"`
	Note      string     `json:"note"`
}

var tgcPayerChars = regexp.MustCompile(`[0-9A-Za-z]`)

// tgcPayerTail is the last characters of an account (its letters and
// digits) shown on the pages: at most 4.
func tgcPayerTail(payer string) string {
	cs := tgcPayerChars.FindAllString(payer, -1)
	if len(cs) > 4 {
		cs = cs[len(cs)-4:]
	}
	return strings.Join(cs, "")
}

// SubmitTgcTopup is a person saying they transferred money to the platform
// for their 推一推 (TG94). Nothing is booked: the platform confirms what
// arrived first (a photo can be made up). The currency is the account's.
func (a *App) SubmitTgcTopup(ctx context.Context, customerID int64, idemKey string, in TgcTopupInput) (*TgcTopup, error) {
	in.RefTail, in.Note, in.Payer = strings.TrimSpace(in.RefTail), strings.TrimSpace(in.Note), strings.TrimSpace(in.Payer)
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much was sent")
	}
	if !feeRefTail.MatchString(in.RefTail) {
		return nil, ErrValidation("give the last 4 characters of the transfer's reference")
	}
	if n := len([]rune(in.Payer)); n < 4 || n > 100 || len(tgcPayerTail(in.Payer)) < 4 {
		return nil, ErrValidation("say which account it was sent from (the GCash or Maya number, or the bank and the account number): it is paid back only there")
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
	payer, err := a.seal(ctx, tgcPayerPurpose, tgcPayerWhat(customerID), []byte(in.Payer))
	if err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("tgc-topup:%d", customerID)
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
		var title, currency string
		err := tx.QueryRow(ctx, `SELECT title, currency FROM fee_pay_accounts WHERE id = $1 AND active`, in.AccountID).Scan(&title, &currency)
		if isNoRows(err) {
			return Err(http.StatusUnprocessableEntity, "FEE_PAY_ACCOUNT", "that way to pay is not offered any more: pick another")
		} else if err != nil {
			return err
		}
		lim, err := tgcLimitsOf(ctx, tx, currency)
		if err != nil {
			return err
		}
		if lim == nil {
			return ErrValidation("推一推 is not offered in that currency")
		}
		if in.Amount < lim.TopupMin || in.Amount > lim.TopupMax {
			return ErrD(http.StatusUnprocessableEntity, "TGC_TOPUP_LIMIT", "a top-up is at least and at most so much",
				map[string]any{"min": lim.TopupMin, "max": lim.TopupMax, "currency": currency})
		}
		// what it holds, with what waits to be confirmed, stays within its cap
		bal, _, err := tgcPair(ctx, tx, acctTgcPaid, customerID, currency)
		if err != nil {
			return err
		}
		var waiting int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM tgc_topups WHERE customer_id = $1 AND currency = $2
			AND status = 'submitted'`, customerID, currency).Scan(&waiting); err != nil {
			return err
		}
		if bal.Balance+waiting+in.Amount > lim.Cap {
			return ErrD(http.StatusConflict, "TGC_CAP", "the 推广金 holds at most so much: top up less",
				map[string]any{"cap": lim.Cap, "most": max(lim.Cap-bal.Balance-waiting, 0), "currency": currency})
		}
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fee_files WHERE id = $1 AND kind = 'proof' AND customer_id = $2 FOR UPDATE)`,
			in.ProofID, customerID).Scan(&mine); err != nil {
			return err
		}
		if !mine {
			return ErrValidation("add a photo of the transfer")
		}
		var usedHere bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tgc_topups WHERE proof_file = $1 AND `+shotCounts+`)`, in.ProofID).Scan(&usedHere); err != nil {
			return err
		}
		if used, err := shotUsed(ctx, tx, in.ProofID, true); err != nil {
			return err
		} else if used || usedHere {
			return errTgShotUsed
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tgc_topups (customer_id, currency, amount, account_id, method, paid_at, ref_tail, proof_file,
			payer, payer_tail, note) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, customerID, currency, in.Amount, in.AccountID,
			title, in.PaidAt, in.RefTail, in.ProofID, payer, tgcPayerTail(in.Payer), in.Note).Scan(&id); err != nil {
			return wrap("tgc top-up", err)
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcTopup(ctx, id, false)
}

// errTgcTopupDecided: the top-up is not waiting any more.
func errTgcTopupDecided(status string) *Error {
	return ErrD(http.StatusConflict, "TG_TOPUP_DECIDED", "this top-up is not waiting any more: look again", map[string]any{"status": status})
}

// WithdrawTgcTopup takes back a top-up the platform has not decided yet
// (a wrong amount, the wrong photo): the person sends it again.
func (a *App) WithdrawTgcTopup(ctx context.Context, customerID, id int64) (*TgcTopup, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM tgc_topups WHERE id = $1 AND customer_id = $2 FOR UPDATE`, id, customerID).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "withdrawn" {
			return nil // pressed twice
		}
		if status != "submitted" {
			return errTgcTopupDecided(status)
		}
		_, err = tx.Exec(ctx, `UPDATE tgc_topups SET status = 'withdrawn', decided_at = now() WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.tgcTopup(ctx, id, false)
}

// ConfirmTgcTopup books a top-up the platform found in its account, once
// (W83): tgc_balance +x, tgc_paid −x under the top-up's own key; at what
// the person said, or at what arrived when that is another amount (above
// 0, with why). More than they said, more than one top-up may be or more
// than the 推广金 holds at most (TG94) is likely a digit too many: it is
// asked once more (TGC_CONFIRM_MORE) and booked when the administrator is
// sure, for what arrived is booked whatever it is (review bea0966 B50d-13).
func (a *App) ConfirmTgcTopup(ctx context.Context, actor AdminActor, id, amount int64, note string, sure bool, idemKey string) (*TgcTopup, error) {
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
		var p TgcTopup
		err := tx.QueryRow(ctx, `SELECT customer_id, currency, amount, status FROM tgc_topups WHERE id = $1 FOR UPDATE`, id).
			Scan(&p.CustomerID, &p.Currency, &p.Amount, &p.Status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tgc-topup-confirm:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]any{amount, note, sure}), &done); err != nil || replayed {
			return err
		}
		if p.Status != "submitted" {
			return errTgcTopupDecided(p.Status)
		}
		x := p.Amount
		if amount > 0 {
			x = amount
		}
		if x != p.Amount && note == "" {
			return ErrValidation("write why it is another amount than the person said")
		}
		bal, paid, err := tgcPair(ctx, tx, acctTgcPaid, p.CustomerID, p.Currency)
		if err != nil {
			return err
		}
		lim, err := tgcLimitsOf(ctx, tx, p.Currency)
		if err != nil {
			return err
		}
		if !sure && x != p.Amount && (x > p.Amount || lim != nil && (x > lim.TopupMax || bal.Balance+x > lim.Cap)) {
			d := map[string]any{"said": p.Amount, "amount": x, "after": bal.Balance + x, "currency": p.Currency}
			if lim != nil {
				d["max"], d["cap"] = lim.TopupMax, lim.Cap
			}
			return ErrD(http.StatusConflict, "TGC_CONFIRM_MORE", "more than the person said, or than a top-up or the 推广金 may be: look at it once more", d)
		}
		if err := postNew(ctx, tx, journal{Kind: "tgc_pay", Idem: fmt.Sprintf("tgc_pay:%d", id), Currency: p.Currency,
			Actor: Actor{Type: "admin", ID: actor.ID}, Note: cmp.Or(note, "转账到账")}, posting{bal.ID, x}, posting{paid.ID, -x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tgc_topups SET status = 'confirmed', confirmed = $2, decided_by = $3, decided_at = clock_timestamp(),
			decide_note = $4 WHERE id = $1`, id, x, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.topup_confirmed", "tgc_topup", id, map[string]any{"customer": p.CustomerID,
			"currency": p.Currency, "said": p.Amount, "confirmed": x, "note": note, "balance_before": bal.Balance,
			"balance_after": bal.Balance + x}); err != nil {
			return err
		}
		if err := tgcTopupNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcTopup(ctx, id, true)
}

// RejectTgcTopup sends a top-up back with why (nothing arrived, the photo
// is of something else): nothing is booked.
func (a *App) RejectTgcTopup(ctx context.Context, actor AdminActor, id int64, note string) (*TgcTopup, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, was string
		var customer int64
		err := tx.QueryRow(ctx, `SELECT status, decide_note, customer_id FROM tgc_topups WHERE id = $1 FOR UPDATE`, id).Scan(&status, &was, &customer)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "rejected" && was == note {
			return nil // pressed twice
		}
		if status != "submitted" {
			return errTgcTopupDecided(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE tgc_topups SET status = 'rejected', decided_by = $2, decided_at = now(), decide_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.topup_rejected", "tgc_topup", id, map[string]any{"customer": customer, "note": note}); err != nil {
			return err
		}
		return tgcTopupNote(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcTopup(ctx, id, true)
}

// RevokeTgcTopup takes back a top-up that was confirmed by mistake (W83):
// a journal the other way, the first one stays as it was. What was spent of
// it cannot come back: the 推广金 must have it to spare (TG_REVOKE_SHORT,
// B-S101); the platform then keeps the person off and corrects it another
// way.
func (a *App) RevokeTgcTopup(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgcTopup, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var p TgcTopup
		var x *int64
		err := tx.QueryRow(ctx, `SELECT customer_id, currency, status, confirmed FROM tgc_topups WHERE id = $1 FOR UPDATE`, id).
			Scan(&p.CustomerID, &p.Currency, &p.Status, &x)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tgc-topup-revoke:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(note), &done); err != nil || replayed {
			return err
		}
		if p.Status != "confirmed" || x == nil {
			return errTgcTopupDecided(p.Status)
		}
		var first int64
		if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("tgc_pay:%d", id)).Scan(&first); err != nil {
			return wrap("the top-up's journal", err)
		}
		bal, paid, err := tgcPair(ctx, tx, acctTgcPaid, p.CustomerID, p.Currency)
		if err != nil {
			return err
		}
		avail, err := tgcAvailable(ctx, tx, bal, p.CustomerID, p.Currency)
		if err != nil {
			return err
		}
		if avail < *x {
			return errTgShort("TG_REVOKE_SHORT", "the 推广金 does not hold this much any more (what was spent cannot come back): correct it another way",
				avail, p.Currency)
		}
		if err := postNew(ctx, tx, journal{Kind: "tgc_pay_revoke", Idem: fmt.Sprintf("tgc_pay_revoke:%d", id), Currency: p.Currency,
			Actor: Actor{Type: "admin", ID: actor.ID}, Note: note, Reverses: first}, posting{bal.ID, -*x}, posting{paid.ID, *x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tgc_topups SET status = 'revoked', revoked_by = $2, revoked_at = clock_timestamp(), revoke_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.topup_revoked", "tgc_topup", id, map[string]any{"customer": p.CustomerID,
			"currency": p.Currency, "amount": *x, "note": note, "balance_before": bal.Balance, "balance_after": bal.Balance - *x}); err != nil {
			return err
		}
		// a request that waits to be paid back to this transfer's account has
		// nowhere to go (TG95: only to an account that paid): it is turned
		// down, and asked again it goes to the top-up confirmed last of those
		// that stand (review bea0966 B50d-3). Of an account closed since, the platform asks for what is left and
		// nothing else (tgcClosedBack), whichever transfer the request goes
		// back to: it asks for less now, and a request for nothing goes, or
		// it could be paid no more nor turned down (review 1184f67 B50a…-2)
		var dropped int64
		gone := tgcPayerGone
		err = tx.QueryRow(ctx, `UPDATE tgc_refunds SET status = 'rejected', decided_by = $2, decided_at = clock_timestamp(),
				decide_note = CASE WHEN topup_id = $1 THEN $3 ELSE $4 END
			WHERE customer_id = $5 AND currency = $6 AND status = 'asked' AND (topup_id = $1
				OR $7 <= 0 AND EXISTS (SELECT 1 FROM customers c WHERE c.id = $5 AND c.closed_at IS NOT NULL))
			RETURNING id, decide_note`, id, actor.ID, tgcPayerGone, tgcNothingLeft, p.CustomerID, p.Currency, avail-*x).Scan(&dropped, &gone)
		if err != nil && !isNoRows(err) {
			return err
		}
		if dropped != 0 {
			if err := adminAudit(ctx, tx, actor, "tgc.refund_rejected", "tgc_refund", dropped, map[string]any{"customer": p.CustomerID,
				"note": gone, "topup": id}); err != nil {
				return err
			}
		}
		if err := tgcClosedBack(ctx, tx, p.CustomerID, p.Currency); err != nil {
			return err
		}
		if err := tgcTopupNote(ctx, tx, id); err != nil {
			return err
		}
		if dropped != 0 {
			if err := tgcRefundNote(ctx, tx, dropped); err != nil {
				return err
			}
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcTopup(ctx, id, true)
}

// tgcPayerGone is why a request to be paid back is turned down when the
// transfer whose account it was to go to is taken back.
const tgcPayerGone = "要转回去的那笔充值已经撤销，请重新申请 / the transfer it was to go back to was taken back: ask again"

// tgcNothingLeft is why the platform's request for a closed account goes when
// the top-up taken back left nothing to pay back.
const tgcNothingLeft = "充值撤销以后账上没有可以退的了 / nothing is left to pay back after a top-up was taken back"

// tgcClosedBack asks for what came back to the 推广金 of an account closed
// since (a payment back the bank returned, a click given back), or was left
// by one of less than was asked, on the person's behalf, for they can sign in no more and the platform pays only
// what was asked: to the account of the top-up confirmed last, all there is
// to spare; one that waits already is changed to it (more came back, or a
// top-up was taken back). An open account's
// person asks when they like. The person is held (tgcPair) by the caller
// (review bea0966 B50d-5).
func tgcClosedBack(ctx context.Context, tx pgx.Tx, customerID int64, currency string) error {
	bal, _, err := tgcPair(ctx, tx, acctTgcOut, customerID, currency)
	if err != nil {
		return err
	}
	var closed bool
	if err := tx.QueryRow(ctx, `SELECT closed_at IS NOT NULL FROM customers WHERE id = $1`, customerID).Scan(&closed); err != nil || !closed {
		return err
	}
	avail, err := tgcAvailable(ctx, tx, bal, customerID, currency)
	if err != nil || avail <= 0 {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE tgc_refunds SET amount = $3 WHERE customer_id = $1 AND currency = $2 AND status = 'asked'`, customerID, currency, avail)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	topup, tail, err := tgcLastTopup(ctx, tx, customerID, currency)
	if err != nil {
		return err
	}
	if topup == 0 {
		return Err(http.StatusConflict, "TGC_NO_PAYER", "the account is closed and no transfer of it stands: there is no account to pay this back to")
	}
	_, err = tx.Exec(ctx, `INSERT INTO tgc_refunds (customer_id, currency, amount, topup_id, payer_tail, note, created_at)
		VALUES ($1,$2,$3,$4,$5,'账号已注销，平台代为申请 / account closed: asked by the platform',clock_timestamp())`, customerID, currency, avail, topup, tail)
	return err
}

// TgcPayer is the whole account a top-up was sent from, to the platform
// (to pay back to it), each look at it in the platform's log.
type TgcPayer struct {
	TopupID int64  `json:"topup_id"`
	Payer   string `json:"payer"`
}

// AdminTgcPayer opens the account a top-up was sent from.
func (a *App) AdminTgcPayer(ctx context.Context, actor AdminActor, id int64) (*TgcPayer, error) {
	var customer int64
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT customer_id, payer FROM tgc_topups WHERE id = $1`, id).Scan(&customer, &sealed)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	plain, err := a.open(ctx, tgcPayerWhat(customer), sealed)
	if err != nil {
		return nil, err
	}
	if err := adminAudit(ctx, a.DB, actor, "tgc.payer_read", "tgc_topup", id, map[string]any{"customer": customer}); err != nil {
		return nil, err
	}
	return &TgcPayer{TopupID: id, Payer: string(plain)}, nil
}

// ---- paid back (TG95, W83) ----

// TgcRefund is a person asking for what is left of their 推广金 back, and
// what the platform did with it: sent only to the account of the top-up
// confirmed last (TopupID, PayerTail).
type TgcRefund struct {
	ID          int64      `json:"id"`
	CustomerID  int64      `json:"customer_id"`
	Currency    string     `json:"currency"`
	Amount      int64      `json:"amount"`
	TopupID     int64      `json:"topup_id"`
	PayerTail   string     `json:"payer_tail"`
	Note        string     `json:"note"`
	Status      string     `json:"status"` // asked, paid, rejected, withdrawn, revoked
	Paid        *int64     `json:"paid,omitempty"`
	PaidOn      *string    `json:"paid_on,omitempty"`
	TransferRef string     `json:"transfer_ref"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
	DecideNote  string     `json:"decide_note"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	RevokeNote  string     `json:"revoke_note"`
	CreatedAt   time.Time  `json:"created_at"`
	Name        string     `json:"name,omitempty"`
	Phone       string     `json:"phone,omitempty"`
	DecidedBy   string     `json:"decided_by,omitempty"`
}

const tgcRefundCols = `r.id, r.customer_id, r.currency, r.amount, r.topup_id, r.payer_tail, r.note, r.status, r.paid,
	to_char(r.paid_on, 'YYYY-MM-DD'), r.transfer_ref, r.decided_at, r.decide_note, r.revoked_at, r.revoke_note, r.created_at,
	c.nickname, c.phone, COALESCE(d.display_name, '')`

const tgcRefundFrom = ` FROM tgc_refunds r JOIN customers c ON c.id = r.customer_id LEFT JOIN users d ON d.id = r.decided_by`

func scanTgcRefund(row pgx.Row, platform bool) (*TgcRefund, error) {
	var r TgcRefund
	err := row.Scan(&r.ID, &r.CustomerID, &r.Currency, &r.Amount, &r.TopupID, &r.PayerTail, &r.Note, &r.Status, &r.Paid, &r.PaidOn,
		&r.TransferRef, &r.DecidedAt, &r.DecideNote, &r.RevokedAt, &r.RevokeNote, &r.CreatedAt, &r.Name, &r.Phone, &r.DecidedBy)
	if platform {
		r.Phone = maskPhone(r.Phone)
	} else {
		r.Name, r.Phone, r.DecidedBy = "", "", ""
	}
	return &r, err
}

// TgcRefundList is a page of requests to be paid back, newest first.
type TgcRefundList struct {
	Refunds []*TgcRefund `json:"refunds"`
	More    bool         `json:"more"`
	Waiting int          `json:"waiting"`
}

func (a *App) listTgcRefunds(ctx context.Context, platform bool, where string, args ...any) (*TgcRefundList, error) {
	out := &TgcRefundList{Refunds: []*TgcRefund{}}
	err := rowsEach(ctx, a.DB, `SELECT `+tgcRefundCols+tgcRefundFrom+` WHERE `+where+` ORDER BY r.id DESC LIMIT `+fmt.Sprint(tgPage+1),
		args, func(row pgx.Rows) error {
			r, err := scanTgcRefund(row, platform)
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

func (a *App) tgcRefund(ctx context.Context, id int64, platform bool) (*TgcRefund, error) {
	r, err := scanTgcRefund(a.DB.QueryRow(ctx, `SELECT `+tgcRefundCols+tgcRefundFrom+` WHERE r.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return r, err
}

// AdminTgcRefunds lists the persons' requests to be paid back.
func (a *App) AdminTgcRefunds(ctx context.Context, status string, customerID, before int64) (*TgcRefundList, error) {
	switch status {
	case "", "asked", "paid", "rejected", "withdrawn", "revoked":
	default:
		return nil, ErrValidation("status is asked, paid, rejected, withdrawn or revoked")
	}
	out, err := a.listTgcRefunds(ctx, true, `($1 = '' OR r.status = $1) AND ($2::bigint = 0 OR r.customer_id = $2)
		AND ($3::bigint = 0 OR r.id < $3)`, status, customerID, before)
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM tgc_refunds WHERE status = 'asked'`).Scan(&out.Waiting)
	return out, err
}

// tgcLastTopup is a person's top-up of a currency confirmed last, whose
// account what is paid back goes to (TG95): none, 0.
func tgcLastTopup(ctx context.Context, q Querier, customerID int64, currency string) (id int64, tail string, err error) {
	err = q.QueryRow(ctx, `SELECT id, payer_tail FROM tgc_topups WHERE customer_id = $1 AND currency = $2 AND status = 'confirmed'
		ORDER BY decided_at DESC, id DESC LIMIT 1`, customerID, currency).Scan(&id, &tail)
	if isNoRows(err) {
		return 0, "", nil
	}
	return id, tail, err
}

// TgcRefundAsk is what a person asks back: so much of a currency (0: all
// that is left).
type TgcRefundAsk struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	Note     string `json:"note"`
}

// AskTgcRefund is a person asking for their 推广金 back (TG95), at any
// time. Nothing is booked until the platform sent it; one request waits at
// a time, and while it waits their 推一推 stop (no ads, a card shown before
// costs nothing), so what is asked stays there. It goes back to the
// account of the top-up confirmed last, never elsewhere.
func (a *App) AskTgcRefund(ctx context.Context, customerID int64, idemKey string, in TgcRefundAsk) (*TgcRefund, error) {
	in.Currency, in.Note = strings.ToUpper(strings.TrimSpace(in.Currency)), strings.TrimSpace(in.Note)
	if len(in.Currency) != 3 {
		return nil, ErrValidation("say which currency")
	}
	if in.Amount < 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much to pay back")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("tgc-refund:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &id); err != nil || replayed {
			return err
		}
		bal, _, err := tgcPair(ctx, tx, acctTgcOut, customerID, in.Currency)
		if err != nil {
			return err
		}
		var waiting int64
		err = tx.QueryRow(ctx, `SELECT id FROM tgc_refunds WHERE customer_id = $1 AND currency = $2 AND status = 'asked'`, customerID,
			in.Currency).Scan(&waiting)
		if err == nil {
			return ErrD(http.StatusConflict, "TG_REFUND_WAITING", "a request to pay the 推广金 back waits for the platform already",
				map[string]any{"id": waiting})
		} else if !isNoRows(err) {
			return err
		}
		avail, err := tgcAvailable(ctx, tx, bal, customerID, in.Currency)
		if err != nil {
			return err
		}
		x := in.Amount
		if x == 0 {
			x = avail
		}
		if x <= 0 || x > avail {
			return errTgShort("TG_SHORT", "more than the 推广金 holds cannot be paid back", avail, in.Currency)
		}
		topup, tail, err := tgcLastTopup(ctx, tx, customerID, in.Currency)
		if err != nil {
			return err
		}
		if topup == 0 {
			return Err(http.StatusConflict, "TGC_NO_PAYER", "no transfer of yours was confirmed: there is no account to pay it back to, ask the platform")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tgc_refunds (customer_id, currency, amount, topup_id, payer_tail, note, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,clock_timestamp()) RETURNING id`, customerID, in.Currency, x, topup, tail, in.Note).Scan(&id); err != nil {
			return wrap("tgc refund", err)
		}
		// 推一推 stop first (TG95): nothing more is taken while it is paid back
		if err := tgcStopAll(ctx, tx, customerID, in.Currency, "refund", "", 0); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcRefund(ctx, id, false)
}

// errTgcRefundDecided: the request is not waiting any more.
func errTgcRefundDecided(status string) *Error {
	return ErrD(http.StatusConflict, "TG_REFUND_DECIDED", "this request is not waiting any more: look again", map[string]any{"status": status})
}

// WithdrawTgcRefund takes back a request the platform has not decided yet.
func (a *App) WithdrawTgcRefund(ctx context.Context, customerID, id int64) (*TgcRefund, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM tgc_refunds WHERE id = $1 AND customer_id = $2 FOR UPDATE`, id, customerID).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "withdrawn" {
			return nil
		}
		if status != "asked" {
			return errTgcRefundDecided(status)
		}
		_, err = tx.Exec(ctx, `UPDATE tgc_refunds SET status = 'withdrawn', decided_at = now() WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.tgcRefund(ctx, id, false)
}

// PayTgcRefund books what the platform sent back for a request (TG95),
// once: tgc_balance −x, tgc_out +x, under the request's own key; at most
// what was asked and what the 推广金 holds, to the request's account only
// (the top-up confirmed last when it was asked, W83).
func (a *App) PayTgcRefund(ctx context.Context, actor AdminActor, id int64, in TgRefundPay, idemKey string) (*TgcRefund, error) {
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
		var r TgcRefund
		var stands bool
		err := tx.QueryRow(ctx, `SELECT customer_id, currency, amount, status, EXISTS (SELECT 1 FROM tgc_topups t WHERE t.id = topup_id
				AND t.status = 'confirmed') FROM tgc_refunds WHERE id = $1 FOR UPDATE`, id).
			Scan(&r.CustomerID, &r.Currency, &r.Amount, &r.Status, &stands)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tgc-refund-pay:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &done); err != nil || replayed {
			return err
		}
		if r.Status != "asked" {
			return errTgcRefundDecided(r.Status)
		}
		// only to an account that paid (TG95): the transfer still stands
		if !stands {
			return Err(http.StatusConflict, "TGC_PAYER_GONE", "the transfer this was to go back to was taken back: turn the request down, and ask for a new one")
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
		bal, out, err := tgcPair(ctx, tx, acctTgcOut, r.CustomerID, r.Currency)
		if err != nil {
			return err
		}
		avail, err := tgcAvailable(ctx, tx, bal, r.CustomerID, r.Currency)
		if err != nil {
			return err
		}
		if x > avail {
			return errTgShort("TG_SHORT", "more than the 推广金 holds cannot be paid back", avail, r.Currency)
		}
		if err := postNew(ctx, tx, journal{Kind: "tgc_refund", Idem: fmt.Sprintf("tgc_refund:%d", id), Currency: r.Currency,
			Actor: Actor{Type: "admin", ID: actor.ID}, Note: cmp.Or(in.Note, in.TransferRef)}, posting{bal.ID, -x}, posting{out.ID, x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tgc_refunds SET status = 'paid', paid = $2, paid_on = $3::date, transfer_ref = $4, decided_by = $5,
			decided_at = clock_timestamp(), decide_note = $6 WHERE id = $1`, id, x, in.PaidOn, in.TransferRef, actor.ID, in.Note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.refund_paid", "tgc_refund", id, map[string]any{"customer": r.CustomerID,
			"currency": r.Currency, "asked": r.Amount, "paid": x, "paid_on": in.PaidOn, "ref": in.TransferRef, "note": in.Note,
			"balance_before": bal.Balance, "balance_after": bal.Balance - x}); err != nil {
			return err
		}
		// less than was asked, to an account closed since: the rest is asked
		// back for it too (TG95)
		if err := tgcClosedBack(ctx, tx, r.CustomerID, r.Currency); err != nil {
			return err
		}
		if err := tgcRefundNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcRefund(ctx, id, true)
}

// RejectTgcRefund turns a request down with why: nothing is booked.
func (a *App) RejectTgcRefund(ctx context.Context, actor AdminActor, id int64, note string) (*TgcRefund, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, was string
		var customer int64
		var closed bool
		err := tx.QueryRow(ctx, `SELECT r.status, r.decide_note, r.customer_id, c.closed_at IS NOT NULL FROM tgc_refunds r
			JOIN customers c ON c.id = r.customer_id WHERE r.id = $1 FOR UPDATE OF r`, id).Scan(&status, &was, &customer, &closed)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "rejected" && was == note {
			return nil
		}
		if status != "asked" {
			return errTgcRefundDecided(status)
		}
		if closed { // turned down, nobody could ask for it again
			return Err(http.StatusConflict, "TGC_CLOSED", "the account is closed: what is left goes back to it, this cannot be turned down")
		}
		if _, err := tx.Exec(ctx, `UPDATE tgc_refunds SET status = 'rejected', decided_by = $2, decided_at = now(), decide_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.refund_rejected", "tgc_refund", id, map[string]any{"customer": customer, "note": note}); err != nil {
			return err
		}
		return tgcRefundNote(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcRefund(ctx, id, true)
}

// RevokeTgcRefund takes back a payment back written by mistake (nothing
// was sent, or the bank returned it): a journal the other way, the first
// stays; the money is in the 推广金 again. Of an account closed since, it is
// asked back again at once (tgcClosedBack).
func (a *App) RevokeTgcRefund(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgcRefund, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var r TgcRefund
		var x *int64
		err := tx.QueryRow(ctx, `SELECT customer_id, currency, status, paid FROM tgc_refunds WHERE id = $1 FOR UPDATE`, id).
			Scan(&r.CustomerID, &r.Currency, &r.Status, &x)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("tgc-refund-revoke:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(note), &done); err != nil || replayed {
			return err
		}
		if r.Status != "paid" || x == nil {
			return errTgcRefundDecided(r.Status)
		}
		var first int64
		if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("tgc_refund:%d", id)).Scan(&first); err != nil {
			return wrap("the payment back's journal", err)
		}
		bal, out, err := tgcPair(ctx, tx, acctTgcOut, r.CustomerID, r.Currency)
		if err != nil {
			return err
		}
		if err := postNew(ctx, tx, journal{Kind: "tgc_refund_revoke", Idem: fmt.Sprintf("tgc_refund_revoke:%d", id), Currency: r.Currency,
			Actor: Actor{Type: "admin", ID: actor.ID}, Note: note, Reverses: first}, posting{bal.ID, *x}, posting{out.ID, -*x}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tgc_refunds SET status = 'revoked', revoked_by = $2, revoked_at = now(), revoke_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.refund_revoked", "tgc_refund", id, map[string]any{"customer": r.CustomerID,
			"currency": r.Currency, "amount": *x, "note": note}); err != nil {
			return err
		}
		if err := tgcClosedBack(ctx, tx, r.CustomerID, r.Currency); err != nil {
			return err
		}
		if err := tgcRefundNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcRefund(ctx, id, true)
}

// ---- reading it ----

// TgcWallet is a person's 推广金 of one currency, from the books.
type TgcWallet struct {
	CustomerID int64  `json:"customer_id"`
	Name       string `json:"name,omitempty"`
	Phone      string `json:"phone,omitempty"`
	Currency   string `json:"currency"`
	// Available is what may be spent or taken out now; Balance is what the
	// books hold (the clicks of the hour not booked yet, Pending, are not
	// off it).
	Available int64 `json:"available"`
	Balance   int64 `json:"balance"`
	Pending   int64 `json:"pending"`
	// Balance = PaidIn − Spent − PaidBack (W80).
	PaidIn   int64 `json:"paid_in"`
	Spent    int64 `json:"spent"`
	PaidBack int64 `json:"paid_back"`
}

func (a *App) tgcWallets(ctx context.Context, platform bool, where string, args ...any) ([]TgcWallet, error) {
	out := []TgcWallet{}
	err := rowsEach(ctx, a.DB, `SELECT w.customer_id, c.nickname, c.phone, w.currency,
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_balance'), 0), -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_paid'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_spent'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'tgc_out'), 0)
		FROM wallet_accounts w JOIN customers c ON c.id = w.customer_id
		WHERE starts_with(w.kind, 'tgc_') AND `+where+`
		GROUP BY w.customer_id, c.nickname, c.phone, w.currency ORDER BY 5 DESC, w.customer_id, w.currency LIMIT 1000`, args,
		func(r pgx.Rows) error {
			var t TgcWallet
			if err := r.Scan(&t.CustomerID, &t.Name, &t.Phone, &t.Currency, &t.Balance, &t.PaidIn, &t.Spent, &t.PaidBack); err != nil {
				return err
			}
			if platform {
				t.Phone = maskPhone(t.Phone)
			} else {
				t.Name, t.Phone = "", ""
			}
			out = append(out, t)
			return nil
		})
	if err != nil {
		return nil, err
	}
	for k := range out {
		if out[k].Pending, err = tgcPending(ctx, a.DB, out[k].CustomerID, out[k].Currency); err != nil {
			return nil, err
		}
		out[k].Available = out[k].Balance - out[k].Pending
	}
	return out, nil
}

// TgcLine is a line of a person's 推广金: what a journal did to what it holds.
type TgcLine struct {
	ID        int64     `json:"id"` // to go on from (before)
	JournalID int64     `json:"journal_id"`
	Kind      string    `json:"kind"`
	Amount    int64     `json:"amount"`
	After     int64     `json:"after"`
	Note      string    `json:"note"`
	By        string    `json:"by,omitempty"`
	At        time.Time `json:"at"`
	// Of is the top-up, request or click it books (its key's number); 0 of an
	// hour's clicks (the number its key may end with is which journal of the
	// hour it is: review 1184f67 B50a…-9).
	Of int64 `json:"of"`
}

// tgcLines is a page of a person's book of a currency, as tgLines.
func (a *App) tgcLines(ctx context.Context, platform bool, customerID int64, currency string, before int64) ([]TgcLine, bool, error) {
	out := []TgcLine{}
	err := rowsEach(ctx, a.DB, `SELECT p.id, j.id, j.kind, p.amount, p.balance_after, j.note, COALESCE(u.display_name, ''), j.created_at,
			CASE WHEN j.kind = 'tgc_charge' THEN 0 ELSE COALESCE(substring(j.idem_key from ':([0-9]+)$')::bigint, 0) END
		FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id JOIN wallet_journals j ON j.id = p.journal_id
		LEFT JOIN users u ON u.id = j.actor_id AND j.actor_type = 'admin'
		WHERE w.customer_id = $1 AND w.currency = $2 AND w.kind = 'tgc_balance' AND ($3::bigint = 0 OR p.id < $3)
		ORDER BY p.id DESC LIMIT `+fmt.Sprint(tgLinePage+1), []any{customerID, currency, before}, func(r pgx.Rows) error {
		var l TgcLine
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

// TgcPage is a person's page of their 推广金 (我的推广, §9.2): every
// currency's wallet, and of one its book, its top-ups and requests back,
// the platform's accounts to pay to, the limits, and the account what is
// left would go back to.
type TgcPage struct {
	Currency  string           `json:"currency"`
	Wallets   []TgcWallet      `json:"wallets"`
	Lines     []TgcLine        `json:"lines"`
	LinesMore bool             `json:"lines_more"`
	Topups    *TgcTopupList    `json:"topups"`
	Refunds   *TgcRefundList   `json:"refunds"`
	Limits    *TgcLimits       `json:"limits"`
	Accounts  []*FeePayAccount `json:"accounts"`
	PayerTail string           `json:"payer_tail"`
	// Currencies are those 推一推 is offered in.
	Currencies []string `json:"currencies"`
}

// MyTgc is a person's page of their 推广金: of a currency ("": the one
// they keep, else the first offered), each list from where before says.
func (a *App) MyTgc(ctx context.Context, customerID int64, currency string, before TgBefore) (*TgcPage, error) {
	out := &TgcPage{Currency: strings.ToUpper(strings.TrimSpace(currency)), Currencies: []string{}}
	var err error
	if out.Wallets, err = a.tgcWallets(ctx, false, `w.customer_id = $1`, customerID); err != nil {
		return nil, err
	}
	all, err := tgcAllLimits(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	for _, l := range all {
		out.Currencies = append(out.Currencies, l.Currency)
	}
	if out.Currency == "" {
		if len(out.Wallets) > 0 {
			out.Currency = out.Wallets[0].Currency
		} else if len(all) > 0 {
			out.Currency = all[0].Currency
		}
	}
	if out.Lines, out.LinesMore, err = a.tgcLines(ctx, false, customerID, out.Currency, before.Lines); err != nil {
		return nil, err
	}
	if out.Topups, err = a.listTgcTopups(ctx, false, `p.customer_id = $1 AND p.currency = $2 AND ($3::bigint = 0 OR p.id < $3)`,
		customerID, out.Currency, before.Topups); err != nil {
		return nil, err
	}
	if out.Refunds, err = a.listTgcRefunds(ctx, false, `r.customer_id = $1 AND r.currency = $2 AND ($3::bigint = 0 OR r.id < $3)`,
		customerID, out.Currency, before.Refunds); err != nil {
		return nil, err
	}
	if out.Limits, err = tgcLimitsOf(ctx, a.DB, out.Currency); err != nil {
		return nil, err
	}
	if out.Accounts, err = a.listFeePayAccounts(ctx, `a.active AND a.currency = $1`, out.Currency); err != nil {
		return nil, err
	}
	_, out.PayerTail, err = tgcLastTopup(ctx, a.DB, customerID, out.Currency)
	return out, err
}

// TgcBoard is the platform's page of the persons' 推广金.
type TgcBoard struct {
	Wallets   []TgcWallet `json:"wallets"`
	Lines     []TgcLine   `json:"lines,omitempty"`
	LinesMore bool        `json:"lines_more,omitempty"`
	Limits    []TgcLimits `json:"limits"`
	// Currencies: those limits may be set in
	Currencies []string `json:"currencies"`
	Topups     int      `json:"topups_waiting"`
	Refunds    int      `json:"refunds_waiting"`
}

// AdminTgcWallets lists every person's 推广金, the largest first; q: whose
// name or number has it; customerID above 0: that person's only, and with
// a currency their book (before: the lines older than that one).
func (a *App) AdminTgcWallets(ctx context.Context, q string, customerID int64, currency string, before int64) (*TgcBoard, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 60 {
		return nil, ErrValidation("the search is at most 60 characters")
	}
	out := &TgcBoard{}
	var err error
	if out.Wallets, err = a.tgcWallets(ctx, true, `($1 = '' OR strpos(lower(c.nickname), lower($1)) > 0 OR strpos(c.phone, $1) > 0)
		AND ($2 = 0 OR c.id = $2)`, q, customerID); err != nil {
		return nil, err
	}
	if currency = strings.ToUpper(strings.TrimSpace(currency)); customerID > 0 && currency != "" {
		if out.Lines, out.LinesMore, err = a.tgcLines(ctx, true, customerID, currency, before); err != nil {
			return nil, err
		}
	}
	if out.Limits, err = tgcAllLimits(ctx, a.DB); err != nil {
		return nil, err
	}
	if out.Currencies, err = tgcCurrencies(ctx, a.DB); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM tgc_topups WHERE status = 'submitted'),
		(SELECT count(*) FROM tgc_refunds WHERE status = 'asked')`).Scan(&out.Topups, &out.Refunds)
	return out, err
}

// ---- telling the person ----

func tgcHolds(ctx context.Context, q Querier, customerID int64, currency string) (int64, error) {
	var bal int64
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.customer_id = $1
		AND w.kind = 'tgc_balance' AND w.currency = $2), 0)`, customerID, currency).Scan(&bal)
	return bal, wrap("the 推广金 of a person", err)
}

// tgcTell leaves the person a message in 我的消息, linking to 我的推广:
// written with the change it tells of, so that a request cut off does not
// lose it (review bea0966 B50a-17).
func tgcTell(ctx context.Context, tx pgx.Tx, customerID int64, zh, en string) error {
	return tell(ctx, tx, customerID, Message{Kind: "wallet", Title: "个人推广金", TitleEn: "Promotion credit", Body: zh, BodyEn: en,
		Link: "/me/promote"})
}

// tgcTopupNote tells the person what the platform did with a top-up, as it
// is once the transaction is in.
func tgcTopupNote(ctx context.Context, tx pgx.Tx, id int64) error {
	p, err := scanTgcTopup(tx.QueryRow(ctx, `SELECT `+tgcTopupCols+tgcTopupFrom+` WHERE p.id = $1`, id), true)
	if err != nil {
		return wrap("个人推广金 top-up note", err)
	}
	holds, err := tgcHolds(ctx, tx, p.CustomerID, p.Currency)
	if err != nil {
		return err
	}
	left := fmtMoney(holds, p.Currency)
	switch p.Status {
	case "confirmed":
		x := fmtMoney(*p.Confirmed, p.Currency)
		return tgcTell(ctx, tx, p.CustomerID, fmt.Sprintf("你转的 %s 平台已确认到账，充进个人推广金。现在有 %s。", x, left),
			fmt.Sprintf("The platform confirmed your transfer of %s and put it into your promotion credit. It holds %s now.", x, left))
	case "rejected":
		x := fmtMoney(p.Amount, p.Currency)
		return tgcTell(ctx, tx, p.CustomerID, fmt.Sprintf("你提交的转账充值 %s 平台没有确认：%s。", x, p.DecideNote),
			fmt.Sprintf("The platform did not confirm your top-up of %s: %s.", x, p.DecideNote))
	case "revoked":
		x := fmtMoney(*p.Confirmed, p.Currency)
		return tgcTell(ctx, tx, p.CustomerID, fmt.Sprintf("之前确认的充值 %s 已撤销：%s。个人推广金现在有 %s。", x, p.RevokeNote, left),
			fmt.Sprintf("The top-up of %s confirmed before was taken back: %s. Your promotion credit holds %s now.", x, p.RevokeNote, left))
	}
	return nil
}

// tgcRefundNote tells the person what the platform did with a request to
// be paid back.
func tgcRefundNote(ctx context.Context, tx pgx.Tx, id int64) error {
	r, err := scanTgcRefund(tx.QueryRow(ctx, `SELECT `+tgcRefundCols+tgcRefundFrom+` WHERE r.id = $1`, id), true)
	if err != nil {
		return wrap("个人推广金 refund note", err)
	}
	holds, err := tgcHolds(ctx, tx, r.CustomerID, r.Currency)
	if err != nil {
		return err
	}
	left := fmtMoney(holds, r.Currency)
	switch r.Status {
	case "paid":
		x, day := fmtMoney(*r.Paid, r.Currency), ""
		if r.PaidOn != nil {
			day = *r.PaidOn
		}
		return tgcTell(ctx, tx, r.CustomerID, fmt.Sprintf("平台已把个人推广金 %s 转回你尾号 %s 的账户（%s，流水号 %s）。现在有 %s。", x, r.PayerTail, day,
			r.TransferRef, left), fmt.Sprintf("The platform sent %s of your promotion credit back to your account ending %s (%s, reference %s). It holds %s now.",
			x, r.PayerTail, day, r.TransferRef, left))
	case "rejected":
		x := fmtMoney(r.Amount, r.Currency)
		return tgcTell(ctx, tx, r.CustomerID, fmt.Sprintf("你申请退回的 %s 平台没有办理：%s。", x, r.DecideNote),
			fmt.Sprintf("The platform did not pay back the %s you asked for: %s.", x, r.DecideNote))
	case "revoked":
		x := fmtMoney(*r.Paid, r.Currency)
		return tgcTell(ctx, tx, r.CustomerID, fmt.Sprintf("之前记的退回 %s 已撤销：%s。个人推广金现在有 %s。", x, r.RevokeNote, left),
			fmt.Sprintf("The payment back of %s written before was taken back: %s. Your promotion credit holds %s now.", x, r.RevokeNote, left))
	}
	return nil
}
