package app

// The head office's option templates (docs/CHAIN_DESIGN.md §7.6, second
// batch, second half, part two): specs, things to add and flavours written
// once at the head office, put on its goods and handed down with them. A
// store gets its own copy of each template its head office goods use, locked
// but for choices sold out (the store's, like a good sold out). A good's own
// price of a choice, or a choice left off it (单品改价, OPTION_TEMPLATE §6),
// is the head office's; the store may sell a choice at its own price only as
// the good's price rule lets it (§7.3): rule LS9 of docs/PRICING_CHECK.md
// §2.2h. Price plans do not change the price of a choice.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

var errHQTemplate = Err(http.StatusConflict, "HQ_TEMPLATE", "the template comes from the head office: only the head office changes it")

// hqTemplatePurposes are what a head office template is for: a note for the
// whole order and the item note stay each store's own.
var hqTemplatePurposes = []string{PurposeSpec, PurposeAddon, PurposeFlavor}

// loadHQTemplates reads the head office's templates that are not taken out,
// in its order, every choice included, with the goods using each.
func loadHQTemplates(ctx context.Context, q Querier, merchantID int64) ([]OptionTemplate, error) {
	out := []OptionTemplate{}
	idx := map[int64]int{}
	if err := rowsEach(ctx, q, `SELECT id, purpose, name, title, title_en, icon, min_select, max_select, allow_qty, priced, sort, timed,
			to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SSOF')
		FROM hq_option_templates WHERE merchant_id=$1 AND NOT archived ORDER BY sort, id`, []any{merchantID}, func(r pgx.Rows) error {
		t := OptionTemplate{Items: []OptionItem{}, ItemIDs: []int64{}, Modes: []string{}, MaxChars: 50}
		if err := r.Scan(&t.ID, &t.Purpose, &t.Name, &t.Title, &t.TitleEn, &t.Icon, &t.MinSelect, &t.MaxSelect, &t.AllowQty, &t.Priced,
			&t.Sort, &t.Timed, &t.UpdatedAt); err != nil {
			return err
		}
		idx[t.ID] = len(out)
		out = append(out, t)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	if err := rowsEach(ctx, q, `SELECT x.template_id, x.id, x.code, x.name, x.name_en, x.price, x.active, x.extra_min, x.preset, x.stock
		FROM hq_option_template_items x JOIN hq_option_templates t ON t.id = x.template_id
		WHERE t.merchant_id=$1 AND NOT t.archived AND NOT x.removed ORDER BY x.sort, x.id`, []any{merchantID}, func(r pgx.Rows) error {
		var tid int64
		var x OptionItem
		var stock []byte
		if err := r.Scan(&tid, &x.ID, &x.Code, &x.Name, &x.NameEn, &x.Price, &x.Active, &x.ExtraMin, &x.Preset, &stock); err != nil {
			return err
		}
		if err := json.Unmarshal(stock, &x.Stock); err != nil {
			return err
		}
		if i, ok := idx[tid]; ok {
			out[i].Items = append(out[i].Items, x)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, q, `SELECT u.t, i.id FROM hq_items i, unnest(i.template_ids) AS u(t)
		WHERE i.merchant_id=$1 AND NOT i.archived ORDER BY i.sort, i.id`, []any{merchantID}, func(r pgx.Rows) error {
		var tid, iid int64
		if err := r.Scan(&tid, &iid); err != nil {
			return err
		}
		if i, ok := idx[tid]; ok {
			out[i].ItemIDs = append(out[i].ItemIDs, iid)
		}
		return nil
	})
	return out, err
}

// hqTemplateMap is the head office's live templates by id.
func hqTemplateMap(list []OptionTemplate) map[int64]*OptionTemplate {
	out := make(map[int64]*OptionTemplate, len(list))
	for i := range list {
		out[list[i].ID] = &list[i]
	}
	return out
}

// liveOptions keeps of a good's templates and its changes of their choices
// what is still there: templates not taken out, changes of choices of its
// priced templates.
func liveOptions(tpls map[int64]*OptionTemplate, in *HQItemInput) {
	ids := []int64{}
	choice := map[int64]bool{}
	for _, id := range in.Templates {
		t := tpls[id]
		if t == nil || slices.Contains(ids, id) {
			continue
		}
		ids = append(ids, id)
		if t.Priced {
			for _, x := range t.Items {
				choice[x.ID] = true
			}
		}
	}
	in.Templates = ids
	ovs := []OptionOverride{}
	for _, v := range in.OptionPrices {
		if choice[v.TemplateItemID] && (v.Price != nil || v.Hidden) {
			ovs = append(ovs, v)
		}
	}
	in.OptionPrices = ovs
	liveStock(tpls, in)
}

// cleanHQOptions checks the templates a head office good uses and what it
// changes of their choices, as the store's item form does: at most ten
// templates, a change only of a choice of a priced one, and every template
// keeps as many choices on the good as customers must pick.
func cleanHQOptions(ctx context.Context, q Querier, merchantID int64, in *HQItemInput) error {
	if in.Templates == nil {
		in.Templates = []int64{}
	}
	if in.OptionPrices == nil {
		in.OptionPrices = []OptionOverride{}
	}
	if len(in.Templates) == 0 && len(in.OptionPrices) == 0 {
		return nil
	}
	list, err := loadHQTemplates(ctx, q, merchantID)
	if err != nil {
		return err
	}
	tpls := hqTemplateMap(list)
	ids := []int64{}
	for _, id := range in.Templates {
		if tpls[id] == nil {
			return ErrValidation("template not found")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxItemOptionTemplates {
		return ErrValidation(fmt.Sprintf("an item uses at most %d templates", maxItemOptionTemplates))
	}
	in.Templates = ids
	of := map[int64]*OptionTemplate{}
	for _, id := range ids {
		if t := tpls[id]; t.Priced {
			for _, x := range t.Items {
				of[x.ID] = t
			}
		}
	}
	seen := map[int64]bool{}
	ovs := []OptionOverride{}
	for _, v := range in.OptionPrices {
		if v.Price == nil && !v.Hidden {
			continue
		}
		if of[v.TemplateItemID] == nil {
			return ErrValidation("the choice is not one of this item's priced templates")
		}
		if seen[v.TemplateItemID] {
			return ErrValidation("a choice is changed twice")
		}
		seen[v.TemplateItemID] = true
		if v.Price != nil && (*v.Price < 0 || *v.Price > 100000000) {
			return ErrValidation("a price must not be negative")
		}
		ovs = append(ovs, v)
	}
	in.OptionPrices = ovs
	for _, id := range ids {
		t := tpls[id]
		if !t.Priced {
			continue
		}
		n := 0
		for _, x := range t.Items {
			if x.Active && !hiddenIn(in.OptionPrices, x.ID) {
				n++
			}
		}
		if t.MinSelect > n {
			return ErrD(http.StatusUnprocessableEntity, "TEMPLATE_TOO_FEW", "customers must pick more choices than this item keeps",
				map[string]any{"title": t.Title})
		}
	}
	return nil
}

func hiddenIn(list []OptionOverride, choice int64) bool {
	for _, v := range list {
		if v.TemplateItemID == choice {
			return v.Hidden
		}
	}
	return false
}

func ovOf(list []OptionOverride, choice int64) *OptionOverride {
	for i := range list {
		if list[i].TemplateItemID == choice {
			return &list[i]
		}
	}
	return nil
}

// ---- the head office's template page ----

// HQOptionTemplates lists the head office's templates for its template page,
// in the shape the store's page reads.
func (a *App) HQOptionTemplates(ctx context.Context, s *HQScope) ([]OptionTemplate, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	return loadHQTemplates(ctx, a.DB, s.MerchantID)
}

// touchHQUsers marks the goods using a template changed, so the head office
// sees them waiting to be handed down.
func touchHQUsers(ctx context.Context, tx pgx.Tx, merchantID, tplID int64) error {
	_, err := tx.Exec(ctx, `UPDATE hq_items SET changed_at=now() WHERE merchant_id=$1 AND $2 = ANY(template_ids) AND NOT archived`,
		merchantID, tplID)
	return err
}

// HQSaveOptionTemplate creates (id 0) or changes a head office template. The
// stores' copies change when a good using it is handed down.
func (a *App) HQSaveOptionTemplate(ctx context.Context, s *HQScope, by *User, id int64, in OptionTemplateInput) (int64, error) {
	if !s.Can(PermHQItems) {
		return 0, errHQForbidden
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		purpose := in.Purpose
		if id != 0 {
			if err := tx.QueryRow(ctx, `SELECT purpose FROM hq_option_templates WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
				id, s.MerchantID).Scan(&purpose); isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
		} else if !slices.Contains(hqTemplatePurposes, purpose) {
			return ErrValidation("a head office template is to choose a spec, add something or choose a flavour")
		}
		for i := range in.Items {
			in.Items[i].SoldOut = false // sold out is each store's
		}
		if err := in.clean(purpose); err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_option_templates WHERE merchant_id=$1 AND name=$2 AND id<>$3 AND NOT archived)`,
			s.MerchantID, in.Name, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return Err(http.StatusConflict, "TEMPLATE_NAME_TAKEN", "another template already has this name")
		}
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_option_templates WHERE merchant_id=$1 AND NOT archived`,
				s.MerchantID).Scan(&n); err != nil {
				return err
			}
			if n >= maxOptionTemplates {
				return ErrValidation(fmt.Sprintf("a head office has at most %d templates", maxOptionTemplates))
			}
			sort := n
			if in.Sort != nil {
				sort = *in.Sort
			}
			if err := tx.QueryRow(ctx, `INSERT INTO hq_option_templates (merchant_id, purpose, name, title, title_en, icon, min_select,
					max_select, allow_qty, priced, timed, sort, updated_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`, s.MerchantID, purpose, in.Name, in.Title, in.TitleEn,
				in.Icon, in.MinSelect, in.MaxSelect, in.AllowQty, in.Priced, in.Timed, sort, by.ID).Scan(&id); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE hq_option_templates SET name=$3, title=$4, title_en=$5, icon=$6, min_select=$7,
				max_select=$8, allow_qty=$9, priced=$10, timed=$11, sort=coalesce($12, sort), updated_by=$13, updated_at=now()
			WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID, in.Name, in.Title, in.TitleEn, in.Icon, in.MinSelect, in.MaxSelect,
			in.AllowQty, in.Priced, in.Timed, in.Sort, by.ID); err != nil {
			return err
		}
		if err := saveHQTemplateItems(ctx, tx, id, in.Items); err != nil {
			return err
		}
		if err := touchHQUsers(ctx, tx, s.MerchantID, id); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "templates.save", map[string]any{"id": id, "name": in.Name})
	})
	return id, err
}

// saveHQTemplateItems writes a head office template's choices, keeping the
// ids of those named (the stores' copies follow them by id). A choice taken
// out stays, marked removed, while a store's copy still has it: the next
// hand-down takes it out of the copies, and until then the stores' choice
// still says which of the head office's it is (LS9; review 5b80f72 B09-2).
func saveHQTemplateItems(ctx context.Context, tx pgx.Tx, tplID int64, items []OptionItemInput) error {
	own, err := idSet(ctx, tx, `SELECT id FROM hq_option_template_items WHERE template_id=$1 AND NOT removed`, tplID)
	if err != nil {
		return err
	}
	keep := []int64{}
	for i, x := range items {
		active := x.Active == nil || *x.Active
		xid := x.ID
		if own[xid] && !slices.Contains(keep, xid) {
			if _, err := tx.Exec(ctx, `UPDATE hq_option_template_items SET code=$2, name=$3, name_en=$4, price=$5, active=$6, sort=$7,
				extra_min=$8, preset=$9 WHERE id=$1`, xid, x.Code, x.Name, x.NameEn, x.Price, active, i, x.ExtraMin, x.Preset); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `INSERT INTO hq_option_template_items (template_id, code, name, name_en, price, active, sort,
			extra_min, preset) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, tplID, x.Code, x.Name, x.NameEn, x.Price, active, i,
			x.ExtraMin, x.Preset).Scan(&xid); err != nil {
			return err
		}
		keep = append(keep, xid)
	}
	if _, err := tx.Exec(ctx, `UPDATE hq_option_template_items SET removed=true WHERE template_id=$1 AND NOT id = ANY($2) AND NOT removed`,
		tplID, keep); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM hq_option_template_items x WHERE x.template_id=$1 AND x.removed
		AND NOT EXISTS (SELECT 1 FROM option_template_items c WHERE c.hq_item_id = x.id)`, tplID)
	return err
}

// dropRemovedChoices forgets the choices the head office took out of its
// templates that no store's copy has any more.
func dropRemovedChoices(ctx context.Context, tx pgx.Tx, merchantID int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM hq_option_template_items x USING hq_option_templates t
		WHERE t.id = x.template_id AND t.merchant_id=$1 AND x.removed
			AND NOT EXISTS (SELECT 1 FROM option_template_items c WHERE c.hq_item_id = x.id)`, merchantID)
	return err
}

// HQDeleteOptionTemplate takes a head office template out: the goods stop
// using it, and the stores' copies go when those goods are handed down.
func (a *App) HQDeleteOptionTemplate(ctx context.Context, s *HQScope, by *User, id int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var name string
		err := tx.QueryRow(ctx, `UPDATE hq_option_templates SET archived=true, updated_by=$3, updated_at=now()
			WHERE id=$1 AND merchant_id=$2 AND NOT archived RETURNING name`, id, s.MerchantID, by.ID).Scan(&name)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_items SET template_ids=array_remove(template_ids, $2), changed_at=now()
			WHERE merchant_id=$1 AND $2 = ANY(template_ids)`, s.MerchantID, id); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "templates.delete", map[string]any{"id": id, "name": name})
	})
}

// HQReorderOptionTemplates puts the head office's templates in this order.
func (a *App) HQReorderOptionTemplates(ctx context.Context, s *HQScope, by *User, ids []int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE hq_option_templates SET sort=$3 WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
				id, s.MerchantID, i); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "templates.sort", map[string]any{"ids": ids})
	})
}

// HQSetOptionTemplateItems makes exactly these head office goods use the
// template (套用到商品), a good using ten others refused.
func (a *App) HQSetOptionTemplateItems(ctx context.Context, s *HQScope, by *User, tplID int64, itemIDs []int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	if itemIDs == nil {
		itemIDs = []int64{}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_option_templates WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
			tplID, s.MerchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE id = ANY($1) AND merchant_id=$2 AND NOT archived`,
			itemIDs, s.MerchantID).Scan(&n); err != nil {
			return err
		}
		if n != len(itemIDs) {
			return ErrValidation("an item was not found")
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_items SET template_ids=array_remove(template_ids, $2), changed_at=now()
			WHERE merchant_id=$1 AND $2 = ANY(template_ids) AND NOT id = ANY($3)`, s.MerchantID, tplID, itemIDs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_items SET template_ids=array_append(template_ids, $2), changed_at=now()
			WHERE merchant_id=$1 AND id = ANY($3) AND NOT $2 = ANY(template_ids)`, s.MerchantID, tplID, itemIDs); err != nil {
			return err
		}
		var full []string
		if err := rowsEach(ctx, tx, `SELECT name FROM hq_items WHERE id = ANY($1) AND cardinality(template_ids) > $2 ORDER BY sort, id`,
			[]any{itemIDs, maxItemOptionTemplates}, func(r pgx.Rows) error {
				var s string
				if err := r.Scan(&s); err != nil {
					return err
				}
				full = append(full, s)
				return nil
			}); err != nil {
			return err
		}
		if len(full) > 0 {
			return ErrD(http.StatusUnprocessableEntity, "ITEM_TEMPLATES_FULL",
				fmt.Sprintf("an item uses at most %d templates", maxItemOptionTemplates), map[string]any{"names": full})
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "templates.items", map[string]any{"id": tplID, "items": itemIDs})
	})
}

// ---- the stores' copies ----

// tplCopy is a store's copy of a head office template.
type tplCopy struct {
	ID       int64
	BranchID int64
	HQID     int64
	Name     string
	t        OptionTemplate       // title and rules as the store has them
	choices  map[int64]OptionItem // by the head office's choice
	order    []int64              // the head office's choices in the store's order
	byHQ     map[int64]int64      // head office choice → the store's
	stray    bool                 // a choice of the store's not of the head office's
	// stock: what each choice takes (the template's rows, §7.7), by the head office's choice
	stock map[int64][]OptionStockRow
	// names: the store's templates by name, each with the head office's
	// template it is a copy of (0: the store's own)
	names map[string][]int64
}

// taken says whether the store has another template of this name: its own,
// or a copy of another of the head office's.
func (c *tplCopy) taken(name string) bool {
	for _, hq := range c.names[name] {
		if hq != c.HQID {
			return true
		}
	}
	return false
}

// loadTplCopies reads every store's copies of the head office's templates.
func loadTplCopies(ctx context.Context, q Querier, merchantID int64) (map[[2]int64]*tplCopy, map[int64]*tplCopy, error) {
	out := map[[2]int64]*tplCopy{}
	byID := map[int64]*tplCopy{}
	if err := rowsEach(ctx, q, `SELECT t.id, t.branch_id, t.hq_template_id, t.name, t.title, t.title_en, t.icon, t.min_select, t.max_select,
			t.allow_qty, t.priced, t.timed
		FROM option_templates t JOIN branches b ON b.id = t.branch_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND t.hq_template_id IS NOT NULL`, []any{merchantID}, func(r pgx.Rows) error {
		c := &tplCopy{byHQ: map[int64]int64{}, choices: map[int64]OptionItem{}, stock: map[int64][]OptionStockRow{}}
		if err := r.Scan(&c.ID, &c.BranchID, &c.HQID, &c.Name, &c.t.Title, &c.t.TitleEn, &c.t.Icon, &c.t.MinSelect, &c.t.MaxSelect,
			&c.t.AllowQty, &c.t.Priced, &c.t.Timed); err != nil {
			return err
		}
		out[[2]int64{c.HQID, c.BranchID}] = c
		byID[c.ID] = c
		return nil
	}); err != nil {
		return nil, nil, err
	}
	if len(out) == 0 {
		return out, byID, nil
	}
	// the names taken at each store (copyNamed)
	names := map[int64]map[string][]int64{}
	if err := rowsEach(ctx, q, `SELECT t.branch_id, t.name, coalesce(t.hq_template_id, 0)
		FROM option_templates t JOIN branches b ON b.id = t.branch_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL`, []any{merchantID}, func(r pgx.Rows) error {
		var bid, hq int64
		var name string
		if err := r.Scan(&bid, &name, &hq); err != nil {
			return err
		}
		if names[bid] == nil {
			names[bid] = map[string][]int64{}
		}
		names[bid][name] = append(names[bid][name], hq)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	for _, c := range out {
		c.names = names[c.BranchID]
	}
	err := rowsEach(ctx, q, `SELECT x.template_id, x.id, x.hq_item_id, x.code, x.name, x.name_en, x.price, x.sold_out, x.active, x.extra_min, x.preset
		FROM option_template_items x JOIN option_templates t ON t.id = x.template_id JOIN branches b ON b.id = t.branch_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND t.hq_template_id IS NOT NULL ORDER BY x.sort, x.id`, []any{merchantID},
		func(r pgx.Rows) error {
			var tid int64
			var hq *int64
			var x OptionItem
			if err := r.Scan(&tid, &x.ID, &hq, &x.Code, &x.Name, &x.NameEn, &x.Price, &x.SoldOut, &x.Active, &x.ExtraMin, &x.Preset); err != nil {
				return err
			}
			c := byID[tid]
			if c == nil {
				return nil
			}
			if hq == nil {
				c.stray = true
				return nil
			}
			c.byHQ[*hq] = x.ID
			c.choices[*hq] = x
			c.order = append(c.order, *hq)
			return nil
		})
	if err != nil {
		return nil, nil, err
	}
	// what the copies' choices take from stock
	err = rowsEach(ctx, q, `SELECT x.template_id, x.hq_item_id, o.stock_item_id, o.mode, o.qty, o.pct, o.channel
		FROM option_stock_lines o JOIN option_template_items x ON x.id = o.template_item_id
		JOIN option_templates t ON t.id = x.template_id JOIN branches b ON b.id = t.branch_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND t.hq_template_id IS NOT NULL AND o.item_id IS NULL ORDER BY o.id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var tid int64
			var hq *int64
			var l OptionStockRow
			if err := r.Scan(&tid, &hq, &l.StockItemID, &l.Mode, &l.Qty, &l.Pct, &l.Only); err != nil {
				return err
			}
			if c := byID[tid]; c != nil && hq != nil {
				c.stock[*hq] = append(c.stock[*hq], l)
			}
			return nil
		})
	return out, byID, err
}

// sameCopy says whether a store's copy is the head office's template as it
// is now (choices sold out are the store's and do not count), what its
// choices take from stock (rows, by the head office's choice) included.
func sameCopy(c *tplCopy, t *OptionTemplate, rows map[int64][]OptionStockRow) bool {
	if c == nil {
		return false
	}
	h := c.t
	if !copyNamed(c, t.Name) {
		return false // renamed at the head office (review 5b80f72 B09-9)
	}
	if c.stray || h.Title != t.Title || h.TitleEn != t.TitleEn || h.Icon != t.Icon || h.MinSelect != t.MinSelect || h.MaxSelect != t.MaxSelect ||
		h.AllowQty != t.AllowQty || h.Priced != t.Priced || h.Timed != t.Timed || len(c.order) != len(t.Items) {
		return false
	}
	for i, x := range t.Items {
		y, ok := c.choices[x.ID]
		if !ok || c.order[i] != x.ID || y.Code != x.Code || y.Name != x.Name || y.NameEn != x.NameEn || y.Price != x.Price ||
			y.Active != x.Active || y.ExtraMin != x.ExtraMin || y.Preset != x.Preset && !y.SoldOut || !sameOptRows(c.stock[x.ID], rows[x.ID]) {
			return false
		}
	}
	return true
}

// copyNamed says whether a store's copy is named as ensureCopy names it: the
// head office's name, or that with a number after when the store has
// another template of that name. A number after counted whatever the store
// had: a template the head office renamed from "X 2" to "X" stayed "X 2" at
// every store for good, "named as the head office's" (review 21f1e0c
// B09…B12a-10).
func copyNamed(c *tplCopy, hq string) bool {
	if c.Name == hq {
		return true
	}
	n, ok := strings.CutPrefix(c.Name, hq+" ")
	if !ok || n == "" || !c.taken(hq) {
		return false
	}
	_, err := strconv.Atoi(n)
	return err == nil
}

// copyDone is a store's copy as a hand-down left it.
type copyDone struct {
	id   int64
	byHQ map[int64]int64
}

// ensureCopy brings a store's copy of a head office template in step with
// it (making it when the store has none), once per hand-down, and every good
// of the store using it with it. The store's name for it is the head
// office's, or with a number after when the store has its own of that name.
func ensureCopy(ctx context.Context, tx pgx.Tx, b *hqBook, hqID, branchID int64) (*copyDone, error) {
	key := [2]int64{hqID, branchID}
	if d := b.copyDone[key]; d != nil {
		return d, nil
	}
	t := b.tpls[hqID]
	if t == nil {
		return nil, ErrValidation("template not found")
	}
	c := b.tplCopies[key]
	d := &copyDone{byHQ: map[int64]int64{}}
	if sameCopy(c, t, b.tplStock) {
		d.id = c.ID
		for k, v := range c.byHQ {
			d.byHQ[k] = v
		}
		b.copyDone[key] = d
		return d, nil
	}
	name := t.Name
	for n := 2; ; n++ {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_templates WHERE branch_id=$1 AND name=$2
			AND hq_template_id IS DISTINCT FROM $3)`, branchID, name, hqID).Scan(&taken); err != nil {
			return nil, err
		}
		if !taken {
			break
		}
		name = fmt.Sprintf("%s %d", t.Name, n)
	}
	if c == nil {
		if err := tx.QueryRow(ctx, `INSERT INTO option_templates (branch_id, purpose, name, title, title_en, icon, min_select, max_select,
				allow_qty, priced, free_text, sort, timed, hq_template_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,false,$11,$12,$13) RETURNING id`, branchID, t.Purpose, name, t.Title, t.TitleEn, t.Icon,
			t.MinSelect, t.MaxSelect, t.AllowQty, t.Priced, t.Sort, t.Timed, hqID).Scan(&d.id); err != nil {
			return nil, err
		}
	} else {
		d.id = c.ID
		// the store's order of its templates stays the store's
		if _, err := tx.Exec(ctx, `UPDATE option_templates SET name=$2, title=$3, title_en=$4, icon=$5, min_select=$6, max_select=$7,
				allow_qty=$8, priced=$9, timed=$10, updated_at=now() WHERE id=$1`, d.id, name, t.Title, t.TitleEn, t.Icon,
			t.MinSelect, t.MaxSelect, t.AllowQty, t.Priced, t.Timed); err != nil {
			return nil, err
		}
	}
	keep := []int64{}
	for i, x := range t.Items {
		var id int64
		if c != nil && c.byHQ[x.ID] != 0 {
			id = c.byHQ[x.ID]
			// a choice sold out at the store stays sold out; it is not picked to start with
			if _, err := tx.Exec(ctx, `UPDATE option_template_items SET code=$2, name=$3, name_en=$4, price=$5, active=$6, sort=$7,
				extra_min=$8, preset=($9 AND NOT sold_out) WHERE id=$1`, id, x.Code, x.Name, x.NameEn, x.Price, x.Active, i, x.ExtraMin,
				x.Preset); err != nil {
				return nil, err
			}
		} else if err := tx.QueryRow(ctx, `INSERT INTO option_template_items (template_id, code, name, name_en, price, sold_out, active, sort,
				extra_min, preset, hq_item_id) VALUES ($1,$2,$3,$4,$5,false,$6,$7,$8,$9,$10) RETURNING id`, d.id, x.Code, x.Name, x.NameEn,
			x.Price, x.Active, i, x.ExtraMin, x.Preset, x.ID).Scan(&id); err != nil {
			return nil, err
		}
		d.byHQ[x.ID] = id
		keep = append(keep, id)
		if err := writeOptRows(ctx, tx, id, 0, b.tplStock[x.ID]); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM option_template_items WHERE template_id=$1 AND NOT id = ANY($2)`, d.id, keep); err != nil {
		return nil, err
	}
	if err := syncTemplateUsers(ctx, tx, d.id); err != nil {
		return nil, err
	}
	b.copyDone[key] = d
	return d, nil
}

// hqOptAfter is what a hand-down gave a store for one choice of a priced
// template on a good (LS9): the head office's price (the template's, or the
// good's own, Own), the store's own price kept, the price sold, or the choice
// left off the good.
type hqOptAfter struct {
	Choice int64  `json:"choice"`
	Name   string `json:"name"`
	HQ     int64  `json:"hq_price"`
	Own    bool   `json:"own,omitempty"`
	Local  *int64 `json:"local_price,omitempty"`
	Price  int64  `json:"price"`
	Hidden bool   `json:"hidden,omitempty"`
}

// row says whether the store's good keeps a line for the choice.
func (o hqOptAfter) row() bool { return o.Hidden || o.Own || o.Local != nil }

// copyOv is what a store's good has of one choice now.
type copyOv struct {
	price, hq, local *int64
	hidden           bool
}

// loadCopyOptions reads the templates each store copy of a head office good
// uses and what it changes of their choices.
func loadCopyOptions(ctx context.Context, q Querier, b *hqBook) error {
	byItem := map[int64]*hqCopyRow{}
	for _, c := range b.copies {
		c.tpls, c.ovs = []int64{}, map[int64]copyOv{}
		byItem[c.ItemID] = c
	}
	if len(byItem) == 0 {
		return nil
	}
	if err := rowsEach(ctx, q, `SELECT l.item_id, l.template_id FROM menu_item_option_templates l JOIN menu_items i ON i.id = l.item_id
		JOIN branches b ON b.id = i.branch_id WHERE b.merchant_id=$1 AND i.hq_item_id IS NOT NULL ORDER BY l.item_id, l.sort, l.template_id`,
		[]any{b.merchantID}, func(r pgx.Rows) error {
			var item, tpl int64
			if err := r.Scan(&item, &tpl); err != nil {
				return err
			}
			if c := byItem[item]; c != nil {
				c.tpls = append(c.tpls, tpl)
			}
			return nil
		}); err != nil {
		return err
	}
	return rowsEach(ctx, q, `SELECT v.item_id, v.template_item_id, v.price, v.hq_price, v.local_price, v.hidden
		FROM menu_item_option_overrides v JOIN menu_items i ON i.id = v.item_id JOIN branches b ON b.id = i.branch_id
		WHERE b.merchant_id=$1 AND i.hq_item_id IS NOT NULL`, []any{b.merchantID}, func(r pgx.Rows) error {
		var item, choice int64
		var o copyOv
		if err := r.Scan(&item, &choice, &o.price, &o.hq, &o.local, &o.hidden); err != nil {
			return err
		}
		if c := byItem[item]; c != nil {
			c.ovs[choice] = o
		}
		return nil
	})
}

// optionsLine works out what handing good it down to store s gives each
// choice of its priced templates (LS9) and whether the store's copy of the
// good or of its templates changes. The store's own price of a choice stays
// as its own price of the good does (Q9): not when the price is locked, out
// of the new range, the choice left off, or the boss overrides it this once.
func (b *hqBook) optionsLine(it *HQItem, s *HQItemsStore, cp *hqCopyRow, override bool) (opts []hqOptAfter, changed bool, kept, reset int) {
	opts = []hqOptAfter{}
	live := it.HQItemInput
	liveOptions(b.tpls, &live)
	have := []int64{}
	if cp != nil {
		for _, id := range cp.tpls {
			if c := b.tplCopyByID[id]; c != nil {
				have = append(have, c.HQID)
			} else {
				have = append(have, -id) // a template of the store's own
			}
		}
		changed = !slices.Equal(have, live.Templates)
	}
	for _, id := range live.Templates {
		t := b.tpls[id]
		c := b.tplCopies[[2]int64{id, s.ID}]
		if cp != nil && !sameCopy(c, t, b.tplStock) {
			changed = true
		}
		if !t.Priced {
			continue
		}
		for _, x := range t.Items {
			if !x.Active {
				continue
			}
			o := hqOptAfter{Choice: x.ID, Name: x.Name, HQ: x.Price}
			if v := ovOf(live.OptionPrices, x.ID); v != nil {
				o.Hidden = v.Hidden
				if v.Price != nil {
					o.HQ, o.Own = *v.Price, true
				}
			}
			var now *copyOv
			if cp != nil && c != nil {
				if sid := c.byHQ[x.ID]; sid != 0 {
					if v, ok := cp.ovs[sid]; ok {
						now = &v
					}
				}
			}
			if now != nil && now.local != nil {
				switch {
				case o.Hidden || it.PriceRule == "locked" || override ||
					!pricing.LocalPriceOK(it.PriceRule, o.HQ, it.RangeBP, *now.local):
					reset++
				default:
					v := *now.local
					o.Local = &v
					kept++
				}
			}
			o.Price = o.HQ
			if o.Local != nil {
				o.Price = *o.Local
			}
			if cp != nil {
				switch {
				case now == nil:
					changed = changed || o.row()
				case !o.row():
					changed = true
				default:
					changed = changed || now.hidden != o.Hidden || now.hq == nil || *now.hq != o.HQ ||
						(now.local == nil) != (o.Local == nil) || now.local != nil && *now.local != *o.Local
				}
			}
			opts = append(opts, o)
		}
	}
	return opts, changed, kept, reset
}

// applyOptions gives a store's copy of a head office good the head office's
// templates (each store's copy of them brought in step first) and writes what
// it changes of their choices.
func applyOptions(ctx context.Context, tx pgx.Tx, b *hqBook, ln *HQPublishLine) error {
	live := ln.item.HQItemInput
	liveOptions(b.tpls, &live)
	byHQ := map[int64]int64{}
	ids := []int64{}
	for _, id := range live.Templates {
		d, err := ensureCopy(ctx, tx, b, id, ln.BranchID)
		if err != nil {
			return err
		}
		ids = append(ids, d.id)
		for k, v := range d.byHQ {
			byHQ[k] = v
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM menu_item_option_templates WHERE item_id=$1`, ln.MenuItemID); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_templates (item_id, template_id, sort) VALUES ($1,$2,$3)`,
			ln.MenuItemID, id, i); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM menu_item_option_overrides WHERE item_id=$1`, ln.MenuItemID); err != nil {
		return err
	}
	for _, o := range ln.after.Options {
		if !o.row() {
			continue
		}
		sid := byHQ[o.Choice]
		if sid == 0 {
			return ErrInvalidState("a template changed while handing down; please try again")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_overrides (item_id, template_item_id, price, hidden, hq_price, local_price)
			VALUES ($1,$2,$3,$4,$5,$6)`, ln.MenuItemID, sid, o.Price, o.Hidden, o.HQ, o.Local); err != nil {
			return err
		}
	}
	return nil
}

// dropUnusedCopies removes the stores' copies of head office templates no
// good on sale there uses any more.
func dropUnusedCopies(ctx context.Context, tx pgx.Tx, stores []int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM option_templates t WHERE t.branch_id = ANY($1) AND t.hq_template_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM menu_item_option_templates l JOIN menu_items i ON i.id = l.item_id
			WHERE l.template_id = t.id AND NOT i.archived)`, stores)
	return err
}

// widen adds to the goods picked for a hand-down every good sharing a
// template with them whose copy at a store in reach is not the head office's
// template as it is now: bringing a store's copy in step changes every good
// of the store using it, so they go down together and each keeps what it was
// handed (LS9).
func (b *hqBook) widen(ids []int64, reach func(int64) bool) []int64 {
	if len(ids) == 0 || len(b.tpls) == 0 {
		return ids
	}
	picked := map[int64]bool{}
	for _, id := range ids {
		picked[id] = true
	}
	out := slices.Clone(ids)
	stale := map[int64]bool{}
	for id, t := range b.tpls {
		for _, st := range b.stores {
			if c := b.tplCopies[[2]int64{id, st.ID}]; c != nil && reach(st.ID) && !sameCopy(c, t, b.tplStock) {
				stale[id] = true
				break
			}
		}
	}
	if len(stale) == 0 {
		return ids
	}
	// which stale templates the goods (at the head office and at the stores) use
	uses := func(it *HQItem) []int64 {
		u := []int64{}
		for _, id := range it.Templates {
			if stale[id] {
				u = append(u, id)
			}
		}
		for _, st := range b.stores {
			if cp := b.copies[[2]int64{it.ID, st.ID}]; cp != nil {
				for _, sid := range cp.tpls {
					if c := b.tplCopyByID[sid]; c != nil && stale[c.HQID] && !slices.Contains(u, c.HQID) {
						u = append(u, c.HQID)
					}
				}
			}
		}
		return u
	}
	for more := true; more; {
		more = false
		hit := map[int64]bool{}
		for i := range b.items {
			if picked[b.items[i].ID] {
				for _, id := range uses(&b.items[i]) {
					hit[id] = true
				}
			}
		}
		for i := range b.items {
			it := &b.items[i]
			if picked[it.ID] {
				continue
			}
			for _, id := range uses(it) {
				if hit[id] {
					picked[it.ID], more = true, true
					out = append(out, it.ID)
					break
				}
			}
		}
	}
	return out
}

// ---- LS9 ----

// checkHQOptions checks rule LS9 of docs/PRICING_CHECK.md §2.2h over every
// choice of a head office template on a store's head office good on sale: it
// sells at the store's own price or the head office's (the good's own, else
// the template's); the store's own only as the good's price rule lets it;
// the head office's price is the one the last hand-down gave the good.
func (a *App) checkHQOptions(ctx context.Context) ([]string, error) {
	bad := []string{}
	afters := map[int64]*hqAfter{}
	err := rowsEach(ctx, a.DB, `SELECT i.id, i.branch_id, i.name, i.price_rule, i.range_bp::bigint, x.name, x.price, x.hq_item_id,
			t.hq_template_id IS NOT NULL, o.price_delta, v.price, v.hq_price, v.local_price,
			(SELECT l.after FROM hq_publish_lines l WHERE l.menu_item_id = i.id AND l.action IN ('add', 'link', 'update') ORDER BY l.id DESC LIMIT 1)
		FROM menu_items i JOIN option_groups g ON g.item_id = i.id JOIN options o ON o.group_id = g.id
		JOIN option_template_items x ON x.id = o.template_item_id JOIN option_templates t ON t.id = x.template_id
		LEFT JOIN menu_item_option_overrides v ON v.item_id = i.id AND v.template_item_id = x.id
		WHERE i.hq_item_id IS NOT NULL AND NOT i.archived ORDER BY i.id, o.id`, nil, func(r pgx.Rows) error {
		var id, branch, rangeBP, tplPrice, sold int64
		var name, rule, choice string
		var hqChoice, price, hq, local *int64
		var fromHQ bool
		var raw []byte
		if err := r.Scan(&id, &branch, &name, &rule, &rangeBP, &choice, &tplPrice, &hqChoice, &fromHQ, &sold, &price, &hq, &local, &raw); err != nil {
			return err
		}
		say := func(f string, args ...any) {
			bad = append(bad, fmt.Sprintf("LS9 store %d item %d (%s) choice %s: ", branch, id, name, choice)+fmt.Sprintf(f, args...))
		}
		if !fromHQ || hqChoice == nil {
			say("is not of a head office template")
			return nil
		}
		want := tplPrice
		if price != nil {
			want = *price
		}
		if sold != want {
			say("sells at %d, its own or the head office's price is %d", sold, want)
		}
		head := tplPrice
		if price != nil {
			if hq == nil {
				say("has a price %d the head office did not write", *price)
				return nil
			}
			head = *hq
			if local != nil {
				if rule == "locked" || !pricing.LocalPriceOK(rule, *hq, rangeBP, *local) {
					say("the store's own price %d is not allowed (%s, head office %d, range %d bp)", *local, rule, *hq, rangeBP)
				}
			}
		}
		af, ok := afters[id]
		if !ok && raw != nil {
			af = &hqAfter{}
			if err := json.Unmarshal(raw, af); err != nil {
				return err
			}
			afters[id] = af
		}
		if af == nil || af.Options == nil {
			return nil // handed down before the head office had templates
		}
		for _, o := range af.Options {
			if o.Choice == *hqChoice {
				if o.HQ != head {
					say("the head office's price is %d, the last hand-down gave %d", head, o.HQ)
				}
				return nil
			}
		}
		say("the last hand-down did not give it")
		return nil
	})
	return bad, err
}
