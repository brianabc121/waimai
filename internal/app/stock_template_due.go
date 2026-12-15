package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
)

// 到订货日提醒 (docs/INVENTORY_FORM_DESIGN.md §13.6): an order template told
// on the order day follows its supplier's times. The day before a delivery
// day, an hour before the supplier's "order before" (18:00 when it has
// none), a draft order is written from the template as the books are then
// (up to the usual level, so many) for that delivery day, and who buys for
// the store is told; nothing is sent to the supplier. Once "order before" is
// past and the draft has not gone, the owners are told again, once. A
// template makes one draft a delivery day; when everything is enough there
// is no draft and no one is told.

// orderDueLead is how long before "order before" the draft is written.
const orderDueLead = time.Hour

// orderDueBefore is "order before" for a supplier that has none.
const orderDueBefore = "18:00"

type orderDue struct {
	tpl, branch, supplier int64
	name, supName, before string
	days                  int
}

// orderDueDay: for a store's local time, the delivery day an order sent
// today is for, when today is an order day for the supplier, and the time
// it must be sent by.
func orderDueDay(d orderDue, local time.Time) (day time.Time, cutoff time.Time, ok bool) {
	loc := local.Location()
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	day = today.AddDate(0, 0, 1)
	if d.days != 0 && d.days&(1<<int(day.Weekday())) == 0 {
		return day, cutoff, false
	}
	before := d.before
	if before == "" {
		before = orderDueBefore
	}
	hm, err := time.Parse("15:04", before)
	if err != nil {
		return day, cutoff, false
	}
	return day, today.Add(time.Duration(hm.Hour())*time.Hour + time.Duration(hm.Minute())*time.Minute), true
}

