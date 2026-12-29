package app

// 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §4–8, §12): a store names a
// place (or its counter, or each one's own address) and a time; each
// customer places an ordinary scheduled order of their own and pays for it
// themselves. The orders wait, unseen by the order desk, until the deadline:
// then they are accepted together, or all refused when too few came
// (group_runs_clock.go). Only the delivery fee and the minimum come from the
// run (SJ35, SJ36, group_runs_order.go); the engine prices everything else.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	runPlaceNameMax = 30
	runPlaceLineMax = 300
	runShelfMax     = 50
	runNoteMax      = 100
	runReasonMax    = 200
	// runOpenMax: a store has so many runs not yet closed at once (SJ11)
	runOpenMax = 10
	// runDays: a run is for today or one of the next days (SJ4)
	runDays = 7
	// the deadline: by default an hour before, at the latest 20 minutes
	// before, at the soonest 10 minutes from now (SJ4)
	runCloseDefault = 60 * time.Minute
	runCloseLead    = 20 * time.Minute
	runCloseSoonest = 10 * time.Minute
	runItemsMax     = 30
	// runRosterMax: the list everyone reads shows so many (SJ15)
	runRosterMax = 30
	// runAcceptGrace: a run's orders wait this long after its deadline before
	// the pending timer would refuse them; the clock accepts them long before
	runAcceptGrace = 30 * time.Minute
)

var (
	errRunNotFound = Err(http.StatusNotFound, "RUN_NOT_FOUND", "the group order is not there")
	errRunClosed   = Err(http.StatusConflict, "RUN_CLOSED", "the group order no longer takes orders")
	errRunLocked   = Err(http.StatusConflict, "RUN_LOCKED", "people have ordered: the place, the fee, the minimum and what it needs stay as they are")
)

// GroupRunItemIn is one of the goods a run sells, at most Cap of it.
type GroupRunItemIn struct {
	ItemID int64 `json:"item_id"`
	Cap    *int  `json:"cap"`
}

// GroupRunIn is a run as the store writes it (SJ1–SJ12).
type GroupRunIn struct {
	BrandID int64 `json:"brand_id"`
	// Mode: drop (to one place), pickup (at the store), own (to each one's address)
	Mode       string   `json:"mode"`
	PlaceName  string   `json:"place_name"`
	PlaceLine  string   `json:"place_line"`
	PlaceLat   *float64 `json:"place_lat"`
	PlaceLng   *float64 `json:"place_lng"`
	PlaceShelf string   `json:"place_shelf"`
	// ServeAt is the time the orders are for; ClosesAt the deadline (nil: an
	// hour before)
	ServeAt  time.Time  `json:"serve_at"`
	ClosesAt *time.Time `json:"closes_at"`
	// Fee: each order's delivery fee, of a drop; MinOrder: each order's
	// minimum, of a drop or a pickup
	Fee      int64 `json:"fee"`
	MinOrder int64 `json:"min_order"`
	// 成团: at least so many orders, or goods worth so much in all (SJ7)
	NeedOrders *int   `json:"need_orders"`
	NeedAmount *int64 `json:"need_amount"`
	MaxOrders  *int   `json:"max_orders"`
	// Items: only these, when any (SJ8)
	Items       []GroupRunItemIn `json:"items"`
	Note        string           `json:"note"`
	OnPage      bool             `json:"on_page"`
	WaitMinutes int              `json:"wait_minutes"`
	// Pay: any (paid as any order: at the door, or from a balance), or first
	// (paid before the deadline: from a balance or by transfer, SJ42)
	Pay string `json:"pay"`
	// PlaceID: one of the brand's saved places (SJ32), whose name, map point
	// and shelf the run takes; Tell: its watchers are told (group_run_places.go)
	PlaceID int64 `json:"place_id"`
	Tell    bool  `json:"tell"`
	// Key is the request's Idempotency-Key: the same start twice is one run
	Key string `json:"-"`
	// planDay: the day of the place's weekly plan the run is started for (SJ33)
	planDay string
}

// GroupRunItem is one of a run's goods and how many its live orders hold.
type GroupRunItem struct {
	ItemID int64  `json:"item_id"`
	Name   string `json:"name"`
	Cap    *int   `json:"cap"`
	Taken  int    `json:"taken"`
}

// GroupRun is a run as the store reads it.
type GroupRun struct {
	ID          int64          `json:"id"`
	Code        string         `json:"code"`
	BrandID     int64          `json:"brand_id"`
	Mode        string         `json:"mode"`
	PlaceName   string         `json:"place_name"`
	PlaceLine   string         `json:"place_line"`
	PlaceLat    *float64       `json:"place_lat"`
	PlaceLng    *float64       `json:"place_lng"`
	PlaceShelf  string         `json:"place_shelf"`
	ServeAt     time.Time      `json:"serve_at"`
	ClosesAt    time.Time      `json:"closes_at"`
	Fee         int64          `json:"fee"`
	MinOrder    int64          `json:"min_order"`
	NeedOrders  *int           `json:"need_orders"`
	NeedAmount  *int64         `json:"need_amount"`
	MaxOrders   *int           `json:"max_orders"`
	Items       []GroupRunItem `json:"items"`
	Note        string         `json:"note"`
	OnPage      bool           `json:"on_page"`
	WaitMinutes int            `json:"wait_minutes"`
	Pay         string         `json:"pay"`
	PlaceID     *int64         `json:"place_id,omitempty"`
	PlanDay     string         `json:"plan_day,omitempty"`
	Status      string         `json:"status"`
	EndReason   string         `json:"end_reason,omitempty"`
	EndedAt     *time.Time     `json:"ended_at,omitempty"`
	Currency    string         `json:"currency"`
	// the store's clock, and the brand's page the link and the poster lead
	// to (SJ14): <store_no>.<site domain>/go/<code>
	Timezone  string `json:"timezone"`
	BrandName string `json:"brand_name"`
	StoreNo   int    `json:"store_no"`
	Slug      string `json:"slug"`
	Logo      string `json:"logo,omitempty"`
	// Orders: its live orders; Goods: their goods before discounts. Counted,
	// CountedGoods: those of them that count for 成团 at the deadline
	// (runCountsMet), the ones to say what it still needs by
	Orders       int       `json:"orders"`
	Goods        int64     `json:"goods"`
	Counted      int       `json:"counted"`
	CountedGoods int64     `json:"counted_goods"`
	CreatedAt    time.Time `json:"created_at"`
}

