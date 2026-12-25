package app

// Ordering on a 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §7, §12): the
// quote takes the run's way of serving, place and time, and only its
// delivery fee and minimum (SJ35, SJ36); the engine prices the rest as for
// any order. The run's checks only say no (SJ20, SJ39, SJ40).

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// runFindMax: what the customer writes on how to find them at a place (SJ19)
const runFindMax = 50

// GroupRunBrief is what a quote of a run says of it.
type GroupRunBrief struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Mode      string    `json:"mode"`
	PlaceName string    `json:"place_name,omitempty"`
	ServeAt   time.Time `json:"serve_at"`
	ClosesAt  time.Time `json:"closes_at"`
	Fee       int64     `json:"fee"`
	MinOrder  int64     `json:"min_order"`
	// Pay first: no paying at the door; a balance that covers it pays it (SJ44)
	Pay string `json:"pay"`
	// Status: open, closed, failed, cancelled or done
	Status string `json:"status"`
}

func (r *runRow) brief() *GroupRunBrief {
	return &GroupRunBrief{ID: r.id, Code: r.code, Mode: r.mode, PlaceName: r.placeName, ServeAt: r.serveAt, ClosesAt: r.closesAt,
		Fee: r.fee, MinOrder: r.minOrder, Pay: r.pay, Status: r.status}
}

// line is the address an order to the run's place is sent to.
func (r *runRow) line() string {
	if r.placeLine != "" {
		return r.placeLine
	}
	return r.placeName
}

// runQuote puts the run into a quote's input: its way of serving, its time,
// its place and fee for a drop (SJ18, SJ19, SJ35). It is the server's: what
// the browser sent for these is replaced. The order counts as one of the
// store's own link (SJ41).
func runQuote(ctx context.Context, q Querier, b *Branch, in *QuoteInput) (*runRow, error) {
	r, err := loadRun(ctx, q, in.GroupRun, false)
	if err != nil {
		return nil, err
	}
	br, err := orderBrand(ctx, q, b.ID, in.BrandID)
	if err != nil {
		return nil, err
	}
	if r.branchID != b.ID || br.ID != r.brandID {
		return nil, errRunNotFound
	}
	if in.GroupCart != 0 {
		return nil, ErrValidation("an order of a group order is nobody else's")
	}
	if !r.open(time.Now()) {
		return nil, errRunClosed
	}
	// the store set the time: it is open then, and takes the orders whether
	// customers may schedule theirs or not (SJ4)
	if !b.isOpen(r.serveAt) {
		return nil, Err(http.StatusUnprocessableEntity, "SCHEDULE_INVALID", "the store is closed at that time")
	}
	at := r.serveAt
	in.ServiceType, in.ScheduledFor, in.OwnSite = r.service(), &at, true
	if r.mode == "drop" {
		lat, lng, fee := *r.lat, *r.lng, r.fee
		in.AddressID, in.ZoneID, in.Lat, in.Lng, in.feeOverride = nil, nil, &lat, &lng, &fee
	}
	return r, nil
}

// runLock queues the orders of one run (SJ40): of two at once, the second
// counts the first. What changes a run queues here as well (holdRun), so an
// order is of the run as it is when the order commits (SJ12, SJ35, SJ38).
func runLock(ctx context.Context, q Querier, id int64) error {
	if tx, ok := q.(pgx.Tx); ok {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "group_run:"+strconv.FormatInt(id, 10))
		return err
	}
	return nil
}

