package app

import (
	"cmp"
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

// Waste (docs/INVENTORY_DESIGN.md §11, the second batch's second part): a
// waste (报损单 BS-) takes stock items out for a reason — the stock items as
// written, or so many portions of a product taken apart by its recipe (as
// made in the store: no 外卖才扣 lines). It goes out at the average cost of
// the moment (KC4). Above the store's line (default ₱500), written by
// someone who does not manage the stock, it waits for a manager: until it
// is approved the book does not change, and then it goes out at the
// average cost of that moment. Within 7 days a manager may undo one: what
// went out comes back at what it went out at (waste_back). The 退货损耗 of
// voids made after they were made are the first batch's (void_waste); the
// list and the report show them too. Nothing here touches an order (KC7).

const (
	wasteLinesMax    = 20
	wastePhotosMax   = 3
	wastePortionsMax = 999
	wasteUndoDays    = 7
	wasteNoteMax     = 200
)

// the built-in reasons, in their order: whether a photo is a must, whether
// it is food wasted (员工餐、试吃送人、领用 are not)
var wasteBuiltIn = []struct {
	code          string
	photo, wasted bool
}{
	{"expired", true, true}, {"spoiled", true, true}, {"botched", false, true}, {"spilled", false, true},
	{"staff_meal", false, false}, {"tasting", false, false}, {"use", false, false}, {"other", false, true},
	// 送失败带回 (docs/FAIL_WASTE_STATS_DESIGN.md §3.3): only a failed
	// delivery closed writes it, never the waste form
	{"failed_delivery", false, true},
	// 换骑手重做 (docs/RIDER_SWAP_DESIGN.md §4.9, JJ6): only an order made
	// again writes it, never the waste form
	{"swap_remake", false, true},
}

// WasteBuiltInCodes are the codes of the built-in reasons, in their order:
// whoever names them (the Excel of 店铺统计) names every one.
func WasteBuiltInCodes() []string {
	out := make([]string, 0, len(wasteBuiltIn))
	for _, r := range wasteBuiltIn {
		out = append(out, r.code)
	}
	return out
}

// wasteFormReasons leaves out of waste_reasons the reasons only the
// system writes (送失败带回, 换骑手重做)
const wasteFormReasons = `(code IS NULL OR code NOT IN ('failed_delivery', 'swap_remake'))`

// WasteReason is a reason of the merchant: built in (Code, shown in the
// reader's language unless Name renames it) or its own (Name only).
type WasteReason struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Photo    bool   `json:"photo"`
	Wasted   bool   `json:"wasted"`
	Archived bool   `json:"archived"`
}

type WasteReasonInput struct {
	Name   string `json:"name"`
	Photo  bool   `json:"photo"`
	Wasted bool   `json:"wasted"`
}

func seedWasteReasons(ctx context.Context, q Querier, merchantID int64) error {
	for i, r := range wasteBuiltIn {
		if _, err := q.Exec(ctx, `INSERT INTO waste_reasons (merchant_id, code, photo, wasted, sort) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (merchant_id, code) DO NOTHING`, merchantID, r.code, r.photo, r.wasted, i+1); err != nil {
			return err
		}
	}
	return nil
}

