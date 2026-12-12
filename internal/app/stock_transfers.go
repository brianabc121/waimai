package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Transfers and requests between the stores of one merchant (调拨 DB- and
// 要货 YH-, docs/INVENTORY_DESIGN.md §12, Q18, KC10). A transfer is the
// sending store's: sent, every line leaves its book at the average cost of
// the moment (transfer_out, KC4) and is on the way; the other store takes
// it in as it came (transfer_in at the amount sent × what came ÷ what was
// sent, setting its last price like a purchase); the rest was lost on the
// way (途中损耗), borne by the sender unless the receiver says it is theirs:
// the amount sent = the amount in + the amount lost (KC10). Before it is
// taken in, the sender may call it back: every line back at what it went
// out at. A taken-in transfer is not undone: a transfer the other way puts
// it right. A request is the asking store's: the store asked sends what it
// can as a transfer for it, or says no.

const (
	transferLinesMax = 100
	transferNoteMax  = 200
	// on the way longer than this, both stores are told (once a day)
	transitDays = 3
)

type TransferLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	UnitQty     int64  `json:"unit_qty"`
}

// TransferInput is a transfer sent to another store of the merchant, maybe
// for its request.
type TransferInput struct {
	ToBranch  int64               `json:"to_branch"`
	Lines     []TransferLineInput `json:"lines"`
	Note      string              `json:"note"`
	RequestID *int64              `json:"request_id"`
	// the template it was made from (§13)
	TemplateID *int64 `json:"template_id"`
}

// GoodsRequestInput is a request of goods from another store of the merchant.
type GoodsRequestInput struct {
	FromBranch int64               `json:"from_branch"`
	Lines      []TransferLineInput `json:"lines"`
	Note       string              `json:"note"`
	TemplateID *int64              `json:"template_id"`
}

// TransferGot is what came of a line (base thousandths).
type TransferGot struct {
	LineID int64 `json:"line_id"`
	Got    int64 `json:"got"`
}

// TransferReceiveInput takes a transfer in: what came of each line (a line
// not named came as it was sent), and who bears what did not (from: the
// sender, the default; to: this store).
type TransferReceiveInput struct {
	Lines  []TransferGot `json:"lines"`
	LossBy string        `json:"loss_by"`
}

// StockStore is another store of the merchant.
type StockStore struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// TransferDoc is a transfer or a request as one of its two stores sees it.
// Amounts show to who may see costs.
type TransferDoc struct {
	ID       int64          `json:"id"`
	No       string         `json:"no"`
	Kind     string         `json:"kind"`
	Status   string         `json:"status"`
	FromID   int64          `json:"from_id"`
	FromName string         `json:"from_name"`
	ToID     int64          `json:"to_id"`
	ToName   string         `json:"to_name"`
	Mine     bool           `json:"mine"` // this store's own (it sends, or asks)
	Lines    []StockDocLine `json:"lines"`
	// sent, taken in, lost on the way (a transfer)
	Total     *int64 `json:"total"`
	GotTotal  *int64 `json:"got_total,omitempty"`
	LossTotal *int64 `json:"loss_total,omitempty"`
	LossBy    string `json:"loss_by,omitempty"`
	Note      string `json:"note"`
	// a request said no to: why
	RejectNote string     `json:"reject_note,omitempty"`
	By         string     `json:"by"`
	CreatedAt  time.Time  `json:"created_at"`
	ReceivedAt *time.Time `json:"received_at,omitempty"`
	ReceivedBy string     `json:"received_by,omitempty"`
	// a transfer for a request; a request's transfer
	RequestID  *int64 `json:"request_id,omitempty"`
	RequestNo  string `json:"request_no,omitempty"`
	TransferNo string `json:"transfer_no,omitempty"`
	// whole days on the way so far
	Days int `json:"days"`
}

// TransferList is a store's transfers and requests, both ways, and the other
// stores of the merchant.
type TransferList struct {
	Stores   []StockStore  `json:"stores"`
	Docs     []TransferDoc `json:"docs"`
	Requests []TransferDoc `json:"requests"`
	CanCost  bool          `json:"can_cost"`
}

var (
	errTransferClosed = Err(http.StatusConflict, "TRANSFER_CLOSED", "this transfer was taken in or called back already")
	errRequestClosed  = Err(http.StatusConflict, "REQUEST_CLOSED", "this request was sent, withdrawn or said no to already")
	errStoreNoStock   = Err(http.StatusConflict, "STORE_NO_STOCK", "that store has not turned inventory on")
)