// checkRun says no to an order of a run, or to lines added to one
// (orderID), that it does not take (SJ8, SJ20, SJ24, SJ40).
func checkRun(ctx context.Context, q Querier, r *runRow, phone string, orderID int64, lines []QuoteLine) error {
	if !r.open(time.Now()) {
		return errRunClosed
	}
	if err := runLock(ctx, q, r.id); err != nil {
		return err
	}
	// read again behind the lock: a deadline the clock or the store took
	// while this waited is the run's (closeRun takes the lock too), and so
	// are the goods and how many of each as the store has them now
	// (EditGroupRun)
	now, err := loadRun(ctx, q, r.id, false)
	if err != nil {
		return err
	}
	*r = *now
	if !r.open(time.Now()) {
		return errRunClosed
	}
	if orderID == 0 {
		// one live order each (SJ20): more goes on it as 加单
		if phone != "" {
			var mine int64
			err := q.QueryRow(ctx, `SELECT o.id FROM orders o WHERE o.group_run_id=$1 AND o.customer_phone=$2 AND `+runLive+` LIMIT 1`,
				r.id, phone).Scan(&mine)
			if err == nil {
				return ErrD(http.StatusConflict, "RUN_ORDERED", "you have an order on this group order: add to it instead",
					map[string]any{"order_id": mine})
			} else if !isNoRows(err) {
				return err
			}
		}
		if r.maxOrders != nil {
			n, _, err := runCounts(ctx, q, r.id)
			if err != nil {
				return err
			}
			if n >= *r.maxOrders {
				return Err(http.StatusConflict, "RUN_FULL", "the group order is full")
			}
		}
	}
	want := map[int64]int{}
	names := map[int64]string{}
	var capped []int64
	caps := map[int64]int{}
	for _, l := range lines {
		if l.Gift { // what comes free is not sold
			continue
		}
		ok, c := r.sells(l.ItemID)
		if !ok {
			return ErrD(http.StatusUnprocessableEntity, "RUN_ONLY", "the group order does not sell this",
				map[string]any{"item_id": l.ItemID, "name": l.Name})
		}
		if c == nil {
			continue
		}
		if _, seen := want[l.ItemID]; !seen {
			capped = append(capped, l.ItemID)
			names[l.ItemID], caps[l.ItemID] = l.Name, *c
		}
		want[l.ItemID] += l.Qty
	}
	if len(capped) == 0 {
		return nil
	}
	taken, err := runTaken(ctx, q, r.id, capped)
	if err != nil {
		return err
	}
	for _, id := range capped {
		if taken[id]+want[id] > caps[id] {
			return ErrD(http.StatusConflict, "RUN_ITEM_FULL", "the group order has no more of this", map[string]any{
				"item_id": id, "name": names[id], "left": max(caps[id]-taken[id], 0)})
		}
	}
	return nil
}

// runTaken is how many of each of these goods the run's live orders hold.
func runTaken(ctx context.Context, q Querier, id int64, items []int64) (map[int64]int, error) {
	rows, err := q.Query(ctx, `SELECT oi.item_id, sum(oi.qty)::int FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_run_id=$1 AND oi.item_id = ANY($2) AND NOT oi.is_gift AND `+liveLineSQL+` GROUP BY 1`, id, items)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var item int64
		var n int
		if err := rows.Scan(&item, &n); err != nil {
			return nil, err
		}
		out[item] = n
	}
	return out, rows.Err()
}

// checkOrderRun is checkRun for lines added to an order of a run: only
// while it takes orders, and within its goods (SJ22, SJ24).
func checkOrderRun(ctx context.Context, q Querier, orderID int64, lines []QuoteLine) error {
	var run *int64
	if err := q.QueryRow(ctx, `SELECT group_run_id FROM orders WHERE id=$1`, orderID).Scan(&run); err != nil {
		return err
	}
	if run == nil {
		return nil
	}
	r, err := loadRun(ctx, q, *run, false)
	if err != nil {
		return err
	}
	if err := runPaidTakesNoMore(ctx, q, r, orderID); err != nil {
		return err
	}
	return checkRun(ctx, q, r, "", orderID, lines)
}

// runPaidTakesNoMore: an order of a run paid first takes no more lines once
// paid or while its transfer is looked at (SJ46): what came in was for what
// it was.
func runPaidTakesNoMore(ctx context.Context, q Querier, r *runRow, orderID int64) error {
	if r.pay != "first" {
		return nil
	}
	paid, waits, err := runPaidAtLock(ctx, q, orderID)
	if err != nil {
		return err
	}
	if paid || waits {
		return errRunPaid
	}
	return nil
}

// runOfOrder is the run an order is of and whether it still takes orders
// (0: of none).
func runOfOrder(ctx context.Context, q Querier, orderID int64) (int64, bool, error) {
	var id int64
	var open bool
	err := q.QueryRow(ctx, `SELECT coalesce(o.group_run_id, 0), coalesce(r.status = 'open', false)
		FROM orders o LEFT JOIN group_runs r ON r.id = o.group_run_id WHERE o.id=$1`, orderID).Scan(&id, &open)
	if isNoRows(err) {
		return 0, false, nil
	}
	return id, open, err
}

// runWaitingSQL is an order o of a run that still takes orders, which waits
// for its deadline unseen by the order desk (SJ23).
const runWaitingSQL = `(o.group_run_id IS NOT NULL AND o.acceptance_status = 'pending'
	AND EXISTS (SELECT 1 FROM group_runs gr WHERE gr.id = o.group_run_id AND gr.status = 'open'))`

// errRunWaits: the order of a run waits for its deadline (SJ23).
var errRunWaits = Err(http.StatusConflict, "RUN_OPEN", "the group order still takes orders: its orders are accepted together at its deadline")

