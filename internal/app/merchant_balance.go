package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// 商家余额 (docs/PLATFORM_FEE_DESIGN.md §13.6–§13.8; docs/BALANCE_CHECK.md
// W66, W70–W72): what the platform owes a merchant for the platform coupons
// its customers used. What the coupons took off an order goes into it the
// moment the order is completed (bookOrderSubsidy), and what a refund by
// dish leaves them no more to take off comes back out with the refund
// (returnOrderSubsidy). Besides that, money leaves it only by an
// administrator's hand: a transfer to the merchant, or a move to pay the
// merchant's platform fees. It is a book of its own beside the fee book, one
// per merchant and currency in the merchant's book: the two are never set
// against each other by themselves, and a move between them writes one line
// in each, each with its note.

const (
	// what the platform owes the merchant now; below 0 when a refund took
	// back coupons whose money was transferred or moved to the fees
	// already: the merchant owes that much, and what its next orders bring
	// in fills it first (W72)
	acctMBBalance = "mb_balance"
	acctMBCoupon  = "mb_coupon" // what the platform's coupons on its orders brought in (≤ 0)
	acctMBPaid    = "mb_paid"   // what the platform transferred to it (≥ 0)
	acctMBFee     = "mb_fee"    // what was moved to pay its platform fees (≥ 0)
	acctMBBack    = "mb_back"   // what refunds took back of what the coupons brought in (≥ 0)
	acctMBTg      = "mb_tg"     // what was moved to the merchant's 推广金 (≥ 0, W77)
)

// The three ways out of a merchant's balance.
const (
	MBPayout = "payout" // the platform transferred it to the merchant
	MBToFee  = "fee"    // moved to pay the merchant's platform fees
	MBToTg   = "tg"     // moved to the merchant's 推广金 (docs/MALL_ADS_DESIGN.md TG44)
)

// merchantBookZone writes down the zone a merchant's book closes its days
// in, with its first account there: its shared wallet's when it has one,
// else this store's.
func merchantBookZone(ctx context.Context, tx pgx.Tx, merchantID, branchID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO wallet_books (scope_id, timezone)
		SELECT -$1::bigint, COALESCE((SELECT mw.timezone FROM merchant_wallets mw WHERE mw.merchant_id = $1
				ORDER BY mw.created_at, mw.currency LIMIT 1), (SELECT b.timezone FROM branches b WHERE b.id = $2), 'UTC')
		ON CONFLICT (scope_id) DO NOTHING`, merchantID, branchID)
	return wrap("merchant book", err)
}

// mbPair opens (and locks) mb_balance and one more account of a merchant's
// balance of a currency, at one of its stores. mb_balance is locked first,
// and before any account of the fee book (feePair), so that two changes to
// one merchant's money wait for each other and never both ways.
func mbPair(ctx context.Context, tx pgx.Tx, other string, merchantID, branchID int64, currency string) (bal, acct *walletAcct, err error) {
	if err := merchantBookZone(ctx, tx, merchantID, branchID); err != nil {
		return nil, nil, err
	}
	if bal, err = bookAccount(ctx, tx, acctMBBalance, branchID, merchantID, 0, currency); err != nil {
		return nil, nil, err
	}
	acct, err = bookAccount(ctx, tx, other, branchID, merchantID, 0, currency)
	return bal, acct, err
}

// ---- the platform's coupons go in, order by order ----

// subsidyBatch is how many orders from before a round of the worker reads
// at a time.
const subsidyBatch = 2000

// booksOnCompletion writes what an order that has just been completed
// brings to its merchant's two books with the platform, each on its own:
// what the platform's coupons took off it goes into the merchant's balance
// (bookOrderSubsidy, W70), then the platform's fee on it is charged
// (chargeOrderFee, FW6). The balance first: its accounts are locked before
// the fee book's everywhere (mbPair). Called last in the transaction that
// completes the order, under the order's lock.
func booksOnCompletion(ctx context.Context, tx pgx.Tx, orderID int64) error {
	if err := bookOrderSubsidy(ctx, tx, orderID); err != nil {
		return err
	}
	return chargeOrderFee(ctx, tx, orderID)
}

// bookOrderSubsidy puts what the platform's coupons took off a completed
// order into its merchant's balance, once (W70): mb_balance +x, mb_coupon
// −x, under the order's own key. The amount is the one the month's
// statement counts (P8: a completed order that is not a delivery
// platform's, its platform_subsidy), which nothing changes after the order
// is completed. An order not completed, one with nothing from the platform,
// one booked already, and one whose month's statement went in whole before
// (00401) are left alone. What refunds took back of the coupons before
// they went in (rows that waited, returnOrderSubsidy) comes back out right
// after, each by its own journal (W72).
func bookOrderSubsidy(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var merchantID, branchID, amount int64
	var currency string
	err := tx.QueryRow(ctx, `SELECT b.merchant_id, o.branch_id, o.currency, o.platform_subsidy
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id = $1 AND o.platform_subsidy > 0 AND o.order_type <> 'platform' AND `+orderDoneSQL+`
			AND o.subsidy_booked IS NULL AND o.subsidy_statement_id IS NULL FOR UPDATE OF o`, orderID).
		Scan(&merchantID, &branchID, &currency, &amount)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return wrap("order's platform coupon", err)
	}
	bal, in, err := mbPair(ctx, tx, acctMBCoupon, merchantID, branchID, currency)
	if err != nil {
		return err
	}
	if err := postNew(ctx, tx, journal{Kind: "mb_coupon", Idem: fmt.Sprintf("mb_coupon:o%d", orderID), BranchID: branchID,
		Currency: currency, OrderID: orderID, Actor: Actor{Type: "system"}}, posting{bal.ID, amount}, posting{in.ID, -amount}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET subsidy_booked = $2 WHERE id = $1`, orderID, amount); err != nil {
		return wrap("order's platform coupon", err)
	}
	// what refunds from before it was completed left the coupons no more
	// to take off leaves the balance at once (W72), each by its refund's
	// own journal
	var waiting []struct{ refund, back int64 }
	if err := rowsEach(ctx, tx, `SELECT refund_id, subsidy_before - subsidy_after FROM order_subsidy_returns
		WHERE order_id = $1 AND booked_at IS NULL ORDER BY refund_id`, []any{orderID}, func(r pgx.Rows) error {
		var w struct{ refund, back int64 }
		if err := r.Scan(&w.refund, &w.back); err != nil {
			return err
		}
		waiting = append(waiting, w)
		return nil
	}); err != nil {
		return wrap("order's platform coupon", err)
	}
	for _, w := range waiting {
		if err := postSubsidyReturn(ctx, tx, w.refund, orderID, merchantID, branchID, currency, w.back, Actor{Type: "system"}); err != nil {
			return err
		}
	}
	return nil
}