// runRow is a run as the code reads it.
type runRow struct {
	id, branchID, brandID int64
	code, mode            string
	placeName, placeLine  string
	lat, lng              *float64
	shelf                 string
	serveAt, closesAt     time.Time
	fee, minOrder         int64
	needOrders            *int
	needAmount            *int64
	maxOrders             *int
	note                  string
	onPage                bool
	wait                  int
	pay                   string
	placeID               *int64
	planDay               *time.Time
	status, endReason     string
	endedAt               *time.Time
	createdAt             time.Time
	items                 []runItem
}

type runItem struct {
	itemID int64
	cap    *int
}

const runCols = `id, branch_id, brand_id, code, mode, place_name, place_line, place_lat, place_lng, place_shelf, serve_at, closes_at,
	fee, min_order, need_orders, need_amount, max_orders, note, on_page, wait_minutes, pay, place_id, plan_day, status, end_reason, ended_at, created_at`

func scanRun(row pgx.Row) (*runRow, error) {
	var r runRow
	err := row.Scan(&r.id, &r.branchID, &r.brandID, &r.code, &r.mode, &r.placeName, &r.placeLine, &r.lat, &r.lng, &r.shelf,
		&r.serveAt, &r.closesAt, &r.fee, &r.minOrder, &r.needOrders, &r.needAmount, &r.maxOrders, &r.note, &r.onPage, &r.wait,
		&r.pay, &r.placeID, &r.planDay, &r.status, &r.endReason, &r.endedAt, &r.createdAt)
	if isNoRows(err) {
		return nil, errRunNotFound
	}
	return &r, err
}

// loadRun reads a run and its goods; lock takes it for the transaction.
func loadRun(ctx context.Context, q Querier, id int64, lock bool) (*runRow, error) {
	sql := `SELECT ` + runCols + ` FROM group_runs WHERE id=$1`
	if lock {
		// not FOR UPDATE: an order naming the run takes a key share of it
		sql += ` FOR NO KEY UPDATE`
	}
	r, err := scanRun(q.QueryRow(ctx, sql, id))
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT item_id, cap FROM group_run_items WHERE run_id=$1 ORDER BY sort, item_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it runItem
		if err := rows.Scan(&it.itemID, &it.cap); err != nil {
			return nil, err
		}
		r.items = append(r.items, it)
	}
	return r, rows.Err()
}

func (r *runRow) open(now time.Time) bool { return r.status == "open" && r.closesAt.After(now) }

// service is how its orders are served.
func (r *runRow) service() string {
	if r.mode == "pickup" {
		return "pickup"
	}
	return "delivery"
}

func (r *runRow) sells(itemID int64) (bool, *int) {
	if len(r.items) == 0 {
		return true, nil
	}
	for _, it := range r.items {
		if it.itemID == itemID {
			return true, it.cap
		}
	}
	return false, nil
}

// runLive is the SQL of an order of a run that still counts: neither
// refused nor cancelled.
const runLive = `o.acceptance_status IN ('pending', 'accepted')`

// runCounts is how many live orders a run has and their goods before
// discounts (SJ7).
func runCounts(ctx context.Context, q Querier, id int64) (n int, goods int64, err error) {
	return runCountsOf(ctx, q, id, runLive)
}

// runCountsMet is what of them counts for the run to go ahead at its
// deadline: of one paid first, the orders that are paid or whose transfer
// the store is to look at; the rest go then (SJ47).
func runCountsMet(ctx context.Context, q Querier, id int64, pay string) (n int, goods int64, err error) {
	if pay == "first" {
		return runCountsOf(ctx, q, id, runLive+` AND (`+runPaidSQL+` OR `+runPayWaitsSQL+`)`)
	}
	return runCountsOf(ctx, q, id, runLive)
}

