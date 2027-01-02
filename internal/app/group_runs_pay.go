package app

// A 商家拼单 paid first (docs/MERCHANT_GROUP_ORDER_DESIGN.md §20.4, SJ42–SJ47;
// brian 2026-12-23 chose "收款码转账 + 店铺余额"). There is no payment
// gateway: the store puts up the code of each online way it takes (GCash,
// Maya…, the platform's ways of its country), the customer transfers what
// is left to pay and sends a screenshot, and the store says it saw the money
// or not. A balance that covers the whole order pays it as it is placed. At
// the deadline an order neither paid nor waiting for the store to look at its
// screenshot is cancelled; a paid one is accepted with the others.
//
// The money is the engine's as for any order: a transfer the store saw is
// what a staff order marked as paid is (payment_method prepaid, P6), and a
// balance is spent and given back as always (useCredit, closeOrder). Nothing
// here writes to the ledger.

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

const (
	payHolderMax  = 30
	payAccountMax = 40
	payRefMax     = 40
)

var (
	errRunNoCode  = Err(http.StatusConflict, "RUN_NO_CODE", "put up the code of one of the store's online ways first")
	errRunUnpaid  = Err(http.StatusConflict, "RUN_UNPAID", "the group order is paid first: say the transfer came first")
	errRunPaid    = Err(http.StatusConflict, "RUN_PAID", "the order is paid, or its transfer is being looked at: it takes nothing more")
	errRunPayWait = Err(http.StatusConflict, "RUN_PAY_WAITING", "the store is looking at the transfer already")
)

// runPaidSQL says order o needs nothing more paid: the store saw the money,
// or balances paid it all.
const runPaidSQL = `(o.payment_status = 'paid' OR o.total - o.credit_paid - COALESCE(o.amount_received, 0) <= 0)`

// runPayWaitsSQL says the customer of order o sent a transfer the store has
// not looked at yet.
const runPayWaitsSQL = `EXISTS (SELECT 1 FROM order_pay_claims pc WHERE pc.order_id = o.id AND pc.status = 'submitted')`

// runDueSQL is what is left to pay on order o by transfer.
const runDueSQL = `(CASE WHEN o.payment_status = 'paid' THEN 0 ELSE GREATEST(0, o.total - o.credit_paid - COALESCE(o.amount_received, 0)) END)`

// ---- the store's codes (SJ43) ----

// StorePayCode is one of the online ways a store takes and its code.
type StorePayCode struct {
	ChannelID int64             `json:"channel_id"`
	Name      string            `json:"name"`
	Names     map[string]string `json:"names"`
	IconURL   string            `json:"icon_url"`
	// FileID is the code's picture, 0 while it has none
	FileID    int64      `json:"file_id"`
	Holder    string     `json:"holder"`
	Account   string     `json:"account"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// StorePayCodes lists the online ways the store takes, each with its code
// when it put one up.
func (a *App) StorePayCodes(ctx context.Context, branchID int64) ([]StorePayCode, error) {
	return storePayCodes(ctx, a.DB, branchID)
}

func storePayCodes(ctx context.Context, q Querier, branchID int64) ([]StorePayCode, error) {
	opts, err := payOptions(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	out := []StorePayCode{}
	for _, ch := range opts.Channels {
		c := StorePayCode{ChannelID: ch.ID, Name: ch.Name, Names: ch.Names, IconURL: ch.IconURL}
		err := q.QueryRow(ctx, `SELECT file_id, holder, account, updated_at FROM store_pay_codes WHERE branch_id=$1 AND channel_id=$2`,
			branchID, ch.ID).Scan(&c.FileID, &c.Holder, &c.Account, &c.UpdatedAt)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// runPayWays are the store's ways a customer can transfer to: those it
// takes and put a code up for.
func runPayWays(ctx context.Context, q Querier, branchID int64) ([]StorePayCode, error) {
	all, err := storePayCodes(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(c StorePayCode) bool { return c.FileID == 0 }), nil
}

// StorePayCodeIn is a code as the store puts it up.
type StorePayCodeIn struct {
	FileID  int64  `json:"file_id"`
	Holder  string `json:"holder"`
	Account string `json:"account"`
}

// SaveStorePayCode puts up (or changes) the store's code of one of the
// online ways it takes.
func (a *App) SaveStorePayCode(ctx context.Context, branchID, channelID int64, u *User, in StorePayCodeIn) ([]StorePayCode, error) {
	in.Holder, in.Account = strings.TrimSpace(in.Holder), strings.TrimSpace(in.Account)
	if utf8.RuneCountInString(in.Holder) > payHolderMax || utf8.RuneCountInString(in.Account) > payAccountMax {
		return nil, ErrValidation("the account's name is at most 30 characters, its number at most 40")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		codes, err := storePayCodes(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(codes, func(c StorePayCode) bool { return c.ChannelID == channelID }) {
			return ErrValidation("the store does not take that way: turn it on in the pay settings first")
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_pay_files WHERE id=$1 AND branch_id=$2 AND kind='code')`,
			in.FileID, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("send the picture of the code first")
		}
		by := staffActor(u)
		if _, err := tx.Exec(ctx, `INSERT INTO store_pay_codes (branch_id, channel_id, file_id, holder, account, updated_by)
			VALUES ($1,$2,$3,$4,$5,NULLIF($6::bigint, 0))
			ON CONFLICT (branch_id, channel_id) DO UPDATE SET file_id=EXCLUDED.file_id, holder=EXCLUDED.holder, account=EXCLUDED.account,
				updated_by=EXCLUDED.updated_by, updated_at=now()`, branchID, channelID, in.FileID, in.Holder, in.Account, by.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, by, "pay_code.saved", map[string]any{"channel_id": channelID, "holder": in.Holder})
	})
	if err != nil {
		return nil, err
	}
	return a.StorePayCodes(ctx, branchID)
}

