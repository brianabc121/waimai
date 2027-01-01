package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Transfers between the stores of one merchant (调拨 DB-,
// docs/INVENTORY_DESIGN.md §12, Q18, KC10). There are no requests (要货单 was
// taken away, §12): a store short of something tells the other store, which
// writes the transfer. A transfer is the sending store's: sent, every line
// is held there (待扣减, stock_levels.held) and on the way; the sending
// store's book does not move until the other store takes it in (brian
// 2026-12-13), but what is held is not there to sell, make with, count or
// fill up (可用 = 账面 − 待扣减). Taken in, every line leaves the sending
// store's book at its average cost of that moment (transfer_out, KC4) and
// the hold is let go; the other store takes it in as it came (transfer_in at
// the amount sent × what came ÷ what was sent, setting its last price like
// a purchase); the rest was lost on the way (途中损耗), borne by the sender
// unless the receiver says it is theirs: the amount sent = the amount in +
// the amount lost (KC10). Before it is taken in, the sender may call it
// back: the hold is let go, nothing moved. A taken-in transfer is not
// undone: a transfer the other way puts it right.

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

// TransferInput is a transfer sent to another store of the merchant.
type TransferInput struct {
	ToBranch int64               `json:"to_branch"`
	Lines    []TransferLineInput `json:"lines"`
	Note     string              `json:"note"`
	// the template it was made from (§13)
	TemplateID *int64 `json:"template_id"`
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
	// photos of what came (uploaded to …/stock/photos by the same person):
	// one at least when anything came short (G1, 2026-12-13)
	PhotoIDs []int64 `json:"photo_ids"`
}

// TransferLossAnswer is the sending store's word on what came short and is
// for it to bear: it agrees, or it does not and says why (the head office
// then says who bears it).
type TransferLossAnswer struct {
	Agree bool   `json:"agree"`
	Note  string `json:"note"`
}

// StockStore is another store of the merchant: whether stock is on there,
// and its money (goods go only between stores of the same money, E1).
type StockStore struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Currency string `json:"currency"`
}

// TransferDoc is a transfer as one of its two stores sees it. Amounts show
// to who may see costs.
type TransferDoc struct {
	ID       int64          `json:"id"`
	No       string         `json:"no"`
	Status   string         `json:"status"`
	FromID   int64          `json:"from_id"`
	FromName string         `json:"from_name"`
	ToID     int64          `json:"to_id"`
	ToName   string         `json:"to_name"`
	Mine     bool           `json:"mine"` // this store's own (it sends)
	Lines    []StockDocLine `json:"lines"`
	// sent, taken in, lost on the way. On the way (and called back) the
	// lines and the total are what it would leave the sending store at now,
	// its average cost: Estimated
	Total      *int64     `json:"total"`
	Estimated  bool       `json:"estimated,omitempty"`
	GotTotal   *int64     `json:"got_total,omitempty"`
	LossTotal  *int64     `json:"loss_total,omitempty"`
	LossBy     string     `json:"loss_by,omitempty"`
	Note       string     `json:"note"`
	By         string     `json:"by"`
	CreatedAt  time.Time  `json:"created_at"`
	ReceivedAt *time.Time `json:"received_at,omitempty"`
	ReceivedBy string     `json:"received_by,omitempty"`
	// whole days on the way so far
	Days int `json:"days"`
	// photos of what came (the receiving store's)
	Photos []int64 `json:"photos,omitempty"`
	// what came short, the sending store to bear it (G1): asked (waits for
	// it), agreed, disputed (waits for the head office), decided; why it did
	// not agree, who answered and who decided
	LossState      string     `json:"loss_state,omitempty"`
	LossNote       string     `json:"loss_note,omitempty"`
	LossAnsweredBy string     `json:"loss_answered_by,omitempty"`
	LossAnsweredAt *time.Time `json:"loss_answered_at,omitempty"`
	LossDecidedBy  string     `json:"loss_decided_by,omitempty"`
	LossDecidedAt  *time.Time `json:"loss_decided_at,omitempty"`
}

// TransferList is a store's transfers, both ways, and the other stores of
// the merchant.
type TransferList struct {
	Stores  []StockStore  `json:"stores"`
	Docs    []TransferDoc `json:"docs"`
	CanCost bool          `json:"can_cost"`
	// the person says who bears what came short when the sending store does
	// not agree (the head office's boss, or an administrator of the stores)
	CanDecide bool `json:"can_decide"`
}