// otherStores are the merchant's other stores, with whether stock is on.
func otherStores(ctx context.Context, q Querier, branchID int64) ([]StockStore, error) {
	out := []StockStore{}
	err := rowsEach(ctx, q, `SELECT b.id, b.name, COALESCE(i.enabled, false) FROM branches b
		LEFT JOIN inventory_settings i ON i.branch_id = b.id
		WHERE b.merchant_id = (SELECT merchant_id FROM branches WHERE id=$1) AND b.id <> $1 AND b.deleted_at IS NULL
		ORDER BY b.id`, []any{branchID}, func(r pgx.Rows) error {
		var s StockStore
		err := r.Scan(&s.ID, &s.Name, &s.Enabled)
		out = append(out, s)
		return err
	})
	return out, err
}

// sameMerchantStore checks the other store is the merchant's, with stock on.
func sameMerchantStore(ctx context.Context, q Querier, branchID, other int64) error {
	if other == branchID {
		return ErrValidation("choose another store")
	}
	stores, err := otherStores(ctx, q, branchID)
	if err != nil {
		return err
	}
	for _, s := range stores {
		if s.ID == other {
			if !s.Enabled {
				return errStoreNoStock
			}
			return nil
		}
	}
	return ErrValidation("no such store of the merchant")
}

