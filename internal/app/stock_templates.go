package app

// Templates of the documents a store writes again and again (出入库模板,
// docs/INVENTORY_FORM_DESIGN.md §13, Q16–Q23): an order to one supplier,
// goods in without an order, a request of or a transfer to another store, a
// write-off. A template keeps who it is for, the stock items in their order
// and unit and how many each starts with: up to the usual level (补到标准量:
// the level less the book less what is on the way, rounded up in the line's
// unit), so many every time (固定数), or blank (空着每次填). It keeps no
// price (Q22) and a document made from it keeps nothing of it but its id:
// the document goes the usual way, with the usual rules (the price of goods
// in, KC16). 照上次 (Q19) starts a document from the last one of its kind
// in the same way, keeping nothing.

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

const templateLinesMax = 100

var (
	errTemplatePar  = Err(http.StatusUnprocessableEntity, "TEMPLATE_PAR", "the stock item has no usual level: set one, or fill a fixed number")
	errTemplatePerm = Err(http.StatusForbidden, "FORBIDDEN", "templates are kept by who manages the stock (and buys, for orders)")
)

// templateKind says what a kind of template is.
func templateKind(k string) bool {
	switch k {
	case "order", "receive", "request", "transfer", "waste":
		return true
	}
	return false
}

// mayUseTemplate says whether u writes documents of a kind of template: an
// order who buys, a request or a transfer who manages the stock, goods in
// and a write-off who does the store's daily stock (on the workbench too).
func mayUseTemplate(u *User, branchID int64, kind string) bool {
	if u == nil {
		return true
	}
	if u.Entry == EntryWork {
		return (kind == "receive" || kind == "waste") && u.StockCan(branchID, kind)
	}
	switch kind {
	case "order":
		return u.Can(branchID, PermInventoryPurchase)
	case "request", "transfer":
		return u.Can(branchID, PermInventoryManage)
	}
	return u.Can(branchID, PermInventoryDaily) || u.Can(branchID, PermInventoryManage)
}

// mayEditTemplate says whether u keeps a kind of template (Q23): who manages
// the stock, and buys for an order; never on the workbench.
func mayEditTemplate(u *User, branchID int64, kind string) bool {
	if u == nil {
		return true
	}
	if u.Entry == EntryWork || !u.Can(branchID, PermInventoryManage) {
		return false
	}
	return kind != "order" || u.Can(branchID, PermInventoryPurchase)
}

// StockTemplateLine is a stock item of a template: its unit, how many a
// document starts with.
type StockTemplateLine struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	UnitID      *int64 `json:"unit_id"`
	UnitName    string `json:"unit_name"`
	Factor      int64  `json:"factor"`
	// par, fixed (UnitQty, thousandths of the unit) or blank
	How     string `json:"how"`
	UnitQty *int64 `json:"unit_qty"`
	// the stock item is not used any more (停用): left out of a document
	Off bool `json:"off,omitempty"`
}

// StockTemplate is a document kept to be written again (§13.1).
type StockTemplate struct {
	ID           int64               `json:"id"`
	Kind         string              `json:"kind"`
	Name         string              `json:"name"`
	SupplierID   *int64              `json:"supplier_id"`
	SupplierName string              `json:"supplier_name"`
	OtherBranch  *int64              `json:"other_branch"`
	OtherName    string              `json:"other_name"`
	ReasonID     *int64              `json:"reason_id"`
	Uses         int                 `json:"uses"`
	UsedAt       *time.Time          `json:"used_at"`
	UpdatedAt    time.Time           `json:"updated_at"`
	Lines        []StockTemplateLine `json:"lines"`
	// an order's: a draft from it on the supplier's order day (§13.6)
	Remind bool `json:"remind"`
	// the head office's (总部模板, §13.7): the stores it is for; Here says
	// this store has it (listed to who keeps them when it has not)
	HQ    bool           `json:"hq,omitempty"`
	Scope *TemplateScope `json:"scope,omitempty"`
	Here  bool           `json:"here"`
	// u may change it (a head office's: its boss and administrators)
	Edit bool `json:"edit"`
}

type StockTemplateLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	How         string `json:"how"`
	UnitQty     *int64 `json:"unit_qty"`
}

