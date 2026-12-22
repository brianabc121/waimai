package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Shelf life (docs/INVENTORY_DESIGN.md §13, Q17): a stock item kept by its
// expiry holds the store's book in batches (stock_batches). Every move of
// it keeps them in step (syncBatches, from postMove): goods in with a date
// are a batch of their own; goods out take the batch that expires first
// (先到期先出, the batches of no known date first: they are the oldest), or
// the batch named (an expired one written off), or the batches of the
// document being undone; goods back (a sale, a write-off, a batch made
// undone, a transfer called back) fill the earliest batch with room, then
// a batch of no date, and so does anything else that comes in without a
// date (a count gain). While
// the book is not below zero the batches add up to it (KC2); below zero
// they are all empty. The cost is the average cost, not by batch (Q10).

// backKinds come back into the batch they went out of, as far as is known.
var backKinds = map[string]bool{"sale_back": true, "waste_back": true, "make_out": true, "transfer_out": true}

type batchRow struct {
	id, in, left int64
	doc          *int64
}

func syncBatches(ctx context.Context, tx pgx.Tx, m stockMove) error {
	var book int64
	if err := tx.QueryRow(ctx, `SELECT qty FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`, m.branch, m.item).
		Scan(&book); err != nil {
		return err
	}
	if m.qty > 0 && m.expires != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO stock_batches (branch_id, stock_item_id, expires_on, qty_in, left_qty, doc_id)
			VALUES ($1, $2, $3, $4, $4, $5)`, m.branch, m.item, *m.expires, m.qty, m.docID); err != nil {
			return err
		}
	}
	return fitBatches(ctx, tx, m.branch, m.item, max(book, 0), m)
}

// fitBatches makes the store's batches of the stock item add up to want.
func fitBatches(ctx context.Context, tx pgx.Tx, branchID, itemID, want int64, m stockMove) error {
	var bs []batchRow
	var sum int64
	if err := rowsEach(ctx, tx, `SELECT id, qty_in, left_qty, doc_id FROM stock_batches WHERE branch_id=$1 AND stock_item_id=$2
		ORDER BY expires_on NULLS FIRST, id FOR UPDATE`, []any{branchID, itemID}, func(r pgx.Rows) error {
		var b batchRow
		err := r.Scan(&b.id, &b.in, &b.left, &b.doc)
		bs = append(bs, b)
		sum += b.left
		return err
	}); err != nil {
		return err
	}
	set := func(b *batchRow, left int64) error {
		b.left = left
		_, err := tx.Exec(ctx, `UPDATE stock_batches SET left_qty=$2 WHERE id=$1`, b.id, left)
		return err
	}
	switch {
	case sum > want:
		excess := sum - want
		// the batch named, then the batches of the document undone, then
		// the one that expires first
		rank := func(b batchRow) int {
			switch {
			case m.batch != nil && b.id == *m.batch:
				return 0
			case m.docID != nil && b.doc != nil && *b.doc == *m.docID && m.qty < 0 && m.expires == nil:
				return 1
			}
			return 2
		}
		for pass := 0; pass < 3 && excess > 0; pass++ {
			for i := range bs {
				if rank(bs[i]) != pass || bs[i].left == 0 || excess == 0 {
					continue
				}
				take := min(bs[i].left, excess)
				if err := set(&bs[i], bs[i].left-take); err != nil {
					return err
				}
				excess -= take
			}
		}
	case sum < want:
		short := want - sum
		if backKinds[m.kind] {
			for i := range bs {
				if room := bs[i].in - bs[i].left; room > 0 && short > 0 {
					put := min(room, short)
					if err := set(&bs[i], bs[i].left+put); err != nil {
						return err
					}
					short -= put
				}
			}
		}
		if short > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_batches (branch_id, stock_item_id, qty_in, left_qty, doc_id)
				VALUES ($1, $2, $3, $3, $4)`, branchID, itemID, short, m.docID); err != nil {
				return err
			}
		}
	}
	return nil
}

