package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Batches made (加工单 SC-, docs/INVENTORY_DESIGN.md §6.3, KC11): a
// semi-finished item kept in stock (半成品“管库存”) is made in batches, on
// the workbench (做了一批) or in the back office. A batch takes its parts
// out at the average cost (make_out) and puts the item in at what they were
// worth (make_in, which sets its last price like a receipt): the amount in
// = the amounts out. The parts default to the item's recipe × the batches
// (a part that is a semi-finished item taken from its parts is taken
// apart); what was used and what came out may be written, so the cost is
// what was really used and the yield (出成率) shows. Within 7 days a manager
// may undo one: every part back at what it went out at, the item back out
// at what it came in at (stock.Back, like a receipt corrected).

const (
	makeUndoDays = 7
	makeNoteMax  = 200
	makeLinesMax = 50
	// at most 100 batches at once (thousandths)
	makeBatchesMax = 100 * stock.Milli
)

// MakeSemi is a semi-finished item kept in stock: what one batch makes and
// takes, its parts taken apart down to what is kept in stock.
type MakeSemi struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Unit     string     `json:"unit"`
	BatchQty int64      `json:"batch_qty"`
	Parts    []MakePart `json:"parts"`
	// the book now (quantities only)
	Qty int64 `json:"qty"`
}

// MakePart is a stock item and how much of it.
type MakePart struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	Qty         int64  `json:"qty"`
}

type MakeLineInput struct {
	StockItemID int64 `json:"stock_item_id"`
	Qty         int64 `json:"qty"`
}

// MakeInput is a batch made: Batches in thousandths (1.5 batches = 1500);
// Qty is what came out (0: what the recipe says); Lines what was used, when
// it was not the recipe.
type MakeInput struct {
	StockItemID int64           `json:"stock_item_id"`
	Batches     int64           `json:"batches"`
	Qty         int64           `json:"qty"`
	Lines       []MakeLineInput `json:"lines"`
	Note        string          `json:"note"`
}

// MakeDoc is a batch made. Amounts show to who may see costs.
type MakeDoc struct {
	ID          int64          `json:"id"`
	No          string         `json:"no"`
	Status      string         `json:"status"`
	StockItemID int64          `json:"stock_item_id"`
	Name        string         `json:"name"`
	Unit        string         `json:"unit"`
	Batches     int64          `json:"batches"`
	Plan        int64          `json:"plan"`
	Qty         int64          `json:"qty"`
	YieldBP     int64          `json:"yield_bp"`
	Total       *int64         `json:"total"`
	Lines       []StockDocLine `json:"lines"`
	Note        string         `json:"note"`
	By          string         `json:"by"`
	Mine        bool           `json:"mine"`
	CreatedAt   time.Time      `json:"created_at"`
	VoidedAt    *time.Time     `json:"voided_at,omitempty"`
	VoidedBy    string         `json:"voided_by,omitempty"`
	UndoUntil   *time.Time     `json:"undo_until,omitempty"`
}

// MakeList is the store's semi-finished items kept in stock and its latest
// batches (the person's own on the workbench).
type MakeList struct {
	Semis   []MakeSemi `json:"semis"`
	Docs    []MakeDoc  `json:"docs"`
	CanCost bool       `json:"can_cost"`
}

var (
	errMakeNoRecipe = Err(http.StatusUnprocessableEntity, "STOCK_MAKE_NO_RECIPE",
		"set this semi-finished item to be kept in stock, with what one batch makes and takes")
	errMakeUndone = Err(http.StatusConflict, "DOC_UNDONE", "the batch was undone already")
)