// RemoveStorePayCode takes a code down. A run paid first that is open keeps
// the store's other codes; with none left, its customers cannot transfer
// until one is put up again.
func (a *App) RemoveStorePayCode(ctx context.Context, branchID, channelID int64, u *User) ([]StorePayCode, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM store_pay_codes WHERE branch_id=$1 AND channel_id=$2`, branchID, channelID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "pay_code.removed", map[string]any{"channel_id": channelID})
	})
	if err != nil {
		return nil, err
	}
	return a.StorePayCodes(ctx, branchID)
}

// AddStorePayFile keeps a picture: a store's code (by its staff, userID) or
// a customer's screenshot of a transfer to the store (customerID).
func (a *App) AddStorePayFile(ctx context.Context, branchID, userID, customerID int64, up Upload) (int64, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the picture must be a JPEG of at most 600 KB")
	}
	kind, uploadKind := "code", "pay_code"
	var cust *int64
	var by *int64
	if customerID != 0 {
		kind, uploadKind, cust = "proof", "pay_proof", &customerID
	} else {
		by = &userID
	}
	f, err := a.place(ctx, uploadKind, branchID, up, jpegOnly)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.DB.QueryRow(ctx, `INSERT INTO store_pay_files (kind, branch_id, image, object, created_by, customer_id)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, kind, branchID, f.Data, f.Object, by, cust).Scan(&id)
	return id, err
}