func runCountsOf(ctx context.Context, q Querier, id int64, where string) (n int, goods int64, err error) {
	err = q.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(o.subtotal), 0)::bigint FROM orders o
		WHERE o.group_run_id=$1 AND `+where, id).Scan(&n, &goods)
	return
}

// checkRunTime checks the time a run is for when the store sets it (SJ4):
// the store's preparation time from now, within 7 days, while it is open.
// It does not need the store to take scheduled orders from customers: the
// store picks this time itself.
func (b *Branch) checkRunTime(now, at time.Time) error {
	bad := func(msg string) error { return Err(http.StatusUnprocessableEntity, "SCHEDULE_INVALID", msg) }
	switch {
	case at.Before(now.Add(time.Duration(b.PrepMinutes)*time.Minute - quoteTTL)):
		return bad("that time is too soon, please pick a later one")
	case at.After(now.Add(runDays * 24 * time.Hour)):
		return bad("a group order is for the next 7 days")
	case !b.isOpen(at):
		return bad("the store is closed at that time")
	}
	return nil
}

// cleanRun checks a run as the store wrote it (SJ1–SJ11). was is the run
// being changed, nil for a new one: a time it keeps is not checked again.
func (a *App) cleanRun(ctx context.Context, q Querier, b *Branch, in *GroupRunIn, was *runRow, now time.Time) error {
	in.PlaceName, in.PlaceLine, in.PlaceShelf = strings.TrimSpace(in.PlaceName), strings.TrimSpace(in.PlaceLine), strings.TrimSpace(in.PlaceShelf)
	in.Note = strings.TrimSpace(in.Note)
	// what the run has already is not checked again: goods taken off the menu,
	// the last pay code removed or delivery turned off since left a run
	// people ordered on that could not be edited at all (review d70f746
	// B43-10)
	switch in.Mode {
	case "drop", "own":
		if !b.DeliveryEnabled && (was == nil || was.mode != in.Mode) {
			return Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "the store does not deliver")
		}
	case "pickup":
		if !b.PickupEnabled && (was == nil || was.mode != in.Mode) {
			return Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "the store does not take pickup orders")
		}
	default:
		return ErrValidation("mode must be drop, pickup or own")
	}
	n := utf8.RuneCountInString
	if in.Mode == "drop" {
		if in.PlaceName == "" || n(in.PlaceName) > runPlaceNameMax {
			return ErrValidation("the place's name is 1 to 30 characters")
		}
		if in.PlaceLat == nil || in.PlaceLng == nil || *in.PlaceLat < -90 || *in.PlaceLat > 90 || *in.PlaceLng < -180 || *in.PlaceLng > 180 {
			return ErrValidation("put the place on the map")
		}
		if n(in.PlaceLine) > runPlaceLineMax || n(in.PlaceShelf) > runShelfMax {
			return ErrValidation("the address is at most 300 characters, where food is left at most 50")
		}
		for _, s := range []string{in.PlaceName, in.PlaceShelf} {
			if err := a.groupTextOK(ctx, s, runPlaceLineMax); err != nil {
				return err
			}
		}
	} else {
		in.PlaceName, in.PlaceLine, in.PlaceShelf, in.PlaceLat, in.PlaceLng = "", "", "", nil, nil
	}
	if in.Mode != "drop" {
		in.Fee = 0
	}
	if in.Mode == "own" {
		in.MinOrder = 0
	}
	if in.Fee < 0 || in.Fee > 1_000_000_00 || in.MinOrder < 0 || in.MinOrder > 1_000_000_00 {
		return ErrValidation("the fee and the minimum are 0 or more")
	}
	if in.NeedOrders != nil && in.NeedAmount != nil {
		return ErrValidation("it needs so many orders or so much in all, not both")
	}
	if in.NeedOrders != nil && (*in.NeedOrders < 2 || *in.NeedOrders > 200) {
		return ErrValidation("it needs 2 to 200 orders")
	}
	if in.NeedAmount != nil && *in.NeedAmount <= 0 {
		return ErrValidation("it needs more than 0 in all")
	}
	if in.MaxOrders != nil && (*in.MaxOrders < 1 || *in.MaxOrders > 999) {
		return ErrValidation("it takes 1 to 999 orders")
	}
	if in.MaxOrders != nil && in.NeedOrders != nil && *in.MaxOrders < *in.NeedOrders {
		return ErrValidation("it cannot need more orders than it takes")
	}
	if n(in.Note) > runNoteMax {
		return ErrValidation("the note is at most 100 characters")
	}
	if err := a.groupTextOK(ctx, in.Note, runNoteMax); err != nil {
		return err
	}
	if in.WaitMinutes == 0 {
		in.WaitMinutes = 15
	}
	if in.WaitMinutes < 5 || in.WaitMinutes > 30 {
		return ErrValidation("one waits 5 to 30 minutes")
	}
	// paid first: the store must have a code to be paid by transfer with (SJ42)
	if in.Pay == "" && was != nil {
		in.Pay = was.pay
	}
	switch in.Pay {
	case "":
		in.Pay = "any"
	case "any":
	case "first":
		ways, err := runPayWays(ctx, q, b.ID)
		if err != nil {
			return err
		}
		if len(ways) == 0 && (was == nil || was.pay != "first") {
			return errRunNoCode
		}
	default:
		return ErrValidation("pay is any or first")
	}
	// the time: one the store takes orders for, and a deadline before it
	in.ServeAt = in.ServeAt.UTC().Truncate(time.Minute)
	if in.ClosesAt == nil {
		at := in.ServeAt.Add(-runCloseDefault)
		in.ClosesAt = &at
	}
	at := in.ClosesAt.UTC().Truncate(time.Minute)
	in.ClosesAt = &at
	if was == nil || !in.ServeAt.Equal(was.serveAt) {
		if err := b.checkRunTime(now, in.ServeAt); err != nil {
			return err
		}
	}
	soonest := now.Add(runCloseSoonest)
	if in.planDay != "" {
		// a plan was checked for the time it goes out at, and the clock comes
		// by after it, by up to scheduleLate: it goes while its deadline is
		// still ahead (review d70f746 B43-4)
		soonest = now.Add(time.Second)
	}
	if (was == nil || !in.ClosesAt.Equal(was.closesAt)) && in.ClosesAt.Before(soonest) {
		return Err(http.StatusUnprocessableEntity, "RUN_TIME", "the deadline is at least 10 minutes from now")
	}
	if in.ClosesAt.After(in.ServeAt.Add(-runCloseLead)) {
		return Err(http.StatusUnprocessableEntity, "RUN_TIME", "the deadline is at least 20 minutes before the time")
	}
	// the goods: the brand's, each once
	seen := map[int64]bool{}
	items := in.Items[:0]
	for _, it := range in.Items {
		if it.ItemID == 0 || seen[it.ItemID] {
			continue
		}
		seen[it.ItemID] = true
		if it.Cap != nil && (*it.Cap < 1 || *it.Cap > 9999) {
			return ErrValidation("each of the goods is 1 to 9999 at most")
		}
		ok := was != nil && slices.ContainsFunc(was.items, func(x runItem) bool { return x.itemID == it.ItemID })
		if ok {
			items = append(items, it)
			continue
		}
		err := q.QueryRow(ctx, `SELECT EXISTS (`+runGoodsSQL+` AND i.id = $3)`, b.ID, in.BrandID, it.ItemID).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return ErrValidation("the group order names goods the store does not sell")
		}
		items = append(items, it)
	}
	if len(items) > runItemsMax {
		return ErrValidation("a group order sells 30 goods at most")
	}
	in.Items = items
	return nil
}

// runGoodsSQL is the goods a run of a brand ($2) of the store ($1) may name
// when it sells only some: the brand's own when it has a menu of its own.
const runGoodsSQL = `SELECT i.id FROM menu_items i LEFT JOIN brands br ON br.id=$2
		LEFT JOIN brand_items bi ON bi.item_id=i.id AND bi.brand_id=br.id
	WHERE i.branch_id=$1 AND NOT i.archived AND (br.id IS NULL OR NOT br.own_menu OR bi.item_id IS NOT NULL)`

// RunGoods is those goods, for the form's search: it listed the whole
// store's, and one the brand does not sell was refused only when the run was
// started (review d70f746 F19-22).
func (a *App) RunGoods(ctx context.Context, branchID, brandID int64, u *User) ([]int64, error) {
	if err := groupMayUse(u, branchID, brandID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, runGoodsSQL+` ORDER BY i.id`, branchID, brandID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if out == nil {
		out = []int64{}
	}
	return out, err
}

// newRunCode is a run's link code: one that no group order has either.
func newRunCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		c := newGoCode()
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_runs WHERE code=$1)
			OR EXISTS (SELECT 1 FROM group_carts WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

// StartGroupRun is the store starting a run (SJ1–SJ11): of a brand that
// takes the orders it asks for, at most 10 not yet closed, one to a place and
// a time.
func (a *App) StartGroupRun(ctx context.Context, branchID int64, u *User, in GroupRunIn) (*GroupRun, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1 FOR UPDATE`, branchID))
		if err != nil {
			return err
		}
		if in.PlaceID != 0 {
			if err := placeForRun(ctx, tx, branchID, u, &in); err != nil {
				return err
			}
		}
		br, err := loadBrand(ctx, tx, branchID, in.BrandID)
		if err != nil {
			return err
		}
		in.BrandID = br.ID
		if err := groupMayUse(u, branchID, br.ID); err != nil {
			return err
		}
		if in.Key != "" {
			var rec struct {
				ID int64 `json:"id"`
			}
			same := in
			same.Key = ""
			replayed, err := idemBegin(ctx, tx, fmt.Sprintf("group-run:%d", branchID), in.Key, hashJSON(same), &rec)
			if err != nil {
				return err
			}
			if replayed {
				id = rec.ID
				return nil
			}
		}
		if err := runBrandOK(br); err != nil {
			return err
		}
		if err := a.cleanRun(ctx, tx, b, &in, nil, time.Now()); err != nil {
			return err
		}
		var open int
		var same bool
		if err := tx.QueryRow(ctx, `SELECT count(*)::int,
				coalesce(bool_or(mode = $2 AND serve_at = $3 AND place_name = $4), false)
			FROM group_runs WHERE branch_id=$1 AND status='open'`, branchID, in.Mode, in.ServeAt, in.PlaceName).Scan(&open, &same); err != nil {
			return err
		}
		if open >= runOpenMax {
			return ErrD(http.StatusConflict, "RUN_MANY", "a store has 10 group orders open at most", map[string]any{"limit": runOpenMax})
		}
		if same {
			return Err(http.StatusConflict, "RUN_SAME", "there is a group order for that place and time already")
		}
		code, err := newRunCode(ctx, tx)
		if err != nil {
			return err
		}
		var by *int64
		if u != nil {
			by = &u.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO group_runs (branch_id, brand_id, code, mode, place_name, place_line, place_lat, place_lng,
				place_shelf, serve_at, closes_at, fee, min_order, need_orders, need_amount, max_orders, note, on_page, wait_minutes, created_by, pay,
				place_id, plan_day)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,nullif($22,0),nullif($23,'')::date) RETURNING id`,
			branchID, in.BrandID, code, in.Mode, in.PlaceName, in.PlaceLine, in.PlaceLat, in.PlaceLng, in.PlaceShelf, in.ServeAt,
			*in.ClosesAt, in.Fee, in.MinOrder, in.NeedOrders, in.NeedAmount, in.MaxOrders, in.Note, in.OnPage, in.WaitMinutes, by,
			in.Pay, in.PlaceID, in.planDay).Scan(&id); err != nil {
			return err
		}
		if err := putRunItems(ctx, tx, id, in.Items); err != nil {
			return err
		}
		// who asked to be told of the place's runs are (SJ32)
		if in.PlaceID != 0 && in.Tell {
			if err := tellPlaceWatchers(ctx, tx, id, in.PlaceID); err != nil {
				return err
			}
		}
		// the desk's open pages show it, one a plan started too (review
		// d70f746 B43-26)
		r, err := loadRun(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if err := notifyRun(ctx, tx, r); err != nil {
			return err
		}
		if in.Key != "" {
			return idemSave(ctx, tx, fmt.Sprintf("group-run:%d", branchID), in.Key, map[string]int64{"id": id})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.GroupRunOf(ctx, branchID, id)
}

// runBrandOK is whether customers can order from the brand online, for
// delivery or pickup alike (orderBrand): a run of one that they cannot
// was started, shared, and refused every order (review d70f746 B43-13).
func runBrandOK(br *Brand) error {
	if br.Status != "active" || !br.Delivery {
		return Err(http.StatusConflict, "SERVICE_UNAVAILABLE", "the brand does not take these orders")
	}
	return nil
}

func putRunItems(ctx context.Context, tx pgx.Tx, id int64, items []GroupRunItemIn) error {
	if _, err := tx.Exec(ctx, `DELETE FROM group_run_items WHERE run_id=$1`, id); err != nil {
		return err
	}
	for i, it := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO group_run_items (run_id, item_id, cap, sort) VALUES ($1,$2,$3,$4)`,
			id, it.ItemID, it.Cap, i); err != nil {
			return err
		}
	}
	return nil
}

