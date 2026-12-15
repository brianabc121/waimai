package app

// 上下架记录 (docs/BULK_OFFSALE_DESIGN.md §12, brian 2026-12-14): every
// change of whether a store's good is on sale, sold out or deleted, whoever
// and wherever made it, the newest 5000 a store kept, however old (brian
// 2026-12-14 09:43: no time limit). A trigger on
// menu_items writes item_sale_log (migration 00261), so no way of changing a
// good is missed; who and where come from the transaction (saleMark), and
// are empty (系统) where nothing says. From the list the store picks goods it
// changed lately and puts them on or off sale at once (the same bulk call).

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// saleLogMax is how many lines a store keeps.
const saleLogMax = 5000

// saleMark says, for the rest of the transaction, who changes goods' sale
// (a users.id, 0 none) and from where: item (the goods page, one good), form
// (the good's form), bulk (the goods page, picked), platform (the platform's
// back office), hq_publish (a hand-down), hq_store_off / hq_store_on (在门店
// 下架 / 上架), new_store (a store opened), import (Excel), image_import,
// stock (库存总览“下架用到它们的商品”), station (按工作台上下架).
func saleMark(ctx context.Context, tx pgx.Tx, by int64, via string) error {
	who := ""
	if by > 0 {
		who = strconv.FormatInt(by, 10)
	}
	_, err := tx.Exec(ctx, `SELECT set_config('waimai.sale_by', $1, true), set_config('waimai.sale_via', $2, true)`, who, via)
	return err
}

// saleMarkAs marks the changes as done by an actor: the platform's admin as
// the platform (as AdminBulkItems does), a person of the store as who they
// are, anything else as the system (review 5b80f72 B11-15)
func saleMarkAs(ctx context.Context, tx pgx.Tx, actor Actor, via string) error {
	if actor.Type == "admin" {
		return saleMark(ctx, tx, actor.ID, "platform")
	}
	return saleMark(ctx, tx, staffID(actor), via)
}

// staffID is the person behind an actor, when it is one.
func staffID(actor Actor) int64 {
	if actor.Type == "staff" {
		return actor.ID
	}
	return 0
}

// saleLogCleanup keeps the newest 5000 a store (Cleanup, every 10 minutes;
// the list itself never shows more).
var saleLogCleanup = `DELETE FROM item_sale_log l USING (SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY branch_id ORDER BY id DESC) AS n
		FROM item_sale_log) x WHERE x.n > 5000) d WHERE l.id = d.id`

// SaleLogFilter is the list's search: a good's name or code, a kind of
// change (on, off, sold, deleted), only the latest line of each good, a page
// of 50 from 1.
type SaleLogFilter struct {
	Q      string
	Change string
	Latest bool
	Page   int
}

// SaleLogRow is one change, with the good as it is now.
type SaleLogRow struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	Change   string    `json:"change"`
	Via      string    `json:"via"`
	By       string    `json:"by"`
	Platform bool      `json:"by_platform"`
	ItemID   int64     `json:"item_id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
	ImageURL string    `json:"image_url"`
	// the good now
	Published bool `json:"published"`
	SoldOut   bool `json:"sold_out"`
	Archived  bool `json:"archived"`
	HQ        bool `json:"hq"`
	HQOff     bool `json:"hq_off"`
	MustSell  bool `json:"must_sell"`
}

// SaleLog is a page of the list.
type SaleLog struct {
	Rows  []SaleLogRow `json:"rows"`
	Total int          `json:"total"`
	Page  int          `json:"page"`
	Pages int          `json:"pages"`
	Max   int          `json:"max"`
}

var saleChanges = map[string][]string{
	"on":      {"on", "new_on"},
	"off":     {"off", "new_off"},
	"sold":    {"sold_out", "in_stock"},
	"deleted": {"delete", "restore"},
}

// ItemSaleLog lists a store's changes, the newest first (at most the newest
// 5000).
func (a *App) ItemSaleLog(ctx context.Context, branchID int64, f SaleLogFilter) (*SaleLog, error) {
	const per = 50
	if f.Page < 1 {
		f.Page = 1
	}
	changes := saleChanges[f.Change]
	if f.Change != "" && changes == nil {
		return nil, ErrValidation("unknown change")
	}
	if changes == nil {
		changes = []string{}
	}
	q := strings.TrimSpace(f.Q)
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
	out := &SaleLog{Rows: []SaleLogRow{}, Page: f.Page, Max: saleLogMax}
	// each good's newest change worked out once, not once a row (review
	// 5b80f72 B11-19)
	const recent = `WITH recent AS (
			SELECT l.* FROM item_sale_log l WHERE l.branch_id = $1 ORDER BY l.id DESC LIMIT 5000),
		newest AS (
			SELECT max(id) AS id FROM recent WHERE $5 GROUP BY item_id),
		shown AS (
			SELECT r.* FROM recent r JOIN menu_items i ON i.id = r.item_id
			WHERE ($2 = '' OR i.name ILIKE $3 OR i.name_en ILIKE $3 OR i.code ILIKE $3)
				AND (cardinality($4::text[]) = 0 OR r.change = ANY($4))
				AND (NOT $5 OR r.id IN (SELECT id FROM newest)))`
	args := []any{branchID, q, like, changes, f.Latest}
	if err := a.DB.QueryRow(ctx, recent+` SELECT count(*) FROM shown`, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	out.Pages = (out.Total + per - 1) / per
	err := rowsEach(ctx, a.DB, recent+` SELECT s.id, s.at, s.change, s.via, COALESCE(u.display_name, ''), COALESCE(u.is_platform_admin, false),
			i.id, i.code, i.name, COALESCE(c.name, ''), i.image_url, i.published, i.sold_out, i.archived, i.hq_item_id IS NOT NULL, i.hq_off, i.must_sell
		FROM shown s JOIN menu_items i ON i.id = s.item_id LEFT JOIN menu_categories c ON c.id = i.category_id
		LEFT JOIN users u ON u.id = s.by_user
		ORDER BY s.id DESC LIMIT `+strconv.Itoa(per)+` OFFSET $6`, append(args, (f.Page-1)*per), func(r pgx.Rows) error {
		var x SaleLogRow
		if err := r.Scan(&x.ID, &x.At, &x.Change, &x.Via, &x.By, &x.Platform, &x.ItemID, &x.Code, &x.Name, &x.Category, &x.ImageURL,
			&x.Published, &x.SoldOut, &x.Archived, &x.HQ, &x.HQOff, &x.MustSell); err != nil {
			return err
		}
		if x.Platform || x.Via == "platform" {
			x.Platform, x.By = true, "" // the store sees “平台”, not the platform's people
		}
		out.Rows = append(out.Rows, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