// StorePayFile is one of the store's pictures to its staff: a code, or the
// screenshot a customer sent with one of its orders, which only who works
// for the order's brand sees, as the run it is of (§20.3; review d70f746
// B43-16).
func (a *App) StorePayFile(ctx context.Context, u *User, branchID, id int64) (File, error) {
	var kind string
	var brand *int64
	err := a.DB.QueryRow(ctx, `SELECT f.kind, (SELECT o.brand_id FROM order_pay_claims c JOIN orders o ON o.id = c.order_id
			WHERE c.file_id = f.id ORDER BY c.id DESC LIMIT 1)
		FROM store_pay_files f WHERE f.id=$1 AND f.branch_id=$2`, id, branchID).Scan(&kind, &brand)
	if isNoRows(err) {
		return File{}, ErrNotFound
	} else if err != nil {
		return File{}, err
	}
	if kind == "proof" {
		if brand == nil {
			return File{}, ErrNotFound
		}
		if err := groupMayUse(u, branchID, *brand); err != nil {
			return File{}, err
		}
	}
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM store_pay_files f WHERE f.id=$1 AND f.branch_id=$2`, id, branchID)
}

// How long a customer's screenshot of a transfer is kept: one sent with no
// transfer (the page was closed, what was left to pay had changed) a day,
// one the store has looked at runProofDays (review d70f746 B43-28). What
// the store decided, and the reference, stay with the order.
const runProofDays = 90

var runProofCleanup = []string{
	`DELETE FROM store_pay_files f WHERE f.kind = 'proof' AND f.created_at < now() - interval '1 day'
		AND NOT EXISTS (SELECT 1 FROM order_pay_claims c WHERE c.file_id = f.id)`,
	fmt.Sprintf(`DELETE FROM store_pay_files f USING order_pay_claims c WHERE c.file_id = f.id AND f.kind = 'proof'
		AND c.status <> 'submitted' AND c.decided_at < now() - interval '%d days'`, runProofDays),
}

// ---- the customer's side (SJ44, SJ45) ----

// RunPayWay is a way a customer can transfer to the store.
type RunPayWay struct {
	ChannelID int64             `json:"channel_id"`
	Name      string            `json:"name"`
	Names     map[string]string `json:"names"`
	IconURL   string            `json:"icon_url"`
	Holder    string            `json:"holder"`
	Account   string            `json:"account"`
	// Pic changes with the picture: a page that was open keeps showing the
	// one it has for an address it already read (review d70f746 F19-21)
	Pic int64 `json:"pic"`
}

// PayClaim is a transfer a customer said they made.
type PayClaim struct {
	ID        int64  `json:"id"`
	ChannelID int64  `json:"channel_id"`
	Method    string `json:"method"`
	Amount    int64  `json:"amount"`
	Ref       string `json:"ref"`
	// FileID: its screenshot, 0 once it is no longer kept (runProofCleanup)
	FileID    int64      `json:"file_id"`
	Status    string     `json:"status"` // submitted, confirmed, refused
	CreatedAt time.Time  `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

const payClaimCols = `c.id, c.channel_id, c.method, c.amount, c.ref, COALESCE(c.file_id, 0), c.status, c.created_at, c.decided_at`

func scanPayClaim(row pgx.Row) (*PayClaim, error) {
	var c PayClaim
	err := row.Scan(&c.ID, &c.ChannelID, &c.Method, &c.Amount, &c.Ref, &c.FileID, &c.Status, &c.CreatedAt, &c.DecidedAt)
	if isNoRows(err) {
		return nil, nil
	}
	return &c, err
}

// lastPayClaim is the latest transfer said of an order, nil when none.
func lastPayClaim(ctx context.Context, q Querier, orderID int64) (*PayClaim, error) {
	return scanPayClaim(q.QueryRow(ctx, `SELECT `+payClaimCols+` FROM order_pay_claims c WHERE c.order_id=$1 ORDER BY c.id DESC LIMIT 1`, orderID))
}

// RunPay is what an order of a run paid first needs paid, for its page.
type RunPay struct {
	// Due is what is left to pay by transfer; Paid: nothing is
	Due  int64 `json:"due"`
	Paid bool  `json:"paid"`
	// Ways are the store's codes to transfer to, while something is due
	Ways []RunPayWay `json:"ways"`
	// Claim is the latest transfer the customer said they made
	Claim    *PayClaim `json:"claim,omitempty"`
	ClosesAt time.Time `json:"closes_at"`
}

// runPayOf is an order's RunPay, nil when it is of no run paid first.
func runPayOf(ctx context.Context, q Querier, orderID int64) (*RunPay, error) {
	var p RunPay
	var branchID int64
	var live bool
	err := q.QueryRow(ctx, `SELECT `+runDueSQL+`, `+runPaidSQL+`, r.closes_at, o.branch_id, `+runLive+`
		FROM orders o JOIN group_runs r ON r.id = o.group_run_id WHERE o.id=$1 AND r.pay = 'first'`, orderID).
		Scan(&p.Due, &p.Paid, &p.ClosesAt, &branchID, &live)
	if isNoRows(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if p.Claim, err = lastPayClaim(ctx, q, orderID); err != nil {
		return nil, err
	}
	p.Ways = []RunPayWay{}
	if !p.Paid && live {
		if p.Ways, err = customerPayWays(ctx, q, branchID); err != nil {
			return nil, err
		}
	}
	return &p, nil
}

// customerPayWays are the store's ways as a customer who transfers to it
// reads them: of an order of a run paid first, and of one a friend pays
// (pay_asks.go).
func customerPayWays(ctx context.Context, q Querier, branchID int64) ([]RunPayWay, error) {
	ways, err := runPayWays(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	out := []RunPayWay{}
	for _, w := range ways {
		out = append(out, RunPayWay{ChannelID: w.ChannelID, Name: w.Name, Names: w.Names, IconURL: w.IconURL,
			Holder: w.Holder, Account: w.Account, Pic: w.FileID})
	}
	return out, nil
}

// payCodeFile is the picture of the code a store put up for one of its ways.
func (a *App) payCodeFile(ctx context.Context, branchID, channelID int64) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM store_pay_codes c JOIN store_pay_files f ON f.id = c.file_id
		WHERE c.branch_id=$1 AND c.channel_id=$2`, branchID, channelID)
}

// clean trims the reference and says when it is too long.
func (in *RunPayIn) clean() error {
	in.Ref = strings.TrimSpace(in.Ref)
	if utf8.RuneCountInString(in.Ref) > payRefMax {
		return ErrValidation("the reference is at most 40 characters")
	}
	return nil
}

// sendClaim writes down the transfer of amount the customer says they made
// for the order (locked): to one of the ways, with a screenshot of theirs
// not sent before. One waits for the store at a time.
func sendClaim(ctx context.Context, tx pgx.Tx, orderID, branchID, customerID, amount int64, ways []RunPayWay, in RunPayIn) (int64, error) {
	i := slices.IndexFunc(ways, func(w RunPayWay) bool { return w.ChannelID == in.ChannelID })
	if i < 0 {
		return 0, ErrValidation("choose one of the store's ways to pay")
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_pay_files f WHERE f.id=$1 AND f.branch_id=$2 AND f.kind='proof'
			AND f.customer_id=$3 AND NOT EXISTS (SELECT 1 FROM order_pay_claims c WHERE c.file_id = f.id))`,
		in.ProofID, branchID, customerID).Scan(&ok); err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrValidation("send the screenshot of the transfer first")
	}
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO order_pay_claims (order_id, branch_id, channel_id, method, amount, ref, file_id, customer_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, orderID, branchID, in.ChannelID, ways[i].Name, amount, in.Ref, in.ProofID, customerID).Scan(&id)
	if isUnique(err, "order_pay_claims_waiting") {
		return 0, errRunPayWait
	}
	return id, err
}