var (
	errTransferClosed = Err(http.StatusConflict, "TRANSFER_CLOSED", "this transfer was taken in or called back already")
	errStoreNoStock   = Err(http.StatusConflict, "STORE_NO_STOCK", "that store has not turned inventory on")
	// 2026-12-13 (E1): the amounts would move as they are, ₱600 becoming S$600
	errTransferPhoto    = Err(http.StatusUnprocessableEntity, "TRANSFER_PHOTO", "something came short: take a photo of what came")
	errTransferLossDone = Err(http.StatusConflict, "TRANSFER_LOSS_CLOSED", "this was answered already")
	errTransferCurrency = Err(http.StatusConflict, "TRANSFER_CURRENCY", "that store keeps another money: goods go only between stores of the same money")
)

// errTransferOver: more than this store has to use (its book less what
// transfers on the way hold) cannot go (E2, 2026-12-13): what is not on the
// book would go at the last price, or at nothing, and the cost would stay
// with this store.
func errTransferOver(name, unit string, have, want int64) error {
	return ErrD(http.StatusConflict, "TRANSFER_OVER", "more than this store has to use", map[string]any{
		"name": name, "have": qtyWords(have, unit), "want": qtyWords(want, unit)})
}

// qtyWords writes thousandths of a unit as people read them: "3000 g", "1.5 kg".
func qtyWords(v int64, unit string) string {
	if v < 0 {
		return "-" + milliText(-v) + " " + unit
	}
	return milliText(v) + " " + unit
}

// otherStores are the merchant's other stores, with whether stock is on.
func otherStores(ctx context.Context, q Querier, branchID int64) ([]StockStore, error) {
	out := []StockStore{}
	err := rowsEach(ctx, q, `SELECT b.id, b.name, COALESCE(i.enabled, false), b.currency FROM branches b
		LEFT JOIN inventory_settings i ON i.branch_id = b.id
		WHERE b.merchant_id = (SELECT merchant_id FROM branches WHERE id=$1) AND b.id <> $1 AND b.deleted_at IS NULL
		ORDER BY b.id`, []any{branchID}, func(r pgx.Rows) error {
		var s StockStore
		err := r.Scan(&s.ID, &s.Name, &s.Enabled, &s.Currency)
		out = append(out, s)
		return err
	})
	return out, err
}