// startBatches holds every book of a stock item just kept by its expiry in
// a batch of no date; stopBatches forgets them when it no longer is.
func startBatches(ctx context.Context, tx pgx.Tx, itemID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO stock_batches (branch_id, stock_item_id, qty_in, left_qty)
		SELECT l.branch_id, l.stock_item_id, l.qty, l.qty FROM stock_levels l WHERE l.stock_item_id=$1 AND l.qty > 0
		AND NOT EXISTS (SELECT 1 FROM stock_batches b WHERE b.branch_id = l.branch_id AND b.stock_item_id = l.stock_item_id)`, itemID)
	return err
}

func stopBatches(ctx context.Context, tx pgx.Tx, itemID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE stock_doc_lines SET batch_id=NULL WHERE batch_id IN (SELECT id FROM stock_batches WHERE stock_item_id=$1)`,
		itemID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM stock_batches WHERE stock_item_id=$1`, itemID)
	return err
}

// shelfDate is the day goods that keep days days expire, from day.
func shelfDate(day time.Time, days int) string { return day.AddDate(0, 0, days).Format(time.DateOnly) }

// storeToday is the store's day now.
func storeToday(ctx context.Context, q Querier, branchID int64, now time.Time) (time.Time, error) {
	var tz string
	if err := q.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, branchID).Scan(&tz); err != nil {
		return time.Time{}, err
	}
	l := now.In((&Branch{Timezone: tz}).location())
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC), nil
}

// expiryOf is the expiry of goods of a stock item coming in today: as
// written (or made on a day + its shelf days), else today + its shelf days,
// else not known; nil for a stock item not kept by its expiry.
func expiryOf(ctx context.Context, q Querier, branchID, itemID int64, written, madeOn string, now time.Time) (*string, error) {
	var on bool
	var shelf *int
	if err := q.QueryRow(ctx, `SELECT expiry, shelf_days FROM stock_items WHERE id=$1`, itemID).Scan(&on, &shelf); err != nil {
		return nil, err
	}
	if !on {
		return nil, nil
	}
	if written != "" {
		d, err := time.Parse(time.DateOnly, written)
		if err != nil {
			return nil, ErrValidation("the expiry is a date like 2026-12-31")
		}
		s := d.Format(time.DateOnly)
		return &s, nil
	}
	if shelf == nil {
		return nil, nil
	}
	day, err := storeToday(ctx, q, branchID, now)
	if err != nil {
		return nil, err
	}
	if madeOn != "" {
		d, err := time.Parse(time.DateOnly, madeOn)
		if err != nil {
			return nil, ErrValidation("the day it was made is a date like 2026-12-01")
		}
		if d.After(day) {
			return nil, ErrValidation("the day it was made is not after today")
		}
		day = d
	}
	s := shelfDate(day, *shelf)
	return &s, nil
}

// ---- reading ----

// StockBatch is goods of one batch left in the store, near or past expiry.
type StockBatch struct {
	ID          int64  `json:"id"`
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	ExpiresOn   string `json:"expires_on"`
	Left        int64  `json:"left"`
	// days until it expires: 0 the last day, below 0 expired
	Days int `json:"days"`
	// near (临期) or expired (过期)
	Status string `json:"status"`
	DocNo  string `json:"doc_no,omitempty"`
	// Waiting: how much of it is on write-offs that wait for a manager
	// (batchHeld); nothing moves until they are approved, so the page writes
	// off only the rest
	Waiting int64 `json:"waiting,omitempty"`
}

// batchHeldSQL is how much of batch b is on write-offs waiting for a manager.
const batchHeldSQL = `COALESCE((SELECT sum(x.qty) FROM stock_doc_lines x JOIN stock_docs w ON w.id = x.doc_id
	WHERE x.batch_id = b.id AND w.kind = 'waste' AND w.status = 'waiting'), 0)`

// expiringBatches are the store's batches with goods left that are near
// their expiry (by each item's days) or past it, the first to expire first.
func expiringBatches(ctx context.Context, q Querier, branchID int64, now time.Time) ([]StockBatch, error) {
	today, err := storeToday(ctx, q, branchID, now)
	if err != nil {
		return nil, err
	}
	out := []StockBatch{}
	err = rowsEach(ctx, q, `SELECT b.id, b.stock_item_id, s.name, s.unit, b.expires_on, b.left_qty, b.expires_on - $2::date,
		COALESCE(d.kind, ''), COALESCE(d.seq, 0), `+batchHeldSQL+`
		FROM stock_batches b JOIN stock_items s ON s.id = b.stock_item_id LEFT JOIN stock_docs d ON d.id = b.doc_id
		WHERE b.branch_id=$1 AND b.left_qty > 0 AND s.expiry AND NOT s.archived AND b.expires_on IS NOT NULL
		AND b.expires_on - $2::date <= s.near_days ORDER BY b.expires_on, s.name, b.id`, []any{branchID, today.Format(time.DateOnly)},
		func(r pgx.Rows) error {
			var b StockBatch
			var on time.Time
			var kind string
			var seq int
			if err := r.Scan(&b.ID, &b.StockItemID, &b.Name, &b.Unit, &on, &b.Left, &b.Days, &kind, &seq, &b.Waiting); err != nil {
				return err
			}
			b.Waiting = min(b.Waiting, b.Left)
			b.ExpiresOn = on.Format(time.DateOnly)
			b.Status = "near"
			if b.Days < 0 {
				b.Status = "expired"
			}
			if kind != "" {
				b.DocNo = docNo(kind, seq)
			}
			out = append(out, b)
			return nil
		})
	return out, err
}

// StockItemBatches are a stock item's batches with goods left in the
// store, the first to expire first (no date first).
func (a *App) StockItemBatches(ctx context.Context, u *User, branchID, itemID int64) ([]StockBatch, error) {
	out := []StockBatch{}
	// on the workbench what is left of each batch adds up to the book, which
	// is for those ticked 查库存 (review 5b80f72 B06-12)
	if u != nil && u.Entry == EntryWork && !u.StockCan(branchID, "view") {
		return out, nil
	}
	// on a blind count being counted: what is left does not show (27.17)
	hide, err := blindCounted(ctx, a.DB, u, branchID)
	if err != nil || hide[itemID] {
		return out, err
	}
	today, err := storeToday(ctx, a.DB, branchID, time.Now())
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT b.id, s.name, s.unit, b.expires_on, b.left_qty, COALESCE(b.expires_on - $3::date, 0), s.near_days,
		COALESCE(d.kind, ''), COALESCE(d.seq, 0)
		FROM stock_batches b JOIN stock_items s ON s.id = b.stock_item_id LEFT JOIN stock_docs d ON d.id = b.doc_id
		WHERE b.branch_id=$1 AND b.stock_item_id=$2 AND b.left_qty > 0 ORDER BY b.expires_on NULLS FIRST, b.id`,
		[]any{branchID, itemID, today.Format(time.DateOnly)}, func(r pgx.Rows) error {
			b := StockBatch{StockItemID: itemID}
			var on *time.Time
			var near int
			var kind string
			var seq int
			if err := r.Scan(&b.ID, &b.Name, &b.Unit, &on, &b.Left, &b.Days, &near, &kind, &seq); err != nil {
				return err
			}
			if on != nil {
				b.ExpiresOn = on.Format(time.DateOnly)
				switch {
				case b.Days < 0:
					b.Status = "expired"
				case b.Days <= near:
					b.Status = "near"
				}
			}
			if kind != "" {
				b.DocNo = docNo(kind, seq)
			}
			out = append(out, b)
			return nil
		})
	return out, err
}

