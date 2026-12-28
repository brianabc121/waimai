package app

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Returns to a supplier (退回供应商 TG-, docs/INVENTORY_DESIGN.md §9.4):
// the goods go out at the average cost of the moment (KC4); the supplier
// takes them back at what it agrees to (by default what the store last
// paid it for them), and the store owes it that much less
// (supplier_return, BALANCE_CHECK.md W39). When the two differ, the
// difference (退回差价) is this period's cost: KC12 says the goods out plus
// the difference are what the supplier took them back at.

var returnReasons = map[string]bool{"broken": true, "wrong": true, "expired": true, "quality": true, "other": true}

type ReturnLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	UnitQty     int64  `json:"unit_qty"`
	// what the supplier takes it back at (nil: what the store last paid it)
	Bill   *int64 `json:"bill"`
	Reason string `json:"reason"`
}

type ReturnInput struct {
	SupplierID int64             `json:"supplier_id"`
	Note       string            `json:"note"`
	PhotoIDs   []int64           `json:"photo_ids"`
	Lines      []ReturnLineInput `json:"lines"`
	// the supplier gave the money back there and then (a supplier paid on
	// the spot): into the drawer or by transfer, at most what it then owes
	Refund *ReceiptPay `json:"refund"` // amount 0: all the supplier takes off
}

// PostReturn returns goods to a supplier. The same idempotency key gives
// back the same return.
func (a *App) PostReturn(ctx context.Context, u *User, branchID int64, in ReturnInput, idemKey string, actor Actor) (*StockDoc, error) {
	return a.postReturn(ctx, u, branchID, in, idemKey, actor, nil)
}

// docHook runs in the transaction that writes a stock doc, once the doc is
// written: a staff ask it settles (店员申请退货, docs/INVENTORY_FORM_DESIGN.md §11).
type docHook func(ctx context.Context, tx pgx.Tx, docID int64, no string) error

