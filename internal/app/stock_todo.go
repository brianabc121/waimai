package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// 库存待办 (docs/INVENTORY_FORM_DESIGN.md §12, Q14): what of the stock is to
// be done on the workbench now, on top of its task page, each with the form
// it opens: the purchase orders due to come (on their delivery day, or the
// supplier's next one after they were sent), transfers to take in, the
// semi-finished items due to be made (§10, Q12) and the counts going on.
// A count due at a time is a checklist item, in the checklist already. Each
// shows to who is ticked to do it (Q15).

// makeDueDays is how many days back the use till closing is looked at.
const makeDueDays = 7

// MakeDue is a semi-finished item kept in stock that is due to be made:
// Why is "out" (none left), "low" (below its alert line) or "use" (the last
// 7 days' use from this time to closing is more than is left). The
// quantities show to who may see how much is left.
type MakeDue struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Unit     string     `json:"unit"`
	BatchQty int64      `json:"batch_qty"`
	Parts    []MakePart `json:"parts"`
	Why      string     `json:"why"`
	Qty      *int64     `json:"qty"`
	// the alert line, as a quantity
	Line *int64 `json:"line,omitempty"`
	// what the last 7 days used, a day, from now (From) to closing (To)
	Need *int64 `json:"need,omitempty"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// StockTodo is the workbench's 库存待办.
type StockTodo struct {
	Enabled   bool          `json:"enabled"`
	Orders    []StockDoc    `json:"orders"`
	Transfers []TransferDoc `json:"transfers"`
	Makes     []MakeDue     `json:"makes"`
	Counts    []CountSheet  `json:"counts"`
	// Due: the day each order is due (YYYY-MM-DD, by its id); Today the
	// store's date
	Due   map[int64]string `json:"due"`
	Today string           `json:"today"`
	N     int              `json:"n"`
}

func stockEnabled(ctx context.Context, q Querier, branchID int64) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM inventory_settings WHERE branch_id=$1), false)`, branchID).Scan(&on)
	return on, err
}

// StockTodo is what of the stock the person is to do now (nil u: all of it).
func (a *App) StockTodo(ctx context.Context, u *User, branchID int64) (*StockTodo, error) {
	return a.stockTodoAt(ctx, u, branchID, time.Now())
}

func (a *App) stockTodoAt(ctx context.Context, u *User, branchID int64, now time.Time) (*StockTodo, error) {
	out := &StockTodo{Orders: []StockDoc{}, Transfers: []TransferDoc{}, Makes: []MakeDue{}, Counts: []CountSheet{}, Due: map[int64]string{}}
	var err error
	if out.Enabled, err = stockEnabled(ctx, a.DB, branchID); err != nil || !out.Enabled {
		return out, err
	}
	may := func(act string) bool { return u == nil || u.StockCan(branchID, act) }
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	today := b.today(now).Format(time.DateOnly)
	out.Today = today
	if may("receive") {
		docs, err := a.StockDocs(ctx, u, branchID, "order", "sent", "partial")
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			on, err := orderDueOn(ctx, a.DB, &d, b.loc)
			if err != nil {
				return nil, err
			}
			if on != "" && on <= today {
				out.Orders = append(out.Orders, d)
				out.Due[d.ID] = on
			}
		}
		if out.Transfers, err = a.TransfersToTake(ctx, u, branchID); err != nil {
			return nil, err
		}
	}
	if may("make") {
		if out.Makes, err = semisDue(ctx, a.DB, branchID, b, now); err != nil {
			return nil, err
		}
		if u != nil && u.Entry == EntryWork && !u.StockCan(branchID, "view") {
			for i := range out.Makes {
				m := &out.Makes[i]
				m.Qty, m.Line, m.Need = nil, nil, nil
			}
		}
	}
	if may("count") {
		sheets, err := a.CountSheets(ctx, u, branchID, true)
		if err != nil {
			return nil, err
		}
		for _, s := range sheets {
			if s.Open != nil && s.Open.Status == "counting" {
				out.Counts = append(out.Counts, s)
			}
		}
	}
	out.N = len(out.Orders) + len(out.Transfers) + len(out.Makes) + len(out.Counts)
	return out, nil
}

