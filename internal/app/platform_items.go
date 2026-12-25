package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 未对应商品 matched afterwards (docs/OPEN_API_DESIGN.md §7.5, Q9): staff
// see what a platform pushed that hung on the store's 未对应商品 and match
// it to an item of theirs. From then on the platform's number of it is
// known (platform_item_maps); the lines of the last PlatformMatchDays move
// onto the item, their amounts as they were (the platform's unit price,
// KF1), and what the item takes from stock is taken now, on that order
// (事后补扣, KC6 as for any line). A line voided or an order closed takes
// nothing.

// PlatformMatchDays is how far back a match reaches the lines pushed.
const PlatformMatchDays = 30

// PlatformUnmatched is a platform's item that hung on the 未对应商品 lately.
type PlatformUnmatched struct {
	BrandID    int64     `json:"brand_id"`
	Brand      string    `json:"brand"`
	PlatformID int64     `json:"platform_id"`
	Platform   string    `json:"platform"`
	Ref        string    `json:"ref"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	UnitPrice  int64     `json:"unit_price"`
	Lines      int       `json:"lines"`
	Qty        int       `json:"qty"`
	Orders     int       `json:"orders"`
	LastAt     time.Time `json:"last_at"`
}

// PlatformUnmatched lists them, the latest first: one row a platform's
// number of an item (by its name when it came without one).
func (a *App) PlatformUnmatched(ctx context.Context, branchID int64) ([]PlatformUnmatched, error) {
	out := []PlatformUnmatched{}
	err := rowsEach(ctx, a.DB, `SELECT o.brand_id, br.name, pp.platform_id, d.name, l.ref,
			(array_agg(l.code ORDER BY l.order_id DESC))[1], (array_agg(l.name ORDER BY l.order_id DESC))[1],
			(array_agg(l.unit_price ORDER BY l.order_id DESC))[1], count(*), sum(l.qty), count(DISTINCT l.order_id), max(pp.created_at)
		FROM platform_push_lines l JOIN platform_pushes pp ON pp.order_id = l.order_id JOIN orders o ON o.id = l.order_id
		JOIN brands br ON br.id = o.brand_id JOIN delivery_platforms d ON d.id = pp.platform_id
		WHERE pp.branch_id=$1 AND l.matched = 'none' AND pp.created_at > now() - make_interval(days => $2)
		GROUP BY o.brand_id, br.name, pp.platform_id, d.name, l.ref, CASE WHEN l.ref = '' THEN l.name END
		ORDER BY max(pp.created_at) DESC LIMIT 500`, []any{branchID, PlatformMatchDays}, func(r pgx.Rows) error {
		var u PlatformUnmatched
		err := r.Scan(&u.BrandID, &u.Brand, &u.PlatformID, &u.Platform, &u.Ref, &u.Code, &u.Name, &u.UnitPrice, &u.Lines, &u.Qty,
			&u.Orders, &u.LastAt)
		out = append(out, u)
		return err
	})
	return out, err
}

// PlatformMatchInput names a platform's item (its number, or its name when
// it came without one) and the item of ours it is.
type PlatformMatchInput struct {
	BrandID    int64  `json:"brand_id"`
	PlatformID int64  `json:"platform_id"`
	Ref        string `json:"ref"`
	Name       string `json:"name"`
	ItemID     int64  `json:"item_id"`
}

// PlatformMatchResult says what a match moved: lines, orders, and the
// orders left as they were (another unmatched line of theirs reads the same).
type PlatformMatchResult struct {
	Lines   int `json:"lines"`
	Orders  int `json:"orders"`
	Skipped int `json:"skipped"`
}

// MatchPlatformItem matches a platform's item to one of ours: known from
// now on (when it has a number), and the lines of the last
// PlatformMatchDays moved onto it, their stock taken.
func (a *App) MatchPlatformItem(ctx context.Context, u *User, branchID int64, in PlatformMatchInput) (*PlatformMatchResult, error) {
	in.Ref, in.Name = strings.TrimSpace(in.Ref), strings.TrimSpace(in.Name)
	if in.Ref == "" && in.Name == "" {
		return nil, ErrValidation("name the platform's item")
	}
	brand, err := orderBrand(ctx, a.DB, branchID, in.BrandID)
	if err != nil {
		return nil, err
	}
	var platform string
	if err := a.DB.QueryRow(ctx, `SELECT d.name FROM branch_platforms bp JOIN delivery_platforms d ON d.id = bp.platform_id
		WHERE bp.brand_id=$1 AND bp.platform_id=$2`, brand.ID, in.PlatformID).Scan(&platform); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var name, nameEn string
	if err := a.DB.QueryRow(ctx, `SELECT name, name_en FROM menu_items WHERE id=$1 AND branch_id=$2 AND NOT archived AND NOT placeholder
		AND kind = 'goods'`, in.ItemID, branchID).Scan(&name, &nameEn); err != nil {
		if isNoRows(err) {
			return nil, Err(http.StatusUnprocessableEntity, "ITEM_INVALID", "pick one of the store's goods")
		}
		return nil, err
	}
	actor := Actor{Type: "staff", ID: u.ID}
	res := &PlatformMatchResult{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Ref != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO platform_item_maps (branch_id, brand_id, platform_id, ref, item_id, created_by)
				VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (branch_id, brand_id, platform_id, ref)
				DO UPDATE SET item_id=EXCLUDED.item_id, created_by=EXCLUDED.created_by, created_at=now()`,
				branchID, brand.ID, in.PlatformID, in.Ref, in.ItemID, u.ID); err != nil {
				return err
			}
		}
		// the lines (by the order item each was pushed as), by order; each
		// order locked before its lines move
		byOrder := map[int64][]int64{}
		var orders []int64
		if err := rowsEach(ctx, tx, `SELECT l.order_id, l.order_item_id FROM platform_push_lines l
				JOIN platform_pushes pp ON pp.order_id = l.order_id JOIN orders o ON o.id = l.order_id
			WHERE pp.branch_id=$1 AND pp.platform_id=$2 AND o.brand_id=$3 AND l.matched = 'none'
				AND pp.created_at > now() - make_interval(days => $6)
				AND (($4 <> '' AND l.ref = $4) OR ($4 = '' AND l.ref = '' AND l.name = $5))
			ORDER BY l.order_id, l.seq`, []any{branchID, in.PlatformID, brand.ID, in.Ref, in.Name, PlatformMatchDays},
			func(r pgx.Rows) error {
				var o, l int64
				if err := r.Scan(&o, &l); err != nil {
					return err
				}
				if _, ok := byOrder[o]; !ok {
					orders = append(orders, o)
				}
				byOrder[o] = append(byOrder[o], l)
				return nil
			}); err != nil {
			return err
		}
		for _, oid := range orders {
			o, err := lockOrder(ctx, tx, oid)
			if err != nil {
				return err
			}
			// the rows each line is now: itself and the parts split off it
			// when some of it was voided (same name, price, batch)
			var rows []int64
			var clash bool
			for _, l := range byOrder[oid] {
				var ids []int64
				if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(c.id ORDER BY c.id), '{}') FROM order_items p
					JOIN order_items c ON c.order_id = p.order_id AND c.item_id = p.item_id AND c.name = p.name
						AND c.unit_price = p.unit_price AND c.batch_id = p.batch_id
					WHERE p.id=$1`, l).Scan(&ids); err != nil {
					return err
				}
				rows = append(rows, ids...)
			}
			// another line not matched of this order that reads the same
			// shares those parts: left as it is
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_push_lines l JOIN order_items p ON p.id = l.order_item_id
				WHERE l.order_id=$1 AND l.matched = 'none' AND NOT l.order_item_id = ANY($2) AND p.id = ANY($3))
				OR EXISTS (SELECT 1 FROM platform_push_lines l WHERE l.order_id=$1 AND l.matched <> 'none' AND l.order_item_id = ANY($3))`,
				oid, byOrder[oid], rows).Scan(&clash); err != nil {
				return err
			}
			if clash {
				res.Skipped++
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE order_items SET item_id=$2, name=$3, name_en=$4 WHERE id = ANY($1)`,
				rows, in.ItemID, name, nameEn); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE platform_push_lines SET matched='later', matched_at=now(), matched_by=$2
				WHERE order_item_id = ANY($1)`, byOrder[oid], u.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET unmatched_lines = unmatched_lines - $2 WHERE order_id=$1`,
				oid, len(byOrder[oid])); err != nil {
				return err
			}
			// 事后补扣: what the item takes, on this order, now; a closed
			// order or a voided part takes nothing
			if o.Acceptance != "rejected" && o.Acceptance != "cancelled" {
				if _, err := sellLines(ctx, tx, oid, o.BranchID, o.ServiceType, `oi.id = ANY($1)`, rows, nil, actor, true, true); err != nil {
					return err
				}
			}
			if err := audit(ctx, tx, o.BranchID, oid, actor, "order.platform_line_matched", map[string]any{"platform": platform,
				"ref": in.Ref, "name": in.Name, "item_id": in.ItemID, "item": name, "lines": len(byOrder[oid])}); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: oid}); err != nil {
				return err
			}
			res.Lines += len(byOrder[oid])
			res.Orders++
		}
		return audit(ctx, tx, branchID, 0, actor, "platform_item.matched", map[string]any{"brand_id": brand.ID,
			"platform_id": in.PlatformID, "ref": in.Ref, "name": in.Name, "item_id": in.ItemID, "lines": res.Lines,
			"orders": res.Orders, "skipped": res.Skipped})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// PlatformItemMap is a platform's item number known to be one of ours.
type PlatformItemMap struct {
	BrandID    int64     `json:"brand_id"`
	Brand      string    `json:"brand"`
	PlatformID int64     `json:"platform_id"`
	Platform   string    `json:"platform"`
	Ref        string    `json:"ref"`
	ItemID     int64     `json:"item_id"`
	Item       string    `json:"item"`
	Code       string    `json:"code"`
	By         string    `json:"by"`
	CreatedAt  time.Time `json:"created_at"`
}

// PlatformItemMaps lists the store's, the latest first.
func (a *App) PlatformItemMaps(ctx context.Context, branchID int64) ([]PlatformItemMap, error) {
	out := []PlatformItemMap{}
	err := rowsEach(ctx, a.DB, `SELECT m.brand_id, br.name, m.platform_id, d.name, m.ref, m.item_id, i.name, i.code,
			COALESCE(u.display_name, ''), m.created_at
		FROM platform_item_maps m JOIN brands br ON br.id = m.brand_id JOIN delivery_platforms d ON d.id = m.platform_id
		JOIN menu_items i ON i.id = m.item_id LEFT JOIN users u ON u.id = m.created_by
		WHERE m.branch_id=$1 ORDER BY m.created_at DESC LIMIT 1000`, []any{branchID}, func(r pgx.Rows) error {
		var m PlatformItemMap
		err := r.Scan(&m.BrandID, &m.Brand, &m.PlatformID, &m.Platform, &m.Ref, &m.ItemID, &m.Item, &m.Code, &m.By, &m.CreatedAt)
		out = append(out, m)
		return err
	})
	return out, err
}

// ForgetPlatformItemMap forgets a platform's item number: its next lines
// hang on the 未对应商品 again (lines matched before stay as they are).
func (a *App) ForgetPlatformItemMap(ctx context.Context, u *User, branchID, brandID, platformID int64, ref string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var item int64
		err := tx.QueryRow(ctx, `DELETE FROM platform_item_maps WHERE branch_id=$1 AND brand_id=$2 AND platform_id=$3 AND ref=$4
			RETURNING item_id`, branchID, brandID, platformID, strings.TrimSpace(ref)).Scan(&item)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "platform_item.forgotten",
			map[string]any{"brand_id": brandID, "platform_id": platformID, "ref": ref, "item_id": item})
	})
}

// PlatformPushRow is a pushed order on the store's list of 金额不符 and 有
// 未对应商品 (对账, §7.6).
type PlatformPushRow struct {
	OrderID         int64  `json:"order_id"`
	PublicNo        string `json:"public_no"`
	Platform        string `json:"platform"`
	Brand           string `json:"brand"`
	PlatformOrderNo string `json:"platform_order_no"`
	ShopRef         string `json:"shop_ref"`
	PlatformPaid    int64  `json:"platform_paid"`
	OurTotal        int64  `json:"our_total"`
	Difference      int64  `json:"difference"`
	AmountCheck     string `json:"amount_check"`
	UnmatchedLines  int    `json:"unmatched_lines"`
	Deducted        int64  `json:"deducted"`
	// Credited is what the platform added since (平台补款); Revision its
	// version of the order (1: as pushed, never changed).
	Credited  int64     `json:"credited"`
	Revision  int       `json:"revision"`
	Status    string    `json:"status"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`
}

// PlatformPushesMax is how many pushed orders one list holds.
const PlatformPushesMax = 500

// platformPushDays reads what a list of pushes asks for: the filter, and the
// store's days as instants (to is the end of the last day) and as used.
func (a *App) platformPushDays(ctx context.Context, branchID int64, what, fromDay, toDay string) (time.Time, time.Time, string, string, error) {
	var none time.Time
	switch what {
	case "", "mismatch", "unmatched":
	default:
		return none, none, "", "", ErrValidation("show mismatch, unmatched or all")
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return none, none, "", "", err
	}
	loc := b.location()
	if toDay == "" {
		toDay = time.Now().In(loc).Format("2006-01-02")
	}
	if fromDay == "" {
		t, err := time.ParseInLocation("2006-01-02", toDay, loc)
		if err != nil {
			return none, none, "", "", ErrValidation("to is a day, YYYY-MM-DD")
		}
		fromDay = t.AddDate(0, 0, -6).Format("2006-01-02")
	}
	if err := openDays(fromDay, toDay); err != nil {
		return none, none, "", "", err
	}
	from, _ := time.ParseInLocation("2006-01-02", fromDay, loc)
	to, _ := time.ParseInLocation("2006-01-02", toDay, loc)
	return from, to.AddDate(0, 0, 1), fromDay, toDay, nil
}

// PlatformPushTotal is how many pushed orders PlatformPushes would list were
// it not cut at PlatformPushesMax: the page says the true number and that
// only the latest are listed (review 21f1e0c F13-12).
func (a *App) PlatformPushTotal(ctx context.Context, branchID int64, what, fromDay, toDay string) (int, error) {
	from, to, _, _, err := a.platformPushDays(ctx, branchID, what, fromDay, toDay)
	if err != nil {
		return 0, err
	}
	var n int
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM platform_pushes pp JOIN orders o ON o.id = pp.order_id
		JOIN delivery_platforms d ON d.id = pp.platform_id
		WHERE pp.branch_id=$1 AND pp.created_at >= $2 AND pp.created_at < $3
			AND ($4 = '' OR ($4 = 'mismatch' AND pp.amount_check = 'mismatch') OR ($4 = 'unmatched' AND pp.unmatched_lines > 0))`,
		branchID, from, to, what).Scan(&n)
	return n, err
}

