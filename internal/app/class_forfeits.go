package app

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// A late cancel or a missed class takes a use of the guest's card when the
// store says so (课包迟取消扣次, docs/SERVICE_DESIGN.md §5.11, G9, Q36):
// no order and no money, one journal pack_forfeit (docs/BALANCE_CHECK.md
// §2.3, W25): the card's principal for one use, by BK6's rounding (what is
// left ÷ the uses left, rounded up, the last use takes all), moves from the
// guest's card principal to the store's card forfeits (store_pack_forfeit).
// The store taking the miss back gives the use back (pack_unforfeit).

// acctPackForfeit is the store's side of the uses its cards lost to late
// cancels and missed classes (课包违约收入).
const acctPackForfeit = "store_pack_forfeit"

// forfeitPack takes one use of the guest's card for this class: the card
// that runs out first, as the desk offers them (packChoices). No card, a
// frozen store balance or a card whose use is worth nothing: nothing is
// taken.
func (a *App) forfeitPack(ctx context.Context, tx pgx.Tx, b *Branch, c *classRow, seatID int64, phone, reason string, actor Actor) error {
	if phone == "" {
		return nil
	}
	var packID, cust int64
	var currency, name string
	err := tx.QueryRow(ctx, `SELECT p.id, p.customer_id, p.currency, p.name FROM customer_packs p JOIN customers cu ON cu.id = p.customer_id
		WHERE p.branch_id=$1 AND cu.phone=$2 AND p.status='active' AND p.uses_left > 0 AND p.currency=$4
			AND (p.expires_at IS NULL OR p.expires_at > now()) AND $3 = ANY(p.item_ids)
		ORDER BY p.expires_at NULLS LAST, p.id LIMIT 1`, b.ID, phone, c.ItemID, b.Currency).Scan(&packID, &cust, &currency, &name)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	// the customer's account first, then the card (as usePacks)
	acct, err := walletAccount(ctx, tx, acctPack, b.ID, cust, currency)
	if err != nil {
		return err
	}
	if acct.Frozen {
		return nil
	}
	var left int
	var principal int64
	var status string
	if err := tx.QueryRow(ctx, `SELECT uses_left, principal_left, status FROM customer_packs WHERE id=$1 FOR UPDATE`, packID).
		Scan(&left, &principal, &status); err != nil {
		return err
	}
	if status != "active" || left <= 0 {
		return nil
	}
	p := packShare(principal, left)
	if p <= 0 {
		return nil
	}
	var fid int64
	if err := tx.QueryRow(ctx, `INSERT INTO pack_forfeits (pack_id, branch_id, seat_id, principal, reason) VALUES ($1,$2,$3,$4,$5)
		RETURNING id`, packID, b.ID, seatID, p, reason).Scan(&fid); err != nil {
		return err
	}
	fund, err := walletAccount(ctx, tx, acctPackForfeit, b.ID, 0, currency)
	if err != nil {
		return err
	}
	jid, fresh, err := postJournal(ctx, tx, journal{Kind: "pack_forfeit", Idem: fmt.Sprintf("pack_forfeit:%d", fid), BranchID: b.ID,
		Currency: currency, Actor: actor, Note: name}, posting{acct.ID, -p}, posting{fund.ID, p})
	if err != nil {
		return err
	}
	if !fresh {
		return Err(http.StatusConflict, "WALLET_DUPLICATE", "this balance change was already booked: look again")
	}
	if _, err := tx.Exec(ctx, `UPDATE pack_forfeits SET journal_id=$2 WHERE id=$1`, fid, jid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_packs SET uses_left = uses_left - 1, principal_left = principal_left - $2,
		status = CASE WHEN uses_left - 1 = 0 THEN 'used_up' ELSE status END WHERE id=$1`, packID, p); err != nil {
		return err
	}
	if err := audit(ctx, tx, b.ID, 0, actor, "pack.forfeited", map[string]any{"pack": packID, "seat": seatID, "principal": p,
		"reason": reason}); err != nil {
		return err
	}
	zh, en, key := "迟取消，课包扣了一次", "Cancelled late: one use of your card was taken", "class_late_taken"
	if reason == SeatNoShow {
		zh, en, key = "缺课，课包扣了一次", "Missed the class: one use of your card was taken", "class_missed_taken"
	}
	return a.tellClass(ctx, tx, c, []int64{cust}, key, zh, en)
}

// returnForfeit gives back the use a seat's late cancel or miss took. A
// card given back since cannot take it back (PACK_REFUNDED): giving the
// card back settled its uses.
func (a *App) returnForfeit(ctx context.Context, tx pgx.Tx, seatID int64, actor Actor) error {
	var fid, packID, p, cust, branch int64
	var currency, status, name string
	err := tx.QueryRow(ctx, `SELECT f.id, f.pack_id, f.principal, c.customer_id, c.branch_id, c.currency, c.status, c.name
		FROM pack_forfeits f JOIN customer_packs c ON c.id = f.pack_id WHERE f.seat_id=$1 AND f.returned_at IS NULL`, seatID).
		Scan(&fid, &packID, &p, &cust, &branch, &currency, &status, &name)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	if status == "refunded" {
		return Err(http.StatusConflict, "PACK_REFUNDED", "the card this use was taken from was given back already")
	}
	acct, err := walletAccount(ctx, tx, acctPack, branch, cust, currency)
	if err != nil {
		return err
	}
	// the card as it is once it is ours (review 5b80f72 B13-2, as returnPackUses)
	if err := tx.QueryRow(ctx, `SELECT status FROM customer_packs WHERE id=$1 FOR UPDATE`, packID).Scan(&status); err != nil {
		return err
	}
	if status == "refunded" {
		return Err(http.StatusConflict, "PACK_REFUNDED", "the card this use was taken from was given back already")
	}
	fund, err := walletAccount(ctx, tx, acctPackForfeit, branch, 0, currency)
	if err != nil {
		return err
	}
	jid, fresh, err := postJournal(ctx, tx, journal{Kind: "pack_unforfeit", Idem: fmt.Sprintf("pack_unforfeit:%d", fid),
		BranchID: branch, Currency: currency, Actor: actor, Note: name}, posting{acct.ID, p}, posting{fund.ID, -p})
	if err != nil {
		return err
	}
	if !fresh {
		return Err(http.StatusConflict, "WALLET_DUPLICATE", "this balance change was already booked: look again")
	}
	if _, err := tx.Exec(ctx, `UPDATE pack_forfeits SET returned_at=now(), return_journal_id=$2 WHERE id=$1`, fid, jid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_packs SET uses_left = uses_left + 1, principal_left = principal_left + $2,
		status = 'active' WHERE id=$1`, packID, p); err != nil {
		return err
	}
	return audit(ctx, tx, branch, 0, actor, "pack.forfeit_returned", map[string]any{"pack": packID, "seat": seatID, "principal": p})
}