// WasteReasons are the merchant's reasons (the archived ones too, when all).
func (a *App) WasteReasons(ctx context.Context, branchID int64, all bool) ([]WasteReason, error) {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if err := seedWasteReasons(ctx, a.DB, mid); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, COALESCE(code, ''), name, photo, wasted, archived FROM waste_reasons
		WHERE merchant_id=$1 AND (NOT archived OR $2) AND `+wasteFormReasons+` ORDER BY archived, sort, id`, mid, all)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (WasteReason, error) {
		var x WasteReason
		return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Photo, &x.Wasted, &x.Archived)
	})
}

// SaveWasteReason adds a reason of the merchant's own (id 0) or changes one:
// a built-in one keeps its code, and an empty name gives its own name back.
func (a *App) SaveWasteReason(ctx context.Context, branchID, id int64, in WasteReasonInput) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > 20 {
		return 0, ErrValidation("a reason is up to 20 characters")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		if in.Name == "" {
			return 0, ErrValidation("name the reason")
		}
		err := a.DB.QueryRow(ctx, `INSERT INTO waste_reasons (merchant_id, name, photo, wasted, sort)
			VALUES ($1, $2, $3, $4, 100 + (SELECT count(*) FROM waste_reasons WHERE merchant_id=$1)) RETURNING id`,
			mid, in.Name, in.Photo, in.Wasted).Scan(&id)
		return id, err
	}
	tag, err := a.DB.Exec(ctx, `UPDATE waste_reasons SET name=$3, photo=$4, wasted=$5, archived=false
		WHERE id=$1 AND merchant_id=$2 AND (code IS NOT NULL OR $3 <> '') AND `+wasteFormReasons,
		id, mid, in.Name, in.Photo, in.Wasted)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

// ArchiveWasteReason puts a reason away; the wastes of it keep it.
func (a *App) ArchiveWasteReason(ctx context.Context, branchID, id int64) error {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	tag, err := a.DB.Exec(ctx, `UPDATE waste_reasons SET archived=true WHERE id=$1 AND merchant_id=$2
		AND `+wasteFormReasons, id, mid)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return err
}

// ---- what can be wasted as a product ----

// WasteProduct is a product of the store that takes something from stock,
// with the choices that change what it takes (sizes, add-ons, flavours).
type WasteProduct struct {
	ID      int64         `json:"id"`
	Name    string        `json:"name"`
	Choices []WasteChoice `json:"choices"`
	Mode    string        `json:"mode"`
}

type WasteChoice struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Spec     bool   `json:"spec"`
	Template int64  `json:"template_id"`
}

func (a *App) WasteProducts(ctx context.Context, branchID int64) ([]WasteProduct, error) {
	rows, err := a.DB.Query(ctx, `SELECT i.id, i.name, m.mode FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id
		WHERE i.branch_id=$1 AND NOT i.archived ORDER BY i.sort, i.id`, branchID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (WasteProduct, error) {
		x := WasteProduct{Choices: []WasteChoice{}}
		return x, r.Scan(&x.ID, &x.Name, &x.Mode)
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, x := range out {
		idx[x.ID], ids[i] = i, x.ID
	}
	err = rowsEach(ctx, a.DB, `SELECT l.item_id, x.id, x.name, t.title, t.purpose = 'spec', t.id
		FROM menu_item_option_templates l JOIN option_templates t ON t.id = l.template_id
		JOIN option_template_items x ON x.template_id = t.id
		WHERE l.item_id = ANY($1) AND x.active AND t.purpose IN ('spec', 'addon', 'flavor')
		ORDER BY l.item_id, t.purpose <> 'spec', l.sort, x.sort, x.id`, []any{ids}, func(r pgx.Rows) error {
		var item int64
		var c WasteChoice
		if err := r.Scan(&item, &c.ID, &c.Name, &c.Group, &c.Spec, &c.Template); err != nil {
			return err
		}
		p := &out[idx[item]]
		p.Choices = append(p.Choices, c)
		return nil
	})
	return out, err
}

// ---- writing a waste ----

// WasteLineInput is a stock item wasted: so many of a unit (UnitQty
// thousandths of it; no UnitID is the base unit).
type WasteLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	UnitQty     int64  `json:"unit_qty"`
	// a batch of a stock item kept by its expiry (an expired one written
	// off, §13): it goes out of that batch first
	BatchID *int64 `json:"batch_id"`
}

// WasteInput is a waste: the stock items, or a product (its template
// choices, how many portions); the reason, a note, the photos uploaded for it.
type WasteInput struct {
	ReasonID  int64            `json:"reason_id"`
	Lines     []WasteLineInput `json:"lines"`
	ItemID    int64            `json:"item_id"`
	ChoiceIDs []int64          `json:"choice_ids"`
	Portions  int              `json:"portions"`
	Note      string           `json:"note"`
	PhotoIDs  []int64          `json:"photo_ids"`
	// the template it was made from (§13)
	TemplateID *int64 `json:"template_id"`
}

// WastePreview is what a waste would take out, at the average cost of now
// (an estimate: it goes out at the cost of the moment it takes effect), and
// whether it would wait for a manager.
type WastePreview struct {
	ItemName string         `json:"item_name"`
	Lines    []StockDocLine `json:"lines"`
	Total    *int64         `json:"total"`
	Wait     bool           `json:"wait"`
	Limit    *int64         `json:"limit"`
}

type wasteLine struct {
	item     int64
	name     string
	unit     string
	unitID   *int64
	unitName string
	unitQty  int64
	qty      int64
	amt      int64
	batch    *int64
}

var errWasteNoStock = Err(http.StatusUnprocessableEntity, "WASTE_NO_STOCK", "this product takes nothing from stock")

// wasteBuild turns what was written into the stock items that go out: a
// product's portions by its recipe for the choices made (in the store: no
// 外卖才扣 lines; semi-finished items taken apart), or the stock items in
// their units, a semi-finished item that has no book of its own taken apart
// into what it is made of (§11).
func wasteBuild(ctx context.Context, q Querier, branchID int64, in *WasteInput) (wasteLines, string, error) {
	mid, err := merchantOfBranch(ctx, q, branchID)
	if err != nil {
		return nil, "", err
	}
	var lines wasteLines
	label := ""
	add := func(id, qty int64) {
		for i := range lines {
			if lines[i].item == id {
				// the same stock item twice (a part of a semi-finished item
				// written too): one line, in the base unit
				lines[i].qty += qty
				lines[i].unitID, lines[i].unitName, lines[i].unitQty = nil, "", lines[i].qty
				return
			}
		}
		lines = append(lines, wasteLine{item: id, qty: qty, unitQty: qty})
	}
	if in.ItemID != 0 {
		if len(in.Lines) > 0 {
			return nil, "", ErrValidation("a waste is of a product or of stock items")
		}
		if in.Portions < 1 || in.Portions > wastePortionsMax {
			return nil, "", ErrValidation("1 to 999 portions")
		}
		var name string
		err := q.QueryRow(ctx, `SELECT name FROM menu_items WHERE id=$1 AND branch_id=$2 AND NOT archived`, in.ItemID, branchID).Scan(&name)
		if isNoRows(err) {
			return nil, "", ErrValidation("no such product")
		} else if err != nil {
			return nil, "", err
		}
		choices, err := itemChoices(ctx, q, in.ItemID)
		if err != nil {
			return nil, "", err
		}
		chosen := map[int64]int{}
		for _, id := range in.ChoiceIDs {
			chosen[id] = 1
		}
		parts := []string{name}
		specs, picked := map[int64]bool{}, map[int64]int{}
		for _, c := range choices {
			if c.Spec {
				specs[c.Template] = true
			}
			if chosen[c.ID] == 1 {
				parts = append(parts, c.Name)
				chosen[c.ID] = 2
				if c.Spec {
					picked[c.Template]++
				}
			}
		}
		for id, v := range chosen {
			if v != 2 {
				return nil, "", ErrValidation(fmt.Sprintf("choice %d is not one of the product's", id))
			}
			chosen[id] = 1
		}
		for t := range specs {
			if picked[t] != 1 {
				return nil, "", ErrValidation("choose one size")
			}
		}
		m, err := loadStockModel(ctx, q, branchID, []int64{in.ItemID})
		if err != nil {
			return nil, "", err
		}
		need := m.need(in.ItemID, chosen, false)
		ids := make([]int64, 0, len(need))
		for id, per := range need {
			if per > 0 {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return nil, "", errWasteNoStock
		}
		slices.Sort(ids)
		for _, id := range ids {
			add(id, need[id]*int64(in.Portions))
		}
		label = strings.Join(parts, " · ")
	} else {
		if len(in.Lines) == 0 || len(in.Lines) > wasteLinesMax {
			return nil, "", ErrValidation("a waste has 1 to 20 stock items")
		}
		semis, err := loadSemis(ctx, q, mid, true)
		if err != nil {
			return nil, "", err
		}
		seen := map[int64]bool{}
		for _, x := range in.Lines {
			if seen[x.StockItemID] {
				return nil, "", ErrValidation("each stock item once")
			}
			seen[x.StockItemID] = true
			if x.UnitQty <= 0 || x.UnitQty > stockQtyMax {
				return nil, "", ErrValidation("every line needs how many")
			}
			var unit string
			if err := q.QueryRow(ctx, `SELECT unit FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
				x.StockItemID, mid).Scan(&unit); err != nil {
				if isNoRows(err) {
					return nil, "", ErrValidation("no such stock item")
				}
				return nil, "", err
			}
			var factor int64 = stock.Milli
			uname := unit
			if x.UnitID != nil {
				err := q.QueryRow(ctx, `SELECT name, factor FROM stock_units WHERE id=$1 AND stock_item_id=$2`, *x.UnitID, x.StockItemID).
					Scan(&uname, &factor)
				if isNoRows(err) {
					return nil, "", ErrValidation("no such unit")
				} else if err != nil {
					return nil, "", err
				}
			}
			qty := stock.MulDiv(x.UnitQty, factor, stock.Milli)
			if qty <= 0 || qty > stockQtyMax {
				return nil, "", ErrValidation("every line needs how many")
			}
			if _, ok := semis[x.StockItemID]; ok {
				// 不管库存的半成品 has no book: what it is made of goes out
				parts := stock.Expand(map[int64]int64{x.StockItemID: qty}, semis)
				pids := make([]int64, 0, len(parts))
				for id := range parts {
					pids = append(pids, id)
				}
				slices.Sort(pids)
				for _, id := range pids {
					if parts[id] > 0 {
						add(id, parts[id])
					}
				}
				continue
			}
			if x.BatchID != nil {
				var ok bool
				if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_batches WHERE id=$1 AND branch_id=$2 AND stock_item_id=$3)`,
					*x.BatchID, branchID, x.StockItemID).Scan(&ok); err != nil {
					return nil, "", err
				}
				if !ok {
					return nil, "", ErrValidation("no such batch")
				}
			}
			n := len(lines)
			add(x.StockItemID, qty)
			if len(lines) > n {
				l := &lines[len(lines)-1]
				l.unitID, l.unitName, l.unitQty, l.batch = x.UnitID, uname, x.UnitQty, x.BatchID
			}
		}
	}
	// a made-as-used semi so little that none of what it is made of comes
	// to anything: nothing goes out, and no empty write-off is posted
	// (review 5b80f72 B08-9)
	if len(lines) == 0 {
		return nil, "", errWasteNoStock
	}
	ids := make([]int64, len(lines))
	for i, l := range lines {
		ids[i] = l.item
	}
	names := map[int64][2]string{}
	if err := rowsEach(ctx, q, `SELECT id, name, unit FROM stock_items WHERE id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var n [2]string
		err := r.Scan(&id, &n[0], &n[1])
		names[id] = n
		return err
	}); err != nil {
		return nil, "", err
	}
	for i := range lines {
		l := &lines[i]
		l.name, l.unit = names[l.item][0], names[l.item][1]
		if l.unitName == "" {
			l.unitName = l.unit
		}
	}
	return lines, label, nil
}