// placeRun writes the run's part of an order just placed (SJ19, SJ21, SJ23):
// its number in the run, after the last one given (a cancelled order's is
// not given again), and a time to accept it by after the deadline. The
// caller holds the run's lock (checkRun).
func placeRun(ctx context.Context, tx pgx.Tx, b *Branch, r *runRow, orderID int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET group_run_id=$2,
			run_no = (SELECT coalesce(max(run_no), 0) + 1 FROM orders WHERE group_run_id=$2),
			accept_deadline = $3::timestamptz + make_interval(mins => $4)
		WHERE id=$1`, orderID, r.id, r.closesAt, b.AcceptTimeoutMinutes)
	return err
}

// runPlaceInput is what PlaceOrder takes from the run and the customer for
// an order to its place: the place for the address, and how to find the
// customer there in its note (SJ19).
func runPlaceInput(r *runRow, in *PlaceOrderInput) error {
	if r.mode != "drop" {
		return nil
	}
	in.AddressNote = strings.TrimSpace(in.AddressNote)
	if utf8.RuneCountInString(in.AddressNote) > runFindMax {
		return ErrValidation("how to find you is at most 50 characters")
	}
	in.AddressLine, in.AddressUnit = r.line(), ""
	return nil
}

// ---- the run's page (SJ15) ----

// GroupRunLine is one order on a run's list as everyone sees it: the first
// character of a name and the goods, never the address or the amount (Q15).
type GroupRunLine struct {
	No    int    `json:"no"`
	Who   string `json:"who"`
	Goods string `json:"goods"`
	Mine  bool   `json:"mine,omitempty"`
}

// GroupRunPublic is a run as anyone with its link sees it.
type GroupRunPublic struct {
	// ID is what an order of it is quoted with (group_run)
	ID         int64     `json:"id"`
	Code       string    `json:"code"`
	Slug       string    `json:"slug"`
	Store      string    `json:"store"`
	Logo       string    `json:"logo"`
	Mode       string    `json:"mode"`
	PlaceName  string    `json:"place_name,omitempty"`
	PlaceLine  string    `json:"place_line,omitempty"`
	PlaceLat   *float64  `json:"place_lat,omitempty"`
	PlaceLng   *float64  `json:"place_lng,omitempty"`
	ServeAt    time.Time `json:"serve_at"`
	ClosesAt   time.Time `json:"closes_at"`
	Fee        int64     `json:"fee"`
	MinOrder   int64     `json:"min_order"`
	Currency   string    `json:"currency"`
	Timezone   string    `json:"timezone"`
	NeedOrders *int      `json:"need_orders,omitempty"`
	NeedAmount *int64    `json:"need_amount,omitempty"`
	MaxOrders  *int      `json:"max_orders,omitempty"`
	Orders     int       `json:"orders"`
	// Counted, CountedGoods: what counts for 成团 (GroupRun)
	Counted      int            `json:"counted"`
	CountedGoods int64          `json:"counted_goods"`
	Items        []GroupRunItem `json:"items"`
	Note         string         `json:"note,omitempty"`
	Status       string         `json:"status"`
	EndReason    string         `json:"end_reason,omitempty"`
	Lines        []GroupRunLine `json:"lines"`
	MyOrder      int64          `json:"my_order,omitempty"`
	MyRunNo      int            `json:"my_run_no,omitempty"`
	// MyToken opens the customer's own order of it (/o/<token>, SJ20)
	MyToken     string `json:"my_token,omitempty"`
	BrandID     int64  `json:"brand_id"`
	WaitMinutes int    `json:"wait_minutes"`
	Pay         string `json:"pay"`
	// PlaceCode: the code of its saved place (SJ32), whose page tells of the next ones
	PlaceCode string `json:"place_code,omitempty"`
}

// GroupRunByCode is a run's page (SJ15): anyone may read it; a signed-in
// customer (customerID) sees their own order marked. A run's place, time
// and fee are what its link is for; only the store sees names and amounts.
func (a *App) GroupRunByCode(ctx context.Context, code string, customerID int64) (*GroupRunPublic, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" || len(code) > 16 {
		return nil, errRunNotFound
	}
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM group_runs WHERE code=$1`, code).Scan(&id)
	if isNoRows(err) {
		return nil, errRunNotFound
	} else if err != nil {
		return nil, err
	}
	r, err := loadRun(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	full, err := a.GroupRunOf(ctx, r.branchID, id)
	if err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, a.DB, r.branchID, r.brandID)
	if err != nil {
		return nil, err
	}
	v := &GroupRunPublic{ID: id, Code: r.code, Slug: br.Slug, Store: br.Name, Mode: r.mode, PlaceName: r.placeName, PlaceLine: r.placeLine,
		PlaceLat: r.lat, PlaceLng: r.lng, ServeAt: r.serveAt, ClosesAt: r.closesAt, Fee: r.fee, MinOrder: r.minOrder,
		Currency: full.Currency, NeedOrders: r.needOrders, NeedAmount: r.needAmount, MaxOrders: r.maxOrders, Orders: full.Orders,
		Counted: full.Counted, Items: full.Items, Note: r.note, Status: r.status, EndReason: r.endReason, BrandID: r.brandID,
		WaitMinutes: r.wait, Pay: r.pay}
	// what the store sold in it is the store's; only where the run goes by
	// an amount does its page say how far it is (review d70f746 B43-19)
	if r.needAmount != nil {
		v.CountedGoods = full.CountedGoods
	}
	if err := a.DB.QueryRow(ctx, `SELECT timezone, logo_url FROM branches WHERE id=$1`, r.branchID).Scan(&v.Timezone, &v.Logo); err != nil {
		return nil, err
	}
	if v.Lines, err = runList(ctx, a.DB, id, customerID); err != nil {
		return nil, err
	}
	if r.placeID != nil {
		if err := a.DB.QueryRow(ctx, `SELECT code FROM group_run_places WHERE id=$1`, *r.placeID).Scan(&v.PlaceCode); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	if customerID != 0 {
		var nonce []byte
		err := a.DB.QueryRow(ctx, `SELECT o.id, o.run_no, o.token_nonce FROM orders o WHERE o.group_run_id=$1 AND o.customer_id=$2 AND `+runLive+`
			ORDER BY o.id DESC LIMIT 1`, id, customerID).Scan(&v.MyOrder, &v.MyRunNo, &nonce)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if v.MyOrder != 0 {
			v.MyToken = a.orderToken(nonce)
		}
	}
	return v, nil
}