// ---- and come back out with a refund ----

// orderSubsidyNow is what the platform's coupons take off an order as its
// refunds have left it (BT1): its platform_subsidy, or what the last refund
// that took some of it back left. Nothing for an order the platform's
// coupons took nothing off, and for a delivery platform's.
func orderSubsidyNow(ctx context.Context, q Querier, orderID int64) (int64, error) {
	var now int64
	err := q.QueryRow(ctx, `SELECT `+subsidyKeptSQL+`
		FROM orders o WHERE o.id = $1 AND o.platform_subsidy > 0 AND o.order_type <> 'platform'`, orderID).Scan(&now)
	if isNoRows(err) {
		return 0, nil
	}
	return now, wrap("order's platform coupon", err)
}

// returnOrderSubsidy follows a refund by dish (BT1, W72): now is what the
// platform's coupons still take off the order priced without everything
// given back (pricing.SubsidyKept). What that is less than before leaves
// the merchant's balance in the refund's transaction, by the refund's own
// journal: mb_balance −x, mb_back +x. A balance transferred or moved to the
// fees already goes below 0 by it; nothing else does that. The coupons of
// an order from before they went in order by order (00401) which the worker
// has not reached go in first; those of an order not completed are not in
// the balance: the row waits, and leaves it as they go in (bookOrderSubsidy).
// Called in the refund's transaction under the order's lock, before the fee
// book is touched (mbPair).
func returnOrderSubsidy(ctx context.Context, tx pgx.Tx, orderID, refundID, now int64, actor Actor) error {
	if err := bookOrderSubsidy(ctx, tx, orderID); err != nil {
		return err
	}
	var merchantID, branchID, before int64
	var currency string
	var in bool
	err := tx.QueryRow(ctx, `SELECT b.merchant_id, o.branch_id, o.currency, `+subsidyKeptSQL+`,
			o.subsidy_booked IS NOT NULL OR o.subsidy_statement_id IS NOT NULL
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id = $1 AND o.platform_subsidy > 0 AND o.order_type <> 'platform'`, orderID).
		Scan(&merchantID, &branchID, &currency, &before, &in)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return wrap("order's platform coupon after refund", err)
	}
	now = max(0, min(now, before))
	if now == before {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_subsidy_returns (refund_id, order_id, subsidy_before, subsidy_after) VALUES ($1, $2, $3, $4)`,
		refundID, orderID, before, now); err != nil {
		return wrap("order's platform coupon after refund", err)
	}
	if !in {
		return nil
	}
	return postSubsidyReturn(ctx, tx, refundID, orderID, merchantID, branchID, currency, before-now, actor)
}

// postSubsidyReturn books what a refund took back of an order's platform
// coupons, once (W72): mb_balance −x, mb_back +x, under the refund's own key.
func postSubsidyReturn(ctx context.Context, tx pgx.Tx, refundID, orderID, merchantID, branchID int64, currency string, x int64,
	actor Actor) error {
	bal, back, err := mbPair(ctx, tx, acctMBBack, merchantID, branchID, currency)
	if err != nil {
		return err
	}
	if err := postNew(ctx, tx, journal{Kind: "mb_coupon_back", Idem: fmt.Sprintf("mb_coupon_back:%d", refundID), BranchID: branchID,
		Currency: currency, OrderID: orderID, RefundID: refundID, Actor: actor}, posting{bal.ID, -x}, posting{back.ID, x}); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE order_subsidy_returns SET booked_at = now() WHERE refund_id = $1`, refundID)
	return wrap("order's platform coupon after refund", err)
}

