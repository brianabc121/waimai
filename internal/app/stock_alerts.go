package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// The two background tasks of inventory (docs/INVENTORY_DESIGN.md §21.3):
// stock_daily fills items limited each day back up before the store opens
// (今日限量, §6.4) and works out how much of each stock item a store uses
// a day (§5.4, "够用几天"); stock_alerts tells the people of the store
// when a stock item runs low and when items sell out by their stock or come
// back, with the delivery platforms to switch them off on (§8).

// refillLead is how long before the store opens its items limited each day
// are filled up again.
const refillLead = 2 * time.Hour

// useDays is how far back the daily use looks.
const useDays = 28

func (a *App) StockDaily(ctx context.Context) (int, error) { return a.stockDailyAt(ctx, time.Now()) }

func (a *App) stockDailyAt(ctx context.Context, now time.Time) (int, error) {
	n, err := a.refillAt(ctx, now)
	if err != nil {
		return n, err
	}
	m, err := a.dailyUseAt(ctx, now)
	if err != nil {
		return n + m, err
	}
	// a month's supplier's receipts that fall due within 3 days (§9.5)
	d, err := a.supplierDueAt(ctx, now)
	return n + m + d, err
}

// refillDue: the store's day and whether it is time to fill up (two hours
// before it opens; a store open all day at midnight).
func refillDue(b *Branch, now time.Time) (string, bool) {
	local := now.In(b.location())
	day := local.Format(time.DateOnly)
	open, err := time.Parse("15:04", b.OpenTime)
	if err != nil || b.OpenTime == b.CloseTime {
		return day, true
	}
	mins := open.Hour()*60 + open.Minute() - int(refillLead/time.Minute)
	return day, local.Hour()*60+local.Minute() >= max(0, mins)
}