type wasteLines []wasteLine

// batchesFree refuses a line that names a batch for more than the batch has
// left once the write-offs waiting for a manager are taken off it (the books
// locked). A write-off that waits moves nothing, so the batch was listed as
// expired with all of it left, "全部过期的一起报损" took the same batches again
// and the second write-off, approved too, came off the item's other batches:
// 1,000 ml expired, written off twice, emptied a book of 2,000 (review
// 21f1e0c F05a+F05b-14). A batch nobody waits on is as before: more than is
// left of it comes off the item's next batches.
func batchesFree(ctx context.Context, tx pgx.Tx, lines wasteLines) error {
	for _, l := range lines {
		if l.batch == nil {
			continue
		}
		var left, held int64
		var seq *int
		if err := tx.QueryRow(ctx, `SELECT b.left_qty, `+batchHeldSQL+`,
			(SELECT min(w.seq) FROM stock_doc_lines x JOIN stock_docs w ON w.id = x.doc_id
				WHERE x.batch_id = b.id AND w.kind = 'waste' AND w.status = 'waiting')
			FROM stock_batches b WHERE b.id=$1`, *l.batch).Scan(&left, &held, &seq); err != nil {
			return err
		}
		if held > 0 && l.qty > left-held {
			d := map[string]any{"name": l.name, "left": qtyWords(max(left-held, 0), l.unit)}
			if seq != nil {
				d["no"] = docNo("waste", *seq)
			}
			return ErrD(http.StatusConflict, "BATCH_HELD", "this batch is on a write-off that waits for a manager", d)
		}
	}
	return nil
}

// estimate prices the lines at the books given (the average cost, the last
// price past the book, KC4).
func (ls wasteLines) estimate(levels map[int64]levelInfo) int64 {
	var total int64
	for i := range ls {
		_, ls[i].amt = stock.Out(levels[ls[i].item].Level, ls[i].qty)
		total += ls[i].amt
	}
	return total
}

func wasteDocLines(ls wasteLines, costs bool) []StockDocLine {
	out := make([]StockDocLine, len(ls))
	for i, l := range ls {
		out[i] = StockDocLine{StockItemID: l.item, Name: l.name, Unit: l.unit, UnitName: l.unitName, UnitQty: l.unitQty, Qty: l.qty}
		if costs {
			amt := l.amt
			out[i].Amount = &amt
		}
	}
	return out
}

func wasteLimit(ctx context.Context, q Querier, branchID int64) (int64, error) {
	var limit int64 = 50000
	err := q.QueryRow(ctx, `SELECT waste_approve FROM inventory_settings WHERE branch_id=$1`, branchID).Scan(&limit)
	if isNoRows(err) {
		err = nil
	}
	return limit, err
}

// wasteWaits: a waste worth more than the store's line waits for a manager,
// unless a manager wrote it.
func wasteWaits(u *User, branchID, total, limit int64) bool {
	return limit > 0 && total > limit && !canManageStock(u, branchID)
}