type StockTemplateInput struct {
	Kind         string                   `json:"kind"`
	Name         string                   `json:"name"`
	SupplierID   *int64                   `json:"supplier_id"`
	SupplierName string                   `json:"supplier_name"`
	OtherBranch  *int64                   `json:"other_branch"`
	ReasonID     *int64                   `json:"reason_id"`
	Lines        []StockTemplateLineInput `json:"lines"`
	// an order's 到订货日提醒; nil keeps it as it is
	Remind *bool `json:"remind"`
	// a new head office's template, the stores it is for; a head office's
	// changed: nil keeps them as they are
	HQ *TemplateScope `json:"hq"`
}

// TemplateFill is a document started from a template, or from the last
// one of its kind (照上次): who it is for and its lines, each with how many
// it starts with (nil: to be written).
type TemplateFill struct {
	TemplateID   *int64 `json:"template_id"`
	Kind         string `json:"kind"`
	SupplierID   *int64 `json:"supplier_id"`
	SupplierName string `json:"supplier_name"`
	OtherBranch  *int64 `json:"other_branch"`
	ReasonID     *int64 `json:"reason_id"`
	// the last document it was taken from (照上次)
	From  string     `json:"from,omitempty"`
	Lines []FillLine `json:"lines"`
}

type FillLine struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	How         string `json:"how"`
	UnitQty     *int64 `json:"unit_qty"`
	Off         bool   `json:"off,omitempty"`
}

// parTarget is a stock item's usual level at a store (标准量): so much, or
// so many days of its use; not set, or so many days of a use not known yet.
func parTarget(l *StockLevel) (int64, bool) {
	switch {
	case l == nil:
	case l.ParQty != nil:
		return *l.ParQty, true
	case l.ParDays != nil && l.DailyUse != nil:
		return int64(*l.ParDays) * *l.DailyUse, true
	}
	return 0, false
}

// fillUp is what fills a book up to target with what is on the way, in
// whole units of factor (the unit's thousandths of the base unit), rounded
// up (4.5 袋 → 5 袋), as thousandths of the unit; 0 when it is enough. The
// same reckoning as the order suggested (OrderSuggest) and F7's 按标准量补齐.
func fillUp(target, book, transit, factor int64) int64 {
	need := target - book - transit
	if need <= 0 || factor <= 0 {
		return 0
	}
	return (need + factor - 1) / factor * stock.Milli
}

// StockTemplates lists the templates of a kind (all kinds: "") the store
// has that u writes documents of, the last used first: its own and the head
// office's for it. With all, who keeps the head office's templates sees all
// of them (库存 → 模板).
func (a *App) StockTemplates(ctx context.Context, u *User, branchID int64, kind string, all bool) ([]StockTemplate, error) {
	if kind != "" && !templateKind(kind) {
		return nil, ErrValidation("no such kind of template")
	}
	return stockTemplates(ctx, a.DB, u, branchID, kind, 0, all)
}