// refillAt fills each book with a "fill up to" back up to it, once a day:
// a move 今日备货 (refill) priced at the last purchase, or at nothing when
// it was never bought (§6.4). More than that is left as it is.
func (a *App) refillAt(ctx context.Context, now time.Time) (int, error) {
	type due struct{ branch, item int64 }
	var list []due
	if err := rowsEach(ctx, a.DB, `SELECT l.branch_id, l.stock_item_id FROM stock_levels l
		JOIN stock_items s ON s.id = l.stock_item_id
		WHERE l.refill_to IS NOT NULL AND NOT s.archived AND NOT l.unused AND EXISTS (`+refillUserSQL+`)
		ORDER BY l.branch_id, l.stock_item_id`, nil,
		func(r pgx.Rows) error {
			var d due
			err := r.Scan(&d.branch, &d.item)
			list = append(list, d)
			return err
		}); err != nil {
		return 0, err
	}
	branches := map[int64]*Branch{}
	n := 0
	for _, d := range list {
		b := branches[d.branch]
		if b == nil {
			var err error
			if b, err = readBranch(ctx, a.DB, d.branch); err != nil {
				return n, err
			}
			branches[d.branch] = b
		}
		day, ok := refillDue(b, now)
		if !ok {
			continue
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO stock_alerts (branch_id, kind, ref, day) VALUES ($1, 'refill', $2, $3)
				ON CONFLICT DO NOTHING`, d.branch, strconv.FormatInt(d.item, 10), day)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			levels, err := lockLevels(ctx, tx, d.branch, []int64{d.item})
			if err != nil {
				return err
			}
			var to *int64
			if err := tx.QueryRow(ctx, `SELECT refill_to FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`, d.branch, d.item).
				Scan(&to); err != nil || to == nil {
				return err
			}
			// up to so many to sell: what is held for a transfer on its way is
			// as good as gone (StockLevel.Held)
			l := levels[d.item]
			q := *to - l.Avail()
			if q <= 0 {
				return nil
			}
			amt := l.Level.AtLast(q)
			var adj int64
			l.Level, adj = stock.In(l.Level, q, amt, false)
			// made today: kept by its expiry, it keeps its shelf days (§13)
			expires, err := expiryOf(ctx, tx, d.branch, d.item, "", "", now)
			if err != nil {
				return err
			}
			if err := postMove(ctx, tx, stockMove{branch: d.branch, item: d.item, kind: "refill", qty: q, amount: amt,
				idem: fmt.Sprintf("refill:%d:%d:%s", d.branch, d.item, day), expires: expires}); err != nil {
				return err
			}
			if adj != 0 {
				if err := postMove(ctx, tx, stockMove{branch: d.branch, item: d.item, kind: "cost_adjust", amount: adj,
					idem: fmt.Sprintf("refilladj:%d:%d:%s", d.branch, d.item, day)}); err != nil {
					return err
				}
			}
			n++
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// dailyUseAt works out once a day, for each store with inventory on, how
// much of each stock item it used a day: what sales took (less what came
// back; a return already made stays used), what was written off (less
// what was undone) and what batches made took (less the batches undone)
// over the last 28 days, or the days since stock was turned on when fewer.
// What went to another store is not use (§5.4).
func (a *App) dailyUseAt(ctx context.Context, now time.Time) (int, error) {
	type on struct {
		branch  int64
		tz      string
		since   *time.Time
		dailyOn *time.Time
	}
	var list []on
	if err := rowsEach(ctx, a.DB, `SELECT s.branch_id, b.timezone, s.enabled_at, s.daily_on FROM inventory_settings s
		JOIN branches b ON b.id = s.branch_id WHERE s.enabled ORDER BY s.branch_id`, nil, func(r pgx.Rows) error {
		var x on
		err := r.Scan(&x.branch, &x.tz, &x.since, &x.dailyOn)
		list = append(list, x)
		return err
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, x := range list {
		b := &Branch{Timezone: x.tz}
		local := now.In(b.location())
		day := local.Format(time.DateOnly)
		if x.dailyOn != nil && x.dailyOn.Format(time.DateOnly) == day {
			continue
		}
		days := int64(useDays)
		if x.since != nil {
			if d := int64(now.Sub(*x.since).Hours()/24) + 1; d < days {
				days = max(1, d)
			}
		}
		from := now.Add(-time.Duration(days) * 24 * time.Hour)
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE stock_levels l SET daily_use = COALESCE((SELECT greatest(0, -sum(m.qty)) / $3
				FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id
					AND m.kind IN ('sale', 'sale_back', 'void_waste', 'waste', 'waste_back', 'make_out') AND m.created_at >= $2), 0)
				WHERE l.branch_id=$1`, x.branch, from, days); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE inventory_settings SET daily_on=$2 WHERE branch_id=$1`, x.branch, day)
			return err
		})
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (a *App) StockAlerts(ctx context.Context) (int, error) { return a.stockAlertsAt(ctx, time.Now()) }

func (a *App) stockAlertsAt(ctx context.Context, now time.Time) (int, error) {
	n, err := a.lowStockAt(ctx, now)
	if err != nil {
		return n, err
	}
	m, err := a.soldOutChangesAt(ctx, now)
	if err != nil {
		return n + m, err
	}
	k, err := a.expiryAlertsAt(ctx, now)
	if err != nil {
		return n + m + k, err
	}
	t, err := a.transitAlertsAt(ctx, now)
	if err != nil {
		return n + m + k + t, err
	}
	// order templates on the order day (docs/INVENTORY_FORM_DESIGN.md §13.6)
	o, err := a.orderDueAt(ctx, now)
	if err != nil {
		return n + m + k + t + o, err
	}
	// semi-finished items due to be made (docs/INVENTORY_FORM_DESIGN.md §10)
	d, err := a.makeDueAt(ctx, now)
	if err != nil {
		return n + m + k + t + o + d, err
	}
	// supplier notes not taken in (docs/INVOICE_SCAN_DESIGN.md §5)
	x, err := a.notesTidyAt(ctx, now)
	return n + m + k + t + o + d + x, err
}

// stockPeople is who hears of a store's stock: the owners, and the
// managers and order takers given one of these permissions.
func stockPeople(ctx context.Context, q Querier, branchID int64, perms ...string) ([]int64, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	var out []int64
	err = rowsEach(ctx, q, `SELECT u.id, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY u.id`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		var role string
		if err := r.Scan(&id, &role); err != nil {
			return err
		}
		if role == "owner" {
			out = append(out, id)
			return nil
		}
		have := permsFor(conf, branchID, role)
		for _, p := range perms {
			if slices.Contains(have, p) {
				out = append(out, id)
				break
			}
		}
		return nil
	})
	return out, err
}

// nameList is a few names and how many more: "鲜奶 · 杯盖 · 吸管 +2".
func nameList(names []string) string {
	const shown = 3
	if len(names) <= shown {
		return strings.Join(names, " · ")
	}
	return strings.Join(names[:shown], " · ") + fmt.Sprintf(" +%d", len(names)-shown)
}

func pushStock(ctx context.Context, tx pgx.Tx, users []int64, msg PushMessage) error {
	for _, uid := range users {
		if err := enqueue(ctx, tx, "push", pushJob{UserID: uid, Message: msg}); err != nil {
			return err
		}
	}
	return nil
}

// lowStockAt tells the people who manage stock of the stock items that
// went below their alert line (a quantity, or so many days of use), each
// at most once a store's day (§8).
func (a *App) lowStockAt(ctx context.Context, now time.Time) (int, error) {
	type low struct {
		branch, item int64
		name, tz     string
	}
	byBranch := map[int64][]low{}
	var order []int64
	if err := rowsEach(ctx, a.DB, `SELECT l.branch_id, l.stock_item_id, s.name, b.timezone FROM stock_levels l
		JOIN stock_items s ON s.id = l.stock_item_id
		JOIN inventory_settings i ON i.branch_id = l.branch_id AND i.enabled
		JOIN branches b ON b.id = l.branch_id
		WHERE NOT s.archived AND NOT l.unused
			AND ((l.alert_qty IS NOT NULL AND l.qty - l.held < l.alert_qty)
				OR (l.alert_days IS NOT NULL AND l.daily_use > 0 AND l.qty - l.held < l.alert_days * l.daily_use))
		ORDER BY l.branch_id, s.name, l.stock_item_id`, nil, func(r pgx.Rows) error {
		var x low
		if err := r.Scan(&x.branch, &x.item, &x.name, &x.tz); err != nil {
			return err
		}
		if _, ok := byBranch[x.branch]; !ok {
			order = append(order, x.branch)
		}
		byBranch[x.branch] = append(byBranch[x.branch], x)
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, bid := range order {
		list := byBranch[bid]
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			day := now.In((&Branch{Timezone: list[0].tz}).location()).Format(time.DateOnly)
			var names []string
			for _, x := range list {
				tag, err := tx.Exec(ctx, `INSERT INTO stock_alerts (branch_id, kind, ref, day) VALUES ($1, 'low', $2, $3)
					ON CONFLICT DO NOTHING`, bid, strconv.FormatInt(x.item, 10), day)
				if err != nil {
					return err
				}
				if tag.RowsAffected() > 0 {
					names = append(names, x.name)
				}
			}
			if len(names) == 0 {
				return nil
			}
			n += len(names)
			who, err := stockPeople(ctx, tx, bid, PermInventoryManage)
			if err != nil {
				return err
			}
			return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.low", BodyKey: "sys.push.kc.low_body",
				Args: []string{"names", nameList(names)}, Tag: fmt.Sprintf("stock-low-%d", bid), URL: "/merchant/stock?filter=low"})
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// soldOutNow is what is sold out by its stock in a store now: 'i<item>' and
// 'o<option>' with the names to show and why.
type soldOutNow struct {
	key, name, why string
}

func storeSoldOut(ctx context.Context, q Querier, branchID int64) ([]soldOutNow, error) {
	items, err := loadItems(ctx, q, branchID, false)
	if err != nil {
		return nil, err
	}
	var out []soldOutNow
	for _, it := range items {
		if !it.Published || it.SoldOut {
			continue
		}
		if out1, why := it.outEitherWay(); out1 {
			out = append(out, soldOutNow{key: fmt.Sprintf("i%d", it.ID), name: it.Name, why: why})
			continue
		}
		for _, g := range it.Groups {
			for _, o := range g.Options {
				if it.optOutEitherWay(&o) && !o.SoldOut {
					out = append(out, soldOutNow{key: fmt.Sprintf("o%d", o.ID), name: it.Name + " · " + o.Name})
				}
			}
		}
	}
	return out, nil
}

// stockPlatformNames are the delivery platforms a store sells on, to switch
// items off there too (no platform's interface yet, §8).
func stockPlatformNames(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT p.name FROM branch_platforms bp JOIN delivery_platforms p ON p.id = bp.platform_id
		WHERE bp.branch_id=$1 AND bp.enabled ORDER BY p.name`, branchID)
	if err != nil {
		return nil, wrap("platforms", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// soldOutChangesAt tells the people of a store with inventory on what sold
// out by its stock since it last looked, and what is back, with the
// platforms to switch them off (and on) there too (§8).
func (a *App) soldOutChangesAt(ctx context.Context, now time.Time) (int, error) {
	type look struct {
		branch int64
		on     bool
	}
	var branches []look
	if err := rowsEach(ctx, a.DB, `SELECT b.id, COALESCE(i.enabled, false) FROM branches b
		LEFT JOIN inventory_settings i ON i.branch_id = b.id
		WHERE i.enabled OR EXISTS (SELECT 1 FROM stock_sold_out x WHERE x.branch_id = b.id) ORDER BY b.id`, nil,
		func(r pgx.Rows) error {
			var x look
			err := r.Scan(&x.branch, &x.on)
			branches = append(branches, x)
			return err
		}); err != nil {
		return 0, err
	}
	n := 0
	for _, x := range branches {
		bid := x.branch
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			// one look at a store at a time
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "stock_sold_out:"+strconv.FormatInt(bid, 10)); err != nil {
				return err
			}
			if !x.on {
				// inventory turned off: nothing more to tell
				_, err := tx.Exec(ctx, `DELETE FROM stock_sold_out WHERE branch_id=$1`, bid)
				return err
			}
			cur, err := storeSoldOut(ctx, tx, bid)
			if err != nil {
				return err
			}
			was := map[string]bool{}
			if err := rowsEach(ctx, tx, `SELECT key FROM stock_sold_out WHERE branch_id=$1`, []any{bid}, func(r pgx.Rows) error {
				var k string
				err := r.Scan(&k)
				was[k] = true
				return err
			}); err != nil {
				return err
			}
			var outNames, why []string
			for _, x := range cur {
				if was[x.key] {
					delete(was, x.key)
					continue
				}
				if _, err := tx.Exec(ctx, `INSERT INTO stock_sold_out (branch_id, key, why, since) VALUES ($1,$2,$3,$4)`,
					bid, x.key, x.why, now); err != nil {
					return err
				}
				outNames = append(outNames, x.name)
				for _, w := range strings.Split(x.why, "、") {
					if w != "" && !slices.Contains(why, w) {
						why = append(why, w)
					}
				}
			}
			var backNames []string
			if len(was) > 0 {
				gone := make([]string, 0, len(was))
				for k := range was {
					gone = append(gone, k)
				}
				slices.Sort(gone)
				if _, err := tx.Exec(ctx, `DELETE FROM stock_sold_out WHERE branch_id=$1 AND key = ANY($2)`, bid, gone); err != nil {
					return err
				}
				backNames, err = soldOutNames(ctx, tx, gone)
				if err != nil {
					return err
				}
			}
			if len(outNames) == 0 && len(backNames) == 0 {
				return nil
			}
			n += len(outNames) + len(backNames)
			who, err := stockPeople(ctx, tx, bid, PermInventoryDaily, PermInventoryManage)
			if err != nil {
				return err
			}
			pf, err := stockPlatformNames(ctx, tx, bid)
			if err != nil {
				return err
			}
			platforms := strings.Join(pf, " · ")
			const url = "/merchant/stock"
			if len(outNames) > 0 {
				body := "sys.push.kc.out_body"
				if platforms != "" {
					body = "sys.push.kc.out_body_pf"
				}
				if len(why) == 0 {
					body = ""
					if platforms != "" {
						body = "sys.push.kc.pf_off"
					}
				}
				slices.Sort(why)
				if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.out", BodyKey: body, URL: url,
					Tag:  fmt.Sprintf("stock-out-%d-%d", bid, now.Unix()),
					Args: []string{"names", nameList(outNames), "why", nameList(why), "platforms", platforms}}); err != nil {
					return err
				}
			}
			if len(backNames) > 0 {
				body := ""
				if platforms != "" {
					body = "sys.push.kc.pf_on"
				}
				if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.back", BodyKey: body, URL: url,
					Tag:  fmt.Sprintf("stock-back-%d-%d", bid, now.Unix()),
					Args: []string{"names", nameList(backNames), "platforms", platforms}}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// soldOutNames names items ('i<id>') and choices ('o<id>', with their item).
func soldOutNames(ctx context.Context, q Querier, keys []string) ([]string, error) {
	var items, opts []int64
	for _, k := range keys {
		id, err := strconv.ParseInt(k[1:], 10, 64)
		if err != nil {
			continue
		}
		if k[0] == 'i' {
			items = append(items, id)
		} else {
			opts = append(opts, id)
		}
	}
	var out []string
	err := rowsEach(ctx, q, `SELECT name FROM menu_items WHERE id = ANY($1) ORDER BY name`, []any{items}, func(r pgx.Rows) error {
		var s string
		err := r.Scan(&s)
		out = append(out, s)
		return err
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, q, `SELECT m.name || ' · ' || o.name FROM options o JOIN option_groups g ON g.id = o.group_id
		JOIN menu_items m ON m.id = g.item_id WHERE o.id = ANY($1) ORDER BY 1`, []any{opts}, func(r pgx.Rows) error {
		var s string
		err := r.Scan(&s)
		out = append(out, s)
		return err
	})
	return out, err
}