// bookMerchantBalances books what a round of the worker finds not in the
// merchants' balances yet: the completed orders from before the coupons
// went in order by order (00401; none after, an order is booked as it is
// completed), all of them before the round goes on to the check of the
// books, then the withdrawals carried over from before the balance was
// kept (00400), each once; and the platform's coupons of the orders given
// back whole before refunds took them back (00402). One that fails is
// logged and left for the next round; the others are still booked.
func (a *App) bookMerchantBalances(ctx context.Context) error {
	var first error
	each := func(what string, ids []int64, fn func(tx pgx.Tx, id int64) error) {
		for _, id := range ids {
			if err := a.inTx(ctx, func(tx pgx.Tx) error { return fn(tx, id) }); err != nil {
				log.Printf("merchant balance: %s %d: %v", what, id, err)
				if first == nil {
					first = fmt.Errorf("%s %d: %w", what, id, err)
				}
			}
		}
	}
	for after := int64(0); ; {
		var ids []int64
		if err := pgxCollectInt64(ctx, a.DB, &ids, `SELECT o.id FROM orders o WHERE o.platform_subsidy > 0 AND o.subsidy_booked IS NULL
				AND o.subsidy_statement_id IS NULL AND o.completed_at IS NOT NULL AND o.order_type <> 'platform' AND `+orderDoneSQL+`
				AND o.id > $1 ORDER BY o.id LIMIT `+fmt.Sprint(subsidyBatch), after); err != nil {
			return err
		}
		each("order", ids, func(tx pgx.Tx, id int64) error { return bookOrderSubsidy(ctx, tx, id) })
		if len(ids) < subsidyBatch {
			break
		}
		after = ids[len(ids)-1]
	}
	if atomic.LoadInt32(&a.emptiedDone) == 0 {
		// the orders every dish of which was given back before refunds took
		// the platform's coupons back with them (00402; none after, a refund
		// takes them back as it is made): all of them come back out, under the
		// order's last refund. It reads every order with a coupon of the
		// platform's, and there is no such order any more once it was through
		// them: once a worker, not every ten minutes (review d70f746 B45-10).
		var emptied []int64
		if err := pgxCollectInt64(ctx, a.DB, &emptied, `SELECT o.id FROM orders o WHERE o.platform_subsidy > 0 AND o.order_type <> 'platform'
				AND `+subsidyKeptSQL+` > 0 AND `+orderEmptiedSQL+`
				AND NOT EXISTS (SELECT 1 FROM order_subsidy_returns r
					WHERE r.refund_id = (SELECT max(f.id) FROM order_refunds f WHERE f.order_id = o.id))
			ORDER BY o.id`); err != nil {
			return err
		}
		each("emptied order", emptied, func(tx pgx.Tx, id int64) error {
			var refundID int64
			err := tx.QueryRow(ctx, `SELECT f.id FROM orders o JOIN order_refunds f ON f.order_id = o.id WHERE o.id = $1
				ORDER BY f.id DESC LIMIT 1 FOR UPDATE OF o`, id).Scan(&refundID)
			if isNoRows(err) {
				return nil
			} else if err != nil {
				return err
			}
			return returnOrderSubsidy(ctx, tx, id, refundID, 0, Actor{Type: "system"})
		})
		if first == nil {
			atomic.StoreInt32(&a.emptiedDone, 1)
		}
	}
	var ids []int64
	if err := pgxCollectInt64(ctx, a.DB, &ids, `SELECT id FROM merchant_withdrawals WHERE booked_at IS NULL ORDER BY id`); err != nil {
		return err
	}
	each("carried withdrawal", ids, func(tx pgx.Tx, id int64) error { return bookCarriedWithdrawal(ctx, tx, id) })
	return first
}

// bookCarriedWithdrawal books the balance's side of a withdrawal the
// migration wrote for a statement paid or set against the fees before
// (00400). The fee book's side of such a move is the journal already there.
func bookCarriedWithdrawal(ctx context.Context, tx pgx.Tx, id int64) error {
	var merchantID, branchID, amount int64
	var currency, kind, note string
	var booked bool
	err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, kind, amount, note, booked_at IS NOT NULL
		FROM merchant_withdrawals WHERE id = $1 FOR UPDATE`, id).Scan(&merchantID, &branchID, &currency, &kind, &amount, &note, &booked)
	if isNoRows(err) || err == nil && booked {
		return nil
	} else if err != nil {
		return err
	}
	if err := postWithdrawal(ctx, tx, id, kind, merchantID, branchID, currency, amount, Actor{Type: "system"}, note); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE merchant_withdrawals SET booked_at = now() WHERE id = $1`, id)
	return err
}

// mbKinds are, for each way out of a balance, the journal that books it, the
// one that takes it back, and the account beside mb_balance that they move.
var mbKinds = map[string]struct{ post, revoke, acct string }{
	MBPayout: {"mb_payout", "mb_payout_revoke", acctMBPaid},
	MBToFee:  {"mb_to_fee", "mb_to_fee_revoke", acctMBFee},
	MBToTg:   {"mb_to_tg", "mb_to_tg_revoke", acctMBTg},
}

// postWithdrawal books the balance's side of a withdrawal, once (W71):
// mb_balance −x, and mb_paid, mb_fee or mb_tg +x, under the withdrawal's own key.
func postWithdrawal(ctx context.Context, tx pgx.Tx, id int64, kind string, merchantID, branchID int64, currency string, x int64,
	actor Actor, note string) error {
	k := mbKinds[kind]
	bal, acct, err := mbPair(ctx, tx, k.acct, merchantID, branchID, currency)
	if err != nil {
		return err
	}
	return postNew(ctx, tx, journal{Kind: k.post, Idem: fmt.Sprintf("%s:%d", k.post, id), BranchID: branchID, Currency: currency,
		Actor: actor, Note: note}, posting{bal.ID, -x}, posting{acct.ID, x})
}

// ---- what the platform does with a balance ----

