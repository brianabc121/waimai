package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Inventory, first batch, second part (docs/INVENTORY_DESIGN.md §5.4, §6.4,
// §7.3, §8): 仍然卖, what every takeout order takes, 每天补到 N 份, the
// daily use and the reminders. The numbers were worked by hand.

// pieceItem makes a menu item taken by the piece and names its stock item
// key in s.ids.
func (s *stockStore) pieceItem(t *testing.T, key string, itemID int64, refill *int64) {
	t.Helper()
	ctx := context.Background()
	noErr(t, testApp.SaveItemStock(ctx, s.branchID, itemID, app.ItemStockInput{Mode: "count", RefillTo: refill}, app.Actor{Type: "system"}))
	var id int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM stock_items WHERE for_item=$1`, itemID).Scan(&id))
	s.ids[key] = id
}

func forcedMoves(t *testing.T, orderID int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM stock_moves WHERE order_id=$1 AND forced`, orderID).Scan(&n))
	return n
}

// orderOwn is what an order took for itself (no line): quantity and amount
// of a stock item, sales and give-backs together, and how many moves.
func (s *stockStore) orderOwn(t *testing.T, orderID int64, key string) (int64, int64, int) {
	t.Helper()
	var q, amt int64
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(qty), 0), COALESCE(sum(amount), 0), count(*)
		FROM stock_moves WHERE order_id=$1 AND order_item_id IS NULL AND stock_item_id=$2 AND kind IN ('sale', 'sale_back')`,
		orderID, s.ids[key]).Scan(&q, &amt, &n))
	return q, amt, n
}

// KC-S11: 仍然卖 and the bag every takeout order takes.
//
// Water by the piece, 卖完就停 on (by the piece it is on by default): one
// bottle bought at 12.00. Every takeout order takes one bag (100 bought for
// 15.00: 0.15 each).
//
//	customers and staff asking for 2 are refused, nothing is taken (KC8)
//	staff sell 2 anyway (pickup): 60.00 + service 3.00 + packaging 10.00,
//	  tax 12% of 73.00 = 8.76: 81.76, what it would be without stock (KC7);
//	  the line takes 2 bottles: 1 at the average 12.00, 1 past the book at the
//	  last price 12.00, 24.00, both forced; water −1 / −12.00 (KC3); the order
//	  takes one bag, 0.15: bags 99 / 14.85
//	an add-on of 1 more, sold anyway: 90.00 + 4.50 + 10.00, tax 12.54: 117.04;
//	  the book was below zero, so the whole line is at the last price, 12.00;
//	  no second bag; water −2 / −24.00
//	a delivery order takes a bag (98 / 14.70); a table's order takes none; a
//	  table sells one water anyway: −3 / −36.00
//	cancelling the staff order gives back 2 for 24.00 and 1 for 12.00, and the
//	  bag at 0.15: water 0 / 0.00, bags 99 / 14.85
func TestStockSampleKCS11_ForceAndBag(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.pieceItem(t, "water", s.water, nil)
	s.receive(t, "water", 1, 1200, "bag", 100, 1500)
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5,
		TakeoutExtras: []app.StockPart{{StockItemID: s.ids["bag"], Qty: milli}}}, sys)
	noErr(t, err)
	set, err := a.InventorySettings(ctx, s.branchID)
	noErr(t, err)
	if len(set.TakeoutExtras) != 1 || set.TakeoutExtras[0].Name != "t-bag" || set.TakeoutExtras[0].Qty != milli {
		t.Fatalf("the takeout extras: %+v", set.TakeoutExtras)
	}
	switchStock(t, s.branchID, true)
	_, err = a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5,
		TakeoutExtras: []app.StockPart{{StockItemID: s.ids["bag"], Qty: milli}, {StockItemID: s.ids["bag"], Qty: milli}}}, sys)
	wantCode(t, err, "VALIDATION")

	two := []app.QuoteLineInput{{ItemID: s.water, Qty: 2}}
	wantCode(t, s.tryPlace(t, two), "ITEM_UNAVAILABLE")
	_, phone := customer(t)
	staffIn := func(force bool) app.StaffOrderInput {
		return app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat"}, ServiceType: "pickup", Accept: true,
			Items: []app.StaffLine{{ItemID: s.water, Qty: 2}}, ForceStock: force}
	}
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), staffIn(false))
	wantCode(t, err, "ITEM_UNAVAILABLE")
	if q, amt := s.level(t, "water"); q != milli || amt != 1200 {
		t.Fatalf("refused orders took water: %d / %d", q, amt)
	}
	if q, _ := s.level(t, "bag"); q != 100*milli {
		t.Fatalf("refused orders took a bag: %d", q)
	}

	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), staffIn(true))
	noErr(t, err)
	o := out.Order
	if o.Totals.Subtotal != 6000 || o.Totals.Total != 8176 {
		t.Fatalf("KC-S11 sold anyway: %+v, hand-worked 60.00 and 81.76", o.Totals)
	}
	checked(t, "KC-S11 sold anyway", o.ID)
	if got := s.moves(t, o.Items[0].ID, "sale")["water"]; got != [2]int64{-2 * milli, -2400} {
		t.Fatalf("KC-S11 the line took %v, want 2 for 24.00", got)
	}
	if n := forcedMoves(t, o.ID); n != 1 {
		t.Fatalf("KC-S11 forced moves %d, want 1 (the water)", n)
	}
	if q, amt := s.level(t, "water"); q != -milli || amt != -1200 {
		t.Fatalf("KC-S11 water %d / %d, want −1 / −12.00", q, amt)
	}
	if q, amt, n := s.orderOwn(t, o.ID, "bag"); q != -milli || amt != -15 || n != 1 {
		t.Fatalf("KC-S11 the order's bag %d / %d in %d moves", q, amt, n)
	}
	s.clean(t, "KC-S11 sold anyway")
	// customers still see it sold out and cannot have it
	if it := findItem(mustStorefront(t, s.slug), s.water); !it.SoldOut || it.OutWhy != "" {
		t.Fatalf("sold out for customers: %+v", it)
	}
	wantCode(t, s.tryPlace(t, []app.QuoteLineInput{{ItemID: s.water, Qty: 1}}), "ITEM_UNAVAILABLE")

	// an add-on: refused, then sold anyway; no second bag
	_, err = a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	wantCode(t, err, "ITEM_UNAVAILABLE")
	r, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}},
		ForceStock: true}, s.staff)
	noErr(t, err)
	if r.Order.Totals.Subtotal != 9000 || r.Order.Totals.Total != 11704 {
		t.Fatalf("KC-S11 the add-on: %+v, hand-worked 90.00 and 117.04", r.Order.Totals)
	}
	checked(t, "KC-S11 add-on sold anyway", o.ID)
	var addLine int64
	for _, it := range r.Order.Items {
		if it.ID != o.Items[0].ID {
			addLine = it.ID
		}
	}
	if got := s.moves(t, addLine, "sale")["water"]; got != [2]int64{-milli, -1200} {
		t.Fatalf("KC-S11 the add-on took %v, want 1 for 12.00", got)
	}
	if q, amt := s.level(t, "water"); q != -2*milli || amt != -2400 {
		t.Fatalf("KC-S11 water %d / %d, want −2 / −24.00", q, amt)
	}
	if _, _, n := s.orderOwn(t, o.ID, "bag"); n != 1 {
		t.Fatalf("KC-S11 the add-on took another bag: %d moves", n)
	}

	// a delivery order takes a bag; an order at a table takes none
	d := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	checked(t, "KC-S11 delivery", d.ID)
	if q, amt, n := s.orderOwn(t, d.ID, "bag"); q != -milli || amt != -15 || n != 1 {
		t.Fatalf("KC-S11 the delivery's bag %d / %d in %d moves", q, amt, n)
	}
	tbl, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "K1", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	_, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), app.BatchInput{Items: []app.QuoteLineInput{
		{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}}, s.staff)
	wantCode(t, err, "ITEM_UNAVAILABLE")
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), app.BatchInput{Items: []app.QuoteLineInput{
		{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, ForceStock: true}, s.staff)
	noErr(t, err)
	checked(t, "KC-S11 at a table", bill.Order.ID)
	if _, _, n := s.orderOwn(t, bill.Order.ID, "bag"); n != 0 || forcedMoves(t, bill.Order.ID) != 1 {
		t.Fatalf("KC-S11 a table's order: %d bag moves, %d forced", n, forcedMoves(t, bill.Order.ID))
	}
	// a guest at the table cannot sell anything anyway
	_, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"), app.BatchInput{Items: []app.QuoteLineInput{
		{ItemID: s.water, Qty: 1}}, ForceStock: true}, app.Actor{Type: "guest"})
	wantCode(t, err, "ITEM_UNAVAILABLE")
	if q, amt := s.level(t, "water"); q != -3*milli || amt != -3600 {
		t.Fatalf("KC-S11 water %d / %d, want −3 / −36.00", q, amt)
	}
	if q, amt := s.level(t, "bag"); q != 98*milli || amt != 1470 {
		t.Fatalf("KC-S11 bags %d / %d, want 98 / 14.70", q, amt)
	}
	s.clean(t, "KC-S11 three orders")

	_, err = a.StaffCancel(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "KC-S11 cancelled", o.ID)
	if q, amt := s.level(t, "water"); q != 0 || amt != 0 {
		t.Fatalf("KC-S11 water after the cancel %d / %d, want 0 / 0.00", q, amt)
	}
	if q, amt := s.level(t, "bag"); q != 99*milli || amt != 1485 {
		t.Fatalf("KC-S11 bags after the cancel %d / %d, want 99 / 14.85", q, amt)
	}
	if q, amt, n := s.orderOwn(t, o.ID, "bag"); q != 0 || amt != 0 || n != 2 {
		t.Fatalf("KC-S11 the cancelled order still holds %d / %d of the bag (%d moves)", q, amt, n)
	}
	s.clean(t, "KC-S11 cancelled")
}

// 每天补到 N 份 (今日限量, §6.4): two hours before the store opens, each
// day once, a book by the piece is filled back up at the last price; one
// above it is left; an item never bought fills up at nothing.
//
//	water: 3 bought at 36.00 (12.00 each), fill up to 10
//	07:59 nothing; 08:00 7 at 12.00 = 84.00: 10 / 120.00; 09:00 nothing more
//	4 sold at the average 12.00: 6 / 72.00; the next day 4 for 48.00: 10 / 120.00
//	5 bought at 50.00: 15 / 170.00; the next day nothing
//	tea, never bought, fill up to 5: 5 / 0.00
func TestStockDailyRefill(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	ten, five := int64(10), int64(5)
	s.pieceItem(t, "water", s.water, &ten)
	s.pieceItem(t, "teaPc", s.tea, &five)
	s.receive(t, "water", 3, 3600)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='10:00', close_time='22:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	manila, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	day := time.Date(2031, 3, 10, 0, 0, 0, 0, manila)
	at := func(d int, hhmm string) time.Time {
		h, _ := time.Parse("15:04", hhmm)
		return day.AddDate(0, 0, d).Add(time.Duration(h.Hour())*time.Hour + time.Duration(h.Minute())*time.Minute)
	}
	run := func(now time.Time) {
		t.Helper()
		_, err := a.StockDailyAt(ctx, now)
		noErr(t, err)
	}
	want := func(step, key string, q, amt int64) {
		t.Helper()
		if gq, gamt := s.level(t, key); gq != q*milli || gamt != amt {
			t.Fatalf("%s: %s %d / %d, want %d / %d", step, key, gq, gamt, q*milli, amt)
		}
	}
	run(at(0, "07:59"))
	want("07:59", "water", 3, 3600)
	run(at(0, "08:00"))
	want("08:00", "water", 10, 12000)
	want("08:00", "teaPc", 5, 0)
	var refills int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE branch_id=$1 AND stock_item_id=$2 AND kind='refill'
		AND qty=$3 AND amount=8400`, s.branchID, s.ids["water"], 7*milli).Scan(&refills))
	if refills != 1 {
		t.Fatalf("one refill of 7 for 84.00: %d", refills)
	}
	run(at(0, "09:00"))
	want("09:00", "water", 10, 12000)
	// the order is placed by the real clock: open all day for it, so that the
	// test does not fail when it runs while 10:00–22:00 is over in Manila
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 4}})
	checked(t, "four sold", o.ID)
	want("four sold", "water", 6, 7200)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='10:00', close_time='22:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	run(at(1, "08:30"))
	want("the next day", "water", 10, 12000)
	want("the next day", "teaPc", 5, 0)
	s.receive(t, "water", 5, 5000)
	want("five bought", "water", 15, 17000)
	run(at(2, "08:00"))
	want("above the fill", "water", 15, 17000)
	s.clean(t, "refills")
	if l := adminLeft(t, s.branchID, s.water); l == nil || *l != 15 {
		t.Fatalf("还剩 %v", l)
	}
}