// ---- telling ----

// ExpiryAlertsAt is expiryAlertsAt (for the tests).
func (a *App) ExpiryAlertsAt(ctx context.Context, now time.Time) (int, error) {
	return a.expiryAlertsAt(ctx, now)
}

// expiryAlertsAt tells the people who manage stock of the batches that came
// near their expiry and of those that went past it, each batch once a
// store's day for each (§13).
func (a *App) expiryAlertsAt(ctx context.Context, now time.Time) (int, error) {
	var branches []int64
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT b.branch_id FROM stock_batches b
		JOIN inventory_settings i ON i.branch_id = b.branch_id AND i.enabled
		WHERE b.left_qty > 0 AND b.expires_on IS NOT NULL ORDER BY 1`, nil, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		branches = append(branches, id)
		return err
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, bid := range branches {
		list, err := expiringBatches(ctx, a.DB, bid, now)
		if err != nil {
			return n, err
		}
		if len(list) == 0 {
			continue
		}
		today, err := storeToday(ctx, a.DB, bid, now)
		if err != nil {
			return n, err
		}
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			names := map[string][]string{}
			for _, b := range list {
				tag, err := tx.Exec(ctx, `INSERT INTO stock_alerts (branch_id, kind, ref, day) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
					bid, b.Status, strconv.FormatInt(b.ID, 10), today.Format(time.DateOnly))
				if err != nil {
					return err
				}
				if tag.RowsAffected() > 0 && !slices.Contains(names[b.Status], b.Name) {
					names[b.Status] = append(names[b.Status], b.Name)
				}
			}
			if len(names) == 0 {
				return nil
			}
			who, err := stockPeople(ctx, tx, bid, PermInventoryManage, PermInventoryDaily)
			if err != nil {
				return err
			}
			for _, st := range []string{"expired", "near"} {
				if len(names[st]) == 0 {
					continue
				}
				n += len(names[st])
				if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc." + st, BodyKey: "sys.push.kc." + st + "_body",
					Args: []string{"names", nameList(names[st])}, Tag: fmt.Sprintf("stock-%s-%d", st, bid),
					URL: "/merchant/stock?filter=expiry"}); err != nil {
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

// checkBatches checks the batches of the store's stock items kept by their
// expiry (KC2): while a book is not below zero its batches add up to it;
// below zero they are empty.
func checkBatches(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	err := rowsEach(ctx, q, `SELECT l.stock_item_id, l.qty, COALESCE((SELECT sum(b.left_qty) FROM stock_batches b
		WHERE b.branch_id = l.branch_id AND b.stock_item_id = l.stock_item_id), 0)
		FROM stock_levels l JOIN stock_items s ON s.id = l.stock_item_id AND s.expiry WHERE l.branch_id=$1 ORDER BY 1`,
		[]any{branchID}, func(r pgx.Rows) error {
			var id, qty, left int64
			if err := r.Scan(&id, &qty, &left); err != nil {
				return err
			}
			if left != max(qty, 0) {
				bad = append(bad, fmt.Sprintf("KC2 stock item %d: the book %d, its batches %d", id, qty, left))
			}
			return nil
		})
	return bad, err
}