func stockTemplates(ctx context.Context, q Querier, u *User, branchID int64, kind string, id int64, all bool) ([]StockTemplate, error) {
	out := []StockTemplate{}
	byID := map[int64]int{}
	var ids []int64
	mid, err := merchantOfBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	hq := hqTemplater(u, mid)
	err = rowsEach(ctx, q, `SELECT t.id, t.kind, t.name, t.supplier_id, COALESCE(s.name, t.supplier_name), t.other_branch, COALESCE(b.name, ''),
		t.reason_id, t.uses, t.used_at, t.updated_at, t.remind, t.hq_merchant_id IS NOT NULL, t.scope_all, t.scope_groups, t.scope_branches,
		COALESCE(`+tplAt("$1", true)+`, false)
		FROM stock_templates t LEFT JOIN suppliers s ON s.id = t.supplier_id LEFT JOIN branches b ON b.id = t.other_branch
		WHERE NOT t.archived AND ($2 = '' OR t.kind = $2) AND ($3 = 0 OR t.id = $3)
			AND (`+tplAt("$1", true)+` OR $4 AND t.hq_merchant_id = $5)
		ORDER BY t.used_at DESC NULLS LAST, t.id`, []any{branchID, kind, id, all && hq, mid}, func(r pgx.Rows) error {
		var t StockTemplate
		var sc TemplateScope
		if err := r.Scan(&t.ID, &t.Kind, &t.Name, &t.SupplierID, &t.SupplierName, &t.OtherBranch, &t.OtherName, &t.ReasonID,
			&t.Uses, &t.UsedAt, &t.UpdatedAt, &t.Remind, &t.HQ, &sc.All, &sc.Groups, &sc.Branches, &t.Here); err != nil {
			return err
		}
		if !mayUseTemplate(u, branchID, t.Kind) {
			return nil
		}
		t.Edit = mayEditTemplate(u, branchID, t.Kind) && (!t.HQ || hq)
		if t.HQ {
			t.Scope = &sc
		}
		t.Lines = []StockTemplateLine{}
		byID[t.ID] = len(out)
		ids = append(ids, t.ID)
		out = append(out, t)
		return nil
	})
	if err != nil || len(ids) == 0 {
		return out, err
	}
	err = rowsEach(ctx, q, `SELECT l.template_id, l.stock_item_id, s.name, s.unit, l.unit_id, COALESCE(n.name, ''), COALESCE(n.factor, 1000),
		l.how, l.unit_qty, s.archived
		FROM stock_template_lines l JOIN stock_items s ON s.id = l.stock_item_id LEFT JOIN stock_units n ON n.id = l.unit_id
		WHERE l.template_id = ANY($1) ORDER BY l.template_id, l.sort, l.id`, []any{ids}, func(r pgx.Rows) error {
		var tid int64
		var l StockTemplateLine
		if err := r.Scan(&tid, &l.StockItemID, &l.Name, &l.Unit, &l.UnitID, &l.UnitName, &l.Factor, &l.How, &l.UnitQty, &l.Off); err != nil {
			return err
		}
		if l.UnitID == nil {
			l.UnitName = l.Unit
		}
		t := &out[byID[tid]]
		t.Lines = append(t.Lines, l)
		return nil
	})
	return out, err
}

