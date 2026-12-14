package app

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A stock item the store sells as it is (docs/INVENTORY_DESIGN.md §27.19):
// a received 椰子水 is hung on the good 椰子水 by the piece, each portion
// taking one base unit of it, from the stock pages (the overview's 还没商品
// 在扣, a new stock item named as a good) as well as from the good's 用料.
// Only a good that takes nothing from stock yet is hung so: one taking it
// by recipe or by the piece is changed on its own 用料 tab.

// SellGood is a good of the store a stock item could be sold as.
type SellGood struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Mode: how it is taken now ("", count, recipe); Stock the stock item
	// it is sold by the piece out of
	Mode  string `json:"mode"`
	Stock string `json:"stock,omitempty"`
	// HQ: a head office good, taken as the head office set (§7.7)
	HQ bool `json:"hq"`
}

// SellGoods are the store's goods whose name has q in it (all of them for
// none), the one named just so first, then those taking nothing from stock.
func (a *App) SellGoods(ctx context.Context, branchID int64, q string) ([]SellGood, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) > stockNameMax {
		q = string([]rune(q)[:stockNameMax])
	}
	rows, err := a.DB.Query(ctx, `SELECT i.id, i.name, COALESCE(m.mode, ''), COALESCE(s.name, ''), i.hq_item_id IS NOT NULL
		FROM menu_items i LEFT JOIN menu_item_stock m ON m.item_id = i.id LEFT JOIN stock_items s ON s.id = m.stock_item_id
		WHERE i.branch_id=$1 AND NOT i.archived AND i.kind=$3 AND ($2 = '' OR strpos(lower(i.name), lower($2)) > 0)
		ORDER BY lower(btrim(i.name)) = lower($2) DESC, (m.mode IS NULL AND i.hq_item_id IS NULL) DESC, i.name, i.id
		LIMIT 30`, branchID, q, ItemGoods)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (SellGood, error) {
		var x SellGood
		return x, r.Scan(&x.ID, &x.Name, &x.Mode, &x.Stock, &x.HQ)
	})
}

// SellStockItem hangs a good on a stock item by the piece.
func (a *App) SellStockItem(ctx context.Context, branchID, stockItemID, itemID int64, actor Actor) error {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := sellStockItem(ctx, tx, branchID, mid, stockItemID, itemID, actor); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

func sellStockItem(ctx context.Context, tx pgx.Tx, branchID, merchantID, stockItemID, itemID int64, actor Actor) error {
	var name, kind string
	var archived, hq bool
	err := tx.QueryRow(ctx, `SELECT name, kind, archived, hq_item_id IS NOT NULL FROM menu_items WHERE id=$1 AND branch_id=$2 FOR UPDATE`,
		itemID, branchID).Scan(&name, &kind, &archived, &hq)
	if isNoRows(err) || err == nil && archived {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if hq {
		return Err(http.StatusConflict, "HQ_STOCK", "a head office good takes what the head office set")
	}
	if kind != ItemGoods {
		return ErrValidation("only goods are sold by the piece")
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_item_stock WHERE item_id=$1)`, itemID).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return Err(http.StatusConflict, "ITEM_TAKES_STOCK", "the item takes from stock already: change it on its 用料")
	}
	if stockItemID == 0 {
		return ErrValidation("no such stock item")
	}
	_, err = itemCount(ctx, tx, branchID, merchantID, itemID, name, stockItemID, actor)
	return err
}