func pushArgs(t *testing.T, user int64, key string) []map[string]string {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT payload->'message' FROM jobs WHERE kind='push'
		AND (payload->>'user_id')::bigint=$1 AND payload->'message'->>'title_key' = $2 ORDER BY id`, user, key)
	noErr(t, err)
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var raw []byte
		noErr(t, rows.Scan(&raw))
		var m app.PushMessage
		noErr(t, json.Unmarshal(raw, &m))
		args := map[string]string{"body_key": m.BodyKey, "url": m.URL}
		for i := 0; i+1 < len(m.Args); i += 2 {
			args[m.Args[i]] = m.Args[i+1]
		}
		out = append(out, args)
	}
	return out
}

func (s *stockStore) stockLevel(t *testing.T, key string) *app.StockLevel {
	t.Helper()
	ov, err := testApp.StockOverview(context.Background(), nil, s.branchID)
	noErr(t, err)
	for i := range ov.Items {
		if ov.Items[i].ID == s.ids[key] {
			return ov.Items[i].Level
		}
	}
	t.Fatalf("%s is not in the overview", key)
	return nil
}

// The daily use (§5.4), 够用几天 and the reminders (§8): a stock item low
// once a store's day; items sold out by their stock and back, with the
// platforms to switch them off on.
//
//	milk 1,000 ml; seven 大杯 take 840 ml; stock on for 40 days, so the use is
//	  over 28 days: 840 / 28 = 30 ml a day
//	remind at 3 days: below 90 ml; 160 ml is not low, 40 ml (one more cup) is
func TestStockAlerts(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	tea := s.milkTea(t, false)
	s.receive(t, "tea", 1000, 80000, "milk", 1000, 9500, "syrup", 1000, 6000, "cupL", 100, 32000, "cupM", 100, 28000,
		"lid", 100, 9000, "straw", 100, 3000)
	_, err := a.DB.Exec(ctx, `UPDATE inventory_settings SET enabled_at = now() - interval '40 days' WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea.id, Qty: 7, OptionIDs: []int64{tea.large}}})
	checked(t, "seven large cups", o.ID)
	now := time.Now()
	_, err = a.StockDailyAt(ctx, now)
	noErr(t, err)
	if l := s.stockLevel(t, "milk"); l.DailyUse == nil || *l.DailyUse != 30*milli {
		t.Fatalf("milk a day %v, want 30 ml", l.DailyUse)
	}
	// once a day: one more cup the same day changes nothing
	o2 := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.large}}})
	checked(t, "one more cup", o2.ID)
	_, err = a.StockDailyAt(ctx, now)
	noErr(t, err)
	if l := s.stockLevel(t, "milk"); *l.DailyUse != 30*milli || l.Status != "ok" {
		t.Fatalf("worked out once a day: %v, status %s", *l.DailyUse, l.Status)
	}
	days := 3
	stop := false
	saveMilk := func() {
		t.Helper()
		_, err := a.SaveStockItem(ctx, s.branchID, s.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
			Stop: &stop, AlertDays: &days}, app.Actor{Type: "system"})
		noErr(t, err)
	}
	saveMilk()
	// 40 ml left, 30 ml a day, remind at 3 days (90 ml)
	if l := s.stockLevel(t, "milk"); l.Status != "low" {
		t.Fatalf("40 ml is under 3 days: %s", l.Status)
	}

	owner := ownerOf(t, s.branchID).ID
	alerts := func(at time.Time) {
		t.Helper()
		_, err := a.StockAlertsAt(ctx, at)
		noErr(t, err)
	}
	alerts(now)
	low := pushArgs(t, owner, "sys.push.kc.low")
	if len(low) != 1 || !strings.Contains(low[0]["names"], "t-milk") || low[0]["url"] != "/merchant/stock?filter=low" {
		t.Fatalf("one low reminder for milk: %v", low)
	}
	// a minute on, the same day at the store: not over its midnight (CI once
	// ran this at 23:59 in Manila and was told again for the new day)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	later := now.Add(time.Minute)
	if later.In(loc).Format(time.DateOnly) != now.In(loc).Format(time.DateOnly) {
		later = now.Add(-time.Minute)
	}
	alerts(later)
	if n := len(pushArgs(t, owner, "sys.push.kc.low")); n != 1 {
		t.Fatalf("once a day: %d", n)
	}
	var milkDays int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_alerts WHERE branch_id=$1 AND kind='low' AND ref=$2`,
		s.branchID, jsonKey(s.ids["milk"])).Scan(&milkDays))
	if milkDays != 1 {
		t.Fatalf("milk told on %d days", milkDays)
	}
	alerts(now.Add(24 * time.Hour))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_alerts WHERE branch_id=$1 AND kind='low' AND ref=$2`,
		s.branchID, jsonKey(s.ids["milk"])).Scan(&milkDays))
	if milkDays != 2 || len(pushArgs(t, owner, "sys.push.kc.low")) != 2 {
		t.Fatalf("the next day again: %d days", milkDays)
	}

	// 卖完就停 on: 40 ml is not a cup; the tea sells out by itself, told once
	stop = true
	saveMilk()
	if it := adminItem(t, s.branchID, tea.id); !it.AutoOut {
		t.Fatalf("sold out by the milk: %+v", it)
	}
	alerts(now)
	out := pushArgs(t, owner, "sys.push.kc.out")
	if len(out) != 1 || out[0]["names"] != "鲜奶茶" || out[0]["why"] != "t-milk" || out[0]["body_key"] != "sys.push.kc.out_body" {
		t.Fatalf("one sold-out reminder: %v", out)
	}
	alerts(now)
	if n := len(pushArgs(t, owner, "sys.push.kc.out")); n != 1 {
		t.Fatalf("told once: %d", n)
	}
	// back after a receipt, with the platform to switch it on again
	var pf int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO delivery_platforms (name, prefix) VALUES ($1, $2) RETURNING id`, uniq("KGrab"),
		fmt.Sprintf("K%d", time.Now().UnixNano()%1e8)).Scan(&pf))
	_, err = a.DB.Exec(ctx, `INSERT INTO branch_platforms (branch_id, platform_id, brand_id)
		SELECT $1, $2, id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID, pf)
	noErr(t, err)
	s.receive(t, "milk", 1000, 9500)
	alerts(now)
	back := pushArgs(t, owner, "sys.push.kc.back")
	if len(back) != 1 || back[0]["names"] != "鲜奶茶" || back[0]["body_key"] != "sys.push.kc.pf_on" ||
		!strings.HasPrefix(back[0]["platforms"], "KGrab") {
		t.Fatalf("one back reminder, with the platform: %v", back)
	}
	// turning stock off forgets what was sold out, and tells nothing
	switchStock(t, s.branchID, false)
	_, err = a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, app.Actor{Type: "system"})
	noErr(t, err)
	alerts(now)
	var held int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_sold_out WHERE branch_id=$1`, s.branchID).Scan(&held))
	if held != 0 {
		t.Fatalf("stock off still holds %d sold out", held)
	}
	s.clean(t, "alerts")
}
