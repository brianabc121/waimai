package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The rest of 怎么建 (docs/INVENTORY_FORM_DESIGN.md §13.4) and 几家店
// (§13.7): the store is told once when it writes the same document again and
// again (存成模板？ on 库存 → 模板), and a template is copied to the other
// stores of the merchant in one go.

// suggestWeeks, suggestDocs, suggestSame: the same kind of document to the
// same one, suggestDocs times in the last suggestWeeks weeks, each with at
// least suggestSame of its stock items the same (of the two together).
const (
	suggestWeeks = 4
	suggestDocs  = 3
	suggestSame  = 0.8
)

var errTemplateExists = Err(http.StatusConflict, "TEMPLATE_EXISTS", "the store already has a template of this kind by this name")

// TemplateSuggestion is a document written again and again: who it is for,
// how often, and a template made of the latest (as 照上次 would fill it).
type TemplateSuggestion struct {
	Kind         string     `json:"kind"`
	Target       string     `json:"target"`
	SupplierID   *int64     `json:"supplier_id"`
	SupplierName string     `json:"supplier_name"`
	OtherBranch  *int64     `json:"other_branch"`
	OtherName    string     `json:"other_name"`
	ReasonID     *int64     `json:"reason_id"`
	Docs         int        `json:"docs"`
	Last         time.Time  `json:"last"`
	Lines        []FillLine `json:"lines"`
}

// tplTarget is who a document or a template of a kind is for, as one key:
// the supplier (or the name goods came from), the other store, the reason.
func tplTarget(kind string, sup *int64, supName string, other, reason *int64) string {
	switch kind {
	case "order", "receive":
		if sup != nil {
			return fmt.Sprintf("s:%d", *sup)
		}
		return "n:" + strings.ToLower(strings.TrimSpace(supName))
	case "transfer":
		if other != nil {
			return fmt.Sprintf("b:%d", *other)
		}
		return "b:0"
	}
	if reason != nil {
		return fmt.Sprintf("r:%d", *reason)
	}
	return "r:0"
}

// sameItems is how much two documents have the same stock items: those in
// both of all in either.
func sameItems(a, b []int64) float64 {
	in := map[int64]bool{}
	for _, x := range a {
		in[x] = true
	}
	both, all := 0, len(in)
	for _, x := range b {
		if in[x] {
			both++
			delete(in, x)
		} else {
			all++
		}
	}
	if all == 0 {
		return 0
	}
	return float64(both) / float64(all)
}