// storeRun is a run of the store that this one of its staff may work on
// (the brands they work on, groupMayUse), locked for the transaction.
func storeRun(ctx context.Context, tx pgx.Tx, branchID, id int64, u *User) (*runRow, error) {
	r, err := loadRun(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if r.branchID != branchID || groupMayUse(u, branchID, r.brandID) != nil {
		return nil, errRunNotFound
	}
	return r, nil
}

// holdRun is storeRun with the run to itself: behind every order being
// placed on it, which then is one of its orders, and ahead of the next ones,
// which read the run as it is after (review d70f746 B43-1: a run changed
// while an order was being placed left that order at the old fee, time or
// way of paying). The orders' locks come first, as lines being added take
// the order's and then the run's.
func holdRun(ctx context.Context, tx pgx.Tx, branchID, id int64, u *User) (*runRow, error) {
	r, err := loadRun(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	if r.branchID != branchID || groupMayUse(u, branchID, r.brandID) != nil {
		return nil, errRunNotFound
	}
	for try := 1; ; try++ {
		held, err := holdRunOnce(ctx, tx, id, try == holdRunTries)
		if err != nil {
			return nil, err
		}
		if held {
			return storeRun(ctx, tx, branchID, id, u)
		}
	}
}

// holdRunTries: so often a run whose orders came in while it was waited for
// is taken again before what is there is taken (holdRun); the database ends
// what then stands in each other's way, and it is done once more (inTx).
const holdRunTries = 5

// holdRunOnce locks a run's orders and then the run, and says whether it
// holds them. An order that came in while it waited for the run is not
// locked, and may be another's by now who waits for the run in turn: then it
// lets go of everything again (review bea0966 B34…B44-7), unless this is the
// last try.
func holdRunOnce(ctx context.Context, tx pgx.Tx, id int64, last bool) (held bool, err error) {
	sp, err := tx.Begin(ctx) // a savepoint: rolled back, its locks go
	if err != nil {
		return false, err
	}
	defer func() {
		if err != nil || !held {
			err = errors.Join(err, sp.Rollback(ctx))
		} else {
			err = sp.Commit(ctx)
		}
	}()
	rows, err := sp.Query(ctx, `SELECT o.id FROM orders o WHERE o.group_run_id=$1 AND `+runLive+` ORDER BY o.id FOR UPDATE`, id)
	if err != nil {
		return false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}
	if err := runLock(ctx, sp, id); err != nil || last {
		return err == nil, err
	}
	err = sp.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM orders o WHERE o.group_run_id=$1 AND `+runLive+`
		AND NOT o.id = ANY($2))`, id, int64s(ids)).Scan(&held)
	return held, err
}

// EditGroupRun changes a run (SJ12). Before anyone ordered anything may
// change; after, only its note, more goods, more of them, more orders and a
// later deadline: the place, the fee, the minimum, what it needs and the
// way it is served stay (they are what people ordered on). The time it is
// for moves only by PostponeGroupRun.
func (a *App) EditGroupRun(ctx context.Context, branchID, id int64, u *User, in GroupRunIn) (*GroupRun, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := holdRun(ctx, tx, branchID, id, u)
		if err != nil {
			return err
		}
		now := time.Now()
		if !r.open(now) {
			return errRunClosed
		}
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
		if err != nil {
			return err
		}
		in.BrandID = r.brandID
		var ordered bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.group_run_id=$1)`, id).Scan(&ordered); err != nil {
			return err
		}
		if ordered {
			if !in.ServeAt.UTC().Truncate(time.Minute).Equal(r.serveAt) {
				return Err(http.StatusConflict, "RUN_LOCKED", "move the time with 推迟送达")
			}
		}
		switch {
		case in.PlaceID != 0 && r.placeID != nil && in.PlaceID == *r.placeID && in.Mode == r.mode:
			// its own place, as it was when the run started: the saved one may
			// have been changed since, which is for the runs to come (review
			// d70f746 B43-9: RUN_LOCKED on every edit, or the place moved
			// without a word)
			in.PlaceName, in.PlaceLine, in.PlaceShelf, in.PlaceLat, in.PlaceLng = r.placeName, r.placeLine, r.shelf, r.lat, r.lng
		case in.PlaceID != 0:
			if err := placeForRun(ctx, tx, branchID, u, &in); err != nil {
				return err
			}
			if in.BrandID != r.brandID {
				return ErrValidation("the place is another brand's")
			}
		}
		if in.Mode != r.mode {
			br, err := loadBrand(ctx, tx, branchID, r.brandID)
			if err != nil {
				return err
			}
			if err := runBrandOK(br); err != nil {
				return err
			}
		}
		if err := a.cleanRun(ctx, tx, b, &in, r, now); err != nil {
			return err
		}
		if ordered {
			eqF := func(x, y *float64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
			eqI := func(x, y *int) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
			eqA := func(x, y *int64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
			if in.Mode != r.mode || in.PlaceName != r.placeName || in.PlaceLine != r.placeLine || !eqF(in.PlaceLat, r.lat) ||
				!eqF(in.PlaceLng, r.lng) || in.PlaceShelf != r.shelf || in.Fee != r.fee || in.MinOrder != r.minOrder ||
				!eqI(in.NeedOrders, r.needOrders) || !eqA(in.NeedAmount, r.needAmount) || in.Pay != r.pay {
				return errRunLocked
			}
			if in.ClosesAt.Before(r.closesAt) {
				return Err(http.StatusConflict, "RUN_LOCKED", "close it now instead of moving its deadline sooner")
			}
			if in.MaxOrders != nil && (r.maxOrders == nil || *in.MaxOrders < *r.maxOrders) {
				return Err(http.StatusConflict, "RUN_LOCKED", "it may take more orders, not fewer")
			}
			// goods may be added and given more, never taken out or given less
			had := map[int64]*int{}
			for _, it := range r.items {
				had[it.itemID] = it.cap
			}
			if len(r.items) == 0 && len(in.Items) > 0 {
				return Err(http.StatusConflict, "RUN_LOCKED", "it sold everything: it cannot sell only some now")
			}
			kept := 0
			for _, it := range in.Items {
				old, ok := had[it.ItemID]
				if !ok {
					continue
				}
				kept++
				if old != nil && it.Cap != nil && *it.Cap < *old || old == nil && it.Cap != nil {
					return Err(http.StatusConflict, "RUN_LOCKED", "goods may be given more, not less")
				}
			}
			if kept < len(r.items) {
				return Err(http.StatusConflict, "RUN_LOCKED", "goods people may have ordered stay")
			}
		}
		// taken to another saved place it is no run of that place's plan: the
		// plan's own of the day may be there (review d70f746 B43-14: a 500)
		if _, err := tx.Exec(ctx, `UPDATE group_runs SET mode=$2, place_name=$3, place_line=$4, place_lat=$5, place_lng=$6, place_shelf=$7,
				serve_at=$8, closes_at=$9, fee=$10, min_order=$11, need_orders=$12, need_amount=$13, max_orders=$14, note=$15, on_page=$16,
				wait_minutes=$17, pay=$18, plan_day=CASE WHEN place_id=nullif($19::bigint,0) THEN plan_day END, place_id=nullif($19::bigint,0),
				updated_at=now() WHERE id=$1`,
			id, in.Mode, in.PlaceName, in.PlaceLine, in.PlaceLat, in.PlaceLng, in.PlaceShelf, in.ServeAt, *in.ClosesAt, in.Fee,
			in.MinOrder, in.NeedOrders, in.NeedAmount, in.MaxOrders, in.Note, in.OnPage, in.WaitMinutes, in.Pay, in.PlaceID); err != nil {
			return err
		}
		// its orders are answered after the deadline as it moves (placeRun)
		if !in.ClosesAt.Equal(r.closesAt) {
			if _, err := tx.Exec(ctx, `UPDATE orders SET accept_deadline = $2::timestamptz + make_interval(mins => $3)
				WHERE group_run_id=$1 AND acceptance_status='pending'`, id, *in.ClosesAt, b.AcceptTimeoutMinutes); err != nil {
				return err
			}
		}
		if err := putRunItems(ctx, tx, id, in.Items); err != nil {
			return err
		}
		// who changed it (review d70f746 B43-25), and the pages that show it
		if err := audit(ctx, tx, branchID, 0, staffActor(u), "group_run.edited", map[string]any{"run_id": id,
			"closes_at": in.ClosesAt, "ordered": ordered}); err != nil {
			return err
		}
		return notifyRun(ctx, tx, r)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupRunOf(ctx, branchID, id)
}

// errRunLeft: a run some of whose orders left the store, or were taken, is
// not moved to a later time.
var errRunLeft = Err(http.StatusConflict, "RUN_LEFT", "some of its orders are out or were taken: its time cannot move")

// runGone is whether an order of a run left the store, or was taken there.
func runGone(ctx context.Context, q Querier, id int64) (bool, error) {
	var gone bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.group_run_id=$1 AND `+runLive+`
		AND o.fulfillment_status NOT IN ('none', 'awaiting_handoff', 'awaiting_pickup'))`, id).Scan(&gone)
	return gone, err
}

// PostponeGroupRun moves the time a run is for later (SJ12, SJ38): its
// orders are for the new time, no amount changes, and each of its
// customers is told (review d70f746 B43-7). Once one of its orders left the
// store the time stays (B43-8).
func (a *App) PostponeGroupRun(ctx context.Context, branchID, id int64, u *User, serveAt time.Time) (*GroupRun, error) {
	serveAt = serveAt.UTC().Truncate(time.Minute)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := holdRun(ctx, tx, branchID, id, u)
		if err != nil {
			return err
		}
		if r.status != "open" && r.status != "closed" {
			return errRunClosed
		}
		if gone, err := runGone(ctx, tx, id); err != nil {
			return err
		} else if gone {
			return errRunLeft
		}
		if !serveAt.After(r.serveAt) {
			return Err(http.StatusUnprocessableEntity, "RUN_TIME", "the new time is later than the one it was for")
		}
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
		if err != nil {
			return err
		}
		if err := b.checkRunTime(time.Now(), serveAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE group_runs SET serve_at=$2, updated_at=now() WHERE id=$1`, id, serveAt); err != nil {
			return err
		}
		// what is not in the kitchen yet goes there as much later
		_, err = tx.Exec(ctx, `UPDATE orders o SET scheduled_for=$2,
				release_at = CASE WHEN o.release_notified THEN o.release_at ELSE $2::timestamptz - make_interval(mins => $3) END,
				version = version + 1, updated_at = now()
			WHERE o.group_run_id=$1 AND `+runLive, id, serveAt, b.PrepMinutes)
		if err != nil {
			return err
		}
		orders, err := runOrders(ctx, tx, id, runLive)
		if err != nil {
			return err
		}
		when := serveAt.In(b.location()).Format("01-02 15:04")
		for _, oid := range orders {
			if err := a.notifyCustomerWith(ctx, tx, oid, "run_postponed", &orderNews{Args: []string{"time", when}}); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, staffActor(u), "group_run.postponed", map[string]any{"run_id": id,
			"from": r.serveAt, "to": serveAt}); err != nil {
			return err
		}
		return notifyRun(ctx, tx, r)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupRunOf(ctx, branchID, id)
}