// sameMerchantStore checks the other store is the merchant's, with stock
// on, keeping the same money as this one (E1).
func sameMerchantStore(ctx context.Context, q Querier, branchID, other int64) error {
	if other == branchID {
		return ErrValidation("choose another store")
	}
	stores, err := otherStores(ctx, q, branchID)
	if err != nil {
		return err
	}
	var cur string
	if err := q.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, branchID).Scan(&cur); err != nil {
		return err
	}
	for _, s := range stores {
		if s.ID == other {
			if s.Currency != cur {
				return errTransferCurrency
			}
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

// stockDocSent answers a key a stock document of the store was written
// under: the document, when what is sent now is what was sent then (the
// answer was lost); STOCK_DOC_SENT when it is not. A form kept its key with
// its draft for 7 days and through every try, so a receipt that had gone in
// with its answer lost, written over with the next delivery and sent, was
// answered with the old receipt, "已入库", and the new goods were in no book
// (review 21f1e0c F05a+F05b-3). 0: no document under the key yet. A document
// from before this was kept has no hash, and is answered as it was.
//
// The error says whether the goods are the same (same_goods): a form opened
// again from its draft has no photos, no payment and no template, and was
// told that "what is on the page is not what was sent" of the same lines
// (review d70f746 F05a+F05b-11). And whether all the books go by is
// (same_books, sentGoods.books): the same goods at another price, given
// for nothing or refused at the door are in at what was sent then, and
// "nothing more to send" lost the change (review bea0966 B01…B08-1).
func stockDocSent(ctx context.Context, tx pgx.Tx, key *string, hash []byte, now sentGoods) (int64, error) {
	if key == nil {
		return 0, nil
	}
	var id int64
	var kind, status string
	var seq int
	var was, books []byte
	var at time.Time
	err := tx.QueryRow(ctx, `SELECT id, kind, seq, status, idem_hash, idem_books, created_at FROM stock_docs WHERE idem=$1`, *key).
		Scan(&id, &kind, &seq, &status, &was, &books, &at)
	if isNoRows(err) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	if status == "voided" {
		d := map[string]any{"doc_id": id, "no": docNo(kind, seq), "at": at, "voided": true, "same_goods": false, "same_books": false}
		// a receipt corrected (更正): the one standing for it now
		var now int
		if err := tx.QueryRow(ctx, `WITH RECURSIVE c AS (SELECT id, seq, status FROM stock_docs WHERE corrects = $1
			UNION ALL SELECT d.id, d.seq, d.status FROM stock_docs d JOIN c ON d.corrects = c.id) SELECT seq FROM c WHERE status <> 'voided' LIMIT 1`, id).
			Scan(&now); err == nil {
			d["now_no"] = docNo(kind, now)
		} else if !isNoRows(err) {
			return 0, err
		}
		return 0, ErrD(http.StatusConflict, "STOCK_DOC_SENT", "this was sent before and has been voided since: it is not in the books as it was sent", d)
	}
	if was != nil && !bytes.Equal(was, hash) {
		// (a document of before idem_books was kept: not known, and not said)
		sameBooks := books == nil || bytes.Equal(books, now.books)
		same := books != nil && sameBooks // (a product wasted has no lines to compare)
		if !same {
			if same, err = now.of(ctx, tx, id); err != nil {
				return 0, err
			}
		}
		return 0, ErrD(http.StatusConflict, "STOCK_DOC_SENT", "this was sent before, with other lines: it is in the books as it was sent then",
			map[string]any{"doc_id": id, "no": docNo(kind, seq), "at": at, "same_goods": same, "same_books": sameBooks})
	}
	return id, nil
}

// sentGoods is what a stock document sent is of: whose goods (the supplier
// by id or by name, the store they go to), and its lines, each a stock item,
// the unit (0 the base unit) and how many of it. No lines: not known.
type sentGoods struct {
	supplier, to int64
	supplierName string
	lines        [][3]int64
	// books is the hash of all the books go by (sentBooks)
	books []byte
}

// sentBooks hashes what a stock document sent does to the books: head,
// without its photos, note, payment and template, and its lines in any
// order, without theirs.
func sentBooks[L any](head any, lines []L) []byte {
	ls := make([]string, len(lines))
	for i, l := range lines {
		b, _ := json.Marshal(l) //nolint:errchkjson // plain numbers and words
		ls[i] = string(b)
	}
	slices.Sort(ls)
	return hashJSON([]any{head, ls})
}

func (g *sentGoods) add(item int64, unit *int64, qty int64) {
	g.lines = append(g.lines, [3]int64{item, ptrOr(unit), qty})
}

// of: is the document of these goods.
func (g *sentGoods) of(ctx context.Context, q Querier, docID int64) (bool, error) {
	if len(g.lines) == 0 {
		return false, nil
	}
	var party bool
	if err := q.QueryRow(ctx, `SELECT ($2::bigint = 0 OR supplier_id IS NOT DISTINCT FROM $2) AND ($3::bigint = 0 OR other_branch IS NOT DISTINCT FROM $3)
		AND ($4 = '' OR lower(supplier_name) = lower($4)) FROM stock_docs WHERE id = $1`, docID, g.supplier, g.to, strings.TrimSpace(g.supplierName)).
		Scan(&party); err != nil || !party {
		return false, err
	}
	var had [][3]int64
	if err := rowsEach(ctx, q, `SELECT stock_item_id, COALESCE(unit_id, 0), unit_qty FROM stock_doc_lines WHERE doc_id = $1`, []any{docID},
		func(r pgx.Rows) error {
			var l [3]int64
			if err := r.Scan(&l[0], &l[1], &l[2]); err != nil {
				return err
			}
			had = append(had, l)
			return nil
		}); err != nil {
		return false, err
	}
	byLine := func(a, b [3]int64) int { return slices.Compare(a[:], b[:]) }
	now := slices.Clone(g.lines)
	slices.SortFunc(now, byLine)
	slices.SortFunc(had, byLine)
	return slices.Equal(now, had), nil
}

// SendTransfer sends goods to another store of the merchant: every line
// held at this store (待扣减), its book as it was, on the way until taken
// in. The same idempotency key gives back the same transfer.
func (a *App) SendTransfer(ctx context.Context, u *User, branchID int64, in TransferInput, idemKey string, actor Actor) (*TransferDoc, error) {
	sent, goods := hashJSON(in), sentGoods{to: in.ToBranch, books: sentBooks(in.ToBranch, in.Lines)}
	for _, l := range in.Lines {
		goods.add(l.StockItemID, l.UnitID, l.UnitQty)
	}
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
		var err error
		if docID, err = stockDocSent(ctx, tx, key, sent, goods); err != nil || docID != 0 {
			return err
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
		ids := make([]int64, len(lines))
		for i, l := range lines {
			ids[i] = l.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		for _, l := range lines {
			if lv := levels[l.item]; l.qty > lv.Avail() {
				var name, unit string
				if err := tx.QueryRow(ctx, `SELECT name, unit FROM stock_items WHERE id=$1`, l.item).Scan(&name, &unit); err != nil {
					return err
				}
				return errTransferOver(name, unit, lv.Avail(), l.qty)
			}
		}
		for i := range lines {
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
			posted_by, other_branch, idem_hash, idem_books) VALUES ($1, 'transfer', $2, 'sent', $3, 0, $4, $5, now(), $6, $7, $8, $9) RETURNING id`,
			branchID, seq, note, key, nullID(actor.ID), user, in.ToBranch, sent, goods.books).Scan(&docID); err != nil {
			return err
		}
		if err := useTemplate(ctx, tx, branchID, docID, "transfer", in.TemplateID, actor); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, sort,
				expires_on) VALUES ($1,$2,$3,$4,$5,$6,0,$7,$8)`, docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, i, l.expires); err != nil {
				return err
			}
			if err := holdStock(ctx, tx, branchID, l.item, l.qty); err != nil {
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

// ReceiveTransfer takes a transfer in at the receiving store. Each line
// leaves the sending store's book now, all that was sent, at its average
// cost of the moment (KC4), and its hold there is let go; it comes into this
// store as it came, at the amount sent × what came ÷ what was sent (KC10),
// setting the last price; a book below zero is made good with a cost
// adjustment (KC5). What did not come is lost on the way, borne as said.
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
		if err := rowsEach(ctx, tx, `SELECT id, stock_item_id, qty, to_char(expires_on, 'YYYY-MM-DD') FROM stock_doc_lines
			WHERE doc_id=$1 ORDER BY sort, id`, []any{docID}, func(r pgx.Rows) error {
			var l line
			err := r.Scan(&l.id, &l.item, &l.qty, &l.expires)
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
		// both stores' books, the lower store first (a fixed lock order)
		var levels, sender map[int64]levelInfo
		for _, b := range []int64{min(branchID, from), max(branchID, from)} {
			got, err := lockLevels(ctx, tx, b, ids)
			if err != nil {
				return err
			}
			if b == branchID {
				levels = got
			} else {
				sender = got
			}
		}
		short := false
		for _, l := range ls {
			short = short || l.got < l.qty
		}
		if short && len(in.PhotoIDs) == 0 {
			return errTransferPhoto
		}
		if err := attachStockPhotos(ctx, tx, u, branchID, docID, in.PhotoIDs); err != nil {
			return err
		}
		// short and the sender's to bear: it says whether it agrees (G1)
		var lossState *string
		if short && in.LossBy == "from" {
			asked := "asked"
			lossState = &asked
		}
		user, no := moveUser(actor), docNo("transfer", seq)
		doc := docID
		var total int64
		for i := range ls {
			l := &ls[i]
			sv := sender[l.item]
			sv.Level, l.amt = stock.Out(sv.Level, l.qty)
			sender[l.item] = sv
			total += l.amt
			if err := postMove(ctx, tx, stockMove{branch: from, item: l.item, kind: "transfer_out", qty: -l.qty, amount: -l.amt,
				docID: &doc, userID: user, note: no, idem: fmt.Sprintf("transfer-out:%d", l.id)}); err != nil {
				return err
			}
			if err := holdStock(ctx, tx, from, l.item, -l.qty); err != nil {
				return err
			}
		}
		for _, l := range ls {
			gotAmt := stock.MulDiv(l.amt, l.got, l.qty)
			if _, err := tx.Exec(ctx, `UPDATE stock_doc_lines SET amount=$2, got=$3, got_amount=$4 WHERE id=$1`, l.id, l.amt, l.got, gotAmt); err != nil {
				return err
			}
			if l.got == 0 {
				continue
			}
			lv := levels[l.item]
			var adj int64
			// worth nothing where it came from (given for nothing there, or
			// never bought): in at 0 like goods given (KC16), the last price
			// left as it was (E2, 2026-12-13)
			free := gotAmt == 0
			lv.Level, adj = stock.In(lv.Level, l.got, gotAmt, !free)
			levels[l.item] = lv
			idem := fmt.Sprintf("transfer-in:%d", l.id)
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "transfer_in", qty: l.got, amount: gotAmt,
				docID: &doc, userID: user, note: no, idem: idem, expires: l.expires, gift: free}); err != nil {
				return err
			}
			if adj != 0 {
				if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "cost_adjust", amount: adj,
					docID: &doc, userID: user, note: no, idem: idem + ":adj"}); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='done', total=$4, received_at=now(), received_by=$2, loss_by=$3, loss_state=$5
			WHERE id=$1`, docID, nullID(actor.ID), in.LossBy, total, lossState); err != nil {
			return err
		}
		if lossState != nil {
			to, err := readBranch(ctx, tx, branchID)
			if err != nil {
				return err
			}
			who, err := stockPeople(ctx, tx, from, PermInventoryManage)
			if err != nil {
				return err
			}
			if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.transfer_short", BodyKey: "sys.push.kc.transfer_short_body",
				Args: []string{"store", to.Name, "no", no}, Tag: fmt.Sprintf("stock-transfer-%d", docID), URL: "/merchant/stock/transfer"}); err != nil {
				return err
			}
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

// CallBackTransfer calls a transfer back before it is taken in: its holds
// at this store are let go; nothing moved, the book is as it was. The
// transfer is marked called back.
func (a *App) CallBackTransfer(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*TransferDoc, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id=$1 AND kind='transfer' AND branch_id=$2 FOR UPDATE`,
			docID, branchID).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "sent" {
			return errTransferClosed
		}
		type line struct{ item, qty int64 }
		var ls []line
		if err := rowsEach(ctx, tx, `SELECT stock_item_id, qty FROM stock_doc_lines WHERE doc_id=$1 ORDER BY stock_item_id`, []any{docID},
			func(r pgx.Rows) error {
				var l line
				err := r.Scan(&l.item, &l.qty)
				ls = append(ls, l)
				return err
			}); err != nil {
			return err
		}
		for _, l := range ls {
			if err := holdStock(ctx, tx, branchID, l.item, -l.qty); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now(), voided_by=$2 WHERE id=$1`,
			docID, nullID(actor.ID)); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// AnswerTransferLoss is the sending store's word on what came short of a
// transfer it is to bear (G1): it agrees, or it does not and says why, and
// the head office says who bears it. Nothing of the amounts changes.
func (a *App) AnswerTransferLoss(ctx context.Context, u *User, branchID, docID int64, in TransferLossAnswer, actor Actor) (*TransferDoc, error) {
	in.Note = strings.TrimSpace(in.Note)
	if !in.Agree && in.Note == "" {
		return nil, ErrValidation("say why it is not agreed")
	}
	if utf8.RuneCountInString(in.Note) > 200 {
		return nil, ErrValidation("at most 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var state *string
		var seq int
		var to int64
		err := tx.QueryRow(ctx, `SELECT loss_state, seq, other_branch FROM stock_docs WHERE id=$1 AND kind='transfer' AND branch_id=$2 FOR UPDATE`,
			docID, branchID).Scan(&state, &seq, &to)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if state == nil || *state != "asked" {
			return errTransferLossDone
		}
		next := "agreed"
		if !in.Agree {
			next = "disputed"
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET loss_state=$2, loss_note=$3, loss_answered_by=$4, loss_answered_at=now() WHERE id=$1`,
			docID, next, in.Note, nullID(actor.ID)); err != nil {
			return err
		}
		if !in.Agree {
			from, err := readBranch(ctx, tx, branchID)
			if err != nil {
				return err
			}
			who, err := stockPeople(ctx, tx, to, PermInventoryManage)
			if err != nil {
				return err
			}
			if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.transfer_disputed", BodyKey: "sys.push.kc.transfer_disputed_body",
				Args: []string{"store", from.Name, "no", docNo("transfer", seq)}, Tag: fmt.Sprintf("stock-transfer-%d", docID),
				URL: "/merchant/stock/transfer"}); err != nil {
				return err
			}
		}
		if err := branchChanged(ctx, tx, to); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// mayDecideLoss: the head office's boss, or an administrator who runs the
// stores (hq.stores), says who bears what the sending store did not agree to.
func mayDecideLoss(u *User, merchantID int64) bool {
	if u == nil {
		return false
	}
	r := u.HQRoleOf(merchantID)
	return r != nil && (r.Role == HQBoss || slices.Contains(r.Perms, PermHQStores))
}

// DecideTransferLoss is the head office saying who bears what came short of
// a transfer the sending store did not agree to: from (the sending store) or
// to (the receiving one). It moves in the waste reports; no move is posted
// and no amount changes (KC10).
func (a *App) DecideTransferLoss(ctx context.Context, u *User, branchID, docID int64, by string, actor Actor) (*TransferDoc, error) {
	if by != "from" && by != "to" {
		return nil, ErrValidation("who bears it: from or to")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !mayDecideLoss(u, mid) {
		return nil, Err(http.StatusForbidden, "FORBIDDEN", "the head office says who bears it")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var state *string
		var from, to int64
		err := tx.QueryRow(ctx, `SELECT loss_state, branch_id, other_branch FROM stock_docs WHERE id=$1 AND kind='transfer'
			AND $2 IN (branch_id, other_branch) FOR UPDATE`, docID, branchID).Scan(&state, &from, &to)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if state == nil || *state != "disputed" {
			return errTransferLossDone
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET loss_by=$2, loss_state='decided', loss_decided_by=$3, loss_decided_at=now() WHERE id=$1`,
			docID, by, nullID(actor.ID)); err != nil {
			return err
		}
		if err := branchChanged(ctx, tx, from); err != nil {
			return err
		}
		return branchChanged(ctx, tx, to)
	})
	if err != nil {
		return nil, err
	}
	return a.TransferOne(ctx, u, branchID, docID)
}

// holdStock holds so much more (less, below zero) of a stock item at the
// store for the transfers it sent that are on the way (待扣减). The book
// (qty, amount) is not touched: only a move changes that (KC2).
func holdStock(ctx context.Context, tx pgx.Tx, branchID, item, qty int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, branchID, item); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE stock_levels SET held = held + $3, updated_at = now() WHERE branch_id=$1 AND stock_item_id=$2`,
		branchID, item, qty)
	return err
}

// StockTransfers is the store's transfers, both ways.
func (a *App) StockTransfers(ctx context.Context, u *User, branchID int64) (*TransferList, error) {
	out := &TransferList{CanCost: canCost(u, branchID)}
	var err error
	if out.Stores, err = otherStores(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.CanDecide = mayDecideLoss(u, mid)
	out.Docs, err = transferDocs(ctx, a.DB, u, branchID, "true", 100)
	return out, err
}

// TransfersToTake are the transfers on the way to the store (the
// workbench takes them in, §15).
func (a *App) TransfersToTake(ctx context.Context, u *User, branchID int64) ([]TransferDoc, error) {
	return transferDocs(ctx, a.DB, u, branchID, "d.other_branch = $1 AND d.status = 'sent'", 50)
}

func (a *App) TransferOne(ctx context.Context, u *User, branchID, docID int64) (*TransferDoc, error) {
	ds, err := transferDocs(ctx, a.DB, u, branchID, "d.id=$2", 1, docID)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, ErrNotFound
	}
	return &ds[0], nil
}

func transferDocs(ctx context.Context, q Querier, u *User, branchID int64, where string, limit int, args ...any) ([]TransferDoc, error) {
	costs := canCost(u, branchID)
	rows, err := q.Query(ctx, `SELECT d.id, d.seq, d.status, d.branch_id, fb.name, d.other_branch, tb.name, d.note, d.total,
		COALESCE(d.loss_by, ''), `+fmt.Sprintf(personName, "u")+`, d.created_at, d.received_at, `+fmt.Sprintf(personName, "ru")+`,
		COALESCE(d.loss_state, ''), d.loss_note, `+fmt.Sprintf(personName, "au")+`, d.loss_answered_at, `+fmt.Sprintf(personName, "du")+`,
		d.loss_decided_at
		FROM stock_docs d JOIN branches fb ON fb.id = d.branch_id JOIN branches tb ON tb.id = d.other_branch
		LEFT JOIN users u ON u.id = d.created_by LEFT JOIN users ru ON ru.id = d.received_by
		LEFT JOIN users au ON au.id = d.loss_answered_by LEFT JOIN users du ON du.id = d.loss_decided_by
		WHERE $1 IN (d.branch_id, d.other_branch) AND d.kind = 'transfer' AND `+where+` ORDER BY d.id DESC LIMIT `+fmt.Sprint(limit),
		append([]any{branchID}, args...)...)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TransferDoc, error) {
		d := TransferDoc{Lines: []StockDocLine{}}
		var seq int
		var total int64
		err := r.Scan(&d.ID, &seq, &d.Status, &d.FromID, &d.FromName, &d.ToID, &d.ToName, &d.Note, &total, &d.LossBy,
			&d.By, &d.CreatedAt, &d.ReceivedAt, &d.ReceivedBy, &d.LossState, &d.LossNote, &d.LossAnsweredBy, &d.LossAnsweredAt,
			&d.LossDecidedBy, &d.LossDecidedAt)
		d.No = docNo("transfer", seq)
		d.Mine = d.FromID == branchID
		if costs && d.Status == "done" {
			d.Total = &total
		}
		if d.Status == "sent" {
			d.Days = int(now.Sub(d.CreatedAt).Hours() / 24)
			d.Estimated = costs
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
			if costs && d.Status == "done" {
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
	if err != nil {
		return out, err
	}
	if err := rowsEach(ctx, q, `SELECT doc_id, id FROM stock_photos WHERE doc_id = ANY($1) AND doc_line_id IS NULL ORDER BY id`, []any{ids},
		func(r pgx.Rows) error {
			var did, id int64
			if err := r.Scan(&did, &id); err != nil {
				return err
			}
			d := &out[idx[did]]
			d.Photos = append(d.Photos, id)
			return nil
		}); err != nil {
		return out, err
	}
	if !costs {
		return out, nil
	}
	return out, estimateTransfers(ctx, q, out)
}

// estimateTransfers puts on the lines of the transfers on the way what
// each would leave the sending store's book at now (its average cost, as
// taking it in would, KC4), and their total: only an estimate, the book is
// taken from when it is taken in.
func estimateTransfers(ctx context.Context, q Querier, docs []TransferDoc) error {
	type key struct{ branch, item int64 }
	books := map[key]stock.Level{}
	var branches, items []int64
	for _, d := range docs {
		if d.Status != "sent" {
			continue
		}
		for _, l := range d.Lines {
			branches, items = append(branches, d.FromID), append(items, l.StockItemID)
		}
	}
	if len(items) == 0 {
		return nil
	}
	if err := rowsEach(ctx, q, `SELECT l.branch_id, l.stock_item_id, l.qty, l.amount, l.last_amt, l.last_qty FROM stock_levels l
		JOIN unnest($1::bigint[], $2::bigint[]) AS x(b, i) ON l.branch_id = x.b AND l.stock_item_id = x.i`, []any{branches, items},
		func(r pgx.Rows) error {
			var k key
			var lv stock.Level
			err := r.Scan(&k.branch, &k.item, &lv.Qty, &lv.Amount, &lv.LastAmt, &lv.LastQty)
			books[k] = lv
			return err
		}); err != nil {
		return err
	}
	for i := range docs {
		d := &docs[i]
		if d.Status != "sent" {
			continue
		}
		var total int64
		for j := range d.Lines {
			_, amt := stock.Out(books[key{d.FromID, d.Lines[j].StockItemID}], d.Lines[j].Qty)
			d.Lines[j].Amount = &amt
			total += amt
		}
		d.Total = &total
	}
	return nil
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

// checkTransfers checks every transfer the store sent (KC10): on the way
// or called back, its lines held and nothing moved; taken in, each line out
// of the sending store once, at what the line says, and into the other
// store once, at the amount sent × what came ÷ what was sent; the total is
// its lines'. What the store holds is what its transfers on the way hold.
func checkTransfers(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	type row struct {
		seq                   int
		status, state, lossBy string
		doc, to, total, sum   int64
		short                 bool
	}
	var docs []row
	if err := rowsEach(ctx, q, `SELECT d.id, d.seq, d.status, d.other_branch, d.total,
		COALESCE((SELECT sum(l.amount) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0), COALESCE(d.loss_state, ''), COALESCE(d.loss_by, ''),
		EXISTS (SELECT 1 FROM stock_doc_lines l WHERE l.doc_id = d.id AND l.got < l.qty)
		FROM stock_docs d WHERE d.branch_id=$1 AND d.kind='transfer' ORDER BY d.id`, []any{branchID}, func(r pgx.Rows) error {
		var x row
		err := r.Scan(&x.doc, &x.seq, &x.status, &x.to, &x.total, &x.sum, &x.state, &x.lossBy, &x.short)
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
		// who bears what came short (G1): asked of the sending store only
		// when it came short and is the sender's; the head office decides
		// either way
		switch {
		case d.state != "" && (d.status != "done" || !d.short):
			fail("KC10 %s: %s, nothing short, yet %s", no, d.status, d.state)
		case (d.state == "asked" || d.state == "agreed" || d.state == "disputed") && d.lossBy != "from":
			fail("KC10 %s: %s by the sending store, borne by %s", no, d.state, d.lossBy)
		}
		if err := rowsEach(ctx, q, `SELECT l.id, l.stock_item_id, l.qty, l.amount, l.got, l.got_amount,
			(SELECT count(*) FROM stock_moves m WHERE m.idem = 'transfer-out:' || l.id AND m.branch_id=$2 AND m.kind='transfer_out'
				AND m.stock_item_id = l.stock_item_id AND m.qty = -l.qty AND m.amount = -l.amount),
			(SELECT count(*) FROM stock_moves m WHERE m.idem = 'transfer-in:' || l.id AND m.branch_id=$3 AND m.kind='transfer_in'
				AND m.stock_item_id = l.stock_item_id AND m.qty = l.got AND m.amount = l.got_amount),
			(SELECT count(*) FROM stock_moves m WHERE m.idem IN ('transfer-out:' || l.id, 'transfer-back:' || l.id, 'transfer-in:' || l.id))
			FROM stock_doc_lines l WHERE l.doc_id=$1 ORDER BY l.id`, []any{d.doc, branchID, d.to}, func(r pgx.Rows) error {
			var id, item, qty, amt int64
			var got, gotAmt *int64
			var outs, ins, any int
			if err := r.Scan(&id, &item, &qty, &amt, &got, &gotAmt, &outs, &ins, &any); err != nil {
				return err
			}
			switch d.status {
			case "sent", "voided":
				if any != 0 || got != nil || amt != 0 {
					fail("KC10 %s line %d: %s, but %d moves, came %v, at %d", no, id, d.status, any, got, amt)
				}
			case "done":
				switch {
				case outs != 1:
					fail("KC10 %s line %d: went out %d times at its quantity and amount", no, id, outs)
				case got == nil || gotAmt == nil || *got < 0 || *got > qty:
					fail("KC10 %s line %d: what came %v of %d", no, id, got, qty)
				case *gotAmt != stock.MulDiv(amt, *got, qty):
					fail("KC10 %s line %d: came in at %d, the amount sent × what came ÷ what was sent is %d", no, id, *gotAmt,
						stock.MulDiv(amt, *got, qty))
				case *got > 0 && (ins != 1 || any != 2), *got == 0 && any != 1:
					fail("KC10 %s line %d: taken in %d times (%d moves)", no, id, ins, any)
				}
			default:
				fail("KC10 %s: status %s", no, d.status)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	// 待扣减: what the store holds is what its transfers on the way hold
	if err := rowsEach(ctx, q, `SELECT COALESCE(h.item, w.item), COALESCE(h.held, 0), COALESCE(w.qty, 0)
		FROM (SELECT stock_item_id AS item, held FROM stock_levels WHERE branch_id=$1 AND held <> 0) h
		FULL JOIN (SELECT l.stock_item_id AS item, sum(l.qty) AS qty FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.branch_id=$1 AND d.kind='transfer' AND d.status='sent' GROUP BY l.stock_item_id) w ON w.item = h.item
		WHERE COALESCE(h.held, 0) <> COALESCE(w.qty, 0) ORDER BY 1`, []any{branchID}, func(r pgx.Rows) error {
		var item, held, way int64
		if err := r.Scan(&item, &held, &way); err != nil {
			return err
		}
		fail("KC10 stock item %d: held %d, its transfers on the way %d", item, held, way)
		return nil
	}); err != nil {
		return nil, err
	}
	return bad, nil
}

// ---- 全部门店 (§17) ----

// StockStoreRow is a store of the merchant in 全部门店: what is low, out,
// near its expiry or past it; and to who may see costs, what its stock is
// worth, what it bought, lost (with what was lost on the way that it
// bears) and sold in the period, and its cost rate (KC13).
type StockStoreRow struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Here    bool   `json:"here"`
	Enabled bool   `json:"enabled"`
	// each store's amounts are in its own money (E1)
	Currency  string         `json:"currency"`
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
	all := append([]StockStore{{ID: branchID, Name: here.Name, Enabled: set.Enabled, Currency: here.Currency}}, others...)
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
		row := StockStoreRow{ID: s.ID, Name: s.Name, Here: s.ID == branchID, Enabled: s.Enabled, Currency: s.Currency, Counts: map[string]int{}}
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
