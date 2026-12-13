package app

// 常报的 and 报错了自己撤 (docs/INVENTORY_FORM_DESIGN.md §8, Q7, Q8): a
// write-off starts from 8 cells, the store's pinned first, then what it
// wrote off most in the last 30 days (stock items and products), each stock
// item with the amounts the store usually writes (300 ml, 半盒, 1 盒); and
// the person's write-offs of today, those of the last 10 minutes undone by
// the person (a manager's 7 days stay as they were).

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	wasteCells     = 8
	wasteAmounts   = 3
	wasteSelfUndo  = 10 * time.Minute
	wasteQuickDays = 30
	wasteAmtDays   = 90
)

var errWasteUndoLate = Err(http.StatusForbidden, "WASTE_UNDO_LATE", "past 10 minutes, a manager undoes a write-off")

// QuickAmount is an amount a store usually writes off of a stock item.
type QuickAmount struct {
	UnitID   *int64 `json:"unit_id"`
	UnitQty  int64  `json:"unit_qty"`
	UnitName string `json:"unit_name"`
}

// QuickCell is one of a write-off's first cells: a stock item or a product.
type QuickCell struct {
	StockItemID *int64        `json:"stock_item_id,omitempty"`
	ItemID      *int64        `json:"item_id,omitempty"`
	Name        string        `json:"name"`
	Unit        string        `json:"unit"`
	Pinned      bool          `json:"pinned"`
	Amounts     []QuickAmount `json:"amounts"`
}

// WasteQuick is what a write-off starts from: the cells and the person's
// write-offs of today at the store.
type WasteQuick struct {
	Cells []QuickCell `json:"cells"`
	Mine  []Waste     `json:"mine"`
}