// transferLines reads lines of stock items of the merchant that keep a
// book (not one taken from its parts, not a good's own), each once.
func transferLines(ctx context.Context, q Querier, merchantID int64, in []TransferLineInput) ([]docLine, error) {
	if len(in) == 0 {
		return nil, ErrValidation("at least one line")
	}
	if len(in) > transferLinesMax {
		return nil, ErrValidation("at most 100 lines")
	}
	seen := map[int64]bool{}
	out := make([]docLine, 0, len(in))
	for _, x := range in {
		if seen[x.StockItemID] {
			return nil, ErrValidation("each stock item once")
		}
		seen[x.StockItemID] = true
		if x.UnitQty <= 0 || x.UnitQty > stockQtyMax {
			return nil, ErrValidation("every line needs how many")
		}
		var unit, class, mode string
		var forItem *int64
		if err := q.QueryRow(ctx, `SELECT unit, class, semi_mode, COALESCE(for_item, for_hq_item) FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
			x.StockItemID, merchantID).Scan(&unit, &class, &mode, &forItem); err != nil {
			if isNoRows(err) {
				return nil, ErrValidation("no such stock item")
			}
			return nil, err
		}
		if class == "semi" && mode == "expand" {
			return nil, ErrValidation("a semi-finished item taken from its parts has no book: send its parts")
		}
		if forItem != nil {
			return nil, ErrValidation("a good's own stock is the store's: it is not sent")
		}
		l := docLine{item: x.StockItemID, unitName: unit, unitQty: x.UnitQty}
		var factor int64 = stock.Milli
		if x.UnitID != nil {
			err := q.QueryRow(ctx, `SELECT name, factor FROM stock_units WHERE id=$1 AND stock_item_id=$2`, *x.UnitID, x.StockItemID).
				Scan(&l.unitName, &factor)
			if isNoRows(err) {
				return nil, ErrValidation("no such unit")
			} else if err != nil {
				return nil, err
			}
			l.unitID = x.UnitID
		}
		if l.qty = stock.MulDiv(x.UnitQty, factor, stock.Milli); l.qty <= 0 || l.qty > stockQtyMax {
			return nil, ErrValidation("every line needs how many")
		}
		out = append(out, l)
	}
	return out, nil
}

func transferNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > transferNoteMax {
		return "", ErrValidation("the note is up to 200 characters")
	}
	return note, nil
}

func stockKey(branchID int64, kind, idemKey string) *string {
	if idemKey == "" {
		return nil
	}
	k := fmt.Sprintf("%d:%s:%s", branchID, kind, idemKey)
	return &k
}

// SendTransfer sends goods to another store of the merchant: every line
// out of this store's book at the average cost of the moment, on the way
// until taken in. For a request, the request is answered by it. The same
// idempotency key gives back the same transfer.
func (a *App) SendTransfer(ctx context.Context, u *User, branchID int64, in TransferInput, idemKey string, actor Actor) (*TransferDoc, error) {
	note, err := transferNote(in.Note)
	if err != nil {
		return nil, err
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, errNoInventory
	}
	key := stockKey(branchID, "transfer", idemKey)
	var docID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if key != nil {
			if err := tx.QueryRow(ctx, `SELECT id FROM stock_docs WHERE idem=$1`, *key).Scan(&docID); err == nil {
				return nil
			} else if !isNoRows(err) {
				return err
			}
		}
		if err := sameMerchantStore(ctx, tx, branchID, in.ToBranch); err != nil {
			return err
		}
		mid, err := merchantOfBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		lines, err := transferLines(ctx, tx, mid, in.Lines)
		if err != nil {
			return err
		}
		if in.RequestID != nil {
			var status string
			var asker, asked int64
			err := tx.QueryRow(ctx, `SELECT status, branch_id, other_branch FROM stock_docs WHERE id=$1 AND kind='request' FOR UPDATE`,
				*in.RequestID).Scan(&status, &asker, &asked)
			if isNoRows(err) || err == nil && (asked != branchID || asker != in.ToBranch) {
				return ErrValidation("no such request of that store")
			} else if err != nil {
				return err
			}
			if status != "sent" {
				return errRequestClosed
			}
		}
		ids := make([]int64, len(lines))
		for i, l := range lines {
			ids[i] = l.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		var total int64
		for i := range lines {
			lv := levels[lines[i].item]
			lv.Level, lines[i].amt = stock.Out(lv.Level, lines[i].qty)
			levels[lines[i].item] = lv
			total += lines[i].amt
			// kept by its expiry: what goes carries the earliest date there
			// is (§13), the safe side
			var on *time.Time
			if err := tx.QueryRow(ctx, `SELECT min(b.expires_on) FROM stock_batches b JOIN stock_items s ON s.id = b.stock_item_id
				WHERE b.branch_id=$1 AND b.stock_item_id=$2 AND b.left_qty > 0 AND s.expiry`, branchID, lines[i].item).Scan(&on); err != nil {
				return err
			}
			if on != nil {
				d := on.Format(time.DateOnly)
				lines[i].expires = &d
			}
		}
		seq, err := nextDocSeq(ctx, tx, branchID, "transfer")
		if err != nil {
			return err
		}
		no := docNo("transfer", seq)
		user := moveUser(actor)
		if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, note, total, idem, created_by, posted_at,
			posted_by, other_branch, request_id) VALUES ($1, 'transfer', $2, 'sent', $3, $4, $5, $6, now(), $7, $8, $9) RETURNING id`,
			branchID, seq, note, total, key, nullID(actor.ID), user, in.ToBranch, in.RequestID).Scan(&docID); err != nil {
			return err
		}
		if err := useTemplate(ctx, tx, branchID, docID, "transfer", in.TemplateID, actor); err != nil {
			return err
		}
		doc := docID
		for i, l := range lines {
			var lineID int64
			if err := tx.QueryRow(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, sort,
				expires_on) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, l.amt, i,
				l.expires).Scan(&lineID); err != nil {
				return err
			}
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "transfer_out", qty: -l.qty, amount: -l.amt,
				docID: &doc, userID: user, note: no, idem: fmt.Sprintf("transfer-out:%d", lineID)}); err != nil {
				return err
			}
		}
		if in.RequestID != nil {
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='done' WHERE id=$1`, *in.RequestID); err != nil {
				return err
			}
		}
		from, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		who, err := stockPeople(ctx, tx, in.ToBranch, PermInventoryManage, PermInventoryDaily)
		if err != nil {
			return err
		}
		if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.transfer", BodyKey: "sys.push.kc.transfer_body",
			Args: []string{"store", from.Name, "no", no}, Tag: fmt.Sprintf("stock-transfer-%d", docID), URL: "/merchant/stock/transfer"}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// ReceiveTransfer takes a transfer in at the receiving store: each line as
// it came, at the amount sent × what came ÷ what was sent (KC10), setting
// the last price; a book below zero is made good with a cost adjustment
// (KC5). What did not come is lost on the way, borne as said.
func (a *App) ReceiveTransfer(ctx context.Context, u *User, branchID, docID int64, in TransferReceiveInput, actor Actor) (*TransferDoc, error) {
	if in.LossBy == "" {
		in.LossBy = "from"
	}
	if in.LossBy != "from" && in.LossBy != "to" {
		return nil, ErrValidation("who bears what was lost: from or to")
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, errNoInventory
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var seq int
		var from int64
		err := tx.QueryRow(ctx, `SELECT status, seq, branch_id FROM stock_docs WHERE id=$1 AND kind='transfer' AND other_branch=$2 FOR UPDATE`,
			docID, branchID).Scan(&status, &seq, &from)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "sent" {
			return errTransferClosed
		}
		type line struct {
			id, item, qty, amt, got int64
			expires                 *string
		}
		var ls []line
		if err := rowsEach(ctx, tx, `SELECT id, stock_item_id, qty, amount, to_char(expires_on, 'YYYY-MM-DD') FROM stock_doc_lines
			WHERE doc_id=$1 ORDER BY sort, id`, []any{docID}, func(r pgx.Rows) error {
			var l line
			err := r.Scan(&l.id, &l.item, &l.qty, &l.amt, &l.expires)
			l.got = l.qty
			ls = append(ls, l)
			return err
		}); err != nil {
			return err
		}
		at := map[int64]int{}
		for i, l := range ls {
			at[l.id] = i
		}
		for _, g := range in.Lines {
			i, ok := at[g.LineID]
			if !ok {
				return ErrValidation("no such line")
			}
			if g.Got < 0 || g.Got > ls[i].qty {
				return ErrValidation("what came: from 0 to what was sent")
			}
			ls[i].got = g.Got
		}
		ids := make([]int64, len(ls))
		for i, l := range ls {
			ids[i] = l.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		user, no := moveUser(actor), docNo("transfer", seq)
		doc := docID
		for _, l := range ls {
			gotAmt := stock.MulDiv(l.amt, l.got, l.qty)
			if _, err := tx.Exec(ctx, `UPDATE stock_doc_lines SET got=$2, got_amount=$3 WHERE id=$1`, l.id, l.got, gotAmt); err != nil {
				return err
			}
			if l.got == 0 {
				continue
			}
			lv := levels[l.item]
			var adj int64
			lv.Level, adj = stock.In(lv.Level, l.got, gotAmt, true)
			levels[l.item] = lv
			idem := fmt.Sprintf("transfer-in:%d", l.id)
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "transfer_in", qty: l.got, amount: gotAmt,
				docID: &doc, userID: user, note: no, idem: idem, expires: l.expires}); err != nil {
				return err
			}
			if adj != 0 {
				if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "cost_adjust", amount: adj,
					docID: &doc, userID: user, note: no, idem: idem + ":adj"}); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='done', received_at=now(), received_by=$2, loss_by=$3 WHERE id=$1`,
			docID, nullID(actor.ID), in.LossBy); err != nil {
			return err
		}
		if err := branchChanged(ctx, tx, from); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// CallBackTransfer calls a transfer back before it is taken in: every line