// MerchantWithdrawal is money taken out of a merchant's balance.
type MerchantWithdrawal struct {
	ID           int64  `json:"id"`
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name,omitempty"`
	Currency     string `json:"currency"`
	Kind         string `json:"kind"` // payout, fee, tg
	Amount       int64  `json:"amount"`
	// PaidOn and TransferRef: a payout's day and the transfer's reference.
	PaidOn      *string `json:"paid_on,omitempty"`
	TransferRef string  `json:"transfer_ref,omitempty"`
	// Note is what the balance's line says; FeeNote what the fee book's
	// line of a move to the fees says, TgNote what the 推广金's line of a
	// move to it says.
	Note       string     `json:"note"`
	FeeNote    string     `json:"fee_note,omitempty"`
	TgNote     string     `json:"tg_note,omitempty"`
	Status     string     `json:"status"` // done, revoked
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	RevokeNote string     `json:"revoke_note,omitempty"`
	// Carried: written for a statement paid or set against the fees before
	// the balance was kept.
	Carried bool `json:"carried,omitempty"`
	// By is the administrator, to the platform only.
	By        string    `json:"by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

const mbWithdrawalCols = `x.id, x.merchant_id, m.name, x.currency, x.kind, x.amount, to_char(x.paid_on, 'YYYY-MM-DD'), x.transfer_ref, x.note,
	x.fee_note, x.tg_note, x.status, x.revoked_at, x.revoke_note, x.carried, COALESCE(u.display_name, ''), x.created_at`

const mbWithdrawalFrom = ` FROM merchant_withdrawals x JOIN merchants m ON m.id = x.merchant_id LEFT JOIN users u ON u.id = x.created_by`

func scanMBWithdrawal(r pgx.Row, platform bool) (*MerchantWithdrawal, error) {
	var x MerchantWithdrawal
	err := r.Scan(&x.ID, &x.MerchantID, &x.MerchantName, &x.Currency, &x.Kind, &x.Amount, &x.PaidOn, &x.TransferRef, &x.Note, &x.FeeNote,
		&x.TgNote, &x.Status, &x.RevokedAt, &x.RevokeNote, &x.Carried, &x.By, &x.CreatedAt)
	if !platform {
		// the merchant sees that the platform did it, not which administrator
		x.By, x.MerchantName = "", ""
	}
	return &x, err
}

const mbWithdrawalPage = 100

// listMBWithdrawals lists what was taken out, newest first, a page at a
// time: the ones before a withdrawal, 0 for the newest; and whether there
// are more.
func (a *App) listMBWithdrawals(ctx context.Context, platform bool, before int64, where string, args ...any) ([]*MerchantWithdrawal, bool, error) {
	out := []*MerchantWithdrawal{}
	if before > 0 {
		where += fmt.Sprintf(" AND x.id < %d", before)
	}
	err := rowsEach(ctx, a.DB, `SELECT `+mbWithdrawalCols+mbWithdrawalFrom+` WHERE `+where+` ORDER BY x.id DESC LIMIT `+
		fmt.Sprint(mbWithdrawalPage+1), args, func(r pgx.Rows) error {
		x, err := scanMBWithdrawal(r, platform)
		if err == nil {
			out = append(out, x)
		}
		return err
	})
	if len(out) > mbWithdrawalPage {
		return out[:mbWithdrawalPage], true, err
	}
	return out, false, err
}

func (a *App) mbWithdrawal(ctx context.Context, id int64) (*MerchantWithdrawal, error) {
	x, err := scanMBWithdrawal(a.DB.QueryRow(ctx, `SELECT `+mbWithdrawalCols+mbWithdrawalFrom+` WHERE x.id = $1`, id), true)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return x, err
}

// MBWithdrawInput is what an administrator takes out of a merchant's
// balance: so much of a currency, transferred to the merchant (payout: the
// day and the transfer's reference), moved to pay its platform fees (fee:
// what the fee book's line says besides) or moved to its 推广金 (tg: what
// the 推广金's line says besides).
type MBWithdrawInput struct {
	Currency    string `json:"currency"`
	Kind        string `json:"kind"`
	Amount      int64  `json:"amount"`
	PaidOn      string `json:"paid_on"`
	TransferRef string `json:"transfer_ref"`
	Note        string `json:"note"`
	FeeNote     string `json:"fee_note"`
	TgNote      string `json:"tg_note"`
}

var mbCurrencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

func errMBShort(most int64, currency string) *Error {
	return ErrD(http.StatusConflict, "MB_SHORT", "more than the merchant's balance holds cannot be taken out of it",
		map[string]any{"most": max(most, 0), "currency": currency})
}

// WithdrawMerchantBalance takes money out of a merchant's balance by the
// platform's hand (W71), at most what it holds. A payout is the platform's
// transfer to the merchant. A move to the fees (W66) writes two lines in one
// transaction, each with its own note: the balance −x (mb_to_fee), and the
// fee book as a payment in of x (fee_offset: fee_due −x; more than is owed
// stays there paid ahead). Nothing else ever moves money between the two.
// A move to the 推广金 (W77) is the same: the balance −x (mb_to_tg) and the
// 推广金 +x (tg_from_mb), each with its note.
func (a *App) WithdrawMerchantBalance(ctx context.Context, actor AdminActor, merchantID int64, in MBWithdrawInput,
	idemKey string) (*MerchantWithdrawal, error) {
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	in.TransferRef, in.Note, in.FeeNote = strings.TrimSpace(in.TransferRef), strings.TrimSpace(in.Note), strings.TrimSpace(in.FeeNote)
	in.TgNote = strings.TrimSpace(in.TgNote)
	if _, ok := mbKinds[in.Kind]; !ok {
		return nil, ErrValidation("kind is payout (transferred to the merchant), fee (moved to pay its platform fees) or tg (moved to its 推广金)")
	}
	// three letters: a store may keep a currency the countries' table does
	// not have, and what it is owed must come out (review bea0966 B45-2)
	if !mbCurrencyRe.MatchString(in.Currency) {
		return nil, ErrValidation("say the currency of the balance, like PHP")
	}
	if in.Amount <= 0 || in.Amount > moneyMax {
		return nil, ErrValidation("say how much is taken out")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	var paidOn *string
	switch in.Kind {
	case MBPayout:
		if err := paidOnOK(in.PaidOn); err != nil {
			return nil, err
		}
		if in.TransferRef == "" || len([]rune(in.TransferRef)) > 100 {
			return nil, ErrValidation("give the transfer reference")
		}
		paidOn, in.FeeNote, in.TgNote = &in.PaidOn, "", ""
	case MBToFee:
		// both lines say why (W66): the balance's and the fee book's
		var err error
		if in.Note, err = feeReason(in.Note); err != nil {
			return nil, err
		}
		if in.FeeNote, err = feeReason(in.FeeNote); err != nil {
			return nil, err
		}
		in.PaidOn, in.TransferRef, in.TgNote = "", "", ""
	case MBToTg:
		// both lines say why (W77): the balance's and the 推广金's
		var err error
		if in.Note, err = feeReason(in.Note); err != nil {
			return nil, err
		}
		if in.TgNote, err = feeReason(in.TgNote); err != nil {
			return nil, err
		}
		in.PaidOn, in.TransferRef, in.FeeNote = "", "", ""
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("admin-mb-withdraw:%d", merchantID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &id); err != nil || replayed {
			return err
		}
		var there bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchants WHERE id = $1)`, merchantID).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		// the store named on the journals: one of the merchant's that keeps
		// the currency when there is one
		branchID, err := feeStore(ctx, tx, merchantID, in.Currency)
		if err != nil {
			return err
		}
		k := mbKinds[in.Kind]
		bal, _, err := mbPair(ctx, tx, k.acct, merchantID, branchID, in.Currency)
		if err != nil {
			return err
		}
		if in.Kind == MBPayout {
			// one transfer is written down once: two administrators with the
			// page open each wrote the same one, and the merchant was owed
			// less than it was (review d70f746 B45-7). The balance is held, so
			// the other one is seen here; ahead of what is left, which the
			// first one mostly took all of (review bea0966 B45-4).
			var first int64
			var paid int64
			var on string
			err := tx.QueryRow(ctx, `SELECT id, amount, paid_on::text FROM merchant_withdrawals WHERE merchant_id = $1 AND currency = $2
				AND kind = 'payout' AND status = 'done' AND upper(btrim(transfer_ref)) = upper($3) ORDER BY id LIMIT 1`, merchantID,
				in.Currency, in.TransferRef).Scan(&first, &paid, &on)
			if err == nil {
				return ErrD(http.StatusConflict, "MB_REF_USED", "a transfer with this reference is written down for this merchant already",
					map[string]any{"id": first, "amount": paid, "paid_on": on, "currency": in.Currency})
			} else if !isNoRows(err) {
				return err
			}
		}
		if in.Amount > bal.Balance {
			return errMBShort(bal.Balance, in.Currency)
		}
		var feeKey *string
		if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('merchant_withdrawals', 'id'))`).Scan(&id); err != nil {
			return err
		}
		if in.Kind == MBToFee {
			if ok, err := feeBookOf(ctx, tx, merchantID, in.Currency); err != nil {
				return err
			} else if !ok {
				return ErrValidation("the merchant keeps no fees in that currency")
			}
			// the fee book's journal of this move (W66); the statements set
			// against the fees before 00400 keep theirs, fee_offset:<statement>
			key := fmt.Sprintf("fee_offset:w%d", id)
			feeKey = &key
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_withdrawals (id, merchant_id, branch_id, currency, kind, amount, paid_on,
			transfer_ref, note, fee_note, fee_key, tg_note, booked_at, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8, $9, $10, $11, $12, now(), $13)`, id, merchantID, branchID, in.Currency, in.Kind,
			in.Amount, paidOn, in.TransferRef, in.Note, in.FeeNote, feeKey, in.TgNote, actor.ID); err != nil {
			return wrap("merchant withdrawal", err)
		}
		who := Actor{Type: "admin", ID: actor.ID}
		if err := postWithdrawal(ctx, tx, id, in.Kind, merchantID, branchID, in.Currency, in.Amount, who, in.Note); err != nil {
			return err
		}
		entry := map[string]any{"merchant": merchantID, "currency": in.Currency, "kind": in.Kind, "amount": in.Amount, "note": in.Note,
			"balance_before": bal.Balance, "balance_after": bal.Balance - in.Amount}
		if feeKey != nil {
			// the fee book's own line, after the balance's (mbPair)
			due, off, err := feePair(ctx, tx, acctFeeOffset, merchantID, branchID, in.Currency)
			if err != nil {
				return err
			}
			if err := postNew(ctx, tx, journal{Kind: "fee_offset", Idem: *feeKey, BranchID: branchID, Currency: in.Currency, Actor: who,
				Note: in.FeeNote}, posting{due.ID, -in.Amount}, posting{off.ID, in.Amount}); err != nil {
				return err
			}
			// paid off, a stopped merchant works again (FW14)
			if err := feeBookSync(ctx, tx, merchantID, in.Currency, feeSync{By: actor}); err != nil {
				return err
			}
			entry["fee_note"], entry["fee_due_before"], entry["fee_due_after"] = in.FeeNote, due.Balance, due.Balance-in.Amount
		} else if in.Kind == MBToTg {
			// a 推广金 the merchant can spend: in a currency of its stores (or
			// one it has already), as every other way in asks (W77)
			if ok, err := tgBookOf(ctx, tx, merchantID, in.Currency); err != nil {
				return err
			} else if !ok {
				return ErrValidation("the merchant keeps no money in that currency")
			}
			// the 推广金's own line, after the balance's (tgPair)
			tg, from, err := tgPair(ctx, tx, acctTgFromMB, merchantID, branchID, in.Currency)
			if err != nil {
				return err
			}
			if err := postNew(ctx, tx, journal{Kind: "tg_from_mb", Idem: fmt.Sprintf("tg_from_mb:%d", id), BranchID: branchID,
				Currency: in.Currency, Actor: who, Note: in.TgNote}, posting{tg.ID, in.Amount}, posting{from.ID, -in.Amount}); err != nil {
				return err
			}
			entry["tg_note"], entry["tg_before"], entry["tg_after"] = in.TgNote, tg.Balance, tg.Balance+in.Amount
		} else {
			entry["paid_on"], entry["ref"] = in.PaidOn, in.TransferRef
		}
		if err := adminAudit(ctx, tx, actor, "mb.withdrawn", "merchant_withdrawal", id, entry); err != nil {
			return err
		}
		if err := mbNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.mbWithdrawal(ctx, id)
}