// PlatformPushes lists the store's pushed orders made on its days
// from..to (YYYY-MM-DD, at most 31 days; the last 7 when not given), the
// latest first, at most 500: what (mismatch: 金额不符; unmatched: 有未对应
// 商品; "": all). The days are returned as used.
func (a *App) PlatformPushes(ctx context.Context, branchID int64, what, fromDay, toDay string) ([]PlatformPushRow, string, string, error) {
	from, to, fromDay, toDay, err := a.platformPushDays(ctx, branchID, what, fromDay, toDay)
	if err != nil {
		return nil, "", "", err
	}
	out := []PlatformPushRow{}
	err = rowsEach(ctx, a.DB, `SELECT pp.order_id, o.public_no, d.name, COALESCE(br.name, ''), pp.platform_order_no, pp.shop_ref,
			pp.platform_paid, pp.our_total, pp.amount_check, pp.unmatched_lines,
			COALESCE((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = pp.order_id), 0),
			o.acceptance_status, o.fulfillment_status, o.packing_status, o.currency, pp.created_at,
			COALESCE((SELECT sum(c.amount) FROM platform_credits c WHERE c.order_id = pp.order_id), 0), pp.revision
		FROM platform_pushes pp JOIN orders o ON o.id = pp.order_id JOIN delivery_platforms d ON d.id = pp.platform_id
		LEFT JOIN brands br ON br.id = o.brand_id
		WHERE pp.branch_id=$1 AND pp.created_at >= $2 AND pp.created_at < $3
			AND ($4 = '' OR ($4 = 'mismatch' AND pp.amount_check = 'mismatch') OR ($4 = 'unmatched' AND pp.unmatched_lines > 0))
		ORDER BY pp.created_at DESC LIMIT `+fmt.Sprint(PlatformPushesMax), []any{branchID, from, to, what}, func(r pgx.Rows) error {
		var p PlatformPushRow
		var acc, ful, pack string
		err := r.Scan(&p.OrderID, &p.PublicNo, &p.Platform, &p.Brand, &p.PlatformOrderNo, &p.ShopRef, &p.PlatformPaid, &p.OurTotal,
			&p.AmountCheck, &p.UnmatchedLines, &p.Deducted, &acc, &ful, &pack, &p.Currency, &p.CreatedAt, &p.Credited, &p.Revision)
		p.Difference = p.OurTotal - p.PlatformPaid
		p.Status = pushShown(acc, ful, pack)
		out = append(out, p)
		return err
	})
	return out, fromDay, toDay, err
}