// back into the sending store at what it went out at (stock.In; below zero
// a cost adjustment). The moves stay; the transfer is marked called back.
func (a *App) CallBackTransfer(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*TransferDoc, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var seq int
		var to int64
		err := tx.QueryRow(ctx, `SELECT status, seq, other_branch FROM stock_docs WHERE id=$1 AND kind='transfer' AND branch_id=$2 FOR UPDATE`,
			docID, branchID).Scan(&status, &seq, &to)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "sent" {
			return errTransferClosed
		}
		type back struct{ line, item, qty, amt int64 }
		var bs []back
		if err := rowsEach(ctx, tx, `SELECT l.id, l.stock_item_id, -m.qty, -m.amount FROM stock_doc_lines l
			JOIN stock_moves m ON m.idem = 'transfer-out:' || l.id WHERE l.doc_id=$1 ORDER BY l.sort, l.id`, []any{docID},
			func(r pgx.Rows) error {
				var b back
				err := r.Scan(&b.line, &b.item, &b.qty, &b.amt)
				bs = append(bs, b)
				return err
			}); err != nil {
			return err
		}
		ids := make([]int64, len(bs))
		for i, b := range bs {
			ids[i] = b.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		user, no := moveUser(actor), docNo("transfer", seq)
		doc := docID
		for _, b := range bs {
			lv := levels[b.item]
			var adj int64
			lv.Level, adj = stock.In(lv.Level, b.qty, b.amt, false)
			levels[b.item] = lv
			idem := fmt.Sprintf("transfer-back:%d", b.line)
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: b.item, kind: "transfer_out", qty: b.qty, amount: b.amt,
				docID: &doc, userID: user, note: no, idem: idem}); err != nil {
				return err
			}
			if adj != 0 {
				if err := postMove(ctx, tx, stockMove{branch: branchID, item: b.item, kind: "cost_adjust", amount: adj,
					docID: &doc, userID: user, note: no, idem: idem + ":adj"}); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now(), voided_by=$2 WHERE id=$1`,
			docID, nullID(actor.ID)); err != nil {
			return err
		}
		// a request it answered is open again
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='sent' WHERE id = (SELECT request_id FROM stock_docs WHERE id=$1)
			AND status='done'`, docID); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// AskGoods writes a request of goods from another store of the merchant,
// which is told.
func (a *App) AskGoods(ctx context.Context, u *User, branchID int64, in GoodsRequestInput, idemKey string, actor Actor) (*TransferDoc, error) {
	note, err := transferNote(in.Note)
	if err != nil {
		return nil, err
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, errNoInventory
	}
	key := stockKey(branchID, "request", idemKey)
	var docID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if key != nil {
			if err := tx.QueryRow(ctx, `SELECT id FROM stock_docs WHERE idem=$1`, *key).Scan(&docID); err == nil {
				return nil
			} else if !isNoRows(err) {
				return err
			}
		}
		if err := sameMerchantStore(ctx, tx, branchID, in.FromBranch); err != nil {
			return err
		}
		mid, err := merchantOfBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		lines, err := transferLines(ctx, tx, mid, in.Lines)
		if err != nil {
			return err
		}
		seq, err := nextDocSeq(ctx, tx, branchID, "request")
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, note, idem, created_by, other_branch)
			VALUES ($1, 'request', $2, 'sent', $3, $4, $5, $6) RETURNING id`, branchID, seq, note, key, nullID(actor.ID), in.FromBranch).
			Scan(&docID); err != nil {
			return err
		}
		if err := useTemplate(ctx, tx, branchID, docID, "request", in.TemplateID, actor); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, sort)
				VALUES ($1,$2,$3,$4,$5,$6,0,$7)`, docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, i); err != nil {
				return err
			}
		}
		asker, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		who, err := stockPeople(ctx, tx, in.FromBranch, PermInventoryManage)
		if err != nil {
			return err
		}
		return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.request", BodyKey: "sys.push.kc.request_body",
			Args: []string{"store", asker.Name, "no", docNo("request", seq)}, Tag: fmt.Sprintf("stock-request-%d", docID),
			URL: "/merchant/stock/transfer"})
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// CloseRequest withdraws a request (the asking store) or says no to it
// (the store asked, with why) while nothing was sent for it.
func (a *App) CloseRequest(ctx context.Context, u *User, branchID, docID int64, note string, actor Actor) (*TransferDoc, error) {
	note, err := transferNote(note)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var asker, asked int64
		err := tx.QueryRow(ctx, `SELECT status, branch_id, other_branch FROM stock_docs WHERE id=$1 AND kind='request'
			AND $2 IN (branch_id, other_branch) FOR UPDATE`, docID, branchID).Scan(&status, &asker, &asked)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "sent" {
			return errRequestClosed
		}
		if branchID == asker {
			_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='closed', voided_at=now(), voided_by=$2 WHERE id=$1`, docID, nullID(actor.ID))
			return err
		}
		if note == "" {
			return ErrValidation("say why")
		}
		_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='rejected', reject_note=$3, voided_at=now(), voided_by=$2 WHERE id=$1`,
			docID, nullID(actor.ID), note)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// StockTransfers is the store's transfers and requests, both ways.
func (a *App) StockTransfers(ctx context.Context, u *User, branchID int64) (*TransferList, error) {
	out := &TransferList{CanCost: canCost(u, branchID)}
	var err error
	if out.Stores, err = otherStores(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Docs, err = transferDocs(ctx, a.DB, u, branchID, "transfer", "true", 100); err != nil {
		return nil, err
	}
	out.Requests, err = transferDocs(ctx, a.DB, u, branchID, "request", "true", 50)
	return out, err
}

// TransfersToTake are the transfers on the way to the store (the
// workbench takes them in, §15).
func (a *App) TransfersToTake(ctx context.Context, u *User, branchID int64) ([]TransferDoc, error) {
	return transferDocs(ctx, a.DB, u, branchID, "transfer", "d.other_branch = $1 AND d.status = 'sent'", 50)
}

func (a *App) TransferOne(ctx context.Context, u *User, branchID, docID int64) (*TransferDoc, error) {
	ds, err := transferDocs(ctx, a.DB, u, branchID, "", "d.id=$2", 1, docID)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, ErrNotFound
	}
	return &ds[0], nil
}

func transferDocs(ctx context.Context, q Querier, u *User, branchID int64, kind, where string, limit int, args ...any) ([]TransferDoc, error) {
	costs := canCost(u, branchID)
	rows, err := q.Query(ctx, `SELECT d.id, d.kind, d.seq, d.status, d.branch_id, fb.name, d.other_branch, tb.name, d.note, d.total,
		COALESCE(d.loss_by, ''), d.reject_note, `+fmt.Sprintf(personName, "u")+`, d.created_at, d.received_at, `+fmt.Sprintf(personName, "ru")+`,
		d.request_id, COALESCE(rq.seq, 0), COALESCE((SELECT t.seq FROM stock_docs t WHERE t.request_id = d.id AND t.status <> 'voided'
			ORDER BY t.id DESC LIMIT 1), 0)
		FROM stock_docs d JOIN branches fb ON fb.id = d.branch_id JOIN branches tb ON tb.id = d.other_branch
		LEFT JOIN users u ON u.id = d.created_by LEFT JOIN users ru ON ru.id = d.received_by
		LEFT JOIN stock_docs rq ON rq.id = d.request_id
		WHERE $1 IN (d.branch_id, d.other_branch) AND d.kind IN ('transfer', 'request') AND ($`+fmt.Sprint(len(args)+2)+` = '' OR d.kind = $`+
		fmt.Sprint(len(args)+2)+`) AND `+where+` ORDER BY d.id DESC LIMIT `+fmt.Sprint(limit), append(append([]any{branchID}, args...), kind)...)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TransferDoc, error) {
		d := TransferDoc{Lines: []StockDocLine{}}
		var seq, rseq, tseq int
		var total int64
		err := r.Scan(&d.ID, &d.Kind, &seq, &d.Status, &d.FromID, &d.FromName, &d.ToID, &d.ToName, &d.Note, &total, &d.LossBy, &d.RejectNote,
			&d.By, &d.CreatedAt, &d.ReceivedAt, &d.ReceivedBy, &d.RequestID, &rseq, &tseq)
		d.No = docNo(d.Kind, seq)
		d.Mine = d.FromID == branchID
		if d.Kind == "request" {
			// a request's own store asks, the other sends
			d.FromID, d.FromName, d.ToID, d.ToName = d.ToID, d.ToName, d.FromID, d.FromName
			d.Mine = d.ToID == branchID
			if tseq > 0 {
				d.TransferNo = docNo("transfer", tseq)
			}
		} else {
			if costs {
				d.Total = &total
			}
			if rseq > 0 {
				d.RequestNo = docNo("request", rseq)
			}
			if d.Status == "sent" {
				d.Days = int(now.Sub(d.CreatedAt).Hours() / 24)
			}
		}
		return d, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, d := range out {
		idx[d.ID], ids[i] = i, d.ID
	}
	err = rowsEach(ctx, q, `SELECT l.doc_id, l.id, l.stock_item_id, s.name, s.unit, l.unit_id, l.unit_name, l.unit_qty, l.qty, l.amount, l.got,
		l.got_amount, COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), '')
		FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id WHERE l.doc_id = ANY($1) ORDER BY l.sort, l.id`, []any{ids},
		func(r pgx.Rows) error {
			var did, amt int64
			var gotAmt *int64
			var l StockDocLine
			var id int64
			if err := r.Scan(&did, &id, &l.StockItemID, &l.Name, &l.Unit, &l.UnitID, &l.UnitName, &l.UnitQty, &l.Qty, &amt, &l.Got, &gotAmt,
				&l.ExpiresOn); err != nil {
				return err
			}
			l.ID = id
			d := &out[idx[did]]
			if costs && d.Kind == "transfer" {
				l.Amount = &amt
				l.GotAmount = gotAmt
				if gotAmt != nil {
					g := zeroIfNil(d.GotTotal) + *gotAmt
					loss := zeroIfNil(d.LossTotal) + amt - *gotAmt
					d.GotTotal, d.LossTotal = &g, &loss
				}
			}
			d.Lines = append(d.Lines, l)
			return nil
		})
	return out, err
}

func zeroIfNil(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// ---- told ----

// transitAlertsAt tells both stores of the transfers on the way longer than
// 3 days, once a day each (§12).
func (a *App) transitAlertsAt(ctx context.Context, now time.Time) (int, error) {
	type late struct {
		id, from, to int64
		seq          int
		fromName     string
		toName       string
	}
	var ls []late
	if err := rowsEach(ctx, a.DB, `SELECT d.id, d.branch_id, d.other_branch, d.seq, fb.name, tb.name FROM stock_docs d
		JOIN branches fb ON fb.id = d.branch_id JOIN branches tb ON tb.id = d.other_branch
		WHERE d.kind='transfer' AND d.status='sent' AND d.created_at < $1 ORDER BY d.id`,
		[]any{now.Add(-transitDays * 24 * time.Hour)}, func(r pgx.Rows) error {
			var l late
			err := r.Scan(&l.id, &l.from, &l.to, &l.seq, &l.fromName, &l.toName)
			ls = append(ls, l)
			return err
		}); err != nil {
		return 0, err
	}
	n := 0
	for _, l := range ls {
		today, err := storeToday(ctx, a.DB, l.from, now)
		if err != nil {
			return n, err
		}
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO stock_alerts (branch_id, kind, ref, day) VALUES ($1, 'transit', $2, $3) ON CONFLICT DO NOTHING`,
				l.from, fmt.Sprint(l.id), today.Format(time.DateOnly))
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			n++
			for _, b := range []int64{l.from, l.to} {
				who, err := stockPeople(ctx, tx, b, PermInventoryManage)
				if err != nil {
					return err
				}
				if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.transit", BodyKey: "sys.push.kc.transit_body",
					Args: []string{"no", docNo("transfer", l.seq), "from", l.fromName, "to", l.toName},
					Tag:  fmt.Sprintf("stock-transit-%d", l.id), URL: "/merchant/stock/transfer"}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// TransitAlertsAt is transitAlertsAt (for the tests).
func (a *App) TransitAlertsAt(ctx context.Context, now time.Time) (int, error) {
	return a.transitAlertsAt(ctx, now)
}

// ---- checked ----

// checkTransfers checks the store's transfers (KC10): a transfer's total is
// its lines'; each line went out in exactly one transfer_out of its
// quantity and amount; one on the way has nothing taken in or back; one
// taken in has 0 ≤ what came ≤ what was sent, at the amount sent × what
// came ÷ what was sent, in one transfer_in at the other store (none when
// nothing came), so the amount sent = the amount in + the amount lost; one
// called back has every line back at what it went out at, and nothing in.
func checkTransfers(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	type row struct {
		seq                 int
		status              string
		doc, to, total, sum int64
	}
	var docs []row
	if err := rowsEach(ctx, q, `SELECT d.id, d.seq, d.status, d.other_branch, d.total,
		COALESCE((SELECT sum(l.amount) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0)
		FROM stock_docs d WHERE d.branch_id=$1 AND d.kind='transfer' ORDER BY d.id`, []any{branchID}, func(r pgx.Rows) error {
		var x row
		err := r.Scan(&x.doc, &x.seq, &x.status, &x.to, &x.total, &x.sum)
		docs = append(docs, x)
		return err
	}); err != nil {
		return nil, err
	}
	for _, d := range docs {
		no := docNo("transfer", d.seq)
		if d.total != d.sum {
			fail("KC10 %s: the total %d, its lines %d", no, d.total, d.sum)
		}
		if err := rowsEach(ctx, q, `SELECT l.id, l.stock_item_id, l.qty, l.amount, l.got, l.got_amount,
			(SELECT count(*) FROM stock_moves m WHERE m.idem = 'transfer-out:' || l.id AND m.branch_id=$2 AND m.kind='transfer_out'
				AND m.stock_item_id = l.stock_item_id AND m.qty = -l.qty AND m.amount = -l.amount),
			(SELECT count(*) FROM stock_moves m WHERE m.idem = 'transfer-back:' || l.id AND m.branch_id=$2 AND m.kind='transfer_out'
				AND m.stock_item_id = l.stock_item_id AND m.qty = l.qty AND m.amount = l.amount),
			(SELECT count(*) FROM stock_moves m WHERE m.idem = 'transfer-in:' || l.id AND m.branch_id=$3 AND m.kind='transfer_in'
				AND m.stock_item_id = l.stock_item_id AND m.qty = l.got AND m.amount = l.got_amount),
			(SELECT count(*) FROM stock_moves m WHERE m.idem IN ('transfer-back:' || l.id, 'transfer-in:' || l.id))
			FROM stock_doc_lines l WHERE l.doc_id=$1 ORDER BY l.id`, []any{d.doc, branchID, d.to}, func(r pgx.Rows) error {
			var id, item, qty, amt int64
			var got, gotAmt *int64
			var outs, backs, ins, any int
			if err := r.Scan(&id, &item, &qty, &amt, &got, &gotAmt, &outs, &backs, &ins, &any); err != nil {
				return err
			}
			if outs != 1 {
				fail("KC10 %s line %d: went out %d times at its quantity and amount", no, id, outs)
			}
			switch d.status {
			case "sent":
				if any != 0 || got != nil {
					fail("KC10 %s line %d: on the way, but taken in or back", no, id)
				}
			case "done":
				switch {
				case got == nil || gotAmt == nil || *got < 0 || *got > qty:
					fail("KC10 %s line %d: what came %v of %d", no, id, got, qty)
				case *gotAmt != stock.MulDiv(amt, *got, qty):
					fail("KC10 %s line %d: came in at %d, the amount sent × what came ÷ what was sent is %d", no, id, *gotAmt,
						stock.MulDiv(amt, *got, qty))
				case *got > 0 && (ins != 1 || any != 1), *got == 0 && any != 0:
					fail("KC10 %s line %d: taken in %d times (%d moves)", no, id, ins, any)
				}
			case "voided":
				if backs != 1 || any != 1 {
					fail("KC10 %s line %d: called back %d times (%d moves)", no, id, backs, any)
				}
			default:
				fail("KC10 %s: status %s", no, d.status)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return bad, nil
}

// ---- 全部门店 (§17) ----

// StockStoreRow is a store of the merchant in 全部门店: what is low, out,
// near its expiry or past it; and to who may see costs, what its stock is
// worth, what it bought, lost (with what was lost on the way that it
// bears) and sold in the period, and its cost rate (KC13).
type StockStoreRow struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Here      bool           `json:"here"`
	Enabled   bool           `json:"enabled"`
	Counts    map[string]int `json:"counts"`
	Amount    *int64         `json:"amount"`
	Purchases *int64         `json:"purchases"`
	Waste     *int64         `json:"waste"`
	Sales     *int64         `json:"sales"`
	Cost      *int64         `json:"cost"`
	CostBP    *int           `json:"cost_bp"`
	// transfers on the way to it and from it
	TransitIn  int `json:"transit_in"`
	TransitOut int `json:"transit_out"`
}

// StockStores is 全部门店 of the period (a preset: this_month by default),
// each store in its own days; the stores the person may look at.
type StockStores struct {
	Preset string          `json:"preset"`
	From   string          `json:"from"`
	To     string          `json:"to"`
	Stores []StockStoreRow `json:"stores"`
}

func (a *App) StockStores(ctx context.Context, u *User, branchID int64, preset string, now time.Time) (*StockStores, error) {
	if preset == "" {
		preset = "this_month"
	}
	out := &StockStores{Preset: preset, Stores: []StockStoreRow{}}
	others, err := otherStores(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	here, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	all := append([]StockStore{{ID: branchID, Name: here.Name, Enabled: set.Enabled}}, others...)
	for _, s := range all {
		if u != nil && s.ID != branchID && !u.Can(s.ID, PermInventoryDaily) {
			continue
		}
		from, to, err := a.StockReportDays(ctx, s.ID, "", "", preset, now)
		if err != nil {
			return nil, err
		}
		if s.ID == branchID {
			out.From, out.To = from, to
		}
		row := StockStoreRow{ID: s.ID, Name: s.Name, Here: s.ID == branchID, Enabled: s.Enabled, Counts: map[string]int{}}
		if s.Enabled {
			ov, err := a.StockOverview(ctx, u, s.ID)
			if err != nil {
				return nil, err
			}
			row.Counts, row.Amount = ov.Counts, ov.Amount
			if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE other_branch=$1), count(*) FILTER (WHERE branch_id=$1)
				FROM stock_docs WHERE kind='transfer' AND status='sent' AND $1 IN (branch_id, other_branch)`, s.ID).
				Scan(&row.TransitIn, &row.TransitOut); err != nil {
				return nil, err
			}
			if canCost(u, s.ID) {
				w, err := a.WasteRange(ctx, u, s.ID, from, to)
				if err != nil {
					return nil, err
				}
				m, err := a.StockMarginReport(ctx, u, s.ID, from, to, 0)
				if err != nil {
					return nil, err
				}
				cost := m.SoldCost + m.Extras
				row.Purchases, row.Waste, row.Sales, row.Cost, row.CostBP = w.Purchases, w.Total, &m.Sales, &cost, m.RateBP
			}
		}
		out.Stores = append(out.Stores, row)
	}
	return out, nil
}