// RevokeMerchantWithdrawal takes back a withdrawal that was written by
// mistake (W71): journals the other way, the first ones stay as they were.
// The money is in the balance again; a move to the fees is taken back in
// both books at once (W66), so the merchant owes that much again; a move to
// the 推广金 too (W77), while the 推广金 still has it to spare: what the
// clicks spent cannot come back (TG_REVOKE_SHORT).
func (a *App) RevokeMerchantWithdrawal(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*MerchantWithdrawal, error) {
	note, err := feeReason(note)
	if err != nil {
		return nil, err
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var merchantID, branchID, x int64
		var currency, kind, status string
		var feeKey *string
		var booked bool
		err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, kind, amount, status, fee_key, booked_at IS NOT NULL
			FROM merchant_withdrawals WHERE id = $1 FOR UPDATE`, id).Scan(&merchantID, &branchID, &currency, &kind, &x, &status, &feeKey, &booked)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		scope := fmt.Sprintf("admin-mb-revoke:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(note), &done); err != nil || replayed {
			return err
		}
		if status != "done" {
			return ErrInvalidState("this withdrawal was already taken back")
		}
		if !booked {
			return ErrInvalidState("this withdrawal is not booked yet: try again in a little while")
		}
		k := mbKinds[kind]
		var first int64
		if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("%s:%d", k.post, id)).Scan(&first); err != nil {
			return wrap("the withdrawal's journal", err)
		}
		bal, acct, err := mbPair(ctx, tx, k.acct, merchantID, branchID, currency)
		if err != nil {
			return err
		}
		who := Actor{Type: "admin", ID: actor.ID}
		if kind == MBToTg {
			// the 推广金 first gives it back, after the balance is held (mbPair)
			var in int64
			if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, fmt.Sprintf("tg_from_mb:%d", id)).Scan(&in); err != nil {
				return wrap("the move's 推广金 journal", err)
			}
			tg, from, err := tgPair(ctx, tx, acctTgFromMB, merchantID, branchID, currency)
			if err != nil {
				return err
			}
			avail, err := tgAvailable(ctx, tx, tg, merchantID, currency)
			if err != nil {
				return err
			}
			if avail < x {
				return errTgShort("TG_REVOKE_SHORT", "the 推广金 does not hold this much any more (what was spent cannot come back): correct it another way",
					avail, currency)
			}
			if err := postNew(ctx, tx, journal{Kind: "tg_from_mb_revoke", Idem: fmt.Sprintf("tg_from_mb_revoke:%d", id), BranchID: branchID,
				Currency: currency, Actor: who, Note: note, Reverses: in}, posting{tg.ID, -x}, posting{from.ID, x}); err != nil {
				return err
			}
		}
		if err := postNew(ctx, tx, journal{Kind: k.revoke, Idem: fmt.Sprintf("%s:%d", k.revoke, id), BranchID: branchID, Currency: currency,
			Actor: who, Note: note, Reverses: first}, posting{bal.ID, x}, posting{acct.ID, -x}); err != nil {
			return err
		}
		if kind == MBToFee {
			var paid int64
			if feeKey == nil {
				return fmt.Errorf("withdrawal %d to the fees names no fee journal", id)
			}
			if err := tx.QueryRow(ctx, `SELECT id FROM wallet_journals WHERE idem_key = $1`, *feeKey).Scan(&paid); err != nil {
				return wrap("the move's fee journal", err)
			}
			due, off, err := feePair(ctx, tx, acctFeeOffset, merchantID, branchID, currency)
			if err != nil {
				return err
			}
			if err := postNew(ctx, tx, journal{Kind: "fee_offset_revoke", Idem: fmt.Sprintf("fee_offset_revoke:%d", id), BranchID: branchID,
				Currency: currency, Actor: who, Note: note, Reverses: paid}, posting{due.ID, x}, posting{off.ID, -x}); err != nil {
				return err
			}
			// what is owed is back, as old as it was: at the limit, or late,
			// the merchant can only look again
			if err := feeBookSync(ctx, tx, merchantID, currency, feeSync{Late: true, By: actor}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE merchant_withdrawals SET status = 'revoked', revoked_by = $2, revoked_at = now(), revoke_note = $3
			WHERE id = $1`, id, actor.ID, note); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "mb.revoked", "merchant_withdrawal", id, map[string]any{"merchant": merchantID,
			"currency": currency, "kind": kind, "amount": x, "note": note}); err != nil {
			return err
		}
		if err := mbNote(ctx, tx, id); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.mbWithdrawal(ctx, id)
}

