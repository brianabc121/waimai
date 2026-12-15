package app

// A checklist item proven by stock (docs/INVENTORY_DESIGN.md §10, §27.7;
// docs/CHECKLIST_DESIGN.md §5.4): "count" (收档盘点) opens the store's count
// sheet of the item's name, and handing that count in ticks the item;
// "receive" (收货) opens the goods-in form, and a goods-in note of the store
// ticks it; "template" (按模板做一张单, docs/INVENTORY_FORM_DESIGN.md §13.6)
// opens the store's stock template of that kind and name filled in, and a
// document made from it ticks it, or 今天没有 with none. The checklist is the merchant's and runs in several stores, so a
// sheet is found by its name in each. In a store that has not turned
// inventory on, such an item is a tick.

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// CkStock is what a count or goods-in item shows: the sheet to count (this
// store's, found by its name), and the document that ticked it.
type CkStock struct {
	On      bool   `json:"on"`       // the store keeps stock
	Sheet   string `json:"sheet"`    // the item's count sheet; "" any
	SheetID *int64 `json:"sheet_id"` // that sheet in this store
	DocID   *int64 `json:"doc_id"`
	DocNo   string `json:"doc_no"`
	// a template item's: its kind and name, and that template in this store
	TplKind string `json:"tpl_kind,omitempty"`
	TplName string `json:"tpl_name,omitempty"`
	TplID   *int64 `json:"tpl_id,omitempty"`
}

var errCkStockFirst = Err(http.StatusUnprocessableEntity, "STOCK_FIRST", "count the sheet, or take the goods in, first")

func ckStockMethod(m string) bool { return m == "count" || m == "receive" || m == "template" }

// the kinds of document a checklist item makes from a template
var ckTplKinds = []string{"receive", "waste", "transfer"}

// ckStockDoc finds the document that proves an item done by hand: a count
// of its sheet handed in, or goods taken in, in the store since the time
// started. on: the store keeps stock (else it is a tick).
func ckStockDoc(ctx context.Context, tx pgx.Tx, m *ckMarkRow) (on bool, docID int64, no string, err error) {
	if err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM inventory_settings WHERE branch_id=$1), false)`, m.branchID).
		Scan(&on); err != nil || !on {
		return
	}
	var kind string
	var seq int
	if m.method == "count" {
		err = tx.QueryRow(ctx, `SELECT d.id, d.kind, d.seq FROM stock_docs d
			WHERE d.branch_id=$1 AND d.kind='count' AND d.status IN ('submitted', 'posted') AND d.submitted_at >= $2
				AND (COALESCE((SELECT i.count_sheet FROM checklist_items i WHERE i.id = $3), '') IN ('', d.name))
			ORDER BY d.submitted_at DESC LIMIT 1`, m.branchID, m.starts, m.itemID).Scan(&docID, &kind, &seq)
	} else if m.method == "template" {
		// a document made from the store's template of that kind and name
		err = tx.QueryRow(ctx, `SELECT d.id, d.kind, d.seq FROM stock_docs d JOIN stock_templates t ON t.id = d.template_id
				JOIN checklist_items i ON i.id = $3
			-- a write-off a manager refused did not get done (review 5b80f72 B08-12)
			WHERE d.branch_id=$1 AND d.status NOT IN ('voided', 'rejected') AND d.created_at >= $2 AND t.kind = i.tpl_kind AND t.name = i.tpl_name
			ORDER BY d.created_at DESC LIMIT 1`, m.branchID, m.starts, m.itemID).Scan(&docID, &kind, &seq)
	} else {
		err = tx.QueryRow(ctx, `SELECT d.id, d.kind, d.seq FROM stock_docs d
			WHERE d.branch_id=$1 AND d.kind='receive' AND d.status='posted' AND d.created_at >= $2
			ORDER BY d.created_at DESC LIMIT 1`, m.branchID, m.starts).Scan(&docID, &kind, &seq)
	}
	if isNoRows(err) {
		return on, 0, "", errCkStockFirst
	}
	if err != nil {
		return
	}
	return on, docID, docNo(kind, seq), nil
}

// tickStockMarks ticks the open count (or goods-in) items of the store's
// started times when a count is handed in (or goods are taken in): the
// shared times, and the times of whoever did it. A count ticks the items of
// its sheet's name and those of any sheet; a document from a template the
// items of that template's kind and name.
func tickStockMarks(ctx context.Context, tx pgx.Tx, branchID int64, method, name, tplKind string, docID int64, no string, actor Actor) error {
	by := moveUser(actor)
	if by == nil {
		return nil
	}
	now := time.Now()
	type mark struct {
		id, run int64
		due     time.Time
	}
	var marks []mark
	if err := rowsEach(ctx, tx, `SELECT m.id, m.run_id, m.due_at FROM checklist_marks m
			JOIN checklist_runs r ON r.id = m.run_id LEFT JOIN checklist_items i ON i.id = m.item_id
		WHERE r.branch_id=$1 AND m.method=$2 AND m.status='todo' AND r.status='open' AND r.starts_at <= $5 AND $5 < r.closes_at
			AND (r.user_id IS NULL OR r.user_id = $3) AND ($2 <> 'count' OR COALESCE(i.count_sheet, '') IN ('', $4))
			AND ($2 <> 'template' OR (i.tpl_kind = $6 AND i.tpl_name = $4))
		ORDER BY m.id FOR UPDATE OF m`, []any{branchID, method, *by, name, now, tplKind}, func(row pgx.Rows) error {
		var x mark
		if err := row.Scan(&x.id, &x.run, &x.due); err != nil {
			return err
		}
		marks = append(marks, x)
		return nil
	}); err != nil {
		return err
	}
	if len(marks) == 0 {
		return nil
	}
	runs := map[int64]bool{}
	for _, x := range marks {
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status='done', done_by=$2, done_at=$3, late_min=$4, text=$5,
			stock_doc_id=$6 WHERE id=$1`, x.id, *by, now, lateMinutes(now, x.due), no, docID); err != nil {
			return err
		}
		runs[x.run] = true
	}
	for id := range runs {
		if err := settleRun(ctx, tx, id); err != nil {
			return err
		}
	}
	return notify(ctx, tx, Event{BranchID: branchID})
}