// check is what a store's word on a transfer must say.
func (in *RunPayDecision) check() error {
	if in.Claim == 0 {
		return ErrValidation("say which transfer it is")
	}
	if in.OK == nil {
		return ErrValidation("say whether it came")
	}
	return nil
}

// waitingClaim is the transfer of an order (locked) the store answers:
// the one it looked at, not one sent since.
func waitingClaim(ctx context.Context, tx pgx.Tx, orderID, claim int64) (*PayClaim, error) {
	c, err := scanPayClaim(tx.QueryRow(ctx, `SELECT `+payClaimCols+` FROM order_pay_claims c
		WHERE c.order_id=$1 AND c.status='submitted' FOR UPDATE`, orderID))
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, ErrInvalidState("there is no transfer to look at")
	}
	if c.ID != claim {
		return nil, ErrD(http.StatusConflict, "RUN_PAY_OTHER", "the customer sent another transfer since: look at that one", map[string]any{"claim": c.ID})
	}
	return c, nil
}

// answerClaim writes the store's word on a transfer; one that came pays the
// order as a staff order marked as paid is (payment_method prepaid, P6):
// the way it came, what was sent.
func answerClaim(ctx context.Context, tx pgx.Tx, orderID int64, c *PayClaim, came bool, by int64) error {
	status := "refused"
	if came {
		status = "confirmed"
		if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid', pay_type='online', pay_method=$2, pay_channel_id=$3,
			amount_received=$4, payment_note=$5, payment_method='prepaid', version=version+1, updated_at=now() WHERE id=$1`,
			orderID, c.Method, c.ChannelID, c.Amount, c.Ref); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE order_pay_claims SET status=$2, decided_at=now(), decided_by=NULLIF($3::bigint, 0) WHERE id=$1`,
		c.ID, status, by)
	return err
}

// runPayOrder is the order behind a customer's link, of a run paid first,
// when it is the signed-in customer's own.
func runPayOrder(ctx context.Context, q Querier, token string, customerID int64) (orderID, runID, branchID int64, err error) {
	var owner *int64
	err = q.QueryRow(ctx, `SELECT o.id, o.group_run_id, o.branch_id, o.customer_id FROM orders o JOIN group_runs r ON r.id = o.group_run_id
		WHERE o.access_token_hash=$1 AND r.pay = 'first'`, hashToken(token)).Scan(&orderID, &runID, &branchID, &owner)
	if isNoRows(err) {
		return 0, 0, 0, ErrNotFound
	} else if err != nil {
		return 0, 0, 0, err
	}
	if owner == nil || *owner != customerID {
		return 0, 0, 0, Err(http.StatusForbidden, "NOT_YOURS", "sign in with the number the order is for")
	}
	return orderID, runID, branchID, nil
}