// mbNote tells the merchant what was taken out of its balance, or put
// back: queued with the change itself, so that it is told of every one, once
// (review d70f746 B45-4).
func mbNote(ctx context.Context, tx pgx.Tx, id int64) error {
	x, err := scanMBWithdrawal(tx.QueryRow(ctx, `SELECT `+mbWithdrawalCols+mbWithdrawalFrom+` WHERE x.id = $1`, id), true)
	if err != nil {
		return wrap("merchant balance note", err)
	}
	var bal, due, tg int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'mb_balance'
			AND w.currency = $2), 0), COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'fee_due'
			AND w.currency = $2), 0), COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'tg_balance'
			AND w.currency = $2), 0)`, x.MerchantID, x.Currency).Scan(&bal, &due, &tg); err != nil {
		return wrap("merchant balance note", err)
	}
	amt, left, tgLeft := fmtMoney(x.Amount, x.Currency), fmtMoney(bal, x.Currency), fmtMoney(tg, x.Currency)
	dz, de := feeDueText(due, x.Currency)
	var zh, en string
	switch {
	case x.Status == "revoked" && x.Kind == MBToTg:
		zh = fmt.Sprintf("【商家余额】之前从商家余额转去充推广金的 %s 已撤销：%s。商家余额现在 %s；推广金现在 %s。", amt, x.RevokeNote, left, tgLeft)
		en = fmt.Sprintf("[Merchant balance] The %s moved from your balance to your ads credit was taken back: %s. Your balance is %s now; your ads credit holds %s.",
			amt, x.RevokeNote, left, tgLeft)
	case x.Kind == MBToTg:
		zh = fmt.Sprintf("【商家余额】平台从商家余额提出 %s（%s），充进推广金（%s）。商家余额还有 %s；推广金现在 %s。", amt, x.Note, x.TgNote, left, tgLeft)
		en = fmt.Sprintf("[Merchant balance] The platform took %s out of your balance (%s) and put it into your ads credit (%s). Your balance is %s; your ads credit holds %s.",
			amt, x.Note, x.TgNote, left, tgLeft)
	case x.Status == "revoked" && x.Kind == MBToFee:
		zh = fmt.Sprintf("【商家余额】之前从商家余额转去充平台服务费的 %s 已撤销：%s。商家余额现在 %s；平台服务费%s。", amt, x.RevokeNote, left, dz)
		en = fmt.Sprintf("[Merchant balance] The %s moved from your balance to your platform service fees was taken back: %s. Your balance is %s now; platform service fees %s.",
			amt, x.RevokeNote, left, de)
	case x.Status == "revoked":
		zh = fmt.Sprintf("【商家余额】之前记的打款 %s 已撤销：%s。商家余额现在 %s。", amt, x.RevokeNote, left)
		en = fmt.Sprintf("[Merchant balance] The transfer of %s written before was taken back: %s. Your balance is %s now.", amt, x.RevokeNote, left)
	case x.Kind == MBToFee:
		zh = fmt.Sprintf("【商家余额】平台从商家余额提出 %s（%s），充进平台服务费（%s）。商家余额还有 %s；平台服务费%s。", amt, x.Note, x.FeeNote, left, dz)
		en = fmt.Sprintf("[Merchant balance] The platform took %s out of your balance (%s) and paid it into your platform service fees (%s). Your balance is %s; platform service fees %s.",
			amt, x.Note, x.FeeNote, left, de)
	default:
		day := ""
		if x.PaidOn != nil {
			day = *x.PaidOn
		}
		zh = fmt.Sprintf("【商家余额】平台已从商家余额打款 %s（%s，流水号 %s）。商家余额还有 %s。", amt, day, x.TransferRef, left)
		en = fmt.Sprintf("[Merchant balance] The platform transferred %s out of your balance (%s, reference %s). Your balance is %s.",
			amt, day, x.TransferRef, left)
	}
	return feeNoteTx(ctx, tx, x.MerchantID, zh+"\n"+en)
}

// ---- reading the balances ----

// MerchantBalance is a merchant's balance of one currency, from the books.
type MerchantBalance struct {
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name,omitempty"`
	Currency     string `json:"currency"`
	// Balance is what the platform owes the merchant now: CouponIn −
	// TakenBack − PaidOut − ToFee − ToTg. Below 0, the merchant owes it:
	// refunds took back coupons whose money had left the balance already.
	Balance  int64 `json:"balance"`
	CouponIn int64 `json:"coupon_in"`
	// TakenBack is what refunds by dish took back of CouponIn (W72).
	TakenBack int64 `json:"taken_back"`
	PaidOut   int64 `json:"paid_out"`
	ToFee     int64 `json:"to_fee"`
	// ToTg is what was moved to the merchant's 推广金 (W77).
	ToTg int64 `json:"to_tg"`
	// FeeDue is what the merchant owes in platform fees now (below 0: paid
	// ahead), another book: shown to the platform beside the balance, never
	// taken off it.
	FeeDue *int64 `json:"fee_due,omitempty"`
}

