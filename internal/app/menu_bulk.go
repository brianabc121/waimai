package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Putting many goods on or off sale at once (docs/BULK_OFFSALE_DESIGN.md
// §4.3, §5): one request, one transaction. What can change changes, what
// cannot is skipped with its reason; a database error changes nothing. The
// merchant's back office and the platform's use the same rules.

// BulkMax is the most goods one request may touch (§4.1).
const BulkMax = 1000

// The bulk actions and what each wants an item to be.
var bulkActions = map[string]bool{"publish": true, "unpublish": true, "sold_out": true, "in_stock": true, "archive": true, "restore": true}

// BulkSoldOut says whether an action is only 售罄 / 恢复供应, which the
// sold-out permission covers; the rest need the menu editor's (§4.3).
func BulkSoldOut(action string) bool { return action == "sold_out" || action == "in_stock" }

// BulkSkip is one good the action left alone and why: hq_must_sell (下架 a
// good the head office says every store sells), hq_item (删除 or 恢复 a head
// office good), hq_off (上架 a good the head office took off sale here),
// code_taken (恢复 when a good on the list has its code; Other names it),
// gone (not in this store, or deleted meanwhile).
type BulkSkip struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Code  string `json:"code"`
	Why   string `json:"why"`
	Other string `json:"other,omitempty"`
}

// BulkResult says what one bulk action did: how many changed, how many were
// that way already, and the skipped with their reasons.
type BulkResult struct {
	Action  string     `json:"action"`
	Changed int        `json:"changed"`
	Same    int        `json:"same"`
	Skipped []BulkSkip `json:"skipped"`
}

// BulkItems applies one action to a store's goods for its staff.
func (a *App) BulkItems(ctx context.Context, branchID int64, ids []int64, action string, actor Actor) (*BulkResult, error) {
	var res *BulkResult
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := saleMark(ctx, tx, staffID(actor), "bulk"); err != nil {
			return err
		}
		var err error
		if res, err = bulkItemsTx(ctx, tx, branchID, ids, action, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "item.bulk_"+action, res.detail(ids))
	})
	return res, err
}

// AdminBulkItems applies one action to a store's goods for the platform.
func (a *App) AdminBulkItems(ctx context.Context, actor AdminActor, branchID int64, ids []int64, action string) (*BulkResult, error) {
	if err := a.liveBranch(ctx, branchID); err != nil {
		return nil, err
	}
	var res *BulkResult
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := saleMark(ctx, tx, actor.ID, "platform"); err != nil {
			return err
		}
		var err error
		if res, err = bulkItemsTx(ctx, tx, branchID, ids, action, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "item.bulk_"+action, "branch", branchID, res.detail(ids))
	})
	return res, err
}

func (r *BulkResult) detail(ids []int64) map[string]any {
	skipped := make([]map[string]any, 0, len(r.Skipped))
	for _, s := range r.Skipped {
		skipped = append(skipped, map[string]any{"id": s.ID, "why": s.Why})
	}
	return map[string]any{"ids": ids, "changed": r.Changed, "same": r.Same, "skipped": skipped}
}

type bulkItem struct {
	name, code                                    string
	published, soldOut, archived, hq, must, hqOff bool
}