// CloseGroupRunNow ends taking orders now (SJ12): the orders are accepted,
// or refused when it needs more (SJ23), as at its deadline.
func (a *App) CloseGroupRunNow(ctx context.Context, branchID, id int64, u *User) (*GroupRun, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := storeRun(ctx, tx, branchID, id, u)
		if err != nil {
			return err
		}
		if !r.open(time.Now()) {
			return errRunClosed
		}
		if _, err := tx.Exec(ctx, `UPDATE group_runs SET closes_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group_run.closed_now", map[string]any{"run_id": id})
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.closeRun(context.WithoutCancel(ctx), id, Actor{Type: "system"}); err != nil {
		return nil, err
	}
	return a.GroupRunOf(ctx, branchID, id)
}

// CancelGroupRun calls a run off (SJ12, SJ37): each of its orders is refused,
// or cancelled once accepted, as the store refuses an order, with the reason.
// Once one of them left the store it cannot be called off.
func (a *App) CancelGroupRun(ctx context.Context, branchID, id int64, u *User, reason string) (*GroupRun, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > runReasonMax {
		return nil, ErrValidation("say why, in 200 characters at most")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := storeRun(ctx, tx, branchID, id, u)
		if err != nil {
			return err
		}
		if r.status != "open" && r.status != "closed" {
			return errRunClosed
		}
		if gone, err := runGone(ctx, tx, id); err != nil {
			return err
		} else if gone {
			return Err(http.StatusConflict, "RUN_GONE", "some of its orders left the store")
		}
		if _, err = tx.Exec(ctx, `UPDATE group_runs SET status='cancelled', end_reason=$2, ended_at=now(), updated_at=now() WHERE id=$1`,
			id, reason); err != nil {
			return err
		}
		r.status = "cancelled"
		if err := a.runEndLine(ctx, tx, r, 0); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, staffActor(u), "group_run.cancelled", map[string]any{"run_id": id, "reason": reason}); err != nil {
			return err
		}
		return notifyRun(ctx, tx, r)
	})
	if err != nil {
		return nil, err
	}
	// each of its orders, whether the one who called it off still waits or
	// not; what is left all the same the clock takes (RunGroupRunClock)
	if _, err := a.closeRun(context.WithoutCancel(ctx), id, staffActor(u)); err != nil {
		return nil, err
	}
	return a.GroupRunOf(ctx, branchID, id)
}

// GroupRuns lists a store's runs of the brands u works on: those not
// done, and those of the last 7 days, the latest time first.
func (a *App) GroupRuns(ctx context.Context, branchID int64, u *User) ([]*GroupRun, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM group_runs WHERE branch_id=$1
		AND (status IN ('open', 'closed') OR serve_at > now() - interval '7 days') ORDER BY serve_at DESC, id DESC LIMIT 100`, branchID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := []*GroupRun{}
	for _, id := range ids {
		r, err := a.GroupRunOf(ctx, branchID, id)
		if err != nil {
			return nil, err
		}
		if groupMayUse(u, branchID, r.BrandID) == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

// StoreGroupRun is one run as the staff who may work on it read it.
func (a *App) StoreGroupRun(ctx context.Context, branchID, id int64, u *User) (*GroupRun, error) {
	r, err := a.GroupRunOf(ctx, branchID, id)
	if err != nil {
		return nil, err
	}
	if groupMayUse(u, branchID, r.BrandID) != nil {
		return nil, errRunNotFound
	}
	return r, nil
}

// GroupRunOf is one run of the store as it reads it.
func (a *App) GroupRunOf(ctx context.Context, branchID, id int64) (*GroupRun, error) {
	r, err := loadRun(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if r.branchID != branchID {
		return nil, errRunNotFound
	}
	v := &GroupRun{ID: r.id, Code: r.code, BrandID: r.brandID, Mode: r.mode, PlaceName: r.placeName, PlaceLine: r.placeLine,
		PlaceLat: r.lat, PlaceLng: r.lng, PlaceShelf: r.shelf, ServeAt: r.serveAt, ClosesAt: r.closesAt, Fee: r.fee,
		MinOrder: r.minOrder, NeedOrders: r.needOrders, NeedAmount: r.needAmount, MaxOrders: r.maxOrders, Note: r.note,
		OnPage: r.onPage, WaitMinutes: r.wait, Pay: r.pay, PlaceID: r.placeID, Status: r.status, EndReason: r.endReason, EndedAt: r.endedAt,
		CreatedAt: r.createdAt, Items: []GroupRunItem{}}
	if r.planDay != nil {
		v.PlanDay = r.planDay.Format("2006-01-02")
	}
	if err := a.DB.QueryRow(ctx, `SELECT b.currency, b.timezone, br.name, br.store_no, br.slug, COALESCE(NULLIF(br.logo_url, ''), b.logo_url)
		FROM branches b JOIN brands br ON br.id=$2 AND br.branch_id=b.id WHERE b.id=$1`, branchID, r.brandID).Scan(
		&v.Currency, &v.Timezone, &v.BrandName, &v.StoreNo, &v.Slug, &v.Logo); err != nil {
		return nil, err
	}
	if v.Orders, v.Goods, err = runCounts(ctx, a.DB, id); err != nil {
		return nil, err
	}
	if v.Counted, v.CountedGoods, err = runCountsMet(ctx, a.DB, id, r.pay); err != nil {
		return nil, err
	}
	for _, it := range r.items {
		gi := GroupRunItem{ItemID: it.itemID, Cap: it.cap}
		if err := a.DB.QueryRow(ctx, `SELECT i.name,
				(SELECT coalesce(sum(oi.qty), 0)::int FROM order_items oi JOIN orders o ON o.id = oi.order_id
				 WHERE o.group_run_id=$2 AND oi.item_id = i.id AND NOT oi.is_gift AND `+liveLineSQL+`)
			FROM menu_items i WHERE i.id=$1`, it.itemID, id).Scan(&gi.Name, &gi.Taken); err != nil {
			return nil, err
		}
		v.Items = append(v.Items, gi)
	}
	return v, nil
}

// GroupRunOrder is one order of a run as the store reads it.
type GroupRunOrder struct {
	OrderID  int64  `json:"order_id"`
	PublicNo string `json:"public_no"`
	// OrderNo: the platform-wide number, whose last 3 digits the bag's label
	// prints big for the rider to type (docs/HANDOFF_CHECK_DESIGN.md §4.1)
	OrderNo string `json:"order_no"`
	RunNo   int    `json:"run_no"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Total   int64  `json:"total"`
	Unit    string `json:"unit"`
	// what is left to pay (at the door, or of a run paid first by transfer)
	// and whether nothing is; of a run paid first, the latest transfer the
	// customer said they made (SJ45)
	Due   int64     `json:"due"`
	Paid  bool      `json:"paid"`
	Claim *PayClaim `json:"claim,omitempty"`
	// OwedBack: of an order that is off, what was paid for it and is still to
	// go back to the customer (P6). The list went by the transfer alone, and
	// asked for all of it again once it had gone back (review bea0966
	// F18+F19-2).
	OwedBack int64 `json:"owed_back,omitempty"`
	// Goods: what it holds now, for the list and the kitchen's sum
	Goods []RunGood `json:"goods"`
}

// RunGood is one line of a run's order: the goods, what was chosen of them
// ("大份 · 加卤蛋"), how many, and the flavour tags and the note written for
// it ("少糖 · 不要葱"), which the kitchen's sum lists after (SJ25).
type RunGood struct {
	Name string `json:"name"`
	Opts string `json:"opts,omitempty"`
	Qty  int    `json:"qty"`
	Note string `json:"note,omitempty"`
}

// GroupRunOrders lists a run's orders by their number (SJ21): the store's
// own, so with the names and where to find each one.
func (a *App) GroupRunOrders(ctx context.Context, branchID, id int64, u *User) ([]GroupRunOrder, error) {
	if _, err := a.StoreGroupRun(ctx, branchID, id, u); err != nil {
		return nil, err
	}
	// where to find each one: what they wrote for the place (SJ19), or their own address's unit and note
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.public_no, o.order_no, o.run_no, o.customer_name, o.acceptance_status, o.total,
			CASE WHEN r.mode = 'drop' THEN o.address_note ELSE concat_ws(' · ', NULLIF(o.address_unit, ''), NULLIF(o.address_note, '')) END,
			`+runDueSQL+`, `+runPaidSQL+`, r.pay = 'first',
			CASE WHEN o.acceptance_status IN ('cancelled', 'rejected') THEN GREATEST(0, `+overpaidSQL+` - `+overpaidBackSQL+`) ELSE 0 END
		FROM orders o JOIN group_runs r ON r.id = o.group_run_id WHERE o.group_run_id=$1 AND r.branch_id=$2 ORDER BY o.run_no`, id, branchID)
	if err != nil {
		return nil, err
	}
	first := false
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (GroupRunOrder, error) {
		var x GroupRunOrder
		err := row.Scan(&x.OrderID, &x.PublicNo, &x.OrderNo, &x.RunNo, &x.Name, &x.Status, &x.Total, &x.Unit, &x.Due, &x.Paid, &first, &x.OwedBack)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []GroupRunOrder{}
	}
	at := map[int64]int{}
	for i := range out {
		at[out[i].OrderID] = i
		out[i].Goods = []RunGood{}
		if !first {
			continue
		}
		if out[i].Claim, err = lastPayClaim(ctx, a.DB, out[i].OrderID); err != nil {
			return nil, err
		}
	}
	// the lines not taken back: of a cancelled order, what it had
	rows, err = a.DB.Query(ctx, `SELECT oi.order_id, oi.name, oi.qty,
			COALESCE((SELECT string_agg(x->>'name', ' · ') FROM jsonb_array_elements(oi.options) x), ''),
			concat_ws(' · ', (SELECT string_agg(x->>'name', ' · ') FROM jsonb_array_elements(oi.note_tags) x), NULLIF(oi.note, ''))
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_run_id=$1 AND o.branch_id=$2 AND oi.void_id IS NULL AND oi.void_reason = '' AND (oi.prep_status <> 'cancelled' OR o.acceptance_status NOT IN ('pending','accepted'))
		ORDER BY oi.order_id, oi.id`, id, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var oid int64
		var g RunGood
		if err := rows.Scan(&oid, &g.Name, &g.Qty, &g.Opts, &g.Note); err != nil {
			return nil, err
		}
		if i, ok := at[oid]; ok {
			out[i].Goods = append(out[i].Goods, g)
		}
	}
	return out, rows.Err()
}

// notifyRun tells the store's pages that a run changed.
func notifyRun(ctx context.Context, tx pgx.Tx, r *runRow) error {
	if err := notify(ctx, tx, Event{BranchID: r.branchID}); err != nil {
		return err
	}
	// its cards in the fan groups read it again (SJ13)
	return notifyRunGroups(ctx, tx, r)
}