// TemplateSuggestions lists the documents the store writes again and again
// that no template is for yet (§13.4): those u keeps templates of, not
// turned down. The documents are as 照上次 reads them.
func (a *App) TemplateSuggestions(ctx context.Context, u *User, branchID int64, now time.Time) ([]TemplateSuggestion, error) {
	out := []TemplateSuggestion{}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil || !set.Enabled {
		return out, err
	}
	// the templates there are, and what was turned down
	have := map[string]bool{}
	if err := rowsEach(ctx, a.DB, `SELECT t.kind, t.supplier_id, t.supplier_name, t.other_branch, t.reason_id FROM stock_templates t
		WHERE NOT t.archived AND `+tplAt("$1", false), []any{branchID}, func(r pgx.Rows) error {
		var kind, name string
		var sup, other, reason *int64
		if err := r.Scan(&kind, &sup, &name, &other, &reason); err != nil {
			return err
		}
		have[kind+"|"+tplTarget(kind, sup, name, other, reason)] = true
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT kind, target FROM stock_template_dismissals WHERE branch_id=$1`, []any{branchID}, func(r pgx.Rows) error {
		var kind, target string
		if err := r.Scan(&kind, &target); err != nil {
			return err
		}
		have[kind+"|"+target] = true
		return nil
	}); err != nil {
		return nil, err
	}
	type doc struct {
		id         int64
		kind       string
		sup        *int64
		supName    string
		other      *int64
		otherName  string
		reason     *int64
		at         time.Time
		items      []int64
		targetName string
	}
	groups := map[string][]doc{}
	var order []string
	err = rowsEach(ctx, a.DB, `SELECT d.id, d.kind, d.supplier_id, COALESCE(s.name, d.supplier_name), d.other_branch, COALESCE(b.name, ''),
			d.reason_id, d.created_at, array_agg(DISTINCT l.stock_item_id)
		FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id AND l.unit_qty > 0 AND l.sub_for IS NULL
			LEFT JOIN suppliers s ON s.id = d.supplier_id LEFT JOIN branches b ON b.id = d.other_branch
		WHERE d.branch_id=$1 AND d.created_at >= $2 AND d.kind IN ('order', 'receive', 'transfer', 'waste')
			AND CASE d.kind
				WHEN 'receive' THEN d.status = 'posted' AND d.order_id IS NULL AND d.staff_request_id IS NULL
				WHEN 'waste' THEN d.status IN ('waiting', 'posted') AND d.item_id IS NULL
				ELSE d.status <> 'voided' END
		GROUP BY d.id, s.name, b.name ORDER BY d.created_at DESC, d.id DESC`,
		[]any{branchID, now.AddDate(0, 0, -7*suggestWeeks)}, func(r pgx.Rows) error {
			var d doc
			if err := r.Scan(&d.id, &d.kind, &d.sup, &d.supName, &d.other, &d.otherName, &d.reason, &d.at, &d.items); err != nil {
				return err
			}
			if !mayEditTemplate(u, branchID, d.kind) {
				return nil
			}
			k := d.kind + "|" + tplTarget(d.kind, d.sup, d.supName, d.other, d.reason)
			if have[k] {
				return nil
			}
			if _, ok := groups[k]; !ok {
				order = append(order, k)
			}
			groups[k] = append(groups[k], d)
			return nil
		})
	if err != nil {
		return nil, err
	}
	for _, k := range order {
		docs := groups[k]
		if len(docs) < suggestDocs {
			continue
		}
		latest := docs[0]
		n := 0
		for _, d := range docs {
			if sameItems(latest.items, d.items) >= suggestSame {
				n++
			}
		}
		if n < suggestDocs {
			continue
		}
		s := TemplateSuggestion{Kind: latest.kind, Target: k[len(latest.kind)+1:], SupplierID: latest.sup, OtherBranch: latest.other,
			OtherName: latest.otherName, ReasonID: latest.reason, Docs: n, Last: latest.at}
		if latest.kind == "order" || latest.kind == "receive" {
			s.SupplierName = latest.supName
		}
		f := &TemplateFill{Kind: latest.kind, Lines: []FillLine{}}
		if err := docFill(ctx, a.DB, branchID, latest.id, f); err != nil {
			return nil, err
		}
		for _, l := range f.Lines {
			if !l.Off {
				s.Lines = append(s.Lines, l)
			}
		}
		if len(s.Lines) == 0 {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

// DismissTemplateSuggestion: 不用 — the store is not asked again about
// this kind of document to this one.
func (a *App) DismissTemplateSuggestion(ctx context.Context, u *User, branchID int64, kind, target string) error {
	// 80 characters, as the table keeps (review 5b80f72 B07-14: bytes, so a
	// supplier of 27 Chinese characters could never be dismissed)
	if !templateKind(kind) || target == "" || utf8.RuneCountInString(target) > 80 {
		return ErrValidation("no such suggestion")
	}
	if !mayEditTemplate(u, branchID, kind) {
		return errTemplatePerm
	}
	var by *int64
	if u != nil && u.ID != 0 {
		by = &u.ID
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO stock_template_dismissals (branch_id, kind, target, dismissed_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, branchID, kind, target, by)
	return err
}

// docFill fills a template of a document as it was (照上次): the same stock
// items and numbers; an order or a transfer up to the usual
// level where one is set (at the other store for a transfer); a write-off
// blank, to be written each time.
func docFill(ctx context.Context, q Querier, branchID, docID int64, f *TemplateFill) error {
	again := f.Kind == "order" || f.Kind == "transfer"
	at := branchID
	if f.Kind == "transfer" && f.OtherBranch != nil {
		at = *f.OtherBranch
	}
	var pars map[int64]bool
	if again {
		var err error
		if pars, err = parsAt(ctx, q, at); err != nil {
			return err
		}
	}
	seen := map[int64]bool{}
	return rowsEach(ctx, q, `SELECT l.stock_item_id, l.unit_id, l.unit_qty, s.archived FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id
		WHERE l.doc_id=$1 AND l.unit_qty > 0 AND l.sub_for IS NULL ORDER BY l.sort, l.id`, []any{docID}, func(r pgx.Rows) error {
		var l FillLine
		var n int64
		if err := r.Scan(&l.StockItemID, &l.UnitID, &n, &l.Off); err != nil {
			return err
		}
		if seen[l.StockItemID] {
			return nil
		}
		seen[l.StockItemID] = true
		switch {
		case again && pars[l.StockItemID]:
			l.How = "par"
		case f.Kind == "waste" && f.From == "":
			l.How = "blank"
		default:
			l.How, l.UnitQty = "fixed", &n
		}
		f.Lines = append(f.Lines, l)
		return nil
	})
}

// parsAt: the stock items a store keeps a usual level of.
func parsAt(ctx context.Context, q Querier, branchID int64) (map[int64]bool, error) {
	pars := map[int64]bool{}
	err := rowsEach(ctx, q, `SELECT stock_item_id FROM stock_levels WHERE branch_id=$1 AND (par_qty IS NOT NULL OR par_days IS NOT NULL)`,
		[]any{branchID}, func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			pars[id] = true
			return err
		})
	return pars, err
}

// TemplateCopy is how copying a template to one store went: the copy, or
// why not (the store has one by that name, it is the other store itself,
// it has not turned stock on, u does not keep its templates).
type TemplateCopy struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	ID       int64  `json:"id,omitempty"`
	Code     string `json:"code,omitempty"`
	// lines filled up to the usual level there that the store keeps none
	// of: left blank there
	Blank int `json:"blank,omitempty"`
}

// CopyStockTemplate copies a template to other stores of the merchant
// (复制到别的店, §13.7): the same stock items, units, ways and numbers;
// up to the usual level is that store's (blank where it keeps none). Each
// store is done on its own.
func (a *App) CopyStockTemplate(ctx context.Context, u *User, branchID, id int64, to []int64, actor Actor) ([]TemplateCopy, error) {
	if len(to) == 0 || len(to) > 200 {
		return nil, ErrValidation("choose the stores")
	}
	t, err := stockTemplate(ctx, a.DB, u, branchID, id, true)
	if err != nil {
		return nil, err
	}
	if !mayEditTemplate(u, branchID, t.Kind) {
		return nil, errTemplatePerm
	}
	stores, err := otherStores(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	// a head office's template is copied to the store itself too (复制一份)
	if t.HQ {
		var name string
		if err := a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, branchID).Scan(&name); err != nil {
			return nil, err
		}
		names[branchID] = name
	}
	for _, s := range stores {
		names[s.ID] = s.Name
	}
	out := []TemplateCopy{}
	seen := map[int64]bool{}
	for _, b := range to {
		if b == branchID && !t.HQ || seen[b] {
			continue
		}
		seen[b] = true
		name, ok := names[b]
		if !ok {
			return nil, ErrValidation("no such store of the merchant")
		}
		c := TemplateCopy{BranchID: b, Name: name}
		var exists bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_templates WHERE branch_id=$1 AND kind=$2 AND name=$3 AND NOT archived)`,
			b, t.Kind, t.Name).Scan(&exists); err != nil {
			return nil, err
		}
		if exists {
			c.Code = errTemplateExists.Code
			out = append(out, c)
			continue
		}
		at := b
		if t.Kind == "transfer" && t.OtherBranch != nil {
			at = *t.OtherBranch
		}
		pars, err := parsAt(ctx, a.DB, at)
		if err != nil {
			return nil, err
		}
		in := StockTemplateInput{Kind: t.Kind, Name: t.Name, SupplierID: t.SupplierID, OtherBranch: t.OtherBranch, ReasonID: t.ReasonID}
		if t.SupplierID == nil {
			in.SupplierName = t.SupplierName
		}
		if t.Kind == "order" {
			in.Remind = &t.Remind
		}
		for _, l := range t.Lines {
			if l.Off {
				continue
			}
			x := StockTemplateLineInput{StockItemID: l.StockItemID, UnitID: l.UnitID, How: l.How, UnitQty: l.UnitQty}
			if l.How == "par" && !pars[l.StockItemID] {
				x.How, c.Blank = "blank", c.Blank+1
			}
			in.Lines = append(in.Lines, x)
		}
		if len(in.Lines) == 0 {
			return nil, ErrValidation("every stock item of the template is no longer used")
		}
		saved, err := a.SaveStockTemplate(ctx, u, b, 0, in, actor)
		if e, isErr := err.(*Error); isErr && e.Status < 500 {
			c.Code, c.Blank = e.Code, 0
			out = append(out, c)
			continue
		} else if err != nil {
			return nil, err
		}
		c.ID = saved.ID
		out = append(out, c)
	}
	return out, nil
}