// stockTemplate reads one template of the store that u may use; with all,
// any of the head office's to who keeps them.
func stockTemplate(ctx context.Context, q Querier, u *User, branchID, id int64, all bool) (*StockTemplate, error) {
	list, err := stockTemplates(ctx, q, u, branchID, "", id, all)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// SaveStockTemplate writes a template (a new one when id is 0): who keeps
// the stock, and buys for an order. Its kind stays what it was made as.
func (a *App) SaveStockTemplate(ctx context.Context, u *User, branchID, id int64, in StockTemplateInput, actor Actor) (*StockTemplate, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.SupplierName = strings.TrimSpace(in.SupplierName)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 40 {
		return nil, ErrValidation("a template's name is 1 to 40 characters")
	}
	if utf8.RuneCountInString(in.SupplierName) > 60 {
		return nil, ErrValidation("where it comes from is up to 60 characters")
	}
	if len(in.Lines) == 0 || len(in.Lines) > templateLinesMax {
		return nil, ErrValidation("a template has 1 to 100 lines")
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, errNoInventory
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	hq := id == 0 && in.HQ != nil
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			var kind string
			err := tx.QueryRow(ctx, `SELECT kind, hq_merchant_id IS NOT NULL FROM stock_templates
				WHERE id=$1 AND (branch_id=$2 OR hq_merchant_id=$3) AND NOT archived FOR UPDATE`, id, branchID, mid).Scan(&kind, &hq)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			in.Kind = kind
		}
		if !templateKind(in.Kind) {
			return ErrValidation("no such kind of template")
		}
		if !mayEditTemplate(u, branchID, in.Kind) {
			return errTemplatePerm
		}
		// the head office's: its boss and administrators, for the stores chosen; no reminding
		if hq {
			if !hqTemplater(u, mid) {
				return errHQStockTemplate
			}
			if in.HQ != nil {
				if err := cleanScope(ctx, tx, mid, in.HQ); err != nil {
					return err
				}
			}
			in.Remind = nil
		} else {
			in.HQ = nil
		}
		if in.Kind == "waste" && len(in.Lines) > wasteLinesMax {
			return ErrValidation("a write-off's template has up to 20 lines")
		}
		// who it is for
		var sup *Supplier
		switch in.Kind {
		case "order", "receive":
			if in.SupplierID != nil {
				s, err := supplierOf(ctx, tx, branchID, *in.SupplierID)
				if err != nil {
					return err
				}
				sup, in.SupplierName = s, ""
			} else if in.Kind == "order" {
				return ErrValidation("an order's template is for a supplier")
			}
			in.OtherBranch, in.ReasonID = nil, nil
		case "request", "transfer":
			if in.OtherBranch == nil {
				return ErrValidation("choose the other store")
			}
			// the head office's: asking of or sending to any store but itself
			if hq && *in.OtherBranch == branchID {
				var on bool
				if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM inventory_settings WHERE branch_id=$1), false)`, branchID).Scan(&on); err != nil {
					return err
				}
				if !on {
					return errNoInventory
				}
			} else if err := sameMerchantStore(ctx, tx, branchID, *in.OtherBranch); err != nil {
				return err
			}
			in.SupplierID, in.SupplierName, in.ReasonID = nil, "", nil
		case "waste":
			if in.ReasonID != nil {
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM waste_reasons WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
					*in.ReasonID, mid).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return ErrValidation("no such reason")
				}
			}
			in.SupplierID, in.SupplierName, in.OtherBranch = nil, "", nil
		}
		if in.Kind != "order" {
			in.Remind = nil
		}
		// the levels the usual level is of: the other store's for a transfer
		at := branchID
		if in.Kind == "transfer" {
			at = *in.OtherBranch
		}
		ids := make([]int64, 0, len(in.Lines))
		seen := map[int64]bool{}
		for _, l := range in.Lines {
			if seen[l.StockItemID] {
				return ErrValidation("each stock item once")
			}
			seen[l.StockItemID] = true
			ids = append(ids, l.StockItemID)
		}
		items, err := stockItems(ctx, tx, at, ids, false)
		if err != nil {
			return err
		}
		byItem := map[int64]*StockItem{}
		for i := range items {
			byItem[items[i].ID] = &items[i]
		}
		for i, l := range in.Lines {
			it := byItem[l.StockItemID]
			if it == nil || it.Archived {
				return atLine(ErrValidation("no such stock item"), i)
			}
			if (in.Kind == "request" || in.Kind == "transfer") && (it.ForItem != nil || it.Class == "semi" && it.SemiMode == "expand") {
				return atLine(ErrValidation("a stock item without a book of its own is not sent between stores"), i)
			}
			if l.UnitID != nil {
				found := false
				for _, x := range it.Units {
					found = found || x.ID == *l.UnitID
				}
				if !found {
					return atLine(ErrValidation("no such unit of the stock item"), i)
				}
			}
			switch l.How {
			case "par":
				if in.Kind == "waste" {
					return atLine(ErrValidation("a write-off is not filled up to a level"), i)
				}
				// the head office's: each store's own level (blank where it keeps none)
				if !hq && (it.Level == nil || it.Level.ParQty == nil && it.Level.ParDays == nil) {
					return atLine(errTemplatePar, i)
				}
				in.Lines[i].UnitQty = nil
			case "fixed":
				if l.UnitQty == nil || *l.UnitQty <= 0 || *l.UnitQty > stockQtyMax {
					return atLine(ErrValidation("a fixed number is more than 0"), i)
				}
			case "blank":
				in.Lines[i].UnitQty = nil
			default:
				return atLine(ErrValidation("how many: par, fixed or blank"), i)
			}
		}
		var supID *int64
		if sup != nil {
			supID = &sup.ID
		}
		if id == 0 {
			owner, hqm, sc := &branchID, (*int64)(nil), TemplateScope{Groups: []int64{}, Branches: []int64{}}
			if hq {
				owner, hqm, sc = nil, &mid, *in.HQ
			}
			if err := tx.QueryRow(ctx, `INSERT INTO stock_templates (branch_id, kind, name, supplier_id, supplier_name, other_branch, reason_id, created_by,
				remind, hq_merchant_id, scope_all, scope_groups, scope_branches) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,COALESCE($9, false),$10,$11,$12,$13)
				RETURNING id`, owner, in.Kind, in.Name, supID, in.SupplierName, in.OtherBranch, in.ReasonID, nullID(actor.ID), in.Remind,
				hqm, sc.All, sc.Groups, sc.Branches).Scan(&id); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE stock_templates SET name=$2, supplier_id=$3, supplier_name=$4, other_branch=$5, reason_id=$6,
				remind=COALESCE($7, remind), updated_at=now() WHERE id=$1`, id, in.Name, supID, in.SupplierName, in.OtherBranch, in.ReasonID,
				in.Remind); err != nil {
				return err
			}
			if in.HQ != nil {
				if _, err := tx.Exec(ctx, `UPDATE stock_templates SET scope_all=$2, scope_groups=$3, scope_branches=$4 WHERE id=$1`,
					id, in.HQ.All, in.HQ.Groups, in.HQ.Branches); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM stock_template_lines WHERE template_id=$1`, id); err != nil {
				return err
			}
		}
		for i, l := range in.Lines {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_template_lines (template_id, stock_item_id, unit_id, how, unit_qty, sort)
				VALUES ($1,$2,$3,$4,$5,$6)`, id, l.StockItemID, l.UnitID, l.How, l.UnitQty, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return stockTemplate(ctx, a.DB, u, branchID, id, true)
}