// orderDueOn is the day a purchase order sent is due to come: its delivery
// day, or else the supplier's first delivery day after it was sent.
func orderDueOn(ctx context.Context, q Querier, d *StockDoc, loc *time.Location) (string, error) {
	if d.DeliverOn != nil && *d.DeliverOn != "" {
		return *d.DeliverOn, nil
	}
	if d.SentAt == nil {
		return "", nil
	}
	s := &Supplier{}
	if d.SupplierID != nil {
		if err := q.QueryRow(ctx, `SELECT deliver_days, order_before FROM suppliers WHERE id=$1`, *d.SupplierID).
			Scan(&s.DeliverDays, &s.OrderBefore); err != nil && !isNoRows(err) {
			return "", err
		}
	}
	return nextDelivery(s, *d.SentAt, loc).Format(time.DateOnly), nil
}

// shutAfter is when the store next closes from now within its business day:
// yesterday's opening when it runs past midnight and now is before its
// end, else today's (midnight when open all day); false when it is shut for
// the day already.
func (s ckStore) shutAfter(now time.Time) (time.Time, bool) {
	l := now.In(s.loc)
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, s.loc)
	if _, ys, ok := s.openingOf(today.AddDate(0, 0, -1)); ok && now.Before(ys) {
		return ys, true
	}
	_, shut, ok := s.openingOf(today)
	if !ok {
		return today.AddDate(0, 0, 1), true
	}
	return shut, now.Before(shut)
}