// RunPayCode is the picture of a store's code to the customer of an order
// of a run paid first that still has something to pay.
func (a *App) RunPayCode(ctx context.Context, token string, customerID, channelID int64) (File, error) {
	orderID, _, branchID, err := runPayOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return File{}, err
	}
	p, err := runPayOf(ctx, a.DB, orderID)
	if err != nil {
		return File{}, err
	}
	if p == nil || !slices.ContainsFunc(p.Ways, func(w RunPayWay) bool { return w.ChannelID == channelID }) {
		return File{}, ErrNotFound
	}
	return a.payCodeFile(ctx, branchID, channelID)
}

// AddRunPayProof keeps the screenshot of a transfer the customer of an
// order of a run paid first sends.
func (a *App) AddRunPayProof(ctx context.Context, token string, customerID int64, up Upload) (int64, error) {
	orderID, _, branchID, err := runPayOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return 0, err
	}
	// only while there is something to pay, as ClaimRunPay takes it
	var acceptance string
	if err := a.DB.QueryRow(ctx, `SELECT acceptance_status FROM orders WHERE id=$1`, orderID).Scan(&acceptance); err != nil {
		return 0, err
	}
	if acceptance != "pending" {
		return 0, ErrInvalidState("the order is closed")
	}
	p, err := runPayOf(ctx, a.DB, orderID)
	if err != nil {
		return 0, err
	}
	if p == nil || p.Paid {
		return 0, ErrInvalidState("the order is paid already")
	}
	if p.Claim != nil && p.Claim.Status == "submitted" {
		return 0, errRunPayWait
	}
	return a.AddStorePayFile(ctx, branchID, 0, customerID, up)
}

// RunPayProof is a screenshot the customer sent, to them.
func (a *App) RunPayProof(ctx context.Context, token string, customerID, fileID int64) (File, error) {
	_, _, branchID, err := runPayOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return File{}, err
	}
	return a.fileBy(ctx, ErrNotFound, `SELECT f.image, f.object FROM store_pay_files f WHERE f.id=$1 AND f.branch_id=$2
		AND f.kind='proof' AND f.customer_id=$3`, fileID, branchID, customerID)
}

// RunPayIn is a transfer the customer says they made (SJ45): to which of
// the store's ways, its screenshot, its reference, and the amount their
// page showed (another amount: the order changed meanwhile).
type RunPayIn struct {
	ChannelID int64  `json:"channel_id"`
	ProofID   int64  `json:"proof_id"`
	Ref       string `json:"ref"`
	Amount    *int64 `json:"amount"`
}