// ArchiveStockTemplate takes a template away; the documents made from it
// keep its id.
func (a *App) ArchiveStockTemplate(ctx context.Context, u *User, branchID, id int64) error {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	var kind string
	var hq bool
	err = a.DB.QueryRow(ctx, `SELECT kind, hq_merchant_id IS NOT NULL FROM stock_templates WHERE id=$1 AND (branch_id=$2 OR hq_merchant_id=$3)
		AND NOT archived`, id, branchID, mid).Scan(&kind, &hq)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if !mayEditTemplate(u, branchID, kind) {
		return errTemplatePerm
	}
	if hq && !hqTemplater(u, mid) {
		return errHQStockTemplate
	}
	_, err = a.DB.Exec(ctx, `UPDATE stock_templates SET archived=true, updated_at=now() WHERE id=$1`, id)
	return err
}

// FillStockTemplate is a new document of a template, as the books are now
// (§13.3): up to the usual level, so many, or blank; a stock item not used
// any more left blank and marked.
func (a *App) FillStockTemplate(ctx context.Context, u *User, branchID, id int64) (*TemplateFill, error) {
	t, err := stockTemplate(ctx, a.DB, u, branchID, id, false)
	if err != nil {
		return nil, err
	}
	f := &TemplateFill{TemplateID: &t.ID, Kind: t.Kind, SupplierID: t.SupplierID, OtherBranch: t.OtherBranch, ReasonID: t.ReasonID, Lines: []FillLine{}}
	if t.SupplierID == nil {
		f.SupplierName = t.SupplierName
	}
	for _, l := range t.Lines {
		f.Lines = append(f.Lines, FillLine{StockItemID: l.StockItemID, UnitID: l.UnitID, How: l.How, UnitQty: l.UnitQty, Off: l.Off})
	}
	if err := fillLines(ctx, a.DB, branchID, f); err != nil {
		return nil, err
	}
	return f, nil
}