// semisDue are the store's semi-finished items kept in stock that are due
// to be made now (§10): none left, below the alert line, or what the last 7
// days used from this time of day to closing (a day, on average) is more
// than is left; not the ones said to be enough today.
func semisDue(ctx context.Context, q Querier, branchID int64, b *ckBranch, now time.Time) ([]MakeDue, error) {
	out := []MakeDue{}
	semis, err := makeSemis(ctx, q, branchID, 0)
	if err != nil {
		return nil, err
	}
	semis = slices.DeleteFunc(semis, func(s MakeSemi) bool { return s.BatchQty <= 0 })
	if len(semis) == 0 {
		return out, nil
	}
	ids := make([]int64, len(semis))
	for i, s := range semis {
		ids[i] = s.ID
	}
	day := b.today(now).Format(time.DateOnly)
	type level struct {
		alert *int64
		days  *int
		use   *int64
	}
	levels := map[int64]level{}
	if err := rowsEach(ctx, q, `SELECT stock_item_id, alert_qty, alert_days, daily_use FROM stock_levels
		WHERE branch_id=$1 AND stock_item_id = ANY($2)`, []any{branchID, ids}, func(r pgx.Rows) error {
		var id int64
		var l level
		err := r.Scan(&id, &l.alert, &l.days, &l.use)
		levels[id] = l
		return err
	}); err != nil {
		return nil, err
	}
	var enough []int64
	if err := q.QueryRow(ctx, `SELECT ARRAY(SELECT stock_item_id FROM stock_make_enough WHERE branch_id=$1 AND day=$2)`,
		branchID, day).Scan(&enough); err != nil {
		return nil, err
	}
	// the use from now to closing on each of the last 7 days (fewer since
	// stock was turned on), a day on average, rounded up
	need := map[int64]int64{}
	shut, open := b.shutAfter(now)
	if open {
		var since *time.Time
		if err := q.QueryRow(ctx, `SELECT enabled_at FROM inventory_settings WHERE branch_id=$1`, branchID).Scan(&since); err != nil {
			return nil, err
		}
		days := int64(makeDueDays)
		if since != nil {
			if d := int64(now.Sub(*since).Hours() / 24); d < days {
				days = max(1, d)
			}
		}
		if err := rowsEach(ctx, q, `SELECT m.stock_item_id, greatest(0, -sum(m.qty)) FROM stock_moves m
			WHERE m.branch_id=$1 AND m.stock_item_id = ANY($2) AND m.kind IN ('sale', 'sale_back', 'void_waste', 'fail_waste')
				AND m.created_at >= $3::timestamptz - make_interval(days => $5) AND m.created_at < $4::timestamptz - interval '1 day'
				AND EXISTS (SELECT 1 FROM generate_series(1, $5) k WHERE m.created_at >= $3::timestamptz - make_interval(days => k)
					AND m.created_at < $4::timestamptz - make_interval(days => k))
			GROUP BY m.stock_item_id`, []any{branchID, ids, now, shut, days}, func(r pgx.Rows) error {
			var id, used int64
			if err := r.Scan(&id, &used); err != nil {
				return err
			}
			need[id] = (used + days - 1) / days
			return nil
		}); err != nil {
			return nil, err
		}
	}
	for _, s := range semis {
		if slices.Contains(enough, s.ID) {
			continue
		}
		l := levels[s.ID]
		m := MakeDue{ID: s.ID, Name: s.Name, Unit: s.Unit, BatchQty: s.BatchQty, Parts: s.Parts}
		qty := s.Qty
		m.Qty = &qty
		switch {
		case l.alert != nil:
			v := *l.alert
			m.Line = &v
		case l.days != nil && l.use != nil && *l.use > 0:
			v := int64(*l.days) * *l.use
			m.Line = &v
		}
		if n := need[s.ID]; n > 0 {
			m.Need = &n
			m.From, m.To = now.In(b.loc).Format("15:04"), shut.In(b.loc).Format("15:04")
		}
		switch {
		case qty <= 0:
			m.Why = "out"
		case m.Line != nil && qty < *m.Line:
			m.Why = "low"
		case m.Need != nil && qty < *m.Need:
			m.Why = "use"
		default:
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

// MakeEnough says a semi-finished item is enough for today (已经够了): it is
// off the 库存待办 till the store's day is over.
func (a *App) MakeEnough(ctx context.Context, u *User, branchID, itemID int64) error {
	if itemID <= 0 {
		return ErrNotFound
	}
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	semis, err := makeSemis(ctx, a.DB, branchID, itemID)
	if err != nil {
		return err
	}
	if len(semis) == 0 {
		return ErrNotFound
	}
	var uid *int64
	if u != nil {
		uid = &u.ID
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO stock_make_enough (branch_id, stock_item_id, day, user_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, branchID, itemID, b.today(time.Now()).Format(time.DateOnly), uid)
	return err
}

// makeDueAt tells the people at work who make batches (ticked 做了一批) of
// the semi-finished items due to be made, each once a store's day (§10).
// Who manages the stock hears of the low ones from lowStockAt already.
func (a *App) makeDueAt(ctx context.Context, now time.Time) (int, error) {
	var branches []int64
	if err := a.DB.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT i.branch_id FROM inventory_settings i
		JOIN branches b ON b.id = i.branch_id JOIN stock_items s ON s.merchant_id = b.merchant_id
		WHERE i.enabled AND s.class='semi' AND s.semi_mode='stock' AND s.batch_qty > 0 AND NOT s.archived
			AND EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.branch_id = i.branch_id AND 'make' = ANY (r.stock_acts))
		ORDER BY 1)`).Scan(&branches); err != nil {
		return 0, err
	}
	n := 0
	for _, bid := range branches {
		if ctx.Err() != nil {
			break
		}
		b, err := loadCkBranch(ctx, a.DB, bid)
		if err != nil {
			return n, err
		}
		due, err := semisDue(ctx, a.DB, bid, b, now)
		if err != nil {
			return n, err
		}
		if len(due) == 0 {
			continue
		}
		duty, err := ckOnDuty(ctx, a.DB, bid, now)
		if err != nil {
			return n, err
		}
		var who []int64
		if err := rowsEach(ctx, a.DB, `SELECT r.user_id FROM user_branch_roles r JOIN users u ON u.id = r.user_id
			WHERE r.branch_id=$1 AND 'make' = ANY (r.stock_acts) AND u.active AND u.deleted_at IS NULL ORDER BY r.user_id`,
			[]any{bid}, func(r pgx.Rows) error {
				var id int64
				if err := r.Scan(&id); err != nil {
					return err
				}
				if duty.at(id) {
					who = append(who, id)
				}
				return nil
			}); err != nil {
			return n, err
		}
		// told when someone is at work to hear it
		if len(who) == 0 {
			continue
		}
		day := b.today(now).Format(time.DateOnly)
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			var names []string
			for _, m := range due {
				tag, err := tx.Exec(ctx, `INSERT INTO stock_alerts (branch_id, kind, ref, day) VALUES ($1, 'make', $2, $3)
					ON CONFLICT DO NOTHING`, bid, strconv.FormatInt(m.ID, 10), day)
				if err != nil {
					return err
				}
				if tag.RowsAffected() > 0 {
					names = append(names, m.Name)
				}
			}
			if len(names) == 0 {
				return nil
			}
			n += len(names)
			return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.make_due", BodyKey: "sys.push.kc.make_due_body",
				Args: []string{"names", nameList(names)}, Tag: fmt.Sprintf("stock-make-%d", bid), URL: "/work"})
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