// bulkItemsTx does the work in the caller's transaction; by is the user who
// deletes (archive), kept with the time for 已删除.
func bulkItemsTx(ctx context.Context, tx pgx.Tx, branchID int64, ids []int64, action string, by int64) (*BulkResult, error) {
	if !bulkActions[action] {
		return nil, ErrValidation("unknown action")
	}
	seen := make(map[int64]bool, len(ids))
	order := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	if len(order) == 0 || len(order) > BulkMax {
		return nil, ErrValidation("pick 1 to 1000 goods")
	}
	// the fees an order carries (服务费, 集运费用) are not goods on the list,
	// nor the hidden 未对应商品 of pushed platform orders
	rows, err := tx.Query(ctx, `SELECT id, name, code, published, sold_out, archived, hq_item_id IS NOT NULL, must_sell, hq_off
		FROM menu_items WHERE branch_id=$1 AND id = ANY($2) AND kind <> 'fee' AND NOT placeholder ORDER BY id FOR UPDATE`, branchID, order)
	if err != nil {
		return nil, err
	}
	items := make(map[int64]bulkItem, len(order))
	for rows.Next() {
		var id int64
		var it bulkItem
		if err := rows.Scan(&id, &it.name, &it.code, &it.published, &it.soldOut, &it.archived, &it.hq, &it.must, &it.hqOff); err != nil {
			rows.Close()
			return nil, err
		}
		items[id] = it
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// 恢复: a code comes back only while no good on the list has it (review
	// 58fcf7d L18), and only once when two deleted goods share it. And a
	// deleted good of the store's own comes back only where the store may
	// add goods of its own: where the head office lets the stores sell only
	// its goods, what a store deleted stays deleted (review 5b80f72 B11-21)
	codes := map[string]string{}
	localOff := false
	if action == "restore" {
		if err := storeItemFree(ctx, tx, branchID, 0); errors.Is(err, errHQLocalOff) {
			localOff = true
		} else if err != nil {
			return nil, err
		}
		crow, err := tx.Query(ctx, `SELECT upper(code), name FROM menu_items WHERE branch_id=$1 AND NOT archived AND code <> ''`, branchID)
		if err != nil {
			return nil, err
		}
		for crow.Next() {
			var c, n string
			if err := crow.Scan(&c, &n); err != nil {
				crow.Close()
				return nil, err
			}
			codes[c] = n
		}
		crow.Close()
		if err := crow.Err(); err != nil {
			return nil, err
		}
	}
	res := &BulkResult{Action: action, Skipped: []BulkSkip{}}
	change := []int64{}
	skip := func(id int64, it bulkItem, why, other string) {
		res.Skipped = append(res.Skipped, BulkSkip{ID: id, Name: it.name, Code: it.code, Why: why, Other: other})
	}
	for _, id := range order {
		it, ok := items[id]
		if !ok || (it.archived && action != "restore") {
			skip(id, it, "gone", "")
			continue
		}
		var same bool
		switch action {
		case "publish":
			same = it.published
			// taken off sale here by the head office: only it puts it back (§6.3)
			if it.hqOff {
				skip(id, it, "hq_off", "")
				continue
			}
		case "unpublish":
			same = !it.published
			if !same && it.hq && it.must {
				skip(id, it, "hq_must_sell", "")
				continue
			}
		case "sold_out":
			same = it.soldOut
		case "in_stock":
			same = !it.soldOut
		case "archive":
			if it.hq {
				skip(id, it, "hq_item", "")
				continue
			}
		case "restore":
			same = !it.archived
			if same {
				break
			}
			if it.hq {
				skip(id, it, "hq_item", "")
				continue
			}
			if localOff {
				skip(id, it, "hq_local_off", "")
				continue
			}
			if c := strings.ToUpper(it.code); c != "" {
				if other, taken := codes[c]; taken {
					skip(id, it, "code_taken", other)
					continue
				}
				codes[c] = it.name
			}
		}
		if same {
			res.Same++
			continue
		}
		change = append(change, id)
	}
	res.Changed = len(change)
	if len(change) == 0 {
		return res, nil
	}
	set := map[string]string{
		"publish":   "published = true",
		"unpublish": "published = false",
		"sold_out":  "sold_out = true",
		"in_stock":  "sold_out = false",
		"archive":   "archived = true, archived_at = now(), archived_by = NULLIF($2::bigint, 0)",
		// back as 已下架: check the price and the picture, then put it on sale (§4.4)
		"restore": "archived = false, published = false, archived_at = NULL, archived_by = NULL",
	}[action]
	args := []any{change}
	if action == "archive" {
		args = append(args, by)
	}
	if _, err := tx.Exec(ctx, `UPDATE menu_items SET `+set+`, updated_at = now() WHERE id = ANY($1)`, args...); err != nil {
		return nil, err
	}
	if action == "restore" {
		// a category the platform deleted once it was empty comes back with its good
		if _, err := tx.Exec(ctx, `UPDATE menu_categories c SET archived = false
			WHERE c.archived AND c.id IN (SELECT category_id FROM menu_items WHERE id = ANY($1))`, change); err != nil {
			return nil, err
		}
	}
	return res, branchChanged(ctx, tx, branchID)
}

// DeletedItem is one of a store's own goods under 已删除 (§4.4). By is who
// deleted it, ByPlatform when the platform did; both empty for goods deleted
// before this was kept, or by taking an import back.
type DeletedItem struct {
	ID           int64      `json:"id"`
	CategoryID   int64      `json:"category_id"`
	CategoryName string     `json:"category_name"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	NameEn       string     `json:"name_en"`
	ImageURL     string     `json:"image_url"`
	Price        int64      `json:"price"`
	Kind         string     `json:"kind"`
	At           *time.Time `json:"at"`
	By           string     `json:"by"`
	ByPlatform   bool       `json:"by_platform"`
}

// DeletedItems lists a store's own deleted goods, the latest first. The head
// office's goods are not here: the head office stops those (§4.4).
func (a *App) DeletedItems(ctx context.Context, branchID int64) ([]DeletedItem, error) {
	rows, err := a.DB.Query(ctx, `SELECT i.id, i.category_id, c.name, i.code, i.name, i.name_en, i.image_url, i.price, i.kind,
			i.archived_at, coalesce(u.display_name, ''), coalesce(u.is_platform_admin, false)
		FROM menu_items i JOIN menu_categories c ON c.id = i.category_id LEFT JOIN users u ON u.id = i.archived_by
		WHERE i.branch_id=$1 AND i.archived AND i.hq_item_id IS NULL AND i.kind <> 'fee' AND NOT i.placeholder
		ORDER BY i.archived_at DESC NULLS LAST, i.id DESC LIMIT $2`, branchID, BulkMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeletedItem{}
	for rows.Next() {
		var d DeletedItem
		if err := rows.Scan(&d.ID, &d.CategoryID, &d.CategoryName, &d.Code, &d.Name, &d.NameEn, &d.ImageURL, &d.Price, &d.Kind,
			&d.At, &d.By, &d.ByPlatform); err != nil {
			return nil, err
		}
		if d.ByPlatform {
			d.By = "" // the platform, not which of its people
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