func (a *App) orderDueAt(ctx context.Context, now time.Time) (int, error) {
	var list []orderDue
	if err := rowsEach(ctx, a.DB, `SELECT t.id, t.branch_id, t.name, s.id, s.name, s.order_before, s.deliver_days
		FROM stock_templates t JOIN suppliers s ON s.id = t.supplier_id
			JOIN inventory_settings st ON st.branch_id = t.branch_id AND st.enabled
		WHERE t.kind = 'order' AND t.remind AND NOT t.archived AND NOT s.archived ORDER BY t.id`, nil, func(r pgx.Rows) error {
		var d orderDue
		if err := r.Scan(&d.tpl, &d.branch, &d.name, &d.supplier, &d.supName, &d.before, &d.days); err != nil {
			return err
		}
		list = append(list, d)
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	branches := map[int64]*Branch{}
	for _, d := range list {
		b := branches[d.branch]
		if b == nil {
			var err error
			if b, err = readBranch(ctx, a.DB, d.branch); err != nil {
				return n, err
			}
			branches[d.branch] = b
		}
		local := now.In(b.location())
		day, cutoff, ok := orderDueDay(d, local)
		if !ok || local.Before(cutoff.Add(-orderDueLead)) {
			continue
		}
		did, err := a.orderDueOne(ctx, d, day, cutoff, local)
		if err != nil {
			// the next templates still get their drafts this round
			log.Printf("stock order due: template %d: %v", d.tpl, err)
			errs = append(errs, err)
			continue
		}
		if did {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// orderDueOne writes the day's draft from the template, or tells the owners
// the draft has not gone once "order before" is past.
func (a *App) orderDueOne(ctx context.Context, d orderDue, day, cutoff, local time.Time) (bool, error) {
	on := day.Format(time.DateOnly)
	var docID *int64
	var told bool
	var status string
	err := a.DB.QueryRow(ctx, `SELECT x.doc_id, x.late_told, COALESCE(sd.status, '') FROM stock_template_drafts x
			LEFT JOIN stock_docs sd ON sd.id = x.doc_id
		WHERE x.template_id=$1 AND x.deliver_on=$2`, d.tpl, on).Scan(&docID, &told, &status)
	if isNoRows(err) {
		if !local.Before(cutoff) {
			// past the time to order: not written now
			return false, nil
		}
		return a.orderDueDraft(ctx, d, on, cutoff)
	}
	if err != nil || told || docID == nil || status != "draft" || local.Before(cutoff) {
		return false, err
	}
	return true, a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE stock_template_drafts SET late_told=true WHERE template_id=$1 AND deliver_on=$2 AND NOT late_told`,
			d.tpl, on)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		var kind string
		var seq int
		if err := tx.QueryRow(ctx, `SELECT kind, seq FROM stock_docs WHERE id=$1`, *docID).Scan(&kind, &seq); err != nil {
			return err
		}
		owners, err := stockPeople(ctx, tx, d.branch)
		if err != nil {
			return err
		}
		return pushStock(ctx, tx, owners, PushMessage{TitleKey: "sys.push.kc.order_late", BodyKey: "sys.push.kc.order_late_body",
			Args: []string{"no", docNo(kind, seq), "supplier", d.supName, "time", cutoff.Format("15:04")},
			Tag:  fmt.Sprintf("stock-order-due-%d", d.tpl), URL: fmt.Sprintf("/merchant/stock/buy?v=orders&order=%d", *docID)})
	})
}

// orderDueDraft claims the template's delivery day, then writes the draft
// as the books are now; nothing to order leaves the day claimed and empty.
func (a *App) orderDueDraft(ctx context.Context, d orderDue, on string, cutoff time.Time) (bool, error) {
	tag, err := a.DB.Exec(ctx, `INSERT INTO stock_template_drafts (template_id, deliver_on) VALUES ($1, $2) ON CONFLICT DO NOTHING`, d.tpl, on)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	// anything failing before the draft is written lets the day go, to be
	// tried again on the next round; a claim left behind kept the day
	// without a draft for good (review 5b80f72 B07-11)
	written := false
	defer func() {
		if !written {
			_, _ = a.DB.Exec(context.WithoutCancel(ctx), `DELETE FROM stock_template_drafts WHERE template_id=$1 AND deliver_on=$2 AND doc_id IS NULL`, d.tpl, on)
		}
	}()
	t, err := stockTemplate(ctx, a.DB, nil, d.branch, d.tpl, false)
	if err != nil {
		return false, err
	}
	f := &TemplateFill{TemplateID: &t.ID, Kind: t.Kind, SupplierID: t.SupplierID, Lines: []FillLine{}}
	for _, l := range t.Lines {
		if !l.Off {
			f.Lines = append(f.Lines, FillLine{StockItemID: l.StockItemID, UnitID: l.UnitID, How: l.How, UnitQty: l.UnitQty})
		}
	}
	if err := fillLines(ctx, a.DB, d.branch, f); err != nil {
		return false, err
	}
	in := OrderInput{SupplierID: d.supplier, DeliverOn: on, TemplateID: &t.ID}
	for _, l := range f.Lines {
		if l.UnitQty != nil && *l.UnitQty > 0 {
			in.Lines = append(in.Lines, OrderLineInput{StockItemID: l.StockItemID, UnitID: l.UnitID, UnitQty: *l.UnitQty})
		}
	}
	if len(in.Lines) == 0 {
		written = true // nothing to order: the day stays claimed and empty
		return false, nil
	}
	doc, err := a.SaveOrder(ctx, nil, d.branch, 0, in, Actor{})
	if err != nil {
		return false, err
	}
	written = true
	return true, a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE stock_template_drafts SET doc_id=$3 WHERE template_id=$1 AND deliver_on=$2`, d.tpl, on, doc.ID); err != nil {
			return err
		}
		people, err := stockPeople(ctx, tx, d.branch, PermInventoryPurchase)
		if err != nil {
			return err
		}
		return pushStock(ctx, tx, people, PushMessage{TitleKey: "sys.push.kc.order_due", BodyKey: "sys.push.kc.order_due_body",
			Args: []string{"no", doc.No, "supplier", d.supName, "name", d.name, "time", cutoff.Format("15:04")},
			Tag:  fmt.Sprintf("stock-order-due-%d", d.tpl), URL: fmt.Sprintf("/merchant/stock/buy?v=orders&order=%d", doc.ID)})
	})
}

// OrderDue is a draft written from a template for the next delivery day
// that has not gone yet: shown at the top of 进货.
type OrderDue struct {
	DocID     int64  `json:"doc_id"`
	No        string `json:"no"`
	Template  string `json:"template"`
	Supplier  string `json:"supplier"`
	DeliverOn string `json:"deliver_on"`
	Before    string `json:"before"`
}

// OrderDues lists the store's drafts from templates not sent yet whose
// delivery day has not come.
func (a *App) OrderDues(ctx context.Context, branchID int64, now time.Time) ([]OrderDue, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	today := now.In(b.location()).Format(time.DateOnly)
	out := []OrderDue{}
	err = rowsEach(ctx, a.DB, `SELECT d.id, d.kind, d.seq, t.name, COALESCE(s.name, d.supplier_name), x.deliver_on::text,
			COALESCE(NULLIF(s.order_before, ''), $3)
		FROM stock_template_drafts x JOIN stock_templates t ON t.id = x.template_id JOIN stock_docs d ON d.id = x.doc_id
			LEFT JOIN suppliers s ON s.id = d.supplier_id
		WHERE t.branch_id=$1 AND d.status='draft' AND x.deliver_on > $2::date ORDER BY x.deliver_on, d.id`,
		[]any{branchID, today, orderDueBefore}, func(r pgx.Rows) error {
			var x OrderDue
			var kind string
			var seq int
			if err := r.Scan(&x.DocID, &kind, &seq, &x.Template, &x.Supplier, &x.DeliverOn, &x.Before); err != nil {
				return err
			}
			x.No = docNo(kind, seq)
			out = append(out, x)
			return nil
		})
	return out, err
}