// runList is the run's live orders by their number, at most runRosterMax:
// the first character of a name (the community nickname first) and the
// goods (SJ15, Q15).
func runList(ctx context.Context, q Querier, id, customerID int64) ([]GroupRunLine, error) {
	rows, err := q.Query(ctx, `SELECT o.run_no, o.customer_name, coalesce(c.nickname, ''), coalesce(o.customer_id, 0), oi.name, sum(oi.qty)::int
		FROM orders o LEFT JOIN customers c ON c.id = o.customer_id
			JOIN order_items oi ON oi.order_id = o.id AND NOT oi.is_gift
		WHERE o.group_run_id=$1 AND `+liveLineSQL+`
		  AND o.run_no IN (SELECT run_no FROM orders x WHERE x.group_run_id=$1 AND x.acceptance_status IN ('pending', 'accepted')
		                   ORDER BY run_no LIMIT $2)
		GROUP BY o.run_no, o.customer_name, c.nickname, o.customer_id, oi.name ORDER BY o.run_no, min(oi.id)`, id, runRosterMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GroupRunLine{}
	var goods []string
	flush := func() {
		if len(out) > 0 && len(goods) > 0 {
			out[len(out)-1].Goods = strings.Join(goods, "、")
		}
		goods = nil
	}
	for rows.Next() {
		var no, qty int
		var name, nick, item string
		var customer int64
		if err := rows.Scan(&no, &name, &nick, &customer, &item, &qty); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].No != no {
			flush()
			who := nick
			if strings.TrimSpace(who) == "" {
				who = name
			}
			out = append(out, GroupRunLine{No: no, Who: firstRunes(strings.TrimSpace(who), 1) + "**",
				Mine: customerID != 0 && customer == customerID})
		}
		goods = append(goods, item+" ×"+strconv.Itoa(qty))
	}
	flush()
	return out, rows.Err()
}

// StoreRunStrip is a run the store shows on its page (SJ17): where and when,
// and its link.
type StoreRunStrip struct {
	Code      string    `json:"code"`
	Mode      string    `json:"mode"`
	PlaceName string    `json:"place_name,omitempty"`
	ServeAt   time.Time `json:"serve_at"`
	ClosesAt  time.Time `json:"closes_at"`
	Fee       int64     `json:"fee"`
}

// storeRunsShown is how many of a store's runs its page lists at most.
const storeRunsShown = 3

// StoreRuns are the runs still taking orders that a brand's page shows
// (SJ10 on_page, SJ17), the soonest first; slug is the page's, of the store
// or one of its brands, as for the storefront.
func (a *App) StoreRuns(ctx context.Context, slug string) ([]StoreRunStrip, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT code, mode, place_name, serve_at, closes_at, fee FROM group_runs
		WHERE branch_id=$1 AND brand_id=$2 AND status='open' AND on_page AND closes_at > now()
		ORDER BY serve_at, id LIMIT $3`, b.ID, br.ID, storeRunsShown)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoreRunStrip{}
	for rows.Next() {
		var x StoreRunStrip
		if err := rows.Scan(&x.Code, &x.Mode, &x.PlaceName, &x.ServeAt, &x.ClosesAt, &x.Fee); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