func (a *App) WasteQuick(ctx context.Context, u *User, branchID int64) (*WasteQuick, error) {
	out := &WasteQuick{Cells: []QuickCell{}, Mine: []Waste{}}
	type key struct {
		stock bool
		id    int64
	}
	seen := map[key]bool{}
	add := func(c QuickCell) {
		k := key{c.StockItemID != nil, 0}
		if c.StockItemID != nil {
			k.id = *c.StockItemID
		} else {
			k.id = *c.ItemID
		}
		if seen[k] || len(out.Cells) >= wasteCells {
			return
		}
		seen[k] = true
		c.Amounts = []QuickAmount{}
		out.Cells = append(out.Cells, c)
	}
	// pinned, in their order
	if err := rowsEach(ctx, a.DB, `SELECT p.stock_item_id, p.item_id, COALESCE(s.name, i.name), COALESCE(s.unit, '')
		FROM waste_pins p LEFT JOIN stock_items s ON s.id = p.stock_item_id LEFT JOIN menu_items i ON i.id = p.item_id
		WHERE p.branch_id=$1 AND NOT COALESCE(s.archived, i.archived, false) ORDER BY p.sort`, []any{branchID}, func(r pgx.Rows) error {
		c := QuickCell{Pinned: true}
		if err := r.Scan(&c.StockItemID, &c.ItemID, &c.Name, &c.Unit); err != nil {
			return err
		}
		add(c)
		return nil
	}); err != nil {
		return nil, err
	}
	// the most written off in the last 30 days: stock items as written, products taken apart
	if err := rowsEach(ctx, a.DB, `SELECT x.stock_item_id, x.item_id, x.name, x.unit FROM (
			SELECT l.stock_item_id, NULL::bigint AS item_id, s.name, s.unit, count(DISTINCT d.id) AS n, max(d.created_at) AS at
			FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id JOIN stock_items s ON s.id = l.stock_item_id
			WHERE d.branch_id=$1 AND d.kind='waste' AND d.item_id IS NULL AND d.status IN ('waiting', 'posted')
				AND d.created_at >= now() - make_interval(days => $2) AND l.sub_for IS NULL AND NOT s.archived
			GROUP BY l.stock_item_id, s.name, s.unit
			UNION ALL
			SELECT NULL, d.item_id, i.name, '', count(*), max(d.created_at)
			FROM stock_docs d JOIN menu_items i ON i.id = d.item_id
			WHERE d.branch_id=$1 AND d.kind='waste' AND d.status IN ('waiting', 'posted')
				AND d.created_at >= now() - make_interval(days => $2) AND NOT i.archived
			GROUP BY d.item_id, i.name) x
		ORDER BY x.n DESC, x.at DESC LIMIT $3`, []any{branchID, wasteQuickDays, wasteCells * 2}, func(r pgx.Rows) error {
		var c QuickCell
		if err := r.Scan(&c.StockItemID, &c.ItemID, &c.Name, &c.Unit); err != nil {
			return err
		}
		add(c)
		return nil
	}); err != nil {
		return nil, err
	}
	// each stock item's usual amounts, the most written first
	at := map[int64]int{}
	var ids []int64
	for i, c := range out.Cells {
		if c.StockItemID != nil {
			at[*c.StockItemID], ids = i, append(ids, *c.StockItemID)
		}
	}
	if len(ids) > 0 {
		if err := rowsEach(ctx, a.DB, `SELECT l.stock_item_id, l.unit_id, l.unit_qty, COALESCE(n.name, s.unit)
			FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id JOIN stock_items s ON s.id = l.stock_item_id
				LEFT JOIN stock_units n ON n.id = l.unit_id
			WHERE d.branch_id=$1 AND d.kind='waste' AND d.item_id IS NULL AND d.status IN ('waiting', 'posted')
				AND d.created_at >= now() - make_interval(days => $3) AND l.sub_for IS NULL AND l.stock_item_id = ANY($2)
				AND l.unit_qty > 0 AND (l.unit_id IS NULL OR n.id IS NOT NULL)
			GROUP BY l.stock_item_id, l.unit_id, l.unit_qty, n.name, s.unit
			ORDER BY l.stock_item_id, count(*) DESC, max(d.created_at) DESC`, []any{branchID, ids, wasteAmtDays}, func(r pgx.Rows) error {
			var id int64
			var q QuickAmount
			if err := r.Scan(&id, &q.UnitID, &q.UnitQty, &q.UnitName); err != nil {
				return err
			}
			c := &out.Cells[at[id]]
			if len(c.Amounts) < wasteAmounts {
				c.Amounts = append(c.Amounts, q)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	// the person's of today, at the store's day
	if u != nil {
		mine, err := wasteDocs(ctx, a.DB, u, branchID, `d.created_by=$2 AND d.created_at >= (SELECT date_trunc('day', now() AT TIME ZONE b.timezone) AT TIME ZONE b.timezone
			FROM branches b WHERE b.id = d.branch_id)`,
			20, u.ID)
		if err != nil {
			return nil, err
		}
		out.Mine = mine
	}
	return out, nil
}

// WastePin is a cell pinned: a stock item or a product.
type WastePin struct {
	StockItemID *int64 `json:"stock_item_id"`
	ItemID      *int64 `json:"item_id"`
}

// SaveWastePins sets what is pinned to the first cells, in order (8 at most):
// the merchant's stock items and the store's products.
func (a *App) SaveWastePins(ctx context.Context, branchID int64, pins []WastePin) error {
	if len(pins) > wasteCells {
		return ErrValidation("8 at most are pinned")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	var stocks, items []int64
	for _, p := range pins {
		switch {
		case p.StockItemID != nil && p.ItemID == nil && !slices.Contains(stocks, *p.StockItemID):
			stocks = append(stocks, *p.StockItemID)
		case p.ItemID != nil && p.StockItemID == nil && !slices.Contains(items, *p.ItemID):
			items = append(items, *p.ItemID)
		default:
			return ErrValidation("a pin is one stock item or one product, each once")
		}
	}
	var ns, ni int
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock_items WHERE merchant_id=$1 AND id = ANY($2) AND NOT archived),
		(SELECT count(*) FROM menu_items WHERE branch_id=$3 AND id = ANY($4) AND NOT archived)`, mid, stocks, branchID, items).Scan(&ns, &ni); err != nil {
		return err
	}
	if ns != len(stocks) || ni != len(items) {
		return ErrValidation("no such stock item or product")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM waste_pins WHERE branch_id=$1`, branchID); err != nil {
			return err
		}
		for i, p := range pins {
			if _, err := tx.Exec(ctx, `INSERT INTO waste_pins (branch_id, sort, stock_item_id, item_id) VALUES ($1,$2,$3,$4)`,
				branchID, i, p.StockItemID, p.ItemID); err != nil {
				return err
			}
		}
		return nil
	})
}