// makeSemis are the merchant's semi-finished items kept in stock (one, or
// all when id is 0), each with its parts for one batch: a part that is a
// semi-finished item taken from its parts is taken apart (stock.Expand).
func makeSemis(ctx context.Context, q Querier, branchID, id int64) ([]MakeSemi, error) {
	mid, err := merchantOfBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	all, err := loadSemis(ctx, q, mid, false)
	if err != nil {
		return nil, err
	}
	expand, err := loadSemis(ctx, q, mid, true)
	if err != nil {
		return nil, err
	}
	var out []MakeSemi
	var ids []int64
	if err := rowsEach(ctx, q, `SELECT s.id, s.name, s.unit, s.batch_qty, COALESCE(l.qty - l.held, 0) FROM stock_items s
		LEFT JOIN stock_levels l ON l.stock_item_id = s.id AND l.branch_id = $2
		WHERE s.merchant_id=$1 AND s.class='semi' AND s.semi_mode='stock' AND NOT s.archived AND ($3 = 0 OR s.id = $3)
		AND NOT COALESCE(l.unused, false) ORDER BY s.name, s.id`, []any{mid, branchID, id}, func(r pgx.Rows) error {
		var s MakeSemi
		err := r.Scan(&s.ID, &s.Name, &s.Unit, &s.BatchQty, &s.Qty)
		out = append(out, s)
		return err
	}); err != nil {
		return nil, err
	}
	for i := range out {
		s := &out[i]
		s.Parts = []MakePart{}
		def, ok := all[s.ID]
		if !ok || s.BatchQty <= 0 {
			continue
		}
		// the parts in their order, each taken apart where it is made of
		// others when sold
		got := map[int64]int{}
		for _, p := range def.Parts {
			ex := stock.Expand(map[int64]int64{p.Stock: p.Qty}, expand)
			keys := make([]int64, 0, len(ex))
			for k := range ex {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			if _, ok := ex[p.Stock]; ok { // kept as it is: first
				keys = append([]int64{p.Stock}, slices.DeleteFunc(keys, func(k int64) bool { return k == p.Stock })...)
			}
			for _, k := range keys {
				if j, ok := got[k]; ok {
					s.Parts[j].Qty += ex[k]
					continue
				}
				got[k] = len(s.Parts)
				s.Parts = append(s.Parts, MakePart{StockItemID: k, Qty: ex[k]})
				ids = append(ids, k)
			}
		}
	}
	names, err := stockNames(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		for j := range out[i].Parts {
			n := names[out[i].Parts[j].StockItemID]
			out[i].Parts[j].Name, out[i].Parts[j].Unit = n.name, n.unit
		}
	}
	return out, nil
}

// StockMakes are the store's semi-finished items kept in stock and its
// latest batches; mine: the person's own (the workbench).
func (a *App) StockMakes(ctx context.Context, u *User, branchID int64, mine bool) (*MakeList, error) {
	out := &MakeList{CanCost: canCost(u, branchID)}
	var err error
	if out.Semis, err = makeSemis(ctx, a.DB, branchID, 0); err != nil {
		return nil, err
	}
	if out.Semis == nil {
		out.Semis = []MakeSemi{}
	}
	if mine {
		var me int64
		if u != nil {
			me = u.ID
			// how much is left: to who is ticked 查库存 (docs/INVENTORY_FORM_DESIGN.md §12)
			if u.Entry == EntryWork && !u.StockCan(branchID, "view") {
				for i := range out.Semis {
					out.Semis[i].Qty = 0
				}
			}
		}
		out.Docs, err = makeDocs(ctx, a.DB, u, branchID, "d.created_by=$2", 10, me)
	} else {
		out.Docs, err = makeDocs(ctx, a.DB, u, branchID, "true", 100)
	}
	return out, err
}

func (a *App) MakeOne(ctx context.Context, u *User, branchID, docID int64) (*MakeDoc, error) {
	ds, err := makeDocs(ctx, a.DB, u, branchID, "d.id=$2", 1, docID)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, ErrNotFound
	}
	return &ds[0], nil
}