// PreviewWaste is what a waste would take out and cost, without writing it.
func (a *App) PreviewWaste(ctx context.Context, u *User, branchID int64, in WasteInput) (*WastePreview, error) {
	lines, label, err := wasteBuild(ctx, a.DB, branchID, &in)
	if err != nil {
		return nil, err
	}
	levels, err := readLevels(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	total := lines.estimate(levels)
	limit, err := wasteLimit(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	costs := canCost(u, branchID)
	p := &WastePreview{ItemName: label, Lines: wasteDocLines(lines, costs), Wait: wasteWaits(u, branchID, total, limit)}
	if costs {
		p.Total, p.Limit = &total, &limit
	}
	return p, nil
}

// wasteWhat names a waste in a push: the product and its portions, or the
// first stock items.
func wasteWhat(item string, portions int, names []string) string {
	if item != "" {
		return fmt.Sprintf("%s × %d", item, portions)
	}
	if len(names) > 3 {
		return strings.Join(names[:3], "、") + "…"
	}
	return strings.Join(names, "、")
}

// CreateWaste writes a waste: at once, or waiting for a manager. The same
// idempotency key gives back the same waste.
func (a *App) CreateWaste(ctx context.Context, u *User, branchID int64, in WasteInput, idemKey string, actor Actor) (*Waste, error) {
	return a.createWaste(ctx, u, branchID, in, idemKey, actor, nil, false)
}

// createWaste: hook runs once the waste is written (a staff ask it settles,
// whose photos it takes: askPhotos).
func (a *App) createWaste(ctx context.Context, u *User, branchID int64, in WasteInput, idemKey string, actor Actor, hook docHook,
	askPhotos bool) (*Waste, error) {
	sent, goods := hashJSON(in), sentGoods{books: sentBooks([]any{in.ReasonID, in.ItemID, in.ChoiceIDs, in.Portions}, in.Lines)}
	for _, l := range in.Lines {
		goods.add(l.StockItemID, l.UnitID, l.UnitQty)
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > wasteNoteMax {
		return nil, ErrValidation("the note is up to 200 characters")
	}
	in.PhotoIDs = slices.Compact(slices.Sorted(slices.Values(in.PhotoIDs)))
	if len(in.PhotoIDs) > wastePhotosMax {
		return nil, ErrValidation("at most 3 photos")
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
	if err := seedWasteReasons(ctx, a.DB, mid); err != nil {
		return nil, err
	}
	var code string
	var photo bool
	err = a.DB.QueryRow(ctx, `SELECT COALESCE(code, ''), photo FROM waste_reasons WHERE id=$1 AND merchant_id=$2 AND NOT archived
		AND `+wasteFormReasons, in.ReasonID, mid).Scan(&code, &photo)
	if isNoRows(err) {
		return nil, ErrValidation("choose a reason")
	} else if err != nil {
		return nil, err
	}
	if photo && len(in.PhotoIDs) == 0 && !askPhotos {
		return nil, Err(http.StatusUnprocessableEntity, "PHOTO_REQUIRED", "this reason needs a photo")
	}
	if code == "other" && in.Note == "" {
		return nil, Err(http.StatusUnprocessableEntity, "NOTE_REQUIRED", "say what happened")
	}
	var key *string
	if idemKey != "" {
		k := fmt.Sprintf("%d:waste:%s", branchID, idemKey)
		key = &k
	}
	var docID, seq int64
	var wait bool
	var what string
	onWork := u != nil && u.Entry == EntryWork
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if docID, err = stockDocSent(ctx, tx, key, sent, goods); err != nil || docID != 0 {
			return err
		}
		lines, label, err := wasteBuild(ctx, tx, branchID, &in)
		if err != nil {
			return err
		}
		ids := make([]int64, len(lines))
		names := make([]string, len(lines))
		for i, l := range lines {
			ids[i], names[i] = l.item, l.name
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		if err := batchesFree(ctx, tx, lines); err != nil {
			return err
		}
		total := lines.estimate(levels)
		limit, err := wasteLimit(ctx, tx, branchID)
		if err != nil {
			return err
		}
		wait = wasteWaits(u, branchID, total, limit)
		n, err := nextDocSeq(ctx, tx, branchID, "waste")
		if err != nil {
			return err
		}
		seq = int64(n)
		var item *int64
		var portions *int
		if in.ItemID != 0 {
			item, portions = &in.ItemID, &in.Portions
		}
		if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, note, total, idem, created_by, reason_id,
				item_id, item_name, portions, on_work, idem_hash, idem_books)
			VALUES ($1, 'waste', $2, 'waiting', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id`,
			branchID, seq, in.Note, total, key, nullID(actor.ID), in.ReasonID, item, label, portions, onWork, sent, goods.books).Scan(&docID); err != nil {
			return err
		}
		if err := useTemplate(ctx, tx, branchID, docID, "waste", in.TemplateID, actor); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, sort,
				batch_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, l.amt, i, l.batch); err != nil {
				return err
			}
		}
		if len(in.PhotoIDs) > 0 {
			var by *int64
			if u != nil {
				by = &u.ID
			}
			tag, err := tx.Exec(ctx, `UPDATE stock_photos SET doc_id=$1 WHERE id = ANY($2) AND branch_id=$3 AND doc_id IS NULL AND request_id IS NULL
				AND ($4::bigint IS NULL OR created_by=$4)`, docID, in.PhotoIDs, branchID, by)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != int64(len(in.PhotoIDs)) {
				return ErrValidation("no such photo")
			}
		}
		if hook != nil {
			if err := hook(ctx, tx, docID, docNo("waste", int(seq))); err != nil {
				return err
			}
		}
		what = wasteWhat(label, in.Portions, names)
		if !wait {
			return postWaste(ctx, tx, branchID, docID, docNo("waste", int(seq)), actor)
		}
		// who manages the stock hears of it
		who, err := stockPeople(ctx, tx, branchID, PermInventoryManage)
		if err != nil {
			return err
		}
		who = slices.DeleteFunc(who, func(id int64) bool { return id == actor.ID })
		by := ""
		if u != nil {
			by = cmp.Or(u.DisplayName, u.Username)
		}
		return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.waste", BodyKey: "sys.push.kc.waste_body",
			Args: []string{"no", docNo("waste", int(seq)), "what", what, "by", by}, Tag: fmt.Sprintf("stock-waste-%d", docID),
			URL: "/merchant/stock/waste"})
	})
	if err != nil {
		return nil, err
	}
	return a.WasteOne(ctx, u, branchID, docID)
}

// postWaste takes a waste's lines out at the average cost of now (KC4): one
// move each, the lines and the total at what they went out at.
func postWaste(ctx context.Context, tx pgx.Tx, branchID, docID int64, no string, actor Actor) error {
	type line struct {
		id, item, qty int64
		batch         *int64
	}
	var lines []line
	if err := rowsEach(ctx, tx, `SELECT id, stock_item_id, qty, batch_id FROM stock_doc_lines WHERE doc_id=$1 ORDER BY sort, id`, []any{docID},
		func(r pgx.Rows) error {
			var l line
			err := r.Scan(&l.id, &l.item, &l.qty, &l.batch)
			lines = append(lines, l)
			return err
		}); err != nil {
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
	user := moveUser(actor)
	var total int64
	for _, l := range lines {
		lv := levels[l.item]
		var out int64
		lv.Level, out = stock.Out(lv.Level, l.qty)
		levels[l.item] = lv
		doc := docID
		if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "waste", qty: -l.qty, amount: -out,
			docID: &doc, userID: user, note: no, idem: fmt.Sprintf("waste-doc:%d", l.id), batch: l.batch}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_doc_lines SET amount=$2 WHERE id=$1`, l.id, out); err != nil {
			return err
		}
		total += out
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='posted', posted_at=now(), posted_by=$2, total=$3 WHERE id=$1`,
		docID, moveUser(actor), total); err != nil {
		return err
	}
	return branchChanged(ctx, tx, branchID)
}

var errWasteClosed = Err(http.StatusConflict, "WASTE_CLOSED", "the waste was decided already")

// lockWaste locks a waste of the store: its status, number, maker, when it
// took effect.
func lockWaste(ctx context.Context, tx pgx.Tx, branchID, docID int64) (status string, seq int, by *int64, posted *time.Time, err error) {
	err = tx.QueryRow(ctx, `SELECT status, seq, created_by, posted_at FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='waste'
		FOR UPDATE`, docID, branchID).Scan(&status, &seq, &by, &posted)
	if isNoRows(err) {
		err = ErrNotFound
	}
	return
}

// ApproveWaste lets a waiting waste take effect, at the average cost of now.
func (a *App) ApproveWaste(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*Waste, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		status, seq, _, _, err := lockWaste(ctx, tx, branchID, docID)
		if err != nil {
			return err
		}
		if status != "waiting" {
			return errWasteClosed
		}
		return postWaste(ctx, tx, branchID, docID, docNo("waste", seq), actor)
	})
	if err != nil {
		return nil, err
	}
	return a.WasteOne(ctx, u, branchID, docID)
}

// RejectWaste sends a waiting waste back, saying why; its maker hears of it.
func (a *App) RejectWaste(ctx context.Context, u *User, branchID, docID int64, note string, actor Actor) (*Waste, error) {
	note = strings.TrimSpace(note)
	if note == "" || utf8.RuneCountInString(note) > wasteNoteMax {
		return nil, ErrValidation("say why, in up to 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		status, seq, by, _, err := lockWaste(ctx, tx, branchID, docID)
		if err != nil {
			return err
		}
		if status != "waiting" {
			return errWasteClosed
		}
		var item string
		var portions *int
		var work bool
		if err := tx.QueryRow(ctx, `UPDATE stock_docs SET status='rejected', reject_note=$2, voided_at=now(), voided_by=$3 WHERE id=$1
			RETURNING item_name, portions, on_work`, docID, note, nullID(actor.ID)).Scan(&item, &portions, &work); err != nil {
			return err
		}
		if by == nil || *by == actor.ID {
			return nil
		}
		var names []string
		if err := rowsEach(ctx, tx, `SELECT s.name FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id
			WHERE l.doc_id=$1 ORDER BY l.sort, l.id`, []any{docID}, func(r pgx.Rows) error {
			var n string
			err := r.Scan(&n)
			names = append(names, n)
			return err
		}); err != nil {
			return err
		}
		n := 0
		if portions != nil {
			n = *portions
		}
		url := "/merchant/stock/waste"
		if work {
			url = "/work?tab=me"
		}
		return pushStock(ctx, tx, []int64{*by}, PushMessage{TitleKey: "sys.push.kc.waste_back", BodyKey: "sys.push.kc.waste_back_body",
			Args: []string{"no", docNo("waste", seq), "what", wasteWhat(item, n, names), "note", note},
			Tag:  fmt.Sprintf("stock-waste-%d", docID), URL: url})
	})
	if err != nil {
		return nil, err
	}
	return a.WasteOne(ctx, u, branchID, docID)
}

// DropWaste takes back a waste that waits: by its maker, or by a manager.
func (a *App) DropWaste(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*Waste, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		status, _, by, _, err := lockWaste(ctx, tx, branchID, docID)
		if err != nil {
			return err
		}
		if status != "waiting" {
			return errWasteClosed
		}
		if !canManageStock(u, branchID) && (u == nil || by == nil || *by != u.ID) {
			return errStockForbidden
		}
		_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now(), voided_by=$2 WHERE id=$1`, docID, nullID(actor.ID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.WasteOne(ctx, u, branchID, docID)
}

// UndoWaste undoes a waste that took effect, within 7 days by a manager,
// within 10 minutes of writing it by who wrote it (Q8): each stock item
// comes back at what it went out at (as a void's giving back does), a book
// below zero made good with a cost adjustment; the waste's moves stay.
func (a *App) UndoWaste(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*Waste, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		status, seq, by, posted, err := lockWaste(ctx, tx, branchID, docID)
		if err != nil {
			return err
		}
		if !canManageStock(u, branchID) {
			var at time.Time
			if err := tx.QueryRow(ctx, `SELECT created_at FROM stock_docs WHERE id=$1`, docID).Scan(&at); err != nil {
				return err
			}
			if by == nil || *by != u.ID {
				return errStockForbidden
			}
			if time.Since(at) > wasteSelfUndo {
				return errWasteUndoLate
			}
		}
		if status == "voided" && posted != nil {
			return Err(http.StatusConflict, "DOC_UNDONE", "the waste was undone already")
		}
		if status != "posted" || posted == nil {
			return Err(http.StatusConflict, "WASTE_NOT_POSTED", "only a waste that took effect is undone")
		}
		if time.Since(*posted) > wasteUndoDays*24*time.Hour {
			return Err(http.StatusConflict, "WASTE_TOO_LATE", "a waste can be undone for 7 days")
		}
		type out struct{ line, item, qty, amt int64 }
		var outs []out
		// a failed delivery's (SB5) went out in many moves, its lines what they add up to
		if err := rowsEach(ctx, tx, `SELECT l.id, l.stock_item_id, COALESCE(-m.qty, l.qty), COALESCE(-m.amount, l.amount) FROM stock_doc_lines l
			LEFT JOIN stock_moves m ON m.idem = 'waste-doc:' || l.id WHERE l.doc_id=$1 ORDER BY l.sort, l.id`, []any{docID}, func(r pgx.Rows) error {
			var o out
			err := r.Scan(&o.line, &o.item, &o.qty, &o.amt)
			outs = append(outs, o)
			return err
		}); err != nil {
			return err
		}
		ids := make([]int64, len(outs))
		for i, o := range outs {
			ids[i] = o.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		user, no := moveUser(actor), docNo("waste", seq)
		for _, o := range outs {
			lv := levels[o.item]
			var adj int64
			lv.Level, adj = stock.In(lv.Level, o.qty, o.amt, false)
			levels[o.item] = lv
			doc := docID
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: o.item, kind: "waste_back", qty: o.qty, amount: o.amt,
				docID: &doc, userID: user, note: no, idem: fmt.Sprintf("waste-back:%d", o.line)}); err != nil {
				return err
			}
			if adj != 0 {
				if err := postMove(ctx, tx, stockMove{branch: branchID, item: o.item, kind: "cost_adjust", amount: adj,
					docID: &doc, userID: user, note: no, idem: fmt.Sprintf("waste-back:%d:adj", o.line)}); err != nil {
					return err
				}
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
	return a.WasteOne(ctx, u, branchID, docID)
}

// ---- reading wastes ----

// Waste is a waste with its lines and photos. Amounts show to who may see
// costs; while it waits they are estimates.
type Waste struct {
	ID         int64          `json:"id"`
	No         string         `json:"no"`
	Status     string         `json:"status"`
	Reason     WasteReason    `json:"reason"`
	ItemName   string         `json:"item_name"`
	Portions   *int           `json:"portions"`
	Note       string         `json:"note"`
	RejectNote string         `json:"reject_note"`
	Total      *int64         `json:"total"`
	By         string         `json:"by"`
	Mine       bool           `json:"mine"`
	CreatedAt  time.Time      `json:"created_at"`
	PostedAt   *time.Time     `json:"posted_at"`
	PostedBy   string         `json:"posted_by"`
	VoidedAt   *time.Time     `json:"voided_at"`
	VoidedBy   string         `json:"voided_by"`
	UndoUntil  *time.Time     `json:"undo_until,omitempty"`
	Photos     []int64        `json:"photos"`
	Lines      []StockDocLine `json:"lines"`
	// a failed delivery's that came back (docs/FAIL_WASTE_STATS_DESIGN.md
	// §3.3): the order, and its goods wasted and put back
	Order *WasteOrder `json:"order,omitempty"`
	Goods []FailGood  `json:"goods,omitempty"`
	// an order made again's (换骑手重做, docs/RIDER_SWAP_DESIGN.md §4.9):
	// the order, the rider who carried the portion and what they did with it
	Swap *WasteSwap `json:"swap,omitempty"`
}

// WasteSwap is the order made again a waste of 换骑手重做 was written for.
type WasteSwap struct {
	OrderID int64  `json:"order_id"`
	No      string `json:"no"`
	Rider   string `json:"rider"`
	Old     string `json:"old"`
}

// WasteOrder is the failed delivery a waste came back with: why it was
// closed (the close's code; its words for "other"), whose fault, who
// delivered it last (a rider, or a courier service).
type WasteOrder struct {
	ID     int64  `json:"id"`
	No     string `json:"no"`
	Code   string `json:"code"`
	Reason string `json:"reason,omitempty"`
	Fault  string `json:"fault"`
	Rider  string `json:"rider,omitempty"`
}

// VoidWaste is a 退货损耗: the portions of a void made before they were voided.
type VoidWaste struct {
	VoidID  int64     `json:"void_id"`
	OrderNo string    `json:"order_no"`
	Name    string    `json:"name"`
	Qty     int       `json:"qty"`
	At      time.Time `json:"at"`
	Amount  *int64    `json:"amount"`
	By      string    `json:"by"`
}

// WasteList is the store's latest wastes, the latest 退货损耗 and how many
// wait for a manager.
type WasteList struct {
	Wastes  []Waste     `json:"wastes"`
	Voids   []VoidWaste `json:"voids"`
	Waiting int         `json:"waiting"`
}

const personName = `COALESCE(NULLIF(%[1]s.display_name, ''), %[1]s.username, '')`

func wasteDocs(ctx context.Context, q Querier, u *User, branchID int64, where string, limit int, args ...any) ([]Waste, error) {
	costs, manage := canCost(u, branchID), canManageStock(u, branchID)
	rows, err := q.Query(ctx, `SELECT d.id, d.seq, d.status, d.note, d.reject_note, d.total, d.item_name, d.portions, d.created_by,
		`+fmt.Sprintf(personName, "u")+`, d.created_at, d.posted_at, `+fmt.Sprintf(personName, "pu")+`, d.voided_at, `+fmt.Sprintf(personName, "vu")+`,
		r.id, COALESCE(r.code, ''), r.name, r.photo, r.wasted, r.archived,
		d.fail_order_id, COALESCE(o.public_no, ''), COALESCE(o.close_reason, ''), COALESCE(o.fail_fault, ''), COALESCE(fr.who, ''), d.goods,
		sw.order_id, COALESCE(so.public_no, ''), `+fmt.Sprintf(personName, "su")+`, COALESCE(sw.remake_old, '')
		FROM stock_docs d JOIN waste_reasons r ON r.id = d.reason_id LEFT JOIN users u ON u.id = d.created_by
		LEFT JOIN rider_swaps sw ON sw.id = d.swap_id LEFT JOIN orders so ON so.id = sw.order_id LEFT JOIN users su ON su.id = sw.from_rider_id
		LEFT JOIN users pu ON pu.id = d.posted_by LEFT JOIN users vu ON vu.id = d.voided_by
		LEFT JOIN orders o ON o.id = d.fail_order_id
		LEFT JOIN LATERAL (SELECT CASE WHEN f.rider_id IS NULL THEN j.service ELSE `+fmt.Sprintf(personName, "ru")+` END AS who FROM delivery_fails f
			LEFT JOIN users ru ON ru.id = f.rider_id LEFT JOIN courier_jobs j ON j.id = f.courier_job_id
			WHERE f.order_id = d.fail_order_id ORDER BY f.id DESC LIMIT 1) fr ON d.fail_order_id IS NOT NULL
		WHERE d.branch_id=$1 AND d.kind='waste' AND `+where+` ORDER BY d.id DESC LIMIT `+fmt.Sprint(limit), append([]any{branchID}, args...)...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Waste, error) {
		w := Waste{Photos: []int64{}, Lines: []StockDocLine{}}
		var seq int
		var total int64
		var by *int64
		var orderID *int64
		var orderNo, closeReason, fault, rider string
		var goods []byte
		var swapOrder *int64
		var sw WasteSwap
		err := r.Scan(&w.ID, &seq, &w.Status, &w.Note, &w.RejectNote, &total, &w.ItemName, &w.Portions, &by, &w.By, &w.CreatedAt,
			&w.PostedAt, &w.PostedBy, &w.VoidedAt, &w.VoidedBy, &w.Reason.ID, &w.Reason.Code, &w.Reason.Name, &w.Reason.Photo,
			&w.Reason.Wasted, &w.Reason.Archived, &orderID, &orderNo, &closeReason, &fault, &rider, &goods,
			&swapOrder, &sw.No, &sw.Rider, &sw.Old)
		if err != nil {
			return w, err
		}
		if orderID != nil {
			w.Order = &WasteOrder{ID: *orderID, No: orderNo, Fault: fault, Rider: rider, Code: strings.TrimPrefix(closeReason, "fail_")}
			if !strings.HasPrefix(closeReason, "fail_") {
				w.Order.Code, w.Order.Reason = "other", closeReason
			}
		}
		if swapOrder != nil {
			sw.OrderID = *swapOrder
			w.Swap = &sw
		}
		if len(goods) > 0 && (w.Order != nil || w.Swap != nil) {
			if err := json.Unmarshal(goods, &w.Goods); err != nil {
				return w, err
			}
		}
		w.No = docNo("waste", seq)
		w.Mine = u != nil && by != nil && *by == u.ID
		if costs {
			w.Total = &total
		}
		// a manager for 7 days; who wrote it for 10 minutes (Q8)
		if manage && w.Status == "posted" && w.PostedAt != nil {
			if until := w.PostedAt.Add(wasteUndoDays * 24 * time.Hour); time.Now().Before(until) {
				w.UndoUntil = &until
			}
		} else if w.Mine && w.Status == "posted" && w.PostedAt != nil {
			if until := w.CreatedAt.Add(wasteSelfUndo); time.Now().Before(until) {
				w.UndoUntil = &until
			}
		}
		return w, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, w := range out {
		idx[w.ID], ids[i] = i, w.ID
	}
	if err := rowsEach(ctx, q, `SELECT l.doc_id, l.stock_item_id, s.name, s.unit, l.unit_name, l.unit_qty, l.qty, l.amount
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
		}); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT doc_id, id FROM stock_photos WHERE doc_id = ANY($1) ORDER BY id`, []any{ids}, func(r pgx.Rows) error {
		var did, id int64
		if err := r.Scan(&did, &id); err != nil {
			return err
		}
		out[idx[did]].Photos = append(out[idx[did]].Photos, id)
		return nil
	})
	return out, err
}

func (a *App) WasteOne(ctx context.Context, u *User, branchID, docID int64) (*Waste, error) {
	ws, err := wasteDocs(ctx, a.DB, u, branchID, "d.id=$2", 1, docID)
	if err != nil {
		return nil, err
	}
	if len(ws) == 0 {
		return nil, ErrNotFound
	}
	return &ws[0], nil
}

// StockWastes are the store's latest wastes and 退货损耗 (the back office), or
// the person's own latest wastes (mine: the workbench).
func (a *App) StockWastes(ctx context.Context, u *User, branchID int64, mine bool) (*WasteList, error) {
	out := &WasteList{Voids: []VoidWaste{}}
	var err error
	if mine {
		var me int64
		if u != nil {
			me = u.ID
		}
		out.Wastes, err = wasteDocs(ctx, a.DB, u, branchID, "d.created_by=$2 AND d.fail_order_id IS NULL AND d.swap_id IS NULL", 10, me)
		return out, err
	}
	if out.Wastes, err = wasteDocs(ctx, a.DB, u, branchID, "true", 100); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_docs WHERE branch_id=$1 AND kind='waste' AND status='waiting'`, branchID).
		Scan(&out.Waiting); err != nil {
		return nil, err
	}
	costs := canCost(u, branchID)
	err = rowsEach(ctx, a.DB, `SELECT v.id, o.public_no, v.name, v.qty, v.created_at, x.amt, `+fmt.Sprintf(personName, "u")+`
		FROM (SELECT split_part(m.idem, ':', 3)::bigint AS line, max(m.order_id) AS order_id, -sum(m.amount) AS amt FROM stock_moves m
			WHERE m.branch_id=$1 AND m.kind='void_waste' AND m.created_at > now() - interval '30 days' GROUP BY 1) x
		JOIN order_voids v ON v.item_id = x.line AND v.order_id = x.order_id JOIN orders o ON o.id = v.order_id
		LEFT JOIN users u ON u.id = v.voided_by ORDER BY v.created_at DESC, v.id DESC LIMIT 50`, []any{branchID}, func(r pgx.Rows) error {
		var v VoidWaste
		var amt int64
		if err := r.Scan(&v.VoidID, &v.OrderNo, &v.Name, &v.Qty, &v.At, &amt, &v.By); err != nil {
			return err
		}
		if costs {
			v.Amount = &amt
		}
		out.Voids = append(out.Voids, v)
		return nil
	})
	return out, err
}

// ---- photos ----

// AddStockPhoto keeps a photo for a waste about to be written.
func (a *App) AddStockPhoto(ctx context.Context, u *User, branchID int64, up Upload) (int64, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return 0, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	f, err := a.placePhoto(ctx, "stock_photo", branchID, up)
	if err != nil {
		return 0, err
	}
	var by *int64
	if u != nil {
		by = &u.ID
	}
	var id int64
	err = a.DB.QueryRow(ctx, `INSERT INTO stock_photos (branch_id, image, object, created_by, small, small_object) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		branchID, f.Data, f.Object, by, f.Small, f.SmallObject).Scan(&id)
	return id, err
}

// StockPhotoFile answers a photo of the store's.
func (a *App) StockPhotoFile(ctx context.Context, branchID, id int64, small bool) (File, error) {
	// a transfer's photos (taken by the store taking it in) show to both its stores
	return a.photoBy(ctx, ErrNotFound, small, "", `SELECT %s FROM stock_photos p WHERE p.id=$1 AND (p.branch_id=$2
		OR EXISTS (SELECT 1 FROM stock_docs d WHERE d.id = p.doc_id AND d.kind = 'transfer' AND $2 IN (d.branch_id, d.other_branch)))`, id, branchID)
}

// ---- the report (§11) ----

// WasteReport is this week's waste (Monday on, in the store's time) next to
// last week's: by reason (退货损耗 as one more), by stock item, by person;
// what waits; what was bought this week. Amounts to who may see costs.
type WasteReport struct {
	From          time.Time        `json:"from"`
	FromDay       string           `json:"from_day"`
	ToDay         string           `json:"to_day,omitempty"`
	Days          int              `json:"days"`
	Total         *int64           `json:"total"`
	LastTotal     *int64           `json:"last_total"`
	Purchases     *int64           `json:"purchases"`
	Waiting       int              `json:"waiting"`
	WaitingAmount *int64           `json:"waiting_amount"`
	Voids         int              `json:"voids"`
	VoidAmount    *int64           `json:"void_amount"`
	Reasons       []WasteReportRow `json:"reasons"`
	Items         []WasteItemRow   `json:"items"`
	People        []WastePersonRow `json:"people"`
}

type WasteReportRow struct {
	Reason WasteReason `json:"reason"`
	N      int         `json:"n"`
	Amount *int64      `json:"amount"`
}

type WasteItemRow struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	Qty         int64  `json:"qty"`
	Amount      *int64 `json:"amount"`
}

type WastePersonRow struct {
	Name   string `json:"name"`
	N      int    `json:"n"`
	Amount *int64 `json:"amount"`
}

// weekStart is the Monday 00:00 of the week of now, in loc.
func weekStart(now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

func (a *App) WasteReport(ctx context.Context, u *User, branchID int64, now time.Time) (*WasteReport, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	from := weekStart(now, b.location())
	return a.wasteReport(ctx, u, branchID, from, now, from.AddDate(0, 0, -7), int(now.Sub(from).Hours()/24)+1, 5)
}

// WasteRange is the waste report of the store's days from..to (报表 → 损耗),
// next to as many days before them.
func (a *App) WasteRange(ctx context.Context, u *User, branchID int64, from, to string) (*WasteReport, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	start, end, err := stockPeriod(b, from, to)
	if err != nil {
		return nil, err
	}
	days := int(end.Sub(start).Hours()/24 + 0.5)
	r, err := a.wasteReport(ctx, u, branchID, start, end, start.AddDate(0, 0, -days), days, 30)
	if err == nil {
		r.ToDay = to
	}
	return r, err
}

// wasteReport is the waste from..now, next to last..from; the stock items
// that lost the most, so many of them.
func (a *App) wasteReport(ctx context.Context, u *User, branchID int64, from, now, last time.Time, days, items int) (*WasteReport, error) {
	r := &WasteReport{From: from, FromDay: from.Format("2006-01-02"), Days: days, Reasons: []WasteReportRow{}, Items: []WasteItemRow{},
		People: []WastePersonRow{}}
	costs := canCost(u, branchID)
	show := func(v int64) *int64 {
		if !costs {
			return nil
		}
		return &v
	}
	var total, lastTotal, purchases, waitAmt, voidAmt int64
	if err := a.DB.QueryRow(ctx, `SELECT
		COALESCE(-sum(amount) FILTER (WHERE created_at >= $2), 0), COALESCE(-sum(amount) FILTER (WHERE created_at < $2), 0)
		FROM stock_moves WHERE branch_id=$1 AND kind IN ('waste', 'waste_back', 'void_waste', 'fail_waste') AND created_at >= $3 AND created_at < $4`,
		branchID, from, last, now).Scan(&total, &lastTotal); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(m.amount), 0) FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id
		WHERE m.branch_id=$1 AND m.kind='receive' AND m.qty > 0 AND d.kind='receive' AND m.created_at >= $2 AND m.created_at < $3`,
		branchID, from, now).Scan(&purchases); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(total), 0) FROM stock_docs WHERE branch_id=$1 AND kind='waste'
		AND status='waiting'`, branchID).Scan(&r.Waiting, &waitAmt); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(v.qty), 0), COALESCE(sum(x.amt), 0)
		FROM (SELECT split_part(m.idem, ':', 3)::bigint AS line, max(m.order_id) AS order_id, -sum(m.amount) AS amt FROM stock_moves m
			WHERE m.branch_id=$1 AND m.kind='void_waste' AND m.created_at >= $2 AND m.created_at < $3 GROUP BY 1) x
		LEFT JOIN order_voids v ON v.item_id = x.line AND v.order_id = x.order_id`, branchID, from, now).Scan(&r.Voids, &voidAmt); err != nil {
		return nil, err
	}
	r.Total, r.LastTotal, r.Purchases, r.WaitingAmount, r.VoidAmount = show(total), show(lastTotal), show(purchases), show(waitAmt), show(voidAmt)
	// by reason: what went out this week (an undoing nets its waste); a
	// waste counts once while it stands
	if err := rowsEach(ctx, a.DB, `SELECT rs.id, COALESCE(rs.code, ''), rs.name, rs.photo, rs.wasted, rs.archived,
			count(DISTINCT d.id) FILTER (WHERE d.status = 'posted' AND m.kind IN ('waste', 'fail_waste')), -sum(m.amount)
		FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id JOIN waste_reasons rs ON rs.id = d.reason_id
		WHERE m.branch_id=$1 AND m.kind IN ('waste', 'waste_back', 'fail_waste') AND m.created_at >= $2 AND m.created_at < $3
		GROUP BY rs.id ORDER BY 8 DESC, rs.sort`, []any{branchID, from, now}, func(row pgx.Rows) error {
		var x WasteReportRow
		var amt int64
		if err := row.Scan(&x.Reason.ID, &x.Reason.Code, &x.Reason.Name, &x.Reason.Photo, &x.Reason.Wasted, &x.Reason.Archived, &x.N, &amt); err != nil {
			return err
		}
		x.Amount = show(amt)
		r.Reasons = append(r.Reasons, x)
		return nil
	}); err != nil {
		return nil, err
	}
	if r.Voids > 0 || voidAmt != 0 {
		r.Reasons = append(r.Reasons, WasteReportRow{Reason: WasteReason{Code: "void", Wasted: true}, N: r.Voids, Amount: show(voidAmt)})
	}
	// lost on the way (途中损耗, §12): the store that bears it, when taken in
	var transitN int
	var transitAmt, transitLast int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE d.received_at >= $2),
		COALESCE(sum(x.lost) FILTER (WHERE d.received_at >= $2), 0), COALESCE(sum(x.lost) FILTER (WHERE d.received_at < $2), 0)
		FROM stock_docs d JOIN LATERAL (SELECT sum(l.amount - l.got_amount) AS lost, sum(l.qty - l.got) AS gone FROM stock_doc_lines l
			WHERE l.doc_id = d.id) x ON x.gone > 0
		WHERE d.kind = 'transfer' AND d.status = 'done' AND (CASE d.loss_by WHEN 'to' THEN d.other_branch ELSE d.branch_id END) = $1
		AND d.received_at >= $3 AND d.received_at < $4`, branchID, from, last, now).Scan(&transitN, &transitAmt, &transitLast); err != nil {
		return nil, err
	}
	if transitN > 0 || transitAmt != 0 || transitLast != 0 {
		total, lastTotal = total+transitAmt, lastTotal+transitLast
		r.Total, r.LastTotal = show(total), show(lastTotal)
		if transitN > 0 || transitAmt != 0 {
			r.Reasons = append(r.Reasons, WasteReportRow{Reason: WasteReason{Code: "transit", Wasted: true}, N: transitN, Amount: show(transitAmt)})
		}
	}
	if costs {
		slices.SortStableFunc(r.Reasons, func(x, y WasteReportRow) int { return int(*y.Amount - *x.Amount) })
	} else {
		slices.SortStableFunc(r.Reasons, func(x, y WasteReportRow) int { return y.N - x.N })
	}
	order := "5 DESC"
	if !costs {
		order = "count(*) DESC"
	}
	if err := rowsEach(ctx, a.DB, `SELECT m.stock_item_id, s.name, s.unit, -sum(m.qty), -sum(m.amount)
		FROM stock_moves m JOIN stock_items s ON s.id = m.stock_item_id
		WHERE m.branch_id=$1 AND m.kind IN ('waste', 'waste_back', 'void_waste', 'fail_waste') AND m.created_at >= $2 AND m.created_at < $3
		GROUP BY 1, 2, 3 HAVING sum(m.qty) <> 0 OR sum(m.amount) <> 0 ORDER BY `+order+`, 1 LIMIT $4`, []any{branchID, from, now, items},
		func(row pgx.Rows) error {
			var x WasteItemRow
			var amt int64
			if err := row.Scan(&x.StockItemID, &x.Name, &x.Unit, &x.Qty, &amt); err != nil {
				return err
			}
			x.Amount = show(amt)
			r.Items = append(r.Items, x)
			return nil
		}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT `+fmt.Sprintf(personName, "u")+`, count(DISTINCT d.id) FILTER (WHERE d.status = 'posted'
			AND m.kind IN ('waste', 'fail_waste')), -sum(m.amount)
		FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id LEFT JOIN users u ON u.id = d.created_by
		WHERE m.branch_id=$1 AND m.kind IN ('waste', 'waste_back', 'fail_waste') AND m.created_at >= $2 AND m.created_at < $3
		GROUP BY d.created_by, 1 ORDER BY 3 DESC, 2 DESC LIMIT 10`, []any{branchID, from, now}, func(row pgx.Rows) error {
		var x WastePersonRow
		var amt int64
		if err := row.Scan(&x.Name, &x.N, &amt); err != nil {
			return err
		}
		x.Amount = show(amt)
		r.People = append(r.People, x)
		return nil
	})
	return r, err
}