// mbBalancesShown is how many balances the platform's list shows at most.
const mbBalancesShown = 1000

// merchantBalances: the ones below 0 first, what the merchants owe, then
// the largest; and whether there are more than are shown (review d70f746
// B45-9).
func (a *App) merchantBalances(ctx context.Context, platform bool, where string, args ...any) ([]MerchantBalance, bool, error) {
	out := []MerchantBalance{}
	err := rowsEach(ctx, a.DB, `SELECT w.merchant_id, m.name, w.currency,
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_balance'), 0), -COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_coupon'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_back'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_paid'), 0), COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_fee'), 0),
			COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_tg'), 0),
			(SELECT d.balance FROM wallet_accounts d WHERE d.merchant_id = w.merchant_id AND d.kind = 'fee_due' AND d.currency = w.currency)
		FROM wallet_accounts w JOIN merchants m ON m.id = w.merchant_id
		WHERE w.kind IN ('mb_balance', 'mb_coupon', 'mb_back', 'mb_paid', 'mb_fee', 'mb_tg') AND `+where+`
		GROUP BY w.merchant_id, m.name, w.currency
		ORDER BY COALESCE(sum(w.balance) FILTER (WHERE w.kind = 'mb_balance'), 0) >= 0, 4 DESC, m.name, w.merchant_id, w.currency
		LIMIT `+fmt.Sprint(mbBalancesShown+1), args, func(r pgx.Rows) error {
		var b MerchantBalance
		if err := r.Scan(&b.MerchantID, &b.MerchantName, &b.Currency, &b.Balance, &b.CouponIn, &b.TakenBack, &b.PaidOut, &b.ToFee,
			&b.ToTg, &b.FeeDue); err != nil {
			return err
		}
		if !platform {
			b.MerchantName, b.FeeDue = "", nil
		}
		out = append(out, b)
		return nil
	})
	if len(out) > mbBalancesShown {
		return out[:mbBalancesShown], true, err
	}
	return out, false, err
}