// MakeBatch writes a batch made and posts it at once. The same idempotency
// key gives back the same batch.
func (a *App) MakeBatch(ctx context.Context, u *User, branchID int64, in MakeInput, idemKey string, actor Actor) (*MakeDoc, error) {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > makeNoteMax {
		return nil, ErrValidation("the note is up to 200 characters")
	}
	// which one was made has to be said: makeSemis reads 0 as "all of them"
	if in.StockItemID <= 0 {
		return nil, ErrValidation("which semi-finished item was made")
	}
	if in.Batches <= 0 || in.Batches > makeBatchesMax {
		return nil, ErrValidation("how many batches: more than 0, at most 100")
	}
	if in.Qty < 0 || in.Qty > 1_000_000_000_000 {
		return nil, ErrValidation("how much came out")
	}
	if len(in.Lines) > makeLinesMax {
		return nil, ErrValidation("at most 50 lines")
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, errNoInventory
	}
	var key *string
	if idemKey != "" {
		k := fmt.Sprintf("%d:make:%s", branchID, idemKey)
		key = &k
	}
	var docID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if key != nil {
			// the same key sent twice at once: the second waits for the first
			// and finds its batch, not a unique error (review 5b80f72 B06-18)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "stock_doc:"+*key); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `SELECT id FROM stock_docs WHERE idem=$1`, *key).Scan(&docID)
			if err == nil {
				return nil
			} else if !isNoRows(err) {
				return err
			}
		}
		semis, err := makeSemis(ctx, tx, branchID, in.StockItemID)
		if err != nil {
			return err
		}
		if len(semis) == 0 {
			return ErrValidation("no such semi-finished item kept in stock")
		}
		s := semis[0]
		if s.BatchQty <= 0 || len(s.Parts) == 0 {
			return errMakeNoRecipe
		}
		plan := stock.MulDiv(s.BatchQty, in.Batches, stock.Milli)
		if plan <= 0 {
			return ErrValidation("how many batches: more than 0, at most 100")
		}
		made := in.Qty
		if made == 0 {
			made = plan
		}
		type line struct{ item, qty, amt int64 }
		var ls []line
		if len(in.Lines) == 0 {
			for _, p := range s.Parts {
				if q := stock.MulDiv(p.Qty, in.Batches, stock.Milli); q > 0 {
					ls = append(ls, line{item: p.StockItemID, qty: q})
				}
			}
		} else {
			mid, err := merchantOfBranch(ctx, tx, branchID)
			if err != nil {
				return err
			}
			at := map[int64]int{}
			for _, x := range in.Lines {
				if x.Qty < 0 || x.Qty > 1_000_000_000_000 {
					return ErrValidation("how much of it was used")
				}
				if x.StockItemID == s.ID {
					return ErrValidation("a batch is not made of itself")
				}
				var class, mode string
				if err := tx.QueryRow(ctx, `SELECT class, semi_mode FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
					x.StockItemID, mid).Scan(&class, &mode); err != nil {
					if isNoRows(err) {
						return ErrValidation("no such stock item")
					}
					return err
				}
				if class == "semi" && mode == "expand" {
					return ErrValidation("a semi-finished item taken from its parts has no book: write its parts")
				}
				if x.Qty == 0 {
					continue
				}
				if i, ok := at[x.StockItemID]; ok {
					ls[i].qty += x.Qty
					continue
				}
				at[x.StockItemID] = len(ls)
				ls = append(ls, line{item: x.StockItemID, qty: x.Qty})
			}
		}
		if len(ls) == 0 {
			return ErrValidation("write what was used")
		}
		ids := []int64{s.ID}
		for _, l := range ls {
			ids = append(ids, l.item)
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		// the parts out at the average cost of the moment (KC4); the batch in
		// at what they were worth (KC11)
		var total int64
		for i := range ls {
			lv := levels[ls[i].item]
			lv.Level, ls[i].amt = stock.Out(lv.Level, ls[i].qty)
			levels[ls[i].item] = lv
			total += ls[i].amt
		}
		seq, err := nextDocSeq(ctx, tx, branchID, "make")
		if err != nil {
			return err
		}
		no := docNo("make", seq)
		user := moveUser(actor)
		if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, note, total, idem, created_by, posted_at,
			posted_by, make_item, make_batches, make_plan, make_qty) VALUES ($1, 'make', $2, 'posted', $3, $4, $5, $6, now(), $7, $8, $9,
			$10, $11) RETURNING id`, branchID, seq, in.Note, total, key, nullID(actor.ID), user, s.ID, in.Batches, plan, made).
			Scan(&docID); err != nil {
			return err
		}
		doc := docID
		for i, l := range ls {
			var lineID int64
			if err := tx.QueryRow(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_name, unit_qty, qty, amount, sort)
				SELECT $1, $2, unit, $3, $3, $4, $5 FROM stock_items WHERE id=$2 RETURNING id`, docID, l.item, l.qty, l.amt, i).
				Scan(&lineID); err != nil {
				return err
			}
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "make_out", qty: -l.qty, amount: -l.amt,
				docID: &doc, userID: user, note: no, idem: fmt.Sprintf("make-out:%d", lineID)}); err != nil {
				return err
			}
		}
		lv := levels[s.ID]
		_, adj := stock.In(lv.Level, made, total, true)
		// kept by its expiry: made today, it keeps its shelf days
		expires, err := expiryOf(ctx, tx, branchID, s.ID, "", "", time.Now())
		if err != nil {
			return err
		}
		if err := postMove(ctx, tx, stockMove{branch: branchID, item: s.ID, kind: "make_in", qty: made, amount: total,
			docID: &doc, userID: user, note: no, idem: fmt.Sprintf("make-in:%d", docID), expires: expires}); err != nil {
			return err
		}
		if adj != 0 {
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: s.ID, kind: "cost_adjust", amount: adj,
				docID: &doc, userID: user, note: no, idem: fmt.Sprintf("make-in:%d:adj", docID)}); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.MakeOne(ctx, u, branchID, docID)
}

// UndoMake undoes a batch made within 7 days: every part back at what it
// went out at (stock.In, a cost adjustment when its book was below zero),
// the semi-finished item back out at what it came in at (stock.Back, the
// book set right as KC3 says). The moves stay; the batch is marked undone.
func (a *App) UndoMake(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*MakeDoc, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var seq int
		var posted *time.Time
		var item int64
		err := tx.QueryRow(ctx, `SELECT status, seq, posted_at, make_item FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='make'
			FOR UPDATE`, docID, branchID).Scan(&status, &seq, &posted, &item)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == "voided" {
			return errMakeUndone
		}
		if posted == nil || time.Since(*posted) > makeUndoDays*24*time.Hour {
			return Err(http.StatusConflict, "MAKE_TOO_LATE", "a batch can be undone for 7 days")
		}
		type back struct{ line, item, qty, amt int64 }
		var outs []back
		if err := rowsEach(ctx, tx, `SELECT l.id, l.stock_item_id, -m.qty, -m.amount FROM stock_doc_lines l
			JOIN stock_moves m ON m.idem = 'make-out:' || l.id WHERE l.doc_id=$1 ORDER BY l.sort, l.id`, []any{docID}, func(r pgx.Rows) error {
			var b back
			err := r.Scan(&b.line, &b.item, &b.qty, &b.amt)
			outs = append(outs, b)
			return err
		}); err != nil {
			return err
		}
		var inQty, inAmt int64
		if err := tx.QueryRow(ctx, `SELECT qty, amount FROM stock_moves WHERE idem=$1`, fmt.Sprintf("make-in:%d", docID)).
			Scan(&inQty, &inAmt); err != nil {
			return err
		}
		ids := []int64{item}
		for _, b := range outs {
			ids = append(ids, b.item)
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		user, no := moveUser(actor), docNo("make", seq)
		doc := docID
		post := func(item int64, kind string, qty, amt, adj int64, idem string) error {
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: item, kind: kind, qty: qty, amount: amt,
				docID: &doc, userID: user, note: no, idem: idem}); err != nil {
				return err
			}
			if adj == 0 {
				return nil
			}
			return postMove(ctx, tx, stockMove{branch: branchID, item: item, kind: "cost_adjust", amount: adj,
				docID: &doc, userID: user, note: no, idem: idem + ":adj"})
		}
		// the semi-finished item first: what it came in at goes back out
		lv := levels[item]
		var adj int64
		lv.Level, adj = stock.Back(lv.Level, inQty, inAmt)
		levels[item] = lv
		if err := post(item, "make_in", -inQty, -inAmt, adj, fmt.Sprintf("make-back-in:%d", docID)); err != nil {
			return err
		}
		for _, b := range outs {
			lv := levels[b.item]
			lv.Level, adj = stock.In(lv.Level, b.qty, b.amt, false)
			levels[b.item] = lv
			if err := post(b.item, "make_out", b.qty, b.amt, adj, fmt.Sprintf("make-back:%d", b.line)); err != nil {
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
	return a.MakeOne(ctx, u, branchID, docID)
}

func makeDocs(ctx context.Context, q Querier, u *User, branchID int64, where string, limit int, args ...any) ([]MakeDoc, error) {
	costs, manage := canCost(u, branchID), canManageStock(u, branchID)
	rows, err := q.Query(ctx, `SELECT d.id, d.seq, d.status, d.note, d.total, d.make_item, s.name, s.unit, d.make_batches, d.make_plan,
		d.make_qty, d.created_by, `+fmt.Sprintf(personName, "u")+`, d.created_at, d.posted_at, d.voided_at, `+fmt.Sprintf(personName, "vu")+`
		FROM stock_docs d JOIN stock_items s ON s.id = d.make_item LEFT JOIN users u ON u.id = d.created_by
		LEFT JOIN users vu ON vu.id = d.voided_by
		WHERE d.branch_id=$1 AND d.kind='make' AND `+where+` ORDER BY d.id DESC LIMIT `+fmt.Sprint(limit), append([]any{branchID}, args...)...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MakeDoc, error) {
		d := MakeDoc{Lines: []StockDocLine{}}
		var seq int
		var total int64
		var by *int64
		var posted *time.Time
		err := r.Scan(&d.ID, &seq, &d.Status, &d.Note, &total, &d.StockItemID, &d.Name, &d.Unit, &d.Batches, &d.Plan, &d.Qty, &by, &d.By,
			&d.CreatedAt, &posted, &d.VoidedAt, &d.VoidedBy)
		d.No = docNo("make", seq)
		d.Mine = u != nil && by != nil && *by == u.ID
		d.YieldBP = stock.MulDiv(d.Qty, 10000, d.Plan)
		if costs {
			d.Total = &total
		}
		if manage && d.Status == "posted" && posted != nil {
			if until := posted.Add(makeUndoDays * 24 * time.Hour); time.Now().Before(until) {
				d.UndoUntil = &until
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
	err = rowsEach(ctx, q, `SELECT l.doc_id, l.stock_item_id, s.name, s.unit, l.unit_name, l.unit_qty, l.qty, l.amount
		FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id WHERE l.doc_id = ANY($1) ORDER BY l.sort, l.id`, []any{ids},
		func(r pgx.Rows) error {
			var did, amt int64
			var l StockDocLine
			if err := r.Scan(&did, &l.StockItemID, &l.Name, &l.Unit, &l.UnitName, &l.UnitQty, &l.Qty, &amt); err != nil {
				return err
			}
			if costs {
				l.Amount = &amt
			}
			out[idx[did]].Lines = append(out[idx[did]].Lines, l)
			return nil
		})
	return out, err
}

// checkMakes checks the store's batches made (KC11): a batch's total is its
// lines'; each line went out in exactly one make_out of its quantity and
// amount; the item came in in one make_in of what came out, at the total
// (the amount in = the amounts out); a batch still standing has no undoing,
// one undone has exactly the opposite of each.
func checkMakes(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	if err := rowsEach(ctx, q, `SELECT d.id, d.seq, d.status, d.total, d.make_item, d.make_qty,
		COALESCE((SELECT sum(l.amount) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0),
		(SELECT count(*) FROM stock_doc_lines l WHERE l.doc_id = d.id),
		(SELECT count(*) FROM stock_doc_lines l JOIN stock_moves m ON m.idem = 'make-out:' || l.id
			WHERE l.doc_id = d.id AND m.kind = 'make_out' AND m.stock_item_id = l.stock_item_id AND m.qty = -l.qty AND m.amount = -l.amount),
		(SELECT count(*) FROM stock_doc_lines l JOIN stock_moves m ON m.idem = 'make-back:' || l.id
			WHERE l.doc_id = d.id AND m.kind = 'make_out' AND m.stock_item_id = l.stock_item_id AND m.qty = l.qty AND m.amount = l.amount),
		(SELECT count(*) FROM stock_moves m WHERE m.doc_id = d.id AND m.kind IN ('make_out', 'make_in')),
		COALESCE((SELECT m.stock_item_id = d.make_item AND m.qty = d.make_qty AND m.amount = d.total FROM stock_moves m
			WHERE m.idem = 'make-in:' || d.id AND m.kind = 'make_in'), false),
		COALESCE((SELECT m.stock_item_id = d.make_item AND m.qty = -d.make_qty AND m.amount = -d.total FROM stock_moves m
			WHERE m.idem = 'make-back-in:' || d.id AND m.kind = 'make_in'), false)
		FROM stock_docs d WHERE d.branch_id = $1 AND d.kind = 'make' ORDER BY d.id`, []any{branchID}, func(r pgx.Rows) error {
		var id, total, item, made, lines int64
		var seq int
		var status string
		var n, outs, backs, moves int
		var in, back bool
		if err := r.Scan(&id, &seq, &status, &total, &item, &made, &lines, &n, &outs, &backs, &moves, &in, &back); err != nil {
			return err
		}
		no := docNo("make", seq)
		if total != lines {
			fail("KC11 %s: the total %d, its lines %d", no, total, lines)
		}
		if outs != n {
			fail("KC11 %s: %d of %d lines went out at their quantity and amount", no, outs, n)
		}
		if !in {
			fail("KC11 %s: the batch did not come in at %d for %d", no, made, total)
		}
		want := n + 1
		switch status {
		case "posted":
			if backs != 0 || back {
				fail("KC11 %s: undone in part, still standing", no)
			}
		case "voided":
			if backs != n || !back {
				fail("KC11 %s: undone, but %d of %d lines came back, the batch went out %v", no, backs, n, back)
			}
			want *= 2
		default:
			fail("KC11 %s: status %s", no, status)
		}
		if moves != want {
			fail("KC11 %s: %d moves, want %d", no, moves, want)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return bad, nil
}