// ClaimRunPay is the customer of an order of a run paid first saying they
// transferred what was left to pay (SJ45). Only before the deadline: the
// order's lock first, then the run's, as lines being added to it take them
// (review d70f746 B43-20: they waited for each other); closeRun waits for
// no order behind the run's.
func (a *App) ClaimRunPay(ctx context.Context, token string, customerID int64, in RunPayIn) (*Order, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	orderID, runID, branchID, err := runPayOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if err := runLock(ctx, tx, runID); err != nil {
			return err
		}
		r, err := loadRun(ctx, tx, runID, false)
		if err != nil {
			return err
		}
		if !r.open(time.Now()) {
			return errRunClosed
		}
		if o.Acceptance != "pending" {
			return ErrInvalidState("the order is closed")
		}
		p, err := runPayOf(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if p.Paid {
			return ErrInvalidState("the order is paid already")
		}
		if p.Claim != nil && p.Claim.Status == "submitted" {
			return errRunPayWait
		}
		if in.Amount != nil && *in.Amount != p.Due {
			return ErrD(http.StatusConflict, "PAY_CHANGED", "what is left to pay changed, please look again", map[string]any{"due": p.Due})
		}
		if _, err := sendClaim(ctx, tx, orderID, branchID, customerID, p.Due, p.Ways, in); err != nil {
			return err
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, Actor{Type: "customer", ID: customerID}, "run_pay.claimed",
			map[string]any{"channel_id": in.ChannelID, "amount": p.Due, "ref": in.Ref}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.OrderByToken(ctx, token)
}

// ---- the store's side (SJ45, SJ47) ----

// RunPayDecision is the store's word on a transfer it looked at: which one
// (PayClaim.ID), so that another sent since is not answered for it, and
// whether the money came.
type RunPayDecision struct {
	Claim int64 `json:"claim"`
	// OK: said, never left out: no answer is not "it did not come", which
	// closes the order of a closed run (review d70f746 B43-27)
	OK *bool `json:"ok"`
}

// DecideRunPay is the store saying the transfer of an order of a run paid
// first came (OK) or did not. One that came pays the order as a staff
// order marked as paid is (payment_method prepaid, P6): the way it came,
// what was left to pay. Once the run closed, the order is accepted at once;
// one refused then is cancelled, there being no time to pay again. An order
// closed while its transfer waited (the run called off or not gone ahead,
// the customer's cancel, nobody accepting it in time) stays closed: money
// that came all the same is taken down on it as paid in advance, so the
// pages show it to give back (P6, SJ47; review d70f746 B43-3).
func (a *App) DecideRunPay(ctx context.Context, branchID, runID, orderID int64, in RunPayDecision, u *User) (*Order, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	came := *in.OK
	actor := staffActor(u)
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.BranchID != branchID {
			return ErrNotFound
		}
		var of *int64
		if err := tx.QueryRow(ctx, `SELECT group_run_id FROM orders WHERE id=$1`, orderID).Scan(&of); err != nil {
			return err
		}
		if of == nil || *of != runID {
			return ErrNotFound
		}
		r, err := loadRun(ctx, tx, runID, false)
		if err != nil {
			return err
		}
		if groupMayUse(u, branchID, r.brandID) != nil {
			return ErrNotFound
		}
		closed := o.Acceptance == "rejected" || o.Acceptance == "cancelled"
		if o.Acceptance != "pending" && !closed {
			return ErrInvalidState("there is no transfer to look at")
		}
		c, err := waitingClaim(ctx, tx, orderID, in.Claim)
		if err != nil {
			return err
		}
		if came && !closed {
			var due int64
			if err := tx.QueryRow(ctx, `SELECT `+runDueSQL+` FROM orders o WHERE o.id=$1`, orderID).Scan(&due); err != nil {
				return err
			}
			// the transfer was for what was left then; the order may not
			// have changed since (no lines are added to it, SJ46). A
			// closed order comes to nothing: what came goes back whole
			if due != c.Amount {
				return ErrD(http.StatusConflict, "PAY_CHANGED", "the order changed after the transfer: say it did not come and ask for the rest",
					map[string]any{"due": due, "claim": c.Amount})
			}
		}
		if err := answerClaim(ctx, tx, orderID, c, came, actor.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "run_pay.checked", map[string]any{"ok": came, "claim": c.ID, "amount": c.Amount,
			"closed": closed}); err != nil {
			return err
		}
		event := "run_pay_refused"
		switch {
		case came && closed:
			event = "run_paid_closed"
		case came:
			event = "run_paid"
		}
		if err := a.notifyCustomer(ctx, tx, orderID, event); err != nil {
			return err
		}
		// after the deadline the order is answered now (SJ47)
		if r.status == "closed" && !closed {
			if came {
				return a.acceptTx(ctx, tx, o, actor)
			}
			return a.closeOrder(ctx, tx, o, "cancelled", runRefusedWhy, actor)
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// Why an order of a run paid first is cancelled: nothing came by the
// deadline, or the store did not see the transfer after it.
const (
	runUnpaidWhy  = "拼单要先付款：截单时还没付"
	runRefusedWhy = "拼单要先付款：商家没收到转账"
)

// runPaidAtLock says whether an order of a run (locked) needs nothing more
// paid, and whether a transfer of it waits for the store.
func runPaidAtLock(ctx context.Context, q Querier, orderID int64) (paid, waits bool, err error) {
	err = q.QueryRow(ctx, `SELECT `+runPaidSQL+`, `+runPayWaitsSQL+` FROM orders o WHERE o.id=$1`, orderID).Scan(&paid, &waits)
	return
}

// runMayAccept refuses accepting by hand an order of a run paid first that
// is not paid: its transfer is looked at first (DecideRunPay accepts it).
func runMayAccept(ctx context.Context, q Querier, orderID int64) error {
	var first, paid bool
	if err := q.QueryRow(ctx, `SELECT r.pay = 'first', `+runPaidSQL+` FROM orders o JOIN group_runs r ON r.id = o.group_run_id
		WHERE o.id=$1`, orderID).Scan(&first, &paid); err != nil {
		return err
	}
	if first && !paid {
		return errRunUnpaid
	}
	return nil
}
