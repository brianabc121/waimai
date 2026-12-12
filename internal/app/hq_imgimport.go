package app

// The head office's goods from pictures of a price list (docs/CHAIN_DESIGN.md
// §7.1, §24.9): the store's picture import (imgimport.go) with the head
// office's goods as the catalogue. The import is kept with the head office's
// first store, as its sheets and pictures are (menu_imports.hq_merchant_id),
// and reads that store's allowance. What it writes goes through saveHQItemTx,
// as the goods page and the sheet do, and reaches no store until the head
// office hands the goods down.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// applyHQImageRows writes a reviewed picture import into the head office's
// goods: a new good as the goods page makes one (every store, ±10%, the
// price plans apply), on a matched good its price and, when asked, its code.
// cats are the head office's categories by name.
func applyHQImageRows(ctx context.Context, tx pgx.Tx, merchantID, importID int64, rows []ImageRow, cats map[string]int64, byID int64) error {
	items, err := hqItemsWhere(ctx, tx, merchantID, false, nil)
	if err != nil {
		return err
	}
	byItem := make(map[int64]*HQItem, len(items))
	for i := range items {
		byItem[items[i].ID] = &items[i]
	}
	undo := importUndo{Items: []int64{}, Categories: []int64{}, Changes: []importChange{}}
	created, priced := 0, 0
	for i := range rows {
		r := &rows[i]
		base := r.base()
		switch r.Decision {
		case "create":
			catID, ok := cats[r.Category]
			if !ok {
				if err := tx.QueryRow(ctx, `INSERT INTO hq_categories (merchant_id, name, sort)
					VALUES ($1, $2, (SELECT COALESCE(max(sort), -1) + 1 FROM hq_categories WHERE merchant_id=$1 AND NOT archived))
					RETURNING id`, merchantID, r.Category).Scan(&catID); err != nil {
					return err
				}
				cats[r.Category] = catID
				undo.Categories = append(undo.Categories, catID)
			}
			in := HQItemInput{CategoryID: catID, Code: r.Code, Name: r.Name, NameEn: latinName(r.NameAlt), Description: r.Description,
				NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Groups: r.specs(),
				Templates: []int64{}, OptionPrices: []OptionOverride{}, Price: *base, Scope: HQItemScope{All: true}}
			if err := in.clean(); err != nil {
				return imageRowError(r, err)
			}
			itemID, err := saveHQItemTx(ctx, tx, merchantID, byID, 0, in, false)
			if err != nil {
				return imageRowError(r, err)
			}
			undo.Items = append(undo.Items, itemID)
			created++
		case "update":
			it := byItem[r.Match.ItemID]
			if it == nil {
				return ErrInvalidState("a good of the head office changed while importing; please try again")
			}
			ch := importChange{ItemID: it.ID, Name: it.Name, OldPrice: it.Price, NewPrice: *base, OldCode: it.Code, NewCode: it.Code}
			ch.PriceChanged = ch.OldPrice != ch.NewPrice
			if r.SetCode {
				ch.NewCode, ch.CodeChanged = r.Code, true
			}
			if !ch.PriceChanged && !ch.CodeChanged {
				continue
			}
			in := it.HQItemInput
			in.PlanPrices = nil // the prices written in price plans stay
			in.Price, in.Code = ch.NewPrice, ch.NewCode
			if err := in.clean(); err != nil {
				return imageRowError(r, err)
			}
			if _, err := saveHQItemTx(ctx, tx, merchantID, byID, it.ID, in, false); err != nil {
				return imageRowError(r, err)
			}
			ch.NewCode = in.Code
			undo.Changes = append(undo.Changes, ch)
			if ch.PriceChanged {
				priced++
			}
		}
	}
	ub, _ := json.Marshal(undo)
	rb, _ := json.Marshal(rows)
	if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='applied', applied_at=now(), rows=$2, undo=$3,
		created_count=$4, updated_count=$5, price_count=$6 WHERE id=$1`, importID, rb, ub, created, len(undo.Changes), priced); err != nil {
		return err
	}
	return hqLog(ctx, tx, merchantID, byID, "items.image_import", map[string]any{"import_id": importID, "created": created,
		"price_changes": undo.Changes, "new_categories": len(undo.Categories)})
}

// imageRowError says which row of the review a good could not be written
// from; nothing of the import is written then.
func imageRowError(r *ImageRow, err error) error {
	if e, ok := err.(*Error); ok {
		return ErrD(e.Status, e.Code, r.Name+": "+e.Message, map[string]any{"row": r.ID, "name": r.Name, "details": e.Details})
	}
	return fmt.Errorf("%s: %w", r.Name, err)
}

// undoHQImport works out, and when write is set carries out, taking the head
// office's picture import back: a new good nobody touched and never handed
// down goes, a price (and a code) nobody changed again returns, a category
// left empty goes. A good handed down since stays, as the store's sold item
// does: the stores have it. A price put back reaches the stores at the next
// hand-down, like any change of the head office's.
func undoHQImport(ctx context.Context, tx pgx.Tx, merchantID int64, applied time.Time, u importUndo, write bool) (*UndoResult, error) {
	res := &UndoResult{Kept: []string{}}
	gone := []int64{}
	for _, itemID := range u.Items {
		var name string
		var archived, edited, handed bool
		err := tx.QueryRow(ctx, `SELECT name, archived, changed_at > $2, published_at IS NOT NULL
			FROM hq_items WHERE id=$1 AND merchant_id=$3 FOR UPDATE`, itemID, applied, merchantID).
			Scan(&name, &archived, &edited, &handed)
		if isNoRows(err) || (err == nil && archived) {
			continue // already taken out by hand
		} else if err != nil {
			return nil, err
		}
		if edited || handed {
			res.KeptItems++
			res.Kept = append(res.Kept, name)
			continue
		}
		res.Removed++
		gone = append(gone, itemID)
		if write {
			if _, err := tx.Exec(ctx, `UPDATE hq_items SET archived=true, changed_at=now() WHERE id=$1`, itemID); err != nil {
				return nil, err
			}
		}
	}
	for _, ch := range u.Changes {
		var name, code string
		var price int64
		var archived bool
		err := tx.QueryRow(ctx, `SELECT name, price, code, archived FROM hq_items WHERE id=$1 AND merchant_id=$2 FOR UPDATE`,
			ch.ItemID, merchantID).Scan(&name, &price, &code, &archived)
		if isNoRows(err) || (err == nil && archived) {
			continue
		} else if err != nil {
			return nil, err
		}
		newPrice, newCode := price, code
		if ch.PriceChanged {
			if price == ch.NewPrice {
				newPrice = ch.OldPrice
				res.PricesRestored++
			} else {
				res.PricesKept++
				res.Kept = append(res.Kept, name)
			}
		}
		if ch.CodeChanged && code == ch.NewCode {
			// The old code returns unless another good took it meanwhile.
			var taken bool
			if ch.OldCode != "" {
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_items WHERE merchant_id=$1 AND upper(code)=upper($2)
					AND id<>$3 AND NOT archived)`, merchantID, ch.OldCode, ch.ItemID).Scan(&taken); err != nil {
					return nil, err
				}
			}
			if !taken {
				newCode = ch.OldCode
			}
		}
		if write && (newPrice != price || newCode != code) {
			if _, err := tx.Exec(ctx, `UPDATE hq_items SET price=$2, code=$3, changed_at=now() WHERE id=$1`,
				ch.ItemID, newPrice, newCode); err != nil {
				return nil, err
			}
		}
	}
	for _, catID := range u.Categories {
		var left int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE category_id=$1 AND NOT archived AND NOT (id = ANY($2))`,
			catID, gone).Scan(&left); err != nil {
			return nil, err
		}
		if left == 0 {
			res.CategoriesRemove++
			if write {
				if _, err := tx.Exec(ctx, `UPDATE hq_categories SET archived=true WHERE id=$1 AND merchant_id=$2`, catID, merchantID); err != nil {
					return nil, err
				}
			}
		}
	}
	return res, nil
}