// MerchantBalanceBoard is the platform's page of the merchants' balances.
type MerchantBalanceBoard struct {
	Balances []MerchantBalance `json:"balances"`
	// BalancesMore: there are more balances than the list shows.
	BalancesMore bool                  `json:"balances_more"`
	Withdrawals  []*MerchantWithdrawal `json:"withdrawals"`
	More         bool                  `json:"more"`
}

// AdminMerchantBalances lists every merchant's balance, the ones below 0
// first, then the largest, and what was taken out of them, newest first; q:
// merchants whose name has it. merchantID above 0: that merchant's only.
// before above 0: only the next page of what was taken out, before that one.
func (a *App) AdminMerchantBalances(ctx context.Context, q string, merchantID, before int64) (*MerchantBalanceBoard, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 60 {
		return nil, ErrValidation("the search is at most 60 characters")
	}
	out := &MerchantBalanceBoard{Balances: []MerchantBalance{}}
	var err error
	if before <= 0 {
		if out.Balances, out.BalancesMore, err = a.merchantBalances(ctx, true,
			`($1 = '' OR strpos(lower(m.name), lower($1)) > 0) AND ($2 = 0 OR m.id = $2)`, q, merchantID); err != nil {
			return nil, err
		}
	}
	out.Withdrawals, out.More, err = a.listMBWithdrawals(ctx, true, before,
		`($1 = '' OR strpos(lower(m.name), lower($1)) > 0) AND ($2 = 0 OR m.id = $2)`, q, merchantID)
	return out, err
}

func (a *App) storeMerchant(ctx context.Context, branchID int64) (int64, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, branchID).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// storeMerchantBalance is what a store's bill page shows of its merchant's
// balance: the balance of each currency and what was taken out of it. It is
// the merchant's, whichever store asks.
func (a *App) storeMerchantBalance(ctx context.Context, branchID int64, s *BillSummary) error {
	merchantID, err := a.storeMerchant(ctx, branchID)
	if err != nil {
		return err
	}
	if s.Balances, _, err = a.merchantBalances(ctx, false, `w.merchant_id = $1`, merchantID); err != nil {
		return err
	}
	s.Withdrawals, s.WithdrawalsMore, err = a.listMBWithdrawals(ctx, false, 0, `x.merchant_id = $1`, merchantID)
	return err
}

// StoreWithdrawals is the next page of what was taken out of the balance of
// a store's merchant, before one the bill page shows (review d70f746 B45-8).
func (a *App) StoreWithdrawals(ctx context.Context, branchID, before int64) ([]*MerchantWithdrawal, bool, error) {
	merchantID, err := a.storeMerchant(ctx, branchID)
	if err != nil {
		return nil, false, err
	}
	return a.listMBWithdrawals(ctx, false, before, `x.merchant_id = $1`, merchantID)
}

// paidOnOK checks the day the platform writes that it paid a merchant or a
// person: a day that was (today in Manila, where the platform pays from:
// brian, review bea0966 B45-5), and no further back than a payment of fees
// may be (review d70f746 B45-5).
func paidOnOK(day string) error {
	on, err := time.Parse("2006-01-02", day)
	if err != nil {
		return ErrValidation("the date paid must be like 2026-12-05")
	}
	now := time.Now()
	loc, err := time.LoadLocation(opsZone)
	if err != nil {
		return err
	}
	if day > now.In(loc).Format("2006-01-02") || on.Before(now.Add(-feePayOldest-24*time.Hour)) {
		return ErrD(http.StatusUnprocessableEntity, "MB_PAID_ON", "the date paid is one of the last 90 days, today at the latest",
			map[string]any{"days": int(feePayOldest / (24 * time.Hour))})
	}
	return nil
}