func (a *App) postReturn(ctx context.Context, u *User, branchID int64, in ReturnInput, idemKey string, actor Actor, hook docHook) (*StockDoc, error) {
	sent, goods := hashJSON(in), sentGoods{supplier: in.SupplierID, books: sentBooks(in.SupplierID, in.Lines)}
	for _, l := range in.Lines {
		goods.add(l.StockItemID, l.UnitID, l.UnitQty)
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 300 {
		return nil, ErrValidation("the note is up to 300 characters")
	}
	if len(in.Lines) == 0 || len(in.Lines) > receiptLinesMax {
		return nil, ErrValidation("a return has 1 to 100 lines")
	}
	if len(in.PhotoIDs) > receiptPhotoMax {
		return nil, ErrValidation("up to 3 photos")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var key *string
	if idemKey != "" {
		k := fmt.Sprintf("%d:return:%s", branchID, idemKey)
		key = &k
	}
	var docID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if docID, err = stockDocSent(ctx, tx, key, sent, goods); err != nil || docID != 0 {
			return err
		}
		s, err := supplierOf(ctx, tx, branchID, in.SupplierID)
		if err != nil {
			return err
		}
		paid, err := supplierPrices(ctx, tx, branchID)
		if err != nil {
			return err
		}
		type line struct {
			docLine
			bill   int64
			reason string
		}
		ls := make([]line, len(in.Lines))
		ids := make([]int64, len(in.Lines))
		for i, x := range in.Lines {
			if x.UnitQty <= 0 || x.UnitQty > 1_000_000_000 || (x.Bill != nil && (*x.Bill < 0 || *x.Bill > 1_000_000_000_000)) {
				return ErrValidation("every line needs how many")
			}
			if !returnReasons[x.Reason] {
				return ErrValidation("why is it going back")
			}
			var unit string
			if err := tx.QueryRow(ctx, `SELECT unit FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`, x.StockItemID, mid).
				Scan(&unit); err != nil {
				if isNoRows(err) {
					return ErrValidation("no such stock item")
				}
				return err
			}
			var factor int64 = stock.Milli
			if x.UnitID != nil {
				err := tx.QueryRow(ctx, `SELECT name, factor FROM stock_units WHERE id=$1 AND stock_item_id=$2`, *x.UnitID, x.StockItemID).
					Scan(&unit, &factor)
				if isNoRows(err) {
					return ErrValidation("no such unit")
				} else if err != nil {
					return err
				}
			}
			l := line{docLine: docLine{item: x.StockItemID, unitID: x.UnitID, unitName: unit, unitQty: x.UnitQty,
				qty: stock.MulDiv(x.UnitQty, factor, stock.Milli)}, reason: x.Reason}
			if l.qty <= 0 {
				return ErrValidation("every line needs how many")
			}
			ls[i], ids[i] = l, x.StockItemID
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		for i, x := range in.Lines {
			l := &ls[i]
			lv := levels[l.item]
			if x.Bill != nil {
				l.bill = *x.Bill
			} else if p, ok := paid[[2]int64{s.ID, l.item}]; ok {
				// what the store last paid this supplier for it
				l.bill = stock.MulDiv(l.qty, p, stock.Milli*1000)
			} else {
				l.bill = lv.AtLast(l.qty)
			}
			// out at the average cost of the moment (KC4)
			lv.Level, l.amt = stock.Out(lv.Level, l.qty)
			levels[l.item] = lv
		}
		seq, err := nextDocSeq(ctx, tx, branchID, "return")
		if err != nil {
			return err
		}
		no := docNo("return", seq)
		var total, bill int64
		for _, l := range ls {
			total += l.amt
			bill += l.bill
		}
		if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, supplier_name, supplier_id, note, total, idem, created_by,
			idem_hash, idem_books) VALUES ($1, 'return', $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`, branchID, seq, s.Name, s.ID, in.Note, total, key,
			nullID(actor.ID), sent, goods.books).Scan(&docID); err != nil {
			return err
		}
		user := moveUser(actor)
		doc := docID
		for i, l := range ls {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, bill,
				reason, sort) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, l.amt, l.bill,
				l.reason, i); err != nil {
				return err
			}
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "supplier_return", qty: -l.qty, amount: -l.amt,
				docID: &doc, userID: user, note: no}); err != nil {
				return err
			}
		}
		if bill > 0 {
			cur, err := branchCurrency(ctx, tx, branchID)
			if err != nil {
				return err
			}
			jid, err := postSupplier(ctx, tx, "supplier_return", returnKey(branchID, no), branchID, s.ID, cur, acctPurchase, -bill, actor, no, 0)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET journal_id=$2 WHERE id=$1`, docID, jid); err != nil {
				return err
			}
		}
		// the money back now (现结): all of what the supplier takes off
		// unless less is given
		if in.Refund != nil && in.Refund.Amount == 0 && in.Refund.Way != "" {
			in.Refund.Amount = bill
		}
		if in.Refund != nil && in.Refund.Amount > 0 {
			if !mayPaySuppliers(u, branchID) {
				return errNoPurchasePerm
			}
			var rk *string
			if key != nil {
				k := *key + ":refund"
				rk = &k
			}
			doc := docID
			if _, err := supplierMoveTx(ctx, tx, u, branchID, SupplierMoveInput{SupplierID: s.ID, Kind: "refund", Amount: in.Refund.Amount,
				// the receipt's photo goes with the money, as paying at the door's does (review 5b80f72 B07-15)
				Way: in.Refund.Way, Ref: in.Refund.Ref, PhotoIDs: in.Refund.PhotoIDs}, &doc, rk, actor); err != nil {
				return err
			}
		}
		if err := attachStockPhotos(ctx, tx, u, branchID, docID, in.PhotoIDs); err != nil {
			return err
		}
		if hook != nil {
			if err := hook(ctx, tx, docID, no); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockDocOne(ctx, u, branchID, docID)
}