// fillLines works out the lines filled up to the usual level: at this
// store, at the other store for a transfer; an order at least the
// supplier's least of the unit it sells in.
func fillLines(ctx context.Context, q Querier, branchID int64, f *TemplateFill) error {
	var ids []int64
	for _, l := range f.Lines {
		if l.How == "par" {
			ids = append(ids, l.StockItemID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	at := branchID
	if f.Kind == "transfer" && f.OtherBranch != nil {
		at = *f.OtherBranch
	}
	items, err := stockItems(ctx, q, at, ids, false)
	if err != nil {
		return err
	}
	byItem := map[int64]*StockItem{}
	for i := range items {
		byItem[items[i].ID] = &items[i]
	}
	transit, err := onTheWay(ctx, q, at)
	if err != nil {
		return err
	}
	least := map[int64]SupplierItem{}
	if f.Kind == "order" && f.SupplierID != nil {
		if s, err := supplierOf(ctx, q, branchID, *f.SupplierID); err == nil {
			for _, x := range s.Items {
				least[x.StockItemID] = x
			}
		}
	}
	for i := range f.Lines {
		l := &f.Lines[i]
		if l.How != "par" {
			continue
		}
		it := byItem[l.StockItemID]
		if it == nil || l.Off {
			continue
		}
		target, ok := parTarget(it.Level)
		if !ok {
			// days of a use not known yet: written by hand
			continue
		}
		factor := int64(stock.Milli)
		if l.UnitID != nil {
			for _, x := range it.Units {
				if x.ID == *l.UnitID {
					factor = x.Factor
				}
			}
		}
		n := fillUp(target, it.Level.Qty, transit[l.StockItemID], factor)
		if s, ok := least[l.StockItemID]; ok && n > 0 && s.MinQty > n && sameUnit(s.UnitID, l.UnitID) {
			n = s.MinQty
		}
		l.UnitQty = &n
	}
	return nil
}

// atLine says which line an error is of.
func atLine(e *Error, i int) *Error {
	return ErrD(e.Status, e.Code, e.Message, map[string]int{"line": i})
}

func sameUnit(a, b *int64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// LastStockDoc starts a document from the last one of its kind (照上次,
// Q19): an order or goods in from that supplier (or that name), a request
// of or a transfer to that store, the person's own last write-off of stock
// items; the store's last of the kind when none is named. An order, a
// request or a transfer is filled up to the usual level again where one is
// set; the rest as it was. Nothing is kept.
func (a *App) LastStockDoc(ctx context.Context, u *User, branchID int64, kind string, supplierID *int64, supplierName string, other *int64) (*TemplateFill, error) {
	if !templateKind(kind) {
		return nil, ErrValidation("no such kind of document")
	}
	if !mayUseTemplate(u, branchID, kind) {
		return nil, errTemplatePerm
	}
	var by *int64
	if kind == "waste" && u != nil {
		by = &u.ID
	}
	supplierName = strings.TrimSpace(supplierName)
	f := &TemplateFill{Kind: kind, Lines: []FillLine{}}
	var docID int64
	var seq int
	err := a.DB.QueryRow(ctx, `SELECT id, seq, supplier_id, CASE WHEN supplier_id IS NULL THEN supplier_name ELSE '' END, other_branch, reason_id
		FROM stock_docs WHERE branch_id=$1 AND kind=$2
		AND CASE kind
			WHEN 'order' THEN status <> 'voided'
			WHEN 'receive' THEN status = 'posted' AND order_id IS NULL AND staff_request_id IS NULL
			WHEN 'waste' THEN status IN ('waiting', 'posted') AND item_id IS NULL AND created_by = $6
			ELSE status <> 'voided' END
		AND ($3::bigint IS NULL OR supplier_id = $3)
		AND ($4 = '' OR supplier_id IS NULL AND supplier_name = $4)
		AND ($5::bigint IS NULL OR other_branch = $5)
		ORDER BY created_at DESC, id DESC LIMIT 1`, branchID, kind, supplierID, supplierName, other, by).
		Scan(&docID, &seq, &f.SupplierID, &f.SupplierName, &f.OtherBranch, &f.ReasonID)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	f.From = docNo(kind, seq)
	if err := docFill(ctx, a.DB, branchID, docID, f); err != nil {
		return nil, err
	}
	if err := fillLines(ctx, a.DB, branchID, f); err != nil {
		return nil, err
	}
	return f, nil
}

// useTemplate records the template a document was made from, once: how
// often it is used and when last. A template archived meanwhile still is.
func useTemplate(ctx context.Context, tx pgx.Tx, branchID, docID int64, kind string, tplID *int64, actor Actor) error {
	if tplID == nil || *tplID <= 0 {
		return nil
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT t.name FROM stock_templates t WHERE t.id=$1 AND t.kind=$3 AND `+tplAt("$2", false), *tplID, branchID, kind).Scan(&name)
	if isNoRows(err) {
		return ErrValidation("no such template")
	} else if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE stock_docs SET template_id=$1 WHERE id=$2 AND template_id IS NULL`, *tplID, docID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_templates SET uses = uses + 1, used_at = now() WHERE id=$1`, *tplID); err != nil {
		return err
	}
	// the checklist's "按模板做一张单" of this template is done (§13.6)
	var dk string
	var seq int
	if err := tx.QueryRow(ctx, `SELECT kind, seq FROM stock_docs WHERE id=$1`, docID).Scan(&dk, &seq); err != nil {
		return err
	}
	return tickStockMarks(ctx, tx, branchID, "template", name, kind, docID, docNo(dk, seq), actor)
}
